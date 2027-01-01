package main

// Demandes répétées (en-tête X-XGrowth-Request) : IA et X factices seulement.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"
)

const (
	reqA = "aaaaaaaaaaaaaaaa0000000000000001"
	reqB = "bbbbbbbbbbbbbbbb0000000000000002"
)

// heldAI retient chaque appel jusqu'à release (ou l'annulation du contexte),
// puis laisse répondre l'IA factice.
type heldAI struct {
	AI
	started chan context.Context
	release chan struct{}
	onStop  func() // appelé quand le contexte est annulé
}

func (h *heldAI) JSON(ctx context.Context, system, user string, schema map[string]any, out any) error {
	h.started <- ctx
	select {
	case <-h.release:
		return h.AI.JSON(ctx, system, user, schema, out)
	case <-ctx.Done():
		if h.onStop != nil {
			h.onStop()
		}
		return ctx.Err()
	}
}

func hold(e *env) *heldAI {
	h := &heldAI{AI: e.st.ai(Settings{}), started: make(chan context.Context, 100), release: make(chan struct{})}
	e.st.ai = func(Settings) AI { return h }
	return h
}

func (h *heldAI) wait(t *testing.T) context.Context {
	t.Helper()
	select {
	case ctx := <-h.started:
		return ctx
	case <-time.After(10 * time.Second):
		t.Fatal("l'IA n'a pas été appelée")
		return nil
	}
}

func newReq(ctx context.Context, base, id, path, body string) *http.Request {
	req, _ := http.NewRequestWithContext(ctx, "POST", base+path, strings.NewReader(body))
	req.Header.Set("X-XGrowth", "1")
	if id != "" {
		req.Header.Set(requestHeader, id)
	}
	return req
}

// ask envoie une demande au gestionnaire, sans réseau.
func ask(h http.Handler, id, path, body string) (int, string) {
	w := httptest.NewRecorder()
	h.ServeHTTP(w, newReq(context.Background(), "http://localhost", id, path, body))
	return w.Code, w.Body.String()
}

type answer struct {
	code int
	body string
}

// askLater envoie la demande en parallèle.
func askLater(h http.Handler, id, path, body string) chan answer {
	ch := make(chan answer, 1)
	go func() { c, b := ask(h, id, path, body); ch <- answer{c, b} }()
	return ch
}

func got(t *testing.T, ch chan answer, what string) answer {
	t.Helper()
	select {
	case a := <-ch:
		return a
	case <-time.After(10 * time.Second):
		t.Fatalf("%s : aucune réponse", what)
		return answer{}
	}
}

func stateOf(e *env) string {
	b, _ := json.Marshal(e.st.store.Snapshot())
	return string(b)
}

type onceCase struct {
	route string // tel qu'inscrit dans server.go
	noAI  bool
	setup func(t *testing.T) (e *env, path, body string, calls func() int)
}

func onceCases() []onceCase {
	plain := func(path, body string, prep func(t *testing.T, e *env)) func(t *testing.T) (*env, string, string, func() int) {
		return func(t *testing.T) (*env, string, string, func() int) {
			e := newEnv(t)
			if prep != nil {
				prep(t, e)
			}
			return e, path, body, e.ai.count
		}
	}
	change := func(t *testing.T, e *env, fn func(d *Data)) {
		t.Helper()
		if err := e.st.store.Update(func(d *Data) error { fn(d); return nil }); err != nil {
			t.Fatal(err)
		}
	}
	return []onceCase{
		{route: "/api/draft", setup: plain("/api/draft", `{"account":"main","topic":"x","n":2}`, nil)},
		{route: "/api/write", noAI: true, setup: plain("/api/write", `{"account":"main","text":"Écrit à la main"}`, nil)},
		{route: "/api/reply", setup: plain("/api/reply", `{"account":"main","ref":"123456"}`, nil)},
		{route: "/api/reply-draft", setup: func(t *testing.T) (*env, string, string, func() int) {
			e, _ := liEnv(t, "manual", false)
			return e, "/api/reply-draft", `{"account":"pro","target":"Un commentaire collé"}`, e.ai.count
		}},
		{route: "/api/reddit/draft", setup: func(t *testing.T) (*env, string, string, func() int) {
			r := newReplyEnv(t, plainFR)
			it := r.addItem(t, "selfhosted", "abc123", "Veille client", frThread)
			return r.env, "/api/reddit/draft", `{"account":"main","item":"` + it.ID + `"}`, r.ai.count
		}},
		{route: "/api/reddit/add-url", setup: func(t *testing.T) (*env, string, string, func() int) {
			r := newReplyEnv(t, plainFR)
			r.byID["srv123"] = thread("selfhosted", "srv123", "Fil par lien", frThread, r.now.Unix())
			return r.env, "/api/reddit/add-url", `{"account":"main","url":"https://www.reddit.com/r/selfhosted/comments/srv123/x/","draft":true}`, r.ai.count
		}},
		{route: "/api/inbox/{id}/draft", setup: plain("/api/inbox/in1/draft", `{}`, func(t *testing.T, e *env) {
			change(t, e, func(d *Data) {
				d.Inbox = append(d.Inbox, &InboxEntry{ID: "in1", Account: "main", ReplyID: "5001", Author: "bob", Text: "Et chez vous ?", PostText: "Mon post"})
			})
		})},
		{route: "/api/ideas/suggest", setup: plain("/api/ideas/suggest", `{"account":"main"}`, func(t *testing.T, e *env) {
			change(t, e, func(d *Data) { d.Account("main").Ideas = IdeaSettings{Enabled: true, AutoDraft: true} })
		})},
		{route: "/api/ideas/{id}/draft", setup: plain("/api/ideas/id1/draft", `{}`, func(t *testing.T, e *env) {
			change(t, e, func(d *Data) {
				d.Ideas = append(d.Ideas, &Idea{ID: "id1", Account: "main", Title: "Idée", Status: IdeaProposed})
			})
		})},
		{route: "/api/accounts/{name}/plan-week", setup: func(t *testing.T) (*env, string, string, func() int) {
			e, _ := liEnv(t, "manual", false)
			return e, "/api/accounts/pro/plan-week", `{}`, e.ai.count
		}},
		{route: "/api/news/draft", setup: plain("/api/news/draft", `{}`, func(t *testing.T, e *env) { e.newsItem(t, "n1") })},
		{route: "/api/triage", setup: plain("/api/triage", `{"account":"main"}`, func(t *testing.T, e *env) { e.pending(t, "a", "b") })},
		{route: "/api/campaigns/{id}/run", setup: func(t *testing.T) (*env, string, string, func() int) {
			e := newEnv(t)
			e.x.feed = []Tweet{feedTweet("1", "alice", "Impossible de savoir ce que l'agent a modifié", 1)}
			c, err := e.st.SaveCampaign(testCampaign())
			if err != nil {
				t.Fatal(err)
			}
			return e, "/api/campaigns/" + c.ID + "/run", `{}`, e.ai.count
		}},
		{route: "/api/posts/{id}/rewrite", setup: plain("/api/posts/p1/rewrite", `{"feedback":"plus court"}`, func(t *testing.T, e *env) {
			change(t, e, func(d *Data) {
				d.Posts = append(d.Posts, &Post{ID: "p1", Account: "main", Kind: "post", Text: "Brouillon", Status: StatusDraft})
			})
		})},
		{route: "/api/rules/synthesize", setup: plain("/api/rules/synthesize", `{"account":"main"}`, func(t *testing.T, e *env) { e.feedbacks(t, false, "l1", "l2", "l3") })},
		{route: "/api/rules/analyze", setup: plain("/api/rules/analyze", `{"account":"main"}`, func(t *testing.T, e *env) { perfFixture(t, e, "main") })},
		{route: "/api/campaigns", noAI: true, setup: plain("/api/campaigns", `{"account":"main","name":"Neuve"}`, nil)},
		{route: "/api/learnings", noAI: true, setup: plain("/api/learnings", `{"account":"main","text":"une leçon"}`, nil)},
		{route: "/api/watch", noAI: true, setup: plain("/api/watch", `{"account":"main","kind":"user","value":"source"}`, nil)},
	}
}

