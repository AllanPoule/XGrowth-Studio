package main

// Relevé de la veille : une seule écriture de data.json, sans rien perdre de ce
// que l'utilisateur fait pendant ce temps. Non parallèles : syncFile est une
// variable globale.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// scriptX répond à chaque lecture par read, qui reçoit la valeur de la source.
type scriptX struct {
	*fakeX
	read func(ctx context.Context, value string) ([]Tweet, error)
}

func (x scriptX) UserPosts(ctx context.Context, h string, _ int) ([]Tweet, error) {
	return x.read(ctx, h)
}
func (x scriptX) Search(ctx context.Context, q string, _ int) ([]Tweet, error) { return x.read(ctx, q) }

// watchEnv : un studio suivant n sources, s0, s1… Chacune donne un post à elle,
// sauf si before (facultatif) renvoie une erreur. reads liste les lectures.
func watchEnv(t *testing.T, n int, before func(ctx context.Context, value string) error) (e *env, reads *[]string) {
	t.Helper()
	e, reads = newEnv(t), &[]string{}
	e.st.logf = func(string, ...any) {}
	e.st.backendFor = func(*Account) (XBackend, error) {
		return scriptX{e.x, func(ctx context.Context, v string) ([]Tweet, error) {
			*reads = append(*reads, v)
			if before != nil {
				if err := before(ctx, v); err != nil {
					return nil, err
				}
			}
			return []Tweet{tw("t-"+v, "auteur", "Post de "+v)}, nil
		}}, nil
	}
	for i := range n {
		kind := []string{"user", "search"}[i%2]
		if _, err := e.st.AddWatch("main", kind, fmt.Sprint("s", i), 60); err != nil {
			t.Fatal(err)
		}
	}
	return e, reads
}

func watchOf(t *testing.T, d *Data, account, value string) *WatchTarget {
	t.Helper()
	if a := d.Account(account); a != nil {
		for i := range a.Watch {
			if a.Watch[i].Value == value {
				return &a.Watch[i]
			}
		}
	}
	return nil
}

func itemIDs(d *Data) []string {
	out := []string{}
	for _, it := range d.Items {
		out = append(out, it.TweetID)
	}
	return out
}

func TestPollWatchWritesDataFileOnce(t *testing.T) {
	ctx := context.Background()
	e, reads := watchEnv(t, 14, func(_ context.Context, v string) error {
		if v == "s3" {
			return errors.New("panne fictive")
		}
		return nil
	})
	// un second compte : une écriture pour tout le relevé, pas une par compte
	if err := e.st.SaveAccount(&Account{Name: "deux", Handle: "@deux", Backend: "dryrun", Timezone: "UTC", Slots: []string{"09:00"}}); err != nil {
		t.Fatal(err)
	}
	if _, err := e.st.AddWatch("deux", "user", "s0", 60); err != nil {
		t.Fatal(err)
	}
	writes := countDataWrites(t, e.st.store)

	res := e.st.PollWatch(ctx, "", false)
	if *writes != 1 || len(*reads) != 15 || len(res) != 15 {
		t.Fatalf("%d écriture(s), %d lecture(s), %d résultat(s), attendu 1, 15 et 15", *writes, len(*reads), len(res))
	}
	d := onDisk(t, e)
	if len(d.Items) != 14 {
		t.Fatalf("%d contenus enregistrés, attendu 14 : %v", len(d.Items), itemIDs(d))
	}
	for i, r := range res {
		if failed := i == 3; (r.Error != "") != failed || (r.Added == 1) == failed {
			t.Fatalf("résultat %d : %+v", i, r)
		}
	}
	for _, a := range d.Accounts {
		for _, w := range a.Watch {
			if !w.LastPolled.Equal(e.now) {
				t.Fatalf("source %s/%s : relevé %v, attendu %v", a.Name, w.Value, w.LastPolled, e.now)
			}
		}
	}
	// l'erreur d'une source reste au journal, une fois
	if n := len(slices.DeleteFunc(d.Log, func(l LogEntry) bool {
		return l.Level != "error" || !strings.HasPrefix(l.Message, "veille watch:search:s3 (main) : lecture sur X impossible")
	})); n != 1 {
		t.Fatalf("%d ligne(s) d'erreur au journal, attendu 1", n)
	}

	// rien n'est dû : aucune lecture, aucune écriture
	if r := e.st.PollWatch(ctx, "", false); len(r) != 0 || *writes != 1 || len(*reads) != 15 {
		t.Fatalf("rien de dû : %+v, %d écriture(s), %d lecture(s)", r, *writes, len(*reads))
	}
}

