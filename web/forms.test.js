"use strict";
// node --test web/forms.test.js : un champ modifié et pas enregistré survit à un écran redessiné par une autre action
// (KIN-1736). Chaque réponse est lente : elle n'arrive que quand le test la libère.
// On compare deux nœuds avec assert.ok(a === b), jamais assert.equal : un échec afficherait tout le faux DOM.
const test = require("node:test");
const assert = require("node:assert/strict");
const { loadStudio } = require("../scripts/minidom.js");

const settle = async () => { for (let i = 0; i < 8; i++) await new Promise(r => setImmediate(r)) };
const deferred = () => { let resolve; const promise = new Promise(r => { resolve = r }); return { promise, resolve } };
const trim = o => JSON.parse(JSON.stringify(o), (k, v) => typeof v === "string" ? v.trim() : v);
const A = '[data-acc="alice"] ', C1 = '[data-camp="c1"] ', NEW = '[data-camp=""] ', TYPES = "#tune-common [data-types] ";
const pain = id => ({ id, text: "douleur " + id, searches: ["recherche"], solution: "solution", verifiedOn: "ici", active: true });
const camp = id => ({ id, name: "Campagne " + id, account: "alice", active: false, repliesPerDay: 10, gapMinutes: 15, authorCooldown: 7, searchesPerDay: 12, hours: "08-22", notes: "", pains: [pain(id + "a"), pain(id + "b")] });

// Le serveur range ce qu'il reçoit, sans les espaces autour. hooks[url] retient ou fait échouer une réponse, après le
// travail du serveur ; hooks[url].fail le refuse, hooks[url].before l'attend ou le refuse avant tout travail ;
// hooks.state, celle du rechargement.
function open(route) {
  const hooks = {}, sent = [], server = {
    accounts: ["alice", "bob"].map(name => ({ name, handle: name, backend: "agentx", timezone: "Europe/Paris", language: "fr", slots: ["09:00"], watch: [{ id: "w1", kind: "user", value: "source" }], timing: { mode: "slots" } })),
    posts: [], items: [], learnings: [{ id: "k1", at: "2026-01-01T10:00:00Z", account: "alice", text: "retour" }], log: [], calendar: [], campaigns: [camp("c1"), camp("c2")], campaignStats: {},
    rules: [["r1", "proposed"], ["r2", "accepted"]].map(([id, status]) => ({ id, text: "règle " + id, status, reviewAt: "2026-06-01T10:00:00Z" })),
    inboxState: ["alice", "bob"].map(account => ({ account, enabled: false, everyMinutes: 60, dailyCap: 100, windowDays: 7, readToday: 0 })),
    settings: { minGapMinutes: 30, triageMinScore: 5, maxItemsPerRun: 10, competitors: ["Acme"], postTypes: [{ key: "type_a", label: "Type A", share: 50 }, { key: "type_b", label: "Type B", share: 50 }] },
    ai: { provider: "claude-code", model: "" },
  };
  const app = loadStudio({
    hash: "#/" + route, names: ["render", "poll", "location", "linkLabels"],
    api: async (url, body) => {
      if (url === "/api/state") { const s = structuredClone(server); await hooks.state?.(); return s }
      if (url.startsWith("/api/providers")) return PROVIDERS;
      if (body === undefined) return {};
      sent.push({ url, body });
      if (hooks[url]?.fail) throw new Error("refusé");
      if (hooks[url]?.before) return hooks[url].before();
      const b = trim(body);
      if (url === "/api/settings") Object.assign(server.settings, b);
      if (url === "/api/ai/select") server.ai = { provider: b.provider, model: b.model };
      if (url === "/api/accounts") server.accounts = server.accounts.map(a => a.name === b.name ? b : a);
      if (url === "/api/campaigns") b.id ? Object.assign(server.campaigns.find(c => c.id === b.id), b) : server.campaigns.push({ ...b, id: "c" + (server.campaigns.length + 1) });
      if (url === "/api/learnings" && b.text) server.learnings.push({ ...b, id: "k" + (server.learnings.length + 1), at: "2026-01-01T10:00:00Z" });
      const inbox = url.match(/^\/api\/accounts\/(\w+)\/inbox$/);
      if (inbox) Object.assign(server.inboxState.find(x => x.account === inbox[1]), b);
      if (url === "/api/accounts/alice/sources") server.accounts[0].sources = b.sources;
      if (url === "/api/rules/r2/review") server.rules[1].reviewDays = b.days;
      await hooks[url]?.();
      return {};
    },
  });
  app.document.hidden = false;
  app.setState(structuredClone(server), PROVIDERS);
  app.render();
  const d = app.document, $ = s => d.querySelector(s);
  const s = {
    ...app, d, $, server, hooks, sent,
    get: sel => { const el = $(sel); assert.ok(el, sel + " est à l'écran"); return el.type === "checkbox" ? el.checked : el.value },
    // comme un navigateur : une case change au clic, un champ à la frappe
    set(sel, v) { const el = $(sel); assert.ok(el, sel + " est à l'écran"); if (el.type === "checkbox") el.checked = v; else { el.focus(); el.value = v } d.dispatch(el, "input"); el.onchange?.({ target: el }) },
    fill(values) { for (const [sel, v] of Object.entries(values)) s.set(sel, v); d._active = null },
    values: sels => Object.fromEntries(sels.map(sel => [sel, s.get(sel)])),
    click: (sel, i = 0) => d.click(d.querySelectorAll(sel)[i]).done.catch(() => {}),
    labels: () => d.querySelectorAll(TYPES + "[data-f=label]").map(x => x.value),
    errors: () => d.querySelectorAll(".toast.err .toast-msg").map(t => t.textContent),
  };
  return s;
}
const PROVIDERS = [{ id: "claude-code", name: "Claude Code", available: true }, { id: "codex", name: "Codex", available: true }];
// lance une action dont la réponse attend, puis rend de quoi la libérer
async function slowly(app, hook, start) {
  const gate = deferred();
  app.hooks[hook] = () => gate.promise;
  const done = start();
  await settle();
  return async () => { gate.resolve(); app.hooks[hook] = null; await done; await settle() };
}
// une action d'un autre bloc du même écran, à la réponse lente ; during() se passe pendant l'attente
const ELSEWHERE = {
  settings: ["/api/learnings", '[data-act="learn"]'],
  comments: ["/api/campaigns/c2/run", '[data-act="camp-run"][data-id="c2"]'],
  inbox: ["/api/accounts/bob/inbox", '[data-act="inbox-settings"][data-name="bob"]'],
};
async function elsewhere(app, route, during = () => {}) {
  const [url, sel] = ELSEWHERE[route], view = app.$("#view");
  const release = await slowly(app, url, () => app.click(sel));
  during();
  await release();
  assert.ok(app.$("#view") !== view, "l'écran a été redessiné");
  assert.deepEqual(app.errors(), []);
}

