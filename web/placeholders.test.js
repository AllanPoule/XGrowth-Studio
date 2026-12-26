"use strict";
// node --test web/placeholders.test.js : un repère « À COMPLÉTER » s'affiche tel quel, jamais comme du HTML (KIN-1627).
const test = require("node:test");
const assert = require("node:assert/strict");
const { loadStudio } = require("../scripts/minidom.js");

const MARK = "[À COMPLÉTER : <img src=x>]";
function open(text) {
  const app = loadStudio({ hash: "#/queue", names: ["render"] }), d = app.document;
  app.setState({ accounts: [{ name: "moi", handle: "moi" }], posts: [{ id: "p1", account: "moi", text, status: "draft", version: 1, createdAt: "2026-01-01T10:00:00Z" }], items: [], learnings: [], rules: [], log: [], calendar: [], settings: {} }, []);
  app.render();
  return { d, note: () => d.getElementById("ph-p1"), area: () => d.querySelector('[data-edit="p1"]') };
}
function shownAsText({ d, note }) {
  assert.equal(note().hidden, false);
  assert.equal(note().querySelectorAll("img").length, 0, "aucune image créée dans la mention");
  assert.equal(d.querySelectorAll('[data-id="p1"] img').length, 0, "ni ailleurs dans la carte");
  assert.ok(note().textContent.endsWith(" : " + MARK), "le repère est affiché tel quel");
}

test("repère contenant du HTML, au premier affichage de la carte : du texte, pas une image", () => {
  shownAsText(open("Un post " + MARK));
});

test("repère contenant du HTML, pendant la frappe : du texte, pas une image", () => {
  const app = open("Un post");
  assert.equal(app.note().hidden, true);
  app.area().value = "Un post " + MARK;
  app.area().oninput();
  shownAsText(app);
});
