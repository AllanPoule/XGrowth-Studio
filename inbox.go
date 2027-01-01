package main

// Boîte de réception communautaire X : les réponses reçues sur les posts
// publiés du compte, pour suivre les personnes qui réagissent déjà.
//
// Règles de sécurité :
//   - la récupération se fait dans la boucle IA (TickAI), jamais dans celle de
//     la publication ;
//   - elle est bornée par un plafond de lectures par jour et par compte
//     (l'API officielle facture chaque post lu) et par une fréquence réglable ;
//   - rien n'est jamais envoyé ici : « Rédiger une réponse » crée un brouillon
//     ordinaire (statut draft) qui ne part que par la validation habituelle.

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

const (
	InboxTodo     = "todo"     // À traiter
	InboxAnswered = "answered" // Répondu
	InboxIgnored  = "ignored"  // Ignoré

	inboxDefaultEvery  = 60  // minutes entre deux passages
	inboxMinEvery      = 15  // minutes
	inboxDefaultCap    = 100 // lectures par jour
	inboxMinCap        = 10  // une page minimale de l'API X
	inboxMaxCap        = 1000
	inboxDefaultWindow = 7  // jours : on suit les posts publiés depuis moins de N jours
	inboxMaxWindow     = 30 // jours
	inboxPostsPerPass  = 3  // posts relus au plus par passage
	inboxMaxPage       = 100
	inboxMaxWorkers    = 4  // lectures concurrentes au plus par passage
	inboxKeepDays      = 90 // les réponses traitées plus anciennes sont purgées
	inboxMax           = 2000
)

// InboxSettings : réglages de la boîte de réception d'un compte. Désactivée par
// défaut : sur l'API officielle, chaque post lu coûte de l'argent.
type InboxSettings struct {
	Enabled      bool `json:"enabled,omitempty"`
	EveryMinutes int  `json:"everyMinutes,omitempty"` // 0 = 60
	DailyCap     int  `json:"dailyCap,omitempty"`     // réponses lues par jour, 0 = 100
	WindowDays   int  `json:"windowDays,omitempty"`   // 0 = 7
}

func (i InboxSettings) every() time.Duration {
	if i.EveryMinutes < inboxMinEvery {
		return inboxDefaultEvery * time.Minute
	}
	return time.Duration(i.EveryMinutes) * time.Minute
}

func (i InboxSettings) cap() int {
	if i.DailyCap < inboxMinCap {
		return inboxDefaultCap
	}
	if i.DailyCap > inboxMaxCap {
		return inboxMaxCap
	}
	return i.DailyCap
}

func (i InboxSettings) window() time.Duration {
	if i.WindowDays < 1 {
		return inboxDefaultWindow * 24 * time.Hour
	}
	if i.WindowDays > inboxMaxWindow {
		return inboxMaxWindow * 24 * time.Hour
	}
	return time.Duration(i.WindowDays) * 24 * time.Hour
}

// InboxEntry : une réponse reçue sur un post du compte.
type InboxEntry struct {
	ID      string `json:"id"`
	Account string `json:"account"`
	ReplyID string `json:"replyId"` // identifiant X de la réponse reçue (clé de dédoublonnage)
	// contexte : le post d'origine, copié à la réception
	PostID      string    `json:"postId"`      // post du studio
	PostTweetID string    `json:"postTweetId"` // identifiant X du post d'origine
	PostText    string    `json:"postText"`
	Author      string    `json:"author"`
	AuthorName  string    `json:"authorName,omitempty"`
	Followers   int       `json:"followers,omitempty"` // 0 = inconnu
	Text        string    `json:"text"`
	CreatedAt   string    `json:"createdAt,omitempty"`
	Status      string    `json:"status"`
	DraftPostID string    `json:"draftPostId,omitempty"` // brouillon de réponse, sur demande
	FetchedAt   time.Time `json:"fetchedAt"`
	UpdatedAt   time.Time `json:"updatedAt"`
}

// InboxState : suivi des lectures d'un compte (clé : nom du compte).
type InboxState struct {
	LastAt time.Time            `json:"lastAt,omitzero"`
	Day    string               `json:"day,omitempty"`  // jour (fuseau du compte) du compteur
	Read   int                  `json:"read,omitempty"` // lectures faites ce jour-là
	PostAt map[string]time.Time `json:"postAt,omitempty"`
}

