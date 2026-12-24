package main

import (
	"bytes"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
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
	const ipA, ipB = "198.51.100.10", "203.0.113.20"
	cases := []struct {
		name string
		in   []time.Time
		want bool
	}{
		{"aucun échec", nil, false},
		{"7 échecs récents", fails(7, time.Minute), false},
		{"8 échecs récents", fails(8, time.Minute), true},
		{"8 échecs vieux de 16 min", fails(8, 16*time.Minute), false},
		{"5 anciens + 7 récents", append(fails(5, 20*time.Minute), fails(7, time.Minute)...), false},
		{"anciens + 8 récents", append(fails(5, 20*time.Minute), fails(8, time.Minute)...), true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			g := &authGate{attempts: map[string][]time.Time{ipA: c.in}}
			if got := !g.reserve(ipA); got != c.want {
				t.Fatalf("bloqué=%v, attendu %v", got, c.want)
			}
		})
	}

	t.Run("purge, isolation par adresse et effacement", func(t *testing.T) {
		g := &authGate{attempts: map[string][]time.Time{
			ipA: append(fails(4, time.Hour), fails(3, time.Minute)...),
			ipB: fails(8, time.Minute),
		}}
		if !g.reserve(ipA) || len(g.attempts[ipA]) != 4 {
			t.Fatalf("attendu 3 essais récents + 1, reste %d", len(g.attempts[ipA]))
		}
		if g.reserve(ipB) || len(g.attempts[ipB]) != 8 {
			t.Fatal("une adresse bloquée ne doit ni passer ni prolonger son blocage")
		}
		g.clearAttempts(ipB)
		if len(g.attempts[ipA]) != 4 || !g.reserve(ipB) || !g.reserve(ipA) {
			t.Fatal("effacer une adresse la débloque, sans toucher aux autres")
		}
	})

	full := func(age func(i int) time.Duration) *authGate {
		m := make(map[string][]time.Time, throttleMaxIPs)
		for i := range throttleMaxIPs {
			m[fmt.Sprintf("10.0.%d.%d", i/256, i%256)] = []time.Time{now.Add(-age(i))}
		}
		return &authGate{attempts: m}
	}

	t.Run("table pleine : les adresses expirées partent d'abord", func(t *testing.T) {
		g := full(func(i int) time.Duration {
			if i%2 == 0 {
				return 20 * time.Minute
			}
			return time.Minute
		})
		g.reserve(ipB)
		if len(g.attempts) != throttleMaxIPs/2+1 || len(g.attempts[ipB]) != 1 {
			t.Fatalf("taille %d après éviction", len(g.attempts))
		}
	})

	t.Run("table pleine : sinon la plus ancienne part", func(t *testing.T) {
		g := full(func(i int) time.Duration { return time.Duration(throttleMaxIPs-i) * time.Millisecond })
		g.reserve(ipB)
		if _, ok := g.attempts["10.0.0.0"]; ok {
			t.Fatal("l'adresse la plus ancienne doit être évincée")
		}
		if len(g.attempts) != throttleMaxIPs || len(g.attempts[ipB]) != 1 {
			t.Fatalf("taille %d après éviction", len(g.attempts))
		}
	})

	t.Run("table pleine : une adresse connue n'évince personne", func(t *testing.T) {
		g := full(func(int) time.Duration { return time.Minute })
		g.reserve("10.0.0.1")
		if len(g.attempts) != throttleMaxIPs {
			t.Fatalf("taille %d, attendu %d", len(g.attempts), throttleMaxIPs)
		}
	})
}

// Contrôle et ajout doivent être indivisibles : sur de nombreuses salves, jamais
// plus de 8 essais acceptés.
func TestAuthReserveConcurrent(t *testing.T) {
	for range 200 {
		g := &authGate{}
		var allowed atomic.Int32
		simultaneously(40, func() {
			if g.reserve("198.51.100.10") {
				allowed.Add(1)
			}
		})
		if n := allowed.Load(); n != throttleLimit {
			t.Fatalf("%d essais acceptés, attendu %d", n, throttleLimit)
		}
	}
}

// simultaneously lance n appels de f libérés au même instant et les attend.
func simultaneously(n int, f func()) {
	start := make(chan struct{})
	var wg sync.WaitGroup
	for range n {
		wg.Go(func() {
			<-start
			f()
		})
	}
	close(start)
	wg.Wait()
}

func TestClientIP(t *testing.T) {
	cases := []struct {
		name   string
		remote string
		xff    []string
		want   string
	}{
		{"IPv4 direct", "203.0.113.9:1234", nil, "203.0.113.9"},
		{"IPv6 direct", "[2001:db8::1]:1234", nil, "2001:db8::1"},
		{"IPv6 avec zone", "[fe80::1%eth0]:1234", nil, "fe80::1"},
		{"IPv6 avec zone via proxy", "127.0.0.1:5000", []string{"fe80::1%eth1"}, "fe80::1"},
		{"IPv6 non canonique", "127.0.0.1:5000", []string{"2001:0DB8:0:0:0:0:0:1"}, "2001:db8::1"},
		{"IPv4 mappée en IPv6", "[::ffff:203.0.113.9]:1234", nil, "203.0.113.9"},
		{"proxy IPv4", "127.0.0.1:5000", []string{"198.51.100.10"}, "198.51.100.10"},
		{"proxy IPv6", "[::1]:5000", []string{"198.51.100.10"}, "198.51.100.10"},
		{"plusieurs sauts : le plus à droite", "127.0.0.1:5000", []string{"192.0.2.1, 198.51.100.10"}, "198.51.100.10"},
		{"plusieurs en-têtes : le dernier", "127.0.0.1:5000", []string{"192.0.2.1", "203.0.113.20"}, "203.0.113.20"},
		{"dernière entrée invalide : la gauche est ignorée", "127.0.0.1:5000", []string{"192.0.2.1, pas-une-ip"}, "127.0.0.1"},
		{"proxy sans en-tête", "127.0.0.1:5000", nil, "127.0.0.1"},
		{"client direct : en-tête forgé ignoré", "203.0.113.9:5000", []string{"198.51.100.10"}, "203.0.113.9"},
		{"réseau privé : en-tête forgé ignoré", "192.168.1.10:5000", []string{"198.51.100.10"}, "192.168.1.10"},
		{"adresse illisible", "n'importe quoi", []string{"198.51.100.10"}, "unknown"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			r := reqFrom(c.remote, "")
			for _, v := range c.xff {
				r.Header.Add("X-Forwarded-For", v)
			}
			if got := clientIP(r); got != c.want {
				t.Errorf("clientIP=%q, attendu %q", got, c.want)
			}
		})
	}
}

