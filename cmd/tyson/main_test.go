package main

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/ezjones/tyson-loop/internal/api"
	"github.com/ezjones/tyson-loop/internal/hc"
	"github.com/ezjones/tyson-loop/internal/model"
	"github.com/ezjones/tyson-loop/internal/monitor"
	"github.com/ezjones/tyson-loop/internal/paths"
)

func TestVersion(t *testing.T) {
	var out, errb bytes.Buffer
	if rc := run([]string{"version"}, &out, &errb); rc != 0 {
		t.Fatalf("rc = %d", rc)
	}
	if got, want := out.String(), "tyson "+version+"\n"; got != want {
		t.Errorf("out = %q, want %q", got, want)
	}
	if version != "dev" {
		t.Errorf("default version = %q, want dev", version)
	}
}

func TestUnknownSubcommand(t *testing.T) {
	var out, errb bytes.Buffer
	if rc := run([]string{"frobnicate"}, &out, &errb); rc != 2 {
		t.Fatalf("rc = %d, want 2", rc)
	}
	if !strings.Contains(errb.String(), "usage") {
		t.Errorf("stderr lacks usage: %q", errb.String())
	}
}

func TestNoArgsPrintsUsage(t *testing.T) {
	var out, errb bytes.Buffer
	if rc := run(nil, &out, &errb); rc != 2 {
		t.Fatalf("rc = %d, want 2", rc)
	}
	if !strings.Contains(errb.String(), "usage") {
		t.Errorf("stderr lacks usage: %q", errb.String())
	}
}

func TestEngineSubcommand(t *testing.T) {
	logDir := t.TempDir()
	var out, errb bytes.Buffer
	rc := run([]string{"engine", "--loop", "L9", "--log-dir", logDir, "--", "sh", "-c", "echo hi; exit 4"}, &out, &errb)
	if rc != 4 {
		t.Fatalf("rc = %d, want the engine's 4; stderr %q", rc, errb.String())
	}
	if !strings.Contains(out.String(), "hi") {
		t.Errorf("stdout = %q", out.String())
	}
	m, _ := filepath.Glob(filepath.Join(logDir, "*.outcome.json"))
	if len(m) != 1 {
		t.Fatalf("outcome files = %v", m)
	}
}

func TestEngineSubcommandUsageErrors(t *testing.T) {
	for _, args := range [][]string{
		{"engine", "--log-dir", "/x", "--", "true"},
		{"engine", "--loop", "a", "--", "true"},
		{"engine", "--loop", "a", "--log-dir", "/x"},
		{"engine", "--loop", "a", "--log-dir", "/x", "--note-style", "bogus", "--", "true"},
	} {
		var out, errb bytes.Buffer
		if rc := run(args, &out, &errb); rc != 2 {
			t.Errorf("run(%v) = %d, want 2", args, rc)
		}
	}
}

func TestStopNeedsAfterStep(t *testing.T) {
	var out, errb bytes.Buffer
	if rc := run([]string{"stop", "shimmer-canvas"}, &out, &errb); rc == 0 {
		t.Fatal("stop without --after-step succeeded")
	}
	if !strings.Contains(errb.String(), "phase 1 stops only after the step") {
		t.Errorf("stderr = %q", errb.String())
	}
}

func TestStartAttachUsage(t *testing.T) {
	var out, errb bytes.Buffer
	if rc := run([]string{"start"}, &out, &errb); rc != 2 {
		t.Errorf("start rc = %d", rc)
	}
	if rc := run([]string{"attach"}, &out, &errb); rc != 2 {
		t.Errorf("attach rc = %d", rc)
	}
}

func TestHubRejectsStrayArgs(t *testing.T) {
	var out, errb bytes.Buffer
	if code := run([]string{"hub", "extra"}, &out, &errb); code != 2 || !strings.Contains(errb.String(), "hub [--port") {
		t.Fatalf("code %d: %s", code, errb.String())
	}
}

type emptySrc struct{}

