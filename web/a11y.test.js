"use strict";
// node --test web/a11y.test.js : vérifie les icônes SVG décoratives, ring(), sparkline(),
// le graphique en barres et les en-têtes de vPublished, et metricGlyph() (WCAG 2.2 SC 1.1.1 & 1.3.1).
const { test } = require("node:test");
const assert = require("node:assert/strict");
const fs = require("node:fs");
const path = require("node:path");
const vm = require("node:vm");

function loadApp(apiResponder) {
  const src = fs.readFileSync(path.join(__dirname, "app.js"), "utf8");
  const storage = new Map();
  const elements = new Map();
  const makeEl = () => ({
    innerHTML: "",
    dataset: {},
    style: {},
    classList: { add() {}, remove() {}, toggle() {} },
    addEventListener() {},
    setAttribute() {},
    querySelector: () => null,
    querySelectorAll: () => [],
  });
  const doc = {
    documentElement: { dataset: {} },
    hidden: true,
    activeElement: null,
    getElementById: id => elements.get("#" + id) || null,
    querySelector: sel => {
      if (!elements.has(sel)) elements.set(sel, makeEl());
      return elements.get(sel);
    },
    querySelectorAll: () => [],
    addEventListener() {},
  };
  const win = {
    addEventListener() {},
    matchMedia: () => ({ matches: false, addEventListener() {} }),
  };
  const ctx = vm.createContext({
    console,
    Intl,
    URLSearchParams,
    Date,
    Math,
    JSON,
    Object,
    Array,
    String,
    Number,
    Boolean,
    RegExp,
    Error,
    Proxy,
    Promise,
    Set,
    Map,
    encodeURIComponent,
    decodeURIComponent,
    document: doc,
    window: win,
    location: { hash: "", search: "", pathname: "/", reload() {} },
    history: { replaceState() {} },
    localStorage: {
      get length() { return storage.size },
      key: i => [...storage.keys()][i] ?? null,
      getItem: k => (storage.has(k) ? storage.get(k) : null),
      setItem: (k, v) => { storage.set(k, String(v)) },
      removeItem: k => { storage.delete(k) },
    },
    MutationObserver: class { observe() {} },
    TZ: require("./tz.js"),
    Toast: { holdTimer: () => {} },
    fetch: async url => {
      const data = apiResponder ? apiResponder(url) : {};
      return { status: 200, json: async () => ({ ok: true, data }) };
    },
    setInterval: () => 0,
    setTimeout: () => 0,
    clearTimeout: () => {},
    matchMedia: win.matchMedia,
  });
  const instrumented = src.replace(/\bboot\(\);\s*$/, "") + `
;globalThis.__exports = {
  I,
  icon,
  ring,
  metricGlyph,
  sparkline,
  tweetCard,
  itemCard,
  vPublished,
  store,
  setState(s) { S = s; },
  getEl(sel) { return document.querySelector(sel); },
};`;
  vm.runInContext(instrumented, ctx, { filename: "web/app.js" });
  return ctx.__exports;
}

test("toutes les 27 icônes SVG de I et icon() portent aria-hidden=\"true\" et focusable=\"false\"", () => {
  const app = loadApp();
  const keys = Object.keys(app.I).filter(k => k !== "logo");
  assert.equal(keys.length, 27);
  for (const k of keys) {
    const raw = app.I[k];
    assert.match(raw, /^<svg\b[^>]*aria-hidden="true"[^>]*focusable="false"/, `I.${k} incomplet`);
    const withCls = app.icon(k, "ico-12");
    assert.match(withCls, /^<svg class="ico-12" aria-hidden="true" focusable="false"/, `icon("${k}", "ico-12") incomplet`);
    assert.equal(app.icon(k), raw);
  }
  assert.equal(app.icon("unknown", "ico-12"), "");
  assert.match(app.icon("check", 'ico"bad'), /^<svg class="ico&quot;bad" aria-hidden="true" focusable="false"/);
});

test("ring() porte aria-hidden=\"true\" et focusable=\"false\"", () => {
  const app = loadApp();
  for (const [n, max] of [[10, 280], [260, 280], [300, 280]]) {
    const html = app.ring(n, max);
    assert.match(html, /^<svg class="ring [^"]*" viewBox="0 0 26 26" aria-hidden="true" focusable="false">/);
  }
});

test("sparkline() rend role=\"img\" et un aria-label dynamique en français", () => {
  const app = loadApp();
  assert.equal(app.sparkline([]), "");
  assert.equal(app.sparkline([{ publishedAt: "2026-01-01T10:00:00Z", metrics: { views: 50 } }]), "");

  const up = app.sparkline([
    { publishedAt: "2026-01-02T10:00:00Z", metrics: { views: 300 } },
    { publishedAt: "2026-01-01T10:00:00Z", metrics: { views: 100 } },
    { publishedAt: "2026-01-03T10:00:00Z", metrics: { views: 450 } },
  ]);
  assert.match(up, /<svg class="spark"[^>]*role="img"[^>]*aria-label="[^"]*3 posts[^"]*minimum 100[^"]*maximum 450[^"]*dernier 450[^"]*tendance en hausse"/);

  const down = app.sparkline([
    { publishedAt: "2026-01-01T10:00:00Z", metrics: { views: 500 } },
    { publishedAt: "2026-01-02T10:00:00Z", metrics: { views: 200 } },
  ]);
  assert.match(down, /aria-label="[^"]*2 posts[^"]*minimum 200[^"]*maximum 500[^"]*dernier 200[^"]*tendance en baisse"/);

  const flat = app.sparkline([
    { publishedAt: "2026-01-01T10:00:00Z", metrics: { views: 0 } },
    { publishedAt: "2026-01-02T10:00:00Z", metrics: { views: 0 } },
  ]);
  assert.match(flat, /aria-label="[^"]*2 posts[^"]*minimum 0[^"]*maximum 0[^"]*dernier 0[^"]*tendance stable"/);
});

