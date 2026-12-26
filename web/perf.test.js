"use strict";
// node --test web/perf.test.js : garde de polling, caches /api/stats et /api/sources, formatteurs mémoïsés, syncSeg et autosizeAll.
const { test } = require("node:test");
const assert = require("node:assert/strict");
const fs = require("node:fs");
const path = require("node:path");
const vm = require("node:vm");

const APP_SRC = fs.readFileSync(path.join(__dirname, "app.js"), "utf8");
const TZ_SRC = fs.readFileSync(path.join(__dirname, "tz.js"), "utf8");

function makeStorage(initial = {}) {
  const m = new Map(Object.entries(initial));
  return {
    get length() { return m.size },
    key(i) { return [...m.keys()][i] ?? null },
    getItem(k) { return m.has(k) ? m.get(k) : null },
    setItem(k, v) { m.set(k, String(v)) },
    removeItem(k) { m.delete(k) },
  };
}

function loadApp({ fetchHandler, initialStorage = {}, tzOverride, intlOverride } = {}) {
  const localStorage = makeStorage(initialStorage);
  const calls = [];
  const observedTargets = [];
  let overlayEl = null;
  let statbodyEl = null;
  let srcStatusEls = [];
  let srcgEls = [];
  const noop = () => {};

  const makeEl = (extra = {}) => ({
    innerHTML: "",
    textContent: "",
    className: "",
    value: "",
    placeholder: "",
    checked: false,
    dataset: {},
    style: {},
    isConnected: false,
    classList: {
      _set: new Set(),
      add(c) { this._set.add(c) },
      remove(c) { this._set.delete(c) },
      toggle(c, f) { if (f === undefined) { this._set.has(c) ? this._set.delete(c) : this._set.add(c) } else if (f) { this._set.add(c) } else { this._set.delete(c) } },
      contains(c) { return this._set.has(c) },
    },
    _attrs: new Map(),
    getAttribute(k) { return this._attrs.has(k) ? this._attrs.get(k) : null },
    setAttribute(k, v) { this._attrs.set(k, String(v)) },
    removeAttribute(k) { this._attrs.delete(k) },
    hasAttribute(k) { return this._attrs.has(k) },
    addEventListener: noop,
    removeEventListener: noop,
    append: noop,
    remove: noop,
    focus: noop,
    matches: () => false,
    contains: () => false,
    insertAdjacentHTML: noop,
    querySelector: () => null,
    querySelectorAll: () => [],
    closest: () => null,
    ...extra,
  });

  const rootEl = makeEl({ id: "root" });
  const viewEl = makeEl({ id: "view" });
  const toastsEl = makeEl({ id: "toasts" });
  const rdUrlEl = makeEl({ id: "rd-url", value: "https://www.reddit.com/r/golang/comments/abc/test/" });
  const rdAccEl = makeEl({ id: "rd-acc", value: "main" });
  const srcCommonEl = makeEl({ id: "src-common", querySelectorAll: () => srcgEls });

  const doc = {
    title: "",
    documentElement: { dataset: {}, setAttribute: noop },
    body: makeEl({ tagName: "BODY" }),
    hidden: false,
    activeElement: null,
    getElementById: (id) => (id === "root" ? rootEl : null),
    querySelector: (sel) => {
      if (sel === ".overlay") return overlayEl;
      if (sel === "#statbody") return statbodyEl;
      if (sel === "#root") return rootEl;
      if (sel === "#view") return viewEl;
      if (sel === "#toasts") return toastsEl;
      if (sel === "#rd-url") return rdUrlEl;
      if (sel === "#rd-acc") return rdAccEl;
      if (sel === "#src-common") return srcCommonEl;
      return null;
    },
    querySelectorAll: (sel) => {
      if (sel === "[data-src-status]") return srcStatusEls;
      if (sel === "[data-srcg]") return srcgEls;
      return [];
    },
    createElement: () => makeEl(),
    addEventListener: noop,
  };

  const defaultFetch = async (url, opt = {}) => {
    calls.push({ url, method: opt.method || "GET", body: opt.body ? JSON.parse(opt.body) : undefined });
    if (fetchHandler) return fetchHandler(url, opt);
    return { status: 200, json: async () => ({ ok: true, data: {} }) };
  };

  class MockMutationObserver {
    constructor(cb) { this.cb = cb }
    observe(target, opts) { observedTargets.push({ target, opts }) }
  }

  const sandbox = {
    console,
    Intl: intlOverride || Intl,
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
    localStorage,
    document: doc,
    location: { hash: "#/published", search: "", pathname: "/", reload: noop },
    history: { replaceState: noop },
    matchMedia: () => ({ matches: false, addEventListener: noop }),
    MutationObserver: MockMutationObserver,
    Toast: { holdTimer: noop },
    TZ: tzOverride || require("./tz.js"),
    fetch: defaultFetch,
    setTimeout: () => 0,
    clearTimeout: noop,
    setInterval: () => 0,
    clearInterval: noop,
    addEventListener: noop,
    confirm: () => true,
    prompt: () => "https://linkedin.com/feed/update/1",
  };
  sandbox.window = sandbox;
  sandbox.globalThis = sandbox;

  const instrumented = APP_SRC.replace(/\bboot\(\);\s*$/, "") + `
;globalThis.__test = {
  poll,
  holdNote,
  stateFingerprint,
  vPublished,
  vCalendar,
  counts,
  loadSources,
  invalidateStatsCache,
  invalidateSourcesCache,
  syncSeg,
  autosizeAll,
  fmtDate,
  nf,
  actions,
  edits,
  store,
  statsCache,
  getState: () => S,
  setState(s) { S = s; lastStateFp = stateFingerprint(s); },
  setBusy(v) { busy = v; },
  setDirty(v) { dirty = v; },
  setRender(fn) { render = fn; },
  getRDT: () => RDT,
  setRDT(v) { RDT = v; },
};`;

  const ctx = vm.createContext(sandbox);
  vm.runInContext(instrumented, ctx, { filename: "web/app.js" });
  return {
    ...ctx.__test,
    doc,
    calls,
    observedTargets,
    setOverlay(v) { overlayEl = v },
    setStatbody(el) { statbodyEl = el },
    setSrcStatusEls(els) { srcStatusEls = els },
    setSrcgEls(els) { srcgEls = els },
    makeEl,
  };
}

