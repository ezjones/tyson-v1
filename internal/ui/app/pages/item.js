// Item detail #/backlog/<board>/<number>: the body as light markdown, labels, dates, a link to GitHub.
// Move buttons: optimistic, rolled back with an in-place error when the hub refuses (POST /api/board/move).
import { html, mount } from "../html.js";
import { md, httpURL } from "../md.js";

const arr = (v) => (Array.isArray(v) ? v : []);
const obj = (v) => (v && typeof v === "object" && !Array.isArray(v) ? v : {});
const str = (v) => (typeof v === "string" || (typeof v === "number" && Number.isFinite(v)) ? String(v) : "");
const num = (v) => (typeof v === "number" && Number.isFinite(v) ? v : 0);

/** The first item of that board with that number, or null. */
export function findItem(data, board, number) {
  return arr(obj(data).items).find((it) => it && typeof it === "object" && it.board === board && it.number === number) || null;
}

const day = (ms) => (num(ms) > 0 ? new Date(ms).toISOString().slice(0, 10) : "");

/** The Status names of the board an item is on ("" key or id both name it). */
function statusesOf(data, board) {
  const b = arr(obj(data).boards).find((x) => x && typeof x === "object" && (x.key === board || x.id === board));
  return b ? arr(b.statuses).filter((s) => typeof s === "string" && s) : [];
}

/**
 * Move item to status as the hub's POST /api/board/move asks: change it at once, undo it when the hub says no.
 * A 409 (a live loop is on it) asks confirm(), and yes resends with force. Resolves {ok, err, declined?}; never throws.
 */
export async function moveItem({ fetch: f, confirm, item, status, redraw = () => {} }) {
  const from = item.status;
  let force = false;
  for (;;) {
    item.status = status;
    redraw();
    let res, j = {};
    try {
      const body = { board: item.board, item: item.id, status };
      if (force) body.force = true;
      res = await f("/api/board/move", { method: "POST", headers: { "X-Tyson-Action": "1", "Content-Type": "application/json" }, body: JSON.stringify(body) });
    } catch (e) {
      item.status = from;
      redraw();
      return { ok: false, err: "hub not reachable" };
    }
    try { j = obj(await res.json()); } catch (e) { /* no body */ }
    if (res.ok) {
      item.status = str(j.status) || status;
      redraw();
      return { ok: true, err: "" };
    }
    item.status = from;
    redraw();
    if (res.status === 409 && !force && typeof confirm === "function") {
      if (confirm("loop " + (str(j.loop) || "a loop") + " is on this — move anyway?")) { force = true; continue; }
      return { ok: false, err: "", declined: true };
    }
    return { ok: false, err: str(j.err) || str(res.statusText) || "error " + str(res.status) };
  }
}

export function itemView(data, params, now, ui = {}) {
  const back = html`<p class="dback"><a href="#/backlog">Back to Backlog</a></p>`;
  const it = findItem(data, params.board, params.number);
  if (!it) return html`<div class="itm">${back}<p class="empty">Item not found.</p></div>`;
  const labels = arr(it.labels).filter((l) => typeof l === "string" && l);
  const url = httpURL(it.url);
  const moves = statusesOf(data, it.board).filter((st) => st !== it.status);
  const created = day(it.created), updated = day(it.updated);
  return html`<div class="itm">${back}
    <div class="d1"><span class="rp">${str(it.repo)}</span><span class="sc mono">#${num(it.number)}</span><span class="st">${str(it.status) || str(it.state)}</span></div>
    <h2 class="ititle">${str(it.title)}</h2>
    <div class="ifacts">${created ? html`<span>Created ${created}</span>` : ""}${updated ? html`<span>Updated ${updated}</span>` : ""}${num(it.comments) > 0 ? html`<span>${num(it.comments)} comments</span>` : ""}${url ? html`<a class="ref" href="${url}" target="_blank" rel="noopener noreferrer">Open on GitHub</a>` : ""}</div>
    ${labels.length ? html`<div class="ilabels">${labels.map((l) => html`<span class="pill">${l}</span>`)}</div>` : ""}
    ${moves.length ? html`<div class="imove"><span class="lbl">Move to</span>${moves.map((st) => html`<button type="button" data-move="${st}" ${ui.busy ? "disabled" : ""}>${st}</button>`)}</div>` : ""}
    ${ui.err ? html`<p class="berr imerr" role="alert">${ui.err}</p>` : ""}
    <div class="ibody">${str(it.body) ? md(str(it.body)) : html`<p class="empty">No description.</p>`}</div></div>`;
}

const inst = new WeakMap();

function draw(el) {
  const p = inst.get(el);
  mount(el, itemView(p.ctx.state && p.ctx.state.board, p.ctx.route.params, p.ctx.now || Date.now(), p));
}

export function itemPage(el, ctx) {
  let p = inst.get(el);
  const key = ctx.route.params.board + "#" + ctx.route.params.number;
  if (!p) {
    p = { err: "", busy: false, key };
    inst.set(el, p);
    el.addEventListener("click", async (ev) => {
      const b = ev.target && ev.target.closest && ev.target.closest("button[data-move]");
      if (!b || !el.contains(b) || p.busy) return;
      const it = findItem(p.ctx.state && p.ctx.state.board, p.ctx.route.params.board, p.ctx.route.params.number);
      if (!it || !p.ctx.fetch) return;
      p.busy = true;
      p.err = "";
      const r = await moveItem({ fetch: p.ctx.fetch, confirm: p.ctx.confirm, item: it, status: b.dataset.move, redraw: () => draw(el) });
      p.busy = false;
      p.err = r.err;
      draw(el);
    });
  }
  if (p.key !== key) { p.key = key; p.err = ""; }
  p.ctx = ctx;
  draw(el);
  el.dataset.page = "item";
}
