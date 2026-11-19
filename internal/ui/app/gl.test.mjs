import test from "node:test";
import assert from "node:assert/strict";
import { track, disposeIn, liveCount, isLive } from "./gl.js";

// Fake canvases and renderers; no WebGL, no DOM.
const fakeRoot = (...inside) => ({ contains: (c) => inside.includes(c) });
const fakeRenderer = () => {
  const r = { disposed: 0, lost: 0 };
  r.dispose = () => { r.disposed++; };
  r.forceContextLoss = () => { r.lost++; };
  return r;
};

test("disposeIn disposes only the canvases inside root and liveCount falls", () => {
  const base = liveCount();
  const a = {}, b = {}, c = {};
  const ra = fakeRenderer(), rb = fakeRenderer(), rc = fakeRenderer();
  track(a, ra); track(b, rb); track(c, rc);
  assert.equal(liveCount(), base + 3);
  disposeIn(fakeRoot(a, b));
  assert.equal(liveCount(), base + 1);
  assert.deepEqual([ra.disposed, ra.lost, rb.disposed, rb.lost, rc.disposed, rc.lost], [1, 1, 1, 1, 0, 0]);
  disposeIn(fakeRoot(a, b)); // already untracked: no second dispose
  assert.equal(ra.disposed, 1);
  disposeIn(fakeRoot(c));
  assert.equal(liveCount(), base);
});

test("tracking the same canvas again replaces the old renderer", () => {
  const base = liveCount();
  const a = {};
  track(a, fakeRenderer()); track(a, fakeRenderer());
  assert.equal(liveCount(), base + 1);
  disposeIn(fakeRoot(a));
  assert.equal(liveCount(), base);
});

test("isLive: a tracked canvas is live until disposeIn frees it; disposeIn returns how many it freed", () => {
  const a = { id: "a" };
  track(a, fakeRenderer());
  assert.equal(isLive(a), true);
  assert.equal(disposeIn(fakeRoot(a)), 1);
  assert.equal(isLive(a), false);
  assert.equal(disposeIn(fakeRoot(a)), 0);
});

test("isLive is false for an untracked (2D) canvas, so the 2D headScene loop must not gate on it", async () => {
  const { readFileSync } = await import("node:fs");
  assert.equal(isLive({}), false);
  const src = readFileSync(new URL("./app.js", import.meta.url), "utf8");
  const frame = src.split("\n").find((l) => l.includes("(function frame()"));
  assert.ok(frame, "headScene frame loop exists");
  assert.ok(!frame.includes("isLive"), "2D frame loop must use canvas.isConnected only");
});
