"use strict";
// node --test web/adds.test.js : les champs qui ajoutent un élément (Veille, Reddit, Réponses, Créer) gardent leur saisie
// quand une autre action redessine l'écran, et ne créent jamais de doublon (KIN-1738).
// On compare deux nœuds avec assert.ok(a === b), jamais assert.equal : un échec afficherait tout le faux DOM.
const test = require("node:test");
const assert = require("node:assert/strict");
const { loadStudio } = require("../scripts/minidom.js");

const settle = async () => { for (let i = 0; i < 8; i++) await new Promise(r => setImmediate(r)) };
const deferred = () => { let resolve; const promise = new Promise(r => { resolve = r }); return { promise, resolve } };
const UNSURE = /n'a pas confirmé l'action/;
const at = "2026-01-01T10:00:00Z", FIL = "https://www.reddit.com/r/exemple/comments/abc/titre/", LI_URL = "https://www.linkedin.com/feed/update/1";

// Routes à identifiant (requests.go) : une demande répétée rend la première réponse, sans second travail. « made » compte
// les travaux faits. hooks[url] retient la réponse après le travail, hooks[url].before la refuse avant ; hooks.state, celle
// du rechargement. lost : la réponse n'arrive pas.
const ONCE = ["/api/reddit/add-url", "/api/reply-draft", "/api/reply", "/api/write"];
function open(route, local = {}) {
  const hooks = {}, sent = [], made = [], kept = new Map(), server = {
    accounts: [...["alice", "bob"].map(name => ({ name, handle: name, backend: "agentx", timezone: "Europe/Paris", watch: [], sources: { reddit: { subs: ["exemple"] } } })),
      ...["li", "li2", "li3"].map(name => ({ name, handle: name, platform: "linkedin", line: "perso", backend: "manual", timezone: "Europe/Paris", watch: [] }))],
    posts: [], learnings: [], rules: [], log: [], calendar: [], settings: {}, ai: { provider: "claude-code", model: "" },
    items: [{ id: "i1", account: "alice", source: "watch:user:source", tweetId: "1", url: "https://x.com/source/status/1", text: "contenu", status: "pending", fetchedAt: at },
      { id: "i2", account: "alice", source: "reddit:exemple", url: FIL, text: "un fil", status: "pending", fetchedAt: at }],
    ideas: [{ id: "d1", account: "alice", title: "Idée", angle: "a", why: "w", status: "proposed", createdAt: at }],
  };
  const work = (url, b) => {
    made.push(url);
    const id = "n" + made.length, post = o => { const p = { id, account: b.account, text: "écrit par l'IA", status: "draft", version: 1, createdAt: at, ...o }; server.posts.push(p); return p };
    if (url === "/api/watch") server.accounts.find(a => a.name === b.account).watch.push({ id, kind: b.kind, value: b.value });
    if (url === "/api/items") {
      server.items.push({ id, account: b.account, source: "manual", url: b.ref, text: "post ajouté", status: "pending", fetchedAt: at });
      return { existing: !!hooks.existing };
    }
    if (url === "/api/reddit/add-url") return hooks.draftError ? { draftError: hooks.draftError } : { existing: !!hooks.existing, post: post({ kind: "reddit_reply", reddit: { sub: "exemple" } }) };
    if (url === "/api/reply-draft") return post({ kind: b.comment ? "comment" : "reply" });
    if (url === "/api/reply") return post({ kind: b.quote ? "quote" : "reply" });
    if (url === "/api/write") return post({ text: b.text });
    return {};
  };
  const app = loadStudio({
    hash: "#/" + route, names: ["render", "poll", "location", "store"],
    fetch: async (url, opt = {}) => {
      const reply = (data, status = 200) => ({ status, json: async () => ({ ok: status === 200, data, error: { message: data } }) });
      if (url === "/api/state") { const s = structuredClone(server); if (await hooks.state?.()) return { status: 504, json: async () => { throw new SyntaxError("<") } }; return reply(s) }
      if (opt.method !== "POST") return reply(url.startsWith("/api/providers") ? [] : {});
      if (url === "/api/watch/seen") return reply({});
      const media = url.endsWith("/media-file"), body = media ? opt.body : JSON.parse(opt.body), id = opt.headers["X-XGrowth-Request"];
      sent.push({ url, body, id });
      if (hooks[url]?.before) { const { before, say } = hooks[url]; await before(); return reply(say || "refusé", 400) }
      let data;
      if (ONCE.includes(url) && kept.has(id)) data = kept.get(id);
      else { data = structuredClone(work(url, body)); if (id) kept.set(id, data) }
      const lost = hooks.lost;
      hooks.lost = null;
      await hooks[media ? "media" : url]?.();
      return lost ? lost() : reply(data);
    },
  });
  app.document.hidden = false;
  app.setState(structuredClone(server), []);
  for (const [k, v] of Object.entries(local)) app.store.set(k, v);
  app.render();
  const d = app.document, $ = s => d.querySelector(s);
  const s = {
    ...app, d, $, server, hooks, sent, made,
    get: sel => { const el = $(sel); assert.ok(el, sel + " est à l'écran"); return el.classList.contains("seg") ? (e => e.dataset.k || e.dataset.m)(el.querySelector(".on")) : el.type === "file" ? el.files?.[0] : el.value },
    set(sel, v) {
      const el = $(sel); assert.ok(el, sel + " est à l'écran");
      if (el.classList.contains("seg")) return el.querySelectorAll("button").find(b => (b.dataset.k || b.dataset.m) === v).onclick();
      if (el.type === "file") el.files = [v]; else { el.focus(); el.value = v }
      d.dispatch(el, "input"); el.onchange?.({ target: el });
    },
    fill(values) { for (const [sel, v] of Object.entries(values)) s.set(sel, v); d._active = null },
    values: sels => Object.fromEntries(sels.map(sel => [sel, s.get(sel)])),
    click: sel => { const b = $(sel); assert.ok(b, sel + " est à l'écran"); return (b.onclick ? Promise.resolve(b.onclick()) : d.click(b).done).catch(() => {}).then(settle) },
    context(v) { const el = $("#ctx-acc"); el.value = v; d.dispatch(el, "change") },
    leave() { for (const r of ["home", route]) { app.location.hash = "#/" + r; app.render() } },
    ok: () => d.querySelectorAll("#toasts-polite .toast-msg").map(t => t.textContent),
    errors: () => d.querySelectorAll(".toast.err .toast-msg").map(t => t.textContent),
  };
  return s;
}

