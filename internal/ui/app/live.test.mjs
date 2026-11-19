import test from "node:test";
import assert from "node:assert/strict";
import { snapFromAPI, boardFromAPI, jobsFromAPI, stepEntry, createLive, reselect, boardTabs, moveTargets, BST, brainSets, dayLabel, money } from "./live.js";

// Synthetic shapes only (docs/input-shapes.md and the hub's JSON keys); no network, no real timers.

test("jobsFromAPI maps startedAt/completedAt/number to the prototype's keys", () => {
  const out = jobsFromAPI([
    { name: "build", status: "completed", conclusion: "failure", startedAt: "2026-11-16T11:00:05Z", completedAt: "2026-11-16T11:03:00Z", runner: "fw",
      steps: [{ number: 1, name: "Set up job", status: "completed", conclusion: "success", startedAt: "2026-11-16T11:00:06Z", completedAt: "2026-11-16T11:00:08Z" }] },
    { name: "queued", status: "queued", conclusion: "", startedAt: "", completedAt: "", runner: "" },
  ]);
  assert.equal(out[0].started_at, "2026-11-16T11:00:05Z");
  assert.equal(out[0].completed_at, "2026-11-16T11:03:00Z");
  assert.equal(out[0].steps[0].n, 1);
  assert.equal(out[0].steps[0].started_at, "2026-11-16T11:00:06Z");
  assert.equal(out[0].steps[0].completed_at, "2026-11-16T11:00:08Z");
  assert.equal(out[0].conclusion, "failure");
  assert.equal(out[0].startedAt, undefined);
  assert.deepEqual(out[1].steps, []);
  assert.deepEqual(jobsFromAPI(null), []);
});

test("boardFromAPI shortens repo, carries ids and keeps statuses per board", () => {
  const b = boardFromAPI({
    boards: [{ id: "o/1", statuses: ["Ready", "Done"], at: 7 }, { id: "o/2", statuses: ["Todo"], at: 9 }],
    items: [{ board: "o/1", id: "PVTI_1", repo: "ezjones/tyson-loop", number: 4, title: "T", url: "https://example.test/4", state: "OPEN", status: "Ready", labels: ["x"], created: 1, updated: 2, closed: 0, comments: 3, body: "b" }],
  });
  assert.equal(b.at, 9);
  assert.deepEqual(b.statuses, { "o/1": ["Ready", "Done"], "o/2": ["Todo"] });
  assert.deepEqual(b.items[0], { r: "tyson-loop", n: 4, t: "T", u: "https://example.test/4", s: "Ready", st: "OPEN", l: ["x"], cm: 3, cr: 1, up: 2, b: "b", id: "PVTI_1", bd: "o/1" });
  assert.deepEqual(boardFromAPI(null), { at: 0, items: [], statuses: {} });
});

test("snapFromAPI fills missing parts", () => {
  const s = snapFromAPI([{ id: "a" }], { a: { agents: [] } }, null, 5);
  assert.deepEqual(s.loops, [{ id: "a" }]);
  assert.deepEqual(s.builds, { active: [], history: [], runners: [] });
  assert.equal(s.at, 5);
  assert.deepEqual(snapFromAPI(null, null, null, 1).loops, []);
});

test("stepEntry: a 404 or an empty replay is null", () => {
  assert.equal(stepEntry(null), null);
  assert.equal(stepEntry({ ok: false, status: 404 }), null);
  assert.equal(stepEntry({ agents: [], feed: [] }), null);
  const d = { agents: [{ who: "coordinator" }], feed: [] };
  assert.equal(stepEntry(d), d);
  assert.equal(stepEntry({ agents: [], feed: [["10:00", "coordinator", "say", "hi"]] }).feed.length, 1);
});

