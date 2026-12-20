package main

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

// TestStoreConcurrentReadsDuringBlockedSyncFile vérifie que Store.View et
// Store.Snapshot s'exécutent immédiatement pendant que Store.Update est bloqué
// dans syncFile (fsync disque), sans interblocage ni attente du fsync.
// Non parallèle : syncFile est une variable globale.
func TestStoreConcurrentReadsDuringBlockedSyncFile(t *testing.T) {
	s, err := OpenStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	orig := syncFile
	t.Cleanup(func() { syncFile = orig })

	inSync := make(chan struct{})
	releaseSync := make(chan struct{})
	var once sync.Once
	syncFile = func(f *os.File) error {
		once.Do(func() {
			close(inSync)
			<-releaseSync
		})
		return f.Sync()
	}

	updateDone := make(chan error, 1)
	go func() {
		updateDone <- s.Update(func(d *Data) error {
			d.Accounts = append(d.Accounts, &Account{Name: "pendant-fsync"})
			return nil
		})
	}()

	select {
	case <-inSync:
	case <-time.After(5 * time.Second):
		t.Fatal("Store.Update n'a pas atteint syncFile")
	}

	// Plusieurs lecteurs concurrents (View et Snapshot) doivent terminer sans
	// attendre releaseSync.
	readsDone := make(chan struct{})
	go func() {
		defer close(readsDone)
		var wg sync.WaitGroup
		for i := 0; i < 8; i++ {
			wg.Add(2)
			go func() {
				defer wg.Done()
				var found bool
				s.View(func(d *Data) {
					found = d.Account("pendant-fsync") != nil
				})
				if !found {
					t.Errorf("View n'a pas vu l'état mis à jour en mémoire")
				}
			}()
			go func() {
				defer wg.Done()
				snap := s.Snapshot()
				if snap.Account("pendant-fsync") == nil {
					t.Errorf("Snapshot n'a pas vu l'état mis à jour en mémoire")
				}
			}()
		}
		wg.Wait()
	}()

	select {
	case <-readsDone:
	case <-time.After(2 * time.Second):
		close(releaseSync)
		t.Fatal("Store.View / Store.Snapshot ont été bloqués par syncFile")
	}

	close(releaseSync)
	if err := <-updateDone; err != nil {
		t.Fatalf("Store.Update a échoué : %v", err)
	}
}

// TestStoreUpdateA5PreservesInMemoryDataOnWriteFailure vérifie l'invariant A5 :
// si writeFile échoue, Store.Update renvoie l'erreur mais les appels suivants à
// Store.View et Store.Snapshot observent toujours le nouvel état en mémoire.
// Non parallèle : syncFile est une variable globale.
func TestStoreUpdateA5PreservesInMemoryDataOnWriteFailure(t *testing.T) {
	s, err := OpenStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	orig := syncFile
	t.Cleanup(func() { syncFile = orig })

	boom := errors.New("fsync disque en panne")
	syncFile = func(*os.File) error { return boom }

	err = s.Update(func(d *Data) error {
		d.Accounts = append(d.Accounts, &Account{Name: "en-memoire-a5"})
		return nil
	})
	if !errors.Is(err, boom) {
		t.Fatalf("erreur attendue %v, obtenu %v", boom, err)
	}

	var seenInView bool
	s.View(func(d *Data) {
		seenInView = d.Account("en-memoire-a5") != nil
	})
	if !seenInView {
		t.Fatal("invariant A5 violé : Store.View ne voit pas le nouvel état en mémoire après échec d'écriture")
	}
	if s.Snapshot().Account("en-memoire-a5") == nil {
		t.Fatal("invariant A5 violé : Store.Snapshot ne voit pas le nouvel état en mémoire après échec d'écriture")
	}

	// Le disque a encore l'ancien état (sans en-memoire-a5), mais la mémoire
	// reste prioritaire jusqu'à la prochaine écriture réussie.
	syncFile = orig
	if err := s.Update(func(d *Data) error {
		if d.Account("en-memoire-a5") == nil {
			return errors.New("état A5 perdu avant l'Update suivant")
		}
		d.Accounts = append(d.Accounts, &Account{Name: "second"})
		return nil
	}); err != nil {
		t.Fatalf("second Update en échec : %v", err)
	}
	if s.Snapshot().Account("en-memoire-a5") == nil || s.Snapshot().Account("second") == nil {
		t.Fatal("les deux comptes doivent être présents après reprise d'écriture")
	}
}

// TestStoreCrossProcessReload vérifie qu'une modification externe de data.json
// sur disque déclenche une relecture sans course de données lors du prochain
// View, Snapshot ou Update (y compris avec des lecteurs concurrents).
func TestStoreCrossProcessReload(t *testing.T) {
	writeExternal := func(t *testing.T, dir string, accountName string, bump time.Duration) {
		t.Helper()
		p := filepath.Join(dir, "data.json")
		st, err := os.Stat(p)
		if err != nil {
			t.Fatal(err)
		}
		d := &Data{
			Version:  dataVersion,
			Settings: defaultSettings(),
			Accounts: []*Account{{Name: accountName}},
		}
		b, err := json.MarshalIndent(d, "", "  ")
		if err != nil {
			t.Fatal(err)
		}
		if err := writeFileDurable(p, b); err != nil {
			t.Fatal(err)
		}
		mt := st.ModTime().Add(bump)
		if err := os.Chtimes(p, mt, mt); err != nil {
			t.Fatal(err)
		}
	}

	t.Run("ViewAndConcurrentReaders", func(t *testing.T) {
		dir := t.TempDir()
		s, err := OpenStore(dir)
		if err != nil {
			t.Fatal(err)
		}
		writeExternal(t, dir, "externe-view", 2*time.Second)

		var wg sync.WaitGroup
		for i := 0; i < 8; i++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				var ok bool
				s.View(func(d *Data) {
					ok = d.Account("externe-view") != nil
				})
				if !ok {
					t.Errorf("View n'a pas relu la modification externe")
				}
			}()
		}
		wg.Wait()
	})

	t.Run("Snapshot", func(t *testing.T) {
		dir := t.TempDir()
		s, err := OpenStore(dir)
		if err != nil {
			t.Fatal(err)
		}
		writeExternal(t, dir, "externe-snap", 2*time.Second)

		var wg sync.WaitGroup
		for i := 0; i < 8; i++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				if s.Snapshot().Account("externe-snap") == nil {
					t.Errorf("Snapshot n'a pas relu la modification externe")
				}
			}()
		}
		wg.Wait()
	})

	t.Run("Update", func(t *testing.T) {
		dir := t.TempDir()
		s, err := OpenStore(dir)
		if err != nil {
			t.Fatal(err)
		}
		writeExternal(t, dir, "externe-update", 2*time.Second)

		if err := s.Update(func(d *Data) error {
			if d.Account("externe-update") == nil {
				return errors.New("Update n'a pas relu la modification externe")
			}
			d.Accounts = append(d.Accounts, &Account{Name: "ajoute-apres-reload"})
			return nil
		}); err != nil {
			t.Fatal(err)
		}
		snap := s.Snapshot()
		if snap.Account("externe-update") == nil || snap.Account("ajoute-apres-reload") == nil {
			t.Fatalf("comptes manquants après Update : %+v", snap.Accounts)
		}
	})
}
