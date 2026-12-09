package main

import (
	"strings"
	"testing"
	"time"
)

func TestParseWhenAbsoluteFormats(t *testing.T) {
	paris, err := time.LoadLocation("Europe/Paris")
	if err != nil {
		t.Skip("fuseau Europe/Paris indisponible")
	}
	cases := []struct {
		name string
		in   string
		loc  *time.Location
		want time.Time
	}{
		{"espace", "2026-11-20 09:00", paris, time.Date(2026, 11, 20, 9, 0, 0, 0, paris)},
		{"T sans fuseau", "2026-11-20T09:00", paris, time.Date(2026, 11, 20, 9, 0, 0, 0, paris)},
		{"espaces autour", "  2026-11-20 09:00\n", paris, time.Date(2026, 11, 20, 9, 0, 0, 0, paris)},
		{"été (UTC+2)", "2026-07-01 12:00", paris, time.Date(2026, 7, 1, 10, 0, 0, 0, time.UTC)},
		{"UTC", "2026-11-20 09:00", time.UTC, time.Date(2026, 11, 20, 9, 0, 0, 0, time.UTC)},
		{"RFC3339 Z ignore loc", "2026-11-20T09:00:00Z", paris, time.Date(2026, 11, 20, 9, 0, 0, 0, time.UTC)},
		{"RFC3339 offset ignore loc", "2026-11-20T09:00:00+05:00", paris, time.Date(2026, 11, 20, 4, 0, 0, 0, time.UTC)},
		{"passé", "2001-01-01 00:00", time.UTC, time.Date(2001, 1, 1, 0, 0, 0, 0, time.UTC)},
		{"futur lointain", "2999-12-31 23:59", time.UTC, time.Date(2999, 12, 31, 23, 59, 0, 0, time.UTC)},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, err := parseWhen(c.in, c.loc)
			if err != nil {
				t.Fatalf("erreur inattendue : %v", err)
			}
			if !got.Equal(c.want) {
				t.Errorf("parseWhen(%q) = %v, attendu %v", c.in, got, c.want)
			}
		})
	}
}

func TestParseWhenLocationMatters(t *testing.T) {
	a, _ := parseWhen("2026-11-20 09:00", time.UTC)
	b, _ := parseWhen("2026-11-20 09:00", time.FixedZone("X", 3600))
	if got := a.Sub(b); got != time.Hour {
		t.Errorf("écart = %v, attendu 1h", got)
	}
}

func TestParseWhenRelative(t *testing.T) {
	cases := []struct {
		in string
		d  time.Duration
	}{
		{"+2h", 2 * time.Hour},
		{"+90m", 90 * time.Minute},
		{"+1h30m", 90 * time.Minute},
		{" +30s ", 30 * time.Second},
		{"+0s", 0},
		{"+-1h", -time.Hour},
	}
	for _, c := range cases {
		t.Run(c.in, func(t *testing.T) {
			before := time.Now()
			got, err := parseWhen(c.in, time.UTC)
			after := time.Now()
			if err != nil {
				t.Fatalf("erreur inattendue : %v", err)
			}
			if got.Before(before.Add(c.d)) || got.After(after.Add(c.d)) {
				t.Errorf("parseWhen(%q) = %v, hors de [%v, %v]", c.in, got, before.Add(c.d), after.Add(c.d))
			}
		})
	}
}

func TestParseWhenInvalid(t *testing.T) {
	for _, in := range []string{
		"", "   ", "demain", "+", "+abc", "+2", "+2 h", "2h",
		"2026-11-20", "09:00", "2026-13-01 09:00", "2026-11-32 09:00",
		"2026-11-20 25:00", "2026-11-20 09:00:00", "20/11/2026 09:00",
		"2026-11-20T09:00:00", "2026-02-30 09:00",
	} {
		t.Run(in, func(t *testing.T) {
			got, err := parseWhen(in, time.UTC)
			if err == nil {
				t.Fatalf("parseWhen(%q) devrait échouer, obtenu %v", in, got)
			}
			if !got.IsZero() {
				t.Errorf("valeur non nulle avec erreur : %v", got)
			}
			if !strings.Contains(err.Error(), "illisible") {
				t.Errorf("message inattendu : %v", err)
			}
		})
	}
}

func TestParseWhenErrorQuotesTrimmedInput(t *testing.T) {
	_, err := parseWhen("  nimporte quoi ", time.UTC)
	if err == nil || !strings.Contains(err.Error(), `"nimporte quoi"`) {
		t.Errorf("erreur = %v, attendu l'entrée nettoyée entre guillemets", err)
	}
}

func TestWhenPriority(t *testing.T) {
	created := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	sched := time.Date(2026, 2, 1, 0, 0, 0, 0, time.UTC)
	pub := time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC)
	cases := []struct {
		name string
		p    *Post
		want time.Time
	}{
		{"création seule", &Post{CreatedAt: created}, created},
		{"planifié", &Post{CreatedAt: created, ScheduledAt: &sched}, sched},
		{"publié", &Post{CreatedAt: created, PublishedAt: &pub}, pub},
		{"publié prime sur planifié", &Post{CreatedAt: created, ScheduledAt: &sched, PublishedAt: &pub}, pub},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := when(c.p); !got.Equal(c.want) {
				t.Errorf("when = %v, attendu %v", got, c.want)
			}
		})
	}
}