function baseState(extra = {}) {
  return {
    accounts: [{ name: "main", handle: "main", timezone: "Europe/Paris" }],
    posts: [],
    items: [],
    settings: { onboarded: true },
    learnings: [],
    rules: [],
    log: [],
    calendar: [],
    inbox: [],
    campaigns: [],
    candidates: [],
    control: { ok: true, attention: 0, at: "2026-12-20T10:00:00Z", loops: [{ name: "publish", label: "Publication", lastAt: "2026-12-20T09:59:00Z", everySec: 60, ageSec: 60, stale: false }] },
    ...extra,
  };
}

test("poll empêche deux requêtes /api/state concurrentes (in-flight guard)", async () => {
  let resolveFetch;
  const app = loadApp({
    fetchHandler: () => new Promise(res => { resolveFetch = res }),
  });
  let renders = 0;
  app.setRender(() => { renders++ });
  app.setState(baseState());

  const p1 = app.poll();
  const p2 = app.poll(); // doit être ignoré tant que p1 est en vol
  assert.equal(app.calls.length, 1);

  resolveFetch({ status: 200, json: async () => ({ ok: true, data: baseState() }) });
  await Promise.all([p1, p2]);
  assert.equal(app.calls.length, 1);
  assert.equal(renders, 0);

  // Une fois terminé, un nouvel appel repart bien.
  const p3 = app.poll();
  assert.equal(app.calls.length, 2);
  resolveFetch({ status: 200, json: async () => ({ ok: true, data: baseState({ version: "2" }) }) });
  await p3;
  assert.equal(renders, 1);
});

test("poll ignore render() quand l'état serveur est inchangé (y compris control.at et ageSec)", async () => {
  let tick = 0;
  const app = loadApp({
    fetchHandler: async (url) => {
      if (url === "/api/state") {
        tick++;
        const st = baseState({
          control: {
            ok: true,
            attention: 0,
            at: `2026-12-20T10:00:${String(tick * 25).padStart(2, "0")}Z`,
            loops: [{ name: "publish", label: "Publication", lastAt: "2026-12-20T09:59:00Z", everySec: 60, ageSec: 60 + tick * 25, stale: false }],
          },
        });
        if (tick === 3) st.posts = [{ id: "p1", account: "main", status: "draft", text: "Nouveau" }];
        return { status: 200, json: async () => ({ ok: true, data: st }) };
      }
      throw new Error("URL inattendue: " + url);
    },
  });
  let renders = 0;
  app.setRender(() => { renders++ });
  app.setState(baseState());

  await app.poll();
  await app.poll();
  assert.equal(renders, 0, "aucun render() tant que l'état utile ne change pas");
  assert.equal(app.calls.filter(c => c.url.startsWith("/api/stats")).length, 0);
  assert.equal(app.calls.filter(c => c.url.startsWith("/api/sources")).length, 0);

  await app.poll();
  assert.equal(renders, 1, "render() appelé dès qu'un vrai changement survient");
});

