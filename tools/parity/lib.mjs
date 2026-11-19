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
// `leg` ("fixture", the default, or "live") narrows it further: a mask tagged `"leg": "live"` applies only on the live leg.
export function maskApplies(m, screen, width, t, leg = "fixture") {
  if (!m.screens || !m.screens.includes(screen)) return false;
  if (m.leg && m.leg !== leg) return false;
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

// The masks that apply to a capture on either leg (a capture probes the rects of all of them once).
export const withMaskLeg = (masks, screen, width, t) => masks.filter((m) => maskApplies(m, screen, width, t, "fixture") || maskApplies(m, screen, width, t, "live"));

// ---- the hostile leg ----
export const HOSTILE = "<img src=x onerror=\"window.PWNED=1\">\"'\\`${x}</b>";
export const HOSTILE_URL = "javascript:window.PWNED=1";
const TEXT_KEYS = new Set(["title", "what", "doing", "note", "ask", "phase", "branch", "workflow", "runner", "t", "b", "name", "desc", "plan", "ref"]);
const URL_KEYS = new Set(["url", "u"]);

// A copy of the fixture data with every free-text field set to HOSTILE and every url to HOSTILE_URL. Ids, keys, states,
// numbers, times and the feed's time/who/kind stay, so the page still finds its rows.
export function hostileData(data) {
  const walk = (v, key) => {
    if (Array.isArray(v)) {
      if (key === "feed") return v.map((row) => (Array.isArray(row) ? row.map((x, i) => (i === 3 ? HOSTILE : x)) : row));
      if (key === "l") return v.map((x) => (typeof x === "string" ? HOSTILE : x));
      return v.map((x) => walk(x, ""));
    }
    if (v && typeof v === "object") return Object.fromEntries(Object.entries(v).map(([k, x]) => [k, walk(x, k)]));
    if (typeof v === "string" && TEXT_KEYS.has(key)) return HOSTILE;
    if (typeof v === "string" && URL_KEYS.has(key)) return HOSTILE_URL;
    return v;
  };
  return walk(data, "");
}

// probe: {pwned, imgs, onAttrs, jsHrefs, text}. Empty = the page held.
export function hostileFailures(p) {
  const why = [];
  if (p.pwned) why.push("window.PWNED was set: hostile text ran as script");
  if (p.imgs) why.push(`${p.imgs} img[src="x"] element(s): hostile text became markup`);
  if (p.onAttrs) why.push(`${p.onAttrs} element(s) with an on* attribute`);
  if (p.jsHrefs) why.push(`${p.jsHrefs} href(s) starting javascript:`);
  if (!p.text) why.push("the page text lacks `<img src=x`: the hostile text must show, not vanish");
  return why;
}

// ---- the empty leg ----
const BAD_WORDS = /\bNaN\b|\bundefined\b|\bnull\b|\[object/g;
// probe: {text, wins, emptyWb}. A window body with no text at all (emptyWb) is reported by the run, not failed: the area
// tasks (6-12) give each empty frame its words, and tighten this then.
export function emptyFailures(p) {
  const why = [];
  const bad = [...new Set(p.text.match(BAD_WORDS) || [])];
  if (bad.length) why.push("page text has " + bad.join(", "));
  if (!p.wins) why.push("no visible window: the chrome is gone");
  // Tasks 8 and 9: the two detail windows have honest empty text, so a blank body is a failure
  for (const id of p.emptyWb || []) {
    if (id === "w-detail") why.push("w-detail has a blank body: it must say No loops yet. or Pick a loop.");
    if (id === "w-bdetail") why.push("w-bdetail has a blank body: it must say No builds yet. or Pick a build.");
  }
  return why;
}

// ---- the soak ----
// probe: {gl0, gl, canvases, errors, warnings, title0, title1}. gl0/gl: TYSON_GL_LIVE() before the events and after;
// canvases: every canvas in the document (the windows the screen hides keep their scenes, as in the prototype, so a
// hidden window's canvas counts; a renderer with no canvas in the page is a leak).
export function soakFailures(p) {
  const why = [];
  if (p.gl > p.canvases) why.push(`${p.gl} WebGL renderers live for ${p.canvases} canvases in the page: renderers leaked`);
  if (p.gl > p.gl0) why.push(`renderers grew from ${p.gl0} to ${p.gl} over the events`);
  for (const e of p.errors) why.push("console error: " + e);
  for (const w of p.warnings) why.push("WebGL warning: " + w);
  if (p.title0 !== p.title1) why.push(`the detail title changed: ${JSON.stringify(p.title0)} -> ${JSON.stringify(p.title1)}`);
  return why;
}

export const duplicates = (xs) => [...new Set(xs.filter((x, i) => xs.indexOf(x) !== i))];

// screens.json "asserts": [{sel, texts}] (the matching elements' texts, in order, equal) or [{sel, contains}] (each
// string is a substring of some matching element's text). `got` maps each sel to those texts. Returns the failures.
export function assertFailures(asserts, got) {
  const out = [];
  for (const a of asserts || []) {
    const have = (got && got[a.sel]) || [];
    if (!have.length) { out.push(`${a.sel}: no matching element`); continue; }
    if (a.texts) {
      if (have.length !== a.texts.length || a.texts.some((t, i) => have[i] !== t)) out.push(`${a.sel}: want [${a.texts.join(" | ")}], got [${have.join(" | ")}]`);
    }
    for (const c of a.contains || []) {
      if (!have.some((t) => t.includes(c))) out.push(`${a.sel}: no element contains "${c}" (got [${have.join(" | ")}])`);
    }
  }
  return out;
}

// A screen whose action control exists only on the page (protoLacks: the prototype has no such view) tolerates its absence on the prototype side;
// the page must still find it.
export const actionMissNote = (side, screen, sel) => (side === "proto" && screen.protoLacks === true ? null : "not found: " + sel);

// The 390 px element crops compare each window's size and pixels; a protoLacks screen's views differ in size, so only its viewport frames compare.
export const cropsWindows = (screen) => screen.protoLacks !== true;

// The viewports a screen runs at: all of them, or the widths its `viewports` names.
export function viewportsFor(screen, all) {
  return Array.isArray(screen.viewports) ? all.filter((v) => screen.viewports.includes(v.width)) : all;
}
