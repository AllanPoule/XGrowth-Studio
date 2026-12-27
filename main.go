// xgrowth : studio de croissance pour X piloté par l'IA.
//
// Comme agentx, chaque commande imprime UNE enveloppe JSON :
//
//	{"ok":true,"schema_version":"1","data":...}
//	{"ok":false,"schema_version":"1","error":{"code":"...","message":"..."}}
//
// ce qui permet à n'importe quel agent de piloter le studio. La publication
// reste soumise à une validation humaine signée (`validate --by`).
package main

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/signal"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// Une version par pull request fusionnée (voir CHANGELOG.md).
const version = "0.10"

var pretty bool

// Sortie et fin des commandes : les tests les remplacent pour lire l'enveloppe
// sans quitter le processus.
var (
	stdout io.Writer = os.Stdout
	exit             = os.Exit
)

type envelope struct {
	OK            bool      `json:"ok"`
	SchemaVersion string    `json:"schema_version"`
	Data          any       `json:"data,omitempty"`
	Error         *apiError `json:"error,omitempty"`
}

type apiError struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

func emit(data any) {
	writeEnvelope(envelope{OK: true, SchemaVersion: "1", Data: data})
	exit(0)
}

func fail(code string, err error) {
	writeEnvelope(envelope{OK: false, SchemaVersion: "1", Error: &apiError{Code: code, Message: err.Error()}})
	exit(1)
}

func writeEnvelope(e envelope) {
	enc := json.NewEncoder(stdout)
	enc.SetEscapeHTML(false)
	if pretty {
		enc.SetIndent("", "  ")
	}
	_ = enc.Encode(e)
}

// ---------------------------------------------------------------- analyse des arguments

var boolFlags = map[string]bool{
	"pretty": true, "now": true, "quote": true, "draft": true, "premium": true, "auto-triage": true,
	"auto-draft": true, "no-scheduler": true, "help": true, "h": true, "no-auth": true,
	"auto-synthesis": true, "auto-perf-analysis": true, "automated": true, "ideas-enabled": true,
	"ideas-auto-draft": true, "ignore": true, "comment": true,
	// Option retirée, sans effet : elle reste connue comme option sans valeur,
	// pour qu'un ancien script ne lui fasse pas avaler l'option suivante.
	"rules-auto-accept": true,
}

// textFlags : options dont la valeur est un texte libre, où « --help » peut
// être voulu. Toute autre option (inconnue, nombre, adresse, hôte ou dossier de
// « serve » et « run ») laisse --help et -h demander l'aide.
var textFlags = map[string]bool{
	"account": true, "agentx-account": true, "ai-model": true, "ai-provider": true, "alt": true, "at": true,
	"backend": true, "banned": true, "by": true, "campaign": true, "category": true, "changelog": true,
	"comments-prompt": true, "competitors": true, "display-name": true, "effort": true, "examples-file": true,
	"feedback": true, "gap": true, "github-user": true, "goals": true, "handle": true, "idea-themes": true,
	"idea-write-prompt": true, "ideas-prompt": true, "instructions": true, "item": true, "item-prompt": true,
	"lang": true, "length": true, "line": true, "media": true, "method": true, "model": true, "name": true,
	"news": true, "news-prompt": true, "platform": true, "post-types": true, "provider": true, "quote-of": true,
	"quote-prompt": true, "reason": true, "reply-prompt": true, "reply-to": true, "rewrite-prompt": true,
	"role": true, "rules": true, "rules-file": true, "schedule": true, "search": true, "slots": true,
	"status": true, "target-file": true, "text": true, "token-env": true, "topic": true, "topics": true,
	"triage-rules": true, "type": true, "tz": true, "url": true, "user": true, "visual-guide": true,
	"voice": true, "window": true,
}

type args struct {
	pos   []string
	flags map[string]string
}

func parseArgs(in []string) args {
	a := args{flags: map[string]string{}}
	for i := 0; i < len(in); i++ {
		s := in[i]
		if s == "--" {
			a.pos = append(a.pos, in[i+1:]...)
			break
		}
		if strings.HasPrefix(s, "-") && len(s) > 1 && !isNumber(s) {
			name := strings.TrimLeft(s, "-")
			if k, v, ok := strings.Cut(name, "="); ok {
				a.flags[k] = v
				continue
			}
			if name == "n" {
				name = "count"
			}
			if name == "a" {
				name = "account"
			}
			if boolFlags[name] {
				a.flags[name] = "true"
				continue
			}
			wantsHelp := i+1 < len(in) && (in[i+1] == "--help" || in[i+1] == "-h")
			if i+1 < len(in) && (textFlags[name] || !wantsHelp) {
				a.flags[name] = in[i+1]
				i++
			} else {
				a.flags[name] = ""
			}
			continue
		}
		a.pos = append(a.pos, s)
	}
	return a
}

func isNumber(s string) bool { _, err := strconv.Atoi(s); return err == nil }

func (a args) has(k string) bool     { _, ok := a.flags[k]; return ok }
func (a args) str(k string) string   { return a.flags[k] }
func (a args) boolean(k string) bool { v := a.flags[k]; return v == "true" || v == "1" || v == "yes" }
func (a args) arg(i int) string {
	if i < len(a.pos) {
		return a.pos[i]
	}
	return ""
}
func (a args) rest(i int) string {
	if i < len(a.pos) {
		return strings.Join(a.pos[i:], " ")
	}
	return ""
}
func (a args) integer(k string, def int) int {
	if v, err := strconv.Atoi(a.flags[k]); err == nil {
		return v
	}
	return def
}

