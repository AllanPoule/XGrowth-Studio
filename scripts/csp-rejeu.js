// Usage : node scripts/csp-rejeu.js --bin-a <binaire main> --bin-b <binaire tête> [--out dossier] [--only motif]  (ou --a/--b <127.0.0.1:port> pour viser deux serveurs déjà lancés ; --write-fixture <dossier> écrit seulement les données fictives).
// Sortie : une ligne par état et thème (clair/sombre) : sha256 des captures pleine page A/B, violations de la CSP stricte style-src 'self' (forcée par interception, server.go intact) A → B, console A/B ; code 1 si une paire diffère ou si la console n'est pas vide.
// Prérequis : Node 22+, puppeteer-core ou puppeteer résolvable par require (NODE_PATH, hors dépôt : ni package.json ni node_modules ajoutés) et un Chrome (CHROME_PATH ou --chrome) ; données fictives, 127.0.0.1 uniquement.
"use strict";
const fs = require("fs"), os = require("os"), path = require("path"), crypto = require("crypto"), zlib = require("zlib"), cp = require("child_process");

const args = {};
for (let i = 2; i < process.argv.length; i++) if (process.argv[i].startsWith("--")) args[process.argv[i].slice(2)] = process.argv[i + 1]?.startsWith("--") || process.argv[i + 1] === undefined ? "1" : process.argv[++i];
const addr = s => (/^\d+$/.test(s) ? "127.0.0.1:" + s : s || "").replace(/^https?:\/\//, "").replace(/\/$/, "");
// Seul 127.0.0.1 / localhost : jamais une adresse distante (ni production).
const local = a => /^(127\.0\.0\.1|localhost):\d+$/.test(a);

// ---- données fictives (aucun secret, aucun vrai compte) ----
function png() { // PNG 16×16 uni, généré sans dépendance
  const crcT = Array.from({ length: 256 }, (_, n) => { let c = n; for (let k = 0; k < 8; k++) c = c & 1 ? 0xedb88320 ^ (c >>> 1) : c >>> 1; return c >>> 0 });
  const crc = b => { let c = 0xffffffff; for (const x of b) c = crcT[(c ^ x) & 255] ^ (c >>> 8); return (c ^ 0xffffffff) >>> 0 };
  const chunk = (t, d) => { const l = Buffer.alloc(4); l.writeUInt32BE(d.length); const td = Buffer.concat([Buffer.from(t), d]); const c = Buffer.alloc(4); c.writeUInt32BE(crc(td)); return Buffer.concat([l, td, c]) };
  const ihdr = Buffer.alloc(13); ihdr.writeUInt32BE(16, 0); ihdr.writeUInt32BE(16, 4); ihdr[8] = 8; ihdr[9] = 2;
  const raw = Buffer.concat(Array.from({ length: 16 }, () => Buffer.concat([Buffer.from([0]), Buffer.alloc(48, 0x7a)])));
  return Buffer.concat([Buffer.from([137, 80, 78, 71, 13, 10, 26, 10]), chunk("IHDR", ihdr), chunk("IDAT", zlib.deflateSync(raw)), chunk("IEND", Buffer.alloc(0))]);
}
function writeFixture(dir) {
  const day = 86400000, base = Math.floor(Date.now() / day) * day, at = d => new Date(base + d * day).toISOString().replace(/\.\d+Z$/, "Z");
  const MEDIA = "0123456789abcdef0123456789abcdef.png";
  const acc = (name, extra) => Object.assign({ name, handle: name + "_fictif", backend: "dryrun", language: "fr", timezone: "Europe/Paris", slots: ["09:00", "18:00"], voice: "Direct.", topics: ["démo"], dailyLimit: 5, watch: [], inbox: { enabled: false } }, extra);
  const post = (id, account, o) => Object.assign({ id, account, kind: "post", text: "Texte fictif " + id + ".", status: "draft", createdAt: at(-3), updatedAt: at(-2) }, o);
  const hist = [{ text: "Première version fictive du texte.", feedback: "plus court", at: at(-3) }, { text: "Deuxième version fictive, avec un mot de plus.", at: at(-2) }];
  const posts = [
    post("p1", "demo", { text: "Brouillon X fictif avec un repère [À COMPLÉTER : un chiffre réel] à remplacer.", postType: "astuce", rationale: "Raison fictive.", visualBrief: "Schéma fictif.", warnings: ["Avertissement fictif"], history: hist, version: 2, mediaFile: MEDIA, mediaAlt: "Image fictive", validatedBy: "Allan" }),
    post("p2", "demo", { text: "Brouillon X fictif, ancien chemin d'image.", mediaPath: "/srv/fictif/image.png", error: "Erreur fictive" }),
    post("p3", "demo", { text: "Brouillon X fictif sans image, visuel proposé.", visualBrief: "Photo fictive." }),
    post("p4", "demoli", { text: "Brouillon LinkedIn fictif.", line: "perso", history: hist, version: 2, mediaFile: MEDIA, mediaAlt: "Image fictive", ticCheckedAt: at(-1), tics: [{ severity: "haute", rule: "Règle fictive", excerpt: "extrait fictif" }, { severity: "moyenne", rule: "Autre règle fictive", excerpt: "autre extrait" }] }),
    post("p5", "demoli", { text: "Brouillon LinkedIn fictif sans image.", line: "perso", ticCheckedAt: at(-1), tics: [] }),
    post("p6", "demo", { text: "Post planifié fictif.", status: "scheduled", scheduledAt: at(1) }),
    post("p7", "demo", { text: "Post publié fictif.", status: "published", publishedAt: at(-1), tweetId: "10007", metrics: { likes: 90, retweets: 9, replies: 9, quotes: 1, views: 9000, bookmarks: 2, engagementRatePct: 2.5, viewsKnown: true, updatedAt: at(-1) }, engagementPct: 2.5 }),
    post("p8", "demoli", { kind: "comment", text: "Commentaire LinkedIn fictif.", targetText: "Post LinkedIn fictif à commenter.", targetUrl: "https://linkedin.test/p/1" }),
    post("p9", "demoli", { kind: "reply", text: "Réponse LinkedIn fictive.", targetText: "Commentaire reçu fictif." }),
    post("p10", "demoli", { kind: "reply", text: "Réponse LinkedIn traitée.", status: "handled", targetText: "Commentaire fictif traité.", handledAt: at(-1) }),
    post("p11", "demoli", { kind: "reply", text: "Réponse LinkedIn rejetée.", status: "rejected", targetText: "Commentaire fictif rejeté." }),
    post("p12", "demo", { kind: "reply", text: "Réponse X de campagne fictive.", targetText: "Post cible fictif.", replyTo: "2000", campaignId: "c1", warnings: ["Avertissement fictif"] }),
    post("p13", "demo", { kind: "reply", text: "Réponse X envoyée fictive.", status: "published", publishedAt: at(-1), targetText: "Post cible fictif.", campaignId: "c1", tweetId: "10013" }),
    post("p14", "demo", { kind: "reply", text: "Réponse X rejetée fictive.", status: "rejected", targetText: "Post cible fictif.", campaignId: "c1" }),
    post("p15", "demo", { kind: "reddit_reply", text: "Brouillon Reddit fictif.", targetText: "Titre du fil fictif", targetUrl: "https://reddit.test/r/demosub/1", reddit: { sub: "demosub", warmup: true }, rationale: "Raison fictive.", warnings: ["Avertissement fictif"] }),
    // Reddit : brouillon sans réchauffement dans r/daddit (pastille de relecture), brouillon terminé avec lien du fil et lien de la réponse publiée.
    post("p22", "demo", { kind: "reddit_reply", text: "Réponse Reddit publiée fictive.\nDeuxième ligne fictive.", status: "handled", handledAt: at(-1), targetText: "Titre du fil fictif traité", targetUrl: "https://reddit.test/r/demosub/2", postUrn: "https://reddit.test/r/demosub/2/c/9", reddit: { sub: "demosub" } }),
    post("p23", "demo", { kind: "reddit_reply", text: "Brouillon Reddit fictif pour r/daddit.", targetText: "Autre titre de fil fictif", targetUrl: "https://reddit.test/r/daddit/3", reddit: { sub: "daddit", warmup: false } }),
    // Post figé sur l'Accueil (.qtile.fixed : validé, ni glissable ni campagne) + réponse de campagne planifiée (figée aussi).
    post("p16", "demo", { text: "Post validé fictif, figé dans la file.", status: "validated", scheduledAt: at(2), validatedBy: "Allan" }),
    post("p17", "demo", { kind: "reply", text: "Réponse de campagne planifiée fictive.", status: "scheduled", scheduledAt: at(3), targetText: "Post cible fictif.", replyTo: "2001", campaignId: "c1" }),
    // Contrôle : envoi incertain, retard X (compte actif), retard LinkedIn à publier à la main, retard sur compte en pause.
    post("p18", "demo", { text: "Post fictif à l'envoi incertain.", status: "uncertain", updatedAt: at(-1), error: "Envoi interrompu fictif : vérifiez sur le compte." }),
    post("p19", "demo", { text: "Post planifié fictif en retard.", status: "scheduled", scheduledAt: at(-1), error: "Erreur fictive d'envoi" }),
    post("p20", "demoli", { text: "Post LinkedIn fictif à publier à la main, en retard.", line: "perso", status: "manual", scheduledAt: at(-1) }),
    post("p21", "demopause", { text: "Post fictif en retard sur un compte en pause.", status: "scheduled", scheduledAt: at(-1) }),
  ];
  const idea = (id, status, n) => Object.assign({ id, account: "demo", title: "Idée fictive " + n, angle: "Angle fictif " + n + ".", why: "Intérêt fictif " + n + ".", status, createdAt: at(-n) }, status === "proposed" ? {} : { decidedAt: at(-n + 1) }, status === "drafted" ? { postId: "p1" } : {});
  const ideas = [idea("i1", "proposed", 5), idea("i2", "proposed", 4), idea("i3", "kept", 3), idea("i4", "drafted", 2), idea("i5", "dismissed", 1)];
  // Éléments Reddit : un fil à trier (corps multiligne), un fil gardé, un fil ignoré (non listé), un fil dont le brouillon est rédigé (non listé).
  const ritem = (id, status, o) => Object.assign({ id, account: "demo", source: "reddit:demosub", tweetId: "r" + id, url: "https://reddit.test/r/demosub/" + id, author: "auteur_fictif", text: "Titre du fil fictif " + id + "\nCorps fictif ligne un.\nCorps fictif ligne deux.", status, score: 0, fetchedAt: at(-1), postedAt: at(-1) }, o);
  const items = [ritem("ri1", "pending"), ritem("ri2", "kept"), ritem("ri3", "ignored"), ritem("ri4", "drafted"), ritem("ri5", "pending", { text: "Fil fictif sans corps", author: "" })];
  const data = { version: 3, settings: { effort: "medium", minGapMinutes: 60, triageMinScore: 6, maxItemsPerRun: 40, onboarded: true },
    accounts: [acc("demo", { sources: { changelog: "https://exemple.test/CHANGELOG.md", githubUser: "demo-fictif", news: true, newsPrompt: "Consigne fictive.", method: "Méthode fictive.", reddit: { subs: ["demosub"], keywords: ["mot-clé fictif"], warmup: true, domain: "exemple.test", childNames: ["Prénom fictif"] } }, watch: [{ id: "w1", kind: "user", value: "source_fictive", primary: true }, { id: "w2", kind: "user", value: "autre_fictive" }], goals: "Objectif fictif.", examples: ["Exemple fictif un", "Exemple fictif deux"], displayName: "Démo fictive", aiModel: "modèle-fictif", premium: true, autoTriage: true, ideas: { enabled: true, perRequest: 3, themes: ["thème fictif"] } }), acc("demoli", { platform: "linkedin", line: "perso", displayName: "Démo LinkedIn", weeklyCap: 3 }), acc("demopause", { paused: true, pausedAt: at(-2) })],
    posts, ideas, items, campaigns: [{ id: "c1", account: "demo", name: "Campagne fictive", active: true, repliesPerDay: 10, gapMinutes: 15, authorCooldown: 7, searchesPerDay: 12, pains: [{ id: "pa1", text: "Douleur fictive", searches: ["requête fictive"], solution: "Solution fictive", verifiedOn: "démo" }], createdAt: at(-4), searchesDone: 0 }],
    candidates: [], inbox: [], learnings: [], log: [], auth: {}, inboxState: {} };
  fs.mkdirSync(path.join(dir, "media"), { recursive: true, mode: 0o700 });
  fs.writeFileSync(path.join(dir, "data.json"), JSON.stringify(data), { mode: 0o600 });
  fs.writeFileSync(path.join(dir, "media", MEDIA), png());
}
if (args["write-fixture"]) { writeFixture(args["write-fixture"]); console.log("données fictives écrites dans " + args["write-fixture"]); process.exit(0) }

// ---- états rejoués : [nom, route, localStorage "xg.<clé>", clics préalables, scripts évalués dans la page avant les clics] ----
const OPEN = [["summary", true]], AT = [['[data-act="validate-at"]', true]];
const wz = (step, code) => ["wizard.start(" + step + ");" + (code || "") + "wizard.render()"];
const FAKEPOST = '{id:"w1",account:"demo",kind:"post",text:"Brouillon fictif de l\'assistant.",status:"draft",createdAt:"2026-01-01T10:00:00Z",updatedAt:"2026-01-01T10:00:00Z"}';
const WIZ = [
  ["assistant-1", "home", {}, [], wz(1)],
  ["assistant-1-test-ok", "home", {}, [], wz(1, 'wizard.w.test={ok:true,provider:wizard.w.provider,ms:1234,sample:"Texte fictif de test."};')],
  ["assistant-1-test-err", "home", {}, [], wz(1, 'wizard.w.test={ok:false,provider:wizard.w.provider,error:"Erreur fictive"};')],
  ["assistant-2-agentx", "home", {}, [], wz(2)],
  ["assistant-2-profil", "home", {}, [], wz(2, 'wizard.w.profile={screenName:"fictif",name:"Nom fictif",followersCount:1234,tweetsCount:567};')],
  ["assistant-2-xapi", "home", {}, [], wz(2, 'wizard.w.method="xapi";')],
  ["assistant-2-simulation", "home", {}, [], wz(2, 'wizard.w.method="dryrun";')],
  ["assistant-3", "home", {}, [], wz(3)],
  ["assistant-4", "home", {}, [], wz(4)],
  ["assistant-5", "home", {}, [], wz(5, 'wizard.w.watch=[{kind:"user",value:"source_fictive"},{kind:"search",value:"requête fictive"}];')],
  ["assistant-6", "home", {}, [], wz(6, 'wizard.w.saved={handle:"fictif"};wizard.w.drafts=[' + FAKEPOST + '];')],
];
const LIBAN = st => "S.accounts.find(a=>a.name==='demoli').backend='linkedin';S.linkedin=" + (st ? "{accounts:{demoli:{state:'" + st + "',daysLeft:3}}}" : "{accounts:{}}") + ";render()";
// Gabarits li-* : api() simulée (réponses fictives, aucune requête), clic réel sur le bouton du premier post LinkedIn, attente du rendu.
const LIACT = (act, vide) => "api=async p=>(" + JSON.stringify(vide ? { hooks: [], text: "Version fictive.", changes: [], chars: 10, hookChars: 5, tics: [], suggestions: [] } : { hooks: ["Accroche fictive un", "Accroche fictive deux"], text: "Version fictive proposée.\nSeconde ligne.", changes: ["Changement fictif un", "Changement fictif deux"], chars: 321, hookChars: 42, tics: [{ severity: "haute", rule: "Règle fictive", excerpt: "extrait fictif" }], suggestions: [{ area: "Zone fictive", advice: "Conseil fictif" }] }) + ");document.querySelector('[data-act=\"" + act + "\"]').click();new Promise(r=>setTimeout(r,500))";
const STATES = [
  ["home", "home", {}], ["queue", "queue", {}], ["queue-details", "queue", {}, OPEN], ["queue-validate-at", "queue", {}, AT],
  ["queue-demoli", "queue", { acc: "demoli" }, OPEN], ["calendar", "calendar", {}], ["published", "published", {}], ["watch", "watch", {}],
  ["comments-todo", "comments", { cf: "todo" }], ["comments-sent", "comments", { cf: "sent" }], ["comments-out", "comments", { cf: "out" }],
  ["replies-reply-todo", "replies", { rmode: "reply", rf: "todo" }], ["replies-comment-todo", "replies", { rmode: "comment", rf: "todo" }],
  ["replies-done", "replies", { rmode: "reply", rf: "done" }], ["replies-out", "replies", { rmode: "reply", rf: "out" }],
  ["compose", "compose", {}], ["compose-demoli", "compose", { acc: "demoli" }], ["control", "control", {}],
  ["settings", "settings", {}],
  // Formulaires de comptes (X et LinkedIn) ouverts : « Modifier » sur chaque carte, puis les blocs repliables (Sources, Affiner l'IA).
  ["compte", "settings", {}, [['[data-act="acc-toggle"]', true], ["details.tune > summary", true]]],
  // Assistant de démarrage (overlay) : une capture par étape (1 IA, 2 compte X sous ses 4 variantes, 3 voix, 4 rythme, 5 veille, 6 premier post), états fictifs posés dans wizard.w.
  ...WIZ,
  // Lot 11 : écran d'entrée (connexion, création du mot de passe : le serveur de rejeu est lancé avec --no-auth, les écrans sont donc rendus par appel direct de renderLogin()/renderSetup()), bannière LinkedIn (3 états posés dans S.linkedin), formulaire de campagne ouvert et nouvelle campagne, types de posts (Réglages et formulaire de compte), file de publication, calendrier, gabarits li-hooks / li-humanize / li-audit (api() simulée dans la page, puis clic réel sur le bouton).
  ["entree-connexion", "home", {}, [], ["renderLogin()"]], ["entree-creation", "home", {}, [], ["renderSetup()"]],
  ["li-bandeau-deconnecte", "home", {}, [], [LIBAN(null)]], ["li-bandeau-expire", "home", {}, [], [LIBAN("expired")]], ["li-bandeau-expire-bientot", "home", {}, [], [LIBAN("expiring")]],
  ["campagne-ouverte", "comments", { cf: "todo" }, [[".camp summary", true]]], ["campagne-nouvelle", "comments", { cf: "todo" }, [['[data-act="camp-new"]', true]]],
  ["types-reglages", "settings", {}], ["types-compte", "settings", {}, [['[data-act="acc-toggle"]', true]]], ["types-reglages-remplis", "settings", {}, [], ['S.settings.postTypes=[{key:"astuce",label:"Astuce fictive",goal:"Confiance",share:60,prompt:"Consigne fictive."},{key:"coulisses",label:"Coulisses fictives",goal:"Proximité",share:40,prompt:"Autre consigne."}];render()']],
  ["compose-types-remplis", "compose", {}, [], ['S.settings.postTypes=[{key:"astuce",label:"Astuce fictive",goal:"Confiance",share:60,prompt:"Consigne fictive."},{key:"coulisses",label:"Coulisses fictives",goal:"Proximité",share:40,prompt:"Autre consigne."}];render()']], ["compose-types-vides", "compose", {}],
  ["queue-filtre-ligne", "queue", { acc: "demoli", lineFilter: "perso" }, OPEN], ["calendar-filtre-ligne", "calendar", { acc: "demoli", lineFilter: "perso" }],
  ["li-accroches", "queue", { acc: "demoli" }, OPEN, [LIACT("li-hooks")]], ["li-humanizer", "queue", { acc: "demoli" }, OPEN, [LIACT("li-humanize")]], ["li-audit", "queue", { acc: "demoli" }, OPEN, [LIACT("li-audit")]],
  ["li-humanizer-sans-changement", "queue", { acc: "demoli" }, OPEN, [LIACT("li-humanize", true)]], ["li-audit-sans-suggestion", "queue", { acc: "demoli" }, OPEN, [LIACT("li-audit", true)]],
  // Vue Reddit : fils à trier et gardés (cartes d'éléments), brouillons en cours (réchauffement, r/daddit), publiées (lien du fil + lien de la réponse). rdAcc fixe le compte.
  ["reddit-fils", "reddit", { rdAcc: "demo", rdf: "items" }], ["reddit-brouillons", "reddit", { rdAcc: "demo", rdf: "drafts" }], ["reddit-publiees", "reddit", { rdAcc: "demo", rdf: "done" }],
];
const only = args.only ? new RegExp(args.only) : null;
const STRICT = "default-src 'self'; script-src 'self'; style-src 'self'; img-src 'self' data:; connect-src 'self'";

function load() {
  for (const m of ["puppeteer-core", "puppeteer"]) try { return require(m) } catch {}
  console.error("puppeteer-core (ou puppeteer) introuvable : l'installer hors du dépôt et pointer NODE_PATH dessus"); process.exit(2);
}
const sleep = ms => new Promise(r => setTimeout(r, ms));

// Nettoyage idempotent et synchrone : serveurs enfants, répertoires temporaires, navigateur. Appelé une seule fois quel que soit le chemin (succès, exception, process.exit, SIGINT, SIGTERM).
const procs = []; let browser = null, autoOut = null, keepOut = false, cleaned = false;
function cleanup() {
  if (cleaned) return; cleaned = true;
  try { browser?.process()?.kill("SIGTERM") } catch {}
  for (const x of procs) { try { x.child?.kill("SIGKILL") } catch {} try { fs.rmSync(x.home, { recursive: true, force: true }) } catch {} }
  try { if (autoOut && !keepOut) fs.rmSync(autoOut, { recursive: true, force: true }) } catch {} // dossier de captures créé par défaut : conservé seulement quand le rejeu est allé à son terme (keepOut)
}
process.on("exit", cleanup);
for (const [sig, code] of [["SIGINT", 130], ["SIGTERM", 143]]) process.on(sig, () => { cleanup(); process.exit(code) });

async function launch(bin, port) { // serveur local sur données fictives jetables ; enregistré dans procs dès sa création pour être nettoyé même en cas d'échec
  const home = fs.mkdtempSync(path.join(os.tmpdir(), "csp-rejeu-")), x = { child: null, home }; procs.push(x); writeFixture(home);
  let failed = null;
  x.child = cp.spawn(bin, ["serve", "--addr", "127.0.0.1:" + port, "--no-auth", "--no-scheduler"], { env: { PATH: process.env.PATH, XGROWTH_HOME: home }, stdio: "ignore" });
  x.child.on("error", e => { failed = e }); x.child.on("exit", c => { failed = failed || new Error("code " + c) });
  for (let i = 0; i < 50 && !failed; i++) { try { if ((await fetch(`http://127.0.0.1:${port}/`)).ok) return x } catch {} await sleep(200) }
  throw new Error("le serveur " + bin + " ne répond pas sur le port " + port + (failed ? " (" + failed.message + ")" : ""));
}

(async () => {
  let A = addr(args.a), B = addr(args.b);
  if (args["bin-a"] && args["bin-b"]) {
    const pa = 18400 + Math.floor(Math.random() * 500), pb = pa + 1000;
    await launch(args["bin-a"], pa); await launch(args["bin-b"], pb); A = "127.0.0.1:" + pa; B = "127.0.0.1:" + pb;
  }
  if (!A || !B || !local(A) || !local(B)) { console.error("deux adresses locales sont requises (--a/--b) ou --bin-a/--bin-b ; voir l'en-tête du script"); process.exit(2) }
  const out = args.out || (autoOut = fs.mkdtempSync(path.join(os.tmpdir(), "csp-rejeu-shots-"))); fs.mkdirSync(out, { recursive: true });
  const pup = load();
  const br = browser = await pup.launch({ executablePath: args.chrome || process.env.CHROME_PATH || undefined, args: ["--no-sandbox"], headless: true });
  const run = async (host, theme, strict, [name, view, ls, clicks, ev]) => {
    const p = await br.newPage(); await p.setViewport({ width: 1000, height: 1400 });
    const con = [], viol = [];
    p.on("console", m => con.push(m.type() + ": " + m.text().slice(0, 140))); p.on("pageerror", e => con.push("pageerror: " + String(e.message).slice(0, 140)));
    await p.evaluateOnNewDocument(() => document.addEventListener("securitypolicyviolation", e => (window.__v = window.__v || []).push(e.violatedDirective), true));
    if (strict) { // CSP stricte par interception du document : les en-têtes d'origine sont gardés, sauf la CSP
      await p.setRequestInterception(true);
      p.on("request", async r => {
        if (r.resourceType() !== "document") return r.continue();
        const resp = await fetch(r.url()), headers = {};
        resp.headers.forEach((v, k) => { if (!/^(content-security-policy|content-length|content-encoding|transfer-encoding)$/i.test(k)) headers[k] = v });
        r.respond({ status: resp.status, headers: { ...headers, "Content-Security-Policy": STRICT }, body: Buffer.from(await resp.arrayBuffer()) });
      });
    }
    await p.goto(`http://${host}/`);
    await p.evaluate((t, ls) => { localStorage.clear(); localStorage.setItem("xg.theme", t); for (const k in ls) localStorage.setItem("xg." + k, ls[k]) }, theme, ls);
    await p.goto(`http://${host}/#/${view}`); await p.reload({ waitUntil: "networkidle0" }); await sleep(600);
    for (const e of ev || []) await p.evaluate(e);
    for (const [sel, all] of clicks || []) for (const h of await p.$$(sel)) { await h.click().catch(() => {}); if (!all) break }
    await p.mouse.move(0, 0); await sleep(500); // pointeur hors des cartes : pas de survol (translateY) dans la capture
    const info = await p.evaluate(() => document.documentElement.dataset.theme + "/" + getComputedStyle(document.body).backgroundColor + "/cartes=" + document.querySelectorAll(".tweet").length + "/h1=" + (document.querySelector("h1") || {}).textContent);
    const v = (await p.evaluate(() => window.__v || [])).length;
    const attrs = await p.evaluate(() => document.querySelectorAll("[style]").length); // attributs style restants dans le DOM (déterministe)
    const consoleCsp = con.filter(l => /Content Security Policy|style-src/i.test(l)).length;
    let sha = "-";
    if (!strict) { const buf = await p.screenshot({ path: path.join(out, `${name}-${host.split(":")[1]}-${theme}.png`), fullPage: true }); sha = crypto.createHash("sha256").update(buf).digest("hex").slice(0, 16) }
    await p.close();
    return { info, sha, attrs, viol: Math.max(v, consoleCsp), console: con.filter(l => !/Content Security Policy|style-src/i.test(l)).length + (strict ? 0 : consoleCsp) };
  };
  let diff = 0, dirty = 0, n = 0;
  console.log("état | thème | captures A/B (sha256) | violations CSP stricte A → B | console A/B (mode normal)");
  for (const st of STATES) { if (only && !only.test(st[0])) continue;
    for (const theme of ["light", "dark"]) {
      const na = await run(A, theme, false, st), nb = await run(B, theme, false, st), sa = await run(A, theme, true, st), sb = await run(B, theme, true, st);
      const same = na.sha === nb.sha && na.info === nb.info; n++;
      if (!same) diff++; if (na.console || nb.console) dirty++;
      console.log([st[0], theme, na.sha + "/" + nb.sha + (same ? " IDENTIQUE" : " DIFFÉRENT"), sa.viol + " → " + sb.viol + " (style=\"\" DOM " + na.attrs + " → " + nb.attrs + ")", na.console + "/" + nb.console, nb.info].join(" | "));
    } }
  // Contrôle hash piégé (a11y KB-1) : garde de NON-RÉGRESSION. L'adresse piégée ne doit casser ni la page ni le lien d'évitement.
  // L'injection de HTML est empêchée par esc() dans web/app.js (gabarit du lien d'évitement) ; elle n'est PAS démontrable en Chromium
  // (le fragment est percent-encodé : " < > deviennent %22 %3C %3E). Ce contrôle ne détecte donc pas l'absence d'esc() : il passe aussi sans.
  let trap = 0;
  for (const payload of ['"><b id=x>', 'x" onfocus="window.__x=1" autofocus x="', "<img id=x src=x>"]) {
    const p = await br.newPage(); await p.goto(`http://${B}/`);
    await p.evaluate(h => { location.hash = h }, "#/" + payload); await p.reload({ waitUntil: "networkidle0" }); await sleep(400);
    const res = await p.evaluate(() => { const s = document.querySelector("a.skip[data-skip]"); if (s) s.click(); return { injected: document.querySelectorAll("#x").length + (window.__x ? 1 : 0), skip: !!s, focused: !!document.activeElement && document.activeElement.id === "view" } });
    const ok = res.injected === 0 && res.skip && res.focused; if (!ok) trap++;
    console.log(`hash piégé ${JSON.stringify(payload)} | #x=${res.injected} lien=${res.skip} focus=#view:${res.focused} | ${ok ? "OK" : "ÉCHEC"}`);
    await p.close();
  }
  // Adresse piégée dans l'assistant : guillemets/chevrons dans le modèle, le nom/handle du profil X et la cible suivie. Rien ne doit devenir élément ni attribut.
  {
    const p = await br.newPage(); await p.goto(`http://${B}/`);
    await p.evaluate(() => { localStorage.clear(); location.hash = "#/home" }); await p.reload({ waitUntil: "networkidle0" }); await sleep(400);
    const res = await p.evaluate(() => {
      const T = '"><img id=x src=x onerror="window.__x=1"> \'onfocus=\'window.__x=1\' x=\'';
      let bad = 0;
      for (const step of [1, 2, 5, 6]) {
        wizard.start(step); Object.assign(wizard.w, { model: T, handle: T, tokenEnv: T, profile: { screenName: T, name: T, followersCount: 1, tweetsCount: 1 }, watch: [{ kind: "user", value: T }], saved: { handle: T }, drafts: null }); wizard.render();
        bad += document.querySelectorAll("#x, [onfocus], [onerror]").length + (window.__x ? 1 : 0);
      }
      wizard.start(2); wizard.w.profile = { screenName: T, name: T, followersCount: 1, tweetsCount: 1 }; wizard.render();
      bad += document.querySelectorAll("#x, [onfocus], [onerror]").length;
      return bad;
    });
    if (res) trap++;
    console.log(`assistant piégé (modèle, profil, handle, cible) | éléments/attributs injectés=${res} | ${res ? "ÉCHEC" : "OK"}`);
    await p.close();
  }
  // Lot 11 : adresse piégée dans le formulaire de campagne (id, nom, compte, notes, douleurs), les types de posts, les accroches / version / suggestions li-* (api simulée) et la bannière LinkedIn. Rien ne doit devenir élément ni attribut.
  {
    const p = await br.newPage(); await p.goto(`http://${B}/`);
    await p.evaluate(() => { localStorage.clear(); location.hash = "#/queue" }); await p.reload({ waitUntil: "networkidle0" }); await sleep(400);
    const res = await p.evaluate(async () => {
      const T = '"><img id=x src=x onerror="window.__x=1"> \'onfocus=\'window.__x=1\' x=\'';
      const count = () => document.querySelectorAll("#x, [onfocus], [onerror]").length + (window.__x ? 1 : 0);
      let bad = 0;
      document.body.insertAdjacentHTML("beforeend", "<div id=zone>" + campaignForm({ id: T, name: T, account: T, notes: T, hours: T, pains: [{ id: T, text: T, searches: [T], solution: T, verifiedOn: T }] }) + campaignForm(null) + typesEditor([{ key: T, label: T, goal: T, share: 1, prompt: T }], "Vide fictif") + "</div>");
      bad += count(); document.getElementById("zone").remove();
      S.accounts.push({ name: T, displayName: T, handle: T, platform: "linkedin", backend: "linkedin" }); S.linkedin = { accounts: {} };
      document.body.insertAdjacentHTML("beforeend", "<div id=zone>" + liBanner() + "</div>"); bad += count(); document.getElementById("zone").remove(); S.accounts.pop();
      api = async () => ({ hooks: [T], text: T, changes: [T], chars: 1, hookChars: 1, tics: [], suggestions: [{ area: T, advice: T }] });
      document.body.insertAdjacentHTML("beforeend", `<div id=zone><div data-li-out="${esc(T)}"></div></div>`);
      for (const act of ["li-hooks", "li-humanize", "li-audit"]) {
        document.body.insertAdjacentHTML("beforeend", `<button id=zb data-act="${act}" data-id="${esc(T)}"></button>`); document.getElementById("zb").click(); await new Promise(r => setTimeout(r, 400)); document.getElementById("zb").remove(); bad += count();
      }
      return bad;
    });
    if (res) trap++;
    console.log(`lot 11 piégé (campagne, types, bannière LinkedIn, li-accroches/humanizer/audit) | éléments/attributs injectés=${res} | ${res ? "ÉCHEC" : "OK"}`);
    await p.close();
  }
  // Défense en profondeur : identifiants (posts, idées, retours, réponses, éléments Reddit/X) piégés dans les attributs data-* des vues File, Idées, Retours, Réponses, Reddit et Veille. Rien ne doit devenir élément ni attribut.
  {
    const p = await br.newPage(); await p.goto(`http://${B}/`);
    await p.evaluate(() => { localStorage.clear(); location.hash = "#/queue" }); await p.reload({ waitUntil: "networkidle0" }); await sleep(400);
    const res = await p.evaluate(() => {
      const T1 = '"><img id=x src=x onerror="window.__x=1"> \'data-evil=\'1\' x=\'', T2 = '" style="x', out = [];
      const count = () => document.querySelectorAll("#x, [onerror], [data-evil], [style='x']").length + (window.__x ? 1 : 0);
      const zone = html => { document.body.insertAdjacentHTML("beforeend", "<div id=zone>" + html + "</div>"); const c = count(); document.getElementById("zone").remove(); return c };
      const view = (name, fn) => { const v = document.createElement("div"); document.body.append(v); try { fn(v); const c = count(); out.push([name, c]) } catch (e) { out.push([name + " (erreur " + e.message + ")", 1]) } v.remove() };
      for (const T of [T1, T2]) {
        const acc = S.accounts[0]?.name || "demo";
        const post = { id: T, account: acc, kind: "post", status: "draft", text: "Texte fictif", mediaAlt: "", history: [{ at: Date.now(), text: "v1", feedback: "x" }], created: Date.now() };
        for (const mode of ["edit", "hand", "planned", "view"]) out.push(["File tweetCard " + mode, zone(tweetCard({ ...post, status: mode === "planned" ? "scheduled" : "draft", scheduledAt: Date.now() + 36e5, kind: mode === "hand" ? "reply" : "post" }, mode))]);
        out.push(["File queueTile", zone(queueTile({ ...post, status: "scheduled", scheduledAt: Date.now() + 36e5 }))]);
        out.push(["Reddit brouillon", zone(redditDraftCard({ ...post, kind: "reddit_reply", reddit: { sub: "demosub" }, targetUrl: "https://reddit.test/r/x/1" }))]);
        out.push(["Reddit fil", zone(redditItemCard({ id: T, account: acc, source: "reddit:demosub", tweetId: "r1", url: "https://reddit.test/r/x/1", author: "a", text: "Titre", status: "pending" }))]);
        const save = { ideas: S.ideas, items: S.items, learnings: S.learnings, inboxState: S.inboxState, posts: S.posts };
        S.ideas = [{ id: T, account: acc, title: "Idée", status: "proposed", createdAt: Date.now() }, { id: T, account: acc, title: "Idée", status: "kept", createdAt: Date.now() }];
        view("Idées", vQueue);
        S.learnings = [{ id: T, account: acc, source: "reject", text: "Retour", category: "tone", createdAt: Date.now() }];
        out.push(["Retours", zone(feedbackList())]);
        S.items = [{ id: T, account: acc, source: "x:watch", tweetId: "123", author: "a", text: "Texte", status: "pending", fetchedAt: Date.now(), postedAt: Date.now() }, { id: T, account: acc, source: "x:watch", tweetId: "124", author: "a", text: "Texte", status: "kept", fetchedAt: Date.now(), postedAt: Date.now() }];
        view("Veille", vWatch);
        S.inboxState = [{ account: acc, entries: [{ id: T, author: "a", text: "Texte", postText: "Post", status: "todo", createdAt: Date.now() }] }];
        view("Réponses", vInbox);
        Object.assign(S, save);
      }
      return out;
    });
    const bad = res.filter(r => r[1]); if (bad.length) trap++;
    console.log(`id piégés dans les attributs data-* (File, Idées, Retours, Réponses, Reddit, Veille) : ${res.length} rendus | éléments/attributs injectés=${bad.map(r => r[0] + ":" + r[1]).join(", ") || 0} | ${bad.length ? "ÉCHEC" : "OK"}`);
    await p.close();
  }
  await br.close(); keepOut = true; cleanup();
  console.log(`paires : ${n}, différentes : ${diff}, consoles non vides : ${dirty} ; captures dans ${out}`);
  process.exit(diff || dirty || trap ? 1 : 0);
})().catch(e => { console.error(e); process.exitCode = 2; cleanup(); process.exit(2) });