// Les 19 routes : renvoyée après coup, ou pendant le premier traitement, la même
// demande rend la même réponse, sans second appel à l'IA ni contenu en plus.
func TestRepeatedRequestIsHandledOnce(t *testing.T) {
	src, err := os.ReadFile("server.go")
	if err != nil {
		t.Fatal(err)
	}
	inCode := map[string]bool{}
	for _, m := range regexp.MustCompile(`\n\tpostOnce\("([^"]+)"`).FindAllStringSubmatch(string(src), -1) {
		inCode[m[1]] = true
	}
	cases := onceCases()
	for _, c := range cases {
		if !inCode[c.route] {
			t.Errorf("%s ne passe pas par le registre", c.route)
		}
		t.Run("ensuite "+c.route, func(t *testing.T) {
			e, path, body, calls := c.setup(t)
			h := buildHandler(e.st, ServeOptions{NoAuth: true})
			before := stateOf(e)
			code, first := ask(h, reqA, path, body)
			n, state := calls(), stateOf(e)
			if code != 200 || state == before || (n == 0) != c.noAI {
				t.Fatalf("première demande : %d, %d appel(s) à l'IA, %s", code, n, first)
			}
			// les champs dans un autre ordre, ou des espaces : la même demande
			code, second := ask(h, reqA, path, " "+strings.Replace(body, ":", ": ", 1))
			if code != 200 || second != first {
				t.Errorf("réponse différente : %d\n%s\n%s", code, first, second)
			}
			if calls() != n || stateOf(e) != state {
				t.Errorf("traitée deux fois : %d appel(s) à l'IA au lieu de %d", calls(), n)
			}
		})
		if c.noAI {
			continue
		}
		t.Run("pendant "+c.route, func(t *testing.T) {
			ref, path, body, refCalls := c.setup(t)
			ask(buildHandler(ref.st, ServeOptions{NoAuth: true}), "", path, body)
			posts := len(ref.st.store.Snapshot().Posts)

			e, path, body, calls := c.setup(t)
			held := hold(e)
			h := buildHandler(e.st, ServeOptions{NoAuth: true})
			a := askLater(h, reqA, path, body)
			held.wait(t)
			b := askLater(h, reqA, path, body)
			time.Sleep(30 * time.Millisecond) // le temps d'arriver ; plus lente, elle aurait le résultat fini
			close(held.release)
			x, y := got(t, a, "première"), got(t, b, "seconde")
			if x.code != 200 || x != y {
				t.Errorf("réponses différentes :\n%+v\n%+v", x, y)
			}
			if calls() != refCalls() || len(e.st.store.Snapshot().Posts) != posts {
				t.Errorf("%d appel(s) à l'IA au lieu de %d, %d post(s) au lieu de %d", calls(), refCalls(), len(e.st.store.Snapshot().Posts), posts)
			}
		})
	}
	if len(cases) != 19 || len(inCode) != 19 {
		t.Errorf("%d routes testées, %d dans server.go, 19 attendues", len(cases), len(inCode))
	}
}

