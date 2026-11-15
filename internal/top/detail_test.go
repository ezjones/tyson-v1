package top

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/ezjones/tyson-loop/internal/model"
)

func detailLoops() []model.Loop {
	return []model.Loop{
		{ID: "x1", Repo: "r-alpha", Scope: "sc-x1", State: "running", Item: "#312", Title: "title x1", Phase: "building",
			Step: 3, Run: "20261114-1", Up: "12m", Cost: 4.5, Note: strings.Repeat("alpha beta gamma delta epsilon zeta eta theta iota kappa lambda mu nu xi omicron pi rho sigma tau upsilon phi chi psi omega ", 4) + "ZZEND",
			Steps: []model.Step{
				{N: 1, Item: "#310", What: "first", End: "ok", Mins: 18, Cost: 1.26},
				{N: 2, Item: "#311", What: "second", End: "sidelined", Why: "cut off", Mins: 5, Cost: 0.4},
				{N: 3, Item: "#312", What: "third", End: "live", Mins: 2, Cost: 0.8},
			}},
		{ID: "y1", Repo: "r-beta", Scope: "sc-y1", State: "running", Item: "#9", Title: "title y1", Phase: "gate", Step: 1},
	}
}

func detailFor(t *testing.T, stepN, feedN int) Detail {
	t.Helper()
	feed := make([][4]string, feedN)
	for i := range feed {
		feed[i] = [4]string{fmt.Sprintf("10:%02d:00", i%60), "implementer", "tool", fmt.Sprintf("feedline-%03d", i)}
	}
	d := map[string]any{
		"id": "x1", "repo": "r-alpha", "scope": "sc-x1", "state": "running", "run": "20261114-1", "up": "12m", "step": 3, "cost": 4.5,
		"stepN": stepN,
		"issue": map[string]any{"ref": "#312", "title": "issue title 312", "status": "in progress"},
		"agents": []map[string]any{
			{"who": "implementer", "model": "claude-sonnet-5-5", "state": "working", "doing": "editing files", "mins": 2, "cost": 0.8, "tools": 14},
			{"who": "gate", "model": "", "state": "done", "doing": "go test", "mins": 1, "kind": "process"},
		},
		"feed": feed,
	}
	b, _ := json.Marshal(d)
	var out Detail
	if err := json.Unmarshal(b, &out); err != nil {
		t.Fatal(err)
	}
	return out
}

// openDetail sizes the model, loads the loops and the detail of x1, and, when
// open is set, presses Enter.
func openDetail(t *testing.T, w, h, feedN int, open bool) Model {
	t.Helper()
	m := New(clientStub(), Options{})
	m, _ = step(t, m, tea.WindowSizeMsg{Width: w, Height: h})
	m, _ = step(t, m, loopsMsg(detailLoops()))
	if open {
		m, _ = step(t, m, key("enter"))
	}
	m, _ = step(t, m, detailMsg(detailFor(t, 3, feedN)))
	return m
}

func TestDetailHeader(t *testing.T) {
	m := openDetail(t, 100, 40, 5, true)
	v := text(m)
	for _, want := range []string{
		"running", "r-alpha · sc-x1",
		"run 20261114-1 · up 12m · step 3 · $4.50 this run",
		"#312", "issue title 312", "in progress",
		"INSIDE THIS STEP", "implementer", "sonnet", "editing files", "14 tools", "$0.80",
		"gate", "process", "go test",
		"LIVE", "feedline-004",
	} {
		if !strings.Contains(v, want) {
			t.Errorf("missing %q in:\n%s", want, v)
		}
	}
	if strings.Contains(v, "claude-sonnet") {
		t.Errorf("model not shortened:\n%s", v)
	}
	if strings.Contains(v, "ZZEND") || !strings.Contains(v, "…") {
		t.Errorf("note longer than 3 lines:\n%s", v)
	}
	if !strings.Contains(v, "alpha beta") {
		t.Errorf("note missing:\n%s", v)
	}
}

