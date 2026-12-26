"use strict";
// node --test web/escape.test.js : un texte saisi ou reçu reste du texte, sans créer d'attribut ni d'élément.
const test = require("node:test");
const assert = require("node:assert/strict");
const { loadStudio } = require("../scripts/minidom.js");

const ATTR = 'mot" data-pwn="1', TAG = "<img src=x>";
const settle = async () => { for (let i = 0; i < 8; i++) await new Promise(r => setImmediate(r)) };

function open(route, { post = {}, account = "a", api = () => ({}) } = {}) {
  const S = {
    accounts: [{ name: account, handle: "a", timezone: "UTC" }],
    posts: [{ id: "p1", account, text: "texte", status: "draft", version: 1, createdAt: "2026-01-01T10:00:00Z", ...post }],
    items: [], learnings: [], rules: [], log: [], calendar: [], settings: {},
  };
  const app = loadStudio({ hash: "#/" + route, names: ["edits", "render", "segGroup"], api: url => url === "/api/state" ? structuredClone(S) : api(url) });
  app.setState(structuredClone(S), []);
  app.render();
  const d = app.document;
  return {
    ...app, d, $: s => d.querySelector(s),
    clean: () => {
      assert.equal(d.querySelectorAll("[data-pwn]").length, 0, "aucun attribut ajouté");
      assert.equal(d.querySelectorAll("img[src=x]").length, 0, "aucun élément ajouté");
    },
  };
}

test("tests d'échappement : le texte du post dans le nom du bouton « Abandonner la retouche »", () => {
  const app = open("calendar", { post: { text: ATTR + TAG, status: "scheduled", scheduledAt: "2026-01-02T10:00:00Z" } });
  app.edits.p1 = "ma retouche";
  app.render();
  assert.equal(app.$('[data-act="edit-drop"]').getAttribute("aria-label"), `Abandonner la retouche du post « ${ATTR + TAG} »`);
  app.clean();
});

test("tests d'échappement : barre de filtres, nom du groupe, identifiant et libellés", () => {
  const app = open("queue"), view = app.$("#view");
  view.innerHTML = app.segGroup(ATTR, [[TAG, true, 'data-f="x"']], ATTR);
  const seg = view.querySelector(".seg"), btn = seg.querySelector("button");
  assert.equal(seg.getAttribute("aria-label"), ATTR);
  assert.equal(seg.id, ATTR);
  assert.equal(btn.textContent, TAG);
  assert.equal(btn.children.length, 0);
  app.clean();
});

test("tests d'échappement : le créneau saisi, gardé après un rendu", async () => {
  const app = open("queue"), slot = () => app.$('[data-at="p1"] input');
  await app.d.click(app.$('[data-act="validate-at"]')).done;
  slot().value = ATTR;
  app.d.dispatch(slot(), "input");
  app.render();
  assert.equal(slot().value, ATTR);
  app.clean();
});

test("tests d'échappement : la clé de défilement, qui contient le nom du compte", () => {
  const app = open("calendar", { account: ATTR }), week = app.$(".week");
  assert.ok(week.dataset.scroll.startsWith(`Calendrier de la semaine|${ATTR}|`), week.dataset.scroll);
  app.clean();
});

test("tests d'échappement : le message d'erreur des statistiques, sans chiffres puis avec", async () => {
  let fail = true;
  const st = { totals: { posts: 0, measured: 0, views: null, viewsPosts: 0, likes: null, retweets: null, replies: null }, lastMeasure: null, note: "", compare: {}, followers: [], posts: [] };
  const app = open("published", { api: url => { if (url.startsWith("/api/stats") && fail) throw new Error("panne " + TAG); return url.startsWith("/api/stats") ? st : {} } });
  const body = () => app.$("#statbody").textContent;
  await settle();
  assert.ok(body().includes("Statistiques indisponibles : panne " + TAG), body());
  app.clean();
  fail = false; app.render(); await settle();
  fail = true; app.render(); await settle();
  assert.ok(body().includes("Statistiques non mises à jour : panne " + TAG), body());
  app.clean();
});