// La connexion tombe pendant l'appel à l'IA : le travail continue, sous un
// plafond, et la demande répétée en reçoit le résultat.
func TestDroppedConnectionKeepsWorking(t *testing.T) {
	e := newEnv(t)
	held := hold(e)
	srv := httptest.NewServer(buildHandler(e.st, ServeOptions{NoAuth: true}))
	defer srv.Close()
	const body = `{"account":"main","topic":"x"}`
	ctx, drop := context.WithCancel(context.Background())
	gone := make(chan error, 1)
	go func() {
		_, err := http.DefaultClient.Do(newReq(ctx, srv.URL, reqA, "/api/draft", body))
		gone <- err
	}()
	aiCtx := held.wait(t)
	if at, ok := aiCtx.Deadline(); !ok || time.Until(at) > requestTimeout || time.Until(at) < requestTimeout-time.Minute {
		t.Errorf("plafond du traitement : %v %v", at, ok)
	}
	drop()
	if err := <-gone; err == nil {
		t.Fatal("prérequis : la première connexion devait tomber")
	}
	select {
	case <-aiCtx.Done():
		t.Fatal("la coupure a annulé l'appel à l'IA")
	case <-time.After(200 * time.Millisecond):
	}
	second := make(chan answer, 1)
	go func() {
		r, err := http.DefaultClient.Do(newReq(context.Background(), srv.URL, reqA, "/api/draft", body))
		if err != nil {
			second <- answer{0, err.Error()}
			return
		}
		defer r.Body.Close()
		var b bytes.Buffer
		_, _ = b.ReadFrom(r.Body)
		second <- answer{r.StatusCode, b.String()}
	}()
	close(held.release)
	a := got(t, second, "demande répétée")
	if a.code != 200 || strings.Count(a.body, `"rationale"`) != 2 || e.ai.count() != 1 || len(e.st.store.Snapshot().Posts) != 2 {
		t.Fatalf("%d appel(s), %d post(s), réponse %+v", e.ai.count(), len(e.st.store.Snapshot().Posts), a)
	}
}

// Sans l'en-tête, rien ne change : deux demandes font deux lots, et une
// connexion coupée annule l'appel à l'IA.
func TestRequestWithoutIDIsUnchanged(t *testing.T) {
	e := newEnv(t)
	h := buildHandler(e.st, ServeOptions{NoAuth: true})
	_, a := ask(h, "", "/api/draft", `{"account":"main"}`)
	_, b := ask(h, "", "/api/draft", `{"account":"main"}`)
	if a == b || e.ai.count() != 2 || len(e.st.store.Snapshot().Posts) != 4 {
		t.Fatalf("%d appel(s), %d post(s)", e.ai.count(), len(e.st.store.Snapshot().Posts))
	}
	held := hold(e)
	srv := httptest.NewServer(h)
	defer srv.Close()
	ctx, drop := context.WithCancel(context.Background())
	go func() { _, _ = http.DefaultClient.Do(newReq(ctx, srv.URL, "", "/api/draft", `{"account":"main"}`)) }()
	aiCtx := held.wait(t)
	drop()
	select {
	case <-aiCtx.Done():
	case <-time.After(10 * time.Second):
		t.Fatal("la coupure n'annule plus l'appel à l'IA")
	}
}

// Identifiant déjà pris par une autre demande, ou mal formé : refus, rien n'est
// écrit, l'IA n'est pas appelée, et l'identifiant n'est pas répété.
func TestRequestIDRefused(t *testing.T) {
	e := newEnv(t)
	p := e.draft(t, "à valider")
	h := buildHandler(e.st, ServeOptions{NoAuth: true})
	if code, out := ask(h, reqA, "/api/draft", `{"account":"main","topic":"x"}`); code != 200 {
		t.Fatal(out)
	}
	n, state := e.ai.count(), stateOf(e)
	refused := func(what, want string, w *httptest.ResponseRecorder) {
		t.Helper()
		if w.Code != 400 || !strings.Contains(w.Body.String(), want) || strings.Contains(w.Body.String(), reqA) {
			t.Errorf("%s : %d %s", what, w.Code, w.Body.String())
		}
		if e.ai.count() != n || stateOf(e) != state {
			t.Fatalf("%s : la demande refusée a été traitée", what)
		}
	}
	try := func(path, body string, ids ...string) *httptest.ResponseRecorder {
		req := newReq(context.Background(), "http://localhost", "", path, body)
		req.Header[http.CanonicalHeaderKey(requestHeader)] = ids
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		return w
	}
	refused("autre corps", "déjà utilisé", try("/api/draft", `{"account":"main","topic":"y"}`, reqA))
	refused("autre route", "déjà utilisé", try("/api/ideas/suggest", `{"account":"main","topic":"x"}`, reqA))
	for _, id := range []string{"", "court", strings.Repeat("a", 15), strings.Repeat("a", 65), reqA + "\n", reqA + " x", "aaaaaaaaaaaaaaaa/..", "éééééééééééééééé"} {
		refused(fmt.Sprintf("%q", id), "identifiant de demande invalide", try("/api/write", `{"account":"main","text":"t"}`, id))
		refused(fmt.Sprintf("validation %q", id), "identifiant de demande invalide", try("/api/posts/"+p.ID+"/validate", `{"by":"Allan"}`, id))
	}
	refused("deux identifiants", "identifiant de demande invalide", try("/api/write", `{"account":"main","text":"t"}`, reqA, reqB))
	for _, id := range []string{strings.Repeat("a", 16), strings.Repeat("Z", 60) + "-_09"} {
		if w := try("/api/write", `{"account":"main","text":"t"}`, id); w.Code != 200 {
			t.Errorf("%q refusé : %s", id, w.Body.String())
		}
	}
}

