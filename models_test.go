package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
)

// signedIn ouvre une session sur un studio de test.
func signedIn(t *testing.T) (*http.Client, string, *Store) {
	t.Helper()
	srv, store := testServer(t)
	code, err := EnsureSetupCode(store)
	if err != nil {
		t.Fatal(err)
	}
	c := &http.Client{Jar: &cookieJar{}}
	if st, m := call(t, c, "POST", srv.URL+"/api/auth/setup", `{"code":"`+code+`","password":"motdepasse-solide"}`); st != 200 {
		t.Fatalf("setup refusé : %d %v", st, m)
	}
	return c, srv.URL, store
}

func setModels(t *testing.T, store *Store, settings, account string) {
	t.Helper()
	if err := store.Update(func(d *Data) error {
		d.Settings.AIProvider, d.Settings.Model = "gemini", settings
		if a := d.Account("acc"); a != nil {
			a.AIModel = account
		} else {
			d.Accounts = append(d.Accounts, &Account{Name: "acc", Backend: "dryrun", AIModel: account})
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

// Un ancien nom refusé ne bloque pas les autres réglages ; un nouveau nom refusé l'est toujours.
func TestSavedModelNeverBlocksOtherSettings(t *testing.T) {
	c, url, store := signedIn(t)
	setModels(t, store, "--ancien", "ancien compte")

	for _, r := range []struct{ path, body string }{
		{"/api/settings", `{"minGapMinutes":45}`},
		{"/api/settings", `{"commentsPrompt":"bref","model":"--ancien"}`},
		{"/api/ai/select", `{"provider":"gemini","model":"--ancien","effort":"high"}`},
		{"/api/accounts", `{"name":"acc","backend":"dryrun","voice":"directe","aiModel":"ancien compte"}`},
	} {
		if st, m := call(t, c, "POST", url+r.path, r.body); st != 200 {
			t.Errorf("%s %s : %d %v, attendu 200", r.path, r.body, st, m)
		}
	}
	d := store.Snapshot()
	if d.Settings.MinGapMinutes != 45 || d.Settings.CommentsPrompt != "bref" || d.Settings.Effort != "high" || d.Account("acc").Voice != "directe" {
		t.Errorf("réglages non enregistrés : %+v / %+v", d.Settings, d.Account("acc"))
	}

	for _, r := range []struct{ path, body string }{
		{"/api/settings", `{"minGapMinutes":50,"model":"--nouveau"}`},
		{"/api/ai/select", `{"provider":"gemini","model":"--nouveau"}`},
		{"/api/accounts", `{"name":"acc","backend":"dryrun","aiModel":"--nouveau"}`},
		// l'ancien nom des réglages communs n'est pas l'ancien nom du compte
		{"/api/accounts", `{"name":"acc","backend":"dryrun","aiModel":"--ancien"}`},
		{"/api/accounts", `{"name":"neuf","backend":"dryrun","aiModel":"--ancien"}`},
	} {
		if st, m := call(t, c, "POST", url+r.path, r.body); st != 400 {
			t.Errorf("%s %s : %d %v, attendu 400", r.path, r.body, st, m)
		}
	}
	d = store.Snapshot()
	if d.Settings.Model != "--ancien" || d.Settings.MinGapMinutes != 45 || d.Account("acc").AIModel != "ancien compte" || d.Account("neuf") != nil {
		t.Errorf("un refus a modifié l'état : %+v / %+v", d.Settings, d.Account("acc"))
	}

	for _, r := range []struct{ path, body string }{
		{"/api/settings", `{"model":""}`},
		{"/api/accounts", `{"name":"acc","backend":"dryrun","aiModel":""}`},
	} {
		if st, m := call(t, c, "POST", url+r.path, r.body); st != 200 {
			t.Errorf("vider le modèle par %s : %d %v", r.path, st, m)
		}
	}
	if d = store.Snapshot(); d.Settings.Model != "" || d.Account("acc").AIModel != "" {
		t.Errorf("modèle non vidé : %q / %q", d.Settings.Model, d.Account("acc").AIModel)
	}
}

func TestSavedModelNeverBlocksCLISettings(t *testing.T) {
	_, store := testServer(t)
	st := NewStudio(store)
	setModels(t, store, "--ancien", "--ancien-compte")

	settings := func(arg ...string) func() { return func() { cmdSettings(store, parseArgs(arg)) } }
	account := func(arg ...string) func() {
		return func() { cmdAccount(st, parseArgs(append([]string{"set", "acc"}, arg...))) }
	}
	for _, r := range []struct {
		name string
		run  func()
		ok   bool
	}{
		{"settings, autre réglage", settings("--min-gap", "45"), true},
		{"compte, autre réglage", account("--voice", "bonjour"), true},
		{"settings, nouveau nom refusé", settings("--model=--nouveau"), false},
		{"compte, nouveau nom refusé", account("--ai-model=--nouveau"), false},
	} {
		if code, out := runCommand(t, r.run); (code == 0) != r.ok {
			t.Errorf("%s : code %d, %v", r.name, code, out)
		}
	}
	d := store.Snapshot()
	if d.Settings.MinGapMinutes != 45 || d.Settings.Model != "--ancien" || d.Account("acc").Voice != "bonjour" || d.Account("acc").AIModel != "--ancien-compte" {
		t.Errorf("état inattendu : %+v / %+v", d.Settings, d.Account("acc"))
	}

	// Les deux commandes citées par le message d'erreur vident bien le modèle.
	msg := validateModel("--x").Error()
	if !strings.Contains(msg, "settings --model=") || !strings.Contains(msg, "--ai-model=") || !strings.Contains(msg, "videz le champ Modèle") {
		t.Errorf("le message ne dit pas comment vider le modèle : %s", msg)
	}
	for _, run := range []func(){settings("--model="), account("--ai-model=")} {
		if code, out := runCommand(t, run); code != 0 {
			t.Errorf("vider le modèle : code %d, %v", code, out)
		}
	}
	if d = store.Snapshot(); d.Settings.Model != "" || d.Account("acc").AIModel != "" {
		t.Errorf("modèle non vidé : %q / %q", d.Settings.Model, d.Account("acc").AIModel)
	}
}

func TestInvalidModelMessageIsBounded(t *testing.T) {
	if msg := validateModel(strings.Repeat("a", 5000)).Error(); len(msg) > 400 {
		t.Errorf("message de %d octets", len(msg))
	}
}

// L'API Claude n'est jamais appelée avec un nom refusé ; un nom valide passe.
func TestClaudeAPIChecksModelBeforeCall(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(claudeMsg("end_turn", `{"text":"ok","rationale":"r"}`)))
	}))
	t.Cleanup(srv.Close)
	t.Setenv("ANTHROPIC_BASE_URL", srv.URL)
	t.Setenv("ANTHROPIC_API_KEY", fakeKey)
	t.Setenv("ANTHROPIC_AUTH_TOKEN", "")

	var out DraftOut
	err := NewClaudeAI("--ancien", "").JSON(context.Background(), "s", "u", draftSchema, &out)
	if err == nil || !strings.Contains(err.Error(), "nom de modèle") || calls.Load() != 0 {
		t.Fatalf("nom refusé : err=%v, appels=%d", err, calls.Load())
	}
	if err := NewClaudeAI("claude-opus-5-5", "").JSON(context.Background(), "s", "u", draftSchema, &out); err != nil || calls.Load() != 1 {
		t.Fatalf("nom valide : err=%v, appels=%d", err, calls.Load())
	}
}

