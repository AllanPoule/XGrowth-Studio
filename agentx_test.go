package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// Le faux agentx est le binaire de test relancé : il analyse les arguments comme
// AgentX (github.com/DezXBT/AgentX, commit 3eed487, cmd/agentx/main.go) au lieu
// de seulement les noter. Aucun réseau.
const fauxAgentxLog = "XGROWTH_TEST_FAUX_AGENTX"

func TestMain(m *testing.M) {
	if log := os.Getenv(fauxAgentxLog); log != "" {
		os.Exit(runFauxAgentx(log, os.Args[1:]))
	}
	if os.Getenv(runMainEnv) != "" {
		main()
		os.Exit(0)
	}
	os.Exit(m.Run())
}

// runMainEnv : le binaire de test relancé se comporte comme xgrowth (startMain).
const runMainEnv = "XGROWTH_TEST_RUN_MAIN"

// agentxCall : ce qu'AgentX aurait compris d'un appel.
type agentxCall struct {
	Cmd     string
	Account string
	Count   int
	Target  string // post visé, compte lu ou nom de session ajoutée
	Text    string // texte publié ou requête
	Type    string
	Media   []string
	Thread  bool
	Env     []string
}

// takeFlag retire toutes les occurrences de name (et, si withValue, le mot qui suit).
func takeFlag(args []string, name string, withValue bool) (rest, vals []string) {
	for i := 0; i < len(args); i++ {
		if args[i] != name {
			rest = append(rest, args[i])
			continue
		}
		if !withValue {
			vals = append(vals, name)
		} else if i+1 < len(args) {
			i++
			vals = append(vals, args[i])
		}
	}
	return rest, vals
}

// last : comme AgentX, une option répétée garde sa dernière valeur.
func last(vals []string) string {
	if len(vals) == 0 {
		return ""
	}
	return vals[len(vals)-1]
}

func parseFauxAgentx(argv []string, defaultAccount string) (agentxCall, bool) {
	c := agentxCall{Account: defaultAccount}
	argv, _ = takeFlag(argv, "--pretty", false)
	// la commande est le premier mot qui n'est pas une option globale
	var args []string
	for i := 0; i < len(argv); i++ {
		switch {
		case c.Cmd != "":
			args = append(args, argv[i])
		case slices.Contains([]string{"-a", "--account", "-n", "--count", "--cursor"}, argv[i]):
			args = append(args, argv[i])
			if i+1 < len(argv) {
				i++
				args = append(args, argv[i])
			}
		default:
			c.Cmd = argv[i]
		}
	}
	var vals []string
	switch c.Cmd {
	case "account":
		if len(args) == 0 || args[0] != "add" {
			return c, false
		}
		_, vals = takeFlag(args[1:], "--name", true)
		c.Cmd, c.Target = "account add", last(vals)
		return c, c.Target != ""
	case "post", "reply", "quote":
		args, c.Media = takeFlag(args, "--media", true)
		args, _ = takeFlag(args, "--alt", true)
		if c.Cmd == "post" {
			args, vals = takeFlag(args, "--thread", false)
			c.Thread = len(vals) > 0
		}
	case "search":
		args, vals = takeFlag(args, "--type", true)
		c.Type = last(vals)
	}
	var rest []string
	for i := 0; i < len(args); i++ {
		switch a := args[i]; a {
		case "-a", "--account", "-n", "--count", "--cursor":
			if i+1 >= len(args) {
				continue
			}
			i++
			switch a {
			case "-a", "--account":
				c.Account = args[i]
			case "-n", "--count":
				c.Count, _ = strconv.Atoi(args[i])
			}
		default:
			rest = append(rest, a)
		}
	}
	switch c.Cmd {
	case "post":
		c.Text = strings.Join(rest, " ")
	case "reply", "quote":
		if len(rest) == 0 || (len(rest) < 2 && len(c.Media) == 0) {
			return c, false
		}
		c.Target, c.Text = rest[0], strings.Join(rest[1:], " ")
	case "search":
		c.Text = strings.Join(rest, " ")
		return c, c.Text != ""
	case "posts", "tweet", "thread":
		if len(rest) == 0 {
			return c, false
		}
		c.Target = rest[0]
	}
	return c, true
}