// Deux sources du même compte renvoient le même post, puis le relevé est refait.
func TestPollWatchKeepsOneCopyOfAPost(t *testing.T) {
	e, _ := watchEnv(t, 0, nil)
	e.st.backendFor = func(*Account) (XBackend, error) { return e.x, nil }
	e.x.feed = []Tweet{tw("1", "a", "Un"), tw("2", "b", "Deux"), tw("1", "a", "Un")}
	for _, v := range []string{"x1", "x2"} {
		if _, err := e.st.AddWatch("main", "user", v, 60); err != nil {
			t.Fatal(err)
		}
	}
	res := e.st.PollWatch(context.Background(), "", true)
	if len(res) != 2 || res[0].Added != 2 || res[1].Added != 0 {
		t.Fatalf("résultats : %+v, attendu 2 ajouts puis 0", res)
	}
	e.st.PollWatch(context.Background(), "", true)
	if ids := itemIDs(onDisk(t, e)); !slices.Equal(ids, []string{"1", "2"}) {
		t.Fatalf("contenus : %v, attendu [1 2]", ids)
	}
}

// Ce que l'utilisateur change pendant le relevé est gardé tel quel.
func TestPollWatchKeepsUserChanges(t *testing.T) {
	var e *env
	var old string // contenu déjà là, traité pendant le relevé
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	e, reads := watchEnv(t, 4, func(_ context.Context, v string) error {
		if v != "s2" { // s0 et s1 sont lues, s3 ne l'est pas encore
			return nil
		}
		d := e.st.store.Snapshot()
		_, err := e.st.SetItemStatus(old, ItemKept)
		must(err)
		must(e.st.RemoveWatch(watchOf(t, d, "main", "s1").ID))
		_, err = e.st.AddWatch("main", "user", "nouvelle", 30)
		must(err)
		must(e.st.store.Update(func(d *Data) error {
			w := watchOf(t, d, "main", "s0")
			w.Primary, w.IntervalMin = true, 15
			return nil
		}))
		must(e.st.store.Update(func(d *Data) error { return d.RemoveAccount("deux") }))
		return nil
	})
	// « deux » est lu en premier, puis supprimé
	must(e.st.store.Update(func(d *Data) error {
		d.Accounts = append([]*Account{{Name: "deux", Backend: "dryrun", Watch: []WatchTarget{{ID: "w_deux", Kind: "user", Value: "orpheline", IntervalMin: 60}}}}, d.Accounts...)
		d.Items = append(d.Items, &Item{ID: "ancien", Account: "main", TweetID: "0", Text: "Ancien", Status: ItemPending})
		return nil
	}))
	old = "ancien"

	res := e.st.PollWatch(context.Background(), "", false)
	if want := []string{"orpheline", "s0", "s1", "s2", "s3"}; !slices.Equal(*reads, want) {
		t.Fatalf("prérequis, lectures : %v, attendu %v", *reads, want)
	}
	d := onDisk(t, e)
	if it := d.Item("ancien"); it == nil || it.Status != ItemKept {
		t.Errorf("contenu traité pendant le relevé : %+v", it)
	}
	if w := watchOf(t, d, "main", "s0"); w == nil || !w.Primary || w.IntervalMin != 15 || !w.LastPolled.Equal(e.now) {
		t.Errorf("source modifiée pendant le relevé : %+v", w)
	}
	if w := watchOf(t, d, "main", "nouvelle"); w == nil || !w.LastPolled.IsZero() {
		t.Errorf("source ajoutée pendant le relevé : %+v, attendue et encore due", w)
	}
	if watchOf(t, d, "main", "s1") != nil || d.Account("deux") != nil {
		t.Error("source ou compte supprimé pendant le relevé : revenu")
	}
	// une source que l'utilisateur ne suit plus n'apporte plus rien
	if ids := itemIDs(d); !slices.Equal(ids, []string{"0", "t-s0", "t-s2", "t-s3"}) {
		t.Errorf("contenus : %v", ids)
	}
	if len(res) != 5 || res[0].Added != 0 || res[2].Added != 0 {
		t.Errorf("résultats : %+v", res)
	}
}

