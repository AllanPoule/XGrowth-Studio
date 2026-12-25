package main

// Écritures de data.json : l'essai du disque ne réécrit pas le fichier, et rien
// de ce qui est dû n'est oublié. Non parallèles : syncFile est une variable
// globale.

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
)

// hookWrites appelle fn, avec le nom et la taille, à chaque fichier sur le point
// d'être enregistré ; une erreur de fn fait échouer cette écriture.
func hookWrites(t *testing.T, fn func(name string, size int64) error) {
	t.Helper()
	orig := syncFile
	t.Cleanup(func() { syncFile = orig })
	syncFile = func(f *os.File) error {
		if fi, err := f.Stat(); err == nil && !fi.IsDir() {
			if err := fn(f.Name(), fi.Size()); err != nil {
				return err
			}
		}
		return orig(f)
	}
}

// countDataWrites compte les écritures complètes de data.json (l'essai du
// disque passe par le même fichier temporaire, avec une taille fixe).
func countDataWrites(t *testing.T, s *Store) *int {
	t.Helper()
	n := 0
	hookWrites(t, func(name string, size int64) error {
		if name == s.path+".tmp" && size != probeSize {
			n++
		}
		return nil
	})
	return &n
}

// nearlyFull simule un disque presque plein : seuls les fichiers d'un bloc au
// plus passent, tant que *full est vrai.
func nearlyFull(t *testing.T, full *bool) {
	t.Helper()
	hookWrites(t, func(_ string, size int64) error {
		if *full && size > probeSize {
			return syscall.ENOSPC
		}
		return nil
	})
}

func setPrompt(s *Store, v string) error {
	return s.Update(func(d *Data) error { d.Settings.NewsPrompt = v; return nil })
}

// pendingPrompt laisse un changement en mémoire seulement.
func pendingPrompt(t *testing.T, s *Store, v string) {
	t.Helper()
	restore := breakSave(t, s.path)
	err := setPrompt(s, v)
	restore()
	if err == nil {
		t.Fatal("prérequis : l'écriture aurait dû échouer")
	}
}

func openStore(t *testing.T, dir string) *Store {
	t.Helper()
	s, err := OpenStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// diskPrompt lit la valeur écrite, sans passer par un Store.
func diskPrompt(t *testing.T, s *Store) string {
	t.Helper()
	b, err := os.ReadFile(s.path)
	if err != nil {
		t.Fatal(err)
	}
	return dataFrom(t, b).Settings.NewsPrompt
}

func TestDiskProbeLeavesDataFileAlone(t *testing.T) {
	s := openStore(t, t.TempDir())
	n := countDataWrites(t, s)
	for range 3 {
		if s.SaveFailing() {
			t.Fatal("disque sain annoncé en panne")
		}
	}
	if *n != 0 {
		t.Fatalf("%d écriture(s) de data.json, attendu 0", *n)
	}
	if _, err := os.Stat(s.path + ".tmp"); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("fichier d'essai laissé en place (err %v)", err)
	}
}

// Un arrêt brutal pendant l'essai laisse le petit fichier : le passage suivant
// le reprend, sans erreur, et le retire.
func TestDiskProbeReusesLeftoverFile(t *testing.T) {
	s := openStore(t, t.TempDir())
	if err := os.WriteFile(s.path+".tmp", []byte(strings.Repeat("reste", 5000)), 0o600); err != nil {
		t.Fatal(err)
	}
	if s.SaveFailing() {
		t.Fatal("un reste du petit fichier ne doit pas passer pour une panne")
	}
	if _, err := os.Stat(s.path + ".tmp"); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("reste non retiré (err %v)", err)
	}
}

// Chaque étape de l'essai compte : fichier refusé, puis dossier refusé.
func TestDiskProbeReportsFailure(t *testing.T) {
	for _, dir := range []bool{false, true} {
		s := openStore(t, t.TempDir())
		orig := syncFile
		t.Cleanup(func() { syncFile = orig })
		syncFile = func(f *os.File) error {
			if fi, err := f.Stat(); err == nil && fi.IsDir() == dir {
				return syscall.EIO
			}
			return orig(f)
		}
		failing := s.SaveFailing()
		syncFile = orig
		if !failing {
			t.Fatalf("dossier=%v : panne non vue", dir)
		}
	}
}

