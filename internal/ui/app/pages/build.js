// Build detail: #/builds/<id>. The vertical job/step pipeline, the film strip of earlier runs of the
// same repo and workflow, and the facts. createBuild owns the fetching; buildView is a pure render.
import { html, mount, attrURL } from "../html.js";
import { href } from "../router.js";
import { msText, durText, stateWord } from "./builds.js";

const arr = (v) => (Array.isArray(v) ? v : []);
const obj = (v) => (v && typeof v === "object" && !Array.isArray(v) ? v : {});
const str = (v) => (typeof v === "string" || (typeof v === "number" && Number.isFinite(v)) ? String(v) : "");
const FAIL = ["failure", "timed_out", "startup_failure"];
const failed = (x) => FAIL.includes(x && x.conclusion);
const time = (v) => {
  const t = typeof v === "string" && v ? Date.parse(v) : NaN;
  return Number.isFinite(t) ? t : null;
};

/** {job, step} indexes of the first failed step across the jobs, or null. */
export function firstFailed(jobs) {
  const js = arr(jobs);
  for (let j = 0; j < js.length; j++) {
    const ss = arr(obj(js[j]).steps);
    for (let s = 0; s < ss.length; s++) if (failed(ss[s])) return { job: j, step: s };
  }
  return null;
}

/** Duration of a job or step: live from now while it has started and not finished. */
function span(x, now) {
  const a = time(x.startedAt);
  if (a === null) return "";
  const done = time(x.completedAt);
  if (done !== null) return msText(done - a);
  return x.status === "in_progress" ? msText(Number.isFinite(now) ? now - a : NaN) : "";
}

const cls = (x) => {
  if (x.status === "in_progress") return "running";
  if (x.status && x.status !== "completed") return "queued";
  if (x.conclusion === "success") return "ok";
  if (failed(x)) return "failed";
  return x.conclusion ? "stopped" : "queued";
};

export function pipelineView(jobs, now) {
  const js = arr(jobs);
  if (!js.some((j) => j && typeof j === "object")) return html`<p class="empty">No jobs yet.</p>`;
  const ff = firstFailed(js);
  return html`<div class="pipe">${js.map((j0, ji) => {
    const j = obj(j0);
    return html`<div class="pjob p-${cls(j)}"><div class="ph1"><span class="dot"></span><b>${str(j.name)}</b><span class="pd">${span(j, now)}</span><span class="pr">${str(j.runner)}</span></div>
      <div class="rail">${arr(j.steps).map((s0, si) => {
        const s = obj(s0);
        const here = !!ff && ff.job === ji && ff.step === si;
        return html`<div class="pstep p-${cls(s)} ${failed(s) ? "failed" : ""}" ${here ? html`data-here="1"` : ""}><span class="dot"></span><span class="pn">${str(s.name)}</span><span class="pd">${span(s, now)}</span>${here ? html`<span class="here">failed here</span>` : ""}</div>`;
      })}</div></div>`;
  })}</div>`;
}

function strip(runs, id) {
  const rs = arr(runs).filter((r) => r && typeof r === "object" && r.id !== undefined && r.id !== null);
  if (!rs.length) return html`<p class="empty">No earlier runs.</p>`;
  return html`<div class="fs"><div class="fwin"><div class="fstrip">${rs.map((r) => html`<a class="ftile e-${r.state === "ok" ? "ok" : r.state === "running" ? "live" : r.state === "failed" ? "fail" : "skip"} ${str(r.id) === id ? "on" : ""}" href="${href("build", { id: str(r.id) })}" title="${str(r.title)}"><span class="n">${str(r.id)}</span><span class="m">${[durText(r.started || r.created, r.updated), stateWord(r.state)].filter(Boolean).join(" · ")}</span><span class="m">${str(r.branch)}</span><span class="m w">${str(r.title)}</span></a>`)}</div></div></div>`;
}

