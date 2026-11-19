// TYSON//OS live adapter: the hub's /api/* (through the store) mapped onto the prototype's data objects,
// plus the fetch policy for per-loop details, step replays and run jobs.
// Strings pass through unchanged: escaping is the renderer's job (html.js). Nothing here builds markup.

const ACTIVE = new Set(["running", "waiting", "needs-you", "crashed"]);
const DETAIL_GAP = 2000; // at most one detail fetch per loop in this many ms
const JOBS_GAP = 5000; // at most one jobs refetch per running run in this many ms
const CHANGE_GAP = 250; // onChange at most once in this many ms
const STEP_PAR = 4; // step replays in flight at once

const obj = (v) => (v && typeof v === "object" && !Array.isArray(v) ? v : {});
const arr = (v) => (Array.isArray(v) ? v : []);
const short = (r) => String(r == null ? "" : r).split("/").pop();
const path = (id) => String(id).split("/").map(encodeURIComponent).join("/");

const CAP = 3;
const agoText = (ms, at) => {
  const m = Math.max(0, Math.round((at - ms) / 60000));
  return m < 60 ? m + "m" : Math.floor(m / 60) + "h " + String(m % 60).padStart(2, "0") + "m";
};
const OLD_MS = 5 * 864e5;

/**
 * /api/needs + the loop list -> Home's three groups: Decide, Waiting on you, Ready to land.
 * A row is [title, sub, agoText]; items are the first CAP rows, rest the others, more = rest.length, count = all.
 * refs[i] says what row i (items then rest) opens: {kind:"loop", id}, {kind:"issue", url, repo, number}; old = older than 5 days.
 */
export function needsGroups(needs, loops, at) {
  const n = obj(needs);
  const group = (title, rows, refs, empty) => ({
    title, items: rows.slice(0, CAP), rest: rows.slice(CAP), more: Math.max(0, rows.length - CAP), count: rows.length, refs, empty,
  });
  const wait = [], waitRefs = [];
  for (const l of arr(n.loops)) {
    if (!l || typeof l !== "object") continue;
    const since = typeof l.since === "number" ? l.since : at;
    wait.push([l.title || l.item || l.repo || "", [l.item || l.repo || "", l.scope].filter(Boolean).join(" · "), agoText(since, at)]);
    waitRefs.push({ kind: "loop", id: l.id, old: since < at - OLD_MS });
  }
  for (const i of arr(n.issues)) {
    if (!i || typeof i !== "object") continue;
    const up = Date.parse(i.updatedAt);
    wait.push([i.title || "", short(i.repo) + " · #" + i.number, agoText(Number.isNaN(up) ? at : up, at)]);
    waitRefs.push({ kind: "issue", url: i.url, repo: i.repo, number: i.number, old: !Number.isNaN(up) && up < at - OLD_MS });
  }
  const land = [], landRefs = [];
  for (const l of arr(loops)) {
    if (!l || l.state !== "done") continue;
    const since = typeof l.since === "number" ? l.since : at;
    land.push([[l.repo, l.scope].filter(Boolean).join(" · "), l.step + (l.step === 1 ? " step" : " steps"), agoText(since, at)]);
    landRefs.push({ kind: "loop", id: l.id, old: false });
  }
  return [
    group("Decide", [], [], "Comes with Pipeline (#52)."),
    group("Waiting on you", wait, waitRefs, "Nothing waits on you."),
    group("Ready to land", land, landRefs, "Nothing to land."),
  ];
}

/** /api/loops + /api/loops/{id} replies + /api/builds -> the prototype's SNAP. */
export function snapFromAPI(loops, details, builds, at) {
  const b = obj(builds);
  const out = { active: arr(b.active), history: arr(b.history), runners: arr(b.runners) };
  if (b.err !== undefined) out.err = b.err;
  if (b.at !== undefined) out.at = b.at;
  return { loops: arr(loops), details: details && typeof details === "object" ? details : {}, builds: out, at };
}

/** /api/board -> {at, items, statuses}; items in the prototype's compact form. */
export function boardFromAPI(board) {
  const b = obj(board);
  const statuses = {};
  let at = 0;
  for (const x of arr(b.boards)) {
    if (!x || typeof x !== "object") continue;
    statuses[x.id] = arr(x.statuses);
    if (typeof x.at === "number" && x.at > at) at = x.at;
  }
  const items = arr(b.items).filter((it) => it && typeof it === "object").map((it) => ({
    r: short(it.repo), n: it.number, t: it.title, u: it.url, s: it.status, st: it.state, l: arr(it.labels),
    cm: it.comments || 0, cr: it.created || 0, up: it.updated || 0, b: it.body || "", id: it.id, bd: it.board,
  }));
  return { at, items, statuses };
}

