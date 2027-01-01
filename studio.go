package main

// Le studio : brouillons -> validation humaine -> planification -> publication,
// plus la veille (comptes suivis, recherches, signets) et son tri par Claude.

import (
	"context"
	"errors"
	"fmt"
	"maps"
	neturl "net/url"
	"regexp"
	"slices"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"
)

type Studio struct {
	store      *Store
	ai         func(s Settings) AI
	backendFor func(a *Account) (XBackend, error)
	now        func() time.Time
	// liCfg : l'app LinkedIn (environnement ; adresses de test dans les tests)
	liCfg func() liConfig
	// logf écrit dans le journal du processus (sortie d'erreur), pour ce qui
	// ne peut pas aller dans le journal de data.json
	logf func(format string, args ...any)
	// every : intervalle du planificateur (renseigné par runSchedulerLoops),
	// pour savoir quand un passage est trop ancien
	every time.Duration
	// loopSt : état des boucles du planificateur (loops.go)
	loopSt loopState
	// aiCallTimeout : délai d'un appel IA du planificateur (0 = défaut)
	aiCallTimeout time.Duration
	// changelogDir : dossier autorisé pour les changelogs locaux, posé par
	// SetChangelogDir au démarrage (vide = fichiers locaux désactivés)
	changelogDir string
	// saveDown : data.json refuse l'écriture (voir diskReady)
	saveDown atomic.Bool
	// loopSaveDown : scheduler.json refuse l'écriture (protégé par loopSt.mu)
	loopSaveDown bool
	// news : actualités rédigées dont la note reste à écrire (sources.go)
	news newsOwed
	// polling : une seule place, prise par le relevé de veille en cours
	polling chan struct{}
}

func NewStudio(store *Store) *Studio {
	s := &Studio{
		store: store,
		ai:    NewAI,
		now:   time.Now,
		liCfg: liConfigFromEnv,
		logf:  stderrLogf,

		polling: make(chan struct{}, 1),
	}
	// le backend LinkedIn lit ses jetons dans le dossier de données de CE studio
	s.backendFor = func(a *Account) (XBackend, error) {
		if isLinkedIn(a) && a.Backend == "linkedin" {
			return s.newLinkedInBackend(a), nil
		}
		return BackendFor(a)
	}
	return s
}

// aiSettings renvoie les réglages d'IA, fournisseur détecté si non choisi.
func (s *Studio) aiSettings() Settings {
	var st Settings
	s.store.View(func(d *Data) { st = d.Settings })
	if st.AIProvider == "" {
		st.AIProvider = DefaultProvider()
	}
	return st
}

func location(a *Account) *time.Location {
	if a.Timezone != "" {
		if loc, err := time.LoadLocation(a.Timezone); err == nil {
			return loc
		}
	}
	return time.Local
}

var slotRe = regexp.MustCompile(`^([01]\d|2[0-3]):[0-5]\d$`)

// ---------------------------------------------------------------- comptes

func (s *Studio) SaveAccount(a *Account) error {
	a.Name = strings.TrimSpace(a.Name)
	if a.Name == "" {
		return errors.New("le compte doit avoir un nom (--name)")
	}
	a.Handle = strings.TrimPrefix(strings.TrimSpace(a.Handle), "@")
	a.AgentxAccount = strings.TrimSpace(a.AgentxAccount)
	if a.AgentxAccount != "" && !agentxNameRe.MatchString(a.AgentxAccount) {
		return fmt.Errorf("nom de session agentx %q invalide (--agentx-account : lettres, chiffres, - et _, commence par une lettre ou un chiffre)", a.AgentxAccount)
	}
	switch a.Platform {
	case "", PlatformX:
		a.Platform = ""
	case PlatformLinkedIn:
	default:
		return fmt.Errorf("plateforme %q inconnue : x ou linkedin", a.Platform)
	}
	a.Line = strings.TrimSpace(a.Line)
	if isLinkedIn(a) {
		if a.Line == "" {
			return fmt.Errorf("un compte LinkedIn doit avoir une ligne éditoriale (--line %s)", strings.Join(linkedinLines, "|"))
		}
		if !validLinkedInLine(a.Line) {
			return fmt.Errorf("ligne %q inconnue : %s", a.Line, strings.Join(linkedinLines, ", "))
		}
		switch a.Backend {
		case "":
			a.Backend = "dryrun"
		case "manual", "dryrun", "linkedin":
		default:
			return fmt.Errorf("backend %q inconnu pour LinkedIn : linkedin, manual ou dryrun", a.Backend)
		}
		if a.WeeklyCap < 0 {
			return errors.New("le plafond hebdomadaire ne peut pas être négatif")
		}
		a.Premium = false // la limite LinkedIn ne dépend pas de X Premium
	} else {
		if a.Line != "" {
			return errors.New("--line n'existe que pour un compte LinkedIn (--platform linkedin)")
		}
		switch a.Backend {
		case "":
			a.Backend = "dryrun"
		case "agentx", "xapi", "dryrun":
		case "manual", "linkedin":
			return fmt.Errorf("le backend %q est réservé aux comptes LinkedIn", a.Backend)
		default:
			return fmt.Errorf("backend %q inconnu : agentx, xapi ou dryrun", a.Backend)
		}
		a.WeeklyCap, a.AuthorURN = 0, ""
	}
	a.XAPITokenEnv = strings.TrimSpace(a.XAPITokenEnv)
	if err := validateXAPITokenEnv(a.XAPITokenEnv); err != nil {
		return err
	}
	if a.Timezone != "" {
		if _, err := time.LoadLocation(a.Timezone); err != nil {
			return fmt.Errorf("fuseau horaire %q inconnu", a.Timezone)
		}
	}
	for _, sl := range a.Slots {
		if !slotRe.MatchString(sl) {
			return fmt.Errorf("créneau %q invalide (format HH:MM)", sl)
		}
	}
	sort.Strings(a.Slots)
	if a.DailyLimit == 0 && !isLinkedIn(a) {
		a.DailyLimit = 6 // pas de cadence imposée sur LinkedIn : Allan règle son plafond
	}
	if err := normalizeTuning(a); err != nil {
		return err
	}
	return s.store.Update(func(d *Data) error {
		old := d.Account(a.Name)
		var saved, savedModel string
		if old != nil {
			saved, savedModel = old.Sources.Changelog, old.AIModel
		}
		if err := normalizeSources(&a.Sources, saved, s.changelogDir); err != nil {
			return err
		}
		if err := normalizeModel(&a.AIModel, savedModel); err != nil {
			return err
		}
		if old != nil {
			if a.Watch == nil {
				a.Watch = old.Watch
			}
			// l'auteur LinkedIn vient de la connexion OAuth, jamais d'un formulaire
			if isLinkedIn(a) && isLinkedIn(old) {
				a.AuthorURN = old.AuthorURN
			} else if isLinkedIn(a) {
				a.AuthorURN = ""
			}
			// la pause se règle par SetPaused, jamais par le formulaire du compte
			a.Paused, a.PausedAt = old.Paused, old.PausedAt
			a.Inbox = old.Inbox // réglée par SetInboxSettings, jamais par le formulaire
			*old = *a
			return nil
		}
		a.AuthorURN = "" // posé uniquement par la connexion OAuth
		a.Paused, a.PausedAt = false, nil
		d.Accounts = append(d.Accounts, a)
		return nil
	})
}

func (s *Studio) AddWatch(account, kind, value string, every int) (*WatchTarget, error) {
	if kind != "user" && kind != "search" {
		return nil, errors.New("type de veille : user ou search")
	}
	value = strings.TrimSpace(value)
	if kind == "user" {
		value = strings.TrimPrefix(value, "@")
	}
	if value == "" {
		return nil, errors.New("valeur de veille vide")
	}
	if strings.ContainsRune(value, '\x00') {
		return nil, errors.New("valeur de veille invalide")
	}
	if kind == "user" && !xHandleRe.MatchString(value) {
		return nil, fmt.Errorf("nom d'utilisateur X %q invalide (1 à 15 lettres, chiffres ou _)", value)
	}
	if every <= 0 {
		every = 60
	}
	w := &WatchTarget{ID: newID("w"), Kind: kind, Value: value, IntervalMin: every}
	err := s.store.Update(func(d *Data) error {
		a := d.Account(account)
		if a == nil {
			return fmt.Errorf("compte %q inconnu", account)
		}
		a.Watch = append(a.Watch, *w)
		return nil
	})
	return w, err
}

func (s *Studio) RemoveWatch(id string) error {
	return s.store.Update(func(d *Data) error {
		for _, a := range d.Accounts {
			for i, w := range a.Watch {
				if w.ID == id {
					a.Watch = append(a.Watch[:i], a.Watch[i+1:]...)
					return nil
				}
			}
		}
		return fmt.Errorf("veille %q inconnue", id)
	})
}

type CheckResult struct {
	Account  string   `json:"account"`
	Backend  string   `json:"backend"`
	OK       bool     `json:"ok"`
	Profile  *Profile `json:"profile,omitempty"`
	Expected string   `json:"expectedHandle,omitempty"`
	Problem  string   `json:"problem,omitempty"`
}

