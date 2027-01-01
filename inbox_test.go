package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// replyX : un backend factice qui sait lire les réponses d'un post.
type replyX struct {
	*fakeX
	mu      sync.Mutex
	replies map[string][]Tweet // par identifiant de post
	calls   int
	asked   []int // taille demandée à chaque appel
}

func (r *replyX) Replies(_ context.Context, id string, n int) ([]Tweet, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.calls++
	r.asked = append(r.asked, n)
	return append([]Tweet(nil), r.replies[id]...), nil
}

func inboxEnv(t *testing.T, in InboxSettings) (*env, *replyX, *Post) {
	t.Helper()
	e := newEnv(t)
	x := &replyX{fakeX: e.x, replies: map[string][]Tweet{}}
	e.st.backendFor = func(*Account) (XBackend, error) { return x, nil }
	// le compte publie un post (action explicite : validation signée)
	p := e.due(t, "Mon post sur les agents")
	if res := e.st.PublishDue(context.Background()); len(res) != 1 || res[0].Status != StatusPublished {
		t.Fatalf("publication : %+v", res)
	}
	if _, err := e.st.SetInboxSettings("main", in); err != nil {
		t.Fatal(err)
	}
	p = e.st.store.Snapshot().Post(p.ID)
	return e, x, p
}

func manyReplies(from, n int) []Tweet {
	var out []Tweet
	for i := from; i < from+n; i++ {
		out = append(out, tw(fmt.Sprint(5000+i), fmt.Sprintf("user%d", i), fmt.Sprintf("Réponse numéro %d", i)))
	}
	return out
}

// Inactive par défaut : aucune lecture tant que l'utilisateur ne l'active pas.
func TestInboxOffByDefault(t *testing.T) {
	e, x, _ := inboxEnv(t, InboxSettings{})
	x.replies["1001"] = manyReplies(0, 3)
	if r := e.st.SyncInbox(context.Background(), "", false); len(r) != 0 || x.calls != 0 {
		t.Fatalf("lecture sans activation : %v, %d appels", r, x.calls)
	}
}

// Pas de doublon : deux passages, une réponse déjà ignorée qui revient, les
// propres réponses du compte et le post lui-même sont écartés.
func TestInboxNoDuplicate(t *testing.T) {
	ctx := context.Background()
	e, x, p := inboxEnv(t, InboxSettings{Enabled: true})
	own := tw("6000", "moi", "Ma propre réponse")
	root := tw(p.TweetID, "moi", p.Text)
	rootOther := tw(p.TweetID, "autre", p.Text) // même id que le post, auteur différent : écarté aussi
	x.replies[p.TweetID] = append([]Tweet{root, rootOther, own}, manyReplies(0, 3)...)
	if r := e.st.SyncInbox(ctx, "", false); len(r) != 1 || r[0].New != 3 {
		t.Fatalf("premier passage : %+v", r)
	}
	// l'une est ignorée, puis le même lot (plus une nouvelle) revient
	d := e.st.store.Snapshot()
	if _, err := e.st.SetInboxStatus(d.Inbox[0].ID, InboxIgnored); err != nil {
		t.Fatal(err)
	}
	x.replies[p.TweetID] = append(x.replies[p.TweetID], manyReplies(10, 1)...)
	e.now = e.now.Add(2 * time.Hour)
	if r := e.st.SyncInbox(ctx, "", false); len(r) != 1 || r[0].New != 1 {
		t.Fatalf("second passage : %+v", r)
	}
	// forcer ne duplique pas non plus
	e.st.SyncInbox(ctx, "", true)
	d = e.st.store.Snapshot()
	if len(d.Inbox) != 4 {
		t.Fatalf("%d entrées, 4 attendues", len(d.Inbox))
	}
	seen := map[string]bool{}
	for _, in := range d.Inbox {
		if seen[in.ReplyID] {
			t.Fatalf("doublon de %s", in.ReplyID)
		}
		seen[in.ReplyID] = true
		if in.PostText != p.Text || in.PostTweetID != p.TweetID {
			t.Fatalf("contexte du post d'origine absent : %+v", in)
		}
	}
}

