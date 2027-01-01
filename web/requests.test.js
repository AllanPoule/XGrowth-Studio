"use strict";
// node --test web/requests.test.js : une demande dont la réponse s'est perdue repart avec le même identifiant, et le
// serveur ne la traite qu'une fois (KIN-1646).
const test = require("node:test");
const assert = require("node:assert/strict");
const fs = require("node:fs");
const { loadStudio } = require("../scripts/minidom.js");

const HEADER = "X-XGrowth-Request", ID = /^[0-9a-f]{32}$/;
const UNSURE = /n'a pas confirmé l'action/;
const LOST = ["coupée", "tronquée", 502, 503, 504];
const later = "2026-01-06T10:00:00Z";
const draft = (o = {}) => ({ id: "p1", account: "a", text: "bonjour", status: "draft", version: 1, createdAt: "2026-01-05T08:00:00Z", ...o });

// Studio devant un faux serveur au contrat du vrai : registre pour les routes à identifiant, empreinte pour la
// validation. lost : pertes à venir ; la réponse se perd APRÈS le traitement.
function open(route, { posts = [], routes = {}, state = {} } = {}) {
  const server = {
    accounts: [{ name: "a", handle: "a", timezone: "UTC", backend: "agentx" }, { name: "b", handle: "b", timezone: "UTC", backend: "agentx" }, { name: "li", handle: "li", platform: "linkedin", line: "perso", timezone: "UTC", backend: "manual" }],
    posts, items: [], learnings: [], rules: [], log: [], calendar: [], settings: { aiProvider: "claude-code" }, ai: {}, ...state,
  };
  const sent = [], done = [], lost = [], kept = new Map();
  const handle = (url, body, id) => {
    const validate = url.endsWith("/validate"), sum = url + JSON.stringify(body), post = server.posts.find(p => url.includes(`/${p.id}/`));
    if (validate) {
      if (id && post.request === id + sum && post.status !== "draft") return post;
      if (post.status !== "draft") throw new Error(`le post ${post.id} est ${post.status} : seul un brouillon peut être validé`);
    } else if (id && kept.has(id)) {
      assert.equal(kept.get(id).sum, sum, "un identifiant ne sert qu'à une demande");
      return kept.get(id).data;
    }
    done.push({ url, body });
    const data = routes[url] ? routes[url](body, post) : {};
    if (validate) post.request = id + sum;
    else if (id) kept.set(id, { sum, data: structuredClone(data) }); // réponse encodée une fois : le post peut changer ensuite
    return data;
  };
  const app = loadStudio({
    hash: "#/" + route, names: ["api", "render", "edits", "store"],
    fetch: async (url, opt = {}) => {
      if (opt.method !== "POST") {
        if (url === "/api/state") s.beforeState?.();
        if (url === "/api/state" && s.stateLost) return { status: s.stateLost, json: async () => { throw new SyntaxError("Unexpected token <") } };
        return { status: 200, json: async () => ({ ok: true, data: structuredClone(server) }) };
      }
      const body = JSON.parse(opt.body), id = opt.headers[HEADER];
      sent.push({ url, id, body });
      let envelope;
      try { envelope = { ok: true, data: structuredClone(handle(url, body, id)) } } catch (e) {
        if (e.code === "ERR_ASSERTION") throw e;
        envelope = { ok: false, error: { message: e.message } };
      }
      const cut = url.endsWith("/tics") ? s.ticsLost : lost.shift();
      if (cut === "coupée") throw new TypeError("Failed to fetch");
      if (cut === "tronquée") return { status: 200, json: async () => { throw new TypeError("network error") } };
      if (cut) return { status: cut, json: async () => { throw new SyntaxError("Unexpected token <") } };
      return { status: envelope.ok ? 200 : 400, json: async () => envelope };
    },
  });
  const d = app.document, $ = s => d.querySelector(s);
  app.setState(structuredClone(server), []);
  app.store.set("who", "Alice");
  app.render();
  const s = {
    app, d, $, server, sent, done, lost,
    ids: end => sent.filter(x => !end || x.url.endsWith(end)).map(x => x.id),
    click: sel => { const b = $(sel); assert.ok(b, sel + " est à l'écran"); return d.click(b).done.catch(() => {}) },
    ok: () => d.querySelectorAll("#toasts-polite .toast-msg").map(t => t.textContent),
    errors: () => d.querySelectorAll(".toast.err .toast-msg").map(t => t.textContent),
  };
  return s;
}

