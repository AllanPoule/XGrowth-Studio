package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"
)

func TestRemoteChangelog304AndConditionalHeaders(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()

	var mu sync.Mutex
	etag := `"cl-v1"`
	lastMod := "Wed, 18 Nov 2026 07:00:00 GMT"
	body := "# Changelog\n- 1.0 : initial\n"
	var reqCount int
	var lastIfNoneMatch, lastIfModSince string
	var bodyBytesSent int64

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		reqCount++
		lastIfNoneMatch = r.Header.Get("If-None-Match")
		lastIfModSince = r.Header.Get("If-Modified-Since")
		w.Header().Set("ETag", etag)
		w.Header().Set("Last-Modified", lastMod)
		if lastIfNoneMatch == etag || lastIfModSince == lastMod {
			w.WriteHeader(http.StatusNotModified)
			return
		}
		n, _ := fmt.Fprint(w, body)
		bodyBytesSent += int64(n)
	}))
	defer srv.Close()

	useChangelogClient(t, lookupAlways("93.184.216.34"), func(ctx context.Context, network, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, network, srv.Listener.Addr().String())
	})

	const loc = "http://changelog.example.com/CHANGELOG.md"
	if _, err := e.st.SaveSources("main", SourceSettings{Changelog: loc}, nil); err != nil {
		t.Fatal(err)
	}

	// 1. Premier relevé : référence sans en-têtes conditionnels.
	r := e.st.PollSources(ctx, "main", false)
	if len(r) != 1 || r[0].Error != "" || !r[0].Baseline || r[0].Changelog != 0 {
		t.Fatalf("référence attendue : %+v", r)
	}
	mu.Lock()
	if reqCount != 1 || lastIfNoneMatch != "" || lastIfModSince != "" {
		t.Fatalf("premier relevé doit être inconditionnel : req=%d inm=%q ims=%q", reqCount, lastIfNoneMatch, lastIfModSince)
	}
	bodyBytesSent = 0
	mu.Unlock()

	st := e.st.sourceStatesSnapshot().get("main")
	if st.ChangelogSource != loc || st.ChangelogETag != etag || st.ChangelogLastModified != lastMod || st.ChangelogBodyHash == "" {
		t.Fatalf("validateurs non enregistrés : %+v", st)
	}
	firstAt := st.ChangelogAt

	// 2. Deuxième relevé inchangé : doit envoyer If-None-Match et If-Modified-Since, recevoir 304 (0 octet) et avancer ChangelogAt.
	e.now = e.now.Add(61 * time.Minute)
	r = e.st.PollSources(ctx, "main", false)
	if len(r) != 1 || r[0].Error != "" || r[0].Baseline || r[0].Changelog != 0 {
		t.Fatalf("relevé 304 inattendu : %+v", r)
	}
	mu.Lock()
	if reqCount != 2 || lastIfNoneMatch != etag || lastIfModSince != lastMod || bodyBytesSent != 0 {
		t.Fatalf("régression : If-None-Match/If-Modified-Since attendus et 0 octet transféré : req=%d inm=%q ims=%q bytes=%d", reqCount, lastIfNoneMatch, lastIfModSince, bodyBytesSent)
	}
	mu.Unlock()

	st = e.st.sourceStatesSnapshot().get("main")
	if !st.ChangelogAt.After(firstAt) {
		t.Fatalf("ChangelogAt doit avancer sur 304 : avant=%v après=%v", firstAt, st.ChangelogAt)
	}
	if st.ChangelogETag != etag || st.ChangelogLastModified != lastMod {
		t.Fatalf("validateurs perdus après 304 : %+v", st)
	}

	// 3. Avant l'intervalle suivant, PollSources(force=false) ne doit pas recontacter le serveur.
	e.now = e.now.Add(10 * time.Minute)
	_ = e.st.PollSources(ctx, "main", false)
	mu.Lock()
	if reqCount != 2 {
		t.Fatalf("requête inattendue avant l'intervalle : req=%d", reqCount)
	}
	// 4. Mise à jour côté serveur : nouvel ETag et nouvelle ligne.
	etag = `"cl-v2"`
	lastMod = "Wed, 18 Nov 2026 09:00:00 GMT"
	body = "# Changelog\n- 1.1 : conditionnel\n- 1.0 : initial\n"
	mu.Unlock()

	e.now = e.now.Add(60 * time.Minute)
	r = e.st.PollSources(ctx, "main", false)
	if len(r) != 1 || r[0].Error != "" || r[0].Changelog != 1 {
		t.Fatalf("nouvelle entrée attendue : %+v", r)
	}
	st = e.st.sourceStatesSnapshot().get("main")
	if st.ChangelogETag != `"cl-v2"` || st.ChangelogLastModified != "Wed, 18 Nov 2026 09:00:00 GMT" {
		t.Fatalf("nouveaux validateurs non enregistrés : %+v", st)
	}
	if b, _ := os.ReadFile(e.st.store.path); strings.Contains(string(b), "changelogETag") || strings.Contains(string(b), "changelogBodyHash") {
		t.Fatal("data.json ne doit pas contenir l'état des sources")
	}
}