func runFauxAgentx(log string, argv []string) int {
	call, ok := parseFauxAgentx(argv, os.Getenv("AGENTX_ACCOUNT"))
	call.Env = os.Environ()
	line, _ := json.Marshal(call)
	f, err := os.OpenFile(log, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return 2
	}
	_, werr := f.Write(append(line, '\n'))
	if err := f.Close(); err != nil || werr != nil {
		return 2
	}
	if !ok {
		fmt.Println(`{"ok":false,"error":{"code":"invalid_input","message":"usage"}}`)
		return 1
	}
	switch call.Cmd {
	case "tweet":
		fmt.Printf(`{"ok":true,"data":{"id":%q,"text":"t"}}`+"\n", call.Target)
	case "search", "posts", "thread", "bookmarks":
		fmt.Println(`{"ok":true,"data":[{"id":"5","text":"t"}]}`)
	default:
		fmt.Println(`{"ok":true,"data":{"id":"777","text":"t","screenName":"moi"}}`)
	}
	return 0
}

// newFauxAgentx installe le faux agentx et rend son chemin et la lecture des appels reçus.
func newFauxAgentx(t *testing.T) (bin string, calls func() []agentxCall) {
	t.Helper()
	dir := t.TempDir()
	bin, log := filepath.Join(dir, "agentx"), filepath.Join(dir, "calls")
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	script := "#!/bin/sh\n" + fauxAgentxLog + "='" + log + "' exec '" + exe + "' \"$@\"\n"
	if err := os.WriteFile(bin, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return bin, func() []agentxCall {
		t.Helper()
		raw, err := os.ReadFile(log)
		if os.IsNotExist(err) {
			return nil
		}
		if err != nil {
			t.Fatal(err)
		}
		var out []agentxCall
		for _, l := range strings.Split(strings.TrimSpace(string(raw)), "\n") {
			var c agentxCall
			if err := json.Unmarshal([]byte(l), &c); err != nil {
				t.Fatal(err)
			}
			out = append(out, c)
		}
		return out
	}
}

// Le faux agentx doit reproduire les deux pièges du vrai : « -- » est un mot
// ordinaire, et une option est lue où qu'elle soit.
func TestFauxAgentxAnalyseCommeAgentX(t *testing.T) {
	c, _ := parseFauxAgentx([]string{"-a", "perso", "post", "--", "Bonjour"}, "")
	if c.Text != "-- Bonjour" || c.Account != "perso" {
		t.Fatalf("« -- » : %+v", c)
	}
	c, _ = parseFauxAgentx([]string{"reply", "--", "42", "Merci"}, "")
	if c.Target != "--" || c.Text != "42 Merci" {
		t.Fatalf("réponse avec « -- » : %+v", c)
	}
	c, _ = parseFauxAgentx([]string{"post", "--", "--thread"}, "")
	if !c.Thread || c.Text != "--" {
		t.Fatalf("« --thread » après « -- » : %+v", c)
	}
}

func TestAgentxArgumentsRecus(t *testing.T) {
	ctx := context.Background()
	bin, calls := newFauxAgentx(t)
	b := &agentxBackend{bin: bin, account: "perso"}
	step := func(name string, err error, want agentxCall) {
		t.Helper()
		if err != nil {
			t.Fatalf("%s : %v", name, err)
		}
		all := calls()
		got := all[len(all)-1]
		got.Env = nil
		want.Account = "perso"
		if fmt.Sprintf("%#v", got) != fmt.Sprintf("%#v", want) {
			t.Errorf("%s : reçu %+v, attendu %+v", name, got, want)
		}
	}
	post := func(r PostRequest) error { _, err := b.Post(ctx, r); return err }

	step("post", post(PostRequest{Text: "Bonjour"}), agentxCall{Cmd: "post", Text: "Bonjour"})
	step("texte à tiret", post(PostRequest{Text: "--salut à tous"}), agentxCall{Cmd: "post", Text: "--salut à tous"})
	step("option dans une phrase", post(PostRequest{Text: "essayez --thread"}), agentxCall{Cmd: "post", Text: "essayez --thread"})
	step("visuel", post(PostRequest{Text: "Photo", MediaPath: "/tmp/a.png"}), agentxCall{Cmd: "post", Text: "Photo", Media: []string{"/tmp/a.png"}})
	step("visuel seul", post(PostRequest{MediaPath: "/tmp/a.png"}), agentxCall{Cmd: "post", Media: []string{"/tmp/a.png"}})
	step("réponse", post(PostRequest{Text: "Merci", ReplyTo: "42"}), agentxCall{Cmd: "reply", Target: "42", Text: "Merci"})
	step("réponse en image", post(PostRequest{ReplyTo: "42", MediaPath: "/tmp/a.png"}), agentxCall{Cmd: "reply", Target: "42", Media: []string{"/tmp/a.png"}})
	step("citation", post(PostRequest{Text: "Voir", QuoteOf: "43"}), agentxCall{Cmd: "quote", Target: "43", Text: "Voir"})

	_, err := b.Search(ctx, "-is:retweet agents IA", 20)
	step("recherche", err, agentxCall{Cmd: "search", Type: "Latest", Count: 20, Text: "-is:retweet agents IA"})
	_, err = b.UserPosts(ctx, " @bob_1", 7)
	step("posts d'un compte", err, agentxCall{Cmd: "posts", Count: 7, Target: "bob_1"})
	_, err = b.Tweet(ctx, "123")
	step("lecture", err, agentxCall{Cmd: "tweet", Target: "123"})
	_, err = b.Replies(ctx, "123", 10)
	step("conversation", err, agentxCall{Cmd: "thread", Target: "123"})
}

func TestAgentxRefusAvantAppel(t *testing.T) {
	ctx := context.Background()
	bin, calls := newFauxAgentx(t)
	b := &agentxBackend{bin: bin, account: "perso"}
	refused := func(name, motif string, err error) {
		t.Helper()
		if err == nil || !strings.Contains(err.Error(), motif) {
			t.Errorf("%s : erreur %q attendue, reçu %v", name, motif, err)
		}
		// rien n'est parti : l'envoi n'est pas « incertain »
		if isUncertain(err) {
			t.Errorf("%s : erreur marquée incertaine", name)
		}
	}
	post := func(r PostRequest) error { _, err := b.Post(ctx, r); return err }
	search := func(q string) error { _, err := b.Search(ctx, q, 5); return err }

	// liste écrite en dur : retirer une entrée d'agentxOptions doit échouer ici
	for _, opt := range []string{"-a", "--account", "-n", "--count", "--cursor", "--media", "--alt", "--thread", "--type", "--pretty"} {
		refused("post "+opt, "option d'agentx", post(PostRequest{Text: opt}))
		refused("réponse "+opt, "option d'agentx", post(PostRequest{Text: opt, ReplyTo: "1"}))
		refused("citation "+opt, "option d'agentx", post(PostRequest{Text: opt, QuoteOf: "1"}))
		refused("recherche "+opt, "option d'agentx", search(opt))
	}
	refused("post vide", "texte du post vide", post(PostRequest{Text: "  "}))
	refused("post NUL", "caractère nul", post(PostRequest{Text: "a\x00b"}))
	refused("recherche vide", "requête de recherche vide", search(" "))
	refused("recherche NUL", "caractère nul", search("a\x00b"))
	refused("cible", "post cible", post(PostRequest{Text: "ok", ReplyTo: "--thread"}))
	refused("cité", "post cité", post(PostRequest{Text: "ok", QuoteOf: "12a"}))
	refused("média à tiret", "chemin média", post(PostRequest{Text: "ok", MediaPath: "--thread"}))
	refused("média NUL", "chemin média", post(PostRequest{Text: "ok", MediaPath: "/tmp/a\x00.png"}))
	for _, id := range []string{"", "--pretty", "12a", "x123", "1/2", strings.Repeat("9", 31)} {
		_, err := b.Tweet(ctx, id)
		refused("lecture "+id, "identifiant de post", err)
		_, err = b.Replies(ctx, id, 5)
		refused("conversation "+id, "identifiant de post", err)
	}
	for _, h := range []string{"", "@", "--thread", "a b", "a-b", strings.Repeat("a", 16)} {
		_, err := b.UserPosts(ctx, h, 5)
		refused("compte "+h, "nom d'utilisateur", err)
	}
	for _, name := range []string{"-a", "--pretty", "_a", "a b", "a.b", strings.Repeat("a", 41)} {
		_, err := (&agentxBackend{bin: bin, account: name}).Me(ctx)
		refused("session "+name, "nom de session", err)
	}
	t.Setenv("AGENTX_BIN", bin)
	token := strings.Repeat("a", 25)
	for _, name := range []string{"-a", "--pretty", "_a", ""} {
		_, err := AgentxConnect(ctx, name, token, token)
		refused("connexion "+name, "nom de session", err)
	}
	if got := calls(); len(got) != 0 {
		t.Fatalf("agentx a été lancé : %+v", got)
	}
}

func TestAgentxEnvironnement(t *testing.T) {
	passed := map[string]string{
		"AGENTX_HOME": "/tmp/agentx-home", "AGENTX_ACCOUNT": "choisi", "AGENTX_PROXY": "http://proxy.test:1",
		"AGENTX_UTLS": "1", "AGENTX_QID_SearchTimeline": "abc", "LC_ALL": "C.UTF-8",
		"XDG_CONFIG_HOME": "/tmp/xdg-c", "XDG_DATA_HOME": "/tmp/xdg-d", "XDG_CACHE_HOME": "/tmp/xdg-k",
		"HTTPS_PROXY": "http://proxy.test:2",
	}
	blocked := []string{
		"ANTHROPIC_API_KEY", "LINKEDIN_CLIENT_SECRET", "X_USER_TOKEN", "AGENTX_BIN", "AGENTX_DUMP_RAW",
		"AGENTX_LOGIN_DEBUG", "AGENTX_AUTRE", "TWITTER_AUTH_TOKEN", "TWITTER_CT0", "TWITTER_PASSWORD",
	}
	for k, v := range passed {
		t.Setenv(k, v)
	}
	for _, k := range blocked {
		t.Setenv(k, "valeur-factice")
	}
	bin, calls := newFauxAgentx(t)
	t.Setenv("AGENTX_BIN", bin)
	ctx := context.Background()

	// appel ordinaire, sans nom de session : AGENTX_ACCOUNT s'applique
	if _, err := (&agentxBackend{bin: bin}).Me(ctx); err != nil {
		t.Fatal(err)
	}
	// ajout de session : seuls les cookies fournis passent, pas ceux du parent
	auth, ct0 := strings.Repeat("a", 25), strings.Repeat("b", 25)
	if _, err := AgentxConnect(ctx, "nouveau", auth, ct0); err != nil {
		t.Fatal(err)
	}
	all := calls()
	if len(all) != 3 || all[0].Cmd != "me" || all[1].Cmd != "account add" || all[1].Target != "nouveau" {
		t.Fatalf("appels : %d", len(all))
	}
	if all[0].Account != "choisi" {
		t.Errorf("AGENTX_ACCOUNT ignoré : %q", all[0].Account)
	}
	for i, c := range all {
		env := map[string]string{}
		for _, kv := range c.Env {
			k, v, _ := strings.Cut(kv, "=")
			env[k] = v
		}
		for k, v := range passed {
			if env[k] != v {
				t.Errorf("appel %d : %s absent", i, k)
			}
		}
		for _, k := range blocked {
			want := ""
			if c.Cmd == "account add" && k == "TWITTER_AUTH_TOKEN" {
				want = auth
			}
			if c.Cmd == "account add" && k == "TWITTER_CT0" {
				want = ct0
			}
			if env[k] != want {
				t.Errorf("appel %d (%s) : %s transmis à tort ou manquant", i, c.Cmd, k)
			}
		}
	}
}

// Un Env nil ferait hériter agentx de tout l'environnement.
func TestBuildAgentxEnvJamaisNil(t *testing.T) {
	if got := buildAgentxEnv(nil, nil); got == nil || len(got) != 0 {
		t.Fatalf("buildAgentxEnv(nil, nil) = %#v", got)
	}
	got := buildAgentxEnv([]string{"PATH=/a", "HOME=/h", "LANG="}, []string{"HOME=/autre"})
	if !slices.Equal(got, []string{"HOME=/autre", "PATH=/a"}) {
		t.Fatalf("priorité, tri ou valeur vide : %q", got)
	}
}

func TestStudioValideLesEntreesAgentx(t *testing.T) {
	store, err := OpenStore(filepath.Join(t.TempDir(), "data.json"))
	if err != nil {
		t.Fatal(err)
	}
	st := NewStudio(store)
	ctx := context.Background()
	for _, bad := range []string{"--pretty", "-a", "_a", "a b"} {
		if err := st.SaveAccount(&Account{Name: "x", Backend: "agentx", AgentxAccount: bad}); err == nil {
			t.Errorf("session %q acceptée", bad)
		}
	}
	// dryrun lit n'importe quel identifiant : seules les gardes du studio refusent
	if err := st.SaveAccount(&Account{Name: "c", Backend: "dryrun", AgentxAccount: " perso "}); err != nil {
		t.Fatal(err)
	}
	if got := store.Snapshot().Account("c").AgentxAccount; got != "perso" {
		t.Errorf("session enregistrée : %q", got)
	}
	refused := func(name, motif string, err error) {
		t.Helper()
		if err == nil || !strings.Contains(err.Error(), motif) {
			t.Errorf("%s : erreur %q attendue, reçu %v", name, motif, err)
		}
	}
	for _, bad := range []string{"--pretty", "a-b", "a b", strings.Repeat("a", 16)} {
		_, err := st.AddWatch("c", "user", bad, 0)
		refused("veille "+bad, "nom d'utilisateur", err)
	}
	_, err = st.AddWatch("c", "search", "a\x00b", 0)
	refused("veille NUL", "valeur de veille invalide", err)
	_, err = st.AddDraft("c", "texte", "--thread", "", "")
	refused("réponse", "post cible", err)
	_, err = st.AddDraft("c", "texte", "", "12a", "")
	refused("citation", "post cité", err)
	_, err = st.DraftReply(ctx, "c", "abc", false)
	refused("réponse par IA", "identifiant de post invalide", err)
	_, err = st.AddItem(ctx, "c", "abc")
	refused("ajout à la veille", "identifiant de post invalide", err)
	d := store.Snapshot()
	if len(d.Posts) != 0 || len(d.Items) != 0 || len(d.Account("c").Watch) != 0 {
		t.Fatalf("écriture malgré le refus : %d posts, %d éléments", len(d.Posts), len(d.Items))
	}

	if _, err := st.AddWatch("c", "user", "@bob_1", 0); err != nil {
		t.Fatal(err)
	}
	p, err := st.AddDraft("c", "texte", " https://x.com/u/status/99?s=20 ", "", "")
	if err != nil || p.ReplyTo != "99" || p.Kind != "reply" {
		t.Fatalf("URL de post : %+v %v", p, err)
	}
	p, err = st.AddDraft("c", "texte", "  ", "", "")
	if err != nil || p.ReplyTo != "" || p.Kind != "post" {
		t.Fatalf("cible blanche : %+v %v", p, err)
	}
}
