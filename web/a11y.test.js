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

test("Veille : les contrôles segmentés .seg passent à la ligne et restent bornés à 100 % (WCAG 1.4.10)", () => {
  const app = loadStudio({ hash: "#/watch", names: ["vWatch"], api: () => ({}) });
  app.setState({ accounts: [{ name: "acc", handle: "alice", watch: [] }], posts: [], items: [], learnings: [], rules: [], log: [], calendar: [], settings: {} });
  const root = app.document.querySelector("#root");
  root.innerHTML = '<div id="view"></div>';
  app.vWatch(root.querySelector("#view"));
  const segs = root.querySelectorAll(".seg");
  assert.ok(segs.length >= 2, "la vue Veille rend le sélecteur de type et la barre de filtres");
  const filterSeg = segs.find(el => el.getAttribute("aria-label") === "Filtrer la veille");
  assert.ok(filterSeg, "barre de filtres de la veille présente");
  assert.equal(filterSeg.querySelectorAll("button").length, 5, "les 5 boutons de filtre sont présents");
  for (const seg of segs) {
    assert.equal(computed(seg, "flex-wrap"), "wrap");
    assert.equal(computed(seg, "max-width"), "100%");
    for (const btn of seg.querySelectorAll("button")) {
      assert.equal(computed(btn, "max-width"), "100%");
    }
  }
});