// authPoster sert les vraies routes /api/auth/* et renvoie le corps des réponses
// à une requête venue d'un client direct.
func authPoster(g *authGate) func(path, ip string, body map[string]string) string {
	mux := http.NewServeMux()
	g.routes(mux, func(w http.ResponseWriter, r *http.Request) (map[string]any, bool) {
		body := map[string]any{}
		return body, json.NewDecoder(r.Body).Decode(&body) == nil
	})
	return func(path, ip string, body map[string]string) string {
		b, _ := json.Marshal(body)
		r := httptest.NewRequest("POST", path, bytes.NewReader(b))
		r.RemoteAddr = ip + ":5000"
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r)
		return w.Body.String()
	}
}

const tooMany = "trop d'essais"

func TestAuthLoginConcurrentAttempts(t *testing.T) {
	g := newTestGate(t)
	if err := SetPassword(g.store, "motdepasse-solide"); err != nil {
		t.Fatal(err)
	}
	post := authPoster(g)
	var evaluated, blocked atomic.Int32
	simultaneously(40, func() {
		out := post("/api/auth/login", "198.51.100.10", map[string]string{"password": "mauvais-motdepasse"})
		switch {
		case strings.Contains(out, "mot de passe incorrect"):
			evaluated.Add(1)
		case strings.Contains(out, tooMany):
			blocked.Add(1)
		}
	})
	if evaluated.Load() != 8 || blocked.Load() != 32 {
		t.Fatalf("évalués=%d bloqués=%d, attendu 8 et 32", evaluated.Load(), blocked.Load())
	}
	good := map[string]string{"password": "motdepasse-solide"}
	if out := post("/api/auth/login", "198.51.100.10", good); !strings.Contains(out, tooMany) {
		t.Fatalf("l'adresse bloquée doit le rester, même avec le bon mot de passe : %s", out)
	}
	if out := post("/api/auth/login", "203.0.113.20", good); !strings.Contains(out, `"ok":true`) {
		t.Fatalf("une autre adresse doit pouvoir se connecter : %s", out)
	}
}

func TestAuthLoginSuccessClearsAttempts(t *testing.T) {
	g := newTestGate(t)
	if err := SetPassword(g.store, "motdepasse-solide"); err != nil {
		t.Fatal(err)
	}
	const ip = "203.0.113.20"
	for range 7 {
		g.reserve(ip)
	}
	out := authPoster(g)("/api/auth/login", ip, map[string]string{"password": "motdepasse-solide"})
	if !strings.Contains(out, `"ok":true`) || len(g.attempts[ip]) != 0 {
		t.Fatalf("la réussite doit effacer le compteur (%d) : %s", len(g.attempts[ip]), out)
	}
}

func TestAuthSetupThrottle(t *testing.T) {
	const ip = "198.51.100.10"
	setup := func(t *testing.T, used int) (*authGate, string, func(code, pw string) string) {
		g := newTestGate(t)
		code, err := EnsureSetupCode(g.store)
		if err != nil {
			t.Fatal(err)
		}
		for range used {
			g.reserve(ip)
		}
		post := authPoster(g)
		return g, code, func(code, pw string) string {
			return post("/api/auth/setup", ip, map[string]string{"code": code, "password": pw})
		}
	}

	t.Run("limite atteinte : refus, même avec le bon code", func(t *testing.T) {
		g, code, post := setup(t, 8)
		if out := post(code, "motdepasse-solide"); !strings.Contains(out, tooMany) || !g.needsSetup() {
			t.Fatalf("installation non bloquée : %s", out)
		}
	})

	t.Run("un mauvais code est compté", func(t *testing.T) {
		g, _, post := setup(t, 7)
		if out := post("FAUX0-CODE0", "motdepasse-solide"); !strings.Contains(out, "code d'installation incorrect") {
			t.Fatalf("réponse inattendue : %s", out)
		}
		if g.reserve(ip) {
			t.Fatal("le 8e essai raté doit bloquer l'adresse")
		}
	})

	t.Run("bon code, mot de passe trop court : rien n'est compté", func(t *testing.T) {
		g, code, post := setup(t, 7)
		if out := post(code, "court"); !strings.Contains(out, "au moins 10 caractères") {
			t.Fatalf("réponse inattendue : %s", out)
		}
		if len(g.attempts[ip]) != 0 {
			t.Fatalf("%d essais encore comptés", len(g.attempts[ip]))
		}
		if out := post(code, "motdepasse-solide"); !strings.Contains(out, `"ok":true`) {
			t.Fatalf("installation refusée : %s", out)
		}
	})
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
