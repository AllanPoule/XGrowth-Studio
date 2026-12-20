package main

import (
	"fmt"
	"testing"
	"time"
)

func TestLocationCacheAndDynamicLocal(t *testing.T) {
	paris1 := location(&Account{Timezone: "Europe/Paris"})
	paris2 := location(&Account{Timezone: "Europe/Paris"})
	if paris1 != paris2 {
		t.Fatalf("location(Europe/Paris) should return cached *time.Location pointer")
	}
	if paris1.String() != "Europe/Paris" {
		t.Fatalf("unexpected location: %s", paris1.String())
	}

	saved := time.Local
	defer func() { time.Local = saved }()

	z1 := time.FixedZone("test-z1", -4*3600)
	z2 := time.FixedZone("test-z2", 3*3600)

	for _, tz := range []string{"", "Local", "Not/A_Real_Timezone"} {
		time.Local = z1
		if got := location(&Account{Timezone: tz}); got != z1 {
			t.Fatalf("tz=%q with z1: got %v, want %v", tz, got, z1)
		}
		time.Local = z2
		if got := location(&Account{Timezone: tz}); got != z2 {
			t.Fatalf("tz=%q with z2: got %v, want %v (must not cache time.Local)", tz, got, z2)
		}
	}
}

func TestNextSlotEdgeCases(t *testing.T) {
	loc, err := time.LoadLocation("Europe/Paris")
	if err != nil {
		t.Skip("Europe/Paris timezone unavailable")
	}

	// Test MinGapMinutes == 0 (exact match blocked, 1 min apart allowed),
	// positive MinGapMinutes (exact boundary diff == gap allowed, diff < gap blocked),
	// handOnly exclusion, countsForCap weekly cap, and skipID.
	a := &Account{
		Name:       "acc",
		Platform:   PlatformLinkedIn,
		Line:       "perso",
		Timezone:   "Europe/Paris",
		Slots:      []string{"09:00", "10:00", "11:00"},
		DailyLimit: 2,
		WeeklyCap:  2,
	}
	t09 := time.Date(2026, 3, 28, 9, 0, 0, 0, loc) // Saturday before DST spring forward
	t0930 := time.Date(2026, 3, 28, 9, 30, 0, 0, loc)
	tMon := time.Date(2026, 3, 23, 9, 0, 0, 0, loc) // Monday of the same week
	tOld := time.Date(2025, 1, 1, 9, 0, 0, 0, loc)  // Historical post outside horizon

	d := &Data{
		Settings: Settings{MinGapMinutes: 0},
		Accounts: []*Account{a},
		Posts: []*Post{
			{ID: "old", Account: "acc", Kind: "post", Status: StatusPublished, PublishedAt: &tOld},
			{ID: "p1", Account: "acc", Kind: "post", Status: StatusScheduled, ScheduledAt: &t09},
			// handOnly LinkedIn reply at 10:00 must not block NextSlot or count for daily/weekly cap
			{ID: "reply", Account: "acc", Kind: "reply", Status: StatusManual, ScheduledAt: &t0930},
		},
	}

	after := time.Date(2026, 3, 28, 8, 0, 0, 0, loc)

	// With gap == 0: 09:00 is taken by p1 (diff == 0), so 10:00 is chosen.
	got, err := NextSlot(d, a, after, "")
	want := time.Date(2026, 3, 28, 10, 0, 0, 0, loc)
	if err != nil || !got.Equal(want) {
		t.Fatalf("gap=0: got %v (%v), want %v", got.In(loc), err, want)
	}

	// With skipID == "p1": 09:00 is free again.
	got, err = NextSlot(d, a, after, "p1")
	if err != nil || !got.Equal(t09) {
		t.Fatalf("skipID=p1: got %v (%v), want %v", got.In(loc), err, t09)
	}

	// With gap == 60m: diff(10:00, 09:00) == 60m == gap -> allowed!
	d.Settings.MinGapMinutes = 60
	got, err = NextSlot(d, a, after, "")
	if err != nil || !got.Equal(want) {
		t.Fatalf("gap=60m exact boundary: got %v (%v), want %v", got.In(loc), err, want)
	}

	// With gap == 61m: diff(10:00, 09:00) == 60m < 61m -> blocked, picks 11:00!
	d.Settings.MinGapMinutes = 61
	got, err = NextSlot(d, a, after, "")
	want11 := time.Date(2026, 3, 28, 11, 0, 0, 0, loc)
	if err != nil || !got.Equal(want11) {
		t.Fatalf("gap=61m: got %v (%v), want %v", got.In(loc), err, want11)
	}

	// Add a published post on Monday of the same week -> weekly cap (2) is now full for Mar 23-29!
	// Next free slot must jump across DST (Mar 29) to Monday Mar 30 09:00 CEST.
	d.Posts = append(d.Posts, &Post{ID: "mon", Account: "acc", Kind: "post", Status: StatusPublished, PublishedAt: &tMon})
	got, err = NextSlot(d, a, after, "")
	wantMon := time.Date(2026, 3, 30, 9, 0, 0, 0, loc)
	if err != nil || !got.Equal(wantMon) {
		t.Fatalf("weekly cap across DST: got %v (%v), want %v", got.In(loc), err, wantMon)
	}
}

