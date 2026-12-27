"use strict";
// node --test web/creations.test.js : une campagne, une leçon ou une cible de veille dont la réponse s'est perdue repart
// avec le même identifiant ; acceptée mais non rechargée, l'écran dit qu'elle est ajoutée (KIN-1759).
const test = require("node:test");
const assert = require("node:assert/strict");
const { loadStudio } = require("../scripts/minidom.js");

const settle = async () => { for (let i = 0; i < 8; i++) await new Promise(r => setImmediate(r)) };

// Faux serveur : une demande répétée rend la première réponse (requests.go, essayé en Go).
function open(route) {
  const hooks = {}, sent = [], made = [], kept = new Set(), server = {
    accounts: [{ name: "alice", handle: "alice", backend: "agentx", timezone: "Europe/Paris", watch: [] }],
    posts: [], items: [], learnings: [], rules: [], log: [], calendar: [], campaigns: [], campaignStats: {}, settings: {}, ai: { provider: "claude-code", model: "" },
  };
  const app = loadStudio({
    hash: "#/" + route, names: ["render"],
    fetch: async (url, opt = {}) => {
      const reply = data => ({ status: 200, json: async () => ({ ok: true, data }) });
      const cut = () => ({ status: 504, json: async () => { throw new SyntaxError("<") } });
      if (url === "/api/state") return hooks.stateLost ? cut() : reply(structuredClone(server));
      if (opt.method !== "POST") return reply(url.startsWith("/api/providers") ? [] : {});
      if (url === "/api/watch/seen") return reply({});
      const id = opt.headers["X-XGrowth-Request"];
      sent.push({ url, id });
      if (!id || !kept.has(id)) made.push(url);
      if (id) kept.add(id);
      const lost = hooks.lost;
      hooks.lost = false;
      return lost ? cut() : reply({});
    },
  });
  app.document.hidden = false;
  app.setState(structuredClone(server), []);
  app.render();
  const d = app.document, $ = s => d.querySelector(s);
  const click = async sel => { const b = $(sel); assert.ok(b, sel + " est à l'écran"); await d.click(b).done; await settle() };
  const type = (sel, v) => { const el = $(sel); assert.ok(el, sel + " est à l'écran"); el.focus(); el.value = v; d.dispatch(el, "input"); d._active = null };
  return {
    hooks, sent, made, click: sel => click(sel).catch(() => {}), type,
    ids: url => sent.filter(x => x.url === url).map(x => x.id),
    errors: () => d.querySelectorAll(".toast.err .toast-msg").map(t => t.textContent),
  };
}

const NEW = '[data-camp=""] ';
for (const c of [
  { name: "campagne", route: "comments", url: "/api/campaigns", button: NEW + '[data-act="camp-save"]', done: "Campagne enregistrée",
    async fill(app) { await app.click('[data-act="camp-new"]'); app.type(NEW + '[data-cf="name"]', "Neuve") } },
  { name: "leçon", route: "settings", url: "/api/learnings", button: '[data-act="learn"]', done: "Leçon ajoutée", async fill(app) { app.type("#lt", "une leçon") } },
  { name: "cible de veille", route: "watch", url: "/api/watch", button: '[data-act="watch-add"]', done: "Ajouté à la veille", async fill(app) { app.type("#wv", "source") } },
]) {
  test(`${c.name}, réponse perdue puis second clic : même identifiant, un seul élément`, async () => {
    const app = open(c.route);
    await c.fill(app);
    app.hooks.lost = true;
    await app.click(c.button);
    await app.click(c.button);
    const [a, b] = app.ids(c.url);
    assert.match(a, /^[0-9a-f]{32}$/);
    assert.equal(b, a);
    assert.equal(app.made.length, 1);
  });

  test(`deux créations voulues, au contenu identique (${c.name}) : deux identifiants`, async () => {
    const app = open(c.route);
    for (let i = 0; i < 2; i++) { await c.fill(app); await app.click(c.button) }
    const [a, b] = app.ids(c.url);
    assert.ok(a && b && a !== b);
    assert.equal(app.made.length, 2);
  });

  test(`${c.name}, ajout accepté puis rechargement en échec : l'écran dit que c'est ajouté`, async () => {
    const app = open(c.route);
    await c.fill(app);
    app.hooks.stateLost = true;
    await app.click(c.button);
    assert.equal(app.errors().length, 1);
    assert.ok(app.errors()[0].startsWith(c.done + ". Le serveur ne répond pas pour recharger l'écran : ne refaites pas la saisie"), app.errors()[0]);
  });
}
