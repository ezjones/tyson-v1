package top

import (
	"fmt"
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/ezjones/tyson-loop/internal/cli"
	"github.com/ezjones/tyson-loop/internal/model"
)

// detailView is the rendered detail: its lines, and where the step chips are.
type detailView struct {
	lines []string
	chipY int
	zones []zone // id is the step number
}

// syncDetail points the detail at the selected loop when it is on screen.
func (m Model) syncDetail() (Model, tea.Cmd) {
	if m.selected == "" || m.selected == m.detailID || (!m.wide() && m.view != "detail") {
		return m, nil
	}
	m.detailID, m.detail, m.stepSel = m.selected, nil, 0
	return m, fetchDetailStep(m.ctx, m.c, m.selected, 0)
}

// shownLoop is the loop the detail is about, and its steps.
func (m Model) shownLoop() (l model.Loop, steps []model.Step, ok bool) {
	i := m.indexOf(m.selected)
	if i < 0 {
		return l, nil, false
	}
	l = m.loops[i]
	steps = l.Steps
	if len(steps) == 0 && m.detail != nil && m.detail.ID == l.ID {
		steps = m.detail.Steps
	}
	return l, steps, true
}

// shownStep is the index in steps of the step on screen, or -1.
func (m Model) shownStep(steps []model.Step) int {
	want := m.stepSel
	if want == 0 && m.detail != nil && m.detail.ID == m.selected {
		want = m.detail.StepN
	}
	for i, s := range steps {
		if s.N == want {
			return i
		}
	}
	return len(steps) - 1
}

// stepKey moves the shown step by d and fetches it.
func (m Model) stepKey(d int) (Model, tea.Cmd) {
	_, steps, ok := m.shownLoop()
	if !ok || len(steps) == 0 || (!m.wide() && m.view != "detail") {
		return m, nil
	}
	i := max(0, min(m.shownStep(steps)+d, len(steps)-1))
	return m.pickStep(steps[i].N)
}

// pickStep shows step n and fetches its feed.
func (m Model) pickStep(n int) (Model, tea.Cmd) {
	if n <= 0 || n == m.stepSel {
		return m, nil
	}
	m.stepSel = n
	return m, fetchDetailStep(m.ctx, m.c, m.selected, n)
}

var endGlyph = map[string]string{"ok": "✓", "sidelined": "⊘", "waits": "…", "live": "●", "cut": "✂", "blocked": "✗"}

func stepGlyph(end string) string {
	if g, ok := endGlyph[end]; ok {
		return g
	}
	return "?"
}

func agentGlyph(state string) (string, lipgloss.Style) {
	switch state {
	case "working":
		return "●", stateColor("running")
	case "done":
		return "✓", styleDim
	case "failed":
		return "✗", styleErr
	case "waiting":
		return "…", stateColor("waiting")
	}
	return "○", styleDim
}

// wrapLines wraps s to w columns, at most n lines, the last one ending in …
// when the text goes on.
func wrapLines(s string, w, n int) []string {
	if w < 1 || n < 1 || strings.TrimSpace(s) == "" {
		return nil
	}
	ls := strings.Split(ansi.Wrap(strings.Join(strings.Fields(cli.Clean(s)), " "), w, ""), "\n")
	if len(ls) > n {
		ls = ls[:n]
		ls[n-1] = ansi.Truncate(ls[n-1]+" …", w, "…")
	}
	return ls
}

// chipLine lays the step chips on one line w wide, scrolled so the shown one
// is visible, and returns the click zones.
func chipLine(steps []model.Step, sel, w int) (string, []zone) {
	texts := make([]string, len(steps))
	for i, s := range steps {
		texts[i] = fmt.Sprintf("%s #%d %s · %dm · $%.2f", stepGlyph(s.End), s.N, cli.Clean(s.Item), s.Mins, s.Cost)
	}
	start := 0
	for start < sel {
		used := 0
		for i := start; i <= sel; i++ {
			used += lipgloss.Width(texts[i]) + 1
		}
		if used-1 <= w {
			break
		}
		start++
	}
	var b strings.Builder
	var zs []zone
	x := 0
	for i := start; i < len(steps) && x < w; i++ {
		t := ansi.Truncate(texts[i], w-x, "…")
		tw := lipgloss.Width(t)
		st := styleDim
		if i == sel {
			st = styleBold.Background(colTab)
		} else if steps[i].End == "live" {
			st = stateColor("running")
		}
		b.WriteString(st.Render(t))
		zs = append(zs, zone{strconv.Itoa(steps[i].N), x, x + tw})
		x += tw
		if x < w {
			b.WriteString(" ")
			x++
		}
	}
	return b.String(), zs
}

