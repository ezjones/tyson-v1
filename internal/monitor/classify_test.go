package monitor

import (
	"strings"
	"testing"
	"time"

	"github.com/ezjones/tyson-loop/internal/engine"
	"github.com/ezjones/tyson-loop/internal/model"
	"github.com/ezjones/tyson-loop/internal/procscan"
	"github.com/ezjones/tyson-loop/internal/runfolder"
	"github.com/ezjones/tyson-loop/internal/runlog"
	"github.com/ezjones/tyson-loop/internal/transcript"
	"github.com/ezjones/tyson-loop/internal/wrap"
)

var t0 = time.Date(2026, 11, 14, 14, 0, 0, 0, time.UTC)

func ev(k runlog.Kind, raw string) runlog.Event {
	e, ok := runlog.Parse(raw)
	if !ok {
		return runlog.Event{Kind: k, Raw: raw}
	}
	return e
}

func sl(s string) string { return "step-loop: " + s }

func steps(rows ...model.Step) []model.Step { return rows }

func liveStep(n int, item string) model.Step {
	return model.Step{N: n, Item: item, What: "t", End: "live"}
}

func okStep(n int, item string) model.Step {
	return model.Step{N: n, Item: item, What: "t", End: "ok"}
}

func base() Input {
	return Input{
		Info:      engine.Info{Family: "shared", Repo: "shimmer", Run: "20261114-100000"},
		HasRunLog: true, Alive: true, Now: t0,
	}
}

func hcBase() Input {
	in := base()
	in.Info.Source = "hc"
	in.Alive = false
	return in
}

type want struct{ state, phase, item, ask, wait string }

func check(t *testing.T, in Input, w want) {
	t.Helper()
	state, phase, item, ask, wait := Classify(in)
	if state != w.state || phase != w.phase || item != w.item || ask != w.ask || wait != w.wait {
		t.Fatalf("got   %q | %q | %q | %q | %q\nwant  %q | %q | %q | %q | %q",
			state, phase, item, ask, wait, w.state, w.phase, w.item, w.ask, w.wait)
	}
}

func TestClassifyQuietDeathIsCrashed(t *testing.T) {
	in := base()
	in.Alive = false
	in.Steps = steps(okStep(1, "shimmer#1"))
	in.Run.Log = []runlog.Event{ev(runlog.StepBegin, sl("step 1 on #1 (t), coordinator opus, started 10:00"))}
	state, phase, _, _, _ := Classify(in)
	if state != "crashed" || phase != "ended with no reason line" {
		t.Fatalf("got %q %q", state, phase)
	}
}

func TestClassifyOrphan(t *testing.T) {
	in := base()
	in.Alive = false
	in.Steps = steps(okStep(2, "shimmer#2"), liveStep(3, "shimmer#3"))
	in.StepProcs = []procscan.Proc{{PID: 50, Argv: []string{"claude", "-p", "--name", "step-loop 20261114-100000 #3"}}}
	state, phase, item, _, _ := Classify(in)
	if state != "crashed" || phase != "engine gone; step 3 still running" || item != "shimmer#3" {
		t.Fatalf("got %q %q %q", state, phase, item)
	}
}

func TestClassifyWaits(t *testing.T) {
	log := func(raws ...string) []runlog.Event {
		var out []runlog.Event
		for _, r := range raws {
			out = append(out, ev(runlog.Other, sl(r)))
		}
		return out
	}
	cases := []struct {
		name string
		mod  func(*Input)
		w    want
	}{
		{"usage", func(in *Input) {
			in.Run.Log = log("step 1 ended 10:20, rc=0, cost $0.50: LOOP: CONTINUE",
				"usage limit: You've hit your 5-hour limit · resets 2:20pm (America/New_York); waiting until 14:22")
		}, want{"waiting", "usage limit · resumes 14:22", "shimmer#1", "", "resumes 14:22"}},
		{"dirty", func(in *Input) {
			in.Run.Log = log("step 1 ended 10:20, rc=0, cost $0.50: LOOP: CONTINUE",
				"worktree wt-a has uncommitted changes from this run; not starting step 2 on #2",
				"looking again in 10 min (10:30)")
		}, want{"waiting", "dirty tree · wt-a", "shimmer#2", "", "looks again 10:30"}},
		{"idle", func(in *Input) {
			in.Run.Log = log("step 1 ended 10:20, rc=0, cost $0.50: LOOP: CONTINUE",
				"nothing workable is left in all; waiting on you: #5",
				"looking again in 10 min (10:30)")
		}, want{"waiting", "idle · nothing workable", "shimmer#1", "", "looks again 10:30"}},
		{"nightly", func(in *Input) {
			in.NightlyLock = true
			in.Run.Log = log("step 1 ended 10:20, rc=0, cost $0.50: LOOP: CONTINUE")
		}, want{"waiting", "nightly lock", "shimmer#1", "", "nightly lock"}},
		{"between", func(in *Input) {
			in.Run.Log = log("step 1 ended 10:20, rc=0, cost $0.50: LOOP: CONTINUE")
		}, want{"waiting", "between steps", "shimmer#1", "", "between steps"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			in := base()
			in.Steps = steps(okStep(1, "shimmer#1"))
			c.mod(&in)
			check(t, in, c.w)
		})
	}
}

