package main

// Créations renvoyées (KIN-1759) : campagne, leçon, cible de veille, post
// ajouté à la veille. X factice seulement.

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"
)

const reqC = "cccccccccccccccc0000000000000003"

type creationRoute struct {
	name, path, body string
	ids              func(d *Data) []string
	remove           func(id string) string // chemin qui supprime l'élément
}

func creationRoutes() []creationRoute {
	return []creationRoute{
		{"campagne", "/api/campaigns", `{"account":"main","name":"Neuve","pains":[]}`,
			func(d *Data) (out []string) {
				for _, c := range d.Campaigns {
					out = append(out, c.ID)
				}
				return
			},
			func(id string) string { return "/api/campaigns/" + id + "/remove" }},
		{"leçon", "/api/learnings", `{"account":"main","text":"une leçon"}`,
			func(d *Data) (out []string) {
				for _, l := range d.Learnings {
					out = append(out, l.ID)
				}
				return
			},
			func(id string) string { return "/api/learnings/" + id + "/remove" }},
		{"cible de veille", "/api/watch", `{"account":"main","kind":"search","value":"agents IA","every":60}`,
			func(d *Data) (out []string) {
				for _, w := range d.Account("main").Watch {
					out = append(out, w.ID)
				}
				return
			},
			func(id string) string { return "/api/watch/" + id + "/remove" }},
	}
}

func mustAsk(t *testing.T, h http.Handler, id, path, body string) string {
	t.Helper()
	code, out := ask(h, id, path, body)
	if code != 200 {
		t.Fatalf("%s : %d %s", path, code, out)
	}
	return out
}

func TestRepeatedCreationMakesOneElement(t *testing.T) {
	for _, c := range creationRoutes() {
		t.Run(c.name, func(t *testing.T) {
			e := newEnv(t)
			h := buildHandler(e.st, ServeOptions{NoAuth: true})
			first := mustAsk(t, h, reqA, c.path, c.body)
			if second := mustAsk(t, h, reqA, c.path, c.body); second != first {
				t.Errorf("réponse différente :\n%s\n%s", first, second)
			}
			if n := len(c.ids(e.st.store.Snapshot())); n != 1 {
				t.Fatalf("renvoi : %d éléments au lieu d'un", n)
			}
			// deux créations voulues, au contenu identique
			mustAsk(t, h, reqB, c.path, c.body)
			mustAsk(t, h, "", c.path, c.body)
			if n := len(c.ids(e.st.store.Snapshot())); n != 3 {
				t.Fatalf("créations voulues : %d éléments au lieu de 3", n)
			}
		})
	}
}

// Réponse perdue, élément supprimé, puis ajouté à l'identique : il existe.
func TestRemovedElementIsCreatedAgain(t *testing.T) {
	for _, c := range creationRoutes() {
		t.Run(c.name, func(t *testing.T) {
			e := newEnv(t)
			h := buildHandler(e.st, ServeOptions{NoAuth: true})
			mustAsk(t, h, reqA, c.path, c.body)
			old := c.ids(e.st.store.Snapshot())[0]
			mustAsk(t, h, "", c.remove(old), `{}`)
			mustAsk(t, h, reqA, c.path, c.body)
			ids := c.ids(e.st.store.Snapshot())
			if len(ids) != 1 || ids[0] == old {
				t.Fatalf("après suppression : %v (ancien %s)", ids, old)
			}
			// et la nouvelle création ne se rejoue pas elle-même
			mustAsk(t, h, reqA, c.path, c.body)
			if n := len(c.ids(e.st.store.Snapshot())); n != 1 {
				t.Fatalf("renvoi après recréation : %d éléments", n)
			}
		})
	}
}

// A enregistrée (réponse perdue), B enregistrée, A de nouveau : A est en place.
func TestCampaignSavedAgainAfterAnotherChange(t *testing.T) {
	e := newEnv(t)
	h := buildHandler(e.st, ServeOptions{NoAuth: true})
	c, err := e.st.SaveCampaign(testCampaign())
	if err != nil {
		t.Fatal(err)
	}
	body := func(name string) string {
		x := *c
		x.Name = name
		b, _ := json.Marshal(x)
		return string(b)
	}
	name := func() string { return e.st.store.Snapshot().Campaign(c.ID).Name }
	mustAsk(t, h, reqA, "/api/campaigns", body("A"))
	mustAsk(t, h, reqB, "/api/campaigns", body("B"))
	mustAsk(t, h, reqA, "/api/campaigns", body("A"))
	if name() != "A" || len(e.st.store.Snapshot().Campaigns) != 1 {
		t.Fatalf("campagne %q, %d campagne(s)", name(), len(e.st.store.Snapshot().Campaigns))
	}
}

