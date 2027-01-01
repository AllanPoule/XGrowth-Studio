// Calcul du ratio de contraste WCAG 2.x des couleurs de texte (>= 4,5:1),
// des contrôles/graphiques non textuels (>= 3,0:1) de web/brand.css,
// et vérification qu'aucun conteneur de contenu n'abaisse l'opacité sous 1.
// Usage : node scripts/contrast.js  (code de sortie 1 en cas d'échec)
const fs = require("fs"), path = require("path");
const css = fs.readFileSync(path.join(__dirname, "../web/brand.css"), "utf8");
const appJs = fs.readFileSync(path.join(__dirname, "../web/app.js"), "utf8");
const appCss = fs.readFileSync(path.join(__dirname, "../web/app.css"), "utf8");
// Opacité d'un bouton en attente qui a le focus : elle s'applique aussi à l'anneau (outline).
const waitOpacity = () => {
  const own = appCss.match(/\.btn\[aria-disabled="true"\]:focus-visible\{[^}]*?opacity:([\d.]+)/);
  const base = appCss.match(/\.btn\[aria-disabled="true"\]\{[^}]*?opacity:([\d.]+)/);
  return Number((own || base || [0, 1])[1]);
};
const block = (re) => css.match(re)[1];
const themes = {
  sombre: block(/:root\s*\{([^}]*)\}/),
  clair: block(/:root\[data-theme="light"\]\s*\{([^}]*)\}/),
};
const parse = (b, n) => { const m = b.match(new RegExp("--" + n + ":([^;]+);")); return m && m[1].trim(); };
const rgb = (s) => {
  if (!s) throw new Error("Token CSS manquant");
  if (s[0] === "#") { let h = s.slice(1); if (h.length === 3) h = [...h].map(c => c + c).join(""); return [0, 2, 4].map(i => parseInt(h.substr(i, 2), 16)).concat(1); }
  const m = s.match(/rgba?\(([^)]+)\)/)[1].split(",").map(Number); return [m[0], m[1], m[2], m[3] ?? 1];
};
const over = (f, b) => [0, 1, 2].map(i => f[i] * f[3] + b[i] * (1 - f[3]));
const lum = (c) => { const [r, g, b] = c.map(v => { v /= 255; return v <= .03928 ? v / 12.92 : Math.pow((v + .055) / 1.055, 2.4) }); return .2126 * r + .7152 * g + .0722 * b };
const ratio = (a, b) => { const [x, y] = [lum(a), lum(b)].sort((p, q) => q - p); return (x + .05) / (y + .05) };
let fail = 0;
console.log("thème | type | couleur | fond | ratio | seuil");
for (const [t, b] of Object.entries(themes)) {
  const v = (n) => {
    const raw = parse(b, n);
    if (!raw) throw new Error(`Token --${n} manquant dans le thème ${t}`);
    return rgb(raw);
  };
  const solid = (n) => v(n).slice(0, 3);
  const white = rgb("#ffffff").slice(0, 3);
  const cases = [];
  for (const base of ["bg", "panel", "panel2"]) {
    cases.push(["texte", 4.5, "--ok", "--okbg sur --" + base, solid("ok"), over(v("okbg"), solid(base))]);
    cases.push(["texte", 4.5, "--warn", "--warnbg sur --" + base, solid("warn"), over(v("warnbg"), solid(base))]);
    cases.push(["texte", 4.5, "--bad", "--badbg sur --" + base, solid("bad"), over(v("badbg"), solid(base))]);
  }
  for (const base of ["panel", "panel2"]) {
    cases.push(["texte", 4.5, "--a2", "--" + base, solid("a2"), solid(base)]);
    cases.push(["texte", 4.5, "--muted", "--okbg sur --" + base, solid("muted"), over(v("okbg"), solid(base))]);
    const twWhyBg = over(v("okbg"), solid(base));
    cases.push(["texte", 4.5, "--ink (.tw-why ins)", "--okbg sur --okbg sur --" + base, solid("ink"), over(v("okbg"), twWhyBg)]);
    cases.push(["texte", 4.5, "--ink (.tw-why del)", "--badbg sur --okbg sur --" + base, solid("ink"), over(v("badbg"), twWhyBg)]);
  }
  for (const base of ["bg", "bg2", "panel", "panel2"]) {
    cases.push(["texte", 4.5, "--faint", "--" + base, solid("faint"), solid(base)]);
    cases.push(["texte", 4.5, "--muted", "--" + base, solid("muted"), solid(base)]);
    cases.push(["texte", 4.5, "--bad", "--" + base, solid("bad"), solid(base)]);
  }
  for (const base of ["bg", "bg2", "panel", "panel2"]) {
    cases.push(["non-texte", 3.0, "--control-border", "--" + base, solid("control-border"), solid(base)]);
    cases.push(["non-texte", 3.0, "--toggle-track-off", "--" + base, solid("toggle-track-off"), solid(base)]);
    cases.push(["non-texte", 3.0, "--a1", "--" + base, solid("a1"), solid(base)]);
    cases.push(["non-texte", 3.0, "--chart-start", "--" + base, solid("chart-start"), solid(base)]);
    cases.push(["non-texte", 3.0, "--chart-end", "--" + base, solid("chart-end"), solid(base)]);
  }
  // indicateur d'onglet actif (.seg button.on) : bordure --a2 sur --bg2 et --panel2
  for (const base of ["bg2", "panel2"]) {
    cases.push(["non-texte", 3.0, "--a2", "--" + base + " (.seg button.on)", solid("a2"), solid(base)]);
  }
  // zone de dépôt d'image : posée sur .tw-why (--okbg), dans une carte .tweet (--panel)
  cases.push(["non-texte", 3.0, "--control-border", "--okbg sur --panel (dépôt d'image)", solid("control-border"), over(v("okbg"), solid("panel"))]);
  // anneau de focus d'un bouton en attente
  const op = waitOpacity();
  for (const base of ["bg", "bg2", "panel", "panel2"]) {
    cases.push(["non-texte", 3.0, "--a1 à " + op, "--" + base + " (focus en attente)", over([...solid("a1"), op], solid(base)), solid(base)]);
  }
  cases.push(["non-texte", 3.0, "--toggle-track-off", "#ffffff", solid("toggle-track-off"), white]);
  cases.push(["non-texte", 3.0, "--toggle-thumb-on", "--a1", solid("toggle-thumb-on"), solid("a1")]);
  for (const [kind, min, n, bgName, fg, bg] of cases) {
    const r = ratio(fg, bg); if (r < min) fail = 1;
    console.log(`${t} | ${kind} | ${n} | ${bgName} | ${r.toFixed(2)}:1 | >=${min.toFixed(1)}:1${r < min ? "  ÉCHEC" : ""}`);
  }
}
const hardcodedStops = appJs.match(/stop-color\s*=\s*["']#(?:c7f586|75dec1)["']/gi) || [];
if (hardcodedStops.length) {
  fail = 1;
  console.log(`app.js | svg | stop-color codé en dur détecté (${hardcodedStops.join(", ")})  ÉCHEC`);
} else {
  console.log("app.js | svg | aucun stop-color #c7f586/#75dec1 codé en dur | OK");
}

// Vérifie qu'aucun conteneur de contenu (.icard, .pcard, .card, .fb et variantes) n'applique opacity < 1.
const CONTAINER_RE = /(?:^|\.)(?:icard|pcard|card|fb)(?:$|[-.:[])/;
const isContentContainer = (sel) => {
  const leaf = sel.trim().split(/[\s>+~]+/).pop() || "";
  if (!leaf || /::?(?:before|after)\b/.test(leaf)) return false;
  return CONTAINER_RE.test(leaf);
};
function collectRules(src, out = []) {
  const clean = src.replace(/\/\*[\s\S]*?\*\//g, "");
  let i = 0;
  while (i < clean.length) {
    const open = clean.indexOf("{", i);
    if (open === -1) break;
    const header = clean.slice(i, open).trim();
    let depth = 1, j = open + 1;
    while (j < clean.length && depth > 0) {
      if (clean[j] === "{") depth++;
      else if (clean[j] === "}") depth--;
      j++;
    }
    const body = clean.slice(open + 1, j - 1);
    if (/^@(?:-\w+-)?keyframes\b/i.test(header)) {
      // ignorer les étapes d'animation
    } else if (/^@/.test(header)) {
      collectRules(body, out);
    } else if (header) {
      out.push({ selectors: header.split(",").map(s => s.trim()).filter(Boolean), body });
    }
    i = j;
  }
  return out;
}
const INTERACTIVE_BORDER_RE = /^\.(?:aipill|pcard|seg)(?:$|[.:[])/;
const isInteractiveControl = (sel) => {
  const leaf = sel.trim().split(/[\s>+~]+/).pop() || "";
  if (!leaf || /::?(?:before|after)\b/.test(leaf)) return false;
  return INTERACTIVE_BORDER_RE.test(leaf);
};
const isRestingLinkClass = (sel) => {
  const leaf = sel.trim().split(/[\s>+~]+/).pop() || "";
  return leaf === ".post-link" || leaf === ".link-btn";
};
let linkBtnUnderlined = false;
for (const rel of ["web/app.css", "web/brand.css"]) {
  const src = fs.readFileSync(path.join(__dirname, "..", rel), "utf8");
  for (const { selectors, body } of collectRules(src)) {
    for (const m of body.matchAll(/(?:^|;)\s*opacity\s*:\s*([0-9]*\.?[0-9]+)\s*(%?)/gi)) {
      const val = parseFloat(m[1]) / (m[2] === "%" ? 100 : 1);
      if (val < 1) {
        for (const sel of selectors) {
          if (isContentContainer(sel)) {
            fail = 1;
            console.log(`${rel} | ${sel} | opacity:${m[1]}${m[2]} | ÉCHEC (opacité conteneur < 1)`);
          }
        }
      }
    }
    if (/(?:^|;)\s*border(?:-(?:top|right|bottom|left))?(?:-color)?\s*:[^;]*var\(\s*--line2?\s*\)/i.test(body)) {
      for (const sel of selectors) {
        if (isInteractiveControl(sel)) {
          fail = 1;
          console.log(`${rel} | ${sel} | bordure var(--line/--line2) | ÉCHEC (bordure de contrôle < 3:1)`);
        }
      }
    }
    for (const sel of selectors) {
      if (!isRestingLinkClass(sel)) continue;
      if (/(?:^|;)\s*text-decoration(?:-line)?\s*:\s*none\b/i.test(body)) {
        fail = 1;
        console.log(`${rel} | ${sel} | text-decoration:none | ÉCHEC (lien sans soulignement au repos)`);
      }
      if (sel.trim().split(/[\s>+~]+/).pop() === ".link-btn" && /(?:^|;)\s*text-decoration(?:-line)?\s*:\s*underline\b/i.test(body)) {
        linkBtnUnderlined = true;
      }
    }
  }
}
if (!linkBtnUnderlined) {
  fail = 1;
  console.log("web/app.css | .link-btn | text-decoration:underline manquant | ÉCHEC (lien-bouton sans soulignement au repos)");
}
process.exit(fail);
