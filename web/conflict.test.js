"use strict";
// node --test web/conflict.test.js : chaque action qui enregistre d'abord la retouche montre un conflit et s'arrête (KIN-1649).
// On compare deux nœuds avec assert.ok(a === b), jamais assert.equal : un échec afficherait tout le faux DOM.
const test = require("node:test");
const assert = require("node:assert/strict");
const { loadStudio } = require("../scripts/minidom.js");

const OTHER = "texte d'un autre onglet", MINE = "ma retouche";
const settle = async () => { for (let i = 0; i < 8; i++) await new Promise(r => setImmediate(r)) };
const deferred = () => { let resolve; const promise = new Promise(r => { resolve = r }); return { promise, resolve } };
const AID = { hooks: ["PROPOSITION"], text: "PROPOSITION", changes: [], chars: 11, hookChars: 11, suggestions: [{ area: "PROPOSITION", advice: "" }], tics: [{ severity: "haute", rule: "r", excerpt: "PROPOSITION" }] };

// action : [écran, nature du brouillon, compte, adresse appelée]
const ACTIONS = {
  "hand-done": ["replies", "reply", "li", "handled"],
  "reddit-published": ["reddit", "reddit_reply", "moi", "reddit-published"],
  "li-hooks": ["queue", "", "li", "hooks"],
  "li-humanize": ["queue", "", "li", "humanize"],
  "li-audit": ["queue", "", "li", "audit"],
  "li-tics": ["queue", "", "li", "tics"],
};
const AIDS = Object.keys(ACTIONS).filter(a => a.startsWith("li-"));

// Le serveur refuse une version de base périmée, comme le vrai. hooks.edit et hooks.act passent avant la réponse.
function open(act) {
  const [route, kind, account, path] = ACTIONS[act], hooks = {};
  const server = {
    accounts: [{ name: "moi", handle: "moi", timezone: "UTC" }, { name: "li", handle: "li", platform: "linkedin", timezone: "UTC" }],
    posts: [{ id: "p1", account, kind, text: "origine", status: "draft", version: 1, createdAt: "2026-01-01T10:00:00Z" }],
    items: [], learnings: [], rules: [], log: [], calendar: [], settings: {},
  };
  const app = loadStudio({
    hash: "#/" + route, names: ["edits", "render", "store"],
    api: async (url, body) => {
      const cur = server.posts[0];
      if (url === "/api/state") return structuredClone(server);
      if (url === "/api/posts/p1/edit") {
        await hooks.edit?.();
        if (body.version !== cur.version) throw new Error("le texte a changé entre-temps : rechargez le brouillon avant d'enregistrer");
        Object.assign(cur, { text: body.text, version: cur.version + 1 });
        return structuredClone(cur);
      }
      if (url === "/api/posts/p1/" + path) {
        await hooks.act?.();
        if (AIDS.includes(act)) return AID;
        cur.status = "handled";
        return structuredClone(cur);
      }
      return {};
    },
  });
  app.setState(structuredClone(server), []);
  app.store.set("rdf", "drafts");
  app.render();
  const d = app.document, $ = s => d.querySelector(s);
  return {
    ...app, d, $, server, hooks,
    btn: () => $(`[data-act="${act}"]`), area: () => $('[data-edit="p1"]'),
    type(v) { const el = this.area(); el.focus(); el.value = v; el.oninput(); d.dispatch(el, "input") },
    // au clavier : Entrée sur le bouton
    press() { this.btn().focus(); return d.pressEnter().done },
    elsewhere: () => Object.assign(server.posts[0], { text: OTHER, version: server.posts[0].version + 1 }),
    count: p => app.calls.filter(c => c.url === "/api/posts/p1/" + p).length,
    path, errors: () => d.querySelectorAll(".toast.err .toast-msg").map(t => t.textContent),
  };
}

for (const act of Object.keys(ACTIONS)) {
  test(`${act} : un conflit s'affiche, l'action s'arrête et l'autre texte reste sur le serveur`, async () => {
    const app = open(act);
    app.type(MINE);
    app.elsewhere();
    await app.press();
    assert.equal(app.count(app.path), 0, "rien n'est demandé après un conflit");
    assert.equal(app.errors().length, 1);
    assert.match(app.errors()[0], /^Le brouillon a changé sur le serveur : votre texte local est conservé/);
    assert.equal(app.server.posts[0].text, OTHER);
    assert.equal(app.server.posts[0].status, "draft");
    assert.equal(app.area().value, MINE, "le texte tapé reste à l'écran");
    assert.equal(app.btn().getAttribute("aria-disabled"), null, "le bouton redessiné est utilisable");
    assert.ok(app.d.activeElement === app.btn(), "et garde le focus");
  });

  test(`${act} : une autre erreur d'enregistrement s'affiche aussi`, async () => {
    const app = open(act);
    app.type(MINE);
    app.hooks.edit = () => { throw new Error("disque plein") };
    await app.press();
    assert.deepEqual(app.errors(), ["disque plein"]);
    assert.equal(app.count(app.path), 0);
    assert.equal(app.area().value, MINE);
    assert.equal(app.btn().getAttribute("aria-disabled"), null);
  });

  test(`${act} : le bouton est bloqué dès le clic, enregistrement compris`, async () => {
    const app = open(act), gate = deferred();
    app.type(MINE);
    app.hooks.edit = () => gate.promise;
    const first = app.press();
    await settle();
    assert.equal(app.btn().getAttribute("aria-disabled"), "true");
    assert.equal(app.btn().getAttribute("aria-busy"), "true");
    const second = app.press();
    await settle();
    gate.resolve();
    await Promise.all([first, second]);
    assert.equal(app.count("edit"), 1);
    assert.equal(app.count(app.path), 1, "une seule demande");
    assert.equal(app.server.posts[0].text, MINE);
    assert.deepEqual(app.errors(), []);
  });
}

for (const act of AIDS) {
  test(`${act} : le résultat s'affiche, même si l'écran a été redessiné pendant l'attente`, async () => {
    const app = open(act), gate = deferred(), out = () => app.$('[data-li-out="p1"]');
    app.type(MINE);
    app.hooks.act = () => gate.promise;
    const done = app.press();
    await settle();
    const before = out();
    app.render();
    assert.ok(out() !== before, "la zone de résultat a été remplacée");
    gate.resolve();
    await done;
    assert.match(out().innerHTML, /PROPOSITION/);
  });

  test(`${act} : écran quitté pendant l'attente, rien n'est annoncé et rien ne casse`, async () => {
    const app = open(act), gate = deferred();
    app.hooks.act = () => gate.promise;
    const done = app.press();
    await settle();
    app.store.set("acc", "moi"); // autre compte : le brouillon n'est plus à l'écran
    app.render();
    assert.ok(!app.$('[data-li-out="p1"]'));
    gate.resolve();
    await done;
    app.paint();
    assert.equal(app.$("#sr-status").textContent, "");
    assert.deepEqual(app.errors(), []);
  });
}

test("après le conflit annoncé, un second clic enregistre la retouche puis montre le résultat", async () => {
  const app = open("li-tics");
  app.type(MINE);
  app.elsewhere();
  await app.press();
  await app.press();
  assert.equal(app.server.posts[0].text, MINE);
  assert.equal(app.count("tics"), 1);
  assert.match(app.$('[data-li-out="p1"]').innerHTML, /PROPOSITION/);
});