// ---- createLive with a fake store, fetch and timers ----
function rig(over = {}) {
  let t = 0;
  const timers = [];
  const setTimeout_ = (f, ms) => { const x = { f, at: t + ms, off: false }; timers.push(x); return x; };
  const clearTimeout_ = (x) => { if (x) x.off = true; };
  const advance = (ms) => {
    const end = t + ms;
    for (;;) {
      const nx = timers.filter((x) => !x.off && x.at <= end).sort((a, b) => a.at - b.at)[0];
      if (!nx) break;
      t = Math.max(t, nx.at); nx.off = true; nx.f();
    }
    t = end;
  };
  const calls = [];
  const waiting = [];
  const bodies = over.bodies || {};
  const fetch = (url) => {
    calls.push(url);
    if (over.hold) return new Promise((res) => waiting.push({ url, res }));
    const b = bodies[url];
    return Promise.resolve(b === undefined ? { ok: false, status: 404, json: async () => ({}) } : { ok: true, status: 200, json: async () => b });
  };
  const subs = new Set(); const evs = new Set();
  const store = {
    state: { loops: [], builds: null, board: null, needs: null, brain: null, log: [] },
    status: "live",
    subscribe(f) { subs.add(f); return () => subs.delete(f); },
    onEvent(f) { evs.add(f); return () => evs.delete(f); },
    start() { store.started = true; },
    notify() { subs.forEach((f) => f(store.state)); },
    event(type, id, loops) { evs.forEach((f) => f(type, id)); if (loops) store.state.loops = loops; store.notify(); },
  };
  const changes = [];
  const live = createLive({ store, fetch, setTimeout: setTimeout_, clearTimeout: clearTimeout_, now: () => t, onChange: (k) => changes.push(k) });
  live.start();
  return { live, store, calls, waiting, advance, changes, now: () => t };
}
const tick = () => new Promise((r) => setImmediate(r));
const run = { id: "a", state: "running", step: 2, steps: [{ n: 1 }, { n: 2 }] };

test("start starts the store", () => {
  const r = rig();
  assert.equal(r.store.started, true);
});

test("two loop events 100 ms apart cause one detail fetch", async () => {
  const r = rig({ bodies: { "/api/loops/a": { agents: [], feed: [], issue: { ref: "#1" } } } });
  r.store.event("loop", "a", [run]);
  r.advance(100);
  r.store.event("loop", "a", [{ ...run }]);
  await tick();
  assert.deepEqual(r.calls.filter((u) => u === "/api/loops/a"), ["/api/loops/a"]);
  assert.equal(r.live.data.SNAP.details.a.issue.ref, "#1");
  r.advance(2000);
  await tick();
  assert.equal(r.calls.filter((u) => u === "/api/loops/a").length, 2);
});

test("a done loop's detail comes only on wantDetail", async () => {
  const r = rig({ bodies: { "/api/loops/d": { agents: [] } } });
  r.store.event("loop", "d", [{ id: "d", state: "done", step: 1, steps: [] }]);
  await tick();
  assert.equal(r.calls.length, 0);
  r.live.wantDetail("d");
  await tick();
  assert.deepEqual(r.calls, ["/api/loops/d"]);
});

test("wantStep keeps at most 4 fetches in flight and fetches every missing step once", async () => {
  const steps = [1, 2, 3, 4, 5, 6, 7].map((n) => ({ n }));
  const r = rig({ hold: true });
  r.store.state.loops = [{ id: "b", state: "done", step: 7, steps }];
  r.live.wantStep("b", 3);
  await tick();
  assert.equal(r.waiting.length, 4);
  r.live.wantStep("b", 3);
  await tick();
  assert.equal(r.waiting.length, 4);
  let max = 0;
  while (r.waiting.length) {
    max = Math.max(max, r.waiting.length);
    const w = r.waiting.shift();
    w.res({ ok: true, status: 200, json: async () => ({ agents: [{ who: "x" }], feed: [] }) });
    await tick();
  }
  assert.equal(max <= 4, true);
  assert.deepEqual(r.calls.map((u) => u.split("step=")[1]).sort(), ["1", "2", "3", "4", "5", "6"]);
  assert.ok(r.live.data.STEPS.b[3].agents);
  r.live.wantStep("b", 3);
  await tick();
  assert.equal(r.calls.length, 6);
});

