package main

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"
)

func waitDetectInflight() {
	for {
		detectMu.Lock()
		c := detectInflight
		detectMu.Unlock()
		if c == nil {
			return
		}
		<-c.done
	}
}

func resetDetectState(t *testing.T) {
	t.Helper()
	waitDetectInflight()
	detectMu.Lock()
	detectCache = nil
	detectAt = time.Time{}
	detectMu.Unlock()
	t.Cleanup(func() {
		waitDetectInflight()
		detectMu.Lock()
		detectCache = nil
		detectAt = time.Time{}
		detectMu.Unlock()
	})
}

func seedDetectCache(version string, at time.Time) {
	ps := cloneProviders(providerCatalog)
	for i := range ps {
		if ps[i].ID == "codex" {
			ps[i].Available = true
			ps[i].Path = "/fake/codex"
			ps[i].Version = version
		}
	}
	detectMu.Lock()
	detectCache = ps
	detectAt = at
	detectMu.Unlock()
}

func findProvider(ps []ProviderInfo, id string) *ProviderInfo {
	for i := range ps {
		if ps[i].ID == id {
			return &ps[i]
		}
	}
	return nil
}

func countLines(t *testing.T, path string) int {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return 0
		}
		t.Fatal(err)
	}
	s := strings.TrimSpace(string(b))
	if s == "" {
		return 0
	}
	return len(strings.Split(s, "\n"))
}

func waitForFile(t *testing.T, path string, timeout time.Duration) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if _, err := os.Stat(path); err == nil {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s", path)
}

// TestDetectProvidersSWRDoesNotBlockDuringForceRefresh is a regression test
// that fails if detectMu is held across CLI subprocess execution.
func TestDetectProvidersSWRDoesNotBlockDuringForceRefresh(t *testing.T) {
	resetDetectState(t)

	startedFile := filepath.Join(t.TempDir(), "started")
	fakeCLI(t, "codex", "touch "+startedFile+"\nsleep 0.3\necho 'codex-cli 2.0.0'\n")
	seedDetectCache("codex-cli 1.0.0", time.Now())

	forceDone := make(chan []ProviderInfo, 1)
	go func() {
		forceDone <- DetectProviders(true)
	}()

	waitForFile(t, startedFile, 2*time.Second)

	start := time.Now()
	got := DetectProviders(false)
	elapsed := time.Since(start)
	if elapsed >= 100*time.Millisecond {
		t.Fatalf("DetectProviders(false) blocked during active force refresh: %v", elapsed)
	}
	if p := findProvider(got, "codex"); p == nil || !p.Available || p.Version != "codex-cli 1.0.0" {
		t.Fatalf("expected cached snapshot during refresh, got %+v", p)
	}

	fresh := <-forceDone
	if p := findProvider(fresh, "codex"); p == nil || !p.Available || p.Version != "codex-cli 2.0.0" {
		t.Fatalf("expected fresh snapshot from force refresh, got %+v", p)
	}

	after := DetectProviders(false)
	if p := findProvider(after, "codex"); p == nil || p.Version != "codex-cli 2.0.0" {
		t.Fatalf("expected updated cache after refresh, got %+v", p)
	}
}

func TestDetectProvidersStaleWhileRevalidateLaunchesSingleBackgroundRefresh(t *testing.T) {
	resetDetectState(t)

	countFile := filepath.Join(t.TempDir(), "invocations")
	fakeCLI(t, "codex", "echo 1 >> "+countFile+"\nsleep 0.15\necho 'codex-cli 2.0.0'\n")
	seedDetectCache("codex-cli 1.0.0", time.Now().Add(-2*time.Minute))

	const callers = 10
	startBarrier := make(chan struct{})
	var wg sync.WaitGroup
	results := make([][]ProviderInfo, callers)
	durations := make([]time.Duration, callers)

	for i := 0; i < callers; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			<-startBarrier
			t0 := time.Now()
			results[idx] = DetectProviders(false)
			durations[idx] = time.Since(t0)
		}(i)
	}
	close(startBarrier)
	wg.Wait()

	for i := 0; i < callers; i++ {
		if durations[i] >= 100*time.Millisecond {
			t.Errorf("caller %d blocked on stale read: %v", i, durations[i])
		}
		if p := findProvider(results[i], "codex"); p == nil || p.Version != "codex-cli 1.0.0" {
			t.Errorf("caller %d expected stale snapshot, got %+v", i, p)
		}
	}

	waitDetectInflight()

	if n := countLines(t, countFile); n != 1 {
		t.Fatalf("expected exactly 1 background refresh invocation, got %d", n)
	}
	if p := findProvider(DetectProviders(false), "codex"); p == nil || p.Version != "codex-cli 2.0.0" {
		t.Fatalf("expected refreshed version after background SWR, got %+v", p)
	}
}

