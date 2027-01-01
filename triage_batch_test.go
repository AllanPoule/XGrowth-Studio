package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// latencyTrackingAI simulates realistic AI latency, tracks concurrent in-flight
// calls, keeps every item whose text mentions "keep", and echoes item angles.
type latencyTrackingAI struct {
	delay time.Duration

	inFlight       atomic.Int32
	maxConcurrency atomic.Int32
	totalCalls     atomic.Int32

	mu           sync.Mutex
	draftPrompts []string
}

func (a *latencyTrackingAI) JSON(ctx context.Context, _, user string, schema map[string]any, out any) error {
	a.totalCalls.Add(1)
	cur := a.inFlight.Add(1)
	for {
		prev := a.maxConcurrency.Load()
		if cur <= prev || a.maxConcurrency.CompareAndSwap(prev, cur) {
			break
		}
	}
	defer a.inFlight.Add(-1)

	if a.delay > 0 {
		t := time.NewTimer(a.delay)
		select {
		case <-t.C:
		case <-ctx.Done():
			t.Stop()
			return ctx.Err()
		}
	}

	props := schema["properties"].(map[string]any)
	if props["drafts"] != nil {
		a.mu.Lock()
		a.draftPrompts = append(a.draftPrompts, user)
		a.mu.Unlock()
		resp := map[string]any{
			"drafts": []map[string]string{
				{"text": "Brouillon généré", "rationale": "r1"},
			},
		}
		b, _ := json.Marshal(resp)
		return json.Unmarshal(b, out)
	}

	var results []map[string]any
	for _, part := range strings.Split(user, `<contenu_x id="`)[1:] {
		id := part[:strings.Index(part, `"`)]
		keep := strings.Contains(part, "keep-me")
		score := 3.0
		angle := ""
		if keep {
			score = 9.0
			angle = "angle-" + id
		}
		results = append(results, map[string]any{
			"id":     id,
			"score":  score,
			"keep":   keep,
			"reason": "reason-" + id,
			"angle":  angle,
		})
	}
	b, _ := json.Marshal(map[string]any{"results": results})
	return json.Unmarshal(b, out)
}

func setupTriageBatchStudio(tb testing.TB, accounts []string, itemsPerAccount, keptPerAccount int, autoDraft bool, ai AI) (*Studio, *atomic.Int64, *atomic.Int64) {
	tb.Helper()
	dir := tb.TempDir()
	store, err := OpenStore(dir)
	if err != nil {
		tb.Fatal(err)
	}
	now := time.Date(2026, 11, 18, 9, 0, 0, 0, time.UTC)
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
			DailyLimit: 5,
			AutoTriage: true,
			AutoDraft:  autoDraft,
		}); err != nil {
			tb.Fatal(err)
		}
	}

	if err := store.Update(func(d *Data) error {
		d.Settings.MaxItemsPerRun = 40
		for _, name := range accounts {
			kept := 0
			for i := range itemsPerAccount {
				text := fmt.Sprintf("skip-me %s-%02d", name, i)
				// Interleave kept items evenly across 20-item batches.
				if kept < keptPerAccount && (i*keptPerAccount)/itemsPerAccount == kept {
					text = fmt.Sprintf("keep-me %s-%02d", name, i)
					kept++
				}
				d.Items = append(d.Items, &Item{
					ID:        fmt.Sprintf("%s_it_%02d", name, i),
					Account:   name,
					Source:    "watch:user:src",
					Text:      text,
					Status:    ItemPending,
					FetchedAt: now.Add(time.Duration(i) * time.Second),
				})
			}
		}
		return nil
	}); err != nil {
		tb.Fatal(err)
	}

	// Instrument durable data.json writes and fsync calls after setup.
	var dataWrites, fsyncs atomic.Int64
	origSync := syncFile
	tb.Cleanup(func() { syncFile = origSync })
	syncFile = func(f *os.File) error {
		fsyncs.Add(1)
		if filepath.Clean(f.Name()) == filepath.Clean(store.path+".tmp") {
			dataWrites.Add(1)
		}
		return origSync(f)
	}
	return st, &dataWrites, &fsyncs
}

func assertTriageBatchMetrics(t *testing.T, maxConc int32, writes, fsyncs int64, wantConc int32, wantWrites, wantFsyncs int64) {
	t.Helper()
	if maxConc != wantConc {
		t.Fatalf("max_concurrency = %d, want %d", maxConc, wantConc)
	}
	if writes != wantWrites {
		t.Fatalf("data_json_writes = %d, want %d", writes, wantWrites)
	}
	if fsyncs != wantFsyncs {
		t.Fatalf("fsyncs = %d, want %d", fsyncs, wantFsyncs)
	}
}

