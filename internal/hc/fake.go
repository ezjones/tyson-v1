package hc

import (
	"bufio"
	"encoding/json"
	"net"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

// Call is one request the fake received: the method and the names of the
// params it carried.
type Call struct {
	Method string
	Params []string
}

type fakeConn struct {
	nc  net.Conn
	wmu sync.Mutex
}

func (fc *fakeConn) send(v any) {
	b, err := json.Marshal(v)
	if err != nil {
		return
	}
	fc.wmu.Lock()
	defer fc.wmu.Unlock()
	fc.nc.Write(append(b, '\n'))
}

type fakeSub struct {
	fc     *fakeConn
	labels map[string]string
}

// Fake is an in-memory hc core on a unix socket. It answers the 0.1.16 shapes
// of hello, server.status, terminal.list/get/read/run and events.subscribe.
type Fake struct {
	ln   net.Listener
	wg   sync.WaitGroup
	sock string

	mu     sync.Mutex
	terms  []Terminal
	output map[string]string
	runs   []RunParams
	calls  []Call
	conns  map[*fakeConn]bool
	subs   []fakeSub
	seq    int64
	nextT  int
}

// NewFake starts a fake core on a short temp socket and returns it with the
// socket path. It is stopped by t.Cleanup.
func NewFake(t testing.TB) (*Fake, string) {
	t.Helper()
	dir, err := os.MkdirTemp("", "hcf")
	if err != nil {
		t.Fatal(err)
	}
	sock := filepath.Join(dir, "d.sock")
	ln, err := net.Listen("unix", sock)
	if err != nil {
		os.RemoveAll(dir)
		t.Fatal(err)
	}
	f := &Fake{ln: ln, sock: sock, output: map[string]string{}, conns: map[*fakeConn]bool{}, nextT: 100}
	f.wg.Add(1)
	go f.accept()
	t.Cleanup(func() {
		ln.Close()
		f.dropConns()
		f.wg.Wait()
		os.RemoveAll(dir)
	})
	return f, sock
}

func (f *Fake) accept() {
	defer f.wg.Done()
	for {
		nc, err := f.ln.Accept()
		if err != nil {
			return
		}
		fc := &fakeConn{nc: nc}
		f.mu.Lock()
		f.conns[fc] = true
		f.mu.Unlock()
		f.wg.Add(1)
		go f.serve(fc)
	}
}

func (f *Fake) dropConns() {
	f.mu.Lock()
	for fc := range f.conns {
		fc.nc.Close()
	}
	f.mu.Unlock()
}

func (f *Fake) serve(fc *fakeConn) {
	defer f.wg.Done()
	defer func() {
		fc.nc.Close()
		f.mu.Lock()
		delete(f.conns, fc)
		subs := f.subs[:0]
		for _, s := range f.subs {
			if s.fc != fc {
				subs = append(subs, s)
			}
		}
		f.subs = subs
		f.mu.Unlock()
	}()
	r := bufio.NewReader(fc.nc)
	for {
		line, err := r.ReadBytes('\n')
		if len(line) > 0 {
			var m rpcMsg
			if json.Unmarshal(line, &m) == nil && m.Method != "" {
				f.handle(fc, &m)
			}
		}
		if err != nil {
			return
		}
	}
}

func rpcErr(kind string) map[string]any {
	return map[string]any{"code": -32000, "message": kind, "data": map[string]any{"kind": kind}}
}

func matches(t Terminal, labels map[string]string) bool {
	for k, v := range labels {
		if t.Labels[k] != v {
			return false
		}
	}
	return true
}

func (f *Fake) handle(fc *fakeConn, m *rpcMsg) {
	var raw map[string]json.RawMessage
	json.Unmarshal(m.Params, &raw)

	f.mu.Lock()
	defer f.mu.Unlock()
	call := Call{Method: m.Method}
	for k := range raw {
		call.Params = append(call.Params, k)
	}
	f.calls = append(f.calls, call)

	reply := func(result any) {
		fc.send(map[string]any{"jsonrpc": "2.0", "id": m.ID, "result": result})
	}
	fail := func(kind string) {
		fc.send(map[string]any{"jsonrpc": "2.0", "id": m.ID, "error": rpcErr(kind)})
	}
	core := map[string]any{"id": "fake", "name": "fake"}

	switch m.Method {
	case "hello":
		reply(map[string]any{"generation": 1, "version": "0.1.16", "core": core, "framed": false,
			"methods": []string{}, "features": []string{}})
	case "server.status":
		reply(map[string]any{"version": "0.1.16", "core": core, "live": 0, "finished": 0, "pid": 1, "uptime_ms": 0})
	case "terminal.list":
		var all bool
		var labels map[string]string
		json.Unmarshal(raw["all"], &all)
		json.Unmarshal(raw["labels"], &labels)
		out := []Terminal{}
		hidden := 0
		for _, t := range f.terms {
			if !matches(t, labels) {
				continue
			}
			if t.State == "finished" && !all {
				hidden++
				continue
			}
			out = append(out, t)
		}
		reply(map[string]any{"terminals": out, "hidden_finished": hidden, "machines": []any{}})
	case "terminal.get":
		var addr string
		json.Unmarshal(raw["terminal"], &addr)
		if i := f.find(addr); i >= 0 {
			reply(f.terms[i])
		} else {
			fail("not_found")
		}
	case "terminal.read":
		var addr string
		json.Unmarshal(raw["terminal"], &addr)
		if f.find(addr) < 0 {
			fail("not_found")
			return
		}
		reply(map[string]any{"text": f.output[addr], "how": "screen", "complete": true})
	case "terminal.run":
		var p RunParams
		json.Unmarshal(m.Params, &p)
		f.runs = append(f.runs, p)
		f.nextT++
		t := Terminal{Address: "t" + itoa(f.nextT), Name: p.Name, Argv: p.Argv, Cwd: p.Cwd,
			Labels: p.Labels, State: "live", CreatedMs: time.Now().UnixMilli()}
		if t.Labels == nil {
			t.Labels = map[string]string{}
		}
		f.terms = append(f.terms, t)
		reply(t)
		f.emit(t, "created", t)
	case "events.subscribe":
		var labels map[string]string
		json.Unmarshal(raw["labels"], &labels)
		reply(map[string]any{"seq": f.seq, "terminals": f.snapshot(labels)})
		f.subs = append(f.subs, fakeSub{fc: fc, labels: labels})
	default:
		fail("method_not_found")
	}
}

func itoa(n int) string {
	b, _ := json.Marshal(n)
	return string(b)
}

func (f *Fake) find(addr string) int {
	for i, t := range f.terms {
		if t.Address == addr || (t.Name != "" && t.Name == addr) {
			return i
		}
	}
	return -1
}

func (f *Fake) snapshot(labels map[string]string) []Terminal {
	out := []Terminal{}
	for _, t := range f.terms {
		if t.State == "live" && matches(t, labels) {
			out = append(out, t)
		}
	}
	return out
}

// emit sends an event to every matching subscriber. Callers hold f.mu.
func (f *Fake) emit(t Terminal, typ string, data any) {
	f.seq++
	note := map[string]any{"jsonrpc": "2.0", "method": "event",
		"params": map[string]any{"seq": f.seq, "type": typ, "terminal": t.Address, "data": data}}
	for _, s := range f.subs {
		if matches(t, s.labels) {
			s.fc.send(note)
		}
	}
}

// Add puts a terminal in the table and emits created.
func (f *Fake) Add(t Terminal) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if t.Labels == nil {
		t.Labels = map[string]string{}
	}
	if t.State == "" {
		t.State = "live"
	}
	f.terms = append(f.terms, t)
	f.emit(t, "created", t)
}

