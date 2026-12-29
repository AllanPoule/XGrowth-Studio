package main

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

type delayedPublishBackend struct {
	name      string
	handle    string
	meErr     error
	meDelay   time.Duration
	postDelay time.Duration
	meCalls   *atomic.Int64
	postCalls *atomic.Int64

	mu     sync.Mutex
	posted []string
}

func (b *delayedPublishBackend) Name() string {
	if b.name != "" {
		return b.name
	}
	return "agentx"
}

func (b *delayedPublishBackend) Me(ctx context.Context) (*Profile, error) {
	if b.meCalls != nil {
		b.meCalls.Add(1)
	}
	if b.meDelay > 0 {
		select {
		case <-time.After(b.meDelay):
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	if b.meErr != nil {
		return nil, b.meErr
	}
	return &Profile{ScreenName: b.handle}, nil
}

func (b *delayedPublishBackend) Post(ctx context.Context, r PostRequest) (string, error) {
	var n int64
	if b.postCalls != nil {
		n = b.postCalls.Add(1)
	}
	if b.postDelay > 0 {
		select {
		case <-time.After(b.postDelay):
		case <-ctx.Done():
			return "", ctx.Err()
		}
	}
	b.mu.Lock()
	b.posted = append(b.posted, r.Text)
	b.mu.Unlock()
	return fmt.Sprintf("tw-%s-%d", b.handle, n), nil
}

func (b *delayedPublishBackend) Search(context.Context, string, int) ([]Tweet, error) {
	return nil, nil
}
func (b *delayedPublishBackend) UserPosts(context.Context, string, int) ([]Tweet, error) {
	return nil, nil
}
func (b *delayedPublishBackend) Bookmarks(context.Context, int) ([]Tweet, error) {
	return nil, nil
}
func (b *delayedPublishBackend) Tweet(context.Context, string) (*Tweet, error) {
	return nil, nil
}

func addDuePost(t *testing.T, store *Store, id, account, text string, dueAt time.Time) {
	t.Helper()
	if err := store.Update(func(d *Data) error {
		ts := dueAt
		d.Posts = append(d.Posts, &Post{
			ID:          id,
			Account:     account,
			Kind:        "post",
			Text:        text,
			Status:      StatusScheduled,
			ScheduledAt: &ts,
			ValidatedBy: "Allan",
			ValidatedAt: &ts,
			CreatedAt:   ts,
			UpdatedAt:   ts,
		})
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

func TestPublishDueParallelAccounts(t *testing.T) {
	store, err := OpenStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	store.noFsync = true
	now := time.Date(2026, 11, 18, 12, 0, 0, 0, time.UTC)
	st := NewStudio(store)
	st.now = func() time.Time { return now }
	st.logf = func(string, ...any) {}

	const (
		meDelay   = 35 * time.Millisecond
		postDelay = 35 * time.Millisecond
	)
	var meCalls, postCalls, backendCalls atomic.Int64
	st.backendFor = func(a *Account) (XBackend, error) {
		backendCalls.Add(1)
		return &delayedPublishBackend{
			handle:    a.Handle,
			meDelay:   meDelay,
			postDelay: postDelay,
			meCalls:   &meCalls,
			postCalls: &postCalls,
		}, nil
	}

	accounts := []string{"acc1", "acc2", "acc3"}
	for _, name := range accounts {
		if err := st.SaveAccount(&Account{
			Name:       name,
			Handle:     name,
			Backend:    "agentx",
			Timezone:   "UTC",
			Slots:      []string{"09:00", "13:00", "18:00"},
			DailyLimit: 10,
		}); err != nil {
			t.Fatal(err)
		}
	}

	// Interleave posts across accounts to also verify deterministic result ordering.
	dueAt := now.Add(-time.Minute)
	var wantOrder []string
	for p := 0; p < 2; p++ {
		for _, name := range accounts {
			id := fmt.Sprintf("p_%s_%d", name, p)
			wantOrder = append(wantOrder, id)
			addDuePost(t, store, id, name, fmt.Sprintf("Texte %d pour %s", p, name), dueAt)
		}
	}

	start := time.Now()
	res := st.PublishDue(context.Background())
	elapsed := time.Since(start)

	if len(res) != len(wantOrder) {
		t.Fatalf("obtenu %d résultats, attendu %d : %+v", len(res), len(wantOrder), res)
	}
	for i, wantID := range wantOrder {
		if res[i].PostID != wantID || res[i].Status != StatusPublished {
			t.Fatalf("résultat[%d] = %+v, attendu PostID=%s published", i, res[i], wantID)
		}
	}
	if got := backendCalls.Load(); got != 3 {
		t.Fatalf("backendFor appelé %d fois, attendu 3", got)
	}
	if got := meCalls.Load(); got != 3 {
		t.Fatalf("Me appelé %d fois, attendu 3", got)
	}
	if got := postCalls.Load(); got != 6 {
		t.Fatalf("Post appelé %d fois, attendu 6", got)
	}
	// Serial time for 3 accounts × (35ms Me + 2×35ms Post) = 315ms.
	// Parallel time should be ~105ms + small overhead, well below 240ms.
	if elapsed >= 240*time.Millisecond {
		t.Fatalf("PublishDue a pris %v pour 3 comptes (attendu < 240ms en parallèle)", elapsed)
	}
}

func TestPublishDueReusesBackendAndMePerAccount(t *testing.T) {
	store, err := OpenStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	store.noFsync = true
	now := time.Date(2026, 11, 18, 12, 0, 0, 0, time.UTC)
	st := NewStudio(store)
	st.now = func() time.Time { return now }
	st.logf = func(string, ...any) {}

	var backendCalls, meCalls, postCalls atomic.Int64
	be := &delayedPublishBackend{
		handle:    "moi",
		meCalls:   &meCalls,
		postCalls: &postCalls,
	}
	st.backendFor = func(*Account) (XBackend, error) {
		backendCalls.Add(1)
		return be, nil
	}

	if err := st.SaveAccount(&Account{
		Name:       "main",
		Handle:     "moi",
		Backend:    "agentx",
		Timezone:   "UTC",
		Slots:      []string{"09:00", "13:00", "18:00"},
		DailyLimit: 10,
	}); err != nil {
		t.Fatal(err)
	}

	dueAt := now.Add(-time.Minute)
	addDuePost(t, store, "p1", "main", "premier post", dueAt)
	addDuePost(t, store, "p2", "main", "deuxième post", dueAt)
	addDuePost(t, store, "p3", "main", "troisième post", dueAt)

	res := st.PublishDue(context.Background())
	if len(res) != 3 {
		t.Fatalf("obtenu %d résultats, attendu 3 : %+v", len(res), res)
	}
	for i, id := range []string{"p1", "p2", "p3"} {
		if res[i].PostID != id || res[i].Status != StatusPublished {
			t.Fatalf("résultat[%d] = %+v", i, res[i])
		}
	}
	if got := backendCalls.Load(); got != 1 {
		t.Fatalf("backendFor appelé %d fois, attendu 1", got)
	}
	if got := meCalls.Load(); got != 1 {
		t.Fatalf("Me appelé %d fois, attendu 1", got)
	}
	if got := postCalls.Load(); got != 3 {
		t.Fatalf("Post appelé %d fois, attendu 3", got)
	}
	wantTexts := []string{"premier post", "deuxième post", "troisième post"}
	if len(be.posted) != len(wantTexts) {
		t.Fatalf("posts envoyés : %v", be.posted)
	}
	for i, want := range wantTexts {
		if be.posted[i] != want {
			t.Fatalf("ordre d'envoi[%d] = %q, attendu %q", i, be.posted[i], want)
		}
	}
}

func TestPublishDueIdentityFailureIsolatesAccount(t *testing.T) {
	t.Run("handle mismatch blocks only failing account", func(t *testing.T) {
		store, err := OpenStore(t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		store.noFsync = true
		now := time.Date(2026, 11, 18, 12, 0, 0, 0, time.UTC)
		st := NewStudio(store)
		st.now = func() time.Time { return now }
		st.logf = func(string, ...any) {}

		var badMe, badPost, goodMe, goodPost atomic.Int64
		st.backendFor = func(a *Account) (XBackend, error) {
			if a.Name == "bad" {
				return &delayedPublishBackend{
					handle:    "intrus",
					meCalls:   &badMe,
					postCalls: &badPost,
				}, nil
			}
			return &delayedPublishBackend{
				handle:    a.Handle,
				meCalls:   &goodMe,
				postCalls: &goodPost,
			}, nil
		}

		for _, name := range []string{"bad", "good"} {
			if err := st.SaveAccount(&Account{
				Name:       name,
				Handle:     name,
				Backend:    "agentx",
				Timezone:   "UTC",
				Slots:      []string{"09:00", "13:00"},
				DailyLimit: 10,
			}); err != nil {
				t.Fatal(err)
			}
		}
		dueAt := now.Add(-time.Minute)
		addDuePost(t, store, "b1", "bad", "bad 1", dueAt)
		addDuePost(t, store, "g1", "good", "good 1", dueAt)
		addDuePost(t, store, "b2", "bad", "bad 2", dueAt)
		addDuePost(t, store, "g2", "good", "good 2", dueAt)

		res := st.PublishDue(context.Background())
		if len(res) != 4 {
			t.Fatalf("obtenu %d résultats : %+v", len(res), res)
		}
		if res[0].PostID != "b1" || res[0].Status != StatusFailed || !strings.Contains(res[0].Error, "@intrus") {
			t.Fatalf("b1 inattendu : %+v", res[0])
		}
		if res[1].PostID != "g1" || res[1].Status != StatusPublished {
			t.Fatalf("g1 inattendu : %+v", res[1])
		}
		if res[2].PostID != "b2" || res[2].Status != StatusFailed || !strings.Contains(res[2].Error, "@intrus") {
			t.Fatalf("b2 inattendu : %+v", res[2])
		}
		if res[3].PostID != "g2" || res[3].Status != StatusPublished {
			t.Fatalf("g2 inattendu : %+v", res[3])
		}
		if badMe.Load() != 1 || badPost.Load() != 0 {
			t.Fatalf("bad: Me=%d Post=%d, attendu 1 et 0", badMe.Load(), badPost.Load())
		}
		if goodMe.Load() != 1 || goodPost.Load() != 2 {
			t.Fatalf("good: Me=%d Post=%d, attendu 1 et 2", goodMe.Load(), goodPost.Load())
		}
	})

	t.Run("linkedin expired token blocks only linkedin account", func(t *testing.T) {
		store, err := OpenStore(t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		store.noFsync = true
		now := time.Date(2026, 11, 18, 12, 0, 0, 0, time.UTC)
		st := NewStudio(store)
		st.now = func() time.Time { return now }
		st.logf = func(string, ...any) {}

		var liMe, liPost, xMe, xPost atomic.Int64
		st.backendFor = func(a *Account) (XBackend, error) {
			if isLinkedIn(a) {
				return &delayedPublishBackend{
					name:      "linkedin",
					meErr:     errLinkedInExpired,
					meCalls:   &liMe,
					postCalls: &liPost,
				}, nil
			}
			return &delayedPublishBackend{
				handle:    a.Handle,
				meCalls:   &xMe,
				postCalls: &xPost,
			}, nil
		}

		if err := st.SaveAccount(&Account{
			Name:       "pro",
			Platform:   PlatformLinkedIn,
			Line:       "perso",
			Backend:    "linkedin",
			Timezone:   "UTC",
			Slots:      []string{"09:00", "13:00"},
			DailyLimit: 10,
		}); err != nil {
			t.Fatal(err)
		}
		if err := st.SaveAccount(&Account{
			Name:       "main",
			Handle:     "moi",
			Backend:    "agentx",
			Timezone:   "UTC",
			Slots:      []string{"09:00"},
			DailyLimit: 10,
		}); err != nil {
			t.Fatal(err)
		}

		dueAt := now.Add(-time.Minute)
		if err := store.Update(func(d *Data) error {
			ts := dueAt
			d.Posts = append(d.Posts,
				&Post{ID: "li1", Account: "pro", Kind: "post", Line: "perso", Text: "Post LinkedIn 1", Status: StatusScheduled, ScheduledAt: &ts, ValidatedBy: "Allan", ValidatedAt: &ts, CreatedAt: ts, UpdatedAt: ts},
				&Post{ID: "x1", Account: "main", Kind: "post", Text: "Post X 1", Status: StatusScheduled, ScheduledAt: &ts, ValidatedBy: "Allan", ValidatedAt: &ts, CreatedAt: ts, UpdatedAt: ts},
				&Post{ID: "li2", Account: "pro", Kind: "post", Line: "perso", Text: "Post LinkedIn 2", Status: StatusScheduled, ScheduledAt: &ts, ValidatedBy: "Allan", ValidatedAt: &ts, CreatedAt: ts, UpdatedAt: ts},
			)
			return nil
		}); err != nil {
			t.Fatal(err)
		}

		res := st.PublishDue(context.Background())
		if len(res) != 3 {
			t.Fatalf("obtenu %d résultats : %+v", len(res), res)
		}
		if res[0].PostID != "li1" || res[0].Status != "skipped" || !strings.Contains(res[0].Error, "expiré") {
			t.Fatalf("li1 inattendu : %+v", res[0])
		}
		if res[1].PostID != "x1" || res[1].Status != StatusPublished {
			t.Fatalf("x1 inattendu : %+v", res[1])
		}
		if res[2].PostID != "li2" || res[2].Status != "skipped" || !strings.Contains(res[2].Error, "expiré") {
			t.Fatalf("li2 inattendu : %+v", res[2])
		}
		if liMe.Load() != 1 || liPost.Load() != 0 {
			t.Fatalf("linkedin: Me=%d Post=%d, attendu 1 et 0", liMe.Load(), liPost.Load())
		}
		if xMe.Load() != 1 || xPost.Load() != 1 {
			t.Fatalf("x: Me=%d Post=%d, attendu 1 et 1", xMe.Load(), xPost.Load())
		}
		snap := store.Snapshot()
		if snap.Post("li1").Status != StatusScheduled || snap.Post("li2").Status != StatusScheduled {
			t.Fatalf("les posts LinkedIn expirés doivent rester scheduled : %s, %s", snap.Post("li1").Status, snap.Post("li2").Status)
		}
	})
}

func TestPublishDueFreshIdentityAcrossRuns(t *testing.T) {
	store, err := OpenStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	store.noFsync = true
	now := time.Date(2026, 11, 18, 12, 0, 0, 0, time.UTC)
	st := NewStudio(store)
	st.now = func() time.Time { return now }
	st.logf = func(string, ...any) {}

	var meCalls, postCalls atomic.Int64
	currentHandle := "moi"
	st.backendFor = func(*Account) (XBackend, error) {
		return &delayedPublishBackend{
			handle:    currentHandle,
			meCalls:   &meCalls,
			postCalls: &postCalls,
		}, nil
	}
	if err := st.SaveAccount(&Account{
		Name:       "main",
		Handle:     "moi",
		Backend:    "agentx",
		Timezone:   "UTC",
		Slots:      []string{"09:00"},
		DailyLimit: 10,
	}); err != nil {
		t.Fatal(err)
	}

	dueAt := now.Add(-time.Minute)
	addDuePost(t, store, "p1", "main", "premier", dueAt)
	if res := st.PublishDue(context.Background()); len(res) != 1 || res[0].Status != StatusPublished {
		t.Fatalf("passage 1 : %+v", res)
	}

	// Le compte connecté change entre deux passages : la vérification doit être refaite.
	currentHandle = "autre"
	addDuePost(t, store, "p2", "main", "second", dueAt)
	res := st.PublishDue(context.Background())
	if len(res) != 1 || res[0].Status != StatusFailed || !strings.Contains(res[0].Error, "@autre") {
		t.Fatalf("passage 2 : %+v", res)
	}
	if meCalls.Load() != 2 || postCalls.Load() != 1 {
		t.Fatalf("Me=%d Post=%d, attendu 2 et 1", meCalls.Load(), postCalls.Load())
	}
}

func TestPublishDueDailyCapEnforcedWithinAccount(t *testing.T) {
	store, err := OpenStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	store.noFsync = true
	now := time.Date(2026, 11, 18, 12, 0, 0, 0, time.UTC)
	st := NewStudio(store)
	st.now = func() time.Time { return now }
	st.logf = func(string, ...any) {}

	var meCalls, postCalls atomic.Int64
	st.backendFor = func(a *Account) (XBackend, error) {
		return &delayedPublishBackend{
			handle:    a.Handle,
			meCalls:   &meCalls,
			postCalls: &postCalls,
		}, nil
	}
	if err := st.SaveAccount(&Account{
		Name:       "main",
		Handle:     "moi",
		Backend:    "agentx",
		Timezone:   "UTC",
		Slots:      []string{"09:00", "13:00"},
		DailyLimit: 2,
	}); err != nil {
		t.Fatal(err)
	}

	dueAt := now.Add(-time.Minute)
	addDuePost(t, store, "p1", "main", "post 1", dueAt)
	addDuePost(t, store, "p2", "main", "post 2", dueAt)
	addDuePost(t, store, "p3", "main", "post 3", dueAt)

	res := st.PublishDue(context.Background())
	if len(res) != 3 {
		t.Fatalf("obtenu %d résultats : %+v", len(res), res)
	}
	if res[0].Status != StatusPublished || res[1].Status != StatusPublished || res[2].Status != "skipped" {
		t.Fatalf("statuts inattendus : %+v", res)
	}
	if meCalls.Load() != 1 || postCalls.Load() != 2 {
		t.Fatalf("Me=%d Post=%d, attendu 1 et 2", meCalls.Load(), postCalls.Load())
	}
}

// BenchmarkPublishDueMultiAccount mesure PublishDue sur 3 comptes × 3 posts dus
// avec une latence simulée sur Me et Post (noFsync pour isoler la latence réseau).
func BenchmarkPublishDueMultiAccount(b *testing.B) {
	const (
		numAccounts = 3
		postsPerAcc = 3
		meDelay     = 15 * time.Millisecond
		postDelay   = 15 * time.Millisecond
	)
	now := time.Date(2026, 11, 18, 12, 0, 0, 0, time.UTC)
	dueAt := now.Add(-time.Minute)

	var totalMe, totalBackend atomic.Int64
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		b.StopTimer()
		store, err := OpenStore(b.TempDir())
		if err != nil {
			b.Fatal(err)
		}
		store.noFsync = true
		st := NewStudio(store)
		st.now = func() time.Time { return now }
		st.logf = func(string, ...any) {}
		st.backendFor = func(a *Account) (XBackend, error) {
			totalBackend.Add(1)
			return &delayedPublishBackend{
				handle:    a.Handle,
				meDelay:   meDelay,
				postDelay: postDelay,
				meCalls:   &totalMe,
			}, nil
		}
		for a := 1; a <= numAccounts; a++ {
			name := fmt.Sprintf("acc%d", a)
			if err := st.SaveAccount(&Account{
				Name:       name,
				Handle:     name,
				Backend:    "agentx",
				Timezone:   "UTC",
				Slots:      []string{"09:00", "13:00", "18:00"},
				DailyLimit: 10,
			}); err != nil {
				b.Fatal(err)
			}
		}
		if err := store.Update(func(d *Data) error {
			for p := 0; p < postsPerAcc; p++ {
				for a := 1; a <= numAccounts; a++ {
					name := fmt.Sprintf("acc%d", a)
					id := fmt.Sprintf("p_%s_%d", name, p)
					t := dueAt
					d.Posts = append(d.Posts, &Post{
						ID:          id,
						Account:     name,
						Kind:        "post",
						Text:        fmt.Sprintf("Post %d pour %s", p, name),
						Status:      StatusScheduled,
						ScheduledAt: &t,
						ValidatedBy: "Allan",
						ValidatedAt: &t,
						CreatedAt:   t,
						UpdatedAt:   t,
					})
				}
			}
			return nil
		}); err != nil {
			b.Fatal(err)
		}
		b.StartTimer()

		res := st.PublishDue(context.Background())

		b.StopTimer()
		if len(res) != numAccounts*postsPerAcc {
			b.Fatalf("obtenu %d résultats, attendu %d", len(res), numAccounts*postsPerAcc)
		}
		for _, r := range res {
			if r.Status != StatusPublished {
				b.Fatalf("statut inattendu : %+v", r)
			}
		}
	}
	b.ReportMetric(float64(totalMe.Load())/float64(b.N), "me-calls/op")
	b.ReportMetric(float64(totalBackend.Load())/float64(b.N), "backend-calls/op")
}