test("brand.css n'injecte pas le libellé anglais non marqué WORKSPACE via .nav:before (WCAG 3.1.2)", () => {
  const brand = fs.readFileSync(path.join(__dirname, "brand.css"), "utf8");
  assert.doesNotMatch(brand, /content\s*:\s*["']WORKSPACE["']/i);
  assert.match(brand, /\.nav:before\s*\{[^}]*content\s*:\s*["']ESPACE["']/);
});

test("itemCard() affiche le badge français « Nouveau » sans texte anglais non marqué (WCAG 3.1.2)", () => {
  const app = loadStudio({ hash: "#/watch", names: ["render"] });
  app.setState({
    accounts: [{ name: "acc", handle: "alice" }],
    posts: [],
    items: [{
      id: "i-new",
      account: "acc",
      source: "watch:user:bob",
      author: "bob",
      text: "Nouveau sujet",
      likes: 10,
      views: 200,
      fetchedAt: "2026-06-02T10:00:00Z",
      status: "pending",
    }],
    settings: { watchSeenAt: "2026-06-01T10:00:00Z" },
  });
  app.render();
  const badges = app.document.querySelectorAll(".icard .pill.new");
  assert.equal(badges.length, 1);
  assert.equal(badges[0].textContent, "Nouveau");
  assert.doesNotMatch(badges[0].textContent, /^New$/);
});

test("vHome() n'imbrique aucun <a> dans les cartes de brouillons et conserve le glisser-déposer (WCAG 4.1.2)", () => {
  const app = loadStudio({ hash: "#/home", names: ["render"] });
  app.setState({
    accounts: [
      { name: "acc-x", handle: "alice", displayName: "Alice" },
      { name: "acc-li", handle: "alice-li", displayName: "Alice LI", platform: "linkedin" },
    ],
    posts: [
      {
        id: "d-url",
        account: "acc-x",
        status: "draft",
        text: "Brouillon avec lien externe X",
        createdAt: "2026-06-01T10:00:00Z",
        tweetId: "1234567890",
      },
      {
        id: "d-li",
        account: "acc-li",
        status: "draft",
        text: "Brouillon avec lien LinkedIn",
        createdAt: "2026-06-01T11:00:00Z",
        postUrn: "https://www.linkedin.com/feed/update/urn:li:activity:999/",
      },
      {
        id: "d-plain",
        account: "acc-x",
        status: "draft",
        text: "Brouillon sans lien externe",
        createdAt: "2026-06-01T12:00:00Z",
      },
    ],
    items: [],
    learnings: [],
    rules: [],
    log: [],
    calendar: [],
    settings: {},
  });
  app.render();
  const doc = app.document;
  assert.equal(doc.querySelectorAll("a a").length, 0, "aucun lien <a> ne doit être imbriqué dans un autre <a>");
  assert.equal(doc.querySelectorAll("a.a-block").length, 0, "l'ancien conteneur a.a-block ne doit plus exister");

  const wrappers = doc.querySelectorAll('div.draft-drag[draggable="true"][data-drag="draft"]');
  assert.equal(wrappers.length, 3, "chaque brouillon reste glissable dans un div.draft-drag");
  assert.deepEqual(wrappers.map(w => w.getAttribute("data-id")).sort(), ["d-li", "d-plain", "d-url"]);

  for (const w of wrappers) {
    const queueLinks = w.querySelectorAll('.tw-actions a[href="#/queue"]');
    assert.equal(queueLinks.length, 1, "chaque carte expose un lien dédié vers #/queue");
    assert.equal(queueLinks[0].textContent.trim(), "Ouvrir dans la file");
  }

  const extLinks = doc.querySelectorAll('div.draft-drag .tw-meta a[target="_blank"]');
  assert.equal(extLinks.length, 2, "les liens externes Voir sur X et Voir sur LinkedIn restent présents comme frères");
});

test("accueil : le focus reste sur « Ouvrir dans la file » du même brouillon quand un autre brouillon arrive", () => {
  const app = loadStudio({ hash: "#/home", names: ["render"] });
  const draft = (id, h) => ({ id, account: "acc", status: "draft", text: "Brouillon " + id, createdAt: `2026-06-01T${h}:00:00Z` });
  const show = posts => { app.setState({ accounts: [{ name: "acc", handle: "alice" }], posts, items: [], learnings: [], rules: [], log: [], calendar: [], settings: {} }); app.render(); };
  const link = id => app.document.querySelector(`.tweet[data-id="${id}"] a[href="#/queue"]`);
  show([draft("a", 10), draft("b", 11)]);
  link("a").focus();
  show([draft("a", 10), draft("b", 11), draft("c", 12)]);
  assert.ok(link("c"), "le nouveau brouillon est affiché");
  assert.ok(app.document.activeElement === link("a"), "le focus reste sur le brouillon a");
});

test("tweetCard() : « Ouvrir dans la file » n'existe que sur les cartes de l'accueil", () => {
  const app = loadStudio({ names: ["tweetCard"] });
  app.setState({ accounts: [{ name: "acc", handle: "alice" }], posts: [], items: [], settings: {} });
  const p = { id: "p1", account: "acc", status: "draft", text: "Bonjour", createdAt: "2026-06-01T10:00:00Z" };
  assert.match(app.tweetCard(p, "home"), /Ouvrir dans la file/);
  for (const mode of ["view", "edit", "hand", "planned"]) assert.doesNotMatch(app.tweetCard(p, mode), /Ouvrir dans la file/, mode);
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
  assert.equal(mobileLogout.getAttribute("title"), null, "pas de second nom à côté du texte visible");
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
  assert.ok(skip.closest(".app") === null, ".skip reste hors de la grille .app");
  assert.ok(skip.closest(".side") === null, ".skip reste hors de .side");
  assert.ok(skip.closest(".mtop") === null, ".skip reste hors de .mtop");
  d.click(skip);
  assert.equal(d.activeElement.id, "view");

  const mtop = d.querySelector(".mtop");
  assert.ok(mtop, ".mtop attendu");
  assert.equal(mtop.tagName, "HEADER");
  assert.ok(mtop.closest("main, aside, nav") === null, ".mtop expose un repère banner");

  const wiz = loadStudio({ names: ["wizard"] });
  wiz.setState({ accounts: [], posts: [], items: [], learnings: [], rules: [], log: [], calendar: [], settings: { onboarded: false } }, []);
  wiz.wizard.start(0);
  const obTop = wiz.document.querySelector(".ob-top");
  assert.ok(obTop, ".ob-top attendu dans l'assistant");
  assert.equal(obTop.tagName, "HEADER");
  assert.ok(obTop.closest("main, aside, nav") === null, ".ob-top expose un repère banner");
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

test("en-tête mobile : le bouton IA garde le focus quand l'état de l'IA, donc son nom, change", () => {
  const cli = available => [{ id: "claude-code", name: "Claude Code", kind: "cli", available }];
  const state = { accounts: [{ name: "acc", handle: "alice" }], posts: [], items: [], learnings: [], rules: [], log: [], calendar: [], settings: { onboarded: true }, ai: { provider: "claude-code" } };
  const app = renderShell(), btn = () => app.document.querySelector('.mtop button[data-go="settings"]');
  btn().focus();
  app.setState(state, cli(false));
  app.render();
  assert.match(btn().getAttribute("aria-label"), /Non installé/, "le nom a changé");
  assert.ok(app.document.activeElement === btn(), "le focus reste sur le bouton IA");
});

test("en-tête mobile : un nom de fournisseur piégé est échappé dans le nom du bouton IA", () => {
  const name = 'X" onfocus="alert(1)"><img src=x>';
  const { document: d } = renderShell({ providers: [{ id: "claude-code", name, kind: "cli", available: true }] });
  const btn = d.querySelector('.mtop button[data-go="settings"]');
  assert.equal(btn.getAttribute("aria-label"), name + " : réglages IA (Installé)");
  assert.equal(btn.hasAttribute("onfocus"), false);
  assert.equal(d.querySelectorAll('.mtop img[src="x"]').length, 0);
});

test("vCalendar() pose aria-current=\"date\" et « Aujourd'hui » sur aujourd'hui, et « Publié » sur .ev.pub", () => {
  const isoToday = "2026-06-03T12:00:00Z"; // un mercredi ; l'heure est figée
  const app = loadStudio({ hash: "#/calendar", names: ["vCalendar", "clock: Date"] });
  app.clock.now = () => Date.parse(isoToday);
  app.setState({
    accounts: [{ name: "acc", handle: "alice", timezone: "UTC" }],
    posts: [
      { id: "p-pub", account: "acc", status: "published", text: "Post déjà publié", publishedAt: isoToday },
      { id: "p-sch", account: "acc", status: "scheduled", text: "Post planifié", scheduledAt: isoToday },
    ],
    items: [],
    learnings: [],
    rules: [],
    log: [],
    calendar: [],
    settings: {},
  });
  const root = app.document.querySelector("#root");
  root.innerHTML = '<div id="view"></div>';
  app.vCalendar(root.querySelector("#view"));

  const todayCells = root.querySelectorAll(".day.today");
  assert.equal(todayCells.length, 1);
  assert.equal(todayCells[0].getAttribute("aria-current"), "date");
  const todayBadge = todayCells[0].querySelector(".day-today");
  assert.ok(todayBadge, "badge Aujourd'hui attendu sur .day.today");
  assert.ok(todayBadge.classList.contains("pill"), "le badge réutilise .pill");
  assert.equal(todayBadge.textContent.trim(), "Aujourd'hui");

  const otherDays = root.querySelectorAll(".day").filter(d => !d.classList.contains("today"));
  assert.equal(otherDays.length, 6);
  for (const d of otherDays) {
    assert.equal(d.getAttribute("aria-current"), null);
    assert.ok(d.querySelector(".day-today") === null, "« Aujourd'hui » n'est écrit que sur le jour même");
  }

  const pubEv = root.querySelector(".ev.pub");
  assert.ok(pubEv, "événement publié attendu");
  const pubBadge = pubEv.querySelector(".ev-pub");
  assert.ok(pubBadge, "badge Publié attendu sur .ev.pub");
  assert.ok(pubBadge.classList.contains("pill"), "le badge Publié réutilise .pill");
  assert.equal(pubBadge.textContent.trim(), "Publié");
  assert.match(computed(pubEv, "border-left"), /dashed/);

  const schedEv = root.querySelectorAll(".ev").find(e => !e.classList.contains("pub"));
  assert.ok(schedEv, "événement planifié attendu");
  assert.ok(schedEv.querySelector(".ev-pub") === null, "« Publié » n'est écrit que sur un post publié");
});

test("historyHTML() et .tw-why ins/del conservent soulignement, barré, légende et contraste --ink", () => {
  const app = loadStudio({ names: ["historyHTML"] });
  const root = app.document.querySelector("#root");
  root.innerHTML = app.historyHTML({
    id: "d1",
    text: "Bonjour nouveau monde",
    history: [{ at: "2026-01-01T10:00:00Z", text: "Bonjour ancien monde", feedback: "plus direct" }],
  });

  const ins = root.querySelector(".tw-why ins");
  const del = root.querySelector(".tw-why del");
  assert.ok(ins, "<ins> attendu dans .tw-why");
  assert.ok(del, "<del> attendu dans .tw-why");
  assert.match(root.innerHTML, /\(<del>retiré<\/del> \/ <ins>ajouté<\/ins> par rapport au texte actuel\)/);

  assert.equal(computed(ins, "text-decoration"), "underline");
  assert.equal(computed(ins, "color"), "var(--ink)");
  assert.equal(computed(ins, "background"), "var(--okbg)");
  assert.equal(computed(del, "text-decoration"), "line-through");
  assert.equal(computed(del, "color"), "var(--ink)");
  assert.equal(computed(del, "background"), "var(--badbg)");
});

test("les liens inline sont soulignés par défaut tandis que .btn, .nav a, .skip et le lien d'un post du tableau Historique restent sans soulignement", () => {
  const app = loadStudio({ names: ["authShell"] });
  app.authShell("Connexion", "<p>Test</p>");
  const root = app.document.querySelector("#root");
  const footerLink = root.querySelector("p.faint a");
  assert.ok(footerLink, "lien de pied de page auth attendu");
  assert.equal(computed(footerLink, "text-decoration"), "underline");

  root.innerHTML = `
    <a class="btn primary" href="#/compose">Créer</a>
    <nav class="nav"><a href="#/home">Accueil</a></nav>
    <table><tr><td><a class="post-link" href="https://example.com">Un post</a></td></tr></table>
    <a class="skip" href="#/home">Aller au contenu</a>
    <p class="hint"><a href="https://example.com">Aide</a></p>
  `;
  assert.equal(computed(root.querySelector("a.btn"), "text-decoration"), "none");
  assert.equal(computed(root.querySelector(".nav a"), "text-decoration"), "none");
  assert.equal(computed(root.querySelector("a.post-link"), "text-decoration"), "none");
  assert.equal(computed(root.querySelector("a.skip"), "text-decoration"), "none");
  assert.equal(computed(root.querySelector(".hint a"), "text-decoration"), "underline");
});

test("sous 900 px, l'onglet actif de .mnav affiche une barre haute, un texte gras en --ink et .mnav a reste sans soulignement", () => {
  for (const file of ["app.css", "brand.css"]) {
    const css = fs.readFileSync(path.join(__dirname, file), "utf8").replace(/\/\*[\s\S]*?\*\//g, "");
    const narrow = (css.match(/@media \(max-width:900px\)\s*\{(?:[^{}]*\{[^{}]*\})*[^{}]*\}/g) || []).join("");
    assert.match(narrow, /\.mnav a\.on,\s*\.mnav \.mnav-more\.on\s*\{[^}]*color:\s*var\(--ink\)[^}]*font-weight:\s*700/, `${file} : .mnav a.on doit poser --ink et font-weight:700`);
    assert.match(narrow, /\.mnav a\.on::before,\s*\.mnav \.mnav-more\.on::before\s*\{[^}]*height:\s*3px[^}]*background:\s*var\(--a1\)/, `${file} : .mnav a.on::before doit poser la barre d'accent 3px`);
  }
  const appCss = fs.readFileSync(path.join(__dirname, "app.css"), "utf8");
  assert.match(appCss, /\.mnav a,\.mnav \.mnav-more\{[^}]*text-decoration:none/);
  // menu « Plus » : liens sans soulignement ; barre du bas : icône de l'onglet actif à la couleur d'accent
  assert.match(appCss, /\.mnav-links a\{[^}]*text-decoration:none/);
  for (const file of ["app.css", "brand.css"]) assert.match(fs.readFileSync(path.join(__dirname, file), "utf8"), /\.mnav a\.on svg,\s*\.mnav \.mnav-more\.on svg\s*\{\s*color:\s*var\(--a1\)/, file);
});

test("Performances, tableau Historique : le lien d'un post n'est souligné qu'au survol et au focus", async () => {
  const app = loadApp(() => ({ totals: { posts: 1, measured: 0 }, note: "", compare: { kind: [], length: [], media: [], origin: [] }, followers: [], posts: [{ id: "p1", text: "Un post", publishedAt: "2026-01-02T10:00:00Z" }] }));
  app.setState({ accounts: [{ name: "acc", handle: "alice" }], posts: [{ id: "p1", account: "acc", text: "Un post", tweetId: "1" }], settings: {} });
  app.vPublished({ innerHTML: "" });
  await new Promise(r => setImmediate(r));
  assert.match(app.getEl("#statbody").innerHTML, /<td><a class="post-link" href="https:\/\/x\.com\/alice\/status\/1"[^>]*>Un post<\/a><\/td>/);
  assert.match(fs.readFileSync(path.join(__dirname, "app.css"), "utf8"), /\.post-link:hover,\.post-link:focus-visible\{text-decoration:underline\}/);
});

// Helper pour monter Veille ou Reddit dans le faux DOM avec simulation de hauteur (.ic-text et .ic-why span).
function openCards(route, items) {
  const server = {
    accounts: [{ name: "acc", handle: "alice", sources: { reddit: { subs: ["golang"] } } }],
    posts: [], items, learnings: [], rules: [], log: [], calendar: [], settings: {},
  };
  let perLine = 30;
  const app = loadStudio({
    hash: "#/" + route,
    names: ["render", "store", "poll"],
    api: async url => {
      if (url === "/api/state") return structuredClone(server);
      if (url === "/api/watch/seen") return { watchSeenAt: "2026-01-01T00:00:00Z" };
      if (url === "/api/reddit") return { accounts: [] };
      return {};
    },
  });
  app.setState(structuredClone(server), []);
  const d = app.document;
  d.hidden = false;
  d.layout = el => {
    const isText = el.classList.contains("ic-text");
    const isWhySpan = el.tagName === "SPAN" && el.parentElement?.classList.contains("ic-why");
    if (!isText && !isWhySpan) return null;
    const scrollHeight = 20 * Math.ceil((el.textContent || "").length / perLine);
    const expanded = el.closest(".icard")?.classList.contains("expanded");
    const clamp = isText ? 180 : 80; // 9 lignes × 20px, 4 lignes × 20px
    return { scrollHeight, clientHeight: expanded ? scrollHeight : Math.min(clamp, scrollHeight) };
  };
  app.render();
  const $ = s => d.querySelector(s), $$ = s => d.querySelectorAll(s);
  const more = id => $(`[data-act="ic-toggle"][data-id="${id}"]`);
  const isOpen = id => more(id).closest(".icard").classList.contains("expanded");
  const resize = () => { for (const { t, f } of app.windowListeners) if (t === "resize") f() };
  const press = async b => { b.focus(); await d.pressEnter()?.done };
  const writes = () => app.calls.filter(c => c.body && c.url !== "/api/watch/seen");
  return { ...app, d, $, $$, server: () => server, more, isOpen, resize, press, writes, setPerLine: n => { perLine = n } };
}

test("brand.css : .ic-text et .ic-why span se déplient sous .icard.expanded et .ic-toggle[hidden] est masqué (WCAG 1.4.4 / 1.4.12)", () => {
  const brand = fs.readFileSync(path.join(__dirname, "brand.css"), "utf8");
  assert.match(brand, /\.ic-text\s*\{[^}]*-webkit-line-clamp:\s*9[^}]*overflow:\s*hidden/);
  assert.match(brand, /\.ic-why span\s*\{[^}]*-webkit-line-clamp:\s*4[^}]*overflow:\s*hidden/);
  assert.match(brand, /\.icard\.expanded \.ic-text,\s*\.icard\.expanded \.ic-why span\s*\{[^}]*display:\s*block[^}]*-webkit-line-clamp:\s*unset[^}]*overflow:\s*visible/);
  assert.match(brand, /\.icard \.btn\.ic-toggle\s*\{[^}]*min-height:\s*28px[^}]*white-space:\s*normal/);
  assert.match(brand, /\.icard \.btn\.ic-toggle:focus-visible\s*\{[^}]*outline:/);
  assert.match(brand, /\.icard \.btn\.ic-toggle\[hidden\]\s*\{\s*display:\s*none\s*\}/);

  const app = loadStudio({ names: ["itemCard"] });
  app.setState({ accounts: [{ name: "acc", handle: "alice" }], posts: [], items: [], settings: {} });
  const root = app.document.querySelector("#root");
  root.innerHTML = app.itemCard({
    id: "css1", account: "acc", source: "watch:user:bob", author: "bob",
    text: "Texte", reason: "Note IA", fetchedAt: "2026-06-01T10:00:00Z", status: "pending",
  });
  const card = root.querySelector(".icard");
  const textEl = card.querySelector(".ic-text");
  const whySpan = card.querySelector(".ic-why span");
  const btn = card.querySelector(".ic-toggle");
  assert.equal(computed(textEl, "overflow"), "hidden");
  assert.equal(computed(whySpan, "overflow"), "hidden");
  assert.equal(computed(btn, "display"), "none", "caché par défaut via [hidden]");
  btn.hidden = false;
  assert.equal(computed(btn, "min-height"), "28px");
  card.classList.add("expanded");
  assert.equal(computed(textEl, "display"), "block");
  assert.equal(computed(textEl, "-webkit-line-clamp"), "unset");
  assert.equal(computed(textEl, "overflow"), "visible");
  assert.equal(computed(whySpan, "display"), "block");
  assert.equal(computed(whySpan, "-webkit-line-clamp"), "unset");
  assert.equal(computed(whySpan, "overflow"), "visible");
});

test("Veille : « Lire la suite » n'apparaît que si .ic-text ou .ic-why span déborde, et suit le redimensionnement sans perdre le focus", () => {
  const longText = "Post très long qui dépasse largement neuf lignes. ".repeat(12);
  const longWhy = "Analyse IA très détaillée qui dépasse quatre lignes. ".repeat(6);
  const app = openCards("watch", [
    { id: "long-txt", account: "acc", source: "watch:user:bob", author: "bob", text: longText, fetchedAt: "2026-06-01T10:00:00Z", status: "pending" },
    { id: "long-why", account: "acc", source: "watch:user:carol", author: "carol", text: "Post court.", reason: longWhy, angle: "Angle suggéré", fetchedAt: "2026-06-01T10:01:00Z", status: "pending" },
    { id: "short", account: "acc", source: "watch:user:dan", author: "dan", text: "Court.", reason: "Bref.", fetchedAt: "2026-06-01T10:02:00Z", status: "pending" },
  ]);

  assert.equal(app.more("long-txt").hidden, false, ".ic-text coupé : bouton visible");
  assert.equal(app.more("long-why").hidden, false, ".ic-why span coupé : bouton visible");
  assert.equal(app.more("short").hidden, true, "carte courte : bouton masqué");

  app.setPerLine(2000);
  app.resize();
  assert.equal(app.more("long-txt").hidden, true, "plus de coupure après élargissement");
  assert.equal(app.more("long-why").hidden, true, "note IA complète après élargissement");

  app.setPerLine(30);
  app.resize();
  assert.equal(app.more("long-txt").hidden, false);
  app.more("long-txt").focus();
  app.setPerLine(2000);
  app.resize();
  assert.equal(app.more("long-txt").hidden, false, "le bouton qui a le focus reste visible au redimensionnement");
});

test("Veille et Reddit : déplier et réduire au clavier conserve le focus, met à jour ARIA et expose tout le corps Reddit (> 400 car.)", async () => {
  const longWatch = "Texte de veille très long. ".repeat(20);
  const watchApp = openCards("watch", [
    { id: "w-why", account: "acc", source: "watch:user:bob", author: "bob", text: longWatch, reason: "Raison IA", angle: "Angle", fetchedAt: "2026-06-01T10:00:00Z", status: "pending" },
    { id: "w-plain", account: "acc", source: "watch:user:carol", author: "carol", text: longWatch, fetchedAt: "2026-06-01T10:01:00Z", status: "pending" },
  ]);
  assert.equal(watchApp.$$(".icard[tabindex]").length, 0, "les cartes elles-mêmes restent non focalisables");

  const bWhy = watchApp.more("w-why");
  assert.equal(bWhy.getAttribute("type"), "button");
  assert.equal(bWhy.id, "ic-more-w-why");
  assert.equal(bWhy.getAttribute("aria-expanded"), "false");
  assert.equal(bWhy.getAttribute("aria-controls"), "ic-text-w-why ic-why-w-why");
  assert.ok(watchApp.d.getElementById("ic-text-w-why")?.classList.contains("ic-text"));
  assert.ok(watchApp.d.getElementById("ic-why-w-why")?.classList.contains("ic-why"));
  assert.match(bWhy.getAttribute("aria-label"), /^Lire la suite : le post de @bob : « /);

  const bPlain = watchApp.more("w-plain");
  assert.equal(bPlain.getAttribute("aria-controls"), "ic-text-w-plain");

  await watchApp.press(bWhy);
  assert.equal(watchApp.isOpen("w-why"), true);
  assert.equal(bWhy.getAttribute("aria-expanded"), "true");
  assert.equal(bWhy.textContent, "Réduire");
  assert.match(bWhy.getAttribute("aria-label"), /^Réduire : le post de @bob : « /);
  assert.ok(watchApp.d.activeElement === bWhy, "le focus reste sur le bouton après ouverture");

  await watchApp.press(bWhy);
  assert.equal(watchApp.isOpen("w-why"), false);
  assert.equal(bWhy.getAttribute("aria-expanded"), "false");
  assert.equal(bWhy.textContent, "Lire la suite");
  assert.match(bWhy.getAttribute("aria-label"), /^Lire la suite : le post de @bob : « /);
  assert.ok(watchApp.d.activeElement === bWhy, "le focus reste sur le bouton après fermeture");
  assert.equal(watchApp.writes().length, 0, "aucune requête réseau au dépliage");

  const tail = "FIN-DU-FIL-REDDIT-AU-DELA-DE-400-CARACTERES";
  const longBody = "Paragraphe détaillé du fil Reddit. ".repeat(20) + tail;
  assert.ok(longBody.length > 400);
  const redditApp = openCards("reddit", [
    { id: "r1", account: "acc", source: "reddit:golang", author: "gopher", text: "Titre du fil\n" + longBody, fetchedAt: "2026-06-01T10:00:00Z", status: "pending" },
  ]);
  const bRed = redditApp.more("r1");
  assert.equal(bRed.hidden, false);
  assert.equal(bRed.getAttribute("aria-controls"), "ic-text-r1");
  assert.match(bRed.getAttribute("aria-label"), /^Lire la suite : le fil r\/golang : « Titre du fil »$/);
  const redText = redditApp.d.getElementById("ic-text-r1");
  assert.ok(redText.textContent.includes(tail), "le corps Reddit complet au-delà de 400 caractères est présent dans le DOM");

  await redditApp.press(bRed);
  assert.equal(redditApp.isOpen("r1"), true);
  assert.equal(bRed.getAttribute("aria-expanded"), "true");
  assert.equal(bRed.textContent, "Réduire");
  assert.match(bRed.getAttribute("aria-label"), /^Réduire : le fil r\/golang : « Titre du fil »$/);
  assert.ok(redditApp.d.activeElement === bRed);
  assert.equal(redditApp.writes().length, 0);
});

test("Veille : une carte dépliée le reste après une relève poll(), avec le focus sur « Réduire »", async () => {
  const longText = "Texte long pour vérifier la persistance après relève. ".repeat(12);
  const app = openCards("watch", [
    { id: "i1", account: "acc", source: "watch:user:bob", author: "bob", text: longText, fetchedAt: "2026-06-01T10:00:00Z", status: "pending" },
    { id: "i2", account: "acc", source: "watch:user:carol", author: "carol", text: longText, fetchedAt: "2026-06-01T10:01:00Z", status: "pending" },
  ]);
  await app.press(app.more("i1"));
  const before = app.more("i1");
  app.server().items.push({ id: "i3", account: "acc", source: "watch:user:dan", author: "dan", text: longText, fetchedAt: "2026-06-01T10:02:00Z", status: "pending" });
  await app.poll();

  assert.ok(app.more("i3"), "la relève a redessiné l'écran");
  assert.ok(app.more("i1") !== before, "le DOM a bien été reconstruit");
  assert.equal(app.isOpen("i1"), true);
  assert.equal(app.more("i1").getAttribute("aria-expanded"), "true");
  assert.equal(app.more("i1").textContent, "Réduire");
  assert.match(app.more("i1").getAttribute("aria-label"), /^Réduire : /);
  assert.equal(app.more("i1").hidden, false, "une carte dépliée peut toujours se replier");
  assert.ok(app.d.activeElement === app.more("i1"), "le focus reste sur le bouton après poll()");
  assert.equal(app.isOpen("i2"), false, "l'autre carte reste repliée");

  await app.press(app.more("i1"));
  await app.poll();
  assert.equal(app.isOpen("i1"), false, "repliée, elle le reste aussi après poll()");
});
