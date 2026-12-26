"use strict";
// node --test web/states.test.js : ce que l'interface annonce d'un choix, d'un panneau et de l'IA (KIN-1627).
// On compare deux nœuds avec assert.ok(a === b), jamais assert.equal : un échec afficherait tout le faux DOM.
const test = require("node:test");
const assert = require("node:assert/strict");
const { loadStudio } = require("../scripts/minidom.js");

const ACCS = [{ name: "moi", handle: "moi", timezone: "UTC", sources: { reddit: { subs: ["test"] } } }, { name: "li", handle: "li", platform: "linkedin", backend: "manual", timezone: "UTC" }];
const state = (over = {}) => ({ accounts: ACCS, posts: [], items: [], learnings: [], rules: [], log: [], calendar: [], settings: {}, ...over });
const PROV = [{ id: "codex", name: "Codex", kind: "cli", available: true }, { id: "gemini", name: "Gemini", kind: "cli", available: false }, { id: "anthropic", name: "API", kind: "api", available: true }];

function open(route, S = state(), prov = PROV) {
  const app = loadStudio({ hash: "#/" + route, names: ["render", "wizard"], api: url => url === "/api/state" ? structuredClone(S) : {} });
  app.setState(structuredClone(S), prov);
  app.render();
  const d = app.document;
  return { ...app, d, $: s => d.querySelector(s), $$: s => d.querySelectorAll(s), click: s => d.click(d.querySelector(s)).done };
}
const pressed = els => els.map(b => b.getAttribute("aria-pressed"));

// ---- 1. cartes à choisir
const cards = {
  "IA, dans les réglages": [() => open("settings", state({ ai: { provider: "codex" } })), "Fournisseur d'IA"],
  "IA, dans l'assistant": [() => { const a = open("home"); a.wizard.start(1, false); a.wizard.w.provider = "codex"; a.wizard.render(); return a }, "Fournisseur d'IA"],
  "connexion à X": [() => { const a = open("home"); a.wizard.start(2, false); return a }, "Connexion à X"],
  "rythme": [() => { const a = open("home"); a.wizard.start(4, false); a.wizard.w.rhythm = 0; a.wizard.render(); return a }, "Rythme de publication"],
};
for (const [name, [start, label]] of Object.entries(cards)) {
  test(`carte à choisir, ${name} : le choix est annoncé et suit le clic, dans un groupe nommé`, async () => {
    const app = start(), group = () => app.$(".prov");
    assert.deepEqual([group().getAttribute("role"), group().getAttribute("aria-label")], ["group", label]);
    assert.deepEqual(pressed(app.$$(".pcard")), ["true", "false", "false"]);
    await app.d.click(app.$$(".pcard")[2]).done;
    assert.deepEqual(pressed(app.$$(".pcard")), ["false", "false", "true"]);
    assert.deepEqual(app.$$(".pcard").map(c => c.classList.contains("on")), [false, false, true], "ce qui se voit et ce qui s'entend disent la même chose");
    assert.equal(app.$$(".pcard h1,.pcard h2,.pcard h3,.pcard div,.pcard p").length, 0, "un bouton ne contient ni titre ni bloc");
  });
}

// ---- 2. panneaux
const draft = { id: "p1", account: "moi", text: "court", status: "draft", version: 1, createdAt: "2026-01-01T10:00:00Z" };
for (const [name, route, S, sel] of [
  ["Choisir l'heure", "queue", state({ posts: [draft] }), '[data-act="validate-at"]'],
  ["Modifier un compte X", "settings", state(), '[data-acc="moi"] [data-act="acc-toggle"]'],
  ["Modifier un compte LinkedIn", "settings", state(), '[data-acc="li"] [data-act="acc-toggle"]'],
  ["Créer une campagne", "comments", state(), '[data-act="camp-new"]'],
]) {
  test(`panneau « ${name} » : le bouton annonce son panneau, ouvert ou fermé`, async () => {
    const app = open(route, S), btn = () => app.$(sel), panel = () => app.d.getElementById(btn().getAttribute("aria-controls"));
    const seen = () => [btn().getAttribute("aria-expanded"), panel().classList.contains("hidden")];
    assert.deepEqual(seen(), ["false", true]);
    await app.click(sel);
    assert.deepEqual(seen(), ["true", false]);
    assert.ok(panel().querySelector("input"), "le panneau a son contenu");
    await app.click(sel);
    assert.deepEqual(seen(), ["false", true]);
  });
}

