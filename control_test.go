package main

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"
)

// scheduled : un post validé dont l'heure est déjà passée.
func (e *env) due(t *testing.T, text string) *Post {
	t.Helper()
	at := e.now.Add(-time.Minute)
	p, err := e.st.Validate(e.draft(t, text).ID, "allan", &at, false)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

// Un compte en pause n'est pas publié, la pause survit au redémarrage, la
// reprise publie.
func TestPausedAccountIsNotPublished(t *testing.T) {
	ctx := context.Background()
	e := newEnv(t)
	p := e.due(t, "Post fictif d'un compte en pause")
	if _, err := e.st.SetPaused("main", true); err != nil {
		t.Fatal(err)
	}
	if r := e.st.PublishDue(ctx); len(r) != 0 || len(e.x.posted) != 0 {
		t.Fatalf("un compte en pause a été publié : %v %d", r, len(e.x.posted))
	}
	// redémarrage : même dossier de données, nouveau Store et nouveau Studio
	store2, err := OpenStore(e.st.store.Dir())
	if err != nil {
		t.Fatal(err)
	}
	st2 := NewStudio(store2)
	st2.backendFor = func(*Account) (XBackend, error) { return e.x, nil }
	st2.now = func() time.Time { return e.now }
	if !store2.Snapshot().Account("main").Paused {
		t.Fatal("la pause n'a pas survécu au redémarrage")
	}
	if st2.PublishDue(ctx); len(e.x.posted) != 0 {
		t.Fatal("publié après redémarrage alors que le compte est en pause")
	}
	if got := store2.Snapshot().Post(p.ID); got.Status != StatusValidated && got.Status != StatusScheduled {
		t.Fatalf("le post en pause a changé de statut : %s", got.Status)
	}
	// l'enregistrement du formulaire du compte ne lève pas la pause
	acc := *store2.Snapshot().Account("main")
	acc.Paused = false
	if err := st2.SaveAccount(&acc); err != nil {
		t.Fatal(err)
	}
	if !store2.Snapshot().Account("main").Paused {
		t.Fatal("SaveAccount a levé la pause")
	}
	if _, err := st2.SetPaused("main", false); err != nil {
		t.Fatal(err)
	}
	st2.PublishDue(ctx)
	if len(e.x.posted) != 1 || store2.Snapshot().Post(p.ID).Status != StatusPublished {
		t.Fatal("la reprise doit publier le post en retard")
	}
}

func TestPausePostLateButNotAnAlert(t *testing.T) {
	e := newEnv(t)
	e.due(t, "Retard voulu")
	_, _ = e.st.SetPaused("main", true)
	e.now = e.now.Add(time.Hour)
	r := e.st.ControlReport(e.st.store.Snapshot())
	if len(r.Late) != 1 || !r.Late[0].Paused {
		t.Fatalf("retard attendu, marqué en pause : %+v", r.Late)
	}
	// seules les boucles jamais passées comptent ici (2) : le retard en pause non
	if r.Attention != 2 {
		t.Fatalf("attention = %d, attendu 2 (boucles jamais passées)", r.Attention)
	}
}

// Un envoi au résultat incertain n'est jamais relancé automatiquement.
func TestUncertainSendIsNeverRetried(t *testing.T) {
	ctx := context.Background()
	e := newEnv(t)
	p := e.due(t, "Post fictif au résultat incertain")
	calls := 0
	e.st.backendFor = func(*Account) (XBackend, error) { return &uncertainX{fakeX: e.x, calls: &calls}, nil }
	r := e.st.PublishDue(ctx)
	got := e.st.store.Snapshot().Post(p.ID)
	if got.Status != StatusUncertain || len(r) != 1 || r[0].Status != StatusUncertain {
		t.Fatalf("statut %s, résultat %+v", got.Status, r)
	}
	// plus tard, des dizaines de passes, même après le délai d'envoi bloqué
	for i := 0; i < 5; i++ {
		e.now = e.now.Add(time.Hour)
		e.st.PublishDue(ctx)
	}
	if calls != 1 {
		t.Fatalf("%d envois, attendu 1 (aucune relance automatique)", calls)
	}
	// un délai dépassé (contexte) compte aussi comme incertain
	e.x.fail = context.DeadlineExceeded
	e.st.backendFor = func(*Account) (XBackend, error) { return e.x, nil }
	q := e.due(t, "Autre post fictif, délai dépassé")
	e.st.PublishDue(ctx)
	if s := e.st.store.Snapshot().Post(q.ID).Status; s != StatusUncertain {
		t.Fatalf("délai dépassé : statut %s", s)
	}
	// un refus net reste un échec, pas un doute
	e.x.fail = errors.New("refus simulé")
	f := e.due(t, "Troisième post fictif, refusé")
	e.st.PublishDue(ctx)
	if s := e.st.store.Snapshot().Post(f.ID).Status; s != StatusFailed {
		t.Fatalf("refus net : statut %s", s)
	}
}

type uncertainX struct {
	*fakeX
	calls *int
}

func (u *uncertainX) Post(context.Context, PostRequest) (string, error) {
	*u.calls++
	return "", markUncertain(errors.New("connexion coupée après l'envoi"))
}

// Résolution : lien du post publié, ou « pas parti » confirmé ; jamais sans l'un des deux.
func TestResolveUncertainNeedsVerification(t *testing.T) {
	ctx := context.Background()
	e := newEnv(t)
	e.x.fail = context.DeadlineExceeded
	a := e.due(t, "Premier post fictif à vérifier")
	b := e.due(t, "Second post fictif à vérifier")
	e.st.PublishDue(ctx)
	e.x.fail = nil
	for _, c := range []struct {
		url     string
		notSent bool
	}{{"", false}, {"https://x.com/moi/status/1234567890", true}, {"javascript:alert(1)", false}, {"https://example.com/moi/status/1234567890", false}, {"https://x.com/moi", false}} {
		if _, err := e.st.ResolveUncertain(a.ID, c.url, c.notSent); err == nil {
			t.Fatalf("résolution acceptée sans vérification valable : %+v", c)
		}
	}
	if s := e.st.store.Snapshot().Post(a.ID).Status; s != StatusUncertain {
		t.Fatalf("un refus a changé le statut : %s", s)
	}
	// ni l'édition ni la validation ne remettent le post en route
	if _, err := e.st.Validate(a.ID, "allan", nil, true); err == nil {
		t.Fatal("un envoi incertain a été revalidé sans vérification")
	}
	got, err := e.st.ResolveUncertain(a.ID, "https://x.com/moi/status/1234567890", false)
	if err != nil || got.Status != StatusPublished || got.TweetID != "1234567890" || got.PublishedAt == nil {
		t.Fatalf("%+v %v", got, err)
	}
	if len(e.x.posted) != 0 {
		t.Fatal("la résolution par lien ne doit rien envoyer")
	}
	// pas parti : relancé à la passe suivante
	if _, err := e.st.ResolveUncertain(b.ID, "", true); err != nil {
		t.Fatal(err)
	}
	e.st.PublishDue(ctx)
	if len(e.x.posted) != 1 || e.st.store.Snapshot().Post(b.ID).Status != StatusPublished {
		t.Fatal("le post vérifié non parti doit repartir")
	}
	if _, err := e.st.ResolveUncertain(b.ID, "", true); err == nil {
		t.Fatal("un post publié ne se résout pas")
	}
}

// Un envoi resté « publishing » (arrêt du processus) passe en incertain, jamais renvoyé.
func TestStuckPublishingBecomesUncertain(t *testing.T) {
	ctx := context.Background()
	e := newEnv(t)
	p := e.due(t, "Post fictif interrompu")
	_ = e.st.store.Update(func(d *Data) error {
		x := d.Post(p.ID)
		x.Status, x.UpdatedAt = StatusPublishing, e.now.Add(-time.Hour)
		return nil
	})
	e.st.PublishDue(ctx)
	if s := e.st.store.Snapshot().Post(p.ID).Status; s != StatusUncertain || len(e.x.posted) != 0 {
		t.Fatalf("statut %s, %d envoi(s)", s, len(e.x.posted))
	}
	// un envoi en cours récent n'est pas touché
	q := e.due(t, "Post fictif en cours")
	_ = e.st.store.Update(func(d *Data) error {
		x := d.Post(q.ID)
		x.Status, x.UpdatedAt = StatusPublishing, e.now
		return nil
	})
	e.st.PublishDue(ctx)
	if s := e.st.store.Snapshot().Post(q.ID).Status; s != StatusPublishing {
		t.Fatalf("un envoi récent a été touché : %s", s)
	}
}

// Backend xapi réel, transport simulé : coupure après l'envoi = incertain,
// refus HTTP et connexion impossible = échec net.
type rtFunc func(*http.Request) (*http.Response, error)

func (f rtFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestXAPIPostErrorClassification(t *testing.T) {
	post := func(rt rtFunc) error {
		b := &xapiBackend{token: "jeton-factice", hc: &http.Client{Transport: rt}}
		_, err := b.Post(context.Background(), PostRequest{Text: "x"})
		return err
	}
	if err := post(func(*http.Request) (*http.Response, error) { return nil, errors.New("EOF") }); !isUncertain(err) {
		t.Fatalf("coupure après l'envoi : %v", err)
	}
	if err := post(func(*http.Request) (*http.Response, error) { return nil, context.DeadlineExceeded }); !isUncertain(err) {
		t.Fatalf("délai dépassé : %v", err)
	}
	if err := post(func(*http.Request) (*http.Response, error) {
		return nil, &net.OpError{Op: "dial", Err: errors.New("connexion refusée")}
	}); err == nil || isUncertain(err) {
		t.Fatalf("connexion impossible : %v", err)
	}
	if err := post(func(*http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 403, Body: http.NoBody, Header: http.Header{}}, nil
	}); err == nil || isUncertain(err) || !strings.Contains(err.Error(), "HTTP 403") {
		t.Fatalf("refus HTTP : %v", err)
	}
}

// Détection des retards, des passages trop anciens et des connexions.
func TestControlReportLateLoopsAndConnections(t *testing.T) {
	e := newEnv(t)
	_ = e.st.store.Update(func(d *Data) error { d.Settings.MinGapMinutes = 1; d.Account("main").DailyLimit = 10; return nil })
	// planifié dans le futur : pas en retard ; à 2 min : toléré ; à 30 min : en retard
	at := func(text string, d time.Duration) *Post {
		p, err := e.st.Validate(e.draft(t, text).ID, "allan", nil, true)
		if err != nil {
			t.Fatal(err)
		}
		when := e.now.Add(d)
		_ = e.st.store.Update(func(x *Data) error { x.Post(p.ID).ScheduledAt = &when; return nil })
		return p
	}
	f, n, o := at("Post fictif futur", time.Hour), at("Post fictif tout juste échu", -2*time.Minute), at("Post fictif en retard", -30*time.Minute)
	r := e.st.ControlReport(e.st.store.Snapshot())
	if len(r.Late) != 1 || r.Late[0].ID != o.ID || r.Late[0].LateMin != 30 {
		t.Fatalf("retards : %+v (futur %s, échu %s)", r.Late, f.ID, n.ID)
	}
	if r.OK {
		t.Fatal("tout ne tourne pas : OK ne doit pas être vrai")
	}
	// jamais de passage : alerte ; un passage récent : calme ; ancien : alerte
	for _, l := range r.Loops {
		if !l.Stale || l.LastAt != nil {
			t.Fatalf("boucle sans passage : %+v", l)
		}
	}
	e.st.every = time.Minute
	e.st.recordLoop(schedulerLoopPublish, e.st.now())
	e.st.recordLoop(schedulerLoopAI, e.st.now())
	for _, l := range e.st.ControlReport(e.st.store.Snapshot()).Loops {
		if l.Stale || l.LastAt == nil {
			t.Fatalf("passage récent jugé ancien : %+v", l)
		}
	}
	e.now = e.now.Add(6 * time.Minute)
	for _, l := range e.st.ControlReport(e.st.store.Snapshot()).Loops {
		if !l.Stale {
			t.Fatalf("passage de 6 minutes non signalé : %+v", l)
		}
	}
	// l'état des passages est sur disque : il survit au redémarrage
	if _, err := os.Stat(e.st.loopsPath()); err != nil {
		t.Fatal(err)
	}
	// connexions : xapi sans jeton = à renouveler ; agentx = non suivi
	t.Setenv("X_USER_TOKEN", "")
	if err := e.st.SaveAccount(&Account{Name: "api", Handle: "@api", Backend: "xapi", Timezone: "UTC"}); err != nil {
		t.Fatal(err)
	}
	if err := e.st.SaveAccount(&Account{Name: "cli", Handle: "@cli", Backend: "agentx", Timezone: "UTC"}); err != nil {
		t.Fatal(err)
	}
	r = e.st.ControlReport(e.st.store.Snapshot())
	if len(r.Connections) != 1 || r.Connections[0].Account != "api" || r.Connections[0].State != "missing" {
		t.Fatalf("connexions : %+v", r.Connections)
	}
	if len(r.Unmonitored) != 1 || r.Unmonitored[0] != "cli" {
		t.Fatalf("non suivis : %+v", r.Unmonitored)
	}
}

func TestControlReportListsUncertain(t *testing.T) {
	ctx := context.Background()
	e := newEnv(t)
	e.x.fail = context.DeadlineExceeded
	p := e.due(t, "Post fictif incertain")
	e.st.PublishDue(ctx)
	r := e.st.ControlReport(e.st.store.Snapshot())
	if len(r.Uncertain) != 1 || r.Uncertain[0].ID != p.ID || len(r.Late) != 0 {
		t.Fatalf("%+v", r)
	}
}

// Les deux boucles de loops.go notent chacune leur dernier passage, via endLoop.
func TestControlTickRecordsEachLoop(t *testing.T) {
	e := newEnv(t)
	e.st.every = time.Minute
	e.st.TickPublish(context.Background())
	byName := map[string]LoopHealth{}
	for _, l := range e.st.ControlReport(e.st.store.Snapshot()).Loops {
		byName[l.Name] = l
	}
	if byName[schedulerLoopPublish].LastAt == nil || byName[schedulerLoopPublish].Stale {
		t.Fatalf("passage publication non noté : %+v", byName[schedulerLoopPublish])
	}
	if byName[schedulerLoopAI].LastAt != nil || !byName[schedulerLoopAI].Stale {
		t.Fatalf("la boucle IA n'a pas tourné, elle doit être signalée : %+v", byName[schedulerLoopAI])
	}
}

// Quand runSchedulerLoops tourne dans le même processus et que chaque boucle a
// terminé au moins un passage, loopStatuses lit la mémoire sans relire scheduler.json.
func TestLoopStatusesInProcessUsesMemory(t *testing.T) {
	e := newEnv(t)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		runSchedulerLoops(ctx, e.st, time.Minute, nil)
		close(done)
	}()

	deadline := time.Now().Add(5 * time.Second)
	for {
		st := e.st.SchedulerStatus()
		if st[schedulerLoopPublish].LastEnd != nil && st[schedulerLoopAI].LastEnd != nil {
			break
		}
		if time.Now().After(deadline) {
			cancel()
			t.Fatal("les boucles n'ont pas terminé leur premier passage")
		}
		time.Sleep(5 * time.Millisecond)
	}

	// Écrit un fichier scheduler.json avec des horodatages futurs et un intervalle
	// distinct : si loopStatuses relisait le disque, la fusion garderait ces valeurs.
	future := e.now.Add(10 * time.Minute)
	b, err := json.Marshal(loopFile{Loops: map[string]loopPass{
		schedulerLoopPublish: {At: future, EverySec: 999},
		schedulerLoopAI:      {At: future, EverySec: 999},
	}})
	if err != nil {
		cancel()
		t.Fatal(err)
	}
	if err := os.WriteFile(e.st.loopsPath(), b, 0o600); err != nil {
		cancel()
		t.Fatal(err)
	}

	for _, l := range e.st.loopStatuses(e.now) {
		if l.Stale || l.LastAt == nil {
			cancel()
			t.Fatalf("boucle invalide en mémoire : %+v", l)
		}
		if l.EverySec != 60 || !l.LastAt.Equal(e.now.UTC()) {
			cancel()
			t.Fatalf("loopStatuses a relu le disque au lieu de la mémoire : %+v", l)
		}
	}

	cancel()
	waitFor(t, done, "runSchedulerLoops ne s'est pas arrêté")
}