const IMAGE = { name: "photo.png", size: 10 };
// main : le champ d'ajout ; values : la saisie ; blank : le formulaire neuf ; body : ce qui part ; tab : un filtre du même
// écran ; act : une action qui recharge ; again : la même demande retapée ne crée rien de plus
const FORMS = [
  { name: "Veille, cible à suivre", route: "watch", url: "/api/watch", button: '[data-act="watch-add"]', main: "#wv", tab: '[data-act="wf"][data-f="all"]', act: '[data-act="item-st"]',
    values: { "#wk": "search", "#wv": "agents IA", "#we": "240", "#wacc": "bob" }, blank: { "#wk": "user", "#wv": "", "#we": "60", "#wacc": "alice" }, body: { account: "bob", kind: "search", value: "agents IA", every: 240 }, done: "Ajouté à la veille" },
  { name: "Veille, post précis", route: "watch", url: "/api/items", button: '[data-act="item-add"]', main: "#iref", tab: '[data-act="wf"][data-f="all"]', act: '[data-act="item-st"]',
    values: { "#iref": "https://x.com/a/status/2" }, blank: { "#iref": "" }, body: { account: "alice", ref: "https://x.com/a/status/2" }, done: "Ajouté" },
  { name: "Reddit, lien du fil", route: "reddit",url: "/api/reddit/add-url", button: '[data-act="reddit-add-url"]', main: "#rd-url", tab: '[data-act="reddit-tab"][data-f="done"]', act: '[data-act="src-save"]',
    values: { "#rd-url": FIL }, blank: { "#rd-url": "" }, wait: "Lecture et écriture…", body: { account: "alice", url: FIL, draft: true }, done: "Fil ajouté et brouillon prêt" },
  { name: "Réponses, texte et lien du post", route: "replies", url: "/api/reply-draft", button: '[data-act="li-reply-draft"]', main: "#rp-target", tab: '#rf [data-f="done"]', act: null,
    values: { "#rp-mode": "comment", "#rp-target": "un post", "#rp-url": LI_URL }, blank: { "#rp-target": "", "#rp-url": "" }, wait: "Écriture…", body: { account: "li", target: "un post", url: LI_URL, comment: true }, done: "Brouillon ajouté : copiez-le puis postez-le vous-même" },
  { name: "Créer, lien du post X", route: "compose", url: "/api/reply", button: '[data-act="mk-quote"]', other: '[data-act="mk-reply"]', main: "#ref", tab: null, act: '[data-act="idea-keep"]',
    values: { "#ref": "https://x.com/a/status/1" }, blank: { "#ref": "" }, wait: "Écriture…", body: { account: "alice", ref: "https://x.com/a/status/1", quote: true }, done: "Citation ajoutée à « À valider »" },
  { name: "Créer, texte du post", route: "compose", url: "/api/write", button: '[data-act="manual"]', main: "#manual", tab: null, act: '[data-act="idea-keep"]',
    values: { "#manual": "mon post", "#media": IMAGE }, blank: { "#manual": "", "#media": undefined }, body: { account: "alice", text: "mon post" }, done: "Ajouté à la file" },
];

