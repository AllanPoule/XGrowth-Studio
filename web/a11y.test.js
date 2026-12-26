"use strict";
// node --test web/a11y.test.js : annonceur centralisé, régions toasts découplées, éditeurs de brouillons,
// icônes SVG décoratives, ring(), sparkline(), graphique en barres, en-têtes de vPublished et metricGlyph().
const { test } = require("node:test");
const assert = require("node:assert/strict");
const fs = require("node:fs");
const path = require("node:path");
const vm = require("node:vm");
const { loadStudio, matches } = require("../scripts/minidom.js");

const INDEX_HTML = fs.readFileSync(path.join(__dirname, "index.html"), "utf8");
const APP_SRC = fs.readFileSync(path.join(__dirname, "app.js"), "utf8");

function makeEl(tag = "div", props = {}) {
  const attrs = new Map();
  const classes = new Set();
  const children = [];
  const el = {
    tagName: tag.toUpperCase(),
    id: props.id || "",
    innerHTML: "",
    textContent: "",
    value: props.value || "",
    dataset: { ...(props.dataset || {}) },
    style: {},
    scrollHeight: 80,
    previousElementSibling: props.previousElementSibling || null,
    children,
    classList: {
      add: (...c) => c.forEach(x => classes.add(x)),
      remove: (...c) => c.forEach(x => classes.delete(x)),
      toggle: (c, force) => {
        if (force === undefined) { if (classes.has(c)) { classes.delete(c); return false } classes.add(c); return true }
        if (force) classes.add(c); else classes.delete(c);
        return !!force;
      },
      contains: c => classes.has(c),
    },
    get className() { return [...classes].join(" ") },
    set className(v) { classes.clear(); String(v || "").split(/\s+/).filter(Boolean).forEach(x => classes.add(x)) },
    setAttribute(k, v) { attrs.set(k, String(v)) },
    getAttribute(k) { return attrs.has(k) ? attrs.get(k) : null },
    removeAttribute(k) { attrs.delete(k) },
    hasAttribute(k) { return attrs.has(k) },
    append(...nodes) { children.push(...nodes) },
    remove() { el.removed = true },
    addEventListener() {},
    removeEventListener() {},
    querySelector(sel) { return props.querySelector ? props.querySelector(sel) : null },
    querySelectorAll(sel) { return props.querySelectorAll ? props.querySelectorAll(sel) : [] },
    closest() { return null },
  };
  return el;
}