// CheckAccount vérifie que le backend répond et qu'il est connecté au BON
// compte X : publier depuis les cookies d'un autre compte serait grave.
func (s *Studio) CheckAccount(ctx context.Context, name string) (*CheckResult, error) {
	a, _, err := s.accountAndData(name)
	if err != nil {
		return nil, err
	}
	r := &CheckResult{Account: a.Name, Backend: a.Backend, Expected: a.Handle}
	be, err := s.backendFor(a)
	if err != nil {
		r.Problem = err.Error()
		return r, nil
	}
	p, err := be.Me(ctx)
	if err != nil {
		r.Problem = err.Error()
		return r, nil
	}
	r.Profile = p
	switch {
	case a.Backend == "dryrun" || a.Backend == "manual":
		r.OK = true
	case a.Backend == "linkedin":
		if r.OK = p.ID != ""; !r.OK {
			r.Problem = "LinkedIn n'a pas renvoyé de membre connecté"
		}
	case p.ScreenName == "":
		r.Problem = "le backend n'a pas renvoyé de compte connecté"
	case a.Handle != "" && !strings.EqualFold(p.ScreenName, a.Handle):
		r.Problem = fmt.Sprintf("connecté en tant que @%s alors que le compte attend @%s : vérifiez --agentx-account ou --handle", p.ScreenName, a.Handle)
	default:
		r.OK = true
	}
	return r, nil
}

// ---------------------------------------------------------------- garde-fous

func containsWord(text, word string) bool {
	word = strings.TrimSpace(word)
	if word == "" {
		return false
	}
	re, err := regexp.Compile(`(?i)(^|[^\pL\pN_])@?` + regexp.QuoteMeta(word) + `($|[^\pL\pN_])`)
	if err != nil {
		return strings.Contains(strings.ToLower(text), strings.ToLower(word))
	}
	return re.MatchString(text)
}

// Guard vérifie un texte avant validation ET juste avant publication.
func Guard(d *Data, a *Account, text string) error {
	t := strings.TrimSpace(text)
	if t == "" {
		return errors.New("texte vide")
	}
	if ph := Placeholders(t); len(ph) > 0 {
		return fmt.Errorf("le texte contient encore %d repère(s) à compléter (%s) : remplacez-les par du vécu réel", len(ph), ph[0])
	}
	if isLinkedIn(a) && !validLinkedInLine(a.Line) {
		return errors.New("un post LinkedIn doit porter une ligne éditoriale (perso, kinflux ou allan-drdrt)")
	}
	if n := utf8.RuneCountInString(t); n > maxLen(a) {
		return fmt.Errorf("%d caractères, maximum %d pour ce compte", n, maxLen(a))
	}
	for _, c := range d.Settings.Competitors {
		if containsWord(t, c) {
			return fmt.Errorf("le texte nomme un concurrent (%s)", c)
		}
	}
	for _, p := range d.Settings.BannedPhrases {
		if p != "" && strings.Contains(strings.ToLower(t), strings.ToLower(p)) {
			return fmt.Errorf("le texte contient une expression interdite (%s)", p)
		}
	}
	for _, p := range d.RecentPublished(a.Name, 50) {
		if strings.EqualFold(strings.TrimSpace(p.Text), t) {
			return errors.New("texte identique à un post déjà publié")
		}
	}
	return nil
}

// ---------------------------------------------------------------- brouillons

func (s *Studio) newPost(a *Account, kind, text, rationale string) *Post {
	now := s.now().UTC()
	p := &Post{ID: newID("p"), Account: a.Name, Kind: kind, Text: strings.TrimSpace(text), Rationale: rationale,
		Status: StatusDraft, CreatedAt: now, UpdatedAt: now}
	if isLinkedIn(a) {
		p.Line = a.Line // l'historique garde l'étiquette même si le compte change
	}
	return p
}

func (s *Studio) accountAndData(name string) (*Account, *Data, error) {
	d := s.store.Snapshot()
	a := d.Account(name)
	if a == nil {
		return nil, nil, fmt.Errorf("compte %q inconnu", name)
	}
	return a, d, nil
}

var errXOnly = errors.New("fonction réservée aux comptes X : LinkedIn n'a ni veille ni signets")

var errLinkedInReply = errors.New("LinkedIn : pas de réponse ni de citation par lien ; collez le texte avec reply-draft (brouillon à poster à la main)")

// AddDraft enregistre un brouillon écrit à la main (ou par un agent externe).
func (s *Studio) AddDraft(account, text, replyTo, quoteOf, media string) (*Post, error) {
	replyTo, quoteOf = strings.TrimSpace(replyTo), strings.TrimSpace(quoteOf)
	kind := "post"
	if replyTo != "" {
		kind = "reply"
	} else if quoteOf != "" {
		kind = "quote"
	}
	a, _, err := s.accountAndData(account)
	if err != nil {
		return nil, err
	}
	if isLinkedIn(a) && kind != "post" {
		return nil, errLinkedInReply
	}
	targetID, quotedID := parseTweetID(replyTo), parseTweetID(quoteOf)
	// une cible illisible ne doit pas devenir un post ordinaire
	if replyTo != "" && targetID == "" {
		return nil, fmt.Errorf("identifiant de post cible invalide : %q", replyTo)
	}
	if quoteOf != "" && quotedID == "" {
		return nil, fmt.Errorf("identifiant de post cité invalide : %q", quoteOf)
	}
	p := s.newPost(a, kind, text, "")
	p.ReplyTo, p.QuoteOf, p.MediaPath = targetID, quotedID, media
	if media != "" && isLinkedIn(a) {
		if _, err := readLinkedInImage(media); err != nil {
			return nil, err
		}
	}
	if p.Text == "" && media == "" {
		return nil, errors.New("texte vide")
	}
	err = s.store.Update(func(d *Data) error {
		if d.Account(account) == nil {
			return fmt.Errorf("compte %q inconnu", account)
		}
		d.Posts = append(d.Posts, p)
		return nil
	})
	return p, err
}

// GenerateDrafts fait rédiger n brouillons par Claude, à partir d'un brief
// et/ou d'un contenu de veille.
func (s *Studio) GenerateDrafts(ctx context.Context, account, brief, itemID string, n int, postType string) ([]*Post, error) {
	a, d, err := s.accountAndData(account)
	if err != nil {
		return nil, err
	}
	var it *Item
	if itemID != "" {
		if it = d.Item(itemID); it == nil {
			return nil, fmt.Errorf("contenu %q inconnu", itemID)
		}
	}
	outs, err := GenerateDrafts(ctx, s.aiFor(a), a, d, DraftRequest{Brief: brief, Item: it, N: n, Type: postType, Now: s.now()})
	if err != nil {
		return nil, err
	}
	posts, err := s.buildDraftPosts(a, it, outs)
	if err != nil {
		return nil, err
	}
	return posts, s.store.Update(func(d *Data) error {
		d.Posts = append(d.Posts, posts...)
		if it != nil {
			if x := d.Item(it.ID); x != nil {
				x.Status = ItemDrafted
			}
		}
		return nil
	})
}

func (s *Studio) buildDraftPosts(a *Account, it *Item, outs []DraftOut) ([]*Post, error) {
	var posts []*Post
	for _, o := range outs {
		if strings.TrimSpace(o.Text) == "" {
			continue
		}
		p := s.newPost(a, "post", o.Text, o.Rationale)
		p.PostType, p.VisualBrief, p.AIText = o.Type, strings.TrimSpace(o.Visual), p.Text
		if it != nil {
			p.SourceItem = it.ID
		}
		posts = append(posts, p)
	}
	if len(posts) == 0 {
		return nil, errAIEmpty // le contenu reste tel quel
	}
	return posts, nil
}

// DraftReply récupère un post X et fait rédiger une réponse (ou une citation).
func (s *Studio) DraftReply(ctx context.Context, account, ref string, quote bool) (*Post, error) {
	a, d, err := s.accountAndData(account)
	if err != nil {
		return nil, err
	}
	if isLinkedIn(a) {
		return nil, errLinkedInReply
	}
	be, err := s.backendFor(a)
	if err != nil {
		return nil, err
	}
	id := parseTweetID(ref)
	if id == "" {
		return nil, fmt.Errorf("identifiant de post invalide : %q", ref)
	}
	t, err := be.Tweet(ctx, id)
	if err != nil {
		return nil, ownError{reworded{xReadError(err), err}}
	}
	if t.Text == "" {
		return nil, fmt.Errorf("impossible de lire le post %s", id)
	}
	o, err := DraftReply(ctx, s.aiFor(a), a, d, t, quote)
	if err != nil {
		return nil, err
	}
	kind := "reply"
	if quote {
		kind = "quote"
	}
	p := s.newPost(a, kind, o.Text, o.Rationale)
	p.TargetText, p.AIText = t.Text, p.Text
	if quote {
		p.QuoteOf = id
	} else {
		p.ReplyTo = id
	}
	return p, s.store.Update(func(d *Data) error { d.Posts = append(d.Posts, p); return nil })
}

func editable(p *Post) error {
	switch p.Status {
	case StatusDraft, StatusScheduled, StatusValidated, StatusFailed, StatusRejected, StatusManual:
		return nil
	}
	return fmt.Errorf("le post %s est %s : il ne peut plus être modifié", p.ID, p.Status)
}

// resetValidation : toute modification d'un post validé le renvoie en brouillon.
func resetValidation(p *Post) {
	p.Status = StatusDraft
	p.ScheduledAt, p.ValidatedAt, p.ValidatedBy, p.Error = nil, nil, "", ""
	p.TicsAcknowledged, p.Warnings = false, nil
	p.ValidationRequest = ""
}

