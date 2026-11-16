package cli

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

var fixedNow = time.UnixMilli(1_700_000_000_000)

const loopsJSON = `[
{"id":"a1","repo":"shimmer","scope":"plan-x","state":"running","item":"#12","title":"T","phase":"p","step":3,"since":1699999700000,"stage":{"icon":"●","who":"implementer","doing":"writing tests","working":true},"steps":[]},
{"id":"b2","repo":"mediakit","scope":"all","state":"needs-you","item":"#7","title":"U","phase":"p","ask":"pick one","step":1,"since":1699996400000,"steps":[]},
{"id":"c3","repo":"alive","scope":"#9","state":"crashed","item":"","title":"","phase":"","step":0,"since":1699999999000,"steps":[]}
]`

// newHub serves h on a unix socket under t.TempDir() and returns its path.
func newHub(t *testing.T, h http.Handler) string {
	t.Helper()
	sock := filepath.Join(t.TempDir(), "h.sock")
	l, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	s := httptest.NewUnstartedServer(h)
	s.Listener = l
	s.Start()
	t.Cleanup(s.Close)
	return sock
}

func client(sock string) Client { return Client{Sock: sock, Now: func() time.Time { return fixedNow }} }

func TestStatusRows(t *testing.T) {
	sock := newHub(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/api/loops" {
			http.NotFound(w, r)
			return
		}
		fmt.Fprint(w, loopsJSON)
	}))
	var out bytes.Buffer
	if err := client(sock).Status(context.Background(), &out, false); err != nil {
		t.Fatal(err)
	}
	s := out.String()
	if strings.Contains(s, "\x1b") {
		t.Fatalf("ANSI in non-tty output: %q", s)
	}
	rows := strings.Split(strings.TrimRight(s, "\n"), "\n")
	if len(rows) != 3 {
		t.Fatalf("rows = %d: %q", len(rows), s)
	}
	for i, want := range [][]string{
		{"▶", "shimmer · plan-x", "implementer", "#12", "step 3 · writing tests", "5m"},
		{"!", "mediakit · all", "#7", "step 1", "1h"},
		{"✗", "alive · #9", "step 0"},
	} {
		for _, w := range want {
			if !strings.Contains(rows[i], w) {
				t.Errorf("row %d %q lacks %q", i, rows[i], w)
			}
		}
	}

	out.Reset()
	if err := client(sock).Status(context.Background(), &out, true); err != nil {
		t.Fatal(err)
	}
	if out.String() != loopsJSON && strings.TrimSpace(out.String()) != loopsJSON {
		t.Fatalf("--json not as is: %q", out.String())
	}
}

func TestHubNotRunning(t *testing.T) {
	sock := filepath.Join(t.TempDir(), "none.sock")
	c := client(sock)
	want := "hub not running (no " + sock + ")"
	var out bytes.Buffer
	for name, err := range map[string]error{
		"status": c.Status(context.Background(), &out, false),
		"log":    c.Log(context.Background(), &out, LogOpts{}),
		"watch":  c.Watch(context.Background(), &out, "a1", false),
	} {
		if err == nil || err.Error() != want {
			t.Errorf("%s: err = %v, want %q", name, err, want)
		}
	}
}

