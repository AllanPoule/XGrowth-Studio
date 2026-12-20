"use strict";
// node --test web/focus.test.js : préservation du focus et du nom accessible dans run(), et relocalisation sur pt-del / pain-del.
const test = require("node:test");
const assert = require("node:assert/strict");
const fs = require("node:fs");
const path = require("node:path");
const vm = require("node:vm");

const APP_SRC = fs.readFileSync(path.join(__dirname, "app.js"), "utf8");
const CSS_SRC = fs.readFileSync(path.join(__dirname, "app.css"), "utf8");

function makeElement({ tagName = "BUTTON", attrs = {}, textContent = "", innerHTML = "", isConnected = true } = {}) {
  const map = new Map(Object.entries(attrs));
  const el = {
    tagName,
    id: attrs.id || "",
    disabled: false,
    isConnected,
    innerHTML: innerHTML || textContent,
    textContent,
    dataset: {},
    focused: 0,
    style: {},
    classList: { contains: () => false, toggle: () => {} },
    hasAttribute(k) { return map.has(k) },
    getAttribute(k) { return map.has(k) ? map.get(k) : null },
    setAttribute(k, v) { map.set(k, String(v)) },
    removeAttribute(k) { map.delete(k) },
    matches() { return false },
    focus() { el.focused++; if (el._doc) el._doc.activeElement = el },
    addEventListener() {},
    removeEventListener() {},
    append() {},
    remove() { el.isConnected = false },
    querySelector() { return null },
    querySelectorAll() { return [] },
    closest() { return null },
  };
  for (const [k, v] of map.entries()) {
    if (k.startsWith("data-")) {
      const camel = k.slice(5).replace(/-([a-z])/g, (_, c) => c.toUpperCase());
      el.dataset[camel] = v;
    }
  }
  return el;
}

function loadApp({ activeElement = null, rootElements = [] } = {}) {
  const noop = () => {};
  const listeners = new Map();
  const body = makeElement({ tagName: "BODY" });
  const root = makeElement({ tagName: "DIV", attrs: { id: "root" } });
  root.contains = el => rootElements.includes(el);
  root.querySelectorAll = sel => rootElements.filter(el => {
    if (sel.startsWith("#")) return el.id === sel.slice(1);
    const m = /^([a-z]+)/.exec(sel);
    if (m && el.tagName.toLowerCase() !== m[1]) return false;
    for (const [, attr, val] of sel.matchAll(/\[([^=\]]+)="([^"]*)"\]/g)) {
      if (el.getAttribute(attr) !== val) return false;
    }
    return true;
  });

  const document = {
    documentElement: { dataset: {}, setAttribute: noop },
    body,
    hidden: true,
    activeElement: activeElement || body,
    getElementById: id => (id === "root" ? root : null),
    querySelector: sel => (sel === "#root" ? root : makeElement({ tagName: "DIV" })),
    querySelectorAll: () => [],
    createElement: () => makeElement({ tagName: "DIV" }),
    addEventListener(type, fn) { listeners.set(type, fn) },
  };
  for (const el of rootElements) el._doc = document;

  const sandbox = {
    console,
    CSS: { escape: s => String(s).replace(/([^a-zA-Z0-9_-])/g, "\\$1") },
    URLSearchParams,
    localStorage: { length: 0, key: () => null, getItem: () => null, setItem: noop, removeItem: noop },
    document,
    location: { hash: "#/settings", search: "", pathname: "/", reload: noop },
    history: { replaceState: noop },
    matchMedia: () => ({ matches: false, addEventListener: noop }),
    MutationObserver: class { observe() {} },
    Toast: { holdTimer: noop },
    TZ: { fmt: () => "" },
    fetch: async url => {
      if (url === "/api/auth/status") return { status: 200, json: async () => ({ ok: true, data: { authenticated: false } }) };
      return { status: 200, json: async () => ({ ok: true, data: { accounts: [], posts: [], items: [], learnings: [], rules: [], log: [], calendar: [], settings: {} } }) };
    },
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
    APP_SRC + "\n;globalThis.__test = { run, actions, removeRowFocus, focusSnap, setRender(fn) { render = fn; } };",
    ctx,
    { filename: "web/app.js" },
  );

  return { ...ctx.__test, document, body, root, listeners };
}

test("run() utilise aria-disabled et aria-busy sans disabled, garde le texte et nettoie dans finally", async () => {
  const btn = makeElement({
    attrs: { "data-act": "ai-refresh" },
    textContent: "Détecter à nouveau",
    innerHTML: "<svg></svg> Détecter à nouveau",
  });
  const app = loadApp({ activeElement: btn, rootElements: [btn] });
  const renderCalls = [];
  app.setRender(snap => renderCalls.push(snap));

  let during = null;
  await app.run(btn, async () => {
    during = {
      disabled: btn.disabled,
      ariaDisabled: btn.getAttribute("aria-disabled"),
      ariaBusy: btn.getAttribute("aria-busy"),
      innerHTML: btn.innerHTML,
      activeElement: app.document.activeElement,
    };
  }, null, { noReload: true });

  assert.equal(during.disabled, false);
  assert.equal(during.ariaDisabled, "true");
  assert.equal(during.ariaBusy, "true");
  assert.equal(during.innerHTML, '<span class="spin" aria-hidden="true"></span>Détecter à nouveau');
  assert.equal(during.activeElement, btn);
  assert.equal(btn.getAttribute("aria-disabled"), null);
  assert.equal(btn.getAttribute("aria-busy"), null);
  assert.equal(btn.innerHTML, "<svg></svg> Détecter à nouveau");
  assert.equal(renderCalls.length, 0);
});