export function buildView(run, jobs, runs, now) {
  const r = obj(run);
  if (!r.id) return html`<div class="bd"><p class="empty">No such build.</p></div>`;
  const live = r.state === "running";
  const facts = [["org", str(r.org)], ["branch", str(r.branch)], ["event", str(r.event)], ["runner", str(r.runner)], ["conclusion", str(r.conclusion)], ["took", durText(r.started || r.created, r.updated, live, now)]].filter((f) => f[1]);
  const url = str(r.url) ? attrURL(r.url) : "#";
  return html`<div class="bd dtl">
    <div class="dh"><div class="d1"><b class="rp">${str(r.repo)}</b><span class="sc">${str(r.workflow)}</span><span class="st s-${str(r.state)}">${stateWord(r.state)}</span></div>
      <p class="dis"><span class="ti">${str(r.title)}</span>${url !== "#" ? html` <a class="ref" href="${url}" target="_blank" rel="noopener">Open the run on GitHub</a>` : ""}</p>
      <div class="dfacts">${facts.map((f) => html`<span><b>${f[1]}</b><i>${f[0]}</i></span>`)}</div></div>
    <h3 class="dsec">Earlier runs</h3>${strip(runs, str(r.id))}
    <h3 class="dsec">Pipeline</h3>${pipelineView(jobs, now)}
  </div>`;
}

/** The fetching side: GET /api/builds/<id>/jobs and /api/builds/runs?repo=&workflow=. */
export function createBuild({ id, repo = "", workflow = "", fetch: f = globalThis.fetch, onData = () => {} }) {
  let stopped = false;
  let pending = Promise.resolve();
  const get = async (u) => {
    try {
      const r = await f(u);
      return r.ok ? await r.json() : null;
    } catch (e) {
      return null;
    }
  };
  const self = {
    jobs: null,
    runs: null,
    repo,
    workflow,
    /** Learn the run's repo and workflow (from the store) once they are known. */
    setRun(rp, wf) {
      self.repo = rp;
      self.workflow = wf;
    },
    load() {
      pending = (async () => {
        const e = encodeURIComponent;
        const [jobs, runs] = await Promise.all([
          get("/api/builds/" + e(id) + "/jobs"),
          self.repo && self.workflow ? get("/api/builds/runs?repo=" + e(self.repo) + "&workflow=" + e(self.workflow)) : null,
        ]);
        if (stopped) return;
        if (Array.isArray(jobs)) self.jobs = jobs;
        if (Array.isArray(runs)) self.runs = runs;
        onData();
      })();
      return pending;
    },
    settled: () => pending,
    stop() { stopped = true; },
  };
  return self;
}

const inst = new WeakMap();

export function buildStop(el) {
  const p = inst.get(el);
  if (!p) return;
  p.stop();
  inst.delete(el);
}

const findRun = (state, id) => {
  const b = obj(state && state.builds);
  return arr(b.active).concat(arr(b.history)).find((r) => r && str(r.id) === id) || null;
};

/** Fill el with the page. ctx: {route, state, fetch?, setInterval?, clearInterval?}. */
export function buildPage(el, ctx) {
  const { id } = ctx.route.params;
  let p = inst.get(el);
  if (p && p.id !== id) {
    buildStop(el);
    p = null;
  }
  if (!p) {
    p = { id, ctx, key: "", timer: null, ctl: null };
    const draw = () => {
      const run = findRun(p.ctx.state, id) || (p.ctl.runs || []).find((r) => r && str(r.id) === id) || null;
      mount(el, buildView(run, p.ctl.jobs, p.ctl.runs, Date.now()));
    };
    p.ctl = createBuild({ id, fetch: ctx.fetch, onData: draw });
    const si = ctx.setInterval || globalThis.setInterval.bind(globalThis);
    const ci = ctx.clearInterval || globalThis.clearInterval.bind(globalThis);
    p.timer = si(draw, 1000);
    p.draw = draw;
    p.stop = () => {
      p.ctl.stop();
      ci(p.timer);
    };
    inst.set(el, p);
    el.dataset.page = "build";
  }
  p.ctx = ctx;
  // Load when the run first shows up or changes (the builds event brings a new state/updated).
  const run = findRun(ctx.state, id);
  const key = run ? [run.repo, run.workflow, run.state, run.updated].join("|") : "none";
  if (key !== p.key) {
    p.key = key;
    if (run) p.ctl.setRun(str(run.repo), str(run.workflow));
    p.ctl.load();
  }
  p.draw();
}