/** The Work page's status tabs, in the prototype's order. */
export const BST = ["Triage", "Ready", "In progress", "Waiting on you", "In review", "Backlog", "Parked", "Done"];
const PROTO_MOVES = ["Ready", "In progress", "Waiting on you", "Backlog", "Parked", "Done"];
const bstRank = (n) => { const i = BST.indexOf(n); return i < 0 ? BST.length : i; };

/** The tab names: BST filtered to the statuses on the boards (statuses = boardFromAPI's {boardId: [names]}). Triage stays, empty, always. No statuses at all keeps the whole row. */
export function boardTabs(statuses) {
  const have = new Set();
  for (const k of Object.keys(obj(statuses))) for (const n of arr(statuses[k])) have.add(n);
  if (have.size === 0) return BST.slice();
  return BST.filter((n) => n === "Triage" || have.has(n));
}

/** The statuses an item can move to: its own board's statuses (the prototype's list when the board is unknown, as in fixture mode), minus its own and Triage, in tab order. */
export function moveTargets(statuses, boardId, own) {
  const mine = arr(obj(statuses)[boardId]);
  const list = mine.length ? mine : PROTO_MOVES;
  return list.filter((n, i) => typeof n === "string" && n !== own && n !== "Triage" && list.indexOf(n) === i).sort((a, b) => bstRank(a) - bstRank(b));
}

const MONTHS = ["Jan", "Feb", "Mar", "Apr", "May", "Jun", "Jul", "Aug", "Sep", "Oct", "Nov", "Dec"];
/** "2026-10-20" -> "Oct 20"; anything else -> "". */
export function dayLabel(day) {
  const m = /^(\d{4})-(\d{2})-(\d{2})/.exec(String(day));
  return m && +m[2] >= 1 && +m[2] <= 12 ? MONTHS[+m[2] - 1] + " " + +m[3] : "";
}

/** Dollars for the Learning page: $0, $50, $12.50, $1,234. */
export function money(v) {
  const n = Number.isFinite(v) ? v : 0;
  if (Number.isInteger(n) || n >= 100) return "$" + Math.round(n).toLocaleString("en-US");
  return "$" + n.toFixed(2);
}

const BRAIN_COLORS = ["#a8efdf", "#88d3f2", "#c678dd", "#e3f1a6", "#ee8a4c", "#4fc1e9"];
const PROBLEMS_EMPTY = "Problems comes with Measuring (#51).";
const cell = (v) => (typeof v === "number" ? v : NaN);
const count = (v) => { const n = cell(v); return Number.isFinite(n) && n > 0 ? n : 0; };

/** A tidy column max (the biggest cell rounded up) and the ticks below it. No data: max 10, no ticks. */
function scaleOf(m) {
  if (!(m > 0)) return { max: 10, ticks: [] };
  const raw = m / 2, e = Math.pow(10, Math.floor(Math.log10(raw))), f = raw / e;
  const step = (f >= 5 ? 5 : f >= 2 ? 2 : 1) * e, unit = step / 10;
  const r = (x) => Number(x.toFixed(6));
  const max = r(Math.ceil(m / unit - 1e-9) * unit), ticks = [];
  for (let k = 1; r(k * step) < max; k++) ticks.push(r(k * step));
  return { max, ticks };
}

/** One chart set from {repos:[{repo, days:[{day, key}]}]}: the last `want` days of the union, one series per repo. */
function chartSet(src, key, want, name, by, unit) {
  const repos = arr(obj(src).repos).filter((r) => r && typeof r === "object");
  const seen = new Set();
  for (const r of repos) for (const d of arr(r.days)) if (d && dayLabel(d.day)) seen.add(String(d.day).slice(0, 10));
  const n = Number.isInteger(obj(src).days) && src.days > 0 ? src.days : want;
  const days = [...seen].sort().slice(-n);
  const rows = [], series = [];
  let total = 0, peak = 0, peakDay = "", biggest = 0;
  repos.forEach((r, k) => {
    const by_day = {};
    for (const d of arr(r.days)) if (d && typeof d === "object") by_day[String(d.day).slice(0, 10)] = count(d[key]);
    rows.push([String(r.repo == null ? "" : r.repo), BRAIN_COLORS[k % BRAIN_COLORS.length]]);
    series.push(days.map((day) => by_day[day] || 0));
  });
  days.forEach((day, i) => {
    let sum = 0;
    series.forEach((s) => { sum += s[i]; total += s[i]; biggest = Math.max(biggest, s[i]); });
    if (sum > peak) { peak = sum; peakDay = day; }
  });
  total = Number(total.toFixed(6));
  const sc = scaleOf(biggest);
  return { name, by: by.replace("{n}", n), unit, days, rows, series, total, peak, peakDay, max: sc.max, ticks: sc.ticks };
}

