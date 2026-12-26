package main

// Analyse automatique des performances : l'essai est écrit avant l'appel à
// l'IA. Non parallèles : nearlyFull remplace syncFile, une variable globale.

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"
)

// perfDueEnv : l'analyse de « main » est due et aucune autre étape d'un passage
// n'appelle l'IA. Assez de données pour qu'un disque presque plein les refuse.
func perfDueEnv(t *testing.T) *env {
	t.Helper()
	e := newEnv(t)
	e.st.logf = func(string, ...any) {}
	e.st.backendFor = func(*Account) (XBackend, error) { return nil, errors.New("X fictif injoignable") }
	perfFixture(t, e, "main")
	e.tune(t, nil, func(s *Settings) { s.AutoPerfAnalysis = true })
	fillStore(t, e.st.store, 4*probeSize)
	return e
}

func perfReserved(d *Data) bool {
	_, ok := d.AITries[aiQueueKey(aiPerf, "main")]
	return ok
}

// Disque presque plein et quatre démarrages : aucun appel tant que la
// réservation ne s'écrit pas, puis un seul.
func TestPerfNoCallUntilReservationIsWritten(t *testing.T) {
	e := perfDueEnv(t)
	full := true
	nearlyFull(t, &full)
	for start := range 4 {
		restart(t, e)
		if !perfAnalysisDue(e.st.store.Snapshot(), e.now) {
			t.Fatalf("démarrage %d, prérequis : l'analyse doit être due", start+1)
		}
		for range 3 {
			e.st.TickAI(t.Context())
			e.now = e.now.Add(time.Minute)
		}
	}
	if n := e.ai.count(); n != 0 {
		t.Fatalf("%d appel(s) à l'IA pendant la panne, attendu 0", n)
	}
	full = false
	for range 3 {
		e.st.TickAI(t.Context())
		e.now = e.now.Add(time.Minute)
	}
	d := onDisk(t, e)
	if n := e.ai.count(); n != 1 || len(perfRules(d)) == 0 || perfReserved(d) {
		t.Fatalf("au retour du disque : %d appel(s), %d règle(s), réservation restante %v ; attendu 1 appel, des règles, aucune réservation",
			n, len(perfRules(d)), perfReserved(d))
	}
}

// La réservation est sur le disque pendant l'appel. Résultat perdu par un arrêt :
// le nouvel essai attend, de plus en plus longtemps, au lieu de partir à chaque
// démarrage.
func TestPerfLostResultWaitsAfterRestart(t *testing.T) {
	e := perfDueEnv(t)
	full := false
	nearlyFull(t, &full)
	e.ai.fail = func(string) error {
		if !perfReserved(onDisk(t, e)) {
			t.Error("appel à l'IA sans réservation sur le disque")
		}
		full = true
		return nil
	}
	for i, wait := range []time.Duration{aiRetryDelay(1), aiRetryDelay(2)} {
		e.st.TickAI(t.Context())
		full = false
		restart(t, e) // le résultat n'était qu'en mémoire
		e.now = e.now.Add(wait - time.Second)
		if perfAnalysisDue(e.st.store.Snapshot(), e.now) {
			t.Fatalf("essai %d : analyse annoncée due pendant l'attente", i+1)
		}
		e.st.TickAI(t.Context())
		if n := e.ai.count(); n != i+1 {
			t.Fatalf("essai %d : %d appel(s) avant la fin de l'attente", i+1, n)
		}
		e.now = e.now.Add(time.Second)
	}
	e.ai.fail = nil
	e.st.TickAI(t.Context())
	if d := onDisk(t, e); e.ai.count() != 3 || len(perfRules(d)) == 0 || perfReserved(d) {
		t.Fatalf("%d appel(s), %d règle(s), réservation restante %v", e.ai.count(), len(perfRules(d)), perfReserved(d))
	}
}

