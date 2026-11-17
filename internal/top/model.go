// Package top is `tyson top`: the full-screen terminal dashboard. It is a
// hub client; it only reads the hub through internal/cli.
package top

import (
	"charm.land/bubbles/v2/textinput"
	"context"
	"os/exec"
	"sort"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/ezjones/tyson-loop/internal/builds"
	"github.com/ezjones/tyson-loop/internal/cli"
	"github.com/ezjones/tyson-loop/internal/model"
)

// Options configure the dashboard.
type Options struct {
	// Attach returns the command that attaches to a loop (run in the foreground).
	Attach func(loopID string) *exec.Cmd
	// Stop creates the STOP file of the loop's run after checking that run is its current one.
	Stop func(loopID, run string) (string, error)
	// Opener is the argv prefix that opens a URL (cli.Opener); nil: none found.
	Opener []string
	// Start runs the opener argv and waits for it.
	Start func(argv []string) error
	// SizesFile keeps the dragged pane sizes between runs ("": not kept).
	SizesFile string
}

// Health is /api/health.
type Health struct {
	OK      bool   `json:"ok"`
	Repos   int    `json:"repos"`
	Loops   int    `json:"loops"`
	Up      string `json:"up"`
	Tailnet string `json:"tailnet"`
	Port    int    `json:"port"`
}

// Detail is /api/loops/{id}.
type Detail struct {
	model.Loop
	Issue struct {
		Ref    string   `json:"ref"`
		Title  string   `json:"title"`
		Status string   `json:"status"`
		Accept [][2]any `json:"accept"`
	} `json:"issue"`
	Agents []model.Agent `json:"agents"`
	Feed   [][4]string   `json:"feed"`
	StepN  int           `json:"stepN"`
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
	repoFilter  string
	query       string
	querying    bool
	input       textinput.Model
	top         int // scroll offset of the list, in rows
	stepSel     int // the step shown in the detail (0: the live or last one)
	logOff      int // log lines scrolled up from the bottom (0: following)
	byProject   bool
	health      Health
	drag        string          // the divider being dragged: dragBuilds, dragSplit or ""
	buildsRows  int             // the Builds panel's dragged height (0: automatic)
	splitPm     int             // the list pane's dragged width in ‰ when wide (0: 55 %)
	builds      builds.Snapshot // the Builds panel (empty: the hub polls no org)
	// following: a follower goroutine is running (until its followDoneMsg).
	following bool
	// retrying: a retry timer is pending.
	retrying bool
	opts     Options
	help     bool
	status   string   // the action line, shown on the last row
	confirm  *confirm // a pending stop, answered with y
	frame    int      // animation frame, one per tick
	ticking  bool     // an animation tick is pending
}

// New returns the model. Init starts the data commands and the follower.
func New(c cli.Client, o Options) Model {
	ctx, cancel := context.WithCancel(context.Background())
	in := textinput.New()
	in.Prompt = "/ "
	s := loadSizes(o.SizesFile)
	return Model{opts: o, c: c, ctx: ctx, cancel: cancel, events: make(chan tea.Msg, 64), view: "list", following: true, input: in,
		buildsRows: s.BuildsRows, splitPm: s.SplitPm}
}

// Run runs the dashboard until the user quits.
func Run(c cli.Client, o Options) error {
	m := New(c, o)
	defer m.cancel()
	_, err := tea.NewProgram(m).Run()
	return err
}

func (m Model) fetchAll() tea.Cmd {
	cmds := []tea.Cmd{fetchLoops(m.ctx, m.c), fetchLog(m.ctx, m.c), fetchHealth(m.ctx, m.c), fetchBuilds(m.ctx, m.c)}
	if m.detailID != "" {
		cmds = append(cmds, fetchDetailStep(m.ctx, m.c, m.detailID, m.stepSel))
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

// Update runs the message, then keeps the detail on the selected loop and the
// log view where the user left it.
func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	before := m.logLineCount()
	nm, cmd := m.update(msg)
	mm, ok := nm.(Model)
	if !ok {
		return nm, cmd
	}
	if mm.logOff > 0 {
		mm.logOff += mm.logLineCount() - before
	}
	mm = mm.clampLog()
	mm, c2 := mm.syncDetail()
	mm, c3 := mm.animate()
	return mm, tea.Batch(cmd, c2, c3)
}

func (m Model) update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case streamMsg:
		nm, cmd := m.update(msg.msg)
		return nm, tea.Batch(cmd, waitEvent(m.events))
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		m.input.SetWidth(max(1, msg.Width-3))
		return m.refit(), nil
	case animMsg:
		m.ticking = false
		if m.wantAnim() {
			m.frame++
		}
		return m, nil
	case tea.KeyPressMsg:
		return m.handleKey(msg)
	case tea.MouseClickMsg, tea.MouseWheelMsg:
		return m.mouse(msg)
	case tea.MouseMotionMsg, tea.MouseReleaseMsg:
		return m.dragMouse(msg)
	case sizesSavedMsg:
		if msg.err != nil {
			m.status = "saving pane sizes: " + msg.err.Error()
		}
	case loopsMsg:
		old := m.indexOf(m.selected)
		m.loops = append([]model.Loop(nil), msg...)
		m.errLine = ""
		return m.fixSelection(old).refit(), nil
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
			return m, fetchDetailStep(m.ctx, m.c, msg.ID, m.stepSel)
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
		if d := Detail(msg); d.ID == m.detailID && (m.stepSel == 0 || d.StepN == m.stepSel) {
			m.detail = &d
		}
	case buildsMsg:
		m.builds = builds.Snapshot(msg)
		return m.refit(), nil
	case healthMsg:
		m.health = Health(msg)
		m.errLine = ""
	case hubDownMsg:
		m.errLine = downLine(msg.err)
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
			m.errLine = downLine(msg.err)
		} else {
			m.errLine = "hub event stream ended"
		}
		if !m.retrying {
			m.retrying = true
			return m, retryAfter()
		}
	case attachDoneMsg:
		if msg.err != nil {
			m.status = "attach: " + msg.err.Error()
		}
	case openedMsg:
		if msg.err != nil {
			m.status = msg.err.Error()
		} else {
			m.status = "opened " + msg.url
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
	lines := m.screen()
	if m.help {
		lines = helpLines()
	}
	if m.height > 0 && len(lines) > m.height {
		lines = lines[:m.height]
	}
	if line := m.actionLine(); line != "" {
		if m.height > 0 && len(lines) >= m.height {
			lines[len(lines)-1] = line
		} else {
			lines = append(lines, line)
		}
	}
	for i := range lines {
		lines[i] = m.clip(lines[i])
	}
	v := tea.NewView(strings.Join(lines, "\n"))
	v.AltScreen = true
	v.MouseMode = tea.MouseModeCellMotion
	return v
}

// downLine is the hub-down line: `hub not running (<socket>)` (the CLI's own
// error says `(no <socket>)`).
func downLine(err error) string {
	return strings.Replace(err.Error(), "hub not running (no ", "hub not running (", 1)
}
