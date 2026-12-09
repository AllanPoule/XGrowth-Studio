package main

import (
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
)

const validBackupJSON = `{"version": 2, "accounts": [{"name": "restaure"}], "posts": [], "items": []}`

func skipIfRoot(t *testing.T) {
	t.Helper()
	if os.Geteuid() == 0 {
		t.Skip("les permissions ne sont pas appliquées à root")
	}
}

func noTmp(t *testing.T, path string) {
	t.Helper()
	if _, err := os.Lstat(path + ".tmp"); !os.IsNotExist(err) {
		t.Fatalf(".tmp résiduel (err=%v)", err)
	}
}

func TestWriteFileDurableSuccess(t *testing.T) {
	p := filepath.Join(t.TempDir(), "f.json")
	if err := os.WriteFile(p, []byte("ancien contenu bien plus long"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := writeFileDurable(p, []byte("neuf")); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(p)
	if err != nil || string(b) != "neuf" {
		t.Fatalf("contenu %q err=%v", b, err)
	}
	// Le fichier existant en 0644 passe en 0600 (renommage du .tmp 0600).
	st, _ := os.Stat(p)
	if st.Mode().Perm() != 0o600 {
		t.Fatalf("mode %v", st.Mode().Perm())
	}
	noTmp(t, p)
}

func TestWriteFileDurableEmptyContent(t *testing.T) {
	p := filepath.Join(t.TempDir(), "vide")
	if err := writeFileDurable(p, nil); err != nil {
		t.Fatal(err)
	}
	st, err := os.Stat(p)
	if err != nil || st.Size() != 0 || st.Mode().Perm() != 0o600 {
		t.Fatalf("st=%v err=%v", st, err)
	}
}

func TestWriteFileDurableMissingDir(t *testing.T) {
	p := filepath.Join(t.TempDir(), "absent", "f.json")
	if err := writeFileDurable(p, []byte("x")); err == nil {
		t.Fatal("erreur attendue : dossier absent")
	}
	if _, err := os.Stat(filepath.Dir(p)); !os.IsNotExist(err) {
		t.Fatal("le dossier ne doit pas être créé")
	}
}

func TestWriteFileDurableReadOnlyDir(t *testing.T) {
	skipIfRoot(t)
	dir := t.TempDir()
	p := filepath.Join(dir, "f.json")
	if err := os.WriteFile(p, []byte("intact"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(dir, 0o500); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(dir, 0o700)
	if err := writeFileDurable(p, []byte("neuf")); err == nil {
		t.Fatal("erreur attendue : dossier en lecture seule")
	}
	os.Chmod(dir, 0o700)
	if b, _ := os.ReadFile(p); string(b) != "intact" {
		t.Fatalf("original modifié : %q", b)
	}
	noTmp(t, p)
}

func TestWriteFileDurableRenameFailureCleansTmp(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "cible")
	// La cible est un dossier non vide : le renommage du .tmp échoue.
	if err := os.MkdirAll(filepath.Join(p, "sub"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := writeFileDurable(p, []byte("x")); err == nil {
		t.Fatal("erreur attendue : renommage impossible")
	}
	noTmp(t, p)
	if st, err := os.Stat(p); err != nil || !st.IsDir() {
		t.Fatal("la cible d'origine doit rester intacte")
	}
}

func TestWriteFileDurableWriteFailureCleansTmp(t *testing.T) {
	if _, err := os.Stat("/dev/full"); err != nil {
		t.Skip("/dev/full indisponible")
	}
	p := filepath.Join(t.TempDir(), "f.json")
	if err := os.WriteFile(p, []byte("intact"), 0o600); err != nil {
		t.Fatal(err)
	}
	// .tmp est un lien vers /dev/full : l'écriture échoue (ENOSPC).
	if err := os.Symlink("/dev/full", p+".tmp"); err != nil {
		t.Fatal(err)
	}
	if err := writeFileDurable(p, []byte("neuf")); err == nil {
		t.Fatal("erreur attendue : écriture impossible")
	}
	noTmp(t, p)
	if b, _ := os.ReadFile(p); string(b) != "intact" {
		t.Fatalf("original modifié : %q", b)
	}
}

func TestWriteFileDurableChmodFailureCleansTmp(t *testing.T) {
	skipIfRoot(t)
	if _, err := os.Stat("/dev/null"); err != nil {
		t.Skip("/dev/null indisponible")
	}
	p := filepath.Join(t.TempDir(), "f.json")
	// Écriture réussie sur /dev/null, mais fchmod refusé (non propriétaire).
	if err := os.Symlink("/dev/null", p+".tmp"); err != nil {
		t.Fatal(err)
	}
	if err := writeFileDurable(p, []byte("x")); err == nil {
		t.Fatal("erreur attendue : chmod refusé")
	}
	noTmp(t, p)
	if _, err := os.Stat(p); !os.IsNotExist(err) {
		t.Fatal("la cible ne doit pas exister")
	}
}

func TestWriteFileDurableSyncFailureCleansTmp(t *testing.T) {
	p := filepath.Join(t.TempDir(), "f.json")
	fifo := filepath.Join(t.TempDir(), "fifo")
	if err := syscall.Mkfifo(fifo, 0o600); err != nil {
		t.Skipf("mkfifo indisponible : %v", err)
	}
	// Un lecteur non bloquant permet l'ouverture en écriture ; write et chmod
	// réussissent, fsync échoue (EINVAL sur un tube).
	r, err := os.OpenFile(fifo, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	if err := os.Symlink(fifo, p+".tmp"); err != nil {
		t.Fatal(err)
	}
	if err := writeFileDurable(p, []byte("x")); err == nil {
		t.Fatal("erreur attendue : fsync impossible")
	}
	noTmp(t, p)
	if _, err := os.Stat(p); !os.IsNotExist(err) {
		t.Fatal("la cible ne doit pas exister")
	}
}

func TestWriteFileDurableReplacesStaleTmp(t *testing.T) {
	p := filepath.Join(t.TempDir(), "f.json")
	os.WriteFile(p+".tmp", []byte("reste d'un crash, très long très long"), 0o644)
	if err := writeFileDurable(p, []byte("ok")); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(p); string(b) != "ok" {
		t.Fatalf("contenu %q", b)
	}
	noTmp(t, p)
}

func writeSrc(t *testing.T, content string) string {
	t.Helper()
	src := filepath.Join(t.TempDir(), "src.json")
	if err := os.WriteFile(src, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return src
}

func TestRestoreBackupNominalWithoutExistingData(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "nouveau")
	saved, err := restoreBackup(dir, writeSrc(t, validBackupJSON))
	if err != nil {
		t.Fatal(err)
	}
	if saved != "" {
		t.Fatalf("pas de copie attendue, obtenu %q", saved)
	}
	b, _ := os.ReadFile(filepath.Join(dir, "data.json"))
	if string(b) != validBackupJSON {
		t.Fatalf("contenu %q", b)
	}
	if _, err := os.Stat(backupDir(dir)); !os.IsNotExist(err) {
		t.Fatal("aucun dossier backups ne doit être créé sans état courant")
	}
	st, _ := os.Stat(dir)
	if st.Mode().Perm() != 0o700 {
		t.Fatalf("mode dossier %v", st.Mode().Perm())
	}
}

func TestRestoreBackupMissingSource(t *testing.T) {
	dir := t.TempDir()
	cur := filepath.Join(dir, "data.json")
	os.WriteFile(cur, []byte("etat"), 0o600)
	if _, err := restoreBackup(dir, filepath.Join(t.TempDir(), "absent.json")); err == nil {
		t.Fatal("erreur attendue")
	}
	if b, _ := os.ReadFile(cur); string(b) != "etat" {
		t.Fatalf("état modifié : %q", b)
	}
	if _, err := os.Stat(backupDir(dir)); !os.IsNotExist(err) {
		t.Fatal("aucune copie pre-restore ne doit être créée")
	}
}

func TestRestoreBackupInvalidSourcesKeepState(t *testing.T) {
	cases := map[string]string{
		"corrompue":      "{pas du json",
		"tronquee":       validBackupJSON[:len(validBackupJSON)/2],
		"vide":           "",
		"sans version":   `{"accounts": []}`,
		"version 0":      `{"version": 0}`,
		"version future": `{"version": 9999}`,
		"liste invalide": `{"version": 2, "posts": {"a": 1}}`,
	}
	for name, content := range cases {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			cur := filepath.Join(dir, "data.json")
			os.WriteFile(cur, []byte("etat d'origine"), 0o600)
			_, err := restoreBackup(dir, writeSrc(t, content))
			if err == nil || !strings.Contains(err.Error(), "restauration refusée") {
				t.Fatalf("refus attendu, obtenu %v", err)
			}
			if b, _ := os.ReadFile(cur); string(b) != "etat d'origine" {
				t.Fatalf("état modifié : %q", b)
			}
			if _, err := os.Stat(backupDir(dir)); !os.IsNotExist(err) {
				t.Fatal("aucune copie pre-restore ne doit être créée")
			}
		})
	}
}

func TestRestoreBackupDataDirUnusable(t *testing.T) {
	f := filepath.Join(t.TempDir(), "fichier")
	os.WriteFile(f, []byte("x"), 0o600)
	if _, err := restoreBackup(filepath.Join(f, "sous"), writeSrc(t, validBackupJSON)); err == nil {
		t.Fatal("erreur attendue : dataDir impossible à créer")
	}
}

func TestRestoreBackupLockUnavailable(t *testing.T) {
	skipIfRoot(t)
	dir := t.TempDir()
	cur := filepath.Join(dir, "data.json")
	os.WriteFile(cur, []byte("etat"), 0o600)
	os.Chmod(dir, 0o500) // .lock ne peut pas être créé
	defer os.Chmod(dir, 0o700)
	if _, err := restoreBackup(dir, writeSrc(t, validBackupJSON)); err == nil {
		t.Fatal("erreur attendue : verrou impossible")
	}
	os.Chmod(dir, 0o700)
	if b, _ := os.ReadFile(cur); string(b) != "etat" {
		t.Fatalf("état modifié : %q", b)
	}
}

func TestRestoreBackupDataJSONUnreadable(t *testing.T) {
	dir := t.TempDir()
	// data.json est un dossier : Open réussit, la lecture échoue.
	os.Mkdir(filepath.Join(dir, "data.json"), 0o700)
	if _, err := restoreBackup(dir, writeSrc(t, validBackupJSON)); err == nil {
		t.Fatal("erreur attendue")
	}
	if st, err := os.Stat(filepath.Join(dir, "data.json")); err != nil || !st.IsDir() {
		t.Fatal("l'état d'origine doit rester intact")
	}
}

func TestRestoreBackupDataJSONNoPermission(t *testing.T) {
	skipIfRoot(t)
	dir := t.TempDir()
	cur := filepath.Join(dir, "data.json")
	os.WriteFile(cur, []byte("etat"), 0o000)
	if _, err := restoreBackup(dir, writeSrc(t, validBackupJSON)); err == nil {
		t.Fatal("erreur attendue : data.json illisible")
	}
	os.Chmod(cur, 0o600)
	if b, _ := os.ReadFile(cur); string(b) != "etat" {
		t.Fatalf("état modifié : %q", b)
	}
}

func TestRestoreBackupBackupDirBlocked(t *testing.T) {
	dir := t.TempDir()
	cur := filepath.Join(dir, "data.json")
	os.WriteFile(cur, []byte("etat"), 0o600)
	os.WriteFile(backupDir(dir), []byte("je suis un fichier"), 0o600)
	if _, err := restoreBackup(dir, writeSrc(t, validBackupJSON)); err == nil {
		t.Fatal("erreur attendue : dossier backups impossible")
	}
	if b, _ := os.ReadFile(cur); string(b) != "etat" {
		t.Fatalf("état modifié : %q", b)
	}
}

func TestRestoreBackupPreRestoreCopyFails(t *testing.T) {
	skipIfRoot(t)
	dir := t.TempDir()
	cur := filepath.Join(dir, "data.json")
	os.WriteFile(cur, []byte("etat"), 0o600)
	os.Mkdir(backupDir(dir), 0o500)
	defer os.Chmod(backupDir(dir), 0o700)
	_, err := restoreBackup(dir, writeSrc(t, validBackupJSON))
	if err == nil || !strings.Contains(err.Error(), "copie de l'état courant impossible") {
		t.Fatalf("erreur attendue, obtenu %v", err)
	}
	if b, _ := os.ReadFile(cur); string(b) != "etat" {
		t.Fatalf("état modifié : %q", b)
	}
}

func TestRestoreBackupFinalWriteFails(t *testing.T) {
	dir := t.TempDir()
	cur := filepath.Join(dir, "data.json")
	os.WriteFile(cur, []byte("etat"), 0o600)
	// data.json.tmp est un dossier : l'écriture finale échoue après la copie.
	os.Mkdir(cur+".tmp", 0o700)
	saved, err := restoreBackup(dir, writeSrc(t, validBackupJSON))
	if err == nil {
		t.Fatal("erreur attendue")
	}
	if saved == "" {
		t.Fatal("le chemin de la copie pre-restore doit être renvoyé")
	}
	if b, _ := os.ReadFile(saved); string(b) != "etat" {
		t.Fatalf("copie %q", b)
	}
	if b, _ := os.ReadFile(cur); string(b) != "etat" {
		t.Fatalf("état d'origine modifié : %q", b)
	}
}
