package main

// Studio web : une application d'une page (web/, embarquée dans le binaire) et
// une API JSON. Protections : mot de passe et sessions (auth.go), liste des noms
// d'hôte autorisés (contre le DNS rebinding), en-tête X-XGrowth exigé sur
// chaque POST (contre les formulaires d'autres sites).

import (
	"compress/gzip"
	"context"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"net/textproto"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

//go:embed web
var webFS embed.FS

type ServeOptions struct {
	Addr   string
	Hosts  []string // noms d'hôte autorisés en plus de localhost
	NoAuth bool

	requests *requestLog // demandes répétées ; posé par serve
}

func serve(ctx context.Context, st *Studio, opt ServeOptions) error {
	ctx, cancel := context.WithCancel(ctx)
	release := detectionsStopWith(ctx)
	defer func() { cancel(); release() }()
	opt.requests = newRequestLog(ctx, st.now)
	clis := &cliRequests{ctx: ctx}
	srv := &http.Server{Addr: opt.Addr, Handler: clis.handler(buildHandler(st, opt)), ReadHeaderTimeout: 10 * time.Second}
	ln, err := net.Listen("tcp", opt.Addr)
	if err != nil {
		return err
	}
	fmt.Fprintf(os.Stderr, "xgrowth %s : studio sur http://%s\n", version, ln.Addr())
	go func() { <-ctx.Done(); _ = srv.Close() }()
	err = srv.Serve(ln)
	cancel()
	limit := time.Now().Add(requestStopWait)
	if kept, cli := opt.requests.stop(requestStopWait), clis.wait(time.Until(limit)); !kept || !cli {
		fmt.Fprintln(os.Stderr, "xgrowth : une demande n'a pas fini à temps, arrêt forcé")
	}
	if err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

func buildHandler(st *Studio, opt ServeOptions) http.Handler {
	gate := &authGate{store: st.store, disable: opt.NoAuth}
	if opt.requests == nil {
		opt.requests = newRequestLog(context.Background(), st.now)
	}
	mux := http.NewServeMux()

	static, _ := fs.Sub(webFS, "web")
	files := http.FileServerFS(static)
	mux.HandleFunc("GET /", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/" || !strings.Contains(r.URL.Path, ".") {
			b, _ := fs.ReadFile(static, "index.html")
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.Header().Set("Cache-Control", "no-cache")
			_, _ = w.Write(b)
			return
		}
		w.Header().Set("Cache-Control", "no-cache")
		files.ServeHTTP(w, r)
	})

	decode := func(w http.ResponseWriter, r *http.Request) (map[string]any, bool) {
		if r.Header.Get("X-XGrowth") != "1" {
			http.Error(w, "en-tête X-XGrowth manquant", http.StatusForbidden)
			return nil, false
		}
		body := map[string]any{}
		if r.ContentLength != 0 {
			if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&body); err != nil {
				reply(w, nil, fmt.Errorf("JSON invalide : %w", err))
				return nil, false
			}
		}
		return body, true
	}
	gate.routes(mux, decode)
	registerLinkedIn(mux, st, gate)

	mux.HandleFunc("GET /api/scheduler", func(w http.ResponseWriter, r *http.Request) {
		reply(w, st.SchedulerStatus(), nil)
	})
	mux.HandleFunc("GET /api/state", func(w http.ResponseWriter, r *http.Request) {
		d := st.store.Snapshot()
		items := d.Items
		if len(items) > 300 {
			items = items[len(items)-300:]
		}
		logs := d.Log
		if len(logs) > 80 {
			logs = logs[len(logs)-80:]
		}
		ai := st.aiSettings()
		mix := map[string]TypeMix{}
		for _, a := range d.Accounts {
			if types := PostTypesFor(a, d.Settings); len(types) > 0 {
				mix[a.Name] = ComputeTypeMix(d, a.Name, types, time.Now())
			}
		}
		// résumé des performances par compte : calcul seul, sans appel IA
		perf := map[string]PerfDigest{}
		for _, a := range d.Accounts {
			perf[a.Name] = ComputePerfDigest(d, a.Name, st.now())
		}
		// Les listes vides partent en [] et jamais en null : l'interface les
		// parcourt sans test (un studio sans aucun post plantait à l'affichage).
		reply(w, map[string]any{
			"accounts": orEmpty(d.Accounts), "posts": orEmpty(d.Posts), "items": orEmpty(items), "settings": d.Settings,
			"learnings": orEmpty(d.Learnings), "rules": orEmpty(sortedRules(d.RuleProposals)), "rulesReview": ComputeRulesReview(d, st.now()), "typeMix": mix, "perf": perf, "ideas": orEmpty(d.Ideas),
			"aiStopped":          d.aiStopped(st.sourceStatesSnapshot(), st.now()),
			"feedbackCategories": FeedbackCategories, "mediaLimits": mediaLimitsByAccount(d),
			"campaigns": orEmpty(d.Campaigns), "candidates": orEmpty(sortedCandidates(d.Candidates, 300)), "campaignStats": campaignStats(d, time.Now()),
			"commentsDefault": DefaultCommentsPrompt,
			"defaults":        map[string]any{"prompts": DefaultPrompts, "postTypes": DefaultPostTypes, "linkedin": map[string]any{"maxChars": linkedinMaxChars, "lines": linkedinLines}},
			"linkedin":        map[string]any{"configured": st.liCfg().configured(), "accounts": st.linkedinStates(d)},
			"control":         st.ControlReport(d),
			"inbox":           orEmpty(inboxView(d, 300)), "inboxState": inboxStatus(d, st.now()),
			"log": orEmpty(logs), "calendar": orEmpty(calendar(d, 21, time.Now())),
			"ai": map[string]string{"provider": ai.AIProvider, "model": ai.Model}, "version": version,
		}, nil)
	})
	mux.HandleFunc("GET /api/stats", func(w http.ResponseWriter, r *http.Request) {
		d := st.store.Snapshot()
		f := StatsFilter{Account: r.URL.Query().Get("account")}
		if f.Account != "" && d.Account(f.Account) == nil {
			reply(w, nil, errors.New("compte inconnu"))
			return
		}
		if v := r.URL.Query().Get("days"); v != "" {
			n, err := strconv.Atoi(v)
			if err != nil || n < 0 || n > 3650 {
				reply(w, nil, errors.New("période invalide (nombre de jours, 0 = tout)"))
				return
			}
			f.Days = n
		}
		reply(w, ComputeStats(d, f, st.now()), nil)
	})
	mux.HandleFunc("GET /api/sources", func(w http.ResponseWriter, r *http.Request) {
		reply(w, st.sourcesStatus(), nil)
	})
	mux.HandleFunc("GET /api/reddit", func(w http.ResponseWriter, r *http.Request) {
		reply(w, st.RedditOverview(), nil)
	})
	mux.HandleFunc("GET /api/providers", func(w http.ResponseWriter, r *http.Request) {
		reply(w, DetectProviders(r.URL.Query().Get("refresh") == "1"), nil)
	})

	post := func(path string, h func(r *http.Request, body map[string]any) (any, error)) {
		mux.HandleFunc("POST "+path, func(w http.ResponseWriter, r *http.Request) {
			body, ok := decode(w, r)
			if !ok {
				return
			}
			out, err := h(r, body)
			reply(w, out, err)
		})
	}
	// postOnce : post pour une route qui appelle l'IA ou crée un contenu. Avec un
	// identifiant de demande, une demande répétée n'est traitée qu'une fois.
	postOnce := func(path string, h routeFunc) {
		mux.HandleFunc("POST "+path, func(w http.ResponseWriter, r *http.Request) {
			if body, ok := decode(w, r); ok {
				opt.requests.once(gate, w, r, body, h)
			}
		})
	}
	s := func(b map[string]any, k string) string { v, _ := b[k].(string); return strings.TrimSpace(v) }
	n := func(b map[string]any, k string, def int) int {
		if v, ok := b[k].(float64); ok {
			return int(v)
		}
		return def
	}
	bl := func(b map[string]any, k string) bool { v, _ := b[k].(bool); return v }

	// ---- IA
	providerOK := func(id string) error {
		for _, p := range providerCatalog {
			if p.ID == id {
				return nil
			}
		}
		return fmt.Errorf("fournisseur d'IA %q inconnu", id)
	}
	post("/api/ai/test", func(r *http.Request, b map[string]any) (any, error) {
		cfg := st.aiSettings()
		if p := s(b, "provider"); p != "" {
			if err := providerOK(p); err != nil {
				return nil, err
			}
			cfg.AIProvider, cfg.Model = p, s(b, "model")
		} else if _, ok := b["model"]; ok {
			cfg.Model = s(b, "model")
		}
		if err := validateModel(cfg.Model); err != nil {
			return nil, err
		}
		return TestAI(r.Context(), cfg), nil
	})
	post("/api/ai/select", func(r *http.Request, b map[string]any) (any, error) {
		p := s(b, "provider")
		if err := providerOK(p); err != nil {
			return nil, err
		}
		m := s(b, "model")
		return nil, st.store.Update(func(d *Data) error {
			if err := normalizeModel(&m, d.Settings.Model); err != nil {
				return err
			}
			d.Settings.AIProvider, d.Settings.Model = p, m
			if e := s(b, "effort"); e != "" {
				d.Settings.Effort = e
			}
			return nil
		})
	})

	// ---- connexion à X
	post("/api/x/agentx", func(r *http.Request, b map[string]any) (any, error) {
		return AgentxConnect(r.Context(), s(b, "name"), s(b, "authToken"), s(b, "ct0"))
	})
	post("/api/onboarding/complete", func(r *http.Request, b map[string]any) (any, error) {
		return nil, st.store.Update(func(d *Data) error { d.Settings.Onboarded = true; return nil })
	})

	// ---- rédaction et validation
	postOnce("/api/draft", func(r *http.Request, b map[string]any) (any, error) {
		return st.GenerateDrafts(r.Context(), s(b, "account"), s(b, "topic"), s(b, "item"), n(b, "n", 3), s(b, "type"))
	})
	postOnce("/api/reply", func(r *http.Request, b map[string]any) (any, error) {
		return st.DraftReply(r.Context(), s(b, "account"), s(b, "ref"), bl(b, "quote"))
	})
	postOnce("/api/reply-draft", func(r *http.Request, b map[string]any) (any, error) {
		// LinkedIn : brouillon de réponse ou de commentaire à partir du texte collé ; rien n'est envoyé
		return st.DraftLinkedInReply(r.Context(), s(b, "account"), s(b, "target"), s(b, "url"), bl(b, "comment"))
	})
	post("/api/posts/{id}/handled", func(r *http.Request, b map[string]any) (any, error) {
		return st.MarkHandled(r.PathValue("id"))
	})
	// ---- Reddit : brouillons seulement ; aucune route ne publie, ne vote, ne suit ni n'écrit
	postOnce("/api/reddit/draft", func(r *http.Request, b map[string]any) (any, error) {
		return st.DraftRedditReply(r.Context(), s(b, "account"), s(b, "item"))
	})
	postOnce("/api/reddit/add-url", func(r *http.Request, b map[string]any) (any, error) {
		return st.AddRedditThreadAndDraft(r.Context(), s(b, "account"), s(b, "url"), bl(b, "draft"))
	})
	post("/api/posts/{id}/reddit-published", func(r *http.Request, b map[string]any) (any, error) {
		return st.MarkRedditPublished(r.PathValue("id"), s(b, "url"))
	})
	rejectHTTPMediaPath := func(b map[string]any, key string) error {
		raw, ok := b[key]
		if !ok || raw == nil {
			return nil
		}
		if v, ok := raw.(string); !ok || v != "" {
			return errors.New("chemin de fichier serveur refusé via HTTP : déposez l'image avec /api/posts/{id}/media-file")
		}
		return nil
	}
	postOnce("/api/write", func(r *http.Request, b map[string]any) (any, error) {
		if err := rejectHTTPMediaPath(b, "media"); err != nil {
			return nil, err
		}
		return st.AddDraft(s(b, "account"), s(b, "text"), s(b, "replyTo"), s(b, "quoteOf"), "")
	})
	post("/api/posts/{id}/edit", func(r *http.Request, b map[string]any) (any, error) {
		o := EditOptions{Clear: bl(b, "clear")}
		if v, ok := b["version"].(float64); ok {
			n := int(v)
			o.ExpectedVersion = &n
		}
		return st.EditPostOpts(r.PathValue("id"), s(b, "text"), o)
	})
	post("/api/posts/{id}/restore", func(r *http.Request, b map[string]any) (any, error) {
		v, ok := b["index"].(float64)
		if !ok {
			return nil, errors.New("version à restaurer manquante")
		}
		return st.RestorePost(r.PathValue("id"), int(v))
	})
	post("/api/posts/{id}/media", func(r *http.Request, b map[string]any) (any, error) {
		id := r.PathValue("id")
		if err := rejectHTTPMediaPath(b, "path"); err != nil {
			return nil, err
		}
		if _, ok := b["path"]; ok || b["alt"] == nil {
			if _, err := st.SetMedia(id, ""); err != nil {
				return nil, err
			}
		}
		if _, ok := b["alt"]; ok {
			return st.SetMediaAlt(id, s(b, "alt"))
		}
		return st.store.Snapshot().Post(id), nil
	})
	// Image déposée depuis le navigateur : le corps de la requête EST l'image
	// (aucun nom ni chemin du client) ; le contenu est vérifié par le serveur.
	mux.HandleFunc("POST /api/posts/{id}/media-file", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-XGrowth") != "1" {
			http.Error(w, "en-tête X-XGrowth manquant", http.StatusForbidden)
			return
		}
		p, err := st.AttachMedia(r.PathValue("id"), http.MaxBytesReader(w, r.Body, mediaUploadCeiling+1))
		reply(w, p, err)
	})
	mux.HandleFunc("GET /api/posts/{id}/media-file", func(w http.ResponseWriter, r *http.Request) {
		path, ext, ok := st.MediaFileOf(r.PathValue("id"))
		if !ok {
			http.NotFound(w, r)
			return
		}
		etag := `"` + filepath.Base(path) + `"`
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Content-Security-Policy", "default-src 'none'; sandbox")
		// Le nom de la copie change avec l'image : il l'identifie. Le navigateur
		// garde l'image mais la redemande à chaque fois (no-cache) : 304 si elle
		// n'a pas changé, 401 après la déconnexion.
		w.Header().Set("Cache-Control", "private, no-cache")
		w.Header().Set("ETag", etag)
		for _, inm := range r.Header.Values("If-None-Match") {
			if etagMatch(inm, etag) {
				w.WriteHeader(http.StatusNotModified)
				return
			}
		}
		f, err := os.Open(path)
		if err != nil {
			w.Header().Del("ETag")
			http.NotFound(w, r)
			return
		}
		defer f.Close()
		w.Header().Set("Content-Type", map[string]string{".jpg": "image/jpeg", ".png": "image/png", ".gif": "image/gif"}[ext])
		http.ServeContent(w, r, "", time.Time{}, f)
	})
	// ---- LinkedIn : méthode (aides sur demande, aucune n'écrit seule) et contrôles
	post("/api/posts/{id}/tics", func(r *http.Request, b map[string]any) (any, error) {
		p, err := st.CheckTics(r.PathValue("id"))
		if err != nil {
			return nil, err
		}
		return map[string]any{"post": p, "tics": orEmpty(p.Tics), "needsAck": len(highTics(p.Tics)) > 0}, nil
	})
	post("/api/posts/{id}/line", func(r *http.Request, b map[string]any) (any, error) {
		return st.SetLine(r.PathValue("id"), s(b, "line"))
	})
	post("/api/posts/{id}/hooks", func(r *http.Request, b map[string]any) (any, error) {
		hooks, err := st.SuggestHooks(r.Context(), r.PathValue("id"))
		return map[string]any{"hooks": orEmpty(hooks)}, err
	})
	post("/api/posts/{id}/hooks/apply", func(r *http.Request, b map[string]any) (any, error) {
		return st.ApplyHook(r.PathValue("id"), s(b, "hook"))
	})
	post("/api/posts/{id}/humanize", func(r *http.Request, b map[string]any) (any, error) {
		return st.Humanize(r.Context(), r.PathValue("id"))
	})
	post("/api/posts/{id}/humanize/apply", func(r *http.Request, b map[string]any) (any, error) {
		return st.ApplyHumanized(r.PathValue("id"), s(b, "text"))
	})
	post("/api/posts/{id}/audit", func(r *http.Request, b map[string]any) (any, error) {
		return st.Audit(r.Context(), r.PathValue("id"))
	})
	postOnce("/api/accounts/{name}/plan-week", func(r *http.Request, b map[string]any) (any, error) {
		return st.PlanWeek(r.Context(), r.PathValue("name"))
	})
	postOnce("/api/posts/{id}/rewrite", func(r *http.Request, b map[string]any) (any, error) {
		if s(b, "feedback") == "" {
			return nil, errors.New("indiquez ce qu'il faut changer")
		}
		return st.RewritePost(r.Context(), r.PathValue("id"), s(b, "feedback"))
	})
	post("/api/posts/{id}/validate", func(r *http.Request, b map[string]any) (any, error) {
		var at *time.Time
		if v := s(b, "at"); v != "" {
			t, err := time.Parse(time.RFC3339, v)
			if err != nil {
				return nil, fmt.Errorf("date invalide : %w", err)
			}
			at = &t
		}
		// pas de registre ici : il annoncerait « planifié » pour un post déprogrammé depuis
		req, err := validationRequest(r, b)
		if err != nil {
			return nil, err
		}
		return st.ValidateWith(r.PathValue("id"), s(b, "by"), at, bl(b, "now"), ValidateOptions{AckTics: bl(b, "ackTics"), Request: req})
	})
	post("/api/posts/{id}/mark-published", func(r *http.Request, b map[string]any) (any, error) {
		return st.MarkPublished(r.PathValue("id"), s(b, "url"))
	})
	post("/api/posts/{id}/manual", func(r *http.Request, b map[string]any) (any, error) {
		return st.SendToManual(r.PathValue("id"))
	})
	post("/api/posts/{id}/reject", func(r *http.Request, b map[string]any) (any, error) {
		return st.Reject(r.PathValue("id"), s(b, "reason"))
	})
	post("/api/posts/{id}/schedule", func(r *http.Request, b map[string]any) (any, error) {
		return st.ScheduleDraft(r.PathValue("id"), s(b, "by"), s(b, "before"))
	})
	post("/api/posts/{id}/move", func(r *http.Request, b map[string]any) (any, error) {
		return st.MoveToDay(r.PathValue("id"), s(b, "day"))
	})
	post("/api/schedule/reorder", func(r *http.Request, b map[string]any) (any, error) {
		var ids []string
		if list, ok := b["ids"].([]any); ok {
			for _, x := range list {
				if v, ok := x.(string); ok {
					ids = append(ids, v)
				}
			}
		}
		return st.ReorderQueue(ids)
	})
	post("/api/posts/{id}/unschedule", func(r *http.Request, b map[string]any) (any, error) {
		return st.Unschedule(r.PathValue("id"))
	})

	// ---- veille
	post("/api/items/{id}/status", func(r *http.Request, b map[string]any) (any, error) {
		switch v := s(b, "status"); v {
		case ItemKept, ItemIgnored, ItemPending:
		default:
			return nil, fmt.Errorf("statut %q invalide", v)
		}
		return st.SetItemStatus(r.PathValue("id"), s(b, "status"))
	})
	post("/api/items", func(r *http.Request, b map[string]any) (any, error) {
		it, existing, err := st.addItem(r.Context(), s(b, "account"), s(b, "ref"))
		if err != nil {
			return nil, err
		}
		return struct {
			*Item
			Existing bool `json:"existing,omitempty"`
		}{it, existing}, nil
	})
	post("/api/watch/seen", func(r *http.Request, b map[string]any) (any, error) {
		now := time.Now().UTC()
		return map[string]any{"watchSeenAt": now}, st.store.Update(func(d *Data) error {
			d.Settings.WatchSeenAt = &now
			return nil
		})
	})
	post("/api/fetch", func(r *http.Request, b map[string]any) (any, error) {
		return orEmpty(st.PollWatch(r.Context(), s(b, "account"), true)), nil
	})
	post("/api/bookmarks", func(r *http.Request, b map[string]any) (any, error) {
		return st.ImportBookmarks(r.Context(), s(b, "account"), n(b, "n", 20))
	})
	postOnce("/api/triage", func(r *http.Request, b map[string]any) (any, error) {
		return st.TriagePending(r.Context(), s(b, "account"), false, bl(b, "draft")), nil
	})
	mux.HandleFunc("GET /api/control", func(w http.ResponseWriter, r *http.Request) {
		reply(w, st.ControlReport(st.store.Snapshot()), nil)
	})
	post("/api/accounts/{name}/pause", func(r *http.Request, b map[string]any) (any, error) {
		return st.SetPaused(r.PathValue("name"), bl(b, "paused"))
	})
	post("/api/posts/{id}/uncertain", func(r *http.Request, b map[string]any) (any, error) {
		return st.ResolveUncertain(r.PathValue("id"), s(b, "url"), bl(b, "notSent"))
	})
	post("/api/inbox/sync", func(r *http.Request, b map[string]any) (any, error) {
		return st.SyncInbox(r.Context(), s(b, "account"), true), nil
	})
	post("/api/inbox/{id}/status", func(r *http.Request, b map[string]any) (any, error) {
		return st.SetInboxStatus(r.PathValue("id"), s(b, "status"))
	})
	postOnce("/api/inbox/{id}/draft", func(r *http.Request, b map[string]any) (any, error) {
		return st.DraftInboxReply(r.Context(), r.PathValue("id"))
	})
	post("/api/accounts/{name}/inbox", func(r *http.Request, b map[string]any) (any, error) {
		return st.SetInboxSettings(r.PathValue("name"), InboxSettings{Enabled: bl(b, "enabled"), EveryMinutes: n(b, "everyMinutes", 0), DailyCap: n(b, "dailyCap", 0), WindowDays: n(b, "windowDays", 0)})
	})
	post("/api/publish-due", func(r *http.Request, b map[string]any) (any, error) {
		return st.PublishDue(r.Context()), nil
	})
	post("/api/metrics", func(r *http.Request, b map[string]any) (any, error) {
		n, missing, err := st.RefreshMetrics(r.Context(), 0)
		return map[string]any{"updated": n, "notFound": missing}, err
	})

	// ---- comptes et réglages
	post("/api/accounts", func(r *http.Request, b map[string]any) (any, error) {
		raw, _ := json.Marshal(b)
		var a Account
		if err := json.Unmarshal(raw, &a); err != nil {
			return nil, err
		}
		a.Watch = nil // la veille se gère par /api/watch
		return &a, st.SaveAccount(&a)
	})
	post("/api/accounts/{name}/check", func(r *http.Request, b map[string]any) (any, error) {
		return st.CheckAccount(r.Context(), r.PathValue("name"))
	})
	post("/api/accounts/{name}/remove", func(r *http.Request, b map[string]any) (any, error) {
		name := r.PathValue("name")
		return nil, st.store.Update(func(d *Data) error { return d.RemoveAccount(name) })
	})
	postOnce("/api/watch", func(r *http.Request, b map[string]any) (any, error) {
		t, err := st.AddWatch(s(b, "account"), s(b, "kind"), s(b, "value"), n(b, "every", 60))
		if err != nil {
			return nil, err
		}
		return creation{t, func() bool { return st.store.Snapshot().hasWatch(t.ID) }}, nil
	})
	post("/api/accounts/{name}/sources", func(r *http.Request, b map[string]any) (any, error) {
		raw, _ := json.Marshal(b["sources"])
		var src SourceSettings
		if err := json.Unmarshal(raw, &src); err != nil {
			return nil, err
		}
		var primary []string
		if list, ok := b["primary"].([]any); ok {
			primary = []string{}
			for _, x := range list {
				if v, ok := x.(string); ok {
					primary = append(primary, v)
				}
			}
		}
		return st.SaveSources(r.PathValue("name"), src, primary)
	})
	post("/api/sources/poll", func(r *http.Request, b map[string]any) (any, error) {
		return st.PollSources(r.Context(), s(b, "account"), true), nil
	})
	postOnce("/api/news/draft", func(r *http.Request, b map[string]any) (any, error) {
		return st.DraftNews(r.Context()), nil
	})
	post("/api/watch/{id}/remove", func(r *http.Request, b map[string]any) (any, error) {
		return nil, st.RemoveWatch(r.PathValue("id"))
	})
	post("/api/settings", func(r *http.Request, b map[string]any) (any, error) {
		var out Settings
		err := st.store.Update(func(d *Data) error {
			cur := d.Settings
			// une liste envoyée remplace l'ancienne (json fusionnerait ses éléments)
			for k, f := range map[string]func(){"rules": func() { cur.Rules = nil }, "postTypes": func() { cur.PostTypes = nil },
				"competitors": func() { cur.Competitors = nil }, "bannedPhrases": func() { cur.BannedPhrases = nil }} {
				if _, ok := b[k]; ok {
					f()
				}
			}
			raw, _ := json.Marshal(b)
			// les dates tenues par le serveur sont des pointeurs partagés avec
			// d.Settings : sans cette remise à zéro, Unmarshal écrirait la date
			// envoyée dans la valeur enregistrée elle-même
			// (même piège pour la table PerfState : Unmarshal remplirait la
			// table enregistrée elle-même)
			cur.LastSynthesisAt, cur.LastPerfAnalysisAt, cur.PerfState = nil, nil, nil
			// fusion : seuls les champs envoyés changent
			if err := json.Unmarshal(raw, &cur); err != nil {
				return err
			}
			cur.Onboarded, cur.LastSynthesisAt = d.Settings.Onboarded, d.Settings.LastSynthesisAt
			cur.LastPerfAnalysisAt, cur.PerfState = d.Settings.LastPerfAnalysisAt, d.Settings.PerfState
			if err := normalizeModel(&cur.Model, d.Settings.Model); err != nil {
				return err
			}
			if err := NormalizeSettings(&cur); err != nil {
				return err
			}
			d.Settings, out = cur, cur
			return nil
		})
		return out, err
	})
	postOnce("/api/learnings", func(r *http.Request, b map[string]any) (any, error) {
		if s(b, "text") == "" {
			return nil, errors.New("leçon vide")
		}
		l := Learning{ID: newID("l"), Account: s(b, "account"), Text: s(b, "text"), Source: FeedbackManual, CreatedAt: time.Now().UTC()}
		if err := st.store.Update(func(d *Data) error { d.Learnings = append(d.Learnings, l); return nil }); err != nil {
			return nil, err
		}
		return creation{l, func() bool { return st.store.Snapshot().hasLearning(l.ID) }}, nil
	})
	// ---- campagnes de réponses
	postOnce("/api/campaigns", func(r *http.Request, b map[string]any) (any, error) {
		raw, _ := json.Marshal(b)
		var c Campaign
		if err := json.Unmarshal(raw, &c); err != nil {
			return nil, err
		}
		saved, err := st.SaveCampaign(&c)
		if err != nil {
			return nil, err
		}
		// Création ou modification : le résultat ne vaut que si la campagne est
		// restée telle quelle. A, puis B, puis A de nouveau : A est réenregistrée.
		id, left := saved.ID, saved.userFields()
		return creation{saved, func() bool {
			now := st.store.Snapshot().Campaign(id)
			return now != nil && now.userFields() == left
		}}, nil
	})
	post("/api/campaigns/{id}/remove", func(r *http.Request, b map[string]any) (any, error) {
		return nil, st.RemoveCampaign(r.PathValue("id"))
	})
	postOnce("/api/campaigns/{id}/run", func(r *http.Request, b map[string]any) (any, error) {
		res := st.RunCampaign(r.Context(), r.PathValue("id"), true)
		if res.Error != "" && res.Searches == 0 && res.Found == 0 && res.Qualified == 0 {
			return nil, errors.New(res.Error)
		}
		return res, nil
	})

	// ---- règles apprises (synthèse des retours)
	postOnce("/api/rules/synthesize", func(r *http.Request, b map[string]any) (any, error) {
		return st.Synthesize(r.Context(), s(b, "account"))
	})
	// ---- règles apprises (analyse des performances)
	postOnce("/api/rules/analyze", func(r *http.Request, b map[string]any) (any, error) {
		return st.AnalyzePerformance(r.Context(), s(b, "account"))
	})
	post("/api/rules/merge", func(r *http.Request, b map[string]any) (any, error) {
		var ids []string
		if list, ok := b["ids"].([]any); ok {
			for _, x := range list {
				if v, ok := x.(string); ok {
					ids = append(ids, v)
				}
			}
		}
		return st.MergeRules(ids, s(b, "text"))
	})
	post("/api/rules/{id}/review", func(r *http.Request, b map[string]any) (any, error) {
		return st.SetRuleReview(r.PathValue("id"), n(b, "days", 0))
	})
	post("/api/rules/{id}/{decision}", func(r *http.Request, b map[string]any) (any, error) {
		return st.DecideRule(r.PathValue("id"), r.PathValue("decision"), s(b, "text"))
	})
	post("/api/learnings/{id}", func(r *http.Request, b map[string]any) (any, error) {
		var cat *string
		var ign *bool
		if v, ok := b["category"].(string); ok {
			cat = &v
		}
		if v, ok := b["ignored"].(bool); ok {
			ign = &v
		}
		return st.UpdateLearning(r.PathValue("id"), cat, ign)
	})

	// ---- banque d'idées
	postOnce("/api/ideas/suggest", func(r *http.Request, b map[string]any) (any, error) {
		return st.SuggestIdeas(r.Context(), s(b, "account"))
	})
	postOnce("/api/ideas/{id}/draft", func(r *http.Request, b map[string]any) (any, error) {
		return st.DraftIdea(r.Context(), r.PathValue("id"))
	})
	post("/api/ideas/{id}/{action}", func(r *http.Request, b map[string]any) (any, error) {
		return st.DecideIdea(r.PathValue("id"), r.PathValue("action"))
	})
	post("/api/learnings/{id}/remove", func(r *http.Request, b map[string]any) (any, error) {
		id := r.PathValue("id")
		return nil, st.store.Update(func(d *Data) error {
			for i, l := range d.Learnings {
				if l.ID == id {
					d.Learnings = append(d.Learnings[:i], d.Learnings[i+1:]...)
					return nil
				}
			}
			return errors.New("leçon inconnue")
		})
	})

	return securityHeaders(hostGuard(opt.Hosts, gate.wrap(gzipGET(mux))))
}

