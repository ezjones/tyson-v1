package launch

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/ezjones/tyson-loop/internal/hc"
	"github.com/ezjones/tyson-loop/internal/paths"
	"github.com/ezjones/tyson-loop/internal/procscan"
)

const self = "/opt/tyson/bin/tyson"

func testRoots(t *testing.T) paths.Roots {
	t.Helper()
	d := t.TempDir()
	return paths.Roots{
		GitRepos:   filepath.Join(d, "gitrepos"),
		Home:       filepath.Join(d, "home"),
		RuntimeDir: filepath.Join(d, "run"),
		StateDir:   filepath.Join(d, "state"),
		ShareDir:   filepath.Join(d, "share"),
		Now:        func() time.Time { return time.Date(2026, 11, 14, 15, 0, 0, 0, time.UTC) },
	}
}

func mkfile(t *testing.T, p, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

// mkRepo makes <GitRepos>/<name> with a step-loop script, and loop.conf when shared.
func mkRepo(t *testing.T, r paths.Roots, name string, shared bool) string {
	t.Helper()
	dir := filepath.Join(r.GitRepos, name)
	mkfile(t, filepath.Join(dir, "tools", "step-loop.sh"), "#!/bin/bash\n")
	if shared {
		mkfile(t, filepath.Join(dir, "tools", "loop.conf"), "GATE=x\n")
	}
	return dir
}

func newClient(t *testing.T) (*hc.Fake, *hc.Client) {
	t.Helper()
	f, sock := hc.NewFake(t)
	c, err := hc.Dial(context.Background(), sock)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(c.Close)
	return f, c
}

func opts(dir, scope string) Options {
	return Options{
		RepoDir: dir, Scope: scope, Self: self,
		Caller:  []string{"PATH=/usr/local/go/bin:/usr/bin", "LANG=en_US.UTF-8", "USER=dev"},
		Interop: func() string { return "/run/WSL/42_interop" },
	}
}

func TestStartArgvShared(t *testing.T) {
	r := testRoots(t)
	dir := mkRepo(t, r, "shimmer", true)
	f, c := newClient(t)
	term, err := Start(context.Background(), hcRunner{c}, nil, r, nil, opts(dir, "canvas"))
	if err != nil {
		t.Fatal(err)
	}
	if term.Name != "ty-shimmer-canvas" {
		t.Errorf("terminal name = %q", term.Name)
	}
	runs := f.Runs()
	if len(runs) != 1 {
		t.Fatalf("runs = %d", len(runs))
	}
	p := runs[0]
	wantArgv := []string{self, "engine", "--loop", "shimmer-canvas",
		"--log-dir", filepath.Join(r.ShareDir, "logs", "shimmer-canvas"),
		"--", filepath.Join(dir, "tools", "step-loop.sh"), "canvas"}
	if !reflect.DeepEqual(p.Argv, wantArgv) {
		t.Errorf("argv = %q\nwant   %q", p.Argv, wantArgv)
	}
	if p.Cwd != dir || p.Name != "ty-shimmer-canvas" || !p.NoParent || !p.NoNotify {
		t.Errorf("cwd/name/flags = %q %q %v %v", p.Cwd, p.Name, p.NoParent, p.NoNotify)
	}
	wantLabels := map[string]string{"tyson": "loop", "tyson.loop": "shimmer-canvas",
		"tyson.repo": "shimmer", "tyson.scope": "canvas", "tyson.family": "shared"}
	if !reflect.DeepEqual(p.Labels, wantLabels) {
		t.Errorf("labels = %v", p.Labels)
	}
	if p.Env["PATH"] != "/usr/local/go/bin:/usr/bin" || p.Env["WSL_INTEROP"] != "/run/WSL/42_interop" ||
		p.Env["HOME"] != r.Home || p.Env["XDG_RUNTIME_DIR"] != r.RuntimeDir || p.Env["USER"] != "ez" {
		t.Errorf("env = %v", p.Env)
	}
	if _, err := os.Stat(filepath.Join(r.StateDir, "loops", "shimmer-canvas", "note")); err == nil {
		t.Error("note file written without a note")
	}
	b, err := os.ReadFile(filepath.Join(r.StateDir, "loops", "shimmer-canvas", "start.json"))
	if err != nil {
		t.Fatal(err)
	}
	var sj map[string]any
	if err := json.Unmarshal(b, &sj); err != nil {
		t.Fatal(err)
	}
	if sj["id"] != "shimmer-canvas" || sj["repo"] != "shimmer" || sj["repoDir"] != dir ||
		sj["scope"] != "canvas" || sj["family"] != "shared" || sj["terminal"] != term.Terminal {
		t.Errorf("start.json = %v", sj)
	}
	if _, ok := sj["started"]; !ok {
		t.Error("start.json lacks started")
	}
	if _, ok := sj["knobs"]; !ok {
		t.Error("start.json lacks knobs")
	}
}

func TestStartNoteStyles(t *testing.T) {
	r := testRoots(t)
	mp := mkRepo(t, r, "mediakit", false)
	bw := mkRepo(t, r, "betaweb", false)
	f, c := newClient(t)
	ctx := context.Background()

	o := opts(mp, "alive#22 core-lib")
	o.Note = "go slow"
	if _, err := Start(ctx, hcRunner{c}, nil, r, nil, o); err != nil {
		t.Fatal(err)
	}
	o = opts(bw, "feedback-fixes")
	o.Note = "careful"
	if _, err := Start(ctx, hcRunner{c}, nil, r, nil, o); err != nil {
		t.Fatal(err)
	}
	runs := f.Runs()
	if len(runs) != 2 {
		t.Fatalf("runs = %d", len(runs))
	}
	mid := strings.TrimPrefix(runs[0].Name, "ty-")
	if len(mid) > 26 || !strings.HasPrefix(mid, "mediakit-alive-22-crafted") {
		t.Errorf("mediakit id = %q", mid)
	}
	nf := filepath.Join(r.StateDir, "loops", mid, "note")
	want := []string{self, "engine", "--loop", mid, "--log-dir", filepath.Join(r.ShareDir, "logs", mid),
		"--note-file", nf, "--note-style", "flag",
		"--", filepath.Join(mp, "tools", "step-loop.sh"), "alive#22", "core-lib"}
	if !reflect.DeepEqual(runs[0].Argv, want) {
		t.Errorf("mediakit argv = %q\nwant %q", runs[0].Argv, want)
	}
	if runs[0].Labels["tyson.family"] != "mediakit" {
		t.Errorf("family = %q", runs[0].Labels["tyson.family"])
	}
	if b, err := os.ReadFile(nf); err != nil || string(b) != "go slow" {
		t.Errorf("note = %q, %v", b, err)
	}
	if st, err := os.Stat(nf); err != nil || st.Mode().Perm() != 0o600 {
		t.Errorf("note mode = %v, %v", st, err)
	}
	bid := "betaweb-feedback-fixes"
	wantBW := []string{self, "engine", "--loop", bid, "--log-dir", filepath.Join(r.ShareDir, "logs", bid),
		"--note-file", filepath.Join(r.StateDir, "loops", bid, "note"), "--note-style", "positional",
		"--", filepath.Join(bw, "tools", "step-loop.sh"), "feedback-fixes"}
	if !reflect.DeepEqual(runs[1].Argv, wantBW) {
		t.Errorf("betaweb argv = %q\nwant %q", runs[1].Argv, wantBW)
	}
	if runs[1].Labels["tyson.family"] != "own" {
		t.Errorf("family = %q", runs[1].Labels["tyson.family"])
	}
}

func TestFamilies(t *testing.T) {
	r := testRoots(t)
	hf := mkRepo(t, r, "hyperframes", false)
	fam, script, style, err := Family(hf)
	if err != nil || fam != "own" || style != "flag" || script != filepath.Join(hf, "tools", "step-loop.sh") {
		t.Errorf("hyperframes = %q %q %q %v", fam, script, style, err)
	}
	other := mkRepo(t, r, "stranger", false)
	if _, _, _, err := Family(other); err == nil || !strings.Contains(err.Error(), "stranger") {
		t.Errorf("unknown repo error = %v", err)
	}
}

func TestStartRefusesLiveLabel(t *testing.T) {
	r := testRoots(t)
	dir := mkRepo(t, r, "shimmer", true)
	f, c := newClient(t)
	f.Add(hc.Terminal{Address: "t1", Name: "ty-shimmer-old", Labels: map[string]string{"tyson": "loop", "tyson.repo": "shimmer"}})
	_, err := Start(context.Background(), hcRunner{c}, nil, r, nil, opts(dir, "canvas"))
	if err == nil || !strings.Contains(err.Error(), "shimmer already has a live loop") ||
		!strings.Contains(err.Error(), "use --force for a second plan") {
		t.Fatalf("err = %v", err)
	}
	if len(f.Runs()) != 0 {
		t.Error("Run was called")
	}
	if _, err := os.Stat(filepath.Join(r.StateDir, "loops")); err == nil {
		t.Error("state written before the refusal")
	}
	// A finished terminal and another repo's loop do not refuse.
	f2, c2 := newClient(t)
	f2.Add(hc.Terminal{Address: "t1", State: "finished", Labels: map[string]string{"tyson": "loop", "tyson.repo": "shimmer"}})
	f2.Add(hc.Terminal{Address: "t2", Labels: map[string]string{"tyson": "loop", "tyson.repo": "other"}})
	if _, err := Start(context.Background(), hcRunner{c2}, nil, r, nil, opts(dir, "canvas")); err != nil {
		t.Errorf("start with unrelated terminals: %v", err)
	}
}

func frozenProc(dir string) procscan.Proc {
	return procscan.Proc{PID: 900, PPID: 1, PGID: 900, Cwd: dir,
		Argv: []string{"bash", dir + "/.superpowers/loop/20261114-100000/engine/step-loop.sh", "canvas"}}
}

func TestStartRefusesLegacyProcess(t *testing.T) {
	r := testRoots(t)
	dir := mkRepo(t, r, "shimmer", true)
	mp := mkRepo(t, r, "mediakit", false)
	_, c := newClient(t)
	_, err := Start(context.Background(), hcRunner{c}, nil, r, []procscan.Proc{frozenProc(dir)}, opts(dir, "canvas"))
	if err == nil || !strings.Contains(err.Error(), "shimmer already has a live loop") {
		t.Fatalf("shared: err = %v", err)
	}
	own := procscan.Proc{PID: 901, Cwd: mp, Argv: []string{"bash", mp + "/tools/step-loop.sh", "mediakit#6"}}
	if _, err := Start(context.Background(), hcRunner{c}, nil, r, []procscan.Proc{own}, opts(mp, "mediakit#6")); err == nil {
		t.Error("own engine did not refuse")
	}

	pick := procscan.Proc{PID: 902, Cwd: dir, Argv: []string{"bash", dir + "/tools/step-loop.sh", "--pick", "canvas"}}
	elsewhere := frozenProc(filepath.Join(r.GitRepos, "noteapp"))
	nonbash := procscan.Proc{PID: 903, Cwd: dir, Argv: []string{"vim", dir + "/tools/step-loop.sh"}}
	if legacyEngine(pick, dir) || legacyEngine(elsewhere, dir) || legacyEngine(nonbash, dir) {
		t.Error("legacyEngine matched a --pick, foreign or non-bash process")
	}
	rel := procscan.Proc{PID: 904, Cwd: mp, Argv: []string{"bash", "tools/step-loop.sh", "mediakit"}}
	if !legacyEngine(frozenProc(dir), dir) || !legacyEngine(rel, mp) {
		t.Error("legacyEngine missed a frozen or relative-path engine")
	}
}

func TestStartForce(t *testing.T) {
	r := testRoots(t)
	dir := mkRepo(t, r, "shimmer", true)
	f, c := newClient(t)
	f.Add(hc.Terminal{Address: "t1", Name: "ty-shimmer-old", Labels: map[string]string{"tyson": "loop", "tyson.repo": "shimmer"}})
	o := opts(dir, "other-plan")
	o.Force = true
	if _, err := Start(context.Background(), hcRunner{c}, nil, r, []procscan.Proc{frozenProc(dir)}, o); err != nil {
		t.Fatal(err)
	}
	if len(f.Runs()) != 1 {
		t.Errorf("runs = %d", len(f.Runs()))
	}
}

func TestLoopIDLength(t *testing.T) {
	if got := LoopID("Shimmer", "Canvas Plan#3"); got != "shimmer-canvas-plan-3" {
		t.Errorf("id = %q", got)
	}
	long := LoopID("betaweb", strings.Repeat("x", 80))
	if len(long) != 26 {
		t.Errorf("len = %d (%q)", len(long), long)
	}
	for _, ch := range LoopID("a.b/c", "D_e:f") {
		if !(ch >= 'a' && ch <= 'z' || ch >= '0' && ch <= '9' || ch == '-' || ch == '_') {
			t.Errorf("bad char %q", ch)
		}
	}
	r := testRoots(t)
	dir := mkRepo(t, r, "betaweb", false)
	f, c := newClient(t)
	if _, err := Start(context.Background(), hcRunner{c}, nil, r, nil, opts(dir, strings.Repeat("y", 80))); err != nil {
		t.Fatal(err)
	}
	if n := f.Runs()[0].Name; len(n) != 29 {
		t.Errorf("terminal name %q len %d, want 29", n, len(n))
	}
	if ResolveID("shimmer/Canvas") != "shimmer-canvas" || ResolveID("shimmer-canvas") != "shimmer-canvas" {
		t.Errorf("ResolveID = %q %q", ResolveID("shimmer/Canvas"), ResolveID("shimmer-canvas"))
	}
}

func TestCraftedRefused(t *testing.T) {
	r := testRoots(t)
	dir := mkRepo(t, r, "core-lib", false)
	mkfile(t, filepath.Join(dir, "tools", "crafted.conf"), "x=1\n")
	if _, _, _, err := Family(dir); err == nil || !strings.Contains(err.Error(), "run it from mediakit") {
		t.Fatalf("Family err = %v", err)
	}
	f, c := newClient(t)
	if _, err := Start(context.Background(), hcRunner{c}, nil, r, nil, opts(dir, "all")); err == nil ||
		!strings.Contains(err.Error(), "run it from mediakit") {
		t.Errorf("Start err = %v", err)
	}
	if len(f.Runs()) != 0 {
		t.Error("Run was called")
	}
}

func TestStartIDClash(t *testing.T) {
	r := testRoots(t)
	dir := mkRepo(t, r, "shimmer", true)
	f, c := newClient(t)
	f.Add(hc.Terminal{Address: "t1", Name: "ty-shimmer-canvas"})
	ctx := context.Background()
	t2, err := Start(ctx, hcRunner{c}, nil, r, nil, opts(dir, "canvas"))
	if err != nil {
		t.Fatal(err)
	}
	if t2.Name != "ty-shimmer-canvas-2" {
		t.Errorf("name = %q", t2.Name)
	}
	if _, err := os.Stat(filepath.Join(r.StateDir, "loops", "shimmer-canvas-2", "start.json")); err != nil {
		t.Error(err)
	}
	// Clash on a truncated id: the suffix still fits in 26.
	long := strings.Repeat("z", 40)
	base := LoopID("shimmer", long)
	f.Add(hc.Terminal{Address: "t9", Name: "ty-" + base})
	o := opts(dir, long)
	o.Force = true
	t3, err := Start(ctx, hcRunner{c}, nil, r, nil, o)
	if err != nil {
		t.Fatal(err)
	}
	id := strings.TrimPrefix(t3.Name, "ty-")
	if len(id) != 26 || !strings.HasSuffix(id, "-2") || id == base {
		t.Errorf("clash id = %q (base %q)", id, base)
	}
}

func TestEnvFromCaller(t *testing.T) {
	r := testRoots(t)
	interop := func() string { return "/run/WSL/7_interop" }
	e := Env(r, []string{"PATH=/usr/local/go/bin:/home/x/.cargo/bin:/usr/bin", "LANG=en_US.UTF-8", "USER=dev",
		"STEP_LOOP_MAX_HOURS=6", "STEP_LOOP_IDLE_MIN=5", "OTHER=drop"}, map[string]string{"STEP_LOOP_IDLE_MIN": "1", "NEW": "k"}, interop)
	if !strings.Contains(e["PATH"], "/usr/local/go/bin") || !strings.Contains(e["PATH"], ".cargo/bin") {
		t.Errorf("PATH = %q", e["PATH"])
	}
	if e["LANG"] != "en_US.UTF-8" || e["STEP_LOOP_MAX_HOURS"] != "6" || e["STEP_LOOP_IDLE_MIN"] != "1" || e["NEW"] != "k" {
		t.Errorf("env = %v", e)
	}
	if _, ok := e["OTHER"]; ok {
		t.Error("unrelated caller var copied")
	}
	if e["WSL_INTEROP"] != "/run/WSL/7_interop" || e["HOME"] != r.Home || e["XDG_RUNTIME_DIR"] != r.RuntimeDir {
		t.Errorf("env = %v", e)
	}
	e = Env(r, nil, nil, interop)
	wantPath := r.Home + "/.local/bin:" + r.Home + "/go/bin:/usr/local/go/bin:/usr/local/bin:/usr/bin:/bin"
	if e["PATH"] != wantPath || e["LANG"] != "C.UTF-8" {
		t.Errorf("fallback PATH = %q LANG = %q", e["PATH"], e["LANG"])
	}
	e = Env(r, []string{"PATH="}, nil, interop)
	if e["PATH"] != wantPath {
		t.Errorf("empty PATH fallback = %q", e["PATH"])
	}
}

// stopFixture writes a start.json for id and a run record naming runDir.
func stopFixture(t *testing.T, r paths.Roots, id, repoDir, stamp, run, runDir string) {
	t.Helper()
	sj, _ := json.Marshal(map[string]any{"id": id, "repoDir": repoDir, "repo": filepath.Base(repoDir)})
	mkfile(t, filepath.Join(r.StateDir, "loops", id, "start.json"), string(sj))
	rj, _ := json.Marshal(map[string]string{"run": run, "runDir": runDir})
	mkfile(t, filepath.Join(r.ShareDir, "logs", id, stamp+".run.json"), string(rj))
}

func listing(t *testing.T, dir string) []string {
	t.Helper()
	es, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, e := range es {
		out = append(out, e.Name())
	}
	return out
}

func TestStopWritesStopOnly(t *testing.T) {
	r := testRoots(t)
	dir := mkRepo(t, r, "shimmer", true)
	runs := filepath.Join(dir, ".superpowers", "loop")
	old := filepath.Join(runs, "20261114-090000")
	mine := filepath.Join(runs, "20261114-100000")
	other := filepath.Join(runs, "20261114-110000") // a second loop's newer run in the same repo
	for _, d := range []string{old, mine, other} {
		mkfile(t, filepath.Join(d, "run.log"), "x\n")
	}
	stopFixture(t, r, "shimmer-canvas", dir, "20261114-085900", "20261114-090000", old)
	stopFixture(t, r, "shimmer-canvas", dir, "20261114-095900", "20261114-100000", mine)
	stopFixture(t, r, "shimmer-other", dir, "20261114-105900", "20261114-110000", other)

	beforeOther := listing(t, other)
	beforeOld := listing(t, old)
	got, err := Stop(r, "shimmer-canvas")
	if err != nil {
		t.Fatal(err)
	}
	if got != filepath.Join(mine, "STOP") {
		t.Errorf("path = %q", got)
	}
	if !reflect.DeepEqual(listing(t, mine), []string{"STOP", "run.log"}) {
		t.Errorf("run dir = %v", listing(t, mine))
	}
	if !reflect.DeepEqual(listing(t, other), beforeOther) || !reflect.DeepEqual(listing(t, old), beforeOld) {
		t.Error("another run folder changed")
	}
	if !reflect.DeepEqual(listing(t, runs), []string{"20261114-090000", "20261114-100000", "20261114-110000"}) {
		t.Errorf("loop dir = %v", listing(t, runs))
	}
}

func TestStopRefusesForeignRunDir(t *testing.T) {
	r := testRoots(t)
	dir := mkRepo(t, r, "shimmer", true)
	foreign := t.TempDir()
	stopFixture(t, r, "shimmer-a", dir, "20261114-100000", "20261114-100000", foreign)
	if _, err := Stop(r, "shimmer-a"); err == nil {
		t.Error("foreign runDir accepted")
	}
	if _, err := os.Stat(filepath.Join(foreign, "STOP")); err == nil {
		t.Error("STOP written to a foreign dir")
	}
	// A run id that climbs out of the loop dir.
	esc := filepath.Join(dir, ".superpowers", "x")
	mkfile(t, filepath.Join(esc, "f"), "")
	stopFixture(t, r, "shimmer-b", dir, "20261114-100000", "../x", esc)
	if _, err := Stop(r, "shimmer-b"); err == nil {
		t.Error("escaping run id accepted")
	}
	if _, err := os.Stat(filepath.Join(esc, "STOP")); err == nil {
		t.Error("STOP written outside the run folders")
	}
}

func TestStopNoRunYet(t *testing.T) {
	r := testRoots(t)
	dir := mkRepo(t, r, "shimmer", true)
	sj, _ := json.Marshal(map[string]any{"id": "shimmer-c", "repoDir": dir})
	mkfile(t, filepath.Join(r.StateDir, "loops", "shimmer-c", "start.json"), string(sj))
	if _, err := Stop(r, "shimmer-c"); err == nil || !strings.Contains(err.Error(), "the run has not started yet; try again in a few seconds") {
		t.Errorf("err = %v", err)
	}
	if _, err := Stop(r, "nope"); err == nil {
		t.Error("unknown loop accepted")
	}
}

func TestStopIgnoresEarlierStartRecord(t *testing.T) {
	r := testRoots(t)
	dir := mkRepo(t, r, "shimmer", true)
	started := r.Now() // start.json "started" is this instant
	stamp := func(d time.Duration) string { return started.Add(d).In(time.Local).Format("20060102-150405") }
	oldRun := stamp(-2 * time.Hour)
	oldDir := filepath.Join(dir, ".superpowers", "loop", oldRun)
	mkfile(t, filepath.Join(oldDir, "run.log"), "x\n")
	stopFixture(t, r, "shimmer-canvas", dir, oldRun, oldRun, oldDir)
	sj, _ := json.Marshal(map[string]any{"id": "shimmer-canvas", "repoDir": dir, "started": started.Format("2006-01-02T15:04:05Z07:00")})
	mkfile(t, filepath.Join(r.StateDir, "loops", "shimmer-canvas", "start.json"), string(sj))

	// Only the previous start's record exists: the new run has not started yet.
	if _, err := Stop(r, "shimmer-canvas"); err == nil || !strings.Contains(err.Error(), "the run has not started yet") {
		t.Errorf("err = %v", err)
	}
	if _, err := os.Stat(filepath.Join(oldDir, "STOP")); err == nil {
		t.Error("STOP written into the earlier start's run folder")
	}

	// Once this start's record appears, it is used (a few seconds after start).
	newRun := stamp(3 * time.Second)
	newDir := filepath.Join(dir, ".superpowers", "loop", newRun)
	mkfile(t, filepath.Join(newDir, "run.log"), "x\n")
	stopFixture(t, r, "shimmer-canvas", dir, newRun, newRun, newDir)
	mkfile(t, filepath.Join(r.StateDir, "loops", "shimmer-canvas", "start.json"), string(sj))
	got, err := Stop(r, "shimmer-canvas")
	if err != nil || got != filepath.Join(newDir, "STOP") {
		t.Errorf("got %q, %v", got, err)
	}
}

func TestCurrentRunMatchesStop(t *testing.T) {
	r := testRoots(t)
	dir := mkRepo(t, r, "shimmer", true)
	run := "20261114-120000"
	runDir := filepath.Join(dir, ".superpowers", "loop", run)
	mkfile(t, filepath.Join(runDir, "run.log"), "x\n")
	stopFixture(t, r, "shimmer-canvas", dir, run, run, runDir)

	got, err := CurrentRun(r, "shimmer-canvas")
	if err != nil || got != run {
		t.Fatalf("CurrentRun = %q, %v", got, err)
	}
	if _, err := os.Stat(filepath.Join(runDir, "STOP")); err == nil {
		t.Fatal("CurrentRun wrote STOP")
	}
	p, err := Stop(r, "shimmer-canvas")
	if err != nil || filepath.Base(filepath.Dir(p)) != got {
		t.Fatalf("Stop wrote %q, %v; CurrentRun said %q", p, err, got)
	}

	// The same refusals as Stop, for the same causes.
	if _, err := CurrentRun(r, "nope"); err == nil || !strings.Contains(err.Error(), `no loop "nope" started by tyson`) {
		t.Errorf("unknown loop: %v", err)
	}
	r2 := testRoots(t)
	mkfile(t, filepath.Join(r2.StateDir, "loops", "x", "start.json"), `{"id":"x","repoDir":"`+dir+`"}`)
	if _, err := CurrentRun(r2, "x"); err == nil || !strings.Contains(err.Error(), "the run has not started yet") {
		t.Errorf("no record: %v", err)
	}
	bad := filepath.Join(dir, "elsewhere")
	mkfile(t, filepath.Join(bad, "run.log"), "x\n")
	stopFixture(t, r2, "x", dir, run, run, bad)
	if _, err := CurrentRun(r2, "x"); err == nil || !strings.Contains(err.Error(), "refusing") {
		t.Errorf("foreign run dir: %v", err)
	}
}

func TestFamilyMediakitWithCraftedConf(t *testing.T) {
	for _, conf := range []string{"crafted.conf", filepath.Join("tools", "crafted.conf")} {
		dir := filepath.Join(t.TempDir(), "mediakit")
		mkfile(t, filepath.Join(dir, "tools", "step-loop.sh"), "#!/bin/sh\n")
		mkfile(t, filepath.Join(dir, conf), "x=1\n")
		fam, script, style, err := Family(dir)
		if err != nil || fam != "mediakit" || style != "flag" || script != filepath.Join(dir, "tools", "step-loop.sh") {
			t.Errorf("%s: Family = %q %q %q %v", conf, fam, script, style, err)
		}
	}
}

func TestFamilyCraftedRepoRefused(t *testing.T) {
	for _, conf := range []string{"crafted.conf", filepath.Join("tools", "crafted.conf")} {
		dir := filepath.Join(t.TempDir(), "alive")
		mkfile(t, filepath.Join(dir, "tools", "step-loop.sh"), "#!/bin/sh\n")
		mkfile(t, filepath.Join(dir, conf), "x=1\n")
		if _, _, _, err := Family(dir); err == nil || !strings.Contains(err.Error(), "mediakit") {
			t.Errorf("%s: Family err = %v", conf, err)
		}
	}
}