func TestDetectProvidersColdCacheSingleflight(t *testing.T) {
	resetDetectState(t)

	countFile := filepath.Join(t.TempDir(), "invocations")
	fakeCLI(t, "codex", "echo 1 >> "+countFile+"\nsleep 0.15\necho 'codex-cli 3.0.0'\n")

	const callers = 10
	startBarrier := make(chan struct{})
	var wg sync.WaitGroup
	results := make([][]ProviderInfo, callers)

	for i := 0; i < callers; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			<-startBarrier
			results[idx] = DetectProviders(false)
		}(i)
	}
	close(startBarrier)
	wg.Wait()

	if n := countLines(t, countFile); n != 1 {
		t.Fatalf("expected exactly 1 cold-cache CLI invocation, got %d", n)
	}
	for i := 0; i < callers; i++ {
		if p := findProvider(results[i], "codex"); p == nil || !p.Available || p.Version != "codex-cli 3.0.0" {
			t.Fatalf("caller %d unexpected codex info: %+v", i, p)
		}
		if !reflect.DeepEqual(results[0], results[i]) {
			t.Fatalf("caller %d received different slice than caller 0", i)
		}
	}

	// Mutating one returned slice must not affect other returned slices or cached reads.
	results[0][0].Version = "mutated"
	if results[1][0].Version == "mutated" {
		t.Fatal("callers shared underlying slice memory")
	}
	if DetectProviders(false)[0].Version == "mutated" {
		t.Fatal("mutating caller slice corrupted detectCache")
	}
}

func TestDetectProvidersConcurrentForceRefreshSingleflight(t *testing.T) {
	resetDetectState(t)

	countFile := filepath.Join(t.TempDir(), "invocations")
	fakeCLI(t, "codex", "echo 1 >> "+countFile+"\nsleep 0.15\necho 'codex-cli 4.0.0'\n")

	const callers = 5
	startBarrier := make(chan struct{})
	var wg sync.WaitGroup
	results := make([][]ProviderInfo, callers)

	for i := 0; i < callers; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			<-startBarrier
			results[idx] = DetectProviders(true)
		}(i)
	}
	close(startBarrier)
	wg.Wait()

	if n := countLines(t, countFile); n != 1 {
		t.Fatalf("expected exactly 1 forced-refresh CLI invocation, got %d", n)
	}
	for i := 0; i < callers; i++ {
		if p := findProvider(results[i], "codex"); p == nil || p.Version != "codex-cli 4.0.0" {
			t.Fatalf("caller %d unexpected codex info: %+v", i, p)
		}
	}
}

func TestDetectProvidersDefensiveCopy(t *testing.T) {
	resetDetectState(t)

	fakeCLI(t, "codex", "echo 'codex-cli 1.2.3'\n")
	first := DetectProviders(true)
	for i := range first {
		first[i].Version = "corrupted"
		first[i].Available = false
	}

	second := DetectProviders(false)
	if p := findProvider(second, "codex"); p == nil || !p.Available || p.Version != "codex-cli 1.2.3" {
		t.Fatalf("cached slice was mutated by caller: %+v", p)
	}
}

func TestDetectProvidersContextCancellation(t *testing.T) {
	t.Run("forced_refresh_warm_cache", func(t *testing.T) {
		resetDetectState(t)

		startedFile := filepath.Join(t.TempDir(), "started")
		fakeCLI(t, "codex", "touch "+startedFile+"\nsleep 0.3\necho 'codex-cli 2.0.0'\n")
		seedDetectCache("codex-cli 1.0.0", time.Now())

		bgDone := make(chan []ProviderInfo, 1)
		go func() {
			bgDone <- DetectProvidersContext(context.Background(), true)
		}()
		waitForFile(t, startedFile, 2*time.Second)

		ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
		defer cancel()
		start := time.Now()
		early := DetectProvidersContext(ctx, true)
		elapsed := time.Since(start)

		if elapsed >= 200*time.Millisecond {
			t.Fatalf("canceled DetectProvidersContext took too long: %v", elapsed)
		}
		if p := findProvider(early, "codex"); p == nil || p.Version != "codex-cli 1.0.0" {
			t.Fatalf("expected cached fallback on cancel, got %+v", p)
		}

		// Detached probe must still complete for the other waiter.
		fresh := <-bgDone
		if p := findProvider(fresh, "codex"); p == nil || p.Version != "codex-cli 2.0.0" {
			t.Fatalf("other waiter did not receive fresh probe result: %+v", p)
		}
	})

	t.Run("cold_cache", func(t *testing.T) {
		resetDetectState(t)

		fakeCLI(t, "codex", "sleep 0.3\necho 'codex-cli 5.0.0'\n")

		ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
		defer cancel()
		start := time.Now()
		early := DetectProvidersContext(ctx, false)
		elapsed := time.Since(start)

		if elapsed >= 200*time.Millisecond {
			t.Fatalf("canceled cold DetectProvidersContext took too long: %v", elapsed)
		}
		if len(early) != len(providerCatalog) {
			t.Fatalf("expected %d providers on cold cancel fallback, got %d", len(providerCatalog), len(early))
		}
		for i, want := range providerCatalog {
			if early[i].ID != want.ID {
				t.Fatalf("provider %d ID = %q, want %q", i, early[i].ID, want.ID)
			}
		}

		// Detached probe finishes and populates cache cleanly.
		waitDetectInflight()
		if p := findProvider(DetectProviders(false), "codex"); p == nil || p.Version != "codex-cli 5.0.0" {
			t.Fatalf("expected cache populated after detached probe, got %+v", p)
		}
	})

	t.Run("already_canceled", func(t *testing.T) {
		resetDetectState(t)

		countFile := filepath.Join(t.TempDir(), "invocations")
		fakeCLI(t, "codex", "echo 1 >> "+countFile+"\necho 'codex-cli 9.0.0'\n")
		seedDetectCache("codex-cli 1.0.0", time.Now())

		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		got := DetectProvidersContext(ctx, true)
		if p := findProvider(got, "codex"); p == nil || p.Version != "codex-cli 1.0.0" {
			t.Fatalf("expected cached fallback for pre-canceled ctx, got %+v", p)
		}
		if n := countLines(t, countFile); n != 0 {
			t.Fatalf("expected 0 subprocess invocations for pre-canceled ctx, got %d", n)
		}
	})
}

