import test from "node:test";
import assert from "node:assert/strict";
import { runnerState, postRunner, moveItem } from "./actions.js";

const R = (extra = {}) => ({ name: "r1", online: true, busy: false, switch: false, draining: false, want: "", err: "", pending: false, ...extra });
const mk = (extra = {}) => ({ board: "o/1", id: "I_5", repo: "o/app", number: 5, title: "T", url: "https://github.com/o/app/issues/5", state: "OPEN", status: "Backlog", labels: [], created: 0, updated: 0, closed: 0, comments: 0, body: "", ...extra });
const res = (status, body = {}) => ({ ok: status >= 200 && status < 300, status, statusText: "", json: async () => body });

test("runnerState: a runner with switch:false is never 'on'", () => {
  assert.equal(runnerState(R({ switch: false, online: true })), "");
});

test("runnerState: switchable states on, off, draining, error", () => {
  assert.equal(runnerState(R({ switch: true, online: true })), "on");
  assert.equal(runnerState(R({ switch: true, online: false })), "off");
  assert.equal(runnerState(R({ switch: true, online: true, draining: true })), "draining");
  assert.equal(runnerState(R({ switch: true, online: false, err: "boom" })), "error");
});

test("postRunner posts like the old page", async () => {
  const calls = [];
  const f = async (u, o) => { calls.push([u, o]); return { ok: true }; };
  const r = await postRunner(f, "a b", "on");
  assert.deepEqual(r, { ok: true, err: "" });
  assert.equal(calls[0][0], "/api/runners/a%20b/on");
  assert.equal(calls[0][1].method, "POST");
  assert.equal(calls[0][1].headers["X-Tyson-Action"], "1");
  const bad = await postRunner(async () => ({ ok: false, status: 500, statusText: "x", json: async () => ({ err: "no luck" }) }), "a", "off");
  assert.deepEqual(bad, { ok: false, err: "no luck" });
  assert.equal((await postRunner(async () => { throw new Error("x"); }, "a", "off")).err, "hub not reachable");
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
  const r = await moveItem({ fetch: f, item: it, status: "Done", redraw() {}, confirm: async (m) => { asked = m; return true; } });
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
  const r = await moveItem({ fetch: f, item: it, status: "Done", redraw() {}, confirm: async () => false });
  assert.equal(n, 1);
  assert.equal(it.status, "Backlog");
  assert.equal(r.ok, false);
});

// ---- Task 9: builds ----
test("postRunner: POST /api/runners/fw/off with X-Tyson-Action, and a click-only write (one call)", async () => {
  const calls = [];
  const r = await postRunner(async (u, o) => { calls.push([u, o]); return res(200); }, "fw", "off");
  assert.deepEqual(r, { ok: true, err: "" });
  assert.equal(calls.length, 1);
  assert.equal(calls[0][0], "/api/runners/fw/off");
  assert.equal(calls[0][1].method, "POST");
  assert.equal(calls[0][1].headers["X-Tyson-Action"], "1");
});

test("postRunner: a 409 and a 502 resolve {ok:false, err} (shown in the row), never throw", async () => {
  assert.deepEqual(await postRunner(async () => res(409, { err: "a build is running" }), "fw", "off"), { ok: false, err: "a build is running" });
  assert.deepEqual(await postRunner(async () => res(502, { err: "hc failed" }), "fw", "off"), { ok: false, err: "hc failed" });
  const bare = await postRunner(async () => ({ ok: false, status: 502, statusText: "", json: async () => { throw new Error("no body"); } }), "fw", "off");
  assert.equal(bare.ok, false);
  assert.ok(bare.err, "an error text even with no body");
});

// ---- Task 10: Work (moves) ----
test("Task 10: a 409 asks with the loop named, yes resends once with force:true and the move stays", async () => {
  const it = mk({ status: "Ready" });
  const sent = [];
  const f = async (u, o) => { const b = JSON.parse(o.body); sent.push(b); return b.force ? res(200, { status: "In progress" }) : res(409, { err: "held", loop: "app · cv" }); };
  const asked = [];
  const r = await moveItem({ fetch: f, item: it, status: "In progress", redraw() {}, confirm: async (m) => { asked.push(m); return true; } });
  assert.deepEqual(asked, ["loop app · cv is on this — move anyway?"]);
  assert.deepEqual(sent.map((b) => !!b.force), [false, true]);
  assert.deepEqual(r, { ok: true, err: "" });
  assert.equal(it.status, "In progress");
});

test("Task 10: a declined 409 is rolled back and is not an error text", async () => {
  const it = mk({ status: "Ready" });
  const r = await moveItem({ fetch: async () => res(409, { loop: "app · cv" }), item: it, status: "Done", redraw() {}, confirm: async () => false });
  assert.equal(it.status, "Ready");
  assert.equal(r.ok, false);
  assert.equal(r.err, "");
  assert.equal(r.declined, true);
});

test("Task 10: a 502 is rolled back and its error text is kept for the page to show in place", async () => {
  const it = mk({ status: "Ready" });
  const r = await moveItem({ fetch: async () => res(502, { err: "gh: rate limited" }), item: it, status: "Parked", redraw() {}, confirm: async () => { throw new Error("502 must not ask"); } });
  assert.equal(it.status, "Ready");
  assert.deepEqual(r, { ok: false, err: "gh: rate limited" });
});
