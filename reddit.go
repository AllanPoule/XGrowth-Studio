package main

// Source « Reddit » de la veille. Le studio ne parle jamais à Reddit : il lit
// l'archive publique Arctic Shift (gratuite, sans clé ni compte), en
// lecture seule, au plus une requête toutes les 2 secondes. Les fils deviennent
// des contenus de veille ordinaires ; le lien d'un fil n'est jamais ouvert par
// le studio.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"time"
)

// arcticShiftAPI est remplacé dans les tests. Seul moteur de la source Reddit.
var arcticShiftAPI = "https://arctic-shift.photon-reddit.com"

// Cadence et limites du relevé.
const (
	defaultRedditEvery       = 120 // minutes entre deux relevés
	minRedditEvery           = 30
	maxRedditSubs            = 40
	maxRedditKeywords        = 10
	redditPerRequest         = 50              // fils demandés par requête (et au premier relevé)
	redditFirstWindow        = 48 * time.Hour  // fenêtre du premier relevé d'un sub
	redditExcerptRunes       = 1500            // titre + extrait du fil
	redditMaxBody            = 4 << 20         // corps de réponse lu au plus
	redditMaxFailures        = 3               // échecs consécutifs avant d'arrêter le relevé
	redditRequestSpacing     = 2 * time.Second // espacement global entre deux requêtes
	redditMaxRequestsPerPoll = 5               // budget maximal de requêtes par passage PollSources
	redditUnbounded          = -1              // budget illimité (CLI --all)
)

// DefaultRedditSubs : subs proposés, dans l'ordre de réchauffement conseillé.
// Ils ne sont appliqués qu'à l'enregistrement par l'utilisateur.
var DefaultRedditSubs = []string{
	"vibecoding", "ClaudeCode", "ClaudeAI", "AI_Agents", "ChatGPTCoding", "selfhosted", "n8n", "ObsidianMD",
	"influencermarketing", "DigitalMarketing", "socialmedia", "agency", "marketingagency", "SocialMediaManagers",
	"EntreprendreenFrance", "Entrepreneur_France", "France_IA", "developpeurs",
	"SaaS", "SideProject", "indiehackers", "microsaas",
	"CreatorEconomy", "NewTubers", "InstagramMarketing", "UGCcreators", "YouTubeCreateur_FR",
	"daddit",
}

// RedditSettings : réglages Reddit d'un compte (hors LinkedIn).
type RedditSettings struct {
	Subs         []string `json:"subs,omitempty"`
	Keywords     []string `json:"keywords,omitempty"`     // facultatifs : un mot-clé = une requête par sub
	Warmup       *bool    `json:"warmup,omitempty"`       // réchauffement : absent = actif
	EveryMinutes int      `json:"everyMinutes,omitempty"` // 0 = 120
	// Lot 2 : garde-fous des brouillons de réponse (voir reddit_reply.go).
	Domain     string   `json:"domain,omitempty"`     // seul domaine autorisé pour un lien, hors réchauffement
	ChildNames []string `json:"childNames,omitempty"` // prénoms jamais cités dans un brouillon r/daddit
}

// WarmupOn : le réchauffement est actif tant qu'il n'est pas désactivé.
func (r RedditSettings) WarmupOn() bool { return r.Warmup == nil || *r.Warmup }

func (r RedditSettings) every() time.Duration {
	return time.Duration(orDefault(r.EveryMinutes, defaultRedditEvery)) * time.Minute
}

var redditSubRe = regexp.MustCompile(`^[A-Za-z0-9_]{3,21}$`)

