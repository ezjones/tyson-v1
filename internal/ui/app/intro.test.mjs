import test from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { splashCounts, splashView, introSplash, SPLASH_WAIT_MS } from "./intro.js";

const text = (t) => t.toString().replace(/<[^>]*>/g, " ").replace(/\s+/g, " ");
const state = (running, needLoops, needIssues) => ({
  loops: [...Array(running)].map((_, i) => ({ id: "r" + i, state: "running" })).concat([{ id: "d", state: "done" }]),
  needs: { loops: [...Array(needLoops)].map((_, i) => ({ id: "n" + i })), issues: [...Array(needIssues)].map((_, i) => ({ number: i })) },
});

test("counts come from the store: running loops, items needing you", () => {
  assert.deepEqual(splashCounts(state(3, 2, 5)), { running: 3, needs: 7 });
  assert.deepEqual(splashCounts(state(11, 0, 0)), { running: 11, needs: 0 });
  assert.deepEqual(splashCounts({}), { running: 0, needs: 0 });
});

test("the splash never renders a literal number: only the store's", () => {
  assert.match(text(splashView(state(3, 2, 5))), /\b3\b.*\b7\b/);
  const other = text(splashView(state(11, 4, 0)));
  assert.match(other, /\b11\b.*\b4\b/);
  assert.doesNotMatch(other, /\b7\b|\b3\b/);
  const src = readFileSync(new URL("./intro.js", import.meta.url), "utf8");
  for (const tpl of src.matchAll(/html`([^`]*)`/g)) assert.doesNotMatch(tpl[1].replace(/\$\{[^}]*\}/g, ""), /\d/, "digit in template: " + tpl[1]);
  assert.doesNotMatch(src, /["'][^"'\n]*\d[^"'\n]*["']\s*[,)\]]?\s*\/\/\s*splash/);
});

function rig() {
  const timers = [];
  const subs = new Set();
  const body = { kids: [], appendChild(e) { this.kids.push(e); e.isConnected = true; } };
  const doc = { body, createElement: () => ({ className: "", remove() { this.isConnected = false; body.kids = body.kids.filter((k) => k !== this); }, setAttribute() {}, set innerHTML(v) { this.html = v; }, get innerHTML() { return this.html; } }), documentElement: { classList: { contains: () => false } } };
  const win = { setTimeout: (f, ms) => { timers.push({ f, ms }); return timers.length; }, clearTimeout() {} };
  const store = { state: state(2, 1, 0), subscribe: (f) => { subs.add(f); return () => subs.delete(f); } };
  const session = { m: new Map(), getItem(k) { return this.m.has(k) ? this.m.get(k) : null; }, setItem(k, v) { this.m.set(k, v); } };
  return { timers, subs, body, doc, win, store, session };
}

test("splash shows real counts once the store loads, and only once per session", () => {
  const r = rig();
  introSplash({ doc: r.doc, win: r.win, store: r.store, session: r.session });
  assert.equal(r.body.kids.length, 0, "nothing until the store has loaded");
  r.subs.forEach((f) => f(r.store.state));
  assert.equal(r.body.kids.length, 1);
  assert.match(r.body.kids[0].html, /\b2\b/);
  const r2 = rig();
  r2.session = r.session;
  introSplash({ doc: r2.doc, win: r2.win, store: r2.store, session: r.session });
  r2.subs.forEach((f) => f(r2.store.state));
  assert.equal(r2.body.kids.length, 0);
});

test("splash is skipped when the store has not loaded within 1 s", () => {
  assert.equal(SPLASH_WAIT_MS, 1000);
  const r = rig();
  introSplash({ doc: r.doc, win: r.win, store: r.store, session: r.session });
  const t = r.timers.find((x) => x.ms === 1000);
  assert.ok(t, "a 1 s wait timer");
  t.f();
  r.subs.forEach((f) => f(r.store.state));
  assert.equal(r.body.kids.length, 0, "late data does not bring the splash back");
});