// Contexte annulé en cours de relevé : ce qui a été lu est enregistré.
func TestPollWatchCancelledSavesWhatWasRead(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	e, _ := watchEnv(t, 4, func(ctx context.Context, v string) error {
		if v == "s2" {
			cancel()
		}
		return ctx.Err()
	})
	writes := countDataWrites(t, e.st.store)
	e.st.PollWatch(ctx, "", false)
	d := onDisk(t, e)
	if ids := itemIDs(d); !slices.Equal(ids, []string{"t-s0", "t-s1"}) || *writes != 1 {
		t.Fatalf("contenus enregistrés : %v en %d écriture(s), attendu [t-s0 t-s1] en 1", ids, *writes)
	}
	if w := watchOf(t, d, "main", "s0"); !w.LastPolled.Equal(e.now) {
		t.Fatalf("source lue avant l'annulation : relevé %v", w.LastPolled)
	}
}

// Écriture ratée : le relevé reste en mémoire, les sources ne sont pas relues
// tant que le studio tourne, et tout est écrit au retour du disque.
func TestPollWatchFailedWriteIsNotReadAgain(t *testing.T) {
	ctx := context.Background()
	e, reads := watchEnv(t, 3, nil)
	restore := breakSave(t, e.st.store.path)
	if res := e.st.PollWatch(ctx, "", false); len(res) != 3 || res[0].Added != 1 {
		restore()
		t.Fatalf("relevé : %+v", res)
	}
	e.now = e.now.Add(time.Minute)
	e.st.PollWatch(ctx, "", false)
	restore()
	if len(*reads) != 3 {
		t.Fatalf("%d lectures, attendu 3 : relecture pendant la panne", len(*reads))
	}
	if d := onDisk(t, e); len(d.Items) != 0 {
		t.Fatalf("prérequis : l'écriture aurait dû échouer, %d contenu(s) écrit(s)", len(d.Items))
	}
	if e.st.store.SaveFailing() {
		t.Fatal("disque rétabli : encore en échec")
	}
	e.st.PollWatch(ctx, "", false)
	if d := onDisk(t, e); len(*reads) != 3 || len(d.Items) != 3 || watchOf(t, d, "main", "s2").LastPolled.IsZero() {
		t.Fatalf("retour du disque : %d lectures, contenus %v", len(*reads), itemIDs(d))
	}
}

// Arrêt brutal au milieu : rien n'est enregistré, tout reste dû, et le relevé
// suivant relit chaque source une fois, sans contenu perdu ni en double.
func TestPollWatchCrashReadsSourcesAgain(t *testing.T) {
	crash := true
	e, reads := watchEnv(t, 4, func(_ context.Context, v string) error {
		if crash && v == "s2" {
			panic("arrêt brutal fictif")
		}
		return nil
	})
	func() {
		defer func() { _ = recover() }()
		e.st.PollWatch(context.Background(), "", false)
	}()
	if d := onDisk(t, e); len(d.Items) != 0 || !watchOf(t, d, "main", "s0").LastPolled.IsZero() {
		t.Fatalf("après l'arrêt : contenus %v, attendu aucun et des sources encore dues", itemIDs(d))
	}
	crash, *reads = false, nil
	restart(t, e)
	e.st.PollWatch(context.Background(), "", false)
	if ids := itemIDs(onDisk(t, e)); len(*reads) != 4 || !slices.Equal(ids, []string{"t-s0", "t-s1", "t-s2", "t-s3"}) {
		t.Fatalf("après le redémarrage : %d lectures, contenus %v", len(*reads), ids)
	}
}

