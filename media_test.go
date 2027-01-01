package main

import (
	"bytes"
	"context"
	"encoding/json"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func pngBytes(t *testing.T) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 4, 4))
	img.Set(1, 1, color.RGBA{255, 0, 0, 255})
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func jpgBytes(t *testing.T) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := jpeg.Encode(&b, image.NewRGBA(image.Rect(0, 0, 4, 4)), nil); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func TestAttachMediaRefusesNonImageAndOversize(t *testing.T) {
	e := newEnv(t)
	p := e.draft(t, "avec visuel")
	good := pngBytes(t)
	cases := map[string][]byte{
		"texte":                  []byte("ceci n'est pas une image"),
		"html":                   []byte("<html><script>alert(1)</script></html>"),
		"vide":                   {},
		"en-tête png sans image": append([]byte("\x89PNG\r\n\x1a\n"), bytes.Repeat([]byte{0}, 64)...),
		"trop lourd":             append(append([]byte{}, good...), bytes.Repeat([]byte{0}, 5<<20)...),
	}
	for name, data := range cases {
		if _, err := e.st.AttachMedia(p.ID, bytes.NewReader(data)); err == nil {
			t.Errorf("%s : aurait dû être refusé", name)
		}
	}
	if entries, _ := os.ReadDir(e.st.mediaDir()); len(entries) != 0 {
		t.Errorf("un refus ne doit rien laisser sur le disque : %v", entries)
	}
	if e.st.store.Snapshot().Post(p.ID).MediaFile != "" {
		t.Error("aucun visuel ne doit être associé après un refus")
	}
}

func TestAttachMediaStoresUnguessableCopyAndUsesItAtPublication(t *testing.T) {
	e := newEnv(t)
	p := e.draft(t, "post illustré")
	got, err := e.st.AttachMedia(p.ID, bytes.NewReader(pngBytes(t)))
	if err != nil {
		t.Fatal(err)
	}
	if !mediaFileRe.MatchString(got.MediaFile) || got.MediaPath != "" {
		t.Fatalf("nom stable attendu, obtenu %+v", got)
	}
	full := filepath.Join(e.st.mediaDir(), got.MediaFile)
	info, err := os.Stat(full)
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("copie absente ou permissions trop larges : %v %v", err, info)
	}
	// un second envoi tire un autre nom, et remplace (l'ancienne copie disparaît)
	again, err := e.st.AttachMedia(p.ID, bytes.NewReader(jpgBytes(t)))
	if err != nil || again.MediaFile == got.MediaFile || !strings.HasSuffix(again.MediaFile, ".jpg") {
		t.Fatalf("remplacement : %+v %v", again, err)
	}
	if _, err := os.Stat(full); !os.IsNotExist(err) {
		t.Error("l'ancienne copie doit être supprimée au remplacement")
	}
	// publication programmée : c'est la copie stable qui part
	if _, err := e.st.Validate(p.ID, "Allan", nil, true); err != nil {
		t.Fatal(err)
	}
	if r := e.st.PublishDue(context.Background()); len(r) != 1 || r[0].Status != StatusPublished {
		t.Fatalf("publication : %+v", r)
	}
	want := filepath.Join(e.st.mediaDir(), again.MediaFile)
	if len(e.x.posted) != 1 || e.x.posted[0].MediaPath != want {
		t.Fatalf("la copie stable aurait dû être utilisée : %+v (attendu %s)", e.x.posted, want)
	}
}