test("a 404 step is cached as null", async () => {
  const r = rig();
  r.store.state.loops = [{ id: "b", state: "done", step: 2, steps: [{ n: 1 }, { n: 2 }] }];
  r.live.wantStep("b", 1);
  await tick();
  assert.equal(r.live.data.STEPS.b[1], null);
});

test("wantJobs once per run, again on builds events while running at most every 5000 ms", async () => {
  const r = rig({ bodies: { "/api/builds/9/jobs": [{ name: "j", startedAt: "s", steps: [{ number: 1 }] }] } });
  r.store.state.builds = { active: [{ id: 9, state: "running" }], history: [], runners: [] };
  r.live.wantJobs(9);
  r.live.wantJobs(9);
  await tick();
  assert.equal(r.calls.length, 1);
  assert.equal(r.live.data.JOBS["9"][0].started_at, "s");
  r.advance(1000);
  r.store.state.builds = { ...r.store.state.builds };
  r.store.notify();
  await tick();
  assert.equal(r.calls.length, 1);
  r.advance(5000);
  r.store.state.builds = { ...r.store.state.builds };
  r.store.notify();
  await tick();
  assert.equal(r.calls.length, 2);
  r.store.state.builds = { active: [], history: [{ id: 9, state: "ok" }], runners: [] };
  r.advance(100);
  r.store.notify();
  await tick();
  assert.equal(r.calls.length, 3);
  r.advance(9000);
  r.store.state.builds = { ...r.store.state.builds };
  r.store.notify();
  await tick();
  assert.equal(r.calls.length, 3);
});

test("onChange is coalesced to once per 250 ms with the kinds that changed", () => {
  const r = rig();
  r.store.state.loops = [{ id: "z", state: "done", step: 1, steps: [] }];
  r.store.notify();
  r.store.state.builds = { active: [], history: [], runners: [] };
  r.store.notify();
  assert.equal(r.changes.length, 0);
  r.advance(0);
  assert.equal(r.changes.length, 1);
  assert.deepEqual([...r.changes[0]].sort(), ["builds", "loops"]);
  r.advance(10);
  r.store.state.board = { boards: [], items: [] };
  r.store.notify();
  r.advance(100);
  assert.equal(r.changes.length, 1);
  r.advance(200);
  assert.equal(r.changes.length, 2);
  assert.deepEqual([...r.changes[1]], ["board"]);
  r.store.status = "reconnecting";
  r.store.notify();
  r.advance(300);
  assert.deepEqual([...r.changes[2]], ["status"]);
  assert.equal(r.live.status, "reconnecting");
});

test("strings pass through unchanged and data objects keep their identity", async () => {
  const evil = '<img src=x onerror="alert(1)">&amp;';
  const r = rig();
  const { SNAP, BOARD, NEEDS } = r.live.data;
  r.store.state.loops = [{ id: "e", state: "done", title: evil, step: 1, steps: [] }];
  r.store.state.board = { boards: [{ id: "o/1", statuses: [evil], at: 1 }], items: [{ board: "o/1", id: "i", repo: "o/" + evil, number: 1, title: evil, body: evil, labels: [evil], status: evil }] };
  r.store.state.needs = { loops: [{ id: "e", title: evil }], issues: [] };
  r.store.notify();
  assert.equal(r.live.data.SNAP, SNAP);
  assert.equal(r.live.data.BOARD, BOARD);
  assert.equal(r.live.data.NEEDS, NEEDS);
  assert.equal(SNAP.loops[0].title, evil);
  assert.equal(BOARD.items[0].t, evil);
  assert.equal(BOARD.items[0].b, evil);
  assert.equal(BOARD.items[0].r, evil);
  assert.equal(BOARD.statuses["o/1"][0], evil);
  assert.equal(NEEDS.loops[0].title, evil);
});