for (const c of FORMS) {
  const fields = Object.keys(c.values), forms = app => app.d.querySelectorAll("[data-create]").filter(f => f.contains(app.$(c.main)));
  const works = app => app.made.filter(u => u === c.url).length;
  // un autre bouton du même écran redessine tout : un filtre s'il y en a un, sinon une action qui recharge l'état
  const redraw = async app => { const view = app.$("#view"); await app.click(c.tab || c.act); assert.ok(app.$("#view") !== view, "l'écran a été redessiné") };
  const start = () => {
    const app = open(c.route);
    app.fill(c.values);
    app.$(c.button).focus();
    return { app, send: () => app.click(c.button) };
  };
  const pending = async (app, send, hook = c.url) => { const gate = deferred(); app.hooks[hook] = hook === c.url && app.hooks.no ? { before: () => gate.promise } : () => gate.promise; const done = send(); await settle(); return async () => { gate.resolve(); app.hooks[hook] = null; await done; await settle() } };
  const waiting = (app, on) => {
    const b = app.$(c.button), state = on ? "true" : null;
    assert.deepEqual([b.getAttribute("aria-disabled"), b.getAttribute("aria-busy"), b.innerHTML.includes("spin")], [state, state, on]);
    if (on && c.wait) assert.ok(b.textContent.includes(c.wait), "le bouton dit ce qui se passe");
    if (c.other) assert.equal(app.$(c.other).getAttribute("aria-disabled"), state, "l'autre bouton attend aussi");
    for (const sel of [...fields, ...{ watch: [], reddit: ["#rd-acc"], replies: ["#rp-acc"] }[c.route] || []]) {
      const el = app.$(sel), was = app.get(sel);
      assert.ok(!el.disabled, sel + " garderait le focus");
      if (el.classList.contains("seg")) {
        if (on) for (const x of el.querySelectorAll("button")) { assert.equal(x.getAttribute("aria-disabled"), "true"); x.onclick(); assert.equal(app.get(sel), was, sel + " refuse le clic") }
        else assert.ok(el.querySelectorAll("button").every(x => !x.hasAttribute("aria-disabled")), sel);
      } else if (el.tagName === "SELECT") {
        const all = el.querySelectorAll("option"), free = all.filter(o => !o.disabled);
        assert.deepEqual(free.map(o => o.getAttribute("value")), on ? [was] : all.map(o => o.getAttribute("value")), sel);
      } else if (el.type === "file") assert.equal(app.d.click(el).defaultPrevented, on, sel);
      else assert.equal(!!el.readOnly, on, sel);
    }
  };

  test(`${c.name} : la saisie reste après un filtre, une action et la mise à jour automatique, puis part entière`, async () => {
    const { app, send } = start();
    assert.equal(forms(app).length, 1);
    for (const sel of [c.tab, c.act].filter(Boolean)) for (let i = 0; i < 2; i++) {
      const view = app.$("#view");
      if (app.$(sel)) await app.click(sel); else app.render();
      assert.ok(app.$("#view") !== view);
      assert.deepEqual(app.values(fields), c.values);
      waiting(app, false);
    }
    app.d._active = null;
    const view = app.$("#view");
    await app.poll();
    assert.ok(app.$("#view") === view, "la mise à jour automatique attend");
    await send();
    assert.deepEqual(app.sent.filter(x => x.url === c.url).map(x => x.body), [c.body]);
    assert.equal(works(app), 1);
    assert.deepEqual(app.values(Object.keys(c.blank)), c.blank);
    assert.ok(app.ok().includes(c.done));
    app.render();
    assert.deepEqual(app.values(Object.keys(c.blank)), c.blank, "la saisie ne revient pas");
  });

  test(`${c.name} : le curseur reste dans le champ après un rendu`, async () => {
    const app = open(c.route), typed = c.values[c.main];
    app.set(c.main, typed);
    app.$(c.main).setSelectionRange(2, 5, "backward");
    app.render();
    const el = app.$(c.main);
    assert.ok(app.d.activeElement === el);
    assert.deepEqual([el.value, el.selectionStart, el.selectionEnd, el.selectionDirection], [typed, 2, 5, "backward"]);
  });

  test(`${c.name}, envoi en cours : verrouillé dès le clic et après un rendu, focus gardé, un seul envoi`, async () => {
    const { app, send } = start(), release = await pending(app, send);
    for (let i = 0; i < 3; i++) {
      assert.deepEqual(app.values(fields), c.values);
      waiting(app, true);
      assert.ok(app.d.activeElement === app.$(c.button), "le focus reste sur le bouton");
      await send();
      app.render();
    }
    await redraw(app);
    assert.deepEqual(app.values(fields), c.values);
    waiting(app, true);
    await release();
    assert.equal(app.sent.filter(x => x.url === c.url).length, 1);
    assert.equal(works(app), 1);
    assert.deepEqual(app.values(Object.keys(c.blank)), c.blank);
    waiting(app, false);
    assert.deepEqual(app.errors(), []);
  });

  for (const redrawn of [false, true]) test(`${c.name}, refus lu${redrawn ? " après un rendu" : ""} : saisie, champs et bouton sont rendus`, async () => {
    const { app, send } = start();
    app.hooks.no = true;
    const release = await pending(app, send);
    app.hooks.no = false;
    if (redrawn) await redraw(app);
    waiting(app, true);
    await release();
    assert.deepEqual(app.errors(), ["refusé"]);
    for (let i = 0; i < 2; i++) {
      assert.deepEqual(app.values(fields), c.values);
      waiting(app, false);
      await redraw(app);
    }
    // tout se modifie encore, barre de choix comprise, et l'envoi suivant est une nouvelle demande
    if (app.$("#wk")) { app.set("#wk", "user"); assert.equal(app.$("#wv").placeholder, "@handle à suivre"); app.set("#wk", "search") }
    assert.equal(works(app), 0);
    await send();
    assert.equal(works(app), 1);
    const [a, b] = app.sent.filter(x => x.url === c.url);
    if (a.id) assert.notEqual(a.id, b.id);
    assert.deepEqual(app.values(Object.keys(c.blank)), c.blank);
  });

  test(`${c.name}, ajout accepté : la saisie ne revient ni pendant le rechargement, ni après son échec`, async () => {
    const { app, send } = start(), release = await pending(app, send, "state");
    waiting(app, true);
    app.render();
    assert.deepEqual(app.values(Object.keys(c.blank)), c.blank);
    await release();
    assert.deepEqual(app.values(Object.keys(c.blank)), c.blank);

    const two = start();
    two.app.hooks.state = () => true;
    await two.send();
    assert.match(two.app.errors().join(), /Le serveur ne répond pas/);
    assert.ok(two.app.ok().includes(c.done), "l'ajout est annoncé quand même");
    assert.deepEqual(two.app.values(Object.keys(c.blank)), c.blank, "vidé aussitôt : un second clic ne renvoie rien");
    waiting(two.app, false);
    two.app.hooks.state = null;
    await redraw(two.app);
    assert.deepEqual(two.app.values(Object.keys(c.blank)), c.blank);
    assert.deepEqual([works(app), works(two.app)], [1, 1]);
  });

  for (const [how, lost] of [["connexion coupée", () => { throw new TypeError("Failed to fetch") }], ["relais en échec", () => ({ status: 504, json: async () => { throw new SyntaxError("<") } })]]) for (const redrawn of [false, true]) {
    test(`${c.name}, réponse perdue (${how}${redrawn ? ", après un rendu" : ""}) : le rendu suivant ne repose pas la saisie`, async () => {
      const { app, send } = start();
      app.hooks.lost = lost;
      const release = await pending(app, send);
      if (redrawn) await redraw(app);
      await release();
      assert.match(app.errors().join(), UNSURE);
      assert.deepEqual(app.values(fields), c.values, "elle reste à l'écran tant que rien ne le redessine");
      waiting(app, false);
      await redraw(app);
      assert.deepEqual(app.values(Object.keys(c.blank)), c.blank);
      assert.equal(works(app), 1);
    });
  }

  // KIN-1646 : la même demande porte le même identifiant, le serveur ne la traite qu'une fois
  if (ONCE.includes(c.url)) for (const redrawn of [false, true]) test(`${c.name}, réponse perdue, ${redrawn ? "écran redessiné et même saisie retapée" : "second clic"} : même identifiant, un seul appel à l'IA`, async () => {
    const { app, send } = start();
    app.hooks.lost = () => { throw new TypeError("Failed to fetch") };
    await send();
    if (redrawn) { await redraw(app); app.fill(c.values) }
    await send();
    const [a, b] = app.sent.filter(x => x.url === c.url);
    assert.match(a.id, /^[0-9a-f]{32}$/);
    assert.deepEqual(b, a);
    assert.equal(works(app), 1);
    assert.ok(app.ok().includes(c.done));
    assert.deepEqual(app.values(Object.keys(c.blank)), c.blank);
  });

  test(`${c.name}, réponse perdue puis autre saisie : la nouvelle reste après un rendu, avec ses choix`, async () => {
    const { app, send } = start();
    app.hooks.lost = () => { throw new TypeError("Failed to fetch") };
    await send();
    app.set(c.main, "autre saisie");
    app.d._active = null;
    await redraw(app);
    // les autres textes envoyés ne reviennent pas ; les choix, eux, suivent la nouvelle saisie
    assert.deepEqual(app.values(fields), { ...c.values, ...c.route === "replies" && { "#rp-url": "" }, ...c.main === "#manual" && { "#media": undefined }, [c.main]: "autre saisie" });
  });

  test(`${c.name} : quitter l'écran oublie la saisie, même pendant l'envoi, et le retour montre un formulaire neuf`, async () => {
    const { app, send } = start();
    app.leave();
    assert.deepEqual(app.values(Object.keys(c.blank)), c.blank);
    app.fill(c.values);
    const release = await pending(app, send);
    app.leave();
    assert.deepEqual(app.values(Object.keys(c.blank)), c.blank);
    waiting(app, false);
    await release();
    assert.deepEqual(app.values(Object.keys(c.blank)), c.blank);
    assert.equal(works(app), 1);
  });
}