test("poll se met en pause si hidden, overlay, champ focalisé ou dirty", async () => {
  const app = loadApp({
    fetchHandler: async () => ({ status: 200, json: async () => ({ ok: true, data: baseState({ version: "next" }) }) }),
  });
  app.setRender(() => {});
  app.setState(baseState());

  app.doc.hidden = true;
  await app.poll();
  assert.equal(app.calls.length, 0);
  app.doc.hidden = false;

  app.setOverlay({});
  await app.poll();
  assert.equal(app.calls.length, 0);
  app.setOverlay(null);

  app.doc.activeElement = { tagName: "TEXTAREA" };
  await app.poll();
  assert.equal(app.calls.length, 0);
  app.doc.activeElement = null;

  app.setDirty(true);
  await app.poll();
  assert.equal(app.calls.length, 0);
  app.setDirty(false);

  await app.poll();
  assert.equal(app.calls.length, 1);
});

test("vPublished met en cache GET /api/stats par compte et période, et invalide sur metrics / publication", async () => {
  let statsCount = 0;
  const makeStats = (views) => ({
    totals: { posts: 1, measured: 1, neverMeasured: 0, views, likes: 10, retweets: 2, replies: 1, viewsPosts: 1 },
    lastMeasure: "2026-12-20T09:00:00Z",
    note: "ok",
    compare: { kind: [], length: [], media: [], origin: [] },
    followers: [],
    posts: [{ id: "p1", text: "Post 1", publishedAt: "2026-12-19T10:00:00Z", views, likes: 10, retweets: 2, engagementPct: 5.0, measured: true, measuredAt: "2026-12-20T09:00:00Z", late: true }],
  });

  const app = loadApp({
    fetchHandler: async (url) => {
      if (url.startsWith("/api/stats")) {
        statsCount++;
        return { status: 200, json: async () => ({ ok: true, data: makeStats(100 * statsCount) }) };
      }
      if (url === "/api/metrics") return { status: 200, json: async () => ({ ok: true, data: { updated: 1 } }) };
      if (url === "/api/publish-due") return { status: 200, json: async () => ({ ok: true, data: [{ id: "p2" }] }) };
      if (url === "/api/state") return { status: 200, json: async () => ({ ok: true, data: baseState() }) };
      return { status: 200, json: async () => ({ ok: true, data: {} }) };
    },
  });
  app.setState(baseState({ posts: [{ id: "p1", account: "main", status: "published", text: "Post 1", tweetId: "123" }] }));

  const statbody = app.makeEl();
  app.setStatbody(statbody);
  const view = app.makeEl();

  // 1er rendu : affiche Chargement… puis fetch /api/stats
  app.vPublished(view);
  assert.match(view.innerHTML, /Chargement…/);
  await new Promise(r => setImmediate(r));
  assert.equal(statsCount, 1);
  assert.match(statbody.innerHTML, /100/);

  // 2e rendu (même compte, même période) : rendu immédiat depuis le cache, zéro fetch, zéro "Chargement…"
  app.vPublished(view);
  assert.doesNotMatch(view.innerHTML, /Chargement…/);
  assert.match(view.innerHTML, /100/);
  assert.equal(statsCount, 1);

  // Changement de période : nouvelle entrée de cache
  app.store.set("statDays", "7");
  app.vPublished(view);
  await new Promise(r => setImmediate(r));
  assert.equal(statsCount, 2);

  // Clic manuel sur metrics : invalide le cache et recharge des chiffres frais
  app.setRender(() => app.vPublished(view));
  await app.actions.metrics(null);
  await new Promise(r => setImmediate(r));
  assert.equal(statsCount, 3);
  assert.match(statbody.innerHTML, /300/);

  // Action de publication (publish-due) : invalide aussi le cache
  await app.actions["publish-due"](null);
  await new Promise(r => setImmediate(r));
  assert.equal(statsCount, 4);
});

