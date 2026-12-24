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
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"
)

//go:embed web
var webFS embed.FS

type ServeOptions struct {
	Addr   string
	Hosts  []string // noms d'hôte autorisés en plus de localhost
	NoAuth bool
}

func serve(ctx context.Context, st *Studio, opt ServeOptions) error {
	srv := &http.Server{Addr: opt.Addr, Handler: buildHandler(st, opt), ReadHeaderTimeout: 10 * time.Second}
	ln, err := net.Listen("tcp", opt.Addr)
	if err != nil {
		return err
	}
	fmt.Fprintf(os.Stderr, "xgrowth %s : studio sur http://%s\n", version, ln.Addr())
	go func() { <-ctx.Done(); _ = srv.Close() }()
	if err := srv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

func buildHandler(st *Studio, opt ServeOptions) http.Handler {
	gate := &authGate{store: st.store, disable: opt.NoAuth}
	mux := http.NewServeMux()

	static, _ := fs.Sub(webFS, "web")
	files := http.FileServerFS(static)
	mux.Handle("GET /", gzipStatic(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/" || !strings.Contains(r.URL.Path, ".") {
			b, _ := fs.ReadFile(static, "index.html")
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.Header().Set("Cache-Control", "no-cache")
			_, _ = w.Write(b)
			return
		}
		w.Header().Set("Cache-Control", "no-cache")
		files.ServeHTTP(w, r)
	})))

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
		d, rev := st.store.ReadOnly()
		now := st.now()
		day := now.UTC().Format("2006-01-02")
		q := r.URL.Query()
		slim := q.Get("slim") == "1"
		view := normalizeStateView(q.Get("view"))
		etag := makeStateETag(rev, slim, view, day)
		w.Header().Set("ETag", etag)
		w.Header().Set("Cache-Control", "no-cache")
		if etagMatches(r.Header.Get("If-None-Match"), etag) {
			w.WriteHeader(http.StatusNotModified)
			return
		}

		items := d.Items
		if len(items) > 300 {
			items = items[len(items)-300:]
		}
		ai := d.Settings
		if ai.AIProvider == "" {
			ai.AIProvider = DefaultProvider()
		}

		if !slim {
			logs := d.Log
			if len(logs) > 80 {
				logs = logs[len(logs)-80:]
			}
			// Les listes vides partent en [] et jamais en null : l'interface les
			// parcourt sans test (un studio sans aucun post plantait à l'affichage).
			reply(w, map[string]any{
				"accounts": orEmpty(d.Accounts), "posts": orEmpty(d.Posts), "items": orEmpty(items), "settings": d.Settings,
				"learnings": orEmpty(d.Learnings), "rules": orEmpty(sortedRules(d.RuleProposals)), "rulesReview": st.stateCache.getRulesReview(d, rev, day, now), "typeMix": st.stateCache.getTypeMix(d, rev, day, now), "perf": st.stateCache.getPerf(d, rev, day, now), "ideas": orEmpty(d.Ideas),
				"aiStopped":          d.aiStopped(st.sourceStatesSnapshot(), now),
				"feedbackCategories": FeedbackCategories, "mediaLimits": mediaLimitsByAccount(d),
				"campaigns": orEmpty(d.Campaigns), "candidates": orEmpty(sortedCandidates(d.Candidates, 300)), "campaignStats": st.stateCache.getCampaignStats(d, rev, day, now),
				"commentsDefault": DefaultCommentsPrompt,
				"defaults":        map[string]any{"prompts": DefaultPrompts, "postTypes": DefaultPostTypes, "linkedin": map[string]any{"maxChars": linkedinMaxChars, "lines": linkedinLines}},
				"linkedin":        map[string]any{"configured": st.liCfg().configured(), "accounts": st.linkedinStates(d)},
				"control":         st.ControlReport(d),
				"inbox":           orEmpty(inboxView(d, 300)), "inboxState": st.stateCache.getInboxState(d, rev, day, now),
				"log": orEmpty(logs), "calendar": orEmpty(st.stateCache.getCalendar(d, rev, day, now)),
				"ai": map[string]string{"provider": ai.AIProvider, "model": ai.Model}, "version": version,
			}, nil)
			return
		}

		payload := map[string]any{
			"accounts":    orEmpty(d.Accounts),
			"posts":       orEmpty(slimPosts(d.Posts, view, now)),
			"items":       orEmpty(items),
			"settings":    d.Settings,
			"mediaLimits": mediaLimitsByAccount(d),
			"campaigns":   orEmpty(d.Campaigns),
			"linkedin":    map[string]any{"configured": st.liCfg().configured(), "accounts": st.linkedinStates(d)},
			"control":     st.ControlReport(d),
			"inbox":       orEmpty(inboxView(d, 300)),
			"ai":          map[string]string{"provider": ai.AIProvider, "model": ai.Model},
		}
		switch view {
		case "":
			logs := d.Log
			if len(logs) > 80 {
				logs = logs[len(logs)-80:]
			}
			payload["learnings"] = orEmpty(d.Learnings)
			payload["rules"] = orEmpty(sortedRules(d.RuleProposals))
			payload["rulesReview"] = st.stateCache.getRulesReview(d, rev, day, now)
			payload["typeMix"] = st.stateCache.getTypeMix(d, rev, day, now)
			payload["ideas"] = orEmpty(d.Ideas)
			payload["aiStopped"] = d.aiStopped(st.sourceStatesSnapshot(), now)
			payload["candidates"] = orEmpty(sortedCandidates(d.Candidates, 300))
			payload["campaignStats"] = st.stateCache.getCampaignStats(d, rev, day, now)
			payload["inboxState"] = st.stateCache.getInboxState(d, rev, day, now)
			payload["log"] = orEmpty(logs)
		case "home":
			payload["typeMix"] = st.stateCache.getTypeMix(d, rev, day, now)
		case "compose":
			payload["typeMix"] = st.stateCache.getTypeMix(d, rev, day, now)
			payload["ideas"] = orEmpty(d.Ideas)
		case "watch", "reddit":
			payload["aiStopped"] = d.aiStopped(st.sourceStatesSnapshot(), now)
		case "comments":
			payload["candidates"] = orEmpty(sortedCandidates(d.Candidates, 300))
			payload["campaignStats"] = st.stateCache.getCampaignStats(d, rev, day, now)
		case "inbox":
			payload["inboxState"] = st.stateCache.getInboxState(d, rev, day, now)
		case "settings":
			logs := d.Log
			if len(logs) > 80 {
				logs = logs[len(logs)-80:]
			}
			payload["learnings"] = orEmpty(d.Learnings)
			payload["rules"] = orEmpty(sortedRules(d.RuleProposals))
			payload["rulesReview"] = st.stateCache.getRulesReview(d, rev, day, now)
			payload["typeMix"] = st.stateCache.getTypeMix(d, rev, day, now)
			payload["aiStopped"] = d.aiStopped(st.sourceStatesSnapshot(), now)
			payload["log"] = orEmpty(logs)
		}
		reply(w, payload, nil)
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
	post("/api/draft", func(r *http.Request, b map[string]any) (any, error) {
		return st.GenerateDrafts(r.Context(), s(b, "account"), s(b, "topic"), s(b, "item"), n(b, "n", 3), s(b, "type"))
	})
	post("/api/reply", func(r *http.Request, b map[string]any) (any, error) {
		return st.DraftReply(r.Context(), s(b, "account"), s(b, "ref"), bl(b, "quote"))
	})
	post("/api/reply-draft", func(r *http.Request, b map[string]any) (any, error) {
		// LinkedIn : brouillon de réponse ou de commentaire à partir du texte collé ; rien n'est envoyé
		return st.DraftLinkedInReply(r.Context(), s(b, "account"), s(b, "target"), s(b, "url"), bl(b, "comment"))
	})
	post("/api/posts/{id}/handled", func(r *http.Request, b map[string]any) (any, error) {
		return st.MarkHandled(r.PathValue("id"))
	})
	// ---- Reddit : brouillons seulement ; aucune route ne publie, ne vote, ne suit ni n'écrit
	post("/api/reddit/draft", func(r *http.Request, b map[string]any) (any, error) {
		return st.DraftRedditReply(r.Context(), s(b, "account"), s(b, "item"))
	})
	post("/api/reddit/add-url", func(r *http.Request, b map[string]any) (any, error) {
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
	post("/api/write", func(r *http.Request, b map[string]any) (any, error) {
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
		f, err := os.Open(path)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		defer f.Close()
		w.Header().Set("Content-Type", map[string]string{".jpg": "image/jpeg", ".png": "image/png", ".gif": "image/gif"}[ext])
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Content-Security-Policy", "default-src 'none'; sandbox")
		w.Header().Set("Cache-Control", "private, no-cache")
		_, _ = io.Copy(w, f)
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
	post("/api/accounts/{name}/plan-week", func(r *http.Request, b map[string]any) (any, error) {
		return st.PlanWeek(r.Context(), r.PathValue("name"))
	})
	post("/api/posts/{id}/rewrite", func(r *http.Request, b map[string]any) (any, error) {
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
		return st.ValidateWith(r.PathValue("id"), s(b, "by"), at, bl(b, "now"), ValidateOptions{AckTics: bl(b, "ackTics")})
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
		return st.AddItem(r.Context(), s(b, "account"), s(b, "ref"))
	})
	post("/api/watch/seen", func(r *http.Request, b map[string]any) (any, error) {
		now := time.Now().UTC()
		return map[string]any{"watchSeenAt": now}, st.store.Update(func(d *Data) error {
			d.Settings.WatchSeenAt = &now
			return nil
		})
	})
	post("/api/fetch", func(r *http.Request, b map[string]any) (any, error) {
		return st.PollWatch(r.Context(), s(b, "account"), true), nil
	})
	post("/api/bookmarks", func(r *http.Request, b map[string]any) (any, error) {
		return st.ImportBookmarks(r.Context(), s(b, "account"), n(b, "n", 20))
	})
	post("/api/triage", func(r *http.Request, b map[string]any) (any, error) {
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
	post("/api/inbox/{id}/draft", func(r *http.Request, b map[string]any) (any, error) {
		return st.DraftInboxReply(r.Context(), r.PathValue("id"))
	})
	post("/api/accounts/{name}/inbox", func(r *http.Request, b map[string]any) (any, error) {
		return st.SetInboxSettings(r.PathValue("name"), InboxSettings{Enabled: bl(b, "enabled"), EveryMinutes: n(b, "everyMinutes", 0), DailyCap: n(b, "dailyCap", 0), WindowDays: n(b, "windowDays", 0)})
	})
	post("/api/publish-due", func(r *http.Request, b map[string]any) (any, error) {
		return st.PublishDue(r.Context()), nil
	})
	post("/api/metrics", func(r *http.Request, b map[string]any) (any, error) {
		n, err := st.RefreshMetrics(r.Context(), 0)
		return map[string]any{"updated": n}, err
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
	post("/api/watch", func(r *http.Request, b map[string]any) (any, error) {
		return st.AddWatch(s(b, "account"), s(b, "kind"), s(b, "value"), n(b, "every", 60))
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
	post("/api/news/draft", func(r *http.Request, b map[string]any) (any, error) {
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
	post("/api/learnings", func(r *http.Request, b map[string]any) (any, error) {
		if s(b, "text") == "" {
			return nil, errors.New("leçon vide")
		}
		l := Learning{ID: newID("l"), Account: s(b, "account"), Text: s(b, "text"), Source: FeedbackManual, CreatedAt: time.Now().UTC()}
		return l, st.store.Update(func(d *Data) error { d.Learnings = append(d.Learnings, l); return nil })
	})
	// ---- campagnes de réponses
	post("/api/campaigns", func(r *http.Request, b map[string]any) (any, error) {
		raw, _ := json.Marshal(b)
		var c Campaign
		if err := json.Unmarshal(raw, &c); err != nil {
			return nil, err
		}
		return st.SaveCampaign(&c)
	})
	post("/api/campaigns/{id}/remove", func(r *http.Request, b map[string]any) (any, error) {
		return nil, st.RemoveCampaign(r.PathValue("id"))
	})
	post("/api/campaigns/{id}/run", func(r *http.Request, b map[string]any) (any, error) {
		res := st.RunCampaign(r.Context(), r.PathValue("id"), true)
		if res.Error != "" && res.Searches == 0 && res.Found == 0 && res.Qualified == 0 {
			return nil, errors.New(res.Error)
		}
		return res, nil
	})

	// ---- règles apprises (synthèse des retours)
	post("/api/rules/synthesize", func(r *http.Request, b map[string]any) (any, error) {
		return st.Synthesize(r.Context(), s(b, "account"))
	})
	// ---- règles apprises (analyse des performances)
	post("/api/rules/analyze", func(r *http.Request, b map[string]any) (any, error) {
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
	post("/api/ideas/suggest", func(r *http.Request, b map[string]any) (any, error) {
		return st.SuggestIdeas(r.Context(), s(b, "account"))
	})
	post("/api/ideas/{id}/{action}", func(r *http.Request, b map[string]any) (any, error) {
		if a := r.PathValue("action"); a == "draft" {
			return st.DraftIdea(r.Context(), r.PathValue("id"))
		} else {
			return st.DecideIdea(r.PathValue("id"), a)
		}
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

	return securityHeaders(hostGuard(opt.Hosts, gate.wrap(mux)))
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
	e := envelope{OK: err == nil, SchemaVersion: "1", Data: data}
	if err != nil {
		w.WriteHeader(http.StatusBadRequest)
		e.Error = &apiError{Code: "error", Message: err.Error()}
		e.Data = nil
	}
	_ = json.NewEncoder(w).Encode(e)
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

// gzipStatic compresse en gzip les fichiers statiques du studio (JS, CSS, SVG,
// HTML) quand le client l'accepte. Sont laissés intacts : les requêtes HEAD et
// Range, les réponses qui ne sont pas des 200, les types non textuels et toute
// réponse déjà encodée. Les routes /api ne passent pas par ici.
func gzipStatic(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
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
	for _, t := range []string{"javascript", "text/css", "image/svg+xml", "text/html"} {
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
			g.zw = gzip.NewWriter(g.ResponseWriter)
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
	}
}

func normalizeStateView(v string) string {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "home", "queue", "compose", "calendar", "watch", "published", "settings", "comments", "inbox", "replies", "reddit", "control":
		return strings.ToLower(strings.TrimSpace(v))
	default:
		return ""
	}
}

func makeStateETag(rev uint64, slim bool, view, day string) string {
	mode := "full"
	if slim {
		mode = "slim"
	}
	if view == "" {
		view = "all"
	}
	return fmt.Sprintf(`"r%d-%s-%s-%s"`, rev, mode, view, day)
}

func etagMatches(ifNoneMatch, etag string) bool {
	if ifNoneMatch == "" {
		return false
	}
	if strings.TrimSpace(ifNoneMatch) == "*" {
		return true
	}
	for _, part := range strings.Split(ifNoneMatch, ",") {
		p := strings.TrimSpace(part)
		p = strings.TrimPrefix(p, "W/")
		if p == etag {
			return true
		}
	}
	return false
}

func isActivePostStatus(status string) bool {
	switch status {
	case StatusDraft, StatusFailed, StatusScheduled, StatusValidated, StatusPublishing, StatusUncertain, StatusManual:
		return true
	default:
		return false
	}
}

// slimPosts renvoie toujours tous les posts actifs (non publiés), plus un
// historique borné de posts terminaux selon la vue demandée.
func slimPosts(posts []*Post, view string, now time.Time) []*Post {
	if len(posts) == 0 {
		return nil
	}
	const maxHistory = 200
	var history []*Post
	var active []*Post

	var cutoff time.Time
	needHistory := false
	switch view {
	case "home":
		needHistory = true
		cutoff = now.Add(-35 * 24 * time.Hour)
	case "calendar":
		needHistory = true
		cutoff = now.Add(-90 * 24 * time.Hour)
	case "published", "comments", "replies", "reddit", "inbox", "":
		needHistory = true
	}

	for _, p := range posts {
		if isActivePostStatus(p.Status) {
			active = append(active, p)
			continue
		}
		if !needHistory {
			continue
		}
		switch view {
		case "home", "calendar":
			if p.Status == StatusPublished && p.PublishedAt != nil && !p.PublishedAt.Before(cutoff) {
				history = append(history, p)
			}
		case "published", "inbox", "":
			if p.Status == StatusPublished {
				history = append(history, p)
			}
		case "comments":
			if p.CampaignID != "" && (p.Status == StatusPublished || p.Status == StatusRejected) {
				history = append(history, p)
			}
		case "replies":
			if p.Kind != "reddit_reply" && (p.Status == StatusHandled || p.Status == StatusRejected) {
				history = append(history, p)
			}
		case "reddit":
			if p.Kind == "reddit_reply" && (p.Status == StatusHandled || p.Status == StatusRejected) {
				history = append(history, p)
			}
		}
	}

	if len(history) > maxHistory {
		history = history[len(history)-maxHistory:]
	}
	if len(history) == 0 {
		return active
	}
	out := make([]*Post, 0, len(active)+len(history))
	out = append(out, history...)
	out = append(out, active...)
	return out
}
