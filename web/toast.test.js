"use strict";
// node web/toast.test.js : la pause au survol / au focus empêche la disparition du toast
const assert = require("node:assert/strict");
const { holdTimer } = require("./toast.js");
const test = (n, f) => { f(); console.log("ok  " + n) };

function setup() {
  const ls = {}, el = { addEventListener: (t, f) => { ls[t] = f } };
  let now = 0, id = 0, pending = null, expired = false;
  const timers = {
    set: (f, ms) => { pending = { id: ++id, at: now + ms, f }; return id },
    clear: i => { if (pending && pending.id === i) pending = null },
  };
  const advance = d => { now += d; if (pending && pending.at <= now) { const p = pending; pending = null; p.f() } };
  holdTimer(el, 1000, () => { expired = true }, timers);
  return { ls, advance, expired: () => expired };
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
