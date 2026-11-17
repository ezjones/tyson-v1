package top

import (
	"fmt"
	"github.com/ezjones/tyson-loop/internal/palette"
	"sort"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/ezjones/tyson-loop/internal/cli"
	"github.com/ezjones/tyson-loop/internal/model"
)

// groupOrder is the order loops are listed in.
var groupOrder = []string{"needs-you", "running", "waiting", "crashed", "stopped", "done"}

// filterCycle is what Tab steps through: all, then each header count.
var filterCycle = []string{"", "needs-you", "running", "waiting", "crashed", "done"}

type chipDef struct{ id, label string }

var chips = []chipDef{{"needs-you", "need you"}, {"running", "running"}, {"waiting", "waiting"}, {"crashed", "crashed"}, {"done", "done"}}

// groupOf is the header count a state belongs to (stopped counts as done).
func groupOf(state string) string {
	if state == "stopped" {
		return "done"
	}
	return state
}

func rank(state string) int {
	for i, g := range groupOrder {
		if g == state {
			return i
		}
	}
	return len(groupOrder)
}

// matches reports whether l passes the state, repo and text filters.
func (m Model) matches(l model.Loop) bool {
	if m.stateFilter != "" && groupOf(l.State) != m.stateFilter {
		return false
	}
	if m.repoFilter != "" && l.Repo != m.repoFilter {
		return false
	}
	if q := strings.ToLower(strings.TrimSpace(m.query)); q != "" {
		for _, f := range []string{l.Repo, l.Scope, l.Item, l.Title, l.Phase} {
			if strings.Contains(strings.ToLower(f), q) {
				return true
			}
		}
		return false
	}
	return true
}

// visible is the loops the filters let through, in group order.
func (m Model) visible() []model.Loop {
	var out []model.Loop
	for _, l := range m.loops {
		if m.matches(l) {
			out = append(out, l)
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return rank(out[i].State) < rank(out[j].State) })
	return out
}

func (m Model) repos() []string {
	seen := map[string]bool{}
	var out []string
	for _, l := range m.loops {
		if !seen[l.Repo] {
			seen[l.Repo] = true
			out = append(out, l.Repo)
		}
	}
	sort.Strings(out)
	return out
}

func (m Model) hasQuery() bool { return m.querying || m.query != "" }

func (m Model) headerHeight() int {
	if m.hasQuery() {
		return 4
	}
	return 3
}

// capacity is how many two-line rows fit under the header.
func (m Model) capacity(n int) int {
	if m.height <= 0 {
		return n
	}
	return max(1, (m.height-m.headerHeight()-m.buildsHeight())/2)
}

// topRow is the scroll offset, clamped to the list.
func (m Model) topRow(n int) int {
	return max(0, min(m.top, n-m.capacity(n)))
}

// refit keeps the selection inside the filtered list and the scroll in range.
func (m Model) refit() Model {
	v := m.visible()
	idx := indexIn(v, m.selected)
	if idx < 0 && len(v) > 0 {
		m.selected, idx = v[0].ID, 0
	}
	return m.reveal(idx, len(v))
}

func indexIn(v []model.Loop, id string) int {
	for i, l := range v {
		if l.ID == id {
			return i
		}
	}
	return -1
}

// reveal scrolls so row idx is on screen.
func (m Model) reveal(idx, n int) Model {
	c := m.capacity(n)
	m.top = m.topRow(n)
	if idx >= 0 && idx < m.top {
		m.top = idx
	}
	if idx >= m.top+c {
		m.top = idx - c + 1
	}
	return m
}

// move selects the row at index i of the visible list (clamped).
func (m Model) move(v []model.Loop, i int) Model {
	if len(v) == 0 {
		return m
	}
	i = max(0, min(i, len(v)-1))
	m.selected = v[i].ID
	return m.reveal(i, len(v))
}

func cycle(list []string, cur string, back bool) string {
	i := 0
	for j, s := range list {
		if s == cur {
			i = j
		}
	}
	if back {
		i += len(list) - 1
	} else {
		i++
	}
	return list[i%len(list)]
}

