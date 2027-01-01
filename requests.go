package main

// Demandes répétées : quand une réponse se perd, le navigateur ou l'utilisateur
// renvoie la même demande. Avec l'en-tête X-XGrowth-Request, le serveur la
// reconnaît : elle attend le premier traitement ou reçoit son résultat, sans
// second appel à l'IA ni contenu en double. Sans l'en-tête, rien ne change.
//
// Le registre est en mémoire : un redémarrage le vide. L'identifiant, le corps
// et la réponse gardée ne vont ni au journal ni dans un message.

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"regexp"
	"sync"
	"time"
)

const (
	requestHeader = "X-XGrowth-Request"
	// requestKeep : durée pendant laquelle un résultat reste rendu, après la fin.
	requestKeep = 10 * time.Minute
	// requestMax : demandes retenues au plus, en cours et finies.
	requestMax = 64
	// requestTimeout : filet pour un traitement qui ne dépend plus du navigateur.
	requestTimeout = 30 * time.Minute
	// requestStopWait : à l'arrêt, attente des traitements annulés, pour ne pas
	// laisser derrière soi une CLI d'IA encore en marche.
	requestStopWait = 5 * time.Second
)

var (
	requestIDRe = regexp.MustCompile(`^[A-Za-z0-9_-]{16,64}$`)

	errRequestID      = errors.New("identifiant de demande invalide")
	errRequestReused  = errors.New("identifiant de demande déjà utilisé pour une autre demande : rechargez la page, puis recommencez")
	errRequestsFull   = errors.New("trop de demandes en cours : attendez la fin de l'une d'elles, puis recommencez")
	errRequestStopped = errors.New("le studio s'arrête : recommencez après son redémarrage")
	errRequestCrashed = errors.New("la demande s'est arrêtée sur une erreur interne : vérifiez le résultat, puis recommencez")
)

// requestID lit l'identifiant de la demande ; vide si l'en-tête est absent.
func requestID(r *http.Request) (string, error) {
	v := r.Header.Values(requestHeader)
	if len(v) == 0 {
		return "", nil
	}
	if len(v) > 1 || !requestIDRe.MatchString(v[0]) {
		return "", errRequestID
	}
	return v[0], nil
}

// requestSum est l'empreinte du chemin et du corps décodé : l'ordre des champs
// et les espaces du JSON reçu ne comptent pas.
func requestSum(r *http.Request, body map[string]any) [sha256.Size]byte {
	b, _ := json.Marshal(body) // décodé d'un JSON : toujours encodable
	return sha256.Sum256(append([]byte(r.URL.Path+"\x00"), b...))
}

// validationRequest est l'empreinte d'une demande de validation, enregistrée sur
// le post (Post.ValidationRequest) ; vide sans identifiant.
func validationRequest(r *http.Request, body map[string]any) (string, error) {
	id, err := requestID(r)
	if id == "" || err != nil {
		return "", err
	}
	sum := requestSum(r, body)
	h := sha256.Sum256(append([]byte(id+"\x00"), sum[:]...))
	return hex.EncodeToString(h[:]), nil
}

// response est une réponse JSON déjà encodée.
type response struct {
	code int
	body []byte
}

func encodeResponse(data any, err error) response {
	code, e := newEnvelope(data, err)
	var b bytes.Buffer
	_ = json.NewEncoder(&b).Encode(e)
	return response{code, b.Bytes()}
}

func (res response) write(w http.ResponseWriter) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(res.code)
	_, _ = w.Write(res.body)
}

type requestEntry struct {
	sum   [sha256.Size]byte
	done  chan struct{} // fermé à la fin ; res et holds ne changent plus ensuite
	ended time.Time     // zéro tant que le traitement est en cours
	res   response
	holds func() bool // voir creation ; nil : le résultat vaut tant qu'il est gardé
}

// creation est le résultat d'une route qui enregistre un élément que
// l'utilisateur peut ensuite changer ou supprimer : data est la réponse, holds
// dit si l'élément est encore tel que la demande l'a laissé. Sinon la même
// demande est traitée de nouveau, au lieu de répondre « réussi » sans rien
// écrire.
type creation struct {
	data  any
	holds func() bool
}

func unwrapCreation(out any) (any, func() bool) {
	if c, ok := out.(creation); ok {
		return c.data, c.holds
	}
	return out, nil
}

type requestLog struct {
	ctx context.Context // celui du serveur : son arrêt annule les traitements
	now func() time.Time

	mu      sync.Mutex
	entries map[string]*requestEntry
	closed  bool
}

func newRequestLog(ctx context.Context, now func() time.Time) *requestLog {
	return &requestLog{ctx: ctx, now: now, entries: map[string]*requestEntry{}}
}

// pruneLocked oublie les demandes finies depuis au moins requestKeep et
// renvoie la clé de la plus ancienne demande finie restante.
func (l *requestLog) pruneLocked() (oldest string) {
	now := l.now()
	for k, x := range l.entries {
		if x.ended.IsZero() {
			continue // en cours : jamais oubliée
		}
		if now.Sub(x.ended) >= requestKeep {
			delete(l.entries, k)
		} else if oldest == "" || x.ended.Before(l.entries[oldest].ended) {
			oldest = k
		}
	}
	return oldest
}