function loadApp({ fetchHandler, elements = {}, queryAll = {} } = {}) {
  const srStatus = makeEl("div", { id: "sr-status" });
  const srAlert = makeEl("div", { id: "sr-alert" });
  const toastsPolite = makeEl("div", { id: "toasts-polite" });
  const toastsAssertive = makeEl("div", { id: "toasts-assertive" });
  const toasts = makeEl("div", { id: "toasts" });
  const aiOut = makeEl("div", { id: "ai-out" });
  const statBody = makeEl("div", { id: "statbody" });
  const modelInput = makeEl("input", { id: "model", value: "claude-sonnet" });

  const bySelector = {
    "#root": makeEl("div", { id: "root" }),
    "#sr-status": srStatus,
    "#sr-alert": srAlert,
    "#toasts-polite": toastsPolite,
    "#toasts-assertive": toastsAssertive,
    "#toasts": toasts,
    "#ai-out": aiOut,
    "#statbody": statBody,
    "#model": modelInput,
    ...elements,
  };

  let rafSeq = 0;
  const rafQueue = new Map();
  const flushFrames = () => {
    const entries = [...rafQueue.entries()];
    rafQueue.clear();
    for (const [, fn] of entries) fn();
  };

  const holdTimerCalls = [];
  const noop = () => {};
  const storage = new Map();

  const document = {
    documentElement: { dataset: {}, setAttribute: noop },
    body: makeEl("body"),
    hidden: true,
    activeElement: null,
    getElementById: id => bySelector["#" + id] || null,
    querySelector: sel => bySelector[sel] || makeEl(),
    querySelectorAll: sel => queryAll[sel] || [],
    createElement: tag => makeEl(tag),
    addEventListener: noop,
  };

  const defaultFetch = async (url, opt = {}) => {
    if (url === "/api/auth/status") {
      return { status: 200, json: async () => ({ ok: true, data: { authenticated: false } }) };
    }
    if (fetchHandler) return fetchHandler(url, opt);
    return { status: 200, json: async () => ({ ok: true, data: {} }) };
  };

  const sandbox = {
    console,
    URLSearchParams,
    localStorage: {
      get length() { return storage.size },
      key: i => [...storage.keys()][i] ?? null,
      getItem: k => storage.has(k) ? storage.get(k) : null,
      setItem: (k, v) => storage.set(k, String(v)),
      removeItem: k => storage.delete(k),
    },
    document,
    location: { hash: "", search: "", pathname: "/", reload: noop },
    history: { replaceState: noop },
    matchMedia: () => ({ matches: false, addEventListener: noop }),
    MutationObserver: class { observe() {} },
    Toast: { holdTimer: (el, ms, cb) => holdTimerCalls.push({ el, ms, cb }) },
    TZ: { fmt: () => "" },
    fetch: defaultFetch,
    requestAnimationFrame: fn => { const id = ++rafSeq; rafQueue.set(id, fn); return id },
    cancelAnimationFrame: id => { rafQueue.delete(id) },
    setTimeout: () => 0,
    clearTimeout: noop,
    setInterval: () => 0,
    clearInterval: noop,
    addEventListener: noop,
  };
  sandbox.window = sandbox;
  sandbox.globalThis = sandbox;

  const ctx = vm.createContext(sandbox);
  vm.runInContext(
    APP_SRC + `\n;globalThis.__a11y = {
      toast, announce, actions, wizard, vPublished, loadSources, tweetCard, bindDraftEditors, cntText,
      setState(s) { S = s; },
      setProviders(p) { P = p; },
      setRender(fn) { render = fn; },
    };`,
    ctx,
    { filename: "web/app.js" },
  );

  ctx.__a11y.setRender(noop);
  ctx.__a11y.setState({ accounts: [{ name: "x1", handle: "alice", platform: "x" }], posts: [], settings: {} });
  ctx.__a11y.setProviders([{ id: "claude-code", name: "Claude Code" }]);

  return {
    ...ctx.__a11y,
    srStatus,
    srAlert,
    toastsPolite,
    toastsAssertive,
    aiOut,
    statBody,
    holdTimerCalls,
    flushFrames,
    bySelector,
    queryAll,
  };
}

test("web/index.html monte #sr-status, #sr-alert, #toasts-polite et #toasts-assertive hors #root sans imbrication", () => {
  assert.match(INDEX_HTML, /<div id="root"><\/div>/);
  assert.match(INDEX_HTML, /<div id="toasts">/);
  assert.doesNotMatch(INDEX_HTML, /<div id="toasts"[^>]*\b(?:role|aria-live)=/);
  assert.match(INDEX_HTML, /<div id="toasts-polite"[^>]*role="status"[^>]*aria-live="polite"[^>]*><\/div>/);
  assert.match(INDEX_HTML, /<div id="toasts-assertive"[^>]*role="alert"[^>]*aria-live="assertive"[^>]*><\/div>/);
  assert.match(INDEX_HTML, /<div id="sr-status"[^>]*class="sr-only"[^>]*role="status"[^>]*aria-live="polite"[^>]*aria-atomic="true"[^>]*><\/div>/);
  assert.match(INDEX_HTML, /<div id="sr-alert"[^>]*class="sr-only"[^>]*role="alert"[^>]*aria-live="assertive"[^>]*aria-atomic="true"[^>]*><\/div>/);
});

test("toast() route les succès vers #toasts-polite et les erreurs vers #toasts-assertive sans role='alert' sur .toast", () => {
  const app = loadApp();
  app.toast("Enregistré");
  app.toast("Erreur réseau", true);

  assert.equal(app.toastsPolite.children.length, 1);
  assert.equal(app.toastsAssertive.children.length, 1);
  assert.equal(app.toastsPolite.children[0].className, "toast");
  assert.equal(app.toastsPolite.children[0].getAttribute("role"), null);
  assert.equal(app.toastsAssertive.children[0].className, "toast err");
  assert.equal(app.toastsAssertive.children[0].getAttribute("role"), null);
  assert.equal(app.holdTimerCalls.length, 1);
  assert.equal(app.holdTimerCalls[0].ms, 6000);
});

