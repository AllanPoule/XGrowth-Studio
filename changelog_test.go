package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"
)

// setChangelog pose une source sans contrôle, comme un data.json plus ancien.
func setChangelog(t *testing.T, e *env, value string) {
	t.Helper()
	if err := e.st.store.Update(func(d *Data) error {
		d.Account("main").Sources.Changelog = value
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

// saveWays : les deux façons d'enregistrer la source d'un compte.
func saveWays(e *env) map[string]func(changelog, method string) error {
	return map[string]func(string, string) error{
		"SaveAccount": func(changelog, method string) error {
			a := e.st.store.Snapshot().Account("main")
			a.Voice, a.Sources.Changelog, a.Sources.Method = "voix "+method, changelog, method
			return e.st.SaveAccount(a)
		},
		"SaveSources": func(changelog, method string) error {
			src := e.st.store.Snapshot().Account("main").Sources
			src.Changelog, src.Method = changelog, method
			_, err := e.st.SaveSources("main", src, nil)
			return err
		},
	}
}

// useChangelogClient remplace le client des relevés le temps du test.
func useChangelogClient(t *testing.T, lookup ipLookupFunc, dial dialContextFunc) {
	t.Helper()
	old := changelogHTTPClient
	changelogHTTPClient = newChangelogHTTPClient(lookup, dial)
	t.Cleanup(func() {
		changelogHTTPClient.CloseIdleConnections()
		changelogHTTPClient = old
	})
}

func lookupAlways(ips ...string) ipLookupFunc {
	return func(context.Context, string, string) ([]netip.Addr, error) {
		var out []netip.Addr
		for _, ip := range ips {
			out = append(out, netip.MustParseAddr(ip))
		}
		return out, nil
	}
}

// ---------------------------------------------------------------- ancienne source

func TestSavedChangelogNeverBlocksOtherSettings(t *testing.T) {
	var hits atomic.Int32
	local := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { hits.Add(1) }))
	defer local.Close()
	dir := t.TempDir()

	cases := []struct {
		name, saved, dir string
	}{
		{"chemin local, sans dossier autorisé", filepath.Join(dir, "CHANGELOG.md"), ""},
		{"chemin dans le dossier, fichier absent", filepath.Join(dir, "absent.md"), dir},
		{"chemin hors du dossier", "/dev/null", dir},
		{"adresse locale", local.URL + "/changelog", ""},
		{"adresse privée", "http://10.0.0.5/changelog", ""},
		{"identifiants dans l'URL", "https://user:pass@example.com/changelog", ""},
	}
	for _, tc := range cases {
		for _, way := range []string{"SaveAccount", "SaveSources"} {
			t.Run(tc.name+"/"+way, func(t *testing.T) {
				e := newEnv(t)
				if err := e.st.SetChangelogDir(tc.dir); err != nil {
					t.Fatal(err)
				}
				save := saveWays(e)[way]
				// une valeur ancienne peut porter des espaces : la comparaison les ignore
				setChangelog(t, e, " "+tc.saved+" ")

				if err := save(tc.saved, "m1"); err != nil {
					t.Fatalf("source inchangée, autre réglage refusé : %v", err)
				}
				if a := e.st.store.Snapshot().Account("main"); a.Sources.Method != "m1" || a.Sources.Changelog != tc.saved {
					t.Fatalf("réglages non enregistrés : %+v", a.Sources)
				}
				if err := save("http://192.168.1.9/autre", "m2"); err == nil {
					t.Fatal("une autre adresse privée doit être refusée")
				}
				if a := e.st.store.Snapshot().Account("main"); a.Sources.Method != "m1" || a.Sources.Changelog != tc.saved {
					t.Fatalf("un refus ne doit rien enregistrer : %+v", a.Sources)
				}

				// le relevé contrôle toujours, forcé ou non
				for _, force := range []bool{true, false} {
					r := e.st.PollSources(context.Background(), "main", force)
					if len(r) != 1 || r[0].Error == "" {
						t.Fatalf("relevé (force=%v) d'une ancienne source refusée : %+v", force, r)
					}
				}

				if err := save("https://changelog.example.com/c", "m3"); err != nil {
					t.Fatalf("une adresse publique doit être acceptée : %v", err)
				}
				if err := save(tc.saved, "m4"); err == nil {
					t.Fatal("revenir à l'ancienne valeur refusée doit être refusé")
				}
				setChangelog(t, e, tc.saved)
				if err := save("", "m5"); err != nil {
					t.Fatalf("vider la source doit être accepté : %v", err)
				}
			})
		}
	}
	if hits.Load() != 0 {
		t.Fatalf("le serveur local a reçu %d requêtes", hits.Load())
	}
}

func TestNewAccountChangelogIsChecked(t *testing.T) {
	e := newEnv(t)
	for _, c := range []string{"http://10.0.0.5/changelog", "/dev/null"} {
		err := e.st.SaveAccount(&Account{Name: "neuf", Backend: "dryrun", Sources: SourceSettings{Changelog: c}})
		if err == nil || e.st.store.Snapshot().Account("neuf") != nil {
			t.Fatalf("nouveau compte accepté avec %q : %v", c, err)
		}
	}
}

func TestRepeatedSourceErrorIsLoggedOnce(t *testing.T) {
	e := newEnv(t)
	count := func() (n int) {
		for _, l := range e.st.store.Snapshot().Log {
			if strings.HasPrefix(l.Message, "sources de @") {
				n++
			}
		}
		return n
	}
	poll := func(want string) {
		t.Helper()
		if r := e.st.PollSources(context.Background(), "", false); len(r) != 1 || !strings.Contains(r[0].Error, want) {
			t.Fatalf("relevé : %+v, attendu %q", r, want)
		}
	}
	setChangelog(t, e, "http://10.0.0.5/changelog")
	for range 3 {
		poll(errChangelogAddr.Error())
	}
	if n := count(); n != 1 {
		t.Fatalf("%d lignes de journal pour la même erreur, attendu 1", n)
	}
	setChangelog(t, e, "https://user:pass@example.com/c")
	poll(errChangelogUserinfo.Error())
	if n := count(); n != 2 {
		t.Fatalf("%d lignes de journal après changement d'erreur, attendu 2", n)
	}
}

// ---------------------------------------------------------------- dossier autorisé

func TestSetChangelogDirKeepsAwayFromStudioData(t *testing.T) {
	base := t.TempDir()
	home := filepath.Join(base, "parent", "donnees")
	store, err := OpenStore(home)
	if err != nil {
		t.Fatal(err)
	}
	st := NewStudio(store)
	inside, good, link := filepath.Join(home, "backups"), filepath.Join(base, "changelogs"), filepath.Join(base, "lien")
	for _, d := range []string{inside, good, filepath.Join(base, "parent", "donnees-autres")} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(home, link); err != nil {
		t.Fatal(err)
	}
	for _, dir := range []string{"/", base, filepath.Dir(home), home, inside, link} {
		if err := st.SetChangelogDir(good); err != nil || st.changelogDir == "" {
			t.Fatalf("dossier séparé refusé : %v", err)
		}
		if err := st.SetChangelogDir(dir); err == nil {
			t.Errorf("dossier accepté : %s", dir)
		}
		if st.changelogDir != "" {
			t.Errorf("après un refus, les fichiers locaux doivent être désactivés : %s", dir)
		}
	}
	// un voisin au nom proche n'est pas le dossier de données
	if err := st.SetChangelogDir(filepath.Join(base, "parent", "donnees-autres")); err != nil {
		t.Errorf("dossier voisin refusé : %v", err)
	}
}

func TestLocalChangelogThroughSymlinks(t *testing.T) {
	e := newEnv(t)
	base := t.TempDir()
	realDir, link := filepath.Join(base, "reel"), filepath.Join(base, "lien")
	if err := os.Mkdir(realDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(realDir, "CHANGELOG.md"), []byte("v1\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	for name, target := range map[string]string{
		filepath.Join(base, "lien"):           realDir,
		filepath.Join(realDir, "relatif.md"):  "CHANGELOG.md",
		filepath.Join(realDir, "absolu.md"):   filepath.Join(realDir, "CHANGELOG.md"),
		filepath.Join(base, "reel-voisin.md"): filepath.Join(realDir, "CHANGELOG.md"),
	} {
		if err := os.Symlink(target, name); err != nil {
			t.Fatal(err)
		}
	}
	if err := e.st.SetChangelogDir(link); err != nil {
		t.Fatal(err)
	}
	// le dossier est donné par un lien : le chemin du compte passe par ce lien ou par le vrai dossier
	for _, p := range []string{filepath.Join(link, "CHANGELOG.md"), filepath.Join(realDir, "CHANGELOG.md"), filepath.Join(link, "relatif.md")} {
		if text, err := fetchChangelog(context.Background(), p, e.st.changelogDir); err != nil || text != "v1\n" {
			t.Errorf("%s : %q %v", p, text, err)
		}
	}
	for _, p := range []string{filepath.Join(realDir, "absolu.md"), filepath.Join(base, "reel-voisin.md")} {
		if _, err := fetchChangelog(context.Background(), p, e.st.changelogDir); err == nil {
			t.Errorf("accepté : %s", p)
		}
	}
}

func TestLocalChangelogErrorsHidePaths(t *testing.T) {
	e := newEnv(t)
	dir := filepath.Join(t.TempDir(), "changelogs")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := e.st.SetChangelogDir(dir); err != nil {
		t.Fatal(err)
	}
	f := filepath.Join(dir, "CHANGELOG.md")
	setChangelog(t, e, f)
	check := func(when string) {
		t.Helper()
		r := e.st.PollSources(context.Background(), "main", true)
		if len(r) != 1 || r[0].Error != "changelog : "+errChangelogFile.Error() {
			t.Fatalf("%s : %+v", when, r)
		}
	}
	check("fichier absent")
	if err := os.Remove(dir); err != nil {
		t.Fatal(err)
	}
	check("dossier supprimé après le démarrage")
	if err := e.st.SetChangelogDir(dir); err == nil || strings.Contains(err.Error(), dir) {
		t.Fatalf("message de démarrage : %v", err)
	}
}

func TestLocalChangelogNamedPipeDoesNotBlock(t *testing.T) {
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	pipe := filepath.Join(dir, "tube")
	if err := syscall.Mkfifo(pipe, 0o600); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- validateChangelog(pipe, dir) }()
	select {
	case err := <-done:
		if !errors.Is(err, errChangelogRegular) {
			t.Fatalf("tube nommé : %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("l'ouverture d'un tube nommé bloque")
	}
}

// ---------------------------------------------------------------- adresses

func TestCheckChangelogIPSpecialRanges(t *testing.T) {
	for _, raw := range []string{
		"2002:7f00:1::1", "2001:0:4136:e378:8000:63bf:80ff:fffe", "2001:2::1", "2001:20::1",
		"::127.0.0.1", "::ffff:0:127.0.0.1", "::ffff:100.64.0.1",
		"64:ff9b::a00:5", "64:ff9b:1::1", "100::1", "100:0:0:1::1",
		"fec0::1", "3fff::1", "5f00::1", "2001:db8::1", "2606:2800::1%eth0",
		"192.0.0.1", "192.0.2.1", "192.88.99.1", "198.18.0.1", "198.19.255.254",
		"198.51.100.1", "203.0.113.1", "240.0.0.1", "168.63.129.16",
	} {
		if err := checkChangelogIP(netip.MustParseAddr(raw)); !errors.Is(err, errChangelogAddr) {
			t.Errorf("%s : %v", raw, err)
		}
	}
	if err := checkChangelogIP(netip.Addr{}); err == nil {
		t.Error("adresse invalide acceptée")
	}
	for _, raw := range []string{"2a00:1450:4007:80e::200e", "2001:4860:4860::8888", "192.0.1.1", "198.20.0.1"} {
		if err := checkChangelogIP(netip.MustParseAddr(raw)); err != nil {
			t.Errorf("adresse publique refusée (%s) : %v", raw, err)
		}
	}
}

// Le connecteur laisse passer toute adresse : seules les gardes du code refusent.
func TestChangelogRedirectsWithPermissiveDialer(t *testing.T) {
	var hits, hops atomic.Int32
	local := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { hits.Add(1) }))
	defer local.Close()
	var location string
	redirector := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hops.Add(1)
		http.Redirect(w, r, location, http.StatusFound)
	}))
	defer redirector.Close()
	useChangelogClient(t, func(_ context.Context, _, host string) ([]netip.Addr, error) {
		if host == "interne.example.com" {
			return []netip.Addr{netip.MustParseAddr("127.0.0.1")}, nil
		}
		return []netip.Addr{netip.MustParseAddr("93.184.216.34")}, nil
	}, func(ctx context.Context, network, address string) (net.Conn, error) {
		if address == "93.184.216.34:80" {
			address = redirector.Listener.Addr().String()
		}
		return (&net.Dialer{}).DialContext(ctx, network, address)
	})
	_, port, _ := net.SplitHostPort(local.Listener.Addr().String())

	for _, tc := range []struct {
		location string
		want     error
		hops     int32
	}{
		{local.URL + "/x", errChangelogAddr, 1},
		{"//127.0.0.1:" + port + "/x", errChangelogAddr, 1},
		{"http://localhost:" + port, errChangelogAddr, 1},
		{"http://[::ffff:127.0.0.1]:" + port, errChangelogAddr, 1},
		{"http://interne.example.com:" + port, errChangelogAddr, 1},
		{"http://user:pass@a.example.com/", errChangelogUserinfo, 1},
		{"file:///etc/hostname", errChangelogForm, 1},
		{"http://a.example.com/boucle", errChangelogRedirects, maxChangelogRedirects},
	} {
		location = tc.location
		hops.Store(0)
		_, err := fetchChangelog(context.Background(), "http://a.example.com/", "")
		if !errors.Is(err, tc.want) || hops.Load() != tc.hops {
			t.Errorf("%s : %v après %d requêtes, attendu %v après %d", tc.location, err, hops.Load(), tc.want, tc.hops)
		}
	}
	if hits.Load() != 0 {
		t.Fatalf("le serveur local a reçu %d requêtes", hits.Load())
	}
}