// Une vraie erreur de l'IA retire la réservation : seule compte l'attente de
// PerfState. L'analyse à la main n'attend jamais.
func TestPerfAIErrorReleasesReservation(t *testing.T) {
	e := perfDueEnv(t)
	e.ai.fail = func(string) error { return errDown }
	e.st.TickAI(t.Context())
	d := onDisk(t, e)
	if st := d.Settings.PerfState["main"]; e.ai.count() != 1 || perfReserved(d) || !st.NextAt.Equal(e.now.Add(perfRetryFirst)) {
		t.Fatalf("%d appel(s), réservation restante %v, état %+v", e.ai.count(), perfReserved(d), st)
	}
	e.ai.fail = nil
	e.now = e.now.Add(perfRetryFirst)
	e.st.TickAI(t.Context())
	if n := e.ai.count(); n != 2 || len(perfRules(onDisk(t, e))) == 0 {
		t.Fatalf("nouvel essai une heure après : %d appel(s), attendu 2 et des règles", n)
	}

	if _, err := e.st.reserveAI(aiPerf, "main", nil); err != nil {
		t.Fatal(err)
	}
	if _, err := e.st.AnalyzePerformance(t.Context(), "main"); err != nil || e.ai.count() != 3 {
		t.Fatalf("analyse à la main pendant une attente : %v, %d appel(s)", err, e.ai.count())
	}
}

// Deux comptes dus, disque plein après l'appel du premier : son résultat est
// gardé, le second n'est pas demandé et reste dû.
func TestPerfSecondAccountNotCalledWithoutReservation(t *testing.T) {
	e := perfDueEnv(t)
	addPerfAccount(t, e, "deux")
	perfFixture(t, e, "deux")
	full := false
	nearlyFull(t, &full)
	e.ai.fail = func(string) error { full = true; return nil }
	e.st.TickAI(t.Context())
	d := e.st.store.Snapshot()
	if n := e.ai.count(); n != 1 || len(perfRules(d)) == 0 || perfAccountDue(d, "main", e.now) || !perfAccountDue(d, "deux", e.now) {
		t.Fatalf("%d appel(s), %d règle(s) ; attendu 1 appel, main fait, deux encore dû", n, len(perfRules(d)))
	}
	full, e.ai.fail = false, nil
	e.st.TickAI(t.Context())
	if n := e.ai.count(); n != 2 || perfAccountDue(onDisk(t, e), "deux", e.now) {
		t.Fatalf("au retour du disque : %d appel(s), attendu 2", n)
	}
}

// Réservation refusée : une ligne au journal du processus, aucune ligne
// d'analyse au journal du studio.
func TestPerfRefusedReservationIsLoggedOnlyInProcess(t *testing.T) {
	e := perfDueEnv(t)
	full, lines := true, 0
	nearlyFull(t, &full)
	e.st.logf = func(f string, a ...any) {
		if strings.Contains(fmt.Sprintf(f, a...), "essai non enregistré") {
			lines++
		}
	}
	e.st.TickAI(t.Context())
	full = false
	for _, l := range e.st.store.Snapshot().Log {
		if strings.Contains(l.Message, "analyse des performances") {
			t.Fatalf("analyse annoncée sans appel : %q", l.Message)
		}
	}
	if lines != 1 || e.ai.count() != 0 {
		t.Fatalf("%d ligne(s), %d appel(s), attendu 1 et 0", lines, e.ai.count())
	}
}

// Un compte supprimé ne laisse pas sa réservation dans data.json.
func TestRemoveAccountDropsPerfReservation(t *testing.T) {
	e := perfDueEnv(t)
	addPerfAccount(t, e, "deux")
	if _, err := e.st.reserveAI(aiPerf, "main", nil); err != nil {
		t.Fatal(err)
	}
	if err := e.st.store.Update(func(d *Data) error { return d.RemoveAccount("main") }); err != nil {
		t.Fatal(err)
	}
	if perfReserved(e.st.store.Snapshot()) {
		t.Fatal("le compte supprimé garde sa réservation")
	}
}
