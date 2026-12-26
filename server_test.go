package main

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// ---------------------------------------------------------------- CLI d'IA

// fakeCLI installe un faux binaire dans un dossier mis en tête du PATH.
func fakeCLI(t *testing.T, name, script string) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, name), []byte("#!/bin/sh\n"+script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	return dir
}

func TestClaudeCodeProviderRunsWithoutTools(t *testing.T) {
	dir := fakeCLI(t, "claude", `printf '%s\n' "$@" > "$(dirname "$0")/args"
env > "$(dirname "$0")/env"
cat > "$(dirname "$0")/stdin"
echo '{"type":"result","subtype":"success","is_error":false,"result":"{}","structured_output":{"text":"Bonjour X","rationale":"test"}}'
`)
	t.Setenv("ANTHROPIC_API_KEY", "sk-should-not-leak")
	var out DraftOut
	err := (&claudeCodeAI{model: "sonnet"}).JSON(context.Background(), "SYSTEME", "DEMANDE", draftSchema, &out)
	if err != nil || out.Text != "Bonjour X" {
		t.Fatalf("out=%+v err=%v", out, err)
	}
	args, _ := os.ReadFile(filepath.Join(dir, "args"))
	a := string(args)
	for _, want := range []string{"-p\n", "--tools\n\n", "--strict-mcp-config", "--json-schema", "--system-prompt\nSYSTEME", "--model\nsonnet"} {
		if !strings.Contains(a, want) {
			t.Errorf("argument %q absent :\n%s", want, a)
		}
	}
	if stdin, _ := os.ReadFile(filepath.Join(dir, "stdin")); string(stdin) != "DEMANDE" {
		t.Errorf("la demande doit passer par stdin, reçu %q", stdin)
	}
	if env, _ := os.ReadFile(filepath.Join(dir, "env")); strings.Contains(string(env), "sk-should-not-leak") {
		t.Error("Claude Code ne doit pas recevoir ANTHROPIC_API_KEY (il utiliserait l'API au lieu de l'abonnement)")
	}
}

func TestClaudeCodeProviderReportsErrors(t *testing.T) {
	fakeCLI(t, "claude", `echo '{"type":"result","subtype":"error","is_error":true,"result":"Not logged in · Please run /login"}'`)
	var out DraftOut
	err := (&claudeCodeAI{}).JSON(context.Background(), "s", "u", draftSchema, &out)
	if err == nil || !strings.Contains(err.Error(), "Not logged in") {
		t.Fatalf("erreur attendue, obtenu %v", err)
	}
}

func TestCodexProviderUsesSchemaAndReadOnlySandbox(t *testing.T) {
	dir := fakeCLI(t, "codex", `printf '%s\n' "$@" > "$(dirname "$0")/args"
out=""; prev=""
for a in "$@"; do [ "$prev" = "-o" ] && out="$a"; prev="$a"; done
cat > /dev/null
echo '{"text":"Salut","rationale":"r"}' > "$out"
`)
	var out DraftOut
	if err := (&codexAI{}).JSON(context.Background(), "s", "u", draftSchema, &out); err != nil || out.Text != "Salut" {
		t.Fatalf("out=%+v err=%v", out, err)
	}
	args, _ := os.ReadFile(filepath.Join(dir, "args"))
	for _, want := range []string{"exec\n", "--sandbox\nread-only", "--output-schema", "--ephemeral", "--skip-git-repo-check"} {
		if !strings.Contains(string(args), want) {
			t.Errorf("argument %q absent :\n%s", want, args)
		}
	}
}

func TestCodexProviderSurfacesAPIError(t *testing.T) {
	fakeCLI(t, "codex", `cat > /dev/null
echo 'ERROR: {"type":"error","status":400,"error":{"message":"The model is not supported when using Codex with a ChatGPT account."}}' >&2
exit 1`)
	var out DraftOut
	err := (&codexAI{}).JSON(context.Background(), "s", "u", draftSchema, &out)
	if err == nil || !strings.Contains(err.Error(), "not supported") {
		t.Fatalf("erreur lisible attendue, obtenu %v", err)
	}
}

func TestDetectProviders(t *testing.T) {
	fakeCLI(t, "codex", `echo "codex-cli 9.9.9"`)
	ps := DetectProviders(true)
	var codex *ProviderInfo
	for i := range ps {
		if ps[i].ID == "codex" {
			codex = &ps[i]
		}
	}
	if codex == nil || !codex.Available || codex.Version != "codex-cli 9.9.9" {
		t.Fatalf("%+v", codex)
	}
}

func TestExtractJSON(t *testing.T) {
	if got := extractJSON("Voici :\n```json\n{\"text\":\"a\"}\n```"); got != `{"text":"a"}` {
		t.Fatal(got)
	}
}

// ---------------------------------------------------------------- authentification HTTP

func testServer(t *testing.T) (*httptest.Server, *Store) {
	t.Helper()
	t.Setenv("XGROWTH_HOME", t.TempDir())
	store, err := OpenStore(homeDir())
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(buildHandler(NewStudio(store), ServeOptions{}))
	t.Cleanup(srv.Close)
	return srv, store
}

func call(t *testing.T, c *http.Client, method, url, body string) (int, map[string]any) {
	t.Helper()
	req, _ := http.NewRequest(method, url, strings.NewReader(body))
	req.Header.Set("X-XGrowth", "1")
	req.Header.Set("Content-Type", "application/json")
	r, err := c.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Body.Close()
	var m map[string]any
	_ = json.NewDecoder(r.Body).Decode(&m)
	return r.StatusCode, m
}

