package main

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestStaticSecurityHeaders(t *testing.T) {
	e := newEnv(t)
	h := buildHandler(e.st, ServeOptions{NoAuth: true})
	get := func(path string, https bool) http.Header {
		r := httptest.NewRequest("GET", path, nil)
		r.RemoteAddr = "127.0.0.1:12345"
		r.Host = "localhost"
		if https {
			r.Header.Set("X-Forwarded-Proto", "https")
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != 200 {
			t.Fatalf("%s : %d", path, w.Code)
		}
		return w.Header()
	}
	for _, p := range []string{"/", "/app.js", "/app.css", "/brand.css"} {
		hd := get(p, false)
		csp := hd.Get("Content-Security-Policy")
		if !strings.Contains(csp, "style-src 'self';") {
			t.Errorf("%s : style-src 'self' absent ou suivi d'autre chose : %q", p, csp)
		}
		if strings.Contains(csp, "unsafe-inline") {
			t.Errorf("%s : unsafe-inline présent dans la CSP : %q", p, csp)
		}
		if strings.Contains(csp, "unavatar.io") {
			t.Errorf("%s : unavatar.io présent dans la CSP", p)
		}
		for _, d := range []string{"base-uri 'none'", "form-action 'self'", "object-src 'none'"} {
			if !strings.Contains(csp, d) {
				t.Errorf("%s : directive %q absente", p, d)
			}
		}
		if hd.Get("Permissions-Policy") != "camera=(), microphone=(), geolocation=()" {
			t.Errorf("%s : Permissions-Policy = %q", p, hd.Get("Permissions-Policy"))
		}
		if v := hd.Get("Strict-Transport-Security"); v != "" {
			t.Errorf("%s : HSTS en http : %q", p, v)
		}
		if v := get(p, true).Get("Strict-Transport-Security"); v != "max-age=31536000" {
			t.Errorf("%s : HSTS en https = %q", p, v)
		}
	}
}

// La CSP des médias est posée par son propre handler : elle reste inchangée.
func TestMediaCSPUnchanged(t *testing.T) {
	e := newEnv(t)
	p := e.draft(t, "x")
	h := buildHandler(e.st, ServeOptions{NoAuth: true})
	do := func(method string, body []byte) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, "/api/posts/"+p.ID+"/media-file", bytes.NewReader(body))
		r.RemoteAddr = "127.0.0.1:12345"
		r.Host = "localhost"
		r.Header.Set("X-XGrowth", "1")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	if w := do("POST", pngBytes(t)); w.Code != 200 {
		t.Fatalf("envoi : %d", w.Code)
	}
	w := do("GET", nil)
	if w.Code != 200 {
		t.Fatalf("aperçu : %d", w.Code)
	}
	if got := w.Header().Get("Content-Security-Policy"); got != "default-src 'none'; sandbox" {
		t.Errorf("CSP média = %q", got)
	}
}
