package engine

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ezjones/tyson-loop/internal/hc"
	"github.com/ezjones/tyson-loop/internal/paths"
	"github.com/ezjones/tyson-loop/internal/procscan"
)

func testRoots(t *testing.T) paths.Roots {
	t.Helper()
	d := t.TempDir()
	r := paths.Roots{
		GitRepos:       filepath.Join(d, "gitrepos"),
		ClaudeProjects: filepath.Join(d, "projects"),
		Proc:           filepath.Join(d, "proc"),
		Home:           d,
		RuntimeDir:     filepath.Join(d, "run"),
		CacheDir:       filepath.Join(d, "cache"),
		StateDir:       filepath.Join(d, "state"),
		ShareDir:       filepath.Join(d, "share"),
		Now:            time.Now,
	}
	if err := os.MkdirAll(r.GitRepos, 0o755); err != nil {
		t.Fatal(err)
	}
	return r
}

func mkdir(t *testing.T, p ...string) string {
	t.Helper()
	d := filepath.Join(p...)
	if err := os.MkdirAll(d, 0o755); err != nil {
		t.Fatal(err)
	}
	return d
}

func write(t *testing.T, path, s string) {
	t.Helper()
	mkdir(t, filepath.Dir(path))
	if err := os.WriteFile(path, []byte(s), 0o644); err != nil {
		t.Fatal(err)
	}
}

const runID = "20261114-120000"

func sharedProc(pid int, repo string, extra ...string) procscan.Proc {
	argv := append([]string{"bash", filepath.Join(repo, ".superpowers", "loop", runID, "engine", "step-loop.sh")}, extra...)
	return procscan.Proc{PID: pid, PPID: 1, PGID: pid, Argv: argv, Cwd: repo, Start: time.Now().Add(-time.Hour)}
}

func TestSharedDescribe(t *testing.T) {
	roots := testRoots(t)
	repo := filepath.Join(roots.GitRepos, "shimmer")
	note := strings.Repeat("line one\nline two with \"quotes\"\n", 35)
	if len(note) < 1000 {
		t.Fatal("note too short")
	}
	p := sharedProc(10, repo, "canvas", note)
	f := Families()[0]
	if f.Name() != "shared" || !f.HasRunLog() || !f.Match(p) {
		t.Fatalf("shared family should match: %s", f.Name())
	}
	info, err := f.Describe(p, procscan.NewTree([]procscan.Proc{p}), roots)
	if err != nil {
		t.Fatal(err)
	}
	if info.Family != "shared" || info.Repo != "shimmer" || info.RepoDir != repo || info.Run != runID ||
		info.RunDir != filepath.Join(repo, ".superpowers", "loop", runID) || info.Scope != "canvas" ||
		info.Note != note || info.PID != 10 {
		t.Errorf("info = %+v", info)
	}
	// before the freeze the script is the skill's, not a run
	p.Argv[1] = "/home/x/.claude/skills/tyson/engine/step-loop.sh"
	if f.Match(p) {
		t.Error("unfrozen script must not match")
	}
}

func TestSharedNoPick(t *testing.T) {
	roots := testRoots(t)
	repo := filepath.Join(roots.GitRepos, "shimmer")
	shared := sharedProc(1, repo, "--pick", "canvas")
	pick := func(script string) procscan.Proc {
		return procscan.Proc{PID: 2, Argv: []string{"bash", script, "--pick", "all"}, Cwd: repo}
	}
	for _, p := range []procscan.Proc{
		shared,
		pick(filepath.Join(roots.GitRepos, "mediakit", "tools", "step-loop.sh")),
		pick(filepath.Join(roots.GitRepos, "betaweb", "tools", "step-loop.sh")),
	} {
		for _, f := range Families() {
			if f.Match(p) {
				t.Errorf("%s matched a --pick argv %v", f.Name(), p.Argv)
			}
		}
	}
}

func TestFamiliesOrder(t *testing.T) {
	var names []string
	for _, f := range Families() {
		names = append(names, f.Name())
	}
	if strings.Join(names, ",") != "shared,mediakit,own" {
		t.Errorf("order = %v", names)
	}
}

