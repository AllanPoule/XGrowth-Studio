package main

// Arrêt des CLI d'IA et de leurs sous-processus. Les CLI sont de faux scripts :
// aucun appel réel, aucun réseau.

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

const (
	// returnsSoon : bien au-delà de cliWaitDelay, bien en deçà des sous-processus.
	returnsSoon = 10 * time.Second

	claudeDraft = `{"is_error":false,"structured_output":{"text":"réponse payée","rationale":"r"}}`
)

// procs suit les processus lancés par une fausse CLI, qui écrit leurs numéros.
type procs struct {
	t   *testing.T
	dir string
}

func newProcs(t *testing.T) *procs {
	p := &procs{t, t.TempDir()}
	t.Cleanup(func() { // rien ne reste, même quand le test échoue
		files, _ := filepath.Glob(filepath.Join(p.dir, "*"))
		for _, f := range files {
			if pid := p.read(filepath.Base(f)); running(pid) {
				_ = syscall.Kill(pid, syscall.SIGKILL)
			}
		}
	})
	return p
}

// save est le bout de script qui note le numéro shellPID sous name.
func (p *procs) save(name, shellPID string) string {
	f := filepath.Join(p.dir, name)
	return fmt.Sprintf("echo %s > '%s.tmp'; mv '%s.tmp' '%s'", shellPID, f, f, f)
}

func (p *procs) read(name string) int {
	b, _ := os.ReadFile(filepath.Join(p.dir, name))
	pid, _ := strconv.Atoi(strings.TrimSpace(string(b)))
	return pid
}

func (p *procs) wait(name string) int {
	p.t.Helper()
	for start := time.Now(); time.Since(start) < 20*time.Second; time.Sleep(5 * time.Millisecond) {
		if pid := p.read(name); pid > 0 {
			return pid
		}
	}
	p.t.Fatalf("%s n'a pas démarré", name)
	return 0
}

// gone vérifie que le processus noté sous name s'est arrêté.
func (p *procs) gone(name string) {
	p.t.Helper()
	pid := p.wait(name)
	for start := time.Now(); running(pid); time.Sleep(10 * time.Millisecond) {
		if time.Since(start) > 2*time.Second {
			p.t.Errorf("%s (%d) tourne encore", name, pid)
			return
		}
	}
}

// running : le processus existe et n'est pas un mort que personne n'a encore relevé.
func running(pid int) bool {
	if pid <= 1 {
		return false
	}
	out, _ := exec.Command("ps", "-o", "stat=", "-p", strconv.Itoa(pid)).Output()
	s := strings.TrimSpace(string(out))
	return s != "" && !strings.HasPrefix(s, "Z")
}

// needSetsid : un sous-processus détaché garde la sortie ouverte hors d'atteinte.
func needSetsid(t *testing.T) {
	t.Helper()
	if _, err := exec.LookPath("setsid"); err != nil {
		t.Skip("setsid absent de cette machine")
	}
}

// detached lance un sous-processus détaché, qui garde la sortie de la CLI ouverte.
func (p *procs) detached(name string) string {
	f := filepath.Join(p.dir, name)
	return fmt.Sprintf(`setsid sh -c 'echo $$ > "%s.tmp"; mv "%s.tmp" "%s"; exec sleep 60' & while [ ! -s "%s" ]; do sleep 0.01; done`, f, f, f, f)
}

// fakeClaude installe une fausse CLI Claude Code. La détection des IA la lance
// aussi, avec --version : elle ne doit pas passer pour un appel.
func fakeClaude(t *testing.T, script string) {
	t.Helper()
	fakeAICLI(t, "claude", `[ "$1" = --version ] && { echo 1.0; exit; }`+"\n"+script)
}

type cliResult struct {
	out, stderr string
	err         error
	took        time.Duration
}

func runFake(ctx context.Context) chan cliResult {
	ch := make(chan cliResult, 1)
	go func() {
		start := time.Now()
		out, stderr, err := runCLI(ctx, "claude", nil, "question", os.Environ())
		ch <- cliResult{string(out), string(stderr), err, time.Since(start)}
	}()
	return ch
}