func TestMediaNoPathTraversal(t *testing.T) {
	e := newEnv(t)
	p := e.draft(t, "x")
	// un nom forgé en base ne devient jamais un chemin
	for _, bad := range []string{"../../etc/passwd", "../data.json", "/etc/passwd", "a.png", strings.Repeat("a", 32) + ".svg", strings.Repeat("a", 32) + "/../x.png"} {
		_ = e.st.store.Update(func(d *Data) error { d.Post(p.ID).MediaFile = bad; return nil })
		post := e.st.store.Snapshot().Post(p.ID)
		if got := e.st.mediaSource(post); got != "" {
			t.Errorf("%q : chemin %q renvoyé", bad, got)
		}
		if _, _, ok := e.st.MediaFileOf(p.ID); ok {
			t.Errorf("%q : l'aperçu ne doit rien servir", bad)
		}
	}
	// l'API n'accepte ni chemin ni nom du client : seul le contenu compte
	srv := httptest.NewServer(buildHandler(e.st, ServeOptions{NoAuth: true}))
	defer srv.Close()
	up := func(url string, body []byte, hdr bool) int {
		req, _ := http.NewRequest("POST", url, bytes.NewReader(body))
		if hdr {
			req.Header.Set("X-XGrowth", "1")
		}
		req.Header.Set("Content-Type", "image/png")
		req.Header.Set("Content-Disposition", `attachment; filename="../../evil.png"`)
		r, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		r.Body.Close()
		return r.StatusCode
	}
	_ = e.st.store.Update(func(d *Data) error { d.Post(p.ID).MediaFile = ""; return nil })
	if c := up(srv.URL+"/api/posts/"+p.ID+"/media-file", pngBytes(t), false); c != http.StatusForbidden {
		t.Errorf("sans X-XGrowth : %d", c)
	}
	if c := up(srv.URL+"/api/posts/"+p.ID+"/media-file", pngBytes(t), true); c != http.StatusOK {
		t.Fatalf("envoi valide : %d", c)
	}
	entries, _ := os.ReadDir(e.st.mediaDir())
	if len(entries) != 1 || !mediaFileRe.MatchString(entries[0].Name()) {
		t.Fatalf("nom de fichier du client utilisé ? %v", entries)
	}
	r, _ := http.Get(srv.URL + "/api/posts/" + p.ID + "/media-file")
	if r.StatusCode != 200 || r.Header.Get("Content-Type") != "image/png" || r.Header.Get("X-Content-Type-Options") != "nosniff" {
		t.Errorf("aperçu : %d %v", r.StatusCode, r.Header)
	}
	r.Body.Close()
}

func TestLegacyServerPathStillWorks(t *testing.T) {
	e := newEnv(t)
	legacy := filepath.Join(t.TempDir(), "ancien.png")
	if err := os.WriteFile(legacy, pngBytes(t), 0o600); err != nil {
		t.Fatal(err)
	}
	p, err := e.st.AddDraft("main", "ancien visuel", "", "", legacy)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.st.Validate(p.ID, "Allan", nil, true); err != nil {
		t.Fatal(err)
	}
	e.st.PublishDue(context.Background())
	if len(e.x.posted) != 1 || e.x.posted[0].MediaPath != legacy {
		t.Fatalf("le chemin serveur existant doit rester utilisé : %+v", e.x.posted)
	}
}

func TestMediaRemoveAndOrphanCleanup(t *testing.T) {
	e := newEnv(t)
	p := e.draft(t, "x")
	a, err := e.st.AttachMedia(p.ID, bytes.NewReader(pngBytes(t)))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.st.SetMedia(p.ID, ""); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(e.st.mediaDir(), a.MediaFile)); !os.IsNotExist(err) {
		t.Error("le retrait doit supprimer la copie")
	}
	// orphelins : un ancien est nettoyé, un récent, un référencé et un intrus non conforme restent
	kept, _ := e.st.AttachMedia(p.ID, bytes.NewReader(pngBytes(t)))
	dir := e.st.mediaDir()
	old := strings.Repeat("b", 32) + ".png"
	fresh := strings.Repeat("c", 32) + ".png"
	other := "notes.txt"
	for _, n := range []string{old, fresh, other} {
		_ = os.WriteFile(filepath.Join(dir, n), []byte("x"), 0o600)
	}
	past := e.now.Add(-2 * time.Hour)
	_ = os.Chtimes(filepath.Join(dir, old), past, past)
	_ = os.Chtimes(filepath.Join(dir, kept.MediaFile), past, past)
	e.st.now = func() time.Time { return e.now }
	if n := e.st.CleanMedia(); n != 1 {
		t.Fatalf("1 orphelin attendu, %d supprimé(s)", n)
	}
	for n, want := range map[string]bool{old: false, fresh: true, other: true, kept.MediaFile: true} {
		_, err := os.Stat(filepath.Join(dir, n))
		if (err == nil) != want {
			t.Errorf("%s : présent=%v attendu=%v", n, err == nil, want)
		}
	}
}

