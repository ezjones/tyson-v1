import test from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { fileURLToPath } from "node:url";

const load = (f) => JSON.parse(readFileSync(fileURLToPath(new URL(f, import.meta.url)), "utf8"));
const screens = load("./screens.json");
const masks = load("./masks.json");
const patches = load("./patches.json");

const unique = (xs) => new Set(xs).size === xs.length;

test("screens: the plan's ten plus the Log (Task 8), unique ids, well-formed", () => {
  assert.deepEqual(screens.map((s) => s.id), ["home", "loops", "loop-step", "log", "builds", "build-other", "work", "work-item", "learning", "learning-commits", "settings", "deeplink"]);
  assert.ok(unique(screens.map((s) => s.id)));
  for (const s of screens) {
    assert.equal(typeof s.ported, "boolean", s.id);
    assert.ok(Array.isArray(s.actions), s.id);
    assert.ok(Array.isArray(s.times) && s.times.length === 3, s.id);
    assert.equal(typeof s.hostile, "boolean", s.id);
    assert.ok(Array.isArray(s.asserts), s.id);
    if (s.dropUplink !== undefined) assert.equal(typeof s.dropUplink, "boolean", s.id);
    if (s.cap !== undefined) assert.ok(typeof s.why === "string" && s.why.trim() !== "", s.id + " cap needs why");
  }
});

test("masks: why and task set, screens exist, ids unique", () => {
  const ids = new Set(screens.map((s) => s.id));
  assert.ok(unique(masks.map((m) => m.id)));
  for (const m of masks) {
    assert.ok(typeof m.why === "string" && m.why.trim() !== "", m.id + " why");
    assert.ok(m.task !== undefined && String(m.task).trim() !== "", m.id + " task");
    assert.ok(Array.isArray(m.screens) && m.screens.length > 0, m.id);
    for (const s of m.screens) assert.ok(ids.has(s), `${m.id}: unknown screen ${s}`);
    if (m.leg !== undefined) assert.ok(m.leg === "live", `${m.id}: leg is "live" or absent`);
  }
});

test("patches: why and task set, ids unique", () => {
  assert.ok(unique(patches.map((p) => p.id)));
  for (const p of patches) {
    assert.ok(typeof p.why === "string" && p.why.trim() !== "", p.id + " why");
    assert.ok(p.task !== undefined && String(p.task).trim() !== "", p.id + " task");
  }
});

test("Task 8: loops, loop-step and log are hostile, ported, and the log screen opens the Log view in Loops", () => {
  const by = Object.fromEntries(screens.map((s) => [s.id, s]));
  for (const id of ["loops", "loop-step", "log"]) {
    assert.equal(by[id].hostile, true, id + " hostile");
    assert.equal(by[id].ported, true, id + " ported");
    assert.equal(by[id].nav, "Loops", id + " nav");
  }
  assert.deepEqual(by.log.actions, [{ sel: '[data-act="log"]', protoFocus: "#w-loops" }], "a Log control in the Loops window");
  assert.deepEqual(by.log.times, [1000, 3000, 7000]);
});

test("Task 8: the log mask hides the whole Log view on the log screen only, both legs; no live-leg mask touches loop-step", () => {
  const log = masks.find((m) => m.id === "log");
  assert.ok(log, "mask log");
  assert.equal(log.sel, "#w-loops .wb");
  assert.deepEqual(log.screens, ["log"]);
  assert.equal(String(log.task), "8");
  assert.match(log.why, /prototype has no log screen/i);
  assert.equal(log.leg, undefined, "applies on fixture and live");
  for (const m of masks) if (m.leg === "live") assert.ok(!m.screens.includes("loop-step"), `${m.id}: the live loop-step frame matches fixture mode, the replay was fetched`);
});

