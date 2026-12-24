package main

// Panne de l'IA contre réponse inutilisable : une panne n'épuise pas les
// contenus, et un contenu fautif ne bloque pas les autres.

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"
)

// run rejoue des heures de planificateur : sans fsync, la durabilité n'est pas
// l'objet de ces tests.
func (e *env) run(t *testing.T, minutes int) []int {
	t.Helper()
	e.st.store.noFsync = true
	return e.minutes(t, minutes, e.ai.count, func() { e.st.TickAI(t.Context()) })
}

func ids(prefix string, n int) []string {
	out := make([]string, n)
	for i := range out {
		out[i] = fmt.Sprintf("%s%02d", prefix, i)
	}
	return out
}

func TestAIOutageOfThreeHoursThenRecovery(t *testing.T) {
	cases := map[string]struct {
		items int
		setup func(t *testing.T, e *env)
		done  func(d *Data) bool
	}{
		"tri": {30,
			func(t *testing.T, e *env) { e.pending(t, ids("i", 30)...) },
			func(d *Data) bool {
				return !slices.ContainsFunc(d.Items, func(it *Item) bool { return it.TriagedAt == nil })
			}},
		"actualités": {1,
			func(t *testing.T, e *env) { e.newsItem(t, "n1") },
			func(d *Data) bool { return d.Item("n1").Status == ItemDrafted }},
		"synthèse": {3,
			func(t *testing.T, e *env) { e.feedbacks(t, false, "l1", "l2", "l3") },
			func(d *Data) bool {
				return !slices.ContainsFunc(d.Learnings, func(l Learning) bool { return l.SynthesizedAt == nil })
			}},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			e := newEnv(t)
			c.setup(t, e)
			e.ai.fail = func(string) error { return errDown }
			at := e.run(t, 180)
			// 6 appels la première heure, puis 1 par heure
			if want := append(slices.Clone(hourDown), 63, 123); !slices.Equal(at, want) {
				t.Fatalf("appels aux minutes %v, attendu %v", at, want)
			}
			for k, v := range e.st.store.Snapshot().AITries {
				if !strings.Contains(k, "-queue:") && v.Count != 0 {
					t.Fatalf("la panne a consommé les 5 essais : %s %+v", k, v)
				}
			}
			e.ai.fail = nil
			calls := len(e.run(t, 70))
			d := e.st.store.Snapshot()
			if !c.done(d) || len(d.AITries) != 0 {
				t.Fatalf("contenus non traités seuls après la panne : %v", d.AITries)
			}
			if calls < 1 || calls > c.items {
				t.Fatalf("%d appel(s) après la panne pour %d contenu(s)", calls, c.items)
			}
		})
	}
}

// Un contenu fait échouer chaque appel qui le contient : les autres passent, et
// lui s'arrête à son plafond.
func TestPoisonTriageItem(t *testing.T) {
	cases := map[string]struct {
		err         error
		count, lost int
	}{
		"sans réponse": {errDown, 0, aiMaxLost},
		"refusé (413)": {answered(errDown), aiMaxTries, 0},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			e := newEnv(t)
			all := ids("i", 10)
			e.pending(t, all...)
			poisoned := 0
			e.ai.fail = func(user string) error {
				if strings.Contains(user, `id="i04"`) {
					poisoned++
					return c.err
				}
				return nil
			}
			e.run(t, 24*60+120)
			d := e.st.store.Snapshot()
			for _, id := range all {
				if done := d.Item(id).TriagedAt != nil; done == (id == "i04") {
					t.Fatalf("%s : noté=%v", id, done)
				}
			}
			got := d.AITries[aiKey(aiTriage, "i04")]
			if got.Count != c.count || got.Lost != c.lost {
				t.Fatalf("compteurs %+v, attendu %d et %d", got, c.count, c.lost)
			}
			calls := poisoned
			e.run(t, 180)
			if poisoned != calls {
				t.Fatal("contenu encore essayé après son plafond")
			}
			// l'action manuelle marche toujours
			e.ai.fail = nil
			e.st.TriagePending(t.Context(), "main", false, false)
			if e.st.store.Snapshot().Item("i04").TriagedAt == nil {
				t.Fatal("tri à la main impossible")
			}
		})
	}
}

// Après un appel sans réponse, les contenus jamais essayés passent d'abord.
func TestNeverTriedContentsGoFirstAfterALostCall(t *testing.T) {
	e := newEnv(t)
	e.pending(t, ids("i", 30)...)
	var seen []string
	e.ai.fail = func(user string) error {
		seen = append(seen, user)
		return errDown
	}
	e.run(t, 2)
	if len(seen) != 2 {
		t.Fatalf("%d appel(s)", len(seen))
	}
	for i := 20; i < 30; i++ {
		if !strings.Contains(seen[1], fmt.Sprintf(`id="i%02d"`, i)) {
			t.Fatalf("i%02d, jamais essayé, absent du 2e appel", i)
		}
	}
}

