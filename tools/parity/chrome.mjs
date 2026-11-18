// The dedicated Windows Chrome parity drives over CDP (port 9223, own profile), never the shared MCP one on 9222.
// Pure parts (flags, paths, mode decision) are testable: the runner and the probe are injected.
import { spawn, execFileSync } from "node:child_process";
import { existsSync } from "node:fs";

export const PARITY_PORT = 9223;
export const OFFSCREEN = { left: -32000, top: -32000 };

export function chromeArgs(localAppData) {
  return [
    `--remote-debugging-port=${PARITY_PORT}`,
    `--user-data-dir=${localAppData}\\tyson-parity-chrome`,
    "--no-first-run", "--no-default-browser-check", "--start-minimized",
    "--disable-backgrounding-occluded-windows", "--disable-renderer-backgrounding",
    "--disable-background-timer-throttling", "--disable-features=CalculateNativeWinOcclusion",
    "about:blank",
  ];
}

// localAppDataWsl is the WSL path of %LOCALAPPDATA% ("" when unknown).
export function chromeCandidates(localAppDataWsl) {
  const pf = "/mnt/c/Program Files/Google/Chrome/Application/chrome.exe";
  return localAppDataWsl ? [`${localAppDataWsl}/Google/Chrome/Application/chrome.exe`, pf] : [pf];
}

export function defaultPoolSize(cdp, env = process.env) {
  return Math.max(1, Number(env.PARITY_BROWSERS) || (cdp ? 12 : 4));
}

// -> { cdp: url or "" (headless), reason }
export async function resolveMode({ env = process.env, hasMnt, probe, start, sleep = (ms) => new Promise((r) => setTimeout(r, ms)), waitMs = 15000, stepMs = 250 }) {
  if (env.PARITY_CDP !== undefined) return { cdp: env.PARITY_CDP, reason: env.PARITY_CDP ? "PARITY_CDP" : "PARITY_CDP empty" };
  if (!hasMnt) return { cdp: "", reason: "no /mnt/c" };
  const base = `http://localhost:${PARITY_PORT}`;
  const up = () => probe(`${base}/json/version`);
  if (await up()) return { cdp: base, reason: "already running" };
  try { await start(); } catch (e) { return { cdp: "", reason: `could not start Chrome: ${e.message}` }; }
  for (let t = 0; t <= waitMs; t += stepMs) {
    if (await up()) return { cdp: base, reason: "started" };
    await sleep(stepMs);
  }
  return { cdp: "", reason: `port ${PARITY_PORT} did not answer in ${waitMs} ms` };
}

export async function probeFetch(url) {
  try { return (await fetch(url, { signal: AbortSignal.timeout(2000) })).ok; } catch { return false; }
}

// Real start: detached Windows chrome.exe with the dedicated profile.
export async function startWindowsChrome() {
  const lad = execFileSync("cmd.exe", ["/c", "echo %LOCALAPPDATA%"], { cwd: "/mnt/c", encoding: "utf8", stdio: ["ignore", "pipe", "ignore"] }).trim();
  let wsl = "";
  try { wsl = execFileSync("wslpath", [lad], { encoding: "utf8" }).trim(); } catch {}
  const exe = chromeCandidates(wsl).find((p) => existsSync(p));
  if (!exe) throw new Error("chrome.exe not found");
  const child = spawn(exe, chromeArgs(lad), { cwd: "/mnt/c", detached: true, stdio: "ignore" });
  child.on("error", () => {});
  child.unref();
}

export const realMode = () => resolveMode({ hasMnt: existsSync("/mnt/c"), probe: probeFetch, start: startWindowsChrome });

// Move a CDP context's window off-screen (never minimize: a minimized window stops rAF). Best effort.
export async function moveOffscreen(ctx, page) {
  let s;
  try {
    s = await ctx.newCDPSession(page);
    const { windowId } = await s.send("Browser.getWindowForTarget");
    await s.send("Browser.setWindowBounds", { windowId, bounds: { ...OFFSCREEN } });
  } catch {} finally { try { await s?.detach(); } catch {} }
}
