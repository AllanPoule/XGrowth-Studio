package main

import (
	"crypto/tls"
	"encoding/json"
	"fmt"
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
	const ipA = "198.51.100.10"
	const ipB = "203.0.113.20"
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
			var m map[string][]time.Time
			if c.in != nil {
				m = map[string][]time.Time{ipA: c.in}
			}
			g := &authGate{failures: m}
			if got := g.throttled(ipA); got != c.want {
				t.Fatalf("throttled=%v, attendu %v", got, c.want)
			}
		})
	}

	t.Run("isolation par IP", func(t *testing.T) {
		g := &authGate{failures: map[string][]time.Time{
			ipA: fails(8, time.Minute),
		}}
		if !g.throttled(ipA) {
			t.Fatal("ipA doit être bloquée après 8 échecs")
		}
		if g.throttled(ipB) {
			t.Fatal("ipB ne doit pas être bloquée par les échecs d'ipA")
		}
		g.clearFailures(ipA)
		if g.throttled(ipA) {
			t.Fatal("ipA ne doit plus être bloquée après clearFailures")
		}
		if _, ok := g.failures[ipA]; ok {
			t.Fatal("la clé ipA doit être supprimée après clearFailures")
		}
	})

	t.Run("purge des échecs expirés et suppression des clés vides", func(t *testing.T) {
		g := &authGate{failures: map[string][]time.Time{
			ipA: append(fails(3, time.Minute), fails(4, time.Hour)...),
			ipB: fails(5, time.Hour),
		}}
		g.throttled(ipA)
		if len(g.failures[ipA]) != 3 {
			t.Fatalf("les échecs anciens doivent être purgés, reste %d", len(g.failures[ipA]))
		}
		g.throttled(ipB)
		if _, ok := g.failures[ipB]; ok {
			t.Fatal("une clé sans échec récent doit être supprimée de la map")
		}
	})

	t.Run("borne mémoire évince d'abord les entrées expirées", func(t *testing.T) {
		m := make(map[string][]time.Time, throttleMaxIPs)
		for i := 0; i < throttleMaxIPs; i++ {
			ip := fmt.Sprintf("198.51.%d.%d", i/256, i%256)
			if i%2 == 0 {
				m[ip] = []time.Time{now.Add(-20 * time.Minute)}
			} else {
				m[ip] = []time.Time{now.Add(-time.Minute)}
			}
		}
		g := &authGate{failures: m}
		g.recordFailure(ipB, now)
		if len(g.failures) > throttleMaxIPs {
			t.Fatalf("taille de la map %d > %d", len(g.failures), throttleMaxIPs)
		}
		if len(g.failures) != throttleMaxIPs/2+1 {
			t.Fatalf("attendu %d entrées actives + 1 nouvelle, obtenu %d", throttleMaxIPs/2, len(g.failures))
		}
		if len(g.failures[ipB]) != 1 {
			t.Fatal("la nouvelle IP doit être enregistrée")
		}
	})

	t.Run("borne mémoire évince la plus ancienne entrée active", func(t *testing.T) {
		m := make(map[string][]time.Time, throttleMaxIPs)
		oldestIP := "198.51.0.0"
		for i := 0; i < throttleMaxIPs; i++ {
			ip := fmt.Sprintf("198.51.%d.%d", i/256, i%256)
			// i==0 est la plus ancienne (la plus éloignée de now), toutes dans la fenêtre de 15 min.
			m[ip] = []time.Time{now.Add(-time.Duration(throttleMaxIPs-i) * time.Millisecond)}
		}
		g := &authGate{failures: m}
		g.recordFailure(ipB, now)
		if len(g.failures) != throttleMaxIPs {
			t.Fatalf("taille de la map %d, attendu %d", len(g.failures), throttleMaxIPs)
		}
		if _, ok := g.failures[oldestIP]; ok {
			t.Fatalf("l'entrée la plus ancienne (%s) doit être évincée", oldestIP)
		}
		if len(g.failures[ipB]) != 1 {
			t.Fatal("la nouvelle IP doit être enregistrée")
		}
	})
}

