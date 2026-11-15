package launch

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"

	"github.com/ezjones/tyson-loop/internal/hc"
	"github.com/ezjones/tyson-loop/internal/procscan"
)

// tmuxRec is an injected tmux: it records every argv and answers from handle.
type tmuxRec struct {
	mu     sync.Mutex
	calls  [][]string
	handle func(args []string) ([]byte, error)
}

func (m *tmuxRec) run(_ context.Context, args ...string) ([]byte, error) {
	m.mu.Lock()
	m.calls = append(m.calls, append([]string(nil), args...))
	m.mu.Unlock()
	if m.handle != nil {
		if out, err := m.handle(args); out != nil || err != nil {
			return out, err
		}
	}
	switch args[0] {
	case "-V":
		return []byte("tmux 3.5a\n"), nil
	case "list-sessions":
		return []byte(""), nil
	case "new-session":
		return []byte("/tmp/tmux-1000/default\n"), nil
	}
	return nil, nil
}

func (m *tmuxRec) newSessions() [][]string {
	var out [][]string
	for _, c := range m.calls {
		if c[0] == "new-session" {
			out = append(out, c)
		}
	}
	return out
}

func (m *tmuxRec) runner() tmuxRunner { return tmuxRunner{run: m.run} }

func noServer(args []string) ([]byte, error) {
	if args[0] == "list-sessions" {
		return []byte("no server running on /tmp/tmux-1000/default\n"), errors.New("exit status 1")
	}
	return nil, nil
}

func engineProc(id string) procscan.Proc {
	return procscan.Proc{PID: 700, PPID: 1, Argv: []string{self, "engine", "--loop", id, "--", "/x/tools/step-loop.sh", "a"}}
}

func TestTmuxStartArgv(t *testing.T) {
	r := testRoots(t)
	dir := mkRepo(t, r, "shimmer", true)
	m := &tmuxRec{}
	o := opts(dir, "canvas")
	o.Note = "hello"
	o.Knobs = map[string]string{"STEP_LOOP_X": "1"}
	st, err := Start(context.Background(), m.runner(), nil, r, nil, o)
	if err != nil {
		t.Fatal(err)
	}
	envPath, err := exec.LookPath("env")
	if err != nil {
		t.Fatal(err)
	}
	envPath, _ = filepath.Abs(envPath)
	ns := m.newSessions()
	if len(ns) != 1 {
		t.Fatalf("new-session calls = %d (%v)", len(ns), m.calls)
	}
	got := ns[0]
	// the K=V words sit between "-i" and self
	i := indexOf(got, "-i")
	j := indexOf(got, self)
	if i < 0 || j < i {
		t.Fatalf("argv = %q", got)
	}
	kv := got[i+1 : j]
	wantKV := []string{"HOME=" + r.Home, "LANG=en_US.UTF-8", "PATH=/usr/local/go/bin:/usr/bin",
		"STEP_LOOP_X=1", "TERM=xterm-256color", "USER=dev", "WSL_INTEROP=/run/WSL/42_interop",
		"XDG_RUNTIME_DIR=" + r.RuntimeDir}
	if !reflect.DeepEqual(kv, wantKV) {
		t.Errorf("env words = %q\nwant        %q", kv, wantKV)
	}
	nf := filepath.Join(r.StateDir, "loops", "shimmer-canvas", "note")
	want := []string{"new-session", "-d", "-s", "ty-shimmer-canvas", "-c", dir, "-x", "200", "-y", "50",
		"-P", "-F", "#{socket_path}", envPath, "-i"}
	want = append(want, wantKV...)
	want = append(want, self, "engine", "--loop", "shimmer-canvas",
		"--log-dir", filepath.Join(r.ShareDir, "logs", "shimmer-canvas"),
		"--note-file", nf, "--note-style", "positional",
		"--", filepath.Join(dir, "tools", "step-loop.sh"), "canvas")
	if !reflect.DeepEqual(got, want) {
		t.Errorf("argv = %q\nwant   %q", got, want)
	}
	if !filepath.IsAbs(got[13]) {
		t.Errorf("env path %q not absolute", got[13])
	}
	if st.Runner != "tmux" || st.Name != "ty-shimmer-canvas" || st.Socket != "/tmp/tmux-1000/default" || st.Terminal != "" {
		t.Errorf("started = %+v", st)
	}
	b, err := os.ReadFile(filepath.Join(r.StateDir, "loops", "shimmer-canvas", "start.json"))
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range []string{`"runner":"tmux"`, `"session":"ty-shimmer-canvas"`, `"socket":"/tmp/tmux-1000/default"`} {
		if !strings.Contains(string(b), s) {
			t.Errorf("start.json lacks %s: %s", s, b)
		}
	}
	for _, c := range m.calls {
		switch c[0] {
		case "kill-session", "kill-server", "send-keys", "attach-session", "attach":
			t.Errorf("forbidden tmux call %v", c)
		}
	}
}