// Si une boucle n'a pas encore fini son premier passage en mémoire, loopStatuses
// se rabat sur scheduler.json pour compléter l'état (ex. juste après redémarrage).
func TestLoopStatusesInProcessFallbackBeforeFirstPass(t *testing.T) {
	e := newEnv(t)
	diskAt := e.now.Add(-30 * time.Second).UTC()
	b, err := json.Marshal(loopFile{Loops: map[string]loopPass{
		schedulerLoopAI: {At: diskAt, EverySec: 60},
	}})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(e.st.loopsPath(), b, 0o600); err != nil {
		t.Fatal(err)
	}

	e.st.loopSt.mu.Lock()
	e.st.every = time.Minute
	e.st.loopSt.inProcess = true
	e.st.loopSt.mu.Unlock()
	e.st.TickPublish(context.Background())

	byName := map[string]LoopHealth{}
	for _, l := range e.st.loopStatuses(e.now) {
		byName[l.Name] = l
	}
	if byName[schedulerLoopPublish].LastAt == nil || !byName[schedulerLoopPublish].LastAt.Equal(e.now.UTC()) {
		t.Fatalf("publish attendu depuis la mémoire : %+v", byName[schedulerLoopPublish])
	}
	if byName[schedulerLoopAI].LastAt == nil || !byName[schedulerLoopAI].LastAt.Equal(diskAt) || byName[schedulerLoopAI].Stale {
		t.Fatalf("ai attendu depuis scheduler.json : %+v", byName[schedulerLoopAI])
	}
}

