// The Backlog page: the selected board's Status tabs (plus All) with counts, a repo filter, search over
// title and body, windowed rows. backlogModel/rowTpl/backlogView are pure; backlogPage owns the clicks.
import { html, mount } from "../html.js";
import { href } from "../router.js";
import { mountList } from "../list.js";

export const ROW_H = 44;
const arr = (v) => (Array.isArray(v) ? v : []);
const obj = (v) => (v && typeof v === "object" && !Array.isArray(v) ? v : {});
const str = (v) => (typeof v === "string" || (typeof v === "number" && Number.isFinite(v)) ? String(v) : "");
const num = (v) => (typeof v === "number" && Number.isFinite(v) ? v : 0);

/** "12m", "3h", "5d" since unix-ms `ms`; "" when unknown. */
export function ageText(ms, now) {
  if (!(num(ms) > 0) || !Number.isFinite(now)) return "";
  const m = Math.max(0, Math.round((now - ms) / 60000));
  if (m < 60) return m + "m";
  if (m < 60 * 24) return Math.floor(m / 60) + "h";
  return Math.floor(m / 1440) + "d";
}

/** {boards, board, tabs [{status, n}], status, repos, rows, err}. */
export function backlogModel(data, ui) {
  const d = obj(data);
  const boards = arr(d.boards).filter((b) => b && typeof b === "object" && str(b.id));
  const board = boards.find((b) => b.id === ui.board) || boards[0] || null;
  if (!board) return { boards, board: null, tabs: [], status: "All", repos: [], rows: [], err: "" };
  const statuses = arr(board.statuses).filter((s) => typeof s === "string" && s);
  const mine = arr(d.items).filter((it) => it && typeof it === "object" && it.board === board.id);
  const repos = [...new Set(mine.map((it) => str(it.repo)).filter(Boolean))].sort();
  const q = str(ui.q).trim().toLowerCase();
  const base = mine.filter((it) => (!ui.repo || it.repo === ui.repo) && (!q || (str(it.title) + "\n" + str(it.body)).toLowerCase().includes(q)));
  const status = statuses.includes(ui.status) ? ui.status : "All";
  const tabs = [{ status: "All", n: base.length }, ...statuses.map((s) => ({ status: s, n: base.filter((it) => it.status === s).length }))];
  const rows = base.filter((it) => status === "All" || it.status === status).sort((a, b) => num(b.updated) - num(a.updated));
  return { boards, board, tabs, status, repos, rows, err: str(board.err) };
}

/** The repo without its owner when that is the board's owner ("acme/11" owns "acme/editor"). */
function repoName(repo, board) {
  const owner = board.split("/")[0].toLowerCase();
  const i = repo.indexOf("/");
  return owner && i > 0 && repo.slice(0, i).toLowerCase() === owner ? repo.slice(i + 1) : repo;
}

export function rowTpl(it, now) {
  it = obj(it);
  const labels = arr(it.labels).filter((l) => typeof l === "string" && l).slice(0, 3);
  const age = ageText(it.updated, now);
  const c = num(it.comments);
  const board = str(it.board), number = num(it.number);
  const link = board && number > 0 ? href("item", { board, number }) : "#/backlog";
  return html`<a class="irow" href="${link}" style="height:${ROW_H}px"><span class="idot ${it.state === "CLOSED" ? "closed" : "open"}"></span><span class="ir"><b>${repoName(str(it.repo), board)}</b><span class="mono">${number > 0 ? "#" + number : ""}</span></span><span class="it"><span class="ttl">${str(it.title)}</span>${labels.map((l) => html`<span class="pill">${l}</span>`)}</span><span class="ia">${age}${c > 0 ? (age ? " · " : "") + c + (c === 1 ? " comment" : " comments") : ""}</span></a>`;
}