func TestAuthFlow(t *testing.T) {
	srv, store := testServer(t)
	code, err := EnsureSetupCode(store)
	if err != nil || len(code) != 11 {
		t.Fatalf("code=%q err=%v", code, err)
	}
	jar := &cookieJar{}
	c := &http.Client{Jar: jar}

	if st, _ := call(t, c, "GET", srv.URL+"/api/state", ""); st != 401 {
		t.Fatalf("l'API doit exiger une session, statut %d", st)
	}
	if st, _ := call(t, c, "POST", srv.URL+"/api/auth/setup", `{"code":"MAUVAIS-CODE","password":"motdepasse-solide"}`); st != 400 {
		t.Fatal("un mauvais code doit être refusé")
	}
	if st, _ := call(t, c, "POST", srv.URL+"/api/auth/setup", `{"code":"`+code+`","password":"court"}`); st != 400 {
		t.Fatal("un mot de passe trop court doit être refusé")
	}
	if st, m := call(t, c, "POST", srv.URL+"/api/auth/setup", `{"code":"`+strings.ToLower(code)+`","password":"motdepasse-solide"}`); st != 200 {
		t.Fatalf("installation refusée : %v", m)
	}
	if st, _ := call(t, c, "GET", srv.URL+"/api/state", ""); st != 200 {
		t.Fatal("la session créée à l'installation doit donner accès")
	}
	// le code ne sert qu'une fois
	if st, _ := call(t, &http.Client{}, "POST", srv.URL+"/api/auth/setup", `{"code":"`+code+`","password":"autre-mot-de-passe"}`); st != 400 {
		t.Fatal("le code d'installation ne doit plus servir")
	}
	// un autre navigateur doit se connecter
	other := &http.Client{Jar: &cookieJar{}}
	if st, _ := call(t, other, "POST", srv.URL+"/api/auth/login", `{"password":"faux-mot-de-passe"}`); st != 400 {
		t.Fatal("mauvais mot de passe accepté")
	}
	if st, _ := call(t, other, "POST", srv.URL+"/api/auth/login", `{"password":"motdepasse-solide"}`); st != 200 {
		t.Fatal("bon mot de passe refusé")
	}
	if st, _ := call(t, other, "GET", srv.URL+"/api/state", ""); st != 200 {
		t.Fatal("session de connexion refusée")
	}
	call(t, other, "POST", srv.URL+"/api/auth/logout", "")
	if st, _ := call(t, other, "GET", srv.URL+"/api/state", ""); st != 401 {
		t.Fatal("la déconnexion doit révoquer la session")
	}
	// /api/state ne doit jamais exposer les secrets d'authentification
	_, m := call(t, c, "GET", srv.URL+"/api/state", "")
	b, _ := json.Marshal(m)
	if strings.Contains(string(b), "passwordHash") || strings.Contains(string(b), "sessions") {
		t.Fatal("l'état renvoyé au navigateur contient des secrets")
	}
}

func TestHostGuardAndCSRFHeader(t *testing.T) {
	srv, _ := testServer(t)
	req, _ := http.NewRequest("GET", srv.URL+"/api/auth/status", nil)
	req.Host = "attaquant.example"
	r, _ := http.DefaultClient.Do(req)
	if r.StatusCode != 403 {
		t.Fatalf("hôte étranger accepté : %d", r.StatusCode)
	}
	r2, _ := http.Post(srv.URL+"/api/auth/login", "application/json", strings.NewReader(`{"password":"x"}`))
	if r2.StatusCode != 403 {
		t.Fatalf("POST sans en-tête X-XGrowth accepté : %d", r2.StatusCode)
	}
	r3, _ := http.Post(srv.URL+"/api/auth/logout", "application/json", strings.NewReader(`{}`))
	if r3.StatusCode != 403 {
		t.Fatalf("POST /api/auth/logout sans en-tête X-XGrowth accepté : %d", r3.StatusCode)
	}
}

func TestLogoutCSRFAndCookieAttributes(t *testing.T) {
	srv, store := testServer(t)
	code, err := EnsureSetupCode(store)
	if err != nil {
		t.Fatal(err)
	}
	jar := &cookieJar{}
	c := &http.Client{Jar: jar}
	if st, m := call(t, c, "POST", srv.URL+"/api/auth/setup", `{"code":"`+code+`","password":"motdepasse-solide"}`); st != 200 {
		t.Fatalf("installation refusée : %d %v", st, m)
	}

	// Sans X-XGrowth : 403, aucun Set-Cookie, session préservée.
	req, _ := http.NewRequest("POST", srv.URL+"/api/auth/logout", nil)
	req.Header.Set("X-Forwarded-Proto", "https")
	resp, err := c.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("POST /api/auth/logout sans X-XGrowth : statut %d, attendu 403", resp.StatusCode)
	}
	if len(resp.Cookies()) != 0 {
		t.Fatalf("POST /api/auth/logout refusé ne doit pas émettre de Set-Cookie : %+v", resp.Cookies())
	}
	if st, _ := call(t, c, "GET", srv.URL+"/api/state", ""); st != http.StatusOK {
		t.Fatalf("la session doit rester active après un logout refusé, statut %d", st)
	}

	// Avec X-XGrowth: 1, corps {} (comme le SPA) et HTTP vs HTTPS (X-Forwarded-Proto).
	for _, tc := range []struct {
		name   string
		body   string
		proto  string
		secure bool
	}{
		{"http-json-body", `{}`, "", false},
		{"https-empty-body", "", "https", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			client := &http.Client{Jar: &cookieJar{}}
			if st, _ := call(t, client, "POST", srv.URL+"/api/auth/login", `{"password":"motdepasse-solide"}`); st != http.StatusOK {
				t.Fatalf("connexion refusée : %d", st)
			}
			r, _ := http.NewRequest("POST", srv.URL+"/api/auth/logout", strings.NewReader(tc.body))
			r.Header.Set("X-XGrowth", "1")
			if tc.proto != "" {
				r.Header.Set("X-Forwarded-Proto", tc.proto)
			}
			res, err := client.Do(r)
			if err != nil {
				t.Fatal(err)
			}
			res.Body.Close()
			if res.StatusCode != http.StatusOK {
				t.Fatalf("logout : statut %d, attendu 200", res.StatusCode)
			}
			var cleared *http.Cookie
			for _, ck := range res.Cookies() {
				if ck.Name == sessionCookie {
					cleared = ck
				}
			}
			if cleared == nil {
				t.Fatal("cookie xg_session absent de la réponse logout")
			}
			if cleared.Value != "" || cleared.Path != "/" || cleared.MaxAge >= 0 || !cleared.HttpOnly || cleared.SameSite != http.SameSiteStrictMode {
				t.Errorf("attributs du cookie logout incorrects : %+v", cleared)
			}
			if cleared.Secure != tc.secure {
				t.Errorf("Secure=%v, attendu %v", cleared.Secure, tc.secure)
			}
			if st, _ := call(t, client, "GET", srv.URL+"/api/state", ""); st != http.StatusUnauthorized {
				t.Fatalf("la session doit être révoquée après logout, statut %d", st)
			}
		})
	}
}

