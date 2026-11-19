import test from "node:test";
import assert from "node:assert/strict";
import { missingLegs, REQUIRED_LEGS, parseArgs, maskApplies, applyPatch, coverage, brainFromCommits, parseCommits, rewriteBoard, frameVerdict, frameName, navLabel, fontsCSS, hostileData, HOSTILE, HOSTILE_URL, hostileFailures, emptyFailures, soakFailures, duplicates, withMaskLeg, actionMissNote, cropsWindows, viewportsFor } from "./lib.mjs";

test("parseArgs: modes, out, only", () => {
  assert.deepEqual(parseArgs([]), { all: false, strict: false, out: null, only: [] });
  assert.equal(parseArgs(["--all"]).all, true);
  const s = parseArgs(["--strict", "--out", "/x"]);
  assert.equal(s.strict, true);
  assert.equal(s.all, true, "--strict implies --all");
  assert.equal(s.out, "/x");
  assert.deepEqual(parseArgs(["--only", "home,loops"]).only, ["home", "loops"]);
  assert.throws(() => parseArgs(["--nope"]), /unknown/);
  assert.throws(() => parseArgs(["--out"]), /--out/);
});

test("maskApplies: screen, viewport width, time", () => {
  const m = { screens: ["home"], viewports: [1440], times: [3000] };
  assert.ok(maskApplies(m, "home", 1440, 3000));
  assert.ok(!maskApplies(m, "loops", 1440, 3000));
  assert.ok(!maskApplies(m, "home", 390, 3000));
  assert.ok(!maskApplies(m, "home", 1440, 1000));
  assert.ok(maskApplies({ screens: ["home"] }, "home", 390, 7000), "missing viewports/times means all");
  assert.ok(maskApplies({ screens: ["home"], viewports: [], times: [] }, "home", 390, 7000), "empty means all");
});

test("applyPatch sets a dotted path with array indexes", () => {
  const w = { SNAP: { loops: [{ state: "running" }] } };
  applyPatch(w, { path: "SNAP.loops.0.state", value: "crashed" });
  assert.equal(w.SNAP.loops[0].state, "crashed");
  assert.throws(() => applyPatch(w, { path: "SNAP.nope.x", value: 1 }), /SNAP\.nope/);
});

test("coverage: union area share, overlap counted once", () => {
  assert.equal(coverage(100, 100, []), 0);
  assert.equal(coverage(100, 100, [{ x: 0, y: 0, w: 50, h: 100 }]), 0.5);
  assert.equal(coverage(100, 100, [{ x: 0, y: 0, w: 50, h: 100 }, { x: 25, y: 0, w: 50, h: 100 }]), 0.75);
  assert.equal(coverage(100, 100, [{ x: -10, y: -10, w: 200, h: 200 }]), 1);
});

test("parseCommits reads the const COMMITS object; brainFromCommits makes the API shape", () => {
  const src = 'x\nconst COMMITS={"a":[1,2,3],"b":[0,0,4]};\ny';
  const c = parseCommits(src);
  assert.deepEqual(c, { a: [1, 2, 3], b: [0, 0, 4] });
  const b = brainFromCommits(c, "2026-10-20");
  assert.equal(b.commits.days, 3);
  assert.deepEqual(b.commits.repos[0], { repo: "a", days: [{ day: "2026-10-20", n: 1 }, { day: "2026-10-21", n: 2 }, { day: "2026-10-22", n: 3 }] });
  assert.deepEqual(b.spend, { days: 7, repos: [] });
  assert.throws(() => parseCommits("nothing"), /COMMITS/);
});

test("rewriteBoard turns const BOARD= into window.BOARD=", () => {
  assert.equal(rewriteBoard("const BOARD={\"a\":1}"), "window.BOARD={\"a\":1}");
  assert.equal(rewriteBoard("window.STEPS={}"), "window.STEPS={}");
});

