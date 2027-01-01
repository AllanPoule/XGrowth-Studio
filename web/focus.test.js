"use strict";
// node --test web/focus.test.js : focus et nom accessible dans run(), suppression de ligne, messages, étapes de l'assistant.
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
  assert.ok(during.activeElement === btn, "le bouton garde le focus pendant l'attente");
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
  assert.ok(app.document.activeElement === btn, "le bouton garde le focus après l'action");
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

// ------------------------------------------------------------------ messages, assistant et formulaires dans un petit DOM
const { spawnSync } = require("node:child_process");
const os = require("node:os");
const { loadStudio } = require("../scripts/minidom.js");
const tick = async (n = 5) => { for (let i = 0; i < n; i++) await new Promise(r => setImmediate(r)) };
const STATE = () => ({ accounts: [{ name: "acc", handle: "alice" }], posts: [], items: [], learnings: [], rules: [], log: [], calendar: [], settings: { onboarded: true } });

function toasts() {
  const app = loadStudio({ names: ["toast", "setMobileMenu"] }), d = app.document;
  d.querySelector("#root").innerHTML = '<button id="go">Agir</button><button id="mnav-more-btn">Plus</button><div id="mnav-menu" hidden></div><main id="view"></main>';
  return { ...app, d, go: d.querySelector("#go"), menu: d.querySelector("#mnav-menu"), list: () => d.querySelectorAll("#toasts .toast-msg").map(e => e.textContent), close: i => d.querySelectorAll(".toast-close")[i] };
}

test("Échap : menu mobile ouvert et message affiché, un appui ne ferme qu'une chose, le menu d'abord", () => {
  const { d, toast, setMobileMenu, menu, list } = toasts();
  toast("Première", true); toast("Seconde", true);
  setMobileMenu(true);
  assert.equal(d.press("Escape").defaultPrevented, true);
  assert.equal(menu.hidden, true);
  assert.deepEqual(list(), ["Première", "Seconde"]);
  assert.equal(d.activeElement.id, "mnav-more-btn");
  d.press("Escape");
  assert.deepEqual(list(), ["Première"]);
  d.press("Escape");
  assert.deepEqual(list(), []);
  assert.equal(d.press("Escape").defaultPrevented, false);
});

test("messages : jamais deux identiques empilés, trois erreurs au plus", () => {
  const { toast, list, d } = toasts();
  for (let i = 0; i < 3; i++) toast("Serveur injoignable", true);
  assert.deepEqual(list(), ["Serveur injoignable"]);
  toast("Enregistré"); toast("Enregistré");
  assert.deepEqual(list(), ["Enregistré", "Serveur injoignable"]);
  toast("Erreur 2", true); toast("Erreur 3", true); toast("Erreur 4", true);
  assert.deepEqual(list(), ["Enregistré", "Erreur 2", "Erreur 3", "Erreur 4"]);
  assert.equal(d.querySelectorAll("#toasts .toast.err").length, 3);
});

test("messages : ni le remplacement ni le plafond ne font perdre le focus", () => {
  const { d, go, toast, list, close } = toasts();
  go.focus();
  toast("A", true); toast("B", true); toast("C", true);
  close(0).focus();
  toast("A", true); // remplace le message qui a le focus
  assert.deepEqual(list(), ["B", "C", "A"]);
  assert.ok(d.activeElement === close(2), "focus sur le message de remplacement");
  close(0).focus();
  toast("D", true); // B, la plus ancienne, a le focus : C part
  assert.deepEqual(list(), ["B", "A", "D"]);
  assert.ok(d.activeElement === close(0), "focus sur la plus ancienne, gardée");
  d.press("Escape"); d.press("Escape"); d.press("Escape");
  assert.deepEqual(list(), []);
  assert.ok(d.activeElement === go, "focus rendu au départ");
});