// cookieJar minimal (évite net/http/cookiejar et ses règles de domaine sur 127.0.0.1).
type cookieJar struct{ cookies []*http.Cookie }

func (j *cookieJar) SetCookies(_ *url.URL, cs []*http.Cookie) {
	for _, c := range cs {
		kept := j.cookies[:0]
		for _, o := range j.cookies {
			if o.Name != c.Name {
				kept = append(kept, o)
			}
		}
		j.cookies = kept
		if c.MaxAge >= 0 && c.Value != "" {
			j.cookies = append(j.cookies, c)
		}
	}
}
func (j *cookieJar) Cookies(*url.URL) []*http.Cookie { return j.cookies }

func TestWatchSeenIsStoredServerSide(t *testing.T) {
	t.Setenv("XGROWTH_HOME", t.TempDir())
	store, err := OpenStore(homeDir())
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(buildHandler(NewStudio(store), ServeOptions{NoAuth: true}))
	defer srv.Close()
	if st, m := call(t, &http.Client{}, "POST", srv.URL+"/api/watch/seen", ""); st != 200 {
		t.Fatalf("%d %v", st, m)
	}
	if store.Snapshot().Settings.WatchSeenAt == nil {
		t.Fatal("la dernière visite de la veille doit être enregistrée côté serveur")
	}
	// un enregistrement des réglages ne doit pas l'effacer
	call(t, &http.Client{}, "POST", srv.URL+"/api/settings", `{"minGapMinutes":45}`)
	if store.Snapshot().Settings.WatchSeenAt == nil {
		t.Fatal("POST /api/settings ne doit pas effacer watchSeenAt")
	}
}

func TestStateOfEmptyStudioHasNoNullLists(t *testing.T) {
	t.Setenv("XGROWTH_HOME", t.TempDir())
	store, err := OpenStore(homeDir())
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(buildHandler(NewStudio(store), ServeOptions{NoAuth: true}))
	defer srv.Close()
	st, m := call(t, &http.Client{}, "GET", srv.URL+"/api/state", "")
	if st != 200 {
		t.Fatalf("%d", st)
	}
	data := m["data"].(map[string]any)
	for _, k := range []string{"accounts", "posts", "items", "learnings", "rules", "log", "calendar"} {
		if _, ok := data[k].([]any); !ok {
			t.Errorf("%s doit être une liste (même vide), reçu %#v", k, data[k])
		}
	}
}

// ---------------------------------------------------------------- gzip statique

func gzipGet(t *testing.T, method, url string, hdr map[string]string) *http.Response {
	t.Helper()
	req, _ := http.NewRequest(method, url, nil)
	for k, v := range hdr {
		req.Header.Set(k, v)
	}
	// Transport sans décompression automatique : on lit les octets réels.
	resp, err := (&http.Client{Transport: &http.Transport{DisableCompression: true}}).Do(req)
	if err != nil {
		t.Fatal(err)
	}
	return resp
}

func TestStaticGzip(t *testing.T) {
	t.Setenv("XGROWTH_HOME", t.TempDir())
	store, err := OpenStore(homeDir())
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(buildHandler(NewStudio(store), ServeOptions{NoAuth: true}))
	defer srv.Close()

	for _, name := range []string{"app.js", "app.css", "index.html"} {
		want, err := webFS.ReadFile("web/" + name)
		if err != nil {
			t.Fatal(err)
		}
		url := srv.URL + "/" + name

		resp := gzipGet(t, "GET", url, map[string]string{"Accept-Encoding": "gzip"})
		raw, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if resp.Header.Get("Content-Encoding") != "gzip" {
			t.Fatalf("%s : Content-Encoding = %q", name, resp.Header.Get("Content-Encoding"))
		}
		if !strings.Contains(resp.Header.Get("Vary"), "Accept-Encoding") {
			t.Fatalf("%s : Vary = %q", name, resp.Header.Get("Vary"))
		}
		if resp.Header.Get("Cache-Control") != "no-cache" {
			t.Fatalf("%s : Cache-Control = %q", name, resp.Header.Get("Cache-Control"))
		}
		zr, err := gzip.NewReader(bytes.NewReader(raw))
		if err != nil {
			t.Fatal(err)
		}
		got, err := io.ReadAll(zr)
		if err != nil || !bytes.Equal(got, want) {
			t.Fatalf("%s : corps décompressé différent du fichier embarqué (%v)", name, err)
		}
		if name == "app.js" && len(raw) >= len(want) {
			t.Fatalf("app.js n'est pas plus petit : %d >= %d", len(raw), len(want))
		}

		// sans l'en-tête : corps brut
		resp = gzipGet(t, "GET", url, nil)
		raw, _ = io.ReadAll(resp.Body)
		resp.Body.Close()
		if resp.Header.Get("Content-Encoding") != "" || !bytes.Equal(raw, want) {
			t.Fatalf("%s : sans Accept-Encoding le corps doit être brut", name)
		}
		if !strings.Contains(resp.Header.Get("Vary"), "Accept-Encoding") {
			t.Fatalf("%s : Vary absent sur la réponse brute", name)
		}

		// gzip refusé explicitement
		resp = gzipGet(t, "GET", url, map[string]string{"Accept-Encoding": "gzip;q=0, identity"})
		resp.Body.Close()
		if resp.Header.Get("Content-Encoding") != "" {
			t.Fatalf("%s : gzip;q=0 ne doit pas être compressé", name)
		}
	}

	// HEAD : pas de compression, pas de corps
	resp := gzipGet(t, "HEAD", srv.URL+"/app.js", map[string]string{"Accept-Encoding": "gzip"})
	resp.Body.Close()
	if resp.StatusCode != 200 || resp.Header.Get("Content-Encoding") != "" {
		t.Fatalf("HEAD : %d, Content-Encoding %q", resp.StatusCode, resp.Header.Get("Content-Encoding"))
	}

	// Range : inchangé (206, octets bruts)
	want, _ := webFS.ReadFile("web/app.js")
	resp = gzipGet(t, "GET", srv.URL+"/app.js", map[string]string{"Accept-Encoding": "gzip", "Range": "bytes=0-99"})
	part, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusPartialContent || resp.Header.Get("Content-Encoding") != "" || !bytes.Equal(part, want[:100]) {
		t.Fatalf("Range : %d, Content-Encoding %q, %d octets", resp.StatusCode, resp.Header.Get("Content-Encoding"), len(part))
	}

	// l'API JSON est compressée en gzip avec ETag faible et Cache-Control privé
	resp = gzipGet(t, "GET", srv.URL+"/api/state", map[string]string{"Accept-Encoding": "gzip", "X-XGrowth": "1"})
	raw, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || resp.Header.Get("Content-Encoding") != "gzip" {
		t.Fatalf("/api/state : %d, Content-Encoding %q", resp.StatusCode, resp.Header.Get("Content-Encoding"))
	}
	if !strings.Contains(resp.Header.Get("Vary"), "Accept-Encoding") {
		t.Fatalf("/api/state : Vary = %q", resp.Header.Get("Vary"))
	}
	if resp.Header.Get("Cache-Control") != "private, no-cache" {
		t.Fatalf("/api/state : Cache-Control = %q", resp.Header.Get("Cache-Control"))
	}
	if etag := resp.Header.Get("ETag"); !strings.HasPrefix(etag, `W/"`) {
		t.Fatalf("/api/state : ETag faible attendu, reçu %q", etag)
	}
	zr, err := gzip.NewReader(bytes.NewReader(raw))
	if err != nil {
		t.Fatalf("/api/state : flux gzip invalide : %v", err)
	}
	body, err := io.ReadAll(zr)
	_ = zr.Close()
	if err != nil || !json.Valid(body) {
		t.Fatalf("/api/state : JSON décompressé invalide (%v)", err)
	}
	if len(raw) >= len(body) {
		t.Fatalf("/api/state : gzip n'est pas plus petit (%d >= %d)", len(raw), len(body))
	}
}

