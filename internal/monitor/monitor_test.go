package monitor

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ezjones/tyson-v1/internal/hc"
	"github.com/ezjones/tyson-v1/internal/issues"
	"github.com/ezjones/tyson-v1/internal/model"
	"github.com/ezjones/tyson-v1/internal/paths"
)

// ghFake answers gh with fixtures; anything else is an error.
type ghFake struct{ out map[string]string }

func (g ghFake) Run(_ context.Context, args ...string) ([]byte, error) {
	if s, ok := g.out[strings.Join(args, " ")]; ok {
		return []byte(s), nil
	}
	return nil, errors.New("no fixture")
}

type machine struct {
	t     *testing.T
	roots paths.Roots
	now   time.Time
}

func newMachine(t *testing.T) *machine {
	t.Helper()
	d := t.TempDir()
	now := time.Now()
	m := &machine{t: t, now: now}
	m.roots = paths.Roots{
		GitRepos: filepath.Join(d, "gitrepos"), ClaudeProjects: filepath.Join(d, "projects"),
		Proc: filepath.Join(d, "proc"), Home: d, RuntimeDir: filepath.Join(d, "run"),
		CacheDir: filepath.Join(d, "cache"), StateDir: filepath.Join(d, "state"),
		ShareDir: filepath.Join(d, "share"), Now: func() time.Time { return now },
	}
	m.mkdir(m.roots.GitRepos)
	m.mkdir(m.roots.Proc)
	return m
}

func (m *machine) mkdir(p string) {
	m.t.Helper()
	if err := os.MkdirAll(p, 0o755); err != nil {
		m.t.Fatal(err)
	}
}

func (m *machine) write(p, s string) {
	m.t.Helper()
	m.mkdir(filepath.Dir(p))
	if err := os.WriteFile(p, []byte(s), 0o644); err != nil {
		m.t.Fatal(err)
	}
}

func (m *machine) appendTo(p, s string) {
	m.t.Helper()
	f, err := os.OpenFile(p, os.O_APPEND|os.O_WRONLY|os.O_CREATE, 0o644)
	if err != nil {
		m.t.Fatal(err)
	}
	defer f.Close()
	if _, err := f.WriteString(s); err != nil {
		m.t.Fatal(err)
	}
}

func (m *machine) repo(name string) string {
	d := filepath.Join(m.roots.GitRepos, name)
	m.mkdir(filepath.Join(d, ".superpowers", "loop"))
	return d
}

func (m *machine) runID(ago time.Duration) string { return m.now.Add(-ago).Format("20060102-150405") }

func (m *machine) runDir(repo, id string) string {
	return filepath.Join(m.roots.GitRepos, repo, ".superpowers", "loop", id)
}

// run writes a run.log and returns the run dir.
func (m *machine) run(repo, id string, lines ...string) string {
	m.repo(repo)
	dir := m.runDir(repo, id)
	m.write(filepath.Join(dir, "run.log"), strings.Join(lines, "\n")+"\n")
	return dir
}

func startLine(repo, id, scope string) string {
	dir := filepath.Join("/x", repo, ".superpowers", "loop", id)
	return fmt.Sprintf("step-loop: run %s over %s in /x/%s, logs in %s (touch %s/STOP to stop)", id, scope, repo, dir, dir)
}

func beginLine(n int, item string) string {
	return fmt.Sprintf("step-loop: step %d on %s (Task %d: glow), coordinator opus, started 12:01", n, item, n)
}

func endLine(n int) string {
	return fmt.Sprintf("step-loop: step %d ended 12:09, rc=0, cost $0.50: LOOP: CONTINUE", n)
}

// age sets the mtime of everything under dir.
func (m *machine) age(dir string, d time.Duration) {
	m.t.Helper()
	at := m.now.Add(-d)
	var paths []string
	filepath.Walk(dir, func(p string, _ os.FileInfo, _ error) error { paths = append(paths, p); return nil })
	for i := len(paths) - 1; i >= 0; i-- {
		if err := os.Chtimes(paths[i], at, at); err != nil {
			m.t.Fatal(err)
		}
	}
}

