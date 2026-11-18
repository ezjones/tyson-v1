// The Home page: the five-number readout, Needs you, and the right pane (Loops and Builds).
// homeModel and homeView are pure; homePage owns the "+N more" clicks. The 3D slots are still-frame
// scenes are drawn by home-scenes.js into the [data-scene] slots.
import { html, mount } from "../html.js";
import { scenesAttach, scenesStop } from "./home-scenes.js";
import { href } from "../router.js";

const PER_GROUP = 3;
const BUILDS_SHOWN = 5;
const RAN_SHOWN = 8;
const WEEK = 7 * 86400000;
const arr = (v) => (Array.isArray(v) ? v : []);
const obj = (v) => (v && typeof v === "object" && !Array.isArray(v) ? v : {});
const str = (v) => (typeof v === "string" || (typeof v === "number" && Number.isFinite(v)) ? String(v) : "");
const num = (v) => (typeof v === "number" && Number.isFinite(v) ? v : 0);
const rows = (v) => arr(v).filter((x) => x && typeof x === "object");
const httpURL = (u) => (typeof u === "string" && /^https?:\/\/[^/\s\\\u0000-\u001f]/i.test(u.trim()) ? u.trim() : "");

/** The one line a loop says now: what it asks, its note, its last step, its phase. */
export function sayLine(l) {
  const steps = rows(l.steps);
  const last = steps.length ? steps[steps.length - 1] : null;
  return str(l.ask) || str(l.note) || str(last && last.what) || str(l.phase);
}

/** Agents working: working agents of running loops; a running loop with a staged role and no agent list counts one. */
function agentsWorking(l) {
  const as = rows(l.agents);
  if (as.length) return as.filter((a) => a.state === "working").length;
  return str(obj(l.stage).who) ? 1 : 0;
}

/** {running, agents, busy, total, left, closed7} from the store. */
export function homeModel(state, now) {
  const s = obj(state);
  const loops = rows(s.loops);
  const live = loops.filter((l) => l.state === "running");
  const runners = rows(obj(s.builds).runners);
  const items = rows(obj(s.board).items);
  const t = Number.isFinite(now) ? now : 0;
  return {
    running: live.length,
    agents: live.reduce((n, l) => n + agentsWorking(l), 0),
    busy: runners.filter((r) => r.busy).length,
    total: runners.length,
    left: items.filter((it) => it.state === "OPEN" && it.status !== "Done").length,
    closed7: items.filter((it) => num(it.closed) > 0 && t - it.closed >= 0 && t - it.closed <= WEEK).length,
  };
}

function readout(m) {
  const cell = (n, lab) => html`<span class="cnt"><span class="num">${n}</span><span class="lab">${lab}</span></span>`;
  return html`<div class="cnts hr">${cell(m.running, "loops running")}${cell(m.agents, "agents working")}${cell(m.busy + "/" + m.total, "runners busy")}${cell(m.left, "issues left")}${cell(m.closed7, "closed in 7 days")}</div>`;
}

function needLoop(l) {
  const id = str(l.id);
  const crashed = l.state === "crashed";
  const body = html`<b>${str(l.repo)}</b> <span class="mono">${str(l.item)}</span> <span class="ti">${str(l.title)}</span><span class="say">${str(l.ask) || str(l.note)}</span>`;
  return html`<a class="nd ${crashed ? "crashed" : "needs"}" href="${id ? href("loop", { id }) : "#/loops"}"><span class="tag">${crashed ? "crashed" : "needs you"}</span>${body}</a>`;
}

function needIssue(i) {
  const url = httpURL(i.url);
  const n = num(i.number);
  const body = html`<b>${str(i.repo)}</b> <span class="mono">${n > 0 ? "#" + n : ""}</span> <span class="ti">${str(i.title)}</span>`;
  return url ? html`<a class="nd issue" href="${url}" target="_blank" rel="noopener"><span class="tag">waiting</span>${body}</a>`
    : html`<span class="nd issue"><span class="tag">waiting</span>${body}</span>`;
}

function group(title, list, draw, key, open) {
  if (!list.length) return html``;
  const shown = open ? list : list.slice(0, PER_GROUP);
  const rest = list.length - shown.length;
  return html`<div class="ng"><h3>${title}</h3>${shown.map(draw)}${rest > 0 ? html`<button type="button" class="nmore" data-more="${key}">+${rest} more</button>` : ""}</div>`;
}

