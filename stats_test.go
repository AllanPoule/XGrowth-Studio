package main

import (
	"context"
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

// countStoreSaves intercepte syncFile pour compter le nombre exact d'écritures
// complètes du fichier d'état (Store.save). Non parallèle.
func countStoreSaves(tb testing.TB, s *Store) *int {
	tb.Helper()
	orig := syncFile
	tb.Cleanup(func() { syncFile = orig })
	n := 0
	tmp := s.path + ".tmp"
	syncFile = func(f *os.File) error {
		if f.Name() == tmp {
			n++
		}
		return f.Sync()
	}
	return &n
}

func xapiBatchHandler(missing map[string]bool) func(*http.Request) (int, string) {
	return func(r *http.Request) (int, string) {
		if r.URL.Path == "/2/tweets" {
			ids := strings.Split(r.URL.Query().Get("ids"), ",")
			var data []map[string]any
			var errs []map[string]any
			for _, id := range ids {
				if missing[id] {
					errs = append(errs, map[string]any{
						"resource_id": id,
						"title":       "Not Found Error",
						"detail":      "Could not find tweet with ids: [" + id + "].",
					})
					continue
				}
				data = append(data, map[string]any{
					"id": id,
					"public_metrics": map[string]any{
						"like_count":       25,
						"retweet_count":    5,
						"reply_count":      3,
						"quote_count":      2,
						"impression_count": 1000,
						"bookmark_count":   5,
					},
				})
			}
			body := map[string]any{"data": data}
			if len(errs) > 0 {
				body["errors"] = errs
			}
			raw, _ := json.Marshal(body)
			return 200, string(raw)
		}
		// Fallback GET /2/tweets/{id} pour le benchmark baseline.
		id := strings.TrimPrefix(r.URL.Path, "/2/tweets/")
		raw, _ := json.Marshal(map[string]any{
			"data": map[string]any{
				"id": id,
				"public_metrics": map[string]any{
					"like_count":       25,
					"retweet_count":    5,
					"reply_count":      3,
					"quote_count":      2,
					"impression_count": 1000,
					"bookmark_count":   5,
				},
			},
		})
		return 200, string(raw)
	}
}

func TestRefreshMetricsBatchAndWriteCounts(t *testing.T) {
	// 1. Aucun post éligible : 0 backendFor, 0 requête HTTP, 0 écriture Store.
	e := newEnv(t)
	backendCalls := 0
	var httpReqs int
	rt := rtFunc(func(r *http.Request) (*http.Response, error) {
		httpReqs++
		code, body := xapiBatchHandler(nil)(r)
		return &http.Response{StatusCode: code, Body: io.NopCloser(strings.NewReader(body)), Header: http.Header{}, Request: r}, nil
	})
	e.st.backendFor = func(*Account) (XBackend, error) {
		backendCalls++
		return &xapiBackend{token: "tok", hc: &http.Client{Transport: rt}}, nil
	}
	saves := countStoreSaves(t, e.st.store)
	n, notFound, err := e.st.RefreshMetrics(context.Background(), 0)
	if err != nil || n != 0 || notFound != 0 || backendCalls != 0 || httpReqs != 0 || *saves != 0 {
		t.Fatalf("aucun éligible : n=%d notFound=%d err=%v backend=%d http=%d saves=%d", n, notFound, err, backendCalls, httpReqs, *saves)
	}

	// 2. 50 posts récents : 1 backendFor, 1 requête GET /2/tweets, 1 écriture Store.
	for i := 0; i < 50; i++ {
		addPublished(t, e, fmt.Sprintf("r%02d", i), 2*24*time.Hour, nil, nil)
	}
	*saves = 0
	n, notFound, err = e.st.RefreshMetrics(context.Background(), 0)
	if err != nil || n != 50 || notFound != 0 {
		t.Fatalf("50 récents : n=%d notFound=%d err=%v", n, notFound, err)
	}
	if backendCalls != 1 || httpReqs != 1 || *saves != 1 {
		t.Fatalf("50 récents : backend=%d http=%d saves=%d (attendu 1, 1, 1)", backendCalls, httpReqs, *saves)
	}
	d := e.st.store.Snapshot()
	if m := d.Post("r00").Metrics; m == nil || m.Views != 1000 || !m.ViewsKnown || m.Likes != 25 || m.EngagementRate != 4 {
		t.Fatalf("métriques r00 inattendues : %+v", m)
	}

	// 3. 50 posts dont 5 en rattrapage (> 14j) : 1 backendFor, 1 requête HTTP, 2 écritures Store.
	e2 := newEnv(t)
	backendCalls = 0
	httpReqs = 0
	e2.st.backendFor = func(*Account) (XBackend, error) {
		backendCalls++
		return &xapiBackend{token: "tok", hc: &http.Client{Transport: rt}}, nil
	}
	for i := 0; i < 45; i++ {
		addPublished(t, e2, fmt.Sprintf("c%02d", i), 3*24*time.Hour, nil, nil)
	}
	for i := 0; i < 5; i++ {
		addPublished(t, e2, fmt.Sprintf("old%d", i), 20*24*time.Hour, nil, nil)
	}
	saves2 := countStoreSaves(t, e2.st.store)
	n, notFound, err = e2.st.RefreshMetrics(context.Background(), 0)
	if err != nil || n != 50 || notFound != 0 {
		t.Fatalf("45+5 rattrapage : n=%d notFound=%d err=%v", n, notFound, err)
	}
	if backendCalls != 1 || httpReqs != 1 || *saves2 != 2 {
		t.Fatalf("45+5 rattrapage : backend=%d http=%d saves=%d (attendu 1, 1, 2)", backendCalls, httpReqs, *saves2)
	}
	d2 := e2.st.store.Snapshot()
	for i := 0; i < 5; i++ {
		p := d2.Post(fmt.Sprintf("old%d", i))
		if p.MetricsCatchUps != 1 || !hasLateMetrics(p) {
			t.Fatalf("old%d : catchUps=%d metrics=%+v", i, p.MetricsCatchUps, p.Metrics)
		}
	}

	// 4. Rattrapage uniquement avec échec réseau : 1 écriture pré-appel (catchUp) + 1 écriture post-appel (MetricsRetryAt).
	e3 := newEnv(t)
	failRT := rtFunc(func(r *http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 503, Body: io.NopCloser(strings.NewReader(`{"title":"down"}`)), Header: http.Header{}, Request: r}, nil
	})
	e3.st.backendFor = func(*Account) (XBackend, error) {
		return &xapiBackend{token: "tok", hc: &http.Client{Transport: failRT}}, nil
	}
	addPublished(t, e3, "oldfail", 25*24*time.Hour, nil, nil)
	saves3 := countStoreSaves(t, e3.st.store)
	n, notFound, err = e3.st.RefreshMetrics(context.Background(), 0)
	if err == nil || n != 0 || notFound != 0 || *saves3 != 2 {
		t.Fatalf("échec rattrapage : n=%d notFound=%d err=%v saves=%d (attendu 0, 0, non-nil, 2)", n, notFound, err, *saves3)
	}
	if p := e3.st.store.Snapshot().Post("oldfail"); p.MetricsCatchUps != 1 || !p.MetricsRetryAt.Equal(e3.now.Add(metricsRetryGap)) {
		t.Fatalf("oldfail : catchUps=%d retryAt=%v", p.MetricsCatchUps, p.MetricsRetryAt)
	}
}

