// Package hc is a small JSON-RPC 2.0 client for herdr-core (hc): one JSON
// object per line over a unix socket. It speaks only the 0.1.16 calls the
// hub needs: hello, terminal.list/get/read/run and events.subscribe.
package hc

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net"
	"path/filepath"
	"sync"
	"syscall"
)

// Status is an OSC 7501 record.
type Status struct {
	State    string `json:"state"`
	App      string `json:"app,omitempty"`
	Kind     string `json:"kind,omitempty"`
	Msg      string `json:"msg,omitempty"`
	Title    string `json:"title,omitempty"`
	Progress *int   `json:"progress,omitempty"`
}

// Terminal is an hc terminal, with the schema's JSON names.
type Terminal struct {
	Address    string            `json:"address"`
	Name       string            `json:"name,omitempty"`
	Argv       []string          `json:"argv"`
	Cwd        string            `json:"cwd"`
	Labels     map[string]string `json:"labels"`
	State      string            `json:"state"` // "live" or "finished"
	Status     *Status           `json:"status"`
	Reason     string            `json:"reason,omitempty"`
	ExitCode   *int              `json:"exit_code"`
	Signal     *int              `json:"signal"`
	Pid        int               `json:"pid,omitempty"`
	CreatedMs  int64             `json:"created_ms"`
	FinishedMs *int64            `json:"finished_ms"`
	Parent     string            `json:"parent,omitempty"`
}

// RunParams are the terminal.run parameters tyson sends.
type RunParams struct {
	Argv     []string          `json:"argv,omitempty"`
	Cwd      string            `json:"cwd,omitempty"`
	Name     string            `json:"name,omitempty"`
	Env      map[string]string `json:"env,omitempty"`
	Labels   map[string]string `json:"labels,omitempty"`
	NoParent bool              `json:"no_parent,omitempty"`
	NoNotify bool              `json:"no_notify,omitempty"`
}

// Event is one notification from events.subscribe. For Type "missed" the
// stream fell behind and Data is a fresh snapshot: a JSON array of Terminal.
type Event struct {
	Type     string
	Seq      int64
	Terminal string
	Data     json.RawMessage
}

// RPCError is an error object returned by hc.
type RPCError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
	Data    struct {
		Kind string `json:"kind"`
		Hint string `json:"hint"`
	} `json:"data"`
}

func (e *RPCError) Error() string {
	s := "hc: " + e.Message
	if e.Data.Kind != "" && e.Data.Kind != e.Message {
		s += " (" + e.Data.Kind + ")"
	}
	if e.Data.Hint != "" {
		s += ": " + e.Data.Hint
	}
	return s
}

// ErrClosed is returned by calls on a closed or dropped connection.
var ErrClosed = errors.New("hc: connection closed")

// DefaultSocket is where hc listens: HC_SOCKET and HC_SESSION are ignored, the
// caller passes the runtime dir.
func DefaultSocket(runtimeDir string) string {
	return filepath.Join(runtimeDir, "herdr-core", "default.sock")
}

type rpcMsg struct {
	ID     json.RawMessage `json:"id,omitempty"`
	Method string          `json:"method,omitempty"`
	Params json.RawMessage `json:"params,omitempty"`
	Result json.RawMessage `json:"result,omitempty"`
	Error  *RPCError       `json:"error,omitempty"`
}

// conn is one socket plus the reader goroutine that routes responses by id and
// hands notifications to onNote (called on the reader goroutine).
type conn struct {
	nc     net.Conn
	onNote func(*conn, *rpcMsg)
	onEnd  func()

	wmu sync.Mutex

	mu      sync.Mutex
	nextID  int64
	pending map[int64]chan *rpcMsg

	closing   chan struct{} // closed by close(): unblocks onNote
	done      chan struct{} // closed when the reader goroutine has exited
	closeOnce sync.Once
}

