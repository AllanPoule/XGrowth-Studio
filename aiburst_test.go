package main

// Un post fautif ne prive pas les autres posts de sa source, et une
// IA qui tombe après le tri n'est pas appelée une fois par contenu gardé.

import (
	"context"
	"fmt"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestPoisonPostDoesNotStarveItsSource(t *testing.T) {
	for name, poison := range map[string]error{"réponses inutilisables": answered(errDown), "sans réponse": errDown} {
		t.Run(name, func(t *testing.T) {
			e := newEnv(t)
			e.newsFrom(t, "src", "poison")
			e.newsFrom(t, "src", "bon1")
			e.newsFrom(t, "src", "bon2")
			var drafted []string
			calls := 0
			e.ai.fail = func(user string) error {
				calls++
				if strings.Contains(user, "poison") {
					return poison
				}
				drafted = append(drafted, user)
				return nil
			}
			for range 100 {
				e.st.DraftNews(context.Background())
				e.now = e.now.Add(aiRetryMax)
				_ = e.st.store.Update(func(d *Data) error { // le fil reste récent
					for _, it := range d.Items {
						it.FetchedAt = e.now.Add(-time.Hour)
					}
					return nil
				})
			}
			all := strings.Join(drafted, "\n")
			for _, want := range []string{"bon1", "bon2"} {
				if !strings.Contains(all, want) {
					t.Errorf("%s jamais rédigé (%d appels)", want, calls)
				}
			}
			d := e.st.store.Snapshot()
			if !d.aiExhausted(aiNews, "poison") {
				t.Error("le post fautif doit finir par ne plus être essayé")
			}
			// 2 essais du fil, les 2 bons, puis le fautif seul jusqu'à son plafond
			limit := 2 + 2 + aiMaxTries - 2
			if poison == errDown {
				limit = 2 + 2 + aiMaxLost - 2
			}
			if calls > limit {
				t.Errorf("%d appels, %d au plus", calls, limit)
			}
		})
	}
}

// Une panne brève ne découpe pas le fil : un seul brouillon pour toute la suite.
func TestShortOutageKeepsTheThreadTogether(t *testing.T) {
	e := newEnv(t)
	e.newsFrom(t, "src", "p1")
	e.newsFrom(t, "src", "p2")
	e.newsFrom(t, "src", "p3")
	calls := 0
	e.ai.fail = func(string) error {
		if calls++; calls == 1 {
			return errDown
		}
		return nil
	}
	e.st.DraftNews(context.Background())
	e.now = e.now.Add(aiRetryFirst)
	r := e.st.DraftNews(context.Background())
	for _, id := range []string{"p1", "p2", "p3"} {
		if !strings.Contains(e.ai.lastMsg, id) {
			t.Fatalf("%s absent du second essai : %s", id, e.ai.lastMsg)
		}
	}
	if len(r) != 1 || r[0].Drafted != 1 || calls != 2 {
		t.Fatalf("%+v, %d appels", r, calls)
	}
}

func TestNoDraftBurstWhenTheAIFallsAfterTriage(t *testing.T) {
	for _, onlyAuto := range []bool{true, false} {
		t.Run(fmt.Sprint("auto=", onlyAuto), func(t *testing.T) {
			e := newEnv(t)
			var ids []string
			for i := range 30 {
				ids = append(ids, fmt.Sprintf("agent%02d", i)) // suggérés par l'IA factice
			}
			e.pending(t, ids...)
			var drafts atomic.Int32
			e.ai.fail = func(user string) error {
				if strings.HasPrefix(user, "Trie ces contenus") {
					return nil
				}
				drafts.Add(1)
				return errDown
			}
			r := e.st.TriagePending(context.Background(), "main", onlyAuto, true)
			if drafts.Load() != maxDraftFails || len(r) != 1 || r[0].Triaged != 30 {
				t.Fatalf("%d rédactions tentées, %+v", drafts.Load(), r)
			}
			if !onlyAuto && !strings.Contains(r[0].Error, "30 brouillon(s) non rédigé(s)") {
				t.Fatalf("bilan : %q", r[0].Error)
			}
			if onlyAuto && len(e.logLines("rédaction arrêtée")) != 1 {
				t.Fatalf("journal : %v", e.logLines("brouillon"))
			}
		})
	}
}

// Un contenu que l'IA refuse ne prive pas les autres de leur brouillon.
func TestOneFailingDraftDoesNotStopTheOthers(t *testing.T) {
	e := newEnv(t)
	e.pending(t, "agent1", "agent2", "agent3", "agent4")
	var drafts atomic.Int32
	e.ai.fail = func(user string) error {
		if strings.HasPrefix(user, "Trie ces contenus") {
			return nil
		}
		drafts.Add(1)
		// deux échecs, jamais d'affilée (agent1 puis agent3)
		if strings.Contains(user, "Contenu agent1") || strings.Contains(user, "Contenu agent3") {
			return answered(errDown)
		}
		return nil
	}
	if r := e.st.TriagePending(context.Background(), "main", true, true); drafts.Load() != 4 || r[0].Drafted != 2 {
		t.Fatalf("%d rédactions, %+v", drafts.Load(), r)
	}
}
