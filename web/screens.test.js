"use strict";
// node --test web/screens.test.js : annonces polies, zones qui défilent au clavier, mesures absentes.
const test = require("node:test");
const assert = require("node:assert/strict");
const { loadStudio } = require("../scripts/minidom.js");

const settle = async (n = 5) => { for (let i = 0; i < n; i++) await new Promise(r => setImmediate(r)) };
const base = (over = {}) => ({ accounts: [{ name: "moi", handle: "moi" }], posts: [], items: [], learnings: [], rules: [], log: [], calendar: [], settings: {}, ...over });
const group = [{ label: "Post", posts: 1, medianEngagement: null, views: null, viewsPosts: 0 }];
const STATS = { totals: { posts: 1, measured: 1, views: null, viewsPosts: 0, likes: null, retweets: null, replies: null }, lastMeasure: null, note: "", compare: { kind: group, length: group, media: group, origin: group }, followers: [],
  posts: [{ id: "p1", text: "Un post", publishedAt: "2026-01-02T10:00:00Z", measured: true, views: null, likes: null, retweets: null, engagementPct: null }] };

function open(route, S = base(), post = () => ({})) {
  const app = loadStudio({
    hash: "#/" + route, names: ["render", "announce", "wizard", "actions"],
    api: (url, body) => url === "/api/state" ? structuredClone(S) : url.startsWith("/api/stats") ? STATS : url === "/api/sources" ? {} : post(url, body),
  });
  app.document.hidden = false;
  app.setState(structuredClone(S), [{ id: "codex", name: "Codex", available: true }]);
  const $ = s => app.document.querySelector(s), box = $("#sr-status"), heard = [];
  // chaque écriture non vide dans la zone polie est une annonce
  let text = "";
  Object.defineProperty(box, "textContent", { get: () => text, set: v => { text = v; if (v) heard.push(v) } });
  return { ...app, $, $$: s => app.document.querySelectorAll(s), heard, toasts: () => app.document.querySelectorAll(".toast-msg").map(t => t.textContent) };
}

// ---- annonces
const li = base({ accounts: [{ name: "li", handle: "li", platform: "linkedin" }], posts: [{ id: "p1", account: "li", text: "texte", status: "draft", version: 1, createdAt: "2026-01-01T10:00:00Z" }] });
const tic = { severity: "haute", rule: "r", excerpt: "x" };
for (const [act, res, said] of [
  ["li-hooks", { hooks: ["a", "b"] }, "2 accroche(s) proposée(s) sous le brouillon"],
  ["li-hooks", { hooks: [] }, "Aucune accroche proposée"],
  ["li-humanize", { text: "mieux", changes: [] }, "Version proposée sous le brouillon, rien n'est appliqué"],
  ["li-audit", { chars: 5, hookChars: 5, tics: [], suggestions: [{ area: "a", advice: "b" }] }, "Audit terminé : 1 suggestion(s), aucun tic repéré"],
  ["li-tics", { tics: [tic] }, "Contrôle terminé : 1 tic(s) repéré(s)"],
]) {
  test(`${act} : « ${said} », une fois par clic`, async () => {
    const app = open("queue", li, () => res);
    app.render();
    for (let i = 1; i <= 2; i++) {
      await app.document.click(app.$(`[data-act="${act}"]`)).done;
      app.paint();
      assert.deepEqual(app.heard, Array(i).fill(said));
    }
    assert.deepEqual(app.toasts(), []);
  });
}

for (const [ok, said, alerts] of [[true, ["Codex répond en 1.2 s"], 0], [false, [], 1]]) {
  test(`test de l'IA ${ok ? "réussi : annoncé poliment" : "en échec : annoncé par son seul message d'erreur"}, dans les réglages et l'assistant`, async () => {
    const S = base({ ai: { provider: "codex" } }), res = { ok, provider: "codex", ms: 1200, sample: "essai", error: "panne" };
    const a = open("settings", S, () => res);
    a.render();
    await a.document.click(a.$('[data-act="ai-test"]')).done;
    a.paint();
    assert.deepEqual(a.heard, said);
    assert.equal(a.$$('#ai-out [role="alert"]').length, alerts);

    const b = open("home", S, () => res);
    b.wizard.start(1, false);
    b.wizard.w.provider = "codex";
    b.wizard.render();
    await b.document.click(b.$('[data-act="ob-test"]')).done;
    b.paint();
    assert.deepEqual(b.heard, said);
    assert.equal(b.$$('#obt [role="alert"]').length, alerts);
  });
}