// resetTicCheck : le contrôle anti-tics (LinkedIn) porte sur le texte courant ;
// toute modification du texte l'invalide. (Validate compare aussi l'empreinte,
// au cas où un texte changerait sans passer par ici.)
func resetTicCheck(p *Post) {
	p.TicCheckedHash, p.TicCheckedAt, p.Tics = "", nil, nil
}

// ErrStale : l'écriture repose sur une version du post qui n'est plus la courante.
var ErrStale = errors.New("le texte a changé entre-temps : rechargez le brouillon avant d'enregistrer")

// EditPost enregistre un texte. Un texte vide n'écrase jamais un brouillon non
// vide (voir EditPostOpts pour l'effacement explicite).
func (s *Studio) EditPost(id, text string) (*Post, error) {
	return s.EditPostOpts(id, text, EditOptions{})
}

// EditOptions : ExpectedVersion (nil = pas de contrôle) refuse l'écriture si le
// post a changé depuis la version lue par le client ; Clear autorise explicitement
// un texte vide.
type EditOptions struct {
	ExpectedVersion *int
	Clear           bool
}

func (s *Studio) EditPostOpts(id, text string, o EditOptions) (*Post, error) {
	var out *Post
	err := s.store.Update(func(d *Data) error {
		p := d.Post(id)
		if p == nil {
			return fmt.Errorf("post %q inconnu", id)
		}
		if err := editable(p); err != nil {
			return err
		}
		if o.ExpectedVersion != nil && *o.ExpectedVersion != p.Version {
			return ErrStale
		}
		text = strings.TrimSpace(text)
		if text == "" && strings.TrimSpace(p.Text) != "" && !o.Clear {
			return errors.New("texte vide refusé : il écraserait le brouillon (utilisez l'effacement explicite si c'est voulu)")
		}
		if text == p.Text {
			out = p // rien n'a changé : pas de version, pas d'historique
			return nil
		}
		p.History = append(p.History, Revision{Text: p.Text, At: s.now().UTC()})
		p.Text = text
		p.Version++
		recordCorrection(d, p, s.now().UTC())
		resetValidation(p)
		resetTicCheck(p)
		if handOnly(d.Account(p.Account), p) {
			handWarnings(d, p)
		}
		if p.Kind == kindRedditReply {
			refreshRedditWarnings(d, p.Account)
		}
		p.UpdatedAt = s.now().UTC()
		out = p
		return nil
	})
	return out, err
}

// RestorePost recrée le texte d'une ancienne version (index dans History) comme
// NOUVELLE version : l'historique n'est jamais réécrit, seulement prolongé.
func (s *Studio) RestorePost(id string, index int) (*Post, error) {
	var out *Post
	err := s.store.Update(func(d *Data) error {
		p := d.Post(id)
		if p == nil {
			return fmt.Errorf("post %q inconnu", id)
		}
		if err := editable(p); err != nil {
			return err
		}
		if index < 0 || index >= len(p.History) {
			return errors.New("version inconnue")
		}
		old := p.History[index]
		if strings.TrimSpace(old.Text) == "" {
			return errors.New("cette version est vide : rien à restaurer")
		}
		now := s.now().UTC()
		p.History = append(p.History, Revision{Text: p.Text, Feedback: fmt.Sprintf("restauration de la version du %s", old.At.Format("02/01 15:04")), At: now})
		p.Text = old.Text
		p.Version++
		resetValidation(p)
		resetTicCheck(p)
		if handOnly(d.Account(p.Account), p) {
			handWarnings(d, p)
		}
		if p.Kind == kindRedditReply {
			refreshRedditWarnings(d, p.Account)
		}
		p.UpdatedAt = now
		out = p
		return nil
	})
	return out, err
}

// SetMedia associe (ou retire, avec un chemin vide) l'image d'un post. Sur
// LinkedIn le fichier est vérifié à l'enregistrement : JPG, PNG ou GIF, 10 Mo
// au plus, moins de 36 152 320 pixels. Le texte alternatif est gardé.
func (s *Studio) SetMedia(id, path string) (*Post, error) {
	var out *Post
	var old string
	err := s.store.Update(func(d *Data) error {
		p := d.Post(id)
		if p == nil {
			return fmt.Errorf("post %q inconnu", id)
		}
		if err := editable(p); err != nil {
			return err
		}
		if handOnly(d.Account(p.Account), p) {
			return errors.New("une réponse ou un commentaire LinkedIn n'a pas de visuel")
		}
		if path != "" && isLinkedIn(d.Account(p.Account)) {
			if _, err := readLinkedInImage(path); err != nil {
				return err
			}
		}
		old = p.MediaFile
		p.MediaPath = path
		p.MediaFile = "" // un chemin (ancien mode) ou le retrait remplace l'image déposée
		if path == "" {
			p.MediaAlt = ""
		}
		resetValidation(p)
		out = p
		return nil
	})
	if err == nil {
		s.dropMediaFile(old)
	}
	return out, err
}

const maxMediaAlt = 4086 // limite LinkedIn du texte alternatif ; 120 caractères recommandés

// SetMediaAlt règle le texte alternatif du visuel (LinkedIn).
func (s *Studio) SetMediaAlt(id, alt string) (*Post, error) {
	alt = strings.Join(strings.Fields(alt), " ")
	if utf8.RuneCountInString(alt) > maxMediaAlt {
		return nil, fmt.Errorf("texte alternatif trop long (%d caractères au plus)", maxMediaAlt)
	}
	var out *Post
	err := s.store.Update(func(d *Data) error {
		p := d.Post(id)
		if p == nil {
			return fmt.Errorf("post %q inconnu", id)
		}
		if !isLinkedIn(d.Account(p.Account)) {
			return errNotLinkedIn
		}
		if err := editable(p); err != nil {
			return err
		}
		if handOnly(d.Account(p.Account), p) {
			return errors.New("une réponse ou un commentaire LinkedIn n'a pas de visuel")
		}
		if alt != "" && !hasMedia(p) {
			return errors.New("ce post n'a pas d'image : ajoutez le visuel avant son texte alternatif")
		}
		p.MediaAlt = alt
		resetValidation(p)
		out = p
		return nil
	})
	return out, err
}

// RewritePost fait réécrire un brouillon et garde le retour comme leçon.
func (s *Studio) RewritePost(ctx context.Context, id, feedback string) (*Post, error) {
	d := s.store.Snapshot()
	p := d.Post(id)
	if p == nil {
		return nil, fmt.Errorf("post %q inconnu", id)
	}
	if err := editable(p); err != nil {
		return nil, err
	}
	a := d.Account(p.Account)
	if a == nil {
		return nil, fmt.Errorf("compte %q inconnu", p.Account)
	}
	baseVersion := p.Version
	o, err := Rewrite(ctx, s.aiFor(a), a, d, p, feedback)
	if err != nil {
		return nil, err
	}
	var out *Post
	err = s.store.Update(func(d *Data) error {
		p := d.Post(id)
		if p == nil {
			return fmt.Errorf("post %q inconnu", id)
		}
		if p.Version != baseVersion {
			return ErrStale // une correction plus récente a eu lieu pendant l'appel IA : on ne l'écrase pas
		}
		if err := editable(p); err != nil {
			return err
		}
		if err := redditRewriteGuard(d, p, o.Text); err != nil {
			return err // une réécriture ne contourne pas les garde-fous Reddit
		}
		p.History = append(p.History, Revision{Text: p.Text, Feedback: feedback, At: s.now().UTC()})
		p.Version++
		p.Text, p.Rationale = strings.TrimSpace(o.Text), o.Rationale
		p.AIText = p.Text
		resetValidation(p)
		resetTicCheck(p)
		if handOnly(d.Account(p.Account), p) {
			handWarnings(d, p)
		}
		if p.Kind == kindRedditReply {
			refreshRedditWarnings(d, p.Account)
		}
		p.UpdatedAt = s.now().UTC()
		d.Learnings = append(d.Learnings, Learning{ID: newID("l"), Account: p.Account, Text: feedback, Source: FeedbackRewrite, PostID: p.ID, CreatedAt: s.now().UTC()})
		out = p
		return nil
	})
	return out, err
}

func (s *Studio) Reject(id, reason string) (*Post, error) {
	var out *Post
	err := s.store.Update(func(d *Data) error {
		p := d.Post(id)
		if p == nil {
			return fmt.Errorf("post %q inconnu", id)
		}
		if err := editable(p); err != nil {
			return err
		}
		resetValidation(p)
		p.Status = StatusRejected
		p.Error = reason
		p.UpdatedAt = s.now().UTC()
		if p.Kind == kindRedditReply {
			refreshRedditWarnings(d, p.Account) // la mention réservée par ce brouillon est libérée
		}
		if strings.TrimSpace(reason) != "" {
			d.Learnings = append(d.Learnings, Learning{ID: newID("l"), Account: p.Account, Text: "Brouillon rejeté : " + reason, Source: FeedbackReject, PostID: p.ID, CreatedAt: s.now().UTC()})
		}
		out = p
		return nil
	})
	return out, err
}

func (s *Studio) Unschedule(id string) (*Post, error) {
	var out *Post
	err := s.store.Update(func(d *Data) error {
		p := d.Post(id)
		if p == nil {
			return fmt.Errorf("post %q inconnu", id)
		}
		if p.Status != StatusScheduled && p.Status != StatusValidated && p.Status != StatusManual {
			return fmt.Errorf("le post %s n'est pas planifié", id)
		}
		resetValidation(p)
		out = p
		return nil
	})
	return out, err
}

