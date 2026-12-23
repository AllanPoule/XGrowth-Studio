package main

// KIN-1472 : essais IA automatiques espacés et plafonnés. Horloge simulée, un
// passage par minute comme le planificateur.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"
)

var errDown = errors.New("IA en panne, détail du fournisseur")

// forgetAI répond sans erreur mais sans rien rendre (tri) ni rédiger (brouillons).
type forgetAI struct{ e *env }

func (f forgetAI) JSON(ctx context.Context, system, user string, schema map[string]any, out any) error {
	f.e.ai.mu.Lock()
	f.e.ai.calls++
	f.e.ai.mu.Unlock()
	return nil // out reste vide : réponse valide, contenu oublié
}

// partialAI oublie un seul identifiant du tri.
type partialAI struct{ forgotten string }

func (p partialAI) JSON(ctx context.Context, system, user string, schema map[string]any, out any) error {
	var results []map[string]any
	for _, part := range strings.Split(user, `<contenu_x id="`)[1:] {
		if id := part[:strings.Index(part, `"`)]; id != p.forgotten {
			results = append(results, map[string]any{"id": id, "score": 8, "keep": true, "reason": "r", "angle": "a"})
		}
	}
	b, _ := json.Marshal(map[string]any{"results": results})
	return json.Unmarshal(b, out)
}

// minutes rejoue un passage par minute pendant n minutes et rend les minutes
// (depuis le début) où l'IA a été appelée.
func (e *env) minutes(t *testing.T, n int, calls func() int, pass func()) []int {
	t.Helper()
	var at []int
	for m := range n {
		before := calls()
		pass()
		for range calls() - before {
			at = append(at, m)
		}
		e.now = e.now.Add(time.Minute)
	}
	return at
}

