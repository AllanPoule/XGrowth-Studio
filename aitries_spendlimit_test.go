package main

// KIN-1539 : un plafond de dépense de l'API Claude répond en HTTP 400, comme une
// demande mal formée. Ces essais passent par le vrai client, contre un faux
// serveur local : seul le statut HTTP décide de la famille de l'erreur.

import (
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
)

const spendLimitBody = `{"type":"error","error":{"type":"invalid_request_error","message":"You have reached your specified API usage limits."}}`

// apiStub : API Claude locale qui répond 400 tant que refuse dit oui, sinon un
// tri complet des contenus demandés.
type apiStub struct {
	mu     sync.Mutex
	calls  int
	refuse func(request string) bool
}

func (s *apiStub) count() int { s.mu.Lock(); defer s.mu.Unlock(); return s.calls }

func (s *apiStub) set(refuse func(string) bool) { s.mu.Lock(); defer s.mu.Unlock(); s.refuse = refuse }

// useAPIStub branche le studio sur le client de l'API Claude et sur apiStub.
func useAPIStub(t *testing.T, e *env, refuse func(string) bool) *apiStub {
	t.Helper()
	s := &apiStub{refuse: refuse}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		s.mu.Lock()
		s.calls++
		refused := s.refuse(string(body))
		s.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		if refused {
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(spendLimitBody))
			return
		}
		var results []string
		// les guillemets des identifiants sont échappés dans le corps JSON
		for _, part := range strings.Split(string(body), `id=\"`)[1:] {
			id := part[:strings.Index(part, `\"`)]
			results = append(results, `{"id":"`+id+`","score":8,"keep":false,"reason":"r","angle":"a"}`)
		}
		_, _ = w.Write([]byte(claudeMsg("end_turn", `{"results":[`+strings.Join(results, ",")+`]}`)))
	}))
	t.Cleanup(srv.Close)
	t.Setenv("ANTHROPIC_BASE_URL", srv.URL)
	t.Setenv("ANTHROPIC_API_KEY", fakeKey)
	t.Setenv("ANTHROPIC_AUTH_TOKEN", "")
	e.st.ai = func(Settings) AI { return NewClaudeAI("", "") }
	return s
}

func always(string) bool { return true }
func never(string) bool  { return false }

func (s *apiStub) run(t *testing.T, e *env, minutes int) []int {
	t.Helper()
	e.st.store.noFsync = true
	return e.minutes(t, minutes, s.count, func() { e.st.TickAI(t.Context()) })
}

func TestSpendLimitDoesNotDropTheContent(t *testing.T) {
	e := newEnv(t)
	e.pending(t, "i1")
	api := useAPIStub(t, e, always)
	at := api.run(t, e, 60)
	if !slices.Equal(at, hourDown) {
		t.Fatalf("appels aux minutes %v, attendu %v", at, hourDown)
	}
	d := e.st.store.Snapshot()
	if got := d.AITries[aiKey(aiTriage, "i1")]; got.Count != 0 || got.Lost != len(hourDown) {
		t.Fatalf("le plafond a consommé les 5 essais : %+v", got)
	}
	if d.aiExhausted(aiTriage, "i1") {
		t.Fatal("contenu abandonné")
	}
	for _, l := range e.logLines("tri IA") {
		if !strings.Contains(l, "sans réponse") || strings.Contains(l, "usage limits") {
			t.Fatalf("journal : %q", l)
		}
	}
}

func TestSpendLimitOfThreeHoursThenRecovery(t *testing.T) {
	e := newEnv(t)
	all := ids("i", 30)
	e.pending(t, all...)
	api := useAPIStub(t, e, always)
	at := api.run(t, e, 180)
	if want := append(slices.Clone(hourDown), 63, 123); !slices.Equal(at, want) {
		t.Fatalf("appels aux minutes %v, attendu %v", at, want)
	}
	api.set(never)
	api.run(t, e, 70)
	d := e.st.store.Snapshot()
	for _, id := range all {
		if d.Item(id).TriagedAt == nil {
			t.Fatalf("%s non traité seul après la levée du plafond", id)
		}
	}
	if len(d.AITries) != 0 {
		t.Fatalf("essais restants : %v", d.AITries)
	}
}

// La limite connue : un plafond qui dure épuise les essais sans réponse.
func TestLongSpendLimitStopsTheContentAfter24Tries(t *testing.T) {
	e := newEnv(t)
	e.pending(t, "i1")
	api := useAPIStub(t, e, always)
	at := api.run(t, e, 36*60)
	if len(at) != aiMaxLost || at[len(at)-1] != 63+17*60 {
		t.Fatalf("appels aux minutes %v", at)
	}
	api.set(never)
	if more := api.run(t, e, 120); len(more) != 0 {
		t.Fatalf("contenu repris seul après son plafond : %v", more)
	}
	e.st.TriagePending(t.Context(), "main", false, false)
	if e.st.store.Snapshot().Item("i1").TriagedAt == nil {
		t.Fatal("reprise à la main impossible")
	}
}

// Un contenu que l'API refuse à chaque fois : les autres passent, il s'arrête à
// sa limite, et l'action manuelle marche.
func TestContentAlwaysRefusedWith400(t *testing.T) {
	e := newEnv(t)
	all := ids("i", 10)
	e.pending(t, all...)
	poisoned := 0
	api := useAPIStub(t, e, func(request string) bool {
		if !strings.Contains(request, `id=\"i04\"`) {
			return false
		}
		poisoned++
		return true
	})
	api.run(t, e, 24*60+120)
	d := e.st.store.Snapshot()
	for _, id := range all {
		if done := d.Item(id).TriagedAt != nil; done == (id == "i04") {
			t.Fatalf("%s : noté=%v", id, done)
		}
	}
	if got := d.AITries[aiKey(aiTriage, "i04")]; got.Count != 0 || got.Lost != aiMaxLost {
		t.Fatalf("compteurs %+v", got)
	}
	calls := poisoned
	api.run(t, e, 180)
	if poisoned != calls {
		t.Fatal("contenu encore essayé après sa limite")
	}
	api.set(never)
	e.st.TriagePending(t.Context(), "main", false, false)
	if e.st.store.Snapshot().Item("i04").TriagedAt == nil {
		t.Fatal("tri à la main impossible")
	}
}
