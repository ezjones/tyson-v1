package top

import (
	"fmt"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/ezjones/tyson-loop/internal/builds"
	"github.com/ezjones/tyson-loop/internal/cli"
)

// buildsMsg is /api/builds, or the data of a "builds" event.
type buildsMsg builds.Snapshot

// buildIcons are the glyphs of the run states; running spins instead.
var buildIcons = map[string]string{
	builds.StateQueued:  "…",
	builds.StateOK:      "✓",
	builds.StateFailed:  "✗",
	builds.StateStopped: "■",
}

// buildStyle is the colour of a run state.
func buildStyle(state string) lipgloss.Style {
	c := colDim
	switch state {
	case builds.StateRunning:
		c = colWorking
	case builds.StateQueued:
		c = colWait
	case builds.StateOK:
		c = colDone
	case builds.StateFailed:
		c = colBlocked
	}
	return lipgloss.NewStyle().Foreground(c)
}

func (m Model) buildIcon(state string) string {
	if state == builds.StateRunning {
		return spinFrames[(m.frame/spinPeriod)%len(spinFrames)]
	}
	if i, ok := buildIcons[state]; ok {
		return i
	}
	return buildIcons[builds.StateStopped]
}

// hasBuilds: the hub polls an org (it sent runners, runs or an error).
func (m Model) hasBuilds() bool {
	b := m.builds
	return len(b.Runners) > 0 || len(b.Active) > 0 || len(b.History) > 0 || b.Err != ""
}

// buildRuns is what the panel lists: running and queued first, then the history.
func (m Model) buildRuns() []builds.Run {
	return append(append([]builds.Run(nil), m.builds.Active...), m.builds.History...)
}

// buildsAnim: a run is running or a runner is busy (their glyphs spin).
func (m Model) buildsAnim() bool {
	for _, r := range m.builds.Active {
		if r.State == builds.StateRunning {
			return true
		}
	}
	for _, r := range m.builds.Runners {
		if r.Online && r.Busy {
			return true
		}
	}
	return false
}

// buildsNeed is the panel's height with every run shown.
func (m Model) buildsNeed() int {
	if !m.hasBuilds() {
		return 0
	}
	n := 1 + max(1, len(m.buildRuns()))
	if m.builds.Err != "" {
		n++
	}
	return n
}

// buildsHeight is the rows the panel takes at the bottom of the list: at most
// 40 % of the room under the header (3 rows at least), or the height its title
// line was dragged to, and never the last two rows the loops need for one row.
// 0: no panel.
func (m Model) buildsHeight() int {
	need := m.buildsNeed()
	if need == 0 || m.height <= 0 {
		return need
	}
	avail := m.height - m.headerHeight()
	h := min(need, max(3, avail*2/5), avail-2)
	if m.buildsRows > 0 { // dragged: that height, while it fits
		h = min(m.buildsRows, avail-2)
	}
	if h < 2 {
		return 0
	}
	return h
}

// buildsTop is the screen row the panel starts at (-1: no panel or no height).
func (m Model) buildsTop() int {
	bh := m.buildsHeight()
	if bh == 0 || m.height <= 0 {
		return -1
	}
	return m.height - bh
}

// ago is a short duration: 42s, 3m, 2h, 1d.
func ago(d time.Duration) string {
	switch {
	case d < 0:
		d = 0
		fallthrough
	case d < time.Minute:
		return fmt.Sprintf("%ds", int(d.Seconds()))
	case d < time.Hour:
		return fmt.Sprintf("%dm", int(d.Minutes()))
	case d < 48*time.Hour:
		return fmt.Sprintf("%dh", int(d.Hours()))
	}
	return fmt.Sprintf("%dd", int(d.Hours()/24))
}

// buildWhen is a run's time cell, as the web page's: running counts from the
// start, queued from creation, a finished run is its length and how long ago.
func buildWhen(r builds.Run, now time.Time) string {
	ms := func(t int64) time.Time { return time.UnixMilli(t) }
	switch r.State {
	case builds.StateRunning:
		since := r.Started
		if since == 0 {
			since = r.Created
		}
		if since == 0 {
			return ""
		}
		return ago(now.Sub(ms(since)))
	case builds.StateQueued:
		if r.Created == 0 {
			return "queued"
		}
		return "queued " + ago(now.Sub(ms(r.Created)))
	}
	var parts []string
	if r.Started > 0 && r.Updated >= r.Started {
		parts = append(parts, ago(ms(r.Updated).Sub(ms(r.Started))))
	}
	if r.Updated > 0 {
		parts = append(parts, ago(now.Sub(ms(r.Updated)))+" ago")
	}
	return strings.Join(parts, " · ")
}