// begin retrouve la demande id, ou la réserve ; first : c'est à l'appelant de
// la traiter, puis d'appeler end.
func (l *requestLog) begin(id string, sum [sha256.Size]byte) (e *requestEntry, first bool, err error) {
	for {
		l.mu.Lock()
		if l.closed {
			l.mu.Unlock()
			return nil, false, errRequestStopped
		}
		oldest := l.pruneLocked()
		cur := l.entries[id]
		if cur == nil {
			if len(l.entries) >= requestMax {
				if oldest == "" {
					l.mu.Unlock()
					return nil, false, errRequestsFull
				}
				delete(l.entries, oldest)
			}
			e = &requestEntry{sum: sum, done: make(chan struct{})}
			l.entries[id] = e
			l.mu.Unlock()
			return e, true, nil
		}
		if cur.sum != sum {
			l.mu.Unlock()
			return nil, false, errRequestReused
		}
		if cur.ended.IsZero() || cur.holds == nil {
			l.mu.Unlock()
			return cur, false, nil
		}
		holds := cur.holds
		l.mu.Unlock()

		// Hors verrou : holds peut lire le Store sans bloquer les autres routes.
		if holds() {
			return cur, false, nil
		}

		l.mu.Lock()
		if l.closed {
			l.mu.Unlock()
			return nil, false, errRequestStopped
		}
		// De deux renvois simultanés quand holds vaut false, un seul recrée :
		// le second retrouve l'entrée en cours et l'attend.
		if l.entries[id] != cur {
			l.mu.Unlock()
			continue
		}
		delete(l.entries, id)
		oldest = l.pruneLocked()
		if len(l.entries) >= requestMax {
			if oldest == "" {
				l.mu.Unlock()
				return nil, false, errRequestsFull
			}
			delete(l.entries, oldest)
		}
		e = &requestEntry{sum: sum, done: make(chan struct{})}
		l.entries[id] = e
		l.mu.Unlock()
		return e, true, nil
	}
}

// end rend le résultat aux demandes en attente. Un échec n'est pas retenu : la
// demande suivante relance le traitement.
func (l *requestLog) end(id string, e *requestEntry, res response, keep bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	e.res, e.ended = res, l.now()
	if !keep {
		delete(l.entries, id)
	}
	close(e.done)
}

type routeFunc func(r *http.Request, body map[string]any) (any, error)

// run traite une demande réservée par begin. Le traitement ne dépend plus de la
// connexion du navigateur, seulement du serveur. Un panic libère aussi la
// demande, puis suit son cours.
func (l *requestLog) run(id string, e *requestEntry, r *http.Request, body map[string]any, h routeFunc) response {
	res, keep := encodeResponse(nil, errRequestCrashed), false
	defer func() { l.end(id, e, res, keep) }()
	ctx, cancel := context.WithTimeout(l.ctx, requestTimeout)
	defer cancel()
	out, err := h(r.WithContext(ctx), body)
	// lu seulement après end, qui prend le verrou
	out, e.holds = unwrapCreation(out)
	res, keep = encodeResponse(out, err), err == nil
	return res
}

// once emballe une route dont une demande répétée coûterait un appel à l'IA ou
// créerait un doublon. Hôte, session, en-tête X-XGrowth et taille du corps sont
// déjà contrôlés ; la session l'est de nouveau après une attente, qui peut durer.
func (l *requestLog) once(gate *authGate, w http.ResponseWriter, r *http.Request, body map[string]any, h routeFunc) {
	id, err := requestID(r)
	if err != nil {
		reply(w, nil, err)
		return
	}
	if id == "" {
		out, err := h(r, body)
		out, _ = unwrapCreation(out)
		reply(w, out, err)
		return
	}
	e, first, err := l.begin(id, requestSum(r, body))
	if err != nil {
		reply(w, nil, err)
		return
	}
	if first {
		l.run(id, e, r, body, h).write(w)
		return
	}
	select {
	case <-e.done:
	case <-r.Context().Done():
		return // plus personne à qui répondre
	case <-l.ctx.Done():
		reply(w, nil, errRequestStopped)
		return
	}
	if !gate.authenticated(r) {
		unauthorized(w)
		return
	}
	e.res.write(w)
}

// stop refuse toute nouvelle demande et attend la fin de celles en cours, max au
// plus ; false si l'une d'elles tourne encore. Le contexte est déjà annulé.
func (l *requestLog) stop(max time.Duration) bool {
	l.mu.Lock()
	l.closed = true
	var running []*requestEntry
	for _, e := range l.entries {
		if e.ended.IsZero() {
			running = append(running, e)
		}
	}
	l.mu.Unlock()
	limit := time.After(max)
	for _, e := range running {
		select {
		case <-e.done:
		case <-limit:
			return false
		}
	}
	return true
}
