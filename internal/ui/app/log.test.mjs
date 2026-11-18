import test from "node:test";
import assert from "node:assert/strict";
import { logRows, logRepos, logRowTpl, logView } from "./pages/log.js";

const E = (at, repo, extra = {}) => ({ at, loop: "l-" + repo, repo, scope: "s", step: 2, who: "coordinator", kind: "say", text: "hello " + at, ...extra });
const LOG = [E(1, "b"), E(2, "a"), E(3, "b"), E(4, "a")];

test("mixed: newest first, all repos", () => {
  const rows = logRows(LOG, { mode: "mixed", repo: "" });
  assert.deepEqual(rows.map((r) => r.e.at), [4, 3, 2, 1]);
  assert.ok(rows.every((r) => r.kind === "line"));
});

test("by project: a header per repo then its lines", () => {
  const rows = logRows(LOG, { mode: "project", repo: "" });
  assert.deepEqual(rows.map((r) => (r.kind === "head" ? "H" + r.repo : r.e.at)), ["Ha", 4, 2, "Hb", 3, 1]);
});

test("repo filter", () => {
  const rows = logRows(LOG, { mode: "mixed", repo: "a" });
  assert.deepEqual(rows.map((r) => r.e.at), [4, 2]);
  assert.deepEqual(logRepos(LOG), ["a", "b"]);
});

test("a row links to the loop's step; markers read as text", () => {
  const s = logRowTpl(E(1, "a", { marker: "ok", item: "a#5", what: "do it", mins: 3, text: "" })).toString();
  assert.match(s, /href="#\/loops\/l-a\/step\/2"/);
  assert.match(s, /do it/);
});

test("injection shown as text", () => {
  const s = logRowTpl(E(1, '"><img onerror=1>', { text: "<script>alert(1)</script>", loop: '"><img onerror=1>' })).toString();
  assert.doesNotMatch(s, /<script|<img/);
  assert.match(s, /&lt;script&gt;/);
});

test("empty and junk input: empty state, no NaN/undefined/null", () => {
  for (const st of [{}, { log: [] }, { log: [{}, null, { at: "x" }] }]) {
    const s = logView(st, { mode: "mixed", repo: "" }).toString();
    assert.doesNotMatch(s, /NaN|undefined|null/);
  }
  assert.match(logView({ log: [] }, { mode: "mixed", repo: "" }).toString(), /No log lines/);
  assert.deepEqual(logRows(null, { mode: "mixed", repo: "" }), []);
});