// Un échec n'est pas retenu : la demande en attente reçoit la même erreur, et la
// suivante relance le traitement avec le même identifiant.
func TestFailedRequestIsTriedAgain(t *testing.T) {
	e := newEnv(t)
	var fail error = errProvider
	e.ai.fail = func(string) error { return fail }
	held := hold(e)
	h := buildHandler(e.st, ServeOptions{NoAuth: true})
	a := askLater(h, reqA, "/api/draft", `{"account":"main"}`)
	held.wait(t)
	b := askLater(h, reqA, "/api/draft", `{"account":"main"}`)
	time.Sleep(30 * time.Millisecond)
	close(held.release)
	x, y := got(t, a, "première"), got(t, b, "en attente")
	if x.code != 400 || x != y || e.ai.count() != 1 {
		t.Fatalf("%d appel(s) à l'IA\n%+v\n%+v", e.ai.count(), x, y)
	}
	fail = nil
	if code, out := ask(h, reqA, "/api/draft", `{"account":"main"}`); code != 200 || len(e.st.store.Snapshot().Posts) != 2 {
		t.Fatalf("nouvel essai : %d %s", code, out)
	}
}

// Un panic libère l'identifiant et la demande en attente. Ni l'identifiant, ni
// le corps, ni la réponse gardée ne vont dans un journal ou un message.
func TestPanicFreesTheRequest(t *testing.T) {
	e := newEnv(t)
	boom := true
	e.ai.fail = func(string) error {
		if boom {
			panic("panne fictive")
		}
		return nil
	}
	held := hold(e)
	var mu sync.Mutex
	var logged bytes.Buffer
	note := func(b []byte) (int, error) { mu.Lock(); defer mu.Unlock(); return logged.Write(b) }
	e.st.logf = func(f string, a ...any) { _, _ = note([]byte(fmt.Sprintf(f, a...))) }
	h := buildHandler(e.st, ServeOptions{NoAuth: true})
	srv := httptest.NewUnstartedServer(h)
	srv.Config.ErrorLog = log.New(writerFunc(note), "", 0)
	srv.Start()
	defer srv.Close()
	const body = `{"account":"main","topic":"sujet-confidentiel"}`
	first := make(chan error, 1)
	go func() {
		_, err := http.DefaultClient.Do(newReq(context.Background(), srv.URL, reqA, "/api/draft", body))
		first <- err
	}()
	held.wait(t)
	b := askLater(h, reqA, "/api/draft", body)
	time.Sleep(30 * time.Millisecond)
	close(held.release)
	if err := <-first; err == nil {
		t.Error("le panic doit suivre son cours : connexion fermée")
	}
	y := got(t, b, "en attente")
	if y.code != 400 || !strings.Contains(y.body, "erreur interne") || strings.Contains(y.body, reqA) {
		t.Errorf("demande en attente : %+v", y)
	}
	boom = false
	code, out := ask(h, reqA, "/api/draft", body)
	if code != 200 {
		t.Errorf("nouvel essai : %d %s", code, out)
	}
	srv.Close()
	mu.Lock()
	defer mu.Unlock()
	if !strings.Contains(logged.String(), "panne fictive") {
		t.Error("prérequis : le panic devait être journalisé par le serveur")
	}
	for _, secret := range []string{reqA, "sujet-confidentiel", "Premier brouillon"} {
		if strings.Contains(logged.String(), secret) {
			t.Errorf("%q au journal", secret)
		}
		if secret != "Premier brouillon" && strings.Contains(stateOf(e), secret) {
			t.Errorf("%q dans les données", secret)
		}
	}
}

type writerFunc func([]byte) (int, error)

func (f writerFunc) Write(b []byte) (int, error) { return f(b) }

// Dix minutes après la fin, pas après le début.
func TestRequestResultIsForgotten(t *testing.T) {
	e := newEnv(t)
	h := buildHandler(e.st, ServeOptions{NoAuth: true})
	const body = `{"account":"main","text":"t"}`
	_, first := ask(h, reqA, "/api/write", body)
	e.now = e.now.Add(requestKeep - time.Second)
	if _, out := ask(h, reqA, "/api/write", body); out != first {
		t.Fatalf("oublié trop tôt : %s", out)
	}
	e.now = e.now.Add(time.Second)
	if _, out := ask(h, reqA, "/api/write", body); out == first || len(e.st.store.Snapshot().Posts) != 2 {
		t.Fatalf("toujours rendu après %s", requestKeep)
	}

	now := e.now
	l := newRequestLog(context.Background(), func() time.Time { return now })
	x, _, _ := l.begin(reqA, [32]byte{})
	now = now.Add(time.Hour)
	if _, first, err := l.begin(reqA, [32]byte{}); first || err != nil {
		t.Fatal("une demande en cours a été oubliée")
	}
	l.end(reqA, x, response{}, true)
	now = now.Add(requestKeep - time.Second)
	if _, first, _ := l.begin(reqA, [32]byte{}); first {
		t.Fatal("la durée doit partir de la fin du traitement")
	}
}

// 64 demandes au plus : la plus ancienne finie part, jamais une demande en cours.
func TestRequestLogIsBounded(t *testing.T) {
	now := time.Date(2026, 11, 18, 8, 0, 0, 0, time.UTC)
	l := newRequestLog(context.Background(), func() time.Time { return now })
	id := func(i int) string { return fmt.Sprintf("demande-%016d", i) }
	entries := make([]*requestEntry, 64)
	for i := range entries {
		e, first, err := l.begin(id(i), [32]byte{})
		if !first || err != nil {
			t.Fatal(i, err)
		}
		entries[i] = e
	}
	if _, _, err := l.begin(id(64), [32]byte{}); !errors.Is(err, errRequestsFull) {
		t.Fatalf("64 en cours : refus attendu, reçu %v", err)
	}
	for _, i := range []int{7, 3, 9} { // 7 finit d'abord, bien que 0 soit la plus ancienne
		l.end(id(i), entries[i], response{}, true)
		now = now.Add(time.Second)
	}
	if _, first, err := l.begin(id(64), [32]byte{}); !first || err != nil {
		t.Fatal(err)
	}
	if len(l.entries) != 64 || l.entries[id(7)] != nil || l.entries[id(3)] == nil || l.entries[id(9)] == nil || l.entries[id(0)] == nil {
		t.Fatalf("%d entrées ; la plus ancienne finie devait partir, elle seule", len(l.entries))
	}

	// par la route : un refus clair, rien n'est écrit
	e := newEnv(t)
	h := buildHandler(e.st, ServeOptions{NoAuth: true, requests: func() *requestLog {
		l := newRequestLog(context.Background(), e.st.now)
		for i := range 64 {
			_, _, _ = l.begin(id(i), [32]byte{})
		}
		return l
	}()})
	if code, out := ask(h, reqA, "/api/write", `{"account":"main","text":"t"}`); code != 400 || !strings.Contains(out, "trop de demandes en cours") || len(e.st.store.Snapshot().Posts) != 0 {
		t.Fatalf("%d %s", code, out)
	}
}

