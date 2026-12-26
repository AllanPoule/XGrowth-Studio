package main

// Écritures de data.json : l'essai du disque ne réécrit pas le fichier, et rien
// de ce qui est dû n'est oublié. Non parallèles : syncFile est une variable
// globale.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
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

// L'essai du disque utilise data.json.tmp, comme toute écriture : sans le verrou
// entre processus, il remplacerait par des zéros le fichier qu'un autre
// processus est sur le point de renommer en data.json.
func TestDiskProbeWaitsForOtherProcessLock(t *testing.T) {
	dir := t.TempDir()
	s, other := openStore(t, dir), openStore(t, dir)
	if err := other.flock(syscall.LOCK_EX); err != nil {
		t.Fatal(err)
	}
	half := []byte("écriture en cours d'un autre processus")
	if err := os.WriteFile(s.path+".tmp", half, 0o600); err != nil {
		t.Fatal(err)
	}
	done := make(chan bool, 1)
	go func() { done <- s.SaveFailing() }()
	select {
	case <-done:
		t.Fatal("essai fait pendant l'écriture d'un autre processus")
	case <-time.After(200 * time.Millisecond):
	}
	if b, err := os.ReadFile(s.path + ".tmp"); err != nil || string(b) != string(half) {
		t.Fatalf("fichier temporaire de l'autre processus modifié (err %v)", err)
	}
	if err := other.flock(syscall.LOCK_UN); err != nil {
		t.Fatal(err)
	}
	if <-done {
		t.Fatal("disque sain annoncé en panne")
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

// ---------------------------------------------------------------- écritures sans changement

func noop(*Data) error { return nil }

func TestUpdateWithoutChangeDoesNotWrite(t *testing.T) {
	dir := t.TempDir()
	if err := setPrompt(openStore(t, dir), "un"); err != nil {
		t.Fatal(err)
	}
	s := openStore(t, dir) // empreinte prise à la lecture
	n := countDataWrites(t, s)
	for range 3 {
		if err := s.Update(noop); err != nil {
			t.Fatal(err)
		}
	}
	if *n != 0 {
		t.Fatalf("%d écriture(s) sans changement, attendu 0", *n)
	}
	for i, v := range []string{"deux", "un", "un"} { // empreinte prise à l'écriture
		if err := setPrompt(s, v); err != nil {
			t.Fatal(err)
		}
		if got := diskPrompt(t, s); got != v {
			t.Fatalf("étape %d : disque %q, attendu %q", i, got, v)
		}
	}
	if *n != 2 {
		t.Fatalf("%d écriture(s), attendu 2", *n)
	}
}

func TestIdleTickDoesNotWriteDataFile(t *testing.T) {
	ctx := context.Background()
	e := newEnv(t)
	e.st.logf = func(string, ...any) {}
	e.st.Tick(ctx)
	n := countDataWrites(t, e.st.store)
	for range 5 {
		e.now = e.now.Add(time.Second)
		e.st.Tick(ctx)
	}
	if *n != 0 {
		t.Fatalf("%d écriture(s) de data.json au repos, attendu 0", *n)
	}
}

// Sans planificateur, une action qui n'apporte rien de nouveau enregistre
// quand même ce qu'une écriture ratée a laissé en mémoire.
func TestActionWithoutNewsFlushesPendingWrite(t *testing.T) {
	ctx := context.Background()
	for name, act := range map[string]func(*env) error{
		"Update":      func(e *env) error { return e.st.store.Update(noop) },
		"SyncInbox":   func(e *env) error { e.st.SyncInbox(ctx, "", true); return nil },
		"PollSources": func(e *env) error { e.st.PollSources(ctx, "", true); return nil },
	} {
		t.Run(name, func(t *testing.T) {
			e := newEnv(t)
			e.st.logf = func(string, ...any) {}
			followChangelog(t, e)
			pendingPrompt(t, e.st.store, "en attente")
			if err := act(e); err != nil {
				t.Fatal(err)
			}
			if got := diskPrompt(t, e.st.store); got != "en attente" {
				t.Fatalf("disque : %q, l'écriture en attente n'est pas réessayée", got)
			}
		})
	}
}

// Dossier non synchronisé : data.json porte déjà le nouveau contenu, mais
// l'écriture a échoué. Elle est refaite même si le contenu est identique.
func TestUnsyncedDirectoryIsRetriedWithoutChange(t *testing.T) {
	s := openStore(t, t.TempDir())
	orig := syncFile
	t.Cleanup(func() { syncFile = orig })
	syncFile = func(f *os.File) error {
		if f.Name() == s.Dir() {
			return syscall.EIO
		}
		return orig(f)
	}
	if err := setPrompt(s, "x"); !errors.Is(err, syscall.EIO) {
		t.Fatalf("erreur %v, attendu EIO", err)
	}
	syncFile = orig
	n := countDataWrites(t, s)
	if err := s.Update(noop); err != nil || *n != 1 {
		t.Fatalf("erreur %v, %d écriture(s), attendu 1", err, *n)
	}
}

// L'empreinte suit ce qu'un autre processus écrit : son contenu est relu, pas
// réécrit, et revenir à l'ancienne valeur est bien une nouvelle écriture.
func TestFingerprintFollowsForeignWrite(t *testing.T) {
	dir := t.TempDir()
	s, other := openStore(t, dir), openStore(t, dir)
	if err := setPrompt(s, "ancien"); err != nil {
		t.Fatal(err)
	}
	if err := setPrompt(other, "autre processus"); err != nil {
		t.Fatal(err)
	}
	n := countDataWrites(t, s)
	if err := s.Update(noop); err != nil {
		t.Fatal(err)
	}
	if got := diskPrompt(t, s); got != "autre processus" || *n != 0 {
		t.Fatalf("disque : %q après %d écriture(s)", got, *n)
	}
	if err := setPrompt(s, "ancien"); err != nil {
		t.Fatal(err)
	}
	if got := diskPrompt(t, s); got != "ancien" {
		t.Fatalf("disque : %q, écriture utile sautée", got)
	}
}

func TestDataFileWrittenWhenMissingOrMigrated(t *testing.T) {
	dir := t.TempDir()
	s := openStore(t, dir)
	if _, err := os.Stat(s.path); err != nil {
		t.Fatalf("première ouverture : %v", err)
	}
	if err := setPrompt(s, "gardé"); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(s.path); err != nil {
		t.Fatal(err)
	}
	if err := s.Update(noop); err != nil || diskPrompt(t, s) != "gardé" {
		t.Fatalf("fichier supprimé à la main non réécrit (err %v)", err)
	}
	old := []byte(`{"version":1,"settings":{"minGapMinutes":60,"newsPrompt":"ancien"}}`)
	for name, reach := range map[string]func() error{
		"ouverture": func() error { _, err := OpenStore(dir); return err },
		"relecture": func() error { return s.Update(noop) },
	} {
		if err := os.WriteFile(s.path, old, 0o600); err != nil {
			t.Fatal(err)
		}
		if err := reach(); err != nil {
			t.Fatal(err)
		}
		b, err := os.ReadFile(s.path)
		if err != nil {
			t.Fatal(err)
		}
		if d := dataFrom(t, b); d.Version != dataVersion || d.Settings.NewsPrompt != "ancien" {
			t.Fatalf("%s : migration non écrite, version %d", name, d.Version)
		}
	}
}

func TestUpdateWithoutChangeKeepsDailyBackup(t *testing.T) {
	dir := t.TempDir()
	s := openStore(t, dir)
	if err := os.RemoveAll(backupDir(dir)); err != nil {
		t.Fatal(err)
	}
	n := countDataWrites(t, s)
	if err := s.Update(noop); err != nil {
		t.Fatal(err)
	}
	if got := len(listBackups(dir)); got != 1 || *n != 0 {
		t.Fatalf("%d sauvegarde(s) et %d écriture(s) de data.json, attendu 1 et 0", got, *n)
	}
}

func TestReserveAlwaysWrites(t *testing.T) {
	s := openStore(t, t.TempDir())
	n := countDataWrites(t, s)
	if err := s.Reserve(noop); err != nil || *n != 1 {
		t.Fatalf("erreur %v, %d écriture(s), attendu 1", err, *n)
	}
	restore := breakSave(t, s.path)
	defer restore()
	if err := s.Reserve(noop); err == nil {
		t.Fatal("réservation annoncée écrite alors que le disque refuse")
	}
}

// ---------------------------------------------------------------- sources.json, dans la transaction de data.json

// followChangelog suit un changelog local, premier relevé fait.
func followChangelog(t *testing.T, e *env) string {
	t.Helper()
	dir := t.TempDir()
	p := filepath.Join(dir, "CHANGELOG.md")
	if err := os.WriteFile(p, []byte("# C\n- 1.0\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := e.st.SetChangelogDir(dir); err != nil {
		t.Fatal(err)
	}
	if _, err := e.st.SaveSources("main", SourceSettings{Changelog: p}, nil); err != nil {
		t.Fatal(err)
	}
	e.st.PollSources(context.Background(), "", true)
	return p
}

// Une nouveauté arrive une seule fois, que data.json ou sources.json refuse
// l'écriture, avec ou sans planificateur.
func TestNewsItemArrivesOnceAcrossDiskFailure(t *testing.T) {
	ctx := context.Background()
	for _, which := range []string{"data", "sources"} {
		for name, pass := range map[string]func(*env){
			"direct": func(e *env) { e.st.PollSources(ctx, "", false) },
			"Tick":   func(e *env) { e.st.TickAI(ctx) },
		} {
			t.Run(which+"/"+name, func(t *testing.T) {
				e := newEnv(t)
				e.st.logf = func(string, ...any) {}
				p := followChangelog(t, e)
				if err := os.WriteFile(p, []byte("# C\n- 1.1\n- 1.0\n"), 0o600); err != nil {
					t.Fatal(err)
				}
				broken := e.st.store.path
				if which == "sources" {
					broken = e.st.sourcesPath()
				}
				e.now = e.now.Add(61 * time.Minute)
				restore := breakSave(t, broken)
				e.st.PollSources(ctx, "", false) // panne arrivée après la garde
				for range 4 {
					e.now = e.now.Add(time.Minute)
					pass(e)
				}
				restore()
				for range 3 {
					e.now = e.now.Add(time.Minute)
					pass(e)
				}
				if n := len(itemsFrom(onDisk(t, e), "changelog")); n != 1 {
					t.Fatalf("%d contenu(s) sur le disque, attendu 1", n)
				}
			})
		}
	}
}

// Brouillons d'une actualité enregistrés, puis panne à plusieurs moments : l'IA
// n'est appelée qu'une fois et la liste des posts traités est gardée.
func TestNewsDraftNotReplayedAfterDiskFailure(t *testing.T) {
	for _, skip := range []int{2, 4, 6} {
		t.Run(fmt.Sprint(skip), func(t *testing.T) {
			e := newEnv(t)
			e.st.logf = func(string, ...any) {}
			newsPosts(t, e, 3)
			calls, left, armed := 0, 0, false
			e.ai.fail = func(string) error {
				if calls++; calls == 1 {
					armed, left = true, skip
				}
				return nil
			}
			orig := syncFile
			t.Cleanup(func() { syncFile = orig })
			syncFile = func(f *os.File) error {
				if armed {
					if left == 0 {
						return syscall.EIO
					}
					left--
				}
				return orig(f)
			}
			e.st.DraftNews(context.Background())
			armed = false
			for range 5 {
				e.now = e.now.Add(time.Minute)
				e.st.TickAI(context.Background())
			}
			if calls != 1 || len(e.st.sourceStatesSnapshot().get("main").NewsDone) == 0 {
				t.Fatalf("%d appel(s) IA, attendu 1 ; posts traités : %v", calls, e.st.sourceStatesSnapshot().get("main").NewsDone)
			}
		})
	}
}

// Deux processus modifient l'état des sources en même temps : rien ne se perd,
// même quand data.json n'a pas à être réécrit.
func TestTwoProcessesKeepBothSourceStates(t *testing.T) {
	e := newEnv(t)
	other := NewStudio(openStore(t, e.st.store.Dir()))
	started, done := make(chan struct{}), make(chan error, 1)
	if err := e.st.updateSources("main", func(_ *Data, x *SourceState) {
		go func() {
			close(started)
			done <- other.updateSources("autre", func(_ *Data, y *SourceState) { y.NewsDone = []string{"b"} })
		}()
		<-started
		time.Sleep(100 * time.Millisecond) // laisse l'autre atteindre le verrou
		x.NewsDone = []string{"a"}
	}); err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	s := e.st.sourceStatesSnapshot()
	if len(s.get("main").NewsDone) != 1 || len(s.get("autre").NewsDone) != 1 {
		t.Fatalf("état des sources perdu : main=%v autre=%v", s.get("main").NewsDone, s.get("autre").NewsDone)
	}
}

// Sauvegarde du jour en échec alors que data.json s'écrit : une ligne au début
// de la panne, une au retour, et un nouvel essai à chaque passage.
func TestDailyBackupFailureLogsOnce(t *testing.T) {
	e := newEnv(t)
	dir := e.st.store.Dir()
	var lines []string
	e.st.store.logf = func(f string, a ...any) { lines = append(lines, fmt.Sprintf(f, a...)) }
	for round := 1; round <= 2; round++ {
		// un fichier à la place du dossier des sauvegardes
		if err := os.RemoveAll(backupDir(dir)); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(backupDir(dir), nil, 0o600); err != nil {
			t.Fatal(err)
		}
		for i := range 5 {
			if err := setPrompt(e.st.store, fmt.Sprint(round, i)); err != nil { // data.json s'écrit
				t.Fatal(err)
			}
			e.st.Tick(t.Context())
		}
		if len(lines) != 2*round-1 || strings.Contains(lines[len(lines)-1], dir) {
			t.Fatalf("panne %d : %d ligne(s), attendu %d, sans chemin : %q", round, len(lines), 2*round-1, lines)
		}
		if err := os.Remove(backupDir(dir)); err != nil {
			t.Fatal(err)
		}
		// un seul essai suffit : la sauvegarde est retentée dès le passage suivant
		if e.st.store.SaveFailing() || len(listBackups(dir)) != 1 {
			t.Fatalf("retour %d : %d sauvegarde(s), attendu 1", round, len(listBackups(dir)))
		}
		e.st.Tick(t.Context())
		if len(lines) != 2*round {
			t.Fatalf("retour %d : %d ligne(s), attendu %d : %q", round, len(lines), 2*round, lines)
		}
	}
}