func TestGitHubStars304AndConditionalHeaders(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()

	var mu sync.Mutex
	etag := `"stars-v1"`
	repos := []map[string]any{{
		"id": 1, "full_name": "acme/ancien", "html_url": "https://github.com/acme/ancien",
		"description": "déjà là", "stargazers_count": 10, "language": "Go", "owner": map[string]string{"login": "acme"},
	}}
	var reqCount int
	var lastIfNoneMatch string
	var bodyBytesSent int64

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		reqCount++
		lastIfNoneMatch = r.Header.Get("If-None-Match")
		w.Header().Set("ETag", etag)
		if lastIfNoneMatch == etag {
			w.WriteHeader(http.StatusNotModified)
			return
		}
		b, _ := json.Marshal(repos)
		n, _ := w.Write(b)
		bodyBytesSent += int64(n)
	}))
	defer srv.Close()

	old := githubAPI
	githubAPI = srv.URL
	t.Cleanup(func() { githubAPI = old })

	if _, err := e.st.SaveSources("main", SourceSettings{GitHubUser: "allan"}, nil); err != nil {
		t.Fatal(err)
	}

	// 1. Référence sans If-None-Match.
	r := e.st.PollSources(ctx, "main", false)
	if len(r) != 1 || r[0].Error != "" || !r[0].Baseline || r[0].Stars != 0 {
		t.Fatalf("référence attendue : %+v", r)
	}
	mu.Lock()
	if reqCount != 1 || lastIfNoneMatch != "" {
		t.Fatalf("premier relevé étoiles doit être inconditionnel : req=%d inm=%q", reqCount, lastIfNoneMatch)
	}
	bodyBytesSent = 0
	mu.Unlock()

	st := e.st.sourceStatesSnapshot().get("main")
	if st.StarsUser != "allan" || st.StarsETag != etag {
		t.Fatalf("état étoiles non enregistré : %+v", st)
	}
	firstAt := st.StarsAt

	// 2. Deuxième relevé : doit envoyer If-None-Match, recevoir 304 (0 octet) et avancer StarsAt.
	e.now = e.now.Add(61 * time.Minute)
	r = e.st.PollSources(ctx, "main", false)
	if len(r) != 1 || r[0].Error != "" || r[0].Baseline || r[0].Stars != 0 {
		t.Fatalf("relevé 304 étoiles inattendu : %+v", r)
	}
	mu.Lock()
	if reqCount != 2 || lastIfNoneMatch != etag || bodyBytesSent != 0 {
		t.Fatalf("régression : If-None-Match attendu et 0 octet transféré : req=%d inm=%q bytes=%d", reqCount, lastIfNoneMatch, bodyBytesSent)
	}
	mu.Unlock()

	st = e.st.sourceStatesSnapshot().get("main")
	if !st.StarsAt.After(firstAt) || st.StarsETag != etag {
		t.Fatalf("StarsAt doit avancer et StarsETag rester conservé : avant=%v après=%+v", firstAt, st)
	}

	// 3. Avant l'intervalle suivant, pas d'appel réseau.
	e.now = e.now.Add(15 * time.Minute)
	_ = e.st.PollSources(ctx, "main", false)
	mu.Lock()
	if reqCount != 2 {
		t.Fatalf("appel inattendu avant l'intervalle : req=%d", reqCount)
	}
	// 4. Nouveau dépôt étoilé.
	etag = `"stars-v2"`
	repos = append([]map[string]any{{
		"id": 2, "full_name": "acme/nouveau", "html_url": "https://github.com/acme/nouveau",
		"description": "neuf", "stargazers_count": 42, "language": "Go", "owner": map[string]string{"login": "acme"},
	}}, repos...)
	mu.Unlock()

	e.now = e.now.Add(60 * time.Minute)
	r = e.st.PollSources(ctx, "main", false)
	if len(r) != 1 || r[0].Error != "" || r[0].Stars != 1 {
		t.Fatalf("nouveau dépôt attendu : %+v", r)
	}
	st = e.st.sourceStatesSnapshot().get("main")
	if st.StarsETag != `"stars-v2"` {
		t.Fatalf("nouvel ETag étoiles non enregistré : %+v", st)
	}
}

