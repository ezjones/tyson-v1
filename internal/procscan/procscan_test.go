package procscan

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const btime = 1700000000

type fakeProc struct {
	pid, ppid, pgid int
	comm            string
	start           int64 // clock ticks
	argv            []string
	cwd             string
	environ         map[string]string
}

func writeRoot(t *testing.T, procs ...fakeProc) string {
	t.Helper()
	root := t.TempDir()
	write := func(p string, b []byte) {
		if err := os.WriteFile(p, b, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write(filepath.Join(root, "stat"), []byte(fmt.Sprintf("cpu  1 2 3\nbtime %d\nprocesses 9\n", btime)))
	for _, p := range procs {
		d := filepath.Join(root, fmt.Sprint(p.pid))
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
		// fields after comm: state(3) ppid(4) pgrp(5) ... starttime(22)
		rest := []string{"S", fmt.Sprint(p.ppid), fmt.Sprint(p.pgid)}
		for i := 6; i <= 22; i++ {
			rest = append(rest, "0")
		}
		rest[len(rest)-1] = fmt.Sprint(p.start)
		rest = append(rest, "0", "0")
		write(filepath.Join(d, "stat"), []byte(fmt.Sprintf("%d (%s) %s\n", p.pid, p.comm, strings.Join(rest, " "))))
		write(filepath.Join(d, "cmdline"), []byte(strings.Join(p.argv, "\x00")+"\x00"))
		if p.cwd != "" {
			if err := os.Symlink(p.cwd, filepath.Join(d, "cwd")); err != nil {
				t.Fatal(err)
			}
		}
		if p.environ != nil {
			var b strings.Builder
			for k, v := range p.environ {
				b.WriteString(k + "=" + v + "\x00")
			}
			write(filepath.Join(d, "environ"), []byte(b.String()))
		}
	}
	return root
}

func byPID(ps []Proc, pid int) (Proc, bool) {
	for _, p := range ps {
		if p.PID == pid {
			return p, true
		}
	}
	return Proc{}, false
}

func TestScanParsesStat(t *testing.T) {
	root := writeRoot(t, fakeProc{pid: 42, ppid: 7, pgid: 9, comm: "a) (b ) x", start: 100,
		argv: []string{"bash", "x.sh"}, cwd: "/tmp/work"})
	ps, err := Scan(root)
	if err != nil {
		t.Fatal(err)
	}
	p, ok := byPID(ps, 42)
	if !ok {
		t.Fatalf("pid 42 missing: %+v", ps)
	}
	if p.PPID != 7 || p.PGID != 9 {
		t.Errorf("ppid/pgid = %d/%d, want 7/9", p.PPID, p.PGID)
	}
	if p.Cwd != "/tmp/work" {
		t.Errorf("cwd = %q", p.Cwd)
	}
	if len(p.Argv) != 2 || p.Argv[0] != "bash" || p.Argv[1] != "x.sh" {
		t.Errorf("argv = %q", p.Argv)
	}
}

func TestScanStart(t *testing.T) {
	root := writeRoot(t, fakeProc{pid: 5, ppid: 1, pgid: 5, comm: "claude", start: 1234, argv: []string{"claude"}})
	ps, err := Scan(root)
	if err != nil {
		t.Fatal(err)
	}
	p, _ := byPID(ps, 5)
	want := time.Unix(btime, 0).Add(12340 * time.Millisecond)
	if !p.Start.Equal(want) {
		t.Errorf("start = %v, want %v", p.Start, want)
	}
}

func TestScanVanishedPid(t *testing.T) {
	root := writeRoot(t, fakeProc{pid: 5, ppid: 1, pgid: 5, comm: "a", argv: []string{"a"}})
	// pid 6: directory exists but its files are gone (process vanished mid-scan).
	if err := os.MkdirAll(filepath.Join(root, "6"), 0o755); err != nil {
		t.Fatal(err)
	}
	// pid 7: stat exists but cmdline does not.
	if err := os.MkdirAll(filepath.Join(root, "7"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "7", "stat"), []byte("7 (x) S 1 7 0\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	ps, err := Scan(root)
	if err != nil {
		t.Fatalf("vanished pid must not be an error: %v", err)
	}
	if _, ok := byPID(ps, 6); ok {
		t.Error("pid 6 should be skipped")
	}
	if _, ok := byPID(ps, 7); ok {
		t.Error("pid 7 should be skipped")
	}
	if _, ok := byPID(ps, 5); !ok {
		t.Error("pid 5 should be present")
	}
}

func TestScanUnreadableCwdEnvironEmpty(t *testing.T) {
	root := writeRoot(t, fakeProc{pid: 5, ppid: 1, pgid: 5, comm: "bash", argv: []string{"bash", "x"}})
	ps, err := Scan(root)
	if err != nil {
		t.Fatal(err)
	}
	p, _ := byPID(ps, 5)
	if p.Cwd != "" || len(p.Env) != 0 {
		t.Errorf("cwd=%q env=%v, want empty", p.Cwd, p.Env)
	}
}

func TestScanEnvOnlyForBash(t *testing.T) {
	env := map[string]string{
		"STEP_LOOP_FROZEN": "/r/.superpowers/loop/1",
		"LOOP_REPO":        "/r",
		"STEP_LOOP_MODEL":  "opus",
		"HOME":             "/home/x",
		"SECRET_TOKEN":     "s3cret",
	}
	root := writeRoot(t,
		fakeProc{pid: 10, ppid: 1, pgid: 10, comm: "bash", argv: []string{"/usr/bin/bash", "step-loop.sh"}, environ: env},
		fakeProc{pid: 11, ppid: 10, pgid: 10, comm: "claude", argv: []string{"claude", "-p"}, environ: env},
	)
	ps, err := Scan(root)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := byPID(ps, 10)
	if len(b.Env) != 3 || b.Env["STEP_LOOP_FROZEN"] == "" || b.Env["LOOP_REPO"] != "/r" || b.Env["STEP_LOOP_MODEL"] != "opus" {
		t.Errorf("bash env = %v", b.Env)
	}
	if _, bad := b.Env["HOME"]; bad {
		t.Error("HOME leaked")
	}
	if _, bad := b.Env["SECRET_TOKEN"]; bad {
		t.Error("SECRET_TOKEN leaked")
	}
	c, _ := byPID(ps, 11)
	if len(c.Env) != 0 {
		t.Errorf("non-bash env = %v, want none", c.Env)
	}
}

func stepClaude(extra ...string) Proc {
	argv := []string{"claude", "-p", "do the thing", "--output-format", "json", "--permission-mode", "auto",
		"--model", "opus", "--name", "step-loop 20261113-220227 #14 #165",
		"--settings", `{"hooks":{}}`, "--disallowedTools", "ScheduleWakeup"}
	return Proc{PID: 3, PPID: 2, Argv: append(argv, extra...)}
}

func TestStepName(t *testing.T) {
	timeout := Proc{PID: 2, PPID: 1, Argv: []string{"timeout", "--kill-after=60", "3600", "claude", "-p", "x",
		"--name", "step-loop 20261113-220227 #14 #165"}}
	c := stepClaude()
	c.PPID = timeout.PID
	if n, ok := StepName(c); !ok || n != "step-loop 20261113-220227 #14 #165" {
		t.Errorf("StepName = %q, %v", n, ok)
	}
	if _, ok := StepName(timeout); ok {
		t.Error("timeout wrapper is not a step claude")
	}
}

func TestStepNameIgnoresInteractive(t *testing.T) {
	for _, argv := range [][]string{
		{"claude"},
		{"claude", "--resume", "abc"},
		{"claude", "--name", "step-loop r #1 x"}, // no -p
		{"claude", "-p", "x"},                    // no --name
		{"claude", "-p", "x", "--name"},          // --name last, no value
		{"bash", "-p", "--name", "step-loop r #1 x"},
	} {
		if n, ok := StepName(Proc{Argv: argv}); ok {
			t.Errorf("%q: got %q, want none", argv, n)
		}
	}
	if n, ok := StepName(Proc{Argv: []string{"/home/u/.local/bin/claude", "-p", "x", "--name", "n"}}); !ok || n != "n" {
		t.Errorf("full path claude: %q %v", n, ok)
	}
}

func TestIsResume(t *testing.T) {
	if IsResume(stepClaude()) {
		t.Error("first run is not a resume")
	}
	if !IsResume(stepClaude("--resume", "abcd-1234")) {
		t.Error("--resume with -p and --name is a resume")
	}
	if IsResume(Proc{Argv: []string{"claude", "--resume", "abcd"}}) {
		t.Error("interactive --resume is not a step resume")
	}
	if IsResume(Proc{Argv: []string{"bash", "-p", "--resume", "x", "--name", "n"}}) {
		t.Error("non-claude is not a resume")
	}
}

func TestTreeDescendants(t *testing.T) {
	ps := []Proc{
		{PID: 1, PPID: 0},
		{PID: 10, PPID: 1},  // engine
		{PID: 20, PPID: 10}, // timeout
		{PID: 30, PPID: 20}, // claude
		{PID: 40, PPID: 30}, // bash
		{PID: 50, PPID: 1},  // unrelated
	}
	tr := NewTree(ps)
	ch := tr.Children(10)
	if len(ch) != 1 || ch[0].PID != 20 {
		t.Errorf("children(10) = %+v", ch)
	}
	d := tr.Descendants(10)
	got := map[int]bool{}
	for _, p := range d {
		got[p.PID] = true
	}
	if len(d) != 3 || !got[20] || !got[30] || !got[40] {
		t.Errorf("descendants(10) = %+v", d)
	}
	if len(tr.Descendants(40)) != 0 || len(tr.Descendants(999)) != 0 {
		t.Error("leaf/unknown pid has no descendants")
	}
}

func TestTreeDescendantsCycleSafe(t *testing.T) {
	tr := NewTree([]Proc{{PID: 1, PPID: 2}, {PID: 2, PPID: 1}})
	if d := tr.Descendants(1); len(d) != 1 {
		t.Errorf("cycle: %+v", d)
	}
}
