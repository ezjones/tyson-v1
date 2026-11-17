package builds

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestParseConfig(t *testing.T) {
	src := `# org name where
o fw local
o runner2 ssh ci@runner2   # trailing comment

   o   spaced   local
`
	var logs []string
	cfg := ParseConfig(strings.NewReader(src), func(f string, a ...any) { logs = append(logs, f) })
	want := map[string]Where{
		"fw":     {Org: "o", Name: "fw", Kind: "local"},
		"runner2": {Org: "o", Name: "runner2", Kind: "ssh", Dest: "ci@runner2"},
		"spaced": {Org: "o", Name: "spaced", Kind: "local"},
	}
	if !reflect.DeepEqual(cfg, want) {
		t.Fatalf("cfg = %#v", cfg)
	}
	if len(logs) != 0 {
		t.Errorf("good config logged: %v", logs)
	}
}

func TestParseConfigRejectsHostileLines(t *testing.T) {
	bad := []string{
		"o n ssh a@b;rm -rf /",
		"o n ssh a@b$(id)",
		"o n ssh a@b`id`",
		"o n ssh a@b|cat",
		"o n ssh a@b&x",
		"o n ssh a@b>x",
		"o n ssh -oProxyCommand@host",
		"o n ssh user@-host",
		"o n ssh user@",
		"o n ssh @host",
		"o n ssh user",
		"o n ssh",
		"o;id n local",
		"o $(id) local",
		"o n$IFS local",
		"o 'n' local",
		`o "n" local`,
		"o n local extra",
		"o n ssh a@b extra",
		"o n telnet a@b",
		"o n",
		"o",
		"o n/../x local",
		"o n local;id",
	}
	for _, line := range bad {
		var logs []string
		cfg := ParseConfig(strings.NewReader(line+"\n"), func(f string, a ...any) { logs = append(logs, f) })
		if len(cfg) != 0 {
			t.Errorf("%q accepted: %#v", line, cfg)
		}
		if len(logs) != 1 {
			t.Errorf("%q: want one log line, got %v", line, logs)
		}
	}
	// a bad line does not spoil the good ones around it
	cfg := ParseConfig(strings.NewReader("o a local\no b ssh x@y;z\no c local\n"), func(string, ...any) {})
	if len(cfg) != 2 || cfg["a"].Kind != "local" || cfg["c"].Kind != "local" {
		t.Errorf("cfg = %#v", cfg)
	}
	// duplicate runner name: the first wins, the second is logged
	var logs []string
	cfg = ParseConfig(strings.NewReader("o a local\np a ssh u@h\n"), func(f string, a ...any) { logs = append(logs, f) })
	if len(cfg) != 1 || cfg["a"].Org != "o" || len(logs) != 1 {
		t.Errorf("dup: %#v %v", cfg, logs)
	}
}

func TestLoadConfigMissingFile(t *testing.T) {
	if cfg := LoadConfig(t.TempDir()+"/nope.conf", func(string, ...any) { t.Error("logged") }); len(cfg) != 0 {
		t.Errorf("cfg = %#v", cfg)
	}
}

func TestArgv(t *testing.T) {
	loc := Where{Org: "o", Name: "fw", Kind: "local"}
	ssh := Where{Org: "o", Name: "runner2", Kind: "ssh", Dest: "ci@runner2"}
	cases := []struct {
		w      Where
		enable bool
		want   []string
	}{
		{loc, false, []string{"sudo", "-n", "systemctl", "disable", "--now", "actions.runner.o.fw"}},
		{loc, true, []string{"sudo", "-n", "systemctl", "enable", "--now", "actions.runner.o.fw"}},
		{ssh, false, []string{"ssh", "-o", "BatchMode=yes", "-o", "ConnectTimeout=10", "ci@runner2", "sudo", "-n", "systemctl", "disable", "--now", "actions.runner.o.runner2"}},
		{ssh, true, []string{"ssh", "-o", "BatchMode=yes", "-o", "ConnectTimeout=10", "ci@runner2", "sudo", "-n", "systemctl", "enable", "--now", "actions.runner.o.runner2"}},
	}
	for _, c := range cases {
		if got := Argv(c.w, c.enable); !reflect.DeepEqual(got, c.want) {
			t.Errorf("Argv(%v,%v) = %q", c.w, c.enable, got)
		}
	}
}

// fakeExec records argv lists and answers from stderr/err.
type fakeExec struct {
	mu     sync.Mutex
	calls  [][]string
	stderr string
	err    error
	block  chan struct{} // when set, Run waits for it
	in     chan struct{} // when set, Run signals entry
}