func indexOf(a []string, s string) int {
	for i, x := range a {
		if x == s {
			return i
		}
	}
	return -1
}

func TestHCStartRecordsRunner(t *testing.T) {
	r := testRoots(t)
	dir := mkRepo(t, r, "shimmer", true)
	_, c := newClient(t)
	st, err := Start(context.Background(), hcRunner{c}, nil, r, nil, opts(dir, "canvas"))
	if err != nil {
		t.Fatal(err)
	}
	if st.Runner != "hc" || st.Terminal == "" {
		t.Errorf("started = %+v", st)
	}
	b, _ := os.ReadFile(filepath.Join(r.StateDir, "loops", "shimmer-canvas", "start.json"))
	if !strings.Contains(string(b), `"runner":"hc"`) {
		t.Errorf("start.json = %s", b)
	}
}

func TestTmuxStartRefusesLive(t *testing.T) {
	r := testRoots(t)
	dir := mkRepo(t, r, "shimmer", true)
	ctx := context.Background()

	// a legacy engine process refuses
	m := &tmuxRec{}
	_, c := newClient(t)
	_, err := Start(ctx, m.runner(), []Runner{hcRunner{c}}, r, []procscan.Proc{frozenProc(dir)}, opts(dir, "canvas"))
	if err == nil || !strings.Contains(err.Error(), "shimmer already has a live loop") {
		t.Errorf("legacy proc: err = %v", err)
	}
	// a live hc label refuses
	f, c2 := newClient(t)
	f.Add(hc.Terminal{Address: "t1", Name: "ty-shimmer-old", Labels: map[string]string{"tyson": "loop", "tyson.repo": "shimmer"}})
	_, err = Start(ctx, m.runner(), []Runner{hcRunner{c2}}, r, nil, opts(dir, "canvas"))
	if err == nil || !strings.Contains(err.Error(), "shimmer already has a live loop") {
		t.Errorf("hc label: err = %v", err)
	}
	// an hc peer error other than ErrUnavailable refuses
	_, err = Start(ctx, m.runner(), []Runner{errRunner{errors.New("boom")}}, r, nil, opts(dir, "canvas"))
	if err == nil || !strings.Contains(err.Error(), "boom") {
		t.Errorf("peer error: err = %v", err)
	}
	// ErrUnavailable from a peer does not
	if _, err = Start(ctx, m.runner(), []Runner{errRunner{ErrUnavailable}}, r, nil, opts(dir, "canvas")); err != nil {
		t.Errorf("unavailable peer: %v", err)
	}
	if n := len(m.newSessions()); n != 1 {
		t.Errorf("new-session calls = %d, want only the last start", n)
	}
}

type errRunner struct{ err error }

func (e errRunner) Name() string                                   { return "err" }
func (e errRunner) Taken(context.Context) (map[string]bool, error) { return nil, e.err }
func (e errRunner) Live(context.Context, string) (string, error)   { return "", e.err }
func (e errRunner) Run(context.Context, Spec) (Started, error)     { return Started{}, e.err }

func TestTmuxNoServer(t *testing.T) {
	r := testRoots(t)
	dir := mkRepo(t, r, "shimmer", true)
	m := &tmuxRec{handle: noServer}
	st, err := Start(context.Background(), m.runner(), nil, r, nil, opts(dir, "canvas"))
	if err != nil {
		t.Fatal(err)
	}
	if st.Name != "ty-shimmer-canvas" || len(m.newSessions()) != 1 {
		t.Errorf("started = %+v, new-session = %d", st, len(m.newSessions()))
	}
	// "error connecting to" is the same
	m2 := &tmuxRec{handle: func(a []string) ([]byte, error) {
		if a[0] == "list-sessions" {
			return []byte("error connecting to /tmp/tmux-1000/default (No such file or directory)"), errors.New("exit status 1")
		}
		return nil, nil
	}}
	if _, err := Start(context.Background(), m2.runner(), nil, r, nil, opts(dir, "canvas")); err != nil {
		t.Errorf("error connecting: %v", err)
	}
	// any other list-sessions failure refuses
	m3 := &tmuxRec{handle: func(a []string) ([]byte, error) {
		if a[0] == "list-sessions" {
			return []byte("protocol version mismatch"), errors.New("exit status 1")
		}
		return nil, nil
	}}
	if _, err := Start(context.Background(), m3.runner(), nil, r, nil, opts(dir, "canvas")); err == nil {
		t.Error("other list-sessions error did not refuse")
	}
	if len(m3.newSessions()) != 0 {
		t.Error("new-session ran after a refusal")
	}
}

