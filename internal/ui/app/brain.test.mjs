import test from "node:test";
import assert from "node:assert/strict";
import { chartModel, dayKeys, brainView } from "./pages/brain.js";

const NOW = new Date(2026, 10, 17, 12, 0, 0).getTime(); // local 2026-11-17
const text = (t) => t.toString().replace(/<[^>]*>/g, " ");

const brain = () => ({
  commits: { days: 30, repos: [
    { repo: "acme/app", days: [{ day: "2026-11-17", n: 3 }, { day: "2026-11-16", n: 1 }] },
    { repo: "acme/lib", days: [{ day: "2026-11-17", n: 1 }] },
  ] },
  spend: { days: 7, repos: [
    { repo: "acme/app", days: [{ day: "2026-11-17", cost: 1.5 }, { day: "2026-11-15", cost: 0.5 }] },
    { repo: "acme/lib", days: [{ day: "2026-11-17", cost: 0.5 }] },
  ] },
});
const empty = () => ({ commits: { days: 30, repos: [] }, spend: { days: 7, repos: [] } });

test("dayKeys: n consecutive local days ending today", () => {
  const k = dayKeys(NOW, 7);
  assert.equal(k.length, 7);
  assert.equal(k[0], "2026-11-11");
  assert.equal(k[6], "2026-11-17");
  assert.equal(dayKeys(NOW, 30)[0], "2026-10-19");
});

test("chartModel stacks by repo, totals per day, heights relative to the tallest day", () => {
  const m = chartModel(brain().spend.repos, 7, NOW, "cost");
  assert.equal(m.days.length, 7);
  const last = m.days[6];
  assert.equal(last.total, 2);
  assert.deepEqual(last.segs.map((s) => [s.repo, s.v]), [["acme/app", 1.5], ["acme/lib", 0.5]]);
  assert.equal(last.h, 1);
  assert.equal(m.days[4].total, 0.5);
  assert.equal(m.days[4].h, 0.25);
  assert.equal(m.days[0].total, 0);
  assert.equal(m.max, 2);
  assert.equal(m.total, 2.5);
  assert.equal(m.empty, false);
  // segment heights add up to the day's bar height
  assert.ok(Math.abs(last.segs.reduce((a, s) => a + s.h, 0) - last.h) < 1e-9);
});

test("chartModel ignores days outside the window, junk rows and zero values", () => {
  const m = chartModel([{ repo: "r", days: [{ day: "2020-01-01", n: 9 }, null, { day: "2026-11-17", n: 0 }, { day: "2026-11-17", n: "x" }] }, null], 7, NOW, "n");
  assert.equal(m.empty, true);
  assert.equal(m.total, 0);
  assert.deepEqual(chartModel(undefined, 7, NOW, "n").days.every((d) => d.h === 0), true);
});

test("Spend is the default tab and says last 7 days", () => {
  const out = brainView({ brain: brain() }, NOW, {}).toString();
  assert.match(text(out), /last 7 days/);
  assert.doesNotMatch(text(out), /last 30 days/);
  assert.match(out, /acme\/app/);
  assert.match(out, /data-tab="spend"/);
});

test("Commits says last 30 days", () => {
  const out = brainView({ brain: brain() }, NOW, { tab: "commits" });
  assert.match(text(out), /last 30 days/);
  assert.doesNotMatch(text(out), /last 7 days/);
});

test("empty data gives an empty state, not a chart", () => {
  const s = text(brainView({ brain: empty() }, NOW, { tab: "spend" }));
  assert.match(s, /No spend recorded in the last 7 days/);
  assert.doesNotMatch(brainView({ brain: empty() }, NOW, { tab: "spend" }).toString(), /<svg/);
  assert.match(text(brainView({ brain: empty() }, NOW, { tab: "commits" })), /No commits in the last 30 days/);
  assert.match(text(brainView({ brain: null }, NOW, {})), /No spend recorded in the last 7 days/);
});

test("Problems is an empty state that comes with Measuring (#51), plus one quiet line", () => {
  const out = text(brainView({ brain: brain() }, NOW, { tab: "problems" }));
  assert.match(out, /comes with Measuring \(#51\)/);
  assert.equal((out.match(/Measuring will/g) || []).length, 1);
});

test("three buttons: Spend, Commits, Problems", () => {
  const out = brainView({ brain: brain() }, NOW, {}).toString();
  assert.equal((out.match(/<button [^>]*data-tab="/g) || []).length, 3);
  for (const t of ["Spend", "Commits", "Problems"]) assert.match(out, new RegExp(">\\s*" + t + "\\s*<"));
});

test("repo names are escaped", () => {
  const b = brain();
  b.spend.repos[0].repo = "<img src=x onerror=1>";
  const out = brainView({ brain: b }, NOW, {}).toString();
  assert.doesNotMatch(out, /<img src=x/);
  assert.match(out, /&lt;img/);
});

test("Brain reads its windows from spend.days and commits.days", () => {
  const b = { spend: { days: 14, repos: [] }, commits: { days: 10, repos: [] } };
  assert.match(text(brainView({ brain: b }, NOW, {})), /last 14 days/);
  assert.match(text(brainView({ brain: b }, NOW, { tab: "commits" })), /last 10 days/);
  assert.match(text(brainView({ brain: {} }, NOW, {})), /last 7 days/, "fallback when absent");
});

test("Spend caption names its scope; Commits does not", () => {
  const sp = text(brainView({ brain: brain() }, NOW, {}));
  assert.match(sp, /repos with loops in the current run window/);
  assert.doesNotMatch(text(brainView({ brain: brain() }, NOW, { tab: "commits" })), /current run window/);
});
