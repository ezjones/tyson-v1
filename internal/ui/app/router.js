// Hash routes. parse(hash) -> {name, params}; anything unknown is home.
// #/home #/work #/work/<board>/<number> #/loops #/loops/<id> #/loops/<id>/step/<n> #/log
// #/builds #/builds/<id> #/learning   (<board> is URL-encoded, "owner/N" -> owner%2FN)
// Old names: #/backlog and #/flow are #/work, #/brain is #/learning.

export const HOME = "#/home";

function int(s) {
  return /^\d+$/.test(s) ? parseInt(s, 10) : null;
}

function match(hash) {
  const h = String(hash || "");
  if (!h.startsWith("#/")) return null;
  let p;
  try {
    p = h.slice(2).split("/").map(decodeURIComponent);
  } catch (e) {
    return null;
  }
  const [a, b, c, d] = p;
  const n = p.length;
  if (a === "home" && n === 1) return { name: "home", params: {} };
  if (a === "log" && n === 1) return { name: "log", params: {} };
  if ((a === "learning" || a === "brain") && n === 1) return { name: "learning", params: {} };
  if (a === "loops") {
    if (n === 1) return { name: "loops", params: {} };
    if (n === 2 && b) return { name: "loop", params: { id: b } };
    if (n === 4 && b && c === "step" && int(d) !== null) return { name: "step", params: { id: b, n: int(d) } };
  }
  if (a === "builds") {
    if (n === 1) return { name: "builds", params: {} };
    if (n === 2 && b) return { name: "build", params: { id: b } };
  }
  if (a === "work" || a === "backlog" || a === "flow") {
    if (n === 1) return { name: "work", params: {} };
    if (n === 3 && b && int(c) !== null) return { name: "item", params: { board: b, number: int(c) } };
  }
  return null;
}

export function parse(hash) {
  return match(hash) || { name: "home", params: {} };
}

// Build a hash from a route name and params (the inverse of parse).
export function href(name, params = {}) {
  const e = encodeURIComponent;
  switch (name) {
    case "loop": return "#/loops/" + e(params.id);
    case "step": return "#/loops/" + e(params.id) + "/step/" + params.n;
    case "build": return "#/builds/" + e(params.id);
    case "item": return "#/work/" + e(params.board) + "/" + params.number;
    default: return "#/" + name;
  }
}

// The new hash for an old route name (#/backlog, #/flow, #/brain), or null when the hash is not one.
export function redirect(hash) {
  const m = /^#\/(backlog|flow|brain)(\/.*)?$/.exec(String(hash || ""));
  if (!m || !match(hash)) return null;
  return href(parse(hash).name, parse(hash).params);
}

// The workspace (1 Home, 2 Work, 3 Loops, 4 Builds, 5 Learning) a route belongs to; the Log is in Loops.
export function wsOf(route) {
  switch (route.name) {
    case "work": case "item": return 2;
    case "loops": case "loop": case "step": case "log": return 3;
    case "builds": case "build": return 4;
    case "learning": return 5;
    default: return 1;
  }
}

// The hash for a workspace and what is selected in it: {board, number} in Work, {id, step} in Loops, {id} in Builds.
export function hashFor(ws, sel = {}) {
  switch (ws) {
    case 2: return sel.board != null && sel.number != null ? href("item", sel) : href("work");
    case 3: return sel.id != null ? (sel.step != null ? href("step", { id: sel.id, n: sel.step }) : href("loop", sel)) : href("loops");
    case 4: return sel.id != null ? href("build", sel) : href("builds");
    case 5: return href("learning");
    default: return HOME;
  }
}

// What a route selects, by id and never by position. data = {loops: [{id}], builds: [{id}], items: [{bd, n}]}.
// A missing key means the route names nothing there; -1 means it names something that is not in the data.
export function selectionFor(route, data = {}) {
  const out = { ws: wsOf(route), log: route.name === "log" };
  const find = (list, f) => (list || []).findIndex(f);
  if (route.name === "loop" || route.name === "step") {
    out.loop = find(data.loops, (l) => l.id === route.params.id);
    out.step = route.name === "step" ? route.params.n : null;
  } else if (route.name === "build") {
    out.build = find(data.builds, (b) => String(b.id) === route.params.id);
  } else if (route.name === "item") {
    out.item = find(data.items, (x) => x.bd === route.params.board && x.n === route.params.number);
  }
  return out;
}

// Call cb(route) now and on every hashchange (Back and Forward included). An unknown
// hash is rewritten to #/home, an old name to its new one (history.replaceState when win has it, so
// there is no extra history entry). Returns a stop function. win is injectable for tests.
export function watch(win, cb) {
  const rewrite = (h) => {
    if (win.history && typeof win.history.replaceState === "function") win.history.replaceState(null, "", h);
    else win.location.hash = h;
  };
  const run = () => {
    const h = win.location.hash;
    if (!match(h)) rewrite(HOME);
    else {
      const to = redirect(h);
      if (to) rewrite(to);
    }
    cb(parse(win.location.hash));
  };
  win.addEventListener("hashchange", run);
  run();
  return () => win.removeEventListener("hashchange", run);
}