// runnerChip is one runner: its name and state, as the web page's chip.
func (m Model) runnerChip(r builds.RunnerInfo) string {
	st, text := styleDim, "offline"
	switch {
	case r.Online && r.Switch && r.Draining:
		st, text = stateColor("waiting"), "off after this job"
	case r.Online && r.Busy:
		st, text = stateColor("running"), spinFrames[(m.frame/spinPeriod)%len(spinFrames)]+" busy"
	case r.Online:
		st, text = stateColor("done"), "idle"
	}
	s := styleBold.Render(cli.Clean(r.Name)) + " " + st.Render(text)
	if r.Switch && r.Err != "" {
		s += " " + styleErr.Render(cli.Clean(r.Err))
	}
	return s
}

// buildRow is one run on one line: glyph, repo, workflow, branch, title,
// runner, and the time right-aligned in aw columns.
func (m Model) buildRow(r builds.Run, now time.Time, aw int) string {
	w := m.width
	if w <= 0 {
		w = 100
	}
	when := buildWhen(r, now)
	glyph := 2
	rw, fw, bw, nw := min(16, max(1, w/6)), min(14, w/8), min(14, w/8), min(8, w/12)
	if w < 60 {
		bw, nw = 0, 0
	}
	runner := r.Runner
	if runner == "" {
		runner = "—"
	}
	cells := []seg{
		{m.buildIcon(r.State) + " ", glyph, buildStyle(r.State).Bold(true)},
		{r.Repo, rw, styleBold}, {" ", 1, styleDim},
		{r.Workflow, fw, styleAccent}, {" ", 1, styleDim},
	}
	if bw > 0 {
		cells = append(cells, seg{r.Branch, bw, styleDim}, seg{" ", 1, styleDim})
	}
	used := glyph + rw + 1 + fw + 1
	if bw > 0 {
		used += bw + 1
	}
	tail := aw
	if nw > 0 {
		tail += nw + 1
	}
	if tw := w - used - tail - 1; tw > 0 {
		cells = append(cells, seg{r.Title, tw, styleFg}, seg{" ", 1, styleDim})
	}
	if nw > 0 {
		cells = append(cells, seg{runner, nw, styleDim}, seg{" ", 1, styleDim})
	}
	if aw > 0 {
		cells = append(cells, seg{when, aw, styleDim.Align(lipgloss.Right)})
	}
	return rowLine(false, 0, cells...)
}

// buildsLines is the panel in h rows: the title with the runner chips, the
// poll error, then the runs (as many as fit).
func (m Model) buildsLines(h int) []string {
	head := styleTabOn.Render(" Builds ")
	var chips []string
	for _, r := range m.builds.Runners {
		chips = append(chips, m.runnerChip(r))
	}
	if len(chips) > 0 {
		head += "  " + strings.Join(chips, styleDim.Render("  ·  "))
	}
	out := []string{head}
	if m.builds.Err != "" {
		out = append(out, styleErr.Render(" "+cli.Clean(m.builds.Err)))
	}
	runs := m.buildRuns()
	if len(runs) == 0 {
		out = append(out, styleDim.Render(" no builds"))
	}
	now := m.now()
	shown := runs[:min(len(runs), max(0, h-len(out)))]
	aw := 0 // one time column for every shown row
	for _, r := range shown {
		aw = max(aw, min(lipgloss.Width(buildWhen(r, now)), 16))
	}
	for _, r := range shown {
		out = append(out, m.buildRow(r, now, aw))
	}
	if len(out) > h {
		out = out[:h]
	}
	return out
}

// buildAt is the run on screen row y of the list pane, if any.
func (m Model) buildAt(y int) (builds.Run, bool) {
	top := m.buildsTop()
	if top < 0 || y <= top {
		return builds.Run{}, false
	}
	i := y - top - 1
	if m.builds.Err != "" {
		i--
	}
	runs := m.buildRuns()
	if i < 0 || i >= len(runs) {
		return builds.Run{}, false
	}
	return runs[i], true
}

// openBuild opens a run's GitHub page.
func (m Model) openBuild(r builds.Run) (Model, tea.Cmd) {
	u := r.URL
	if !strings.HasPrefix(u, "https://") && !strings.HasPrefix(u, "http://") {
		m.status = "no link for this build"
		return m, nil
	}
	return m.openURL(u)
}