// Un contenu de veille garde la différence entre « zéro vue » et « vues
// inconnues », jusque dans data.json, et un ancien contenu se lit sans erreur.
func TestWatchItemKeepsUnknownViews(t *testing.T) {
	ctx := context.Background()
	e, _ := watchEnv(t, 0, nil)
	e.st.backendFor = func(*Account) (XBackend, error) { return e.x, nil }
	want := map[string]bool{"absentes": false, "nulles": false, "zero": true, "mesurees": true}
	for id, metrics := range map[string]string{"absentes": `{"likes":3}`, "nulles": `{"views":null}`, "zero": `{"views":0}`, "mesurees": `{"views":12}`} {
		var x Tweet
		if err := json.Unmarshal([]byte(`{"id":"`+id+`","text":"Texte","metrics":`+metrics+`}`), &x); err != nil {
			t.Fatal(err)
		}
		e.x.feed = append(e.x.feed, x)
	}
	if _, err := e.st.AddWatch("main", "user", "src", 60); err != nil {
		t.Fatal(err)
	}
	e.st.PollWatch(ctx, "", false)
	d := onDisk(t, e)
	if len(d.Items) != len(want) {
		t.Fatalf("contenus : %v", itemIDs(d))
	}
	for _, it := range d.Items {
		if it.ViewsKnown != want[it.TweetID] {
			t.Errorf("%s : viewsKnown %v, attendu %v", it.TweetID, it.ViewsKnown, want[it.TweetID])
		}
		b, err := json.Marshal(it)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(b), "viewsKnown") != want[it.TweetID] {
			t.Errorf("%s : champ facultatif mal écrit : %s", it.TweetID, b)
		}
	}
	var old Item
	if err := json.Unmarshal([]byte(`{"id":"i_1","account":"main","views":0,"status":"pending"}`), &old); err != nil || old.ViewsKnown {
		t.Errorf("ancien contenu : %+v, erreur %v", old, err)
	}
}

// clockEnv : watchEnv, avec une horloge qui avance de step après chaque lecture.
// readAt donne l'heure de la dernière lecture de chaque source, à consulter
// quand aucun relevé ne tourne.
func clockEnv(t *testing.T, n int, step time.Duration, before func(ctx context.Context, value string) error) (e *env, reads *[]string, readAt map[string]time.Time) {
	t.Helper()
	var mu sync.Mutex
	e, reads = watchEnv(t, n, nil)
	now := e.now
	readAt = map[string]time.Time{}
	e.st.now = func() time.Time { mu.Lock(); defer mu.Unlock(); return now }
	read := func(ctx context.Context, v string) ([]Tweet, error) {
		mu.Lock()
		*reads = append(*reads, v)
		mu.Unlock()
		if before != nil {
			if err := before(ctx, v); err != nil {
				return nil, err
			}
		}
		mu.Lock()
		defer mu.Unlock()
		now = now.Add(step)
		readAt[v] = now
		return []Tweet{tw("t-"+v, "auteur", "Post de "+v)}, nil
	}
	e.st.backendFor = func(*Account) (XBackend, error) { return scriptX{e.x, read}, nil }
	return e, reads, readAt
}

// sameTimes vérifie que chaque source porte l'heure de sa dernière lecture, et
// chaque contenu celle de sa première : ici, une seule lecture par source.
func sameTimes(t *testing.T, d *Data, readAt map[string]time.Time) {
	t.Helper()
	samePolled(t, d, readAt)
	for _, it := range d.Items {
		if at := readAt[strings.TrimPrefix(it.TweetID, "t-")]; !it.FetchedAt.Equal(at) {
			t.Errorf("contenu %s : lu à %v, attendu %v", it.TweetID, it.FetchedAt, at)
		}
	}
}

