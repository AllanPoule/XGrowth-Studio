"use strict";
// node --test web/rewrite.test.js : une frappe gardée pendant que l'IA écrit ne masque plus sa version (KIN-1648).
// On compare deux nœuds avec assert.ok(a === b), jamais assert.equal : un échec afficherait tout le faux DOM.
const test = require("node:test");
const assert = require("node:assert/strict");
const { loadStudio } = require("../scripts/minidom.js");

const AI = "version <b>de l'IA</b>", MINE = "ma frappe", KEPT = "Votre frappe est gardée à l'écran, la version de l'IA est prête.";
const settle = async () => { for (let i = 0; i < 8; i++) await new Promise(r => setImmediate(r)) };
const deferred = () => { let resolve; const promise = new Promise(r => { resolve = r }); return { promise, resolve } };

// Brouillon LinkedIn, serveur comme le vrai : version à chaque écriture, base périmée refusée.
// hooks retient une réponse : ai (texte déjà écrit), edit (déjà enregistré), state (rechargement).
// version 0 : le champ est absent, comme dans la réponse du vrai serveur.
function open(route = "queue", version = 1) {
  const hooks = {}, server = {
    accounts: [{ name: "li", handle: "li", platform: "linkedin", timezone: "UTC" }],
    posts: [{ id: "p1", account: "li", kind: route === "replies" ? "reply" : "", text: "origine", status: "draft", ...(version ? { version } : {}), createdAt: "2026-01-01T10:00:00Z" }],
    items: [], learnings: [], rules: [], log: [], calendar: [], settings: {},
  };
  const app = loadStudio({
    hash: "#/" + route, names: ["edits", "render", "window", "poll"],
    api: async (url, body) => {
      const cur = server.posts[0], write = text => { Object.assign(cur, { text, version: (cur.version || 0) + 1 }); return structuredClone(cur) };
      if (url === "/api/state") { await hooks.state?.(); return structuredClone(server) }
      if (url.endsWith("/edit")) {
        if (body.version !== (cur.version || 0)) throw new Error("le texte a changé entre-temps : rechargez le brouillon avant d'enregistrer");
        const r = write(body.text);
        await hooks.edit?.();
        return r;
      }
      if (url.endsWith("/humanize")) return { text: AI, changes: [] };
      if (url.endsWith("/hooks")) return { hooks: ["accroche"] };
      if (/\/(rewrite|apply)$/.test(url)) { const r = write(AI); await hooks.ai?.(); return r }
      return {};
    },
  });
  app.document.hidden = false;
  app.setState(structuredClone(server), []);
  app.render();
  const d = app.document, $ = s => d.querySelector(s);
  return {
    ...app, d, $, server, hooks,
    area: () => $('[data-edit="p1"]'), btn: act => $(`[data-act="${act}"]`),
    type(v) { const el = this.area(); el.focus(); el.value = v; el.oninput(); d.dispatch(el, "input") },
    // au clavier : Entrée sur le bouton
    press(act) { const b = this.btn(act); b.focus(); assert.ok(d.activeElement === b, act + " s'atteint au clavier"); return d.pressEnter().done },
    ask() { $('[data-fb="p1"]').value = "plus court"; return this.press("rewrite") },
    toasts: () => d.querySelectorAll("#toasts-polite .toast-msg").map(t => t.textContent),
    errors: () => d.querySelectorAll(".toast.err .toast-msg").map(t => t.textContent),
  };
}
// Réécriture lente, avec une frappe pendant l'attente
async function typedWhileWaiting(route) {
  const app = open(route), slow = deferred();
  app.hooks.ai = () => slow.promise;
  const done = app.ask();
  await settle();
  app.type(MINE);
  slow.resolve();
  await done;
  return app;
}

for (const route of ["queue", "replies"]) {
  test(`${route} : frappe pendant l'attente, le message et la carte disent que la version de l'IA est prête`, async () => {
    const app = await typedWhileWaiting(route);
    assert.deepEqual(app.toasts(), ["Réécrit. " + KEPT], "dans la zone annoncée");
    assert.equal(app.area().value, MINE);
    assert.match(app.$("#view").textContent, new RegExp(KEPT));
    assert.equal(app.btn("ai-show").getAttribute("aria-expanded"), "false");
  });
}

test("brouillon neuf, sans champ version : la frappe est gardée et annoncée, un rendu pendant l'attente ne casse rien", async () => {
  const app = open("queue", 0), slow = deferred();
  assert.ok(!("version" in app.server.posts[0]));
  app.hooks.ai = () => slow.promise;
  const done = app.ask();
  await settle();
  app.type(MINE);
  app.render();
  assert.equal(app.area()?.value, MINE);
  assert.ok(!app.btn("ai-show"), "la réponse n'est pas encore là : rien n'est annoncé");
  slow.resolve();
  await done;

  assert.deepEqual(app.toasts(), ["Réécrit. " + KEPT]);
  assert.deepEqual(app.errors(), []);
  assert.equal(app.area().value, MINE);
  assert.match(app.$("#view").textContent, new RegExp(KEPT));
  assert.ok(app.btn("ai-show"));
});

