"use strict";
// node web/bilans.test.js : une action en échec, même partiel, n'a jamais de coche verte.
const assert = require("node:assert/strict");
const fs = require("node:fs");
const test = (n, f) => { f(); console.log("ok  " + n) };

const src = fs.readFileSync("web/app.js", "utf8");
const block = src.split("// ---- bilans:begin")[1].split("// ---- bilans:end")[0];
const B = new Function("handleOf", block + "\nreturn { perfMsg, triageMsg, newsMsg, fetchMsg, pollMsg, campMsg, ideaMsg };")(n => n);
const failed = (m, ...parts) => {
  assert.equal(m.err, true, JSON.stringify(m));
  for (const p of parts) assert.ok(m.msg.includes(p), `« ${p} » absent de « ${m.msg} »`);
};
const ok = m => assert.equal(typeof m, "string", JSON.stringify(m));
const E = "L'appel à l'IA a échoué.";

test("tri : échec, résultat mixte, réussite", () => {
  failed(B.triageMsg([{ account: "a", triaged: 0, kept: 0, error: E }]), E, "@a");
  failed(B.triageMsg([{ account: "a", triaged: 3, kept: 2, error: E }]), "3 contenu(s) noté(s), 2 suggéré(s)", E);
  failed(B.triageMsg([{ account: "a", triaged: 3, kept: 2 }, { account: "b", triaged: 0, kept: 0, error: E }]), "3 contenu(s)", "@b", E);
  ok(B.triageMsg([{ account: "a", triaged: 1, kept: 1 }]));
  ok(B.triageMsg([]));
});
test("actualités", () => {
  failed(B.newsMsg([{ account: "a", drafted: 0, error: E }]), E);
  failed(B.newsMsg([{ account: "a", drafted: 1, error: E }]), "1 actualité(s) rédigée(s)", E);
  ok(B.newsMsg([{ account: "a", drafted: 1 }]));
  ok(B.newsMsg([]));
});
test("veille et sources : erreurs non liées à l'IA", () => {
  failed(B.fetchMsg([{ account: "a", source: "watch:user:x", added: 0, error: "lecture refusée" }, { account: "a", source: "watch:user:y", added: 2 }]), "lecture refusée", "user:y +2");
  failed(B.fetchMsg([{ account: "a", source: "", error: "backend" }]), "@a : backend");
  failed(B.pollMsg([{ changelog: 1, stars: 0, error: "GitHub : HTTP 500" }]), "GitHub : HTTP 500", "1 nouveauté(s)");
  failed(B.pollMsg([{ changelog: 0, stars: 0, redditError: "HTTP 503" }]), "Reddit : HTTP 503");
  ok(B.pollMsg([{ changelog: 1, stars: 0 }]));
  ok(B.fetchMsg([{ account: "a", source: "watch:user:y", added: 2 }]));
});
test("performances, campagne, idées", () => {
  failed(B.perfMsg({ accounts: [{ account: "a", error: "délai dépassé", proposed: [] }] }), "délai dépassé");
  failed(B.perfMsg({ accounts: [{ account: "a", proposed: [1] }, { account: "b", error: "x", proposed: [] }] }), "1 règle(s)", "@b");
  ok(B.perfMsg({ accounts: [{ account: "a", proposed: [] }] }));
  failed(B.campMsg({ searches: 1, found: 2, qualified: 0, error: E }), "2 trouvé(s)", E);
  ok(B.campMsg({ searches: 1, found: 2, qualified: 1 }));
  failed(B.ideaMsg([{ status: "drafted" }, { status: "proposed" }], true), "2 idée(s)", "1 non rédigée(s)");
  ok(B.ideaMsg([{ status: "proposed" }], false));
});
test("mention d'arrêt : seulement les contenus signalés, avec la façon de reprendre", () => {
  const code = src.slice(src.indexOf("function stoppedNote(i)"), src.indexOf("function itemCard(i)"));
  const note = new Function("S", "I", "esc", "isRedditItem", code + "\nreturn stoppedNote;")(
    { aiStopped: { triage: ["t", "r", "d"], news: ["n", "d"] } }, { alert: "" }, s => s, i => i.id === "r");
  assert.equal(note({ id: "autre" }), "");
  assert.match(note({ id: "t" }), /Essais automatiques arrêtés\..*« Trier avec l'IA »\./);
  assert.match(note({ id: "n" }), /« En faire un post »/);
  assert.match(note({ id: "r" }), /dans la Veille/);
  assert.match(note({ id: "d" }), /Trier avec l'IA.*En faire un post/);
  assert.equal([...src.matchAll(/\$\{stoppedNote\(i\)\}/g)].length, 2, "carte X et carte Reddit");
  assert.match(src, /S\.aiStopped\?\.synthesis\?\.length \? stoppedBox\(/);
});
test("run() affiche un bilan en échec en erreur, et les boutons s'en servent", () => {
  assert.match(src, /if \(m\) toast\(m\.msg \?\? m, !!m\.err\);/);
  for (const [act, fn] of [["fetch", "fetchMsg"], ["triage", "triageMsg"], ['"src-poll"', "pollMsg"], ['"news-now"', "newsMsg"], ['"camp-run"', "campMsg"], ['"perf-analyze"', "perfMsg"], ['"idea-suggest"', "ideaMsg"]])
    assert.match(src, new RegExp(`async ${act}\\(b\\) \\{.*${fn}\\b`), act);
});
