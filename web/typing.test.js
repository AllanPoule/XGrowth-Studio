"use strict";
// node --test web/typing.test.js : la saisie en cours survit à un écran redessiné (KIN-1651). Chaque réponse est lente :
// elle n'arrive que quand le test la libère.
// On compare deux nœuds avec assert.ok(a === b), jamais assert.equal : un échec afficherait tout le faux DOM.
const test = require("node:test");
const assert = require("node:assert/strict");
const { loadStudio } = require("../scripts/minidom.js");

const AI = "version de l'IA", OTHER = "texte d'un autre onglet", OLD = "ancienne version", LINK = "https://www.reddit.com/r/exemple/comments/abc";
const settle = async () => { for (let i = 0; i < 8; i++) await new Promise(r => setImmediate(r)) };
const deferred = () => { let resolve; const promise = new Promise(r => { resolve = r }); return { promise, resolve } };
const draft = (id, over = {}) => ({ id, account: "moi", kind: "", text: "origine", status: "draft", version: 1, createdAt: "2026-01-01T10:00:00Z", history: [{ text: OLD, at: "2026-01-01T09:00:00Z" }], ...over });

// Serveur comme le vrai : version à chaque écriture, base périmée refusée. hooks[action] retient la réponse d'une action
// déjà faite ; hooks.state, celle du rechargement.
function open({ route = "queue", kind = "" } = {}) {
  const hooks = {}, sent = [], server = {
    accounts: [{ name: "moi", handle: "moi", timezone: "UTC" }],
    posts: [draft("p1", { kind }), draft("p2", { kind })],
    items: [], learnings: [], rules: [], log: [], calendar: [], settings: {},
  };
  const app = loadStudio({
    hash: "#/" + route, names: ["api", "edits", "render", "store", "poll", "localStorage", "location"],
    fetch: async (url, opt = {}) => {
      const reply = (data, status = 200) => ({ status, json: async () => ({ ok: status === 200, data, error: { message: data } }) });
      if (url === "/api/state") { const data = structuredClone(server); await hooks.state?.(); return reply(data) }
      if (opt.method !== "POST") { await hooks[url]?.(); return reply(url.startsWith("/api/providers") ? [] : {}) }
      const body = JSON.parse(opt.body), [, id, act] = url.match(/^\/api\/posts\/(\w+)\/(.+)$/) || [], cur = server.posts.find(p => p.id === id);
      sent.push({ url, act, body, request: opt.headers["X-XGrowth-Request"] });
      const write = text => Object.assign(cur, { text, version: cur.version + 1 });
      if (act === "edit") {
        if (body.version !== cur.version) return reply("le texte a changé entre-temps : rechargez le brouillon avant d'enregistrer", 400);
        write(body.text);
      }
      if (act === "rewrite") write(AI);
      if (act === "restore") write(cur.history[body.index].text);
      if (act === "reject") cur.status = "rejected";
      if (act === "reddit-published") cur.status = "handled";
      const data = structuredClone(cur ?? {});
      await hooks[act ?? url]?.();
      return reply(url === "/api/draft" ? [] : data);
    },
  });
  app.document.hidden = false;
  app.setState(structuredClone(server), []);
  app.store.set("rdf", "drafts");
  app.render();
  const d = app.document, $ = s => d.querySelector(s);
  return {
    ...app, d, $, server, hooks, sent,
    area: (id = "p1") => $(`[data-edit="${id}"]`), fb: (id = "p1") => $(`[data-fb="${id}"]`), link: (id = "p1") => $(`[data-rurl="${id}"]`),
    type(el, v) { el.focus(); el.value = v; el.oninput?.({ target: el }); d.dispatch(el, "input") },
    openHistory(id = "p1") { const h = $(`details[data-history="${id}"]`); if (h && !h.open) { h.open = true; d.dispatch(h, "toggle") } },
    press(act, id = "p1") { if (act === "restore") this.openHistory(id); const b = $(`[data-act="${act}"][data-id="${id}"]`); b.focus(); return d.pressEnter().done },
    elsewhere: (id = "p1") => { const p = server.posts.find(x => x.id === id); Object.assign(p, { text: OTHER, version: p.version + 1 }) },
    of: act => sent.filter(x => x.act === act),
    toasts: () => d.querySelectorAll("#toasts-polite .toast-msg").map(t => t.textContent),
    errors: () => d.querySelectorAll(".toast.err .toast-msg").map(t => t.textContent),
  };
}
// lance une action dont la réponse attend, puis rend de quoi la libérer
async function slowly(app, hook, start) {
  const gate = deferred();
  app.hooks[hook] = () => gate.promise;
  const done = start();
  await settle();
  return async () => { gate.resolve(); app.hooks[hook] = null; await done };
}