func TestDetailStepChips(t *testing.T) {
	m := openDetail(t, 100, 40, 5, true)
	v := text(m)
	for _, want := range []string{"✓ #1 #310 · 18m · $1.26", "#2 #311", "#3 #312", "step 3 · #312 · third"} {
		if !strings.Contains(v, want) {
			t.Errorf("missing %q in:\n%s", want, v)
		}
	}
	// ] at the last step stays; [ goes back one step and asks the hub for it.
	m2, cmd := step(t, m, key("["))
	if cmd == nil {
		t.Fatalf("[ fetched nothing")
	}
	if v := text(m2); !strings.Contains(v, "step 2 · #311 · second") || !strings.Contains(v, "REPLAY") {
		t.Errorf("[ did not show step 2:\n%s", v)
	}
	m3, _ := step(t, m2, key("]"))
	if v := text(m3); !strings.Contains(v, "step 3 · #312 · third") {
		t.Errorf("] did not show step 3:\n%s", v)
	}
	// A click on a chip selects it.
	var y, x int
	for i, l := range plain(m) {
		if k := strings.Index(l, "#1 #310"); k >= 0 {
			y, x = i, lipgloss.Width(l[:k])
		}
	}
	m4, cmd := step(t, m, tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseLeft})
	if cmd == nil {
		t.Fatalf("click fetched nothing")
	}
	if v := text(m4); !strings.Contains(v, "step 1 · #310 · first") {
		t.Errorf("click did not show step 1:\n%s", v)
	}
}

func TestDetailFeedUnderHeader(t *testing.T) {
	m := openDetail(t, 100, 40, 3, true)
	ls := plain(m)
	hi := -1
	for i, l := range ls {
		if strings.HasPrefix(l, "LIVE") || strings.HasPrefix(l, "REPLAY") || strings.HasPrefix(l, "FEED") {
			hi = i
		}
	}
	if hi < 0 || hi+3 >= len(ls) {
		t.Fatalf("no feed header found:\n%s", strings.Join(ls, "\n"))
	}
	for k := 0; k < 3; k++ {
		want := fmt.Sprintf("feedline-%03d", k)
		if !strings.Contains(ls[hi+1+k], want) {
			t.Errorf("line %d after header = %q, want %s", k+1, ls[hi+1+k], want)
		}
	}
}

func TestDetailFeedOverflowShowsNewest(t *testing.T) {
	m := openDetail(t, 100, 30, 200, true)
	ls := plain(m)
	if len(ls) != 30 {
		t.Fatalf("%d lines, want 30", len(ls))
	}
	if !strings.Contains(ls[len(ls)-1], "feedline-199") {
		t.Errorf("last line %q lacks newest feedline-199", ls[len(ls)-1])
	}
	if strings.Contains(text(m), "feedline-000") {
		t.Errorf("old feed lines shown")
	}
}

func TestTopDetailShowsProgress(t *testing.T) {
	ls := detailLoops()
	ls[0].Progress = &model.Progress{Plan: "site-chat", Done: 1, Total: 98}
	m := New(clientStub(), Options{})
	m, _ = step(t, m, tea.WindowSizeMsg{Width: 100, Height: 40})
	m, _ = step(t, m, loopsMsg(ls))
	m, _ = step(t, m, key("enter"))
	m, _ = step(t, m, detailMsg(detailFor(t, 3, 5)))
	v := text(m)
	if !strings.Contains(v, "plan site-chat · 1/98 tasks") {
		t.Errorf("run line lacks the plan progress:\n%s", v)
	}
	m = openDetail(t, 100, 40, 5, true)
	if v := text(m); strings.Contains(v, "tasks") {
		t.Errorf("progress shown for a loop without one:\n%s", v)
	}
}

func TestTopAcceptCountHiddenWhenEmpty(t *testing.T) {
	m := openDetail(t, 100, 40, 5, true)
	if v := text(m); strings.Contains(v, " done") {
		t.Errorf("acceptance count shown for an issue without bullets:\n%s", v)
	}
	var d Detail
	if err := json.Unmarshal([]byte(`{"id":"x1","stepN":3,"issue":{"ref":"#312","title":"t","status":"in progress","accept":[[true,"a"],[false,"b"]]}}`), &d); err != nil {
		t.Fatal(err)
	}
	m = openDetail(t, 100, 40, 5, true)
	m, _ = step(t, m, detailMsg(d))
	if v := text(m); !strings.Contains(v, "· 1/2 done") {
		t.Errorf("acceptance count missing:\n%s", v)
	}
}