type fp struct {
	pid, ppid int
	argv      []string
	cwd       string
}

// procs rewrites the fake /proc.
func (m *machine) procs(ps ...fp) {
	m.t.Helper()
	os.RemoveAll(m.roots.Proc)
	m.mkdir(m.roots.Proc)
	m.write(filepath.Join(m.roots.Proc, "stat"), "btime 1700000000\n")
	for _, p := range ps {
		d := filepath.Join(m.roots.Proc, fmt.Sprint(p.pid))
		m.write(filepath.Join(d, "stat"), fmt.Sprintf("%d (x) S %d %d %s\n", p.pid, p.ppid, p.pid, strings.Repeat("0 ", 17)))
		m.write(filepath.Join(d, "cmdline"), strings.Join(p.argv, "\x00")+"\x00")
		if p.cwd != "" {
			if err := os.Symlink(p.cwd, filepath.Join(d, "cwd")); err != nil {
				m.t.Fatal(err)
			}
		}
	}
}

func (m *machine) engineProcs(repo, id, scope string, step int, extra ...fp) []fp {
	dir := m.runDir(repo, id)
	rd := filepath.Join(m.roots.GitRepos, repo)
	ps := []fp{{pid: 10, ppid: 1, argv: []string{"bash", filepath.Join(dir, "engine", "step-loop.sh"), scope}, cwd: rd}}
	if step > 0 {
		ps = append(ps, fp{pid: 11, ppid: 10, argv: []string{"claude", "-p", "--name", fmt.Sprintf("step-loop %s #%d %s#%d glow", id, step, repo, step+2)}, cwd: rd})
	}
	return append(ps, extra...)
}

func jl(v any) string {
	b, _ := json.Marshal(v)
	return string(b) + "\n"
}

func (m *machine) ts(ago time.Duration) string {
	return m.now.Add(-ago).UTC().Format("2006-01-02T15:04:05.000Z")
}

func (m *machine) say(ago time.Duration, text string) string {
	return jl(map[string]any{"type": "assistant", "timestamp": m.ts(ago), "message": map[string]any{
		"model": "claude-opus-5-5", "role": "assistant", "content": []any{map[string]any{"type": "text", "text": text}}}})
}

func (m *machine) tool(ago time.Duration, id, cmd string) string {
	return jl(map[string]any{"type": "assistant", "timestamp": m.ts(ago), "message": map[string]any{
		"model": "claude-sonnet-5-5", "role": "assistant", "content": []any{map[string]any{"type": "tool_use", "id": id, "name": "Bash", "input": map[string]any{"command": cmd}}}}})
}

// session writes a transcript whose first line is the custom-title.
func (m *machine) session(workdir, sid, title, body string) string {
	p := filepath.Join(m.roots.ClaudeProjects, paths.Slug(workdir), sid+".jsonl")
	m.write(p, jl(map[string]string{"type": "custom-title", "customTitle": title, "sessionId": sid})+body)
	return p
}

func (m *machine) cache(extra map[string]string) *issues.Cache {
	out := map[string]string{}
	for k, v := range extra {
		out[k] = v
	}
	return issues.NewCache(ghFake{out}, m.roots.Now, "")
}