func soon[T any](t *testing.T, ch chan T, what string) T {
	t.Helper()
	select {
	case v := <-ch:
		return v
	case <-time.After(returnsSoon):
		t.Fatalf("%s ne rend pas la main", what)
		panic("jamais atteint")
	}
}

func setCLITimeout(t *testing.T, d time.Duration) {
	old := cliTimeout
	cliTimeout = d
	t.Cleanup(func() { cliTimeout = old })
}

// Délai dépassé ou demande annulée : la CLI et ses sous-processus s'arrêtent,
// petits-enfants compris, que la sortie soit gardée ouverte ou non.
func TestStoppedCLIStopsItsSubprocesses(t *testing.T) {
	for _, out := range []string{"", " >/dev/null 2>&1"} {
		for _, how := range []string{"délai du studio", "délai de l'appelant", "annulation"} {
			t.Run(how+out, func(t *testing.T) {
				p := newProcs(t)
				fakeClaude(t, p.save("cli", "$$")+"\n(sleep 60 & "+p.save("petit-enfant", "$!")+"; wait)"+out+" &\n"+
					"sleep 60"+out+" & "+p.save("enfant", "$!")+"\nwait")
				ctx, cancel := context.WithCancel(context.Background())
				defer cancel()
				want, cause := "la demande à claude a été interrompue", context.Canceled
				switch how {
				case "délai du studio":
					setCLITimeout(t, time.Second)
					want, cause = "claude n'a pas répondu en 1s", context.DeadlineExceeded
				case "délai de l'appelant":
					ctx, cancel = context.WithTimeout(ctx, time.Second)
					defer cancel()
					want, cause = "claude n'a pas répondu à temps", context.DeadlineExceeded
				}
				ch := runFake(ctx)
				p.wait("enfant")
				p.wait("petit-enfant")
				start := time.Now()
				if how == "annulation" {
					cancel()
				}
				r := soon(t, ch, "runCLI")
				if took := time.Since(start); how == "annulation" && took >= cliWaitDelay {
					t.Errorf("rendu après %s : le groupe devait s'arrêter tout de suite", took)
				}
				var own ownError
				if !errors.As(r.err, &own) || r.err.Error() != want || !errors.Is(r.err, cause) {
					t.Errorf("erreur %v, attendu %q", r.err, want)
				}
				for _, name := range []string{"cli", "enfant", "petit-enfant"} {
					p.gone(name)
				}
			})
		}
	}
}

// Un sous-processus hors d'atteinte garde la sortie ouverte : runCLI rend la main
// peu après le délai.
func TestHeldOutputDoesNotBlockTheCall(t *testing.T) {
	needSetsid(t)
	p := newProcs(t)
	fakeClaude(t, p.detached("détaché")+"\nexec sleep 60")
	setCLITimeout(t, time.Second)
	r := soon(t, runFake(context.Background()), "runCLI")
	if r.err == nil || r.err.Error() != "claude n'a pas répondu en 1s" {
		t.Errorf("erreur %v", r.err)
	}
	if max := time.Second + cliWaitDelay + 2*time.Second; r.took > max {
		t.Errorf("rendu après %s, %s au plus", r.took, max)
	}
	if !running(p.read("détaché")) {
		t.Fatal("prérequis : le sous-processus devait encore garder la sortie ouverte")
	}
}

