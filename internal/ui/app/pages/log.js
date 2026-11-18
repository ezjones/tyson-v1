// The Log page: every coordinator line of every loop, Mixed or By project, one repo or all.
// Windowed with list.js; a row links to the loop's step.
import { html, mount } from "../html.js";
import { href } from "../router.js";
import { mountList } from "../list.js";
import { agoText } from "./loops.js";

export const ROW_H = 24;
const str = (v) => (typeof v === "string" || typeof v === "number" ? String(v) : "");
const ok = (e) => e && typeof e === "object";
const byAtDesc = (a, b) => (Number(b.at) || 0) - (Number(a.at) || 0);

export function logRepos(log) {
  return [...new Set((Array.isArray(log) ? log : []).filter(ok).map((e) => str(e.repo)).filter(Boolean))].sort();
}

/** Flat rows: {kind:"line", e} and, in project mode, {kind:"head", repo, n}. Newest first. */
export function logRows(log, { mode, repo }) {
  const es = (Array.isArray(log) ? log : []).filter(ok).filter((e) => !repo || e.repo === repo).slice().sort(byAtDesc);
  if (mode !== "project") return es.map((e) => ({ kind: "line", e }));
  const groups = new Map();
  for (const e of es) {
    const k = str(e.repo);
    if (!groups.has(k)) groups.set(k, []);
    groups.get(k).push(e);
  }
  const out = [];
  for (const k of [...groups.keys()].sort()) {
    out.push({ kind: "head", repo: k, n: groups.get(k).length });
    for (const e of groups.get(k)) out.push({ kind: "line", e });
  }
  return out;
}

function clock(at) {
  if (typeof at !== "number" || !Number.isFinite(at) || at <= 0) return "";
  const d = new Date(at);
  const p = (n) => String(n).padStart(2, "0");
  return p(d.getHours()) + ":" + p(d.getMinutes()) + ":" + p(d.getSeconds());
}

function lineText(e) {
  if (e.marker === "started") return ["started", [str(e.item), str(e.desc)].filter(Boolean).join(" ")].filter(Boolean).join(" ");
  if (e.marker) return [str(e.marker), str(e.item), str(e.what) || str(e.desc), str(e.why), e.mins > 0 ? e.mins + "m" : ""].filter(Boolean).join(" ");
  return str(e.text);
}

export function logRowTpl(e) {
  const to = str(e.loop) && Number.isInteger(e.step) && e.step > 0 ? href("step", { id: e.loop, n: e.step }) : "";
  const body = html`<span class="tm">${clock(e.at)}</span><span class="tg">${str(e.repo)}</span><span class="who">${str(e.who)}</span><span class="tx">${lineText(e)}</span>`;
  return to ? html`<a class="lg" href="${to}">${body}</a>` : html`<div class="lg">${body}</div>`;
}

function rowTpl(r) {
  return r.kind === "head" ? html`<div class="lg head"><b>${r.repo || "unknown"}</b> <span class="tm">${r.n} lines</span></div>` : logRowTpl(r.e);
}

const MODES = [["mixed", "Mixed"], ["project", "By project"]];

export function logControls(state, ui) {
  const repos = logRepos(state && state.log);
  return html`<div class="lctl"><span class="segc">${MODES.map(([k, v]) => html`<button data-lmode="${k}" class="${ui.mode === k ? "on" : ""}">${v}</button>`)}</span>
    <span class="segc"><button data-lrepo="" class="${ui.repo ? "" : "on"}">All</button>${repos.map((r) => html`<button data-lrepo="${r}" class="${ui.repo === r ? "on" : ""}">${r}</button>`)}</span></div>`;
}

/** The whole page as one template (used for tests and as the empty state). */
export function logView(state, ui) {
  const rows = logRows(state && state.log, ui);
  if (!rows.length) return html`<div class="logp">${logControls(state, ui)}<p class="empty">No log lines yet.</p></div>`;
  return html`<div class="logp">${logControls(state, ui)}<div class="logl">${rows.map(rowTpl)}</div></div>`;
}

const UI = { mode: "mixed", repo: "" };
const inst = new WeakMap();

/** Fill el with the page; later calls update the list in place so scrolling is kept. */
export function logPage(el, ctx) {
  let p = inst.get(el);
  if (!p || el.dataset.page !== "log") {
    mount(el, html`<div class="logp"><div class="lctl"></div><p class="empty" hidden>No log lines yet.</p><div class="logl"></div></div>`);
    el.dataset.page = "log";
    const ctl = el.querySelector(".lctl"), empty = el.querySelector(".empty"), box = el.querySelector(".logl");
    p = { ctl, empty, box, list: mountList(box, { rowH: ROW_H, render: rowTpl }), state: null };
    el.addEventListener("click", (ev) => {
      const b = ev.target.closest && ev.target.closest("button");
      if (!b || !el.contains(b)) return;
      if (b.dataset.lmode !== undefined) UI.mode = b.dataset.lmode === "project" ? "project" : "mixed";
      else if (b.dataset.lrepo !== undefined) UI.repo = b.dataset.lrepo;
      else return;
      draw(p);
    });
    inst.set(el, p);
  }
  p.state = ctx.state;
  draw(p);
}

function draw(p) {
  const rows = logRows(p.state && p.state.log, UI);
  mount(p.ctl, logControls(p.state, UI));
  p.empty.hidden = rows.length > 0;
  p.box.hidden = rows.length === 0;
  p.list.set(rows);
}
