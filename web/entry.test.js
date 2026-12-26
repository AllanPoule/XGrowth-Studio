"use strict";
// node --test web/entry.test.js : titres, repères et progression des écrans d'entrée (KIN-1627).
const test = require("node:test");
const assert = require("node:assert/strict");
const { loadStudio } = require("../scripts/minidom.js");

const PROV = [{ id: "codex", name: "Codex", kind: "cli", available: true }];
const STATE = { accounts: [], posts: [], items: [], learnings: [], rules: [], log: [], settings: {} };
function load(api) {
  const app = loadStudio({ names: ["boot", "render", "wizard"], api: api || (() => ({})) });
  const d = app.document;
  return { ...app, d, $: s => d.querySelector(s), $$: s => d.querySelectorAll(s) };
}
// un seul h1, dans la zone principale, et aucun niveau de titre sauté
function checkOutline(app, h1) {
  assert.equal(app.$$("main").length, 1, "une zone principale");
  assert.deepEqual(app.$$("h1").map(h => h.textContent), [h1]);
  assert.ok(app.$("main h1"), "le h1 est dans la zone principale");
  const levels = app.$$("h1,h2,h3,h4").map(h => +h.tagName[1]);
  levels.forEach((n, i) => assert.ok(n <= (levels[i - 1] || 0) + 1, `niveau sauté : ${levels}`));
}

for (const [name, api, h1] of [
  ["installation", url => url === "/api/auth/status" ? { needsSetup: true } : {}, "Sécurisez votre studio"],
  ["connexion", url => url === "/api/auth/status" ? { authenticated: false } : {}, "Connexion"],
  ["studio injoignable", () => { throw new Error("panne") }, "Studio injoignable"],
]) {
  test(`${name} : titre de page, h1 et zone principale`, async () => {
    const app = load(api);
    await app.boot();
    assert.equal(app.d.title, h1 + " · XGrowth Studio");
    checkOutline(app, h1);
  });
}

function wizard(step, addOnly) {
  const app = load();
  app.setState(structuredClone(STATE), PROV);
  app.wizard.start(step, addOnly);
  return app;
}
const NAMES = ["Bienvenue", "IA", "Compte X", "Voix", "Rythme", "Veille", "Premier post"];
for (const [i, name] of NAMES.entries()) {
  test(`assistant, étape ${i + 1} (${name}) : l'étape est dans le titre de page et écrite à l'écran`, () => {
    const app = wizard(i, false), where = `Étape ${i + 1} sur 7 : ${name}`;
    assert.equal(app.d.title, where + " · XGrowth Studio");
    assert.equal(app.$("main .ob-step").textContent, where);
    assert.equal(app.$(".steps").getAttribute("aria-hidden"), "true", "les barres ne font que répéter le texte");
    assert.equal(app.$$(".steps i").length, 7);
    const h1 = app.$("#obv h1");
    assert.equal(app.d.getElementById(h1.getAttribute("aria-describedby")).textContent, where, "lue avec le titre, qui reçoit le focus");
    checkOutline(app, h1.textContent);
  });
}

test("ajouter un compte : quatre étapes, la dernière est celle qui crée le compte", () => {
  for (const [i, name] of NAMES.slice(2, 6).entries()) {
    const app = wizard(i + 2, true);
    assert.equal(app.$(".ob-step").textContent, `Étape ${i + 1} sur 4 : ${name}`);
    assert.equal(app.$$(".steps i").length, 4);
  }
  assert.match(wizard(5, true).$('[data-act="ob-next"]').textContent, /Créer le compte/);
});

test("une nouvelle étape change le titre, et la sortie de l'assistant rend celui de l'écran", () => {
  const app = wizard(0, false);
  app.wizard.w.step = 3; app.wizard.render();
  assert.equal(app.d.title, "Étape 4 sur 7 : Voix · XGrowth Studio");
  app.render();
  assert.equal(app.d.title, "Accueil · XGrowth Studio");
});
