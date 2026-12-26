package main

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// localXAPI relie le vrai backend xapi à un serveur d'essai local qui joue
// l'API X : `deleted` liste les posts supprimés, `down` simule une panne,
// `body` impose la réponse 200.
type localXAPI struct {
	deleted map[string]bool
	down    bool
	body    string
	calls   map[string]int
}

func newLocalXAPI(t *testing.T, e *env) *localXAPI {
	t.Helper()
	x := &localXAPI{deleted: map[string]bool{}, calls: map[string]int{}}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id := strings.TrimPrefix(r.URL.Path, "/2/tweets/")
		x.calls[id]++
		switch {
		case x.down:
			http.Error(w, `{"title":"Service Unavailable"}`, http.StatusServiceUnavailable)
		case x.body != "":
			fmt.Fprint(w, x.body)
		case x.deleted[id]:
			fmt.Fprintf(w, `{"errors":[{"value":%q,"title":"Not Found Error","type":"https://api.twitter.com/2/problems/resource-not-found"}]}`, id)
		default:
			fmt.Fprintf(w, `{"data":{"id":%q,"text":"un post","public_metrics":{"like_count":7,"impression_count":100}}}`, id)
		}
	}))
	t.Cleanup(srv.Close)
	be := &xapiBackend{token: testToken, hc: &http.Client{Transport: rtFunc(func(r *http.Request) (*http.Response, error) {
		r = r.Clone(r.Context())
		r.URL.Scheme, r.URL.Host = "http", strings.TrimPrefix(srv.URL, "http://")
		return http.DefaultTransport.RoundTrip(r)
	})}}
	e.st.backendFor = func(*Account) (XBackend, error) { return be, nil }
	return x
}

func TestDeletedPostKeepsItsLastMetrics(t *testing.T) {
	srv, e := tuningServer(t)
	x := newLocalXAPI(t, e)
	before := e.now.Add(-24 * time.Hour)
	for i := 10; i < 60; i++ {
		addPublished(t, e, fmt.Sprint(i), 48*time.Hour, &Metrics{Likes: 9, Views: 700, ViewsKnown: true, UpdatedAt: before}, nil)
	}
	x.deleted["7730"] = true

	code, m := call(t, &http.Client{}, "POST", srv.URL+"/api/metrics", `{}`)
	data, _ := m["data"].(map[string]any)
	if code != 200 || data["updated"] != 49.0 || data["notFound"] != 1.0 {
		t.Fatalf("statut %d, réponse %v", code, m)
	}
	for _, p := range e.st.store.Snapshot().Posts {
		if p.ID == "30" {
			if p.Metrics.Likes != 9 || p.Metrics.Views != 700 || !p.Metrics.UpdatedAt.Equal(before) {
				t.Fatalf("mesure du post supprimé modifiée : %+v", p.Metrics)
			}
		} else if p.Metrics.Likes != 7 || !p.Metrics.UpdatedAt.Equal(e.now) {
			t.Fatalf("post %s non relevé : %+v", p.ID, p.Metrics)
		}
	}
}

func TestDeletedPostNeverMeasuredStaysUnmeasured(t *testing.T) {
	e := newEnv(t)
	x := newLocalXAPI(t, e)
	x.deleted["7710"] = true
	addPublished(t, e, "10", 48*time.Hour, nil, nil)
	n, missing, err := e.st.RefreshMetrics(context.Background(), 0)
	if n != 0 || missing != 1 || err != nil {
		t.Fatalf("n=%d introuvables=%d err=%v", n, missing, err)
	}
	if p := e.st.store.Snapshot().Post("10"); p.Metrics != nil {
		t.Fatalf("mesure inventée : %+v", p.Metrics)
	}
}