// ---- un test par écran : tous les genres de champs, modifiés avant et pendant l'attente
for (const [name, route, before, during] of [
  ["Réglages, fiche d'un compte", "settings",
    { [A + '[name="handle"]']: "alice2", [A + '[name="automated"]']: true, [A + '[name="timing.mode"]']: "window", [A + '[name="voice"]']: "ma voix", [A + '[data-prompt="reply"]']: "consigne" },
    { [A + '[name="timezone"]']: "Europe/London", [A + '[name="backend"]']: "dryrun", [A + '[name="premium"]']: true, [A + '[data-src="changelog"]']: "https://exemple.fr", [A + '[data-src="news"]']: true, [A + '[data-primary="w1"]']: true }],
  ["Réglages, blocs communs", "settings",
    { "#model": "un modèle", "#rules": "une règle", '#tune-common [data-prompt="reply"]': "consigne commune", '[data-srcg="newsQuietMinutes"]': "77", "#gap": "120" },
    { "#tmin": "3", "#comp": "Acme, Globex", "#ban": "disruptif", '[data-srcg="newsPrompt"]': "actualités", '[data-rule="r1"]': "règle corrigée", '[data-review-days="r2"]': "12" }],
  ["Campagnes", "comments",
    { [C1 + '[data-cf="name"]']: "Autre nom", [C1 + '[data-cf="active"]']: true, [C1 + '[data-pf="text"]']: "douleur précisée" },
    { [C1 + '[data-cf="account"]']: "bob", [C1 + '[data-cf="notes"]']: "des notes", [C1 + '[data-pf="active"]']: false, "#cprompt": "consigne des commentaires" }],
  ["Réponses reçues", "inbox", { "#ib-on-alice": true, "#ib-every-alice": "90" }, { "#ib-cap-alice": "200", "#ib-win-alice": "3" }],
]) {
  test(`${name} : tous les champs non enregistrés restent quand une autre action redessine l'écran`, async () => {
    const app = open(route), all = { ...before, ...during };
    app.fill(before);
    await elsewhere(app, route, () => app.fill(during));
    assert.deepEqual(app.values(Object.keys(all)), all);
    app.render(); // et au rendu suivant
    assert.deepEqual(app.values(Object.keys(all)), all);
    // la mise à jour automatique attend, comme pour toute saisie non enregistrée
    const view = app.$("#view");
    await app.poll();
    assert.ok(app.$("#view") === view);
  });
}

