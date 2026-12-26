"use strict";
/* XGrowth Studio — dates dans le fuseau d'un compte (aucune dépendance).
   Le serveur programme dans le fuseau du compte : le navigateur ne doit jamais
   deviner les jours ni les heures avec son propre fuseau. Les jours sont des
   chaînes « AAAA-MM-JJ » ; seul Intl convertit un instant en jour ou en heure. */
(function (root) {
  // Créer un format Intl coûte bien plus que s'en servir : un seul par langue et par options.
  const fmtCache = new Map();
  function format(lang, opts) {
    const k = lang + JSON.stringify(opts);
    let f = fmtCache.get(k);
    if (!f) fmtCache.set(k, f = new Intl.DateTimeFormat(lang, opts));
    return f;
  }
  // Le fuseau du navigateur peut changer page ouverte (voyage) : lu une fois par traitement, jamais gardé au-delà.
  const validZone = z => { try { return !!z && !!format("fr-FR", { timeZone: z }) } catch { return false } };
  let zoneNow = "";
  function browserZone() {
    if (!zoneNow) {
      const z = Intl.DateTimeFormat().resolvedOptions().timeZone;
      zoneNow = validZone(z) ? z : "UTC";
      Promise.resolve().then(() => { zoneNow = "" });
    }
    return zoneNow;
  }
  // fuseau d'un compte ; comme le serveur, celui de la machine à défaut
  const zoneOf = a => a && validZone(a.timezone) ? a.timezone : browserZone();

  function parts(t, zone, opts) {
    const f = format("en-CA", { timeZone: zone, hourCycle: "h23", ...opts });
    const o = {};
    for (const p of f.formatToParts(new Date(t))) o[p.type] = p.value;
    return o;
  }
  // jour civil de l'instant t dans le fuseau
  const dayKeyIn = (t, zone) => { const p = parts(t, zone, { year: "numeric", month: "2-digit", day: "2-digit" }); return `${p.year}-${p.month}-${p.day}` };
  // heure « HH:MM » de l'instant t dans le fuseau
  const timeIn = (t, zone) => { const p = parts(t, zone, { hour: "2-digit", minute: "2-digit" }); return `${p.hour}:${p.minute}` };

  const keyToUTC = k => { const [y, m, d] = k.split("-").map(Number); return Date.UTC(y, m - 1, d) };
  const addDays = (k, n) => new Date(keyToUTC(k) + n * 86400000).toISOString().slice(0, 10);
  // lundi de la semaine du jour k (lundi = 0)
  const mondayOf = k => addDays(k, -((new Date(keyToUTC(k)).getUTCDay() + 6) % 7));
  // les sept jours (lundi → dimanche) de la semaine décalée de offset semaines
  const weekDays = (todayKey, offset = 0) => { const m = addDays(mondayOf(todayKey), 7 * offset); return [...Array(7)].map((_, i) => addDays(m, i)) };
  const dayLabel = k => format("fr-FR", { timeZone: "UTC", weekday: "short" }).format(keyToUTC(k));
  const dayNum = k => +k.slice(8);
  // « Europe/Paris (UTC+1) » à l'instant t : l'écart change avec l'heure d'été
  function zoneLabel(zone, t = Date.now()) {
    const n = format("fr-FR", { timeZone: zone, timeZoneName: "shortOffset" }).formatToParts(new Date(t)).find(p => p.type === "timeZoneName")?.value || "";
    return `${zone} (${n.replace("GMT", "UTC")})`;
  }

  const api = { format, browserZone, zoneOf, dayKeyIn, timeIn, addDays, mondayOf, weekDays, dayLabel, dayNum, zoneLabel };
  if (typeof module !== "undefined" && module.exports) module.exports = api; else root.TZ = api;
})(typeof window !== "undefined" ? window : globalThis);
