package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func testCampaign() *Campaign {
	return &Campaign{Account: "main", Name: "Audit", Active: true, Hours: "08-22", MaxFollowers: 5000, RepliesPerDay: 2, SearchesPerDay: 3,
		Pains: []Pain{{Text: "je galère à savoir ce que mon agent a fait", Searches: []string{"agent IA logs", "agent IA boîte noire"},
			Matches: []string{"Impossible de savoir ce que l'agent a modifié"}, NonMatches: []string{"Les agents IA vont tout changer"},
			Solution: "journaliser chaque action de l'agent", VerifiedOn: "docs du SDK", Active: true}}}
}

func feedTweet(id, author, text string, followers int) Tweet {
	t := tw(id, author, text)
	t.Author.Followers = followers
	return t
}

func TestCampaignValidation(t *testing.T) {
	e := newEnv(t)
	c, err := e.st.SaveCampaign(&Campaign{Account: "main", Name: "Vide"})
	if err != nil {
		t.Fatal(err)
	}
	if c.ID == "" || c.RepliesPerDay != 10 || c.GapMinutes != 15 || c.AuthorCooldown != 7 || c.SearchesPerDay != 12 {
		t.Fatalf("valeurs par défaut : %+v", c)
	}
	bad := []*Campaign{
		{Account: "main"},
		{Account: "inconnu", Name: "x"},
		{Account: "main", Name: "x", Hours: "22-08"},
		{Account: "main", Name: "x", Pains: []Pain{{Text: "p", Active: true, Searches: []string{"q"}, VerifiedOn: "v"}}},
		{Account: "main", Name: "x", Pains: []Pain{{Text: "p", Active: true, Searches: []string{"q"}, Solution: "s"}}},
		{Account: "main", Name: "x", Pains: []Pain{{Text: "p", Active: true, Solution: "s", VerifiedOn: "v"}}},
	}
	for _, b := range bad {
		if _, err := e.st.SaveCampaign(b); err == nil {
			t.Errorf("campagne invalide acceptée : %+v", b)
		}
	}
	// une douleur en pause peut rester incomplète
	if _, err := e.st.SaveCampaign(&Campaign{Account: "main", Name: "Brouillon", Pains: []Pain{{Text: "à préciser"}}}); err != nil {
		t.Fatal(err)
	}
}

func TestCampaignRunFindsQualifiesAndDrafts(t *testing.T) {
	e := newEnv(t)
	_ = e.st.store.Update(func(d *Data) error { d.Account("main").Handle = "moi"; return nil })
	e.x.feed = []Tweet{
		feedTweet("1", "alice", "Je galère : mon agent a modifié des fichiers et je ne sais pas lesquels", 120),
		feedTweet("2", "bob", "Les agents IA, c'est magique, blague du jour", 300),
		feedTweet("3", "moi", "Je galère aussi, dit le compte lui-même", 10),
		feedTweet("4", "star", "Je galère avec mon agent", 900000),
	}
	rt := feedTweet("5", "carol", "RT je galère", 10)
	rt.IsRetweet = true
	e.x.feed = append(e.x.feed, rt)
	c, err := e.st.SaveCampaign(testCampaign())
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	r := e.st.RunCampaign(ctx, c.ID, true)
	if r.Error != "" || r.Searches != 2 || r.Found != 2 || r.Qualified != 1 || r.Dismissed != 1 {
		t.Fatalf("passage : %+v", r)
	}
	mustContain(t, "demande", e.ai.lastMsg, "je galère à savoir ce que mon agent a fait", "journaliser chaque action de l'agent",
		"vérifiée sur : docs du SDK", "Correspond :", "Ne correspond pas :", "La réponse aide d'abord", `auteur="alice"`)
	d := e.st.store.Snapshot()
	var reply *Post
	for _, p := range d.Posts {
		if p.CampaignID == c.ID {
			reply = p
		}
	}
	if reply == nil || reply.Kind != "reply" || reply.ReplyTo != "1" || reply.Status != StatusDraft || !strings.Contains(reply.TargetText, "Je galère") {
		t.Fatalf("réponse rédigée : %+v", reply)
	}
	for _, x := range d.Candidates {
		switch x.Author {
		case "alice":
			if x.Status != CandDrafted || x.PostID != reply.ID || x.PainID != c.Pains[0].ID {
				t.Fatalf("candidat retenu : %+v", x)
			}
		case "bob":
			if x.Status != CandDismissed {
				t.Fatalf("candidat écarté : %+v", x)
			}
		default:
			t.Fatalf("candidat inattendu (compte lui-même, trop d'abonnés ou repost) : %+v", x)
		}
	}

	// pas de doublon, période de repos de l'auteur, budget de recherche du jour
	e.x.feed = []Tweet{feedTweet("1", "alice", "Je galère", 1), feedTweet("6", "alice", "Je galère encore", 1), feedTweet("7", "dan", "Je galère moi aussi", 1)}
	r = e.st.RunCampaign(ctx, c.ID, true)
	if r.Searches != 1 || r.Found != 1 || r.Qualified != 1 {
		t.Fatalf("second passage (budget de 3 recherches, alice au repos) : %+v", r)
	}
	if r = e.st.RunCampaign(ctx, c.ID, true); r.Searches != 0 {
		t.Fatalf("budget épuisé : %+v", r)
	}
	e.now = e.now.Add(24 * time.Hour)
	if r = e.st.RunCampaign(ctx, c.ID, true); r.Searches != 2 {
		t.Fatalf("le budget repart chaque jour : %+v", r)
	}
}