test("announce() : le même texte deux fois est redit, car la zone est vidée entre les deux", () => {
  const app = open("home");
  app.announce("Fait"); assert.equal(app.$("#sr-status").textContent, ""); app.paint();
  app.announce("Fait"); assert.equal(app.$("#sr-status").textContent, ""); app.paint();
  assert.deepEqual(app.heard, ["Fait", "Fait"]);
});

test("aucun écran n'annonce quoi que ce soit à l'affichage, à un second rendu ni à la relève", async () => {
  for (const route of ["home", "queue", "compose", "calendar", "watch", "published", "settings", "comments", "inbox", "replies", "reddit", "control"]) {
    const app = open(route, base({ posts: [{ id: "p1", account: "moi", text: "x".repeat(300), status: "draft", version: 1, createdAt: "2026-01-01T10:00:00Z" }] }));
    for (let i = 0; i < 2; i++) { app.render(); await settle(); app.paint() }
    await app.intervals[0].f(); await settle(); app.paint();
    assert.deepEqual(app.heard, [], route);
    assert.deepEqual(app.toasts(), [], route);
  }
});

// ---- zones qui défilent
const over = { scrollWidth: 900, clientWidth: 340, scrollHeight: 200, clientHeight: 200 }, fits = { ...over, scrollWidth: 340 }, tall = { ...fits, scrollHeight: 600 };
const rule = (id, status) => ({ id, status, text: "Règle " + id, createdAt: "2026-01-01T10:00:00Z", acceptedAt: "2026-01-01T10:00:00Z" });
const full = base({ rules: [rule("r1", "accepted"), rule("r2", "refused")], log: [{ at: "2026-01-01T10:00:00Z", level: "info", message: "ok" }] });
const zones = {
  calendar: ["Calendrier de la semaine"],
  published: ["Comparaison : Type de post", "Comparaison : Longueur", "Comparaison : Visuel", "Comparaison : Origine", "Historique des publications"],
  settings: ["Règles apprises", "Règles refusées ou retirées", "Journal"],
};
for (const [route, labels] of Object.entries(zones)) {
  test(`${route} : chaque zone qui défile a un nom, et n'arrête la tabulation que si elle déborde`, async () => {
    const app = open(route, full), names = () => app.$$("[data-scroll][tabindex]").map(z => z.getAttribute("aria-label"));
    let size = over;
    app.document.layout = el => el.dataset.scroll !== undefined ? size : null;
    app.render(); await settle();
    assert.deepEqual(app.$$("[data-scroll]").map(z => [z.getAttribute("role"), z.getAttribute("aria-label")]), labels.map(l => ["region", l]));
    assert.deepEqual(names(), labels, "elles débordent toutes");
    assert.ok(app.$$("[data-scroll]").every(z => z.getAttribute("tabindex") === "0"));

    app.render(); await settle(); // une relève redessine tout
    assert.deepEqual(names(), labels, "encore après un nouveau rendu");

    const resize = () => { for (const l of app.windowListeners) if (l.t === "resize") l.f(); app.paint() };
    size = fits; resize();
    assert.deepEqual(names(), [], "fenêtre élargie");
    size = { ...over, scrollWidth: 341 }; resize();
    assert.deepEqual(names(), [], "un pixel d'arrondi n'est pas un débordement");
    size = tall; resize();
    assert.deepEqual(names(), labels, "débordement en hauteur");
  });
}

