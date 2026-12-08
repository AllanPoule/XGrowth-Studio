package main

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Reddit, lot 2, itération 2 : points de relecture (réservation de la mention,
// sélecteur de compte, lien Markdown, prénoms non figés, « traité » générique).

const fixMention = "Un tableur suffit au début. J'utilise KinFlux pour le même travail.\n\nJe suis le fondateur de KinFlux."

func warnText(p *Post) string { return strings.Join(p.Warnings, "\n") }

// Point 1 : 9 réponses sans mention, deux brouillons avec mention, A publié, B retouché puis publié.
func TestRedditMentionReservationScenario(t *testing.T) {
	r := newReplyEnv(t, fixMention)
	r.setReddit(t, RedditSettings{Subs: []string{"EntreprendreenFrance"}, Warmup: off()})
	itA := r.addItem(t, "EntreprendreenFrance", "ra", "Veille client", "comment faire ?")
	itB := r.addItem(t, "EntreprendreenFrance", "rb", "Suivi des clients", "comment faire ?")
	r.publish(t, redditMentionEvery, false)

	a, err := r.draft(t, itA)
	if err != nil {
		t.Fatalf("A (mention permise) refusé : %v", err)
	}
	if strings.Contains(warnText(a), "À corriger") {
		t.Fatalf("A seul ne doit pas être signalé : %v", a.Warnings)
	}
	// A réserve la mention : un second brouillon avec mention est refusé à la création
	if _, err := r.draft(t, itB); err == nil || !strings.Contains(err.Error(), "une mention pour 9") {
		t.Fatalf("seconde mention acceptée alors qu'un brouillon la réserve : %v", err)
	}
	// B sans mention, puis retouché pour en ajouter une : signalé « À corriger »
	r.ai.texts, r.ai.calls = []string{plainFR}, 0
	b, err := r.draft(t, itB)
	if err != nil {
		t.Fatal(err)
	}
	e, err := r.st.EditPost(b.ID, fixMention+" Bis.")
	if err != nil {
		t.Fatal(err)
	}
	mustContain(t, "B retouché pendant que A réserve", warnText(e), "À corriger avant de publier", "une mention pour 9")
	// A est publié : le compteur repart à zéro, la mention de B reste non permise
	if _, err := r.st.MarkRedditPublished(a.ID, ""); err != nil {
		t.Fatal(err)
	}
	e, _ = r.st.EditPost(b.ID, fixMention+" Ter.")
	mustContain(t, "B retouché après la publication de A", warnText(e), "À corriger avant de publier", "une mention pour 9")
	// l'avertissement d'un brouillon ouvert suit aussi l'état courant, sans retouche
	if got := r.st.store.Snapshot().Post(b.ID); !strings.Contains(warnText(got), "À corriger") {
		t.Fatalf("avertissement perdu : %v", got.Warnings)
	}
	// « Marquer publié » ne refuse jamais (Allan a déjà publié) ; le compteur reste juste
	if _, err := r.st.MarkRedditPublished(b.ID, ""); err != nil {
		t.Fatalf("marquer publié refusé : %v", err)
	}
	st := redditStats(r.st.store.Snapshot(), "main")
	if st.Published != redditMentionEvery+2 || st.Mentions != 2 || st.SinceMention != 0 || st.MentionOK {
		t.Fatalf("compteur : %+v", st)
	}
}

// Brouillon avec mention réservée : la réécriture IA d'un autre brouillon ne peut pas en ajouter une.
func TestRedditMentionReservationBlocksRewrite(t *testing.T) {
	r := newReplyEnv(t, fixMention)
	r.setReddit(t, RedditSettings{Subs: []string{"EntreprendreenFrance"}, Warmup: off()})
	itA := r.addItem(t, "EntreprendreenFrance", "wa", "Veille client", "comment faire ?")
	itB := r.addItem(t, "EntreprendreenFrance", "wb", "Suivi des clients", "comment faire ?")
	r.publish(t, redditMentionEvery, false)
	if _, err := r.draft(t, itA); err != nil {
		t.Fatal(err)
	}
	r.ai.texts, r.ai.calls = []string{plainFR}, 0
	b, err := r.draft(t, itB)
	if err != nil {
		t.Fatal(err)
	}
	r.ai.texts, r.ai.calls = []string{fixMention}, 0
	if _, err := r.st.RewritePost(context.Background(), b.ID, "cite KinFlux"); err == nil || !strings.Contains(err.Error(), "garde-fous Reddit") {
		t.Fatalf("réécriture avec mention acceptée : %v", err)
	}
	if got := r.st.store.Snapshot().Post(b.ID); got.Text != plainFR {
		t.Fatalf("texte modifié : %q", got.Text)
	}
}

// Réactivation du réchauffement : un brouillon ouvert avec mention est signalé aussitôt, et l'inverse.
func TestRedditWarmupReactivationRefreshesOpenDrafts(t *testing.T) {
	r := newReplyEnv(t, fixMention)
	r.setReddit(t, RedditSettings{Subs: []string{"EntreprendreenFrance"}, Warmup: off()})
	it := r.addItem(t, "EntreprendreenFrance", "wu", "Veille client", "comment faire ?")
	r.publish(t, redditMentionEvery, false)
	p, err := r.draft(t, it)
	if err != nil {
		t.Fatal(err)
	}
	r.setReddit(t, RedditSettings{Subs: []string{"EntreprendreenFrance"}}) // réchauffement actif par défaut
	got := r.st.store.Snapshot().Post(p.ID)
	mustContain(t, "réchauffement réactivé", warnText(got), "À corriger avant de publier", "réchauffement actif")
	r.setReddit(t, RedditSettings{Subs: []string{"EntreprendreenFrance"}, Warmup: off()})
	if got = r.st.store.Snapshot().Post(p.ID); strings.Contains(warnText(got), "À corriger") {
		t.Fatalf("avertissement resté : %v", got.Warnings)
	}
}

// Point 3 : lien Markdown vers le domaine configuré.
func TestRedditMarkdownLinkToConfiguredDomain(t *testing.T) {
	line := "\n\nI'm the founder of KinFlux."
	free := &RedditGuard{Sub: "selfhosted", Lang: "en", MentionOK: true, Domain: "kinflux.co"}
	warm := &RedditGuard{Sub: "selfhosted", Lang: "en", Warmup: true, Domain: "kinflux.co"}
	for _, c := range []struct {
		g    *RedditGuard
		text string
		ok   bool
	}{
		{free, "A sheet works, see [guide](https://kinflux.co/guide)." + line, true},
		{free, "A sheet works, see [guide](kinflux.co/guide)." + line, true},
		{free, "A sheet works, see [guide](https://app.kinflux.co/x)." + line, true},
		{free, "A sheet works, see [guide](https://autre.com/guide)." + line, false},
		{free, "A sheet works, see [guide](/guide)." + line, false},       // hôte indéterminable
		{free, "A sheet works, see [guide](javascript:x)." + line, false}, // idem
		{free, "A sheet works, see [guide]( ).", false},
		{warm, "A sheet works, see [guide](https://kinflux.co/guide).", false},                                        // réchauffement
		{&RedditGuard{Sub: "x", Lang: "en", MentionOK: true}, "See [guide](https://kinflux.co/guide)." + line, false}, // pas de domaine configuré
	} {
		if got := len(redditCheck(c.g, c.text, "")) == 0; got != c.ok {
			t.Errorf("%q : accepté=%v, attendu %v (%v)", c.text, got, c.ok, redditCheck(c.g, c.text, ""))
		}
	}
}

// Point 4 : les prénoms ne sont pas figés dans le brouillon, ils sont lus dans les réglages au contrôle.
func TestRedditChildNamesNotFrozenInPost(t *testing.T) {
	r, it := dadEnv(t, "Une routine fixe aide beaucoup, avec un rituel court et toujours le même.")
	p, err := r.draft(t, it)
	if err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(r.st.store.Dir(), "data.json")
	pj, _ := json.Marshal(r.st.store.Snapshot().Post(p.ID))
	if strings.Contains(string(pj), "Zoé") {
		t.Fatal("le prénom est écrit dans le brouillon")
	}
	b, _ := os.ReadFile(file)
	var disk struct {
		Posts []json.RawMessage `json:"posts"`
	}
	if err := json.Unmarshal(b, &disk); err != nil {
		t.Fatal(err)
	}
	for _, raw := range disk.Posts {
		if strings.Contains(string(raw), "Zoé") {
			t.Fatal("le prénom est écrit dans data.json avec le brouillon")
		}
	}
	// contrôle sur les réglages courants : le prénom y est lu au moment du contrôle
	g := redditPostGuard(r.st.store.Snapshot(), p)
	if len(g.ChildNames) != 1 || g.ChildNames[0] != "Zoé" {
		t.Fatalf("prénoms du contrôle : %v", g.ChildNames)
	}
	if v := redditCheck(g, "Zoé a eu le même souci : une routine fixe a tout changé.", p.TargetText); len(v) == 0 {
		t.Fatal("prénom des réglages non détecté")
	}
	// retiré des réglages : plus rien dans data.json (ni brouillon, ni réglages), plus de contrôle sur ce prénom
	r.setReddit(t, RedditSettings{Subs: []string{"daddit"}})
	b, _ = os.ReadFile(file)
	if strings.Contains(string(b), "Zoé") {
		t.Fatal("data.json contient encore le prénom retiré des réglages")
	}
	if g = redditPostGuard(r.st.store.Snapshot(), p); len(g.ChildNames) != 0 {
		t.Fatalf("prénoms du contrôle : %v", g.ChildNames)
	}
}

// Migration : l'ancien champ childNames d'un brouillon est ignoré à la lecture et purgé à l'écriture.
func TestRedditLegacyChildNamesPurged(t *testing.T) {
	r, it := dadEnv(t, "Une routine fixe aide beaucoup, avec un rituel court et toujours le même.")
	p, err := r.draft(t, it)
	if err != nil {
		t.Fatal(err)
	}
	dir := r.st.store.Dir()
	file := filepath.Join(dir, "data.json")
	raw, _ := os.ReadFile(file)
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		t.Fatal(err)
	}
	for _, x := range m["posts"].([]any) {
		if pm := x.(map[string]any); pm["id"] == p.ID {
			pm["reddit"].(map[string]any)["childNames"] = []string{"Prenomancien"}
		}
	}
	raw, _ = json.Marshal(m)
	if err := os.WriteFile(file, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	again, err := OpenStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := again.Update(func(d *Data) error { d.AddLog("info", "écriture"); return nil }); err != nil {
		t.Fatal(err)
	}
	raw, _ = os.ReadFile(file)
	if strings.Contains(string(raw), "Prenomancien") {
		t.Fatal("l'ancien champ childNames est resté dans data.json")
	}
}

// Point 5 : la route générique « traité » ne marque pas une réponse Reddit.
func TestRedditGenericHandledRefused(t *testing.T) {
	r := newReplyEnv(t, plainFR)
	it := r.addItem(t, "selfhosted", "h1", "Veille client", "comment faire ?")
	p, err := r.draft(t, it)
	if err != nil {
		t.Fatal(err)
	}
	_, err = r.st.MarkHandled(p.ID)
	if err == nil || !strings.Contains(err.Error(), "Marquer publié") {
		t.Fatalf("MarkHandled accepté ou message non orienté : %v", err)
	}
	if got := r.st.store.Snapshot().Post(p.ID); got.Status != StatusDraft || got.HandledAt != nil {
		t.Fatalf("statut : %s", got.Status)
	}
}

// Point 2 : un seul compte source dans l'écran Reddit, choisi par le sélecteur.
func TestRedditUIAccountSelectorSingleSource(t *testing.T) {
	js := mustRead(t, "web/app.js")
	i, j := strings.Index(js, "// ---- reddit:begin"), strings.Index(js, "// ---- reddit:end")
	if i < 0 || j < i {
		t.Fatal("section Reddit introuvable")
	}
	sec := js[i:j]
	k := strings.Index(sec, "function vReddit")
	if k < 0 {
		t.Fatal("vReddit introuvable")
	}
	view := sec[k:]
	if end := strings.Index(view, "Object.assign(actions"); end > 0 {
		view = view[:end]
	}
	if strings.Contains(view, "inCtx(") {
		t.Error("vReddit filtre par le contexte global : une seule source (le sélecteur Reddit)")
	}
	// le choix du sélecteur prime ; le contexte global n'est qu'un repli
	if a, b := strings.Index(view, "=== saved) ? saved"), strings.Index(view, "ctxName()"); a < 0 || (b >= 0 && b < a) {
		t.Error("le choix enregistré du sélecteur doit passer avant ctxName()")
	}
	if !strings.Contains(view, "store.get(\"rdAcc\"") {
		t.Error("le compte vient du choix Reddit")
	}
	if !strings.Contains(view, "i.account === cur") || !strings.Contains(view, "p.account === cur") {
		t.Error("listes non filtrées par le compte choisi")
	}
	m := strings.Index(view, "sel.onchange")
	if m < 0 || !strings.Contains(view[m:m+200], "render()") {
		t.Error("le changement de compte ne re-rend pas l'écran")
	}
}

// Les avertissements des AUTRES brouillons ouverts suivent le compteur et les réservations, sans retouche.
func TestRedditWarningsFollowPublicationAndRejection(t *testing.T) {
	r := newReplyEnv(t, plainFR)
	r.setReddit(t, RedditSettings{Subs: []string{"EntreprendreenFrance"}, Warmup: off()})
	r.publish(t, redditMentionEvery-1, false) // 8 : la mention n'est pas encore permise
	itA := r.addItem(t, "EntreprendreenFrance", "fa", "Veille client", "comment faire ?")
	itD := r.addItem(t, "EntreprendreenFrance", "fd", "Suivi des clients", "comment faire ?")
	a, err := r.draft(t, itA)
	if err != nil {
		t.Fatal(err)
	}
	d, err := r.draft(t, itD)
	if err != nil {
		t.Fatal(err)
	}
	e, _ := r.st.EditPost(a.ID, fixMention)
	mustContain(t, "A avec 8 réponses publiées", warnText(e), "À corriger avant de publier")
	// D est publié : c'est la 9e réponse, la mention de A devient permise (A n'est pas retouché)
	if _, err := r.st.MarkRedditPublished(d.ID, ""); err != nil {
		t.Fatal(err)
	}
	if got := r.st.store.Snapshot().Post(a.ID); strings.Contains(warnText(got), "À corriger") {
		t.Fatalf("avertissement resté après la 9e publication : %v", got.Warnings)
	}
	// un autre brouillon qui porte une mention réserve : A est signalé, puis libéré au rejet de l'autre
	itB := r.addItem(t, "EntreprendreenFrance", "fb", "Autre fil", "comment faire ?")
	b, err := r.draft(t, itB)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.st.EditPost(b.ID, fixMention+" Autre."); err != nil {
		t.Fatal(err)
	}
	if got := r.st.store.Snapshot().Post(a.ID); !strings.Contains(warnText(got), "À corriger") {
		t.Fatalf("A non signalé alors que B porte aussi une mention : %v", got.Warnings)
	}
	if _, err := r.st.Reject(b.ID, ""); err != nil {
		t.Fatal(err)
	}
	if got := r.st.store.Snapshot().Post(a.ID); strings.Contains(warnText(got), "À corriger") {
		t.Fatalf("réservation non libérée au rejet : %v", got.Warnings)
	}
}
