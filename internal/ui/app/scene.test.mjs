import test from "node:test";
import assert from "node:assert/strict";
import { fleetModel, loopsModel, buildsModel } from "./scene.js";

const loop = (id, extra = {}) => ({ id, repo: "acme/app", state: "running", ...extra });
const item = (n, extra = {}) => ({ board: "acme/1", id: "i" + n, repo: "acme/app", number: n, state: "OPEN", status: "Todo", ...extra });
const step = (n, status, conclusion = "") => ({ number: n, name: "s" + n, status, conclusion });

const store = (extra = {}) => ({
  loops: [loop("a", { agents: [{ state: "working" }, { state: "waiting" }, { state: "working" }] }), loop("b", { repo: "acme/web", stage: { who: "implementer" } }), loop("c", { state: "done" })],
  builds: {
    runners: [{ name: "r1", online: true, busy: true }, { name: "r2", online: true, busy: false }],
    active: [{ id: 11, repo: "app", state: "running", runner: "r1" }],
    history: [],
  },
  board: { items: [item(1), item(2), item(3, { repo: "acme/web" }), item(4, { status: "Done" }), item(5, { state: "CLOSED", status: "Done" })] },
  jobs: { 11: [{ name: "build", runner: "r1", steps: [step(1, "completed", "success"), step(2, "completed", "success"), step(3, "in_progress"), step(4, "queued")] }] },
  ...extra,
});

const withDone = (n) => {
  const s = store();
  s.jobs[11][0].steps = [1, 2, 3, 4].map((i) => (i <= n ? step(i, "completed", "success") : step(i, "queued")));
  return s;
};

test("a runner with no job has 0 cubes", () => {
  const m = fleetModel(store(), {});
  const r2 = m.runners.find((r) => r.name === "r2");
  assert.equal(r2.cubes.length, 0);
  assert.equal(m.runners.find((r) => r.name === "r1").cubes.length, 4);
  const noJobs = store();
  delete noJobs.jobs;
  assert.equal(fleetModel(noJobs, {}).runners.find((r) => r.name === "r1").cubes.length, 0);
});

test("one backlog tower per repo, height from open issues not Done", () => {
  const m = fleetModel(store(), {});
  assert.deepEqual(m.towers.map((t) => [t.repo, t.n]).sort(), [["acme/app", 2], ["acme/web", 1]]);
});

test("one orb per working agent of running loops", () => {
  const m = fleetModel(store(), {});
  assert.equal(m.orbs.length, 3, "two working agents in a plus the staged implementer in b");
});

test("ring count equals running loops", () => {
  assert.equal(loopsModel(store(), {}).rings.length, 2);
  assert.equal(loopsModel({ loops: [loop("x", { state: "needs-you" })] }, {}).rings.length, 0);
});

test("build tower height grows with run progress", () => {
  const h = (n) => buildsModel(withDone(n), {}).towers.find((t) => t.runner === "r1").height;
  assert.ok(h(1) > h(0));
  assert.ok(h(3) > h(1));
  assert.equal(h(4), 1);
  assert.equal(buildsModel(store(), {}).towers.find((t) => t.runner === "r2").height, 0, "idle runner builds nothing");
  assert.equal(buildsModel(store(), {}).towers.length, 2, "one per runner");
});

test("empty store: every scene is still and has nothing in it", () => {
  for (const s of [undefined, null, {}, { loops: [], builds: null, board: null }]) {
    for (const m of [fleetModel(s, {}), loopsModel(s, {}), buildsModel(s, {})]) assert.equal(m.still, true);
    assert.deepEqual([fleetModel(s, {}).towers, fleetModel(s, {}).orbs, fleetModel(s, {}).runners], [[], [], []]);
    assert.deepEqual(loopsModel(s, {}).rings, []);
    assert.deepEqual(buildsModel(s, {}).towers, []);
  }
});

test("moving while something runs, still when nothing does", () => {
  const s = store();
  assert.equal(fleetModel(s, {}).still, false);
  assert.equal(loopsModel(s, {}).still, false);
  assert.equal(buildsModel(s, {}).still, false);
  const idle = store({ loops: [loop("c", { state: "done" })], builds: { runners: [{ name: "r1", busy: false }], active: [], history: [] } });
  for (const m of [fleetModel(idle, {}), loopsModel(idle, {}), buildsModel(idle, {})]) assert.equal(m.still, true);
});

test("Calm stills every scene but keeps its content", () => {
  const s = store();
  for (const m of [fleetModel(s, { calm: true }), loopsModel(s, { calm: true }), buildsModel(s, { calm: true })]) assert.equal(m.still, true);
  assert.equal(loopsModel(s, { calm: true }).rings.length, 2);
});

test("hostile shapes do not throw", () => {
  const s = { loops: [null, 1, { state: "running", agents: "x" }], builds: { runners: [null, { name: 5 }], active: [{}], history: null }, board: { items: [null, { state: "OPEN" }] }, jobs: { 1: "x" } };
  for (const f of [fleetModel, loopsModel, buildsModel]) assert.doesNotThrow(() => f(s, {}));
});
