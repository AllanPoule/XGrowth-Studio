"use strict";
// node --test web/refresh.test.js : la relève automatique, exécutée pour de vrai (KIN-1568).
// On compare deux nœuds avec assert.ok(a === b), jamais assert.equal : un échec afficherait tout le faux DOM.
const test = require("node:test");
const assert = require("node:assert/strict");
const fs = require("node:fs");
const path = require("node:path");
const { loadStudio } = require("../scripts/minidom.js");

const PAUSE = "Mise à jour en pause : saisie en cours ou non enregistrée.";
const draft = (id, text, version = 1) => ({ id, account: "moi", text, status: "draft", version, createdAt: "2026-01-01T10:00:00Z" });
const state = posts => ({ accounts: [{ name: "moi", handle: "moi" }], posts, items: [], learnings: [], rules: [], log: [], calendar: [], settings: {} });

// Studio ouvert sur « À valider ». server.state est ce que rend GET /api/state ; server.onState, s'il est posé,
// répond à sa place et une seule fois (requête lente, action pendant la requête…).
function open(posts = [draft("p1", "texte un"), draft("p2", "texte deux")]) {
  const server = { state: state(posts), onState: null };
  const app = loadStudio({
    hash: "#/queue",
    names: ["edits", "editBases", "pushEdit", "render", "run", "api", "actions", "store", "location", "window"],
    api: url => {
      if (url === "/api/reddit") return server.reddit || {};
      if (url === "/api/sources") return {};
      if (url !== "/api/state") return server.post || {};
      const f = server.onState;
      server.onState = null;
      return f ? f() : structuredClone(server.state);
    },
  });
  app.document.hidden = false; // le faux DOM naît masqué, et un onglet masqué ne relève rien
  app.setState(structuredClone(server.state));
  app.render();
  const $ = s => app.document.querySelector(s);
  const area = id => $(`[data-edit="${id}"]`);
  const type = (el, value) => { el.focus(); el.value = value; el.oninput?.({ target: el }); app.document.dispatch(el, "input"); };
  const blur = () => { app.document._active = null; };
  assert.equal(app.intervals.length, 1, "une seule relève programmée");
  assert.equal(app.intervals[0].ms, 25000);
  const tick = app.intervals[0].f;
  const stateCalls = () => app.calls.filter(c => c.url === "/api/state").length;
  const note = () => $("#sync-note").textContent;
  const go = route => { app.location.hash = "#/" + route; app.render(); };
  return { ...app, server, $, area, type, blur, tick, stateCalls, note, go };
}
const deferred = () => { let resolve; const promise = new Promise(r => { resolve = r; }); return { promise, resolve }; };

test("avec un texte en attente, la relève met à jour les compteurs et les autres posts, sans toucher au texte ni à sa version de base", async () => {
  const app = open();
  app.type(app.area("p1"), "ma retouche non enregistrée");
  app.blur();
  // le serveur change aussi le post retouché, et en ajoute un
  app.server.state = state([draft("p1", "texte réécrit ailleurs", 2), draft("p2", "texte deux, mis à jour", 2), draft("p3", "nouveau post")]);
  await app.tick();

  assert.equal(app.area("p1").value, "ma retouche non enregistrée");
  assert.equal(app.editBases.p1, 1);
  assert.equal(app.area("p2").value, "texte deux, mis à jour");
  assert.equal(app.area("p3").value, "nouveau post");
  assert.equal(app.$('.nav a[href="#/queue"] .count').textContent, "3");
  assert.equal(app.note(), "");

  await app.pushEdit("p1");
  assert.deepEqual(app.calls.at(-1), { url: "/api/posts/p1/edit", body: { text: "ma retouche non enregistrée", version: 1, clear: false } });
});

