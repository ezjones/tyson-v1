// Package cli is the command-line view of the tyson hub over its unix
// socket. It only issues GET requests, except the runner switch's POST.
package cli

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"strings"
	"syscall"
	"time"
	"unicode"

	"github.com/ezjones/tyson-loop/internal/model"
)

// DefaultHost is the Host header sent over the socket; the hub answers to it
// on its default port.
const DefaultHost = "127.0.0.1:7433"

// Client talks to the hub over its unix socket.
type Client struct {
	Sock string
	// Host overrides the Host header (default DefaultHost).
	Host string
	// Now overrides the clock (tests).
	Now func() time.Time
}

func (c Client) now() time.Time {
	if c.Now != nil {
		return c.Now()
	}
	return time.Now()
}

// downError says the hub socket is missing or refused the connection.
type downError struct{ sock string }

func (e downError) Error() string { return fmt.Sprintf("hub not running (no %s)", e.sock) }

func (c Client) errDown() error { return downError{c.Sock} }

// get opens path on the hub. The caller closes the body.
func (c Client) get(ctx context.Context, path string) (*http.Response, error) {
	resp, err := c.do(ctx, http.MethodGet, path)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		resp.Body.Close()
		return nil, fmt.Errorf("hub: %s %s", path, resp.Status)
	}
	return resp, nil
}

// do sends the request over the socket and returns the response whatever its status.
func (c Client) do(ctx context.Context, method, path string) (*http.Response, error) {
	if _, err := os.Stat(c.Sock); err != nil {
		return nil, c.errDown()
	}
	tr := &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		var d net.Dialer
		return d.DialContext(ctx, "unix", c.Sock)
	}}
	req, err := http.NewRequestWithContext(ctx, method, "http://hub"+path, nil)
	if err != nil {
		return nil, err
	}
	req.Host = c.Host
	if req.Host == "" {
		req.Host = DefaultHost
	}
	resp, err := (&http.Client{Transport: tr}).Do(req)
	if err != nil {
		if errors.Is(err, syscall.ECONNREFUSED) || errors.Is(err, syscall.ENOENT) {
			return nil, c.errDown()
		}
		return nil, err
	}
	return resp, nil
}

// GetJSON decodes path into v.
func (c Client) GetJSON(ctx context.Context, path string, v any) error {
	resp, err := c.get(ctx, path)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	return json.NewDecoder(resp.Body).Decode(v)
}

// Events opens the SSE stream at path and calls fn for each event until the
// stream ends or ctx is done.
func (c Client) Events(ctx context.Context, path string, fn func(event string, data []byte)) error {
	resp, err := c.get(ctx, path)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	return events(resp.Body, fn)
}

// events calls fn for each SSE event until the stream ends or ctx is done.
func events(r io.Reader, fn func(event string, data []byte)) error {
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 64*1024), 4<<20)
	var ev string
	var data []byte
	for sc.Scan() {
		line := sc.Text()
		switch {
		case line == "":
			if data != nil {
				fn(ev, data)
			}
			ev, data = "", nil
		case strings.HasPrefix(line, ":"):
		case strings.HasPrefix(line, "event:"):
			ev = strings.TrimSpace(line[len("event:"):])
		case strings.HasPrefix(line, "data:"):
			data = append(data, strings.TrimPrefix(line[len("data:"):], " ")...)
		}
	}
	return sc.Err()
}

var icons = map[string]string{
	"running": "▶", "needs-you": "!", "waiting": "…", "done": "✓", "stopped": "■", "crashed": "✗",
}

// Icon is the state glyph.
func Icon(state string) string {
	if i, ok := icons[state]; ok {
		return i
	}
	return "?"
}

// Since formats the time since unix-ms t as a short duration.
func Since(now time.Time, t int64) string {
	if t == 0 {
		return "-"
	}
	d := now.Sub(time.UnixMilli(t))
	switch {
	case d < time.Minute:
		return "0m"
	case d < time.Hour:
		return fmt.Sprintf("%dm", int(d.Minutes()))
	case d < 48*time.Hour:
		return fmt.Sprintf("%dh", int(d.Hours()))
	}
	return fmt.Sprintf("%dd", int(d.Hours()/24))
}

func dash(s string) string {
	if s == "" {
		return "-"
	}
	return s
}

// Status prints one row per loop, or /api/loops as is with asJSON.
func (c Client) Status(ctx context.Context, w io.Writer, asJSON bool) error {
	if asJSON {
		resp, err := c.get(ctx, "/api/loops")
		if err != nil {
			return err
		}
		defer resp.Body.Close()
		_, err = io.Copy(w, resp.Body)
		return err
	}
	var loops []model.Loop
	if err := c.GetJSON(ctx, "/api/loops", &loops); err != nil {
		return err
	}
	now := c.now()
	for _, l := range loops {
		who, doing := "-", l.Phase
		if l.Stage != nil {
			who, doing = dash(l.Stage.Who), l.Stage.Doing
		}
		if l.State == "needs-you" && l.Ask != "" {
			doing = l.Ask
		}
		prog := ""
		if l.Progress != nil {
			prog = fmt.Sprintf(" %d/%d", l.Progress.Done, l.Progress.Total)
		}
		fmt.Fprintf(w, "%s %s · %s%s  %s  %s  step %d · %s  %s  %s\n",
			Icon(l.State), Clean(l.Repo), Clean(ShortScope(l.Scope)), prog, Clean(who), Clean(dash(l.Item)), l.Step, Clean(dash(doing)), Since(now, l.Since), Clean(shortID(l)))
	}
	return nil
}

// Clean maps control characters (C0 except tab, DEL, C1, so ESC too) in
// hub-supplied text to '?', so a transcript line cannot drive the terminal.
func Clean(s string) string {
	return strings.Map(func(r rune) rune {
		if r != '\t' && unicode.IsControl(r) {
			return '?'
		}
		return r
	}, s)
}

// shortID is the hub id <repo>/<scope>[@run] with the scope shortened. An id
// of another shape is left as the hub sent it.
func shortID(l model.Loop) string {
	pre := l.Repo + "/"
	if l.Scope == "" || !strings.HasPrefix(l.ID, pre+l.Scope) {
		return l.ID
	}
	return pre + ShortScope(l.Scope) + l.ID[len(pre+l.Scope):]
}
