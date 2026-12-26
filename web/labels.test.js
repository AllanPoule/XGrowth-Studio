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

test("multi-comptes : IDs voice-field et src-primary-lbl préfixés par compte (KIN-1168)", () => {
  const s = fs.readFileSync("web/app.js", "utf8");
  assert.doesNotMatch(s, /\b(?:id|for)="voice-field"/);
  assert.match(s, /for="voice-field-\$\{esc\(a\.name\)\}"/);
  assert.match(s, /id="voice-field-\$\{esc\(a\.name\)\}"/);
  assert.doesNotMatch(s, /\b(?:id|aria-labelledby)="src-primary-lbl"/);
  assert.match(s, /id="src-primary-lbl-\$\{esc\(a\.name\)\}"/);
  assert.match(s, /aria-labelledby="src-primary-lbl-\$\{esc\(a\.name\)\}"/);
});

test("liens icône ✕ : nom accessible présent y compris sur ob-unwatch (KIN-1168)", () => {
  const s = fs.readFileSync("web/app.js", "utf8");
  assert.match(s, /data-act="ob-unwatch"[^>]*title="Retirer"[^>]*aria-label="Retirer \$\{esc\(t\.value\)\}"/);
  const bad = [...s.matchAll(/<a\b([^>]*)>✕<\/a>/g)].filter(m => !/\baria-label=/.test(m[1]));
  assert.deepEqual(bad, []);
});

test("tableaux de données : dataTable() avec <thead>, <tbody> et <th scope=\"col\"> utilisé partout (KIN-1168)", () => {
  const s = fs.readFileSync("web/app.js", "utf8");
  assert.match(s, /function dataTable\(headers, rowsHtml, opts = \{\}\)/);
  assert.match(s, /<th scope="col"/);
  assert.match(s, /return `<table\$\{cls\}><thead><tr>\$\{ths\}<\/tr><\/thead><tbody>\$\{rowsHtml\}<\/tbody><\/table>`/);
  // Aucun <table> brut en dehors de dataTable()
  const rawTables = [...s.matchAll(/<table\b/g)];
  assert.equal(rawTables.length, 1);
  // Les 5 tableaux (statCompare, vPublished, rulesBlock x2, vSettings journal) passent par dataTable()
  const calls = [...s.matchAll(/\bdataTable\(/g)];
  assert.ok(calls.length >= 6, `attendu >= 6 occurrences (1 def + 5 appels), trouvé ${calls.length}`);
});

test("coquille et régions accessibles : landmarks, titres, scrollRegion, barre d'étapes", () => {
  const s = fs.readFileSync("web/app.js", "utf8");
  assert.match(s, /function scrollRegion\(label, inner, className = ""\)/);
  assert.match(s, /data-scroll role="region" aria-label="\$\{esc\(label\)\}"/);
  assert.match(s, /\$\{scroller\(label\)\}/);
  assert.match(s, /<nav class="skip-wrap" aria-label="Accès rapide"><a class="skip"/);
  assert.match(s, /<nav class="nav" aria-label="Navigation principale">/);
  assert.match(s, /<header class="mtop">/);
  assert.match(s, /<nav class="mnav" aria-label="Navigation mobile">/);
  assert.match(s, /<main class="authbox">/);
  assert.match(s, /<header class="ob-top">/);
  assert.match(s, /<main id="obv"><\/main>/);
  assert.match(s, /class="steps" role="progressbar"/);
  assert.match(s, /providerCards\(w\.provider, "ob-", "h2"\)/);
});

test("baseline-ui CSS : 100dvh, #toasts safe-area + mobile, tabular-nums sur .kpi .v (KIN-1168)", () => {
  const appCss = fs.readFileSync("web/app.css", "utf8");
  const brandCss = fs.readFileSync("web/brand.css", "utf8");
  assert.match(appCss, /\.app\{[^}]*min-height:100dvh/);
  assert.match(appCss, /\.side\{[^}]*height:100dvh/);
  assert.doesNotMatch(appCss, /\b100vh\b/);
  assert.match(appCss, /#toasts\{[^}]*bottom:calc\(20px \+ env\(safe-area-inset-bottom\)\)/);
  assert.match(appCss, /@media \(max-width:900px\)\{[\s\S]*#toasts\{bottom:calc\(76px \+ env\(safe-area-inset-bottom\)\)\}/);
  assert.match(appCss, /\.kpi \.v\{[^}]*font-variant-numeric:tabular-nums/);
  assert.match(brandCss, /\.kpi \.v\s*\{[^}]*font-variant-numeric:tabular-nums/);
});

test("CSP : aucun attribut style= en ligne dans web/app.js ni web/index.html (KIN-1168)", () => {
  for (const f of ["web/app.js", "web/index.html"]) {
    const s = fs.readFileSync(f, "utf8");
    assert.doesNotMatch(s, /\bstyle\s*=/);
  }
});

test("WCAG 2.5.8 : cibles tactiles minimales de 24x24px dans web/app.css", () => {
  const appCss = fs.readFileSync("web/app.css", "utf8");
  assert.match(appCss, /\.chip\{[^}]*display:inline-flex[^}]*align-items:center/);
  assert.match(appCss, /a\.rm-x\{[^}]*min-width:24px[^}]*min-height:24px/);
  assert.match(appCss, /a\.x-muted\{[^}]*min-width:24px[^}]*min-height:24px/);
  assert.match(appCss, /\.toggle\{[^}]*min-height:24px/);
  assert.match(appCss, /\.toggle input\{[^}]*height:24px[^}]*min-height:24px|\.toggle input\{[^}]*min-height:24px[^}]*height:24px/);
  assert.match(appCss, /\.toggle \.sw\{[^}]*height:24px/);
  assert.match(appCss, /\.head\s*>\s*a\{[^}]*min-width:24px[^}]*min-height:24px/);
});