test("zone qui ne déborde plus : l'arrêt reste tant qu'elle a le focus, puis part", () => {
  const app = open("calendar"), resize = () => { for (const l of app.windowListeners) if (l.t === "resize") l.f(); app.paint() };
  let size = over;
  app.document.layout = el => el.dataset.scroll !== undefined ? size : null;
  app.render();
  const week = app.$(".week");
  week.focus();
  size = fits; resize();
  assert.ok(app.document.activeElement === week && week.hasAttribute("tabindex"), "le focus n'est pas perdu");
  app.$('[data-act="publish-due"]').focus();
  assert.equal(week.hasAttribute("tabindex"), false);
});

test("un nouveau rendu rend le focus à la semaine, et une section repliée est mesurée à son ouverture", () => {
  const app = open("settings", full);
  let opened = false;
  app.document.layout = el => el.dataset.scroll === undefined ? null : el.closest("details") && !opened ? { scrollWidth: 0, clientWidth: 0, scrollHeight: 0, clientHeight: 0 } : over;
  app.render();
  const old = app.$('[aria-label="Règles refusées ou retirées"]');
  assert.equal(old.hasAttribute("tabindex"), false, "repliée");
  opened = true;
  app.document.dispatch(old.closest("details"), "toggle");
  assert.equal(old.getAttribute("tabindex"), "0");

  const cal = open("calendar");
  cal.document.layout = el => el.dataset.scroll !== undefined ? over : null;
  cal.render(); cal.$(".week").focus(); cal.render();
  assert.ok(cal.document.activeElement === cal.$(".week"), "focus gardé sur la semaine");
  assert.equal(cal.$(".week").getAttribute("tabindex"), "0");
});

// ---- mesures absentes
const item = over => ({ id: "i1", account: "moi", source: "watch:user:a", author: "a", text: "t", likes: 0, views: 0, status: "pending", tweetId: "1", url: "https://x.com/a/status/1", fetchedAt: "2026-01-01T10:00:00Z", ...over });
test("Veille : des vues inconnues s'écrivent « indisponible », un vrai zéro reste 0", () => {
  const shown = over => { const app = open("watch", base({ items: [item(over)] })); app.render(); return app.$(".icard").textContent.replace(/\s+/g, " ") };
  assert.match(shown({}), /Vues indisponible/); // l'état du serveur ne dit pas si les vues sont connues
  assert.match(shown({ viewsKnown: false }), /Vues indisponible/);
  assert.match(shown({ viewsKnown: true }), /Vues 0/);
  assert.match(shown({ views: 42 }), /Vues 42/);
  assert.match(shown({ views: 42, viewsKnown: true }), /Vues 42/);
});

for (const [res, said] of [
  [{ updated: 3, notFound: 2 }, "3 post(s) mis à jour · 2 introuvable(s) sur X"],
  [{ updated: 0, notFound: 1 }, "0 post(s) mis à jour · 1 introuvable(s) sur X"],
  [{ updated: 3, notFound: 0 }, "3 post(s) mis à jour"],
  [{ updated: 3 }, "3 post(s) mis à jour"],
]) {
  test(`« Rafraîchir » les mesures : ${said} (${JSON.stringify(res)})`, async () => {
    const app = open("published", base(), url => url === "/api/metrics" ? res : {});
    app.render(); await settle();
    await app.document.click(app.$('[data-act="metrics"]')).done;
    assert.deepEqual(app.toasts(), [said]);
  });
}

