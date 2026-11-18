// Loop detail: #/loops/<id> (live) and #/loops/<id>/step/<n> (replay of an earlier step).
// Header, the film strip of steps, "Inside this step" (agents) and the feed.
// createDetail owns the fetching (injectable fetch and timers); detailView is a pure render.
import { html, mount, attrURL } from "../html.js";
import { href } from "../router.js";

export const PER_PAGE = 8;
export const DEBOUNCE_MS = 1000;
const arr = (v) => (Array.isArray(v) ? v : []);
const obj = (v) => (v && typeof v === "object" && !Array.isArray(v) ? v : {});
const str = (v) => (typeof v === "string" || (typeof v === "number" && Number.isFinite(v)) ? String(v) : "");
const num = (v) => (typeof v === "number" && Number.isFinite(v) ? v : null);
const money = (v) => (num(v) === null ? "" : "$" + v.toFixed(2));
const mins = (v) => (num(v) === null ? "" : v + "m");

/** The film strip page for a step: {page, pages} are 1-based, tiles are the steps on that page. */
export function filmPage(steps, sel, page) {
  const all = arr(steps).filter((s) => s && typeof s === "object" && Number.isInteger(s.n));
  const pages = Math.max(1, Math.ceil(all.length / PER_PAGE));
  let p = Number.isInteger(page) ? page : null;
  if (p === null) {
    const i = all.findIndex((s) => s.n === sel);
    p = i < 0 ? pages : Math.floor(i / PER_PAGE) + 1;
  }
  p = Math.min(pages, Math.max(1, p));
  return { page: p, pages, tiles: all.slice((p - 1) * PER_PAGE, p * PER_PAGE) };
}

const END = { ok: "e-ok", live: "e-live", running: "e-live", wait: "e-wait", waits: "e-wait", stop: "e-stop", stopped: "e-stop", skip: "e-skip" };
const endCls = (e) => END[e] || "e-fail";
const endWord = (e) => ({ ok: "done", live: "live", running: "live", cut: "cut short", blocked: "blocked" })[e] || str(e);

function strip(d, sel, page) {
  const f = filmPage(d.steps, sel, page);
  if (!f.tiles.length) return html`<p class="empty">No steps yet.</p>`;
  const cur = num(d.step);
  const tile = (s) => html`<a class="ftile ${endCls(s.end)} ${s.n === sel ? "on" : ""}" data-step="${s.n}" href="${s.n === cur && d.id ? href("loop", { id: d.id }) : href("step", { id: str(d.id), n: s.n })}" title="${str(s.what)}"><span class="n">${s.n}</span><span class="m">${[mins(s.mins), money(s.cost), endWord(s.end)].filter(Boolean).join(" · ")}</span><span class="m">${str(s.item)}</span><span class="m w">${str(s.what)}</span></a>`;
  return html`<div class="fs"><button class="arrow l" data-page="${f.page - 1}" aria-label="Earlier steps" ${f.page <= 1 ? "disabled" : ""}><i></i></button><div class="fwin"><div class="fstrip">${f.tiles.map(tile)}</div></div><button class="arrow r" data-page="${f.page + 1}" aria-label="Later steps" ${f.page >= f.pages ? "disabled" : ""}><i></i></button></div><p class="fpg">page ${f.page} of ${f.pages}</p>`;
}

function head(d) {
  const is = obj(d.issue);
  const url = str(is.url) ? attrURL(is.url) : "#";
  const facts = [["run", str(d.run)], ["up", str(d.up)], ["step", d.step > 0 ? d.step : ""], ["cost", money(d.cost)], ["restarts", num(d.restarts) === null ? "" : d.restarts]]
    .filter((f) => f[1] !== "");
  const say = str(d.ask) || str(d.note);
  return html`<div class="dh">
    <div class="d1"><b class="rp">${str(d.repo)}</b><span class="sc">${str(d.scope)}</span><span class="st s-${str(d.state)}">${str(d.state)}</span></div>
    <div class="dfacts">${facts.map((f) => html`<span><b>${f[1]}</b><i>${f[0]}</i></span>`)}</div>
    ${say ? html`<p class="dsay">${say}</p>` : ""}
    <p class="dis">${str(is.ref) || str(d.item) ? html`<a class="ref" href="${url}" target="_blank" rel="noopener">${str(is.ref) || str(d.item)}</a>` : ""} <span class="ti">${str(is.title) || str(d.title)}</span>${str(is.plan) ? html` <span class="plan">plan: ${str(is.plan)}</span>` : ""}</p>
  </div>`;
}

function agents(d) {
  const as = arr(d.agents).filter((a) => a && typeof a === "object");
  if (!as.length) return html`<p class="empty">No agents in this step.</p>`;
  return html`<div class="ags">${as.map((a) => html`<div class="ag s-${str(a.state)}"><b class="who">${str(a.who)}</b><span class="mo">${str(a.model)}</span><span class="dg">${str(a.doing)}</span><span class="mt">${[mins(a.mins), num(a.tools) === null ? "" : a.tools + " tools", money(a.cost), str(a.under) ? "under " + str(a.under) : ""].filter(Boolean).join(" · ")}</span></div>`)}</div>`;
}

