import test from "node:test";
import assert from "node:assert/strict";
import { NAV, footerModel, freshLayout, loadLayout, saveLayout, LAYOUT_KEY, tileRects, altKey, powerOnOnce } from "./shell.js";

function memStore(init = {}) {
  const m = new Map(Object.entries(init));
  return { getItem: (k) => (m.has(k) ? m.get(k) : null), setItem: (k, v) => m.set(k, String(v)), m };
}

test("sidebar items in order", () => {
  assert.deepEqual(NAV.map((n) => n.label), ["Home", "Loops", "Builds", "Backlog", "Brain", "Settings"]);
});

test("footer reads reconnecting when the store does", () => {
  assert.match(footerModel("reconnecting", null).link, /reconnecting/);
  assert.doesNotMatch(footerModel("live", null).link, /reconnecting/);
});

test("footer runners online of total, empty states say so", () => {
  const b = { runners: [{ name: "a", online: true }, { name: "b", online: false }, { name: "c", online: true }] };
  assert.equal(footerModel("live", b).runners, "2/3 runners online");
  assert.equal(footerModel("live", null).runners, "no runner data");
  assert.equal(footerModel("live", { runners: [] }).runners, "no runners");
});

test("layout round-trips through localStorage tyson-layout", () => {
  const s = memStore();
  const l = freshLayout();
  l.mode = "float";
  l.layout = "grid";
  l.ratio = 0.4;
  l.ws = 3;
  saveLayout(s, l);
  assert.ok(s.m.has("tyson-layout"));
  assert.equal(LAYOUT_KEY, "tyson-layout");
  assert.deepEqual(loadLayout(s), l);
});

test("a corrupt or foreign layout falls back to fresh", () => {
  for (const bad of ["{nope", "null", "[]", '{"mode":"zzz","ws":99}', '"x"']) {
    const got = loadLayout(memStore({ "tyson-layout": bad }));
    assert.deepEqual(got, freshLayout(), bad);
  }
  assert.deepEqual(loadLayout(memStore()), freshLayout());
  assert.deepEqual(loadLayout({ getItem() { throw new Error("denied"); } }), freshLayout());
});

test("saveLayout survives a storage that throws", () => {
  assert.doesNotThrow(() => saveLayout({ setItem() { throw new Error("full"); } }, freshLayout()));
});

test("tile rects fill the desk without overlap for every mode", () => {
  for (const layout of ["dwindle", "master", "grid"]) {
    for (let n = 1; n <= 5; n++) {
      const rs = tileRects({ layout, ratio: 0.5 }, n, 1000, 700);
      assert.equal(rs.length, n);
      for (const r of rs) assert.ok(r.x >= 0 && r.y >= 0 && r.x + r.w <= 1000.001 && r.y + r.h <= 700.001 && r.w > 0 && r.h > 0, `${layout} ${n}`);
      for (let i = 0; i < n; i++) for (let j = i + 1; j < n; j++) {
        const a = rs[i], b = rs[j];
        assert.ok(a.x + a.w <= b.x + 0.001 || b.x + b.w <= a.x + 0.001 || a.y + a.h <= b.y + 0.001 || b.y + b.h <= a.y + 0.001, `${layout} ${n} overlap`);
      }
    }
  }
});

test("Alt keys: 1-5 switch workspace, l cycles layout, f toggles full, only in tile mode", () => {
  let l = freshLayout();
  assert.equal(altKey(l, "3", "loops").ws, 3);
  assert.equal(altKey(l, "6", "loops"), l);
  assert.equal(altKey(l, "l", null).layout, "master");
  const f = altKey(l, "f", "home");
  assert.equal(f.full, "home");
  assert.equal(altKey(f, "F", "home").full, null);
  const fl = { ...l, mode: "float" };
  assert.equal(altKey(fl, "3", null), fl);
});

test("power-on runs once per session", () => {
  const s = memStore();
  assert.equal(powerOnOnce(s), true);
  assert.equal(powerOnOnce(s), false);
  assert.equal(powerOnOnce({ getItem() { throw new Error("x"); }, setItem() { throw new Error("x"); } }), false);
});
