package hc

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"
	"time"
)

func ctxT(t *testing.T) context.Context {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	t.Cleanup(cancel)
	return ctx
}

func nextEvent(t *testing.T, s *Stream) Event {
	t.Helper()
	select {
	case ev, ok := <-s.Events:
		if !ok {
			t.Fatal("events channel closed")
		}
		return ev
	case <-time.After(5 * time.Second):
		t.Fatal("no event within 5s")
	}
	return Event{}
}

func TestSchemaHasEveryCall(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("testdata", "schema.json"))
	if err != nil {
		t.Fatal(err)
	}
	var schema struct {
		Methods []struct {
			Name   string `json:"name"`
			Params []struct {
				Name string `json:"name"`
			} `json:"params"`
		} `json:"methods"`
	}
	if err := json.Unmarshal(raw, &schema); err != nil {
		t.Fatal(err)
	}
	params := map[string]map[string]bool{}
	for _, m := range schema.Methods {
		params[m.Name] = map[string]bool{}
		for _, p := range m.Params {
			params[m.Name][p.Name] = true
		}
	}

	f, sock := NewFake(t)
	f.Add(Terminal{Address: "t1", State: "live", Labels: map[string]string{"tyson": "loop"}})
	ctx := ctxT(t)
	c, err := Dial(ctx, sock)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if _, err := c.Version(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := c.List(ctx, true, map[string]string{"tyson": "loop"}); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Get(ctx, "t1"); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Read(ctx, "t1", 20); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Run(ctx, RunParams{Argv: []string{"x"}, Cwd: "/w", Name: "n",
		Env: map[string]string{"A": "b"}, Labels: map[string]string{"tyson": "loop"}, NoParent: true, NoNotify: true}); err != nil {
		t.Fatal(err)
	}
	s, err := Subscribe(ctx, sock, map[string]string{"tyson": "loop"})
	if err != nil {
		t.Fatal(err)
	}
	s.Close()

	seen := map[string]bool{}
	for _, call := range f.Calls() {
		seen[call.Method] = true
		known, ok := params[call.Method]
		if !ok {
			t.Errorf("client calls %q, not in schema", call.Method)
			continue
		}
		for _, p := range call.Params {
			if !known[p] {
				t.Errorf("%s: param %q not in schema", call.Method, p)
			}
		}
	}
	for _, m := range []string{"terminal.list", "terminal.get", "terminal.read", "terminal.run", "events.subscribe"} {
		if !seen[m] {
			t.Errorf("client never called %s", m)
		}
	}
	if !seen["hello"] && !seen["server.status"] {
		t.Error("Version called neither hello nor server.status")
	}
}

