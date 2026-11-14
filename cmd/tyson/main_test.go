package main

import (
	"bytes"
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
