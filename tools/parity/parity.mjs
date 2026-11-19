#!/usr/bin/env node
// Parity check: the real hub page against the TYSON//OS prototype, screen by screen.
//   node tools/parity/parity.mjs [--all] [--strict] [--out DIR] [--only id,id]
// Default: self-parity (prototype vs prototype, every screen) plus parity for screens marked "ported".
// --all: parity for every screen. --strict: --all, and fails if any screen is not ported.
// Legs (PARITY_LEGS=fixture,live,soak,drop,empty,hostile, default all): live = the page on the stub api (tools/parity/serve
// -mode live) against the prototype, masks tagged "leg": "live" apply; soak/drop = 50 loop events and a dropped event stream;
// empty = no data at all; hostile = screens with "hostile": true (or PARITY_HOSTILE=id,id) on injection data.
// Exit 0 passed, 1 failed. Needs only 127.0.0.1 and the cached playwright chromium; see the plan, Task 1.
import { chromium } from "playwright-core";
import { realMode, defaultPoolSize, moveOffscreen } from "./chrome.mjs";

let ON_CDP = false;
const placed = async (ctx) => { const page = await ctx.newPage(); if (ON_CDP) await moveOffscreen(ctx, page); return page; };
import { execFileSync, spawn } from "node:child_process";
import { existsSync, mkdirSync, mkdtempSync, readFileSync, rmSync, writeFileSync } from "node:fs";
import os from "node:os";
import path from "node:path";
import vm from "node:vm";
import { fileURLToPath } from "node:url";
import { LIMITS, applyPatch, brainFromCommits, coverage, duplicates, emptyFailures, fontsCSS, frameName, frameVerdict, hostileData, hostileFailures, assertFailures, actionMissNote, cropsWindows, maskApplies, navLabel, viewportsFor, parseArgs, parseCommits, rewriteBoard, soakFailures, withMaskLeg } from "./lib.mjs";

const HERE = path.dirname(fileURLToPath(import.meta.url));
const ROOT = execFileSync("git", ["rev-parse", "--show-toplevel"], { cwd: HERE, encoding: "utf8" }).trim();
const DATA_FILES = ["data.js", "board.js", "steps.js", "jobs.js"];
const VIEWPORTS = [{ width: 1440, height: 900 }, { width: 390, height: 844 }];
const THREE = path.join(HERE, "node_modules/three/build/three.min.js");
const sleep = (ms) => new Promise((r) => setTimeout(r, ms));
const loadJSON = (f) => JSON.parse(readFileSync(path.join(HERE, f), "utf8"));
const fail = (msg) => { console.error(msg); process.exit(1); };

// ---- fixture data ----
function dataDir() {
  if (process.env.PARITY_DATA) return path.resolve(process.env.PARITY_DATA);
  const common = execFileSync("git", ["rev-parse", "--path-format=absolute", "--git-common-dir"], { cwd: ROOT, encoding: "utf8" }).trim();
  return path.resolve(common, "..", "docs/design/tyson-os");
}

function buildFixture(dir, patches) {
  const win = {};
  for (const f of DATA_FILES) vm.runInNewContext(rewriteBoard(readFileSync(path.join(dir, f), "utf8")), { window: win }, { filename: f });
  win.BRAIN = brainFromCommits(parseCommits(readFileSync(path.join(ROOT, "docs/design/tyson-os/app.js"), "utf8")), "2026-10-20");
  for (const p of patches) applyPatch(win, p);
  if (!win.SNAP || typeof win.SNAP.at !== "number") throw new Error("data.js did not define window.SNAP.at");
  return win;
}

// ---- browser pieces ----
async function precheck(browser) {
  const ctx = await browser.newContext();
  const page = await placed(ctx);
  const ok = await Promise.race([
    page.evaluate(() => !!document.createElement("canvas").getContext("webgl")),
    new Promise((r) => setTimeout(() => r(false), 30000)),
  ]);
  await ctx.close();
  if (!ok) fail("parity: no WebGL in the cached chromium (expected chromium_headless_shell-1228 with --enable-unsafe-swiftshader)");
}

let SERVE_BIN = null;
function buildServe() {
  const tmp = mkdtempSync(path.join(os.tmpdir(), "parity-serve-"));
  SERVE_BIN = { tmp, bin: path.join(tmp, "serve") };
  execFileSync("go", ["build", "-o", SERVE_BIN.bin, "./tools/parity/serve"], { cwd: ROOT, env: { ...process.env, CGO_ENABLED: "0" }, stdio: "inherit" });
}

// One server process: the page (fixture mode, or live on the stub api with extra = ["-mode","live","-data",dir] / ["-mode","live","-empty"]) and the prototype.
function startServe(protoDir, extra = []) {
  const child = spawn(SERVE_BIN.bin, ["-proto", protoDir, "-fonts", path.join(ROOT, "internal/ui/app/fonts"), ...extra], { cwd: ROOT, stdio: ["pipe", "pipe", "inherit"] });
  return new Promise((resolve, reject) => {
    let buf = "";
    child.stdout.on("data", (d) => {
      buf += d;
      const i = buf.indexOf("\n");
      if (i >= 0) {
        try { resolve({ ...JSON.parse(buf.slice(0, i)), stop: () => child.stdin.end() }); } catch (e) { reject(e); }
      }
    });
    child.on("exit", (c) => reject(new Error("parity serve exited " + c)));
  });
}

