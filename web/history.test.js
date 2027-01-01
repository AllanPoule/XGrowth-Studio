"use strict";
// node --test web/history.test.js : rendu paresseux de l'historique au dépliage et découpe des extrémités communes dans wordDiff.
const test = require("node:test");
const assert = require("node:assert/strict");
const { loadStudio } = require("../scripts/minidom.js");

const makePost = (over = {}) => ({
  id: "p1",
  account: "moi",
  text: "Bonjour nouveau monde clair",
  status: "draft",
  version: 3,
  createdAt: "2026-01-01T10:00:00Z",
  history: [
    { at: "2026-01-01T10:05:00Z", text: "Bonjour premier monde clair", feedback: "plus court" },
    { at: "2026-01-01T10:10:00Z", text: "Bonjour ancien monde clair", feedback: "plus direct" },
  ],
  ...over,
});

function openQueue(posts, { api } = {}) {
  const server = {
    accounts: [{ name: "moi", handle: "moi", timezone: "UTC" }],
    posts,
    items: [],
    learnings: [],
    rules: [],
    log: [],
    calendar: [],
    settings: {},
  };
  const app = loadStudio({
    hash: "#/queue",
    names: ["render", "wordDiff", "historyHTML", "historyItemsHTML"],
    api: api || (async (url, body) => {
      if (url === "/api/state") return structuredClone(server);
      const m = /^\/api\/posts\/([^/]+)\/restore$/.exec(url);
      if (m) {
        const cur = server.posts.find(x => x.id === m[1]);
        const prev = cur.history[body.index];
        cur.history.push({ at: "2026-01-01T10:20:00Z", text: cur.text, feedback: "restauration" });
        cur.text = prev.text;
        cur.version += 1;
        return structuredClone(cur);
      }
      return {};
    }),
  });
  app.setState(structuredClone(server), []);
  app.render();
  const d = app.document;
  return {
    ...app,
    d,
    server,
    $: s => d.querySelector(s),
    $$: s => d.querySelectorAll(s),
    toggle: (el, open) => { el.open = open; d.dispatch(el, "toggle") },
  };
}

test("les cartes repliées omettent <del>, <ins> et les boutons restaurer jusqu'au dépliage", () => {
  const app = openQueue([makePost()]);
  const details = app.$('details[data-history="p1"]');
  assert.ok(details, "<details data-history='p1'> attendu");
  assert.equal(details.querySelector("summary").textContent, "Historique (2 versions)");
  assert.equal(details.querySelectorAll("del").length, 0);
  assert.equal(details.querySelectorAll("ins").length, 0);
  assert.equal(details.querySelectorAll('[data-act="restore"]').length, 0);
  assert.equal(details.dataset.historyLoaded, undefined);

  app.toggle(details, true);
  assert.equal(details.dataset.historyLoaded, "1");
  const buttons = details.querySelectorAll('[data-act="restore"]');
  assert.equal(buttons.length, 2);
  assert.deepEqual(buttons.map(b => b.dataset.idx), ["1", "0"], "versions affichées de la plus récente à la plus ancienne");
  assert.ok(details.querySelectorAll("del").length >= 2);
  assert.ok(details.querySelectorAll("ins").length >= 2);
  assert.match(details.innerHTML, /<del>ancien<\/del><ins>nouveau<\/ins>/);
  assert.match(details.innerHTML, /plus direct/);
  assert.match(details.innerHTML, /plus court/);
});

test("replier puis rouvrir <details> ne duplique pas les versions", () => {
  const app = openQueue([makePost()]);
  const details = app.$('details[data-history="p1"]');

  app.toggle(details, true);
  const firstHTML = details.innerHTML;
  assert.equal(details.querySelectorAll('[data-act="restore"]').length, 2);

  app.toggle(details, false);
  app.toggle(details, true);
  assert.equal(details.querySelectorAll('[data-act="restore"]').length, 2);
  assert.equal(details.innerHTML, firstHTML);
});

