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

// Task 12a (settings, fonts): pure, exported; no DOM.
test("FONTS and MONOS name vendored faces only: no remote spec, the nine and three the settings offer", () => {
  assert.deepEqual(Object.keys(m.FONTS), ["titillium", "jura", "michroma", "oxanium", "chakra", "tektur", "syncopate", "rajdhani", "iosevka"]);
  assert.deepEqual(Object.keys(m.MONOS), ["jetbrains", "iosevka", "sharetech"]);
  const all = JSON.stringify([m.FONTS, m.MONOS]);
  assert.doesNotMatch(all, /wght@|@iosevka|Share\+Tech|Chakra\+Petch/, "no Google Fonts spec survives");
});

test("loadFont is a no-op: the faces are in fonts.css", () => {
  need("loadFont");
  assert.equal(m.loadFont("Jura:wght@300"), undefined);
  assert.equal(m.loadFont(null), undefined);
});

const PREF0 = { pal: "teal", sweep: "on", texture: "on", motion: "full", retro: "off", font: "titillium", mono: "jetbrains" };

test("settingsBody is an html`` template with every control and exactly one selected per group", async () => {
  need("settingsBody");
  const { Tpl } = await import("./html.js");
  const t = m.settingsBody(PREF0);
  assert.ok(t instanceof Tpl);
  const s = String(t);
  assert.match(s, /^<h2>Settings<\/h2>/);
  for (const k of ["pal", "font", "mono", "retro", "sweep", "texture", "motion"]) assert.ok(s.includes(`data-set="${k}:`), k);
  assert.equal((s.match(/data-set="pal:/g) || []).length, 8);
  assert.equal((s.match(/data-set="font:/g) || []).length, 9);
  assert.equal((s.match(/data-set="mono:/g) || []).length, 3);
  assert.match(s, /<button data-set="font:titillium" class="on" style="font-family:'Titillium Web'">Titillium<\/button>/);
  assert.match(s, /<button data-set="pal:amber" class=""><i class="sw" style="background:#ee8a4c"><\/i>Amber<\/button>/);
  assert.equal((s.match(/class="on"/g) || []).length, 7, "one on per group");
  assert.match(String(m.settingsBody({ ...PREF0, pal: "amber", motion: "calm" })), /data-set="pal:amber" class="on"/);
});

test("settingsBody escapes a hostile preference (localStorage is not trusted)", () => {
  const s = String(m.settingsBody({ ...PREF0, pal: '"><img src=x onerror=alert(1)>', font: "<script>x</script>" }));
  assert.ok(!s.includes("<img"), s);
  assert.ok(!s.includes("<script"), s);
});

test("deepLink: #/loops/<id> selects that loop by id (fixture or live), #/backlog lands on Work, #/brain on Learning", () => {
  need("deepLink");
  const data = { loops: [{ id: "betaweb/site-chat" }, { id: "rcache/fast-gate" }], builds: [], items: [] };
  assert.deepEqual(m.deepLink("#/loops/rcache%2Ffast-gate", data), { ws: 3, log: false, loop: 1, step: null });
  assert.equal(m.deepLink("#/backlog", data).ws, 2);
  assert.equal(m.deepLink("#/brain", data).ws, 5);
  assert.equal(m.deepLink("#/log", data).log, true);
  assert.equal(m.deepLink("#/garbage", data).ws, 1);
});
