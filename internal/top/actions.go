package top

import (
	"fmt"
	"net/url"
	"strconv"

	tea "charm.land/bubbletea/v2"
	"github.com/ezjones/tyson-loop/internal/cli"
	"github.com/ezjones/tyson-loop/internal/model"
)

// confirm is a stop waiting for y.
type confirm struct {
	loopID, run, text string
}

type attachDoneMsg struct{ err error }

const notStartedByTyson = "not started by tyson start; stop it in its own terminal"

func (m Model) selectedLoop() (model.Loop, bool) {
	if i := m.indexOf(m.selected); i >= 0 {
		return m.loops[i], true
	}
	return model.Loop{}, false
}

func finished(state string) bool {
	return state == "done" || state == "crashed" || state == "stopped"
}

// attach runs `tyson attach <loopId>` in the foreground; the screen comes back
// when it returns.
func (m Model) attach() (Model, tea.Cmd) {
	l, ok := m.selectedLoop()
	switch {
	case !ok:
		return m, nil
	case l.LoopID == "":
		m.status = "not started by tyson start; attach from its own terminal"
		return m, nil
	case m.opts.Attach == nil:
		return m, nil
	}
	cmd := m.opts.Attach(l.LoopID)
	if cmd == nil {
		return m, nil
	}
	return m, tea.ExecProcess(cmd, func(err error) tea.Msg { return attachDoneMsg{err} })
}

type openedMsg struct {
	url string
	err error
}

// pageURL is the hub page: the selected loop's detail link, else the bare page.
func (m Model) pageURL() string {
	port := m.health.Port
	if port == 0 {
		port = 7433
	}
	u := "http://127.0.0.1:" + strconv.Itoa(port) + "/"
	if l, ok := m.selectedLoop(); ok {
		u += "?loop=" + url.QueryEscape(l.ID)
	}
	return u
}

// openPage runs the browser opener as a command; its output never reaches the screen.
func (m Model) openPage() (Model, tea.Cmd) { return m.openURL(m.pageURL()) }

// openURL opens u in the browser.
func (m Model) openURL(u string) (Model, tea.Cmd) {
	opener, start := m.opts.Opener, m.opts.Start
	return m, func() tea.Msg {
		if len(opener) == 0 || start == nil {
			return openedMsg{u, fmt.Errorf("no browser opener found; open %s", u)}
		}
		err := start(append(append([]string{}, opener...), u))
		return openedMsg{u, err}
	}
}

// askStop opens the confirm for the selected loop, or says why not.
func (m Model) askStop() Model {
	l, ok := m.selectedLoop()
	switch {
	case !ok:
	case l.LoopID == "":
		m.status = notStartedByTyson
	case finished(l.State):
		m.status = fmt.Sprintf("%s · %s is finished; nothing to stop", l.Repo, l.Scope)
	case m.opts.Stop != nil:
		m.confirm = &confirm{loopID: l.LoopID, run: l.Run,
			text: fmt.Sprintf("stop %s · %s (run %s) after its current step? y/n", l.Repo, l.Scope, l.Run)}
	}
	return m
}

// answerConfirm takes the key that answers a pending stop: y stops, anything
// else cancels.
func (m Model) answerConfirm(key string) Model {
	c := m.confirm
	m.confirm = nil
	if key != "y" {
		return m
	}
	p, err := m.opts.Stop(c.loopID, c.run)
	if err != nil {
		m.status = "stop: " + err.Error()
		return m
	}
	m.status = fmt.Sprintf("created %s; the loop stops after its current step", p)
	return m
}

// actionLine is the confirm or the last action's result, cleaned.
func (m Model) actionLine() string {
	switch {
	case m.confirm != nil:
		return styleErr.Render(cli.Clean(m.confirm.text))
	case m.status != "":
		return styleDim.Render(cli.Clean(m.status))
	}
	return ""
}

// HelpText lists the keys; `tyson top --help` prints it too.
const HelpText = `tyson top: the loops on this machine, from the hub

  j/k, up/down, g/G   move          enter   detail (narrow)     l   log
  [ ]                 step          m       log by project (log view)
  tab / shift+tab     state filter  R       repo filter         /   search
  a                   attach to the loop (tyson attach)
  s                   stop after its current step (asks y/n)
  w                   open the web page (the selected loop's, if any)
  r                   refresh from the hub
  click a build       open its run on GitHub (Builds, under the loops)
  drag the Builds title line, or the │ between the panes, to resize them
                      (kept in ~/.local/state/tyson-loop/top-sizes.json)
  ?                   this help     q, ctrl+c   quit

Inside tmux, a switches the client to the loop's session; the way back is your
own tmux keys (prefix + L, or prefix + s).
a and s work only on loops started by tyson start.
`

func helpLines() []string {
	var out []string
	cur := ""
	for _, r := range HelpText {
		if r == '\n' {
			out = append(out, cur)
			cur = ""
			continue
		}
		cur += string(r)
	}
	return out
}
