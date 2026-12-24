package main

// Cause d'un échec de l'IA dite avec nos phrases, mention d'actualité alignée
// sur DraftNews, erreurs de X sans texte brut, découpage d'un fil.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"
	"time"
)

func apiErrorBody(kind, code string) string {
	details := ""
	if code != "" {
		details = `,"details":{"error_code":"` + code + `"}`
	}
	return `{"type":"error","error":{"type":"` + kind + `","message":"` + providerMarker + `"` + details + `}}`
}

func TestAITestSaysWhyWithOurOwnWords(t *testing.T) {
	// le SDK réessaie 429 et 5xx : sans attente ici
	for _, c := range []struct {
		status     int
		kind, code string
		want       string
	}{
		{401, "authentication_error", "", "vous n'êtes pas connecté"},
		{401, "", "", "vous n'êtes pas connecté"},
		{403, "permission_error", "", "Accès refusé"},
		{403, "", "", "Accès refusé"},
		{400, "billing_error", "", "Quota ou dépense"},
		{402, "", "", "Quota ou dépense"},
		{429, "rate_limit_error", "enforced_spend_limit_reached", "Quota ou dépense"},
		{429, "rate_limit_error", "contract_spend_limit_reached", "Quota ou dépense"},
		{400, "invalid_request_error", "organization_on_hold", "Accès refusé"},
		{429, "rate_limit_error", "", "Trop de demandes"},
		{429, "", "", "Trop de demandes"},
		{529, "overloaded_error", "", "surchargée ou indisponible"},
		{500, "api_error", "", "surchargée ou indisponible"},
		{503, "", "", "surchargée ou indisponible"},
		{404, "not_found_error", "", "Modèle introuvable"},
		{404, "", "", "Modèle introuvable"},
		{400, "invalid_request_error", "", "sans dire pourquoi"},
		{400, "invalid_request_error", "code_inconnu", "sans dire pourquoi"},
		{418, "", "", "sans cause reconnue"},
	} {
		t.Run(fmt.Sprint(c.status, c.kind, c.code), func(t *testing.T) {
			fakeClaudeAPIServer(t, c.status, apiErrorBody(c.kind, c.code))
			t.Setenv("ANTHROPIC_MAX_RETRIES", "0")
			r := TestAI(context.Background(), Settings{AIProvider: "anthropic"})
			if r.OK || !strings.Contains(r.Error, c.want) || strings.Contains(r.Error, providerMarker) || strings.Contains(r.Error, "« Tester »") {
				t.Fatalf("bilan : %+v, attendu %q", r, c.want)
			}
		})
	}
}

func TestClaudeCodeStatusIsUsedOnlyWhenPresent(t *testing.T) {
	for _, c := range []struct{ field, exit, want string }{
		{`,"api_error_status":401`, "0", "vous n'êtes pas connecté"},
		{`,"api_error_status":429`, "1", "Trop de demandes"},
		{``, "0", "sans cause reconnue"},
		{`,"api_error_status":null`, "0", "sans cause reconnue"},
		{`,"api_error_status":"illisible"`, "1", "sans cause reconnue"},
	} {
		fakeAICLI(t, "claude", `cat >/dev/null; echo '{"is_error":true,"result":"`+providerMarker+`"`+c.field+`}'; exit `+c.exit)
		r := TestAI(context.Background(), Settings{AIProvider: "claude-code"})
		if !strings.Contains(r.Error, c.want) || strings.Contains(r.Error, providerMarker) {
			t.Errorf("%q : %q, attendu %q", c.field, r.Error, c.want)
		}
	}
}

func TestOtherProvidersNeverSendBackToTheTestButton(t *testing.T) {
	for provider, bin := range map[string]string{"codex": "codex", "gemini": "gemini"} {
		fakeAICLI(t, bin, `echo "`+providerMarker+`" >&2; exit 1`)
		r := TestAI(context.Background(), Settings{AIProvider: provider})
		if r.Error != aiUnknownTest || strings.Contains(r.Error, "« Tester »") {
			t.Errorf("%s : %q", provider, r.Error)
		}
	}
}

func TestCLIProvidersKeepOurOwnMessages(t *testing.T) {
	for provider, bin := range map[string]string{"claude-code": "claude", "codex": "codex", "gemini": "gemini"} {
		t.Run(provider+"/absente", func(t *testing.T) {
			t.Setenv("PATH", t.TempDir())
			t.Setenv("HOME", t.TempDir())
			if lookPath(bin) != "" {
				t.Skip(bin + " installé dans un dossier système")
			}
			r := TestAI(context.Background(), Settings{AIProvider: provider})
			if r.Error != bin+" n'est pas installé sur cette machine" {
				t.Fatalf("%q", r.Error)
			}
		})
		t.Run(provider+"/délai", func(t *testing.T) {
			fakeAICLI(t, bin, `echo "`+providerMarker+`" >&2; exec sleep 5`)
			ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
			defer cancel()
			err := safeAIError(NewAI(Settings{AIProvider: provider}).JSON(ctx, "s", "u", draftSchema, &DraftOut{}))
			if !errors.Is(err, context.DeadlineExceeded) || err.Error() != bin+" n'a pas répondu à temps" {
				t.Fatalf("%v", err)
			}
		})
		t.Run(provider+"/annulation", func(t *testing.T) {
			fakeAICLI(t, bin, `exec sleep 5`)
			ctx, cancel := context.WithCancel(context.Background())
			cancel()
			err := safeAIError(NewAI(Settings{AIProvider: provider}).JSON(ctx, "s", "u", draftSchema, &DraftOut{}))
			if !errors.Is(err, context.Canceled) || err.Error() != "la demande à "+bin+" a été interrompue" {
				t.Fatalf("%v", err)
			}
		})
	}
}