func TestMetricsOutageIsStillAnError(t *testing.T) {
	srv, e := tuningServer(t)
	x := newLocalXAPI(t, e)
	x.down = true
	addPublished(t, e, "10", 48*time.Hour, &Metrics{Likes: 9, UpdatedAt: e.now.Add(-24 * time.Hour)}, nil)
	code, m := call(t, &http.Client{}, "POST", srv.URL+"/api/metrics", `{}`)
	if code != 400 || m["ok"] != false || !strings.Contains(fmt.Sprint(m["error"]), "HTTP 503") {
		t.Fatalf("statut %d, réponse %v", code, m)
	}
	if p := e.st.store.Snapshot().Post("10"); p.Metrics.Likes != 9 || !p.MetricsRetryAt.Equal(e.now.Add(time.Hour)) {
		t.Fatalf("mesure gardée et nouvel essai dans 1 h attendus : %+v", p)
	}
}

// X peut répondre 200 sans post : seuls les types qui parlent du post le disent
// introuvable. Le reste est une panne, dite avec nos mots.
func TestAnswerWithoutPostIsAnErrorUnlessXSaysNotFound(t *testing.T) {
	problem := func(kind string) string {
		return `{"errors":[{"title":"TEXTE DE X","detail":"TEXTE DE X","type":"https://api.twitter.com/2/problems/` + kind + `"}]}`
	}
	for _, c := range []struct {
		body     string
		notFound bool
	}{
		{`{}`, false},
		{`null`, false},
		{`{"data":null}`, false},
		{`{"errors":[]}`, false},
		{`{"errors":[{"title":"TEXTE DE X"}]}`, false},
		{problem("usage-capped"), false},
		{problem("operational-disconnect"), false},
		{problem("resource-unavailable"), false},
		{problem("resource-not-found"), true},
		{problem("not-authorized-for-resource"), true},
	} {
		t.Run(c.body, func(t *testing.T) {
			srv, e := tuningServer(t)
			newLocalXAPI(t, e).body = c.body
			before := e.now.Add(-24 * time.Hour)
			addPublished(t, e, "10", 48*time.Hour, &Metrics{Likes: 9, UpdatedAt: before}, nil)
			code, m := call(t, &http.Client{}, "POST", srv.URL+"/api/metrics", `{}`)
			p := e.st.store.Snapshot().Post("10")
			wait := time.Hour
			if c.notFound {
				wait = 6 * time.Hour
			}
			if p.Metrics.Likes != 9 || !p.Metrics.UpdatedAt.Equal(before) || !p.MetricsRetryAt.Equal(e.now.Add(wait)) {
				t.Errorf("post modifié à tort : %+v, mesure %+v", p, p.Metrics)
			}
			if c.notFound {
				if data, _ := m["data"].(map[string]any); code != 200 || data["notFound"] != 1.0 {
					t.Errorf("statut %d, réponse %v", code, m)
				}
				return
			}
			if msg := fmt.Sprint(m["error"]); code != 400 || !strings.Contains(msg, "ne contient pas de post") || strings.Contains(msg, "TEXTE DE X") {
				t.Errorf("statut %d, réponse %v", code, m)
			}
		})
	}
}

// Les chiffres d'un autre post ne sont jamais enregistrés à la place.
func TestAnswerAboutAnotherPostIsRefused(t *testing.T) {
	const other = `{"id":"7799","text":"un autre post","metrics":{"likes":5000},"public_metrics":{"like_count":5000}}`
	for _, name := range []string{"xapi", "agentx"} {
		t.Run(name, func(t *testing.T) {
			e := newEnv(t)
			if name == "xapi" {
				newLocalXAPI(t, e).body = `{"data":` + other + `}`
			} else {
				bin, _ := fauxAgentx(t, `{"ok":true,"data":`+other+`}`)
				e.st.backendFor = func(*Account) (XBackend, error) { return &agentxBackend{bin: bin}, nil }
			}
			before := e.now.Add(-24 * time.Hour)
			addPublished(t, e, "10", 48*time.Hour, &Metrics{Likes: 9, UpdatedAt: before}, nil)
			addPublished(t, e, "11", 48*time.Hour, nil, nil)
			n, missing, err := e.st.RefreshMetrics(context.Background(), 0)
			if n != 0 || missing != 0 || !errors.Is(err, errTweetOther) {
				t.Errorf("n=%d introuvables=%d err=%v", n, missing, err)
			}
			d := e.st.store.Snapshot()
			if m := d.Post("10").Metrics; m.Likes != 9 || !m.UpdatedAt.Equal(before) {
				t.Errorf("mesure remplacée : %+v", m)
			}
			if m := d.Post("11").Metrics; m != nil {
				t.Errorf("mesure inventée : %+v", m)
			}
		})
	}
}

