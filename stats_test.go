package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// countingX compte les relevés de tweet et peut les faire échouer.
type countingX struct {
	fakeX
	tweetCalls int
	tweetErr   error
	noViews    bool
	followers  int
}

func (c *countingX) Tweet(ctx context.Context, id string) (*Tweet, error) {
	c.tweetCalls++
	if c.tweetErr != nil {
		return nil, c.tweetErr
	}
	t, _ := c.fakeX.Tweet(ctx, id)
	if c.noViews {
		t.Metrics.Views = 0
	}
	return t, nil
}
func (c *countingX) Me(context.Context) (*Profile, error) {
	return &Profile{FollowersCount: c.followers}, nil
}

func statsEnv(t *testing.T) (*env, *countingX) {
	e := newEnv(t)
	x := &countingX{followers: 100}
	e.st.backendFor = func(*Account) (XBackend, error) { return x, nil }
	return e, x
}

func addPublished(t *testing.T, e *env, id string, ago time.Duration, m *Metrics, mut func(*Post)) {
	t.Helper()
	pub := e.now.Add(-ago)
	p := &Post{ID: id, Account: "main", Kind: "post", Text: "texte " + id, Status: StatusPublished, PublishedAt: &pub, TweetID: "77" + id, Metrics: m}
	if mut != nil {
		mut(p)
	}
	_ = e.st.store.Update(func(d *Data) error { d.Posts = append(d.Posts, p); return nil })
}

func TestCatchUpBeyond14Days(t *testing.T) {
	e, x := statsEnv(t)
	day := 24 * time.Hour
	// 20 jours, jamais relevé : rattrapage
	addPublished(t, e, "never", 20*day, nil, nil)
	// 20 jours, seulement une mesure précoce (1 h après) : rattrapage
	addPublished(t, e, "early", 20*day, &Metrics{Views: 10, UpdatedAt: e.now.Add(-20*day + time.Hour)}, nil)
	// 20 jours, mesure tardive : rien
	addPublished(t, e, "late", 20*day, &Metrics{Views: 10, UpdatedAt: e.now.Add(-18 * day)}, nil)
	n, _, err := e.st.RefreshMetrics(context.Background(), 0)
	if err != nil || n != 2 || x.tweetCalls != 2 {
		t.Fatalf("n=%d calls=%d err=%v", n, x.tweetCalls, err)
	}
	d := e.st.store.Snapshot()
	if m := d.Post("never").Metrics; m == nil || !hasLateMetrics(d.Post("never")) || m.Views != 1000 {
		t.Fatalf("pas de mesure tardive : %+v", m)
	}
	// une mesure tardive obtenue met fin au rattrapage
	if n, _, _ := e.st.RefreshMetrics(context.Background(), 0); n != 0 || x.tweetCalls != 2 {
		t.Fatalf("bouclage : n=%d calls=%d", n, x.tweetCalls)
	}
}

func TestCatchUpIsBoundedOnFailure(t *testing.T) {
	e, x := statsEnv(t)
	x.tweetErr = errors.New("indisponible")
	addPublished(t, e, "old", 30*24*time.Hour, nil, nil)
	for i := 0; i < 6; i++ {
		_, _, _ = e.st.RefreshMetrics(context.Background(), 0)
		e.now = e.now.Add(metricsCatchUpGap + time.Minute)
	}
	if x.tweetCalls != metricsCatchUpMax {
		t.Fatalf("%d tentatives, attendu %d", x.tweetCalls, metricsCatchUpMax)
	}
	if got := e.st.store.Snapshot().Post("old").MetricsCatchUps; got != metricsCatchUpMax {
		t.Fatalf("compteur %d", got)
	}
}