func (e *fakeExec) Run(ctx context.Context, argv []string) (string, error) {
	e.mu.Lock()
	e.calls = append(e.calls, append([]string(nil), argv...))
	stderr, err, block, in := e.stderr, e.err, e.block, e.in
	e.mu.Unlock()
	if in != nil {
		in <- struct{}{}
	}
	if block != nil {
		<-block
	}
	return stderr, err
}

func (e *fakeExec) n() int { e.mu.Lock(); defer e.mu.Unlock(); return len(e.calls) }
func (e *fakeExec) last() string {
	e.mu.Lock()
	defer e.mu.Unlock()
	if len(e.calls) == 0 {
		return ""
	}
	return strings.Join(e.calls[len(e.calls)-1], " ")
}

const (
	idleBoth = `{"runners":[{"name":"runner2","status":"online","busy":false},{"name":"fw","status":"online","busy":false}]}`
	fwBusy   = `{"runners":[{"name":"runner2","status":"online","busy":false},{"name":"fw","status":"online","busy":true}]}`
	fwOff    = `{"runners":[{"name":"runner2","status":"online","busy":false},{"name":"fw","status":"offline","busy":false}]}`
)

const (
	disableFw     = "sudo -n systemctl disable --now actions.runner.o.fw"
	enableFw      = "sudo -n systemctl enable --now actions.runner.o.fw"
	disableRunner2 = "ssh -o BatchMode=yes -o ConnectTimeout=10 ci@runner2 sudo -n systemctl disable --now actions.runner.o.runner2"
)

type rig struct {
	f   *fake
	p   *Poller
	c   *Controller
	ex  *fakeExec
	now *time.Time
	log *[]string
	gh  *seqGH
}

// seqGH wraps the fake gh; when seq is non-empty, runner-list calls pop from it first.
type seqGH struct {
	*fake
	mu  sync.Mutex
	seq []string
}

func (s *seqGH) Run(ctx context.Context, args ...string) ([]byte, error) {
	if args[1] == runnersPath {
		s.mu.Lock()
		if len(s.seq) > 0 {
			b := s.seq[0]
			s.seq = s.seq[1:]
			s.mu.Unlock()
			return []byte(b), nil
		}
		s.mu.Unlock()
	}
	return s.fake.Run(ctx, args...)
}

func newRig(t *testing.T, runnersBody string) *rig {
	t.Helper()
	f := newFake()
	f.set(reposPath, `[{"name":"a","archived":false}]`)
	f.set(runnersPath, runnersBody)
	f.set(runsA, runs())
	now := time.Date(2026, 11, 16, 12, 0, 0, 0, time.UTC)
	gh := &seqGH{fake: f}
	p := New(gh, func() time.Time { return now }, []string{"o"})
	cfg := ParseConfig(strings.NewReader("o fw local\no runner2 ssh ci@runner2\n"), func(string, ...any) {})
	ex := &fakeExec{}
	var logs []string
	var lmu sync.Mutex
	c := NewController(cfg, ex, p, func() time.Time { return now }, func(f string, a ...any) {
		lmu.Lock()
		logs = append(logs, f)
		lmu.Unlock()
	})
	p.Poll(context.Background())
	return &rig{f: f, p: p, c: c, ex: ex, now: &now, log: &logs, gh: gh}
}

func (r *rig) runner(name string) RunnerInfo {
	for _, ri := range r.p.Snapshot().Runners {
		if ri.Name == name {
			return ri
		}
	}
	return RunnerInfo{}
}

func (r *rig) do(t *testing.T, name, action string) Result {
	t.Helper()
	res, err := r.c.Do(context.Background(), name, action, "test")
	if err != nil {
		t.Fatalf("Do(%s,%s): %v", name, action, err)
	}
	return res
}

func TestSwitchFlagOnlyForConfigured(t *testing.T) {
	r := newRig(t, `{"runners":[{"name":"fw","status":"online","busy":false},{"name":"other","status":"online","busy":false}]}`)
	if !r.runner("fw").Switch || r.runner("other").Switch {
		t.Fatalf("%+v", r.p.Snapshot().Runners)
	}
}

