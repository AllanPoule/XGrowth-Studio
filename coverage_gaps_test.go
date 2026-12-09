package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func errCode(out map[string]any) string {
	e, _ := out["error"].(map[string]any)
	c, _ := e["code"].(string)
	return c
}

type failBookmarksX struct{ fakeX }

func (f *failBookmarksX) Bookmarks(context.Context, int) ([]Tweet, error) {
	return nil, errors.New("signets indisponibles")
}
func (f *failBookmarksX) Tweet(context.Context, string) (*Tweet, error) {
	return nil, errors.New("post introuvable")
}

func TestAddItem(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()

	it, err := e.st.AddItem(ctx, "main", "https://x.com/someone/status/123456")
	if err != nil {
		t.Fatal(err)
	}
	if it.TweetID != "123456" || it.Source != "manual" || it.Account != "main" || it.Status != ItemPending {
		t.Fatalf("item = %+v", it)
	}
	if got := e.st.store.Snapshot().Items; len(got) != 1 || got[0].ID != it.ID {
		t.Fatalf("items stockés = %+v", got)
	}

	if _, err := e.st.AddItem(ctx, "inconnu", "1"); err == nil {
		t.Fatal("compte inconnu : erreur attendue")
	}

	// compte LinkedIn : refusé
	if err := e.st.SaveAccount(&Account{Name: "li", Platform: PlatformLinkedIn, Line: "perso", Timezone: "UTC", Slots: []string{"09:00"}}); err != nil {
		t.Fatal(err)
	}
	if _, err := e.st.AddItem(ctx, "li", "1"); !errors.Is(err, errXOnly) {
		t.Fatalf("LinkedIn : %v", err)
	}

	// échec du fournisseur de backend
	boom := errors.New("backend indisponible")
	e.st.backendFor = func(*Account) (XBackend, error) { return nil, boom }
	if _, err := e.st.AddItem(ctx, "main", "1"); !errors.Is(err, boom) {
		t.Fatalf("backendFor : %v", err)
	}

	// échec de la lecture du post : rien n'est stocké
	e.st.backendFor = func(*Account) (XBackend, error) { return &failBookmarksX{}, nil }
	if _, err := e.st.AddItem(ctx, "main", "2"); err == nil {
		t.Fatal("Tweet en erreur : erreur attendue")
	}
	if n := len(e.st.store.Snapshot().Items); n != 1 {
		t.Fatalf("items = %d, attendu 1", n)
	}
}

func TestImportBookmarks(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	e.x.feed = []Tweet{tw("11", "a", "un"), tw("12", "b", "deux"), tw("13", "c", "trois")}

	r, err := e.st.ImportBookmarks(ctx, "main", 2)
	if err != nil {
		t.Fatal(err)
	}
	if r.Account != "main" || r.Source != "bookmarks" || r.Added != 2 {
		t.Fatalf("résultat = %+v", r)
	}
	if n := len(e.st.store.Snapshot().Items); n != 2 {
		t.Fatalf("items = %d, attendu 2", n)
	}

	if _, err := e.st.ImportBookmarks(ctx, "inconnu", 5); err == nil {
		t.Fatal("compte inconnu : erreur attendue")
	}
	if err := e.st.SaveAccount(&Account{Name: "li", Platform: PlatformLinkedIn, Line: "perso", Timezone: "UTC", Slots: []string{"09:00"}}); err != nil {
		t.Fatal(err)
	}
	if _, err := e.st.ImportBookmarks(ctx, "li", 5); !errors.Is(err, errXOnly) {
		t.Fatalf("LinkedIn : %v", err)
	}
	boom := errors.New("backend indisponible")
	e.st.backendFor = func(*Account) (XBackend, error) { return nil, boom }
	if _, err := e.st.ImportBookmarks(ctx, "main", 5); !errors.Is(err, boom) {
		t.Fatalf("backendFor : %v", err)
	}
	e.st.backendFor = func(*Account) (XBackend, error) { return &failBookmarksX{}, nil }
	if _, err := e.st.ImportBookmarks(ctx, "main", 5); err == nil {
		t.Fatal("Bookmarks en erreur : erreur attendue")
	}
}

func TestHomeDir(t *testing.T) {
	t.Setenv("XGROWTH_HOME", "/tmp/xg-explicite")
	if got := homeDir(); got != "/tmp/xg-explicite" {
		t.Fatalf("XGROWTH_HOME ignoré : %q", got)
	}

	h := t.TempDir()
	t.Setenv("XGROWTH_HOME", "")
	t.Setenv("HOME", h)
	if got, want := homeDir(), filepath.Join(h, ".xgrowth"); got != want {
		t.Fatalf("homeDir = %q, attendu %q", got, want)
	}

	// répertoire personnel introuvable : repli relatif
	t.Setenv("HOME", "")
	if got := homeDir(); got != ".xgrowth" {
		t.Fatalf("repli = %q, attendu .xgrowth", got)
	}
}

