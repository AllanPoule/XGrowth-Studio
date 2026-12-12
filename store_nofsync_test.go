package main

import (
	"errors"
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

// Un Store par défaut doit réellement fsync lors de save : le fichier d'état
// puis son dossier. Non parallèle : syncFile est une variable globale.
func TestStoreSaveCallsFsyncByDefault(t *testing.T) {
	dir := t.TempDir()
	s, err := OpenStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	orig := syncFile
	t.Cleanup(func() { syncFile = orig })

	var synced []string
	syncFile = func(f *os.File) error {
		synced = append(synced, f.Name())
		return f.Sync()
	}
	if err := s.save(); err != nil {
		t.Fatal(err)
	}
	var file, folder bool
	for _, n := range synced {
		file = file || n == s.path+".tmp"
		folder = folder || n == filepath.Dir(s.path)
	}
	if !file || !folder {
		t.Fatalf("save doit fsync le fichier d'état et son dossier (fichier=%v dossier=%v, appels=%v)", file, folder, synced)
	}
}

// Un fsync en échec fait remonter l'erreur de save.
func TestStoreSaveReportsFsyncError(t *testing.T) {
	s, err := OpenStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	orig := syncFile
	t.Cleanup(func() { syncFile = orig })
	boom := errors.New("fsync injecté")
	syncFile = func(*os.File) error { return boom }
	if err := s.save(); !errors.Is(err, boom) {
		t.Fatalf("save doit renvoyer l'erreur du fsync, obtenu %v", err)
	}
}

// Un fsync en échec UNIQUEMENT sur le dossier fait remonter l'erreur de save et
// de writeFileDurable (le fsync du fichier réussit). Non parallèle : syncFile
// est une variable globale.
func TestStoreSaveReportsDirFsyncError(t *testing.T) {
	dir := t.TempDir()
	s, err := OpenStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	orig := syncFile
	t.Cleanup(func() { syncFile = orig })

	boom := errors.New("fsync dossier injecté")
	var dirCalls int
	syncFile = func(f *os.File) error {
		if st, err := f.Stat(); err == nil && st.IsDir() {
			dirCalls++
			return boom
		}
		return f.Sync()
	}
	if err := s.save(); !errors.Is(err, boom) {
		t.Fatalf("save doit renvoyer l'erreur du fsync du dossier, obtenu %v", err)
	}
	if dirCalls == 0 {
		t.Fatal("le fsync du dossier n'a pas été appelé")
	}
	if err := writeFileDurable(filepath.Join(dir, "d.json"), []byte("x")); !errors.Is(err, boom) {
		t.Fatalf("writeFileDurable doit renvoyer l'erreur du fsync du dossier, obtenu %v", err)
	}
}

// Un fsync en échec UNIQUEMENT sur le fichier (celui du dossier réussirait)
// fait remonter l'erreur de save, et le fsync du dossier n'est pas tenté après
// cet échec. Non parallèle : syncFile est une variable globale.
func TestStoreSaveReportsFileFsyncError(t *testing.T) {
	s, err := OpenStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	orig := syncFile
	t.Cleanup(func() { syncFile = orig })

	boom := errors.New("fsync fichier injecté")
	var fileCalls, dirCalls int
	syncFile = func(f *os.File) error {
		if st, err := f.Stat(); err == nil && st.IsDir() {
			dirCalls++
			return f.Sync()
		}
		fileCalls++
		return boom
	}
	if err := s.save(); !errors.Is(err, boom) {
		t.Fatalf("save doit renvoyer l'erreur du fsync du fichier, obtenu %v", err)
	}
	if fileCalls == 0 {
		t.Fatal("le fsync du fichier n'a pas été appelé")
	}
	if dirCalls != 0 {
		t.Fatalf("le fsync du dossier ne doit pas être tenté après l'échec du fichier (appels=%d)", dirCalls)
	}
}