function needsSection(needs, ui) {
  const n = obj(needs);
  const ls = rows(n.loops), is = rows(n.issues);
  const more = obj(ui.more);
  return html`<section class="hs hneeds"><h2>Needs you</h2>${ls.length || is.length
    ? html`${group("Loops", ls, needLoop, "loops", !!more.loops)}${group("Issues", is, needIssue, "issues", !!more.issues)}`
    : html`<p class="empty">Nothing needs you.</p>`}</section>`;
}

function loopLine(l) {
  const id = str(l.id);
  const say = sayLine(l);
  return html`<a class="hl s-${str(l.state)}" href="${id ? href("loop", { id }) : "#/loops"}"><span class="l1"><b>${str(l.repo)}</b> <span class="mono">${str(l.item)}</span> <span class="ti">${str(l.title)}</span></span>${say ? html`<span class="say">${say}</span>` : ""}</a>`;
}

function loopGroup(title, list) {
  return list.length ? html`<div class="ng"><h3>${title}</h3>${list.map(loopLine)}</div>` : html``;
}

function loopsPane(state) {
  const loops = rows(obj(state).loops);
  const by = (f) => loops.filter((l) => f(l.state));
  const running = by((s) => s === "running"), wait = by((s) => s === "needs-you" || s === "crashed");
  const ran = by((s) => s === "done" || s === "stopped" || s === "waiting").slice(0, RAN_SHOWN);
  return html`<section class="hs hloops"><h2><a href="#/loops">Loops</a></h2>
    <div class="still" data-scene="loops" aria-hidden="true"></div>
    ${running.length || wait.length || ran.length
      ? html`${loopGroup("Running", running)}${loopGroup("Waiting on you", wait)}${loopGroup("Ran before", ran)}`
      : html`<p class="empty">No loops yet.</p>`}</section>`;
}

function buildLine(r) {
  const id = str(r.id);
  return html`<a class="hb b-${str(r.state)}" href="${id ? href("build", { id }) : "#/builds"}"><b>${str(r.workflow)}</b> <span class="sc">${str(r.repo)}</span> <span class="ti">${str(r.title)}</span> <span class="bs s-${str(r.state)}">${str(r.state)}</span></a>`;
}

function buildsPane(builds) {
  const b = obj(builds);
  const active = rows(b.active), last = rows(b.history).slice(0, BUILDS_SHOWN);
  return html`<section class="hs hbuilds"><h2><a href="#/builds">Builds</a></h2>
    <div class="still" data-scene="builds" aria-hidden="true"></div>
    ${active.length || last.length
      ? html`${active.length ? html`<div class="ng"><h3>Running</h3>${active.map(buildLine)}</div>` : ""}${last.length ? html`<div class="ng"><h3>Last ${BUILDS_SHOWN}</h3>${last.map(buildLine)}</div>` : ""}`
      : html`<p class="empty">No builds.</p>`}</section>`;
}

/** The whole page. ui: {more: {loops, issues}} are the expanded Needs groups. */
export function homeView(state, now, ui = {}) {
  const s = obj(state);
  return html`<div class="home">
    <div class="hl-main">
      <div class="still hero" data-scene="fleet" aria-hidden="true"></div>
      ${readout(homeModel(s, now))}
      ${needsSection(s.needs, obj(ui))}
    </div>
    <div class="hl-side">${loopsPane(s)}${buildsPane(s.builds)}</div>
  </div>`;
}

const inst = new WeakMap();

/** Fill el with the page. ctx: {state, now}. */
export function homePage(el, ctx) {
  let p = inst.get(el);
  if (!p) {
    p = { ctx, ui: { more: {} } };
    p.draw = () => {
      mount(el, homeView(p.ctx.state, Date.now(), p.ui));
      if (el.ownerDocument) scenesAttach(el, p.ctx.state);
    };
    el.addEventListener("click", (ev) => {
      const b = ev.target.closest && ev.target.closest("button[data-more]");
      if (!b || !el.contains(b)) return;
      const k = b.dataset.more;
      if (k !== "loops" && k !== "issues") return;
      p.ui = { more: { ...p.ui.more, [k]: true } };
      p.draw();
    });
    inst.set(el, p);
    el.dataset.page = "home";
  }
  p.ctx = ctx;
  p.draw();
}

/** The page is leaving: free its scenes. */
export function homeStop(el) {
  if (el && el.ownerDocument) scenesStop(el);
}
