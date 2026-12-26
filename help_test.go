package main

// « xgrowth <commande> --help » : l'aide, sans rien lancer ni écrire.

import (
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"
)

// cliRun lance la vraie commande, sans aucune IA ni agentx à sa portée, et
// l'arrête si elle ne rend pas la main.
func cliRun(t *testing.T, home string, args ...string) (out, errOut string, code int) {
	t.Helper()
	empty := t.TempDir()
	cmd := exec.Command(os.Args[0], args...)
	cmd.Env = []string{runMainEnv + "=1", "XGROWTH_HOME=" + home, "HOME=" + empty, "PATH=" + empty, "TMPDIR=" + empty}
	var o, e strings.Builder
	cmd.Stdout, cmd.Stderr = &o, &e
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	slow := time.AfterFunc(5*time.Second, func() { _ = cmd.Process.Kill() })
	_ = cmd.Wait()
	if !slow.Stop() {
		t.Fatalf("xgrowth %v ne rend pas la main : %s", args, e.String())
	}
	return o.String(), e.String(), cmd.ProcessState.ExitCode()
}

func TestHelpAfterACommandRunsNothing(t *testing.T) {
	src, err := os.ReadFile("main.go")
	if err != nil {
		t.Fatal(err)
	}
	_, body, _ := strings.Cut(string(src), "\n\tswitch cmd {\n")
	body, _, _ = strings.Cut(body, "\n}\n")
	// serve et run d'abord : sans la garde, ce sont elles qui restent en marche
	cmds := []string{"serve", "run", "restore", "version"}
	for _, m := range regexp.MustCompile(`(?m)^\tcase "([a-z-]+)"`).FindAllStringSubmatch(body, -1) {
		if !slices.Contains(cmds, m[1]) {
			cmds = append(cmds, m[1])
		}
	}
	if len(cmds) < 40 {
		t.Fatalf("prérequis : %d commandes trouvées dans main.go", len(cmds))
	}
	home := t.TempDir()
	check := func(args ...string) {
		t.Helper()
		out, errOut, code := cliRun(t, home, args...)
		if out != usageText || errOut != "" || code != 0 {
			t.Fatalf("xgrowth %v : code %d, sortie %.200q, erreurs %q", args, code, out, errOut)
		}
		if files, err := os.ReadDir(home); err != nil || len(files) != 0 {
			t.Fatalf("xgrowth %v a écrit dans le dossier de données : %v %v", args, files, err)
		}
	}
	if raceEnabled {
		// chaque lancement coûte cher avec la détection de course, et l'aide passe
		// avant toute goroutine : la suite sans elle couvre toutes les commandes
		cmds = cmds[:4]
	}
	for _, c := range cmds {
		check(c, "--help")
		check(c, "-h")
	}
	// ailleurs que juste après la commande
	check("serve", "--no-scheduler", "--addr", "127.0.0.1:0", "--help")
	check("run", "-h", "--every", "60")
	check("write", "compte", "un texte", "--help")
	// une option inconnue, ou qui n'attend pas un texte, n'avale pas l'aide
	for _, h := range []string{"--help", "-h"} {
		check("serve", "--no-scheduler", "--addr", "127.0.0.1:0", "--inconnue", h)
		check("serve", "--every", h)
		check("run", "--every", h)
		check("serve", "--no-scheduler", "--addr", h)
		check("serve", "--no-scheduler", "--addr", "127.0.0.1:0", "--host", h)
		check("run", "--changelog-dir", h)
	}
}

// textFlags suit les options lues comme du texte dans main.go : une option
// ajoutée sans y être inscrite perdrait un « --help » voulu comme valeur.
func TestTextFlagsMatchTheOptionsRead(t *testing.T) {
	src, err := os.ReadFile("main.go")
	if err != nil {
		t.Fatal(err)
	}
	read := map[string]bool{}
	for _, m := range regexp.MustCompile(`a\.str\("([a-z-]+)"\)|"([a-z-]+)":\s*&p\.`).FindAllStringSubmatch(string(src), -1) {
		read[m[1]+m[2]] = true
	}
	for _, notText := range []string{"addr", "host", "changelog-dir", "triage-min"} {
		if !read[notText] || textFlags[notText] {
			t.Errorf("--%s : lue %v, texte %v", notText, read[notText], textFlags[notText])
		}
		delete(read, notText)
	}
	if !maps.Equal(read, textFlags) {
		t.Errorf("options lues comme texte : %v\ntextFlags : %v", read, textFlags)
	}
	if a := parseArgs([]string{"--account", "--help", "--inconnue", "valeur"}); a.str("account") != "--help" || a.has("help") || a.str("inconnue") != "valeur" {
		t.Errorf("options lues : %+v", a)
	}
}

// Après « -- », ou comme valeur d'une option, --help est du texte.
func TestHelpAsTextIsKept(t *testing.T) {
	home := filepath.Join(t.TempDir(), "xg")
	for _, args := range [][]string{
		{"learn", "--", "écrire --help", "-h", "--help"},
		{"learn", "leçon", "--account", "--help"},
	} {
		if out, errOut, code := cliRun(t, home, args...); code != 0 || !strings.Contains(out, `"ok":true`) {
			t.Fatalf("xgrowth %v : code %d, %.200q %s", args, code, out, errOut)
		}
	}
	store, err := OpenStore(home)
	if err != nil {
		t.Fatal(err)
	}
	ls := store.Snapshot().Learnings
	if len(ls) != 2 || ls[0].Text != "écrire --help -h --help" || ls[1].Text != "leçon" || ls[1].Account != "--help" {
		t.Fatalf("leçons : %+v", ls)
	}
}
