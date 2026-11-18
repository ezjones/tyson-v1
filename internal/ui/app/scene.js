// Pure models for the Home 3D scenes: store state in, plain descriptions out. No WebGL, no DOM.
// Every model has `still`: true when nothing moves (nothing running, or Calm), so the renderer draws one frame.
// Jobs are not in the store proper: state.jobs, when present, maps a run id to its Task 8 jobs.
const arr = (v) => (Array.isArray(v) ? v : []);
const obj = (v) => (v && typeof v === "object" && !Array.isArray(v) ? v : {});
const rows = (v) => arr(v).filter((x) => x && typeof x === "object");
const str = (v) => (typeof v === "string" ? v : "");

const running = (state) => rows(obj(state).loops).filter((l) => l.state === "running");

/** The working agents of a running loop: its agents, or one for a staged role with no agent list. */
function workingAgents(l) {
  const as = rows(l.agents);
  if (as.length) return as.filter((a) => a.state === "working").map((a, i) => ({ loop: str(l.id), repo: str(l.repo), role: str(a.role), i }));
  return str(obj(l.stage).who) ? [{ loop: str(l.id), repo: str(l.repo), role: str(l.stage.who), i: 0 }] : [];
}

/** The cube states of one runner: one per step of the jobs the runner took in its active run. */
function cubesOf(state, runner) {
  const s = obj(state);
  const b = obj(s.builds);
  const run = rows(b.active).find((r) => r.runner === runner.name);
  if (!run || !runner.busy) return [];
  const jobs = rows(arr(obj(s.jobs)[run.id])).filter((j) => !j.runner || j.runner === runner.name);
  const out = [];
  for (const j of jobs) {
    for (const st of rows(j.steps)) {
      if (st.status === "completed") out.push(st.conclusion === "failure" ? "failed" : "done");
      else if (st.status === "in_progress") out.push("running");
      else out.push("pending");
    }
  }
  return out;
}

const busyRunners = (state) => rows(obj(obj(state).builds).runners).filter((r) => r.busy);

/** Fleet view: {towers [{repo, n}], orbs [{loop, repo, role, i}], runners [{name, busy, cubes []}], still}. */
export function fleetModel(state, opts = {}) {
  const s = obj(state);
  const byRepo = new Map();
  for (const it of rows(obj(s.board).items)) {
    if (it.state !== "OPEN" || it.status === "Done") continue;
    const repo = str(it.repo);
    if (repo) byRepo.set(repo, (byRepo.get(repo) || 0) + 1);
  }
  const live = running(s);
  const orbs = live.flatMap(workingAgents);
  const runners = rows(obj(s.builds).runners).filter((r) => str(r.name)).map((r) => ({ name: r.name, busy: !!r.busy, cubes: cubesOf(s, r) }));
  const active = live.length > 0 || runners.some((r) => r.busy);
  return { towers: [...byRepo].map(([repo, n]) => ({ repo, n })), orbs, runners, still: !!(opts && opts.calm) || !active };
}

/** Loops gyroscope: {rings [{loop, repo, i}], still}; one ring per running loop. */
export function loopsModel(state, opts = {}) {
  const rings = running(state).map((l, i) => ({ loop: str(l.id), repo: str(l.repo), i }));
  return { rings, still: !!(opts && opts.calm) || rings.length === 0 };
}

/** Builds towers: {towers [{runner, busy, height 0..1}], still}; one per runner, as tall as its run is done. */
export function buildsModel(state, opts = {}) {
  const s = obj(state);
  const towers = rows(obj(s.builds).runners).filter((r) => str(r.name)).map((r) => {
    const cubes = cubesOf(s, r);
    const done = cubes.filter((c) => c === "done" || c === "failed").length;
    return { runner: r.name, busy: !!r.busy, height: cubes.length ? done / cubes.length : 0 };
  });
  return { towers, still: !!(opts && opts.calm) || busyRunners(s).length === 0 };
}
