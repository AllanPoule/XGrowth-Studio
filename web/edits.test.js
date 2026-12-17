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

test("en cas d'échec HTTP 400 hors ErrStale, le brouillon et sa version de base restent conservés", async () => {
  const app = loadApp({
    initialStorage: {
      "xg.edit.p1": JSON.stringify({ text: "brouillon en erreur", base: 2 }),
    },
    posts: [{ id: "p1", text: "texte serveur v5", version: 5 }],
    fetchHandler: async (url) => {
      if (url === "/api/state") {
        return {
          status: 200,
          json: async () => ({ ok: true, data: { posts: [{ id: "p1", text: "texte serveur v5", version: 5 }] } }),
        };
      }
      return {
        status: 400,
        json: async () => ({ ok: false, error: { code: "error", message: "erreur de validation" } }),
      };
    },
  });

  app.restoreEdits();
  await assert.rejects(() => app.pushEdit("p1"), /erreur de validation/);

  assert.equal(app.calls.length, 1);
  assert.equal(app.calls[0].body.version, 2);
  assert.equal(app.edits.p1, "brouillon en erreur");
  assert.deepEqual(JSON.parse(app.localStorage.getItem("xg.edit.p1")), { text: "brouillon en erreur", base: 2 });
});

test("après un conflit ErrStale (HTTP 400), la base est recalée sur /api/state et le second pushEdit réussit", async () => {
  let editAttempts = 0;
  let renderCalls = 0;
  const app = loadApp({
    initialStorage: {
      "xg.edit.p1": JSON.stringify({ text: "brouillon local", base: 2 }),
    },
    posts: [{ id: "p1", text: "texte initial v2", version: 2 }],
    fetchHandler: async (url, opt) => {
      if (url === "/api/posts/p1/edit") {
        editAttempts++;
        const body = JSON.parse(opt.body);
        if (editAttempts === 1) {
          assert.equal(body.version, 2);
          return {
            status: 400,
            json: async () => ({
              ok: false,
              error: { code: "error", message: "le texte a changé entre-temps : rechargez le brouillon avant d'enregistrer" },
            }),
          };
        }
        assert.equal(body.version, 5);
        return {
          status: 200,
          json: async () => ({ ok: true, data: { id: "p1", text: body.text, version: 6 } }),
        };
      }
      if (url === "/api/state") {
        return {
          status: 200,
          json: async () => ({
            ok: true,
            data: { posts: [{ id: "p1", text: "texte serveur v5", version: 5 }] },
          }),
        };
      }
      throw new Error("URL inattendue : " + url);
    },
  });

  app.setRender(() => { renderCalls++; });
  app.restoreEdits();
  renderCalls = 0;

  // 1er enregistrement : bloqué sur ErrStale, état serveur relu, base recalée à 5, texte conservé.
  await assert.rejects(
    () => app.pushEdit("p1"),
    /Le brouillon a changé sur le serveur.*enregistrez à nouveau/i,
  );

  assert.equal(app.calls.length, 2);
  assert.equal(app.calls[0].url, "/api/posts/p1/edit");
  assert.equal(app.calls[0].body.version, 2);
  assert.equal(app.calls[1].url, "/api/state");
  assert.equal(renderCalls, 1);
  assert.equal(app.edits.p1, "brouillon local");
  assert.deepEqual(JSON.parse(app.localStorage.getItem("xg.edit.p1")), { text: "brouillon local", base: 5 });

  // 2e enregistrement : envoie la nouvelle version de base (5) et réussit.
  const res = await app.pushEdit("p1");

  assert.equal(res.version, 6);
  assert.equal(app.calls.length, 3);
  assert.equal(app.calls[2].url, "/api/posts/p1/edit");
  assert.deepEqual(app.calls[2].body, { text: "brouillon local", version: 5, clear: false });
  assert.equal(app.edits.p1, undefined);
  assert.equal(app.localStorage.getItem("xg.edit.p1"), null);
});

test("une frappe survenue pendant l'aller-retour ErrStale est conservée après recalage et envoyée au second pushEdit (KIN-1176)", async () => {
  let editAttempts = 0;
  let app;
  app = loadApp({
    initialStorage: {
      "xg.edit.p1": JSON.stringify({ text: "brouillon initial", base: 2 }),
    },
    posts: [{ id: "p1", text: "texte initial v2", version: 2 }],
    fetchHandler: async (url, opt) => {
      if (url === "/api/posts/p1/edit") {
        editAttempts++;
        const body = JSON.parse(opt.body);
        if (editAttempts === 1) {
          assert.equal(body.version, 2);
          assert.equal(body.text, "brouillon initial");
          // L'utilisateur continue de taper pendant le POST /edit.
          app.edits.p1 = "brouillon initial + frappe pendant edit";
          return {
            status: 400,
            json: async () => ({
              ok: false,
              error: { code: "error", message: "le texte a changé entre-temps : rechargez le brouillon avant d'enregistrer" },
            }),
          };
        }
        assert.equal(body.version, 5);
        assert.equal(body.text, "brouillon initial + frappe pendant edit et state");
        return {
          status: 200,
          json: async () => ({ ok: true, data: { id: "p1", text: body.text, version: 6 } }),
        };
      }
      if (url === "/api/state") {
        // L'utilisateur continue de taper pendant le GET /api/state.
        app.edits.p1 = "brouillon initial + frappe pendant edit et state";
        return {
          status: 200,
          json: async () => ({
            ok: true,
            data: { posts: [{ id: "p1", text: "texte serveur v5", version: 5 }] },
          }),
        };
      }
      throw new Error("URL inattendue : " + url);
    },
  });

  app.restoreEdits();

  // 1er pushEdit : ErrStale, base recalée à 5, frappes survenues pendant l'aller-retour conservées.
  await assert.rejects(
    () => app.pushEdit("p1"),
    /Le brouillon a changé sur le serveur.*enregistrez à nouveau/i,
  );

  assert.equal(app.edits.p1, "brouillon initial + frappe pendant edit et state");
  assert.deepEqual(
    JSON.parse(app.localStorage.getItem("xg.edit.p1")),
    { text: "brouillon initial + frappe pendant edit et state", base: 5 },
  );

  // 2e pushEdit : envoie le texte le plus récent avec la nouvelle base (5).
  const res = await app.pushEdit("p1");

  assert.equal(res.version, 6);
  assert.equal(app.calls.length, 3);
  assert.equal(app.calls[2].url, "/api/posts/p1/edit");
  assert.deepEqual(app.calls[2].body, {
    text: "brouillon initial + frappe pendant edit et state",
    version: 5,
    clear: false,
  });
  assert.equal(app.edits.p1, undefined);
  assert.equal(app.localStorage.getItem("xg.edit.p1"), null);
});
