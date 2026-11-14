package ptyx

import (
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"sort"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
)

// readAll reads the master until the slave side is gone (EIO on Linux) or a
// timeout, and returns what was printed.
func readAll(t *testing.T, master *os.File) string {
	t.Helper()
	ch := make(chan string, 1)
	go func() {
		b, _ := io.ReadAll(master) // EIO at hangup is the normal end
		ch <- string(b)
	}()
	select {
	case s := <-ch:
		return s
	case <-time.After(5 * time.Second):
		t.Fatal("timeout reading pty master")
		return ""
	}
}

func runOnPty(t *testing.T, rows, cols uint16, script string) string {
	t.Helper()
	master, slave, err := Open()
	if err != nil {
		t.Fatal(err)
	}
	defer master.Close()
	if rows != 0 {
		if err := SetSize(slave, rows, cols); err != nil {
			t.Fatal(err)
		}
	}
	cmd := exec.Command("sh", "-c", script)
	if err := Start(cmd, slave); err != nil {
		t.Fatal(err)
	}
	slave.Close()
	out := readAll(t, master)
	_ = cmd.Wait()
	return out
}

func TestOpenIsTTY(t *testing.T) {
	out := runOnPty(t, 0, 0, `[ -t 1 ] && echo tty`)
	if !strings.Contains(out, "tty") {
		t.Fatalf("output %q", out)
	}
}

func TestSetSize(t *testing.T) {
	out := runOnPty(t, 40, 132, `stty size`)
	if !strings.Contains(out, "40 132") {
		t.Fatalf("output %q", out)
	}
	master, slave, err := Open()
	if err != nil {
		t.Fatal(err)
	}
	defer master.Close()
	defer slave.Close()
	if err := SetSize(master, 7, 9); err != nil {
		t.Fatal(err)
	}
	r, c, err := Size(slave)
	if err != nil || r != 7 || c != 9 {
		t.Fatalf("Size = %d %d %v", r, c, err)
	}
}

// fakeProc writes <root>/<pid>/stat in the shape of /proc (comm may hold
// spaces and parentheses).
func fakeProc(t *testing.T, root string, pid int, comm, state string, ppid, pgid int, start uint64) {
	t.Helper()
	dir := filepath.Join(root, strconv.Itoa(pid))
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	// fields after ')': state ppid pgrp session tty tpgid flags minflt cminflt
	// majflt cmajflt utime stime cutime cstime priority nice threads itreal start
	s := fmt.Sprintf("%d (%s) %s %d %d %d 0 -1 0 0 0 0 0 0 0 0 0 20 0 1 0 %d 0 0\n",
		pid, comm, state, ppid, pgid, pgid, start)
	if err := os.WriteFile(filepath.Join(dir, "stat"), []byte(s), 0o644); err != nil {
		t.Fatal(err)
	}
}