test("une erreur reposée par un rendu rouvre son panneau, et le bouton le dit", async () => {
  const app = open("queue", state({ posts: [draft] }));
  await app.click('[data-act="validate-at"]'); await app.click('[data-act="validate-at-go"]');
  app.render();
  assert.equal(app.$('[data-at="p1"]').classList.contains("hidden"), false);
  assert.equal(app.$('[data-act="validate-at"]').getAttribute("aria-expanded"), "true");
});

// ---- 3. état de l'IA
for (const [provider, label, dot, prov] of [
  ["codex", "Installé", "ok"], ["anthropic", "Configuré", "ok"], ["gemini", "Non installé", "off"],
  ["anthropic", "Clé absente", "off", [{ ...PROV[2], available: false }]],
  ["inconnu", "État inconnu", "unk"], [undefined, "État inconnu", "unk"], ["codex", "État inconnu", "unk", []],
]) {
  test(`état de l'IA (${provider}, ${prov ? prov.length + " détectée(s)" : "liste complète"}) : « ${label} » en toutes lettres`, () => {
    const app = open("home", state({ ai: { provider } }), prov);
    assert.equal(app.$(".ai-state").textContent, label);
    assert.ok(app.$(".aipill .dot").classList.contains(dot), "la pastille suit");
    assert.doesNotMatch(app.$(".aipill").textContent, /disponible/i);
  });
}

// ---- 4. barres de filtres, boutons au lieu de liens « # »
const segs = {
  compose: ["Nombre de brouillons"], home: ["Nombre de brouillons"], watch: ["Type de cible", "Filtrer la veille"], reddit: ["Filtrer Reddit"],
  replies: ["Type de réponse", "Filtrer les réponses"], inbox: ["Filtrer les réponses reçues"], comments: ["Filtrer les commentaires"],
};
for (const [route, labels] of Object.entries(segs)) {
  test(`${route} : chaque barre de filtres a un nom, et un clic déplace le seul choix annoncé`, async () => {
    const app = open(route);
    assert.deepEqual(app.$$(".seg").map(g => [g.getAttribute("role"), g.getAttribute("aria-label")]), labels.map(l => ["group", l]));
    for (let i = 0; i < labels.length; i++) {
      const all = () => app.$$(".seg")[i].querySelectorAll("button");
      for (const k of [all().length - 1, 0]) {
        const b = all()[k];
        b.onclick ? b.onclick() : await app.d.click(b).done;
        assert.deepEqual(pressed(all()), all().map((_, j) => String(j === k)));
        assert.deepEqual(all().map(x => x.classList.contains("on")), all().map((_, j) => j === k));
      }
    }
  });
}

test("aucun lien « # » : ce qui agit dans la page est un bouton", () => {
  const S = state({ accounts: [{ ...ACCS[0], watch: [{ id: "w1", kind: "user", value: "a" }] }] });
  for (const [route, act] of [["watch", "watch-rm"], ["settings", "reddit-prefill"]]) {
    const app = open(route, S);
    assert.equal(app.$(`[data-act="${act}"]`).tagName, "BUTTON");
    assert.equal(app.$$('a[href="#"]').length, 0);
  }
});

// ---- 11. plus d'observateur sur toute la page
test("aucun observateur ne suit document.body", () => {
  const src = require("node:fs").readFileSync(require("node:path").join(__dirname, "app.js"), "utf8");
  assert.deepEqual([...src.matchAll(/\.observe\((\w+(?:\.\w+)*)/g)].map(m => m[1]), ["root"]);
});
