"use strict";
// node --test web/fields.test.js : erreurs de saisie sous le champ, compteur des brouillons, libellés visibles.
// On compare deux nœuds avec assert.ok(a === b), jamais assert.equal : un échec afficherait tout le faux DOM.
const test = require("node:test");
const assert = require("node:assert/strict");
const { loadStudio } = require("../scripts/minidom.js");

const settle = async (n = 5) => { for (let i = 0; i < n; i++) await new Promise(r => setImmediate(r)) };
const LONG = "x".repeat(281), LI_LONG = "x".repeat(3001), HOLE = "[À COMPLÉTER : un chiffre vécu]";
const X = { name: "moi", handle: "moi" }, LI = { name: "li", handle: "li", platform: "linkedin" };
const post = (over = {}) => ({ id: "p1", account: "moi", text: "court", status: "draft", version: 1, createdAt: "2026-01-01T10:00:00Z", ...over });
const state = (posts = [], accounts = [X]) => ({ accounts, posts, items: [], learnings: [], rules: [], log: [], calendar: [], settings: {} });

function open(route, S = state(), { api = () => ({}), local = {} } = {}) {
  const app = loadStudio({ hash: "#/" + route, names: ["render", "actions", "store", "location", "setFieldError", "wizard", "renderSetup"], api });
  for (const [k, v] of Object.entries(local)) app.store.set(k, v);
  app.setState(structuredClone(S));
  app.render();
  const d = app.document, $ = s => d.querySelector(s);
  const type = (el, value) => { el.focus(); el.value = value; el.oninput?.({ target: el }); d.dispatch(el, "input"); };
  return { ...app, d, $, type, toasts: () => d.querySelectorAll(".toast-msg").map(t => t.textContent), said: () => $("#sr-status").textContent };
}
const tokens = (el, attr = "aria-describedby") => (el.getAttribute(attr) || "").split(" ").filter(Boolean);
// l'erreur est visible, reliée au champ, annoncée, et le champ a le focus
function assertError(app, el, msg) {
  assert.equal(el.getAttribute("aria-invalid"), "true");
  const box = tokens(el).map(id => app.d.getElementById(id)).find(b => b?.id === "err-" + el.id);
  assert.ok(box, "message relié au champ");
  assert.equal(box.textContent, msg);
  assert.equal(box.getAttribute("role"), "alert");
  assert.ok(el.nextElementSibling === box, "message sous le champ");
  assert.ok(app.d.activeElement === el, "focus sur le champ");
  assert.deepEqual(app.toasts(), [], "pas de message volant en plus");
  assert.deepEqual(app.calls.filter(c => c.body !== undefined && c.url !== "/api/watch/seen"), [], "rien n'est envoyé");
}

// ---- une vérification par saisie contrôlée
const checks = [
  ["heure de publication", "queue", state([post()]), "validate-at-go", "#at-p1", "Choisissez une date et une heure"],
  ["demande de retouche", "queue", state([post()]), "rewrite", "#fb-p1", "Écrivez d'abord ce qu'il faut changer"],
  ["réponse LinkedIn", "replies", state([], [LI]), "li-reply-draft", "#rp-target", "Collez d'abord le texte"],
  ["réponse à un post X", "compose", state(), "mk-reply", "#ref", "Collez d'abord le lien du post"],
  ["citation d'un post X", "compose", state(), "mk-quote", "#ref", "Collez d'abord le lien du post"],
  ["fil Reddit", "reddit", state([], [{ ...X, sources: { reddit: { subs: ["test"] } } }]), "reddit-add-url", "#rd-url", "Collez d'abord le lien du fil"],
];
for (const [name, route, S, act, sel, msg] of checks) {
  test(`saisie manquante, ${name} : l'erreur est sous le champ, puis part à la frappe`, async () => {
    const app = open(route, S);
    await settle();
    await app.d.click(app.$(`[data-act="${act}"]`)).done;
    const el = app.$(sel);
    assertError(app, el, msg);
    app.type(el, "a");
    assert.equal(el.hasAttribute("aria-invalid"), false);
    assert.equal(el.hasAttribute("aria-describedby"), false);
    assert.ok(!app.d.getElementById("err-" + el.id), "message retiré");
  });
}