test("frameVerdict applies the plan's thresholds", () => {
  const ok = { ratio: 0.001, worstBlock: 0.1, missingAnims: [], blankCanvases: [], maskCover: 0.1, cap: 0.35 };
  assert.deepEqual(frameVerdict(ok), []);
  assert.equal(frameVerdict({ ...ok, ratio: 0.006 }).length, 1);
  assert.equal(frameVerdict({ ...ok, worstBlock: 0.21 }).length, 1);
  assert.equal(frameVerdict({ ...ok, missingAnims: ["spin"] }).length, 1);
  assert.equal(frameVerdict({ ...ok, blankCanvases: ["sidehead"] }).length, 1);
  assert.equal(frameVerdict({ ...ok, maskCover: 0.36 }).length, 1);
  assert.deepEqual(frameVerdict({ ...ok, maskCover: 0.5, cap: 0.7 }), []);
  assert.equal(frameVerdict({ ...ok, ratio: 0.005, worstBlock: 0.2 }).length, 0, "limits are exclusive");
});

test("frameName, navLabel", () => {
  assert.equal(frameName("home", 1440, 900, 3000), "home@1440x900@3000");
  assert.equal(navLabel("Backlog", ["Home", "Work", "Loops"]), "Work");
  assert.equal(navLabel("Brain", ["Learning"]), "Learning");
  assert.equal(navLabel("Backlog", ["Backlog"]), "Backlog");
  assert.equal(navLabel("Loops", ["Work"]), "Loops");
});

test("fontsCSS makes relative urls absolute", () => {
  const css = '@font-face{src: url("titillium-web/a.woff2") format("woff2");} x{src:url(https://h/b)}';
  const out = fontsCSS(css, "http://127.0.0.1:5/__fonts/");
  assert.match(out, /url\("http:\/\/127\.0\.0\.1:5\/__fonts\/titillium-web\/a\.woff2"\)/);
  assert.match(out, /url\(https:\/\/h\/b\)/);
});

test("maskApplies: a leg-tagged mask applies only on its leg; untagged masks apply on every leg", () => {
  const live = { screens: ["home"], leg: "live" };
  assert.ok(maskApplies(live, "home", 1440, 1000, "live"));
  assert.ok(!maskApplies(live, "home", 1440, 1000, "fixture"));
  assert.ok(!maskApplies(live, "home", 1440, 1000), "the default leg is fixture");
  assert.ok(maskApplies({ screens: ["home"] }, "home", 1440, 1000, "live"));
  assert.ok(maskApplies({ screens: ["home"] }, "home", 1440, 1000, "fixture"));
});

test("withMaskLeg: both legs' masks once each, by id", () => {
  const ms = [{ id: "a", screens: ["x"] }, { id: "b", screens: ["x"], leg: "live" }];
  assert.deepEqual(withMaskLeg(ms, "x", 1440, 1000).map((m) => m.id), ["a", "b"]);
  assert.deepEqual(withMaskLeg(ms, "y", 1440, 1000), []);
});

