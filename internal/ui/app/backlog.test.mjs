import test from "node:test";
import { readFileSync } from "node:fs";
import assert from "node:assert/strict";
import { backlogModel, backlogView, rowTpl, ROW_H, ageText } from "./pages/backlog.js";
import { itemView, findItem } from "./pages/item.js";
import { mountList } from "./list.js";
import { createStore } from "./store.js";

const NOW = 1_700_000_000_000;
const ST = ["Backlog", "Ready", "In progress", "Done"];
const info = (id, extra = {}) => ({ id, title: "Board " + id, statuses: ST, err: "", ...extra });
const item = (n, extra = {}) => ({ board: "o/1", id: "I_" + n, repo: "o/app", number: n, title: "Title " + n, url: "https://github.com/o/app/issues/" + n, state: "OPEN", status: "Backlog", labels: [], created: NOW - 86400000 * 3, updated: NOW - 3600000, closed: 0, comments: 0, body: "", ...extra });
const data = (items, boards = [info("o/1")]) => ({ at: NOW, boards, items });
const UI = (extra = {}) => ({ board: "", status: "All", repo: "", q: "", ...extra });
const fakeEl = (h) => { const l = {}; return { innerHTML: "", clientHeight: h, scrollTop: 0, addEventListener: (t, f) => { l[t] = f; }, removeEventListener() {} }; };

test("tabs are the board's statuses plus All, with counts per status", () => {
  const d = data([item(1), item(2), item(3, { status: "Ready" }), item(4, { status: "Done" }), item(5, { status: "Done" }), item(6, { status: "Done" })]);
  const m = backlogModel(d, UI());
  assert.deepEqual(m.tabs.map((t) => t.status), ["All", ...ST]);
  assert.deepEqual(m.tabs.map((t) => t.n), [6, 2, 1, 0, 3]);
  const r = backlogModel(d, UI({ status: "Done" }));
  assert.equal(r.rows.length, 3);
  const o = backlogView(d, UI(), NOW).toString();
  assert.match(o, /data-status="In progress"/);
});

test("a board's items are not mixed with another board's", () => {
  const d = data([item(1), item(2, { board: "o/2" })], [info("o/1"), info("o/2", { statuses: ["Todo", "Done"] })]);
  assert.equal(backlogModel(d, UI()).rows.length, 1);
  const m2 = backlogModel(d, UI({ board: "o/2" }));
  assert.deepEqual(m2.tabs.map((t) => t.status), ["All", "Todo", "Done"]);
  assert.equal(m2.rows[0].number, 2);
});

test("the board picker shows only with more than one board", () => {
  const one = backlogView(data([item(1)]), UI(), NOW).toString();
  assert.doesNotMatch(one, /data-board=/);
  const two = backlogView(data([item(1)], [info("o/1"), info("o/2")]), UI(), NOW).toString();
  assert.match(two, /data-board="o\/2"/);
});

test("search matches title and body, case-insensitive", () => {
  const d = data([item(1, { title: "Fix Login", body: "nothing" }), item(2, { title: "other", body: "the LOGIN page breaks" }), item(3, { title: "x", body: "y" })]);
  const m = backlogModel(d, UI({ q: "login" }));
  assert.deepEqual(m.rows.map((r) => r.number).sort(), [1, 2]);
  assert.equal(backlogModel(d, UI({ q: "zzz" })).rows.length, 0);
});

test("repo filter", () => {
  const d = data([item(1), item(2, { repo: "o/web" }), item(3, { repo: "o/web" })]);
  assert.deepEqual(backlogModel(d, UI()).repos, ["o/app", "o/web"]);
  assert.equal(backlogModel(d, UI({ repo: "o/web" })).rows.length, 2);
  const t = backlogModel(d, UI({ repo: "o/web" })).tabs;
  assert.equal(t[0].n, 2);
});