test("messages : le bouton Fermer ferme et rend le focus au message suivant, puis à l'élément de départ", () => {
  const { d, go, toast, list, close } = toasts();
  go.focus();
  toast("A", true); toast("B", true);
  close(0).focus();
  d.pressEnter();
  assert.deepEqual(list(), ["B"]);
  assert.ok(d.activeElement === close(0), "focus au message suivant");
  d.pressEnter();
  assert.deepEqual(list(), []);
  assert.ok(d.activeElement === go, "focus rendu au départ");
  toast("C", true); close(0).focus(); go.remove(); d.pressEnter();
  assert.equal(d.activeElement.id, "view");
});

test("messages : une erreur est annoncée tout de suite et ne part pas seule, un succès part après 6 s", () => {
  const { d, toast, list, timers } = toasts();
  toast("Erreur", true);
  assert.equal(timers.length, 0);
  toast("Fait");
  assert.deepEqual(timers.map(t => t.ms), [6000]);
  // la zone annonce, le message ne porte plus de rôle à lui : sinon il serait lu deux fois
  const zone = sel => d.querySelector(sel).closest("[aria-live]");
  assert.deepEqual([zone(".toast.err").getAttribute("role"), zone(".toast.err").getAttribute("aria-live")], ["alert", "assertive"]);
  assert.deepEqual([zone(".toast:not(.err)").getAttribute("role"), zone(".toast:not(.err)").getAttribute("aria-live")], ["status", "polite"]);
  for (const t of d.querySelectorAll(".toast")) assert.equal(t.hasAttribute("role"), false);
  // seul le message ajouté est lu, pas toute la pile
  for (const z of d.querySelectorAll("#toasts [aria-live]")) assert.equal(z.getAttribute("aria-atomic"), "false");
  timers[0].f();
  assert.deepEqual(list(), ["Erreur"]);
});

test("messages : Échap ferme le plus récent, quelle que soit sa zone", () => {
  const { d, toast, list } = toasts();
  toast("Erreur 1", true); toast("Fait"); toast("Erreur 2", true); toast("Fini");
  assert.deepEqual(list(), ["Fait", "Fini", "Erreur 1", "Erreur 2"]);
  for (const left of [["Fait", "Erreur 1", "Erreur 2"], ["Fait", "Erreur 1"], ["Erreur 1"], []]) {
    d.press("Escape");
    assert.deepEqual(list(), left);
  }
});

test("messages : le même texte n'est jamais dans les deux zones, et le focus passe d'une zone à l'autre", () => {
  const { d, toast, list, close } = toasts();
  toast("Image refusée"); toast("Image refusée", true);
  assert.deepEqual(list(), ["Image refusée"]);
  assert.ok(d.querySelector("#toasts-assertive .toast"), "le dernier reçu reste");
  toast("Fait"); close(0).focus(); d.pressEnter();
  assert.deepEqual(list(), ["Image refusée"]);
  assert.ok(d.activeElement === close(0), "focus au message de l'autre zone");
});

// Assistant : chaque réponse du serveur attend release().
function wizardApp({ step, addOnly = false, watch = 4, fail = () => false }) {
  const waiting = [];
  const app = loadStudio({
    names: ["wizard"],
    api: url => new Promise((ok, ko) => waiting.push(() => fail(url) ? ko(new Error("panne")) : ok(url === "/api/state" ? STATE() : url === "/api/accounts" ? { name: "alice", handle: "alice" } : {}))),
  });
  app.setState({ ...STATE(), settings: { onboarded: addOnly } }, [{ id: "codex", name: "Codex", available: true }]);
  app.wizard.start(step, addOnly);
  Object.assign(app.wizard.w, { method: "dryrun", handle: "alice", validator: "Alice", watch: Array.from({ length: watch }, (_, i) => ({ kind: "user", value: "cible" + i })) });
  app.wizard.render();
  const d = app.document;
  return {
    ...app, d,
    next: () => d.querySelector('[data-act="ob-next"]'),
    title: () => d.querySelector("#obv h1"),
    release: async () => { await tick(); while (waiting.length) { waiting.shift()(); await tick() } },
    one: async () => { await tick(); waiting.shift()?.(); await tick() },
    count: url => app.calls.filter(c => c.url === url).length,
  };
}