// ---------------------------------------------------------------- validation et planification

// NextSlot renvoie le premier créneau libre du compte après `after`.
func NextSlot(d *Data, a *Account, after time.Time, skipID string) (time.Time, error) {
	if a.Timing.Mode == "window" {
		return nextWindowSlot(d, a, after, skipID)
	}
	if len(a.Slots) == 0 {
		return time.Time{}, fmt.Errorf("le compte %s n'a pas de créneaux : ajoutez-en (--slots 09:00,13:00) ou validez avec --now / --at", a.Name)
	}
	loc := location(a)
	gap := time.Duration(d.Settings.MinGapMinutes) * time.Minute
	var taken []time.Time
	for _, p := range d.Posts {
		// les réponses de campagne ont leur propre rythme
		if p.Account != a.Name || p.ID == skipID || p.CampaignID != "" || handOnly(a, p) {
			continue
		}
		switch {
		case (p.Status == StatusScheduled || p.Status == StatusValidated || p.Status == StatusPublishing || p.Status == StatusUncertain || p.Status == StatusManual) && p.ScheduledAt != nil:
			taken = append(taken, *p.ScheduledAt)
		case p.Status == StatusPublished && p.PublishedAt != nil:
			taken = append(taken, *p.PublishedAt)
		}
	}
	capTimes := weekPostTimes(d, a, skipID)
	perDay := map[string]int{}
	for _, t := range taken {
		perDay[t.In(loc).Format("2006-01-02")]++
	}
	start := after.In(loc)
	for day := 0; day < 60; day++ {
		dd := start.AddDate(0, 0, day)
		key := dd.Format("2006-01-02")
		if a.DailyLimit > 0 && perDay[key] >= a.DailyLimit {
			continue
		}
		if weekFull(a, capTimes, dd) {
			continue // plafond hebdomadaire atteint : semaine suivante
		}
		for _, sl := range a.Slots {
			var h, m int
			fmt.Sscanf(sl, "%d:%d", &h, &m)
			cand := time.Date(dd.Year(), dd.Month(), dd.Day(), h, m, 0, 0, loc)
			if !cand.After(after.Add(2 * time.Minute)) {
				continue
			}
			free := true
			for _, t := range taken {
				diff := cand.Sub(t)
				if diff < 0 {
					diff = -diff
				}
				if diff < gap || diff == 0 {
					free = false
					break
				}
			}
			if free {
				return cand.UTC(), nil
			}
		}
	}
	return time.Time{}, errors.New("aucun créneau libre dans les 60 prochains jours")
}

// Validate est l'acte humain qui autorise la publication. `by` est obligatoire.
// at : date imposée ; now : publier au prochain passage ; sinon prochain créneau.
func (s *Studio) Validate(id, by string, at *time.Time, now bool) (*Post, error) {
	return s.ValidateWith(id, by, at, now, ValidateOptions{})
}

// ValidateOptions : choix explicites d'Allan au moment de la validation.
type ValidateOptions struct {
	// AckTics : « je garde ces formulations » (tics de sévérité haute, LinkedIn).
	AckTics bool
	// Request : empreinte de la demande HTTP (validationRequest), vide sans
	// identifiant. La même demande, renvoyée, rend le post tel qu'il est.
	Request string
}

// ValidateWith : Validate avec les choix explicites d'Allan. Pour un post
// LinkedIn, trois conditions s'ajoutent : une ligne éditoriale valide, un
// contrôle anti-tics lancé sur le texte courant (et aucun tic haut sans
// accusé), et un plafond hebdomadaire non atteint à la date retenue.
func (s *Studio) ValidateWith(id, by string, at *time.Time, now bool, opts ValidateOptions) (*Post, error) {
	by = strings.TrimSpace(by)
	if by == "" {
		return nil, errors.New("la validation doit être signée (--by <nom>)")
	}
	var out *Post
	err := s.store.Update(func(d *Data) error {
		p := d.Post(id)
		if p == nil {
			return fmt.Errorf("post %q inconnu", id)
		}
		if handOnly(d.Account(p.Account), p) {
			if p.Kind == kindRedditReply {
				return errRedditHandOnly
			}
			return errHandOnly // verrou dur : statut inchangé, aucun appel backend
		}
		if opts.Request != "" && p.ValidationRequest == opts.Request && p.Status != StatusDraft && p.Status != StatusRejected {
			out = p // demande répétée : déjà validé par elle, rien ne change
			return nil
		}
		if p.Status != StatusDraft && p.Status != StatusFailed && p.Status != StatusRejected {
			return fmt.Errorf("le post %s est %s : seul un brouillon peut être validé", id, p.Status)
		}
		a := d.Account(p.Account)
		if a == nil {
			return fmt.Errorf("compte %q inconnu", p.Account)
		}
		if isLinkedIn(a) && p.Line == "" {
			p.Line = a.Line // brouillon créé avant l'étiquette
		}
		if err := Guard(d, a, p.Text); err != nil {
			return fmt.Errorf("validation refusée : %w", err)
		}
		if isLinkedIn(a) && !validLinkedInLine(p.Line) {
			return errors.New("validation refusée : ce post LinkedIn n'a pas de ligne éditoriale valide")
		}
		p.Warnings = nil
		if isLinkedIn(a) {
			if p.TicCheckedHash != textHash(p.Text) {
				return errors.New("validation refusée : le contrôle anti-tics n'a pas été lancé sur le texte actuel (lancez-le avant de valider)")
			}
			hi := highTics(TicCheck(p.Text))
			if len(hi) > 0 && !opts.AckTics {
				return fmt.Errorf("validation refusée : tics d'IA à corriger, ou à accepter explicitement (« je garde ces formulations ») : %s", ticSummary(hi))
			}
			p.TicsAcknowledged = len(hi) > 0
			if p.VisualBrief != "" && !hasMedia(p) {
				p.Warnings = append(p.Warnings, "un visuel est proposé mais aucune image n'est associée : le post partira sans image")
			}
		}
		t := s.now().UTC()
		switch {
		case now:
			if weekFull(a, weekPostTimes(d, a, p.ID), t) {
				return fmt.Errorf("validation refusée : %w", errWeekFull(a, t))
			}
			p.Status = StatusValidated
			p.ScheduledAt = &t
		case at != nil:
			if at.Before(t.Add(-time.Minute)) {
				return errors.New("la date de publication est passée")
			}
			u := at.UTC()
			if weekFull(a, weekPostTimes(d, a, p.ID), u) {
				return fmt.Errorf("validation refusée : %w", errWeekFull(a, u))
			}
			p.Status, p.ScheduledAt = StatusScheduled, &u
		case p.CampaignID != "":
			c := d.Campaign(p.CampaignID)
			if c == nil {
				return errors.New("la campagne de cette réponse a été supprimée : choisissez l'heure ou publiez maintenant")
			}
			slot, err := nextReplySlot(d, a, c, t, p.ID)
			if err != nil {
				return err
			}
			p.Status, p.ScheduledAt = StatusScheduled, &slot
		default:
			slot, err := NextSlot(d, a, t, p.ID)
			if err != nil {
				return err
			}
			p.Status, p.ScheduledAt = StatusScheduled, &slot
		}
		p.ValidatedBy, p.ValidatedAt, p.Error = by, &t, ""
		p.ValidationRequest = opts.Request
		p.UpdatedAt = t
		out = p
		return nil
	})
	return out, err
}

// ---------------------------------------------------------------- publication

func publishedToday(d *Data, a *Account, now time.Time) int {
	loc := location(a)
	today := now.In(loc).Format("2006-01-02")
	n := 0
	for _, p := range d.Posts {
		if p.Account == a.Name && p.CampaignID == "" && !handOnly(a, p) && p.Status == StatusPublished && p.PublishedAt != nil && p.PublishedAt.In(loc).Format("2006-01-02") == today {
			n++
		}
	}
	return n
}

type PublishResult struct {
	PostID  string `json:"postId"`
	Account string `json:"account"`
	Status  string `json:"status"`
	TweetID string `json:"tweetId,omitempty"`
	PostURN string `json:"postUrn,omitempty"`
	Error   string `json:"error,omitempty"`
}