test("announce() vide puis écrit au frame suivant, gère les répétitions et annule les frames obsolètes", () => {
  const app = loadApp();
  app.announce("Premier message", "polite");
  assert.equal(app.srStatus.textContent, "");
  app.flushFrames();
  assert.equal(app.srStatus.textContent, "Premier message");

  // Répétition du même message : vidé immédiatement puis réécrit au frame suivant.
  app.announce("Premier message", "polite");
  assert.equal(app.srStatus.textContent, "");
  app.flushFrames();
  assert.equal(app.srStatus.textContent, "Premier message");

  // Appels rapides successifs : seul le dernier message est écrit.
  app.announce("Erreur 1", "assertive");
  app.announce("Erreur 2", "assertive");
  assert.equal(app.srAlert.textContent, "");
  app.flushFrames();
  assert.equal(app.srAlert.textContent, "Erreur 2");
});

test("ai-test et ob-test annoncent le succès (polite) et rendent l'échec en role='alert' sans doublon, y compris après wizard.render()", async () => {
  let testResp = { ok: true, provider: "claude-code", ms: 1200, sample: "Bonjour" };
  const app = loadApp({
    fetchHandler: async url => {
      if (url === "/api/ai/test") return { status: 200, json: async () => ({ ok: true, data: testResp }) };
      return { status: 200, json: async () => ({ ok: true, data: {} }) };
    },
  });
  app.setState({ ai: { provider: "claude-code" }, accounts: [], posts: [], settings: {} });

  await app.actions["ai-test"](null);
  app.flushFrames();
  assert.match(app.srStatus.textContent, /Claude Code répond en 1\.2 s/);

  app.srStatus.textContent = "";
  testResp = { ok: false, provider: "claude-code", error: "clé manquante" };
  await app.actions["ai-test"](null);
  app.flushFrames();
  assert.match(app.aiOut.innerHTML, /role="alert">clé manquante</);
  assert.equal(app.srStatus.textContent, "");
  assert.equal(app.srAlert.textContent, "");

  // ob-test : vérifie que l'annonce a lieu après wizard.render()
  const order = [];
  app.wizard.w = { provider: "claude-code", model: "" };
  app.wizard.readStep = () => {};
  app.wizard.render = () => { order.push("render") };
  const origFlush = app.flushFrames;
  testResp = { ok: true, provider: "claude-code", ms: 800, sample: "OK" };
  await app.wizard.actions["ob-test"](null);
  assert.deepEqual(order, ["render"]);
  origFlush();
  assert.match(app.srStatus.textContent, /Claude Code répond en 0\.8 s/);
});

test("li-hooks, li-humanize, li-audit et li-tics annoncent un résumé concis en polite", async () => {
  const out = makeEl("div");
  const app = loadApp({
    elements: { '[data-li-out="p1"]': out },
    fetchHandler: async url => {
      if (url.endsWith("/hooks")) return { status: 200, json: async () => ({ ok: true, data: { hooks: ["H1", "H2"] } }) };
      if (url.endsWith("/humanize")) return { status: 200, json: async () => ({ ok: true, data: { text: "Texte", changes: ["Moins formel"] } }) };
      if (url.endsWith("/audit")) return { status: 200, json: async () => ({ ok: true, data: { chars: 420, hookChars: 80, tics: [{ rule: "r", severity: "moyenne", excerpt: "x" }], suggestions: [{ area: "Accroche", advice: "Court" }] } }) };
      if (url.endsWith("/tics")) return { status: 200, json: async () => ({ ok: true, data: { tics: [] } }) };
      return { status: 200, json: async () => ({ ok: true, data: {} }) };
    },
  });
  const btn = makeEl("button", { dataset: { id: "p1" } });
  btn.isConnected = true;

  await app.actions["li-hooks"](btn);
  app.flushFrames();
  assert.equal(app.srStatus.textContent, "2 accroche(s) proposée(s) sous le brouillon");

  await app.actions["li-humanize"](btn);
  app.flushFrames();
  assert.equal(app.srStatus.textContent, "Version proposée sous le brouillon, rien n'est appliqué");

  await app.actions["li-audit"](btn);
  app.flushFrames();
  assert.equal(app.srStatus.textContent, "Audit terminé : 1 suggestion(s), 1 tic(s) repéré(s)");

  await app.actions["li-tics"](btn);
  app.flushFrames();
  assert.equal(app.srStatus.textContent, "Contrôle terminé : aucun tic repéré");
});

