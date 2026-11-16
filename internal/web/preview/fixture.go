package main

import (
	"time"

	"github.com/ezjones/tyson-loop/internal/builds"
	"github.com/ezjones/tyson-loop/internal/model"
	"github.com/ezjones/tyson-loop/internal/monitor"
)

// fixture is a fixed, synthetic api.Source: six loops, one per state. It
// reads nothing from the machine.
type fixture struct {
	loops []model.Loop
	log   []model.LogEntry
	feed  []model.FeedLine
}

func newFixture() *fixture {
	now := time.Now()
	ms := func(ago time.Duration) int64 { return now.Add(-ago).UnixMilli() }
	steps := []model.Step{
		{N: 1, Item: "#1", What: "scaffold", End: "ok", Mins: 12, Cost: 0.41},
		{N: 2, Item: "#2", What: "api", End: "ok", Mins: 25, Cost: 0.92},
		{N: 3, Item: "#3", What: "web page", End: "live", Mins: 7, Cost: 0.2},
	}
	impl := &model.Stage{Icon: "implementer", Who: "implementer", Doing: "writing tests", Working: true}
	mk := func(repo, scope, state, item, title string, step int, since time.Duration) model.Loop {
		return model.Loop{ID: repo + item, Repo: repo, Scope: scope, State: state, Item: item, Title: title,
			Phase: "build", Step: step, Since: ms(since), Run: "r-" + item[1:], Up: "2h 10m", Cost: 1.53, Steps: steps}
	}
	running := mk("example/alpha", "observe", "running", "#17", "Web page live part", 3, 4*time.Minute)
	running.Stage = impl
	needs := mk("example/beta", "core", "needs-you", "#4", "Pick a name for the module", 2, 20*time.Minute)
	needs.Ask = "Which name do you want: sluice or weir?"
	needs.Stage = &model.Stage{Icon: "implementer", Who: "implementer", Doing: "asking"}
	waiting := mk("example/gamma", "all", "waiting", "#9", "Add retry to the sync", 1, 50*time.Minute)
	waiting.Wait = "rate limit, back in 12m"
	done := mk("example/delta", "docs", "done", "#2", "Write the readme", 3, 3*time.Hour)
	stopped := mk("example/epsilon", "ci", "stopped", "#6", "Speed up the build", 2, 26*time.Hour)
	stopped.Note = "stopped by hand"
	crashed := mk("example/zeta", "core", "crashed", "#11", "Parse the config", 4, 90*time.Minute)
	crashed.Note = "exit 137 after step 4"
	crashed.Restarts = 2

	t := func(s int) time.Time { return now.Add(-time.Duration(s) * time.Second) }
	feed := []model.FeedLine{
		{Time: t(300), Who: "coordinator", Kind: "say", Text: "Starting step 3."},
		{Time: t(240), Who: "implementer", Kind: "read", Text: "internal/web/page.html"},
		{Time: t(180), Who: "implementer", Kind: "edit", Text: "internal/web/page.js"},
		{Time: t(120), Who: "gate", Kind: "run", Text: "go test ./... (cat ‹redacted: .dev.vars›)"},
		{Time: t(60), Who: "reviewer", Kind: "say", Text: "Looks fine; <b>not markup</b>."},
	}
	var log []model.LogEntry
	for i, l := range []model.Loop{running, needs, waiting, done, stopped, crashed} {
		log = append(log,
			model.LogEntry{At: l.Since - 1000, Loop: l.ID, Repo: l.Repo, Scope: l.Scope, Step: l.Step, Marker: "started", Item: l.Item, What: l.Title},
			model.LogEntry{At: l.Since + int64(i), Loop: l.ID, Repo: l.Repo, Scope: l.Scope, Step: l.Step, Who: "implementer", Kind: "say", Text: "working on " + l.Title},
		)
	}
	return &fixture{loops: []model.Loop{running, needs, waiting, done, stopped, crashed}, log: log, feed: feed}
}

func (f *fixture) Snapshot() []model.Loop { return f.loops }

func (f *fixture) Loop(id string, step int) (model.LoopDetail, bool) {
	for _, l := range f.loops {
		if l.ID != id {
			continue
		}
		n := l.Step
		if step > 0 {
			n = step
		}
		return model.LoopDetail{
			Loop: l,
			Issue: model.Issue{Ref: l.Item, Title: l.Title, URL: "https://github.com/" + l.Repo + "/issues/" + l.Item[1:],
				Status: "In progress", Labels: []string{"loop", "preview"},
				Accept: []model.Criterion{{Done: true, Text: "first bullet"}, {Text: "second bullet"}},
				Last:   model.Last{When: "5m ago", Who: "coordinator", Text: "Step under way."}},
			Agents: []model.Agent{
				{Who: "implementer", Model: "sonnet", State: "working", Doing: "writing tests", Mins: 7, Cost: 0.2, Tools: 14},
				{Who: "gate", Model: "go test", State: "queued", Doing: "waiting for implementer", Kind: "process"},
			},
			Feed:  f.feed,
			StepN: n,
		}, true
	}
	return model.LoopDetail{}, false
}

func (f *fixture) Log(lf monitor.LogFilter) []model.LogEntry {
	var out []model.LogEntry
	for _, e := range f.log {
		if (lf.Loop == "" || e.Loop == lf.Loop) && (lf.Repo == "" || e.Repo == lf.Repo) && e.At >= lf.Since {
			out = append(out, e)
		}
	}
	return out
}

// Subscribe never delivers: the fixture does not change.
func (f *fixture) Subscribe() (<-chan monitor.Event, func()) {
	return make(chan monitor.Event), func() {}
}

// fixtureBuilds is a fixed builds snapshot with every runner-switch chip state.
type fixtureBuilds struct{}

func (fixtureBuilds) Snapshot() builds.Snapshot {
	return builds.Snapshot{Runners: []builds.RunnerInfo{
		{Name: "idle", Online: true, Switch: true},
		{Name: "busy", Online: true, Busy: true},
		{Name: "drain", Online: true, Busy: true, Switch: true, Draining: true},
		{Name: "pending", Online: true, Switch: true, Pending: true},
		{Name: "offline", Online: false, Switch: true},
		{Name: "broken", Online: false, Switch: true, Err: "ssh: connect to host: connection timed out"},
	}}
}
func (fixtureBuilds) Subscribe() (<-chan struct{}, func()) { return make(chan struct{}), func() {} }
