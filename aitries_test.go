package main

// KIN-1472 : essais IA automatiques espacés et plafonnés. Horloge simulée, un
// passage par minute comme le planificateur.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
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
	d := &Data{
		Accounts: []*Account{{Name: "Main"}, {Name: "Other"}},
		Items: []*Item{
			{ID: "i1", Account: "Main", Status: ItemPending},
			{ID: "i2", Account: "Other", Status: ItemPending},
		},
		Learnings: []Learning{
			{ID: "l1", Account: "Main"},
			{ID: "l2", Account: "Other"},
			{ID: "l3", Account: ""},
		},
		AITries: map[string]AITry{
			aiQueueKey(aiTriage, "Main"):    {Count: 3},
			aiQueueKey(aiNews, "Main"):      {Count: 3},
			aiQueueKey(aiSynthesis, "Main"): {Count: 2},
			aiQueueKey(aiPerf, "Main"):      {Count: 1},
			aiKey(aiTriage, "i1"):           {Count: 2},
			aiKey(aiNews, "i1"):             {Lost: 4},
			aiKey(aiSynthesis, "l1"):        {Count: 1},
			aiQueueKey(aiTriage, "Other"):   {Count: 1},
			aiKey(aiTriage, "i2"):           {Count: 1},
			aiKey(aiSynthesis, "l2"):        {Count: 1},
			aiKey(aiSynthesis, "l3"):        {Count: 1},
		},
	}
	if err := d.RemoveAccount("main"); err != nil {
		t.Fatal(err)
	}
	for _, gone := range []string{
		aiQueueKey(aiTriage, "Main"), aiQueueKey(aiNews, "Main"),
		aiQueueKey(aiSynthesis, "Main"), aiQueueKey(aiPerf, "Main"),
		aiKey(aiTriage, "i1"), aiKey(aiNews, "i1"), aiKey(aiSynthesis, "l1"),
	} {
		if _, ok := d.AITries[gone]; ok {
			t.Errorf("clé du compte supprimé encore présente : %s", gone)
		}
	}
	for _, kept := range []string{
		aiQueueKey(aiTriage, "Other"), aiKey(aiTriage, "i2"),
		aiKey(aiSynthesis, "l2"), aiKey(aiSynthesis, "l3"),
	} {
		if _, ok := d.AITries[kept]; !ok {
			t.Errorf("clé d'un autre compte retirée à tort : %s", kept)
		}
	}
}

