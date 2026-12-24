"use strict";
// node web/reprises.test.js : synthèse sans nouvelle règle et mention du tri.
const assert = require("node:assert/strict");
const fs = require("node:fs");
const test = async (n, f) => { await f(); console.log("ok  " + n) };

const src = fs.readFileSync("web/app.js", "utf8");

(async () => {
  await test("synthèse sans nouvelle règle : message juste, sans exception", async () => {
    const block = src.split("// ---- bilans:begin")[1].split("// ---- bilans:end")[0];
    const line = src.split("\n").find(l => l.startsWith("  async synthesize(b)"));
    const click = async result => {
      let said;
      const run = async (b, fn, okMsg) => { said = okMsg(await fn()) };
      const actions = new Function("run", "api", "handleOf", block + "\nreturn {" + line + "};")(run, async () => result, n => n);
      await actions.synthesize(null);
      return said;
    };
    assert.equal(await click({ examined: 3, proposed: null }), "3 retours relus, aucune règle nouvelle");
    assert.equal(await click({ examined: 3, proposed: [{}] }), "1 règle(s) tirée(s) de 3 retours");
  });

  await test("la mention du tri propose aussi d'ignorer", () => {
    const code = src.slice(src.indexOf("function stoppedNote(i)"), src.indexOf("function itemCard(i)"));
    const note = new Function("S", "I", "esc", "isRedditItem", code + "\nreturn stoppedNote;")(
      { aiStopped: { triage: ["t"], news: ["n"] } }, { alert: "" }, s => s, () => false);
    assert.match(note({ id: "t" }), /« Ignorer »/);
    assert.doesNotMatch(note({ id: "n" }), /Ignorer/);
  });
})().catch(e => { console.error(e); process.exit(1) });
