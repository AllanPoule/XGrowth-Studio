package main

import (
	"fmt"
	"testing"
	"time"
)

func replySlot(t *testing.T, tz, hours, after string, posts ...*Post) time.Time {
	t.Helper()
	loc, err := time.LoadLocation(tz)
	if err != nil {
		t.Fatal(err)
	}
	from, err := time.ParseInLocation("2006-01-02 15:04", after, loc)
	if err != nil {
		t.Fatal(err)
	}
	a := &Account{Name: "main", Timezone: tz}
	c := &Campaign{ID: "c", Account: "main", Hours: hours, GapMinutes: 15, RepliesPerDay: 5}
	got, err := nextReplySlot(&Data{Posts: posts}, a, c, from, "")
	if err != nil {
		t.Fatalf("%s %s après %s : %v", tz, hours, after, err)
	}
	return got.In(loc)
}

func TestReplyWindowFollowsTheClockOnDSTChange(t *testing.T) {
	for _, c := range []struct{ name, tz, hours, after, want string }{
		{"passage à l'heure d'hiver", "Europe/Paris", "09-18", "2026-10-25 00:30", "2026-10-25 09:00 +0100"},
		{"passage à l'heure d'été", "Europe/Paris", "09-18", "2027-03-28 00:30", "2027-03-28 09:00 +0200"},
		{"veille de l'heure d'été", "Europe/Paris", "09-18", "2027-03-27 18:30", "2027-03-28 09:00 +0200"},
		{"lendemain de l'heure d'été", "Europe/Paris", "09-18", "2027-03-28 18:30", "2027-03-29 09:00 +0200"},
		{"lendemain de l'heure d'hiver", "Europe/Paris", "09-18", "2026-10-25 18:30", "2026-10-26 09:00 +0100"},
		{"dernière minute, heure d'hiver", "Europe/Paris", "09-18", "2026-10-25 17:58", "2026-10-25 17:59 +0100"},
		{"fermeture, heure d'hiver", "Europe/Paris", "09-18", "2026-10-25 17:59", "2026-10-26 09:00 +0100"},
		{"dernière minute, heure d'été", "Europe/Paris", "09-18", "2027-03-28 17:58", "2027-03-28 17:59 +0200"},
		{"fermeture, heure d'été", "Europe/Paris", "09-18", "2027-03-28 17:59", "2027-03-29 09:00 +0200"},
		{"fin à 24 h, heure d'hiver", "Europe/Paris", "09-24", "2026-10-25 23:58", "2026-10-25 23:59 +0100"},
		{"après 24 h, heure d'hiver", "Europe/Paris", "09-24", "2026-10-25 23:59", "2026-10-26 09:00 +0100"},
		{"fin à 24 h, heure d'été", "Europe/Paris", "09-24", "2027-03-28 23:58", "2027-03-28 23:59 +0200"},
		{"après 24 h, heure d'été", "Europe/Paris", "09-24", "2027-03-28 23:59", "2027-03-29 09:00 +0200"},
		{"jour ordinaire", "Europe/Paris", "09-18", "2026-11-18 18:30", "2026-11-19 09:00 +0100"},
		// l'heure d'ouverture n'existe pas ce jour-là : premier instant qui suit
		{"minuit sauté", "America/Santiago", "00-18", "2026-09-05 18:30", "2026-09-06 01:00 -0300"},
		{"ouverture sautée", "America/New_York", "02-18", "2027-03-14 00:30", "2027-03-14 03:00 -0400"},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := replySlot(t, c.tz, c.hours, c.after).Format("2006-01-02 15:04 -0700"); got != c.want {
				t.Fatalf("obtenu %s, attendu %s", got, c.want)
			}
		})
	}
}

// La veille du passage à l'heure d'été, plafond du jour atteint pendant la
// fenêtre : la réponse suivante part à l'ouverture affichée du lendemain.
func TestReplyDailyCapOnTheEveOfDSTChange(t *testing.T) {
	var sent []*Post
	for i := 0; i < 5; i++ {
		at := time.Date(2027, 3, 27, 9+i, 0, 0, 0, time.UTC)
		sent = append(sent, &Post{ID: fmt.Sprint(i), CampaignID: "c", Status: StatusPublished, PublishedAt: &at})
	}
	for _, after := range []string{"2027-03-27 15:30", "2027-03-27 18:30"} {
		if got := replySlot(t, "Europe/Paris", "09-18", after, sent...).Format("2006-01-02 15:04 -0700"); got != "2027-03-28 09:00 +0200" {
			t.Errorf("après %s : obtenu %s", after, got)
		}
	}
}