// ---- 1. curseur
test("frappe pendant une réécriture lente : même champ, curseur et sélection au même endroit", async () => {
  const app = open();
  app.type(app.fb(), "plus court");
  const release = await slowly(app, "rewrite", () => app.press("rewrite"));
  const before = app.area();
  app.type(before, "ma frappe en cours");
  before.setSelectionRange(3, 9, "backward");
  await release();
  const el = app.area();
  assert.ok(el !== before, "l'écran a été redessiné");
  assert.ok(app.d.activeElement === el, "le champ garde le curseur");
  assert.equal(el.value, "ma frappe en cours");
  assert.deepEqual([el.selectionStart, el.selectionEnd, el.selectionDirection], [3, 9, "backward"]);
});

test("la page ne saute pas : le champ revient à la même hauteur", async () => {
  const app = open();
  const release = await slowly(app, "rewrite", () => { app.type(app.fb(), "plus court"); return app.press("rewrite") });
  const old = app.area();
  app.type(old, "frappe");
  app.d.layout = el => ({ top: el === old ? 300 : 460 });
  await release();
  assert.deepEqual(app.scrolled, [160]);
});

test("champ disparu : rien d'autre ne prend le focus et la page ne bouge pas", async () => {
  const app = open();
  const release = await slowly(app, "reject", () => { app.type(app.fb(), "hors sujet"); return app.press("reject") });
  app.type(app.area(), "frappe");
  await release();
  assert.ok(!app.area());
  assert.ok(app.d.activeElement === app.d.body);
  assert.deepEqual(app.scrolled, []);
});

test("panneau refermé pendant l'action : sa saisie n'est pas reposée dans le champ caché", async () => {
  const app = open(), at = () => app.$("#at-p1"), toggle = () => app.d.click(app.$('[data-act="validate-at"][data-id="p1"]'));
  app.d.concealed = el => !!el.closest(".hidden");
  toggle();
  const release = await slowly(app, "restore", () => { app.openHistory("p2"); return app.d.click(app.$('[data-act="restore"][data-id="p2"]')).done });
  app.type(at(), "2026-01-07T10:00");
  toggle(); // le clic ne déplace pas le focus, comme sur un téléphone
  assert.ok(app.d.activeElement === at());
  await release();
  assert.ok(at().closest(".hidden"));
  assert.equal(at().value, "");
  assert.ok(app.d.activeElement !== at());
});

test("changement d'écran : le titre reçoit le focus, pas l'ancien champ", () => {
  const app = open(), who = () => app.$("#who"); // ce champ existe sur les deux écrans
  app.type(who(), "Alice");
  app.location.hash = "#/comments";
  app.render();
  assert.ok(who());
  assert.equal(app.d.activeElement.tagName, "H1");
});