test("Types de post : lignes ajoutées, retirées et modifiées restent, et s'enregistrent", async () => {
  const app = open("settings");
  await app.click('#tune-common [data-act="pt-add"]');
  app.d.querySelectorAll(TYPES + "[data-f=label]")[2].value = "Type C";
  await app.click(TYPES + '[data-act="pt-del"]');
  await elsewhere(app, "settings", () => app.set(TYPES + '[data-f="share"]', "70"));
  assert.deepEqual(app.labels(), ["Type B", "Type C"]);
  assert.equal(app.get(TYPES + '[data-f="share"]'), "70");
  await app.click('[data-act="tune-save"]');
  assert.deepEqual(app.server.settings.postTypes.map(t => [t.key, t.label, t.share]), [["type_b", "Type B", 70], ["", "Type C", 25]]);
  await app.click(TYPES + '[data-act="pt-del"]'); await app.click(TYPES + '[data-act="pt-del"]');
  await elsewhere(app, "settings");
  assert.deepEqual(app.labels(), [], "liste vidée : elle le reste, et l'écran le dit");
  assert.ok(!app.$("#tune-common .ptypes-empty").classList.contains("hidden"));
});

test("Types de post d'un compte : ils ne se mélangent pas avec les types communs", async () => {
  const app = open("settings");
  await app.click(A + '[data-act="pt-add"]');
  app.set(A + "[data-types] [data-f=label]", "Type d'Alice");
  await elsewhere(app, "settings");
  assert.equal(app.get(A + "[data-types] [data-f=label]"), "Type d'Alice");
  assert.ok(!app.$('[data-acc="bob"] [data-types] [data-f=label]'));
  assert.deepEqual(app.labels(), ["Type A", "Type B"]);
});

test("Nouvelle campagne : le formulaire reste ouvert avec sa saisie et ses douleurs, puis se ferme une fois enregistré", async () => {
  const app = open("comments"), button = () => app.$('[data-act="camp-new"]');
  await app.click('[data-act="camp-new"]');
  app.set(NEW + '[data-cf="name"]', "Neuve");
  await app.click(NEW + '[data-act="pain-add"]');
  await elsewhere(app, "comments", () => app.set(NEW + '[data-pf="text"]', "douleur neuve"));
  assert.equal(app.get(NEW + '[data-cf="name"]'), "Neuve");
  assert.equal(app.get(NEW + '[data-pf="text"]'), "douleur neuve");
  assert.equal(button().getAttribute("aria-expanded"), "true");
  assert.ok(!app.$("#camp-new").classList.contains("hidden"));
  await app.click(NEW + '[data-act="camp-save"]');
  assert.deepEqual(app.server.campaigns.map(c => c.name), ["Campagne c1", "Campagne c2", "Neuve"]);
  assert.equal(button().getAttribute("aria-expanded"), "false");
  assert.ok(!app.$(NEW));
});

// ---- la saisie gardée se voit, avec le curseur
test("le panneau d'une saisie gardée se rouvre, les autres non", async () => {
  const app = open("settings"), body = n => app.$("#acc-body-" + n), toggle = n => app.$(`[data-acc="${n}"] [data-act="acc-toggle"]`);
  for (const n of ["alice", "bob"]) await app.click(`[data-acc="${n}"] [data-act="acc-toggle"]`);
  app.fill({ [A + '[data-src="changelog"]']: "https://exemple.fr", [A + '[name="timing.mode"]']: "window" });
  await elsewhere(app, "settings");
  assert.ok(!body("alice").classList.contains("hidden"));
  assert.equal(toggle("alice").getAttribute("aria-expanded"), "true");
  assert.equal(app.$(A + "[data-sources]").open, true);
  assert.ok(!app.$(A + '[data-timing="window"]').classList.contains("hidden"), "les champs du mode choisi sont visibles");
  assert.ok(app.$(A + '[data-timing="slots"]').classList.contains("hidden"));
  assert.ok(body("bob").classList.contains("hidden"));
  assert.equal(toggle("bob").getAttribute("aria-expanded"), "false");
});

for (const [name, route, sel] of [["fiche d'un compte", "settings", A + '[name="instructions"]'], ["douleur d'une campagne", "comments", C1 + '[data-pf="text"]']]) {
  test(`frappe en cours, ${name} : le curseur reste dans le champ`, async () => {
    const app = open(route);
    await elsewhere(app, route, () => { app.set(sel, "ma frappe en cours"); app.$(sel).setSelectionRange(3, 9, "backward") });
    const el = app.$(sel);
    assert.ok(app.d.activeElement === el);
    assert.deepEqual([el.value, el.selectionStart, el.selectionEnd, el.selectionDirection], ["ma frappe en cours", 3, 9, "backward"]);
  });
}

