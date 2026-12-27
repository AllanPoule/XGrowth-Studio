package main

// Gardes de l'arrêt des CLI d'IA : durée totale de l'arrêt, décompte après un
// panic, session propre à la CLI, erreur et message après un arrêt. CLI et IA
// factices seulement.

import (
	"context"
	"errors"
	"net/http"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// stubborn lance une vraie CLI puis ignore l'annulation.
type stubborn struct {
	release chan struct{}
	n       *atomic.Int32
}

func (s stubborn) JSON(ctx context.Context, _, _ string, _ map[string]any, _ any) error {
	s.n.Add(1)
	_, _, err := runCLI(ctx, "claude", nil, "", os.Environ())
	<-s.release
	return err
}

// 5 s en tout à l'arrêt : une demande du registre et une demande avec CLI qui
// n'en finissent pas ne s'additionnent pas.
func TestStopWaitsFiveSecondsInAll(t *testing.T) {
	e, p, addr := newEnv(t), newProcs(t), freeAddr(t)
	release := make(chan struct{})
	defer close(release)
	var inside atomic.Int32
	e.st.ai = func(Settings) AI { return stubborn{release, &inside} }
	// fakeClaude répond à --version : la détection, sans cache ici, ne doit pas pendre
	fakeClaude(t, p.save("cli", "$$")+"\nexec sleep 60")
	ctx, stop := context.WithCancel(context.Background())
	defer stop()
	served := make(chan time.Time, 1)
	go func() { _ = serve(ctx, e.st, ServeOptions{Addr: addr, NoAuth: true}); served <- time.Now() }()
	waitListening(t, addr)
	for _, id := range []string{reqA, ""} {
		go func() {
			if r, err := http.DefaultClient.Do(newReq(context.Background(), "http://"+addr, id, "/api/draft", `{"account":"main"}`)); err == nil {
				r.Body.Close()
			}
		}()
	}
	for start := time.Now(); inside.Load() < 2; time.Sleep(5 * time.Millisecond) {
		if time.Since(start) > returnsSoon {
			t.Fatal("les deux demandes n'ont pas démarré")
		}
	}
	p.wait("cli")
	time.Sleep(200 * time.Millisecond)
	start := time.Now()
	stop()
	end := <-served
	if d := end.Sub(start); d < 4500*time.Millisecond || d > 6*time.Second {
		t.Errorf("arrêt en %v, attendu 5 s en tout", d)
	}
}

// Un panic après une CLI ne laisse pas la demande comptée.
func TestPanicAfterCLIEndsTheCount(t *testing.T) {
	all := &cliRequests{ctx: context.Background()}
	func() {
		defer func() { _ = recover() }()
		all.handler(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
			_, unlink := cliContext(r.Context())
			defer unlink()
			panic("essai")
		})).ServeHTTP(nil, newReq(context.Background(), "http://localhost", "", "/", ""))
	}()
	if !all.wait(0) {
		t.Error("demande encore comptée après un panic")
	}
}

// La CLI a sa propre session : le terminal du studio n'est pas le sien.
func TestCLIHasItsOwnSession(t *testing.T) {
	fakeAICLI(t, "claude", "cat >/dev/null; ps -o sess= -p $$; echo $$")
	out, _, err := runCLI(context.Background(), "claude", nil, "", os.Environ())
	f := strings.Fields(string(out))
	if err != nil || len(f) != 2 || f[0] != f[1] {
		t.Errorf("session et numéro : %q %v", out, err)
	}
}

// stoppedClaude lance une fausse CLI qui écrit answer puis reste là, l'annule,
// et rend l'erreur.
func stoppedClaude(t *testing.T, answer string) error {
	t.Helper()
	p := newProcs(t)
	fakeClaude(t, "cat >/dev/null\necho '"+answer+"'\n"+p.save("cli", "$$")+"\nexec sleep 60")
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- (&claudeCodeAI{}).JSON(ctx, "s", "u", draftSchema, &DraftOut{}) }()
	p.wait("cli")
	time.Sleep(80 * time.Millisecond)
	cancel()
	return soon(t, done, "JSON")
}

// Une erreur complète de la CLI reste montrée, même si elle a dû être arrêtée.
func TestStoppedCLIKeepsItsError(t *testing.T) {
	err := stoppedClaude(t, `{"is_error":true,"subtype":"error_limite","api_error_status":429}`)
	if err == nil || !strings.Contains(err.Error(), "error_limite") {
		t.Errorf("%v", err)
	}
}

// Sortie complète mais sans réponse, puis arrêt : le message dit l'arrêt, pas
// une panne de connexion.
func TestStoppedCLIWithoutAnswerSaysInterrupted(t *testing.T) {
	for _, answer := range []string{
		`{"is_error":false,"result":"","structured_output":null}`,
		`{"is_error":false,"structured_output":null}`,
		`{"is_error":false,"result":""}`,
	} {
		err := stoppedClaude(t, answer)
		if !errors.Is(err, context.Canceled) || safeAIError(err).Error() != "la demande à claude a été interrompue" {
			t.Errorf("%s : %v, montré %q", answer, err, safeAIError(err))
		}
	}
}