func TestAITriesPrunedOnItemStatusAndDrafts(t *testing.T) {
	e := newEnv(t)
	e.pending(t, "i1", "i2")
	if err := e.st.store.Update(func(d *Data) error {
		d.AITries = map[string]AITry{
			aiKey(aiTriage, "i1"): {Count: 2, At: e.now},
			aiKey(aiNews, "i1"):   {Lost: 3, At: e.now},
			aiKey(aiTriage, "i2"): {Count: aiMaxTries, At: e.now},
			aiKey(aiNews, "i2"):   {Lost: aiMaxLost, At: e.now},
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	// Rester en attente ne touche pas aux compteurs.
	if _, err := e.st.SetItemStatus("i1", ItemPending); err != nil {
		t.Fatal(err)
	}
	d := e.st.store.Snapshot()
	if _, ok := d.AITries[aiKey(aiTriage, "i1")]; !ok {
		t.Fatal("SetItemStatus(ItemPending) a retiré triage:i1")
	}
	if _, ok := d.AITries[aiKey(aiNews, "i1")]; !ok {
		t.Fatal("SetItemStatus(ItemPending) a retiré news:i1")
	}

	// Ignorer le contenu retire triage et news immédiatement.
	if _, err := e.st.SetItemStatus("i1", ItemIgnored); err != nil {
		t.Fatal(err)
	}
	d = e.st.store.Snapshot()
	if _, ok := d.AITries[aiKey(aiTriage, "i1")]; ok {
		t.Fatal("triage:i1 encore présent après SetItemStatus(ItemIgnored)")
	}
	if _, ok := d.AITries[aiKey(aiNews, "i1")]; ok {
		t.Fatal("news:i1 encore présent après SetItemStatus(ItemIgnored)")
	}

	// GenerateDrafts passe le contenu en ItemDrafted et retire ses compteurs.
	if _, err := e.st.GenerateDrafts(t.Context(), "main", "", "i2", 1, ""); err != nil {
		t.Fatal(err)
	}
	d = e.st.store.Snapshot()
	if d.Item("i2").Status != ItemDrafted {
		t.Fatalf("statut i2 = %s, attendu %s", d.Item("i2").Status, ItemDrafted)
	}
	if _, ok := d.AITries[aiKey(aiTriage, "i2")]; ok {
		t.Fatal("triage:i2 encore présent après GenerateDrafts")
	}
	if _, ok := d.AITries[aiKey(aiNews, "i2")]; ok {
		t.Fatal("news:i2 encore présent après GenerateDrafts")
	}
}

func TestAITriesPrunedOnLearningMutations(t *testing.T) {
	e := newEnv(t)
	e.feedbacks(t, false, "l_ign", "l_rm", "l_rev")
	if err := e.st.store.Update(func(d *Data) error {
		d.Learnings[2].Source = FeedbackEdit
		d.Learnings[2].PostID = "p1"
		d.AITries = map[string]AITry{
			aiKey(aiSynthesis, "l_ign"): {Count: aiMaxTries, At: e.now},
			aiKey(aiSynthesis, "l_rm"):  {Lost: 4, At: e.now},
			aiKey(aiSynthesis, "l_rev"): {Count: 2, At: e.now},
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	// UpdateLearning(ignored=false) conserve le compteur ; ignored=true le retire.
	f, tr := false, true
	if _, err := e.st.UpdateLearning("l_ign", nil, &f); err != nil {
		t.Fatal(err)
	}
	if _, ok := e.st.store.Snapshot().AITries[aiKey(aiSynthesis, "l_ign")]; !ok {
		t.Fatal("UpdateLearning(ignored=false) a retiré synthesis:l_ign")
	}
	if _, err := e.st.UpdateLearning("l_ign", nil, &tr); err != nil {
		t.Fatal(err)
	}
	if _, ok := e.st.store.Snapshot().AITries[aiKey(aiSynthesis, "l_ign")]; ok {
		t.Fatal("synthesis:l_ign encore présent après UpdateLearning(ignored=true)")
	}

	// recordCorrection qui revient au texte IA retire le retour et son compteur.
	if err := e.st.store.Update(func(d *Data) error {
		recordCorrection(d, &Post{ID: "p1", Account: "main", AIText: "Texte IA", Text: "Texte IA"}, e.now)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if _, ok := e.st.store.Snapshot().AITries[aiKey(aiSynthesis, "l_rev")]; ok {
		t.Fatal("synthesis:l_rev encore présent après annulation de correction")
	}

	// POST /api/learnings/{id}/remove retire le retour et son compteur.
	req := httptest.NewRequest(http.MethodPost, "http://localhost/api/learnings/l_rm/remove", nil)
	req.Header.Set("X-XGrowth", "1")
	w := httptest.NewRecorder()
	buildHandler(e.st, ServeOptions{NoAuth: true}).ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("POST /api/learnings/l_rm/remove : HTTP %d %s", w.Code, w.Body.String())
	}
	if _, ok := e.st.store.Snapshot().AITries[aiKey(aiSynthesis, "l_rm")]; ok {
		t.Fatal("synthesis:l_rm encore présent après suppression")
	}
}

func TestCleanAITriesPrunesStaleAndPreservesActiveInvariants(t *testing.T) {
	e := newEnv(t)
	now := e.now
	oldTime := now.Add(-48 * time.Hour)
	if err := e.st.store.Update(func(d *Data) error {
		a := d.Account("main")
		a.Sources.News = true
		a.Watch = []WatchTarget{{Kind: "user", Value: "src", Primary: true}}
		d.Items = []*Item{
			// actif non épuisé pour le tri (maintient triage-queue:main même après l'attente)
			{ID: "t_active", Account: "main", Source: "manual", Status: ItemPending, FetchedAt: now},
			// actif mais épuisé pour le tri (doit garder son badge aiStopped)
			{ID: "t_stopped", Account: "main", Source: "manual", Status: ItemPending, FetchedAt: now},
			// déjà trié -> triage:t_done périmé
			{ID: "t_done", Account: "main", Source: "manual", Status: ItemPending, TriagedAt: &now, FetchedAt: now},
			// actualité récente et épuisée (doit garder son badge aiStopped)
			{ID: "n_stopped", Account: "main", Source: "watch:user:src", Status: ItemPending, TriagedAt: &now, FetchedAt: now.Add(-time.Hour)},
			// actualité expirée (> NewsMaxAgeHours) -> news:n_old périmé
			{ID: "n_old", Account: "main", Source: "watch:user:src", Status: ItemPending, TriagedAt: &now, FetchedAt: now.Add(-24 * time.Hour)},
			// compte supprimé -> triage:t_gone périmé
			{ID: "t_gone", Account: "gone", Source: "manual", Status: ItemPending, FetchedAt: now},
		}
		d.Learnings = []Learning{
			// retour sans compte, épuisé (doit garder son badge aiStopped)
			{ID: "l_global_stopped", Account: ""},
			// retour ignoré -> synthesis:l_ign périmé
			{ID: "l_ign", Account: "main", Ignored: true},
			// retour déjà synthétisé -> synthesis:l_done périmé
			{ID: "l_done", Account: "main", SynthesizedAt: &now},
		}
		d.AITries = map[string]AITry{
			aiKey(aiTriage, "t_active"):            {Lost: 3, At: oldTime},
			aiKey(aiTriage, "t_stopped"):           {Count: aiMaxTries, At: oldTime},
			aiKey(aiTriage, "t_done"):              {Count: 2, At: oldTime},
			aiKey(aiTriage, "t_orphan"):            {Count: 2, At: oldTime},
			aiKey(aiTriage, "t_gone"):              {Count: 2, At: oldTime},
			aiKey(aiNews, "n_stopped"):             {Lost: aiMaxLost, At: oldTime},
			aiKey(aiNews, "n_old"):                 {Lost: 5, At: oldTime},
			aiKey(aiSynthesis, "l_global_stopped"): {Count: aiMaxTries, At: oldTime},
			aiKey(aiSynthesis, "l_ign"):            {Count: 2, At: oldTime},
			aiKey(aiSynthesis, "l_done"):           {Count: 2, At: oldTime},
			// file tri non en attente mais avec t_active non épuisé -> conservée (backoff de panne)
			aiQueueKey(aiTriage, "main"): {Count: 4, At: oldTime},
			// file actualités en attente mais sans contenu non épuisé -> conservée tant qu'elle attend
			aiQueueKey(aiNews, "main"): {Count: 3, At: now},
			// file synthèse globale plus en attente et sans retour non épuisé -> retirée
			aiQueueKey(aiSynthesis, ""): {Count: 2, At: oldTime},
			// file perf d'un compte actif -> conservée même si ancienne
			aiQueueKey(aiPerf, "main"): {Count: 1, At: oldTime},
			// files d'un compte supprimé -> retirées même si en attente
			aiQueueKey(aiTriage, "gone"):    {Count: 1, At: now},
			aiQueueKey(aiPerf, "gone"):      {Count: 1, At: now},
			aiQueueKey(aiSynthesis, "gone"): {Count: 1, At: now},
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	cleaned := e.st.CleanAITries()
	if cleaned != 10 {
		t.Fatalf("CleanAITries() = %d, attendu 10 ; restants : %v", cleaned, e.st.store.Snapshot().AITries)
	}

	d := e.st.store.Snapshot()
	wantKept := []string{
		aiKey(aiTriage, "t_active"),
		aiKey(aiTriage, "t_stopped"),
		aiKey(aiNews, "n_stopped"),
		aiKey(aiSynthesis, "l_global_stopped"),
		aiQueueKey(aiTriage, "main"),
		aiQueueKey(aiNews, "main"),
		aiQueueKey(aiPerf, "main"),
	}
	if len(d.AITries) != len(wantKept) {
		t.Fatalf("len(AITries) = %d, attendu %d : %v", len(d.AITries), len(wantKept), d.AITries)
	}
	for _, k := range wantKept {
		if _, ok := d.AITries[k]; !ok {
			t.Errorf("clé attendue absente : %s", k)
		}
	}

	// Les badges aiStopped des contenus épuisés actifs restent intacts.
	stopped := stateStopped(t, e)
	if !slices.Equal(stopped[aiTriage], []string{"t_stopped"}) ||
		!slices.Equal(stopped[aiNews], []string{"n_stopped"}) ||
		!slices.Equal(stopped[aiSynthesis], []string{"l_global_stopped"}) {
		t.Fatalf("badges aiStopped altérés : %v", stopped)
	}

	// Un second passage sans rien à nettoyer ne réécrit pas data.json.
	beforeStat, err := os.Stat(e.st.store.path)
	if err != nil {
		t.Fatal(err)
	}
	time.Sleep(15 * time.Millisecond)
	if n := e.st.CleanAITries(); n != 0 {
		t.Fatalf("second CleanAITries() = %d, attendu 0", n)
	}
	afterStat, err := os.Stat(e.st.store.path)
	if err != nil {
		t.Fatal(err)
	}
	if !afterStat.ModTime().Equal(beforeStat.ModTime()) {
		t.Fatal("CleanAITries a réécrit data.json alors qu'aucune clé n'était périmée")
	}

	// Une fois l'attente de news-queue:main expirée (et aucun contenu non épuisé), elle est retirée.
	e.now = e.now.Add(2 * time.Hour)
	if n := e.st.CleanAITries(); n != 1 {
		t.Fatalf("CleanAITries après expiration de la file = %d, attendu 1", n)
	}
	if _, ok := e.st.store.Snapshot().AITries[aiQueueKey(aiNews, "main")]; ok {
		t.Fatal("news-queue:main encore présente après fin d'attente sans contenu actif")
	}
}

func TestAITriesBoundedByActiveItemsOverHistory(t *testing.T) {
	e := newEnv(t)
	e.st.store.noFsync = true
	now := e.now
	// 200 entrées historiques (ignorées, brouillonnées, actualités expirées, orphelines) + 3 contenus actifs.
	if err := e.st.store.Update(func(d *Data) error {
		a := d.Account("main")
		a.Sources.News = true
		a.Watch = []WatchTarget{{Kind: "user", Value: "src", Primary: true}}
		d.AITries = map[string]AITry{}
		for i := range 200 {
			id := fmt.Sprintf("hist_%03d", i)
			switch i % 4 {
			case 0:
				d.Items = append(d.Items, &Item{ID: id, Account: "main", Status: ItemIgnored, FetchedAt: now})
				d.AITries[aiKey(aiTriage, id)] = AITry{Count: aiMaxTries, At: now.Add(-time.Hour)}
			case 1:
				d.Items = append(d.Items, &Item{ID: id, Account: "main", Status: ItemDrafted, FetchedAt: now})
				d.AITries[aiKey(aiTriage, id)] = AITry{Lost: aiMaxLost, At: now.Add(-time.Hour)}
			case 2:
				d.Items = append(d.Items, &Item{ID: id, Account: "main", Source: "watch:user:src", Status: ItemPending, TriagedAt: &now, FetchedAt: now.Add(-24 * time.Hour)})
				d.AITries[aiKey(aiNews, id)] = AITry{Lost: 5, At: now.Add(-24 * time.Hour)}
			case 3:
				d.AITries[aiKey(aiSynthesis, id)] = AITry{Count: 3, At: now.Add(-time.Hour)}
			}
		}
		for i := range 3 {
			id := fmt.Sprintf("active_%d", i)
			d.Items = append(d.Items, &Item{ID: id, Account: "main", Status: ItemPending, FetchedAt: now})
			d.AITries[aiKey(aiTriage, id)] = AITry{Count: aiMaxTries, At: now.Add(-time.Hour)}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	out := e.st.TickAI(t.Context())
	if out["aiTriesCleaned"] != 200 {
		t.Fatalf("TickAI aiTriesCleaned = %v, attendu 200", out["aiTriesCleaned"])
	}
	d := e.st.store.Snapshot()
	if len(d.AITries) != 3 {
		t.Fatalf("len(AITries) = %d, attendu 3 (borné aux contenus actifs) : %v", len(d.AITries), d.AITries)
	}
}