// securityHeaders applique les en-têtes de sécurité de base à toutes les
// réponses HTTP ; les gestionnaires spécialisés (aperçu média, callback
// LinkedIn) peuvent ensuite surcharger un en-tête donné.
func securityHeaders(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Security-Policy", "default-src 'self'; script-src 'self'; style-src 'self'; img-src 'self' data:; connect-src 'self'; frame-ancestors 'none'; base-uri 'none'; form-action 'self'; object-src 'none'")
		w.Header().Set("Permissions-Policy", "camera=(), microphone=(), geolocation=()")
		if isHTTPS(r) {
			w.Header().Set("Strict-Transport-Security", "max-age=31536000")
		}
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "same-origin")
		h.ServeHTTP(w, r)
	})
}

// hostGuard n'accepte que localhost et les noms d'hôte déclarés (--host).
func hostGuard(hosts []string, h http.Handler) http.Handler {
	allowed := map[string]bool{"localhost": true, "127.0.0.1": true, "::1": true}
	for _, x := range hosts {
		allowed[strings.ToLower(strings.TrimSpace(x))] = true
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		host := r.Host
		if hh, _, err := net.SplitHostPort(host); err == nil {
			host = hh
		}
		if !allowed[strings.ToLower(host)] && !allowed["*"] {
			http.Error(w, "nom d'hôte non autorisé (ajoutez --host "+host+")", http.StatusForbidden)
			return
		}
		h.ServeHTTP(w, r)
	})
}

