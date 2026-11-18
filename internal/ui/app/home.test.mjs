import test from "node:test";
import assert from "node:assert/strict";
import { homeModel, homeView } from "./pages/home.js";

const NOW = Date.parse("2026-11-17T12:00:00Z");
const DAY = 86400000;
const loop = (id, extra = {}) => ({ id, repo: "acme/app", scope: "s" + id, state: "running", item: "#" + id, title: "Title " + id, steps: [], ...extra });
const item = (n, extra = {}) => ({ board: "acme/1", id: "i" + n, repo: "acme/app", number: n, title: "Issue " + n, url: "https://github.com/acme/app/issues/" + n, state: "OPEN", status: "Todo", closed: 0, ...extra });
const run = (id, extra = {}) => ({ id, org: "acme", repo: "app", workflow: "CI", title: "B" + id, state: "ok", started: 1000, updated: 2000, ...extra });
const text = (t) => t.toString().replace(/<[^>]*>/g, " ");

const store = () => ({
  loops: [
    loop("a", { agents: [{ state: "working" }, { state: "waiting" }, { state: "working" }], note: "building the thing" }),
    loop("b", { stage: { who: "implementer" }, ask: "which db?" }),
    loop("c", { state: "needs-you", ask: "pick one" }),
    loop("d", { state: "done" }),
  ],
  builds: {
    runners: [{ name: "r1", online: true, busy: true }, { name: "r2", online: true, busy: false }, { name: "r3", online: false, busy: false }],
    active: [run(11, { state: "running" })],
    history: [1, 2, 3, 4, 5, 6, 7].map((n) => run(100 + n)),
  },
  board: { items: [
    item(1), item(2, { status: "Done" }), item(3, { state: "CLOSED", status: "Done", closed: NOW - 2 * DAY }),
    item(4, { state: "CLOSED", status: "Done", closed: NOW - 9 * DAY }), item(5, { status: "In progress" }),
  ] },
  needs: { loops: [], issues: [] },
});

test("readout numbers from a fixture store", () => {
  const m = homeModel(store(), NOW);
  assert.equal(m.running, 2);
  assert.equal(m.agents, 3, "two working agents in loop a plus the staged implementer in b");
  assert.deepEqual([m.busy, m.total], [1, 3]);
  assert.equal(m.left, 2, "open issues not Done: #1 and #5");
  assert.equal(m.closed7, 1, "only #3 closed within 7 days");
  const out = text(homeView(store(), NOW, {}));
  assert.match(out, /1\s*\/\s*3/);
});

test("Needs you shows 3 per group, +N more expands to all", () => {
  const s = store();
  s.needs = {
    loops: [1, 2, 3, 4, 5].map((n) => ({ id: "n" + n, repo: "acme/app", state: n === 2 ? "crashed" : "needs-you", item: "#" + n, title: "Need " + n, ask: "ask " + n })),
    issues: [1, 2, 3, 4].map((n) => ({ repo: "acme/app", number: n, title: "Wait " + n, url: "https://github.com/acme/app/issues/" + n })),
  };
  const out = homeView(s, NOW, {}).toString();
  assert.equal((out.match(/class="nd [^"]*"/g) || []).length, 6);
  assert.match(out, /\+2 more/);
  assert.match(out, /\+1 more/);
  assert.match(out, /data-more="loops"/);
  assert.match(out, /href="#\/loops\/n1"/);
  assert.match(out, /href="https:\/\/github.com\/acme\/app\/issues\/1"/);
  const all = homeView(s, NOW, { more: { loops: true, issues: true } }).toString();
  assert.equal((all.match(/class="nd [^"]*"/g) || []).length, 9);
  assert.doesNotMatch(all, /\+\d+ more/);
});

test("a build row links to #/builds/<id>; running plus last 5", () => {
  const out = homeView(store(), NOW, {}).toString();
  assert.match(out, /href="#\/builds\/11"/);
  assert.equal((out.match(/href="#\/builds\/\d+"/g) || []).length, 6);
});

test("right pane lists running loops with the latest say line, waiting and ran before", () => {
  const out = homeView(store(), NOW, {}).toString();
  assert.match(out, /href="#\/loops\/a"/);
  assert.match(out, /building the thing/);
  assert.match(out, /which db\?/);
  assert.match(out, /Title d/);
});

test("empty store renders with no NaN, undefined or null and shows empty states", () => {
  for (const s of [{}, { loops: [], builds: null, board: null, needs: null }, { loops: null, builds: {}, board: {}, needs: {} }]) {
    const out = text(homeView(s, NOW, {}));
    assert.doesNotMatch(out, /NaN|undefined|null/);
    assert.match(out, /Nothing needs you/);
    assert.match(out, /No loops/);
    assert.match(out, /No builds/);
  }
  const m = homeModel({}, NOW);
  assert.deepEqual([m.running, m.agents, m.busy, m.total, m.left, m.closed7], [0, 0, 0, 0, 0, 0]);
});

test("hostile text is shown as text and non-http links are dropped", () => {
  const s = store();
  s.needs = {
    loops: [{ id: "x", state: "needs-you", title: "<script>alert(1)</script>", ask: '"><img onerror=x>' }],
    issues: [{ repo: "a/b", number: 1, title: "<script>bad</script>", url: "javascript:alert(1)" }, { repo: "a/b", number: 2, title: "t", url: "//evil.com" }],
  };
  s.loops.push(loop("h", { title: "<b onmouseover=1>", note: "<script>x</script>" }));
  const out = homeView(s, NOW, {}).toString();
  assert.doesNotMatch(out, /<script|<img|<b onmouse/);
  assert.match(out, /&lt;script&gt;/);
  assert.doesNotMatch(out, /javascript:|evil\.com/);
});
