package top

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/ezjones/tyson-loop/internal/model"
)

// hasAnim runs cmd (and the commands of a batch) and reports whether one of
// them delivers an animMsg.
func hasAnim(cmd tea.Cmd) bool {
	if cmd == nil {
		return false
	}
	switch msg := cmd().(type) {
	case animMsg:
		return true
	case tea.BatchMsg:
		for _, c := range msg {
			if hasAnim(c) {
				return true
			}
		}
	}
	return false
}

func TestAnimTickOnlyWhenActive(t *testing.T) {
	m := newModel(t)
	m, cmd := step(t, m, loopsMsg{lp("a", "done"), lp("b", "stopped")})
	if hasAnim(cmd) {
		t.Fatal("done and stopped loops start a tick")
	}
	r := lp("c", "running")
	m, cmd = step(t, m, loopMsg{ID: "c", Loop: &r})
	if !hasAnim(cmd) {
		t.Fatal("a running loop starts no tick")
	}
	// The tick keeps going while the loop runs, and stops once it does not.
	m, cmd = step(t, m, animMsg{})
	if !hasAnim(cmd) {
		t.Fatal("tick stops while a loop runs")
	}
	d := lp("c", "done")
	m, _ = step(t, m, loopMsg{ID: "c", Loop: &d})
	m, cmd = step(t, m, animMsg{})
	if hasAnim(cmd) {
		t.Fatal("tick goes on with nothing to animate")
	}
	// It starts again when one appears.
	w := lp("c", "waiting")
	_, cmd = step(t, m, loopMsg{ID: "c", Loop: &w})
	if !hasAnim(cmd) {
		t.Fatal("a waiting loop does not restart the tick")
	}
}

func iconCell(m Model, l model.Loop) string {
	return string([]rune(ansi.Strip(m.row(l, false, m.now())[0]))[:2])
}

func TestSpinnerAdvances(t *testing.T) {
	m := newModel(t)
	m, _ = step(t, m, loopsMsg{lp("a", "running")})
	var seq []string
	for i := 0; i < 8; i++ {
		seq = append(seq, strings.TrimSpace(iconCell(m, m.loops[0])))
		m, _ = step(t, m, animMsg{})
	}
	frames := map[string]bool{}
	for _, s := range seq {
		frames[s] = true
	}
	if len(frames) != 4 {
		t.Fatalf("want 4 spinner frames, got %v", seq)
	}
	for _, f := range []string{"◐", "◓", "◑", "◒"} {
		if !frames[f] {
			t.Fatalf("frame %s missing in %v", f, seq)
		}
	}
	if seq[0] == seq[2] {
		t.Fatalf("spinner does not advance: %v", seq)
	}
	// The detail badge shows the same frame.
	m.detailID = "a"
	m.selected = "a"
	badge := ansi.Strip(m.detailLayout(60, 0).lines[0])
	if !strings.Contains(badge, strings.TrimSpace(iconCell(m, m.loops[0]))) {
		t.Fatalf("badge %q lacks the frame", badge)
	}
}

func TestAnimFramesSameWidth(t *testing.T) {
	for _, state := range []string{"running", "needs-you", "waiting", "done", "stopped"} {
		l := lp("a", state)
		l.Stage = &model.Stage{Who: "implementer", Working: true}
		var wIcon, wRow, wBadge = -1, -1, -1
		for f := 0; f < 80; f++ {
			m := newModel(t)
			m.frame = f
			m.loops = []model.Loop{l}
			m.selected = "a"
			w := lipgloss.Width(animIcon(state, f))
			r := lipgloss.Width(m.row(l, false, m.now())[0])
			b := lipgloss.Width(m.detailLayout(60, 0).lines[0])
			if wIcon == -1 {
				wIcon, wRow, wBadge = w, r, b
			}
			if w != wIcon || r != wRow || b != wBadge {
				t.Fatalf("%s frame %d: widths icon %d/%d row %d/%d badge %d/%d", state, f, w, wIcon, r, wRow, b, wBadge)
			}
		}
	}
}
