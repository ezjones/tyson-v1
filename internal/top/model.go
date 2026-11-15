// Package top is `tyson top`: the full-screen terminal dashboard. It is a
// hub client; it only reads the hub through internal/cli.
package top

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/ezjones/tyson-loop/internal/cli"
	"github.com/ezjones/tyson-loop/internal/model"
)

// Options configure the dashboard. Task 4 adds fields.
type Options struct{}

// Health is /api/health.
type Health struct {
	OK      bool   `json:"ok"`
	Repos   int    `json:"repos"`
	Loops   int    `json:"loops"`
	Up      string `json:"up"`
	Tailnet string `json:"tailnet"`
}

// Detail is /api/loops/{id}.
type Detail struct {
	model.Loop
	Issue struct {
		Title string `json:"title"`
	} `json:"issue"`
	Feed [][4]string `json:"feed"`
}

type (
	loopsMsg []model.Loop
	loopMsg  struct {
		ID   string
		Loop *model.Loop
	}
	stepMsg struct {
		ID    string
		Steps []model.Step
	}
	logMsg        cli.Entry
	logsMsg       []cli.Entry
	detailMsg     Detail
	healthMsg     Health
	hubDownMsg    struct{ err error }
	retryMsg      struct{}
	followDoneMsg struct{ err error }
)

// Model is the Bubble Tea model.
type Model struct {
	c           cli.Client
	ctx         context.Context
	cancel      context.CancelFunc
	events      chan tea.Msg
	loops       []model.Loop
	selected    string
	detailID    string
	detail      *Detail
	entries     []cli.Entry
	view        string // list, detail or log
	width       int
	height      int
	errLine     string
	stateFilter string
	health      Health
	// following: a follower goroutine is running (until its followDoneMsg).
	following bool
	// retrying: a retry timer is pending.
	retrying bool
}

// New returns the model. Init starts the data commands and the follower.
func New(c cli.Client, o Options) Model {
	ctx, cancel := context.WithCancel(context.Background())
	return Model{c: c, ctx: ctx, cancel: cancel, events: make(chan tea.Msg, 64), view: "list", following: true}
}

// Run runs the dashboard until the user quits.
func Run(c cli.Client, o Options) error {
	m := New(c, o)
	defer m.cancel()
	_, err := tea.NewProgram(m).Run()
	return err
}

func (m Model) fetchAll() tea.Cmd {
	cmds := []tea.Cmd{fetchLoops(m.ctx, m.c), fetchLog(m.ctx, m.c), fetchHealth(m.ctx, m.c)}
	if m.detailID != "" {
		cmds = append(cmds, fetchDetail(m.ctx, m.c, m.detailID))
	}
	return tea.Batch(cmds...)
}

func (m Model) Init() tea.Cmd {
	return tea.Batch(m.fetchAll(), startFollower(m.ctx, m.c, m.events), waitEvent(m.events))
}

func (m Model) indexOf(id string) int {
	for i, l := range m.loops {
		if l.ID == id {
			return i
		}
	}
	return -1
}

// fixSelection keeps the selected loop by id; if it is gone the loop now at its
// old place (clamped) is selected, and the first loop when nothing was.
func (m Model) fixSelection(oldIdx int) Model {
	switch {
	case len(m.loops) == 0:
		m.selected = ""
	case m.indexOf(m.selected) >= 0:
	case oldIdx < 0:
		m.selected = m.loops[0].ID
	default:
		if oldIdx >= len(m.loops) {
			oldIdx = len(m.loops) - 1
		}
		m.selected = m.loops[oldIdx].ID
	}
	return m
}

// mergeEntries adds the entries of in that m.entries lacks, in time order
// (stable), keeping the last logLimit.
func mergeEntries(have, in []cli.Entry) []cli.Entry {
	seen := make(map[cli.Entry]struct{}, len(have)+len(in))
	for _, e := range have {
		seen[e] = struct{}{}
	}
	out := append([]cli.Entry(nil), have...)
	for _, e := range in {
		if _, ok := seen[e]; ok {
			continue
		}
		seen[e] = struct{}{}
		out = append(out, e)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].At < out[j].At })
	if len(out) > logLimit {
		out = out[len(out)-logLimit:]
	}
	return out
}

