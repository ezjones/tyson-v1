// The intro splash: real counts from the store (loops running, items needing you) on the first load of a
// session, or nothing. If the store has not loaded within 1 s it is skipped. No number is written here.
import { html, mount } from "./html.js";

export const SPLASH_WAIT_MS = 1000;
export const SPLASH_SHOW_MS = 1400;
const SEEN = "tyson-splash";

const rows = (v) => (Array.isArray(v) ? v : []);

/** {running, needs}: running loops and loops plus issues waiting on you. */
export function splashCounts(state) {
  const s = state && typeof state === "object" ? state : {};
  const n = s.needs && typeof s.needs === "object" ? s.needs : {};
  return {
    running: rows(s.loops).filter((l) => l && l.state === "running").length,
    needs: rows(n.loops).length + rows(n.issues).length,
  };
}

export function splashView(state) {
  const c = splashCounts(state);
  return html`<div class="sp-mark">TYSON//OS</div><div class="sp-line"><b>${c.running}</b> loops running</div><div class="sp-line"><b>${c.needs}</b> need you</div>`;
}

/** Show the splash once per session after the store's first notification; skip it when that takes over 1 s. */
export function introSplash({ doc, win, store, session }) {
  try {
    if (session.getItem(SEEN)) return;
    session.setItem(SEEN, "1");
  } catch (e) { return; }
  let done = false;
  let unsub = () => {};
  const finish = () => { done = true; unsub(); };
  const timer = win.setTimeout(finish, SPLASH_WAIT_MS);
  unsub = store.subscribe((state) => {
    if (done) return;
    finish();
    if (win.clearTimeout) win.clearTimeout(timer);
    const el = doc.createElement("div");
    el.className = "splash";
    el.setAttribute("aria-hidden", "true");
    mount(el, splashView(state));
    doc.body.appendChild(el);
    win.setTimeout(() => el.remove(), SPLASH_SHOW_MS);
  });
}