// Un compte passé en simulation garde les mesures de ses vrais posts.
func TestSimulationNeverMeasures(t *testing.T) {
	e := newEnv(t)
	e.st.backendFor = BackendFor
	before := e.now.Add(-24 * time.Hour)
	addPublished(t, e, "10", 48*time.Hour, &Metrics{Likes: 9, Views: 700, ViewsKnown: true, UpdatedAt: before}, nil)
	addPublished(t, e, "11", 48*time.Hour, nil, nil)
	addPublished(t, e, "12", 20*24*time.Hour, nil, nil) // rattrapage
	n, missing, err := e.st.RefreshMetrics(context.Background(), 0)
	if n != 0 || missing != 0 || err != nil {
		t.Errorf("n=%d introuvables=%d err=%v", n, missing, err)
	}
	d := e.st.store.Snapshot()
	if m := d.Post("10").Metrics; m.Likes != 9 || m.Views != 700 || !m.UpdatedAt.Equal(before) {
		t.Errorf("mesure écrasée : %+v", m)
	}
	if m := d.Post("11").Metrics; m != nil {
		t.Errorf("mesure inventée : %+v", m)
	}
	if p := d.Post("12"); p.Metrics != nil || p.MetricsCatchUps != 0 {
		t.Errorf("rattrapage consommé en simulation : %+v", p)
	}
}

// Le planificateur passe chaque minute : sans mesure nouvelle, un post supprimé
// serait redemandé à chaque passage.
func TestDeletedPostIsNotAskedAtEveryPass(t *testing.T) {
	e := newEnv(t)
	x := newLocalXAPI(t, e)
	x.deleted["7710"] = true
	addPublished(t, e, "10", 48*time.Hour, &Metrics{Likes: 9, UpdatedAt: e.now.Add(-24 * time.Hour)}, nil)
	pass := func(after time.Duration, want int) {
		t.Helper()
		e.now = e.now.Add(after)
		_, _, _ = e.st.RefreshMetrics(context.Background(), 6*time.Hour)
		if x.calls["7710"] != want {
			t.Fatalf("%d appels, attendu %d", x.calls["7710"], want)
		}
	}
	pass(0, 1)
	pass(time.Minute, 1)
	pass(6*time.Hour, 2)
}

// everyMinute joue les passages du planificateur, un par minute.
func everyMinute(e *env, d time.Duration) {
	for end := e.now.Add(d); e.now.Before(end); e.now = e.now.Add(time.Minute) {
		_, _, _ = e.st.RefreshMetrics(context.Background(), metricsMaxAge)
	}
}

// Un jour de passages chaque minute : l'échec d'un post espace ses relevés,
// sans retenir l'autre post du compte.
func TestFailedPostIsNotAskedEveryMinute(t *testing.T) {
	for _, c := range []struct {
		name, body string
		down       bool
		min, max   int
	}{
		{"autre post", `{"data":{"id":"7799","text":"un autre post","public_metrics":{"like_count":5000}}}`, false, 4, 4},
		{"réponse vide", `{}`, false, 24, 25},
		{"panne", "", true, 24, 25},
	} {
		t.Run(c.name, func(t *testing.T) {
			e := newEnv(t)
			x := newLocalXAPI(t, e)
			x.body, x.down = c.body, c.down
			before := e.now.Add(-24 * time.Hour)
			addPublished(t, e, "10", 48*time.Hour, &Metrics{Likes: 9, UpdatedAt: before}, nil)
			everyMinute(e, 24*time.Hour)
			if n := x.calls["7710"]; n < c.min || n > c.max {
				t.Errorf("%d appels en 24 h, attendu %d à %d", n, c.min, c.max)
			}
			if m := e.st.store.Snapshot().Post("10").Metrics; m.Likes != 9 || !m.UpdatedAt.Equal(before) {
				t.Errorf("mesure modifiée : %+v", m)
			}
		})
	}
}

