// The data store: /api/loops and /api/builds plus the /api/events stream.
// Everything it needs from the outside is injected, so tests need no network and no timers:
//   createStore({fetch, EventSource, now, setTimeout, clearTimeout, url})
// State: {loops [], builds {active, history, runners, err, at} | null, board {at, boards, items} | null, log [] (last 2000)}.
// An SSE event is {type, data}; data is the raw frame text or its parsed {loop, data} wrapper.

const LOG_MAX = 2000;
const BACKOFF_MIN = 1000;
const BACKOFF_MAX = 30000;

export function createStore(deps = {}) {
  const fetchFn = deps.fetch || globalThis.fetch;
  const ES = deps.EventSource || globalThis.EventSource;
  const setT = deps.setTimeout || globalThis.setTimeout.bind(globalThis);
  const clearT = deps.clearTimeout || globalThis.clearTimeout.bind(globalThis);
  const url = deps.url || "/api/events";

  const state = { loops: [], builds: null, board: null, needs: null, brain: null, log: [] };
  const subs = new Set();
  const evs = new Set();
  let status = "live";
  let es = null;
  let timer = null;
  let backoff = BACKOFF_MIN;
  let running = false;
  let pending = Promise.resolve();

  const notify = () => subs.forEach((f) => f(state));

  function dedupe(list) {
    const seen = new Map();
    for (const l of list) if (l && l.id !== undefined) seen.set(l.id, l);
    return [...seen.values()];
  }

  async function getJSON(path) {
    const r = await fetchFn(path);
    if (!r.ok) throw new Error(path + " " + r.status);
    return r.json();
  }

  // Re-fetch everything. A route that fails keeps its previous data.
  function load() {
    pending = Promise.all([getJSON("/api/loops").catch(() => null), getJSON("/api/builds").catch(() => null), getJSON("/api/log?limit=500").catch(() => null), getJSON("/api/board").catch(() => null), getJSON("/api/needs").catch(() => null), getJSON("/api/brain").catch(() => null)]).then(([loops, builds, log, board, needs, brain]) => {
      if (Array.isArray(loops)) state.loops = dedupe(loops);
      if (builds && typeof builds === "object") state.builds = builds;
      if (board && typeof board === "object" && !Array.isArray(board)) state.board = board;
      if (needs && typeof needs === "object" && !Array.isArray(needs)) state.needs = needs;
      if (brain && typeof brain === "object" && !Array.isArray(brain)) state.brain = brain;
      if (Array.isArray(log)) state.log = log.slice(-LOG_MAX);
      notify();
    });
    return pending;
  }

  function parseFrame(data) {
    if (typeof data !== "string") return data == null ? {} : data;
    try {
      const m = JSON.parse(data);
      return m && typeof m === "object" ? m : {};
    } catch (e) {
      return null;
    }
  }

  function apply(ev) {
    const m = parseFrame(ev && ev.data);
    if (m === null) return;
    const d = m.data;
    if (ev && (ev.type === "loop" || ev.type === "step")) {
      const who = m.loop !== undefined ? m.loop : d && d.id;
      if (who !== undefined && who !== "") evs.forEach((f) => f(ev.type, who));
    }
    switch (ev && ev.type) {
      case "loop": {
        const id = m.loop !== undefined ? m.loop : d && d.id;
        if (id === undefined || id === "") return;
        const rest = state.loops.filter((l) => l.id !== id);
        if (d === undefined || d === null || d === "") {
          state.loops = rest;
        } else {
          const at = state.loops.findIndex((l) => l.id === id);
          state.loops = at < 0 ? [...state.loops, d] : state.loops.map((l) => (l.id === id ? d : l));
        }
        break;
      }
      case "step": {
        const l = state.loops.find((x) => x.id === m.loop);
        if (!l || !Array.isArray(d)) return;
        state.loops = state.loops.map((x) => (x === l ? { ...x, steps: d } : x));
        break;
      }
      case "log":
        if (!d || typeof d !== "object") return;
        state.log = state.log.concat([d]).slice(-LOG_MAX);
        break;
      case "builds":
        if (!d || typeof d !== "object") return;
        state.builds = d;
        break;
      case "needs":
        // data = the whole Needs object {loops, issues}, not wrapped.
        if (!Array.isArray(m.loops) && !Array.isArray(m.issues)) return;
        state.needs = m;
        break;
      case "board": {
        // data = {board, items, removed}: upsert items, drop removed ids, for that board only.
        if (!d || typeof d !== "object" || !state.board) return;
        const board = d.board || "";
        const gone = new Set(Array.isArray(d.removed) ? d.removed : []);
        const key = (it) => (it.board || "") + "\u0000" + (it.id || "");
        let items = Array.isArray(state.board.items) ? state.board.items.filter((it) => !(it && it.board === board && gone.has(it.id))) : [];
        const at = new Map(items.map((it, i) => [key(it), i]));
        for (const it of Array.isArray(d.items) ? d.items : []) {
          if (!it || typeof it !== "object" || it.id === undefined) continue;
          if (at.has(key(it))) items[at.get(key(it))] = it;
          else { at.set(key(it), items.length); items.push(it); }
        }
        state.board = { ...state.board, items };
        break;
      }
      default:
        return;
    }
    notify();
  }

  function setStatus(s) {
    if (status === s) return;
    status = s;
    notify();
  }

  function connect() {
    if (!running || !ES) return;
    const src = new ES(url);
    es = src;
    for (const type of ["loop", "step", "log", "builds", "board", "needs"]) {
      src.addEventListener(type, (e) => apply({ type, data: e.data }));
    }
    src.addEventListener("open", () => {
      if (es !== src) return;
      backoff = BACKOFF_MIN;
      setStatus("live");
      load();
    });
    src.addEventListener("error", () => {
      if (es !== src) return;
      src.close();
      es = null;
      setStatus("reconnecting");
      if (timer) return;
      const wait = backoff;
      backoff = Math.min(backoff * 2, BACKOFF_MAX);
      timer = setT(() => {
        timer = null;
        connect();
      }, wait);
    });
  }

  return {
    state,
    get status() { return status; },
    load,
    apply,
    settled: () => pending,
    // Fixture mode: replace the state wholesale and notify. Never opens the stream.
    seed(next) {
      Object.assign(state, next);
      notify();
    },
    // fn(type, loopId) on every loop or step event, before the state notifies.
    onEvent(fn) {
      evs.add(fn);
      return () => evs.delete(fn);
    },
    subscribe(fn) {
      subs.add(fn);
      return () => subs.delete(fn);
    },
    // Open the stream; every (re)open loads once, the first included.
    start() {
      if (running) return;
      running = true;
      connect();
    },
    stop() {
      running = false;
      if (timer) clearT(timer);
      timer = null;
      if (es) es.close();
      es = null;
    },
  };
}