test("settled is false while a fetch is in flight or a redraw is pending, true after", async () => {
  const r = rig({ hold: true });
  assert.equal(r.live.settled(), true);
  r.store.event("loop", "a", [run]);
  assert.equal(r.live.settled(), false); // detail fetch in flight, redraw timer pending
  await tick();
  r.waiting.shift().res({ ok: true, status: 200, json: async () => ({ agents: [] }) });
  await tick();
  assert.equal(r.live.settled(), false); // the redraw timer is still pending
  r.advance(300);
  await tick();
  assert.equal(r.live.settled(), true);
});

test("settled is false while a detail retry timer waits", async () => {
  const r = rig({ bodies: { "/api/loops/a": { agents: [] } } });
  r.store.event("loop", "a", [run]);
  await tick();
  r.advance(300);
  r.store.event("loop", "a", [{ ...run }]); // inside the 2 s gap: a timer waits
  assert.equal(r.live.settled(), false);
  r.advance(3000);
  await tick();
  r.advance(300);
  assert.equal(r.live.settled(), true);
});

test("reselect finds an id that moved and falls back when it vanished", () => {
  assert.equal(reselect(["a", "b", "c", "d"], "d", 0), 3);
  assert.equal(reselect(["d", "a", "b", "c"], "d", 2), 0);
  assert.equal(reselect(["a", "b"], "gone", 1), 1);
  assert.equal(reselect([], "a", 0), 0);
  assert.equal(reselect(null, "a", 5), 5);
});

// needsGroups(NEEDS, loops, at) -> [{title, items, empty, more, rest, count}]  (pure; R.needs draws it)
//  NEEDS = /api/needs {loops:[{id,repo,scope,state,item,title,ask,note,since(ms)}], issues:[{repo,number,title,url,updatedAt}]}
//  loops = the loop list (state, repo, scope, step, since in ms); at = now in ms.
//  Three groups in order: Decide, Waiting on you, Ready to land. A row is [title, sub, agoText] (the prototype's q[0..2]).
//  items = the first 3 rows; more = hidden count (render "+N more"); rest = the hidden rows; count = all rows.
//  agoText is the prototype's: minutes under an hour "5m", else "1h 05m".
import { needsGroups } from "./live.js";

const MIN = 60000;
const waitLoop = (i) => ({ id: "l" + i, repo: "r" + i, scope: "s" + i, state: "needs-you", item: "r" + i + "#" + i, title: "T" + i, ask: "A" + i, note: "", since: 1e9 - 5 * MIN });
const doneLoop = (i) => ({ id: "d" + i, repo: "tyson-loop", scope: "phase " + i, state: "done", step: 4 + i, since: 1e9 - 65 * MIN });
const AT = 1e9;

test("needsGroups: Decide is always the Pipeline placeholder", () => {
  for (const n of [0, 3, 7]) {
    const g = needsGroups({ loops: Array.from({ length: n }, (_, i) => waitLoop(i)), issues: [] }, [], AT);
    assert.deepEqual(g.map((x) => x.title), ["Decide", "Waiting on you", "Ready to land"]);
    assert.equal(g[0].empty, "Comes with Pipeline (#52).");
    assert.deepEqual(g[0].items, []);
  }
});

test("needsGroups: Waiting on you gives the empty text for 0, 3 rows for 3, 3 rows and +4 more for 7", () => {
  const w = (n) => needsGroups({ loops: Array.from({ length: n }, (_, i) => waitLoop(i)), issues: [] }, [], AT)[1];
  assert.equal(w(0).empty, "Nothing waits on you.");
  assert.equal(w(0).items.length, 0);
  assert.equal(w(3).items.length, 3);
  assert.equal(w(3).more, 0);
  assert.equal(w(7).items.length, 3);
  assert.equal(w(7).more, 4);
  assert.equal(w(7).rest.length, 4);
  assert.equal(w(7).count, 7);
  assert.equal(w(1).items[0][2], "5m");
});

