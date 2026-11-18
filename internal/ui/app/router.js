// Hash routes. parse(hash) -> {name, params}; anything unknown is home.
// #/home #/loops #/loops/<id> #/loops/<id>/step/<n> #/log #/builds #/builds/<id>
// #/backlog #/backlog/<board>/<number> #/brain   (<board> is URL-encoded, "owner/N" -> owner%2FN)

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
  if (a === "brain" && n === 1) return { name: "brain", params: {} };
  if (a === "loops") {
    if (n === 1) return { name: "loops", params: {} };
    if (n === 2 && b) return { name: "loop", params: { id: b } };
    if (n === 4 && b && c === "step" && int(d) !== null) return { name: "step", params: { id: b, n: int(d) } };
  }
  if (a === "builds") {
    if (n === 1) return { name: "builds", params: {} };
    if (n === 2 && b) return { name: "build", params: { id: b } };
  }
  if (a === "backlog") {
    if (n === 1) return { name: "backlog", params: {} };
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
    case "item": return "#/backlog/" + e(params.board) + "/" + params.number;
    default: return "#/" + name;
  }
}

// Call cb(route) now and on every hashchange (Back and Forward included). An unknown
// hash is rewritten to #/home. Returns a stop function. win is injectable for tests.
export function watch(win, cb) {
  const run = () => {
    if (!match(win.location.hash)) win.location.hash = HOME;
    cb(parse(win.location.hash));
  };
  win.addEventListener("hashchange", run);
  run();
  return () => win.removeEventListener("hashchange", run);
}
