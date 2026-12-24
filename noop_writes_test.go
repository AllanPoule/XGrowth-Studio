package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func setOldModTime(t *testing.T, path string) time.Time {
	t.Helper()
	old := time.Now().Add(-2 * time.Hour).Truncate(time.Second)
	if err := os.Chtimes(path, old, old); err != nil {
		t.Fatalf("chtimes %s : %v", path, err)
	}
	st, err := os.Stat(path)
	if err != nil {
		t.Fatalf("stat %s : %v", path, err)
	}
	return st.ModTime()
}

func modTime(t *testing.T, path string) time.Time {
	t.Helper()
	st, err := os.Stat(path)
	if err != nil {
		t.Fatalf("stat %s : %v", path, err)
	}
	return st.ModTime()
}

func TestStoreUpdateErrNoChangeSkipsSaveAndMemorySwap(t *testing.T) {
	s, err := OpenStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	// Amorçage : écrit data.json une première fois.
	if err := s.Update(func(d *Data) error {
		d.Settings.NewsPrompt = "initial"
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	oldMod := setOldModTime(t, s.path)
	s.modTime = oldMod

	origSync := syncFile
	t.Cleanup(func() { syncFile = origSync })
	syncCalls := 0
	syncFile = func(f *os.File) error {
		syncCalls++
		return f.Sync()
	}

	// errNoChange (direct et enveloppé) : renvoie nil, n'écrit pas et ne garde pas la mutation.
	for _, sentinel := range []error{errNoChange, fmt.Errorf("noop: %w", errNoChange)} {
		if err := s.Update(func(d *Data) error {
			d.Settings.NewsPrompt = "muté mais ignoré"
			return sentinel
		}); err != nil {
			t.Fatalf("Update avec %v doit renvoyer nil, obtenu %v", sentinel, err)
		}
	}
	if syncCalls != 0 {
		t.Fatalf("aucun fsync attendu sur errNoChange, obtenu %d", syncCalls)
	}
	if got := modTime(t, s.path); !got.Equal(oldMod) {
		t.Fatalf("data.json ne doit pas être réécrit sur errNoChange : avant=%v après=%v", oldMod, got)
	}
	if got := s.Snapshot().Settings.NewsPrompt; got != "initial" {
		t.Fatalf("la mémoire ne doit pas être modifiée sur errNoChange : obtenu %q", got)
	}

	// Invariant A5 préservé : une vraie mutation dont l'écriture échoue reste en mémoire.
	restore := breakSave(t, s.path)
	err = s.Update(func(d *Data) error {
		d.Settings.NewsPrompt = "en-memoire"
		return nil
	})
	restore()
	if err == nil {
		t.Fatal("Update doit renvoyer l'erreur d'écriture quand le disque échoue")
	}
	if got := s.Snapshot().Settings.NewsPrompt; got != "en-memoire" {
		t.Fatalf("invariant A5 rompu : obtenu %q, attendu en-memoire", got)
	}
}

func TestIdleTickAndNoopSyncPollSkipDiskWrites(t *testing.T) {
	ctx := context.Background()
	e, _ := newRedditEnv(t, "golang")

	// Changelog local + serveur GitHub fictif.
	changelogDir := t.TempDir()
	changelogPath := filepath.Join(changelogDir, "CHANGELOG.md")
	if err := os.WriteFile(changelogPath, []byte("# Changelog\n- 1.0 : initial\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := e.st.SetChangelogDir(changelogDir); err != nil {
		t.Fatal(err)
	}
	ghSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode([]map[string]any{
			{"id": 1, "full_name": "acme/repo", "html_url": "https://github.com/acme/repo", "description": "demo", "stargazers_count": 5, "language": "Go", "owner": map[string]string{"login": "acme"}},
		})
	}))
	defer ghSrv.Close()
	oldGH := githubAPI
	githubAPI = ghSrv.URL
	t.Cleanup(func() { githubAPI = oldGH })
	// newRedditEnv restreint httpClient.Transport à l'hôte Reddit fictif ;
	// on lève la restriction pour autoriser aussi le serveur GitHub local du test.
	httpClient.Transport = nil

	if _, err := e.st.SaveSources("main", SourceSettings{
		Changelog:  changelogPath,
		GitHubUser: "allan",
		Reddit:     RedditSettings{Subs: []string{"golang"}, EveryMinutes: 60},
	}, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := e.st.SetInboxSettings("main", InboxSettings{Enabled: true, EveryMinutes: 60}); err != nil {
		t.Fatal(err)
	}

	// Ajoute une réponse en cours (brouillon non publié) et une réponse traitée récente
	// (ne doit pas être purgée), ainsi que l'état InboxState à jour.
	now := e.now.UTC()
	if err := e.st.store.Update(func(d *Data) error {
		d.Posts = append(d.Posts, &Post{
			ID: "p_draft", Account: "main", Kind: "reply", Text: "brouillon", Status: StatusDraft, CreatedAt: now, UpdatedAt: now,
		})
		d.Inbox = append(d.Inbox,
			&InboxEntry{ID: "ib_todo", Account: "main", ReplyID: "r1", Status: InboxTodo, DraftPostID: "p_draft", FetchedAt: now, UpdatedAt: now},
			&InboxEntry{ID: "ib_recent", Account: "main", ReplyID: "r2", Status: InboxAnswered, FetchedAt: now, UpdatedAt: now},
		)
		d.inboxState("main").LastAt = now
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	// Amorçage : baseline des sources + un premier passage complet.
	if r := e.st.PollSources(ctx, "", true); len(r) != 1 || !r[0].Baseline || r[0].Error != "" || r[0].RedditErr != "" {
		t.Fatalf("baseline sources attendue sans erreur : %+v", r)
	}
	e.st.TickPublish(ctx)
	e.st.TickAI(ctx)

	// Recule la date de modification de data.json et sources.json pour détecter toute réécriture.
	dataPath := e.st.store.path
	srcPath := e.st.sourcesPath()
	dataOld := setOldModTime(t, dataPath)
	srcOld := setOldModTime(t, srcPath)
	e.st.store.modTime = dataOld

	// Surveille les fsync sur data.json.tmp.
	origSync := syncFile
	t.Cleanup(func() { syncFile = origSync })
	dataSyncs := 0
	syncFile = func(f *os.File) error {
		if f.Name() == dataPath+".tmp" {
			dataSyncs++
		}
		return f.Sync()
	}

	// 1. SyncInbox au repos : aucune écriture data.json.
	if r := e.st.SyncInbox(ctx, "", false); len(r) != 0 {
		t.Fatalf("SyncInbox au repos ne doit rien synchroniser : %+v", r)
	}
	if got := modTime(t, dataPath); !got.Equal(dataOld) {
		t.Fatalf("SyncInbox au repos a réécrit data.json : avant=%v après=%v", dataOld, got)
	}

	// 2. PollSources au repos : renvoie toujours 1 résultat, sans écrire data.json ni sources.json.
	if r := e.st.PollSources(ctx, "", false); len(r) != 1 || r[0].Account != "main" {
		t.Fatalf("PollSources au repos doit garder sa forme de retour : %+v", r)
	}
	if got := modTime(t, dataPath); !got.Equal(dataOld) {
		t.Fatalf("PollSources au repos a réécrit data.json : avant=%v après=%v", dataOld, got)
	}
	if got := modTime(t, srcPath); !got.Equal(srcOld) {
		t.Fatalf("PollSources au repos a réécrit sources.json : avant=%v après=%v", srcOld, got)
	}

	// 3. TickPublish et TickAI au repos : uniquement les 2 écritures de la garde
	//    diskReady (SaveFailing, une par boucle), zéro save supplémentaire et
	//    zéro réécriture sources.json.
	e.now = e.now.Add(time.Minute)
	e.st.TickPublish(ctx)
	e.st.TickAI(ctx)
	if dataSyncs != 2 {
		t.Fatalf("TickPublish/TickAI au repos ne doivent déclencher que les 2 fsyncs de diskReady, obtenu %d", dataSyncs)
	}
	if got := modTime(t, srcPath); !got.Equal(srcOld) {
		t.Fatalf("TickPublish/TickAI au repos ont réécrit sources.json : avant=%v après=%v", srcOld, got)
	}

	// 4. PollSources quand l'intervalle est écoulé mais sans nouveauté :
	//    sources.json est mis à jour, mais data.json n'est PAS réécrit.
	dataOld = setOldModTime(t, dataPath)
	e.st.store.modTime = dataOld
	dataSyncs = 0
	e.now = e.now.Add(61 * time.Minute)
	if r := e.st.PollSources(ctx, "", false); len(r) != 1 || r[0].Changelog != 0 || r[0].Stars != 0 || r[0].Reddit != 0 {
		t.Fatalf("PollSources sans nouveauté : %+v", r)
	}
	if got := modTime(t, srcPath); !got.After(srcOld) {
		t.Fatalf("sources.json doit être mis à jour après un relevé : avant=%v après=%v", srcOld, got)
	}
	if got := modTime(t, dataPath); !got.Equal(dataOld) || dataSyncs != 0 {
		t.Fatalf("data.json ne doit pas être réécrit quand aucun contenu ni log n'est ajouté : mod=%v syncs=%d", got, dataSyncs)
	}

	// 5. PollSources avec une vraie nouveauté : écrit sources.json ET data.json.
	if err := os.WriteFile(changelogPath, []byte("# Changelog\n- 1.1 : skip noop writes\n- 1.0 : initial\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	srcOld2 := setOldModTime(t, srcPath)
	if r := e.st.PollSources(ctx, "", true); len(r) != 1 || r[0].Changelog != 1 {
		t.Fatalf("nouvelle entrée changelog attendue : %+v", r)
	}
	if got := modTime(t, srcPath); !got.After(srcOld2) {
		t.Fatalf("sources.json doit être mis à jour sur nouveauté")
	}
	if got := modTime(t, dataPath); !got.After(dataOld) || dataSyncs == 0 {
		t.Fatalf("data.json doit être mis à jour sur nouveauté : mod=%v syncs=%d", got, dataSyncs)
	}
	if len(itemsFrom(e.st.store.Snapshot(), "changelog")) != 1 {
		t.Fatalf("le nouvel item changelog doit être persisté")
	}

	// 6. markInboxAnswered persiste quand un brouillon devient publié.
	if err := e.st.store.Update(func(d *Data) error {
		d.Post("p_draft").Status = StatusPublished
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	dataOld = setOldModTime(t, dataPath)
	e.st.store.modTime = dataOld
	e.st.markInboxAnswered("main")
	if got := modTime(t, dataPath); !got.After(dataOld) {
		t.Fatal("markInboxAnswered doit persister data.json quand une entrée passe à answered")
	}
	if got := e.st.store.Snapshot().inboxEntry("ib_todo").Status; got != InboxAnswered {
		t.Fatalf("ib_todo doit être answered, obtenu %q", got)
	}

	// 7. pruneInbox persiste quand une entrée traitée dépasse inboxKeepDays.
	e.now = e.now.Add((inboxKeepDays + 2) * 24 * time.Hour)
	dataOld = setOldModTime(t, dataPath)
	e.st.store.modTime = dataOld
	e.st.pruneInbox()
	if got := modTime(t, dataPath); !got.After(dataOld) {
		t.Fatal("pruneInbox doit persister data.json quand des entrées sont purgées")
	}
	if len(e.st.store.Snapshot().Inbox) != 0 {
		t.Fatalf("les entrées traitées anciennes doivent être purgées : %+v", e.st.store.Snapshot().Inbox)
	}

	// 8. recoverStuckPublishing : aucune écriture au repos, persiste quand un post est bloqué.
	dataOld = setOldModTime(t, dataPath)
	e.st.store.modTime = dataOld
	e.st.recoverStuckPublishing()
	if got := modTime(t, dataPath); !got.Equal(dataOld) {
		t.Fatal("recoverStuckPublishing au repos ne doit pas réécrire data.json")
	}
	stuckAt := e.now.Add(-publishingStuckAfter - time.Minute).UTC()
	if err := e.st.store.Update(func(d *Data) error {
		d.Posts = append(d.Posts, &Post{
			ID: "p_stuck", Account: "main", Kind: "post", Text: "bloqué", Status: StatusPublishing, CreatedAt: stuckAt, UpdatedAt: stuckAt,
		})
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	dataOld = setOldModTime(t, dataPath)
	e.st.store.modTime = dataOld
	e.st.recoverStuckPublishing()
	if got := modTime(t, dataPath); !got.After(dataOld) {
		t.Fatal("recoverStuckPublishing doit persister data.json quand un post bloqué est récupéré")
	}
	if got := e.st.store.Snapshot().Post("p_stuck").Status; got != StatusUncertain {
		t.Fatalf("p_stuck doit passer à uncertain, obtenu %q", got)
	}
}

func TestPollSourcesClearsRedditStateWhenSubsRemoved(t *testing.T) {
	ctx := context.Background()
	e, _ := newRedditEnv(t, "golang")
	changelogDir := t.TempDir()
	changelogPath := filepath.Join(changelogDir, "CHANGELOG.md")
	if err := os.WriteFile(changelogPath, []byte("# Changelog\n- 1.0\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := e.st.SetChangelogDir(changelogDir); err != nil {
		t.Fatal(err)
	}
	if _, err := e.st.SaveSources("main", SourceSettings{
		Changelog: changelogPath,
		Reddit:    RedditSettings{Subs: []string{"golang"}, EveryMinutes: 60},
	}, nil); err != nil {
		t.Fatal(err)
	}
	// Premier relevé : remplit RedditAfter et ChangelogAt.
	e.st.PollSources(ctx, "", true)
	if len(e.st.sourceStatesSnapshot().get("main").RedditAfter) == 0 {
		t.Fatal("prérequis : RedditAfter doit être renseigné")
	}

	// Retire Reddit.Subs tout en gardant Changelog (non dû).
	if _, err := e.st.SaveSources("main", SourceSettings{Changelog: changelogPath}, nil); err != nil {
		t.Fatal(err)
	}
	dataPath := e.st.store.path
	srcPath := e.st.sourcesPath()
	dataOld := setOldModTime(t, dataPath)
	srcOld := setOldModTime(t, srcPath)
	e.st.store.modTime = dataOld

	// PollSources doit nettoyer RedditAfter dans sources.json sans réécrire data.json.
	e.st.PollSources(ctx, "", false)
	if got := modTime(t, srcPath); !got.After(srcOld) {
		t.Fatal("sources.json doit être mis à jour quand RedditAfter est vidé")
	}
	if got := modTime(t, dataPath); !got.Equal(dataOld) {
		t.Fatal("data.json ne doit pas être réécrit quand seul SourceState est nettoyé")
	}
	if len(e.st.sourceStatesSnapshot().get("main").RedditAfter) != 0 {
		t.Fatal("RedditAfter doit être vidé après suppression des subs")
	}
}