func TestTriagePendingBatchWritesAndConcurrency(t *testing.T) {
	t.Run("onlyAuto_2x20", func(t *testing.T) {
		ai := &latencyTrackingAI{delay: 100 * time.Millisecond}
		st, writes, fsyncs := setupTriageBatchStudio(t, []string{"acc1", "acc2"}, 20, 10, true, ai)

		start := time.Now()
		res := st.TriagePending(schedulerCtx(context.Background()), "", true, false)
		elapsed := time.Since(start)

		if len(res) != 2 || res[0].Account != "acc1" || res[1].Account != "acc2" {
			t.Fatalf("unexpected account ordering: %+v", res)
		}
		for _, r := range res {
			if r.Triaged != 20 || r.Kept != 10 || r.Drafted != 10 || r.Error != "" {
				t.Fatalf("unexpected result for %s: %+v", r.Account, r)
			}
		}

		assertTriageBatchMetrics(t, ai.maxConcurrency.Load(), writes.Load(), fsyncs.Load(), 2, 6, 12)

		// Baseline serial 2x20 auto run took 2.742s (22 calls * 100ms + 44 durable writes).
		// Require at least a 35% wall-clock reduction (< 1.78s).
		const baseline2x20 = 2742 * time.Millisecond
		maxAllowed := time.Duration(float64(baseline2x20) * 0.65)
		if elapsed > maxAllowed {
			t.Fatalf("elapsed = %v, want <= %v (at least 35%% faster than %v)", elapsed, maxAllowed, baseline2x20)
		}

		// Verify deterministic Post creation order matching kept order and ItemDrafted status.
		snap := st.store.Snapshot()
		var gotSources []string
		for _, p := range snap.Posts {
			gotSources = append(gotSources, p.SourceItem)
		}
		var wantSources []string
		for _, acc := range []string{"acc1", "acc2"} {
			for i := 0; i < 20; i += 2 {
				wantSources = append(wantSources, fmt.Sprintf("%s_it_%02d", acc, i))
			}
		}
		if !slices.Equal(gotSources, wantSources) {
			t.Fatalf("post source order = %v, want %v", gotSources, wantSources)
		}
		for _, id := range wantSources {
			if it := snap.Item(id); it == nil || it.Status != ItemDrafted {
				t.Fatalf("item %s status = %+v, want %s", id, it, ItemDrafted)
			}
		}
		// Verify Angle written during triage was visible in the post-triage snapshot.
		for _, prompt := range ai.draftPrompts {
			if !strings.Contains(prompt, "Angle suggéré au tri : angle-") {
				t.Fatalf("draft prompt missing triaged angle: %s", prompt)
			}
		}
	})

	t.Run("onlyAuto_2x40", func(t *testing.T) {
		ai := &latencyTrackingAI{delay: 15 * time.Millisecond}
		st, writes, fsyncs := setupTriageBatchStudio(t, []string{"acc1", "acc2"}, 40, 20, true, ai)

		res := st.TriagePending(schedulerCtx(context.Background()), "", true, false)
		if len(res) != 2 || res[0].Drafted != 20 || res[1].Drafted != 20 {
			t.Fatalf("unexpected results: %+v", res)
		}
		assertTriageBatchMetrics(t, ai.maxConcurrency.Load(), writes.Load(), fsyncs.Load(), 2, 12, 24)
	})

	t.Run("manual_2x20", func(t *testing.T) {
		ai := &latencyTrackingAI{delay: 15 * time.Millisecond}
		st, writes, fsyncs := setupTriageBatchStudio(t, []string{"acc1", "acc2"}, 20, 10, false, ai)

		res := st.TriagePending(context.Background(), "", false, true)
		if len(res) != 2 || res[0].Drafted != 10 || res[1].Drafted != 10 {
			t.Fatalf("unexpected results: %+v", res)
		}
		assertTriageBatchMetrics(t, ai.maxConcurrency.Load(), writes.Load(), fsyncs.Load(), 2, 4, 8)
	})
}

