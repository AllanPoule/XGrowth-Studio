// Calcul du ratio de contraste WCAG 2.x des couleurs de texte (>= 4,5:1)
// et des contrôles/graphiques non textuels (>= 3,0:1) de web/brand.css.
// Usage : node scripts/contrast.js  (code de sortie 1 en cas d'échec)
const fs = require("fs"), path = require("path");
const css = fs.readFileSync(path.join(__dirname, "../web/brand.css"), "utf8");
const appJs = fs.readFileSync(path.join(__dirname, "../web/app.js"), "utf8");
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
process.exit(fail);
