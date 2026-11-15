package monitor

import (
	"fmt"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/ezjones/tyson-loop/internal/engine"
	"github.com/ezjones/tyson-loop/internal/model"
	"github.com/ezjones/tyson-loop/internal/procscan"
	"github.com/ezjones/tyson-loop/internal/runfolder"
	"github.com/ezjones/tyson-loop/internal/runlog"
	"github.com/ezjones/tyson-loop/internal/transcript"
	"github.com/ezjones/tyson-loop/internal/wrap"
)

// Input is everything Classify, Stage and AgentRows read. It is gathered by
// the caller; this package touches no file, process or socket.
type Input struct {
	Info      engine.Info
	HasRunLog bool // true for every hc loop: Run.Log is then the wrapper log
	Alive     bool
	Run       runfolder.Run
	Steps     []model.Step
	// StepProcs are the step claudes of this run; Children are the
	// descendants of those.
	StepProcs []procscan.Proc
	Children  []procscan.Proc
	Act       transcript.Activity
	ActAt     time.Time
	Agents    []transcript.Agent
	// Waits holds <repo>#<n> items labelled waiting-on-you; nil means unknown.
	Waits       []string
	NightlyLock bool
	Now         time.Time
	// Outcome and TermReason are for hc loops only.
	Outcome    *wrap.Outcome
	TermReason string
}

const stepLoopPrefix = "step-loop: "

var (
	gateRe    = regexp.MustCompile(`gate\.sh`)
	compareRe = regexp.MustCompile(`compare|playwright`)
	buildRe   = regexp.MustCompile(`\b(cmake|ninja|msbuild|make)\b|cargo build|go build|npm run build|pnpm build|yarn build`)
	mcpRe     = regexp.MustCompile(`(^|[/@ ])[^ ]*mcp\b`)
	resetsRe  = regexp.MustCompile(`resets (\d{1,2})(?::(\d\d))?\s*([ap]m)`)
)

var machineEnd = map[string]bool{
	"host_shutdown": true, "server_stop": true, "holder_lost": true,
	"stopped_by_restart": true, "signaled": true,
}

func (in Input) isHC() bool { return in.Info.Source == "hc" }

// alive counts a terminal that is still spawning as live.
func (in Input) alive() bool { return in.Alive || in.TermReason == "spawn_pending" }

func (in Input) liveStep() (model.Step, bool) {
	for i := len(in.Steps) - 1; i >= 0; i-- {
		if in.Steps[i].End == "live" {
			return in.Steps[i], true
		}
	}
	return model.Step{}, false
}

func (in Input) lastStep() (model.Step, bool) {
	if len(in.Steps) == 0 {
		return model.Step{}, false
	}
	return in.Steps[len(in.Steps)-1], true
}

// finalEvent is the run-ending line: from the log, else from the outcome.
func (in Input) finalEvent() (runlog.Event, bool) {
	if e, ok := runlog.Final(in.Run.Log); ok {
		return e, true
	}
	if in.Outcome != nil {
		if e, ok := runlog.Parse(in.Outcome.Final); ok {
			if f, ok := runlog.Final([]runlog.Event{e}); ok {
				return f, true
			}
		}
	}
	return runlog.Event{}, false
}

func signalName(n int) string {
	switch n {
	case 1:
		return "HUP"
	case 2:
		return "INT"
	case 3:
		return "QUIT"
	case 9:
		return "KILL"
	case 15:
		return "TERM"
	}
	return "signal " + strconv.Itoa(n)
}

