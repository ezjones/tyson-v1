import test from "node:test";
import assert from "node:assert/strict";
import { NAV, footerModel, freshLayout, loadLayout, saveLayout, LAYOUT_KEY, tileRects, altKey, powerOnOnce, layoutFor, PHONE_MAX } from "./shell.js";
import { readFileSync, readdirSync } from "node:fs";
const HERE = new URL(".", import.meta.url);
const read = (rel) => readFileSync(new URL(rel, HERE), "utf8");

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

// ---- phone, Calm audit, layout picker ----

test("narrow width selects the phone layout, 900 and up the desk", () => {
  assert.equal(PHONE_MAX, 900);
  assert.equal(layoutFor(390), "phone");
  assert.equal(layoutFor(899), "phone");
  assert.equal(layoutFor(900), "desk");
  assert.equal(layoutFor(1440), "desk");
  assert.equal(layoutFor(undefined), "desk");
  assert.equal(layoutFor(NaN), "desk");
});

test("the phone CSS breakpoint is the same 900 px for shell and window manager", () => {
  for (const f of ["css/shell.css", "css/wm.css"]) {
    assert.match(read(f), /@media \(max-width:899px\)/, f);
    assert.doesNotMatch(read(f), /max-width:860px/, f);
  }
});

test("the sidebar layout picker is gone, Alt keys keep the modes", () => {
  const src = read("shell.js");
  for (const gone of ['id="mode"', 'id="lay"', "data-mode", "data-lay", ">Tile<", ">Float<", "d.mode", "d.lay"]) {
    assert.ok(!src.includes(gone), "shell.js still has " + gone);
  }
  const l = freshLayout();
  assert.notEqual(altKey(l, "l", null), l, "Alt+l still cycles the tile layout");
});

const cssFiles = () => readdirSync(new URL("css/", HERE)).filter((f) => f.endsWith(".css")).map((f) => [f, read("css/" + f)]);

test("Calm removes every keyframe class", () => {
  const motion = read("css/motion.css");
  // the one universal Calm rule kills every animation, and Calm has a single allowed animation: the short fade
  assert.match(motion, /html\.calm \*,html\.calm \*:before,html\.calm \*:after\{animation:none!important;/);
  assert.match(motion, /@media \(prefers-reduced-motion:reduce\)\{\*,\*:before,\*:after\{animation:none!important;/);
  const allowed = new Set(["calmfade"]);
  for (const [f, css] of cssFiles()) {
    // every animation declaration outside motion.css must be reachable by those universal !important rules,
    // so none may itself be !important (which would win by order) or sit under a Calm-proof selector
    for (const m of css.matchAll(/animation\s*:\s*([^;}]*)/g)) {
      if (f === "motion.css") continue;
      assert.ok(!/!important/.test(m[1]), f + ": animation with !important: " + m[1]);
    }
    for (const m of css.matchAll(/html\.calm[^{]*\{[^}]*animation\s*:\s*([a-z0-9_-]+)/gi)) {
      if (m[1] !== "none") assert.ok(allowed.has(m[1]), f + ": Calm animation " + m[1]);
    }
  }
  const kf = [];
  for (const [f, css] of cssFiles()) for (const m of css.matchAll(/@keyframes\s+([\w-]+)/g)) kf.push(m[1]);
  assert.ok(kf.includes("wopen") && kf.includes("roll") && kf.includes("flick"));
  assert.ok(!/transition:(?![^;}]*opacity)[^;}]*!important/.test(motion.replace(/transition:opacity \.16s ease-out!important/g, "")), "Calm transitions are opacity only");
});

test("every el.animate path in the shell sits behind the Calm check", () => {
  const src = read("shell.js");
  const calmGate = /const calm = \(\) =>[^;]*prefers-reduced-motion[^;]*;/;
  assert.match(src, calmGate, "calm() reads Calm and prefers-reduced-motion");
  const fn = (name) => src.slice(src.indexOf("function " + name + "("), src.indexOf("\n  }\n", src.indexOf("function " + name + "(")));
  assert.match(fn("reveal"), /if \(calm\(\)\) \{.*160/, "reveal is a 160 ms fade in Calm");
  assert.ok(fn("reveal").indexOf("calm()") < fn("reveal").indexOf("morph("), "morph only after the Calm check");
  assert.match(fn("powerOn"), /^function powerOn\(\) \{\s*if \(calm\(\)/, "power-on is skipped in Calm");
  // morph is only called from reveal, and animate lives only in morph, reveal and powerOn
  assert.equal(src.split("morph(").length - 1, 2, "morph defined once, called once");
  const inFns = fn("morph") + fn("reveal") + fn("powerOn");
  assert.equal(src.split(".animate(").length, inFns.split(".animate(").length, "no animate outside morph, reveal, powerOn");
});

test("the phone gets no window manager and still 3D", () => {
  const src = read("shell.js");
  assert.match(src, /layoutFor\(/);
  assert.match(src, /classList\.toggle\("phone"/);
  assert.match(read("css/wm.css"), /body\.phone/);
});

test("phone Home is one column under 900 px: scene, readout, Needs you, then loops and builds", () => {
  const css = read("css/home.css");
  const m = css.match(/@media \(max-width:899px\)\{([\s\S]*?)\n\}/) || css.match(/@media \(max-width:899px\)\{(.*)\}/);
  assert.ok(m, "home.css needs a viewport media query at 899px (a container query cannot restyle its own container)");
  assert.match(m[1], /\.home\{[^}]*grid-template-columns:minmax\(0,1fr\)/);
  assert.match(css, /body\.phone \.home\{[^}]*grid-template-columns:minmax\(0,1fr\)/);
  const src = read("pages/home.js");
  const at = (s) => src.indexOf(s, src.indexOf("export function homeView"));
  assert.ok(at("data-scene=\"fleet\"") < at("readout(") && at("readout(") < at("needsSection(") && at("needsSection(") < at("loopsPane(") && at("loopsPane(") < at("buildsPane("));
});