func TestMediaLimitsPerBackend(t *testing.T) {
	li := mediaLimitsFor(&Account{Platform: PlatformLinkedIn, Backend: "linkedin"})
	x := mediaLimitsFor(&Account{Backend: "agentx"})
	xapi := mediaLimitsFor(&Account{Backend: "xapi"})
	if li.MaxBytes != 10<<20 || !li.AltText || x.MaxBytes != 5<<20 || x.MaxImages != 1 || xapi.MaxImages != 0 {
		t.Fatalf("limites inattendues : %+v %+v %+v", li, x, xapi)
	}
	e := newEnv(t)
	_ = e.st.SaveAccount(&Account{Name: "api", Handle: "@api", Backend: "xapi", Timezone: "UTC", Slots: []string{"09:00"}, DailyLimit: 1})
	p, err := e.st.AddDraft("api", "texte", "", "", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.st.AttachMedia(p.ID, bytes.NewReader(pngBytes(t))); err == nil {
		t.Error("xapi n'envoie pas de visuel : refus attendu")
	}
}

func TestLinkedInDroppedImageAltAndNoMissingImageWarning(t *testing.T) {
	e, _ := liEnv(t, "manual", true)
	p := e.liDraft(t, "Un post avec visuel")
	_ = e.st.store.Update(func(d *Data) error { d.Post(p.ID).VisualBrief = "Une photo du devis"; return nil })
	if _, err := e.st.AttachMedia(p.ID, bytes.NewReader(pngBytes(t))); err != nil {
		t.Fatal(err)
	}
	got, err := e.st.SetMediaAlt(p.ID, "Un devis sur un bureau")
	if err != nil || got.MediaAlt != "Un devis sur un bureau" {
		t.Fatalf("texte alternatif sur image déposée : %+v %v", got, err)
	}
	v, err := e.st.Validate(p.ID, "allan", nil, false)
	if err != nil {
		t.Fatal(err)
	}
	for _, w := range v.Warnings {
		if strings.Contains(w, "aucune image") {
			t.Fatalf("avertissement à tort : %q", w)
		}
	}
}

func TestHTTPMediaEndpointsRejectServerPaths(t *testing.T) {
	e, _ := liEnv(t, "manual", true)
	if err := e.st.SaveAccount(&Account{Name: "main", Handle: "@main", Backend: "agentx", Timezone: "UTC", Slots: []string{"09:00"}, DailyLimit: 5}); err != nil {
		t.Fatal(err)
	}
	xPost, err := e.st.AddDraft("main", "post X", "", "", "")
	if err != nil {
		t.Fatal(err)
	}
	liPost := e.liDraft(t, "post LinkedIn")

	outsideDir := t.TempDir()
	canaryPNG := filepath.Join(outsideDir, "canary.png")
	canaryTXT := filepath.Join(outsideDir, "canary.txt")
	missingPath := filepath.Join(outsideDir, "does-not-exist.png")
	if err := os.WriteFile(canaryPNG, pngBytes(t), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(canaryTXT, []byte("not an image"), 0o600); err != nil {
		t.Fatal(err)
	}

	srv := httptest.NewServer(buildHandler(e.st, ServeOptions{NoAuth: true}))
	defer srv.Close()
	client := &http.Client{}

	errMsg := func(m map[string]any) string {
		errObj, _ := m["error"].(map[string]any)
		msg, _ := errObj["message"].(string)
		return msg
	}

	badPaths := []string{canaryPNG, canaryTXT, missingPath, "   "}

	// POST /api/write must reject non-empty media (including whitespace-only) for both X and LinkedIn
	// with the exact same error message (no filesystem oracle).
	var writeErr string
	for _, acc := range []string{xPost.Account, liPost.Account} {
		for _, p := range badPaths {
			body := `{"account":"` + acc + `","text":"canary","media":` + strconvQuote(p) + `}`
			code, m := call(t, client, "POST", srv.URL+"/api/write", body)
			if code != http.StatusBadRequest {
				t.Fatalf("POST /api/write (%s, %q): status=%d body=%v", acc, p, code, m)
			}
			msg := errMsg(m)
			if msg == "" {
				t.Fatalf("POST /api/write (%s, %q): missing error message: %v", acc, p, m)
			}
			if writeErr == "" {
				writeErr = msg
			} else if msg != writeErr {
				t.Fatalf("POST /api/write (%s, %q): error oracle detected: got %q, want %q", acc, p, msg, writeErr)
			}
		}
	}
	for _, post := range e.st.store.Snapshot().Posts {
		if post.MediaPath != "" {
			t.Fatalf("unexpected MediaPath stored via HTTP: %+v", post)
		}
	}

	// POST /api/write still succeeds when media is omitted or empty string.
	if code, m := call(t, client, "POST", srv.URL+"/api/write", `{"account":"`+xPost.Account+`","text":"sans media"}`); code != http.StatusOK {
		t.Fatalf("POST /api/write without media failed: %d %v", code, m)
	}
	if code, m := call(t, client, "POST", srv.URL+"/api/write", `{"account":"`+liPost.Account+`","text":"media vide","media":""}`); code != http.StatusOK {
		t.Fatalf("POST /api/write with empty media failed: %d %v", code, m)
	}

	// Attach a real image to both posts via /api/posts/{id}/media-file so we can verify
	// rejected /media requests do not alter or clear the attached media.
	for _, pid := range []string{xPost.ID, liPost.ID} {
		req, _ := http.NewRequest("POST", srv.URL+"/api/posts/"+pid+"/media-file", bytes.NewReader(pngBytes(t)))
		req.Header.Set("X-XGrowth", "1")
		req.Header.Set("Content-Type", "image/png")
		resp, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("POST /api/posts/%s/media-file: status=%d", pid, resp.StatusCode)
		}
	}

	// POST /api/posts/{id}/media must reject non-empty path (including whitespace-only) for both X and LinkedIn
	// with the exact same error message (no filesystem oracle) and preserve existing MediaFile.
	var mediaErr string
	for _, pid := range []string{xPost.ID, liPost.ID} {
		before := e.st.store.Snapshot().Post(pid).MediaFile
		for _, p := range badPaths {
			body := `{"path":` + strconvQuote(p) + `}`
			code, m := call(t, client, "POST", srv.URL+"/api/posts/"+pid+"/media", body)
			if code != http.StatusBadRequest {
				t.Fatalf("POST /api/posts/%s/media (%q): status=%d body=%v", pid, p, code, m)
			}
			msg := errMsg(m)
			if msg == "" {
				t.Fatalf("POST /api/posts/%s/media (%q): missing error message: %v", pid, p, m)
			}
			if mediaErr == "" {
				mediaErr = msg
			} else if msg != mediaErr {
				t.Fatalf("POST /api/posts/%s/media (%q): error oracle detected: got %q, want %q", pid, p, msg, mediaErr)
			}
		}
		after := e.st.store.Snapshot().Post(pid)
		if after.MediaFile != before || after.MediaPath != "" {
			t.Fatalf("rejected /media mutated post %s: before=%q after=%+v", pid, before, after)
		}
	}

	// Updating LinkedIn alt text via /api/posts/{id}/media still works without removing the image.
	if code, m := call(t, client, "POST", srv.URL+"/api/posts/"+liPost.ID+"/media", `{"alt":"Description du visuel"}`); code != http.StatusOK {
		t.Fatalf("POST /api/posts/%s/media alt failed: %d %v", liPost.ID, code, m)
	}
	if got := e.st.store.Snapshot().Post(liPost.ID); got.MediaAlt != "Description du visuel" || got.MediaFile == "" {
		t.Fatalf("alt update failed or cleared image: %+v", got)
	}

	// Removing media via {"path": ""} and via {} still works.
	if code, m := call(t, client, "POST", srv.URL+"/api/posts/"+liPost.ID+"/media", `{"path":""}`); code != http.StatusOK {
		t.Fatalf("POST /api/posts/%s/media clear with empty path failed: %d %v", liPost.ID, code, m)
	}
	if got := e.st.store.Snapshot().Post(liPost.ID); got.MediaFile != "" || got.MediaPath != "" || got.MediaAlt != "" {
		t.Fatalf("clear with empty path did not remove media: %+v", got)
	}
	if code, m := call(t, client, "POST", srv.URL+"/api/posts/"+xPost.ID+"/media", `{}`); code != http.StatusOK {
		t.Fatalf("POST /api/posts/%s/media clear with empty object failed: %d %v", xPost.ID, code, m)
	}
	if got := e.st.store.Snapshot().Post(xPost.ID); got.MediaFile != "" || got.MediaPath != "" {
		t.Fatalf("clear with empty object did not remove media: %+v", got)
	}
}

func strconvQuote(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}

// Une image déjà reçue n'est pas renvoyée, mais l'accès est contrôlé à chaque
// demande : rien ne se relit après la déconnexion.
func TestMediaRevalidatedNotResent(t *testing.T) {
	srv, store := testServer(t)
	code, err := EnsureSetupCode(store)
	if err != nil {
		t.Fatal(err)
	}
	c := &http.Client{Jar: &cookieJar{}, Transport: &http.Transport{DisableCompression: true}}
	if st, m := call(t, c, "POST", srv.URL+"/api/auth/setup", `{"code":"`+code+`","password":"motdepasse-solide"}`); st != 200 {
		t.Fatalf("installation : %d %v", st, m)
	}
	if err := store.Update(func(d *Data) error {
		d.Accounts = append(d.Accounts, &Account{Name: "main", Handle: "@moi", Backend: "dryrun", Timezone: "UTC"})
		d.Posts = append(d.Posts, &Post{ID: "p_1", Account: "main", Kind: "post", Text: "x", Status: StatusDraft})
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	u := srv.URL + "/api/posts/p_1/media-file"
	upload := func(img []byte) {
		t.Helper()
		if st, m := call(t, c, "POST", u, string(img)); st != 200 {
			t.Fatalf("envoi : %d %v", st, m)
		}
	}
	get := func(etag string) (*http.Response, []byte) {
		t.Helper()
		req, _ := http.NewRequest("GET", u+"?v=x", nil)
		req.Header.Set("Accept-Encoding", "gzip")
		if etag != "" {
			req.Header.Set("If-None-Match", etag)
		}
		r, err := c.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		return r, readBody(t, r)
	}
	headers := func(r *http.Response) {
		t.Helper()
		h := r.Header
		if h.Get("Cache-Control") != "private, no-cache" || h.Get("Content-Security-Policy") != "default-src 'none'; sandbox" ||
			h.Get("X-Content-Type-Options") != "nosniff" || h.Get("Content-Encoding") != "" || h.Get("Last-Modified") != "" {
			t.Errorf("en-têtes (%d) : %v", r.StatusCode, h)
		}
	}

	first := pngBytes(t)
	upload(first)
	r, body := get("")
	etag := r.Header.Get("ETag")
	if r.StatusCode != 200 || !bytes.Equal(body, first) || r.Header.Get("Content-Type") != "image/png" || len(etag) < 3 {
		t.Fatalf("première demande : %d, %d octets, %v", r.StatusCode, len(body), r.Header)
	}
	headers(r)
	if r, body = get(etag); r.StatusCode != 304 || len(body) != 0 || r.Header.Get("ETag") != etag {
		t.Fatalf("image inchangée : %d, %d octets, %v", r.StatusCode, len(body), r.Header)
	}
	headers(r)

	// image remplacée : l'ancienne empreinte ne vaut plus
	upload(jpgBytes(t))
	if r, body = get(etag); r.StatusCode != 200 || !bytes.Equal(body, jpgBytes(t)) || r.Header.Get("ETag") == etag {
		t.Fatalf("image remplacée : %d, %d octets, %v", r.StatusCode, len(body), r.Header)
	}
	etag = r.Header.Get("ETag")

	call(t, c, "POST", srv.URL+"/api/auth/logout", "")
	for _, tag := range []string{"", etag, "*"} {
		if r, _ := get(tag); r.StatusCode != 401 || r.Header.Get("ETag") != "" {
			t.Errorf("après la déconnexion, If-None-Match %q : %d, %v", tag, r.StatusCode, r.Header)
		}
	}
}

func TestMediaIfNoneMatch(t *testing.T) {
	const tag = `"0123456789abcdef0123456789abcdef.png"`
	matchCases := []struct {
		inm  string
		want bool
	}{
		{tag, true},
		{"W/" + tag, true},
		{`  "other.png" , ` + tag + ` , "third.png" `, true},
		{`"other.png", W/` + tag, true},
		{"*", true},
		{" * ", true},
		{`"other.png", *`, true},
		{`,, ` + tag + ` ,`, true},
		{"", false},
		{`"other.png"`, false},
		{`W/"other.png"`, false},
		{"w/" + tag, false},
		{"0123456789abcdef0123456789abcdef.png", false},
		{`"unclosed`, false},
		{`"other.png" ` + tag, false},
		{`*foo`, false},
	}
	for _, tc := range matchCases {
		if got := etagMatch(tc.inm, tag); got != tc.want {
			t.Errorf("etagMatch(%q, %q) = %v, want %v", tc.inm, tag, got, tc.want)
		}
	}

	e := newEnv(t)
	p := e.draft(t, "visuel 304")
	img := pngBytes(t)
	attached, err := e.st.AttachMedia(p.ID, bytes.NewReader(img))
	if err != nil {
		t.Fatal(err)
	}
	etag := `"` + attached.MediaFile + `"`
	h := buildHandler(e.st, ServeOptions{NoAuth: true})

	doGet := func(inm string) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest("GET", "/api/posts/"+p.ID+"/media-file", nil)
		req.RemoteAddr = "127.0.0.1:12345"
		req.Host = "localhost"
		if inm != "" {
			req.Header.Set("If-None-Match", inm)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		return w
	}

	for _, inm := range []string{etag, "W/" + etag, `"other.png", W/` + etag + `, "third.png"`, "*"} {
		w := doGet(inm)
		if w.Code != http.StatusNotModified {
			t.Fatalf("If-None-Match %q : statut %d, attendu 304", inm, w.Code)
		}
		if w.Body.Len() != 0 {
			t.Errorf("If-None-Match %q : corps non vide (%d octets)", inm, w.Body.Len())
		}
		if w.Header().Get("ETag") != etag ||
			w.Header().Get("Cache-Control") != "private, no-cache" ||
			w.Header().Get("X-Content-Type-Options") != "nosniff" ||
			w.Header().Get("Content-Security-Policy") != "default-src 'none'; sandbox" {
			t.Errorf("If-None-Match %q : en-têtes inattendus %v", inm, w.Header())
		}
		if ct := w.Header().Get("Content-Type"); ct != "" {
			t.Errorf("If-None-Match %q : Content-Type ne doit pas être posé sur 304 (%q)", inm, ct)
		}
	}

	// Étiquette différente : 200 avec le fichier et son Content-Type.
	if w := doGet(`"ffffffffffffffffffffffffffffffff.png"`); w.Code != http.StatusOK ||
		!bytes.Equal(w.Body.Bytes(), img) || w.Header().Get("Content-Type") != "image/png" || w.Header().Get("ETag") != etag {
		t.Fatalf("étiquette différente : statut %d, %d octets, %v", w.Code, w.Body.Len(), w.Header())
	}

	// Preuve que os.Open n'est pas appelé avant 304 : même si le fichier est
	// supprimé du disque, la revalidation renvoie 304 alors qu'un accès sans
	// correspondance renvoie 404 sans ETag.
	if err := os.Remove(filepath.Join(e.st.mediaDir(), attached.MediaFile)); err != nil {
		t.Fatal(err)
	}
	if w := doGet(etag); w.Code != http.StatusNotModified || w.Body.Len() != 0 {
		t.Fatalf("304 sans os.Open attendu : statut %d, %d octets", w.Code, w.Body.Len())
	}
	if w := doGet(""); w.Code != http.StatusNotFound || w.Header().Get("ETag") != "" {
		t.Fatalf("404 sans ETag attendu après suppression disque : statut %d, %v", w.Code, w.Header())
	}
}

func TestCleanMediaEmptyDir(t *testing.T) {
	e := newEnv(t)
	// Dossier media/ absent.
	if n := e.st.CleanMedia(); n != 0 {
		t.Fatalf("dossier absent : %d supprimé(s), attendu 0", n)
	}
	// Dossier media/ existant mais vide.
	if err := os.MkdirAll(e.st.mediaDir(), 0o700); err != nil {
		t.Fatal(err)
	}
	if n := e.st.CleanMedia(); n != 0 {
		t.Fatalf("dossier vide : %d supprimé(s), attendu 0", n)
	}
}

func TestMediaAllocsIndependentOfStoreSize(t *testing.T) {
	e := newEnv(t)
	p := e.draft(t, "visuel perf")
	attached, err := e.st.AttachMedia(p.ID, bytes.NewReader(pngBytes(t)))
	if err != nil {
		t.Fatal(err)
	}
	etag := `"` + attached.MediaFile + `"`
	// Remplit le store (~500 Ko, >1 500 items) : un Snapshot() allouerait >1 500 objets par appel.
	fillStore(t, e.st.store, 500_000)

	h := buildHandler(e.st, ServeOptions{NoAuth: true})
	allocs304 := testing.AllocsPerRun(50, func() {
		req := httptest.NewRequest("GET", "/api/posts/"+p.ID+"/media-file", nil)
		req.RemoteAddr = "127.0.0.1:12345"
		req.Host = "localhost"
		req.Header.Set("If-None-Match", etag)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		if w.Code != http.StatusNotModified {
			t.Fatalf("statut %d, attendu 304", w.Code)
		}
	})
	if allocs304 > 200 {
		t.Errorf("GET media-file 304 alloue trop (%.0f allocs/op) : le store est-il cloné ?", allocs304)
	}

	// CleanMedia sur un dossier media/ vide ne doit pas cloner le store.
	if _, err := e.st.SetMedia(p.ID, ""); err != nil {
		t.Fatal(err)
	}
	allocsClean := testing.AllocsPerRun(50, func() {
		if n := e.st.CleanMedia(); n != 0 {
			t.Fatalf("CleanMedia = %d, attendu 0", n)
		}
	})
	if allocsClean > 50 {
		t.Errorf("CleanMedia (dossier vide) alloue trop (%.0f allocs/op) : le store est-il cloné ?", allocsClean)
	}
}

func BenchmarkMedia304Large(b *testing.B) {
	s, _ := benchStudio(b)
	p, err := s.AddDraft("main", "visuel bench", "", "", "")
	if err != nil {
		b.Fatal(err)
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 4, 4))); err != nil {
		b.Fatal(err)
	}
	attached, err := s.AttachMedia(p.ID, bytes.NewReader(buf.Bytes()))
	if err != nil {
		b.Fatal(err)
	}
	etag := `"` + attached.MediaFile + `"`
	fillStore(b, s.store, benchLargeBytes)
	h := buildHandler(s, ServeOptions{NoAuth: true})
	b.ResetTimer()
	for b.Loop() {
		req := httptest.NewRequest("GET", "/api/posts/"+p.ID+"/media-file", nil)
		req.RemoteAddr = "127.0.0.1:12345"
		req.Host = "localhost"
		req.Header.Set("If-None-Match", etag)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		if w.Code != http.StatusNotModified {
			b.Fatalf("statut %d", w.Code)
		}
	}
}

func BenchmarkCleanMediaEmptyLarge(b *testing.B) {
	s, _ := benchStudio(b)
	if err := os.MkdirAll(s.mediaDir(), 0o700); err != nil {
		b.Fatal(err)
	}
	fillStore(b, s.store, benchLargeBytes)
	b.ResetTimer()
	for b.Loop() {
		if n := s.CleanMedia(); n != 0 {
			b.Fatalf("CleanMedia = %d", n)
		}
	}
}