test("a11y SVG : aucun .replace(\"<svg\" et chaque <svg> est soit décoratif (aria-hidden + focusable=false), soit graphique nommé (role=img + aria-label)", () => {
  const s = fs.readFileSync("web/app.js", "utf8");
  assert.doesNotMatch(s, /\.replace\(\s*["']<svg/);
  const svgs = [...s.matchAll(/<svg\b[^>]*>/g)].map(m => m[0]);
  assert.ok(svgs.length >= 30, `attendu au moins 30 balises <svg>, trouvé ${svgs.length}`);
  for (const tag of svgs) {
    if (/\brole="img"/.test(tag)) {
      assert.match(tag, /\baria-label="/, `SVG informatif sans aria-label : ${tag}`);
    } else if (tag.includes('${esc(cls)}')) {
      // helper icon() qui préfixe un SVG déjà issu de I
      continue;
    } else {
      assert.match(tag, /\baria-hidden="true"/, `SVG décoratif sans aria-hidden : ${tag}`);
      assert.match(tag, /\bfocusable="false"/, `SVG décoratif sans focusable="false" : ${tag}`);
    }
  }
});

test("a11y symboles & tableaux vPublished : metricGlyph() utilisé et scope=col sur les en-têtes", () => {
  const s = fs.readFileSync("web/app.js", "utf8");
  const stripped = s.replace(/metricGlyph\([^)]*\)/g, "");
  assert.doesNotMatch(stripped, /[♥↻👁]/u, "aucun symbole ♥, ↻ ou 👁 nu ne doit subsister hors metricGlyph()");
  assert.match(s, /dataTable\(\s*\["Date", "Post", \["Vues", "num"\], \[\{ html: metricGlyph\("♥", "J'aime"\) \}, "num"\], \[\{ html: metricGlyph\("↻", "Reposts"\) \}, "num"\]/);
});

test("WCAG 2.2 mobile nav, scroll-padding et défilement de .side", () => {
  const appCss = fs.readFileSync("web/app.css", "utf8");
  const brandCss = fs.readFileSync("web/brand.css", "utf8");
  const appJs = fs.readFileSync("web/app.js", "utf8");
  for (const css of [appCss, brandCss]) {
    assert.match(css, /\.side\s*\{[^}]*overflow-y:\s*auto/);
    assert.match(css, /\.side\s*\{[^}]*overscroll-behavior:\s*contain/);
    assert.match(css, /@media\s*\(max-width:\s*900px\)\s*\{[\s\S]*--mtop-h:/);
    assert.match(css, /@media\s*\(max-width:\s*900px\)\s*\{[\s\S]*--mnav-h:/);
    assert.match(css, /@media\s*\(max-width:\s*900px\)\s*\{[\s\S]*html\s*\{[^}]*scroll-padding-top:/);
    assert.match(css, /@media\s*\(max-width:\s*900px\)\s*\{[\s\S]*html\s*\{[^}]*scroll-padding-bottom:/);
    assert.match(css, /\.mnav a,\s*\.mnav \.mnav-more\s*\{[^}]*font-size:\s*11px/);
  }
  assert.match(appJs, /const MOBILE_PRIMARY = \["home", "queue", "compose", "calendar"\];/);
  assert.match(appJs, /id="mnav-more-btn"[^>]*aria-expanded=/);
  assert.match(appJs, /aria-controls="mnav-menu"/);
  assert.match(appJs, /id="mnav-menu"/);
  assert.match(appJs, /e\.key === "Escape" && mobileMenuOpen/);
});
