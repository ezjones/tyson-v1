import test from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { PREFS_KEY, DEFAULTS, OPTIONS, DATA_VARS, loadPrefs, savePrefs, applyPrefs } from "./settings.js";

function memStore(init = {}) {
  const m = new Map(Object.entries(init));
  return { getItem: (k) => (m.has(k) ? m.get(k) : null), setItem: (k, v) => m.set(k, String(v)), m };
}
function fakeDoc() {
  const cls = new Set(), bcls = new Set(), vars = {}, attrs = {};
  const mk = (s) => ({ add: (c) => s.add(c), remove: (c) => s.delete(c), contains: (c) => s.has(c), toggle: (c, on) => (on ? s.add(c) : s.delete(c)) });
  return {
    cls, bcls, vars, attrs,
    documentElement: { classList: mk(cls), style: { setProperty: (k, v) => { vars[k] = v; } }, setAttribute: (k, v) => { attrs[k] = v; }, dataset: attrs },
    body: { classList: mk(bcls) },
  };
}
const mm = (matches) => () => ({ matches });

test("defaults", () => {
  assert.equal(PREFS_KEY, "tyson-prefs");
  assert.deepEqual(DEFAULTS, { palette: "teal", font: "Titillium Web", mono: "JetBrains Mono", retro: false, sweep: true, texture: "dots", motion: "full" });
  assert.deepEqual(loadPrefs(memStore()), DEFAULTS);
  assert.deepEqual(OPTIONS.palettes.map((p) => p.id), ["teal", "amber", "graphite", "arc", "blueprint", "nebula", "void", "glass"]);
});

test("unknown, invalid and corrupt stored values fall back per key", () => {
  const s = memStore({ [PREFS_KEY]: JSON.stringify({ palette: "hotpink", font: "Comic Sans", mono: "Share Tech Mono", retro: "yes", sweep: false, texture: "grid", motion: "calm" }) });
  assert.deepEqual(loadPrefs(s), { ...DEFAULTS, mono: "Share Tech Mono", sweep: false, motion: "calm" });
  for (const bad of ["{nope", "null", "[]", '"x"', "7"]) assert.deepEqual(loadPrefs(memStore({ [PREFS_KEY]: bad })), DEFAULTS, bad);
  assert.deepEqual(loadPrefs({ getItem() { throw new Error("denied"); } }), DEFAULTS);
});

test("prefs round-trip and a failing store is swallowed", () => {
  const s = memStore();
  const p = { ...DEFAULTS, palette: "void", retro: true, texture: "none" };
  savePrefs(s, p);
  assert.ok(s.m.has("tyson-prefs"));
  assert.deepEqual(loadPrefs(s), p);
  assert.doesNotThrow(() => savePrefs({ setItem() { throw new Error("full"); } }, p));
});

test("fonts offered are only vendored families", () => {
  const css = readFileSync(new URL("./fonts/fonts.css", import.meta.url), "utf8");
  for (const f of [...OPTIONS.fonts, ...OPTIONS.monos]) assert.ok(css.includes(`font-family: "${f}"`), f);
  assert.ok(OPTIONS.fonts.includes("Titillium Web") && OPTIONS.monos.includes("JetBrains Mono"));
});

test("Calm sets the calm class on html; Full clears it", () => {
  const d = fakeDoc();
  applyPrefs(d, { ...DEFAULTS, motion: "calm" }, mm(false));
  assert.ok(d.cls.has("calm"));
  applyPrefs(d, DEFAULTS, mm(false));
  assert.ok(!d.cls.has("calm"));
});

test("prefers-reduced-motion also sets calm", () => {
  const d = fakeDoc();
  applyPrefs(d, DEFAULTS, mm(true));
  assert.ok(d.cls.has("calm"));
  assert.doesNotThrow(() => applyPrefs(fakeDoc(), DEFAULTS));
});

test("apply sets palette, fonts and switches", () => {
  const d = fakeDoc();
  applyPrefs(d, { ...DEFAULTS, palette: "glass", font: "Oxanium", mono: "Share Tech Mono", retro: true, sweep: false, texture: "none" }, mm(false));
  assert.equal(d.attrs.palette, "glass");
  assert.match(d.vars["--t"], /^"Oxanium"/);
  assert.match(d.vars["--mono"], /^"Share Tech Mono"/);
  for (const c of ["retro", "no-sweep", "no-texture"]) assert.ok(d.cls.has(c), c);
  applyPrefs(d, DEFAULTS, mm(false));
  for (const c of ["retro", "no-sweep", "no-texture"]) assert.ok(!d.cls.has(c), c);
});

test("palettes change chrome only: no data colour is defined in palettes.css", () => {
  const css = readFileSync(new URL("./css/palettes.css", import.meta.url), "utf8");
  assert.deepEqual(DATA_VARS, ["--orange", "--red", "--crit"]);
  for (const v of DATA_VARS) assert.ok(!css.includes(v + ":"), v);
  for (const p of OPTIONS.palettes) if (p.id !== "teal") assert.ok(css.includes(`html[data-palette="${p.id}"]`), p.id);
  const base = readFileSync(new URL("./css/base.css", import.meta.url), "utf8");
  for (const v of DATA_VARS) assert.ok(base.includes(v + ":"), v);
});