test("Task 8: the log screen is the one protoLacks screen, with why, a 0.7 cap and a prototype-side focus stand-in", () => {
  const lacks = screens.filter((s) => s.protoLacks !== undefined);
  assert.deepEqual(lacks.map((s) => s.id), ["log"]);
  const log = lacks[0];
  assert.equal(log.protoLacks, true);
  assert.equal(log.cap, 0.7);
  assert.match(log.why, /prototype has no log/i);
  assert.equal(log.actions[0].protoFocus, "#w-loops", "the click focuses the Loops window on the page; the prototype side focuses it the same way");
  for (const s of screens) if (s.protoLacks) assert.ok(typeof s.why === "string" && s.why.trim() !== "", s.id + " protoLacks needs why");
});

test("Task 9: builds and build-other are hostile and ported; builds asserts the runner buttons", () => {
  const by = Object.fromEntries(screens.map((s) => [s.id, s]));
  for (const id of ["builds", "build-other"]) {
    assert.equal(by[id].hostile, true, id + " hostile");
    assert.equal(by[id].ported, true, id + " ported");
    assert.equal(by[id].nav, "Builds", id + " nav");
  }
  const a = by.builds.asserts.find((x) => x.sel === ".rn2 button[data-runner]");
  assert.ok(a, "builds asserts .rn2 button[data-runner]");
  assert.deepEqual(a.texts, ["on", "on", "on"], "fw, runner2 and the patched runner-win, all online");
});

test("Task 9: the runner-pill mask covers .rn2 .pill on the builds screen, with why and task", () => {
  const m = masks.find((x) => x.id === "runner-pill");
  assert.ok(m, "mask runner-pill");
  assert.equal(m.sel, ".rn2 .pill");
  assert.ok(m.screens.includes("builds"));
  assert.equal(String(m.task), "9");
  assert.ok(m.why.trim() !== "");
  assert.equal(m.leg, undefined, "applies on fixture and live");
});

test("Task 9: the runner-win-switchable patch sets the third runner's switch to true", () => {
  const p = patches.find((x) => x.id === "runner-win-switchable");
  assert.ok(p, "patch runner-win-switchable");
  assert.equal(p.path, "SNAP.builds.runners.2.switch");
  assert.equal(p.value, true);
  assert.equal(String(p.task), "9");
  assert.match(p.why, /runner-win/);
  assert.match(p.why, /switched off/);
});

test("Task 10: work and work-item are hostile and ported; work-item asserts the move buttons", () => {
  const by = Object.fromEntries(screens.map((x) => [x.id, x]));
  for (const id of ["work", "work-item"]) {
    assert.equal(by[id].hostile, true, id + " hostile");
    assert.equal(by[id].ported, true, id + " ported");
  }
  const a = by["work-item"].asserts.find((x) => x.sel === ".imove button[data-bmove]");
  assert.ok(a, "work-item asserts .imove button[data-bmove]");
  assert.deepEqual(a.texts, ["In progress", "Waiting on you", "Backlog", "Parked", "Close"], "the item is Ready: the fixture's list minus its own (Done reads Close)");
});

test("Task 10: the triage-tab mask covers the Triage tab on work and work-item, with why and task", () => {
  const m = masks.find((x) => x.id === "triage-tab");
  assert.ok(m, "mask triage-tab");
  assert.equal(m.sel, '[data-bst="Triage"]');
  assert.deepEqual([...m.screens].sort(), ["work", "work-item"]);
  assert.equal(String(m.task), "10");
  assert.match(m.why, /Triage/);
  assert.equal(m.leg, undefined, "applies on fixture and live");
});