// ---- après un enregistrement, les valeurs du serveur
for (const [name, route, url, button, sel, typed, saved, other] of [
  ["garde-fous", "settings", "/api/settings", '[data-act="guards-save"]', "#comp", " Acme ,Globex ", "Acme, Globex", "#rules"],
  ["Affiner l'IA", "settings", "/api/settings", '[data-act="tune-save"]', "#rules", " une \n\n deux ", "une\ndeux", "#comp"],
  ["types de post", "settings", "/api/settings", '[data-act="tune-save"]', TYPES + "[data-f=label]", " Type Z ", "Type Z", "#comp"],
  ["sources communes", "settings", "/api/settings", '[data-act="src-common-save"]', '[data-srcg="newsPrompt"]', " actualités ", "actualités", "#comp"],
  ["modèle", "settings", "/api/ai/select", '[data-act="ai-save"]', "#model", " un modèle ", "un modèle", "#comp"],
  ["fiche d'un compte", "settings", "/api/accounts", '[data-act="acc-save"][data-name="alice"]', A + '[name="voice"]', " ma voix ", "ma voix", A + '[data-src="method"]'],
  ["sources d'un compte", "settings", "/api/accounts/alice/sources", '[data-act="src-save"][data-name="alice"]', A + '[data-src="method"]', " méthode ", "méthode", A + '[name="voice"]'],
  ["échéance d'une règle", "settings", "/api/rules/r2/review", '[data-act="rule-review"][data-id="r2"]', '[data-review-days="r2"]', "012", "12", "#comp"],
  ["leçon", "settings", "/api/learnings", '[data-act="learn"]', "#lt", " une leçon ", "", "#comp"],
  ["campagne", "comments", "/api/campaigns", '[data-act="camp-save"][data-id="c1"]', C1 + '[data-cf="name"]', " Autre nom ", "Autre nom", "#cprompt"],
  ["douleur", "comments", "/api/campaigns", '[data-act="camp-save"][data-id="c1"]', C1 + '[data-pf="text"]', " autre douleur ", "autre douleur", "#cprompt"],
  ["consigne", "comments", "/api/settings", '[data-act="cprompt-save"]', "#cprompt", " consigne ", "consigne", C1 + '[data-cf="notes"]'],
  ["boîte de réception", "inbox", "/api/accounts/alice/inbox", '[data-act="inbox-settings"][data-name="alice"]', "#ib-every-alice", "090", "90", "#ib-cap-bob"],
]) {
  test(`${name} enregistrés : l'écran montre la valeur du serveur, et la saisie d'un autre bloc reste`, async () => {
    const app = open(route);
    app.fill({ [sel]: typed, [other]: "42" });
    const release = await slowly(app, url, () => app.click(button));
    await release();
    assert.deepEqual(app.errors(), []);
    assert.equal(app.get(sel), saved);
    assert.equal(app.get(other), "42");
    app.render();
    assert.equal(app.get(sel), saved, "l'ancienne saisie ne revient pas");
  });

  // un formulaire qui crée est verrouillé pendant l'envoi : voir plus bas
  if (name !== "leçon") test(`${name} : ce qui est tapé pendant l'enregistrement reste ; enregistrement refusé, tout reste`, async () => {
    const app = open(route);
    app.fill({ [sel]: typed });
    const release = await slowly(app, url, () => app.click(button));
    app.fill({ [sel]: "7" });
    await release();
    assert.equal(app.get(sel), "7");
    app.hooks[url] = { fail: true };
    await app.click(button);
    assert.deepEqual(app.errors(), ["refusé"]);
    app.hooks[url] = null;
    app.render();
    assert.equal(app.get(sel), "7");
  });
}

test("frappe revenue à la valeur envoyée, curseur encore dans le champ : l'écran montre la valeur du serveur", async () => {
  const app = open("settings"), sent = " Acme ,Globex ";
  app.fill({ "#comp": sent });
  const release = await slowly(app, "/api/settings", () => app.click('[data-act="guards-save"]'));
  app.set("#comp", sent + "x");
  app.set("#comp", sent);
  await release();
  assert.equal(app.get("#comp"), "Acme, Globex");
  assert.ok(app.d.activeElement === app.$("#comp"));
});

test("enregistré, rechargement en échec : la saisie reste à l'écran, puis laisse la place à la valeur du serveur", async () => {
  const app = open("settings");
  app.fill({ "#comp": " Acme ,Globex " });
  app.hooks.state = () => { throw new Error("panne") };
  await app.click('[data-act="guards-save"]');
  assert.deepEqual(app.errors(), ["panne"]);
  app.render();
  assert.equal(app.get("#comp"), " Acme ,Globex ", "l'état affiché date d'avant l'enregistrement");
  app.hooks.state = null;
  await app.click('[data-act="learn"]');
  assert.equal(app.get("#comp"), "Acme, Globex");
  // la même valeur retapée plus tard est une nouvelle saisie
  app.fill({ "#comp": " Acme ,Globex " });
  await app.click('[data-act="learn"]');
  assert.equal(app.get("#comp"), " Acme ,Globex ");
});

