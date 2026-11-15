package top

import (
	"errors"
	"fmt"
	"os/exec"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/ezjones/tyson-loop/internal/cli"
	"github.com/ezjones/tyson-loop/internal/model"
)

type calls struct {
	stops   [][2]string
	attachs []string
	stopErr error
}

func actModel(t *testing.T, c *calls, loops ...model.Loop) Model {
	t.Helper()
	m := New(cli.Client{Sock: "/nonexistent"}, Options{
		Attach: func(id string) *exec.Cmd { c.attachs = append(c.attachs, id); return exec.Command("true") },
		Stop: func(id, run string) (string, error) {
			c.stops = append(c.stops, [2]string{id, run})
			return "/x/" + run + "/STOP", c.stopErr
		},
	})
	m, _ = step(t, m, sizeMsg(100, 20))
	m, _ = step(t, m, loopsMsg(loops))
	return m
}

func started(id, state string) model.Loop {
	l := lp(id, state)
	l.LoopID, l.Run = "ty-"+id, "20261114-120000"
	return l
}

func TestStopNeedsConfirm(t *testing.T) {
	var c calls
	m := actModel(t, &c, started("a", "running"))
	m, _ = step(t, m, key("s"))
	want := "stop r-a · s (run 20261114-120000) after its current step? y/n"
	if !strings.Contains(text(m), want) {
		t.Fatalf("no confirm line %q:\n%s", want, text(m))
	}
	m, _ = step(t, m, key("n"))
	if len(c.stops) != 0 {
		t.Fatalf("Stop called after n: %v", c.stops)
	}
	if strings.Contains(text(m), "y/n") {
		t.Fatalf("confirm stays after n:\n%s", text(m))
	}
	// any other key cancels too, and is not acted on as y
	m, _ = step(t, m, key("s"))
	m, _ = step(t, m, key("x"))
	if len(c.stops) != 0 {
		t.Fatalf("Stop called after x: %v", c.stops)
	}
	m, _ = step(t, m, key("s"))
	m, _ = step(t, m, key("y"))
	if len(c.stops) != 1 || c.stops[0] != [2]string{"ty-a", "20261114-120000"} {
		t.Fatalf("Stop calls: %v", c.stops)
	}
	if !strings.Contains(text(m), "/x/20261114-120000/STOP") {
		t.Fatalf("result not shown:\n%s", text(m))
	}
	// a second y does nothing
	_, _ = step(t, m, key("y"))
	if len(c.stops) != 1 {
		t.Fatalf("y without confirm called Stop: %v", c.stops)
	}
}

func TestStopErrorShown(t *testing.T) {
	c := calls{stopErr: errors.New("run 1 is not loop ty-a's current run")}
	m := actModel(t, &c, started("a", "running"))
	m, _ = step(t, m, key("s"))
	m, _ = step(t, m, key("y"))
	if !strings.Contains(text(m), "is not loop ty-a's current run") {
		t.Fatalf("error not shown:\n%s", text(m))
	}
}

func TestStopLegacyRefused(t *testing.T) {
	var c calls
	m := actModel(t, &c, lp("a", "running")) // no loopId
	m, _ = step(t, m, key("s"))
	if !strings.Contains(text(m), "not started by tyson start; stop it in its own terminal") {
		t.Fatalf("no refusal:\n%s", text(m))
	}
	m, _ = step(t, m, key("y"))
	if len(c.stops) != 0 || strings.Contains(text(m), "y/n") {
		t.Fatalf("legacy row stoppable: %v", c.stops)
	}
}

func TestStopFinishedRowRefused(t *testing.T) {
	for _, st := range []string{"done", "crashed", "stopped"} {
		var c calls
		m := actModel(t, &c, started("a", st))
		m, _ = step(t, m, key("s"))
		if strings.Contains(text(m), "y/n") {
			t.Fatalf("%s: confirm offered:\n%s", st, text(m))
		}
		if !strings.Contains(text(m), "finished") {
			t.Fatalf("%s: no refusal shown:\n%s", st, text(m))
		}
		_, _ = step(t, m, key("y"))
		if len(c.stops) != 0 {
			t.Fatalf("%s: Stop called", st)
		}
	}
}