func dial(ctx context.Context, sock string, onNote func(*conn, *rpcMsg), onEnd func()) (*conn, error) {
	var d net.Dialer
	nc, err := d.DialContext(ctx, "unix", sock)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) || errors.Is(err, syscall.ECONNREFUSED) {
			return nil, fmt.Errorf("hc not running (no %s)", sock)
		}
		return nil, fmt.Errorf("hc: %w", err)
	}
	c := &conn{nc: nc, onNote: onNote, onEnd: onEnd, pending: map[int64]chan *rpcMsg{},
		closing: make(chan struct{}), done: make(chan struct{})}
	go c.readLoop()
	return c, nil
}

func (c *conn) readLoop() {
	defer func() {
		c.nc.Close()
		if c.onEnd != nil {
			c.onEnd()
		}
		close(c.done)
	}()
	r := bufio.NewReaderSize(c.nc, 1<<16)
	for {
		line, err := r.ReadBytes('\n')
		if len(line) > 0 {
			var m rpcMsg
			if json.Unmarshal(line, &m) == nil {
				if m.Method == "" && len(m.ID) > 0 && string(m.ID) != "null" {
					var id int64
					if json.Unmarshal(m.ID, &id) == nil {
						c.mu.Lock()
						ch := c.pending[id]
						delete(c.pending, id)
						c.mu.Unlock()
						if ch != nil {
							ch <- &m // buffered 1
						}
					}
				} else if m.Method != "" && c.onNote != nil {
					c.onNote(c, &m)
				}
			}
		}
		if err != nil {
			return
		}
	}
}

// close stops the reader goroutine and waits for it. Safe to call twice.
func (c *conn) close() {
	c.closeOnce.Do(func() {
		close(c.closing)
		c.nc.Close()
	})
	<-c.done
}

func (c *conn) call(ctx context.Context, method string, params any, out any) error {
	ch := make(chan *rpcMsg, 1)
	c.mu.Lock()
	select {
	case <-c.done:
		c.mu.Unlock()
		return ErrClosed
	default:
	}
	c.nextID++
	id := c.nextID
	c.pending[id] = ch
	c.mu.Unlock()
	forget := func() {
		c.mu.Lock()
		delete(c.pending, id)
		c.mu.Unlock()
	}

	req := map[string]any{"jsonrpc": "2.0", "id": id, "method": method}
	if params != nil {
		req["params"] = params
	}
	b, err := json.Marshal(req)
	if err != nil {
		forget()
		return err
	}
	c.wmu.Lock()
	_, err = c.nc.Write(append(b, '\n'))
	c.wmu.Unlock()
	if err != nil {
		forget()
		return ErrClosed
	}
	select {
	case m := <-ch:
		if m.Error != nil {
			return m.Error
		}
		if out != nil {
			if err := json.Unmarshal(m.Result, out); err != nil {
				return fmt.Errorf("hc: %s result: %w", method, err)
			}
		}
		return nil
	case <-c.done:
		return ErrClosed
	case <-ctx.Done():
		forget()
		return ctx.Err()
	}
}

// Client is a request/response connection to hc.
type Client struct{ c *conn }

// Dial connects to the hc socket.
func Dial(ctx context.Context, sock string) (*Client, error) {
	c, err := dial(ctx, sock, nil, nil)
	if err != nil {
		return nil, err
	}
	return &Client{c: c}, nil
}

// Close ends the connection and its reader goroutine.
func (c *Client) Close() { c.c.close() }

// Version returns the core version, from hello (or server.status).
func (c *Client) Version(ctx context.Context) (string, error) {
	var hello struct {
		Version string `json:"version"`
	}
	err := c.c.call(ctx, "hello", map[string]any{}, &hello)
	if err == nil && hello.Version != "" {
		return hello.Version, nil
	}
	if err != nil && !isRPC(err) {
		return "", err
	}
	var st struct {
		Version string `json:"version"`
	}
	if err := c.c.call(ctx, "server.status", nil, &st); err != nil {
		return "", err
	}
	return st.Version, nil
}

func isRPC(err error) bool {
	var re *RPCError
	return errors.As(err, &re)
}