func (m Model) handleKey(msg tea.KeyPressMsg) (Model, tea.Cmd) {
	s := msg.String()
	if s == "ctrl+c" {
		m.cancel()
		return m, tea.Quit
	}
	if m.querying {
		switch s {
		case "esc":
			return m.clearQuery().refit(), nil
		case "enter":
			m.querying = false
			m.input.Blur()
			return m.refit(), nil
		}
		var cmd tea.Cmd
		m.input, cmd = m.input.Update(msg)
		m.query = m.input.Value()
		return m.refit(), cmd
	}
	if m.confirm != nil {
		return m.answerConfirm(s), nil
	}
	if m.help {
		m.help = false
		return m, nil
	}
	m.status = ""
	switch s {
	case "q":
		m.cancel()
		return m, tea.Quit
	case "?":
		m.help = true
		return m, nil
	case "r":
		return m, m.fetchAll()
	case "w":
		return m.openPage()
	}
	if m.view == "log" {
		return m.logKey(s), nil
	}
	switch s {
	case "a":
		return m.attach()
	case "s":
		return m.askStop(), nil
	}
	v := m.visible()
	idx := max(0, indexIn(v, m.selected))
	switch s {
	case "q":
		m.cancel()
		return m, tea.Quit
	case "enter":
		if !m.wide() && len(v) > 0 {
			m.view = "detail"
		}
		return m, nil
	case "l":
		m.view = "log"
		return m, nil
	case "[":
		return m.stepKey(-1)
	case "]":
		return m.stepKey(1)
	case "esc":
		if m.view == "detail" {
			m.view = "list"
			return m, nil
		}
		return m.clearQuery().refit(), nil
	case "/":
		m.querying = true
		cmd := m.input.Focus()
		return m.refit(), cmd
	case "tab", "shift+tab":
		m.stateFilter = cycle(filterCycle, m.stateFilter, s == "shift+tab")
		return m.refit(), nil
	case "R":
		m.repoFilter = cycle(append([]string{""}, m.repos()...), m.repoFilter, false)
		return m.refit(), nil
	case "j", "down":
		return m.move(v, idx+1), nil
	case "k", "up":
		return m.move(v, idx-1), nil
	case "g", "home":
		return m.move(v, 0), nil
	case "G", "end":
		return m.move(v, len(v)-1), nil
	case "pgdown":
		return m.move(v, idx+m.capacity(len(v))), nil
	case "pgup":
		return m.move(v, idx-m.capacity(len(v))), nil
	}
	return m, nil
}

func (m Model) clearQuery() Model {
	m.querying = false
	m.input.Blur()
	m.input.Reset()
	m.query = ""
	return m
}

func (m Model) handleMouse(msg tea.Msg) Model {
	var mouse tea.Mouse
	switch msg := msg.(type) {
	case tea.MouseClickMsg:
		mouse = msg.Mouse()
	case tea.MouseWheelMsg:
		mouse = msg.Mouse()
	}
	v := m.visible()
	switch mouse.Button {
	case tea.MouseWheelUp, tea.MouseWheelDown:
		d := 3
		if mouse.Button == tea.MouseWheelUp {
			d = -3
		}
		m.top = max(0, min(m.topRow(len(v))+d, len(v)-m.capacity(len(v))))
	case tea.MouseLeft:
		switch {
		case mouse.Y == 0:
			for _, z := range m.tabZones() {
				if mouse.X >= z.x0 && mouse.X < z.x1 {
					m.view = z.id
				}
			}
		case mouse.Y == 1:
			for _, z := range m.chipZones() {
				if mouse.X >= z.x0 && mouse.X < z.x1 {
					if m.stateFilter == z.id {
						m.stateFilter = ""
					} else {
						m.stateFilter = z.id
					}
					return m.refit()
				}
			}
		case m.buildsTop() >= 0 && mouse.Y >= m.buildsTop():
		case mouse.Y >= m.headerHeight():
			if i := m.topRow(len(v)) + (mouse.Y-m.headerHeight())/2; i < len(v) {
				m.selected = v[i].ID
			}
		}
	}
	return m
}

// zone is the columns [x0, x1) of a header item that a click lands on.
type zone struct {
	id     string
	x0, x1 int
}

func (m Model) counts() map[string]int {
	c := map[string]int{}
	for _, l := range m.loops {
		c[groupOf(l.State)]++
	}
	return c
}

const chipSep = " · "

func (m Model) chipTexts() []string {
	c := m.counts()
	out := make([]string, len(chips))
	for i, ch := range chips {
		out[i] = fmt.Sprintf("%d %s", c[ch.id], ch.label)
	}
	return out
}