// Même cas avec un identifiant de demande : l'entrée du registre est libérée, et
// la demande suivante relance le traitement.
func TestHeldOutputFreesTheRequest(t *testing.T) {
	needSetsid(t)
	e, p := newEnv(t), newProcs(t)
	e.st.ai = func(Settings) AI { return &claudeCodeAI{} }
	h := buildHandler(e.st, ServeOptions{NoAuth: true})
	fakeClaude(t, p.detached("détaché")+"\nexec sleep 60")
	setCLITimeout(t, time.Second)
	const body = `{"account":"main"}`
	if a := soon(t, askLater(h, reqA, "/api/draft", body), "la demande"); a.code != 400 || !strings.Contains(a.body, "claude n'a pas répondu en 1s") {
		t.Fatalf("première demande : %+v", a)
	}
	setCLITimeout(t, 20*time.Second)
	fakeClaude(t, `cat >/dev/null; echo '{"structured_output":{"drafts":[{"text":"second essai","rationale":"r"}]}}'`)
	if a := soon(t, askLater(h, reqA, "/api/draft", body), "la demande suivante"); a.code != 200 || !strings.Contains(a.body, "second essai") {
		t.Fatalf("demande suivante : %+v", a)
	}
}

// La CLI a répondu et fini : un sous-processus qui garde la sortie ouverte ne fait
// pas perdre la réponse, même si le délai tombe pendant l'attente.
func TestFinishedAnswerIsKept(t *testing.T) {
	ask := func(t *testing.T, ctx context.Context) {
		t.Helper()
		ch := make(chan AITestResult, 1)
		go func() { ch <- TestAI(ctx, Settings{AIProvider: "claude-code"}) }()
		if r := soon(t, ch, "la demande"); !r.OK || r.Sample != "réponse payée" {
			t.Errorf("réponse perdue : %+v", r)
		}
	}
	for _, out := range []string{"", " >/dev/null 2>&1"} {
		t.Run("sous-processus du groupe"+out, func(t *testing.T) {
			p := newProcs(t)
			fakeClaude(t, "cat >/dev/null\nsleep 60"+out+" & "+p.save("enfant", "$!")+"\necho '"+claudeDraft+"'")
			ask(t, context.Background())
			p.gone("enfant")
		})
	}
	t.Run("délai pendant l'attente", func(t *testing.T) {
		needSetsid(t)
		p := newProcs(t)
		fakeClaude(t, "cat >/dev/null\n"+p.detached("détaché")+"\necho '"+claudeDraft+"'\n"+p.save("fini", "$$"))
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		go func() {
			for pid := p.wait("fini"); running(pid); time.Sleep(5 * time.Millisecond) {
			}
			cancel()
		}()
		ask(t, ctx)
	})
	t.Run("prompt non lu", func(t *testing.T) {
		needSetsid(t)
		p := newProcs(t)
		fakeClaude(t, p.detached("détaché")+"\necho '"+claudeDraft+"'")
		ctx := context.Background()
		var out DraftOut
		done := make(chan error, 1)
		go func() {
			done <- (&claudeCodeAI{}).JSON(ctx, "s", strings.Repeat("x", 1<<20), draftSchema, &out)
		}()
		if err := soon(t, done, "la demande"); err != nil || out.Text != "réponse payée" {
			t.Errorf("%v %+v", err, out)
		}
	})
}

