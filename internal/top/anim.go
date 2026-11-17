package top

import (
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/ezjones/tyson-loop/internal/cli"
)

// animEvery is the animation tick; the periods below are counted in ticks.
const animEvery = 120 * time.Millisecond

const (
	spinPeriod  = 2  // ticks per spinner frame: 4 frames, about 0.9 s a turn
	alertPeriod = 6  // needs-you "!" bold/faint, about 0.7 s
	waitPeriod  = 11 // waiting pause normal/faint, about 1.3 s
	chipPeriod  = 5  // working stage word normal/faint, about 0.6 s
)

var spinFrames = []string{"◐", "◓", "◑", "◒"}

// animMsg is one animation tick.
type animMsg struct{}

func animTick() tea.Cmd {
	return tea.Tick(animEvery, func(time.Time) tea.Msg { return animMsg{} })
}

// animated reports whether a state's icon moves.
func animated(state string) bool {
	return state == "running" || state == "needs-you" || state == "waiting"
}

// wantAnim: a shown row (or the detail's loop) is running, needs you or waits.
func (m Model) wantAnim() bool {
	for _, l := range m.visible() {
		if animated(l.State) {
			return true
		}
	}
	if l, _, ok := m.shownLoop(); ok && animated(l.State) {
		return true
	}
	return m.view != "log" && m.buildsAnim()
}

// animIcon is the state glyph of this frame; it is one column wide in every frame.
func animIcon(state string, frame int) string {
	if state == "running" {
		return spinFrames[(frame/spinPeriod)%len(spinFrames)]
	}
	return cli.Icon(state)
}

// animStyle is the style of the state glyph in this frame.
func animStyle(state string, frame int) lipgloss.Style {
	st := stateColor(state).Bold(true)
	switch state {
	case "needs-you":
		if (frame/alertPeriod)%2 == 1 {
			st = stateColor(state).Faint(true)
		}
	case "waiting":
		if (frame/waitPeriod)%2 == 1 {
			st = st.Faint(true)
		}
	}
	return st
}

// chipFaint is whether a working stage word is in its faint half.
func chipFaint(frame int) bool { return (frame/chipPeriod)%2 == 1 }

// animate keeps exactly one tick running while something moves.
func (m Model) animate() (Model, tea.Cmd) {
	if m.wantAnim() && !m.ticking {
		m.ticking = true
		return m, animTick()
	}
	return m, nil
}
