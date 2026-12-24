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
	if got := w.Header().Get("X-Content-Type-Options"); got != "nosniff" {
		t.Errorf("X-Content-Type-Options média = %q", got)
	}
	if got := w.Header().Get("Permissions-Policy"); got != "camera=(), microphone=(), geolocation=()" {
		t.Errorf("Permissions-Policy média = %q", got)
	}
	if got := w.Header().Get("Referrer-Policy"); got != "same-origin" {
		t.Errorf("Referrer-Policy média = %q", got)
	}
}

func TestMiddlewareSecurityHeadersAcrossRoutes(t *testing.T) {
	e := newEnv(t)
	h := buildHandler(e.st, ServeOptions{})

	cases := []struct {
		name           string
		path           string
		host           string
		wantCode       int
		wantReferrer   string
		wantBodySubstr string
	}{
		{
			name:           "linkedin callback",
			path:           "/auth/linkedin/callback?code=test&state=test",
			host:           "localhost",
			wantCode:       http.StatusOK,
			wantReferrer:   "no-referrer",
			wantBodySubstr: `http-equiv="refresh"`,
		},
		{
			name:         "api auth status",
			path:         "/api/auth/status",
			host:         "localhost",
			wantCode:     http.StatusOK,
			wantReferrer: "same-origin",
		},
		{
			name:         "unauthorized api",
			path:         "/api/state",
			host:         "localhost",
			wantCode:     http.StatusUnauthorized,
			wantReferrer: "same-origin",
		},
		{
			name:         "hostGuard forbidden",
			path:         "/api/auth/status",
			host:         "evil.example",
			wantCode:     http.StatusForbidden,
			wantReferrer: "same-origin",
		},
	}

	for _, tc := range cases {
		for _, https := range []bool{false, true} {
			proto := "http"
			if https {
				proto = "https"
			}
			t.Run(tc.name+"/"+proto, func(t *testing.T) {
				r := httptest.NewRequest("GET", tc.path, nil)
				r.RemoteAddr = "127.0.0.1:12345"
				r.Host = tc.host
				if https {
					r.Header.Set("X-Forwarded-Proto", "https")
				}
				w := httptest.NewRecorder()
				h.ServeHTTP(w, r)

				if w.Code != tc.wantCode {
					t.Fatalf("status = %d, attendu %d", w.Code, tc.wantCode)
				}
				if tc.wantBodySubstr != "" && !strings.Contains(w.Body.String(), tc.wantBodySubstr) {
					t.Errorf("corps sans %q : %q", tc.wantBodySubstr, w.Body.String())
				}

				hd := w.Header()
				csp := hd.Get("Content-Security-Policy")
				if !strings.Contains(csp, "frame-ancestors 'none'") {
					t.Errorf("CSP sans frame-ancestors 'none' : %q", csp)
				}
				if got := hd.Get("X-Content-Type-Options"); got != "nosniff" {
					t.Errorf("X-Content-Type-Options = %q", got)
				}
				if got := hd.Get("Permissions-Policy"); got != "camera=(), microphone=(), geolocation=()" {
					t.Errorf("Permissions-Policy = %q", got)
				}
				if got := hd.Get("Referrer-Policy"); got != tc.wantReferrer {
					t.Errorf("Referrer-Policy = %q, attendu %q", got, tc.wantReferrer)
				}
				wantHSTS := ""
				if https {
					wantHSTS = "max-age=31536000"
				}
				if got := hd.Get("Strict-Transport-Security"); got != wantHSTS {
					t.Errorf("Strict-Transport-Security = %q, attendu %q", got, wantHSTS)
				}
			})
		}
	}
}