test("un champ laissé tel quel suit le serveur ; un choix disparu de la liste n'est pas reposé", async () => {
  const app = open("comments");
  app.fill({ [C1 + '[data-cf="name"]']: "Autre nom", [C1 + '[data-cf="account"]']: "bob" });
  app.server.campaigns[0].notes = "notes d'un autre appareil";
  app.server.accounts.pop();
  await elsewhere(app, "comments");
  assert.equal(app.get(C1 + '[data-cf="notes"]'), "notes d'un autre appareil");
  assert.equal(app.get(C1 + '[data-cf="name"]'), "Autre nom");
  assert.equal(app.get(C1 + '[data-cf="account"]'), "alice");
});

test("changer d'écran oublie la saisie, comme avant", () => {
  const app = open("settings");
  app.fill({ "#comp": "Globex", [A + '[name="voice"]']: "ma voix" });
  for (const r of ["comments", "settings"]) { app.location.hash = "#/" + r; app.render() }
  assert.equal(app.get("#comp"), "Acme");
  assert.equal(app.get(A + '[name="voice"]'), "");
});

test("un mot de passe n'est ni gardé ni reposé", async () => {
  const app = open("settings"), sel = A + '[name="xapiTokenEnv"]';
  assert.equal(app.d.querySelectorAll('#view input[type="password"]').length, 0, "aucun sur cet écran aujourd'hui");
  app.$(sel).setAttribute("type", "password");
  app.fill({ [sel]: "motdepasse", "#comp": "Globex" });
  await elsewhere(app, "settings");
  assert.equal(app.get(sel), "");
  assert.equal(app.get("#comp"), "Globex");
});

