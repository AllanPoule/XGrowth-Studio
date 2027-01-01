package main

// Essais automatiques de l'IA (tri, actualités, synthèse ; l'analyse des
// performances n'en prend que la réservation, voir aiPerf) : après un échec ou
// une réponse incomplète, l'attente double. Un contenu n'est essayé que
// aiMaxTries fois si l'IA répond sans résultat utilisable, et aiMaxLost fois si
// elle ne répond pas. L'essai est écrit dans data.json avant l'appel : un
// redémarrage ne remet rien à zéro, et rien n'est appelé si l'écriture échoue.
// Les demandes de l'utilisateur ne passent pas par ces limites.

import (
	"errors"
	"slices"
	"strings"
	"time"
)

const (
	// aiMaxTries : essais avec une réponse inutilisable, au plus par contenu.
	aiMaxTries = 5
	// aiMaxLost : essais sans réponse, au plus par contenu (environ un jour).
	aiMaxLost = 24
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
	// aiPerf n'a qu'une file par compte, sans contenu : l'essai réservé avant
	// l'appel est retiré dès que l'appel se termine, et l'attente après une
	// erreur de l'IA reste celle de PerfState (perfRetryDelay).
	aiPerf = "perf"
)

var (
	errAINotDue = errors.New("essai IA pas encore dû")
	// errAIAnswered : l'IA a répondu, mais le résultat ne sert pas. Toute autre
	// erreur vaut « sans réponse », y compris dans le doute.
	errAIAnswered = errors.New("réponse IA inutilisable")
	errAIEmpty    = answered(errors.New("l'IA n'a rendu aucun brouillon"))
)

type answeredError struct{ error }

func (e answeredError) Unwrap() error        { return e.error }
func (e answeredError) Is(target error) bool { return target == errAIAnswered }

// answered marque une erreur venue d'une réponse de l'IA, sans changer son texte.
func answered(err error) error { return answeredError{err} }

// AITry : essais sans résultat d'un contenu, ou d'une file (un traitement d'un
// compte), et date du dernier. Count : l'IA a répondu (contenu) ou appels
// depuis la dernière réponse exploitable (file). Lost : sans réponse.
type AITry struct {
	Count int       `json:"count"`
	Lost  int       `json:"lost,omitempty"`
	At    time.Time `json:"at"`
}

func (t AITry) total() int { return t.Count + t.Lost }

func (t AITry) waiting(now time.Time) bool {
	return t.total() > 0 && now.Before(t.At.Add(aiRetryDelay(t.total())))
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
	t := d.AITries[aiKey(kind, id)]
	return t.Count >= aiMaxTries || t.Lost >= aiMaxLost
}

// aiStopped : contenus que l'automatisme n'essaie plus, par traitement. Déduit
// des compteurs, rien n'est enregistré. Un contenu traité ou écarté depuis n'y
// est plus, ni une actualité que DraftNews ne prendrait plus (newsItems).
func (d *Data) aiStopped(states sourceStates, now time.Time) map[string][]string {
	out := map[string][]string{aiTriage: {}, aiNews: {}, aiSynthesis: {}}
	add := func(kind, id string) {
		if d.aiExhausted(kind, id) {
			out[kind] = append(out[kind], id)
		}
	}
	for _, it := range d.Items {
		if it.Status != ItemPending {
			continue
		}
		if it.TriagedAt == nil {
			add(aiTriage, it.ID)
		}
	}
	for _, a := range d.Accounts {
		for _, it := range d.newsItems(a, states.get(a.Name), now) {
			add(aiNews, it.ID)
		}
	}
	for _, l := range d.Learnings {
		if l.SynthesizedAt == nil && !l.Ignored {
			add(aiSynthesis, l.ID)
		}
	}
	return out
}

// aiLogStopped écrit, après un essai, la ligne unique de l'arrêt : les contenus
// essayés étaient tous dus avant lui, ceux qui sont épuisés viennent de l'être.
func (d *Data) aiLogStopped(kind, what string, ids []string) {
	n := 0
	for _, id := range ids {
		if d.aiExhausted(kind, id) {
			n++
		}
	}
	if n > 0 {
		d.AddLog("warn", "Essais automatiques arrêtés pour %d contenu(s) (%s), à reprendre à la main", n, what)
	}
}

