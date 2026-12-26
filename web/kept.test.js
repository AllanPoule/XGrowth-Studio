"use strict";
// node --test web/kept.test.js : une retouche n'est jamais effacée sans clic, ni pendant un enregistrement (KIN-1627, KIN-1474).
// On compare deux nœuds avec assert.ok(a === b), jamais assert.equal : un échec afficherait tout le faux DOM.
const test = require("node:test");
const assert = require("node:assert/strict");
const { loadStudio } = require("../scripts/minidom.js");

const post = (over = {}) => ({ id: "p1", account: "moi", text: "texte du serveur", status: "draft", version: 1, createdAt: "2026-01-01T10:00:00Z", ...over });
const settle = async () => { for (let i = 0; i < 8; i++) await new Promise(r => setImmediate(r)) };

// serveur : enregistre comme le vrai, refuse une version de base périmée ; gate retient la réponse
function open(route, p, { gate } = {}) {
  const server = { accounts: [{ name: "moi", handle: "moi", timezone: "UTC" }], posts: [p], items: [], learnings: [], rules: [], log: [], calendar: [], settings: {} };
  const app = loadStudio({
    hash: "#/" + route, names: ["edits", "render", "store", "window", "localStorage", "location"],
    api: async (url, body) => {
      if (url === "/api/state") return structuredClone(server);
      const cur = server.posts[0];
      if (url === "/api/posts/p1/edit") {
        if (body.version !== cur.version) throw new Error("le texte a changé entre-temps");
        Object.assign(cur, { text: body.text, version: cur.version + 1 });
        const res = structuredClone(cur);
        await gate?.();
        return res;
      }
      if (url === "/api/posts/p1/validate") { Object.assign(cur, { status: "scheduled", scheduledAt: "2026-01-02T10:00:00Z" }); return structuredClone(cur) }
      return {};
    },
  });
  app.setState(structuredClone(server), []);
  app.store.set("who", "Test");
  app.render();
  const d = app.document, $ = s => d.querySelector(s);
  return {
    ...app, d, $, server,
    stored: () => JSON.parse(app.localStorage.getItem("xg.edit.p1")),
    type: v => { const el = $('[data-edit="p1"]'); el.focus(); el.value = v; el.oninput(); d.dispatch(el, "input") },
    click: act => d.click($(`[data-act="${act}"]`)).done,
    toasts: () => d.querySelectorAll(".toast-msg").map(t => t.textContent),
    sent: () => app.calls.filter(c => c.url.endsWith("/edit")).map(c => [c.body.version, c.body.text]),
  };
}

// ---- 13. abandonner une retouche
for (const [name, route, over, prep] of [
  ["planifié", "calendar", { status: "scheduled", scheduledAt: "2026-01-02T10:00:00Z" }],
  ["publié", "comments", { status: "published", publishedAt: "2026-01-02T10:00:00Z", campaignId: "c1" }, a => a.store.set("cf", "sent")],
]) {
  test(`post ${name} : la retouche ne s'efface que par un clic confirmé`, async () => {
    const app = open(route, post(over));
    prep?.(app);
    app.edits.p1 = "ma retouche";
    app.render();
    assert.match(app.$('[data-act="edit-drop"]').getAttribute("aria-label"), /^Abandonner la retouche du post « texte du serveur »$/);
    app.$('[data-act="edit-drop"]').focus();
    app.window.confirm = () => false;
    await app.click("edit-drop");
    assert.equal(app.edits.p1, "ma retouche", "refusé : rien ne bouge");
    assert.equal(app.stored().text, "ma retouche");
    assert.ok(app.$(".kept-edit"));
    let asked = ""; app.window.confirm = q => { asked = q; return true };
    await app.click("edit-drop");
    assert.match(asked, /sera effacé/);
    assert.equal(app.edits.p1, undefined);
    assert.equal(app.stored(), null, "effacée aussi du navigateur");
    assert.ok(!app.$(".kept-edit"));
    assert.ok(app.d.activeElement === app.$('#view article[data-id="p1"]'), "le focus reste sur le post");
    assert.deepEqual(app.calls.filter(c => c.body), [], "rien n'est envoyé au serveur");
  });
}

test("un brouillon n'a pas ce bouton : sa retouche est dans le champ", () => {
  const app = open("queue", post());
  app.type("ma retouche"); app.render();
  assert.ok(!app.$('[data-act="edit-drop"]'));
});

// ---- 14. frappe pendant un enregistrement
test("ce qui est tapé pendant un enregistrement réussi est gardé, en mémoire et dans le navigateur, et repart de la bonne version", async () => {
  let go; const app = open("queue", post(), { gate: () => new Promise(r => { go = r }) });
  app.type("un");
  const saving = app.click("save"); await settle();
  app.type("un deux"); const area = app.d.activeElement;
  go(); await saving;
  assert.equal(app.server.posts[0].text, "un");
  assert.equal(app.edits.p1, "un deux");
  assert.deepEqual(app.stored(), { text: "un deux", base: 2 });
  assert.ok(app.d.activeElement === area, "le champ n'est pas redessiné : le curseur y reste");
  assert.deepEqual(app.toasts(), ["Enregistré, sauf ce que vous avez tapé depuis"]);
  const again = app.click("save"); await settle(); go(); await again;
  assert.deepEqual(app.sent(), [[1, "un"], [2, "un deux"]], "aucun conflit");
  assert.equal(app.edits.p1, undefined);
  assert.equal(app.stored(), null);
  assert.equal(app.toasts().at(-1), "Enregistré");
});

