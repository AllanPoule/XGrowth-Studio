"use strict";
// node --test web/moves.test.js : changer l'ordre ou le jour d'un post planifié, et le créneau d'un brouillon (KIN-1627).
// On compare deux nœuds avec assert.ok(a === b), jamais assert.equal : un échec afficherait tout le faux DOM.
const test = require("node:test");
const assert = require("node:assert/strict");
const { loadStudio } = require("../scripts/minidom.js");

const ACCS = [{ name: "a", handle: "alpha", timezone: "UTC" }, { name: "b", handle: "beta", timezone: "UTC" }];
const NOW = Date.parse("2026-01-05T08:00:00Z"); // un lundi
const at = h => `2026-01-05T${String(h).padStart(2, "0")}:00:00Z`;
const post = (id, account, h, over = {}) => ({ id, account, text: "texte " + id, status: "scheduled", version: 1, createdAt: at(0), scheduledAt: at(h), ...over });
// les deux comptes alternent dans la file
const MIXED = () => [post("a1", "a", 9), post("b1", "b", 10), post("a2", "a", 11), post("b2", "b", 12), post("a3", "a", 13)];
const ORDER = "Nouvel ordre enregistré";

// Faux serveur, mêmes règles que ReorderQueue et MoveToDay : chaque compte garde ses heures, rangées dans l'ordre donné.
function open(route, posts = MIXED(), { ctx = "", gate, moveTo } = {}) {
  let server = { accounts: ACCS, posts, items: [], learnings: [], rules: [], log: [], calendar: [], settings: {} };
  const app = loadStudio({
    hash: "#/" + route, names: ["render", "store", "poll", "clock: Date"],
    api: async (url, body) => {
      if (url === "/api/state") return structuredClone(server);
      await gate?.();
      if (url === "/api/schedule/reorder") {
        assert.ok(body.ids.length >= 2 && new Set(body.ids).size === body.ids.length, "au moins deux posts, sans doublon");
        const moved = body.ids.map(id => server.posts.find(p => p.id === id));
        for (const acc of new Set(moved.map(p => p.account))) {
          const mine = moved.filter(p => p.account === acc), times = mine.map(p => p.scheduledAt).sort();
          mine.forEach((p, i) => { p.scheduledAt = times[i] });
        }
        return structuredClone(moved);
      }
      const m = /^\/api\/posts\/(\w+)\/(move|validate)$/.exec(url), p = m && server.posts.find(x => x.id === m[1]);
      if (m?.[2] === "move") { p.scheduledAt = moveTo ? moveTo(body.day) : body.day + p.scheduledAt.slice(10); return structuredClone(p) }
      if (m) { Object.assign(p, { status: "scheduled", scheduledAt: body.at }); return structuredClone(p) }
      return {};
    },
  });
  app.now = NOW; app.clock.now = () => app.now;
  if (ctx) app.store.set("acc", ctx);
  app.store.set("who", "Test");
  app.setState(structuredClone(server), []);
  app.render();
  const d = app.document, $ = s => d.querySelector(s), $$ = s => d.querySelectorAll(s);
  const writes = () => app.calls.filter(c => c.body && c.url !== "/api/watch/seen");
  return {
    ...app, d, $, $$, writes, server: () => server, later: ms => { app.now += ms },
    btn: (id, dir, act = "q-move") => $(`[data-act="${act}"][data-id="${id}"][data-d="${dir}"]`),
    order: () => $$("[data-dropqueue] > [data-drag=planned]").map(x => x.dataset.id),
    toasts: () => $$("#toasts .toast").map(t => t.textContent),
    said: () => { app.paint(); return $("#sr-status").textContent },
  };
}
const press = async (app, b) => { b.focus(); await app.d.pressEnter()?.done; app.later(1000) };
const settle = async () => { for (let i = 0; i < 20; i++) await new Promise(r => setImmediate(r)) };

