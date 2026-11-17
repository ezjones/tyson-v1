package builds

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
)

// The runner switch: the hub turns self-hosted runners on and off, and only
// ever by the fixed commands built from its config file (see Argv). Nothing a
// request says reaches a command line; the runner name in a request only
// selects a config entry.

const (
	cmdTimeout   = 60 * time.Second
	recheckAfter = 5 * time.Second  // poll again this soon after a flip
	settleAfter  = 90 * time.Second // GitHub should agree by now
)

var (
	// ErrUnknownRunner means the name is not in the config.
	ErrUnknownRunner = errors.New("unknown runner")
	// ErrUnknownAction means the action is not on, off or cancel-drain.
	ErrUnknownAction = errors.New("unknown action")
	// ErrBusy means a command for that runner is already running.
	ErrBusy = errors.New("a command for this runner is already running")
)

var (
	wordRE = regexp.MustCompile(`^[A-Za-z0-9._-]+$`)
	// dest: user@host, neither part starting with '-' so it can never be an ssh option.
	destRE = regexp.MustCompile(`^[A-Za-z0-9._][A-Za-z0-9._-]*@[A-Za-z0-9._][A-Za-z0-9._-]*$`)
)

// Where says which org a runner belongs to and where its service lives.
type Where struct {
	Org, Name string
	Kind      string // "local" or "ssh"
	Dest      string // user@host, for ssh
}

// ParseConfig reads runners.conf: one "org name local" or "org name ssh
// user@host" per line, "#" starts a comment. A bad line is skipped and logged.
// The result is keyed by runner name; the first line for a name wins.
func ParseConfig(r io.Reader, logf func(string, ...any)) map[string]Where {
	cfg := map[string]Where{}
	sc := bufio.NewScanner(r)
	for n := 1; sc.Scan(); n++ {
		line := sc.Text()
		if i := strings.IndexByte(line, '#'); i >= 0 {
			line = line[:i]
		}
		f := strings.Fields(line)
		if len(f) == 0 {
			continue
		}
		w, err := parseLine(f)
		if err == nil {
			if _, dup := cfg[w.Name]; dup {
				err = errors.New("runner name listed twice")
			}
		}
		if err != nil {
			logf("tyson: runners.conf line %d skipped: %v", n, err)
			continue
		}
		cfg[w.Name] = w
	}
	return cfg
}

func parseLine(f []string) (Where, error) {
	if len(f) < 3 {
		return Where{}, errors.New("want: org name local | org name ssh user@host")
	}
	w := Where{Org: f[0], Name: f[1], Kind: f[2]}
	if !wordRE.MatchString(w.Org) || !wordRE.MatchString(w.Name) {
		return Where{}, errors.New("org and name may only hold letters, digits, . _ -")
	}
	switch w.Kind {
	case "local":
		if len(f) != 3 {
			return Where{}, errors.New("local takes nothing after it")
		}
	case "ssh":
		if len(f) != 4 || !destRE.MatchString(f[3]) {
			return Where{}, errors.New("ssh wants one user@host (letters, digits, . _ -)")
		}
		w.Dest = f[3]
	default:
		return Where{}, fmt.Errorf("unknown where %q (local or ssh)", w.Kind)
	}
	return w, nil
}

// LoadConfig reads the file at path. A missing file means no switches.
func LoadConfig(path string, logf func(string, ...any)) map[string]Where {
	f, err := os.Open(path)
	if err != nil {
		if !os.IsNotExist(err) {
			logf("tyson: %v", err)
		}
		return map[string]Where{}
	}
	defer f.Close()
	return ParseConfig(f, logf)
}

// Argv is the fixed command that enables (starts) or disables (stops) the
// runner's service. No shell is involved on this side; over ssh the far side
// joins the words into a shell line, which is safe only because every word is
// regex-validated config.
func Argv(w Where, enable bool) []string {
	verb := "disable"
	if enable {
		verb = "enable"
	}
	sys := []string{"sudo", "-n", "systemctl", verb, "--now", "actions.runner." + w.Org + "." + w.Name}
	if w.Kind == "ssh" {
		return append([]string{"ssh", "-o", "BatchMode=yes", "-o", "ConnectTimeout=10", w.Dest}, sys...)
	}
	return sys
}

