"use strict";
/* XGrowth Studio — application web (aucune dépendance). */

// ------------------------------------------------------------------ utilitaires
const $ = (s, r = document) => r.querySelector(s);
const $$ = (s, r = document) => [...r.querySelectorAll(s)];
const esc = s => String(s ?? "").replace(/[&<>"']/g, c => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;" }[c]));
const safeURL = u => { const s = String(u ?? "").trim(); return /^https?:\/\//i.test(s) ? s : "" };
const store = {
  get(k, d) { try { const v = localStorage.getItem("xg." + k); return v === null ? d : v } catch { return d } },
  set(k, v) { try { localStorage.setItem("xg." + k, v) } catch {} },
};
const len = s => [...(s || "")].length;

// Relie chaque libellé label.l à l'élément de champ qui le suit immédiatement (id + for) : un clic
// sur le libellé place le curseur dans le champ. Les cas particuliers portent leur for/id en dur.
let labelSeq = 0;
function linkLabels(root) {
  for (const lb of root.querySelectorAll("label.l:not([for])")) {
    if (lb.querySelector("input,select,textarea")) continue; // champ imbriqué
    const c = lb.nextElementSibling;
    if (!c || !c.matches("input:not([type=hidden]),select,textarea")) continue;
    if (!c.id) c.id = "fld-" + (++labelSeq);
    lb.htmlFor = c.id;
  }
}
// Champ avec son libellé visible au-dessus.
const field = (id, label, control, cls = "") => `<div class="field-col${cls && " " + cls}"><label class="field-lbl" for="${esc(id)}">${label}</label>${control}</div>`;

// Un champ peut porter plusieurs erreurs à la fois (limite de caractères, repères à compléter, saisie manquante).
// Chacune n'ajoute et ne retire que son identifiant ; aria-invalid tombe avec la dernière.
const idList = s => (s || "").split(/\s+/).filter(Boolean);
function markError(el, id, on) {
  const swap = list => { const rest = idList(list).filter(x => x !== id); return on ? [...rest, id] : rest };
  const errs = swap(el.dataset.errs), desc = swap(el.getAttribute("aria-describedby"));
  const put = (k, v) => v ? el.setAttribute(k, v) : el.removeAttribute(k);
  put("data-errs", errs.join(" "));
  put("aria-describedby", desc.join(" "));
  put("aria-invalid", errs.length ? "true" : "");
}
// Saisie manquante ou refusée : le message s'écrit sous le champ, qui prend le focus. Il part dès que le champ change.
const fieldErrors = new Map(); // identifiant du champ → message, pour le reposer après un rendu
function clearFieldError(el) {
  const id = "err-" + el.id;
  if (!idList(el.dataset.errs).includes(id)) return;
  fieldErrors.delete(el.id);
  document.getElementById(id)?.remove();
  markError(el, id, false);
}
function setFieldError(el, msg, { focus = true, alert = true } = {}) {
  const id = "err-" + el.id;
  let box = document.getElementById(id);
  if (!box) {
    box = document.createElement("div");
    box.id = id;
    box.className = "tw-err";
    if (alert) box.setAttribute("role", "alert");
    el.insertAdjacentElement("afterend", box);
  }
  box.textContent = msg;
  fieldErrors.set(el.id, msg);
  markError(el, id, true);
  if (focus) el.focus();
}
// Un rendu redessine les champs : les erreurs encore ouvertes reviennent, sans être annoncées une seconde fois.
// Celle d'un champ qui n'est plus à l'écran est oubliée.
function restoreFieldErrors() {
  for (const [id, msg] of [...fieldErrors]) {
    const el = document.getElementById(id);
    if (!el) { fieldErrors.delete(id); continue }
    const box = el.closest("[data-at]");
    if (box?.classList.contains("hidden")) toggleDisclosure($(`[aria-controls="${CSS.escape(box.id)}"]`));
    setFieldError(el, msg, { focus: false, alert: false });
  }
}
for (const ev of ["input", "change"]) document.addEventListener(ev, e => { if (e.target?.id && e.target.dataset?.errs) clearFieldError(e.target) });

// Les écrans se rendent tous dans #root : on n'observe que ce conteneur, pas le document.
{ const root = document.getElementById("root"); if (root) new MutationObserver(() => linkLabels(root)).observe(root, { childList: true, subtree: true }); }

const I = {
  logo: '<img src="/favicon.svg" alt="" draggable="false">',
  home: '<svg aria-hidden="true" focusable="false" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M3 10.5 12 3l9 7.5V20a1 1 0 0 1-1 1h-5v-6H9v6H4a1 1 0 0 1-1-1z"/></svg>',
  inbox: '<svg aria-hidden="true" focusable="false" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M22 12h-6l-2 3h-4l-2-3H2"/><path d="M5.5 5h13L22 12v6a2 2 0 0 1-2 2H4a2 2 0 0 1-2-2v-6z"/></svg>',
  pen: '<svg aria-hidden="true" focusable="false" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M12 20h9"/><path d="M16.5 3.5a2.1 2.1 0 0 1 3 3L7 19l-4 1 1-4z"/></svg>',
  cal: '<svg aria-hidden="true" focusable="false" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><rect x="3" y="4" width="18" height="17" rx="2"/><path d="M16 2v4M8 2v4M3 10h18"/></svg>',
  radar: '<svg aria-hidden="true" focusable="false" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><circle cx="12" cy="12" r="9"/><circle cx="12" cy="12" r="5"/><path d="m12 12 6-6"/></svg>',
  chart: '<svg aria-hidden="true" focusable="false" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M3 3v18h18"/><path d="m7 15 4-4 3 3 6-6"/></svg>',
  gear: '<svg aria-hidden="true" focusable="false" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><circle cx="12" cy="12" r="3"/><path d="M19.4 15a1.7 1.7 0 0 0 .3 1.8l.1.1a2 2 0 1 1-2.8 2.8l-.1-.1a1.7 1.7 0 0 0-1.8-.3 1.7 1.7 0 0 0-1 1.5V21a2 2 0 1 1-4 0v-.1a1.7 1.7 0 0 0-1.1-1.5 1.7 1.7 0 0 0-1.8.3l-.1.1a2 2 0 1 1-2.8-2.8l.1-.1a1.7 1.7 0 0 0 .3-1.8 1.7 1.7 0 0 0-1.5-1H3a2 2 0 1 1 0-4h.1a1.7 1.7 0 0 0 1.5-1.1 1.7 1.7 0 0 0-.3-1.8l-.1-.1a2 2 0 1 1 2.8-2.8l.1.1a1.7 1.7 0 0 0 1.8.3H9a1.7 1.7 0 0 0 1-1.5V3a2 2 0 1 1 4 0v.1a1.7 1.7 0 0 0 1 1.5 1.7 1.7 0 0 0 1.8-.3l.1-.1a2 2 0 1 1 2.8 2.8l-.1.1a1.7 1.7 0 0 0-.3 1.8V9a1.7 1.7 0 0 0 1.5 1H21a2 2 0 1 1 0 4h-.1a1.7 1.7 0 0 0-1.5 1z"/></svg>',
  spark: '<svg aria-hidden="true" focusable="false" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="m12 3 1.9 5.8L20 11l-6.1 2.2L12 19l-1.9-5.8L4 11l6.1-2.2z"/><path d="M19 3v4M17 5h4"/></svg>',
  check: '<svg aria-hidden="true" focusable="false" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="3" stroke-linecap="round" stroke-linejoin="round"><path d="M20 6 9 17l-5-5"/></svg>',
  x: '<svg aria-hidden="true" focusable="false" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.4" stroke-linecap="round"><path d="M18 6 6 18M6 6l12 12"/></svg>',
  send: '<svg aria-hidden="true" focusable="false" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="m22 2-7 20-4-9-9-4z"/><path d="M22 2 11 13"/></svg>',
  clock: '<svg aria-hidden="true" focusable="false" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round"><circle cx="12" cy="12" r="9"/><path d="M12 7v5l3 2"/></svg>',
  reply: '<svg aria-hidden="true" focusable="false" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M9 17 4 12l5-5"/><path d="M20 18v-2a4 4 0 0 0-4-4H4"/></svg>',
  quote: '<svg aria-hidden="true" focusable="false" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="m17 2 4 4-4 4"/><path d="M3 11v-1a4 4 0 0 1 4-4h14M7 22l-4-4 4-4"/><path d="M21 13v1a4 4 0 0 1-4 4H3"/></svg>',
  shield: '<svg aria-hidden="true" focusable="false" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M12 22s8-4 8-10V5l-8-3-8 3v7c0 6 8 10 8 10z"/><path d="m9 12 2 2 4-4"/></svg>',
  alert: '<svg aria-hidden="true" focusable="false" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M10.3 3.9 1.8 18a2 2 0 0 0 1.7 3h17a2 2 0 0 0 1.7-3L13.7 3.9a2 2 0 0 0-3.4 0z"/><path d="M12 9v4M12 17h.01"/></svg>',
  image: '<svg aria-hidden="true" focusable="false" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><rect x="3" y="3" width="18" height="18" rx="2"/><circle cx="9" cy="9" r="2"/><path d="m21 15-5-5L5 21"/></svg>',
  sliders: '<svg aria-hidden="true" focusable="false" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M4 21v-7M4 10V3M12 21v-9M12 8V3M20 21v-5M20 12V3M1 14h6M9 8h6M17 16h6"/></svg>',
  bulb: '<svg aria-hidden="true" focusable="false" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M9 18h6M10 22h4"/><path d="M12 2a7 7 0 0 0-4 12.7c.6.5 1 1.3 1 2.3h6c0-1 .4-1.8 1-2.3A7 7 0 0 0 12 2z"/></svg>',
  refresh: '<svg aria-hidden="true" focusable="false" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M21 12a9 9 0 1 1-2.6-6.4L21 8"/><path d="M21 3v5h-5"/></svg>',
  out: '<svg aria-hidden="true" focusable="false" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M9 21H5a2 2 0 0 1-2-2V5a2 2 0 0 1 2-2h4"/><path d="m16 17 5-5-5-5M21 12H9"/></svg>',
  sun: '<svg aria-hidden="true" focusable="false" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><circle cx="12" cy="12" r="4"/><path d="M12 2v2M12 20v2M4.9 4.9l1.4 1.4M17.7 17.7l1.4 1.4M2 12h2M20 12h2M4.9 19.1l1.4-1.4M17.7 6.3l1.4-1.4"/></svg>',
  auto: '<svg aria-hidden="true" focusable="false" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><circle cx="12" cy="12" r="9"/><path d="M12 3v18a9 9 0 0 0 0-18z" fill="currentColor"/></svg>',
  moon: '<svg aria-hidden="true" focusable="false" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M21 12.8A9 9 0 1 1 11.2 3a7 7 0 0 0 9.8 9.8z"/></svg>',
  arrowR: '<svg aria-hidden="true" focusable="false" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.2" stroke-linecap="round" stroke-linejoin="round"><path d="M5 12h14M13 6l6 6-6 6"/></svg>',
  arrowL: '<svg aria-hidden="true" focusable="false" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.2" stroke-linecap="round" stroke-linejoin="round"><path d="M19 12H5M11 6l-6 6 6 6"/></svg>',
  ext: '<svg aria-hidden="true" focusable="false" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M15 3h6v6M10 14 21 3M18 13v6a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2V8a2 2 0 0 1 2-2h6"/></svg>',
  more: '<svg aria-hidden="true" focusable="false" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><circle cx="5" cy="12" r="1.5" fill="currentColor"/><circle cx="12" cy="12" r="1.5" fill="currentColor"/><circle cx="19" cy="12" r="1.5" fill="currentColor"/></svg>',
  pause: '<svg aria-hidden="true" focusable="false" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><rect x="6" y="4" width="4" height="16" rx="1"/><rect x="14" y="4" width="4" height="16" rx="1"/></svg>',
  play: '<svg aria-hidden="true" focusable="false" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><polygon points="6 4 20 12 6 20 6 4"/></svg>',
};

function icon(name, cls) {
  const svg = I[name] || "";
  if (!cls || !svg.startsWith("<svg ")) return svg;
  return `<svg class="${esc(cls)}" ` + svg.slice(5);
}

function metricGlyph(symbol, label) {
  return `<span aria-hidden="true">${esc(symbol)}</span><span class="sr-only">${esc(label)}</span>`;
}

// AGPL-3.0 : tout utilisateur du service doit pouvoir obtenir le code source.
const SOURCE_URL = "https://github.com/AllanPoule/XGrowth-Studio";

// ------------------------------------------------------------------ état
// état serveur. Un état complet reçu ne remplace S que s'il est affiché aussitôt : la version de base d'une retouche
// vient de S, et un texte resté ancien à l'écran partirait avec la nouvelle version, sans conflit
let S = null;
let P = null;            // fournisseurs d'IA détectés
// textes modifiés non enregistrés, gardés dans le navigateur (un par brouillon) jusqu'à l'enregistrement
const EDIT_KEY = "xg.edit.";
const editBases = Object.create(null);
// brouillon -> { version, open, restored } : version écrite par l'IA, ou restaurée, pendant qu'une frappe était gardée à
// l'écran ; part avec elle
const aiReady = new Map();
const edits = new Proxy({}, {
  set(o, id, v) {
    if (v === undefined) {
      delete o[id];
      delete editBases[id];
      try { localStorage.removeItem(EDIT_KEY + id) } catch {}
      return true;
    }
    o[id] = v;
    if (!(id in editBases)) editBases[id] = S?.posts.find(x => x.id === id)?.version || 0;
    try { localStorage.setItem(EDIT_KEY + id, JSON.stringify({ text: v, base: editBases[id] })) } catch {}
    return true;
  },
  deleteProperty(o, id) { delete o[id]; delete editBases[id]; aiReady.delete(id); try { localStorage.removeItem(EDIT_KEY + id) } catch {} return true },
});
let editsRestored = false;
function restoreEdits() {
  if (editsRestored || !S) return;
  editsRestored = true;
  let changed = false;
  try {
    for (let i = localStorage.length - 1; i >= 0; i--) {
      const k = localStorage.key(i);
      if (!k || !k.startsWith(EDIT_KEY)) continue;
      const id = k.slice(EDIT_KEY.length), p = S.posts.find(x => x.id === id);
      let v; try { v = JSON.parse(localStorage.getItem(k)) } catch {}
      if (!p || !v || typeof v.text !== "string" || v.text === p.text) { localStorage.removeItem(k); continue }
      const base = Number.isFinite(v.base) ? v.base : 0;
      editBases[id] = base;
      edits[id] = v.text;
      changed = true;
      if ((p.version || 0) !== base) setTimeout(() => toast("Un brouillon a changé sur le serveur depuis votre dernière modification : votre texte non enregistré est conservé, vérifiez-le avant d'enregistrer", true), 300);
    }
  } catch {}
  if (changed) render();
}
// préfixe du message ErrStale renvoyé par le serveur (studio.go / server.go:628, HTTP 400)
const STALE_ERR_MSG = "le texte a changé entre-temps";
// enregistre le texte modifié d'un brouillon ; sans modification réelle, n'envoie rien
async function pushEdit(id) {
  const t = edits[id], p = S.posts.find(x => x.id === id);
  if (t === undefined || (p && t === p.text)) { delete edits[id]; return null }
  const version = id in editBases ? editBases[id] : (p?.version || 0);
  try {
    const r = await api(`/api/posts/${id}/edit`, { text: t, version, clear: t.trim() === "" });
    // S suit la réponse, sans rendu : la relève peut être retenue (résultat d'une aide affiché), et la retouche
    // suivante partirait d'une version périmée, refusée à tort. Un changement fait ailleurs garde un autre numéro.
    const i = S?.posts ? S.posts.findIndex(x => x.id === id) : -1;
    if (i >= 0 && r?.id === id && Number.isFinite(r.version)) S.posts[i] = r;
    // tapé pendant la requête : gardé, et la suite part de la version qui vient d'être enregistrée
    if (edits[id] === t) delete edits[id];
    else if (id in edits) {
      if (Number.isFinite(r?.version)) editBases[id] = r.version;
      edits[id] = edits[id]; // réécrit la base dans le navigateur
    }
    return r;
  } catch (err) {
    if (typeof err?.message === "string" && err.message.includes(STALE_ERR_MSG)) {
      let fresh;
      try {
        const next = await freshState();
        fresh = next?.posts?.find(x => x.id === id);
        if (fresh) S = next; // affiché plus bas ; post disparu : ni S ni l'écran ne changent, le texte y reste
      } catch {}
      if (fresh) {
        editBases[id] = fresh.version || 0;
        edits[id] = edits[id] ?? t;
        render();
        throw new Error("Le brouillon a changé sur le serveur : votre texte local est conservé, vérifiez-le puis enregistrez à nouveau pour remplacer la version du serveur.");
      }
    }
    throw err;
  }
}
// Retouche enregistrée, puis action sur le post. Toujours dans la fonction donnée à run() : bouton bloqué dès le clic,
// conflit ou panne affichés, et rien n'est demandé après un échec.
async function pushThen(id, path, body = {}) { await pushEdit(id); return api(`/api/posts/${id}/${path}`, body) }
// Une retouche ne remplace le texte affiché que sur un brouillon : planifié ou publié ailleurs, le post montre son
// vrai texte. La retouche reste dans le navigateur, et l'écran le dit.
const isDraft = p => p.status === "draft" || p.status === "failed";
const shownText = p => isDraft(p) ? edits[p.id] ?? p.text : p.text;
const keptOpen = new Set(); // notes dépliées : un rendu les laisse dépliées
document.addEventListener("toggle", e => {
  const id = e.target.dataset?.kept;
  if (id) keptOpen[e.target.open ? "add" : "delete"](id);
}, true); // « toggle » ne remonte pas : écouté à la descente
function keptEdit(p) {
  const t = edits[p.id];
  if (isDraft(p) || t === undefined || t === p.text) return "";
  return `<details class="tw-why blk kept-edit" data-kept="${esc(p.id)}"${keptOpen.has(p.id) ? " open" : ""}><summary data-id="${esc(p.id)}"><b>Retouche non enregistrée</b> : gardée dans ce navigateur, elle n'est pas dans ce post.</summary><div class="pre-wrap mt-6">${esc(t)}</div>
    <div class="row mt-6"><button type="button" class="btn sm ghost danger" data-act="edit-drop" data-id="${esc(p.id)}" aria-label="${esc(`Abandonner la retouche du post « ${excerpt(p.text)} »`)}">Abandonner la retouche</button></div></details>`;
}
// Frappe gardée alors que l'IA a écrit une nouvelle version, ou qu'une ancienne vient d'être restaurée : la carte le dit et
// montre cette version, sans toucher au champ.
const readyName = id => aiReady.get(id)?.restored ? "la version restaurée" : "la version de l'IA";
const keptMsg = id => `Votre frappe est gardée à l'écran, ${readyName(id)} est prête.`;
// has() d'abord : un brouillon neuf n'a pas de champ version (0 n'est pas envoyé), et undefined === undefined passerait
const aiHidden = p => isDraft(p) && aiReady.has(p.id) && aiReady.get(p.id).version === p.version && edits[p.id] !== undefined && edits[p.id] !== p.text;
function aiKept(p) {
  if (!aiHidden(p)) return "";
  const id = esc(p.id), open = !!aiReady.get(p.id).open;
  return `<div class="tw-why blk"><div class="row"><span>${keptMsg(p.id)}</span><span class="spacer"></span><button type="button" class="btn sm" data-act="ai-show" data-id="${id}" aria-expanded="${open}" aria-controls="ai-${id}">Voir ${readyName(p.id)}</button></div>
    <div id="ai-${id}"${open ? "" : ' class="hidden"'}><div class="sample pre-wrap mt-6">${esc(p.text)}</div>
      <div class="row mt-6"><span class="spacer"></span><button type="button" class="btn sm" data-act="ai-take" data-id="${id}">Remplacer ma frappe</button></div></div></div>`;
}
// Action après laquelle le serveur garde un autre texte, écrit par l'IA ou restauré. Une frappe faite avant ou pendant
// reste dans le champ : le message le dit, aussi quand elle arrive après la réponse, pendant le rechargement.
// seen : le serveur peut rendre le résultat d'une demande déjà traitée. « done » attend alors le texte rechargé, et seen dit
// si c'est bien celui de la réponse. Rechargement en échec : rien n'est annoncé.
async function aiWrite(b, ask, done, { seen, ...opts } = {}) {
  const id = b.dataset.id, typed = r => id in edits && edits[id] !== r.text;
  let told = false, msg = null, current = true;
  const say = p => { told = typed(p); return msg = told ? `${done}. ${keptMsg(id)}` : done };
  if (seen) opts.loaded = p => {
    const post = S.posts.find(x => x.id === id);
    current = post?.version === p.version;
    seen(current);
    if (current) return toast(msg);
    toast("Cette réécriture n'est plus le texte actuel : le brouillon a changé depuis." + (typed(p) ? " Votre frappe est gardée à l'écran." : "")
      + (post && isDraft(post) ? " Votre consigne reste dans son champ : cliquez de nouveau sur « Réécrire » pour l'appliquer au texte actuel." : ""), true);
  };
  const r = await run(b, async () => { const p = await ask(id); aiReady.set(id, { version: p.version, restored: b.dataset.act === "restore" }); return p },
    p => { say(p); return seen ? null : msg }, opts);
  if (!typed(r)) aiReady.delete(id);
  else if (!told && current) toast(keptMsg(id));
}
let busy = false;
let dirty = false;      // formulaire modifié et pas encore enregistré : pas de rafraîchissement automatique
// Un brouillon gardé dans `edits` ne compte pas : un rendu le réaffiche tel quel. Sauf dans « Tout juste écrits »,
// un bloc ajouté après le rendu, qu'un nouveau rendu ferait disparaître.
document.addEventListener("input", e => { if (e.target.closest("#view") && (!(e.target.dataset.edit in edits) || e.target.closest("[data-fresh]"))) dirty = true });
let writes = 0;          // avance au départ et au retour de chaque écriture : une relève partie avant est périmée
let writing = 0;         // écritures en cours
const DOWN_MSG = "Le serveur ne répond pas. Votre texte est conservé : réessayez dans un instant.";
// écriture sans réponse : elle a pu réussir côté serveur, on n'invite donc pas à la relancer
const UNSURE_MSG = "Le serveur n'a pas confirmé l'action. Votre texte est conservé : vérifiez le résultat avant de recommencer.";
const OFFLINE_NOTE = "Le serveur ne répond pas : les données affichées datent. Nouvel essai automatique.";
const USER_PAUSE_NOTE = "Mise à jour automatique en pause.";
let pollFailures = 0;    // relèves en échec d'affilée
let offline = false;     // la mention OFFLINE_NOTE est affichée
let pollPausedMem = false;
function pollPaused() {
  const v = store.get("pollPaused", null);
  return v === null ? pollPausedMem : v === "true";
}
function setPollPaused(on) {
  pollPausedMem = !!on;
  store.set("pollPaused", pollPausedMem ? "true" : "false");
}
const idleNote = () => offline ? OFFLINE_NOTE : pollPaused() ? USER_PAUSE_NOTE : "";
// un état reçu, par la relève ou par une action : retire la mention et le dit une seule fois
function serverBack() {
  pollFailures = 0;
  if (!offline) return;
  offline = false;
  syncNote(idleNote());
  toast("Le serveur répond de nouveau");
}

const PROVIDER_STYLE = {
  "claude-code": { c: "p-claude-code", l: "CC" },
  codex: { c: "p-codex", l: "AI" },
  gemini: { c: "p-gemini", l: "G" },
  anthropic: { c: "p-anthropic", l: "API" },
};

// ------------------------------------------------------------------ API
// Demandes dont une répétition rappellerait l'IA, créerait un doublon ou afficherait une fausse erreur : elles portent un
// identifiant que le serveur reconnaît (requests.go). Mêmes routes que postOnce dans server.go, plus la validation.
const ONCE_RE = /^\/api\/(draft|write|reply|reply-draft|triage|news\/draft|reddit\/(draft|add-url)|rules\/(synthesize|analyze)|ideas\/(suggest|[^/]+\/draft)|inbox\/[^/]+\/draft|accounts\/[^/]+\/plan-week|campaigns(\/[^/]+\/run)?|learnings|watch|posts\/[^/]+\/(rewrite|validate))$/;
// chemin et corps envoyés → identifiant, tant qu'aucune réponse n'a été lue : la même demande repart avec le même
const unanswered = new Map();
const requestKey = (path, body) => path + "\n" + JSON.stringify(body);
// pas de crypto.randomUUID : absente quand le studio est ouvert en HTTP ailleurs que sur localhost
const newRequestId = () => [...crypto.getRandomValues(new Uint8Array(16))].map(b => b.toString(16).padStart(2, "0")).join("");
// extra : options de fetch en plus ; unreadable : phrase par statut quand la réponse n'est pas du JSON
async function api(path, body, extra, unreadable = {}) {
  const opt = { ...(body === undefined ? {} : { method: "POST", headers: { "Content-Type": "application/json", "X-XGrowth": "1" }, body: JSON.stringify(body) }), ...extra };
  const write = opt.method === "POST";
  const key = body !== undefined && ONCE_RE.test(path) ? requestKey(path, body) : "";
  const id = key && (unanswered.get(key) || newRequestId());
  if (id) { unanswered.set(key, id); opt.headers["X-XGrowth-Request"] = id }
  // accès (connexion, installation, déconnexion) : aucun texte à vérifier
  const down = write && !path.startsWith("/api/auth/") ? UNSURE_MSG : DOWN_MSG;
  if (write) { writes++; writing++ }
  let r;
  // jamais le message du navigateur (« Failed to fetch »)
  try { r = await fetch(path, { credentials: "same-origin", ...opt }) }
  catch { throw new Error(down) }
  finally { if (write) { writes++; writing-- } }
  let e;
  try { e = await r.json() } catch (x) {
    if (unreadable[r.status]) throw new Error(unreadable[r.status]);
    // connexion coupée en cours de réponse, ou relais qui ne joint pas le studio : même phrase
    if (x?.name !== "SyntaxError" || [502, 503, 504].includes(r.status)) throw new Error(down);
    throw new Error("réponse invalide du serveur (" + r.status + ")");
  }
  // réponse lue, réussite ou erreur : le clic suivant est une nouvelle demande
  if (id && unanswered.get(key) === id) unanswered.delete(key);
  // refused : le studio a répondu non. Toute autre erreur laisse un doute, l'action a pu réussir.
  if (r.status === 401 && !path.startsWith("/api/auth/")) { boot(); throw new Error("session expirée") }
  if (!e.ok) throw Object.assign(new Error(e.error?.message || "erreur"), { data: e.data, refused: e.ok === false });
  if (path === "/api/state" && e.data) {
    // toujours des listes, même vides : l'interface les parcourt sans test
    for (const k of ["accounts", "posts", "items", "learnings", "rules", "log", "calendar"]) if (!Array.isArray(e.data[k])) e.data[k] = [];
    e.data.settings ||= {};
    serverBack();
  }
  return e.data;
}

// Durée d'affichage (ms) des toasts de statut ; une pause au survol ou au focus suspend le minuteur.
// Les toasts d'erreur restent affichés jusqu'à fermeture explicite (WCAG 2.2.1).
const TOAST_MS = { ok: 6000 };
// Trois erreurs affichées au plus : au-delà, la plus ancienne sans le focus laisse sa place.
const TOAST_MAX_ERR = 3;
let toastReturnFocus = null;
let toastSeq = 0; // ordre d'arrivée, commun aux deux zones : Échap ferme le plus récent
// Deux zones d'annonce, présentes dès le chargement : #toasts-polite attend, #toasts-assertive (erreurs) interrompt.
// Doublons, plafond et focus portent sur les deux ensemble.
function toast(msg, err) {
  const box = $("#toasts"), zone = $(err ? "#toasts-assertive" : "#toasts-polite");
  if (!box || !zone) return;
  const active = document.activeElement;
  if (active && active !== document.body && !box.contains?.(active)) toastReturnFocus = active;
  const t = document.createElement("div");
  t.className = "toast" + (err ? " err" : "");
  t.innerHTML = (err ? I.alert : I.check) + `<div class="toast-msg">${esc(msg)}</div><button type="button" class="toast-close" aria-label="Fermer la notification">${I.x}</button>`;
  let cancel = null, dismissed = false;
  const dismiss = () => {
    if (dismissed) return;
    dismissed = true;
    cancel?.();
    const hadFocus = !!t.contains?.(document.activeElement);
    const all = $$("#toasts .toast"), i = all.indexOf(t), nextToast = all[i + 1] || all[i - 1];
    const nextBtn = nextToast?.querySelector?.(".toast-close");
    t.remove();
    if (hadFocus) {
      const opt = { preventScroll: true };
      if (nextBtn && nextBtn.isConnected) {
        nextBtn.focus(opt);
      } else {
        const ret = toastReturnFocus;
        toastReturnFocus = null;
        if (ret && ret.isConnected && !ret.disabled && !box.contains?.(ret)) ret.focus(opt);
        if (!document.activeElement || document.activeElement === document.body) {
          const fallback = $("#view") || $("#obv h1") || $("#root");
          if (fallback) {
            if (!fallback.matches?.("a,button,select,input,[tabindex]")) fallback.tabIndex = -1;
            fallback.focus(opt);
          }
        }
      }
    } else if (!box.querySelector?.(".toast")) {
      toastReturnFocus = null;
    }
  };
  t._dismiss = dismiss;
  t._key = String(msg);
  t._seq = ++toastSeq;
  t.addEventListener?.("focusin", e => {
    const prev = e.relatedTarget;
    if (prev && prev !== document.body && !box.contains?.(prev)) toastReturnFocus = prev;
  });
  t.querySelector?.(".toast-close")?.addEventListener("click", dismiss);
  const same = $$("#toasts .toast").find(x => x._key === t._key);
  zone.append(t);
  if (same) {
    // même message : le nouveau remplace l'ancien (il est annoncé de nouveau) et reprend son focus
    if (same.contains(active)) t.querySelector(".toast-close").focus({ preventScroll: true });
    same._dismiss();
  }
  if (err) {
    const errs = $$("#toasts .toast.err");
    if (errs.length > TOAST_MAX_ERR) errs.find(x => !x.contains(document.activeElement))._dismiss();
  }
  if (!err) cancel = Toast.holdTimer(t, TOAST_MS.ok, dismiss);
}

// Annonce polie, sans rien afficher, du résultat d'un geste. Jamais depuis un rendu, une relève ou un chargement :
// un écran qui se met à jour seul ne doit rien dire. Vidée puis remplie à l'image suivante, sinon un texte identique resterait muet.
function announce(msg) {
  const el = $("#sr-status");
  if (!el) return;
  el.textContent = "";
  requestAnimationFrame(() => { el.textContent = msg });
}

// Zones qui défilent (semaine, tableaux) : au clavier, on n'y entre que si elles débordent. Mesuré après affichage,
// puis à chaque changement de taille ; l'arrêt reste en place tant que la zone a le focus.
function syncScrollers() {
  for (const el of $$("[data-scroll]")) {
    if (el.scrollWidth > el.clientWidth + 1 || el.scrollHeight > el.clientHeight + 1) el.tabIndex = 0;
    else if (el !== document.activeElement) el.removeAttribute("tabindex");
  }
}
window.addEventListener("resize", syncScrollers);
document.addEventListener("toggle", syncScrollers, true); // « toggle » ne remonte pas : écouté à la descente
document.addEventListener("focusout", e => { if (e.target.dataset?.scroll !== undefined) syncScrollers() });
// key : ce que la zone montre (compte, semaine). Un rendu ne repose le défilement que sur le même contenu.
const scroller = (label, key = "") => `data-scroll="${esc(label + "|" + key)}" role="region" aria-label="${esc(label)}"`;
const scrollSnap = () => $$("[data-scroll]").filter(el => el.scrollLeft || el.scrollTop).map(el => [el.dataset.scroll, el.scrollLeft, el.scrollTop]);
function scrollRestore(snap) {
  for (const [key, x, y] of snap) {
    const el = $$("[data-scroll]").find(e => e.dataset.scroll === key);
    if (el) { el.scrollLeft = x; el.scrollTop = y }
  }
}

// Barre de filtres : un groupe nommé, le choix en cours porte aria-pressed. items : [libellé, choisi, attributs].
const segGroup = (label, items, id = "", cls = "") => `<div class="seg${cls && " " + cls}"${id && ` id="${esc(id)}"`} role="group" aria-label="${esc(label)}">${items.map(([l, on, attrs]) =>
  `<button ${attrs} class="${on ? "on" : ""}" aria-pressed="${!!on}">${esc(l)}</button>`).join("")}</div>`;
// Barre dont le clic ne redessine pas l'écran : pick(bouton) agit, puis la barre montre et annonce le nouveau choix.
function bindSeg(sel, root, pick) {
  const all = $$(sel + " button", root);
  for (const b of all) b.onclick = () => {
    if (b.getAttribute("aria-disabled") === "true") return; // verrouillée (createLock)
    pick(b);
    for (const x of all) { x.classList.toggle("on", x === b); x.setAttribute("aria-pressed", String(x === b)) }
  };
}
// Carte à choisir : un bouton, donc ni titre ni bloc à l'intérieur (des <span>, voir .pcard-l).
const selectCard = (on, attrs, body, cls = "") => `<button class="pcard${on ? " on" : ""}${cls && " " + cls}" ${attrs} aria-pressed="${!!on}"><span class="check">${I.check}</span>${body}</button>`;
// Ouvre ou ferme le panneau que le bouton annonce (aria-controls). Rend true s'il est ouvert.
function toggleDisclosure(btn) {
  const open = !document.getElementById(btn.getAttribute("aria-controls")).classList.toggle("hidden");
  btn.setAttribute("aria-expanded", String(open));
  return open;
}

// exécute une action avec un bouton en attente puis recharge l'état
async function run(btn, fn, okMsg, opts = {}) {
  if (btn && btn.getAttribute("aria-disabled") === "true") return;
  const snap = focusSnap();
  typedIn = null;
  // champs que cette action enregistre, avec leur valeur au clic
  const form = [...opts.form || []].filter(el => formShown.has(el)).map(el => [formShown.get(el).key, formValue(el)]);
  let label;
  if (btn) {
    label = btn.innerHTML;
    btn.setAttribute("aria-disabled", "true");
    btn.setAttribute("aria-busy", "true");
    const waitText = (opts.wait || "").trim() || (btn.textContent || "").trim();
    btn.innerHTML = '<span class="spin" aria-hidden="true"></span>' + (waitText ? esc(waitText) : "");
  }
  busy = true;
  try {
    const r = await fn();
    for (const [key, value] of form) formSent.set(key, { value, state: S });
    // un bilan { err: true, msg } s'affiche en erreur (icône et annonce), sans coche verte
    const m = typeof okMsg === "function" ? okMsg(r) : okMsg;
    if (m) toast(m.msg ?? m, !!m.err);
    if (!opts.noReload) {
      const keepFocus = snap && (!btn
        ? (!document.activeElement || document.activeElement === document.body)
        : (document.activeElement === btn || (!btn.isConnected && (!document.activeElement || document.activeElement === document.body))));
      // unreloaded : l'action est faite et seul le rechargement échoue ; son message remplace celui de la panne, qui
      // promet un texte conservé alors que le champ est vidé
      await refresh(keepFocus ? snap : null, () => opts.loaded?.(r)).catch(e => { throw opts.unreloaded && e.message === DOWN_MSG ? new Error(opts.unreloaded(m.msg ?? m)) : e });
    }
    return r;
  } catch (e) { if (!opts.onField?.(e)) toast(e.message, true); throw e }
  finally {
    busy = false;
    if (btn && btn.isConnected) {
      btn.removeAttribute("aria-disabled");
      btn.removeAttribute("aria-busy");
      btn.innerHTML = label;
    }
  }
}

// onField de run : un refus qui porte sur la valeur envoyée (about reconnaît le message du serveur) s'écrit sous son champ,
// et remplace la notification. Tout autre échec (réponse perdue, rechargement, panne, essais épuisés) garde la notification
// seule : le champ n'y est pour rien. Le focus n'y va que s'il n'est pas déjà parti ailleurs.
const fieldRefusal = (btn, sel, value, about) => e => {
  const el = $(sel), at = document.activeElement;
  if (!e.refused || !about.test(e.message) || !el || el.value.trim() !== value.trim()) return false;
  setFieldError(el, e.message, { focus: !at || at === document.body || at === btn || at === el });
  return true;
};
// débuts des messages d'AddWatch, d'addItem et de la connexion (studio.go, xbackend.go, auth.go)
const BAD_WATCH = /^(valeur de veille|nom d'utilisateur X) /, BAD_POST = /^(identifiant de post invalide|post introuvable sur X)/, BAD_PASSWORD = /^mot de passe incorrect/;

// loaded : appelée avec le nouvel état dans S, juste avant qu'il soit affiché
async function refresh(snap, loaded) { S = await freshState(); syncNote(idleNote()); loaded?.(); render(snap) }

// Composition en cours (accent, clavier mobile) : redessiner le champ la couperait. Le rendu attend sa fin.
let composing = null;
const composedWaiters = [];
function endComposition() { composing = null; for (const f of composedWaiters.splice(0)) f() }
document.addEventListener("compositionstart", e => { composing = e.target });
for (const ev of ["compositionend", "focusout"]) document.addEventListener(ev, e => { if (composing && e.target === composing) endComposition() });
const composed = () => composing ? new Promise(f => { composedWaiters.push(f) }) : Promise.resolve();
// État à afficher aussitôt : le prendre et le rendre sans rien attendre entre les deux. Une écriture faite pendant une
// composition le périme : il est redemandé.
async function freshState() {
  for (;;) {
    const seen = writes, next = await api("/api/state");
    if (!composing) return next;
    await composed();
    if (writes === seen) return next;
  }
}

// Mention hors de #root : elle survit aux rendus, et n'est réécrite (donc annoncée) que si elle change.
function syncNote(msg) { const el = $("#sync-note"); if (el && el.textContent !== msg) el.textContent = msg }

// ------------------------------------------------------------------ formats
// formats mémorisés dans web/tz.js ; le fuseau est toujours donné, sinon un format gardé resterait sur l'ancien
const fmtDate = (t, opts = { dateStyle: "medium", timeStyle: "short" }) => t ? TZ.format("fr-FR", { timeZone: TZ.browserZone(), ...opts }).format(new Date(t)) : "";
const rtf = new Intl.RelativeTimeFormat("fr", { numeric: "auto" });
function rel(t) {
  if (!t) return "";
  const s = (new Date(t) - Date.now()) / 1000, a = Math.abs(s);
  if (a < 60) return s > 0 ? "dans un instant" : "à l'instant";
  if (a < 3600) return rtf.format(Math.round(s / 60), "minute");
  if (a < 86400) return rtf.format(Math.round(s / 3600), "hour");
  if (a < 86400 * 30) return rtf.format(Math.round(s / 86400), "day");
  return fmtDate(t, { dateStyle: "medium" });
}
const [nfStandard, nfCompact] = ["standard", "compact"].map(notation => new Intl.NumberFormat("fr-FR", { notation, maximumFractionDigits: 1 }));
const nf = n => (n >= 10000 ? nfCompact : nfStandard).format(n || 0);
const acct = n => (S.accounts || []).find(a => a.name === n);
const handleOf = n => acct(n)?.handle || n;
// contexte de compte, commun à tout le studio : un compte, ou « tous » ("*"), mémorisé
const ALL = "*";
const ctxName = () => { const c = store.get("acc", ALL); return c === ALL || acct(c) ? c : ALL };
// compte à utiliser quand une seule cible a du sens (écrire, calendrier, veille) : le compte choisi, sinon le premier
const curAcc = () => { const c = ctxName(); return c === ALL ? S.accounts[0]?.name : c };
const inCtx = n => { const c = ctxName(); return c === ALL || n === c };
function ctxSelect(withAll, id = "ctx-acc") {
  const cur = withAll ? ctxName() : curAcc();
  return `<select id="${id}" data-ctx class="ctxsel" aria-label="Compte affiché">${withAll ? `<option value="${ALL}" ${cur === ALL ? "selected" : ""}>Tous les comptes</option>` : ""}${S.accounts.map(a => `<option value="${esc(a.name)}" ${a.name === cur ? "selected" : ""}>${isLI(a.name) ? "" : "@"}${esc(a.handle || a.name)}</option>`).join("")}</select>`;
}
const isLI = n => acct(n)?.platform === "linkedin";
const maxLen = n => isLI(n) ? 3000 : acct(n)?.premium ? 4000 : 280;
const LINES = ["perso", "kinflux", "allan-drdrt"];
const linePill = p => p.line ? `<span class="pill accent" title="Ligne éditoriale">${esc(p.line)}</span>` : "";
// LinkedIn : état de connexion (jamais le jeton, que le navigateur ne voit pas)
const liConn = n => S.linkedin?.accounts?.[n] || { state: "disconnected" };
const LI_STATE = { connected: ["Connecté", "ok"], expiring: ["Expire bientôt", "warn"], expired: ["Expiré", "bad"], disconnected: ["Non connecté", "warn"] };
function liPill(a) {
  if (a.backend !== "linkedin") return "";
  const c = liConn(a.name), [l, cls] = LI_STATE[c.state] || LI_STATE.disconnected;
  const days = c.daysLeft != null && c.state !== "expired" ? ` · ${c.daysLeft} j` : "";
  return `<span class="pill ${cls}" title="Connexion LinkedIn">${l}${days}</span>`;
}
// bannière non fermable : un compte en API LinkedIn dont le jeton expire, a expiré ou manque
function liBanner() {
  return (S.accounts || []).filter(a => a.platform === "linkedin" && a.backend === "linkedin" && liConn(a.name).state !== "connected").map(a => {
    const c = liConn(a.name);
    const msg = c.state === "expired" ? "a expiré : les posts programmés attendent la reconnexion (ou publiez à la main)"
      : c.state === "expiring" ? `expire dans ${c.daysLeft} jour(s) : reconnectez-le avant l'échéance`
        : "n'est pas connecté : rien ne partira avant la connexion";
    return `<div class="card bd-warn" role="alert"><div class="row"><span class="pill warn">LinkedIn</span><div><b>${esc(a.displayName || a.name)}</b> ${msg}.</div><span class="spacer"></span><button class="btn sm primary" data-act="li-connect" data-name="${esc(a.name)}">${c.state === "disconnected" ? "Se connecter" : "Reconnecter"}</button></div></div>`;
  }).join("");
}
// affiner l'IA : types de posts et consignes effectifs d'un compte (compte → commun → défaut)
const typesFor = a => (a?.postTypes?.length ? a.postTypes : S.settings.postTypes) || [];
const typeLabel = (accName, key) => typesFor(acct(accName)).find(t => t.key === key)?.label || key;
const inheritedPrompt = k => S.settings.prompts?.[k] || S.defaults?.prompts?.[k] || "";
const tweetURL = p => safeURL(p.postUrn) || (p.tweetId && !String(p.tweetId).startsWith("dry-") ? `https://x.com/${handleOf(p.account)}/status/${p.tweetId}` : null);
const who = () => store.get("who", "");
const providerName = id => (P || []).find(p => p.id === id)?.name || ({ "claude-code": "Claude Code", codex: "Codex (ChatGPT)", gemini: "Gemini CLI", anthropic: "API Claude" }[id] || id);

function ring(n, max) {
  const r = 10, c = 2 * Math.PI * r, pct = Math.min(n / max, 1);
  const cls = n > max ? "over" : n > max * 0.9 ? "warn" : "";
  return `<svg class="ring ${cls}" viewBox="0 0 26 26" aria-hidden="true" focusable="false"><circle class="bgc" cx="13" cy="13" r="${r}" fill="none" stroke-width="2.5"/><circle class="fg" cx="13" cy="13" r="${r}" fill="none" stroke-width="2.5" stroke-dasharray="${c}" stroke-dashoffset="${c * (1 - pct)}" transform="rotate(-90 13 13)" stroke-linecap="round"/></svg>`;
}
const cntText = (n, max) => `${n} / ${max}` + (n > max ? ` · limite dépassée (+${n - max})` : "");

const STATUS = { draft: ["Brouillon", ""], scheduled: ["Planifié", "accent"], validated: ["Validé", "ok"], publishing: ["Envoi…", "warn"], uncertain: ["Résultat incertain", "bad"], published: ["Publié", "ok"], failed: ["Échec", "bad"], rejected: ["Rejeté", "bad"], manual: ["À publier à la main", "warn"], handled: ["Traité à la main", "ok"] };
const statusPill = s => { const [l, c] = STATUS[s] || [s, ""]; return `<span class="pill ${c}">${l}</span>` };
const KIND = { reply: "Réponse", quote: "Citation", comment: "Commentaire", reddit_reply: "Réponse Reddit", post: "" };
// LinkedIn : réponses et commentaires = brouillons à poster à la main (jamais validés ni envoyés par l'outil)
const isHand = p => p.kind === "comment" || p.kind === "reddit_reply" || (p.kind === "reply" && isLI(p.account));

// ------------------------------------------------------------------ démarrage
async function boot() {
  applyTheme();
  try {
    const a = await api("/api/auth/status");
    if (a.needsSetup) return renderSetup();
    if (!a.authenticated) return renderLogin();
    [S, P] = await Promise.all([api("/api/state"), api("/api/providers")]);
    if (!S.settings.onboarded) return wizard.start();
    render();
    syncNote(idleNote());
    liReturn();
  } catch (e) {
    document.title = titled("Studio injoignable");
    $("#root").innerHTML = `<main class="authbox"><div class="card"><h1>Studio injoignable</h1><p class="muted">${esc(e.message)}</p><button class="btn" id="retry">Réessayer</button></div></main>`;
    $("#retry").addEventListener("click", () => location.reload());
  }
}

// retour de la connexion LinkedIn : /?linkedin=connected|cancelled|refused|identity|error
function liReturn() {
  const v = new URLSearchParams(location.search).get("linkedin");
  if (!v) return;
  history.replaceState(null, "", location.pathname + location.hash);
  const msg = { connected: "LinkedIn connecté", cancelled: "Connexion LinkedIn annulée", refused: "LinkedIn a refusé l'autorisation", identity: "Ce compte est déjà lié à un autre membre LinkedIn", error: "La connexion LinkedIn a échoué (voir le journal)" }[v];
  if (msg) toast(msg, v !== "connected" && v !== "cancelled");
}

// Thème : « auto » (défaut) suit le système, « light » et « dark » le forcent.
const THEMES = ["auto", "light", "dark"];
const THEME_LABEL = { auto: "Automatique (système)", light: "Clair", dark: "Sombre" };
const systemLight = window.matchMedia ? matchMedia("(prefers-color-scheme: light)") : null;
const themePref = () => { const t = store.get("theme", "auto"); return THEMES.includes(t) ? t : "auto" };
const themeIcon = () => ({ auto: I.auto, light: I.sun, dark: I.moon }[themePref()]);

function applyTheme() {
  const pref = themePref();
  const t = pref === "auto" ? (systemLight?.matches ? "light" : "dark") : pref;
  document.documentElement.dataset.theme = t;
  document.querySelector('meta[name="theme-color"]')?.setAttribute("content", t === "light" ? "#f3f5f1" : "#0b1015");
  const title = `Thème : ${THEME_LABEL[pref]}`;
  for (const b of $$('[data-act="theme"]')) {
    b.title = title;
    b.setAttribute("aria-label", title);
    const ico = b.querySelector(".mnav-theme-ico");
    if (ico) {
      ico.innerHTML = themeIcon();
      const lbl = b.querySelector(".mnav-theme-lbl");
      if (lbl) lbl.textContent = title;
    } else {
      b.innerHTML = themeIcon();
    }
  }
}
systemLight?.addEventListener?.("change", () => { if (themePref() === "auto") applyTheme() });

const pollPauseIcon = (paused = pollPaused()) => paused ? I.play : I.pause;
const pollPauseTitle = (paused = pollPaused()) => paused ? "Mise à jour automatique en pause — cliquer pour reprendre" : "Mettre en pause la mise à jour automatique";
function applyPollPause() {
  const paused = pollPaused(), title = pollPauseTitle(paused), ico = pollPauseIcon(paused);
  for (const b of $$('[data-act="poll-pause"]')) {
    b.setAttribute("aria-pressed", paused ? "true" : "false");
    b.classList.toggle("on", paused);
    b.title = title;
    const slot = b.querySelector(".mnav-poll-ico");
    if (slot) slot.innerHTML = ico;
    else b.innerHTML = ico;
  }
}

// ------------------------------------------------------------------ écrans d'accès
const titled = t => t + " · XGrowth Studio";
function authShell(title, inner) {
  document.title = titled(title);
  $("#root").innerHTML = `<div class="overlay"><main class="authbox">
    <div class="brand brand-auth"><span class="mark">${I.logo}</span><span class="brandword">XGrowth<span class="brand-sub">STUDIO</span></span></div>
    <div class="card"><h1>${esc(title)}</h1>${inner}</div>
    <p class="small faint ta-c mt-16">Logiciel libre sous AGPL-3.0 · <a href="${SOURCE_URL}" target="_blank" rel="noopener">code source</a></p></main></div>`;
}

function renderSetup() {
  authShell("Sécurisez votre studio", `<p class="muted small">Entrez le code d'installation affiché par le serveur au démarrage (aussi dans <code>~/.xgrowth/setup-code.txt</code>), puis choisissez votre mot de passe.</p>
    <form id="f"><label class="l">Code d'installation</label><input name="code" placeholder="XXXXX-XXXXX" autocomplete="one-time-code" required>
    <label class="l">Mot de passe (10 caractères min.)</label><input name="pw" type="password" autocomplete="new-password" minlength="10" required>
    <label class="l" for="setup-pw2">Confirmez</label><input id="setup-pw2" name="pw2" type="password" autocomplete="new-password" required>
    <div class="row mt-18"><button class="btn primary w-100">Créer le mot de passe</button></div></form>`);
  $("#f").onsubmit = async e => {
    e.preventDefault();
    const f = e.target, btn = f.querySelector("button");
    if (btn?.getAttribute("aria-disabled") === "true") return;
    if (f.pw.value !== f.pw2.value) return setFieldError(f.pw2, "Les deux mots de passe diffèrent");
    await run(btn, () => api("/api/auth/setup", { code: f.code.value, password: f.pw.value }), "Studio sécurisé", { noReload: true }).then(boot).catch(() => {});
  };
}

function renderLogin() {
  authShell("Connexion", `<p class="muted small">Votre studio est protégé par mot de passe.</p>
    <form id="f"><label class="l" for="login-pw">Mot de passe</label><input id="login-pw" name="pw" type="password" autocomplete="current-password" autofocus required>
    <div class="row mt-18"><button class="btn primary w-100">Entrer</button></div></form>`);
  $("#f").onsubmit = async e => {
    e.preventDefault();
    const btn = e.target.querySelector("button"), pw = $("#login-pw");
    if (btn?.getAttribute("aria-disabled") === "true") return;
    clearFieldError(pw);
    await run(btn, () => api("/api/auth/login", { password: pw.value }), null, { noReload: true, onField: fieldRefusal(btn, "#login-pw", pw.value, BAD_PASSWORD) }).then(boot).catch(() => {});
  };
}

// ------------------------------------------------------------------ coquille
const ROUTES = [
  ["home", "Accueil", I.home], ["queue", "À valider", I.inbox], ["compose", "Créer", I.pen],
  ["calendar", "Calendrier", I.cal], ["watch", "Veille", I.radar], ["published", "Performances", I.chart], ["settings", "Réglages", I.gear],
];
// l'onglet « Commentaires » (campagnes de réponses) se place après « Créer »
ROUTES.splice(3, 0, ["comments", "Commentaires", I.reply]);
// la boîte de réception (réponses reçues sur les posts X) suit « Commentaires »
ROUTES.splice(4, 0, ["inbox", "Réponses reçues", I.inbox]);
// le centre de contrôle des publications se place avant les Réglages
ROUTES.splice(ROUTES.length - 1, 0, ["control", "Contrôle", I.check]);
// l'onglet « Réponses » (LinkedIn, brouillons à poster à la main) n'apparaît que s'il y a un compte LinkedIn
ROUTES.splice(5, 0, ["replies", "Réponses", I.reply]);
// l'onglet « Reddit » (brouillons de réponse à publier à la main) apparaît dès qu'un sub est réglé ou qu'un fil est arrivé
ROUTES.splice(5, 0, ["reddit", "Reddit", I.radar]);
const routesShown = () => ROUTES.filter(x => (x[0] !== "replies" || (S.accounts || []).some(a => a.platform === "linkedin")) && (x[0] !== "reddit" || hasReddit()));
const route = () => (location.hash.replace(/^#\/?/, "") || "home").split("/")[0];
// titre d'onglet français propre à chaque vue : « Vue · XGrowth Studio »
const pageTitle = (k) => { const x = ROUTES.find(y => y[0] === k); return titled(x ? x[1] : "Accueil") };
const MOBILE_PRIMARY = ["home", "queue", "compose", "calendar"];
let mobileMenuOpen = false;
function setMobileMenu(open, { restoreFocus = false } = {}) {
  mobileMenuOpen = !!open;
  const btn = $("#mnav-more-btn"), panel = $("#mnav-menu"), bd = $("#mnav-backdrop");
  if (btn) btn.setAttribute("aria-expanded", mobileMenuOpen ? "true" : "false");
  if (panel) panel.hidden = !mobileMenuOpen;
  if (bd) bd.hidden = !mobileMenuOpen;
  if (!mobileMenuOpen && restoreFocus) btn?.focus({ preventScroll: true });
}
// quitter l'écran lève aussi la raison d'une mise à jour en pause : la mention ne l'attend pas pour partir
window.addEventListener("hashchange", () => { mobileMenuOpen = false; if (S) { syncNote(idleNote()); render() } });

function counts() {
  const q = S.posts.filter(p => inCtx(p.account) && (p.status === "draft" || p.status === "failed") && !p.campaignId && !isHand(p)).length;
  const rp = S.posts.filter(p => inCtx(p.account) && p.status === "draft" && isHand(p) && p.kind !== "reddit_reply").length;
  const rd = S.posts.filter(p => inCtx(p.account) && p.status === "draft" && p.kind === "reddit_reply").length;
  const w = (S.items || []).filter(i => inCtx(i.account) && i.status === "pending").length;
  const cm = S.posts.filter(p => inCtx(p.account) && (p.status === "draft" || p.status === "failed") && p.campaignId).length;
  const ib = (S.inbox || []).filter(e => inCtx(e.account) && e.status === "todo").length;
  return { queue: q, watch: w, comments: cm, replies: rp, reddit: rd, inbox: ib, control: S.control?.attention || 0 };
}

// Focus conservé à travers un re-rendu complet de #root (WCAG 2.4.3). Jamais sur un champ de saisie (curseur, sélection).
const FOCUS_ATTRS = ["data-act", "data-f", "data-id", "data-go", "data-p", "data-m", "data-i", "data-k", "data-n", "href", "name", "aria-label"];
let lastRoute;
function focusSnap() {
  const el = document.activeElement, root = $("#root");
  if (!el || !root || el === root || !root.contains(el) || el.matches("textarea,input:not([type=checkbox],[type=radio])")) return null;
  const sel = el.id ? "#" + CSS.escape(el.id) : el.tagName.toLowerCase() + FOCUS_ATTRS.filter(a => el.hasAttribute(a)).map(a => `[${a}="${CSS.escape(el.getAttribute(a))}"]`).join("");
  return { sel, idx: [...root.querySelectorAll(sel)].indexOf(el) };
}
function focusRestore(snap, routeChanged) {
  const opt = { preventScroll: true }, h1 = $("#view h1") || $("#obv h1");
  if (routeChanged && h1) { h1.tabIndex = -1; h1.focus(opt); return }
  if (!snap) return;
  const el = snap.idx >= 0 && $$(snap.sel, $("#root"))[snap.idx];
  const t = (el && !el.disabled && !el.hidden) ? el : ($("#view") || $("#obv h1"));
  if (t) { if (!t.matches("a,button,select,input,summary,[tabindex]")) t.tabIndex = -1; t.focus(opt) }
}
// Saisie en cours gardée à travers un rendu : même champ, curseur et sélection au même endroit, champ à la même hauteur.
// Seuls les champs reconnus sans ambiguïté sont suivis : un identifiant stable (« fld-… » change à chaque rendu), ou
// l'attribut qui nomme leur post, leur règle ou leur réglage. Un champ de formulaire est suivi par sa clé (formKey).
const TYPING_ATTRS = ["data-edit", "data-fb", "data-rurl", "data-alt", "data-rule", "data-review-days", "data-setting", "data-srcg"];
let typedIn = null; // dernier champ modifié depuis le début de l'action en cours : sa saisie n'est pas encore envoyée
document.addEventListener("input", e => { typedIn = e.target });
function typingSnap() {
  const el = document.activeElement, root = $("#root");
  if (!el || !root?.contains(el) || !el.matches("textarea,input:not([type=checkbox],[type=radio],[type=file])")) return null;
  const attr = TYPING_ATTRS.find(a => el.hasAttribute(a));
  const sel = attr ? `[${attr}="${CSS.escape(el.getAttribute(attr))}"]` : el.id && !el.id.startsWith("fld-") ? "#" + CSS.escape(el.id) : "";
  const form = formShown.get(el)?.key;
  if (!sel && !form && !el.closest(FORM_ROWS)) return null;
  // le texte d'un brouillon vient de `edits`, celui d'un formulaire de formSnap, jamais d'ici
  return { el, form, sel, idx: sel ? $$(sel, root).indexOf(el) : -1, value: typedIn === el && attr !== "data-edit" && !form ? el.value : undefined,
    range: [el.selectionStart, el.selectionEnd, el.selectionDirection], top: el.getBoundingClientRect().top };
}
// Rend false si le champ n'est plus à l'écran (disparu, ou dans un panneau refermé) : sa saisie n'est alors pas reposée.
function typingRestore(snap) {
  // une ligne de formulaire gardée est le même élément ; un autre champ se retrouve par sa clé ou son sélecteur
  const el = snap && (snap.el.isConnected ? snap.el : snap.form ? $$(FORM_FIELDS, $("#root")).find(x => formShown.get(x).key === snap.form) : snap.sel ? $$(snap.sel, $("#root"))[snap.idx] : null);
  if (!el) return false;
  el.focus({ preventScroll: true });
  if (document.activeElement !== el) return false;
  if (snap.value !== undefined && el.value !== snap.value) { el.value = snap.value; dirty = true; el.oninput?.({ target: el }) }
  if (snap.value !== undefined) typedIn = el;
  // nombre, date, heure : le navigateur n'y donne pas de curseur
  if (snap.range[0] != null) el.setSelectionRange(...snap.range);
  const moved = el.getBoundingClientRect().top - snap.top;
  if (moved) window.scrollBy({ top: moved, behavior: "instant" });
  return true;
}
// Formulaires (Réglages, campagnes, boîte de réception) et champs d'ajout (Veille, Reddit, Réponses, Créer) : un rendu causé
// par une autre action repose ce qui est modifié et pas enregistré. Une liste de lignes (types de posts, douleurs) compte
// pour un seul champ. Tout reste en mémoire, et quitter l'écran l'oublie. Un mot de passe n'est jamais gardé.
const FORM_ROWS = "[data-types],.pains";
// choix qui accompagnent un champ d'ajout : gardés, mais seuls ils ne retiennent pas la mise à jour automatique
const ADD_CHOICES = "#wacc,#wk,#we,#rp-acc";
const ADD_FORMS = ["watch", "item", "thread", "hand", "reply", "post"].map(k => `[data-create="${k}"]`).join();
const FORM_FIELDS = `${FORM_ROWS},[data-acc] [name],[data-prompt],[data-src],[data-primary],[data-srcg],[data-rule],[data-review-days],[data-cf],[data-keep],#model,#effort,#rules,#gap,#tmin,#maxi,#comp,#ban,#la,#lt,#cprompt,#wv,#iref,#rd-url,#rp-target,#rp-url,#ref,#manual,#media,${ADD_CHOICES}`;
const FORM_ATTRS = ["name", "data-prompt", "data-src", "data-primary", "data-srcg", "data-rule", "data-review-days", "data-cf", "data-types"];
const formShown = new WeakMap(); // champ -> { key, value } tels que l'écran les a dessinés, et sent, la valeur envoyée par create
const formSent = new Map();      // clé -> { value, state } : valeur enregistrée, et l'état affiché à ce moment-là
let picked = "";                 // fournisseur d'IA choisi, pas encore enregistré
function formKey(el) {
  const at = a => el.closest(`[${a}]`)?.getAttribute(a) ?? null, id = el.id.startsWith("fld-") ? "" : el.id;
  // un modèle ne vaut que pour son fournisseur, un compte choisi dans un ajout que pour le compte affiché
  return JSON.stringify([at("data-acc"), at("data-camp"), id, el.matches(".pains"), id === "model" || id === "effort" ? S.ai?.provider : id === "wacc" || id === "rp-acc" ? ctxName() : "", ...FORM_ATTRS.map(a => el.getAttribute(a))]);
}
function formValue(el) {
  if (el.matches(FORM_ROWS)) return JSON.stringify([...el.children].map(row => $$("input,select,textarea", row).map(formValue)));
  if (el.matches(".seg")) return $(".on", el).dataset.k;
  return el.type === "checkbox" ? el.checked : el.type === "file" ? el.files?.[0] : el.value;
}
function formDrawn(root) { for (const el of $$(FORM_FIELDS, root)) formShown.set(el, { key: formKey(el), value: formValue(el) }) }
// Champ d'un formulaire de création déjà envoyé (create, plus bas) : il n'est pas reposé. Exception, un champ d'ajout : ce qui
// y est tapé depuis l'envoi est une nouvelle saisie, gardée avec ses choix.
function spent(el) {
  const form = el.closest("[data-create]");
  if (!creations.has(form)) return false;
  const typed = x => !x.matches(ADD_CHOICES) && formValue(x) !== formShown.get(x).sent;
  return !form.matches(ADD_FORMS) || !(el.matches(ADD_CHOICES) ? $$(FORM_FIELDS, form).some(typed) : typed(el));
}
function formSnap() {
  const kept = new Map();
  for (const el of $$(FORM_FIELDS, $("#root"))) {
    const was = formShown.get(el);
    if (!was || el.type === "password" || spent(el)) continue;
    const value = formValue(el), sent = formSent.get(was.key);
    // enregistré, et un état plus récent est là : c'est lui qu'on affiche, sauf frappe faite depuis le clic
    if (value !== was.value && !(sent && sent.state !== S && sent.value === value)) kept.set(was.key, { el, value, fresh: !!el.closest('[data-camp=""]') });
  }
  for (const [key, sent] of formSent) if (sent.state !== S) formSent.delete(key);
  return kept;
}
function formRestore(kept) {
  if ([...kept.values()].some(k => k.fresh) && $("#camp-new")) newCampaign($('[data-act="camp-new"]'));
  for (const el of $$(FORM_FIELDS, $("#root"))) {
    const was = formShown.get(el), k = kept.get(was.key);
    if (!k || k.value === was.value) continue;
    if (el.matches(FORM_ROWS)) {
      el.innerHTML = "";
      el.append(...k.el.children);
      if (el.matches("[data-types]")) syncTypesEmpty(el);
    } else if (el.matches(".seg")) $(`[data-k="${k.value}"]`, el).onclick();
    else if (el.type === "checkbox") el.checked = k.value;
    else if (el.type === "file") el.files = k.el.files;
    else {
      el.value = k.value;
      if (el.value !== k.value) { el.value = was.value; continue } // choix disparu de la liste
      if (el.matches("[data-timing-mode]")) el.onchange();
    }
    if (el.matches(ADD_CHOICES)) continue;
    dirty = true;
    // le panneau qui le contient se rouvre : une saisie gardée se voit
    const body = el.closest(".acc-body.hidden");
    if (body) toggleDisclosure($('[data-act="acc-toggle"]', body.closest(".card")));
    for (let d = el.closest("details"); d; d = d.parentElement.closest("details")) d.open = true;
  }
}
// Formulaires qui créent un élément ([data-create]) : un second envoi ferait un doublon. Pendant l'envoi, un rendu remet
// le même formulaire, verrouillé, avec son bouton en attente. Refus lu : il redevient une saisie non enregistrée.
// Création acceptée ou réponse perdue : plus aucun rendu ne le repose. Acceptée, mais rechargement en échec : il se vide
// quand même, sinon un second clic ferait un doublon. after(réponse) : suite de la création, qui ne lève pas d'erreur.
const creations = new WeakMap(); // formulaire -> "sending" ou "closed" ; absent : rien n'est parti
async function create(b, path, body, okMsg, { after, ...opts } = {}) {
  const form = b.closest("[data-create]");
  let made = false;
  try {
    await run(b, async () => {
      creations.set(form, "sending");
      createLock(form, true);
      for (const el of $$(FORM_FIELDS, form)) formShown.get(el).sent = formValue(el);
      let r;
      try { r = await api(path, body); creations.set(form, "closed"); made = true }
      catch (e) { if (e.refused) creations.delete(form); else creations.set(form, "closed"); throw e }
      await after?.(r);
      return r;
    }, okMsg, { ...opts, unreloaded: said => `${said}. Le serveur ne répond pas pour recharger l'écran : ne refaites pas la saisie, l'ajout apparaîtra à la prochaine mise à jour.` });
  } finally {
    if (form.isConnected) {
      createLock(form, false);
      if (made) { await composed(); render() }
    }
  }
}
// Un champ désactivé perdrait le focus. Une liste n'a pas de lecture seule : ses autres choix sont désactivés. Une case,
// un choix de fichier (écouteur de clic) ou une barre de choix (ses boutons) verrouillés refusent le clic. L'attente du
// bouton d'envoi est affichée puis retirée par run.
function createLock(form, on) {
  const off = el => on ? el.setAttribute("aria-disabled", "true") : el.removeAttribute("aria-disabled");
  for (const el of $$("input,textarea,select", form)) {
    if (el.matches("select")) { off(el); for (const o of $$("option", el)) o.disabled = on && o.value !== el.value }
    else if (el.type === "checkbox" || el.type === "file") off(el);
    else el.readOnly = on;
  }
  $$("[data-act],.seg button", form).forEach(off);
  if (form.matches("[data-camp]")) off($('[data-act="camp-new"]')); // refermer le panneau perdrait la saisie en cas de refus
}
const createSnap = () => $$("[data-create]", $("#root")).filter(form => creations.get(form) === "sending");
function createRestore(forms) {
  for (const form of forms) {
    if (form.matches("[data-camp]") && $("#camp-new")) newCampaign($('[data-act="camp-new"]'));
    const slot = $(`[data-create="${form.dataset.create}"]`);
    if (!slot) continue; // écran quitté
    slot.insertAdjacentElement("afterend", form);
    slot.remove();
    createLock(form, true);
    dirty = true;
  }
}
// Supprime une ligne éditable et replace le focus sur la ligne suivante, précédente, ou le bouton d'ajout (WCAG 2.4.3).
function removeRowFocus(row, targetSel, fallback) {
  if (!row) return;
  const sibling = row.nextElementSibling || row.previousElementSibling;
  row.remove();
  const next = sibling?.querySelector(targetSel) || sibling?.querySelector("input,textarea,select,button") || fallback;
  next?.focus();
}

function render(fallbackSnap) {
  if (!S) return;
  // sortie de l'assistant : lastRoute est encore indéfini, mais le focus doit atterrir sur le h1 de la vue d'arrivée
  const snap = focusSnap() || fallbackSnap || null, r0 = route(), routeChanged = (lastRoute !== undefined && r0 !== lastRoute) || !!$("#root .ob");
  const field = routeChanged ? null : typingSnap();
  lastRoute = r0;
  const scrolls = scrollSnap();
  restoreEdits();
  if (routeChanged) picked = "";
  else if (picked && S.ai?.provider !== picked) S.ai = { provider: picked, model: "" };
  const sending = createSnap(), forms = formSnap(); // écran quitté : ses champs n'existent plus, rien n'est reposé
  dirty = false;
  const r = route(), c = counts();
  document.title = pageTitle(r);
  if (r !== "watch") watchBaseline = undefined;
  if (r !== "published") statLast = null;
  const prov = S.ai?.provider, aiName = providerName(prov), [aiLabel, aiCls] = aiState((P || []).find(p => p.id === prov));
  const mAiAria = aiName ? `${aiName} : réglages IA (${aiLabel})` : `Réglages IA (${aiLabel})`;
  const shown = routesShown();
  const mPrimary = MOBILE_PRIMARY.map(k => shown.find(x => x[0] === k)).filter(Boolean);
  const mOverflow = shown.filter(x => !MOBILE_PRIMARY.includes(x[0]));
  const mOverflowCount = mOverflow.reduce((n, [k]) => n + (c[k] || 0), 0);
  const mOverflowActive = mOverflow.some(([k]) => k === r);
  const navItem = ([k, l, ic], cls = "") => `<a href="#/${k}" class="${k === r ? "on" : ""} ${cls}"${k === r ? ' aria-current="page"' : ""}>${ic}<span>${l}</span>${c[k] ? `<span class="count">${c[k]}</span>` : ""}</a>`;
  $("#root").innerHTML = `<nav aria-label="Accès rapide"><a class="skip" href="#/${esc(r)}" data-skip>Aller au contenu</a></nav><div class="app">
    <aside class="side">
      <div class="brand"><span class="mark">${I.logo}</span><span class="brandword">XGrowth<span class="brand-sub">STUDIO</span></span><button type="button" class="btn ghost sm" data-act="manual-refresh" title="Actualiser l'écran" aria-label="Actualiser l'écran">${I.refresh}</button></div>
      ${S.accounts.length > 1 ? `<div class="ctxbox"><label for="ctx-acc">Compte</label>${ctxSelect(true)}</div>` : ""}
      <nav class="nav" aria-label="Navigation principale">${shown.map(x => navItem(x)).join("")}</nav>
      <div class="grow"></div>
      <button class="aipill" data-go="settings">
        <span class="dot ${aiCls}"></span>
        <span class="minw-0"><b>${esc(aiName)}</b><small>${S.ai?.model ? esc(S.ai.model) : "IA du studio"}</small><small class="ai-state ${aiCls}">${aiLabel}</small></span>
      </button>
      <div class="sidefoot"><button class="btn ghost sm" data-act="theme" title="Thème : ${THEME_LABEL[themePref()]}" aria-label="Thème : ${THEME_LABEL[themePref()]}">${themeIcon()}</button><button type="button" class="btn ghost sm${pollPaused() ? " on" : ""}" data-act="poll-pause" aria-pressed="${pollPaused() ? "true" : "false"}" title="${pollPauseTitle()}" aria-label="Mettre en pause la mise à jour automatique">${pollPauseIcon()}</button><a class="btn ghost sm" href="${SOURCE_URL}" target="_blank" rel="noopener" title="Code source (AGPL-3.0)">Code source</a><span class="spacer"></span><button class="btn ghost sm" data-act="logout" title="Se déconnecter" aria-label="Se déconnecter">${I.out}</button></div>
    </aside>
    <div>
      <header class="mtop"><span class="mark">${I.logo}</span><span class="brandword">XGrowth<span class="brand-sub">STUDIO</span></span><span class="spacer"></span>${S.accounts.length > 1 ? ctxSelect(true, "ctx-acc-m") : ""}<button type="button" id="mtop-ai" class="btn ghost sm" data-go="settings" aria-label="${esc(mAiAria)}">${esc(aiName)}</button></header>
      <main class="main"><div class="wrap" id="view" tabindex="-1"></div></main>
    </div>
    <nav class="mnav" aria-label="Navigation mobile">${mPrimary.map(([k, l, ic]) => `<a href="#/${k}" class="${k === r ? "on" : ""}"${k === r ? ' aria-current="page"' : ""}>${ic}<span>${l}</span>${c[k] ? `<span class="count">${c[k]}</span>` : ""}</a>`).join("")}<button type="button" id="mnav-more-btn" class="mnav-more${mOverflowActive ? " on" : ""}" data-act="mnav-toggle" aria-expanded="${mobileMenuOpen ? "true" : "false"}" aria-controls="mnav-menu">${I.more}<span>Plus</span>${mOverflowCount ? `<span class="count">${mOverflowCount}</span>` : ""}</button></nav>
    <div id="mnav-backdrop" class="mnav-backdrop" data-act="mnav-close"${mobileMenuOpen ? "" : " hidden"}></div>
    <nav id="mnav-menu" class="mnav-panel" aria-label="Autres sections"${mobileMenuOpen ? "" : " hidden"}>
      <div class="mnav-links">${mOverflow.map(([k, l, ic]) => `<a href="#/${k}" data-mnav-link class="${k === r ? "on" : ""}"${k === r ? ' aria-current="page"' : ""}>${ic}<span>${l}</span>${c[k] ? `<span class="count">${c[k]}</span>` : ""}</a>`).join("")}</div>
      <div class="mnav-foot"><button type="button" class="btn ghost sm" data-act="theme" title="Thème : ${THEME_LABEL[themePref()]}" aria-label="Thème : ${THEME_LABEL[themePref()]}"><span class="mnav-theme-ico">${themeIcon()}</span><span class="mnav-theme-lbl">Thème : ${THEME_LABEL[themePref()]}</span></button><button type="button" class="btn ghost sm${pollPaused() ? " on" : ""}" data-act="poll-pause" aria-pressed="${pollPaused() ? "true" : "false"}" title="${pollPauseTitle()}"><span class="mnav-poll-ico">${pollPauseIcon()}</span><span class="mnav-poll-lbl">Pause mise à jour</span></button><button type="button" class="btn ghost sm" data-act="manual-refresh">${I.refresh}<span>Actualiser l'écran</span></button><a class="btn ghost sm" href="${SOURCE_URL}" target="_blank" rel="noopener" title="Code source (AGPL-3.0)">Code source</a><span class="spacer"></span><button type="button" class="btn ghost sm danger" data-act="logout">${I.out}<span>Déconnexion</span></button></div>
    </nav>
  </div>`;
  const views = { home: vHome, queue: vQueue, compose: vCompose, calendar: vCalendar, watch: vWatch, published: vPublished, settings: vSettings, comments: vComments, inbox: vInbox, replies: vReplies, reddit: vReddit, control: vControl };
  (views[r] || vHome)($("#view"));
  $("#view").insertAdjacentHTML("afterbegin", liBanner());
  formDrawn($("#view"));
  formRestore(forms);
  createRestore(sending);
  aidRestore();
  restoreFieldErrors();
  syncEvMore();
  syncScrollers();
  scrollRestore(scrolls);
  if (!typingRestore(field)) focusRestore(snap, routeChanged);
  if (composing && !composing.isConnected) endComposition(); // champ retiré : la fin de sa composition ne viendra pas
}

// ------------------------------------------------------------------ composants
function tweetCard(p, mode) {
  const a = acct(p.account), h = a?.handle || p.account, li = a?.platform === "linkedin";
  const text = shownText(p), n = len(text), max = maxLen(p.account), over = n > max;
  const editable = mode === "edit" || mode === "hand";
  const errs = editable ? [over && "cnt-" + p.id, placeholders(text).length && "ph-" + p.id].filter(Boolean) : [];
  const desc = editable ? [...errs, p.error && "perr-" + p.id].filter(Boolean) : [];
  const aria = (errs.length ? ` data-errs="${esc(errs.join(" "))}" aria-invalid="true"` : "") + (desc.length ? ` aria-describedby="${esc(desc.join(" "))}"` : "");
  const when = p.status === "published" ? `· ${rel(p.publishedAt)}` : p.scheduledAt ? `· ${icon("clock", "ico-13-va2")} ${fmtDate(p.scheduledAt)}` : `· créé ${rel(p.createdAt)}`;
  const target = p.targetText ? `<div class="tw-target"><div class="who">${p.kind === "comment" ? "Post commenté" : p.kind === "reply" ? (isHand(p) ? "Commentaire reçu" : "En réponse à") : "Cite"}</div>${esc(p.targetText)}</div>` : "";
  const url = tweetURL(p);
  return `<article class="tweet" data-id="${esc(p.id)}">
    <div class="av">${esc(h[0] || "x")}</div>
    <div class="minw-0">
      <div class="tw-head"><b>${esc(a?.displayName || h)}</b><span class="h">${li ? esc(h) : "@" + esc(h)}</span><span class="h small">${when}</span><span class="spacer"></span>${linePill(p)}${p.postType ? `<span class="pill">${esc(typeLabel(p.account, p.postType))}</span>` : ""}${KIND[p.kind] ? `<span class="pill">${KIND[p.kind]}</span>` : ""}${statusPill(p.status)}</div>
      ${target}
      ${editable ? `<textarea aria-label="Texte du post" class="tw-edit" data-edit="${esc(p.id)}" rows="4"${aria}>${esc(text)}</textarea>` : `<div class="tw-text">${markPlaceholders(text)}</div>`}
      ${keptEdit(p)}${editable ? aiKept(p) : ""}
      ${editable || placeholders(text).length ? `<div class="tw-err"${editable ? ` id="ph-${esc(p.id)}"` : ""}${placeholders(text).length ? "" : " hidden"}>${phText(text)}</div>` : ""}
      <div class="tw-meta">${editable ? `${ring(n, max)}<span class="cnt ${over ? "over" : ""}" id="cnt-${esc(p.id)}" data-cnt="${esc(p.id)}">${cntText(n, max)}</span>` : ""}
        ${p.mediaFile ? `<span class="pill">🖼 image jointe</span>` : p.mediaPath ? `<span class="pill">🖼 ${esc(p.mediaPath.split("/").pop())}</span>` : ""}
        ${p.validatedBy ? `<span class="pill">${icon("shield", "ico-12")} ${esc(p.validatedBy)}</span>` : ""}
        ${li && p.status === "published" ? `<span class="small muted">Statistiques indisponibles</span>` : ""}
        ${p.metrics && !li ? `<span class="small muted">${metricGlyph("👁", "Vues")} ${hasViews(p.metrics) ? nf(p.metrics.views) : NA} · ${metricGlyph("♥", "J'aime")} ${nf(p.metrics.likes)} · ${metricGlyph("↻", "Reposts")} ${nf(p.metrics.retweets)} · ${pctOrNA(p.metrics.views > 0 ? p.metrics.engagementRatePct : null)}</span>` : ""}
        ${url ? `<a class="small" href="${esc(url)}" target="_blank" rel="noopener">${li ? "Voir sur LinkedIn" : "Voir sur X"} ${icon("ext", "ico-12-va1")}</a>` : ""}</div>
      ${p.rationale && editable ? `<div class="tw-why">${I.bulb}<span>${esc(p.rationale)}</span></div>` : ""}
      ${p.visualBrief && (editable || mode === "planned") ? `<div class="tw-why">${I.image}<span><b>Idée de visuel :</b> ${esc(p.visualBrief)}</span></div>` : ""}
      ${(p.warnings || []).map(w => `<div class="tw-why">${icon("alert", "ico-14-va2")}<span><b>Avertissement :</b> ${esc(w)}</span></div>`).join("")}
      ${mode === "edit" && !isHand(p) ? mediaBox(p) : ""}
      ${li && mode === "edit" ? liTools(p) : ""}
      ${editable ? historyHTML(p) : ""}
      ${p.error ? `<div class="tw-err"${editable ? ` id="perr-${esc(p.id)}"` : ""}>${esc(p.error)}</div>` : ""}
      ${mode === "hand" ? handActions(p) : mode === "edit" ? queueActions(p) : mode === "planned" ? `<div class="tw-actions"><span class="spacer"></span>${p.status === "manual" ? `<button class="btn sm primary" data-act="mark-published" data-id="${esc(p.id)}">Marquer comme publié</button>` : ""}${li && (p.status === "scheduled" || p.status === "validated") ? `<button class="btn sm" data-act="to-manual" data-id="${esc(p.id)}" title="Ne pas publier par l'API : vous publiez vous-même sur LinkedIn">Publier à la main</button>` : ""}<button class="btn sm ghost" data-act="unschedule" data-id="${esc(p.id)}">Repasser en brouillon</button></div>` : mode === "home" ? `<div class="tw-actions"><span class="spacer"></span><a class="btn sm ghost" href="#/queue" data-id="${esc(p.id)}">Ouvrir dans la file</a></div>` : ""}
    </div></article>`;
}

// Historique d'un brouillon : comparaison mot à mot avec le texte courant, restauration = nouvelle version
function wordDiff(a, b) {
  const x = (a || "").split(/(\s+)/), y = (b || "").split(/(\s+)/), n = x.length, m = y.length;
  if (n * m > 250000) return `<del>${esc(a)}</del> <ins>${esc(b)}</ins>`;
  const L = Array.from({ length: n + 1 }, () => new Array(m + 1).fill(0));
  for (let i = n - 1; i >= 0; i--) for (let j = m - 1; j >= 0; j--) L[i][j] = x[i] === y[j] ? L[i + 1][j + 1] + 1 : Math.max(L[i + 1][j], L[i][j + 1]);
  let i = 0, j = 0, out = "";
  while (i < n && j < m) {
    if (x[i] === y[j]) { out += esc(x[i]); i++; j++ }
    else if (L[i + 1][j] >= L[i][j + 1]) out += `<del>${esc(x[i++])}</del>`;
    else out += `<ins>${esc(y[j++])}</ins>`;
  }
  while (i < n) out += `<del>${esc(x[i++])}</del>`;
  while (j < m) out += `<ins>${esc(y[j++])}</ins>`;
  return out;
}
function historyHTML(p) {
  const h = p.history || [];
  if (!h.length) return "";
  return `<details class="tw-why blk"><summary class="small muted">Historique (${h.length} version${h.length > 1 ? "s" : ""})</summary>
    ${h.map((r, i) => ({ r, i })).reverse().map(({ r, i }) => `<div class="mt-8"><div class="row small muted"><span>${fmtDate(r.at)}${r.feedback ? " · " + esc(r.feedback) : ""}</span><span class="spacer"></span>
      <button class="btn sm ghost" data-act="restore" data-id="${esc(p.id)}" data-idx="${i}">Restaurer cette version</button></div>
      <div class="small pre-wrap">${wordDiff(r.text, p.text)}</div><div class="small muted">(<del>retiré</del> / <ins>ajouté</ins> par rapport au texte actuel)</div></div>`).join("")}</details>`;
}

// LinkedIn : ligne, visuel et aides de méthode d'un brouillon. Les aides ne
// modifient rien : seul « Appliquer » écrit dans le texte.
const TIC_SEV = { haute: "bad", moyenne: "warn" };
const ticsHTML = tics => (tics || []).length ? `<ul class="small tics">${tics.map(t => `<li><span class="pill ${TIC_SEV[t.severity] || ""}">${esc(t.severity)}</span> ${esc(t.rule)} : « ${esc(t.excerpt)} »</li>`).join("")}</ul>` : `<div class="small muted">Aucun tic repéré.</div>`;
const ticsText = tics => (tics || []).length ? `${tics.length} tic(s) repéré(s)` : "aucun tic repéré";
// ---- visuel : dépôt d'une image depuis le navigateur (glisser-déposer ou sélecteur, y compris sur mobile)
const MEDIA_ACCEPT = "image/jpeg,image/png,image/gif";
function mediaLimitsText(l) {
  if (!l) return "";
  if (!l.maxImages) return l.note || "Ce compte ne publie pas de visuel.";
  return `${l.maxImages} image par post · ${l.formats.join(", ")} · ${Math.round(l.maxBytes / 1048576)} Mo au plus${l.maxPixels ? " · moins de 36 millions de pixels" : ""}. ${l.note || ""}`;
}
async function uploadMedia(id, file) {
  const l = (S.mediaLimits || {})[(S.posts.find(x => x.id === id) || {}).account];
  if (l && l.maxBytes && file.size > l.maxBytes) throw new Error(`Image trop lourde : ${Math.round(l.maxBytes / 1048576)} Mo au plus`);
  return api(`/api/posts/${id}/media-file`, undefined, { method: "POST", headers: { "X-XGrowth": "1", "Content-Type": "application/octet-stream" }, body: file }, { 413: "Image trop lourde" });
}
function mediaBox(p) {
  const a = acct(p.account), l = (S.mediaLimits || {})[p.account], li = a?.platform === "linkedin";
  const has = p.mediaFile || p.mediaPath;
  const can = !l || l.maxImages > 0;
  return `<div class="tw-why media-box blk">
    ${has ? `<div class="row media-row">
      ${p.mediaFile ? `<img src="/api/posts/${p.id}/media-file?v=${encodeURIComponent(p.mediaFile)}" alt="${esc(p.mediaAlt || "Aperçu du visuel")}" class="media-thumb">` : ""}
      <div class="fx-1-min0"><div class="small">${p.mediaFile ? "Image enregistrée sur le serveur (copie stable pour la publication programmée)." : `Chemin serveur (ancien mode) : <code>${esc(p.mediaPath)}</code>`}</div></div>
    </div>` : ""}
    ${can ? `<label class="media-drop small muted" data-media-drop="${esc(p.id)}">
      ${I.image} ${has ? "Remplacer l'image : glissez-la ici ou touchez pour choisir" : "Ajouter une image : glissez-la ici ou touchez pour choisir"}
      <input type="file" accept="${MEDIA_ACCEPT}" data-media-file="${esc(p.id)}" class="sr-only"></label>` : ""}
    ${li && has ? `<div class="row row-end mt-8">${field("alt-" + p.id, "Texte alternatif", `<input id="alt-${esc(p.id)}" data-alt="${esc(p.id)}" value="${esc(p.mediaAlt || "")}" placeholder="Décrivez l'image (120 caractères conseillés)">`, "fx-1")}<button class="btn sm" data-act="media-alt" data-id="${esc(p.id)}">Enregistrer le texte</button></div>` : ""}
    ${has ? `<div class="row mt-8"><button class="btn sm ghost" data-act="media-remove" data-id="${esc(p.id)}">Retirer l'image</button></div>` : ""}
    <div class="small muted mt-6">${esc(mediaLimitsText(l))}</div>
    ${p.visualBrief && !has && can ? `<div class="small muted mt-6">Un visuel est proposé mais aucune image n'est associée : le post partira sans image si vous validez.</div>` : ""}
  </div>`;
}
function liTools(p) {
  return `<div class="tw-why blk">
    <div class="row"><label class="small muted" for="li-line-${esc(p.id)}">Ligne</label><select id="li-line-${esc(p.id)}" aria-label="Ligne" data-line="${esc(p.id)}" class="w-auto">${LINES.map(l => `<option ${p.line === l ? "selected" : ""}>${l}</option>`).join("")}</select>
      <span class="spacer"></span><span class="small muted">Aides (sur demande)</span>
      <button class="btn sm ghost" data-act="li-hooks" data-id="${esc(p.id)}">Accroches</button>
      <button class="btn sm ghost" data-act="li-humanize" data-id="${esc(p.id)}">Humanizer</button>
      <button class="btn sm ghost" data-act="li-audit" data-id="${esc(p.id)}">Audit</button>
      <button class="btn sm ghost" data-act="li-tics" data-id="${esc(p.id)}">Contrôle anti-tics</button></div>
    ${p.ticCheckedAt ? `<div class="mt-6"><span class="small muted">Dernier contrôle anti-tics :</span>${ticsHTML(p.tics)}</div>` : ""}
    <div data-li-out="${esc(p.id)}" class="mt-8"></div></div>`;
}

// Consigne de « Réécrire » et lien de « Marquer publié » pas encore envoyés : identifiant du champ -> saisie. Un rendu les
// repose. La consigne est oubliée quand la réécriture a réussi, sauf si elle a changé depuis le clic ; un post publié ou
// rejeté, lui, quitte la liste des brouillons. Pas « change » : un champ retiré par un rendu peut l'émettre, et remettrait
// la consigne qui vient de partir.
const notes = new Map();
document.addEventListener("input", e => {
  const d = e.target?.dataset;
  if (d?.fb || d?.rurl) notes.set(e.target.id, e.target.value);
});

const feedbackRow = (p, hint) => `<div class="feedback">${field("fb-" + p.id, "Demander une retouche", `<input id="fb-${esc(p.id)}" data-fb="${esc(p.id)}" value="${esc(notes.get("fb-" + p.id))}" placeholder="${hint}">`, "fx-1")}<button class="btn sm" data-act="rewrite" data-id="${esc(p.id)}">${I.spark} Réécrire</button></div>`;

// Réponse ou commentaire LinkedIn : on copie le texte et on le poste à la main.
// Pas de « Valider » : l'outil n'envoie jamais un commentaire.
function handActions(p) {
  return `<div class="tw-actions">
    <button class="btn primary sm" data-act="hand-copy" data-id="${esc(p.id)}">Copier</button>
    <button class="btn sm" data-act="hand-done" data-id="${esc(p.id)}">${I.check} Marquer comme traité</button>
    <span class="spacer"></span>
    <button class="btn sm ghost" data-act="save" data-id="${esc(p.id)}">Enregistrer</button>
    <button class="btn sm ghost danger" data-act="reject" data-id="${esc(p.id)}">Rejeter</button>
  </div>
  ${feedbackRow(p, "Plus court, plus direct…")}`;
}

// Panneaux « Choisir l'heure » ouverts : id du brouillon -> créneau saisi. Un rendu les laisse ouverts, avec leur saisie.
const slotDrafts = new Map();
for (const ev of ["input", "change"]) document.addEventListener(ev, e => {
  const id = e.target?.closest?.("[data-at]")?.dataset.at;
  if (id && slotDrafts.has(id)) slotDrafts.set(id, e.target.value);
});

function queueActions(p) {
  const open = slotDrafts.has(p.id);
  return `<div class="tw-actions">
    <button class="btn primary sm" data-act="validate" data-id="${esc(p.id)}">${I.check} Valider</button>
    <button class="btn sm" data-act="validate-at" data-id="${esc(p.id)}" aria-expanded="${open}" aria-controls="at-box-${esc(p.id)}">${I.clock} Choisir l'heure</button>
    <button class="btn sm" data-act="now" data-id="${esc(p.id)}">${I.send} Publier maintenant</button>
    <span class="spacer"></span>
    <button class="btn sm ghost" data-act="save" data-id="${esc(p.id)}">Enregistrer</button>
    <button class="btn sm ghost danger" data-act="reject" data-id="${esc(p.id)}">Rejeter</button>
  </div>
  ${feedbackRow(p, "Plus court, plus direct, ajoute un exemple…")}
  <div id="at-box-${esc(p.id)}" class="row row-end${open ? "" : " hidden"} mt-10" data-at="${esc(p.id)}">${field("at-" + p.id, "Date et heure de publication", `<input id="at-${esc(p.id)}" type="datetime-local" class="w-auto" value="${esc(slotDrafts.get(p.id) || "")}">`)}<button class="btn sm primary" data-act="validate-at-go" data-id="${esc(p.id)}">Planifier</button></div>`;
}

function empty(icon, title, sub, cta) {
  return `<div class="card empty">${icon}<h2>${title}</h2><p>${sub}</p>${cta || ""}</div>`;
}

function accountSelect(id = "acc") {
  const cur = curAcc();
  return field(id, "Compte", `<select id="${id}" class="w-auto">${S.accounts.map(a => `<option value="${esc(a.name)}" ${a.name === cur ? "selected" : ""}>@${esc(a.handle || a.name)}</option>`).join("")}</select>`);
}

// ------------------------------------------------------------------ vues
// ------------------------------------------------------------------ centre de contrôle
const dur = sec => sec < 90 ? `${sec} s` : sec < 5400 ? `${Math.round(sec / 60)} min` : sec < 172800 ? `${Math.round(sec / 3600)} h` : `${Math.round(sec / 86400)} j`;
function vControl(v) {
  const c = S.control || { loops: [], late: [], connections: [], uncertain: [], accounts: [], unmonitored: [] };
  const mine = x => inCtx(x.account);
  const late = c.late.filter(mine), unc = c.uncertain.filter(mine), conns = c.connections.filter(mine);
  const accs = c.accounts.filter(a => inCtx(a.name));
  const stale = c.loops.filter(l => l.stale);
  const tweet = id => (S.posts || []).find(p => p.id === id);
  const sect = (title, n, body, empty) => `<h2>${title}${n ? ` <span class="pill warn">${n}</span>` : ""}</h2>${n ? body : `<div class="card"><span class="muted">${empty}</span></div>`}`;
  const headline = c.ok ? "Tout tourne" : `${c.attention} point${c.attention > 1 ? "s demandent" : " demande"} votre attention`;
  v.innerHTML = `<div class="head"><div><div class="eyebrow">Centre de contrôle</div><h1>${headline}</h1>
      <p>${c.ok ? "Le planificateur passe à l'heure, aucune publication en retard, aucune connexion à renouveler." : "Les points ci-dessous bloquent ou risquent de bloquer une publication."}</p></div></div>
    ${sect("Envois au résultat incertain", unc.length, unc.map(u => `<div class="card bd-bad" role="alert"><div class="row"><span class="pill bad">Incertain</span><b>@${esc(handleOf(u.account))}</b><span class="muted small">${u.since ? rel(u.since) : ""}</span></div>
        <p class="my-8">${esc(u.preview)}</p><p class="small muted">${esc(u.error || "")}</p>
        <p class="small">Ouvrez le compte, vérifiez si ce post est en ligne : renseignez son lien s'il l'est, sinon confirmez qu'il n'est pas parti. Rien n'est renvoyé tant que vous n'avez pas vérifié.</p>
        <div class="row"><button class="btn sm primary" data-act="uncertain-link" data-id="${esc(u.id)}">Il est en ligne : renseigner le lien</button><button class="btn sm" data-act="uncertain-resend" data-id="${esc(u.id)}">Il n'est pas parti : relancer</button></div></div>`).join(""), "Aucun envoi à vérifier.")}
    <h2>Boucles du planificateur${stale.length ? ` <span class="pill warn">${stale.length}</span>` : ""}</h2>${c.loops.map(l => `<div class="card"><div class="row"><b>${esc(l.label)}</b><span class="spacer"></span>${l.lastAt ? `<span class="muted small">dernier passage ${rel(l.lastAt)} (toutes les ${dur(l.everySec)})</span>` : `<span class="muted small">aucun passage connu</span>`}<span class="pill ${l.stale ? "bad" : "ok"}">${l.stale ? (l.lastAt ? "Trop ancien" : "Jamais passé") : "À l'heure"}</span></div>${l.stale ? `<p class="small mt-8">${l.lastAt ? `Dernier passage il y a ${dur(l.ageSec)}.` : ""} Le planificateur est peut-être arrêté : lancez <code>xgrowth run</code> ou <code>xgrowth serve</code>.</p>` : ""}</div>`).join("")}
    ${sect("Publications en retard", late.filter(l => !l.paused).length || late.length, late.map(l => `<div class="card"><div class="row"><span class="pill ${l.paused ? "" : "warn"}">${l.paused ? "Compte en pause" : l.status === "manual" ? "À publier à la main" : "En retard"}</span><b>@${esc(handleOf(l.account))}</b><span class="muted small">prévu ${fmtDate(l.scheduledAt)} · ${dur(l.lateMin * 60)} de retard</span></div>
        <p class="mt-8-b0">${esc(l.preview)}</p>${l.error ? `<p class="small muted mt-4">${esc(l.error)}</p>` : ""}</div>`).join(""), "Aucune publication en retard.")}
    ${sect("Connexions à renouveler", conns.length, conns.map(k => `<div class="card"><div class="row"><span class="pill ${k.state === "expiring" ? "warn" : "bad"}">${{ expired: "Expirée", expiring: "Bientôt expirée", disconnected: "Non connecté", missing: "Jeton absent", invalid: "Configuration invalide" }[k.state] || k.state}</span><b>@${esc(handleOf(k.account))}</b><span class="muted small">${esc(k.backend)}${k.expiresAt ? ` · échéance ${fmtDate(k.expiresAt)}` : ""}</span><span class="spacer"></span>${k.backend === "linkedin" ? `<button class="btn sm primary" data-act="li-connect" data-name="${esc(k.account)}">${k.state === "disconnected" ? "Se connecter" : "Reconnecter"}</button>` : ""}</div><p class="small muted mt-8">${esc(k.detail)}</p></div>`).join(""), "Aucune connexion à renouveler.")}
    ${c.unmonitored.length ? `<p class="hint">Pas de date d'expiration exposée par le backend de : ${c.unmonitored.map(n => "@" + esc(handleOf(n))).join(", ")}. Une panne de connexion apparaît alors comme un échec de publication.</p>` : ""}
    <h2>Pause par compte</h2>
    ${accs.map(a => `<div class="card"><div class="row"><b>@${esc(a.handle || a.name)}</b><span class="pill ${a.paused ? "warn" : "ok"}">${a.paused ? "En pause" : "Actif"}</span>${a.paused && a.since ? `<span class="muted small">depuis ${fmtDate(a.since)}</span>` : ""}<span class="spacer"></span>
        <button class="btn sm ${a.paused ? "primary" : ""}" data-act="pause" data-name="${esc(a.name)}" data-paused="${a.paused ? "0" : "1"}">${a.paused ? "Reprendre la publication" : "Mettre en pause"}</button></div>
        <p class="small muted mt-8">${a.paused ? "Rien ne part pour ce compte ; les posts planifiés attendent la reprise." : "Le planificateur publie les posts validés à leur heure."}</p></div>`).join("")}
    <p class="hint">Mis à jour ${fmtDate(c.at)}. Aucune notification n'est envoyée ailleurs : cette page est le tableau de bord.</p>`;
}

function vHome(v) {
  const now = Date.now(), d30 = now - 30 * 864e5, d7 = now + 7 * 864e5;
  const pub = S.posts.filter(p => inCtx(p.account) && p.status === "published");
  const pub30 = pub.filter(p => new Date(p.publishedAt) > d30);
  const planned = S.posts.filter(p => inCtx(p.account) && (p.status === "scheduled" || p.status === "validated" || p.status === "manual") && p.scheduledAt).sort((a, b) => new Date(a.scheduledAt) - new Date(b.scheduledAt));
  const views = pub30.reduce((s, p) => s + (p.metrics?.views || 0), 0);
  const withM = pub30.filter(p => p.metrics?.views);
  const eng = withM.length ? withM.reduce((s, p) => s + p.metrics.engagementRatePct, 0) / withM.length : 0;
  const c = counts();
  const hour = new Date().getHours();
  const hello = hour < 6 ? "Bonne nuit" : hour < 18 ? "Bonjour" : "Bonsoir";
  const next = planned[0];
  const drafts = S.posts.filter(p => inCtx(p.account) && p.status === "draft" && !isHand(p)).slice(-3).reverse();
  v.innerHTML = `<div class="head home-head"><div><div class="eyebrow">✦ Votre espace de croissance</div><h1>${hello}${who() ? " " + esc(who()) : ""} 👋</h1><p>${c.queue ? `<b>${c.queue}</b> brouillon${c.queue > 1 ? "s" : ""} attend${c.queue > 1 ? "ent" : ""} votre validation.` : "Votre file est vide : c'est le moment de créer."}</p></div>
      <a class="btn primary" href="#/compose">${I.spark} Créer avec l'IA</a></div>
    <div class="kpis">
      <div class="kpi hero"><div class="k">À valider</div><div class="v">${c.queue}</div><div class="s">brouillons en attente</div></div>
      <div class="kpi"><div class="k">Planifiés</div><div class="v">${planned.filter(p => new Date(p.scheduledAt) < d7).length}</div><div class="s">sur 7 jours</div></div>
      <div class="kpi"><div class="k">Publiés</div><div class="v">${pub30.length}</div><div class="s">sur 30 jours</div></div>
      <div class="kpi"><div class="k">Vues</div><div class="v">${nf(views)}</div><div class="s">sur 30 jours</div>${sparkline(pub30)}</div>
      <div class="kpi"><div class="k">Engagement</div><div class="v">${eng.toFixed(1)} %</div><div class="s">moyen par post</div></div>
    </div>
    <h2>Écrire vite</h2>${composerBox("home")}
    <div class="grid2 mt-4">
      <div><h2>Prochains posts</h2>${next ? `<div class="qlist" data-dropqueue>${planned.slice(0, 6).map((p, i, list) => queueTile(p, list)).join("")}</div>
        <p class="hint">Changez l'ordre avec Monter et Descendre, ou en glissant une tuile : il vaut compte par compte, et les heures suivent la programmation du compte. Déposez ici un brouillon pour le valider à cet endroit.</p>`
        : `<div class="qlist" data-dropqueue>${empty(I.cal, "Rien de planifié", "Validez un brouillon, ou glissez-le ici : il prend le prochain créneau libre.")}</div>`}</div>
      <div><h2>Derniers brouillons</h2>${drafts.length ? drafts.map(p => `<div class="draft-drag" draggable="true" data-drag="draft" data-id="${esc(p.id)}">${tweetCard(p, "home")}</div>`).join("") : empty(I.inbox, "Aucun brouillon", "Générez-en depuis Créer ou la Veille.")}</div>
    </div>`;
  bindComposer(v, "home");
  bindDnD(v);
}

// viewsKnown absent et views à 0 : le nombre de vues est inconnu, ce n'est pas un zéro (voir Metrics, store.go)
const hasViews = m => !!m && (!!m.viewsKnown || m.views > 0);
function sparkline(posts) {
  const pts = posts.filter(p => hasViews(p.metrics)).sort((a, b) => new Date(a.publishedAt) - new Date(b.publishedAt)).map(p => p.metrics.views);
  if (pts.length < 2) return "";
  const min = Math.min(...pts), max = Math.max(...pts), prev = pts[pts.length - 2], last = pts[pts.length - 1];
  const scaleMax = max || 1, w = 160, h = 40;
  const d = pts.map((y, i) => `${(i / (pts.length - 1)) * w},${h - (y / scaleMax) * (h - 4) - 2}`).join(" ");
  const trend = last > prev ? "en hausse" : last < prev ? "en baisse" : "stable";
  const label = `Évolution des vues sur ${pts.length} posts : minimum ${nf(min)}, maximum ${nf(max)}, dernier ${nf(last)}, ${trend} par rapport au précédent`;
  return `<svg class="spark" viewBox="0 0 ${w} ${h}" preserveAspectRatio="none" role="img" aria-label="${esc(label)}"><defs><linearGradient id="sg" x1="0" x2="1"><stop offset="0" stop-color="var(--chart-start)"/><stop offset="1" stop-color="var(--chart-end)"/></linearGradient></defs><polyline points="${d}" fill="none" stroke="url(#sg)" stroke-width="2.5" stroke-linejoin="round" stroke-linecap="round"/></svg>`;
}

// ------------------------------------------------------------------ glisser-déposer de la file
// Les heures viennent toujours de la programmation des comptes : réordonner
// redistribue les heures déjà calculées, déposer sur un jour prend le premier
// créneau libre de ce jour, déposer un brouillon le valide (signé) à cet endroit.

const canMove = p => p.status === "scheduled" && !p.campaignId;
function excerpt(text) {
  const t = [...String(text || "").replace(/\s+/g, " ").trim()];
  return t.length > 50 ? t.slice(0, 50).join("").trimEnd() + "…" : t.join("");
}
// Le post tel qu'un bouton le nomme : compte, date, début du texte.
const postName = p => `le post de ${isLI(p.account) ? "" : "@"}${handleOf(p.account)}, ${fmtDate(p.status === "published" ? p.publishedAt : p.scheduledAt)} : « ${excerpt(p.text)} »`;
// Monter et Descendre, partout où la file s'affiche (list : les posts affichés, dans l'ordre). Le serveur redistribue
// les heures compte par compte : le post change de place avec son voisin du même compte, jamais avec celui d'un autre.
function moveButtons(list, p) {
  const mine = list.filter(x => canMove(x) && x.account === p.account), i = mine.findIndex(x => x.id === p.id);
  const btn = (d, arrow, verb) => {
    const other = mine[i + d];
    return `<button type="button" class="btn sm ghost" data-act="q-move" data-id="${esc(p.id)}" data-d="${d}"${other ? ` data-with="${esc(other.id)}"` : " disabled"} aria-label="${esc(`${verb} ${postName(p)}`)}"><span aria-hidden="true">${arrow}</span> ${verb}</button>`;
  };
  return `<div class="qmv">${btn(-1, "↑", "Monter")}${btn(1, "↓", "Descendre")}</div>`;
}

function queueTile(p, list = [p]) {
  const drag = canMove(p);
  return `<div class="qtile ${drag ? "" : "fixed"}"${drag ? ` draggable="true" data-drag="planned" data-id="${esc(p.id)}"` : ""}>
    <div class="row"><span class="qt-when">${p.status === "validated" ? "Dans la minute" : esc(fmtDate(p.scheduledAt))}</span><span class="small muted">@${esc(handleOf(p.account))}</span><span class="spacer"></span>${drag ? `<span class="qt-grip" aria-hidden="true">⋮⋮</span>` : ""}</div>
    <div class="qt-text">${esc(p.text)}</div>${drag ? moveButtons(list, p) : ""}</div>`;
}

let DRAG = null;
function clearMarks() { $$(".drop-before,.drop-end,.drop-on").forEach(x => x.classList.remove("drop-before", "drop-end", "drop-on")) }
function dropBefore(list, y) {
  return $$(":scope > [data-drag]", list).filter(el => el.dataset.id !== DRAG?.id)
    .find(el => { const r = el.getBoundingClientRect(); return y < r.top + r.height / 2 }) || null;
}

function bindDnD(root) {
  $$("[data-drag]", root).forEach(el => {
    el.addEventListener("dragstart", e => {
      DRAG = { id: el.dataset.id, kind: el.dataset.drag };
      el.classList.add("dragging");
      e.dataTransfer.effectAllowed = "move";
      e.dataTransfer.setData("text/plain", el.dataset.id);
    });
    el.addEventListener("dragend", () => { el.classList.remove("dragging"); clearMarks(); DRAG = null });
  });
  $$("[data-dropqueue]", root).forEach(list => {
    list.addEventListener("dragover", e => {
      if (!DRAG) return;
      e.preventDefault();
      clearMarks();
      const b = dropBefore(list, e.clientY);
      b ? b.classList.add("drop-before") : list.classList.add("drop-end");
    });
    list.addEventListener("dragleave", e => { if (!list.contains(e.relatedTarget)) clearMarks() });
    list.addEventListener("drop", e => { e.preventDefault(); const d = DRAG, b = dropBefore(list, e.clientY); clearMarks(); if (d) dropOnQueue(list, d, b) });
  });
  $$("[data-dropday]", root).forEach(day => {
    day.addEventListener("dragover", e => { if (DRAG?.kind !== "planned") return; e.preventDefault(); clearMarks(); day.classList.add("drop-on") });
    day.addEventListener("dragleave", e => { if (!day.contains(e.relatedTarget)) day.classList.remove("drop-on") });
    day.addEventListener("drop", e => {
      e.preventDefault(); clearMarks();
      const d = DRAG;
      if (d?.kind === "planned") run(null, () => api(`/api/posts/${d.id}/move`, { day: day.dataset.dropday }), movedMsg(r => `Reprogrammé ${fmtDate(r.scheduledAt)}`));
    });
  });
}

const ORDER_MSG = "Nouvel ordre enregistré : les heures suivent la programmation";
// Message d'un déplacement : une réussite ne s'affiche que si une heure a vraiment changé. Les heures d'avant sont
// relevées à l'appel, donc avant la requête.
function movedMsg(ok) {
  const before = new Map(S.posts.map(p => [p.id, +new Date(p.scheduledAt)]));
  return r => {
    if ([r].flat().some(p => before.get(p.id) !== +new Date(p.scheduledAt))) return typeof ok === "function" ? ok(r) : ok;
    announce("Rien n'a changé : ce post garde sa place et son heure");
    return "";
  };
}
// La carte d'un post, prête à recevoir le focus quand le bouton utilisé a disparu.
function postCard(id) {
  const el = $(`#view article[data-id="${CSS.escape(id)}"]`);
  if (el) el.tabIndex = -1;
  return el;
}
// Déplacement par bouton. Un second clic rapproché est ignoré : après le premier, la ligne a bougé, et le pointeur
// est peut-être déjà sur un autre post.
const MOVE_GAP = 500;
let moving = false, movedAt = -Infinity;
async function moveByButton(b, fn, ok) {
  if (moving || Date.now() - movedAt < MOVE_GAP) return;
  const { act, id, d } = b.dataset;
  moving = true;
  try { await run(null, fn, movedMsg(ok)) } catch {} finally { moving = false; movedAt = Date.now() }
  // le focus suit le post : le même bouton, l'autre de sa ligne s'il vient de s'éteindre, ou sa ligne dans la file si
  // le post a quitté la semaine affichée. Un focus parti ailleurs y reste.
  const at = document.activeElement;
  if (at && at !== document.body && at.id !== "view" && !(at.dataset.act === act && at.dataset.id === id)) return;
  const btns = $$(`[data-act="${act}"][data-id="${CSS.escape(id)}"]`).filter(x => !x.disabled);
  (btns.find(x => x.dataset.d === d) || btns[0] || postCard(id))?.focus();
}
document.addEventListener("keydown", e => {
  // un appui ne ferme qu'une chose : le menu mobile d'abord (écouteur plus bas), le message à l'appui suivant
  if (e.key === "Escape" && !mobileMenuOpen && !e.altKey && !e.ctrlKey && !e.metaKey && !e.defaultPrevented) {
    const last = $$("#toasts .toast").sort((a, b) => b._seq - a._seq)[0];
    if (last) { e.preventDefault(); last._dismiss(); return }
  }
});

async function dropOnQueue(list, d, before) {
  if (d.kind === "draft") {
    let by = who();
    if (!by) { by = (prompt("Votre nom, pour signer la validation :") || "").trim(); if (!by) return; store.set("who", by) }
    return run(null, async () => {
      await pushEdit(d.id);
      return api(`/api/posts/${d.id}/schedule`, { by, before: before?.dataset.id || "" });
    }, r => `Validé et planifié ${fmtDate(r.scheduledAt)}`);
  }
  const ids = $$(":scope > [data-drag=planned]", list).map(el => el.dataset.id).filter(id => id !== d.id);
  const i = before ? ids.indexOf(before.dataset.id) : -1;
  ids.splice(i < 0 ? ids.length : i, 0, d.id);
  if (ids.length < 2) return;
  return run(null, () => api("/api/schedule/reorder", { ids }), movedMsg(ORDER_MSG));
}

function composerBox(ctx) {
  if (!S.accounts.length) return empty(I.gear, "Aucun compte", "Ajoutez un compte X dans les réglages.", `<a class="btn primary" href="#/settings">Réglages</a>`);
  return `<div class="composer glow"><label class="l l-m0" for="brief-${ctx}">Sujet ou idée de post</label><textarea id="brief-${ctx}" placeholder="De quoi voulez-vous parler ? Un sujet, une anecdote, une idée en vrac… (vide = idées originales)">${esc(store.get("brief", ""))}</textarea>
    <div class="bar">${accountSelect("acc-" + ctx)}
      ${field("type-" + ctx, "Type de post", `<select id="type-${ctx}" class="w-auto type-sel" title="Type de post">${typeOptions(curAcc())}</select>`, typesFor(acct(curAcc())).length ? "" : "hidden")}
      ${segGroup("Nombre de brouillons", [1, 3, 5].map(n => [n, n === +store.get("n", 3), `data-n="${n}"`]), "n-" + ctx)}
      <span class="small muted">brouillon(s) par ${esc(providerName(S.ai?.provider))}</span><span class="spacer"></span>
      <button class="btn primary" data-act="generate" data-ctx="${ctx}">${I.spark} Générer</button></div></div>
    <div id="gen-${ctx}"></div>`;
}

function bindComposer(v, ctx) {
  const ta = $("#brief-" + ctx, v);
  if (!ta) return;
  ta.oninput = () => store.set("brief", ta.value);
  ta.onkeydown = e => { if ((e.metaKey || e.ctrlKey) && e.key === "Enter") $(`[data-act=generate][data-ctx=${ctx}]`, v).click() };
  bindSeg("#n-" + ctx, v, b => store.set("n", b.dataset.n));
  $("#acc-" + ctx, v).onchange = e => {
    store.set("acc", e.target.value);
    $$("[data-ctx]").forEach(x => { x.value = e.target.value });
    const sel = $("#type-" + ctx, v);
    sel.innerHTML = typeOptions(e.target.value);
    sel.closest(".field-col").classList.toggle("hidden", !typesFor(acct(e.target.value)).length);
  };
}

function typeOptions(accName) {
  const types = typesFor(acct(accName)), next = S.typeMix?.[accName]?.next;
  return `<option value="">Type : au choix de l'IA${next ? ` (priorité : ${esc(types.find(t => t.key === next)?.label || next)})` : ""}</option>` +
    types.map(t => `<option value="${esc(t.key)}">${esc(t.label)}</option>`).join("");
}

// filtre par ligne éditoriale LinkedIn (liste et calendrier)
function lineFilter() {
  if (!(S.accounts || []).some(a => a.platform === "linkedin")) return "";
  const cur = store.get("lineFilter", "");
  return `<select data-line-filter class="w-auto" aria-label="Filtrer par ligne"><option value="">Toutes les lignes</option>${LINES.map(l => `<option ${cur === l ? "selected" : ""}>${l}</option>`).join("")}</select>`;
}

function vQueue(v) {
  const lf = store.get("lineFilter", "");
  const ps = S.posts.filter(p => inCtx(p.account) && (p.status === "draft" || p.status === "failed") && !p.campaignId && !isHand(p) && (!lf || p.line === lf)).slice().reverse();
  v.innerHTML = `<div class="head"><div><h1>À valider</h1><p>Relisez, retouchez, validez. Rien ne part sur X ni sur LinkedIn sans votre feu vert.</p></div>
    <div class="row">${lineFilter()}<label class="small muted" for="who">Validé par</label><input id="who" value="${esc(who())}" placeholder="Votre nom" autocomplete="name" class="w-150"></div></div>
    ${ps.length ? ps.map(p => tweetCard(p, "edit")).join("") : empty(I.check, "Tout est validé", "Aucun brouillon en attente.", `<a class="btn primary" href="#/compose">${I.spark} Créer des posts</a>`)}`;
  $("#who", v).oninput = e => store.set("who", e.target.value.trim());
  bindDraftEditors(v);
}

function vCompose(v) {
  v.innerHTML = `<div class="head"><div><h1>Créer</h1><p>${esc(providerName(S.ai?.provider))} écrit dans votre voix, avec vos leçons et ce qui a marché.</p></div></div>
    ${composerBox("compose")}
    ${ideaBank()}
    <h2>Répondre ou citer un post X</h2>
    <div class="card"><div class="row row-end" data-create="reply">${field("ref", "Lien du post X", `<input id="ref" placeholder="https://x.com/…/status/…">`, "fx-1")}
      <button class="btn" data-act="mk-reply">${I.reply} Réponse</button><button class="btn" data-act="mk-quote">${I.quote} Citation</button></div></div>
    <h2>Écrire soi-même</h2>
    <div class="card" data-create="post"><label class="l l-m0" for="manual">Texte du post</label><textarea id="manual" placeholder="Votre post…"></textarea>
      <div class="row mt-10"><label class="small muted fx-1">${I.image} Visuel (facultatif) <input id="media" type="file" accept="${MEDIA_ACCEPT}"></label><button class="btn" data-act="manual">Ajouter aux brouillons</button></div></div>`;
  bindComposer(v, "compose");
}

const IDEA_STATUS = { proposed: ["Proposée", "warn"], kept: ["Retenue", "ok"], drafted: ["Rédigée", ""], dismissed: ["Écartée", ""] };
function ideaBank() {
  const accs = S.accounts.filter(a => a.ideas?.enabled || (S.ideas || []).some(i => i.account === a.name));
  if (!accs.length) return `<h2>Banque d'idées</h2><div class="card"><p class="small muted m-0">L'IA peut vous proposer des idées de posts originaux (angle et intérêt pour votre audience), que vous retenez ou écartez avant de les faire rédiger. Activez « Proposer des idées de posts originaux » dans Réglages › votre compte › Affiner l'IA.</p></div>`;
  const cur = accs.find(a => a.name === ctxName()) || accs.find(a => a.name === curAcc()) || accs[0];
  const ideas = (S.ideas || []).filter(i => accs.some(a => a.name === i.account) && i.status !== "dismissed").slice().reverse();
  const open = ideas.filter(i => i.status !== "drafted"), done = ideas.filter(i => i.status === "drafted").slice(0, 6);
  const card = i => `<div class="idea"><div class="row"><b class="fx-1">${esc(i.title)}</b><span class="pill ${IDEA_STATUS[i.status][1]}">${IDEA_STATUS[i.status][0]}</span></div>
    <div class="small"><span class="muted">Angle :</span> ${esc(i.angle)}</div><div class="small"><span class="muted">Pourquoi :</span> ${esc(i.why)}</div>
    <div class="row mt-8"><span class="small faint">@${esc(handleOf(i.account))} · ${rel(i.createdAt)}</span><span class="spacer"></span>
      ${i.status === "drafted" ? `<a class="btn ghost sm" href="#/queue">Voir le brouillon</a>` : `${i.status === "proposed" ? `<button class="btn sm" data-act="idea-keep" data-id="${esc(i.id)}">Retenir</button>` : ""}<button class="btn ghost sm" data-act="idea-dismiss" data-id="${esc(i.id)}">Écarter</button><button class="btn primary sm" data-act="idea-draft" data-id="${esc(i.id)}">${I.spark} Rédiger</button>`}</div></div>`;
  return `<h2>Banque d'idées</h2><div class="card"><div class="row"><select id="idea-acc" class="w-auto" aria-label="Compte">${accs.map(a => `<option value="${esc(a.name)}" ${a === cur ? "selected" : ""}>@${esc(a.handle || a.name)}</option>`).join("")}</select>
    <span class="small muted">${cur.ideas?.perRequest || 5} idée(s) par demande${cur.ideas?.autoDraft ? ", rédigées directement" : ""}</span><span class="spacer"></span>${cur.ideas?.enabled ? `<button class="btn" data-act="idea-suggest">${I.bulb} Proposer des idées</button>` : ""}</div>
    ${open.length ? `<div class="ideas">${open.map(card).join("")}</div>` : `<p class="hint">Aucune idée en attente.</p>`}
    ${done.length ? `<details class="tune mt-12"><summary>Idées déjà rédigées (${done.length})</summary><div class="ideas">${done.map(card).join("")}</div></details>` : ""}</div>`;
}

const evOpen = new Set(); // cartes dépliées : un rendu les laisse dépliées
const evMoreText = open => open ? "Réduire" : "Lire la suite";
const evMoreName = (p, open) => `${evMoreText(open)} : ${postName(p)}`;
// Caché tant que syncEvMore n'a pas mesuré le texte. L'id est stable : le nom du bouton, lui, change avec son état.
function evMore(p) {
  const id = esc(p.id), open = evOpen.has(p.id);
  return `<button type="button" id="ev-more-${id}" class="btn sm ghost ev-toggle" data-act="ev-toggle" data-id="${id}" aria-expanded="${open}" aria-controls="ev-text-${id}" aria-label="${esc(evMoreName(p, open))}" hidden>${evMoreText(open)}</button>`;
}
// Le bouton n'est là que si le texte est coupé ou déplié. Celui qui a le focus reste, sinon le focus se perdrait.
function syncEvMore() {
  for (const b of $$(".ev-toggle")) {
    const x = $(".x", b.closest(".ev"));
    b.hidden = !(evOpen.has(b.dataset.id) || x.scrollHeight > x.clientHeight + 1 || b === document.activeElement);
  }
}
window.addEventListener("resize", syncEvMore);

function vCalendar(v) {
  // un calendrier = un compte : les jours et les heures sont ceux de son fuseau (celui que le serveur utilise pour programmer)
  const a = acct(curAcc());
  if (!a) return v.innerHTML = `<div class="head"><div><h1>Calendrier</h1></div></div>${empty(I.gear, "Aucun compte", "Ajoutez un compte dans les réglages.", `<a class="btn primary" href="#/settings">Réglages</a>`)}`;
  const zone = TZ.zoneOf(a), off = +store.get("weekOff", 0);
  const today = TZ.dayKeyIn(Date.now(), zone), days = TZ.weekDays(today, off);
  const lf = store.get("lineFilter", ""), mine = p => p.account === a.name && (!lf || p.line === lf);
  const evs = S.posts.filter(p => mine(p) && ["scheduled", "validated", "publishing", "manual", "published"].includes(p.status))
    .map(p => { const t = p.status === "published" ? p.publishedAt : p.scheduledAt; return { p, t: new Date(t), day: TZ.dayKeyIn(t, zone) } });
  const planned = S.posts.filter(p => mine(p) && (p.status === "scheduled" || p.status === "validated" || p.status === "manual")).sort((a, b) => new Date(a.scheduledAt) - new Date(b.scheduledAt));
  const ev = e => `<div class="ev${e.p.status === "published" ? " pub" : ""}${evOpen.has(e.p.id) ? " expanded" : ""}"${canMove(e.p) ? ` draggable="true" data-drag="planned" data-id="${esc(e.p.id)}"` : ""}><div class="t">${TZ.timeIn(e.t, zone)} · ${isLI(e.p.account) ? "" : "@"}${esc(handleOf(e.p.account))} ${linePill(e.p)}${e.p.status === "published" ? ` <span class="pill ev-pub">Publié</span>` : ""}</div><div class="x" id="ev-text-${esc(e.p.id)}">${esc(e.p.text)}</div>${evMore(e.p)}
    ${canMove(e.p) ? `<div class="evmv"><button class="btn sm ghost" data-act="ev-move" data-id="${esc(e.p.id)}" data-day="${e.day}" data-d="-1" aria-label="${esc("Jour précédent : déplacer " + postName(e.p))}" title="Jour précédent">${I.arrowL}</button><button class="btn sm ghost" data-act="ev-move" data-id="${esc(e.p.id)}" data-day="${e.day}" data-d="1" aria-label="${esc("Jour suivant : déplacer " + postName(e.p))}" title="Jour suivant">${I.arrowR}</button></div>` : ""}</div>`;
  const q = p => canMove(p)
    ? `<div draggable="true" data-drag="planned" data-id="${esc(p.id)}" class="qrow">${tweetCard(p, "planned")}${moveButtons(planned, p)}</div>`
    : tweetCard(p, "planned");
  v.innerHTML = `<div class="head"><div><h1>Calendrier</h1><p>${planned.length} post${planned.length > 1 ? "s" : ""} planifié${planned.length > 1 ? "s" : ""} pour ${isLI(a.name) ? "" : "@"}${esc(a.handle || a.name)}. <span class="tzlabel" title="Les jours et les heures suivent le fuseau du compte, pas celui de votre navigateur">Heures : ${esc(TZ.zoneLabel(zone))}${zone !== TZ.browserZone() ? ` · votre navigateur : ${esc(TZ.zoneLabel(TZ.browserZone()))}` : ""}</span></p></div>
    <div class="row">${S.accounts.length > 1 ? ctxSelect(false, "cal-acc") : ""}${lineFilter()}<button class="btn sm" data-act="week" data-d="-1" aria-label="Semaine précédente">${I.arrowL}</button><button class="btn sm" data-act="week" data-d="0">Cette semaine</button><button class="btn sm" data-act="week" data-d="1" aria-label="Semaine suivante">${I.arrowR}</button><button class="btn sm" data-act="publish-due">${I.send} Publier ce qui est dû</button></div></div>
    <div class="week" ${scroller("Calendrier de la semaine", a.name + "|" + days[0])}>${days.map(k => `<div class="day${k === today ? " today" : ""}"${k === today ? ' aria-current="date"' : ""} data-dropday="${k}"><div class="d">${TZ.dayLabel(k)}<b>${TZ.dayNum(k)}</b>${k === today ? `<span class="pill accent day-today">Aujourd'hui</span>` : ""}</div>
      ${evs.filter(e => e.day === k).sort((x, y) => x.t - y.t).map(ev).join("")}</div>`).join("")}</div>
    <h2>File de publication</h2>${planned.length ? `<p class="hint mt-n6">Glissez un post sur un jour pour le caler au premier créneau libre de ce jour, ou dans la file pour changer l'ordre. Au clavier ou sur mobile : les boutons ← → d'un post changent son jour, Monter et Descendre changent son rang dans la file.</p>
      <div data-dropqueue>${planned.map(q).join("")}</div>` : empty(I.cal, "Rien de planifié", "Les posts validés apparaissent ici.")}`;
  bindDnD(v);
}

// « Nouveau » : contenus récupérés depuis la visite précédente de la veille. La
// référence est figée à l'entrée sur la page (les badges restent pendant la
// visite, même après un rafraîchissement), puis la visite est enregistrée.
let watchBaseline;
const isNew = i => watchBaseline === null || (watchBaseline && new Date(i.fetchedAt) > new Date(watchBaseline));

function vWatch(v) {
  if (watchBaseline === undefined) {
    watchBaseline = S.settings.watchSeenAt || null;
    api("/api/watch/seen", {}).then(r => { if (S) S.settings.watchSeenAt = r.watchSeenAt }).catch(() => {});
  }
  const f = store.get("wf", "pending");
  const fresh = (S.items || []).filter(i => inCtx(i.account) && i.status === "pending" && isNew(i)).length;
  const filtered = (S.items || []).filter(i => inCtx(i.account) && (f === "all" || i.status === f));
  const items = f === "pending" ? sortItems(filtered) : filtered.slice().reverse();
  const targets = S.accounts.filter(a => inCtx(a.name)).flatMap(a => (a.watch || []).map(w => ({ ...w, account: a.name })));
  const lab = { pending: "À trier", kept: "Gardés", drafted: "Rédigés", ignored: "Ignorés", all: "Tout" };
  v.innerHTML = `<div class="head"><div><h1>Veille${fresh ? ` <span class="pill new" title="Récupérés depuis votre dernière visite">${fresh} nouveau${fresh > 1 ? "x" : ""}</span>` : ""}</h1><p>Les comptes et recherches que vous suivez. L'IA trie, vous choisissez quoi en faire.</p></div>
    <div class="row"><button class="btn sm" data-act="fetch">${I.refresh} Actualiser</button><button class="btn sm" data-act="bookmarks">Importer mes signets</button><button class="btn primary sm" data-act="triage">${I.spark} Trier avec l'IA</button></div></div>
    <div class="card"><div class="row row-end" data-create="watch">${accountSelect("wacc")}
      ${segGroup("Type de cible", TARGET_KINDS, "wk")}
      ${field("wv", "Cible à suivre", `<input id="wv" placeholder="@handle à suivre">`, "fx-1")}${field("we", "Fréquence de relevé", `<select id="we" class="w-auto"><option value="30">toutes les 30 min</option><option value="60" selected>toutes les heures</option><option value="240">toutes les 4 h</option><option value="1440">une fois par jour</option></select>`)}
      <button class="btn primary sm" data-act="watch-add">Suivre</button></div>
      ${targets.length ? `<div class="chips mt-12">${targets.map(t => `<span class="chip">${t.kind === "user" ? "@" : "🔎 "}${esc(t.value)} <button data-act="watch-rm" data-id="${esc(t.id)}" class="link-btn rm-x" title="Retirer" aria-label="Retirer ${esc(t.value)}">✕</button></span>`).join("")}</div>` : `<p class="hint">Suivez des comptes inspirants, des concurrents ou une recherche X (ex. <code>agents IA lang:fr -is:retweet</code>).</p>`}
      <div class="row row-end mt-12" data-create="item">${field("iref","Ajouter un post précis", `<input id="iref" placeholder="Lien x.com">`, "fx-1")}<button class="btn sm" data-act="item-add">Ajouter</button></div></div>
    <div class="row my-seg">${segGroup("Filtrer la veille", Object.entries(lab).map(([k, l]) => [l, k === f, `data-act="wf" data-f="${k}"`]))}</div>
    ${f === "pending" && items.some(i => i.suggestion) ? `<p class="small muted m-hint">L'IA classe les contenus et signale ceux qui méritent un post. Rien n'est ignoré sans votre clic.</p>` : ""}
    ${items.length ? `<div class="items-grid">${items.slice(0, 120).map(itemCard).join("")}</div>` : empty(I.radar, "Rien ici", f === "pending" ? "Actualisez la veille ou ajoutez des cibles." : "Aucun contenu dans cette catégorie.")}`;
  // #wv cherché dans la page : un formulaire remis par createRestore n'est plus dans v
  // changer de type efface l'erreur : un nom de compte refusé peut être une recherche valable
  bindSeg("#wk", v, b => { clearFieldError($("#wv")); $("#wv").placeholder = b.dataset.k === "user" ? "@handle à suivre" : "Requête X : agents IA lang:fr -is:retweet" });
}
const TARGET_KINDS = [["Compte", true, 'data-k="user"'], ["Recherche", false, 'data-k="search"']];

// Ordre « à trier » : suggérés par l'IA (meilleur score d'abord), puis pas encore
// notés (plus récents d'abord), puis jugés peu pertinents.
function itemRank(i) { return i.suggestion === "keep" ? 0 : i.suggestion === "skip" ? 2 : 1 }
function sortItems(items) {
  return items.slice().sort((a, b) => itemRank(a) - itemRank(b) || (b.score || 0) - (a.score || 0) || new Date(b.fetchedAt) - new Date(a.fetchedAt));
}

// Répondre et Citer n'ont de sens que pour un post X (identifiant numérique),
// pas pour une entrée de changelog, un dépôt GitHub ou une news.
const isXPost = i => /^\d{1,25}$/.test(String(i.tweetId || "")) && /(^|\/\/)(x|twitter)\.com\//.test(String(i.url || "https://x.com/"));

// Contenu que l'automatisme n'essaie plus (S.aiStopped, déduit des compteurs
// par le serveur) : la mention dit comment le reprendre à la main.
function stoppedNote(i) {
  const has = k => (S.aiStopped?.[k] || []).includes(i.id), ways = [];
  if (has("triage")) ways.push(`Pour le trier, cliquez « Trier avec l'IA »${isRedditItem(i) ? " dans la Veille" : ""}. Si le tri échoue encore, cliquez « Ignorer ».`);
  if (has("news")) ways.push("Pour rédiger l'actualité, cliquez « En faire un post ».");
  return ways.length ? stoppedBox(ways.join(" ")) : "";
}
const stoppedBox = how => `<p class="ai-stopped">${I.alert}<span><b>Essais automatiques arrêtés.</b> ${esc(how)}</span></p>`;

function itemCard(i) {
  if (isRedditItem(i)) return redditItemCard(i); // Reddit : fil à commenter, jamais un post X
  const src = i.source.replace("watch:user:", "@").replace("watch:search:", "🔎 ").replace("bookmarks", "signet").replace("manual", "ajout manuel");
  const sugg = i.suggestion === "keep" ? `<span class="pill ok" title="Suggestion de l'IA">${icon("spark", "ico-12")} Suggéré · ${i.score}/10</span>`
    : i.suggestion === "skip" ? `<span class="pill" title="Suggestion de l'IA : rien n'est ignoré sans vous">Peu pertinent · ${i.score}/10</span>` : "";
  const st = { kept: '<span class="pill accent">Gardé</span>', drafted: '<span class="pill ok">Rédigé</span>', ignored: '<span class="pill bad">Ignoré</span>' }[i.status] || "";
  const url = safeURL(i.url);
  return `<article class="card icard ${i.suggestion === "skip" && i.status === "pending" ? "dim" : ""}">
    <div class="ic-head"><div class="av sm">${esc((i.author || "?")[0])}</div><div class="ic-who"><b>@${esc(i.author)}</b><span class="small muted">${rel(i.fetchedAt)} · ${esc(src)}</span></div>${isNew(i) ? `<span class="pill new" title="Récupéré depuis votre dernière visite">Nouveau</span>` : ""}</div>
    ${sugg || st ? `<div class="ic-pills">${sugg}${st}</div>` : ""}
    <div class="ic-text">${esc(i.text)}</div>
    ${stoppedNote(i)}
    <div class="small muted">${metricGlyph("♥", "J'aime")} ${nf(i.likes)} · ${metricGlyph("👁", "Vues")} ${hasViews(i) ? nf(i.views) : NA}${url ? ` · <a href="${esc(url)}" target="_blank" rel="noopener">Ouvrir sur X</a>` : ""}</div>
    ${i.reason ? `<div class="tw-why ic-why">${I.bulb}<span>${esc(i.reason)}${i.angle ? ` — <b>angle :</b> ${esc(i.angle)}` : ""}</span></div>` : ""}
    <div class="ic-actions">
      <button class="btn primary sm" data-act="item-draft" data-id="${esc(i.id)}" data-acc="${esc(i.account)}">${I.spark} En faire un post</button>
      <div class="ic-row">
        ${isXPost(i) ? `<button class="btn sm ghost" data-act="item-reply" data-tid="${esc(i.tweetId)}" data-acc="${esc(i.account)}" title="Rédiger une réponse">${I.reply} Répondre</button>
        <button class="btn sm ghost" data-act="item-quote" data-tid="${esc(i.tweetId)}" data-acc="${esc(i.account)}" title="Rédiger une citation">${I.quote} Citer</button>` : ""}
        <span class="spacer"></span>
        ${i.status !== "kept" ? `<button class="btn sm ghost" data-act="item-st" data-st="kept" data-id="${esc(i.id)}">Garder</button>` : ""}
        ${i.status !== "ignored" ? `<button class="btn sm ghost" data-act="item-st" data-st="ignored" data-id="${esc(i.id)}">Ignorer</button>` : `<button class="btn sm ghost" data-act="item-st" data-st="pending" data-id="${esc(i.id)}">Remettre à trier</button>`}
      </div></div></article>`;
}

// Une donnée absente s'affiche « indisponible », jamais 0 (null côté serveur).
const NA = `<span class="muted na" title="Mesure absente, ce n'est pas un zéro">indisponible</span>`;
const nOrNA = n => n == null ? NA : nf(n);
const pctOrNA = n => n == null ? NA : n.toFixed(1) + " %";
const STAT_DAYS = [["7", "7 derniers jours"], ["30", "30 derniers jours"], ["90", "90 derniers jours"], ["0", "Tout l'historique"]];
let statSeq = 0;
// Dernières statistiques reçues, tant qu'on reste sur Performances : un rendu les montre aussitôt. Sans elles, les
// tableaux n'arriveraient qu'avec la réponse, une fois le focus et le défilement déjà reposés.
let statLast = null; // { key, st }

function statFresh(p) {
  if (!p.measured) return `<span class="muted">${esc(p.unavailable || "indisponible")}</span>`;
  return p.measuredAt ? `${fmtDate(p.measuredAt, { dateStyle: "short", timeStyle: "short" })}${p.late ? "" : ` <span class="pill" title="Relevé précoce : les chiffres vont encore bouger">précoce</span>`}` : NA;
}

function statCompare(title, groups) {
  if (!groups?.length) return "";
  return `<div class="card tbl-wrap" ${scroller("Comparaison : " + title)}><table><thead><tr><th scope="col">${esc(title)}</th><th scope="col" class="num">Posts</th><th scope="col" class="num">Eng. médian</th><th scope="col" class="num">Vues</th></tr></thead><tbody>
    ${groups.map(g => `<tr><td>${esc(g.label)}</td><td class="num">${g.posts}</td><td class="num">${pctOrNA(g.medianEngagement)}${g.withEngagement && g.withEngagement < g.posts ? ` <span class="small muted">(${g.withEngagement}/${g.posts})</span>` : ""}</td><td class="num">${nOrNA(g.views)}${g.views != null && g.viewsPosts < g.posts ? ` <span class="small muted">(${g.viewsPosts}/${g.posts})</span>` : ""}</td></tr>`).join("")}</tbody></table></div>`;
}

function statFollowers(list) {
  return list.map(f => {
    const acc = acct(f.account), name = (acc && !isLI(f.account) ? "@" : "") + (acc?.handle || f.account);
    if (!f.available || !f.points.length) return `<div class="card"><b>${esc(name)}</b> · abonnés : ${NA} <span class="small muted">${esc((f.unavailable || "").replace(/^indisponible : /, ""))}</span></div>`;
    const last = f.points[f.points.length - 1];
    return `<div class="card"><b>${esc(name)}</b> · ${nf(last.count)} abonnés au ${esc(last.day)}${f.change != null ? ` · ${f.change > 0 ? "+" : ""}${f.change} sur la période` : ` <span class="small muted">(un seul relevé pour l'instant)</span>`}</div>`;
  }).join("");
}

function vPublished(v) {
  const acc = ctxName(), days = store.get("statDays", "30"), seq = ++statSeq, key = days + "|" + acc;
  let shown = statLast?.key === key ? statHTML(statLast.st) : "";
  v.innerHTML = `<div class="head"><div><h1>Performances</h1><p>Les statistiques se rafraîchissent toutes les 6 h ; un post plus ancien que 14 jours sans mesure tardive est relevé une dernière fois.</p></div><button class="btn sm" data-act="metrics">${I.refresh} Rafraîchir</button></div>
    <div class="row mb-12">${S.accounts.length > 1 ? ctxSelect(true, "stats-acc") : ""}<select data-stat-days aria-label="Période">${STAT_DAYS.map(([k, l]) => `<option value="${k}" ${k === days ? "selected" : ""}>${l}</option>`).join("")}</select></div>
    <div id="statbody">${shown || `<p class="muted">Chargement…</p>`}</div>`;
  api(`/api/stats?days=${encodeURIComponent(days)}${acc === ALL ? "" : "&account=" + encodeURIComponent(acc)}`).then(st => {
    const box = $("#statbody");
    if (seq !== statSeq || !box) return;
    statLast = { key, st };
    const html = statHTML(st);
    if (html === shown) return;
    shown = html;
    const snap = document.activeElement?.closest?.("#statbody") ? focusSnap() : null, scrolls = scrollSnap();
    box.innerHTML = html;
    syncScrollers(); scrollRestore(scrolls); focusRestore(snap);
  }).catch(e => {
    const box = $("#statbody");
    if (seq !== statSeq || !box) return;
    // des chiffres déjà affichés restent, avec la mention qu'ils ne sont pas à jour
    if (shown) box.insertAdjacentHTML("afterbegin", `<p class="muted">Statistiques non mises à jour : ${esc(e.message)}</p>`);
    else box.innerHTML = `<p class="muted">Statistiques indisponibles : ${esc(e.message)}</p>`;
  });
}

function statHTML(st) {
  const t = st.totals, ps = st.posts;
  const withM = ps.filter(p => p.engagementPct != null).sort((a, b) => b.engagementPct - a.engagementPct).slice(0, 3);
  const last = ps.filter(p => p.views != null).slice(0, 20).reverse(), maxV = Math.max(1, ...last.map(p => p.views));
  const minV = last.length ? Math.min(...last.map(p => p.views)) : 0, topV = last.length ? Math.max(...last.map(p => p.views)) : 0;
  const chartLabel = `Vues des ${last.length} derniers posts : de ${nf(minV)} à ${nf(topV)} vues`;
  const byId = new Map(S.posts.map(x => [x.id, x])), post = id => byId.get(id);
  return `
    <p class="small muted">${t.posts} post${t.posts > 1 ? "s" : ""} publié${t.posts > 1 ? "s" : ""} sur la période, ${t.measured} mesuré${t.measured > 1 ? "s" : ""}${t.neverMeasured ? `, ${t.neverMeasured} jamais relevé${t.neverMeasured > 1 ? "s" : ""}` : ""}. Dernier relevé : ${st.lastMeasure ? fmtDate(st.lastMeasure, { dateStyle: "short", timeStyle: "short" }) : NA}.</p>
    <div class="kpis"><div class="kpi"><div class="k">Vues</div><div class="v">${nOrNA(t.views)}</div></div><div class="kpi"><div class="k">J'aime</div><div class="v">${nOrNA(t.likes)}</div></div>
      <div class="kpi"><div class="k">Reposts</div><div class="v">${nOrNA(t.retweets)}</div></div><div class="kpi"><div class="k">Réponses</div><div class="v">${nOrNA(t.replies)}</div></div></div>
    ${t.views != null && t.viewsPosts < t.measured ? `<p class="small muted">Les vues ne portent que sur ${t.viewsPosts} post${t.viewsPosts > 1 ? "s" : ""} sur ${t.measured} : pour les autres, le nombre de vues est indisponible.</p>` : ""}
    ${last.length > 1 ? `<h2>Vues des derniers posts</h2><div class="card"><svg viewBox="0 0 ${last.length * 30} 120" class="chart-bars" preserveAspectRatio="none" role="img" aria-label="${esc(chartLabel)}" aria-describedby="pub-views-chart-desc"><defs><linearGradient id="bg" x1="0" y1="0" x2="0" y2="1"><stop offset="0" stop-color="var(--chart-start)"/><stop offset="1" stop-color="var(--chart-end)"/></linearGradient></defs>${last.map((p, i) => { const h = Math.max(2, (p.views / maxV) * 112); return `<rect x="${i * 30 + 5}" y="${120 - h}" width="20" height="${h}" rx="4" fill="url(#bg)"><title>${esc((p.text || "").slice(0, 80))} — ${p.views} vues</title></rect>` }).join("")}</svg><div id="pub-views-chart-desc" class="sr-only"><ol>${last.map(p => `<li>${esc((p.text || "").slice(0, 80))} — ${nf(p.views)} vue${p.views > 1 ? "s" : ""}</li>`).join("")}</ol></div></div>` : ""}
    ${withM.length ? `<h2>Meilleurs taux d'engagement</h2>${withM.map(p => post(p.id) ? tweetCard(post(p.id), "view") : "").join("")}` : ""}
    <h2>Comparaisons</h2><p class="small muted">${esc(st.note)}</p>
    ${statCompare("Type de post", st.compare.kind)}${statCompare("Longueur", st.compare.length)}${statCompare("Visuel", st.compare.media)}${statCompare("Origine", st.compare.origin)}
    <h2>Abonnés</h2>${st.followers.length ? statFollowers(st.followers) : `<p>${NA}</p>`}
    <h2>Historique</h2>${ps.length ? `<div class="card tbl-wrap" ${scroller("Historique des publications")}><table><thead><tr><th scope="col">Date</th><th scope="col">Post</th><th scope="col" class="num">Vues</th><th scope="col" class="num">${metricGlyph("♥", "J'aime")}</th><th scope="col" class="num">${metricGlyph("↻", "Reposts")}</th><th scope="col" class="num">Eng.</th><th scope="col">Dernier relevé</th></tr></thead><tbody>
      ${ps.map(p => { const u = post(p.id) ? tweetURL(post(p.id)) : ""; return `<tr><td class="small muted nowrap">${fmtDate(p.publishedAt, { dateStyle: "short", timeStyle: "short" })}</td><td>${u ? `<a class="post-link" href="${esc(u)}" target="_blank" rel="noopener">` : ""}${esc(p.text)}${u ? "</a>" : ""}</td><td class="num">${nOrNA(p.views)}</td><td class="num">${nOrNA(p.likes)}</td><td class="num">${nOrNA(p.retweets)}</td><td class="num">${pctOrNA(p.engagementPct)}</td><td class="small nowrap">${statFresh(p)}</td></tr>` }).join("")}</tbody></table></div>` : empty(I.chart, "Aucune publication sur cette période", "Changez de période ou de compte, ou publiez : les statistiques apparaîtront ici.")}`;
}

// ------------------------------------------------------------------ réglages
// Ce que le serveur sait d'une IA : l'outil est installé ou la clé existe. Il ne vérifie pas qu'elle répond.
const aiState = p => !p ? ["État inconnu", "unk"]
  : p.kind === "cli" ? (p.available ? ["Installé", "ok"] : ["Non installé", "off"])
    : p.available ? ["Configuré", "ok"] : ["Clé absente", "off"];

function providerCards(selected, prefix = "") {
  return `<div class="prov" role="group" aria-label="Fournisseur d'IA">${(P || []).map(p => {
    const st = PROVIDER_STYLE[p.id] || {};
    return selectCard(p.id === selected, `data-act="${prefix}pick" data-p="${esc(p.id)}"`, `<span class="logo ${st.c || ""}" aria-hidden="true">${st.l || ""}</span>
      <span class="pcard-l h-sub">${esc(p.name)}</span><span class="pcard-l small muted">${esc(p.vendor)} · ${p.kind === "cli" ? "CLI locale" : "API"}${p.experimental ? " · expérimental" : ""}</span>
      <span class="row mt-10"><span class="pill${p.available ? " ok" : ""}">${aiState(p)[0]}</span>${p.version ? `<span class="small faint">${esc(p.version.slice(0, 28))}</span>` : ""}</span>
      <span class="pcard-l small muted m-10-b0">${esc(p.hint)}</span>`, p.available ? "" : "na");
  }).join("")}</div>`;
}

// repères « [À COMPLÉTER : …] » laissés par l'IA (même règle que le serveur)
const PH_RE = /\[\s*[àa]\s+compl[ée]ter\b[^\]]*\]/gi;
const placeholders = t => String(t || "").match(PH_RE) || [];
const phText = t => { const l = placeholders(t); return `${icon("alert", "ico-14-va2")} ${l.length} repère(s) « À COMPLÉTER » à remplacer par du vécu réel avant de valider : ${l.map(esc).join(" · ")}` };
const markPlaceholders = t => esc(t).replace(PH_RE, m => `<mark class="ph">${m}</mark>`);

// ------------------------------------------------------------------ profil, voix
const ROLES = [["personnel", "Personnel"], ["marque", "Marque"], ["automatise", "Automatisé (ouvertement identifié)"]];
const LANGS = ["français", "anglais", "espagnol", "allemand", "italien", "portugais", "néerlandais"];
function langOptions(cur) {
  const list = cur && !LANGS.includes(cur) ? [cur, ...LANGS] : LANGS;
  return list.map(l => `<option value="${esc(l)}" ${(cur || "français") === l ? "selected" : ""}>${esc(l[0].toUpperCase() + l.slice(1))}</option>`).join("");
}
const VOICE_TEMPLATE = `Qui parle : (une ou deux phrases sur la personne ou la marque)

Ton : (direct, chaleureux, ironique… ; tutoiement ou vouvoiement)

Phrases types :
- (une tournure que vous utilisez souvent)
- (une façon d'ouvrir un post)

Ce qu'on ne dit jamais :
- (mots, formules, sujets à éviter)

Exemples :
(un ou deux posts qui sonnent juste)`;

// ------------------------------------------------------------------ affiner l'IA
const PROMPT_KINDS = [
  ["ideas", "Suggestion d'idées", "Ce qu'est une bonne idée pour ce compte, ce qu'il faut éviter. Sert à la banque d'idées et quand vous générez sans sujet."],
  ["ideaWrite", "Post tiré d'une idée", "Comment rédiger le post d'une idée retenue dans la banque d'idées."],
  ["item", "Posts tirés de la veille", "Pour un brouillon écrit à partir d'un contenu repéré (actualité, signet, compte suivi)."],
  ["reply", "Réponses", "Pour répondre à un post : ce que la réponse doit apporter."],
  ["quote", "Citations", "Pour citer un post : comment ajouter votre angle."],
  ["rewrite", "Réécritures", "Envoyée avant votre retour à chaque « Réécrire »."],
  ["visual", "Idée de visuel", "Renseignée, l'IA propose un visuel avec chaque brouillon (le studio ne génère pas l'image). Vide : pas de proposition."],
];

// consignes par demande ; `inherit(k)` = valeur héritée, montrée en grisé
function promptsFields(prompts, inherit, prefix) {
  return `<div class="grid2">${PROMPT_KINDS.map(([k, label, hint]) => `<div><label class="l" for="${prefix}${k}">${label}</label>
    <textarea id="${prefix}${k}" data-prompt="${k}" rows="3" placeholder="${esc(inherit(k) || "Aucune : pas d'idée de visuel")}">${esc(prompts?.[k] || "")}</textarea><div class="hint">${hint}</div></div>`).join("")}</div>`;
}
const readPrompts = box => Object.fromEntries($$("[data-prompt]", box).map(t => [t.dataset.prompt, t.value.trim()]));

function typeRow(t = {}) {
  const n = ++labelSeq;
  return `<div class="ptype" data-key="${esc(t.key || "")}">
    <div class="ptype-head"><div class="ptype-field"><label class="l l-m0" for="pt-label-${n}">Libellé</label><input id="pt-label-${n}" data-f="label" value="${esc(t.label || "")}" placeholder="Ex. Coulisses"></div>
      <div class="ptype-field ptype-goal"><label class="l l-m0" for="pt-goal-${n}">Effet recherché</label><input id="pt-goal-${n}" data-f="goal" value="${esc(t.goal || "")}" placeholder="Ex. confiance"></div>
      <div class="ptype-field"><label class="l l-m0" for="pt-share-${n}">Part</label><span class="share"><input id="pt-share-${n}" data-f="share" type="number" min="0" max="100" value="${t.share ?? 25}"><span>%</span></span></div>
      <button class="btn ghost sm" data-act="pt-del" title="Retirer ce type" aria-label="Retirer ce type">${I.x}</button></div>
    <label class="l l-m0">Consigne d'écriture</label><textarea data-f="prompt" rows="2" placeholder="Consigne d'écriture de ce type">${esc(t.prompt || "")}</textarea></div>`;
}

// éditeur de types de posts ; `empty` = texte affiché quand la liste est vide
function typesEditor(types, empty) {
  return `<div class="ptypes" data-types>${(types || []).map(typeRow).join("")}</div>
    <p class="hint ptypes-empty">${empty}</p>
    <div class="row mt-8"><button class="btn sm" data-act="pt-add">Ajouter un type</button><button class="btn ghost sm" data-act="pt-defaults">Partir des 4 types par défaut</button></div>`;
}
const readTypes = box => $$(".ptype", $("[data-types]", box)).map(r => ({
  key: r.dataset.key, label: $("[data-f=label]", r).value.trim(), goal: $("[data-f=goal]", r).value.trim(),
  share: +$("[data-f=share]", r).value || 0, prompt: $("[data-f=prompt]", r).value.trim(),
})).filter(t => t.label || t.prompt);

function mixLine(name) {
  const m = S.typeMix?.[name];
  if (!m || !m.total) return "";
  return `<div class="hint">Sur 30 jours (${m.total} posts typés) : ${m.mix.map(x => `${esc(x.label)} ${x.actual} % / ${x.target} %`).join(" · ")}.</div>`;
}

const RULE_STATUS = { proposed: ["Proposée", "warn"], accepted: ["En place", "ok"], refused: ["Refusée", ""], revoked: ["Retirée", ""] };
const FB_SOURCE = { edit: "Correction", rewrite: "Réécriture", reject: "Rejet", manual: "Leçon", "": "Leçon" };
function feedbackList() {
  const ls = (S.learnings || []).slice().reverse(), shown = ls.slice(0, +store.get("fbAll", 0) ? ls.length : 30);
  if (!ls.length) return "";
  const cats = S.feedbackCategories || {};
  const body = l => l.source === "edit" && l.before
    ? `<div class="fb-diff"><div><span class="small faint">IA</span> ${esc(l.before)}</div><div><span class="small faint">Vous</span> ${esc(l.after)}</div></div>`
    : `<div>${esc(l.text)}</div>`;
  return `<h3 class="mt-18">Vos derniers retours</h3><div class="fb-list">${shown.map(l => `<div class="fb ${l.ignored ? "off" : ""}">
    <div class="fb-head"><span class="pill ${l.source === "edit" ? "accent" : ""}">${FB_SOURCE[l.source || ""]}</span>${l.ignored ? `<span class="pill">Ignoré</span>` : ""}
      <span class="small muted">${fmtDate(l.createdAt, { dateStyle: "short" })} · ${l.account ? "@" + esc(handleOf(l.account)) : "tous les comptes"}${l.postId ? ` · post ${esc(l.postId)}` : ""}${l.synthesizedAt ? " · synthétisé" : ""}</span>
      <span class="spacer"></span><button class="btn ghost sm" data-act="unlearn" data-id="${esc(l.id)}" title="Supprimer ce retour" aria-label="Supprimer ce retour">✕</button></div>
    ${body(l)}
    <div class="row mt-8"><select class="w-auto" data-fb-cat="${esc(l.id)}" aria-label="Catégorie du retour"><option value="">Sans catégorie</option>${Object.entries(cats).map(([k, v]) => `<option value="${k}" ${l.category === k ? "selected" : ""}>${esc(v)}</option>`).join("")}</select>
      <label class="toggle small"><input type="checkbox" data-act="fb-ignore" data-id="${esc(l.id)}" ${l.ignored ? "checked" : ""}><span class="sw"></span>Ne pas apprendre</label></div></div>`).join("")}</div>
    ${ls.length > shown.length ? `<button class="btn ghost sm mt-8" data-act="fb-all">Voir les ${ls.length} retours</button>` : ""}`;
}

function rulesBlock() {
  const rules = S.rules || [], pending = (S.learnings || []).filter(l => !l.synthesizedAt).length;
  const scope = r => r.account ? "@" + esc(handleOf(r.account)) : "Tous";
  // règle tirée des statistiques : étiquette et base chiffrée (calculée par le
  // serveur) sous le texte ; `evidence` n'est pas affiché (identifiants de
  // retours ou de posts selon la source)
  const perf = r => r.source === "performance" ? `<div class="hint"><span class="pill accent">performances</span> ${esc(r.basis || "")}</div>` : "";
  const rv = S.rulesReview || {}, due = new Set(rv.due || []), byId = Object.fromEntries(rules.map(r => [r.id, r]));
  const day = { dateStyle: "medium" };
  // exemples copiés au moment de la proposition : lisibles même si le retour a disparu
  const examples = r => (r.examples || []).length ? `<details class="tune"><summary>${r.examples.length} exemple${r.examples.length > 1 ? "s" : ""} qui justifie${r.examples.length > 1 ? "nt" : ""} la règle</summary>${r.examples.map(x => `<div class="hint"><span class="pill">${x.kind === "post" ? "post" : "retour"}</span> ${esc(x.text)}</div>`).join("")}</details>` : "";
  // comparaison descriptive (données de la page Performances), sans conclusion causale
  const grp = g => g.posts ? `${g.posts} post${g.posts > 1 ? "s" : ""}, engagement médian ${g.medianEngagement == null ? "indisponible" : g.medianEngagement.toFixed(2) + " %"}` : "aucun post";
  const cmp = r => { const c = (rv.compare || {})[r.id]; return c ? `<details class="tune"><summary>Avant / après (${c.days} jours)</summary><div class="hint">Avant le ${esc(fmtDate(c.at, day))} : ${esc(grp(c.before))}<br>Après (${c.afterDays} jour${c.afterDays > 1 ? "s" : ""}) : ${esc(grp(c.after))}<br>${esc(c.note)}</div></details>` : ""; };
  // échéance de réexamen : signalée une fois passée, la règle reste en place
  const review = r => r.status !== "accepted" || !r.reviewAt ? "" : `<div class="hint">${due.has(r.id) ? `<span class="pill warn">À réexaminer</span> échéance du ${esc(fmtDate(r.reviewAt, day))} dépassée, la règle reste en place. ` : `Réexamen le ${esc(fmtDate(r.reviewAt, day))}. `}
      <input type="number" min="1" max="730" value="${r.reviewDays || S.settings.ruleReviewDays || 90}" data-default="${r.reviewDays || S.settings.ruleReviewDays || 90}" class="w-70" data-review-days="${esc(r.id)}" aria-label="Jours avant réexamen"> j
      <button class="btn sm ghost" data-act="rule-review" data-id="${esc(r.id)}">${due.has(r.id) ? "Réexaminée, la garder" : "Régler"}</button></div>`;
  const row = r => `<tr><td class="small muted w-90">${scope(r)}</td>
    <td>${r.status === "proposed" ? `<input data-rule="${esc(r.id)}" value="${esc(r.text)}" aria-label="Texte de la règle">` : esc(r.text)}${perf(r)}${r.rationale ? `<div class="hint">${esc(r.rationale)}</div>` : ""}${review(r)}${examples(r)}${r.status === "accepted" ? cmp(r) : ""}</td>
    <td class="w-1pc nowrap"><span class="pill ${RULE_STATUS[r.status][1]}">${RULE_STATUS[r.status][0]}</span>
      ${r.status === "proposed" ? `<button class="btn sm primary" data-act="rule-accept" data-id="${esc(r.id)}">Accepter</button><button class="btn sm ghost" data-act="rule-refuse" data-id="${esc(r.id)}">Refuser</button>`
        : r.status === "accepted" ? `<button class="btn sm ghost" data-act="rule-revoke" data-id="${esc(r.id)}">Retirer</button>`
        : r.status === "revoked" ? `<button class="btn sm ghost" data-act="rule-accept" data-id="${esc(r.id)}">Remettre</button>` : ""}</td></tr>`;
  const live = rules.filter(r => r.status === "proposed" || r.status === "accepted"), old = rules.filter(r => r.status === "refused" || r.status === "revoked");
  const txt = id => esc((byId[id] || {}).text || id);
  const dups = (rv.duplicates || []).map(m => `<div class="hint"><span class="pill warn">Doublon probable</span> « ${txt(m.ids[0])} » et « ${txt(m.ids[1])} »
      <button class="btn sm ghost" data-act="rule-merge" data-ids="${esc(m.ids.join(","))}">Fusionner (garder la première)</button></div>`).join("");
  const conflicts = (rv.contradictions || []).map(c => `<div class="hint"><span class="pill warn">Contradiction possible</span> « ${txt(c.ids[0])} » et « ${txt(c.ids[1])} » (${esc(c.reason)}). À vous de trancher : retirez ou reformulez l'une des deux.</div>`).join("");
  const dueN = (rv.due || []).length;
  return `<h3 class="mt-22">Règles apprises</h3>
    ${dueN ? `<p class="hint"><span class="pill warn">${dueN} règle${dueN > 1 ? "s" : ""} à réexaminer</span> Rien n'est désactivé automatiquement.</p>` : ""}
    ${dups || conflicts ? `<div class="card my-8">${dups}${conflicts}<p class="small muted m-6-b0">Ce sont des propositions : rien ne change sans votre clic.</p></div>` : ""}
    <p class="small muted mt-0">L'IA relit vos retours (rejets, réécritures, leçons) et les résultats de vos posts publiés, et en tire des règles d'écriture. Une règle en place guide chaque demande ; une règle refusée ou retirée n'est jamais reproposée.</p>
    <div class="row"><label class="toggle"><input type="checkbox" data-setting="autoSynthesis" ${S.settings.autoSynthesis ? "checked" : ""}><span class="sw"></span>Synthèse chaque semaine</label>
      <label class="small muted lbl-flex">Réexamen des règles (jours)<input type="number" min="1" max="730" value="${S.settings.ruleReviewDays || 90}" class="w-70" data-setting="ruleReviewDays"></label>
      <span class="spacer"></span><span class="small muted">${pending} retour${pending > 1 ? "s" : ""} à synthétiser</span>
      <button class="btn sm" data-act="synthesize" ${pending < 2 ? "disabled title=\"2 retours au moins\"" : ""}>${I.spark} Synthétiser maintenant</button></div>
    ${S.aiStopped?.synthesis?.length ? stoppedBox(`${S.aiStopped.synthesis.length} retour(s) ne sont plus synthétisés tout seuls. Pour les reprendre, cliquez « Synthétiser maintenant »${pending < 2 ? " (2 retours au moins : ajoutez une leçon)" : ""}.`) : ""}
    <div class="row mt-8"><label class="toggle"><input type="checkbox" data-setting="autoPerfAnalysis" ${S.settings.autoPerfAnalysis ? "checked" : ""}><span class="sw"></span>Analyse hebdomadaire des performances</label>
      <span class="spacer"></span><span class="small muted">Les règles de performance restent à valider.</span>
      <button class="btn sm" data-act="perf-analyze">${I.spark} Analyser les performances</button></div>
    ${live.length ? `<div class="tbl-wrap mt-12" ${scroller("Règles apprises")}><table><thead><tr><th>Portée</th><th>Règle</th><th>Actions</th></tr></thead><tbody>${live.map(row).join("")}</tbody></table></div>` : `<p class="hint">Aucune règle apprise pour l'instant.</p>`}
    ${old.length ? `<details class="tune mt-10"><summary>Règles refusées ou retirées (${old.length})</summary><div class="tbl-wrap" ${scroller("Règles refusées ou retirées")}><table><thead><tr><th>Portée</th><th>Règle</th><th>Actions</th></tr></thead><tbody>${old.map(row).join("")}</tbody></table></div></details>` : ""}`;
}

// ---- bilans:begin
// Bilans des actions qui répondent 200 même quand une partie a échoué : run()
// les affiche en erreur et le message dit aussi ce qui a réussi. Texte brut :
// toast l'échappe. Les erreurs viennent du serveur, sans texte de fournisseur.
const bilan = (msg, failed) => failed ? { err: true, msg } : msg;

// POST /api/rules/synthesize : proposed vaut null sans nouvelle règle
const synthMsg = r => r.proposed?.length ? `${r.proposed.length} règle(s) tirée(s) de ${r.examined} retours` : `${r.examined} retours relus, aucune règle nouvelle`;

// POST /api/rules/analyze : nombre de règles proposées, suivi de chaque compte
// en échec avec sa catégorie ; sans proposition, l'issue de chaque compte
function perfMsg(r) {
  const accs = r?.accounts || [], n = accs.reduce((t, a) => t + (a.proposed || []).length, 0);
  if (!accs.length) return "Aucun compte à analyser";
  const failed = a => `@${handleOf(a.account)} : analyse en échec (${a.error})`;
  const ko = accs.some(a => a.error);
  if (n) return bilan([`${n} règle(s) proposée(s)`, ...accs.filter(a => a.error).map(failed)].join(" · "), ko);
  return bilan(accs.map(a => a.error ? failed(a) : `@${handleOf(a.account)} : ${a.skipped || "aucune règle nouvelle"}`).join(" · "), ko);
}
function triageMsg(r) {
  const line = x => {
    const done = x.triaged ? `${x.triaged} contenu(s) noté(s), ${x.kept} suggéré(s)` : "";
    if (!x.error) return (r.length > 1 ? `@${handleOf(x.account)} : ` : "") + (done || "Tout est déjà noté");
    return `@${handleOf(x.account)} : ${done ? done + ", puis un échec. " : "tri en échec. "}${x.error}`;
  };
  return bilan(r.map(line).join(" · ") || "Rien à trier", r.some(x => x.error));
}
function newsMsg(r) {
  const line = x => !x.error ? `${x.drafted} actualité(s) rédigée(s)`
    : `@${handleOf(x.account)} : ${x.drafted ? `${x.drafted} actualité(s) rédigée(s), puis un échec. ` : "actualité non rédigée. "}${x.error}`;
  return bilan(r.map(line).join(" · ") || "Aucune actualité prête (fil encore actif, déjà traitée ou rien de nouveau)", r.some(x => x.error));
}
function fetchMsg(r) {
  if (!r.length) return "Aucune cible suivie";
  return bilan(r.map(x => x.error ? `${x.source || "@" + handleOf(x.account)} : ${x.error}` : `${x.source.replace("watch:", "")} +${x.added}`).join(" · "), r.some(x => x.error));
}
function pollMsg(r) {
  const line = x => {
    const errors = [x.error, x.redditError && "Reddit : " + x.redditError].filter(Boolean);
    const found = x.baseline ? "Référence enregistrée" : `${x.changelog} nouveauté(s) du changelog, ${x.stars} dépôt(s) étoilé(s), ${x.reddit || 0} fil(s) Reddit`;
    if (!errors.length) return found;
    return [...errors, x.changelog || x.stars || x.reddit ? "Le reste a été relevé : " + found : ""].filter(Boolean).join(" · ");
  };
  return bilan(r.map(line).join(" · ") || "Aucune source réglée pour ce compte", r.some(x => x.error || x.redditError));
}
function campMsg(r) {
  return bilan(`${r.searches} recherche(s), ${r.found} trouvé(s), ${r.qualified} réponse(s) à valider${r.error ? " ; " + r.error : ""}`, !!r.error);
}
// « rédiger directement » : une idée restée non rédigée est un échec de l'IA
function ideaMsg(r, autoDraft) {
  const left = autoDraft ? r.filter(i => i.status !== "drafted").length : 0;
  return bilan(`${r.length} idée(s) proposée(s)` + (left ? `, mais ${left} non rédigée(s) : l'IA a échoué. Rédigez-les depuis la banque d'idées.` : ""), left > 0);
}
// ---- bilans:end

function vSettings(v) {
  const s = S.settings, sel = S.ai?.provider;
  v.innerHTML = `<div class="head"><div><h1>Réglages</h1><p>Votre IA, vos comptes X et vos garde-fous.</p></div><a class="small faint" href="${SOURCE_URL}/blob/main/CHANGELOG.md" target="_blank" rel="noopener" title="Voir les nouveautés">V${esc(S.version)} · Nouveautés</a></div>
    <h2>Intelligence artificielle</h2>
    <div class="card"><p class="muted small mt-0">XGrowth utilise les IA déjà installées sur le serveur : votre abonnement Claude via Claude Code, votre compte ChatGPT via Codex, ou l'API. Elles tournent sans aucun outil : elles écrivent, rien d'autre.</p>
      ${providerCards(sel)}
      <div class="grid mt-14"><div><label class="l">Modèle (vide = défaut du fournisseur)</label><input id="model" value="${esc(S.ai?.model || "")}" placeholder="${esc((P || []).find(p => p.id === sel)?.defaultModel || "")}"></div>
      ${sel === "anthropic" ? `<div><label class="l">Effort</label><select id="effort">${["low", "medium", "high", "xhigh", "max"].map(x => `<option ${s.effort === x ? "selected" : ""}>${x}</option>`).join("")}</select></div>` : ""}</div>
      <div class="row mt-14"><button class="btn" data-act="ai-test">${I.spark} Tester</button><button class="btn primary" data-act="ai-save">Enregistrer</button><button class="btn ghost sm" data-act="ai-refresh">${I.refresh} Détecter à nouveau</button></div>
      <div id="ai-out"></div></div>
    <h2>Comptes X</h2>${S.accounts.map(accountForm).join("")}
    <div class="card"><div class="row between"><div><h3>Ajouter un compte</h3><p class="small muted m-0">L'assistant vous guide : connexion à X, voix, rythme.</p></div><button class="btn" data-act="wizard-account">Ajouter</button></div></div>
    <div class="card"><div class="row between"><div><h3>Ajouter un compte LinkedIn</h3><p class="small muted m-0">Une ligne éditoriale par compte (perso, kinflux, allan-drdrt). Publication par l'API officielle (après « Se connecter »), à la main ou en simulation.</p></div><button class="btn" data-act="add-linkedin">Ajouter</button></div></div>
    <h2>Affiner l'IA</h2>
    <div class="card" id="tune-common"><p class="small muted mt-0">Valable pour tous les comptes. Chaque compte peut remplacer ces réglages (Comptes X › Modifier › Affiner l'IA pour ce compte).</p>
      <label class="l" for="rules">Règles d'écriture communes</label><textarea id="rules" rows="4" placeholder="Une règle par ligne. Ex. : N'invente jamais un chiffre.">${esc((s.rules || []).join("\n"))}</textarea>
      <div class="hint">Ajoutées à chaque demande, avec les règles apprises en place. Les consignes propres à un compte restent dans sa fiche.</div>
      <h3 class="mt-22">Consignes par demande</h3><p class="small muted mt-0">Vide : la consigne par défaut, affichée en grisé.</p>
      ${promptsFields(s.prompts, k => S.defaults?.prompts?.[k], "gp-")}
      <h3 class="mt-22">Types de posts</h3><p class="small muted mt-0">Chaque brouillon relève d'un type ; l'IA privilégie le type le plus en retard sur sa part visée (30 derniers jours).</p>
      ${typesEditor(s.postTypes, "Aucun type commun : l'IA écrit sans type, sauf pour les comptes qui ont les leurs.")}
      <div class="row mt-14"><span class="spacer"></span><button class="btn primary" data-act="tune-save">Enregistrer</button></div></div>
    ${sourcesCommon()}
    <h2>Garde-fous</h2>
    <div class="card"><div class="grid"><div><label class="l">Écart minimal entre deux posts</label><select id="gap">${[15, 30, 60, 120, 180, 240].map(m => `<option value="${m}" ${s.minGapMinutes === m ? "selected" : ""}>${m < 60 ? m + " min" : m / 60 + " h"}</option>`).join("")}</select></div>
      <div><label class="l">Score minimal pour garder un contenu</label><input id="tmin" type="number" step="0.5" min="0" max="10" value="${s.triageMinScore}"></div>
      <div><label class="l">Contenus triés par passage</label><input id="maxi" type="number" value="${s.maxItemsPerRun}"></div></div>
      <label class="l">Concurrents jamais nommés</label><input id="comp" value="${esc((s.competitors || []).join(", "))}" placeholder="Acme, Globex"><div class="hint">Un post qui en nomme un est bloqué à la validation et juste avant l'envoi.</div>
      <label class="l">Expressions interdites</label><input id="ban" value="${esc((s.bannedPhrases || []).join(", "))}" placeholder="révolutionnaire, game changer">
      <div class="row mt-14"><span class="spacer"></span><button class="btn primary" data-act="guards-save">Enregistrer</button></div></div>
    <h2>Vos retours et règles apprises</h2>
    <div class="card"><p class="small muted mt-0">Relus par l'IA avant chaque rédaction. Vos corrections à la main, demandes de réécriture et motifs de rejet arrivent ici d'eux-mêmes ; vous pouvez aussi noter une leçon.</p>
      <div class="row row-end" data-create="lesson">${field("la", "Compte concerné", `<select id="la" class="w-auto"><option value="">Tous les comptes</option>${S.accounts.map(a => `<option value="${esc(a.name)}">@${esc(a.handle || a.name)}</option>`).join("")}</select>`)}${field("lt", "Nouvelle leçon", `<input id="lt" placeholder="Ex. : jamais de question rhétorique en accroche">`, "fx-1")}<button class="btn" data-act="learn">Ajouter</button></div>
      ${feedbackList()}
      ${rulesBlock()}</div>
    <h2>Journal</h2>
    <div class="card log-box" ${scroller("Journal")}><table><thead><tr><th>Date</th><th>Niveau</th><th>Message</th></tr></thead><tbody>${(S.log || []).slice().reverse().map(e => `<tr><td class="small muted nowrap">${fmtDate(e.at, { dateStyle: "short", timeStyle: "short" })}</td><td><span class="pill ${e.level === "error" ? "bad" : ""}">${e.level}</span></td><td class="small">${esc(e.message)}</td></tr>`).join("") || `<tr><td colspan="3" class="muted">Rien pour l'instant.</td></tr>`}</tbody></table></div>`;
  $$("[data-setting]", v).forEach(i => i.onchange = () => run(null, () => api("/api/settings", { [i.dataset.setting]: i.type === "number" ? Number(i.value) : i.checked }), "Réglage enregistré"));
  $$("[data-fb-cat]", v).forEach(sel => sel.onchange = () => run(null, () => api(`/api/learnings/${sel.dataset.fbCat}`, { category: sel.value }), "Catégorie enregistrée"));
  $$("[data-timing-mode]", v).forEach(sel => sel.onchange = () => {
    const card = sel.closest(".card");
    $$("[data-timing]", card).forEach(x => x.classList.toggle("hidden", x.dataset.timing !== sel.value));
  });
  $$("[data-types]", v).forEach(syncTypesEmpty);
}

function syncTypesEmpty(box) { box.parentElement.querySelector(".ptypes-empty")?.classList.toggle("hidden", !!box.children.length) }

function accountForm(a) {
  const li = a.platform === "linkedin";
  if (li) return linkedinAccountForm(a);
  const be = { agentx: "AgentX (session X)", xapi: "API X officielle", dryrun: "Simulation" }[a.backend] || a.backend;
  return `<div class="card" data-acc="${esc(a.name)}">
    <div class="row"><div class="av sm">${esc((a.handle || a.name)[0])}</div><div><b>@${esc(a.handle || a.name)}</b><div class="small muted">${be} · ${esc(a.timezone)} · ${(a.slots || []).join(", ")}</div></div><span class="spacer"></span>
      <button class="btn sm" data-act="acc-check" data-name="${esc(a.name)}">${I.shield} Vérifier la connexion</button><button class="btn sm ghost" data-act="acc-toggle" aria-expanded="false" aria-controls="acc-body-${esc(a.name)}">Modifier</button></div>
    <div id="acc-body-${esc(a.name)}" class="acc-body hidden">
      <div class="grid"><div><label class="l">Handle X</label><input name="handle" value="${esc(a.handle)}"></div>
        <div><label class="l">Connexion</label><select name="backend">${["agentx", "xapi", "dryrun"].map(b => `<option value="${b}" ${a.backend === b ? "selected" : ""}>${{ agentx: "AgentX (session X)", xapi: "API X officielle", dryrun: "Simulation" }[b]}</option>`).join("")}</select></div>
        <div><label class="l">Session agentx</label><input name="agentxAccount" value="${esc(a.agentxAccount || "")}"></div>
        <div><label class="l">Variable du jeton API X</label><input name="xapiTokenEnv" value="${esc(a.xapiTokenEnv || "")}" placeholder="X_USER_TOKEN"><div class="hint">Vide (<code>X_USER_TOKEN</code>), <code>X_USER_TOKEN_…</code> ou <code>X_TOKEN_…</code>.</div></div>
        <div><label class="l">Fuseau horaire</label><input name="timezone" value="${esc(a.timezone)}"></div></div>
      <h3 class="mt-20">Profil</h3>
      <div class="grid"><div><label class="l">Rôle</label><select name="role">${ROLES.map(([k, l]) => `<option value="${k}" ${(a.role || "personnel") === k ? "selected" : ""}>${l}</option>`).join("")}</select>
          <div class="hint">Change la façon d'écrire : « je », « nous » ou un style neutre.</div></div>
        <div><label class="l">Nom affiché</label><input name="displayName" value="${esc(a.displayName || "")}" placeholder="Nom visible sur X"></div>
        <div><label class="l">Langue des posts</label><select name="language">${langOptions(a.language)}</select><div class="hint">Une seule langue par compte.</div></div></div>
      <label class="toggle mt-12"><input type="checkbox" name="automated" ${a.automated ? "checked" : ""}><span class="sw"></span>Compte ouvertement automatisé</label>
      <h3 class="mt-20">IA de ce compte</h3>
      <div class="grid"><div><label class="l">Fournisseur</label><select name="aiProvider"><option value="">Comme les réglages (${esc(providerName(S.ai?.provider))})</option>${(P || []).map(p => `<option value="${esc(p.id)}" ${a.aiProvider === p.id ? "selected" : ""}>${esc(p.name)}${p.available ? "" : " (non disponible)"}</option>`).join("")}</select></div>
        <div><label class="l">Modèle</label><input name="aiModel" value="${esc(a.aiModel || "")}" placeholder="Vide : modèle par défaut"></div></div>
      <h3 class="mt-20">Programmation</h3>
      <div class="grid"><div><label class="l">Mode</label><select name="timing.mode" data-timing-mode><option value="slots" ${a.timing?.mode !== "window" ? "selected" : ""}>Créneaux fixes</option><option value="window" ${a.timing?.mode === "window" ? "selected" : ""}>Plage horaire, écarts au hasard</option></select></div>
        <div><label class="l">Posts max par jour</label><input name="dailyLimit" type="number" min="0" value="${a.dailyLimit || 6}"></div></div>
      <div data-timing="slots" class="${a.timing?.mode === "window" ? "hidden" : ""}"><label class="l">Créneaux</label><input name="slots" value="${esc((a.slots || []).join(", "))}"><div class="hint">Un post validé prend le prochain créneau libre.</div></div>
      <div data-timing="window" class="${a.timing?.mode === "window" ? "" : "hidden"}"><div class="grid">
        <div><label class="l">Début de la plage</label><input name="timing.start" type="time" value="${esc(a.timing?.start || "08:00")}"></div>
        <div><label class="l">Fin de la plage</label><input name="timing.end" type="time" value="${esc(a.timing?.end || "22:00")}"></div>
        <div><label class="l">Écart minimum (min)</label><input name="timing.gapMin" type="number" min="1" value="${a.timing?.gapMin || 30}"></div>
        <div><label class="l">Écart maximum (min)</label><input name="timing.gapMax" type="number" min="1" value="${a.timing?.gapMax || 60}"></div>
        <div><label class="l">Aléa du premier post (± min)</label><input name="timing.jitter" type="number" min="0" max="120" value="${a.timing?.jitter ?? 15}"></div></div>
        <div class="hint">Un post validé sans date se cale après le dernier post du jour, avec un écart tiré au hasard ; s'il n'y en a pas encore, il part tout de suite si l'on est dans la plage.</div></div>
      <div class="row between mt-14"><label class="l l-m0" for="voice-field-${esc(a.name)}">Voix</label><button class="btn ghost sm" data-act="voice-template">Insérer le modèle structuré</button></div>
      <textarea id="voice-field-${esc(a.name)}" name="voice" rows="8" placeholder="Ton, phrases types, ce qu'on ne dit jamais, exemples… (texte long accepté)">${esc(a.voice)}</textarea>
      <label class="l">Consignes</label><textarea name="instructions">${esc(a.instructions)}</textarea>
      <label class="l">Sujets</label><input name="topics" value="${esc((a.topics || []).join(", "))}">
      <label class="l">Critères de tri de la veille</label><textarea name="triageRules">${esc(a.triageRules)}</textarea>
      <div class="row mt-14 g-18">
        <label class="toggle"><input type="checkbox" name="premium" ${a.premium ? "checked" : ""}><span class="sw"></span>X Premium</label>
        <label class="toggle"><input type="checkbox" name="autoTriage" ${a.autoTriage ? "checked" : ""}><span class="sw"></span>Tri automatique</label>
        <label class="toggle"><input type="checkbox" name="autoDraft" ${a.autoDraft ? "checked" : ""}><span class="sw"></span>Brouillons automatiques</label></div>
      ${sourcesBox(a)}
      <details class="tune mt-18"><summary>${I.sliders} Affiner l'IA pour ce compte</summary>
        <label class="l">Objectifs du compte</label><textarea name="goals" rows="2" placeholder="Ex. : 50 clients pour l'outil d'audit d'ici mars ; être la référence française sur les agents IA">${esc(a.goals || "")}</textarea>
        <div class="hint">Chaque post doit les servir. L'IA les lit avant d'écrire.</div>
        <div class="grid"><div><label class="l">Longueur visée</label><select name="length">${[["court", "Courte (une à trois phrases)"], ["moyen", "Moyenne (un paragraphe)"], ["long", "Longue (X Premium)"]].map(([k, l]) => `<option value="${k}" ${(a.length || "court") === k ? "selected" : ""}>${l}</option>`).join("")}</select>
          <div class="hint">Sans X Premium, la limite reste 280 caractères.</div></div></div>
        <label class="l">Posts de référence</label><textarea name="examples" rows="5" placeholder="Collez des posts dont vous aimez le style (les vôtres ou ceux d'autres), séparés par une ligne contenant seulement ---">${esc((a.examples || []).join("\n---\n"))}</textarea>
        <div class="hint">10 au plus. L'IA s'inspire de leur ton et de leur rythme sans les recopier.</div>
        <h3 class="mt-20">Banque d'idées</h3>
        <label class="toggle"><input type="checkbox" name="ideas.enabled" ${a.ideas?.enabled ? "checked" : ""}><span class="sw"></span>Proposer des idées de posts originaux</label>
        <label class="l">Sujets des réflexions</label><textarea name="ideas.themes" rows="3" placeholder="Un sujet par ligne (vide : les sujets du compte)">${esc((a.ideas?.themes || []).join("\n"))}</textarea>
        <div class="grid"><div><label class="l">Idées proposées par demande</label><input name="ideas.perRequest" type="number" min="1" max="12" value="${a.ideas?.perRequest || 5}"></div></div>
        <label class="toggle mt-12"><input type="checkbox" name="ideas.autoDraft" ${a.ideas?.autoDraft ? "checked" : ""}><span class="sw"></span>Rédiger directement les idées proposées</label>
        <div class="hint">Les consignes « Suggestion d'idées » et « Post tiré d'une idée » se règlent plus bas.</div>
        <h3 class="mt-20">Types de posts de ce compte</h3>
        ${typesEditor(a.postTypes, `Vide : les types communs s'appliquent (${(S.settings.postTypes || []).length || "aucun"}).`)}${mixLine(a.name)}
        <h3 class="mt-20">Consignes propres à ce compte</h3><p class="small muted mt-0">Vide : la consigne commune (ou par défaut), affichée en grisé.</p>
        ${promptsFields(a.prompts, inheritedPrompt, "ap-" + esc(a.name) + "-")}
      </details>
      <div class="row mt-16"><button class="btn ghost danger sm" data-act="acc-del" data-name="${esc(a.name)}">Supprimer</button><span class="spacer"></span><button class="btn primary" data-act="acc-save" data-name="${esc(a.name)}">Enregistrer</button></div></div></div>`;
}

function linkedinAccountForm(a) {
  const be = { manual: "Publication à la main", dryrun: "Simulation", linkedin: "API LinkedIn" }[a.backend] || a.backend;
  return `<div class="card" data-acc="${esc(a.name)}">
    <div class="row"><div class="av sm">in</div><div><b>${esc(a.displayName || a.name)}</b> <span class="pill accent">${esc(a.line)}</span><div class="small muted">LinkedIn · ${be} · ${esc(a.timezone)} · ${(a.slots || []).join(", ")} ${liPill(a)}</div></div><span class="spacer"></span>
      ${a.backend === "linkedin" ? `<button class="btn sm primary" data-act="li-connect" data-name="${esc(a.name)}">${liConn(a.name).state === "disconnected" ? "Se connecter" : "Reconnecter"}</button>` : ""}
      <button class="btn sm" data-act="acc-check" data-name="${esc(a.name)}">${I.shield} Vérifier la connexion</button><button class="btn sm ghost" data-act="acc-toggle" aria-expanded="false" aria-controls="acc-body-${esc(a.name)}">Modifier</button></div>
    <div id="acc-body-${esc(a.name)}" class="acc-body hidden">
      <div class="grid"><div><label class="l">Ligne éditoriale</label><select name="line">${LINES.map(l => `<option ${a.line === l ? "selected" : ""}>${l}</option>`).join("")}</select></div>
        <div><label class="l">Publication</label><select name="backend">${[["linkedin", "API LinkedIn (officielle)"], ["manual", "À la main (repli sûr)"], ["dryrun", "Simulation"]].map(([k, l]) => `<option value="${k}" ${a.backend === k ? "selected" : ""}>${l}</option>`).join("")}</select></div>
        <div><label class="l">Fuseau horaire</label><input name="timezone" value="${esc(a.timezone)}"></div>
        <div><label class="l">Créneaux</label><input name="slots" value="${esc((a.slots || []).join(", "))}"></div></div>
      <div class="hint">Un post LinkedIn ne part jamais sans votre validation signée. Limite : 3 000 caractères. Statistiques indisponibles.</div>
      <label class="l">Voix</label><textarea name="voice" rows="6">${esc(a.voice)}</textarea>
      <label class="l">Consignes</label><textarea name="instructions">${esc(a.instructions)}</textarea>
      <label class="l">Sujets</label><input name="topics" value="${esc((a.topics || []).join(", "))}">
      <div class="grid"><div><label class="l">Plafond de posts par semaine (0 = aucun)</label><input name="weeklyCap" type="number" min="0" value="${a.weeklyCap || 0}"></div>
        <div><label class="l">Longueur visée</label><select name="length">${[["court", "Courte (300 à 600 caractères)"], ["moyen", "Moyenne (600 à 1 200)"], ["long", "Longue (1 200 à 2 000)"]].map(([k, l]) => `<option value="${k}" ${(a.length || "court") === k ? "selected" : ""}>${l}</option>`).join("")}</select></div></div>
      <div class="row mt-16"><button class="btn ghost danger sm" data-act="acc-del" data-name="${esc(a.name)}">Supprimer</button><button class="btn sm" data-act="plan-week" data-name="${esc(a.name)}" title="Propose 7 jours d'idées (aucun post, aucune date)">Plan 7 jours</button><span class="spacer"></span><button class="btn primary" data-act="acc-save" data-name="${esc(a.name)}">Enregistrer</button></div></div></div>`;
}

function readAccountForm(card, base) {
  const o = { ...base };
  o.timing = { ...(base.timing || {}) }; o.ideas = { ...(base.ideas || {}) };
  $$("[name]", card).forEach(i => {
    const k = i.name;
    if (k.includes(".")) {
      const [g, f] = k.split("."), v = i.value.trim();
      o[g][f] = i.type === "checkbox" ? i.checked : f === "themes" ? v.split("\n").map(x => x.trim()).filter(Boolean)
        : i.type === "number" ? (v === "" ? null : +v) : v;
      return;
    }
    if (i.type === "checkbox") o[k] = i.checked;
    else if (k === "slots" || k === "topics") o[k] = i.value.split(",").map(x => x.trim()).filter(Boolean);
    else if (k === "dailyLimit" || k === "weeklyCap") o[k] = +i.value;
    else if (k === "examples") o[k] = i.value.split(/^\s*---\s*$/m).map(x => x.trim()).filter(Boolean);
    else o[k] = i.value.trim();
  });
  if ($("[data-types]", card)) o.postTypes = readTypes(card);
  if ($("[data-prompt]", card)) o.prompts = readPrompts(card);
  return o;
}

// ------------------------------------------------------------------ actions (délégation)
// Zone où s'écrit le résultat d'une aide LinkedIn. À chercher après la réponse : un rendu a pu la remplacer entre-temps.
const liOut = id => $(`[data-li-out="${id}"]`);
// Résultats d'aide affichés quand on clique sur « Actualiser l'écran » : le rendu qui suit les remet sous leur post.
let aids = [];
function aidRestore() {
  for (const old of aids.splice(0)) {
    const slot = liOut(old.dataset.liOut);
    if (!slot) continue; // post parti de l'écran
    slot.insertAdjacentElement("afterend", old);
    slot.remove();
  }
}
const actions = {
  async theme() {
    const next = THEMES[(THEMES.indexOf(themePref()) + 1) % THEMES.length];
    store.set("theme", next); applyTheme(); toast(`Thème : ${THEME_LABEL[next]}`);
  },
  "poll-pause"() {
    const next = !pollPaused();
    setPollPaused(next);
    applyPollPause();
    if (!offline) syncNote(next ? USER_PAUSE_NOTE : "");
  },
  // Recharge l'état sans attendre la relève. Le message ne vient qu'une fois l'écran redessiné ; un échec est dit par run.
  async "manual-refresh"(b) {
    if (await run(b, async () => true, null, { loaded: () => { aids = $$("[data-li-out]").filter(x => x.innerHTML) } })) toast("Écran à jour");
  },
  async logout() { mobileMenuOpen = false; syncNote(""); await api("/api/auth/logout", {}); S = null; boot() },
  "mnav-toggle"() { setMobileMenu(!mobileMenuOpen) },
  "mnav-close"() { setMobileMenu(false, { restoreFocus: true }) },
  async generate(b) {
    const ctx = b.dataset.ctx, acc = $("#acc-" + ctx).value, topic = $("#brief-" + ctx).value, n = +store.get("n", 3), type = $("#type-" + ctx)?.value || "";
    const ps = await run(b, () => api("/api/draft", { account: acc, topic, n, type }), r => `${r.length} brouillon${r.length > 1 ? "s" : ""} prêt${r.length > 1 ? "s" : ""} à valider`, { wait: "Écriture…", noReload: true });
    store.set("brief", "");
    S = await freshState();
    if (route() === "queue") return render();
    render();
    const out = $("#gen-" + ctx);
    if (out) out.innerHTML = `<div data-fresh><h2>Tout juste écrits</h2>${ps.map(p => tweetCard(S.posts.find(x => x.id === p.id) || p, "edit")).join("")}</div>`, bindDraftEditors(out);
  },
  async validate(b) { await doValidate(b, {}) },
  async now(b) { if (confirm("Publier ce post sur X dans la minute ?")) await doValidate(b, { now: true }) },
  async "validate-at"(b) {
    const id = b.dataset.id, el = $(`[data-at="${CSS.escape(id)}"] input`);
    if (toggleDisclosure(b)) slotDrafts.set(id, el.value);
    else { slotDrafts.delete(id); clearFieldError(el) }
  },
  async "validate-at-go"(b) {
    const el = b.closest("[data-at]").querySelector("input"), v = el.value;
    if (!v) return setFieldError(el, "Choisissez une date et une heure");
    await doValidate(b, { at: new Date(v).toISOString() });
  },
  async save(b) {
    const id = b.dataset.id;
    const r = await run(b, () => pushEdit(id), null, { noReload: true });
    if (r === null) return toast("Rien à enregistrer : le texte n'a pas changé");
    toast(id in edits ? "Enregistré, sauf ce que vous avez tapé depuis" : "Enregistré");
    const next = await freshState();
    // saisie en cours : un rendu ferait perdre le curseur, et S ne change pas sans rendu. Il porte déjà ce post enregistré.
    if (id in edits) return;
    S = next; syncNote(idleNote()); render();
  },
  // la retouche d'un post planifié ou publié n'est gardée que dans ce navigateur : seul ce clic, confirmé, l'efface
  async "edit-drop"(b) {
    const id = b.dataset.id;
    if (!confirm("Abandonner cette retouche ? Son texte, gardé seulement dans ce navigateur, sera effacé. Le post ne change pas.")) return;
    delete edits[id];
    keptOpen.delete(id);
    render();
    postCard(id)?.focus();
    toast("Retouche abandonnée : le post n'a pas changé");
  },
  "ai-show"(b) { const r = aiReady.get(b.dataset.id), open = toggleDisclosure(b); if (r) r.open = open },
  // la frappe n'existe que dans ce navigateur : seul ce clic, confirmé, l'efface
  async "ai-take"(b) {
    const id = b.dataset.id, p = S.posts.find(x => x.id === id);
    if (!p || !aiHidden(p)) { render(); return toast("Rien n'est remplacé : le texte a changé depuis", true) }
    if (!confirm(`Remplacer votre frappe par ${readyName(id)} ? Le texte que vous avez tapé, gardé seulement dans ce navigateur, sera effacé.`)) return;
    const shown = aiReady.get(id).restored ? "Version restaurée affichée" : "Version de l'IA affichée";
    delete edits[id];
    render();
    postCard(id)?.focus();
    toast(shown);
  },
  async restore(b) {
    if (!confirm("Restaurer cette version ? Elle devient la version courante ; l'actuelle reste dans l'historique.")) return;
    const before = edits[b.dataset.id];
    await aiWrite(b, async id => {
      const r = await api(`/api/posts/${id}/restore`, { index: +b.dataset.idx });
      // le texte local n'est abandonné qu'une fois la version restaurée par le serveur, et s'il n'a pas bougé depuis le clic
      if (edits[id] === before) delete edits[id];
      return r;
    }, "Version restaurée");
  },
  async reject(b) {
    const id = b.dataset.id, reason = $(`[data-fb="${id}"]`).value.trim() || prompt("Pourquoi ? (facultatif, l'IA en tiendra compte)") || "";
    await run(b, () => api(`/api/posts/${id}/reject`, { reason }), "Rejeté");
  },
  async rewrite(b) {
    const id = b.dataset.id, el = $(`[data-fb="${id}"]`), typed = el.value, fb = typed.trim();
    if (!fb) return setFieldError(el, "Écrivez d'abord ce qu'il faut changer");
    // version connue du post : un texte modifié depuis donne une autre demande, même avec la même consigne
    const path = `/api/posts/${id}/rewrite`, version = () => S.posts.find(x => x.id === id)?.version || 0;
    let key;
    const ask = async () => {
      const before = version();
      await pushEdit(id);
      // Réponse perdue, puis écran redessiné : le post montre la version écrite par cette demande, une de plus que celle
      // envoyée. Elle repart telle quelle. Une autre écriture depuis, ou une retouche enregistrée par ce clic : nouvelle demande.
      const now = version(), last = { feedback: fb, version: now - 1 };
      const again = now === before && unanswered.has(requestKey(path, last));
      const body = again ? last : { feedback: fb, version: now };
      key = requestKey(path, body);
      const request = unanswered.get(key) || newRequestId();
      unanswered.set(key, request);
      const r = await api(path, body);
      // réponse lue, texte pas encore affiché : si le rechargement échoue, le clic suivant rend ce résultat sans rappeler l'IA
      unanswered.set(key, request);
      return r;
    };
    // la consigne ne part que si la réécriture est à l'écran
    const seen = current => { unanswered.delete(key); if (current && notes.get("fb-" + id) === typed) notes.delete("fb-" + id) };
    await aiWrite(b, ask, "Réécrit", { wait: "Réécriture…", seen });
  },
  async "li-reply-draft"(b) {
    const el = $("#rp-target"), target = el.value.trim(), url = $("#rp-url").value.trim();
    if (!target) return setFieldError(el, "Collez d'abord le texte");
    await create(b, "/api/reply-draft", { account: $("#rp-acc").value, target, url, comment: store.get("rmode", "reply") === "comment" }, "Brouillon ajouté : copiez-le puis postez-le vous-même", { wait: "Écriture…" });
  },
  async "hand-copy"(b) {
    const id = b.dataset.id, ta = $(`[data-edit="${id}"]`), text = ta ? ta.value : (S.posts.find(x => x.id === id)?.text || "");
    try { await navigator.clipboard.writeText(text); toast("Texte copié") } catch { toast("Copie impossible : sélectionnez le texte à la main", true) }
  },
  async "hand-done"(b) {
    const id = b.dataset.id;
    await run(b, () => pushThen(id, "handled"), "Marqué comme traité");
  },
  async "li-hooks"(b) {
    const id = b.dataset.id;
    const r = await run(b, () => pushThen(id, "hooks"), null, { wait: "Accroches…", noReload: true }), out = liOut(id);
    if (!out) return;
    out.innerHTML = r.hooks.length ? `<div class="small muted">Choisissez une première ligne, ou aucune (rien ne change sans « Appliquer ») :</div>${r.hooks.map(h => `<div class="row mt-4"><span class="fx-1">${esc(h)}</span><button class="btn sm" data-act="li-hook-apply" data-id="${esc(id)}" data-hook="${esc(h)}">Appliquer</button></div>`).join("")}` : `<div class="small muted">Aucune accroche proposée.</div>`;
    announce(r.hooks.length ? `${r.hooks.length} accroche(s) proposée(s) sous le brouillon` : "Aucune accroche proposée");
  },
  async "li-hook-apply"(b) { await aiWrite(b, id => api(`/api/posts/${id}/hooks/apply`, { hook: b.dataset.hook }), "Accroche appliquée : contrôle anti-tics à relancer") },
  async "li-humanize"(b) {
    const id = b.dataset.id;
    const r = await run(b, () => pushThen(id, "humanize"), null, { wait: "Humanizer…", noReload: true }), out = liOut(id);
    if (!out) return;
    out.innerHTML = `<div class="small muted">Version proposée (rien n'est appliqué sans clic) :</div><div class="sample pre-wrap">${esc(r.text)}</div>
      ${r.changes.length ? `<ul class="small tics">${r.changes.map(c => `<li>${esc(c)}</li>`).join("")}</ul>` : `<div class="small muted">Aucun changement proposé.</div>`}
      <div class="row mt-6"><span class="spacer"></span><button class="btn sm primary" data-act="li-humanize-apply" data-id="${esc(id)}">Appliquer cette version</button></div>`;
    out.dataset.text = r.text;
    announce("Version proposée sous le brouillon, rien n'est appliqué");
  },
  async "li-humanize-apply"(b) {
    const text = b.closest("[data-li-out]").dataset.text;
    await aiWrite(b, id => api(`/api/posts/${id}/humanize/apply`, { text }), "Version appliquée : contrôle anti-tics à relancer");
  },
  async "li-audit"(b) {
    const id = b.dataset.id;
    const r = await run(b, () => pushThen(id, "audit"), null, { wait: "Audit…", noReload: true }), out = liOut(id);
    if (!out) return;
    out.innerHTML = `<div class="small muted">Audit (informatif, ne bloque rien) · ${r.chars} caractères, accroche de ${r.hookChars}</div>${ticsHTML(r.tics)}
      ${r.suggestions.length ? `<ul class="small tics">${r.suggestions.map(x => `<li><b>${esc(x.area)}</b> : ${esc(x.advice)}</li>`).join("")}</ul>` : `<div class="small muted">Pas de suggestion.</div>`}`;
    announce(`Audit terminé : ${r.suggestions.length} suggestion(s), ${ticsText(r.tics)}`);
  },
  async "li-tics"(b) {
    const id = b.dataset.id;
    const r = await run(b, () => pushThen(id, "tics"), null, { noReload: true }), out = liOut(id);
    if (!out) return;
    out.innerHTML = ticsHTML(r.tics);
    announce(`Contrôle terminé : ${ticsText(r.tics)}`);
  },
  async "media-alt"(b) {
    const id = b.dataset.id, alt = $(`[data-alt="${id}"]`).value.trim();
    await run(b, () => api(`/api/posts/${id}/media`, { alt }), "Texte alternatif enregistré");
  },
  async "media-remove"(b) {
    await run(b, () => api(`/api/posts/${b.dataset.id}/media`, { path: "" }), "Image retirée");
  },
  async "plan-week"(b) { await run(b, () => api(`/api/accounts/${encodeURIComponent(b.dataset.name)}/plan-week`, {}), r => `${r.length} idée(s) proposée(s) : à retrouver dans la banque d'idées (aucun post créé)`, { wait: "Plan…" }) },
  async "add-linkedin"(b) {
    const line = (prompt("Ligne éditoriale : " + LINES.join(", ")) || "").trim();
    if (!line) return;
    await run(b, () => api("/api/accounts", { name: "linkedin-" + line, platform: "linkedin", line, backend: "manual", language: "français", timezone: "Europe/Paris", slots: ["09:00", "12:30", "18:00"] }), "Compte LinkedIn ajouté");
  },
  async "li-connect"(b) {
    await run(b, async () => {
      const r = await api("/api/linkedin/connect?account=" + encodeURIComponent(b.dataset.name));
      if (!/^https:\/\/www\.linkedin\.com\//.test(r.url)) throw new Error("adresse de connexion inattendue");
      location.href = r.url;
    }, null, { noReload: true });
  },
  async "to-manual"(b) {
    if (!confirm("Ce post ne partira plus par l'API : vous le publierez vous-même sur LinkedIn, puis vous le marquerez comme publié. Continuer ?")) return;
    await run(b, () => api(`/api/posts/${b.dataset.id}/manual`, {}), "À publier à la main");
  },
  async "inbox-sync"(b) { await run(b, () => api("/api/inbox/sync", { account: b.dataset.name }), r => r?.length ? `${r.reduce((n, x) => n + x.new, 0)} nouvelle(s) réponse(s)` : "Rien à relever (boîte désactivée ?)") },
  async "inbox-status"(b) { await run(b, () => api(`/api/inbox/${b.dataset.id}/status`, { status: b.dataset.status }), "Statut mis à jour") },
  async "inbox-draft"(b) { await run(b, () => api(`/api/inbox/${b.dataset.id}/draft`, {}), "Brouillon prêt : il attend votre validation dans « À valider »", { wait: " Rédaction" }) },
  async "inbox-settings"(b) {
    const n = b.dataset.name, g = id => document.getElementById(id + "-" + n);
    await run(b, () => api(`/api/accounts/${encodeURIComponent(n)}/inbox`, { enabled: g("ib-on").checked, everyMinutes: +g("ib-every").value, dailyCap: +g("ib-cap").value, windowDays: +g("ib-win").value }), "Réglages enregistrés", { form: ["ib-on", "ib-every", "ib-cap", "ib-win"].map(g) });
  },
  async pause(b) {
    const on = b.dataset.paused === "1";
    if (on && !confirm("Mettre ce compte en pause ? Plus rien ne sera publié pour lui tant que vous ne l'aurez pas repris.")) return;
    await run(b, () => api(`/api/accounts/${encodeURIComponent(b.dataset.name)}/pause`, { paused: on }), on ? "Compte en pause" : "Publication reprise");
  },
  async "uncertain-link"(b) {
    const url = (prompt("Lien du post publié (https://x.com/<compte>/status/<identifiant> ou lien LinkedIn) :") || "").trim();
    if (url) await run(b, () => api(`/api/posts/${b.dataset.id}/uncertain`, { url }), "Post marqué comme publié");
  },
  async "uncertain-resend"(b) {
    if (confirm("Avez-vous vérifié sur le compte que ce post n'est PAS en ligne ? Il sera republié à la prochaine passe.")) await run(b, () => api(`/api/posts/${b.dataset.id}/uncertain`, { notSent: true }), "Relancé : il repart à la prochaine passe");
  },
  async "mark-published"(b) { const url = (prompt("Lien du post LinkedIn (facultatif) :") || "").trim(); await run(b, () => api(`/api/posts/${b.dataset.id}/mark-published`, { url }), "Marqué comme publié") },
  async unschedule(b) { await run(b, () => api(`/api/posts/${b.dataset.id}/unschedule`, {}), "Renvoyé en brouillon") },
  async "publish-due"(b) { await run(b, () => api("/api/publish-due", {}), r => r?.length ? `${r.length} post(s) traité(s)` : "Rien n'était dû") },
  // déplier ou réduire le texte d'une carte du calendrier, sans redessiner : le focus reste sur le bouton
  "ev-toggle"(b) {
    const id = b.dataset.id, open = !evOpen.has(id), p = S.posts.find(x => x.id === id);
    evOpen[open ? "add" : "delete"](id);
    b.closest(".ev").classList.toggle("expanded", open);
    b.setAttribute("aria-expanded", String(open));
    b.setAttribute("aria-label", evMoreName(p, open));
    b.textContent = evMoreText(open);
    syncScrollers();
  },
  // changer de jour : le serveur choisit l'heure selon la programmation du compte
  async "ev-move"(b) {
    const { id, day, d } = b.dataset;
    await moveByButton(b, () => api(`/api/posts/${id}/move`, { day: TZ.addDays(day, +d) }), r => `Reprogrammé ${fmtDate(r.scheduledAt)}`);
  },
  async "q-move"(b) {
    const { id, with: other, d } = b.dataset;
    if (other) await moveByButton(b, () => api("/api/schedule/reorder", { ids: +d < 0 ? [id, other] : [other, id] }), ORDER_MSG);
  },
  async week(b) { const d = +b.dataset.d; store.set("weekOff", d === 0 ? 0 : +store.get("weekOff", 0) + d); render() },
  async "mk-reply"(b) { await mkReply(b, false) },
  async "mk-quote"(b) { await mkReply(b, true) },
  async manual(b) {
    const file = $("#media").files[0];
    await create(b, "/api/write", { account: curAcc(), text: $("#manual").value }, "Ajouté à la file", { async after(p) {
      if (!file) return;
      try { await uploadMedia(p.id, file) } catch (e) { toast((e.message === UNSURE_MSG ? "Brouillon ajouté, image à vérifier : " : "Brouillon ajouté, mais l'image est refusée : ") + e.message, true) }
    } });
  },
  async fetch(b) { await run(b, () => api("/api/fetch", {}), fetchMsg, { wait: "Lecture…" }) },
  async bookmarks(b) { await run(b, () => api("/api/bookmarks", { account: $("#wacc").value, n: 20 }), r => `${r.added} signet(s) importé(s)`) },
  async triage(b) { await run(b, () => api("/api/triage", { account: $("#wacc").value }), triageMsg, { wait: "Tri…" }) },
  async "watch-add"(b) {
    const el = $("#wv"), value = el.value.trim();
    if (!value) return setFieldError(el, "Indiquez un compte ou une recherche à suivre");
    clearFieldError(el);
    const kind = $("#wk .on").dataset.k;
    await create(b, "/api/watch", { account: $("#wacc").value, kind, value, every: +$("#we").value }, "Ajouté à la veille", { onField: fieldRefusal(b, "#wv", value, BAD_WATCH) });
  },
  async "watch-rm"(b) { await run(null, () => api(`/api/watch/${b.dataset.id}/remove`, {}), "Retiré") },
  async "item-add"(b) {
    const el = $("#iref"), ref = el.value.trim();
    if (!ref) return setFieldError(el, "Collez d'abord le lien du post");
    clearFieldError(el);
    await create(b, "/api/items", { account: $("#wacc").value, ref }, r => r.existing ? "Ce post est déjà dans la veille" : "Ajouté", { onField: fieldRefusal(b, "#iref", ref, BAD_POST) });
  },
  async wf(b) { store.set("wf", b.dataset.f); render() },
  async "item-st"(b) { await run(b, () => api(`/api/items/${b.dataset.id}/status`, { status: b.dataset.st })) },
  async "item-draft"(b) { await run(b, () => api("/api/draft", { account: b.dataset.acc, item: b.dataset.id, n: 2 }), "Brouillons ajoutés à « À valider »", { wait: "Écriture…" }) },
  async "item-reply"(b) { await run(b, () => api("/api/reply", { account: b.dataset.acc, ref: b.dataset.tid }), "Réponse ajoutée à « À valider »", { wait: "Écriture…" }) },
  async "item-quote"(b) { await run(b, () => api("/api/reply", { account: b.dataset.acc, ref: b.dataset.tid, quote: true }), "Citation ajoutée à « À valider »", { wait: "Écriture…" }) },
  async metrics(b) { await run(b, () => api("/api/metrics", {}), r => `${r.updated} post(s) mis à jour${r.notFound ? ` · ${r.notFound} introuvable(s) sur X` : ""}`) },
  async pick(b) { picked = b.dataset.p; S.ai = { provider: picked, model: "" }; render() },
  async "ai-refresh"(b) { P = await run(b, () => api("/api/providers?refresh=1"), "Détection terminée", { noReload: true }); await composed(); render() },
  async "ai-test"(b) {
    const r = await run(b, () => api("/api/ai/test", { provider: S.ai.provider, model: $("#model").value }), null, { wait: "Test…", noReload: true });
    $("#ai-out").innerHTML = aiTestResult(r);
    announceTest(r);
  },
  async "ai-save"(b) {
    const provider = S.ai.provider;
    await run(b, async () => {
      const r = await api("/api/ai/select", { provider, model: $("#model").value, effort: $("#effort")?.value || "" });
      if (picked === provider) picked = "";
      return r;
    }, `IA : ${providerName(provider)}`, { form: $$("#model,#effort") });
  },
  async "acc-toggle"(b) { toggleDisclosure(b) },
  async "acc-save"(b) { const card = b.closest(".card"); await run(b, () => api("/api/accounts", readAccountForm(card, acct(b.dataset.name))), "Compte enregistré", { form: $$("[name],[data-prompt],[data-types]", card) }) },
  async "acc-del"(b) { if (confirm("Supprimer ce compte du studio ? Ses posts restent dans l'historique.")) await run(b, () => api(`/api/accounts/${encodeURIComponent(b.dataset.name)}/remove`, {}), "Compte supprimé") },
  async "acc-check"(b) {
    const r = await run(b, () => api(`/api/accounts/${encodeURIComponent(b.dataset.name)}/check`, {}), null, { wait: "Vérification…", noReload: true });
    r.ok ? toast(`Connecté en tant que @${r.profile?.screenName || "simulation"}${r.profile?.followersCount ? ` · ${nf(r.profile.followersCount)} abonnés` : ""}`) : toast(r.problem, true);
  },
  async "wizard-account"() { wizard.start(2, true) },
  async "guards-save"(b) {
    const L = id => $(id).value.split(",").map(x => x.trim()).filter(Boolean);
    await run(b, () => api("/api/settings", { minGapMinutes: +$("#gap").value, triageMinScore: +$("#tmin").value, maxItemsPerRun: +$("#maxi").value, competitors: L("#comp"), bannedPhrases: L("#ban") }), "Garde-fous enregistrés", { form: $$("#gap,#tmin,#maxi,#comp,#ban") });
  },
  async "voice-template"(b) {
    const ta = b.closest(".card").querySelector("[name=voice]");
    if (ta.value.trim() && !confirm("Ajouter le modèle à la suite de la voix actuelle ?")) return;
    ta.value = ta.value.trim() ? ta.value.trim() + "\n\n" + VOICE_TEMPLATE : VOICE_TEMPLATE; dirty = true; ta.focus();
  },
  async "fb-all"() { store.set("fbAll", 1); render() },
  async "fb-ignore"(b) { await run(null, () => api(`/api/learnings/${b.dataset.id}`, { ignored: b.checked })) },
  async "idea-suggest"(b) { const acc = $("#idea-acc").value; await run(b, () => api("/api/ideas/suggest", { account: acc }), r => ideaMsg(r, acct(acc)?.ideas?.autoDraft), { wait: "Réflexion…" }) },
  async "idea-keep"(b) { await run(b, () => api(`/api/ideas/${b.dataset.id}/keep`, {}), "Idée retenue") },
  async "idea-dismiss"(b) { await run(b, () => api(`/api/ideas/${b.dataset.id}/dismiss`, {}), "Idée écartée") },
  async "idea-draft"(b) { await run(b, () => api(`/api/ideas/${b.dataset.id}/draft`, {}), "Post rédigé : il attend dans « À valider »", { wait: "Écriture…" }) },
  async "tune-save"(b) {
    const box = $("#tune-common");
    await run(b, () => api("/api/settings", { rules: $("#rules").value.split("\n").map(x => x.trim()).filter(Boolean), prompts: readPrompts(box), postTypes: readTypes(box) }), "Réglages de l'IA enregistrés", { form: $$(FORM_FIELDS, box) });
  },
  async "pt-add"(b) { dirty = true; const box = b.parentElement.parentElement.querySelector("[data-types]"); box.insertAdjacentHTML("beforeend", typeRow({ share: 25 })); syncTypesEmpty(box); $(".ptype:last-child [data-f=label]", box).focus() },
  async "pt-defaults"(b) { dirty = true;
    const box = b.parentElement.parentElement.querySelector("[data-types]");
    if (box.children.length && !confirm("Remplacer les types affichés par les 4 types par défaut ?")) return;
    box.innerHTML = (S.defaults?.postTypes || []).map(typeRow).join(""); syncTypesEmpty(box);
  },
  async "pt-del"(b) {
    dirty = true;
    const box = b.closest("[data-types]");
    removeRowFocus(b.closest(".ptype"), '[data-act="pt-del"]', box?.parentElement?.querySelector('[data-act="pt-add"]'));
    syncTypesEmpty(box);
  },
  async synthesize(b) { await run(b, () => api("/api/rules/synthesize", {}), synthMsg, { wait: "Synthèse…" }) },
  async "perf-analyze"(b) { await run(b, () => api("/api/rules/analyze", {}), perfMsg, { wait: "Analyse…" }) },
  async "rule-accept"(b) { await run(b, () => api(`/api/rules/${b.dataset.id}/accept`, { text: $(`[data-rule="${b.dataset.id}"]`)?.value || "" }), "Règle en place") },
  async "rule-refuse"(b) { await run(b, () => api(`/api/rules/${b.dataset.id}/refuse`, {}), "Règle refusée") },
  async "rule-review"(b) { await run(b, () => api(`/api/rules/${b.dataset.id}/review`, { days: (i => i && i.value !== i.dataset.default ? Number(i.value) || 0 : 0)($(`[data-review-days="${b.dataset.id}"]`)) }), "Échéance enregistrée", { form: $$(`[data-review-days="${b.dataset.id}"]`) }) },
  async "rule-merge"(b) { if (!confirm("Fusionner ces deux règles ? La seconde sera retirée.")) return; await run(b, () => api("/api/rules/merge", { ids: b.dataset.ids.split(",") }), "Règles fusionnées") },
  async "rule-revoke"(b) { await run(b, () => api(`/api/rules/${b.dataset.id}/revoke`, {}), "Règle retirée") },
  async learn(b) { await create(b, "/api/learnings", { account: $("#la").value, text: $("#lt").value }, "Leçon ajoutée") },
  async unlearn(b) { await run(b, () => api(`/api/learnings/${b.dataset.id}/remove`, {})) },
};

// ------------------------------------------------------------------ sources
let SRC = null; // état des sources (GET /api/sources), chargé avec les réglages

function sourcesBox(a) {
  const src = a.sources || {}, rd = src.reddit || {}, users = (a.watch || []).filter(w => w.kind === "user");
  return `<details class="tune mt-18" data-sources="${esc(a.name)}"><summary>${I.radar} Sources de ce compte</summary>
    <label class="l">Changelog du produit (build in public)</label><input data-src="changelog" value="${esc(src.changelog || "")}" placeholder="https://exemple.fr/CHANGELOG.md">
    <div class="hint">Les nouvelles lignes arrivent dans la veille ; le premier relevé sert de référence.</div>
    <label class="l">Dépôts GitHub étoilés</label><input data-src="githubUser" value="${esc(src.githubUser || "")}" placeholder="Votre identifiant GitHub">
    <div class="hint">Chaque nouveau dépôt étoilé devient un contenu de veille.</div>
    <label class="toggle mt-14"><input type="checkbox" data-src="news" ${src.news ? "checked" : ""}><span class="sw"></span>Rédiger les actualités des sources primaires</label>
    <div class="l" id="src-primary-lbl-${esc(a.name)}">Sources primaires (comptes suivis)</div>
    ${users.length ? `<div class="chips" role="group" aria-labelledby="src-primary-lbl-${esc(a.name)}">${users.map(w => `<label class="chip ${w.primary ? "on" : ""}"><input type="checkbox" data-primary="${esc(w.id)}" ${w.primary ? "checked" : ""}>@${esc(w.value)}</label>`).join("")}</div>
      <div class="hint">Un nouveau post d'une source primaire est rédigé en actualité une fois son fil calmé.</div>` : `<div class="hint">Suivez d'abord des comptes dans la Veille.</div>`}
    <label class="l">Consigne des brouillons de news</label><textarea data-src="newsPrompt" rows="3" placeholder="${esc(S.settings.newsPrompt || SRC?.defaults?.newsPrompt || "Vide : la consigne commune")}">${esc(src.newsPrompt || "")}</textarea>
    <label class="l">Reddit : subs à relever (un par ligne)</label><textarea data-src="redditSubs" rows="4" placeholder="${esc((SRC?.defaults?.redditSubs || []).join("\n") || "vibecoding\nClaudeCode")}">${esc((rd.subs || []).join("\n"))}</textarea>
    <div class="hint">Lecture seule via l'archive publique Arctic Shift, une fois toutes les 2 h : le studio n'appelle jamais Reddit. Vide : pas de veille Reddit.
      <button data-act="reddit-prefill" class="link-btn">Proposer les subs conseillés</button> (appliqués seulement à l'enregistrement).</div>
    <label class="l">Reddit : mots-clés facultatifs (un par ligne)</label><textarea data-src="redditKeywords" rows="2">${esc((rd.keywords || []).join("\n"))}</textarea>
    <label class="toggle mt-14"><input type="checkbox" data-src="redditWarmup" ${rd.warmup === false ? "" : "checked"}><span class="sw"></span>Réchauffement actif (aucune mention de KinFlux ni aucun lien dans les réponses)</label>
    <label class="l">Reddit : domaine KinFlux autorisé pour un lien (hors réchauffement)</label><input data-src="redditDomain" value="${esc(rd.domain || "")}" placeholder="Vide : aucun lien dans les réponses">
    <label class="l">Reddit : prénoms d'enfants à ne jamais citer (r/daddit, un par ligne)</label><textarea data-src="redditChildNames" rows="2">${esc((rd.childNames || []).join("\n"))}</textarea>
    <div class="hint">Jamais envoyés à Reddit : seulement comparés au texte des brouillons. Sur r/daddit, tout prénom d'enfant ou détail identifiant est rejeté.</div>
    <label class="l">Méthode de récupération (consignes libres)</label><textarea data-src="method" rows="3" placeholder="Ex. : garde les annonces officielles et les retours d'expérience chiffrés, ignore les rumeurs.">${esc(src.method || "")}</textarea>
    <div class="hint">Transmise à l'IA à chaque tri de la veille.</div>
    <div class="row mt-12"><span class="small muted" data-src-status="${esc(a.name)}"></span><span class="spacer"></span>
      <button class="btn ghost sm" data-act="src-poll" data-name="${esc(a.name)}">${I.refresh} Relever maintenant</button><button class="btn sm primary" data-act="src-save" data-name="${esc(a.name)}">Enregistrer les sources</button></div></details>`;
}

function sourcesCommon() {
  setTimeout(loadSources, 0); // état et valeurs par défaut, complétés une fois la page affichée
  const st = S.settings, d = SRC?.defaults || {};
  const num = (k, label, def) => `<div><label class="l">${label}</label><input data-srcg="${k}" type="number" min="0" value="${st[k] || ""}" placeholder="${def ?? ""}"></div>`;
  return `<h2>Sources et actualités</h2>
    <div class="card" id="src-common"><p class="small muted mt-0">Communs à tous les comptes. Chaque compte choisit ses sources dans sa fiche (Comptes X › Modifier › Sources de ce compte).</p>
      <div class="grid">${num("newsQuietMinutes", "Attendre que le fil se calme (min)", d.newsQuietMinutes)}${num("newsMaxAgeHours", "Âge maximum d'une actualité (h)", d.newsMaxAgeHours)}
        ${num("newsMaxPerDay", "Actualités par jour et par compte", d.newsMaxPerDay)}${num("sourcesEveryMinutes", "Relever changelog et étoiles toutes les (min)", d.sourcesEveryMinutes)}</div>
      <label class="l">Consigne des brouillons de news</label><textarea data-srcg="newsPrompt" rows="3" placeholder="${esc(d.newsPrompt || "")}">${esc(st.newsPrompt || "")}</textarea>
      <div class="row mt-12"><button class="btn ghost sm" data-act="news-now">${I.spark} Rédiger les actualités maintenant</button><span class="spacer"></span><button class="btn primary" data-act="src-common-save">Enregistrer</button></div></div>`;
}

// charge l'état des sources puis complète l'affichage des réglages
async function loadSources() {
  try { SRC = await api("/api/sources") } catch { return }
  $$("[data-src-status]").forEach(el => {
    const x = SRC.accounts?.[el.dataset.srcStatus];
    if (!x) return;
    const parts = [];
    if (x.changelogAt) parts.push(`changelog relevé ${rel(x.changelogAt)}`);
    if (x.starsAt) parts.push(`étoiles relevées ${rel(x.starsAt)}`);
    if (x.redditAt) parts.push(`Reddit relevé ${rel(x.redditAt)}`);
    if (x.newsCount) parts.push(`${x.newsCount} actualité(s) aujourd'hui`);
    el.innerHTML = esc(parts.join(" · ")) + (x.lastError ? ` <span class="txt-bad">${esc(x.lastError)}</span>` : "") + (x.redditError ? ` <span class="txt-bad">Reddit : ${esc(x.redditError)}</span>` : "");
  });
  const d = SRC.defaults || {};
  $$("[data-srcg]").forEach(i => { if (!i.placeholder && d[i.dataset.srcg] != null) i.placeholder = d[i.dataset.srcg] });
}

const lines = v => v.split("\n").map(x => x.trim()).filter(Boolean);
Object.assign(actions, {
  "reddit-prefill"(b) {
    const ta = b.closest("[data-sources]").querySelector('[data-src="redditSubs"]');
    if (!ta.value.trim()) ta.value = (SRC?.defaults?.redditSubs || []).join("\n");
  },
  async "src-save"(b) {
    const box = b.closest("[data-sources]"), g = k => box.querySelector(`[data-src="${k}"]`);
    const sources = { changelog: g("changelog").value.trim(), githubUser: g("githubUser").value.trim(), news: g("news").checked, newsPrompt: g("newsPrompt").value.trim(), method: g("method").value.trim(),
      reddit: { subs: lines(g("redditSubs").value), keywords: lines(g("redditKeywords").value), warmup: g("redditWarmup").checked, domain: g("redditDomain").value.trim(), childNames: lines(g("redditChildNames").value),
        ...(acct(b.dataset.name)?.sources?.reddit?.everyMinutes ? { everyMinutes: acct(b.dataset.name).sources.reddit.everyMinutes } : {}) } };
    const primary = $$("[data-primary]", box).filter(c => c.checked).map(c => c.dataset.primary);
    await run(b, () => api(`/api/accounts/${encodeURIComponent(b.dataset.name)}/sources`, { sources, primary }), "Sources enregistrées", { form: $$("[data-src],[data-primary]", box) });
  },
  async "src-poll"(b) { await run(b, () => api("/api/sources/poll", { account: b.dataset.name }), pollMsg, { wait: "Relevé…" }) },
  async "news-now"(b) { await run(b, () => api("/api/news/draft", {}), newsMsg, { wait: "Écriture…" }) },
  async "src-common-save"(b) {
    const box = $("#src-common"), o = {};
    $$("[data-srcg]", box).forEach(i => { o[i.dataset.srcg] = i.type === "number" ? (+i.value || 0) : i.value.trim() });
    await run(b, () => api("/api/settings", o), "Réglages des sources enregistrés", { form: $$("[data-srcg]", box) });
  },
});

function autosize(ta) { ta.style.height = "auto"; ta.style.height = ta.scrollHeight + 4 + "px" }

// Champs de brouillon d'un écran : garde la frappe, tient à jour le compteur et les repères à compléter.
// Un brouillon Reddit n'a ni l'un ni l'autre : seule sa frappe est gardée.
function bindDraftEditors(root) {
  $$("[data-edit]", root).forEach(ta => {
    const id = ta.dataset.edit, cnt = document.getElementById("cnt-" + id), ph = document.getElementById("ph-" + id);
    const max = cnt && maxLen(S.posts.find(x => x.id === id)?.account);
    let wasOver = !!cnt && len(ta.value) > max;
    autosize(ta);
    ta.oninput = () => {
      edits[id] = ta.value;
      autosize(ta);
      if (!cnt) return;
      const n = len(ta.value), over = n > max, holes = placeholders(ta.value).length > 0;
      cnt.textContent = cntText(n, max);
      cnt.classList.toggle("over", over);
      cnt.previousElementSibling.outerHTML = ring(n, max);
      markError(ta, cnt.id, over);
      ph.hidden = !holes;
      ph.innerHTML = phText(ta.value);
      markError(ta, ph.id, holes);
      if (over !== wasOver) announce(over ? `Limite dépassée : ${n} caractères sur ${max}` : `Limite respectée : ${n} caractères sur ${max}`);
      wasOver = over;
    };
  });
}

// Une demande répétée rend le post dans son état actuel : il a pu partir, ou échouer, depuis.
function validatedMsg(p) {
  switch (p.status) {
    case "validated": case "publishing": return "Validé : publication dans la minute";
    case "published": return "Publié";
    case "manual": return "À publier à la main";
    case "uncertain": return { err: true, msg: "Envoi non confirmé : vérifiez sur le compte avant de recommencer" };
    case "failed": return { err: true, msg: "La publication a échoué" + (p.error ? " : " + p.error : "") };
    default: return `Planifié ${rel(p.scheduledAt)} (${fmtDate(p.scheduledAt)})`;
  }
}

async function doValidate(b, extra) {
  let by = who() || $("#who")?.value.trim();
  if (!by) { by = (prompt("Votre nom, pour signer la validation :") || "").trim(); if (!by) return; store.set("who", by) }
  const id = b.dataset.id, path = `/api/posts/${id}/validate`;
  await run(b, async () => {
    await pushEdit(id);
    const post = S.posts.find(x => x.id === id);
    if (post && isLI(post.account)) {
      // contrôle anti-tics lancé au moment de la validation, résultat affiché avant confirmation
      const c = await api(`/api/posts/${id}/tics`, {}).catch(async e => {
        // Contrôle refusé par le serveur (e.data) alors qu'une validation est restée sans réponse : le post est sans
        // doute déjà validé. La même demande repart telle quelle ; le serveur la reconnaît, ou la refuse.
        const sent = "data" in e && [extra, { ...extra, ackTics: true }].find(x => unanswered.has(requestKey(path, { by, ...x })));
        if (!sent) throw e;
        // Le contrôle peut aussi être refusé pour une autre raison (écriture impossible). Un post encore à valider
        // serait alors planifié avec un ancien accord sur les tics : rien ne repart, ni si l'état ne se lit pas.
        const now = (await api("/api/state")).posts.find(x => x.id === id);
        if (!now || isDraft(now) || now.status === "rejected") throw e;
        extra = sent;
        return {};
      });
      if (c.needsAck) {
        const lines = c.tics.map(t => `- ${t.rule} (${t.severity}) : « ${t.excerpt} »`).join("\n");
        if (!confirm(`Tics d'IA repérés dans ce post :\n${lines}\n\nJe garde ces formulations et je valide ?`)) throw new Error("Validation annulée : corrigez les formulations repérées");
        extra = { ...extra, ackTics: true };
      }
    }
    const done = await api(path, { by, ...extra });
    slotDrafts.delete(id);
    return done;
  }, validatedMsg);
}

async function mkReply(b, quote) {
  const el = $("#ref"), ref = el.value.trim();
  if (!ref) return setFieldError(el, "Collez d'abord le lien du post");
  await create(b, "/api/reply", { account: curAcc(), ref, quote }, quote ? "Citation ajoutée à « À valider »" : "Réponse ajoutée à « À valider »", { wait: "Écriture…" });
}

function aiTestResult(r) {
  return r.ok ? `<div class="sample"><div class="row small muted mb-6">${icon("check", "ico-14-ok")} ${esc(providerName(r.provider))} répond en ${(r.ms / 1000).toFixed(1)} s</div>« ${esc(r.sample)} »</div>`
    : `<div class="tw-err mt-12" role="alert">${esc(r.error)}</div>`;
}

// un échec s'annonce déjà par le role=alert de son message
const announceTest = r => { if (r.ok) announce(`${providerName(r.provider)} répond en ${(r.ms / 1000).toFixed(1)} s`) };

async function dropMedia(id, file) {
  if (!file) return;
  try { await run(null, () => uploadMedia(id, file), "Image enregistrée : validation remise à zéro") } catch {}
}
document.addEventListener("dragover", e => { if (e.target.closest?.("[data-media-drop]") && e.dataTransfer?.types?.includes("Files")) e.preventDefault() });
document.addEventListener("drop", e => {
  const z = e.target.closest?.("[data-media-drop]");
  if (!z || !e.dataTransfer?.files?.length) return;
  e.preventDefault();
  dropMedia(z.dataset.mediaDrop, e.dataTransfer.files[0]);
});
document.addEventListener("change", async e => {
  const cx = e.target.closest("[data-ctx]");
  if (cx) { store.set("acc", cx.value); render(); return }
  const mf = e.target.closest("[data-media-file]");
  if (mf) { const f = mf.files[0]; mf.value = ""; dropMedia(mf.dataset.mediaFile, f); return }
  const sel = e.target.closest("[data-line]");
  if (sel) { try { await run(null, () => api(`/api/posts/${sel.dataset.line}/line`, { line: sel.value }), "Ligne changée : validation remise à zéro") } catch {} return }
  const sd = e.target.closest("[data-stat-days]");
  if (sd) { store.set("statDays", sd.value); render(); return }
  const lf = e.target.closest("[data-line-filter]");
  if (lf) { store.set("lineFilter", lf.value); render() }
});

document.addEventListener("keydown", e => {
  if (e.key === "Escape" && mobileMenuOpen) {
    e.preventDefault();
    setMobileMenu(false, { restoreFocus: true });
  }
});

document.addEventListener("click", async e => {
  if (mobileMenuOpen) {
    const mLink = e.target.closest("#mnav-menu a[data-mnav-link]");
    if (mLink) {
      const target = (mLink.getAttribute("href") || "").replace(/^#\/?/, "").split("/")[0];
      setMobileMenu(false, { restoreFocus: target === route() });
      return;
    }
    if (!e.target.closest("#mnav-menu, #mnav-more-btn")) {
      const primaryLink = e.target.closest(".mnav a");
      setMobileMenu(false, { restoreFocus: !primaryLink });
      if (e.target.closest("[data-act='mnav-close']")) return;
    }
  }
  if (e.target.closest("[data-skip]")) { e.preventDefault(); $("#view")?.focus(); return }
  const go = e.target.closest("[data-go]");
  if (go) { location.hash = "#/" + go.dataset.go; return }
  if (e.target.closest('input[aria-disabled="true"]')) { e.preventDefault(); return } // case ou fichier verrouillé (createLock)
  const b = e.target.closest("[data-act]");
  if (!b) return;
  if (b.getAttribute("aria-disabled") === "true") { e.preventDefault(); return }
  const fn = actions[b.dataset.act] || wizard.actions[b.dataset.act];
  if (!fn) return;
  try { await fn(b, e) } catch {}
});

// ------------------------------------------------------------------ onboarding
const VOICES = [
  ["Expert pédagogue", "J'explique simplement des sujets techniques, avec des exemples concrets. Ton chaleureux, tutoiement, phrases courtes."],
  ["Fondateur transparent", "Je partage les coulisses : chiffres, erreurs, décisions. Honnête, sans langue de bois, première personne."],
  ["Punchy & direct", "Phrases très courtes. Une idée forte par post. Opinions assumées, zéro remplissage."],
  ["Curateur de veille", "Je repère ce qui compte dans mon domaine et je l'explique en une phrase utile. Factuel, toujours la source en tête."],
];
const RHYTHMS = [["Tranquille", ["12:30"], 1], ["Régulier", ["09:00", "12:30", "18:00"], 3], ["Intensif", ["08:30", "11:00", "13:00", "16:30", "19:00"], 5]];

const wizard = {
  w: null,
  pending: false, // une étape est en cours d'envoi
  shown: null, // dernière étape affichée
  start(step = 0, addOnly = false) {
    const tz = Intl.DateTimeFormat().resolvedOptions().timeZone || "Europe/Paris";
    this.w = { step, addOnly, provider: S.ai?.provider || (P || []).find(p => p.available)?.id || "anthropic", model: S.ai?.model || "", test: null,
      method: "agentx", profile: null, session: "", handle: "", voice: "", goals: "", topics: [], language: "français", tz, rhythm: 1, validator: who(),
      competitors: (S.settings.competitors || []).join(", "), watch: [], drafts: null, saved: null };
    this.shown = null;
    this.render();
  },
  steps: ["Bienvenue", "IA", "Compte X", "Voix", "Rythme", "Veille", "Premier post"],
  render(fallbackSnap) {
    const snap = focusSnap() || fallbackSnap || null, w = this.w, st = this.steps;
    // repli sur le h1 de l'étape si le focus était perdu sur BODY dans l'assistant
    const lost = !snap && !!$("#root .ob") && (!document.activeElement || document.activeElement === document.body);
    // changement d'étape : le focus va au titre, qui annonce la nouvelle étape
    const moved = this.shown !== null && this.shown !== w.step;
    this.shown = w.step;
    // ajouter un compte : de « Compte X » à « Veille », où l'ajout se termine
    const first = w.addOnly ? 2 : 0, shown = st.slice(first, w.addOnly ? 6 : undefined);
    const where = `Étape ${w.step - first + 1} sur ${shown.length} : ${st[w.step]}`;
    document.title = titled(where);
    $("#root").innerHTML = `<div class="overlay"><div class="ob">
      <header class="ob-top"><span class="mark">${I.logo}</span><span class="brandword">XGrowth<span class="brand-sub">STUDIO</span></span><div class="steps" aria-hidden="true">${shown.map((_, i) => `<i class="${i + first === w.step ? "on" : i + first < w.step ? "done" : ""}"></i>`).join("")}</div></header>
      <main><p id="ob-step" class="ob-step">${esc(where)}</p><div id="obv"></div></main></div></div>`;
    this["s" + w.step]($("#obv"));
    $("#obv h1").setAttribute("aria-describedby", "ob-step"); // le titre reçoit le focus : l'étape est lue avec lui
    focusRestore(snap, lost || moved);
  },
  nav(nextLabel = "Continuer", opts = {}) {
    const first = this.w.addOnly ? 2 : 0;
    return `<div class="ob-nav">${this.w.step > first ? `<button class="btn ghost" data-act="ob-back">${I.arrowL} Retour</button>` : this.w.addOnly ? `<button class="btn ghost" data-act="ob-cancel">Annuler</button>` : ""}<span class="spacer"></span>
      ${opts.skip ? `<button class="btn ghost" data-act="ob-skip">${opts.skip}</button>` : ""}<button class="btn primary lg" data-act="ob-next" ${opts.disabled ? "disabled" : ""}>${nextLabel} ${I.arrowR}</button></div>`;
  },
  s0(v) {
    v.innerHTML = `<h1>Votre studio de croissance sur X, <span class="gradtext">piloté par l'IA</span>.</h1>
      <p class="lead">L'IA de votre choix écrit dans votre voix, surveille votre domaine et prépare vos posts. Vous gardez la main : rien ne part sans votre validation.</p>
      <div class="feat">
        <div class="card">${I.spark}<h2>Écrit comme vous</h2><p class="small muted">Votre ton, vos sujets, vos leçons. L'IA apprend de chaque retouche.</p></div>
        <div class="card">${I.radar}<h2>Veille et tri</h2><p class="small muted">Comptes, recherches et signets triés pour n'en garder que l'utile.</p></div>
        <div class="card">${I.shield}<h2>Vous validez</h2><p class="small muted">Garde-fous, créneaux, limites. Chaque post est signé avant l'envoi.</p></div>
      </div>
      <p class="muted">5 minutes pour tout configurer.</p>${this.nav("Commencer")}`;
  },
  s1(v) {
    const w = this.w;
    v.innerHTML = `<h1>Quelle IA écrit pour vous ?</h1>
      <p class="lead">XGrowth a détecté les IA disponibles sur ce serveur. Les CLI utilisent vos abonnements existants (Claude, ChatGPT) : rien à payer en plus.</p>
      ${providerCards(w.provider, "ob-")}
      <div class="row row-end mt-16">${field("obm", "Modèle (facultatif)", `<input id="obm" value="${esc(w.model)}" placeholder="${esc((P || []).find(p => p.id === w.provider)?.defaultModel || "Celui du fournisseur")}">`, "fx-1")}
        <button class="btn" data-act="ob-test">${I.spark} Tester cette IA</button><button class="btn ghost sm" data-act="ob-redetect" aria-label="Relancer la détection de l'IA" title="Relancer la détection de l'IA">${icon("refresh")}</button></div>
      <div id="obt">${w.test && w.test.provider === w.provider ? aiTestResult(w.test) : ""}</div>
      ${this.nav("Continuer", { skip: w.test?.ok ? "" : "Continuer sans tester" })}`;
  },
  s2(v) {
    const w = this.w;
    const m = (id, t, d, badge) => selectCard(w.method === id, `data-act="ob-method" data-m="${id}"`, `<span class="pcard-l h-sub">${t} ${badge || ""}</span><span class="pcard-l small muted m-6-b0">${d}</span>`);
    v.innerHTML = `<h1>Connectez votre compte X</h1><p class="lead">Choisissez comment XGrowth publie pour vous.</p>
      <div class="prov" role="group" aria-label="Connexion à X">${m("agentx", "Session X (AgentX)", "Le plus complet : publication, visuels, veille, signets. Utilise les cookies de votre navigateur.", '<span class="pill accent">Recommandé</span>')}
        ${m("xapi", "API X officielle", "Jeton OAuth 2.0. Lecture et recherche payantes côté X, pas de visuels.")}
        ${m("dryrun", "Simulation", "Pour essayer : rien n'est publié.")}</div>
      <div id="obx" class="mt-18"></div>${this.nav("Continuer", { disabled: !w.profile && w.method !== "dryrun" && w.method !== "xapi" })}`;
    const x = $("#obx");
    if (w.method === "agentx") {
      x.innerHTML = w.profile ? this.profileCard() : `<div class="card"><h2 class="h-sub">Récupérer vos cookies X</h2>
        <ol class="how"><li>Ouvrez <a href="https://x.com" target="_blank" rel="noopener">x.com</a>, connecté au compte à utiliser.</li><li>Outils de développement (⌥⌘I ou F12) → <b>Application</b> → <b>Cookies</b> → <code>https://x.com</code>.</li><li>Copiez les valeurs de <code>auth_token</code> et <code>ct0</code> ci-dessous.</li></ol>
        <div class="grid"><div><label class="l">auth_token</label><input id="oat" type="password" autocomplete="off" spellcheck="false"></div><div><label class="l">ct0</label><input id="oct" type="password" autocomplete="off" spellcheck="false"></div></div>
        <div class="notice mt-14">${I.alert}<div>Ces cookies donnent un accès complet à votre compte : ils restent sur ce serveur (fichier lisible par lui seul) et ne sont jamais renvoyés au navigateur. L'automatisation par session web n'est pas autorisée par les conditions de X : un risque de suspension existe.</div></div>
        <div class="row mt-14"><span class="spacer"></span><button class="btn primary" data-act="ob-connect">${I.shield} Connecter</button></div></div>`;
    } else if (w.method === "xapi") {
      x.innerHTML = `<div class="card"><label class="l">Votre handle X</label><input id="oh" value="${esc(w.handle)}" placeholder="@moncompte">
        <label class="l">Variable d'environnement du jeton (sur le serveur)</label><input id="otk" value="${esc(w.tokenEnv || "X_USER_TOKEN")}">
        <p class="hint">Créez une app sur developer.x.com, générez un jeton OAuth 2.0 utilisateur (scopes tweet.read tweet.write users.read bookmark.read) et définissez-le dans l'environnement du service (nom autorisé : <code>X_USER_TOKEN</code>, <code>X_USER_TOKEN_…</code> ou <code>X_TOKEN_…</code>).</p></div>`;
    } else {
      x.innerHTML = `<div class="card"><label class="l">Handle X à simuler</label><input id="oh" value="${esc(w.handle)}" placeholder="@moncompte"><p class="hint">Vous pourrez passer à une vraie connexion plus tard dans les réglages.</p></div>`;
    }
  },
  profileCard() {
    const p = this.w.profile;
    return `<div class="profile"><div class="av">${esc((p.screenName || "?")[0])}</div><div><b>${esc(p.name || p.screenName)}</b><div class="small muted">@${esc(p.screenName)} · ${nf(p.followersCount)} abonnés · ${nf(p.tweetsCount)} posts</div></div><span class="spacer"></span><span class="pill ok">${icon("check", "ico-12")} Connecté</span></div>`;
  },
  s3(v) {
    const w = this.w;
    v.innerHTML = `<h1>Comment voulez-vous sonner ?</h1><p class="lead">Partez d'un style puis ajustez-le avec vos mots. L'IA s'en sert pour chaque post.</p>
      <div class="chips">${VOICES.map(([t, d], i) => `<button type="button" class="chip ${w.voice === d ? "on" : ""}" data-act="ob-voice" data-i="${i}" aria-pressed="${w.voice === d}">${t}</button>`).join("")}</div>
      <label class="l">Votre voix</label><textarea id="ov" placeholder="Ton, style, personnalité, ce que vous ne faites jamais…">${esc(w.voice)}</textarea>
      <label class="l">Vos sujets (séparés par des virgules)</label><input id="ot" value="${esc(w.topics.join(", "))}" placeholder="IA, produit, entrepreneuriat">
      <label class="l">Vos objectifs (facultatif)</label><input id="og" value="${esc(w.goals)}" placeholder="Ex. : trouver mes 50 premiers clients, recruter un associé">
      <div class="grid"><div><label class="l">Langue des posts</label><input id="ol" value="${esc(w.language)}"></div></div>
      ${this.nav()}`;
  },
  s4(v) {
    const w = this.w;
    v.innerHTML = `<h1>Votre rythme et vos garde-fous</h1><p class="lead">Validez un brouillon : il prend automatiquement le prochain créneau libre.</p>
      <div class="prov" role="group" aria-label="Rythme de publication">${RHYTHMS.map(([t, slots, n], i) => selectCard(w.rhythm === i, `data-act="ob-rhythm" data-i="${i}"`, `<span class="pcard-l h-sub">${t}</span><span class="pcard-l small muted">${n} post${n > 1 ? "s" : ""} par jour</span><span class="chips mt-10">${slots.map(s => `<span class="pill">${s}</span>`).join("")}</span>`)).join("")}</div>
      <div class="grid"><div><label class="l">Fuseau horaire</label><input id="otz" value="${esc(w.tz)}"></div><div><label class="l">Votre nom (signe les validations)</label><input id="owho" value="${esc(w.validator)}" placeholder="Prénom" autocomplete="name"></div></div>
      <label class="l">Concurrents à ne jamais nommer (facultatif)</label><input id="ocomp" value="${esc(w.competitors)}" placeholder="Acme, Globex">
      ${this.nav()}`;
  },
  s5(v) {
    const w = this.w;
    v.innerHTML = `<h1>Que voulez-vous surveiller ?</h1><p class="lead">Des comptes qui vous inspirent, des concurrents, une recherche. L'IA vous signale ce qui mérite un post. Facultatif.</p>
      <div class="card"><div class="row row-end">${segGroup("Type de cible", TARGET_KINDS, "owk")}
        ${field("owv", "Cible à suivre", `<input id="owv" placeholder="@handle">`, "fx-1")}<button class="btn" data-act="ob-watch">Ajouter</button></div>
        <div class="chips mt-12">${w.watch.map((t, i) => `<span class="chip on">${t.kind === "user" ? "@" : "🔎 "}${esc(t.value)} <button data-act="ob-unwatch" data-i="${i}" class="link-btn x-muted" title="Retirer" aria-label="Retirer ${esc(t.value)}">✕</button></span>`).join("") || `<span class="small muted">Aucune cible pour l'instant.</span>`}</div></div>
      ${this.nav(w.addOnly ? "Créer le compte" : "Continuer", { skip: w.watch.length ? "" : "Passer" })}`;
    bindSeg("#owk", v, b => { $("#owv").placeholder = b.dataset.k === "user" ? "@handle" : "agents IA lang:fr -is:retweet" });
  },
  s6(v) {
    const w = this.w;
    v.innerHTML = `<h1>Votre premier post <span class="gradtext">en direct</span></h1>
      <p class="lead">${esc(providerName(w.provider))} écrit trois propositions pour @${esc(w.saved?.handle || "")}. Elles arrivent dans « À valider ».</p>
      <div class="composer glow"><label class="l l-m0" for="obb">Sujet du premier post (facultatif)</label><textarea id="obb" placeholder="Vide = idées tirées de vos thèmes"></textarea><div class="bar"><span class="spacer"></span><button class="btn primary" data-act="ob-gen">${I.spark} Écrire 3 propositions</button></div></div>
      <div id="obd" class="mt-16">${w.drafts ? w.drafts.map(p => tweetCard(p, "view")).join("") : ""}</div>
      ${this.nav("Ouvrir mon studio", { skip: "" })}`;
  },
  readStep() {
    const w = this.w, val = id => ($("#" + id)?.value || "").trim();
    if (w.step === 1) w.model = val("obm");
    if (w.step === 2 && w.method !== "agentx") { w.handle = val("oh").replace(/^@/, ""); if (w.method === "xapi") w.tokenEnv = val("otk") }
    if (w.step === 3) { w.goals = val("og"); w.voice = val("ov"); w.topics = val("ot").split(",").map(x => x.trim()).filter(Boolean); w.language = val("ol") || "français" }
    if (w.step === 4) { w.tz = val("otz"); w.validator = val("owho"); w.competitors = val("ocomp") }
  },
  // Une étape ne part qu'une fois : tout nouvel appel est refusé tant que le précédent n'est pas fini.
  async next(b) {
    if (this.pending) return;
    this.pending = true;
    try { await this.advance(b) } finally { this.pending = false }
  },
  async advance(b) {
    const w = this.w;
    this.readStep();
    if (w.step === 1) await run(b, () => api("/api/ai/select", { provider: w.provider, model: w.model }), null, { noReload: true });
    if (w.step === 2) {
      if (w.method !== "agentx" && !w.handle) return setFieldError($("#oh"), "Indiquez votre handle X");
      if (w.method === "agentx") w.handle = w.profile.screenName;
    }
    if (w.step === 4) {
      if (!w.validator) return setFieldError($("#owho"), "Indiquez votre nom : il signe chaque validation");
      store.set("who", w.validator);
      const comps = w.competitors.split(",").map(x => x.trim()).filter(Boolean);
      await api("/api/settings", { competitors: comps });
    }
    if (w.step === 5) {
      const [, slots, n] = RHYTHMS[w.rhythm];
      const name = w.handle.toLowerCase().replace(/[^a-z0-9_-]/g, "") || "principal";
      const acc = { name, handle: w.handle, displayName: w.profile?.name || "", backend: w.method, agentxAccount: w.method === "agentx" ? w.session : "", xapiTokenEnv: w.tokenEnv || "",
        language: w.language, timezone: w.tz, slots, dailyLimit: n + 1, voice: w.voice, goals: w.goals, topics: w.topics, instructions: "", triageRules: "", autoTriage: w.watch.length > 0, autoDraft: false, premium: false };
      // le bouton reste en attente jusqu'à la dernière cible de veille
      w.saved = await run(b, async () => {
        const saved = await api("/api/accounts", acc);
        for (const t of w.watch) await api("/api/watch", { account: name, kind: t.kind, value: t.value, every: 60 }).catch(err => toast(err.message, true));
        return saved;
      }, null, { noReload: true });
      store.set("acc", name);
      if (w.addOnly) { S = await api("/api/state"); location.hash = "#/settings"; render(); return toast(`@${w.handle} ajouté`) }
    }
    if (w.step === 6) return this.finish(b);
    w.step++; this.render(); window.scrollTo(0, 0);
  },
  async finish(b) {
    await run(b, () => api("/api/onboarding/complete", {}), null, { noReload: true });
    S = await api("/api/state");
    location.hash = this.w.drafts ? "#/queue" : "#/home";
    render();
    toast("Bienvenue dans votre studio ✨");
  },
  actions: {
    "ob-next": b => wizard.next(b),
    "ob-skip": b => wizard.next(b),
    "ob-back": () => { if (wizard.pending) return; wizard.readStep(); wizard.w.step--; wizard.render() },
    "ob-cancel": () => { location.hash = "#/settings"; render() },
    "ob-pick": b => { wizard.readStep(); wizard.w.provider = b.dataset.p; wizard.w.model = ""; wizard.render() },
    "ob-redetect": async b => { P = await run(b, () => api("/api/providers?refresh=1"), null, { noReload: true }); wizard.render() },
    "ob-test": async b => {
      wizard.readStep();
      const w = wizard.w;
      w.test = await run(b, () => api("/api/ai/test", { provider: w.provider, model: w.model }), null, { wait: "L'IA écrit…", noReload: true });
      wizard.render();
      announceTest(w.test);
    },
    "ob-method": b => { wizard.readStep(); wizard.w.method = b.dataset.m; wizard.render() },
    "ob-connect": async b => {
      const w = wizard.w, atEl = $("#oat"), ctEl = $("#oct"), at = atEl.value.trim(), ct = ctEl.value.trim();
      if (!ct) setFieldError(ctEl, "Collez la valeur du cookie ct0");
      if (!at) setFieldError(atEl, "Collez la valeur du cookie auth_token"); // en dernier : le focus va au premier champ vide
      if (!at || !ct) return;
      w.session = w.session || "x" + Math.random().toString(36).slice(2, 8);
      w.profile = await run(b, () => api("/api/x/agentx", { name: w.session, authToken: at, ct0: ct }), p => `Connecté en tant que @${p.screenName}`, { wait: "Connexion à X…", noReload: true });
      w.handle = w.profile.screenName;
      wizard.render();
    },
    "ob-voice": b => { const d = VOICES[+b.dataset.i][1]; wizard.readStep(); wizard.w.voice = d; wizard.render() },
    "ob-rhythm": b => { wizard.readStep(); wizard.w.rhythm = +b.dataset.i; wizard.render() },
    "ob-watch": () => {
      if (wizard.pending) return;
      const kind = $("#owk .on").dataset.k, value = $("#owv").value.trim().replace(kind === "user" ? /^@/ : /^$/, "");
      if (!value) return;
      wizard.w.watch.push({ kind, value }); wizard.render();
    },
    "ob-unwatch": b => { if (wizard.pending) return; wizard.w.watch.splice(+b.dataset.i, 1); wizard.render() },
    "ob-gen": async b => {
      const w = wizard.w;
      const ps = await run(b, () => api("/api/draft", { account: w.saved.name, topic: $("#obb").value, n: 3 }), null, { wait: "Écriture…", noReload: true });
      S = await api("/api/state");
      w.drafts = ps; wizard.render();
    },
  },
};

// ------------------------------------------------------------------ Reddit : brouillons de réponse (à publier à la main)
// ---- reddit:begin
// Lecture seule : les fils viennent de l'archive Arctic Shift, jamais de Reddit. Le studio ne
// publie, ne vote, ne suit et n'écrit à personne : on copie le texte, on le publie soi-même,
// puis on clique « Marquer publié ». Le texte d'un fil est une donnée : toujours échappé.
const isRedditItem = i => /^reddit:/.test(String(i.source || ""));
const isRedditDraft = p => p.kind === "reddit_reply";
const redditAccounts = () => (S.accounts || []).filter(a => a.platform !== "linkedin");
const hasReddit = () => redditAccounts().some(a => (a.sources?.reddit?.subs || []).length) || (S.items || []).some(isRedditItem) || (S.posts || []).some(isRedditDraft);
let RDT = null; // GET /api/reddit : compteur des mentions par compte

function redditItemCard(i) {
  const sub = String(i.source).slice(7), lines = String(i.text || "").split("\n"), title = lines[0], rest = lines.slice(1).join("\n").trim();
  const st = { kept: '<span class="pill accent">Gardé</span>', drafted: '<span class="pill ok">Brouillon rédigé</span>', ignored: '<span class="pill bad">Ignoré</span>' }[i.status] || "";
  const url = safeURL(i.url);
  return `<article class="card icard">
    <div class="ic-head"><div class="av sm">r/</div><div class="ic-who"><b>r/${esc(sub)}</b><span class="small muted">${i.postedAt ? rel(i.postedAt) : rel(i.fetchedAt)}${i.author ? ` · u/${esc(i.author)}` : ""}</span></div></div>
    ${st ? `<div class="ic-pills">${st}</div>` : ""}
    <div class="ic-text"><b>${esc(title)}</b>${rest ? `<div class="small mt-6 pre-wrap">${esc(rest.length > 400 ? rest.slice(0, 400) + "…" : rest)}</div>` : ""}</div>
    ${stoppedNote(i)}
    ${url ? `<div class="small muted"><a href="${esc(url)}" target="_blank" rel="noopener noreferrer">Ouvrir le fil dans votre navigateur</a></div>` : ""}
    <div class="ic-actions">
      <button class="btn primary sm" data-act="reddit-draft" data-id="${esc(i.id)}" data-acc="${esc(i.account)}">${I.spark} Rédiger une réponse</button>
      <div class="ic-row"><span class="spacer"></span>
        ${i.status !== "ignored" ? `<button class="btn sm ghost" data-act="item-st" data-st="ignored" data-id="${esc(i.id)}">Ignorer</button>` : `<button class="btn sm ghost" data-act="item-st" data-st="pending" data-id="${esc(i.id)}">Remettre à trier</button>`}
      </div></div></article>`;
}

function redditDraftCard(p) {
  const g = p.reddit || {}, done = p.status === "handled", text = shownText(p), daddit = String(g.sub || "").toLowerCase() === "daddit";
  const alertIc = icon("alert", "ico-14-va2");
  const targetUrl = safeURL(p.targetUrl), postUrl = safeURL(p.postUrn);
  const links = [
    targetUrl ? `<a href="${esc(targetUrl)}" target="_blank" rel="noopener noreferrer">Ouvrir le fil dans votre navigateur</a>` : "",
    postUrl ? `<a href="${esc(postUrl)}" target="_blank" rel="noopener noreferrer">Votre réponse</a>` : "",
  ].filter(Boolean).join(" · ");
  return `<article class="card" data-id="${esc(p.id)}">
    <div class="row"><b>r/${esc(g.sub || "")}</b>${g.warmup ? `<span class="pill accent" title="Aucune mention de KinFlux ni aucun lien">Réchauffement</span>` : ""}
      ${daddit ? `<span class="pill bad" title="Relecture protection des mineurs par Allan avant toute publication">r/daddit : relecture protection des mineurs</span>` : ""}
      <span class="spacer"></span><span class="small muted">${done ? `publiée ${rel(p.handledAt)}` : `créé ${rel(p.createdAt)}`}</span>${statusPill(p.status)}</div>
    ${p.targetText ? `<div class="tw-target"><div class="who">Fil</div>${esc(p.targetText)}</div>` : ""}
    ${done ? `<div class="tw-text pre-wrap">${esc(p.text)}</div>` : `<textarea aria-label="Texte de la réponse" class="tw-edit" data-edit="${esc(p.id)}" rows="8">${esc(text)}</textarea>`}
    ${keptEdit(p)}
    ${(p.warnings || []).map(w => `<div class="tw-why">${alertIc}<span>${esc(w)}</span></div>`).join("")}
    ${p.rationale && !done ? `<div class="tw-why">${I.bulb}<span>${esc(p.rationale)}</span></div>` : ""}
    ${links ? `<div class="small muted mt-6">${links}</div>` : ""}
    ${done ? "" : `<div class="tw-actions row-end">
      <button class="btn primary sm" data-act="hand-copy" data-id="${esc(p.id)}">Copier</button>
      ${field("rurl-" + p.id, "Lien de votre réponse (facultatif)", `<input id="rurl-${esc(p.id)}" data-rurl="${esc(p.id)}" value="${esc(notes.get("rurl-" + p.id))}" placeholder="Collez le lien après publication">`, "fx-1")}
      <button class="btn sm" data-act="reddit-published" data-id="${esc(p.id)}">${I.check} Marquer publié</button>
      <button class="btn sm ghost" data-act="save" data-id="${esc(p.id)}">Enregistrer</button>
      <button class="btn sm ghost danger" data-act="reddit-reject" data-id="${esc(p.id)}">Rejeter</button></div>`}
  </article>`;
}

function vReddit(v) {
  // UN SEUL compte source pour tout l'écran (listes, réglages, bouton Enregistrer, compteur, ajout par lien) :
  // le choix du sélecteur Reddit ; le compte du contexte global ne sert que tant qu'aucun choix valide n'existe.
  const accs = redditAccounts(), saved = store.get("rdAcc", null);
  const cur = accs.some(a => a.name === saved) ? saved : (accs.some(a => a.name === ctxName()) ? ctxName() : accs[0]?.name), f = store.get("rdf", "items");
  const items = (S.items || []).filter(i => i.account === cur && isRedditItem(i) && (i.status === "pending" || i.status === "kept")).slice().reverse();
  const drafts = (S.posts || []).filter(p => p.account === cur && isRedditDraft(p) && p.status === "draft").slice().reverse();
  const done = (S.posts || []).filter(p => p.account === cur && isRedditDraft(p) && p.status === "handled").slice().reverse();
  const lists = { items: [items, redditItemCard], drafts: [drafts, redditDraftCard], done: [done, redditDraftCard] };
  const tabs = [["items", "Fils à traiter", items.length], ["drafts", "Brouillons", drafts.length], ["done", "Publiées", done.length]];
  const a = acct(cur), stats = (RDT?.accounts || []).find(x => x.account === cur)?.stats;
  v.innerHTML = `<div class="head"><div><h1>Reddit</h1><p>Les fils de vos subs arrivent dans la veille, lus via l'archive publique Arctic Shift : le studio n'appelle jamais Reddit et ne publie rien. L'IA rédige un brouillon ; vous le copiez, le publiez vous-même sur Reddit, puis vous cliquez « Marquer publié ».</p></div></div>
    <div class="card"><div class="row row-end" data-create="thread">${field("rd-acc", "Compte", `<select id="rd-acc" class="w-auto">${accs.map(x => `<option value="${esc(x.name)}" ${x.name === cur ? "selected" : ""}>${esc(x.displayName || x.name)}</option>`).join("")}</select>`)}
      ${field("rd-url", "Lien du fil Reddit", `<input id="rd-url" placeholder="Secours si le relevé l'a raté">`, "fx-1")}<button class="btn primary sm" data-act="reddit-add-url">${I.spark} Ajouter et rédiger</button></div>
      <p class="hint mb-0">Le lien n'est jamais ouvert par le studio : le fil est lu dans Arctic Shift par son identifiant.
        ${stats ? ` Réponses publiées : ${stats.published} · mentions de KinFlux : ${stats.mentions} · ${a?.sources?.reddit?.warmup === false ? (stats.mentionOk ? "une mention est permise" : `prochaine mention possible dans ${stats.nextMentionIn} réponse(s)`) : "réchauffement actif : aucune mention"}.` : ""}
        <span data-src-status="${esc(cur || "")}"></span></p></div>
    ${segGroup("Filtrer Reddit", tabs.map(([k, l, n]) => [`${l} (${n})`, k === f, `data-act="reddit-tab" data-f="${k}"`]), "rdf", "my-seg")}
    ${lists[f][0].length ? `<div class="${f === "items" ? "items-grid" : ""}">${lists[f][0].slice(0, 120).map(lists[f][1]).join("")}</div>` : empty(I.radar, "Rien ici", f === "items" ? "Réglez vos subs ci-dessous puis lancez « Relever maintenant », ou ajoutez un fil par son lien." : f === "drafts" ? "Rédigez une réponse depuis un fil." : "Les réponses que vous avez marquées publiées apparaissent ici.")}
    ${a ? `<h2>Réglages Reddit</h2>${sourcesBox(a)}` : ""}`;
  const sel = $("#rd-acc", v);
  if (sel) sel.onchange = e => { store.set("rdAcc", e.target.value); render(); }; // tout l'écran suit : listes, réglages, compteur
  bindDraftEditors(v);
  setTimeout(loadSources, 0);
  if (!RDT) api("/api/reddit").then(r => { RDT = r; if (route() === "reddit" && !dirty && !typing() && !busy) render() }).catch(() => {});
}

Object.assign(actions, {
  "reddit-tab"(b) { store.set("rdf", b.dataset.f); render() },
  async "reddit-draft"(b) {
    await run(b, () => api("/api/reddit/draft", { account: b.dataset.acc, item: b.dataset.id }), "Brouillon ajouté : relisez-le, copiez-le, publiez-le vous-même", { wait: "Écriture…" });
    store.set("rdf", "drafts"); render();
  },
  async "reddit-add-url"(b) {
    const el = $("#rd-url"), url = el.value.trim();
    if (!url) return setFieldError(el, "Collez d'abord le lien du fil");
    await create(b, "/api/reddit/add-url", { account: $("#rd-acc").value, url, draft: true }, r => {
      store.set("rdf", r.draftError ? "items" : "drafts"); // onglet montré par le rendu qui suit
      if (r.draftError) return { err: true, msg: "Fil ajouté, mais pas de brouillon : " + r.draftError };
      return r.existing ? "Fil déjà présent : son brouillon est affiché" : "Fil ajouté et brouillon prêt";
    }, { wait: "Lecture et écriture…" });
  },
  async "reddit-published"(b) {
    const id = b.dataset.id, url = ($(`[data-rurl="${id}"]`)?.value || "").trim();
    await run(b, () => pushThen(id, "reddit-published", { url }), "Marqué publié", { wait: "…" });
    RDT = null; render();
  },
  async "reddit-reject"(b) { await run(b, () => api(`/api/posts/${b.dataset.id}/reject`, { reason: "" }), "Brouillon rejeté") },
});
// ---- reddit:end

// ------------------------------------------------------------------ commentaires (campagnes de réponses)
// ------------------------------------------------------------------ LinkedIn : réponses et commentaires (brouillons seulement)
function vReplies(v) {
  const lis = (S.accounts || []).filter(a => a.platform === "linkedin");
  if (!lis.length) return v.innerHTML = `<div class="head"><div><h1>Réponses</h1></div></div>${empty(I.reply, "Aucun compte LinkedIn", "Ajoutez un compte LinkedIn dans les réglages.")}`;
  const cur = lis.some(a => a.name === ctxName()) ? ctxName() : store.get("liReplyAcc", lis[0].name), f = store.get("rf", "todo"), mode = store.get("rmode", "reply");
  const all = S.posts.filter(p => inCtx(p.account) && isHand(p) && p.kind !== "reddit_reply").slice().reverse();
  const lists = { todo: all.filter(p => p.status === "draft"), done: all.filter(p => p.status === "handled"), out: all.filter(p => p.status === "rejected") };
  v.innerHTML = `<div class="head"><div><h1>Réponses LinkedIn</h1><p>Collez un commentaire reçu ou le post d'un autre : l'IA rédige un brouillon dans votre voix. Rien n'est lu ni envoyé sur LinkedIn : vous copiez le texte et le postez vous-même.</p></div></div>
    <div class="card" data-create="hand">
      <div class="row row-end">${field("rp-acc", "Compte", `<select id="rp-acc" class="w-auto">${lis.map(a => `<option value="${esc(a.name)}" ${a.name === cur ? "selected" : ""}>${esc(a.displayName || a.name)} · ${esc(a.line || "")}</option>`).join("")}</select>`)}
        ${segGroup("Type de réponse", [["reply", "Répondre à un commentaire"], ["comment", "Commenter le post d'un autre"]].map(([k, l]) => [l, k === mode, `data-m="${k}"`]), "rp-mode")}</div>
      <label class="l" for="rp-target">${mode === "comment" ? "Post à commenter" : "Commentaire reçu"}</label>
      <textarea id="rp-target" rows="5" placeholder="${mode === "comment" ? "Collez ici le texte du post à commenter" : "Collez ici le commentaire auquel répondre"}"></textarea>
      <label class="l" for="rp-url">Lien (facultatif)</label>
      <input id="rp-url" placeholder="Gardé tel quel, jamais ouvert par l'outil">
      <div class="row mt-10"><span class="spacer"></span><button class="btn primary" data-act="li-reply-draft">${I.spark} Rédiger le brouillon</button></div>
    </div>
    ${segGroup("Filtrer les réponses", [["todo", "À traiter"], ["done", "Traités"], ["out", "Rejetés"]].map(([k, l]) => [`${l} (${lists[k].length})`, k === f, `data-f="${k}"`]), "rf", "my-seg")}
    ${lists[f].length ? lists[f].map(p => tweetCard(p, f === "todo" ? "hand" : "view")).join("") : empty(I.reply, f === "todo" ? "Aucun brouillon à traiter" : "Rien ici pour l'instant", f === "todo" ? "Collez un commentaire ou un post ci-dessus." : "")}`;
  $("#rp-acc", v).onchange = e => store.set("liReplyAcc", e.target.value);
  $$("#rp-mode button", v).forEach(b => b.onclick = () => { if (b.getAttribute("aria-disabled") === "true") return; store.set("rmode", b.dataset.m); render() });
  $$("#rf button", v).forEach(b => b.onclick = () => { store.set("rf", b.dataset.f); render() });
  bindDraftEditors(v);
}

function vInbox(v) {
  const f = store.get("ibf", "todo"), all = (S.inbox || []).filter(e => inCtx(e.account));
  const lists = { todo: all.filter(e => e.status === "todo"), answered: all.filter(e => e.status === "answered"), ignored: all.filter(e => e.status === "ignored") };
  const post = id => (S.posts || []).find(p => p.id === id);
  const accs = (S.inboxState || []).filter(a => inCtx(a.account));
  const card = e => { const dr = e.draftPostId && post(e.draftPostId);
    return `<div class="card"><div class="row"><b>@${esc(e.author)}</b>${e.followers ? `<span class="small muted">${nf(e.followers)} abonnés</span>` : ""}<span class="small muted">${e.createdAt ? esc(fmtDate(e.createdAt)) : rel(e.fetchedAt)}</span><span class="spacer"></span><span class="small muted">@${esc(handleOf(e.account))}</span></div>
      <div class="tw-text my-8">${esc(e.text)}</div>
      <details class="small muted"><summary>Votre post d'origine</summary><p class="mt-6">${esc(e.postText)}</p></details>
      ${dr ? `<p class="small mt-8">${dr.status === "draft" ? "Brouillon prêt, à valider dans « À valider »" : `Réponse : ${esc(dr.status)}`}.</p>` : ""}
      <div class="row mt-8">
        ${e.status === "todo" ? `<button class="btn sm primary" data-act="inbox-draft" data-id="${esc(e.id)}">${I.spark} ${dr ? "Voir le brouillon" : "Suggérer une réponse"}</button><button class="btn sm" data-act="inbox-status" data-id="${esc(e.id)}" data-status="answered">Répondu</button><button class="btn sm" data-act="inbox-status" data-id="${esc(e.id)}" data-status="ignored">Ignorer</button>`
          : `<button class="btn sm" data-act="inbox-status" data-id="${esc(e.id)}" data-status="todo">Remettre à traiter</button>`}
        <a class="small" href="https://x.com/${esc(e.author)}/status/${esc(e.replyId)}" target="_blank" rel="noopener">Voir sur X</a></div></div>`; };
  v.innerHTML = `<div class="head"><div><h1>Réponses reçues</h1><p>Les personnes qui réagissent déjà à vos posts. Rien n'est envoyé sans votre validation : « Suggérer une réponse » crée un brouillon à valider.</p></div></div>
    ${segGroup("Filtrer les réponses reçues", [["todo", "À traiter"], ["answered", "Répondu"], ["ignored", "Ignoré"]].map(([k, l]) => [`${l} (${lists[k].length})`, k === f, `data-f="${k}"`]), "ibf", "mb-12")}
    ${lists[f].length ? lists[f].map(card).join("") : empty(I.inbox, f === "todo" ? "Aucune réponse à traiter" : "Rien ici pour l'instant", f === "todo" ? "Activez la boîte pour un compte ci-dessous : les réponses à vos posts publiés arrivent à chaque passage." : "")}
    <h2>Récupération</h2>${accs.map(a => `<div class="card"><div class="row"><b>@${esc(handleOf(a.account))}</b><span class="pill ${a.enabled ? "ok" : ""}">${a.enabled ? "Activée" : "Désactivée"}</span><span class="muted small">${a.readToday}/${a.dailyCap} lectures aujourd'hui${a.lastAt ? ` · dernier passage ${rel(a.lastAt)}` : ""}</span><span class="spacer"></span>${a.enabled ? `<button class="btn sm" data-act="inbox-sync" data-name="${esc(a.account)}">Actualiser</button>` : ""}</div>
      <div class="row mt-8"><label><input type="checkbox" data-keep id="ib-on-${esc(a.account)}" ${a.enabled ? "checked" : ""}> Activer</label>
        <label class="small">Toutes les <input data-keep id="ib-every-${esc(a.account)}" type="number" min="15" value="${a.everyMinutes}" class="w-70"> min</label>
        <label class="small">Plafond <input data-keep id="ib-cap-${esc(a.account)}" type="number" min="10" max="1000" value="${a.dailyCap}" class="w-80"> lectures/jour</label>
        <label class="small">Posts des <input data-keep id="ib-win-${esc(a.account)}" type="number" min="1" max="30" value="${a.windowDays}" class="w-60"> derniers jours</label>
        <button class="btn sm" data-act="inbox-settings" data-name="${esc(a.account)}">Enregistrer</button></div>
      <p class="hint">Avec l'API officielle de X, chaque réponse lue est facturée (0,005 $ au tarif affiché par X) : le plafond borne la dépense (${a.dailyCap} lectures ≈ ${(a.dailyCap * 0.005).toFixed(2)} $ au plus par jour). L'API officielle ne remonte que les réponses des 7 derniers jours (recherche récente). Avec AgentX, aucune facturation par appel.</p></div>`).join("")}`;
  $$("#ibf button", v).forEach(b => b.onclick = () => { store.set("ibf", b.dataset.f); render() });
}

function vComments(v) {
  const camps = (S.campaigns || []).filter(c => inCtx(c.account)), stats = S.campaignStats || {}, f = store.get("cf", "todo");
  const replies = S.posts.filter(p => inCtx(p.account) && p.campaignId).slice().reverse();
  const lists = {
    todo: replies.filter(p => p.status === "draft" || p.status === "failed"),
    sent: replies.filter(p => ["published", "scheduled", "validated", "publishing"].includes(p.status)),
    out: replies.filter(p => p.status === "rejected"),
  };
  const dismissed = (S.candidates || []).filter(c => c.status === "dismissed" && inCtx(S.campaigns?.find(x => x.id === c.campaignId)?.account ?? ctxName()));
  const campName = id => camps.find(c => c.id === id)?.name || "campagne supprimée";
  const body = f === "out"
    ? (lists.out.length || dismissed.length ? `${lists.out.map(p => tweetCard(p, "view")).join("")}
        ${dismissed.length ? `<h3 class="mt-18">Écartés par l'IA</h3>${dismissed.slice(0, 60).map(c => { const url = safeURL(c.url); return `<div class="card cand"><div class="row"><b>@${esc(c.author)}</b>${c.followers ? `<span class="small muted">${nf(c.followers)} abonnés</span>` : ""}<span class="spacer"></span><span class="pill">${esc(campName(c.campaignId))}</span>${c.score ? `<span class="pill">${c.score}/5</span>` : ""}</div>
          <div class="tw-text small">${esc(c.text)}</div>${c.reason ? `<div class="hint">${esc(c.reason)}</div>` : ""}${url ? `<a class="small" href="${esc(url)}" target="_blank" rel="noopener">Voir sur X</a>` : ""}</div>`; }).join("")}` : ""}`
      : empty(I.x, "Rien d'écarté", "Les posts écartés par l'IA et les réponses rejetées apparaîtront ici."))
    : lists[f].length ? lists[f].map(p => tweetCard(p, f === "todo" ? "edit" : p.status === "published" ? "view" : "planned")).join("")
      : f === "todo" ? empty(I.reply, "Aucune réponse à valider", camps.length ? "Les campagnes actives cherchent des posts dans leur fenêtre horaire, au plus une fois par heure." : "Créez une campagne ci-dessous pour trouver des posts qui expriment une douleur que vous savez résoudre.")
        : empty(I.send, "Rien d'envoyé", "Les réponses validées et envoyées apparaîtront ici.");
  v.innerHTML = `<div class="head"><div><h1>Commentaires</h1><p>Des réponses utiles aux posts qui expriment une douleur que vous savez résoudre. Rien ne part sans votre validation.</p></div>
    <div class="row"><label class="small muted" for="who">Validé par</label><input id="who" class="w-150" value="${esc(who())}" placeholder="Votre nom" autocomplete="name"></div></div>
    ${camps.length ? `<div class="camp-sum">${camps.map(c => { const st = stats[c.id] || {}; return `<div class="card"><div class="row"><b>${esc(c.name)}</b><span class="pill ${c.active ? "ok" : ""}">${c.active ? "Active" : "En pause"}</span></div>
      <div class="small muted">@${esc(handleOf(c.account))} · ${st.sentToday || 0} / ${c.repliesPerDay} envoyée(s) aujourd'hui · ${st.toValidate || 0} à valider</div>
      <div class="small faint">${c.lastRunAt ? `Dernier passage ${rel(c.lastRunAt)} · ${c.searchesDone || 0} / ${c.searchesPerDay} recherche(s) aujourd'hui` : "Pas encore lancée"}${c.lastRunError ? ` · <span class="txt-bad">${esc(c.lastRunError)}</span>` : ""}</div>
      <div class="row mt-8"><button class="btn sm" data-act="camp-run" data-id="${esc(c.id)}">${I.radar} Chercher maintenant</button></div></div>` }).join("")}</div>` : ""}
    ${segGroup("Filtrer les commentaires", [["todo", "À valider", lists.todo.length], ["sent", "Envoyés", lists.sent.length], ["out", "Écartés", lists.out.length + dismissed.length]].map(([k, l, n]) => [`${l} (${n})`, k === f, `data-f="${k}"`]), "cf", "my-seg")}
    ${body}
    <h2>Campagnes</h2>
    ${camps.map(c => campaignForm(c)).join("")}
    <div class="card"><div class="row between"><div><h3>Nouvelle campagne</h3><p class="small muted m-0">Un compte, des douleurs à repérer, une solution vérifiée pour chacune.</p></div><button class="btn" data-act="camp-new" aria-expanded="false" aria-controls="camp-new">Créer</button></div><div id="camp-new" class="hidden"></div></div>
    <h2>Consigne des commentaires</h2>
    <div class="card"><p class="small muted mt-0">Envoyée à l'IA avec chaque lot de posts trouvés : quels posts méritent une réponse et comment l'écrire. Vide : la consigne par défaut, affichée en grisé.</p>
      <textarea aria-label="Consigne des commentaires" id="cprompt" rows="7" placeholder="${esc(S.commentsDefault || "")}">${esc(S.settings.commentsPrompt || "")}</textarea>
      <div class="row mt-12"><span class="spacer"></span><button class="btn primary" data-act="cprompt-save">Enregistrer</button></div></div>`;
  $("#who", v).oninput = e => store.set("who", e.target.value.trim());
  $$("#cf button", v).forEach(b => b.onclick = () => { store.set("cf", b.dataset.f); render() });
  bindDraftEditors(v);
}

function painRow(p = {}) {
  const lines = a => esc((a || []).join("\n"));
  return `<div class="pain" data-pain="${esc(p.id || "")}">
    <div class="row"><b class="small">Douleur</b><span class="spacer"></span><label class="toggle small"><input type="checkbox" data-pf="active" ${p.active ? "checked" : ""}><span class="sw"></span>Active</label><button class="btn ghost sm" data-act="pain-del" aria-label="Retirer cette douleur">${I.x}</button></div>
    <label class="l">Description de la douleur</label><textarea data-pf="text" rows="2" placeholder="Avec les mots du lecteur : « je ne sais jamais ce que mon agent a modifié »">${esc(p.text || "")}</textarea>
    <div class="grid2"><div><label class="l">Recherches</label><textarea data-pf="searches" rows="3" placeholder="Une recherche X par ligne : agent IA logs lang:fr -is:retweet">${lines(p.searches)}</textarea></div>
      <div><label class="l">Solution (obligatoire si active)</label><textarea data-pf="solution" rows="3" placeholder="L'issue concrète que donne la réponse">${esc(p.solution || "")}</textarea></div>
      <div><label class="l">Correspond (exemples)</label><textarea data-pf="matches" rows="3" placeholder="Un exemple par ligne">${lines(p.matches)}</textarea></div>
      <div><label class="l">Ne correspond pas (exemples)</label><textarea data-pf="nonMatches" rows="3" placeholder="Un exemple par ligne">${lines(p.nonMatches)}</textarea></div>
      <div><label class="l">Vérifiée sur (obligatoire si active)</label><input data-pf="verifiedOn" value="${esc(p.verifiedOn || "")}" placeholder="Où la solution a été vérifiée"></div>
      <div><label class="l">Preuve (facultatif)</label><input data-pf="proof" value="${esc(p.proof || "")}" placeholder="Lien, capture, chiffre"></div></div></div>`;
}

function campaignForm(c) {
  c = c || { repliesPerDay: 10, gapMinutes: 15, authorCooldown: 7, searchesPerDay: 12, hours: "08-22", pains: [] };
  const num = (k, label, hint) => `<div><label class="l">${label}</label><input data-cf="${k}" type="number" min="0" value="${c[k] ?? ""}">${hint ? `<div class="hint">${hint}</div>` : ""}</div>`;
  const inner = `<div class="grid"><div><label class="l">Nom</label><input data-cf="name" value="${esc(c.name || "")}" placeholder="Ex. : Agents sans journal"></div>
      <div><label class="l">Compte</label><select data-cf="account">${S.accounts.map(a => `<option value="${esc(a.name)}" ${a.name === c.account ? "selected" : ""}>@${esc(a.handle || a.name)}</option>`).join("")}</select></div>
      ${num("repliesPerDay", "Réponses par jour")}${num("gapMinutes", "Minutes entre deux réponses")}${num("authorCooldown", "Jours avant de répondre au même auteur")}
      ${num("searchesPerDay", "Budget : recherches X par jour", "Chaque recherche peut être facturée par X (API officielle).")}
      <div><label class="l">Fenêtre horaire</label><input data-cf="hours" value="${esc(c.hours || "")}" placeholder="08-22"></div>
      ${num("maxFollowers", "Plafond d'abonnés de l'auteur", "Vide ou 0 : pas de plafond.")}</div>
    <label class="l">Notes</label><textarea data-cf="notes" rows="2" placeholder="Contexte pour l'IA : produit, public, ce qu'il faut éviter">${esc(c.notes || "")}</textarea>
    <h3 class="mt-18">Douleurs</h3><div class="pains">${(c.pains || []).map(painRow).join("")}</div>
    <div class="row mt-10"><button class="btn sm" data-act="pain-add">Ajouter une douleur</button></div>
    <div class="row mt-16"><label class="toggle"><input type="checkbox" data-cf="active" ${c.active ? "checked" : ""}><span class="sw"></span>Campagne active</label><span class="spacer"></span>
      ${c.id ? `<button class="btn ghost danger sm" data-act="camp-del" data-id="${esc(c.id)}">Supprimer</button>` : ""}<button class="btn primary" data-act="camp-save" data-id="${esc(c.id || "")}">Enregistrer</button></div>`;
  return c.id ? `<div class="card camp" data-camp="${esc(c.id)}"><details class="tune"><summary>${esc(c.name)} <span class="small muted">· @${esc(handleOf(c.account))} · ${(c.pains || []).filter(p => p.active).length} douleur(s) active(s)</span></summary>${inner}</details></div>`
    : `<div class="camp" data-camp="" data-create="campaign">${inner}</div>`;
}

function newCampaign(b) {
  const box = $("#camp-new");
  box.innerHTML = toggleDisclosure(b) ? campaignForm(null) : "";
  formDrawn(box);
}

function readCampaign(box) {
  const f = k => box.querySelector(`[data-cf="${k}"]`);
  const lines = el => el.value.split("\n").map(x => x.trim()).filter(Boolean);
  const c = { name: f("name").value.trim(), account: f("account").value, active: f("active").checked, hours: f("hours").value.trim(), notes: f("notes").value.trim() };
  for (const k of ["repliesPerDay", "gapMinutes", "authorCooldown", "searchesPerDay", "maxFollowers"]) c[k] = +f(k).value || 0;
  c.pains = $$(".pain", box).map(r => {
    const g = k => r.querySelector(`[data-pf="${k}"]`);
    return { id: r.dataset.pain, text: g("text").value.trim(), active: g("active").checked, searches: lines(g("searches")), matches: lines(g("matches")),
      nonMatches: lines(g("nonMatches")), solution: g("solution").value.trim(), verifiedOn: g("verifiedOn").value.trim(), proof: g("proof").value.trim() };
  }).filter(p => p.text || p.solution || p.searches.length);
  return c;
}

Object.assign(actions, {
  async "camp-run"(b) { await run(b, () => api(`/api/campaigns/${b.dataset.id}/run`, {}), campMsg, { wait: "Recherche…" }) },
  async "camp-new"(b) { newCampaign(b); dirty = true },
  async "camp-save"(b) {
    const box = b.closest("[data-camp]"), c = readCampaign(box);
    if (!b.dataset.id) return create(b, "/api/campaigns", c, "Campagne enregistrée");
    c.id = b.dataset.id;
    await run(b, () => api("/api/campaigns", c), "Campagne enregistrée", { form: $$(FORM_FIELDS, box) });
  },
  async "camp-del"(b) { if (confirm("Supprimer cette campagne ? Ses réponses déjà rédigées restent dans l'onglet.")) await run(b, () => api(`/api/campaigns/${b.dataset.id}/remove`, {}), "Campagne supprimée") },
  async "pain-add"(b) { b.closest("[data-camp]").querySelector(".pains").insertAdjacentHTML("beforeend", painRow({ active: true })); dirty = true },
  async "pain-del"(b) {
    dirty = true;
    const camp = b.closest("[data-camp]");
    removeRowFocus(b.closest(".pain"), '[data-act="pain-del"]', camp?.querySelector('[data-act="pain-add"]'));
  },
  async "cprompt-save"(b) { await run(b, () => api("/api/settings", { commentsPrompt: $("#cprompt").value.trim() }), "Consigne enregistrée", { form: $$("#cprompt") }) },
});

// ------------------------------------------------------------------ rafraîchissement
const typing = () => !!document.activeElement && /TEXTAREA|INPUT|SELECT/.test(document.activeElement.tagName);
const PAUSE_NOTE = "Mise à jour en pause : saisie en cours ou non enregistrée.";
const AID_NOTE = "Mise à jour en pause : le résultat d'une aide LinkedIn est affiché.";
// Raison de retenir la relève, ou "". Un rendu viderait aussi [data-li-out], rempli après coup par une aide
// (Accroches, Humanizer, Audit, anti-tics) : il reste jusqu'à ce que la proposition soit appliquée ou l'écran quitté.
const holdNote = () => typing() || dirty ? PAUSE_NOTE : $$("[data-li-out]").some(x => x.innerHTML) ? AID_NOTE : "";
let polling = false; // une seule relève à la fois
// Un brouillon non enregistré ne retient pas la relève : son texte et sa version de base restent dans `edits`.
async function poll() {
  if (polling || !S || busy || document.hidden || $(".overlay") || pollPaused()) return;
  // serveur muet : la relève interroge quand même, pour voir son retour ; S reste protégé au retour
  const hold = holdNote();
  if (hold && !offline) return syncNote(hold);
  polling = true;
  const seen = writes;
  try {
    let next;
    try {
      // sans échéance, une requête restée sans réponse arrêterait toutes les relèves suivantes
      next = await api("/api/state", undefined, { signal: globalThis.AbortSignal?.timeout(20000) });
    } catch (e) {
      // un seul échec peut être un aléa : la mention vient au deuxième. Une session expirée n'en est pas un.
      if (!pollPaused() && e.message !== "session expirée" && ++pollFailures >= 2) { offline = true; syncNote(OFFLINE_NOTE) }
      return;
    }
    // tout est revérifié au retour, avant de toucher à S : une action, une saisie ou une pause a pu commencer entre-temps
    if (writes !== seen || writing || busy || $(".overlay") || pollPaused()) return;
    const late = holdNote();
    if (late) return syncNote(late);
    S = next; syncNote(""); render();
  } catch {} finally { polling = false }
}
setInterval(poll, 25000);

boot();
