package api

import (
	"bufio"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"
	"time"

	"github.com/ezjones/tyson-loop/internal/builds"
	"github.com/ezjones/tyson-loop/internal/model"
	"github.com/ezjones/tyson-loop/internal/monitor"
)

type fakeSrc struct {
	loops []model.Loop
	ch    chan monitor.Event
	asked struct {
		id   string
		step int
		f    monitor.LogFilter
	}
}

func (f *fakeSrc) Snapshot() []model.Loop { return f.loops }
func (f *fakeSrc) Loop(id string, step int) (model.LoopDetail, bool) {
	f.asked.id, f.asked.step = id, step
	for _, l := range f.loops {
		if l.ID == id {
			return model.LoopDetail{Loop: l}, true
		}
	}
	return model.LoopDetail{}, false
}
func (f *fakeSrc) Log(lf monitor.LogFilter) []model.LogEntry {
	f.asked.f = lf
	return []model.LogEntry{{At: 5, Loop: "x"}}
}
func (f *fakeSrc) Subscribe() (<-chan monitor.Event, func()) {
	if f.ch == nil {
		f.ch = make(chan monitor.Event, 4)
	}
	return f.ch, func() {}
}

func newServer(t *testing.T, src Source) (*httptest.Server, *HostSet) {
	t.Helper()
	hs := NewHostSet()
	srv := httptest.NewServer(Handler(src, hs))
	t.Cleanup(srv.Close)
	hs.Allow(strings.TrimPrefix(srv.URL, "http://"))
	return srv, hs
}

func get(t *testing.T, url, host string) *http.Response {
	t.Helper()
	req, _ := http.NewRequest("GET", url, nil)
	if host != "" {
		req.Host = host
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { resp.Body.Close() })
	return resp
}

func TestHostCheck(t *testing.T) {
	srv, hs := newServer(t, &fakeSrc{})
	if c := get(t, srv.URL+"/api/health", "evil.example").StatusCode; c != 421 {
		t.Fatalf("evil host: %d", c)
	}
	if c := get(t, srv.URL+"/api/health", "").StatusCode; c != 200 {
		t.Fatalf("loopback host: %d", c)
	}
	hs.Allow("hub.tail1234.ts.net:7433")
	if c := get(t, srv.URL+"/api/health", "hub.tail1234.ts.net:7433").StatusCode; c != 200 {
		t.Fatalf("allowed name: %d", c)
	}
	if !hs.OK("HUB.tail1234.ts.net:7433") || hs.OK("hub.tail1234.ts.net") {
		t.Fatal("OK must be exact host:port, case-insensitive")
	}
}

func TestNoCORS(t *testing.T) {
	srv, _ := newServer(t, &fakeSrc{})
	req, _ := http.NewRequest("GET", srv.URL+"/api/loops", nil)
	req.Header.Set("Origin", "https://evil.example")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	for k := range resp.Header {
		if strings.HasPrefix(strings.ToLower(k), "access-control-") {
			t.Fatalf("CORS header %s", k)
		}
	}
	req, _ = http.NewRequest("OPTIONS", srv.URL+"/api/loops", nil)
	req.Header.Set("Origin", "https://evil.example")
	req.Header.Set("Access-Control-Request-Method", "GET")
	resp2, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp2.Body.Close()
	if resp2.StatusCode != 405 || resp2.Header.Get("Access-Control-Allow-Origin") != "" {
		t.Fatalf("preflight: %d", resp2.StatusCode)
	}
}

func TestNoWriteRoutes(t *testing.T) {
	srv, _ := newServer(t, &fakeSrc{})
	for _, m := range []string{"POST", "PUT", "PATCH", "DELETE", "OPTIONS"} {
		for _, p := range []string{"/api/loops", "/api/loops/x", "/api/log", "/api/events", "/api/health", "/api/builds", "/api/nothing"} {
			req, _ := http.NewRequest(m, srv.URL+p, strings.NewReader("{}"))
			resp, err := http.DefaultClient.Do(req)
			if err != nil {
				t.Fatal(err)
			}
			resp.Body.Close()
			if resp.StatusCode != 405 {
				t.Errorf("%s %s: %d", m, p, resp.StatusCode)
			}
		}
	}
}

