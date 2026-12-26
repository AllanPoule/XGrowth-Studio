"use strict";
// node --test web/formats.test.js : les formats mémorisés rendent le même texte qu'un format neuf (KIN-1626).
const test = require("node:test");
const assert = require("node:assert/strict");
const { loadStudio } = require("../scripts/minidom.js");
const TZ = require("./tz.js");

// Références : un format neuf à chaque appel, comme avant la mémorisation.
const freshDate = (t, opts = { dateStyle: "medium", timeStyle: "short" }) => t ? new Intl.DateTimeFormat("fr-FR", opts).format(new Date(t)) : "";
const freshNum = n => new Intl.NumberFormat("fr-FR", { notation: n >= 10000 ? "compact" : "standard", maximumFractionDigits: 1 }).format(n || 0);
const freshParts = (t, zone, opts) => Object.fromEntries(new Intl.DateTimeFormat("en-CA", { timeZone: zone, hourCycle: "h23", ...opts }).formatToParts(new Date(t)).map(p => [p.type, p.value]));

const OPTS = [undefined, { dateStyle: "medium" }, { dateStyle: "short" }, { dateStyle: "short", timeStyle: "short" }];
// de part et d'autre de minuit et des deux changements d'heure
const TIMES = ["2026-01-15T23:30:00Z", "2026-03-29T00:59:00Z", "2026-03-29T01:01:00Z", "2026-07-01T12:00:00Z", "2026-10-25T00:30:00Z", "2026-10-25T01:30:00Z", 0, "", null, undefined];
const ZONES = ["Europe/Paris", "America/New_York", "Asia/Tokyo", "Australia/Adelaide", "UTC"];

// change le fuseau de la machine, comme un voyage page ouverte, puis laisse finir le traitement en cours
async function inZone(zone, f) {
  const before = process.env.TZ;
  process.env.TZ = zone;
  await null;
  try {
    assert.equal(Intl.DateTimeFormat().resolvedOptions().timeZone, zone, "le fuseau a bien changé");
    f();
  } finally {
    if (before === undefined) delete process.env.TZ; else process.env.TZ = before;
    await null;
  }
}

test("fmtDate : même texte qu'avant, aussi après un changement de fuseau et retour", async () => {
  const { fmtDate } = loadStudio({ names: ["fmtDate"] }), seen = new Set();
  for (const zone of [...ZONES, ...ZONES]) {
    await inZone(zone, () => {
      for (const o of OPTS) for (const t of TIMES) assert.equal(fmtDate(t, o), freshDate(t, o), `${zone}, ${t}, ${JSON.stringify(o)}`);
      seen.add(fmtDate("2026-07-01T12:00:00Z"));
    });
  }
  assert.equal(seen.size, ZONES.length, "chaque fuseau donne sa propre heure");
});

test("nf : même texte qu'avant, compact ou non", () => {
  const { nf } = loadStudio({ names: ["nf"] });
  for (const n of [0, 1, 7.25, 999, 1000, 9999, 9999.96, 10000, 12345, 1234567, -5, -20000, null, undefined, NaN]) assert.equal(nf(n), freshNum(n), String(n));
});

test("tz.js : même jour, même heure, mêmes libellés qu'avec un format neuf", async () => {
  const day = { year: "numeric", month: "2-digit", day: "2-digit" }, hour = { hour: "2-digit", minute: "2-digit" };
  for (const zone of [...ZONES, ...ZONES]) for (const t of TIMES.filter(Boolean)) {
    const d = freshParts(t, zone, day), h = freshParts(t, zone, hour);
    assert.equal(TZ.dayKeyIn(t, zone), `${d.year}-${d.month}-${d.day}`);
    assert.equal(TZ.timeIn(t, zone), `${h.hour}:${h.minute}`);
  }
  for (const k of TZ.weekDays("2026-12-23")) assert.equal(TZ.dayLabel(k), new Intl.DateTimeFormat("fr-FR", { timeZone: "UTC", weekday: "short" }).format(Date.parse(k)));
  for (const zone of ZONES) await inZone(zone, () => {
    assert.equal(TZ.browserZone(), zone);
    assert.equal(TZ.zoneOf({ timezone: "Nulle/Part" }), zone);
    assert.equal(TZ.zoneOf({ timezone: "Asia/Tokyo" }), "Asia/Tokyo");
  });
});

test("un même format n'est créé qu'une fois", () => {
  const { fmtDate } = loadStudio({ names: ["fmtDate"] }), real = Intl.DateTimeFormat;
  let made = 0;
  fmtDate("2026-01-01T10:00:00Z"); TZ.dayKeyIn(0, "Europe/Paris"); TZ.zoneLabel("Europe/Paris"); TZ.dayLabel("2026-01-01"); TZ.zoneOf({ timezone: "Europe/Paris" });
  Intl.DateTimeFormat = function (...a) { made++; return new real(...a) };
  try {
    for (let i = 0; i < 50; i++) {
      fmtDate(`2026-02-${10 + i % 10}T10:00:00Z`); TZ.dayKeyIn(i * 864e5, "Europe/Paris"); TZ.zoneLabel("Europe/Paris"); TZ.dayLabel("2026-01-02"); TZ.zoneOf({ timezone: "Europe/Paris" });
    }
  } finally { Intl.DateTimeFormat = real }
  assert.equal(made, 0);
});

// Performances : chaque ligne retrouve son post, et un post absent de l'état n'a pas de lien.
test("Performances : l'index par identifiant rend le bon lien à chaque ligne", async () => {
  const row = (id, n) => ({ id, text: "Post " + id, publishedAt: "2026-01-02T10:00:00Z", measured: true, views: n, likes: 1, retweets: 0, engagementPct: n });
  const stats = { totals: { posts: 3, measured: 3, views: 6, viewsPosts: 3, likes: 3, retweets: 0, replies: 0 }, note: "", compare: {}, followers: [], posts: [row("b", 1), row("a", 2), row("parti", 3)] };
  const { document, setState, vPublished } = loadStudio({ names: ["vPublished"], api: () => stats });
  setState({ accounts: [{ name: "moi", handle: "moi" }], posts: [{ id: "a", account: "moi", text: "Post a", status: "published", tweetId: "111" }, { id: "b", account: "moi", text: "Post b", status: "published", tweetId: "222" }], settings: {} });
  document.querySelector("#root").innerHTML = '<div id="view"></div>';
  vPublished(document.querySelector("#view"));
  await new Promise(r => setImmediate(r));
  const cells = document.querySelectorAll("#statbody tbody tr").map(tr => tr.children[1]).filter(td => /^Post /.test(td.textContent));
  assert.deepEqual(cells.map(td => [td.textContent, td.querySelector("a")?.getAttribute("href") || ""]), [["Post b", "https://x.com/moi/status/222"], ["Post a", "https://x.com/moi/status/111"], ["Post parti", ""]]);
  assert.deepEqual(document.querySelectorAll("#statbody .tweet").map(e => e.dataset.id), ["a", "b"]);
});
