import test from "node:test";
import assert from "node:assert/strict";
import { PARITY_PORT, chromeArgs, chromeCandidates, resolveMode, defaultPoolSize, OFFSCREEN, moveOffscreen } from "./chrome.mjs";

const URL9223 = "http://localhost:9223";

test("chromeArgs: exactly the dedicated-profile flags", () => {
  assert.deepEqual(chromeArgs("C:\\Users\\a\\AppData\\Local"), [
    "--remote-debugging-port=9223",
    "--user-data-dir=C:\\Users\\a\\AppData\\Local\\tyson-parity-chrome",
    "--no-first-run", "--no-default-browser-check", "--start-minimized",
    "--disable-backgrounding-occluded-windows", "--disable-renderer-backgrounding",
    "--disable-background-timer-throttling", "--disable-features=CalculateNativeWinOcclusion",
    "about:blank",
  ]);
  assert.equal(PARITY_PORT, 9223);
});

test("chromeCandidates: LOCALAPPDATA install first, Program Files second", () => {
  assert.deepEqual(chromeCandidates("/mnt/c/Users/a/AppData/Local"), [
    "/mnt/c/Users/a/AppData/Local/Google/Chrome/Application/chrome.exe",
    "/mnt/c/Program Files/Google/Chrome/Application/chrome.exe",
  ]);
  assert.deepEqual(chromeCandidates(""), ["/mnt/c/Program Files/Google/Chrome/Application/chrome.exe"]);
});

test("resolveMode: PARITY_CDP set and empty forces headless, nothing probed", async () => {
  const m = await resolveMode({ env: { PARITY_CDP: "" }, hasMnt: true, probe: async () => assert.fail("probed"), start: async () => assert.fail("started") });
  assert.equal(m.cdp, "");
});

test("resolveMode: PARITY_CDP url is used as is", async () => {
  const m = await resolveMode({ env: { PARITY_CDP: "http://h:1" }, hasMnt: true, probe: async () => assert.fail("probed"), start: async () => assert.fail("started") });
  assert.equal(m.cdp, "http://h:1");
});

test("resolveMode: no /mnt/c means headless", async () => {
  const m = await resolveMode({ env: {}, hasMnt: false, probe: async () => assert.fail("probed"), start: async () => assert.fail("started") });
  assert.equal(m.cdp, "");
});

test("resolveMode: port already answering is reused without starting", async () => {
  const m = await resolveMode({ env: {}, hasMnt: true, probe: async (u) => { assert.equal(u, URL9223 + "/json/version"); return true; }, start: async () => assert.fail("started") });
  assert.equal(m.cdp, URL9223);
});

test("resolveMode: starts chrome, waits for the port, then uses it", async () => {
  let started = 0, probes = 0, slept = 0;
  const m = await resolveMode({
    env: {}, hasMnt: true,
    probe: async () => ++probes > 3, start: async () => { started++; },
    sleep: async () => { slept++; },
  });
  assert.equal(m.cdp, URL9223);
  assert.equal(started, 1);
  assert.ok(slept >= 2);
});

test("resolveMode: start throws -> headless with a reason", async () => {
  const m = await resolveMode({ env: {}, hasMnt: true, probe: async () => false, start: async () => { throw new Error("no chrome"); }, sleep: async () => {} });
  assert.equal(m.cdp, "");
  assert.match(m.reason, /no chrome/);
});

test("resolveMode: port never opens -> headless after the wait", async () => {
  let probes = 0;
  const m = await resolveMode({ env: {}, hasMnt: true, probe: async () => { probes++; return false; }, start: async () => {}, sleep: async () => {}, waitMs: 1000, stepMs: 250 });
  assert.equal(m.cdp, "");
  assert.ok(probes >= 4 && probes <= 7, "probes " + probes);
});

test("defaultPoolSize: 12 on CDP, 4 headless, PARITY_BROWSERS wins", () => {
  assert.equal(defaultPoolSize("http://x", {}), 12);
  assert.equal(defaultPoolSize("", {}), 4);
  assert.equal(defaultPoolSize("http://x", { PARITY_BROWSERS: "6" }), 6);
  assert.equal(defaultPoolSize("", { PARITY_BROWSERS: "0" }), 4);
});

test("moveOffscreen: getWindowForTarget then setWindowBounds off-screen, never minimized", async () => {
  const calls = [];
  const ctx = { newCDPSession: async () => ({ send: async (m, p) => { calls.push([m, p]); return { windowId: 7 }; }, detach: async () => {} }) };
  await moveOffscreen(ctx, {});
  assert.deepEqual(calls.map((c) => c[0]), ["Browser.getWindowForTarget", "Browser.setWindowBounds"]);
  assert.deepEqual(calls[1][1], { windowId: 7, bounds: { left: -32000, top: -32000 } });
});
test("moveOffscreen: errors are swallowed", async () => {
  await moveOffscreen({ newCDPSession: async () => { throw new Error("x"); } }, {});
});