func TestCatchUpAttemptsAreSpaced(t *testing.T) {
	e, x := statsEnv(t)
	x.tweetErr = errors.New("indisponible")
	addPublished(t, e, "old", 30*24*time.Hour, nil, nil)
	for i := 0; i < 3; i++ {
		_, _, _ = e.st.RefreshMetrics(context.Background(), 0)
	}
	if x.tweetCalls != 1 {
		t.Fatalf("%d appels rapprochés, attendu 1", x.tweetCalls)
	}
	e.now = e.now.Add(metricsCatchUpGap + time.Minute)
	_, _, _ = e.st.RefreshMetrics(context.Background(), 0)
	if x.tweetCalls != 2 {
		t.Fatalf("%d appels après le délai, attendu 2", x.tweetCalls)
	}
}

func TestWithin14DaysNotCountedAsCatchUp(t *testing.T) {
	e, x := statsEnv(t)
	addPublished(t, e, "recent", 3*24*time.Hour, nil, nil)
	for i := 0; i < 3; i++ {
		_, _, _ = e.st.RefreshMetrics(context.Background(), 0)
	}
	if x.tweetCalls != 3 || e.st.store.Snapshot().Post("recent").MetricsCatchUps != 0 {
		t.Fatalf("calls=%d", x.tweetCalls)
	}
}

func TestAbsentIsNotZero(t *testing.T) {
	e, x := statsEnv(t)
	x.noViews = true
	addPublished(t, e, "novw", 3*24*time.Hour, nil, nil)
	_, _, _ = e.st.RefreshMetrics(context.Background(), 0)
	// un vrai zéro : le backend a renvoyé views=0
	addPublished(t, e, "zero", 3*24*time.Hour, &Metrics{Views: 0, ViewsKnown: true, Likes: 0, UpdatedAt: e.now}, nil)
	addPublished(t, e, "never", 2*24*time.Hour, nil, nil)
	v := ComputeStats(e.st.store.Snapshot(), StatsFilter{}, e.now)
	by := map[string]StatPost{}
	for _, p := range v.Posts {
		by[p.ID] = p
	}
	if p := by["novw"]; !p.Measured || p.Views != nil || p.EngagementPct != nil || p.Likes == nil || *p.Likes != 50 {
		t.Fatalf("vues absentes : %+v", p)
	}
	if p := by["zero"]; p.Views == nil || *p.Views != 0 || p.Likes == nil || *p.Likes != 0 {
		t.Fatalf("vrai zéro : %+v", p)
	}
	if p := by["never"]; p.Measured || p.Views != nil || p.Likes != nil || p.Unavailable == "" || p.MeasuredAt != nil {
		t.Fatalf("jamais relevé : %+v", p)
	}
	if v.Totals.NeverMeasure != 1 || v.Totals.ViewsPosts != 1 || v.Totals.Views == nil || *v.Totals.Views != 0 {
		t.Fatalf("totaux : %+v", v.Totals)
	}
	b, _ := json.Marshal(by["never"])
	if !strings.Contains(string(b), `"views":null`) || !strings.Contains(string(b), `"measuredAt":null`) {
		t.Fatalf("JSON : %s", b)
	}
	// sans aucune vue connue, le total est indisponible, pas 0
	e2, _ := statsEnv(t)
	addPublished(t, e2, "a", time.Hour, &Metrics{Likes: 3, UpdatedAt: e2.now}, nil)
	if v2 := ComputeStats(e2.st.store.Snapshot(), StatsFilter{}, e2.now); v2.Totals.Views != nil || v2.Totals.Likes == nil {
		t.Fatalf("%+v", v2.Totals)
	}
}

func TestTweetViewsKnownFromJSON(t *testing.T) {
	var a, b Tweet
	_ = json.Unmarshal([]byte(`{"id":"1","metrics":{"likes":2,"views":0}}`), &a)
	_ = json.Unmarshal([]byte(`{"id":"1","metrics":{"likes":2}}`), &b)
	if !a.Metrics.ViewsKnown || b.Metrics.ViewsKnown {
		t.Fatalf("a=%v b=%v", a.Metrics.ViewsKnown, b.Metrics.ViewsKnown)
	}
	var x xapiTweet
	_ = json.Unmarshal([]byte(`{"id":"1","public_metrics":{"like_count":1}}`), &x)
	if x.toTweet([2]string{}).Metrics.ViewsKnown {
		t.Fatal("impression absente prise pour connue")
	}
	_ = json.Unmarshal([]byte(`{"id":"1","public_metrics":{"impression_count":0}}`), &x)
	if !x.toTweet([2]string{}).Metrics.ViewsKnown {
		t.Fatal("impression à 0 prise pour absente")
	}
}