func TestRelativeArgv(t *testing.T) {
	roots := testRoots(t)
	repo := mkdir(t, roots.GitRepos, "betaweb")
	p := procscan.Proc{PID: 5, Argv: []string{"bash", "tools/step-loop.sh", "feedback-fixes"}, Cwd: repo, Start: time.Now()}
	var got Family
	for _, f := range Families() {
		if f.Match(p) {
			got = f
			break
		}
	}
	if got == nil || got.Name() != "own" {
		t.Fatalf("relative betaweb argv: matched %v", got)
	}
	info, err := got.Describe(p, procscan.NewTree([]procscan.Proc{p}), roots)
	if err != nil || info.RepoDir != repo || info.Scope != "feedback-fixes" {
		t.Errorf("info = %+v, %v", info, err)
	}
	// without a cwd a relative script cannot be placed
	p.Cwd = ""
	for _, f := range Families() {
		if f.Match(p) {
			t.Errorf("%s matched an unplaceable relative argv", f.Name())
		}
	}
}

func mediakitProc(roots paths.Roots, pid int, args ...string) procscan.Proc {
	repo := filepath.Join(roots.GitRepos, "mediakit")
	return procscan.Proc{PID: pid, PPID: 1, Argv: append([]string{"bash", filepath.Join(repo, "tools", "step-loop.sh")}, args...),
		Cwd: repo, Start: time.Now().Add(-time.Hour)}
}

func TestMediakitScopesAndNote(t *testing.T) {
	roots := testRoots(t)
	mkdir(t, roots.GitRepos, "mediakit")
	p := mediakitProc(roots, 20, "--note", "x", "alive#22", "core-lib")
	f := Families()[1]
	if f.Name() != "mediakit" || f.HasRunLog() || !f.Match(p) {
		t.Fatalf("mediakit family: %s", f.Name())
	}
	info, err := f.Describe(p, procscan.NewTree([]procscan.Proc{p}), roots)
	if err != nil {
		t.Fatal(err)
	}
	if info.Note != "x" || info.Scope != "alive#22 core-lib" || info.Host != "alive" || info.Repo != "mediakit" || info.Family != "mediakit" {
		t.Errorf("info = %+v", info)
	}
	for item, want := range map[string]string{
		"clipper#3": "vidtool", "alive#22": "alive", "audiokit#1": "audiokit",
		"mediakit#44": "mediakit", "core-lib#2": "mediakit", "": "mediakit",
	} {
		if got := f.Workdir(info, item); got != filepath.Join(roots.GitRepos, want) {
			t.Errorf("Workdir(%q) = %s, want %s", item, got, want)
		}
	}
	// a legacy positional note is any argv that is not a scope
	p2 := mediakitProc(roots, 21, "mediakit#6", "keep it small please")
	info2, _ := f.Describe(p2, procscan.NewTree([]procscan.Proc{p2}), roots)
	if info2.Scope != "mediakit#6" || info2.Note != "keep it small please" || info2.Host != "" {
		t.Errorf("info2 = %+v", info2)
	}
}

func TestMediakitRunBetweenSteps(t *testing.T) {
	roots := testRoots(t)
	repo := mkdir(t, roots.GitRepos, "mediakit")
	loop := filepath.Join(repo, ".superpowers", "loop")
	old := mkdir(t, loop, "20261001-010101")
	mkdir(t, loop, "20261114-130000", "step-1")
	past := time.Now().Add(-48 * time.Hour)
	os.Chtimes(old, past, past)
	p := mediakitProc(roots, 30, "mediakit#6")
	f := Families()[1]
	tree := procscan.NewTree([]procscan.Proc{p})

	// no STEP file, no step child: the newest run dir modified after the start
	info, err := f.Describe(p, tree, roots)
	if err != nil || info.Run != "20261114-130000" || info.RunDir != filepath.Join(loop, "20261114-130000") {
		t.Fatalf("between steps: %+v, %v", info, err)
	}
	// a STEP file holding the pid wins over a newer dir
	mkdir(t, loop, "20261114-140000")
	write(t, filepath.Join(loop, "20261114-130000", "STEP"), "30\n")
	info, _ = f.Describe(p, tree, roots)
	if info.Run != "20261114-130000" {
		t.Errorf("STEP file run = %q", info.Run)
	}
	// a child's step name wins over the STEP-less dirs
	os.Remove(filepath.Join(loop, "20261114-130000", "STEP"))
	child := procscan.Proc{PID: 31, PPID: 30, Argv: []string{"claude", "-p", "go", "--name", "step-loop 20261114-125959 #1 mediakit#444"}}
	info, _ = f.Describe(p, procscan.NewTree([]procscan.Proc{p, child}), roots)
	if info.Run != "20261114-125959" || info.RunDir != filepath.Join(loop, "20261114-125959") {
		t.Errorf("child step run = %q (%s)", info.Run, info.RunDir)
	}
}