// La connexion contrôle elle-même l'adresse, sans compter sur les autres gardes.
func TestChangelogDialChecksLiteralHosts(t *testing.T) {
	dial := safeChangelogDialContext(lookupAlways("93.184.216.34"), func(_ context.Context, _, address string) (net.Conn, error) {
		t.Errorf("connexion vers %s", address)
		return nil, errors.New("inattendu")
	})
	for _, address := range []string{"127.0.0.1:80", "[::1]:80", "localhost:80"} {
		if _, err := dial(context.Background(), "tcp", address); !errors.Is(err, errChangelogAddr) {
			t.Errorf("%s : %v", address, err)
		}
	}
	req := httptest.NewRequest("GET", "http://127.0.0.1/", nil)
	if changelogCheckRedirect(req, nil) == nil {
		t.Error("la redirection doit être contrôlée avant toute connexion")
	}
}

func TestChangelogClientIgnoresSystemProxy(t *testing.T) {
	if http.DefaultTransport.(*http.Transport).Proxy == nil {
		t.Fatal("le transport par défaut n'a plus de proxy : ce test ne prouve plus rien")
	}
	if changelogHTTPClient.Transport.(*http.Transport).Proxy != nil {
		t.Fatal("le client des changelogs ne doit pas passer par un proxy")
	}
}