// Routes: the prototype's two CDN hosts are answered from disk; every other off-origin request is aborted.
async function route(ctx, side, origin, protoOrigin, rec, live) {
  const fonts = readFileSync(path.join(ROOT, "internal/ui/app/fonts/fonts.css"), "utf8");
  const three = readFileSync(THREE);
  // Live: the page's own requests (hundreds of step replays) go straight to the stub, not through this handler.
  const match = live ? (u) => u.origin !== origin || u.pathname === "/favicon.ico" : () => true;
  await ctx.route((u) => match(u), async (r) => {
    const u = new URL(r.request().url());
    if (u.origin === origin) {
      if (u.pathname === "/favicon.ico") return r.fulfill({ status: 204 });
      return r.continue();
    }
    if (side === "proto") {
      if (u.hostname === "cdnjs.cloudflare.com" && u.pathname.endsWith("/three.js/r128/three.min.js")) {
        return r.fulfill({ status: 200, contentType: "text/javascript", body: three, headers: { "Access-Control-Allow-Origin": "*" } });
      }
      if (u.hostname === "fonts.googleapis.com" || (u.hostname === "cdn.jsdelivr.net" && u.pathname.includes("iosevka"))) {
        return r.fulfill({ status: 200, contentType: "text/css", body: fontsCSS(fonts, protoOrigin + "/__fonts/"), headers: { "Access-Control-Allow-Origin": "*" } });
      }
    }
    rec.aborted.add(u.href);
    if (side === "page") rec.errors.push("request off its own origin: " + u.href);
    return r.abort();
  });
}

// A step replay the stub does not hold is a 404 the page expects (live.js: "no replay kept").
const expected404 = (url) => /\/api\/loops\/.*[?&]step=\d+/.test(url);

function watch(page, side, rec, live) {
  page.on("console", (m) => {
    if (m.type() === "warning" && /webgl/i.test(m.text())) rec.warnings.push(m.text().slice(0, 200));
    if (m.type() !== "error") return;
    if (rec.aborted.has(m.location().url)) return;
    if (live && expected404(m.location().url) && /404/.test(m.text())) return;
    rec.errors.push("console error: " + m.text().slice(0, 200));
  });
  page.on("pageerror", (e) => rec.errors.push("pageerror: " + String(e.message || e).slice(0, 200)));
  page.on("requestfailed", (r) => { if (!rec.aborted.has(r.url()) && !(live && new URL(r.url()).pathname === "/api/events")) rec.errors.push("request failed: " + r.url() + " " + (r.failure()?.errorText || "")); });
  const counted = (r) => { const p = new URL(r.url()).pathname; return p.startsWith("/api/") && p !== "/api/events"; };
  page.on("request", (r) => { if (counted(r)) rec.inflight++; });
  page.on("requestfinished", (r) => { if (counted(r)) rec.inflight--; });
  page.on("requestfailed", (r) => { if (counted(r)) rec.inflight--; });
  page.on("response", (r) => { if (r.status() >= 400 && !(live && r.status() === 404 && expected404(r.url()))) rec.errors.push("response " + r.status() + ": " + r.url()); });
  page.on("request", (r) => { if (side === "page" && !live && new URL(r.url()).pathname.startsWith("/api/")) rec.errors.push("/api request in fixture mode: " + r.url()); });
}

// ---- in-page helpers (serialized into the page) ----
const probe = ({ masks }) => {
  const vis = (e) => {
    if (!e.getClientRects().length) return false;
    const cs = getComputedStyle(e);
    return cs.visibility !== "hidden" && cs.display !== "none";
  };
  const box = (e) => { const r = e.getBoundingClientRect(); return { x: r.x, y: r.y, w: r.width, h: r.height }; };
  const maskRects = {}, maskEls = [];
  for (const m of masks) {
    maskRects[m.id] = [];
    for (const e of document.querySelectorAll(m.sel)) { maskEls.push(e); if (vis(e)) maskRects[m.id].push(box(e)); }
  }
  const anims = new Set();
  for (const a of document.getAnimations()) {
    const t = a.effect && a.effect.target;
    if (a.animationName && t && !maskEls.some((m) => m.contains(t))) anims.add(a.animationName);
  }
  const canvases = [];
  const seen = new Map();
  for (const c of document.querySelectorAll("canvas")) {
    if (!vis(c)) continue;
    const w = c.closest(".win");
    const scope = w ? w.id : "";
    const n = seen.get(scope) || 0;
    seen.set(scope, n + 1);
    canvases.push({ key: c.id || `${scope}#${n}`, rect: box(c) });
  }
  const wins = [...document.querySelectorAll("#desk .win")].filter(vis);
  const emptyWb = wins.filter((w) => { const b = w.querySelector(".wb"); return b && vis(b) && b.innerText.trim() === ""; }).map((w) => w.id);
  return { maskRects, anims: [...anims], canvases, wins: wins.map((w) => w.id), emptyWb };
};

const click = ({ side, nav, actions }) => {
  const miss = [];
  if (nav) {
    const nvs = [...document.querySelectorAll("#dock .nv")];
    const lead = (e) => e.textContent.replace(/^[\d\s]+/, "");
    const present = ["Work", "Learning"].filter((l) => nvs.some((e) => lead(e).startsWith(l)));
    const want = side === "page" && nav === "Backlog" && present.includes("Work") ? "Work" : side === "page" && nav === "Brain" && present.includes("Learning") ? "Learning" : nav;
    const el = nvs.find((e) => lead(e).startsWith(want));
    if (el) el.click(); else miss.push("dock " + want);
  }
  return miss;
};
const clickSel = ({ sel, nth }) => {
  const el = document.querySelectorAll(sel)[nth || 0];
  if (el) el.click();
  return !!el;
};