func TestFailedPostDoesNotDelayTheOthers(t *testing.T) {
	e := newEnv(t)
	x := newLocalXAPI(t, e)
	x.down = true
	addPublished(t, e, "10", 48*time.Hour, nil, nil)
	everyMinute(e, time.Minute)
	x.down = false
	addPublished(t, e, "11", 48*time.Hour, nil, nil)
	everyMinute(e, time.Minute)
	if x.calls["7710"] != 1 || x.calls["7711"] != 1 {
		t.Fatalf("appels : %v", x.calls)
	}
	if d := e.st.store.Snapshot(); d.Post("10").Metrics != nil || d.Post("11").Metrics == nil {
		t.Fatal("seul le second post devait être relevé")
	}
}

func TestMetricsComeBackWithinAnHourAfterAnOutage(t *testing.T) {
	e := newEnv(t)
	x := newLocalXAPI(t, e)
	x.down = true
	addPublished(t, e, "10", 48*time.Hour, &Metrics{Likes: 9, UpdatedAt: e.now.Add(-24 * time.Hour)}, nil)
	everyMinute(e, 2*time.Hour)
	if n := x.calls["7710"]; n != 2 {
		t.Fatalf("%d appels pendant la panne, attendu 2", n)
	}
	x.down = false
	back := e.now
	everyMinute(e, time.Hour+time.Minute)
	p := e.st.store.Snapshot().Post("10")
	if p.Metrics.Likes != 7 || p.Metrics.UpdatedAt.Before(back) || p.Metrics.UpdatedAt.After(back.Add(time.Hour)) {
		t.Fatalf("mesure non relevée dans l'heure : %+v", p.Metrics)
	}
	if !p.MetricsRetryAt.IsZero() {
		t.Fatalf("attente non effacée : %v", p.MetricsRetryAt)
	}
}

func TestRefreshIgnoresTheWaitAndSuccessClearsIt(t *testing.T) {
	srv, e := tuningServer(t)
	x := newLocalXAPI(t, e)
	x.deleted["7710"] = true
	addPublished(t, e, "10", 48*time.Hour, &Metrics{Likes: 9, UpdatedAt: e.now.Add(-24 * time.Hour)}, nil)
	everyMinute(e, 2*time.Minute)
	if n := x.calls["7710"]; n != 1 {
		t.Fatalf("%d appels avant « Rafraîchir », attendu 1", n)
	}
	x.deleted["7710"] = false
	code, m := call(t, &http.Client{}, "POST", srv.URL+"/api/metrics", `{}`)
	p := e.st.store.Snapshot().Post("10")
	if code != 200 || x.calls["7710"] != 2 || p.Metrics.Likes != 7 || !p.MetricsRetryAt.IsZero() {
		t.Fatalf("statut %d, réponse %v, %d appels, post %+v", code, m, x.calls["7710"], p)
	}
}

// Un arrêt pendant la lecture n'est pas un échec du post : il est redemandé au
// premier passage après le redémarrage.
func TestStoppedStudioDoesNotDelayMetrics(t *testing.T) {
	e := newEnv(t)
	x := newLocalXAPI(t, e)
	addPublished(t, e, "10", 48*time.Hour, nil, nil)
	ctx, cancel := context.WithCancel(context.Background())
	real := e.st.backendFor
	e.st.backendFor = func(a *Account) (XBackend, error) { cancel(); return real(a) }
	if n, _, err := e.st.RefreshMetrics(ctx, metricsMaxAge); n != 0 || !errors.Is(err, context.Canceled) {
		t.Fatalf("n=%d err=%v", n, err)
	}
	if p := e.st.store.Snapshot().Post("10"); !p.MetricsRetryAt.IsZero() {
		t.Fatalf("arrêt compté comme un échec : %v", p.MetricsRetryAt)
	}
	e.st.backendFor = real
	everyMinute(e, time.Minute)
	if x.calls["7710"] != 1 || e.st.store.Snapshot().Post("10").Metrics == nil {
		t.Fatalf("post non relevé au redémarrage : %v", x.calls)
	}
}

