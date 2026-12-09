package main

import (
	"crypto/tls"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func newTestGate(t *testing.T) *authGate {
	t.Helper()
	t.Setenv("XGROWTH_HOME", t.TempDir())
	store, err := OpenStore(homeDir())
	if err != nil {
		t.Fatal(err)
	}
	return &authGate{store: store}
}

func reqFrom(remote, proto string) *http.Request {
	r := httptest.NewRequest("GET", "/api/state", nil)
	r.RemoteAddr = remote
	if proto != "" {
		r.Header.Set("X-Forwarded-Proto", proto)
	}
	return r
}

func TestValidPasswordRules(t *testing.T) {
	cases := []struct {
		name string
		pw   string
		ok   bool
	}{
		{"vide", "", false},
		{"9 caractères", "123456789", false},
		{"10 caractères", "1234567890", true},
		{"longue", strings.Repeat("a", 200), true},
		{"9 runes multi-octets", "ééééééééé", false},
		{"10 runes multi-octets", "éééééééééé", true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if err := validPassword(c.pw); (err == nil) != c.ok {
				t.Fatalf("validPassword(%q) err=%v, accepté attendu=%v", c.pw, err, c.ok)
			}
		})
	}
}

func TestAuthSetPasswordAndCheck(t *testing.T) {
	g := newTestGate(t)
	if !g.needsSetup() {
		t.Fatal("une instance neuve doit demander l'installation")
	}
	if err := SetPassword(g.store, "court"); err == nil {
		t.Fatal("un mot de passe trop court doit être refusé")
	}
	if err := SetPassword(g.store, "motdepasse-solide"); err != nil {
		t.Fatal(err)
	}
	if g.needsSetup() {
		t.Fatal("l'installation ne doit plus être demandée")
	}
	if !g.checkPassword("motdepasse-solide") {
		t.Fatal("le bon mot de passe doit être accepté")
	}
	if g.checkPassword("motdepasse-faux!") || g.checkPassword("") {
		t.Fatal("un mauvais mot de passe doit être refusé")
	}
	g.disable = true
	if g.needsSetup() {
		t.Fatal("needsSetup doit être faux en mode disable")
	}
}

func TestAuthHashPasswordDeterministic(t *testing.T) {
	salt := []byte("0123456789abcdef")
	a, err := hashPassword("secret-secret", salt, 1000)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := hashPassword("secret-secret", salt, 1000)
	c, _ := hashPassword("secret-secret", []byte("fedcba9876543210"), 1000)
	if a != b || a == c || len(a) != 64 {
		t.Fatalf("hash incohérent : %s %s %s", a, b, c)
	}
	if t1, t2 := randomToken(32), randomToken(32); t1 == t2 || len(t1) < 40 {
		t.Fatalf("jetons non aléatoires : %q %q", t1, t2)
	}
}

func TestAuthThrottle(t *testing.T) {
	now := time.Now()
	fails := func(n int, age time.Duration) []time.Time {
		out := make([]time.Time, n)
		for i := range out {
			out[i] = now.Add(-age)
		}
		return out
	}
	cases := []struct {
		name string
		in   []time.Time
		want bool
	}{
		{"aucun échec", nil, false},
		{"7 échecs récents", fails(7, time.Minute), false},
		{"8 échecs récents", fails(8, time.Minute), true},
		{"8 échecs vieux de 16 min", fails(8, 16*time.Minute), false},
		{"7 récents + 5 anciens", append(fails(7, time.Minute), fails(5, 20*time.Minute)...), false},
		{"8 récents + anciens", append(fails(8, time.Minute), fails(5, 20*time.Minute)...), true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			g := &authGate{failures: c.in}
			if got := g.throttled(); got != c.want {
				t.Fatalf("throttled=%v, attendu %v", got, c.want)
			}
		})
	}
	g := &authGate{failures: append(fails(3, time.Minute), fails(4, time.Hour)...)}
	g.throttled()
	if len(g.failures) != 3 {
		t.Fatalf("les échecs anciens doivent être purgés, reste %d", len(g.failures))
	}
}

