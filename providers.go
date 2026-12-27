package main

// Fournisseurs d'IA. XGrowth peut écrire avec :
//   - l'API Anthropic (clé ANTHROPIC_API_KEY ou profil `ant auth login`) ;
//   - Claude Code (`claude -p`), avec votre abonnement Claude ;
//   - Codex CLI (`codex exec`), avec votre compte ChatGPT ;
//   - Gemini CLI (`gemini -p`), expérimental.
//
// Les CLI sont lancées sans aucun outil (ni shell, ni fichiers, ni web), dans
// un dossier temporaire vide : les posts lus sur X ne peuvent rien leur faire
// exécuter. Leur réponse est validée contre le même JSON Schema que l'API.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

type ProviderInfo struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Vendor      string `json:"vendor"`
	Kind        string `json:"kind"` // api | cli
	Available   bool   `json:"available"`
	Version     string `json:"version,omitempty"`
	Path        string `json:"path,omitempty"`
	Hint        string `json:"hint"`
	Experiment  bool   `json:"experimental,omitempty"`
	DefaultNote string `json:"defaultModel"`
}

var providerCatalog = []ProviderInfo{
	{ID: "claude-code", Name: "Claude Code", Vendor: "Anthropic", Kind: "cli", DefaultNote: "modèle par défaut de Claude Code",
		Hint: "Utilise votre abonnement Claude. Installez Claude Code puis lancez `claude` une fois pour vous connecter."},
	{ID: "codex", Name: "Codex (ChatGPT)", Vendor: "OpenAI", Kind: "cli", DefaultNote: "modèle par défaut de Codex",
		Hint: "Utilise votre compte ChatGPT. Installez Codex CLI puis lancez `codex login`."},
	{ID: "gemini", Name: "Gemini CLI", Vendor: "Google", Kind: "cli", Experiment: true, DefaultNote: "modèle par défaut de Gemini CLI",
		Hint: "Utilise votre compte Google. Installez Gemini CLI puis lancez `gemini` une fois pour vous connecter."},
	{ID: "anthropic", Name: "API Claude", Vendor: "Anthropic", Kind: "api", DefaultNote: "claude-opus-5-5",
		Hint: "Facturé à l'usage. Définissez ANTHROPIC_API_KEY dans l'environnement du serveur."},
}

var cliBinary = map[string]string{"claude-code": "claude", "codex": "codex", "gemini": "gemini"}

// lookPath cherche un binaire dans le PATH puis dans les emplacements
// d'installation habituels (un service systemd a souvent un PATH réduit).
func lookPath(name string) string {
	if p, err := exec.LookPath(name); err == nil {
		return p
	}
	home, _ := os.UserHomeDir()
	for _, dir := range []string{filepath.Join(home, ".local", "bin"), filepath.Join(home, ".npm-global", "bin"),
		filepath.Join(home, ".bun", "bin"), "/usr/local/bin", "/opt/homebrew/bin", "/usr/bin"} {
		p := filepath.Join(dir, name)
		if st, err := os.Stat(p); err == nil && !st.IsDir() && st.Mode()&0o111 != 0 {
			return p
		}
	}
	return ""
}

var (
	detectMu    sync.Mutex
	detectCache []ProviderInfo
	detectAt    time.Time
)

var detectTimeout = 10 * time.Second // par CLI ; remplacé par les tests

// Détections et arrêt : DetectProviders est appelé de partout, sans contexte.
// Chaque studio en marche inscrit le sien ici, et son arrêt annule la détection
// en cours.
var (
	detectStopMu sync.Mutex
	detectStops  = map[*detectStop]bool{}
)

type detectStop struct{ ctx context.Context }

// detectionsStopWith lie les détections à ctx. La fonction rendue s'appelle
// après son annulation : elle attend la fin de la détection en cours, puis
// oublie ctx.
func detectionsStopWith(ctx context.Context) func() {
	s := &detectStop{ctx}
	detectStopMu.Lock()
	detectStops[s] = true
	detectStopMu.Unlock()
	return func() {
		detectMu.Lock() // tenu pendant toute une détection
		defer detectMu.Unlock()
		detectStopMu.Lock()
		delete(detectStops, s)
		detectStopMu.Unlock()
	}
}

// detectContext est annulé par l'arrêt de l'un des studios inscrits.
func detectContext() (context.Context, context.CancelFunc) {
	ctx, cancel := context.WithCancel(context.Background())
	detectStopMu.Lock()
	defer detectStopMu.Unlock()
	var unlink []func() bool
	for s := range detectStops {
		if s.ctx.Err() != nil {
			cancel() // à l'arrêt : rien n'est lancé
		}
		unlink = append(unlink, context.AfterFunc(s.ctx, cancel))
	}
	return ctx, func() {
		for _, f := range unlink {
			f()
		}
		cancel()
	}
}