// aiUseless : l'IA a répondu sans résultat utilisable pour ces contenus.
// L'essai réservé comme « sans réponse » passe dans les aiMaxTries.
func (d *Data) aiUseless(kind string, ids ...string) {
	for _, id := range ids {
		k := aiKey(kind, id)
		if t := d.AITries[k]; t.Lost > 0 {
			t.Lost--
			t.Count++
			d.AITries[k] = t
		}
	}
}

// aiOldestFirst compare deux contenus : jamais essayé d'abord, puis essayé il y
// a le plus longtemps.
func (d *Data) aiOldestFirst(kind, a, b string) int {
	return d.AITries[aiKey(kind, a)].At.Compare(d.AITries[aiKey(kind, b)].At)
}

// aiBatchLen : taille du prochain lot, pris en tête de ids. Elle est divisée par
// deux à chaque essai sans résultat du contenu le plus essayé du lot : sans
// cela, un contenu qui fait échouer l'appel entraînerait ses voisins jusqu'au
// plafond.
func (d *Data) aiBatchLen(kind string, ids []string, full, floor int) int {
	n, worst := 0, 0
	for _, id := range ids {
		worst = max(worst, d.AITries[aiKey(kind, id)].total())
		if n > 0 && n >= max(floor, full>>min(worst, 30)) {
			break
		}
		n++
	}
	return n
}

// aiNewsWholeUnusable et aiNewsWholeLost : essais d'un fil entier avant de le
// diviser. Six essais sans réponse couvrent environ une demi-heure de panne.
const (
	aiNewsWholeUnusable = 2
	aiNewsWholeLost     = 6
)

// aiNewsChunk : les posts d'un fil à rédiger maintenant, en un seul appel. Le
// fil entier est essayé tant qu'il n'a eu ni aiNewsWholeUnusable réponses
// inutilisables ni aiNewsWholeLost essais sans réponse (une panne brève ne le
// découpe pas), puis il est divisé par deux à chaque nouvel échec : un post qui
// fait échouer chaque appel ne prive pas les autres. Les moins essayés passent
// d'abord ; le morceau est rendu dans l'ordre chronologique.
func (d *Data) aiNewsChunk(thread []*Item, now time.Time) []*Item {
	var due []*Item
	for _, it := range thread {
		if d.aiDue(aiNews, it.ID, now) {
			due = append(due, it)
		}
	}
	total := func(it *Item) int { return d.AITries[aiKey(aiNews, it.ID)].total() }
	slices.SortStableFunc(due, func(a, b *Item) int {
		if c := total(a) - total(b); c != 0 {
			return c
		}
		return d.aiOldestFirst(aiNews, a.ID, b.ID)
	})
	n, halvings := 0, 0
	for _, it := range due {
		t := d.AITries[aiKey(aiNews, it.ID)]
		halvings = max(halvings, t.Count-aiNewsWholeUnusable+1, t.Lost-aiNewsWholeLost+1)
		if n > 0 && n >= max(1, len(due)>>min(halvings, 30)) {
			break
		}
		n++
	}
	due = due[:n]
	slices.SortStableFunc(due, func(a, b *Item) int { return a.FetchedAt.Compare(b.FetchedAt) })
	return due
}