func TestAuthIsHTTPSAndLoopback(t *testing.T) {
	tlsReq := reqFrom("203.0.113.9:1234", "")
	tlsReq.TLS = &tls.ConnectionState{}
	cases := []struct {
		name         string
		r            *http.Request
		https, local bool
	}{
		{"TLS direct", tlsReq, true, false},
		{"loopback v4 + proto https", reqFrom("127.0.0.1:5000", "https"), true, true},
		{"loopback v6 + proto https", reqFrom("[::1]:5000", "https"), true, true},
		{"loopback sans en-tête", reqFrom("127.0.0.1:5000", ""), false, true},
		{"loopback + proto http", reqFrom("127.0.0.1:5000", "http"), false, true},
		{"non-loopback + proto https", reqFrom("203.0.113.9:5000", "https"), false, false},
		{"réseau privé + proto https", reqFrom("192.168.1.10:5000", "https"), false, false},
		{"adresse invalide", reqFrom("n'importe quoi", "https"), false, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := fromLoopback(c.r); got != c.local {
				t.Errorf("fromLoopback=%v, attendu %v", got, c.local)
			}
			if got := isHTTPS(c.r); got != c.https {
				t.Errorf("isHTTPS=%v, attendu %v", got, c.https)
			}
		})
	}
}

func sessionCookieOf(t *testing.T, w *httptest.ResponseRecorder) *http.Cookie {
	t.Helper()
	for _, c := range w.Result().Cookies() {
		if c.Name == sessionCookie {
			return c
		}
	}
	t.Fatal("cookie de session absent")
	return nil
}

func TestAuthNewSessionCookieAndPurge(t *testing.T) {
	g := newTestGate(t)
	expired := Session{Hash: sha("vieux-jeton"), Expires: time.Now().Add(-time.Hour)}
	live := Session{Hash: sha("jeton-vivant"), Expires: time.Now().Add(time.Hour)}
	_ = g.store.Update(func(d *Data) error {
		d.Auth.Sessions = []Session{expired, live}
		return nil
	})

	for _, secure := range []bool{false, true} {
		w := httptest.NewRecorder()
		proto := ""
		if secure {
			proto = "https"
		}
		if err := g.newSession(w, reqFrom("127.0.0.1:1", proto)); err != nil {
			t.Fatal(err)
		}
		c := sessionCookieOf(t, w)
		if !c.HttpOnly || c.SameSite != http.SameSiteStrictMode || c.Path != "/" {
			t.Errorf("attributs du cookie incorrects : %+v", c)
		}
		if c.Secure != secure {
			t.Errorf("Secure=%v, attendu %v", c.Secure, secure)
		}
		if c.MaxAge != int(sessionTTL.Seconds()) || c.Value == "" {
			t.Errorf("MaxAge/valeur incorrects : %+v", c)
		}
	}

	var hashes []string
	g.store.View(func(d *Data) {
		for _, s := range d.Auth.Sessions {
			hashes = append(hashes, s.Hash)
		}
	})
	for _, h := range hashes {
		if h == expired.Hash {
			t.Fatal("la session expirée doit être purgée")
		}
	}
	if len(hashes) != 3 {
		t.Fatalf("attendu 1 session vivante + 2 nouvelles, obtenu %d", len(hashes))
	}
}

func TestAuthSessionAuthenticated(t *testing.T) {
	g := newTestGate(t)
	w := httptest.NewRecorder()
	if err := g.newSession(w, reqFrom("127.0.0.1:1", "")); err != nil {
		t.Fatal(err)
	}
	tok := sessionCookieOf(t, w).Value

	withCookie := func(v string) *http.Request {
		r := reqFrom("127.0.0.1:1", "")
		r.AddCookie(&http.Cookie{Name: sessionCookie, Value: v})
		return r
	}
	if !g.authenticated(withCookie(tok)) {
		t.Fatal("une session valide doit être acceptée")
	}
	if g.authenticated(withCookie("inconnu")) {
		t.Fatal("un jeton inconnu doit être refusé")
	}
	if g.authenticated(withCookie("")) {
		t.Fatal("un cookie vide doit être refusé")
	}
	if g.authenticated(reqFrom("127.0.0.1:1", "")) {
		t.Fatal("l'absence de cookie doit être refusée")
	}

	_ = g.store.Update(func(d *Data) error {
		d.Auth.Sessions = []Session{{Hash: sha(tok), Expires: time.Now().Add(-time.Second)}}
		return nil
	})
	if g.authenticated(withCookie(tok)) {
		t.Fatal("une session expirée doit être refusée")
	}

	g.disable = true
	if !g.authenticated(reqFrom("127.0.0.1:1", "")) {
		t.Fatal("le mode disable doit tout accepter")
	}
}

func TestAuthWrapRequiresSession(t *testing.T) {
	g := newTestGate(t)
	h := g.wrap(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(200) }))
	for path, want := range map[string]int{"/api/state": 401, "/api/auth/status": 200, "/index.html": 200} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("GET", path, nil))
		if w.Code != want {
			t.Errorf("%s : statut %d, attendu %d", path, w.Code, want)
		}
	}
	g.disable = true
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("GET", "/api/state", nil))
	if w.Code != 200 {
		t.Errorf("mode disable : statut %d", w.Code)
	}
}