test("un autre champ : ce qui est tapé pendant l'action reste, ce qui a été envoyé part", async () => {
  const app = open({ route: "compose" }), ref = () => app.$("#ref");
  const reply = () => app.d.click(app.$('[data-act="mk-reply"]')).done;
  // le champ garde le focus au clic, comme sur un téléphone
  app.type(ref(), "https://x.com/a/status/1");
  await reply();
  assert.equal(app.sent.length, 1);
  assert.equal(ref().value, "", "lien envoyé : le champ se vide");
  assert.ok(app.d.activeElement === ref());
  app.type(ref(), "https://x.com/a/status/2");
  const release = await slowly(app, "state", reply);
  app.type(ref(), "https://x.com/a/status/3");
  await release();
  assert.equal(ref().value, "https://x.com/a/status/3");
  // non envoyé : la mise à jour automatique attend, même une fois le champ quitté
  app.d._active = null;
  const kept = ref();
  await app.poll();
  assert.ok(ref() === kept);
});

test("deux rendus à la suite : ce qui est tapé pendant l'action reste après le second aussi", async () => {
  const app = open({ route: "compose" }), ref = () => app.$("#ref");
  app.type(ref(), "https://x.com/a/status/1");
  const release = await slowly(app, "state", () => app.d.click(app.$('[data-act="mk-reply"]')).done);
  app.type(ref(), "https://x.com/a/status/2");
  await release();
  const first = ref();
  app.render();
  assert.ok(ref() !== first);
  assert.equal(ref().value, "https://x.com/a/status/2");
});

test("sujet tapé pendant une génération : il reste, aussi dans le navigateur ; un nom fini par une espace ne casse rien", async () => {
  const app = open({ route: "compose" }), brief = () => app.$("#brief-compose");
  app.type(brief(), "un sujet");
  const release = await slowly(app, "/api/draft", () => app.d.click(app.$('[data-act="generate"]')).done);
  app.type(brief(), "le sujet suivant");
  await release();
  assert.equal(brief().value, "le sujet suivant");
  assert.equal(app.store.get("brief"), "le sujet suivant");
  const queue = open(), who = () => queue.$("#who");
  const done = await slowly(queue, "state", () => queue.press("restore"));
  queue.type(who(), "Alice ");
  await done();
  assert.equal(who().value, "Alice ");
  assert.deepEqual(queue.errors(), []);
  assert.ok(queue.d.activeElement === who());
});

// ---- composition (accents, clavier mobile)
test("composition en cours : l'écran attend sa fin, puis le curseur est gardé", async () => {
  const app = open();
  const release = await slowly(app, "rewrite", () => { app.type(app.fb(), "plus court"); return app.press("rewrite") });
  const el = app.area();
  el.focus();
  app.d.dispatch(el, "compositionstart");
  app.type(el, "for^");
  const done = release();
  await settle();
  assert.ok(app.area() === el, "le champ n'est pas touché pendant la composition");
  app.type(el, "forê");
  app.d.dispatch(el, "compositionend");
  await done;
  assert.ok(app.area() !== el, "l'écran est redessiné ensuite");
  assert.equal(app.area().value, "forê");
  assert.ok(app.d.activeElement === app.area());
});

// Chaque bouton redessine l'écran par son propre chemin : [écran, réponse retenue, bouton, champ en composition]
for (const [name, route, hook, button, field] of [
  ["Enregistrer", "queue", "state", '[data-act="save"][data-id="p1"]', '[data-fb="p2"]'],
  ["Générer", "compose", "state", '[data-act="generate"]', "#brief-compose"],
  ["Détecter à nouveau", "settings", "/api/providers?refresh=1", '[data-act="ai-refresh"]', '[data-setting="ruleReviewDays"]'],
]) {
  test(`composition pendant « ${name} » : l'écran attend sa fin`, async () => {
    const app = open({ route });
    if (route === "queue") app.type(app.area(), "ma retouche");
    const release = await slowly(app, hook, () => app.d.click(app.$(button)).done);
    const el = app.$(field);
    el.focus();
    app.d.dispatch(el, "compositionstart");
    const done = release();
    await settle();
    assert.ok(app.$(field) === el, "le champ n'est pas touché pendant la composition");
    app.d.dispatch(el, "compositionend");
    await done;
    assert.ok(app.$(field) !== el, "l'écran est redessiné ensuite");
    assert.ok(app.d.activeElement === app.$(field));
  });
}