func reply(w http.ResponseWriter, data any, err error) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	code, e := newEnvelope(data, err)
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(e)
}

func newEnvelope(data any, err error) (int, envelope) {
	if err != nil {
		return http.StatusBadRequest, envelope{SchemaVersion: "1", Error: &apiError{Code: "error", Message: err.Error()}}
	}
	return http.StatusOK, envelope{OK: true, SchemaVersion: "1", Data: data}
}

var agentxNameRe = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_-]{0,39}$`)

// AgentxConnect enregistre une session X dans agentx (cookies passés par
// l'environnement, jamais en argument) puis renvoie le compte connecté.
func AgentxConnect(ctx context.Context, name, authToken, ct0 string) (*Profile, error) {
	if !agentxNameRe.MatchString(name) {
		return nil, errors.New("nom de session invalide (lettres, chiffres, - et _, commence par une lettre ou un chiffre)")
	}
	if len(authToken) < 20 || len(ct0) < 20 || strings.ContainsAny(authToken+ct0, " \n\t;") {
		return nil, errors.New("auth_token ou ct0 invalide : copiez la valeur exacte des cookies x.com")
	}
	be := &agentxBackend{bin: agentxBin()}
	env := []string{"TWITTER_AUTH_TOKEN=" + authToken, "TWITTER_CT0=" + ct0}
	if err := be.runEnv(ctx, nil, env, "account", "add", "--name", name); err != nil {
		return nil, err
	}
	be.account = name
	p, err := be.Me(ctx)
	if err != nil {
		return nil, fmt.Errorf("session enregistrée mais X la refuse : %w", err)
	}
	return p, nil
}

func (d *Data) hasWatch(id string) bool {
	for _, a := range d.Accounts {
		for _, t := range a.Watch {
			if t.ID == id {
				return true
			}
		}
	}
	return false
}

func (d *Data) hasLearning(id string) bool {
	return slices.ContainsFunc(d.Learnings, func(l Learning) bool { return l.ID == id })
}

// userFields est la campagne sans ce que le studio tient lui-même (dates de
// passage, compteurs) : deux valeurs égales, mêmes réglages de l'utilisateur.
func (c Campaign) userFields() string {
	c.CreatedAt, c.LastRunAt, c.SearchDay, c.SearchesDone = time.Time{}, time.Time{}, "", 0
	c.LastRunError, c.LastRunSearched = "", 0
	b, _ := json.Marshal(c) // champs simples : toujours encodable
	return string(b)
}

// orEmpty remplace une liste nil par une liste vide (sérialisée en [] et non null).
func orEmpty[T any](s []T) []T {
	if s == nil {
		return []T{}
	}
	return s
}

func mediaLimitsByAccount(d *Data) map[string]MediaLimits {
	out := map[string]MediaLimits{}
	for i := range d.Accounts {
		out[d.Accounts[i].Name] = mediaLimitsFor(d.Accounts[i])
	}
	return out
}

// gzipWriters garde les compresseurs d'une réponse à l'autre : chacun tient près
// de 1 Mo de tables, inutiles à refaire à chaque demande.
var gzipWriters = sync.Pool{New: func() any { return gzip.NewWriter(io.Discard) }}

// gzipGET compresse en gzip les réponses JSON de l'API et les fichiers du studio
// (JS, CSS, SVG, HTML) quand le client l'accepte. Sont laissés intacts : tout ce
// qui n'est pas un GET, les requêtes Range, les réponses qui ne sont pas des 200,
// les images et toute réponse déjà encodée. HEAD annonce le même Vary que GET.
func gzipGET(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			next.ServeHTTP(w, r)
			return
		}
		w.Header().Add("Vary", "Accept-Encoding")
		if r.Method != http.MethodGet || r.Header.Get("Range") != "" || !acceptsGzip(r.Header.Get("Accept-Encoding")) {
			next.ServeHTTP(w, r)
			return
		}
		gw := &gzipWriter{ResponseWriter: w}
		defer gw.close()
		next.ServeHTTP(gw, r)
	})
}

// acceptsGzip lit Accept-Encoding : gzip présent avec un q non nul.
func acceptsGzip(h string) bool {
	for _, part := range strings.Split(h, ",") {
		name, params, _ := strings.Cut(strings.TrimSpace(part), ";")
		if !strings.EqualFold(strings.TrimSpace(name), "gzip") {
			continue
		}
		params = strings.ReplaceAll(strings.ToLower(params), " ", "")
		if q, ok := strings.CutPrefix(params, "q="); ok {
			if v, err := strconv.ParseFloat(q, 64); err == nil && v <= 0 {
				return false
			}
		}
		return true
	}
	return false
}

func compressibleType(ct string) bool {
	ct = strings.ToLower(ct)
	for _, t := range []string{"application/json", "javascript", "text/css", "image/svg+xml", "text/html"} {
		if strings.Contains(ct, t) {
			return true
		}
	}
	return false
}

type gzipWriter struct {
	http.ResponseWriter
	zw      *gzip.Writer
	decided bool
}

func (g *gzipWriter) WriteHeader(code int) {
	if !g.decided {
		g.decided = true
		h := g.Header()
		if code == http.StatusOK && h.Get("Content-Encoding") == "" && compressibleType(h.Get("Content-Type")) {
			h.Set("Content-Encoding", "gzip")
			h.Del("Content-Length")
			g.zw = gzipWriters.Get().(*gzip.Writer)
			g.zw.Reset(g.ResponseWriter)
		}
	}
	g.ResponseWriter.WriteHeader(code)
}

func (g *gzipWriter) Write(b []byte) (int, error) {
	if !g.decided {
		if g.Header().Get("Content-Type") == "" {
			g.Header().Set("Content-Type", http.DetectContentType(b))
		}
		g.WriteHeader(http.StatusOK)
	}
	if g.zw != nil {
		return g.zw.Write(b)
	}
	return g.ResponseWriter.Write(b)
}

// ReadFrom évite que io.Copy contourne Write et envoie les octets bruts.
func (g *gzipWriter) ReadFrom(r io.Reader) (int64, error) {
	return io.Copy(struct{ io.Writer }{g}, r)
}

func (g *gzipWriter) Flush() {
	if g.zw != nil {
		_ = g.zw.Flush()
	}
	if f, ok := g.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

func (g *gzipWriter) Unwrap() http.ResponseWriter { return g.ResponseWriter }

func (g *gzipWriter) close() {
	if g.zw != nil {
		_ = g.zw.Close()
		g.zw.Reset(io.Discard) // ne retient ni la réponse ni une erreur d'envoi
		gzipWriters.Put(g.zw)
		g.zw = nil
	}
}

// etagMatch indique si un en-tête If-None-Match correspond à etag selon la
// comparaison faible RFC 9110 (étiquette exacte, W/, liste séparée par des
// virgules ou *).
func etagMatch(inm, etag string) bool {
	buf := inm
	for {
		buf = textproto.TrimString(buf)
		if len(buf) == 0 {
			return false
		}
		if buf[0] == ',' {
			buf = buf[1:]
			continue
		}
		if buf[0] == '*' {
			rest := textproto.TrimString(buf[1:])
			if rest == "" || rest[0] == ',' {
				return true
			}
			return false
		}
		tag, remain := scanETag(buf)
		if tag == "" {
			return false
		}
		if strings.TrimPrefix(tag, "W/") == strings.TrimPrefix(etag, "W/") {
			return true
		}
		remain = textproto.TrimString(remain)
		if remain != "" && remain[0] != ',' {
			return false
		}
		buf = remain
	}
}

func scanETag(s string) (etag, remain string) {
	s = textproto.TrimString(s)
	start := 0
	if strings.HasPrefix(s, "W/") {
		start = 2
	}
	if len(s)-start < 2 || s[start] != '"' {
		return "", ""
	}
	for i := start + 1; i < len(s); i++ {
		c := s[i]
		switch {
		case c == 0x21 || (c >= 0x23 && c <= 0x7E) || c >= 0x80:
		case c == '"':
			return s[:i+1], s[i+1:]
		default:
			return "", ""
		}
	}
	return "", ""
}