test("needsGroups: Waiting on you lists the loops first, then the issues", () => {
  const g = needsGroups({
    loops: [waitLoop(1)],
    issues: [{ repo: "ezjones/tyson-loop", number: 9, title: "Fix it", url: "https://example.test/9", updatedAt: new Date(1e9 - 125 * MIN).toISOString() }],
  }, [], AT)[1];
  assert.equal(g.items.length, 2);
  assert.ok(g.items[0].join(" ").includes("r1"));
  assert.equal(g.items[1][0], "Fix it");
  assert.ok(g.items[1][1].includes("tyson-loop") && g.items[1][1].includes("#9"));
  assert.equal(g.items[1][2], "2h 05m");
});

test("needsGroups: Ready to land is the loops in state done", () => {
  const loops = [{ ...waitLoop(1), step: 2 }, doneLoop(0), doneLoop(1)];
  const g = needsGroups({ loops: [], issues: [] }, loops, AT)[2];
  assert.equal(g.items.length, 2);
  assert.deepEqual(g.items[0], ["tyson-loop · phase 0", "4 steps", "1h 05m"]);
  assert.equal(g.items[1][1], "5 steps");
  const none = needsGroups({ loops: [], issues: [] }, [waitLoop(1)], AT)[2];
  assert.equal(none.empty, "Nothing to land.");
  assert.deepEqual(none.items, []);
  const seven = needsGroups({ loops: [], issues: [] }, Array.from({ length: 7 }, (_, i) => doneLoop(i)), AT)[2];
  assert.equal(seven.items.length, 3);
  assert.equal(seven.more, 4);
});

test("needsGroups: missing input is the empty frame, never a throw", () => {
  const g = needsGroups(null, null, AT);
  assert.equal(g.length, 3);
  assert.equal(g[1].empty, "Nothing waits on you.");
  assert.equal(g[2].empty, "Nothing to land.");
});

// ---- Task 8: loops and loop detail ----
import * as L8 from "./live.js";
const stepMark = (...a) => L8.stepMark(...a), logRows = (...a) => L8.logRows(...a), emptyDetail = (...a) => L8.emptyDetail(...a), emptyBuild = (...a) => L8.emptyBuild(...a);
import { attrURL } from "./html.js";

// stepMark(ST, n, cur) -> "have" | "missing" | "pending"   (pure; the step card and the detail line draw the mark)
//  ST = STEPS[loopId]: {n: replay | null | undefined}. null = the hub has no replay for that step (a 404, stepEntry null);
//  undefined = not fetched yet. cur = the loop's live step number: its detail is the live one, so it is always "have".
//  The "no replay kept" mark shows only for "missing"; a "pending" step shows no mark.
test("stepMark: have, missing (only when the entry is null), pending (not fetched yet)", () => {
  const ST = { 1: { feed: [["t", "w", "Edit", "x"]] }, 2: null };
  assert.equal(stepMark(ST, 1, 5), "have");
  assert.equal(stepMark(ST, 2, 5), "missing");
  assert.equal(stepMark(ST, 3, 5), "pending");
  assert.equal(stepMark({ 5: null }, 5, 5), "have", "the live step needs no replay");
  assert.equal(stepMark({}, 5, 5), "have");
  assert.equal(stepMark(undefined, 3, 5), "pending");
  assert.equal(stepMark(null, 3, 5), "pending");
  assert.equal(stepMark({ 4: {} }, 4, 5), "have", "an entry object is a replay");
});

// emptyDetail(loops) -> the honest text of #w-detail when no loop is shown: no loops at all, or none picked.
test("emptyDetail: honest text, never blank", () => {
  assert.equal(emptyDetail([]), "No loops yet.");
  assert.equal(emptyDetail(null), "No loops yet.");
  assert.equal(emptyDetail(undefined), "No loops yet.");
  assert.equal(emptyDetail([{ id: "a" }]), "Pick a loop.");
});