// fakeGemini installe une fausse CLI Gemini et renvoie une fonction qui lit les
// arguments du dernier essai (vide si elle n'a pas été lancée).
func fakeGemini(t *testing.T) func() string {
	t.Helper()
	log := filepath.Join(t.TempDir(), "args")
	fakeCLI(t, "gemini", "printf '%s\\n' \"$@\" > "+log+"\necho '{\"response\":\"{\\\"text\\\":\\\"ok\\\",\\\"rationale\\\":\\\"r\\\"}\"}'\n")
	return func() string {
		b, _ := os.ReadFile(log)
		_ = os.Remove(log)
		return string(b)
	}
}

// Sans fournisseur, l'essai porte sur le modèle envoyé, pas sur celui des réglages.
func TestAPITestUsesSentModelWithoutProvider(t *testing.T) {
	c, url, store := signedIn(t)
	args := fakeGemini(t)
	setModels(t, store, "modele-enregistre", "")

	for _, r := range []struct{ body, want, not string }{
		{`{"model":"modele-envoye"}`, "\n-m\nmodele-envoye\n", "modele-enregistre"},
		{`{}`, "\n-m\nmodele-enregistre\n", "modele-envoye"},
		{`{"model":""}`, "--output-format", "\n-m\n"},
	} {
		st, m := call(t, c, "POST", url+"/api/ai/test", r.body)
		if got := args(); st != 200 || !strings.Contains(got, r.want) || strings.Contains(got, r.not) {
			t.Errorf("%s : %d %v, arguments %q", r.body, st, m, got)
		}
	}
	if st, _ := call(t, c, "POST", url+"/api/ai/test", `{"model":"--nouveau"}`); st != 400 || args() != "" {
		t.Errorf("nom refusé : statut %d, attendu 400 sans lancer la CLI", st)
	}
}

func TestMainAITestModel(t *testing.T) {
	_, store := testServer(t)
	args := fakeGemini(t)
	setModels(t, store, "modele-enregistre", "")
	old := os.Args
	t.Cleanup(func() { os.Args = old })
	run := func(arg ...string) (int, string) {
		os.Args = append([]string{"xgrowth", "ai-test"}, arg...)
		code, out := runCommand(t, main)
		raw, _ := json.Marshal(out)
		return code, string(raw)
	}

	for _, r := range []struct {
		arg  []string
		want string
	}{
		{nil, "modele-enregistre"},
		{[]string{"--model", "modele-donne"}, "modele-donne"},
		{[]string{"--provider", "gemini", "--model", "opus[1m]"}, "opus[1m]"},
	} {
		code, out := run(r.arg...)
		if got := args(); code != 0 || !strings.Contains(got, "\n-m\n"+r.want+"\n") {
			t.Errorf("ai-test %v : code %d, %s, arguments %q", r.arg, code, out, got)
		}
	}

	setModels(t, store, "--ancien", "")
	for _, arg := range [][]string{nil, {"--model=--nouveau"}, {"--provider", "gemini", "--model=--nouveau"}} {
		code, out := run(arg...)
		if got := args(); code == 0 || !strings.Contains(out, "invalid_input") || got != "" {
			t.Errorf("ai-test %v : code %d, %s, arguments %q", arg, code, out, got)
		}
	}
}