func TestClassifyUsageFromJSON(t *testing.T) {
	in := base()
	in.HasRunLog = false
	in.Info.Family = "own"
	in.Steps = steps(okStep(1, "shimmer#1"))
	in.Run.Steps = []runfolder.Step{{N: 1, Results: []runfolder.Result{{
		IsError: true, APIError: "usage_limit_reached",
		Text: "You've hit your 5-hour limit · resets 2:20pm (America/New_York)"}}}}
	check(t, in, want{"waiting", "usage limit · resumes 14:20", "shimmer#1", "", "resumes 14:20"})
}

func TestClassifyNeedsYouLive(t *testing.T) {
	in := base()
	in.Steps = steps(liveStep(4, "shimmer#4"))
	in.Waits = []string{"shimmer#4"}
	check(t, in, want{"needs-you", "waits on you", "shimmer#4", "shimmer#4 waits on you", ""})
}

func TestClassifyNeedsYouExitedOwn(t *testing.T) {
	in := base()
	in.Alive = false
	in.HasRunLog = false
	in.Info.Family = "own"
	in.Steps = steps(okStep(7, "betaweb#7"))
	in.Waits = []string{"betaweb#7"}
	check(t, in, want{"needs-you", "waits on you · loop exited", "betaweb#7", "betaweb#7 waits on you", ""})
}

func TestClassifyWaitsUnknown(t *testing.T) {
	in := base()
	in.Steps = steps(liveStep(4, "shimmer#4"))
	in.Waits = nil
	state, _, item, ask, _ := Classify(in)
	if state != "running" || item != "shimmer#4" || ask != "" {
		t.Fatalf("got %q %q %q", state, item, ask)
	}
}

func TestClassifyRunningPhase(t *testing.T) {
	in := base()
	in.Steps = steps(liveStep(4, "shimmer#4"))
	in.Act = transcript.Activity{Last: t0.Add(-10 * time.Second), Summary: "reading plan"}
	in.ActAt = t0.Add(-10 * time.Second)
	state, phase, _, _, _ := Classify(in)
	if state != "running" || phase != "coordinator · reading plan" {
		t.Fatalf("got %q %q", state, phase)
	}
}

func TestClassifyDone(t *testing.T) {
	in := base()
	in.Alive = false
	in.Run.Log = []runlog.Event{ev(runlog.Done, sl("nothing in all is open; done"))}
	check(t, in, want{"done", "ready to land", "", "", ""})
}

func TestClassifyStopped(t *testing.T) {
	in := base()
	in.Alive = false
	in.Run.Log = []runlog.Event{ev(runlog.Stop, sl("STOP file found; stopping before step 3"))}
	check(t, in, want{"stopped", "STOP file found; stopping before step 3", "", "", ""})
}

func TestClassifyOwnEndedUnknown(t *testing.T) {
	in := base()
	in.Alive = false
	in.HasRunLog = false
	in.Info.Family = "own"
	in.Steps = steps(okStep(1, "betaweb#1"))
	check(t, in, want{"stopped", "ended; reason not recorded (no run.log)", "", "", ""})

	in.Steps = steps(model.Step{N: 2, Item: "betaweb#2", End: "cut"})
	state, phase, _, _, _ := Classify(in)
	if state != "crashed" || phase != "step 2 cut off; engine gone" {
		t.Fatalf("cut: got %q %q", state, phase)
	}
}