func TestDetectProvidersHTTPContextCancellation(t *testing.T) {
	resetDetectState(t)

	fakeCLI(t, "codex", "sleep 0.4\necho 'codex-cli 6.0.0'\n")
	t.Setenv("XGROWTH_HOME", t.TempDir())
	store, err := OpenStore(homeDir())
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(buildHandler(NewStudio(store), ServeOptions{NoAuth: true}))
	defer srv.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, srv.URL+"/api/providers?refresh=1", nil)
	if err != nil {
		t.Fatal(err)
	}

	start := time.Now()
	resp, err := srv.Client().Do(req)
	elapsed := time.Since(start)
	if resp != nil {
		resp.Body.Close()
	}
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("expected context.DeadlineExceeded, got err=%v", err)
	}
	if elapsed >= 250*time.Millisecond {
		t.Fatalf("HTTP request did not exit promptly on cancel: %v", elapsed)
	}
}

func TestDetectProvidersSubprocessTimeout2s(t *testing.T) {
	resetDetectState(t)

	// exec replaces /bin/sh so exec.CommandContext kills sleep directly at 2s.
	fakeCLI(t, "codex", "exec sleep 10\n")

	start := time.Now()
	ps := DetectProviders(true)
	elapsed := time.Since(start)

	if elapsed < 1800*time.Millisecond || elapsed >= 4500*time.Millisecond {
		t.Fatalf("expected ~2s subprocess timeout, took %v", elapsed)
	}
	if p := findProvider(ps, "codex"); p == nil || !p.Available || p.Version != "" {
		t.Fatalf("expected available codex with empty version after timeout, got %+v", p)
	}
}

// BenchmarkConcurrentStateAndProvidersDuringRefresh measures GET /api/state and
// GET /api/providers latency while a slow GET /api/providers?refresh=1 is active.
func BenchmarkConcurrentStateAndProvidersDuringRefresh(b *testing.B) {
	dir := b.TempDir()
	startedFile := filepath.Join(dir, "refresh-started")
	script := "#!/bin/sh\ntouch " + startedFile + "\nsleep 0.15\necho 'codex-cli 1.0.0'\n"
	if err := os.WriteFile(filepath.Join(dir, "codex"), []byte(script), 0o755); err != nil {
		b.Fatal(err)
	}
	b.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	b.Setenv("XGROWTH_HOME", b.TempDir())

	store, err := OpenStore(homeDir())
	if err != nil {
		b.Fatal(err)
	}
	srv := httptest.NewServer(buildHandler(NewStudio(store), ServeOptions{NoAuth: true}))
	defer srv.Close()

	client := srv.Client()

	// Warm the provider cache first.
	resp, err := client.Get(srv.URL + "/api/providers?refresh=1")
	if err != nil {
		b.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		b.Fatalf("warm refresh status: %d", resp.StatusCode)
	}
	_ = os.Remove(startedFile)

	// Keep a slow ?refresh=1 active in the background during the benchmark.
	stop := make(chan struct{})
	refreshDone := make(chan struct{})
	go func() {
		defer close(refreshDone)
		for {
			select {
			case <-stop:
				return
			default:
			}
			r, err := client.Get(srv.URL + "/api/providers?refresh=1")
			if err == nil {
				r.Body.Close()
			}
		}
	}()

	// Wait until the first background refresh subprocess has actually started.
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if _, err := os.Stat(startedFile); err == nil {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}

	b.ResetTimer()
	for _, endpoint := range []string{"/api/state", "/api/providers"} {
		b.Run(endpoint, func(b *testing.B) {
			for i := 0; i < b.N; i++ {
				r, err := client.Get(srv.URL + endpoint)
				if err != nil {
					b.Fatal(err)
				}
				r.Body.Close()
				if r.StatusCode != http.StatusOK {
					b.Fatalf("%s status: %d", endpoint, r.StatusCode)
				}
			}
		})
	}
	b.StopTimer()

	close(stop)
	<-refreshDone
}
