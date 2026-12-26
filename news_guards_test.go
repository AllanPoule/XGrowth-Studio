package main

// Gardes autour de la rédaction des actualités : écritures inutiles de
// sources.json, et rien n'est noté sans brouillon.

import (
	"os"
	"testing"
	"time"
)

// Deux fils prêts, data.json en panne pendant le premier : la note du premier
// ne part pas avec l'essai d'écriture du second, avant ses brouillons.
func TestNewsSecondThreadDoesNotWriteOwedMark(t *testing.T) {
	e := newEnv(t)
	e.st.logf = func(string, ...any) {}
	e.newsFrom(t, "aaa", "n1")
	e.newsFrom(t, "bbb", "n2")
	calls := 0
	e.ai.fail = func(string) error {
		if calls++; calls == 1 {
			breakSave(t, e.st.store.path)
		}
		return nil
	}
	e.st.DraftNews(t.Context())
	if done := e.st.sourceStatesSnapshot().get("main").NewsDone; len(done) != 0 || calls != 1 {
		t.Fatalf("posts notés avant l'écriture des brouillons : %v, %d appel(s)", done, calls)
	}
}

// Brouillons rendus avec une erreur mais pas gardés en mémoire (data.json
// illisible) : rien n'est noté comme traité ni compté.
func TestNewsDraftsNotKeptAreNotMarked(t *testing.T) {
	e := newEnv(t)
	e.st.logf = func(string, ...any) {}
	newsPosts(t, e, 2)
	good, err := os.ReadFile(e.st.store.path)
	if err != nil {
		t.Fatal(err)
	}
	e.ai.fail = func(string) error {
		_ = os.WriteFile(e.st.store.path, []byte("{"), 0o600)
		return nil
	}
	r := e.st.DraftNews(t.Context())
	if err := os.WriteFile(e.st.store.path, good, 0o600); err != nil {
		t.Fatal(err)
	}
	e.ai.fail = func(string) error { return errDown }
	e.st.DraftNews(t.Context())
	if done := e.st.sourceStatesSnapshot().get("main").NewsDone; len(done) != 0 || len(r) != 1 || r[0].Drafted != 0 || r[0].Error == "" {
		t.Fatalf("actualité notée sans brouillon : %v, %+v", done, r)
	}
}

// sourcesWritten lance un passage et dit s'il a écrit sources.json : une date
// ancienne est posée avant, toute écriture la remplace.
func sourcesWritten(t *testing.T, e *env) bool {
	t.Helper()
	old := time.Unix(1_000_000_000, 0)
	if err := os.Chtimes(e.st.sourcesPath(), old, old); err != nil {
		t.Fatal(err)
	}
	e.st.DraftNews(t.Context())
	fi, err := os.Stat(e.st.sourcesPath())
	if err != nil {
		t.Fatal(err)
	}
	return !fi.ModTime().Equal(old)
}

// Cinq sources prêtes et une IA en panne : tant que la file du compte attend,
// aucun passage n'écrit sources.json. L'essai suivant l'écrit de nouveau.
func TestNewsQueueWaitingDoesNotWriteSources(t *testing.T) {
	e := newEnv(t)
	e.st.logf = func(string, ...any) {}
	for _, s := range []string{"aaa", "bbb", "ccc", "ddd", "eee"} {
		e.newsFrom(t, s, "n-"+s)
	}
	e.ai.fail = func(string) error { return errDown }
	e.st.DraftNews(t.Context())
	if n := e.ai.count(); n != 1 {
		t.Fatalf("prérequis : %d appel(s), attendu 1", n)
	}
	waits, writes := 0, 0
	for e.st.store.Snapshot().aiQueueWaiting(aiNews, "main", e.now.UTC()) {
		waits++
		if sourcesWritten(t, e) {
			writes++
		}
		e.now = e.now.Add(10 * time.Second)
	}
	if waits < 3 || writes != 0 || e.ai.count() != 1 {
		t.Fatalf("%d passage(s) en attente, %d avec écriture, %d appel(s) ; attendu 3 au moins, 0 et 1", waits, writes, e.ai.count())
	}
	if !sourcesWritten(t, e) || e.ai.count() != 2 {
		t.Fatalf("l'attente finie, un nouvel essai est attendu : %d appel(s)", e.ai.count())
	}
}