// PublishDue publie les posts validés dont l'heure est venue. Chaque post est
// d'abord « réservé » (publishing) pour qu'aucun autre processus ne l'envoie.
func (s *Studio) PublishDue(ctx context.Context) []PublishResult {
	var results []PublishResult
	var due []string
	s.recoverStuckPublishing()
	s.store.View(func(d *Data) {
		now := s.now()
		for _, p := range d.Posts {
			if (p.Status == StatusScheduled || p.Status == StatusValidated) && p.ScheduledAt != nil && !p.ScheduledAt.After(now) {
				if a := d.Account(p.Account); a != nil && a.Paused {
					continue // compte en pause : le post reste en file
				}
				due = append(due, p.ID)
			}
		}
	})
	for _, id := range due {
		var post Post
		var acct Account
		var prev string // statut avant la réservation
		skip := ""
		// réservation non écrite = pas d'envoi, et le post reste programmé
		err := s.store.Reserve(func(d *Data) error {
			p := d.Post(id)
			if p == nil || (p.Status != StatusScheduled && p.Status != StatusValidated) {
				return errors.New("déjà traité")
			}
			a := d.Account(p.Account)
			if a != nil && a.Paused {
				return errors.New("compte en pause") // mis en pause depuis le choix : rien ne change
			}
			if a == nil {
				p.Status, p.Error = StatusFailed, "compte supprimé"
				skip = p.Error
				return nil
			}
			if handOnly(a, p) {
				// jamais envoyé, même forgé en base avec une signature : retour en brouillon
				resetValidation(p)
				p.Error = "réponse ou commentaire LinkedIn : à poster à la main, renvoyé en brouillon"
				skip = p.Error
				return nil
			}
			if p.ValidatedBy == "" || p.ValidatedAt == nil {
				p.Status, p.Error = StatusDraft, "post non validé : renvoyé en brouillon"
				skip = p.Error
				return nil
			}
			if err := Guard(d, a, p.Text); err != nil {
				p.Status, p.Error = StatusFailed, "bloqué avant publication : "+err.Error()
				skip = p.Error
				return nil
			}
			if isLinkedIn(a) && !validLinkedInLine(p.Line) {
				p.Status, p.Error = StatusFailed, "bloqué avant publication : ce post LinkedIn n'a pas de ligne éditoriale valide"
				skip = p.Error
				return nil
			}
			if p.CampaignID == "" && a.DailyLimit > 0 && publishedToday(d, a, s.now()) >= a.DailyLimit {
				next, err := NextSlot(d, a, s.now().UTC(), p.ID)
				if err != nil {
					p.Status, p.Error = StatusFailed, "limite quotidienne atteinte et aucun créneau libre"
				} else {
					p.ScheduledAt = &next
					p.Error = "limite quotidienne atteinte : reporté"
				}
				skip = p.Error
				return nil
			}
			if p.CampaignID == "" && a.WeeklyCap > 0 && countsForCap(p) && weeklyOccupied(d, a, s.now(), p.ID) >= a.WeeklyCap {
				// plafond de la semaine atteint : jamais dépassé, le post passe à une semaine avec de la place
				next, err := NextSlot(d, a, s.now().UTC(), p.ID)
				if err != nil {
					p.Status, p.Error = StatusFailed, "plafond hebdomadaire atteint et aucun créneau libre"
				} else {
					p.ScheduledAt = &next
					p.Error = "plafond hebdomadaire atteint : reporté"
				}
				skip = p.Error
				return nil
			}
			prev = p.Status
			p.Status, p.UpdatedAt = StatusPublishing, s.now().UTC()
			post, acct = *p, *a
			return nil
		})
		if err != nil {
			continue
		}
		if skip != "" {
			results = append(results, PublishResult{PostID: id, Status: "skipped", Error: skip})
			continue
		}
		var tweetID string
		be, err := s.backendFor(&acct)
		if err == nil && !isLinkedIn(&acct) && acct.Backend != "dryrun" && acct.Handle != "" {
			// vérifie l'identité du compte connecté avant chaque envoi
			var me *Profile
			if me, err = be.Me(ctx); err == nil && !strings.EqualFold(me.ScreenName, acct.Handle) {
				err = fmt.Errorf("envoi annulé : le backend est connecté en tant que @%s, pas @%s", me.ScreenName, acct.Handle)
			}
		}
		if err == nil && isLinkedIn(&acct) && acct.Backend == "linkedin" {
			// identité du membre derrière le jeton, vérifiée avant chaque envoi
			_, err = be.Me(ctx)
		}
		sent := false // vrai dès que be.Post est appelé : avant, un échec est net
		if err == nil {
			sent = true
			tweetID, err = be.Post(ctx, PostRequest{Text: post.Text, ReplyTo: post.ReplyTo, QuoteOf: post.QuoteOf, MediaPath: s.mediaSource(&post), MediaAlt: post.MediaAlt, ValidatedBy: post.ValidatedBy})
		}
		r := PublishResult{PostID: id, Account: acct.Name}
		_ = s.store.Update(func(d *Data) error {
			p := d.Post(id)
			if p == nil {
				return nil
			}
			t := s.now().UTC()
			p.UpdatedAt = t
			if errors.Is(err, errLinkedInExpired) || errors.Is(err, errLinkedInDisconnected) {
				// jeton inutilisable : rien n'a été envoyé. Le post attend la
				// reconnexion ; trop en retard, il revient en brouillon pour
				// être revalidé (Allan garde la main).
				if p.ScheduledAt != nil && t.Sub(*p.ScheduledAt) > linkedinLateAfter {
					resetValidation(p)
					p.Error = "trop en retard (jeton LinkedIn inutilisable), à revalider"
					d.AddLog("warn", "post %s (LinkedIn, %s) renvoyé en brouillon : trop en retard, à revalider", id, p.Line)
				} else {
					p.Status, p.Error = prev, err.Error()
				}
				r.Status, r.Error = "skipped", p.Error
				return nil
			}
			if errors.Is(err, errManualPublish) {
				// pas une panne : le post reste validé, daté, et attend Allan
				p.Status, p.Error = StatusManual, errManualPublish.Error()
				d.AddLog("info", "post %s (LinkedIn, %s) à publier à la main", id, p.Line)
				r.Status, r.Error = StatusManual, p.Error
				return nil
			}
			if err != nil && sent && uncertainOutcome(err) {
				// l'envoi est parti, la réponse n'est pas arrivée : le post a pu
				// être publié. Jamais relancé tout seul (doublon) : Allan vérifie.
				p.Status = StatusUncertain
				p.Error = "résultat incertain (" + err.Error() + ") : vérifiez sur le compte si le post est parti"
				d.AddLog("warn", "publication de %s (@%s) au résultat incertain : %v", id, acct.Handle, err)
				r.Status, r.Error = StatusUncertain, p.Error
				return nil
			}
			if err != nil {
				p.Status, p.Error = StatusFailed, err.Error()
				d.AddLog("error", "publication de %s (@%s) échouée : %v", id, acct.Handle, err)
				r.Status, r.Error = StatusFailed, err.Error()
				return nil
			}
			if isLinkedIn(&acct) {
				p.Status, p.PostURN, p.PublishedAt, p.Error = StatusPublished, tweetID, &t, ""
				d.AddLog("info", "publié %s sur LinkedIn (%s, %s, %s)", id, p.Line, tweetID, acct.Backend)
				r.Status, r.PostURN = StatusPublished, tweetID
				return nil
			}
			p.Status, p.TweetID, p.PublishedAt, p.Error = StatusPublished, tweetID, &t, ""
			d.AddLog("info", "publié %s sur @%s (%s, %s)", id, acct.Handle, tweetID, acct.Backend)
			r.Status, r.TweetID = StatusPublished, tweetID
			return nil
		})
		results = append(results, r)
	}
	return results
}

// MarkPublished : Allan a publié à la main un post LinkedIn rangé en « manual ».
// Seul un post déjà validé (signé) peut être marqué publié ; rien n'est envoyé.
func (s *Studio) MarkPublished(id, url string) (*Post, error) {
	var out *Post
	u := strings.TrimSpace(url)
	if u != "" {
		if _, err := postURL(u); err != nil {
			return nil, err
		}
	}
	err := s.store.Update(func(d *Data) error {
		p := d.Post(id)
		if p == nil {
			return fmt.Errorf("post %q inconnu", id)
		}
		if p.Status != StatusManual {
			return fmt.Errorf("le post %s est %s : seul un post « à publier à la main » peut être marqué publié", id, p.Status)
		}
		if p.ValidatedBy == "" || p.ValidatedAt == nil {
			return fmt.Errorf("le post %s n'a pas été validé", id)
		}
		t := s.now().UTC()
		p.Status, p.PublishedAt, p.Error, p.UpdatedAt = StatusPublished, &t, "", t
		if u != "" {
			p.PostURN = u
		}
		d.AddLog("info", "post %s publié à la main sur LinkedIn (%s)", id, p.Line)
		out = p
		return nil
	})
	return out, err
}

// ---------------------------------------------------------------- veille

func itemFromTweet(account, source string, t Tweet, now time.Time) *Item {
	return &Item{ID: newID("i"), Account: account, Source: source, TweetID: t.ID,
		URL:    fmt.Sprintf("https://x.com/%s/status/%s", t.Author.ScreenName, t.ID),
		Author: t.Author.ScreenName, Text: t.Text, Likes: t.Metrics.Likes, Views: t.Metrics.Views,
		ViewsKnown: t.Metrics.ViewsKnown || t.Metrics.Views > 0, Status: ItemPending, FetchedAt: now.UTC()}
}

// addTweets ajoute à d les posts que le compte n'a pas encore, limit au plus,
// et renvoie leur nombre. at est l'heure de leur lecture sur X.
func (d *Data) addTweets(account, source string, ts []Tweet, limit int, at time.Time) int {
	added := 0
	for _, t := range ts {
		if added >= limit {
			break
		}
		if t.ID == "" || t.IsRetweet || strings.TrimSpace(t.Text) == "" || d.HasItemTweet(account, t.ID) {
			continue
		}
		d.Items = append(d.Items, itemFromTweet(account, source, t, at))
		added++
	}
	return added
}

type FetchResult struct {
	Account string `json:"account"`
	Source  string `json:"source"`
	Added   int    `json:"added"`
	Error   string `json:"error,omitempty"`
}

// watchRead est la lecture d'une source, gardée jusqu'à la fin du relevé.
type watchRead struct {
	res    int // rang de son résultat dans la réponse de PollWatch
	id     string
	tweets []Tweet
	at     time.Time
}