func TestUnknownRunnerAndActionNeverExec(t *testing.T) {
	r := newRig(t, idleBoth)
	if _, err := r.c.Do(context.Background(), "nope", "off", "test"); !errors.Is(err, ErrUnknownRunner) {
		t.Errorf("err = %v", err)
	}
	if _, err := r.c.Do(context.Background(), "fw; id", "off", "test"); !errors.Is(err, ErrUnknownRunner) {
		t.Errorf("err = %v", err)
	}
	if _, err := r.c.Do(context.Background(), "fw", "restart", "test"); !errors.Is(err, ErrUnknownAction) {
		t.Errorf("err = %v", err)
	}
	if r.ex.n() != 0 {
		t.Fatalf("exec called: %v", r.ex.calls)
	}
}

func TestOffIdleStopsNowUsingAFreshCheck(t *testing.T) {
	// The cached snapshot says busy; the fresh check says idle: stop.
	r := newRig(t, fwBusy)
	r.gh.seq = []string{idleBoth}
	res := r.do(t, "fw", "off")
	if r.ex.last() != disableFw || r.ex.n() != 1 {
		t.Fatalf("calls = %v", r.ex.calls)
	}
	if res.Runner != "fw" || res.State != "off" || res.Err != "" {
		t.Errorf("res = %+v", res)
	}
	if got := r.runner("fw"); got.Draining || got.Want != "off" {
		t.Errorf("fw = %+v", got)
	}
}

func TestOffBusyDrainsAndNeverStopsWhileBusy(t *testing.T) {
	r := newRig(t, fwBusy)
	res := r.do(t, "fw", "off")
	if res.State != "draining" || r.ex.n() != 0 {
		t.Fatalf("res %+v calls %v", res, r.ex.calls)
	}
	if got := r.runner("fw"); !got.Draining || !got.Busy {
		t.Fatalf("fw = %+v", got)
	}
	for i := 0; i < 5; i++ { // many polls, still busy: no Exec
		r.p.Poll(context.Background())
	}
	if r.ex.n() != 0 {
		t.Fatalf("exec while busy: %v", r.ex.calls)
	}
	// GitHub shows idle: the poll sees it, the confirming fresh check agrees, stop.
	r.f.set(runnersPath, idleBoth)
	r.p.Poll(context.Background())
	if r.ex.n() != 1 || r.ex.last() != disableFw {
		t.Fatalf("calls = %v", r.ex.calls)
	}
	if got := r.runner("fw"); got.Draining || got.Want != "off" {
		t.Errorf("fw = %+v", got)
	}
	r.p.Poll(context.Background())
	if r.ex.n() != 1 {
		t.Errorf("second stop: %v", r.ex.calls)
	}
}

func TestDrainConfirmationBusyAgainNoStop(t *testing.T) {
	r := newRig(t, fwBusy)
	r.do(t, "fw", "off")
	// the poll's own check says idle, the confirming check says busy again
	r.gh.seq = []string{idleBoth, fwBusy}
	r.p.Poll(context.Background())
	if r.ex.n() != 0 {
		t.Fatalf("stopped on a busy confirmation: %v", r.ex.calls)
	}
	if !r.runner("fw").Draining {
		t.Error("drain lost")
	}
}

func TestFreshCheckFailureNeverStops(t *testing.T) {
	r := newRig(t, idleBoth)
	r.f.mu.Lock()
	r.f.err = errors.New("boom")
	r.f.mu.Unlock()
	res, err := r.c.Do(context.Background(), "fw", "off", "test")
	if err != nil || res.Err == "" {
		t.Fatalf("res %+v err %v", res, err)
	}
	if r.ex.n() != 0 {
		t.Fatalf("exec after failed check: %v", r.ex.calls)
	}
}

func TestCancelDrain(t *testing.T) {
	r := newRig(t, fwBusy)
	r.do(t, "fw", "off")
	res := r.do(t, "fw", "cancel-drain")
	if res.State == "draining" || r.runner("fw").Draining {
		t.Fatalf("res %+v", res)
	}
	r.f.set(runnersPath, idleBoth)
	r.p.Poll(context.Background())
	if r.ex.n() != 0 {
		t.Fatalf("cancelled drain stopped the runner: %v", r.ex.calls)
	}
	// cancel-drain with nothing draining is a no-op
	r.do(t, "fw", "cancel-drain")
	if r.ex.n() != 0 {
		t.Fatal("exec")
	}
}

func TestSecondOffCancelsDrain(t *testing.T) {
	r := newRig(t, fwBusy)
	r.do(t, "fw", "off")
	r.do(t, "fw", "off")
	if r.runner("fw").Draining {
		t.Fatal("still draining")
	}
	r.f.set(runnersPath, idleBoth)
	r.p.Poll(context.Background())
	if r.ex.n() != 0 {
		t.Fatalf("exec: %v", r.ex.calls)
	}
}

