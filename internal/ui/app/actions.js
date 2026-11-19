// The two writes the page makes, each only on a click: a runner switch and a board move.
// Neither throws; both resolve {ok, err}.
const obj = (v) => (v && typeof v === "object" && !Array.isArray(v) ? v : {});
const str = (v) => (typeof v === "string" || (typeof v === "number" && Number.isFinite(v)) ? String(v) : "");

/** "on", "off", "draining" or "error" for a runner the hub can switch; "" for one it cannot. */
export function runnerState(r) {
  r = obj(r);
  if (!r.switch) return "";
  if (r.err) return "error";
  if (r.online && r.draining) return "draining";
  return r.online ? "on" : "off";
}

/** POST a runner command. Resolves {ok, err}; never throws. */
export async function postRunner(f, name, action) {
  try {
    const res = await f("/api/runners/" + encodeURIComponent(name) + "/" + action, { method: "POST", headers: { "X-Tyson-Action": "1" } });
    if (res.ok) return { ok: true, err: "" };
    let msg = "";
    try {
      const j = await res.json();
      msg = str(j && j.err);
    } catch (e) { /* no body */ }
    return { ok: false, err: msg || str(res.statusText) || "error " + str(res.status) };
  } catch (e) {
    return { ok: false, err: "hub not reachable" };
  }
}

/**
 * Move item to status as the hub's POST /api/board/move asks: change it at once, undo it when the hub says no.
 * A 409 (a live loop is on it) awaits confirm(msg), and yes resends with force. Resolves {ok, err, declined?}.
 */
export async function moveItem({ fetch: f, confirm, item, status, redraw = () => {} }) {
  const from = item.status;
  let force = false;
  for (;;) {
    item.status = status;
    redraw();
    let res, j = {};
    try {
      const body = { board: item.board, item: item.id, status };
      if (force) body.force = true;
      res = await f("/api/board/move", { method: "POST", headers: { "X-Tyson-Action": "1", "Content-Type": "application/json" }, body: JSON.stringify(body) });
    } catch (e) {
      item.status = from;
      redraw();
      return { ok: false, err: "hub not reachable" };
    }
    try { j = obj(await res.json()); } catch (e) { /* no body */ }
    if (res.ok) {
      item.status = str(j.status) || status;
      redraw();
      return { ok: true, err: "" };
    }
    item.status = from;
    redraw();
    if (res.status === 409 && !force && typeof confirm === "function") {
      if (await confirm("loop " + (str(j.loop) || "a loop") + " is on this — move anyway?")) { force = true; continue; }
      return { ok: false, err: "", declined: true };
    }
    return { ok: false, err: str(j.err) || str(res.statusText) || "error " + str(res.status) };
  }
}
