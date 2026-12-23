// Calcul du ratio de contraste WCAG 2.x des couleurs de web/brand.css
// et vérification qu'aucun conteneur de contenu n'abaisse l'opacité sous 1.
// Usage : node scripts/contrast.js  (code de sortie 1 si un ratio < 4,5:1 ou opacité conteneur < 1)
const fs = require("fs"), path = require("path");
const css = fs.readFileSync(path.join(__dirname, "../web/brand.css"), "utf8");
const block = (re) => css.match(re)[1];
const themes = {
  sombre: block(/:root\s*\{([^}]*)\}/),
  clair: block(/:root\[data-theme="light"\]\s*\{([^}]*)\}/),
};
const parse = (b, n) => { const m = b.match(new RegExp("--" + n + ":([^;]+);")); return m && m[1].trim(); };
const rgb = (s) => {
  if (s[0] === "#") { let h = s.slice(1); if (h.length === 3) h = [...h].map(c => c + c).join(""); return [0, 2, 4].map(i => parseInt(h.substr(i, 2), 16)).concat(1); }
  const m = s.match(/rgba?\(([^)]+)\)/)[1].split(",").map(Number); return [m[0], m[1], m[2], m[3] ?? 1];
};
const over = (f, b) => [0, 1, 2].map(i => f[i] * f[3] + b[i] * (1 - f[3]));
const lum = (c) => { const [r, g, b] = c.map(v => { v /= 255; return v <= .03928 ? v / 12.92 : Math.pow((v + .055) / 1.055, 2.4) }); return .2126 * r + .7152 * g + .0722 * b };
const ratio = (a, b) => { const [x, y] = [lum(a), lum(b)].sort((p, q) => q - p); return (x + .05) / (y + .05) };
let fail = 0;
console.log("thème | couleur | fond | ratio");
for (const [t, b] of Object.entries(themes)) {
  const v = (n) => rgb(parse(b, n));
  const solid = (n) => v(n).slice(0, 3);
  const cases = [];
  for (const base of ["bg", "panel", "panel2"]) {
    cases.push(["--ok", "--okbg sur --" + base, solid("ok"), over(v("okbg"), solid(base))]);
    cases.push(["--warn", "--warnbg sur --" + base, solid("warn"), over(v("warnbg"), solid(base))]);
    cases.push(["--bad", "--badbg sur --" + base, solid("bad"), over(v("badbg"), solid(base))]);
  }
  for (const base of ["panel", "panel2"]) {
    cases.push(["--a2", "--" + base, solid("a2"), solid(base)]);
    cases.push(["--muted", "--okbg sur --" + base, solid("muted"), over(v("okbg"), solid(base))]);
  }
  for (const base of ["bg", "bg2", "panel", "panel2"]) {
    cases.push(["--faint", "--" + base, solid("faint"), solid(base)]);
    cases.push(["--muted", "--" + base, solid("muted"), solid(base)]);
    cases.push(["--bad", "--" + base, solid("bad"), solid(base)]);
  }
  for (const [n, bgName, fg, bg] of cases) {
    const r = ratio(fg, bg); if (r < 4.5) fail = 1;
    console.log(`${t} | ${n} | ${bgName} | ${r.toFixed(2)}:1${r < 4.5 ? "  ÉCHEC" : ""}`);
  }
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
  }
}
process.exit(fail);