// Classify gives the state, phase, item, ask and wait of a loop. The first
// rule that matches wins.
func Classify(in Input) (state, phase, item, ask, wait string) {
	alive := in.alive()
	live, hasLive := in.liveStep()
	last, hasLast := in.lastStep()
	fin, hasFinal := in.finalEvent()
	hc := in.isHC()
	lastItem := ""
	if hasLast {
		lastItem = last.Item
	}

	// Needs you.
	if len(in.Waits) > 0 {
		waiting := map[string]bool{}
		for _, w := range in.Waits {
			waiting[w] = true
		}
		var wi string
		for i := len(in.Steps) - 1; i >= 0; i-- {
			if waiting[in.Steps[i].Item] {
				wi = in.Steps[i].Item
				break
			}
		}
		exitedOnWait := hc && in.Outcome != nil && in.Outcome.ExitCode == 2 && !hasFinal
		if wi != "" && (alive || !in.HasRunLog || exitedOnWait) {
			phase = "waits on you"
			if !alive {
				phase += " · loop exited"
			}
			return "needs-you", phase, wi, wi + " waits on you", ""
		}
	}

	// Orphan.
	if !alive && len(in.StepProcs) > 0 {
		n, it := 0, lastItem
		if hasLive {
			n, it = live.N, live.Item
		} else if hasLast {
			n = last.N
		}
		return "crashed", fmt.Sprintf("engine gone; step %d still running", n), it, "", ""
	}

	// Running.
	if alive && hasLive {
		st := Stage(in, "running")
		phase = st.Who
		if st.Doing != "" {
			phase += " · " + st.Doing
		}
		return "running", phase, live.Item, "", ""
	}

	// Waiting.
	if alive {
		phase, wait, item = waitPhase(in)
		if item == "" {
			item = lastItem
		}
		return "waiting", phase, item, "", wait
	}

	// Ended with the machine.
	if hc && machineEnd[in.TermReason] {
		return "stopped", "ended with hc (" + in.TermReason + "); start it again with tyson start", "", "", ""
	}

	// Killed in hc.
	if hc && (in.TermReason == "killed" || (in.Outcome != nil && in.Outcome.Signal != 0)) {
		sig := "hc kill"
		if in.Outcome != nil && in.Outcome.Signal != 0 {
			sig = signalName(in.Outcome.Signal)
		}
		return "stopped", "killed (" + sig + ")", "", "", ""
	}

	// Done.
	if hasFinal && fin.Kind == runlog.Done {
		return "done", "ready to land", "", "", ""
	}

	// Exit 2 without a reason.
	if hc && in.Outcome != nil && in.Outcome.ExitCode == 2 && !hasFinal {
		p := strings.TrimPrefix(in.Outcome.Final, stepLoopPrefix)
		if p == "" {
			p = "exited 2; no reason line"
		}
		return "stopped", p, "", "", ""
	}

	// Stopped.
	if hasFinal {
		return "stopped", strings.TrimPrefix(fin.Raw, stepLoopPrefix), "", "", ""
	}

	if !in.HasRunLog {
		if hasLast && last.End == "cut" {
			return "crashed", fmt.Sprintf("step %d cut off; engine gone", last.N), last.Item, "", ""
		}
		return "stopped", "ended; reason not recorded (no run.log)", "", "", ""
	}
	return "crashed", "ended with no reason line", "", "", ""
}

// waitPhase gives the phase, wait text and item of an alive loop with no
// live step.
func waitPhase(in Input) (phase, wait, item string) {
	repo := in.Info.Repo
	// Newest meaningful events, newest first.
	var recent []runlog.Event
	for i := len(in.Run.Log) - 1; i >= 0; i-- {
		switch in.Run.Log[i].Kind {
		case runlog.Other, runlog.Sweep, runlog.Triage, runlog.BoardRetry, runlog.Sidelined, runlog.ItemWaits:
			continue
		}
		recent = append(recent, in.Run.Log[i])
	}
	first := runlog.Other
	if len(recent) > 0 {
		first = recent[0].Kind
	}

	if first == runlog.UsageWait {
		clock := recent[0].Until
		if clock == "" {
			clock = resetClock(recent[0].Why)
		}
		return usagePhase(clock)
	}
	if !in.HasRunLog {
		if r, ok := lastResult(in); ok && r.APIError == "usage_limit_reached" {
			return usagePhase(resetClock(r.Text))
		}
	}

	switch first {
	case runlog.LookAgain, runlog.Idle, runlog.DirtyTree:
		var look, state *runlog.Event
		for i := range recent {
			k := recent[i].Kind
			if k != runlog.LookAgain && k != runlog.Idle && k != runlog.DirtyTree {
				break
			}
			if k == runlog.LookAgain && look == nil {
				look = &recent[i]
			}
			if k != runlog.LookAgain && state == nil {
				state = &recent[i]
			}
		}
		wait = "looks again later"
		if look != nil && look.Clock != "" {
			wait = "looks again " + look.Clock
		}
		if state != nil && state.Kind == runlog.DirtyTree {
			if state.Item != "" {
				item = NormalizeItem(state.Item, repo)
			}
			return "dirty tree · " + filepath.Base(state.Scope), wait, item
		}
		return "idle · nothing workable", wait, ""
	}
	if in.NightlyLock || first == runlog.Nightly {
		return "nightly lock", "nightly lock", ""
	}
	return "between steps", "between steps", ""
}