// samePolled ne regarde que les sources, qui peuvent avoir été lues plusieurs fois.
func samePolled(t *testing.T, d *Data, readAt map[string]time.Time) {
	t.Helper()
	for v, at := range readAt {
		if w := watchOf(t, d, "main", v); w == nil || !w.LastPolled.Equal(at) {
			t.Errorf("source %s : %+v, attendue relevée à %v", v, w, at)
		}
	}
}

// LastPolled et FetchedAt portent l'heure de chaque lecture, pas celle de
// l'écriture à la fin du relevé.
func TestPollWatchKeepsTheTimeOfEachRead(t *testing.T) {
	e, _, readAt := clockEnv(t, 3, 10*time.Second, nil)
	e.st.PollWatch(context.Background(), "", false)
	d := onDisk(t, e)
	if len(readAt) != 3 || len(d.Items) != 3 {
		t.Fatalf("%d sources lues, contenus %v, attendu 3 et 3", len(readAt), itemIDs(d))
	}
	sameTimes(t, d, readAt)
}

// blockedPoll lance un relevé demandé à la main et le retient à la source hold.
// finish le laisse aller au bout ; il est aussi appelé à la fin du test.
func blockedPoll(t *testing.T, n int, hold string) (e *env, reads *[]string, readAt map[string]time.Time, finish func()) {
	t.Helper()
	reached, release, done := make(chan struct{}), make(chan struct{}), make(chan struct{})
	// une fois seulement : un second relevé, lui, n'est pas retenu
	var held atomic.Bool
	e, reads, readAt = clockEnv(t, n, 10*time.Second, func(_ context.Context, v string) error {
		if v == hold && held.CompareAndSwap(false, true) {
			close(reached)
			<-release
		}
		return nil
	})
	var end sync.Once
	finish = func() { end.Do(func() { close(release); <-done }) }
	go func() { defer close(done); e.st.PollWatch(context.Background(), "", true) }()
	waitFor(t, reached, "le relevé n'a pas commencé")
	t.Cleanup(finish)
	return e, reads, readAt, finish
}