test("aucun rendu pendant la saisie : le champ sélectionné retient la relève, et l'écran le dit", async () => {
  const app = open();
  const ta = app.area("p1");
  app.type(ta, "en train d'écrire");
  app.server.state = state([draft("p1", "autre", 2), draft("p2", "neuf", 2)]);
  await app.tick();

  assert.ok(app.area("p1") === ta, "le champ n'est pas reconstruit");
  assert.equal(app.stateCalls(), 0);
  assert.equal(app.note(), PAUSE);

  app.blur();
  await app.tick();
  assert.ok(app.area("p1") !== ta, "la relève reprend après la saisie");
  assert.equal(app.note(), "");
});

test("un formulaire modifié retient encore la relève, même sans champ sélectionné", async () => {
  const app = open();
  app.type(app.$("#who"), "Camille");
  app.blur();
  await app.tick();

  assert.equal(app.stateCalls(), 0);
  assert.equal(app.note(), PAUSE);
});

test("un brouillon retouché dans « Tout juste écrits » retient la relève : un rendu retirerait le bloc", async () => {
  const app = open([]);
  app.go("compose");
  app.server.post = [{ id: "p9" }];
  app.server.state = state([draft("p9", "post tout juste écrit")]);
  await app.actions.generate(app.$('[data-act="generate"]'));
  app.type(app.area("p9"), "ma retouche");
  app.blur();
  const before = app.stateCalls();
  await app.tick();

  assert.equal(app.stateCalls(), before);
  assert.equal(app.area("p9").value, "ma retouche");
});

test("Reddit : le compteur arrivé en retard ne redessine pas pendant la saisie d'un brouillon", async () => {
  const reddit = { ...draft("r1", "réponse"), kind: "reddit_reply", reddit: { sub: "test" } };
  const app = open([reddit]), late = deferred();
  app.server.reddit = late.promise;
  app.go("reddit");
  app.store.set("rdf", "drafts");
  app.render();
  const ta = app.area("r1");
  app.type(ta, "réponse retouchée");
  late.resolve({ accounts: [] });
  await new Promise(r => setImmediate(r));

  assert.ok(app.area("r1") === ta, "aucun rendu");
});

test("une seule requête d'état à la fois", async () => {
  const app = open(), slow = deferred();
  app.server.onState = () => slow.promise;
  const first = app.tick();
  await app.tick();
  await app.tick();
  assert.equal(app.stateCalls(), 1);

  slow.resolve(app.server.state);
  await first;
  await app.tick();
  assert.equal(app.stateCalls(), 2, "la relève suivante repart");
});

test("champ sélectionné pendant la requête : S n'est pas touché, l'enregistrement garde la version vue à l'écran", async () => {
  const app = open(), slow = deferred();
  app.server.onState = () => slow.promise;
  const pending = app.tick();
  const ta = app.area("p1");
  ta.focus(); // clic sans frappe
  slow.resolve(state([draft("p1", "TEXTE ÉCRIT AILLEURS", 2), draft("p2", "texte deux")]));
  await pending;

  assert.ok(app.area("p1") === ta, "aucun rendu");
  assert.equal(app.note(), PAUSE);
  app.type(ta, "texte un, complété");
  assert.equal(app.editBases.p1, 1, "S porte encore la version affichée : le serveur verra le conflit");
});

test("action en cours au retour de la requête : la réponse est ignorée", async () => {
  const app = open(), slow = deferred(), action = deferred();
  app.server.onState = () => slow.promise;
  const pending = app.tick();
  const running = app.run(null, () => action.promise, null, { noReload: true });
  slow.resolve(state([draft("p9", "réponse à ignorer")]));
  await pending;

  assert.equal(app.stateCalls(), 1, "la requête est bien partie");
  assert.ok(app.area("p1"), "l'écran n'a pas changé");
  assert.ok(!app.area("p9"));
  action.resolve({});
  await running;
});

