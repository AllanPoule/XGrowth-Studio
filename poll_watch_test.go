package main

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

type parallelWatchBackend struct {
	*fakeX
	name        string
	delay       time.Duration
	onCall      func(ctx context.Context, kind, val string) ([]Tweet, error)
	inFlight    atomic.Int64
	maxInFlight atomic.Int64
}

func (b *parallelWatchBackend) Name() string {
	if b.name != "" {
		return b.name
	}
	return "xapi"
}

func (b *parallelWatchBackend) track(ctx context.Context, kind, val string) ([]Tweet, error) {
	cur := b.inFlight.Add(1)
	for {
		prev := b.maxInFlight.Load()
		if cur <= prev || b.maxInFlight.CompareAndSwap(prev, cur) {
			break
		}
	}
	defer b.inFlight.Add(-1)

	if b.delay > 0 {
		select {
		case <-time.After(b.delay):
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	if b.onCall != nil {
		return b.onCall(ctx, kind, val)
	}
	return []Tweet{tw("t_"+val, val, "post from "+val)}, nil
}

func (b *parallelWatchBackend) Search(ctx context.Context, q string, _ int) ([]Tweet, error) {
	return b.track(ctx, "search", q)
}

func (b *parallelWatchBackend) UserPosts(ctx context.Context, h string, _ int) ([]Tweet, error) {
	return b.track(ctx, "user", h)
}

func TestPollWatchBoundedConcurrencyAndSpeedup(t *testing.T) {
	cases := []struct {
		name      string
		backend   string
		targets   int
		wantLimit int64
		delay     time.Duration
	}{
		{name: "xapi", backend: "xapi", targets: 12, wantLimit: watchConcurrencyXAPI, delay: 25 * time.Millisecond},
		{name: "agentx", backend: "agentx", targets: 6, wantLimit: watchConcurrencyAgentX, delay: 25 * time.Millisecond},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			e := newEnv(t)
			e.st.store.noFsync = true
			be := &parallelWatchBackend{fakeX: e.x, name: tc.backend, delay: tc.delay}
			e.st.backendFor = func(*Account) (XBackend, error) { return be, nil }

			for i := 0; i < tc.targets; i++ {
				if _, err := e.st.AddWatch("main", "user", fmt.Sprintf("@u%d", i), 60); err != nil {
					t.Fatal(err)
				}
			}

			start := time.Now()
			res := e.st.PollWatch(context.Background(), "", true)
			elapsed := time.Since(start)

			if len(res) != tc.targets {
				t.Fatalf("got %d results, want %d", len(res), tc.targets)
			}
			for i, r := range res {
				if r.Error != "" || r.Added != 1 {
					t.Fatalf("result[%d] = %+v, want Added=1 Error=\"\"", i, r)
				}
			}
			maxSeen := be.maxInFlight.Load()
			if maxSeen > tc.wantLimit {
				t.Fatalf("max in-flight = %d, exceeds limit %d", maxSeen, tc.wantLimit)
			}
			if maxSeen < 2 {
				t.Fatalf("max in-flight = %d, expected parallel execution (>1)", maxSeen)
			}
			serialFloor := time.Duration(tc.targets) * tc.delay
			if elapsed >= serialFloor {
				t.Fatalf("elapsed %v >= serial baseline %v (expected parallel speedup)", elapsed, serialFloor)
			}
		})
	}
}