// Un post qui passe les 14 jours pendant une panne garde ses deux tentatives de
// rattrapage : l'attente après l'échec n'en consomme aucune.
func TestWaitAfterFailureUsesNoCatchUp(t *testing.T) {
	e := newEnv(t)
	x := newLocalXAPI(t, e)
	x.down = true
	addPublished(t, e, "10", metricsWindow-30*time.Minute, nil, nil)
	check := func(when string, calls, catchUps int) {
		t.Helper()
		if n := e.st.store.Snapshot().Post("10").MetricsCatchUps; x.calls["7710"] != calls || n != catchUps {
			t.Fatalf("%s : %d appels et %d rattrapages comptés, attendu %d et %d", when, x.calls["7710"], n, calls, catchUps)
		}
	}
	everyMinute(e, 45*time.Minute) // premier échec avant les 14 jours, puis attente au-delà
	check("pendant l'attente", 1, 0)
	everyMinute(e, 30*time.Minute)
	check("attente finie", 2, 1)
	everyMinute(e, 24*time.Hour)
	check("un jour plus tard", 1+metricsCatchUpMax, metricsCatchUpMax)
}

// Le planificateur redemande une mesure toutes les 6 h, pas à chaque passage.
func TestSchedulerRefreshesMetricsEverySixHours(t *testing.T) {
	e := newEnv(t)
	x := newLocalXAPI(t, e)
	addPublished(t, e, "10", 48*time.Hour, &Metrics{Likes: 9, UpdatedAt: e.now}, nil)
	start := e.now
	for _, c := range []struct {
		at   time.Duration
		want int
	}{{time.Minute, 0}, {6*time.Hour - time.Minute, 0}, {6 * time.Hour, 1}, {6*time.Hour + time.Minute, 1}, {12 * time.Hour, 2}} {
		e.now = start.Add(c.at)
		e.st.TickAI(context.Background())
		if n := x.calls["7710"]; n != c.want {
			t.Fatalf("après %v : %d appels, attendu %d", c.at, n, c.want)
		}
	}
}

func TestAddDeletedPostCreatesNoItem(t *testing.T) {
	srv, e := tuningServer(t)
	x := newLocalXAPI(t, e)
	x.deleted["7710"] = true
	code, m := call(t, &http.Client{}, "POST", srv.URL+"/api/items", `{"account":"main","ref":"https://x.com/moi/status/7710"}`)
	if code != 400 || !strings.Contains(fmt.Sprint(m["error"]), "post introuvable sur X") {
		t.Fatalf("statut %d, réponse %v", code, m)
	}
	if n := len(e.st.store.Snapshot().Items); n != 0 {
		t.Fatalf("%d contenu(s) ajouté(s)", n)
	}
}

func TestAgentxNotFoundIsNotAnOutage(t *testing.T) {
	read := func(out string) error {
		bin, _ := fauxAgentx(t, out)
		_, err := (&agentxBackend{bin: bin}).Tweet(context.Background(), "88")
		return err
	}
	if err := read(`{"ok":false,"error":{"code":"not_found","message":"tweet 88 not found"}}`); !errors.Is(err, errTweetNotFound) {
		t.Errorf("not_found : %v", err)
	}
	for _, out := range []string{`{"ok":true,"data":{}}`, `{"ok":true,"data":null}`} {
		if err := read(out); !errors.Is(err, errTweetMissing) {
			t.Errorf("%s : %v", out, err)
		}
	}
	for _, code := range []string{"not_authenticated", "rate_limited", "api_error", "query_id_error", "network_error", "account_error"} {
		if err := read(`{"ok":false,"error":{"code":"` + code + `","message":"tweet not found"}}`); err == nil || errors.Is(err, errTweetNotFound) {
			t.Errorf("%s : %v", code, err)
		}
	}
}
