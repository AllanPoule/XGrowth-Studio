"use strict";
// node --test web/edits.test.js : conservation et envoi de la version de base par brouillon (KIN-1163).
const test = require("node:test");
const assert = require("node:assert/strict");
const fs = require("node:fs");
const path = require("node:path");
const vm = require("node:vm");

const APP_SRC = fs.readFileSync(path.join(__dirname, "app.js"), "utf8");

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

function loadApp({ initialStorage = {}, posts = [], fetchHandler } = {}) {
  const localStorage = makeStorage(initialStorage);
  const calls = [];
  const noop = () => {};
  const stubEl = () => ({
    innerHTML: "",
    textContent: "",
    className: "",
    dataset: {},
    style: {},
    addEventListener: noop,
    removeEventListener: noop,
    setAttribute: noop,
    append: noop,
    remove: noop,
    querySelector: () => stubEl(),
    querySelectorAll: () => [],
    closest: () => null,
  });

  const document = {
    documentElement: { dataset: {}, setAttribute: noop },
    body: stubEl(),
    hidden: true,
    activeElement: null,
    getElementById: () => null,
    querySelector: () => stubEl(),
    querySelectorAll: () => [],
    createElement: () => stubEl(),
    addEventListener: noop,
  };

  const defaultFetch = async (url, opt = {}) => {
    if (url === "/api/auth/status") {
      return { status: 200, json: async () => ({ ok: true, data: { authenticated: false } }) };
    }
    calls.push({ url, method: opt.method || "GET", body: opt.body ? JSON.parse(opt.body) : undefined });
    if (fetchHandler) return fetchHandler(url, opt);
    return { status: 200, json: async () => ({ ok: true, data: { id: "p1" } }) };
  };

  const sandbox = {
    console,
    URLSearchParams,
    localStorage,
    document,
    location: { hash: "", search: "", pathname: "/", reload: noop },
    history: { replaceState: noop },
    matchMedia: () => ({ matches: false, addEventListener: noop }),
    MutationObserver: class { observe() {} },
    Toast: { holdTimer: noop },
    TZ: { fmt: () => "" },
    fetch: defaultFetch,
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
    APP_SRC + "\n;globalThis.__test = { edits, restoreEdits, pushEdit, setState(s) { S = s; editsRestored = false; }, setRender(fn) { render = fn; } };",
    ctx,
    { filename: "web/app.js" },
  );

  ctx.__test.setRender(noop);
  ctx.__test.setState({ posts });
  return { ...ctx.__test, localStorage, calls };
}

test("restoreEdits conserve la version de base et pushEdit l'envoie même si p.version a avancé", async () => {
  const app = loadApp({
    initialStorage: {
      "xg.edit.p1": JSON.stringify({ text: "brouillon local", base: 2 }),
    },
    posts: [{ id: "p1", text: "texte serveur v5", version: 5 }],
  });

  app.restoreEdits();

  assert.equal(app.edits.p1, "brouillon local");
  assert.deepEqual(JSON.parse(app.localStorage.getItem("xg.edit.p1")), { text: "brouillon local", base: 2 });

  await app.pushEdit("p1");

  assert.equal(app.calls.length, 1);
  assert.equal(app.calls[0].url, "/api/posts/p1/edit");
  assert.deepEqual(app.calls[0].body, { text: "brouillon local", version: 2, clear: false });
  assert.equal(app.localStorage.getItem("xg.edit.p1"), null);
});

test("une saisie supplémentaire après restoreEdits conserve la version de base restaurée", async () => {
  const app = loadApp({
    initialStorage: {
      "xg.edit.p1": JSON.stringify({ text: "brouillon restauré", base: 2 }),
    },
    posts: [{ id: "p1", text: "texte serveur v5", version: 5 }],
  });

  app.restoreEdits();
  app.edits.p1 = "brouillon restauré et complété";

  assert.deepEqual(JSON.parse(app.localStorage.getItem("xg.edit.p1")), { text: "brouillon restauré et complété", base: 2 });

  await app.pushEdit("p1");

  assert.equal(app.calls.length, 1);
  assert.equal(app.calls[0].body.version, 2);
  assert.equal(app.calls[0].body.text, "brouillon restauré et complété");
});

test("une version de base à 0 est conservée et envoyée telle quelle", async () => {
  const app = loadApp({
    initialStorage: {
      "xg.edit.p1": JSON.stringify({ text: "brouillon v0", base: 0 }),
    },
    posts: [{ id: "p1", text: "texte serveur v3", version: 3 }],
  });

  app.restoreEdits();
  await app.pushEdit("p1");

  assert.equal(app.calls.length, 1);
  assert.equal(app.calls[0].body.version, 0);
});

test("une édition en session conserve la version initiale même si S.posts avance avant pushEdit", async () => {
  const posts = [{ id: "p1", text: "original", version: 4 }];
  const app = loadApp({ posts });

  app.edits.p1 = "modif en cours";
  posts[0].version = 7;

  await app.pushEdit("p1");

  assert.equal(app.calls.length, 1);
  assert.equal(app.calls[0].body.version, 4);

  // Après succès, une nouvelle édition repart de la version courante (7).
  app.edits.p1 = "nouvelle modif";
  await app.pushEdit("p1");

  assert.equal(app.calls.length, 2);
  assert.equal(app.calls[1].body.version, 7);
});

test("en cas d'échec (ex. conflit 409), le brouillon et sa version de base restent conservés", async () => {
  const app = loadApp({
    initialStorage: {
      "xg.edit.p1": JSON.stringify({ text: "brouillon en conflit", base: 2 }),
    },
    posts: [{ id: "p1", text: "texte serveur v5", version: 5 }],
    fetchHandler: async () => ({
      status: 409,
      json: async () => ({ ok: false, error: { message: "conflit de version" } }),
    }),
  });

  app.restoreEdits();
  await assert.rejects(() => app.pushEdit("p1"), /conflit de version/);

  assert.equal(app.calls[0].body.version, 2);
  assert.equal(app.edits.p1, "brouillon en conflit");
  assert.deepEqual(JSON.parse(app.localStorage.getItem("xg.edit.p1")), { text: "brouillon en conflit", base: 2 });
});