// ---- ajout accepté, rechargement en échec (KIN-1759) : l'écran dit que l'élément est ajouté
for (const c of FORMS) test(`${c.name}, ajout accepté puis rechargement en échec : le message qui reste dit que c'est ajouté`, async () => {
  const app = open(c.route);
  app.fill(c.values);
  app.hooks.state = () => true;
  await app.click(c.button);
  assert.equal(app.errors().length, 1);
  assert.ok(app.errors()[0].startsWith(c.done + ". Le serveur ne répond pas pour recharger l'écran : ne refaites pas la saisie"), app.errors()[0]);
  assert.doesNotMatch(app.errors()[0], /Votre texte est conservé/);
});

test("Veille, post déjà là : l'écran le dit", async () => {
  const app = open("watch");
  app.hooks.existing = true;
  app.fill({ "#iref": "https://x.com/a/status/2" });
  await app.click('[data-act="item-add"]');
  assert.deepEqual(app.ok(), ["Ce post est déjà dans la veille"]);
});

test("Veille, post précis : il part sur le compte choisi dans la liste au moment du clic", async () => {
  const app = open("watch");
  app.fill({ "#iref": "https://x.com/a/status/2" });
  await app.click('[data-act="wf"][data-f="all"]');
  app.fill({ "#wacc": "bob" });
  await app.click('[data-act="item-add"]');
  assert.equal(app.sent.at(-1).body.account, "bob");
});

