package wrap

import (
	"context"
	"bytes"
	"flag"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

// TestMain doubles as the wrapper binary: with WRAP_TEST_HELPER=1 the test
// executable runs wrap.Run with the arguments after "--helper", so the tests
// can run the wrapper as a real subprocess and signal it.
func TestMain(m *testing.M) {
	if os.Getenv("WRAP_TEST_HELPER") == "1" {
		os.Exit(helperMain(os.Args[1:]))
	}
	os.Exit(m.Run())
}

func helperMain(args []string) int {
	fs := flag.NewFlagSet("helper", flag.ContinueOnError)
	cfg := Config{}
	fs.StringVar(&cfg.Loop, "loop", "", "")
	fs.StringVar(&cfg.LogDir, "log-dir", "", "")
	fs.StringVar(&cfg.NoteFile, "note-file", "", "")
	fs.StringVar(&cfg.NoteStyle, "note-style", "", "")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	cfg.Argv = fs.Args()
	if kl := os.Getenv("WRAP_TEST_KILLLOG"); kl != "" {
		cfg.Kill = func(pid int, sig syscall.Signal) error {
			f, err := os.OpenFile(kl, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
			if err == nil {
				f.WriteString(strconv.Itoa(pid) + " " + strconv.Itoa(int(sig)) + "\n")
				f.Close()
			}
			return syscall.Kill(pid, sig)
		}
	}
	code, err := Run(context.Background(), cfg, os.Stdin, os.Stdout)
	if err != nil {
		os.Stderr.WriteString("helper: " + err.Error() + "\n")
	}
	return code
}

func helperCmd(t *testing.T, logDir string, extra []string, argv ...string) *exec.Cmd {
	t.Helper()
	args := append([]string{"--loop", "L1", "--log-dir", logDir}, extra...)
	args = append(args, "--")
	args = append(args, argv...)
	cmd := exec.Command(os.Args[0], args...)
	cmd.Env = append(os.Environ(), "WRAP_TEST_HELPER=1")
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	return cmd
}

func runHelper(t *testing.T, logDir string, extra []string, argv ...string) (stdout string, rc int) {
	t.Helper()
	cmd := helperCmd(t, logDir, extra, argv...)
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	err := cmd.Run()
	rc = 0
	if ee, ok := err.(*exec.ExitError); ok {
		rc = ee.ExitCode()
	} else if err != nil {
		t.Fatalf("helper: %v", err)
	}
	if errb.Len() > 0 {
		t.Logf("helper stderr: %s", errb.String())
	}
	return out.String(), rc
}

func writeScript(t *testing.T, name, body string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(p, []byte("#!/bin/sh\n"+body), 0o700); err != nil {
		t.Fatal(err)
	}
	return p
}

func glob1(t *testing.T, dir, pat string) string {
	t.Helper()
	m, err := filepath.Glob(filepath.Join(dir, pat))
	if err != nil || len(m) != 1 {
		t.Fatalf("glob %s in %s = %v, %v; want exactly one", pat, dir, m, err)
	}
	return m[0]
}

func TestWrapperTeesAndExits(t *testing.T) {
	logDir := filepath.Join(t.TempDir(), "logs", "L1")
	eng := writeScript(t, "eng.sh", "printf 'hello\\nworld\\n'; exit 3\n")
	out, rc := runHelper(t, logDir, nil, eng)
	if rc != 3 {
		t.Errorf("rc = %d, want the engine's 3", rc)
	}
	if out != "hello\r\nworld\r\n" {
		t.Errorf("stdout = %q", out)
	}
	logPath := glob1(t, logDir, "*.log")
	b, err := os.ReadFile(logPath)
	if err != nil || string(b) != out {
		t.Errorf("log = %q, %v; want the same bytes as stdout", b, err)
	}
	base := filepath.Base(logPath)
	if _, err := time.ParseInLocation("20060102-150405", strings.TrimSuffix(base, ".log"), time.Local); err != nil {
		t.Errorf("log name %q is not YYYYMMDD-HHMMSS.log: %v", base, err)
	}
	if fi, _ := os.Stat(logPath); fi.Mode().Perm() != 0o600 {
		t.Errorf("log mode = %v, want 0600", fi.Mode().Perm())
	}
	if fi, _ := os.Stat(logDir); fi.Mode().Perm() != 0o700 {
		t.Errorf("dir mode = %v, want 0700", fi.Mode().Perm())
	}
}

func TestWrapperEngineSeesTTY(t *testing.T) {
	eng := writeScript(t, "eng.sh", "if [ -t 0 ] && [ -t 1 ] && [ -t 2 ]; then echo tty; else echo notty; fi\nstty size\n")
	out, rc := runHelper(t, t.TempDir(), nil, eng)
	if rc != 0 {
		t.Errorf("rc = %d", rc)
	}
	if out != "tty\r\n40 200\r\n" {
		t.Errorf("stdout = %q, want a tty of 40 rows x 200 cols", out)
	}
}

func TestWrapperNoteStyles(t *testing.T) {
	eng := writeScript(t, "eng.sh", "for a in \"$@\"; do printf '[%s]\\n' \"$a\"; done\n")
	note := filepath.Join(t.TempDir(), "note.txt")
	if err := os.WriteFile(note, []byte("do the thing\nline two"), 0o600); err != nil {
		t.Fatal(err)
	}
	norm := func(s string) string { return strings.ReplaceAll(s, "\r", "") }
	cases := []struct {
		name  string
		extra []string
		want  string
	}{
		{"none", nil, "[--x]\n"},
		{"positional", []string{"--note-file", note, "--note-style", "positional"}, "[--x]\n[do the thing\nline two]\n"},
		{"flag", []string{"--note-file", note, "--note-style", "flag"}, "[--note]\n[do the thing\nline two]\n[--x]\n"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			out, rc := runHelper(t, t.TempDir(), c.extra, eng, "--x")
			if rc != 0 {
				t.Fatalf("rc = %d", rc)
			}
			if got := norm(out); got != c.want {
				t.Errorf("args = %q, want %q", got, c.want)
			}
		})
	}
}

func TestWrapperOutcome(t *testing.T) {
	logDir := t.TempDir()
	eng := writeScript(t, "eng.sh", "echo bye; exit 2\n")
	before := time.Now().Add(-time.Second)
	_, rc := runHelper(t, logDir, nil, eng)
	if rc != 2 {
		t.Fatalf("rc = %d, want 2", rc)
	}
	p := glob1(t, logDir, "*.outcome.json")
	o, err := ReadOutcome(p)
	if err != nil {
		t.Fatal(err)
	}
	if o.Loop != "L1" || o.ExitCode != 2 || o.Signal != 0 || o.Final != "" {
		t.Errorf("outcome = %+v", o)
	}
	if o.Started.Before(before) || o.Ended.Before(o.Started) || o.Ended.After(time.Now().Add(time.Second)) {
		t.Errorf("times = %v .. %v", o.Started, o.Ended)
	}
	if want := strings.TrimSuffix(glob1(t, logDir, "*.log"), ".log") + ".outcome.json"; p != want {
		t.Errorf("outcome path %s, want %s", p, want)
	}
	if tmp, _ := filepath.Glob(filepath.Join(logDir, "*.tmp*")); len(tmp) != 0 {
		t.Errorf("temp files left: %v", tmp)
	}
	raw, _ := os.ReadFile(p)
	for _, k := range []string{`"loop"`, `"started"`, `"ended"`, `"exit_code"`, `"signal"`, `"final"`} {
		if !strings.Contains(string(raw), k) {
			t.Errorf("outcome.json lacks key %s: %s", k, raw)
		}
	}
}

// stateOf returns the /proc state letter of pid, or 0 if it is gone.
func stateOf(pid int) byte {
	b, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/stat")
	if err != nil {
		return 0
	}
	s := string(b)
	i := strings.LastIndexByte(s, ')')
	if i < 0 || i+2 >= len(s) {
		return 0
	}
	return s[i+2]
}

func isGone(pid int) bool { s := stateOf(pid); return s == 0 || s == 'Z' || s == 'X' }

func waitPID(t *testing.T, path string) int {
	t.Helper()
	for end := time.Now().Add(5 * time.Second); time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
		if b, err := os.ReadFile(path); err == nil {
			if n, err := strconv.Atoi(strings.TrimSpace(string(b))); err == nil && n > 0 {
				return n
			}
		}
	}
	t.Fatalf("no pid in %s", path)
	return 0
}