// ---- 5. même solution partout, voisin du même compte
test("accueil, tous les comptes : Monter échange avec le voisin du même compte, pas avec celui d'à côté", async () => {
  const app = open("home");
  await press(app, app.btn("a2", -1));
  assert.deepEqual(app.writes(), [{ url: "/api/schedule/reorder", body: { ids: ["a2", "a1"] } }]);
  assert.deepEqual(app.order(), ["a2", "b1", "a1", "b2", "a3"]);
  assert.match(app.toasts()[0], new RegExp(ORDER));
  await press(app, app.btn("a2", 1));
  assert.deepEqual(app.order(), ["a1", "b1", "a2", "b2", "a3"], "Descendre défait Monter");
});

test("les boutons s'éteignent au bout de la file de chaque compte", () => {
  const off = app => app.$$('[data-act="q-move"]').filter(b => b.disabled).map(b => b.dataset.id + b.dataset.d);
  assert.deepEqual(off(open("home")), ["a1-1", "b1-1", "b21", "a31"]);
  assert.deepEqual(off(open("home", MIXED(), { ctx: "a" })), ["a1-1", "a31"], "un seul compte");
  assert.deepEqual(off(open("calendar", MIXED(), { ctx: "a" })), ["a1-1", "a31"], "Calendrier");
  assert.deepEqual(off(open("home", [post("a1", "a", 9)])), ["a1-1", "a11"], "seul post : rien à échanger");
});

test("une réponse de campagne ou un post validé n'est ni déplacé ni pris pour voisin", async () => {
  for (const other of [{ campaignId: "c1" }, { status: "validated" }]) {
    const app = open("home", [post("a1", "a", 9), post("x", "a", 10, other), post("a2", "a", 11)]);
    assert.ok(!app.btn("x", 1));
    await press(app, app.btn("a1", 1));
    assert.deepEqual(app.writes()[0].body.ids, ["a2", "a1"]);
  }
});

test("Calendrier : la file utilise les mêmes boutons, sans arrêt de tabulation ni flèche en plus", async () => {
  const app = open("calendar", MIXED(), { ctx: "a" });
  assert.equal(app.$$(".qrow[tabindex],.ev[tabindex]").length, 0);
  await press(app, app.btn("a3", -1));
  assert.deepEqual(app.order(), ["a1", "a3", "a2"]);
});

// ---- 6. focus
for (const route of ["home", "calendar"]) {
  test(`${route} : le focus suit le post jusqu'aux deux bouts de la file`, async () => {
    const app = open(route, MIXED(), { ctx: "a" }), on = () => { const { act, id, d } = app.d.activeElement.dataset; return [act, id, d] };
    await press(app, app.btn("a3", -1));
    assert.deepEqual(on(), ["q-move", "a3", "-1"], "au milieu : le même bouton");
    await press(app, app.btn("a3", -1));
    assert.deepEqual(on(), ["q-move", "a3", "1"], "en tête, Monter est inactif : Descendre");
    await press(app, app.btn("a3", 1)); await press(app, app.btn("a3", 1));
    assert.deepEqual(on(), ["q-move", "a3", "-1"], "en queue, Descendre est inactif : Monter");
  });
}

test("le focus parti ailleurs pendant la requête n'est pas repris", async () => {
  let go; const app = open("home", MIXED(), { gate: () => new Promise(r => { go = r }) });
  app.btn("a2", -1).focus();
  const e = app.d.pressEnter(); await settle();
  app.$('a[href="#/compose"]').focus(); go(); await e.done;
  assert.equal(app.d.activeElement.getAttribute("href"), "#/compose");
});

test("changer de jour : le focus reste sur le bouton du post", async () => {
  const app = open("calendar", MIXED(), { ctx: "a" });
  await press(app, app.btn("a1", 1, "ev-move"));
  assert.deepEqual(app.writes(), [{ url: "/api/posts/a1/move", body: { day: "2026-01-06" } }]);
  const { act, id, d } = app.d.activeElement.dataset;
  assert.deepEqual([act, id, d], ["ev-move", "a1", "1"]);
  assert.match(app.toasts()[0], /Reprogrammé/);
});