test("cliquer sur Restaurer envoie l'indice attendu puis render() réinitialise le panneau", async () => {
  const app = openQueue([makePost()]);
  const details = app.$('details[data-history="p1"]');
  app.toggle(details, true);

  const restoreOldest = details.querySelector('[data-act="restore"][data-idx="0"]');
  assert.ok(restoreOldest);
  await app.d.click(restoreOldest).done;

  const restoreCall = app.calls.find(c => c.url === "/api/posts/p1/restore");
  assert.ok(restoreCall, "appel /restore attendu");
  assert.deepEqual({ ...restoreCall.body }, { index: 0 });

  // render() après restauration recrée un <details> replié avec 3 versions
  const freshDetails = app.$('details[data-history="p1"]');
  assert.ok(freshDetails !== details, "nouveau nœud DOM après render()");
  assert.equal(freshDetails.querySelector("summary").textContent, "Historique (3 versions)");
  assert.equal(freshDetails.querySelectorAll('[data-act="restore"]').length, 0);

  // le dépliage calcule les nouveaux diffs à partir du texte restauré
  app.toggle(freshDetails, true);
  assert.equal(freshDetails.querySelectorAll('[data-act="restore"]').length, 3);
  assert.match(freshDetails.innerHTML, /<del>nouveau<\/del><ins>premier<\/ins>/);
});

test("gardes : post absent, historique vide ou toggle fermé n'ajoutent rien", () => {
  const app = openQueue([makePost({ id: "p1", history: [] })]);
  assert.equal(app.$('details[data-history="p1"]'), null, "aucun <details> quand l'historique est vide");

  const root = app.$("#root");
  root.innerHTML = `<details class="tw-why blk" data-history="inconnu"><summary>Historique (1 version)</summary></details>`
    + `<details class="tw-why blk" data-history="p1"><summary>Historique (1 version)</summary></details>`;

  const missing = root.querySelector('details[data-history="inconnu"]');
  app.toggle(missing, true);
  assert.equal(missing.dataset.historyLoaded, undefined);
  assert.equal(missing.querySelectorAll('[data-act="restore"]').length, 0);

  const emptyHist = root.querySelector('details[data-history="p1"]');
  app.toggle(emptyHist, true);
  assert.equal(emptyHist.dataset.historyLoaded, undefined);
  assert.equal(emptyHist.querySelectorAll('[data-act="restore"]').length, 0);

  // toggle fermé ne charge rien même quand le post a un historique
  const app2 = openQueue([makePost()]);
  const details = app2.$('details[data-history="p1"]');
  app2.toggle(details, false);
  assert.equal(details.dataset.historyLoaded, undefined);
  assert.equal(details.querySelectorAll('[data-act="restore"]').length, 0);
});

test("wordDiff découpe les extrémités communes, échappe le HTML et gère le repli > 250000", () => {
  const app = loadStudio({ names: ["wordDiff"] });
  const { wordDiff } = app;

  // chaînes identiques avec HTML : échappement direct sans <del>/<ins>
  assert.equal(wordDiff("<b>a & b</b>", "<b>a & b</b>"), "&lt;b&gt;a &amp; b&lt;/b&gt;");
  assert.equal(wordDiff("", ""), "");
  assert.equal(wordDiff(null, ""), "");

  // préfixe et suffixe communs avec caractères HTML échappés
  assert.equal(
    wordDiff("<i>début</i> ancien <script>fin</script>", "<i>début</i> nouveau <script>fin</script>"),
    "&lt;i&gt;début&lt;/i&gt; <del>ancien</del><ins>nouveau</ins> &lt;script&gt;fin&lt;/script&gt;"
  );

  // insertion pure et suppression pure au milieu
  assert.equal(wordDiff("un trois", "un deux trois"), "un <ins>deux</ins><ins> </ins>trois");
  assert.equal(wordDiff("un deux trois", "un trois"), "un <del>deux</del><del> </del>trois");

  // repli > 250000 appliqué uniquement au milieu modifié en conservant préfixe et suffixe
  const bigA = Array.from({ length: 300 }, (_, i) => `a${i}`).join(" ");
  const bigB = Array.from({ length: 300 }, (_, i) => `b${i}`).join(" ");
  const out = wordDiff(`PRE <x> ${bigA} <y> SUF`, `PRE <x> ${bigB} <y> SUF`);
  assert.ok(out.startsWith("PRE &lt;x&gt; <del>a0 "), "préfixe conservé et échappé avant le repli");
  assert.ok(out.endsWith(" b299</ins> &lt;y&gt; SUF"), "suffixe conservé et échappé après le repli");
});