test("saisie manquante, assistant : handle, puis nom qui signe les validations", async () => {
  for (const [step, sel, msg] of [[2, "#oh", "Indiquez votre handle X"], [4, "#owho", "Indiquez votre nom : il signe chaque validation"]]) {
    const app = open("home");
    app.wizard.start(step, false);
    Object.assign(app.wizard.w, { method: "dryrun", handle: "", validator: "" });
    app.wizard.render();
    await app.d.click(app.$('[data-act="ob-next"]')).done;
    assertError(app, app.$(sel), msg);
    assert.equal(app.wizard.w.step, step);
  }
});

test("saisie manquante, cookies de l'assistant : chaque champ vide a son erreur, le focus va au premier", async () => {
  for (const [at, ct, bad] of [["", "", ["oat", "oct"]], ["a", "", ["oct"]], ["", "c", ["oat"]]]) {
    const app = open("home");
    app.wizard.start(2, false);
    app.wizard.w.method = "agentx";
    app.wizard.render();
    app.$("#oat").value = at; app.$("#oct").value = ct;
    await app.d.click(app.$('[data-act="ob-connect"]')).done;
    assert.deepEqual(["oat", "oct"].filter(id => app.$("#" + id).getAttribute("aria-invalid") === "true"), bad);
    assertError(app, app.$("#" + bad[0]), bad[0] === "oat" ? "Collez la valeur du cookie auth_token" : "Collez la valeur du cookie ct0");
  }
});

test("mots de passe différents à l'installation : l'erreur est sous la confirmation", async () => {
  const app = open("home");
  app.renderSetup();
  const f = app.$("#f"), [code, pw, pw2] = ["code", "pw", "pw2"].map(n => app.$(`[name="${n}"]`));
  Object.assign(f, { code, pw, pw2 });
  code.value = "c"; pw.value = "un"; pw2.value = "deux";
  await f.onsubmit({ preventDefault() {}, target: f });
  assertError(app, pw2, "Les deux mots de passe diffèrent");
});

test("deux essais de suite : un seul message sous le champ", async () => {
  const app = open("compose");
  for (let i = 0; i < 2; i++) await app.d.click(app.$('[data-act="mk-reply"]')).done;
  assert.equal(app.d.querySelectorAll(".tw-err").length, 1);
  assert.deepEqual(tokens(app.$("#ref")), ["err-ref"]);
});

test("un rendu garde l'erreur d'un champ encore vide, sans l'annoncer ni prendre le focus ; changer d'écran l'efface", async () => {
  const app = open("queue", state([post()]));
  await app.d.click(app.$('[data-act="validate-at"]')).done;
  await app.d.click(app.$('[data-act="validate-at-go"]')).done;
  app.d._active = null;
  app.render();
  const el = app.$("#at-p1"), box = app.$("#err-at-p1");
  assert.equal(el.getAttribute("aria-invalid"), "true");
  assert.deepEqual(tokens(el), ["err-at-p1"]);
  assert.equal(box.textContent, "Choisissez une date et une heure");
  assert.equal(box.hasAttribute("role"), false, "pas annoncée une seconde fois");
  assert.ok(app.d.activeElement !== el, "le focus n'est pas pris");
  assert.equal(app.$('[data-at="p1"]').classList.contains("hidden"), false, "le champ en erreur reste visible");

  app.location.hash = "#/home"; app.render();
  app.location.hash = "#/queue"; app.render();
  assert.ok(!app.$("#err-at-p1"), "erreur effacée");
});

test("refermer « Choisir l'heure » retire son erreur, et un rendu ne rouvre pas le bloc", async () => {
  const app = open("queue", state([post()])), click = act => app.d.click(app.$(`[data-act="${act}"]`)).done;
  await click("validate-at"); await click("validate-at-go"); await click("validate-at");
  assert.ok(!app.$("#err-at-p1"), "erreur effacée");
  app.render();
  assert.equal(app.$('[data-at="p1"]').classList.contains("hidden"), true);
});