func TestClientIP(t *testing.T) {
	req := func(remote string, xff ...string) *http.Request {
		r := httptest.NewRequest("POST", "/api/auth/login", nil)
		r.RemoteAddr = remote
		for _, v := range xff {
			r.Header.Add("X-Forwarded-For", v)
		}
		return r
	}
	cases := []struct {
		name string
		r    *http.Request
		want string
	}{
		{"IPv4 direct", req("203.0.113.9:1234"), "203.0.113.9"},
		{"IPv6 direct", req("[2001:db8::1]:1234"), "2001:db8::1"},
		{"IPv4 mappée IPv6 normalisée", req("[::ffff:203.0.113.9]:1234"), "203.0.113.9"},
		{"loopback v4 + XFF simple", req("127.0.0.1:5000", "198.51.100.10"), "198.51.100.10"},
		{"loopback v6 + XFF simple", req("[::1]:5000", "198.51.100.10"), "198.51.100.10"},
		{"loopback + XFF multi-sauts prend le plus à droite", req("127.0.0.1:5000", "192.0.2.1, 198.51.100.10"), "198.51.100.10"},
		{"loopback + plusieurs en-têtes XFF", req("127.0.0.1:5000", "192.0.2.1", "203.0.113.20"), "203.0.113.20"},
		{"loopback + XFF IPv4 mappée IPv6", req("127.0.0.1:5000", "::ffff:198.51.100.10"), "198.51.100.10"},
		{"loopback + XFF invalide à droite ignore la gauche", req("127.0.0.1:5000", "192.0.2.1, pas-une-ip"), "127.0.0.1"},
		{"loopback sans XFF", req("127.0.0.1:5000"), "127.0.0.1"},
		{"non-loopback ignore XFF forgé", req("203.0.113.9:5000", "198.51.100.10"), "203.0.113.9"},
		{"réseau privé non-loopback ignore XFF forgé", req("192.168.1.10:5000", "198.51.100.10"), "192.168.1.10"},
		{"RemoteAddr invalide", req("n'importe quoi", "198.51.100.10"), "unknown"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := clientIP(c.r); got != c.want {
				t.Errorf("clientIP=%q, attendu %q", got, c.want)
			}
		})
	}
}

func TestAuthRoutesPerIPThrottle(t *testing.T) {
	g := newTestGate(t)
	if err := SetPassword(g.store, "motdepasse-solide"); err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	decode := func(w http.ResponseWriter, r *http.Request) (map[string]any, bool) {
		body := map[string]any{}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return nil, false
		}
		return body, true
	}
	g.routes(mux, decode)

	// Pré-remplir 7 échecs pour 198.51.100.10 et envoyer un 8e échec HTTP réel.
	now := time.Now()
	for i := 0; i < 7; i++ {
		g.recordFailure("198.51.100.10", now.Add(-time.Minute))
	}
	postLogin := func(xff, pw string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("POST", "/api/auth/login", strings.NewReader(fmt.Sprintf(`{"password":%q}`, pw)))
		r.RemoteAddr = "127.0.0.1:5000"
		if xff != "" {
			r.Header.Set("X-Forwarded-For", xff)
		}
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r)
		return w
	}

	// 8e échec pour 198.51.100.10
	w := postLogin("198.51.100.10", "mauvais-motdepasse")
	if !strings.Contains(w.Body.String(), "mot de passe incorrect") {
		t.Fatalf("8e échec attendu 'mot de passe incorrect', obtenu: %s", w.Body.String())
	}

	// 9e tentative depuis 198.51.100.10 (même avec le bon mot de passe) doit être bloquée.
	w = postLogin("198.51.100.10", "motdepasse-solide")
	if !strings.Contains(w.Body.String(), "trop d'essais, réessayez dans 15 minutes") {
		t.Fatalf("198.51.100.10 doit être bloquée, obtenu: %s", w.Body.String())
	}

	// Une autre IP (203.0.113.20) avec des échecs < 8 puis connexion valide doit réussir et purger son compteur.
	g.recordFailure("203.0.113.20", now.Add(-time.Minute))
	w = postLogin("203.0.113.20", "motdepasse-solide")
	if !strings.Contains(w.Body.String(), `"ok":true`) {
		t.Fatalf("203.0.113.20 doit pouvoir se connecter, obtenu: %s", w.Body.String())
	}
	g.mu.Lock()
	_, exists := g.failures["203.0.113.20"]
	g.mu.Unlock()
	if exists {
		t.Fatal("le compteur d'échecs de 203.0.113.20 doit être effacé après une connexion réussie")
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
