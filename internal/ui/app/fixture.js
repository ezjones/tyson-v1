// Fixture mode: the parity run injects the prototype's data as window globals (window.TYSON_FIXTURE = 1).
// The hub never sets them, so fixture mode cannot happen on live data. Nothing here is fetched.

const NEEDY = new Set(["needs-you", "crashed"]);

// /api/needs from loops: only the loops that wait on the user or died.
export function needsFromLoops(loops) {
  const out = [];
  for (const l of Array.isArray(loops) ? loops : []) {
    if (!l || !NEEDY.has(l.state)) continue;
    const n = { id: l.id, repo: l.repo, scope: l.scope, state: l.state, item: l.item, title: l.title, since: l.since };
    if (l.ask) n.ask = l.ask;
    if (l.note) n.note = l.note;
    out.push(n);
  }
  return { loops: out, issues: [] };
}

// null unless the parity run set window.TYSON_FIXTURE.
export function fixtureData(win) {
  if (!win || !win.TYSON_FIXTURE) return null;
  const SNAP = win.SNAP || { loops: [], details: {}, builds: { active: [], history: [], runners: [] }, at: 0 };
  return { SNAP, BOARD: win.BOARD || { at: 0, items: [] }, STEPS: win.STEPS || {}, JOBS: win.JOBS || {}, BRAIN: win.BRAIN || null, NEEDS: needsFromLoops(SNAP.loops) };
}

const FIXTURE_BOARD = "fixture/1";

// The store's state from fixtureData(): board items expanded from the compact {r,n,t,u,s,st,l,cm,cr,up,b} form.
export function fixtureState(d) {
  const statuses = [];
  const items = (d.BOARD.items || []).map((c) => {
    if (c.s && !statuses.includes(c.s)) statuses.push(c.s);
    return {
      board: FIXTURE_BOARD, id: "fx-" + c.r + "-" + c.n, repo: c.r, number: c.n, title: c.t, url: c.u,
      state: c.st, status: c.s, labels: c.l || [], created: c.cr || 0, updated: c.up || 0, closed: 0, comments: c.cm || 0, body: c.b || "",
    };
  });
  const board = { at: d.BOARD.at, boards: [{ id: "fx", owner: "fixture", number: 1, title: "Fixture", statuses, options: statuses.map((n) => ({ id: n, name: n })), err: "", at: d.BOARD.at }], items };
  const b = d.SNAP.builds || {};
  const builds = { active: b.active || [], history: b.history || [], runners: b.runners || [], err: b.err || "", at: b.at || d.SNAP.at || 0 };
  return { loops: d.SNAP.loops || [], builds, board, needs: d.NEEDS, brain: d.BRAIN, log: [] };
}
