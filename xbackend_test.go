package main

import (
	"context"
	"io"
	"net/http"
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

func TestBuildAgentxEnvAllowList(t *testing.T) {
	environ := []string{
		"PATH=/usr/bin:/bin",
		"HOME=/home/user",
		"XDG_CONFIG_HOME=/home/user/.config",
		"XDG_DATA_HOME=/home/user/.local/share",
		"XDG_CACHE_HOME=/home/user/.cache",
		"HTTP_PROXY=http://proxy.local:8080",
		"HTTPS_PROXY=http://proxy.local:8443",
		"NO_PROXY=localhost,127.0.0.1",
		"SSL_CERT_FILE=/etc/ssl/certs/ca-certificates.crt",
		"SSL_CERT_DIR=/etc/ssl/certs",
		"LC_ALL=C.UTF-8",
		"ANTHROPIC_API_KEY=sk-ant-secret",
		"LINKEDIN_CLIENT_SECRET=li-secret",
		"X_USER_TOKEN=xapi-secret",
		"AGENTX_BIN=/opt/bin/agentx",
		"TWITTER_AUTH_TOKEN=leaked-parent-auth",
		"TWITTER_CT0=leaked-parent-ct0",
	}

	got := buildAgentxEnv(environ, nil)
	joined := "\n" + strings.Join(got, "\n") + "\n"
	for _, want := range []string{
		"PATH=/usr/bin:/bin",
		"HOME=/home/user",
		"XDG_CONFIG_HOME=/home/user/.config",
		"XDG_DATA_HOME=/home/user/.local/share",
		"XDG_CACHE_HOME=/home/user/.cache",
		"HTTP_PROXY=http://proxy.local:8080",
		"HTTPS_PROXY=http://proxy.local:8443",
		"NO_PROXY=localhost,127.0.0.1",
		"SSL_CERT_FILE=/etc/ssl/certs/ca-certificates.crt",
		"SSL_CERT_DIR=/etc/ssl/certs",
		"LC_ALL=C.UTF-8",
	} {
		if !strings.Contains(joined, "\n"+want+"\n") {
			t.Errorf("variable autorisée absente : %s", want)
		}
	}
	for _, bad := range []string{
		"ANTHROPIC_API_KEY",
		"LINKEDIN_CLIENT_SECRET",
		"X_USER_TOKEN",
		"AGENTX_BIN",
		"TWITTER_AUTH_TOKEN",
		"TWITTER_CT0",
	} {
		if strings.Contains(joined, bad+"=") {
			t.Errorf("variable non autorisée présente : %s", bad)
		}
	}

	// Les valeurs explicites passées en extra l'emportent toujours.
	withExtra := buildAgentxEnv(environ, []string{
		"TWITTER_AUTH_TOKEN=explicit-auth",
		"TWITTER_CT0=explicit-ct0",
		"HOME=/tmp/override",
	})
	extraJoined := "\n" + strings.Join(withExtra, "\n") + "\n"
	for _, want := range []string{
		"TWITTER_AUTH_TOKEN=explicit-auth",
		"TWITTER_CT0=explicit-ct0",
		"HOME=/tmp/override",
	} {
		if !strings.Contains(extraJoined, "\n"+want+"\n") {
			t.Errorf("valeur explicite absente : %s", want)
		}
	}
	if strings.Contains(extraJoined, "\nHOME=/home/user\n") {
		t.Error("HOME du parent ne doit pas subsister après surcharge")
	}

	// Jamais nil, même si l'environnement filtré est vide (sinon os/exec hérite de os.Environ).
	if empty := buildAgentxEnv(nil, nil); empty == nil || len(empty) != 0 {
		t.Fatalf("buildAgentxEnv(nil, nil) = %#v, attendu slice vide non nil", empty)
	}
}

func TestAgentxBackendEnvIsolation(t *testing.T) {
	t.Setenv("ANTHROPIC_API_KEY", "sentinel-anthropic")
	t.Setenv("LINKEDIN_CLIENT_SECRET", "sentinel-linkedin")
	t.Setenv("X_USER_TOKEN", "sentinel-xapi")
	t.Setenv("XDG_CONFIG_HOME", "/tmp/xdg-config")
	t.Setenv("XDG_DATA_HOME", "/tmp/xdg-data")
	t.Setenv("XDG_CACHE_HOME", "/tmp/xdg-cache")
	t.Setenv("HTTPS_PROXY", "http://proxy.internal:8443")
	t.Setenv("SSL_CERT_FILE", "/etc/ssl/cert.pem")
	t.Setenv("LC_ALL", "C.UTF-8")

	dir := t.TempDir()
	bin := filepath.Join(dir, "agentx")
	envFile := filepath.Join(dir, "env.txt")
	script := "#!/bin/sh\nenv > '" + envFile + "'\nprintf '%s\\n' '{\"ok\":true,\"data\":{\"screenName\":\"alice\",\"name\":\"Alice\"}}'\n"
	if err := os.WriteFile(bin, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("AGENTX_BIN", bin)

	b := &agentxBackend{bin: bin, account: "acc"}
	ctx := context.Background()

	// 1. Chemin run (env == nil) via Me
	p, err := b.Me(ctx)
	if err != nil || p == nil || p.ScreenName != "alice" {
		t.Fatalf("Me : %+v %v", p, err)
	}
	gotRunBytes, err := os.ReadFile(envFile)
	if err != nil {
		t.Fatal(err)
	}
	gotRun := string(gotRunBytes)
	for _, bad := range []string{
		"ANTHROPIC_API_KEY=", "sentinel-anthropic",
		"LINKEDIN_CLIENT_SECRET=", "sentinel-linkedin",
		"X_USER_TOKEN=", "sentinel-xapi",
		"AGENTX_BIN=",
		"TWITTER_AUTH_TOKEN=",
		"TWITTER_CT0=",
	} {
		if strings.Contains(gotRun, bad) {
			t.Errorf("run : secret ou variable non autorisée présent (%q) :\n%s", bad, gotRun)
		}
	}
	for _, want := range []string{
		"PATH=",
		"HOME=",
		"XDG_CONFIG_HOME=/tmp/xdg-config",
		"XDG_DATA_HOME=/tmp/xdg-data",
		"XDG_CACHE_HOME=/tmp/xdg-cache",
		"HTTPS_PROXY=http://proxy.internal:8443",
		"SSL_CERT_FILE=/etc/ssl/cert.pem",
		"LC_ALL=C.UTF-8",
	} {
		if !strings.Contains(gotRun, want) {
			t.Errorf("run : variable attendue absente (%q) :\n%s", want, gotRun)
		}
	}

	// 2. Chemin runEnv (env != nil) avec cookies X explicites
	extra := []string{"TWITTER_AUTH_TOKEN=aaaaaaaaaaaaaaaaaaaa", "TWITTER_CT0=bbbbbbbbbbbbbbbbbbbb"}
	if err := b.runEnv(ctx, nil, extra, "account", "add", "--name", "testacc"); err != nil {
		t.Fatalf("runEnv : %v", err)
	}
	gotRunEnvBytes, err := os.ReadFile(envFile)
	if err != nil {
		t.Fatal(err)
	}
	gotRunEnv := string(gotRunEnvBytes)
	for _, bad := range []string{
		"ANTHROPIC_API_KEY=", "sentinel-anthropic",
		"LINKEDIN_CLIENT_SECRET=", "sentinel-linkedin",
		"X_USER_TOKEN=", "sentinel-xapi",
		"AGENTX_BIN=",
	} {
		if strings.Contains(gotRunEnv, bad) {
			t.Errorf("runEnv : secret ou variable non autorisée présent (%q) :\n%s", bad, gotRunEnv)
		}
	}
	for _, want := range []string{
		"PATH=",
		"HOME=",
		"XDG_CONFIG_HOME=/tmp/xdg-config",
		"TWITTER_AUTH_TOKEN=aaaaaaaaaaaaaaaaaaaa",
		"TWITTER_CT0=bbbbbbbbbbbbbbbbbbbb",
	} {
		if !strings.Contains(gotRunEnv, want) {
			t.Errorf("runEnv : variable attendue absente (%q) :\n%s", want, gotRunEnv)
		}
	}
}