func splitList(s string) []string {
	var out []string
	for _, p := range strings.Split(s, ",") {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

func need(a args, i int, usage string) string {
	v := a.arg(i)
	if v == "" {
		fail("invalid_input", fmt.Errorf("usage : xgrowth %s", usage))
	}
	return v
}

// configureChangelogDir applique --changelog-dir ou XGROWTH_CHANGELOG_DIR. Un
// dossier inutilisable est signalé sans rien arrêter : le studio doit continuer
// de publier, seuls les changelogs locaux sont désactivés.
func configureChangelogDir(st *Studio, a args) {
	dir := a.str("changelog-dir")
	if dir == "" {
		dir = os.Getenv("XGROWTH_CHANGELOG_DIR")
	}
	if err := st.SetChangelogDir(dir); err != nil {
		st.logf("avertissement : %v ; changelogs locaux désactivés (--changelog-dir ou XGROWTH_CHANGELOG_DIR)", err)
	}
}

// ---------------------------------------------------------------- main

func main() {
	if len(os.Args) < 2 {
		fmt.Print(usageText)
		os.Exit(0)
	}
	cmd := os.Args[1]
	a := parseArgs(os.Args[2:])
	pretty = a.boolean("pretty")
	// avant toute commande : « serve --help » ne doit rien lancer ni écrire
	if cmd == "help" || cmd == "--help" || cmd == "-h" || a.has("help") || a.has("h") {
		fmt.Print(usageText)
		return
	}
	if cmd == "version" {
		emit(map[string]string{"version": version})
	}

	if cmd == "restore" {
		src := need(a, 0, "restore <fichier>")
		saved, err := restoreBackup(homeDir(), src)
		if err != nil {
			fail("restore", err)
		}
		emit(map[string]string{"restored_from": src, "previous_state": saved})
	}

	store, err := OpenStore(homeDir())
	if err != nil {
		fail("store", err)
	}
	st := NewStudio(store)
	configureChangelogDir(st, a)
	signals := []os.Signal{os.Interrupt, syscall.SIGTERM}
	// une CLI d'IA a son propre groupe : la fermeture du terminal ne l'atteint pas,
	// c'est au studio de l'arrêter ; sous nohup, le signal reste ignoré
	if !signal.Ignored(syscall.SIGHUP) {
		signals = append(signals, syscall.SIGHUP)
	}
	ctx, stop := signal.NotifyContext(context.Background(), signals...)
	// la détection des IA s'arrête aussi avec le programme, quelle que soit la commande
	release := detectionsStopWith(ctx)
	defer func() { stop(); release() }()

	switch cmd {
	case "init":
		emit(map[string]any{"home": homeDir(), "settings": store.Snapshot().Settings})

	case "account":
		cmdAccount(st, a)

	case "watch":
		cmdWatch(st, a)

	case "sources":
		if a.arg(0) == "news" {
			emit(st.DraftNews(ctx))
			break
		}
		if a.arg(0) == "status" {
			emit(st.sourcesStatus())
			break
		}
		emit(st.PollSources(ctx, a.str("account"), true))

	case "fetch":
		emit(orEmpty(st.PollWatch(ctx, a.str("account"), true)))

	case "bookmarks":
		r, err := st.ImportBookmarks(ctx, need(a, 0, "bookmarks <compte> [-n 20]"), a.integer("count", 20))
		check(err)
		emit(r)

	case "item":
		switch a.arg(0) {
		case "add":
			it, err := st.AddItem(ctx, need(a, 1, "item add <compte> <url|id>"), need(a, 2, "item add <compte> <url|id>"))
			check(err)
			emit(it)
		case "keep", "ignore":
			status := ItemKept
			if a.arg(0) == "ignore" {
				status = ItemIgnored
			}
			it, err := st.SetItemStatus(need(a, 1, "item keep|ignore <id>"), status)
			check(err)
			emit(it)
		default:
			fail("invalid_input", fmt.Errorf("usage : xgrowth item add|keep|ignore"))
		}

	case "items":
		d := store.Snapshot()
		var out []*Item
		for i := len(d.Items) - 1; i >= 0; i-- {
			it := d.Items[i]
			if (a.str("account") == "" || strings.EqualFold(it.Account, a.str("account"))) && (a.str("status") == "" || it.Status == a.str("status")) {
				out = append(out, it)
			}
			if len(out) >= a.integer("count", 50) {
				break
			}
		}
		emit(out)

	case "triage":
		emit(st.TriagePending(ctx, a.str("account"), false, a.boolean("draft")))

	case "draft":
		acct := need(a, 0, "draft <compte> [--topic \"...\"] [--item id] [-n 3] [--type clé]")
		topic := a.str("topic")
		if topic == "" {
			topic = a.rest(1)
		}
		ps, err := st.GenerateDrafts(ctx, acct, topic, a.str("item"), a.integer("count", 3), a.str("type"))
		check(err)
		emit(ps)

	case "write":
		acct := need(a, 0, "write <compte> <texte> [--reply-to id] [--quote id] [--media fichier]")
		p, err := st.AddDraft(acct, a.rest(1), a.str("reply-to"), a.str("quote-of"), a.str("media"))
		check(err)
		emit(p)

	case "reply":
		acct := need(a, 0, "reply <compte> <url|id> [--quote]")
		p, err := st.DraftReply(ctx, acct, need(a, 1, "reply <compte> <url|id> [--quote]"), a.boolean("quote"))
		check(err)
		emit(p)

	case "reply-draft":
		// LinkedIn : brouillon de réponse (ou de commentaire avec --comment) à partir
		// du texte collé dans un fichier ; rien n'est envoyé, le lien n'est jamais ouvert
		usage := "reply-draft --account <compte> --target-file <fichier> [--url <lien>] [--comment]"
		acct := a.str("account")
		if acct == "" {
			fail("invalid_input", fmt.Errorf("usage : %s", usage))
		}
		f := a.str("target-file")
		if f == "" {
			fail("invalid_input", fmt.Errorf("usage : %s", usage))
		}
		raw, err := os.ReadFile(f)
		check(err)
		p, err := st.DraftLinkedInReply(ctx, acct, string(raw), a.str("url"), a.boolean("comment"))
		check(err)
		emit(p)

	case "handled":
		p, err := st.MarkHandled(need(a, 0, "handled <id>"))
		check(err)
		emit(p)

	// Reddit : brouillons de réponse seulement. Le studio ne publie, ne vote, ne
	// suit et n'écrit à personne sur Reddit ; Allan publie, puis « reddit-published ».
	case "reddit-draft":
		usage := "reddit-draft --account <compte> --item <id>"
		if a.str("account") == "" || a.str("item") == "" {
			fail("invalid_input", fmt.Errorf("usage : %s", usage))
		}
		p, err := st.DraftRedditReply(ctx, a.str("account"), a.str("item"))
		check(err)
		emit(p)

	case "reddit-add":
		usage := "reddit-add --account <compte> --url <lien du fil> [--draft]"
		if a.str("account") == "" || a.str("url") == "" {
			fail("invalid_input", fmt.Errorf("usage : %s", usage))
		}
		res, err := st.AddRedditThreadAndDraft(ctx, a.str("account"), a.str("url"), a.boolean("draft"))
		check(err)
		emit(res)

	case "reddit-published":
		p, err := st.MarkRedditPublished(need(a, 0, "reddit-published <id> [--url <lien de la réponse>]"), a.str("url"))
		check(err)
		emit(p)

	case "reddit-stats":
		emit(st.RedditOverview())

	case "posts":
		d := store.Snapshot()
		var out []*Post
		for i := len(d.Posts) - 1; i >= 0; i-- {
			p := d.Posts[i]
			if (a.str("account") == "" || strings.EqualFold(p.Account, a.str("account"))) && (a.str("status") == "" || p.Status == a.str("status")) {
				out = append(out, p)
			}
			if len(out) >= a.integer("count", 50) {
				break
			}
		}
		emit(out)

	case "show":
		d := store.Snapshot()
		p := d.Post(need(a, 0, "show <id>"))
		if p == nil {
			fail("not_found", fmt.Errorf("post inconnu"))
		}
		emit(p)

	case "edit":
		p, err := st.EditPost(need(a, 0, "edit <id> <texte>"), a.rest(1))
		check(err)
		emit(p)

	case "media":
		path := a.arg(1)
		if path == "none" {
			path = ""
		}
		p, err := st.SetMedia(need(a, 0, "media <id> <fichier|none> [--alt \"texte alternatif\"]"), path)
		check(err)
		if a.has("alt") {
			p, err = st.SetMediaAlt(p.ID, a.str("alt"))
			check(err)
		}
		emit(p)

	case "line":
		p, err := st.SetLine(need(a, 0, "line <id> <perso|kinflux|allan-drdrt>"), a.arg(1))
		check(err)
		emit(p)

	case "tics":
		// contrôle anti-tics (LinkedIn) : à lancer avant de valider
		p, err := st.CheckTics(need(a, 0, "tics <id>"))
		check(err)
		emit(map[string]any{"post": p.ID, "tics": orEmpty(p.Tics), "needsAck": len(highTics(p.Tics)) > 0})

	case "hooks":
		// 3 accroches alternatives ; rien ne change sans --apply N
		id := need(a, 0, "hooks <id> [--apply 1|2|3]")
		hooks, err := st.SuggestHooks(ctx, id)
		check(err)
		if n := a.integer("apply", 0); n > 0 {
			if n > len(hooks) {
				fail("invalid_input", fmt.Errorf("accroche %d introuvable (%d proposées)", n, len(hooks)))
			}
			p, err := st.ApplyHook(id, hooks[n-1])
			check(err)
			emit(p)
			break
		}
		emit(map[string]any{"hooks": hooks})

	case "humanize":
		// version sans tics proposée ; appliquée seulement avec --apply
		id := need(a, 0, "humanize <id> [--apply]")
		prop, err := st.Humanize(ctx, id)
		check(err)
		if a.boolean("apply") {
			p, err := st.ApplyHumanized(id, prop.Text)
			check(err)
			emit(p)
			break
		}
		emit(prop)

	case "audit":
		r, err := st.Audit(ctx, need(a, 0, "audit <id>"))
		check(err)
		emit(r)

	case "plan-week":
		ideas, err := st.PlanWeek(ctx, need(a, 0, "plan-week <compte>"))
		check(err)
		emit(ideas)

	case "rewrite":
		fb := a.str("feedback")
		if fb == "" {
			fb = a.rest(1)
		}
		if fb == "" {
			fail("invalid_input", fmt.Errorf("usage : xgrowth rewrite <id> --feedback \"...\""))
		}
		p, err := st.RewritePost(ctx, need(a, 0, "rewrite <id> --feedback \"...\""), fb)
		check(err)
		emit(p)

	case "validate":
		id := need(a, 0, "validate <id> --by <nom> [--at \"2026-11-20 09:00\"] [--now]")
		var at *time.Time
		if a.str("at") != "" {
			d := store.Snapshot()
			p := d.Post(id)
			loc := time.Local
			if p != nil {
				if acc := d.Account(p.Account); acc != nil {
					loc = location(acc)
				}
			}
			t, err := parseWhen(a.str("at"), loc)
			check(err)
			at = &t
		}
		p, err := st.ValidateWith(id, a.str("by"), at, a.boolean("now"), ValidateOptions{AckTics: a.boolean("ack-tics")})
		check(err)
		emit(p)

	case "reject":
		p, err := st.Reject(need(a, 0, "reject <id> [--reason \"...\"]"), a.str("reason"))
		check(err)
		emit(p)

	case "unschedule":
		p, err := st.Unschedule(need(a, 0, "unschedule <id>"))
		check(err)
		emit(p)

	case "reorder":
		ps, err := st.ReorderQueue(a.pos)
		check(err)
		emit(ps)

	case "move":
		p, err := st.MoveToDay(need(a, 0, "move <id> <AAAA-MM-JJ>"), need(a, 1, "move <id> <AAAA-MM-JJ>"))
		check(err)
		emit(p)

	case "calendar":
		emit(calendar(store.Snapshot(), a.integer("days", 14), time.Now()))

	case "publish-due":
		emit(st.PublishDue(ctx))

	case "mark-published":
		p, err := st.MarkPublished(need(a, 0, "mark-published <id> [--url <lien du post>]"), a.str("url"))
		check(err)
		emit(p)

	case "to-manual":
		p, err := st.SendToManual(need(a, 0, "to-manual <id>"))
		check(err)
		emit(p)

	case "linkedin":
		if a.arg(0) != "status" && a.arg(0) != "" {
			fail("invalid_input", fmt.Errorf("usage : xgrowth linkedin status"))
		}
		emit(map[string]any{"configured": st.liCfg().configured(), "accounts": st.linkedinStates(store.Snapshot())})

	case "metrics":
		n, missing, err := st.RefreshMetrics(ctx, 0)
		res := map[string]any{"updated": n, "notFound": missing}
		if err != nil {
			res["lastError"] = err.Error()
		}
		emit(res)

	case "learn":
		text := a.rest(0)
		if text == "" {
			fail("invalid_input", fmt.Errorf("usage : xgrowth learn <leçon> [--account compte]"))
		}
		l := Learning{ID: newID("l"), Account: a.str("account"), Text: text, Source: FeedbackManual, CreatedAt: time.Now().UTC()}
		check(store.Update(func(d *Data) error { d.Learnings = append(d.Learnings, l); return nil }))
		emit(l)

	case "learnings":
		if a.arg(0) == "set" {
			var cat *string
			var ign *bool
			if a.has("category") {
				c := a.str("category")
				cat = &c
			}
			if a.has("ignore") {
				v := a.boolean("ignore")
				ign = &v
			}
			l, err := st.UpdateLearning(need(a, 1, "learnings set <id> [--category fond|ton|longueur|fait|timing|visuel|autre] [--ignore[=false]]"), cat, ign)
			check(err)
			emit(l)
			break
		}
		emit(store.Snapshot().Learnings)

	case "ideas":
		cmdIdeas(ctx, st, a)

	case "settings":
		cmdSettings(store, a)

	case "rules":
		cmdRules(ctx, st, a)

	case "campaign", "campaigns":
		cmdCampaign(ctx, st, a)

	case "comments":
		var out []*Post
		for _, p := range store.Snapshot().Posts {
			if p.CampaignID != "" && (a.str("campaign") == "" || p.CampaignID == a.str("campaign")) && (a.str("status") == "" || p.Status == a.str("status")) {
				out = append(out, p)
			}
		}
		emit(out)

	case "log":
		d := store.Snapshot()
		n := a.integer("count", 50)
		if len(d.Log) > n {
			d.Log = d.Log[len(d.Log)-n:]
		}
		emit(d.Log)

	case "run":
		every := time.Duration(a.integer("every", 60)) * time.Second
		fmt.Fprintf(os.Stderr, "xgrowth : planificateur actif (passage toutes les %s, Ctrl+C pour arrêter)\n", every)
		runScheduler(ctx, st, every, true)

	case "serve":
		addr := a.str("addr")
		if addr == "" {
			addr = "127.0.0.1:8787"
		}
		noAuth := a.boolean("no-auth")
		if noAuth {
			host, _, _ := strings.Cut(addr, ":")
			if host != "127.0.0.1" && host != "localhost" {
				fail("invalid_input", fmt.Errorf("--no-auth n'est permis que sur 127.0.0.1"))
			}
		} else {
			code, err := EnsureSetupCode(store)
			check(err)
			if code != "" {
				fmt.Fprintf(os.Stderr, "xgrowth : premier lancement. Code d'installation : %s (aussi dans %s/setup-code.txt)\n", code, homeDir())
			}
		}
		var sched func(context.Context)
		if !a.boolean("no-scheduler") {
			every := time.Duration(a.integer("every", 60)) * time.Second
			sched = func(c context.Context) { runScheduler(c, st, every, false) }
		}
		check(serveWithScheduler(ctx, func(c context.Context) error {
			return serve(c, st, ServeOptions{Addr: addr, Hosts: splitList(a.str("host")), NoAuth: noAuth})
		}, sched, 30*time.Second))

	case "providers":
		emit(map[string]any{"selected": st.aiSettings().AIProvider, "providers": DetectProviders(true)})

	case "ai-test":
		cfg := st.aiSettings()
		if p := a.str("provider"); p != "" {
			cfg.AIProvider, cfg.Model = p, strings.TrimSpace(a.str("model"))
		} else if a.has("model") {
			cfg.Model = strings.TrimSpace(a.str("model"))
		}
		if err := validateModel(cfg.Model); err != nil {
			fail("invalid_input", err)
		}
		r := TestAI(ctx, cfg)
		if !r.OK {
			writeEnvelope(envelope{OK: false, SchemaVersion: "1", Data: r, Error: &apiError{Code: "ai_failed", Message: r.Error}})
			os.Exit(1)
		}
		emit(r)

	case "password":
		pw := os.Getenv("XGROWTH_NEW_PASSWORD")
		if pw == "" {
			fmt.Fprint(os.Stderr, "Nouveau mot de passe du studio (10 caractères min.) : ")
			line, _ := bufio.NewReader(os.Stdin).ReadString('\n')
			pw = strings.TrimRight(line, "\r\n")
		}
		check(SetPassword(store, pw))
		emit(map[string]string{"password": "mis à jour, sessions révoquées"})

	default:
		fail("unknown_command", fmt.Errorf("commande inconnue %q (xgrowth help)", cmd))
	}
}

func check(err error) {
	if err != nil {
		fail("error", err)
	}
}

// serveWithScheduler lance le planificateur (s'il y en a un) à côté du serveur,
// puis, quand le serveur rend la main, annule le planificateur et attend sa fin
// (au plus `wait`) pour ne pas tuer net un passage de publication ou d'écriture.
func serveWithScheduler(ctx context.Context, serveFn func(context.Context) error, sched func(context.Context), wait time.Duration) error {
	sctx, cancel := context.WithCancel(ctx)
	defer cancel()
	schedDone := make(chan struct{})
	if sched != nil {
		go func() { defer close(schedDone); sched(sctx) }()
	} else {
		close(schedDone)
	}
	err := serveFn(sctx)
	cancel()
	select {
	case <-schedDone:
	case <-time.After(wait):
		fmt.Fprintln(os.Stderr, "xgrowth : le planificateur n'a pas fini à temps, arrêt forcé")
	}
	return err
}

func runScheduler(ctx context.Context, st *Studio, every time.Duration, verbose bool) {
	var onResult func(map[string]any)
	if verbose {
		onResult = func(out map[string]any) {
			b, _ := json.Marshal(out)
			fmt.Println(string(b))
		}
	}
	runSchedulerLoops(ctx, st, every, onResult)
}

func parseWhen(s string, loc *time.Location) (time.Time, error) {
	s = strings.TrimSpace(s)
	if strings.HasPrefix(s, "+") {
		if d, err := time.ParseDuration(s[1:]); err == nil {
			return time.Now().Add(d), nil
		}
	}
	for _, f := range []string{time.RFC3339, "2006-01-02 15:04", "2006-01-02T15:04"} {
		if t, err := time.ParseInLocation(f, s, loc); err == nil {
			return t, nil
		}
	}
	return time.Time{}, fmt.Errorf("date %q illisible (ex. \"2026-11-20 09:00\", RFC3339 ou +2h)", s)
}

type CalendarDay struct {
	Date  string  `json:"date"`
	Posts []*Post `json:"posts"`
}

func calendar(d *Data, days int, now time.Time) []CalendarDay {
	byDay := map[string][]*Post{}
	end := now.Add(time.Duration(days) * 24 * time.Hour)
	for _, p := range d.Posts {
		var t *time.Time
		switch p.Status {
		case StatusScheduled, StatusValidated, StatusPublishing, StatusUncertain, StatusManual:
			t = p.ScheduledAt
		case StatusPublished:
			t = p.PublishedAt
		}
		if t == nil || t.After(end) || t.Before(now.Add(-24*time.Hour)) {
			continue
		}
		loc := time.Local
		if a := d.Account(p.Account); a != nil {
			loc = location(a)
		}
		k := t.In(loc).Format("2006-01-02")
		byDay[k] = append(byDay[k], p)
	}
	var out []CalendarDay
	for k, ps := range byDay {
		sort.Slice(ps, func(i, j int) bool { return when(ps[i]).Before(when(ps[j])) })
		out = append(out, CalendarDay{Date: k, Posts: ps})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Date < out[j].Date })
	return out
}

func when(p *Post) time.Time {
	if p.PublishedAt != nil {
		return *p.PublishedAt
	}
	if p.ScheduledAt != nil {
		return *p.ScheduledAt
	}
	return p.CreatedAt
}

// ---------------------------------------------------------------- sous-commandes

func applyAccountFlags(acc *Account, a args) {
	if a.has("handle") {
		acc.Handle = a.str("handle")
	}
	if a.has("backend") {
		acc.Backend = a.str("backend")
	}
	if a.has("platform") {
		acc.Platform = a.str("platform")
	}
	if a.has("line") {
		acc.Line = a.str("line")
	}
	if a.has("agentx-account") {
		acc.AgentxAccount = a.str("agentx-account")
	}
	if a.has("token-env") {
		acc.XAPITokenEnv = a.str("token-env")
	}
	if a.has("premium") {
		acc.Premium = a.boolean("premium")
	}
	if a.has("lang") {
		acc.Language = a.str("lang")
	}
	if a.has("tz") {
		acc.Timezone = a.str("tz")
	}
	if a.has("slots") {
		acc.Slots = splitList(a.str("slots"))
	}
	if a.has("voice") {
		acc.Voice = a.str("voice")
	}
	if a.has("instructions") {
		acc.Instructions = a.str("instructions")
	}
	if a.has("topics") {
		acc.Topics = splitList(a.str("topics"))
	}
	if a.has("triage-rules") {
		acc.TriageRules = a.str("triage-rules")
	}
	if a.has("auto-triage") {
		acc.AutoTriage = a.boolean("auto-triage")
	}
	if a.has("auto-draft") {
		acc.AutoDraft = a.boolean("auto-draft")
	}
	if a.has("daily-limit") {
		acc.DailyLimit = a.integer("daily-limit", acc.DailyLimit)
	}
	if a.has("weekly-cap") {
		acc.WeeklyCap = a.integer("weekly-cap", acc.WeeklyCap)
	}
	if a.has("goals") {
		acc.Goals = a.str("goals")
	}
	if a.has("length") {
		acc.Length = a.str("length")
	}
	if a.has("examples-file") {
		acc.Examples = nil
		if f := a.str("examples-file"); f != "" {
			b, err := os.ReadFile(f)
			check(err)
			acc.Examples = SplitExamples(string(b))
		}
	}
	if a.has("post-types") {
		acc.PostTypes = postTypesFlag(a.str("post-types"))
	}
	applyPromptFlags(&acc.Prompts, a)
	applyWritingFlags(acc, a)
}

// applyWritingFlags : profil, IA du compte, banque d'idées et programmation.
func applyWritingFlags(acc *Account, a args) {
	if a.has("role") {
		acc.Role = a.str("role")
	}
	if a.has("automated") {
		acc.Automated = a.boolean("automated")
	}
	if a.has("display-name") {
		acc.DisplayName = a.str("display-name")
	}
	if a.has("ai-provider") {
		acc.AIProvider = a.str("ai-provider")
	}
	if a.has("ai-model") {
		acc.AIModel = a.str("ai-model")
	}
	if a.has("ideas-enabled") {
		acc.Ideas.Enabled = a.boolean("ideas-enabled")
	}
	if a.has("idea-themes") {
		acc.Ideas.Themes = SplitLines(a.str("idea-themes"))
	}
	if a.has("ideas-per-request") {
		acc.Ideas.PerRequest = a.integer("ideas-per-request", acc.Ideas.PerRequest)
	}
	if a.has("ideas-auto-draft") {
		acc.Ideas.AutoDraft = a.boolean("ideas-auto-draft")
	}
	if a.has("schedule") {
		acc.Timing.Mode = a.str("schedule")
	}
	if a.has("window") {
		acc.Timing.Start, acc.Timing.End, _ = strings.Cut(a.str("window"), "-")
	}
	if a.has("gap") {
		lo, hi, _ := strings.Cut(a.str("gap"), "-")
		acc.Timing.GapMin, _ = strconv.Atoi(strings.TrimSpace(lo))
		acc.Timing.GapMax, _ = strconv.Atoi(strings.TrimSpace(hi))
	}
	if a.has("jitter") {
		j := a.integer("jitter", 15)
		acc.Timing.Jitter = &j
	}
}

func cmdIdeas(ctx context.Context, st *Studio, a args) {
	switch a.arg(0) {
	case "", "list":
		var out []*Idea
		for _, i := range st.store.Snapshot().Ideas {
			if (a.str("account") == "" || strings.EqualFold(i.Account, a.str("account"))) && (a.str("status") == "" || i.Status == a.str("status")) {
				out = append(out, i)
			}
		}
		emit(out)
	case "suggest":
		ideas, err := st.SuggestIdeas(ctx, need(a, 1, "ideas suggest <compte>"))
		check(err)
		emit(ideas)
	case "keep", "dismiss":
		i, err := st.DecideIdea(need(a, 1, "ideas "+a.arg(0)+" <id>"), a.arg(0))
		check(err)
		emit(i)
	case "draft":
		p, err := st.DraftIdea(ctx, need(a, 1, "ideas draft <id>"))
		check(err)
		emit(p)
	default:
		fail("invalid_input", fmt.Errorf("usage : xgrowth ideas list|suggest|keep|dismiss|draft"))
	}
}

// postTypesFlag lit --post-types : JSON, @fichier.json, « defaut » ou vide (aucun).
func postTypesFlag(v string) []PostType {
	switch v = strings.TrimSpace(v); {
	case v == "" || v == "[]":
		return nil
	case v == "defaut" || v == "défaut":
		return append([]PostType(nil), DefaultPostTypes...)
	case strings.HasPrefix(v, "@"):
		b, err := os.ReadFile(v[1:])
		check(err)
		v = string(b)
	}
	var out []PostType
	if err := json.Unmarshal([]byte(v), &out); err != nil {
		fail("invalid_input", fmt.Errorf("--post-types : JSON invalide : %w", err))
	}
	return out
}

// applyPromptFlags : consignes par demande (vide = hérite du niveau supérieur).
func applyPromptFlags(p *AIPrompts, a args) {
	for flag, dst := range map[string]*string{"ideas-prompt": &p.Ideas, "item-prompt": &p.Item, "reply-prompt": &p.Reply,
		"quote-prompt": &p.Quote, "rewrite-prompt": &p.Rewrite, "visual-guide": &p.Visual, "idea-write-prompt": &p.IdeaWrite} {
		if a.has(flag) {
			*dst = a.str(flag)
		}
	}
}

func cmdCampaign(ctx context.Context, st *Studio, a args) {
	switch a.arg(0) {
	case "", "list":
		d := st.store.Snapshot()
		emit(map[string]any{"campaigns": d.Campaigns, "stats": campaignStats(d, time.Now())})
	case "save":
		f := need(a, 1, "campaign save <fichier.json> (une campagne ; sans id : création)")
		b, err := os.ReadFile(f)
		check(err)
		var c Campaign
		if err := json.Unmarshal(b, &c); err != nil {
			fail("invalid_input", fmt.Errorf("campagne : JSON invalide : %w", err))
		}
		out, err := st.SaveCampaign(&c)
		check(err)
		emit(out)
	case "run":
		emit(st.RunCampaign(ctx, need(a, 1, "campaign run <id>"), true))
	case "remove":
		check(st.RemoveCampaign(need(a, 1, "campaign remove <id>")))
		emit(map[string]string{"removed": a.arg(1)})
	case "candidates":
		var out []*Candidate
		for _, c := range st.store.Snapshot().Candidates {
			if (a.arg(1) == "" || c.CampaignID == a.arg(1)) && (a.str("status") == "" || c.Status == a.str("status")) {
				out = append(out, c)
			}
		}
		emit(out)
	default:
		fail("invalid_input", fmt.Errorf("usage : xgrowth campaign list|save|run|remove|candidates"))
	}
}

func cmdRules(ctx context.Context, st *Studio, a args) {
	switch a.arg(0) {
	case "", "list":
		d := st.store.Snapshot()
		emit(map[string]any{"common": d.Settings.Rules, "learned": sortedRules(d.RuleProposals)})
	case "review":
		emit(ComputeRulesReview(st.store.Snapshot(), st.now()))
	case "synthesize":
		r, err := st.Synthesize(ctx, a.str("account"))
		check(err)
		emit(r)
	case "analyze":
		r, err := st.AnalyzePerformance(ctx, a.str("account"))
		check(err)
		emit(r)
	case "accept", "refuse", "revoke":
		r, err := st.DecideRule(need(a, 1, "rules "+a.arg(0)+" <id>"), a.arg(0), a.str("text"))
		check(err)
		emit(r)
	default:
		fail("invalid_input", fmt.Errorf("usage : xgrowth rules list|review|synthesize|analyze|accept|refuse|revoke"))
	}
}

func cmdAccount(st *Studio, a args) {
	switch a.arg(0) {
	case "add":
		acc := &Account{Name: a.str("name"), Language: "français", Timezone: "Europe/Paris", Slots: []string{"09:00", "12:30", "18:00"}}
		if acc.Name == "" {
			acc.Name = a.arg(1)
		}
		if a.str("backend") == "agentx" && !a.has("agentx-account") {
			acc.AgentxAccount = acc.Name
		}
		applyAccountFlags(acc, a)
		applySourceFlags(acc, a)
		check(st.SaveAccount(acc))
		emit(acc)
	case "set":
		name := need(a, 1, "account set <nom> --option valeur")
		d := st.store.Snapshot()
		acc := d.Account(name)
		if acc == nil {
			fail("not_found", fmt.Errorf("compte %q inconnu", name))
		}
		applyAccountFlags(acc, a)
		applySourceFlags(acc, a)
		check(st.SaveAccount(acc))
		emit(acc)
	case "check":
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		defer cancel()
		r, err := st.CheckAccount(ctx, need(a, 1, "account check <nom>"))
		check(err)
		if !r.OK {
			writeEnvelope(envelope{OK: false, SchemaVersion: "1", Data: r, Error: &apiError{Code: "check_failed", Message: r.Problem}})
			os.Exit(1)
		}
		emit(r)
	case "list", "":
		emit(st.store.Snapshot().Accounts)
	case "show":
		acc := st.store.Snapshot().Account(need(a, 1, "account show <nom>"))
		if acc == nil {
			fail("not_found", fmt.Errorf("compte inconnu"))
		}
		emit(acc)
	case "remove":
		name := need(a, 1, "account remove <nom>")
		check(st.store.Update(func(d *Data) error { return d.RemoveAccount(name) }))

		emit(map[string]string{"removed": name})
	default:
		fail("invalid_input", fmt.Errorf("usage : xgrowth account add|set|check|list|show|remove"))
	}
}

// applySourceFlags : sources du compte (changelog, étoiles GitHub, actualités, méthode).
func applySourceFlags(acc *Account, a args) {
	if a.has("changelog") {
		acc.Sources.Changelog = a.str("changelog")
	}
	if a.has("github-user") {
		acc.Sources.GitHubUser = a.str("github-user")
	}
	if a.has("news") {
		acc.Sources.News = onOff(a.str("news"))
	}
	if a.has("news-prompt") {
		acc.Sources.NewsPrompt = a.str("news-prompt")
	}
	if a.has("method") {
		acc.Sources.Method = a.str("method")
	}
}

func onOff(v string) bool {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "on", "oui", "true", "1", "yes":
		return true
	}
	return false
}