test("vPublished reste muet au chargement initial et annonce les erreurs en assertive", async () => {
  let shouldFail = false;
  const app = loadApp({
    fetchHandler: async url => {
      if (url.startsWith("/api/stats")) {
        if (shouldFail) return { status: 500, json: async () => ({ ok: false, error: { message: "base indisponible" } }) };
        return {
          status: 200,
          json: async () => ({
            ok: true,
            data: {
              totals: { posts: 3, measured: 2, neverMeasured: 1, views: 100, likes: 10, retweets: 2, replies: 1, viewsPosts: 2 },
              posts: [],
              compare: { kind: [], length: [], media: [], origin: [] },
              followers: [],
              note: "",
            },
          }),
        };
      }
      return { status: 200, json: async () => ({ ok: true, data: {} }) };
    },
  });

  const view = makeEl("div");
  app.vPublished(view);
  await new Promise(r => setImmediate(r));
  app.flushFrames();
  assert.equal(app.srStatus.textContent, "");

  shouldFail = true;
  app.vPublished(view);
  await new Promise(r => setImmediate(r));
  app.flushFrames();
  assert.equal(app.srAlert.textContent, "Statistiques indisponibles : base indisponible");
});

test("loadSources annonce le statut (polite) et les erreurs dédupliquées (assertive)", async () => {
  const s1 = makeEl("span", { dataset: { srcStatus: "x1" } });
  const s2 = makeEl("span", { dataset: { srcStatus: "x1" } }); // doublon comme dans vReddit
  let resp = {
    accounts: { x1: { changelogAt: new Date().toISOString(), newsCount: 2 } },
    defaults: {},
  };
  const app = loadApp({
    queryAll: { "[data-src-status]": [s1, s2] },
    fetchHandler: async url => {
      if (url === "/api/sources") return { status: 200, json: async () => ({ ok: true, data: resp }) };
      return { status: 200, json: async () => ({ ok: true, data: {} }) };
    },
  });

  await app.loadSources();
  app.flushFrames();
  assert.match(app.srStatus.textContent, /^État des sources chargé :/);

  resp = {
    accounts: { x1: { lastError: "timeout GitHub" } },
    defaults: {},
  };
  await app.loadSources();
  app.flushFrames();
  assert.equal(app.srAlert.textContent, "Erreur de relevé des sources : timeout GitHub");
});

test("tweetCard et bindDraftEditors affichent un indice textuel hors couleur, basculent aria-invalid/aria-describedby et n'annoncent qu'au franchissement", () => {
  const app = loadApp();
  app.setState({
    accounts: [{ name: "x1", handle: "alice", platform: "x" }],
    posts: [{ id: "p1", account: "x1", text: "a".repeat(285), status: "draft" }],
    settings: {},
  });

  const overHtml = app.tweetCard({ id: "p1", account: "x1", text: "a".repeat(285), status: "draft" }, "edit");
  assert.match(overHtml, /aria-invalid="true"/);
  assert.match(overHtml, /aria-describedby="cnt-p1"/);
  assert.match(overHtml, /class="cnt over" id="cnt-p1" data-cnt="p1">285 \/ 280 · limite dépassée \(\+5\)</);

  const okHtml = app.tweetCard({ id: "p2", account: "x1", text: "court", status: "draft" }, "edit");
  assert.doesNotMatch(okHtml, /aria-invalid="true"/);
  assert.doesNotMatch(okHtml, /aria-describedby="cnt-p2"/);
  assert.match(okHtml, /class="cnt " id="cnt-p2" data-cnt="p2">5 \/ 280</);

  // Test interactif de bindDraftEditors
  const ringEl = { outerHTML: "" };
  const cntEl = makeEl("span", { id: "cnt-p1", previousElementSibling: ringEl });
  const taEl = makeEl("textarea", { dataset: { edit: "p1" }, value: "a".repeat(279) });
  const root = makeEl("div", {
    querySelector: sel => sel === '[data-cnt="p1"]' ? cntEl : null,
    querySelectorAll: sel => sel === "[data-edit]" ? [taEl] : [],
  });

  app.bindDraftEditors(root);

  // Encore dans la limite (280) : aucune annonce
  taEl.value = "a".repeat(280);
  taEl.oninput();
  app.flushFrames();
  assert.equal(app.srStatus.textContent, "");
  assert.equal(taEl.getAttribute("aria-invalid"), null);
  assert.equal(taEl.getAttribute("aria-describedby"), null);
  assert.equal(cntEl.textContent, "280 / 280");

  // Franchissement de la limite (281) : annonce une fois
  taEl.value = "a".repeat(281);
  taEl.oninput();
  app.flushFrames();
  assert.equal(app.srStatus.textContent, "Limite dépassée : 281 caractères sur 280");
  assert.equal(taEl.getAttribute("aria-invalid"), "true");
  assert.equal(taEl.getAttribute("aria-describedby"), "cnt-p1");
  assert.equal(cntEl.textContent, "281 / 280 · limite dépassée (+1)");
  assert.equal(cntEl.classList.contains("over"), true);

  // Frappe supplémentaire au-delà de la limite (282) : PAS de nouvelle annonce
  app.srStatus.textContent = "";
  taEl.value = "a".repeat(282);
  taEl.oninput();
  app.flushFrames();
  assert.equal(app.srStatus.textContent, "");
  assert.equal(cntEl.textContent, "282 / 280 · limite dépassée (+2)");

  // Retour sous la limite (275) : annonce une fois et retrait des attributs
  taEl.value = "a".repeat(275);
  taEl.oninput();
  app.flushFrames();
  assert.equal(app.srStatus.textContent, "Limite respectée : 275 caractères sur 280");
  assert.equal(taEl.getAttribute("aria-invalid"), null);
  assert.equal(taEl.getAttribute("aria-describedby"), null);
  assert.equal(cntEl.textContent, "275 / 280");
  assert.equal(cntEl.classList.contains("over"), false);
});