func TestBetawebPositionalNote(t *testing.T) {
	roots := testRoots(t)
	bw := mkdir(t, roots.GitRepos, "betaweb")
	p := procscan.Proc{PID: 40, Argv: []string{"bash", filepath.Join(bw, "tools", "step-loop.sh"), "ready", "careful with the db"}, Cwd: bw, Start: time.Now().Add(-time.Hour)}
	f := Families()[2]
	if f.Name() != "own" || f.HasRunLog() || !f.Match(p) {
		t.Fatalf("own family: %s", f.Name())
	}
	info, err := f.Describe(p, procscan.NewTree([]procscan.Proc{p}), roots)
	if err != nil || info.Scope != "ready" || info.Note != "careful with the db" || info.Repo != "betaweb" || info.Family != "own" {
		t.Errorf("betaweb info = %+v, %v", info, err)
	}
	hf := mkdir(t, roots.GitRepos, "hyperframes")
	for _, argv := range [][]string{
		{"bash", filepath.Join(hf, "tools", "step-loop.sh"), "--note", "n1", "hyperframes#12"},
		{"bash", filepath.Join(hf, "tools", "step-loop.sh"), "#12", "n1"},
	} {
		h := procscan.Proc{PID: 41, Argv: argv, Cwd: hf, Start: time.Now()}
		if !f.Match(h) {
			t.Fatalf("hyperframes %v not matched", argv)
		}
		hi, _ := f.Describe(h, procscan.NewTree([]procscan.Proc{h}), roots)
		if hi.Note != "n1" || !strings.HasSuffix(hi.Scope, "12") {
			t.Errorf("hyperframes %v -> %+v", argv, hi)
		}
	}
	other := procscan.Proc{PID: 42, Argv: []string{"bash", filepath.Join(roots.GitRepos, "shimmer", "tools", "step-loop.sh"), "all"}}
	if f.Match(other) {
		t.Error("own must not match a repo that is not betaweb or hyperframes")
	}
}

func TestDiscoverFindsUntrustedRepo(t *testing.T) {
	roots := testRoots(t)
	mkdir(t, roots.GitRepos, "docreader", ".superpowers", "loop")
	mkdir(t, roots.GitRepos, "withscript", "tools")
	write(t, filepath.Join(roots.GitRepos, "withscript", "tools", "step-loop.sh"), "#!/bin/bash\n")
	mkdir(t, roots.GitRepos, "plain")
	shimmer := mkdir(t, roots.GitRepos, "shimmer") // no marker, but a live engine runs in it
	repos, live := Discover(roots, []procscan.Proc{sharedProc(50, shimmer, "all")}, nil)
	got := strings.Join(repos, ",")
	for _, want := range []string{"docreader", "withscript", "shimmer"} {
		if !strings.Contains(got, filepath.Join(roots.GitRepos, want)) {
			t.Errorf("repos %v lack %s", repos, want)
		}
	}
	if strings.Contains(got, "plain") {
		t.Errorf("repos %v hold plain", repos)
	}
	if len(live) != 1 || live[0].Info.Source != "legacy" || live[0].Info.Run != runID || !live[0].Alive || live[0].Family.Name() != "shared" {
		t.Errorf("live = %+v", live)
	}
}

func hcLoopFixture(t *testing.T, roots paths.Roots) (hc.Terminal, string, string) {
	t.Helper()
	repo := mkdir(t, roots.GitRepos, "shimmer")
	id := "shimmer-canvas"
	write(t, filepath.Join(roots.StateDir, "loops", id, "start.json"),
		`{"id":"shimmer-canvas","repo":"shimmer","repoDir":"`+repo+`","scope":"canvas","family":"shared","knobs":{},"started":"2026-11-14T12:00:00-05:00","terminal":"t7"}`)
	write(t, filepath.Join(roots.StateDir, "loops", id, "note"), "be careful")
	logs := filepath.Join(roots.ShareDir, "logs", id)
	write(t, filepath.Join(logs, "20261114-115900.log"), "x")
	runDir := filepath.Join(repo, ".superpowers", "loop", runID)
	write(t, filepath.Join(logs, "20261114-115900.run.json"), `{"run":"`+runID+`","runDir":"`+runDir+`"}`)
	term := hc.Terminal{Address: "t7", Name: "ty-" + id, State: "live", Pid: 100, CreatedMs: time.Now().UnixMilli(),
		Labels: map[string]string{"tyson": "loop", "tyson.loop": id, "tyson.repo": "shimmer", "tyson.scope": "canvas", "tyson.family": "shared"}}
	return term, repo, id
}

