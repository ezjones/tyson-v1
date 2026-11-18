import test from "node:test";
import assert from "node:assert/strict";

// Task 6 (shell chrome): the pure helpers app.js exports. Synthetic input only; no DOM.
const m = await import("./app.js");
const need = (name) => assert.equal(typeof m[name], "function", `app.js must export function ${name}`);

test("storage key is tysonos10 (the layout changed with the sidebar order)", () => {
  assert.equal(m.STORAGE_KEY, "tysonos10");
});

test("WSN and freshWss follow the work's path: Home, Work, Loops, Builds, Learning", () => {
  assert.deepEqual(m.WSN, { 1: "Home", 2: "Work", 3: "Loops", 4: "Builds", 5: "Learning" });
  need("freshWss");
  assert.deepEqual(m.freshWss(), { 1: ["brief", "work"], 2: ["issues", "issue"], 3: ["loops", "detail"], 4: ["builds", "bdetail"], 5: ["brain"] });
  assert.notEqual(m.freshWss(), m.freshWss(), "a fresh object each call");
});

test("uplinkLink: stable when the event stream is live, reconnecting otherwise", () => {
  need("uplinkLink");
  assert.equal(m.uplinkLink("live"), "● stable");
  assert.equal(m.uplinkLink("reconnecting"), "● reconnecting");
  assert.equal(m.uplinkLink(undefined), "● reconnecting");
});

test("uplinkRunners names the runners whose runnerState is on", () => {
  need("uplinkRunners");
  const r = (name, o) => ({ name, switch: true, online: false, draining: false, err: "", ...o });
  assert.equal(m.uplinkRunners([r("alpha", { online: true }), r("beta"), r("gamma", { online: true, draining: true })]), "alpha · 1 runner on");
  assert.equal(m.uplinkRunners([r("alpha", { online: true }), r("beta", { online: true })]), "alpha, beta · 2 runners on");
  assert.equal(m.uplinkRunners([r("alpha")]), "no runner on");
  assert.equal(m.uplinkRunners([{ name: "fixed", online: true }]), "no runner on", "a runner the hub cannot switch has no state");
  assert.equal(m.uplinkRunners([]), "no runner on");
  assert.equal(m.uplinkRunners(undefined), "no runner on");
});

test("introSub: ONLINE before the first load, counts after", () => {
  need("introSub");
  assert.equal(m.introSub(null), "ONLINE");
  assert.equal(m.introSub(undefined), "ONLINE");
  assert.equal(m.introSub({ running: 3, need: 13 }), "ONLINE · 3 LOOPS · 13 NEED YOU");
  assert.equal(m.introSub({ running: 0, need: 0 }), "ONLINE · 0 LOOPS · 0 NEED YOU");
});

test("needText and olderText are the real counts, never the prototype's 13 and 3", () => {
  need("needText");
  need("olderText");
  assert.equal(m.needText(0), "0 need you");
  assert.equal(m.needText(5), "5 need you");
  assert.equal(m.olderText(0), "0 older than 5 days");
  assert.equal(m.olderText(2), "2 older than 5 days");
});

test("clockText is the local time HH:MM:SS, zero padded", () => {
  need("clockText");
  assert.equal(m.clockText(new Date(2026, 10, 18, 9, 5, 7)), "09:05:07");
  assert.equal(m.clockText(new Date(2026, 10, 18, 23, 59, 59)), "23:59:59");
  assert.equal(m.clockText(new Date(2026, 10, 18, 0, 0, 0)), "00:00:00");
});