func waitFor(t *testing.T, what string, ok func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if ok() {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s", what)
}

// legacyRunning sets up one running shared loop with a transcript and an agent.
func legacyRunning(t *testing.T) (*machine, string) {
	m := newMachine(t)
	repo := m.repo("shimmer")
	id := m.runID(20 * time.Minute)
	dir := m.run("shimmer", id, startLine("shimmer", id, "canvas"), beginLine(1, "shimmer#3"))
	m.write(filepath.Join(dir, "step-1.json"), "")
	m.procs(m.engineProcs("shimmer", id, "canvas", 1)...)
	title := "step-loop " + id + " #1 shimmer#3 glow"
	sess := m.session(filepath.Join(repo, ".worktrees", "canvas"), "s1", title,
		m.say(5*time.Minute, "reading the plan")+m.tool(2*time.Minute, "tu1", "go test ./..."))
	sub := strings.TrimSuffix(sess, ".jsonl") + "/subagents"
	m.write(filepath.Join(sub, "agent-a1.meta.json"), `{"agentType":"general-purpose","description":"implement glow","model":"sonnet"}`)
	m.write(filepath.Join(sub, "agent-a1.jsonl"), m.tool(30*time.Second, "tu2", "go build ./..."))
	return m, id
}

func TestMonitorFixtureMachine(t *testing.T) {
	m, _ := legacyRunning(t)
	mon := New(m.roots, m.cache(nil), "")
	if err := mon.Poll(context.Background()); err != nil {
		t.Fatal(err)
	}
	loops := mon.Snapshot()
	if len(loops) != 1 {
		t.Fatalf("loops = %+v", loops)
	}
	l := loops[0]
	if l.State != "running" || l.Repo != "shimmer" || l.Scope != "canvas" || l.ID != "shimmer/canvas" || l.Item != "shimmer#3" {
		t.Errorf("loop = %+v", l)
	}
	if l.Stage == nil || l.Stage.Who != "implementer" {
		t.Errorf("stage = %+v", l.Stage)
	}
	if len(l.Steps) != 1 || l.Steps[0].End != "live" {
		t.Errorf("steps = %+v", l.Steps)
	}
	d, ok := mon.Loop(l.ID, 0)
	if !ok || len(d.Feed) == 0 || d.StepN != 1 {
		t.Fatalf("detail ok=%v %+v", ok, d)
	}
	if strings.Contains(fmt.Sprint(d.Feed), "tool_result") {
		t.Error("feed shows tool results")
	}
	if _, ok := mon.Loop("nope/none", 0); ok {
		t.Error("unknown loop found")
	}
}

type hcFixture struct {
	m      *machine
	fake   *hc.Fake
	sock   string
	id     string
	runDir string
	logP   string
}

func newHCFixture(t *testing.T) *hcFixture {
	m := newMachine(t)
	repo := m.repo("shimmer")
	run := m.runID(20 * time.Minute)
	loop := "shimmer-canvas"
	dir := m.runDir("shimmer", run)
	m.mkdir(dir)
	m.write(filepath.Join(dir, "step-1.json"), "")
	m.write(filepath.Join(m.roots.StateDir, "loops", loop, "start.json"),
		`{"id":"shimmer-canvas","repo":"shimmer","repoDir":"`+repo+`","scope":"canvas","family":"shared","started":"`+m.now.Add(-30*time.Minute).Format(time.RFC3339)+`","terminal":"t7"}`)
	logs := filepath.Join(m.roots.ShareDir, "logs", loop)
	logP := filepath.Join(logs, "wrapper.log")
	m.write(logP, startLine("shimmer", run, "canvas")+"\r\n"+beginLine(1, "shimmer#3")+"\r\n")
	m.write(filepath.Join(logs, "wrapper.run.json"), `{"run":"`+run+`","runDir":"`+dir+`"}`)
	m.procs(
		fp{pid: 100, ppid: 1, argv: []string{"hc-holder"}},
		fp{pid: 101, ppid: 100, argv: []string{"/usr/bin/tyson", "engine", "--loop", loop, "--log-dir", logs, "--", "script", "canvas"}},
		fp{pid: 102, ppid: 101, argv: []string{"bash", filepath.Join(dir, "engine", "step-loop.sh"), "canvas"}, cwd: repo},
		fp{pid: 103, ppid: 102, argv: []string{"claude", "-p", "--name", "step-loop " + run + " #1 shimmer#3 glow"}, cwd: repo},
	)
	fake, sock := hc.NewFake(t)
	fake.Add(hc.Terminal{Address: "t7", Name: "ty-" + loop, State: "live", Pid: 100, CreatedMs: m.now.Add(-30 * time.Minute).UnixMilli(),
		Labels: map[string]string{"tyson": "loop", "tyson.loop": loop, "tyson.repo": "shimmer", "tyson.scope": "canvas", "tyson.family": "shared"}})
	return &hcFixture{m: m, fake: fake, sock: sock, id: loop, runDir: dir, logP: logP}
}

// stop appends the STOP line and removes the processes.
func (f *hcFixture) stop() {
	f.m.appendTo(f.logP, "step-loop: STOP file found; stopping before step 2\r\n")
	f.m.procs()
}

func runMonitor(t *testing.T, mon *Monitor) (cancel func()) {
	t.Helper()
	ctx, cancelCtx := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { mon.Run(ctx); close(done) }()
	var once bool
	cancel = func() {
		if once {
			return
		}
		once = true
		cancelCtx()
		select {
		case <-done:
		case <-time.After(2 * time.Second):
			t.Error("Run did not exit on ctx end")
		}
	}
	t.Cleanup(cancel)
	return cancel
}

func TestMonitorHCLoop(t *testing.T) {
	f := newHCFixture(t)
	mon := New(f.m.roots, f.m.cache(nil), f.sock)
	mon.every = time.Hour
	mon.debounce = 10 * time.Millisecond
	cancel := runMonitor(t, mon)
	waitFor(t, "first poll", func() bool { return mon.polls.Load() >= 1 })
	loops := mon.Snapshot()
	if len(loops) != 1 || loops[0].State != "running" || loops[0].Scope != "canvas" || mon.HC() != "ok" {
		t.Fatalf("hc=%s loops = %+v", mon.HC(), loops)
	}
	// the stream is only a trigger: a status change starts a Poll
	waitFor(t, "subscription", func() bool {
		for _, c := range f.fake.Calls() {
			if c.Method == "events.subscribe" {
				return true
			}
		}
		return false
	})
	n := mon.polls.Load()
	f.fake.SetStatus("t7", "working", "step 1")
	waitFor(t, "poll after SetStatus", func() bool { return mon.polls.Load() > n })

	f.stop()
	f.fake.Finish("t7", "exited", 2)
	waitFor(t, "stopped", func() bool {
		l := mon.Snapshot()
		return len(l) == 1 && l[0].State == "stopped"
	})
	if l := mon.Snapshot(); len(l) != 1 {
		t.Fatalf("run folder listed twice: %+v", l)
	}
	cancel()
}

func TestMonitorWithoutHC(t *testing.T) {
	m, _ := legacyRunning(t)
	mon := New(m.roots, m.cache(nil), filepath.Join(m.roots.RuntimeDir, "no-such.sock"))
	if err := mon.Poll(context.Background()); err != nil {
		t.Fatal(err)
	}
	if mon.HC() != "unavailable" {
		t.Errorf("hc = %q", mon.HC())
	}
	if l := mon.Snapshot(); len(l) != 1 || l[0].State != "running" {
		t.Errorf("loops = %+v", l)
	}
}

func TestMonitorReconnectAfterRestart(t *testing.T) {
	f := newHCFixture(t)
	mon := New(f.m.roots, f.m.cache(nil), f.sock)
	mon.every = time.Hour
	mon.debounce = 10 * time.Millisecond
	mon.redial = 10 * time.Millisecond
	runMonitor(t, mon)
	waitFor(t, "first poll", func() bool { return mon.polls.Load() >= 1 })
	waitFor(t, "subscribed", func() bool {
		for _, c := range f.fake.Calls() {
			if c.Method == "events.subscribe" {
				return true
			}
		}
		return false
	})
	n := mon.polls.Load()
	f.fake.Restart()
	// re-dialling the stream starts a fresh Poll with no event at all
	waitFor(t, "poll after restart", func() bool { return mon.polls.Load() > n })
	f.stop()
	f.fake.Finish("t7", "exited", 2)
	waitFor(t, "stopped after restart", func() bool {
		l := mon.Snapshot()
		return len(l) == 1 && l[0].State == "stopped" && mon.HC() == "ok"
	})
}

func TestSnapshotOrder(t *testing.T) {
	m := newMachine(t)
	var ps []fp
	// ended: done, stopped, crashed
	for _, e := range []struct{ repo, last string }{
		{"aaa", "step-loop: nothing in canvas is open; done"},
		{"bbb", "step-loop: STOP file found; stopping before step 2"},
		{"ccc", "step-loop: step 1 ended 12:09, rc=0, cost $0.50: LOOP: CONTINUE"},
	} {
		id := m.runID(3 * time.Hour)
		m.run(e.repo, id, startLine(e.repo, id, "canvas"), beginLine(1, e.repo+"#3"), endLine(1), e.last)
	}
	// alive: waiting (ddd) and running (eee)
	idD := m.runID(time.Hour)
	m.run("ddd", idD, startLine("ddd", idD, "canvas"),
		"step-loop: nothing workable is left in canvas; waiting on you: none", "step-loop: looking again in 10 min (14:22)")
	idE := m.runID(time.Hour)
	dirE := m.run("eee", idE, startLine("eee", idE, "canvas"), beginLine(1, "eee#3"))
	m.write(filepath.Join(dirE, "step-1.json"), "")
	pd := m.engineProcs("ddd", idD, "canvas", 0)
	pe := m.engineProcs("eee", idE, "canvas", 1)
	pe[0].pid, pe[1].pid, pe[1].ppid = 20, 21, 20
	ps = append(pd, pe...)
	m.procs(ps...)

	mon := New(m.roots, m.cache(nil), "")
	if err := mon.Poll(context.Background()); err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, l := range mon.Snapshot() {
		got = append(got, l.Repo+":"+l.State)
	}
	want := "eee:running ddd:waiting ccc:crashed bbb:stopped aaa:done"
	if strings.Join(got, " ") != want {
		t.Errorf("order\n got %v\nwant %s", got, want)
	}

	loops := []model.Loop{
		{ID: "z/1", Repo: "z", State: "done"}, {ID: "b/1", Repo: "b", State: "running"},
		{ID: "a/1", Repo: "a", State: "running"}, {ID: "c/1", Repo: "c", State: "needs-you"},
		{ID: "d/1", Repo: "d", State: "stopped"}, {ID: "e/1", Repo: "e", State: "crashed"},
		{ID: "f/1", Repo: "f", State: "waiting"},
	}
	sortLoops(loops)
	got = nil
	for _, l := range loops {
		got = append(got, l.ID)
	}
	if w := "c/1 a/1 b/1 f/1 e/1 d/1 z/1"; strings.Join(got, " ") != w {
		t.Errorf("sortLoops\n got %v\nwant %s", got, w)
	}
}

func TestEndedOlderThan24hHidden(t *testing.T) {
	m := newMachine(t)
	oldID := m.runID(30 * time.Hour)
	oldDir := m.run("shimmer", oldID, startLine("shimmer", oldID, "canvas"), beginLine(1, "shimmer#3"), endLine(1), "step-loop: nothing in canvas is open; done")
	m.age(oldDir, 30*time.Hour)
	newID := m.runID(2 * time.Hour)
	newDir := m.run("other", newID, startLine("other", newID, "canvas"), beginLine(1, "other#3"), endLine(1), "step-loop: nothing in canvas is open; done")
	m.age(newDir, 2*time.Hour)
	// two ended runs of one repo and scope: only the newest shows
	a, b := m.runID(5*time.Hour), m.runID(4*time.Hour)
	for _, id := range []string{a, b} {
		d := m.run("twice", id, startLine("twice", id, "all"), "step-loop: nothing in all is open; done")
		m.age(d, 4*time.Hour)
	}
	mon := New(m.roots, m.cache(nil), "")
	if err := mon.Poll(context.Background()); err != nil {
		t.Fatal(err)
	}
	var repos []string
	for _, l := range mon.Snapshot() {
		repos = append(repos, l.Repo)
		if l.Repo == "twice" && l.Run != b {
			t.Errorf("twice shows run %s, want %s", l.Run, a)
		}
	}
	if strings.Join(repos, ",") != "other,twice" {
		t.Errorf("shown repos = %v", repos)
	}
	// the old run still feeds the Log
	found := false
	for _, e := range mon.Log(LogFilter{Repo: "shimmer"}) {
		found = found || e.Marker == "started"
	}
	if !found {
		t.Error("old run missing from the log")
	}
}

func TestSubscribeNoBlock(t *testing.T) {
	m, _ := legacyRunning(t)
	mon := New(m.roots, m.cache(nil), "")
	ch, unsub := mon.Subscribe()
	done := make(chan struct{})
	go func() {
		defer close(done)
		for i := 0; i < 500; i++ { // nobody reads ch
			mon.publish(Event{Type: "log", Loop: "x", Data: i})
		}
		mon.Poll(context.Background())
	}()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("a slow subscriber blocked publishing")
	}
	if len(ch) == 0 {
		t.Error("subscriber got no event")
	}
	unsub()
	unsub() // idempotent
	for range ch {
	}
	mon.publish(Event{Type: "loop"}) // after unsubscribe: no panic, no delivery
	// events reach a live subscriber
	ch2, unsub2 := mon.Subscribe()
	defer unsub2()
	mon.publish(Event{Type: "step", Loop: "y"})
	select {
	case ev := <-ch2:
		if ev.Type != "step" || ev.Loop != "y" {
			t.Errorf("event = %+v", ev)
		}
	case <-time.After(time.Second):
		t.Error("no event")
	}
}