// ---- formulaires qui créent : jamais de doublon, jamais de saisie perdue sur un refus
const UNSURE = /n'a pas confirmé l'action/;
for (const c of [
  { name: "campagne", route: "comments", url: "/api/campaigns", list: "campaigns", button: NEW + '[data-act="camp-save"]', main: NEW + '[data-cf="name"]', select: NEW + '[data-cf="account"]', elsewhere: '[data-act="cprompt-save"]',
    values: { [NEW + '[data-cf="name"]']: "Neuve", [NEW + '[data-cf="account"]']: "bob", [NEW + '[data-cf="active"]']: true, [NEW + '[data-cf="notes"]']: "contexte", [NEW + '[data-cf="gapMinutes"]']: "20",
      [NEW + '[data-pf="text"]']: "douleur neuve", [NEW + '[data-pf="active"]']: true },
    async open(app) { await app.click('[data-act="camp-new"]'); await app.click(NEW + '[data-act="pain-add"]') },
    closed: app => assert.ok(!app.$(NEW) && app.$('[data-act="camp-new"]').getAttribute("aria-expanded") === "false", "le formulaire est fermé") },
  { name: "leçon", route: "settings", url: "/api/learnings", list: "learnings", button: '[data-act="learn"]', main: "#lt", select: "#la", elsewhere: '[data-act="guards-save"]',
    values: { "#la": "bob", "#lt": "une leçon" }, async open() {}, closed: app => assert.deepEqual([app.get("#la"), app.get("#lt")], ["", ""], "le formulaire est vide") },
]) {
  const fields = Object.keys(c.values);
  // saisie faite, bouton d'envoi avec le focus ; made() : ce qui a été créé sur le serveur
  const start = async () => {
    const app = open(c.route), n = app.server[c.list].length;
    await c.open(app);
    app.fill(c.values);
    app.$(c.button).focus();
    return { app, made: () => app.server[c.list].length - n, send: () => app.click(c.button) };
  };
  const waiting = (app, on) => {
    const b = app.$(c.button), state = on ? "true" : null;
    assert.deepEqual([b.getAttribute("aria-disabled"), b.getAttribute("aria-busy"), b.innerHTML.includes("spin")], [state, state, on]);
    for (const sel of fields) {
      const el = app.$(sel);
      assert.ok(!el.disabled, sel + " garderait le focus");
      if (el.tagName === "SELECT" || el.type === "checkbox") assert.equal(el.getAttribute("aria-disabled"), state, sel);
      else assert.equal(!!el.readOnly, on, sel);
      if (el.type === "checkbox") assert.equal(app.d.click(el).defaultPrevented, on, sel);
    }
    assert.deepEqual(app.$(c.select).querySelectorAll("option").filter(o => !o.disabled).map(o => o.getAttribute("value")), on ? ["bob"] : app.$(c.select).querySelectorAll("option").map(o => o.getAttribute("value")));
  };

  test(`créer une ${c.name}, rien n'est parti : la saisie revient, modifiable, et ne crée qu'un élément`, async () => {
    const { app, made, send } = await start();
    app.render(); app.render();
    assert.deepEqual(app.values(fields), c.values);
    waiting(app, false);
    await send();
    assert.equal(made(), 1);
    c.closed(app);
  });

  test(`créer une ${c.name}, envoi en cours : verrouillé dès le clic et après un rendu, focus gardé, un seul envoi`, async () => {
    const { app, made, send } = await start(), release = await slowly(app, c.url, send);
    for (let i = 0; i < 3; i++) {
      assert.deepEqual(app.values(fields), c.values);
      waiting(app, true);
      assert.ok(app.d.activeElement === app.$(c.button), "le focus reste sur le bouton");
      await send();
      app.render();
    }
    // une autre action finit et recharge l'état, focus dans un champ verrouillé
    app.$(c.main).focus();
    await app.click(c.elsewhere);
    waiting(app, true);
    assert.ok(app.d.activeElement === app.$(c.main), "le focus reste dans le champ");
    assert.equal(app.sent.filter(x => x.url === c.url).length, 1);
    await release();
    assert.equal(made(), 1);
    c.closed(app);
    assert.deepEqual(app.errors(), []);
  });

  for (const redrawn of [false, true]) test(`créer une ${c.name}, refus lu${redrawn ? " après un rendu" : ""} : saisie, champs et bouton sont rendus`, async () => {
    const { app, made, send } = await start(), gate = deferred();
    app.hooks[c.url] = { before: () => gate.promise.then(() => { throw new Error("refusé") }) };
    const done = send();
    await settle();
    if (redrawn) app.render();
    gate.resolve(); await done; await settle();
    app.hooks[c.url] = null;
    assert.deepEqual(app.errors(), ["refusé"]);
    for (let i = 0; i < 2; i++) {
      assert.deepEqual(app.values(fields), c.values);
      waiting(app, false);
      // la mise à jour automatique attend, comme pour toute saisie non enregistrée
      const view = app.$("#view");
      app.d._active = null;
      await app.poll();
      assert.ok(app.$("#view") === view);
      app.render();
    }
    assert.equal(made(), 0);
    app.set(c.main, "corrigé");
    app.render();
    assert.equal(app.get(c.main), "corrigé");
    await send();
    assert.equal(made(), 1);
    c.closed(app);
  });

  test(`créer une ${c.name}, acceptée : jamais reposée, ni pendant le rechargement ni après son échec`, async () => {
    const { app, made, send } = await start(), gate = deferred();
    app.hooks.state = () => gate.promise;
    const done = send();
    await settle();
    waiting(app, true); // rien à retaper tant que l'écran n'est pas à jour
    app.render();
    c.closed(app);
    gate.resolve(); await done; await settle();
    c.closed(app);

    const two = await start();
    two.app.hooks.state = () => { throw new Error("panne") };
    await two.send();
    assert.deepEqual(two.app.errors(), ["panne"]);
    two.app.render();
    c.closed(two.app);
    two.app.hooks.state = null;
    await two.app.click(c.elsewhere);
    c.closed(two.app);
    assert.deepEqual([made(), two.made()], [1, 1]);
  });

  for (const [how, lost, message] of [
    ["connexion coupée", () => { throw new TypeError("Failed to fetch") }, UNSURE],
    ["relais en échec", () => ({ status: 504, json: async () => { throw new SyntaxError("Unexpected token <") } }), UNSURE],
    ["page d'erreur", () => ({ status: 500, json: async () => { throw new SyntaxError("Unexpected token <") } }), /réponse invalide/],
    ["JSON d'un relais", () => ({ status: 504, json: async () => ({ message: "timeout" }) }), /erreur/],
  ]) for (const redrawn of [false, true]) test(`créer une ${c.name}, réponse perdue (${how}${redrawn ? ", après un rendu" : ""}) : le message reste, le rendu suivant referme`, async () => {
    const { app, made, send } = await start(), gate = deferred();
    app.hooks[c.url] = () => gate.promise.then(() => { throw Object.assign(new Error(), { lost }) });
    const done = send();
    await settle();
    if (redrawn) app.render();
    gate.resolve(); await done; await settle();
    assert.equal(app.errors().length, 1);
    assert.match(app.errors()[0], message);
    app.render();
    c.closed(app);
    assert.equal(app.errors().length, 1);
    assert.equal(made(), 1);
  });

  test(`créer une ${c.name} : quitter l'écran pendant l'envoi oublie la saisie, et le retour montre un formulaire neuf`, async () => {
    const { app, made, send } = await start(), release = await slowly(app, c.url, send);
    for (const r of ["home", c.route]) { app.location.hash = "#/" + r; app.render() }
    c.closed(app);
    await c.open(app);
    waiting(app, false);
    await release();
    assert.equal(made(), 1);
  });
}