func (e *env) pending(t *testing.T, ids ...string) {
	t.Helper()
	if err := e.st.store.Update(func(d *Data) error {
		d.Account("main").AutoTriage = true
		for _, id := range ids {
			d.Items = append(d.Items, &Item{ID: id, Account: "main", Source: "manual", Text: "Contenu " + id, Status: ItemPending, FetchedAt: e.now})
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

func (e *env) newsItem(t *testing.T, id string) {
	t.Helper()
	if err := e.st.store.Update(func(d *Data) error {
		a := d.Account("main")
		a.Sources.News, a.Watch = true, []WatchTarget{{Kind: "user", Value: "src", Primary: true}}
		d.Items = append(d.Items, &Item{ID: id, Account: "main", Source: "watch:user:src", Text: "Annonce " + id, Status: ItemPending, FetchedAt: e.now.Add(-time.Hour)})
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

func (e *env) feedbacks(t *testing.T, ignored bool, ids ...string) {
	t.Helper()
	if err := e.st.store.Update(func(d *Data) error {
		d.Settings.AutoSynthesis = true
		for _, id := range ids {
			d.Learnings = append(d.Learnings, Learning{ID: id, Account: "main", Text: "Retour " + id, CreatedAt: e.now, Ignored: ignored})
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

func (e *env) logLines(substr string) []string {
	var out []string
	for _, l := range e.st.store.Snapshot().Log {
		if strings.Contains(l.Message, substr) {
			out = append(out, l.Message)
		}
	}
	return out
}

var (
	fiveTries = []int{0, 1, 3, 7, 15} // réponses inutilisables : 5 au plus
	hourDown  = []int{0, 1, 3, 7, 15, 31}
)

// useless : l'IA a répondu, mais sa réponse ne sert pas.
func useless(string) error { return answered(errDown) }

func TestAIRetryDelayDoublesUpToAnHour(t *testing.T) {
	var got []time.Duration
	for n := 1; n <= 9; n++ {
		got = append(got, aiRetryDelay(n)/time.Minute)
	}
	if want := []time.Duration{1, 2, 4, 8, 16, 32, 60, 60, 60}; !slices.Equal(got, want) {
		t.Fatalf("attentes %v, attendu %v", got, want)
	}
}

// Les cas du constat, rejoués sur 60 minutes simulées.
func TestAITriesOverOneHour(t *testing.T) {
	triage := func(t *testing.T, e *env) { e.pending(t, "i1") }
	news := func(t *testing.T, e *env) { e.newsItem(t, "n1") }
	synthesis := func(t *testing.T, e *env) { e.feedbacks(t, false, "l1", "l2", "l3") }
	down := func(e *env) { e.ai.fail = func(string) error { return errDown } }
	bad := func(e *env) { e.ai.fail = useless }
	forget := func(e *env) { e.st.ai = func(Settings) AI { return forgetAI{e} } }
	cases := []struct {
		name, log, family string
		setup             func(t *testing.T, e *env)
		ai                func(e *env)
		want              []int
	}{
		{"tri, IA en panne", "tri IA", "sans réponse", triage, down, hourDown},
		{"tri, réponse inutilisable", "tri IA", "inutilisable", triage, bad, fiveTries},
		{"tri, contenu oublié", "tri IA", "réponse incomplète", triage, forget, fiveTries},
		{"actualités, IA en panne", "actualité de src", "sans réponse", news, down, hourDown},
		{"actualités, réponse inutilisable", "actualité de src", "inutilisable", news, bad, fiveTries},
		{"actualités, aucun brouillon rendu", "actualité de src", "inutilisable", news, forget, fiveTries},
		{"synthèse, IA en panne", "synthèse des retours", "sans réponse", synthesis, down, hourDown},
		{"synthèse, réponse inutilisable", "synthèse des retours", "inutilisable", synthesis, bad, fiveTries},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			e := newEnv(t)
			c.setup(t, e)
			c.ai(e)
			at := e.minutes(t, 60, e.ai.count, func() { e.st.TickAI(t.Context()) })
			if !slices.Equal(at, c.want) {
				t.Fatalf("appels aux minutes %v, attendu %v", at, c.want)
			}
			lines := e.logLines(c.log)
			if len(lines) != len(at) {
				t.Fatalf("%d ligne(s) de journal pour %d essai(s) : %q", len(lines), len(at), lines)
			}
			for _, l := range lines {
				if strings.Contains(l, errDown.Error()) {
					t.Fatalf("message du fournisseur au journal : %q", l)
				}
				if !strings.Contains(l, c.family) {
					t.Fatalf("famille %q absente : %q", c.family, l)
				}
			}
			// le contenu reste visible, en attente
			for _, it := range e.st.store.Snapshot().Items {
				if it.Status != ItemPending || it.TriagedAt != nil {
					t.Fatalf("contenu modifié : %+v", it)
				}
			}
		})
	}
}

func TestSynthesisOfIgnoredFeedbackNeitherCallsNorLogs(t *testing.T) {
	e := newEnv(t)
	e.feedbacks(t, true, "l1", "l2", "l3")
	at := e.minutes(t, 60, e.ai.count, func() { e.st.TickAI(t.Context()) })
	if lines := e.logLines("synthèse"); len(at) != 0 || len(lines) != 0 {
		t.Fatalf("retours ignorés : %d appel(s), lignes %q", len(at), lines)
	}
}

// Le compteur est sur le disque avant l'appel : un redémarrage, même pendant
// l'appel, ne le remet pas à zéro.
func TestAITriesAreWrittenBeforeTheCallAndSurviveRestart(t *testing.T) {
	e := newEnv(t)
	e.pending(t, "i1")
	var seen []int
	e.ai.fail = func(string) error {
		// pendant l'appel, l'essai est déjà écrit « sans réponse » : c'est ce
		// qui reste après un arrêt
		seen = append(seen, onDisk(t, e).AITries[aiKey(aiTriage, "i1")].Lost)
		return errDown
	}
	at := e.minutes(t, 60, e.ai.count, func() {
		restart(t, e)
		e.st.TickAI(t.Context())
	})
	if !slices.Equal(at, hourDown) || !slices.Equal(seen, []int{1, 2, 3, 4, 5, 6}) {
		t.Fatalf("appels %v, compteurs sur disque au moment de l'appel %v", at, seen)
	}
}

func TestNoAICallWhenTheTryCannotBeWritten(t *testing.T) {
	cases := map[string]struct {
		setup func(t *testing.T, e *env)
		run   func(t *testing.T, e *env)
	}{
		"tri": {
			func(t *testing.T, e *env) { e.pending(t, "i1") },
			func(t *testing.T, e *env) { e.st.TriagePending(t.Context(), "", true, false) },
		},
		"actualités": {
			func(t *testing.T, e *env) { e.newsItem(t, "n1") },
			func(t *testing.T, e *env) { e.st.DraftNews(t.Context()) },
		},
		"synthèse": {
			func(t *testing.T, e *env) { e.feedbacks(t, false, "l1", "l2", "l3") },
			func(t *testing.T, e *env) { _, _ = e.st.synthesize(t.Context(), "", true) },
		},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			e := newEnv(t)
			c.setup(t, e)
			restore := breakSave(t, e.st.store.path)
			c.run(t, e)
			if n := e.ai.count(); n != 0 {
				t.Fatalf("%d appel(s) IA sans essai écrit", n)
			}
			// un essai qui n'a pas eu lieu n'est pas compté, même en mémoire
			if tries := e.st.store.Snapshot().AITries; len(tries) != 0 {
				t.Fatalf("essai compté sans appel : %v", tries)
			}
			restore()
			c.run(t, e)
			if n := e.ai.count(); n != 1 {
				t.Fatalf("disque réparé : %d appel(s), attendu 1", n)
			}
		})
	}
}

// La synthèse automatique ne compte que les retours à apprendre et encore
// essayables, et les retours épuisés ne retiennent pas les nouveaux.
func TestSynthesisCountsOnlyUsableFeedback(t *testing.T) {
	e := newEnv(t)
	e.feedbacks(t, false, "l1", "l2")
	e.feedbacks(t, true, "x1")
	e.st.TickAI(t.Context())
	if n := e.ai.count(); n != 0 {
		t.Fatalf("2 retours à apprendre et 1 ignoré : %d appel(s)", n)
	}

	e.feedbacks(t, false, "l3")
	e.ai.fail = useless
	for range 60 {
		e.st.TickAI(t.Context())
		e.now = e.now.Add(time.Minute)
	}
	e.ai.fail = nil
	calls := e.ai.count()
	e.feedbacks(t, false, "l4", "l5")
	e.now = e.now.Add(2 * time.Hour)
	e.st.TickAI(t.Context())
	if n := e.ai.count() - calls; n != 0 {
		t.Fatalf("2 retours nouveaux seulement : %d appel(s)", n)
	}

	e.feedbacks(t, false, "l6")
	e.st.TickAI(t.Context())
	if n := e.ai.count() - calls; n != 1 {
		t.Fatalf("3 retours nouveaux : %d appel(s), attendu 1", n)
	}
	for _, l := range e.st.store.Snapshot().Learnings {
		if done, want := l.SynthesizedAt != nil, slices.Contains([]string{"l4", "l5", "l6"}, l.ID); done != want {
			t.Fatalf("retour %s : synthétisé=%v", l.ID, done)
		}
	}
}

// Deux passages concurrents (serveur et ligne de commande) : un seul réserve.
func TestSecondReservationOfTheSameContentIsRefused(t *testing.T) {
	e := newEnv(t)
	if _, err := e.st.reserveAI(aiTriage, "main", []string{"i1"}); err != nil {
		t.Fatal(err)
	}
	if _, err := e.st.reserveAI(aiTriage, "main", []string{"i1"}); !errors.Is(err, errAINotDue) {
		t.Fatalf("seconde réservation : %v", err)
	}
	// la file passée, le contenu attend encore son propre délai
	if err := e.st.store.Update(func(d *Data) error { delete(d.AITries, aiQueueKey(aiTriage, "main")); return nil }); err != nil {
		t.Fatal(err)
	}
	if _, err := e.st.reserveAI(aiTriage, "main", []string{"i1"}); !errors.Is(err, errAINotDue) {
		t.Fatalf("contenu en attente réservé : %v", err)
	}
}

// IA en panne et beaucoup de contenus : la file attend, on ne passe pas au
// contenu suivant à chaque minute.
func TestFailingAIIsNotCalledOnOtherContents(t *testing.T) {
	e := newEnv(t)
	var ids []string
	for i := range 100 {
		ids = append(ids, fmt.Sprintf("i%03d", i))
	}
	e.pending(t, ids...)
	e.ai.fail = func(string) error { return errDown }
	at := e.minutes(t, 60, e.ai.count, func() { e.st.TickAI(t.Context()) })
	if want := []int{0, 1, 3, 7, 15, 31}; !slices.Equal(at, want) {
		t.Fatalf("appels aux minutes %v, attendu %v", at, want)
	}
}

// Un contenu toujours oublié est abandonné après 5 essais ; les autres sont
// notés, et l'action manuelle le reprend.
func TestForgottenItemIsDroppedThenHandledByHand(t *testing.T) {
	e := newEnv(t)
	e.pending(t, "i1", "i2")
	e.st.ai = func(Settings) AI { return partialAI{forgotten: "i1"} }
	for range 60 {
		e.st.TickAI(t.Context())
		e.now = e.now.Add(time.Minute)
	}
	d := e.st.store.Snapshot()
	if d.Item("i2").TriagedAt == nil || d.Item("i1").TriagedAt != nil {
		t.Fatal("i2 doit être noté, pas i1")
	}
	if n := len(e.logLines("tri IA")); n != 5 {
		t.Fatalf("%d essai(s) au journal, attendu 5", n)
	}
	// un nouveau contenu passe toujours, et le plafond de lot ne le bloque pas
	if err := e.st.store.Update(func(d *Data) error { d.Settings.MaxItemsPerRun = 1; return nil }); err != nil {
		t.Fatal(err)
	}
	e.pending(t, "i3")
	e.st.TickAI(t.Context())
	if e.st.store.Snapshot().Item("i3").TriagedAt == nil {
		t.Fatal("un contenu épuisé bloque les suivants")
	}
	if err := e.st.store.Update(func(d *Data) error { d.Settings.MaxItemsPerRun = 40; return nil }); err != nil {
		t.Fatal(err)
	}
	e.st.ai = func(Settings) AI { return partialAI{} }
	if r := e.st.TriagePending(t.Context(), "main", false, false); len(r) != 1 || r[0].Triaged != 1 {
		t.Fatalf("tri à la main : %+v", r)
	}
	if _, kept := e.st.store.Snapshot().AITries[aiKey(aiTriage, "i1")]; kept {
		t.Fatal("essais non oubliés après la réponse")
	}
}

// Les demandes de l'utilisateur ignorent attente et plafond, sans les consommer.
func TestManualAICallsIgnoreTheLimits(t *testing.T) {
	e := newEnv(t)
	e.pending(t, "i1")
	e.feedbacks(t, false, "l1", "l2", "l3")
	e.ai.fail = func(string) error { return errDown }
	for range 60 {
		e.st.TickAI(t.Context())
		e.now = e.now.Add(time.Minute)
	}
	before := e.st.store.Snapshot().AITries
	calls := e.ai.count()
	e.st.TriagePending(t.Context(), "main", false, false)
	_, _ = e.st.Synthesize(t.Context(), "")
	if n := e.ai.count() - calls; n != 2 {
		t.Fatalf("%d appel(s) manuels, attendu 2", n)
	}
	after := e.st.store.Snapshot().AITries
	for k, v := range before {
		if after[k] != v {
			t.Fatalf("%s : compteur touché par une demande manuelle", k)
		}
	}
}

// Une actualité abandonnée ne retient pas la suivante de la même source.
func TestExhaustedNewsDoesNotBlockTheNextOne(t *testing.T) {
	e := newEnv(t)
	e.newsItem(t, "n1")
	e.ai.fail = useless
	for range 60 {
		e.st.TickAI(t.Context())
		e.now = e.now.Add(time.Minute)
	}
	e.ai.fail = nil
	e.newsItem(t, "n2")
	e.st.TickAI(t.Context())
	d := e.st.store.Snapshot()
	if d.Item("n2").Status != ItemDrafted || d.Item("n1").Status != ItemPending {
		t.Fatalf("n1 %s, n2 %s", d.Item("n1").Status, d.Item("n2").Status)
	}
	if _, ok := d.AITries[aiQueueKey(aiNews, "main")]; ok {
		t.Fatal("la file n'est pas repartie après une réponse")
	}
}

func TestRemovedAccountDropsItsAIQueues(t *testing.T) {
	d := &Data{Accounts: []*Account{{Name: "Main"}}, AITries: map[string]AITry{
		aiQueueKey(aiTriage, "Main"): {Count: 3}, aiQueueKey(aiNews, "Main"): {Count: 3},
	}}
	if err := d.RemoveAccount("main"); err != nil {
		t.Fatal(err)
	}
	if len(d.AITries) != 0 {
		t.Fatalf("files restantes : %v", d.AITries)
	}
}