func (m Model) chipZones() []zone {
	var zs []zone
	x := 0
	for i, t := range m.chipTexts() {
		w := lipgloss.Width(t)
		zs = append(zs, zone{chips[i].id, x, x + w})
		x += w + lipgloss.Width(chipSep)
	}
	return zs
}

var tabs = []struct{ id, label string }{{"list", " Loops "}, {"log", " Log "}}

func (m Model) tabZones() []zone {
	var zs []zone
	x := 0
	for _, t := range tabs {
		w := lipgloss.Width(t.label)
		zs = append(zs, zone{t.id, x, x + w})
		x += w + 1
	}
	return zs
}

func (m Model) now() time.Time {
	if m.c.Now != nil {
		return m.c.Now()
	}
	return time.Now()
}

// header is the tab line, the count chips, the hub line and the query line.
func (m Model) header() []string {
	var tabLine []string
	for _, t := range tabs {
		st := styleTab
		if (t.id == "log") == (m.view == "log") {
			st = styleTabOn
		}
		tabLine = append(tabLine, st.Render(t.label))
	}
	l0 := strings.Join(tabLine, " ")
	var fs []string
	if m.stateFilter != "" {
		fs = append(fs, m.stateFilter)
	}
	if m.repoFilter != "" {
		fs = append(fs, "repo "+cli.Clean(m.repoFilter))
	}
	if len(fs) > 0 {
		l0 += styleDim.Render("  filter: " + strings.Join(fs, " · ") + " (Tab: next)")
	}

	var cs []string
	for i, t := range m.chipTexts() {
		st := styleDim
		switch {
		case m.stateFilter == chips[i].id:
			st = stateColor(chips[i].id).Bold(true).Underline(true)
		case chips[i].id == "needs-you" || chips[i].id == "running":
			st = stateColor(chips[i].id)
		}
		cs = append(cs, st.Render(t))
	}
	l1 := strings.Join(cs, styleDim.Render(chipSep))

	var l2 string
	switch {
	case m.errLine != "":
		l2 = styleErr.Render(cli.Clean(m.errLine))
	case m.health.OK:
		h := fmt.Sprintf("hub: up %s · %d repos · %d loops", cli.Clean(m.health.Up), m.health.Repos, m.health.Loops)
		if m.health.Tailnet != "" {
			h += " · " + cli.Clean(m.health.Tailnet)
		}
		l2 = styleDim.Render(h)
	default:
		l2 = styleDim.Render("hub: connecting…")
	}
	out := []string{l0, l1, l2}
	if m.hasQuery() {
		out = append(out, m.input.View())
	}
	return out
}

// stage is who the loop is waiting on or working with, as the herdr view's stage cell.
func stage(l model.Loop) (string, lipgloss.Style) {
	sc := stateColor(l.State)
	if l.Stage != nil {
		if l.Stage.Working {
			sc = roleStyle(l.Stage.Who)
			if palette.Role[l.Stage.Who] == "" {
				sc = stateColor("running")
			}
		}
		return l.Stage.Who, sc
	}
	switch l.State {
	case "needs-you":
		return "you", sc
	case "waiting":
		return "idle", sc
	case "done":
		return "ready to land", sc
	case "crashed":
		return "crashed", sc
	case "stopped":
		return "stopped", sc
	}
	return "coordinator", stateColor("running")
}

// fit cuts s to w columns with an ellipsis and pads it to w.
func fit(s string, w int) string {
	if w <= 0 {
		return ""
	}
	s = ansi.Truncate(strings.ReplaceAll(cli.Clean(s), "\t", " "), w, "…")
	return s + strings.Repeat(" ", max(0, w-lipgloss.Width(s)))
}

// seg is one cell of a row: its text, the width it gets and its style.
type seg struct {
	s  string
	w  int
	st lipgloss.Style
}

// rowLine joins cells into one line exactly width wide (when width > 0).
func rowLine(sel bool, width int, segs ...seg) string {
	var b strings.Builder
	used := 0
	for _, g := range segs {
		if g.w <= 0 {
			continue
		}
		st := g.st
		if sel {
			st = st.Background(colSel)
		}
		b.WriteString(st.Render(fit(g.s, g.w)))
		used += g.w
	}
	if sel && width > used {
		b.WriteString(lipgloss.NewStyle().Background(colSel).Render(strings.Repeat(" ", width-used)))
	}
	return b.String()
}

