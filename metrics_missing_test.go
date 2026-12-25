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
	if p := e.st.store.Snapshot().Post("10"); p.Metrics.Likes != 9 || !p.MetricsMissingAt.IsZero() {
		t.Fatalf("une panne ne dit rien du post : %+v", p)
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
			if p.Metrics.Likes != 9 || !p.Metrics.UpdatedAt.Equal(before) || p.MetricsMissingAt.IsZero() == c.notFound {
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
