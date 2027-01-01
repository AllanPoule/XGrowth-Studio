package main

// Mesure du coût d'un Tick (voir docs/PERF-TICK.md). Ces benchmarks ne tournent
// qu'avec -bench. Data dir temporaire, données fictives, aucun accès réseau.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math/rand/v2"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

// benchStudio reprend le décor des tests 24 h : 3 comptes de 10 posts mesurés,
// analyse automatique active, X injoignable, journal du processus muet.
func benchStudio(b *testing.B) (*Studio, *time.Time) {
	b.Helper()
	store, err := OpenStore(b.TempDir())
	if err != nil {
		b.Fatal(err)
	}
	now := time.Date(2026, 11, 18, 8, 0, 0, 0, time.UTC)
	s := NewStudio(store)
	s.ai = func(Settings) AI { return &fakeAI{} }
	s.backendFor = func(*Account) (XBackend, error) { return nil, errors.New("X fictif injoignable") }
	s.now = func() time.Time { return now }
	s.logf = func(string, ...any) {}
	for _, n := range []string{"main", "deux", "trois"} {
		if err := s.SaveAccount(&Account{Name: n, Handle: "@" + n, Backend: "dryrun", Timezone: "UTC",
			Slots: []string{"09:00"}, DailyLimit: 2}); err != nil {
			b.Fatal(err)
		}
	}
	pub := now.Add(-10 * 24 * time.Hour)
	if err := store.Update(func(d *Data) error {
		d.Settings.AutoPerfAnalysis = true
		for _, a := range []string{"main", "deux", "trois"} {
			for i := 0; i < 10; i++ {
				id := fmt.Sprintf("%s_%d", a, i)
				d.Posts = append(d.Posts, &Post{ID: id, Account: a, Kind: "post", Text: "Texte fictif " + id,
					Status: StatusPublished, PublishedAt: &pub, TweetID: "9" + id, CreatedAt: pub, UpdatedAt: pub,
					Metrics: &Metrics{Views: 1000, EngagementRate: 3, UpdatedAt: pub.Add(72 * time.Hour)}})
			}
		}
		return nil
	}); err != nil {
		b.Fatal(err)
	}
	return s, &now
}

// BenchmarkTickIdle : un passage complet (Tick) quand rien n'est dû, une minute
// après l'autre, comme dans les tests 24 h.
func BenchmarkTickIdle(b *testing.B) {
	s, now := benchStudio(b)
	ctx := context.Background()
	s.Tick(ctx) // amorce : analyse et relevés dus une seule fois
	b.ResetTimer()
	for i := 0; b.Loop(); i++ {
		*now = now.Add(time.Minute)
		s.Tick(ctx)
	}
}