// Hors processus (xgrowth run + xgrowth serve --no-scheduler), inProcess est faux :
// loopStatuses lit scheduler.json écrit par l'autre processus.
func TestLoopStatusesExternalFallback(t *testing.T) {
	e := newEnv(t)
	extAt := e.now.Add(-20 * time.Second).UTC()
	b, err := json.Marshal(loopFile{Loops: map[string]loopPass{
		schedulerLoopPublish: {At: extAt, EverySec: 60},
		schedulerLoopAI:      {At: extAt, EverySec: 60},
	}})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(e.st.loopsPath(), b, 0o600); err != nil {
		t.Fatal(err)
	}

	for _, l := range e.st.loopStatuses(e.now) {
		if l.Stale || l.LastAt == nil || !l.LastAt.Equal(extAt) {
			t.Fatalf("état externe non lu : %+v", l)
		}
	}
}

// recordLoop écrit scheduler.json atomiquement sans fsync (contrairement à data.json)
// et conserve les entrées existantes dans le cache en mémoire.
func TestRecordLoopSkipsFsyncAndCachesReads(t *testing.T) {
	e := newEnv(t)
	orig := syncFile
	t.Cleanup(func() { syncFile = orig })
	var syncCalls int
	syncFile = func(f *os.File) error {
		syncCalls++
		return f.Sync()
	}

	t1 := e.now.UTC()
	t2 := e.now.Add(time.Second).UTC()
	e.st.recordLoop(schedulerLoopPublish, t1)
	e.st.recordLoop(schedulerLoopAI, t2)

	if syncCalls != 0 {
		t.Fatalf("recordLoop ne doit pas appeler fsync, obtenu %d appel(s)", syncCalls)
	}
	if _, err := os.Stat(e.st.loopsPath() + ".tmp"); !os.IsNotExist(err) {
		t.Fatalf("fichier temporaire résiduel : %v", err)
	}
	got := e.st.readLoops()
	if !got[schedulerLoopPublish].At.Equal(t1) || !got[schedulerLoopAI].At.Equal(t2) {
		t.Fatalf("scheduler.json incomplet : %+v", got)
	}
}