function loadMarkupApp(apiResponder) {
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

test("toutes les 28 icônes SVG de I et icon() portent aria-hidden=\"true\" et focusable=\"false\"", () => {
  const app = loadMarkupApp();
  const keys = Object.keys(app.I).filter(k => k !== "logo");
  assert.equal(keys.length, 28);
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
  const app = loadMarkupApp();
  for (const [n, max] of [[10, 280], [260, 280], [300, 280]]) {
    const html = app.ring(n, max);
    assert.match(html, /^<svg class="ring [^"]*" viewBox="0 0 26 26" aria-hidden="true" focusable="false">/);
  }
});

test("sparkline() rend role=\"img\" et un aria-label dynamique en français", () => {
  const app = loadMarkupApp();
  assert.equal(app.sparkline([]), "");
  assert.equal(app.sparkline([{ publishedAt: "2026-01-01T10:00:00Z", metrics: { views: 50 } }]), "");

  const up = app.sparkline([
    { publishedAt: "2026-01-02T10:00:00Z", metrics: { views: 300 } },
    { publishedAt: "2026-01-01T10:00:00Z", metrics: { views: 100 } },
    { publishedAt: "2026-01-03T10:00:00Z", metrics: { views: 450 } },
  ]);
  assert.match(up, /<svg class="spark"[^>]*role="img"[^>]*aria-label="[^"]*3 posts[^"]*minimum 100[^"]*maximum 450[^"]*dernier 450[^"]*en hausse par rapport au précédent"/);

  const down = app.sparkline([
    { publishedAt: "2026-01-01T10:00:00Z", metrics: { views: 500 } },
    { publishedAt: "2026-01-02T10:00:00Z", metrics: { views: 200 } },
  ]);
  assert.match(down, /aria-label="[^"]*2 posts[^"]*minimum 200[^"]*maximum 500[^"]*dernier 200[^"]*en baisse par rapport au précédent"/);

  const flat = app.sparkline([
    { publishedAt: "2026-01-01T10:00:00Z", metrics: { views: 0, viewsKnown: true } },
    { publishedAt: "2026-01-02T10:00:00Z", metrics: { views: 0, viewsKnown: true } },
  ]);
  assert.match(flat, /aria-label="[^"]*2 posts[^"]*minimum 0[^"]*maximum 0[^"]*dernier 0[^"]*stable par rapport au précédent"/);
});

test("metricGlyph() masque le symbole et ajoute un libellé .sr-only échappé", () => {
  const app = loadMarkupApp();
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
  const app = loadMarkupApp();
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
  const app = loadMarkupApp(() => stats);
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

test("sparkline() : une mesure absente n'entre pas dans la courbe, un vrai zéro y entre", () => {
  const app = loadMarkupApp();
  const p = (d, metrics) => ({ publishedAt: `2026-01-0${d}T10:00:00Z`, metrics });
  const html = app.sparkline([p(1, { views: 500 }), p(2, { views: 800 }), p(3, { views: 1200 }), p(4, { views: 0 }), p(5, undefined)]);
  assert.match(html, /sur 3 posts : minimum 500, maximum 1[\s\u00a0\u202f]200, dernier 1[\s\u00a0\u202f]200, en hausse/);
  assert.equal(html.match(/points="([^"]*)"/)[1].split(" ").length, 3);
  // le contrôle « moins de 2 points » porte sur les seules mesures connues
  assert.equal(app.sparkline([p(1, { views: 500 }), p(2, { views: 0 })]), "");
  assert.match(app.sparkline([p(1, { views: 500 }), p(2, { views: 0, viewsKnown: true })]), /sur 2 posts : minimum 0, .*dernier 0, en baisse/);
});

test("sparkline() : le sens annoncé est celui du dernier post face au précédent, pas une tendance", () => {
  const app = loadMarkupApp();
  const html = app.sparkline([1000, 900, 100, 120].map((views, i) => ({ publishedAt: `2026-01-0${i + 1}T10:00:00Z`, metrics: { views } })));
  const label = html.match(/aria-label="([^"]*)"/)[1];
  assert.match(label, /dernier 120, en hausse par rapport au précédent$/);
  assert.doesNotMatch(label, /tendance/);
});

test("tweetCard() : vues inconnues = indisponible, vrai zéro = 0", () => {
  const app = loadMarkupApp();
  app.setState({ accounts: [{ name: "acc", handle: "alice" }], posts: [], items: [], settings: {} });
  const line = metrics => app.tweetCard({ id: "p1", account: "acc", status: "published", text: "Bonjour", publishedAt: "2026-01-01T10:00:00Z", metrics }, "view")
    .match(/<span class="sr-only">Vues<\/span>.*/)[0].replace(/<[^>]*>/g, "");
  assert.match(line({ views: 0, likes: 3, retweets: 1, engagementRatePct: 0 }), /^Vues indisponible · ♥J&#39;aime 3 · ↻Reposts 1 · indisponible/);
  assert.match(line({ views: 0, viewsKnown: true, likes: 0, retweets: 0, engagementRatePct: 0 }), /^Vues 0 · /);
  assert.match(line({ views: 40, likes: 2, retweets: 0, engagementRatePct: 5 }), /^Vues 40 · .* · 5\.0 %/);
});

// Rend la page Performances dans le petit DOM, avec un post mesuré sans vues.
async function renderStats() {
  const posts = [
    { id: "p3", text: "Sans mesure", publishedAt: "2026-01-05T10:00:00Z", measured: true, views: null, likes: 1, retweets: 0, engagementPct: null },
    { id: "p2", text: "Deuxième", publishedAt: "2026-01-04T10:00:00Z", measured: true, views: 1200, likes: 50, retweets: 12, engagementPct: 5.2 },
    { id: "p1", text: "Premier", publishedAt: "2026-01-02T10:00:00Z", measured: true, views: 500, likes: 10, retweets: 3, engagementPct: 4.3 },
  ];
  const stats = { totals: { posts: 3, measured: 3, views: 1700, viewsPosts: 2, likes: 61, retweets: 15, replies: 5 }, lastMeasure: "2026-01-05T12:00:00Z", note: "",
    compare: { kind: [{ label: "Post", posts: 3, medianEngagement: 4.5, views: 1700, viewsPosts: 2 }], length: [], media: [], origin: [] }, followers: [], posts };
  const app = loadStudio({ api: () => stats, names: ["vPublished"] });
  app.setState({ accounts: [{ name: "acc", handle: "alice" }], posts: [], settings: {} });
  const root = app.document.querySelector("#root");
  root.innerHTML = '<div id="view"></div>';
  app.vPublished(root.querySelector("#view"));
  await new Promise(r => setImmediate(r));
  return root;
}

test("graphique en barres : un post sans mesure de vues n'a ni barre ni ligne", async () => {
  const root = await renderStats();
  assert.equal(root.querySelectorAll(".chart-bars rect").length, 2);
  assert.deepEqual(root.querySelectorAll("#pub-views-chart-desc li").map(li => li.textContent.replace(/\s/g, " ")), ["Premier — 500 vues", "Deuxième — 1 200 vues"]);
  assert.match(root.querySelector(".chart-bars").getAttribute("aria-label"), /^Vues des 2 derniers posts : de 500 à/);
});

// Valeur calculée d'une propriété CSS (feuilles chargées dans l'ordre de index.html, hors @media) : spécificité, puis ordre.
function computed(el, prop) {
  let best = null, order = 0;
  for (const f of ["app.css", "brand.css"]) {
    const css = fs.readFileSync(path.join(__dirname, f), "utf8").replace(/\/\*[\s\S]*?\*\//g, "").replace(/@[^{};]*\{(?:[^{}]*\{[^{}]*\})*[^{}]*\}/g, "");
    for (const [, sels, body] of css.matchAll(/([^{}]+)\{([^{}]*)\}/g)) {
      const decl = [...body.matchAll(/(?:^|;)\s*([\w-]+)\s*:\s*([^;]+)/g)].filter(d => d[1] === prop).pop();
      order++;
      if (!decl) continue;
      for (const sel of sels.split(",").map(s => s.trim())) {
        if (/::|:(?!not|last-child)/.test(sel) || !/^[\w\s.#>*[\]="'-]+$/.test(sel) || !matches(el, sel)) continue;
        const spec = (sel.match(/#/g) || []).length * 1e4 + (sel.match(/[.[]/g) || []).length * 100 + (sel.match(/(?:^|[\s>])[a-z]/g) || []).length;
        if (!best || spec > best.spec || (spec === best.spec && order >= best.order)) best = { spec, order, v: decl[2].trim() };
      }
    }
  }
  return best?.v ?? "";
}

test("sous 900 px, les champs font 16 px et le zoom manuel reste permis (pas de zoom forcé de Safari sur iPhone)", () => {
  const read = f => fs.readFileSync(path.join(__dirname, f), "utf8").replace(/\/\*[\s\S]*?\*\//g, "");
  const css = read("app.css") + read("brand.css");
  const narrow = read("app.css").match(/@media \(max-width:900px\)\{(?:[^{}]*\{[^{}]*\})*[^{}]*\}/g).join("");
  assert.match(narrow, /(?:^|[{}])\s*input,textarea,select\{font-size:16px!important\}/);
  // aucune autre règle !important ne peut repasser devant
  assert.equal(css.match(/font(?:-size)?:[^;{}]*!important/g).length, 1);
  assert.doesNotMatch(read("index.html"), /maximum-scale|user-scalable/);
});

for (const route of ["home", "compose"]) {
  test(`${route} : la liste « Type » ne dépasse pas son bloc, même avec un libellé long`, () => {
    const app = loadStudio({ hash: "#/" + route, names: ["render"] });
    app.setState({ accounts: [{ name: "acc", handle: "alice", postTypes: [{ key: "t", label: "Un libellé de type de post nettement plus large qu'un téléphone" }] }], posts: [], items: [], learnings: [], rules: [], log: [], calendar: [], settings: {} });
    app.render();
    const sel = app.document.querySelector('select[title="Type de post"]');
    assert.ok(!sel.classList.contains("hidden"), "la liste est affichée");
    assert.equal(computed(sel, "max-width"), "100%");
  });
}

test("Performances à 375 px : aucun texte .sr-only ne sort du bloc défilant de son tableau", async () => {
  const hidden = (await renderStats()).querySelectorAll(".tbl-wrap .sr-only");
  assert.ok(hidden.length >= 2, "les en-têtes ♥ et ↻ portent un texte masqué");
  for (const el of hidden) {
    assert.equal(computed(el, "position"), "absolute");
    // on remonte jusqu'au bloc conteneur ; franchir un bloc défilant avant de l'atteindre, c'est lui échapper
    let box = el.parentElement;
    while (box && !/^(relative|absolute|fixed|sticky)$/.test(computed(box, "position"))) {
      assert.notEqual(computed(box, "overflow-x"), "auto", `« ${el.textContent} » échappe au défilement de .${box.className}`);
      box = box.parentElement;
    }
    assert.ok(box, "bloc conteneur attendu dans la page");
  }
});
