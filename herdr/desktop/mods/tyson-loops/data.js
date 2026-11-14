// SAMPLE DATA for the tyson-loops mockup. Nothing here is live: the shapes are what the hub's API would return.
// state: running | needs-you | waiting (not on you: usage limit, dirty tree, nightly lock) | done | stopped

const NOW = Date.now();
const ago = (m) => NOW - m * 60000;

export const LOOPS = [
  {
    id: "mediakit/build-speed", repo: "mediakit", scope: "build-speed", state: "running",
    item: "mediakit#440", title: "T5: Windows cmake shim (core-lib#181)", phase: "gate · Windows MSVC",
    step: 4, since: ago(12), run: "20261114-071502", up: "2h 14m", cost: 4.10, restarts: 0,
    steps: [
      { n: 1, item: "mediakit#438", what: "T3: ccache on Linux", end: "ok", mins: 18, cost: 0.91 },
      { n: 2, item: "mediakit#439", what: "T4: prune build dirs", end: "ok", mins: 26, cost: 1.24 },
      { n: 3, item: "mediakit#440", what: "T5: Windows cmake shim", end: "sidelined", why: "gate failed: cmake shim not found on PATH", mins: 41, cost: 1.12 },
      { n: 4, item: "mediakit#440", what: "T5: Windows cmake shim (retry)", end: "live", mins: 12, cost: 0.83 },
    ],
  },
  {
    id: "mediakit/core-lib#181", repo: "mediakit", host: "core-lib", scope: "core-lib#181", state: "needs-you",
    item: "core-lib#181", title: "Push core-lib main and bump mediakit?", phase: "waits on you · push",
    ask: "Landing: core-lib main is pushed only with its landing. Go?", step: 2, since: ago(47),
    run: "20261114-061210", up: "1h 02m", cost: 2.30, restarts: 0,
    steps: [
      { n: 1, item: "core-lib#181", what: "cmake shim in toolchain/", end: "ok", mins: 33, cost: 1.70 },
      { n: 2, item: "core-lib#181", what: "gate --full on the pin", end: "waits", why: "push needs your go", mins: 21, cost: 0.60 },
    ],
  },
  {
    id: "betaweb/design-system", repo: "betaweb", scope: "design-system", state: "running",
    item: "betaweb#714", title: "Landing compare: batch 6 fixes", phase: "screenshot compare",
    step: 7, since: ago(38), run: "20261113-222252", up: "9h 41m", cost: 11.80, restarts: 1,
    steps: [
      { n: 5, item: "betaweb#712", what: "Batch 5: spacing tokens", end: "ok", mins: 52, cost: 2.10 },
      { n: 6, item: "betaweb#713", what: "Batch 5: card radii", end: "ok", mins: 44, cost: 1.95 },
      { n: 7, item: "betaweb#714", what: "Batch 6: nav contrast", end: "live", mins: 38, cost: 1.40 },
    ],
  },
  {
    id: "rcache/m3-kit", repo: "rcache", scope: "m3-kit", state: "needs-you",
    item: "rcache#4", title: "Task 4: owner check of the kit", phase: "waits on you · look at the shots",
    ask: "Owner check: do the kit screenshots look right?", step: 3, since: ago(186),
    run: "20261113-110640", up: "20h 12m", cost: 6.20, restarts: 0,
    steps: [
      { n: 1, item: "rcache#2", what: "Task 2: kit tokens", end: "ok", mins: 61, cost: 2.80 },
      { n: 2, item: "rcache#3", what: "Task 3: kit components", end: "ok", mins: 74, cost: 3.10 },
      { n: 3, item: "rcache#4", what: "Task 4: owner check", end: "waits", why: "owner check: board.sh wait", mins: 4, cost: 0.30 },
    ],
  },
  {
    id: "shimmer/canvas", repo: "shimmer", scope: "canvas", state: "running", found: "scan",
    item: "shimmer#29", title: "Phase 2 Task 3: canvas zoom", phase: "implementer · tests first",
    step: 3, since: ago(9), run: "20261113-220227", up: "10h 01m", cost: 7.45, restarts: 0,
    steps: [
      { n: 1, item: "shimmer#27", what: "Phase 2 Task 1: canvas model", end: "ok", mins: 48, cost: 2.20 },
      { n: 2, item: "shimmer#28", what: "Phase 2 Task 2: pan", end: "ok", mins: 35, cost: 1.60 },
      { n: 3, item: "shimmer#29", what: "Phase 2 Task 3: zoom", end: "live", mins: 9, cost: 0.40 },
    ],
  },
  {
    id: "pulsecheck/ingest", repo: "pulsecheck", scope: "ingest", state: "running",
    item: "pulsecheck#18", title: "Task 6: feed parser fuzz target", phase: "coordinator · reading diff",
    step: 1, since: ago(4), run: "20261114-084410", up: "6m", cost: 0.20, restarts: 2,
    note: "restarted 2× today: engine exited 1 with no reason line (board read)",
    steps: [{ n: 1, item: "pulsecheck#18", what: "Task 6: fuzz target", end: "live", mins: 4, cost: 0.20 }],
  },
  {
    id: "noteapp/ready", repo: "noteapp", scope: "ready", state: "waiting",
    item: "noteapp#121", title: "Spellcheck: suggestion popup", phase: "idle · uncommitted changes in main checkout",
    wait: "rechecks in 8m", step: 5, since: ago(22), run: "20261114-030112", up: "5h 32m", cost: 5.10, restarts: 0,
    steps: [
      { n: 4, item: "noteapp#120", what: "Spellcheck: dictionary load", end: "ok", mins: 39, cost: 1.80 },
      { n: 5, item: "noteapp#121", what: "Spellcheck: popup", end: "waiting", why: "main checkout has uncommitted changes", mins: 0, cost: 0 },
    ],
  },
  {
    id: "hyperframes/all", repo: "hyperframes", scope: "all", state: "waiting",
    item: "hyperframes#52", title: "Captions: word timing export", phase: "usage limit · resumes 01:24 (staggered +4m)",
    wait: "resumes in 1h 10m", step: 2, since: ago(31), run: "20261114-055901", up: "2h 50m", cost: 3.30, restarts: 0,
    steps: [
      { n: 1, item: "hyperframes#51", what: "Captions: SRT import", end: "ok", mins: 57, cost: 2.60 },
      { n: 2, item: "hyperframes#52", what: "Captions: word timing", end: "waiting", why: "5-hour usage limit", mins: 22, cost: 0.70 },
    ],
  },
  {
    id: "docreader/m1-reader", repo: "docreader", scope: "m1-reader", state: "stopped",
    item: "docreader#12", title: "Task 3: page turn gestures", phase: "stopped by you (STOP file) after step 2",
    step: 2, since: ago(1500), run: "20261113-090211", up: "3h 05m", cost: 3.90, restarts: 0,
    steps: [
      { n: 1, item: "docreader#11", what: "Task 2: reader layout", end: "ok", mins: 52, cost: 2.10 },
      { n: 2, item: "docreader#12", what: "Task 3: page turn gestures", end: "ok", mins: 46, cost: 1.80 },
    ],
  },
  {
    id: "stashbox/m2-sync", repo: "stashbox", scope: "m2-sync", state: "done",
    item: "stashbox#40", title: "Plan done · branch loop/m2-sync ready to land", phase: "done · 9 tasks",
    step: 9, since: ago(140), run: "20261114-002004", up: "6h 18m", cost: 14.90, restarts: 0,
    steps: [
      { n: 8, item: "stashbox#39", what: "Task 8: conflict UI", end: "ok", mins: 44, cost: 2.00 },
      { n: 9, item: "stashbox#40", what: "Task 9: whole-branch review", end: "ok", mins: 31, cost: 2.40 },
    ],
  },
];

