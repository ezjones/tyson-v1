import test from "node:test";
import assert from "node:assert/strict";
import { diffRGBA, unionRects, ink } from "./diff.mjs";

const W = 1440, H = 900;
const flat = (w, h, v) => new Uint8Array(w * h * 4).fill(v);
// A failing frame, by the plan's thresholds.
const fails = (r) => r.ratio > 0.005 || r.worstBlock > 0.2;

function flipBlock(buf, w, x0, y0, size) {
  for (let y = y0; y < y0 + size; y++) for (let x = x0; x < x0 + size; x++) for (let c = 0; c < 3; c++) buf[(y * w + x) * 4 + c] = 255;
}

test("identical arrays have ratio 0", () => {
  const a = flat(W, H, 10);
  const r = diffRGBA(a, flat(W, H, 10), W, H, []);
  assert.equal(r.ratio, 0);
  assert.equal(r.worstBlock, 0);
  assert.equal(fails(r), false);
});

test("a channel within 40 is not a difference, beyond 40 is", () => {
  const a = flat(4, 4, 100), b = flat(4, 4, 140);
  assert.equal(diffRGBA(a, b, 4, 4, []).ratio, 0);
  assert.equal(diffRGBA(a, flat(4, 4, 141), 4, 4, []).ratio, 1);
});

test("one flipped 32x32 block: worstBlock 1 and the frame fails", () => {
  const a = flat(W, H, 0), b = flat(W, H, 0);
  flipBlock(b, W, 64, 96, 32);
  const r = diffRGBA(a, b, W, H, []);
  assert.equal(r.worstBlock, 1);
  assert.ok(r.ratio > 0 && r.ratio < 0.005);
  assert.equal(fails(r), true);
  assert.equal(r.img.length, W * H * 4);
});

test("a rect covering the block passes", () => {
  const a = flat(W, H, 0), b = flat(W, H, 0);
  flipBlock(b, W, 64, 96, 32);
  const r = diffRGBA(a, b, W, H, [{ x: 60, y: 90, w: 50, h: 50 }]);
  assert.equal(r.ratio, 0);
  assert.equal(r.worstBlock, 0);
  assert.equal(fails(r), false);
});

test("unionRects is the bounding box of the rects", () => {
  assert.deepEqual(unionRects([{ x: 10, y: 20, w: 5, h: 5 }, { x: 30, y: 10, w: 10, h: 4 }]), { x: 10, y: 10, w: 30, h: 15 });
  assert.equal(unionRects([]), null);
});

test("ink of a flat rect is 0, a speck is its share", () => {
  const a = flat(100, 100, 50);
  assert.equal(ink(a, 100, 100, { x: 10, y: 10, w: 50, h: 50 }), 0);
  for (let y = 10; y < 15; y++) for (let x = 10; x < 20; x++) for (let c = 0; c < 3; c++) a[(y * 100 + x) * 4 + c] = 250;
  assert.equal(ink(a, 100, 100, { x: 10, y: 10, w: 50, h: 50 }), 50 / 2500);
});