func TestInboxWindow(t *testing.T) {
	day := 24 * time.Hour
	cases := []struct {
		days int
		want time.Duration
	}{
		{0, inboxDefaultWindow * day},
		{-3, inboxDefaultWindow * day},
		{1, day},
		{14, 14 * day},
		{inboxMaxWindow, inboxMaxWindow * day},
		{inboxMaxWindow + 1, inboxMaxWindow * day},
		{1000, inboxMaxWindow * day},
	}
	for _, c := range cases {
		if got := (InboxSettings{WindowDays: c.days}).window(); got != c.want {
			t.Errorf("window(%d) = %v, attendu %v", c.days, got, c.want)
		}
	}
}

func TestGeminiAuthType(t *testing.T) {
	dir := t.TempDir()
	write := func(name, content string) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
		return p
	}
	if got := geminiAuthType(filepath.Join(dir, "absent.json")); got != "" {
		t.Errorf("fichier absent : %q", got)
	}
	if got := geminiAuthType(write("ok.json", `{"security":{"auth":{"selectedType":"oauth-personal"}},"autre":"x"}`)); got != "oauth-personal" {
		t.Errorf("type = %q", got)
	}
	if got := geminiAuthType(write("sans.json", `{"theme":"dark"}`)); got != "" {
		t.Errorf("sans security : %q", got)
	}
	if got := geminiAuthType(write("casse.json", `{"security":`)); got != "" {
		t.Errorf("JSON invalide : %q", got)
	}
}

func TestCmdRules(t *testing.T) {
	e := newEnv(t)
	st := e.st
	now := e.now
	err := st.store.Update(func(d *Data) error {
		d.RuleProposals = append(d.RuleProposals,
			&RuleProposal{ID: "r1", Text: "règle un", Status: RuleProposed, CreatedAt: now})
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	for _, argv := range [][]string{{}, {"list"}} {
		code, out := runCommand(t, func() { cmdRules(context.Background(), st, parseArgs(argv)) })
		data, _ := out["data"].(map[string]any)
		learned, _ := data["learned"].([]any)
		if code != 0 || len(learned) != 1 {
			t.Fatalf("rules %v : %d %v", argv, code, out)
		}
		if _, ok := data["common"]; !ok {
			t.Fatalf("rules %v : « common » absent", argv)
		}
	}

	code, out := runCommand(t, func() { cmdRules(context.Background(), st, parseArgs([]string{"review"})) })
	if code != 0 || out["ok"] != true {
		t.Fatalf("review : %d %v", code, out)
	}

	code, out = runCommand(t, func() {
		cmdRules(context.Background(), st, parseArgs([]string{"accept", "r1", "--text", "règle un affinée"}))
	})
	if code != 0 {
		t.Fatalf("accept : %d %v", code, out)
	}
	if r := st.store.Snapshot().RuleProposal("r1"); r == nil || r.Status != RuleAccepted || r.Text != "règle un affinée" {
		t.Fatalf("règle après accept = %+v", r)
	}
	code, _ = runCommand(t, func() { cmdRules(context.Background(), st, parseArgs([]string{"revoke", "r1"})) })
	if code != 0 || st.store.Snapshot().RuleProposal("r1").Status != RuleRevoked {
		t.Fatalf("revoke : %d", code)
	}
	code, _ = runCommand(t, func() { cmdRules(context.Background(), st, parseArgs([]string{"refuse", "r1"})) })
	if code != 1 { // une règle retirée ne peut pas être refusée
		t.Fatalf("refuse sur règle retirée : %d", code)
	}

	code, out = runCommand(t, func() { cmdRules(context.Background(), st, parseArgs([]string{"accept"})) })
	if code != 1 || errCode(out) != "invalid_input" {
		t.Fatalf("accept sans id : %d %v", code, out)
	}
	code, _ = runCommand(t, func() { cmdRules(context.Background(), st, parseArgs([]string{"accept", "inconnue"})) })
	if code != 1 {
		t.Fatalf("accept id inconnu : %d", code)
	}
	code, out = runCommand(t, func() { cmdRules(context.Background(), st, parseArgs([]string{"bogus"})) })
	if code != 1 || errCode(out) != "invalid_input" {
		t.Fatalf("sous-commande inconnue : %d %v", code, out)
	}

	// synthesize / analyze : compte inconnu → erreur, sans appel IA
	for _, sub := range []string{"synthesize", "analyze"} {
		code, _ = runCommand(t, func() { cmdRules(context.Background(), st, parseArgs([]string{sub, "--account", "nope"})) })
		if code != 1 {
			t.Fatalf("%s compte inconnu : %d", sub, code)
		}
	}
	if n := e.ai.count(); n != 0 {
		t.Fatalf("appels IA = %d, attendu 0", n)
	}
	// synthesize sans retours à traiter : refusé, sans appel IA
	code, _ = runCommand(t, func() { cmdRules(context.Background(), st, parseArgs([]string{"synthesize"})) })
	if code != 1 || e.ai.count() != 0 {
		t.Fatalf("synthesize sans leçon : code %d, appels IA %d", code, e.ai.count())
	}
}