func TestNextReplySlotEdgeCases(t *testing.T) {
	loc := time.UTC
	a := &Account{Name: "main", Timezone: "UTC"}
	c := &Campaign{
		ID:            "camp1",
		Account:       "main",
		Hours:         "08-22",
		GapMinutes:    15,
		RepliesPerDay: 5,
	}

	base := time.Date(2026, 11, 18, 10, 0, 0, 0, loc)
	// Dense chain of replies in unsorted order + historical replies from months ago
	rOld := base.AddDate(0, -2, 0)
	rEarlyToday := time.Date(2026, 11, 18, 8, 30, 0, 0, loc)
	r1 := time.Date(2026, 11, 18, 10, 5, 0, 0, loc)
	r2 := time.Date(2026, 11, 18, 10, 15, 0, 0, loc)
	r3 := time.Date(2026, 11, 18, 10, 25, 0, 0, loc)

	d := &Data{
		Accounts: []*Account{a},
		Posts: []*Post{
			{ID: "old", Account: "main", CampaignID: c.ID, Status: StatusPublished, PublishedAt: &rOld},
			{ID: "early", Account: "main", CampaignID: c.ID, Status: StatusPublished, PublishedAt: &rEarlyToday},
			{ID: "r3", Account: "main", CampaignID: c.ID, Status: StatusScheduled, ScheduledAt: &r3},
			{ID: "r1", Account: "main", CampaignID: c.ID, Status: StatusScheduled, ScheduledAt: &r1},
			{ID: "r2", Account: "main", CampaignID: c.ID, Status: StatusScheduled, ScheduledAt: &r2},
		},
	}

	// cand starts at 10:01 -> conflicts with r1 (10:05) -> 10:20 -> conflicts with r2 (10:15) -> 10:30 -> conflicts with r3 (10:25) -> 10:40
	got, err := nextReplySlot(d, a, c, base, "")
	want := time.Date(2026, 11, 18, 10, 40, 0, 0, loc)
	if err != nil || !got.Equal(want) {
		t.Fatalf("dense chain: got %v (%v), want %v", got, err, want)
	}

	// With RepliesPerDay == 4: today already has 4 replies (early, r1, r2, r3), so must move to tomorrow 08:00.
	c.RepliesPerDay = 4
	got, err = nextReplySlot(d, a, c, base, "")
	wantNextDay := time.Date(2026, 11, 19, 8, 0, 0, 0, loc)
	if err != nil || !got.Equal(wantNextDay) {
		t.Fatalf("daily limit reached: got %v (%v), want %v", got, err, wantNextDay)
	}

	// With skipID == "r2": today has only 3 non-skipped replies, so fits today after r1 (10:20 conflicts with r3 at 10:25 -> 10:40).
	got, err = nextReplySlot(d, a, c, base, "r2")
	if err != nil || !got.Equal(want) {
		t.Fatalf("skipID=r2: got %v (%v), want %v", got, err, want)
	}

	// With GapMinutes == 0: 10:01 is immediately free (when daily limit allows).
	c.RepliesPerDay = 10
	c.GapMinutes = 0
	got, err = nextReplySlot(d, a, c, base, "")
	wantImmediate := time.Date(2026, 11, 18, 10, 1, 0, 0, loc)
	if err != nil || !got.Equal(wantImmediate) {
		t.Fatalf("gap=0: got %v (%v), want %v", got, err, wantImmediate)
	}
}