test("2000 items render at most the window's rows", () => {
  const items = Array.from({ length: 2000 }, (_, i) => item(i + 1, { title: "T" + (i + 1) }));
  const m = backlogModel(data(items), UI());
  assert.equal(m.rows.length, 2000);
  const el = fakeEl(400);
  const list = mountList(el, { rowH: ROW_H, render: (r) => rowTpl(r, NOW) });
  list.set(m.rows);
  const n = (el.innerHTML.match(/class="irow/g) || []).length;
  assert.ok(n > 0 && n <= Math.ceil(400 / ROW_H) + 12, "rows " + n);
});

test("a row shows repo, number, title, labels, age, comments", () => {
  const o = rowTpl(item(7, { labels: ["bug", "p1"], comments: 4, repo: "o/web" }), NOW).toString();
  assert.match(o, /o\/web/);
  assert.match(o, /#7/);
  assert.match(o, /Title 7/);
  assert.match(o, />bug</);
  assert.match(o, /1h/);
  assert.match(o, /4/);
  assert.match(o, /href="#\/backlog\/o%2F1\/7"/);
  assert.equal(ageText(0, NOW), "");
  assert.equal(ageText(NOW - 3 * 86400000, NOW), "3d");
});

test("hostile titles and labels are escaped in rows", () => {
  const o = rowTpl(item(1, { title: '<script>x</script>"><img onerror=1>', labels: ["<i>"] }), NOW).toString();
  assert.doesNotMatch(o, /<script|<img|<i>/);
});

test("a board's err shows as a quiet line and other boards still work", () => {
  const d = data([item(1), item(2, { board: "o/2" })], [info("o/1", { err: "gh: rate limited" }), info("o/2")]);
  const bad = backlogView(d, UI(), NOW).toString();
  assert.match(bad, /class="berr"[^>]*>[^<]*gh: rate limited/);
  const ok = backlogView(d, UI({ board: "o/2" }), NOW).toString();
  assert.doesNotMatch(ok, /rate limited/);
  assert.equal(backlogModel(d, UI({ board: "o/2" })).rows.length, 1);
});

test("empty data gives an empty state and no NaN/undefined/null", () => {
  for (const d of [null, undefined, {}, { boards: null, items: null }, data([]), { boards: [{}], items: [{}] }, { boards: [info("o/1")], items: [{ board: "o/1", labels: null }] }]) {
    const o = backlogView(d, UI(), NOW).toString();
    assert.doesNotMatch(o, /NaN|undefined|null/);
  }
  assert.match(backlogView(null, UI(), NOW).toString(), /No boards/);
  assert.match(backlogView(data([]), UI(), NOW).toString(), /Nothing here|No items/);
});

test("item detail: body markdown, labels, dates, github link", () => {
  const it = item(9, { labels: ["bug"], body: "## Plan\n- [x] one\n<script>alert(1)</script>", created: Date.UTC(2026, 10, 1), updated: Date.UTC(2026, 10, 15) });
  const d = data([it]);
  assert.equal(findItem(d, "o/1", 9).id, "I_9");
  assert.equal(findItem(d, "o/1", 99), null);
  const o = itemView(d, { board: "o/1", number: 9 }, NOW).toString();
  assert.match(o, /<h[1-6][^>]*>Plan/);
  assert.match(o, />bug</);
  assert.match(o, /2026-11-01/);
  assert.match(o, /2026-11-15/);
  assert.match(o, /href="https:\/\/github\.com\/o\/app\/issues\/9"/);
  assert.doesNotMatch(o, /<script/);
});

test("item detail: only http(s) urls become the github link; missing item is an empty state", () => {
  const d = data([item(1, { url: "javascript:alert(1)" })]);
  const o = itemView(d, { board: "o/1", number: 1 }, NOW).toString();
  assert.doesNotMatch(o, /javascript:/);
  assert.match(itemView(d, { board: "o/1", number: 5 }, NOW).toString(), /not found|No such/i);
  assert.doesNotMatch(itemView(null, { board: "o/1", number: 5 }, NOW).toString(), /NaN|undefined|null/);
  assert.doesNotMatch(itemView({ boards: [], items: [{ board: "o/1", number: 1 }] }, { board: "o/1", number: 1 }, NOW).toString(), /NaN|undefined|null/);
});

// ---- store wiring: Task 10's /api/board and board event ----
function mkStore(routes) {
  const fetch = async (u) => (routes[u] === undefined ? { ok: false, status: 404, json: async () => ({}) } : { ok: true, status: 200, json: async () => JSON.parse(JSON.stringify(routes[u])) });
  return createStore({ fetch, EventSource: class { addEventListener() {} close() {} } });
}

test("store loads /api/board and merges board events by item id", async () => {
  const s = mkStore({ "/api/loops": [], "/api/builds": {}, "/api/log?limit=500": [], "/api/board": data([item(1), item(2)]) });
  assert.equal(s.state.board, null);
  await s.load();
  assert.equal(s.state.board.items.length, 2);
  s.apply({ type: "board", data: JSON.stringify({ loop: "", data: { board: "o/1", items: [item(2, { title: "changed" }), item(3)], removed: [] } }) });
  const its = s.state.board.items;
  assert.equal(its.length, 3);
  assert.equal(its.find((i) => i.id === "I_2").title, "changed");
  s.apply({ type: "board", data: JSON.stringify({ data: "junk" }) });
  assert.equal(s.state.board.items.length, 3);
});

test("a failed /api/board keeps the previous board", async () => {
  const routes = { "/api/loops": [], "/api/builds": {}, "/api/log?limit=500": [], "/api/board": data([item(1)]) };
  const s = mkStore(routes);
  await s.load();
  delete routes["/api/board"];
  await s.load();
  assert.equal(s.state.board.items.length, 1);
});

test("a row drops the board's owner from the repo and keeps the number whole", () => {
  const o = rowTpl(item(17, { board: "acme/11", repo: "acme/editor" }), NOW).toString();
  assert.match(o, /<b>editor<\/b>/);
  assert.doesNotMatch(o, /ezjones\/editor/);
  assert.match(o, />#17</);
  const other = rowTpl(item(3, { board: "acme/11", repo: "acme/web" }), NOW).toString();
  assert.match(other, /<b>acme\/web<\/b>/);
});

test("the repo cell ellipsizes the name, never the number", () => {
  const css = readFileSync(new URL("css/detail.css", import.meta.url), "utf8");
  const rule = (sel) => (css.match(new RegExp("(?:^|\\n)" + sel.replace(/[.]/g, "\\.") + "\\{([^}]*)\\}")) || [])[1] || "";
  assert.doesNotMatch(rule(".ir"), /text-overflow/, ".ir itself must not clip");
  assert.match(rule(".ir"), /display:flex/);
  assert.match(rule(".ir b"), /text-overflow:ellipsis/);
  assert.match(rule(".ir .mono"), /flex-shrink:0|flex:none/);
  assert.doesNotMatch(css, /\.irow \.ir\{display:none\}/, "the number stays on narrow rows");
});
