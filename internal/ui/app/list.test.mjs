import test from "node:test";
import assert from "node:assert/strict";
import { windowRange, mountList } from "./list.js";
import { html } from "./html.js";

function fakeEl(h) {
  const l = {};
  return { innerHTML: "", clientHeight: h, scrollTop: 0, addEventListener: (t, f) => { l[t] = f; }, removeEventListener() {}, fire: (t) => l[t] && l[t]() };
}
const count = (el) => (el.innerHTML.match(/data-i="/g) || []).length;

test("windowRange covers the view plus overscan, clamped", () => {
  assert.deepEqual(windowRange(2000, 0, 400, 20, 5), { start: 0, end: 25 });
  assert.deepEqual(windowRange(2000, 1000, 400, 20, 5), { start: 45, end: 75 });
  assert.deepEqual(windowRange(10, 0, 400, 20, 5), { start: 0, end: 10 });
  assert.deepEqual(windowRange(0, 0, 400, 20, 5), { start: 0, end: 0 });
  const r = windowRange(2000, 1e9, 400, 20, 5);
  assert.ok(r.end === 2000 && r.start <= r.end);
});

test("2000 rows render at most the window's rows", () => {
  const el = fakeEl(400);
  const rows = Array.from({ length: 2000 }, (_, i) => i);
  const list = mountList(el, { rowH: 20, overscan: 5, render: (r, i) => html`<div data-i="${i}">row ${r}</div>` });
  list.set(rows);
  assert.ok(count(el) > 0 && count(el) <= 25, "got " + count(el));
  el.scrollTop = 20000;
  el.fire("scroll");
  assert.ok(count(el) <= 30 && count(el) > 0);
  assert.match(el.innerHTML, /data-i="1000"/);
  assert.doesNotMatch(el.innerHTML, /data-i="0"/);
});

test("empty rows render nothing", () => {
  const el = fakeEl(400);
  const list = mountList(el, { rowH: 20, render: () => html`<i data-i="x"></i>` });
  list.set([]);
  assert.equal(count(el), 0);
});