function feed(d, replay) {
  const rows = arr(d.feed).filter(Array.isArray);
  if (!rows.length) return html`<p class="empty">${replay ? "no replay kept" : "no lines yet"}</p>`;
  return html`<div class="feed2">${rows.map((r) => html`<div><span class="tm">${str(r[0])}</span><span class="who">${str(r[1])}</span><span class="${str(r[2]) === "tool" ? "tool" : "kd"}">${str(r[2])}</span><span class="tx">${str(r[3])}</span></div>`)}</div>`;
}

/** ui: {sel: step number or null for the current step, page: 1-based or undefined}. */
export function detailView(data, ui = {}) {
  const d = obj(data);
  if (!d.id && !arr(d.steps).length) return html`<div class="dtl"><p class="empty">Nothing to show for this loop yet.</p></div>`;
  const replay = Number.isInteger(ui.sel) && ui.sel > 0 && ui.sel !== d.step;
  const sel = Number.isInteger(ui.sel) && ui.sel > 0 ? ui.sel : num(d.stepN) || num(d.step);
  return html`<div class="dtl">
    ${head(d)}
    ${replay ? html`<p class="dback"><a href="${href("loop", { id: str(d.id) })}">Back to live</a></p>` : ""}
    <h3 class="dsec">Steps</h3>${strip(d, sel, ui.page)}
    <h3 class="dsec">Inside this step</h3>${agents(d)}
    <h3 class="dsec">${replay ? "Replay" : "Live"}</h3>${feed(d, replay)}
  </div>`;
}

/** The fetching side. n is a step number for a replay, null for the live page. */
export function createDetail({ id, n = null, fetch: f = globalThis.fetch, setTimeout: st = globalThis.setTimeout.bind(globalThis), clearTimeout: ct = globalThis.clearTimeout.bind(globalThis), onData = () => {} }) {
  const url = "/api/loops/" + encodeURIComponent(id) + (n === null ? "" : "?step=" + n);
  let timer = null;
  let pending = Promise.resolve();
  let stopped = false;
  const self = {
    data: null,
    load() {
      pending = (async () => {
        try {
          const r = await f(url);
          if (!r.ok) return;
          const j = await r.json();
          if (!stopped && j && typeof j === "object") {
            self.data = j;
            onData(j);
          }
        } catch (e) { /* keep what we have */ }
      })();
      return pending;
    },
    /** An SSE event: the current step re-fetches once, a second after the last step/loop event of this loop. */
    event(type, loop) {
      if (n !== null || stopped || (type !== "step" && type !== "loop") || loop !== id) return;
      if (timer !== null) ct(timer);
      timer = st(() => { timer = null; self.load(); }, DEBOUNCE_MS);
    },
    settled: () => pending,
    stop() {
      stopped = true;
      if (timer !== null) ct(timer);
      timer = null;
    },
  };
  return self;
}

const inst = new WeakMap();

export function detailStop(el) {
  const p = inst.get(el);
  if (!p) return;
  p.stop();
  inst.delete(el);
}

/** Fill el with the page. ctx: {route, state, store?, fetch?}. Later calls with the same route only redraw. */
export function detailPage(el, ctx) {
  const { id, n = null } = ctx.route.params;
  let p = inst.get(el);
  if (p && (p.id !== id || p.n !== n)) {
    detailStop(el);
    p = null;
  }
  if (!p) {
    const doc = el.ownerDocument;
    p = { id, n, page: undefined, ctl: null };
    const draw = () => {
      mount(el, detailView(p.ctl.data, { sel: n, page: p.page }));
    };
    p.ctl = createDetail({ id, n, fetch: ctx.fetch, onData: draw });
    const off = ctx.store && ctx.store.onEvent ? ctx.store.onEvent((type, loop) => p.ctl.event(type, loop)) : null;
    const go = (page) => { p.page = page; draw(); };
    const onClick = (ev) => {
      const b = ev.target.closest && ev.target.closest("button[data-page]");
      if (b && el.contains(b) && !b.disabled) go(parseInt(b.dataset.page, 10));
    };
    const onKey = (ev) => {
      if (ev.key !== "ArrowLeft" && ev.key !== "ArrowRight") return;
      const t = ev.target && ev.target.tagName;
      if (t === "INPUT" || t === "TEXTAREA" || t === "SELECT") return;
      const f = filmPage(p.ctl.data && p.ctl.data.steps, n === null ? (p.ctl.data && p.ctl.data.step) : n, p.page);
      go(f.page + (ev.key === "ArrowLeft" ? -1 : 1));
    };
    el.addEventListener("click", onClick);
    if (doc) doc.addEventListener("keydown", onKey);
    p.draw = draw;
    p.stop = () => {
      p.ctl.stop();
      if (off) off();
      el.removeEventListener("click", onClick);
      if (doc) doc.removeEventListener("keydown", onKey);
    };
    inst.set(el, p);
    el.dataset.page = "detail";
    p.ctl.load();
  }
  p.draw();
}