// engine 100 (pgid 100) -> timeout 200 (own pgid 200) -> claude 300 (pgid 200)
// -> bash 400 (pgid 200); stray 500 unrelated; orphan 600 reparented to 100.
func buildFake(t *testing.T) string {
	root := t.TempDir()
	fakeProc(t, root, 1, "init", "S", 0, 1, 1)
	fakeProc(t, root, 100, "tyson engine", "S", 1, 100, 10)
	fakeProc(t, root, 150, "sibling (x) y", "S", 100, 100, 11) // same pgid as root
	fakeProc(t, root, 200, "timeout", "S", 100, 200, 20)
	fakeProc(t, root, 300, "claude", "S", 200, 200, 30)
	fakeProc(t, root, 400, "bash", "S", 300, 200, 40)
	fakeProc(t, root, 500, "other", "S", 1, 500, 50)
	fakeProc(t, root, 600, "orphan", "S", 100, 600, 60)
	if err := os.WriteFile(filepath.Join(root, "stat"), []byte("btime 1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	return root
}

func pids(ms []Member) []int {
	var p []int
	for _, m := range ms {
		p = append(p, m.PID)
	}
	sort.Ints(p)
	return p
}

func TestTreeFakeProc(t *testing.T) {
	root := buildFake(t)
	ms, err := Tree(root, 100)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := pids(ms), []int{100, 150, 200, 300, 400, 600}; !reflect.DeepEqual(got, want) {
		t.Fatalf("members %v want %v", got, want)
	}
	for _, m := range ms {
		if m.PID == 300 && (m.PGID != 200 || m.Start != 30) {
			t.Fatalf("member 300 = %+v", m)
		}
	}
	sub, _ := Tree(root, 200)
	if got, want := pids(sub), []int{200, 300, 400}; !reflect.DeepEqual(got, want) {
		t.Fatalf("subtree %v want %v", got, want)
	}
	if _, err := Tree(root, 999); err == nil {
		t.Fatal("missing root: want error")
	}
}

type sent struct {
	pid int
	sig syscall.Signal
}

type recorder struct {
	mu   sync.Mutex
	got  []sent
	hook func(pid int, sig syscall.Signal)
}

func (r *recorder) kill(pid int, sig syscall.Signal) error {
	r.mu.Lock()
	r.got = append(r.got, sent{pid, sig})
	r.mu.Unlock()
	if r.hook != nil {
		r.hook(pid, sig)
	}
	return nil
}

func (r *recorder) has(pid int, sig syscall.Signal) bool {
	for _, s := range r.got {
		if s.pid == pid && s.sig == sig {
			return true
		}
	}
	return false
}

// The recorder sends no real signal.
func TestTerminateTreeRecorder(t *testing.T) {
	root := buildFake(t)
	rec := &recorder{}
	// On TERM to 400, the fake pid is "reused": same pid, different start.
	rec.hook = func(pid int, sig syscall.Signal) {
		if pid == 400 && sig == syscall.SIGTERM {
			fakeProc(t, root, 400, "bash", "S", 1, 400, 4040)
		}
		if pid == 300 && sig == syscall.SIGTERM { // 300 really exits
			os.RemoveAll(filepath.Join(root, "300"))
		}
		if pid == 700 { // never expected
			t.Errorf("signalled 700")
		}
	}
	// A member that appears between the two snapshots is KILLed too.
	rec.hook2(t, root)
	if err := TerminateTree(root, 100, time.Now(), rec.kill); err != nil {
		t.Fatal(err)
	}
	for _, pid := range []int{200, 300, 400, 600} {
		if !rec.has(pid, syscall.SIGTERM) {
			t.Errorf("no TERM to pid %d: %v", pid, rec.got)
		}
	}
	for _, g := range []int{200, 600} {
		if !rec.has(-g, syscall.SIGTERM) {
			t.Errorf("no TERM to pgid %d: %v", g, rec.got)
		}
	}
	for _, s := range rec.got {
		switch s.pid {
		case 100, -100, 150, 500, -500, 1, -1, 0:
			t.Errorf("signalled forbidden target %+v", s)
		}
	}
	if rec.has(400, syscall.SIGKILL) {
		t.Error("KILL to pid 400 whose start changed (reused)")
	}
	if rec.has(300, syscall.SIGKILL) {
		t.Error("KILL to pid 300 that already exited")
	}
	for _, pid := range []int{200, 600, 800} {
		if !rec.has(pid, syscall.SIGKILL) {
			t.Errorf("no KILL to surviving pid %d: %v", pid, rec.got)
		}
	}
}

// hook2 adds pid 800 (child of 200) once the first TERM goes out, so it is
// only in the second snapshot.
func (r *recorder) hook2(t *testing.T, root string) {
	prev := r.hook
	done := false
	r.hook = func(pid int, sig syscall.Signal) {
		prev(pid, sig)
		if !done {
			done = true
			fakeProc(t, root, 800, "late", "S", 200, 200, 80)
		}
	}
}

func stateOf(pid int) (string, bool) {
	b, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/stat")
	if err != nil {
		return "", false
	}
	s := string(b)
	f := strings.Fields(s[strings.LastIndexByte(s, ')')+1:])
	if len(f) == 0 {
		return "", false
	}
	return f[0], true
}

func gone(pid int) bool {
	st, ok := stateOf(pid)
	return !ok || st == "Z" || st == "X"
}

// Real processes, all started by this test: the only test here that signals
// anything real, and it only signals pids from its own tree. Matching by name
// is never done.
func TestTerminateTreeSetsidTrapsTERM(t *testing.T) {
	if _, err := exec.LookPath("setsid"); err != nil {
		t.Skip("no setsid")
	}
	cmd := exec.Command("sh", "-c", `setsid sh -c 'trap "" TERM HUP INT; exec sleep 300' & wait`)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true} // own group, not the test's
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	rootPID := cmd.Process.Pid
	seen := map[int]bool{rootPID: true}
	t.Cleanup(func() {
		// Even on failure: kill what this test started, nothing else.
		for pid := range seen {
			_ = syscall.Kill(pid, syscall.SIGKILL)
		}
		_ = syscall.Kill(-rootPID, syscall.SIGKILL)
		_ = cmd.Wait()
	})

	var victim int
	for i := 0; i < 100 && victim == 0; i++ {
		time.Sleep(50 * time.Millisecond)
		ms, err := Tree("/proc", rootPID)
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range ms {
			seen[m.PID] = true
			if m.PID != rootPID && m.PGID != rootPID {
				victim = m.PID
			}
		}
	}
	if victim == 0 {
		t.Fatal("setsid grandchild never appeared in the tree")
	}
	time.Sleep(100 * time.Millisecond) // let it install the trap and exec

	start := time.Now()
	if err := TerminateTree("/proc", rootPID, start.Add(800*time.Millisecond), syscall.Kill); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 40 && !gone(victim); i++ {
		time.Sleep(50 * time.Millisecond)
	}
	if !gone(victim) {
		t.Fatalf("pid %d survived TERM and KILL", victim)
	}
	if el := time.Since(start); el > 2800*time.Millisecond {
		t.Fatalf("took %v", el)
	}
	if gone(rootPID) {
		t.Fatal("root must not be signalled")
	}
}
