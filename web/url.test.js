"use strict";
// node --test web/url.test.js : validation de safeURL() et filtrage des schémas dangereux dans les liens (KIN-1165).
const { test } = require("node:test");
const assert = require("node:assert/strict");
const fs = require("node:fs");
const path = require("node:path");
const vm = require("node:vm");

function loadApp() {
  const src = fs.readFileSync(path.join(__dirname, "app.js"), "utf8");
  const storage = new Map();
  const noopEl = () => ({
    innerHTML: "",
    dataset: {},
    style: {},
    classList: { add() {}, remove() {}, toggle() {} },
    addEventListener() {},
    setAttribute() {},
    querySelector: () => null,
    querySelectorAll: () => [],
  });
  const doc = {
    documentElement: { dataset: {} },
    hidden: true,
    activeElement: null,
    getElementById: () => null,
    querySelector: () => noopEl(),
    querySelectorAll: () => [],
    addEventListener() {},
  };
  const win = {
    addEventListener() {},
    matchMedia: () => ({ matches: false, addEventListener() {} }),
  };
  const ctx = vm.createContext({
    console,
    Intl,
    URLSearchParams,
    Date,
    Math,
    JSON,
    Object,
    Array,
    String,
    Number,
    Boolean,
    RegExp,
    Error,
    Proxy,
    Promise,
    Set,
    Map,
    encodeURIComponent,
    decodeURIComponent,
    document: doc,
    window: win,
    location: { hash: "", search: "", pathname: "/", reload() {} },
    history: { replaceState() {} },
    localStorage: {
      get length() { return storage.size },
      key: i => [...storage.keys()][i] ?? null,
      getItem: k => (storage.has(k) ? storage.get(k) : null),
      setItem: (k, v) => { storage.set(k, String(v)) },
      removeItem: k => { storage.delete(k) },
    },
    MutationObserver: class { observe() {} },
    TZ: require("./tz.js"),
    holdTimer: () => {},
    fetch: () => new Promise(() => {}),
    setInterval: () => 0,
    setTimeout: () => 0,
    clearTimeout: () => {},
    matchMedia: win.matchMedia,
  });
  // Exécute le vrai web/app.js sans démarrer boot() ni le polling, puis expose les fonctions à tester.
  const instrumented = src.replace(/\bboot\(\);\s*$/, "") + `
;globalThis.__exports = {
  safeURL,
  tweetURL,
  itemCard,
  redditItemCard,
  redditDraftCard,
  vComments,
  store,
  setState(s) { S = s; },
};`;
  vm.runInContext(instrumented, ctx, { filename: "web/app.js" });
  return ctx.__exports;
}

const app = loadApp();

const DANGEROUS_URLS = [
  "javascript:alert(1)",
  "  javascript:alert(1)  ",
  "JaVaScRiPt:alert(document.cookie)",
  "data:text/html,<script>alert(1)</script>",
  "DATA:text/html;base64,PHNjcmlwdD4=",
  "vbscript:msgbox(1)",
  "file:///etc/passwd",
  "//evil.example/phish",
  "/relative/path",
  "",
  "   ",
  null,
  undefined,
];

test("safeURL rejette les schémas dangereux et chaînes vides", () => {
  for (const u of DANGEROUS_URLS) {
    assert.equal(app.safeURL(u), "", `devrait rejeter ${JSON.stringify(u)}`);
  }
});

test("safeURL accepte http:// et https:// (insensible à la casse, trimmé)", () => {
  assert.equal(app.safeURL("https://x.com/user/status/123"), "https://x.com/user/status/123");
  assert.equal(app.safeURL("http://example.com/path?a=1&b=2"), "http://example.com/path?a=1&b=2");
  assert.equal(app.safeURL("  https://reddit.com/r/test/comments/abc  "), "https://reddit.com/r/test/comments/abc");
  assert.equal(app.safeURL("HTTPS://EXAMPLE.COM/UPPER"), "HTTPS://EXAMPLE.COM/UPPER");
  assert.equal(app.safeURL("HTTP://EXAMPLE.COM/UPPER"), "HTTP://EXAMPLE.COM/UPPER");
});

test("itemCard ne rend aucun <a href=...> dangereux et rend le lien pour https://", () => {
  app.setState({ accounts: [{ name: "acc", handle: "user" }], posts: [], items: [], campaigns: [], candidates: [] });
  const base = { id: "i1", account: "acc", source: "watch:user:alice", author: "alice", text: "hello", likes: 3, views: 10, fetchedAt: new Date().toISOString(), status: "pending", tweetId: "12345" };

  for (const bad of DANGEROUS_URLS) {
    const html = app.itemCard({ ...base, url: bad });
    assert.doesNotMatch(html, /<a\b[^>]*href=/i, `aucun lien ne doit être rendu pour ${JSON.stringify(bad)}`);
    assert.doesNotMatch(html, /javascript:/i);
  }

  const ok = app.itemCard({ ...base, url: "https://x.com/alice/status/12345" });
  assert.match(ok, /<a href="https:\/\/x\.com\/alice\/status\/12345" target="_blank" rel="noopener">Ouvrir sur X<\/a>/);
});