test("hostileData: every free-text field and url is hostile, ids and numbers are not", () => {
  const w = {
    SNAP: {
      loops: [{ id: "r/s", repo: "r", title: "T", what: "w", note: "n", ask: "a", phase: "p", state: "running", step: 3, stage: { doing: "d", who: "implementer" }, steps: [{ n: 1, what: "x", item: "r#1" }] }],
      details: { "r/s": { feed: [["10:00:00", "coordinator", "Bash", "ls"]], issue: { ref: "r#1", title: "I", url: "https://x", desc: "d", plan: "p" } } },
      builds: { active: [{ id: 5, title: "b", branch: "m", workflow: "w", runner: "fw", url: "https://y" }], runners: [{ name: "fw" }] },
    },
    BOARD: { items: [{ r: "r", n: 1, t: "tt", u: "https://z", b: "body", l: ["a", "b"], s: "Backlog" }] },
    STEPS: { "r/s": { 1: { agents: [{ who: "w", doing: "dd" }], feed: [["09:00:00", "w", "Edit", "f.go"]] } } },
    JOBS: { 5: [{ name: "linux", steps: [{ n: 1, name: "s" }] }] },
  };
  const before = JSON.stringify(w);
  const h = hostileData(w);
  assert.equal(JSON.stringify(w), before, "the input is not changed");
  const l = h.SNAP.loops[0];
  for (const k of ["title", "note", "ask", "phase"]) assert.equal(l[k], HOSTILE, k);
  assert.equal(l.stage.doing, HOSTILE);
  assert.equal(l.steps[0].what, HOSTILE);
  assert.equal(h.SNAP.details["r/s"].feed[0][3], HOSTILE);
  assert.equal(h.SNAP.details["r/s"].feed[0][1], "coordinator", "feed who is kept");
  assert.equal(h.SNAP.details["r/s"].issue.url, HOSTILE_URL);
  assert.equal(h.SNAP.details["r/s"].issue.ref, HOSTILE);
  assert.equal(h.SNAP.builds.active[0].url, HOSTILE_URL);
  assert.equal(h.SNAP.builds.active[0].branch, HOSTILE);
  assert.equal(h.SNAP.builds.runners[0].name, HOSTILE);
  assert.deepEqual(h.BOARD.items[0].l, [HOSTILE, HOSTILE]);
  assert.equal(h.BOARD.items[0].u, HOSTILE_URL);
  assert.equal(h.BOARD.items[0].t, HOSTILE);
  assert.equal(h.BOARD.items[0].b, HOSTILE);
  assert.equal(h.STEPS["r/s"][1].agents[0].doing, HOSTILE);
  assert.equal(h.STEPS["r/s"][1].feed[0][3], HOSTILE);
  assert.equal(h.JOBS[5][0].name, HOSTILE);
  assert.equal(h.JOBS[5][0].steps[0].name, HOSTILE);
  assert.equal(l.id, "r/s");
  assert.equal(l.step, 3);
  assert.equal(l.state, "running");
  assert.equal(h.BOARD.items[0].n, 1);
  assert.match(HOSTILE, /^<img src=x onerror="window\.PWNED=1">/);
  assert.match(HOSTILE, /`\$\{x\}<\/b>$/);
  assert.equal(HOSTILE_URL, "javascript:window.PWNED=1");
});

test("hostileFailures: the five ways the page can fail", () => {
  const ok = { pwned: false, imgs: 0, onAttrs: 0, jsHrefs: 0, text: true };
  assert.deepEqual(hostileFailures(ok), []);
  assert.equal(hostileFailures({ ...ok, pwned: true }).length, 1);
  assert.equal(hostileFailures({ ...ok, imgs: 2 }).length, 1);
  assert.equal(hostileFailures({ ...ok, onAttrs: 1 }).length, 1);
  assert.equal(hostileFailures({ ...ok, jsHrefs: 1 }).length, 1);
  assert.match(hostileFailures({ ...ok, text: false })[0], /<img src=x/);
  assert.equal(hostileFailures({ pwned: true, imgs: 1, onAttrs: 1, jsHrefs: 1, text: false }).length, 5);
});

test("emptyFailures: NaN, undefined, null, [object in the text; no chrome", () => {
  assert.deepEqual(emptyFailures({ text: "TYSON//OS\nNothing yet", wins: 3, emptyWb: [] }), []);
  assert.match(emptyFailures({ text: "3 NaN steps", wins: 3, emptyWb: [] })[0], /NaN/);
  assert.match(emptyFailures({ text: "x undefined y", wins: 3, emptyWb: [] })[0], /undefined/);
  assert.match(emptyFailures({ text: "value null", wins: 3, emptyWb: [] })[0], /null/);
  assert.match(emptyFailures({ text: "[object Object]", wins: 3, emptyWb: [] })[0], /\[object/);
  assert.deepEqual(emptyFailures({ text: "annulled nullable", wins: 1, emptyWb: [] }), [], "whole words only");
  assert.match(emptyFailures({ text: "ok", wins: 0, emptyWb: [] })[0], /chrome|window/);
  assert.equal(emptyFailures({ text: "ok", wins: 2, emptyWb: ["w-x"] }).length, 1, "any blank window body is a failure");
  assert.match(emptyFailures({ text: "ok", wins: 2, emptyWb: ["w-x"] })[0], /w-x/);
  // Task 8 (#83, wtl ruling on #80): the loop detail window has honest empty text, so blank is a failure; w-bdetail waits for Task 9
  // Task 9 (#84): the build detail window has honest empty text too, so a blank w-bdetail fails as well
  const blankB = emptyFailures({ text: "ok", wins: 2, emptyWb: ["w-bdetail"] });
  assert.equal(blankB.length, 1, "a blank w-bdetail is a failure");
  assert.match(blankB[0], /w-bdetail/);
  const blank = emptyFailures({ text: "ok", wins: 2, emptyWb: ["w-detail"] });
  assert.equal(blank.length, 1);
  assert.match(blank[0], /w-detail/);
  assert.equal(emptyFailures({ text: "ok", wins: 2, emptyWb: ["w-bdetail", "w-detail"] }).length, 2, "both detail windows fail");
  assert.equal(emptyFailures({ text: "ok", wins: 2, emptyWb: ["w-other"] }).length, 1, "any other blank window fails too");
});

test("missingLegs: strict requires all six legs", () => {
  assert.deepEqual(REQUIRED_LEGS, ["fixture", "live", "soak", "drop", "empty", "hostile"]);
  assert.deepEqual(missingLegs(true, new Set(REQUIRED_LEGS)), []);
  assert.deepEqual(missingLegs(true, new Set(["fixture", "live"])), ["soak", "drop", "empty", "hostile"]);
  assert.deepEqual(missingLegs(false, new Set(["fixture"])), [], "not strict: any subset");
});

test("soakFailures: leaked renderers, growth, console, title", () => {
  const ok = { gl0: 3, gl: 3, canvases: 5, visible: 3, errors: [], warnings: [], title0: "A", title1: "A" };
  assert.deepEqual(soakFailures(ok), []);
  assert.deepEqual(soakFailures({ ...ok, gl0: 4, gl: 3 }), [], "fewer renderers than before is fine");
  assert.match(soakFailures({ ...ok, gl0: 6, gl: 6 })[0], /leaked/);
  assert.match(soakFailures({ ...ok, gl0: 4, gl: 4 })[0], /4 WebGL renderers live for 3 visible canvases/, "hidden canvases do not excuse a renderer");
  assert.deepEqual(soakFailures({ ...ok, visible: 3, canvases: 9 }), [], "equal to visible is fine");
  assert.match(soakFailures({ ...ok, gl: 4, visible: 5 })[0], /grew from 3 to 4/);
  assert.match(soakFailures({ ...ok, errors: ["boom"] })[0], /boom/);
  assert.match(soakFailures({ ...ok, warnings: ["WebGL: lost"] })[0], /WebGL/);
  assert.match(soakFailures({ ...ok, title1: "B" })[0], /title/);
});

test("duplicates: the values that occur more than once", () => {
  assert.deepEqual(duplicates(["a", "b", "a", "c", "c", "c"]), ["a", "c"]);
  assert.deepEqual(duplicates([]), []);
});

test("actionMissNote: a missing action control fails, except on the prototype side of a protoLacks screen", () => {
  const plain = { id: "x" }, lacks = { id: "log", protoLacks: true };
  assert.equal(actionMissNote("proto", plain, "[a]"), "not found: [a]");
  assert.equal(actionMissNote("page", plain, "[a]"), "not found: [a]");
  assert.equal(actionMissNote("page", lacks, "[a]"), "not found: [a]", "the page must always find its control");
  assert.equal(actionMissNote("proto", lacks, "[a]"), null);
  assert.equal(actionMissNote("proto", { id: "y", protoLacks: false }, "[a]"), "not found: [a]");
});

test("cropsWindows: the 390 px element crops are skipped only for a protoLacks screen", () => {
  assert.equal(cropsWindows({ id: "loops" }), true);
  assert.equal(cropsWindows({ id: "log", protoLacks: true }), false);
});

test("viewportsFor: a screen runs at every viewport unless it names its widths", () => {
  const all = [{ width: 1440, height: 900 }, { width: 390, height: 844 }];
  assert.deepEqual(viewportsFor({ id: "a" }, all), all);
  assert.deepEqual(viewportsFor({ id: "b", viewports: [1440] }, all), [all[0]]);
  assert.deepEqual(viewportsFor({ id: "c", viewports: [390] }, all), [all[1]]);
});
