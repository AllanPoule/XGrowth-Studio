package main

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func getStateRaw(t *testing.T, url, ifNoneMatch string) (*http.Response, []byte) {
	t.Helper()
	req, err := http.NewRequest("GET", url, nil)
	if err != nil {
		t.Fatal(err)
	}
	if ifNoneMatch != "" {
		req.Header.Set("If-None-Match", ifNoneMatch)
	}
	resp, err := (&http.Client{}).Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	return resp, b
}

func TestAPIStateETagAnd304(t *testing.T) {
	e := newEnv(t)
	now := time.Date(2026, 6, 15, 10, 0, 0, 0, time.UTC)
	e.st.now = func() time.Time { return now }
	srv := httptest.NewServer(buildHandler(e.st, ServeOptions{NoAuth: true}))
	defer srv.Close()

	// 1. Premier appel : 200 OK avec ETag non vide
	resp, body := getStateRaw(t, srv.URL+"/api/state?slim=1&view=queue", "")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("statut attendu 200, reçu %d", resp.StatusCode)
	}
	etag1 := resp.Header.Get("ETag")
	if etag1 == "" {
		t.Fatal("ETag manquant sur GET /api/state")
	}
	if len(body) == 0 {
		t.Fatal("corps vide sur 200 OK")
	}

	// 2. Même If-None-Match : 304 Not Modified et corps vide
	resp, body = getStateRaw(t, srv.URL+"/api/state?slim=1&view=queue", etag1)
	if resp.StatusCode != http.StatusNotModified {
		t.Fatalf("statut attendu 304, reçu %d", resp.StatusCode)
	}
	if len(body) != 0 {
		t.Fatalf("corps non vide sur 304 : %d octets", len(body))
	}

	// 3. If-None-Match faible ou liste : 304 également
	resp, _ = getStateRaw(t, srv.URL+"/api/state?slim=1&view=queue", `"autre", W/`+etag1)
	if resp.StatusCode != http.StatusNotModified {
		t.Fatalf("statut attendu 304 avec ETag faible/liste, reçu %d", resp.StatusCode)
	}

	// 4. Autre vue : ETag différent, 200 OK
	resp, _ = getStateRaw(t, srv.URL+"/api/state?slim=1&view=compose", etag1)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("autre vue : statut attendu 200, reçu %d", resp.StatusCode)
	}
	if resp.Header.Get("ETag") == etag1 {
		t.Fatalf("l'ETag doit changer selon la vue : %s", etag1)
	}

	// 5. Mutation en mémoire via l'API : nouvel ETag et 200 OK
	if st, _ := call(t, &http.Client{}, "POST", srv.URL+"/api/settings", `{"minGapMinutes":45}`); st != 200 {
		t.Fatalf("POST /api/settings : %d", st)
	}
	resp, _ = getStateRaw(t, srv.URL+"/api/state?slim=1&view=queue", etag1)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("après mutation : statut attendu 200, reçu %d", resp.StatusCode)
	}
	etag2 := resp.Header.Get("ETag")
	if etag2 == "" || etag2 == etag1 {
		t.Fatalf("ETag inchangé après mutation : %q -> %q", etag1, etag2)
	}

	// 6. Modification externe de data.json (simulation d'un processus CLI) :
	// reload détecte le changement de modTime, incrémente rev et invalide l'ETag.
	dataPath := filepath.Join(e.st.store.Dir(), "data.json")
	raw, err := os.ReadFile(dataPath)
	if err != nil {
		t.Fatal(err)
	}
	var disk Data
	if err := json.Unmarshal(raw, &disk); err != nil {
		t.Fatal(err)
	}
	disk.Settings.MinGapMinutes = 75
	updated, err := json.MarshalIndent(&disk, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dataPath, updated, 0o600); err != nil {
		t.Fatal(err)
	}
	future := time.Now().Add(5 * time.Second)
	if err := os.Chtimes(dataPath, future, future); err != nil {
		t.Fatal(err)
	}

	resp, body = getStateRaw(t, srv.URL+"/api/state?slim=1&view=queue", etag2)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("après écriture externe : statut attendu 200, reçu %d", resp.StatusCode)
	}
	etag3 := resp.Header.Get("ETag")
	if etag3 == "" || etag3 == etag2 {
		t.Fatalf("ETag inchangé après écriture externe : %q -> %q", etag2, etag3)
	}
	var env struct {
		OK   bool `json:"ok"`
		Data struct {
			Settings Settings `json:"settings"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &env); err != nil {
		t.Fatal(err)
	}
	if env.Data.Settings.MinGapMinutes != 75 {
		t.Fatalf("modification externe non relue : minGapMinutes=%d", env.Data.Settings.MinGapMinutes)
	}

	// 7. Changement de jour UTC : nouvel ETag
	now = now.Add(24 * time.Hour)
	resp, _ = getStateRaw(t, srv.URL+"/api/state?slim=1&view=queue", etag3)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("changement de jour UTC : statut attendu 200, reçu %d", resp.StatusCode)
	}
	if resp.Header.Get("ETag") == etag3 {
		t.Fatalf("ETag inchangé après changement de jour UTC : %s", etag3)
	}
}

func TestAPIStateSlimQueueAndViews(t *testing.T) {
	e := newEnv(t)
	now := time.Date(2026, 6, 15, 12, 0, 0, 0, time.UTC)
	e.st.now = func() time.Time { return now }

	activeStatuses := []string{
		StatusDraft, StatusFailed, StatusScheduled, StatusValidated,
		StatusPublishing, StatusUncertain, StatusManual,
	}
	if err := e.st.store.Update(func(d *Data) error {
		d.Settings.PostTypes = DefaultPostTypes
		for i, st := range activeStatuses {
			sched := now.Add(time.Duration(i+1) * time.Hour)
			p := &Post{
				ID:        fmt.Sprintf("p_active_%d", i),
				Account:   "main",
				Kind:      "post",
				Text:      "active " + st,
				Status:    st,
				CreatedAt: now,
				UpdatedAt: now,
			}
			if st == StatusScheduled || st == StatusValidated || st == StatusManual {
				p.ScheduledAt = &sched
			}
			d.Posts = append(d.Posts, p)
		}
		for i := 0; i < 60; i++ {
			pubAt := now.Add(-time.Duration(40+i) * 24 * time.Hour)
			d.Posts = append(d.Posts, &Post{
				ID:          fmt.Sprintf("p_pub_%d", i),
				Account:     "main",
				Kind:        "post",
				Text:        fmt.Sprintf("published post %d", i),
				Status:      StatusPublished,
				PublishedAt: &pubAt,
				CreatedAt:   pubAt,
				UpdatedAt:   pubAt,
				Metrics:     &Metrics{Views: 500 + i, Likes: 10, EngagementRate: 2.0, ViewsKnown: true},
			})
		}
		dec := now.Add(-5 * 24 * time.Hour)
		d.RuleProposals = append(d.RuleProposals, &RuleProposal{
			ID: "r1", Account: "main", Text: "Reste concis", Status: RuleAccepted, CreatedAt: dec, DecidedAt: &dec,
		})
		d.Learnings = append(d.Learnings, Learning{ID: "l1", Account: "main", Text: "trop long", CreatedAt: now})
		d.Ideas = append(d.Ideas, &Idea{ID: "id1", Account: "main", Title: "Idée", Status: IdeaProposed, CreatedAt: now})
		d.Campaigns = append(d.Campaigns, &Campaign{ID: "c1", Account: "main", Name: "Camp", Active: true, RepliesPerDay: 5, Hours: "08-22"})
		d.Candidates = append(d.Candidates, &Candidate{ID: "cand1", CampaignID: "c1", Author: "alice", Text: "help", Status: CandDismissed, FoundAt: now})
		d.Log = append(d.Log, LogEntry{At: now, Level: "info", Message: "ok"})
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	srv := httptest.NewServer(buildHandler(e.st, ServeOptions{NoAuth: true}))
	defer srv.Close()

	// GET /api/state?slim=1&view=queue
	st, m := call(t, &http.Client{}, "GET", srv.URL+"/api/state?slim=1&view=queue", "")
	if st != 200 {
		t.Fatalf("slim queue : %d", st)
	}
	data := m["data"].(map[string]any)
	for _, omitted := range []string{
		"perf", "calendar", "defaults", "commentsDefault", "feedbackCategories", "version",
		"rulesReview", "typeMix", "campaignStats", "inboxState", "learnings", "rules", "ideas", "candidates", "log",
	} {
		if _, exists := data[omitted]; exists {
			t.Errorf("view=queue ne doit pas inclure %q", omitted)
		}
	}
	for _, required := range []string{"accounts", "posts", "items", "settings", "mediaLimits", "campaigns", "linkedin", "control", "inbox", "ai"} {
		if _, exists := data[required]; !exists {
			t.Errorf("view=queue doit inclure %q", required)
		}
	}
	posts := data["posts"].([]any)
	if len(posts) != len(activeStatuses) {
		t.Fatalf("view=queue : attendu %d posts actifs, reçu %d", len(activeStatuses), len(posts))
	}
	seen := map[string]bool{}
	for _, raw := range posts {
		seen[raw.(map[string]any)["status"].(string)] = true
	}
	for _, s := range activeStatuses {
		if !seen[s] {
			t.Errorf("statut actif %q manquant dans slim view=queue", s)
		}
	}

	// GET /api/state?slim=1&view=compose -> typeMix + ideas présents, autres omis
	_, m = call(t, &http.Client{}, "GET", srv.URL+"/api/state?slim=1&view=compose", "")
	data = m["data"].(map[string]any)
	if _, ok := data["typeMix"]; !ok {
		t.Error("view=compose doit inclure typeMix")
	}
	if _, ok := data["ideas"]; !ok {
		t.Error("view=compose doit inclure ideas")
	}
	if _, ok := data["rulesReview"]; ok {
		t.Error("view=compose ne doit pas inclure rulesReview")
	}

	// GET /api/state?slim=1&view=comments -> campaignStats + candidates présents
	_, m = call(t, &http.Client{}, "GET", srv.URL+"/api/state?slim=1&view=comments", "")
	data = m["data"].(map[string]any)
	if _, ok := data["campaignStats"]; !ok {
		t.Error("view=comments doit inclure campaignStats")
	}
	if _, ok := data["candidates"]; !ok {
		t.Error("view=comments doit inclure candidates")
	}

	// GET /api/state?slim=1&view=settings -> learnings, rules, rulesReview, typeMix, log présents
	_, m = call(t, &http.Client{}, "GET", srv.URL+"/api/state?slim=1&view=settings", "")
	data = m["data"].(map[string]any)
	for _, k := range []string{"learnings", "rules", "rulesReview", "typeMix", "log"} {
		if _, ok := data[k]; !ok {
			t.Errorf("view=settings doit inclure %q", k)
		}
	}
	if _, ok := data["perf"]; ok {
		t.Error("view=settings ne doit pas inclure perf")
	}

	// GET /api/state (par défaut, sans paramètre) -> schéma complet conservé
	_, m = call(t, &http.Client{}, "GET", srv.URL+"/api/state", "")
	data = m["data"].(map[string]any)
	for _, k := range []string{"perf", "calendar", "defaults", "commentsDefault", "feedbackCategories", "version", "rulesReview", "typeMix", "campaignStats", "inboxState"} {
		if _, ok := data[k]; !ok {
			t.Errorf("GET /api/state par défaut doit inclure %q", k)
		}
	}
	if got := len(data["posts"].([]any)); got != len(activeStatuses)+60 {
		t.Fatalf("GET /api/state par défaut : attendu %d posts, reçu %d", len(activeStatuses)+60, got)
	}
}

func TestCompareRuleAndCampaignStatsParity(t *testing.T) {
	now := time.Date(2026, 6, 15, 14, 0, 0, 0, time.UTC)
	dec := now.Add(-10 * 24 * time.Hour)
	before1 := dec.Add(-3 * 24 * time.Hour)
	before2 := dec.Add(-2 * 24 * time.Hour)
	after1 := dec.Add(2 * 24 * time.Hour)
	after2 := dec.Add(4 * 24 * time.Hour)
	todayParis := time.Date(2026, 6, 15, 8, 0, 0, 0, time.UTC)
	yesterdayParis := time.Date(2026, 6, 14, 10, 0, 0, 0, time.UTC)

	d := &Data{
		Accounts: []*Account{
			{Name: "main", Handle: "main", Timezone: "Europe/Paris"},
			{Name: "li", Handle: "li", Platform: PlatformLinkedIn, Timezone: "America/New_York"},
		},
		Campaigns: []*Campaign{
			{ID: "c1", Account: "main", Name: "C1"},
			{ID: "c2", Account: "li", Name: "C2"},
			{ID: "c3", Account: "missing", Name: "C3"},
		},
		Posts: []*Post{
			{ID: "p1", Account: "main", Status: StatusPublished, PublishedAt: &before1, Metrics: &Metrics{Views: 1000, EngagementRate: 4.5, ViewsKnown: true}},
			{ID: "p2", Account: "main", Status: StatusPublished, PublishedAt: &before2, TweetID: "dry-1", Metrics: &Metrics{Views: 999, EngagementRate: 9.0, ViewsKnown: true}},
			{ID: "p3", Account: "main", Status: StatusPublished, PublishedAt: &after1, Metrics: &Metrics{Views: 0, EngagementRate: 0, ViewsKnown: true}},
			{ID: "p4", Account: "main", Status: StatusPublished, PublishedAt: &after2, Metrics: &Metrics{Views: 2000, EngagementRate: 6.0, ViewsKnown: true}},
			{ID: "p5", Account: "li", Status: StatusPublished, PublishedAt: &after1, Metrics: &Metrics{Views: 500, EngagementRate: 5.0, ViewsKnown: true}},
			{ID: "p6", Account: "main", Status: StatusPublished, PublishedAt: &todayParis, CampaignID: "c1"},
			{ID: "p7", Account: "main", Status: StatusPublished, PublishedAt: &yesterdayParis, CampaignID: "c1"},
			{ID: "p8", Account: "main", Status: StatusDraft, CampaignID: "c1"},
			{ID: "p9", Account: "main", Status: StatusDraft, CampaignID: "c1"},
			{ID: "p10", Account: "li", Status: StatusPublished, PublishedAt: &todayParis, CampaignID: "c2"},
		},
	}

	// Parité compareRule vs implémentation de référence (statPostOf + groupOf)
	baselineCompare := func(r *RuleProposal) RuleCompare {
		at := *r.DecidedAt
		span := time.Duration(ruleCompareDays) * 24 * time.Hour
		var before, after []StatPost
		for _, p := range d.Posts {
			if p.Status != StatusPublished || p.PublishedAt == nil || (r.Account != "" && !strings.EqualFold(p.Account, r.Account)) {
				continue
			}
			switch t := *p.PublishedAt; {
			case t.Before(at) && !t.Before(at.Add(-span)):
				before = append(before, statPostOf(d, p))
			case !t.Before(at) && t.Before(at.Add(span)) && !t.After(now):
				after = append(after, statPostOf(d, p))
			}
		}
		afterDays := int(min(span, max(0, now.Sub(at))) / (24 * time.Hour))
		return RuleCompare{At: at, Days: ruleCompareDays, AfterDays: afterDays, Before: groupOf("before", "Avant", before), After: groupOf("after", "Après", after), Note: ruleCompareNote}
	}

	for _, acc := range []string{"main", "li", ""} {
		r := &RuleProposal{ID: "r_" + acc, Account: acc, Status: RuleAccepted, DecidedAt: &dec}
		got, ok := compareRule(d, r, now)
		if !ok {
			t.Fatalf("compareRule(%q) : ok=false", acc)
		}
		want := baselineCompare(r)
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("compareRule(%q) divergence :\ngot:  %+v\nwant: %+v", acc, got, want)
		}
	}

	// Parité campaignStats vs SentToday + comptage des brouillons
	gotStats := campaignStats(d, now)
	wantStats := map[string]map[string]int{}
	for _, c := range d.Campaigns {
		drafts := 0
		for _, p := range d.Posts {
			if p.CampaignID == c.ID && p.Status == StatusDraft {
				drafts++
			}
		}
		wantStats[c.ID] = map[string]int{"sentToday": SentToday(d, c, now), "toValidate": drafts}
	}
	if !reflect.DeepEqual(gotStats, wantStats) {
		t.Fatalf("campaignStats divergence :\ngot:  %v\nwant: %v", gotStats, wantStats)
	}
}

func seedLargeStudio(b *testing.B) (*Studio, http.Handler) {
	b.Helper()
	store, err := OpenStore(b.TempDir())
	if err != nil {
		b.Fatal(err)
	}
	store.noFsync = true
	now := time.Date(2026, 6, 15, 12, 0, 0, 0, time.UTC)
	if err := store.Update(func(d *Data) error {
		d.Settings.Onboarded = true
		d.Settings.PostTypes = DefaultPostTypes
		d.Accounts = []*Account{
			{Name: "main", Handle: "main", Backend: "dryrun", Timezone: "Europe/Paris", Slots: []string{"09:00", "17:00"}},
			{Name: "second", Handle: "second", Backend: "dryrun", Timezone: "America/New_York", Slots: []string{"10:00"}},
		}
		d.Campaigns = []*Campaign{
			{ID: "c1", Account: "main", Name: "Camp 1", Active: true, RepliesPerDay: 5, Hours: "08-22"},
			{ID: "c2", Account: "second", Name: "Camp 2", Active: true, RepliesPerDay: 5, Hours: "08-22"},
		}
		for i := 0; i < 2000; i++ {
			pubAt := now.Add(-time.Duration(i%180) * 24 * time.Hour)
			acc := "main"
			if i%3 == 0 {
				acc = "second"
			}
			campID := ""
			if i%20 == 0 {
				campID = "c1"
			}
			d.Posts = append(d.Posts, &Post{
				ID:          fmt.Sprintf("p_%04d", i),
				Account:     acc,
				Kind:        "post",
				Text:        fmt.Sprintf("Post historique numéro %d avec un texte réaliste pour mesurer la sérialisation et le calcul d'agrégats.", i),
				AIText:      fmt.Sprintf("Texte IA initial %d", i),
				PostType:    DefaultPostTypes[i%len(DefaultPostTypes)].Key,
				Status:      StatusPublished,
				CampaignID:  campID,
				PublishedAt: &pubAt,
				CreatedAt:   pubAt,
				UpdatedAt:   pubAt,
				Metrics:     &Metrics{Views: 400 + (i*37)%5000, Likes: 10 + i%50, Retweets: i % 10, Replies: i % 8, EngagementRate: float64(1+i%7) + 0.2, ViewsKnown: true, UpdatedAt: pubAt.Add(24 * time.Hour)},
			})
		}
		for i := 0; i < 15; i++ {
			sched := now.Add(time.Duration(i+1) * time.Hour)
			st := StatusDraft
			if i >= 10 {
				st = StatusScheduled
			}
			p := &Post{ID: fmt.Sprintf("p_act_%d", i), Account: "main", Kind: "post", Text: fmt.Sprintf("Brouillon actif %d", i), Status: st, CreatedAt: now, UpdatedAt: now}
			if st == StatusScheduled {
				p.ScheduledAt = &sched
			}
			d.Posts = append(d.Posts, p)
		}
		for i := 0; i < 20; i++ {
			dec := now.Add(-time.Duration(5+i*3) * 24 * time.Hour)
			d.RuleProposals = append(d.RuleProposals, &RuleProposal{
				ID:        fmt.Sprintf("r_%02d", i),
				Account:   "main",
				Text:      fmt.Sprintf("Règle éditoriale numéro %d : garder un angle concret et mesurable", i),
				Status:    RuleAccepted,
				CreatedAt: dec,
				DecidedAt: &dec,
			})
		}
		for i := 0; i < 100; i++ {
			d.Learnings = append(d.Learnings, Learning{
				ID:        fmt.Sprintf("l_%03d", i),
				Account:   "main",
				Text:      fmt.Sprintf("Retour %d", i),
				Before:    "Texte avant correction",
				After:     "Texte après correction",
				CreatedAt: now,
			})
		}
		return nil
	}); err != nil {
		b.Fatal(err)
	}
	st := NewStudio(store)
	st.now = func() time.Time { return now }
	h := buildHandler(st, ServeOptions{NoAuth: true})
	return st, h
}

func BenchmarkAPIState(b *testing.B) {
	st, h := seedLargeStudio(b)

	b.Run("BaselineUncached", func(b *testing.B) {
		b.ReportAllocs()
		var lastBytes int64
		for i := 0; i < b.N; i++ {
			d := st.store.Snapshot()
			now := st.now()
			mix := map[string]TypeMix{}
			for _, a := range d.Accounts {
				if types := PostTypesFor(a, d.Settings); len(types) > 0 {
					mix[a.Name] = ComputeTypeMix(d, a.Name, types, now)
				}
			}
			perf := map[string]PerfDigest{}
			for _, a := range d.Accounts {
				perf[a.Name] = ComputePerfDigest(d, a.Name, now)
			}
			w := httptest.NewRecorder()
			reply(w, map[string]any{
				"accounts": orEmpty(d.Accounts), "posts": orEmpty(d.Posts), "items": orEmpty(d.Items), "settings": d.Settings,
				"learnings": orEmpty(d.Learnings), "rules": orEmpty(sortedRules(d.RuleProposals)), "rulesReview": ComputeRulesReview(d, now), "typeMix": mix, "perf": perf, "ideas": orEmpty(d.Ideas),
				"feedbackCategories": FeedbackCategories, "mediaLimits": mediaLimitsByAccount(d),
				"campaigns": orEmpty(d.Campaigns), "candidates": orEmpty(sortedCandidates(d.Candidates, 300)), "campaignStats": campaignStats(d, now),
				"commentsDefault": DefaultCommentsPrompt,
				"defaults":        map[string]any{"prompts": DefaultPrompts, "postTypes": DefaultPostTypes, "linkedin": map[string]any{"maxChars": linkedinMaxChars, "lines": linkedinLines}},
				"linkedin":        map[string]any{"configured": st.liCfg().configured(), "accounts": st.linkedinStates(d)},
				"control":         st.ControlReport(d),
				"inbox":           orEmpty(inboxView(d, 300)), "inboxState": inboxStatus(d, now),
				"log": orEmpty(d.Log), "calendar": orEmpty(calendar(d, 21, now)),
				"ai": map[string]string{"provider": d.Settings.AIProvider, "model": d.Settings.Model}, "version": version,
			}, nil)
			lastBytes = int64(w.Body.Len())
		}
		b.ReportMetric(float64(lastBytes), "bytes/resp")
	})

	b.Run("FullCached", func(b *testing.B) {
		// Préchauffe le cache une fois
		w0 := httptest.NewRecorder()
		h.ServeHTTP(w0, httptest.NewRequest("GET", "http://127.0.0.1/api/state", nil))
		if w0.Code != http.StatusOK {
			b.Fatalf("expected 200, got %d: %s", w0.Code, w0.Body.String())
		}
		b.ReportAllocs()
		b.ResetTimer()
		var lastBytes int64
		for i := 0; i < b.N; i++ {
			w := httptest.NewRecorder()
			h.ServeHTTP(w, httptest.NewRequest("GET", "http://127.0.0.1/api/state", nil))
			if w.Code != http.StatusOK {
				b.Fatalf("expected 200, got %d", w.Code)
			}
			lastBytes = int64(w.Body.Len())
		}
		b.ReportMetric(float64(lastBytes), "bytes/resp")
	})

	b.Run("SlimQueue", func(b *testing.B) {
		b.ReportAllocs()
		var lastBytes int64
		for i := 0; i < b.N; i++ {
			w := httptest.NewRecorder()
			h.ServeHTTP(w, httptest.NewRequest("GET", "http://127.0.0.1/api/state?slim=1&view=queue", nil))
			if w.Code != http.StatusOK {
				b.Fatalf("expected 200, got %d", w.Code)
			}
			lastBytes = int64(w.Body.Len())
		}
		b.ReportMetric(float64(lastBytes), "bytes/resp")
	})

	b.Run("SlimQueue304", func(b *testing.B) {
		w0 := httptest.NewRecorder()
		h.ServeHTTP(w0, httptest.NewRequest("GET", "http://127.0.0.1/api/state?slim=1&view=queue", nil))
		if w0.Code != http.StatusOK {
			b.Fatalf("expected 200, got %d: %s", w0.Code, w0.Body.String())
		}
		etag := w0.Header().Get("ETag")
		b.ReportAllocs()
		b.ResetTimer()
		var lastBytes int64
		for i := 0; i < b.N; i++ {
			req := httptest.NewRequest("GET", "http://127.0.0.1/api/state?slim=1&view=queue", nil)
			req.Header.Set("If-None-Match", etag)
			w := httptest.NewRecorder()
			h.ServeHTTP(w, req)
			if w.Code != http.StatusNotModified {
				b.Fatalf("expected 304, got %d", w.Code)
			}
			lastBytes = int64(w.Body.Len())
		}
		b.ReportMetric(float64(lastBytes), "bytes/resp")
	})
}