// Une variable d'environnement hors préfixe dans data.json est signalée comme
// invalide sans appeler os.Getenv (aucune fuite de présence entre variable
// définie et absente).
func TestControlConnectionIssuesRejectsInvalidXAPITokenEnv(t *testing.T) {
	e := newEnv(t)
	t.Setenv("DUMMY_TEST_ENV", "marker_present")
	t.Setenv("DUMMY_ABSENT_ENV", "")
	t.Setenv("X_USER_TOKEN_PERSO", "tok-perso")
	if err := e.st.store.Update(func(d *Data) error {
		d.Accounts = append(d.Accounts,
			&Account{Name: "probe-present", Handle: "probepresent", Backend: "xapi", XAPITokenEnv: "DUMMY_TEST_ENV"},
			&Account{Name: "probe-absent", Handle: "probeabsent", Backend: "xapi", XAPITokenEnv: "DUMMY_ABSENT_ENV"},
			&Account{Name: "valid-perso", Handle: "validperso", Backend: "xapi", XAPITokenEnv: "X_USER_TOKEN_PERSO"},
		)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	r := e.st.ControlReport(e.st.store.Snapshot())
	byAcc := map[string]ConnectionIssue{}
	for _, ci := range r.Connections {
		byAcc[ci.Account] = ci
	}
	for _, name := range []string{"probe-present", "probe-absent"} {
		ci, ok := byAcc[name]
		if !ok || ci.State != "invalid" {
			t.Fatalf("%s : état invalid attendu, reçu %+v (ok=%v)", name, ci, ok)
		}
	}
	for _, u := range r.Unmonitored {
		if u == "probe-present" || u == "probe-absent" {
			t.Fatalf("variable invalide exposée dans Unmonitored : %v", r.Unmonitored)
		}
	}
	foundValid := false
	for _, u := range r.Unmonitored {
		if u == "valid-perso" {
			foundValid = true
		}
	}
	if !foundValid {
		t.Fatalf("valid-perso attendu dans Unmonitored : %v", r.Unmonitored)
	}
}
