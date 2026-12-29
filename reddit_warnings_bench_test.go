package main

import (
	"context"
	"fmt"
	"reflect"
	"regexp"
	"strings"
	"testing"
	"time"
)

func benchRedditData(totalPosts, handledCount, openDrafts, childNames int) *Data {
	now := time.Date(2026, 11, 18, 10, 0, 0, 0, time.UTC)
	names := []string{
		"Léo", "Zoé", "Chloé", "Anne-Sophie", "Raphaël",
		"Maël", "Inès", "Éléna", "Théo", "Noé",
		"Gaël", "Loïc", "Clément", "Anaïs", "Milo",
		"Sacha", "Lina", "Gabriel", "Lou", "Jules",
	}
	if childNames > len(names) {
		childNames = len(names)
	}
	warmupOff := false
	d := &Data{
		Accounts: []*Account{
			{
				Name:    "main",
				Handle:  "@main",
				Backend: "dryrun",
				Sources: SourceSettings{
					Reddit: RedditSettings{
						Subs:       []string{"EntreprendreenFrance", "selfhosted", "daddit"},
						Warmup:     &warmupOff,
						Domain:     "kinflux.co",
						ChildNames: append([]string(nil), names[:childNames]...),
					},
				},
			},
			{
				Name:    "second",
				Handle:  "@second",
				Backend: "dryrun",
				Sources: SourceSettings{
					Reddit: RedditSettings{
						Subs:   []string{"selfhosted"},
						Warmup: &warmupOff,
					},
				},
			},
		},
	}

	posts := make([]*Post, 0, totalPosts)
	// Handled Reddit replies (spread across timestamps; one brand mention every 15 replies, none in the last 12).
	for i := 0; i < handledCount; i++ {
		t := now.Add(-time.Duration(handledCount-i) * time.Hour)
		text := fmt.Sprintf("Voici une réponse utile et concrète sur l'organisation quotidienne numéro %d.", i)
		if i%15 == 0 && i < handledCount-12 {
			text += " Je suis le fondateur de KinFlux, voilà comment on gère ça."
		}
		posts = append(posts, &Post{
			ID:        fmt.Sprintf("rh_%d", i),
			Account:   "main",
			Kind:      kindRedditReply,
			Text:      text,
			Status:    StatusHandled,
			HandledAt: &t,
			Reddit:    &RedditGuard{Sub: "EntreprendreenFrance", Lang: "fr"},
		})
	}

	// Open Reddit drafts (half on r/daddit, half on EntreprendreenFrance; one carries a brand mention).
	for i := 0; i < openDrafts; i++ {
		sub := "EntreprendreenFrance"
		target := "Comment organisez-vous vos suivis clients chaque semaine ?"
		text := fmt.Sprintf("Un tableau simple avec une revue fixe le vendredi matin évite les oublis (cas %d).", i)
		if i%2 == 0 {
			sub = "daddit"
			target = "Mon fils adore construire des cabanes le week-end, avez-vous des idées d'activités calmes ?"
			text = fmt.Sprintf("Chez nous un rituel court avec une lecture et un dessin fonctionne très bien (cas %d).", i)
		}
		if i == 1 {
			text += " Je suis le fondateur de KinFlux, ça aide à centraliser le suivi."
		}
		posts = append(posts, &Post{
			ID:         fmt.Sprintf("rd_%d", i),
			Account:    "main",
			Kind:       kindRedditReply,
			Text:       text,
			TargetText: target,
			Status:     StatusDraft,
			Reddit:     &RedditGuard{Sub: sub, Lang: "fr"},
		})
	}

	// Fill remaining posts with non-Reddit / other-account posts to reach totalPosts.
	for i := len(posts); i < totalPosts; i++ {
		t := now.Add(-time.Duration(i) * time.Minute)
		acct := "main"
		kind := "post"
		status := StatusPublished
		if i%5 == 0 {
			acct = "second"
			kind = kindRedditReply
			status = StatusHandled
		}
		posts = append(posts, &Post{
			ID:        fmt.Sprintf("p_%d", i),
			Account:   acct,
			Kind:      kind,
			Text:      fmt.Sprintf("Publication historique numéro %d sans lien particulier.", i),
			Status:    status,
			HandledAt: &t,
		})
	}
	d.Posts = posts
	return d
}