func TestLogFollow(t *testing.T) {
	var gotQuery string
	mux := http.NewServeMux()
	mux.HandleFunc("/api/log", func(w http.ResponseWriter, r *http.Request) {
		gotQuery = r.URL.RawQuery
		fmt.Fprint(w, `[{"at":1700000000000,"loop":"a1","repo":"shimmer","scope":"x","step":1,"who":"coordinator","kind":"say","text":"old line"}]`)
	})
	mux.HandleFunc("/api/events", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, ": ping\n\n")
		fmt.Fprint(w, "event: loop\ndata: {\"loop\":\"a1\",\"data\":{\"id\":\"a1\"}}\n\n")
		fmt.Fprint(w, "event: log\ndata: {\"loop\":\"a1\",\"data\":{\"at\":1700000001000,\"loop\":\"a1\",\"repo\":\"shimmer\",\"step\":1,\"who\":\"reviewer\",\"text\":\"new line\"}}\n\n")
		fmt.Fprint(w, "event: log\ndata: {\"loop\":\"b2\",\"data\":{\"at\":1700000002000,\"loop\":\"b2\",\"repo\":\"other\",\"step\":1,\"who\":\"gate\",\"text\":\"other line\"}}\n\n")
		fmt.Fprint(w, "event: log\ndata: {\"loop\":\"a1\",\"data\":{\"at\":1700000000000,\"loop\":\"a1\",\"repo\":\"shimmer\",\"step\":1,\"who\":\"coordinator\",\"text\":\"old line\"}}\n\n")
	})
	sock := newHub(t, mux)
	var out bytes.Buffer
	err := client(sock).Log(context.Background(), &out, LogOpts{Follow: true, Repo: "shimmer"})
	if err != nil {
		t.Fatal(err)
	}
	s := out.String()
	if !strings.Contains(gotQuery, "repo=shimmer") {
		t.Errorf("query = %q", gotQuery)
	}
	if strings.Contains(s, "\x1b") {
		t.Errorf("ANSI without Color: %q", s)
	}
	if strings.Contains(s, "other line") {
		t.Errorf("other repo leaked: %q", s)
	}
	if strings.Count(s, "old line") != 1 {
		t.Errorf("old line count in %q", s)
	}
	hhmm := time.UnixMilli(1700000001000).Local().Format("15:04:05")
	if !strings.Contains(s, hhmm+" shimmer reviewer new line\n") {
		t.Errorf("missing %q line in %q", hhmm, s)
	}

	out.Reset()
	if err := client(sock).Log(context.Background(), &out, LogOpts{Follow: true, Color: true}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "\x1b[38;2;255;126;182mreviewer\x1b[0m") {
		t.Errorf("reviewer not coloured: %q", out.String())
	}
}

func TestWatch(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/api/loops/a1", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"id":"a1","repo":"shimmer","scope":"plan-x","state":"running","item":"#12","title":"T","step":3,"since":1699999700000,"run":"r1","up":"2h","cost":1.5,"restarts":1,"issue":{"title":"Issue T"},"feed":[["10:00:00","implementer","say","hello feed"]],"steps":[]}`)
	})
	mux.HandleFunc("/api/events", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, "event: log\ndata: {\"loop\":\"a1\",\"data\":{\"at\":1700000001000,\"loop\":\"a1\",\"repo\":\"shimmer\",\"who\":\"gate\",\"text\":\"live line\"}}\n\n")
	})
	sock := newHub(t, mux)
	var out bytes.Buffer
	if err := client(sock).Watch(context.Background(), &out, "a1", false); err != nil {
		t.Fatal(err)
	}
	for _, w := range []string{"shimmer · plan-x", "running", "hello feed", "live line"} {
		if !strings.Contains(out.String(), w) {
			t.Errorf("lacks %q: %q", w, out.String())
		}
	}
}

func TestStatusShowsProgress(t *testing.T) {
	sock := newHub(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `[
{"id":"a1","repo":"shimmer","scope":"plan-x","state":"running","item":"#12","title":"T","phase":"p","step":3,"since":1699999700000,"progress":{"plan":"site-chat","done":1,"total":98},"steps":[]},
{"id":"b2","repo":"mediakit","scope":"all","state":"running","item":"#7","title":"U","phase":"p","step":1,"since":1699996400000,"steps":[]}
]`)
	}))
	var out bytes.Buffer
	if err := client(sock).Status(context.Background(), &out, false); err != nil {
		t.Fatal(err)
	}
	rows := strings.Split(strings.TrimRight(out.String(), "\n"), "\n")
	if len(rows) != 2 {
		t.Fatalf("rows = %q", rows)
	}
	if !strings.Contains(rows[0], "shimmer · plan-x 1/98  ") {
		t.Errorf("row lacks the progress after the scope: %q", rows[0])
	}
	if strings.Contains(rows[1], "/") {
		t.Errorf("row without progress shows one: %q", rows[1])
	}
}