func TestLogFilterRepo(t *testing.T) {
	m := newMachine(t)
	for _, r := range []string{"shimmer", "other"} {
		id := m.runID(2 * time.Hour)
		m.run(r, id, startLine(r, id, "canvas"), beginLine(1, r+"#3"), endLine(1), beginLine(2, r+"#4"), endLine(2),
			"step-loop: nothing in canvas is open; done")
	}
	mon := New(m.roots, m.cache(nil), "")
	if err := mon.Poll(context.Background()); err != nil {
		t.Fatal(err)
	}
	all := mon.Log(LogFilter{})
	shimmer := mon.Log(LogFilter{Repo: "shimmer"})
	if len(shimmer) != 4 || len(all) != 8 {
		t.Fatalf("shimmer=%d all=%d", len(shimmer), len(all))
	}
	for _, e := range shimmer {
		if e.Repo != "shimmer" {
			t.Errorf("entry of %s in the shimmer log", e.Repo)
		}
	}
	for i := 1; i < len(all); i++ {
		if all[i].At < all[i-1].At {
			t.Fatal("log not in time order")
		}
	}
	if got := mon.Log(LogFilter{Limit: 3}); len(got) != 3 || got[2] != all[len(all)-1] {
		t.Errorf("limit keeps the newest: %+v", got)
	}
	if got := mon.Log(LogFilter{Since: all[len(all)-1].At + 1}); len(got) != 0 {
		t.Errorf("since: %+v", got)
	}
	byLoop := mon.Log(LogFilter{Loop: shimmer[0].Loop})
	if len(byLoop) != 4 {
		t.Errorf("by loop %q: %d", shimmer[0].Loop, len(byLoop))
	}
	ended := 0
	for _, e := range shimmer {
		if e.Marker == "ok" {
			ended++
		}
	}
	if ended != 2 {
		t.Errorf("end markers = %d", ended)
	}
}