// gunzip lit une réponse compressée.
func gunzip(t *testing.T, b []byte) []byte {
	t.Helper()
	zr, err := gzip.NewReader(bytes.NewReader(b))
	if err != nil {
		t.Fatal(err)
	}
	out, err := io.ReadAll(zr)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func readBody(t *testing.T, r *http.Response) []byte {
	t.Helper()
	defer r.Body.Close()
	b, err := io.ReadAll(r.Body)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// Les réponses JSON sont compressées sans rien changer d'autre : même contenu,
// politique de cache adaptée (ETag faible + private, no-cache sur /api/state et
// /api/stats ; no-store sur erreurs et POST), en-têtes de sécurité et Vary présents.
func TestAPIGzip(t *testing.T) {
	e := newEnv(t)
	addPublished(t, e, "10", 48*time.Hour, nil, nil)
	srv := httptest.NewServer(buildHandler(e.st, ServeOptions{NoAuth: true}))
	defer srv.Close()
	check := func(what string, r *http.Response, status int, encoding, vary string, conditional bool) {
		t.Helper()
		h := r.Header
		if r.StatusCode != status || h.Get("Content-Encoding") != encoding || strings.Join(h.Values("Vary"), "|") != vary {
			t.Errorf("%s : %d, Content-Encoding %q, Vary %q", what, r.StatusCode, h.Get("Content-Encoding"), h.Values("Vary"))
		}
		if conditional {
			if h.Get("Cache-Control") != "private, no-cache" || !strings.HasPrefix(h.Get("ETag"), `W/"`) || h.Get("Last-Modified") != "" {
				t.Errorf("%s : cache conditionnel attendu : %v", what, h)
			}
		} else if h.Get("Cache-Control") != "no-store" || h.Get("ETag") != "" || h.Get("Last-Modified") != "" {
			t.Errorf("%s : gardable par le navigateur : %v", what, h)
		}
		if !strings.HasPrefix(h.Get("Content-Security-Policy"), "default-src 'self'") || h.Get("X-Content-Type-Options") != "nosniff" ||
			h.Get("Referrer-Policy") != "same-origin" || h.Get("Permissions-Policy") == "" {
			t.Errorf("%s : en-têtes de sécurité : %v", what, h)
		}
	}
	const ae = "Accept-Encoding"
	for _, path := range []string{"/api/state", "/api/stats"} {
		r := gzipGet(t, "GET", srv.URL+path, map[string]string{ae: "gzip"})
		packed := readBody(t, r)
		check(path+" gzip", r, 200, "gzip", ae, true)
		body := gunzip(t, packed)
		if !json.Valid(body) || len(packed) >= len(body) {
			t.Errorf("%s : JSON valide %v, %d octets compressés pour %d", path, json.Valid(body), len(packed), len(body))
		}
		for _, enc := range []string{"", "gzip;q=0, identity"} {
			r := gzipGet(t, "GET", srv.URL+path, map[string]string{ae: enc})
			plain := readBody(t, r)
			check(path+" sans gzip", r, 200, "", ae, true)
			// l'heure de la réponse change d'un appel à l'autre, pas sa forme
			if path == "/api/stats" && !bytes.Equal(plain, body) || !json.Valid(plain) {
				t.Errorf("%s : contenu différent sans compression", path)
			}
		}
		r = gzipGet(t, "HEAD", srv.URL+path, map[string]string{ae: "gzip"})
		r.Body.Close()
		check(path+" HEAD", r, 200, "", ae, true)
	}
	r := gzipGet(t, "GET", srv.URL+"/api/stats?account=inconnu", map[string]string{ae: "gzip"})
	if !json.Valid(readBody(t, r)) {
		t.Error("erreur illisible")
	}
	check("erreur", r, 400, "", ae, false)
	req, _ := http.NewRequest("POST", srv.URL+"/api/watch/seen", nil)
	req.Header.Set("X-XGrowth", "1")
	req.Header.Set(ae, "gzip")
	r, err := http.DefaultTransport.RoundTrip(req)
	if err != nil {
		t.Fatal(err)
	}
	if !json.Valid(readBody(t, r)) {
		t.Error("réponse POST illisible")
	}
	check("POST", r, 200, "", "", false)
}

// brokenWriter : un navigateur parti avant la fin de la réponse.
type brokenWriter struct{ http.ResponseWriter }

func (brokenWriter) Write([]byte) (int, error) { return 0, errors.New("connexion fermée") }

// Un compresseur réutilisé ne mélange pas deux réponses et ne garde rien d'un
// envoi interrompu.
func TestGzipWritersAreReusedCleanly(t *testing.T) {
	h := gzipGET(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		reply(w, strings.Repeat(r.URL.Path, 5000), nil)
	}))
	get := func(w http.ResponseWriter, path string) {
		r := httptest.NewRequest("GET", path, nil)
		r.Header.Set("Accept-Encoding", "gzip")
		h.ServeHTTP(w, r)
	}
	var wg sync.WaitGroup
	for i := range 8 {
		wg.Go(func() {
			for j := range 20 {
				path := fmt.Sprintf("/api/%d/%d", i, j)
				get(brokenWriter{httptest.NewRecorder()}, "/api/interrompu")
				w := httptest.NewRecorder()
				get(w, path)
				zr, err := gzip.NewReader(w.Body)
				if err != nil {
					t.Error(err)
					return
				}
				body, err := io.ReadAll(zr)
				if err != nil || !strings.Contains(string(body), strings.Repeat(path, 5000)) || strings.Contains(string(body), "interrompu") {
					t.Errorf("%s : réponse mélangée ou incomplète (%v)", path, err)
				}
			}
		})
	}
	wg.Wait()

	// des demandes à la suite ne créent pas chacune leur compresseur
	created, orig := 0, gzipWriters.New
	defer func() { gzipWriters.New = orig }()
	gzipWriters.New = func() any { created++; return orig() }
	for range 50 {
		get(httptest.NewRecorder(), "/api/suite")
	}
	if created >= 50 {
		t.Errorf("%d compresseurs créés pour 50 réponses", created)
	}
}

