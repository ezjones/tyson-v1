// The hub's read-only API (tyson hub: /api/loops, /api/loops/{id}, /api/log, /api/health) as the data main.js draws.
// Module scope only declares state; fetching happens in refresh(), which main.js calls from a timer task.

export const DEFAULT_HUB = "http://127.0.0.1:7433";

// One array, mutated in place, so main.js can keep importing it.
export const LOOPS = [];

// Where the hub stands: its /api/health, or the error of the last refresh. ok is false until the first answer.
export const HUB = { ok: false, url: DEFAULT_HUB, health: null, error: null };

let DETAIL = null; // the /api/loops/{id} answer for the shown loop and step
let LOG = []; // the latest /api/log
const DESCS = new Map(); // item -> one-line description, from the log markers and the detail

const get = async (url) => {
  const r = await fetch(url);
  if (!r.ok) throw new Error(`${url}: HTTP ${r.status}`);
  return r.json();
};

const escId = (id) => id.split("/").map(encodeURIComponent).join("/");

// Fetches the loops, the health, the log and, for `sel` (a loop id) and `step`, that loop's detail.
// Any failure marks the hub unreachable and keeps what was last shown; nothing is ever invented.
export async function refresh(url, sel = null, step = 0) {
  const base = String(url || DEFAULT_HUB).replace(/\/+$/, "");
  HUB.url = base;
  try {
    const [loops, health, log] = await Promise.all([get(`${base}/api/loops`), get(`${base}/api/health`), get(`${base}/api/log?limit=500`)]);
    const id = sel && loops.some((l) => l.id === sel) ? sel : loops[0]?.id;
    let detail = null;
    if (id) {
      try {
        detail = await get(`${base}/api/loops/${escId(id)}${step ? `?step=${step}` : ""}`);
      } catch (_e) {
        detail = null; // the loop ended or the id went away between the two calls; the list is still good
      }
    }
    LOOPS.splice(0, LOOPS.length, ...(Array.isArray(loops) ? loops : []));
    LOG = Array.isArray(log) ? log : [];
    for (const e of LOG) if (e.desc && e.item) DESCS.set(e.item, e.desc);
    DETAIL = detail;
    if (detail?.issue?.desc) DESCS.set(detail.issue.ref, detail.issue.desc);
    HUB.health = health;
    HUB.ok = true;
    HUB.error = null;
  } catch (e) {
    HUB.ok = false;
    HUB.error = String(e?.message ?? e);
  }
}

const shows = (loop, step) => DETAIL && DETAIL.id === loop?.id && (step == null || DETAIL.stepN === step.n);

// The feed of the shown loop's shown step: [time, who, kind, text] lines. Empty until the detail arrives.
export function feedFor(loop, step) {
  return shows(loop, step) ? DETAIL.feed ?? [] : [];
}

// Who works inside the shown step.
export function agentsFor(loop, step) {
  return shows(loop, step) ? DETAIL.agents ?? [] : [];
}

export const issueUrl = (item) => {
  const [repo, n] = String(item ?? "").split("#");
  return repo && repo.includes("/") && n ? `https://github.com/${repo}/issues/${n}` : "";
};

export const issueDesc = (item) => DESCS.get(item) ?? "";

// The loop's issue; a bare one (ref, title, link) until the detail arrives.
export function issueFor(loop) {
  const bare = { ref: loop.item, title: loop.title, url: issueUrl(loop.item), status: "", labels: [], plan: "", accept: [], last: [null, null, null], desc: "" };
  return shows(loop, null) && DETAIL.issue ? { ...bare, ...DETAIL.issue } : bare;
}

// The Log view's entries, oldest first, as the hub sent them.
export function buildLog() {
  return [...LOG].sort((a, b) => a.at - b.at);
}