func TestShortScope(t *testing.T) {
	for _, c := range []struct{ in, want string }{
		{"plan-x", "plan-x"},
		{"mediakit#354 mediakit#353 mediakit#188", "mediakit#354 +2"},
		{"a b", "a +1"},
		{"", ""},
	} {
		if got := ShortScope(c.in); got != c.want {
			t.Errorf("ShortScope(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

func TestStatusShortScope(t *testing.T) {
	var items []string
	for i := 354; i >= 327; i-- {
		items = append(items, fmt.Sprintf("mediakit#%d", i))
	}
	items[27] = "mediakit#303"
	scope := strings.Join(items, " ")
	sock := newHub(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, `[{"id":"mediakit/%s@2","repo":"mediakit","scope":"%s","state":"running","item":"#354","title":"T","phase":"p","step":1,"since":1699999700000,"steps":[]}]`, scope, scope)
	}))
	var out bytes.Buffer
	if err := client(sock).Status(context.Background(), &out, false); err != nil {
		t.Fatal(err)
	}
	rows := strings.Split(strings.TrimRight(out.String(), "\n"), "\n")
	if len(rows) != 1 {
		t.Fatalf("rows = %d: %q", len(rows), out.String())
	}
	if !strings.Contains(rows[0], "mediakit#354 +27") {
		t.Errorf("row lacks the short scope: %q", rows[0])
	}
	if strings.Contains(rows[0], "mediakit#303") {
		t.Errorf("row holds the full scope: %q", rows[0])
	}
	if !strings.Contains(rows[0], "mediakit/mediakit#354 +27@2") {
		t.Errorf("id column is not <repo>/<short scope>@run: %q", rows[0])
	}
}

func TestRunnerActionPostsOverTheSocket(t *testing.T) {
	var gotMethod, gotPath string
	sock := newHub(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotMethod, gotPath = r.Method, r.URL.Path
		switch r.URL.Path {
		case "/api/runners/fw/off":
			fmt.Fprint(w, `{"runner":"fw","state":"draining","err":""}`)
		case "/api/runners/runner2/on":
			fmt.Fprint(w, `{"runner":"runner2","state":"","err":"sudo: a password is required"}`)
		case "/api/runners/busy/on":
			w.WriteHeader(409)
			fmt.Fprint(w, `{"runner":"busy","state":"","err":"a command for this runner is already running"}`)
		default:
			http.NotFound(w, r)
		}
	}))
	var out bytes.Buffer
	if err := client(sock).RunnerAction(context.Background(), &out, "fw", "off"); err != nil {
		t.Fatal(err)
	}
	if gotMethod != "POST" || gotPath != "/api/runners/fw/off" || !strings.Contains(out.String(), "fw: draining") {
		t.Errorf("%s %s %q", gotMethod, gotPath, out.String())
	}
	err := client(sock).RunnerAction(context.Background(), &out, "runner2", "on")
	if err == nil || !strings.Contains(err.Error(), "sudo: a password is required") {
		t.Errorf("err = %v", err)
	}
	err = client(sock).RunnerAction(context.Background(), &out, "busy", "on")
	if err == nil || !strings.Contains(err.Error(), "already running") {
		t.Errorf("err = %v", err)
	}
	err = client(sock).RunnerAction(context.Background(), &out, "nope", "on")
	if err == nil || !strings.Contains(err.Error(), "runners.conf") {
		t.Errorf("err = %v", err)
	}
	// names that are not plain words never become a path
	for _, n := range []string{"a/b", "..", "a b", "", "x?y"} {
		if err := client(sock).RunnerAction(context.Background(), &out, n, "off"); err == nil {
			t.Errorf("name %q accepted", n)
		}
	}
}

func TestRunnerActionHubDown(t *testing.T) {
	err := client(filepath.Join(t.TempDir(), "none.sock")).RunnerAction(context.Background(), io.Discard, "fw", "off")
	if err == nil || !strings.Contains(err.Error(), "hub not running") {
		t.Errorf("err = %v", err)
	}
}
