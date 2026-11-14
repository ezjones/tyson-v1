package runlog

import (
	"os"
	"path/filepath"
	"testing"
)

const sp = "step-loop: "

func TestParse(t *testing.T) {
	tests := []struct {
		name string
		line string
		want Event // Raw is filled from line by the test
	}{
		{"start shared",
			sp + "run 20261113-220227 over canvas in /h/repo, logs in /h/repo/.superpowers/loop/20261113-220227 (touch /h/repo/.superpowers/loop/20261113-220227/STOP to stop after a step)",
			Event{Kind: RunStart, Run: "20261113-220227", Scope: "canvas", Title: "/h/repo", Why: "/h/repo/.superpowers/loop/20261113-220227"}},
		{"start own",
			sp + "run 20261113-220227 over alive, logs in /h/alive/.superpowers/loop/20261113-220227 (touch /h/alive/.superpowers/loop/20261113-220227/STOP to stop after a step)",
			Event{Kind: RunStart, Run: "20261113-220227", Scope: "alive", Why: "/h/alive/.superpowers/loop/20261113-220227"}},
		{"step begin",
			sp + "step 14 on #165 (Canvas: Task 16: perf, e2e, full gate), coordinator sonnet, started 10:49",
			Event{Kind: StepBegin, Step: 14, Item: "#165", Title: "Canvas: Task 16: perf, e2e, full gate", Model: "sonnet", Clock: "10:49"}},
		{"step begin title with parens and commas",
			sp + "step 2 on #7 (Fix (a), then (b)), coordinator opus, started 09:05",
			Event{Kind: StepBegin, Step: 2, Item: "#7", Title: "Fix (a), then (b)", Model: "opus", Clock: "09:05"}},
		{"step end",
			sp + "step 1 ended 22:11, rc=0, cost $0.69: LOOP: CONTINUE",
			Event{Kind: StepEnd, Step: 1, Clock: "22:11", RC: 0, Cost: 0.69, CostKnown: true, Why: "LOOP: CONTINUE"}},
		{"step end full precision cost with resumes",
			sp + "step 3 ended 12:00, rc=0, cost $0.6953985000000003, 2 resumes: LOOP: CONTINUE",
			Event{Kind: StepEnd, Step: 3, Clock: "12:00", RC: 0, Cost: 0.6953985000000003, CostKnown: true, Why: "LOOP: CONTINUE"}},
		{"step end cost unknown",
			sp + "step 4 ended 13:30, rc=1, cost $?: no status line",
			Event{Kind: StepEnd, Step: 4, Clock: "13:30", RC: 1, CostKnown: false, Why: "no status line"}},
		{"step end blocked",
			sp + "step 5 ended 14:01, rc=0, cost $1.5: LOOP: BLOCKED the gate fails, see log",
			Event{Kind: StepEnd, Step: 5, Clock: "14:01", Cost: 1.5, CostKnown: true, Why: "LOOP: BLOCKED the gate fails, see log"}},
		{"resumed clean exit",
			sp + "step 3 resumed (1/2): no LOOP line after a clean exit",
			Event{Kind: Resumed, Step: 3, Why: "no LOOP line after a clean exit"}},
		{"resumed cut off",
			sp + "step 3 resumed (2/2): cut off",
			Event{Kind: Resumed, Step: 3, Why: "cut off"}},
		{"usage wait",
			sp + "usage limit: You've hit your 5-hour limit · resets 2:20pm (America/New_York); waiting until 14:22",
			Event{Kind: UsageWait, Why: "You've hit your 5-hour limit · resets 2:20pm (America/New_York)", Until: "14:22"}},
		{"usage resumed",
			sp + "step 7 goes on after the usage limit (2)",
			Event{Kind: UsageResumed, Step: 7}},
		{"usage resets after hour cap",
			sp + "the usage limit resets after the run's hour cap",
			Event{Kind: UsageStop}},
		{"usage stop",
			sp + "stopping on the usage limit; #165 is left as it is (rerun the loop to go on)",
			Event{Kind: UsageStop, Item: "#165"}},
		{"item waits",
			sp + "#44 waits on you: https://github.com/example/repo/issues/44",
			Event{Kind: ItemWaits, Item: "#44", URL: "https://github.com/example/repo/issues/44"}},
		{"sidelined",
			sp + "#165 sidelined: step 13 cut off: killed.system 1, 1 subagent(s) launched and never finished; see /h/run",
			Event{Kind: Sidelined, Item: "#165", Why: "step 13 cut off: killed.system 1, 1 subagent(s) launched and never finished; see /h/run"}},
		{"idle",
			sp + "nothing workable is left in native-m2; waiting on you: #44 waits on you https://github.com/example/repo/issues/44 (the next issue of native-m2)",
			Event{Kind: Idle, Scope: "native-m2", Why: "#44 waits on you https://github.com/example/repo/issues/44 (the next issue of native-m2)"}},
		{"look again",
			sp + "looking again in 30 min (10:19); answer on the board (board.sh resume) or touch /h/run/STOP",
			Event{Kind: LookAgain, Why: "30", Clock: "10:19", Until: "10:19"}},
		{"dirty worktree",
			sp + "worktree /h/repo/.worktrees/x has uncommitted changes made during this run (commit or stash them); waiting",
			Event{Kind: DirtyTree, Scope: "/h/repo/.worktrees/x"}},
		{"dirty at start",
			sp + "/h/repo was already dirty when the run began; left alone",
			Event{Kind: DirtyTree, Scope: "/h/repo"}},
		{"dirty own engine",
			sp + "/h/mediakit has uncommitted changes from this run; its items wait",
			Event{Kind: DirtyTree, Scope: "/h/mediakit"}},
		{"clean again",
			sp + "/h/mediakit is clean again; its items can run",
			Event{Kind: Other, Scope: "/h/mediakit"}},
		{"dirty betaweb",
			sp + "worktree /h/bw/.worktrees/y has uncommitted changes from this run; not starting step 4 on #12",
			Event{Kind: DirtyTree, Scope: "/h/bw/.worktrees/y", Step: 4, Item: "#12"}},
		{"nightly",
			sp + "the nightly started; waiting",
			Event{Kind: Nightly}},
		{"measuring",
			sp + "a console sitting is running (/mnt/c/src/MEASURING); stopping",
			Event{Kind: Measuring}},
		{"stop file",
			sp + "STOP file found; stopping before step 6",
			Event{Kind: Stop, Step: 6}},
		{"hour cap",
			sp + "8 h cap reached; stopping before step 9",
			Event{Kind: HourCap, Step: 9, Why: "8"}},
		{"step cap",
			sp + "40-step cap reached",
			Event{Kind: StepCap, Why: "40"}},
		{"no progress",
			sp + "3 steps in a row made no progress; stopping (check the machine: the gate, the board)",
			Event{Kind: NoProgress, Why: "3"}},
		{"no progress betaweb",
			sp + "two steps in a row changed neither HEAD nor their issue; stopping",
			Event{Kind: NoProgress}},
		{"bw cut off stopping",
			sp + "step 5 cut off: claude exited 1; stopping (see /h/run)",
			Event{Kind: NoProgress, Step: 5, Why: "claude exited 1"}},
		{"done",
			sp + "nothing in canvas is open; done",
			Event{Kind: Done, Scope: "canvas"}},
		{"board retry",
			sp + "reading the board failed (see the gh error above); trying again in 5 min",
			Event{Kind: BoardRetry, Why: "5"}},
		{"board fail",
			sp + "reading the board failed 3 times; stopping",
			Event{Kind: BoardFail, Why: "3"}},
		{"board fail hyperframes",
			sp + "reading the board failed (see the gh error above); stopping",
			Event{Kind: BoardFail}},
		{"labelling failed",
			sp + "labelling #165 waiting failed; the next pick may take it again",
			Event{Kind: Other, Item: "#165"}},
		{"no status line",
			sp + "step 5 gave no status line (see /h/run/step-5.json)",
			Event{Kind: Other, Step: 5}},
		{"prune",
			sp + "prune: Freed: 2.1 GB",
			Event{Kind: Other}},
		{"prune exited",
			sp + "prune exited 1 (see log); continuing",
			Event{Kind: Other}},
		{"sweep freed",
			"sweep: freed 1.2 GB in /h/repo",
			Event{Kind: Sweep, Why: "freed", Title: "1.2 GB", Scope: "/h/repo"}},
		{"sweep would free",
			"sweep: would free 300 MB in /h/repo",
			Event{Kind: Sweep, Why: "would free", Title: "300 MB", Scope: "/h/repo"}},
		{"sweep skipped",
			"sweep: a build runs in /h/repo; not sweeping",
			Event{Kind: Sweep, Why: "a build runs in /h/repo"}},
		{"triage start",
			sp + "triage of feedback #12 #13, opus, started 10:19",
			Event{Kind: Triage, Model: "opus", Clock: "10:19"}},
		{"triage item",
			sp + "triage: #12 waits on you",
			Event{Kind: Triage, Item: "#12", Why: "waits on you"}},
		{"triage done",
			sp + "triage done 10:25",
			Event{Kind: Triage, Clock: "10:25"}},
		{"triage unfinished",
			sp + "triage did not finish (rc=1; see /h/run/triage-101900.err); its reports wait for the next run",
			Event{Kind: Triage, RC: 1}},
		{"triage wait",
			sp + "#12: WAIT needs a decision; going on with feedback-fixes",
			Event{Kind: Triage, Item: "#12", Why: "WAIT"}},
		{"unmatched prefixed line",
			sp + "something new we have not seen",
			Event{Kind: Other}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, ok := Parse(tt.line)
			if !ok {
				t.Fatalf("ok = false for %q", tt.line)
			}
			want := tt.want
			want.Raw = tt.line
			if got != want {
				t.Errorf("Parse(%q)\n got  %+v\n want %+v", tt.line, got, want)
			}
		})
	}
}