func TestStatsFilters(t *testing.T) {
	e, _ := statsEnv(t)
	_ = e.st.SaveAccount(&Account{Name: "other", Handle: "@autre", Backend: "dryrun", Timezone: "UTC", Slots: []string{"09:00"}, DailyLimit: 1})
	day := 24 * time.Hour
	m := func(v int, r float64) *Metrics {
		return &Metrics{Views: v, ViewsKnown: true, EngagementRate: r, UpdatedAt: e.now}
	}
	addPublished(t, e, "a1", 2*day, m(100, 4), nil)
	addPublished(t, e, "a2", 40*day, m(200, 6), nil)
	addPublished(t, e, "b1", 3*day, m(300, 8), func(p *Post) { p.Account = "other" })
	d := e.st.store.Snapshot()
	ids := func(f StatsFilter) []string {
		var o []string
		for _, p := range ComputeStats(d, f, e.now).Posts {
			o = append(o, p.ID)
		}
		return o
	}
	if g := ids(StatsFilter{}); len(g) != 3 {
		t.Fatalf("tous : %v", g)
	}
	if g := ids(StatsFilter{Account: "main"}); len(g) != 2 {
		t.Fatalf("compte : %v", g)
	}
	if g := ids(StatsFilter{Days: 30}); len(g) != 2 || g[0] != "a1" || g[1] != "b1" {
		t.Fatalf("période : %v", g)
	}
	if g := ids(StatsFilter{Account: "main", Days: 30}); len(g) != 1 || g[0] != "a1" {
		t.Fatalf("compte+période : %v", g)
	}
	if v := ComputeStats(d, StatsFilter{Account: "main", Days: 30}, e.now); v.Totals.Views == nil || *v.Totals.Views != 100 {
		t.Fatalf("totaux filtrés : %+v", v.Totals)
	}
}

func TestStatsCompareByFormatAndOrigin(t *testing.T) {
	e, _ := statsEnv(t)
	m := func(r float64) *Metrics {
		return &Metrics{Views: 100, ViewsKnown: true, EngagementRate: r, UpdatedAt: e.now}
	}
	long := string(make([]rune, 0))
	for i := 0; i < 300; i++ {
		long += "x"
	}
	addPublished(t, e, "s1", time.Hour, m(2), nil)
	addPublished(t, e, "s2", time.Hour, m(4), nil)
	addPublished(t, e, "l1", time.Hour, m(10), func(p *Post) { p.Text = long; p.IdeaID = "i1"; p.MediaFile = "f.png" })
	addPublished(t, e, "r1", time.Hour, nil, func(p *Post) { p.Kind = "reply"; p.CampaignID = "c1" })
	v := ComputeStats(e.st.store.Snapshot(), StatsFilter{}, e.now)
	find := func(dim, key string) StatGroup {
		for _, g := range v.Compare[dim] {
			if g.Key == key {
				return g
			}
		}
		t.Fatalf("groupe %s/%s absent : %+v", dim, key, v.Compare[dim])
		return StatGroup{}
	}
	if g := find("length", "court"); g.Posts != 3 || g.MedianEngagement == nil || *g.MedianEngagement != 3 || g.WithEngagement != 2 {
		t.Fatalf("court : %+v", g)
	}
	if g := find("length", "long"); g.Posts != 1 || *g.MedianEngagement != 10 {
		t.Fatalf("long : %+v", g)
	}
	if g := find("media", "avec"); g.Posts != 1 {
		t.Fatalf("visuel : %+v", g)
	}
	if g := find("origin", "campagne"); g.Posts != 1 || g.MedianEngagement != nil || g.Views != nil {
		t.Fatalf("campagne sans mesure doit rester indisponible : %+v", g)
	}
	if g := find("origin", "idée"); g.Posts != 1 {
		t.Fatalf("idée : %+v", g)
	}
	if g := find("kind", "reply"); g.Posts != 1 {
		t.Fatalf("kind : %+v", g)
	}
	if v.Note == "" {
		t.Fatal("note manquante")
	}
}