func TestHCStartSeesTmuxWrapper(t *testing.T) {
	r := testRoots(t)
	dir := mkRepo(t, r, "shimmer", true)
	f, c := newClient(t)
	st, err := Start(context.Background(), hcRunner{c}, nil, r, []procscan.Proc{engineProc("shimmer-canvas")}, opts(dir, "canvas"))
	if err != nil {
		t.Fatal(err)
	}
	if st.Name != "ty-shimmer-canvas-2" || len(f.Runs()) != 1 || f.Runs()[0].Name != "ty-shimmer-canvas-2" {
		t.Errorf("started = %+v", st)
	}
}

func TestStartIDUniqueAcrossRunners(t *testing.T) {
	r := testRoots(t)
	dir := mkRepo(t, r, "shimmer", true)
	f, c := newClient(t)
	f.Add(hc.Terminal{Address: "t1", Name: "ty-shimmer-canvas"})
	m := &tmuxRec{handle: func(a []string) ([]byte, error) {
		if a[0] == "list-sessions" {
			return []byte("ty-shimmer-canvas-2\nother\n"), nil
		}
		return nil, nil
	}}
	procs := []procscan.Proc{engineProc("shimmer-canvas-3")}
	st, err := Start(context.Background(), m.runner(), []Runner{hcRunner{c}}, r, procs, opts(dir, "canvas"))
	if err != nil {
		t.Fatal(err)
	}
	if st.Name != "ty-shimmer-canvas-4" {
		t.Errorf("name = %q", st.Name)
	}
	// an old start.json never reserves an id
	mkfile(t, filepath.Join(r.StateDir, "loops", "solo-x", "start.json"), "{}")
	dir2 := mkRepo(t, r, "solo", true)
	st, err = Start(context.Background(), m.runner(), nil, r, nil, opts(dir2, "x"))
	if err != nil || st.Name != "ty-solo-x" {
		t.Errorf("started = %+v err = %v", st, err)
	}
}

func TestTmuxOldVersionRefused(t *testing.T) {
	r := testRoots(t)
	dir := mkRepo(t, r, "shimmer", true)
	ver := func(v string) *tmuxRec {
		return &tmuxRec{handle: func(a []string) ([]byte, error) {
			if a[0] == "-V" {
				return []byte(v + "\n"), nil
			}
			return nil, nil
		}}
	}
	for _, v := range []string{"tmux 3.1c", "tmux 2.9", "tmux 3.0"} {
		m := ver(v)
		_, err := Start(context.Background(), m.runner(), nil, r, nil, opts(dir, "canvas"))
		if err == nil || !strings.Contains(err.Error(), "3.2") {
			t.Errorf("%s: err = %v", v, err)
		}
		if len(m.newSessions()) != 0 {
			t.Errorf("%s: new-session ran", v)
		}
	}
	for _, v := range []string{"tmux 3.2", "tmux 3.5a", "tmux next-3.6", "tmux master", "tmux 10.0"} {
		m := ver(v)
		if _, err := Start(context.Background(), m.runner(), nil, r, nil, opts(dir, "canvas")); err != nil {
			t.Errorf("%s: err = %v", v, err)
		}
	}
}

func TestTmuxDuplicateSessionRefused(t *testing.T) {
	r := testRoots(t)
	dir := mkRepo(t, r, "shimmer", true)
	m := &tmuxRec{handle: func(a []string) ([]byte, error) {
		if a[0] == "new-session" {
			return []byte("duplicate session: ty-shimmer-canvas\n"), errors.New("exit status 1")
		}
		return nil, nil
	}}
	_, err := Start(context.Background(), m.runner(), nil, r, nil, opts(dir, "canvas"))
	if err == nil || !strings.Contains(err.Error(), "duplicate session") {
		t.Fatalf("err = %v", err)
	}
	if n := len(m.newSessions()); n != 1 {
		t.Errorf("new-session calls = %d, want 1 (no retry)", n)
	}
	for _, c := range m.calls {
		if c[0] == "attach-session" || c[0] == "attach" || c[0] == "kill-session" {
			t.Errorf("unexpected call %v", c)
		}
	}
}