test("composition pendant un conflit : l'écran attend aussi", async () => {
  const app = open();
  app.type(app.area(), "ma retouche");
  app.elsewhere();
  const release = await slowly(app, "state", () => app.press("save"));
  const el = app.fb("p2");
  el.focus();
  app.d.dispatch(el, "compositionstart");
  const done = release();
  await settle();
  assert.ok(app.fb("p2") === el);
  app.d.dispatch(el, "compositionend");
  await done;
  assert.ok(app.fb("p2") !== el);
  assert.match(app.errors()[0], /a changé sur le serveur/);
});

test("écriture faite pendant la composition : l'état reçu avant elle n'est pas affiché", async () => {
  const app = open();
  const release = await slowly(app, "state", () => { app.type(app.fb(), "plus court"); return app.press("rewrite") });
  const el = app.fb("p2");
  el.focus();
  app.d.dispatch(el, "compositionstart");
  const done = release();
  await settle();
  await app.api("/api/posts/p2/edit", { text: "écrit entre-temps", version: 1 });
  app.d.dispatch(el, "compositionend");
  await done;
  assert.equal(app.area("p2").value, "écrit entre-temps");
});

test("champ retiré ou quitté pendant une composition : rien ne reste bloqué", async () => {
  for (const leave of [app => { app.location.hash = "#/compose"; app.render() }, app => app.area("p2").focus()]) {
    const app = open();
    const release = await slowly(app, "rewrite", () => { app.type(app.fb(), "plus court"); return app.press("rewrite") });
    app.area().focus();
    app.d.dispatch(app.area(), "compositionstart");
    let over = false;
    release().then(() => { over = true });
    await settle();
    assert.ok(!over);
    leave(app);
    await settle();
    assert.ok(over, "l'action se termine");
  }
});

// ---- 2. lien et consigne
test("après un conflit, la consigne de « Réécrire » est toujours dans son champ, et part une seule fois", async () => {
  const app = open();
  app.type(app.area(), "ma retouche");
  app.type(app.fb(), " plus court");
  app.elsewhere();
  const release = await slowly(app, "state", () => app.press("rewrite"));
  await release();
  assert.match(app.errors()[0], /a changé sur le serveur/);
  assert.equal(app.fb().value, " plus court");
  assert.equal(app.of("rewrite").length, 0);
  await app.press("rewrite");
  assert.deepEqual(app.of("rewrite").map(x => x.body.feedback), ["plus court"]);
  assert.equal(app.fb().value, "", "envoyée : le champ se vide");
});

test("consigne envoyée, champ retiré avec le focus : elle ne revient pas", async () => {
  const app = open(), sent = app.fb();
  app.type(sent, "plus court");
  // le champ garde le focus au clic, comme sur un téléphone ; le navigateur émet « change » quand le rendu le retire
  await app.d.click(app.$('[data-act="rewrite"][data-id="p1"]')).done;
  assert.ok(app.fb() !== sent);
  app.d.dispatch(sent, "change");
  app.render();
  assert.equal(app.fb().value, "");
});

test("après un conflit, le lien Reddit est toujours dans son champ", async () => {
  const app = open({ route: "reddit", kind: "reddit_reply" });
  app.type(app.area(), "ma retouche");
  app.type(app.link(), LINK);
  app.elsewhere();
  const release = await slowly(app, "state", () => app.press("reddit-published"));
  await release();
  assert.match(app.errors()[0], /a changé sur le serveur/);
  assert.equal(app.link().value, LINK);
  await app.press("reddit-published");
  assert.deepEqual(app.of("reddit-published").map(x => x.body.url), [LINK]);
});