// DetectProviders indique quelles IA sont utilisables sur cette machine.
func DetectProviders(force bool) []ProviderInfo {
	detectMu.Lock()
	defer detectMu.Unlock()
	if !force && detectCache != nil && time.Since(detectAt) < time.Minute {
		return detectCache
	}
	out := make([]ProviderInfo, len(providerCatalog))
	stopped, release := detectContext()
	defer release()
	var wg sync.WaitGroup
	for i, p := range providerCatalog {
		out[i] = p
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			p := &out[i]
			if p.ID == "anthropic" {
				p.Available = os.Getenv("ANTHROPIC_API_KEY") != "" || os.Getenv("ANTHROPIC_AUTH_TOKEN") != "" || anthropicProfileExists()
				return
			}
			path := lookPath(cliBinary[p.ID])
			if path == "" {
				return
			}
			p.Path, p.Available = path, true
			ctx, cancel := context.WithTimeout(stopped, detectTimeout)
			defer cancel()
			cmd := exec.CommandContext(ctx, path, "--version")
			var b bytes.Buffer
			cmd.Stdout = &b
			// runGroup : le groupe entier s'arrête avec la CLI, et un sous-processus
			// qui garde la sortie ouverte ne fait pas attendre sans fin, verrou tenu
			_ = runGroup(cmd)
			// CLI sortie sans erreur : la version écrite est bonne
			if cmd.ProcessState != nil && cmd.ProcessState.Success() {
				p.Version = strings.TrimSpace(strings.SplitN(b.String(), "\n", 2)[0])
			}
		}(i)
	}
	wg.Wait()
	if stopped.Err() == nil { // détection coupée : versions manquantes, à ne pas garder
		detectCache, detectAt = out, time.Now()
	}
	return out
}

func anthropicProfileExists() bool {
	home, _ := os.UserHomeDir()
	_, err := os.Stat(filepath.Join(home, ".config", "anthropic"))
	return err == nil
}

// DefaultProvider choisit la première IA disponible, abonnements d'abord.
func DefaultProvider() string {
	for _, p := range DetectProviders(false) {
		if p.Available && !p.Experiment {
			return p.ID
		}
	}
	return "anthropic"
}

// NewAI construit le client correspondant au réglage.
func NewAI(s Settings) AI {
	switch s.AIProvider {
	case "claude-code":
		return &claudeCodeAI{model: s.Model}
	case "codex":
		return &codexAI{model: s.Model}
	case "gemini":
		return &geminiAI{model: s.Model}
	default:
		return NewClaudeAI(s.Model, s.Effort)
	}
}

// ---------------------------------------------------------------- exécution commune

var cliTimeout = 5 * time.Minute // remplacé par les tests

// runCLI lance une CLI d'IA avec exactement l'environnement `env` (voir buildCLIEnv : liste blanche) et dans un
// répertoire de travail vide et temporaire, supprimé ensuite. Délai dépassé ou demande annulée, elle rend un ownError
// et ce que la CLI a écrit : une réponse complète s'y trouve parfois, déjà payée.
func runCLI(ctx context.Context, bin string, args []string, stdin string, env []string) ([]byte, []byte, error) {
	path := lookPath(bin)
	if path == "" {
		return nil, nil, ownError{fmt.Errorf("%s n'est pas installé sur cette machine", bin)}
	}
	dir, err := os.MkdirTemp("", "xgrowth-ai-")
	if err != nil {
		return nil, nil, err
	}
	defer os.RemoveAll(dir)
	ctx, unlink := cliContext(ctx)
	defer unlink()
	caller := ctx
	ctx, cancel := context.WithTimeout(ctx, cliTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, path, args...)
	cmd.Dir = dir
	cmd.Env = env
	cmd.Stdin = strings.NewReader(stdin)
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	err = runGroup(cmd)
	// CLI sortie sans erreur : sa réponse compte, même si un sous-processus gardait
	// la sortie ouverte ou si le délai est tombé entre-temps
	if cmd.ProcessState != nil && cmd.ProcessState.Success() {
		return stdout.Bytes(), stderr.Bytes(), nil
	}
	if ctx.Err() == context.DeadlineExceeded {
		msg := fmt.Sprintf("%s n'a pas répondu en %s", bin, cliTimeout)
		if caller.Err() != nil { // délai de l'appelant, plus court que le nôtre
			msg = bin + " n'a pas répondu à temps"
		}
		return stdout.Bytes(), stderr.Bytes(), ownError{reworded{msg, context.DeadlineExceeded}}
	}
	if err != nil && ctx.Err() == context.Canceled {
		return stdout.Bytes(), stderr.Bytes(), ownError{reworded{"la demande à " + bin + " a été interrompue", context.Canceled}}
	}
	return stdout.Bytes(), stderr.Bytes(), err
}