// What one step's transcript looks like through loop-watch. Same colours: tools by name, red/green verdicts.
const FEEDS = {
  "mediakit/build-speed": [
    ["07:58:03", "coordinator", "say", "Picking mediakit#440 again: step 3 sidelined it on the gate (cmake shim not on PATH)."],
    ["07:58:10", "coordinator", "Read", "the issue and the plan's T5 section"],
    ["07:58:41", "coordinator", "Agent", "implementer: put the shim dir first on PATH in build.sh win"],
    ["07:59:02", "implementer", "Read", "tools/build.sh"],
    ["07:59:30", "implementer", "Edit", "tools/build.sh: export the shim dir before cmake"],
    ["08:01:12", "implementer", "Bash", "tools/build-test.sh win-shim (fails with the fix reverted)"],
    ["08:01:55", "implementer", "say", "Test fails without the fix, passes with it."],
    ["08:02:20", "coordinator", "Bash", "git diff loop/build-speed~1 (reading the whole diff)"],
    ["08:03:04", "coordinator", "Bash", "tools/gate.sh (quick)"],
    ["08:09:40", "coordinator", "Bash", "build.sh win build … MSVC 19.44"],
  ],
  "rcache/m3-kit": [
    ["04:51:10", "coordinator", "Read", "plan: The kit-first rules"],
    ["04:52:02", "coordinator", "Bash", "tools/windows.sh shots kit"],
    ["04:54:40", "coordinator", "say", "Shots saved for the owner check. This task is the owner's to judge."],
    ["04:55:01", "coordinator", "Bash", "tools/board.sh wait rcache#4 \"owner check: look at the kit shots\""],
    ["04:55:03", "coordinator", "say", "LOOP: BLOCKED owner check is the owner's"],
  ],
  "mediakit/core-lib#181": [
    ["07:20:11", "coordinator", "Bash", "tools/gate.sh --full"],
    ["07:39:52", "coordinator", "say", "Gate passed: GATE OK"],
    ["07:40:05", "coordinator", "say", "Landing needs a push of core-lib main; that is the user's call."],
    ["07:40:09", "coordinator", "Bash", "tools/board.sh wait core-lib#181 \"push core-lib main + bump?\""],
    ["07:40:10", "coordinator", "say", "LOOP: BLOCKED push needs your go"],
  ],
};