// logRows(log, loops?) -> [{id, href, repo, scope, step, at, row}] , newest first. log = /api/log rows and `log` event data:
//  {at(ms), loop(id), repo, scope, step, marker?, who?, kind?, text?, item?, what?, mins?, cost?}.
//  row = [HH:MM:SS local, who, tool, text]: the loop detail's live-feed row (feed2 markup). A transcript line is
//  [time, who, kind, text] unchanged; a marker line (started / a step end) is [time, who || "coordinator", marker, text naming "step N"].
//  href = "#/loops/" + encodeURIComponent(loop id) (the renderer passes it through attrURL). No cap, no filtering by loop.
const T0 = 1700000000000;
const hms = (ms) => { const d = new Date(ms); return [d.getHours(), d.getMinutes(), d.getSeconds()].map((n) => String(n).padStart(2, "0")).join(":"); };
test("logRows: newest first, feed-row shape, link to the loop", () => {
  const log = [
    { at: T0, loop: "r/a", repo: "r", scope: "s", step: 3, marker: "started", item: "r#1", what: "do it" },
    { at: T0 + 1000, loop: "r/a", repo: "r", scope: "s", step: 3, who: "coordinator", kind: "say", text: "hello" },
    { at: T0 + 2000, loop: "r/b", repo: "r2", scope: "t", step: 7, marker: "ok", mins: 4, cost: 1.5, what: "done" },
  ];
  const rows = logRows(log, []);
  assert.equal(rows.length, 3);
  assert.deepEqual(rows.map((r) => r.id), ["r/b", "r/a", "r/a"]);
  assert.deepEqual(rows[1].row, [hms(T0 + 1000), "coordinator", "say", "hello"]);
  assert.equal(rows[2].row[0], hms(T0));
  assert.equal(rows[2].row[1], "coordinator");
  assert.equal(rows[2].row[2], "started");
  assert.ok(rows[2].row[3].includes("step 3"));
  assert.ok(rows[0].row[3].includes("step 7"));
  assert.equal(rows[0].row.length, 4);
  assert.equal(rows[1].href, "#/loops/r%2Fa");
  assert.equal(attrURL(rows[1].href), rows[1].href, "the link survives attrURL");
  assert.equal(rows[1].repo, "r");
  assert.equal(rows[1].step, 3);
});

test("logRows: equal times keep the later line first; every line of every loop, no cap; bad input is empty", () => {
  const tie = logRows([{ at: 5, loop: "a", who: "w", kind: "k", text: "first" }, { at: 5, loop: "a", who: "w", kind: "k", text: "second" }], []);
  assert.deepEqual(tie.map((r) => r.row[3]), ["second", "first"]);
  const many = Array.from({ length: 2000 }, (_, i) => ({ at: i, loop: "l" + (i % 9), who: "w", kind: "k", text: "t" + i }));
  const rows = logRows(many, []);
  assert.equal(rows.length, 2000);
  assert.equal(rows[0].row[3], "t1999");
  assert.deepEqual(logRows(null, null), []);
  assert.deepEqual(logRows(undefined), []);
  assert.deepEqual(logRows({}, []), []);
  assert.equal(logRows([null, 3, "x", { at: 1, loop: "a", who: "w", kind: "k", text: "ok" }], []).length, 1, "junk entries are skipped");
});