func makeHistoryData(nHistory int, mode string) (*Data, *Account, *Campaign, time.Time) {
	loc, err := time.LoadLocation("Europe/Paris")
	if err != nil {
		loc = time.UTC
	}
	now := time.Date(2026, 11, 18, 8, 0, 0, 0, loc)
	j := 15
	a := &Account{
		Name:       "main",
		Handle:     "main",
		Timezone:   loc.String(),
		Slots:      []string{"09:00", "13:00", "18:00"},
		DailyLimit: 2,
		WeeklyCap:  10,
	}
	if mode == "window" {
		a.Timing = Timing{Mode: "window", Start: "08:00", End: "22:00", GapMin: 30, GapMax: 60, Jitter: &j}
	}
	c := &Campaign{
		ID:            "camp1",
		Account:       "main",
		Hours:         "08-22",
		GapMinutes:    15,
		RepliesPerDay: 2,
	}

	posts := make([]*Post, 0, nHistory+40)
	// Historical posts spread over the past ~2 years (outside the 60-day active horizon)
	for i := 0; i < nHistory; i++ {
		ts := now.Add(-time.Duration(30+i*2) * time.Hour)
		p := &Post{
			ID:          fmt.Sprintf("hist_%d", i),
			Account:     "main",
			Kind:        "post",
			Status:      StatusPublished,
			PublishedAt: &ts,
		}
		if mode == "reply" {
			p.Kind = "reply"
			p.CampaignID = c.ID
		}
		posts = append(posts, p)
	}
	// Fill the next 15 days so the search loop exercises multiple days & weeks
	for day := 0; day < 15; day++ {
		for s := 0; s < 2; s++ {
			ts := time.Date(now.Year(), now.Month(), now.Day()+day, 9+s*4, 0, 0, 0, loc)
			p := &Post{
				ID:          fmt.Sprintf("sched_%d_%d", day, s),
				Account:     "main",
				Kind:        "post",
				Status:      StatusScheduled,
				ScheduledAt: &ts,
			}
			if mode == "reply" {
				p.Kind = "reply"
				p.CampaignID = c.ID
			}
			posts = append(posts, p)
		}
	}

	d := &Data{
		Settings: Settings{MinGapMinutes: 60},
		Accounts: []*Account{a},
		Posts:    posts,
	}
	return d, a, c, now
}

func BenchmarkNextSlot(b *testing.B) {
	for _, n := range []int{50, 5000} {
		b.Run(fmt.Sprintf("history_%d", n), func(b *testing.B) {
			d, a, _, now := makeHistoryData(n, "slots")
			b.ResetTimer()
			for b.Loop() {
				if _, err := NextSlot(d, a, now, ""); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

func BenchmarkNextWindowSlot(b *testing.B) {
	for _, n := range []int{50, 5000} {
		b.Run(fmt.Sprintf("history_%d", n), func(b *testing.B) {
			d, a, _, now := makeHistoryData(n, "window")
			b.ResetTimer()
			for b.Loop() {
				if _, err := nextWindowSlot(d, a, now, ""); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

func BenchmarkNextReplySlot(b *testing.B) {
	for _, n := range []int{50, 5000} {
		b.Run(fmt.Sprintf("history_%d", n), func(b *testing.B) {
			d, a, c, now := makeHistoryData(n, "reply")
			b.ResetTimer()
			for b.Loop() {
				if _, err := nextReplySlot(d, a, c, now, ""); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