// InboxResult : bilan d'un passage pour un compte.
type InboxResult struct {
	Account string `json:"account"`
	Posts   int    `json:"posts"`            // posts relus
	New     int    `json:"new"`              // réponses nouvelles
	Read    int    `json:"read"`             // lectures comptées
	Capped  bool   `json:"capped,omitempty"` // plafond du jour atteint
	Error   string `json:"error,omitempty"`
}

// replyFetcher : capacité facultative d'un backend (agentx, xapi). Les autres
// backends (dryrun, manual, LinkedIn) ne la proposent pas.
type replyFetcher interface {
	Replies(ctx context.Context, postID string, n int) ([]Tweet, error)
}

func (b *agentxBackend) Replies(ctx context.Context, postID string, n int) ([]Tweet, error) {
	if !tweetIDRe.MatchString(postID) {
		return nil, fmt.Errorf("identifiant de post invalide : %q", postID)
	}
	// `agentx thread` : le post puis sa conversation
	var ts []Tweet
	if err := b.run(ctx, &ts, "thread", postID); err != nil {
		return nil, err
	}
	return ts, nil
}

func (b *xapiBackend) Replies(ctx context.Context, postID string, n int) ([]Tweet, error) {
	// recherche récente `conversation_id:<id>` : toutes les réponses au post
	var l xapiList
	q := url.QueryEscape("conversation_id:" + postID)
	err := b.do(ctx, "GET", fmt.Sprintf("/tweets/search/recent?query=%s&max_results=%d&%s", q, clampXAPI(n), xapiFields), nil, &l)
	return l.tweets(), err
}

func normHandle(h string) string {
	return strings.ToLower(strings.TrimPrefix(strings.TrimSpace(h), "@"))
}

// SetInboxSettings règle la boîte de réception d'un compte X.
func (s *Studio) SetInboxSettings(account string, in InboxSettings) (*Account, error) {
	if in.EveryMinutes != 0 && in.EveryMinutes < inboxMinEvery {
		return nil, fmt.Errorf("fréquence minimale : %d minutes", inboxMinEvery)
	}
	if in.DailyCap != 0 && (in.DailyCap < inboxMinCap || in.DailyCap > inboxMaxCap) {
		return nil, fmt.Errorf("plafond de lectures par jour : entre %d et %d", inboxMinCap, inboxMaxCap)
	}
	if in.WindowDays < 0 || in.WindowDays > inboxMaxWindow {
		return nil, fmt.Errorf("fenêtre de suivi : 1 à %d jours", inboxMaxWindow)
	}
	var out *Account
	err := s.store.Update(func(d *Data) error {
		a := d.Account(account)
		if a == nil {
			return fmt.Errorf("compte %q inconnu", account)
		}
		if isLinkedIn(a) {
			return errors.New("la boîte de réception ne concerne que les comptes X")
		}
		a.Inbox = in
		out = a
		return nil
	})
	return out, err
}

type inboxPostJob struct {
	post   Post
	n      int
	ran    bool
	charge int
	tweets []Tweet
	err    error
}

type inboxAccountPlan struct {
	account      Account
	day          string
	batchReserve int
	posts        []inboxPostJob
	rf           replyFetcher
	skip         bool
	failed       atomic.Bool
	result       InboxResult
}

type inboxFetchJob struct {
	planIdx int
	postIdx int
}