func TestAPILoops(t *testing.T) {
	src := &fakeSrc{loops: []model.Loop{{ID: "a", Repo: "r1"}, {ID: "b", Repo: "r1"}, {ID: "c", Repo: "r2"}}}
	srv, hs := newServer(t, src)
	hs.SetTailnet(netip.MustParseAddr("100.64.1.2"))

	var ls []model.Loop
	resp := get(t, srv.URL+"/api/loops", "")
	if ct := resp.Header.Get("Content-Type"); !strings.HasPrefix(ct, "application/json") {
		t.Fatalf("content-type %q", ct)
	}
	if err := json.NewDecoder(resp.Body).Decode(&ls); err != nil || len(ls) != 3 {
		t.Fatalf("loops: %v %v", ls, err)
	}

	var d map[string]any
	if err := json.NewDecoder(get(t, srv.URL+"/api/loops/b?step=3", "").Body).Decode(&d); err != nil || d["id"] != "b" {
		t.Fatalf("detail: %+v %v", d, err)
	}
	if src.asked.step != 3 {
		t.Fatalf("step %d", src.asked.step)
	}
	if c := get(t, srv.URL+"/api/loops/zzz", "").StatusCode; c != 404 {
		t.Fatalf("unknown loop: %d", c)
	}
	if c := get(t, srv.URL+"/api/loops/b?step=x", "").StatusCode; c != 400 {
		t.Fatalf("bad step: %d", c)
	}

	resp = get(t, srv.URL+"/api/log?loop=a&repo=r1&since=7&limit=9", "")
	var lg []map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&lg); err != nil || len(lg) != 1 {
		t.Fatalf("log: %v %v", lg, err)
	}
	if f := src.asked.f; f.Loop != "a" || f.Repo != "r1" || f.Since != 7 || f.Limit != 9 {
		t.Fatalf("filter %+v", f)
	}

	var h map[string]any
	if err := json.NewDecoder(get(t, srv.URL+"/api/health", "").Body).Decode(&h); err != nil {
		t.Fatal(err)
	}
	if h["ok"] != true || h["repos"] != float64(2) || h["loops"] != float64(3) || h["tailnet"] != "100.64.1.2" {
		t.Fatalf("health %v", h)
	}
	if _, ok := h["up"].(string); !ok {
		t.Fatalf("health up %v", h)
	}
}

func TestAPILoopIDEscaped(t *testing.T) {
	id := "mediakit/core-lib#181"
	src := &fakeSrc{loops: []model.Loop{{ID: id, Repo: "core-lib"}}}
	srv, _ := newServer(t, src)
	// url.PathEscape form
	resp := get(t, srv.URL+"/api/loops/mediakit%2Fcore-lib%23181", "")
	if resp.StatusCode != 200 || src.asked.id != id {
		t.Fatalf("escaped: %d id=%q", resp.StatusCode, src.asked.id)
	}
	resp = get(t, srv.URL+"/api/loops/mediakit/core-lib%23181", "")
	if resp.StatusCode != 200 || src.asked.id != id {
		t.Fatalf("slash: %d id=%q", resp.StatusCode, src.asked.id)
	}
}

func TestSSEDeliversLoopEvent(t *testing.T) {
	src := &fakeSrc{ch: make(chan monitor.Event, 4)}
	srv, _ := newServer(t, src)
	resp := get(t, srv.URL+"/api/events", "")
	if ct := resp.Header.Get("Content-Type"); !strings.HasPrefix(ct, "text/event-stream") {
		t.Fatalf("content-type %q", ct)
	}
	src.ch <- monitor.Event{Type: "loop", Loop: "a", Data: model.Loop{ID: "a"}}
	lines := make(chan string, 16)
	go func() {
		sc := bufio.NewScanner(resp.Body)
		for sc.Scan() {
			lines <- sc.Text()
		}
		close(lines)
	}()
	var ev, data string
	timeout := time.After(5 * time.Second)
	for data == "" {
		select {
		case l, ok := <-lines:
			if !ok {
				t.Fatal("stream closed")
			}
			if v, ok := strings.CutPrefix(l, "event: "); ok {
				ev = v
			}
			if v, ok := strings.CutPrefix(l, "data: "); ok {
				data = v
			}
		case <-timeout:
			t.Fatal("no event")
		}
	}
	if ev != "loop" || !strings.Contains(data, `"a"`) {
		t.Fatalf("event %q data %q", ev, data)
	}
}

func TestSSEPing(t *testing.T) {
	old := pingEvery
	pingEvery = 20 * time.Millisecond
	defer func() { pingEvery = old }()
	srv, _ := newServer(t, &fakeSrc{})
	resp := get(t, srv.URL+"/api/events", "")
	br := bufio.NewReader(resp.Body)
	l, err := br.ReadString('\n')
	if err != nil && err != io.EOF || !strings.HasPrefix(l, ": ping") {
		t.Fatalf("got %q %v", l, err)
	}
}

func TestHealthHasPort(t *testing.T) {
	srv, hs := newServer(t, &fakeSrc{})
	var h map[string]any
	json.NewDecoder(get(t, srv.URL+"/api/health", "").Body).Decode(&h)
	if _, ok := h["port"]; ok {
		t.Fatalf("port set before SetPort: %v", h)
	}
	hs.SetPort(7433)
	h = nil
	if err := json.NewDecoder(get(t, srv.URL+"/api/health", "").Body).Decode(&h); err != nil || h["port"] != float64(7433) {
		t.Fatalf("health %v %v", h, err)
	}
}

type fakeBuilds struct {
	snap builds.Snapshot
	ch   chan struct{}
}

func (f *fakeBuilds) Snapshot() builds.Snapshot { return f.snap }
func (f *fakeBuilds) Subscribe() (<-chan struct{}, func()) {
	return f.ch, func() {}
}