func TestRemoteChangelog200BodyHashShortCircuit(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()

	const body = "# Changelog\n- 1.0 : stable\n"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		// Serveur sans ETag ni Last-Modified, renvoie toujours 200 OK.
		_, _ = fmt.Fprint(w, body)
	}))
	defer srv.Close()

	useChangelogClient(t, lookupAlways("93.184.216.34"), func(ctx context.Context, network, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, network, srv.Listener.Addr().String())
	})

	const loc = "http://noetag.example.com/CHANGELOG.md"
	if _, err := e.st.SaveSources("main", SourceSettings{Changelog: loc}, nil); err != nil {
		t.Fatal(err)
	}
	if r := e.st.PollSources(ctx, "main", true); len(r) != 1 || !r[0].Baseline {
		t.Fatalf("référence attendue : %+v", r)
	}

	// Vide ChangelogSeen pour prouver que le court-circuit repose sur ChangelogBodyHash
	// et saute bien le découpage et le hachage par ligne.
	if err := e.st.updateSources("main", func(_ *Data, st *SourceState) {
		st.ChangelogSeen = nil
	}); err != nil {
		t.Fatal(err)
	}
	beforeAt := e.st.sourceStatesSnapshot().get("main").ChangelogAt
	e.now = e.now.Add(61 * time.Minute)
	r := e.st.PollSources(ctx, "main", false)
	if len(r) != 1 || r[0].Error != "" || r[0].Changelog != 0 {
		t.Fatalf("corps identique doit court-circuiter sans créer d'item : %+v", r)
	}
	st := e.st.sourceStatesSnapshot().get("main")
	if !st.ChangelogAt.After(beforeAt) {
		t.Fatalf("ChangelogAt doit avancer après court-circuit BodyHash")
	}
	if len(st.ChangelogSeen) != 0 {
		t.Fatalf("le hachage ligne par ligne aurait dû être sauté, ChangelogSeen=%v", st.ChangelogSeen)
	}
}

