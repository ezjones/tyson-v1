package top

import (
	"fmt"
	"github.com/ezjones/tyson-loop/internal/palette"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/ezjones/tyson-loop/internal/cli"
	"github.com/ezjones/tyson-loop/internal/model"
)

func plain(m Model) []string { return strings.Split(ansi.Strip(m.View().Content), "\n") }

func text(m Model) string { return strings.Join(plain(m), "\n") }

func key(s string) tea.KeyPressMsg {
	switch s {
	case "tab":
		return tea.KeyPressMsg{Code: tea.KeyTab}
	case "shift+tab":
		return tea.KeyPressMsg{Code: tea.KeyTab, Mod: tea.ModShift}
	case "esc":
		return tea.KeyPressMsg{Code: tea.KeyEscape}
	case "enter":
		return tea.KeyPressMsg{Code: tea.KeyEnter}
	case "down":
		return tea.KeyPressMsg{Code: tea.KeyDown}
	case "pgdown":
		return tea.KeyPressMsg{Code: tea.KeyPgDown}
	}
	r := []rune(s)[0]
	return tea.KeyPressMsg{Code: r, Text: s}
}

func typ(t *testing.T, m Model, s string) Model {
	t.Helper()
	for _, r := range s {
		m, _ = step(t, m, key(string(r)))
	}
	return m
}

// eight loops in six states, in the order a hub might list them.
func eight() []model.Loop {
	mk := func(id, repo, state, phase string) model.Loop {
		return model.Loop{ID: id, Repo: repo, Scope: "sc-" + id, State: state, Item: "#" + id, Title: "title " + id,
			Phase: phase, Step: 3}
	}
	return []model.Loop{
		mk("d1", "r-done1", "done", "ready to land"),
		mk("s1", "r-stop1", "stopped", "stopped"),
		mk("r1", "r-run1", "running", "building"),
		mk("n1", "r-need1", "needs-you", "asking"),
		mk("c1", "r-crash1", "crashed", "died"),
		mk("w1", "r-wait1", "waiting", "idle"),
		mk("r2", "r-run2", "running", "gate"),
		mk("d2", "r-done2", "done", "ready to land"),
	}
}

func TestListGroupsAndCounts(t *testing.T) {
	m := newModel(t)
	m, _ = step(t, m, loopsMsg(eight()))
	m, _ = step(t, m, healthMsg{OK: true, Repos: 4, Loops: 8, Up: "56m3s", Tailnet: "100.1.2.3"})
	v := text(m)
	for _, want := range []string{
		"1 need you · 2 running · 1 waiting · 1 crashed · 3 done",
		"hub: up 56m3s · 4 repos · 8 loops · 100.1.2.3",
		"Loops", "Log", "step 3 · building",
	} {
		if !strings.Contains(v, want) {
			t.Errorf("missing %q in:\n%s", want, v)
		}
	}
	last := -1
	for _, r := range []string{"r-need1", "r-run1", "r-run2", "r-wait1", "r-crash1", "r-stop1", "r-done1", "r-done2"} {
		i := strings.Index(v, r)
		if i < 0 || i < last {
			t.Fatalf("%s out of group order (at %d, previous %d):\n%s", r, i, last, v)
		}
		last = i
	}
	if !strings.Contains(v, "sc-r1") || !strings.Contains(v, "#r1 title r1") {
		t.Errorf("scope or item+title missing:\n%s", v)
	}
}

func TestFilterByStateRepoAndQuery(t *testing.T) {
	m := newModel(t)
	m, _ = step(t, m, loopsMsg(eight()))
	m, _ = step(t, m, key("tab")) // needs-you
	v := text(m)
	if !strings.Contains(v, "r-need1") || strings.Contains(v, "r-run1") {
		t.Fatalf("needs-you filter:\n%s", v)
	}
	m, _ = step(t, m, key("tab")) // running
	v = text(m)
	if !strings.Contains(v, "r-run1") || !strings.Contains(v, "r-run2") || strings.Contains(v, "r-need1") {
		t.Fatalf("running filter:\n%s", v)
	}
	m, _ = step(t, m, key("shift+tab"))
	m, _ = step(t, m, key("shift+tab")) // back to all
	if !strings.Contains(text(m), "r-done2") || !strings.Contains(text(m), "r-need1") {
		t.Fatalf("filter not cleared:\n%s", text(m))
	}
	m, _ = step(t, m, key("R")) // first repo, sorted: r-crash1
	v = text(m)
	if !strings.Contains(v, "r-crash1") || strings.Contains(v, "r-done1") {
		t.Fatalf("repo filter:\n%s", v)
	}
	for i := 0; i < len(eight()); i++ { // cycles back to all
		m, _ = step(t, m, key("R"))
	}
	if !strings.Contains(text(m), "r-done1") {
		t.Fatalf("repo filter not cycled to all:\n%s", text(m))
	}
	m, _ = step(t, m, key("/"))
	m = typ(t, m, "gate") // phase of r2
	v = text(m)
	if !strings.Contains(v, "r-run2") || strings.Contains(v, "r-run1") {
		t.Fatalf("query on phase:\n%s", v)
	}
	if !strings.Contains(v, "/ gate") && !strings.Contains(v, "/gate") {
		t.Errorf("query not shown:\n%s", v)
	}
	m, _ = step(t, m, key("esc"))
	if !strings.Contains(text(m), "r-run1") {
		t.Fatalf("esc did not clear query:\n%s", text(m))
	}
	m, _ = step(t, m, key("/"))
	m = typ(t, m, "SC-D1") // scope, case-insensitive
	if v = text(m); !strings.Contains(v, "r-done1") || strings.Contains(v, "r-done2") {
		t.Fatalf("query on scope:\n%s", v)
	}
	m, _ = step(t, m, key("enter")) // keeps the query, leaves the input
	m, _ = step(t, m, key("q"))     // now a command again
	if !strings.Contains(text(m), "r-done1") {
		t.Fatalf("query lost after enter:\n%s", text(m))
	}
}