// Live mode: waits, with the fake clock stopped, until no /api request (the event stream apart) has been in flight for 80 ms.
async function drain(page, rec, maxMs = 15000) {
  let calm = 0;
  for (let t = 0; t < maxMs && calm < 2; t += 40) {
    await sleep(40);
    calm = rec.inflight === 0 ? calm + 1 : 0;
  }
}

// Live mode: the fake clock moves in 10 ms steps, with short real pauses for the network, until the page has nothing
// in flight (live.settled(), two checks in a row). Returns the fake ms it took, so the caller can keep the timeline.
async function settle(page, maxMs = 8000) {
  let spent = 0, calm = 0;
  while (spent < maxMs) {
    await sleep(25);
    const ok = await page.evaluate(() => typeof window.TYSON_SETTLED !== "function" || !!window.TYSON_SETTLED());
    calm = ok ? calm + 1 : 0;
    if (calm >= 2) break;
    await page.clock.runFor(10);
    spent += 10;
  }
  return spent;
}

// ---- one capture session: one fresh context, one side, one screen, one viewport ----
// opts.live: the page is on the stub api (no injected data); opts.after({page, run, rec}) runs after the screen's
// actions, its result is out.extra.
async function session(browser, side, origin, protoOrigin, fixture, screen, vp, masksFor, opts = {}) {
  const live = !!opts.live;
  const T0 = Date.now(); const lap = (m) => process.env.PARITY_TRACE && process.stderr.write(`  [${side} ${screen.id}@${vp.width}] ${m} +${Date.now() - T0} ms\n`);
  const rec = { errors: [], warnings: [], aborted: new Set(), inflight: 0 };
  const ctx = await browser.newContext({ viewport: vp, deviceScaleFactor: 1, reducedMotion: "no-preference" });
  await route(ctx, side, origin, protoOrigin, rec, live);
  const page = await placed(ctx);
  watch(page, side, rec, live);
  await page.clock.install({ time: fixture.SNAP.at - 20000 });
  const inject = live ? "" : `Object.assign(window, ${JSON.stringify(fixture)}); window.TYSON_FIXTURE = 1; `;
  await page.addInitScript(`${inject}window.__PARITY_BASE = ${fixture.SNAP.at}; window.__PARITY_FRAME = ${process.env.PF || 16};`);
  await page.addInitScript({ path: path.join(HERE, "drive.js") });
  await page.clock.pauseAt(fixture.SNAP.at);
  const loaded = live ? page.waitForResponse((r) => new URL(r.url()).pathname === "/api/brain", { timeout: 60000 }) : null;
  await page.goto(origin + "/", { waitUntil: "load" });
  if (loaded) await loaded;
  await page.waitForSelector("#desk .win", { state: "visible", timeout: 180000 });
  // Fonts and other real-time loads must finish before the fake clock first moves, or they land in different frames.
  for (let i = 0; i < 2; i++) {
    await page.evaluate(() => document.fonts.ready.then(() => 1));
    await new Promise((r) => setTimeout(r, 400));
  }
  lap("ready");
  const out = { side, frames: [], errors: rec.errors, warnings: rec.warnings, notes: [], extra: null };
  // Live: after every clock move the page's fetches finish in real time with the fake clock stopped (drain), so both
  // legs capture at the same fake instants.
  if (live) await drain(page, rec);
  // runFor lets real network replies in between fake timers, so a long run is not repeatable on a live page: it moves in
  // 250 ms steps (live.js's redraw gap) with a drain after each.
  const run = async (ms) => {
    if (!live) { if (ms > 0) await page.clock.runFor(ms); return; }
    for (let left = ms; left > 0; left -= 250) {
      await page.clock.runFor(Math.min(250, left));
      await drain(page, rec);
    }
  };
  const times = screen.times;
  if (screen.nav || screen.actions.length || screen.hash) {
    await run(3000);
    const target = side === "page" && screen.sidePatch ? screen.sidePatch : screen;
    if (screen.nav) for (const m of await page.evaluate(click, { side, nav: screen.nav, actions: [] })) out.notes.push("not found: " + m);
    await run(800);
    // A screen with a hash: the page opens it by hash (the route under test), the prototype, which has no routes, clicks.
    if (screen.hash && side === "page") {
      await page.evaluate((h) => { location.hash = h; }, screen.hash);
      await run(800);
    }
    for (const a of screen.hash && side === "page" ? [] : screen.actions) {
      let ok = await page.evaluate(clickSel, a);
      if (!ok && side === "page" && a.sel === '[data-act="settings"]') ok = await page.evaluate(clickSel, { sel: '[data-nav="settings"]' });
      if (!ok && side === "proto" && screen.protoLacks && a.protoFocus) await page.evaluate((s) => { const e = document.querySelector(s); if (e) e.dispatchEvent(new PointerEvent("pointerdown", { bubbles: true })); }, a.protoFocus);
      if (!ok) { const n = actionMissNote(side, screen, a.sel); if (n) out.notes.push(n); }
      await run(800);
    }
    void target;
  }
  if (opts.after) out.extra = await opts.after({ page, run, rec, origin, settle: () => settle(page) });
  let prev = 0;
  for (let i = 0; i < times.length; i++) {
    await run(times[i] - prev);
    prev = times[i];
    await page.evaluate(() => document.fonts.ready.then(() => 1));
    await page.evaluate(() => window.__paritySweep());
    const applicable = masksFor(times[i]);
    // A mask with "pinHeight" fixes the height of the section it hides on both pages: the section is covered, but its natural
    // height (sample text vs the real empty frame) would push everything under it (the compared chart) to different offsets.
    // Scrollbars are hidden on both pages: the Windows GPU Chrome draws a thin classic scrollbar (10 px, a thumb sized by the
    // window's content height) where headless SwiftShader draws none, so the same frames passed in one browser and failed in the
    // other on content the masks already declare different. Scroll chrome is the browser's, not the page's.
    const pins = ["*{scrollbar-width:none!important}"].concat(applicable.filter((m) => m.pinHeight).map((m) => `${m.sel}{height:${m.pinHeight}px!important;min-height:${m.pinHeight}px!important;box-sizing:border-box!important;overflow:hidden!important}`)).join("\n");
    await page.evaluate((css) => { let st = document.getElementById("__parityPins"); if (!st) { st = document.createElement("style"); st.id = "__parityPins"; document.head.appendChild(st); } st.textContent = css; }, pins);
    const info = await page.evaluate(probe, { masks: applicable.map((m) => ({ id: m.id, sel: m.sel })) });
    const frame = { t: times[i], png: await page.screenshot({ type: "png" }), info, wins: [] };
    if (vp.width < 860 && i === times.length - 1) {
      // Window shots on a viewport tall enough to hold the page: no scrolling, no fixed overlays at odd offsets.
      const tall = await page.evaluate(() => Math.max(innerHeight, document.getElementById("desk").scrollHeight + document.getElementById("desk").getBoundingClientRect().top));
      await page.setViewportSize({ width: vp.width, height: Math.min(tall, 8000) });
      await run(500);
      await page.evaluate(() => document.fonts.ready.then(() => 1));
      await page.evaluate(() => window.__paritySweep());
      // Window shots start on whole pixels: a window's offset in the stacked column carries the fractional height of the windows above it (a
      // masked section's height differs between the pages), and Chrome snaps text and canvases differently at different fractions (a 1 px shift).
      // The open modal's scrim is fixed to the viewport and the modal is 82% of its height, so on the stretched viewport it lands on the window
      // shots at an offset that depends on the page's height; the modal itself is compared in the viewport frames, so the window shots leave it out.
      await page.evaluate(() => { const sc = document.getElementById("scrim"); if (sc) sc.style.setProperty("display", "none", "important"); });
      await page.evaluate((ids) => ids.forEach((id) => { const e = document.getElementById(id); const r = e.getBoundingClientRect(); e.style.setProperty("margin-top", 10 + Math.ceil(r.y) - r.y + "px", "important"); }), info.wins);
      await run(100);
      // The frame's masks apply to the window shots too (their rects, moved into each window's own frame).
      const winInfo = await page.evaluate(probe, { masks: applicable.map((m) => ({ id: m.id, sel: m.sel })) });
      for (const id of info.wins) {
        const rect = await page.evaluate((i) => { const r = document.getElementById(i).getBoundingClientRect(); return { x: r.x, y: r.y, w: r.width, h: r.height }; }, id);
        // A mask with "cropBelow" ends the window shot where its first box inside the window starts: the section it hides has
        // a different height on the page, and everything under it is that section, so both shots stop there (nothing else is cut).
        const cuts = applicable.filter((m) => m.cropBelow).flatMap((m) => winInfo.maskRects[m.id] || []).filter((r) => r.x < rect.x + rect.w && r.x + r.w > rect.x && r.y > rect.y && r.y < rect.y + rect.h).map((r) => r.y - rect.y);
        if (cuts.length) rect.h = Math.max(1, Math.floor(Math.min(...cuts)));
        const png = rect.w > 0 && rect.h > 0 ? await page.screenshot({ type: "png", clip: { x: rect.x, y: rect.y, width: rect.w, height: rect.h } }).catch(() => null) : null;
        const maskRects = Object.fromEntries(Object.entries(winInfo.maskRects).map(([k, rs]) => [k, rs.map((r) => ({ x: r.x - rect.x, y: r.y - rect.y, w: r.w, h: r.h }))]));
        frame.wins.push({ id, png, rect: { x: 0, y: 0, w: rect.w, h: rect.h }, maskRects });
      }
    }
    lap("frame " + times[i] + (process.env.PARITY_TRACE === "2" ? " anims " + info.anims.join(",") : ""));
    out.frames.push(frame);
  }
  if (opts.asserts && screen.asserts && screen.asserts.length) {
    const got = await page.evaluate((sels) => Object.fromEntries(sels.map((s) => [s, [...document.querySelectorAll(s)].map((e) => e.textContent.trim())])), screen.asserts.map((a) => a.sel));
    out.assertFails = assertFailures(screen.asserts, got);
  }
  lap("done");
  await ctx.close();
  return out;
}

