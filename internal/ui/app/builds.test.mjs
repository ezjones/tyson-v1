import test from "node:test";
import assert from "node:assert/strict";
import { runnerState, durText, buildsView, postRunner } from "./pages/builds.js";
import { pipelineView, firstFailed, buildView, createBuild } from "./pages/build.js";

const R = (extra = {}) => ({ name: "r1", online: true, busy: false, switch: false, draining: false, want: "", err: "", pending: false, ...extra });
const run = (id, extra = {}) => ({ id, org: "acme", repo: "app", workflow: "CI", title: "T" + id, branch: "main", event: "push", status: "completed", conclusion: "success", state: "ok", url: "https://github.com/acme/app/actions/runs/" + id, runner: "r1", created: 1000, started: 2000, updated: 62000, ...extra });
const step = (number, conclusion, status = "completed") => ({ number, name: "s" + number, status, conclusion, startedAt: "2026-11-17T10:00:00Z", completedAt: "2026-11-17T10:00:30Z" });

test("a runner with switch:false shows no switch and is never 'on'", () => {
  assert.equal(runnerState(R({ switch: false, online: true })), "");
  const out = buildsView({ runners: [R()], active: [], history: [] }, 0).toString();
  assert.doesNotMatch(out, /<button/);
  assert.doesNotMatch(out, />on</);
  assert.match(out, /idle/);
});

test("switchable runner states: on, off, draining, error", () => {
  assert.equal(runnerState(R({ switch: true, online: true })), "on");
  assert.equal(runnerState(R({ switch: true, online: false })), "off");
  assert.equal(runnerState(R({ switch: true, online: true, draining: true })), "draining");
  assert.equal(runnerState(R({ switch: true, online: false, err: "boom" })), "error");
  const out = buildsView({ runners: [R({ switch: true, online: true })], active: [], history: [] }, 0).toString();
  assert.match(out, /<button[^>]*data-runner="r1"[^>]*data-action="off"/);
  const dr = buildsView({ runners: [R({ switch: true, draining: true })], active: [], history: [] }, 0).toString();
  assert.match(dr, /data-action="cancel-drain"/);
});

test("the switch is disabled while a command runs", () => {
  const out = buildsView({ runners: [R({ switch: true, pending: true })], active: [], history: [] }, 0).toString();
  assert.match(out, /<button[^>]*data-runner="r1"[^>]*disabled/);
});

test("postRunner posts like the old page", async () => {
  const calls = [];
  const f = async (u, o) => { calls.push([u, o]); return { ok: true }; };
  const r = await postRunner(f, "a b", "on");
  assert.deepEqual(r, { ok: true, err: "" });
  assert.equal(calls[0][0], "/api/runners/a%20b/on");
  assert.equal(calls[0][1].method, "POST");
  assert.equal(calls[0][1].headers["X-Tyson-Action"], "1");
  const bad = await postRunner(async () => ({ ok: false, status: 500, statusText: "x", json: async () => ({ err: "no luck" }) }), "a", "off");
  assert.deepEqual(bad, { ok: false, err: "no luck" });
  assert.equal((await postRunner(async () => { throw new Error("x"); }, "a", "off")).err, "hub not reachable");
});

test("rows: running duration is live from now; finished is fixed", () => {
  const b = { runners: [], active: [run(1, { state: "running", status: "in_progress", conclusion: "", started: 1000 })], history: [run(2)] };
  assert.match(buildsView(b, 1000 + 125000).toString(), /2m 05s/);
  assert.match(buildsView(b, 1000 + 185000).toString(), /3m 05s/);
  assert.match(buildsView(b, 999999).toString(), /1m 00s/);
  assert.equal(durText(0, 5), "");
  assert.match(buildsView(b, 0).toString(), /href="#\/builds\/1"/);
});

