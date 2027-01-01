package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func setupMultiAccountNews(tb testing.TB, accounts []string, threadsPerAccount int) (*Studio, *fakeAI, time.Time) {
	tb.Helper()
	store, err := OpenStore(tb.TempDir())
	if err != nil {
		tb.Fatal(err)
	}
	now := time.Date(2026, 4, 15, 10, 0, 0, 0, time.UTC)
	ai := &fakeAI{}
	st := NewStudio(store)
	st.ai = func(Settings) AI { return ai }
	st.now = func() time.Time { return now }
	st.logf = func(string, ...any) {}

	for _, name := range accounts {
		if err := st.SaveAccount(&Account{
			Name:       name,
			Handle:     name,
			Backend:    "dryrun",
			Timezone:   "UTC",
			Slots:      []string{"09:00"},
			DailyLimit: 20,
		}); err != nil {
			tb.Fatal(err)
		}
		var primaryIDs []string
		for i := range threadsPerAccount {
			src := fmt.Sprintf("src%d", i)
			w, err := st.AddWatch(name, "user", src, 30)
			if err != nil {
				tb.Fatal(err)
			}
			primaryIDs = append(primaryIDs, w.ID)
		}
		if _, err := st.SaveSources(name, SourceSettings{News: true}, primaryIDs); err != nil {
			tb.Fatal(err)
		}
	}

	if err := store.Update(func(d *Data) error {
		d.Settings.NewsMaxPerDay = max(defaultNewsPerDay, threadsPerAccount)
		for _, name := range accounts {
			for i := range threadsPerAccount {
				src := fmt.Sprintf("src%d", i)
				d.Items = append(d.Items, &Item{
					ID:        fmt.Sprintf("item_%s_%d", name, i),
					Account:   name,
					Source:    "watch:user:" + src,
					Author:    src,
					Text:      fmt.Sprintf("News %s thread %d", name, i),
					Status:    ItemPending,
					FetchedAt: now.Add(-10 * time.Minute),
				})
			}
		}
		return nil
	}); err != nil {
		tb.Fatal(err)
	}
	return st, ai, now
}

func recordMaxAtomic(maxVal *atomic.Int32, cur int32) {
	for {
		prev := maxVal.Load()
		if cur <= prev || maxVal.CompareAndSwap(prev, cur) {
			return
		}
	}
}

// TestNewsDraftParallelAndCoalescedWrites verifies that multi-account news
// drafting reaches max_concurrent_llm = 2 under schedulerCtx, performs at most
// 2*A*T durable data.json writes, and preserves complete state persistence and
// deterministic account ordering.
func TestNewsDraftParallelAndCoalescedWrites(t *testing.T) {
	const (
		numAccounts       = 2
		threadsPerAccount = 4
	)
	accounts := []string{"alpha", "beta"}
	st, ai, _ := setupMultiAccountNews(t, accounts, threadsPerAccount)

	var inFlight, maxConc atomic.Int32
	ai.fail = func(string) error {
		cur := inFlight.Add(1)
		recordMaxAtomic(&maxConc, cur)
		time.Sleep(25 * time.Millisecond)
		inFlight.Add(-1)
		return nil
	}

	dataWrites := countDataWrites(t, st.store)
	res := st.DraftNews(schedulerCtx(t.Context()))

	if got := maxConc.Load(); got != aiMaxConcurrent {
		t.Fatalf("max_concurrent_llm = %d, want %d", got, aiMaxConcurrent)
	}
	maxWrites := 2 * numAccounts * threadsPerAccount
	if *dataWrites > maxWrites {
		t.Fatalf("durable data.json writes = %d, want <= %d (2*A*T)", *dataWrites, maxWrites)
	}
	if len(res) != numAccounts {
		t.Fatalf("len(results) = %d, want %d: %+v", len(res), numAccounts, res)
	}
	for i, name := range accounts {
		if res[i].Account != name || res[i].Drafted != threadsPerAccount || res[i].Error != "" {
			t.Fatalf("results[%d] = %+v, want account=%s drafted=%d err=\"\"", i, res[i], name, threadsPerAccount)
		}
	}

	d := st.store.Snapshot()
	if wantPosts := numAccounts * threadsPerAccount * fakeDrafts; len(d.Posts) != wantPosts {
		t.Fatalf("len(d.Posts) = %d, want %d", len(d.Posts), wantPosts)
	}
	if len(d.AITries) != 0 {
		t.Fatalf("AITries not cleared: %v", d.AITries)
	}
	for _, it := range d.Items {
		if it.Status != ItemDrafted {
			t.Fatalf("item %s status = %q, want %q", it.ID, it.Status, ItemDrafted)
		}
	}
	states := st.sourceStatesSnapshot()
	for _, name := range accounts {
		ss := states.get(name)
		if ss.NewsCount != threadsPerAccount || len(ss.NewsDone) != threadsPerAccount {
			t.Fatalf("account %s source state: count=%d done=%d, want %d and %d",
				name, ss.NewsCount, len(ss.NewsDone), threadsPerAccount, threadsPerAccount)
		}
	}
}