// ---- the extra legs (live mode on a stub api, or hostile data in fixture mode) ----
const post = (origin, p) => fetch(origin + p, { method: "POST" }).then((r) => { if (!r.ok) throw new Error(`POST ${p} -> ${r.status}`); });
const VP0 = VIEWPORTS[0];
const noMasks = () => [];

// What the page shows: text, windows and their bodies, the chrome the empty leg demands.
const chromeProbe = () => {
  const vis = (e) => e.getClientRects().length > 0 && getComputedStyle(e).visibility !== "hidden" && getComputedStyle(e).display !== "none";
  const wins = [...document.querySelectorAll("#desk .win")].filter(vis);
  const emptyWb = wins.filter((w) => { const b = w.querySelector(".wb"); return b && vis(b) && b.innerText.trim() === ""; }).map((w) => w.id);
  return { text: document.body.innerText, wins: wins.length, emptyWb };
};

const hostileProbe = () => ({
  pwned: !!window.PWNED,
  imgs: document.querySelectorAll('img[src="x"]').length,
  onAttrs: [...document.querySelectorAll("*")].filter((e) => [...e.attributes].some((a) => /^on/i.test(a.name))).length,
  jsHrefs: [...document.querySelectorAll("[href]")].filter((e) => /^\s*javascript:/i.test(e.getAttribute("href"))).length,
  text: document.body.innerText.toLowerCase().includes("<img src=x"),
});