func normalizeReddit(r *RedditSettings) error {
	var subs []string
	seen := map[string]bool{}
	for _, raw := range r.Subs {
		s := strings.TrimSpace(raw)
		s = strings.TrimSpace(strings.TrimPrefix(strings.TrimPrefix(s, "/"), "r/"))
		s = strings.TrimPrefix(s, "R/")
		if s == "" {
			continue
		}
		if !redditSubRe.MatchString(s) {
			return fmt.Errorf("sub Reddit %q invalide (3 à 21 caractères : lettres, chiffres, _)", raw)
		}
		if k := strings.ToLower(s); !seen[k] {
			seen[k] = true
			subs = append(subs, s)
		}
	}
	if len(subs) > maxRedditSubs {
		return fmt.Errorf("Reddit : %d subs au plus", maxRedditSubs)
	}
	var kws []string
	for _, k := range r.Keywords {
		if k = strings.TrimSpace(k); k != "" {
			kws = append(kws, k)
		}
	}
	if len(kws) > maxRedditKeywords {
		return fmt.Errorf("Reddit : %d mots-clés au plus", maxRedditKeywords)
	}
	if r.EveryMinutes < 0 || (r.EveryMinutes > 0 && r.EveryMinutes < minRedditEvery) || r.EveryMinutes > 1440 {
		return fmt.Errorf("Reddit : intervalle de %d à 1440 minutes", minRedditEvery)
	}
	dom, err := normalizeRedditDomain(r.Domain)
	if err != nil {
		return err
	}
	names, err := normalizeChildNames(r.ChildNames)
	if err != nil {
		return err
	}
	r.Subs, r.Keywords, r.Domain, r.ChildNames = subs, kws, dom, names
	return nil
}

// ---------------------------------------------------------------- espacement