func TestAcceptsGzip(t *testing.T) {
	for h, want := range map[string]bool{
		"": false, "gzip": true, "GZIP": true, "br, gzip;q=0.5": true, "deflate": false,
		"gzip;q=0": false, "gzip; q=0.0": false, "identity": false, "x-gzip": false,
	} {
		if got := acceptsGzip(h); got != want {
			t.Errorf("acceptsGzip(%q) = %v, attendu %v", h, got, want)
		}
	}
}

func TestETagMatches(t *testing.T) {
	etag := `W/"abcdef123456"`
	for hdr, want := range map[string]bool{
		"":                            false,
		`W/"abcdef123456"`:            true,
		`"abcdef123456"`:              true,
		`W/"other", W/"abcdef123456"`: true,
		`*`:                           true,
		`W/"other"`:                   false,
	} {
		if got := etagMatches(hdr, etag); got != want {
			t.Errorf("etagMatches(%q, %q) = %v, attendu %v", hdr, etag, got, want)
		}
	}
}

func TestAPIGzipAndETag(t *testing.T) {
	e := newEnv(t)
	srv := httptest.NewServer(buildHandler(e.st, ServeOptions{NoAuth: true}))
	defer srv.Close()

	for _, path := range []string{"/api/state", "/api/stats"} {
		// 1. Requête compressée
		r1 := gzipGet(t, "GET", srv.URL+path, map[string]string{"Accept-Encoding": "gzip"})
		gzBytes, _ := io.ReadAll(r1.Body)
		r1.Body.Close()
		if r1.StatusCode != http.StatusOK {
			t.Fatalf("%s : statut %d", path, r1.StatusCode)
		}
		if r1.Header.Get("Content-Encoding") != "gzip" {
			t.Fatalf("%s : Content-Encoding = %q", path, r1.Header.Get("Content-Encoding"))
		}
		if !strings.Contains(r1.Header.Get("Vary"), "Accept-Encoding") {
			t.Fatalf("%s : Vary = %q", path, r1.Header.Get("Vary"))
		}
		if r1.Header.Get("Cache-Control") != "private, no-cache" {
			t.Fatalf("%s : Cache-Control = %q", path, r1.Header.Get("Cache-Control"))
		}
		etag := r1.Header.Get("ETag")
		if !strings.HasPrefix(etag, `W/"`) || !strings.HasSuffix(etag, `"`) {
			t.Fatalf("%s : ETag faible attendu, reçu %q", path, etag)
		}
		zr, err := gzip.NewReader(bytes.NewReader(gzBytes))
		if err != nil {
			t.Fatalf("%s : gzip invalide : %v", path, err)
		}
		unzipped, err := io.ReadAll(zr)
		_ = zr.Close()
		if err != nil || !json.Valid(unzipped) {
			t.Fatalf("%s : JSON décompressé invalide (%v)", path, err)
		}

		// 2. Sans Accept-Encoding et avec gzip;q=0 -> JSON brut identique, même ETag
		for _, ae := range []string{"", "gzip;q=0, identity"} {
			hdr := map[string]string{}
			if ae != "" {
				hdr["Accept-Encoding"] = ae
			}
			rp := gzipGet(t, "GET", srv.URL+path, hdr)
			plain, _ := io.ReadAll(rp.Body)
			rp.Body.Close()
			if rp.StatusCode != http.StatusOK || rp.Header.Get("Content-Encoding") != "" {
				t.Fatalf("%s (AE=%q) : %d CE=%q", path, ae, rp.StatusCode, rp.Header.Get("Content-Encoding"))
			}
			if !strings.Contains(rp.Header.Get("Vary"), "Accept-Encoding") {
				t.Fatalf("%s (AE=%q) : Vary = %q", path, ae, rp.Header.Get("Vary"))
			}
			if !bytes.Equal(plain, unzipped) {
				t.Fatalf("%s (AE=%q) : corps brut différent du corps décompressé", path, ae)
			}
			if rp.Header.Get("ETag") != etag {
				t.Fatalf("%s (AE=%q) : ETag %q != %q", path, ae, rp.Header.Get("ETag"), etag)
			}
		}

		// 3. Revalidation If-None-Match -> 304 Not Modified, corps vide
		r304 := gzipGet(t, "GET", srv.URL+path, map[string]string{
			"Accept-Encoding": "gzip",
			"If-None-Match":   etag,
		})
		b304, _ := io.ReadAll(r304.Body)
		r304.Body.Close()
		if r304.StatusCode != http.StatusNotModified {
			t.Fatalf("%s : 304 attendu, reçu %d", path, r304.StatusCode)
		}
		if len(b304) != 0 {
			t.Fatalf("%s : 304 doit avoir un corps vide, reçu %d octets", path, len(b304))
		}
		if r304.Header.Get("Content-Encoding") != "" {
			t.Fatalf("%s : 304 ne doit pas porter Content-Encoding (%q)", path, r304.Header.Get("Content-Encoding"))
		}
		if r304.Header.Get("ETag") != etag {
			t.Fatalf("%s : 304 ETag = %q, attendu %q", path, r304.Header.Get("ETag"), etag)
		}

		// 4. Mutation du store -> 200 OK avec nouvel ETag
		if path == "/api/state" {
			if _, err := e.st.AddDraft("main", "nouveau brouillon", "", "", ""); err != nil {
				t.Fatal(err)
			}
		} else {
			pub := e.now.Add(-time.Hour)
			if err := e.st.store.Update(func(d *Data) error {
				d.Posts = append(d.Posts, &Post{
					ID: "p_stats_etag", Account: "main", Kind: "post", Text: "publié pour stats",
					Status: StatusPublished, PublishedAt: &pub, CreatedAt: pub, UpdatedAt: pub,
					Metrics: &Metrics{Views: 420, Likes: 12, EngagementRate: 3.5, UpdatedAt: e.now},
				})
				return nil
			}); err != nil {
				t.Fatal(err)
			}
		}
		r2 := gzipGet(t, "GET", srv.URL+path, map[string]string{
			"Accept-Encoding": "gzip",
			"If-None-Match":   etag,
		})
		b2, _ := io.ReadAll(r2.Body)
		r2.Body.Close()
		if r2.StatusCode != http.StatusOK {
			t.Fatalf("%s après mutation : 200 attendu, reçu %d", path, r2.StatusCode)
		}
		if r2.Header.Get("ETag") == etag || len(b2) == 0 {
			t.Fatalf("%s après mutation : nouvel ETag et corps non vide attendus (etag=%q, len=%d)", path, r2.Header.Get("ETag"), len(b2))
		}
	}

	// 5. Erreurs et POST restent en Cache-Control: no-store et non compressés
	rErr := gzipGet(t, "GET", srv.URL+"/api/stats?account=inconnu", map[string]string{"Accept-Encoding": "gzip"})
	_, _ = io.ReadAll(rErr.Body)
	rErr.Body.Close()
	if rErr.StatusCode != http.StatusBadRequest || rErr.Header.Get("Cache-Control") != "no-store" || rErr.Header.Get("Content-Encoding") != "" {
		t.Fatalf("erreur /api/stats : %d CC=%q CE=%q", rErr.StatusCode, rErr.Header.Get("Cache-Control"), rErr.Header.Get("Content-Encoding"))
	}

	reqPost, _ := http.NewRequest("POST", srv.URL+"/api/watch/seen", nil)
	reqPost.Header.Set("X-XGrowth", "1")
	reqPost.Header.Set("Accept-Encoding", "gzip")
	rPost, err := (&http.Client{Transport: &http.Transport{DisableCompression: true}}).Do(reqPost)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = io.ReadAll(rPost.Body)
	rPost.Body.Close()
	if rPost.StatusCode != http.StatusOK || rPost.Header.Get("Cache-Control") != "no-store" || rPost.Header.Get("Content-Encoding") != "" {
		t.Fatalf("POST /api/watch/seen : %d CC=%q CE=%q", rPost.StatusCode, rPost.Header.Get("Cache-Control"), rPost.Header.Get("Content-Encoding"))
	}

	// 6. Frontière d'authentification : 401 avant compression et ETag
	authSrv, _ := testServer(t)
	r401 := gzipGet(t, "GET", authSrv.URL+"/api/state", map[string]string{
		"Accept-Encoding": "gzip",
		"If-None-Match":   "*",
	})
	_, _ = io.ReadAll(r401.Body)
	r401.Body.Close()
	if r401.StatusCode != http.StatusUnauthorized || r401.Header.Get("Content-Encoding") != "" || r401.Header.Get("ETag") != "" {
		t.Fatalf("non authentifié : %d CE=%q ETag=%q", r401.StatusCode, r401.Header.Get("Content-Encoding"), r401.Header.Get("ETag"))
	}
}

