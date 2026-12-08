package main

import (
	"testing"
	"time"
)

// reloadStore rouvre le dossier de données : relit data.json depuis le disque.
func reloadStore(t *testing.T, dir string) *Store {
	t.Helper()
	s, err := OpenStore(dir)
	if err != nil {
		t.Fatalf("réouverture du store : %v", err)
	}
	return s
}

func mutationStore(t *testing.T) (*Store, string) {
	t.Helper()
	dir := t.TempDir()
	s, err := OpenStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	return s, dir
}

func TestRemoveAccount(t *testing.T) {
	s, dir := mutationStore(t)
	last := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	err := s.Update(func(d *Data) error {
		d.Accounts = append(d.Accounts, &Account{Name: "Alpha"}, &Account{Name: "beta"}, &Account{Name: "gamma"})
		d.Settings.LastPerfAnalysisAt = &last // ancien data.json : pas d'état par compte
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	// Identifiant inconnu : erreur, rien ne change.
	err = s.Update(func(d *Data) error { return d.RemoveAccount("absent") })
	if err == nil {
		t.Fatal("un compte inconnu doit renvoyer une erreur")
	}
	s.View(func(d *Data) {
		if len(d.Accounts) != 3 {
			t.Fatalf("comptes = %d, attendu 3", len(d.Accounts))
		}
	})

	// Succès, nom comparé sans la casse.
	if err := s.Update(func(d *Data) error { return d.RemoveAccount("BETA") }); err != nil {
		t.Fatal(err)
	}

	check := func(s *Store) {
		t.Helper()
		s.View(func(d *Data) {
			if len(d.Accounts) != 2 || d.Account("alpha") == nil || d.Account("gamma") == nil || d.Account("beta") != nil {
				t.Fatalf("comptes inattendus : %+v", d.Accounts)
			}
			if _, ok := d.Settings.PerfState["beta"]; ok {
				t.Fatal("l'état d'analyse du compte supprimé doit disparaître")
			}
			// Les autres comptes ont repris la date globale (perfSeedState).
			for _, k := range []string{"alpha", "gamma"} {
				st, ok := d.Settings.PerfState[k]
				if !ok || !st.LastAt.Equal(last) {
					t.Fatalf("état de %s = %+v, attendu LastAt %v", k, st, last)
				}
			}
			if d.Settings.LastPerfAnalysisAt == nil {
				t.Fatal("la date globale ne doit pas être remise à nil tant qu'un état existe")
			}
		})
	}
	check(s)
	check(reloadStore(t, dir)) // persistance sur disque

	// Suppression du dernier état : la date globale repasse à nil.
	for _, n := range []string{"alpha", "gamma"} {
		n := n
		if err := s.Update(func(d *Data) error { return d.RemoveAccount(n) }); err != nil {
			t.Fatal(err)
		}
	}
	s2 := reloadStore(t, dir)
	s2.View(func(d *Data) {
		if len(d.Accounts) != 0 || d.Settings.LastPerfAnalysisAt != nil {
			t.Fatalf("état final inattendu : %+v / %v", d.Accounts, d.Settings.LastPerfAnalysisAt)
		}
	})
}

func TestRemoveWatch(t *testing.T) {
	s, dir := mutationStore(t)
	err := s.Update(func(d *Data) error {
		d.Accounts = append(d.Accounts,
			&Account{Name: "a", Watch: []WatchTarget{{ID: "w1", Value: "x"}, {ID: "w2", Value: "y"}, {ID: "w3", Value: "z"}}},
			&Account{Name: "b", Watch: []WatchTarget{{ID: "w4", Value: "q"}}})
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	st := NewStudio(s)

	if err := st.RemoveWatch("inconnue"); err == nil {
		t.Fatal("une veille inconnue doit renvoyer une erreur")
	}
	s.View(func(d *Data) {
		if len(d.Account("a").Watch) != 3 || len(d.Account("b").Watch) != 1 {
			t.Fatal("une erreur ne doit rien modifier")
		}
	})

	if err := st.RemoveWatch("w2"); err != nil {
		t.Fatal(err)
	}
	if err := st.RemoveWatch("w2"); err == nil {
		t.Fatal("deuxième suppression : erreur attendue")
	}

	reloadStore(t, dir).View(func(d *Data) {
		a, b := d.Account("a").Watch, d.Account("b").Watch
		if len(a) != 2 || a[0].ID != "w1" || a[1].ID != "w3" {
			t.Fatalf("veilles de a = %+v", a)
		}
		if len(b) != 1 || b[0].ID != "w4" {
			t.Fatalf("veilles de b = %+v", b)
		}
	})
}

func TestSetItemStatus(t *testing.T) {
	s, dir := mutationStore(t)
	err := s.Update(func(d *Data) error {
		d.Accounts = append(d.Accounts, &Account{Name: "a"})
		d.Items = append(d.Items,
			&Item{ID: "i1", Account: "a", Status: "pending", Text: "un"},
			&Item{ID: "i2", Account: "a", Status: "pending", Text: "deux"})
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	st := NewStudio(s)

	if it, err := st.SetItemStatus("absent", "kept"); err == nil || it != nil {
		t.Fatalf("contenu inconnu : erreur attendue, obtenu %v / %v", it, err)
	}

	it, err := st.SetItemStatus("i1", "kept")
	if err != nil || it == nil || it.ID != "i1" || it.Status != "kept" {
		t.Fatalf("retour inattendu : %+v / %v", it, err)
	}

	reloadStore(t, dir).View(func(d *Data) {
		if got := d.Item("i1").Status; got != "kept" {
			t.Fatalf("i1 = %q, attendu kept", got)
		}
		if o := d.Item("i2"); o.Status != "pending" || o.Text != "deux" {
			t.Fatalf("i2 modifié : %+v", o)
		}
	})
}
