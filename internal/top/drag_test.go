package top

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/ezjones/tyson-loop/internal/builds"
	"github.com/ezjones/tyson-loop/internal/cli"
)

func press(x, y int) tea.MouseClickMsg { return tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseLeft} }
func motion(x, y int) tea.MouseMotionMsg {
	return tea.MouseMotionMsg{X: x, Y: y, Button: tea.MouseLeft}
}
func release(x, y int) tea.MouseReleaseMsg {
	return tea.MouseReleaseMsg{X: x, Y: y, Button: tea.MouseLeft}
}

func TestDragBuildsDivider(t *testing.T) {
	m := buildsModel(t, 100, 20)
	m, _ = step(t, m, buildsMsg(snap()))
	if top := m.buildsTop(); top != 17 {
		t.Fatalf("panel starts at %d", top)
	}
	m, _ = step(t, m, press(5, 17))
	if m.drag != dragBuilds {
		t.Fatal("a press on the title line starts no drag")
	}
	m, _ = step(t, m, motion(5, 10))
	if m.buildsTop() != 10 || !strings.Contains(plain(m)[10], "Builds") {
		t.Fatalf("panel at %d after the drag:\n%s", m.buildsTop(), strings.Join(plain(m), "\n"))
	}
	if c := m.capacity(50); c != (10-3)/2 {
		t.Fatalf("loops capacity %d", c)
	}
	m, _ = step(t, m, release(5, 8))
	if m.drag != "" || m.buildsTop() != 8 {
		t.Fatalf("release: drag %q top %d", m.drag, m.buildsTop())
	}
	// Motion after the release moves nothing.
	m, _ = step(t, m, motion(5, 15))
	if m.buildsTop() != 8 {
		t.Fatalf("moved after release: %d", m.buildsTop())
	}
	// The size survives a new snapshot with more runs.
	s := snap()
	for i := range 30 {
		s.History = append(s.History, builds.Run{ID: int64(10 + i), Repo: "x", State: builds.StateOK})
	}
	m, _ = step(t, m, buildsMsg(s))
	if m.buildsTop() != 8 {
		t.Fatalf("snapshot reset the size: %d", m.buildsTop())
	}
}

func TestDragBuildsDividerClamps(t *testing.T) {
	m := buildsModel(t, 100, 20)
	m, _ = step(t, m, buildsMsg(snap()))
	m, _ = step(t, m, press(5, 17))
	m, _ = step(t, m, motion(5, 0)) // up into the header: the loops keep one row
	if bh := m.buildsHeight(); bh != 20-3-2 {
		t.Fatalf("panel height %d at the top", bh)
	}
	m, _ = step(t, m, motion(5, 25)) // below the screen: the title and one run
	if bh := m.buildsHeight(); bh != 2 {
		t.Fatalf("panel height %d at the bottom", bh)
	}
	if lines := plain(m); len(lines) != 20 {
		t.Fatalf("%d lines", len(lines))
	}
}

func TestPressOffTheDividerDrags(t *testing.T) {
	m := buildsModel(t, 100, 20)
	m, _ = step(t, m, buildsMsg(snap()))
	m, _ = step(t, m, press(5, 18)) // a build row
	if m.drag != "" {
		t.Fatal("a build row started a drag")
	}
	m, _ = step(t, m, press(5, 4)) // a loop row
	if m.drag != "" {
		t.Fatal("a loop row started a drag")
	}
}

