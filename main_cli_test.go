package main

import (
	"reflect"
	"testing"
)

func cliStudio(t *testing.T) *Studio {
	t.Helper()
	store, err := OpenStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return NewStudio(store)
}

func TestSplitList(t *testing.T) {
	cases := []struct {
		in   string
		want []string
	}{
		{"", nil},
		{"   ", nil},
		{"a", []string{"a"}},
		{" a , b ,c ", []string{"a", "b", "c"}},
		{"a,,b", []string{"a", "b"}},
		{",,", nil},
		{"a, ,b", []string{"a", "b"}},
	}
	for _, c := range cases {
		if got := splitList(c.in); !reflect.DeepEqual(got, c.want) {
			t.Errorf("splitList(%q) = %#v, attendu %#v", c.in, got, c.want)
		}
	}
}

func TestOnOff(t *testing.T) {
	for _, v := range []string{"on", "oui", "true", "1", "yes", "ON", "Oui", "TRUE", " yes "} {
		if !onOff(v) {
			t.Errorf("onOff(%q) = false, attendu true", v)
		}
	}
	for _, v := range []string{"", "off", "non", "false", "0", "no", "peut-être"} {
		if onOff(v) {
			t.Errorf("onOff(%q) = true, attendu false", v)
		}
	}
}

func TestApplySourceFlags(t *testing.T) {
	acc := &Account{}
	acc.Sources.Changelog = "https://x/changelog"
	acc.Sources.GitHubUser = "octo"
	acc.Sources.News = true
	acc.Sources.NewsPrompt = "p"
	acc.Sources.Method = "m"
	before := acc.Sources

	applySourceFlags(acc, parseArgs(nil))
	if !reflect.DeepEqual(acc.Sources, before) {
		t.Fatalf("sans drapeau, les sources changent : %+v", acc.Sources)
	}

	applySourceFlags(acc, parseArgs([]string{"--changelog", "https://y/c", "--github-user", "bob", "--news", "off", "--news-prompt", "np", "--method", "mm"}))
	want := before
	want.Changelog, want.GitHubUser, want.News, want.NewsPrompt, want.Method = "https://y/c", "bob", false, "np", "mm"
	if !reflect.DeepEqual(acc.Sources, want) {
		t.Fatalf("sources = %+v, attendu %+v", acc.Sources, want)
	}

	applySourceFlags(acc, parseArgs([]string{"--news", "on"}))
	if !acc.Sources.News {
		t.Fatal("--news on devrait activer les actualités")
	}
	// un drapeau présent mais vide efface le champ
	applySourceFlags(acc, parseArgs([]string{"--changelog="}))
	if acc.Sources.Changelog != "" || acc.Sources.GitHubUser != "bob" {
		t.Fatalf("--changelog= : %+v", acc.Sources)
	}
}

func TestNeed(t *testing.T) {
	if got := need(parseArgs([]string{"add", "val"}), 1, "u"); got != "val" {
		t.Fatalf("need = %q", got)
	}
	code, out := runCommand(t, func() { need(parseArgs([]string{"add"}), 1, "watch add <compte>") })
	if code != 1 || out["ok"] != false {
		t.Fatalf("code %d, out %v", code, out)
	}
	e := out["error"].(map[string]any)
	if e["code"] != "invalid_input" || e["message"] != "usage : xgrowth watch add <compte>" {
		t.Fatalf("erreur = %v", e)
	}
}

