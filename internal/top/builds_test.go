package top

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/ezjones/tyson-loop/internal/builds"
	"github.com/ezjones/tyson-loop/internal/cli"
)

var buildsNow = time.UnixMilli(1_000_000_000)

func ms(d time.Duration) int64 { return buildsNow.Add(-d).UnixMilli() }

func snap() builds.Snapshot {
	return builds.Snapshot{
		Active: []builds.Run{{ID: 1, Repo: "betaweb", Workflow: "CI", Branch: "main", Title: "fix the header",
			State: builds.StateRunning, Runner: "runner2", URL: "https://github.com/o/betaweb/actions/runs/1",
			Created: ms(3 * time.Minute), Started: ms(2 * time.Minute)}},
		History: []builds.Run{{ID: 2, Repo: "shimmer", Workflow: "Deploy", Branch: "dev", Title: "bump deps",
			State: builds.StateFailed, Runner: "fw", URL: "https://github.com/o/shimmer/actions/runs/2",
			Started: ms(3 * time.Hour), Updated: ms(3*time.Hour - 90*time.Second)}},
		Runners: []builds.RunnerInfo{{Name: "fw", Online: true}, {Name: "runner2", Online: true, Busy: true}},
	}
}

func buildsModel(t *testing.T, w, h int) Model {
	t.Helper()
	m := New(cli.Client{Sock: "/nonexistent", Now: func() time.Time { return buildsNow }}, Options{})
	m, _ = step(t, m, tea.WindowSizeMsg{Width: w, Height: h})
	m, _ = step(t, m, loopsMsg{lp("a", "running"), lp("b", "waiting")})
	return m
}

func TestBuildsPanelAtTheBottom(t *testing.T) {
	m := buildsModel(t, 100, 20)
	if s := strings.Join(plain(m), "\n"); strings.Contains(s, "Builds") {
		t.Fatalf("panel without builds:\n%s", s)
	}
	m, _ = step(t, m, buildsMsg(snap()))
	lines := plain(m)
	if len(lines) != 20 {
		t.Fatalf("%d lines, want 20", len(lines))
	}
	top := 20 - 3
	if !strings.Contains(lines[top], "Builds") || !strings.Contains(lines[top], "fw idle") || !strings.Contains(lines[top], "runner2") ||
		!strings.Contains(lines[top], "busy") {
		t.Fatalf("title line %q", lines[top])
	}
	run := lines[top+1]
	for _, want := range []string{"betaweb", "CI", "main", "fix the header", "runner2", "2m"} {
		if !strings.Contains(run, want) {
			t.Fatalf("running row %q lacks %q", run, want)
		}
	}
	done := lines[top+2]
	for _, want := range []string{"✗", "shimmer", "Deploy", "dev", "bump deps", "fw", "1m · 2h ago"} {
		if !strings.Contains(done, want) {
			t.Fatalf("history row %q lacks %q", done, want)
		}
	}
	if !strings.Contains(strings.Join(lines[:top], "\n"), "r-a") || !strings.Contains(strings.Join(lines[:top], "\n"), "r-b") {
		t.Fatalf("loops gone:\n%s", strings.Join(lines, "\n"))
	}
	if !m.wantAnim() {
		t.Fatal("a running build does not animate")
	}
}

func TestBuildsPanelTakesRoomFromTheLoops(t *testing.T) {
	m := buildsModel(t, 100, 20)
	before := m.capacity(50)
	s := snap()
	for i := range 20 {
		s.History = append(s.History, builds.Run{ID: int64(10 + i), Repo: "x", State: builds.StateOK})
	}
	m, _ = step(t, m, buildsMsg(s))
	// 17 rows under the header: the panel gets 40 % (6), the loops the rest.
	if bh := m.buildsHeight(); bh != 6 {
		t.Fatalf("panel height %d, want 6", bh)
	}
	if after := m.capacity(50); after != (17-6)/2 || after >= before {
		t.Fatalf("capacity %d -> %d", before, after)
	}
	if lines := plain(m); len(lines) != 20 || !strings.Contains(lines[14], "Builds") {
		t.Fatalf("layout:\n%s", strings.Join(lines, "\n"))
	}
}

func TestBuildsPanelHiddenWhenNoRoom(t *testing.T) {
	m := buildsModel(t, 100, 6)
	m, _ = step(t, m, buildsMsg(snap()))
	if bh := m.buildsHeight(); bh != 0 {
		t.Fatalf("panel height %d on a 6-row screen", bh)
	}
}

func TestBuildsErrAndEmpty(t *testing.T) {
	m := buildsModel(t, 100, 20)
	m, _ = step(t, m, buildsMsg{Err: "gh: rate limited"})
	lines := plain(m)
	if !strings.Contains(lines[17], "Builds") || !strings.Contains(lines[18], "gh: rate limited") || !strings.Contains(lines[19], "no builds") {
		t.Fatalf("err panel:\n%s", strings.Join(lines[15:], "\n"))
	}
}

func TestBuildsPanelInTheWideLeftPane(t *testing.T) {
	m := buildsModel(t, 160, 24)
	m, _ = step(t, m, buildsMsg(snap()))
	lines := plain(m)
	left := ansi.Truncate(lines[21], m.leftWidth(), "")
	if !strings.Contains(lines[21], "Builds") || !strings.Contains(left, "Builds") {
		t.Fatalf("wide title line %q", lines[21])
	}
}