func (emptySrc) Snapshot() []model.Loop { return nil }
func (emptySrc) Loop(string, int) (model.LoopDetail, bool) {
	return model.LoopDetail{}, false
}
func (emptySrc) Log(monitor.LogFilter) []model.LogEntry { return nil }
func (emptySrc) Subscribe() (<-chan monitor.Event, func()) {
	return make(chan monitor.Event), func() {}
}

func TestHubHandlerServesPage(t *testing.T) {
	hosts := api.NewHostSet()
	hosts.Allow("127.0.0.1:7433")
	h := hubHandler(emptySrc{}, nil, nil, nil, hosts, nil, nil, nil)
	get := func(path, host string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodGet, path, nil)
		r.Host = host
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	if w := get("/", "127.0.0.1:7433"); w.Code != 200 || !strings.HasPrefix(w.Header().Get("Content-Type"), "text/html") {
		t.Errorf("/ = %d %q, want 200 text/html", w.Code, w.Header().Get("Content-Type"))
	}
	if w := get("/static/main.js", "127.0.0.1:7433"); w.Code != 200 {
		t.Errorf("/static/main.js = %d, want 200", w.Code)
	}
	if w := get("/api/loops", "127.0.0.1:7433"); w.Code != 200 || !strings.HasPrefix(w.Header().Get("Content-Type"), "application/json") {
		t.Errorf("/api/loops = %d %q, want 200 json", w.Code, w.Header().Get("Content-Type"))
	}
	if w := get("/", "evil.example"); w.Code != 421 {
		t.Errorf("/ with evil Host = %d, want 421", w.Code)
	}
}

func TestTopCommandWired(t *testing.T) {
	var out, errb bytes.Buffer
	if rc := run([]string{"top", "--help"}, &out, &errb); rc != 0 {
		t.Fatalf("rc = %d, stderr %q", rc, errb.String())
	}
	s := out.String() + errb.String()
	for _, w := range []string{"attach", "stop", "refresh", "quit", "filter"} {
		if !strings.Contains(s, w) {
			t.Errorf("help lacks %q: %q", w, s)
		}
	}
	if rc := run([]string{"top", "extra"}, &out, &errb); rc != 2 {
		t.Errorf("top with a positional: rc = %d, want 2", rc)
	}
}