func TestClassifyHCHostShutdown(t *testing.T) {
	for _, r := range []string{"host_shutdown", "server_stop", "holder_lost", "stopped_by_restart", "signaled"} {
		in := hcBase()
		in.TermReason = r
		check(t, in, want{"stopped", "ended with hc (" + r + "); start it again with tyson start", "", "", ""})
	}
	in := hcBase()
	in.TermReason = "spawn_pending"
	in.Steps = steps(liveStep(1, "shimmer#1"))
	if state, _, _, _, _ := Classify(in); state != "running" {
		t.Fatalf("spawn_pending: got %q", state)
	}
}

func TestClassifyHCExitedOnWait(t *testing.T) {
	in := hcBase()
	in.Info.Family = "own"
	in.Steps = steps(okStep(9, "betaweb#9"))
	in.Waits = []string{"betaweb#9"}
	in.TermReason = "exited"
	in.Outcome = &wrap.Outcome{ExitCode: 2, Final: sl("BLOCKED: betaweb#9 waits on you")}
	check(t, in, want{"needs-you", "waits on you · loop exited", "betaweb#9", "betaweb#9 waits on you", ""})
}

func TestClassifyHCExit2NoReason(t *testing.T) {
	in := hcBase()
	in.Info.Family = "own"
	in.Steps = steps(okStep(9, "betaweb#9"))
	in.TermReason = "exited"
	in.Outcome = &wrap.Outcome{ExitCode: 2, Final: sl("BLOCKED: the plan is stale")}
	check(t, in, want{"stopped", "BLOCKED: the plan is stale", "", "", ""})
}

func TestClassifyHCKilled(t *testing.T) {
	in := hcBase()
	in.TermReason = "killed"
	in.Outcome = &wrap.Outcome{Signal: 15}
	check(t, in, want{"stopped", "killed (TERM)", "", "", ""})

	in = hcBase()
	in.TermReason = "exited"
	in.Outcome = &wrap.Outcome{ExitCode: 137, Signal: 9}
	check(t, in, want{"stopped", "killed (KILL)", "", "", ""})
}

func TestClassifyHCOwnEngineHasReason(t *testing.T) {
	in := hcBase()
	in.Info.Family = "own"
	in.TermReason = "exited"
	in.Run.Log = []runlog.Event{ev(runlog.Stop, sl("STOP file found; stopping before step 4"))}
	in.Outcome = &wrap.Outcome{ExitCode: 2, Final: sl("STOP file found; stopping before step 4")}
	state, phase, _, _, _ := Classify(in)
	if state != "stopped" || phase != "STOP file found; stopping before step 4" || strings.Contains(phase, "not recorded") {
		t.Fatalf("got %q %q", state, phase)
	}
}

func TestStageReviewer(t *testing.T) {
	in := base()
	in.Steps = steps(liveStep(4, "shimmer#4"))
	in.Act = transcript.Activity{Last: t0.Add(-time.Minute), Summary: "waiting"}
	in.ActAt = t0.Add(-time.Minute)
	in.Agents = []transcript.Agent{
		{ID: "a1", Description: "implement task", Finished: true,
			Activity: transcript.Activity{Last: t0.Add(-30 * time.Second), Summary: "old"}},
		{ID: "a2", Description: "review the diff", Activity: transcript.Activity{Last: t0.Add(-30 * time.Second), Summary: "Read x.go"}},
		{ID: "a3", Description: "stale", Activity: transcript.Activity{Last: t0.Add(-time.Hour), Summary: "stale"}},
	}
	got := Stage(in, "running")
	w := model.Stage{Icon: "reviewer", Who: "reviewer", Doing: "Read x.go", Working: true}
	if got != w {
		t.Fatalf("got %+v want %+v", got, w)
	}
	// Nothing written for 5 minutes and no tool open: not working.
	in.Agents[1].Activity.Last = t0.Add(-5 * time.Minute)
	if got := Stage(in, "running"); got.Who != "reviewer" || got.Working {
		t.Fatalf("idle reviewer: %+v", got)
	}
}

