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
