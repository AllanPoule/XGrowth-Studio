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

test("boutons icône ✕ : nom accessible présent y compris sur ob-unwatch (KIN-1168)", () => {
  const s = fs.readFileSync("web/app.js", "utf8");
  assert.match(s, /data-act="ob-unwatch"[^>]*title="Retirer"[^>]*aria-label="Retirer \$\{esc\(t\.value\)\}"/);
  const all = [...s.matchAll(/<(\w+)\b([^>]*)>✕<\/\1>/g)];
  assert.equal(all.length, 3);
  assert.deepEqual(all.filter(m => m[1] !== "button" || !/\baria-label=/.test(m[2])), []);
});

test("tableaux de données : en-têtes <thead>/<th> sur Règles apprises et Journal, et <th> sur chaque <table> (KIN-1168)", () => {
  const s = fs.readFileSync("web/app.js", "utf8");
  const rulesThead = s.match(/<thead><tr><th scope="col">Portée<\/th><th scope="col">Règle<\/th><th scope="col">Actions<\/th><\/tr><\/thead><tbody>/g) || [];
  assert.equal(rulesThead.length, 2);
  assert.match(s, /<thead><tr><th scope="col">Date<\/th><th scope="col">Niveau<\/th><th scope="col">Message<\/th><\/tr><\/thead><tbody>/);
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

test('WCAG 3.3.2 / 1.3.1 : aucun champ relié à <label class="l"> ne porte aria-label dans web/app.js', () => {
  const src = fs.readFileSync("web/app.js", "utf8");
  const readOpenTag = (s, start) => {
    let i = start, depth = 0;
    while (i < s.length) {
      if (s[i] === "$" && s[i + 1] === "{") { depth++; i += 2; continue }
      if (depth > 0) {
        if (s[i] === "{") depth++;
        else if (s[i] === "}") depth--;
        i++; continue;
      }
      if (s[i] === ">") break;
      i++;
    }
    return s.slice(start, i + 1);
  };
  const bad = [];
  for (const m of src.matchAll(/<label\b([^>]*)>([\s\S]*?)<\/label>/g)) {
    const cls = (/class="([^"]*)"/.exec(m[1]) || [, ""])[1].split(/\s+/);
    if (!cls.includes("l")) continue;
    const forM = /\bfor="([^"]+)"/.exec(m[1]);
    const line = src.slice(0, m.index).split("\n").length;
    if (forM) {
      const id = forM[1].replace(/[.*+?^${}()|[\]\\]/g, "\\$&");
      const target = new RegExp(`<(?:input|select|textarea)\\b[^>]*\\bid="${id}"`).exec(src);
      if (target) {
        const tag = readOpenTag(src, target.index);
        if (/\baria-label=/.test(tag)) bad.push(`L${line} (for="${forM[1]}") : ${m[2].trim()}`);
      }
      continue;
    }
    const afterStart = m.index + m[0].length;
    const nextM = /^\s*<(input(?![^>]*type="hidden")|select|textarea)\b/.exec(src.slice(afterStart));
    if (!nextM) continue;
    const tag = readOpenTag(src, afterStart + nextM[0].indexOf("<"));
    if (/\baria-label=/.test(tag)) bad.push(`L${line} : ${m[2].trim()}`);
  }
  assert.deepEqual(bad, []);
});

test("WCAG 3.3.2 : typeRow() associe des <label> visibles par for/id à label, goal et share", () => {
  const appJs = fs.readFileSync("web/app.js", "utf8");
  const appCss = fs.readFileSync("web/app.css", "utf8");
  const fnM = /function typeRow\(t = \{\}\) \{[\s\S]*?\n\}/.exec(appJs);
  assert.ok(fnM, "typeRow() introuvable");
  const body = fnM[0];
  assert.match(body, /<label class="l l-m0" for="pt-label-\$\{n\}">Libellé<\/label><input id="pt-label-\$\{n\}" data-f="label"/);
  assert.match(body, /<label class="l l-m0" for="pt-goal-\$\{n\}">Effet recherché<\/label><input id="pt-goal-\$\{n\}" data-f="goal"/);
  assert.match(body, /<label class="l l-m0" for="pt-share-\$\{n\}">Part<\/label><span class="share"><input id="pt-share-\$\{n\}" data-f="share"/);
  for (const field of ["label", "goal", "share"]) {
    const tag = new RegExp(`<input[^>]*data-f="${field}"[^>]*>`).exec(body);
    assert.ok(tag, `champ data-f="${field}" introuvable dans typeRow()`);
    assert.doesNotMatch(tag[0], /\baria-label=/);
  }
  assert.match(appCss, /\.ptype-head\{[^}]*align-items:end/);
  assert.match(appCss, /@media \(max-width:640px\)\{\.ptype-head\{[^}]*\}\.ptype-head \.ptype-goal\{grid-column:1\/-1;order:3\}\}/);
});

test('WCAG 1.3.5 : autocomplete="name" présent sur #who (vQueue, vComments) et #owho (onboarding s4)', () => {
  const s = fs.readFileSync("web/app.js", "utf8");
  const inputs = [...s.matchAll(/<input\b[^>]*\bid="(who|owho)"[^>]*>/g)];
  assert.equal(inputs.length, 3, "attendu 2 champs #who et 1 champ #owho");
  assert.equal(inputs.filter(m => m[1] === "who").length, 2);
  assert.equal(inputs.filter(m => m[1] === "owho").length, 1);
  for (const m of inputs) {
    assert.match(m[0], /\bautocomplete="name"/, `autocomplete="name" manquant sur : ${m[0]}`);
  }
});
