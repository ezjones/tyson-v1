// Item detail #/backlog/<board>/<number>: the body as light markdown, labels, dates, a link to GitHub.
// Read-only; the move buttons come with the board move.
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

export function itemView(data, params, now) {
  const back = html`<p class="dback"><a href="#/backlog">Back to Backlog</a></p>`;
  const it = findItem(data, params.board, params.number);
  if (!it) return html`<div class="itm">${back}<p class="empty">Item not found.</p></div>`;
  const labels = arr(it.labels).filter((l) => typeof l === "string" && l);
  const url = httpURL(it.url);
  const created = day(it.created), updated = day(it.updated);
  return html`<div class="itm">${back}
    <div class="d1"><span class="rp">${str(it.repo)}</span><span class="sc mono">#${num(it.number)}</span><span class="st">${str(it.status) || str(it.state)}</span></div>
    <h2 class="ititle">${str(it.title)}</h2>
    <div class="ifacts">${created ? html`<span>Created ${created}</span>` : ""}${updated ? html`<span>Updated ${updated}</span>` : ""}${num(it.comments) > 0 ? html`<span>${num(it.comments)} comments</span>` : ""}${url ? html`<a class="ref" href="${url}" target="_blank" rel="noopener noreferrer">Open on GitHub</a>` : ""}</div>
    ${labels.length ? html`<div class="ilabels">${labels.map((l) => html`<span class="pill">${l}</span>`)}</div>` : ""}
    <div class="ibody">${str(it.body) ? md(str(it.body)) : html`<p class="empty">No description.</p>`}</div></div>`;
}

export function itemPage(el, ctx) {
  mount(el, itemView(ctx.state && ctx.state.board, ctx.route.params, ctx.now || Date.now()));
  el.dataset.page = "item";
}