// Le plafond de lectures par jour est respecté, y compris en forçant, et
// repart le lendemain.
func TestInboxDailyCap(t *testing.T) {
	ctx := context.Background()
	e, x, p := inboxEnv(t, InboxSettings{Enabled: true, DailyCap: 25})
	x.replies[p.TweetID] = manyReplies(0, 100) // le backend en renverrait beaucoup plus que le plafond
	total := 0
	for i := 0; i < 6; i++ {
		for _, r := range e.st.SyncInbox(ctx, "", true) {
			total += r.Read
		}
	}
	for _, n := range x.asked {
		if n > 25 {
			t.Fatalf("demande de %d lectures au-dessus du plafond de 25", n)
		}
	}
	if st := inboxStatus(e.st.store.Snapshot(), e.now); st[0].Read > 25 {
		t.Fatalf("lectures du jour : %d (plafond 25)", st[0].Read)
	}
	// 25 demandées au premier appel, 100 renvoyés (le backend ignore n) : le
	// compteur est atteint, plus aucun appel ensuite.
	calls := x.calls
	e.st.SyncInbox(ctx, "", true)
	if x.calls != calls {
		t.Fatal("appel après plafond atteint")
	}
	e.now = e.now.Add(24 * time.Hour)
	e.st.SyncInbox(ctx, "", true)
	if x.calls == calls {
		t.Fatal("le plafond ne repart pas le lendemain")
	}
	_ = total
}

// Un passage vide ou en échec coûte une lecture : il ne peut pas boucler.
func TestInboxEmptyCallsAreCharged(t *testing.T) {
	ctx := context.Background()
	e, x, _ := inboxEnv(t, InboxSettings{Enabled: true, DailyCap: 10})
	for i := 0; i < 5; i++ {
		e.st.SyncInbox(ctx, "", true)
	}
	if x.calls != 1 {
		t.Fatalf("%d appels sous un plafond de 10 après un appel vide (1 attendu, plafond minimal d'une page)", x.calls)
	}
}

// Fréquence réglable : pas de nouveau passage avant l'échéance, sauf demande manuelle.
func TestInboxFrequency(t *testing.T) {
	ctx := context.Background()
	e, x, _ := inboxEnv(t, InboxSettings{Enabled: true, EveryMinutes: 30})
	e.st.SyncInbox(ctx, "", false)
	e.now = e.now.Add(10 * time.Minute)
	e.st.SyncInbox(ctx, "", false)
	if x.calls != 1 {
		t.Fatalf("%d appels avant l'échéance", x.calls)
	}
	e.now = e.now.Add(25 * time.Minute)
	e.st.SyncInbox(ctx, "", false)
	if x.calls != 2 {
		t.Fatalf("%d appels après l'échéance", x.calls)
	}
	if _, err := e.st.SetInboxSettings("main", InboxSettings{Enabled: true, EveryMinutes: 5}); err == nil {
		t.Fatal("fréquence sous le minimum acceptée")
	}
}

// La récupération est dans la boucle IA, jamais dans celle de la publication.
func TestInboxRunsInAILoopOnly(t *testing.T) {
	ctx := context.Background()
	e, x, p := inboxEnv(t, InboxSettings{Enabled: true})
	x.replies[p.TweetID] = manyReplies(0, 2)
	e.st.TickPublish(ctx)
	if x.calls != 0 {
		t.Fatal("la boucle de publication a lu des réponses")
	}
	out := e.st.TickAI(ctx)
	if x.calls != 1 || out["inbox"] == nil {
		t.Fatalf("la boucle IA n'a pas lu : %d appels, %v", x.calls, out)
	}
}