// Composants d'une écriture (Store.save) et d'une lecture, isolés.
func BenchmarkStoreMarshalIndent(b *testing.B) {
	s, _ := benchStudio(b)
	for b.Loop() {
		if _, err := json.MarshalIndent(s.store.data, "", "  "); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkWriteFileDurable(b *testing.B) { benchWrite(b, true) }

// BenchmarkWriteFileNoSync : même écriture sans les deux fsync (borne haute du
// gain d'un fsync différé ; ne sert qu'à mesurer).
func BenchmarkWriteFileNoSync(b *testing.B) { benchWrite(b, false) }

func benchWrite(b *testing.B, durable bool) {
	s, _ := benchStudio(b)
	data, _ := json.MarshalIndent(s.store.data, "", "  ")
	path := filepath.Join(b.TempDir(), "data.json")
	b.SetBytes(int64(len(data)))
	for b.Loop() {
		if durable {
			if err := writeFileDurable(path, data); err != nil {
				b.Fatal(err)
			}
		} else if err := os.WriteFile(path+".tmp", data, 0o600); err != nil {
			b.Fatal(err)
		} else if err := os.Rename(path+".tmp", path); err != nil {
			b.Fatal(err)
		}
	}
}

// BenchmarkStoreUpdateNoop : Update sans changement (flock, reload, copie de
// travail, empreinte ; pas d'écriture).
func BenchmarkStoreUpdateNoop(b *testing.B) {
	s, _ := benchStudio(b)
	for b.Loop() {
		if err := s.store.Update(func(*Data) error { return nil }); err != nil {
			b.Fatal(err)
		}
	}
}

// BenchmarkStoreSnapshot : copie profonde des données (Data.Clone).
func BenchmarkStoreSnapshot(b *testing.B) {
	s, _ := benchStudio(b)
	for b.Loop() {
		s.store.Snapshot()
	}
}

// BenchmarkStoreReload : relecture du fichier (ReadFile + Unmarshal + migrate),
// forcée en oubliant la date de modification.
func BenchmarkStoreReload(b *testing.B) {
	s, _ := benchStudio(b)
	for b.Loop() {
		s.store.modTime = time.Time{}
		if err := s.store.reload(); err != nil {
			b.Fatal(err)
		}
	}
}

// BenchmarkTickIdleLarge : un passage au repos avec plusieurs Mo de données
// fictives. En plus de la durée : écritures complètes de data.json par passage
// et octets écrits par le Store (data.json, scheduler.json, essai du disque).
func BenchmarkTickIdleLarge(b *testing.B) {
	s, now := benchStudio(b)
	fillStore(b, s.store, benchLargeBytes)
	ctx := context.Background()
	s.Tick(ctx)
	st, err := os.Stat(s.store.path)
	if err != nil {
		b.Fatal(err)
	}
	var full, written int64
	orig := syncFile
	b.Cleanup(func() { syncFile = orig })
	syncFile = func(f *os.File) error {
		if fi, err := f.Stat(); err == nil && !fi.IsDir() {
			written += fi.Size()
			if f.Name() == s.store.path+".tmp" && fi.Size() > st.Size()/2 {
				full++
			}
		}
		return orig(f)
	}
	b.ResetTimer()
	for b.Loop() {
		*now = now.Add(time.Minute)
		s.Tick(ctx)
	}
	b.ReportMetric(float64(st.Size())/1e6, "data-MB")
	b.ReportMetric(float64(full)/float64(b.N), "data-writes/op")
	b.ReportMetric(float64(written)/1e6/float64(b.N), "written-MB/op")
}

// BenchmarkStateLarge : une demande de /api/state avec 1 000 posts fictifs, sans
// puis avec gzip. L'écart entre les deux est le coût de la compression.
func BenchmarkStateLarge(b *testing.B) {
	s, now := benchStudio(b)
	r := rand.New(rand.NewPCG(1, 1))
	text := func() string { // mots tirés au hasard : un texte répété se compresserait trop bien
		w := make([]string, 45)
		for i := range w {
			w[i] = strconv.FormatUint(r.Uint64N(2000)*7919, 36)
		}
		return strings.Join(w, " ")
	}
	if err := s.store.Update(func(d *Data) error {
		for i := range 1000 {
			d.Posts = append(d.Posts, &Post{ID: fmt.Sprint("p", i), Account: "main", Kind: "post", Text: text(), AIText: text(),
				Status: StatusRejected, CreatedAt: *now, UpdatedAt: *now})
		}
		return nil
	}); err != nil {
		b.Fatal(err)
	}
	h := buildHandler(s, ServeOptions{NoAuth: true})
	for _, enc := range []string{"identity", "gzip"} {
		b.Run(enc, func(b *testing.B) {
			size := 0
			for b.Loop() {
				req := httptest.NewRequest("GET", "http://localhost/api/state", nil)
				req.Header.Set("Accept-Encoding", enc)
				w := httptest.NewRecorder()
				h.ServeHTTP(w, req)
				if w.Code != 200 || w.Header().Get("Content-Encoding") == "gzip" != (enc == "gzip") {
					b.Fatalf("statut %d, en-têtes %v", w.Code, w.Header())
				}
				size = w.Body.Len()
			}
			b.ReportMetric(float64(size)/1e3, "KB")
		})
	}
}

// BenchmarkAnalyzePerformanceMultiAccount mesure l'analyse multi-comptes
// (4 comptes dus, latence IA simulée de 20 ms) en mode automatique (avec
// réservations durables) et en mode manuel, ainsi que le nombre d'écritures
// complètes de data.json par exécution.
func BenchmarkAnalyzePerformanceMultiAccount(b *testing.B) {
	accounts := []string{"main", "deux", "trois", "quatre"}
	const aiLatency = 20 * time.Millisecond
	for _, tc := range []struct {
		name string
		auto bool
	}{
		{name: "auto", auto: true},
		{name: "manual", auto: false},
	} {
		b.Run(tc.name, func(b *testing.B) {
			store, err := OpenStore(b.TempDir())
			if err != nil {
				b.Fatal(err)
			}
			now := time.Date(2026, 11, 18, 8, 0, 0, 0, time.UTC)
			ai := &fakeAI{fail: func(string) error {
				time.Sleep(aiLatency)
				return nil
			}}
			s := NewStudio(store)
			s.ai = func(Settings) AI { return ai }
			s.backendFor = func(*Account) (XBackend, error) { return nil, errors.New("X fictif injoignable") }
			s.now = func() time.Time { return now }
			s.logf = func(string, ...any) {}
			for _, name := range accounts {
				if err := s.SaveAccount(&Account{Name: name, Handle: "@" + name, Backend: "dryrun", Timezone: "UTC",
					Slots: []string{"09:00"}, DailyLimit: 2}); err != nil {
					b.Fatal(err)
				}
			}
			pub := now.Add(-10 * 24 * time.Hour)
			if err := store.Update(func(d *Data) error {
				d.Settings.AutoPerfAnalysis = true
				d.Settings.PostTypes = DefaultPostTypes
				for _, a := range accounts {
					for i, r := range []float64{5, 6, 7, 8} {
						id := fmt.Sprintf("%s_u%d", a, i)
						d.Posts = append(d.Posts, &Post{ID: id, Account: a, Kind: "post", PostType: "utile",
							Text: fmt.Sprintf("Astuce fictive numéro %d", i), Status: StatusPublished, PublishedAt: &pub,
							TweetID: "9" + id, CreatedAt: pub, UpdatedAt: pub,
							Metrics: &Metrics{Views: 1000, EngagementRate: r, UpdatedAt: pub.Add(72 * time.Hour)}})
					}
					for i, r := range []float64{2, 2, 3, 3, 3} {
						id := fmt.Sprintf("%s_o%d", a, i)
						d.Posts = append(d.Posts, &Post{ID: id, Account: a, Kind: "post",
							Text: fmt.Sprintf("Note fictive %d", i), Status: StatusPublished, PublishedAt: &pub,
							TweetID: "9" + id, CreatedAt: pub, UpdatedAt: pub,
							Metrics: &Metrics{Views: 1000, EngagementRate: r, UpdatedAt: pub.Add(72 * time.Hour)}})
					}
					id := a + "_reply"
					d.Posts = append(d.Posts, &Post{ID: id, Account: a, Kind: "reply", Text: "Ma réponse fictive",
						Status: StatusPublished, PublishedAt: &pub, TweetID: "9" + id, CreatedAt: pub, UpdatedAt: pub,
						Metrics: &Metrics{Views: 1000, EngagementRate: 1.5, UpdatedAt: pub.Add(72 * time.Hour)}})
				}
				return nil
			}); err != nil {
				b.Fatal(err)
			}
			var full int64
			measuring := false
			orig := syncFile
			b.Cleanup(func() { syncFile = orig })
			syncFile = func(f *os.File) error {
				if measuring {
					if fi, err := f.Stat(); err == nil && !fi.IsDir() && f.Name() == s.store.path+".tmp" {
						full++
					}
				}
				return orig(f)
			}
			ctx := context.Background()
			if tc.auto {
				ctx = schedulerCtx(ctx)
			}
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				b.StopTimer()
				if err := store.Update(func(d *Data) error {
					d.Settings.PerfState = nil
					d.Settings.LastPerfAnalysisAt = nil
					d.RuleProposals = nil
					d.AITries = nil
					d.Log = nil
					return nil
				}); err != nil {
					b.Fatal(err)
				}
				measuring = true
				b.StartTimer()
				res, err := s.analyzePerformance(ctx, "", tc.auto)
				b.StopTimer()
				measuring = false
				if err != nil {
					b.Fatal(err)
				}
				if len(res.Accounts) != len(accounts) {
					b.Fatalf("%d compte(s) analysé(s), attendu %d", len(res.Accounts), len(accounts))
				}
				b.StartTimer()
			}
			b.ReportMetric(float64(full)/float64(b.N), "data-writes/op")
		})
	}
}

const benchLargeBytes = 5_000_000

// fillStore ajoute des contenus de veille fictifs, déjà ignorés, jusqu'à ce que
// data.json atteigne environ size octets.
func fillStore(tb testing.TB, s *Store, size int) {
	tb.Helper()
	text := strings.Repeat("Texte fictif d'une longueur ordinaire. ", 6)
	at := time.Date(2026, 10, 1, 8, 0, 0, 0, time.UTC)
	item := func(i int) *Item {
		return &Item{ID: fmt.Sprint("fill", i), Account: "main", Source: "watch:user:x",
			URL: fmt.Sprint("https://x.example/", i), Text: text, Status: ItemIgnored, FetchedAt: at}
	}
	one, err := json.MarshalIndent([]*Item{item(1000)}, "  ", "  ")
	if err != nil {
		tb.Fatal(err)
	}
	if err := s.Update(func(d *Data) error {
		for i := range size / len(one) {
			d.Items = append(d.Items, item(i))
		}
		return nil
	}); err != nil {
		tb.Fatal(err)
	}
}