// Un passage du planificateur pendant un relevé demandé à la main : il saute la
// veille sans attendre et fait ses autres étapes. Chaque source est lue une
// fois, et LastPolled ne recule pas.
func TestPollWatchOverlapReadsEachSourceOnce(t *testing.T) {
	e, reads, readAt, finish := blockedPoll(t, 15, "s7")
	// un contenu à trier : l'étape qui suit la veille
	if err := e.st.store.Update(func(d *Data) error {
		d.Account("main").AutoTriage = true
		d.Items = append(d.Items, &Item{ID: "ancien", Account: "main", TweetID: "0", Text: "Ancien", Status: ItemPending})
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	tick := make(chan struct{})
	var out map[string]any
	go func() { defer close(tick); out = e.st.TickAI(context.Background()) }()
	waited := false
	select {
	case <-tick:
	case <-time.After(5 * time.Second):
		waited = true
	}
	finish()
	<-tick
	if waited {
		t.Error("le passage automatique a attendu la fin du relevé")
	}
	if out["watch"] != nil || out["triage"] == nil {
		t.Errorf("passage automatique : %v, attendu un tri et pas de veille", out)
	}
	if len(*reads) != 15 {
		t.Fatalf("%d lectures pour 15 sources : %v", len(*reads), *reads)
	}
	d := onDisk(t, e)
	d.Items = slices.DeleteFunc(d.Items, func(it *Item) bool { return it.ID == "ancien" })
	if len(d.Items) != 15 {
		t.Fatalf("%d contenus, attendu 15 : %v", len(d.Items), itemIDs(d))
	}
	sameTimes(t, d, readAt)
}

// Un relevé demandé pendant un autre attend son tour, puis relit tout, d'après
// les sources suivies à ce moment-là.
func TestPollWatchManualWaitsForItsTurn(t *testing.T) {
	e, reads, readAt, finish := blockedPoll(t, 3, "s1")
	second := make(chan []FetchResult, 1)
	go func() { second <- e.st.PollWatch(context.Background(), "", true) }()
	select {
	case r := <-second:
		t.Fatalf("le second relevé n'a pas attendu : %+v", r)
	case <-time.After(200 * time.Millisecond):
	}
	if _, err := e.st.AddWatch("main", "user", "ajoutee", 60); err != nil {
		t.Fatal(err)
	}
	finish()
	if r := <-second; len(r) != 4 {
		t.Fatalf("second relevé : %+v, attendu 4 sources", r)
	}
	if want := []string{"s0", "s1", "s2", "s0", "s1", "s2", "ajoutee"}; !slices.Equal(*reads, want) {
		t.Fatalf("lectures : %v, attendu %v", *reads, want)
	}
	d := onDisk(t, e)
	if len(d.Items) != 4 {
		t.Fatalf("contenus : %v, attendu 4", itemIDs(d))
	}
	samePolled(t, d, readAt)
}

// Un relevé demandé, annulé pendant l'attente : il rend la main tout de suite,
// sans rien lire ni écrire.
func TestPollWatchCancelledWhileWaiting(t *testing.T) {
	e, reads, _, finish := blockedPoll(t, 3, "s1")
	writes := countDataWrites(t, e.st.store)
	ctx, cancel := context.WithCancel(context.Background())
	second := make(chan []FetchResult, 1)
	go func() { second <- e.st.PollWatch(ctx, "", true) }()
	select {
	case r := <-second:
		t.Fatalf("le second relevé n'a pas attendu : %+v", r)
	case <-time.After(200 * time.Millisecond):
	}
	cancel()
	select {
	case r := <-second:
		if len(r) != 0 {
			t.Errorf("relevé annulé : %+v, attendu aucun résultat", r)
		}
	case <-time.After(5 * time.Second):
		t.Error("relevé annulé : il attend toujours")
	}
	// le premier relevé est encore retenu : rien n'a pu être écrit par lui
	if *writes != 0 || !watchOf(t, e.st.store.Snapshot(), "main", "s0").LastPolled.IsZero() {
		t.Errorf("relevé annulé : %d écriture(s), attendu 0 et LastPolled inchangé", *writes)
	}
	finish()
	if len(*reads) != 3 || *writes != 1 {
		t.Fatalf("lectures : %v en %d écriture(s), attendu celles du premier relevé en 1", *reads, *writes)
	}
}

// Un relevé qui obtient sa place avec un contexte déjà annulé ne lit rien et ne
// marque rien ; la place est rendue dans tous les cas, au relevé suivant.
func TestPollWatchGivesItsTurnBack(t *testing.T) {
	e, reads, readAt := clockEnv(t, 3, 10*time.Second, nil)
	writes := countDataWrites(t, e.st.store)
	cancelled, cancel := context.WithCancel(context.Background())
	cancel()
	// plusieurs fois : entre une place libre et un contexte annulé, select
	// choisit au hasard
	for range 50 {
		if r := e.st.PollWatch(cancelled, "", true); len(r) != 0 {
			t.Fatalf("contexte déjà annulé : %+v", r)
		}
	}
	if len(*reads) != 0 || *writes != 0 || !watchOf(t, e.st.store.Snapshot(), "main", "s0").LastPolled.IsZero() {
		t.Fatalf("contexte déjà annulé : lectures %v, %d écriture(s), attendu aucune", *reads, *writes)
	}
	for i, force := range []bool{false, true, true} {
		ctx, stop := context.WithTimeout(context.Background(), 5*time.Second)
		r := e.st.PollWatch(ctx, "", force)
		stop()
		if len(r) != 3 || len(*reads) != 3*(i+1) {
			t.Fatalf("relevé %d : %+v, %d lectures : la place n'a pas été rendue", i, r, len(*reads))
		}
	}
	samePolled(t, onDisk(t, e), readAt)
}