func TestStopRefusesOtherRun(t *testing.T) {
	root := t.TempDir()
	roots := paths.Roots{StateDir: filepath.Join(root, "state"), ShareDir: filepath.Join(root, "share")}
	repo := filepath.Join(root, "repo")
	mk := func(p, body string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	cur := "20261114-120000"
	curDir := filepath.Join(repo, ".superpowers", "loop", cur)
	mk(filepath.Join(curDir, "run.log"), "x\n")
	mk(filepath.Join(roots.StateDir, "loops", "l1", "start.json"), `{"id":"l1","repoDir":"`+repo+`"}`)
	mk(filepath.Join(roots.ShareDir, "logs", "l1", cur+".run.json"), `{"run":"`+cur+`","runDir":"`+curDir+`"}`)

	stop := topStop(roots)
	// a row of an earlier start
	if _, err := stop("l1", "20261113-090000"); err == nil || !strings.Contains(err.Error(), "is not loop l1's current run") {
		t.Fatalf("err = %v", err)
	}
	if _, err := os.Stat(filepath.Join(curDir, "STOP")); err == nil {
		t.Fatal("STOP written for another run")
	}
	// the current run
	p, err := stop("l1", cur)
	if err != nil || p != filepath.Join(curDir, "STOP") {
		t.Fatalf("current run: %q, %v", p, err)
	}
}

func writeStartJSON(t *testing.T, roots paths.Roots, id, body string) {
	t.Helper()
	p := filepath.Join(roots.StateDir, "loops", id, "start.json")
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestAttachByRunner(t *testing.T) {
	roots := paths.Roots{StateDir: t.TempDir()}
	sock := "/tmp/tmux-1000/default"
	writeStartJSON(t, roots, "tm", `{"id":"tm","runner":"tmux","session":"ty-tm","socket":"`+sock+`"}`)
	writeStartJSON(t, roots, "hcl", `{"id":"hcl","runner":"hc","terminal":"t1"}`)
	writeStartJSON(t, roots, "old", `{"id":"old","terminal":"t2"}`)
	environ := []string{"A=1", "TMUX=" + sock + ",123,0", "B=2"}
	noTmux := []string{"A=1", "B=2"}
	env := func(m map[string]string) func(string) string {
		return func(k string) string { return m[k] }
	}
	cases := []struct {
		name    string
		id      string
		environ []string
		getenv  func(string) string
		bin     string
		argv    []string
		wantEnv []string
	}{
		{"tmux outside", "tm", []string{"A=1", "B=2"}, env(nil), "tmux",
			[]string{"tmux", "-S", sock, "attach-session", "-t", "=ty-tm"}, noTmux},
		{"tmux inside same socket", "tm", environ, env(map[string]string{"TMUX": sock + ",123,0"}), "tmux",
			[]string{"tmux", "-S", sock, "switch-client", "-t", "=ty-tm"}, environ},
		{"tmux inside other socket", "tm", environ, env(map[string]string{"TMUX": "/tmp/other,9,0"}), "tmux",
			[]string{"tmux", "-S", sock, "attach-session", "-t", "=ty-tm"}, noTmux},
		{"hc", "hcl", environ, env(nil), "hc", []string{"hc", "attach", "ty-hcl"}, environ},
		{"no runner field", "old", environ, env(nil), "hc", []string{"hc", "attach", "ty-old"}, environ},
		{"no start.json", "none", environ, env(nil), "hc", []string{"hc", "attach", "ty-none"}, environ},
	}
	for _, c := range cases {
		bin, argv, e := attachPlan(roots, c.getenv, c.environ, c.id)
		if bin != c.bin || !reflect.DeepEqual(argv, c.argv) || !reflect.DeepEqual(e, c.wantEnv) {
			t.Errorf("%s: got %s %q %q", c.name, bin, argv, e)
		}
	}
}

func TestStartRunnerFlag(t *testing.T) {
	var out, errb bytes.Buffer
	if rc := run([]string{"start", "--runner", "screen", "x", "y"}, &out, &errb); rc != 2 ||
		!strings.Contains(errb.String(), "runner") {
		t.Errorf("bad runner rc=%d err=%q", rc, errb.String())
	}
	_, fsock := hc.NewFake(t)
	dead := filepath.Join(t.TempDir(), "none.sock")
	ctx := context.Background()

	r, peers, closeFn, err := startRunners(ctx, "hc", fsock)
	if err != nil || r.Name() != "hc" || len(peers) != 1 || peers[0].Name() != "tmux" {
		t.Errorf("hc: %v %v %v", r, peers, err)
	}
	closeFn()
	if _, _, _, err := startRunners(ctx, "hc", dead); err == nil {
		t.Error("hc runner with the core down must fail")
	}
	r, peers, closeFn, err = startRunners(ctx, "tmux", fsock)
	if err != nil || r.Name() != "tmux" || len(peers) != 1 || peers[0].Name() != "hc" {
		t.Errorf("tmux+hc: %v %v %v", r, peers, err)
	}
	closeFn()
	r, peers, closeFn, err = startRunners(ctx, "tmux", dead)
	if err != nil || r.Name() != "tmux" || len(peers) != 0 {
		t.Errorf("tmux, hc down: %v %v %v", r, peers, err)
	}
	closeFn()
}

func TestWebCommandWired(t *testing.T) {
	var out, errb bytes.Buffer
	if rc := run([]string{"web", "extra"}, &out, &errb); rc != 2 {
		t.Errorf("web with a positional: rc = %d, want 2", rc)
	}
	if rc := run([]string{"web", "--help"}, &out, &errb); rc != 0 || !strings.Contains(out.String()+errb.String(), "print") {
		t.Errorf("web --help: rc = %d %q", rc, out.String()+errb.String())
	}
}

func TestRunnerSubcommandArgs(t *testing.T) {
	for _, args := range [][]string{
		{"runner"},
		{"runner", "on"},
		{"runner", "reboot", "fw"},
		{"runner", "off", "fw", "extra"},
	} {
		var out, errb bytes.Buffer
		if rc := run(args, &out, &errb); rc != 2 || !strings.Contains(errb.String(), "runner on|off|cancel-drain") {
			t.Errorf("%v: rc %d: %s", args, rc, errb.String())
		}
	}
}

func TestUsageMentionsRunner(t *testing.T) {
	if !strings.Contains(usage, "runner on|off|cancel-drain <name>") {
		t.Error(usage)
	}
}

func TestHubHandlerWiresRunnerSwitch(t *testing.T) {
	hosts := api.NewHostSet()
	hosts.Allow("127.0.0.1:7433")
	h := hubHandler(emptySrc{}, nil, nil, nil, hosts, nil, nil, nil)
	r := httptest.NewRequest(http.MethodPost, "/api/runners/fw/off", nil)
	r.Host = "127.0.0.1:7433"
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != 405 {
		t.Errorf("no controller: POST = %d, want 405", w.Code)
	}
}

func TestHubHandlerServesUI(t *testing.T) {
	hosts := api.NewHostSet()
	hosts.Allow("127.0.0.1:7433")
	h := hubHandler(emptySrc{}, nil, nil, nil, hosts, nil, nil, nil)
	do := func(method, path, host string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, path, nil)
		r.Host = host
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	if w := do("GET", "/", "127.0.0.1:7433"); w.Code != 200 || !strings.Contains(w.Body.String(), "TYSON//OS") ||
		!strings.Contains(w.Header().Get("Content-Security-Policy"), "default-src 'self'") {
		t.Errorf("/ = %d, want the new index with the CSP", w.Code)
	}
	if w := do("GET", "/static/main.js", "127.0.0.1:7433"); w.Code != 200 {
		t.Errorf("/static/main.js = %d", w.Code)
	}
	if w := do("GET", "/favicon.ico", "127.0.0.1:7433"); w.Code != 200 {
		t.Errorf("/favicon.ico = %d", w.Code)
	}
	if w := do("GET", "/?loop=x%2Fy", "127.0.0.1:7433"); w.Code != 302 || w.Header().Get("Location") != "/#/loops/x%2Fy" {
		t.Errorf("/?loop= = %d %q", w.Code, w.Header().Get("Location"))
	}
	if w := do("GET", "/os", "127.0.0.1:7433"); w.Code != 302 || w.Header().Get("Location") != "/" {
		t.Errorf("/os = %d %q", w.Code, w.Header().Get("Location"))
	}
	if w := do("GET", "/", "evil.test"); w.Code == 200 {
		t.Errorf("/ with a foreign Host = %d, want refused", w.Code)
	}
	if w := do("POST", "/", "127.0.0.1:7433"); w.Code == 200 || w.Code == 302 {
		t.Errorf("POST / = %d, want refused", w.Code)
	}
	if w := do("GET", "/api/loops", "127.0.0.1:7433"); w.Code != 200 {
		t.Errorf("/api/loops = %d", w.Code)
	}
}

func TestCommitReposSkipsIgnored(t *testing.T) {
	roots := paths.Roots{ConfigDir: filepath.Join(t.TempDir(), "cfg")}
	p := filepath.Join(roots.ConfigDir, "tyson", "ignore.conf")
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte("atlas\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	got := commitRepos(roots, []string{"/r/shimmer", "/r/atlas", "/r/mediakit"})
	var names []string
	for _, r := range got {
		names = append(names, r.Name)
	}
	if strings.Join(names, " ") != "shimmer mediakit" {
		t.Errorf("repos = %v", names)
	}
}