// Le texte du fournisseur placé à côté de notre message ne sort pas avec lui.
func TestSafeAIErrorReturnsOnlyOurMessage(t *testing.T) {
	own := ownError{errors.New("notre message")}
	for _, err := range []error{
		fmt.Errorf("%s : %w", providerMarker, own),
		errors.Join(errors.New(providerMarker), own),
	} {
		if got := safeAIError(err).Error(); got != "notre message" {
			t.Errorf("%q", got)
		}
	}
}

func TestStoppedNewsMentionFollowsDraftNews(t *testing.T) {
	for name, change := range map[string]func(e *env, d *Data){
		"témoin":                   func(*env, *Data) {},
		"trop ancien":              func(e *env, d *Data) { d.Items[0].FetchedAt = e.now.Add(-30 * 24 * time.Hour) },
		"source plus principale":   func(_ *env, d *Data) { d.Account("main").Watch[0].Primary = false },
		"actualités coupées":       func(_ *env, d *Data) { d.Account("main").Sources.News = false },
		"déjà traité":              func(_ *env, d *Data) { d.Items[0].Status = ItemDrafted },
		"déjà rédigé en actualité": nil,
	} {
		t.Run(name, func(t *testing.T) {
			e := newEnv(t)
			e.newsItem(t, "n1")
			if err := e.st.store.Update(func(d *Data) error {
				d.AITries = map[string]AITry{aiKey(aiNews, "n1"): {Lost: aiMaxLost}}
				if change != nil {
					change(e, d)
				}
				return nil
			}); err != nil {
				t.Fatal(err)
			}
			if change == nil {
				if err := e.st.updateSources("main", func(_ *Data, x *SourceState) { x.NewsDone = []string{"n1"} }); err != nil {
					t.Fatal(err)
				}
			}
			got := stateStopped(t, e)[aiNews]
			if name == "témoin" != slices.Equal(got, []string{"n1"}) {
				t.Fatalf("signalés : %v", got)
			}
		})
	}
}