test("metricGlyph() masque le symbole et ajoute un libellé .sr-only échappé", () => {
  const app = loadApp();
  assert.equal(
    app.metricGlyph("♥", "J'aime"),
    '<span aria-hidden="true">♥</span><span class="sr-only">J&#39;aime</span>'
  );
  assert.equal(
    app.metricGlyph("👁", "Vues"),
    '<span aria-hidden="true">👁</span><span class="sr-only">Vues</span>'
  );
  assert.equal(
    app.metricGlyph("↻", "Reposts"),
    '<span aria-hidden="true">↻</span><span class="sr-only">Reposts</span>'
  );
});

test("tweetCard() et itemCard() utilisent metricGlyph() pour ♥, ↻ et 👁", () => {
  const app = loadApp();
  app.setState({
    accounts: [{ name: "acc", handle: "alice", displayName: "Alice" }],
    posts: [],
    items: [],
    settings: {},
  });
  const card = app.tweetCard({
    id: "p1",
    account: "acc",
    status: "published",
    text: "Bonjour",
    publishedAt: "2026-01-01T10:00:00Z",
    metrics: { views: 1200, likes: 45, retweets: 12, engagementRatePct: 4.8 },
    tweetId: "999",
  }, "view");
  assert.match(card, /<span aria-hidden="true">👁<\/span><span class="sr-only">Vues<\/span>/);
  assert.match(card, /<span aria-hidden="true">♥<\/span><span class="sr-only">J&#39;aime<\/span>/);
  assert.match(card, /<span aria-hidden="true">↻<\/span><span class="sr-only">Reposts<\/span>/);

  const item = app.itemCard({
    id: "i1",
    account: "acc",
    source: "watch:user:bob",
    author: "bob",
    text: "Sujet intéressant",
    likes: 18,
    views: 640,
    fetchedAt: "2026-01-01T10:00:00Z",
    status: "pending",
    suggestion: "keep",
    score: 9,
  });
  assert.match(item, /<span aria-hidden="true">♥<\/span><span class="sr-only">J&#39;aime<\/span>/);
  assert.match(item, /<span aria-hidden="true">👁<\/span><span class="sr-only">Vues<\/span>/);
  assert.match(item, /<svg class="ico-12" aria-hidden="true" focusable="false"/);
});

test("vPublished rend un graphique barres accessible avec liste .sr-only échappée et des en-têtes scope=\"col\"", async () => {
  const stats = {
    totals: { posts: 2, measured: 2, views: 1500, viewsPosts: 2, likes: 60, retweets: 15, replies: 5 },
    lastMeasure: "2026-01-05T12:00:00Z",
    note: "Comparaisons sur 30 jours",
    compare: { kind: [{ label: "Thread", posts: 2, medianEngagement: 4.5, views: 1500, viewsPosts: 2 }], length: [], media: [], origin: [] },
    followers: [],
    posts: [
      { id: "p2", text: 'Deuxième post <script>alert("xss")</script>', publishedAt: "2026-01-04T10:00:00Z", measured: true, views: 1200, likes: 50, retweets: 12, engagementPct: 5.2 },
      { id: "p1", text: "Premier post", publishedAt: "2026-01-02T10:00:00Z", measured: true, views: 300, likes: 10, retweets: 3, engagementPct: 4.3 },
    ],
  };
  const app = loadApp(() => stats);
  app.setState({
    accounts: [{ name: "acc", handle: "alice" }],
    posts: [
      { id: "p1", account: "acc", text: "Premier post", tweetId: "1" },
      { id: "p2", account: "acc", text: 'Deuxième post <script>alert("xss")</script>', tweetId: "2" },
    ],
    settings: {},
  });
  const view = { innerHTML: "" };
  app.vPublished(view);
  // Laisser résoudre la promesse api(...)
  await new Promise(r => setImmediate(r));
  const body = app.getEl("#statbody").innerHTML;

  assert.match(body, /<svg[^>]*class="chart-bars"[^>]*role="img"[^>]*aria-label="Vues des 2 derniers posts : de 300 à 1[\s\u00a0\u202f]200 vues"[^>]*aria-describedby="pub-views-chart-desc"/);
  assert.match(body, /<div id="pub-views-chart-desc" class="sr-only"><ol><li>Premier post — 300 vues<\/li><li>Deuxième post &lt;script&gt;alert\(&quot;xss&quot;\)&lt;\/script&gt; — 1[\s\u00a0\u202f]200 vues<\/li><\/ol><\/div>/);
  assert.doesNotMatch(body, /<script>/);
  assert.match(body, /<th scope="col">Date<\/th><th scope="col">Post<\/th><th scope="col" class="num">Vues<\/th><th scope="col" class="num"><span aria-hidden="true">♥<\/span><span class="sr-only">J&#39;aime<\/span><\/th><th scope="col" class="num"><span aria-hidden="true">↻<\/span><span class="sr-only">Reposts<\/span><\/th>/);
  assert.match(body, /<th scope="col">Type de post<\/th>/);
});
