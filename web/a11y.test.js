"use strict";
// node --test web/a11y.test.js : annonceur centralisé, régions toasts découplées et éditeurs de brouillons.
const test = require("node:test");
const assert = require("node:assert/strict");
const fs = require("node:fs");
const path = require("node:path");
const vm = require("node:vm");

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
  assert.equal(app.holdTimerCalls.length, 2);
  assert.equal(app.holdTimerCalls[0].ms, 6000);
  assert.equal(app.holdTimerCalls[1].ms, 12000);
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

test("ai-test et ob-test annoncent le succès (polite) et l'échec (assertive), y compris après wizard.render()", async () => {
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

  testResp = { ok: false, provider: "claude-code", error: "clé manquante" };
  await app.actions["ai-test"](null);
  app.flushFrames();
  assert.match(app.srAlert.textContent, /Échec du test IA : clé manquante/);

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
  const btn = { dataset: { id: "p1" }, isConnected: false, innerHTML: "" };

  await app.actions["li-hooks"](btn);
  app.flushFrames();
  assert.equal(app.srStatus.textContent, "2 accroches proposées");

  await app.actions["li-humanize"](btn);
  app.flushFrames();
  assert.equal(app.srStatus.textContent, "Version humanisée proposée (1 changement)");

  await app.actions["li-audit"](btn);
  app.flushFrames();
  assert.equal(app.srStatus.textContent, "Audit terminé : 420 caractères, 1 tic, 1 suggestion");

  await app.actions["li-tics"](btn);
  app.flushFrames();
  assert.equal(app.srStatus.textContent, "Contrôle anti-tics terminé : aucun tic repéré.");
});

test("vPublished annonce le chargement des stats (polite) et les erreurs (assertive)", async () => {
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
  assert.equal(app.srStatus.textContent, "Statistiques chargées : 3 posts publiés, 2 mesurés");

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
  assert.match(overHtml, /id="cnt-p1" class="cnt over" data-cnt="p1">285 \/ 280 · limite dépassée \(\+5\)</);

  const okHtml = app.tweetCard({ id: "p2", account: "x1", text: "court", status: "draft" }, "edit");
  assert.doesNotMatch(okHtml, /aria-invalid="true"/);
  assert.doesNotMatch(okHtml, /aria-describedby="cnt-p2"/);
  assert.match(okHtml, /id="cnt-p2" class="cnt " data-cnt="p2">5 \/ 280</);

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
  assert.equal(app.srAlert.textContent, "");
  assert.equal(taEl.getAttribute("aria-invalid"), null);
  assert.equal(taEl.getAttribute("aria-describedby"), null);
  assert.equal(cntEl.textContent, "280 / 280");

  // Franchissement de la limite (281) : annonce assertive une fois
  taEl.value = "a".repeat(281);
  taEl.oninput();
  app.flushFrames();
  assert.equal(app.srAlert.textContent, "Limite dépassée : 281 sur 280 caractères");
  assert.equal(taEl.getAttribute("aria-invalid"), "true");
  assert.equal(taEl.getAttribute("aria-describedby"), "cnt-p1");
  assert.equal(cntEl.textContent, "281 / 280 · limite dépassée (+1)");
  assert.equal(cntEl.classList.contains("over"), true);

  // Frappe supplémentaire au-delà de la limite (282) : PAS de nouvelle annonce
  app.srAlert.textContent = "";
  taEl.value = "a".repeat(282);
  taEl.oninput();
  app.flushFrames();
  assert.equal(app.srAlert.textContent, "");
  assert.equal(cntEl.textContent, "282 / 280 · limite dépassée (+2)");

  // Retour sous la limite (275) : annonce polite une fois et retrait des attributs
  taEl.value = "a".repeat(275);
  taEl.oninput();
  app.flushFrames();
  assert.equal(app.srStatus.textContent, "Limite respectée : 275 sur 280 caractères");
  assert.equal(taEl.getAttribute("aria-invalid"), null);
  assert.equal(taEl.getAttribute("aria-describedby"), null);
  assert.equal(cntEl.textContent, "275 / 280");
  assert.equal(cntEl.classList.contains("over"), false);
});
