package main

// Mesure du coût d'un Tick (voir docs/PERF-TICK.md). Ces benchmarks ne tournent
// qu'avec -bench. Data dir temporaire, données fictives, aucun accès réseau.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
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

// BenchmarkStoreUpdateNoop : Update complet (flock, reload, copie JSON de
// travail, save avec fsync).
func BenchmarkStoreUpdateNoop(b *testing.B) {
	s, _ := benchStudio(b)
	for b.Loop() {
		if err := s.store.Update(func(*Data) error { return nil }); err != nil {
			b.Fatal(err)
		}
	}
}

// BenchmarkStoreSnapshot : copie profonde par JSON (Marshal + Unmarshal).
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

// BenchmarkStoreConcurrentReadsDuringUpdate mesure la latence et le débit des
// lectures concurrentes (View et Snapshot) pendant qu'une goroutine d'écriture
// enchaîne des Store.Update durables (fsync actif).
func BenchmarkStoreConcurrentReadsDuringUpdate(b *testing.B) {
	run := func(b *testing.B, read func(*Store)) {
		s, _ := benchStudio(b)
		stop := make(chan struct{})
		started := make(chan struct{})
		var wg sync.WaitGroup
		wg.Add(1)
		go func() {
			defer wg.Done()
			close(started)
			for {
				select {
				case <-stop:
					return
				default:
					_ = s.store.Update(func(d *Data) error {
						d.Settings.MinGapMinutes = 60
						return nil
					})
				}
			}
		}()
		<-started
		b.ResetTimer()
		b.RunParallel(func(pb *testing.PB) {
			for pb.Next() {
				read(s.store)
			}
		})
		b.StopTimer()
		close(stop)
		wg.Wait()
	}

	b.Run("View", func(b *testing.B) {
		run(b, func(st *Store) {
			st.View(func(d *Data) {
				_ = len(d.Posts)
			})
		})
	})

	b.Run("Snapshot", func(b *testing.B) {
		run(b, func(st *Store) {
			_ = st.Snapshot()
		})
	})
}
