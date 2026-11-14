package main

import (
	"bufio"
	"io"
	"net/http"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/ezjones/tyson-loop/internal/monitor"
)

func TestPreviewFixtureStates(t *testing.T) {
	f := newFixture()
	loops := f.Snapshot()
	if len(loops) != 6 {
		t.Fatalf("want 6 loops, got %d", len(loops))
	}
	seen := map[string]bool{}
	for _, l := range loops {
		seen[l.State] = true
		d, ok := f.Loop(l.ID, 0)
		if !ok {
			t.Fatalf("no detail for %s", l.ID)
		}
		if d.Issue.Title == "" || d.Issue.URL == "" {
			t.Errorf("%s: no issue", l.ID)
		}
		if len(d.Feed) == 0 {
			t.Errorf("%s: no feed", l.ID)
		}
	}
	for _, s := range []string{"running", "needs-you", "waiting", "done", "stopped", "crashed"} {
		if !seen[s] {
			t.Errorf("state %s missing", s)
		}
	}
	if len(f.Log(monitor.LogFilter{})) == 0 {
		t.Error("no log")
	}
}

func TestPreviewExitsOnEOF(t *testing.T) {
	pr, pw := io.Pipe()
	outR, outW := io.Pipe()
	done := make(chan error, 1)
	go func() { done <- run([]string{"--for", "1m"}, pr, outW) }()
	line, err := bufio.NewReader(outR).ReadString('\n')
	if err != nil {
		t.Fatal(err)
	}
	m := regexp.MustCompile(`^preview: (http://127\.0\.0\.1:\d+/)\n$`).FindStringSubmatch(line)
	if m == nil {
		t.Fatalf("bad line %q", line)
	}
	go io.Copy(io.Discard, outR)
	resp, err := http.Get(m[1])
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != 200 || !strings.Contains(string(b), "state-needs-you") {
		t.Fatalf("page: %d", resp.StatusCode)
	}
	r2, err := http.Get(m[1] + "api/loops")
	if err != nil || r2.StatusCode != 200 {
		t.Fatalf("api: %v", err)
	}
	r2.Body.Close()
	pw.Close()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("did not exit on stdin EOF")
	}
}

func TestPreviewExitsAfterFor(t *testing.T) {
	pr, pw := io.Pipe()
	defer pw.Close()
	done := make(chan error, 1)
	go func() { done <- run([]string{"--for", "200ms"}, pr, io.Discard) }()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("did not exit after --for")
	}
}