for (const [how, hit] of [["au clavier", a => { a.next().focus(); a.d.pressEnter() }], ["à la souris", a => { a.d.click(a.next()) }]]) {
  test(`assistant, étape 5 ${how} : un compte et une série de cibles, une seule fois`, async () => {
    const a = wizardApp({ step: 5 });
    // un nouvel appui après chaque réponse, compte et cibles compris
    for (let i = 0; i < 5; i++) {
      hit(a); hit(a);
      assert.equal(a.next().getAttribute("aria-disabled"), "true", "bouton en attente jusqu'à la dernière cible");
      await a.one();
    }
    await a.release();
    assert.equal(a.count("/api/accounts"), 1);
    assert.deepEqual(a.calls.filter(c => c.url === "/api/watch").map(c => c.body.value), ["cible0", "cible1", "cible2", "cible3"]);
    assert.equal(a.count("/api/onboarding/complete"), 0);
    assert.equal(a.wizard.w.step, 6);
    assert.ok(a.d.activeElement === a.title(), "focus au titre de l'étape 6");
  });
}

test("assistant : pendant l'envoi, « Passer », « Retour » et la liste des cibles sont sans effet, puis l'étape repart après un échec", async () => {
  let down = true;
  const a = wizardApp({ step: 5, watch: 0, fail: url => down && url === "/api/accounts" });
  a.d.click(a.next());
  a.d.click(a.d.querySelector('[data-act="ob-skip"]'));
  a.d.click(a.d.querySelector('[data-act="ob-back"]'));
  a.d.querySelector("#owv").value = "tard";
  a.d.click(a.d.querySelector('[data-act="ob-watch"]'));
  assert.equal(a.wizard.w.step, 5);
  assert.equal(a.wizard.w.watch.length, 0);
  await a.release();
  assert.equal(a.count("/api/accounts"), 1);
  assert.equal(a.wizard.w.step, 5);
  down = false;
  a.d.click(a.next());
  await a.release();
  assert.equal(a.count("/api/accounts"), 2);
  assert.equal(a.wizard.w.step, 6);
});

test("assistant, étape 5 : « Retirer » pendant l'envoi ne retire rien, la liste envoyée est celle qui était affichée", async () => {
  const a = wizardApp({ step: 5, watch: 2 });
  a.d.click(a.next());
  const cross = a.d.querySelector('[data-act="ob-unwatch"][data-i="0"]');
  assert.equal(cross.tagName, "BUTTON", "un bouton : il ne change pas l'adresse");
  a.d.click(cross);
  assert.deepEqual(a.wizard.w.watch.map(t => t.value), ["cible0", "cible1"]);
  assert.equal(a.d.querySelectorAll('[data-act="ob-unwatch"]').length, 2);
  await a.release();
  assert.deepEqual(a.calls.filter(c => c.url === "/api/watch").map(c => c.body.value), ["cible0", "cible1"]);
  // hors envoi, le même bouton retire bien la cible
  const b = wizardApp({ step: 5, watch: 2 });
  b.d.click(b.d.querySelector('[data-act="ob-unwatch"][data-i="0"]'));
  assert.deepEqual(b.wizard.w.watch.map(t => t.value), ["cible1"]);
});

test("assistant, étape 4 : deux appuis n'avancent que d'une étape", async () => {
  const a = wizardApp({ step: 4 });
  a.d.click(a.next()); a.d.click(a.next());
  await a.release();
  assert.equal(a.count("/api/settings"), 1);
  assert.equal(a.wizard.w.step, 5);
});