export function backlogControls(m, ui) {
  if (!m.board) return html``;
  return html`${m.boards.length > 1 ? html`<span class="segc bpick">${m.boards.map((b) => html`<button type="button" data-board="${b.id}" class="${b.id === m.board.id ? "on" : ""}">${str(b.title) || b.id}</button>`)}</span>` : ""}
    <div class="bst">${m.tabs.map((t) => html`<button type="button" data-status="${t.status}" class="${t.status === m.status ? "on" : ""}"><b>${t.n}</b><span>${t.status}</span></button>`)}</div>
    ${m.repos.length > 1 ? html`<span class="segc brepo"><button type="button" data-repo="" class="${ui.repo ? "" : "on"}">All repos</button>${m.repos.map((r) => html`<button type="button" data-repo="${r}" class="${ui.repo === r ? "on" : ""}">${r}</button>`)}</span>` : ""}`;
}

const emptyText = (m) => (!m.board ? "No boards." : "Nothing here.");

/** The whole page as one template without the windowed rows (tests and the empty state). */
export function backlogView(data, ui, now) {
  const m = backlogModel(data, ui);
  return html`<div class="blp"><div class="bctl">${backlogControls(m, ui)}</div>${m.board ? html`<div class="bfil"><input type="search" class="bq" placeholder="Search title and body" aria-label="Search" value="${str(ui.q)}"></div>` : ""}${m.err ? html`<p class="berr" title="${m.err}">${m.err}</p>` : ""}${m.rows.length ? html`<div class="ilist" data-rows="${m.rows.length}"></div>` : html`<p class="empty">${emptyText(m)}</p>`}</div>`;
}

const UI = { board: "", status: "All", repo: "", q: "" };
const inst = new WeakMap();

export function backlogStop(el) {
  const p = inst.get(el);
  if (!p) return;
  p.list.destroy();
  inst.delete(el);
}

/** Fill el with the page; later calls update in place so the search box keeps focus and the list its scroll. */
export function backlogPage(el, ctx) {
  let p = inst.get(el);
  if (!p || el.dataset.page !== "backlog") {
    mount(el, html`<div class="blp"><div class="bctl"></div><div class="bfil"><input type="search" class="bq" placeholder="Search title and body" aria-label="Search"></div><p class="berr" hidden></p><p class="empty" hidden></p><div class="ilist"></div></div>`);
    el.dataset.page = "backlog";
    const box = el.querySelector(".ilist");
    p = { ctl: el.querySelector(".bctl"), fil: el.querySelector(".bfil"), err: el.querySelector(".berr"), empty: el.querySelector(".empty"), box, list: mountList(box, { rowH: ROW_H, render: (it) => rowTpl(it, p.now) }), ctx };
    el.addEventListener("click", (ev) => {
      const b = ev.target.closest && ev.target.closest("button");
      if (!b || !el.contains(b)) return;
      if (b.dataset.board !== undefined) { UI.board = b.dataset.board; UI.status = "All"; UI.repo = ""; }
      else if (b.dataset.status !== undefined) UI.status = b.dataset.status;
      else if (b.dataset.repo !== undefined) UI.repo = b.dataset.repo;
      else return;
      draw(p);
    });
    el.addEventListener("input", (ev) => {
      if (!ev.target || !ev.target.classList || !ev.target.classList.contains("bq")) return;
      UI.q = str(ev.target.value);
      draw(p);
    });
    inst.set(el, p);
  }
  p.ctx = ctx;
  draw(p);
}

function draw(p) {
  const data = p.ctx.state && p.ctx.state.board;
  const now = p.ctx.now || Date.now();
  p.now = now;
  const m = backlogModel(data, UI);
  mount(p.ctl, backlogControls(m, UI));
  p.fil.hidden = !m.board;
  p.err.hidden = !m.err;
  p.err.textContent = m.err;
  p.empty.hidden = m.rows.length > 0;
  p.empty.textContent = emptyText(m);
  p.box.hidden = m.rows.length === 0;
  p.list.set(m.rows);
}
