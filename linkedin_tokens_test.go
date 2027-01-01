package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"
)

func hookLiReads(t *testing.T, fn func(path string) ([]byte, error)) {
	t.Helper()
	orig := liReadFile
	t.Cleanup(func() { liReadFile = orig })
	liReadFile = fn
}

func countLiReads(t *testing.T, target string) *int {
	t.Helper()
	n := 0
	orig := liReadFile
	hookLiReads(t, func(path string) ([]byte, error) {
		if path == target {
			n++
		}
		return orig(path)
	})
	return &n
}

func countLiWrites(t *testing.T) *int {
	t.Helper()
	n := 0
	orig := liSyncFile
	t.Cleanup(func() { liSyncFile = orig })
	liSyncFile = func(f *os.File) error {
		n++
		return orig(f)
	}
	return &n
}

func setupMultiLinkedInEnv(t *testing.T, accounts []struct {
	name    string
	backend string
	life    time.Duration
	connect bool
}) *env {
	t.Helper()
	e := newEnv(t)
	e.st.logf = func(string, ...any) {}
	for _, a := range accounts {
		if err := e.st.SaveAccount(&Account{
			Name:     a.name,
			Platform: "linkedin",
			Line:     "perso",
			Backend:  a.backend,
			Timezone: "UTC",
			Slots:    []string{"09:00"},
		}); err != nil {
			t.Fatal(err)
		}
	}
	if err := e.st.liTokens().update(func(f *liFile) {
		for i, a := range accounts {
			if !a.connect {
				continue
			}
			f.Accounts[liKey(a.name)] = &liToken{
				AccessToken: fmt.Sprintf("%s-%d", fakeToken, i),
				ExpiresAt:   e.now.Add(a.life),
				PersonID:    fmt.Sprintf("sub-%d", i),
				DisplayName: "User " + a.name,
				ConnectedAt: e.now.Add(-24 * time.Hour),
			}
		}
	}); err != nil {
		t.Fatal(err)
	}
	return e
}

