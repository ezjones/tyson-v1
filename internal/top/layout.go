package top

import (
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

// wideMin is the width from which the list and the detail show side by side.
const wideMin = 120

func (m Model) wide() bool { return m.width >= wideMin }

// leftWidth is the list pane's width when wide: 55 %, or where the divider was dragged.
func (m Model) leftWidth() int {
	if m.splitPm > 0 {
		return (m.width*m.splitPm + 500) / 1000
	}
	return m.width * 55 / 100
}

// padTo cuts s to w columns and pads it with spaces to exactly w.
func padTo(s string, w int) string {
	if w <= 0 {
		return ""
	}
	s = ansi.Truncate(s, w, "")
	return s + strings.Repeat(" ", max(0, w-lipgloss.Width(s)))
}

// screen is the whole screen, one string per line (not yet clipped to the size).
func (m Model) screen() []string {
	switch {
	case m.view == "log":
		return m.logView()
	case m.wide():
		return m.splitView()
	case m.view == "detail":
		return m.narrowDetail()
	}
	return m.listView()
}

// splitView is the list on the left, the divider, and the detail on the right.
func (m Model) splitView() []string {
	lw := m.leftWidth()
	rw := m.width - lw - 1
	lm := m
	lm.width = lw
	left := lm.listView()
	h := m.height
	if h <= 0 {
		h = len(left)
	}
	right := m.detailLayout(rw, h).lines
	out := make([]string, h)
	for i := range out {
		l, r := "", ""
		if i < len(left) {
			l = left[i]
		}
		if i < len(right) {
			r = right[i]
		}
		out[i] = padTo(l, lw) + styleDim.Render("│") + ansi.Truncate(r, rw, "")
	}
	return out
}

// narrowDetail is the detail alone, under a back line.
func (m Model) narrowDetail() []string {
	h := m.height
	if h <= 0 {
		h = 40
	}
	back := styleDim.Render("‹ Esc: back to the list   [ ]: step")
	return append([]string{back}, m.detailLayout(m.width, h-1).lines...)
}

// mouse routes a click or wheel to the pane under it.
func (m Model) mouse(msg tea.Msg) (Model, tea.Cmd) {
	click, isClick := msg.(tea.MouseClickMsg)
	if m.view == "log" {
		return m.logMouse(msg), nil
	}
	if !isClick {
		if m.view == "detail" && !m.wide() {
			return m, nil
		}
		return m.handleMouse(msg), nil
	}
	mo := click.Mouse()
	if mo.Button != tea.MouseLeft {
		return m, nil
	}
	if dm, ok := m.startDrag(mo); ok {
		return dm, nil
	}
	if (m.wide() && mo.X < m.leftWidth()) || (!m.wide() && m.view != "detail") {
		if r, ok := m.buildAt(mo.Y); ok {
			return m.openBuild(r)
		}
	}
	switch {
	case m.wide() && mo.X > m.leftWidth():
		return m.clickDetail(mo.X-m.leftWidth()-1, mo.Y, m.width-m.leftWidth()-1)
	case m.wide():
		return m.handleMouse(msg), nil
	case m.view == "detail":
		if mo.Y == 0 {
			m.view = "list"
			return m, nil
		}
		return m.clickDetail(mo.X, mo.Y-1, m.width)
	}
	return m.handleMouse(msg), nil
}

// clickDetail handles a click at (x, y) inside the detail pane.
func (m Model) clickDetail(x, y, w int) (Model, tea.Cmd) {
	h := m.height
	if h <= 0 {
		h = 40
	}
	dl := m.detailLayout(w, h)
	if y != dl.chipY {
		return m, nil
	}
	for _, z := range dl.zones {
		if x >= z.x0 && x < z.x1 {
			n, _ := strconv.Atoi(z.id)
			return m.pickStep(n)
		}
	}
	return m, nil
}
