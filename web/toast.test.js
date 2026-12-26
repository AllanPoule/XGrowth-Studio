"use strict";
// node web/toast.test.js : la pause au survol / au focus empêche la disparition du toast
const assert = require("node:assert/strict");
const { holdTimer } = require("./toast.js");
const test = (n, f) => { f(); console.log("ok  " + n) };

function setup() {
  const ls = {}, removed = [];
  const el = {
    addEventListener: (t, f) => { ls[t] = f },
    removeEventListener: (t, f) => { if (ls[t] === f) { delete ls[t]; removed.push(t) } },
  };
  let now = 0, id = 0, pending = null, expired = false;
  const timers = {
    set: (f, ms) => { pending = { id: ++id, at: now + ms, f }; return id },
    clear: i => { if (pending && pending.id === i) pending = null },
  };
  const advance = d => { now += d; if (pending && pending.at <= now) { const p = pending; pending = null; p.f() } };
  const cancel = holdTimer(el, 1000, () => { expired = true }, timers);
  return { ls, removed, advance, cancel, expired: () => expired, pending: () => pending };
}

test("sans interaction, le toast expire", () => {
  const t = setup(); t.advance(1000); assert.equal(t.expired(), true);
});
test("survol : le toast ne disparaît pas, puis expire après la sortie", () => {
  const t = setup(); t.ls.mouseenter(); t.advance(60000); assert.equal(t.expired(), false);
  t.ls.mouseleave(); t.advance(999); assert.equal(t.expired(), false); t.advance(1); assert.equal(t.expired(), true);
});
test("focus : le toast reste tant qu'il a le focus", () => {
  const t = setup(); t.ls.focusin(); t.advance(60000); assert.equal(t.expired(), false);
  t.ls.focusout(); t.advance(1000); assert.equal(t.expired(), true);
});
test("survol puis focus : reste tant que l'un des deux tient", () => {
  const t = setup(); t.ls.mouseenter(); t.ls.focusin(); t.ls.mouseleave(); t.advance(5000); assert.equal(t.expired(), false);
});
test("annulation manuelle : cancel() efface immédiatement le minuteur et détache les écouteurs", () => {
  const t = setup();
  assert.equal(typeof t.cancel, "function");
  assert.ok(t.pending() !== null);
  t.cancel();
  assert.equal(t.pending(), null);
  t.advance(60000);
  assert.equal(t.expired(), false);
  assert.deepEqual(t.removed.sort(), ["focusin", "focusout", "mouseenter", "mouseleave"]);
  // Un second appel reste sans effet
  t.cancel();
  assert.equal(t.expired(), false);
});
test("annulation pendant le focus : un focusout tardif ne relance pas le minuteur", () => {
  const ls = {};
  const el = { addEventListener: (t, f) => { ls[t] = f } };
  let now = 0, id = 0, pending = null, expired = false;
  const timers = {
    set: (f, ms) => { pending = { id: ++id, at: now + ms, f }; return id },
    clear: i => { if (pending && pending.id === i) pending = null },
  };
  const cancel = holdTimer(el, 1000, () => { expired = true }, timers);
  ls.focusin();
  cancel();
  ls.focusout();
  assert.equal(pending, null);
  assert.equal(expired, false);
});

// Régression « Illegal invocation » : le navigateur lève si setTimeout/clearTimeout sont appelés avec this = autre chose que window.
// On remplace les globaux par de faux timers qui lèvent dans ce cas (undefined = appel nu, accepté comme dans un navigateur).
test("minuteurs par défaut : appelés sans this lié à l'objet timers (pas d'Illegal invocation)", () => {
  const realSet = globalThis.setTimeout, realClear = globalThis.clearTimeout;
  const check = function (self) { if (self !== undefined && self !== globalThis) throw new TypeError("Illegal invocation") };
  const calls = []; let expire = null;
  globalThis.setTimeout = function (f, ms) { check(this); calls.push(["set", ms]); expire = f; return 7 };
  globalThis.clearTimeout = function (t) { check(this); calls.push(["clear", t]) };
  try {
    const ls = {}, el = { addEventListener: (t, f) => { ls[t] = f } };
    let expired = false;
    holdTimer(el, 1000, () => { expired = true });
    ls.mouseenter(); ls.mouseleave(); ls.focusin(); ls.focusout();
    assert.ok(calls.some(c => c[0] === "set" && c[1] === 1000));
    expire(); assert.equal(expired, true);
  } finally { globalThis.setTimeout = realSet; globalThis.clearTimeout = realClear }
});
