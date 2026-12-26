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

test("boutons icône ✕ et actions natives : zéro <a href=\"#\"> et nom accessible sur ob-unwatch/watch-rm (KIN-1168)", () => {
  const s = fs.readFileSync("web/app.js", "utf8");
  assert.doesNotMatch(s, /<a\b[^>]*href="#"/);
  assert.match(s, /<button type="button"[^>]*data-act="watch-rm"[^>]*title="Retirer"[^>]*aria-label="Retirer \$\{esc\(t\.value\)\}"/);
  assert.match(s, /<button type="button"[^>]*data-act="reddit-prefill"/);
  assert.match(s, /<button type="button"[^>]*data-act="ob-unwatch"[^>]*title="Retirer"[^>]*aria-label="Retirer \$\{esc\(t\.value\)\}"/);
  const bad = [...s.matchAll(/<(?:a|button)\b([^>]*)>✕<\/(?:a|button)>/g)].filter(m => !/\baria-label=/.test(m[1]));
  assert.deepEqual(bad, []);
});

test("cartes sélectionnables (.pcard) : helper selectCard, aria-pressed, groupes nommés et contenu phrasé uniquement", () => {
  const s = fs.readFileSync("web/app.js", "utf8");
  assert.match(s, /function selectCard\(/);
  assert.match(s, /<button type="button" class="pcard\$\{pressed \? " on" : ""\}\$\{cls \? " " \+ cls : ""\}" aria-pressed="\$\{pressed\}"/);
  const rawPcardButtons = [...s.matchAll(/<button\b[^>]*class="[^"]*\bpcard\b[^"]*"[^>]*>([\s\S]*?)<\/button>/g)];
  assert.equal(rawPcardButtons.length, 1, "seul selectCard doit émettre un bouton .pcard");
  for (const m of rawPcardButtons) {
    assert.doesNotMatch(m[1], /<(?:h[1-6]|div|p)\b/i);
  }
  const provs = [...s.matchAll(/<div class="prov"([^>]*)>/g)];
  assert.equal(provs.length, 3);
  for (const m of provs) {
    assert.match(m[1], /\brole="group"/);
    assert.match(m[1], /\baria-label="[^"]+"/);
  }
});

test("panneaux repliables : helper toggleDisclosure, aria-expanded et aria-controls sur validate-at, acc-toggle et camp-new", () => {
  const s = fs.readFileSync("web/app.js", "utf8");
  assert.match(s, /function toggleDisclosure\(/);
  assert.match(s, /<button type="button"[^>]*data-act="validate-at"[^>]*aria-expanded="false"[^>]*aria-controls="at-box-\$\{esc\(p\.id\)\}"/);
  assert.match(s, /<div id="at-box-\$\{esc\(p\.id\)\}"/);
  const accToggles = [...s.matchAll(/<button type="button"[^>]*data-act="acc-toggle"[^>]*aria-expanded="false"[^>]*aria-controls="acc-body-\$\{esc\(a\.name\)\}"/g)];
  assert.equal(accToggles.length, 2);
  const accBodies = [...s.matchAll(/<div id="acc-body-\$\{esc\(a\.name\)\}" class="acc-body hidden">/g)];
  assert.equal(accBodies.length, 2);
  assert.match(s, /<button type="button"[^>]*data-act="camp-new"[^>]*aria-expanded="false"[^>]*aria-controls="camp-new"/);
  assert.match(s, /<div id="camp-new" class="hidden"><\/div>/);
  assert.match(s, /"validate-at"\(b\) \{[^}]*toggleDisclosure\(b\)/);
  assert.match(s, /"acc-toggle"\(b\) \{\s*toggleDisclosure\(b\)/);
  assert.match(s, /"camp-new"\(b\) \{[^}]*toggleDisclosure\(b\)/);
});

test("calendrier et file : aucun conteneur .ev/.qrow focalisable, listes sémantiques role=list/listitem", () => {
  const s = fs.readFileSync("web/app.js", "utf8");
  assert.doesNotMatch(s, /class="ev[^"]*"[^>]*tabindex="0"/);
  assert.doesNotMatch(s, /class="qrow"[^>]*tabindex="0"/);
  assert.doesNotMatch(s, /tabindex="0"[^>]*class="qrow"/);
  assert.doesNotMatch(s, /\[data-drag=planned\]\[tabindex\]/);
  assert.match(s, /class="day-evs" role="list" aria-label="/);
  assert.match(s, /data-dropqueue role="list" aria-label="File de publication"/);
  assert.match(s, /<div role="listitem" class="ev/);
  assert.match(s, /<div role="listitem" draggable="true" data-drag="planned"[^>]*class="qrow"/);
});

test("barres segmentées (.seg) : helper segGroup avec role=group, aria-label et aria-pressed sur les 9 groupes", () => {
  const s = fs.readFileSync("web/app.js", "utf8");
  assert.match(s, /function segGroup\(/);
  assert.match(s, /role="group" aria-label="\$\{esc\(label\)\}"/);
  assert.match(s, /<button type="button"[^>]*aria-pressed="\$\{on\}"/);
  assert.doesNotMatch(s, /<div class="seg\b/);
  const calls = [...s.matchAll(/\bsegGroup\("([^"]+)"/g)];
  assert.equal(calls.length, 9);
});

test("indicateur IA (.aipill) : .dot décoratif, statut textuel visible et style non-couleur sur .dot.off", () => {
  const s = fs.readFileSync("web/app.js", "utf8");
  const appCss = fs.readFileSync("web/app.css", "utf8");
  assert.match(s, /<button type="button" class="aipill"/);
  assert.match(s, /<span class="dot\$\{aiOff \? " off" : ""\}" aria-hidden="true"><\/span>/);
  assert.match(s, /aiStatus = aiOff \? "Indisponible" : "Disponible"/);
  assert.match(appCss, /\.dot\.off\{[^}]*border:/);
});

test("tableaux de données : en-têtes <thead>/<th> sur Règles apprises et Journal, et <th> sur chaque <table> (KIN-1168)", () => {
  const s = fs.readFileSync("web/app.js", "utf8");
  const rulesThead = s.match(/<thead><tr><th>Portée<\/th><th>Règle<\/th><th>Actions<\/th><\/tr><\/thead><tbody>/g) || [];
  assert.equal(rulesThead.length, 2);
  assert.match(s, /<thead><tr><th>Date<\/th><th>Niveau<\/th><th>Message<\/th><\/tr><\/thead><tbody>/);
  const tablesWithoutTh = [...s.matchAll(/<table\b[^>]*>([\s\S]*?)<\/table>/g)].filter(m => !/<th\b/.test(m[1]));
  assert.deepEqual(tablesWithoutTh, []);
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
  assert.match(appCss, /\.link-btn\.rm-x\{[^}]*min-width:24px[^}]*min-height:24px/);
  assert.match(appCss, /\.link-btn\.x-muted\{[^}]*min-width:24px[^}]*min-height:24px/);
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
  assert.match(s, /<th scope="col">Date<\/th><th scope="col">Post<\/th><th scope="col" class="num">Vues<\/th>/);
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