// Créée (réponse perdue), modifiée, puis créée de nouveau à l'identique : la
// seconde création existe.
func TestEditedCampaignCanBeCreatedAgain(t *testing.T) {
	e := newEnv(t)
	h := buildHandler(e.st, ServeOptions{NoAuth: true})
	const path, body = "/api/campaigns", `{"account":"main","name":"Neuve"}`
	mustAsk(t, h, reqA, path, body)
	if err := e.st.store.Update(func(d *Data) error { d.Campaigns[0].Name = "Renommée"; return nil }); err != nil {
		t.Fatal(err)
	}
	mustAsk(t, h, reqA, path, body)
	d := e.st.store.Snapshot()
	if len(d.Campaigns) != 2 || d.Campaigns[1].Name != "Neuve" {
		t.Fatalf("%d campagne(s)", len(d.Campaigns))
	}
}

// Ce que le studio écrit lui-même pendant un passage ne fait pas un doublon.
func TestCampaignRunDoesNotForgetTheRequest(t *testing.T) {
	e := newEnv(t)
	h := buildHandler(e.st, ServeOptions{NoAuth: true})
	b, _ := json.Marshal(testCampaign())
	mustAsk(t, h, reqA, "/api/campaigns", string(b))
	if err := e.st.store.Update(func(d *Data) error {
		c := d.Campaigns[0]
		c.LastRunAt, c.SearchDay, c.SearchesDone = e.now, "2026-11-18", 2
		c.LastRunError, c.LastRunSearched = "panne", 1
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	mustAsk(t, h, reqA, "/api/campaigns", string(b))
	if n := len(e.st.store.Snapshot().Campaigns); n != 1 {
		t.Fatalf("%d campagnes", n)
	}
}

func TestPostAddedTwiceIsOneItem(t *testing.T) {
	e := newEnv(t)
	h := buildHandler(e.st, ServeOptions{NoAuth: true})
	if err := e.st.SaveAccount(&Account{Name: "autre", Handle: "@autre", Backend: "dryrun", Timezone: "UTC"}); err != nil {
		t.Fatal(err)
	}
	add := func(account, ref string) (out struct {
		Data struct {
			ID       string `json:"id"`
			Status   string `json:"status"`
			Existing bool   `json:"existing"`
		} `json:"data"`
	}) {
		t.Helper()
		body, _ := json.Marshal(map[string]string{"account": account, "ref": ref})
		if err := json.Unmarshal([]byte(mustAsk(t, h, "", "/api/items", string(body))), &out); err != nil {
			t.Fatal(err)
		}
		return out
	}
	first := add("main", "123456")
	if first.Data.Existing || first.Data.ID == "" {
		t.Fatalf("premier ajout : %+v", first.Data)
	}
	// le même post, écrit autrement
	again := add("main", "https://x.com/someone/status/123456")
	if !again.Data.Existing || again.Data.ID != first.Data.ID || len(e.st.store.Snapshot().Items) != 1 {
		t.Fatalf("second ajout : %+v, %d contenu(s)", again.Data, len(e.st.store.Snapshot().Items))
	}
	// gardé : il le reste ; ignoré : il revient à traiter
	for _, s := range []struct{ was, want string }{{ItemKept, ItemKept}, {ItemIgnored, ItemPending}} {
		if _, err := e.st.SetItemStatus(first.Data.ID, s.was); err != nil {
			t.Fatal(err)
		}
		if got := add("main", "123456"); got.Data.Status != s.want {
			t.Errorf("%s : %s au lieu de %s", s.was, got.Data.Status, s.want)
		}
		if got := e.st.store.Snapshot().Item(first.Data.ID).Status; got != s.want {
			t.Errorf("%s : enregistré %s au lieu de %s", s.was, got, s.want)
		}
	}
	// un autre compte, un autre post : ils s'ajoutent
	add("autre", "123456")
	add("main", "999")
	if n := len(e.st.store.Snapshot().Items); n != 3 {
		t.Fatalf("%d contenus au lieu de 3", n)
	}
	if _, err := e.st.AddItem(context.Background(), "main", "123456"); err != nil || len(e.st.store.Snapshot().Items) != 3 {
		t.Fatalf("CLI : %v, %d contenus", err, len(e.st.store.Snapshot().Items))
	}
}