// PollWatch interroge les cibles de veille arrivées à échéance (toutes si force).
//
// Tout le relevé est enregistré en une seule écriture, à la fin : data.json est
// réécrit en entier à chaque fois. Un arrêt brutal pendant le relevé perd donc
// ce qui a été lu depuis son début ; ces sources restent dues et sont relues au
// démarrage suivant. Si ctx est annulé, le relevé s'arrête là : ce qui a été lu
// est enregistré, et les autres sources, celle dont la lecture est coupée
// comprise, restent dues, sans erreur au journal. C'est le cas d'un arrêt normal
// pendant un passage du planificateur ou « xgrowth fetch ». Un relevé demandé par
// le bouton n'en profite pas : le studio s'arrête sans attendre la fin des
// requêtes, et ce relevé est perdu comme lors d'un arrêt brutal.
//
// Un seul relevé à la fois dans ce processus : comme LastPolled n'est écrit qu'à
// la fin, un second relevé relirait sur X les mêmes sources. Un passage
// automatique est donc sauté si un relevé tourne (les sources encore dues seront
// vues au suivant) ; un relevé demandé (force) attend son tour, puis relit tout.
// Un ctx annulé avant le début du relevé : ni lecture ni écriture.
func (s *Studio) PollWatch(ctx context.Context, account string, force bool) []FetchResult {
	if force {
		select {
		case s.polling <- struct{}{}:
		case <-ctx.Done():
			return nil
		}
	} else {
		select {
		case s.polling <- struct{}{}:
		default:
			return nil
		}
	}
	defer func() { <-s.polling }()
	d := s.store.Snapshot()
	var res []FetchResult
	var reads []watchRead
	for _, a := range d.Accounts {
		// aussi avant le premier compte : la place peut avoir été obtenue avec
		// un ctx déjà annulé
		if ctx.Err() != nil {
			break
		}
		if account != "" && !strings.EqualFold(a.Name, account) {
			continue
		}
		if isLinkedIn(a) {
			continue // la veille X n'existe pas pour LinkedIn
		}
		be, err := s.backendFor(a)
		if err != nil {
			res = append(res, FetchResult{Account: a.Name, Error: err.Error()})
			continue
		}
		for _, w := range a.Watch {
			if !force && !w.LastPolled.IsZero() && s.now().Sub(w.LastPolled) < time.Duration(w.IntervalMin)*time.Minute {
				continue
			}
			if ctx.Err() != nil {
				break
			}
			var ts []Tweet
			src := "watch:" + w.Kind + ":" + w.Value
			if w.Kind == "user" {
				ts, err = be.UserPosts(ctx, w.Value, 20)
			} else {
				ts, err = be.Search(ctx, w.Value, 20)
			}
			// C'est ctx qui dit l'arrêt, pas err : agentx tué rend « signal:
			// killed », et le délai d'une seule lecture est une vraie erreur.
			if err != nil && ctx.Err() != nil {
				break
			}
			r := FetchResult{Account: a.Name, Source: src}
			if err != nil {
				r.Error, ts = xReadError(err), nil
			}
			reads = append(reads, watchRead{res: len(res), id: w.ID, tweets: ts, at: s.now().UTC()})
			res = append(res, r)
		}
	}
	if len(reads) == 0 {
		return res
	}
	// d est ici l'état du moment, pas celui du début du relevé : seuls les
	// contenus nouveaux, LastPolled et le journal changent. Une source retirée
	// entre-temps (ou son compte) n'enregistre rien.
	_ = s.store.Update(func(d *Data) error {
		for _, rd := range reads {
			r := &res[rd.res]
			acc := d.Account(r.Account)
			if acc == nil {
				continue
			}
			followed := false
			for i := range acc.Watch {
				if acc.Watch[i].ID == rd.id {
					acc.Watch[i].LastPolled, followed = rd.at, true
				}
			}
			if !followed {
				continue
			}
			r.Added = d.addTweets(acc.Name, r.Source, rd.tweets, 20, rd.at)
			if r.Error != "" {
				d.AddLog("error", "veille %s (%s) : %s", r.Source, acc.Name, r.Error)
			}
		}
		return nil
	})
	return res
}

func (s *Studio) ImportBookmarks(ctx context.Context, account string, n int) (FetchResult, error) {
	a, _, err := s.accountAndData(account)
	if err != nil {
		return FetchResult{}, err
	}
	if isLinkedIn(a) {
		return FetchResult{}, errXOnly
	}
	be, err := s.backendFor(a)
	if err != nil {
		return FetchResult{}, err
	}
	ts, err := be.Bookmarks(ctx, n)
	if err != nil {
		return FetchResult{}, err
	}
	r := FetchResult{Account: a.Name, Source: "bookmarks"}
	_ = s.store.Update(func(d *Data) error {
		r.Added = d.addTweets(a.Name, r.Source, ts, n, s.now())
		return nil
	})
	return r, nil
}

func (s *Studio) AddItem(ctx context.Context, account, ref string) (*Item, error) {
	it, _, err := s.addItem(ctx, account, ref)
	return it, err
}

// addItem n'ajoute un post qu'une fois par compte : déjà là, il est rendu
// (existing), et revient « à traiter » s'il avait été ignoré.
func (s *Studio) addItem(ctx context.Context, account, ref string) (it *Item, existing bool, err error) {
	a, _, err := s.accountAndData(account)
	if err != nil {
		return nil, false, err
	}
	if isLinkedIn(a) {
		return nil, false, errXOnly
	}
	be, err := s.backendFor(a)
	if err != nil {
		return nil, false, err
	}
	id := parseTweetID(ref)
	if id == "" {
		return nil, false, fmt.Errorf("identifiant de post invalide : %q", ref)
	}
	t, err := be.Tweet(ctx, id)
	if err != nil {
		return nil, false, err
	}
	it = itemFromTweet(a.Name, "manual", *t, s.now())
	err = s.store.Update(func(d *Data) error {
		for _, old := range d.Items {
			if old.Account == it.Account && old.TweetID == id { // id : jamais vide
				if old.Status == ItemIgnored {
					old.Status = ItemPending
				}
				it, existing = old, true
				return nil
			}
		}
		d.Items = append(d.Items, it)
		return nil
	})
	return it, existing, err
}

func (s *Studio) SetItemStatus(id, status string) (*Item, error) {
	var out *Item
	err := s.store.Update(func(d *Data) error {
		it := d.Item(id)
		if it == nil {
			return fmt.Errorf("contenu %q inconnu", id)
		}
		it.Status = status
		out = it
		return nil
	})
	return out, err
}

type TriageResult struct {
	Account string `json:"account"`
	Triaged int    `json:"triaged"`
	Kept    int    `json:"kept"`
	Drafted int    `json:"drafted"`
	Error   string `json:"error,omitempty"`
}

// maxDraftFails : rédactions en échec d'affilée après un tri au-delà desquelles
// les contenus restants d'un compte ne sont plus demandés à l'IA.
const maxDraftFails = 2