// SyncInbox récupère les réponses reçues sur les posts publiés des comptes X
// dont la boîte est activée. account vide = tous ; force ignore la fréquence
// (jamais le plafond). Appelée par TickAI et jamais par TickPublish.
//
// Le passage se déroule en trois phases :
//  1. une transaction Store.Update unique marque les brouillons publiés comme
//     répondus, date les comptes dus et réserve en lot leur budget de lectures ;
//  2. hors verrou Store, un pool borné de workers lit les réponses en parallèle ;
//  3. une transaction Store.Update unique enregistre les réponses, met à jour
//     PostAt, rend le budget non consommé, journalise et purge les anciennes.
func (s *Studio) SyncInbox(ctx context.Context, account string, force bool) []InboxResult {
	now := s.now()
	nowUTC := now.UTC()

	// Phase 1 : pré-traitement et réservation atomique du budget en lot.
	var plans []*inboxAccountPlan
	_ = s.store.Update(func(d *Data) error {
		for _, a := range d.Accounts {
			if account != "" && !strings.EqualFold(a.Name, account) {
				continue
			}
			if isLinkedIn(a) || !a.Inbox.Enabled {
				continue
			}
			markInboxAnsweredData(d, a.Name, nowUTC)

			st := d.InboxState[a.Name]
			if st != nil && !force && !st.LastAt.IsZero() && now.Sub(st.LastAt) < a.Inbox.every() {
				continue
			}

			day := now.In(location(a)).Format("2006-01-02")
			limit := a.Inbox.cap()
			// le passage est daté AVANT toute lecture : un échec ne relance pas en boucle
			x := d.inboxState(a.Name)
			x.LastAt = nowUTC
			if x.Day != day {
				x.Day, x.Read = day, 0
			}

			plan := &inboxAccountPlan{
				account: *a,
				day:     day,
				result:  InboxResult{Account: a.Name},
			}

			// posts à suivre : publiés dans la fenêtre, les moins récemment relus d'abord
			var posts []*Post
			for _, p := range d.Posts {
				if p.Account != a.Name || p.Status != StatusPublished || p.TweetID == "" || strings.HasPrefix(p.TweetID, "dry-") || p.PublishedAt == nil {
					continue
				}
				if now.Sub(*p.PublishedAt) > a.Inbox.window() {
					continue
				}
				posts = append(posts, p)
			}
			last := x.PostAt
			sort.SliceStable(posts, func(i, j int) bool {
				li, lj := last[posts[i].ID], last[posts[j].ID]
				if !li.Equal(lj) {
					return li.Before(lj)
				}
				return posts[i].PublishedAt.After(*posts[j].PublishedAt)
			})
			if len(posts) > inboxPostsPerPass {
				posts = posts[:inboxPostsPerPass]
			}

			if len(posts) > 0 {
				// réservation atomique du budget AVANT l'appel : deux passages
				// concurrents ne peuvent pas lire deux fois le même reste.
				remaining := limit - x.Read
				if remaining < inboxMinCap {
					plan.result.Capped = true
				} else {
					m := len(posts)
					if maxPosts := remaining / inboxMinCap; maxPosts < m {
						m = maxPosts
					}
					batchReserve := m * inboxMaxPage
					if remaining < batchReserve {
						batchReserve = remaining
					}
					x.Read += batchReserve
					plan.batchReserve = batchReserve
					base, rem := batchReserve/m, batchReserve%m
					plan.posts = make([]inboxPostJob, m)
					for i := 0; i < m; i++ {
						n := base
						if i < rem {
							n++
						}
						plan.posts[i] = inboxPostJob{post: *posts[i], n: n}
					}
				}
			}

			plans = append(plans, plan)
		}
		if len(plans) == 0 {
			pruneInboxData(d, now)
		}
		return nil
	})
	if len(plans) == 0 {
		return nil
	}

	// Phase 2 : résolution des backends et lectures concurrentes bornées (hors verrou Store).
	maxPosts := 0
	for _, plan := range plans {
		be, err := s.backendFor(&plan.account)
		if err != nil {
			plan.result.Error = err.Error()
			plan.skip = true
			continue
		}
		rf, ok := be.(replyFetcher)
		if !ok {
			plan.result.Error = fmt.Sprintf("le backend %s ne permet pas de lire les réponses reçues", be.Name())
			plan.skip = true
			continue
		}
		plan.rf = rf
		if len(plan.posts) > maxPosts {
			maxPosts = len(plan.posts)
		}
	}

	var jobs []inboxFetchJob
	for postIdx := 0; postIdx < maxPosts; postIdx++ {
		for planIdx, plan := range plans {
			if plan.skip || postIdx >= len(plan.posts) {
				continue
			}
			jobs = append(jobs, inboxFetchJob{planIdx: planIdx, postIdx: postIdx})
		}
	}

	if len(jobs) > 0 {
		workers := inboxMaxWorkers
		if len(jobs) < workers {
			workers = len(jobs)
		}
		jobCh := make(chan inboxFetchJob, len(jobs))
		for _, job := range jobs {
			jobCh <- job
		}
		close(jobCh)

		var wg sync.WaitGroup
		for range workers {
			wg.Add(1)
			go func() {
				defer wg.Done()
				for job := range jobCh {
					plan := plans[job.planIdx]
					if plan.failed.Load() || ctx.Err() != nil {
						continue
					}
					pj := &plan.posts[job.postIdx]
					ts, err := plan.rf.Replies(ctx, pj.post.TweetID, pj.n)
					// agentx ne sait pas limiter la page : on ne garde (et ne compte) que n
					if len(ts) > pj.n {
						ts = ts[:pj.n]
					}
					// chaque appel coûte au moins une lecture, même vide ou en échec :
					// un backend en panne ne vide pas le plafond d'un coup, il l'use.
					charge := len(ts)
					if charge < 1 {
						charge = 1
					}
					pj.ran = true
					pj.charge = charge
					pj.tweets = ts
					pj.err = err
					if err != nil {
						plan.failed.Store(true)
					}
				}
			}()
		}
		wg.Wait()
	}

	// Phase 3 : validation unique, remboursement du budget non consommé, journal et purge.
	_ = s.store.Update(func(d *Data) error {
		for _, plan := range plans {
			x := d.inboxState(plan.account.Name)
			totalCharged := 0
			added := 0
			me := normHandle(plan.account.Handle)
			for i := range plan.posts {
				pj := &plan.posts[i]
				if !pj.ran {
					continue
				}
				plan.result.Posts++
				plan.result.Read += pj.charge
				totalCharged += pj.charge
				if pj.err != nil && plan.result.Error == "" {
					plan.result.Error = pj.err.Error()
				}
				if x.PostAt == nil {
					x.PostAt = map[string]time.Time{}
				}
				x.PostAt[pj.post.ID] = nowUTC
				if pj.err == nil {
					added += d.addInbox(&plan.account, &pj.post, pj.tweets, me, nowUTC)
				}
			}
			if x.Day == plan.day && plan.batchReserve > totalCharged {
				x.Read -= plan.batchReserve - totalCharged // rend la part réservée non consommée
				if x.Read < 0 {
					x.Read = 0
				}
			}
			plan.result.New = added
			if added > 0 {
				d.AddLog("info", "boîte de réception @%s : %d nouvelle(s) réponse(s)", plan.account.Handle, added)
			}
		}
		pruneInboxData(d, now)
		return nil
	})

	res := make([]InboxResult, len(plans))
	for i, plan := range plans {
		res[i] = plan.result
	}
	return res
}