// The soak: 50 loop events, 20 s of fake time; renderers, console and the open detail pane.
const soakAfter = (origin) => async ({ page, run, settle }) => {
  const hasDetail = () => page.evaluate(() => { const e = document.getElementById("w-detail"); return !!e && getComputedStyle(e).display !== "none"; });
  // Home has no detail pane and no visible loop to open one: its title stays null, and the other checks still run.
  if (!(await hasDetail()) && (await page.locator("[data-loop]:visible").count())) await page.locator("[data-loop]:visible").first().click({ timeout: 10000 });
  await run(800);
  const title = () => page.evaluate(() => { const n = document.querySelector("#w-detail .tb .nm"); return n ? n.textContent : null; });
  const title0 = await title();
  const gl = () => page.evaluate(() => (typeof window.TYSON_GL_LIVE === "function" ? window.TYSON_GL_LIVE() : -1));
  const gl0 = await gl();
  await post(origin, "/__stub/emit");
  for (let i = 0; i < 40; i++) await run(500);
  await settle();
  const t = await page.evaluate(() => {
    const vis = (e) => e.getClientRects().length > 0 && getComputedStyle(e).visibility !== "hidden" && getComputedStyle(e).display !== "none";
    const all = [...document.querySelectorAll("canvas")];
    return { gl: typeof window.TYSON_GL_LIVE === "function" ? window.TYSON_GL_LIVE() : -1, canvases: all.length, visible: all.filter(vis).length, all: all.map((c) => (c.id || c.closest(".win")?.id || "?") + (vis(c) ? "" : "(hidden)")).join(" ") };
  });
  return { ...t, gl0, title0, title1: await title() };
};

// The drop: the stream ends once; the page says so, comes back, and no loop row is doubled.
const dropAfter = (origin, uplink) => async ({ page, run, settle }) => {
  const why = [];
  const up = () => page.evaluate(() => (document.querySelector(".uplink") || { textContent: "" }).textContent);
  const rows = () => page.evaluate(() => [...document.querySelectorAll(".lrow .lw")].map((e) => e.textContent));
  const before = await rows();
  if (!before.length) why.push("no .lrow rows before the drop");
  await post(origin, "/__stub/drop");
  let seen = false;
  for (let i = 0; i < 60 && !seen; i++) { await page.clock.runFor(100); await sleep(100); seen = /reconnecting/i.test(await up()); }
  let back = false;
  for (let i = 0; i < 80 && !back; i++) { await page.clock.runFor(250); await sleep(100); back = /stable/i.test(await up()); }
  if (uplink) {
    if (!seen) why.push("uplink never showed ● reconnecting after the drop");
    if (!back) why.push("uplink did not return to ● stable");
  }
  await run(1500);
  // The reconnected stream delivers: an emit changes a row.
  await post(origin, "/__stub/emit");
  for (let i = 0; i < 12; i++) await run(500);
  await settle();
  const after = await rows();
  const dup = duplicates(after);
  if (dup.length) why.push("loop rows appear twice: " + dup.join(" | ").slice(0, 160));
  if (after.length !== before.length) why.push(`${before.length} loop rows before the drop, ${after.length} after`);
  const stub = await page.evaluate(() => /stub step/.test(document.body.innerText));
  if (!stub) why.push("after the reconnect an emit changed nothing on the page: the stream is dead");
  return { why, seen, back, uplink };
};

// ---- comparing (inside Chromium, with diff.mjs) ----
async function makeComparer(browser) {
  const ctx = await browser.newContext();
  const page = await placed(ctx);
  await page.goto("about:blank");
  const src = readFileSync(path.join(HERE, "diff.mjs"), "utf8").replace(/^export /gm, "");
  await page.addScriptTag({ content: src + "\n;window.__d = { diffRGBA, ink };" });
  const compare = (args) => page.evaluate(async ({ a, b, rects, canv }) => {
    const dec = async (s) => {
      const bin = atob(s), u = new Uint8Array(bin.length);
      for (let i = 0; i < bin.length; i++) u[i] = bin.charCodeAt(i);
      const bmp = await createImageBitmap(new Blob([u], { type: "image/png" }), { colorSpaceConversion: "none", premultiplyAlpha: "none" });
      const c = new OffscreenCanvas(bmp.width, bmp.height), x = c.getContext("2d", { willReadFrequently: true });
      x.drawImage(bmp, 0, 0);
      return { w: bmp.width, h: bmp.height, d: x.getImageData(0, 0, bmp.width, bmp.height).data };
    };
    const A = await dec(a), B = await dec(b);
    if (A.w !== B.w || A.h !== B.h) return { sizeMismatch: `${A.w}x${A.h} vs ${B.w}x${B.h}` };
    const r = window.__d.diffRGBA(A.d, B.d, A.w, A.h, rects);
    const oc = new OffscreenCanvas(A.w, A.h);
    oc.getContext("2d").putImageData(new ImageData(new Uint8ClampedArray(r.img), A.w, A.h), 0, 0);
    const blob = await oc.convertToBlob({ type: "image/png" });
    const u8 = new Uint8Array(await blob.arrayBuffer());
    let s = "";
    for (let i = 0; i < u8.length; i += 0x8000) s += String.fromCharCode.apply(null, u8.subarray(i, i + 0x8000));
    const inks = canv.map((c) => ({ key: c.key, a: c.a ? window.__d.ink(A.d, A.w, A.h, c.a) : 0, b: c.b ? window.__d.ink(B.d, B.w, B.h, c.b) : 0 }));
    return { ratio: r.ratio, worstBlock: r.worstBlock, diff: btoa(s), inks };
  }, args);
  return { compare, close: () => ctx.close() };
}