type failingMeX struct {
	countingX
	meCalls int
	count   int
}

func (f *failingMeX) Me(context.Context) (*Profile, error) {
	f.meCalls++
	if f.count < 0 {
		return nil, errors.New("indisponible")
	}
	return &Profile{FollowersCount: f.count}, nil
}

func TestFollowersRetryIsThrottled(t *testing.T) {
	for _, count := range []int{-1, 0} { // erreur, puis nombre non renvoyé
		e := newEnv(t)
		x := &failingMeX{count: count}
		e.st.backendFor = func(*Account) (XBackend, error) { return x, nil }
		acc := e.st.store.Snapshot().Account("main")
		acc.Backend = "agentx"
		_ = e.st.SaveAccount(acc)
		ctx := context.Background()
		for i := 0; i < 4; i++ {
			_, _ = e.st.RecordFollowers(ctx)
		}
		if x.meCalls != 1 {
			t.Fatalf("count=%d : %d appels dans l'heure, attendu 1", count, x.meCalls)
		}
		e.now = e.now.Add(followersRetryGap + time.Minute)
		_, _ = e.st.RecordFollowers(ctx)
		if x.meCalls != 2 {
			t.Fatalf("count=%d : %d appels après le délai, attendu 2", count, x.meCalls)
		}
	}
}

func TestFollowersDailyTracking(t *testing.T) {
	e, x := statsEnv(t)
	acc := e.st.store.Snapshot().Account("main")
	acc.Backend = "agentx"
	_ = e.st.SaveAccount(acc)
	_ = e.st.SaveAccount(&Account{Name: "dry", Handle: "@d", Backend: "dryrun", Timezone: "UTC", Slots: []string{"09:00"}, DailyLimit: 1})
	ctx := context.Background()
	if n, _ := e.st.RecordFollowers(ctx); n != 1 {
		t.Fatalf("n=%d", n)
	}
	if n, _ := e.st.RecordFollowers(ctx); n != 0 {
		t.Fatal("deux relevés le même jour")
	}
	e.now = e.now.Add(24 * time.Hour)
	x.followers = 112
	if n, _ := e.st.RecordFollowers(ctx); n != 1 {
		t.Fatal("pas de relevé le lendemain")
	}
	// nombre non renvoyé : aucune ligne, jamais 0
	e.now = e.now.Add(24 * time.Hour)
	x.followers = 0
	if n, err := e.st.RecordFollowers(ctx); n != 0 || err == nil {
		t.Fatalf("n=%d err=%v", n, err)
	}
	v := ComputeStats(e.st.store.Snapshot(), StatsFilter{}, e.now)
	got := map[string]FollowerSeries{}
	for _, f := range v.Followers {
		got[f.Account] = f
	}
	if f := got["main"]; !f.Available || len(f.Points) != 2 || f.Change == nil || *f.Change != 12 {
		t.Fatalf("main : %+v", f)
	}
	if f := got["dry"]; f.Available || f.Unavailable == "" || len(f.Points) != 0 || f.Change != nil {
		t.Fatalf("dry : %+v", f)
	}
	// aucun relevé encore : indisponible
	if f := followerSeries(&Data{}, acc, time.Time{}); f.Unavailable == "" || f.Change != nil {
		t.Fatalf("%+v", f)
	}
}