func BenchmarkRedditRefreshWarnings(b *testing.B) {
	cases := []struct {
		name               string
		posts, handled     int
		drafts, childNames int
	}{
		{"Small", 200, 50, 10, 10},
		{"Medium", 1000, 300, 25, 15},
		{"Large", 3000, 1000, 50, 20},
	}
	for _, tc := range cases {
		b.Run(tc.name, func(b *testing.B) {
			d := benchRedditData(tc.posts, tc.handled, tc.drafts, tc.childNames)
			b.ReportAllocs()
			b.ResetTimer()
			for b.Loop() {
				refreshRedditWarnings(d, "main")
			}
		})
	}
}

func BenchmarkRedditDadditCheck_C20(b *testing.B) {
	d := benchRedditData(200, 10, 5, 20)
	g := &RedditGuard{
		Sub:        "daddit",
		Lang:       "fr",
		ChildNames: d.Accounts[0].Sources.Reddit.ChildNames,
	}
	text := "Un rituel calme le soir avec une histoire courte et une lumière douce aide beaucoup mon aîné à dormir."
	thread := "Mon fils a du mal à s'endormir depuis la rentrée, quels rituels fonctionnent chez vous ?"
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		_ = redditDadditCheck(g, text, thread)
	}
}

func BenchmarkRedditOverview(b *testing.B) {
	store, err := OpenStore(b.TempDir())
	if err != nil {
		b.Fatal(err)
	}
	s := NewStudio(store)
	d := benchRedditData(3000, 1000, 50, 20)
	// Add 3 more non-LinkedIn accounts to exercise multi-account overview.
	for _, name := range []string{"trois", "quatre", "cinq"} {
		d.Accounts = append(d.Accounts, &Account{
			Name:    name,
			Handle:  "@" + name,
			Backend: "dryrun",
			Sources: SourceSettings{Reddit: RedditSettings{Subs: []string{"selfhosted"}}},
		})
	}
	if err := store.Update(func(cur *Data) error {
		*cur = *d
		return nil
	}); err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		_ = s.RedditOverview()
	}
}

// legacyRedditHasWord preserves the original regex semantics for equivalence testing.
func legacyRedditHasWord(text, word string) bool {
	re, err := regexp.Compile(`(?i)(?:^|[^\p{L}])` + regexp.QuoteMeta(word) + `(?:[^\p{L}]|$)`)
	return err == nil && re.MatchString(text)
}

func TestRedditHasWordMatchesLegacyRegex(t *testing.T) {
	cases := []struct {
		text string
		word string
		want bool
	}{
		// Empty inputs
		{"", "Léo", false},
		{"Léo", "", false},
		{"", "", false},
		// ASCII & case folding
		{"Alice went home", "alice", true},
		{"ALICE", "alice", true},
		{"Malice in wonderland", "alice", false},
		{"Alice123", "alice", true}, // digit is not \p{L}
		{"123Alice", "alice", true},
		// Accented French names
		{"Léo adore le vélo", "Léo", true},
		{"LÉO adore le vélo", "Léo", true},
		{"léo", "Léo", true},
		{"Léon adore le vélo", "Léo", false},
		{"Cléo adore le vélo", "Léo", false},
		{"Zoé, viens ici !", "Zoé", true},
		{"ZOÉ!", "Zoé", true},
		{"Chloé-Marie joue", "Chloé", true},
		{"Anne-Sophie est arrivée.", "Anne-Sophie", true},
		{"ANNE-SOPHIE", "Anne-Sophie", true},
		{"Anne-Sophies", "Anne-Sophie", false},
		{"Marie-Anne-Sophie", "Anne-Sophie", true},
		// Punctuation boundaries
		{"(Léo)", "Léo", true},
		{"d'Léo", "Léo", true},
		{"«Chloé»", "Chloé", true},
		{"bonjour,Zoé.", "Zoé", true},
		{"bonjourZoé", "Zoé", false},
		{"Zoébonjour", "Zoé", false},
		// Multi-byte case-folding edge cases (Kelvin sign U+212A <-> K/k, long s U+017F <-> s/S)
		{"\u212Aevin", "kevin", true},
		{"\u017Facha", "sacha", true},
	}

	for _, tc := range cases {
		got := redditHasWord(tc.text, tc.word)
		if got != tc.want {
			t.Errorf("redditHasWord(%q, %q) = %v, want %v", tc.text, tc.word, got, tc.want)
		}
		if tc.word != "" {
			legacy := legacyRedditHasWord(tc.text, tc.word)
			if got != legacy {
				t.Errorf("redditHasWord(%q, %q) = %v, legacy regex = %v", tc.text, tc.word, got, legacy)
			}
		}
	}
}