func TestDiscoverHCLoop(t *testing.T) {
	roots := testRoots(t)
	term, repo, id := hcLoopFixture(t, roots)
	holder := procscan.Proc{PID: 100, PPID: 1, Argv: []string{"hc-holder"}}
	wrapper := procscan.Proc{PID: 101, PPID: 100, Argv: []string{"/usr/bin/tyson", "engine", "--loop", id, "--log-dir", "x", "--", "script", "canvas"}}
	eng := sharedProc(102, repo, "canvas")
	eng.PPID = 101
	other := sharedProc(200, filepath.Join(roots.GitRepos, "noteapp"), "all")
	repos, live := Discover(roots, []procscan.Proc{holder, wrapper, eng, other}, []hc.Terminal{term})
	if len(live) != 2 {
		t.Fatalf("want one hc and one legacy, got %+v", live)
	}
	var h, l *Live
	for i := range live {
		if live[i].Info.Source == "hc" {
			h = &live[i]
		} else {
			l = &live[i]
		}
	}
	if h == nil || l == nil {
		t.Fatalf("sources: %+v", live)
	}
	if h.Info.LoopID != id || h.Info.Terminal != "t7" || h.Info.Run != runID || h.Info.Repo != "shimmer" || h.Info.Scope != "canvas" ||
		h.Info.RunDir == "" || !h.Alive || h.Proc.PID != 102 || h.Info.PID != 102 || h.Info.Family != "shared" ||
		h.Info.Note != "be careful" && h.Info.Note != "" {
		t.Errorf("hc live = %+v", h.Info)
	}
	if !strings.HasSuffix(h.Info.LogPath, "20261114-115900.log") {
		t.Errorf("LogPath = %q", h.Info.LogPath)
	}
	if l.Info.RepoDir != filepath.Join(roots.GitRepos, "noteapp") || l.Info.LoopID != "" {
		t.Errorf("legacy = %+v", l.Info)
	}
	if !h.Claimed[runID] || !l.Claimed[runID] || len(h.Claimed) != 1 {
		t.Errorf("claimed = %v / %v", h.Claimed, l.Claimed)
	}
	if !strings.Contains(strings.Join(repos, ","), repo) {
		t.Errorf("repos = %v", repos)
	}
}

func TestDiscoverFinishedHCLoop(t *testing.T) {
	roots := testRoots(t)
	term, _, id := hcLoopFixture(t, roots)
	term.State = "finished"
	term.Pid = 0
	_, live := Discover(roots, nil, []hc.Terminal{term})
	if len(live) != 1 {
		t.Fatalf("live = %+v", live)
	}
	l := live[0]
	if l.Alive || l.Info.Source != "hc" || l.Info.LoopID != id || l.Info.Run != runID || l.Info.RunDir == "" ||
		l.Info.Scope != "canvas" || l.Info.Family != "shared" || l.Proc.PID != 0 || !strings.HasSuffix(l.Info.LogPath, ".log") {
		t.Errorf("finished = %+v", l)
	}
	// a terminal without the tyson label is not a loop
	other := hc.Terminal{Address: "t9", State: "live", Labels: map[string]string{"other": "x"}}
	_, live = Discover(roots, nil, []hc.Terminal{other})
	if len(live) != 0 {
		t.Errorf("foreign terminal listed: %+v", live)
	}
}

