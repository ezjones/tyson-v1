package top

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/ezjones/tyson-loop/internal/cli"
	"github.com/ezjones/tyson-loop/internal/model"
)

func step(t *testing.T, m Model, msg tea.Msg) (Model, tea.Cmd) {
	t.Helper()
	nm, cmd := m.Update(msg)
	return nm.(Model), cmd
}

func ids(m Model) string {
	var s []string
	for _, l := range m.loops {
		s = append(s, l.ID)
	}
	return strings.Join(s, ",")
}

func lp(id, state string) model.Loop {
	return model.Loop{ID: id, Repo: "r-" + id, Scope: "s", State: state, Item: "#1"}
}

func newModel(t *testing.T) Model {
	t.Helper()
	m := New(cli.Client{Sock: "/nonexistent"}, Options{})
	m, _ = step(t, m, tea.WindowSizeMsg{Width: 100, Height: 20})
	return m
}

func TestUpsertRemove(t *testing.T) {
	m := newModel(t)
	m, _ = step(t, m, loopsMsg{lp("a", "running"), lp("b", "running")})
	if ids(m) != "a,b" {
		t.Fatalf("loops %q", ids(m))
	}
	c := lp("c", "waiting")
	m, _ = step(t, m, loopMsg{ID: "c", Loop: &c})
	if ids(m) != "a,b,c" {
		t.Fatalf("insert: %q", ids(m))
	}
	b2 := lp("b", "needs-you")
	m, _ = step(t, m, loopMsg{ID: "b", Loop: &b2})
	if ids(m) != "a,b,c" || m.loops[1].State != "needs-you" {
		t.Fatalf("update in place: %q %+v", ids(m), m.loops[1])
	}
	m, _ = step(t, m, stepMsg{ID: "b", Steps: []model.Step{{N: 1, Item: "#9"}}})
	if len(m.loops[1].Steps) != 1 {
		t.Fatalf("steps not set: %+v", m.loops[1])
	}
	m, _ = step(t, m, loopMsg{ID: "a"}) // data absent: remove
	if ids(m) != "b,c" {
		t.Fatalf("remove: %q", ids(m))
	}
	m, _ = step(t, m, loopMsg{ID: "zzz"}) // unknown: no-op
	if ids(m) != "b,c" {
		t.Fatalf("remove unknown: %q", ids(m))
	}
	v := m.View().Content
	if !strings.Contains(v, "r-b") || strings.Contains(v, "r-a") {
		t.Fatalf("view:\n%s", v)
	}
}

func TestSelectionSurvivesReorder(t *testing.T) {
	m := newModel(t)
	m, _ = step(t, m, loopsMsg{lp("a", "running"), lp("b", "running"), lp("c", "running")})
	if m.selected != "a" {
		t.Fatalf("first loop is selected by default, got %q", m.selected)
	}
	m.selected = "b"
	m, _ = step(t, m, loopsMsg{lp("c", "running"), lp("b", "running"), lp("a", "running")})
	if m.selected != "b" {
		t.Fatalf("selection moved with the order: %q", m.selected)
	}
	m, _ = step(t, m, loopsMsg{lp("c", "running"), lp("a", "running"), lp("b", "running")})
	if m.selected != "b" {
		t.Fatalf("selection lost: %q", m.selected)
	}
	m, _ = step(t, m, loopMsg{ID: "b"}) // selected loop removed: the one now at its place
	if m.selected != "" && m.selected != "c" && m.selected != "a" {
		t.Fatalf("selection %q", m.selected)
	}
	if m.selected == "b" || m.selected == "" {
		t.Fatalf("selection should move to a neighbour, got %q", m.selected)
	}
	m, _ = step(t, m, loopsMsg{})
	if m.selected != "" {
		t.Fatalf("empty list keeps a selection: %q", m.selected)
	}
}

func entry(at int64, text string) cli.Entry {
	return cli.Entry{At: at, Loop: "a", Repo: "r", Who: "coordinator", Text: text}
}

func TestHubDownRetries(t *testing.T) {
	m := newModel(t)
	m, _ = step(t, m, loopsMsg{lp("a", "running")})
	m, _ = step(t, m, logsMsg{entry(1, "one"), entry(2, "two")})
	m, _ = step(t, m, logMsg(entry(3, "three")))

	m, cmd := step(t, m, hubDownMsg{err: fmt.Errorf("hub not running (/x.sock)")})
	if cmd == nil {
		t.Fatal("hubDownMsg schedules a retry")
	}
	v := m.View().Content
	if !strings.Contains(v, "hub not running (/x.sock)") {
		t.Fatalf("no hub-down line:\n%s", v)
	}
	if !strings.Contains(v, "r-a") {
		t.Fatalf("last data dropped:\n%s", v)
	}
	// A second failure while a retry is pending does not stack another timer.
	m, cmd = step(t, m, hubDownMsg{err: fmt.Errorf("hub not running (/x.sock)")})
	if cmd != nil {
		t.Fatal("second hubDownMsg while waiting schedules nothing")
	}

	// Follower ended; the retry fires and refetches.
	m, _ = step(t, m, followDoneMsg{err: fmt.Errorf("eof")})
	m, cmd = step(t, m, retryMsg{})
	if cmd == nil {
		t.Fatal("retryMsg starts the refetch")
	}

	// After the reconnect the hub replays the backlog (entries 2,3 and a new 4),
	// and the live stream repeats 3: nothing shows twice.
	m, _ = step(t, m, logsMsg{entry(1, "one"), entry(2, "two"), entry(3, "three"), entry(4, "four")})
	m, _ = step(t, m, logMsg(entry(3, "three")))
	m, _ = step(t, m, logMsg(entry(4, "four")))
	if len(m.entries) != 4 {
		t.Fatalf("want 4 entries, got %d: %+v", len(m.entries), m.entries)
	}
	for i, want := range []string{"one", "two", "three", "four"} {
		if m.entries[i].Text != want {
			t.Fatalf("entries[%d]=%q want %q", i, m.entries[i].Text, want)
		}
	}
	m, _ = step(t, m, healthMsg{OK: true, Loops: 1})
	if strings.Contains(m.View().Content, "hub not running") {
		t.Fatalf("error line stays after a good answer:\n%s", m.View().Content)
	}
}

