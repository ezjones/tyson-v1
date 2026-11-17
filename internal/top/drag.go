package top

import tea "charm.land/bubbletea/v2"

// The panes' dividers can be dragged with the mouse: the Builds title line up
// and down, and (wide) the │ between the list and the detail left and right.
// The sizes last until tyson top quits.

const (
	dragBuilds = "builds"
	dragSplit  = "split"

	// The list pane's width in ‰ (per mille, so the │ lands under the pointer).
	splitMinPm = 250
	splitMaxPm = 800
)

// startDrag begins a drag when a left press lands on a divider.
func (m Model) startDrag(mo tea.Mouse) (Model, bool) {
	if m.view == "log" || mo.Button != tea.MouseLeft {
		return m, false
	}
	switch {
	case m.wide() && mo.X == m.leftWidth():
		m.drag = dragSplit
	case (m.wide() && mo.X < m.leftWidth()) || (!m.wide() && m.view != "detail"):
		if t := m.buildsTop(); t < 0 || mo.Y != t {
			return m, false
		}
		m.drag = dragBuilds
	default:
		return m, false
	}
	return m, true
}

// dragTo moves the divider being dragged to the pointer.
func (m Model) dragTo(mo tea.Mouse) Model {
	switch m.drag {
	case dragBuilds:
		avail := m.height - m.headerHeight()
		m.buildsRows = max(2, min(m.height-mo.Y, avail-2))
	case dragSplit:
		if m.width > 0 {
			m.splitPm = max(splitMinPm, min((mo.X*1000+m.width/2)/m.width, splitMaxPm))
		}
	}
	return m.refit()
}

// dragMouse handles the motion and release of a drag; ok is false when no drag runs.
func (m Model) dragMouse(msg tea.Msg) (Model, bool) {
	if m.drag == "" {
		return m, false
	}
	switch msg := msg.(type) {
	case tea.MouseMotionMsg:
		return m.dragTo(msg.Mouse()), true
	case tea.MouseReleaseMsg:
		m = m.dragTo(msg.Mouse())
		m.drag = ""
		return m, true
	}
	return m, false
}