func TestMonitorRestartedLoop(t *testing.T) {
	const oldRun, newRun = "20261114-204848", "20261114-215332"
	m := newMachine(t)
	repo := m.repo("rc")
	loop := "rc-m3"
	oldDir := m.run("rc", oldRun, startLine("rc", oldRun, "m3"), beginLine(1, "rc#3"))
	m.write(filepath.Join(oldDir, "step-1.json"), "")
	newDir := m.run("rc", newRun, startLine("rc", newRun, "m3"), beginLine(1, "rc#3"))
	m.write(filepath.Join(newDir, "step-1.json"), "")
	logs := filepath.Join(m.roots.ShareDir, "logs", loop)
	m.write(filepath.Join(logs, oldRun+".log"), startLine("rc", oldRun, "m3")+"\r\n"+beginLine(1, "rc#3")+"\r\n")
	m.write(filepath.Join(logs, oldRun+".run.json"), `{"run":"`+oldRun+`","runDir":"`+oldDir+`"}`)
	m.write(filepath.Join(logs, oldRun+".outcome.json"), `{"loop":"rc-m3","exit_code":143,"signal":15,"final":""}`)
	m.write(filepath.Join(logs, newRun+".log"), startLine("rc", newRun, "m3")+"\r\n"+beginLine(1, "rc#3")+"\r\n")
	m.write(filepath.Join(logs, newRun+".run.json"), `{"run":"`+newRun+`","runDir":"`+newDir+`"}`)
	m.age(oldDir, 70*time.Minute)
	m.procs(
		fp{pid: 100, ppid: 1, argv: []string{"hc-holder"}},
		fp{pid: 101, ppid: 100, argv: []string{"/usr/bin/tyson", "engine", "--loop", loop, "--log-dir", logs, "--", "script", "m3"}},
		fp{pid: 102, ppid: 101, argv: []string{"bash", filepath.Join(newDir, "engine", "step-loop.sh"), "m3"}, cwd: repo},
		fp{pid: 103, ppid: 102, argv: []string{"claude", "-p", "--name", "step-loop " + newRun + " #1 rc#3 glow"}, cwd: repo},
	)
	labels := map[string]string{"tyson": "loop", "tyson.loop": loop, "tyson.repo": "rc", "tyson.scope": "m3", "tyson.family": "shared"}
	fake, sock := hc.NewFake(t)
	fake.Add(hc.Terminal{Address: "t3q", Name: "ty-" + loop, State: "finished", CreatedMs: m.now.Add(-90 * time.Minute).UnixMilli(), Labels: labels})
	fake.Add(hc.Terminal{Address: "t3t", Name: "ty-" + loop, State: "live", Pid: 100, CreatedMs: m.now.Add(-30 * time.Minute).UnixMilli(), Labels: labels})
	m.write(filepath.Join(m.roots.StateDir, "loops", loop, "start.json"),
		`{"id":"rc-m3","repo":"rc","repoDir":"`+repo+`","scope":"m3","family":"shared","started":"`+m.now.Add(-30*time.Minute).Format(time.RFC3339)+`","terminal":"t3t"}`)

	mon := New(m.roots, m.cache(nil), sock)
	if err := mon.Poll(context.Background()); err != nil {
		t.Fatal(err)
	}
	var running, stopped int
	for _, l := range mon.Snapshot() {
		switch {
		case strings.HasSuffix(l.ID, "@"+newRun):
			if l.State != "running" {
				t.Errorf("new row = %+v", l)
			}
			running++
		case strings.HasSuffix(l.ID, "@"+oldRun):
			if l.State != "stopped" || l.Phase != "killed (TERM)" {
				t.Errorf("old row = %+v", l)
			}
			stopped++
		default:
			t.Errorf("unexpected row %+v", l)
		}
		if l.State == "crashed" {
			t.Errorf("crashed row %+v", l)
		}
	}
	if running != 1 || stopped != 1 {
		t.Errorf("running=%d stopped=%d: %+v", running, stopped, mon.Snapshot())
	}
}