func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case streamMsg:
		nm, cmd := m.Update(msg.msg)
		return nm, tea.Batch(cmd, waitEvent(m.events))
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
	case tea.KeyPressMsg:
		switch msg.String() {
		case "q", "ctrl+c":
			m.cancel()
			return m, tea.Quit
		}
	case loopsMsg:
		old := m.indexOf(m.selected)
		m.loops = append([]model.Loop(nil), msg...)
		m.errLine = ""
		return m.fixSelection(old), nil
	case loopMsg:
		old := m.indexOf(m.selected)
		loops := append([]model.Loop(nil), m.loops...)
		i := m.indexOf(msg.ID)
		switch {
		case msg.Loop == nil && i >= 0:
			loops = append(loops[:i], loops[i+1:]...)
		case msg.Loop == nil:
		case i >= 0:
			// The step list comes from step events; keep it if the event has none.
			l := *msg.Loop
			if l.Steps == nil {
				l.Steps = loops[i].Steps
			}
			loops[i] = l
		default:
			loops = append(loops, *msg.Loop)
		}
		m.loops = loops
		m = m.fixSelection(old)
		if msg.Loop != nil && msg.ID == m.detailID {
			return m, fetchDetail(m.ctx, m.c, msg.ID)
		}
	case stepMsg:
		if i := m.indexOf(msg.ID); i >= 0 {
			loops := append([]model.Loop(nil), m.loops...)
			loops[i].Steps = msg.Steps
			m.loops = loops
		}
	case logMsg:
		m.entries = mergeEntries(m.entries, []cli.Entry{cli.Entry(msg)})
	case logsMsg:
		m.entries = mergeEntries(m.entries, msg)
		m.errLine = ""
	case detailMsg:
		if d := Detail(msg); d.ID == m.detailID {
			m.detail = &d
		}
	case healthMsg:
		m.health = Health(msg)
		m.errLine = ""
	case hubDownMsg:
		m.errLine = msg.err.Error()
		if !m.retrying {
			m.retrying = true
			return m, retryAfter()
		}
	case followDoneMsg:
		m.following = false
		if m.ctx.Err() != nil {
			return m, nil
		}
		if msg.err != nil {
			m.errLine = msg.err.Error()
		} else {
			m.errLine = "hub event stream ended"
		}
		if !m.retrying {
			m.retrying = true
			return m, retryAfter()
		}
	case retryMsg:
		m.retrying = false
		cmds := []tea.Cmd{m.fetchAll()}
		if !m.following {
			m.following = true
			cmds = append(cmds, startFollower(m.ctx, m.c, m.events))
		}
		return m, tea.Batch(cmds...)
	}
	return m, nil
}

func (m Model) clip(s string) string {
	if m.width > 0 {
		return ansi.Truncate(s, m.width, "…")
	}
	return s
}

func (m Model) View() tea.View {
	head := fmt.Sprintf("tyson top  %d loops", len(m.loops))
	if m.health.OK {
		head += fmt.Sprintf("  hub up %s", cli.Clean(m.health.Up))
	}
	lines := []string{m.clip(lipgloss.NewStyle().Bold(true).Render(head))}
	if m.errLine != "" {
		lines = append(lines, m.clip(cli.Clean(m.errLine)))
	}
	now := m.c.Now
	for _, l := range m.loops {
		mark := " "
		if l.ID == m.selected {
			mark = ">"
		}
		t := time.Now()
		if now != nil {
			t = now()
		}
		lines = append(lines, m.clip(fmt.Sprintf("%s%s %s · %s  %s  %s  step %d  %s  %s", mark, cli.Icon(l.State),
			cli.Clean(l.Repo), cli.Clean(l.Scope), cli.Clean(l.State), cli.Clean(l.Item), l.Step, cli.Since(t, l.Since), cli.Clean(l.ID))))
	}
	if m.height > 0 && len(lines) > m.height {
		lines = lines[:m.height]
	}
	v := tea.NewView(strings.Join(lines, "\n"))
	v.AltScreen = true
	v.MouseMode = tea.MouseModeCellMotion
	return v
}