func cmdWatch(st *Studio, a args) {
	switch a.arg(0) {
	case "add":
		acct := need(a, 1, "watch add <compte> --user handle | --search \"requête\" [--every 60]")
		kind, value := "user", a.str("user")
		if a.has("search") {
			kind, value = "search", a.str("search")
		}
		w, err := st.AddWatch(acct, kind, value, a.integer("every", 60))
		check(err)
		emit(w)
	case "primary":
		id := need(a, 1, "watch primary <id> on|off")
		on := a.arg(2) != "off"
		check(st.store.Update(func(d *Data) error {
			for _, acc := range d.Accounts {
				for i := range acc.Watch {
					if acc.Watch[i].ID == id {
						if on && acc.Watch[i].Kind != "user" {
							return fmt.Errorf("seul un compte suivi peut être une source primaire")
						}
						acc.Watch[i].Primary = on
						return nil
					}
				}
			}
			return fmt.Errorf("cible de veille %q inconnue", id)
		}))
		emit(map[string]any{"id": id, "primary": on})
	case "remove":
		check(st.RemoveWatch(need(a, 1, "watch remove <id>")))
		emit(map[string]string{"removed": a.arg(1)})
	case "list", "":
		type row struct {
			Account string `json:"account"`
			WatchTarget
		}
		var out []row
		for _, acc := range st.store.Snapshot().Accounts {
			for _, w := range acc.Watch {
				out = append(out, row{acc.Name, w})
			}
		}
		emit(out)
	default:
		fail("invalid_input", fmt.Errorf("usage : xgrowth watch add|list|remove"))
	}
}