func TestStatsEndpointValidatesFilters(t *testing.T) {
	t.Setenv("XGROWTH_HOME", t.TempDir())
	store, err := OpenStore(homeDir())
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(buildHandler(NewStudio(store), ServeOptions{NoAuth: true}))
	defer srv.Close()
	c := &http.Client{}
	if st, m := call(t, c, "GET", srv.URL+"/api/stats?days=30", ""); st != 200 {
		t.Fatalf("%d %v", st, m)
	} else if d := m["data"].(map[string]any); d["posts"] == nil || d["followers"] == nil {
		t.Fatalf("listes nulles : %v", d)
	}
	for _, q := range []string{"account=nope", "days=abc", "days=-1"} {
		if st, _ := call(t, c, "GET", srv.URL+"/api/stats?"+q, ""); st != 400 {
			t.Errorf("%s : %d", q, st)
		}
	}
}

type funcMeX struct {
	fakeX
	me func(context.Context) (*Profile, error)
}

func (f *funcMeX) Me(ctx context.Context) (*Profile, error) { return f.me(ctx) }

func TestFollowersLargeStoreBatchedWrites(t *testing.T) {
	e := newEnv(t)
	_ = e.st.store.Update(func(d *Data) error {
		d.Accounts = nil
		for i := range 10 {
			name := fmt.Sprintf("acc%d", i)
			d.Accounts = append(d.Accounts, &Account{
				Name: name, Handle: "@" + name, Backend: "agentx",
				Timezone: "UTC", Slots: []string{"09:00"}, DailyLimit: 1,
			})
		}
		return nil
	})
	fillStore(t, e.st.store, benchLargeBytes)
	e.st.backendFor = func(a *Account) (XBackend, error) {
		var idx int
		_, _ = fmt.Sscanf(a.Name, "acc%d", &idx)
		return &funcMeX{me: func(context.Context) (*Profile, error) {
			return &Profile{FollowersCount: 1000 + idx}, nil
		}}, nil
	}
	writes := countDataWrites(t, e.st.store)
	start := time.Now()
	n, err := e.st.RecordFollowers(context.Background())
	elapsed := time.Since(start)
	t.Logf("10 accounts on ~5MB store: n=%d writes=%d elapsed=%v", n, *writes, elapsed)
	if err != nil || n != 10 {
		t.Fatalf("n=%d err=%v, attendu 10 et nil", n, err)
	}
	if *writes > 2 {
		t.Fatalf("%d écriture(s) de data.json, attendu au plus 2", *writes)
	}
	*writes = 0
	if n2, err2 := e.st.RecordFollowers(context.Background()); err2 != nil || n2 != 0 || *writes != 0 {
		t.Fatalf("second passage : n=%d err=%v writes=%d, attendu 0/nil/0", n2, err2, *writes)
	}
}

func TestFollowersConcurrencyCapAndOrder(t *testing.T) {
	e := newEnv(t)
	_ = e.st.store.Update(func(d *Data) error {
		d.Accounts = nil
		for i := range 10 {
			name := fmt.Sprintf("acc%d", i)
			d.Accounts = append(d.Accounts, &Account{
				Name: name, Handle: "@" + name, Backend: "agentx",
				Timezone: "UTC", Slots: []string{"09:00"}, DailyLimit: 1,
			})
		}
		return nil
	})
	var inFlight, maxInFlight atomic.Int32
	release := make(chan struct{})
	var releaseOnce sync.Once
	e.st.backendFor = func(a *Account) (XBackend, error) {
		var idx int
		_, _ = fmt.Sscanf(a.Name, "acc%d", &idx)
		return &funcMeX{me: func(context.Context) (*Profile, error) {
			cur := inFlight.Add(1)
			for {
				prev := maxInFlight.Load()
				if cur <= prev || maxInFlight.CompareAndSwap(prev, cur) {
					break
				}
			}
			if int(cur) >= followersMaxConcurrency {
				releaseOnce.Do(func() { close(release) })
			}
			select {
			case <-release:
			case <-time.After(500 * time.Millisecond):
			}
			time.Sleep(5 * time.Millisecond)
			inFlight.Add(-1)
			return &Profile{FollowersCount: 100 + idx}, nil
		}}, nil
	}
	writes := countDataWrites(t, e.st.store)
	n, err := e.st.RecordFollowers(context.Background())
	if err != nil || n != 10 {
		t.Fatalf("n=%d err=%v, attendu 10 et nil", n, err)
	}
	if peak := int(maxInFlight.Load()); peak != followersMaxConcurrency {
		t.Fatalf("pic de concurrence = %d, attendu %d", peak, followersMaxConcurrency)
	}
	if *writes != 2 {
		t.Fatalf("%d écriture(s) de data.json, attendu 2", *writes)
	}
	got := e.st.store.Snapshot().Followers
	if len(got) != 10 {
		t.Fatalf("%d relevés, attendu 10", len(got))
	}
	for i, s := range got {
		wantName := fmt.Sprintf("acc%d", i)
		if s.Account != wantName || s.Count != 100+i {
			t.Fatalf("ordre/valeur[%d] : %+v, attendu %s/%d", i, s, wantName, 100+i)
		}
	}
}