// Une demande qui attend cesse d'attendre si sa connexion tombe ou si le studio
// s'arrête, même quand le premier traitement ne rend pas la main.
func TestWaitingRequestGivesUp(t *testing.T) {
	e := newEnv(t)
	free := make(chan struct{})
	e.ai.fail = func(string) error { <-free; return errProvider } // sourd à l'annulation
	ctx, stop := context.WithCancel(context.Background())
	defer stop()
	l := newRequestLog(ctx, e.st.now)
	h := buildHandler(e.st, ServeOptions{NoAuth: true, requests: l})
	first := askLater(h, reqA, "/api/draft", `{"account":"main"}`)
	for start := time.Now(); e.ai.count() == 0; time.Sleep(time.Millisecond) {
		if time.Since(start) > 10*time.Second {
			t.Fatal("l'IA n'a pas été appelée")
		}
	}
	waiting := func(ctx context.Context) chan answer {
		ch := make(chan answer, 1)
		go func() {
			w := httptest.NewRecorder()
			h.ServeHTTP(w, newReq(ctx, "http://localhost", reqA, "/api/draft", `{"account":"main"}`))
			ch <- answer{w.Code, w.Body.String()}
		}()
		return ch
	}
	conn, drop := context.WithCancel(context.Background())
	dropped, other := waiting(conn), waiting(context.Background())
	drop()
	if a := got(t, dropped, "connexion coupée"); a.body != "" {
		t.Errorf("connexion coupée : %+v", a)
	}
	select {
	case a := <-other:
		t.Fatalf("la coupure d'une demande a libéré l'autre : %+v", a)
	case <-time.After(30 * time.Millisecond):
	}
	stop()
	if a := got(t, other, "arrêt du studio"); a.code != 400 || !strings.Contains(a.body, "le studio s'arrête") {
		t.Errorf("arrêt : %+v", a)
	}
	if l.stop(20 * time.Millisecond) {
		t.Error("stop doit dire qu'une demande tourne encore")
	}
	if code, out := ask(h, reqB, "/api/write", `{"account":"main","text":"t"}`); code != 400 || !strings.Contains(out, "le studio s'arrête") {
		t.Errorf("nouvelle demande pendant l'arrêt : %d %s", code, out)
	}
	close(free)
	got(t, first, "première")
	if !l.stop(time.Second) {
		t.Error("plus rien ne tourne")
	}
}