const GENERIC = (l) => [
  ["--:--:--", "coordinator", "say", `Picking ${l.item}: ${l.title}`],
  ["--:--:--", "coordinator", "Read", "the issue and its plan section"],
  ["--:--:--", "coordinator", "Agent", "implementer: test first, then the change"],
  ["--:--:--", "implementer", "Bash", "tests: new test fails before the change"],
  ["--:--:--", "implementer", "Edit", "the change"],
  ["--:--:--", "coordinator", "Bash", "tools/gate.sh"],
];

// The issue a loop works on, as the hub would summarise it from GitHub (title, board status, labels, the body's
// acceptance bullets, the last comment). The full text stays on GitHub: the card links to it.
const ISSUES = {
  "mediakit#440": {
    status: "In progress", labels: ["build-speed", "task"], plan: "build-speed plan · Task 5",
    accept: [[true, "build.sh win finds the cmake shim with no PATH set up by hand"], [true, "a test that fails with the fix reverted"], [false, "tools/gate.sh prints GATE OK (QUICK)"], [false, "core-lib#181 bumped in the same change"]],
    last: ["2h ago", "loop", "step 3: gate failed: cmake shim not found on PATH; sidelined, retrying"],
  },
  "core-lib#181": {
    status: "Waiting on you", labels: ["toolchain", "waiting-on-you"], plan: "build-speed plan · Task 5 (shared)",
    accept: [[true, "toolchain/tools/cmake-shim works from WSL and from a service"], [true, "gate --full: GATE OK"], [false, "pushed to core-lib main, mediakit bumped the same day"]],
    last: ["47m ago", "loop", "push of core-lib main needs your go (landing rule)"],
  },
  "rcache#4": {
    status: "Waiting on you", labels: ["m3-kit", "waiting-on-you"], plan: "m3 kit-first plan · Task 4",
    accept: [[true, "Windows shots of every kit component"], [false, "owner says the kit looks right"]],
    last: ["3h ago", "loop", "shots are in .superpowers/loop/…/shots; owner check is yours"],
  },
};