func TestLogKeepsLast500(t *testing.T) {
	m := newModel(t)
	for i := 1; i <= 520; i++ {
		m, _ = step(t, m, logMsg(entry(int64(i), fmt.Sprint("t", i))))
	}
	if len(m.entries) != 500 {
		t.Fatalf("len %d", len(m.entries))
	}
	if m.entries[0].Text != "t21" || m.entries[499].Text != "t520" {
		t.Fatalf("first %q last %q", m.entries[0].Text, m.entries[499].Text)
	}
}

func TestControlCharsCleaned(t *testing.T) {
	m := newModel(t)
	l := lp("a", "running")
	l.Repo = "evil\x1b[2Jrepo"
	m, _ = step(t, m, loopsMsg{l})
	v := m.View().Content
	if strings.Contains(v, "\x1b[2J") || !strings.Contains(v, "evil?[2Jrepo") {
		t.Fatalf("not cleaned: %q", v)
	}
}

// hubServer serves canned answers on a unix socket in a temp dir.
func hubServer(t *testing.T, sse string) cli.Client {
	t.Helper()
	sock := filepath.Join(t.TempDir(), "h.sock")
	ln, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/api/loops", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `[{"id":"a","repo":"r","state":"running"}]`)
	})
	mux.HandleFunc("/api/loops/a", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"id":"a","repo":"r","state":"running","issue":{"title":"T"},"feed":[["10:00:00","coordinator","say","hi"]]}`)
	})
	mux.HandleFunc("/api/log", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("limit") != "500" {
			http.Error(w, "limit", 400)
			return
		}
		fmt.Fprint(w, `[{"at":1,"loop":"a","who":"gate","text":"x"}]`)
	})
	mux.HandleFunc("/api/health", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"ok":true,"repos":1,"loops":1,"up":"1s"}`)
	})
	mux.HandleFunc("/api/builds", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"active":[{"id":7,"repo":"betaweb","state":"running"}],"runners":[{"name":"fw","online":true}]}`)
	})
	mux.HandleFunc("/api/events", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, sse)
	})
	srv := &http.Server{Handler: mux}
	go srv.Serve(ln)
	t.Cleanup(func() { srv.Close() })
	return cli.Client{Sock: sock}
}

func TestFetchCommands(t *testing.T) {
	c := hubServer(t, "")
	ctx := context.Background()
	if l, ok := fetchLoops(ctx, c)().(loopsMsg); !ok || len(l) != 1 || l[0].ID != "a" {
		t.Fatalf("loops %#v", fetchLoops(ctx, c)())
	}
	if d, ok := fetchDetail(ctx, c, "a")().(detailMsg); !ok || d.Issue.Title != "T" || len(d.Feed) != 1 {
		t.Fatalf("detail %#v", d)
	}
	if e, ok := fetchLog(ctx, c)().(logsMsg); !ok || len(e) != 1 || e[0].Who != "gate" {
		t.Fatalf("log %#v", e)
	}
	if h, ok := fetchHealth(ctx, c)().(healthMsg); !ok || !h.OK || h.Loops != 1 {
		t.Fatalf("health %#v", h)
	}
	down := cli.Client{Sock: filepath.Join(t.TempDir(), "none.sock")}
	if d, ok := fetchLoops(ctx, down)().(hubDownMsg); !ok || !strings.Contains(d.err.Error(), "hub not running") {
		t.Fatalf("down %#v", d)
	}
}

func TestFollowerTurnsEventsIntoMessages(t *testing.T) {
	sse := "event: loop\ndata: {\"loop\":\"a\",\"data\":{\"id\":\"a\",\"state\":\"done\"}}\n\n" +
		": ping\n\n" +
		"event: loop\ndata: {\"loop\":\"b\",\"data\":null}\n\n" +
		"event: step\ndata: {\"loop\":\"a\",\"data\":[{\"n\":2}]}\n\n" +
		"event: log\ndata: {\"loop\":\"a\",\"data\":{\"at\":5,\"loop\":\"a\",\"text\":\"hey\"}}\n\n"
	c := hubServer(t, sse)
	ch := make(chan tea.Msg, 16)
	follow(context.Background(), c, ch)
	var got []tea.Msg
	timeout := time.After(5 * time.Second)
	for {
		select {
		case msg := <-ch:
			got = append(got, msg)
			if _, ok := msg.(followDoneMsg); ok {
				if len(got) != 5 {
					t.Fatalf("got %#v", got)
				}
				if l := got[0].(loopMsg); l.ID != "a" || l.Loop == nil || l.Loop.State != "done" {
					t.Fatalf("%#v", got[0])
				}
				if l := got[1].(loopMsg); l.ID != "b" || l.Loop != nil {
					t.Fatalf("%#v", got[1])
				}
				if s := got[2].(stepMsg); s.ID != "a" || len(s.Steps) != 1 {
					t.Fatalf("%#v", got[2])
				}
				if e := got[3].(logMsg); e.Text != "hey" || e.At != 5 {
					t.Fatalf("%#v", got[3])
				}
				return
			}
		case <-timeout:
			t.Fatalf("no done msg; got %#v", got)
		}
	}
}
