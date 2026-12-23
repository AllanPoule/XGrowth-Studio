package main

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const testToken = "jeton-secret-de-test"

// xapiServe construit un backend xapi dont le transport renvoie, pour chaque
// requête, le statut et le corps donnés ; les requêtes vues sont enregistrées.
func xapiServe(t *testing.T, handler func(r *http.Request) (int, string)) (*xapiBackend, *[]*http.Request) {
	t.Helper()
	var seen []*http.Request
	rt := rtFunc(func(r *http.Request) (*http.Response, error) {
		seen = append(seen, r)
		code, body := handler(r)
		return &http.Response{StatusCode: code, Body: io.NopCloser(strings.NewReader(body)), Header: http.Header{}, Request: r}, nil
	})
	return &xapiBackend{token: testToken, hc: &http.Client{Transport: rt}}, &seen
}

const xapiListJSON = `{"data":[
 {"id":"1","text":"un","author_id":"u1","created_at":"2026-01-01T00:00:00Z","public_metrics":{"like_count":3,"retweet_count":2,"reply_count":1,"quote_count":4,"impression_count":100,"bookmark_count":5}},
 {"id":"2","text":"deux","author_id":"inconnu","public_metrics":{"like_count":1}}
],"includes":{"users":[{"id":"u1","username":"alice","name":"Alice","public_metrics":{"followers_count":42}}]}}`

func TestClampXAPI(t *testing.T) {
	for in, want := range map[int]int{-5: 10, 0: 10, 9: 10, 10: 10, 50: 50, 100: 100, 101: 100, 5000: 100} {
		if got := clampXAPI(in); got != want {
			t.Errorf("clampXAPI(%d) = %d, attendu %d", in, got, want)
		}
	}
}

