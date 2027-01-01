package main

// Persistance : un seul fichier JSON (mode 0600) dans $XGROWTH_HOME (~/.xgrowth
// par défaut). Toutes les mutations passent par Store.Update, qui verrouille,
// applique la fonction puis réécrit le fichier de façon atomique.

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"syscall"
	"time"
)

// Statuts d'un post. Un post ne part JAMAIS sans être passé par "validated" ou
// "scheduled" avec un ValidatedBy renseigné.
const (
	StatusDraft      = "draft"
	StatusScheduled  = "scheduled"  // validé, avec une date de publication
	StatusValidated  = "validated"  // validé, à publier dès que possible
	StatusPublishing = "publishing" // envoi en cours : jamais relancé automatiquement
	StatusUncertain  = "uncertain"  // envoi parti mais résultat inconnu (réseau, délai) : jamais relancé automatiquement, à vérifier à la main (control.go)
	StatusPublished  = "published"
	StatusFailed     = "failed"
	StatusRejected   = "rejected"
	StatusManual     = "manual"  // LinkedIn, backend manuel : validé, à publier à la main
	StatusHandled    = "handled" // LinkedIn, réponse ou commentaire : traité à la main par Allan (jamais envoyé par l'outil)
)

// Statuts d'un contenu de veille.
const (
	ItemPending = "pending"
	ItemKept    = "kept"
	ItemIgnored = "ignored"
	ItemDrafted = "drafted"
)

type WatchTarget struct {
	ID          string    `json:"id"`
	Kind        string    `json:"kind"` // "user" | "search"
	Value       string    `json:"value"`
	IntervalMin int       `json:"intervalMin"`
	LastPolled  time.Time `json:"lastPolled,omitzero"`
	LastSeenID  string    `json:"lastSeenId,omitempty"`

	Primary bool `json:"primary,omitempty"` // source primaire : ses posts sont des actualités
}

type Account struct {
	Name          string        `json:"name"`
	Handle        string        `json:"handle"`
	DisplayName   string        `json:"displayName,omitempty"`
	Platform      string        `json:"platform,omitempty"`      // "" ou x | linkedin
	Line          string        `json:"line,omitempty"`          // LinkedIn : ligne éditoriale (perso | kinflux | allan-drdrt)
	WeeklyCap     int           `json:"weeklyCap,omitempty"`     // LinkedIn : plafond de posts par semaine, réglé par Allan (0 = aucun, pas de valeur par défaut)
	AuthorURN     string        `json:"authorURN,omitempty"`     // LinkedIn : urn:li:person:… (renseigné au lot 2)
	Backend       string        `json:"backend"`                 // X : agentx | xapi | dryrun ; LinkedIn : manual | dryrun (linkedin : lot 2)
	AgentxAccount string        `json:"agentxAccount,omitempty"` // nom passé à `agentx -a`
	XAPITokenEnv  string        `json:"xapiTokenEnv,omitempty"`  // variable d'env. du jeton OAuth2 utilisateur
	Premium       bool          `json:"premium"`                 // autorise > 280 caractères
	Language      string        `json:"language"`
	Timezone      string        `json:"timezone"`
	Slots         []string      `json:"slots"` // créneaux "HH:MM" dans le fuseau du compte
	Voice         string        `json:"voice"`
	Instructions  string        `json:"instructions"`
	Topics        []string      `json:"topics"`
	TriageRules   string        `json:"triageRules"` // critères de tri de la veille
	AutoTriage    bool          `json:"autoTriage"`
	AutoDraft     bool          `json:"autoDraft"` // rédige un brouillon pour chaque contenu gardé
	DailyLimit    int           `json:"dailyLimit"`
	Watch         []WatchTarget `json:"watch"`

	// Sources : changelog, étoiles GitHub, actualités, méthode (facultatif).
	Sources SourceSettings `json:"sources,omitzero"`

	// Affiner l'IA (tous facultatifs : un data.json plus ancien reste valide).
	Goals     string     `json:"goals,omitempty"`     // objectifs du compte
	Length    string     `json:"length,omitempty"`    // court | moyen | long (vide = court)
	Examples  []string   `json:"examples,omitempty"`  // posts de référence pour le style
	PostTypes []PostType `json:"postTypes,omitempty"` // vide = types communs des réglages
	Prompts   AIPrompts  `json:"prompts,omitzero"`    // consignes propres au compte

	// Profil, IA, idées et programmation (facultatifs eux aussi).
	Role       string       `json:"role,omitempty"`       // personnel | marque | automatise
	Automated  bool         `json:"automated,omitempty"`  // compte ouvertement automatisé
	AIProvider string       `json:"aiProvider,omitempty"` // vide = fournisseur des réglages
	AIModel    string       `json:"aiModel,omitempty"`    // vide = modèle des réglages
	Ideas      IdeaSettings `json:"ideas,omitzero"`
	Timing     Timing       `json:"timing,omitzero"`
	// Inbox : boîte de réception des réponses reçues (désactivée par défaut, voir inbox.go).
	Inbox InboxSettings `json:"inbox,omitzero"`

	// Pause : le planificateur ne publie rien pour ce compte (les posts restent
	// en file, la publication reprend à la reprise). Voir control.go.
	Paused   bool       `json:"paused,omitempty"`
	PausedAt *time.Time `json:"pausedAt,omitempty"`
}

