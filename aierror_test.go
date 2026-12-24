package main

// Le texte d'un fournisseur ne sort jamais, ni dans la réponse de
// l'API, ni au journal. Le fournisseur factice met un mot repère dans l'erreur.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
)

const providerMarker = "REPERE-fournisseur-7f3a"

var errProvider = errors.New("HTTP 400 : " + providerMarker)

// apiPost appelle une route du studio et rend le corps brut.
func apiPost(t *testing.T, h http.Handler, path, body string) (int, string) {
	t.Helper()
	req := httptest.NewRequest("POST", "http://localhost"+path, strings.NewReader(body))
	req.Header.Set("X-XGrowth", "1")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	return w.Code, w.Body.String()
}

func TestProviderTextNeverLeavesTheAPIOrTheLog(t *testing.T) {
	e := newEnv(t)
	e.pending(t, "a", "b")
	e.feedbacks(t, false, "l1", "l2", "l3")
	e.newsItem(t, "n1")
	if err := e.st.store.Update(func(d *Data) error {
		d.Account("main").Ideas = IdeaSettings{Enabled: true}
		d.Posts = append(d.Posts, &Post{ID: "p1", Account: "main", Kind: "post", Text: "Brouillon", Status: StatusDraft})
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	e.ai.fail = func(string) error { return errProvider }
	logged := []string{}
	e.st.logf = func(f string, a ...any) { logged = append(logged, fmt.Sprintf(f, a...)) }
	h := buildHandler(e.st, ServeOptions{NoAuth: true})

	for path, body := range map[string]string{
		"/api/triage":           `{"account":"main"}`,
		"/api/news/draft":       `{}`,
		"/api/draft":            `{"account":"main","topic":"x","n":1}`,
		"/api/posts/p1/rewrite": `{"feedback":"plus court"}`,
		"/api/rules/synthesize": `{}`,
		"/api/ideas/suggest":    `{"account":"main"}`,
	} {
		_, out := apiPost(t, h, path, body)
		if strings.Contains(out, providerMarker) {
			t.Errorf("%s : le texte du fournisseur est dans la réponse : %s", path, out)
		}
		if !strings.Contains(out, "L'appel à l'IA a échoué") {
			t.Errorf("%s : phrase attendue absente : %s", path, out)
		}
	}
	// le planificateur : journal de data.json et journal du processus
	e.st.TickAI(context.Background())
	d := e.st.store.Snapshot()
	b, _ := json.Marshal(d)
	if strings.Contains(string(b), providerMarker) || strings.Contains(strings.Join(logged, "\n"), providerMarker) {
		t.Fatalf("texte du fournisseur enregistré ou journalisé :\n%s\n%v", b, logged)
	}
	if len(e.logLines("échec")) == 0 {
		t.Fatal("aucune ligne d'échec au journal : le test ne prouve rien")
	}
}

func TestSafeAIErrorKeepsItsCause(t *testing.T) {
	for _, cause := range []error{answered(errProvider), context.DeadlineExceeded, context.Canceled, errProvider} {
		err := safeAIError(fmt.Errorf("%w", cause))
		if !errors.Is(err, cause) || strings.Contains(err.Error(), providerMarker) {
			t.Errorf("%v devient %v", cause, err)
		}
	}
	if err := safeAIError(answered(errProvider)); !errors.Is(err, errAIAnswered) {
		t.Error("« réponse inutilisable » doit rester reconnaissable")
	}
	// notre message sur un modèle refusé reste affiché
	err := safeAIError(validateModel("mauvais modèle"))
	if err == nil || !strings.Contains(err.Error(), "videz le champ Modèle") {
		t.Fatalf("message du modèle perdu : %v", err)
	}
}

func TestAITestButtonHidesProviderText(t *testing.T) {
	fakeCLI(t, "claude", `echo '{"is_error":true,"result":"`+providerMarker+`"}'`)
	r := TestAI(context.Background(), Settings{AIProvider: "claude-code"})
	if r.OK || r.Error == "" || strings.Contains(r.Error, providerMarker) {
		t.Fatalf("bilan du test : %+v", r)
	}
}

func TestManualTriageReportsDraftsLeftUndone(t *testing.T) {
	e := newEnv(t)
	e.pending(t, "agent") // l'IA factice suggère les textes qui parlent d'agent
	e.st.ai = func(Settings) AI {
		return draftFailsAI{e.ai, errProvider}
	}
	r := e.st.TriagePending(context.Background(), "main", false, true)
	if len(r) != 1 || r[0].Triaged != 1 || r[0].Drafted != 0 || !strings.Contains(r[0].Error, "1 brouillon(s) non rédigé(s)") || strings.Contains(r[0].Error, providerMarker) {
		t.Fatalf("résultat mixte attendu : %+v", r)
	}
}

// draftFailsAI trie avec l'IA factice, puis échoue à chaque rédaction.
type draftFailsAI struct {
	AI
	err error
}

func (f draftFailsAI) JSON(ctx context.Context, system, user string, schema map[string]any, out any) error {
	if strings.HasPrefix(user, "Trie ces contenus") {
		return f.AI.JSON(ctx, system, user, schema, out)
	}
	return f.err
}

func TestStarsReadErrorShowsNoRawText(t *testing.T) {
	srv := httptest.NewServer(http.NotFoundHandler())
	srv.Close() // injoignable
	old := githubAPI
	githubAPI = srv.URL
	t.Cleanup(func() { githubAPI = old })
	if _, err := fetchStars(context.Background(), "moi"); err == nil || err.Error() != "GitHub : injoignable" {
		t.Fatalf("erreur : %v", err)
	}
}

func TestWatchReadErrorShowsNoRawText(t *testing.T) {
	for _, c := range []struct {
		err  error
		want string
	}{
		{&xapiHTTPError{status: 401, msg: "API X GET /x : HTTP 401 " + providerMarker}, "HTTP 401"},
		{&agentxError{"search", providerMarker, "unauthorized"}, "(unauthorized)"},
		{&agentxError{"search", "m", providerMarker + " avec espaces"}, "lecture sur X impossible :"},
		{fmt.Errorf("agentx search : exit status 1 auth_token=%s", providerMarker), "lecture sur X impossible :"},
		{context.DeadlineExceeded, "délai dépassé"},
		{ownError{errors.New("binaire agentx introuvable")}, "introuvable"},
	} {
		if got := xReadError(c.err); strings.Contains(got, providerMarker) || !strings.Contains(got, c.want) {
			t.Errorf("%v devient %q, attendu %q", c.err, got, c.want)
		}
	}
	// le même par la route : un agentx factice écrit un secret sur sa sortie d'erreur
	e := newEnv(t)
	e.st.backendFor = BackendFor
	fake := fakeCLI(t, "agentx", `echo "auth_token=`+providerMarker+`" >&2; exit 1`)
	t.Setenv("AGENTX_BIN", fake+string(os.PathSeparator)+"agentx")
	if err := e.st.store.Update(func(d *Data) error {
		a := d.Account("main")
		a.Backend, a.AgentxAccount = "agentx", "main"
		a.Watch = []WatchTarget{{ID: "w1", Kind: "user", Value: "src"}}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	_, out := apiPost(t, buildHandler(e.st, ServeOptions{NoAuth: true}), "/api/fetch", `{}`)
	b, _ := json.Marshal(e.st.store.Snapshot())
	if strings.Contains(out, providerMarker) || strings.Contains(string(b), providerMarker) || !strings.Contains(out, "lecture sur X impossible") {
		t.Fatalf("réponse : %s", out)
	}
}