test("onglet masqué ou action déjà en cours : aucune requête", async () => {
  const app = open(), action = deferred();
  app.document.hidden = true;
  await app.tick();
  app.document.hidden = false;
  const running = app.run(null, () => action.promise, null, { noReload: true });
  await app.tick();
  assert.equal(app.stateCalls(), 0);
  action.resolve({});
  await running;
});

test("une relève partie avant une action de l'utilisateur est ignorée à son retour", async () => {
  const app = open(), slow = deferred();
  app.server.onState = () => slow.promise;
  const stale = app.tick();
  // l'action commence et se termine pendant la requête : ni busy ni saisie au retour
  app.server.state = state([draft("p2", "texte deux")]);
  await app.run(null, () => app.api("/api/posts/p1/reject", { reason: "" }));
  assert.ok(!app.area("p1"), "le post rejeté a disparu");

  slow.resolve(state([draft("p1", "texte un"), draft("p2", "texte deux")]));
  await stale;
  assert.ok(!app.area("p1"), "le post rejeté ne revient pas");
});

for (const [when, finishFirst] of [["finit avant son retour", true], ["est encore en cours à son retour", false]]) {
  test(`une relève partie pendant une écriture est ignorée quand l'écriture ${when}`, async () => {
    const app = open(), write = deferred(), slow = deferred();
    app.server.post = write.promise;
    const posting = app.api("/api/posts/p1/reject", { reason: "" }); // hors run() : busy reste faux
    app.server.onState = () => slow.promise;
    const stale = app.tick();
    if (finishFirst) { write.resolve({}); await posting; }
    slow.resolve(state([draft("p9", "état d'avant l'écriture")]));
    await stale;

    assert.equal(app.stateCalls(), 1, "la requête est bien partie");
    assert.ok(!app.area("p9"));
    write.resolve({});
    await posting;
  });
}

test("un écran d'accès ou une fenêtre ouverts pendant la requête ne sont pas recouverts", async () => {
  const app = open(), slow = deferred();
  app.server.onState = () => slow.promise;
  const pending = app.tick();
  app.$("#root").innerHTML = '<div class="overlay" id="assistant"></div>';
  slow.resolve(app.server.state);
  await pending;

  assert.equal(app.stateCalls(), 1, "la requête est bien partie");
  assert.ok(app.$("#assistant"));
});

const DOWN = "Le serveur ne répond pas. Votre texte est conservé : réessayez dans un instant.";
const OFFLINE = "Le serveur ne répond pas : les données affichées datent. Nouvel essai automatique.";
const toasts = app => app.document.querySelectorAll("#toasts .toast-msg").map(t => t.textContent);
const unreachable = () => Promise.reject(new TypeError("Failed to fetch"));
// remplace fetch par une panne réseau réelle (rejet), pas par une réponse 500
function cut(app, respond = unreachable) {
  const real = app.window.fetch;
  app.window.fetch = (url, opt) => { app.calls.push({ url }); return respond(url, opt); };
  return () => { app.window.fetch = real; };
}

test("serveur injoignable : api() répond en français, jamais avec le message du navigateur", async () => {
  const app = open();
  const reply = (status, json) => async () => ({ status, json });
  const badJSON = async () => { throw Object.assign(new Error("Unexpected token <"), { name: "SyntaxError" }); };
  for (const respond of [unreachable, reply(502, badJSON), reply(503, badJSON), reply(504, badJSON), reply(200, async () => { throw new TypeError("network error"); })]) {
    cut(app, respond);
    await assert.rejects(app.api("/api/state"), { message: DOWN });
    await assert.rejects(app.api("/api/posts/p1/reject", {}), { message: DOWN });
  }
  cut(app, reply(200, badJSON));
  await assert.rejects(app.api("/api/state"), { message: "réponse invalide du serveur (200)" });
});

test("« Enregistrer » hors ligne : message en français, texte conservé", async () => {
  const app = open();
  app.type(app.area("p1"), "ma retouche");
  cut(app);
  await assert.rejects(app.run(null, () => app.pushEdit("p1")));

  assert.deepEqual(toasts(app), [DOWN]);
  assert.equal(app.edits.p1, "ma retouche");
  assert.equal(app.area("p1").value, "ma retouche");
});

