import test from "node:test";
import assert from "node:assert/strict";
import { parseArgs, maskApplies, applyPatch, coverage, brainFromCommits, parseCommits, rewriteBoard, frameVerdict, frameName, navLabel, fontsCSS } from "./lib.mjs";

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