// Arrêt du studio alors que la connexion de la demande est déjà tombée : l'appel
// à l'IA est annulé, et serve attend qu'il ait vraiment fini.
func TestShutdownCancelsDetachedRequest(t *testing.T) {
	e := newEnv(t)
	held := hold(e)
	var mu sync.Mutex
	stopped := false
	held.onStop = func() {
		time.Sleep(100 * time.Millisecond) // une CLI met un moment à mourir
		mu.Lock()
		stopped = true
		mu.Unlock()
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := ln.Addr().String()
	ln.Close()
	ctx, stop := context.WithCancel(context.Background())
	defer stop()
	served := make(chan error, 1)
	go func() { served <- serve(ctx, e.st, ServeOptions{Addr: addr, NoAuth: true}) }()
	for start := time.Now(); ; time.Sleep(5 * time.Millisecond) {
		if c, err := net.Dial("tcp", addr); err == nil {
			c.Close()
			break
		}
		if time.Since(start) > 10*time.Second {
			t.Fatal("le serveur ne démarre pas")
		}
	}
	conn, drop := context.WithCancel(context.Background())
	gone := make(chan struct{})
	go func() {
		_, _ = http.DefaultClient.Do(newReq(conn, "http://"+addr, reqA, "/api/draft", `{"account":"main"}`))
		close(gone)
	}()
	aiCtx := held.wait(t)
	drop()
	<-gone
	time.Sleep(50 * time.Millisecond)
	if aiCtx.Err() != nil {
		t.Fatal("prérequis : la coupure ne doit pas annuler l'appel")
	}
	stop()
	select {
	case err := <-served:
		if err != nil {
			t.Error(err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("le serveur ne s'arrête pas")
	}
	mu.Lock()
	defer mu.Unlock()
	if !stopped {
		t.Fatal("serve a rendu la main avant la fin de l'appel à l'IA")
	}
}

// Hôte, session, en-tête X-XGrowth et taille du corps passent avant le registre.
// Une réponse gardée n'est jamais rendue sans session valide, même à une demande
// dont la session tombe pendant l'attente.
func TestStoredResponseNeedsTheUsualChecks(t *testing.T) {
	e := newEnv(t)
	if err := SetPassword(e.st.store, "motdepasse-solide"); err != nil {
		t.Fatal(err)
	}
	l := newRequestLog(context.Background(), e.st.now)
	h := buildHandler(e.st, ServeOptions{requests: l})
	login := httptest.NewRecorder()
	h.ServeHTTP(login, newReq(context.Background(), "http://localhost", "", "/api/auth/login", `{"password":"motdepasse-solide"}`))
	if login.Code != 200 || len(login.Result().Cookies()) != 1 {
		t.Fatalf("connexion : %d %s", login.Code, login.Body.String())
	}
	cookie := login.Result().Cookies()[0]
	const body = `{"account":"main","topic":"x"}`
	send := func(id, body string, change func(r *http.Request)) answer {
		req := newReq(context.Background(), "http://localhost", id, "/api/draft", body)
		req.AddCookie(cookie)
		if change != nil {
			change(req)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		return answer{w.Code, w.Body.String()}
	}
	first := send(reqA, body, nil)
	if first.code != 200 || send(reqA, body, nil) != first {
		t.Fatalf("prérequis : la réponse devait être gardée, %+v", first)
	}
	big := `{"account":"main","topic":"` + strings.Repeat("x", 1<<20) + `"}`
	for _, c := range []struct {
		what   string
		code   int
		body   string
		change func(r *http.Request)
	}{
		{"sans session", 401, body, func(r *http.Request) { r.Header.Del("Cookie") }},
		{"session inventée", 401, body, func(r *http.Request) { r.Header.Set("Cookie", sessionCookie+"=invente") }},
		{"autre hôte", 403, body, func(r *http.Request) { r.Host = "attaquant.example" }},
		{"sans X-XGrowth", 403, body, func(r *http.Request) { r.Header.Del("X-XGrowth") }},
		{"corps trop grand", 400, big, nil},
	} {
		for _, id := range []string{reqA, reqB} {
			if a := send(id, c.body, c.change); a.code != c.code || strings.Contains(a.body, "Premier brouillon") {
				t.Errorf("%s : %+v", c.what, a)
			}
		}
		// une route qui réussit même sans corps : traitée à tort, elle serait gardée
		send(reqB, c.body, func(r *http.Request) {
			r.URL.Path = "/api/news/draft"
			if c.change != nil {
				c.change(r)
			}
		})
	}
	if len(l.entries) != 1 || e.ai.count() != 1 {
		t.Errorf("une demande refusée est entrée au registre : %d entrée(s), %d appel(s) à l'IA", len(l.entries), e.ai.count())
	}

	// déconnexion pendant l'attente
	held := hold(e)
	async := func() chan answer {
		ch := make(chan answer, 1)
		go func() { ch <- send(reqB, body, nil) }()
		return ch
	}
	a := async()
	held.wait(t)
	b := async()
	time.Sleep(50 * time.Millisecond)
	out := httptest.NewRecorder()
	req := newReq(context.Background(), "http://localhost", "", "/api/auth/logout", `{}`)
	req.AddCookie(cookie)
	h.ServeHTTP(out, req)
	if out.Code != 200 {
		t.Fatalf("déconnexion : %d", out.Code)
	}
	close(held.release)
	got(t, a, "première")
	if x := got(t, b, "en attente"); x.code != 401 || strings.Contains(x.body, "Premier brouillon") {
		t.Errorf("session tombée pendant l'attente : %+v", x)
	}
}

// ---------------------------------------------------------------- validation

func postIn(t *testing.T, body string) *Post {
	t.Helper()
	var out struct {
		Data *Post `json:"data"`
	}
	if err := json.Unmarshal([]byte(body), &out); err != nil || out.Data == nil {
		t.Fatalf("pas de post dans la réponse : %s", body)
	}
	return out.Data
}

// La même validation, renvoyée, rend le post dans son état actuel : un seul
// envoi, un seul créneau, même après un redémarrage.
func TestRepeatedValidationReturnsThePost(t *testing.T) {
	for _, c := range []struct{ body, status string }{
		{`{"by":"Allan","now":true}`, StatusValidated},
		{`{"by":"Allan"}`, StatusScheduled},
	} {
		t.Run(c.status, func(t *testing.T) {
			e := newEnv(t)
			p := e.draft(t, "à publier")
			path := "/api/posts/" + p.ID + "/validate"
			h := buildHandler(e.st, ServeOptions{NoAuth: true})
			code, first := ask(h, reqA, path, c.body)
			if code != 200 || postIn(t, first).Status != c.status {
				t.Fatalf("validation : %d %s", code, first)
			}
			e.now = e.now.Add(3 * time.Second)
			state := stateOf(e)
			if code, again := ask(h, reqA, path, c.body); code != 200 || again != first || stateOf(e) != state {
				t.Fatalf("demande répétée : %d %s", code, again)
			}
			if strings.Contains(state, reqA) {
				t.Error("l'identifiant est écrit dans les données")
			}
			// autre identifiant, autre corps ou aucun identifiant : refus d'aujourd'hui
			for what, x := range map[string][2]string{"autre identifiant": {reqB, c.body}, "sans identifiant": {"", c.body}, "autre corps": {reqA, `{"by":"Autre"}`}} {
				if code, out := ask(h, x[0], path, x[1]); code != 400 || !strings.Contains(out, "seul un brouillon peut être validé") || stateOf(e) != state {
					t.Errorf("%s : %d %s", what, code, out)
				}
			}
			// redémarrage : même dossier, nouveau Store, nouveau registre
			store, err := OpenStore(e.st.store.Dir())
			if err != nil {
				t.Fatal(err)
			}
			st := NewStudio(store)
			st.now, st.backendFor = e.st.now, e.st.backendFor
			h = buildHandler(st, ServeOptions{NoAuth: true})
			if code, again := ask(h, reqA, path, c.body); code != 200 || again != first {
				t.Fatalf("après redémarrage : %d %s", code, again)
			}
			e.now = e.now.Add(2 * time.Hour)
			st.PublishDue(context.Background())
			code, again := ask(h, reqA, path, c.body)
			if code != 200 || postIn(t, again).Status != StatusPublished {
				t.Fatalf("état actuel attendu (publié) : %d %s", code, again)
			}
			if st.PublishDue(context.Background()); len(e.x.posted) != 1 {
				t.Fatalf("%d envois", len(e.x.posted))
			}
		})
	}
}

// Deux validations identiques en même temps : un seul créneau, deux réponses égales.
func TestSimultaneousValidationsAgree(t *testing.T) {
	e := newEnv(t)
	p := e.draft(t, "à planifier")
	h := buildHandler(e.st, ServeOptions{NoAuth: true})
	a := askLater(h, reqA, "/api/posts/"+p.ID+"/validate", `{"by":"Allan"}`)
	b := askLater(h, reqA, "/api/posts/"+p.ID+"/validate", `{"by":"Allan"}`)
	if x, y := got(t, a, "a"), got(t, b, "b"); x.code != 200 || x != y {
		t.Fatalf("%+v\n%+v", x, y)
	}
}

// Post déprogrammé, modifié ou rejeté depuis : la même demande le valide vraiment.
func TestValidationAfterResetIsReal(t *testing.T) {
	e := newEnv(t)
	h := buildHandler(e.st, ServeOptions{NoAuth: true})
	for what, undo := range map[string]func(id string) error{
		"déprogrammé": func(id string) error { _, err := e.st.Unschedule(id); return err },
		"modifié":     func(id string) error { _, err := e.st.EditPost(id, "autre texte "+id); return err },
		"rejeté":      func(id string) error { _, err := e.st.Reject(id, ""); return err },
	} {
		p := e.draft(t, "texte "+what)
		path := "/api/posts/" + p.ID + "/validate"
		ask(h, reqA, path, `{"by":"Allan","now":true}`)
		if err := undo(p.ID); err != nil {
			t.Fatal(err)
		}
		if q := e.st.store.Snapshot().Post(p.ID); q.ValidationRequest != "" {
			t.Errorf("%s : l'empreinte reste sur le post", what)
		}
		code, out := ask(h, reqA, path, `{"by":"Allan","now":true}`)
		if q := e.st.store.Snapshot().Post(p.ID); code != 200 || q.Status != StatusValidated || q.ValidatedBy != "Allan" {
			t.Errorf("%s : %d %s, post %s", what, code, out, q.Status)
		}
	}
}

// Un envoi en échec n'est pas relancé par la demande renvoyée ; un nouveau clic,
// si. Une validation sans identifiant n'écrit aucune empreinte.
func TestFailedPostIsNotRelaunchedByTheSameRequest(t *testing.T) {
	e := newEnv(t)
	p := e.draft(t, "à publier")
	path, body := "/api/posts/"+p.ID+"/validate", `{"by":"Allan","now":true}`
	h := buildHandler(e.st, ServeOptions{NoAuth: true})
	ask(h, reqA, path, body)
	e.x.fail = errors.New("refus fictif")
	e.st.PublishDue(context.Background())
	if s := e.st.store.Snapshot().Post(p.ID).Status; s != StatusFailed {
		t.Fatalf("prérequis : post %s", s)
	}
	if code, out := ask(h, reqA, path, body); code != 200 || postIn(t, out).Status != StatusFailed || postIn(t, out).Error == "" {
		t.Fatalf("demande renvoyée : %d %s", code, out)
	}
	if code, out := ask(h, reqB, path, body); code != 200 || postIn(t, out).Status != StatusValidated {
		t.Fatalf("nouveau clic : %d %s", code, out)
	}
	e.st.PublishDue(context.Background()) // en échec de nouveau
	if code, out := ask(h, "", path, body); code != 200 || postIn(t, out).Status != StatusValidated {
		t.Fatalf("sans identifiant : %d %s", code, out)
	}
	if raw, err := os.ReadFile(e.st.store.path); err != nil || strings.Contains(string(raw), "validationRequest") {
		t.Errorf("validation sans identifiant : une empreinte est écrite (%v)", err)
	}
}

// Un holds() bloqué ne fige pas les autres demandes (begin / end).
func TestHoldsDoesNotBlockOtherRequests(t *testing.T) {
	now := time.Date(2026, 11, 18, 8, 0, 0, 0, time.UTC)
	l := newRequestLog(context.Background(), func() time.Time { return now })
	sumA := [32]byte{1}
	sumB := [32]byte{2}
	sumC := [32]byte{3}

	started := make(chan struct{})
	release := make(chan struct{})
	eA, first, err := l.begin(reqA, sumA)
	if !first || err != nil {
		t.Fatalf("begin reqA : first=%v err=%v", first, err)
	}
	eA.holds = func() bool {
		close(started)
		<-release
		return true
	}
	l.end(reqA, eA, response{code: 200, body: []byte("ok")}, true)

	// Une demande sans lien déjà en cours, qui doit pouvoir finir pendant holds().
	const reqC = "cccccccccccccccc0000000000000003"
	eC, first, err := l.begin(reqC, sumC)
	if !first || err != nil {
		t.Fatalf("begin reqC : first=%v err=%v", first, err)
	}

	retryDone := make(chan struct {
		e     *requestEntry
		first bool
		err   error
	}, 1)
	go func() {
		e, f, err := l.begin(reqA, sumA)
		retryDone <- struct {
			e     *requestEntry
			first bool
			err   error
		}{e, f, err}
	}()

	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("holds() n'a pas démarré")
	}

	// Pendant que holds() est bloqué, begin(reqB) et end(reqC) ne doivent pas bloquer.
	otherDone := make(chan error, 1)
	go func() {
		eB, f, err := l.begin(reqB, sumB)
		if err != nil || !f || eB == nil {
			otherDone <- fmt.Errorf("begin reqB : e=%v first=%v err=%v", eB, f, err)
			return
		}
		l.end(reqC, eC, response{code: 200}, true)
		l.end(reqB, eB, response{code: 200}, true)
		otherDone <- nil
	}()

	select {
	case err := <-otherDone:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(2 * time.Second):
		close(release)
		t.Fatal("begin ou end sans lien bloqué par holds()")
	}

	close(release)
	select {
	case res := <-retryDone:
		if res.err != nil || res.first || res.e != eA {
			t.Fatalf("renvoi reqA : e=%v first=%v err=%v", res.e, res.first, res.err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("renvoi reqA bloqué après release")
	}
}

// Deux renvois simultanés qui observent tous deux holds() == false : un seul
// recrée (first == true), le second attend sur le canal done de la nouvelle entrée.
func TestSimultaneousRetriesWhenHoldsIsFalseCreateOnce(t *testing.T) {
	now := time.Date(2026, 11, 18, 8, 0, 0, 0, time.UTC)
	l := newRequestLog(context.Background(), func() time.Time { return now })
	sumA := [32]byte{1}

	entered := make(chan struct{}, 2)
	release := make(chan struct{})
	eOld, first, err := l.begin(reqA, sumA)
	if !first || err != nil {
		t.Fatalf("begin initial : first=%v err=%v", first, err)
	}
	eOld.holds = func() bool {
		entered <- struct{}{}
		<-release
		return false
	}
	l.end(reqA, eOld, response{code: 200, body: []byte("old")}, true)

	type result struct {
		e     *requestEntry
		first bool
		err   error
	}
	ch := make(chan result, 2)
	for range 2 {
		go func() {
			e, f, err := l.begin(reqA, sumA)
			ch <- result{e, f, err}
		}()
	}

	// Les deux goroutines entrent dans holds() en même temps hors verrou.
	for range 2 {
		select {
		case <-entered:
		case <-time.After(5 * time.Second):
			t.Fatal("les deux renvois n'ont pas atteint holds()")
		}
	}
	close(release)

	r1, r2 := <-ch, <-ch
	if r1.err != nil || r2.err != nil {
		t.Fatalf("erreurs inattendues : %v, %v", r1.err, r2.err)
	}
	if r1.first == r2.first {
		t.Fatalf("un seul renvoi doit recréer : first=(%v, %v)", r1.first, r2.first)
	}
	if r1.e != r2.e || r1.e == eOld {
		t.Fatalf("les deux renvois doivent partager la même nouvelle entrée : r1=%p r2=%p old=%p", r1.e, r2.e, eOld)
	}
	select {
	case <-r1.e.done:
		t.Fatal("la nouvelle entrée ne doit pas être finie avant end()")
	default:
	}
	l.end(reqA, r1.e, response{code: 200, body: []byte("new")}, true)
	select {
	case <-r2.e.done:
	case <-time.After(time.Second):
		t.Fatal("done non fermé après end()")
	}
}

// Arrêt via requestLog.stop pendant un holds() hors verrou : stop ne bloque pas
// et le renvoi dont holds() rend false reçoit errRequestStopped sans rien admettre.
func TestStopDuringUnlockedHoldsRefusesNewWork(t *testing.T) {
	now := time.Date(2026, 11, 18, 8, 0, 0, 0, time.UTC)
	l := newRequestLog(context.Background(), func() time.Time { return now })
	sumA := [32]byte{1}

	started := make(chan struct{})
	release := make(chan struct{})
	eOld, first, err := l.begin(reqA, sumA)
	if !first || err != nil {
		t.Fatalf("begin initial : first=%v err=%v", first, err)
	}
	eOld.holds = func() bool {
		close(started)
		<-release
		return false
	}
	l.end(reqA, eOld, response{code: 200}, true)

	retryDone := make(chan struct {
		e     *requestEntry
		first bool
		err   error
	}, 1)
	go func() {
		e, f, err := l.begin(reqA, sumA)
		retryDone <- struct {
			e     *requestEntry
			first bool
			err   error
		}{e, f, err}
	}()

	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("holds() n'a pas démarré")
	}

	// stop ne doit pas attendre holds() et doit fermer le registre.
	stopped := make(chan bool, 1)
	go func() { stopped <- l.stop(time.Second) }()
	select {
	case ok := <-stopped:
		if !ok {
			t.Fatal("stop a cru qu'une demande tournait")
		}
	case <-time.After(2 * time.Second):
		close(release)
		t.Fatal("stop bloqué par holds()")
	}

	close(release)
	select {
	case res := <-retryDone:
		if !errors.Is(res.err, errRequestStopped) || res.first || res.e != nil {
			t.Fatalf("attendu errRequestStopped sans admission : e=%v first=%v err=%v", res.e, res.first, res.err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("begin bloqué après stop + release")
	}
}

// Un panic dans holds() laisse le verrou libre : les autres demandes passent.
func TestHoldsPanicDoesNotDeadlockRequestLog(t *testing.T) {
	now := time.Date(2026, 11, 18, 8, 0, 0, 0, time.UTC)
	l := newRequestLog(context.Background(), func() time.Time { return now })
	sumA, sumB := [32]byte{1}, [32]byte{2}

	eA, _, _ := l.begin(reqA, sumA)
	eA.holds = func() bool { panic("holds boom") }
	l.end(reqA, eA, response{code: 200}, true)

	panicked := false
	func() {
		defer func() {
			if r := recover(); r != nil {
				panicked = true
			}
		}()
		_, _, _ = l.begin(reqA, sumA)
	}()
	if !panicked {
		t.Fatal("holds() devait paniquer")
	}

	done := make(chan error, 1)
	go func() {
		eB, first, err := l.begin(reqB, sumB)
		if err != nil || !first || eB == nil {
			done <- fmt.Errorf("begin reqB après panic : e=%v first=%v err=%v", eB, first, err)
			return
		}
		l.end(reqB, eB, response{code: 200}, true)
		done <- nil
	}()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("le verrou est resté pris après panic dans holds()")
	}
}