// TriagePending fait noter par l'IA les contenus « à trier » qu'elle n'a pas
// encore vus. L'IA ne fait que suggérer (Suggestion, Score, Reason, Angle) :
// le contenu reste « à trier » jusqu'à une action de l'utilisateur. Seule
// exception, voulue par l'utilisateur : avec AutoDraft (ou draft=true), un
// brouillon est rédigé pour chaque contenu suggéré, qui passe en « rédigé ».
//
// onlyAuto désigne le planificateur : seul lui respecte les attentes et le
// plafond d'essais (aitries.go) et écrit ses essais au journal.
func (s *Studio) TriagePending(ctx context.Context, account string, onlyAuto, draft bool) []TriageResult {
	d := s.store.Snapshot()
	var res []TriageResult
	for _, a := range d.Accounts {
		if account != "" && !strings.EqualFold(a.Name, account) {
			continue
		}
		if isLinkedIn(a) || (onlyAuto && !a.AutoTriage) {
			continue
		}
		var pending []*Item
		for _, it := range d.Items {
			// filtré avant MaxItemsPerRun : un contenu en attente ou épuisé
			// ne prend pas la place des suivants
			if it.Account == a.Name && it.Status == ItemPending && it.TriagedAt == nil &&
				(!onlyAuto || d.aiDue(aiTriage, it.ID, s.now())) {
				pending = append(pending, it)
			}
		}
		if onlyAuto {
			slices.SortStableFunc(pending, func(x, y *Item) int { return d.aiOldestFirst(aiTriage, x.ID, y.ID) })
		}
		if max := d.Settings.MaxItemsPerRun; max > 0 && len(pending) > max {
			pending = pending[:max]
		}
		r := TriageResult{Account: a.Name}
		undrafted, draftErr := 0, error(nil) // brouillons restés à faire, et la dernière erreur
		draftFails := 0                      // échecs de rédaction d'affilée
		for start, size := 0, 0; start < len(pending); start += size {
			size = min(20, len(pending)-start)
			if onlyAuto {
				rest := make([]string, size)
				for i, it := range pending[start : start+size] {
					rest[i] = it.ID
				}
				size = d.aiBatchLen(aiTriage, rest, 20, 1)
			}
			batch := pending[start : start+size]
			ids := make([]string, len(batch))
			asked := map[string]bool{}
			for i, it := range batch {
				ids[i], asked[it.ID] = it.ID, true
			}
			try := 0
			if onlyAuto {
				var err error
				if try, err = s.reserveAI(aiTriage, a.Name, ids); err != nil {
					if !errors.Is(err, errAINotDue) {
						r.Error = "essai non enregistré : data.json ne s'écrit pas"
					}
					break
				}
			}
			outs, err := Triage(ctx, s.aiFor(a), a, d, batch)
			if err != nil {
				r.Error = err.Error()
				if onlyAuto {
					useless := errors.Is(err, errAIAnswered)
					_ = s.store.Update(func(d *Data) error {
						if useless {
							d.aiUseless(aiTriage, ids...)
						}
						d.AddLog("error", "tri IA de @%s, essai %d, %d contenu(s) : échec (%s)", a.Handle, try, len(batch), aiFailureKind(err))
						d.aiLogStopped(aiTriage, "tri de @"+a.Handle, ids)
						return nil
					})
				}
				break
			}
			var kept, answered []string
			_ = s.store.Update(func(d *Data) error {
				for _, o := range outs {
					if asked[o.ID] {
						answered = append(answered, o.ID)
						delete(asked, o.ID)
					}
					it := d.Item(o.ID)
					if it == nil || it.Status != ItemPending || it.TriagedAt != nil {
						continue
					}
					now := s.now().UTC()
					it.Score, it.Reason, it.Angle, it.TriagedAt = o.Score, o.Reason, o.Angle, &now
					if o.Keep && o.Score >= d.Settings.TriageMinScore {
						it.Suggestion = SuggestKeep
						kept = append(kept, it.ID)
					} else {
						it.Suggestion = SuggestSkip
					}
					r.Triaged++
				}
				d.aiAnswered(aiTriage, a.Name, answered...)
				if onlyAuto {
					// contenus oubliés : l'IA a répondu
					forgotten := slices.Collect(maps.Keys(asked))
					d.aiUseless(aiTriage, forgotten...)
					if len(answered) == len(batch) {
						d.AddLog("info", "tri IA de @%s, essai %d : %d contenu(s) noté(s)", a.Handle, try, len(batch))
					} else {
						d.AddLog("warn", "tri IA de @%s, essai %d : réponse incomplète, %d contenu(s) noté(s) sur %d", a.Handle, try, len(answered), len(batch))
					}
					d.aiLogStopped(aiTriage, "tri de @"+a.Handle, forgotten)
				}
				return nil
			})
			r.Kept += len(kept)
			if (draft || a.AutoDraft) && len(kept) > 0 {
				s.autoDraftKeptBatch(ctx, a, kept, onlyAuto, &r, &undrafted, &draftErr, &draftFails)
			}
			if len(answered) == 0 {
				break // rien d'exploitable : la file attend
			}
		}
		if draftErr != nil && !onlyAuto {
			msg := fmt.Sprintf("%d brouillon(s) non rédigé(s), à faire avec « En faire un post ». %s", undrafted, draftErr)
			r.Error = strings.TrimPrefix(r.Error+" "+msg, " ")
		}
		res = append(res, r)
	}
	return res
}

type draftAuditLog struct {
	level string
	msg   string
}

type waveDraftResult struct {
	it   *Item
	outs []DraftOut
	err  error
}

// autoDraftKeptBatch rédige les brouillons d'un lot trié par vagues bornées à
// aiMaxConcurrent, puis enregistre brouillons, statuts et journal en une seule
// écriture du store.
func (s *Studio) autoDraftKeptBatch(ctx context.Context, a *Account, kept []string, onlyAuto bool, r *TriageResult, undrafted *int, draftErr *error, draftFails *int) {
	if *draftFails >= maxDraftFails {
		*undrafted += len(kept)
		return
	}
	snap := s.store.Snapshot()
	snapAcc := snap.Account(a.Name)
	var ai AI
	if snapAcc != nil {
		ai = s.aiFor(snapAcc)
	}
	var (
		batchPosts []*Post
		draftedIDs []string
		batchLogs  []draftAuditLog
	)
	for i := 0; i < len(kept); {
		if *draftFails >= maxDraftFails {
			*undrafted += len(kept) - i
			break
		}
		budget := maxDraftFails - *draftFails
		waveLen := min(aiMaxConcurrent, budget, len(kept)-i)
		waveIDs := kept[i : i+waveLen]
		results := make([]waveDraftResult, waveLen)
		waveNow := s.now()

		var wg sync.WaitGroup
		for j, id := range waveIDs {
			wg.Add(1)
			go func(idx int, itemID string) {
				defer wg.Done()
				if snapAcc == nil {
					results[idx].err = fmt.Errorf("compte %q inconnu", a.Name)
					return
				}
				it := snap.Item(itemID)
				if it == nil {
					results[idx].err = fmt.Errorf("contenu %q inconnu", itemID)
					return
				}
				results[idx].it = it
				outs, err := GenerateDrafts(ctx, ai, snapAcc, snap, DraftRequest{Item: it, N: 1, Now: waveNow})
				results[idx].outs = outs
				results[idx].err = err
			}(j, id)
		}
		wg.Wait()

		for j := 0; j < waveLen; j++ {
			res := results[j]
			var (
				posts []*Post
				err   = res.err
			)
			if err == nil {
				posts, err = s.buildDraftPosts(snapAcc, res.it, res.outs)
			}
			if err == nil {
				r.Drafted++
				*draftFails = 0
				batchPosts = append(batchPosts, posts...)
				snap.Posts = append(snap.Posts, posts...)
				draftedIDs = append(draftedIDs, res.it.ID)
			} else {
				*undrafted++
				*draftErr = err
				*draftFails++
			}
			if !onlyAuto {
				continue
			}
			if err == nil {
				batchLogs = append(batchLogs, draftAuditLog{
					level: "info",
					msg:   fmt.Sprintf("brouillon IA de @%s rédigé après le tri", a.Handle),
				})
			} else {
				batchLogs = append(batchLogs, draftAuditLog{
					level: "error",
					msg:   fmt.Sprintf("brouillon IA de @%s après le tri : échec (%s)", a.Handle, aiFailureKind(err)),
				})
				if *draftFails == maxDraftFails {
					batchLogs = append(batchLogs, draftAuditLog{
						level: "warn",
						msg:   fmt.Sprintf("brouillons IA de @%s : rédaction arrêtée après %d échecs d'affilée, les contenus restants sont à rédiger à la main", a.Handle, maxDraftFails),
					})
				}
			}
		}
		i += waveLen
	}
	if len(batchPosts) == 0 && len(draftedIDs) == 0 && len(batchLogs) == 0 {
		return
	}
	_ = s.store.Update(func(d *Data) error {
		d.Posts = append(d.Posts, batchPosts...)
		for _, id := range draftedIDs {
			if x := d.Item(id); x != nil {
				x.Status = ItemDrafted
			}
		}
		for _, l := range batchLogs {
			d.AddLog(l.level, "%s", l.msg)
		}
		return nil
	})
}

// ---------------------------------------------------------------- statistiques

const (
	// metricsMaxAge : âge d'une mesure à partir duquel le planificateur la relève.
	metricsMaxAge = 6 * time.Hour
	// metricsRetryGap : attente du planificateur après une panne de lecture.
	metricsRetryGap = time.Hour
	// metricsWindow : au-delà, un post n'est plus relevé… sauf rattrapage.
	metricsWindow = 14 * 24 * time.Hour
	// metricsCatchUpMax : tentatives de rattrapage par post (réussies ou non).
	// Une mesure tardive réussie met fin au rattrapage ; l'échec s'arrête au plafond.
	metricsCatchUpMax = 2
	// metricsCatchUpGap : délai minimal entre deux tentatives de rattrapage d'un post.
	metricsCatchUpGap = 6 * time.Hour
)

// hasLateMetrics : le post a une mesure assez tardive (perfMinAge après la
// publication) pour nourrir l'analyse des performances.
func hasLateMetrics(p *Post) bool {
	return p.Metrics != nil && p.PublishedAt != nil && !p.Metrics.UpdatedAt.Before(p.PublishedAt.Add(perfMinAge))
}

// metricsRetryDelay : attente du planificateur avant de redemander un post dont
// la lecture a échoué. Un post introuvable, ou remplacé par un autre dans la
// réponse, a peu de chances de revenir : délai normal. Le reste est une panne.
func metricsRetryDelay(err error) time.Duration {
	if errors.Is(err, errTweetNotFound) || errors.Is(err, errTweetOther) {
		return metricsMaxAge
	}
	return metricsRetryGap
}