func TestChangelogDialLeavesTimeForNextAddress(t *testing.T) {
	var tried []string
	dial := safeChangelogDialContext(lookupAlways("2606:2800::1", "2606:2800::2", "93.184.216.34"), func(ctx context.Context, _, address string) (net.Conn, error) {
		tried = append(tried, address)
		if limit, ok := ctx.Deadline(); !ok || time.Until(limit) > changelogDialTimeout {
			t.Errorf("%s : pas de délai propre à cette adresse", address)
		}
		if address != "93.184.216.34:80" {
			return nil, context.DeadlineExceeded
		}
		c1, c2 := net.Pipe()
		_ = c2.Close()
		return c1, nil
	})
	conn, err := dial(context.Background(), "tcp", "a.example.com:80")
	if err != nil {
		t.Fatalf("la dernière adresse répond : %v (essais %v)", err, tried)
	}
	_ = conn.Close()
	if total := changelogHTTPClient.Timeout; 3*changelogDialTimeout > total {
		t.Errorf("trois adresses à %s dépassent le délai total de %s", changelogDialTimeout, total)
	}
}

func TestChangelogURLErrorsAreFixedMessages(t *testing.T) {
	const loc = "http://prive.example.com/c?token=JETON"
	refused := func(context.Context, string, string) (net.Conn, error) {
		return nil, errors.New("dial tcp 93.184.216.34:80: refused")
	}
	for _, tc := range []struct {
		name   string
		lookup ipLookupFunc
		dial   dialContextFunc
		want   error
	}{
		{"adresse privée", lookupAlways("10.1.2.3"), nil, errChangelogAddr},
		{"aucune adresse", lookupAlways(), nil, errChangelogDNS},
		{"nom inconnu", func(context.Context, string, string) ([]netip.Addr, error) {
			return nil, &net.DNSError{Err: "no such host", Name: "prive.example.com", IsNotFound: true}
		}, nil, errChangelogDNS},
		{"connexion refusée", lookupAlways("93.184.216.34"), refused, errChangelogConn},
		{"délai", lookupAlways("93.184.216.34"), func(context.Context, string, string) (net.Conn, error) {
			return nil, context.DeadlineExceeded
		}, errChangelogTimeout},
	} {
		t.Run(tc.name, func(t *testing.T) {
			useChangelogClient(t, tc.lookup, tc.dial)
			if _, err := fetchChangelog(context.Background(), loc, ""); err != tc.want {
				t.Fatalf("erreur %v, attendu %v", err, tc.want)
			}
		})
	}
}