// SetOutput sets what terminal.read returns for a terminal.
func (f *Fake) SetOutput(addr, text string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.output[addr] = text
}

// SetStatus sets the terminal's OSC 7501 root record and emits status.
func (f *Fake) SetStatus(addr, state, msg string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	i := f.find(addr)
	if i < 0 {
		return
	}
	f.terms[i].Status = &Status{State: state, Msg: msg}
	f.emit(f.terms[i], "status", map[string]any{"status": f.terms[i].Status})
}

// Finish marks the terminal finished and emits finished.
func (f *Fake) Finish(addr, reason string, code int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	i := f.find(addr)
	if i < 0 {
		return
	}
	now := time.Now().UnixMilli()
	t := &f.terms[i]
	t.State, t.Reason, t.ExitCode, t.FinishedMs, t.Status = "finished", reason, &code, &now, nil
	f.emit(*t, "finished", map[string]any{"reason": reason, "exit_code": code, "signal": nil, "finished_ms": now})
}

// Heartbeat sends a heartbeat to every subscriber.
func (f *Fake) Heartbeat() {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, s := range f.subs {
		s.fc.send(map[string]any{"jsonrpc": "2.0", "method": "heartbeat", "params": map[string]any{"seq": f.seq}})
	}
}

// Missed tells every subscriber it fell behind, with a fresh snapshot.
func (f *Fake) Missed() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.seq++
	for _, s := range f.subs {
		s.fc.send(map[string]any{"jsonrpc": "2.0", "method": "missed",
			"params": map[string]any{"seq": f.seq, "terminals": f.snapshot(s.labels)}})
	}
}

// Runs returns the terminal.run parameters received so far.
func (f *Fake) Runs() []RunParams {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]RunParams(nil), f.runs...)
}

// Calls returns every request received so far.
func (f *Fake) Calls() []Call {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]Call(nil), f.calls...)
}

// Restart drops every connection and resets seq, as a new core process would.
// Terminals stay.
func (f *Fake) Restart() {
	f.mu.Lock()
	f.seq = 0
	f.subs = nil
	for fc := range f.conns {
		fc.nc.Close()
	}
	f.mu.Unlock()
}