test("« Restaurer » hors ligne : le texte non enregistré reste", async () => {
  const app = open();
  app.type(app.area("p1"), "ma retouche");
  app.blur();
  cut(app);
  await assert.rejects(app.actions.restore({ dataset: { id: "p1", idx: "0" }, getAttribute: () => null, setAttribute() {}, removeAttribute() {}, innerHTML: "", textContent: "" }));
  assert.equal(app.edits.p1, "ma retouche");
});

test("relèves en échec : la mention vient au deuxième échec, sans message répété, puis part au retour", async () => {
  const app = open();
  const restore = cut(app);
  await app.tick();
  assert.equal(app.note(), "", "un échec isolé ne dit rien");
  await app.tick();
  assert.equal(app.note(), OFFLINE);
  const node = app.$("#sync-note").childNodes[0];
  await app.tick();
  await app.tick();
  assert.ok(app.$("#sync-note").childNodes[0] === node, "la mention n'est pas réécrite, donc pas annoncée de nouveau");
  assert.deepEqual(toasts(app), [], "aucun message par relève");

  restore();
  await app.tick();
  assert.equal(app.note(), "");
  assert.deepEqual(toasts(app), ["Le serveur répond de nouveau"]);
  await app.tick();
  assert.deepEqual(toasts(app), ["Le serveur répond de nouveau"]);
});

test("tant que tout va bien, aucun message ; un état reçu par une action retire aussi la mention", async () => {
  const app = open();
  await app.tick();
  assert.deepEqual(toasts(app), [], "aucun « de nouveau » sans panne");

  const restore = cut(app);
  await app.tick();
  await app.tick();
  restore();
  await app.api("/api/state"); // hors relève
  assert.equal(app.note(), "");
  assert.deepEqual(toasts(app), ["Le serveur répond de nouveau"]);
});

test("un succès entre deux échecs remet le compte à zéro", async () => {
  const app = open();
  let restore = cut(app);
  await app.tick();
  restore();
  await app.tick();
  cut(app);
  await app.tick();
  assert.equal(app.note(), "");
});

test("serveur muet puis saisie : la relève voit le retour sans toucher à S ni à l'écran", async () => {
  const app = open();
  const restore = cut(app);
  await app.tick();
  await app.tick();
  const ta = app.area("p1");
  ta.focus();
  await app.tick();
  assert.equal(app.note(), OFFLINE, "toujours muet : la mention reste");
  assert.equal(app.stateCalls(), 3);

  restore();
  app.server.state = state([draft("p1", "autre", 2)]);
  await app.tick();
  assert.ok(app.area("p1") === ta, "aucun rendu");
  assert.equal(app.note(), PAUSE);
  app.type(ta, "complété");
  assert.equal(app.editBases.p1, 1);
});

test("une session expirée pendant la relève n'est pas comptée comme une panne", async () => {
  const app = open();
  cut(app, async url => ({ status: url === "/api/state" ? 401 : 200, json: async () => ({ ok: url !== "/api/state", data: {} }) }));
  await app.tick();
  app.$("#root").innerHTML = '<div id="view"></div>';
  await app.tick();
  assert.equal(app.note(), "");
});

test("la relève a une échéance : sans réponse, elle ne bloque pas les suivantes", async () => {
  const app = open();
  let signal;
  app.window.AbortSignal = AbortSignal;
  cut(app, async (url, opt) => { signal = opt.signal; throw new Error("coupé"); });
  await app.tick();
  assert.ok(signal instanceof AbortSignal);
});

test("la mention de la relève est dans la page servie", () => {
  assert.match(fs.readFileSync(path.join(__dirname, "index.html"), "utf8"), /<div id="sync-note" role="status"><\/div>/);
});