func TestMediaFileCaching(t *testing.T) {
	e := newEnv(t)
	p := e.draft(t, "post avec image")
	imgData := pngBytes(t)
	updated, err := e.st.AttachMedia(p.ID, bytes.NewReader(imgData))
	if err != nil {
		t.Fatal(err)
	}
	mediaFile := updated.MediaFile
	srv := httptest.NewServer(buildHandler(e.st, ServeOptions{NoAuth: true}))
	defer srv.Close()

	baseURL := srv.URL + "/api/posts/" + p.ID + "/media-file"
	versionedURL := baseURL + "?v=" + url.QueryEscape(mediaFile)

	// 1. URL versionnée (?v=<mediaFile>) : cache immuable 1 an, ETag fort, Last-Modified, CSP, nosniff, pas de gzip
	r := gzipGet(t, "GET", versionedURL, map[string]string{"Accept-Encoding": "gzip"})
	body, _ := io.ReadAll(r.Body)
	r.Body.Close()
	if r.StatusCode != http.StatusOK || !bytes.Equal(body, imgData) {
		t.Fatalf("media versionné : %d, %d octets", r.StatusCode, len(body))
	}
	if got := r.Header.Get("Cache-Control"); got != "private, max-age=31536000, immutable" {
		t.Fatalf("Cache-Control versionné = %q", got)
	}
	wantETag := `"` + mediaFile + `"`
	if got := r.Header.Get("ETag"); got != wantETag {
		t.Fatalf("ETag = %q, attendu %q", got, wantETag)
	}
	lastMod := r.Header.Get("Last-Modified")
	if lastMod == "" {
		t.Fatal("Last-Modified absent")
	}
	if got := r.Header.Get("Content-Security-Policy"); got != "default-src 'none'; sandbox" {
		t.Fatalf("CSP = %q", got)
	}
	if got := r.Header.Get("X-Content-Type-Options"); got != "nosniff" {
		t.Fatalf("X-Content-Type-Options = %q", got)
	}
	if got := r.Header.Get("Content-Encoding"); got != "" {
		t.Fatalf("image ne doit pas être compressée : Content-Encoding = %q", got)
	}

	// 2. If-None-Match -> 304 Not Modified
	rINM := gzipGet(t, "GET", versionedURL, map[string]string{"If-None-Match": wantETag})
	bINM, _ := io.ReadAll(rINM.Body)
	rINM.Body.Close()
	if rINM.StatusCode != http.StatusNotModified || len(bINM) != 0 {
		t.Fatalf("If-None-Match : %d, %d octets", rINM.StatusCode, len(bINM))
	}

	// 3. If-Modified-Since -> 304 Not Modified
	rIMS := gzipGet(t, "GET", versionedURL, map[string]string{"If-Modified-Since": lastMod})
	bIMS, _ := io.ReadAll(rIMS.Body)
	rIMS.Body.Close()
	if rIMS.StatusCode != http.StatusNotModified || len(bIMS) != 0 {
		t.Fatalf("If-Modified-Since : %d, %d octets", rIMS.StatusCode, len(bIMS))
	}

	// 4. Range -> 206 Partial Content avec la tranche exacte
	rRange := gzipGet(t, "GET", versionedURL, map[string]string{"Range": "bytes=0-15"})
	bRange, _ := io.ReadAll(rRange.Body)
	rRange.Body.Close()
	if rRange.StatusCode != http.StatusPartialContent || !bytes.Equal(bRange, imgData[:16]) {
		t.Fatalf("Range : %d, %d octets", rRange.StatusCode, len(bRange))
	}

	// 5. Sans ?v= ou avec ?v= erroné : private, no-cache + revalidation 304 possible
	for _, u := range []string{baseURL, baseURL + "?v=autre.png"} {
		ru := gzipGet(t, "GET", u, nil)
		_, _ = io.ReadAll(ru.Body)
		ru.Body.Close()
		if ru.StatusCode != http.StatusOK || ru.Header.Get("Cache-Control") != "private, no-cache" {
			t.Fatalf("%s : %d CC=%q", u, ru.StatusCode, ru.Header.Get("Cache-Control"))
		}
		ru304 := gzipGet(t, "GET", u, map[string]string{"If-None-Match": wantETag})
		b304, _ := io.ReadAll(ru304.Body)
		ru304.Body.Close()
		if ru304.StatusCode != http.StatusNotModified || len(b304) != 0 {
			t.Fatalf("%s revalidation : %d, %d octets", u, ru304.StatusCode, len(b304))
		}
	}
}