func TestListByLabel(t *testing.T) {
	f, sock := NewFake(t)
	f.Add(Terminal{Address: "t1", State: "live", Labels: map[string]string{"tyson": "loop", "tyson.repo": "a"}})
	f.Add(Terminal{Address: "t2", State: "live", Labels: map[string]string{"other": "x"}})
	f.Add(Terminal{Address: "t3", State: "finished", Labels: map[string]string{"tyson": "loop"}})
	ctx := ctxT(t)
	c, err := Dial(ctx, sock)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()

	addrs := func(ts []Terminal) []string {
		var out []string
		for _, x := range ts {
			out = append(out, x.Address)
		}
		sort.Strings(out)
		return out
	}
	got, err := c.List(ctx, false, map[string]string{"tyson": "loop"})
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(addrs(got), []string{"t1"}) {
		t.Errorf("live by label = %v", addrs(got))
	}
	got, err = c.List(ctx, true, map[string]string{"tyson": "loop"})
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(addrs(got), []string{"t1", "t3"}) {
		t.Errorf("all by label = %v", addrs(got))
	}
	got, err = c.List(ctx, true, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 3 {
		t.Errorf("all unfiltered = %v", addrs(got))
	}
	tm, err := c.Get(ctx, "t1")
	if err != nil || tm.Labels["tyson.repo"] != "a" {
		t.Errorf("Get = %+v, %v", tm, err)
	}
	if _, err := c.Get(ctx, "t99"); err == nil {
		t.Error("Get of unknown terminal succeeded")
	}
}

func TestRunSendsEnvAndLabels(t *testing.T) {
	f, sock := NewFake(t)
	ctx := ctxT(t)
	c, err := Dial(ctx, sock)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	rp := RunParams{
		Argv: []string{"tyson", "engine"}, Cwd: "/tmp/repo", Name: "tyson-a",
		Env:      map[string]string{"PATH": "/bin", "WSL_INTEROP": "/run/x"},
		Labels:   map[string]string{"tyson": "loop", "tyson.repo": "a"},
		NoParent: true, NoNotify: true,
	}
	tm, err := c.Run(ctx, rp)
	if err != nil {
		t.Fatal(err)
	}
	if tm.Address == "" || tm.Name != "tyson-a" || tm.Labels["tyson"] != "loop" || tm.State != "live" {
		t.Errorf("Run result = %+v", tm)
	}
	runs := f.Runs()
	if len(runs) != 1 || !reflect.DeepEqual(runs[0], rp) {
		t.Errorf("fake saw %+v, want %+v", runs, rp)
	}
	live, err := c.List(ctx, false, map[string]string{"tyson": "loop"})
	if err != nil || len(live) != 1 || live[0].Address != tm.Address {
		t.Errorf("List after Run = %+v, %v", live, err)
	}
}

func TestVersionAndRead(t *testing.T) {
	f, sock := NewFake(t)
	f.Add(Terminal{Address: "t1", State: "live"})
	f.SetOutput("t1", "hello\nworld\n")
	ctx := ctxT(t)
	c, err := Dial(ctx, sock)
	if err != nil {
		t.Fatal(err)
	}
	v, err := c.Version(ctx)
	if err != nil || v != "0.1.16" {
		t.Errorf("Version = %q, %v", v, err)
	}
	txt, err := c.Read(ctx, "t1", 5)
	if err != nil || txt != "hello\nworld\n" {
		t.Errorf("Read = %q, %v", txt, err)
	}
	c.Close()
	c.Close() // idempotent
	if _, err := c.Version(ctx); err == nil {
		t.Error("call after Close succeeded")
	}
}

func TestSubscribeSnapshotThenEvents(t *testing.T) {
	f, sock := NewFake(t)
	f.Add(Terminal{Address: "t1", State: "live", Labels: map[string]string{"tyson": "loop"}})
	f.Add(Terminal{Address: "t2", State: "live", Labels: map[string]string{"other": "x"}})
	ctx := ctxT(t)
	s, err := Subscribe(ctx, sock, map[string]string{"tyson": "loop"})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if len(s.Snapshot) != 1 || s.Snapshot[0].Address != "t1" {
		t.Fatalf("snapshot = %+v", s.Snapshot)
	}
	snapSeq := s.Seq

	f.Add(Terminal{Address: "t3", State: "live", Labels: map[string]string{"tyson": "loop"}})
	f.Add(Terminal{Address: "t4", State: "live", Labels: map[string]string{"other": "y"}}) // filtered out
	f.SetStatus("t3", "working", "step 1")
	f.Finish("t3", "exited", 0)

	ev := nextEvent(t, s)
	if ev.Type != "created" || ev.Terminal != "t3" || ev.Seq <= snapSeq {
		t.Errorf("event 1 = %+v", ev)
	}
	var created Terminal
	if err := json.Unmarshal(ev.Data, &created); err != nil || created.Address != "t3" {
		t.Errorf("created data = %s, %v", ev.Data, err)
	}
	ev2 := nextEvent(t, s)
	if ev2.Type != "status" || ev2.Terminal != "t3" || ev2.Seq <= ev.Seq {
		t.Errorf("event 2 = %+v", ev2)
	}
	var st struct {
		Status *Status `json:"status"`
	}
	if err := json.Unmarshal(ev2.Data, &st); err != nil || st.Status == nil || st.Status.State != "working" || st.Status.Msg != "step 1" {
		t.Errorf("status data = %s, %v", ev2.Data, err)
	}
	ev3 := nextEvent(t, s)
	if ev3.Type != "finished" || ev3.Terminal != "t3" {
		t.Errorf("event 3 = %+v", ev3)
	}
	var fin struct {
		Reason   string `json:"reason"`
		ExitCode *int   `json:"exit_code"`
	}
	if err := json.Unmarshal(ev3.Data, &fin); err != nil || fin.Reason != "exited" || fin.ExitCode == nil || *fin.ExitCode != 0 {
		t.Errorf("finished data = %s, %v", ev3.Data, err)
	}
}

func TestSubscribeHeartbeatSwallowedMissedSurfaces(t *testing.T) {
	f, sock := NewFake(t)
	f.Add(Terminal{Address: "t1", State: "live", Labels: map[string]string{"tyson": "loop"}})
	ctx := ctxT(t)
	s, err := Subscribe(ctx, sock, map[string]string{"tyson": "loop"})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	f.Heartbeat()
	f.Add(Terminal{Address: "t2", State: "live", Labels: map[string]string{"tyson": "loop"}})
	f.Missed()
	ev := nextEvent(t, s)
	if ev.Type != "created" {
		t.Fatalf("heartbeat leaked or order wrong: %+v", ev)
	}
	ev = nextEvent(t, s)
	if ev.Type != "missed" {
		t.Fatalf("want missed, got %+v", ev)
	}
	var snap []Terminal
	if err := json.Unmarshal(ev.Data, &snap); err != nil || len(snap) != 2 {
		t.Errorf("missed snapshot = %s, %v", ev.Data, err)
	}
}

func TestSubscribeEndsOnRestart(t *testing.T) {
	f, sock := NewFake(t)
	ctx := ctxT(t)
	s, err := Subscribe(ctx, sock, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	f.Add(Terminal{Address: "t1", State: "live"})
	f.Add(Terminal{Address: "t2", State: "live"})
	f.Restart()
	deadline := time.After(5 * time.Second)
	for {
		select {
		case _, ok := <-s.Events:
			if !ok {
				// Seq restarted: a new subscription starts low again.
				s2, err := Subscribe(ctx, sock, nil)
				if err != nil {
					t.Fatal(err)
				}
				defer s2.Close()
				if s2.Seq >= s.Seq+2 && s.Seq != 0 {
					t.Errorf("seq not reset: %d after %d", s2.Seq, s.Seq)
				}
				return
			}
		case <-deadline:
			t.Fatal("events channel did not close after Restart")
		}
	}
}

func TestSubscribeContextCancelCloses(t *testing.T) {
	_, sock := NewFake(t)
	ctx, cancel := context.WithCancel(context.Background())
	s, err := Subscribe(ctx, sock, nil)
	if err != nil {
		t.Fatal(err)
	}
	cancel()
	select {
	case _, ok := <-s.Events:
		if ok {
			t.Fatal("unexpected event")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("channel not closed after cancel")
	}
}

func TestDialMissingSocket(t *testing.T) {
	sock := filepath.Join(t.TempDir(), "nope.sock")
	_, err := Dial(context.Background(), sock)
	if err == nil {
		t.Fatal("Dial of a missing socket succeeded")
	}
	if want := "hc not running (no " + sock + ")"; err.Error() != want {
		t.Errorf("error = %q, want %q", err, want)
	}
	if _, err := Subscribe(context.Background(), sock, nil); err == nil || !strings.HasPrefix(err.Error(), "hc not running") {
		t.Errorf("Subscribe error = %v", err)
	}
}

func TestDefaultSocket(t *testing.T) {
	if got := DefaultSocket("/run/user/1000"); got != "/run/user/1000/herdr-core/default.sock" {
		t.Errorf("DefaultSocket = %q", got)
	}
}