func TestRefreshRedditWarningsEquivalence(t *testing.T) {
	now := time.Date(2026, 11, 18, 12, 0, 0, 0, time.UTC)
	warmupOn := true
	warmupOff := false

	clonePosts := func(src []*Post) []*Post {
		out := make([]*Post, len(src))
		for i, p := range src {
			cp := *p
			if p.Reddit != nil {
				rg := *p.Reddit
				cp.Reddit = &rg
			}
			cp.Warnings = append([]string(nil), p.Warnings...)
			cp.Tics = append([]Tic(nil), p.Tics...)
			out[i] = &cp
		}
		return out
	}

	makeHandled := func(acct string, n int) []*Post {
		var out []*Post
		for i := 0; i < n; i++ {
			ts := now.Add(-time.Duration(n-i) * time.Hour)
			out = append(out, &Post{
				ID:        fmt.Sprintf("h_%s_%d", acct, i),
				Account:   acct,
				Kind:      kindRedditReply,
				Text:      "Réponse utile sans marque.",
				Status:    StatusHandled,
				HandledAt: &ts,
				Reddit:    &RedditGuard{Sub: "EntreprendreenFrance", Lang: "fr"},
			})
		}
		return out
	}

	scenarios := []struct {
		name    string
		account string
		data    func() *Data
	}{
		{
			name:    "warmup_on",
			account: "main",
			data: func() *Data {
				return &Data{
					Accounts: []*Account{{Name: "main", Sources: SourceSettings{Reddit: RedditSettings{Warmup: &warmupOn, Domain: "kinflux.co"}}}},
					Posts: append(makeHandled("main", 10),
						&Post{ID: "d1", Account: "main", Kind: kindRedditReply, Status: StatusDraft, Text: "Je suis le fondateur de KinFlux.", Reddit: &RedditGuard{Sub: "EntreprendreenFrance", Lang: "fr"}},
						&Post{ID: "d2", Account: "main", Kind: kindRedditReply, Status: StatusDraft, Text: "Réponse sobre sans lien.", Reddit: &RedditGuard{Sub: "selfhosted", Lang: "en"}},
					),
				}
			},
		},
		{
			name:    "warmup_off_single_reservation",
			account: "main",
			data: func() *Data {
				return &Data{
					Accounts: []*Account{{Name: "main", Sources: SourceSettings{Reddit: RedditSettings{Warmup: &warmupOff, Domain: "kinflux.co"}}}},
					Posts: append(makeHandled("main", redditMentionEvery),
						&Post{ID: "d1", Account: "main", Kind: kindRedditReply, Status: StatusDraft, Text: "Un suivi simple. Je suis le fondateur de KinFlux.", Reddit: &RedditGuard{Sub: "EntreprendreenFrance", Lang: "fr"}},
						&Post{ID: "d2", Account: "main", Kind: kindRedditReply, Status: StatusDraft, Text: "Un autre brouillon sans marque.", Reddit: &RedditGuard{Sub: "EntreprendreenFrance", Lang: "fr"}},
					),
				}
			},
		},
		{
			name:    "warmup_off_multiple_reservations",
			account: "main",
			data: func() *Data {
				return &Data{
					Accounts: []*Account{{Name: "main", Sources: SourceSettings{Reddit: RedditSettings{Warmup: &warmupOff, Domain: "kinflux.co"}}}},
					Posts: append(makeHandled("main", redditMentionEvery),
						&Post{ID: "d1", Account: "main", Kind: kindRedditReply, Status: StatusDraft, Text: "Je suis le fondateur de KinFlux (premier).", Reddit: &RedditGuard{Sub: "EntreprendreenFrance", Lang: "fr"}},
						&Post{ID: "d2", Account: "main", Kind: kindRedditReply, Status: StatusDraft, Text: "Je suis le fondateur de KinFlux (second).", Reddit: &RedditGuard{Sub: "EntreprendreenFrance", Lang: "fr"}},
						&Post{ID: "d3", Account: "main", Kind: kindRedditReply, Status: StatusDraft, Text: "Sans mention.", Reddit: &RedditGuard{Sub: "EntreprendreenFrance", Lang: "fr"}},
					),
				}
			},
		},
		{
			name:    "missing_account_fallback",
			account: "ghost",
			data: func() *Data {
				return &Data{
					Posts: []*Post{
						{ID: "d1", Account: "ghost", Kind: kindRedditReply, Status: StatusDraft, Text: "Je suis le fondateur de KinFlux.", Reddit: &RedditGuard{Sub: "EntreprendreenFrance", Lang: "fr"}},
						{ID: "d2", Account: "ghost", Kind: kindRedditReply, Status: StatusDraft, Text: "Texte sans RedditGuard.", Reddit: nil},
					},
				}
			},
		},
		{
			name:    "daddit_child_names",
			account: "main",
			data: func() *Data {
				return &Data{
					Accounts: []*Account{{Name: "main", Sources: SourceSettings{Reddit: RedditSettings{Warmup: &warmupOff, ChildNames: []string{"Léo", "Zoé", "Anne-Sophie"}}}}},
					Posts: append(makeHandled("main", redditMentionEvery),
						&Post{ID: "d1", Account: "main", Kind: kindRedditReply, Status: StatusDraft, Text: "Chez nous Léo dort bien avec un rituel.", TargetText: "Mon fils Lucas a du mal à dormir.", Reddit: &RedditGuard{Sub: "daddit", Lang: "fr"}},
						&Post{ID: "d2", Account: "main", Kind: kindRedditReply, Status: StatusDraft, Text: "Lucas finira par trouver son rythme.", TargetText: "Mon fils Lucas a du mal à dormir.", Reddit: &RedditGuard{Sub: "daddit", Lang: "fr"}},
						&Post{ID: "d3", Account: "main", Kind: kindRedditReply, Status: StatusDraft, Text: "Un rituel simple aide mon aîné.", TargetText: "Mon fils Lucas a du mal à dormir.", Reddit: &RedditGuard{Sub: "daddit", Lang: "fr"}},
					),
				}
			},
		},
	}

	for _, sc := range scenarios {
		t.Run(sc.name, func(t *testing.T) {
			dFast := sc.data()
			dRef := sc.data()
			dRef.Posts = clonePosts(dFast.Posts)

			refreshRedditWarnings(dFast, sc.account)
			for _, p := range dRef.Posts {
				if p.Kind == kindRedditReply && p.Account == sc.account && p.Status == StatusDraft {
					handWarnings(dRef, p)
				}
			}

			for i := range dFast.Posts {
				got, want := dFast.Posts[i], dRef.Posts[i]
				if !reflect.DeepEqual(got.Warnings, want.Warnings) {
					t.Errorf("post %s Warnings mismatch:\ngot:  %#v\nwant: %#v", got.ID, got.Warnings, want.Warnings)
				}
				if !reflect.DeepEqual(got.Tics, want.Tics) {
					t.Errorf("post %s Tics mismatch:\ngot:  %#v\nwant: %#v", got.ID, got.Tics, want.Tics)
				}
			}
		})
	}
}