func TestOnWhileDrainingIsCancelDrain(t *testing.T) {
	r := newRig(t, fwBusy)
	r.do(t, "fw", "off")
	r.do(t, "fw", "on")
	if r.runner("fw").Draining || r.ex.n() != 0 {
		t.Fatalf("draining %v calls %v", r.runner("fw").Draining, r.ex.calls)
	}
	r.f.set(runnersPath, idleBoth)
	r.p.Poll(context.Background())
	if r.ex.n() != 0 {
		t.Fatalf("exec: %v", r.ex.calls)
	}
}

func TestOnEnables(t *testing.T) {
	r := newRig(t, fwOff)
	res := r.do(t, "fw", "on")
	if r.ex.last() != enableFw || res.State != "on" {
		t.Fatalf("res %+v calls %v", res, r.ex.calls)
	}
	if got := r.runner("fw"); got.Want != "on" {
		t.Errorf("fw = %+v", got)
	}
}

func TestSSHRunnerArgv(t *testing.T) {
	r := newRig(t, idleBoth)
	r.do(t, "runner2", "off")
	if r.ex.last() != disableRunner2 {
		t.Fatalf("argv = %q", r.ex.last())
	}
}

func TestCommandFailureShowsFirstStderrLine(t *testing.T) {
	r := newRig(t, idleBoth)
	r.ex.stderr = "sudo: a password is required\nsecond line"
	r.ex.err = errors.New("exit status 1")
	res := r.do(t, "fw", "off")
	if res.Err != "sudo: a password is required" {
		t.Fatalf("res = %+v", res)
	}
	if got := r.runner("fw"); got.Err != "sudo: a password is required" || got.Want != "" {
		t.Errorf("fw = %+v", got)
	}
	// the error clears on the next attempt
	r.ex.err, r.ex.stderr = nil, ""
	r.do(t, "fw", "off")
	if r.runner("fw").Err != "" {
		t.Errorf("err stuck: %+v", r.runner("fw"))
	}
}

func TestFailureWithoutStderrUsesError(t *testing.T) {
	r := newRig(t, idleBoth)
	r.ex.err = errors.New("signal: killed")
	if res := r.do(t, "fw", "off"); res.Err != "signal: killed" {
		t.Fatalf("res = %+v", res)
	}
}

func TestStateMismatchAfter90s(t *testing.T) {
	r := newRig(t, idleBoth) // GitHub keeps saying online after Off
	r.do(t, "fw", "off")
	*r.now = r.now.Add(89 * time.Second)
	if e := r.runner("fw").Err; e != "" {
		t.Fatalf("early err %q", e)
	}
	*r.now = r.now.Add(1 * time.Second)
	if e := r.runner("fw").Err; e != "still online after Off" {
		t.Fatalf("err = %q", e)
	}
	// GitHub catches up: the error goes
	r.f.set(runnersPath, fwOff)
	r.p.Poll(context.Background())
	if e := r.runner("fw").Err; e != "" {
		t.Fatalf("err stuck %q", e)
	}
}

func TestStateMismatchAfterOn(t *testing.T) {
	r := newRig(t, fwOff)
	r.do(t, "fw", "on")
	*r.now = r.now.Add(90 * time.Second)
	if e := r.runner("fw").Err; e != "still offline after On" {
		t.Fatalf("err = %q", e)
	}
}

func TestFlipPollsAgainSoon(t *testing.T) {
	r := newRig(t, idleBoth)
	r.do(t, "fw", "off")
	d, ok := r.p.takeSoon()
	if !ok || d != 5*time.Second {
		t.Fatalf("soon = %v %v", d, ok)
	}
}

func TestSubscribersHearDrainChanges(t *testing.T) {
	r := newRig(t, fwBusy)
	ch, cancel := r.p.Subscribe()
	defer cancel()
	r.do(t, "fw", "off")
	select {
	case <-ch:
	default:
		t.Fatal("no signal when draining began")
	}
	r.do(t, "fw", "cancel-drain")
	select {
	case <-ch:
	default:
		t.Fatal("no signal when draining ended")
	}
}