func cmdSettings(store *Store, a args) {
	check(store.Update(func(d *Data) error {
		s := &d.Settings
		savedModel := s.Model
		for flag, dst := range map[string]*int{"news-quiet": &s.NewsQuietMinutes, "news-max-age": &s.NewsMaxAgeHours,
			"news-per-day": &s.NewsMaxPerDay, "sources-every": &s.SourcesEveryMinutes} {
			if a.has(flag) {
				*dst = a.integer(flag, *dst)
			}
		}
		if a.has("news-prompt") {
			s.NewsPrompt = strings.TrimSpace(a.str("news-prompt"))
		}
		if a.has("provider") {
			switch p := a.str("provider"); p {
			case "anthropic", "claude-code", "codex", "gemini":
				s.AIProvider, s.Model = p, ""
			default:
				return fmt.Errorf("fournisseur %q inconnu : anthropic, claude-code, codex ou gemini", p)
			}
		}
		if a.has("model") {
			s.Model = a.str("model")
		}
		if a.has("effort") {
			s.Effort = a.str("effort")
		}
		if a.has("competitors") {
			s.Competitors = splitList(a.str("competitors"))
		}
		if a.has("banned") {
			s.BannedPhrases = splitList(a.str("banned"))
		}
		if a.has("min-gap") {
			s.MinGapMinutes = a.integer("min-gap", s.MinGapMinutes)
		}
		if a.has("triage-min") {
			if f, err := strconv.ParseFloat(a.str("triage-min"), 64); err == nil {
				s.TriageMinScore = f
			}
		}
		if a.has("max-items") {
			s.MaxItemsPerRun = a.integer("max-items", s.MaxItemsPerRun)
		}
		if a.has("rules") {
			s.Rules = SplitLines(a.str("rules"))
		}
		if a.has("rules-file") {
			s.Rules = nil
			if f := a.str("rules-file"); f != "" {
				b, err := os.ReadFile(f)
				if err != nil {
					return err
				}
				s.Rules = SplitLines(string(b))
			}
		}
		if a.has("post-types") {
			s.PostTypes = postTypesFlag(a.str("post-types"))
		}
		applyPromptFlags(&s.Prompts, a)
		if a.has("comments-prompt") {
			s.CommentsPrompt = strings.TrimSpace(a.str("comments-prompt"))
		}
		if a.has("auto-synthesis") {
			s.AutoSynthesis = a.boolean("auto-synthesis")
		}
		if a.has("auto-perf-analysis") {
			s.AutoPerfAnalysis = a.boolean("auto-perf-analysis")
		}
		if err := normalizeModel(&s.Model, savedModel); err != nil {
			return err
		}
		return NormalizeSettings(s)
	}))
	emit(store.Snapshot().Settings)
}

