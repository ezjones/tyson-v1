// Injected into every page of a parity run (Playwright addInitScript), after page.clock.install, so the
// timers used here are the fake ones. It makes a run repeatable:
//  - Math.random is seeded (mulberry32, seed 1);
//  - performance.now() is the fake Date.now() minus window.__PARITY_BASE (the harness sets it to SNAP.at, the
//    instant the clock is paused at). The clock library's own performance.now starts at a few real
//    milliseconds, which moves the animation-frame grid between runs. Init scripts run before the clock is
//    paused, when Date.now() still moves with real time, so nothing here reads the time or sets a timer
//    until page scripts run.
//  - requestAnimationFrame is a queue flushed by a fake timer on an exact 16 ms grid, called with that time;
//  - on every frame each CSS/Web animation and transition is paused the first time it is seen (its birth is
//    the fake time) and its currentTime is set to the fake time elapsed since, so animations move only when
//    the harness advances the fake clock.
(() => {
  let s = 1;
  Math.random = () => {
    s = (s + 0x6d2b79f5) | 0;
    let t = Math.imul(s ^ (s >>> 15), 1 | s);
    t = (t + Math.imul(t ^ (t >>> 7), 61 | t)) ^ t;
    return ((t ^ (t >>> 14)) >>> 0) / 4294967296;
  };
  const base = window.__PARITY_BASE;
  const now = () => Date.now() - base;
  performance.now = now;
  const FRAME = window.__PARITY_FRAME || 16;
  let queue = [], next = 1, armed = false;
  const flush = () => {
    armed = false;
    const q = queue;
    queue = [];
    const t = now();
    for (const [, cb] of q) {
      try { cb(t); } catch (e) { setTimeout(() => { throw e; }, 0); }
    }
  };
  window.requestAnimationFrame = (cb) => {
    const id = next++;
    queue.push([id, cb]);
    if (!armed) {
      armed = true;
      setTimeout(flush, FRAME - (((now() % FRAME) + FRAME) % FRAME));
    }
    return id;
  };
  window.cancelAnimationFrame = (id) => { queue = queue.filter((e) => e[0] !== id); };
  const born = new WeakMap();
  const sweep = () => {
    const t = now();
    for (const a of document.getAnimations()) {
      if (!born.has(a)) {
        born.set(a, t);
        a.pause();
      }
      a.currentTime = t - born.get(a);
    }
  };
  // The harness calls this just before a screenshot: an animation started by a timer since the last frame
  // is paused now, not left running on real time.
  window.__paritySweep = sweep;
  const tick = () => {
    sweep();
    window.requestAnimationFrame(tick);
  };
  document.addEventListener("DOMContentLoaded", () => window.requestAnimationFrame(tick));
  // The fake clock is paused while the page loads, so rAF never fires and a CSS animation that starts then
  // would run on real time and, if the load is slow, finish (and vanish) before its first sweep. A
  // DOM-change observer (real-time microtask) pauses every new animation at birth instead.
  document.addEventListener("DOMContentLoaded", () => new MutationObserver(sweep).observe(document.documentElement, { subtree: true, childList: true, attributes: true }));
})();