test("loadSources met en cache GET /api/sources et invalide sur src-save, src-poll, src-common-save et news-now", async () => {
  let srcFetches = 0;
  const app = loadApp({
    fetchHandler: async (url) => {
      if (url === "/api/sources") {
        srcFetches++;
        return {
          status: 200,
          json: async () => ({
            ok: true,
            data: { accounts: { main: { newsCount: srcFetches } }, defaults: { newsQuietMinutes: 4 } },
          }),
        };
      }
      if (url === "/api/state") return { status: 200, json: async () => ({ ok: true, data: baseState() }) };
      return { status: 200, json: async () => ({ ok: true, data: [] }) };
    },
  });
  app.setRender(() => {});
  app.setState(baseState());

  const statusEl = app.makeEl({ dataset: { srcStatus: "main" } });
  app.setSrcStatusEls([statusEl]);

  // Deux appels simultanés sont dédupliqués en un seul fetch
  await Promise.all([app.loadSources(), app.loadSources()]);
  assert.equal(srcFetches, 1);
  assert.match(statusEl.innerHTML, /1 actualité/);

  // Un appel suivant réutilise le cache sans refetch
  statusEl.innerHTML = "";
  await app.loadSources();
  assert.equal(srcFetches, 1);
  assert.match(statusEl.innerHTML, /1 actualité/);

  // Invalidation via src-poll
  await app.actions["src-poll"](app.makeEl({ dataset: { name: "main" } }));
  await app.loadSources();
  assert.equal(srcFetches, 2);
  assert.match(statusEl.innerHTML, /2 actualité/);

  // Invalidation via news-now
  await app.actions["news-now"](null);
  await app.loadSources();
  assert.equal(srcFetches, 3);

  // Invalidation via src-common-save
  await app.actions["src-common-save"](null);
  await app.loadSources();
  assert.equal(srcFetches, 4);

  // Invalidation via src-save
  const field = (val, checked = false) => ({ value: val, checked });
  const srcBox = {
    querySelector: (sel) => {
      if (sel.includes("news\"") || sel.includes("redditWarmup")) return field("", true);
      return field("");
    },
    querySelectorAll: () => [],
  };
  await app.actions["src-save"](app.makeEl({ dataset: { name: "main" }, closest: () => srcBox }));
  await app.loadSources();
  assert.equal(srcFetches, 5);
});

test("actions Reddit (reddit-draft, reddit-add-url, reddit-published) ne déclenchent qu'un seul render()", async () => {
  const app = loadApp({
    fetchHandler: async (url) => {
      if (url === "/api/state") return { status: 200, json: async () => ({ ok: true, data: baseState() }) };
      if (url === "/api/reddit/draft") return { status: 200, json: async () => ({ ok: true, data: { id: "d1" } }) };
      if (url === "/api/reddit/add-url") return { status: 200, json: async () => ({ ok: true, data: { existing: false } }) };
      if (url === "/api/posts/d1/reddit-published") return { status: 200, json: async () => ({ ok: true, data: { id: "d1" } }) };
      return { status: 200, json: async () => ({ ok: true, data: {} }) };
    },
  });
  let renders = 0;
  app.setRender(() => { renders++ });
  app.setState(baseState({ posts: [{ id: "d1", account: "main", kind: "reddit_reply", status: "draft", text: "ok" }] }));

  await app.actions["reddit-draft"](app.makeEl({ dataset: { acc: "main", id: "i1" } }));
  assert.equal(renders, 1);
  assert.equal(app.store.get("rdf"), "drafts");

  renders = 0;
  await app.actions["reddit-add-url"](null);
  assert.equal(renders, 1);
  assert.equal(app.store.get("rdf"), "drafts");

  renders = 0;
  app.setRDT({ accounts: [] });
  await app.actions["reddit-published"](app.makeEl({ dataset: { id: "d1" } }));
  assert.equal(renders, 1);
  assert.equal(app.getRDT(), null);
});