// List returns terminals; labels are matched by exact key=value (AND). Only
// live terminals unless all.
func (c *Client) List(ctx context.Context, all bool, labels map[string]string) ([]Terminal, error) {
	p := map[string]any{}
	if all {
		p["all"] = true
	}
	if len(labels) > 0 {
		p["labels"] = labels
	}
	var res struct {
		Terminals []Terminal `json:"terminals"`
	}
	if err := c.c.call(ctx, "terminal.list", p, &res); err != nil {
		return nil, err
	}
	return res.Terminals, nil
}

// Get returns one terminal (an address like t7, or a name), live or finished.
func (c *Client) Get(ctx context.Context, t string) (Terminal, error) {
	var tm Terminal
	err := c.c.call(ctx, "terminal.get", map[string]any{"terminal": t}, &tm)
	return tm, err
}

// Read returns the screen plus lines of history as plain text.
func (c *Client) Read(ctx context.Context, t string, lines int) (string, error) {
	var res struct {
		Text string `json:"text"`
	}
	err := c.c.call(ctx, "terminal.read", map[string]any{"terminal": t, "lines": lines}, &res)
	return res.Text, err
}

// Run starts a terminal.
func (c *Client) Run(ctx context.Context, p RunParams) (Terminal, error) {
	var tm Terminal
	err := c.c.call(ctx, "terminal.run", p, &tm)
	return tm, err
}

// Stream is an events.subscribe connection. Events closes when the connection
// ends (core restart, Close, or ctx cancel).
type Stream struct {
	Snapshot []Terminal
	Seq      int64
	Events   <-chan Event

	c *conn
}

// Close ends the subscription and its goroutines.
func (s *Stream) Close() { s.c.close() }

// Subscribe opens its own connection, subscribes to terminals carrying labels
// (all when empty), and returns the snapshot plus the event channel.
func Subscribe(ctx context.Context, sock string, labels map[string]string) (*Stream, error) {
	events := make(chan Event, 64)
	var floor int64 // events at or below a missed snapshot's seq are stale; reader goroutine only
	onNote := func(c *conn, m *rpcMsg) {
		ev, ok := decodeNote(m)
		if !ok {
			return
		}
		if ev.Type == "missed" {
			if ev.Seq > floor {
				floor = ev.Seq
			}
		} else if ev.Seq <= floor {
			return
		}
		select {
		case events <- ev:
		case <-c.closing:
		}
	}
	c, err := dial(ctx, sock, onNote, func() { close(events) })
	if err != nil {
		return nil, err
	}
	p := map[string]any{}
	if len(labels) > 0 {
		p["labels"] = labels
	}
	var res struct {
		Seq       int64      `json:"seq"`
		Terminals []Terminal `json:"terminals"`
	}
	if err := c.call(ctx, "events.subscribe", p, &res); err != nil {
		c.close()
		return nil, err
	}
	s := &Stream{Snapshot: res.Terminals, Seq: res.Seq, Events: events, c: c}
	go func() {
		select {
		case <-ctx.Done():
			c.close()
		case <-c.done:
		}
	}()
	return s, nil
}

// decodeNote turns a notification into an Event; heartbeats are dropped.
func decodeNote(m *rpcMsg) (Event, bool) {
	switch m.Method {
	case "heartbeat":
		return Event{}, false
	case "missed":
		var p struct {
			Seq       int64           `json:"seq"`
			Terminals json.RawMessage `json:"terminals"`
		}
		if json.Unmarshal(m.Params, &p) != nil {
			return Event{}, false
		}
		return Event{Type: "missed", Seq: p.Seq, Data: p.Terminals}, true
	case "event":
		var p struct {
			Seq      int64           `json:"seq"`
			Type     string          `json:"type"`
			Terminal string          `json:"terminal"`
			Data     json.RawMessage `json:"data"`
		}
		if json.Unmarshal(m.Params, &p) != nil || p.Type == "heartbeat" {
			return Event{}, false
		}
		if p.Type == "missed" {
			var d struct {
				Terminals json.RawMessage `json:"terminals"`
			}
			if json.Unmarshal(p.Data, &d) == nil && d.Terminals != nil {
				p.Data = d.Terminals
			}
		}
		return Event{Type: p.Type, Seq: p.Seq, Terminal: p.Terminal, Data: p.Data}, true
	}
	return Event{}, false
}