// Aucune publication sans action explicite : récupérer et rédiger ne publient rien.
func TestInboxNeverPublishesByItself(t *testing.T) {
	ctx := context.Background()
	e, x, p := inboxEnv(t, InboxSettings{Enabled: true})
	x.replies[p.TweetID] = manyReplies(0, 2)
	posted := len(e.x.posted)
	e.st.TickAI(ctx)
	e.st.TickPublish(ctx)
	if len(e.x.posted) != posted {
		t.Fatal("un envoi est parti à la récupération")
	}
	// pas d'IA sans demande
	if e.ai.count() != 0 {
		t.Fatalf("%d appel(s) IA sans demande", e.ai.count())
	}
	entry := e.st.store.Snapshot().Inbox[0]
	dr, err := e.st.DraftInboxReply(ctx, entry.ID)
	if err != nil {
		t.Fatal(err)
	}
	if dr.Status != StatusDraft || dr.ReplyTo != entry.ReplyID || dr.ValidatedBy != "" || dr.Kind != "reply" {
		t.Fatalf("brouillon : %+v", dr)
	}
	// un second appel rend le même brouillon, sans nouvel appel IA
	calls := e.ai.count()
	if again, err := e.st.DraftInboxReply(ctx, entry.ID); err != nil || again.ID != dr.ID || e.ai.count() != calls {
		t.Fatalf("brouillon redemandé : %v %v", again, err)
	}
	e.now = e.now.Add(3 * time.Hour)
	e.st.TickPublish(ctx)
	e.st.TickAI(ctx)
	if len(e.x.posted) != posted {
		t.Fatal("le brouillon est parti sans validation")
	}
	if got := e.st.store.Snapshot().Inbox[0]; got.Status != InboxTodo {
		t.Fatalf("statut avant publication : %s (« À traiter » attendu)", got.Status)
	}
	// l'utilisateur valide : seulement alors la réponse part, puis l'entrée passe à « Répondu »
	at := e.now.Add(-time.Minute)
	if _, err := e.st.Validate(dr.ID, "allan", &at, false); err != nil {
		t.Fatal(err)
	}
	e.st.PublishDue(ctx)
	if len(e.x.posted) != posted+1 || e.x.posted[posted].ReplyTo != entry.ReplyID {
		t.Fatalf("envois : %+v", e.x.posted)
	}
	e.st.SyncInbox(ctx, "", true)
	if got := e.st.store.Snapshot().Inbox[0]; got.Status != InboxAnswered {
		t.Fatalf("statut : %s", got.Status)
	}
}

// Statuts à la main et statut inconnu refusé.
func TestInboxStatuses(t *testing.T) {
	e, x, p := inboxEnv(t, InboxSettings{Enabled: true})
	x.replies[p.TweetID] = manyReplies(0, 1)
	e.st.SyncInbox(context.Background(), "", true)
	id := e.st.store.Snapshot().Inbox[0].ID
	if got := e.st.store.Snapshot().Inbox[0].Status; got != InboxTodo {
		t.Fatalf("statut initial : %s", got)
	}
	for _, s := range []string{InboxIgnored, InboxAnswered, InboxTodo} {
		if r, err := e.st.SetInboxStatus(id, s); err != nil || r.Status != s {
			t.Fatalf("%s : %v %v", s, r, err)
		}
	}
	if _, err := e.st.SetInboxStatus(id, "supprimé"); err == nil {
		t.Fatal("statut inconnu accepté")
	}
}

// Un backend sans lecture des réponses (dryrun) donne une erreur claire, sans appel ni plantage.
func TestInboxUnsupportedBackend(t *testing.T) {
	e, _, _ := inboxEnv(t, InboxSettings{Enabled: true})
	e.st.backendFor = func(*Account) (XBackend, error) { return e.x, nil } // fakeX n'a pas Replies
	r := e.st.SyncInbox(context.Background(), "", true)
	if len(r) != 1 || r[0].Error == "" {
		t.Fatalf("%+v", r)
	}
}

// blockX : un lecteur de réponses bloqué sur un canal, pour faire se chevaucher deux passages.
type blockX struct {
	*fakeX
	mu      sync.Mutex
	asked   []int
	entered chan struct{}
	release chan struct{}
}

func (b *blockX) Replies(_ context.Context, _ string, n int) ([]Tweet, error) {
	b.mu.Lock()
	b.asked = append(b.asked, n)
	b.mu.Unlock()
	b.entered <- struct{}{}
	<-b.release
	return nil, nil
}

