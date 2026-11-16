package web

import (
	"strings"

	"github.com/ezjones/tyson-loop/internal/builds"
)

// buildRow is one run of the Builds panel as the template needs it.
type buildRow struct {
	builds.Run
	Icon   string // icon file name (without .svg) for the state
	Link   string // the run on GitHub, http(s) only, or ""
	Runner string // "—" when unknown
	When   string // elapsed / queued / duration and ago
	Live   bool   // When ticks (running, queued)
	Since  int64  // the instant a live When counts from
}

type runnerChip struct {
	Name   string
	Status string // busy, idle, offline, draining
	Text   string // what the chip says: Status, or "off after this job"
	Ring   bool   // busy or a switch command running
	Switch bool   // show the toggle button
	Action string // on, off or cancel-drain
	Label  string // button text
	Pend   bool   // button disabled while a command runs
	Err    string // last switch problem
}

type buildsView struct {
	Runners []runnerChip
	Err     string
	Rows    []buildRow
}

var buildIcon = map[string]string{"running": "ring", "queued": "pause", "ok": "done", "failed": "alert", "stopped": "stop"}

// safeURL keeps only http(s) links.
func safeURL(u string) string {
	l := strings.ToLower(u)
	if strings.HasPrefix(l, "https://") || strings.HasPrefix(l, "http://") {
		return u
	}
	return ""
}

// buildWhen is the time text of a run and the instant a live one counts from
// (0 when it does not tick). page.js mirrors it.
func buildWhen(r builds.Run, now int64) (text string, since int64) {
	switch r.State {
	case "running":
		since = r.Started
		if since == 0 {
			since = r.Created
		}
		return ago(now - since), since
	case "queued":
		return "queued " + ago(now-r.Created), r.Created
	}
	var parts []string
	if r.Started > 0 && r.Updated >= r.Started {
		parts = append(parts, ago(r.Updated-r.Started))
	}
	if r.Updated > 0 {
		parts = append(parts, ago(now-r.Updated)+" ago")
	}
	return strings.Join(parts, " · "), 0
}

func runnerStatus(r builds.RunnerInfo) string {
	switch {
	case !r.Online:
		return "offline"
	case r.Busy:
		return "busy"
	}
	return "idle"
}

// newRunnerChip mirrors runnerChip() in page.js: keep the two identical.
func newRunnerChip(r builds.RunnerInfo) runnerChip {
	c := runnerChip{Name: r.Name, Status: runnerStatus(r)}
	c.Text = c.Status
	c.Ring = c.Status == "busy"
	if !r.Switch {
		return c
	}
	c.Switch, c.Pend, c.Err = true, r.Pending, r.Err
	c.Ring = c.Ring || r.Pending
	switch {
	case r.Online && r.Draining:
		c.Status, c.Text, c.Action, c.Label = "draining", "off after this job", "cancel-drain", "Keep on"
	case r.Online:
		c.Action, c.Label = "off", "Off"
	default:
		c.Action, c.Label = "on", "On"
	}
	return c
}

func newBuildsView(s builds.Snapshot, now int64) buildsView {
	bv := buildsView{Err: s.Err}
	for _, r := range s.Runners {
		bv.Runners = append(bv.Runners, newRunnerChip(r))
	}
	for _, r := range append(append([]builds.Run(nil), s.Active...), s.History...) {
		row := buildRow{Run: r, Icon: buildIcon[r.State], Link: safeURL(r.URL), Runner: r.Runner}
		if row.Icon == "" {
			row.Icon = "stop"
		}
		if row.Runner == "" {
			row.Runner = "—"
		}
		var since int64
		row.When, since = buildWhen(r, now)
		row.Live, row.Since = since != 0, since
		bv.Rows = append(bv.Rows, row)
	}
	return bv
}