test("run() conserve aria-label sur un bouton icône seul (ob-redetect) et restaure après erreur", async () => {
  const btn = makeElement({
    attrs: { "data-act": "ob-redetect", "aria-label": "Relancer la détection de l'IA" },
    textContent: "",
    innerHTML: '<svg aria-hidden="true"></svg>',
  });
  const app = loadApp({ activeElement: btn, rootElements: [btn] });

  let duringHTML = "";
  await assert.rejects(
    () => app.run(btn, async () => {
      duringHTML = btn.innerHTML;
      assert.equal(btn.getAttribute("aria-label"), "Relancer la détection de l'IA");
      throw new Error("HTTP 500");
    }, null, { noReload: true }),
    /HTTP 500/,
  );

  assert.equal(duringHTML, '<span class="spin" aria-hidden="true"></span>');
  assert.equal(btn.getAttribute("aria-label"), "Relancer la détection de l'IA");
  assert.equal(btn.getAttribute("aria-disabled"), null);
  assert.equal(btn.getAttribute("aria-busy"), null);
  assert.equal(btn.innerHTML, '<svg aria-hidden="true"></svg>');
  assert.equal(app.document.activeElement, btn);
});

test("run() et le gestionnaire [data-act] bloquent une seconde activation tant que aria-disabled=true", async () => {
  const btn = makeElement({
    attrs: { "data-act": "ai-refresh" },
    textContent: "Détecter à nouveau",
  });
  const app = loadApp({ activeElement: btn, rootElements: [btn] });
  let fnCalls = 0;
  let resolveFirst;
  const firstDone = new Promise(r => { resolveFirst = r });

  const p1 = app.run(btn, async () => {
    fnCalls++;
    await firstDone;
  }, null, { noReload: true });

  // Second direct call to run() while loading
  await app.run(btn, async () => { fnCalls++ }, null, { noReload: true });

  // Delegated click handler while loading
  let actionCalled = false;
  app.actions["ai-refresh"] = async () => { actionCalled = true };
  let prevented = false;
  const clickHandler = app.listeners.get("click");
  await clickHandler({
    target: { closest: sel => (sel === "[data-act]" ? btn : null) },
    preventDefault() { prevented = true },
  });

  assert.equal(fnCalls, 1);
  assert.equal(actionCalled, false);
  assert.equal(prevented, true);

  resolveFirst();
  await p1;
});

test("run() transmet l'empreinte à render() si le focus reste sur le bouton, mais pas si l'utilisateur a tabbé ailleurs", async () => {
  const btn = makeElement({ attrs: { "data-act": "validate", "data-id": "p1" }, textContent: "Valider" });
  const other = makeElement({ attrs: { "data-act": "reject", "data-id": "p2" }, textContent: "Rejeter" });
  const app = loadApp({ activeElement: btn, rootElements: [btn, other] });
  const snaps = [];
  app.setRender(snap => snaps.push(snap));

  // Case 1: focus stays on btn
  await app.run(btn, async () => {}, null);
  assert.deepEqual({ ...snaps[0] }, { sel: 'button[data-act="validate"][data-id="p1"]', idx: 0 });

  // Case 2: user tabs to another button during async call
  app.document.activeElement = btn;
  await app.run(btn, async () => {
    app.document.activeElement = other;
  }, null);
  assert.equal(snaps[1], null);
});

test("removeRowFocus() déplace le focus vers la ligne suivante, précédente, puis le bouton d'ajout", () => {
  const app = loadApp();
  const makeRow = (id, delAct) => {
    const delBtn = makeElement({ attrs: { "data-act": delAct, id: "del-" + id } });
    const row = {
      id,
      nextElementSibling: null,
      previousElementSibling: null,
      removed: false,
      remove() {
        this.removed = true;
        if (this.previousElementSibling) this.previousElementSibling.nextElementSibling = this.nextElementSibling;
        if (this.nextElementSibling) this.nextElementSibling.previousElementSibling = this.previousElementSibling;
      },
      querySelector(sel) { return sel === `[data-act="${delAct}"]` ? delBtn : null },
    };
    return { row, delBtn };
  };

  const addBtn = makeElement({ attrs: { "data-act": "pt-add", id: "pt-add" } });
  const r0 = makeRow("0", "pt-del");
  const r1 = makeRow("1", "pt-del");
  const r2 = makeRow("2", "pt-del");
  r0.row.nextElementSibling = r1.row;
  r1.row.previousElementSibling = r0.row;
  r1.row.nextElementSibling = r2.row;
  r2.row.previousElementSibling = r1.row;

  // Delete first row -> focuses next row's delete button
  app.removeRowFocus(r0.row, '[data-act="pt-del"]', addBtn);
  assert.equal(r0.row.removed, true);
  assert.equal(r1.delBtn.focused, 1);

  // Delete last row -> focuses previous row's delete button
  app.removeRowFocus(r2.row, '[data-act="pt-del"]', addBtn);
  assert.equal(r2.row.removed, true);
  assert.equal(r1.delBtn.focused, 2);

  // Delete only remaining row -> focuses add button
  app.removeRowFocus(r1.row, '[data-act="pt-del"]', addBtn);
  assert.equal(r1.row.removed, true);
  assert.equal(addBtn.focused, 1);
});

test("app.css définit .btn[aria-disabled=\"true\"] avec opacity et cursor:not-allowed sans pointer-events:none", () => {
  const m = CSS_SRC.match(/\.btn\[aria-disabled="true"\]\{([^}]+)\}/);
  assert.ok(m, "règle .btn[aria-disabled=\"true\"] attendue dans web/app.css");
  assert.match(m[1], /opacity:\s*\.55/);
  assert.match(m[1], /cursor:\s*not-allowed/);
  assert.doesNotMatch(m[1], /pointer-events:\s*none/);
});