// ---- compteur et repères d'un brouillon, un test par branchement
const wirings = {
  "À valider": async (text) => open("queue", state([post({ text })])),
  "Commentaires": async (text) => open("comments", state([post({ text, campaignId: "c1" })])),
  "Réponses LinkedIn": async (text) => open("replies", state([post({ text, account: "li", kind: "comment" })], [LI])),
  "composeur": async (text) => {
    const p = post({ text });
    const app = open("compose", state(), { api: url => url === "/api/draft" ? [p] : url === "/api/state" ? state([p]) : {} });
    await app.d.click(app.$('[data-act="generate"]')).done;
    return app;
  },
};
for (const [name, mount] of Object.entries(wirings)) {
  const long = name === "Réponses LinkedIn" ? LI_LONG : LONG, max = long.length - 1;
  test(`compteur, ${name} : la limite dépassée s'écrit, se relie au champ et se dit une fois par passage`, async () => {
    const app = await mount("court"), ta = app.$('[data-edit="p1"]'), cnt = app.$("#cnt-p1");
    app.paint();
    assert.equal(cnt.textContent, `5 / ${max}`);
    assert.equal(ta.hasAttribute("aria-invalid"), false);

    app.type(ta, long); app.paint();
    assert.equal(cnt.textContent, `${max + 1} / ${max} · limite dépassée (+1)`);
    assert.ok(cnt.classList.contains("over"));
    assert.equal(ta.getAttribute("aria-invalid"), "true");
    assert.deepEqual(tokens(ta), ["cnt-p1"]);
    assert.equal(app.said(), `Limite dépassée : ${max + 1} caractères sur ${max}`);
    assert.equal(app.$(".ring").getAttribute("aria-hidden"), "true", "l'anneau reste muet");

    // toujours au-dessus : rien de plus à dire
    app.$("#sr-status").textContent = "";
    app.type(ta, long + "y"); app.paint();
    assert.match(cnt.textContent, /limite dépassée \(\+2\)$/);
    assert.equal(app.said(), "");

    app.type(ta, "court"); app.paint();
    assert.equal(ta.hasAttribute("aria-invalid"), false);
    assert.equal(ta.hasAttribute("aria-describedby"), false);
    assert.equal(app.said(), `Limite respectée : 5 caractères sur ${max}`);
  });
}

test("Reddit : la retouche est gardée, sans compteur ni limite", () => {
  const app = open("reddit", state([post({ kind: "reddit_reply", reddit: { sub: "test" } })]), { local: { rdf: "drafts" } });
  const ta = app.$('[data-edit="p1"]');
  app.type(ta, LONG);
  assert.ok(!app.$("#cnt-p1"), "aucun compteur");
  assert.equal(ta.hasAttribute("aria-invalid"), false);
  app.render();
  assert.equal(app.$('[data-edit="p1"]').value, LONG);
});

test("un brouillon déjà trop long est signalé dès l'affichage, sans annonce", () => {
  const app = open("queue", state([post({ text: LONG })])), ta = app.$('[data-edit="p1"]');
  assert.equal(ta.getAttribute("aria-invalid"), "true");
  assert.deepEqual(tokens(ta), ["cnt-p1"]);
  app.render(); app.paint();
  assert.equal(app.said(), "");
});

test("le compteur n'ajoute et ne retire que son identifiant : les autres erreurs du champ restent", () => {
  const app = open("queue", state([post({ text: HOLE, error: "refusé par X" })])), ta = app.$('[data-edit="p1"]');
  ta.id = "txt";
  assert.deepEqual(tokens(ta), ["ph-p1", "perr-p1"]);
  app.setFieldError(ta, "Autre erreur", { focus: false });
  ta.oninput({ target: ta }); // sans la frappe qui efface l'erreur de saisie
  ta.value = HOLE + LONG; ta.oninput({ target: ta });
  assert.deepEqual(tokens(ta).sort(), ["cnt-p1", "err-" + ta.id, "perr-p1", "ph-p1"].sort());
  ta.value = HOLE; ta.oninput({ target: ta });
  assert.deepEqual(tokens(ta).sort(), ["err-" + ta.id, "perr-p1", "ph-p1"].sort());
  assert.equal(ta.getAttribute("aria-invalid"), "true", "une erreur reste");
});

