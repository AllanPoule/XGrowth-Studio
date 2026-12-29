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
    names: ["edits", "editBases", "pushEdit", "render", "run", "api", "actions", "store", "location", "window", "dropMedia", "localStorage"],
    api: (url, body) => {
      if (url === "/api/reddit") return server.reddit || {};
      if (url === "/api/sources") return {};
      if (url !== "/api/state") return server.onPost ? server.onPost(url, body) : server.post || {};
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
  // comme un clic sur un lien du menu : l'adresse change, puis l'écouteur de app.js
  const navigate = route => { app.location.hash = "#/" + route; for (const { t, f } of app.windowListeners) if (t === "hashchange") f(); };
  return { ...app, server, $, area, type, blur, tick, stateCalls, note, go, navigate };
}
const deferred = () => { let resolve; const promise = new Promise(r => { resolve = r; }); return { promise, resolve }; };

const AID = "Mise à jour en pause : le résultat d'une aide LinkedIn est affiché.";
const liState = (text, version = 1) => ({ ...state([{ ...draft("p1", text, version), account: "li" }]), accounts: [{ name: "li", handle: "li", platform: "linkedin" }] });
// Brouillon LinkedIn retouché, puis aide demandée : le serveur a enregistré la retouche (version 2).
async function openWithAid(act) {
  const app = open([]);
  app.setState(liState("texte d'origine"));
  app.render();
  app.type(app.area("p1"), "ma retouche");
  app.blur();
  app.server.state = liState("ma retouche", 2);
  app.server.post = { hooks: ["PROPOSITION"], text: "PROPOSITION", changes: [], chars: 11, hookChars: 11, suggestions: [{ area: "PROPOSITION", advice: "" }], tics: [{ severity: "haute", rule: "r", excerpt: "PROPOSITION" }] };
  await app.actions[act](app.$(`[data-act="${act}"]`));
  const out = () => app.$('[data-li-out="p1"]').innerHTML;
  assert.match(out(), /PROPOSITION/);
  return { ...app, out };
}

for (const act of ["li-hooks", "li-humanize", "li-audit", "li-tics"]) {
  test(`${act} : la relève n'efface pas le résultat affiché, et la mention dit pourquoi`, async () => {
    const app = await openWithAid(act);
    const before = app.stateCalls();
    await app.tick();

    assert.match(app.out(), /PROPOSITION/);
    assert.equal(app.stateCalls(), before, "aucune requête");
    assert.equal(app.note(), AID);
  });
}

test("aide affichée pendant une panne : la relève voit le retour du serveur sans effacer le résultat", async () => {
  const app = await openWithAid("li-humanize");
  app.blur();
  // la panne commence avant l'aide : la relève interroge quand même
  const box = app.$('[data-li-out="p1"]'), html = box.innerHTML;
  box.innerHTML = "";
  const restore = cut(app);
  await app.tick();
  await app.tick();
  assert.equal(app.note(), OFFLINE);
  box.innerHTML = html;
  restore();
  const before = app.stateCalls();
  await app.tick();

  assert.equal(app.stateCalls(), before + 1, "la requête est bien partie");
  assert.match(app.out(), /PROPOSITION/);
  assert.equal(app.note(), AID);
});

test("la relève repart quand la proposition est appliquée", async () => {
  const app = await openWithAid("li-humanize");
  await app.tick();
  assert.equal(app.note(), AID);
  app.server.state = liState("PROPOSITION", 3);
  await app.actions["li-humanize-apply"](app.$('[data-act="li-humanize-apply"]'));
  assert.equal(app.out(), "");
  assert.equal(app.note(), "", "la mention part avec l'action, sans attendre la relève suivante");

  app.server.state = liState("écrit ailleurs", 4);
  await app.tick();
  assert.equal(app.area("p1").value, "écrit ailleurs");
});