// ---- les trois gardes de #178 sans test
test("Ajout accepté pendant une saisie d'accent : le formulaire ne se vide qu'à sa fin", async () => {
  const app = open("watch"), gate = deferred();
  app.fill({ "#wv": "cible" });
  app.hooks.state = async () => { await gate.promise; return true }; // rechargement en échec : reste le rendu de create
  const done = app.click('[data-act="watch-add"]');
  await settle();
  const field = app.$("#iref"), view = app.$("#view");
  field.focus();
  app.d.dispatch(field, "compositionstart");
  gate.resolve(); await settle();
  assert.ok(app.$("#view") === view, "rien n'est redessiné pendant la composition");
  app.d.dispatch(field, "compositionend");
  await done; await settle();
  assert.ok(app.$("#view") !== view);
  assert.equal(app.get("#wv"), "");
});

for (const [name, button, values, url] of [
  ["texte du post", '[data-act="manual"]', { "#manual": "mon post", "#media": IMAGE }, "/api/write"], // #media : le faux DOM n'a pas de liste vide
  ["réponse", '[data-act="mk-reply"]', { "#ref": "https://x.com/a/status/1" }, "/api/reply"],
  ["citation", '[data-act="mk-quote"]', { "#ref": "https://x.com/a/status/1" }, "/api/reply"],
]) test(`Créer, ${name} : part sur le compte affiché au moment du clic`, async () => {
  const app = open("compose", { acc: "alice" });
  app.fill(values);
  app.context("bob"); // changé après la saisie, sans nouvelle frappe
  await app.click(button);
  assert.equal(app.sent.find(x => x.url === url).body.account, "bob");
});