// Une écriture ratée est réessayée par l'essai suivant, une seule fois. Ensuite
// data.json n'est plus réécrit.
func TestFailedWriteIsRetriedOnceByProbe(t *testing.T) {
	s := openStore(t, t.TempDir())
	pendingPrompt(t, s, "en attente")
	n := countDataWrites(t, s)
	for range 3 {
		if s.SaveFailing() {
			t.Fatal("disque réparé annoncé en panne")
		}
	}
	if got := diskPrompt(t, s); got != "en attente" || *n != 1 {
		t.Fatalf("disque : %q après %d écriture(s), attendu « en attente » après 1", got, *n)
	}
}

// Écriture en attente, puis un autre processus écrit data.json : SaveFailing
// relit d'abord le fichier et n'écrase pas ce qui vient d'arriver.
func TestDiskProbeRereadsForeignWrite(t *testing.T) {
	dir := t.TempDir()
	s, other := openStore(t, dir), openStore(t, dir)
	pendingPrompt(t, s, "en attente")
	if err := setPrompt(other, "autre processus"); err != nil {
		t.Fatal(err)
	}
	if s.SaveFailing() {
		t.Fatal("disque sain annoncé en panne")
	}
	if got := diskPrompt(t, s); got != "autre processus" {
		t.Fatalf("disque : %q, l'écriture de l'autre processus est perdue", got)
	}
}

func TestDiskProbeRewritesMissingOrOldDataFile(t *testing.T) {
	s := openStore(t, t.TempDir())
	if err := setPrompt(s, "gardé"); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(s.path); err != nil {
		t.Fatal(err)
	}
	if s.SaveFailing() || diskPrompt(t, s) != "gardé" {
		t.Fatal("fichier supprimé à la main : il doit être réécrit")
	}
	old := `{"version":1,"settings":{"minGapMinutes":60,"newsPrompt":"ancien"}}`
	if err := os.WriteFile(s.path, []byte(old), 0o600); err != nil {
		t.Fatal(err)
	}
	if s.SaveFailing() {
		t.Fatal("disque sain annoncé en panne")
	}
	b, err := os.ReadFile(s.path)
	if err != nil {
		t.Fatal(err)
	}
	if d := dataFrom(t, b); d.Version != dataVersion || d.Settings.NewsPrompt != "ancien" {
		t.Fatalf("migration non écrite : version %d, %q", d.Version, d.Settings.NewsPrompt)
	}
}

// La sauvegarde du jour ne dépend pas d'une réécriture de data.json.
func TestDiskProbeKeepsDailyBackup(t *testing.T) {
	dir := t.TempDir()
	s := openStore(t, dir)
	if err := os.RemoveAll(backupDir(dir)); err != nil {
		t.Fatal(err)
	}
	n := countDataWrites(t, s)
	if s.SaveFailing() {
		t.Fatal("disque sain annoncé en panne")
	}
	if got := len(listBackups(dir)); got != 1 || *n != 0 {
		t.Fatalf("%d sauvegarde(s) et %d écriture(s) de data.json, attendu 1 et 0", got, *n)
	}
}

// Disque presque plein avant l'envoi : le petit fichier passe, la réservation
// non. Rien ne part, le passage suivant est en pause, et le post part une seule
// fois quand la place revient.
func TestNearlyFullDiskSendsNothingThenPauses(t *testing.T) {
	ctx := context.Background()
	e := newEnv(t)
	var lines []string
	e.st.logf = func(f string, _ ...any) { lines = append(lines, f) }
	p := duePost(t, e)
	fillStore(t, e.st.store, 4*probeSize)
	full := true
	nearlyFull(t, &full)
	e.st.TickPublish(ctx)
	if len(e.x.posted) != 0 || e.st.store.Snapshot().Post(p.ID).Status != p.Status {
		t.Fatal("réservation non écrite : rien ne doit partir ni changer")
	}
	if len(lines) != 0 {
		t.Fatalf("prérequis : le petit fichier devait passer (%q)", lines)
	}
	e.st.TickPublish(ctx)
	if len(lines) != 1 || !e.st.store.SaveFailing() {
		t.Fatalf("la pause doit arriver au passage suivant (%q)", lines)
	}
	full = false
	e.st.TickPublish(ctx)
	e.st.TickPublish(ctx)
	if n := len(e.x.posted); n != 1 {
		t.Fatalf("%d envoi(s), attendu 1", n)
	}
	if got := onDisk(t, e).Post(p.ID).Status; got != StatusPublished {
		t.Fatalf("statut %s, attendu published", got)
	}
}