func TestDiscoverHCDownStillHC(t *testing.T) {
	roots := testRoots(t)
	_, repo, id := hcLoopFixture(t, roots)
	wrapper := procscan.Proc{PID: 101, PPID: 1, Argv: []string{"/usr/bin/tyson", "engine", "--loop", id, "--", "script", "canvas"}}
	sh := procscan.Proc{PID: 105, PPID: 101, Argv: []string{"bash", "-c", "x"}}
	eng := sharedProc(106, repo, "canvas")
	eng.PPID = 105 // a grandchild of the wrapper
	_, live := Discover(roots, []procscan.Proc{wrapper, sh, eng}, nil)
	if len(live) != 1 {
		t.Fatalf("live = %+v", live)
	}
	l := live[0]
	if l.Info.Source != "hc" || l.Info.LoopID != id || !l.Alive || l.Info.Run != runID || l.Info.Scope != "canvas" || l.Info.Terminal != "t7" {
		t.Errorf("hc-down = %+v", l.Info)
	}
	if !l.Claimed[runID] {
		t.Errorf("claimed = %v", l.Claimed)
	}
	// with no start.json the wrapper's argv still keeps it out of legacy
	os.RemoveAll(filepath.Join(roots.StateDir))
	_, live = Discover(roots, []procscan.Proc{wrapper, sh, eng}, nil)
	for _, l := range live {
		if l.Info.Source == "legacy" {
			t.Errorf("double count: %+v", l.Info)
		}
	}
}

func TestScopeMemoPersists(t *testing.T) {
	path := filepath.Join(t.TempDir(), "cache", "runs.json")
	m := NewScopeMemo(path)
	if _, ok := m.Lookup("betaweb", runID); ok {
		t.Fatal("empty memo hit")
	}
	in := Info{Family: "own", Repo: "betaweb", RepoDir: "/g/betaweb", Run: runID, Scope: "ready", Note: "n", Started: time.Unix(1700000000, 0).UTC()}
	m.Remember(in)
	m.Remember(Info{Family: "own", Repo: "betaweb", Run: "20261115-000000", Scope: "all"})
	m2 := NewScopeMemo(path)
	got, ok := m2.Lookup("betaweb", runID)
	if !ok || got.Scope != "ready" || got.Note != "n" || !got.Started.Equal(in.Started) {
		t.Errorf("lookup = %+v, %v", got, ok)
	}
	if _, ok := m2.Lookup("shimmer", runID); ok {
		t.Error("lookup crossed repos")
	}
	st, err := os.Stat(path)
	if err != nil || st.Mode().Perm() != 0o600 {
		t.Errorf("file: %v %v", st, err)
	}
	if b, _ := os.ReadFile(path); !json.Valid(b) {
		t.Error("runs.json is not JSON")
	}
	// a corrupt file starts empty and is replaced on the next Remember
	os.WriteFile(path, []byte("{nope"), 0o600)
	m3 := NewScopeMemo(path)
	if _, ok := m3.Lookup("betaweb", runID); ok {
		t.Error("corrupt file hit")
	}
	m3.Remember(in)
	if _, ok := NewScopeMemo(path).Lookup("betaweb", runID); !ok {
		t.Error("not rewritten")
	}
}

