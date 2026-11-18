import test from "node:test";
import assert from "node:assert/strict";
import { sortLoops, loopRow, loopsView } from "./pages/loops.js";

const L = (id, state, extra = {}) => ({ id, repo: "r" + id, scope: "s", state, item: "r#" + id, title: "T" + id, step: 3, since: 1000, steps: [], ...extra });

test("sort order: needs-you, crashed, running, waiting, done, stopped", () => {
  const ls = ["stopped", "done", "waiting", "running", "crashed", "needs-you", "running"].map((s, i) => L(String(i), s));
  assert.deepEqual(sortLoops(ls).map((l) => l.state), ["needs-you", "crashed", "running", "running", "waiting", "done", "stopped"]);
  assert.equal(ls[0].state, "stopped", "input not mutated");
});

test("empty title shows the last step's what", () => {
  const l = L("1", "running", { title: "", steps: [{ n: 1, what: "first" }, { n: 2, what: "wire the thing" }] });
  assert.equal(loopRow(l, 5000).title, "wire the thing");
  assert.equal(loopRow(L("2", "running", { title: "Real" }), 5000).title, "Real");
  assert.match(loopsView({ loops: [l], log: [] }, 5000).toString(), /wire the thing/);
});

test("row has role, doing and since", () => {
  const r = loopRow(L("1", "running", { stage: { who: "implementer", doing: "writing tests" }, since: 1000 }), 1000 + 125 * 60000);
  assert.equal(r.role, "implementer");
  assert.equal(r.doing, "writing tests");
  assert.equal(r.since, "2h 05m");
});

test("render over empty inputs has no NaN, undefined or null", () => {
  for (const st of [{}, { loops: [], log: [] }, { loops: [{ id: "x" }], log: [] }, { loops: [{ id: "x", state: "weird", since: "no" }] }]) {
    const out = loopsView(st, 0).toString();
    assert.doesNotMatch(out, /NaN|undefined|null/);
  }
  assert.match(loopsView({ loops: [] }, 0).toString(), /No loops/);
});

test("outside text is escaped", () => {
  const out = loopsView({ loops: [L("1", "running", { title: '<script>x</script>"><img onerror=1>' })] }, 0).toString();
  assert.doesNotMatch(out, /<script|<img/);
});