func usagePhase(clock string) (phase, wait, item string) {
	if clock == "" {
		return "usage limit · resumes later", "resumes later", ""
	}
	return "usage limit · resumes " + clock, "resumes " + clock, ""
}

func lastResult(in Input) (runfolder.Result, bool) {
	for i := len(in.Run.Steps) - 1; i >= 0; i-- {
		if rs := in.Run.Steps[i].Results; len(rs) > 0 {
			return rs[len(rs)-1], true
		}
	}
	return runfolder.Result{}, false
}

// resetClock turns "resets 2:20pm (America/New_York)" into "14:20".
func resetClock(text string) string {
	m := resetsRe.FindStringSubmatch(text)
	if m == nil {
		return ""
	}
	h, _ := strconv.Atoi(m[1])
	min := 0
	if m[2] != "" {
		min, _ = strconv.Atoi(m[2])
	}
	h %= 12
	if m[3] == "pm" {
		h += 12
	}
	return fmt.Sprintf("%02d:%02d", h, min)
}

func clip(s string, n int) string {
	r := []rune(s)
	if len(r) > n {
		return string(r[:n])
	}
	return s
}

func childKind(p procscan.Proc) (who, icon string, ok bool) {
	argv := strings.Join(p.Argv, " ")
	switch {
	case gateRe.MatchString(argv):
		return "gate", "gate", true
	case compareRe.MatchString(argv):
		return "compare", "compare", true
	case buildRe.MatchString(argv):
		return "build", "gate", true
	}
	return "", "", false
}

// stageRoot is the topmost process of one gate, compare or build stage.
type stageRoot struct {
	proc  procscan.Proc
	who   string
	icon  string
	doing string // argv of the deepest same-kind process on the root's chain
	count int    // processes in the root's subtree, root included
}

// stageRoots finds the stages among in.Children by the process tree. MCP
// servers and their subtrees are skipped; a process under a matching
// ancestor belongs to that ancestor's stage.
func stageRoots(in Input) []stageRoot {
	byPID := map[int]procscan.Proc{}
	kids := map[int][]procscan.Proc{}
	for _, c := range in.Children {
		byPID[c.PID] = c
		kids[c.PPID] = append(kids[c.PPID], c)
	}
	// above reports whether an ancestor within Children satisfies pred.
	above := func(p procscan.Proc, pred func(procscan.Proc) bool) bool {
		seen := map[int]bool{p.PID: true}
		for {
			par, ok := byPID[p.PPID]
			if !ok || seen[par.PID] {
				return false
			}
			if pred(par) {
				return true
			}
			seen[par.PID] = true
			p = par
		}
	}
	isMCP := func(p procscan.Proc) bool { return mcpRe.MatchString(strings.Join(p.Argv, " ")) }
	matched := func(a procscan.Proc) bool { _, _, ok := childKind(a); return ok }
	var roots []stageRoot
	for _, c := range in.Children {
		who, icon, ok := childKind(c)
		if !ok || isMCP(c) || above(c, isMCP) || above(c, matched) {
			continue
		}
		r := stageRoot{proc: c, who: who, icon: icon, doing: strings.Join(c.Argv, " ")}
		seen := map[int]bool{}
		var count func(p procscan.Proc)
		count = func(p procscan.Proc) {
			if seen[p.PID] {
				return
			}
			seen[p.PID] = true
			r.count++
			for _, k := range kids[p.PID] {
				count(k)
			}
		}
		count(c)
		// The deepest same-kind process along the chain.
		cur, walked := c, map[int]bool{c.PID: true}
	chain:
		for {
			for _, k := range kids[cur.PID] {
				if w, _, ok := childKind(k); ok && w == who && !walked[k.PID] {
					walked[k.PID] = true
					cur = k
					r.doing = strings.Join(k.Argv, " ")
					continue chain
				}
			}
			break
		}
		roots = append(roots, r)
	}
	return roots
}