// « Créer » : l'IA rend n brouillons de plus à chaque appel
function compose() {
  let seq = 0;
  const s = open("compose", { routes: { "/api/draft": b => {
    const batch = Array.from({ length: b.n }, () => draft({ id: "g" + ++seq, account: b.account }));
    s.server.posts.push(...batch);
    return batch;
  } } });
  s.$("#brief-compose").value = "un sujet";
  s.generate = () => s.click('[data-act="generate"]');
  return s;
}

for (const how of LOST) {
  test(`Générer, réponse perdue (${how}) : le second clic porte le même identifiant, un seul lot`, async () => {
    const s = compose();
    s.lost.push(how);
    await s.generate();
    assert.match(s.errors().join(), UNSURE);
    await s.generate();
    const [first, second] = s.ids();
    assert.match(first, ID);
    assert.equal(second, first);
    assert.equal(s.done.length, 1, "un seul appel à l'IA");
    assert.equal(s.server.posts.length, 3);
    assert.deepEqual(s.ok(), ["3 brouillons prêts à valider"]);
    // la réponse est lue : la suite est une nouvelle demande
    s.$("#brief-compose").value = "un sujet";
    await s.generate();
    assert.notEqual(s.ids()[2], first);
  });
}

test("deux générations voulues, même sujet : deux identifiants, deux lots", async () => {
  const s = compose();
  await s.generate();
  s.$("#brief-compose").value = "un sujet";
  await s.generate();
  assert.deepEqual(s.sent[0].body, s.sent[1].body);
  assert.match(s.ids()[1], ID);
  assert.notEqual(s.ids()[0], s.ids()[1]);
  assert.equal(s.server.posts.length, 6);
});

test("erreur reçue en JSON : le clic suivant porte un autre identifiant et relance le traitement", async () => {
  let calls = 0;
  const s = open("compose", { routes: { "/api/draft": () => { calls++; throw new Error("l'IA ne répond pas") } } });
  await s.click('[data-act="generate"]');
  await s.click('[data-act="generate"]');
  assert.equal(calls, 2);
  assert.match(s.ids()[0], ID);
  assert.notEqual(s.ids()[0], s.ids()[1]);
});

test("sujet, nombre, type ou compte modifié après une perte : autre identifiant ; retour au contenu d'origine : le premier", async () => {
  const s = open("compose"), body = { account: "a", topic: "un sujet", n: 3, type: "" };
  const lose = async b => { s.lost.push("coupée"); await s.app.api("/api/draft", b).catch(() => {}); return s.ids().at(-1) };
  const first = await lose(body), seen = new Set([first]);
  for (const change of [{ topic: "autre" }, { n: 2 }, { type: "court" }, { account: "b" }]) seen.add(await lose({ ...body, ...change }));
  assert.equal(seen.size, 5);
  assert.equal(await lose({ ...body }), first);
  assert.equal(s.done.length, 5);
});

test("sujet et nombre modifiés à l'écran après une perte : la demande suivante est traitée comme nouvelle", async () => {
  const s = compose();
  s.lost.push("coupée");
  await s.generate();
  s.$("#brief-compose").value = "un autre sujet";
  s.app.store.set("n", 2);
  await s.generate();
  assert.notEqual(s.ids()[0], s.ids()[1]);
  assert.equal(s.server.posts.length, 5);
});