// Exec runs a command and returns its stderr.
type Exec interface {
	Run(ctx context.Context, argv []string) (stderr string, err error)
}

// RealExec runs argv for real (no shell).
type RealExec struct{}

// Run implements Exec.
func (RealExec) Run(ctx context.Context, argv []string) (string, error) {
	var se bytes.Buffer
	cmd := exec.CommandContext(ctx, argv[0], argv[1:]...)
	cmd.Stderr = &se
	err := cmd.Run()
	return se.String(), err
}

// Result is the answer to a switch request.
type Result struct {
	Runner string `json:"runner"`
	State  string `json:"state"` // "draining", else the wanted state "on"/"off", or "" if none yet
	Err    string `json:"err"`
}

type swState struct {
	draining, running bool
	gen               int // bumped on every change of draining
	want, err         string
	wantAt            time.Time // when the last command succeeded; zero if none yet
}

// Controller owns the switches of the configured runners.
type Controller struct {
	cfg  map[string]Where
	ex   Exec
	p    *Poller
	now  func() time.Time
	logf func(string, ...any)

	mu sync.Mutex
	st map[string]*swState
}

// NewController returns a Controller for cfg and hooks it into p: p's
// snapshots carry the switch state and the drain advances after each poll.
func NewController(cfg map[string]Where, ex Exec, p *Poller, now func() time.Time, logf func(string, ...any)) *Controller {
	c := &Controller{cfg: cfg, ex: ex, p: p, now: now, logf: logf, st: map[string]*swState{}}
	for n := range cfg {
		c.st[n] = &swState{}
	}
	p.setOverlay(c)
	return c
}

// Do runs action ("on", "off" or "cancel-drain") for the configured runner
// name. source is for the log line only.
func (c *Controller) Do(ctx context.Context, name, action, source string) (Result, error) {
	w, ok := c.cfg[name]
	if !ok {
		return Result{}, ErrUnknownRunner
	}
	if action != "on" && action != "off" && action != "cancel-drain" {
		return Result{}, ErrUnknownAction
	}
	res, err := c.do(ctx, w, action)
	outcome := "ok"
	switch {
	case err != nil:
		outcome = err.Error()
	case res.Err != "":
		outcome = "error: " + res.Err
	case res.State == "draining":
		outcome = "draining"
	}
	c.logf("tyson: runner switch %s: %s %s from %s: %s", c.now().Format(time.RFC3339), name, action, source, outcome)
	return res, err
}

func (c *Controller) result(name string) Result {
	c.mu.Lock()
	defer c.mu.Unlock()
	s := c.st[name]
	r := Result{Runner: name, State: s.want, Err: s.err}
	if s.draining {
		r.State = "draining"
	}
	return r
}

func (c *Controller) do(ctx context.Context, w Where, action string) (Result, error) {
	c.mu.Lock()
	s := c.st[w.Name]
	switch {
	case action == "cancel-drain":
		wasDraining := s.draining
		s.draining = false
		if wasDraining {
			s.gen++
		}
		if wasDraining && s.want == "off" {
			s.want = ""
		}
		c.mu.Unlock()
		c.p.Touch()
		return c.result(w.Name), nil
	case s.running:
		c.mu.Unlock()
		return Result{}, ErrBusy
	case s.draining: // On or a second Off while draining: cancel the drain
		s.draining = false
		s.gen++
		s.want = ""
		c.mu.Unlock()
		c.p.Touch()
		return c.result(w.Name), nil
	}
	s.running = true
	s.err = ""
	c.mu.Unlock()
	c.p.Touch()

	if action == "on" {
		c.runCmd(ctx, w, true)
		return c.result(w.Name), nil
	}
	busy, err := c.busy(ctx, w)
	if err != nil { // cannot prove it idle: do nothing
		c.mu.Lock()
		s.running = false
		s.err = "GitHub check failed: " + oneLine(err.Error())
		c.mu.Unlock()
		c.p.Touch()
		return c.result(w.Name), nil
	}
	if busy {
		c.mu.Lock()
		s.running = false
		s.draining = true
		s.gen++
		s.want = "off"
		c.mu.Unlock()
		c.p.Touch()
		return c.result(w.Name), nil
	}
	c.runCmd(ctx, w, false)
	return c.result(w.Name), nil
}

