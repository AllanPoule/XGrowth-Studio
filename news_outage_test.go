package main

// Panne d'écriture autour de la rédaction d'une actualité : seule l'écriture est
// réessayée, l'IA n'est pas rappelée pour les autres posts du même fil.

import (
	"fmt"
	"slices"
	"testing"
	"time"
)

// fakeDrafts : brouillons rendus par un seul appel de l'IA factice.
const fakeDrafts = 2

// newsOutage prépare un fil de trois posts ; fail est appelé pendant le premier
// appel à l'IA. Rend les posts et le compteur d'appels.
func newsOutage(t *testing.T, e *env, fail func()) ([]string, *int) {
	t.Helper()
	e.st.logf = func(string, ...any) {}
	posts, calls := newsPosts(t, e, 3), new(int)
	e.ai.fail = func(string) error {
		if *calls++; *calls == 1 {
			fail()
		}
		return nil
	}
	return posts, calls
}

// newsTicks lance n passages, espacés de plus que la plus longue attente.
func newsTicks(t *testing.T, e *env, n int) {
	t.Helper()
	for range n {
		e.now = e.now.Add(aiRetryMax + time.Minute)
		e.st.TickAI(t.Context())
	}
}

// wantNewsDone vérifie, sur le disque, les brouillons d'un seul appel, tous les
// posts notés et une actualité comptée.
func wantNewsDone(t *testing.T, e *env, posts []string) {
	t.Helper()
	restart(t, e)
	d, st := e.st.store.Snapshot(), e.st.sourceStatesSnapshot().get("main")
	if len(d.Posts) != fakeDrafts || !slices.Equal(st.NewsDone, posts) || st.NewsCount != 1 || len(d.AITries) != 0 {
		t.Fatalf("%d brouillon(s), posts traités %v, %d actualité(s) comptée(s), essais %v ; attendu %d, %v, 1 et aucun",
			len(d.Posts), st.NewsDone, st.NewsCount, d.AITries, fakeDrafts, posts)
	}
}

// data.json tombe en panne pendant l'enregistrement des brouillons.
func TestNewsDraftSaveFailureDoesNotRecallAI(t *testing.T) {
	e := newEnv(t)
	restore := func() {}
	posts, calls := newsOutage(t, e, func() { restore = breakSave(t, e.st.store.path) })
	r := e.st.DraftNews(t.Context())
	if len(r) != 1 || r[0].Drafted != 1 || r[0].Error == "" || len(onDisk(t, e).Posts) != 0 {
		t.Fatalf("brouillon gardé en mémoire et erreur attendus : %+v", r)
	}
	e.st.DraftNews(t.Context()) // à la main, pendant la panne
	// la note attend les brouillons : un arrêt ici ne doit pas perdre l'actualité
	if done := e.st.sourceStatesSnapshot().get("main").NewsDone; len(done) != 0 {
		t.Fatalf("posts notés avant l'écriture des brouillons : %v", done)
	}
	newsTicks(t, e, 2)
	restore()
	newsTicks(t, e, 3)
	if *calls != 1 {
		t.Fatalf("%d appel(s) à l'IA, attendu 1", *calls)
	}
	wantNewsDone(t, e, posts)
}

// sources.json refuse aussi l'écriture. Résultat voulu : les brouillons sont
// écrits dès que data.json revient, les posts sont notés quand sources.json
// revient, et l'IA n'est appelée pour ce compte ni avant ni après.
func TestNewsDraftBothFilesFailing(t *testing.T) {
	for _, dataFails := range []bool{true, false} {
		t.Run(fmt.Sprint("data.json en panne=", dataFails), func(t *testing.T) {
			e := newEnv(t)
			restoreData, restoreSources := func() {}, func() {}
			posts, calls := newsOutage(t, e, func() {
				if dataFails {
					restoreData = breakSave(t, e.st.store.path)
				}
				restoreSources = breakSave(t, e.st.sourcesPath())
			})
			e.st.TickAI(t.Context())
			newsTicks(t, e, 2)
			restoreData()
			newsTicks(t, e, 3)
			if n := len(onDisk(t, e).Posts); n != fakeDrafts || *calls != 1 {
				t.Fatalf("data.json revenu : %d brouillon(s) et %d appel(s), attendu %d et 1", n, *calls, fakeDrafts)
			}
			restoreSources()
			newsTicks(t, e, 3)
			if *calls != 1 {
				t.Fatalf("%d appel(s) à l'IA, attendu 1", *calls)
			}
			wantNewsDone(t, e, posts)
		})
	}
}

// sources.json refuse l'écriture avant tout appel : l'IA n'est pas appelée, même
// après des redémarrages, et une panne qui dure n'écrit qu'une ligne.
func TestNewsNotDraftedWhileSourcesFileFails(t *testing.T) {
	e := newEnv(t)
	posts, calls := newsOutage(t, e, func() {})
	lines := 0
	e.st.logf = func(string, ...any) { lines++ }
	restore := breakSave(t, e.st.sourcesPath())
	newsTicks(t, e, 3)
	if *calls != 0 || lines != 1 {
		t.Fatalf("%d appel(s) et %d ligne(s), attendu 0 et 1", *calls, lines)
	}
	for range 3 {
		restart(t, e)
		newsTicks(t, e, 1)
	}
	if *calls != 0 {
		t.Fatalf("%d appel(s) après des redémarrages, attendu 0", *calls)
	}
	lines = 0
	restore()
	newsTicks(t, e, 2)
	if *calls != 1 || lines != 1 {
		t.Fatalf("au retour : %d appel(s) et %d ligne(s), attendu 1 et 1", *calls, lines)
	}
	wantNewsDone(t, e, posts)
}

// sources.json revient entre l'essai de la note due et la suite du passage : ce
// passage est parti d'un état sans la note, il ne doit pas appeler l'IA.
func TestNewsAccountSkippedWhenOwedMarkFails(t *testing.T) {
	e := newEnv(t)
	restoreData := func() {}
	posts, calls := newsOutage(t, e, func() { restoreData = breakSave(t, e.st.store.path) })
	e.st.DraftNews(t.Context())
	restoreData()
	restoreSources, failed := breakSave(t, e.st.sourcesPath()), false
	e.st.logf = func(string, ...any) { // la note vient d'échouer
		if !failed {
			failed = true
			restoreSources()
		}
	}
	newsTicks(t, e, 1)
	if !failed || *calls != 1 {
		t.Fatalf("note en échec %v, %d appel(s) à l'IA, attendu 1", failed, *calls)
	}
	newsTicks(t, e, 2)
	if *calls != 1 {
		t.Fatalf("%d appel(s) à l'IA, attendu 1", *calls)
	}
	wantNewsDone(t, e, posts)
}
