import test from "node:test";
import assert from "node:assert/strict";
import { createStore } from "./store.js";

// Synthetic fixtures and fakes only: no network, no real timers.
const loopA = { id: "a", repo: "o/r", scope: "s", state: "running", title: "A", step: 1, steps: [] };
const loopB = { id: "b", repo: "o/r", scope: "t", state: "waiting", title: "B", step: 2, steps: [] };
const snap = { active: [{ id: "1", state: "running" }], history: [], runners: [], err: "", at: 5 };

function fakes(routes) {
  const calls = [];
  const fetch = async (url) => {
    calls.push(url);
    const body = routes[url];
    if (body === undefined) return { ok: false, status: 404, json: async () => ({}) };
    return { ok: true, status: 200, json: async () => JSON.parse(JSON.stringify(typeof body === "function" ? body() : body)) };
  };
  const sources = [];
  class FakeES {
    constructor(url) { this.url = url; this.h = {}; this.closed = false; sources.push(this); }
    addEventListener(k, f) { this.h[k] = f; }
    close() { this.closed = true; }
    emit(k, data) { this.h[k] && this.h[k](data === undefined ? {} : { data: typeof data === "string" ? data : JSON.stringify(data) }); }
  }
  const timers = [];
  const setTimeout_ = (f, ms) => { const t = { f, ms, off: false }; timers.push(t); return t; };
  const clearTimeout_ = (t) => { if (t) t.off = true; };
  const fire = () => { const t = timers.find((x) => !x.off); t.off = true; t.f(); return t; };
  return { calls, fetch, sources, FakeES, timers, setTimeout_, clearTimeout_, fire };
}

function make(routes) {
  const f = fakes(routes);
  const store = createStore({ fetch: f.fetch, EventSource: f.FakeES, now: () => 1000, setTimeout: f.setTimeout_, clearTimeout: f.clearTimeout_ });
  return { store, f };
}

const routes = () => ({ "/api/loops": [loopA, loopB], "/api/builds": snap });

test("load fetches loops and builds", async () => {
  const { store, f } = make(routes());
  await store.load();
  assert.deepEqual(f.calls.sort(), ["/api/board", "/api/brain", "/api/builds", "/api/log?limit=500", "/api/loops", "/api/needs"]);
  assert.deepEqual(store.state.loops.map((l) => l.id), ["a", "b"]);
  assert.equal(store.state.builds.at, 5);
});

test("load fills state.log from /api/log?limit=500 and a failing log route keeps the old lines", async () => {
  const { store } = make({ ...routes(), "/api/log?limit=500": [{ at: 1, loop: "a", text: "hi" }] });
  await store.load();
  assert.equal(store.state.log.length, 1);
  const { store: s2 } = make(routes());
  s2.state.log = [{ at: 9 }];
  await s2.load();
  assert.deepEqual(s2.state.log, [{ at: 9 }]);
});

test("load survives one failing route and dedupes ids", async () => {
  const { store } = make({ "/api/loops": [loopA, loopA, loopB] });
  await store.load();
  assert.deepEqual(store.state.loops.map((l) => l.id), ["a", "b"]);
});

test("apply loop upserts without duplicates and empty data removes", async () => {
  const { store } = make(routes());
  await store.load();
  store.apply({ type: "loop", data: { loop: "a", data: { ...loopA, state: "needs-you" } } });
  store.apply({ type: "loop", data: JSON.stringify({ loop: "c", data: { id: "c", state: "running", steps: [] } }) });
  assert.deepEqual(store.state.loops.map((l) => l.id), ["a", "b", "c"]);
  assert.equal(store.state.loops[0].state, "needs-you");
  store.apply({ type: "loop", data: { loop: "b" } });
  store.apply({ type: "loop", data: { loop: "c", data: null } });
  assert.deepEqual(store.state.loops.map((l) => l.id), ["a"]);
});

test("apply step replaces the steps of that loop; unknown loop ignored", async () => {
  const { store } = make(routes());
  await store.load();
  store.apply({ type: "step", data: { loop: "a", data: [{ n: 1, end: "ok" }, { n: 2, end: "" }] } });
  assert.equal(store.state.loops[0].steps.length, 2);
  store.apply({ type: "step", data: { loop: "zzz", data: [{ n: 1 }] } });
  assert.equal(store.state.loops.length, 2);
});

test("apply log appends and keeps at most 2000", () => {
  const { store } = make(routes());
  for (let i = 0; i < 2005; i++) store.apply({ type: "log", data: { data: { at: i, text: "x" + i } } });
  assert.equal(store.state.log.length, 2000);
  assert.equal(store.state.log[1999].at, 2004);
});

test("apply builds replaces the snapshot", () => {
  const { store } = make(routes());
  store.apply({ type: "builds", data: { data: snap } });
  assert.equal(store.state.builds.active[0].id, "1");
});