// ---------------------------------------------------------------- démarrage

// startMain lance main() dans le binaire de test, comme la vraie commande.
func startMain(t *testing.T, home, changelogDir string, args ...string) (*exec.Cmd, *bytes.Buffer, *bytes.Buffer) {
	t.Helper()
	cmd := exec.Command(os.Args[0], args...)
	cmd.Env = append(os.Environ(), runMainEnv+"=1", "XGROWTH_HOME="+home, "XGROWTH_CHANGELOG_DIR="+changelogDir)
	var out, errOut bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errOut
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	return cmd, &out, &errOut
}

func TestMainUsesChangelogDir(t *testing.T) {
	home, dir := t.TempDir(), t.TempDir()
	f := filepath.Join(dir, "CHANGELOG.md")
	if err := os.WriteFile(f, []byte("v1\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name, env string
		flags     []string
		ok        bool
	}{
		{"sans dossier", "", nil, false},
		{"option", "", []string{"--changelog-dir", dir}, true},
		{"variable", dir, nil, true},
		{"l'option l'emporte", t.TempDir(), []string{"--changelog-dir", dir}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cmd, out, errOut := startMain(t, home, tc.env, append([]string{"account", "add", tc.name, "--changelog", f}, tc.flags...)...)
			if err := cmd.Wait(); (err == nil) != tc.ok {
				t.Fatalf("sortie %v : %s %s", err, out, errOut)
			}
		})
	}
}