test("logRows: hostile text passes through unchanged (the renderer escapes) and a hostile loop id cannot break the link", () => {
  const H = "<img src=x onerror=1>\"'`${x}";
  const [r] = logRows([{ at: 1, loop: H, who: H, kind: H, text: H }], []);
  assert.deepEqual(r.row.slice(1), [H, H, H]);
  assert.ok(!/[<>"' `]/.test(r.href), "href is percent-encoded: " + r.href);
  assert.equal(attrURL(r.href), r.href);
});

test("emptyBuild: honest text, never blank", () => {
  assert.equal(emptyBuild([]), "No builds yet.");
  assert.equal(emptyBuild(undefined), "No builds yet.");
  assert.equal(emptyBuild([{ id: 1 }]), "Pick a build.");
});

// ---- Task 10: Work ----
test("boardTabs: the BST order filtered to the statuses on the boards; Triage is always kept, first, as an empty tab", () => {
  assert.deepEqual(BST, ["Triage", "Ready", "In progress", "Waiting on you", "In review", "Backlog", "Parked", "Done"]);
  assert.deepEqual(boardTabs({ a: ["Done", "Ready", "Backlog"], b: ["Parked", "Ready"] }), ["Triage", "Ready", "Backlog", "Parked", "Done"]);
  assert.deepEqual(boardTabs({ a: ["Weird", "Ready"] }), ["Triage", "Ready"], "a status that is not in BST gets no tab");
});

test("boardTabs: no board statuses at all (fixture, or nothing loaded) keeps the whole row of chrome", () => {
  assert.deepEqual(boardTabs(undefined), BST);
  assert.deepEqual(boardTabs({}), BST);
  assert.deepEqual(boardTabs({ a: [] }), BST);
});

test("moveTargets: the item's own board's statuses minus its own, in BST order, never Triage", () => {
  assert.deepEqual(moveTargets({ a: ["Done", "Ready", "In progress", "Backlog"] }, "a", "Ready"), ["In progress", "Backlog", "Done"]);
  assert.deepEqual(moveTargets({ a: ["Ready", "Mine"], b: ["Ready", "Other", "Done"] }, "b", "Done"), ["Ready", "Other"], "another board's statuses do not count; an unknown status sorts last");
  assert.deepEqual(moveTargets({ a: ["Triage", "Ready"] }, "a", "Backlog"), ["Ready"]);
});

test("moveTargets: fixture mode (no statuses for the board) offers the prototype's list", () => {
  assert.deepEqual(moveTargets(undefined, undefined, "Ready"), ["In progress", "Waiting on you", "Backlog", "Parked", "Done"]);
  assert.deepEqual(moveTargets({}, "fx", "Backlog"), ["Ready", "In progress", "Waiting on you", "Parked", "Done"]);
});

// ---- Task 11: Learning ----
const D = (day, n) => ({ day, n });
const C = (day, cost) => ({ day, cost });
const BR = {
  commits: { days: 30, repos: [
    { repo: "zeta", days: [D("2026-11-16", 2), D("2026-11-17", 0), D("2026-11-18", 5)] },
    { repo: "alpha", days: [D("2026-11-17", 3), D("2026-11-18", 1)] },
  ] },
  spend: { days: 7, repos: [
    { repo: "zeta", days: [C("2026-11-17", 1.5), C("2026-11-18", 2.25)] },
    { repo: "alpha", days: [C("2026-11-18", 100.5)] },
  ] },
};

test("brainSets: commits are 30-day totals by repo, rows in API order, days oldest first", () => {
  const { commits } = brainSets(BR);
  assert.equal(commits.name, "Commits");
  assert.equal(commits.by, "by repo · last 30 days");
  assert.deepEqual(commits.rows.map((r) => r[0]), ["zeta", "alpha"], "API order, not sorted");
  assert.ok(commits.rows.every((r) => /^#[0-9a-f]{6}$/i.test(r[1])), "palette colours");
  assert.notEqual(commits.rows[0][1], commits.rows[1][1]);
  assert.deepEqual(commits.days, ["2026-11-16", "2026-11-17", "2026-11-18"]);
  assert.deepEqual(commits.series, [[2, 0, 5], [0, 3, 1]], "a repo with no entry for a day counts 0");
  assert.equal(commits.total, 11);
  assert.equal(commits.totalText, "11");
  assert.equal(commits.sub, "2 repos · all branches");
  assert.equal(commits.unit, "");
});

test("brainSets: spend is the 7-day total by repo with a $ unit", () => {
  const { spend } = brainSets(BR);
  assert.equal(spend.name, "Spend");
  assert.equal(spend.by, "by repo · last 7 days");
  assert.deepEqual(spend.rows.map((r) => r[0]), ["zeta", "alpha"]);
  assert.deepEqual(spend.days, ["2026-11-17", "2026-11-18"]);
  assert.deepEqual(spend.series, [[1.5, 2.25], [0, 100.5]]);
  assert.equal(spend.total, 104.25);
  assert.equal(spend.totalText, "$104");
  assert.equal(spend.unit, "$");
});

test("brainSets: the API's days field is the window (the last N days of the union)", () => {
  const b = { commits: { days: 2, repos: [{ repo: "r", days: [D("2026-11-16", 9), D("2026-11-17", 1), D("2026-11-18", 2)] }] }, spend: { days: 7, repos: [] } };
  const { commits } = brainSets(b);
  assert.deepEqual(commits.days, ["2026-11-17", "2026-11-18"]);
  assert.deepEqual(commits.series, [[1, 2]]);
  assert.equal(commits.total, 3);
  assert.equal(commits.by, "by repo · last 2 days");
});

test("brainSets: the scale rounds the biggest column up to a tidy max with ticks below it", () => {
  const b = { commits: { days: 29, repos: [{ repo: "r", days: [D("2026-10-20", 254), D("2026-10-21", 3)] }] }, spend: { days: 7, repos: [] } };
  const { commits } = brainSets(b);
  assert.equal(commits.max, 260);
  assert.deepEqual(commits.ticks, [100, 200]);
});

test("brainSets: problems is an empty frame with the exact words", () => {
  const { problems } = brainSets(BR);
  assert.equal(problems.name, "Problems");
  assert.deepEqual(problems.rows, []);
  assert.deepEqual(problems.series, []);
  assert.deepEqual(problems.days, []);
  assert.equal(problems.totalText, "—");
  assert.equal(problems.empty, "Problems comes with Measuring (#51).");
});

test("brainSets: zero days, no repos, null or junk give $0 / 0, empty rows, a usable scale and no NaN", () => {
  for (const b of [null, undefined, {}, { commits: null, spend: 3 }, { commits: { days: 30, repos: [] }, spend: { days: 7, repos: [] } }, { commits: { days: "x", repos: "no" }, spend: { repos: [null, 4, { repo: 1, days: "z" }] } }]) {
    const s = brainSets(b);
    assert.equal(s.spend.totalText, "$0");
    assert.equal(s.commits.totalText, "0");
    assert.equal(s.spend.total, 0);
    assert.equal(s.commits.total, 0);
    assert.deepEqual(s.commits.days, []);
    assert.deepEqual(s.commits.ticks, []);
    assert.ok(s.commits.max > 0 && s.spend.max > 0);
    assert.doesNotMatch(JSON.stringify(s), /NaN|null|undefined|Infinity/);
  }
});

test("brainSets: bad numbers count 0 and bad days are skipped; repo names stay text for the renderer to escape", () => {
  const b = { commits: { days: 30, repos: [{ repo: '<img src=x onerror="1">', days: [D("2026-11-18", "7"), D("2026-11-19", NaN), D("junk", 5), D("2026-11-20", -4), D("2026-11-21", 2)] }] }, spend: {} };
  const { commits } = brainSets(b);
  assert.equal(commits.rows[0][0], '<img src=x onerror="1">');
  assert.deepEqual(commits.days, ["2026-11-18", "2026-11-19", "2026-11-20", "2026-11-21"]);
  assert.deepEqual(commits.series, [[0, 0, 0, 2]]);
  assert.equal(commits.total, 2);
});

test("money and dayLabel: plain, locale-free formats", () => {
  assert.equal(money(0), "$0");
  assert.equal(money(50), "$50");
  assert.equal(money(12.5), "$12.50");
  assert.equal(money(1234.4), "$1,234");
  assert.equal(dayLabel("2026-10-20"), "Oct 20");
  assert.equal(dayLabel("2026-11-05"), "Nov 5");
  assert.equal(dayLabel("junk"), "");
});
