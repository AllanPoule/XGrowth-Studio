"use strict";
// Petit DOM pour les tests de web/*.test.js, sans dépendance : analyse le HTML que web/app.js écrit,
// exécute ses vrais écouteurs (propagation, preventDefault) et suit le focus comme un navigateur
// (un élément retiré ou désactivé ne garde pas le focus). Ne calcule aucune mise en page.
const fs = require("node:fs"), path = require("node:path"), vm = require("node:vm");

const VOID = new Set(["input", "br", "img", "hr", "meta", "link"]);
const ENT = { amp: "&", lt: "<", gt: ">", quot: '"', "#39": "'", nbsp: "\u00a0" };
const decode = s => s.replace(/&(amp|lt|gt|quot|#39|nbsp);/g, (_, k) => ENT[k]);
const encode = s => String(s).replace(/[&<>"]/g, c => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;" }[c]));
const camel = s => s.replace(/-([a-z])/g, (_, c) => c.toUpperCase());
const kebab = s => s.replace(/[A-Z]/g, c => "-" + c.toLowerCase());

// ---- sélecteurs : listes, descendant, enfant, :scope, :not(), :last-child, #id, .classe, [attr], [attr=valeur]
function splitTop(s, sepRe) {
  const out = []; let depth = 0, q = "", cur = "";
  for (let i = 0; i < s.length; i++) {
    const c = s[i];
    if (c === "\\") { cur += c + s[++i]; continue }
    if (q) { if (c === q) q = "" } else if (c === '"' || c === "'") q = c;
    else if (c === "(" || c === "[") depth++; else if (c === ")" || c === "]") depth--;
    if (!q && !depth && sepRe.test(c)) { out.push(cur); cur = "" } else cur += c;
  }
  out.push(cur);
  return out.map(x => x.trim()).filter(Boolean);
}
const unescape = s => s.replace(/\\(.)/g, "$1");
function matchCompound(el, sel, scope) {
  let s = sel;
  while (s) {
    let m;
    if ((m = /^\*/.exec(s))) { /* tout */ }
    else if ((m = /^[a-zA-Z][\w-]*/.exec(s))) { if (el.tagName !== m[0].toUpperCase()) return false }
    else if ((m = /^#((?:\\.|[\w-])+)/.exec(s))) { if (el.id !== unescape(m[1])) return false }
    else if ((m = /^\.([\w-]+)/.exec(s))) { if (!el.classList.contains(m[1])) return false }
    else if ((m = /^\[([\w-]+)(?:=(?:"((?:\\.|[^"\\])*)"|'((?:\\.|[^'\\])*)'|([^\]]+)))?\]/.exec(s))) {
      const v = m[2] ?? m[3] ?? m[4];
      if (!el.hasAttribute(m[1]) || (v !== undefined && el.getAttribute(m[1]) !== unescape(v))) return false;
    }
    else if ((m = /^:scope/.exec(s))) { if (el !== scope) return false }
    else if ((m = /^:last-child/.exec(s))) { if (el.nextElementSibling) return false }
    else if (s.startsWith(":not(")) {
      let d = 0, i = 4;
      for (; i < s.length; i++) { if (s[i] === "(") d++; else if (s[i] === ")" && !--d) break }
      if (matches(el, s.slice(5, i), scope)) return false;
      s = s.slice(i + 1); continue;
    }
    else throw new Error("sélecteur non géré par minidom : " + sel);
    s = s.slice(m[0].length);
  }
  return true;
}
function matchComplex(el, parts, scope) {
  if (!matchCompound(el, parts[parts.length - 1], scope)) return false;
  let rest = parts.slice(0, -1);
  if (!rest.length) return true;
  const child = rest[rest.length - 1] === ">";
  if (child) rest = rest.slice(0, -1);
  for (let p = el.parentElement; p; p = p.parentElement) { if (matchComplex(p, rest, scope)) return true; if (child) return false }
  return false;
}
function matches(el, sel, scope = null) { return splitTop(sel, /,/).some(x => matchComplex(el, splitTop(x.replace(/\s*>\s*/g, " > "), /\s/), scope)) }

// ---- éléments
class El {
  constructor(doc, tag) { this._doc = doc; this.tagName = tag.toUpperCase(); this._attrs = new Map(); this.childNodes = []; this.parentElement = null; this._ls = {}; this.style = {} }
  get id() { return this.getAttribute("id") || "" }
  set id(v) { this.setAttribute("id", v) }
  get className() { return this.getAttribute("class") || "" }
  set className(v) { this.setAttribute("class", v) }
  get classList() {
    const get = () => this.className.split(/\s+/).filter(Boolean), set = a => { this.className = a.join(" ") };
    const has = c => get().includes(c), add = c => { if (!has(c)) set([...get(), c]) }, remove = c => set(get().filter(x => x !== c));
    return { contains: has, add, remove, toggle: (c, on = !has(c)) => { on ? add(c) : remove(c); return on } };
  }
  get dataset() {
    return new Proxy({}, {
      get: (_, k) => typeof k === "string" ? this.getAttribute("data-" + kebab(k)) ?? undefined : undefined,
      set: (_, k, v) => { this.setAttribute("data-" + kebab(k), v); return true },
      has: (_, k) => this.hasAttribute("data-" + kebab(k)),
      ownKeys: () => [...this._attrs.keys()].filter(k => k.startsWith("data-")).map(k => camel(k.slice(5))),
      getOwnPropertyDescriptor: () => ({ enumerable: true, configurable: true }),
    });
  }
  hasAttribute(k) { return this._attrs.has(k) }
  getAttribute(k) { return this._attrs.has(k) ? this._attrs.get(k) : null }
  setAttribute(k, v) { this._attrs.set(k, String(v)) }
  removeAttribute(k) { this._attrs.delete(k) }
  get disabled() { return this.hasAttribute("disabled") }
  set disabled(v) { v ? this.setAttribute("disabled", "") : this.removeAttribute("disabled"); if (v && this._doc.activeElement === this) this._doc._active = null }
  get hidden() { return this.hasAttribute("hidden") }
  set hidden(v) { v ? this.setAttribute("hidden", "") : this.removeAttribute("hidden") }
  get tabIndex() { return Number(this.getAttribute("tabindex") ?? (/^(A|BUTTON|INPUT|SELECT|TEXTAREA)$/.test(this.tagName) ? 0 : -1)) }
  set tabIndex(v) { this.setAttribute("tabindex", v) }
  get type() { return this.getAttribute("type") || (this.tagName === "INPUT" ? "text" : "") }
  get name() { return this.getAttribute("name") || "" }
  get checked() { return this._checked ?? this.hasAttribute("checked") }
  set checked(v) { this._checked = !!v }
  get _options() { return this.querySelectorAll("option").map(o => ({ value: o.getAttribute("value") ?? o.textContent, selected: o.hasAttribute("selected") })) }
  get value() {
    if (this.tagName === "SELECT") return this._value ?? (this._options.find(o => o.selected) || this._options[0])?.value ?? "";
    return this._value ?? (this.tagName === "TEXTAREA" ? this.textContent : this.getAttribute("value") || "");
  }
  // une liste refuse une valeur absente de ses choix, comme un navigateur
  set value(v) { this._value = this.tagName !== "SELECT" || this._options.some(o => o.value === String(v)) ? String(v) : ""; this._range = null }
  // curseur : à la fin du texte par défaut ; aucun pour un nombre, une date ou une heure, comme dans un navigateur
  get _caret() { return this.tagName === "TEXTAREA" || (this.tagName === "INPUT" && /^(text|password|)$/.test(this.getAttribute("type") || "")) }
  get selectionStart() { return this._caret ? this._range?.[0] ?? this.value.length : null }
  get selectionEnd() { return this._caret ? this._range?.[1] ?? this.value.length : null }
  get selectionDirection() { return this._caret ? this._range?.[2] ?? "none" : null }
  setSelectionRange(a, b, dir = "none") {
    if (!this._caret) throw new Error("InvalidStateError : ce champ n'a pas de sélection");
    const n = this.value.length;
    this._range = [Math.min(a, n), Math.min(b, n), dir];
  }
  get children() { return this.childNodes.filter(n => n instanceof El) }
  get isConnected() { return this._doc.documentElement.contains(this) }
  get nextElementSibling() { const s = this.parentElement?.children || []; return s[s.indexOf(this) + 1] || null }
  get previousElementSibling() { const s = this.parentElement?.children || []; return s[s.indexOf(this) - 1] || null }
  get textContent() { return this.childNodes.map(n => n instanceof El ? n.textContent : n).join("") }
  set textContent(v) { this._replace([String(v)]) }
  get innerHTML() { return this.childNodes.map(n => n instanceof El ? n.outerHTML : encode(n)).join("") }
  set innerHTML(html) { this._replace(parse(this._doc, html)) }
  set outerHTML(html) {
    const p = this.parentElement, nodes = parse(this._doc, html);
    for (const n of nodes) if (n instanceof El) n.parentElement = p;
    if (this.contains(this._doc.activeElement)) this._doc._active = null;
    p.childNodes.splice(p.childNodes.indexOf(this), 1, ...nodes);
    this.parentElement = null;
  }
  get outerHTML() {
    const t = this.tagName.toLowerCase(), a = [...this._attrs].map(([k, v]) => v === "" ? " " + k : ` ${k}="${encode(v)}"`).join("");
    return VOID.has(t) ? `<${t}${a}>` : `<${t}${a}>${this.innerHTML}</${t}>`;
  }
  _replace(nodes) { for (const c of this.children) c.remove(); this.childNodes = []; this.append(...nodes) }
  append(...nodes) { for (const n of nodes) { if (n instanceof El) { n.remove(); n.parentElement = this } this.childNodes.push(n) } }
  insertAdjacentHTML(pos, html) {
    const nodes = parse(this._doc, html);
    for (const n of nodes) if (n instanceof El) n.parentElement = this;
    if (pos === "beforeend") this.childNodes.push(...nodes);
    else if (pos === "afterbegin") this.childNodes.unshift(...nodes);
    else throw new Error("position non gérée par minidom : " + pos);
  }
  insertAdjacentElement(pos, el) {
    if (pos !== "afterend") throw new Error("position non gérée par minidom : " + pos);
    el.remove();
    const p = this.parentElement;
    p.childNodes.splice(p.childNodes.indexOf(this) + 1, 0, el);
    el.parentElement = p;
  }
  remove() {
    if (!this.parentElement) return;
    if (this.contains(this._doc.activeElement)) this._doc._active = null;
    this.parentElement.childNodes = this.parentElement.childNodes.filter(n => n !== this);
    this.parentElement = null;
  }
  contains(el) { for (let e = el; e; e = e.parentElement) if (e === this) return true; return false }
  matches(sel) { return matches(this, sel) }
  closest(sel) { for (let e = this; e; e = e.parentElement) if (matches(e, sel)) return e; return null }
  querySelectorAll(sel) {
    const out = [], walk = e => { for (const c of e.children) { if (matches(c, sel, this)) out.push(c); walk(c) } };
    walk(this); return out;
  }
  querySelector(sel) { return this.querySelectorAll(sel)[0] || null }
  addEventListener(t, f) { (this._ls[t] ||= []).push(f) }
  removeEventListener(t, f) { this._ls[t] = (this._ls[t] || []).filter(x => x !== f) }
  // comme un navigateur : sans effet sur un élément détaché, désactivé ou non focalisable. Le CSS n'est pas lu :
  // un test qui a besoin des champs cachés pose document.concealed = el => …
  focus() {
    const natif = /^(BUTTON|INPUT|SELECT|TEXTAREA|SUMMARY)$/.test(this.tagName) || (this.tagName === "A" && this.hasAttribute("href"));
    if (!this.isConnected || this.disabled || !(natif || this.hasAttribute("tabindex")) || this._doc.concealed?.(this)) return;
    const prev = this._doc.activeElement;
    if (prev === this) return;
    this._doc._active = this;
    this._doc.dispatch(prev, "focusout", { relatedTarget: this });
    this._doc.dispatch(this, "focusin", { relatedTarget: prev });
  }
}

// pas de mise en page : un test qui a besoin de tailles pose document.layout = el => ({ scrollWidth, clientWidth, … })
El.prototype.getBoundingClientRect = function () { return { top: this._doc.layout?.(this)?.top ?? 0 } };
for (const k of ["scrollWidth", "scrollHeight", "clientWidth", "clientHeight"]) Object.defineProperty(El.prototype, k, { get() { return this._doc.layout?.(this)?.[k] ?? 0 } });

function parse(doc, html) {
  const top = { childNodes: [] }, stack = [top];
  const re = /<!--[\s\S]*?-->|<\/([\w-]+)\s*>|<([a-zA-Z][\w-]*)((?:\s+[\w:-]+(?:\s*=\s*(?:"[^"]*"|'[^']*'|[^\s"'>]+))?)*)\s*(\/?)>|[^<]+|</g;
  for (const m of String(html).matchAll(re)) {
    const cur = stack[stack.length - 1];
    if (m[0].startsWith("<!--")) continue;
    if (m[1]) { const i = stack.findLastIndex(e => e.tagName === m[1].toUpperCase()); if (i > 0) stack.length = i; continue }
    if (!m[2]) { cur.childNodes.push(decode(m[0])); continue }
    const el = new El(doc, m[2]);
    for (const a of m[3].matchAll(/([\w:-]+)(?:\s*=\s*(?:"([^"]*)"|'([^']*)'|([^\s"'>]+)))?/g)) el.setAttribute(a[1], decode(a[2] ?? a[3] ?? a[4] ?? ""));
    if (cur !== top) el.parentElement = cur;
    cur.childNodes.push(el);
    if (!m[4] && !VOID.has(m[2].toLowerCase())) stack.push(el);
  }
  return top.childNodes;
}

function createDocument() {
  const doc = { hidden: true, _active: null, _ls: {}, title: "" };
  doc.documentElement = new El(doc, "html");
  doc.body = new El(doc, "body");
  doc.documentElement.append(doc.body);
  Object.defineProperty(doc, "activeElement", { get: () => doc._active || doc.body });
  doc.createElement = t => new El(doc, t);
  doc.querySelector = s => doc.documentElement.querySelector(s);
  doc.querySelectorAll = s => doc.documentElement.querySelectorAll(s);
  doc.getElementById = id => doc.querySelectorAll("[id]").find(e => e.id === id) || null;
  doc.addEventListener = (t, f) => { (doc._ls[t] ||= []).push(f) };
  // propagation : l'élément, ses parents, puis document ; rend l'événement et la promesse des écouteurs
  doc.dispatch = (target, type, init = {}) => {
    const e = { type, target, defaultPrevented: false, preventDefault() { e.defaultPrevented = true }, ...init }, done = [];
    for (let el = target; el; el = el.parentElement) for (const f of [...(el._ls[type] || [])]) done.push(f.call(el, e));
    for (const f of [...(doc._ls[type] || [])]) done.push(f.call(doc, e));
    e.done = Promise.all(done);
    return e;
  };
  doc.click = el => doc.dispatch(el, "click");
  // Entrée sur l'élément qui a le focus : clic, sauf bouton désactivé
  doc.pressEnter = () => doc.activeElement.disabled ? null : doc.click(doc.activeElement);
  doc.press = key => doc.dispatch(doc.activeElement, "keydown", { key });
  return doc;
}

// Charge web/app.js sans son démarrage. api(url, body) répond à la place du serveur, ou fetch(url, opt) pour décider de
// la réponse elle-même (coupure, page d'erreur) ; names : variables rendues.
function loadStudio({ api = () => ({}), fetch, names = [], hash = "" } = {}) {
  const document = createDocument(), noop = () => {}, calls = [], timers = [], intervals = [], windowListeners = [], scrolled = [];
  // les zones d'annonce sont celles de la vraie page
  document.body.innerHTML = fs.readFileSync(path.join(__dirname, "../web/index.html"), "utf8").match(/<body>([\s\S]*?)<script/)[1];
  const frames = [];
  const m = new Map();
  const sandbox = {
    console, document, URLSearchParams, calls, timers,
    CSS: { escape: s => String(s).replace(/[^\w-]/g, "\\$&") },
    localStorage: { get length() { return m.size }, key: i => [...m.keys()][i] ?? null, getItem: k => m.has(k) ? m.get(k) : null, setItem: (k, v) => { m.set(k, String(v)) }, removeItem: k => { m.delete(k) } },
    location: { hash, search: "", pathname: "/", reload: noop },
    history: { replaceState: noop },
    matchMedia: () => ({ matches: false, addEventListener: noop }),
    MutationObserver: class { observe() {} },
    // sans randomUUID, comme une page ouverte en HTTP ailleurs que sur localhost
    crypto: { getRandomValues: a => globalThis.crypto.getRandomValues(a) }, Uint8Array,
    TZ: require("../web/tz.js"),
    Toast: require("../web/toast.js"),
    fetch: fetch || (async (url, opt = {}) => {
      const body = opt.body ? JSON.parse(opt.body) : undefined;
      calls.push({ url, body });
      try { const data = await api(url, body); return { status: 200, json: async () => ({ ok: true, data }) } }
      // e.lost : la réponse n'arrive pas entière ; la fonction rend ce que fetch rendrait, ou lève son erreur
      catch (e) { if (e.lost) return e.lost(); return { status: 500, json: async () => ({ ok: false, error: { message: e.message } }) } }
    }),
    requestAnimationFrame: f => frames.push(f),
    setTimeout: noop, clearTimeout: noop, setInterval: (f, ms) => intervals.push({ f, ms }), clearInterval: noop, addEventListener: (t, f) => { windowListeners.push({ t, f }) }, scrollTo: noop, scrollBy: o => { scrolled.push(o.top) }, confirm: () => true,
  };
  // toast.js tourne hors du bac à sable : on enregistre ses minuteurs au lieu de les attendre
  const { holdTimer } = sandbox.Toast;
  sandbox.Toast = { holdTimer: (el, ms, f) => holdTimer(el, ms, f, { set: (g, d) => timers.push({ f: g, ms: d, el }), clear: id => { if (id) timers[id - 1].cleared = true } }) };
  sandbox.window = sandbox.globalThis = sandbox;
  vm.createContext(sandbox);
  const src = fs.readFileSync(path.join(__dirname, "../web/app.js"), "utf8"), cut = src.replace(/\bboot\(\);\s*$/, "");
  if (cut === src) throw new Error("boot() introuvable à la fin de web/app.js");
  vm.runInContext(cut + `\n;globalThis.__t = { ${names.join(", ")}, setState(s, p) { S = s; P = p || [] } };`, sandbox, { filename: "web/app.js" });
  // paint() : l'image suivante du navigateur
  return { ...sandbox.__t, document, calls, timers, intervals, windowListeners, scrolled, paint: () => { for (const f of frames.splice(0)) f() } };
}

module.exports = { createDocument, loadStudio, matches };