test("la relève repart quand l'écran est quitté, et la mention part aussitôt", async () => {
  const app = await openWithAid("li-audit");
  await app.tick();
  assert.equal(app.note(), AID);
  app.navigate("calendar");
  assert.equal(app.note(), "");

  const before = app.stateCalls();
  await app.tick();
  assert.equal(app.stateCalls(), before + 1);
  assert.equal(app.note(), "");
});

test("quitter l'écran pendant une panne garde la mention des données anciennes", async () => {
  const app = open();
  cut(app);
  await app.tick();
  await app.tick();
  app.navigate("calendar");
  assert.equal(app.note(), OFFLINE);
});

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

// Le serveur n'envoie pas « version » quand elle vaut 0 : un brouillon neuf arrive sans ce champ (KIN-1826).
const fresh = (id, text) => { const { version, ...p } = draft(id, text); return p; };

test("brouillon neuf, sans champ version, retouché : la relève met l'écran à jour et garde la frappe", async () => {
  const app = open([fresh("p1", "texte un")]);
  assert.ok(!("version" in app.server.state.posts[0]));
  app.type(app.area("p1"), "ma retouche");
  app.blur();
  app.server.state = state([fresh("p1", "texte un"), fresh("p2", "texte deux")]);
  await app.tick();

  assert.equal(app.area("p1")?.value, "ma retouche");
  assert.equal(app.area("p2")?.value, "texte deux", "l'autre brouillon arrive à l'écran");
  assert.ok(!app.$('[data-act="ai-show"]'), "aucune version de l'IA n'est annoncée");
});

test("brouillon neuf, sans champ version, retouché : la page rechargée s'ouvre avec la frappe", async () => {
  const before = open([fresh("p1", "texte un")]);
  before.type(before.area("p1"), "ma retouche");
  const kept = before.localStorage.getItem("xg.edit.p1");
  assert.deepEqual(JSON.parse(kept), { text: "ma retouche", base: 0 });

  // nouvelle page : même stockage, mémoire vide, démarrage complet
  const app = loadStudio({
    hash: "#/queue", names: ["boot", "localStorage"],
    api: url => url === "/api/state" ? { ...state([fresh("p1", "texte un")]), settings: { onboarded: true } } : url === "/api/auth/status" ? { authenticated: true } : [],
  });
  const $ = s => app.document.querySelector(s);
  app.localStorage.setItem("xg.edit.p1", kept);
  await app.boot();

  assert.doesNotMatch($("#root").textContent, /Studio injoignable/);
  assert.equal($('[data-edit="p1"]')?.value, "ma retouche");
  assert.ok(!$('[data-act="ai-show"]'));
});

for (const [name, answer, message] of [
  ["rien n'est dû (le serveur rend null)", null, "Rien n'était dû"],
  ["liste vide", [], "Rien n'était dû"],
  ["deux posts traités", [{}, {}], "2 post(s) traité(s)"],
]) {
  test(`« Publier ce qui est dû », ${name} : « ${message} », sans erreur (KIN-1827)`, async () => {
    const app = open();
    app.go("calendar");
    app.server.onPost = url => url === "/api/publish-due" ? answer : {};
    await app.actions["publish-due"](app.$('[data-act="publish-due"]')).catch(() => {});

    assert.deepEqual(app.document.querySelectorAll(".toast.err .toast-msg").map(t => t.textContent), []);
    assert.deepEqual(app.document.querySelectorAll("#toasts-polite .toast-msg").map(t => t.textContent), [message]);
  });
}