func TestFollowersPartialFailuresAndWriteCounts(t *testing.T) {
	e := newEnv(t)
	_ = e.st.store.Update(func(d *Data) error {
		d.Accounts = []*Account{
			{Name: "a0", Handle: "@a0", Backend: "agentx", Timezone: "UTC", Slots: []string{"09:00"}, DailyLimit: 1},
			{Name: "a1", Handle: "@a1", Backend: "agentx", Timezone: "UTC", Slots: []string{"09:00"}, DailyLimit: 1},
			{Name: "a2", Handle: "@a2", Backend: "agentx", Timezone: "UTC", Slots: []string{"09:00"}, DailyLimit: 1},
			{Name: "a3", Handle: "@a3", Backend: "agentx", Timezone: "UTC", Slots: []string{"09:00"}, DailyLimit: 1},
			{Name: "a4", Handle: "@a4", Backend: "agentx", Timezone: "UTC", Slots: []string{"09:00"}, DailyLimit: 1},
			{Name: "dry", Handle: "@dry", Backend: "dryrun", Timezone: "UTC", Slots: []string{"09:00"}, DailyLimit: 1},
		}
		// ancien relevé à purger lors de l'écriture groupée
		d.Followers = []FollowerSample{
			{Account: "a0", Day: "2024-01-01", Count: 10, At: e.now.Add(-(followersKeepDays + 2) * 24 * time.Hour)},
		}
		return nil
	})
	errBackend := errors.New("backend indisponible")
	errMe := errors.New("me échoué")
	var calls atomic.Int32
	e.st.backendFor = func(a *Account) (XBackend, error) {
		switch a.Name {
		case "a1":
			return nil, errBackend
		case "a2":
			return &funcMeX{me: func(context.Context) (*Profile, error) {
				calls.Add(1)
				time.Sleep(15 * time.Millisecond) // termine après a3 pour tester l'ordre déterministe de lastErr
				return nil, errMe
			}}, nil
		case "a3":
			return &funcMeX{me: func(context.Context) (*Profile, error) {
				calls.Add(1)
				return &Profile{FollowersCount: 0}, nil
			}}, nil
		case "a0":
			return &funcMeX{me: func(context.Context) (*Profile, error) {
				calls.Add(1)
				return &Profile{FollowersCount: 200}, nil
			}}, nil
		case "a4":
			return &funcMeX{me: func(context.Context) (*Profile, error) {
				calls.Add(1)
				return &Profile{FollowersCount: 500}, nil
			}}, nil
		}
		return nil, errors.New("inattendu")
	}

	writes := countDataWrites(t, e.st.store)
	n, err := e.st.RecordFollowers(context.Background())
	if n != 2 || err == nil || !strings.Contains(err.Error(), "non renvoyé") {
		t.Fatalf("pass 1 : n=%d err=%v, attendu n=2 et erreur de a3", n, err)
	}
	if *writes != 2 {
		t.Fatalf("pass 1 : %d écriture(s), attendu 2", *writes)
	}
	snap := e.st.store.Snapshot()
	if len(snap.Followers) != 2 || snap.Followers[0].Account != "a0" || snap.Followers[0].Count != 200 ||
		snap.Followers[1].Account != "a4" || snap.Followers[1].Count != 500 {
		t.Fatalf("relevés inattendus (ou ancien non purgé) : %+v", snap.Followers)
	}
	for _, name := range []string{"a0", "a1", "a2", "a3", "a4"} {
		if _, ok := snap.FollowersTriedAt[name]; !ok {
			t.Fatalf("FollowersTriedAt manquant pour %s", name)
		}
	}
	if _, ok := snap.FollowersTriedAt["dry"]; ok {
		t.Fatal("FollowersTriedAt ne doit pas être posé pour dryrun")
	}

	// passage immédiat : tous les comptes sont déjà relevés ou temporisés (0 écriture, 0 appel)
	*writes = 0
	callsBefore := calls.Load()
	if n2, err2 := e.st.RecordFollowers(context.Background()); n2 != 0 || err2 != nil || *writes != 0 || calls.Load() != callsBefore {
		t.Fatalf("pass 2 : n=%d err=%v writes=%d calls=%d", n2, err2, *writes, calls.Load()-callsBefore)
	}

	// après followersRetryGap : seuls a1, a2, a3 réessaient et échouent -> 1 seule écriture (FollowersTriedAt)
	e.now = e.now.Add(followersRetryGap + time.Minute)
	*writes = 0
	n3, err3 := e.st.RecordFollowers(context.Background())
	if n3 != 0 || err3 == nil || *writes != 1 {
		t.Fatalf("pass 3 : n=%d err=%v writes=%d, attendu 0/non-nil/1", n3, err3, *writes)
	}
}