func newestChild(in Input) (procscan.Proc, string, string, bool) {
	var best stageRoot
	found := false
	for _, r := range stageRoots(in) {
		if !found || r.proc.Start.After(best.proc.Start) {
			best, found = r, true
		}
	}
	return best.proc, best.who, best.icon, found
}

func newestAgent(in Input) (transcript.Agent, bool) {
	var best transcript.Agent
	found := false
	for _, a := range in.Agents {
		if a.Finished || in.Now.Sub(a.Activity.Last) > 10*time.Minute {
			continue
		}
		if !found || a.Activity.Last.After(best.Activity.Last) {
			best, found = a, true
		}
	}
	return best, found
}

func recent(at, now time.Time) bool { return !at.IsZero() && now.Sub(at) <= 2*time.Minute }

func coordinatorWorking(in Input) bool {
	at := in.ActAt
	if at.IsZero() {
		at = in.Act.Last
	}
	return in.Act.ToolOpen || recent(at, in.Now)
}

// Stage says what the loop is doing right now.
func Stage(in Input, state string) model.Stage {
	if state == "running" {
		if a, ok := newestAgent(in); ok {
			who := transcript.Role(a)
			return model.Stage{Icon: who, Who: who, Doing: a.Activity.Summary,
				Working: a.Activity.ToolOpen || recent(a.Activity.Last, in.Now)}
		}
		if c, who, icon, ok := newestChild(in); ok {
			return model.Stage{Icon: icon, Who: who, Doing: clip(strings.Join(c.Argv, " "), 60), Working: true}
		}
		return model.Stage{Icon: "coordinator", Who: "coordinator", Doing: in.Act.Summary, Working: coordinatorWorking(in)}
	}
	phase := ""
	if state != "needs-you" {
		_, phase, _, _, _ = Classify(in)
	}
	var who, icon string
	switch state {
	case "needs-you":
		who, icon = "you", "you"
	case "waiting":
		who, icon = "idle", "hourglass"
		if strings.HasPrefix(phase, "usage limit") {
			who = "usage limit"
		}
	case "done":
		who, icon = "ready to land", "land"
	case "stopped":
		who, icon = "stopped", "stop"
	default:
		who, icon = "crashed", "stop"
	}
	return model.Stage{Icon: icon, Who: who, Doing: phase}
}

// AgentRows builds the coordinator row, one row per subagent, and one
// process row per gate, compare or build child.
func AgentRows(in Input) []model.Agent {
	coord := model.Agent{Who: "coordinator", Model: in.Act.Model, Doing: in.Act.Summary, Tools: in.Act.Tools}
	switch {
	case len(in.StepProcs) == 0:
		coord.State = "done"
	case coordinatorWorking(in):
		coord.State = "working"
	default:
		coord.State = "waiting"
	}
	if len(in.StepProcs) > 0 && !in.StepProcs[0].Start.IsZero() {
		coord.Mins = int(in.Now.Sub(in.StepProcs[0].Start) / time.Minute)
	}
	rows := []model.Agent{coord}
	for _, a := range in.Agents {
		r := model.Agent{Who: transcript.Role(a), Model: a.Model, Doing: a.Activity.Summary,
			Tools: a.Activity.Tools, Under: "coordinator"}
		if r.Doing == "" {
			r.Doing = a.Description
		}
		switch {
		case a.Finished:
			r.State = "done"
		case a.Activity.ToolOpen || recent(a.Activity.Last, in.Now):
			r.State = "working"
		default:
			r.State = "waiting"
		}
		rows = append(rows, r)
	}
	for _, sr := range stageRoots(in) {
		noun := "processes"
		if sr.count == 1 {
			noun = "process"
		}
		r := model.Agent{Who: sr.who, State: "working", Kind: "process",
			Doing: fmt.Sprintf("%s · %d %s", clip(sr.doing, 48), sr.count, noun)}
		if !sr.proc.Start.IsZero() {
			r.Mins = int(in.Now.Sub(sr.proc.Start) / time.Minute)
		}
		rows = append(rows, r)
	}
	return rows
}