test("bad frames are ignored and subscribers are notified, unsubscribe works", () => {
  const { store } = make(routes());
  let n = 0;
  const off = store.subscribe(() => n++);
  store.apply({ type: "builds", data: "{not json" });
  store.apply({ type: "nope", data: {} });
  assert.equal(n, 0);
  store.apply({ type: "builds", data: { data: snap } });
  assert.equal(n, 1);
  off();
  store.apply({ type: "builds", data: { data: snap } });
  assert.equal(n, 1);
});

test("SSE events reach apply; drop -> reconnecting -> reopen -> one load, no duplicates", async () => {
  const { store, f } = make(routes());
  assert.equal(store.status, "live");
  store.start();
  assert.equal(f.sources.length, 1);
  assert.equal(f.sources[0].url, "/api/events");
  f.sources[0].emit("open");
  await store.settled();
  assert.deepEqual(store.state.loops.map((l) => l.id), ["a", "b"]);
  f.sources[0].emit("loop", { loop: "a", data: { ...loopA, title: "A2" } });
  assert.equal(store.state.loops[0].title, "A2");

  f.sources[0].emit("error");
  assert.equal(store.status, "reconnecting");
  assert.ok(f.sources[0].closed);
  f.sources[0].emit("error"); // a second error before the retry does not stack timers
  assert.equal(f.timers.filter((t) => !t.off).length, 1);
  const before = f.calls.length;
  f.fire();
  assert.equal(f.sources.length, 2);
  assert.equal(f.calls.length, before, "no load before the stream is back");
  f.sources[1].emit("open");
  await store.settled();
  assert.equal(store.status, "live");
  assert.equal(f.calls.length - before, 6, "exactly one load: loops, builds, log, board, needs and brain");
  assert.deepEqual(store.state.loops.map((l) => l.id), ["a", "b"]);
  // events after the reconnect still do not duplicate
  f.sources[1].emit("loop", { loop: "b", data: loopB });
  assert.equal(store.state.loops.length, 2);
});

test("backoff doubles 1 to 30 s and resets after a reopen", async () => {
  const { store, f } = make(routes());
  store.start();
  const waits = [];
  for (let i = 0; i < 8; i++) {
    f.sources[f.sources.length - 1].emit("error");
    waits.push(f.fire().ms);
  }
  assert.deepEqual(waits, [1000, 2000, 4000, 8000, 16000, 30000, 30000, 30000]);
  f.sources[f.sources.length - 1].emit("open");
  await store.settled();
  f.sources[f.sources.length - 1].emit("error");
  assert.equal(f.fire().ms, 1000);
});

test("stop closes the stream and cancels the retry", () => {
  const { store, f } = make(routes());
  store.start();
  f.sources[0].emit("error");
  store.stop();
  assert.ok(f.timers.every((t) => t.off));
  assert.ok(f.sources[0].closed);
});

test("load fetches /api/needs into state.needs and the needs event replaces it", async () => {
  const needs = { loops: [{ id: "a" }], issues: [] };
  const { store, f } = make({ ...routes(), "/api/needs": needs });
  assert.equal(store.state.needs, null);
  await store.load();
  assert.deepEqual(store.state.needs, needs);
  store.start();
  f.sources[0].emit("needs", { loops: [], issues: [{ number: 3 }] });
  assert.deepEqual(store.state.needs, { loops: [], issues: [{ number: 3 }] });
  f.sources[0].emit("needs", "not json");
  assert.equal(store.state.needs.issues.length, 1);
});

test("load fetches /api/brain into state.brain; a failed fetch keeps the last", async () => {
  const brain = { commits: { days: 30, repos: [] }, spend: { days: 7, repos: [] } };
  let ok = true;
  const { store } = make({ ...routes(), "/api/brain": () => { if (!ok) throw new Error("x"); return brain; } });
  assert.equal(store.state.brain, null);
  await store.load();
  assert.deepEqual(store.state.brain, brain);
  ok = false;
  await store.load();
  assert.deepEqual(store.state.brain, brain);
});

test("board event in the server's frame upserts items and drops removed ids for that board", async () => {
  const it = (board, id, status) => ({ board, id, status, repo: "o/r", number: 1, title: id });
  const { store } = make({ ...routes(), "/api/board": { at: 1, boards: [], items: [it("o/1", "A", "Todo"), it("o/1", "B", "Todo"), it("o/2", "B", "Todo")] } });
  await store.load();
  // exactly what serveSSE sends: {loop:"", data:{board, items, removed}}
  store.apply({ type: "board", data: JSON.stringify({ loop: "", data: { board: "o/1", items: [it("o/1", "A", "Done"), it("o/1", "C", "Todo")], removed: ["B"] } }) });
  const got = store.state.board.items.map((x) => x.board + ":" + x.id + ":" + x.status).sort();
  assert.deepEqual(got, ["o/1:A:Done", "o/1:C:Todo", "o/2:B:Todo"]);
});
