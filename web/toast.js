"use strict";
/* XGrowth Studio — minuteur des toasts (aucune dépendance).
   Le toast disparaît après `ms`, sauf tant qu'il est survolé ou qu'il a le focus :
   le minuteur est alors suspendu, puis relancé à la sortie. */
(function (root) {
  function holdTimer(el, ms, onExpire, timers = { set: (f, ms) => setTimeout(f, ms), clear: (t) => clearTimeout(t) }) {
    let timer, hover = false, focus = false;
    const arm = () => { timers.clear(timer); timer = timers.set(onExpire, ms) };
    const upd = () => { if (hover || focus) timers.clear(timer); else arm() };
    el.addEventListener("mouseenter", () => { hover = true; upd() });
    el.addEventListener("mouseleave", () => { hover = false; upd() });
    el.addEventListener("focusin", () => { focus = true; upd() });
    el.addEventListener("focusout", () => { focus = false; upd() });
    arm();
  }
  const api = { holdTimer };
  if (typeof module !== "undefined" && module.exports) module.exports = api; else root.Toast = api;
})(typeof window !== "undefined" ? window : globalThis);