test("une consigne changée pendant la réécriture est gardée, celle d'un autre brouillon aussi", async () => {
  const app = open();
  app.type(app.fb("p2"), "ajoute un exemple");
  app.type(app.fb(), "plus court");
  const release = await slowly(app, "rewrite", () => app.press("rewrite"));
  app.type(app.fb(), "plus direct");
  app.area("p2").focus();
  await release();
  assert.equal(app.fb().value, "plus direct");
  assert.equal(app.fb("p2").value, "ajoute un exemple");
});

test("consigne et lien gardés : le texte reste du texte", () => {
  const evil = 'x" data-pwn="1';
  const queue = open();
  queue.type(queue.fb(), evil); queue.render();
  assert.equal(queue.fb().value, evil);
  const reddit = open({ route: "reddit", kind: "reddit_reply" });
  reddit.type(reddit.link(), evil); reddit.render();
  assert.equal(reddit.link().value, evil);
  for (const app of [queue, reddit]) assert.ok(!app.$("[data-pwn]"));
});

// ---- identifiant de demande (KIN-1646)
test("réponse perdue puis écran redessiné : rien ne repart seul, et la même demande garde son identifiant", async () => {
  const app = open();
  app.type(app.fb(), "plus court");
  const kept = structuredClone(app.server.posts[0]);
  app.hooks.rewrite = () => { throw new TypeError("Failed to fetch") };
  await app.press("rewrite");
  Object.assign(app.server.posts[0], kept); // demande perdue avant le serveur : le post n'a pas bougé
  app.hooks.rewrite = null;
  app.type(app.fb("p2"), "autre brouillon");
  app.render();
  await settle();
  assert.equal(app.of("rewrite").length, 1, "aucun renvoi sans clic");
  await app.press("rewrite");
  const [a, b] = app.of("rewrite");
  assert.match(a.request, /^[0-9a-f]{32}$/);
  assert.equal(b.request, a.request);
  assert.deepEqual(b.body, a.body);
});

// ---- 3. restaurer
test("« Restaurer » garde ce qui est tapé après le clic, et l'écran le dit", async () => {
  const app = open(), KEPT = "Votre frappe est gardée à l'écran, la version restaurée est prête.";
  app.type(app.area(), "retouche d'avant");
  const release = await slowly(app, "restore", () => app.press("restore"));
  app.type(app.area(), "retouche d'avant, et la suite");
  await release();
  assert.equal(app.server.posts[0].text, OLD);
  assert.equal(app.area().value, "retouche d'avant, et la suite");
  assert.equal(JSON.parse(app.localStorage.getItem("xg.edit.p1")).text, "retouche d'avant, et la suite");
  assert.deepEqual(app.toasts(), ["Version restaurée. " + KEPT]);
  assert.ok(app.$("#view").textContent.includes(KEPT));
  assert.equal(app.$('[data-act="ai-show"]').textContent, "Voir la version restaurée");
  await app.press("ai-take");
  assert.equal(app.area().value, OLD);
  assert.equal(app.toasts().at(-1), "Version restaurée affichée");
});

test("« Restaurer » : une frappe pendant le rechargement est gardée et signalée aussi", async () => {
  const app = open();
  const release = await slowly(app, "state", () => app.press("restore"));
  app.type(app.area(), "tapé après la réponse");
  await release();
  assert.equal(app.area().value, "tapé après la réponse");
  assert.deepEqual(app.toasts(), ["Version restaurée", "Votre frappe est gardée à l'écran, la version restaurée est prête."]);
});

test("« Restaurer » sans frappe depuis le clic : la version restaurée s'affiche", async () => {
  const app = open();
  app.type(app.area(), "retouche d'avant");
  await app.press("restore");
  assert.equal(app.area().value, OLD);
  assert.equal(app.edits.p1, undefined);
  assert.deepEqual(app.toasts(), ["Version restaurée"]);
  assert.ok(!app.$('[data-act="ai-show"]'));
});