func TestDragSplitDivider(t *testing.T) {
	m := buildsModel(t, 160, 24)
	lw := m.leftWidth()
	if lw != 88 {
		t.Fatalf("left width %d", lw)
	}
	m, _ = step(t, m, press(lw, 5))
	if m.drag != dragSplit {
		t.Fatal("a press on │ starts no drag")
	}
	m, _ = step(t, m, motion(64, 5))
	if m.leftWidth() != 64 {
		t.Fatalf("left width %d after the drag", m.leftWidth())
	}
	if r := []rune(plain(m)[5]); len(r) <= 64 || r[64] != '│' {
		t.Fatalf("divider not at 64: %q", plain(m)[5])
	}
	// Every column inside the limits drags the │ exactly under the pointer.
	for _, w := range []int{120, 137, 170, 233, 400} {
		wm := m
		wm.width = w
		for x := (w*splitMinPm)/1000 + 1; x*1000 < w*splitMaxPm; x++ {
			if got := wm.dragTo(tea.Mouse{X: x}).leftWidth(); got != x {
				t.Fatalf("width %d: dragged to %d, │ at %d", w, x, got)
			}
		}
	}
	m, _ = step(t, m, release(2, 5)) // far left: clamped to 25 %
	if m.drag != "" || m.leftWidth() != (160*splitMinPm+500)/1000 {
		t.Fatalf("release: drag %q width %d", m.drag, m.leftWidth())
	}
	m, _ = step(t, m, press(m.leftWidth(), 5))
	m, _ = step(t, m, release(159, 5))
	if m.leftWidth() != (160*splitMaxPm+500)/1000 {
		t.Fatalf("right clamp %d", m.leftWidth())
	}
}

func TestSizesSavedAndReadBack(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state", "top-sizes.json")
	m := New(cli.Client{Sock: "/nonexistent"}, Options{SizesFile: path})
	m, _ = step(t, m, tea.WindowSizeMsg{Width: 160, Height: 24})
	m, _ = step(t, m, loopsMsg{lp("a", "running")})
	m, _ = step(t, m, buildsMsg(snap()))
	m, _ = step(t, m, press(m.leftWidth(), 5))
	m, cmd := step(t, m, release(64, 5))
	m, _ = step(t, m, runSave(t, cmd))
	m, _ = step(t, m, press(5, m.buildsTop()))
	m, cmd = step(t, m, release(5, 12))
	m, _ = step(t, m, runSave(t, cmd))
	if m.status != "" {
		t.Fatalf("status %q", m.status)
	}
	b, err := os.ReadFile(path)
	if err != nil || string(b) != `{"buildsRows":12,"splitPm":400}`+"\n" {
		t.Fatalf("file %q %v", b, err)
	}
	n := New(cli.Client{Sock: "/nonexistent"}, Options{SizesFile: path})
	n, _ = step(t, n, tea.WindowSizeMsg{Width: 160, Height: 24})
	n, _ = step(t, n, buildsMsg(snap()))
	if n.leftWidth() != 64 || n.buildsTop() != 12 {
		t.Fatalf("read back: width %d top %d", n.leftWidth(), n.buildsTop())
	}
}

// runSave runs the batch a release returned and returns its sizesSavedMsg.
func runSave(t *testing.T, cmd tea.Cmd) tea.Msg {
	t.Helper()
	for _, msg := range runBatch(cmd) {
		if s, ok := msg.(sizesSavedMsg); ok {
			return s
		}
	}
	t.Fatal("release saved nothing")
	return nil
}

func TestSizesFileBadOrOutOfRange(t *testing.T) {
	dir := t.TempDir()
	for body, want := range map[string]Sizes{
		"not json":                          {},
		`{"buildsRows":-3,"splitPm":5}`:     {SplitPm: splitMinPm},
		`{"buildsRows":7,"splitPm":99999}`:  {BuildsRows: 7, SplitPm: splitMaxPm},
		`{"buildsRows":5000,"splitPm":500}`: {SplitPm: 500},
	} {
		p := filepath.Join(dir, "s.json")
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		if got := loadSizes(p); got != want {
			t.Errorf("%s: %+v, want %+v", body, got, want)
		}
	}
	if got := loadSizes(filepath.Join(dir, "none.json")); got != (Sizes{}) {
		t.Errorf("missing: %+v", got)
	}
}

func TestSizesSaveErrorShows(t *testing.T) {
	dir := t.TempDir()
	block := filepath.Join(dir, "file")
	if err := os.WriteFile(block, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	m := New(cli.Client{Sock: "/nonexistent"}, Options{SizesFile: filepath.Join(block, "top-sizes.json")})
	m, _ = step(t, m, tea.WindowSizeMsg{Width: 160, Height: 24})
	m, _ = step(t, m, press(m.leftWidth(), 5))
	m, cmd := step(t, m, release(64, 5))
	m, _ = step(t, m, runSave(t, cmd))
	if !strings.HasPrefix(m.status, "saving pane sizes: ") {
		t.Fatalf("status %q", m.status)
	}
}
