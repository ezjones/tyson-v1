package main

import (
	"bytes"
	"path/filepath"
	"strings"
	"testing"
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