type Metrics struct {
	Likes          int       `json:"likes"`
	Retweets       int       `json:"retweets"`
	Replies        int       `json:"replies"`
	Quotes         int       `json:"quotes"`
	Views          int       `json:"views"`
	Bookmarks      int       `json:"bookmarks"`
	EngagementRate float64   `json:"engagementRatePct"`
	UpdatedAt      time.Time `json:"updatedAt,omitzero"`
	// ViewsKnown : le backend a vraiment renvoyé un nombre de vues. Sans lui,
	// Views == 0 veut dire « indisponible », pas « zéro vue ». Les relevés
	// anciens (sans ce champ) comptent des vues dès que Views > 0.
	ViewsKnown bool `json:"viewsKnown,omitempty"`
}

// ViewsAvailable : le nombre de vues est une vraie mesure (même nulle).
func (m *Metrics) ViewsAvailable() bool { return m != nil && (m.ViewsKnown || m.Views > 0) }

// FollowerSample : nombre d'abonnés d'un compte relevé un jour donné (jour
// calendaire du fuseau du compte). Un jour sans relevé n'a pas de ligne.
type FollowerSample struct {
	Account string    `json:"account"`
	Day     string    `json:"day"` // 2006-01-02
	Count   int       `json:"count"`
	At      time.Time `json:"at"`
}

type Revision struct {
	Text     string    `json:"text"`
	Feedback string    `json:"feedback,omitempty"`
	At       time.Time `json:"at"`
}