func TestPollWatchXAPICachedUserIDs(t *testing.T) {
	e := newEnv(t)
	e.st.store.noFsync = true

	const targets = 6
	for i := 0; i < targets; i++ {
		if _, err := e.st.AddWatch("main", "user", fmt.Sprintf("@user%d", i), 60); err != nil {
			t.Fatal(err)
		}
	}

	var mu sync.Mutex
	var paths []string

	// Use xapiServe-style helper that allocates a fresh xapiBackend per PollWatch call
	// (matching production BackendFor).
	makeBackend := func() *xapiBackend {
		b, _ := xapiServe(t, func(r *http.Request) (int, string) {
			mu.Lock()
			paths = append(paths, r.URL.Path)
			mu.Unlock()
			switch {
			case strings.HasPrefix(r.URL.Path, "/2/users/by/username/"):
				handle := strings.TrimPrefix(r.URL.Path, "/2/users/by/username/")
				return 200, fmt.Sprintf(`{"data":{"id":"id_%s"}}`, handle)
			case strings.HasPrefix(r.URL.Path, "/2/users/") && strings.HasSuffix(r.URL.Path, "/tweets"):
				id := strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, "/2/users/"), "/tweets")
				return 200, fmt.Sprintf(`{"data":[{"id":"tw_%s","text":"hello %s","author_id":"%s"}],"includes":{"users":[{"id":"%s","username":"%s","name":"%s"}]}}`,
					id, id, id, id, id, id)
			default:
				return 404, `{}`
			}
		})
		return b
	}
	e.st.backendFor = func(*Account) (XBackend, error) { return makeBackend(), nil }

	// Pass 1: 2W HTTP requests (W username lookups + W tweets fetches).
	res1 := e.st.PollWatch(context.Background(), "", true)
	if len(res1) != targets {
		t.Fatalf("pass 1: got %d results, want %d", len(res1), targets)
	}
	for i, r := range res1 {
		if r.Error != "" || r.Added != 1 {
			t.Fatalf("pass 1 result[%d] = %+v", i, r)
		}
	}
	if len(paths) != 2*targets {
		t.Fatalf("pass 1 HTTP requests = %d, want %d (%v)", len(paths), 2*targets, paths)
	}

	// Verify WatchTarget.UserID is persisted to disk.
	reloaded, err := OpenStore(filepath.Dir(e.st.store.path))
	if err != nil {
		t.Fatal(err)
	}
	for i, w := range reloaded.Snapshot().Account("main").Watch {
		wantID := fmt.Sprintf("id_user%d", i)
		if w.UserID != wantID {
			t.Fatalf("watch[%d].UserID = %q, want %q", i, w.UserID, wantID)
		}
	}

	// Pass 2: fresh xapiBackend, W HTTP requests only (zero username lookups).
	paths = nil
	res2 := e.st.PollWatch(context.Background(), "", true)
	if len(res2) != targets {
		t.Fatalf("pass 2: got %d results, want %d", len(res2), targets)
	}
	for i, r := range res2 {
		if r.Error != "" {
			t.Fatalf("pass 2 result[%d] error: %s", i, r.Error)
		}
	}
	if len(paths) != targets {
		t.Fatalf("pass 2 HTTP requests = %d, want %d (%v)", len(paths), targets, paths)
	}
	for _, p := range paths {
		if strings.HasPrefix(p, "/2/users/by/username/") {
			t.Fatalf("pass 2 unexpectedly performed username lookup: %s", p)
		}
	}
}

func TestPollWatchXAPIUserID404InvalidatesAndReResolvesOnce(t *testing.T) {
	t.Run("re-resolves on 404 and updates cached ID", func(t *testing.T) {
		e := newEnv(t)
		e.st.store.noFsync = true
		if _, err := e.st.AddWatch("main", "user", "@alice", 60); err != nil {
			t.Fatal(err)
		}
		_ = e.st.store.Update(func(d *Data) error {
			d.Account("main").Watch[0].UserID = "stale_id"
			return nil
		})

		var mu sync.Mutex
		var paths []string
		e.st.backendFor = func(*Account) (XBackend, error) {
			b, _ := xapiServe(t, func(r *http.Request) (int, string) {
				mu.Lock()
				paths = append(paths, r.URL.Path)
				mu.Unlock()
				switch r.URL.Path {
				case "/2/users/stale_id/tweets":
					return 404, `{"title":"Not Found"}`
				case "/2/users/by/username/alice":
					return 200, `{"data":{"id":"fresh_id"}}`
				case "/2/users/fresh_id/tweets":
					return 200, `{"data":[{"id":"tw_fresh","text":"re-resolved","author_id":"fresh_id"}],"includes":{"users":[{"id":"fresh_id","username":"alice","name":"Alice"}]}}`
				default:
					return 500, `{}`
				}
			})
			return b, nil
		}

		res := e.st.PollWatch(context.Background(), "", true)
		if len(res) != 1 || res[0].Error != "" || res[0].Added != 1 {
			t.Fatalf("unexpected result: %+v", res)
		}
		wantPaths := []string{
			"/2/users/stale_id/tweets",
			"/2/users/by/username/alice",
			"/2/users/fresh_id/tweets",
		}
		if len(paths) != len(wantPaths) {
			t.Fatalf("paths = %v, want %v", paths, wantPaths)
		}
		for i := range wantPaths {
			if paths[i] != wantPaths[i] {
				t.Fatalf("path[%d] = %q, want %q", i, paths[i], wantPaths[i])
			}
		}
		if got := e.st.store.Snapshot().Account("main").Watch[0].UserID; got != "fresh_id" {
			t.Fatalf("cached UserID = %q, want fresh_id", got)
		}
	})

	t.Run("clears cached ID if re-resolution fails", func(t *testing.T) {
		e := newEnv(t)
		e.st.store.noFsync = true
		if _, err := e.st.AddWatch("main", "user", "@gone", 60); err != nil {
			t.Fatal(err)
		}
		_ = e.st.store.Update(func(d *Data) error {
			d.Account("main").Watch[0].UserID = "stale_id"
			return nil
		})

		e.st.backendFor = func(*Account) (XBackend, error) {
			b, _ := xapiServe(t, func(r *http.Request) (int, string) {
				return 404, `{"title":"Not Found"}`
			})
			return b, nil
		}

		res := e.st.PollWatch(context.Background(), "", true)
		if len(res) != 1 || res[0].Error == "" {
			t.Fatalf("expected error result, got %+v", res)
		}
		if got := e.st.store.Snapshot().Account("main").Watch[0].UserID; got != "" {
			t.Fatalf("cached UserID = %q, want empty after failed re-resolution", got)
		}
	})

	t.Run("preserves cached ID on non-404 errors", func(t *testing.T) {
		e := newEnv(t)
		e.st.store.noFsync = true
		if _, err := e.st.AddWatch("main", "user", "@alice", 60); err != nil {
			t.Fatal(err)
		}
		_ = e.st.store.Update(func(d *Data) error {
			d.Account("main").Watch[0].UserID = "keep_id"
			return nil
		})

		var lookups atomic.Int64
		e.st.backendFor = func(*Account) (XBackend, error) {
			b, _ := xapiServe(t, func(r *http.Request) (int, string) {
				if strings.HasPrefix(r.URL.Path, "/2/users/by/username/") {
					lookups.Add(1)
				}
				return 429, `{"title":"Too Many Requests"}`
			})
			return b, nil
		}

		res := e.st.PollWatch(context.Background(), "", true)
		if len(res) != 1 || res[0].Error == "" {
			t.Fatalf("expected 429 error, got %+v", res)
		}
		if lookups.Load() != 0 {
			t.Fatalf("unexpected username lookup on HTTP 429")
		}
		if got := e.st.store.Snapshot().Account("main").Watch[0].UserID; got != "keep_id" {
			t.Fatalf("cached UserID = %q, want keep_id", got)
		}
	})
}