test("changer de jour vers une autre semaine : le focus va à la ligne du post dans la file", async () => {
  for (const [day, dir] of [["2026-01-11", 1], ["2026-01-05", -1]]) {
    const app = open("calendar", [post("a1", "a", 9, { scheduledAt: day + "T09:00:00Z" }), post("a2", "a", 11)], { ctx: "a" });
    await press(app, app.btn("a1", dir, "ev-move"));
    assert.ok(!app.btn("a1", dir, "ev-move"), "le post a quitté la semaine affichée");
    const at = app.d.activeElement;
    assert.ok(at === app.$('[data-dropqueue] article[data-id="a1"]'), "sa ligne, pas toute la vue");
    app.render();
    assert.ok(app.d.activeElement === app.$('[data-dropqueue] article[data-id="a1"]'), "et il y reste après une mise à jour");
  }
});

// ---- 7. noms et clics rapprochés
test("chaque bouton dit quel post il déplace", () => {
  const app = open("calendar", [post("a1", "a", 9, { text: "<b>Un</b>\n  début \"cité\" " + "x".repeat(80) }), post("a2", "a", 11)], { ctx: "a" });
  const names = app.$$('[data-act="q-move"],[data-act="ev-move"]').map(b => b.getAttribute("aria-label"));
  assert.equal(new Set(names).size, 8, "huit boutons, huit noms");
  const n = app.btn("a1", 1).getAttribute("aria-label");
  assert.match(n, /^Descendre le post de @alpha, 5 janv\. 2026.* : « <b>Un<\/b> début "cité" x+… »$/);
  assert.match(app.btn("a1", -1, "ev-move").getAttribute("aria-label"), /^Jour précédent : déplacer le post de @alpha/);
  assert.ok(!app.btn("a1", 1).querySelector("b"), "le texte du post est échappé");
});

test("deux clics rapprochés : un seul déplacement, pendant la requête et juste après", async () => {
  let go; const app = open("home", MIXED(), { gate: () => new Promise(r => { go = r }) });
  const first = app.d.click(app.btn("a3", -1)); await settle();
  const free = go;
  app.d.click(app.btn("b2", -1)); await settle();
  assert.equal(app.writes().length, 1, "pendant la requête");
  free(); await first.done;
  app.later(200); app.d.click(app.btn("a2", -1)); await settle();
  assert.equal(app.writes().length, 1, "juste après");
  app.later(400); const third = app.d.click(app.btn("a3", -1)); await settle(); go(); await third.done;
  assert.equal(app.writes().length, 2, "un clic voulu repasse");
});

test("un déplacement refusé ne bloque pas les suivants", async () => {
  let ko = true; const app = open("home", MIXED(), { gate: () => { if (ko) throw new Error("refusé") } });
  await press(app, app.btn("a2", -1));
  assert.match(app.toasts()[0], /refusé/);
  assert.ok(app.d.activeElement === app.btn("a2", -1), "le focus n'a pas bougé");
  ko = false; await press(app, app.btn("a2", -1));
  assert.deepEqual(app.order(), ["a2", "b1", "a1", "b2", "a3"]);
});

