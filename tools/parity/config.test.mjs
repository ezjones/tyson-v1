import test from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { fileURLToPath } from "node:url";

const load = (f) => JSON.parse(readFileSync(fileURLToPath(new URL(f, import.meta.url)), "utf8"));
const screens = load("./screens.json");
const masks = load("./masks.json");
const patches = load("./patches.json");

const unique = (xs) => new Set(xs).size === xs.length;

test("screens: the plan's ten, unique ids, well-formed", () => {
  assert.deepEqual(screens.map((s) => s.id), ["home", "loops", "loop-step", "builds", "build-other", "work", "work-item", "learning", "learning-commits", "settings"]);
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
