package monitor

import (
	"testing"

	"github.com/ezjones/tyson-loop/internal/model"
	"github.com/ezjones/tyson-loop/internal/runfolder"
	"github.com/ezjones/tyson-loop/internal/runlog"
)

func noFind(string) (string, bool) { return "", false }

func begin(n int, item, title, clock string) runlog.Event {
	return runlog.Event{Kind: runlog.StepBegin, Step: n, Item: item, Title: title, Clock: clock}
}

func end(n int, clock string, cost float64, loop string) runlog.Event {
	return runlog.Event{Kind: runlog.StepEnd, Step: n, Clock: clock, Cost: cost, CostKnown: true, Why: loop}
}

func TestStepsJoin(t *testing.T) {
	run := runfolder.Run{ID: "20261114-100000", HasRunLog: true,
		Log: []runlog.Event{
			begin(1, "#1", "Task one", "10:00"), end(1, "10:20", 0.5, "LOOP: CONTINUE"),
			begin(2, "#2", "Task two", "10:20"), end(2, "10:50", 1.25, "LOOP: CONTINUE"),
			{Kind: runlog.Sidelined, Item: "#2", Why: "gate failed"},
			begin(3, "#3", "Task three", "10:50"),
		},
		Steps: []runfolder.Step{{N: 3, Pending: true, Results: []runfolder.Result{{Empty: true}}}},
	}
	got := Steps(run, "shimmer", map[int]bool{3: true}, noFind)
	if len(got) != 3 {
		t.Fatalf("got %d steps: %+v", len(got), got)
	}
	w := []model.Step{
		{N: 1, Item: "shimmer#1", What: "Task one", End: "ok", Mins: 20, Cost: 0.5},
		{N: 2, Item: "shimmer#2", What: "Task two", End: "sidelined", Why: "gate failed", Mins: 30, Cost: 1.25},
		{N: 3, Item: "shimmer#3", What: "Task three", End: "live"},
	}
	for i := range w {
		if got[i] != w[i] {
			t.Errorf("step %d: got %+v want %+v", i+1, got[i], w[i])
		}
	}
}

func TestStepsBlockedAndWaits(t *testing.T) {
	run := runfolder.Run{HasRunLog: true, Log: []runlog.Event{
		begin(1, "#1", "A", "23:50"), end(1, "00:10", 0.1, "LOOP: BLOCKED needs a decision"),
		begin(2, "#2", "B", "00:10"), end(2, "00:20", 0.2, "LOOP: CONTINUE"),
		{Kind: runlog.ItemWaits, Item: "#2"},
	}}
	got := Steps(run, "shimmer", nil, noFind)
	if got[0].End != "blocked" || got[0].Why != "needs a decision" || got[0].Mins != 20 {
		t.Errorf("blocked: %+v", got[0])
	}
	if got[1].End != "waits" {
		t.Errorf("waits: %+v", got[1])
	}
}

func TestStepsKilledIsCut(t *testing.T) {
	run := runfolder.Run{HasRunLog: true,
		Log:   []runlog.Event{begin(4, "#9", "T", "09:00")},
		Steps: []runfolder.Step{{N: 4, Pending: true, Results: []runfolder.Result{{Empty: true}}}}}
	got := Steps(run, "shimmer", map[int]bool{}, noFind)
	if len(got) != 1 || got[0].End != "cut" {
		t.Fatalf("got %+v", got)
	}
	got = Steps(run, "shimmer", nil, noFind)
	if got[0].End != "cut" {
		t.Fatalf("nil liveN: %+v", got)
	}
}

func TestStepsNoRunLog(t *testing.T) {
	run := runfolder.Run{ID: "20261114-100000", Steps: []runfolder.Step{
		{N: 1, Results: []runfolder.Result{{Cost: 0.7, DurationMS: 600000, LoopLine: "LOOP: CONTINUE"}}},
		{N: 2, Pending: true, Results: []runfolder.Result{{Empty: true}}},
	}}
	var prefixes []string
	find := func(p string) (string, bool) {
		prefixes = append(prefixes, p)
		switch p {
		case "step-loop 20261114-100000 #1 ":
			return "step-loop 20261114-100000 #1 #165", true
		case "step-loop 20261114-100000 #2 ":
			return "step-loop 20261114-100000 #2 mediakit#444", true
		}
		return "", false
	}
	got := Steps(run, "mediakit", map[int]bool{2: true}, find)
	if len(got) != 2 {
		t.Fatalf("got %+v (%v)", got, prefixes)
	}
	if got[0].Item != "mediakit#165" || got[0].End != "ok" || got[0].Cost != 0.7 || got[0].Mins != 10 {
		t.Errorf("step 1: %+v", got[0])
	}
	if got[1].Item != "mediakit#444" || got[1].End != "live" {
		t.Errorf("step 2: %+v", got[1])
	}
}

func TestItemNormalised(t *testing.T) {
	cases := map[string]string{
		"#165":      "shimmer#165",
		"shimmer#165": "shimmer#165",
		"alive#22":  "alive#22",
		" #7 ":      "shimmer#7",
		"":          "",
		"no-number": "no-number",
	}
	for in, w := range cases {
		if g := NormalizeItem(in, "shimmer"); g != w {
			t.Errorf("%q: got %q want %q", in, g, w)
		}
	}
}
