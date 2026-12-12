"use strict";
// node web/labels.test.js : chaque <label> de web/ est relié à son champ (KIN-601).
// Relié = for="…", champ imbriqué, ou <label class="l"> immédiatement suivi de son champ (linkLabels() de app.js y ajoute id + for).
const assert = require("node:assert/strict");
const fs = require("node:fs");
const test = (n, f) => { f(); console.log("ok  " + n) };

function orphans(src) {
  let total = 0, byLinker = 0; const bad = [];
  for (const m of src.matchAll(/<label\b([^>]*)>([\s\S]*?)<\/label>/g)) {
    total++;
    if (/\bfor\s*=/.test(m[1]) || /<(input|select|textarea)\b/.test(m[2])) continue;
    const next = src.slice(m.index + m[0].length, m.index + m[0].length + 80);
    const cls = (/class="([^"]*)"/.exec(m[1]) || [, ""])[1].split(/\s+/);
    if (cls.includes("l") && /^\s*<(input(?![^>]*type="hidden")|select|textarea)\b/.test(next)) { byLinker++; continue }
    bad.push(src.slice(0, m.index).split("\n").length + " : " + m[2].replace(/\s+/g, " ").slice(0, 40));
  }
  return { total, byLinker, bad };
}

for (const f of ["web/app.js", "web/index.html"]) {
  test(f + " : aucun <label> sans for, sans champ imbriqué et hors linkLabels()", () => {
    const r = orphans(fs.readFileSync(f, "utf8"));
    console.log(`    ${r.total} labels, ${r.byLinker} reliés par linkLabels(), ${r.bad.length} orphelins`);
    assert.deepEqual(r.bad, []);
  });
}
test("linkLabels() est branché sur #root", () => {
  const s = fs.readFileSync("web/app.js", "utf8");
  assert.match(s, /function linkLabels\(root\)/);
  assert.match(s, /new MutationObserver\(\(\) => linkLabels\(root\)\)/);
});