func TestXAPIMe(t *testing.T) {
	b, seen := xapiServe(t, func(r *http.Request) (int, string) {
		return 200, `{"data":{"username":"alice","name":"Alice","public_metrics":{"followers_count":10,"following_count":20,"tweet_count":30}}}`
	})
	p, err := b.Me(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if p.ScreenName != "alice" || p.Name != "Alice" || p.FollowersCount != 10 || p.FollowingCount != 20 || p.TweetsCount != 30 {
		t.Fatalf("profil inattendu : %+v", p)
	}
	r := (*seen)[0]
	if r.URL.Path != "/2/users/me" || r.Header.Get("Authorization") != "Bearer "+testToken {
		t.Fatalf("requête inattendue : %s %s", r.URL.Path, r.Header.Get("Authorization"))
	}
	if b.Name() != "xapi" {
		t.Fatalf("Name = %q", b.Name())
	}
}

func TestXAPIMeErreur(t *testing.T) {
	b, _ := xapiServe(t, func(*http.Request) (int, string) { return 401, `{"title":"Unauthorized"}` })
	if p, err := b.Me(context.Background()); err == nil || p != nil {
		t.Fatalf("erreur attendue, obtenu %v %v", p, err)
	}
}

func TestXAPISearch(t *testing.T) {
	b, seen := xapiServe(t, func(*http.Request) (int, string) { return 200, xapiListJSON })
	ts, err := b.Search(context.Background(), "go & lang é", 3)
	if err != nil {
		t.Fatal(err)
	}
	r := (*seen)[0]
	if r.URL.Path != "/2/tweets/search/recent" {
		t.Fatalf("chemin : %s", r.URL.Path)
	}
	if q := r.URL.Query().Get("query"); q != "go & lang é" {
		t.Fatalf("requête mal échappée : %q (brut %q)", q, r.URL.RawQuery)
	}
	if strings.Contains(r.URL.RawQuery, "query=go & ") || strings.Contains(r.URL.RawQuery, " ") {
		t.Fatalf("requête non échappée : %q", r.URL.RawQuery)
	}
	if got := r.URL.Query().Get("max_results"); got != "10" {
		t.Fatalf("max_results = %q, attendu 10", got)
	}
	if len(ts) != 2 {
		t.Fatalf("%d tweets", len(ts))
	}
	a := ts[0]
	if a.ID != "1" || a.Text != "un" || a.Author.ScreenName != "alice" || a.Author.Name != "Alice" || a.Author.Followers != 42 ||
		a.Metrics.Likes != 3 || a.Metrics.Retweets != 2 || a.Metrics.Replies != 1 || a.Metrics.Quotes != 4 ||
		a.Metrics.Views != 100 || !a.Metrics.ViewsKnown || a.Metrics.Bookmarks != 5 || a.CreatedAt == "" {
		t.Fatalf("tweet 1 : %+v", a)
	}
	if c := ts[1]; c.Author.ScreenName != "" || c.Metrics.ViewsKnown || c.Metrics.Likes != 1 {
		t.Fatalf("tweet 2 (auteur inconnu, vues absentes) : %+v", c)
	}

	b.Search(context.Background(), "x", 500)
	if got := (*seen)[1].URL.Query().Get("max_results"); got != "100" {
		t.Fatalf("max_results = %q, attendu 100", got)
	}
}

func TestXAPIListeVide(t *testing.T) {
	b, _ := xapiServe(t, func(*http.Request) (int, string) { return 200, `{"meta":{"result_count":0}}` })
	ts, err := b.Search(context.Background(), "rien", 20)
	if err != nil || ts == nil || len(ts) != 0 {
		t.Fatalf("liste vide attendue : %v %v", ts, err)
	}
}

func TestXAPIErreursHTTP(t *testing.T) {
	for _, code := range []int{400, 401, 403, 429, 500, 503} {
		b, _ := xapiServe(t, func(*http.Request) (int, string) { return code, `{"title":"échec"}` })
		ctx := context.Background()
		if _, err := b.Search(ctx, "q", 10); err == nil {
			t.Errorf("Search HTTP %d : erreur attendue", code)
		} else if strings.Contains(err.Error(), testToken) {
			t.Errorf("Search HTTP %d : le jeton fuit dans l'erreur : %v", code, err)
		}
		if _, err := b.UserPosts(ctx, "@alice", 10); err == nil {
			t.Errorf("UserPosts HTTP %d : erreur attendue", code)
		}
		if _, err := b.Bookmarks(ctx, 10); err == nil {
			t.Errorf("Bookmarks HTTP %d : erreur attendue", code)
		}
		if _, err := b.Tweet(ctx, "1"); err == nil {
			t.Errorf("Tweet HTTP %d : erreur attendue", code)
		}
		if _, err := b.Me(ctx); err == nil {
			t.Errorf("Me HTTP %d : erreur attendue", code)
		}
	}
}

func TestXAPIJSONInvalide(t *testing.T) {
	b, _ := xapiServe(t, func(*http.Request) (int, string) { return 200, `pas du json` })
	if _, err := b.Tweet(context.Background(), "1"); err == nil {
		t.Fatal("erreur attendue sur un JSON invalide")
	}
}

func TestXAPIUserID(t *testing.T) {
	b, seen := xapiServe(t, func(*http.Request) (int, string) { return 200, `{"data":{"id":"777"}}` })
	ctx := context.Background()
	id, err := b.userID(ctx, "@al ice")
	if err != nil || id != "777" {
		t.Fatalf("userID = %q %v", id, err)
	}
	if p := (*seen)[0].URL.EscapedPath(); p != "/2/users/by/username/al%20ice" {
		t.Fatalf("chemin : %s", p)
	}
	if id, err = b.userID(ctx, ""); err != nil || id != "777" {
		t.Fatalf("userID(\"\") = %q %v", id, err)
	}
	if p := (*seen)[1].URL.Path; p != "/2/users/me" {
		t.Fatalf("chemin : %s", p)
	}
}

func TestXAPIUserPosts(t *testing.T) {
	b, seen := xapiServe(t, func(r *http.Request) (int, string) {
		if strings.HasPrefix(r.URL.Path, "/2/users/by/username/") {
			return 200, `{"data":{"id":"55"}}`
		}
		return 200, xapiListJSON
	})
	ts, err := b.UserPosts(context.Background(), "@alice", 200)
	if err != nil || len(ts) != 2 {
		t.Fatalf("UserPosts : %d %v", len(ts), err)
	}
	if len(*seen) != 2 {
		t.Fatalf("%d requêtes", len(*seen))
	}
	if p := (*seen)[0].URL.Path; p != "/2/users/by/username/alice" {
		t.Fatalf("arobase non retiré : %s", p)
	}
	r := (*seen)[1]
	if r.URL.Path != "/2/users/55/tweets" || r.URL.Query().Get("max_results") != "100" {
		t.Fatalf("requête : %s", r.URL.String())
	}
}

func TestXAPIUserPostsHandleIntrouvable(t *testing.T) {
	b, seen := xapiServe(t, func(*http.Request) (int, string) { return 404, `{}` })
	if _, err := b.UserPosts(context.Background(), "ghost", 10); err == nil {
		t.Fatal("erreur attendue")
	}
	if len(*seen) != 1 {
		t.Fatalf("la liste ne doit pas être demandée : %d requêtes", len(*seen))
	}
}

func TestXAPIBookmarks(t *testing.T) {
	b, seen := xapiServe(t, func(r *http.Request) (int, string) {
		if r.URL.Path == "/2/users/me" {
			return 200, `{"data":{"id":"9"}}`
		}
		return 200, xapiListJSON
	})
	ctx := context.Background()
	ts, err := b.Bookmarks(ctx, 20)
	if err != nil || len(ts) != 2 {
		t.Fatalf("Bookmarks : %d %v", len(ts), err)
	}
	if b.me != "9" {
		t.Fatalf("identifiant non mémorisé : %q", b.me)
	}
	if _, err = b.Bookmarks(ctx, 20); err != nil {
		t.Fatal(err)
	}
	if len(*seen) != 3 { // me, bookmarks, bookmarks (pas de second /users/me)
		t.Fatalf("%d requêtes, attendu 3", len(*seen))
	}
	if p := (*seen)[1].URL.Path; p != "/2/users/9/bookmarks" {
		t.Fatalf("chemin : %s", p)
	}
}

func TestXAPIBookmarksSansIdentifiant(t *testing.T) {
	b, seen := xapiServe(t, func(*http.Request) (int, string) { return 403, `{}` })
	if _, err := b.Bookmarks(context.Background(), 10); err == nil {
		t.Fatal("erreur attendue")
	}
	if len(*seen) != 1 {
		t.Fatalf("%d requêtes", len(*seen))
	}
}

func TestXAPITweet(t *testing.T) {
	b, seen := xapiServe(t, func(*http.Request) (int, string) {
		return 200, `{"data":{"id":"12","text":"salut","public_metrics":{"like_count":7,"impression_count":0}}}`
	})
	tw, err := b.Tweet(context.Background(), "12/../x")
	if err != nil {
		t.Fatal(err)
	}
	if tw.ID != "12" || tw.Text != "salut" || tw.Metrics.Likes != 7 || !tw.Metrics.ViewsKnown || tw.Metrics.Views != 0 {
		t.Fatalf("tweet : %+v", tw)
	}
	if p := (*seen)[0].URL.EscapedPath(); p != "/2/tweets/12%2F..%2Fx" {
		t.Fatalf("identifiant non échappé : %s", p)
	}
}

func TestBackendFor(t *testing.T) {
	t.Setenv("X_USER_TOKEN", "")
	t.Setenv("X_USER_TOKEN_PERSO", "")
	t.Setenv("X_TOKEN_ALT", "")
	t.Setenv("DUMMY_TEST_ENV", "secret")
	t.Setenv("ANTHROPIC_API_KEY", "sk-secret")
	cas := []struct {
		name string
		a    *Account
		want string
		err  bool
	}{
		{"x dryrun", &Account{Backend: "dryrun"}, "dryrun", false},
		{"x vide", &Account{}, "dryrun", false},
		{"x agentx", &Account{Backend: "agentx", AgentxAccount: "a"}, "agentx", false},
		{"x xapi sans jeton", &Account{Name: "c", Backend: "xapi"}, "", true},
		{"x xapi env arbitraire", &Account{Name: "c", Backend: "xapi", XAPITokenEnv: "DUMMY_TEST_ENV"}, "", true},
		{"x xapi cle IA", &Account{Name: "c", Backend: "xapi", XAPITokenEnv: "ANTHROPIC_API_KEY"}, "", true},
		{"x inconnu", &Account{Backend: "zzz"}, "", true},
		{"li manual", &Account{Platform: PlatformLinkedIn, Backend: "manual"}, "manual", false},
		{"li dryrun", &Account{Platform: PlatformLinkedIn, Backend: "dryrun"}, "dryrun", false},
		{"li vide", &Account{Platform: PlatformLinkedIn}, "dryrun", false},
		{"li inconnu", &Account{Platform: PlatformLinkedIn, Backend: "zzz"}, "", true},
	}
	for _, c := range cas {
		b, err := BackendFor(c.a)
		if c.err {
			if err == nil {
				t.Errorf("%s : erreur attendue", c.name)
			}
			continue
		}
		if err != nil || b.Name() != c.want {
			t.Errorf("%s : %v %v", c.name, b, err)
		}
	}

	t.Setenv("X_USER_TOKEN", "tok")
	b, err := BackendFor(&Account{Backend: "xapi"})
	if err != nil || b.Name() != "xapi" || b.(*xapiBackend).token != "tok" {
		t.Fatalf("xapi par défaut : %v %v", b, err)
	}
	t.Setenv("X_USER_TOKEN_PERSO", "autre")
	b, err = BackendFor(&Account{Backend: "xapi", XAPITokenEnv: "X_USER_TOKEN_PERSO"})
	if err != nil || b.(*xapiBackend).token != "autre" {
		t.Fatalf("xapi variable perso : %v %v", b, err)
	}
	t.Setenv("X_TOKEN_ALT", "jeton-alt")
	b, err = BackendFor(&Account{Backend: "xapi", XAPITokenEnv: "X_TOKEN_ALT"})
	if err != nil || b.(*xapiBackend).token != "jeton-alt" {
		t.Fatalf("xapi variable X_TOKEN_ : %v %v", b, err)
	}
	if _, err = BackendFor(&Account{Name: "c", Backend: "xapi", XAPITokenEnv: "X_USER_TOKEN_VIDE"}); err == nil || strings.Contains(err.Error(), "tok") {
		t.Fatalf("variable vide : %v", err)
	}
	for _, bad := range []string{"DUMMY_TEST_ENV", "ANTHROPIC_API_KEY", "MON_JETON", "PATH", "x_user_token", "X_USER_TOKEN_", "X_USER_TOKENFOO", "X_TOKEN_"} {
		if err := validateXAPITokenEnv(bad); err == nil {
			t.Errorf("validateXAPITokenEnv(%q) : erreur attendue", bad)
		}
		if _, err := BackendFor(&Account{Name: "c", Backend: "xapi", XAPITokenEnv: bad}); err == nil {
			t.Errorf("BackendFor(%q) : erreur attendue", bad)
		}
	}
}

func TestAgentxBin(t *testing.T) {
	t.Setenv("AGENTX_BIN", "/chemin/agentx")
	if got := agentxBin(); got != "/chemin/agentx" {
		t.Fatalf("agentxBin = %q", got)
	}
	t.Setenv("AGENTX_BIN", "")
	if got := agentxBin(); got == "" {
		t.Fatal("agentxBin vide")
	}
}

// Faux binaire agentx : consigne ses arguments et renvoie une enveloppe JSON.
func fauxAgentx(t *testing.T, stdout string) (bin, argsFile string) {
	t.Helper()
	dir := t.TempDir()
	bin = filepath.Join(dir, "agentx")
	argsFile = filepath.Join(dir, "args")
	script := "#!/bin/sh\nprintf '%s\\n' \"$*\" > '" + argsFile + "'\ncat <<'EOF'\n" + stdout + "\nEOF\n"
	if err := os.WriteFile(bin, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return bin, argsFile
}

func TestAgentxBackendLecture(t *testing.T) {
	bin, argsFile := fauxAgentx(t, `{"ok":true,"data":[{"id":"5","text":"yo","metrics":{"views":0}}]}`)
	b := &agentxBackend{bin: bin, account: "acc"}
	if b.Name() != "agentx" {
		t.Fatalf("Name = %q", b.Name())
	}
	ctx := context.Background()
	ts, err := b.UserPosts(ctx, "@bob", 7)
	if err != nil || len(ts) != 1 || ts[0].ID != "5" || !ts[0].Metrics.ViewsKnown {
		t.Fatalf("UserPosts : %+v %v", ts, err)
	}
	if args, _ := os.ReadFile(argsFile); strings.TrimSpace(string(args)) != "-a acc posts bob -n 7" {
		t.Fatalf("arguments : %q", args)
	}
	if ts, err = b.Search(ctx, "q", 3); err != nil || len(ts) != 1 {
		t.Fatalf("Search : %v %v", ts, err)
	}
	if ts, err = b.Bookmarks(ctx, 4); err != nil || len(ts) != 1 {
		t.Fatalf("Bookmarks : %v %v", ts, err)
	}
}

func TestAgentxBackendTweetEtErreur(t *testing.T) {
	bin, argsFile := fauxAgentx(t, `{"ok":true,"data":{"id":"88","text":"t"}}`)
	b := &agentxBackend{bin: bin}
	tw, err := b.Tweet(context.Background(), "88")
	if err != nil || tw.ID != "88" {
		t.Fatalf("Tweet : %+v %v", tw, err)
	}
	if args, _ := os.ReadFile(argsFile); strings.TrimSpace(string(args)) != "tweet 88" {
		t.Fatalf("arguments : %q", args)
	}

	bin, _ = fauxAgentx(t, `{"ok":false,"error":{"code":"E1","message":"refusé"}}`)
	b = &agentxBackend{bin: bin}
	if tw, err = b.Tweet(context.Background(), "1"); err == nil || tw != nil || !strings.Contains(err.Error(), "refusé") {
		t.Fatalf("erreur attendue : %v %v", tw, err)
	}
	if _, err = b.UserPosts(context.Background(), "x", 1); err == nil {
		t.Fatal("erreur attendue pour UserPosts")
	}
}

// fauxAgentxArgs consigne chaque argument sur une ligne (ou rien si jamais appelé).
func fauxAgentxArgs(t *testing.T, stdout string) (bin, argsFile string) {
	t.Helper()
	dir := t.TempDir()
	bin = filepath.Join(dir, "agentx")
	argsFile = filepath.Join(dir, "args")
	script := "#!/bin/sh\nprintf '[%s] ' \"$@\" >> '" + argsFile + "'\nprintf '\\n' >> '" + argsFile + "'\ncat <<'EOF'\n" + stdout + "\nEOF\n"
	if err := os.WriteFile(bin, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return bin, argsFile
}

func TestAgentxArgInjectionBlocked(t *testing.T) {
	ctx := context.Background()

	t.Run("runEnv rejects invalid account names before exec", func(t *testing.T) {
		bin, argsFile := fauxAgentxArgs(t, `{"ok":true,"data":{}}`)
		for _, acct := range []string{"-a", "--marker-acct", "_leading", "bad space", "bad/slash", strings.Repeat("a", 41)} {
			b := &agentxBackend{bin: bin, account: acct}
			if _, err := b.Me(ctx); err == nil {
				t.Errorf("runEnv(%q) : erreur attendue", acct)
			}
		}
		if _, err := os.Stat(argsFile); !os.IsNotExist(err) {
			t.Fatalf("agentx ne doit jamais être exécuté pour un compte invalide")
		}
	})

	t.Run("AgentxConnect rejects leading hyphen and underscore", func(t *testing.T) {
		bin, argsFile := fauxAgentxArgs(t, `{"ok":true,"data":{"screenName":"moi"}}`)
		t.Setenv("AGENTX_BIN", bin)
		tok := strings.Repeat("a", 25)
		for _, name := range []string{"-acct", "--marker-acct", "_acct", "", "a b"} {
			if _, err := AgentxConnect(ctx, name, tok, tok); err == nil {
				t.Errorf("AgentxConnect(%q) : erreur attendue", name)
			}
		}
		if _, err := os.Stat(argsFile); !os.IsNotExist(err) {
			t.Fatalf("agentx ne doit pas être exécuté")
		}
	})

	t.Run("Tweet and Replies reject non-numeric IDs", func(t *testing.T) {
		bin, argsFile := fauxAgentxArgs(t, `{"ok":true,"data":{"id":"123","text":"ok"}}`)
		b := &agentxBackend{bin: bin, account: "clean"}
		for _, bad := range []string{"", "--marker-flag", "-n", "123abc", "123/456", strings.Repeat("9", 31)} {
			if _, err := b.Tweet(ctx, bad); err == nil {
				t.Errorf("Tweet(%q) : erreur attendue", bad)
			}
			if _, err := b.Replies(ctx, bad, 10); err == nil {
				t.Errorf("Replies(%q) : erreur attendue", bad)
			}
		}
		if _, err := os.Stat(argsFile); !os.IsNotExist(err) {
			t.Fatalf("agentx ne doit pas être exécuté pour des IDs invalides")
		}
		if _, err := b.Tweet(ctx, "123456"); err != nil {
			t.Fatalf("Tweet valide : %v", err)
		}
		got, _ := os.ReadFile(argsFile)
		if strings.TrimSpace(string(got)) != "[-a] [clean] [tweet] [123456]" {
			t.Fatalf("Tweet args = %q", string(got))
		}

		bin2, argsFile2 := fauxAgentxArgs(t, `{"ok":true,"data":[{"id":"124","text":"r"}]}`)
		b2 := &agentxBackend{bin: bin2, account: "clean"}
		if _, err := b2.Replies(ctx, "123456", 10); err != nil {
			t.Fatalf("Replies valide : %v", err)
		}
		got2, _ := os.ReadFile(argsFile2)
		if strings.TrimSpace(string(got2)) != "[-a] [clean] [thread] [123456]" {
			t.Fatalf("Replies args = %q", string(got2))
		}
	})

	t.Run("UserPosts rejects invalid handles", func(t *testing.T) {
		bin, argsFile := fauxAgentxArgs(t, `{"ok":true,"data":[]}`)
		b := &agentxBackend{bin: bin, account: "clean"}
		for _, bad := range []string{"", "@", "-user", "--flag", "bad-handle", "too_long_handle_12345", "a b"} {
			if _, err := b.UserPosts(ctx, bad, 10); err == nil {
				t.Errorf("UserPosts(%q) : erreur attendue", bad)
			}
		}
		if _, err := os.Stat(argsFile); !os.IsNotExist(err) {
			t.Fatalf("agentx ne doit pas être exécuté pour des handles invalides")
		}
		if _, err := b.UserPosts(ctx, "@valid_user1", 15); err != nil {
			t.Fatalf("UserPosts valide : %v", err)
		}
		got, _ := os.ReadFile(argsFile)
		if strings.TrimSpace(string(got)) != "[-a] [clean] [posts] [valid_user1] [-n] [15]" {
			t.Fatalf("UserPosts args = %q", string(got))
		}
	})

	t.Run("Search allows leading-hyphen queries and rejects empty/NUL/exact options", func(t *testing.T) {
		bin, argsFile := fauxAgentxArgs(t, `{"ok":true,"data":[]}`)
		b := &agentxBackend{bin: bin, account: "clean"}
		for _, bad := range []string{"", "   ", "foo\x00bar", "--thread", "-a"} {
			if _, err := b.Search(ctx, bad, 20); err == nil {
				t.Errorf("Search(%q) : erreur attendue", bad)
			}
		}
		if _, err := os.Stat(argsFile); !os.IsNotExist(err) {
			t.Fatalf("agentx ne doit pas être exécuté pour une requête vide/NUL/option")
		}
		if _, err := b.Search(ctx, "-is:retweet --marker-query", 20); err != nil {
			t.Fatalf("Search avec tiret : %v", err)
		}
		got, _ := os.ReadFile(argsFile)
		if strings.TrimSpace(string(got)) != "[-a] [clean] [search] [--type] [Latest] [-n] [20] [-is:retweet --marker-query]" {
			t.Fatalf("Search args = %q", string(got))
		}
	})

	t.Run("Post validates inputs and passes expected arguments", func(t *testing.T) {
		bin, argsFile := fauxAgentxArgs(t, `{"ok":true,"data":{"id":"999","text":"ok"}}`)
		b := &agentxBackend{bin: bin, account: "clean"}
		badReqs := []PostRequest{
			{Text: ""},
			{Text: "   "},
			{Text: "bad\x00text"},
			{Text: "--thread"},
			{Text: "ok", ReplyTo: "--flag"},
			{Text: "ok", QuoteOf: "-q"},
			{Text: "ok", MediaPath: "-evil.png"},
			{Text: "ok", MediaPath: "/tmp/a\x00.png"},
		}
		for _, r := range badReqs {
			if _, err := b.Post(ctx, r); err == nil {
				t.Errorf("Post(%+v) : erreur attendue", r)
			}
		}
		if _, err := os.Stat(argsFile); !os.IsNotExist(err) {
			t.Fatalf("agentx ne doit pas être exécuté pour des posts invalides")
		}

		// Plain post with leading-hyphen text and media
		if _, err := b.Post(ctx, PostRequest{Text: "--leading-text", MediaPath: "/tmp/img.png"}); err != nil {
			t.Fatalf("Post valide : %v", err)
		}
		// Quote with media
		if _, err := b.Post(ctx, PostRequest{Text: "-quoted", QuoteOf: "555", MediaPath: "/tmp/q.png"}); err != nil {
			t.Fatalf("Quote valide : %v", err)
		}
		// Reply without media
		if _, err := b.Post(ctx, PostRequest{Text: "-reply", ReplyTo: "777"}); err != nil {
			t.Fatalf("Reply valide : %v", err)
		}
		got, _ := os.ReadFile(argsFile)
		lines := strings.Split(strings.TrimSpace(string(got)), "\n")
		want := []string{
			"[-a] [clean] [post] [--leading-text] [--media] [/tmp/img.png]",
			"[-a] [clean] [quote] [555] [-quoted] [--media] [/tmp/q.png]",
			"[-a] [clean] [reply] [777] [-reply]",
		}
		if len(lines) != len(want) {
			t.Fatalf("got %d lines: %q", len(lines), string(got))
		}
		for i := range want {
			if strings.TrimSpace(lines[i]) != want[i] {
				t.Errorf("line %d = %q, want %q", i, strings.TrimSpace(lines[i]), want[i])
			}
		}
	})

	t.Run("parseTweetID rejects non-numeric values", func(t *testing.T) {
		for _, bad := range []string{"", "--marker-flag", "abc", "https://x.com/u/status/--flag", "https://x.com/u/status/123abc"} {
			if got := parseTweetID(bad); got != "" {
				t.Errorf("parseTweetID(%q) = %q, attendu vide", bad, got)
			}
		}
		for in, want := range map[string]string{
			"1234567890":                              "1234567890",
			"https://x.com/u/status/999?s=20":         "999",
			"https://twitter.com/u/status/42/photo/1": "42",
		} {
			if got := parseTweetID(in); got != want {
				t.Errorf("parseTweetID(%q) = %q, attendu %q", in, got, want)
			}
		}
	})
}

func TestAPIAgentxArgInjection(t *testing.T) {
	bin, argsFile := fauxAgentxArgs(t, `{"ok":true,"data":[]}`)
	t.Setenv("AGENTX_BIN", bin)

	dir := t.TempDir()
	store, err := OpenStore(filepath.Join(dir, "data.json"))
	if err != nil {
		t.Fatal(err)
	}
	st := NewStudio(store)
	srv := httptest.NewServer(buildHandler(st, ServeOptions{NoAuth: true}))
	defer srv.Close()
	c := srv.Client()

	// 1. POST /api/accounts with leading-hyphen agentxAccount -> 400
	if code, _ := call(t, c, "POST", srv.URL+"/api/accounts", `{"name":"testacc","backend":"agentx","agentxAccount":"--marker-acct"}`); code != 400 {
		t.Fatalf("POST /api/accounts (--marker-acct) : HTTP %d, attendu 400", code)
	}

	// Create a clean agentx account
	if code, m := call(t, c, "POST", srv.URL+"/api/accounts", `{"name":"cleanacc","backend":"agentx","agentxAccount":"clean"}`); code != 200 {
		t.Fatalf("POST /api/accounts (clean) : HTTP %d %v", code, m)
	}

	// 2. POST /api/items, /api/reply, /api/write with non-numeric refs -> 400
	if code, _ := call(t, c, "POST", srv.URL+"/api/items", `{"account":"cleanacc","ref":"--marker-flag"}`); code != 400 {
		t.Fatalf("POST /api/items (--marker-flag) : HTTP %d, attendu 400", code)
	}
	if code, _ := call(t, c, "POST", srv.URL+"/api/reply", `{"account":"cleanacc","ref":"--marker-flag"}`); code != 400 {
		t.Fatalf("POST /api/reply (--marker-flag) : HTTP %d, attendu 400", code)
	}
	if code, _ := call(t, c, "POST", srv.URL+"/api/write", `{"account":"cleanacc","text":"hello","replyTo":"--marker-flag"}`); code != 400 {
		t.Fatalf("POST /api/write (replyTo) : HTTP %d, attendu 400", code)
	}
	if code, _ := call(t, c, "POST", srv.URL+"/api/write", `{"account":"cleanacc","text":"hello","quoteOf":"--marker-flag"}`); code != 400 {
		t.Fatalf("POST /api/write (quoteOf) : HTTP %d, attendu 400", code)
	}

	// 3. POST /api/watch with leading-hyphen user handle -> 400
	if code, _ := call(t, c, "POST", srv.URL+"/api/watch", `{"account":"cleanacc","kind":"user","value":"--marker-user"}`); code != 400 {
		t.Fatalf("POST /api/watch (user --marker-user) : HTTP %d, attendu 400", code)
	}

	// None of the rejected requests should have invoked agentx
	if _, err := os.Stat(argsFile); !os.IsNotExist(err) {
		got, _ := os.ReadFile(argsFile)
		t.Fatalf("agentx ne devrait pas avoir été appelé, logs: %q", string(got))
	}

	// 4. POST /api/watch with non-option search query starting with -- is allowed
	if code, m := call(t, c, "POST", srv.URL+"/api/watch", `{"account":"cleanacc","kind":"search","value":"--marker-query"}`); code != 200 {
		t.Fatalf("POST /api/watch (search) : HTTP %d %v", code, m)
	}
	if code, m := call(t, c, "POST", srv.URL+"/api/fetch", `{"account":"cleanacc"}`); code != 200 {
		t.Fatalf("POST /api/fetch : HTTP %d %v", code, m)
	}
	got, err := os.ReadFile(argsFile)
	if err != nil {
		t.Fatalf("argsFile manquant : %v", err)
	}
	if want := "[-a] [clean] [search] [--type] [Latest] [-n] [20] [--marker-query]"; strings.TrimSpace(string(got)) != want {
		t.Fatalf("agentx args = %q, attendu %q", strings.TrimSpace(string(got)), want)
	}
}
