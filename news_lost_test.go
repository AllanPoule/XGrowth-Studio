package main

// Brouillons d'actualité gardés en mémoire pendant une panne, alors qu'un autre
// processus (une commande xgrowth) écrit data.json.

import (
	"slices"
	"strings"
	"testing"
)

// otherProcess écrit data.json depuis un autre Store ouvert sur le même dossier.
func otherProcess(t *testing.T, e *env, fn func(d *Data)) {
	t.Helper()
	s, err := OpenStore(e.st.store.Dir())
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Update(func(d *Data) error { fn(d); return nil }); err != nil {
		t.Fatal(err)
	}
}

func unrelatedChange(d *Data) { d.Settings.NewsPrompt = "autre consigne" }

func logCount(d *Data, part string) (n int) {
	for _, l := range d.Log {
		if strings.Contains(l.Message, part) {
			n++
		}
	}
	return n
}

// deleteDrafts supprime les n premiers brouillons.
func deleteDrafts(n int) func(d *Data) {
	return func(d *Data) { d.Posts = d.Posts[n:] }
}

// Les brouillons disparaissent avant d'être écrits : rien n'est noté ni annoncé
// comme rédigé, puis l'actualité est rédigée après l'attente habituelle.
func TestNewsLostDraftsAreDraftedAgain(t *testing.T) {
	for _, duringOutage := range []bool{false, true} {
		name := "écriture après la panne"
		if duringOutage {
			name = "écriture pendant la panne"
		}
		t.Run(name, func(t *testing.T) {
			e := newEnv(t)
			restore := func() {}
			posts, calls := newsOutage(t, e, func() { restore = breakSave(t, e.st.store.path) })
			e.st.DraftNews(t.Context())
			restore()
			otherProcess(t, e, unrelatedChange)
			if duringOutage {
				restore = breakSave(t, e.st.store.path)
				e.st.DraftNews(t.Context()) // relit data.json, ne peut pas l'écrire
				restore()
			}
			e.st.DraftNews(t.Context()) // l'attente de l'essai court encore
			d, st := e.st.store.Snapshot(), e.st.sourceStatesSnapshot().get("main")
			if len(d.Posts) != 0 || len(st.NewsDone) != 0 || st.NewsCount != 0 || *calls != 1 {
				t.Fatalf("%d brouillon(s), posts notés %v, %d comptée(s), %d appel(s) ; attendu 0, aucun, 0 et 1",
					len(d.Posts), st.NewsDone, st.NewsCount, *calls)
			}
			if said, lost := logCount(d, "rédigée pour"), logCount(d, "brouillons perdus"); said != 0 || lost != 1 {
				t.Fatalf("journal : %d actualité(s) dite(s) rédigée(s), %d perte(s), attendu 0 et 1", said, lost)
			}
			if d.AITries[aiKey(aiNews, posts[0])].total() != 1 {
				t.Fatalf("l'essai perdu doit rester compté : %v", d.AITries)
			}
			newsTicks(t, e, 3)
			if *calls != 2 {
				t.Fatalf("%d appel(s) à l'IA, attendu 2", *calls)
			}
			if n := logCount(e.st.store.Snapshot(), "rédigée pour"); n != 1 {
				t.Fatalf("%d actualité(s) dite(s) rédigée(s), attendu 1", n)
			}
			wantNewsDone(t, e, posts)
		})
	}
}

// data.json retombe en panne juste après l'essai d'écriture : la note n'est ni
// jugée ni retirée tant que des changements ne sont qu'en mémoire.
func TestNewsMarkNotSettledWhileDataIsUnsaved(t *testing.T) {
	e := newEnv(t)
	e.st.logf = func(string, ...any) {}
	e.st.oweNews(newsMark{account: "main", drafts: []string{"p1"}})
	restore := breakSave(t, e.st.store.path)
	if setPrompt(e.st.store, "en mémoire") == nil {
		t.Fatal("prérequis : l'écriture aurait dû échouer")
	}
	if _, ok := e.st.settleNews("main"); ok || e.st.news.marks["main"][0].saved {
		t.Fatal("note jugée alors que data.json attend une écriture")
	}
	restore()
	if e.st.store.SaveFailing() {
		t.Fatal("prérequis : l'écriture doit réussir")
	}
	if owed, ok := e.st.settleNews("main"); !ok || owed != 1 || !e.st.news.marks["main"][0].saved {
		t.Fatalf("data.json écrit : %d note(s) due(s), jugée %v, attendu 1 et vrai", owed, ok)
	}
}