export function issueFor(loop) {
  const [repo, n] = loop.item.split("#");
  const base = ISSUES[loop.item] ?? {
    status: loop.state === "done" ? "Done" : "In progress", labels: [loop.scope, "task"], plan: `${loop.scope} plan`,
    accept: [[true, "tests written first and shown failing"], [false, "the change, with the gate green"]],
    last: [null, null, null],
  };
  return { ...base, ref: loop.item, title: loop.title, url: `https://github.com/acme/${repo}/issues/${n}` };
}

// Who works inside a step. The real data comes from the step's transcript and its subagents/agent-*.jsonl files.
// state: working | done | waiting | failed | queued
const INSIDE = {
  "mediakit/build-speed": [
    { who: "coordinator", model: "opus", state: "working", doing: "running tools/gate.sh (quick)", mins: 12, cost: 0.41, tools: 9 },
    { who: "implementer", model: "sonnet", state: "done", doing: "PATH fix in build.sh + test that fails reverted", mins: 4, cost: 0.30, tools: 6, under: "coordinator" },
    { who: "gate", model: "", state: "working", doing: "build.sh win build · MSVC (Windows)", mins: 6, cost: 0, tools: 0, under: "coordinator", kind: "process" },
    { who: "reviewer", model: "opus", state: "queued", doing: "only at the plan's last task (high-risk branch)", mins: 0, cost: 0, tools: 0, under: "coordinator" },
  ],
  "betaweb/design-system": [
    { who: "coordinator", model: "opus", state: "working", doing: "waiting on the compare it started", mins: 38, cost: 0.60, tools: 14 },
    { who: "implementer", model: "sonnet", state: "done", doing: "nav contrast tokens", mins: 21, cost: 0.70, tools: 18, under: "coordinator" },
    { who: "compare", model: "", state: "working", doing: "screenshot compare --grep @batch6 (port 8888)", mins: 11, cost: 0, tools: 0, under: "coordinator", kind: "process" },
  ],
  "shimmer/canvas": [
    { who: "coordinator", model: "opus", state: "waiting", doing: "waiting on its implementer", mins: 9, cost: 0.15, tools: 4 },
    { who: "implementer", model: "sonnet", state: "working", doing: "writing zoom tests first", mins: 7, cost: 0.25, tools: 11, under: "coordinator" },
  ],
  "pulsecheck/ingest": [
    { who: "coordinator", model: "opus", state: "working", doing: "reading the implementer's diff", mins: 4, cost: 0.12, tools: 5 },
    { who: "implementer", model: "sonnet", state: "done", doing: "fuzz target for the feed parser", mins: 3, cost: 0.08, tools: 7, under: "coordinator" },
  ],
  "rcache/m3-kit": [
    { who: "coordinator", model: "opus", state: "done", doing: "took the Windows shots, put the owner check on you", mins: 4, cost: 0.30, tools: 5 },
  ],
  "mediakit/core-lib#181": [
    { who: "coordinator", model: "opus", state: "done", doing: "gate --full passed; push is yours", mins: 21, cost: 0.40, tools: 6 },
    { who: "reviewer", model: "opus", state: "done", doing: "whole-branch review: APPROVED (2 minors ledgered)", mins: 9, cost: 0.20, tools: 12, under: "coordinator" },
  ],
};

export function agentsFor(loop, step) {
  const live = step.end === "live" || step.end === "waits";
  if (live && INSIDE[loop.id]) return INSIDE[loop.id];
  if (step.end === "waiting") return [{ who: "coordinator", model: "opus", state: "queued", doing: step.why, mins: 0, cost: 0, tools: 0 }];
  const failed = step.end === "sidelined";
  return [
    { who: "coordinator", model: "opus", state: failed ? "failed" : "done", doing: failed ? step.why : "gate passed · LOOP: CONTINUE", mins: step.mins, cost: step.cost * 0.4, tools: 8 },
    { who: "implementer", model: "sonnet", state: "done", doing: step.what, mins: Math.round(step.mins * 0.6), cost: step.cost * 0.6, tools: 15, under: "coordinator" },
  ];
}