func TestPollWatchBatchedSingleSaveAndZeroWhenIdle(t *testing.T) {
	e := newEnv(t)
	e.st.store.noFsync = true
	if err := e.st.SaveAccount(&Account{Name: "second", Handle: "@second", Backend: "dryrun", Timezone: "UTC", Slots: []string{"09:00"}, DailyLimit: 2}); err != nil {
		t.Fatal(err)
	}
	for _, acc := range []string{"main", "second"} {
		for i := 0; i < 5; i++ {
			if _, err := e.st.AddWatch(acc, "user", fmt.Sprintf("@%s_u%d", acc, i), 60); err != nil {
				t.Fatal(err)
			}
		}
	}
	be := &parallelWatchBackend{fakeX: e.x, name: "xapi"}
	e.st.backendFor = func(*Account) (XBackend, error) { return be, nil }

	before := e.st.store.saves.Load()
	res := e.st.PollWatch(context.Background(), "", true)
	after := e.st.store.saves.Load()

	if len(res) != 10 {
		t.Fatalf("got %d results, want 10", len(res))
	}
	if saves := after - before; saves != 1 {
		t.Fatalf("PollWatch executed %d saves for 10 targets across 2 accounts, want 1", saves)
	}

	// Second call with force=false: no targets due -> zero saves.
	beforeIdle := e.st.store.saves.Load()
	idleRes := e.st.PollWatch(context.Background(), "", false)
	afterIdle := e.st.store.saves.Load()

	if len(idleRes) != 0 {
		t.Fatalf("expected 0 results when idle, got %+v", idleRes)
	}
	if saves := afterIdle - beforeIdle; saves != 0 {
		t.Fatalf("idle PollWatch executed %d saves, want 0", saves)
	}
}

