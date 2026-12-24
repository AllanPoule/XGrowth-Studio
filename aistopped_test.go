package main

// Un contenu que l'automatisme n'essaie plus est signalé par
// /api/state, avec une seule ligne de journal, sans rien de nouveau dans
// data.json.

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"
)

func stateStopped(t *testing.T, e *env) map[string][]string {
	t.Helper()
	w := httptest.NewRecorder()
	buildHandler(e.st, ServeOptions{NoAuth: true}).ServeHTTP(w, httptest.NewRequest("GET", "http://localhost/api/state", nil))
	var res struct {
		Data struct {
			AIStopped map[string][]string `json:"aiStopped"`
		} `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &res); err != nil {
		t.Fatal(err)
	}
	return res.Data.AIStopped
}

func TestStoppedContentsAreShownAndLoggedOnce(t *testing.T) {
	for name, fail := range map[string]func(string) error{
		"réponses inutilisables": useless,
		"sans réponse":           func(string) error { return errDown },
	} {
		for _, kind := range []string{aiTriage, aiNews, aiSynthesis} {
			t.Run(name+"/"+kind, func(t *testing.T) {
				e := newEnv(t)
				e.ai.fail = fail
				var pass func()
				var ids []string
				switch kind {
				case aiTriage:
					ids = []string{"a", "b"}
					e.pending(t, ids...)
					pass = func() { e.st.TriagePending(context.Background(), "", true, false) }
				case aiNews:
					ids = []string{"n1"}
					e.newsItem(t, "n1")
					pass = func() {
						// l'actualité reste récente pendant toute la panne
						_ = e.st.store.Update(func(d *Data) error { d.Items[0].FetchedAt = e.now.Add(-time.Hour); return nil })
						e.st.DraftNews(context.Background())
					}
				case aiSynthesis:
					ids = []string{"l1", "l2", "l3"}
					e.feedbacks(t, false, ids...)
					pass = func() { _, _ = e.st.synthesize(context.Background(), "", true) }
				}
				pass()
				if s := stateStopped(t, e)[kind]; len(s) != 0 {
					t.Fatalf("arrêté dès le premier essai : %v", s)
				}
				// les essais d'une panne s'arrêtent après des heures
				for range 80 {
					e.now = e.now.Add(aiRetryMax)
					pass()
				}
				d := e.st.store.Snapshot()
				for _, id := range ids {
					if !d.aiExhausted(kind, id) {
						t.Fatalf("%s n'est pas épuisé : %+v", id, d.AITries)
					}
				}
				got := stateStopped(t, e)[kind]
				slices.Sort(got)
				if !slices.Equal(got, ids) {
					t.Fatalf("arrêtés %v, attendu %v", got, ids)
				}
				// une ligne par arrêt, chaque contenu compté une seule fois ; des
				// contenus essayés ensemble partagent la même ligne
				lines, total := e.logLines("Essais automatiques arrêtés"), 0
				for _, l := range lines {
					var n int
					if _, err := fmt.Sscanf(l[strings.Index(l, "arrêtés pour ")+len("arrêtés pour "):], "%d", &n); err != nil {
						t.Fatal(err)
					}
					total += n
				}
				if total != len(ids) {
					t.Fatalf("%d contenu(s) annoncé(s) pour %d : %v", total, len(ids), lines)
				}
				if l := e.logLines(errDown.Error()); len(l) != 0 {
					t.Fatalf("message du fournisseur au journal : %v", l)
				}
			})
		}
	}
}

// Une réponse qui oublie toujours le même contenu l'épuise aussi.
func TestForgottenItemStopIsLogged(t *testing.T) {
	e := newEnv(t)
	e.pending(t, "a")
	e.st.ai = func(Settings) AI { return forgetAI{e} }
	for range 100 {
		e.st.TriagePending(context.Background(), "", true, false)
		e.now = e.now.Add(time.Hour)
	}
	if l := e.logLines("Essais automatiques arrêtés pour 1 contenu(s)"); len(l) != 1 {
		t.Fatalf("lignes : %v", l)
	}
}

// Un contenu repris à la main n'est plus signalé.
func TestStoppedMentionDisappearsOnceHandled(t *testing.T) {
	e := newEnv(t)
	now := e.now
	if err := e.st.store.Update(func(d *Data) error {
		d.AITries = map[string]AITry{aiKey(aiTriage, "a"): {Count: aiMaxTries}, aiKey(aiNews, "b"): {Lost: aiMaxLost},
			aiKey(aiSynthesis, "l"): {Count: aiMaxTries}, aiKey(aiSynthesis, "ignore"): {Count: aiMaxTries}}
		// b est une actualité que DraftNews prendrait encore
		a := d.Account("main")
		a.Sources.News, a.Watch = true, []WatchTarget{{Kind: "user", Value: "src", Primary: true}}
		d.Items = []*Item{{ID: "a", Account: "main", Status: ItemPending}, {ID: "b", Account: "main", Source: "watch:user:src", Status: ItemPending, TriagedAt: &now, FetchedAt: now}}
		d.Learnings = []Learning{{ID: "l"}, {ID: "ignore", Ignored: true}}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	s := stateStopped(t, e)
	if !slices.Equal(s[aiTriage], []string{"a"}) || !slices.Equal(s[aiNews], []string{"b"}) || !slices.Equal(s[aiSynthesis], []string{"l"}) {
		t.Fatalf("%v", s)
	}
	if err := e.st.store.Update(func(d *Data) error {
		d.Item("a").TriagedAt = &now
		d.Item("b").Status = ItemDrafted
		d.Learnings[0].SynthesizedAt = &now
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	for kind, ids := range stateStopped(t, e) {
		if len(ids) != 0 {
			t.Errorf("%s encore signalé : %v", kind, ids)
		}
	}
}