func lastLines(b []byte, n int) string {
	lines := strings.Split(strings.TrimSpace(string(b)), "\n")
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	return strings.TrimSpace(strings.Join(lines, " "))
}

// extractJSON récupère le premier objet JSON d'un texte (blocs ``` acceptés).
func extractJSON(s string) string {
	s = strings.TrimSpace(s)
	if i := strings.Index(s, "{"); i >= 0 {
		if j := strings.LastIndex(s, "}"); j > i {
			return s[i : j+1]
		}
	}
	return s
}

func decodeInto(raw []byte, out any, who string) error {
	if err := json.Unmarshal(raw, out); err != nil {
		e := fmt.Errorf("réponse de %s illisible : %w", who, err)
		if len(bytes.TrimSpace(raw)) == 0 {
			return e // rien reçu : sans réponse
		}
		return answered(e)
	}
	return nil
}

// ---------------------------------------------------------------- Claude Code

type claudeCodeAI struct{ model string }

func (c *claudeCodeAI) JSON(ctx context.Context, system, user string, schema map[string]any, out any) error {
	if err := validateModel(c.model); err != nil {
		return err
	}
	stdout, stderr, err := runCLI(ctx, "claude", claudeArgs(system, c.model, schema), user,
		buildCLIEnv(os.Environ(), "claude-code", nil))
	var own ownError
	stopped := errors.As(err, &own) // stdout peut quand même porter une réponse complète
	var res struct {
		IsError          bool            `json:"is_error"`
		Subtype          string          `json:"subtype"`
		Result           string          `json:"result"`
		StructuredOutput json.RawMessage `json:"structured_output"`
		APIErrorStatus   json.RawMessage `json:"api_error_status"` // facultatif
	}
	jerr := json.Unmarshal(bytes.TrimSpace(stdout), &res)
	structured := len(res.StructuredOutput) > 0 && string(res.StructuredOutput) != "null"
	if stopped && (jerr != nil || !res.IsError && res.Result == "" && !structured) {
		return own
	}
	if jerr != nil {
		if err != nil {
			return fmt.Errorf("Claude Code : %v %s", err, lastLines(stderr, 3))
		}
		return fmt.Errorf("Claude Code : sortie inattendue %s", lastLines(stdout, 2))
	}
	var status int
	_ = json.Unmarshal(res.APIErrorStatus, &status) // absent ou illisible : 0
	if res.IsError {
		return aiFailure{fmt.Errorf("Claude Code : %s", firstNonEmpty(res.Result, res.Subtype, lastLines(stderr, 3))), aiAdvice(status, "", "")}
	}
	// CLI en échec sans is_error : on ne sait pas si l'IA a répondu.
	if err != nil && !stopped {
		return aiFailure{fmt.Errorf("Claude Code : %v %s", err, lastLines(stderr, 3)), aiAdvice(status, "", "")}
	}
	if structured {
		return decodeInto(res.StructuredOutput, out, "Claude Code")
	}
	return decodeInto([]byte(extractJSON(res.Result)), out, "Claude Code")
}

// ---------------------------------------------------------------- Codex (ChatGPT)

type codexAI struct{ model string }

func (c *codexAI) JSON(ctx context.Context, system, user string, schema map[string]any, out any) error {
	if err := validateModel(c.model); err != nil {
		return err
	}
	tmp, err := os.MkdirTemp("", "xgrowth-codex-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	schemaFile, lastFile := filepath.Join(tmp, "schema.json"), filepath.Join(tmp, "last.json")
	sch, _ := json.Marshal(schema)
	if err := os.WriteFile(schemaFile, sch, 0o600); err != nil {
		return err
	}
	// CODEX_HOME dédié : config.toml restrictif, identifiants copiés le temps de l'appel.
	home := filepath.Join(tmp, "codex-home")
	if err := os.MkdirAll(home, 0o700); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(home, "config.toml"), []byte(codexConfigTOML()), 0o600); err != nil {
		return err
	}
	auth := &authCopy{src: codexAuthSource(), dst: filepath.Join(home, "auth.json")}
	if err := auth.install(); err != nil {
		return err
	}
	defer auth.syncBack()
	cwd := filepath.Join(tmp, "cwd")
	if err := os.MkdirAll(cwd, 0o700); err != nil {
		return err
	}
	args := codexArgs(c.model, cwd, schemaFile, lastFile)
	prompt := system + "\n\nN'utilise aucun outil et ne lis aucun fichier : réponds directement.\n\n---\n\n" + user
	_, stderr, runErr := runCLI(ctx, "codex", args, prompt, buildCLIEnv(os.Environ(), "codex", map[string]string{"CODEX_HOME": home, "HOME": tmp}))
	raw, rerr := os.ReadFile(lastFile)
	if rerr != nil || len(bytes.TrimSpace(raw)) == 0 {
		var own ownError
		if errors.As(runErr, &own) {
			return own
		}
		if runErr != nil {
			return fmt.Errorf("Codex : %s", codexError(stderr, runErr))
		}
		return errors.New("Codex n'a renvoyé aucune réponse")
	}
	return decodeInto([]byte(extractJSON(string(raw))), out, "Codex")
}