func TestMainStartsWithoutChangelogDir(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "absent")
	const warning = "changelogs locaux désactivés"

	cmd, out, errOut := startMain(t, t.TempDir(), missing, "account", "list")
	if err := cmd.Wait(); err != nil || !strings.Contains(out.String(), `"ok":true`) {
		t.Fatalf("account list : %v %s %s", err, out, errOut)
	}
	if !strings.Contains(errOut.String(), warning) || strings.Contains(errOut.String(), missing) {
		t.Fatalf("avertissement attendu, sans chemin : %s", errOut)
	}

	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := l.Addr().String()
	_ = l.Close()
	cmd, _, errOut = startMain(t, t.TempDir(), missing, "serve", "--addr", addr, "--no-auth", "--no-scheduler")
	exited := make(chan error, 1)
	go func() { exited <- cmd.Wait() }()
	answered := false
	for deadline := time.Now().Add(20 * time.Second); !answered && time.Now().Before(deadline); {
		if resp, err := http.Get(fmt.Sprintf("http://%s/api/sources", addr)); err == nil {
			_ = resp.Body.Close()
			answered = resp.StatusCode == http.StatusOK
		}
		select {
		case err := <-exited:
			t.Fatalf("le studio s'est arrêté : %v %s", err, errOut)
		case <-time.After(50 * time.Millisecond):
		}
	}
	_ = cmd.Process.Signal(syscall.SIGTERM)
	select {
	case <-exited:
	case <-time.After(20 * time.Second):
		_ = cmd.Process.Kill()
		<-exited
		t.Error("le studio ne s'est pas arrêté")
	}
	if !answered || !strings.Contains(errOut.String(), warning) {
		t.Fatalf("studio démarré : %v ; sortie d'erreur : %s", answered, errOut)
	}
}