// Deux passages forcés simultanés ne dépassent pas le plafond : le budget est
// réservé avant l'appel.
func TestInboxConcurrentSyncRespectsCap(t *testing.T) {
	ctx := context.Background()
	e, _, _ := inboxEnv(t, InboxSettings{Enabled: true, DailyCap: 25})
	b := &blockX{fakeX: e.x, entered: make(chan struct{}, 16), release: make(chan struct{})}
	e.st.backendFor = func(*Account) (XBackend, error) { return b, nil }
	var wg sync.WaitGroup
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func() { defer wg.Done(); e.st.SyncInbox(ctx, "", true) }()
	}
	<-b.entered // au moins un appel en vol ; l'autre arrive ou est refusé
	time.Sleep(50 * time.Millisecond)
	close(b.release)
	wg.Wait()
	b.mu.Lock()
	sum := 0
	for _, n := range b.asked {
		sum += n
	}
	b.mu.Unlock()
	if sum > 25 {
		t.Fatalf("%d lectures demandées au total, plafond 25 (%v)", sum, b.asked)
	}
	if st := inboxStatus(e.st.store.Snapshot(), e.now); st[0].Read > 25 {
		t.Fatalf("lectures du jour : %d (plafond 25)", st[0].Read)
	}
}

// slowReplyX mesure la concurrence maximale observée et simule une latence réseau.
type slowReplyX struct {
	*fakeX
	delay    time.Duration
	replies  map[string][]Tweet
	inFlight atomic.Int32
	maxConc  atomic.Int32
	calls    atomic.Int32
}

