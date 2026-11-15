package top

import (
	"fmt"
	"sort"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/ezjones/tyson-loop/internal/cli"
)

const logHeader = 3

// logRows is how many log lines the screen holds.
func (m Model) logRows() int {
	if m.height <= 0 {
		return len(m.entries) + len(m.repos())
	}
	return max(1, m.height-logHeader)
}

func entryText(e cli.Entry) (who, text string) {
	who, text = e.Who, e.Text
	if e.Marker != "" {
		who = "step"
		text = fmt.Sprintf("%d %s %s", e.Step, e.Marker, e.Item)
		if e.What != "" {
			text += " " + e.What
		}
	}
	return cli.Clean(who), cli.Clean(text)
}

// logLines is the whole merged log as lines w wide, oldest first; by project
// it is grouped under one heading per repo.
func (m Model) logLines(w int) []string {
	es := append([]cli.Entry(nil), m.entries...)
	if m.byProject {
		sort.SliceStable(es, func(i, j int) bool { return es[i].Repo < es[j].Repo })
	}
	var out []string
	last := "\x00"
	for _, e := range es {
		who, text := entryText(e)
		at := styleDim.Render(time.UnixMilli(e.At).Local().Format("15:04:05") + " ")
		var line string
		if m.byProject {
			if e.Repo != last {
				last = e.Repo
				out = append(out, ansi.Truncate(styleBold.Render("── "+cli.Clean(e.Repo)), w, "…"))
			}
			line = at + roleStyle(who).Render(who) + " " + styleFg.Render(text)
		} else {
			line = at + styleDim.Render(cli.Clean(e.Repo)+" ") + roleStyle(who).Render(who) + " " + styleFg.Render(text)
		}
		out = append(out, ansi.Truncate(strings.ReplaceAll(line, "\t", " "), w, "…"))
	}
	return out
}

// logLineCount is len(logLines) without rendering them.
func (m Model) logLineCount() int {
	n := len(m.entries)
	if m.byProject {
		seen := map[string]bool{}
		for _, e := range m.entries {
			seen[e.Repo] = true
		}
		n += len(seen)
	}
	return n
}

func (m Model) maxLogOff() int {
	return max(0, m.logLineCount()-m.logRows())
}

// clampLog keeps the scroll inside the log.
func (m Model) clampLog() Model {
	if m.logOff > 0 {
		m.logOff = max(0, min(m.logOff, m.maxLogOff()))
	}
	return m
}

// logView is the log screen: a header, then the newest lines that fit, oldest
// at the top; scrolled up, it stays put as entries arrive.
func (m Model) logView() []string {
	h := m.header()
	mode := "mixed (m: by project)"
	if m.byProject {
		mode = "by project (m: mixed)"
	}
	pos := "following"
	if m.logOff > 0 {
		pos = "scrolled up (G: latest)"
	}
	lines := []string{h[0], h[2], styleDim.Render(mode + " · " + pos + " · Esc: loops")}
	all := m.logLines(max(1, m.width))
	rows := m.logRows()
	end := len(all) - max(0, min(m.logOff, max(0, len(all)-rows)))
	start := max(0, end-rows)
	return append(lines, all[start:end]...)
}

// logKey handles a key in the log view.
func (m Model) logKey(s string) Model {
	switch s {
	case "q":
		m.cancel()
	case "esc", "l":
		m.view = "list"
	case "m":
		m.byProject = !m.byProject
		m.logOff = 0
	case "k", "up":
		m.logOff++
	case "j", "down":
		m.logOff--
	case "pgup":
		m.logOff += m.logRows()
	case "pgdown":
		m.logOff -= m.logRows()
	case "g", "home":
		m.logOff = m.maxLogOff()
	case "G", "end":
		m.logOff = 0
	}
	m.logOff = max(0, m.logOff)
	return m.clampLog()
}

// logMouse handles a click on the tabs or the wheel in the log view.
func (m Model) logMouse(msg tea.Msg) Model {
	switch msg := msg.(type) {
	case tea.MouseWheelMsg:
		d := 3
		if msg.Mouse().Button == tea.MouseWheelDown {
			d = -3
		}
		m.logOff = max(0, m.logOff+d)
		return m.clampLog()
	case tea.MouseClickMsg:
		if mo := msg.Mouse(); mo.Button == tea.MouseLeft && mo.Y == 0 {
			for _, z := range m.tabZones() {
				if mo.X >= z.x0 && mo.X < z.x1 {
					m.view = z.id
				}
			}
		}
	}
	return m
}