func TestBuildsEndpoint(t *testing.T) {
	// no source: an empty snapshot, with arrays (not null)
	srv, _ := newServer(t, &fakeSrc{})
	b, _ := io.ReadAll(get(t, srv.URL+"/api/builds", "").Body)
	for _, k := range []string{`"active":[]`, `"history":[]`, `"runners":[]`} {
		if !strings.Contains(string(b), k) {
			t.Fatalf("empty snapshot lacks %s: %s", k, b)
		}
	}
	// with a source
	fb := &fakeBuilds{ch: make(chan struct{}, 1), snap: builds.Snapshot{
		Active: []builds.Run{{ID: 5, Repo: "betaweb", State: "running", Runner: "fw"}},
		Err:    "gh: x",
	}}
	hs := NewHostSet()
	s2 := httptest.NewServer(HandlerWithBuilds(&fakeSrc{}, fb, hs))
	defer s2.Close()
	hs.Allow(strings.TrimPrefix(s2.URL, "http://"))
	var got builds.Snapshot
	if err := json.NewDecoder(get(t, s2.URL+"/api/builds", "").Body).Decode(&got); err != nil || got.Active[0].ID != 5 || got.Err != "gh: x" {
		t.Fatalf("%+v %v", got, err)
	}
}

func TestSSEDeliversBuildsEvent(t *testing.T) {
	fb := &fakeBuilds{ch: make(chan struct{}, 1), snap: builds.Snapshot{Active: []builds.Run{{ID: 7}}}}
	hs := NewHostSet()
	srv := httptest.NewServer(HandlerWithBuilds(&fakeSrc{}, fb, hs))
	t.Cleanup(srv.Close)
	hs.Allow(strings.TrimPrefix(srv.URL, "http://"))
	resp := get(t, srv.URL+"/api/events", "")
	fb.ch <- struct{}{}
	sc := bufio.NewScanner(resp.Body)
	lines := make(chan string, 16)
	go func() {
		for sc.Scan() {
			lines <- sc.Text()
		}
		close(lines)
	}()
	var ev, data string
	timeout := time.After(5 * time.Second)
	for data == "" {
		select {
		case l, ok := <-lines:
			if !ok {
				t.Fatal("stream closed")
			}
			if v, ok := strings.CutPrefix(l, "event: "); ok {
				ev = v
			}
			if v, ok := strings.CutPrefix(l, "data: "); ok {
				data = v
			}
		case <-timeout:
			t.Fatal("no event")
		}
	}
	var env struct {
		Loop string
		Data builds.Snapshot
	}
	if err := json.Unmarshal([]byte(data), &env); err != nil || ev != "builds" || env.Loop != "" || env.Data.Active[0].ID != 7 {
		t.Fatalf("event %q data %q %v", ev, data, err)
	}
}

func (f *fakeBuilds) Jobs(id int64) ([]builds.Job, bool) {
	if id == 5 {
		return []builds.Job{{Name: "build", Status: "completed", Conclusion: "success", Steps: []builds.JobStep{{Number: 1, Name: "Test"}}}}, true
	}
	return nil, false
}

func (f *fakeBuilds) Runs(repo, workflow string) []builds.Run {
	if repo == "betaweb" && workflow == "CI" {
		return []builds.Run{{ID: 5, Repo: repo, Workflow: workflow}}
	}
	return nil
}

func TestBuildsJobsAndRunsEndpoints(t *testing.T) {
	fb := &fakeBuilds{ch: make(chan struct{}, 1)}
	hs := NewHostSet()
	srv := httptest.NewServer(HandlerWithBuilds(&fakeSrc{}, fb, hs))
	defer srv.Close()
	hs.Allow(strings.TrimPrefix(srv.URL, "http://"))
	var js []builds.Job
	if err := json.NewDecoder(get(t, srv.URL+"/api/builds/5/jobs", "").Body).Decode(&js); err != nil || len(js) != 1 || js[0].Steps[0].Name != "Test" {
		t.Fatalf("%+v %v", js, err)
	}
	for _, p := range []string{"/api/builds/99/jobs", "/api/builds/x/jobs"} {
		if c := get(t, srv.URL+p, "").StatusCode; c != 404 {
			t.Fatalf("%s: %d want 404", p, c)
		}
	}
	var rs []builds.Run
	if err := json.NewDecoder(get(t, srv.URL+"/api/builds/runs?repo=betaweb&workflow=CI", "").Body).Decode(&rs); err != nil || len(rs) != 1 || rs[0].ID != 5 {
		t.Fatalf("%+v %v", rs, err)
	}
	b, _ := io.ReadAll(get(t, srv.URL+"/api/builds/runs?repo=nope&workflow=CI", "").Body)
	if strings.TrimSpace(string(b)) != "[]" {
		t.Fatalf("unknown workflow: %s", b)
	}
	// no builds source: runs is [], jobs is 404
	srv2, _ := newServer(t, &fakeSrc{})
	b, _ = io.ReadAll(get(t, srv2.URL+"/api/builds/runs?repo=a&workflow=b", "").Body)
	if strings.TrimSpace(string(b)) != "[]" || get(t, srv2.URL+"/api/builds/5/jobs", "").StatusCode != 404 {
		t.Fatalf("no source: %s", b)
	}
}