test("Nouvelle campagne, envoi en cours : ni ligne ajoutée ou retirée, ni panneau refermé", async () => {
  const app = open("comments"), pains = () => app.d.querySelectorAll(NEW + ".pain").length;
  await app.click('[data-act="camp-new"]');
  await app.click(NEW + '[data-act="pain-add"]');
  app.set(NEW + '[data-cf="name"]', "Neuve");
  const gate = deferred();
  app.hooks["/api/campaigns"] = { before: () => gate.promise.then(() => { throw new Error("refusé") }) };
  const done = app.click(NEW + '[data-act="camp-save"]');
  await settle();
  const all = ['[data-act="camp-new"]', NEW + '[data-act="pain-add"]', NEW + '[data-act="pain-del"]'];
  for (let i = 0; i < 2; i++) {
    for (const sel of all) { await app.click(sel); assert.equal(pains(), 1, sel) }
    app.render();
  }
  gate.resolve(); await done; await settle();
  await app.click(all[1]);
  assert.equal(pains(), 2);
  await app.click(all[2]);
  assert.equal(pains(), 1);
  await app.click(all[0]);
  assert.ok(!app.$(NEW));
});

test("Nouvelle campagne : un premier envoi refusé après un aller-retour ne déverrouille pas le second", async () => {
  const app = open("comments"), gates = [deferred(), deferred()], waits = gates.map(g => g.promise.then(() => { throw new Error("refusé") }));
  let n = 0;
  app.hooks["/api/campaigns"] = { before: () => waits[n++] };
  const send = async name => {
    await app.click('[data-act="camp-new"]');
    app.set(NEW + '[data-cf="name"]', name);
    const done = app.click(NEW + '[data-act="camp-save"]');
    await settle();
    return done;
  };
  const first = send("Une"); await settle();
  for (const r of ["home", "comments"]) { app.location.hash = "#/" + r; app.render() }
  const second = send("Deux"); await settle();
  gates[0].resolve(); await first; await settle();
  await app.click('[data-act="camp-new"]');
  assert.equal(app.get(NEW + '[data-cf="name"]'), "Deux", "le panneau est resté ouvert");
  gates[1].resolve(); await second; await settle();
  assert.equal(app.get(NEW + '[data-cf="name"]'), "Deux");
  await app.click('[data-act="camp-new"]');
  assert.ok(!app.$(NEW), "refus lu : le panneau se referme de nouveau");
});

// ---- fournisseur d'IA : une carte à choisir, pas un champ
test("fournisseur choisi, pas enregistré : il reste après une autre action, et le modèle de l'autre ne le suit pas", async () => {
  const app = open("settings"), on = () => app.$('[data-act="pick"][aria-pressed="true"]').dataset.p;
  app.fill({ "#model": "modèle de Claude" });
  app.$("#model").focus(); // un téléphone laisse le focus dans le champ
  await app.click('[data-act="pick"][data-p="codex"]');
  assert.equal(on(), "codex");
  assert.equal(app.get("#model"), "");
  app.fill({ "#model": "modèle de Codex" });
  await elsewhere(app, "settings");
  assert.equal(on(), "codex");
  assert.equal(app.get("#model"), "modèle de Codex");
  await app.click('[data-act="ai-save"]');
  assert.deepEqual(app.server.ai, { provider: "codex", model: "modèle de Codex" });
  app.server.ai = { provider: "claude-code", model: "" }; // changé ailleurs après l'enregistrement
  await elsewhere(app, "settings");
  assert.equal(on(), "claude-code");
});

test("fournisseur choisi, pas enregistré : quitter l'écran l'oublie, comme avant", async () => {
  const app = open("settings");
  await app.click('[data-act="pick"][data-p="codex"]');
  for (const r of ["comments", "settings"]) { app.location.hash = "#/" + r; app.render() }
  await elsewhere(app, "settings");
  assert.equal(app.$('[data-act="pick"][aria-pressed="true"]').dataset.p, "claude-code");
});

// ---- connexion : un mot de passe vide ou refusé s'écrit sous le champ ; tout autre échec reste une notification
function login(answer) {
  const sent = [];
  const app = loadStudio({ names: ["renderLogin"], fetch: async (url, opt = {}) => {
    if (opt.method !== "POST") return { status: 200, json: async () => ({ ok: true, data: { authenticated: false } }) };
    sent.push([url, JSON.parse(opt.body)]);
    return answer();
  } });
  app.renderLogin();
  const d = app.document, f = d.querySelector("#f"), pw = d.querySelector("#login-pw");
  f.pw = pw;
  return { d, f, pw, sent, box: () => d.getElementById("err-login-pw"), toasts: () => d.querySelectorAll(".toast.err .toast-msg").map(t => t.textContent),
    send: async v => { pw.value = v; f.querySelector("button").focus(); await f.onsubmit({ preventDefault() {}, target: f }); await settle() } };
}
const no = message => () => ({ status: 400, json: async () => ({ ok: false, error: { message } }) });