type Post struct {
	ID          string     `json:"id"`
	Account     string     `json:"account"`
	Kind        string     `json:"kind"` // post | reply | quote | comment (LinkedIn : brouillons à poster à la main)
	Text        string     `json:"text"`
	ReplyTo     string     `json:"replyTo,omitempty"`
	QuoteOf     string     `json:"quoteOf,omitempty"`
	TargetText  string     `json:"targetText,omitempty"` // texte du post auquel on répond / qu'on cite
	TargetURL   string     `json:"targetUrl,omitempty"`  // LinkedIn (réponse/commentaire) : lien collé par Allan, stocké tel quel, jamais ouvert ni appelé
	HandledAt   *time.Time `json:"handledAt,omitempty"`  // LinkedIn (réponse/commentaire) : date du « traité à la main »
	MediaPath   string     `json:"mediaPath,omitempty"`  // ancien mode : chemin d'un fichier du serveur (les posts existants continuent de marcher)
	MediaFile   string     `json:"mediaFile,omitempty"`  // image déposée depuis le navigateur : nom de la copie stable dans <données>/media (voir media.go)
	MediaAlt    string     `json:"mediaAlt,omitempty"`   // LinkedIn : texte alternatif du visuel (4 086 caractères au plus)
	Rationale   string     `json:"rationale,omitempty"`
	Status      string     `json:"status"`
	ScheduledAt *time.Time `json:"scheduledAt,omitempty"`
	ValidatedBy string     `json:"validatedBy,omitempty"`
	ValidatedAt *time.Time `json:"validatedAt,omitempty"`
	PublishedAt *time.Time `json:"publishedAt,omitempty"`
	TweetID     string     `json:"tweetId,omitempty"`
	Line        string     `json:"line,omitempty"`       // LinkedIn : ligne éditoriale, copiée du compte à la création
	PostURN     string     `json:"postUrn,omitempty"`    // LinkedIn : identifiant du post publié (ou lien saisi à la main)
	CampaignID  string     `json:"campaignId,omitempty"` // réponse rédigée pour une campagne
	Error       string     `json:"error,omitempty"`
	SourceItem  string     `json:"sourceItem,omitempty"`
	PostType    string     `json:"postType,omitempty"`    // type de post choisi par l'IA
	VisualBrief string     `json:"visualBrief,omitempty"` // idée de visuel proposée par l'IA
	AIText      string     `json:"aiText,omitempty"`      // dernier texte écrit par l'IA (pour apprendre des corrections)
	IdeaID      string     `json:"ideaId,omitempty"`      // idée de la banque dont le post est tiré
	History     []Revision `json:"history,omitempty"`
	Version     int        `json:"version,omitempty"` // +1 à chaque changement du texte : sert à refuser une écriture périmée
	Metrics     *Metrics   `json:"metrics,omitempty"`
	// MetricsCatchUps : relevés de rattrapage tentés après la fenêtre normale
	// (voir RefreshMetrics). Plafonné par metricsCatchUpMax : jamais de boucle.
	MetricsCatchUps int `json:"metricsCatchUps,omitempty"`
	// MetricsCatchUpAt : date de la dernière tentative de rattrapage (espacement).
	MetricsCatchUpAt time.Time `json:"metricsCatchUpAt,omitempty"`
	// MetricsRetryAt : après un relevé en échec, pas de relevé automatique avant
	// cette date (voir metricsRetryDelay). Effacée par un relevé réussi.
	MetricsRetryAt time.Time `json:"metricsRetryAt,omitzero"`

	// LinkedIn : contrôle anti-tics d'IA, obligatoire avant la validation. Il
	// porte sur le texte courant (empreinte) et tombe à la moindre modification.
	TicCheckedHash   string     `json:"ticCheckedHash,omitempty"`
	TicCheckedAt     *time.Time `json:"ticCheckedAt,omitempty"`
	Tics             []Tic      `json:"tics,omitempty"`             // résultat du dernier contrôle
	TicsAcknowledged bool       `json:"ticsAcknowledged,omitempty"` // « je garde ces formulations » (tics hauts)
	// Avertissements non bloquants posés à la validation (ex. visuel manquant).
	Warnings []string `json:"warnings,omitempty"`
	// Reddit (réponse à un fil, à poster à la main) : contexte de contrôle figé à la création.
	Reddit *RedditGuard `json:"reddit,omitempty"`
	// ValidationRequest : empreinte de la demande HTTP qui a validé le post
	// (requests.go). Une demande répétée la retrouve et ne valide pas deux fois.
	ValidationRequest string `json:"validationRequest,omitempty"`

	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"updatedAt"`
}

type Item struct {
	ID      string `json:"id"`
	Account string `json:"account"`
	Source  string `json:"source"` // watch:user:x | watch:search:q | bookmarks | manual
	TweetID string `json:"tweetId"`
	URL     string `json:"url"`
	Author  string `json:"author"`
	Text    string `json:"text"`
	Likes   int    `json:"likes"`
	Views   int    `json:"views"`
	// ViewsKnown : comme dans Metrics. Sans lui, Views == 0 veut dire
	// « indisponible », ce qui est aussi le cas des contenus plus anciens.
	ViewsKnown bool      `json:"viewsKnown,omitempty"`
	Status     string    `json:"status"`
	Score      float64   `json:"score"`
	Reason     string    `json:"reason,omitempty"`
	Angle      string    `json:"angle,omitempty"`
	FetchedAt  time.Time `json:"fetchedAt"`
	PostedAt   time.Time `json:"postedAt,omitzero"` // date du contenu d'origine, quand la source la donne (Reddit)
	// Le tri par l'IA ne fait que suggérer : seul l'utilisateur change Status
	// (sauf les brouillons automatiques, qui passent le contenu en « drafted »).
	Suggestion string     `json:"suggestion,omitempty"` // keep | skip
	TriagedAt  *time.Time `json:"triagedAt,omitempty"`
}

// ViewsAvailable : comme Metrics.ViewsAvailable.
func (it *Item) ViewsAvailable() bool { return it.ViewsKnown || it.Views > 0 }

const (
	SuggestKeep = "keep"
	SuggestSkip = "skip"
)

type Learning struct {
	ID            string     `json:"id"`
	Account       string     `json:"account"` // vide = tous les comptes
	Text          string     `json:"text"`
	CreatedAt     time.Time  `json:"createdAt"`
	SynthesizedAt *time.Time `json:"synthesizedAt,omitempty"` // relu par une synthèse des retours
	Source        string     `json:"source,omitempty"`        // edit | rewrite | reject | manual
	Category      string     `json:"category,omitempty"`      // fond | ton | longueur | fait | timing | visuel | autre
	Ignored       bool       `json:"ignored,omitempty"`       // « ne pas apprendre »
	PostID        string     `json:"postId,omitempty"`
	Before        string     `json:"before,omitempty"` // correction : texte de l'IA
	After         string     `json:"after,omitempty"`  // correction : texte du propriétaire
}

type Settings struct {
	AIProvider string `json:"aiProvider"` // anthropic | claude-code | codex | gemini (vide = détection)
	Model      string `json:"model"`      // vide = modèle par défaut du fournisseur
	Effort     string `json:"effort"`

	// Sources : actualités des sources primaires et relevés (vide ou 0 = défaut).
	NewsPrompt          string `json:"newsPrompt,omitempty"`          // consigne des brouillons de news
	NewsQuietMinutes    int    `json:"newsQuietMinutes,omitempty"`    // attente que le fil se calme (4)
	NewsMaxAgeHours     int    `json:"newsMaxAgeHours,omitempty"`     // âge maximum d'une actualité (12)
	NewsMaxPerDay       int    `json:"newsMaxPerDay,omitempty"`       // actualités rédigées par jour et par compte (8)
	SourcesEveryMinutes int    `json:"sourcesEveryMinutes,omitempty"` // relevé du changelog et des étoiles (60)

	Competitors    []string `json:"competitors"`   // noms jamais publiés
	BannedPhrases  []string `json:"bannedPhrases"` // expressions interdites
	MinGapMinutes  int      `json:"minGapMinutes"` // écart minimal entre deux posts d'un compte
	TriageMinScore float64  `json:"triageMinScore"`
	MaxItemsPerRun int      `json:"maxItemsPerRun"`
	Onboarded      bool     `json:"onboarded"`
	// Dernière visite de la veille : les contenus récupérés après sont « Nouveau ».
	// Stockée côté serveur pour rester juste d'un navigateur à l'autre.
	WatchSeenAt *time.Time `json:"watchSeenAt,omitempty"`

	// Affiner l'IA, pour tous les comptes.
	Rules           []string   `json:"rules,omitempty"`          // règles d'écriture communes
	PostTypes       []PostType `json:"postTypes,omitempty"`      // types de posts communs
	Prompts         AIPrompts  `json:"prompts,omitzero"`         // consignes communes par demande
	AutoSynthesis   bool       `json:"autoSynthesis"`            // synthèse hebdomadaire des retours
	RuleReviewDays  int        `json:"ruleReviewDays,omitempty"` // échéance de réexamen des règles en place (0 = 90 jours)
	LastSynthesisAt *time.Time `json:"lastSynthesisAt,omitempty"`
	// Apprendre des statistiques : analyse hebdomadaire des performances,
	// désactivée par défaut, et date de la dernière analyse (pour l'affichage ;
	// elle ne commande le déclenchement que pour un ancien data.json, sans
	// PerfState).
	AutoPerfAnalysis   bool       `json:"autoPerfAnalysis"`
	LastPerfAnalysisAt *time.Time `json:"lastPerfAnalysisAt,omitempty"`
	// État de l'analyse des performances de chaque compte (clé : nom du
	// compte en minuscules), tenu par le serveur : un compte ne déclenche ni
	// ne retarde l'analyse d'un autre.
	PerfState map[string]PerfAccountState `json:"perfState,omitempty"`

	// Campagnes de réponses : consigne des commentaires (vide = défaut).
	CommentsPrompt string `json:"commentsPrompt,omitempty"`
}

// PerfAccountState : suivi de l'analyse des performances d'un compte.
type PerfAccountState struct {
	// Dernier passage réussi : appel IA abouti, ou passage sans appel IA
	// faute de données, de signal ou de place sous le plafond.
	LastAt time.Time `json:"lastAt,omitzero"`
	// Échecs consécutifs de l'appel IA, remis à zéro par un passage réussi.
	Failures int `json:"failures,omitempty"`
	// Pas de nouvel essai automatique avant cette date (attente croissante
	// après un échec, voir perfRetryDelay).
	NextAt time.Time `json:"nextAt,omitzero"`
}

// Auth protège le studio web : mot de passe (PBKDF2) et sessions (hachées).
type Auth struct {
	PasswordHash string    `json:"passwordHash,omitempty"`
	Salt         string    `json:"salt,omitempty"`
	Iterations   int       `json:"iterations,omitempty"`
	SetupCode    string    `json:"setupCode,omitempty"` // code à usage unique pour créer le mot de passe
	Sessions     []Session `json:"sessions,omitempty"`
}

type Session struct {
	Hash    string    `json:"hash"`
	Expires time.Time `json:"expires"`
}

type LogEntry struct {
	At      time.Time `json:"at"`
	Level   string    `json:"level"`
	Message string    `json:"message"`
}

type Data struct {
	Version  int        `json:"version"`
	Settings Settings   `json:"settings"`
	Accounts []*Account `json:"accounts"`
	Posts    []*Post    `json:"posts"`
	Items    []*Item    `json:"items"`
	// campagnes de réponses et posts qu'elles ont trouvés
	Campaigns  []*Campaign  `json:"campaigns,omitempty"`
	Candidates []*Candidate `json:"candidates,omitempty"`
	// boîte de réception : réponses reçues sur les posts du compte et suivi des lectures
	Inbox      []*InboxEntry          `json:"inbox,omitempty"`
	InboxState map[string]*InboxState `json:"inboxState,omitempty"`
	Learnings  []Learning             `json:"learnings"`
	// règles tirées des retours par la synthèse
	RuleProposals []*RuleProposal `json:"ruleProposals,omitempty"`
	// banque d'idées de posts originaux
	Ideas []*Idea `json:"ideas,omitempty"`
	// suivi quotidien des abonnés (comptes dont le backend les renvoie)
	Followers []FollowerSample `json:"followers,omitempty"`
	// FollowersTriedAt : dernière tentative de relevé des abonnés par compte
	// (réussie ou non), pour ne pas rappeler le backend en boucle en cas d'échec.
	FollowersTriedAt map[string]time.Time `json:"followersTriedAt,omitempty"`
	Log              []LogEntry           `json:"log"`
	Auth             Auth                 `json:"auth"`
	// essais IA automatiques restés sans résultat (aitries.go)
	AITries map[string]AITry `json:"aiTries,omitempty"`
}

func defaultSettings() Settings {
	return Settings{
		Effort:         "medium",
		MinGapMinutes:  60,
		TriageMinScore: 6,
		MaxItemsPerRun: 40,
	}
}

// Store est partagé entre processus (CLI, `run`, `serve`) : un verrou de
// fichier (flock) sérialise les écritures et chaque accès relit le fichier
// s'il a changé sur disque.
type Store struct {
	path    string
	lock    *os.File
	mu      sync.Mutex
	data    *Data
	modTime time.Time
	// unsaved : data.json est à réécrire, même si plus rien ne change. Posé
	// par une écriture ratée, un fichier absent ou une migration à la
	// relecture ; levé seulement par une écriture réussie.
	unsaved bool
	// drops : fois où des changements en mémoire, pas encore écrits, ont été
	// remplacés par un data.json qu'un autre processus a écrit.
	drops int
	// sum : empreinte du contenu de data.json, tel que lu ou écrit en dernier.
	sum [sha256.Size]byte
	// noFsync saute le fsync des écritures de ce Store. Faux par défaut
	// (durable) ; non exporté, aucune variable d'environnement ni drapeau :
	// seuls des tests de simulation sur 24 h le posent.
	noFsync bool
	// backupDown : la sauvegarde du jour échoue (voir dailyBackup).
	backupDown bool
	// logf écrit dans le journal du processus (sortie d'erreur).
	logf func(format string, args ...any)
}

// stderrLogf écrit une ligne sur la sortie d'erreur.
func stderrLogf(format string, args ...any) {
	fmt.Fprintf(os.Stderr, "xgrowth : "+format+"\n", args...)
}

// writeFile écrit path comme writeFileDurable, sauf si noFsync est posé.
func (s *Store) writeFile(path string, b []byte) error {
	return writeFileAtomic(path, b, !s.noFsync)
}

func homeDir() string {
	if h := os.Getenv("XGROWTH_HOME"); h != "" {
		return h
	}
	h, err := os.UserHomeDir()
	if err != nil {
		return ".xgrowth"
	}
	return filepath.Join(h, ".xgrowth")
}

func OpenStore(dir string) (*Store, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	s := &Store{path: filepath.Join(dir, "data.json"), logf: stderrLogf}
	lf, err := os.OpenFile(filepath.Join(dir, ".lock"), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	s.lock = lf
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.flock(syscall.LOCK_EX); err != nil {
		return nil, err
	}
	defer s.flock(syscall.LOCK_UN)
	if err := s.reload(); err != nil {
		return nil, err
	}
	if s.data == nil {
		s.data = &Data{Version: dataVersion, Settings: defaultSettings()}
		return s, s.save()
	}
	if b, err := os.ReadFile(s.path); err == nil {
		var head struct {
			Version int `json:"version"`
		}
		// la migration a eu lieu en mémoire : on l'écrit tout de suite
		if json.Unmarshal(b, &head) == nil && head.Version < dataVersion {
			if err := s.save(); err != nil {
				return nil, err
			}
		}
	}
	return s, nil
}

// Dir est le dossier de données de ce studio.
func (s *Store) Dir() string { return filepath.Dir(s.path) }

// Drops est le nombre de fois où des changements en mémoire ont été perdus.
func (s *Store) Drops() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.drops
}

func (s *Store) flock(how int) error { return syscall.Flock(int(s.lock.Fd()), how) }

// reload relit data.json s'il a été modifié par un autre processus.
func (s *Store) reload() error {
	st, err := os.Stat(s.path)
	if errors.Is(err, os.ErrNotExist) {
		s.unsaved = true
		return nil
	}
	if err != nil {
		return err
	}
	if s.data != nil && st.ModTime().Equal(s.modTime) {
		return nil
	}
	b, err := os.ReadFile(s.path)
	if err != nil {
		return err
	}
	d := &Data{}
	if err := json.Unmarshal(b, d); err != nil {
		return fmt.Errorf("data.json illisible : %w", err)
	}
	if d.Settings.MinGapMinutes == 0 && d.Settings.MaxItemsPerRun == 0 {
		d.Settings = defaultSettings()
	}
	if s.data != nil && s.unsaved {
		s.drops++
	}
	if migrate(d) {
		s.unsaved = true
	}
	s.data, s.modTime, s.sum = d, st.ModTime(), sha256.Sum256(b)
	return nil
}

const dataVersion = 3

// migrate met à jour un data.json écrit par une version précédente.
// Renvoie true si quelque chose a changé.
func migrate(d *Data) bool {
	if d.Version >= dataVersion {
		return false
	}
	if d.Version < 2 {
		// Avant la v2, le tri automatique déplaçait seul les contenus en
		// « ignorés » (et en « gardés »). Il ne fait désormais que suggérer :
		// les contenus écartés par l'IA reviennent « à trier ».
		for _, it := range d.Items {
			if it.Score <= 0 || it.TriagedAt != nil {
				continue
			}
			t := it.FetchedAt
			it.TriagedAt = &t
			switch it.Status {
			case ItemIgnored:
				it.Status, it.Suggestion = ItemPending, SuggestSkip
			case ItemKept, ItemDrafted:
				it.Suggestion = SuggestKeep
			}
		}
	}
	if d.Version < 3 {
		// v3 : échéance de réexamen et exemples des règles apprises, sans
		// rien désactiver ni retirer.
		migrateRules(d)
	}
	d.Version = dataVersion
	return true
}

// save écrit data.json, même si rien n'a changé.
func (s *Store) save() error { return s.write(false) }

// saveIfChanged est save, sans l'écriture quand data.json a déjà ce contenu et
// qu'aucune écriture n'est due. À appeler sous le verrou, après reload.
func (s *Store) saveIfChanged() error { return s.write(true) }

// write écrit data.json. Tant que ce n'est pas fait, l'écriture reste due.
func (s *Store) write(skipSame bool) error {
	owed := s.unsaved
	s.unsaved = true
	b, err := json.MarshalIndent(s.data, "", "  ")
	if err != nil {
		return err
	}
	sum := sha256.Sum256(b)
	if skipSame && !owed && sum == s.sum {
		s.unsaved = false
		s.dailyBackup()
		return nil
	}
	if err := s.writeFile(s.path, b); err != nil {
		return err
	}
	if st, err := os.Stat(s.path); err == nil {
		s.modTime = st.ModTime()
	}
	s.unsaved, s.sum = false, sum
	s.dailyBackup()
	return nil
}

// dailyBackup fait la sauvegarde du jour si elle manque. Un échec n'invalide
// pas l'écriture principale. Appelée aussi quand data.json n'est pas réécrit :
// un studio au repos garde sa sauvegarde quotidienne. Une sauvegarde en échec
// est réessayée à chaque appel ; le journal du processus ne le dit qu'au début
// de la panne et à son retour, sans chemin de fichier.
func (s *Store) dailyBackup() {
	err := backupIfDue(filepath.Dir(s.path), time.Now())
	if down := err != nil; down != s.backupDown {
		s.backupDown = down
		if down {
			s.logf("sauvegarde du jour impossible (%s), nouvel essai à chaque passage", errnoText(err))
		} else {
			s.logf("sauvegarde du jour rétablie")
		}
	}
}

// errnoText : la cause donnée par le système (« no space left on device »), sans
// le chemin que contient l'erreur complète.
func errnoText(err error) string {
	var no syscall.Errno
	if errors.As(err, &no) {
		return no.Error()
	}
	return "cause inconnue"
}

// View donne un accès en lecture sous verrou.
func (s *Store) View(fn func(d *Data)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	_ = s.flock(syscall.LOCK_SH)
	defer s.flock(syscall.LOCK_UN)
	_ = s.reload()
	fn(s.data)
}

// Update applique fn et sauvegarde si fn ne renvoie pas d'erreur. Si fn
// échoue, rien ne change, ni en mémoire ni sur le disque. Si fn réussit et que
// l'écriture échoue (disque plein, droits), Update renvoie l'erreur mais garde
// le nouvel état en mémoire : la prochaine écriture réussie l'enregistre avec
// la sienne. Pendant ce temps, la mémoire est en avance sur le disque (constat
// A5 du premier audit) : c'est voulu. Le studio se souvient ainsi de ce qu'il
// a fait (post envoyé sur X, relevé de veille, analyse et son attente après
// une panne de l'IA) et ne le refait pas tant que le disque refuse l'écriture.
// Ce qui n'est qu'en mémoire est perdu si le processus s'arrête avant une
// écriture réussie. Le planificateur réessaie cette écriture à chaque passage
// (SaveFailing), sans rejouer fn ; l'Update suivant la réessaie aussi, même si
// sa fonction ne change rien. Hors de ce cas, un Update qui ne change rien
// n'écrit pas data.json.
func (s *Store) Update(fn func(d *Data) error) error { return s.update(fn, true) }

// Reserve est Update pour ce qui précède une action externe (réservation d'un
// post avant son envoi) : si l'écriture échoue, rien ne change en mémoire non
// plus. L'action n'a pas lieu, le post reste donc tel qu'il était. Reserve écrit
// toujours : l'action attend une écriture réussie, même sans changement.
func (s *Store) Reserve(fn func(d *Data) error) error { return s.update(fn, false) }

// SaveFailing dit si le disque refuse l'écriture. S'il reste quelque chose à
// écrire (unsaved), data.json est réécrit : une réussite enregistre du même
// coup ce qui n'était qu'en mémoire. Sinon un petit fichier suffit à l'essai
// (probeWrite). Un disque presque plein peut accepter ce petit fichier et
// refuser data.json : la première écriture ratée pose unsaved, et l'essai
// suivant porte sur data.json lui-même.
func (s *Store) SaveFailing() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.flock(syscall.LOCK_EX); err != nil {
		return true
	}
	defer s.flock(syscall.LOCK_UN)
	if err := s.reload(); err != nil {
		return true
	}
	if s.unsaved {
		return s.save() != nil
	}
	if err := probeWrite(s.path, !s.noFsync); err != nil {
		return true
	}
	s.dailyBackup()
	return false
}

func (s *Store) update(fn func(d *Data) error, keepOnSaveError bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.flock(syscall.LOCK_EX); err != nil {
		return err
	}
	defer s.flock(syscall.LOCK_UN)
	if err := s.reload(); err != nil {
		return err
	}
	// travaille sur une copie : si fn échoue, rien n'est modifié en mémoire
	work := s.data.Clone()
	if work == nil {
		work = &Data{}
	}
	if err := fn(work); err != nil {
		return err
	}
	prev := s.data
	s.data = work
	if keepOnSaveError {
		return s.saveIfChanged()
	}
	err := s.save()
	if err != nil {
		s.data = prev
	}
	return err
}

// Snapshot renvoie une copie profonde pour la lire sans verrou.
func (s *Store) Snapshot() *Data {
	s.mu.Lock()
	defer s.mu.Unlock()
	_ = s.flock(syscall.LOCK_SH)
	defer s.flock(syscall.LOCK_UN)
	_ = s.reload()
	if s.data == nil {
		return &Data{}
	}
	return s.data.Clone()
}

func newID(prefix string) string {
	b := make([]byte, 5)
	_, _ = rand.Read(b)
	return prefix + "_" + hex.EncodeToString(b)
}

func (d *Data) Account(name string) *Account {
	for _, a := range d.Accounts {
		if strings.EqualFold(a.Name, name) {
			return a
		}
	}
	return nil
}

func (d *Data) Post(id string) *Post {
	for _, p := range d.Posts {
		if p.ID == id {
			return p
		}
	}
	return nil
}

func (d *Data) Item(id string) *Item {
	for _, it := range d.Items {
		if it.ID == id {
			return it
		}
	}
	return nil
}

func (d *Data) HasItemTweet(account, tweetID string) bool {
	for _, it := range d.Items {
		if it.Account == account && it.TweetID == tweetID {
			return true
		}
	}
	return false
}

func (d *Data) AddLog(level, format string, args ...any) {
	d.Log = append(d.Log, LogEntry{At: time.Now().UTC(), Level: level, Message: fmt.Sprintf(format, args...)})
	if len(d.Log) > 500 {
		d.Log = d.Log[len(d.Log)-500:]
	}
}

// LearningsFor renvoie les derniers retours applicables à un compte.
func (d *Data) LearningsFor(account string, max int) []Learning {
	var out []Learning
	for i := len(d.Learnings) - 1; i >= 0 && len(out) < max; i-- {
		l := d.Learnings[i]
		if l.Ignored {
			continue
		}
		if l.Account == "" || strings.EqualFold(l.Account, account) {
			out = append(out, l)
		}
	}
	return out
}

// RecentPublished renvoie les derniers posts publiés d'un compte (plus récent d'abord).
func (d *Data) RecentPublished(account string, max int) []*Post {
	var ps []*Post
	for _, p := range d.Posts {
		if p.Account == account && p.Status == StatusPublished && p.PublishedAt != nil {
			ps = append(ps, p)
		}
	}
	sort.Slice(ps, func(i, j int) bool { return ps[i].PublishedAt.After(*ps[j].PublishedAt) })
	if len(ps) > max {
		ps = ps[:max]
	}
	return ps
}

// TopPerformers renvoie les posts publiés avec le meilleur engagement.
func (d *Data) TopPerformers(account string, max int) []*Post {
	var ps []*Post
	for _, p := range d.Posts {
		if p.Account == account && p.Status == StatusPublished && p.Metrics != nil && p.Metrics.Views > 0 {
			ps = append(ps, p)
		}
	}
	sort.Slice(ps, func(i, j int) bool { return ps[i].Metrics.EngagementRate > ps[j].Metrics.EngagementRate })
	if len(ps) > max {
		ps = ps[:max]
	}
	return ps
}

// RemoveAccount supprime le compte et son état d'analyse (Settings.PerfState) :
// un compte recréé sous le même nom repart de zéro, sans hériter de l'ancienne
// date ni de l'ancien délai d'attente. Un ancien data.json n'a pas d'état par
// compte : avant la suppression, les comptes existants reprennent la date
// globale (perfSeedState), sinon le compte recréé la retrouverait. S'il ne
// reste aucun état après la suppression, la date globale est remise à nil.
// Le nom se compare sans tenir compte de la casse.
func (d *Data) RemoveAccount(name string) error {
	for i, a := range d.Accounts {
		if strings.EqualFold(a.Name, name) {
			perfSeedState(d)
			d.Accounts = append(d.Accounts[:i], d.Accounts[i+1:]...)
			delete(d.Settings.PerfState, perfKey(a.Name))
			for _, kind := range []string{aiTriage, aiNews, aiSynthesis, aiPerf} {
				delete(d.AITries, aiQueueKey(kind, a.Name))
			}
			for _, it := range d.Items {
				if strings.EqualFold(it.Account, a.Name) {
					d.clearItemAITries(it.ID)
				}
			}
			for _, l := range d.Learnings {
				if strings.EqualFold(l.Account, a.Name) {
					delete(d.AITries, aiKey(aiSynthesis, l.ID))
				}
			}
			if len(d.Settings.PerfState) == 0 {
				d.Settings.LastPerfAnalysisAt = nil
			}
			return nil
		}
	}
	return fmt.Errorf("compte %q inconnu", name)
}

// ---------------------------------------------------------------- plateformes

const (
	PlatformX        = "x"
	PlatformLinkedIn = "linkedin"
)

// linkedinLines : les lignes éditoriales d'Allan sur LinkedIn.
var linkedinLines = []string{"perso", "kinflux", "allan-drdrt"}

func validLinkedInLine(l string) bool {
	for _, x := range linkedinLines {
		if x == l {
			return true
		}
	}
	return false
}

// isLinkedIn : le compte publie sur LinkedIn (tout autre compte est un compte X).
func isLinkedIn(a *Account) bool { return a != nil && a.Platform == PlatformLinkedIn }

// ---------------------------------------------------------------- copie profonde

func clonePtr[T any](p *T) *T {
	if p == nil {
		return nil
	}
	v := *p
	return &v
}

func cloneSettings(s Settings) Settings {
	s.Competitors = slices.Clone(s.Competitors)
	s.BannedPhrases = slices.Clone(s.BannedPhrases)
	s.WatchSeenAt = clonePtr(s.WatchSeenAt)
	s.Rules = slices.Clone(s.Rules)
	s.PostTypes = slices.Clone(s.PostTypes)
	s.LastSynthesisAt = clonePtr(s.LastSynthesisAt)
	s.LastPerfAnalysisAt = clonePtr(s.LastPerfAnalysisAt)
	s.PerfState = maps.Clone(s.PerfState)
	return s
}

func cloneAccount(a Account) Account {
	a.Slots = slices.Clone(a.Slots)
	a.Topics = slices.Clone(a.Topics)
	a.Watch = slices.Clone(a.Watch)
	a.Sources.Reddit.Subs = slices.Clone(a.Sources.Reddit.Subs)
	a.Sources.Reddit.Keywords = slices.Clone(a.Sources.Reddit.Keywords)
	a.Sources.Reddit.Warmup = clonePtr(a.Sources.Reddit.Warmup)
	a.Sources.Reddit.ChildNames = slices.Clone(a.Sources.Reddit.ChildNames)
	a.Examples = slices.Clone(a.Examples)
	a.PostTypes = slices.Clone(a.PostTypes)
	a.Ideas.Themes = slices.Clone(a.Ideas.Themes)
	a.Timing.Jitter = clonePtr(a.Timing.Jitter)
	a.PausedAt = clonePtr(a.PausedAt)
	return a
}

func clonePost(p Post) Post {
	p.HandledAt = clonePtr(p.HandledAt)
	p.ScheduledAt = clonePtr(p.ScheduledAt)
	p.ValidatedAt = clonePtr(p.ValidatedAt)
	p.PublishedAt = clonePtr(p.PublishedAt)
	p.History = slices.Clone(p.History)
	p.Metrics = clonePtr(p.Metrics)
	p.TicCheckedAt = clonePtr(p.TicCheckedAt)
	p.Tics = slices.Clone(p.Tics)
	p.Warnings = slices.Clone(p.Warnings)
	if p.Reddit != nil {
		r := *p.Reddit
		r.ChildNames = slices.Clone(r.ChildNames)
		p.Reddit = &r
	}
	return p
}

func cloneItem(it Item) Item {
	it.TriagedAt = clonePtr(it.TriagedAt)
	return it
}

func cloneCampaign(c Campaign) Campaign {
	if c.Pains != nil {
		pains := make([]Pain, len(c.Pains))
		for i, p := range c.Pains {
			p.Searches = slices.Clone(p.Searches)
			p.Matches = slices.Clone(p.Matches)
			p.NonMatches = slices.Clone(p.NonMatches)
			pains[i] = p
		}
		c.Pains = pains
	}
	return c
}

func cloneCandidate(c Candidate) Candidate {
	c.DraftedAt = clonePtr(c.DraftedAt)
	return c
}

func cloneInboxEntry(e InboxEntry) InboxEntry {
	return e
}

func cloneRuleProposal(r RuleProposal) RuleProposal {
	r.Evidence = slices.Clone(r.Evidence)
	r.Signals = slices.Clone(r.Signals)
	r.DecidedAt = clonePtr(r.DecidedAt)
	r.ReviewAt = clonePtr(r.ReviewAt)
	r.Examples = slices.Clone(r.Examples)
	return r
}

func cloneIdea(i Idea) Idea {
	i.DecidedAt = clonePtr(i.DecidedAt)
	return i
}

func clonePtrSlice[T any](in []*T, fn func(T) T) []*T {
	if in == nil {
		return nil
	}
	out := make([]*T, len(in))
	if len(in) == 0 {
		return out
	}
	buf := make([]T, len(in))
	for i, x := range in {
		if x == nil {
			continue
		}
		buf[i] = fn(*x)
		out[i] = &buf[i]
	}
	return out
}

// Clone renvoie une copie profonde de Data sans sérialisation JSON.
func (d *Data) Clone() *Data {
	if d == nil {
		return nil
	}
	out := &Data{
		Version:          d.Version,
		Settings:         cloneSettings(d.Settings),
		Accounts:         clonePtrSlice(d.Accounts, cloneAccount),
		Posts:            clonePtrSlice(d.Posts, clonePost),
		Items:            clonePtrSlice(d.Items, cloneItem),
		Campaigns:        clonePtrSlice(d.Campaigns, cloneCampaign),
		Candidates:       clonePtrSlice(d.Candidates, cloneCandidate),
		Inbox:            clonePtrSlice(d.Inbox, cloneInboxEntry),
		RuleProposals:    clonePtrSlice(d.RuleProposals, cloneRuleProposal),
		Ideas:            clonePtrSlice(d.Ideas, cloneIdea),
		Followers:        slices.Clone(d.Followers),
		FollowersTriedAt: maps.Clone(d.FollowersTriedAt),
		Log:              slices.Clone(d.Log),
		Auth:             d.Auth,
		AITries:          maps.Clone(d.AITries),
	}
	out.Auth.Sessions = slices.Clone(d.Auth.Sessions)
	if d.InboxState != nil {
		m := make(map[string]*InboxState, len(d.InboxState))
		for k, v := range d.InboxState {
			if v == nil {
				m[k] = nil
				continue
			}
			cp := *v
			cp.PostAt = maps.Clone(v.PostAt)
			m[k] = &cp
		}
		out.InboxState = m
	}
	if d.Learnings != nil {
		ls := make([]Learning, len(d.Learnings))
		for i, l := range d.Learnings {
			l.SynthesizedAt = clonePtr(l.SynthesizedAt)
			ls[i] = l
		}
		out.Learnings = ls
	}
	return out
}