func TestRefreshMetricsMultiAccountPartialAndFallback(t *testing.T) {
	e := newEnv(t)
	_ = e.st.SaveAccount(&Account{Name: "broken", Handle: "@b", Backend: "xapi", Timezone: "UTC", Slots: []string{"09:00"}, DailyLimit: 1})
	_ = e.st.SaveAccount(&Account{Name: "legacy", Handle: "@l", Backend: "agentx", Timezone: "UTC", Slots: []string{"09:00"}, DailyLimit: 1})

	// main (xapi) : 3 posts, dont 1 supprimé dans errors
	addPublished(t, e, "m1", 2*24*time.Hour, nil, nil)
	addPublished(t, e, "m2", 2*24*time.Hour, nil, nil)
	addPublished(t, e, "m3", 2*24*time.Hour, nil, nil)
	// broken (backendFor en erreur) : 1 récent + 1 rattrapage
	addPublished(t, e, "b1", 2*24*time.Hour, nil, func(p *Post) { p.Account = "broken" })
	addPublished(t, e, "b2", 20*24*time.Hour, nil, func(p *Post) { p.Account = "broken" })
	// legacy (fallback non-batch) : 4 posts
	for i := 0; i < 4; i++ {
		addPublished(t, e, fmt.Sprintf("l%d", i), 2*24*time.Hour, nil, func(p *Post) { p.Account = "legacy" })
	}

	var xapiReqs int
	rt := rtFunc(func(r *http.Request) (*http.Response, error) {
		xapiReqs++
		code, body := xapiBatchHandler(map[string]bool{"77m2": true})(r)
		return &http.Response{StatusCode: code, Body: io.NopCloser(strings.NewReader(body)), Header: http.Header{}, Request: r}, nil
	})
	fallback := &countingX{}
	backendCalls := map[string]int{}
	e.st.backendFor = func(a *Account) (XBackend, error) {
		backendCalls[a.Name]++
		switch a.Name {
		case "main":
			return &xapiBackend{token: "tok", hc: &http.Client{Transport: rt}}, nil
		case "broken":
			return nil, errors.New("jeton absent")
		case "legacy":
			return fallback, nil
		}
		return nil, errors.New("inconnu")
	}

	saves := countStoreSaves(t, e.st.store)
	n, _, err := e.st.RefreshMetrics(context.Background(), 0)
	if err == nil {
		t.Fatal("erreur attendue (compte broken + tweet supprimé)")
	}
	if n != 6 { // 2 de main + 4 de legacy
		t.Fatalf("n=%d, attendu 6", n)
	}
	for _, acc := range []string{"main", "broken", "legacy"} {
		if backendCalls[acc] != 1 {
			t.Fatalf("backendFor(%s) appelé %d fois, attendu 1", acc, backendCalls[acc])
		}
	}
	if xapiReqs != 1 {
		t.Fatalf("xapiReqs=%d, attendu 1", xapiReqs)
	}
	if fallback.tweetCalls != 4 {
		t.Fatalf("fallback.tweetCalls=%d, attendu 4", fallback.tweetCalls)
	}
	if *saves != 1 {
		t.Fatalf("saves=%d, attendu 1 (aucun rattrapage retenu, 1 écriture de métriques)", *saves)
	}
	d := e.st.store.Snapshot()
	if d.Post("m1").Metrics == nil || d.Post("m3").Metrics == nil || d.Post("m2").Metrics != nil {
		t.Fatalf("main partiel : m1=%v m2=%v m3=%v", d.Post("m1").Metrics, d.Post("m2").Metrics, d.Post("m3").Metrics)
	}
	if d.Post("b2").MetricsCatchUps != 0 {
		t.Fatalf("le compte en erreur backendFor ne doit pas incrémenter MetricsCatchUps : %d", d.Post("b2").MetricsCatchUps)
	}
	if d.Post("l3").Metrics == nil {
		t.Fatal("fallback legacy non mis à jour")
	}
}