func TestClickBuildOpensItsRun(t *testing.T) {
	var got []string
	m := New(cli.Client{Sock: "/nonexistent", Now: func() time.Time { return buildsNow }}, Options{
		Opener: []string{"open"},
		Start:  func(argv []string) error { got = argv; return nil },
	})
	m, _ = step(t, m, tea.WindowSizeMsg{Width: 100, Height: 20})
	m, _ = step(t, m, loopsMsg{lp("a", "running")})
	m, _ = step(t, m, buildsMsg(snap()))
	sel := m.selected
	m, cmd := step(t, m, tea.MouseClickMsg{X: 10, Y: 19, Button: tea.MouseLeft})
	if cmd == nil {
		t.Fatal("no open command")
	}
	var opened openedMsg
	for _, msg := range runBatch(cmd) {
		if o, ok := msg.(openedMsg); ok {
			opened = o
		}
	}
	if opened.url != "https://github.com/o/shimmer/actions/runs/2" || len(got) != 2 || got[1] != opened.url {
		t.Fatalf("opened %+v argv %v", opened, got)
	}
	if m.selected != sel {
		t.Fatal("a build click changed the loop selection")
	}
	// The title line opens nothing.
	if _, cmd := step(t, m, tea.MouseClickMsg{X: 10, Y: 17, Button: tea.MouseLeft}); len(openMsgs(cmd)) != 0 {
		t.Fatal("title line opened something")
	}
}

func openMsgs(cmd tea.Cmd) []openedMsg {
	var out []openedMsg
	for _, msg := range runBatch(cmd) {
		if o, ok := msg.(openedMsg); ok {
			out = append(out, o)
		}
	}
	return out
}

// runBatch runs cmd and the commands of any batch it returns, skipping ticks.
func runBatch(cmd tea.Cmd) []tea.Msg {
	if cmd == nil {
		return nil
	}
	done := make(chan tea.Msg, 1)
	go func() { done <- cmd() }()
	var msg tea.Msg
	select {
	case msg = <-done:
	case <-time.After(300 * time.Millisecond):
		return nil // a tick
	}
	if b, ok := msg.(tea.BatchMsg); ok {
		var out []tea.Msg
		for _, c := range b {
			out = append(out, runBatch(c)...)
		}
		return out
	}
	return []tea.Msg{msg}
}

func TestBuildWhen(t *testing.T) {
	cases := []struct {
		r    builds.Run
		want string
	}{
		{builds.Run{State: builds.StateRunning, Started: ms(42 * time.Second)}, "42s"},
		{builds.Run{State: builds.StateRunning, Created: ms(5 * time.Minute)}, "5m"},
		{builds.Run{State: builds.StateQueued, Created: ms(time.Minute)}, "queued 1m"},
		{builds.Run{State: builds.StateOK, Started: ms(time.Hour), Updated: ms(50 * time.Minute)}, "10m · 50m ago"},
		{builds.Run{State: builds.StateStopped, Updated: ms(72 * time.Hour)}, "3d ago"},
	}
	for _, c := range cases {
		if got := buildWhen(c.r, buildsNow); got != c.want {
			t.Errorf("%+v: %q, want %q", c.r, got, c.want)
		}
	}
}

func TestRunnerChips(t *testing.T) {
	m := buildsModel(t, 100, 20)
	for _, c := range []struct {
		r    builds.RunnerInfo
		want string
	}{
		{builds.RunnerInfo{Name: "fw"}, "fw offline"},
		{builds.RunnerInfo{Name: "fw", Online: true}, "fw idle"},
		{builds.RunnerInfo{Name: "fw", Online: true, Busy: true}, "busy"},
		{builds.RunnerInfo{Name: "fw", Online: true, Busy: true, Switch: true, Draining: true}, "fw off after this job"},
		{builds.RunnerInfo{Name: "fw", Switch: true, Err: "ssh: timeout"}, "fw offline ssh: timeout"},
	} {
		if got := ansi.Strip(m.runnerChip(c.r)); !strings.Contains(got, c.want) {
			t.Errorf("%+v: %q, want %q", c.r, got, c.want)
		}
	}
}

func TestFetchBuilds(t *testing.T) {
	c := hubServer(t, "")
	b, ok := fetchBuilds(context.Background(), c)().(buildsMsg)
	if !ok || len(b.Active) != 1 || b.Active[0].Repo != "betaweb" || len(b.Runners) != 1 {
		t.Fatalf("builds %#v", b)
	}
	down := cli.Client{Sock: filepath.Join(t.TempDir(), "none.sock")}
	if msg := fetchBuilds(context.Background(), down)(); msg != nil {
		t.Fatalf("down: %#v (want nil: the other fetches report it)", msg)
	}
}

func TestFollowerBuildsEvent(t *testing.T) {
	c := hubServer(t, "event: builds\ndata: {\"loop\":\"\",\"data\":{\"active\":[{\"id\":7,\"state\":\"running\"}]}}\n\n")
	ch := make(chan tea.Msg, 4)
	follow(context.Background(), c, ch)
	b, ok := (<-ch).(buildsMsg)
	if !ok || len(b.Active) != 1 || b.Active[0].ID != 7 {
		t.Fatalf("%#v", b)
	}
	if _, ok := (<-ch).(followDoneMsg); !ok {
		t.Fatal("no done")
	}
}

// Run fields come from GitHub: every cell goes through fit, which cleans control bytes.
func TestBuildRowCleansControlBytes(t *testing.T) {
	m := buildsModel(t, 120, 20)
	r := builds.Run{Repo: "r\x1b]0;x\x07", Workflow: "w\x1b[2J", Branch: "b\x1b[31m", Title: "t\x1b[H", Runner: "n\x1b[K", State: builds.StateOK}
	for _, s := range []string{"\x1b]0;", "\x1b[2J", "\x1b[31m", "\x1b[H", "\x1b[K", "\x07"} {
		if strings.Contains(m.buildRow(r, buildsNow, 5), s) {
			t.Fatalf("row keeps %q", s)
		}
	}
}
