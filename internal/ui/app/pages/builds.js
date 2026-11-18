// The Builds page: runners (with the switch where the hub can switch them), counts, one row per run.
// buildsView is a pure render; buildsPage owns the click handling and the one-second tick for live durations.
import { html, mount } from "../html.js";
import { href } from "../router.js";

const arr = (v) => (Array.isArray(v) ? v : []);
const obj = (v) => (v && typeof v === "object" && !Array.isArray(v) ? v : {});
const str = (v) => (typeof v === "string" || (typeof v === "number" && Number.isFinite(v)) ? String(v) : "");
const pos = (v) => (typeof v === "number" && Number.isFinite(v) && v > 0 ? v : 0);

/** "45s", "3m 05s", "1h 02m" from milliseconds; "" when unknown. */
export function msText(ms) {
  if (typeof ms !== "number" || !Number.isFinite(ms) || ms < 0) return "";
  const s = Math.floor(ms / 1000);
  if (s < 60) return s + "s";
  const m = Math.floor(s / 60);
  if (m < 60) return m + "m " + String(s % 60).padStart(2, "0") + "s";
  return Math.floor(m / 60) + "h " + String(m % 60).padStart(2, "0") + "m";
}

/** Duration of a run from unix-ms start, to updated when finished, to now while it runs. */
export function durText(started, updated, live = false, now = 0) {
  const a = pos(started);
  if (!a) return "";
  const b = live ? pos(now) : pos(updated);
  return b >= a ? msText(b - a) : "";
}

/** "on", "off", "draining" or "error" for a runner the hub can switch; "" for one it cannot. */
export function runnerState(r) {
  r = obj(r);
  if (!r.switch) return "";
  if (r.err) return "error";
  if (r.online && r.draining) return "draining";
  return r.online ? "on" : "off";
}

/** POST a runner command as the old page does. Resolves {ok, err}; never throws. */
export async function postRunner(f, name, action) {
  try {
    const res = await f("/api/runners/" + encodeURIComponent(name) + "/" + action, { method: "POST", headers: { "X-Tyson-Action": "1" } });
    if (res.ok) return { ok: true, err: "" };
    let msg = "";
    try {
      const j = await res.json();
      msg = str(j && j.err);
    } catch (e) { /* no body */ }
    return { ok: false, err: msg || str(res.statusText) || "error " + str(res.status) };
  } catch (e) {
    return { ok: false, err: "hub not reachable" };
  }
}

const STATE_WORD = { running: "running", queued: "queued", ok: "passed", failed: "failed", stopped: "stopped" };
export const stateWord = (s) => STATE_WORD[s] || str(s);

function chip(r, errs) {
  const st = runnerState(r);
  const plain = !r.online ? "offline" : r.busy ? "busy" : "idle";
  const word = st === "draining" ? "off after this job" : st || plain;
  const wait = errs[r.name] === "…";
  const err = str(r.err) || (wait ? "" : str(errs[r.name]));
  const action = st === "draining" ? "cancel-drain" : st === "on" ? "off" : st === "off" || st === "error" ? (r.online ? "off" : "on") : "";
  const label = action === "cancel-drain" ? "Keep on" : action === "off" ? "Off" : "On";
  return html`<span class="rchip runner-${st || plain} ${r.busy ? "busy" : ""}"><span class="rname">${str(r.name)}</span><span class="rstate">${word}</span>${r.switch && r.busy && st !== "draining" ? html`<span class="rbusy">busy</span>` : ""}${err ? html`<span class="rerr" title="${err}">${err}</span>` : ""}${r.switch && action ? html`<button type="button" class="rsw" data-runner="${str(r.name)}" data-action="${action}" ${r.pending || wait ? "disabled" : ""}>${label}</button>` : ""}</span>`;
}

function runRow(r, now) {
  const live = r.state === "running";
  const dur = durText(r.started || r.created, r.updated, live, now);
  const id = str(r.id);
  return html`<a class="brow b-${str(r.state)}" href="${id ? href("build", { id }) : "#/builds"}"><span class="bw"><b>${str(r.workflow)}</b><span class="sc">${str(r.repo)}</span></span><span class="bt">${str(r.title)}</span><span class="bb">${str(r.branch)}</span><span class="br">${str(r.runner) || "—"}</span><span class="bd">${dur}</span><span class="bs s-${str(r.state)}">${stateWord(r.state)}</span></a>`;
}

/** errs: {runnerName: message} from a failed command; now: unix ms. */
export function buildsView(builds, now, errs = {}) {
  const b = obj(builds);
  const runners = arr(b.runners).filter((r) => r && typeof r === "object");
  const runs = arr(b.active).concat(arr(b.history)).filter((r) => r && typeof r === "object");
  const n = (s) => runs.filter((r) => r.state === s).length;
  const online = runners.filter((r) => r.online).length;
  const err = str(b.err);
  return html`<div class="bp">
    <div class="cnts"><span class="cnt"><span class="num">${n("running")}</span><span class="lab">running</span></span><span class="cnt"><span class="num">${n("queued")}</span><span class="lab">queued</span></span><span class="cnt"><span class="num">${n("failed")}</span><span class="lab">failed</span></span><span class="cnt"><span class="num">${online}/${runners.length}</span><span class="lab">runners online</span></span></div>
    ${err ? html`<p class="berr" title="${err}">${err}</p>` : ""}
    ${runners.length ? html`<div class="runners">${runners.map((r) => chip(r, errs))}</div>` : html`<p class="empty">No runners.</p>`}
    ${runs.length ? html`<div class="brows">${runs.map((r) => runRow(r, now))}</div>` : html`<p class="empty">No builds.</p>`}
  </div>`;
}

const inst = new WeakMap();

export function buildsStop(el) {
  const p = inst.get(el);
  if (!p) return;
  p.stop();
  inst.delete(el);
}

/** Fill el with the page. ctx: {state, now, store?, fetch?, confirm?, setInterval?, clearInterval?}. */
export function buildsPage(el, ctx) {
  let p = inst.get(el);
  if (!p) {
    p = { errs: {}, ctx, timer: null };
    const draw = () => mount(el, buildsView(p.ctx.state && p.ctx.state.builds, Date.now(), p.errs));
    const onClick = async (ev) => {
      const btn = ev.target.closest && ev.target.closest("button[data-runner]");
      if (!btn || !el.contains(btn) || btn.disabled) return;
      const name = btn.dataset.runner;
      const action = btn.dataset.action;
      if (!name || !action) return;
      const ask = p.ctx.confirm || (globalThis.confirm ? globalThis.confirm.bind(globalThis) : () => true);
      if (action === "off" && !ask("Turn " + name + " off as a runner?")) return;
      p.errs[name] = "…";
      draw();
      const res = await postRunner(p.ctx.fetch || globalThis.fetch, name, action);
      if (res.ok) delete p.errs[name];
      else p.errs[name] = res.err;
      draw();
      if (p.ctx.store && p.ctx.store.load) p.ctx.store.load();
    };
    el.addEventListener("click", onClick);
    const si = ctx.setInterval || globalThis.setInterval.bind(globalThis);
    const ci = ctx.clearInterval || globalThis.clearInterval.bind(globalThis);
    p.timer = si(() => draw(), 1000);
    p.draw = draw;
    p.stop = () => {
      ci(p.timer);
      el.removeEventListener("click", onClick);
    };
    inst.set(el, p);
    el.dataset.page = "builds";
  }
  p.ctx = ctx;
  p.draw();
}