func (s *slowReplyX) Replies(ctx context.Context, id string, _ int) ([]Tweet, error) {
	cur := s.inFlight.Add(1)
	for {
		prev := s.maxConc.Load()
		if cur <= prev || s.maxConc.CompareAndSwap(prev, cur) {
			break
		}
	}
	s.calls.Add(1)
	defer s.inFlight.Add(-1)

	select {
	case <-time.After(s.delay):
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	return append([]Tweet(nil), s.replies[id]...), nil
}

// addPublishedPosts insère n posts publiés récents pour le compte donné.
func addPublishedPosts(t *testing.T, e *env, account string, n int, baseID int) []*Post {
	t.Helper()
	var added []*Post
	pubAt := e.now.Add(-time.Hour)
	err := e.st.store.Update(func(d *Data) error {
		for i := 0; i < n; i++ {
			ts := pubAt.Add(-time.Duration(i) * time.Minute)
			p := &Post{
				ID:          fmt.Sprintf("p_%s_%d", account, i),
				Account:     account,
				Text:        fmt.Sprintf("Post %d de %s", i, account),
				Status:      StatusPublished,
				TweetID:     fmt.Sprintf("%d", baseID+i),
				PublishedAt: &ts,
			}
			d.Posts = append(d.Posts, p)
			added = append(added, p)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return added
}

// 4 comptes dus × 3 posts × 150 ms : concurrence bornée (>1), au plus 2
// écritures durables de data.json et 4 fsyncs, et latence bien sous 2146 ms.
func TestInboxConcurrentScalingAndWriteCount(t *testing.T) {
	ctx := context.Background()
	e := newEnv(t)
	accounts := []string{"main", "acc2", "acc3", "acc4"}
	for _, name := range accounts[1:] {
		if err := e.st.SaveAccount(&Account{
			Name: name, Handle: "@" + name, Backend: "dryrun", Timezone: "UTC",
			Slots: []string{"09:00"}, DailyLimit: 2,
		}); err != nil {
			t.Fatal(err)
		}
	}
	sr := &slowReplyX{fakeX: e.x, delay: 150 * time.Millisecond, replies: map[string][]Tweet{}}
	e.st.backendFor = func(*Account) (XBackend, error) { return sr, nil }

	for idx, name := range accounts {
		if _, err := e.st.SetInboxSettings(name, InboxSettings{Enabled: true, DailyCap: 300}); err != nil {
			t.Fatal(err)
		}
		posts := addPublishedPosts(t, e, name, 3, (idx+1)*1000)
		for j, p := range posts {
			sr.replies[p.TweetID] = []Tweet{
				tw(fmt.Sprintf("r_%s_%d", name, j), "fan"+name, fmt.Sprintf("Super post %d", j)),
			}
		}
	}

	var dataWrites, fsyncs atomic.Int32
	origSync := syncFile
	t.Cleanup(func() { syncFile = origSync })
	syncFile = func(f *os.File) error {
		fsyncs.Add(1)
		if fi, err := f.Stat(); err == nil && !fi.IsDir() && f.Name() == e.st.store.path+".tmp" && fi.Size() != probeSize {
			dataWrites.Add(1)
		}
		return origSync(f)
	}

	start := time.Now()
	res := e.st.SyncInbox(ctx, "", true)
	elapsed := time.Since(start)

	if len(res) != len(accounts) {
		t.Fatalf("%d résultats, attendu %d : %+v", len(res), len(accounts), res)
	}
	for i, name := range accounts {
		if res[i].Account != name {
			t.Fatalf("ordre des résultats[%d] = %q, attendu %q", i, res[i].Account, name)
		}
		if res[i].Posts != 3 || res[i].New != 3 || res[i].Error != "" {
			t.Fatalf("résultat[%d] (%s) inattendu : %+v", i, name, res[i])
		}
	}
	if sr.calls.Load() != 12 {
		t.Fatalf("%d appels Replies, attendu 12", sr.calls.Load())
	}
	if got := sr.maxConc.Load(); got <= 1 || got > inboxMaxWorkers {
		t.Fatalf("concurrence max = %d, attendu dans (1, %d]", got, inboxMaxWorkers)
	}
	if w := dataWrites.Load(); w > 2 {
		t.Fatalf("%d écritures durables de data.json, attendu au plus 2", w)
	}
	if fs := fsyncs.Load(); fs > 4 {
		t.Fatalf("%d appels fsync, attendu au plus 4", fs)
	}
	if elapsed >= 1500*time.Millisecond {
		t.Fatalf("durée %v trop proche de la référence séquentielle (2146 ms)", elapsed)
	}
	t.Logf("4 comptes × 3 posts : elapsed=%v max_concurrency=%d writes=%d fsyncs=%d",
		elapsed, sr.maxConc.Load(), dataWrites.Load(), fsyncs.Load())
}

// Deux passages forcés simultanés sur un compte multi-posts ne demandent ni ne
// comptabilisent jamais plus que DailyCap lectures.
func TestInboxConcurrentSyncMultiPostRespectsCap(t *testing.T) {
	ctx := context.Background()
	e := newEnv(t)
	if _, err := e.st.SetInboxSettings("main", InboxSettings{Enabled: true, DailyCap: 25}); err != nil {
		t.Fatal(err)
	}
	addPublishedPosts(t, e, "main", 3, 2000)

	b := &blockX{fakeX: e.x, entered: make(chan struct{}, 16), release: make(chan struct{})}
	e.st.backendFor = func(*Account) (XBackend, error) { return b, nil }

	var wg sync.WaitGroup
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func() { defer wg.Done(); e.st.SyncInbox(ctx, "", true) }()
	}
	<-b.entered
	time.Sleep(50 * time.Millisecond)
	close(b.release)
	wg.Wait()

	b.mu.Lock()
	sum := 0
	for _, n := range b.asked {
		sum += n
	}
	b.mu.Unlock()
	if sum > 25 {
		t.Fatalf("%d lectures demandées au total sur multi-posts, plafond 25 (%v)", sum, b.asked)
	}
	if st := inboxStatus(e.st.store.Snapshot(), e.now); st[0].Read > 25 {
		t.Fatalf("lectures du jour : %d (plafond 25)", st[0].Read)
	}
}

// failOnceX fait échouer le premier post du compte "main" tandis que les 3
// autres workers sont occupés par les autres comptes, garantissant que les
// posts suivants de "main" restent en attente et sont sautés sans frais.
type failPeerX struct {
	*fakeX
	failTweetID string
	release     chan struct{}
	once        sync.Once
	mu          sync.Mutex
	seen        map[string]int
}

func (f *failPeerX) Replies(_ context.Context, id string, _ int) ([]Tweet, error) {
	f.mu.Lock()
	f.seen[id]++
	f.mu.Unlock()

	if id == f.failTweetID {
		return nil, errors.New("backend temporairement indisponible")
	}
	// Les posts 1+ des autres comptes débloquent les workers pairs une fois que
	// le worker de "main" a traité l'échec et sauté les posts en attente de "main".
	if id == "2001" || id == "3001" || id == "4001" {
		f.once.Do(func() { close(f.release) })
		return nil, nil
	}
	if id == "2000" || id == "3000" || id == "4000" {
		<-f.release
	}
	return nil, nil
}

// Un échec de rf.Replies saute les posts non démarrés du compte, rembourse leur
// part réservée, date quand même LastAt et compte 1 lecture pour l'appel raté.
func TestInboxFailureSkipsUnstartedAndRefunds(t *testing.T) {
	ctx := context.Background()
	e := newEnv(t)
	accounts := []string{"main", "acc2", "acc3", "acc4"}
	for _, name := range accounts[1:] {
		if err := e.st.SaveAccount(&Account{
			Name: name, Handle: "@" + name, Backend: "dryrun", Timezone: "UTC",
			Slots: []string{"09:00"}, DailyLimit: 2,
		}); err != nil {
			t.Fatal(err)
		}
	}
	for idx, name := range accounts {
		if _, err := e.st.SetInboxSettings(name, InboxSettings{Enabled: true, DailyCap: 100}); err != nil {
			t.Fatal(err)
		}
		addPublishedPosts(t, e, name, 3, (idx+1)*1000)
	}

	fp := &failPeerX{
		fakeX:       e.x,
		failTweetID: "1000", // premier post de "main" (le plus récent)
		release:     make(chan struct{}),
		seen:        map[string]int{},
	}
	e.st.backendFor = func(*Account) (XBackend, error) { return fp, nil }

	res := e.st.SyncInbox(ctx, "", true)
	if len(res) != 4 {
		t.Fatalf("%d résultats, attendu 4 : %+v", len(res), res)
	}
	mainRes := res[0]
	if mainRes.Account != "main" {
		t.Fatalf("premier résultat = %q, attendu main", mainRes.Account)
	}
	if mainRes.Error == "" {
		t.Fatalf("erreur attendue sur main : %+v", mainRes)
	}
	if mainRes.Posts != 1 || mainRes.Read != 1 {
		t.Fatalf("main : %d posts / %d lectures, attendu 1 / 1 (%+v)", mainRes.Posts, mainRes.Read, mainRes)
	}
	fp.mu.Lock()
	c1, c2 := fp.seen["1001"], fp.seen["1002"]
	fp.mu.Unlock()
	if c1 != 0 || c2 != 0 {
		t.Fatalf("posts non démarrés de main appelés malgré l'échec : 1001=%d 1002=%d", c1, c2)
	}
	snap := e.st.store.Snapshot()
	st := snap.InboxState["main"]
	if st == nil || st.LastAt.IsZero() {
		t.Fatalf("LastAt non daté après échec : %+v", st)
	}
	if st.Read != 1 {
		t.Fatalf("lectures enregistrées pour main = %d, attendu 1 (remboursement des 99 non consommées)", st.Read)
	}
}

// Un passage au repos (aucun compte dû, aucun brouillon répondu) ne fait
// aucune écriture durable de data.json ni aucun fsync.
func TestInboxIdlePassZeroWrites(t *testing.T) {
	ctx := context.Background()
	e, x, _ := inboxEnv(t, InboxSettings{Enabled: true, EveryMinutes: 60})
	// Premier passage pour dater LastAt.
	e.st.SyncInbox(ctx, "", false)

	var dataWrites, fsyncs atomic.Int32
	origSync := syncFile
	t.Cleanup(func() { syncFile = origSync })
	syncFile = func(f *os.File) error {
		fsyncs.Add(1)
		if fi, err := f.Stat(); err == nil && !fi.IsDir() && f.Name() == e.st.store.path+".tmp" && fi.Size() != probeSize {
			dataWrites.Add(1)
		}
		return origSync(f)
	}

	e.now = e.now.Add(10 * time.Minute)
	res := e.st.SyncInbox(ctx, "", false)
	if len(res) != 0 {
		t.Fatalf("résultats inattendus au repos : %+v", res)
	}
	if x.calls != 1 {
		t.Fatalf("%d appels Replies, attendu 1", x.calls)
	}
	if w, fs := dataWrites.Load(), fsyncs.Load(); w != 0 || fs != 0 {
		t.Fatalf("passage au repos : %d écriture(s) et %d fsync(s), attendu 0 et 0", w, fs)
	}
}