func (e *env) newsFrom(t *testing.T, source, id string) {
	t.Helper()
	if err := e.st.store.Update(func(d *Data) error {
		a := d.Account("main")
		a.Sources.News = true
		a.Watch = append(a.Watch, WatchTarget{Kind: "user", Value: source, Primary: true})
		d.Items = append(d.Items, &Item{ID: id, Account: "main", Source: "watch:user:" + source, Text: "Annonce " + id, Status: ItemPending, FetchedAt: e.now.Add(-time.Hour)})
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

func TestPoisonNewsThreadDoesNotBlockTheOtherSources(t *testing.T) {
	e := newEnv(t)
	e.newsFrom(t, "aaa", "n1")
	e.newsFrom(t, "bbb", "n2")
	e.ai.fail = func(user string) error {
		if strings.Contains(user, "Annonce n1") {
			return errDown
		}
		return nil
	}
	e.run(t, 5)
	d := e.st.store.Snapshot()
	if d.Item("n2").Status != ItemDrafted || d.Item("n1").Status != ItemPending {
		t.Fatalf("n1 %s, n2 %s", d.Item("n1").Status, d.Item("n2").Status)
	}
}

func TestPoisonFeedbackDoesNotBlockTheOtherFeedback(t *testing.T) {
	e := newEnv(t)
	all := ids("l", 10)
	e.feedbacks(t, false, all...)
	e.ai.fail = func(user string) error {
		if strings.Contains(user, "[l02]") {
			return errDown
		}
		return nil
	}
	// une synthèse réussie par semaine : quelques semaines suffisent
	for range 6 {
		e.run(t, 6*60)
		e.now = e.now.Add(8 * 24 * time.Hour)
	}
	for _, l := range e.st.store.Snapshot().Learnings {
		// les deux derniers voisins restent sous le seuil de 3 retours
		if l.ID == "l02" && l.SynthesizedAt != nil {
			t.Fatal("retour fautif synthétisé")
		}
	}
	left := 0
	for _, l := range e.st.store.Snapshot().Learnings {
		if l.SynthesizedAt == nil {
			left++
		}
	}
	if left > 2 {
		t.Fatalf("%d retours non synthétisés, le fautif en bloque d'autres", left)
	}
}

// Seule une réponse de l'IA compte dans les 5 essais ; dans le doute, non.
func TestAIErrorFamilies(t *testing.T) {
	apiErr := `{"type":"error","error":{"type":"x","message":"m"}}`
	call := func(t *testing.T, ai AI) error {
		var out DraftOut
		err := ai.JSON(context.Background(), "s", "u", draftSchema, &out)
		if err == nil {
			t.Fatal("erreur attendue")
		}
		return err
	}
	api := []struct {
		name, body string
		status     int
		answered   bool
	}{
		{"illisible", claudeMsg("end_turn", `{"text": `), 200, true},
		{"refus", claudeMsg("refusal", ""), 200, true},
		{"tronquée", claudeMsg("max_tokens", `{"text":`), 200, true},
		// un plafond de dépense répond aussi en 400 : dans le doute, sans réponse
		{"HTTP 400", apiErr, 400, false},
		{"HTTP 413", apiErr, 413, true},
		{"HTTP 401", apiErr, 401, false},
		{"HTTP 403", apiErr, 403, false},
		{"HTTP 429", apiErr, 429, false},
		{"HTTP 500", apiErr, 500, false},
		{"HTTP 529", apiErr, 529, false},
	}
	for _, c := range api {
		t.Run("API "+c.name, func(t *testing.T) {
			fakeClaudeAPIServer(t, c.status, c.body)
			err := call(t, NewClaudeAI("", ""))
			if got := errors.Is(err, errAIAnswered); got != c.answered {
				t.Fatalf("répondu=%v pour %v", got, err)
			}
		})
	}
	cli := []struct {
		name, script string
		answered     bool
	}{
		{"réponse illisible", `echo '{"result":"pas du JSON"}'`, true},
		{"échec sans sortie", `exit 1`, false},
		{"erreur signalée", `echo '{"is_error":true,"result":"API Error: 529"}'; exit 1`, false},
		{"sortie sans réponse", `echo '{}'; exit 1`, false},
		{"réponse vide", `echo '{"result":""}'`, false},
		{"échec avec un texte", `echo '{"result":"pas du JSON"}'; exit 1`, false},
		{"échec avec une réponse", `echo '{"structured_output":{"text":"t","rationale":"r"}}'; exit 1`, false},
	}
	for _, c := range cli {
		t.Run("CLI "+c.name, func(t *testing.T) {
			fakeAICLI(t, "claude", "cat >/dev/null\n"+c.script)
			err := call(t, &claudeCodeAI{})
			if got := errors.Is(err, errAIAnswered); got != c.answered {
				t.Fatalf("répondu=%v pour %v", got, err)
			}
		})
	}
}