// ---- comptes et choix
test("Veille et Réponses : le compte choisi dans l'ajout reste après un filtre, et suit un changement du compte affiché", async () => {
  for (const [route, sel, main, tab, chosen, shown, third] of [["watch", "#wacc", "#wv", '[data-act="wf"][data-f="all"]', "bob", "alice", "li"], ["replies", "#rp-acc", "#rp-target", '#rf [data-f="done"]', "li2", "li", "li3"]]) {
    const app = open(route, { acc: shown });
    app.fill({ [sel]: chosen, [main]: "texte" });
    await app.click(tab);
    assert.deepEqual([app.get(sel), app.get(main)], [chosen, "texte"]);
    for (const other of [third, shown]) {
      app.context(other);
      assert.deepEqual([app.get(sel), app.get(main)], [other, "texte"], "le texte reste, le compte est celui affiché");
    }
  }
});

test("Reddit : changer de compte dans la liste garde le lien, qui part pour le nouveau compte", async () => {
  const app = open("reddit");
  app.fill({ "#rd-url": FIL, "#rd-acc": "bob" });
  assert.equal(app.get("#rd-url"), FIL);
  await app.click('[data-act="reddit-add-url"]');
  assert.equal(app.sent.at(-1).body.account, "bob");
});

test("Réponses : passer de « répondre » à « commenter » garde le texte et le lien, qui partent dans le nouveau mode", async () => {
  const app = open("replies");
  app.fill({ "#rp-target": "un post", "#rp-url": LI_URL });
  app.set("#rp-mode", "comment");
  assert.deepEqual(app.values(["#rp-mode", "#rp-target", "#rp-url"]), { "#rp-mode": "comment", "#rp-target": "un post", "#rp-url": LI_URL });
  await app.click('[data-act="li-reply-draft"]');
  assert.equal(app.sent.at(-1).body.comment, true);
});

test("Veille : un choix seul, sans texte, reste et ne retient pas la mise à jour automatique", async () => {
  const app = open("watch");
  await settle(); // l'enregistrement de la visite est fini
  app.set("#wk", "search");
  app.fill({ "#wacc": "bob", "#we": "240" });
  app.render();
  const view = app.$("#view");
  await app.poll();
  assert.ok(app.$("#view") !== view, "l'écran se met à jour");
  assert.deepEqual(app.values(["#wk", "#wacc", "#we"]), { "#wk": "search", "#wacc": "bob", "#we": "240" });
  assert.match(app.$("#wv").placeholder, /^Requête X/);
});