func TestKeysAndWheel(t *testing.T) {
	m := newModel(t)
	m, _ = step(t, m, tea.WindowSizeMsg{Width: 100, Height: 11}) // room for 4 two-line rows
	m, _ = step(t, m, loopsMsg(eight()))
	m, _ = step(t, m, key("g"))
	if m.selected != "n1" {
		t.Fatalf("g: %q", m.selected)
	}
	m, _ = step(t, m, key("j"))
	m, _ = step(t, m, key("down"))
	if m.selected != "r2" {
		t.Fatalf("j,down: %q", m.selected)
	}
	m, _ = step(t, m, key("k"))
	if m.selected != "r1" {
		t.Fatalf("k: %q", m.selected)
	}
	m, _ = step(t, m, key("G"))
	if m.selected != "d2" {
		t.Fatalf("G: %q", m.selected)
	}
	if !strings.Contains(text(m), "r-done2") {
		t.Fatalf("selected row scrolled out of view:\n%s", text(m))
	}
	m, _ = step(t, m, key("g"))
	m, _ = step(t, m, key("pgdown"))
	if m.selected == "n1" {
		t.Fatal("pgdown did not move")
	}
	m, _ = step(t, m, tea.MouseWheelMsg{X: 3, Y: 6, Button: tea.MouseWheelDown})
	if strings.Contains(text(m), "r-need1") {
		t.Fatalf("wheel did not scroll:\n%s", text(m))
	}
}

func TestClickSelectsRow(t *testing.T) {
	m := newModel(t)
	m, _ = step(t, m, loopsMsg(eight()))
	find := func(s string) (x, y int) {
		for i, l := range plain(m) {
			if j := strings.Index(l, s); j >= 0 {
				return lipgloss.Width(l[:j]), i
			}
		}
		t.Fatalf("%q not on screen:\n%s", s, text(m))
		return
	}
	_, y := find("r-run2")
	m, _ = step(t, m, tea.MouseClickMsg{X: 4, Y: y + 1, Button: tea.MouseLeft}) // its second line
	if m.selected != "r2" {
		t.Fatalf("selected %q", m.selected)
	}
	x, y := find("1 need you")
	m, _ = step(t, m, tea.MouseClickMsg{X: x + 2, Y: y, Button: tea.MouseLeft})
	if m.stateFilter != "needs-you" {
		t.Fatalf("filter %q", m.stateFilter)
	}
	if m.selected != "n1" || strings.Contains(text(m), "r-run1") {
		t.Fatalf("selection %q after filter:\n%s", m.selected, text(m))
	}
	x, y = find("Log")
	m, _ = step(t, m, tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseLeft})
	if m.view != "log" {
		t.Fatalf("view %q", m.view)
	}
}

func TestViewCleansControlChars(t *testing.T) {
	m := newModel(t)
	l := model.Loop{ID: "a", Repo: "r", Scope: "s\x1b[31m", State: "running", Item: "#1", Title: "hi \x1b]0;x\x07 there",
		Phase: "ph\x07ase", Stage: &model.Stage{Who: "imp\x1bl", Working: true}}
	m, _ = step(t, m, loopsMsg{l})
	m, _ = step(t, m, healthMsg{OK: true, Up: "1m\x1b[2J", Tailnet: "tn\x07"})
	raw := m.View().Content
	s := ansi.Strip(raw)
	if strings.ContainsAny(s, "\x1b\x07") || !strings.Contains(s, "hi ?]0;x? there") {
		t.Fatalf("not cleaned: %q", s)
	}
	// Only Lip Gloss's own SGR sequences may remain in the raw output.
	if strings.Contains(raw, "\x1b]") || strings.Contains(raw, "\x07") || strings.Contains(raw, "\x1b[2J") {
		t.Fatalf("raw output carries hub control sequences: %q", raw)
	}
	m, _ = step(t, m, hubDownMsg{err: errString("hub \x1b[2J down")})
	if strings.Contains(m.View().Content, "\x1b[2J") {
		t.Fatal("error line not cleaned")
	}
}