test("deux demandes identiques en même temps : la fin de la première n'efface pas l'identifiant d'une demande suivante", async () => {
  const body = { account: "a", text: "x" }, answers = [], ids = []; // les réponses reviennent dans l'ordre voulu
  const app = loadStudio({ names: ["api"], fetch: (url, opt) => new Promise(resolve => {
    ids.push(opt.headers[HEADER]);
    answers.push(how => resolve({ status: how || 200, json: async () => { if (how) throw new SyntaxError("<"); return { ok: true, data: {} } } }));
  }) });
  const one = app.api("/api/write", body), two = app.api("/api/write", body);
  assert.equal(ids[0], ids[1]);
  answers[0](); await one;
  const three = app.api("/api/write", body).catch(() => {});
  assert.notEqual(ids[2], ids[0]);
  answers[1](); await two;
  answers[2](504); await three;
  app.api("/api/write", body);
  assert.equal(ids[3], ids[2]);
});

test("sans crypto.randomUUID (HTTP hors localhost) : l'identifiant est envoyé", async () => {
  const s = open("compose");
  await s.app.api("/api/write", { account: "a", text: "x" });
  assert.match(s.ids()[0], ID);
  assert.doesNotMatch(fs.readFileSync("web/app.js", "utf8"), /crypto\.randomUUID\(/);
});

test("l'identifiant accompagne exactement les routes que le serveur reconnaît", async () => {
  const src = fs.readFileSync("server.go", "utf8"), s = open("compose");
  const list = f => [...src.matchAll(new RegExp(`\\t${f}\\("(/api/[^"]+)"`, "g"))].map(m => m[1].replace("{id}", "x1").replace("{name}", "mon%20compte"));
  const once = [...list("postOnce"), "/api/posts/x1/validate"], others = list("post").filter(u => u !== "/api/posts/x1/validate");
  assert.equal(once.length, 20);
  assert.ok(others.length > 30);
  s.server.posts.push(draft({ id: "x1" }));
  for (const u of [...once, ...others]) await s.app.api(u, {});
  assert.deepEqual(s.sent.filter(x => x.id).map(x => x.url), once);
});

// ---- bilan d'échec en réponse 200 : lu, il libère l'identifiant
const FAILED = "L'appel à l'IA a échoué.";
for (const [name, route, url, sel, answer, prepare] of [
  ["Trier", "watch", "/api/triage", '[data-act="triage"]', [{ account: "a", triaged: 0, kept: 0, error: FAILED }]],
  ["Rédiger les actualités", "settings", "/api/news/draft", '[data-act="news-now"]', [{ account: "a", drafted: 0, error: FAILED }]],
  ["Chercher maintenant", "comments", "/api/campaigns/c1/run", '[data-act="camp-run"]', { searches: 1, found: 0, qualified: 0, error: FAILED }],
  ["Ajouter un fil Reddit", "reddit", "/api/reddit/add-url", '[data-act="reddit-add-url"]', { draftError: FAILED }, s => { s.$("#rd-url").value = "https://example.com/r/x" }],
]) {
  test(`${name} : l'IA échoue dans un bilan en 200, le clic suivant relance vraiment ; bilan perdu, il est rendu`, async () => {
    const s = open(route, { routes: { [url]: () => answer }, state: {
      campaigns: [{ id: "c1", name: "campagne", account: "a", enabled: true, keywords: ["x"], queries: ["x"] }],
      items: route === "reddit" ? [{ id: "i1", account: "a", source: "reddit:x", url: "https://example.com", text: "t", status: "new", at: later }] : [],
    } });
    await new Promise(setImmediate); // sources des réglages chargées
    const runs = () => s.done.filter(x => x.url === url).length;
    const go = async () => { prepare?.(s); await s.click(sel); await new Promise(setImmediate) };
    await go();
    assert.match(s.errors().join(), new RegExp(FAILED));
    await go();
    assert.equal(runs(), 2, "le second clic relance le traitement");
    assert.match(s.ids(url)[0], ID);
    assert.notEqual(s.ids(url)[0], s.ids(url)[1]);
    // réponse perdue : le même bilan revient, sans nouveau traitement, et le clic d'après relance
    s.lost.push(504);
    await go(); await go();
    assert.equal(runs(), 3);
    await go();
    assert.equal(runs(), 4);
  });
}

// ---- réécriture
function rewriting() {
  const s = open("queue", { posts: [draft({ version: 4 })], routes: {
    "/api/posts/p1/rewrite": (b, p) => Object.assign(p, { text: p.text + " réécrit", version: p.version + 1 }),
    "/api/posts/p1/edit": (b, p) => Object.assign(p, { text: b.text, version: p.version + 1 }),
  } });
  s.ask = () => { s.$('[data-fb="p1"]').value = "plus court"; return s.click('[data-act="rewrite"]') };
  return s;
}

test("Réécrire envoie la version connue ; réponse perdue : même identifiant, une seule réécriture", async () => {
  const s = rewriting();
  s.lost.push("coupée");
  await s.ask(); await s.ask();
  assert.deepEqual(s.sent[0].body, { feedback: "plus court", version: 4 });
  assert.match(s.ids()[0], ID);
  assert.equal(s.ids()[0], s.ids()[1]);
  assert.equal(s.done.length, 1);
  assert.equal(s.server.posts[0].text, "bonjour réécrit");
  assert.deepEqual(s.ok(), ["Réécrit"]);
});

test("Réécrire après une retouche : la version envoyée est celle qui vient d'être enregistrée, donc une autre demande", async () => {
  const s = rewriting();
  s.lost.push("coupée");
  await s.ask();
  s.server.posts[0].version = 4; // la réécriture perdue n'a rien écrit
  s.app.edits.p1 = "retouche";
  await s.ask();
  const [a, b] = s.sent.filter(x => x.url.endsWith("/rewrite"));
  assert.equal(b.body.version, 5);
  assert.notEqual(a.id, b.id);
  assert.equal(s.server.posts[0].text, "retouche réécrit");
});

// La réécriture est faite, sa réponse se perd, puis une action sur un autre brouillon redessine l'écran.
async function rewriteLost(redraw = true) {
  const calls = [], write = (p, text) => Object.assign(p, { text, version: p.version + 1 }), routes = {};
  for (const id of ["p1", "p2"]) Object.assign(routes, {
    [`/api/posts/${id}/rewrite`]: (b, p) => { calls.push(id); return write(p, `réécriture ${calls.length}`) },
    [`/api/posts/${id}/edit`]: (b, p) => { assert.equal(b.version, p.version); return b.text === p.text ? p : write(p, b.text) },
    [`/api/posts/${id}/restore`]: (b, p) => write(p, p.history[b.index].text),
  });
  const history = [{ text: "ancienne version", at: "2026-01-04T08:00:00Z" }];
  const s = open("queue", { posts: [draft({ version: 4, history }), draft({ id: "p2", history })], routes });
  Object.assign(s, {
    calls, post: s.server.posts[0], asked: () => s.sent.filter(x => x.url === "/api/posts/p1/rewrite"),
    act: (act, id = "p1") => {
      if (act === "restore") { const h = s.$(`details[data-history="${id}"]`); if (h && !h.open) { h.open = true; s.d.dispatch(h, "toggle") } }
      return s.click(`[data-act="${act}"][data-id="${id}"]`);
    },
    type: (sel, v) => { const el = s.$(sel); el.value = v; el.oninput?.({ target: el }); s.d.dispatch(el, "input") },
  });
  s.type('[data-fb="p1"]', "plus court");
  s.lost.push(504);
  await s.act("rewrite");
  assert.match(s.errors().join(), UNSURE);
  if (!redraw) return s;
  await s.act("restore", "p2");
  assert.equal(s.$('[data-edit="p1"]').value, "réécriture 1", "l'écran montre la version écrite par le serveur");
  assert.equal(s.$('[data-fb="p1"]').value, "plus court");
  assert.equal(s.asked().length, 1, "rien ne repart sans clic");
  return s;
}
const rewrittenAgain = s => {
  const [a, b] = s.asked();
  assert.equal(s.asked().length, 2);
  assert.match(b.id, ID);
  assert.notEqual(b.id, a.id);
  assert.deepEqual(b.body, { feedback: "plus court", version: s.post.version - 1 });
  assert.deepEqual(s.calls, ["p1", "p1"], "l'IA est rappelée");
  assert.equal(s.post.text, "réécriture 2");
  assert.equal(s.$('[data-edit="p1"]').value, "réécriture 2");
  assert.equal(s.ok().at(-1), "Réécrit");
};

test("Réécrire, réponse perdue puis écran redessiné : un seul appel à l'IA, même identifiant, même corps", async () => {
  const s = await rewriteLost();
  s.lost.push(504); // perdue une seconde fois : toujours la même demande
  await s.act("rewrite");
  await s.act("rewrite");
  const [a, b, c] = s.asked();
  assert.deepEqual(a.body, { feedback: "plus court", version: 4 });
  assert.match(a.id, ID);
  assert.deepEqual([b, c], [a, a]);
  assert.deepEqual(s.calls, ["p1"]);
  assert.equal(s.post.version, 5);
  assert.equal(s.ok().at(-1), "Réécrit");
  // la réponse est lue : la même consigne est une nouvelle demande
  s.type('[data-fb="p1"]', "plus court");
  await s.act("rewrite");
  assert.notEqual(s.asked()[3].id, a.id);
  assert.deepEqual(s.calls, ["p1", "p1"]);
});

test("Réécrire, réponse perdue puis « Restaurer » sur ce brouillon : le clic rappelle l'IA", async () => {
  const s = await rewriteLost();
  await s.act("restore");
  assert.equal(s.post.text, "ancienne version");
  await s.act("rewrite");
  rewrittenAgain(s);
});

test("Réécrire, réponse perdue puis retouche enregistrée : le clic rappelle l'IA", async () => {
  const s = await rewriteLost();
  s.type('[data-edit="p1"]', "ma retouche");
  await s.act("save");
  assert.equal(s.post.text, "ma retouche");
  await s.act("rewrite");
  rewrittenAgain(s);
});

test("Réécrire, réponse perdue puis retouche enregistrée par le clic lui-même : l'IA est rappelée", async () => {
  const s = await rewriteLost();
  s.type('[data-edit="p1"]', "ma retouche");
  await s.act("rewrite");
  rewrittenAgain(s);
});

test("Réécrire, réponse perdue puis autre consigne : c'est une nouvelle demande", async () => {
  const s = await rewriteLost();
  s.type('[data-fb="p1"]', "plus direct");
  await s.act("rewrite");
  assert.deepEqual(s.asked()[1].body, { feedback: "plus direct", version: 5 });
  assert.notEqual(s.asked()[1].id, s.asked()[0].id);
  assert.deepEqual(s.calls, ["p1", "p1"]);
});

// ---- « Réécrit » seulement si la réécriture est à l'écran (KIN-1736)
const GONE = /^Cette réécriture n'est plus le texte actuel : le brouillon a changé depuis\./;
const restoreElsewhere = s => Object.assign(s.post, { text: "ancienne version", version: s.post.version + 1 });
const CHANGES = {
  "« Restaurer » réussi, rechargement en échec": async s => { s.stateLost = 504; await s.act("restore"); s.stateLost = 0 },
  "réponse de « Restaurer » perdue": async s => { s.lost.push(504); await s.act("restore") },
  "brouillon restauré depuis un autre appareil": restoreElsewhere,
};
for (const [name, change] of Object.entries(CHANGES)) for (const redraw of [true, false]) {
  test(`Réécrire, réponse perdue, ${name}${redraw ? "" : ", écran non redessiné"} : le clic ne dit pas « Réécrit », le suivant rappelle l'IA`, async () => {
    const s = await rewriteLost(redraw);
    await change(s);
    assert.equal(s.post.text, "ancienne version");
    await s.act("rewrite");
    assert.deepEqual(s.calls, ["p1"], "l'IA n'est pas rappelée");
    assert.ok(!s.ok().some(t => t.startsWith("Réécrit")));
    assert.match(s.errors().at(-1), GONE);
    assert.match(s.errors().at(-1), /cliquez de nouveau sur « Réécrire »/);
    assert.equal(s.$('[data-edit="p1"]').value, "ancienne version", "l'écran montre le texte du serveur");
    assert.equal(s.$('[data-fb="p1"]').value, "plus court", "la consigne reste");
    await s.act("rewrite");
    assert.deepEqual(s.calls, ["p1", "p1"]);
    assert.notEqual(s.asked().at(-1).id, s.asked()[0].id);
    assert.equal(s.$('[data-edit="p1"]').value, "réécriture 2");
    assert.equal(s.$('[data-fb="p1"]').value, "");
    assert.equal(s.ok().at(-1), "Réécrit");
  });
}

test("Réécrire, réponse lue mais rechargement en échec : rien n'est annoncé, et le clic suivant ne paie pas l'IA deux fois", async () => {
  const s = await rewriteLost(false);
  s.stateLost = 504;
  await s.act("rewrite"); await s.act("rewrite");
  assert.deepEqual(s.ok(), []);
  assert.match(s.errors().at(-1), /^Le serveur ne répond pas/);
  assert.equal(s.$('[data-edit="p1"]').value, "bonjour");
  s.stateLost = 0;
  await s.act("rewrite");
  assert.equal(new Set(s.asked().map(x => x.id)).size, 1);
  assert.deepEqual(s.calls, ["p1"]);
  assert.deepEqual(s.ok(), ["Réécrit"]);
  assert.equal(s.$('[data-edit="p1"]').value, "réécriture 1");
  assert.equal(s.$('[data-fb="p1"]').value, "");
});

test("Réécrire, brouillon changé depuis, avec une frappe pendant l'attente : elle reste, sans promettre une version de l'IA", async () => {
  const s = await rewriteLost();
  restoreElsewhere(s);
  const done = s.act("rewrite");
  s.type('[data-edit="p1"]', "ma frappe");
  await done;
  assert.match(s.errors().at(-1), /Votre frappe est gardée à l'écran\./);
  assert.equal(s.$('[data-edit="p1"]').value, "ma frappe");
  assert.ok(!s.$('[data-act="ai-show"]'));
  assert.ok(!s.ok().some(t => /Réécrit|version de l'IA/.test(t)));
});

test("Réécrire, brouillon changé depuis, avec une frappe pendant le rechargement : même message, rien de plus", async () => {
  const s = await rewriteLost();
  restoreElsewhere(s);
  s.beforeState = () => { s.beforeState = null; s.type('[data-edit="p1"]', "ma frappe") };
  await s.act("rewrite");
  assert.match(s.errors().at(-1), /Votre frappe est gardée à l'écran\./);
  assert.equal(s.$('[data-edit="p1"]').value, "ma frappe");
  assert.ok(!s.ok().some(t => /Réécrit|version de l'IA/.test(t)));
});

test("Réécrire, brouillon planifié ou retiré depuis un autre appareil : le message n'invite pas à cliquer", async () => {
  for (const leave of [s => { restoreElsewhere(s).status = "scheduled"; s.post.scheduledAt = later }, s => { s.server.posts.shift() }]) {
    const s = await rewriteLost();
    leave(s);
    await s.act("rewrite");
    assert.match(s.errors().at(-1), GONE);
    assert.doesNotMatch(s.errors().at(-1), /cliquez/);
    assert.ok(!s.ok().includes("Réécrit"));
    assert.deepEqual(s.calls, ["p1"]);
  }
});

// ---- validation
const validating = after => open("queue", { posts: [draft()], routes: {
  "/api/posts/p1/validate": (b, p) => Object.assign(p, { status: b.now ? "validated" : "scheduled", scheduledAt: later }, after),
} });

for (const [status, extra, zone, msg] of [
  ["validated", {}, "ok", /^Validé : publication dans la minute$/],
  ["publishing", {}, "ok", /^Validé : publication dans la minute$/],
  ["scheduled", {}, "ok", /^Planifié .+\(.+\)$/],
  ["published", {}, "ok", /^Publié$/],
  ["manual", {}, "ok", /^À publier à la main$/],
  ["uncertain", {}, "errors", /^Envoi non confirmé : vérifiez sur le compte avant de recommencer$/],
  ["failed", { error: "compte <b>supprimé</b>" }, "errors", /^La publication a échoué : compte <b>supprimé<\/b>$/],
  ["failed", {}, "errors", /^La publication a échoué$/],
]) {
  test(`validation rendue « ${status} »${extra.error ? " avec sa cause" : ""} : son message, dans la bonne zone`, async () => {
    const s = validating({ status, ...extra });
    await s.click('[data-act="now"]');
    assert.equal(s[zone]().length, 1);
    assert.match(s[zone]()[0], msg);
    assert.deepEqual(zone === "ok" ? s.errors() : s.ok(), []);
  });
}

for (const [act, how] of [["now", "coupée"], ["validate", 504]]) {
  test(`${act}, réponse perdue (${how}) puis second clic : même identifiant, une validation, aucune fausse erreur`, async () => {
    const s = validating({});
    s.lost.push(how);
    await s.click(`[data-act="${act}"]`);
    assert.match(s.errors().join(), UNSURE);
    if (act === "now") s.server.posts[0].status = "published"; // parti entre-temps
    await s.click(`[data-act="${act}"]`);
    assert.match(s.ids()[0], ID);
    assert.equal(s.ids()[0], s.ids()[1]);
    assert.equal(s.done.length, 1);
    assert.equal(s.errors().length, 1, "seulement celle du premier clic");
    assert.match(s.ok().join(), act === "now" ? /^Publié$/ : /^Planifié/);
  });
}

test("deux posts validés avec le même corps, le premier sans réponse : deux identifiants", async () => {
  const s = open("queue", { posts: [draft(), draft({ id: "p2" })], routes: Object.fromEntries(["p1", "p2"].map(id =>
    [`/api/posts/${id}/validate`, (b, p) => Object.assign(p, { status: "scheduled", scheduledAt: later })])) });
  s.lost.push("coupée");
  for (const id of ["p1", "p2"]) await s.click(`[data-act="validate"][data-id="${id}"]`);
  assert.deepEqual(s.sent[0].body, s.sent[1].body);
  assert.match(s.ids()[1], ID);
  assert.notEqual(s.ids()[0], s.ids()[1]);
});

test("validation reçue, post déprogrammé : le clic suivant est une nouvelle demande et valide de nouveau", async () => {
  const s = validating({});
  await s.click('[data-act="validate"]');
  s.server.posts[0].status = "draft";
  s.app.setState(structuredClone(s.server), []);
  s.app.render();
  await s.click('[data-act="validate"]');
  assert.notEqual(s.ids()[0], s.ids()[1]);
  assert.equal(s.done.length, 2);
});

// ---- validation LinkedIn : le contrôle anti-tics est refusé sur un post déjà validé
function linkedin({ needsAck = false, tics } = {}) {
  const s = open("queue", { posts: [draft({ account: "li", line: "perso" })], routes: {
    "/api/posts/p1/tics": tics || ((b, p) => {
      if (p.status !== "draft") throw new Error(`le post p1 est ${p.status} : le contrôle se lance avant la validation`);
      return { post: p, needsAck, tics: [{ rule: "r", severity: "haute", excerpt: "e" }] };
    }),
    "/api/posts/p1/validate": (b, p) => Object.assign(p, { status: "scheduled", scheduledAt: later }),
  } });
  s.validations = () => s.sent.filter(x => x.url.endsWith("/validate"));
  return s;
}

for (const needsAck of [false, true]) {
  test(`LinkedIn, validation perdue${needsAck ? " après des formulations acceptées" : ""} : le second clic la retrouve, sans fausse erreur`, async () => {
    const s = linkedin({ needsAck });
    s.lost.push("coupée");
    await s.click('[data-act="validate"]'); await s.click('[data-act="validate"]');
    const [a, b] = s.validations();
    assert.match(a.id, ID);
    assert.equal(a.id, b.id);
    assert.deepEqual(b.body, needsAck ? { by: "Alice", ackTics: true } : { by: "Alice" });
    assert.equal(s.errors().length, 1, "seulement celle du premier clic");
    assert.match(s.ok().join(), /^Planifié/);
  });
}

test("LinkedIn : contrôle refusé sans validation en attente, rien n'est validé", async () => {
  const s = linkedin({ tics: () => { throw new Error("contrôle refusé") } });
  await s.click('[data-act="validate"]');
  assert.equal(s.validations().length, 0);
  assert.deepEqual(s.errors(), ["contrôle refusé"]);
});

// Tics acceptés, validation sans réponse, puis contrôle refusé alors que le serveur a le post dans l'état donné.
async function refusedAfterLoss(change) {
  let refused = false;
  const s = linkedin({ tics: (b, p) => {
    if (refused) throw new Error("écriture impossible");
    return { post: p, needsAck: true, tics: [{ rule: "r", severity: "haute", excerpt: "e" }] };
  } });
  s.lost.push(502);
  await s.click('[data-act="validate"]');
  assert.deepEqual(s.validations().map(x => x.body), [{ by: "Alice", ackTics: true }]);
  refused = true;
  change(s);
  await s.click('[data-act="validate"]');
  return s;
}

for (const status of ["draft", "failed", "rejected", "absent"]) {
  test(`LinkedIn : contrôle refusé et post ${status} sur le serveur, l'accord en attente ne repart pas`, async () => {
    const s = await refusedAfterLoss(({ server }) => {
      if (status === "absent") server.posts.length = 0;
      else server.posts[0] = draft({ account: "li", line: "perso", status }); // la validation n'est jamais arrivée
    });
    assert.equal(s.validations().length, 1);
    assert.equal(s.server.posts[0]?.status, status === "absent" ? undefined : status);
    assert.equal(s.errors().at(-1), "écriture impossible");
    assert.deepEqual(s.ok(), []);
  });
}

test("LinkedIn : contrôle refusé et état illisible, rien ne repart ; état relu, la validation est retrouvée", async () => {
  const s = await refusedAfterLoss(s => { s.stateLost = 504 });
  assert.equal(s.validations().length, 1);
  assert.match(s.errors().at(-1), /^Le serveur ne répond pas/);
  s.stateLost = 0;
  await s.click('[data-act="validate"]');
  const [a, b] = s.validations();
  assert.equal(b.id, a.id);
  assert.match(s.ok().join(), /^Planifié/);
});

test("LinkedIn : contrôle resté sans réponse, la validation en attente ne repart pas", async () => {
  const s = linkedin();
  s.lost.push("coupée");
  await s.click('[data-act="validate"]');
  s.ticsLost = "coupée";
  await s.click('[data-act="validate"]');
  assert.equal(s.validations().length, 1);
});
