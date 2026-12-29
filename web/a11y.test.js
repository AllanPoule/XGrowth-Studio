"use strict";
// node --test web/a11y.test.js : vérifie les icônes SVG décoratives, ring(), sparkline(),
// le graphique en barres et les en-têtes de vPublished, et metricGlyph() (WCAG 2.2 SC 1.1.1 & 1.3.1).
const { test } = require("node:test");
const assert = require("node:assert/strict");
const fs = require("node:fs");
const path = require("node:path");
const vm = require("node:vm");
const { loadStudio, matches } = require("../scripts/minidom.js");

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

test("toutes les 28 icônes SVG de I et icon() portent aria-hidden=\"true\" et focusable=\"false\"", () => {
  const app = loadApp();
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

test("sparkline() : une mesure absente n'entre pas dans la courbe, un vrai zéro y entre", () => {
  const app = loadApp();
  const p = (d, metrics) => ({ publishedAt: `2026-01-0${d}T10:00:00Z`, metrics });
  const html = app.sparkline([p(1, { views: 500 }), p(2, { views: 800 }), p(3, { views: 1200 }), p(4, { views: 0 }), p(5, undefined)]);
  assert.match(html, /sur 3 posts : minimum 500, maximum 1[\s\u00a0\u202f]200, dernier 1[\s\u00a0\u202f]200, en hausse/);
  assert.equal(html.match(/points="([^"]*)"/)[1].split(" ").length, 3);
  // le contrôle « moins de 2 points » porte sur les seules mesures connues
  assert.equal(app.sparkline([p(1, { views: 500 }), p(2, { views: 0 })]), "");
  assert.match(app.sparkline([p(1, { views: 500 }), p(2, { views: 0, viewsKnown: true })]), /sur 2 posts : minimum 0, .*dernier 0, en baisse/);
});

test("sparkline() : le sens annoncé est celui du dernier post face au précédent, pas une tendance", () => {
  const app = loadApp();
  const html = app.sparkline([1000, 900, 100, 120].map((views, i) => ({ publishedAt: `2026-01-0${i + 1}T10:00:00Z`, metrics: { views } })));
  const label = html.match(/aria-label="([^"]*)"/)[1];
  assert.match(label, /dernier 120, en hausse par rapport au précédent$/);
  assert.doesNotMatch(label, /tendance/);
});

test("tweetCard() : vues inconnues = indisponible, vrai zéro = 0", () => {
  const app = loadApp();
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

function renderShell({ ai = { provider: "claude-code" }, providers = [{ id: "claude-code", name: "Claude Code", kind: "cli", available: true }] } = {}) {
  const app = loadStudio({ hash: "#/home", names: ["render"] });
  app.setState({
    accounts: [{ name: "acc", handle: "alice" }],
    posts: [], items: [], learnings: [], rules: [], log: [], calendar: [],
    settings: { onboarded: true },
    ai,
  }, providers);
  app.render();
  return app;
}

test("menu mobile : le bouton Déconnexion expose son texte visible sans aria-label discordant, le bureau garde son aria-label", () => {
  const { document: d } = renderShell();
  const mobileLogout = d.querySelector('#mnav-menu .danger[data-act="logout"]');
  assert.ok(mobileLogout, "bouton Déconnexion attendu dans #mnav-menu");
  assert.equal(mobileLogout.getAttribute("aria-label"), null);
  assert.equal(mobileLogout.textContent.trim(), "Déconnexion");

  const desktopLogout = d.querySelector('.sidefoot [data-act="logout"]');
  assert.ok(desktopLogout, "bouton Déconnexion icône seule attendu dans .sidefoot");
  assert.equal(desktopLogout.getAttribute("aria-label"), "Se déconnecter");
  assert.equal(desktopLogout.textContent.trim(), "");
});

test("menu mobile : #mnav-menu est un unique repère <nav> sans repère imbriqué", () => {
  const { document: d } = renderShell();
  const panel = d.querySelector("#mnav-menu");
  assert.ok(panel, "#mnav-menu attendu");
  assert.equal(panel.tagName, "NAV");
  assert.equal(panel.getAttribute("aria-label"), "Autres sections");
  assert.equal(panel.getAttribute("role"), null);

  const links = panel.querySelector(".mnav-links");
  assert.ok(links, ".mnav-links attendu dans #mnav-menu");
  assert.equal(links.tagName, "DIV");
  assert.equal(links.getAttribute("aria-label"), null);
  assert.equal(panel.querySelectorAll('nav, [role="region"]').length, 0);
  assert.ok(panel.querySelector(".mnav-foot"), ".mnav-foot reste dans le repère #mnav-menu");
});

test("repères de structure : .skip dans <nav>, .mtop et .ob-top en <header>", () => {
  const { document: d } = renderShell();
  const skip = d.querySelector("a.skip[data-skip]");
  assert.ok(skip, "lien d'évitement attendu");
  assert.equal(skip.parentElement.tagName, "NAV");
  assert.equal(skip.parentElement.getAttribute("aria-label"), "Accès rapide");
  assert.equal(skip.closest(".app"), null, ".skip reste hors de la grille .app");
  assert.equal(skip.closest(".side"), null, ".skip reste hors de .side");
  assert.equal(skip.closest(".mtop"), null, ".skip reste hors de .mtop");
  d.click(skip);
  assert.equal(d.activeElement.id, "view");

  const mtop = d.querySelector(".mtop");
  assert.ok(mtop, ".mtop attendu");
  assert.equal(mtop.tagName, "HEADER");
  assert.equal(mtop.closest("main, aside, nav"), null, ".mtop expose un repère banner");

  const wiz = loadStudio({ names: ["wizard"] });
  wiz.setState({ accounts: [], posts: [], items: [], learnings: [], rules: [], log: [], calendar: [], settings: { onboarded: false } }, []);
  wiz.wizard.start(0);
  const obTop = wiz.document.querySelector(".ob-top");
  assert.ok(obTop, ".ob-top attendu dans l'assistant");
  assert.equal(obTop.tagName, "HEADER");
  assert.equal(obTop.closest("main, aside, nav"), null, ".ob-top expose un repère banner");
  assert.equal(obTop.nextElementSibling?.tagName, "MAIN");
});

test("en-tête mobile : le bouton IA a type=\"button\" et un aria-label commençant par le nom visible", () => {
  const configured = renderShell({
    ai: { provider: "claude-code" },
    providers: [{ id: "claude-code", name: "Claude Code", kind: "cli", available: true }],
  });
  const btn = configured.document.querySelector('.mtop button[data-go="settings"]');
  assert.ok(btn, "bouton IA mobile attendu");
  assert.equal(btn.getAttribute("type"), "button");
  assert.equal(btn.textContent, "Claude Code");
  assert.equal(btn.getAttribute("aria-label"), "Claude Code : réglages IA (Installé)");
  assert.ok(btn.getAttribute("aria-label").startsWith(btn.textContent));

  const missing = renderShell({ ai: {}, providers: [] });
  const btnMissing = missing.document.querySelector('.mtop button[data-go="settings"]');
  assert.equal(btnMissing.getAttribute("type"), "button");
  assert.equal(btnMissing.textContent, "");
  assert.equal(btnMissing.getAttribute("aria-label"), "Réglages IA (État inconnu)");
  assert.ok(btnMissing.getAttribute("aria-label").startsWith(btnMissing.textContent));
});