func TestStageGateChild(t *testing.T) {
	in := base()
	in.Steps = steps(liveStep(4, "shimmer#4"))
	in.Act = transcript.Activity{Last: t0.Add(-5 * time.Minute), Summary: "Bash gate"}
	in.ActAt = in.Act.Last
	in.Children = []procscan.Proc{
		{PID: 70, Argv: []string{"sleep", "5"}, Start: t0.Add(-time.Minute)},
		{PID: 71, Argv: []string{"bash", "tools/gate.sh", "--full"}, Start: t0.Add(-30 * time.Second)},
	}
	got := Stage(in, "running")
	w := model.Stage{Icon: "gate", Who: "gate", Doing: "bash tools/gate.sh --full", Working: true}
	if got != w {
		t.Fatalf("got %+v want %+v", got, w)
	}
	in.Children = []procscan.Proc{{PID: 72, Argv: []string{"npx", "playwright", "test"}}}
	if got := Stage(in, "running"); got.Who != "compare" || got.Icon != "compare" {
		t.Fatalf("compare: %+v", got)
	}
	in.Children = []procscan.Proc{{PID: 73, Argv: []string{"cmake", "--build", "out"}}}
	if got := Stage(in, "running"); got.Who != "build" || got.Icon != "gate" {
		t.Fatalf("build: %+v", got)
	}
	long := strings.Repeat("é", 100)
	in.Children = []procscan.Proc{{PID: 74, Argv: []string{"gate.sh", long}}}
	if got := Stage(in, "running"); len([]rune(got.Doing)) != 60 {
		t.Fatalf("doing runes = %d", len([]rune(got.Doing)))
	}
}

func TestStageNotRunning(t *testing.T) {
	in := base()
	in.Run.Log = []runlog.Event{ev(runlog.UsageWait, sl("usage limit: You've hit your 5-hour limit · resets 2:20pm (America/New_York); waiting until 14:22"))}
	in.Steps = steps(okStep(1, "shimmer#1"))
	if got := Stage(in, "waiting"); got.Who != "usage limit" || got.Icon != "hourglass" || got.Working {
		t.Fatalf("usage: %+v", got)
	}
	for state, who := range map[string]string{"needs-you": "you", "done": "ready to land", "stopped": "stopped", "crashed": "crashed"} {
		icon := map[string]string{"you": "you", "ready to land": "land", "stopped": "stop", "crashed": "stop"}[who]
		in := base()
		got := Stage(in, state)
		if got.Who != who || got.Icon != icon || got.Working {
			t.Fatalf("%s: %+v", state, got)
		}
	}
	if got := Stage(base(), "waiting"); got.Who != "idle" || got.Icon != "hourglass" {
		t.Fatalf("idle: %+v", got)
	}
}

func TestAgentRows(t *testing.T) {
	in := base()
	in.Steps = steps(liveStep(4, "shimmer#4"))
	in.StepProcs = []procscan.Proc{{PID: 50, Start: t0.Add(-12 * time.Minute)}}
	in.Act = transcript.Activity{Last: t0.Add(-20 * time.Second), Summary: "dispatching", Tools: 9, Model: "opus"}
	in.ActAt = in.Act.Last
	in.Agents = []transcript.Agent{
		{ID: "a1", Description: "implement task", Model: "sonnet", Finished: true,
			Activity: transcript.Activity{Last: t0.Add(-4 * time.Minute), Summary: "done", Tools: 21}},
		{ID: "a2", Description: "review it", Model: "opus",
			Activity: transcript.Activity{Last: t0.Add(-10 * time.Second), Summary: "Read x.go", Tools: 3}},
	}
	in.Children = []procscan.Proc{{PID: 71, Argv: []string{"bash", "tools/gate.sh"}, Start: t0.Add(-3 * time.Minute)}}
	got := AgentRows(in)
	w := []model.Agent{
		{Who: "coordinator", Model: "opus", State: "working", Doing: "dispatching", Mins: 12, Tools: 9},
		{Who: "implementer", Model: "sonnet", State: "done", Doing: "done", Tools: 21, Under: "coordinator"},
		{Who: "reviewer", Model: "opus", State: "working", Doing: "Read x.go", Tools: 3, Under: "coordinator"},
		{Who: "gate", State: "working", Doing: "bash tools/gate.sh · 1 process", Mins: 3, Kind: "process"},
	}
	if len(got) != len(w) {
		t.Fatalf("got %d rows: %+v", len(got), got)
	}
	for i := range w {
		if got[i] != w[i] {
			t.Errorf("row %d:\n got %+v\nwant %+v", i, got[i], w[i])
		}
	}
}

// stepTree builds a synthetic tree under one step claude (pid 50).
type stepTree struct {
	procs []procscan.Proc
	next  int
}

func newStepTree() *stepTree { return &stepTree{next: 100} }

func (s *stepTree) add(ppid int, start time.Duration, argv ...string) int {
	s.next++
	s.procs = append(s.procs, procscan.Proc{PID: s.next, PPID: ppid, Argv: argv, Start: t0.Add(start)})
	return s.next
}