const stubbornEngine = `dir=$1
setsid sh -c 'trap "" TERM HUP INT; echo $$ > "$0/a.pid"; exec sleep 300' "$dir" &
( sh -c 'echo $$ > "$0/b.pid"; exec sleep 300' "$dir" & )
exec sleep 300
`

// startStubborn runs the wrapper over stubbornEngine and waits until both
// tree members (a: setsid, ignores TERM/HUP/INT; b: orphaned grandchild) exist.
func startStubborn(t *testing.T, env ...string) (cmd *exec.Cmd, done chan error, a, b int) {
	t.Helper()
	dir := t.TempDir()
	eng := writeScript(t, "eng.sh", stubbornEngine)
	cmd = helperCmd(t, filepath.Join(dir, "logs"), nil, eng, dir)
	cmd.Env = append(cmd.Env, env...)
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	done = make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	t.Cleanup(func() {
		syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) // the helper's own group, started by this test
		for _, n := range []string{"a.pid", "b.pid"} {
			if bb, err := os.ReadFile(filepath.Join(dir, n)); err == nil {
				if p, err := strconv.Atoi(strings.TrimSpace(string(bb))); err == nil && p > 1 {
					syscall.Kill(p, syscall.SIGKILL)
				}
			}
		}
	})
	a = waitPID(t, filepath.Join(dir, "a.pid"))
	b = waitPID(t, filepath.Join(dir, "b.pid"))
	time.Sleep(100 * time.Millisecond)
	return
}