func TestRedditEditRestoreRewriteAndOverview(t *testing.T) {
	r := newReplyEnv(t, plainFR)
	r.setReddit(t, RedditSettings{Subs: []string{"EntreprendreenFrance"}, Warmup: off()})
	r.publish(t, redditMentionEvery, false) // brand mention allowed

	itA := r.addItem(t, "EntreprendreenFrance", "ea", "Fil A", "comment suivre ses clients ?")
	itB := r.addItem(t, "EntreprendreenFrance", "eb", "Fil B", "comment organiser sa prospection ?")
	a, err := r.draft(t, itA)
	if err != nil {
		t.Fatal(err)
	}
	b, err := r.draft(t, itB)
	if err != nil {
		t.Fatal(err)
	}

	// EditPostOpts on A adding a brand mention must update B's reservation warning.
	if _, err := r.st.EditPostOpts(a.ID, fixMention, EditOptions{}); err != nil {
		t.Fatal(err)
	}
	if gotB := r.st.store.Snapshot().Post(b.ID); !strings.Contains(warnText(gotB), "Pas de mention de KinFlux ici") {
		t.Fatalf("EditPostOpts did not refresh sibling draft B: %v", gotB.Warnings)
	}

	// RestorePost on A back to version 0 (without brand mention) must release B's reservation.
	if _, err := r.st.RestorePost(a.ID, 0); err != nil {
		t.Fatal(err)
	}
	if gotB := r.st.store.Snapshot().Post(b.ID); !strings.Contains(warnText(gotB), "KinFlux peut être cité") {
		t.Fatalf("RestorePost did not release sibling draft B: %v", gotB.Warnings)
	}

	// RewritePost on A producing a brand mention must reserve again and update B.
	r.ai.texts = []string{fixMention}
	if _, err := r.st.RewritePost(context.Background(), a.ID, "cite la marque avec transparence"); err != nil {
		t.Fatal(err)
	}
	if gotB := r.st.store.Snapshot().Post(b.ID); !strings.Contains(warnText(gotB), "Pas de mention de KinFlux ici") {
		t.Fatalf("RewritePost did not refresh sibling draft B: %v", gotB.Warnings)
	}

	// Multi-account RedditOverview must match per-account redditStats and skip LinkedIn accounts.
	if err := r.st.SaveAccount(&Account{Name: "second", Handle: "@second", Backend: "dryrun", Timezone: "UTC", Slots: []string{"09:00"}, DailyLimit: 2}); err != nil {
		t.Fatal(err)
	}
	if err := r.st.SaveAccount(&Account{Name: "li", Handle: "li", Platform: "linkedin", Backend: "linkedin", Line: "perso", Timezone: "UTC", Slots: []string{"09:00"}, DailyLimit: 2}); err != nil {
		t.Fatal(err)
	}
	now := r.now
	if err := r.st.store.Update(func(d *Data) error {
		for i := 0; i < 4; i++ {
			ts := now.Add(-time.Duration(4-i) * time.Hour)
			txt := "Réponse neutre."
			if i == 1 {
				txt = fixMention
			}
			d.Posts = append(d.Posts, &Post{
				ID:        fmt.Sprintf("sec_%d", i),
				Account:   "second",
				Kind:      kindRedditReply,
				Text:      txt,
				Status:    StatusHandled,
				HandledAt: &ts,
			})
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	ov := r.st.RedditOverview()
	accts, ok := ov["accounts"].([]RedditAccountState)
	if !ok {
		t.Fatalf("unexpected accounts type: %T", ov["accounts"])
	}
	if len(accts) != 2 {
		t.Fatalf("expected 2 non-LinkedIn accounts, got %d: %+v", len(accts), accts)
	}
	snap := r.st.store.Snapshot()
	for _, st := range accts {
		want := redditStats(snap, st.Account)
		if st.Stats != want {
			t.Errorf("RedditOverview stats for %s = %+v, want %+v", st.Account, st.Stats, want)
		}
	}
}

func TestRedditWarningsAllocationGuard(t *testing.T) {
	// 1. Large refreshRedditWarnings (P=3,000, H=1,000, D=50, C=20) must allocate < 5 MB/op.
	d := benchRedditData(3000, 1000, 50, 20)
	res := testing.Benchmark(func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			refreshRedditWarnings(d, "main")
		}
	})
	const maxBytesPerOp = 5 * 1024 * 1024
	if got := res.AllocedBytesPerOp(); got >= maxBytesPerOp {
		t.Errorf("refreshRedditWarnings Large allocated %d B/op, want < %d B/op (5 MB)", got, maxBytesPerOp)
	}

	// 2. redditDadditCheck must not allocate regex programs per child name:
	// adding 20 child names must add 0 extra allocations compared to 0 child names.
	text := "Un rituel calme le soir avec une histoire courte et une lumière douce aide beaucoup mon aîné à dormir."
	thread := "Mon fils a du mal à s'endormir depuis la rentrée, quels rituels fonctionnent chez vous ?"
	g0 := &RedditGuard{Sub: "daddit", Lang: "fr"}
	g20 := &RedditGuard{Sub: "daddit", Lang: "fr", ChildNames: d.Accounts[0].Sources.Reddit.ChildNames}

	allocs0 := testing.AllocsPerRun(50, func() {
		_ = redditDadditCheck(g0, text, thread)
	})
	allocs20 := testing.AllocsPerRun(50, func() {
		_ = redditDadditCheck(g20, text, thread)
	})
	if allocs20 > allocs0 {
		t.Errorf("redditDadditCheck allocated more with 20 child names (%.1f allocs) than with 0 (%.1f allocs); expected zero per-child-name regex allocations", allocs20, allocs0)
	}
	if allocsWord := testing.AllocsPerRun(100, func() {
		_ = redditHasWord(text, "Anne-Sophie")
	}); allocsWord != 0 {
		t.Errorf("redditHasWord allocated %.1f allocs/run, want 0", allocsWord)
	}
}
