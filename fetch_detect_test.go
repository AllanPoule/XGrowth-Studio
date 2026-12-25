package main

import (
	"strings"
	"testing"
	"time"
)

func TestFetchWithoutTargetsReturnsAnEmptyList(t *testing.T) {
	e := newEnv(t)
	code, out := apiPost(t, buildHandler(e.st, ServeOptions{NoAuth: true}), "/api/fetch", `{}`)
	if code != 200 || !strings.Contains(out, `"data":[]`) {
		t.Fatalf("statut %d, réponse %s", code, out)
	}
}

func TestFetchCommandWithoutTargetsPrintsAnEmptyList(t *testing.T) {
	cmd, out, errOut := startMain(t, t.TempDir(), "", "fetch")
	if err := cmd.Wait(); err != nil || !strings.Contains(out.String(), `"data":[]`) {
		t.Fatalf("%v : %s %s", err, out, errOut)
	}
}

// La CLI rend sa version puis se termine, mais son sous-processus garde la
// sortie ouverte : la détection ne l'attend pas et garde la version lue.
func TestDetectProvidersDoesNotWaitForAChildHoldingTheOutput(t *testing.T) {
	fakeCLI(t, "codex", "echo 'codex-cli 9.9.9'\nsleep 8 &\n")
	start := time.Now()
	ps := DetectProviders(true)
	if d := time.Since(start); d > 5*time.Second {
		t.Fatalf("détection retenue %v", d)
	}
	for _, p := range ps {
		if p.ID == "codex" && (!p.Available || p.Version != "codex-cli 9.9.9") {
			t.Fatalf("%+v", p)
		}
	}
}
