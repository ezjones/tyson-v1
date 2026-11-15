package main

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ezjones/tyson-loop/internal/api"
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
	h := hubHandler(emptySrc{}, hosts)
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
	if w := get("/static/page.js", "127.0.0.1:7433"); w.Code != 200 {
		t.Errorf("/static/page.js = %d, want 200", w.Code)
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