func TestCampaignAndReplyHideRawXErrors(t *testing.T) {
	e := newEnv(t)
	e.st.backendFor = BackendFor
	fake := fakeCLI(t, "agentx", `echo "auth_token=`+providerMarker+`" >&2; exit 1`)
	t.Setenv("AGENTX_BIN", fake+string(os.PathSeparator)+"agentx")
	if err := e.st.store.Update(func(d *Data) error {
		a := d.Account("main")
		a.Backend, a.AgentxAccount = "agentx", "main"
		d.Campaigns = []*Campaign{{ID: "c1", Name: "Campagne", Account: "main", Active: true, SearchesPerDay: 3,
			Pains: []Pain{{ID: "d1", Active: true, Searches: []string{"studio"}}}}}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	var logged []string
	e.st.logf = func(f string, a ...any) { logged = append(logged, fmt.Sprintf(f, a...)) }
	h := buildHandler(e.st, ServeOptions{NoAuth: true})
	run := e.st.RunCampaign(context.Background(), "c1", true)
	if run.Searches != 1 || !strings.Contains(run.Error, "lecture sur X impossible") {
		t.Fatalf("campagne : %+v", run)
	}
	outputs := []string{run.Error}
	for _, quote := range []bool{false, true} {
		_, out := apiPost(t, h, "/api/reply", fmt.Sprintf(`{"account":"main","ref":"123456","quote":%t}`, quote))
		if !strings.Contains(out, "lecture sur X impossible") {
			t.Fatalf("réponse : %s", out)
		}
		outputs = append(outputs, out)
	}
	b, _ := json.Marshal(e.st.store.Snapshot())
	for _, s := range append(outputs, string(b), strings.Join(logged, "\n")) {
		if strings.Contains(s, providerMarker) {
			t.Fatalf("texte brut de X : %s", s)
		}
	}
}

func TestXReadAdviceNamesTheRealButton(t *testing.T) {
	if got := xReadError(errors.New("x")); !strings.Contains(got, "« Vérifier la connexion »") {
		t.Fatal(got)
	}
}

func newsPosts(t *testing.T, e *env, n int) []string {
	t.Helper()
	var all []string
	for i := range n {
		all = append(all, fmt.Sprintf("p%02d", i))
		e.newsFrom(t, "src", all[i])
	}
	if err := e.st.store.Update(func(d *Data) error {
		d.Account("main").Watch = d.Account("main").Watch[:1]
		for i, it := range d.Items {
			it.FetchedAt = e.now.Add(-time.Hour + time.Duration(i)*time.Second)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	return all
}

// keepNewsRecent : le fil ne dépasse jamais l'âge maximum pendant l'essai.
func keepNewsRecent(e *env) {
	_ = e.st.store.Update(func(d *Data) error {
		for i, it := range d.Items {
			it.FetchedAt = e.now.Add(-time.Hour + time.Duration(i)*time.Second)
		}
		return nil
	})
}

func TestFourMinuteOutageGivesOneDraft(t *testing.T) {
	for _, n := range []int{3, 5, 20} {
		t.Run(fmt.Sprint(n), func(t *testing.T) {
			e := newEnv(t)
			newsPosts(t, e, n)
			start := e.now
			e.ai.fail = func(string) error {
				if e.now.Sub(start) < 4*time.Minute {
					return errDown
				}
				return nil
			}
			drafts := 0
			for range 60 {
				for _, r := range e.st.DraftNews(context.Background()) {
					drafts += r.Drafted
				}
				e.now = e.now.Add(time.Minute)
			}
			done := e.st.sourceStatesSnapshot().get("main").NewsDone
			if len(done) != n {
				t.Fatalf("%d post(s) rédigés sur %d", len(done), n)
			}
			if drafts != 1 {
				t.Fatalf("%d brouillons", drafts)
			}
		})
	}
}

// Maximum d'appels d'un fil de n posts quand rien n'aboutit.
func TestNewsThreadCallMaximum(t *testing.T) {
	for name, c := range map[string]struct {
		fail      error
		max       func(n int) int
		wholeUpTo int
	}{
		"sans réponse":           {errDown, func(n int) int { return 6 + 18*n }, aiNewsWholeLost},
		"réponses inutilisables": {answered(errDown), func(n int) int { return 2 + 3*n }, aiNewsWholeUnusable},
	} {
		for _, n := range []int{1, 2, 3, 20} {
			t.Run(fmt.Sprint(name, "/", n), func(t *testing.T) {
				e := newEnv(t)
				all := newsPosts(t, e, n)
				calls, whole := 0, 0
				e.ai.fail = func(user string) error {
					calls++
					if strings.Contains(user, "Annonce "+all[0]) && strings.Contains(user, "Annonce "+all[n-1]) {
						whole++
					}
					return c.fail
				}
				for range 700 {
					e.st.DraftNews(context.Background())
					e.now = e.now.Add(aiRetryMax)
					keepNewsRecent(e)
				}
				d := e.st.store.Snapshot()
				for _, id := range all {
					if !d.aiExhausted(aiNews, id) {
						t.Fatalf("%s pas épuisé", id)
					}
				}
				if calls > c.max(n) || (n < 3 && calls != c.max(n)) {
					t.Fatalf("%d appels, %d au plus", calls, c.max(n))
				}
				if n > 1 && whole != c.wholeUpTo {
					t.Fatalf("fil entier essayé %d fois, attendu %d", whole, c.wholeUpTo)
				}
				t.Logf("%d post(s) : %d appels, maximum %d", n, calls, c.max(n))
			})
		}
	}
}

func chunkIDs(d *Data, thread []*Item, now time.Time) []string {
	var out []string
	for _, it := range d.aiNewsChunk(thread, now) {
		out = append(out, it.ID)
	}
	return out
}

// Les trois règles du morceau : dus seulement, les moins essayés d'abord, rendu
// dans l'ordre chronologique.
func TestNewsChunkRules(t *testing.T) {
	now := time.Date(2026, 1, 10, 12, 0, 0, 0, time.UTC)
	var thread []*Item
	for i, id := range []string{"a", "b", "c", "d"} {
		thread = append(thread, &Item{ID: id, FetchedAt: now.Add(time.Duration(i-10) * time.Minute)})
	}
	old, older := now.Add(-2*time.Hour), now.Add(-3*time.Hour)
	tries := func(m map[string]AITry) *Data {
		d := &Data{AITries: map[string]AITry{}}
		for id, t := range m {
			d.AITries[aiKey(aiNews, id)] = t
		}
		return d
	}
	t.Run("les moins essayés d'abord", func(t *testing.T) {
		d := tries(map[string]AITry{"a": {Lost: 8, At: older}, "b": {Lost: 8, At: older}, "c": {Lost: 6, At: old}, "d": {Lost: 6, At: old}})
		if got := chunkIDs(d, thread, now); !slices.Equal(got, []string{"c", "d"}) {
			t.Fatal(got)
		}
	})
	t.Run("dus seulement", func(t *testing.T) {
		d := tries(map[string]AITry{"a": {Lost: aiMaxLost, At: old}, "b": {Lost: 1, At: now}})
		if got := chunkIDs(d, thread, now); !slices.Equal(got, []string{"c", "d"}) {
			t.Fatal(got)
		}
	})
	t.Run("ordre chronologique", func(t *testing.T) {
		d := tries(map[string]AITry{"a": {Lost: 2, At: old}, "b": {Lost: 1, At: old}})
		if got := chunkIDs(d, thread, now); !slices.Equal(got, []string{"a", "b", "c", "d"}) {
			t.Fatal(got)
		}
	})
}