// ---- Reddit : l'onglet montré après l'ajout, et le message
for (const [name, hook, tab, ok, err] of [
  ["brouillon prêt", {}, "drafts", ["Fil ajouté et brouillon prêt"], []],
  ["fil déjà présent", { existing: true }, "drafts", ["Fil déjà présent : son brouillon est affiché"], []],
  ["pas de brouillon", { draftError: "panne" }, "items", [], ["Fil ajouté, mais pas de brouillon : panne"]],
]) test(`Reddit, ${name} : message, onglet et champ vide`, async () => {
  const app = open("reddit", { rdf: "done" });
  Object.assign(app.hooks, hook);
  app.fill({ "#rd-url": FIL });
  await app.click('[data-act="reddit-add-url"]');
  assert.deepEqual([app.ok(), app.errors()], [ok, err]);
  assert.equal(app.$('#rdf [aria-pressed="true"]').dataset.f, tab);
  assert.equal(app.get("#rd-url"), "");
});

// ---- Créer : l'image suit le texte
test("Créer, texte et image : l'image gardée après un rendu part avec le bon brouillon ; une nouvelle saisie faite pendant son envoi reste", async () => {
  const app = open("compose"), gate = deferred();
  app.fill({ "#manual": "mon post", "#media": IMAGE });
  await app.click('[data-act="idea-keep"]');
  app.hooks.media = () => gate.promise;
  const done = app.click('[data-act="manual"]');
  await settle();
  assert.deepEqual(app.sent.slice(-2).map(x => [x.url, x.body.text ?? x.body.name]), [["/api/write", "mon post"], ["/api/posts/n2/media-file", "photo.png"]]);
  app.render(); // brouillon créé, image encore en route : le formulaire est déjà neuf
  assert.deepEqual(app.values(["#manual", "#media"]), { "#manual": "", "#media": undefined });
  app.fill({ "#manual": "le suivant" });
  gate.resolve(); await done; await settle();
  assert.equal(app.get("#manual"), "le suivant");
  assert.equal(app.made.filter(u => u === "/api/write").length, 1);
});

test("Veille, formulaire remis pendant l'envoi puis refusé : la barre « Type de cible » agit sur le champ affiché", async () => {
  const app = open("watch"), gate = deferred();
  app.fill({ "#wv": "cible" });
  app.hooks["/api/watch"] = { before: () => gate.promise };
  const done = app.click('[data-act="watch-add"]');
  await settle();
  app.render();
  gate.resolve(); await done; await settle();
  app.set("#wk", "search");
  assert.equal(app.get("#wk"), "search");
  assert.match(app.$("#wv").placeholder, /^Requête X/);
});