const usageText = `xgrowth ` + version + ` — studio de croissance pour X piloté par l'IA

Chaque commande imprime une enveloppe JSON ({"ok":...,"data":...}). --pretty pour la lire.
Données : $XGROWTH_HOME (défaut ~/.xgrowth). IA : Claude Code, Codex, Gemini CLI ou API Claude.
X : agentx (session navigateur), API X officielle ou dryrun (simulation).

SAUVEGARDES
  restore <fichier>   remplace data.json par une sauvegarde ($XGROWTH_HOME/backups/data-*.json) après validation ;
                      l'état courant est copié dans backups/pre-restore-*.json. Arrêter le serveur avant.
                      Une sauvegarde par jour, XGROWTH_BACKUP_KEEP en garde N (7 par défaut, 0 = aucune).

COMPTES
  account add <nom> [--platform x|linkedin] [--line perso|kinflux|allan-drdrt (LinkedIn, obligatoire)]
                    [--handle h] [--backend agentx|xapi|dryrun | linkedin|manual|dryrun (LinkedIn)] [--agentx-account n] [--token-env VAR]
                    [--tz Europe/Paris] [--slots 09:00,12:30,18:00] [--lang français] [--premium]
                    [--voice "..."] [--instructions "..."] [--topics a,b] [--triage-rules "..."]
                    [--auto-triage] [--auto-draft] [--daily-limit 6] [--weekly-cap N (LinkedIn, 0 = aucun)]
                    [--goals "..."] [--length court|moyen|long] [--examples-file posts.txt]
                    [--post-types JSON|@types.json|defaut] [--ideas-prompt "..."] [--item-prompt "..."]
                    [--reply-prompt "..."] [--quote-prompt "..."] [--rewrite-prompt "..."] [--visual-guide "..."]
                    [--role personnel|marque|automatise] [--automated] [--display-name "..."]
                    [--ai-provider claude-code|codex|gemini|anthropic] [--ai-model m]   (vide = réglage global)
                    [--ideas-enabled] [--idea-themes "un par ligne"] [--ideas-per-request 5] [--ideas-auto-draft]
                    [--idea-write-prompt "..."] [--schedule slots|window] [--window 08:00-22:00] [--gap 30-60] [--jitter 15]
  account set <nom> --option valeur      account list | show <nom> | remove <nom>
  account check <nom>                    vérifie la connexion à X et que c'est le bon compte
  settings [--provider claude-code|codex|gemini|anthropic] [--model m] [--effort medium]
           [--competitors a,b] [--banned x,y] [--min-gap 60] [--triage-min 6] [--max-items 40]
           [--rules "une règle par ligne" | --rules-file regles.txt] [--post-types JSON|@types.json|defaut]
           [--ideas-prompt …] [--item-prompt …] [--reply-prompt …] [--quote-prompt …] [--rewrite-prompt …]
           [--visual-guide …] [--auto-synthesis[=false]] [--comments-prompt "..."]
           [--auto-perf-analysis[=false]]   analyse hebdomadaire des performances (désactivée par défaut)
  providers                              IA détectées sur cette machine (Claude Code, Codex, Gemini, API)
  ai-test [--provider p] [--model m]     vérifie qu'une IA répond (sans --provider : celle des réglages)

SOURCES (changelog du produit, dépôts GitHub étoilés, actualités des sources primaires)
  account set <nom> [--changelog URL|/chemin] [--github-user login] [--news on|off] [--news-prompt "..."]
                    [--method "méthode de récupération (consignes libres)"]
                    (les chemins locaux exigent --changelog-dir ou XGROWTH_CHANGELOG_DIR)
  watch primary <id> on|off              un compte suivi devient une source primaire (ses posts sont des actualités)
  sources [--account c]                  relève changelog et étoiles maintenant (les nouveautés vont dans la veille)
  sources news                           rédige les actualités dont le fil s'est calmé
  sources status
  settings [--news-quiet 4] [--news-max-age 12] [--news-per-day 8] [--sources-every 60] [--news-prompt "..."]

REDDIT (lecture seule via Arctic Shift ; rien n'est jamais publié sur Reddit, vous publiez vous-même)
  reddit-draft --account c --item <id>   brouillon de réponse à un fil de la veille (reddit:<sub>)
  reddit-add --account c --url <lien du fil> [--draft]   ajoute un fil à la main (lu dans Arctic Shift, jamais sur Reddit)
  reddit-published <id> [--url <lien>]   la réponse est publiée à la main : le brouillon passe à « traité »
  reddit-stats                           réponses publiées et compteur des mentions (1 pour 9)

VEILLE
  watch add <compte> --user handle | --search "requête" [--every 60]
  watch list | remove <id>
  fetch [--account c]                    interroge toute la veille maintenant
  bookmarks <compte> [-n 20]             importe les signets X
  item add <compte> <url>                ajoute un post X à la veille
  items [--account c] [--status pending|kept|ignored|drafted]
  item keep|ignore <id>
  triage [--account c] [--draft]         tri par Claude (+ brouillons des contenus gardés)

RÉDACTION
  draft <compte> [--topic "..."] [--item id] [-n 3] [--type clé]   brouillons rédigés par l'IA
  reply <compte> <url|id> [--quote]                   réponse (ou citation) rédigée par Claude
  write <compte> <texte> [--reply-to id] [--quote-of id] [--media fichier]   brouillon manuel
  posts [--account c] [--status draft|scheduled|published|failed|rejected]
  show <id> | edit <id> <texte> | media <id> <fichier|none>
  rewrite <id> --feedback "..."          réécriture par Claude (le retour devient une leçon)
  learn <leçon> [--account c] | learnings
  learnings set <id> [--category fond|ton|longueur|fait|timing|visuel|autre] [--ignore[=false]]
  ideas [--account c] [--status proposed|kept|dismissed|drafted]
  ideas suggest <compte>                 l'IA propose des idées de posts originaux (banque d'idées)
  ideas keep|dismiss <id> | ideas draft <id>   retenir, écarter, rédiger le post d'une idée
  rules [list]                           règles communes et règles apprises
  rules synthesize [--account c]         l'IA tire des règles des retours (rejets, réécritures, leçons)
  rules analyze [--account c]            l'IA propose des règles appuyées sur les performances mesurées
  rules accept <id> [--text "..."] | refuse <id> | revoke <id>

CAMPAGNES DE RÉPONSES (prospection ; rien ne part sans validation)
  campaign list                          campagnes et réponses envoyées aujourd'hui
  campaign save <campagne.json>          crée (sans id) ou met à jour une campagne et ses douleurs
  campaign run <id>                      recherche, qualification et réponses maintenant
  campaign candidates [<id>] [--status new|drafted|dismissed] | campaign remove <id>
  comments [--campaign id] [--status draft|scheduled|published|rejected]

VALIDATION ET PUBLICATION (rien ne part sans validation signée)
  validate <id> --by <nom> [--at "2026-11-20 09:00" | --at +2h | --now] [--ack-tics]
                                         LinkedIn : lancer d'abord « tics <id> » ; --ack-tics = « je garde ces formulations »
  reject <id> [--reason "..."] | unschedule <id>
  reorder <id> <id>…                     nouvel ordre de posts planifiés (chaque compte garde ses heures)
  move <id> <AAAA-MM-JJ>                 premier créneau libre de ce jour, selon la programmation du compte
  calendar [--days 14]
  publish-due                            publie ce qui est dû (un passage)
  linkedin status                        LinkedIn : état de connexion (jamais le jeton) ; la connexion se fait dans le studio
  to-manual <id>                         LinkedIn : un post validé passe en « à publier à la main » (jeton expiré)
  mark-published <id> [--url <lien>]     LinkedIn : marque « publié » un post publié à la main (statut manual)
  tics <id>                              LinkedIn : contrôle anti-tics d'IA du texte courant (obligatoire avant validate)
  line <id> <ligne>                      LinkedIn : change l'étiquette de ligne d'un brouillon (remet la validation à zéro)
  media <id> <fichier|none> [--alt "…"]  image du post (LinkedIn : JPG/PNG/GIF, 10 Mo, vérifiée à l'enregistrement)
  hooks <id> [--apply N] | humanize <id> [--apply] | audit <id> | plan-week <compte>
                                         LinkedIn, méthode : aides sur demande, rien n'est modifié sans --apply
  metrics                                rafraîchit les statistiques des posts publiés
  run [--every 60] [--changelog-dir dossier]
                                         planificateur : publication, veille, tri, statistiques
  serve [--addr 127.0.0.1:8787] [--host studio.exemple.fr] [--changelog-dir dossier] [--no-auth] [--no-scheduler]
                                         studio web + planificateur (mot de passe exigé ; XGROWTH_CHANGELOG_DIR pour les changelogs locaux)
  password                               change le mot de passe du studio (stdin ou XGROWTH_NEW_PASSWORD)
  log [-n 50] | version
  help | <commande> --help | <commande> -h
                                         cette aide, sans rien lancer ni écrire (--help est du texte après « -- »
                                         ou comme valeur d'une option de texte)
`