func TestFollowersContextCanceledStopsWork(t *testing.T) {
	setup := func(t *testing.T) *env {
		t.Helper()
		e := newEnv(t)
		_ = e.st.store.Update(func(d *Data) error {
			d.Accounts = nil
			for i := range 8 {
				name := fmt.Sprintf("c%d", i)
				d.Accounts = append(d.Accounts, &Account{
					Name: name, Handle: "@" + name, Backend: "agentx",
					Timezone: "UTC", Slots: []string{"09:00"}, DailyLimit: 1,
				})
			}
			return nil
		})
		return e
	}

	// contexte déjà annulé : aucun appel, aucune écriture
	e1 := setup(t)
	var calls1 atomic.Int32
	e1.st.backendFor = func(*Account) (XBackend, error) {
		return &funcMeX{me: func(context.Context) (*Profile, error) {
			calls1.Add(1)
			return &Profile{FollowersCount: 10}, nil
		}}, nil
	}
	writes1 := countDataWrites(t, e1.st.store)
	ctx1, cancel1 := context.WithCancel(context.Background())
	cancel1()
	if n, err := e1.st.RecordFollowers(ctx1); n != 0 || !errors.Is(err, context.Canceled) || calls1.Load() != 0 || *writes1 != 0 {
		t.Fatalf("pré-annulé : n=%d err=%v calls=%d writes=%d", n, err, calls1.Load(), *writes1)
	}

	// annulation en cours : au plus followersMaxConcurrency appels démarrés
	e2 := setup(t)
	ctx2, cancel2 := context.WithCancel(context.Background())
	var calls2 atomic.Int32
	e2.st.backendFor = func(*Account) (XBackend, error) {
		return &funcMeX{me: func(ctx context.Context) (*Profile, error) {
			calls2.Add(1)
			cancel2()
			<-ctx.Done()
			return nil, ctx.Err()
		}}, nil
	}
	if n, err := e2.st.RecordFollowers(ctx2); n != 0 || !errors.Is(err, context.Canceled) {
		t.Fatalf("annulé en vol : n=%d err=%v", n, err)
	}
	if got := int(calls2.Load()); got > followersMaxConcurrency {
		t.Fatalf("%d appels démarrés malgré l'annulation, attendu au plus %d", got, followersMaxConcurrency)
	}
}