// La réponse complète est écrite, mais la CLI ne sort pas : l'arrêter ne jette pas
// une réponse déjà payée. Une réponse coupée, elle, garde le message d'arrêt.
func TestCompleteAnswerOfAStoppedCLIIsKept(t *testing.T) {
	t.Setenv("CODEX_HOME", t.TempDir())
	t.Setenv("GEMINI_CLI_HOME", t.TempDir())
	const last = `while [ "$1" != -o ]; do shift; done; f=$2; `
	for _, tc := range []struct {
		name, bin, script string
		ai                AI
		kept              bool
	}{
		{"Claude Code", "claude", "echo '" + claudeDraft + "'", &claudeCodeAI{}, true},
		{"Claude Code, texte", "claude", `echo '{"result":"{\"text\":\"réponse payée\"}"}'`, &claudeCodeAI{}, true},
		{"Claude Code coupé", "claude", `printf '{"is_error":false,"structured_output":{"text":"répon'`, &claudeCodeAI{}, false},
		{"Claude Code illisible", "claude", `echo '{"result":"x","is_error":"non"}'`, &claudeCodeAI{}, false},
		{"Claude Code vide", "claude", `echo '{}'`, &claudeCodeAI{}, false},
		{"Claude Code muet", "claude", ":", &claudeCodeAI{}, false},
		{"Codex", "codex", last + `echo '{"text":"réponse payée"}' > "$f"`, &codexAI{}, true},
		{"Codex muet", "codex", ":", &codexAI{}, false},
		{"Gemini CLI", "gemini", `echo '{"response":"{\"text\":\"réponse payée\"}"}'`, &geminiAI{}, true},
		{"Gemini CLI coupé", "gemini", `printf '{"response":"{\"text\":\"répon'`, &geminiAI{}, false},
		{"Gemini CLI muet", "gemini", ":", &geminiAI{}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := newProcs(t)
			fakeAICLI(t, tc.bin, tc.script+"\n"+p.save("cli", "$$")+"\nexec sleep 60")
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			var out DraftOut
			done := make(chan error, 1)
			go func() { done <- tc.ai.JSON(ctx, "s", "u", draftSchema, &out) }()
			p.wait("cli")
			time.Sleep(50 * time.Millisecond) // la sortie passe du tube au studio
			cancel()
			err := soon(t, done, "la demande")
			p.gone("cli")
			if tc.kept && (err != nil || out.Text != "réponse payée") {
				t.Fatalf("réponse perdue : %v %+v", err, out)
			}
			if want := "la demande à " + tc.bin + " a été interrompue"; !tc.kept && (err == nil || err.Error() != want) {
				t.Fatalf("erreur %v, attendu %q", err, want)
			}
		})
	}
}

// Même chose quand c'est le délai qui arrête la CLI.
func TestCompleteAnswerSurvivesTheTimeout(t *testing.T) {
	p := newProcs(t)
	setCLITimeout(t, time.Second)
	fakeClaude(t, "echo '"+claudeDraft+"'\n"+p.save("cli", "$$")+"\nexec sleep 60")
	var out DraftOut
	done := make(chan error, 1)
	go func() { done <- (&claudeCodeAI{}).JSON(context.Background(), "s", "u", draftSchema, &out) }()
	if err := soon(t, done, "la demande"); err != nil || out.Text != "réponse payée" {
		t.Errorf("réponse perdue : %v %+v", err, out)
	}
	p.gone("cli")
}

// Réponse normale, erreur de la CLI, CLI absente : rien ne change.
func TestPlainCLIResultsAreUnchanged(t *testing.T) {
	fakeClaude(t, `cat; echo alerte >&2`)
	if r := soon(t, runFake(context.Background()), "runCLI"); r.out != "question" || r.stderr != "alerte\n" || r.err != nil {
		t.Errorf("réponse normale : %+v", r)
	}
	fakeClaude(t, `cat >/dev/null; echo début; echo refus >&2; exit 3`)
	r := soon(t, runFake(context.Background()), "runCLI")
	var exit *exec.ExitError
	if r.out != "début\n" || r.stderr != "refus\n" || !errors.As(r.err, &exit) || exit.ExitCode() != 3 {
		t.Errorf("erreur de la CLI : %+v", r)
	}
	if err := (&claudeCodeAI{}).JSON(context.Background(), "s", "u", draftSchema, &DraftOut{}); err == nil || err.Error() != "Claude Code : exit status 3 refus" {
		t.Errorf("erreur de Claude Code : %v", err)
	}
	if _, _, err := runCLI(context.Background(), "xgrowth-cli-absente", nil, "", nil); err == nil || err.Error() != "xgrowth-cli-absente n'est pas installé sur cette machine" {
		t.Errorf("CLI absente : %v", err)
	}
}

// Le numéro d'une CLI finie peut avoir été redonné à un autre programme, chef de
// son propre groupe : il n'est jamais arrêté.
func TestLeftoversNeverIncludeAStranger(t *testing.T) {
	stranger := exec.Command("sleep", "60")
	stranger.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := stranger.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = stranger.Process.Kill(); _ = stranger.Wait() }()
	killLeftovers(stranger.Process.Pid)
	time.Sleep(200 * time.Millisecond)
	if !running(stranger.Process.Pid) {
		t.Fatal("un processus étranger au studio a été arrêté")
	}
}