test("assistant : le titre reçoit le focus à chaque changement d'étape, dans les deux sens", async () => {
  const a = wizardApp({ step: 0 });
  for (let step = 1; step <= 6; step++) {
    a.next().focus(); a.d.pressEnter();
    await a.release();
    assert.equal(a.wizard.w.step, step);
    assert.ok(a.d.activeElement === a.title(), `étape ${step}`);
  }
  for (let step = 5; step >= 0; step--) {
    a.d.querySelector('[data-act="ob-back"]').focus(); a.d.pressEnter();
    assert.equal(a.wizard.w.step, step);
    assert.ok(a.d.activeElement === a.title(), `retour à l'étape ${step}`);
  }
});

test("assistant : un choix dans la même étape garde le focus sur le choix", () => {
  const a = wizardApp({ step: 4 });
  a.d.querySelector('[data-act="ob-rhythm"][data-i="2"]').focus(); a.d.pressEnter();
  assert.ok(a.d.activeElement === a.d.querySelector('[data-act="ob-rhythm"][data-i="2"]'), "focus gardé sur le choix");
});

for (const [name, fields] of [["renderSetup", { code: "1", pw: "secret", pw2: "secret" }], ["renderLogin", { pw: "secret" }]]) {
  test(`${name} : un second envoi pendant l'attente n'a aucun effet`, async () => {
    let done;
    const app = loadStudio({ names: [name], api: url => url === "/api/auth/status" ? { authenticated: false } : new Promise(r => { done = r }) });
    app[name]();
    const f = app.document.querySelector("#f");
    for (const [k, v] of Object.entries(fields)) f[k] = { value: v };
    const send = () => f.onsubmit({ preventDefault() {}, target: f });
    send(); await tick(); send(); await tick();
    assert.equal(app.calls.length, 1, "ni second envoi, ni redémarrage avant la réponse");
    done({}); await tick();
    assert.deepEqual(app.calls.slice(1).map(c => c.url), ["/api/auth/status"]);
  });
}

test("focusRestore() : un bouton rendu désactivé n'est pas visé, le focus va à la vue", () => {
  const { document: d, focusSnap, focusRestore } = loadStudio({ names: ["focusSnap", "focusRestore"] });
  const root = d.querySelector("#root");
  root.innerHTML = '<main id="view"><button data-act="metrics">Relever</button></main>';
  root.querySelector("button").focus();
  const snap = focusSnap();
  root.innerHTML = '<main id="view"><button data-act="metrics" disabled>Relever</button></main>';
  focusRestore(snap, false);
  assert.equal(d.activeElement.id, "view");
});

test("render() : l'empreinte reçue de run() replace le focus quand il était retombé sur la page", () => {
  const app = loadStudio({ names: ["render"], hash: "#/settings" }), d = app.document;
  app.setState(STATE());
  app.render();
  assert.ok(d.activeElement === d.body, "sans empreinte, le focus est perdu");
  app.render({ sel: 'button[data-act="logout"]', idx: 0 });
  assert.equal(d.activeElement.dataset.act, "logout");
});

for (const [act, row, html] of [
  ["pt-del", ".ptype", r => `<div><div data-types>${r}</div><p class="ptypes-empty"></p><div><button data-act="pt-add">Ajouter</button></div></div>`],
  ["pain-del", ".pain", r => `<div data-camp="c1"><div class="pains">${r}</div><button data-act="pain-add">Ajouter</button></div>`],
]) {
  test(`${act} : le focus va à la ligne suivante, à la précédente, puis au bouton d'ajout`, async () => {
    const app = loadStudio({ names: ["typeRow", "painRow"] }), d = app.document, mk = act === "pt-del" ? app.typeRow : app.painRow;
    d.querySelector("#root").innerHTML = html([1, 2, 3].map(() => mk({})).join(""));
    const dels = d.querySelectorAll(`[data-act="${act}"]`);
    dels[0].focus(); await d.pressEnter().done;
    assert.ok(d.activeElement === dels[1], "focus à la ligne suivante");
    dels[2].focus(); await d.pressEnter().done;
    assert.ok(d.activeElement === dels[1], "focus à la ligne précédente");
    await d.pressEnter().done;
    assert.equal(d.querySelectorAll(row).length, 0);
    assert.equal(d.activeElement.dataset.act, act.replace("del", "add"));
  });
}