const b64 = (buf) => buf.toString("base64");
const INK = 0.002;

async function compareFrames(cmp, fa, fb, masks, sw, sh, capOverride, kind) {
  const rects = [];
  const used = [];
  for (const m of masks) {
    const pad = m.pad || 0; // a mask's own halo (a toast's drop shadow), in px
    const ra = [...(fa.info.maskRects[m.id] || []), ...(fb.info.maskRects[m.id] || [])].map((r) => ({ x: r.x - pad, y: r.y - pad, w: r.w + 2 * pad, h: r.h + 2 * pad }));
    if (ra.length) { rects.push(...ra); used.push(m.id); }
  }
  const canv = fa.info.canvases.map((c) => ({ key: c.key, a: c.rect, b: (fb.info.canvases.find((x) => x.key === c.key) || {}).rect }));
  const r = await cmp.compare({ a: b64(fa.png), b: b64(fb.png), rects, canv });
  if (r.sizeMismatch) return { ratio: 1, worstBlock: 1, why: ["image size differs: " + r.sizeMismatch], used, diff: null };
  const blank = r.inks.filter((i) => i.a > INK && !(i.b > INK)).map((i) => i.key);
  const missingAnims = fa.info.anims.filter((n) => !fb.info.anims.includes(n));
  const why = frameVerdict({ ratio: r.ratio, worstBlock: r.worstBlock, missingAnims: kind === "self" ? [] : missingAnims, blankCanvases: kind === "self" ? [] : blank, maskCover: coverage(sw, sh, rects), cap: capOverride });
  return { ratio: r.ratio, worstBlock: r.worstBlock, why, used, diff: Buffer.from(r.diff, "base64") };
}

function pageProblems(s) {
  const why = [...new Set(s.errors)].map((e) => s.side + ": " + e);
  for (const n of s.notes) why.push(s.side + ": " + n);
  for (const f of s.frames) {
    if (!f.info.wins.length) why.push(`${s.side}: no visible #desk .win at ${f.t} ms`);
    for (const id of f.info.emptyWb) why.push(`${s.side}: ${id} has an empty .wb at ${f.t} ms`);
  }
  return why;
}