func TestCmdAccountListShow(t *testing.T) {
	st := cliStudio(t)

	code, out := runCommand(t, func() {
		cmdAccount(st, parseArgs([]string{"add", "--name", "alpha", "--changelog", "https://c", "--news", "oui"}))
	})
	if code != 0 || out["ok"] != true {
		t.Fatalf("add : %d %v", code, out)
	}
	code, out = runCommand(t, func() { cmdAccount(st, parseArgs([]string{"add", "beta"})) })
	if code != 0 {
		t.Fatalf("add positionnel : %d %v", code, out)
	}

	for _, sub := range [][]string{{"list"}, {}} {
		code, out = runCommand(t, func() { cmdAccount(st, parseArgs(sub)) })
		list, _ := out["data"].([]any)
		if code != 0 || len(list) != 2 {
			t.Fatalf("list %v : %d %v", sub, code, out)
		}
	}

	code, out = runCommand(t, func() { cmdAccount(st, parseArgs([]string{"show", "alpha"})) })
	data, _ := out["data"].(map[string]any)
	if code != 0 || data["name"] != "alpha" {
		t.Fatalf("show : %d %v", code, out)
	}
	src, _ := data["sources"].(map[string]any)
	if src["changelog"] != "https://c" || src["news"] != true {
		t.Fatalf("sources = %v", src)
	}

	code, out = runCommand(t, func() { cmdAccount(st, parseArgs([]string{"show", "nope"})) })
	if code != 1 || out["error"].(map[string]any)["code"] != "not_found" {
		t.Fatalf("show inconnu : %d %v", code, out)
	}
	code, out = runCommand(t, func() { cmdAccount(st, parseArgs([]string{"show"})) })
	if code != 1 || out["error"].(map[string]any)["code"] != "invalid_input" {
		t.Fatalf("show sans nom : %d %v", code, out)
	}
	code, out = runCommand(t, func() { cmdAccount(st, parseArgs([]string{"bogus"})) })
	if code != 1 || out["error"].(map[string]any)["code"] != "invalid_input" {
		t.Fatalf("sous-commande inconnue : %d %v", code, out)
	}
}

func TestCmdAccountSetSources(t *testing.T) {
	st := cliStudio(t)
	runCommand(t, func() { cmdAccount(st, parseArgs([]string{"add", "alpha"})) })
	code, _ := runCommand(t, func() { cmdAccount(st, parseArgs([]string{"set", "alpha", "--github-user", "octo", "--method", "m1"})) })
	if code != 0 {
		t.Fatalf("set : %d", code)
	}
	acc := st.store.Snapshot().Account("alpha")
	if acc.Sources.GitHubUser != "octo" || acc.Sources.Method != "m1" {
		t.Fatalf("sources = %+v", acc.Sources)
	}
	code, out := runCommand(t, func() { cmdAccount(st, parseArgs([]string{"set", "nope"})) })
	if code != 1 || out["error"].(map[string]any)["code"] != "not_found" {
		t.Fatalf("set inconnu : %d %v", code, out)
	}
}

func TestCmdWatch(t *testing.T) {
	st := cliStudio(t)
	runCommand(t, func() { cmdAccount(st, parseArgs([]string{"add", "alpha"})) })

	code, out := runCommand(t, func() { cmdWatch(st, parseArgs([]string{"add", "alpha", "--user", "@bob", "--every", "30"})) })
	w, _ := out["data"].(map[string]any)
	if code != 0 || w["kind"] != "user" || w["value"] != "bob" {
		t.Fatalf("add user : %d %v", code, out)
	}
	userID, _ := w["id"].(string)

	code, out = runCommand(t, func() { cmdWatch(st, parseArgs([]string{"add", "alpha", "--search", "golang"})) })
	w, _ = out["data"].(map[string]any)
	if code != 0 || w["kind"] != "search" || w["value"] != "golang" {
		t.Fatalf("add search : %d %v", code, out)
	}
	searchID, _ := w["id"].(string)

	for _, sub := range [][]string{{"list"}, {}} {
		code, out = runCommand(t, func() { cmdWatch(st, parseArgs(sub)) })
		rows, _ := out["data"].([]any)
		if code != 0 || len(rows) != 2 || rows[0].(map[string]any)["account"] != "alpha" {
			t.Fatalf("list %v : %d %v", sub, code, out)
		}
	}

	code, out = runCommand(t, func() { cmdWatch(st, parseArgs([]string{"primary", userID})) })
	if code != 0 || out["data"].(map[string]any)["primary"] != true {
		t.Fatalf("primary on : %d %v", code, out)
	}
	code, out = runCommand(t, func() { cmdWatch(st, parseArgs([]string{"primary", userID, "off"})) })
	if code != 0 || out["data"].(map[string]any)["primary"] != false {
		t.Fatalf("primary off : %d %v", code, out)
	}
	code, _ = runCommand(t, func() { cmdWatch(st, parseArgs([]string{"primary", searchID})) })
	if code != 1 {
		t.Fatalf("primary sur une recherche devrait échouer, code %d", code)
	}
	code, _ = runCommand(t, func() { cmdWatch(st, parseArgs([]string{"primary", "inconnu"})) })
	if code != 1 {
		t.Fatalf("primary inconnu devrait échouer, code %d", code)
	}

	code, out = runCommand(t, func() { cmdWatch(st, parseArgs([]string{"remove", userID})) })
	if code != 0 || out["data"].(map[string]any)["removed"] != userID {
		t.Fatalf("remove : %d %v", code, out)
	}
	if n := len(st.store.Snapshot().Account("alpha").Watch); n != 1 {
		t.Fatalf("%d cibles restantes, attendu 1", n)
	}
}

