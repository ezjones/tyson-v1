// The Loops page: counts, then one row per loop, the ones that need you first.
import { html, mount } from "../html.js";
import { href } from "../router.js";

export const ORDER = ["needs-you", "crashed", "running", "waiting", "done", "stopped"];
const LABEL = { "needs-you": "need you", crashed: "crashed", running: "running", waiting: "waiting", done: "done", stopped: "stopped" };
const rank = (s) => {
  const i = ORDER.indexOf(s);
  return i < 0 ? ORDER.length : i;
};
const arr = (v) => (Array.isArray(v) ? v : []);
const str = (v) => (typeof v === "string" || typeof v === "number" ? String(v) : "");

/** A new array, needs-you first; order within a state is kept. */
export function sortLoops(loops) {
  return arr(loops).filter((l) => l && typeof l === "object").map((l, i) => [l, i])
    .sort((a, b) => rank(a[0].state) - rank(b[0].state) || a[1] - b[1]).map((p) => p[0]);
}

/** "5m", "2h 05m" from a minutes count; "" when unknown. */
export function agoText(ms, now) {
  if (typeof ms !== "number" || !Number.isFinite(ms) || ms <= 0 || !Number.isFinite(now)) return "";
  const m = Math.max(0, Math.round((now - ms) / 60000));
  return m < 60 ? m + "m" : Math.floor(m / 60) + "h " + String(m % 60).padStart(2, "0") + "m";
}

/** The plain-text model of one row. */
export function loopRow(l, now) {
  const steps = arr(l.steps);
  const last = steps.length ? steps[steps.length - 1] : null;
  const stage = l.stage && typeof l.stage === "object" ? l.stage : {};
  return {
    id: str(l.id),
    state: str(l.state),
    repo: str(l.repo),
    scope: str(l.scope),
    role: str(stage.who) || str(l.state),
    item: str(l.item),
    title: str(l.title) || str(last && last.what),
    step: l.step > 0 ? "step " + l.step : "",
    doing: str(stage.doing) || str(l.ask) || str(l.note) || str(l.phase),
    since: agoText(l.since, now),
  };
}

export function loopsView(state, now) {
  const loops = sortLoops(state && state.loops);
  const n = (s) => loops.filter((l) => l.state === s).length;
  if (!loops.length) return html`<div class="lp"><p class="empty">No loops yet. Start one with tyson start.</p></div>`;
  return html`<div class="lp">
    <div class="cnts">${ORDER.map((s) => html`<span class="cnt s-${s}"><span class="num">${n(s)}</span><span class="lab">${LABEL[s]}</span></span>`)}</div>
    <div class="lrows">${loops.map((l) => {
      const r = loopRow(l, now);
      return html`<a class="lrow s-${r.state}" href="${r.id ? href("loop", { id: r.id }) : "#/loops"}"><span class="lic"></span><span class="lw"><b>${r.repo}</b><span class="sc">${r.scope}</span><span class="role">${r.role}</span></span><span class="lt"><span class="l1">${r.item} <span class="ti">${r.title}</span></span><span class="ph">${r.step} ${r.doing}</span></span><span class="lag">${r.since}</span></a>`;
    })}</div>
    <p class="more"><a href="#/log">Open the log</a></p>
  </div>`;
}

/** Fill el with the page. */
export function loopsPage(el, ctx) {
  mount(el, loopsView(ctx.state, ctx.now));
  el.dataset.page = "loops";
}