// Horloge et attente injectables : les tests n'attendent jamais pour de vrai.
var (
	redditNow   = time.Now
	redditSleep = func(ctx context.Context, d time.Duration) error {
		t := time.NewTimer(d)
		defer t.Stop()
		select {
		case <-t.C:
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	redditGap  = redditRequestSpacing
	redditMu   sync.Mutex
	redditLast time.Time
)

// redditWait garantit au moins redditGap entre deux requêtes, tous comptes confondus.
// Il réserve un créneau sous verrou puis dort hors verrou, afin de ne jamais
// bloquer les appels interactifs (ajout manuel d'un fil) derrière une attente.
func redditWait(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	redditMu.Lock()
	now := redditNow()
	prev := redditLast
	slot := now
	if !redditLast.IsZero() {
		if next := redditLast.Add(redditGap); next.After(slot) {
			slot = next
		}
	}
	redditLast = slot
	wait := slot.Sub(now)
	redditMu.Unlock()

	if wait > 0 {
		if err := redditSleep(ctx, wait); err != nil {
			redditMu.Lock()
			if redditLast.Equal(slot) {
				redditLast = prev
			}
			redditMu.Unlock()
			return err
		}
	}
	return nil
}

// ---------------------------------------------------------------- lecture

type redditPost struct {
	ID         string  `json:"id"`
	Title      string  `json:"title"`
	Selftext   string  `json:"selftext"`
	Permalink  string  `json:"permalink"`
	CreatedUTC float64 `json:"created_utc"`
	Subreddit  string  `json:"subreddit"`
	Author     string  `json:"author"`
}

// errRedditStopped : arrêt demandé (contexte annulé), pas une panne du service.
var errRedditStopped = errors.New("relevé interrompu")

// redditFetch lit une page de fils de l'archive. Les erreurs renvoyées ne
// contiennent jamais l'URL demandée.
func redditFetch(ctx context.Context, sub, query string, after int64) ([]redditPost, error) {
	q := url.Values{}
	q.Set("subreddit", sub)
	q.Set("after", fmt.Sprint(after))
	q.Set("limit", fmt.Sprint(redditPerRequest))
	q.Set("sort", "asc") // les plus anciens d'abord : un curseur plafonné ne saute rien
	if query != "" {
		q.Set("query", query)
	}
	return redditGET(ctx, "/api/posts/search", q)
}

// redditGET : unique point de sortie réseau de la source Reddit. GET anonyme vers
// l'archive, espacé de redditGap, jamais d'identifiant.
func redditGET(ctx context.Context, path string, q url.Values) ([]redditPost, error) {
	if err := redditWait(ctx); err != nil {
		return nil, errRedditStopped
	}
	req, err := http.NewRequestWithContext(ctx, "GET", arcticShiftAPI+path+"?"+q.Encode(), nil)
	if err != nil {
		return nil, errors.New("Arctic Shift : requête invalide")
	}
	req.Header.Set("User-Agent", "xgrowth-studio")
	req.Header.Set("Accept", "application/json")
	resp, err := httpClient.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return nil, errRedditStopped
		}
		var ne interface{ Timeout() bool }
		if errors.Is(err, context.DeadlineExceeded) || (errors.As(err, &ne) && ne.Timeout()) {
			return nil, errors.New("Arctic Shift : délai dépassé")
		}
		return nil, errors.New("Arctic Shift : service injoignable")
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		return nil, fmt.Errorf("Arctic Shift : HTTP %d", resp.StatusCode)
	}
	var out struct {
		Data []redditPost `json:"data"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, redditMaxBody)).Decode(&out); err != nil {
		return nil, errors.New("Arctic Shift : réponse illisible")
	}
	return out.Data, nil
}

// contenuTagRe : toute balise <contenu_x> du texte Reddit est neutralisée pour
// qu'un fil ne puisse pas sortir de son enveloppe de données dans le tri.
var contenuTagRe = regexp.MustCompile(`(?i)<\s*/?\s*contenu_x[^>]*>?`)

func redditText(p redditPost) string {
	text := strings.TrimSpace(p.Title)
	if b := strings.TrimSpace(p.Selftext); b != "" {
		text += "\n\n" + b
	}
	text = contenuTagRe.ReplaceAllString(text, "[balise retirée]")
	if r := []rune(text); len(r) > redditExcerptRunes {
		text = string(r[:redditExcerptRunes]) + "…"
	}
	return text
}

// redditThreadURL : l'adresse du fil, jamais ouverte ni appelée par le studio.
// Le permalink doit être un chemin /r/… ; sinon le fil est ignoré.
func redditThreadURL(permalink string) (string, bool) {
	if !strings.HasPrefix(permalink, "/r/") || strings.ContainsAny(permalink, " \t\r\n\\?#") || strings.Contains(permalink, "//") || strings.Contains(permalink, "..") {
		return "", false
	}
	return "https://www.reddit.com" + permalink, true
}

func redditRemoved(p redditPost) bool {
	switch strings.TrimSpace(p.Selftext) {
	case "[removed]", "[deleted]":
		return true
	}
	return strings.TrimSpace(p.Title) == "" || strings.TrimSpace(p.Title) == "[removed]" || strings.TrimSpace(p.Title) == "[deleted]"
}

// redditPoll relève les subs d'un compte dans la limite du budget de requêtes
// (redditUnbounded = sans limite). Il renvoie les contenus trouvés, si au moins
// une requête a eu lieu, et le nombre de requêtes consommées.
func redditPoll(ctx context.Context, a *Account, st *SourceState, now time.Time, force bool, budget int) (items []*Item, ran bool, used int) {
	cfg := a.Sources.Reddit
	if len(cfg.Subs) == 0 {
		// plus de veille Reddit : l'ancienne erreur et les curseurs n'ont plus lieu d'être
		st.RedditError, st.RedditAfter, st.RedditPollCursor, st.RedditQueryCursor = "", nil, 0, 0
		return nil, false, 0
	}
	if st.RedditPollCursor < 0 || st.RedditPollCursor >= len(cfg.Subs) {
		st.RedditPollCursor = 0
		st.RedditQueryCursor = 0
	}
	queries := cfg.Keywords
	if len(queries) == 0 {
		queries = []string{""}
	}
	if st.RedditQueryCursor < 0 || st.RedditQueryCursor >= len(queries) {
		st.RedditQueryCursor = 0
	}
	inProgress := st.RedditPollCursor > 0 || st.RedditQueryCursor > 0
	if !inProgress && !force && !st.RedditTriedAt.IsZero() && now.Sub(st.RedditTriedAt) < cfg.every() {
		return nil, false, 0
	}
	if budget == 0 {
		return nil, false, 0
	}
	if st.RedditAfter == nil {
		st.RedditAfter = map[string]int64{}
	}
	inBatch := map[string]bool{}
	var lastErr string
	succeeded, failures := 0, 0
	stoppedByOutage := false
	collect := func(sub string, found []redditPost, newest int64) int64 {
		for _, p := range found {
			if ts := int64(p.CreatedUTC); ts > newest {
				newest = ts
			}
			u, ok := redditThreadURL(p.Permalink)
			if !ok || redditRemoved(p) || inBatch[u] {
				continue
			}
			inBatch[u] = true
			it := &Item{ID: newID("i"), Account: a.Name, Source: "reddit:" + sub, URL: u, Author: p.Author,
				Text: redditText(p), Status: ItemPending, FetchedAt: now}
			if p.CreatedUTC > 0 {
				it.PostedAt = time.Unix(int64(p.CreatedUTC), 0).UTC()
			}
			items = append(items, it)
		}
		return newest
	}
subs:
	for i := st.RedditPollCursor; i < len(cfg.Subs); i++ {
		qStart := 0
		if i == st.RedditPollCursor {
			qStart = st.RedditQueryCursor
		}
		if budget > 0 {
			rem := budget - used
			if rem <= 0 {
				break subs
			}
			// Ne coupe pas un sub au milieu de ses mots-clés si un sub entier a déjà
			// été relevé et que le budget restant ne suffit pas pour ce sub.
			if used > 0 && rem < len(queries)-qStart {
				break subs
			}
		}
		sub := cfg.Subs[i]
		key := strings.ToLower(sub)
		after, hadCursor := st.RedditAfter[key]
		if !hadCursor {
			after = now.Add(-redditFirstWindow).Unix()
		}
		newest, cappedMin := after, int64(0) // cappedMin : plus petit maximum des requêtes pleines
		var found []redditPost
		for qi := qStart; qi < len(queries); qi++ {
			if budget > 0 && used >= budget {
				if len(found) > 0 {
					collect(sub, found, newest)
					succeeded++
				}
				st.RedditPollCursor = i
				st.RedditQueryCursor = qi
				break subs
			}
			used++
			posts, err := redditSource.SearchPosts(ctx, sub, queries[qi], after)
			if err != nil {
				if errors.Is(err, errRedditStopped) {
					lastErr = err.Error()
					st.RedditPollCursor = i
					st.RedditQueryCursor = qi
					break subs
				}
				lastErr = err.Error()
				failures++
				if failures >= redditMaxFailures {
					stoppedByOutage = true
					break subs
				}
				st.RedditPollCursor = i + 1
				st.RedditQueryCursor = 0
				continue subs // ce sub reste au même curseur ; les autres continuent
			}
			qmax := after
			for _, p := range posts {
				if ts := int64(p.CreatedUTC); ts > qmax {
					qmax = ts
				}
			}
			if len(posts) >= redditPerRequest && (cappedMin == 0 || qmax < cappedMin) {
				cappedMin = qmax
			}
			found = append(found, posts...)
		}
		failures = 0
		succeeded++
		newest = collect(sub, found, newest)
		if cappedMin > 0 {
			// une requête a rendu sa page pleine : le curseur ne dépasse pas son dernier fil,
			// le reste sera relevé au passage suivant (dédoublonné par URL)
			newest = cappedMin
		}
		st.RedditAfter[key] = newest
		st.RedditPollCursor = i + 1
		st.RedditQueryCursor = 0
	}
	if stoppedByOutage || st.RedditPollCursor >= len(cfg.Subs) {
		st.RedditTriedAt = now
		st.RedditPollCursor = 0
		st.RedditQueryCursor = 0
	}
	st.RedditError = lastErr
	if succeeded > 0 {
		st.RedditAt = now
	}
	return items, used > 0, used
}