func codexError(stderr []byte, err error) string {
	for _, l := range strings.Split(string(stderr), "\n") {
		if strings.HasPrefix(strings.TrimSpace(l), "ERROR:") {
			l = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(l), "ERROR:"))
			var e struct {
				Error struct {
					Message string `json:"message"`
				} `json:"error"`
			}
			if json.Unmarshal([]byte(l), &e) == nil && e.Error.Message != "" {
				return e.Error.Message
			}
			return l
		}
	}
	return fmt.Sprintf("%v %s", err, lastLines(stderr, 2))
}

// ---------------------------------------------------------------- Gemini CLI (expérimental)

type geminiAI struct{ model string }

func (g *geminiAI) JSON(ctx context.Context, system, user string, schema map[string]any, out any) error {
	if err := validateModel(g.model); err != nil {
		return err
	}
	sch, _ := json.MarshalIndent(schema, "", " ")
	prompt := system + "\n\nRéponds UNIQUEMENT avec un objet JSON conforme à ce schéma, sans texte autour :\n" + string(sch) + "\n\n---\n\n" + user
	tmp, err := os.MkdirTemp("", "xgrowth-gemini-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	// GEMINI_CLI_HOME dédié : politique « tout refuser », MCP vide, identifiants copiés le temps de l'appel.
	cfg := filepath.Join(tmp, ".gemini")
	policy := filepath.Join(cfg, "policies", "deny-all.toml")
	if err := os.MkdirAll(filepath.Dir(policy), 0o700); err != nil {
		return err
	}
	srcDir := geminiHomeSource()
	if err := os.WriteFile(policy, []byte(geminiPolicyTOML), 0o600); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(cfg, "settings.json"), geminiSettings(geminiAuthType(filepath.Join(srcDir, "settings.json"))), 0o600); err != nil {
		return err
	}
	for _, f := range []string{"oauth_creds.json", "google_accounts.json"} {
		a := &authCopy{src: filepath.Join(srcDir, f), dst: filepath.Join(cfg, f)}
		if err := a.install(); err != nil {
			return err
		}
		defer a.syncBack()
	}
	env := buildCLIEnv(os.Environ(), "gemini", map[string]string{"GEMINI_CLI_HOME": tmp, "HOME": tmp})
	stdout, stderr, err := runCLI(ctx, "gemini", geminiArgs(g.model, policy), prompt, env)
	var own ownError
	stopped := errors.As(err, &own) // comme pour Claude Code
	var res struct {
		Response string `json:"response"`
		Error    *struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	if jerr := json.Unmarshal([]byte(extractJSON(string(stdout))), &res); jerr != nil || (res.Response == "" && res.Error == nil) {
		if stopped {
			return own
		}
		if err != nil {
			return fmt.Errorf("Gemini CLI : %v %s", err, lastLines(stderr, 3))
		}
		return decodeInto([]byte(extractJSON(string(stdout))), out, "Gemini CLI")
	}
	if res.Error != nil {
		return fmt.Errorf("Gemini CLI : %s", res.Error.Message)
	}
	return decodeInto([]byte(extractJSON(res.Response)), out, "Gemini CLI")
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}

// ---------------------------------------------------------------- test interactif

type AITestResult struct {
	Provider string `json:"provider"`
	OK       bool   `json:"ok"`
	Sample   string `json:"sample,omitempty"`
	Error    string `json:"error,omitempty"`
	Millis   int64  `json:"ms"`
}

// TestAI envoie une petite demande pour vérifier qu'une IA répond.
func TestAI(ctx context.Context, s Settings) AITestResult {
	start := time.Now()
	var out DraftOut
	err := NewAI(s).JSON(ctx,
		"Tu es la plume d'un compte X francophone. Réponds dans le format demandé.",
		"Écris une phrase d'accroche de 12 mots maximum pour annoncer qu'un studio de posts X vient d'être connecté à son IA. rationale : un mot.",
		draftSchema, &out)
	r := AITestResult{Provider: s.AIProvider, Millis: time.Since(start).Milliseconds()}
	if err != nil {
		r.Error = safeAIError(err).Error()
		if r.Error == aiUnknown { // pas de renvoi vers ce bouton depuis lui-même
			r.Error = aiUnknownTest
		}
	} else {
		r.OK, r.Sample = true, out.Text
	}
	return r
}