// ---- Veille : un refus qui vise le champ s'écrit dessous, sans voler le focus ; le reste garde la notification
for (const c of [
  { name: "cible", act: '[data-act="watch-add"]', sel: "#wv", other: "#iref", url: "/api/watch", value: "nom trop long", why: `nom d'utilisateur X "nom trop long" invalide (1 à 15 lettres, chiffres ou _)`, empty: "Indiquez un compte ou une recherche à suivre" },
  { name: "post précis", act: '[data-act="item-add"]', sel: "#iref", other: "#wv", url: "/api/items", value: "pas un lien", why: 'identifiant de post invalide : "pas un lien"', empty: "Collez d'abord le lien du post" },
]) {
  const err = "err-" + c.sel.slice(1);
  const marked = app => app.$(c.sel).getAttribute("aria-invalid") === "true";
  // envoie la saisie et laisse la réponse en attente
  const sending = async (say = c.why) => {
    const app = open("watch"), gate = deferred();
    app.fill({ [c.sel]: c.value });
    app.$(c.act).focus();
    app.hooks[c.url] = { before: () => gate.promise, say };
    const done = app.click(c.act);
    await settle();
    return { app, answer: async () => { gate.resolve(); await done; await settle() } };
  };

  test(`Veille, ${c.name} : champ vide, rien ne part et le message est sous le champ`, async () => {
    const app = open("watch");
    app.fill({ [c.sel]: "  " });
    await app.click(c.act);
    assert.equal(app.d.getElementById(err).textContent, c.empty);
    assert.ok(marked(app));
    assert.ok(app.d.activeElement === app.$(c.sel));
    assert.equal(app.sent.length, 0);
    app.set(c.sel, "x");
    assert.ok(!marked(app) && !app.d.getElementById(err), "la frappe l'efface");
  });

  for (const redrawn of [false, true]) test(`Veille, ${c.name} refusé${redrawn ? " après un rendu" : ""} : un seul message, sous le champ, qui prend le focus`, async () => {
    const { app, answer } = await sending();
    if (redrawn) app.render();
    await answer();
    assert.equal(app.d.getElementById(err)?.textContent, c.why);
    assert.equal(app.$(c.sel).getAttribute("aria-describedby"), err);
    assert.ok(marked(app));
    assert.deepEqual(app.errors(), [], "pas de seconde annonce");
    assert.ok(app.d.activeElement === app.$(c.sel));
    assert.equal(app.get(c.sel), c.value, "la saisie reste");
  });

  test(`Veille, ${c.name} refusé pendant une frappe ailleurs : le curseur ne bouge pas`, async () => {
    const { app, answer } = await sending();
    app.$(c.other).focus();
    await answer();
    assert.ok(app.d.activeElement === app.$(c.other), "le curseur reste où l'on tape");
    assert.ok(marked(app), "l'erreur est quand même affichée");
  });

  test(`Veille, ${c.name} : un refus qui ne vise pas la valeur ne marque pas le champ`, async () => {
    const { app, answer } = await sending('compte "alice" inconnu');
    await answer();
    assert.deepEqual(app.errors(), ['compte "alice" inconnu']);
    assert.ok(!marked(app));
  });

  test(`Veille, ${c.name} : réponse perdue ou rechargement en échec, la saisie suivante n'est pas marquée`, async () => {
    for (const lost of [true, false]) {
      const app = open("watch"), gate = deferred();
      app.fill({ [c.sel]: c.value });
      app.hooks[lost ? c.url : "state"] = () => gate.promise.then(() => true);
      if (lost) app.hooks.lost = () => { throw new TypeError("Failed to fetch") };
      const done = app.click(c.act);
      await settle();
      app.render();
      app.set(c.sel, "la suivante");
      gate.resolve(); await done; await settle();
      assert.equal(app.errors().length, 1);
      assert.ok(!marked(app) && !app.d.getElementById(err), "le champ n'y est pour rien");
    }
  });
}

test("Veille : changer de type de cible efface le refus du nom de compte", async () => {
  const app = open("watch");
  app.hooks["/api/watch"] = { before: () => {}, say: `nom d'utilisateur X "agents IA" invalide` };
  app.fill({ "#wv": "agents IA" });
  await app.click('[data-act="watch-add"]');
  assert.ok(app.d.getElementById("err-wv"));
  app.set("#wk", "search");
  assert.ok(!app.d.getElementById("err-wv"));
  assert.equal(app.get("#wv"), "agents IA");
});

// L'écran reconnaît ces refus à leur début : s'ils changent côté serveur, le message redevient une simple notification.
test("les refus reconnus par l'écran sont bien ceux du serveur", () => {
  const read = f => require("node:fs").readFileSync(require("node:path").join(__dirname, "..", f), "utf8");
  const { BAD_WATCH, BAD_POST, BAD_PASSWORD } = loadStudio({ names: ["BAD_WATCH", "BAD_POST", "BAD_PASSWORD"] });
  for (const [file, re, said] of [
    ["studio.go", BAD_WATCH, ["valeur de veille vide", "valeur de veille invalide", "nom d'utilisateur X %q invalide"]],
    ["studio.go", BAD_POST, ["identifiant de post invalide : %q"]],
    ["xbackend.go", BAD_POST, ["post introuvable sur X : supprimé"]],
    ["auth.go", BAD_PASSWORD, ["mot de passe incorrect"]],
  ]) for (const text of said) {
    assert.ok(read(file).includes('"' + text), `${file} : ${text}`);
    assert.match(text, re);
  }
});