func TestConcurrentFlipsRunOneCommand(t *testing.T) {
	r := newRig(t, idleBoth)
	r.ex.block = make(chan struct{})
	r.ex.in = make(chan struct{}, 4)
	done := make(chan error, 1)
	go func() { _, err := r.c.Do(context.Background(), "fw", "off", "a"); done <- err }()
	<-r.ex.in
	if _, err := r.c.Do(context.Background(), "fw", "off", "b"); !errors.Is(err, ErrBusy) {
		t.Errorf("second flip err = %v", err)
	}
	if _, err := r.c.Do(context.Background(), "fw", "on", "b"); !errors.Is(err, ErrBusy) {
		t.Errorf("on during command err = %v", err)
	}
	if got := r.runner("fw"); !got.Pending {
		t.Errorf("pending = %+v", got)
	}
	close(r.ex.block)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if r.ex.n() != 1 {
		t.Fatalf("calls = %v", r.ex.calls)
	}
}

func TestCommandHasTimeout(t *testing.T) {
	r := newRig(t, idleBoth)
	var dl time.Time
	var ok bool
	r.c.ex = deadlineExec{&dl, &ok}
	r.do(t, "fw", "off")
	if !ok || time.Until(dl) > 61*time.Second || time.Until(dl) < 55*time.Second {
		t.Errorf("deadline %v %v", dl, ok)
	}
}

type deadlineExec struct {
	dl *time.Time
	ok *bool
}

func (d deadlineExec) Run(ctx context.Context, _ []string) (string, error) {
	*d.dl, *d.ok = ctx.Deadline()
	return "", nil
}

func TestFlipsAreLogged(t *testing.T) {
	r := newRig(t, idleBoth)
	r.do(t, "fw", "off")
	if len(*r.log) == 0 {
		t.Fatal("nothing logged")
	}
}

// stepGH answers runner-list calls from a script: call number n (1-based, counted
// from arming) gets step n; a step may block. Anything else goes to the inner Runner.
type stepGH struct {
	Runner
	mu    sync.Mutex
	n     int
	steps []func() string
}

func (s *stepGH) Run(ctx context.Context, args ...string) ([]byte, error) {
	if args[1] == runnersPath {
		s.mu.Lock()
		i := s.n
		s.n++
		var step func() string
		if i < len(s.steps) {
			step = s.steps[i]
		}
		s.mu.Unlock()
		if step != nil {
			return []byte(step()), nil
		}
	}
	return s.Runner.Run(ctx, args...)
}

func TestStaleDrainCheckAfterCancelAndReDrainNeverStops(t *testing.T) {
	r := newRig(t, fwBusy)
	r.do(t, "fw", "off") // draining
	entered, release := make(chan struct{}), make(chan struct{})
	r.p.r = &stepGH{Runner: r.gh, steps: []func() string{
		func() string { return idleBoth },                            // the poll itself: idle
		func() string { close(entered); <-release; return idleBoth }, // afterPoll's fresh check, held in flight
		func() string { return fwBusy },                              // the user's Off check: a job got assigned
	}}
	done := make(chan struct{})
	go func() { r.p.Poll(context.Background()); close(done) }()
	<-entered
	r.do(t, "fw", "cancel-drain")
	if res := r.do(t, "fw", "off"); res.State != "draining" {
		t.Fatalf("Off on a busy runner: %+v", res)
	}
	close(release) // the stale idle answer lands now
	<-done
	if r.ex.n() != 0 {
		t.Fatalf("stopped on a stale idle answer: %v", r.ex.calls)
	}
	if !r.runner("fw").Draining {
		t.Error("drain lost")
	}
}

func TestOffWhenGitHubDoesNotListTheRunnerDoesNothing(t *testing.T) {
	r := newRig(t, `{"runners":[{"name":"runner2","status":"online","busy":false}]}`)
	res := r.do(t, "fw", "off")
	if r.ex.n() != 0 {
		t.Fatalf("exec for an unlisted runner: %v", r.ex.calls)
	}
	if res.Err == "" || !strings.Contains(res.Err, "not listed by GitHub") {
		t.Fatalf("res = %+v", res)
	}
}

func TestDrainingRunnerDroppedFromGitHubListCancelsDrain(t *testing.T) {
	r := newRig(t, fwBusy)
	r.do(t, "fw", "off")
	r.f.set(runnersPath, `{"runners":[{"name":"runner2","status":"online","busy":false}]}`)
	r.p.Poll(context.Background())
	if r.ex.n() != 0 {
		t.Fatalf("exec: %v", r.ex.calls)
	}
	res := r.c.result("fw")
	if res.State == "draining" || !strings.Contains(res.Err, "not listed by GitHub; drain cancelled") {
		t.Fatalf("res = %+v", res)
	}
	if r.c.st["fw"].gen < 2 {
		t.Errorf("gen not bumped: %d", r.c.st["fw"].gen)
	}
}