// Des brouillons écrits puis supprimés ne font pas rappeler l'IA, qu'il en
// reste ou non : le fil est noté comme traité.
func TestNewsDraftsDeletedAfterSaveDoNotRecallAI(t *testing.T) {
	check := func(t *testing.T, e *env, posts []string, calls *int, left int) {
		t.Helper()
		newsTicks(t, e, 3)
		d, st := e.st.store.Snapshot(), e.st.sourceStatesSnapshot().get("main")
		if *calls != 1 || len(d.Posts) != left || !slices.Equal(st.NewsDone, posts) || st.NewsCount != 1 || logCount(d, "brouillons perdus") != 0 {
			t.Fatalf("%d appel(s), %d brouillon(s), posts notés %v, %d comptée(s) ; attendu 1, %d, %v et 1",
				*calls, len(d.Posts), st.NewsDone, st.NewsCount, left, posts)
		}
	}
	start := func(t *testing.T) (*env, []string, *int) {
		t.Helper()
		e := newEnv(t)
		restore := func() {}
		posts, calls := newsOutage(t, e, func() { restore = breakSave(t, e.st.store.path) })
		e.st.DraftNews(t.Context())
		restore()
		return e, posts, calls
	}
	saveNow := func(t *testing.T, e *env) {
		t.Helper()
		if e.st.store.SaveFailing() || len(onDisk(t, e).Posts) != fakeDrafts {
			t.Fatal("prérequis : les brouillons doivent être écrits")
		}
	}
	for n := 1; n <= fakeDrafts; n++ {
		t.Run([]string{"", "une partie", "tous"}[n], func(t *testing.T) {
			e, posts, calls := start(t)
			saveNow(t, e)
			otherProcess(t, e, deleteDrafts(n))
			check(t, e, posts, calls, fakeDrafts-n)
		})
	}
	// une seconde panne fait perdre un autre changement : le brouillon qui
	// reste prouve que tous avaient été écrits
	t.Run("une partie, puis une autre perte", func(t *testing.T) {
		e, posts, calls := start(t)
		saveNow(t, e)
		pendingPrompt(t, e.st.store, "perdue")
		otherProcess(t, e, deleteDrafts(1))
		check(t, e, posts, calls, fakeDrafts-1)
	})
	// sources.json retarde la note : l'enregistrement constaté reste acquis
	t.Run("tous, note en retard, puis une autre perte", func(t *testing.T) {
		e, posts, calls := start(t)
		restoreSources := breakSave(t, e.st.sourcesPath())
		e.st.DraftNews(t.Context())
		pendingPrompt(t, e.st.store, "perdue")
		otherProcess(t, e, deleteDrafts(fakeDrafts))
		restoreSources()
		check(t, e, posts, calls, 0)
	})
	// une perte d'avant la rédaction ne concerne pas ces brouillons
	t.Run("tous, après une perte plus ancienne", func(t *testing.T) {
		e := newEnv(t)
		restore := func() {}
		posts, calls := newsOutage(t, e, func() { restore = breakSave(t, e.st.store.path) })
		pendingPrompt(t, e.st.store, "perdue")
		otherProcess(t, e, unrelatedChange)
		e.st.DraftNews(t.Context())
		restore()
		saveNow(t, e)
		otherProcess(t, e, deleteDrafts(fakeDrafts))
		check(t, e, posts, calls, 0)
	})
	// brouillons écrits du premier coup : seule la note attendait
	t.Run("tous, sans panne de data.json", func(t *testing.T) {
		e := newEnv(t)
		restoreSources := func() {}
		posts, calls := newsOutage(t, e, func() { restoreSources = breakSave(t, e.st.sourcesPath()) })
		pendingPrompt(t, e.st.store, "perdue")
		otherProcess(t, e, unrelatedChange)
		e.st.DraftNews(t.Context())
		otherProcess(t, e, deleteDrafts(fakeDrafts))
		restoreSources()
		check(t, e, posts, calls, 0)
	})
}