// ---- main ----
async function main() {
  let args;
  try { args = parseArgs(process.argv.slice(2)); } catch (e) { fail("parity: " + e.message + "\nusage: parity.mjs [--all] [--strict] [--out DIR] [--only id,id]"); }
  const dir = dataDir();
  if (!DATA_FILES.every((f) => existsSync(path.join(dir, f)))) fail(`parity: prototype data files missing in ${dir} (need ${DATA_FILES.join(" ")}); this stage never passes without them`);
  const screens = loadJSON("screens.json"), masks = loadJSON("masks.json"), patches = loadJSON("patches.json");
  const outDir = path.resolve(args.out || path.join(ROOT, ".superpowers/parity", new Date().toISOString().replace(/[:.]/g, "-")));
  mkdirSync(outDir, { recursive: true });
  const fixture = buildFixture(dir, patches);

  // On WSL parity starts its own Windows GPU Chrome (port 9223, tools/parity/chrome.mjs); PARITY_CDP=<url> drives that url, PARITY_CDP= forces headless;
  // over CDP instead of launching the cached software-rendering chromium. Both sides of every comparison still use the
  // same browser, so pixels stay comparable within a run.
  const mode = await realMode();
  const cdp = mode.cdp;
  ON_CDP = !!cdp;
  console.log(`parity: ${cdp ? "Chrome over CDP " + cdp : "headless SwiftShader"} (${mode.reason})`);
  if (!cdp && !existsSync(chromium.executablePath())) fail("parity: playwright chromium missing at " + chromium.executablePath() + " (expected the cached chromium_headless_shell-1228)");
  const legs = new Set((process.env.PARITY_LEGS || "fixture,live,soak,drop,empty,hostile").split(",").map((x) => x.trim()).filter(Boolean));
  buildServe();
  const protoDir = path.join(ROOT, "docs/design/tyson-os");
  const serve = await startServe(protoDir);
  const servers = [serve];
  // A stub-api server per use: the live leg reads it, the soak and the drop change it.
  const liveServe = async (extra) => { const sv = await startServe(protoDir, ["-mode", "live", ...extra]); servers.push(sv); return sv; };
  const launch = () => (cdp ? chromium.connectOverCDP(cdp) : chromium.launch({ args: ["--enable-unsafe-swiftshader"] }));
  const browser = await launch();
  // Every Chromium has one GPU process, and SwiftShader renders the prototype's WebGL scene on it, so sessions
  // sharing a browser slow each other down. Each capture session gets a browser of its own from a small pool.
  const poolSize = defaultPoolSize(cdp);
  const pool = [], waiters = [];
  const extra = await Promise.all(Array.from({ length: poolSize }, launch));
  pool.push(...extra);
  const withBrowser = async (fn) => {
    const b = pool.length ? pool.pop() : await new Promise((r) => waiters.push(r));
    try { return await fn(b); } finally { const w = waiters.shift(); if (w) w(b); else pool.push(b); }
  };
  const lines = [], report = [];
  let failed = false;
  try {
    await precheck(browser);
    const strictFail = args.strict ? screens.filter((s) => !s.ported).map((s) => s.id) : [];
    if (strictFail.length) { failed = true; lines.push("FAIL  strict: screens not ported: " + strictFail.join(", ")); }
    const run = screens.filter((s) => !args.only.length || args.only.includes(s.id));
    const jobs = [];
    for (const s of run) for (const vp of viewportsFor(s, VIEWPORTS)) jobs.push({ s, vp });
    const cmp = await makeComparer(browser);
    const write = (name, files) => {
      const d = path.join(outDir, name);
      mkdirSync(d, { recursive: true });
      for (const [f, buf] of Object.entries(files)) if (buf) writeFileSync(path.join(d, f), buf);
    };
    const doJob = async ({ s, vp }) => {
      const parity = args.all || s.ported;
      const live = parity && legs.has("live") && s.ported;
      const maskFor = (t, leg = "fixture") => masks.filter((m) => maskApplies(m, s.id, vp.width, t, leg));
      const probeMasks = (t) => withMaskLeg(masks, s.id, vp.width, t);
      // The sessions are independent fresh contexts on a fake clock, so they run side by side.
      const [A, B, P, L] = await Promise.all([
        withBrowser((b) => session(b, "proto", serve.proto, serve.proto, fixture, s, vp, probeMasks)),
        withBrowser((b) => session(b, "proto", serve.proto, serve.proto, fixture, s, vp, probeMasks)),
        parity ? withBrowser((b) => session(b, "page", serve.page, serve.proto, fixture, s, vp, probeMasks, { asserts: true })) : null,
        live ? withBrowser((b) => session(b, "page", liveStub.page, serve.proto, fixture, s, vp, probeMasks, { live: true })) : null,
      ]);
      const res = [];
      for (const [sess, label] of [[A, "proto"], [B, "proto"], [P, "page"], [L, "live"]]) {
        if (!sess) continue;
        const why = pageProblems(sess);
        if (why.length) res.push({ line: `FAIL  ${label}  ${s.id}@${vp.width}x${vp.height}  ${why.join("; ")}`, ok: false });
      }
      if (P && P.assertFails && P.assertFails.length) res.push({ line: `FAIL  asserts  ${s.id}@${vp.width}x${vp.height}  ${P.assertFails.join("; ")}`, ok: false });
      for (let i = 0; i < A.frames.length; i++) {
        const t = s.times[i], name = frameName(s.id, vp.width, vp.height, t);
        const jobsC = [["self", A.frames[i], B.frames[i], "self/" + name, "fixture"]];
        if (P) jobsC.push(["parity", A.frames[i], P.frames[i], name, "fixture"]);
        if (L) jobsC.push(["live", A.frames[i], L.frames[i], "live/" + name, "live"]);
        for (const [kind, fa, fb, dirName, leg] of jobsC) {
          const applied = maskFor(t, leg);
          const r = await compareFrames(cmp, fa, fb, applied, vp.width, vp.height, s.cap, kind);
          write(dirName, { "proto.png": fa.png, "page.png": fb.png, "diff.png": r.diff });
          res.push({ ok: r.why.length === 0, frame: name, kind, ratio: r.ratio, block: r.worstBlock, masks: r.used, why: r.why });
          if (i === A.frames.length - 1 && cropsWindows(s)) {
            for (let k = 0; k < fa.wins.length; k++) {
              const wa = fa.wins[k], wb = fb.wins.find((w) => w.id === wa.id);
              const wname = `${name}@${wa.id}`;
              if (!wa.png) continue;
              if (!wb || !wb.png) { res.push({ ok: false, frame: wname, kind, ratio: 1, block: 1, masks: [], why: ["window missing on the other side"] }); continue; }
              const fakeA = { png: wa.png, info: { maskRects: wa.maskRects || {}, canvases: [], anims: [] } }, fakeB = { png: wb.png, info: { maskRects: wb.maskRects || {}, canvases: [], anims: [] } };
              const r2 = await compareFrames(cmp, fakeA, fakeB, applied, Math.round(wa.rect.w), Math.round(wa.rect.h), s.cap, kind);
              write((kind === "parity" ? "" : kind + "/") + wname, { "proto.png": wa.png, "page.png": wb.png, "diff.png": r2.diff });
              res.push({ ok: r2.why.length === 0, frame: wname, kind, ratio: r2.ratio, block: r2.worstBlock, masks: r2.used, why: r2.why });
            }
          }
        }
      }
      return res;
    };
    const needLive = legs.has("live") && screens.some((x) => x.ported);
    const liveStub = needLive ? await liveServe(["-data", dir]) : null;
    const timing = [], tq = Date.now();
    const queue = [...jobs];
    const all = [];
    const width = Number(process.env.PARITY_JOBS) || poolSize;
    await Promise.all(Array.from({ length: width }, async () => {
      for (let j = queue.shift(); j; j = queue.shift()) {
        const t0 = Date.now();
        try { all.push(...(await doJob(j))); } catch (e) { all.push({ line: `FAIL  error  ${j.s.id}@${j.vp.width}x${j.vp.height}  ${String(e.stack || e).split("\n").slice(0, 3).join(" | ")}`, ok: false }); }
        process.stderr.write(`parity: ${j.s.id}@${j.vp.width} done in ${Math.round((Date.now() - t0) / 1000)} s\n`);
      }
    }));
    timing.push(`time  fixture/self/parity/live captures ${Math.round((Date.now() - tq) / 1000)} s`);
    const t1 = Date.now();
    // ---- the extra legs ----
    const extra = [];
    const line = (ok, leg, id, text) => ({ ok, line: `${ok ? "PASS" : "FAIL"}  ${leg.padEnd(7)}  ${id}${text ? "  " + text : ""}` });
    const byId = (id) => screens.find((x) => x.id === id && x.ported);
    if (legs.has("soak")) for (const id of ["home", "loops"]) {
      const sc = byId(id);
      if (sc) extra.push(async () => {
        const sv = await liveServe(["-data", dir]);
        const sess = await withBrowser((b) => session(b, "page", sv.page, serve.proto, fixture, { ...sc, times: [] }, VP0, noMasks, { live: true, after: soakAfter(sv.page) }));
        const why = soakFailures({ ...sess.extra, errors: [...new Set(sess.errors)], warnings: sess.warnings }).map((w) => w + ` [canvases: ${sess.extra.all}]`);
        return line(!why.length, "soak", `${id}@1440x900`, why.length ? why.join("; ") : `renderers ${sess.extra.gl0} -> ${sess.extra.gl}, ${sess.extra.canvases} canvases (${sess.extra.visible} visible: ${sess.extra.all}), detail "${sess.extra.title1}"`);
      });
    }
    if (legs.has("drop")) {
      const sc = byId("loops");
      if (sc) extra.push(async () => {
        const sv = await liveServe(["-data", dir]);
        const uplink = sc.dropUplink === true;
        const sess = await withBrowser((b) => session(b, "page", sv.page, serve.proto, fixture, { ...sc, times: [] }, VP0, noMasks, { live: true, after: dropAfter(sv.page, uplink) }));
        const why = [...new Set(sess.errors)].map((e) => "page: " + e).concat(sess.extra.why);
        const note = uplink ? "" : ` (uplink text ${sess.extra.seen ? "seen" : "not seen"}: not asserted until screens.json dropUplink is true)`;
        return line(!why.length, "drop", "loops@1440x900", why.length ? why.join("; ") : "stream dropped once, rows not doubled" + note);
      });
    }
    if (legs.has("empty")) for (const sc of screens.filter((x) => x.ported)) {
      extra.push(async () => {
        const sv = await liveServe(["-empty"]);
        const sess = await withBrowser((b) => session(b, "page", sv.page, serve.proto, fixture, { ...sc, times: [] }, VP0, noMasks, { live: true, after: async ({ page, run }) => { await run(3000); return page.evaluate(chromeProbe); } }));
        sv.stop();
        const why = [...new Set(sess.errors)].map((e) => "page: " + e).concat(emptyFailures(sess.extra));
        const blank = sess.extra.emptyWb.length ? `(note: blank window body: ${sess.extra.emptyWb.join(", ")})` : "";
        return line(!why.length, "empty", `${sc.id}@1440x900`, why.length ? why.join("; ") : blank);
      });
    }
    if (legs.has("hostile")) {
      const force = (process.env.PARITY_HOSTILE || "").split(",").filter(Boolean);
      for (const sc of screens.filter((x) => x.ported && (x.hostile || force.includes(x.id)))) {
        extra.push(async () => {
          const hostile = { ...hostileData(fixture), BRAIN: fixture.BRAIN };
          const sess = await withBrowser((b) => session(b, "page", serve.page, serve.proto, hostile, { ...sc, times: [] }, VP0, noMasks, { after: async ({ page, run, rec }) => { await run(3000); if (process.env.PARITY_TRACE) process.stderr.write(`  hostile ${sc.id}: errors ${JSON.stringify(rec.errors)} text ${JSON.stringify((await page.evaluate(() => document.body.innerText)).slice(0, 700))}\n`); return page.evaluate(hostileProbe); } }));
          const why = hostileFailures(sess.extra);
          return line(!why.length, "hostile", `${sc.id}@1440x900`, why.join("; "));
        });
      }
    }
    await Promise.all(Array.from({ length: width }, async () => {
      for (let j = extra.shift(); j; j = extra.shift()) {
        const t0 = Date.now();
        let r;
        try { r = await j(); } catch (e) { r = { ok: false, line: `FAIL  error    extra leg  ${String(e.stack || e).split("\n").slice(0, 3).join(" | ")}` }; }
        all.push(r);
        process.stderr.write(`parity: extra leg done in ${Math.round((Date.now() - t0) / 1000)} s: ${r.line.slice(0, 90)}\n`);
      }
    }));
    timing.push(`time  extra legs ${Math.round((Date.now() - t1) / 1000)} s`);
    all.sort((a, b) => String(a.frame || a.line).localeCompare(String(b.frame || b.line)));
    for (const r of all) {
      if (!r.ok) failed = true;
      report.push(r);
      lines.push(r.line || `${r.ok ? "PASS" : "FAIL"}  ${r.kind.padEnd(6)}  ${r.frame}  ratio=${r.ratio.toFixed(4)} block=${r.block.toFixed(3)} masks=${r.masks.join(",") || "-"}${r.why.length ? "  " + r.why.join("; ") : ""}`);
    }
    lines.push(...timing);
    await cmp.close();
  } finally {
    await Promise.all([browser, ...pool].map((b) => b.close().catch(() => {})));
    for (const sv of servers) sv.stop();
    rmSync(SERVE_BIN.tmp, { recursive: true, force: true });
  }
  const n = report.filter((r) => !r.ok).length;
  lines.push(`parity: ${failed ? "FAILED" : "passed"} (${report.length} frames, ${n} failed; mode ${args.strict ? "strict" : args.all ? "all" : "default"}; limits ratio ${LIMITS.ratio}, block ${LIMITS.worstBlock})`);
  writeFileSync(path.join(outDir, "report.txt"), lines.join("\n") + "\n");
  writeFileSync(path.join(outDir, "report.json"), JSON.stringify({ failed, mode: args.strict ? "strict" : args.all ? "all" : "default", frames: report }, null, 1));
  console.log(lines.slice(-1)[0] + "  report: " + path.join(outDir, "report.txt"));
  process.exit(failed ? 1 : 0);
}

main().catch((e) => { console.error("parity:", e.stack || e); process.exit(1); });
