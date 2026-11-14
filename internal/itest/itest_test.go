// Package itest runs the whole observe stack over one fixture machine: fake
// /proc, fake gh, fake hc, synthetic run folders and transcripts, all under
// t.TempDir(). It reads nothing of the real machine.
package itest

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ezjones/tyson-loop/internal/api"
	"github.com/ezjones/tyson-loop/internal/hc"
	"github.com/ezjones/tyson-loop/internal/issues"
	"github.com/ezjones/tyson-loop/internal/monitor"
	"github.com/ezjones/tyson-loop/internal/paths"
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

func testdata(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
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
	var all []string
	filepath.Walk(dir, func(p string, _ os.FileInfo, _ error) error { all = append(all, p); return nil })
	for i := len(all) - 1; i >= 0; i-- {
		if err := os.Chtimes(all[i], at, at); err != nil {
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

func (m *machine) tool(ago time.Duration, id, name string, input map[string]any) string {
	return jl(map[string]any{"type": "assistant", "timestamp": m.ts(ago), "message": map[string]any{
		"model": "claude-sonnet-5-5", "role": "assistant", "content": []any{map[string]any{"type": "tool_use", "id": id, "name": name, "input": input}}}})
}

func (m *machine) result(ago time.Duration, id, content string) string {
	return jl(map[string]any{"type": "user", "timestamp": m.ts(ago), "message": map[string]any{
		"role": "user", "content": []any{map[string]any{"type": "tool_result", "tool_use_id": id, "content": content}}}})
}

// session writes a transcript whose first line is the custom-title.
func (m *machine) session(workdir, sid, title, body string) string {
	p := filepath.Join(m.roots.ClaudeProjects, paths.Slug(workdir), sid+".jsonl")
	m.write(p, jl(map[string]string{"type": "custom-title", "customTitle": title, "sessionId": sid})+body)
	return p
}

// agent adds one subagent transcript to a session.
func (m *machine) agent(sess, id, agentType, desc, body string) {
	sub := strings.TrimSuffix(sess, ".jsonl") + "/subagents"
	m.write(filepath.Join(sub, "agent-"+id+".meta.json"),
		fmt.Sprintf(`{"agentType":%q,"description":%q,"model":"sonnet"}`, agentType, desc))
	m.write(filepath.Join(sub, "agent-"+id+".jsonl"), body)
}

// hcLoop writes start.json, the wrapper log and the run record of an hc loop.
func (m *machine) hcLoop(id, repo, scope, family, term, run, runDir string, log ...string) {
	m.write(filepath.Join(m.roots.StateDir, "loops", id, "start.json"), fmt.Sprintf(
		`{"id":%q,"repo":%q,"repoDir":%q,"scope":%q,"family":%q,"started":%q,"terminal":%q}`,
		id, repo, filepath.Join(m.roots.GitRepos, repo), scope, family, m.now.Add(-30*time.Minute).Format(time.RFC3339), term))
	logs := filepath.Join(m.roots.ShareDir, "logs", id)
	m.write(filepath.Join(logs, "wrapper.log"), strings.Join(log, "\r\n")+"\r\n")
	m.write(filepath.Join(logs, "wrapper.run.json"), fmt.Sprintf(`{"run":%q,"runDir":%q}`, run, runDir))
}

func (m *machine) term(addr, loop, repo, scope, family string) hc.Terminal {
	return hc.Terminal{Address: addr, Name: "ty-" + loop, State: "live", Pid: 100, CreatedMs: m.now.Add(-30 * time.Minute).UnixMilli(),
		Labels: map[string]string{"tyson": "loop", "tyson.loop": loop, "tyson.repo": repo, "tyson.scope": scope, "tyson.family": family}}
}

const secret = "sk-itest-SYNTHETIC-0xC0FFEE"

type loopJSON struct {
	ID, Repo, Host, Scope, State, Item, Phase, Note, Run string
	Stage                                                *struct{ Who, Doing string }
}

type detailJSON struct {
	Feed   [][4]string // time, who, kind, text
	Agents []struct{ Who, State string }
	StepN  int
}

type logJSON struct {
	Loop, Repo, Marker, Kind, Text string
	Step                           int
}

func fetch(t *testing.T, srv *httptest.Server, path string) []byte {
	t.Helper()
	resp, err := http.Get(srv.URL + path)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != 200 {
		t.Fatalf("GET %s = %d: %s", path, resp.StatusCode, b)
	}
	return b
}

func TestEndToEnd(t *testing.T) {
	m := newMachine(t)
	gh := ghFake{out: map[string]string{
		"issue list -R acme/betaweb --label waiting-on-you --state open --json number": testdata(t, "gh-waiting-betaweb.json"),
	}}
	fake, sock := hc.NewFake(t)
	var ps []fp

	// (a) shimmer/canvas: hc loop, running, a reviewer agent at work.
	shimmer := m.repo("shimmer")
	runA := m.runID(20 * time.Minute)
	dirA := m.runDir("shimmer", runA)
	m.write(filepath.Join(dirA, "step-1.json"), "")
	m.hcLoop("shimmer-canvas", "shimmer", "canvas", "shared", "t1", runA, dirA,
		startLine("shimmer", runA, "canvas"), beginLine(1, "shimmer#3"))
	fake.Add(m.term("t1", "shimmer-canvas", "shimmer", "canvas", "shared"))
	ps = append(ps,
		fp{pid: 100, ppid: 1, argv: []string{"hc-holder"}},
		fp{pid: 101, ppid: 100, argv: []string{"/usr/bin/tyson", "engine", "--loop", "shimmer-canvas", "--log-dir", filepath.Join(m.roots.ShareDir, "logs", "shimmer-canvas"), "--", "script", "canvas"}},
		fp{pid: 102, ppid: 101, argv: []string{"bash", filepath.Join(dirA, "engine", "step-loop.sh"), "canvas"}, cwd: shimmer},
		fp{pid: 103, ppid: 102, argv: []string{"claude", "-p", "--name", "step-loop " + runA + " #1 shimmer#3 glow"}, cwd: shimmer})
	wtShine := filepath.Join(shimmer, ".worktrees", "canvas")
	sessA := m.session(wtShine, "sa", "step-loop "+runA+" #1 shimmer#3 glow",
		m.say(5*time.Minute, "A-ONLY-LINE reading the plan")+
			m.tool(4*time.Minute, "tu1", "Bash", map[string]any{"command": "cat .dev.vars"})+
			m.result(4*time.Minute, "tu1", testdata(t, "dev-vars-tool-result.txt"))+
			m.tool(3*time.Minute, "tu2", "Read", map[string]any{"file_path": filepath.Join(wtShine, ".dev.vars")})+
			m.result(3*time.Minute, "tu2", "TOKEN="+secret)+
			m.tool(2*time.Minute, "tu3", "Bash", map[string]any{"command": "go test ./..."}))
	m.agent(sessA, "a1", "code-reviewer", "review glow",
		m.tool(20*time.Second, "tu4", "Bash", map[string]any{"command": "git diff main"}))

	// (g) an older, ended run of (a)'s scope, in the same worktree slug (E30).
	runG := m.runID(30 * time.Hour)
	dirG := m.run("shimmer", runG, startLine("shimmer", runG, "canvas"), beginLine(1, "shimmer#2"), endLine(1),
		"step-loop: nothing in canvas is open; done")
	m.write(filepath.Join(dirG, "step-1.json"), `{"session_id":"sg","total_cost_usd":0.5,"duration_ms":480000,"result":"ok\nLOOP: CONTINUE"}`)
	m.session(wtShine, "sg", "step-loop "+runG+" #1 shimmer#2 glow",
		m.say(30*time.Hour, "G-OLD-LINE finishing the older run"))
	m.age(dirG, 30*time.Hour)
	idG := "shimmer/canvas@" + runG

	// (b) noteapp/canvas: shared, waiting out the usage limit.
	runB := m.runID(time.Hour)
	dirB := m.run("noteapp", runB, startLine("noteapp", runB, "canvas"), beginLine(1, "noteapp#3"), endLine(1),
		"step-loop: usage limit: You've hit your 5-hour limit · resets 2:20pm (America/New_York); waiting until 14:22")
	m.write(filepath.Join(dirB, "step-1.json"), `{"session_id":"sb","total_cost_usd":0.5,"result":"ok\nLOOP: CONTINUE"}`)
	ps = append(ps, fp{pid: 200, ppid: 1, argv: []string{"bash", filepath.Join(dirB, "engine", "step-loop.sh"), "canvas"}, cwd: m.repo("noteapp")})

	// (c) stashbox/canvas: crashed, the log ends mid-run and nothing is left.
	runC := m.runID(2 * time.Hour)
	dirC := m.run("stashbox", runC, startLine("stashbox", runC, "canvas"), beginLine(1, "stashbox#3"))
	m.write(filepath.Join(dirC, "step-1.json"), "")

	// (d) mediakit running alive#22: hosted by alive, transcript under alive's slug.
	mp := m.repo("mediakit")
	alive := m.repo("alive")
	runD := m.runID(15 * time.Minute)
	dirD := m.runDir("mediakit", runD)
	m.write(filepath.Join(dirD, "step-1.json"), "")
	m.write(filepath.Join(dirD, "STEP"), "300\n")
	ps = append(ps,
		fp{pid: 300, ppid: 1, argv: []string{"bash", filepath.Join(mp, "tools", "step-loop.sh"), "alive#22"}, cwd: mp},
		fp{pid: 301, ppid: 300, argv: []string{"claude", "-p", "--name", "step-loop " + runD + " #1 alive#22"}, cwd: alive})
	m.session(alive, "sd", "step-loop "+runD+" #1 alive#22",
		m.say(3*time.Minute, "D-ONLY-LINE planning alive#22")+
			m.tool(time.Minute, "tu5", "Bash", map[string]any{"command": "cat .dev.vars"})+
			m.result(time.Minute, "tu5", "TOKEN="+secret))

	// (e) betaweb/feedback: hc loop, exited 2, item 12 waits on you; the
	// note is positional, a triage file is in the run folder.
	runE := m.runID(3 * time.Hour)
	bw := m.repo("betaweb")
	dirE := m.runDir("betaweb", runE)
	m.write(filepath.Join(dirE, "triage-120000.md"), testdata(t, "triage-120000.md"))
	m.write(filepath.Join(dirE, "step-1.json"), `{"session_id":"se","total_cost_usd":0.5,"result":"ok\nLOOP: CONTINUE"}`)
	m.hcLoop("betaweb-feedback", "betaweb", "feedback", "own", "t5", runE, dirE,
		startLine("betaweb", runE, "feedback"), beginLine(1, "#12"), endLine(1))
	m.write(filepath.Join(m.roots.StateDir, "loops", "betaweb-feedback", "note"), "keep the form copy short")
	m.write(filepath.Join(m.roots.ShareDir, "logs", "betaweb-feedback", "wrapper.outcome.json"), fmt.Sprintf(
		`{"loop":"betaweb-feedback","started":%q,"ended":%q,"exit_code":2,"signal":0,"final":%q}`,
		m.now.Add(-3*time.Hour).Format(time.RFC3339), m.now.Add(-2*time.Hour).Format(time.RFC3339), endLine(1)))
	_ = bw
	fake.Add(m.term("t5", "betaweb-feedback", "betaweb", "feedback", "own"))
	fake.Finish("t5", "exited", 2)

	// (f) pulsecheck/canvas: done.
	runF := m.runID(4 * time.Hour)
	m.run("pulsecheck", runF, startLine("pulsecheck", runF, "canvas"), beginLine(1, "pulsecheck#3"), endLine(1),
		"step-loop: nothing in canvas is open; done")

	// (h) rcache/canvas: hc loop whose terminal finished with host_shutdown.
	runH := m.runID(5 * time.Hour)
	m.repo("rcache")
	dirH := m.runDir("rcache", runH)
	m.write(filepath.Join(dirH, "step-1.json"), "")
	m.hcLoop("rcache-canvas", "rcache", "canvas", "shared", "t8", runH, dirH,
		startLine("rcache", runH, "canvas"), beginLine(1, "rcache#3"))
	fake.Add(m.term("t8", "rcache-canvas", "rcache", "canvas", "shared"))
	fake.Finish("t8", "host_shutdown", 0)

	m.procs(ps...)

	mon := monitor.New(m.roots, issues.NewCache(gh, m.roots.Now, ""), sock)
	if err := mon.Poll(context.Background()); err != nil {
		t.Fatal(err)
	}
	hs := api.NewHostSet()
	srv := httptest.NewServer(api.Handler(mon, hs))
	t.Cleanup(srv.Close)
	hs.Allow(strings.TrimPrefix(srv.URL, "http://"))

	bodies := map[string][]byte{}
	get := func(path string) []byte {
		b := fetch(t, srv, path)
		bodies[path] = b
		return b
	}

	var loops []loopJSON
	if err := json.Unmarshal(get("/api/loops"), &loops); err != nil {
		t.Fatal(err)
	}
	var order []string
	byID := map[string]loopJSON{}
	for _, l := range loops {
		order = append(order, l.ID+":"+l.State)
		byID[l.ID] = l
	}
	wantOrder := "betaweb/feedback:needs-you mediakit/alive#22:running shimmer/canvas:running " +
		"noteapp/canvas:waiting stashbox/canvas:crashed rcache/canvas:stopped pulsecheck/canvas:done"
	if got := strings.Join(order, " "); got != wantOrder {
		t.Errorf("/api/loops order\n got %s\nwant %s", got, wantOrder)
	}
	if _, ok := byID[idG]; ok {
		t.Errorf("(g) %s is listed", idG)
	}
	stage := func(id string) string {
		if s := byID[id].Stage; s != nil {
			return s.Who
		}
		return ""
	}
	if got := stage("shimmer/canvas"); got != "reviewer" {
		t.Errorf("(a) stage = %q, want reviewer", got)
	}
	if got := stage("mediakit/alive#22"); got != "coordinator" {
		t.Errorf("(d) stage = %q, want coordinator", got)
	}
	if got := byID["mediakit/alive#22"].Host; got != "alive" {
		t.Errorf("(d) host = %q, want alive", got)
	}
	if got := byID["mediakit/alive#22"].Item; got != "alive#22" {
		t.Errorf("(d) item = %q", got)
	}
	if e := byID["betaweb/feedback"]; e.Item != "betaweb#12" || e.Note != "keep the form copy short" {
		t.Errorf("(e) = %+v", e)
	}
	if got := stage("noteapp/canvas"); got != "usage limit" {
		t.Errorf("(b) stage = %q", got)
	}

	// Details: (a) shows its own lines, never (g)'s; nothing shows the secret.
	detailPath := func(id string) string { return "/api/loops/" + strings.ReplaceAll(id, "#", "%23") }
	for _, l := range loops {
		get(detailPath(l.ID))
		get(detailPath(l.ID) + "?step=1")
	}
	var da detailJSON
	if err := json.Unmarshal(bodies[detailPath("shimmer/canvas")], &da); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(bodies[detailPath("shimmer/canvas")]), "A-ONLY-LINE") {
		t.Error("(a) detail lacks its own feed line")
	}
	if !strings.Contains(string(bodies[detailPath("shimmer/canvas")]), "‹redacted: .dev.vars›") {
		t.Errorf("(a) feed does not show the redacted secret file: %+v", da.Feed)
	}
	if !strings.Contains(string(bodies[detailPath("mediakit/alive#22")]), "D-ONLY-LINE") {
		t.Error("(d) detail lacks the feed of the transcript under the alive slug")
	}
	for _, p := range []string{detailPath("shimmer/canvas"), detailPath("shimmer/canvas") + "?step=1"} {
		if strings.Contains(string(bodies[p]), "G-OLD-LINE") {
			t.Errorf("(g)'s feed line is in (a)'s detail %s", p)
		}
	}

	// The log: (g)'s steps are there, and ?repo=shimmer holds only shimmer.
	var all, shineLog []logJSON
	if err := json.Unmarshal(get("/api/log"), &all); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(get("/api/log?repo=shimmer"), &shineLog); err != nil {
		t.Fatal(err)
	}
	get("/api/health")
	gSteps := 0
	for _, e := range all {
		if e.Loop == idG && e.Step == 1 && e.Marker != "" {
			gSteps++
		}
	}
	if gSteps == 0 {
		t.Errorf("(g) %s has no step in /api/log", idG)
	}
	repos := map[string]bool{}
	for _, e := range all {
		repos[e.Repo] = true
	}
	for _, r := range []string{"shimmer", "noteapp", "mediakit", "betaweb"} {
		if !repos[r] {
			t.Errorf("/api/log has no %s entry", r)
		}
	}
	if len(shineLog) == 0 || len(shineLog) >= len(all) {
		t.Errorf("shimmer log = %d of %d entries", len(shineLog), len(all))
	}
	for _, e := range shineLog {
		if e.Repo != "shimmer" {
			t.Errorf("entry of %s in /api/log?repo=shimmer", e.Repo)
		}
	}

	for path, b := range bodies {
		if strings.Contains(string(b), secret) || strings.Contains(string(b), "SYNTHETIC") {
			t.Errorf("GET %s shows the planted secret", path)
		}
	}
	_ = sessA
}