func TestLoopHasProgress(t *testing.T) {
	const view = `{"title":"Shimmer: Task 3: glow","url":"u","state":"OPEN","labels":[{"name":"m3-kit"}],"body":"","comments":[],"projectItems":[]}`
	const bare = `{"title":"Shimmer: Task 3: glow","url":"u","state":"OPEN","labels":[],"body":"","comments":[],"projectItems":[]}`
	const rows = `[{"number":1,"state":"CLOSED","title":"X: Task 1: a"},{"number":2,"state":"CLOSED","title":"X: Task 2: a"},
{"number":3,"state":"CLOSED","title":"X: Task 3: a"},{"number":4,"state":"OPEN","title":"X: Task 4: a"},
{"number":5,"state":"OPEN","title":"X: Task 5: a"},{"number":6,"state":"OPEN","title":"tracking"}]`
	viewArgs := "issue view 3 -R acme/shimmer --json title,url,state,labels,body,comments,projectItems"
	listArgs := "issue list -R acme/shimmer --label m3-kit --state all --json number,state,title --limit 1000"
	for _, tc := range []struct {
		scope, view string
		want        *model.Progress
	}{
		{"canvas", view, &model.Progress{Plan: "m3-kit", Done: 3, Total: 5}},
		{"#12", bare, nil},
	} {
		m, _ := legacyRunningScope(t, tc.scope)
		mon := New(m.roots, m.cache(map[string]string{viewArgs: tc.view, listArgs: rows,
			"issue list -R acme/shimmer --label waiting-on-you --state open --json number": "[]"}), "")
		if err := mon.Poll(context.Background()); err != nil {
			t.Fatal(err)
		}
		loops := mon.Snapshot()
		if len(loops) != 1 {
			t.Fatalf("%s: loops = %+v", tc.scope, loops)
		}
		got := loops[0].Progress
		if (got == nil) != (tc.want == nil) || (got != nil && *got != *tc.want) {
			t.Errorf("scope %s: progress = %+v, want %+v", tc.scope, got, tc.want)
		}
	}
}

