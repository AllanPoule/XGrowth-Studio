package main

// Détection des IA (`--version`, KIN-1687) : la CLI et les processus de son
// groupe s'arrêtent au délai et à l'arrêt du studio. CLI factices seulement ;
// les trois sont factices, pour ne lancer aucune vraie CLI.

import (
	"context"
	"net/http"
	"syscall"
	"testing"
	"time"
)

// fakeDetected installe les trois CLI ; codex exécute script, les autres
// rendent leur version.
func fakeDetected(t *testing.T, script string) {
	t.Helper()
	fakeCLI(t, "claude", "echo 1.0")
	fakeCLI(t, "gemini", "echo 1.0")
	fakeCLI(t, "codex", script)
}

// hang : une CLI et un sous-processus qui ne finissent pas, sortie gardée ou non.
func (p *procs) hang(childOutput string) string {
	return "sleep 60" + childOutput + " & " + p.save("enfant", "$!") + "\n" + p.save("cli", "$$") + "\nexec sleep 60"
}

func setDetectTimeout(t *testing.T, d time.Duration) {
	old := detectTimeout
	detectTimeout = d
	t.Cleanup(func() { detectTimeout = old })
}

func codexVersion(ps []ProviderInfo) string {
	for _, p := range ps {
		if p.ID == "codex" {
			return p.Version
		}
	}
	return ""
}

// gone attend la fin d'un processus tué : le signal est envoyé, pas encore traité.
func gone(t *testing.T, p *procs, names ...string) {
	t.Helper()
	for _, name := range names {
		pid := p.read(name)
		if pid == 0 {
			t.Fatalf("prérequis : %s n'a pas démarré", name)
		}
		for start := time.Now(); running(pid); time.Sleep(10 * time.Millisecond) {
			if time.Since(start) > 2*time.Second {
				t.Errorf("%s tourne encore", name)
				break
			}
		}
	}
}

func TestDetectionTimeoutStopsTheProcessGroup(t *testing.T) {
	for _, out := range []string{"", " >/dev/null 2>&1"} {
		t.Run("sortie"+out, func(t *testing.T) {
			p := newProcs(t)
			// une version écrite puis un arrêt au délai : elle n'est pas retenue
			fakeDetected(t, "echo 'codex-cli partiel'\n"+p.hang(out))
			setDetectTimeout(t, time.Second)
			if v := codexVersion(DetectProviders(true)); v != "" {
				t.Errorf("version %q", v)
			}
			gone(t, p, "cli", "enfant")
		})
	}
}

// La version écrite reste retenue, et le sous-processus resté là est arrêté.
func TestDetectionKeepsTheVersionAndStopsLeftovers(t *testing.T) {
	for _, out := range []string{"", " >/dev/null 2>&1"} {
		t.Run("sortie"+out, func(t *testing.T) {
			p := newProcs(t)
			fakeDetected(t, "echo 'codex-cli 9.9.9'\nsleep 60"+out+" & "+p.save("enfant", "$!"))
			if v := codexVersion(DetectProviders(true)); v != "codex-cli 9.9.9" {
				t.Errorf("version %q", v)
			}
			gone(t, p, "enfant")
		})
	}
}

func TestStudioStopDuringDetectionLeavesNoProcess(t *testing.T) {
	e, p, addr := newEnv(t), newProcs(t), freeAddr(t)
	fakeDetected(t, p.hang(""))
	setDetectTimeout(t, time.Minute)
	detectMu.Lock()
	detectCache = nil // ce que laisse un test précédent
	detectMu.Unlock()
	ctx, stop := context.WithCancel(context.Background())
	defer stop()
	served := make(chan error, 1)
	go func() { served <- serve(ctx, e.st, ServeOptions{Addr: addr, NoAuth: true}) }()
	waitListening(t, addr)
	go func() {
		if r, err := http.Get("http://" + addr + "/api/providers?refresh=1"); err == nil {
			r.Body.Close()
		}
	}()
	p.wait("cli")
	p.wait("enfant")
	stop()
	if err := soon(t, served, "serve"); err != nil {
		t.Fatal(err)
	}
	gone(t, p, "cli", "enfant")

	// la détection coupée n'est pas gardée, et un studio arrêté ne gêne plus
	fakeDetected(t, "echo 'codex-cli 2.0'")
	if v := codexVersion(DetectProviders(false)); v != "codex-cli 2.0" {
		t.Errorf("après l'arrêt : version %q", v)
	}
}

// Le studio ne rend la main qu'une fois la détection finie, et rien de neuf
// n'est lancé pendant son arrêt.
func TestStoppingStudioWaitsAndStartsNothing(t *testing.T) {
	p := newProcs(t)
	fakeDetected(t, p.save("cli", "$$"))
	ctx, stop := context.WithCancel(context.Background())
	release := detectionsStopWith(ctx)
	detectMu.Lock() // une détection en cours
	released := make(chan struct{})
	stop()
	go func() { release(); close(released) }()
	select {
	case <-released:
		t.Error("arrêt sans attendre la détection")
	case <-time.After(100 * time.Millisecond):
	}
	detectMu.Unlock()
	soon(t, released, "release")

	release = detectionsStopWith(ctx)
	defer release()
	// annulé dès sa création, pas un instant plus tard
	stopped, done := detectContext()
	defer done()
	if stopped.Err() == nil {
		t.Error("contexte de détection encore ouvert pendant l'arrêt")
	}
	DetectProviders(true)
	if p.read("cli") != 0 {
		t.Error("CLI lancée pendant l'arrêt")
	}
}

// Vrai programme, vrai signal, hors du serveur : la commande `providers`.
func TestSignalDuringProvidersCommandLeavesNoProcess(t *testing.T) {
	p := newProcs(t)
	fakeDetected(t, p.hang(""))
	cmd, out, errOut := startMain(t, t.TempDir(), "", "providers")
	p.wait("cli")
	p.wait("enfant")
	if err := cmd.Process.Signal(syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	start := time.Now()
	if err := soon(t, done, "providers"); err != nil {
		t.Logf("%v : %s %s", err, out, errOut)
	}
	// bien moins que le délai de détection : c'est le signal qui l'arrête
	if d := time.Since(start); d > 5*time.Second {
		t.Errorf("arrêt en %v", d)
	}
	gone(t, p, "cli", "enfant")
}
