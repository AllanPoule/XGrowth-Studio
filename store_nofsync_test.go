package main

import (
	"os"
	"path/filepath"
	"testing"
)

// Le défaut est durable : un Store ouvert (comme en production) fsync.
func TestStoreFsyncActiveByDefault(t *testing.T) {
	s, err := OpenStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if s.noFsync {
		t.Fatal("un Store neuf doit écrire avec fsync (noFsync doit être faux par défaut)")
	}
	if e := newEnv(t); e.st.store.noFsync {
		t.Fatal("l'environnement de test par défaut doit rester durable")
	}
}

// noFsync ne change ni le contenu écrit ni le chemin d'erreur.
func TestStoreNoFsyncWritesAndFailsLikeDurable(t *testing.T) {
	for _, nofsync := range []bool{false, true} {
		s, err := OpenStore(t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		s.noFsync = nofsync
		p := filepath.Join(t.TempDir(), "f.json")
		if err := s.writeFile(p, []byte("ok")); err != nil {
			t.Fatalf("noFsync=%v : %v", nofsync, err)
		}
		if b, _ := os.ReadFile(p); string(b) != "ok" {
			t.Fatalf("noFsync=%v : contenu %q", nofsync, b)
		}
		if _, err := os.Stat(p + ".tmp"); err == nil {
			t.Fatalf("noFsync=%v : fichier temporaire laissé", nofsync)
		}
		restore := breakSave(t, p)
		if err := s.writeFile(p, []byte("x")); err == nil {
			t.Fatalf("noFsync=%v : l'écriture aurait dû échouer", nofsync)
		}
		restore()
	}
}