test("Task 11: learning and learning-commits are hostile and ported; learning has the 0.7 cap with why", () => {
  const by = Object.fromEntries(screens.map((x) => [x.id, x]));
  for (const id of ["learning", "learning-commits"]) {
    assert.equal(by[id].hostile, true, id + " hostile");
    assert.equal(by[id].ported, true, id + " ported");
  }
  assert.equal(by.learning.cap, 0.7);
  assert.match(by.learning.why, /#51/);
  assert.equal(by["learning-commits"].cap, 0.7, "at 390 the masked frames are over half of the commits frame");
  assert.match(by["learning-commits"].why, /390/);
});

test("Task 11: learning-frames masks the frames that wait on #51 on both Learning screens", () => {
  const m = masks.find((x) => x.id === "learning-frames");
  assert.ok(m, "mask learning-frames");
  assert.equal(m.sel, ".grade, .ctr, .bcols, .lrn, .lhead + .lnote");
  assert.deepEqual([...m.screens].sort(), ["learning", "learning-commits"]);
  assert.equal(String(m.task), "11");
  assert.match(m.why, /#51/);
  assert.equal(m.leg, undefined, "applies on fixture and live");
});

test("Task 11: iso-spend masks the chart on learning only (by repo vs the prototype's by role); commits has no chart mask", () => {
  const m = masks.find((x) => x.id === "iso-spend");
  assert.ok(m, "mask iso-spend");
  assert.equal(m.sel, "#isof");
  assert.deepEqual(m.screens, ["learning"]);
  assert.equal(String(m.task), "11");
  assert.match(m.why, /by repo/);
  assert.match(m.why, /by role/);
  assert.equal(m.leg, undefined);
  for (const x of masks) if (x.screens.includes("learning-commits")) assert.doesNotMatch(x.sel, /#isof/, x.id + " must not mask the commits chart");
});

test("Task 11: learning-text masks the hint and switcher totals; learning-crop ends the 390 window shot below the chart", () => {
  const t = masks.find((x) => x.id === "learning-text");
  assert.equal(t.sel, "#isoby, .mrail .mt");
  assert.deepEqual([...t.screens].sort(), ["learning", "learning-commits"]);
  const c = masks.find((x) => x.id === "learning-crop");
  assert.equal(c.sel, ".isow + .h");
  assert.equal(c.cropBelow, true);
  assert.deepEqual(c.viewports, [390]);
  for (const x of [t, c]) { assert.equal(String(x.task), "11"); assert.ok(x.why.trim() !== ""); }
});

test("Task 11: the 390 pins fix the grade and hint heights on both pages", () => {
  const g = masks.find((x) => x.id === "learning-pin-grade");
  const h = masks.find((x) => x.id === "learning-pin-hint");
  assert.equal(g.sel, ".grade");
  assert.equal(h.sel, "#isoby");
  for (const x of [g, h]) {
    assert.deepEqual(x.viewports, [390]);
    assert.deepEqual([...x.screens].sort(), ["learning", "learning-commits"]);
    assert.ok(Number.isInteger(x.pinHeight) && x.pinHeight > 0);
    assert.equal(String(x.task), "11");
    assert.ok(x.why.trim() !== "");
  }
});

test("Task 12a: settings is hostile and ported; phone-nav masks #pnav at 390 only on every screen, with why and task", () => {
  const by = Object.fromEntries(screens.map((x) => [x.id, x]));
  assert.equal(by.settings.hostile, true);
  assert.equal(by.settings.ported, true);
  const m = masks.find((x) => x.id === "phone-nav");
  assert.ok(m, "mask phone-nav");
  assert.equal(m.sel, "#pnav");
  assert.deepEqual(m.viewports, [390]);
  assert.deepEqual([...m.screens].sort(), screens.filter((s) => !s.viewports || s.viewports.includes(390)).map((s) => s.id).sort());
  assert.equal(String(m.task), "12");
  assert.match(m.why, /prototype has no phone nav/i);
});

test("Task 12b: deeplink is ported, 1440 only; the page opens by hash, the prototype clicks the same loop", () => {
  const d = screens.find((x) => x.id === "deeplink");
  assert.ok(d, "screen deeplink");
  assert.equal(d.ported, true);
  assert.deepEqual(d.viewports, [1440]);
  assert.equal(d.hash, "#/loops/rcache%2Ffast-gate");
  assert.deepEqual(d.actions, [{ sel: '.lrow[data-loop="1"]' }], "the prototype side clicks the loop the hash names");
  assert.equal(d.nav, "Loops");
});