/** /api/brain -> the Learning page's three chart sets. Problems is an empty frame until Measuring (#51). */
export function brainSets(brain) {
  const b = obj(brain);
  const spend = chartSet(b.spend, "cost", 7, "Spend", "by repo · last {n} days", "$");
  spend.totalText = money(spend.total);
  spend.sub = spend.peak > 0 ? `peak ${money(spend.peak)} · ${dayLabel(spend.peakDay)}` : "";
  const commits = chartSet(b.commits, "n", 30, "Commits", "by repo · last {n} days", "");
  commits.totalText = commits.total.toLocaleString("en-US");
  commits.sub = `${commits.rows.length} repo${commits.rows.length === 1 ? "" : "s"} · all branches`;
  const problems = { name: "Problems", by: "by kind", unit: "", days: [], rows: [], series: [], total: 0, totalText: "—", sub: PROBLEMS_EMPTY, empty: PROBLEMS_EMPTY, max: 10, ticks: [] };
  return { spend, commits, problems };
}

/** /api/builds/{id}/jobs -> the prototype's job list (snake_case times, step n). */
export function jobsFromAPI(jobs) {
  return arr(jobs).filter((j) => j && typeof j === "object").map((j) => ({
    name: j.name, status: j.status, conclusion: j.conclusion, started_at: j.startedAt, completed_at: j.completedAt, runner: j.runner,
    steps: arr(j.steps).filter((s) => s && typeof s === "object").map((s) => ({
      n: s.number, name: s.name, status: s.status, conclusion: s.conclusion, started_at: s.startedAt, completed_at: s.completedAt,
    })),
  }));
}

/** A step replay reply -> the detail, or null when no replay is kept (a 404, or no agents and no feed). */
export function stepEntry(resp) {
  if (!resp || typeof resp !== "object" || Array.isArray(resp)) return null;
  if (resp.ok === false || resp.status === 404) return null;
  if (arr(resp.agents).length === 0 && arr(resp.feed).length === 0) return null;
  return resp;
}

/** The replay mark of step n of a loop at live step cur: "have", "missing" (the hub has none: entry null) or "pending" (not fetched yet). */
export function stepMark(ST, n, cur) {
  if (n === cur) return "have";
  const e = ST && typeof ST === "object" ? ST[n] : undefined;
  if (e === null) return "missing";
  return e && typeof e === "object" ? "have" : "pending";
}

/** The honest text of the loop detail when no loop is shown. */
export function emptyDetail(loops) {
  return Array.isArray(loops) && loops.length ? "Pick a loop." : "No loops yet.";
}

/** The honest text of the build detail when no build is shown. */
export function emptyBuild(builds) {
  return Array.isArray(builds) && builds.length ? "Pick a build." : "No builds yet.";
}

const two = (n) => String(n).padStart(2, "0");
const clock = (ms) => {
  const d = new Date(ms);
  return two(d.getHours()) + ":" + two(d.getMinutes()) + ":" + two(d.getSeconds());
};

/**
 * /api/log rows and `log` events -> the Log view's rows, newest first (equal times: the later line first), no cap.
 * row = [HH:MM:SS, who, tool, text] is the loop detail's live-feed row; href is the loop's route. Strings pass unchanged.
 */