func TestCampaignSchedulerPace(t *testing.T) {
	e := newEnv(t)
	c, _ := e.st.SaveCampaign(testCampaign())
	ctx := context.Background()
	e.now = time.Date(2026, 11, 18, 6, 0, 0, 0, time.UTC)
	if r := e.st.RunCampaign(ctx, c.ID, false); r.Skipped == "" {
		t.Fatal("hors de la fenêtre 08-22 : pas de passage")
	}
	e.now = time.Date(2026, 11, 18, 9, 0, 0, 0, time.UTC)
	if out := e.st.Tick(ctx); out["campaigns"] == nil {
		t.Fatalf("le planificateur doit faire tourner la campagne : %v", out)
	}
	e.now = e.now.Add(30 * time.Minute)
	if r := e.st.RunCampaign(ctx, c.ID, false); r.Skipped != "passage récent" {
		t.Fatalf("au plus un passage par heure : %+v", r)
	}
	c.Active = false
	_, _ = e.st.SaveCampaign(c)
	e.now = e.now.Add(2 * time.Hour)
	if r := e.st.RunCampaign(ctx, c.ID, false); r.Skipped != "campagne en pause" {
		t.Fatalf("campagne en pause : %+v", r)
	}
}

func TestReplySchedulingFollowsCampaignPace(t *testing.T) {
	e := newEnv(t)
	c, _ := e.st.SaveCampaign(testCampaign()) // 2 réponses par jour, 15 min d'écart, 08-22
	e.now = time.Date(2026, 11, 18, 10, 0, 0, 0, time.UTC)
	reply := func() *Post {
		p := e.draft(t, "Réponse "+newID(""))
		_ = e.st.store.Update(func(d *Data) error {
			x := d.Post(p.ID)
			x.Kind, x.ReplyTo, x.CampaignID = "reply", "123", c.ID
			return nil
		})
		v, err := e.st.Validate(p.ID, "Allan", nil, false)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	day := func(h, m int) time.Time { return time.Date(2026, 11, 18, h, m, 0, 0, time.UTC) }
	if got := *reply().ScheduledAt; !got.Equal(day(10, 1)) {
		t.Fatalf("première réponse : %v", got)
	}
	if got := *reply().ScheduledAt; !got.Equal(day(10, 16)) {
		t.Fatalf("seconde réponse, 15 min plus tard : %v", got)
	}
	if got := *reply().ScheduledAt; !got.Equal(day(8, 0).AddDate(0, 0, 1)) {
		t.Fatalf("au-delà de 2 par jour : le lendemain à l'ouverture, obtenu %v", got)
	}
	// les réponses n'occupent pas les créneaux des posts du compte
	p := e.draft(t, "un post ordinaire")
	v, err := e.st.Validate(p.ID, "Allan", nil, false)
	if err != nil || !v.ScheduledAt.Equal(day(13, 0)) {
		t.Fatalf("créneau du post : %v %v", v.ScheduledAt, err)
	}
}

func TestAPICampaigns(t *testing.T) {
	srv, e := tuningServer(t)
	c := &http.Client{}
	body, _ := json.Marshal(testCampaign())
	st, m := call(t, c, "POST", srv.URL+"/api/campaigns", string(body))
	if st != 200 {
		t.Fatalf("création : %v", m)
	}
	id := m["data"].(map[string]any)["id"].(string)
	if st, _ := call(t, c, "POST", srv.URL+"/api/campaigns", `{"account":"main","name":"x","pains":[{"text":"p","active":true}]}`); st != 400 {
		t.Fatal("douleur active sans solution acceptée")
	}
	e.x.feed = []Tweet{feedTweet("9", "erin", "Je galère avec les logs de mon agent", 50)}
	if st, m := call(t, c, "POST", srv.URL+"/api/campaigns/"+id+"/run", `{}`); st != 200 || m["data"].(map[string]any)["qualified"].(float64) != 1 {
		t.Fatalf("passage : %v", m)
	}
	if st, _ := call(t, c, "POST", srv.URL+"/api/settings", `{"commentsPrompt":"Réponds en une phrase."}`); st != 200 {
		t.Fatal("consigne des commentaires refusée")
	}
	_, _ = call(t, c, "POST", srv.URL+"/api/campaigns/"+id+"/run", `{}`)
	_, m = call(t, c, "GET", srv.URL+"/api/state", "")
	data := m["data"].(map[string]any)
	stats := data["campaignStats"].(map[string]any)[id].(map[string]any)
	if len(data["campaigns"].([]any)) != 1 || len(data["candidates"].([]any)) != 1 || stats["toValidate"].(float64) != 1 || data["commentsDefault"] != DefaultCommentsPrompt {
		t.Fatalf("état : %v", stats)
	}
	if st, _ := call(t, c, "POST", srv.URL+"/api/campaigns/"+id+"/remove", `{}`); st != 200 {
		t.Fatal("suppression refusée")
	}
}

func TestLegacyDataHasNoCampaignFields(t *testing.T) {
	e := newEnv(t)
	b, _ := json.Marshal(e.st.store.Snapshot())
	for _, absent := range []string{`"campaigns"`, `"candidates"`, `"campaignId"`, `"commentsPrompt"`} {
		if strings.Contains(string(b), absent) {
			t.Errorf("champ vide %s écrit sans campagne", absent)
		}
	}
}

func TestCommentsPromptSetting(t *testing.T) {
	e := newEnv(t)
	_ = e.st.store.Update(func(d *Data) error { d.Settings.CommentsPrompt = "Une phrase, un conseil."; return nil })
	c, _ := e.st.SaveCampaign(testCampaign())
	e.x.feed = []Tweet{feedTweet("1", "alice", "Je galère", 1)}
	e.st.RunCampaign(context.Background(), c.ID, true)
	mustContain(t, "consigne", e.ai.lastMsg, "Une phrase, un conseil.")
	if strings.Contains(e.ai.lastMsg, "La réponse aide d'abord") {
		t.Fatal("la consigne réglée remplace la consigne par défaut")
	}
}

func recordMaxAtomic(dst *atomic.Int32, v int32) {
	for {
		cur := dst.Load()
		if v <= cur || dst.CompareAndSwap(cur, v) {
			return
		}
	}
}

type instrumentedCampaignX struct {
	*fakeX
	delay     time.Duration
	perQuery  int
	active    atomic.Int32
	maxActive atomic.Int32
	calls     atomic.Int32
	custom    func(ctx context.Context, q string, n int) ([]Tweet, error)
}

func (x *instrumentedCampaignX) Search(ctx context.Context, q string, n int) ([]Tweet, error) {
	cur := x.active.Add(1)
	recordMaxAtomic(&x.maxActive, cur)
	defer x.active.Add(-1)
	x.calls.Add(1)
	if x.custom != nil {
		return x.custom(ctx, q, n)
	}
	if x.delay > 0 {
		select {
		case <-time.After(x.delay):
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	out := make([]Tweet, 0, x.perQuery)
	for i := range x.perQuery {
		id := fmt.Sprintf("%s-%d", q, i)
		out = append(out, feedTweet(id, fmt.Sprintf("user_%s_%d", q, i), "Je galère avec mon agent IA", 100))
	}
	return out, nil
}

type instrumentedCampaignAI struct {
	delay     time.Duration
	active    atomic.Int32
	maxActive atomic.Int32
	calls     atomic.Int32
	custom    func(ctx context.Context, user string) error
}

func (a *instrumentedCampaignAI) JSON(ctx context.Context, _, user string, _ map[string]any, out any) error {
	cur := a.active.Add(1)
	recordMaxAtomic(&a.maxActive, cur)
	defer a.active.Add(-1)
	a.calls.Add(1)
	if a.custom != nil {
		if err := a.custom(ctx, user); err != nil {
			return err
		}
	}
	if a.delay > 0 {
		select {
		case <-time.After(a.delay):
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	pain := ""
	if i := strings.Index(user, `<douleur id="`); i >= 0 {
		pain = user[i+13:]
		pain = pain[:strings.Index(pain, `"`)]
	}
	var res []map[string]any
	for _, part := range strings.Split(user, `<contenu_x id="`)[1:] {
		id := part[:strings.Index(part, `"`)]
		res = append(res, map[string]any{
			"id":      id,
			"qualify": true,
			"score":   4.0,
			"pain_id": pain,
			"reason":  "douleur exprimée",
			"reply":   "Essaie de journaliser chaque étape de ton agent.",
		})
	}
	b, _ := json.Marshal(map[string]any{"results": res})
	return json.Unmarshal(b, out)
}

func mockWorkloadCampaign(name, prefix string, queries int) *Campaign {
	qs := make([]string, queries)
	for i := range queries {
		qs[i] = fmt.Sprintf("%s_q%02d", prefix, i)
	}
	return &Campaign{
		Account:        "main",
		Name:           name,
		Active:         true,
		Hours:          "00-24",
		MaxFollowers:   5000,
		RepliesPerDay:  200,
		SearchesPerDay: queries,
		Pains: []Pain{{
			Text:       "je galère à savoir ce que mon agent a fait",
			Searches:   qs,
			Solution:   "journaliser chaque action de l'agent",
			VerifiedOn: "docs du SDK",
			Active:     true,
		}},
	}
}

func TestCampaignRunConcurrencyAndBatchedWrites(t *testing.T) {
	e := newEnv(t)
	mx := &instrumentedCampaignX{fakeX: e.x, delay: 20 * time.Millisecond, perQuery: 10}
	mai := &instrumentedCampaignAI{delay: 40 * time.Millisecond}
	e.st.backendFor = func(*Account) (XBackend, error) { return mx, nil }
	e.st.ai = func(Settings) AI { return mai }

	c, err := e.st.SaveCampaign(mockWorkloadCampaign("Batch1", "c1", 12))
	if err != nil {
		t.Fatal(err)
	}
	writes := countDataWrites(t, e.st.store)

	// Manual run (unthrottled by guardedAI semaphore) must still bound LLM concurrency to aiMaxConcurrent.
	r := e.st.RunCampaign(context.Background(), c.ID, true)
	if r.Error != "" || r.Searches != 12 || r.Found != 120 || r.Qualified != 120 || r.Dismissed != 0 {
		t.Fatalf("bilan inattendu : %+v", r)
	}
	if got := mx.maxActive.Load(); got <= 1 || got > campaignSearchWorkers {
		t.Fatalf("concurrence de recherche attendue dans [2,%d], obtenu %d", campaignSearchWorkers, got)
	}
	if got := mai.maxActive.Load(); got != aiMaxConcurrent {
		t.Fatalf("concurrence LLM attendue == %d, obtenu %d", aiMaxConcurrent, got)
	}
	if *writes != 2 {
		t.Fatalf("écritures data.json attendues == 2 pour 1 campagne, obtenu %d", *writes)
	}

	// Scheduled RunCampaigns across 2 campaigns: 4 data.json writes total.
	e2 := newEnv(t)
	mx2 := &instrumentedCampaignX{fakeX: e2.x, delay: 20 * time.Millisecond, perQuery: 10}
	mai2 := &instrumentedCampaignAI{delay: 40 * time.Millisecond}
	e2.st.backendFor = func(*Account) (XBackend, error) { return mx2, nil }
	e2.st.ai = func(Settings) AI { return mai2 }
	if _, err := e2.st.SaveCampaign(mockWorkloadCampaign("Sched1", "s1", 12)); err != nil {
		t.Fatal(err)
	}
	if _, err := e2.st.SaveCampaign(mockWorkloadCampaign("Sched2", "s2", 12)); err != nil {
		t.Fatal(err)
	}
	writes2 := countDataWrites(t, e2.st.store)
	runs := e2.st.RunCampaigns(schedulerCtx(context.Background()))
	if len(runs) != 2 {
		t.Fatalf("2 campagnes attendues, obtenu %d", len(runs))
	}
	for _, run := range runs {
		if run.Error != "" || run.Searches != 12 || run.Found != 120 || run.Qualified != 120 {
			t.Fatalf("bilan campagne planifiée inattendu : %+v", run)
		}
	}
	if got := mx2.maxActive.Load(); got <= 1 || got > campaignSearchWorkers {
		t.Fatalf("concurrence de recherche planifiée attendue dans [2,%d], obtenu %d", campaignSearchWorkers, got)
	}
	if got := mai2.maxActive.Load(); got != aiMaxConcurrent {
		t.Fatalf("concurrence LLM planifiée attendue == %d, obtenu %d", aiMaxConcurrent, got)
	}
	if *writes2 != 4 {
		t.Fatalf("écritures data.json attendues == 4 pour 2 campagnes, obtenu %d", *writes2)
	}
}

func TestCampaignRunDeterministicPainAttributionAndBudget(t *testing.T) {
	e := newEnv(t)
	mx := &instrumentedCampaignX{
		fakeX: e.x,
		custom: func(ctx context.Context, q string, _ int) ([]Tweet, error) {
			switch q {
			case "q1":
				// Finish slower than q2 so q2 returns dup-1 first in wall-clock time.
				time.Sleep(35 * time.Millisecond)
				return []Tweet{
					feedTweet("dup-1", "alice", "Je galère avec les logs", 50),
					feedTweet("only-1", "bob", "Je galère aussi", 50),
				}, nil
			case "q2":
				return []Tweet{
					feedTweet("dup-1", "alice", "Je galère avec les logs", 50),
					feedTweet("only-2", "carol", "Je galère encore", 50),
				}, nil
			case "q3":
				return []Tweet{
					feedTweet("only-3", "dan", "Je galère toujours", 50),
				}, nil
			default:
				t.Errorf("recherche hors budget exécutée : %s", q)
				return nil, nil
			}
		},
	}
	e.st.backendFor = func(*Account) (XBackend, error) { return mx, nil }
	// Keep candidates in CandNew by failing AI so we inspect search-phase PainID directly,
	// or inspect Query + PainID before qualification overwrites PainID.
	c, err := e.st.SaveCampaign(&Campaign{
		Account:        "main",
		Name:           "Determinism",
		Active:         true,
		Hours:          "00-24",
		MaxFollowers:   5000,
		RepliesPerDay:  20,
		SearchesPerDay: 3,
		Pains: []Pain{
			{Text: "douleur 1", Searches: []string{"q1"}, Solution: "sol 1", VerifiedOn: "v1", Active: true},
			{Text: "douleur 2", Searches: []string{"q2", "q3", "q4", "q5"}, Solution: "sol 2", VerifiedOn: "v2", Active: true},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	e.ai.fail = func(string) error { return errors.New("skip qualify") }

	r := e.st.RunCampaign(context.Background(), c.ID, true)
	if r.Searches != 3 || mx.calls.Load() != 3 {
		t.Fatalf("budget journalier non respecté : r.Searches=%d calls=%d", r.Searches, mx.calls.Load())
	}
	if r.Found != 4 {
		t.Fatalf("4 candidats uniques attendus, obtenu %d", r.Found)
	}
	d := e.st.store.Snapshot()
	byTweet := map[string]*Candidate{}
	for _, cand := range d.Candidates {
		byTweet[cand.TweetID] = cand
	}
	dup := byTweet["dup-1"]
	if dup == nil {
		t.Fatal("candidat dup-1 introuvable")
	}
	if dup.PainID != c.Pains[0].ID || dup.Query != "q1" {
		t.Fatalf("attribution déterministe attendue (pain=%s, query=q1), obtenu (pain=%s, query=%s)", c.Pains[0].ID, dup.PainID, dup.Query)
	}
	if byTweet["only-2"] == nil || byTweet["only-2"].PainID != c.Pains[1].ID {
		t.Fatalf("only-2 doit appartenir à la douleur 2 : %+v", byTweet["only-2"])
	}
}

func TestCampaignRunQualificationErrorIsolation(t *testing.T) {
	e := newEnv(t)
	mx := &instrumentedCampaignX{fakeX: e.x, perQuery: 15} // 5 queries * 15 = 75 candidates = 5 batches
	e.st.backendFor = func(*Account) (XBackend, error) { return mx, nil }

	batch1Failed := make(chan struct{})
	mai := &instrumentedCampaignAI{
		custom: func(_ context.Context, user string) error {
			// Batch 1 contains candidates from query err_q01; fail it immediately.
			if strings.Contains(user, `auteur="user_err_q01_0"`) {
				close(batch1Failed)
				return errors.New("llm batch failure")
			}
			// Batch 0 waits until batch 1 has failed, then succeeds so worker 0 sees stopped=true afterwards.
			if strings.Contains(user, `auteur="user_err_q00_0"`) {
				<-batch1Failed
				time.Sleep(25 * time.Millisecond)
				return nil
			}
			return nil
		},
	}
	e.st.ai = func(Settings) AI { return mai }

	c, err := e.st.SaveCampaign(mockWorkloadCampaign("ErrIso", "err", 5))
	if err != nil {
		t.Fatal(err)
	}
	writes := countDataWrites(t, e.st.store)
	r := e.st.RunCampaign(context.Background(), c.ID, true)

	if r.Error == "" {
		t.Fatal("r.Error doit contenir l'erreur du lot échoué")
	}
	if r.Found != 75 {
		t.Fatalf("75 candidats trouvés attendus, obtenu %d", r.Found)
	}
	if r.Qualified < 15 {
		t.Fatalf("les candidats du lot réussi doivent être persistés (>=15), obtenu %d", r.Qualified)
	}
	if calls := mai.calls.Load(); calls >= 5 {
		t.Fatalf("l'envoi de nouveaux lots aurait dû s'arrêter après l'erreur, calls=%d/5", calls)
	}
	if *writes != 2 {
		t.Fatalf("2 écritures data.json attendues (recherche + sauvegarde groupée), obtenu %d", *writes)
	}
	d := e.st.store.Snapshot()
	drafted, stillNew := 0, 0
	for _, cand := range d.Candidates {
		if cand.CampaignID != c.ID {
			continue
		}
		switch cand.Status {
		case CandDrafted:
			drafted++
		case CandNew:
			stillNew++
		}
	}
	if drafted != r.Qualified || drafted+stillNew != 75 {
		t.Fatalf("états candidats incohérents : drafted=%d stillNew=%d r.Qualified=%d", drafted, stillNew, r.Qualified)
	}
	foundErrLog := false
	for _, l := range d.Log {
		if l.Level == "error" && strings.Contains(l.Message, "ErrIso") {
			foundErrLog = true
			break
		}
	}
	if !foundErrLog {
		t.Fatalf("journal d'erreur attendu pour la campagne ErrIso : %+v", d.Log)
	}
}

func BenchmarkRunCampaignsMockWorkload(b *testing.B) {
	for _, nCampaigns := range []int{1, 2} {
		b.Run(fmt.Sprintf("%dcampaigns", nCampaigns), func(b *testing.B) {
			for range b.N {
				b.StopTimer()
				store, err := OpenStore(b.TempDir())
				if err != nil {
					b.Fatal(err)
				}
				st := NewStudio(store)
				now := time.Date(2026, 11, 18, 9, 0, 0, 0, time.UTC)
				st.now = func() time.Time { return now }
				st.logf = func(string, ...any) {}
				if err := st.SaveAccount(&Account{Name: "main", Handle: "@moi", Backend: "dryrun", Timezone: "UTC",
					Slots: []string{"09:00"}, DailyLimit: 500}); err != nil {
					b.Fatal(err)
				}
				mx := &instrumentedCampaignX{fakeX: &fakeX{}, delay: 20 * time.Millisecond, perQuery: 10}
				mai := &instrumentedCampaignAI{delay: 40 * time.Millisecond}
				st.backendFor = func(*Account) (XBackend, error) { return mx, nil }
				st.ai = func(Settings) AI { return mai }
				for i := range nCampaigns {
					if _, err := st.SaveCampaign(mockWorkloadCampaign(fmt.Sprintf("Bench%d", i+1), fmt.Sprintf("b%d", i+1), 12)); err != nil {
						b.Fatal(err)
					}
				}
				writes := 0
				origSync := syncFile
				syncFile = func(f *os.File) error {
					if fi, err := f.Stat(); err == nil && !fi.IsDir() && f.Name() == store.path+".tmp" && fi.Size() != probeSize {
						writes++
					}
					return origSync(f)
				}

				b.StartTimer()
				start := time.Now()
				runs := st.RunCampaigns(schedulerCtx(context.Background()))
				elapsed := time.Since(start)
				b.StopTimer()
				syncFile = origSync

				if len(runs) != nCampaigns {
					b.Fatalf("expected %d runs, got %d", nCampaigns, len(runs))
				}
				b.ReportMetric(float64(mx.maxActive.Load()), "max_search_conc")
				b.ReportMetric(float64(mai.maxActive.Load()), "max_llm_conc")
				b.ReportMetric(float64(writes), "data_json_writes")
				b.ReportMetric(float64(elapsed.Milliseconds()), "wall_ms")
			}
		})
	}
}