func TestLinkedInStateReadsTokenFileOnce(t *testing.T) {
	e := setupMultiLinkedInEnv(t, []struct {
		name    string
		backend string
		life    time.Duration
		connect bool
	}{
		{"li-ok", "linkedin", 30 * 24 * time.Hour, true},
		{"li-expiring", "linkedin", 5 * 24 * time.Hour, true},
		{"li-expired", "linkedin", -2 * time.Hour, true},
		{"li-disconn", "linkedin", 0, false},
		{"li-manual", "manual", 0, false},
	})
	srv := liServer(t, e)
	reads := countLiReads(t, e.st.liTokens().path())

	// GET /api/state: 1 read across both linkedinStates and ControlReport
	resp, err := http.Get(srv.URL + "/api/state")
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /api/state: status %d", resp.StatusCode)
	}
	if *reads != 1 {
		t.Fatalf("GET /api/state read linkedin.json %d times, want 1", *reads)
	}
	noLeak(t, "/api/state", string(body))

	var payload struct {
		Data struct {
			Linkedin struct {
				Accounts map[string]LinkedInState `json:"accounts"`
			} `json:"linkedin"`
			Control ControlReport `json:"control"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		t.Fatal(err)
	}
	wantStates := map[string]string{
		"li-ok":       "connected",
		"li-expiring": "expiring",
		"li-expired":  "expired",
		"li-disconn":  "disconnected",
		"li-manual":   "disconnected",
	}
	for name, want := range wantStates {
		if got := payload.Data.Linkedin.Accounts[name].State; got != want {
			t.Errorf("linkedin.accounts[%s].state = %q, want %q", name, got, want)
		}
	}
	issueStates := map[string]string{}
	for _, ci := range payload.Data.Control.Connections {
		issueStates[ci.Account] = ci.State
	}
	for name, want := range map[string]string{
		"li-expiring": "expiring",
		"li-expired":  "expired",
		"li-disconn":  "disconnected",
	} {
		if got := issueStates[name]; got != want {
			t.Errorf("control.connections[%s] = %q, want %q", name, got, want)
		}
	}
	if _, ok := issueStates["li-ok"]; ok {
		t.Errorf("li-ok should not appear in control.connections")
	}

	// GET /api/control: 1 read
	*reads = 0
	code, _ := getJSON(t, noRedirect, srv.URL+"/api/control")
	if code != http.StatusOK || *reads != 1 {
		t.Fatalf("GET /api/control: code=%d reads=%d, want 200 and 1", code, *reads)
	}

	// GET /api/linkedin/status: 1 read
	*reads = 0
	code, _ = getJSON(t, noRedirect, srv.URL+"/api/linkedin/status")
	if code != http.StatusOK || *reads != 1 {
		t.Fatalf("GET /api/linkedin/status: code=%d reads=%d, want 200 and 1", code, *reads)
	}

	// Direct calls (used by CLI linkedin status and ControlReport callers): 1 read each
	*reads = 0
	_ = e.st.linkedinStates(e.st.store.Snapshot())
	if *reads != 1 {
		t.Fatalf("linkedinStates read linkedin.json %d times, want 1", *reads)
	}
	*reads = 0
	_ = e.st.ControlReport(e.st.store.Snapshot())
	if *reads != 1 {
		t.Fatalf("ControlReport read linkedin.json %d times, want 1", *reads)
	}

	// Refresh on disk is visible immediately on the next GET /api/state (no stale cache)
	if err := e.st.liTokens().update(func(f *liFile) {
		f.Accounts[liKey("li-expired")].ExpiresAt = e.now.Add(60 * 24 * time.Hour)
	}); err != nil {
		t.Fatal(err)
	}
	*reads = 0
	resp2, err := http.Get(srv.URL + "/api/state")
	if err != nil {
		t.Fatal(err)
	}
	body2, _ := io.ReadAll(resp2.Body)
	resp2.Body.Close()
	if *reads != 1 {
		t.Fatalf("second GET /api/state read linkedin.json %d times, want 1", *reads)
	}
	if err := json.Unmarshal(body2, &payload); err != nil {
		t.Fatal(err)
	}
	if got := payload.Data.Linkedin.Accounts["li-expired"].State; got != "connected" {
		t.Fatalf("refreshed token state = %q, want connected", got)
	}

	// Corrupt linkedin.json: returns disconnected without crashing or leaking file content
	corruptMarker := "CORRUPT-SECRET-MARKER-" + fakeToken
	if err := os.WriteFile(e.st.liTokens().path(), []byte("{not-json "+corruptMarker), 0o600); err != nil {
		t.Fatal(err)
	}
	*reads = 0
	resp3, err := http.Get(srv.URL + "/api/state")
	if err != nil {
		t.Fatal(err)
	}
	body3, _ := io.ReadAll(resp3.Body)
	resp3.Body.Close()
	if resp3.StatusCode != http.StatusOK || *reads != 1 {
		t.Fatalf("corrupt linkedin.json: status=%d reads=%d, want 200 and 1", resp3.StatusCode, *reads)
	}
	if strings.Contains(string(body3), corruptMarker) {
		t.Fatal("corrupt linkedin.json content leaked into /api/state")
	}
	noLeak(t, "corrupt /api/state", string(body3))
	if err := json.Unmarshal(body3, &payload); err != nil {
		t.Fatal(err)
	}
	for name := range wantStates {
		if got := payload.Data.Linkedin.Accounts[name].State; got != "disconnected" {
			t.Errorf("corrupt file: %s state = %q, want disconnected", name, got)
		}
	}
}

func TestLinkedInExpiryWatchBatchesUpdates(t *testing.T) {
	e := setupMultiLinkedInEnv(t, []struct {
		name    string
		backend string
		life    time.Duration
		connect bool
	}{
		{"li-healthy", "linkedin", 30 * 24 * time.Hour, true},
		{"li-d14", "linkedin", 10 * 24 * time.Hour, true},
		{"li-d3", "linkedin", 2 * 24 * time.Hour, true},
		{"li-expired", "linkedin", -time.Hour, true},
	})

	reads := countLiReads(t, e.st.liTokens().path())
	liWrites := countLiWrites(t)
	dataWrites := countDataWrites(t, e.st.store)

	logged := e.st.LinkedInExpiryWatch()
	if logged != 3 {
		t.Fatalf("LinkedInExpiryWatch() = %d, want 3", logged)
	}
	if *liWrites != 1 {
		t.Fatalf("linkedin.json writes = %d, want 1", *liWrites)
	}
	if *dataWrites != 1 {
		t.Fatalf("data.json writes = %d, want 1", *dataWrites)
	}

	warns := 0
	for _, l := range e.st.store.Snapshot().Log {
		if l.Level == "warn" && strings.Contains(l.Message, "jeton LinkedIn") {
			warns++
			noLeak(t, "expiry log", l.Message)
		}
	}
	if warns != 3 {
		t.Fatalf("warning log entries = %d, want 3", warns)
	}

	// Idle watch: 1 read, 0 writes
	*reads = 0
	*liWrites = 0
	*dataWrites = 0
	if got := e.st.LinkedInExpiryWatch(); got != 0 {
		t.Fatalf("idle LinkedInExpiryWatch() = %d, want 0", got)
	}
	if *reads != 1 || *liWrites != 0 || *dataWrites != 0 {
		t.Fatalf("idle watch I/O: reads=%d liWrites=%d dataWrites=%d, want 1, 0, 0", *reads, *liWrites, *dataWrites)
	}
}

func TestLinkedInExpiryWatchConcurrentAdvanceAndRefresh(t *testing.T) {
	e := setupMultiLinkedInEnv(t, []struct {
		name    string
		backend string
		life    time.Duration
		connect bool
	}{
		{"li-advanced", "linkedin", 5 * 24 * time.Hour, true},
		{"li-refreshed", "linkedin", 5 * 24 * time.Hour, true},
		{"li-still-due", "linkedin", 5 * 24 * time.Hour, true},
	})

	target := e.st.liTokens().path()
	origRead := liReadFile
	readCount := 0
	hookLiReads(t, func(path string) ([]byte, error) {
		b, err := origRead(path)
		if path != target || err != nil {
			return b, err
		}
		readCount++
		if readCount == 1 {
			// Simulate another process updating linkedin.json after the snapshot read
			// and before LinkedInExpiryWatch acquires .linkedin.lock.
			var f liFile
			if uErr := json.Unmarshal(b, &f); uErr != nil {
				t.Fatal(uErr)
			}
			f.Accounts[liKey("li-advanced")].AlertLevel = liAlertLevel(5 * 24 * time.Hour)
			f.Accounts[liKey("li-refreshed")].ExpiresAt = e.now.Add(60 * 24 * time.Hour)
			f.Accounts[liKey("li-refreshed")].AlertLevel = 0
			updated, mErr := json.MarshalIndent(&f, "", "  ")
			if mErr != nil {
				t.Fatal(mErr)
			}
			if wErr := os.WriteFile(target, updated, 0o600); wErr != nil {
				t.Fatal(wErr)
			}
		}
		return b, nil
	})

	logged := e.st.LinkedInExpiryWatch()
	if logged != 1 {
		t.Fatalf("LinkedInExpiryWatch() = %d, want 1", logged)
	}
	var warnMsgs []string
	for _, l := range e.st.store.Snapshot().Log {
		if l.Level == "warn" && strings.Contains(l.Message, "jeton LinkedIn") {
			warnMsgs = append(warnMsgs, l.Message)
			noLeak(t, "concurrent expiry log", l.Message)
		}
	}
	if len(warnMsgs) != 1 || !strings.Contains(warnMsgs[0], "li-still-due") {
		t.Fatalf("expected single warning for li-still-due, got %v", warnMsgs)
	}

	// Second scenario: all candidates are resolved concurrently before lock acquisition -> 0 data.json writes.
	e2 := setupMultiLinkedInEnv(t, []struct {
		name    string
		backend string
		life    time.Duration
		connect bool
	}{
		{"li-only", "linkedin", 5 * 24 * time.Hour, true},
	})
	target2 := e2.st.liTokens().path()
	readCount2 := 0
	hookLiReads(t, func(path string) ([]byte, error) {
		b, err := origRead(path)
		if path != target2 || err != nil {
			return b, err
		}
		readCount2++
		if readCount2 == 1 {
			var f liFile
			_ = json.Unmarshal(b, &f)
			f.Accounts[liKey("li-only")].AlertLevel = liAlertLevel(5 * 24 * time.Hour)
			updated, _ := json.MarshalIndent(&f, "", "  ")
			_ = os.WriteFile(target2, updated, 0o600)
		}
		return b, nil
	})
	dataWrites2 := countDataWrites(t, e2.st.store)
	if got := e2.st.LinkedInExpiryWatch(); got != 0 {
		t.Fatalf("all-resolved LinkedInExpiryWatch() = %d, want 0", got)
	}
	if *dataWrites2 != 0 {
		t.Fatalf("all-resolved watch wrote data.json %d times, want 0", *dataWrites2)
	}
}

func TestLinkedInExpiryWatchWriteFailureLogsNoWarnings(t *testing.T) {
	e := setupMultiLinkedInEnv(t, []struct {
		name    string
		backend string
		life    time.Duration
		connect bool
	}{
		{"li-1", "linkedin", 5 * 24 * time.Hour, true},
		{"li-2", "linkedin", 2 * 24 * time.Hour, true},
		{"li-3", "linkedin", -time.Hour, true},
	})

	var logfMsgs []string
	e.st.logf = func(format string, args ...any) {
		logfMsgs = append(logfMsgs, fmt.Sprintf(format, args...))
	}

	origSync := liSyncFile
	t.Cleanup(func() { liSyncFile = origSync })
	liSyncFile = func(*os.File) error { return errors.New("simulated fsync failure") }

	dataWrites := countDataWrites(t, e.st.store)

	if got := e.st.LinkedInExpiryWatch(); got != 0 {
		t.Fatalf("LinkedInExpiryWatch() on write failure = %d, want 0", got)
	}
	if *dataWrites != 0 {
		t.Fatalf("data.json writes on failure = %d, want 0", *dataWrites)
	}
	for _, l := range e.st.store.Snapshot().Log {
		if l.Level == "warn" && strings.Contains(l.Message, "jeton LinkedIn") {
			t.Fatalf("unexpected warning logged after write failure: %q", l.Message)
		}
	}
	if len(logfMsgs) != 1 || !strings.Contains(logfMsgs[0], "linkedin.json") {
		t.Fatalf("expected failure logf message, got %v", logfMsgs)
	}
	noLeak(t, "logf", strings.Join(logfMsgs, "\n"))
}

func benchLinkedInStudio(b *testing.B, accounts int, life time.Duration) (*Studio, *time.Time) {
	b.Helper()
	store, err := OpenStore(b.TempDir())
	if err != nil {
		b.Fatal(err)
	}
	now := time.Date(2026, 11, 18, 8, 0, 0, 0, time.UTC)
	st := NewStudio(store)
	st.now = func() time.Time { return now }
	st.logf = func(string, ...any) {}
	for i := range accounts {
		name := fmt.Sprintf("li-%02d", i)
		if err := st.SaveAccount(&Account{
			Name:     name,
			Platform: "linkedin",
			Line:     "perso",
			Backend:  "linkedin",
			Timezone: "UTC",
			Slots:    []string{"09:00"},
		}); err != nil {
			b.Fatal(err)
		}
	}
	if err := st.liTokens().update(func(f *liFile) {
		for i := range accounts {
			name := fmt.Sprintf("li-%02d", i)
			f.Accounts[liKey(name)] = &liToken{
				AccessToken: fmt.Sprintf("FAKE-BENCH-TOKEN-%02d", i),
				ExpiresAt:   now.Add(life),
				PersonID:    fmt.Sprintf("person-%02d", i),
				DisplayName: fmt.Sprintf("LinkedIn User %02d", i),
				ConnectedAt: now.Add(-10 * 24 * time.Hour),
			}
		}
	}); err != nil {
		b.Fatal(err)
	}
	return st, &now
}

func BenchmarkLinkedInTokens(b *testing.B) {
	for _, n := range []int{3, 10} {
		b.Run(fmt.Sprintf("StatePath/L=%d", n), func(b *testing.B) {
			st, _ := benchLinkedInStudio(b, n, 30*24*time.Hour)
			h := buildHandler(st, ServeOptions{NoAuth: true})
			b.ReportAllocs()
			b.ResetTimer()
			for b.Loop() {
				req := httptest.NewRequest(http.MethodGet, "http://localhost/api/state", nil)
				w := httptest.NewRecorder()
				h.ServeHTTP(w, req)
				if w.Code != http.StatusOK {
					b.Fatalf("GET /api/state: status %d", w.Code)
				}
			}
		})

		b.Run(fmt.Sprintf("ExpiryWatchIdle/L=%d", n), func(b *testing.B) {
			st, _ := benchLinkedInStudio(b, n, 30*24*time.Hour)
			b.ReportAllocs()
			b.ResetTimer()
			for b.Loop() {
				if got := st.LinkedInExpiryWatch(); got != 0 {
					b.Fatalf("expected 0 alerts, got %d", got)
				}
			}
		})

		b.Run(fmt.Sprintf("ExpiryWatchAlertBurst/L=%d", n), func(b *testing.B) {
			st, _ := benchLinkedInStudio(b, n, 6*24*time.Hour)
			b.ReportAllocs()
			b.ResetTimer()
			for b.Loop() {
				b.StopTimer()
				if err := st.liTokens().update(func(f *liFile) {
					for _, tok := range f.Accounts {
						tok.AlertLevel = 0
					}
				}); err != nil {
					b.Fatal(err)
				}
				b.StartTimer()
				if got := st.LinkedInExpiryWatch(); got != n {
					b.Fatalf("expected %d alerts, got %d", n, got)
				}
			}
		})
	}
}