export function logRows(log, loops) {
  if (!Array.isArray(log)) return [];
  const out = [];
  log.forEach((e, i) => {
    if (!e || typeof e !== "object" || Array.isArray(e)) return;
    const at = typeof e.at === "number" ? e.at : 0;
    let row;
    if (e.marker) {
      const bits = ["step " + e.step];
      if (e.item) bits.push(e.item);
      if (typeof e.mins === "number") bits.push(e.mins + "m");
      if (typeof e.cost === "number") bits.push("$" + e.cost.toFixed(2));
      if (e.what) bits.push(e.what);
      row = [clock(at), e.who || "coordinator", String(e.marker), bits.join(" · ")];
    } else {
      row = [clock(at), e.who == null ? "" : e.who, e.kind == null ? "" : e.kind, e.text == null ? "" : e.text];
    }
    out.push({ i, at, id: e.loop, href: "#/loops/" + encodeURIComponent(e.loop == null ? "" : e.loop).replace(/'/g, "%27"), repo: e.repo, scope: e.scope, step: e.step, row });
  });
  out.sort((a, b) => b.at - a.at || b.i - a.i);
  return out.map(({ i, at, ...r }) => ({ ...r, at }));
}

/** Index of id in ids (the caller computes ids: loop id, run id, bd+"/"+id), or fallback when it is gone. */
export function reselect(ids, id, fallback) {
  const i = Array.isArray(ids) ? ids.indexOf(id) : -1;
  return i < 0 ? fallback : i;
}

export function createLive(deps) {
  const { store } = deps;
  const fetchFn = deps.fetch || globalThis.fetch.bind(globalThis);
  const setT = deps.setTimeout || globalThis.setTimeout.bind(globalThis);
  const clearT = deps.clearTimeout || globalThis.clearTimeout.bind(globalThis);
  const now = deps.now || Date.now;
  const onChange = deps.onChange || (() => {});

  const details = {};
  const data = {
    SNAP: snapFromAPI([], details, null, now()),
    BOARD: { at: 0, items: [], statuses: {} },
    STEPS: {},
    LOG: [],
    JOBS: {},
    BRAIN: null,
    NEEDS: { loops: [], issues: [] },
  };

  // ---- onChange: kinds coalesced to one call per CHANGE_GAP ----
  let kinds = new Set();
  let changeTimer = null;
  let lastChange = -Infinity;
  function mark(kind) {
    kinds.add(kind);
    if (changeTimer) return;
    const wait = Math.max(0, lastChange + CHANGE_GAP - now());
    changeTimer = setT(() => {
      changeTimer = null;
      lastChange = now();
      const k = kinds;
      kinds = new Set();
      onChange(k);
    }, wait);
  }

  async function getJSON(url) {
    const r = await fetchFn(url);
    if (r.status === 404) return { missing: true };
    if (!r.ok) throw new Error(url + " " + r.status);
    return { body: await r.json() };
  }

  // ---- loop details: at most one fetch per loop per DETAIL_GAP ----
  const lastDetail = {};
  const detailTimer = {};
  const detailBusy = new Set();
  const detailAgain = new Set();
  function wantDetail(id) {
    if (id === undefined || id === null || id === "") return;
    if (detailBusy.has(id)) { detailAgain.add(id); return; }
    if (detailTimer[id]) return;
    const wait = (lastDetail[id] === undefined ? -Infinity : lastDetail[id]) + DETAIL_GAP - now();
    if (wait <= 0) fetchDetail(id);
    else detailTimer[id] = setT(() => { delete detailTimer[id]; wantDetail(id); }, wait);
  }
  async function fetchDetail(id) {
    lastDetail[id] = now();
    detailBusy.add(id);
    try {
      const r = await getJSON("/api/loops/" + path(id));
      if (r.body && typeof r.body === "object") { details[id] = r.body; mark("loops"); }
    } catch (e) { /* keep the old detail; the next event tries again */ }
    detailBusy.delete(id);
    if (detailAgain.delete(id)) wantDetail(id);
  }

  // ---- step replays: every missing step of a loop, STEP_PAR at a time ----
  const stepQueue = [];
  const stepKnown = new Set(); // queued or in flight
  let stepRunning = 0;
  function wantStep(id, n) {
    const l = store.state.loops.find((x) => x && x.id === id);
    const want = new Set(arr(l && l.steps).map((s) => s && s.n));
    if (typeof n === "number") want.add(n);
    for (const m of want) {
      if (typeof m !== "number" || (l && m === l.step)) continue;
      const key = id + "\u0000" + m;
      if (stepKnown.has(key) || (data.STEPS[id] || {})[m] !== undefined) continue;
      stepKnown.add(key);
      stepQueue.push({ id, n: m, key });
    }
    pumpSteps();
  }
  function pumpSteps() {
    while (stepRunning < STEP_PAR && stepQueue.length) {
      const job = stepQueue.shift();
      stepRunning++;
      fetchStep(job);
    }
  }
  async function fetchStep({ id, n, key }) {
    try {
      const r = await getJSON("/api/loops/" + path(id) + "?step=" + n);
      (data.STEPS[id] = data.STEPS[id] || {})[n] = r.missing ? null : stepEntry(r.body);
      mark("steps");
    } catch (e) { /* stays undefined: a later wantStep tries again */ }
    stepKnown.delete(key);
    stepRunning--;
    pumpSteps();
  }

  // ---- run jobs: once per run; again on builds events while it runs ----
  const jobsWanted = new Set();
  const jobsBusy = new Set();
  const jobsLast = {};
  const jobsRan = new Set(); // seen running: one last fetch when it stops
  const runState = (key) => {
    const b = store.state.builds;
    const r = b && [...arr(b.active), ...arr(b.history)].find((x) => x && String(x.id) === key);
    return r ? r.state : "";
  };
  function wantJobs(runId) {
    const key = String(runId);
    if (jobsWanted.has(key)) return;
    jobsWanted.add(key);
    if (runState(key) === "running") jobsRan.add(key);
    fetchJobs(key);
  }
  async function fetchJobs(key) {
    if (jobsBusy.has(key)) return;
    jobsBusy.add(key);
    jobsLast[key] = now();
    try {
      const r = await getJSON("/api/builds/" + encodeURIComponent(key) + "/jobs");
      data.JOBS[key] = r.missing ? [] : jobsFromAPI(r.body);
      mark("jobs");
    } catch (e) { jobsWanted.delete(key); }
    jobsBusy.delete(key);
  }
  function jobsOnBuilds() {
    for (const key of jobsWanted) {
      if (runState(key) === "running") {
        jobsRan.add(key);
        if (now() - jobsLast[key] >= JOBS_GAP) fetchJobs(key);
      } else if (jobsRan.delete(key)) {
        fetchJobs(key);
      }
    }
  }

  // ---- store -> data ----
  let seen = { loops: store.state.loops, builds: store.state.builds, board: store.state.board, needs: store.state.needs, brain: store.state.brain, log: store.state.log };
  let seenStatus = store.status;
  const evIds = new Set();
  let loaded = false; // true once the first loops or builds fetch has landed

  function onStore(state) {
    if (state.loops.length || state.builds) loaded = true;
    if (state.loops !== seen.loops) {
      seen.loops = state.loops;
      const ids = new Set(state.loops.map((l) => l && l.id));
      for (const id of Object.keys(details)) if (!ids.has(id)) delete details[id];
      data.SNAP.loops = state.loops;
      data.SNAP.at = now();
      mark("loops");
      for (const l of state.loops) {
        if (l && ACTIVE.has(l.state) && (evIds.has(l.id) || lastDetail[l.id] === undefined)) wantDetail(l.id);
      }
    }
    evIds.clear();
    if (state.builds !== seen.builds) {
      seen.builds = state.builds;
      data.SNAP.builds = snapFromAPI([], details, state.builds, 0).builds;
      mark("builds");
      jobsOnBuilds();
    }
    if (state.board !== seen.board) {
      seen.board = state.board;
      Object.assign(data.BOARD, boardFromAPI(state.board));
      mark("board");
    }
    if (state.needs !== seen.needs) {
      seen.needs = state.needs;
      const n = obj(state.needs);
      data.NEEDS.loops = arr(n.loops);
      data.NEEDS.issues = arr(n.issues);
      mark("needs");
    }
    if (state.brain !== seen.brain) {
      seen.brain = state.brain;
      if (data.BRAIN && state.brain && typeof state.brain === "object") {
        for (const k of Object.keys(data.BRAIN)) delete data.BRAIN[k];
        Object.assign(data.BRAIN, state.brain);
      } else data.BRAIN = state.brain || null;
      mark("brain");
    }
    if (state.log !== seen.log) {
      seen.log = state.log;
      data.LOG = arr(state.log);
      mark("log");
    }
    if (store.status !== seenStatus) {
      seenStatus = store.status;
      mark("status");
    }
  }

  return {
    data,
    wantDetail,
    wantStep,
    wantJobs,
    get status() { return store.status; },
    get loaded() { return loaded; },
    /** True when no fetch is in flight and no redraw or retry timer is pending. */
    settled() {
      return !changeTimer && detailBusy.size === 0 && Object.keys(detailTimer).length === 0 &&
        stepRunning === 0 && stepQueue.length === 0 && jobsBusy.size === 0;
    },
    start() {
      store.subscribe(onStore);
      store.onEvent((type, id) => { if (type === "loop" || type === "step") evIds.add(id); });
      store.start();
    },
  };
}
