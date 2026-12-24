package main

// Panne d'écriture puis disque réparé : garde en tête de chaque passage,
// réservation écrite avant tout envoi, écriture seule réessayée.

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// duePost programme un post et avance l'horloge après son heure.
func duePost(t *testing.T, e *env) *Post {
	t.Helper()
	p := e.draft(t, "Post programmé avant la panne")
	p, err := e.st.Validate(p.ID, "test", nil, true)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

// onDisk relit data.json avec un Store neuf, comme après un redémarrage.
func onDisk(t *testing.T, e *env) *Data {
	t.Helper()
	s, err := OpenStore(filepath.Dir(e.st.store.path))
	if err != nil {
		t.Fatal(err)
	}
	return s.Snapshot()
}

// restart remplace le Studio par un neuf sur le même dossier de données.
func restart(t *testing.T, e *env) {
	t.Helper()
	store, err := OpenStore(filepath.Dir(e.st.store.path))
	if err != nil {
		t.Fatal(err)
	}
	st := NewStudio(store)
	st.ai, st.backendFor, st.now, st.logf = e.st.ai, e.st.backendFor, e.st.now, e.st.logf
	e.st = st
}

func TestDiskFailureKeepsPostScheduledThenSendsOnce(t *testing.T) {
	for _, withRestart := range []bool{false, true} {
		t.Run(fmt.Sprintf("redémarrage=%v", withRestart), func(t *testing.T) {
			ctx := context.Background()
			e := newEnv(t)
			e.st.logf = func(string, ...any) {}
			p := duePost(t, e)
			restore := breakSave(t, e.st.store.path)
			for range 3 {
				e.st.Tick(ctx)
			}
			if got := e.st.store.Snapshot().Post(p.ID).Status; got != p.Status {
				t.Fatalf("disque en panne : statut %s, attendu %s", got, p.Status)
			}
			if n := len(e.x.posted); n != 0 {
				t.Fatalf("disque en panne : %d envoi(s), attendu 0", n)
			}
			restore()
			if withRestart {
				restart(t, e)
			}
			e.st.Tick(ctx)
			e.st.Tick(ctx)
			if n := len(e.x.posted); n != 1 {
				t.Fatalf("disque réparé : %d envoi(s), attendu 1", n)
			}
			if got := onDisk(t, e).Post(p.ID).Status; got != StatusPublished {
				t.Fatalf("disque réparé : statut %s, attendu published", got)
			}
		})
	}
}

// La garde arrête le passage de publication avant toute étape : même la reprise
// d'un envoi resté « publishing » attend le retour du disque.
func TestDiskFailureStopsPublishTickBeforeAnyStep(t *testing.T) {
	ctx := context.Background()
	e := newEnv(t)
	e.st.logf = func(string, ...any) {}
	p := duePost(t, e)
	if err := e.st.store.Update(func(d *Data) error {
		x := d.Post(p.ID)
		x.Status, x.UpdatedAt = StatusPublishing, e.now.Add(-2*publishingStuckAfter)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	restore := breakSave(t, e.st.store.path)
	e.st.TickPublish(ctx)
	if got := e.st.store.Snapshot().Post(p.ID).Status; got != StatusPublishing {
		t.Fatalf("disque en panne : statut %s, le passage aurait dû s'arrêter", got)
	}
	restore()
	e.st.TickPublish(ctx)
	if got := onDisk(t, e).Post(p.ID).Status; got != StatusUncertain {
		t.Fatalf("disque réparé : statut %s, attendu uncertain", got)
	}
}

// La panne commence après la garde (ou PublishDue est appelé sans Tick) : la
// réservation n'est pas écrite, donc rien ne part et rien ne change.
func TestFailedReservationSendsNothingAndKeepsPostScheduled(t *testing.T) {
	ctx := context.Background()
	e := newEnv(t)
	p := duePost(t, e)
	restore := breakSave(t, e.st.store.path)
	if r := e.st.PublishDue(ctx); len(r) != 0 || len(e.x.posted) != 0 {
		t.Fatalf("réservation non écrite : résultats %v, %d envoi(s)", r, len(e.x.posted))
	}
	if got := e.st.store.Snapshot().Post(p.ID).Status; got != p.Status {
		t.Fatalf("mémoire : statut %s, attendu %s", got, p.Status)
	}
	restore()
	restart(t, e)
	e.st.PublishDue(ctx)
	e.st.PublishDue(ctx)
	if n := len(e.x.posted); n != 1 {
		t.Fatalf("disque réparé : %d envoi(s), attendu 1", n)
	}
}

// breakOnPost casse l'écriture pendant l'envoi : le résultat ne s'enregistre pas.
type breakOnPost struct {
	*fakeX
	breakNow func()
}

func (b breakOnPost) Post(ctx context.Context, r PostRequest) (string, error) {
	b.breakNow()
	return b.fakeX.Post(ctx, r)
}

// Résultat d'envoi non écrit : la mémoire le garde, le passage suivant ne
// réessaie que l'écriture.
func TestSendResultSaveFailureRetriesWriteOnly(t *testing.T) {
	ctx := context.Background()
	e := newEnv(t)
	e.st.logf = func(string, ...any) {}
	p := duePost(t, e)
	var restore func()
	e.st.backendFor = func(*Account) (XBackend, error) {
		return breakOnPost{e.x, func() { restore = breakSave(t, e.st.store.path) }}, nil
	}
	e.st.TickPublish(ctx)
	if got := e.st.store.Snapshot().Post(p.ID).Status; got != StatusPublished {
		t.Fatalf("mémoire : statut %s, attendu published", got)
	}
	if got := onDisk(t, e).Post(p.ID).Status; got != StatusPublishing {
		t.Fatalf("disque en panne : statut %s, attendu publishing", got)
	}
	e.st.TickPublish(ctx)
	restore()
	e.st.TickPublish(ctx)
	if got := onDisk(t, e).Post(p.ID).Status; got != StatusPublished {
		t.Fatalf("disque réparé : statut %s, attendu published", got)
	}
	if n := len(e.x.posted); n != 1 {
		t.Fatalf("%d envoi(s), attendu 1", n)
	}
}

// Résultat d'une analyse non écrit : la mémoire le garde, la garde suspend
// l'IA, puis le passage après réparation l'écrit sans rappeler l'IA.
func TestAIResultSaveFailureRetriesWriteWithoutNewAICall(t *testing.T) {
	ctx := context.Background()
	e := newEnv(t)
	e.st.logf = func(string, ...any) {}
	perfFixture(t, e, "main")
	e.tune(t, nil, func(s *Settings) { s.AutoPerfAnalysis = true })
	e.st.backendFor = func(*Account) (XBackend, error) { return nil, errors.New("X fictif injoignable") }
	var restore func()
	e.ai.fail = func(user string) error {
		if restore == nil && strings.Contains(user, "<signaux>") {
			restore = breakSave(t, e.st.store.path)
		}
		return nil
	}
	e.st.TickAI(ctx)
	calls := e.ai.count()
	if restore == nil || len(perfRules(e.st.store.Snapshot())) == 0 || len(perfRules(onDisk(t, e))) != 0 {
		t.Fatal("prérequis : analyse gardée en mémoire et absente du disque")
	}
	e.st.TickAI(ctx)
	restore()
	e.st.TickAI(ctx)
	if len(perfRules(onDisk(t, e))) == 0 {
		t.Fatal("disque réparé : analyse absente du disque")
	}
	if n := e.ai.count(); n != calls {
		t.Fatalf("%d appel(s) IA, attendu %d : une opération IA a été rejouée", n, calls)
	}
}

// Une panne durable ne remplit pas le journal : une ligne par fichier au début,
// une au retour, et une nouvelle panne est de nouveau signalée.
func TestLastingDiskFailureLogsOnce(t *testing.T) {
	ctx := context.Background()
	e := newEnv(t)
	var lines []string
	e.st.logf = func(format string, args ...any) { lines = append(lines, fmt.Sprintf(format, args...)) }
	loops := e.st.loopsPath()
	for round := 1; round <= 2; round++ {
		restoreData := breakSave(t, e.st.store.path)
		restoreLoops := breakSave(t, loops)
		for range 50 {
			e.st.Tick(ctx)
		}
		if len(lines) != 3*round-1 {
			t.Fatalf("panne %d : %d ligne(s), attendu %d : %q", round, len(lines), 3*round-1, lines)
		}
		restoreData()
		restoreLoops()
		e.st.Tick(ctx)
		e.st.Tick(ctx)
		if len(lines) != 3*round {
			t.Fatalf("retour %d : %d ligne(s), attendu %d : %q", round, len(lines), 3*round, lines)
		}
	}
	if _, err := os.Stat(loops); err != nil {
		t.Fatal(err)
	}
}