// gate adds the betaweb e2e gate tree: 36 processes in all.
func (s *stepTree) gate(start time.Duration) {
	zsh := s.add(50, start, "zsh", "-c", "source env && tools/gate.sh --full")
	g := s.add(zsh, start, "bash", "tools/gate.sh", "--full")
	runner := s.add(g, start, "node", "/w/node_modules/.bin/playwright", "test")
	for i := 0; i < 4; i++ {
		w := s.add(runner, start, "node", "/w/node_modules/playwright/lib/workerProcessEntry.js")
		c := s.add(w, start, "/home/u/.cache/ms-playwright/chrome-headless-shell", "--headless")
		for j := 0; j < 6; j++ {
			s.add(c, start, "/home/u/.cache/ms-playwright/chrome-headless-shell", "--type=renderer")
		}
	}
	s.add(runner, start, "node", "wrangler", "dev")
}

func (s *stepTree) input() Input {
	in := base()
	in.Steps = steps(liveStep(4, "shimmer#4"))
	in.StepProcs = []procscan.Proc{{PID: 50, Start: t0.Add(-12 * time.Minute)}}
	in.Children = s.procs
	return in
}

func processRows(in Input) []model.Agent {
	var out []model.Agent
	for _, r := range AgentRows(in) {
		if r.Kind == "process" {
			out = append(out, r)
		}
	}
	return out
}

func TestStepRowsGateGroupsE2E(t *testing.T) {
	s := newStepTree()
	s.gate(-3 * time.Minute)
	rows := processRows(s.input())
	if len(rows) != 1 {
		t.Fatalf("want 1 process row, got %d: %+v", len(rows), rows)
	}
	r := rows[0]
	if r.Who != "gate" || !strings.HasPrefix(r.Doing, "bash tools/gate.sh --full") || !strings.HasSuffix(r.Doing, " · 36 processes") {
		t.Fatalf("row: %+v", r)
	}
	if r.Mins != 3 {
		t.Fatalf("mins = %d", r.Mins)
	}
}

func TestStepRowsSkipMCP(t *testing.T) {
	s := newStepTree()
	n := s.add(50, -time.Minute, "npm", "exec", "@playwright/mcp@latest")
	m := s.add(n, -time.Minute, "node", "/w/node_modules/.bin/playwright-mcp")
	s.add(m, -time.Minute, "/home/u/.cache/ms-playwright/chromium", "--headless")
	in := s.input()
	if rows := processRows(in); len(rows) != 0 {
		t.Fatalf("want no process rows, got %+v", rows)
	}
	if got := Stage(in, "running"); got.Who == "compare" {
		t.Fatalf("phase is compare: %+v", got)
	}
}

func TestStepRowsStandaloneCompare(t *testing.T) {
	s := newStepTree()
	c := s.add(50, -time.Minute, "node", "scripts/compare.mjs")
	s.add(c, -time.Minute, "/home/u/.cache/ms-playwright/chromium", "--headless")
	rows := processRows(s.input())
	if len(rows) != 1 || rows[0].Who != "compare" || !strings.HasSuffix(rows[0].Doing, " · 2 processes") {
		t.Fatalf("rows: %+v", rows)
	}
}

func TestStepRowsTwoStages(t *testing.T) {
	s := newStepTree()
	s.gate(-5 * time.Minute)
	s.add(50, -time.Minute, "cargo", "build", "--release")
	in := s.input()
	rows := processRows(in)
	if len(rows) != 2 {
		t.Fatalf("want 2 rows, got %+v", rows)
	}
	gate, build := rows[0], rows[1]
	if rows[0].Who == "build" {
		gate, build = rows[1], rows[0]
	}
	if gate.Who != "gate" || !strings.HasSuffix(gate.Doing, " · 36 processes") {
		t.Fatalf("gate: %+v", gate)
	}
	if build.Who != "build" || !strings.HasSuffix(build.Doing, " · 1 process") {
		t.Fatalf("build: %+v", build)
	}
	if got := Stage(in, "running"); got.Who != "build" || got.Doing != "cargo build --release" {
		t.Fatalf("phase: %+v", got)
	}
}

func TestPhaseUsesDeepestStageCommand(t *testing.T) {
	s := newStepTree()
	s.gate(-3 * time.Minute)
	got := Stage(s.input(), "running")
	if !strings.HasPrefix(got.Doing, "bash tools/gate.sh --full") || strings.Contains(got.Doing, "zsh") {
		t.Fatalf("Doing = %q", got.Doing)
	}
}