test("empty builds: empty state and no NaN/undefined/null", () => {
  assert.match(buildsView({ runners: [], active: [], history: [] }, 0).toString(), /No builds/);
  for (const b of [null, {}, { runners: null, active: null }, { runners: [{}], active: [{}], history: [{ id: "x", started: "no" }] }]) {
    assert.doesNotMatch(buildsView(b, 0).toString(), /NaN|undefined|null/);
  }
});

test("pipeline marks only the first failed step", () => {
  const jobs = [
    { name: "build", status: "completed", conclusion: "failure", startedAt: "2026-11-17T10:00:00Z", completedAt: "2026-11-17T10:01:00Z", steps: [step(1, "success"), step(2, "failure"), step(3, "failure")] },
    { name: "test", status: "completed", conclusion: "failure", steps: [step(1, "failure")] },
  ];
  assert.deepEqual(firstFailed(jobs), { job: 0, step: 1 });
  const out = pipelineView(jobs, 0).toString();
  assert.equal(out.match(/failed here/g).length, 1);
  assert.match(out, /class="pstep[^"]*\bfailed\b[^"]*"[^>]*data-here="1"/);
  assert.equal(firstFailed([]), null);
});

test("a running job's live duration uses the clock passed in", () => {
  const start = Date.parse("2026-11-17T10:00:00Z");
  const jobs = [{ name: "build", status: "in_progress", conclusion: "", startedAt: "2026-11-17T10:00:00Z", completedAt: "", steps: [step(1, "", "in_progress")] }];
  assert.match(pipelineView(jobs, start + 65000).toString(), /1m 05s/);
  assert.match(pipelineView(jobs, start + 3725000).toString(), /1h 02m/);
});

test("build detail: facts, link to the run, film strip of earlier runs", () => {
  const runs = [run(5), run(4, { state: "failed", conclusion: "failure" })];
  const out = buildView(run(5), [], runs, 0).toString();
  assert.match(out, /acme/);
  assert.match(out, /href="https:\/\/github.com\/acme\/app\/actions\/runs\/5"/);
  assert.match(out, /class="ftile[^"]*"[^>]*href="#\/builds\/4"/);
  assert.match(out, /class="ftile[^"]*\bon\b[^"]*"[^>]*href="#\/builds\/5"/);
});

test("build detail over empty data: empty state, no NaN/undefined/null, escaped, unsafe url dropped", () => {
  assert.match(buildView(null, null, null, 0).toString(), /not found|No such build/i);
  for (const a of [[{}, [], [], 0], [{ id: 1 }, [{}], [{}], 0], [{ id: 1 }, [{ steps: null }], null, 0], [{ id: 1 }, [{ name: "j", steps: [{}] }], [], NaN]]) {
    assert.doesNotMatch(buildView(...a).toString(), /NaN|undefined|null/);
  }
  const bad = '<script>x</script>"><img onerror=1>';
  const out = buildView(run(1, { title: bad, branch: bad, url: "javascript:alert(1)" }), [{ name: bad, steps: [{ name: bad, conclusion: "failure" }] }], [run(2, { title: bad })], 0).toString();
  assert.doesNotMatch(out, /<script|<img|javascript:/);
});

test("createBuild fetches jobs and runs for the build's repo and workflow", async () => {
  const calls = [];
  const f = async (u) => { calls.push(u); return { ok: true, json: async () => (u.includes("/jobs") ? [{ name: "j", steps: [] }] : [run(1)]) }; };
  const c = createBuild({ id: "7", repo: "my app", workflow: "C&I", fetch: f });
  await c.load();
  assert.deepEqual(calls, ["/api/builds/7/jobs", "/api/builds/runs?repo=my%20app&workflow=C%26I"]);
  assert.equal(c.jobs.length, 1);
  assert.equal(c.runs.length, 1);
  const miss = createBuild({ id: "9", repo: "a", workflow: "b", fetch: async () => ({ ok: false, status: 404 }) });
  await miss.load();
  assert.equal(miss.jobs, null);
});