func TestWrapperHupThenKillLeavesNothing(t *testing.T) {
	cmd, done, a, b := startStubborn(t)
	if isGone(a) || isGone(b) {
		t.Fatalf("fixture died early: a=%d b=%d", a, b)
	}
	syscall.Kill(cmd.Process.Pid, syscall.SIGHUP)
	var werr error
	exited := false
	select {
	case werr = <-done:
		exited = true
	case <-time.After(time.Second):
		syscall.Kill(cmd.Process.Pid, syscall.SIGKILL) // hc kill escalates after about 1 s
	}
	if exited {
		if ee, ok := werr.(*exec.ExitError); !ok || ee.ExitCode() != 129 {
			t.Errorf("wrapper exit = %v, want 129", werr)
		}
	} else {
		t.Logf("wrapper had to be KILLed at 1 s")
	}
	for end := time.Now().Add(2 * time.Second); ; time.Sleep(25 * time.Millisecond) {
		if isGone(a) && isGone(b) {
			return
		}
		if time.Now().After(end) {
			t.Fatalf("left behind: a=%d state %c, b=%d state %c", a, stateOf(a), b, stateOf(b))
		}
	}
}

func TestWrapperSecondSignalIgnored(t *testing.T) {
	killLog := filepath.Join(t.TempDir(), "kills.txt")
	cmd, done, a, b := startStubborn(t, "WRAP_TEST_KILLLOG="+killLog)
	syscall.Kill(cmd.Process.Pid, syscall.SIGHUP)
	time.Sleep(100 * time.Millisecond)
	syscall.Kill(cmd.Process.Pid, syscall.SIGTERM)
	syscall.Kill(cmd.Process.Pid, syscall.SIGINT)
	var werr error
	select {
	case werr = <-done:
	case <-time.After(4 * time.Second):
		t.Fatal("wrapper did not exit")
	}
	if ee, ok := werr.(*exec.ExitError); !ok || ee.ExitCode() != 129 {
		t.Errorf("wrapper exit = %v, want 129 (the first signal's)", werr)
	}
	raw, _ := os.ReadFile(killLog)
	seen := map[string]bool{}
	terms := 0
	for _, l := range strings.Split(strings.TrimSpace(string(raw)), "\n") {
		if seen[l] {
			t.Errorf("kill %q issued twice: a second terminate ran", l)
		}
		seen[l] = true
		if strings.HasSuffix(l, " 15") {
			terms++
		}
	}
	if terms == 0 {
		t.Errorf("no TERM issued; kill log: %q", raw)
	}
	for end := time.Now().Add(2 * time.Second); !(isGone(a) && isGone(b)); time.Sleep(25 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatalf("left behind: a=%d b=%d", a, b)
		}
	}
}