test("scripts/contrast.js : passe sur les couleurs du dépôt, échoue si l'anneau en attente ou la zone de dépôt faiblit", t => {
  const root = path.join(__dirname, ".."), dir = fs.mkdtempSync(path.join(os.tmpdir(), "xg-contrast-"));
  t.after(() => fs.rmSync(dir, { recursive: true, force: true }));
  const check = (file, from, to) => {
    for (const f of ["scripts/contrast.js", "web/app.js", "web/app.css", "web/brand.css"]) {
      let s = fs.readFileSync(path.join(root, f), "utf8");
      if (f === file) { assert.ok(s.includes(from), from); s = s.replace(from, to) }
      fs.mkdirSync(path.join(dir, path.dirname(f)), { recursive: true });
      fs.writeFileSync(path.join(dir, f), s);
    }
    const r = spawnSync(process.execPath, [path.join(dir, "scripts/contrast.js")], { encoding: "utf8" });
    return { status: r.status, bad: r.stdout.split("\n").filter(l => l.includes("ÉCHEC")).join("\n") };
  };
  assert.deepEqual(check(), { status: 0, bad: "" });
  const ring = check("web/app.css", ':focus-visible{opacity:.8}', ':focus-visible{opacity:.55}');
  assert.equal(ring.status, 1);
  assert.match(ring.bad, /^(clair .*focus en attente.*\n?)+$/);
  const drop = check("web/brand.css", "--control-border:#6b7f8c", "--control-border:#637784");
  assert.equal(drop.status, 1);
  assert.match(drop.bad, /^sombre .*dépôt d'image.*$/);
  const segLine = check("web/app.css", ".seg{display:inline-flex;flex-wrap:wrap;max-width:100%;gap:2px;padding:3px;border-radius:var(--r2);background:var(--bg2);border:1px solid var(--control-border)}", ".seg{display:inline-flex;flex-wrap:wrap;max-width:100%;gap:2px;padding:3px;border-radius:var(--r2);background:var(--bg2);border:1px solid var(--line)}");
  assert.equal(segLine.status, 1);
  assert.match(segLine.bad, /\.seg .*bordure de contrôle/);
  const aipillLine = check("web/brand.css", ".aipill:hover {background:var(--panel2);border-color:var(--faint)}", ".aipill:hover {background:var(--panel2);border-color:var(--line2)}");
  assert.equal(aipillLine.status, 1);
  assert.match(aipillLine.bad, /\.aipill:hover .*bordure de contrôle/);
  const pcardLine = check("web/brand.css", ".card,.tweet,.kpi,.composer,.day {", ".card,.tweet,.kpi,.pcard,.composer,.day {");
  assert.equal(pcardLine.status, 1);
  assert.match(pcardLine.bad, /\.pcard .*bordure de contrôle/);
  const postLinkNone = check("web/app.css", ".post-link{text-decoration:underline;text-underline-offset:3px}", ".post-link{text-decoration:none}");
  assert.equal(postLinkNone.status, 1);
  assert.match(postLinkNone.bad, /\.post-link .*sans soulignement/);
  const linkBtnMissing = check("web/app.css", ".link-btn{padding:0;border:0;background:none;color:var(--a2);cursor:pointer;text-decoration:underline;text-underline-offset:3px}", ".link-btn{padding:0;border:0;background:none;color:var(--a2);cursor:pointer;text-underline-offset:3px}");
  assert.equal(linkBtnMissing.status, 1);
  assert.match(linkBtnMissing.bad, /\.link-btn .*sans soulignement/);
});
