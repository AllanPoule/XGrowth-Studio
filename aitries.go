package main

// Essais automatiques de l'IA (tri, actualités, synthèse) : après un échec ou
// une réponse incomplète, l'attente double et un contenu n'est essayé que
// aiMaxTries fois. L'essai est écrit dans data.json avant l'appel : un
// redémarrage ne remet rien à zéro, et rien n'est appelé si l'écriture échoue.
// Les demandes de l'utilisateur ne passent pas par ces limites.

import (
	"errors"
	"strings"
	"time"
)

const (
	// aiMaxTries : essais automatiques au plus par contenu.
	aiMaxTries = 5
	// aiRetryFirst : attente après le premier essai sans résultat, doublée
	// ensuite (1, 2, 4, 8, 16 min…) jusqu'à aiRetryMax.
	aiRetryFirst = time.Minute
	aiRetryMax   = time.Hour
)

// Traitements dont les essais sont comptés.
const (
	aiTriage    = "triage"
	aiNews      = "news"
	aiSynthesis = "synthesis"
)

var (
	errAINotDue = errors.New("essai IA pas encore dû")
	errAIEmpty  = errors.New("l'IA n'a rendu aucun brouillon")
)

// AITry : essais sans résultat d'un contenu, ou d'une file (un traitement d'un
// compte), et date du dernier.
type AITry struct {
	Count int       `json:"count"`
	At    time.Time `json:"at"`
}

func (t AITry) waiting(now time.Time) bool {
	return t.Count > 0 && now.Before(t.At.Add(aiRetryDelay(t.Count)))
}

// aiRetryDelay : attente avant l'essai qui suit le n-ième resté sans résultat.
func aiRetryDelay(n int) time.Duration {
	d := aiRetryFirst
	for i := 1; i < n && d < aiRetryMax; i++ {
		d *= 2
	}
	return min(d, aiRetryMax)
}

func aiKey(kind, id string) string { return kind + ":" + id }

func aiQueueKey(kind, account string) string { return kind + "-queue:" + strings.ToLower(account) }

// aiQueueWaiting : la file attend après un appel resté sans résultat. Sans
// elle, une IA en panne serait appelée à chaque passage avec d'autres contenus.
func (d *Data) aiQueueWaiting(kind, account string, now time.Time) bool {
	return d.AITries[aiQueueKey(kind, account)].waiting(now)
}

func (d *Data) aiExhausted(kind, id string) bool {
	return d.AITries[aiKey(kind, id)].Count >= aiMaxTries
}

// aiDue : le contenu peut être essayé automatiquement maintenant.
func (d *Data) aiDue(kind, id string, now time.Time) bool {
	return !d.aiExhausted(kind, id) && !d.AITries[aiKey(kind, id)].waiting(now)
}

// aiAnswered oublie les essais des contenus traités ; l'IA ayant répondu, la
// file repart sans attente.
func (d *Data) aiAnswered(kind, account string, ids ...string) {
	if len(ids) == 0 {
		return
	}
	for _, id := range ids {
		delete(d.AITries, aiKey(kind, id))
	}
	delete(d.AITries, aiQueueKey(kind, account))
}

// reserveAI compte un essai, avant l'appel, pour la file et pour chaque
// contenu. La vérification et l'écriture sont faites sous le même verrou.
// Renvoie le numéro d'essai le plus élevé du lot.
func (s *Studio) reserveAI(kind, account string, ids []string) (int, error) {
	try := 0
	err := s.store.Reserve(func(d *Data) error {
		now := s.now().UTC()
		if d.aiQueueWaiting(kind, account, now) {
			return errAINotDue
		}
		if d.AITries == nil {
			d.AITries = map[string]AITry{}
		}
		for _, id := range ids {
			if !d.aiDue(kind, id, now) {
				return errAINotDue
			}
			k := aiKey(kind, id)
			n := d.AITries[k].Count + 1
			d.AITries[k] = AITry{Count: n, At: now}
			try = max(try, n)
		}
		q := aiQueueKey(kind, account)
		d.AITries[q] = AITry{Count: d.AITries[q].Count + 1, At: now}
		return nil
	})
	return try, err
}

// aiLog écrit la ligne de journal d'un essai.
func (s *Studio) aiLog(level, format string, args ...any) {
	_ = s.store.Update(func(d *Data) error { d.AddLog(level, format, args...); return nil })
}

// aiFailureKind : catégorie fixe d'un échec, jamais le message du fournisseur.
func aiFailureKind(err error) string {
	if errors.Is(err, errAIEmpty) {
		return "réponse incomplète"
	}
	return perfErrorKind(err)
}
