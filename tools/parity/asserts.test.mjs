import test from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { fileURLToPath } from "node:url";
import * as lib from "./lib.mjs";

// Task 6: screens.json "asserts" are [{sel, texts}] (the elements' texts, in order, equal) or [{sel, contains}]
// (each string is a substring of some matching element's text). assertFailures(asserts, got) -> string[]
// where got maps each sel to the array of matching elements' trimmed textContent. Page side only.
const screens = JSON.parse(readFileSync(fileURLToPath(new URL("./screens.json", import.meta.url)), "utf8"));

test("assertFailures: texts must match exactly in order; contains must be found", () => {
  assert.equal(typeof lib.assertFailures, "function", "lib.mjs must export assertFailures(asserts, got)");
  const a = [{ sel: ".l", texts: ["01Home", "02Work"] }, { sel: ".c", contains: ["nothing to approve", "no triage yet"] }];
  assert.deepEqual(lib.assertFailures(a, { ".l": ["01Home", "02Work"], ".c": ["no triage yet", "nothing to approve"] }), []);
  const bad = lib.assertFailures(a, { ".l": ["01Home", "02Backlog"], ".c": ["no triage yet"] });
  assert.equal(bad.length, 2);
  assert.ok(bad[0].includes(".l") && bad[1].includes("nothing to approve"));
  assert.equal(lib.assertFailures(a, {}).length, 2, "no matching elements fails");
});

test("screens.json: home asserts the dock's order and the empty-frame labels", () => {
  const home = screens.find((s) => s.id === "home");
  assert.deepEqual(home.asserts, [
    { sel: "#dock .nv .l", texts: ["01Home", "02Work", "03Loops", "04Builds", "05Learning"] },
    { sel: "#dock .nv .c", contains: ["nothing to approve", "no triage yet"] },
  ]);
});

test("screens.json: the drop leg's loops screen asserts the uplink text", () => {
  assert.equal(screens.find((s) => s.id === "loops").dropUplink, true);
});

test("masks.json: Task 6's named masks", () => {
  const masks = JSON.parse(readFileSync(fileURLToPath(new URL("./masks.json", import.meta.url)), "utf8"));
  const all = screens.map((s) => s.id);
  const by = Object.fromEntries(masks.map((m) => [m.id, m]));
  const t6 = (id, sel) => {
    assert.ok(by[id], "mask " + id);
    assert.equal(by[id].sel, sel, id);
    assert.equal(String(by[id].task), "6", id);
    assert.ok(by[id].why.trim() !== "", id);
  };
  t6("clock", "#fc");
  t6("intro-sub", "#intro .sub");
  assert.deepEqual(by["intro-sub"].times, [1000, 3000]); // the intro still fades at 3000 ms on the 390 frame
  t6("toasts", "#toasts");
  t6("sidebar-order", "#dock .nv");
  assert.deepEqual(by["sidebar-order"].viewports, [1440]);
  t6("title-work", "#w-issues .tb");
  t6("title-learning", "#w-brain .tb");
  t6("agentcard", ".agentcard .ac2, .uplink");
  for (const id of ["clock", "intro-sub", "toasts", "sidebar-order", "agentcard"]) assert.deepEqual(by[id].screens, all, id);
  assert.deepEqual(by["title-work"].screens, ["work", "work-item"]);
  assert.deepEqual(by["title-learning"].screens, ["learning", "learning-commits"]);
});

test("masks.json: Task 7's masks, and the temporary breaker-pulse mask is gone", () => {
  const masks = JSON.parse(readFileSync(fileURLToPath(new URL("./masks.json", import.meta.url)), "utf8"));
  const by = Object.fromEntries(masks.map((m) => [m.id, m]));
  assert.equal(by["breaker-pulse"], undefined);
  assert.equal(by.fstat, undefined, "the world readout is identical on both sides (fixture data), so its mask was dropped");
  for (const [id, sel] of [
    // the page wraps the section in a display:contents #needsw, so its children are matched there too
    ["needs", "#w-brief .now > :is(.h, .alrt, .q, .qmore, .lnote), #w-brief #needsw > :is(.h, .alrt, .q, .qmore, .lnote)"],
  ]) {
    assert.ok(by[id], "mask " + id);
    assert.equal(by[id].sel, sel, id);
    assert.equal(String(by[id].task), "7", id);
    assert.ok(by[id].why.trim() !== "", id);
    assert.deepEqual(by[id].screens, ["home", "settings"], id); // settings shows Home behind it
    assert.equal(by[id].cropBelow, true, id);
  }
});

test("masks.json: Task 8's log mask; screens.json: the log screen sits after loop-step", () => {
  const masks = JSON.parse(readFileSync(fileURLToPath(new URL("./masks.json", import.meta.url)), "utf8"));
  const log = masks.find((m) => m.id === "log");
  assert.ok(log, "mask log");
  assert.deepEqual(log.screens, ["log"]);
  assert.equal(String(log.task), "8");
  assert.ok(log.why.trim() !== "");
  const ids = screens.map((s) => s.id);
  assert.equal(ids.indexOf("log"), ids.indexOf("loop-step") + 1);
  assert.equal(screens.find((s) => s.id === "loops").dropUplink, true, "the drop leg still asserts the uplink");
});