type errString string

func (e errString) Error() string { return string(e) }

func TestViewTiny(t *testing.T) {
	for _, sz := range [][2]int{{20, 5}, {1, 1}, {0, 0}, {3, 2}, {200, 3}} {
		m := New(cli.Client{Sock: "/nonexistent"}, Options{})
		m, _ = step(t, m, tea.WindowSizeMsg{Width: sz[0], Height: sz[1]})
		m, _ = step(t, m, loopsMsg(eight()))
		m, _ = step(t, m, healthMsg{OK: true, Repos: 1, Loops: 8, Up: "1m", Tailnet: "tn"})
		for _, k := range []string{"j", "G", "tab", "R", "/", "x", "esc"} {
			m, _ = step(t, m, key(k))
		}
		m, _ = step(t, m, tea.MouseClickMsg{X: 0, Y: 0, Button: tea.MouseLeft})
		m, _ = step(t, m, tea.MouseWheelMsg{X: 0, Y: 1, Button: tea.MouseWheelDown})
		v := m.View().Content
		lines := strings.Split(v, "\n")
		if sz[1] > 0 && len(lines) > sz[1] {
			t.Errorf("%dx%d: %d lines", sz[0], sz[1], len(lines))
		}
		for _, l := range lines {
			if w := lipgloss.Width(l); sz[0] > 0 && w > sz[0] {
				t.Errorf("%dx%d: line of width %d: %q", sz[0], sz[1], w, l)
			}
		}
	}
}

func TestTopRowShowsProgress(t *testing.T) {
	for _, w := range []int{80, 120} {
		m := New(clientStub(), Options{})
		m, _ = step(t, m, tea.WindowSizeMsg{Width: w, Height: 20})
		with := model.Loop{ID: "p1", Repo: "r-prog", Scope: "plan-x", State: "running", Item: "#5", Title: "title p1", Phase: "building",
			Step: 2, Progress: &model.Progress{Plan: "site-chat", Done: 1, Total: 98}}
		without := model.Loop{ID: "q1", Repo: "r-none", Scope: "plan-y", State: "running", Item: "#6", Title: "title q1", Phase: "building", Step: 2}
		m, _ = step(t, m, loopsMsg{with, without})
		var withRow, withoutRow string
		for _, l := range plain(m) {
			if strings.Contains(l, "r-prog") {
				withRow = l
			}
			if strings.Contains(l, "r-none") {
				withoutRow = l
			}
		}
		// The scope may be cut to make room, but the progress follows it.
		if i := strings.Index(withRow, "1/98"); i < 0 || i < strings.Index(withRow, "pla") || strings.Index(withRow, "coordinator") < i {
			t.Errorf("width %d: row lacks the progress after the scope: %q", w, withRow)
		}
		if strings.Contains(withoutRow, "/") {
			t.Errorf("width %d: row without progress shows one: %q", w, withoutRow)
		}
		for _, l := range plain(m) {
			if lipgloss.Width(l) > w {
				t.Errorf("width %d: line wider than the screen (%d): %q", w, lipgloss.Width(l), l)
			}
		}
	}
}

func TestNoHexInTop(t *testing.T) {
	files, _ := filepath.Glob("*.go")
	re := regexp.MustCompile(`#[0-9a-fA-F]{6}`)
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		if re.Match(b) {
			t.Errorf("%s has a hex colour literal; use internal/palette", f)
		}
	}
}

func TestWorkingStageUsesRoleColour(t *testing.T) {
	fg := func(l model.Loop) string {
		_, st := stage(l)
		r, g, b, _ := st.GetForeground().RGBA()
		return fmt.Sprintf("#%02x%02x%02x", r>>8, g>>8, b>>8)
	}
	work := model.Loop{State: "running", Stage: &model.Stage{Who: "implementer", Working: true}}
	if got := fg(work); got != "#c678dd" {
		t.Errorf("working implementer stage = %s, want #c678dd", got)
	}
	done := model.Loop{State: "done"}
	if got := fg(done); got != palette.State["done"] {
		t.Errorf("done stage = %s, want %s", got, palette.State["done"])
	}
}

func TestTopRowShortScope(t *testing.T) {
	m := New(clientStub(), Options{})
	m, _ = step(t, m, tea.WindowSizeMsg{Width: 200, Height: 20})
	l := model.Loop{ID: "m1", Repo: "mediakit", Scope: "mediakit#354 mediakit#353 mediakit#303", State: "running", Item: "#354",
		Title: "title m1", Phase: "building", Step: 2}
	m, _ = step(t, m, loopsMsg{l})
	var row string
	for _, ln := range plain(m) {
		if strings.Contains(ln, "mediakit ") {
			row = ln
		}
	}
	if !strings.Contains(row, "mediakit#354 +2") {
		t.Errorf("row lacks the short scope: %q", row)
	}
	if strings.Contains(row, "mediakit#303") || strings.Contains(row, "mediakit#353") {
		t.Errorf("row holds the full scope: %q", row)
	}
}