// Disque presque plein pendant l'envoi : le résultat reste en mémoire, il est
// écrit au retour de la place, et le post ne repart pas.
func TestNearlyFullDiskDuringSendDoesNotResend(t *testing.T) {
	ctx := context.Background()
	e := newEnv(t)
	e.st.logf = func(string, ...any) {}
	p := duePost(t, e)
	fillStore(t, e.st.store, 4*probeSize)
	full := false
	nearlyFull(t, &full)
	e.st.backendFor = func(*Account) (XBackend, error) {
		return breakOnPost{e.x, func() { full = true }}, nil
	}
	for range 3 {
		e.st.TickPublish(ctx)
	}
	if !e.st.store.SaveFailing() || onDisk(t, e).Post(p.ID).Status != StatusPublishing {
		t.Fatal("disque presque plein : la pause doit tenir")
	}
	full = false
	e.st.TickPublish(ctx)
	if got := onDisk(t, e).Post(p.ID).Status; got != StatusPublished || len(e.x.posted) != 1 {
		t.Fatalf("statut %s et %d envoi(s), attendu published et 1", got, len(e.x.posted))
	}
}

// Disque presque plein pendant un appel IA : la réponse reste en mémoire et
// l'IA n'est pas rappelée, ni pendant la panne ni après.
func TestNearlyFullDiskDoesNotReplayAI(t *testing.T) {
	ctx := context.Background()
	e := newEnv(t)
	e.st.logf = func(string, ...any) {}
	perfFixture(t, e, "main")
	e.tune(t, nil, func(s *Settings) { s.AutoPerfAnalysis = true })
	e.st.backendFor = func(*Account) (XBackend, error) { return nil, errors.New("X fictif injoignable") }
	full := false
	nearlyFull(t, &full)
	hit := false
	e.ai.fail = func(user string) error {
		if !hit && strings.Contains(user, "<signaux>") {
			hit, full = true, true
		}
		return nil
	}
	e.st.TickAI(ctx)
	calls := e.ai.count()
	if !hit || len(perfRules(onDisk(t, e))) != 0 {
		t.Fatal("prérequis : analyse absente du disque")
	}
	e.st.TickAI(ctx)
	if !e.st.store.SaveFailing() {
		t.Fatal("la pause doit tenir tant que data.json ne passe pas")
	}
	full = false
	e.st.TickAI(ctx)
	if len(perfRules(onDisk(t, e))) == 0 || e.ai.count() != calls {
		t.Fatalf("analyse perdue ou rejouée : %d appel(s), attendu %d", e.ai.count(), calls)
	}
}

// Une réservation ratée ne change rien, et l'essai suivant porte sur data.json.
func TestFailedReserveMakesNextProbeUseDataFile(t *testing.T) {
	s := openStore(t, t.TempDir())
	fillStore(t, s, 4*probeSize)
	full := true
	nearlyFull(t, &full)
	if s.SaveFailing() {
		t.Fatal("prérequis : le petit fichier passe")
	}
	if err := s.Reserve(func(d *Data) error { d.Settings.NewsPrompt = "réservé"; return nil }); !errors.Is(err, syscall.ENOSPC) {
		t.Fatalf("réservation : %v, attendu ENOSPC", err)
	}
	if got := s.Snapshot().Settings.NewsPrompt; got != "" {
		t.Fatalf("réservation ratée gardée en mémoire : %q", got)
	}
	if !s.SaveFailing() {
		t.Fatal("data.json ne passe pas : la panne doit être vue")
	}
	if _, err := os.Stat(filepath.Join(s.Dir(), "data.json.tmp")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("fichier temporaire laissé (err %v)", err)
	}
}

func dataFrom(t *testing.T, b []byte) *Data {
	t.Helper()
	d := &Data{}
	if err := json.Unmarshal(b, d); err != nil {
		t.Fatal(err)
	}
	return d
}