// legacyRunningScope is legacyRunning over the given scope.
func legacyRunningScope(t *testing.T, scope string) (*machine, string) {
	m := newMachine(t)
	repo := m.repo("shimmer")
	m.write(filepath.Join(repo, "tools", "loop.conf"), "OWNER=acme\n")
	id := m.runID(20 * time.Minute)
	dir := m.run("shimmer", id, startLine("shimmer", id, scope), beginLine(1, "shimmer#3"))
	m.write(filepath.Join(dir, "step-1.json"), "")
	m.procs(m.engineProcs("shimmer", id, scope, 1)...)
	return m, id
}

// A scope that is not a plan label (mediakit#354) finds no task issues: no 0/0 progress.
func TestLoopNoProgressWithoutTasks(t *testing.T) {
	const bare = `{"title":"Shimmer: Task 3: glow","url":"u","state":"OPEN","labels":[],"body":"","comments":[],"projectItems":[]}`
	m, _ := legacyRunningScope(t, "shimmer#9")
	mon := New(m.roots, m.cache(map[string]string{
		"issue view 3 -R acme/shimmer --json title,url,state,labels,body,comments,projectItems":         bare,
		"issue list -R acme/shimmer --label shimmer#9 --state all --json number,state,title --limit 1000": "[]",
		"issue list -R acme/shimmer --label waiting-on-you --state open --json number":                  "[]"}), "")
	if err := mon.Poll(context.Background()); err != nil {
		t.Fatal(err)
	}
	loops := mon.Snapshot()
	if len(loops) != 1 || loops[0].Progress != nil {
		t.Fatalf("loops = %+v, want one loop with no progress", loops)
	}
}

// A step title resolved from its transcript is remembered: the transcript is
// not searched again, so it still shows after the file is gone.
func TestStepTitleResolvedOnce(t *testing.T) {
	m, id := legacyRunning(t)
	dir := m.runDir("shimmer", id)
	m.write(filepath.Join(dir, "run.log"), startLine("shimmer", id, "canvas")+"\n")
	m.procs(m.engineProcs("shimmer", id, "canvas", 0)[:1]...)
	mon := New(m.roots, m.cache(nil), "")
	if err := mon.Poll(context.Background()); err != nil {
		t.Fatal(err)
	}
	item := func() string {
		ls := mon.Snapshot()
		if len(ls) != 1 || len(ls[0].Steps) != 1 {
			t.Fatalf("loops = %+v", ls)
		}
		return ls[0].Steps[0].Item
	}
	if got := item(); got == "" {
		t.Fatal("title not resolved from the transcript")
	}
	want := item()
	if err := os.RemoveAll(filepath.Join(m.roots.ClaudeProjects)); err != nil {
		t.Fatal(err)
	}
	if err := mon.Poll(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := item(); got != want {
		t.Fatalf("item after transcript gone = %q, want %q", got, want)
	}
}
