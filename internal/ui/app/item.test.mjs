import test from "node:test";
import assert from "node:assert/strict";
import { itemView, moveItem } from "./pages/item.js";

const NOW = 1_700_000_000_000;
const ST = ["Backlog", "Ready", "Done"];
const mk = (extra = {}) => ({ board: "o/1", id: "I_5", repo: "o/app", number: 5, title: "T", url: "https://github.com/o/app/issues/5", state: "OPEN", status: "Backlog", labels: [], created: NOW, updated: NOW, closed: 0, comments: 0, body: "", ...extra });
const data = (it) => ({ boards: [{ key: "o/1", id: "o/1", statuses: ST }], items: [it] });
const res = (status, body = {}) => ({ ok: status >= 200 && status < 300, status, statusText: "", json: async () => body });

test("the detail shows a move button for every other status", () => {
  const o = itemView(data(mk()), { board: "o/1", number: 5 }, NOW).toString();
  assert.match(o, /data-move="Ready"/);
  assert.match(o, /data-move="Done"/);
  assert.doesNotMatch(o, /data-move="Backlog"/);
});

test("a 502 rolls the optimistic move back and reports in place", async () => {
  const it = mk();
  const seen = [];
  let sent;
  const f = async (url, init) => { sent = { url, init }; return res(502, { err: "gh failed" }); };
  const r = await moveItem({ fetch: f, item: it, status: "Done", redraw: () => seen.push(it.status) });
  assert.equal(it.status, "Backlog");
  assert.ok(seen.includes("Done"), "moved optimistically first");
  assert.equal(r.ok, false);
  assert.match(r.err, /gh failed/);
  assert.equal(sent.url, "/api/board/move");
  assert.equal(sent.init.method, "POST");
  assert.equal(sent.init.headers["X-Tyson-Action"], "1");
  assert.deepEqual(JSON.parse(sent.init.body), { board: "o/1", item: "I_5", status: "Done" });
});

test("a network error rolls back too", async () => {
  const it = mk();
  const r = await moveItem({ fetch: async () => { throw new Error("down"); }, item: it, status: "Done", redraw() {} });
  assert.equal(it.status, "Backlog");
  assert.equal(r.ok, false);
  assert.ok(r.err);
});

test("a 409 asks, and yes resends with force", async () => {
  const it = mk();
  const bodies = [];
  const f = async (url, init) => {
    const b = JSON.parse(init.body);
    bodies.push(b);
    return b.force ? res(200, { status: "Done" }) : res(409, { err: "busy", loop: "app · cv" });
  };
  let asked = "";
  const r = await moveItem({ fetch: f, item: it, status: "Done", redraw() {}, confirm: (m) => { asked = m; return true; } });
  assert.equal(asked, "loop app · cv is on this — move anyway?");
  assert.equal(bodies.length, 2);
  assert.equal(bodies[1].force, true);
  assert.equal(r.ok, true);
  assert.equal(it.status, "Done");
});

test("a 409 answered no leaves the item where it was", async () => {
  const it = mk();
  let n = 0;
  const f = async () => { n++; return res(409, { loop: "app · cv" }); };
  const r = await moveItem({ fetch: f, item: it, status: "Done", redraw() {}, confirm: () => false });
  assert.equal(n, 1);
  assert.equal(it.status, "Backlog");
  assert.equal(r.ok, false);
});
