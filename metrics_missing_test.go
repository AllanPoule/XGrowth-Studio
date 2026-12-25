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
// l'API X : `deleted` liste les posts supprimés, `down` simule une panne.
type localXAPI struct {
	deleted map[string]bool
	down    bool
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
	for _, out := range []string{`{"ok":false,"error":{"code":"not_found","message":"tweet 88 not found"}}`, `{"ok":true,"data":{}}`} {
		if err := read(out); !errors.Is(err, errTweetNotFound) {
			t.Errorf("%s : %v", out, err)
		}
	}
	for _, code := range []string{"not_authenticated", "rate_limited", "api_error", "query_id_error", "network_error", "account_error"} {
		if err := read(`{"ok":false,"error":{"code":"` + code + `","message":"tweet not found"}}`); err == nil || errors.Is(err, errTweetNotFound) {
			t.Errorf("%s : %v", code, err)
		}
	}
}