func (d *Data) inboxState(name string) *InboxState {
	if d.InboxState == nil {
		d.InboxState = map[string]*InboxState{}
	}
	x := d.InboxState[name]
	if x == nil {
		x = &InboxState{}
		d.InboxState[name] = x
	}
	return x
}

// addInbox ajoute les réponses pas encore connues (jamais de doublon, même
// ignorées ou traitées) ; les propres réponses du compte et le post lui-même
// sont écartés.
func (d *Data) addInbox(a *Account, p *Post, ts []Tweet, me string, now time.Time) int {
	known := map[string]bool{}
	for _, e := range d.Inbox {
		if e.Account == a.Name {
			known[e.ReplyID] = true
		}
	}
	n := 0
	for _, t := range ts {
		if t.ID == "" || t.ID == p.TweetID || known[t.ID] || strings.TrimSpace(t.Text) == "" {
			continue
		}
		if me != "" && normHandle(t.Author.ScreenName) == me {
			continue
		}
		known[t.ID] = true
		d.Inbox = append(d.Inbox, &InboxEntry{ID: newID("ib"), Account: a.Name, ReplyID: t.ID, PostID: p.ID, PostTweetID: p.TweetID,
			PostText: p.Text, Author: t.Author.ScreenName, AuthorName: t.Author.Name, Followers: t.Author.Followers,
			Text: t.Text, CreatedAt: t.CreatedAt, Status: InboxTodo, FetchedAt: now, UpdatedAt: now})
		n++
	}
	return n
}

// markInboxAnsweredData : une réponse dont le brouillon a été publié (par l'action
// habituelle de l'utilisateur) passe à « Répondu ».
func markInboxAnsweredData(d *Data, account string, now time.Time) {
	for _, e := range d.Inbox {
		if e.Account != account || e.Status != InboxTodo || e.DraftPostID == "" {
			continue
		}
		if p := d.Post(e.DraftPostID); p != nil && p.Status == StatusPublished {
			e.Status, e.UpdatedAt = InboxAnswered, now
		}
	}
}

// pruneInboxData purge les réponses traitées anciennes et borne la liste.
func pruneInboxData(d *Data, now time.Time) {
	if len(d.Inbox) == 0 {
		return
	}
	cut := now.Add(-inboxKeepDays * 24 * time.Hour)
	kept := d.Inbox[:0]
	for _, e := range d.Inbox {
		if e.Status != InboxTodo && e.UpdatedAt.Before(cut) {
			continue
		}
		kept = append(kept, e)
	}
	if len(kept) > inboxMax {
		kept = kept[len(kept)-inboxMax:]
	}
	d.Inbox = kept
}