export function feedFor(loop, step) {
  const lines = step.end === "live" || step.end === "waits" ? FEEDS[loop.id] ?? GENERIC(loop) : GENERIC({ ...loop, item: step.item, title: step.what });
  const done = step.end === "ok" ? [["--:--:--", "coordinator", "say", "Gate passed · LOOP: CONTINUE"]]
    : step.end === "sidelined" ? [["--:--:--", "coordinator", "say", `Gate FAILED: ${step.why}`]] : [];
  return [...lines, ...done];
}


// What each issue delivers, in one line: the hub would take it from the issue body's first sentence.
const DESC = {
  "mediakit#438": "Linux builds reuse compiled objects through ccache, so a rebuild after a small change takes seconds.",
  "mediakit#439": "Stale build folders of merged worktrees are removed, freeing disk.",
  "mediakit#440": "build.sh win finds core-lib's cmake shim without PATH set up by hand.",
  "core-lib#181": "A cmake shim in the toolchain, so Windows builds start from WSL and from services.",
  "betaweb#712": "Landing compare batch 5: spacing follows the design tokens.",
  "betaweb#713": "Landing compare batch 5: cards use the system's corner radii.",
  "betaweb#714": "Landing compare batch 6: nav text meets contrast on every theme.",
  "rcache#2": "The kit's colour, type and spacing tokens.",
  "rcache#3": "Kit components built from the tokens, not wired to the app.",
  "rcache#4": "The owner looks at the kit's Windows shots and says go or what to change.",
  "shimmer#27": "Canvas model: items, positions and selection.",
  "shimmer#28": "Pan the canvas by dragging or with the trackpad.",
  "shimmer#29": "Zoom around the pointer, within limits.",
  "pulsecheck#18": "A fuzz target for the feed parser, since it reads external bytes.",
  "noteapp#120": "The spellcheck dictionary loads in the background on first use.",
  "noteapp#121": "A popup of suggestions under a misspelled word.",
  "hyperframes#51": "Import SRT caption files.",
  "hyperframes#52": "Export per-word caption timing.",
  "docreader#11": "The reader's page layout: margins, columns and type.",
  "docreader#12": "Swipe and tap to turn pages.",
  "stashbox#39": "A screen to resolve sync conflicts.",
  "stashbox#40": "The whole-branch review before m2-sync lands.",
};
export const issueDesc = (item) => DESC[item] ?? "";
export const issueUrl = (item) => { const [repo, n] = item.split("#"); return `https://github.com/acme/${repo}/issues/${n}`; };

// The Log view: every line of every loop's steps, with a time. The real lines come from the step transcripts
// (the same ones loop-watch reads); here each step's lines are spread over the minutes it took.
export function buildLog() {
  const out = [];
  for (const l of LOOPS) {
    const total = l.steps.reduce((m, s) => m + Math.max(s.mins, 1), 0);
    let at = NOW - total * 60000 - (l.state === "running" ? 0 : NOW - l.since);
    for (const s of l.steps) {
      const span = Math.max(s.mins, 1) * 60000;
      out.push({ at, loop: l.id, repo: l.repo, scope: l.scope, step: s.n, marker: "started", item: s.item, what: s.what, desc: issueDesc(s.item) });
      const lines = feedFor(l, s);
      lines.forEach(([, who, kind, text], i) => out.push({ at: at + Math.round(((i + 1) / (lines.length + 1)) * span), loop: l.id, repo: l.repo, scope: l.scope, step: s.n, who, kind, text }));
      at += span;
      if (s.end !== "live") out.push({ at, loop: l.id, repo: l.repo, scope: l.scope, step: s.n, marker: s.end, item: s.item, what: s.what, desc: issueDesc(s.item), why: s.why, mins: s.mins, cost: s.cost });
    }
  }
  return out.sort((a, b) => a.at - b.at);
}