// ---------------------------------------------------------------- arrêt du studio

func freeAddr(t *testing.T) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	return ln.Addr().String()
}

func waitListening(t *testing.T, addr string) {
	t.Helper()
	for start := time.Now(); time.Since(start) < 20*time.Second; time.Sleep(10 * time.Millisecond) {
		if c, err := net.Dial("tcp", addr); err == nil {
			c.Close()
			return
		}
	}
	t.Fatal("le studio ne démarre pas")
}

// Vrai programme, vrai signal : à la sortie du studio, ni la CLI ni son
// sous-processus ne restent, avec ou sans identifiant de demande.
func TestStudioStopLeavesNoCLI(t *testing.T) {
	for _, tc := range []struct {
		name, id, path string
		sig            syscall.Signal
	}{
		{"avec identifiant", reqA, "/api/draft", syscall.SIGTERM},
		{"sans identifiant", "", "/api/draft", syscall.SIGTERM},
		{"route hors registre", "", "/api/ai/test", syscall.SIGTERM},
		{"terminal fermé", "", "/api/ai/test", syscall.SIGHUP},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p, home, addr := newProcs(t), t.TempDir(), freeAddr(t)
			fakeClaude(t, p.save("cli", "$$")+
				"\nsleep 60 & "+p.save("enfant", "$!")+"\nexec sleep 60")
			for _, args := range [][]string{{"account", "add", "main", "--handle", "essai", "--backend", "dryrun"}, {"settings", "--ai-provider", "claude-code"}} {
				if cmd, out, errOut := startMain(t, home, "", args...); cmd.Wait() != nil {
					t.Fatalf("%v : %s %s", args, out, errOut)
				}
			}
			cmd, _, errOut := startMain(t, home, "", "serve", "--addr", addr, "--no-auth", "--no-scheduler")
			exited := make(chan error, 1)
			go func() { exited <- cmd.Wait() }()
			t.Cleanup(func() { _ = cmd.Process.Kill() })
			waitListening(t, addr)
			go func() {
				resp, err := http.DefaultClient.Do(newReq(context.Background(), "http://"+addr, tc.id, tc.path, `{"account":"main","provider":"claude-code"}`))
				if err == nil {
					resp.Body.Close()
				}
			}()
			cli, child := p.wait("cli"), p.wait("enfant")
			_ = cmd.Process.Signal(tc.sig)
			err := soon(t, exited, "le studio")
			if running(cli) || running(child) {
				t.Errorf("à la sortie du studio : CLI %v, sous-processus %v", running(cli), running(child))
			}
			if err != nil || strings.Contains(errOut.String(), "arrêt forcé") {
				t.Errorf("arrêt : %v %s", err, errOut)
			}
		})
	}
}

// Sous nohup, la fermeture du terminal reste sans effet.
func TestIgnoredHangupStaysIgnored(t *testing.T) {
	addr := freeAddr(t)
	cmd := exec.Command("sh", "-c", `trap "" HUP; exec "$0" "$@"`, os.Args[0], "serve", "--addr", addr, "--no-auth", "--no-scheduler")
	cmd.Env = append(os.Environ(), runMainEnv+"=1", "XGROWTH_HOME="+t.TempDir())
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	exited := make(chan error, 1)
	go func() { exited <- cmd.Wait() }()
	t.Cleanup(func() { _ = cmd.Process.Kill() })
	waitListening(t, addr)
	_ = cmd.Process.Signal(syscall.SIGHUP)
	select {
	case err := <-exited:
		t.Fatalf("le studio s'est arrêté : %v", err)
	case <-time.After(500 * time.Millisecond):
	}
	_ = cmd.Process.Signal(syscall.SIGTERM)
	if err := soon(t, exited, "le studio"); err != nil {
		t.Fatal(err)
	}
}

