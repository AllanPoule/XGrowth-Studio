// Calcul du ratio de contraste WCAG 2.x des couleurs d'état de web/brand.css.
// Usage : node scripts/contrast.js  (code de sortie 1 si un ratio < 4,5:1)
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
process.exit(fail);