test("redditItemCard ne rend aucun <a href=...> dangereux et rend le lien pour https://", () => {
  app.setState({ accounts: [{ name: "acc", handle: "user" }], posts: [], items: [], campaigns: [], candidates: [] });
  const base = { id: "r1", account: "acc", source: "reddit:golang", author: "bob", text: "Titre\nCorps", fetchedAt: new Date().toISOString(), status: "pending" };

  for (const bad of DANGEROUS_URLS) {
    const html = app.redditItemCard({ ...base, url: bad });
    assert.doesNotMatch(html, /<a\b[^>]*href=/i, `aucun lien ne doit être rendu pour ${JSON.stringify(bad)}`);
    assert.doesNotMatch(html, /javascript:/i);
  }

  const ok = app.redditItemCard({ ...base, url: "https://www.reddit.com/r/golang/comments/123/test/" });
  assert.match(ok, /<a href="https:\/\/www\.reddit\.com\/r\/golang\/comments\/123\/test\/" target="_blank" rel="noopener noreferrer">Ouvrir le fil dans votre navigateur<\/a>/);
});

test("redditDraftCard filtre targetUrl et postUrn via safeURL", () => {
  app.setState({ accounts: [{ name: "acc", handle: "user" }], posts: [], items: [], campaigns: [], candidates: [] });
  const base = { id: "d1", account: "acc", kind: "reddit_reply", status: "draft", text: "Réponse", createdAt: new Date().toISOString(), reddit: { sub: "golang" } };

  for (const bad of DANGEROUS_URLS) {
    const html = app.redditDraftCard({ ...base, targetUrl: bad, postUrn: bad });
    assert.doesNotMatch(html, /<a\b[^>]*href=/i, `aucun lien ne doit être rendu pour ${JSON.stringify(bad)}`);
    assert.doesNotMatch(html, /javascript:/i);
  }

  const ok = app.redditDraftCard({
    ...base,
    targetUrl: "https://www.reddit.com/r/golang/comments/123/test/",
    postUrn: "https://www.reddit.com/r/golang/comments/123/test/xyz/",
  });
  assert.match(ok, /<a href="https:\/\/www\.reddit\.com\/r\/golang\/comments\/123\/test\/" target="_blank" rel="noopener noreferrer">Ouvrir le fil dans votre navigateur<\/a>/);
  assert.match(ok, /<a href="https:\/\/www\.reddit\.com\/r\/golang\/comments\/123\/test\/xyz\/" target="_blank" rel="noopener noreferrer">Votre réponse<\/a>/);

  const onlyPost = app.redditDraftCard({
    ...base,
    targetUrl: "javascript:alert(1)",
    postUrn: "http://example.com/reply",
  });
  assert.doesNotMatch(onlyPost, /javascript:/i);
  assert.doesNotMatch(onlyPost, /Ouvrir le fil/);
  assert.match(onlyPost, /<a href="http:\/\/example\.com\/reply" target="_blank" rel="noopener noreferrer">Votre réponse<\/a>/);
});

test("vComments ne rend aucun <a href=...> dangereux pour les candidats écartés", () => {
  app.store.set("cf", "out");
  app.store.set("ctx", "acc");
  app.setState({
    accounts: [{ name: "acc", handle: "user" }],
    settings: { commentsPrompt: "" },
    posts: [],
    items: [],
    campaigns: [{ id: "c1", name: "Camp", account: "acc", active: true, repliesPerDay: 5, searchesPerDay: 5, pains: [] }],
    campaignStats: {},
    candidates: [
      { id: "cand-bad-js", campaignId: "c1", status: "dismissed", author: "mallory", text: "xss", url: "javascript:alert(1)" },
      { id: "cand-bad-data", campaignId: "c1", status: "dismissed", author: "mallory2", text: "data", url: "data:text/html,<svg onload=alert(1)>" },
      { id: "cand-bad-vbs", campaignId: "c1", status: "dismissed", author: "mallory3", text: "vbs", url: "vbscript:msgbox(1)" },
      { id: "cand-empty", campaignId: "c1", status: "dismissed", author: "empty", text: "vide", url: "" },
      { id: "cand-ok", campaignId: "c1", status: "dismissed", author: "alice", text: "ok", url: "https://x.com/alice/status/999" },
    ],
  });
  const container = { innerHTML: "", querySelector: () => ({}), querySelectorAll: () => [] };
  app.vComments(container);
  assert.doesNotMatch(container.innerHTML, /href="javascript:/i);
  assert.doesNotMatch(container.innerHTML, /href="data:/i);
  assert.doesNotMatch(container.innerHTML, /href="vbscript:/i);
  const links = container.innerHTML.match(/<a\b[^>]*href="[^"]*"[^>]*>/gi) || [];
  assert.equal(links.length, 1, `un seul lien valide attendu, obtenu : ${links.join(", ")}`);
  assert.match(links[0], /href="https:\/\/x\.com\/alice\/status\/999"/);
});

test("tweetURL rejette un postUrn avec schéma dangereux", () => {
  app.setState({ accounts: [{ name: "acc", handle: "user" }], posts: [], items: [], campaigns: [], candidates: [] });
  assert.equal(app.tweetURL({ account: "acc", postUrn: "javascript:alert(1)" }), null);
  assert.equal(app.tweetURL({ account: "acc", postUrn: "  https://www.linkedin.com/feed/update/123  " }), "https://www.linkedin.com/feed/update/123");
});