func TestCmdWatchInvalid(t *testing.T) {
	st := cliStudio(t)
	runCommand(t, func() { cmdAccount(st, parseArgs([]string{"add", "alpha"})) })
	cases := map[string][]string{
		"sous-commande inconnue": {"bogus"},
		"add sans compte":        {"add"},
		"add sans valeur":        {"add", "alpha"},
		"add compte inconnu":     {"add", "nope", "--user", "bob"},
		"primary sans id":        {"primary"},
		"remove sans id":         {"remove"},
		"remove inconnu":         {"remove", "w-inconnu"},
	}
	for name, argv := range cases {
		code, out := runCommand(t, func() { cmdWatch(st, parseArgs(argv)) })
		if code != 1 || out["ok"] != false {
			t.Errorf("%s : code %d, out %v", name, code, out)
		}
	}
}

func TestCmdIdeasCampaignList(t *testing.T) {
	st := cliStudio(t)
	code, out := runCommand(t, func() { cmdIdeas(nil, st, parseArgs([]string{"list"})) })
	if code != 0 || out["ok"] != true {
		t.Fatalf("ideas list : %d %v", code, out)
	}
	code, out = runCommand(t, func() { cmdIdeas(nil, st, parseArgs([]string{"bogus"})) })
	if code != 1 || out["error"].(map[string]any)["code"] != "invalid_input" {
		t.Fatalf("ideas inconnu : %d %v", code, out)
	}
	code, out = runCommand(t, func() { cmdIdeas(nil, st, parseArgs([]string{"suggest"})) })
	if code != 1 {
		t.Fatalf("ideas suggest sans compte : %d %v", code, out)
	}
	code, out = runCommand(t, func() { cmdCampaign(nil, st, parseArgs([]string{"list"})) })
	if code != 0 || out["ok"] != true {
		t.Fatalf("campaign list : %d %v", code, out)
	}
	code, _ = runCommand(t, func() { cmdCampaign(nil, st, parseArgs([]string{"bogus"})) })
	if code != 1 {
		t.Fatalf("campaign inconnu : %d", code)
	}
	code, out = runCommand(t, func() { cmdCampaign(nil, st, parseArgs([]string{"candidates"})) })
	if code != 0 || out["ok"] != true {
		t.Fatalf("campaign candidates : %d %v", code, out)
	}
}

func TestCmdCLIErrorPaths(t *testing.T) {
	st := cliStudio(t)
	runCommand(t, func() { cmdAccount(st, parseArgs([]string{"add", "alpha"})) })
	cases := map[string]func(){
		"ideas keep sans id":      func() { cmdIdeas(nil, st, parseArgs([]string{"keep"})) },
		"ideas keep inconnu":      func() { cmdIdeas(nil, st, parseArgs([]string{"keep", "i-inconnue"})) },
		"ideas draft sans id":     func() { cmdIdeas(nil, st, parseArgs([]string{"draft"})) },
		"campaign save sans file": func() { cmdCampaign(nil, st, parseArgs([]string{"save"})) },
		"campaign save absent":    func() { cmdCampaign(nil, st, parseArgs([]string{"save", "/inexistant/c.json"})) },
		"campaign remove sans id": func() { cmdCampaign(nil, st, parseArgs([]string{"remove"})) },
		"campaign remove inconnu": func() { cmdCampaign(nil, st, parseArgs([]string{"remove", "c-inconnue"})) },
		"account remove sans nom": func() { cmdAccount(st, parseArgs([]string{"remove"})) },
	}
	for name, run := range cases {
		if code, out := runCommand(t, run); code != 1 || out["ok"] != false {
			t.Errorf("%s : code %d, out %v", name, code, out)
		}
	}
	code, out := runCommand(t, func() { cmdAccount(st, parseArgs([]string{"remove", "alpha"})) })
	if code != 0 || out["data"].(map[string]any)["removed"] != "alpha" {
		t.Fatalf("account remove : %d %v", code, out)
	}
	if st.store.Snapshot().Account("alpha") != nil {
		t.Fatal("alpha devrait être supprimé")
	}
}