test("le bouton montre la version de l'IA sans toucher à la frappe, et reste ouvert après une mise à jour", async () => {
  const app = await typedWhileWaiting(), box = () => app.$("#ai-p1");
  assert.ok(box().classList.contains("hidden"));
  await app.press("ai-show");
  assert.ok(!box().classList.contains("hidden"));
  assert.equal(box().querySelector(".sample").textContent, AI, "le texte tel quel, sans balise interprétée");
  assert.equal(app.area().value, MINE);
  assert.equal(app.edits.p1, MINE);
  await app.poll();
  assert.ok(!box().classList.contains("hidden"));
  assert.equal(app.btn("ai-show").getAttribute("aria-expanded"), "true");
  assert.ok(app.d.activeElement === app.btn("ai-show"));
  await app.press("ai-show");
  app.render();
  assert.ok(box().classList.contains("hidden"));
});

test("la frappe n'est effacée que par un clic confirmé", async () => {
  const app = await typedWhileWaiting();
  await app.press("ai-show");
  let asked = "";
  app.window.confirm = q => { asked = q; return false };
  await app.press("ai-take");
  assert.match(asked, /sera effacé/);
  assert.equal(app.area().value, MINE);
  assert.equal(app.edits.p1, MINE);
  app.window.confirm = () => true;
  await app.press("ai-take");
  assert.equal(app.area().value, AI);
  assert.equal(app.edits.p1, undefined);
  assert.ok(!app.btn("ai-show"));
  assert.ok(app.d.activeElement === app.$('#view article[data-id="p1"]'), "le focus reste sur le post");
  // la suite part de la version de l'IA, sans conflit
  app.type(AI + " relue");
  await app.press("save");
  assert.deepEqual(app.errors(), []);
  assert.equal(app.server.posts[0].text, AI + " relue");
});

test("sans frappe pendant l'attente, rien ne change", async () => {
  const app = open();
  app.type("retouche d'avant");
  await app.ask();
  assert.deepEqual(app.toasts(), ["Réécrit"]);
  assert.equal(app.area().value, AI);
  assert.ok(!app.btn("ai-show"));
  // une frappe faite après n'est pas prise pour une frappe gardée
  app.type("retouche d'après");
  app.render();
  assert.ok(!app.btn("ai-show"));
});

test("frappe après la réponse, pendant le rechargement : elle est signalée aussi", async () => {
  const app = open(), slow = deferred();
  app.hooks.state = () => slow.promise;
  const done = app.ask();
  await settle();
  app.type(MINE);
  slow.resolve();
  await done;
  assert.deepEqual(app.toasts(), ["Réécrit", KEPT]);
  assert.equal(app.area().value, MINE);
  assert.ok(app.btn("ai-show"));
});

test("rechargement en échec : la carte montre la version de l'IA à la mise à jour suivante", async () => {
  const app = open(), slow = deferred();
  app.hooks.ai = () => slow.promise;
  app.hooks.state = () => { throw new Error("panne") };
  const done = app.ask();
  await settle();
  app.type(MINE);
  slow.resolve();
  await done;
  assert.deepEqual(app.errors(), ["panne"]);
  assert.ok(!app.btn("ai-show"));
  app.hooks.state = null;
  app.d._active = null;
  await app.poll();
  assert.equal(app.area().value, MINE);
  assert.ok(app.btn("ai-show"));
});

test("enregistrer la frappe : le conflit s'affiche d'abord, la version de l'IA reste proposée, puis la note part", async () => {
  const app = await typedWhileWaiting();
  await app.press("save");
  assert.match(app.errors().join(), /a changé sur le serveur/);
  assert.equal(app.server.posts[0].text, AI);
  assert.ok(app.btn("ai-show"));
  await app.press("save");
  assert.equal(app.server.posts[0].text, MINE);
  assert.ok(!app.btn("ai-show"));
});

for (const [aid, apply, done] of [
  ["li-hooks", "li-hook-apply", "Accroche appliquée : contrôle anti-tics à relancer"],
  ["li-humanize", "li-humanize-apply", "Version appliquée : contrôle anti-tics à relancer"],
]) {
  test(`${apply} : une frappe faite après la proposition est gardée, et la version appliquée se voit`, async () => {
    const app = open();
    await app.press(aid);
    app.type(MINE);
    await app.press(apply);
    assert.deepEqual(app.toasts(), [`${done}. ${KEPT}`]);
    assert.equal(app.area().value, MINE);
    await app.press("ai-show");
    assert.equal(app.$("#ai-p1 .sample").textContent, AI);
  });

  test(`${apply} : sans frappe, le message ne change pas`, async () => {
    const app = open();
    await app.press(aid);
    await app.press(apply);
    assert.deepEqual(app.toasts(), [done]);
    assert.equal(app.area().value, AI);
    assert.ok(!app.btn("ai-show"));
  });
}

test("frappe enregistrée pendant qu'on tape encore : la note restée à l'écran n'efface plus rien", async () => {
  const app = await typedWhileWaiting(), slow = deferred();
  await app.press("ai-show");
  await app.press("save"); // conflit annoncé
  app.hooks.edit = () => slow.promise;
  const saving = app.press("save");
  await settle();
  app.type(MINE + " encore");
  slow.resolve();
  await saving;
  await app.press("ai-take");
  assert.match(app.errors().at(-1), /Rien n'est remplacé/);
  assert.equal(app.edits.p1, MINE + " encore");
  assert.equal(app.area().value, MINE + " encore");
  assert.ok(!app.btn("ai-show"));
});

test("frappe ramenée au texte de l'IA : la note part, et ne revient pas à la frappe suivante", async () => {
  const app = await typedWhileWaiting();
  app.type(AI);
  app.render();
  assert.ok(!app.btn("ai-show"), "rien n'est masqué");
  await app.press("save"); // rien à enregistrer
  app.type("nouvelle retouche");
  app.render();
  assert.ok(!app.btn("ai-show"), "cette retouche part de la version de l'IA");
});