test("ce qui est tapé pendant une validation est gardé, et signalé sur le post planifié", async () => {
  let go; const app = open("queue", post(), { gate: () => new Promise(r => { go = r }) });
  app.type("un");
  const validating = app.click("validate"); await settle();
  app.type("un deux"); go(); await validating;
  assert.equal(app.server.posts[0].text, "un", "le texte validé est celui du clic");
  app.location.hash = "#/calendar"; app.render();
  assert.match(app.$(".kept-edit").textContent, /un deux/);
});

test("sans frappe pendant l'enregistrement, rien ne reste en attente et l'écran est redessiné", async () => {
  const app = open("queue", post());
  app.type("un"); const area = app.$('[data-edit="p1"]');
  await app.click("save");
  assert.equal(app.stored(), null);
  assert.ok(app.$('[data-edit="p1"]') !== area);
});

// ---- un état reçu du serveur n'est pris que s'il est affiché
// deux brouillons ; un autre onglet écrit directement dans server
function openTwo({ gate } = {}) {
  const server = { accounts: [{ name: "moi", handle: "moi", timezone: "UTC" }], posts: [post({ text: "un" }), post({ id: "p2", text: "deux" })], items: [], learnings: [], rules: [], log: [], calendar: [], settings: {} };
  const app = loadStudio({
    hash: "#/queue", names: ["edits", "render"],
    api: async (url, body) => {
      if (url === "/api/state") return structuredClone(server);
      const cur = server.posts.find(p => url === `/api/posts/${p.id}/edit`);
      if (!cur || body.version !== cur.version) throw new Error("le texte a changé entre-temps");
      Object.assign(cur, { text: body.text, version: cur.version + 1 });
      const res = structuredClone(cur);
      await gate;
      return res;
    },
  });
  app.setState(structuredClone(server), []);
  app.render();
  const d = app.document, area = id => d.querySelector(`[data-edit="${id}"]`);
  return {
    ...app, d, server, area,
    type: (id, v) => { const el = area(id); el.focus(); el.value = v; el.oninput(); d.dispatch(el, "input") },
    save: id => d.click(d.querySelector(`[data-act="save"][data-id="${id}"]`)).done,
  };
}
const OTHER = "texte d'un autre onglet";

test("frappe pendant l'enregistrement d'un brouillon : un autre, modifié ailleurs, n'est pas écrasé en silence", async () => {
  let go; const app = openTwo({ gate: new Promise(r => { go = r }) });
  Object.assign(app.server.posts[1], { text: OTHER, version: 2 });
  app.type("p1", "un modifié");
  const saving = app.save("p1"); await settle();
  app.type("p1", "un modifié encore"); go(); await saving;
  assert.equal(app.area("p2").value, "deux", "l'écran n'est pas redessiné");
  app.type("p2", "deux et ma frappe"); await app.save("p2");
  assert.equal(app.server.posts[1].text, OTHER, "refusé, pas écrasé");
  assert.match(app.d.querySelector(".toast.err").textContent, /a changé sur le serveur/);
  assert.equal(app.edits.p2, "deux et ma frappe", "la frappe n'est pas perdue non plus");
  await app.save("p1");
  assert.equal(app.server.posts[0].text, "un modifié encore", "le premier repart de la bonne version");
});

test("sans frappe pendant l'enregistrement, le texte écrit ailleurs s'affiche et sert de base", async () => {
  const app = openTwo();
  Object.assign(app.server.posts[1], { text: OTHER, version: 2 });
  app.type("p1", "un modifié"); await app.save("p1");
  assert.equal(app.area("p2").value, OTHER);
  app.type("p2", OTHER + " et ma frappe"); await app.save("p2");
  assert.equal(app.server.posts[1].text, OTHER + " et ma frappe");
});

test("conflit sur un post qui existe encore : l'état reçu est pris et affiché", async () => {
  const app = openTwo();
  for (const p of app.server.posts) Object.assign(p, { text: OTHER, version: 2 });
  app.type("p1", "ma retouche"); await app.save("p1");
  assert.equal(app.area("p1").value, "ma retouche");
  assert.equal(app.area("p2").value, OTHER);
});

test("conflit sur un post qui n'existe plus : l'état reçu n'est pas pris sans être affiché", async () => {
  const app = openTwo();
  app.server.posts = [post({ id: "p2", text: OTHER, version: 2 })];
  app.type("p1", "ma retouche"); await app.save("p1");
  assert.equal(app.area("p1").value, "ma retouche", "le texte tapé reste à l'écran");
  assert.equal(app.area("p2").value, "deux");
  app.type("p2", "deux et ma frappe"); await app.save("p2");
  assert.equal(app.server.posts[0].text, OTHER, "refusé, pas écrasé");
});

// ---- 15. note dépliée
test("la note dépliée le reste après une mise à jour, la note repliée aussi", () => {
  const app = open("calendar", post({ status: "scheduled", scheduledAt: "2026-01-02T10:00:00Z" })), note = () => app.$(".kept-edit");
  app.edits.p1 = "ma retouche"; app.render();
  const toggle = open => { note().open = open; app.d.dispatch(note(), "toggle") };
  assert.equal(note().hasAttribute("open"), false);
  toggle(true); note().querySelector("summary").focus(); app.render();
  assert.equal(note().hasAttribute("open"), true);
  assert.ok(app.d.activeElement === note().querySelector("summary"), "le focus aussi reste sur la note");
  assert.equal(note().querySelector("summary").hasAttribute("tabindex"), false, "et elle reste dans la tabulation");
  toggle(false); app.render();
  assert.equal(note().hasAttribute("open"), false);
});