func BenchmarkTransferState(b *testing.B) {
	s, _ := benchStudio(b)
	srv := httptest.NewServer(buildHandler(s, ServeOptions{NoAuth: true}))
	defer srv.Close()
	client := &http.Client{Transport: &http.Transport{DisableCompression: true}}

	// Récupère l'ETag initial
	req0, _ := http.NewRequest("GET", srv.URL+"/api/state", nil)
	r0, err := client.Do(req0)
	if err != nil {
		b.Fatal(err)
	}
	_, _ = io.ReadAll(r0.Body)
	r0.Body.Close()
	etag := r0.Header.Get("ETag")

	cases := []struct {
		name string
		hdr  map[string]string
		want int
	}{
		{"uncompressed", nil, http.StatusOK},
		{"gzip", map[string]string{"Accept-Encoding": "gzip"}, http.StatusOK},
		{"not_modified_304", map[string]string{"Accept-Encoding": "gzip", "If-None-Match": etag}, http.StatusNotModified},
	}
	for _, tc := range cases {
		b.Run(tc.name, func(b *testing.B) {
			var total int64
			for b.Loop() {
				req, _ := http.NewRequest("GET", srv.URL+"/api/state", nil)
				for k, v := range tc.hdr {
					req.Header.Set(k, v)
				}
				resp, err := client.Do(req)
				if err != nil {
					b.Fatal(err)
				}
				n, _ := io.Copy(io.Discard, resp.Body)
				resp.Body.Close()
				if resp.StatusCode != tc.want {
					b.Fatalf("statut %d, attendu %d", resp.StatusCode, tc.want)
				}
				total += n
			}
			b.ReportMetric(float64(total)/float64(b.N), "bytes/op")
		})
	}
}

func BenchmarkTransferMediaFile(b *testing.B) {
	s, _ := benchStudio(b)
	p, err := s.AddDraft("main", "post bench media", "", "", "")
	if err != nil {
		b.Fatal(err)
	}
	updated, err := s.AttachMedia(p.ID, bytes.NewReader(pngBytes(&testing.T{})))
	if err != nil {
		b.Fatal(err)
	}
	srv := httptest.NewServer(buildHandler(s, ServeOptions{NoAuth: true}))
	defer srv.Close()
	client := &http.Client{Transport: &http.Transport{DisableCompression: true}}
	u := srv.URL + "/api/posts/" + p.ID + "/media-file?v=" + url.QueryEscape(updated.MediaFile)
	etag := `"` + updated.MediaFile + `"`

	for _, tc := range []struct {
		name string
		hdr  map[string]string
		want int
	}{
		{"full_download", nil, http.StatusOK},
		{"not_modified_304", map[string]string{"If-None-Match": etag}, http.StatusNotModified},
	} {
		b.Run(tc.name, func(b *testing.B) {
			var total int64
			for b.Loop() {
				req, _ := http.NewRequest("GET", u, nil)
				for k, v := range tc.hdr {
					req.Header.Set(k, v)
				}
				resp, err := client.Do(req)
				if err != nil {
					b.Fatal(err)
				}
				n, _ := io.Copy(io.Discard, resp.Body)
				resp.Body.Close()
				if resp.StatusCode != tc.want {
					b.Fatalf("statut %d, attendu %d", resp.StatusCode, tc.want)
				}
				total += n
			}
			b.ReportMetric(float64(total)/float64(b.N), "bytes/op")
		})
	}
}