test("Intl.DateTimeFormat et Intl.NumberFormat sont mémoïsés dans app.js et tz.js", () => {
  let dtfCount = 0;
  let nfCount = 0;
  const RealDTF = Intl.DateTimeFormat;
  const RealNF = Intl.NumberFormat;
  const CountingIntl = {
    DateTimeFormat: function (...args) { dtfCount++; return new RealDTF(...args) },
    NumberFormat: function (...args) { nfCount++; return new RealNF(...args) },
    RelativeTimeFormat: Intl.RelativeTimeFormat,
  };

  // Vérification de tz.js + app.js avec le même Intl instrumenté (fmtDate délègue à TZ.format)
  const tzCtx = vm.createContext({
    Intl: CountingIntl,
    Date,
    Map,
    JSON,
    Array,
    Number,
    Promise,
    module: { exports: {} },
  });
  vm.runInContext(TZ_SRC, tzCtx, { filename: "web/tz.js" });
  const TZ = tzCtx.module.exports;

  const app = loadApp({ intlOverride: CountingIntl, tzOverride: TZ });
  const baseNF = nfCount; // 2 instances créées au chargement (nfStandard, nfCompact)
  // Chauffe le fuseau du navigateur et les deux jeux d'options dans le même tour
  app.fmtDate("2026-12-19T10:00:00Z");
  app.fmtDate("2026-12-19T10:00:00Z", { dateStyle: "short", timeStyle: "short" });
  const afterWarmupDTF = dtfCount;

  for (let i = 0; i < 50; i++) {
    app.fmtDate("2026-12-19T10:00:00Z");
    app.fmtDate("2026-12-19T10:00:00Z", { dateStyle: "short", timeStyle: "short" });
    app.nf(i * 500);
  }
  assert.equal(dtfCount - afterWarmupDTF, 0, "aucun DateTimeFormat supplémentaire alloué sur 100 appels fmtDate");
  assert.equal(nfCount - baseNF, 0, "aucun NumberFormat supplémentaire alloué");

  const startTzDTF = dtfCount;
  for (let i = 0; i < 40; i++) {
    TZ.zoneOf({ timezone: "Europe/Paris" });
    TZ.dayLabel("2026-12-20");
    TZ.zoneLabel("Europe/Paris", Date.UTC(2026, 11, 20));
  }
  assert.equal(dtfCount - startTzDTF, 3, "validZone, dayLabel et zoneLabel n'allouent qu'une fois chacun pour 120 appels");
});

test("syncSeg n'observe plus document.body et met à jour aria-pressed à la demande", () => {
  const app = loadApp();
  const bodyObserved = app.observedTargets.some(o => o.target === app.doc.body);
  assert.equal(bodyObserved, false, "aucun MutationObserver ne doit observer document.body");

  const b1 = app.makeEl();
  b1.classList.add("on");
  const b2 = app.makeEl();
  const seg = app.makeEl({ querySelectorAll: (sel) => sel === ".seg button" ? [b1, b2] : [] });
  app.syncSeg(seg);
  assert.equal(b1.getAttribute("aria-pressed"), "true");
  assert.equal(b2.getAttribute("aria-pressed"), "false");
});

test("autosizeAll sépare les passes reset, lecture scrollHeight et écriture height", () => {
  const app = loadApp();
  const ops = [];
  const makeTa = (name, sh) => ({
    style: {
      set height(v) { ops.push(`${name}:write:${v}`) },
    },
    get scrollHeight() { ops.push(`${name}:read`); return sh },
  });
  app.autosizeAll([makeTa("a", 80), makeTa("b", 120)]);
  assert.deepEqual(ops, [
    "a:write:auto",
    "b:write:auto",
    "a:read",
    "b:read",
    "a:write:84px",
    "b:write:124px",
  ]);
});

test("vCalendar filtre les posts hors fenêtre de 7 jours avant d'appeler TZ.dayKeyIn", () => {
  const realTZ = require("./tz.js");
  let dayKeyCalls = 0;
  const spyTZ = {
    ...realTZ,
    dayKeyIn(t, z) { dayKeyCalls++; return realTZ.dayKeyIn(t, z) },
  };
  const app = loadApp({ tzOverride: spyTZ });
  const now = Date.now();
  const posts = [
    { id: "in1", account: "main", status: "published", text: "récent", publishedAt: new Date(now).toISOString() },
    ...Array.from({ length: 100 }, (_, i) => ({
      id: "old" + i,
      account: "main",
      status: "published",
      text: "ancien " + i,
      publishedAt: new Date(now - (30 + i) * 86400000).toISOString(),
    })),
  ];
  app.setState(baseState({ posts }));
  const view = app.makeEl();
  app.vCalendar(view);
  // 1 appel pour `today`, 1 appel pour `in1`, 0 pour les 100 anciens posts
  assert.equal(dayKeyCalls, 2);
});