// SetInboxStatus : « À traiter », « Répondu » ou « Ignoré », par décision de l'utilisateur.
func (s *Studio) SetInboxStatus(id, status string) (*InboxEntry, error) {
	switch status {
	case InboxTodo, InboxAnswered, InboxIgnored:
	default:
		return nil, fmt.Errorf("statut %q inconnu : %s, %s ou %s", status, InboxTodo, InboxAnswered, InboxIgnored)
	}
	var out *InboxEntry
	err := s.store.Update(func(d *Data) error {
		e := d.inboxEntry(id)
		if e == nil {
			return fmt.Errorf("réponse %q inconnue", id)
		}
		e.Status, e.UpdatedAt = status, s.now().UTC()
		c := *e
		out = &c
		return nil
	})
	return out, err
}

func (d *Data) inboxEntry(id string) *InboxEntry {
	for _, e := range d.Inbox {
		if e.ID == id {
			return e
		}
	}
	return nil
}

// DraftInboxReply rédige, sur demande seulement, un brouillon de réponse. Le
// brouillon est un post ordinaire au statut « brouillon » : il ne part que par
// la validation habituelle de l'utilisateur. Un brouillon déjà créé est rendu
// tel quel, sans nouvel appel IA.
func (s *Studio) DraftInboxReply(ctx context.Context, id string) (*Post, error) {
	d := s.store.Snapshot()
	e := d.inboxEntry(id)
	if e == nil {
		return nil, fmt.Errorf("réponse %q inconnue", id)
	}
	a := d.Account(e.Account)
	if a == nil || isLinkedIn(a) {
		return nil, errXOnly
	}
	if e.DraftPostID != "" {
		if p := d.Post(e.DraftPostID); p != nil && p.Status != StatusRejected {
			return p, nil
		}
	}
	t := Tweet{ID: e.ReplyID, Text: fmt.Sprintf("(réponse à votre post : « %s »)\n%s", e.PostText, e.Text)}
	t.Author.ScreenName = e.Author
	o, err := DraftReply(ctx, s.aiFor(a), a, d, &t, false)
	if err != nil {
		return nil, err
	}
	p := s.newPost(a, "reply", o.Text, o.Rationale)
	p.TargetText, p.AIText, p.ReplyTo = e.Text, p.Text, e.ReplyID
	err = s.store.Update(func(d *Data) error {
		x := d.inboxEntry(id)
		if x == nil {
			return fmt.Errorf("réponse %q inconnue", id)
		}
		if x.DraftPostID != "" {
			if q := d.Post(x.DraftPostID); q != nil && q.Status != StatusRejected {
				p = q // un autre appel a déjà créé le brouillon
				return nil
			}
		}
		d.Posts = append(d.Posts, p)
		x.DraftPostID, x.UpdatedAt = p.ID, s.now().UTC()
		return nil
	})
	return p, err
}

// inboxView : les réponses d'un compte (ou de tous), les plus récentes d'abord.
func inboxView(d *Data, max int) []*InboxEntry {
	out := append([]*InboxEntry(nil), d.Inbox...)
	sort.SliceStable(out, func(i, j int) bool { return out[i].FetchedAt.After(out[j].FetchedAt) })
	if len(out) > max {
		out = out[:max]
	}
	return out
}

// InboxAccountStatus : réglages effectifs et lectures du jour d'un compte.
type InboxAccountStatus struct {
	Account string     `json:"account"`
	Enabled bool       `json:"enabled"`
	Every   int        `json:"everyMinutes"`
	Cap     int        `json:"dailyCap"`
	Window  int        `json:"windowDays"`
	Read    int        `json:"readToday"`
	LastAt  *time.Time `json:"lastAt,omitempty"`
}

func inboxStatus(d *Data, now time.Time) []InboxAccountStatus {
	out := []InboxAccountStatus{}
	for _, a := range d.Accounts {
		if isLinkedIn(a) {
			continue
		}
		x := InboxAccountStatus{Account: a.Name, Enabled: a.Inbox.Enabled, Every: int(a.Inbox.every() / time.Minute),
			Cap: a.Inbox.cap(), Window: int(a.Inbox.window() / (24 * time.Hour))}
		if st := d.InboxState[a.Name]; st != nil {
			if st.Day == now.In(location(a)).Format("2006-01-02") {
				x.Read = st.Read
			}
			if !st.LastAt.IsZero() {
				t := st.LastAt
				x.LastAt = &t
			}
		}
		out = append(out, x)
	}
	return out
}