// ---- regroupement des mesures de mise en page et fusion par image
test("syncScrollers lit toutes les tailles avant d'écrire tabindex, et fusionne plusieurs resize dans une seule image", () => {
  const app = open("settings", full);
  let size = fits;
  app.document.layout = el => el.dataset.scroll !== undefined ? size : null;
  app.render();

  const scrollers = app.$$("[data-scroll]");
  assert.ok(scrollers.length >= 2, "plusieurs zones qui défilent");
  assert.equal(app.windowListeners.filter(l => l.t === "resize").length, 1, "un seul écouteur resize");

  const ops = [];
  for (const el of scrollers) {
    const origSet = el.setAttribute.bind(el), origDel = el.removeAttribute.bind(el);
    el.setAttribute = (k, v) => { if (k === "tabindex") ops.push("write"); return origSet(k, v) };
    el.removeAttribute = k => { if (k === "tabindex") ops.push("write"); return origDel(k) };
  }
  let layoutCalls = 0;
  app.document.layout = el => {
    if (el.dataset.scroll === undefined) return null;
    layoutCalls++;
    ops.push("read");
    return size;
  };

  const fireResize = () => { for (const l of app.windowListeners) if (l.t === "resize") l.f() };
  size = over;
  fireResize(); fireResize(); fireResize();
  assert.equal(layoutCalls, 0, "rien n'est mesuré avant l'image suivante");

  app.paint();
  assert.ok(ops.includes("read") && ops.includes("write"));
  assert.ok(ops.lastIndexOf("read") < ops.indexOf("write"), `toutes les lectures avant les écritures : ${ops.join(",")}`);
  // un seul passage de syncScrollers pour 3 resize : au plus 2 lectures par élément (scrollWidth + clientWidth)
  assert.ok(layoutCalls <= scrollers.length * 4, `un seul passage : ${layoutCalls} lectures`);
  assert.ok(scrollers.every(el => el.getAttribute("tabindex") === "0"));
});

test("bindDraftEditors regroupe autosize au rendu, fusionne les saisies dans une image et ignore les champs retirés", () => {
  const drafts = ["p1", "p2", "p3"].map(id => ({ id, account: "moi", text: "brouillon " + id, status: "draft", version: 1, createdAt: "2026-01-01T10:00:00Z" }));
  const app = loadStudio({ hash: "#/queue", names: ["render", "bindDraftEditors"] });
  app.document.hidden = false;
  app.setState(base({ posts: drafts }), []);
  app.render();

  const tas = app.document.querySelectorAll("[data-edit]");
  assert.equal(tas.length, 3);
  const ids = tas.map(t => t.dataset.edit);

  const ops = [];
  const heights = { [ids[0]]: 40, [ids[1]]: 80, [ids[2]]: 120 };
  for (const ta of tas) {
    let h = ta.style.height;
    ta.style = {};
    Object.defineProperty(ta.style, "height", {
      get: () => h,
      set: v => { h = v; ops.push(v === "auto" ? "auto:" + ta.dataset.edit : "set:" + ta.dataset.edit + "=" + v) },
    });
  }
  app.document.layout = el => {
    if (el.dataset.edit === undefined) return null;
    ops.push("read:" + el.dataset.edit);
    return { scrollHeight: heights[el.dataset.edit] };
  };

  app.bindDraftEditors(app.document.querySelector("#view"));
  assert.deepEqual(ops, [
    "auto:" + ids[0], "auto:" + ids[1], "auto:" + ids[2],
    "read:" + ids[0], "read:" + ids[1], "read:" + ids[2],
    `set:${ids[0]}=44px`, `set:${ids[1]}=84px`, `set:${ids[2]}=124px`,
  ]);

  // Plusieurs frappes rapides sur les mêmes champs fusionnent en un seul passage à l'image suivante
  ops.length = 0;
  heights[ids[0]] = 60; heights[ids[1]] = 100;
  tas[0].value = "a"; tas[0].oninput();
  tas[0].value = "ab"; tas[0].oninput();
  tas[1].value = "x"; tas[1].oninput();
  assert.deepEqual(ops, [], "pas de mesure synchrone à la frappe");

  app.paint();
  assert.deepEqual(ops, [
    "auto:" + ids[0], "auto:" + ids[1],
    "read:" + ids[0], "read:" + ids[1],
    `set:${ids[0]}=64px`, `set:${ids[1]}=104px`,
  ]);

  // Si un nouveau rendu remplace #view avant l'image, les anciens champs détachés sont ignorés
  ops.length = 0;
  tas[0].value = "abc"; tas[0].oninput();
  app.render();
  assert.equal(tas[0].isConnected, false);
  ops.length = 0;
  app.paint();
  assert.deepEqual(ops, [], "aucun champ détaché n'est mesuré ou modifié");
});

