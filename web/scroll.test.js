"use strict";
// node --test web/scroll.test.js : le focus et le défilement des tableaux et de la semaine survivent à une mise à jour (KIN-1627).
// On compare deux nœuds avec assert.ok(a === b), jamais assert.equal : un échec afficherait tout le faux DOM.
const test = require("node:test");
const assert = require("node:assert/strict");
const { loadStudio } = require("../scripts/minidom.js");

const settle = async () => { for (let i = 0; i < 8; i++) await new Promise(r => setImmediate(r)) };
const group = [{ label: "Post", posts: 1, medianEngagement: null, views: null, viewsPosts: 0 }];
const pub = id => ({ id, account: "a", text: "Post " + id, status: "published", publishedAt: "2026-01-02T10:00:00Z", createdAt: "2026-01-01T10:00:00Z", tweetId: id });
const stats = (ids, note = "") => ({
  totals: { posts: ids.length, measured: 0, views: null, viewsPosts: 0, likes: null, retweets: null, replies: null }, lastMeasure: null, note,
  compare: { kind: group, length: group, media: group, origin: group }, followers: [],
  posts: ids.map(id => ({ id, text: "Post " + id, publishedAt: "2026-01-02T10:00:00Z", measured: false, views: null, likes: null, retweets: null, engagementPct: null })),
});
const HIST = '[aria-label="Historique des publications"]', KIND = '[aria-label="Comparaison : Type de post"]', WEEK = '[aria-label="Calendrier de la semaine"]';

function open(route) {
  const S = { accounts: [{ name: "a", handle: "a", timezone: "UTC" }, { name: "b", handle: "b", timezone: "UTC" }], posts: ["11", "12"].map(pub), items: [], learnings: [], rules: [], log: [], calendar: [], settings: {} };
  const waiting = [], app = loadStudio({
    hash: "#/" + route, names: ["render", "store", "location"],
    api: url => url === "/api/state" ? structuredClone(S) : url.startsWith("/api/stats") ? new Promise((ok, ko) => waiting.push({ ok, ko, url })) : {},
  });
  const d = app.document;
  d.hidden = false;
  d.layout = el => el.dataset.scroll !== undefined ? { scrollWidth: 900, clientWidth: 300 } : null;
  app.setState(structuredClone(S), []);
  app.render();
  return {
    ...app, d, $: s => d.querySelector(s), waiting,
    // répond à la plus ancienne demande de statistiques
    answer: async st => { await settle(); waiting.shift().ok(st); await settle() },
    poll: async () => { app.intervals.find(i => i.ms === 25000).f(); await settle() },
    scroll: (sel, x, y = 0) => { const el = d.querySelector(sel); el.scrollLeft = x; el.scrollTop = y },
    at: sel => { const el = d.querySelector(sel); return [el.scrollLeft || 0, el.scrollTop || 0] },
  };
}

test("Performances : le focus sur un lien de l'Historique et le défilement passent une mise à jour, avant et après la réponse", async () => {
  const app = open("published"), link = () => app.d.querySelectorAll(HIST + " a").find(a => a.textContent === "Post 12");
  await app.answer(stats(["11", "12"]));
  app.scroll(HIST, 120, 40); app.scroll(KIND, 30);
  link().focus();
  await app.poll();
  const kept = why => {
    assert.ok(link() && app.d.activeElement === link(), "focus " + why);
    assert.deepEqual([app.at(HIST), app.at(KIND)], [[120, 40], [30, 0]], "défilement " + why);
  };
  assert.equal(app.waiting.length, 1, "de nouveaux chiffres sont demandés");
  kept("avant la réponse");
  await app.answer(stats(["11", "12"]));
  kept("après une réponse identique");
  await app.poll(); await app.answer(stats(["12", "11"], "nouvelle note"));
  assert.match(app.$("#statbody").textContent, /nouvelle note/, "les nouveaux chiffres sont affichés");
  kept("après une réponse différente");
});

test("Performances : le focus sur le tableau lui-même reste sur le tableau", async () => {
  const app = open("published");
  await app.answer(stats(["11"]));
  app.$(HIST).focus();
  await app.poll(); await app.answer(stats(["11"], "autre"));
  assert.ok(app.d.activeElement === app.$(HIST));
});

test("Performances : une réponse ne prend pas le focus parti ailleurs", async () => {
  const app = open("published");
  await app.answer(stats(["11"]));
  await app.poll();
  const link = app.$('a[href="#/compose"]'); link.focus();
  await app.answer(stats(["12"]));
  assert.ok(app.d.activeElement === link);
});

test("Performances : autre période ou retour sur l'écran, pas d'anciens chiffres ni d'ancien défilement", async () => {
  const app = open("published");
  await app.answer(stats(["11"], "note des 30 jours"));
  app.scroll(HIST, 120);
  app.store.set("statDays", "7"); app.render();
  assert.match(app.$("#statbody").textContent, /Chargement/);
  await app.answer(stats(["11"]));
  assert.deepEqual(app.at(HIST), [0, 0]);
  app.location.hash = "#/home"; app.render();
  app.location.hash = "#/published"; app.render();
  assert.match(app.$("#statbody").textContent, /Chargement/);
});

test("Performances : une mise à jour en échec garde les chiffres et le dit ; sans chiffres, elle dit qu'ils manquent", async () => {
  const app = open("published");
  await settle(); app.waiting.shift().ko(new Error("panne")); await settle();
  assert.match(app.$("#statbody").textContent, /Statistiques indisponibles : panne/);
  app.render(); await app.answer(stats(["11"]));
  app.render(); await settle(); app.waiting.shift().ko(new Error("panne")); await settle();
  assert.match(app.$("#statbody").textContent, /^Statistiques non mises à jour : panne/);
  assert.ok(app.$(HIST), "le tableau reste");
});

test("Calendrier : la semaine garde son défilement, sauf si l'on change de semaine ou de compte", async () => {
  const app = open("calendar");
  app.scroll(WEEK, 200);
  await app.poll();
  assert.deepEqual(app.at(WEEK), [200, 0]);
  await app.d.click(app.$('[data-act="week"][data-d="1"]')).done;
  assert.deepEqual(app.at(WEEK), [0, 0], "autre semaine");
  app.scroll(WEEK, 200);
  app.store.set("acc", "b"); app.render();
  assert.deepEqual(app.at(WEEK), [0, 0], "autre compte");
});