test("connexion : mot de passe vide, rien ne part et le message est sous le champ jusqu'à la frappe", async () => {
  const app = login(no("mot de passe incorrect"));
  await app.send("");
  assert.deepEqual(app.sent, []);
  assert.equal(app.box().textContent, "Entrez votre mot de passe");
  assert.equal(app.box().getAttribute("role"), "alert");
  assert.equal(app.pw.getAttribute("aria-invalid"), "true");
  assert.equal(app.pw.getAttribute("aria-describedby"), "err-login-pw");
  assert.ok(app.d.activeElement === app.pw);
  app.d.dispatch(app.pw, "input");
  assert.equal(app.pw.hasAttribute("aria-invalid"), false);
  assert.ok(!app.box());
});

test("connexion : mot de passe refusé, un seul envoi et un seul message, sous le champ, jusqu'à la frappe", async () => {
  const app = login(no("mot de passe incorrect"));
  assert.equal(app.d.querySelector('label[for="login-pw"]').textContent, "Mot de passe");
  assert.equal(app.pw.getAttribute("autocomplete"), "current-password");
  await app.send(" mauvais secret ");
  assert.deepEqual(app.sent, [["/api/auth/login", { password: " mauvais secret " }]], "le mot de passe part tel quel, une fois");
  assert.equal(app.box().textContent, "mot de passe incorrect");
  assert.equal(app.box().getAttribute("role"), "alert");
  assert.equal(app.pw.getAttribute("aria-invalid"), "true");
  assert.equal(app.pw.getAttribute("aria-describedby"), "err-login-pw");
  assert.deepEqual(app.toasts(), [], "pas de seconde annonce");
  assert.ok(app.d.activeElement === app.pw, "le champ est prêt pour un nouvel essai");
  app.d.dispatch(app.pw, "input");
  assert.equal(app.pw.hasAttribute("aria-invalid"), false);
  assert.ok(!app.box(), "le message part à la frappe");
});

for (const [name, answer, said] of [
  ["essais épuisés", no("trop d'essais, réessayez dans 15 minutes"), /trop d'essais/],
  ["serveur injoignable", () => { throw new TypeError("Failed to fetch") }, /ne répond pas/],
]) test(`connexion, ${name} : une notification, le mot de passe n'est pas marqué faux`, async () => {
  const app = login(answer);
  await app.send("secret");
  assert.equal(app.sent.length, 1);
  assert.equal(app.toasts().length, 1);
  assert.match(app.toasts()[0], said);
  assert.equal(app.pw.hasAttribute("aria-invalid"), false);
  assert.ok(!app.box());
});

// ---- chaque champ a un nom : le libellé visible est souvent le seul, le retirer rendrait le champ muet
const nameless = root => root.querySelectorAll("input,select,textarea").filter(el => {
  if (el.getAttribute("type") === "hidden" || (el.getAttribute("aria-label") || "").trim()) return false;
  const label = el.closest("label") || (el.id && root.querySelectorAll("label").find(l => (l.getAttribute("for") || l.htmlFor) === el.id)); // htmlFor : linkLabels
  return !label?.textContent.trim();
}).map(el => el.getAttribute("name") || el.id || el.outerHTML?.slice(0, 80) || el.tagName);

test("chaque champ affiché a un nom, et aucun identifiant n'est en double", () => {
  const li = { name: "li", handle: "li", platform: "linkedin", line: "perso", backend: "manual", timezone: "Europe/Paris", slots: [], watch: [] };
  let seen = 0;
  const check = (where, app) => {
    const root = app.document.querySelector("#root"), ids = root.querySelectorAll("[id]").map(el => el.id);
    app.linkLabels(root); // fait par un MutationObserver dans un navigateur
    assert.deepEqual(nameless(root), [], where);
    assert.deepEqual(ids.filter((id, i) => ids.indexOf(id) !== i), [], where + " : identifiants en double");
    seen += root.querySelectorAll("input,select,textarea").length;
  };
  for (const route of ["settings", "comments", "compose", "queue", "watch", "reddit", "replies"]) {
    const app = open(route);
    app.setState({ ...structuredClone(app.server), accounts: [...structuredClone(app.server.accounts), li] }, PROVIDERS);
    app.render();
    check(route, app);
  }
  for (const f of ["renderLogin", "renderSetup"]) {
    const app = loadStudio({ names: ["linkLabels", f] });
    app[f]();
    check(f, app);
  }
  assert.ok(seen > 80, `${seen} champs vus : les écrans sont bien rendus`);
});
