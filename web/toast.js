"use strict";
/* XGrowth Studio — minuteur des toasts (aucune dépendance).
   Le toast disparaît après `ms`, sauf tant qu'il est survolé ou qu'il a le focus :
   le minuteur est alors suspendu, puis relancé à la sortie. */
(function (root) {
  function holdTimer(el, ms, onExpire, timers = { set: (f, ms) => setTimeout(f, ms), clear: (t) => clearTimeout(t) }) {
    let timer, hover = false, focus = false, canceled = false;
    const arm = () => { if (canceled) return; timers.clear(timer); timer = timers.set(onExpire, ms) };
    const upd = () => { if (canceled || hover || focus) timers.clear(timer); else arm() };
    const onEnter = () => { hover = true; upd() };
    const onLeave = () => { hover = false; upd() };
    const onFocusIn = () => { focus = true; upd() };
    const onFocusOut = () => { focus = false; upd() };
    el.addEventListener("mouseenter", onEnter);
    el.addEventListener("mouseleave", onLeave);
    el.addEventListener("focusin", onFocusIn);
    el.addEventListener("focusout", onFocusOut);
    arm();
    return function cancel() {
      if (canceled) return;
      canceled = true;
      timers.clear(timer);
      timer = undefined;
      if (el.removeEventListener) {
        el.removeEventListener("mouseenter", onEnter);
        el.removeEventListener("mouseleave", onLeave);
        el.removeEventListener("focusin", onFocusIn);
        el.removeEventListener("focusout", onFocusOut);
      }
    };
  }
  const api = { holdTimer };
  if (typeof module !== "undefined" && module.exports) module.exports = api; else root.Toast = api;
})(typeof window !== "undefined" ? window : globalThis);
