package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const fakeKey = "sk-ant-SECRET-KEY-1234567890"

// fakeClaudeAPIServer démarre un serveur HTTP local qui imite l'API Messages et
// redirige le SDK vers lui (ANTHROPIC_BASE_URL). Aucun appel réseau réel.
func fakeClaudeAPIServer(t *testing.T, status int, body string) {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)
	t.Setenv("ANTHROPIC_BASE_URL", srv.URL)
	t.Setenv("ANTHROPIC_API_KEY", fakeKey)
	t.Setenv("ANTHROPIC_AUTH_TOKEN", "")
}

func claudeMsg(stop, text string) string {
	b, _ := json.Marshal(map[string]any{
		"id": "msg_1", "type": "message", "role": "assistant", "model": "claude-opus-5-5",
		"stop_reason": stop,
		"content":     []map[string]any{{"type": "text", "text": text}},
		"usage":       map[string]any{"input_tokens": 1, "output_tokens": 1},
	})
	return string(b)
}

// fakeAICLI installe un faux exécutable <name> en tête du PATH.
func fakeAICLI(t *testing.T, name, script string) {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, name), []byte("#!/bin/sh\n"+script+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
}

func TestNewClaudeAIDefaults(t *testing.T) {
	c := NewClaudeAI("", "")
	if c.model != "claude-opus-5-5" || c.effort != "medium" {
		t.Fatalf("défauts inattendus : %q %q", c.model, c.effort)
	}
	c = NewClaudeAI("claude-sonnet-5-5", "high")
	if c.model != "claude-sonnet-5-5" || c.effort != "high" {
		t.Fatalf("valeurs explicites non conservées : %q %q", c.model, c.effort)
	}
}

func TestNewAISelectsProvider(t *testing.T) {
	cases := []struct {
		provider string
		want     string
	}{
		{"claude-code", "*main.claudeCodeAI"},
		{"codex", "*main.codexAI"},
		{"gemini", "*main.geminiAI"},
		{"anthropic", "*main.claudeAI"},
		{"", "*main.claudeAI"},
		{"inconnu", "*main.claudeAI"},
	}
	for _, c := range cases {
		ai := NewAI(Settings{AIProvider: c.provider, Model: "m", Effort: "low"})
		got := typeName(ai)
		if got != c.want {
			t.Errorf("provider %q : %s, attendu %s", c.provider, got, c.want)
		}
	}
	if cc, ok := NewAI(Settings{AIProvider: "claude-code", Model: "m1"}).(*claudeCodeAI); !ok || cc.model != "m1" {
		t.Error("le modèle n'est pas transmis à claude-code")
	}
	if ca, ok := NewAI(Settings{Model: "m2", Effort: "high"}).(*claudeAI); !ok || ca.model != "m2" || ca.effort != "high" {
		t.Error("modèle/effort non transmis au client Claude par défaut")
	}
}

func typeName(v any) string {
	return strings.Replace(strings.Replace(fmt.Sprintf("%T", v), " ", "", -1), "\t", "", -1)
}

func TestClaudeAIJSONValid(t *testing.T) {
	fakeClaudeAPIServer(t, 200, claudeMsg("end_turn", `{"text":"Salut","rationale":"ok"}`))
	var out DraftOut
	if err := NewClaudeAI("", "").JSON(context.Background(), "sys", "user", draftSchema, &out); err != nil {
		t.Fatal(err)
	}
	if out.Text != "Salut" || out.Rationale != "ok" {
		t.Fatalf("décodage inattendu : %+v", out)
	}
}

func TestClaudeAIJSONBadOutputs(t *testing.T) {
	cases := []struct {
		name, body string
		status     int
		wantErr    string
	}{
		{"vide", claudeMsg("end_turn", ""), 200, "illisible"},
		{"mal formée", claudeMsg("end_turn", `{"text": `), 200, "illisible"},
		{"refus", claudeMsg("refusal", ""), 200, "décliné"},
		{"tronquée", claudeMsg("max_tokens", `{"text":`), 200, "tronquée"},
		{"HTTP 401", `{"type":"error","error":{"type":"authentication_error","message":"invalid x-api-key"}}`, 401, "HTTP 401"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			fakeClaudeAPIServer(t, c.status, c.body)
			var out DraftOut
			err := NewClaudeAI("", "").JSON(context.Background(), "s", "u", draftSchema, &out)
			if err == nil || !strings.Contains(err.Error(), c.wantErr) {
				t.Fatalf("erreur %v, attendu %q", err, c.wantErr)
			}
		})
	}
}

func TestClaudeAIJSONTransportError(t *testing.T) {
	srv := httptest.NewServer(http.NotFoundHandler())
	url := srv.URL
	srv.Close() // port fermé : erreur de transport
	t.Setenv("ANTHROPIC_BASE_URL", url)
	t.Setenv("ANTHROPIC_API_KEY", fakeKey)
	var out DraftOut
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	err := NewClaudeAI("", "").JSON(ctx, "s", "u", draftSchema, &out)
	if err == nil || !strings.Contains(err.Error(), "API Claude") {
		t.Fatalf("erreur inattendue : %v", err)
	}
}

func TestTestAISuccess(t *testing.T) {
	fakeClaudeAPIServer(t, 200, claudeMsg("end_turn", `{"text":"Bonjour X","rationale":"ok"}`))
	r := TestAI(context.Background(), Settings{AIProvider: "anthropic"})
	if !r.OK || r.Sample != "Bonjour X" || r.Error != "" || r.Provider != "anthropic" {
		t.Fatalf("résultat inattendu : %+v", r)
	}
}

func TestTestAIFailureNoKeyLeak(t *testing.T) {
	fakeClaudeAPIServer(t, 401, `{"type":"error","error":{"type":"authentication_error","message":"invalid x-api-key"}}`)
	r := TestAI(context.Background(), Settings{AIProvider: "anthropic"})
	if r.OK || r.Error == "" {
		t.Fatalf("échec attendu : %+v", r)
	}
	b, _ := json.Marshal(r)
	if strings.Contains(string(b), fakeKey) || strings.Contains(string(b), "SECRET-KEY") {
		t.Fatalf("la clé API fuit dans le résultat : %s", b)
	}
}

func TestTestAIClaudeCodeFakeCLI(t *testing.T) {
	fakeAICLI(t, "claude", `cat >/dev/null; echo '{"is_error":false,"structured_output":{"text":"via CLI","rationale":"r"}}'`)
	r := TestAI(context.Background(), Settings{AIProvider: "claude-code"})
	if !r.OK || r.Sample != "via CLI" || r.Provider != "claude-code" {
		t.Fatalf("résultat inattendu : %+v", r)
	}
	fakeAICLI(t, "claude", `cat >/dev/null; echo 'pas du json'; exit 1`)
	r = TestAI(context.Background(), Settings{AIProvider: "claude-code"})
	if r.OK || r.Error == "" {
		t.Fatalf("échec attendu : %+v", r)
	}
}