// TestTriagePendingWaveCircuitBreaker verifies that after a single failure at the
// end of wave 1 (draftFails == 1), wave 2 shrinks to size 1 (maxDraftFails - 1)
// so a consecutive failure stops immediately without launching extra AI calls.
func TestTriagePendingWaveCircuitBreaker(t *testing.T) {
	e := newEnv(t)
	e.pending(t, "agent1", "agent2", "agent3", "agent4", "agent5")

	var inFlight, wave2Max atomic.Int32
	var attempted []string
	var mu sync.Mutex

	e.ai.fail = func(user string) error {
		if strings.HasPrefix(user, "Trie ces contenus") {
			return nil
		}
		cur := inFlight.Add(1)
		defer inFlight.Add(-1)

		var id string
		for _, cand := range []string{"agent1", "agent2", "agent3", "agent4", "agent5"} {
			if strings.Contains(user, "Contenu "+cand) {
				id = cand
				break
			}
		}
		mu.Lock()
		attempted = append(attempted, id)
		mu.Unlock()

		if id == "agent3" {
			// Record concurrency while wave 2 (agent3) is executing.
			for {
				prev := wave2Max.Load()
				if cur <= prev || wave2Max.CompareAndSwap(prev, cur) {
					break
				}
			}
		}
		time.Sleep(10 * time.Millisecond)

		// agent1 succeeds, agent2 fails (draftFails=1), agent3 fails (draftFails=2 -> stop).
		if id == "agent2" || id == "agent3" {
			return errDown
		}
		return nil
	}

	r := e.st.TriagePending(schedulerCtx(context.Background()), "main", true, true)
	if len(r) != 1 || r[0].Triaged != 5 || r[0].Kept != 5 || r[0].Drafted != 1 {
		t.Fatalf("unexpected result: %+v", r)
	}
	if wave2Max.Load() != 1 {
		t.Fatalf("wave 2 concurrency = %d, want 1 when draftFails == 1", wave2Max.Load())
	}
	if len(attempted) != 3 {
		t.Fatalf("expected exactly 3 draft attempts (agent1, agent2, agent3), got %v", attempted)
	}
	for _, id := range attempted {
		if id == "agent4" || id == "agent5" {
			t.Fatalf("circuit breaker should have stopped before %s; attempted=%v", id, attempted)
		}
	}
	if got := len(e.logLines("rédaction arrêtée")); got != 1 {
		t.Fatalf("expected 1 circuit-breaker warning log, got %d: %v", got, e.logLines("brouillon"))
	}
}

// TestTriagePendingRegressionThresholds confirms that serial concurrency (1) or
// per-item durable writes fail the target thresholds for 2x20 auto-triage.
func TestTriagePendingRegressionThresholds(t *testing.T) {
	check := func(maxConc int32, writes, fsyncs int64) error {
		if maxConc < aiMaxConcurrent {
			return fmt.Errorf("concurrency %d < %d", maxConc, aiMaxConcurrent)
		}
		if writes > 6 {
			return fmt.Errorf("writes %d > 6", writes)
		}
		if fsyncs > 12 {
			return fmt.Errorf("fsyncs %d > 12", fsyncs)
		}
		return nil
	}
	if err := check(1, 6, 12); err == nil {
		t.Fatal("expected concurrency 1 to fail threshold check")
	}
	if err := check(2, 44, 88); err == nil {
		t.Fatal("expected per-item writes (44) to fail threshold check")
	}
	if err := check(2, 6, 12); err != nil {
		t.Fatalf("expected batched concurrent metrics to pass, got %v", err)
	}
}

func BenchmarkTriagePendingAutoDraft(b *testing.B) {
	var totalWrites, totalFsyncs int64
	var maxConc int32
	for range b.N {
		b.StopTimer()
		ai := &latencyTrackingAI{delay: 5 * time.Millisecond}
		st, writes, fsyncs := setupTriageBatchStudio(b, []string{"acc1", "acc2"}, 20, 10, true, ai)
		b.StartTimer()

		res := st.TriagePending(schedulerCtx(context.Background()), "", true, false)

		b.StopTimer()
		if len(res) != 2 || res[0].Drafted != 10 || res[1].Drafted != 10 {
			b.Fatalf("unexpected benchmark result: %+v", res)
		}
		totalWrites += writes.Load()
		totalFsyncs += fsyncs.Load()
		if c := ai.maxConcurrency.Load(); c > maxConc {
			maxConc = c
		}
	}
	b.ReportMetric(float64(totalWrites)/float64(b.N), "data-writes/op")
	b.ReportMetric(float64(totalFsyncs)/float64(b.N), "fsyncs/op")
	b.ReportMetric(float64(maxConc), "max-concurrency")
}
