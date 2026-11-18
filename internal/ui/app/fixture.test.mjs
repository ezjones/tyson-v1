import test from "node:test";
import assert from "node:assert/strict";
import { fixtureData, needsFromLoops, fixtureState } from "./fixture.js";

test("fixtureData is null unless TYSON_FIXTURE is set", () => {
  assert.equal(fixtureData({}), null);
  assert.equal(fixtureData({ SNAP: { loops: [] } }), null);
});

test("fixtureData gathers the injected globals", () => {
  const win = { TYSON_FIXTURE: 1, SNAP: { at: 5, loops: [{ id: "a", state: "needs-you" }] }, BOARD: { at: 1, items: [] }, STEPS: {}, JOBS: {}, BRAIN: { commits: { days: 1, repos: [] } } };
  const d = fixtureData(win);
  assert.equal(d.SNAP, win.SNAP);
  assert.equal(d.BRAIN, win.BRAIN);
  assert.deepEqual(d.NEEDS.loops.map((l) => l.id), ["a"]);
  assert.deepEqual(d.NEEDS.issues, []);
});

test("needsFromLoops keeps only needs-you and crashed, with the /api/needs fields", () => {
  const loops = [
    { id: "a", repo: "r", scope: "s", state: "needs-you", item: "r#1", title: "A", note: "n", since: 7, junk: 1 },
    { id: "b", state: "running" },
    { id: "c", repo: "r", scope: "t", state: "crashed", item: "r#2", title: "C", since: 9 },
    { id: "d", state: "waiting" },
  ];
  const n = needsFromLoops(loops);
  assert.deepEqual(n.loops.map((l) => l.id), ["a", "c"]);
  assert.deepEqual(n.issues, []);
  assert.deepEqual(Object.keys(n.loops[0]).sort(), ["id", "item", "note", "repo", "scope", "since", "state", "title"]);
});

test("fixtureState expands the compact board items", () => {
  const st = fixtureState({
    SNAP: { loops: [{ id: "a" }], builds: { active: [], history: [], runners: [], err: "", at: 3 } },
    BOARD: { at: 9, items: [{ r: "demo", n: 4, t: "T", u: "https://github.com/o/demo/issues/4", s: "Ready", st: "OPEN", l: ["x"], cm: 2, cr: 10, up: 11, b: "body" }] },
    BRAIN: { commits: { days: 1, repos: [] } },
    NEEDS: { loops: [], issues: [] },
  });
  assert.deepEqual(st.loops, [{ id: "a" }]);
  assert.equal(st.builds.at, 3);
  assert.equal(st.board.at, 9);
  const it = st.board.items[0];
  assert.equal(it.repo, "demo");
  assert.equal(it.number, 4);
  assert.equal(it.title, "T");
  assert.equal(it.status, "Ready");
  assert.equal(it.state, "OPEN");
  assert.equal(it.comments, 2);
  assert.equal(it.created, 10);
  assert.equal(it.updated, 11);
  assert.equal(it.body, "body");
  assert.deepEqual(it.labels, ["x"]);
  assert.ok(it.id && it.board);
  assert.ok(st.board.boards.some((b) => b.statuses.includes("Ready")));
  assert.equal(st.brain.commits.days, 1);
});