func setupMetricsBenchStudio(b *testing.B, postCount int, rt http.RoundTripper) *Studio {
	b.Helper()
	store, err := OpenStore(b.TempDir())
	if err != nil {
		b.Fatal(err)
	}
	now := time.Date(2026, 11, 18, 8, 0, 0, 0, time.UTC)
	s := NewStudio(store)
	s.now = func() time.Time { return now }
	s.logf = func(string, ...any) {}
	if err := s.SaveAccount(&Account{Name: "main", Handle: "@main", Backend: "xapi", Timezone: "UTC", Slots: []string{"09:00"}, DailyLimit: 5}); err != nil {
		b.Fatal(err)
	}
	s.backendFor = func(*Account) (XBackend, error) {
		return &xapiBackend{token: "tok", hc: &http.Client{Transport: rt}}, nil
	}
	pub := now.Add(-2 * 24 * time.Hour)
	if err := store.Update(func(d *Data) error {
		for i := 0; i < postCount; i++ {
			id := fmt.Sprintf("p%03d", i)
			d.Posts = append(d.Posts, &Post{
				ID: id, Account: "main", Kind: "post", Text: "texte " + id,
				Status: StatusPublished, PublishedAt: &pub, TweetID: "99" + id,
				CreatedAt: pub, UpdatedAt: pub,
			})
		}
		return nil
	}); err != nil {
		b.Fatal(err)
	}
	return s
}

// BenchmarkRefreshMetricsSerialBaseline mesure le comportement historique
// (1 backendFor, 1 requête GET /2/tweets/{id} et 1 Store.Update par post) pour
// comparer directement avec BenchmarkRefreshMetricsBatched.
func BenchmarkRefreshMetricsSerialBaseline(b *testing.B) {
	var reqs int
	rt := rtFunc(func(r *http.Request) (*http.Response, error) {
		reqs++
		code, body := xapiBatchHandler(nil)(r)
		return &http.Response{StatusCode: code, Body: io.NopCloser(strings.NewReader(body)), Header: http.Header{}, Request: r}, nil
	})
	s := setupMetricsBenchStudio(b, 50, rt)
	saves := countStoreSaves(b, s.store)
	ctx := context.Background()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		d := s.store.Snapshot()
		for _, p := range d.Posts {
			a := d.Account(p.Account)
			be, err := s.backendFor(a)
			if err != nil {
				b.Fatal(err)
			}
			t, err := be.Tweet(ctx, p.TweetID)
			if err != nil {
				b.Fatal(err)
			}
			m := buildMetrics(t, s.now().UTC())
			id := p.ID
			_ = s.store.Update(func(d *Data) error {
				if x := d.Post(id); x != nil {
					x.Metrics = m
				}
				return nil
			})
		}
	}
	b.StopTimer()
	b.ReportMetric(float64(reqs)/float64(b.N), "http-reqs/op")
	b.ReportMetric(float64(*saves)/float64(b.N), "store-writes/op")
}

// BenchmarkRefreshMetricsBatched mesure RefreshMetrics après regroupement par
// compte, requête groupée GET /2/tweets?ids=... et écriture Store groupée.
func BenchmarkRefreshMetricsBatched(b *testing.B) {
	var reqs int
	rt := rtFunc(func(r *http.Request) (*http.Response, error) {
		reqs++
		code, body := xapiBatchHandler(nil)(r)
		return &http.Response{StatusCode: code, Body: io.NopCloser(strings.NewReader(body)), Header: http.Header{}, Request: r}, nil
	})
	s := setupMetricsBenchStudio(b, 50, rt)
	saves := countStoreSaves(b, s.store)
	ctx := context.Background()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if n, _, err := s.RefreshMetrics(ctx, 0); err != nil || n != 50 {
			b.Fatalf("n=%d err=%v", n, err)
		}
	}
	b.StopTimer()
	b.ReportMetric(float64(reqs)/float64(b.N), "http-reqs/op")
	b.ReportMetric(float64(*saves)/float64(b.N), "store-writes/op")
}