func TestLocalChangelogModTimeSizeAndBodyHashShortCircuit(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()

	dir := t.TempDir()
	path := filepath.Join(dir, "CHANGELOG.md")
	content := []byte("# Changelog\n- 1.0 : base\n")
	if err := os.WriteFile(path, content, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := e.st.SetChangelogDir(dir); err != nil {
		t.Fatal(err)
	}
	if _, err := e.st.SaveSources("main", SourceSettings{Changelog: path}, nil); err != nil {
		t.Fatal(err)
	}

	// 1. Premier relevé : référence et enregistrement des métadonnées locales.
	if r := e.st.PollSources(ctx, "main", true); len(r) != 1 || r[0].Error != "" || !r[0].Baseline {
		t.Fatalf("référence attendue : %+v", r)
	}
	st := e.st.sourceStatesSnapshot().get("main")
	if st.ChangelogSource != path || st.ChangelogModTime.IsZero() || st.ChangelogSize != int64(len(content)) || st.ChangelogBodyHash == "" {
		t.Fatalf("métadonnées locales manquantes : %+v", st)
	}

	// 2. Vérifie directement que fetchChangelogConditional renvoie NotModified sans lire le corps.
	res, err := fetchChangelogConditional(ctx, path, e.st.changelogDir, changelogFetchOpts{
		ModTime: st.ChangelogModTime,
		Size:    st.ChangelogSize,
	})
	if err != nil || !res.NotModified || len(res.Body) != 0 {
		t.Fatalf("court-circuit local attendu : res=%+v err=%v", res, err)
	}

	// 3. Régression PollSources : vide ChangelogSeen pour prouver que le relevé local inchangé court-circuite.
	if err := e.st.updateSources("main", func(_ *Data, x *SourceState) {
		x.ChangelogSeen = nil
	}); err != nil {
		t.Fatal(err)
	}
	firstAt := st.ChangelogAt
	e.now = e.now.Add(61 * time.Minute)
	r := e.st.PollSources(ctx, "main", false)
	if len(r) != 1 || r[0].Error != "" || r[0].Changelog != 0 {
		t.Fatalf("relevé local inchangé : %+v", r)
	}
	st = e.st.sourceStatesSnapshot().get("main")
	if !st.ChangelogAt.After(firstAt) || len(st.ChangelogSeen) != 0 {
		t.Fatalf("relevé local inchangé doit avancer ChangelogAt sans relire : %+v", st)
	}

	// 4. Réécriture avec les mêmes octets mais un nouveau ModTime : court-circuit via ChangelogBodyHash.
	newMod := st.ChangelogModTime.Add(2 * time.Second)
	if err := os.Chtimes(path, newMod, newMod); err != nil {
		t.Fatal(err)
	}
	e.now = e.now.Add(61 * time.Minute)
	r = e.st.PollSources(ctx, "main", false)
	if len(r) != 1 || r[0].Error != "" || r[0].Changelog != 0 {
		t.Fatalf("réécriture identique : %+v", r)
	}
	st = e.st.sourceStatesSnapshot().get("main")
	if !st.ChangelogModTime.Equal(newMod) || len(st.ChangelogSeen) != 0 {
		t.Fatalf("ModTime doit être mis à jour et le hachage par ligne sauté : %+v", st)
	}

	// 5. Vrai changement de contenu : détecte la nouvelle ligne.
	updated := []byte("# Changelog\n- 1.1 : neuf\n- 1.0 : base\n")
	if err := os.WriteFile(path, updated, 0o600); err != nil {
		t.Fatal(err)
	}
	e.now = e.now.Add(61 * time.Minute)
	r = e.st.PollSources(ctx, "main", false)
	if len(r) != 1 || r[0].Error != "" || r[0].Changelog != 1 {
		t.Fatalf("nouvelle entrée locale attendue : %+v", r)
	}
}

func TestSourceChangeResetsStaleValidators(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()

	var mu sync.Mutex
	seenCLHeaders := map[string]string{}
	clSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		seenCLHeaders[r.URL.Path] = r.Header.Get("If-None-Match") + "|" + r.Header.Get("If-Modified-Since")
		mu.Unlock()
		w.Header().Set("ETag", `"etag-`+strings.TrimPrefix(r.URL.Path, "/")+`"`)
		w.Header().Set("Last-Modified", "Wed, 18 Nov 2026 07:00:00 GMT")
		_, _ = fmt.Fprintf(w, "ligne de %s\n", r.URL.Path)
	}))
	defer clSrv.Close()

	useChangelogClient(t, lookupAlways("93.184.216.34"), func(ctx context.Context, network, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, network, clSrv.Listener.Addr().String())
	})

	seenStarHeaders := map[string]string{}
	starsSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		seenStarHeaders[r.URL.Path] = r.Header.Get("If-None-Match")
		mu.Unlock()
		w.Header().Set("ETag", `"stars-`+r.URL.Path+`"`)
		id := 10
		if strings.Contains(r.URL.Path, "bob") {
			id = 20
		}
		_ = json.NewEncoder(w).Encode([]map[string]any{{
			"id": id, "full_name": "acme/" + r.URL.Path, "html_url": "https://github.com/acme/x",
			"description": "d", "stargazers_count": 1, "language": "Go", "owner": map[string]string{"login": "acme"},
		}})
	}))
	defer starsSrv.Close()

	oldGH := githubAPI
	githubAPI = starsSrv.URL
	t.Cleanup(func() { githubAPI = oldGH })

	// Source A (changelog + GitHub user alice)
	if _, err := e.st.SaveSources("main", SourceSettings{
		Changelog:  "http://changelog.example.com/a",
		GitHubUser: "alice",
	}, nil); err != nil {
		t.Fatal(err)
	}
	if r := e.st.PollSources(ctx, "main", true); len(r) != 1 || r[0].Error != "" || !r[0].Baseline {
		t.Fatalf("référence A : %+v", r)
	}

	// Changement vers source B (changelog /b + GitHub user bob)
	if _, err := e.st.SaveSources("main", SourceSettings{
		Changelog:  "http://changelog.example.com/b",
		GitHubUser: "bob",
	}, nil); err != nil {
		t.Fatal(err)
	}
	r := e.st.PollSources(ctx, "main", true)
	if len(r) != 1 || r[0].Error != "" || r[0].Changelog != 1 || r[0].Stars != 1 {
		t.Fatalf("relevé source B attendu sans validateurs périmés : %+v", r)
	}
	mu.Lock()
	if got := seenCLHeaders["/b"]; got != "|" {
		t.Fatalf("source B ne doit pas recevoir les validateurs de A : %q", got)
	}
	if got := seenStarHeaders["/users/bob/starred"]; got != "" {
		t.Fatalf("utilisateur bob ne doit pas recevoir l'ETag d'alice : %q", got)
	}
	mu.Unlock()

	st := e.st.sourceStatesSnapshot().get("main")
	if st.ChangelogSource != "http://changelog.example.com/b" || st.ChangelogETag != `"etag-b"` || st.StarsUser != "bob" {
		t.Fatalf("nouvelle identité source non enregistrée : %+v", st)
	}
}