func TestAPIRejectsInvalidAIModelNames(t *testing.T) {
	srv, store := testServer(t)
	code, err := EnsureSetupCode(store)
	if err != nil {
		t.Fatal(err)
	}
	c := &http.Client{Jar: &cookieJar{}}
	if st, m := call(t, c, "POST", srv.URL+"/api/auth/setup", `{"code":"`+code+`","password":"motdepasse-solide"}`); st != 200 {
		t.Fatalf("setup refusé : %d %v", st, m)
	}

	marker := filepath.Join(t.TempDir(), "gemini-invoked")
	fakeCLI(t, "gemini", "printf '%s\n' \"$@\" >> "+marker+"\necho '{\"response\":\"{\\\"text\\\":\\\"ok\\\",\\\"rationale\\\":\\\"r\\\"}\"}'\n")
	// Pré-chauffe DetectProviders (qui lance `gemini --version` une fois) puis efface le marqueur.
	DetectProviders(true)
	_ = os.Remove(marker)

	invalidModels := []string{
		"--version",
		"--yolo",
		"gpt 5",
		"gemini\t--yolo",
		strings.Repeat("a", 129),
	}

	for _, bad := range invalidModels {
		badJSON, _ := json.Marshal(bad)

		if st, m := call(t, c, "POST", srv.URL+"/api/ai/test", `{"provider":"gemini","model":`+string(badJSON)+`}`); st != 400 || m["ok"] != false {
			t.Errorf("/api/ai/test(%q) : statut=%d body=%v, attendu 400 ok=false", bad, st, m)
		}
		if st, m := call(t, c, "POST", srv.URL+"/api/ai/select", `{"provider":"gemini","model":`+string(badJSON)+`}`); st != 400 || m["ok"] != false {
			t.Errorf("/api/ai/select(%q) : statut=%d body=%v, attendu 400 ok=false", bad, st, m)
		}
		if st, m := call(t, c, "POST", srv.URL+"/api/settings", `{"model":`+string(badJSON)+`}`); st != 400 || m["ok"] != false {
			t.Errorf("/api/settings(%q) : statut=%d body=%v, attendu 400 ok=false", bad, st, m)
		}
		if st, m := call(t, c, "POST", srv.URL+"/api/accounts", `{"name":"acc","backend":"dryrun","aiProvider":"gemini","aiModel":`+string(badJSON)+`}`); st != 400 || m["ok"] != false {
			t.Errorf("/api/accounts(%q) : statut=%d body=%v, attendu 400 ok=false", bad, st, m)
		}
	}

	if _, err := os.Stat(marker); err == nil {
		t.Fatal("le binaire gemini ne doit jamais être appelé pour un modèle invalide")
	}
	if got := store.Snapshot().Settings.Model; got != "" {
		t.Fatalf("un modèle invalide a été persisté dans les réglages : %q", got)
	}
	if store.Snapshot().Account("acc") != nil {
		t.Fatal("un compte avec aiModel invalide ne doit pas être persisté")
	}

	// Modèle invalide déjà présent dans data.json : /api/ai/test sans provider doit aussi le rejeter sans lancer la CLI.
	_ = store.Update(func(d *Data) error {
		d.Settings.AIProvider = "gemini"
		d.Settings.Model = "--version"
		return nil
	})
	if st, m := call(t, c, "POST", srv.URL+"/api/ai/test", `{}`); st != 400 || m["ok"] != false {
		t.Errorf("/api/ai/test avec modèle déjà stocké invalide : statut=%d body=%v", st, m)
	}
	if _, err := os.Stat(marker); err == nil {
		t.Fatal("le binaire gemini ne doit pas être appelé pour un modèle stocké invalide")
	}

	// Modèles valides (y compris chaîne vide pour le défaut du fournisseur).
	validModels := []string{
		"",
		"claude-sonnet-4-5",
		"gpt-5",
		"gemini-2.5-pro",
		"models/gemini-2.5-pro",
		"anthropic/claude-3.7-sonnet:thinking",
	}
	for _, good := range validModels {
		goodJSON, _ := json.Marshal(good)
		if st, m := call(t, c, "POST", srv.URL+"/api/ai/select", `{"provider":"gemini","model":`+string(goodJSON)+`}`); st != 200 || m["ok"] != true {
			t.Errorf("/api/ai/select(%q) : statut=%d body=%v", good, st, m)
		}
		if st, m := call(t, c, "POST", srv.URL+"/api/settings", `{"model":`+string(goodJSON)+`}`); st != 200 || m["ok"] != true {
			t.Errorf("/api/settings(%q) : statut=%d body=%v", good, st, m)
		}
		if st, m := call(t, c, "POST", srv.URL+"/api/accounts", `{"name":"acc","backend":"dryrun","aiProvider":"gemini","aiModel":`+string(goodJSON)+`}`); st != 200 || m["ok"] != true {
			t.Errorf("/api/accounts(%q) : statut=%d body=%v", good, st, m)
		}
	}

	if st, m := call(t, c, "POST", srv.URL+"/api/ai/test", `{"provider":"gemini","model":"models/gemini-2.5-pro"}`); st != 200 || m["ok"] != true {
		t.Fatalf("/api/ai/test avec modèle valide refusé : statut=%d body=%v", st, m)
	}
	args, err := os.ReadFile(marker)
	if err != nil || !strings.Contains(string(args), "models/gemini-2.5-pro") {
		t.Fatalf("le binaire gemini aurait dû être appelé avec models/gemini-2.5-pro, reçu : %q err=%v", string(args), err)
	}
}