// aiLearningBatch choisit le lot avec aiOldestFirst puis aiBatchLen, en gardant
// les plus récents à égalité. Le lot est rendu dans l'ordre inverse de ce choix :
// les derniers essayés d'abord, les jamais essayés à la fin. L'ordre n'est
// chronologique qu'entre des retours essayés à la même date.
func (d *Data) aiLearningBatch(batch []Learning, full, floor int) []Learning {
	slices.Reverse(batch)
	slices.SortStableFunc(batch, func(a, b Learning) int { return d.aiOldestFirst(aiSynthesis, a.ID, b.ID) })
	ids := make([]string, len(batch))
	for i, l := range batch {
		ids[i] = l.ID
	}
	batch = batch[:d.aiBatchLen(aiSynthesis, ids, full, floor)]
	slices.Reverse(batch)
	return batch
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

// clearItemAITries retire les compteurs d'essais (tri et actualités) d'un
// contenu qui n'est plus en attente.
func (d *Data) clearItemAITries(id string) {
	delete(d.AITries, aiKey(aiTriage, id))
	delete(d.AITries, aiKey(aiNews, id))
}

// pruneAITries retire les compteurs d'essais des contenus devenus inéligibles
// (même règle que aiStopped et newsItems) et les files de comptes supprimés ou
// inactives dont l'attente est passée. Renvoie le nombre d'entrées retirées.
func (d *Data) pruneAITries(states sourceStates, now time.Time) int {
	if len(d.AITries) == 0 {
		return 0
	}
	liveAccounts := make(map[string]bool, len(d.Accounts))
	for _, a := range d.Accounts {
		liveAccounts[strings.ToLower(a.Name)] = true
	}
	keep := make(map[string]bool)
	activeQueues := make(map[string]bool)
	for _, it := range d.Items {
		acc := strings.ToLower(it.Account)
		if it.Status == ItemPending && it.TriagedAt == nil && liveAccounts[acc] {
			keep[aiKey(aiTriage, it.ID)] = true
			if !d.aiExhausted(aiTriage, it.ID) {
				activeQueues[aiQueueKey(aiTriage, acc)] = true
			}
		}
	}
	for _, a := range d.Accounts {
		for _, it := range d.newsItems(a, states.get(a.Name), now) {
			keep[aiKey(aiNews, it.ID)] = true
			if !d.aiExhausted(aiNews, it.ID) {
				activeQueues[aiQueueKey(aiNews, a.Name)] = true
			}
		}
	}
	for _, l := range d.Learnings {
		acc := strings.ToLower(l.Account)
		if l.SynthesizedAt == nil && !l.Ignored && (acc == "" || liveAccounts[acc]) {
			keep[aiKey(aiSynthesis, l.ID)] = true
			if !d.aiExhausted(aiSynthesis, l.ID) {
				activeQueues[aiQueueKey(aiSynthesis, "")] = true
				if acc != "" {
					activeQueues[aiQueueKey(aiSynthesis, acc)] = true
				}
			}
		}
	}
	removed := 0
	for k, t := range d.AITries {
		prefix, rest, ok := strings.Cut(k, ":")
		if !ok {
			continue
		}
		stale := false
		switch prefix {
		case aiTriage, aiNews, aiSynthesis:
			stale = !keep[k]
		case aiPerf + "-queue":
			stale = !liveAccounts[rest]
		case aiTriage + "-queue", aiNews + "-queue":
			stale = !liveAccounts[rest] || (!t.waiting(now) && !activeQueues[k])
		case aiSynthesis + "-queue":
			stale = (rest != "" && !liveAccounts[rest]) || (!t.waiting(now) && !activeQueues[k])
		}
		if stale {
			delete(d.AITries, k)
			removed++
		}
	}
	return removed
}

// CleanAITries nettoie les compteurs d'essais IA périmés ou orphelins. N'écrit
// pas dans data.json s'il n'y a rien à retirer.
func (s *Studio) CleanAITries() int {
	d := s.store.Snapshot()
	if len(d.AITries) == 0 {
		return 0
	}
	states := s.sourceStatesSnapshot()
	if d.pruneAITries(states, s.now().UTC()) == 0 {
		return 0
	}
	removed := 0
	_ = s.store.Update(func(d *Data) error {
		removed = d.pruneAITries(states, s.now().UTC())
		return nil
	})
	return removed
}

// reserveAI compte un essai, avant l'appel, pour la file et pour chaque
// contenu. La vérification et l'écriture sont faites sous le même verrou.
// Chaque contenu est compté « sans réponse » tant que l'IA n'a pas répondu : un
// arrêt en plein appel le reste. Renvoie le numéro d'essai le plus élevé du lot.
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
			t := d.AITries[k]
			t.Lost, t.At = t.Lost+1, now
			d.AITries[k] = t
			try = max(try, t.total())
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
	if errors.Is(err, errAIAnswered) {
		return "réponse inutilisable"
	}
	return "sans réponse : " + perfErrorKind(err)
}