func TestParseNoPrefix(t *testing.T) {
	for _, line := range []string{
		"",
		"nothing in canvas is open; done",
		"step 1 ended 22:11, rc=0, cost $0.69: LOOP: CONTINUE",
		" step-loop: step 1 on #1 (x), coordinator sonnet, started 10:49",
		"sweep freed 1 GB in /x",
		"error: gh failed",
	} {
		if ev, ok := Parse(line); ok {
			t.Errorf("Parse(%q) ok, got %+v", line, ev)
		}
	}
}

func TestParseTrimsLineEnding(t *testing.T) {
	ev, ok := Parse(sp + "nothing in canvas is open; done\r\n")
	if !ok || ev.Kind != Done || ev.Scope != "canvas" {
		t.Errorf("got %+v ok=%v", ev, ok)
	}
}

func TestParseFile(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "run.log")
	body := sp + "step 1 on #1 (A), coordinator sonnet, started 10:00\n" +
		"garbage from a tee\n" +
		sp + "step 1 ended 10:20, rc=0, cost $0.5: LOOP: CONTINUE\n" +
		sp + "nothing in canvas is open; done" // no trailing newline
	if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	evs, err := ParseFile(p)
	if err != nil {
		t.Fatal(err)
	}
	if len(evs) != 3 || evs[0].Kind != StepBegin || evs[1].Kind != StepEnd || evs[2].Kind != Done {
		t.Fatalf("events = %+v", evs)
	}
	if _, err := ParseFile(filepath.Join(dir, "missing.log")); err == nil {
		t.Error("missing file: want error")
	}
}