// detailLayout renders the detail of the selected loop, w wide and exactly h
// lines tall (h <= 0: as tall as it is).
func (m Model) detailLayout(w, h int) detailView {
	dv := detailView{chipY: -1}
	if w < 1 {
		return dv
	}
	l, steps, ok := m.shownLoop()
	if !ok {
		dv.lines = []string{styleDim.Render(" No loop to show")}
		return dv.finish(w, h)
	}
	var d *Detail
	if m.detail != nil && m.detail.ID == l.ID {
		d = m.detail
	}
	badgeText := cli.Clean(strings.ReplaceAll(l.State, "-", " "))
	if l.State == "running" {
		badgeText = animIcon(l.State, m.frame) + " " + badgeText
	}
	badge := stateColor(l.State).Reverse(true).Bold(true).Render(" " + badgeText + " ")
	head := badge + " " + styleBold.Render(cli.Clean(l.Repo)) + styleDim.Render(" · "+cli.Clean(l.Scope))
	if l.Host != "" {
		head += " " + styleAccent.Render("builds "+cli.Clean(l.Host))
	}
	run := fmt.Sprintf("run %s · up %s · step %d · $%.2f this run", cli.Clean(l.Run), cli.Clean(l.Up), l.Step, l.Cost)
	if l.Restarts > 0 {
		run += fmt.Sprintf(" · ↻ restarted %d×", l.Restarts)
	}
	pg := l.Progress
	if d != nil && d.Progress != nil {
		pg = d.Progress
	}
	if pg != nil {
		run += fmt.Sprintf(" · plan %s · %d/%d tasks", cli.Clean(pg.Plan), pg.Done, pg.Total)
	}
	lines := []string{head, styleDim.Render(run)}
	if l.Ask != "" {
		for _, s := range wrapLines(l.Ask, w, 2) {
			lines = append(lines, styleErr.Render(s))
		}
	}
	for _, s := range wrapLines(l.Note, w, 3) {
		lines = append(lines, stateColor("waiting").Render(s))
	}
	ref, title, status := l.Item, l.Title, ""
	if d != nil {
		if d.Issue.Ref != "" {
			ref = d.Issue.Ref
		}
		if d.Issue.Title != "" {
			title = d.Issue.Title
		}
		status = d.Issue.Status
		if n := len(d.Issue.Accept); n > 0 {
			done := 0
			for _, c := range d.Issue.Accept {
				if b, _ := c[0].(bool); b {
					done++
				}
			}
			status = strings.TrimSpace(status + fmt.Sprintf(" · %d/%d done", done, n))
		}
	}
	lines = append(lines, styleAccent.Render(cli.Clean(ref))+" "+styleFg.Render(cli.Clean(title))+styleDim.Render(spaced(cli.Clean(status))))

	cur := m.shownStep(steps)
	if len(steps) > 0 {
		chip, zs := chipLine(steps, cur, w)
		dv.chipY, dv.zones = len(lines), zs
		lines = append(lines, chip)
	}

	// The feed header, and which agents and feed lines belong to the shown step.
	var agents []model.Agent
	var feed [][4]string
	have := d != nil && (len(steps) == 0 || cur < 0 || d.StepN == steps[cur].N)
	if have {
		agents, feed = d.Agents, d.Feed
	}
	lines = append(lines, styleDim.Render("INSIDE THIS STEP"))
	room := 0
	if h > 0 {
		room = h - len(lines) - 1 - 3 // the feed header and at least 3 feed lines
	} else {
		room = len(agents)
	}
	for i, a := range agents {
		if i >= room {
			break
		}
		lines = append(lines, agentRow(a, w))
	}
	if cur >= 0 && cur < len(steps) {
		s := steps[cur]
		kind := "REPLAY"
		if s.End == "live" {
			kind = "LIVE"
		}
		fh := fmt.Sprintf("%s  step %d · %s · %s", kind, s.N, cli.Clean(s.Item), cli.Clean(s.What))
		if s.Why != "" {
			fh += " · " + cli.Clean(s.Why)
		}
		lines = append(lines, styleDim.Render(fh))
	} else {
		lines = append(lines, styleDim.Render("FEED"))
	}
	rem := len(feed)
	if h > 0 {
		rem = max(0, h-len(lines))
	}
	if len(feed) > rem {
		feed = feed[len(feed)-rem:]
	}
	if !have && rem > 0 {
		lines = append(lines, styleDim.Render(" loading…"))
	}
	for _, f := range feed {
		lines = append(lines, styleDim.Render(cli.Clean(f[0])+" ")+roleStyle(f[1]).Render(cli.Clean(f[1]))+" "+styleDim.Render(cli.Clean(f[2]))+" "+styleFg.Render(cli.Clean(f[3])))
	}
	dv.lines = lines
	return dv.finish(w, h)
}

func spaced(s string) string {
	if s == "" {
		return ""
	}
	return "  " + s
}

// finish clips every line to w and the list to h lines (padding with blanks).
func (dv detailView) finish(w, h int) detailView {
	if h > 0 && len(dv.lines) > h {
		dv.lines = dv.lines[:h]
	}
	for i, l := range dv.lines {
		dv.lines[i] = ansi.Truncate(strings.ReplaceAll(l, "\t", " "), w, "…")
	}
	for h > 0 && len(dv.lines) < h {
		dv.lines = append(dv.lines, "")
	}
	return dv
}

// agentRow is one "inside this step" row: glyph, who, model, doing, numbers.
func agentRow(a model.Agent, w int) string {
	g, gst := agentGlyph(a.State)
	indent := ""
	if a.Under != "" {
		indent = "  "
	}
	mdl, meta := shortModel(cli.Clean(a.Model)), fmt.Sprintf("%dm · %d tools · $%.2f", a.Mins, a.Tools, a.Cost)
	if a.Kind == "process" {
		mdl, meta = "process", fmt.Sprintf("%dm", a.Mins)
	}
	pre := indent + gst.Render(g) + " " + roleStyle(a.Who).Render(fit(a.Who, 12)) + " " + styleDim.Render(fit(mdl, 8)) + " "
	dw := w - lipgloss.Width(pre) - lipgloss.Width(meta) - 1
	if dw < 1 {
		return pre + fit(a.Doing, max(0, w-lipgloss.Width(pre)))
	}
	doing := styleDim
	if a.State == "failed" {
		doing = styleErr
	}
	return pre + doing.Render(fit(a.Doing, dw)) + " " + styleDim.Render(meta)
}
