import test from "node:test";
import assert from "node:assert/strict";
import { filmPage, detailView, createDetail, PER_PAGE } from "./pages/detail.js";

const steps = (n) => Array.from({ length: n }, (_, i) => ({ n: i + 1, item: "r#" + (i + 1), what: "w" + (i + 1), end: i + 1 === n ? "live" : "ok", mins: 5, cost: 1.5 }));
const D = (extra = {}) => ({
  id: "a", repo: "r", scope: "s", state: "running", item: "r#1", title: "T", step: 20, run: "run-1", up: "2h", cost: 12.5,
  restarts: 1, steps: steps(20), stepN: 20, issue: { ref: "r#20", title: "Issue", url: "https://example.test/i/20", plan: "plan.md" },
  agents: [{ who: "implementer", model: "m", state: "working", doing: "writing", mins: 3, cost: 0.4, tools: 7 }],
  feed: [["10:00:00", "implementer", "text", "hello"]], ...extra,
});

test("film strip: 8 a page, step 17 of 20 opens page 3", () => {
  assert.equal(PER_PAGE, 8);
  const f = filmPage(steps(20), 17);
  assert.equal(f.page, 3);
  assert.equal(f.pages, 3);
  assert.deepEqual(f.tiles.map((t) => t.n), [17, 18, 19, 20]);
  assert.equal(filmPage(steps(20), 1).page, 1);
  assert.equal(filmPage(steps(20), 8).page, 1);
  assert.equal(filmPage(steps(20), 9).page, 2);
  assert.deepEqual(filmPage([], 3), { page: 1, pages: 1, tiles: [] });
});

test("the selected tile is bracketed and shown on its page", () => {
  const out = detailView(D(), { page: 3, sel: 17 }).toString();
  assert.match(out, /class="ftile[^"]*\bon\b[^"]*"[^>]*data-step="17"/);
  assert.match(out, /Inside this step/);
});

test("re-fetch is debounced: 5 events, 1 fetch", async () => {
  const calls = [];
  const timers = new Map();
  let id = 0;
  const d = createDetail({
    id: "a",
    fetch: async (u) => { calls.push(u); return { ok: true, json: async () => D() }; },
    setTimeout: (f, ms) => { timers.set(++id, [f, ms]); return id; },
    clearTimeout: (t) => timers.delete(t),
  });
  for (let i = 0; i < 5; i++) d.event(i % 2 ? "loop" : "step", "a");
  d.event("step", "other");
  d.event("log", "a");
  assert.equal(calls.length, 0);
  assert.equal(timers.size, 1);
  assert.equal([...timers.values()][0][1], 1000);
  [...timers.values()][0][0]();
  await d.settled();
  assert.deepEqual(calls, ["/api/loops/a"]);
  assert.equal(d.data.id, "a");
});

test("a past step fetches ?step=n and does not follow live events", async () => {
  const calls = [];
  const d = createDetail({ id: "a b", n: 7, fetch: async (u) => { calls.push(u); return { ok: true, json: async () => D({ stepN: 7 }) }; }, setTimeout: () => assert.fail("no timer"), clearTimeout() {} });
  await d.load();
  d.event("step", "a b");
  assert.deepEqual(calls, ["/api/loops/a%20b?step=7"]);
});

test("empty feed says no replay kept; empty data has no NaN/undefined/null", () => {
  assert.match(detailView(D({ feed: [] }), { page: 1, sel: 7 }).toString(), /no replay kept/);
  for (const d of [null, {}, { id: "x", steps: null, feed: null, agents: null, issue: null }, { id: "x", cost: "no", steps: [{}] }]) {
    const out = detailView(d, { page: 1, sel: null }).toString();
    assert.doesNotMatch(out, /NaN|undefined|null/);
  }
});

test("feed, agent and issue text are escaped", () => {
  const bad = '<script>x</script>"><img onerror=1>';
  const out = detailView(D({ feed: [["10:00:00", bad, "text", bad]], agents: [{ who: bad, doing: bad }], issue: { ref: bad, title: bad, url: "javascript:alert(1)", plan: bad }, title: bad }), { page: 3, sel: 20 }).toString();
  assert.doesNotMatch(out, /<script|<img|javascript:/);
});