// serve attend la fin de la demande, pas seulement celle de la CLI : une réponse
// reçue pendant l'arrêt est enregistrée, sans identifiant de demande.
func TestStudioStopSavesAPaidAnswer(t *testing.T) {
	needSetsid(t)
	e, p, addr := newEnv(t), newProcs(t), freeAddr(t)
	e.st.ai = func(Settings) AI { return &claudeCodeAI{} }
	fakeClaude(t, "cat >/dev/null\n"+p.detached("détaché")+
		"\necho '{\"structured_output\":{\"drafts\":[{\"text\":\"réponse payée\",\"rationale\":\"r\"}]}}'\n"+p.save("fini", "$$"))
	ctx, stop := context.WithCancel(context.Background())
	defer stop()
	served := make(chan error, 1)
	go func() { served <- serve(ctx, e.st, ServeOptions{Addr: addr, NoAuth: true}) }()
	waitListening(t, addr)
	go func() {
		resp, err := http.DefaultClient.Do(newReq(context.Background(), "http://"+addr, "", "/api/draft", `{"account":"main"}`))
		if err == nil {
			resp.Body.Close()
		}
	}()
	for pid := p.wait("fini"); running(pid); time.Sleep(5 * time.Millisecond) {
	}
	stop()
	if err := soon(t, served, "serve"); err != nil {
		t.Fatal(err)
	}
	if posts := e.st.store.Snapshot().Posts; len(posts) != 1 || posts[0].Text != "réponse payée" {
		t.Fatalf("brouillons à la sortie de serve : %+v", posts)
	}
}

// Suivi des demandes : arrêt annoncé aux CLI sans attendre la coupure de la
// connexion, aucune CLI lancée ensuite, attente bornée, et seules les demandes qui
// ont lancé une CLI sont attendues.
func TestCLIRequestsAreFollowed(t *testing.T) {
	server, stop := context.WithCancel(context.Background())
	defer stop()
	all := &cliRequests{ctx: server}
	serveOne := func(f func(ctx context.Context)) chan struct{} {
		done := make(chan struct{})
		go func() {
			defer close(done)
			all.handler(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) { f(r.Context()) })).
				ServeHTTP(nil, newReq(context.Background(), "http://localhost", "", "/", ""))
		}()
		return done
	}
	hold, ready, stopped := make(chan struct{}), make(chan struct{}, 2), make(chan struct{})
	other := serveOne(func(ctx context.Context) {
		ready <- struct{}{}
		<-hold
		if cli, unlink := cliContext(ctx); cli.Err() == nil {
			unlink()
			t.Error("une CLI peut encore être lancée après l'arrêt")
		}
	})
	withCLI := serveOne(func(ctx context.Context) {
		_, unlink := cliContext(ctx) // un premier appel fini ne compte pas double
		unlink()
		cli, unlink := cliContext(ctx)
		defer unlink()
		ready <- struct{}{}
		<-cli.Done()
		if ctx.Err() != nil {
			t.Error("prérequis : la demande elle-même n'est pas annulée")
		}
		close(stopped)
		<-hold
	})
	<-ready
	<-ready
	stop()
	soon(t, stopped, "la CLI")
	if start := time.Now(); all.wait(100*time.Millisecond) || time.Since(start) > 5*time.Second {
		t.Fatal("wait devait renoncer après son délai")
	}
	waited := make(chan bool, 1)
	go func() { waited <- all.wait(returnsSoon) }()
	time.Sleep(20 * time.Millisecond)
	close(hold)
	if !soon(t, waited, "wait") {
		t.Fatal("wait n'a pas vu la fin de la demande")
	}
	<-withCLI
	<-other
	if !all.wait(0) {
		t.Fatal("plus aucune demande en cours")
	}

	// une demande sans CLI (envoi vers X, par exemple) n'est pas attendue
	server2, stop2 := context.WithCancel(context.Background())
	all = &cliRequests{ctx: server2}
	hold = make(chan struct{})
	plain := serveOne(func(context.Context) { ready <- struct{}{}; <-hold })
	<-ready
	stop2()
	if !all.wait(0) {
		t.Error("une demande sans CLI retient l'arrêt")
	}
	close(hold)
	<-plain
}