// RefreshMetrics relève les statistiques des posts publiés depuis 14 jours. Un
// post plus ancien qui n'a jamais reçu de mesure tardive est relevé une
// dernière fois (rattrapage), au plus metricsCatchUpMax fois. Un post
// introuvable garde sa dernière mesure et est compté à part, sans erreur. Après
// un échec, le planificateur attend (MetricsRetryAt) ; maxAge à 0 (« Rafraîchir »)
// redemande tout de suite.
func (s *Studio) RefreshMetrics(ctx context.Context, maxAge time.Duration) (updated, notFound int, lastErr error) {
	d := s.store.Snapshot()
	for _, p := range d.Posts {
		if p.Status != StatusPublished || p.TweetID == "" || strings.HasPrefix(p.TweetID, "dry-") || p.PublishedAt == nil {
			continue
		}
		catchUp := false
		if s.now().Sub(*p.PublishedAt) > metricsWindow {
			if hasLateMetrics(p) || p.MetricsCatchUps >= metricsCatchUpMax {
				continue
			}
			// tentatives espacées : au moins max(maxAge, metricsCatchUpGap)
			gap := metricsCatchUpGap
			if maxAge > gap {
				gap = maxAge
			}
			if !p.MetricsCatchUpAt.IsZero() && s.now().Sub(p.MetricsCatchUpAt) < gap {
				continue
			}
			catchUp = true
		}
		if p.Metrics != nil && s.now().Sub(p.Metrics.UpdatedAt) < maxAge {
			continue
		}
		if maxAge > 0 && s.now().Before(p.MetricsRetryAt) {
			continue
		}
		a := d.Account(p.Account)
		if a == nil || isLinkedIn(a) {
			continue // LinkedIn : aucune mesure disponible (« indisponible », jamais 0)
		}
		be, err := s.backendFor(a)
		if err != nil {
			lastErr = err
			continue
		}
		if be.Name() == "dryrun" {
			continue // simulation : aucune mesure réelle, celles d'avant restent
		}
		if catchUp {
			// la tentative est comptée avant l'appel : un échec ne relance pas
			// le rattrapage à chaque passage.
			id := p.ID
			_ = s.store.Update(func(d *Data) error {
				if x := d.Post(id); x != nil {
					x.MetricsCatchUps++
					x.MetricsCatchUpAt = s.now().UTC()
				}
				return nil
			})
		}
		t, err := be.Tweet(ctx, p.TweetID)
		if err != nil {
			if ctx.Err() == nil { // un arrêt du studio ne dit rien du post
				id, retryAt := p.ID, s.now().Add(metricsRetryDelay(err)).UTC()
				_ = s.store.Update(func(d *Data) error {
					if x := d.Post(id); x != nil {
						x.MetricsRetryAt = retryAt
					}
					return nil
				})
			}
			if errors.Is(err, errTweetNotFound) {
				notFound++
			} else {
				lastErr = err
			}
			continue
		}
		m := &Metrics{ViewsKnown: t.Metrics.ViewsKnown || t.Metrics.Views > 0, Likes: t.Metrics.Likes, Retweets: t.Metrics.Retweets, Replies: t.Metrics.Replies,
			Quotes: t.Metrics.Quotes, Views: t.Metrics.Views, Bookmarks: t.Metrics.Bookmarks, UpdatedAt: s.now().UTC()}
		if m.Views > 0 {
			eng := m.Likes + m.Retweets + m.Replies + m.Quotes + m.Bookmarks
			m.EngagementRate = float64(eng) / float64(m.Views) * 100
		}
		id := p.ID
		_ = s.store.Update(func(d *Data) error {
			if x := d.Post(id); x != nil {
				x.Metrics = m
				x.MetricsRetryAt = time.Time{}
			}
			return nil
		})
		updated++
	}
	return updated, notFound, lastErr
}

// Tick est un passage complet (publication puis traitements IA), pour la
// ligne de commande et les tests. Le planificateur, lui, lance les deux
// moitiés dans des boucles séparées (runSchedulerLoops).
func (s *Studio) Tick(ctx context.Context) map[string]any {
	out := s.TickPublish(ctx)
	for k, v := range s.TickAI(ctx) {
		if k != "at" {
			out[k] = v
		}
	}
	return out
}

// diskReady est la garde d'écriture placée en tête de chaque passage : tant que
// data.json refuse l'écriture, ni publication ni appel IA. La panne est écrite
// au journal du processus quand elle commence et quand elle finit, jamais à
// chaque passage.
func (s *Studio) diskReady() bool {
	failing := s.store.SaveFailing()
	if s.saveDown.Swap(failing) != failing {
		if failing {
			s.logf("écriture de data.json impossible : publication et appels IA suspendus, nouvel essai à chaque passage")
		} else {
			s.logf("écriture de data.json rétablie")
		}
	}
	return !failing
}

// TickPublish : la publication et ce qui doit partir à l'heure, sans aucun
// appel IA. Saute le passage si le précédent tourne encore.
func (s *Studio) TickPublish(ctx context.Context) map[string]any {
	out := map[string]any{"at": s.now().UTC()}
	if !s.beginLoop(schedulerLoopPublish) {
		return out
	}
	ready := s.diskReady()
	defer s.endLoop(schedulerLoopPublish, ready)
	if !ready {
		return out
	}
	if r := s.PublishDue(ctx); len(r) > 0 {
		out["published"] = r
	}
	if n := s.LinkedInExpiryWatch(); n > 0 {
		out["linkedinAlerts"] = n
	}
	if n := s.CleanMedia(); n > 0 {
		out["mediaCleaned"] = n
	}
	return out
}

// TickAI : veille, tri, actualités, statistiques, campagnes, synthèse,
// analyse. Chaque appel IA est borné (délai, concurrence). Saute le passage
// si le précédent tourne encore.
func (s *Studio) TickAI(ctx context.Context) map[string]any {
	out := map[string]any{"at": s.now().UTC()}
	if !s.beginLoop(schedulerLoopAI) {
		return out
	}
	ready := s.diskReady()
	defer s.endLoop(schedulerLoopAI, ready)
	if !ready {
		return out
	}
	ctx = schedulerCtx(ctx)
	if r := s.PollWatch(ctx, "", false); len(r) > 0 {
		out["watch"] = r
	}
	if r := s.TriagePending(ctx, "", true, false); len(r) > 0 {
		out["triage"] = r
	}
	if r := s.PollSources(ctx, "", false); len(r) > 0 {
		out["sources"] = r
	}
	if r := s.DraftNews(ctx); len(r) > 0 {
		out["news"] = r
	}
	if n, _, _ := s.RefreshMetrics(ctx, metricsMaxAge); n > 0 {
		out["metrics"] = n
	}
	if n, _ := s.RecordFollowers(ctx); n > 0 {
		out["followers"] = n
	}
	if r := s.SyncInbox(ctx, "", false); len(r) > 0 {
		out["inbox"] = r
	}
	if r := s.RunCampaigns(ctx); len(r) > 0 {
		out["campaigns"] = r
	}
	if synthesisDue(s.store.Snapshot(), s.now()) {
		// l'échec d'un appel IA est journalisé par synthesize
		if r, err := s.synthesize(ctx, "", true); err == nil {
			out["synthesis"] = r
		}
	}
	if perfAnalysisDue(s.store.Snapshot(), s.now()) {
		// seuls les comptes dus sont analysés, chacun selon son propre état
		// (perfAccountDue). En cas d'échec de l'IA, analyzePerformance a déjà
		// journalisé l'erreur (par catégorie fixe) et le prochain essai dans
		// l'écriture de son résultat.
		// Si c'est cette écriture qui a échoué, le journal de data.json ne peut
		// pas le dire : l'échec va au journal du processus, avec un message
		// fixe qui ne recopie pas l'erreur, et Tick continue : l'analyse est
		// gardée en mémoire (Store.Update) et sera enregistrée par la prochaine
		// écriture réussie, sans nouvel appel IA d'ici là. Si une analyse est
		// déjà en cours, dans ce processus ou dans un autre (errPerfBusy),
		// Tick la saute sans écrire.
		r, err := s.analyzePerformance(ctx, "", true)
		switch {
		case err == nil:
			out["perf"] = r
		case errors.Is(err, errPerfSave):
			s.logf("analyse des performances : échec de l'enregistrement dans data.json")
		case errors.Is(err, errPerfReserve):
			s.logf("analyse des performances : essai non enregistré, IA non appelée")
		}
	}
	return out
}

// hasMedia : le post a une image, déposée (copie stable) ou par chemin serveur (ancien mode).
func hasMedia(p *Post) bool { return p.MediaPath != "" || p.MediaFile != "" }

// ResolveUncertain : Allan a vérifié sur le compte ce qu'il est advenu d'un
// envoi au résultat incertain. Soit le post est en ligne (`url` : son lien, le
// post devient publié), soit il n'est pas parti (`notSent`) et il repart à la
// prochaine passe. Sans l'un des deux, rien ne bouge : pas de doublon.
func (s *Studio) ResolveUncertain(id, url string, notSent bool) (*Post, error) {
	url = strings.TrimSpace(url)
	if (url == "") == !notSent {
		return nil, errors.New("indiquez le lien du post publié, ou confirmez qu'il n'est pas parti (jamais les deux)")
	}
	var pu *neturl.URL
	if url != "" {
		var err error
		if pu, err = postURL(url); err != nil {
			return nil, err
		}
	}
	var out *Post
	err := s.store.Update(func(d *Data) error {
		p := d.Post(id)
		if p == nil {
			return fmt.Errorf("post %q inconnu", id)
		}
		if p.Status != StatusUncertain {
			return fmt.Errorf("le post %s est %s : seul un envoi au résultat incertain se règle ainsi", id, p.Status)
		}
		t := s.now().UTC()
		if pu != nil {
			a := d.Account(p.Account)
			if a != nil && isLinkedIn(a) {
				p.PostURN = url
			} else {
				tid, err := xTweetIDFromURL(pu)
				if err != nil {
					return err
				}
				p.TweetID = tid
			}
			p.Status, p.PublishedAt, p.Error, p.UpdatedAt = StatusPublished, &t, "", t
			d.AddLog("info", "post %s : publication vérifiée à la main, lien renseigné", id)
		} else {
			p.Status, p.ScheduledAt, p.Error, p.UpdatedAt = StatusScheduled, &t, "", t
			d.AddLog("warn", "post %s : vérifié non parti, relancé à la main", id)
		}
		out = p
		return nil
	})
	return out, err
}