// ---- 8. pas de réussite annoncée quand rien n'a changé
const drag = async (app, id, target, y) => {
  app.$$("[data-dropqueue] > [data-drag]").forEach((el, i) => { el.getBoundingClientRect = () => ({ top: i * 100, height: 100 }) });
  app.d.dispatch(app.$(`[data-drag][data-id="${id}"]`), "dragstart", { dataTransfer: { setData() {} } });
  app.d.dispatch(app.$(target), "drop", { clientY: y }); await settle();
};
test("glisser un post entre deux posts d'un autre compte : aucune réussite affichée, l'absence de changement est dite", async () => {
  const app = open("home");
  await drag(app, "a1", "[data-dropqueue]", 160); // après b1, toujours avant a2
  assert.equal(app.writes().length, 1);
  assert.deepEqual(app.toasts(), []);
  assert.match(app.said(), /Rien n'a changé/);
  await drag(app, "a1", "[data-dropqueue]", 9999);
  assert.deepEqual(app.order(), ["a2", "b1", "a3", "b2", "a1"]);
  assert.match(app.toasts()[0], new RegExp(ORDER));
});

test("déplacer un post vers l'heure qu'il a déjà : aucune réussite affichée, au dépôt comme au bouton", async () => {
  const app = open("calendar", MIXED(), { ctx: "a", moveTo: () => at(9) });
  await drag(app, "a1", '[data-dropday="2026-01-05"]', 0);
  await press(app, app.btn("a1", 1, "ev-move"));
  assert.equal(app.writes().length, 2);
  assert.deepEqual(app.toasts(), []);
  assert.match(app.said(), /Rien n'a changé/);
});

test("échange de deux posts à la même heure : aucune réussite affichée", async () => {
  const app = open("home", [post("a1", "a", 9), post("a2", "a", 9)]);
  await press(app, app.btn("a2", -1));
  assert.deepEqual(app.toasts(), []);
});

// ---- créneau d'un brouillon
const draft = id => ({ id, account: "a", text: "court", status: "draft", version: 1, createdAt: at(0) });
const type = (app, id, v) => { const el = app.$("#at-" + id); el.value = v; app.d.dispatch(el, "input") };
test("le créneau choisi pour un brouillon survit à un rendu, panneau ouvert", async () => {
  const app = open("queue", [draft("p1"), draft("p2")]), slot = id => app.$(`[data-act="validate-at"][data-id="${id}"]`);
  await app.d.click(slot("p1")).done; type(app, "p1", "2026-01-07T10:30");
  app.render();
  assert.equal(slot("p1").getAttribute("aria-expanded"), "true");
  assert.equal(app.$("#at-box-p1").classList.contains("hidden"), false);
  assert.equal(app.$("#at-p1").value, "2026-01-07T10:30");
  assert.equal(app.$("#at-box-p2").classList.contains("hidden"), true, "l'autre brouillon reste fermé");
  await app.d.click(slot("p1")).done; app.render();
  assert.equal(app.$("#at-box-p1").classList.contains("hidden"), true, "refermé : il le reste");
});

test("le créneau est oublié une fois le brouillon planifié, gardé si le serveur refuse", async () => {
  let ko = true; const app = open("queue", [draft("p1")], { gate: () => { if (ko) throw new Error("refusé") } });
  await app.d.click(app.$('[data-act="validate-at"]')).done; type(app, "p1", "2026-01-07T10:30");
  await app.d.click(app.$('[data-act="validate-at-go"]')).done.catch(() => {});
  app.render();
  assert.equal(app.$("#at-p1").value, "2026-01-07T10:30");
  ko = false; await app.d.click(app.$('[data-act="validate-at-go"]')).done;
  assert.equal(app.writes().at(-1).body.at, new Date("2026-01-07T10:30").toISOString());
  app.server().posts[0].status = "draft"; app.setState(structuredClone(app.server()), []); app.render();
  assert.equal(app.$("#at-box-p1").classList.contains("hidden"), true);
});

// ---- déplier un post dans le calendrier au clavier
// Mise en page simulée : trois lignes au plus quand la carte est repliée, 20 px et 30 caractères par ligne.
const LONG = "Un texte long " + "encore ".repeat(40);
let perLine = 30;
function withLayout(app) {
  perLine = 30;
  app.d.layout = el => {
    if (!el.classList.contains("x")) return null;
    const scrollHeight = 20 * Math.ceil(el.textContent.length / perLine);
    return { scrollHeight, clientHeight: el.closest(".ev").classList.contains("expanded") ? scrollHeight : Math.min(60, scrollHeight) };
  };
  app.d.hidden = false;
  app.render();
  return app;
}
const more = (app, id) => app.$(`[data-act="ev-toggle"][data-id="${id}"]`);
const isOpen = (app, id) => more(app, id).closest(".ev").classList.contains("expanded");

test("Calendrier : « Lire la suite » seulement si le texte est coupé, et recalculé quand la largeur change", async () => {
  const app = withLayout(open("calendar", [post("long", "a", 9, { text: LONG }), post("court", "a", 10, { text: "Bref." })], { ctx: "a" }));
  assert.equal(more(app, "long").hidden, false);
  assert.equal(more(app, "court").hidden, true, "rien à lire de plus");
  const resize = () => { for (const { t, f } of app.windowListeners) if (t === "resize") f(); app.paint() };
  perLine = 1000; resize();
  assert.equal(more(app, "long").hidden, true, "tout tient sur la carte élargie");
  perLine = 30; resize();
  assert.equal(more(app, "long").hidden, false);
  more(app, "long").focus();
  perLine = 1000; resize();
  assert.equal(more(app, "long").hidden, false, "le bouton qui a le focus ne disparaît pas");
});

test("Calendrier : une carte dépliée le reste après une relève, avec le focus sur « Réduire »", async () => {
  const app = withLayout(open("calendar", [post("p1", "a", 9, { text: LONG }), post("p2", "a", 10, { text: LONG })], { ctx: "a" }));
  await press(app, more(app, "p1"));
  const before = more(app, "p1");
  app.server().posts.push(post("p3", "a", 11));
  await app.poll();
  assert.ok(more(app, "p3"), "la relève a redessiné l'écran");
  assert.ok(more(app, "p1") !== before);
  assert.equal(isOpen(app, "p1"), true);
  assert.equal(more(app, "p1").getAttribute("aria-expanded"), "true");
  assert.equal(more(app, "p1").textContent, "Réduire");
  assert.match(more(app, "p1").getAttribute("aria-label"), /^Réduire : /);
  assert.equal(more(app, "p1").hidden, false, "une carte dépliée peut toujours se replier");
  assert.ok(app.d.activeElement === more(app, "p1"), "le focus reste sur le bouton");
  assert.equal(isOpen(app, "p2"), false, "l'autre carte reste repliée");
  await press(app, more(app, "p1"));
  await app.poll();
  assert.equal(isOpen(app, "p1"), false, "repliée, elle le reste aussi");
});

test("Calendrier : une carte dépliée le reste quand son post change de jour", async () => {
  const app = withLayout(open("calendar", [post("p1", "a", 9, { text: LONG })], { ctx: "a" }));
  await press(app, more(app, "p1"));
  await press(app, app.btn("p1", 1, "ev-move"));
  assert.equal(app.server().posts[0].scheduledAt.slice(0, 10), "2026-01-06");
  assert.equal(isOpen(app, "p1"), true);
});

test("Calendrier : déplié, le texte n'est plus coupé à l'écran, et un bouton caché ne prend pas de place", () => {
  const css = require("node:fs").readFileSync(require("node:path").join(__dirname, "app.css"), "utf8");
  assert.match(css, /\n\.ev \.x\{[^}]*-webkit-line-clamp:3[^}]*overflow:hidden/);
  assert.match(css, /\n\.ev\.expanded \.x\{display:block;-webkit-line-clamp:unset;overflow:visible;/);
  assert.match(css, /\n\.ev \.btn\.ev-toggle\[hidden\]\{display:none\}/);
});

test("Calendrier : chaque carte (publiée ou planifiée) a un bouton natif pour déplier et réduire le texte au clavier", async () => {
  const pub = { id: "p1", account: "a", text: "Post publié très long " + "mot ".repeat(40), status: "published", version: 1, createdAt: at(0), publishedAt: at(9) };
  const sched = post("s1", "a", 11, { text: "Post planifié long " + "suite ".repeat(40) });
  const app = withLayout(open("calendar", [pub, sched], { ctx: "a" }));

  assert.equal(app.$$(".ev[tabindex]").length, 0, "les cartes elles-mêmes restent non focalisables");
  assert.equal(app.$$(".ev[title]").length, 0, "plus d'attribut title réservé au survol sur .ev");

  for (const id of ["p1", "s1"]) {
    const btn = app.$(`button[type="button"][data-act="ev-toggle"][data-id="${id}"]`);
    assert.ok(btn, `bouton ev-toggle présent pour ${id}`);
    assert.equal(btn.getAttribute("aria-expanded"), "false");
    assert.equal(btn.textContent, "Lire la suite");
    const ctrl = btn.getAttribute("aria-controls");
    assert.equal(ctrl, "ev-text-" + id);
    const txt = app.d.getElementById(ctrl);
    assert.ok(txt && txt.classList.contains("x"), "aria-controls pointe vers le bloc .x");

    const ev = btn.closest(".ev");
    assert.equal(ev.classList.contains("expanded"), false);

    // Entrée déplie la carte et garde le focus sur le bouton sans appel réseau
    await press(app, btn);
    assert.equal(ev.classList.contains("expanded"), true);
    assert.equal(btn.getAttribute("aria-expanded"), "true");
    assert.equal(btn.textContent, "Réduire");
    assert.match(btn.getAttribute("aria-label"), /^Réduire : /);
    assert.ok(app.d.activeElement === btn, "le focus reste sur le bouton après ouverture");

    // Entrée à nouveau referme la carte et garde le focus
    await press(app, btn);
    assert.equal(ev.classList.contains("expanded"), false);
    assert.equal(btn.getAttribute("aria-expanded"), "false");
    assert.equal(btn.textContent, "Lire la suite");
    assert.match(btn.getAttribute("aria-label"), /^Lire la suite : /);
    assert.ok(app.d.activeElement === btn, "le focus reste sur le bouton après fermeture");
  }
  assert.equal(app.writes().length, 0, "aucune requête réseau au dépliage");
});

test("Calendrier : le nom accessible d'un post publié utilise publishedAt, même s'il avait été planifié à une autre date", () => {
  const pub = { id: "pub1", account: "a", text: "Annonce publiée hier", status: "published", version: 1, createdAt: at(0), scheduledAt: "2026-01-04T09:00:00Z", publishedAt: at(9) };
  const app = open("calendar", [pub], { ctx: "a" });
  const btn = app.$('[data-act="ev-toggle"][data-id="pub1"]');
  const label = btn.getAttribute("aria-label");
  assert.match(label, /^Lire la suite : le post de @alpha, 5 janv\. 2026.* : « Annonce publiée hier »$/);
  assert.doesNotMatch(label, /Invalid Date|NaN/);
});

test("Calendrier : syncEvMore lit tout avant d'écrire hidden, ignore les cartes ouvertes/focalisées et fusionne resize avant syncScrollers", async () => {
  const posts = [
    post("open1", "a", 9, { text: LONG }),
    post("foc1", "a", 10, { text: LONG }),
    post("long1", "a", 11, { text: LONG }),
    post("short1", "a", 12, { text: "Bref." }),
  ];
  const app = withLayout(open("calendar", posts, { ctx: "a" }));
  await press(app, more(app, "open1"));
  more(app, "foc1").focus();

  const ops = [];
  const btns = app.$$(".ev-toggle");
  for (const b of btns) {
    const origSet = b.setAttribute.bind(b), origDel = b.removeAttribute.bind(b);
    b.setAttribute = (k, v) => { if (k === "hidden") ops.push("write:" + b.dataset.id); return origSet(k, v) };
    b.removeAttribute = k => { if (k === "hidden") ops.push("write:" + b.dataset.id); return origDel(k) };
  }
  const baseLayout = app.d.layout;
  const readIds = [];
  app.d.layout = el => {
    if (el.classList.contains("x")) {
      const id = el.id.replace("ev-text-", "");
      ops.push("read:" + id);
      readIds.push(id);
      return baseLayout(el);
    }
    if (el.dataset.scroll !== undefined) {
      ops.push("scroller");
      return { scrollWidth: 900, clientWidth: 340, scrollHeight: 200, clientHeight: 200 };
    }
    return null;
  };

  perLine = 1000; // long1 passe de visible à caché, short1 reste caché
  const fireResize = () => { for (const { t, f } of app.windowListeners) if (t === "resize") f() };
  fireResize(); fireResize();
  assert.deepEqual(ops, [], "rien avant l'image suivante");

  app.paint();
  assert.equal(readIds.includes("open1"), false, "carte dépliée non mesurée");
  assert.equal(readIds.includes("foc1"), false, "bouton focalisé non mesuré");
  assert.equal(more(app, "open1").hidden, false);
  assert.equal(more(app, "foc1").hidden, false);
  assert.equal(more(app, "long1").hidden, true);
  assert.equal(more(app, "short1").hidden, true);

  const lastRead = ops.findLastIndex(o => o.startsWith("read:"));
  const firstWrite = ops.findIndex(o => o.startsWith("write:"));
  const firstScroller = ops.indexOf("scroller");
  assert.ok(lastRead >= 0 && firstWrite > lastRead, `lectures avant écritures : ${ops.join(",")}`);
  assert.ok(firstScroller > firstWrite, `syncEvMore avant syncScrollers : ${ops.join(",")}`);
  // short1 était déjà caché : pas d'écriture redondante
  assert.equal(ops.includes("write:short1"), false);
});