// TestNewsDraftOrderAndConcurrencyCap verifies deterministic NewsResult order
// across 3 accounts with staggered latencies and confirms concurrency never
// exceeds aiMaxConcurrent, for both TickAI and POST /api/news/draft.
func TestNewsDraftOrderAndConcurrencyCap(t *testing.T) {
	accounts := []string{"first", "second", "third"}

	t.Run("TickAI", func(t *testing.T) {
		st, ai, _ := setupMultiAccountNews(t, accounts, 2)
		var inFlight, maxConc atomic.Int32
		ai.fail = func(user string) error {
			cur := inFlight.Add(1)
			recordMaxAtomic(&maxConc, cur)
			if strings.Contains(user, "News first") {
				time.Sleep(35 * time.Millisecond)
			} else {
				time.Sleep(5 * time.Millisecond)
			}
			inFlight.Add(-1)
			return nil
		}

		out := st.TickAI(t.Context())
		res, ok := out["news"].([]NewsResult)
		if !ok || len(res) != len(accounts) {
			t.Fatalf("TickAI news = %#v, want %d results", out["news"], len(accounts))
		}
		for i, name := range accounts {
			if res[i].Account != name || res[i].Drafted != 2 || res[i].Error != "" {
				t.Fatalf("TickAI news[%d] = %+v, want account=%s drafted=2", i, res[i], name)
			}
		}
		if got := maxConc.Load(); got != aiMaxConcurrent {
			t.Fatalf("max_concurrent_llm = %d, want %d", got, aiMaxConcurrent)
		}
	})

	t.Run("HTTP_POST_api_news_draft", func(t *testing.T) {
		st, ai, _ := setupMultiAccountNews(t, accounts, 2)
		var inFlight, maxConc atomic.Int32
		ai.fail = func(user string) error {
			cur := inFlight.Add(1)
			recordMaxAtomic(&maxConc, cur)
			if strings.Contains(user, "News first") {
				time.Sleep(35 * time.Millisecond)
			} else {
				time.Sleep(5 * time.Millisecond)
			}
			inFlight.Add(-1)
			return nil
		}

		h := buildHandler(st, ServeOptions{NoAuth: true})
		req := httptest.NewRequest(http.MethodPost, "http://localhost/api/news/draft", bytes.NewReader([]byte("{}")))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Origin", "http://localhost")
		req.Header.Set("X-XGrowth", "1")
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("POST /api/news/draft status = %d, body = %s", rec.Code, rec.Body.String())
		}
		var env struct {
			OK   bool         `json:"ok"`
			Data []NewsResult `json:"data"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &env); err != nil {
			t.Fatalf("decode response: %v (body=%s)", err, rec.Body.String())
		}
		if !env.OK {
			t.Fatalf("POST /api/news/draft ok=false, body=%s", rec.Body.String())
		}
		res := env.Data
		if len(res) != len(accounts) {
			t.Fatalf("len(res) = %d, want %d: %+v", len(res), len(accounts), res)
		}
		for i, name := range accounts {
			if res[i].Account != name || res[i].Drafted != 2 || res[i].Error != "" {
				t.Fatalf("HTTP res[%d] = %+v, want account=%s drafted=2", i, res[i], name)
			}
		}
		if got := maxConc.Load(); got > aiMaxConcurrent {
			t.Fatalf("max_concurrent_llm = %d, must not exceed %d", got, aiMaxConcurrent)
		}
	})
}

// TestNewsDraftConcurrentSourcesOutageLogsOnce verifies that under concurrent
// account workers, a sources.json outage logs once on transition to down, never
// calls AI, and logs once on recovery without data races.
func TestNewsDraftConcurrentSourcesOutageLogsOnce(t *testing.T) {
	accounts := []string{"a1", "a2", "a3"}
	st, ai, _ := setupMultiAccountNews(t, accounts, 2)

	var lines atomic.Int32
	st.logf = func(string, ...any) { lines.Add(1) }

	restore := breakSave(t, st.sourcesPath())
	st.DraftNews(schedulerCtx(t.Context()))
	st.DraftNews(schedulerCtx(t.Context()))
	if ai.count() != 0 || lines.Load() != 1 {
		t.Fatalf("during outage: ai calls=%d, log lines=%d; want 0 and 1", ai.count(), lines.Load())
	}

	lines.Store(0)
	restore()
	res := st.DraftNews(schedulerCtx(t.Context()))
	if len(res) != len(accounts) {
		t.Fatalf("after recovery: len(res)=%d, want %d: %+v", len(res), len(accounts), res)
	}
	for i, name := range accounts {
		if res[i].Account != name || res[i].Drafted != 2 || res[i].Error != "" {
			t.Fatalf("after recovery res[%d]=%+v, want account=%s drafted=2", i, res[i], name)
		}
	}
	if lines.Load() != 1 {
		t.Fatalf("after recovery: log lines=%d, want 1", lines.Load())
	}
}

func BenchmarkDraftNewsMultiAccount(b *testing.B) {
	const (
		numAccounts       = 2
		threadsPerAccount = 4
	)
	accounts := []string{"alpha", "beta"}

	var totalMaxConc int64
	var totalWrites int64

	origSync := syncFile
	b.Cleanup(func() { syncFile = origSync })

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		b.StopTimer()
		st, ai, _ := setupMultiAccountNews(b, accounts, threadsPerAccount)
		var inFlight, maxConc atomic.Int32
		ai.fail = func(string) error {
			cur := inFlight.Add(1)
			recordMaxAtomic(&maxConc, cur)
			time.Sleep(50 * time.Millisecond)
			inFlight.Add(-1)
			return nil
		}
		var writes atomic.Int64
		syncFile = func(f *os.File) error {
			if fi, err := f.Stat(); err == nil && !fi.IsDir() {
				if f.Name() == st.store.path+".tmp" && fi.Size() != probeSize {
					writes.Add(1)
				}
			}
			return origSync(f)
		}
		b.StartTimer()
		res := st.DraftNews(schedulerCtx(b.Context()))
		b.StopTimer()

		if len(res) != numAccounts || res[0].Drafted != threadsPerAccount || res[1].Drafted != threadsPerAccount {
			b.Fatalf("unexpected DraftNews results: %+v", res)
		}
		totalMaxConc += int64(maxConc.Load())
		totalWrites += writes.Load()
	}
	b.ReportMetric(float64(totalMaxConc)/float64(b.N), "max_concurrent_llm")
	b.ReportMetric(float64(totalWrites)/float64(b.N), "data_writes/op")
}