func TestDiscoverPrefersLiveTerminal(t *testing.T) {
	const oldRun, newRun = "20261114-204848", "20261114-215332"
	roots := testRoots(t)
	repo := mkdir(t, roots.GitRepos, "rc")
	id := "rc-m3"
	logs := filepath.Join(roots.ShareDir, "logs", id)
	for _, run := range []string{oldRun, newRun} {
		write(t, filepath.Join(logs, run+".log"), "x")
		write(t, filepath.Join(logs, run+".run.json"),
			`{"run":"`+run+`","runDir":"`+filepath.Join(repo, ".superpowers", "loop", run)+`"}`)
	}
	write(t, filepath.Join(logs, oldRun+".outcome.json"), `{"loop":"rc-m3","exit_code":143,"signal":15,"final":""}`)
	labels := map[string]string{"tyson": "loop", "tyson.loop": id, "tyson.repo": "rc", "tyson.scope": "m3", "tyson.family": "shared"}
	at := func(h, m int) int64 { return time.Date(2026, 11, 14, h, m, 0, 0, time.Local).UnixMilli() }
	fin := hc.Terminal{Address: "t3q", State: "finished", CreatedMs: at(20, 48), Labels: labels}
	live := hc.Terminal{Address: "t3t", State: "live", Pid: 100, CreatedMs: at(21, 53), Labels: labels}

	holder := procscan.Proc{PID: 100, PPID: 1, Argv: []string{"hc-holder"}}
	wrapper := procscan.Proc{PID: 101, PPID: 100, Argv: []string{"/usr/bin/tyson", "engine", "--loop", id, "--log-dir", logs, "--", "script", "m3"}}
	eng := procscan.Proc{PID: 102, PPID: 101, PGID: 102, Cwd: repo, Start: time.Now().Add(-time.Hour),
		Argv: []string{"bash", filepath.Join(repo, ".superpowers", "loop", newRun, "engine", "step-loop.sh"), "m3"},
		Env:  map[string]string{"STEP_LOOP_FROZEN": filepath.Join(repo, ".superpowers", "loop", newRun, "engine")}}
	procs := []procscan.Proc{holder, wrapper, eng}

	for name, terms := range map[string][]hc.Terminal{"finished first": {fin, live}, "live first": {live, fin}} {
		_, got := Discover(roots, procs, terms)
		if len(got) != 1 {
			t.Fatalf("%s: want one loop, got %+v", name, got)
		}
		l := got[0]
		if !l.Alive || l.Info.LoopID != id || l.Info.Terminal != "t3t" || l.Info.Run != newRun || l.Proc.PID != 102 {
			t.Errorf("%s: live = %+v alive=%v proc=%d", name, l.Info, l.Alive, l.Proc.PID)
		}
		if !strings.HasSuffix(l.Info.LogPath, newRun+".log") {
			t.Errorf("%s: LogPath = %q", name, l.Info.LogPath)
		}
		if !l.Claimed[newRun] || l.Claimed[oldRun] {
			t.Errorf("%s: claimed = %v", name, l.Claimed)
		}
	}
}

func TestDiscoverWrapperWithoutHC(t *testing.T) {
	roots := testRoots(t)
	write(t, filepath.Join(roots.StateDir, "loops", "x", "start.json"),
		`{"id":"x","repo":"shimmer","scope":"canvas","family":"shared","started":"2026-11-14T12:00:00-05:00","runner":"tmux","session":"ty-x","socket":"/tmp/s"}`)
	wrapper := procscan.Proc{PID: 101, PPID: 1, Argv: []string{"/usr/bin/tyson", "engine", "--loop", "x", "--", "script", "canvas"}}
	_, live := Discover(roots, []procscan.Proc{wrapper}, nil)
	if len(live) != 1 {
		t.Fatalf("live = %+v", live)
	}
	l := live[0]
	if !l.Alive || l.Info.LoopID != "x" || l.Info.Terminal != "" || l.Info.Runner != "tmux" {
		t.Errorf("wrapper = %+v", l)
	}
}

// A finished hc terminal that kept the id of a running tmux wrapper must not
// hide it: the loop is built from the wrapper, with no stale terminal.
func TestDiscoverFinishedTerminalDoesNotHideWrapper(t *testing.T) {
	roots := testRoots(t)
	repo := mkdir(t, roots.GitRepos, "rc")
	id := "rc-m3"
	write(t, filepath.Join(roots.StateDir, "loops", id, "start.json"),
		`{"id":"`+id+`","repo":"rc","repoDir":"`+repo+`","scope":"m3","family":"shared","started":"2026-11-14T12:00:00-05:00","runner":"tmux"}`)
	labels := map[string]string{"tyson": "loop", "tyson.loop": id, "tyson.repo": "rc", "tyson.scope": "m3", "tyson.family": "shared"}
	fin := hc.Terminal{Address: "t3q", State: "finished", CreatedMs: time.Now().Add(-time.Hour).UnixMilli(), Labels: labels}
	wrapper := procscan.Proc{PID: 201, PPID: 1, Argv: []string{"/usr/bin/tyson", "engine", "--loop", id, "--", "script", "m3"}}
	sh := procscan.Proc{PID: 202, PPID: 201, Argv: []string{"bash", "-c", "x"}}
	eng := sharedProc(203, repo, "m3")
	eng.PPID = 202
	_, live := Discover(roots, []procscan.Proc{wrapper, sh, eng}, []hc.Terminal{fin})
	if len(live) != 1 {
		t.Fatalf("want one loop, got %+v", live)
	}
	l := live[0]
	if !l.Alive || l.Info.LoopID != id || l.Info.Terminal != "" || l.Proc.PID != 203 || l.Info.Runner != "tmux" {
		t.Errorf("loop = %+v alive=%v proc=%d", l.Info, l.Alive, l.Proc.PID)
	}
}
