package main

// Analyse automatique des performances : l'essai est écrit avant l'appel à
// l'IA. Non parallèles : nearlyFull remplace syncFile, une variable globale.

import (
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"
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

// Deux comptes dus : réservation groupée en amont. Disque plein avant la
// réservation : aucun appel IA. Disque plein après la réservation (pendant les
// appels) : les deux comptes ont une réservation durable sur disque pendant
// leurs appels, leurs résultats sont gardés en mémoire (errPerfSave), puis
// enregistrés au retour du disque sans nouvel appel IA.
func TestPerfSecondAccountNotCalledWithoutReservation(t *testing.T) {
	t.Run("disque plein avant la réservation groupée", func(t *testing.T) {
		e := perfDueEnv(t)
		addPerfAccount(t, e, "deux")
		perfFixture(t, e, "deux")
		full := true
		nearlyFull(t, &full)
		e.st.TickAI(t.Context())
		d := e.st.store.Snapshot()
		if n := e.ai.count(); n != 0 || len(perfRules(d)) != 0 || !perfAccountDue(d, "main", e.now) || !perfAccountDue(d, "deux", e.now) {
			t.Fatalf("%d appel(s), %d règle(s) ; attendu 0 appel et les deux comptes encore dus", n, len(perfRules(d)))
		}
		disk := onDisk(t, e)
		if _, ok := disk.AITries[aiQueueKey(aiPerf, "main")]; ok {
			t.Fatal("réservation écrite pour main malgré l'échec du disque")
		}
		if _, ok := disk.AITries[aiQueueKey(aiPerf, "deux")]; ok {
			t.Fatal("réservation écrite pour deux malgré l'échec du disque")
		}
	})

	t.Run("disque plein après la réservation groupée", func(t *testing.T) {
		e := perfDueEnv(t)
		addPerfAccount(t, e, "deux")
		perfFixture(t, e, "deux")
		full := false
		nearlyFull(t, &full)
		var once sync.Once
		e.ai.fail = func(string) error {
			disk := onDisk(t, e)
			if _, ok := disk.AITries[aiQueueKey(aiPerf, "main")]; !ok {
				t.Error("appel IA sans réservation sur disque pour main")
			}
			if _, ok := disk.AITries[aiQueueKey(aiPerf, "deux")]; !ok {
				t.Error("appel IA sans réservation sur disque pour deux")
			}
			once.Do(func() { full = true })
			return nil
		}
		e.st.TickAI(t.Context())
		d := e.st.store.Snapshot()
		if n := e.ai.count(); n != 2 || len(perfRules(d)) == 0 || perfAccountDue(d, "main", e.now) || perfAccountDue(d, "deux", e.now) {
			t.Fatalf("%d appel(s), %d règle(s) ; attendu 2 appels, main et deux gardés en mémoire", n, len(perfRules(d)))
		}
		// sur disque, les réservations durables sont toujours présentes avant le retour du disque
		disk := onDisk(t, e)
		if _, ok := disk.AITries[aiQueueKey(aiPerf, "main")]; !ok {
			t.Fatal("réservation de main absente sur disque après échec d'enregistrement")
		}
		if _, ok := disk.AITries[aiQueueKey(aiPerf, "deux")]; !ok {
			t.Fatal("réservation de deux absente sur disque après échec d'enregistrement")
		}
		full, e.ai.fail = false, nil
		e.st.TickAI(t.Context())
		disk = onDisk(t, e)
		if n := e.ai.count(); n != 2 || perfAccountDue(disk, "main", e.now) || perfAccountDue(disk, "deux", e.now) {
			t.Fatalf("au retour du disque : %d appel(s), attendu 2 sans nouvel appel et les deux comptes enregistrés", n)
		}
		if _, ok := disk.AITries[aiQueueKey(aiPerf, "main")]; ok {
			t.Fatal("réservation restante pour main après enregistrement")
		}
		if _, ok := disk.AITries[aiQueueKey(aiPerf, "deux")]; ok {
			t.Fatal("réservation restante pour deux après enregistrement")
		}
	})
}

// Quatre comptes dus en mode automatique : au plus 2 écritures complètes de
// data.json (1 réservation groupée Store.Reserve + 1 Store.Update final).
func TestPerfBatchReserveAtMostTwoDataWrites(t *testing.T) {
	e := perfDueEnv(t)
	for _, name := range []string{"deux", "trois", "quatre"} {
		addPerfAccount(t, e, name)
		perfFixture(t, e, name)
	}
	writes := 0
	orig := syncFile
	t.Cleanup(func() { syncFile = orig })
	syncFile = func(f *os.File) error {
		if fi, err := f.Stat(); err == nil && !fi.IsDir() && f.Name() == e.st.store.path+".tmp" {
			writes++
		}
		return orig(f)
	}
	res, err := e.st.analyzePerformance(schedulerCtx(t.Context()), "", true)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Accounts) != 4 || e.ai.count() != 4 {
		t.Fatalf("%d compte(s), %d appel(s) IA, attendu 4 et 4", len(res.Accounts), e.ai.count())
	}
	if writes != 2 {
		t.Fatalf("%d écriture(s) complète(s) de data.json pour 4 comptes dus, attendu exactement 2", writes)
	}
	d := onDisk(t, e)
	for _, name := range []string{"main", "deux", "trois", "quatre"} {
		if perfAccountDue(d, name, e.now) {
			t.Fatalf("compte %s encore dû après l'analyse groupée", name)
		}
	}
}

// Si la file d'un compte attend déjà dans data.json, reserveAIBatch l'écarte
// sans empêcher les autres comptes dus d'être réservés et analysés.
func TestPerfBatchReserveSkipsWaitingAccount(t *testing.T) {
	e := perfDueEnv(t)
	addPerfAccount(t, e, "deux")
	perfFixture(t, e, "deux")
	// simule une file déjà en attente pour main lors de la réservation groupée
	if _, err := e.st.reserveAI(aiPerf, "main", nil); err != nil {
		t.Fatal(err)
	}
	reserved, err := e.st.reserveAIBatch(aiPerf, []string{"main", "deux"})
	if err != nil {
		t.Fatal(err)
	}
	if len(reserved) != 1 || reserved[0] != "deux" {
		t.Fatalf("comptes réservés %v, attendu [deux]", reserved)
	}
	// si tous les comptes attendent déjà, errAINotDue sans erreur disque
	if _, err := e.st.reserveAIBatch(aiPerf, []string{"main", "deux"}); !errors.Is(err, errAINotDue) {
		t.Fatalf("erreur %v, attendu errAINotDue", err)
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