func TestLocalChangelogReplacedBySymlinkOrNonRegularStillRejected(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()

	allowedDir := t.TempDir()
	outsideDir := t.TempDir()
	if err := e.st.SetChangelogDir(allowedDir); err != nil {
		t.Fatal(err)
	}

	body := []byte("v1\n")
	localFile := filepath.Join(allowedDir, "CHANGELOG.md")
	outsideFile := filepath.Join(outsideDir, "secret.txt")
	if err := os.WriteFile(localFile, body, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(outsideFile, body, 0o600); err != nil {
		t.Fatal(err)
	}
	// Même ModTime et même Size sur le fichier hors racine pour s'assurer que le cache ne court-circuite jamais la validation.
	fi, err := os.Stat(localFile)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(outsideFile, fi.ModTime(), fi.ModTime()); err != nil {
		t.Fatal(err)
	}

	if _, err := e.st.SaveSources("main", SourceSettings{Changelog: localFile}, nil); err != nil {
		t.Fatal(err)
	}
	if r := e.st.PollSources(ctx, "main", true); len(r) != 1 || r[0].Error != "" || !r[0].Baseline {
		t.Fatalf("référence locale : %+v", r)
	}

	// 1. Remplace le fichier par un lien symbolique sortant de la racine.
	if err := os.Remove(localFile); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outsideFile, localFile); err != nil {
		t.Fatal(err)
	}
	if r := e.st.PollSources(ctx, "main", true); len(r) != 1 || r[0].Error == "" {
		t.Fatalf("un lien symbolique sortant doit être refusé même avec métadonnées en cache : %+v", r)
	}

	// 2. Remplace par un tube nommé (non régulier) : refusé sans bloquer.
	if err := os.Remove(localFile); err != nil {
		t.Fatal(err)
	}
	if err := syscall.Mkfifo(localFile, 0o600); err != nil {
		t.Fatal(err)
	}
	done := make(chan []SourcesResult, 1)
	go func() { done <- e.st.PollSources(ctx, "main", true) }()
	select {
	case r := <-done:
		if len(r) != 1 || !strings.Contains(r[0].Error, errChangelogRegular.Error()) {
			t.Fatalf("un tube nommé doit être refusé même avec métadonnées en cache : %+v", r)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("le relevé d'un tube nommé a bloqué")
	}
}

func TestLegacySourcesJSONLoadsWithoutMigration(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()

	dir := t.TempDir()
	path := filepath.Join(dir, "CHANGELOG.md")
	if err := os.WriteFile(path, []byte("- 1.0 : ancien\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := e.st.SetChangelogDir(dir); err != nil {
		t.Fatal(err)
	}
	if _, err := e.st.SaveSources("main", SourceSettings{Changelog: path}, nil); err != nil {
		t.Fatal(err)
	}

	// Écrit un sources.json ancien format (sans les nouveaux champs).
	legacy := map[string]any{
		"main": map[string]any{
			"changelogSeen": []string{lineHash("- 1.0 : ancien")},
			"changelogAt":   e.now.Add(-2 * time.Hour).UTC().Format(time.RFC3339Nano),
		},
	}
	b, _ := json.MarshalIndent(legacy, "", "  ")
	if err := os.WriteFile(e.st.sourcesPath(), b, 0o600); err != nil {
		t.Fatal(err)
	}

	// Le premier relevé après mise à jour ne duplique pas l'entrée et peuple les nouveaux champs.
	r := e.st.PollSources(ctx, "main", false)
	if len(r) != 1 || r[0].Error != "" || r[0].Baseline || r[0].Changelog != 0 {
		t.Fatalf("relevé après ancien sources.json : %+v", r)
	}
	st := e.st.sourceStatesSnapshot().get("main")
	if st.ChangelogSource != path || st.ChangelogModTime.IsZero() || st.ChangelogBodyHash == "" {
		t.Fatalf("nouveaux champs non peuplés après chargement d'un ancien sources.json : %+v", st)
	}
}

// ---------------------------------------------------------------- benchmarks

func build5kChangelog() []byte {
	var sb strings.Builder
	sb.Grow(5000 * 64)
	for i := range 5000 {
		fmt.Fprintf(&sb, "- v1.%d : entrée numéro %d du changelog produit\n", i, i)
	}
	return []byte(sb.String())
}

func build30StarsJSON() []byte {
	repos := make([]githubRepo, 30)
	for i := range 30 {
		repos[i] = githubRepo{
			ID:          int64(1000 + i),
			FullName:    fmt.Sprintf("acme/repo-%d", i),
			HTMLURL:     fmt.Sprintf("https://github.com/acme/repo-%d", i),
			Description: fmt.Sprintf("Dépôt étoilé numéro %d", i),
			Stars:       100 + i,
			Language:    "Go",
		}
		repos[i].Owner.Login = "acme"
	}
	b, _ := json.Marshal(repos)
	return b
}

func benchPollStudio(b *testing.B) (*Studio, *time.Time) {
	b.Helper()
	store, err := OpenStore(b.TempDir())
	if err != nil {
		b.Fatal(err)
	}
	now := time.Date(2026, 11, 18, 8, 0, 0, 0, time.UTC)
	s := NewStudio(store)
	s.now = func() time.Time { return now }
	s.logf = func(string, ...any) {}
	if err := s.SaveAccount(&Account{
		Name: "main", Handle: "@main", Backend: "dryrun", Timezone: "UTC",
		Slots: []string{"09:00"}, DailyLimit: 2,
	}); err != nil {
		b.Fatal(err)
	}
	return s, &now
}

func BenchmarkPollSourcesUnchangedRemote5kLines(b *testing.B) {
	s, now := benchPollStudio(b)
	changelogBody := build5kChangelog()
	starsBody := build30StarsJSON()
	const changelogETag = `"cl-5k-v1"`
	const changelogLastMod = "Wed, 18 Nov 2026 07:00:00 GMT"
	const starsETag = `"stars-30-v1"`

	var bodyBytes atomic.Int64
	clSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("ETag", changelogETag)
		w.Header().Set("Last-Modified", changelogLastMod)
		if r.Header.Get("If-None-Match") == changelogETag || r.Header.Get("If-Modified-Since") == changelogLastMod {
			w.WriteHeader(http.StatusNotModified)
			return
		}
		n, _ := w.Write(changelogBody)
		bodyBytes.Add(int64(n))
	}))
	defer clSrv.Close()

	oldCLClient := changelogHTTPClient
	changelogHTTPClient = newChangelogHTTPClient(
		func(_ context.Context, _, _ string) ([]netip.Addr, error) {
			return []netip.Addr{netip.MustParseAddr("93.184.216.34")}, nil
		},
		func(ctx context.Context, network, _ string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, network, clSrv.Listener.Addr().String())
		},
	)
	b.Cleanup(func() {
		changelogHTTPClient.CloseIdleConnections()
		changelogHTTPClient = oldCLClient
	})

	starsSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("ETag", starsETag)
		if r.Header.Get("If-None-Match") == starsETag {
			w.WriteHeader(http.StatusNotModified)
			return
		}
		n, _ := w.Write(starsBody)
		bodyBytes.Add(int64(n))
	}))
	defer starsSrv.Close()

	oldGH := githubAPI
	githubAPI = starsSrv.URL
	b.Cleanup(func() { githubAPI = oldGH })

	if _, err := s.SaveSources("main", SourceSettings{
		Changelog:  "http://changelog.example.com/CHANGELOG.md",
		GitHubUser: "allan",
	}, nil); err != nil {
		b.Fatal(err)
	}

	ctx := context.Background()
	if r := s.PollSources(ctx, "main", true); len(r) != 1 || r[0].Error != "" || !r[0].Baseline {
		b.Fatalf("baseline failed: %+v", r)
	}

	bodyBytes.Store(0)
	b.ResetTimer()
	for b.Loop() {
		*now = now.Add(61 * time.Minute)
		r := s.PollSources(ctx, "main", false)
		if len(r) != 1 || r[0].Error != "" || r[0].Changelog != 0 || r[0].Stars != 0 {
			b.Fatalf("unexpected poll result: %+v", r)
		}
	}
	b.ReportMetric(float64(bodyBytes.Load())/float64(b.N), "body-B/op")
}

func BenchmarkPollSourcesUnchangedLocal5kLines(b *testing.B) {
	s, now := benchPollStudio(b)
	dir := b.TempDir()
	path := filepath.Join(dir, "CHANGELOG.md")
	if err := os.WriteFile(path, build5kChangelog(), 0o600); err != nil {
		b.Fatal(err)
	}
	if err := s.SetChangelogDir(dir); err != nil {
		b.Fatal(err)
	}
	if _, err := s.SaveSources("main", SourceSettings{Changelog: path}, nil); err != nil {
		b.Fatal(err)
	}

	ctx := context.Background()
	if r := s.PollSources(ctx, "main", true); len(r) != 1 || r[0].Error != "" || !r[0].Baseline {
		b.Fatalf("baseline failed: %+v", r)
	}

	b.ResetTimer()
	for b.Loop() {
		*now = now.Add(61 * time.Minute)
		r := s.PollSources(ctx, "main", false)
		if len(r) != 1 || r[0].Error != "" || r[0].Changelog != 0 {
			b.Fatalf("unexpected poll result: %+v", r)
		}
	}
}