// busy asks GitHub right now whether the runner is running a job.
func (c *Controller) busy(ctx context.Context, w Where) (bool, error) {
	rs, err := c.p.Fresh(ctx, w.Org)
	if err != nil {
		return false, err
	}
	for _, r := range rs {
		if r.Name == w.Name {
			return r.Busy, nil
		}
	}
	// Not listed: GitHub's list may be truncated or lagging, so it is not proof of idle.
	return false, fmt.Errorf("%s not listed by GitHub", w.Name)
}

// runCmd runs the enable/disable command. The caller has set running.
func (c *Controller) runCmd(ctx context.Context, w Where, enable bool) {
	cctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), cmdTimeout)
	defer cancel()
	stderr, err := c.ex.Run(cctx, Argv(w, enable))
	c.mu.Lock()
	s := c.st[w.Name]
	s.running = false
	if err != nil {
		s.err = firstLine(stderr)
		if s.err == "" {
			s.err = oneLine(err.Error())
		}
		s.want, s.wantAt = "", time.Time{}
	} else {
		s.err = ""
		s.want, s.wantAt = "off", c.now()
		if enable {
			s.want = "on"
		}
	}
	c.mu.Unlock()
	c.p.PollSoon(recheckAfter)
	c.p.Touch()
}

func firstLine(s string) string { return oneLine(strings.TrimSpace(s)) }

func oneLine(s string) string {
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		s = s[:i]
	}
	if len(s) > errMaxLen {
		s = s[:errMaxLen]
	}
	return strings.TrimSpace(s)
}

// apply puts the switch state on the runners of a snapshot (Poller calls it).
func (c *Controller) apply(runners []RunnerInfo) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for i := range runners {
		r := &runners[i]
		w, ok := c.cfg[r.Name]
		if !ok || w.Org != r.org {
			continue
		}
		s := c.st[r.Name]
		r.Switch, r.Draining, r.Want, r.Err, r.Pending = true, s.draining, s.want, s.err, s.running
		if r.Err == "" && !s.wantAt.IsZero() && c.now().Sub(s.wantAt) >= settleAfter {
			switch {
			case s.want == "off" && r.Online:
				r.Err = "still online after Off"
			case s.want == "on" && !r.Online:
				r.Err = "still offline after On"
			}
		}
	}
}

// afterPoll advances the drains: a draining runner that the poll shows idle
// gets one more fresh check and, if still idle, is stopped.
func (c *Controller) afterPoll(ctx context.Context, runners []RunnerInfo) {
	idle, listed := map[string]bool{}, map[string]bool{}
	for _, r := range runners {
		if w, ok := c.cfg[r.Name]; ok && w.Org == r.org {
			listed[r.Name] = true
			if !r.Busy {
				idle[r.Name] = true
			}
		}
	}
	type cand struct {
		name string
		gen  int
	}
	var cands []cand
	c.mu.Lock()
	for n, s := range c.st {
		if !s.draining || s.running {
			continue
		}
		if !listed[n] { // GitHub dropped it: nothing to wait for, and no proof of idle
			s.draining = false
			s.gen++
			s.want = ""
			s.err = "not listed by GitHub; drain cancelled"
			continue
		}
		if idle[n] {
			cands = append(cands, cand{n, s.gen})
		}
	}
	c.mu.Unlock()
	sort.Slice(cands, func(i, j int) bool { return cands[i].name < cands[j].name })
	for _, cd := range cands {
		n := cd.name
		w := c.cfg[n]
		busy, err := c.busy(ctx, w)
		if err != nil || busy {
			continue
		}
		c.mu.Lock()
		s := c.st[n]
		// Cancelled, or cancelled and re-drained, since the check began: its answer is stale.
		if s.gen != cd.gen || !s.draining || s.running {
			c.mu.Unlock()
			continue
		}
		s.draining, s.running = false, true
		s.gen++
		c.mu.Unlock()
		c.logf("tyson: runner switch %s: %s drained, stopping", c.now().Format(time.RFC3339), n)
		c.runCmd(ctx, w, false)
	}
}