func TestAttachCalled(t *testing.T) {
	var c calls
	m := actModel(t, &c, started("a", "running"))
	_, cmd := step(t, m, key("a"))
	if len(c.attachs) != 1 || c.attachs[0] != "ty-a" {
		t.Fatalf("Attach calls: %v", c.attachs)
	}
	if cmd == nil {
		t.Fatal("no tea.Cmd for the foreground process")
	}

	c = calls{}
	m = actModel(t, &c, lp("b", "running"))
	m, cmd = step(t, m, key("a"))
	if len(c.attachs) != 0 || cmd != nil {
		t.Fatalf("legacy row attached: %v", c.attachs)
	}
	if !strings.Contains(text(m), "not started by tyson start") {
		t.Fatalf("no refusal:\n%s", text(m))
	}
}

func TestRefreshQuitHelp(t *testing.T) {
	var c calls
	m := actModel(t, &c, started("a", "running"))
	if _, cmd := step(t, m, key("r")); cmd == nil {
		t.Fatal("r does not refetch")
	}
	if _, cmd := step(t, m, key("q")); cmd == nil {
		t.Fatal("q returns no command")
	} else if _, ok := cmd().(tea.QuitMsg); !ok {
		t.Fatalf("q: %T", cmd())
	}
	m2, _ := step(t, m, key("?"))
	for _, w := range []string{"attach", "stop", "refresh", "quit", "tmux", "switches the client"} {
		if !strings.Contains(text(m2), w) {
			t.Errorf("help lacks %q:\n%s", w, text(m2))
		}
	}
	m2, _ = step(t, m2, key("x"))
	if strings.Contains(text(m2), "switches the client") {
		t.Errorf("help stays open:\n%s", text(m2))
	}
}

func TestStatusIsCleaned(t *testing.T) {
	var c calls
	l := started("a", "running")
	l.Repo = "re\x1b[31mpo\x07"
	m := actModel(t, &c, l)
	m, _ = step(t, m, key("s"))
	if strings.ContainsAny(m.View().Content, "\x07") || strings.Contains(m.View().Content, "\x1b[31mpo") {
		t.Fatalf("control bytes reached the screen: %q", m.View().Content)
	}
}

func TestHubDownKeepsData(t *testing.T) {
	down := cli.Client{Sock: "/nonexistent/tyson-hub.sock"}
	m := New(down, Options{})
	m, _ = step(t, m, sizeMsg(100, 20))
	// the hub is down at start: the first fetch fails
	d, ok := fetchLoops(m.ctx, down)().(hubDownMsg)
	if !ok {
		t.Fatal("fetch against a missing socket is not hubDownMsg")
	}
	m, cmd := step(t, m, d)
	if cmd == nil {
		t.Fatal("no retry scheduled")
	}
	want := "hub not running (/nonexistent/tyson-hub.sock)"
	if !strings.Contains(text(m), want) {
		t.Fatalf("no %q line:\n%s", want, text(m))
	}
	// data arrives, then the hub goes away: the data stays under the line
	m, _ = step(t, m, retryMsg{})
	m, _ = step(t, m, loopsMsg{lp("a", "running")})
	m, _ = step(t, m, logsMsg{entry(1, "one")})
	m, _ = step(t, m, hubDownMsg{err: fmt.Errorf("%s", want)})
	m, _ = step(t, m, followDoneMsg{err: errors.New(want)})
	v := text(m)
	if !strings.Contains(v, want) || !strings.Contains(v, "r-a") || len(m.entries) != 1 {
		t.Fatalf("data lost or line missing:\n%s", v)
	}
	// 2 s retry
	if retryEvery.Seconds() != 2 {
		t.Fatalf("retryEvery = %v", retryEvery)
	}
	// reconnect replays the log: no duplicates
	m, _ = step(t, m, logsMsg{entry(1, "one"), entry(2, "two")})
	m, _ = step(t, m, logMsg(entry(2, "two")))
	if len(m.entries) != 2 {
		t.Fatalf("duplicate entries: %+v", m.entries)
	}
}