func TestFinal(t *testing.T) {
	parse := func(lines ...string) []Event {
		var evs []Event
		for _, l := range lines {
			ev, ok := Parse(l)
			if !ok {
				t.Fatalf("no parse: %q", l)
			}
			evs = append(evs, ev)
		}
		return evs
	}
	finals := map[Kind]string{
		Done:       sp + "nothing in canvas is open; done",
		Stop:       sp + "STOP file found; stopping before step 6",
		HourCap:    sp + "8 h cap reached; stopping before step 9",
		StepCap:    sp + "40-step cap reached",
		NoProgress: sp + "3 steps in a row made no progress; stopping (check the machine: x)",
		UsageStop:  sp + "stopping on the usage limit; #1 is left as it is (rerun the loop to go on)",
		Measuring:  sp + "a console sitting is running (/mnt/c/src/MEASURING); stopping",
		BoardFail:  sp + "reading the board failed 3 times; stopping",
	}
	for kind, line := range finals {
		evs := parse(sp+"step 1 on #1 (A), coordinator sonnet, started 10:00", line, sp+"#1 waits on you: https://github.com/o/r/issues/1")
		got, ok := Final(evs)
		if !ok || got.Kind != kind {
			t.Errorf("Final with %v: got %+v ok=%v", kind, got, ok)
		}
	}
	// last one wins
	got, ok := Final(parse(finals[Stop], finals[Done]))
	if !ok || got.Kind != Done {
		t.Errorf("last final: %+v ok=%v", got, ok)
	}
	// none
	if _, ok := Final(parse(sp + "step 1 on #1 (A), coordinator sonnet, started 10:00")); ok {
		t.Error("no final event: want ok=false")
	}
	if _, ok := Final(nil); ok {
		t.Error("nil: want ok=false")
	}
}