func TestPollWatchDeterministicOrderAndPartialFailures(t *testing.T) {
	e := newEnv(t)
	e.st.store.noFsync = true

	targets := []struct {
		kind string
		val  string
	}{
		{"user", "@slow"},
		{"search", "fail1"},
		{"user", "@fast"},
		{"search", "fail2"},
		{"user", "@mid"},
	}
	for _, tg := range targets {
		if _, err := e.st.AddWatch("main", tg.kind, tg.val, 60); err != nil {
			t.Fatal(err)
		}
	}

	be := &parallelWatchBackend{
		fakeX: e.x,
		name:  "xapi",
		onCall: func(_ context.Context, kind, val string) ([]Tweet, error) {
			switch val {
			case "slow":
				time.Sleep(40 * time.Millisecond)
				return []Tweet{tw("shared", "slow", "shared tweet"), tw("t0", "slow", "from slow")}, nil
			case "fail1":
				time.Sleep(10 * time.Millisecond)
				return nil, ownError{errors.New("boom 1")}
			case "fast":
				return []Tweet{tw("shared", "fast", "shared tweet dup"), tw("t2", "fast", "from fast")}, nil
			case "fail2":
				time.Sleep(5 * time.Millisecond)
				return nil, ownError{errors.New("boom 2")}
			case "mid":
				time.Sleep(20 * time.Millisecond)
				return []Tweet{tw("t4", "mid", "from mid")}, nil
			default:
				return nil, nil
			}
		},
	}
	e.st.backendFor = func(*Account) (XBackend, error) { return be, nil }

	res := e.st.PollWatch(context.Background(), "", true)
	if len(res) != 5 {
		t.Fatalf("got %d results, want 5", len(res))
	}

	wantSources := []string{
		"watch:user:slow",
		"watch:search:fail1",
		"watch:user:fast",
		"watch:search:fail2",
		"watch:user:mid",
	}
	wantAdded := []int{2, 0, 1, 0, 1}
	wantErrs := []string{"", "boom 1", "", "boom 2", ""}

	for i := range wantSources {
		if res[i].Source != wantSources[i] || res[i].Added != wantAdded[i] || res[i].Error != wantErrs[i] {
			t.Fatalf("res[%d] = %+v, want source=%q added=%d err=%q", i, res[i], wantSources[i], wantAdded[i], wantErrs[i])
		}
	}

	snap := e.st.store.Snapshot()
	for i, w := range snap.Account("main").Watch {
		if w.LastPolled.IsZero() {
			t.Fatalf("watch[%d] (%s) LastPolled was not updated", i, w.Value)
		}
	}

	// Verify shared tweet was attributed to target 0 ("watch:user:slow") in serial order.
	var sharedSrc string
	for _, it := range snap.Items {
		if it.TweetID == "shared" {
			sharedSrc = it.Source
		}
	}
	if sharedSrc != "watch:user:slow" {
		t.Fatalf("shared tweet attributed to %q, want watch:user:slow", sharedSrc)
	}

	// Verify error logs appear in deterministic target order (fail1 before fail2).
	var errLogs []string
	for _, l := range snap.Log {
		if l.Level == "error" && strings.Contains(l.Message, "veille ") {
			errLogs = append(errLogs, l.Message)
		}
	}
	if len(errLogs) != 2 || !strings.Contains(errLogs[0], "fail1") || !strings.Contains(errLogs[1], "fail2") {
		t.Fatalf("error logs out of order: %v", errLogs)
	}
}

func TestPollWatchContextCancellation(t *testing.T) {
	e := newEnv(t)
	e.st.store.noFsync = true
	for i := 0; i < 8; i++ {
		if _, err := e.st.AddWatch("main", "user", fmt.Sprintf("@u%d", i), 60); err != nil {
			t.Fatal(err)
		}
	}

	be := &parallelWatchBackend{
		fakeX: e.x,
		name:  "xapi",
		onCall: func(ctx context.Context, _, _ string) ([]Tweet, error) {
			<-ctx.Done()
			return nil, ctx.Err()
		},
	}
	e.st.backendFor = func(*Account) (XBackend, error) { return be, nil }

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()

	start := time.Now()
	res := e.st.PollWatch(ctx, "", true)
	elapsed := time.Since(start)

	if elapsed > 500*time.Millisecond {
		t.Fatalf("PollWatch took %v after context cancellation", elapsed)
	}
	if len(res) != 8 {
		t.Fatalf("got %d results, want 8", len(res))
	}
	for i, r := range res {
		if r.Error == "" {
			t.Fatalf("res[%d] expected context error, got nil", i)
		}
	}
}

func BenchmarkPollWatchParallel(b *testing.B) {
	store, err := OpenStore(b.TempDir())
	if err != nil {
		b.Fatal(err)
	}
	store.noFsync = true
	s := NewStudio(store)
	if err := s.SaveAccount(&Account{Name: "main", Handle: "@main", Backend: "xapi", Timezone: "UTC", Slots: []string{"09:00"}, DailyLimit: 2}); err != nil {
		b.Fatal(err)
	}
	for i := 0; i < 8; i++ {
		if _, err := s.AddWatch("main", "user", fmt.Sprintf("@u%d", i), 60); err != nil {
			b.Fatal(err)
		}
	}
	be := &parallelWatchBackend{fakeX: &fakeX{}, name: "xapi", delay: 10 * time.Millisecond}
	s.backendFor = func(*Account) (XBackend, error) { return be, nil }

	ctx := context.Background()
	b.ResetTimer()
	for b.Loop() {
		s.PollWatch(ctx, "", true)
	}
}
