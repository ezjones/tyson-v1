// Pure helpers for parity.mjs (node only). Nothing here touches the browser, the disk or the network.

export const LIMITS = { ratio: 0.005, worstBlock: 0.2, cap: 0.35 };

export function parseArgs(argv) {
  const o = { all: false, strict: false, out: null, only: [] };
  for (let i = 0; i < argv.length; i++) {
    const a = argv[i];
    if (a === "--all") o.all = true;
    else if (a === "--strict") { o.strict = true; o.all = true; }
    else if (a === "--out") { if (i + 1 >= argv.length) throw new Error("--out needs a directory"); o.out = argv[++i]; }
    else if (a === "--only") { if (i + 1 >= argv.length) throw new Error("--only needs screen ids"); o.only = argv[++i].split(",").filter(Boolean); }
    else throw new Error("unknown argument " + a);
  }
  return o;
}

// A mask applies to a screen when `screens` names it; `viewports` (widths) and `times` (nominal ms) narrow it when non-empty.
export function maskApplies(m, screen, width, t) {
  if (!m.screens || !m.screens.includes(screen)) return false;
  if (m.viewports && m.viewports.length && !m.viewports.includes(width)) return false;
  if (m.times && m.times.length && !m.times.includes(t)) return false;
  return true;
}

// Sets win[path] where path is dotted ("SNAP.loops.0.state"); every step before the last must exist.
export function applyPatch(win, p) {
  const parts = p.path.split(".");
  let o = win;
  for (let i = 0; i < parts.length - 1; i++) {
    if (o === null || typeof o !== "object" || !(parts[i] in o)) throw new Error("patch " + (p.id || "?") + ": no " + parts.slice(0, i + 1).join(".") + " in the data");
    o = o[parts[i]];
  }
  if (o === null || typeof o !== "object") throw new Error("patch " + (p.id || "?") + ": " + p.path + " is not settable");
  o[parts[parts.length - 1]] = p.value;
}

// Share of the w*h frame covered by the union of rects (overlap counted once, clipped to the frame).
export function coverage(w, h, rects) {
  if (!rects.length) return 0;
  const m = new Uint8Array(w * h);
  for (const r of rects) {
    const x0 = Math.max(0, Math.floor(r.x)), y0 = Math.max(0, Math.floor(r.y));
    const x1 = Math.min(w, Math.ceil(r.x + r.w)), y1 = Math.min(h, Math.ceil(r.y + r.h));
    for (let y = y0; y < y1; y++) if (x1 > x0) m.fill(1, y * w + x0, y * w + x1);
  }
  let n = 0;
  for (let i = 0; i < m.length; i++) n += m[i];
  return n / (w * h);
}

export function parseCommits(appJS) {
  const m = /const COMMITS=(\{.*?\});/s.exec(appJS);
  if (!m) throw new Error("no const COMMITS= in the prototype app.js");
  return JSON.parse(m[1]);
}

const DAY = 86400000;
// /api/brain shape from the prototype's COMMITS object (repo -> counts per day, oldest first, from `start`).
export function brainFromCommits(commits, start) {
  const t0 = Date.parse(start + "T00:00:00Z");
  const repos = Object.entries(commits).map(([repo, ns]) => ({ repo, days: ns.map((n, i) => ({ day: new Date(t0 + i * DAY).toISOString().slice(0, 10), n })) }));
  const days = Math.max(0, ...repos.map((r) => r.days.length));
  return { commits: { days, repos }, spend: { days: 7, repos: [] } };
}

export const rewriteBoard = (src) => src.replace(/^(\s*)const BOARD=/, "$1window.BOARD=");

// The reasons a frame fails (empty = passes). Limits are exclusive: exactly at the limit passes.
export function frameVerdict(f) {
  const why = [];
  if (f.ratio > LIMITS.ratio) why.push(`ratio ${f.ratio.toFixed(4)} > ${LIMITS.ratio}`);
  if (f.worstBlock > LIMITS.worstBlock) why.push(`worst block ${f.worstBlock.toFixed(3)} > ${LIMITS.worstBlock}`);
  for (const a of f.missingAnims || []) why.push(`page lacks animation ${a}`);
  for (const c of f.blankCanvases || []) why.push(`canvas ${c} is blank on the page`);
  const cap = f.cap ?? LIMITS.cap;
  if (f.maskCover > cap) why.push(`masks cover ${(f.maskCover * 100).toFixed(1)}% > ${(cap * 100).toFixed(0)}%`);
  return why;
}

export const frameName = (screen, w, h, t) => `${screen}@${w}x${h}@${t}`;

// The dock label to click: the prototype's name, or its alias when the page's dock has it.
const ALIAS = { Backlog: "Work", Brain: "Learning" };
export function navLabel(name, pageLabels) {
  const a = ALIAS[name];
  return a && pageLabels.includes(a) ? a : name;
}

// fonts.css with relative url(...) made absolute under base (which ends in "/").
export function fontsCSS(css, base) {
  return css.replace(/url\((["']?)([^)"']+)\1\)/g, (all, q, u) => (/^[a-z]+:|^\/\//i.test(u) ? all : `url(${q}${base}${u}${q})`));
}