// row renders one loop as two lines.
func (m Model) row(l model.Loop, sel bool, now time.Time) [2]string {
	w := m.width
	if w <= 0 {
		w = 100
	}
	glyph, rw, sw, aw := 2, w/4, 14, 5
	if w < 60 {
		sw = 0
	}
	if w < 24 {
		aw = 0
	}
	rw = max(1, min(rw, 28))
	rest := w - glyph - rw - 1 - aw
	if sw > 0 {
		rest -= sw + 1
	}
	repo := cli.Clean(l.Repo)
	rcell := fit(repo, rw)
	scope, prog := "", ""
	if l.Progress != nil {
		prog = fmt.Sprintf("%d/%d", l.Progress.Done, l.Progress.Total)
	}
	room := rw - lipgloss.Width(repo)
	if room > 1 && (l.Scope != "" || prog != "") {
		scope = cli.Clean(cli.ShortScope(l.Scope))
		rcell = repo
		// The progress takes its columns from the scope, which is cut before the
		// title is; with less than 4 columns left for the scope it is dropped.
		if prog != "" && room-1-lipgloss.Width(prog)-1 < min(lipgloss.Width(scope), 4) {
			prog = ""
		}
	}
	who, whoSt := stage(l)
	if l.Stage != nil && l.Stage.Working && chipFaint(m.frame) {
		whoSt = whoSt.Faint(true)
	}
	segs := []seg{{animIcon(l.State, m.frame) + " ", glyph, animStyle(l.State, m.frame)}}
	if scope != "" {
		sw := room - 1
		segs = append(segs, seg{repo, lipgloss.Width(repo), styleBold}, seg{" ", 1, styleDim})
		if prog != "" {
			pst := styleDim
			if l.Progress.Total > 0 && l.Progress.Done == l.Progress.Total {
				pst = stateColor("done")
			}
			scw := min(lipgloss.Width(scope), sw-lipgloss.Width(prog)-1)
			segs = append(segs, seg{scope, scw, styleDim}, seg{" ", 1, styleDim}, seg{prog, lipgloss.Width(prog), pst},
				seg{"", sw - scw - 1 - lipgloss.Width(prog), styleDim})
		} else {
			segs = append(segs, seg{scope, sw, styleDim})
		}
		segs = append(segs, seg{" ", 1, styleDim})
	} else {
		segs = append(segs, seg{rcell, rw, styleBold}, seg{" ", 1, styleDim})
	}
	if sw > 0 {
		segs = append(segs, seg{who, sw, whoSt}, seg{" ", 1, styleDim})
	}
	item := cli.Clean(l.Item)
	if rest > 0 {
		iw := min(lipgloss.Width(item), rest)
		tw := rest - iw - 1
		segs = append(segs, seg{item, iw, styleAccent})
		if tw > 0 {
			segs = append(segs, seg{" " + l.Title, rest - iw, styleFg})
		} else {
			segs = append(segs, seg{"", rest - iw, styleFg})
		}
	}
	if aw > 0 {
		segs = append(segs, seg{cli.Since(now, l.Since), aw, styleDim.Align(lipgloss.Right)})
	}
	l1 := rowLine(sel, m.width, segs...)
	indent := w - rest - aw
	if sw == 0 && rest <= 0 {
		indent = glyph
	}
	l2 := rowLine(sel, m.width, seg{"", min(indent, w), styleDim},
		seg{fmt.Sprintf("step %d · %s", l.Step, l.Phase), max(0, w-indent), styleDim})
	return [2]string{l1, l2}
}

// listView is the whole screen for the list.
func (m Model) listView() []string {
	lines := m.header()
	v := m.visible()
	if len(v) == 0 {
		msg := "no loops"
		if len(m.loops) > 0 {
			msg = "no loops match the filters"
		}
		lines = append(lines, styleDim.Render(" "+msg))
	} else {
		now := m.now()
		top := m.topRow(len(v))
		for i := top; i < len(v) && i < top+m.capacity(len(v)); i++ {
			r := m.row(v[i], v[i].ID == m.selected, now)
			lines = append(lines, r[0], r[1])
		}
	}
	return m.withBuilds(lines)
}

// withBuilds puts the Builds panel under the loops, at the bottom of the screen.
func (m Model) withBuilds(lines []string) []string {
	bh := m.buildsHeight()
	if bh == 0 {
		return lines
	}
	if top := m.buildsTop(); top >= 0 {
		for len(lines) < top {
			lines = append(lines, "")
		}
		lines = lines[:top]
	}
	return append(lines, m.buildsLines(bh)...)
}