for (const [name, answer, message] of [
  ["boîte désactivée ailleurs (le serveur rend null)", null, "Rien à relever (boîte désactivée ?)"],
  ["liste vide", [], "Rien à relever (boîte désactivée ?)"],
  ["deux comptes relevés", [{ new: 2 }, { new: 1 }], "3 nouvelle(s) réponse(s)"],
]) test(`Réponses reçues, « Actualiser », ${name} : « ${message} », sans erreur`, async () => {
  const app = open();
  app.server.state.inboxState = [{ account: "alice", enabled: true, everyMinutes: 60, dailyCap: 100, windowDays: 7, readToday: 0 }];
  app.setState(structuredClone(app.server.state), []);
  app.go("inbox");
  app.server.onPost = url => url === "/api/inbox/sync" ? answer : {};
  const button = app.$('[data-act="inbox-sync"]');
  assert.ok(button, "le bouton est à l'écran");
  await app.actions["inbox-sync"](button).catch(() => {});

  assert.deepEqual(app.document.querySelectorAll(".toast.err .toast-msg").map(t => t.textContent), []);
  assert.deepEqual(app.document.querySelectorAll("#toasts-polite .toast-msg").map(t => t.textContent), [message]);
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

const UNSURE = "Le serveur n'a pas confirmé l'action. Votre texte est conservé : vérifiez le résultat avant de recommencer.";
const reply = (status, json) => async () => ({ status, json });
const badJSON = async () => { throw Object.assign(new Error("Unexpected token <"), { name: "SyntaxError" }); };
const outages = {
  "connexion coupée": unreachable,
  "réponse coupée en route": reply(200, async () => { throw new TypeError("network error"); }),
  502: reply(502, badJSON), 503: reply(503, badJSON), 504: reply(504, badJSON),
};
const image = { size: 10 };

for (const [name, respond] of Object.entries(outages)) {
  test(`lecture sans réponse (${name}) : phrase en français, qui invite à réessayer`, async () => {
    const app = open();
    cut(app, respond);
    await assert.rejects(app.api("/api/state"), { message: DOWN });
  });

  test(`écriture sans réponse (${name}) : l'action a pu réussir, on n'invite pas à la relancer`, async () => {
    const app = open();
    cut(app, respond);
    await assert.rejects(app.api("/api/posts/p1/reject", {}), { message: UNSURE });
  });

  test(`connexion, installation et déconnexion sans réponse (${name}) : phrase d'une lecture`, async () => {
    const app = open();
    cut(app, respond);
    for (const p of ["login", "setup", "logout"]) await assert.rejects(app.api("/api/auth/" + p, {}), { message: DOWN });
  });

  test(`envoi d'image sans réponse (${name}) : même phrase que les autres écritures`, async () => {
    const app = open();
    cut(app, respond);
    await app.dropMedia("p1", image);
    assert.deepEqual(toasts(app), [UNSURE]);
  });
}

test("une réponse illisible sans panne garde son message", async () => {
  const app = open();
  cut(app, reply(200, badJSON));
  await assert.rejects(app.api("/api/state"), { message: "réponse invalide du serveur (200)" });
  await assert.rejects(app.api("/api/posts/p1/reject", {}), { message: "réponse invalide du serveur (200)" });
});

test("envoi d'image : le fichier part tel quel, « Image trop lourde » (413) et la session expirée gardent leur message", async () => {
  const app = open();
  let sent;
  cut(app, async (url, opt) => { sent = { url, opt }; return { status: 413, json: badJSON }; });
  await app.dropMedia("p1", image);
  assert.deepEqual(toasts(app), ["Image trop lourde"]);
  assert.equal(sent.url, "/api/posts/p1/media-file");
  assert.equal(sent.opt.method, "POST");
  assert.equal(sent.opt.credentials, "same-origin");
  assert.ok(sent.opt.body === image);
  assert.equal(JSON.stringify(sent.opt.headers), JSON.stringify({ "X-XGrowth": "1", "Content-Type": "application/octet-stream" }));

  cut(app, async url => ({ status: url.endsWith("/media-file") ? 401 : 200, json: async () => ({ ok: !url.endsWith("/media-file"), data: {} }) }));
  await app.dropMedia("p1", image);
  assert.equal(toasts(app).at(-1), "session expirée");
});

test("envoi d'image : une relève partie avant est ignorée à son retour", async () => {
  const app = open(), slow = deferred();
  app.server.onState = () => slow.promise;
  const stale = app.tick();
  const real = app.window.fetch;
  app.window.fetch = (url, opt) => url.endsWith("/media-file") ? reply(200, async () => ({ ok: true, data: {} }))() : real(url, opt);
  app.server.state = state([{ ...draft("p1", "texte un", 2), mediaFile: "m.png" }]);
  await app.dropMedia("p1", image);
  assert.ok(app.$(".media-thumb"), "l'image est affichée");

  slow.resolve(state([draft("p1", "texte un")]));
  await stale;
  assert.ok(app.$(".media-thumb"), "l'image reste affichée");
});

test("« Écrire vous-même » avec une image non confirmée : le message ne dit pas qu'elle est refusée", async () => {
  const app = open();
  app.go("compose");
  app.server.post = { id: "p1" };
  app.$("#manual").value = "mon texte";
  app.$("#media").files = [image];
  const real = app.window.fetch;
  app.window.fetch = (url, opt) => url.endsWith("/media-file") ? unreachable() : real(url, opt);
  await app.actions.manual(app.$('[data-act="manual"]'));
  assert.ok(toasts(app).includes("Brouillon ajouté, image à vérifier : " + UNSURE));
});

test("« Enregistrer » hors ligne : message en français, texte conservé", async () => {
  const app = open();
  app.type(app.area("p1"), "ma retouche");
  cut(app);
  await assert.rejects(app.run(null, () => app.pushEdit("p1")));

  assert.deepEqual(toasts(app), [UNSURE]);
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
  // on compte les écritures : deux textes identiques ne se distinguent pas une fois écrits
  const el = app.$("#sync-note"), written = [], replace = el._replace;
  el._replace = nodes => { written.push(nodes[0]); replace.call(el, nodes); };
  await app.tick();
  await app.tick();
  assert.deepEqual(written, [], "la mention n'est pas réécrite, donc pas annoncée de nouveau");
  assert.deepEqual(toasts(app), [], "aucun message par relève");

  restore();
  await app.tick();
  assert.deepEqual(written, [""], "retirée une fois");
  assert.deepEqual(toasts(app), ["Le serveur répond de nouveau"]);
  // message fermé : un second, identique, remplacerait le premier sans se voir
  app.document.click(app.$("#toasts .toast-close"));
  assert.deepEqual(toasts(app), []);
  await app.tick();
  assert.deepEqual(toasts(app), [], "annoncé une seule fois");
});

test("un état rechargé par une action retire la mention de pause sans attendre la relève", async () => {
  const app = open();
  app.type(app.$("#who"), "Camille");
  app.blur();
  await app.tick();
  assert.equal(app.note(), PAUSE);
  await app.run(null, () => app.api("/api/posts/p1/reject", {}));
  assert.equal(app.note(), "");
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

// ---- faux conflit après une aide (KIN-1626) : le faux serveur refuse, comme le vrai, une version qui n'est plus la courante
function versioned(app, post) {
  app.server.state = liState(post.text, post.version);
  const cur = () => app.server.state.posts[0];
  app.server.onPost = (url, body) => {
    if (!url.endsWith("/edit")) return { chars: 1, hookChars: 1, tics: [], suggestions: [] };
    if (body.version !== cur().version) throw new Error("le texte a changé entre-temps : rechargez le brouillon avant d'enregistrer");
    app.server.state = liState(body.text, cur().version + 1);
    return structuredClone(cur());
  };
  app.setState(structuredClone(app.server.state));
  app.render();
  const act = name => app.actions[name](app.$(`[data-act="${name}"]`));
  return { cur, act, sent: () => app.calls.filter(c => c.url.endsWith("/edit")).map(c => c.body.version) };
}

test("retouche, aide, nouvelle retouche, enregistrement : aucun conflit, et l'aide reste affichée", async () => {
  const app = open([]), { cur, act, sent } = versioned(app, { text: "origine", version: 1 });
  app.type(app.area("p1"), "première retouche");
  await act("li-audit");
  assert.match(app.$('[data-li-out="p1"]').innerHTML, /Audit/, "aucun rendu : le résultat de l'aide est là");
  app.type(app.area("p1"), "seconde retouche");
  await act("save");
  assert.deepEqual(sent(), [1, 2]);
  assert.equal(cur().text, "seconde retouche");
  assert.deepEqual(toasts(app), ["Enregistré"]);
  assert.equal(app.area("p1").value, "seconde retouche");
});

test("après une aide, un changement fait ailleurs est toujours refusé et rien n'est perdu", async () => {
  const app = open([]), { cur, act, sent } = versioned(app, { text: "origine", version: 1 });
  app.type(app.area("p1"), "première retouche");
  await act("li-audit");
  app.server.state = liState("écrit ailleurs", 3);
  app.type(app.area("p1"), "seconde retouche");
  await assert.rejects(act("save"));
  assert.deepEqual(sent(), [1, 2]);
  assert.equal(cur().text, "écrit ailleurs", "le texte de l'autre onglet n'est pas écrasé");
  assert.match(toasts(app).join(), /Le brouillon a changé sur le serveur/);
  assert.equal(app.area("p1").value, "seconde retouche");
});

// ---- texte affiché quand une retouche attend (KIN-1626)
const KEPT = "Retouche non enregistrée";
for (const [status, extra, screens] of [
  ["draft", {}, ["queue", "home"]],
  ["failed", {}, ["queue"]],
  ["scheduled", { scheduledAt: "2026-01-02T10:00:00Z" }, ["calendar"]],
  ["published", { publishedAt: "2026-01-02T10:00:00Z", campaignId: "c1" }, ["comments"]],
]) {
  const own = status === "draft" || status === "failed";
  test(`post ${status} avec une retouche en attente : ${own ? "la retouche" : "le texte du serveur, et la retouche est signalée"}`, () => {
    const app = open([draft("p1", "texte du serveur")]);
    app.type(app.area("p1"), "ma <b>retouche</b>");
    app.blur();
    app.store.set("cf", "sent");
    app.setState(state([{ ...draft("p1", "texte du serveur"), status, ...extra }]));
    for (const screen of screens) {
      app.go(screen);
      const card = app.$('.tweet[data-id="p1"]'), text = card.querySelector("[data-edit]")?.value ?? card.querySelector(".tw-text").textContent;
      assert.equal(text, own ? "ma <b>retouche</b>" : "texte du serveur", screen);
      const note = card.querySelector(".kept-edit");
      if (own) assert.ok(!note, screen);
      else { assert.match(note.textContent, new RegExp(KEPT)); assert.equal(note.querySelector("div").textContent, "ma <b>retouche</b>"); }
    }
    assert.equal(app.edits.p1, "ma <b>retouche</b>", "la retouche reste dans le navigateur");
  });
}

test("post planifié dont la retouche est identique au texte du serveur : rien à signaler", () => {
  const app = open([draft("p1", "ancien")]);
  app.type(app.area("p1"), "le même texte");
  app.blur();
  app.setState(state([{ ...draft("p1", "le même texte", 2), status: "scheduled", scheduledAt: "2026-01-02T10:00:00Z" }]));
  app.go("calendar");
  assert.ok(!app.$(".kept-edit"));
});

test("réponse Reddit marquée publiée ailleurs : le texte du serveur, et la retouche est signalée", () => {
  const post = { ...draft("p1", "texte du serveur"), kind: "reddit_reply", reddit: { sub: "essai" } };
  const app = open([post]);
  app.store.set("rdf", "drafts");
  app.go("reddit");
  app.type(app.area("p1"), "ma retouche");
  app.blur();
  app.setState(state([{ ...post, status: "handled", handledAt: "2026-01-02T10:00:00Z" }]));
  app.store.set("rdf", "done");
  app.render();
  assert.equal(app.$(".tw-text").textContent, "texte du serveur");
  assert.match(app.$(".kept-edit").textContent, /ma retouche/);
});

// ---- « Actualiser l'écran » (KIN-1829)
const FRESH = "Écran à jour";
const refreshIn = (app, scope) => app.$(`${scope} [data-act="manual-refresh"]`);

test("« Actualiser l'écran » : en haut du menu de bureau et dans le menu mobile, sous un nom qui n'est pas celui du bouton de la Veille", () => {
  const app = open();
  const desk = refreshIn(app, ".side .brand"), mobile = refreshIn(app, "#mnav-menu .mnav-foot");
  assert.ok(desk, "bouton de bureau dans l'en-tête du menu");
  assert.equal(desk.getAttribute("aria-label"), "Actualiser l'écran");
  assert.ok(mobile, "bouton du menu mobile");
  assert.equal(mobile.textContent, "Actualiser l'écran");
  for (const b of [desk, mobile]) assert.equal(b.getAttribute("type"), "button");
});

test("menu mobile : « Actualiser l'écran » laisse « Code source » et « Déconnexion » à leur place, chacun à part", () => {
  const foot = open().document.querySelector("#mnav-menu .mnav-foot");
  assert.deepEqual(foot.children.map(e => e.tagName), ["BUTTON", "BUTTON", "BUTTON", "A", "SPAN", "BUTTON"]);
  const link = foot.querySelector("a.btn");
  assert.equal(link.textContent, "Code source");
  assert.match(link.getAttribute("href"), /^https:/);
});

for (const scope of [".side .brand", "#mnav-menu .mnav-foot"]) {
  test(`« Actualiser l'écran » (${scope}) : recharge, garde la frappe et le focus, puis dit que c'est fait`, async () => {
    const app = open();
    app.type(app.area("p1"), "ma retouche");
    app.server.state = state([draft("p1", "texte un"), draft("p2", "changé ailleurs", 2), draft("p3", "nouveau")]);
    let early;
    app.server.onState = () => { early = toasts(app); return structuredClone(app.server.state); };
    refreshIn(app, scope).focus();
    await app.actions["manual-refresh"](refreshIn(app, scope));

    assert.equal(app.stateCalls(), 1);
    assert.deepEqual(early, [], "rien n'est annoncé avant la réponse");
    assert.deepEqual(toasts(app), [FRESH]);
    assert.equal(app.area("p1").value, "ma retouche");
    assert.equal(app.area("p2").value, "changé ailleurs");
    assert.ok(app.area("p3"), "le nouveau post est à l'écran");
    assert.ok(app.document.activeElement === refreshIn(app, scope), "le focus reste sur le bouton");
  });
}

test("« Actualiser l'écran » en panne : l'erreur est dite, jamais la réussite", async () => {
  const app = open();
  cut(app);
  await assert.rejects(app.actions["manual-refresh"](refreshIn(app, ".side")));
  assert.equal(toasts(app).length, 1);
  assert.match(toasts(app)[0], /Le serveur ne répond pas/);
});

for (const act of ["li-hooks", "li-humanize", "li-audit", "li-tics"]) {
  test(`${act} : « Actualiser l'écran » garde le résultat affiché`, async () => {
    const app = await openWithAid(act);
    const html = app.out();
    app.server.state = { ...liState("ma retouche", 2), posts: [...liState("ma retouche", 2).posts, { ...draft("p2", "nouveau"), account: "li" }] };
    await app.actions["manual-refresh"](refreshIn(app, ".side"));

    assert.ok(app.area("p2"), "l'écran a bien été redessiné");
    assert.equal(app.out(), html);
    assert.equal(app.document.querySelectorAll('[data-li-out="p1"]').length, 1, "une seule zone par post");
    assert.deepEqual(toasts(app), [FRESH]);
  });
}

test("Humanizer : la version proposée s'applique encore après « Actualiser l'écran »", async () => {
  const app = await openWithAid("li-humanize");
  await app.actions["manual-refresh"](refreshIn(app, ".side"));
  app.server.state = liState("PROPOSITION", 3);
  await app.actions["li-humanize-apply"](app.$('[data-act="li-humanize-apply"]'));
  assert.deepEqual(app.calls.find(c => c.url.endsWith("/humanize/apply")).body, { text: "PROPOSITION" });
  assert.equal(app.out(), "", "proposition appliquée : la zone se vide, comme avant");
});

test("« Actualiser l'écran » : l'aide d'un post qui n'est plus à valider part avec lui", async () => {
  const app = await openWithAid("li-audit");
  app.server.state = liState("ma retouche", 2);
  app.server.state.posts[0].status = "rejected";
  await app.actions["manual-refresh"](refreshIn(app, ".side"));
  assert.equal(app.document.querySelectorAll("[data-li-out]").length, 0);
  assert.deepEqual(toasts(app), [FRESH]);
});

// ---- pause persistante de la relève et actualisation manuelle (WCAG 2.2 SC 2.2.2 & 4.1.3)
const USER_PAUSE = "Mise à jour automatique en pause.";

test("les barres bureau (.sidefoot) et mobile (.mnav-foot) affichent le bouton de pause", () => {
  const app = open();
  for (const [scope, labelCheck] of [[".sidefoot", b => b.getAttribute("aria-label")], [".mnav-foot", b => b.textContent]]) {
    const pause = app.$(`${scope} [data-act="poll-pause"]`);
    assert.ok(pause, `${scope} contient le bouton de pause`);
    assert.equal(pause.getAttribute("type"), "button");
    assert.equal(pause.getAttribute("aria-pressed"), "false");
    assert.ok(labelCheck(pause).trim().length > 0, `${scope} : nom accessible présent sur pause`);
  }
  const mPause = app.$('.mnav-foot [data-act="poll-pause"]');
  const mManual = app.$('.mnav-foot [data-act="manual-refresh"]');
  assert.ok(mPause.nextElementSibling === mManual, ".mnav-foot : Actualiser l'écran est juste à côté de la pause");
});

test("mettre en pause : persiste xg.pollPaused, annonce une seule fois, garde le focus et bloque les relèves", async () => {
  const app = open();
  const ta = app.area("p1");
  const btn = app.$('.sidefoot [data-act="poll-pause"]');
  btn.focus();
  await app.document.click(btn);

  assert.equal(app.store.get("pollPaused"), "true");
  assert.equal(btn.getAttribute("aria-pressed"), "true");
  assert.equal(app.$('.mnav-foot [data-act="poll-pause"]').getAttribute("aria-pressed"), "true");
  assert.ok(app.document.activeElement === btn, "le focus reste sur le bouton de pause");
  assert.equal(app.note(), USER_PAUSE);

  const el = app.$("#sync-note"), written = [], replace = el._replace;
  el._replace = nodes => { written.push(nodes[0]); replace.call(el, nodes); };
  app.server.state = state([draft("p1", "modifié sur serveur", 2)]);
  await app.tick();
  await app.tick();

  assert.equal(app.stateCalls(), 0, "aucune requête /api/state en pause");
  assert.ok(app.area("p1") === ta, "#root n'est pas redessiné");
  assert.deepEqual(written, [], "aucune réécriture de #sync-note sur les ticks suivants");
});

test("relève déjà en cours au moment de la pause : la réponse tardive est ignorée sans redessiner #root", async () => {
  const app = open(), slow = deferred();
  const ta = app.area("p1");
  app.server.onState = () => slow.promise;
  const pending = app.tick();

  await app.document.click(app.$('.sidefoot [data-act="poll-pause"]'));
  assert.equal(app.note(), USER_PAUSE);

  slow.resolve(state([draft("p1", "réponse tardive", 2), draft("p9", "nouveau")]));
  await pending;

  assert.equal(app.stateCalls(), 1, "la requête était déjà partie");
  assert.ok(app.area("p1") === ta, "#root n'est pas reconstruit");
  assert.ok(!app.area("p9"), "le nouveau post n'est pas injecté");
  assert.equal(app.note(), USER_PAUSE);
});

test("Actualiser en pause : charge /api/state, met à jour #root, garde la pause et conserve le focus", async () => {
  const app = open();
  await app.document.click(app.$('.sidefoot [data-act="poll-pause"]'));
  assert.equal(app.note(), USER_PAUSE);

  const el = app.$("#sync-note"), written = [], replace = el._replace;
  el._replace = nodes => { written.push(nodes[0]); replace.call(el, nodes); };

  app.server.state = state([draft("p1", "texte actualisé", 2), draft("p3", "nouveau post")]);
  const refreshBtn = refreshIn(app, ".side .brand");
  refreshBtn.focus();
  await app.actions["manual-refresh"](refreshBtn);

  assert.equal(app.stateCalls(), 1);
  assert.equal(app.area("p1").value, "texte actualisé");
  assert.ok(app.area("p3"), "le nouveau post apparaît");
  assert.equal(app.store.get("pollPaused"), "true", "la pause reste active");
  assert.equal(app.$('.sidefoot [data-act="poll-pause"]').getAttribute("aria-pressed"), "true");
  assert.equal(app.note(), USER_PAUSE);
  assert.deepEqual(written, [], "la mention de pause n'est pas réannoncée");
  assert.equal(app.document.activeElement.dataset.act, "manual-refresh", "le focus revient sur Actualiser");

  // Les ticks automatiques restent bloqués après l'actualisation manuelle
  await app.tick();
  assert.equal(app.stateCalls(), 1);
});

test("reprendre la relève : efface la mention, enregistre l'état actif et laisse les ticks suivants fonctionner", async () => {
  const app = open();
  const btn = app.$('.sidefoot [data-act="poll-pause"]');
  btn.focus();
  await app.document.click(btn);
  assert.equal(app.note(), USER_PAUSE);

  await app.document.click(btn);
  assert.equal(app.store.get("pollPaused"), "false");
  assert.equal(btn.getAttribute("aria-pressed"), "false");
  assert.equal(app.$('.mnav-foot [data-act="poll-pause"]').getAttribute("aria-pressed"), "false");
  assert.equal(app.note(), "");
  assert.ok(app.document.activeElement === btn, "le focus reste sur le bouton");

  app.server.state = state([draft("p1", "repris", 2)]);
  await app.tick();
  assert.equal(app.stateCalls(), 1);
  assert.equal(app.area("p1").value, "repris");
});

test("pause persistée dans localStorage : conservée au rechargement et au changement d'écran", async () => {
  const app = open();
  app.store.set("pollPaused", "true");
  app.render();
  assert.equal(app.$('.sidefoot [data-act="poll-pause"]').getAttribute("aria-pressed"), "true");
  assert.equal(app.$('.mnav-foot [data-act="poll-pause"]').getAttribute("aria-pressed"), "true");

  app.navigate("calendar");
  assert.equal(app.note(), USER_PAUSE);
  await app.tick();
  assert.equal(app.stateCalls(), 0, "toujours en pause après changement d'écran");
});

test("panne réseau puis pause puis actualisation manuelle : retour annoncé et pause conservée", async () => {
  const app = open();
  const restore = cut(app);
  await app.tick();
  await app.tick();
  assert.equal(app.note(), OFFLINE);

  await app.document.click(app.$('.sidefoot [data-act="poll-pause"]'));
  assert.equal(app.note(), OFFLINE, "la mention hors ligne reste visible tant que le serveur n'a pas répondu");
  const before = app.stateCalls();
  await app.tick();
  assert.equal(app.stateCalls(), before, "plus de relève automatique en pause");

  restore();
  await app.actions["manual-refresh"](refreshIn(app, ".side .brand"));
  assert.deepEqual(toasts(app), ["Le serveur répond de nouveau", FRESH]);
  assert.equal(app.note(), USER_PAUSE, "la mention de pause revient une fois le serveur joignable");
  assert.equal(app.store.get("pollPaused"), "true");
});