test("repère « À COMPLÉTER » : le champ cesse d'être en erreur dès qu'il est remplacé, et le redevient s'il revient", () => {
  const app = open("queue", state([post({ text: "avant " + HOLE })])), ta = app.$('[data-edit="p1"]'), ph = app.$("#ph-p1");
  assert.equal(ta.getAttribute("aria-invalid"), "true");
  assert.equal(ph.hidden, false);
  app.type(ta, "avant 12 ans");
  assert.equal(ta.hasAttribute("aria-invalid"), false);
  assert.equal(ta.hasAttribute("aria-describedby"), false);
  assert.equal(ph.hidden, true);
  app.type(ta, HOLE + HOLE);
  assert.deepEqual(tokens(ta), ["ph-p1"]);
  assert.equal(ph.hidden, false);
  assert.match(ph.textContent, /2 repère/);
});

test("chaque identifiant de aria-describedby existe, y compris sur un écran en lecture seule", () => {
  const all = [post({ text: HOLE + LONG, error: "refusé" }), post({ id: "p2", status: "scheduled", scheduledAt: "2026-01-02T10:00:00Z", text: HOLE })];
  for (const route of ["queue", "calendar", "home"]) {
    const app = open(route, state(all));
    for (const el of app.d.querySelectorAll("[aria-describedby]")) for (const id of tokens(el)) assert.ok(app.d.getElementById(id), `${route} : ${id}`);
    const ids = app.d.querySelectorAll("[id]").map(e => e.id);
    assert.equal(new Set(ids).size, ids.length, `${route} : identifiants uniques`);
  }
});

// ---- libellés visibles
test("les champs qui n'avaient qu'un nom invisible portent un libellé relié", () => {
  const rd = { ...X, sources: { reddit: { subs: ["test"] } } };
  const want = [
    ["watch", state(), { wacc: "Compte", we: "Fréquence de relevé", wv: "Cible à suivre", iref: "Ajouter un post précis" }],
    ["reddit", state([], [rd]), { "rd-acc": "Compte", "rd-url": "Lien du fil Reddit" }],
    ["replies", state([], [LI]), { "rp-acc": "Compte", "rp-target": "Commentaire reçu", "rp-url": "Lien (facultatif)" }],
    ["settings", state(), { la: "Compte concerné", lt: "Nouvelle leçon" }],
    ["compose", state(), { "acc-compose": "Compte", "brief-compose": "Sujet ou idée de post", ref: "Lien du post X", manual: "Texte du post" }],
    ["queue", state([post()]), { who: "Validé par", "fb-p1": "Demander une retouche", "at-p1": "Date et heure de publication" }],
  ];
  for (const [route, S, fields] of want) {
    const app = open(route, S);
    for (const [id, label] of Object.entries(fields)) {
      const el = app.d.getElementById(id);
      assert.ok(el, `${route} : #${id}`);
      assert.deepEqual(app.d.querySelectorAll(`label[for="${id}"]`).map(l => l.textContent), [label]);
      assert.equal(el.hasAttribute("aria-label"), false, `#${id} : le nom lu est le libellé affiché`);
    }
  }
});

test("composeur : « Type de post » apparaît et disparaît avec son libellé, selon le compte", () => {
  const typed = { name: "typé", handle: "type", postTypes: [{ key: "t", label: "Récit" }] };
  const app = open("compose", state([], [X, typed])), col = () => app.$("#type-compose").closest(".field-col"), acc = app.$("#acc-compose");
  assert.ok(col().classList.contains("hidden"));
  acc.value = "typé"; acc.onchange({ target: acc });
  assert.equal(col().classList.contains("hidden"), false);
  acc.value = "moi"; acc.onchange({ target: acc });
  assert.ok(col().classList.contains("hidden"));
});
