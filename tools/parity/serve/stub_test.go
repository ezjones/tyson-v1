package main

import (
	"bufio"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

// Synthetic prototype data files: only fields the API types carry, so /api/* can equal them as JSON.
const (
	stubData = `window.SNAP={"at":1794931458676,"loops":[` +
		`{"id":"r1/alpha","loopId":"r1-alpha","repo":"r1","scope":"alpha","state":"running","item":"r1#1","title":"Alpha","phase":"implementer","note":"n1","step":2,"since":1794931000000,"run":"20261116-1","up":"1h","started":1794930000000,"cost":1.5,"restarts":0,"family":"own","runner":"hc","stage":{"icon":"implementer","who":"implementer","doing":"working","working":true},"steps":[{"n":1,"item":"r1#0","what":"first","end":"ok","mins":3,"cost":0.5}]},` +
		`{"id":"r2/beta","repo":"r2","scope":"beta","state":"needs-you","item":"r2#2","title":"Beta","phase":"gate","ask":"ok?","step":1,"since":1794931100000,"run":"20261116-2","up":"2h","cost":0,"restarts":1,"steps":[]}],` +
		`"details":{"r1/alpha":{"agents":[{"who":"coordinator","model":"opus","state":"working","doing":"now","mins":1,"cost":0.1,"tools":3}],"issue":{"ref":"r1#1","title":"Alpha","url":"https://github.com/o/r1/issues/1","status":"In progress","labels":["a"],"plan":"p.md","accept":[[true,"done bullet"],[false,"open bullet"]],"last":["10:00","me","hello"],"desc":"d"},"stepN":2,"note":"n1","feed":[["10:00:01","coordinator","Bash","ls"]]}},` +
		`"builds":{"active":[{"id":777,"org":"o","repo":"r1","workflow":"ci","title":"T","branch":"main","event":"push","status":"in_progress","conclusion":"","state":"running","url":"https://github.com/o/r1/actions/runs/777","runner":"fw","created":1794930992000,"started":1794930992000,"updated":1794931004000}],"history":[],"runners":[{"name":"fw","online":true,"busy":false,"switch":true,"draining":false,"want":"on","err":"","pending":false}],"err":"","at":1794931446897}};`
	stubBoard = `const BOARD={"at":1794933171103,"items":[` +
		`{"r":"r1","n":5,"t":"Five","u":"https://github.com/o/r1/issues/5","s":"Backlog","st":"OPEN","l":["x"],"cm":1,"cr":1793429827000,"up":1793429938000,"b":"body"},` +
		`{"r":"r2","n":6,"t":"Six","u":"https://github.com/o/r2/issues/6","s":"Done","st":"CLOSED","l":[],"cm":0,"cr":1793409980000,"up":1793409980000,"b":""}]};`
	stubSteps = `window.STEPS={"r1/alpha":{"1":{"agents":[{"who":"implementer","model":"sonnet","state":"done","doing":"step one","mins":0,"cost":0,"tools":9}],"feed":[["09:00:00","implementer","Edit","a.go"]]}}};`
	stubJobs  = `window.JOBS={"777":[{"completed_at":"2026-11-17T16:06:40Z","conclusion":"success","name":"linux","started_at":"2026-11-17T15:56:34Z","status":"completed","steps":[{"completed_at":"2026-11-17T15:56:38Z","conclusion":"success","n":1,"name":"Set up job","started_at":"2026-11-17T15:56:35Z","status":"completed"}]}]};`
	stubApp   = "// proto\nconst COMMITS={\"r2\":[0,0,3],\"r1\":[1,0,2]};\n"
)

func writeDir(t *testing.T) (data, proto string) {
	t.Helper()
	data, proto = t.TempDir(), t.TempDir()
	for f, s := range map[string]string{"data.js": stubData, "board.js": stubBoard, "steps.js": stubSteps, "jobs.js": stubJobs} {
		if err := os.WriteFile(filepath.Join(data, f), []byte(s), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for f, s := range map[string]string{"index.html": "<title>p</title>", "app.js": stubApp} {
		if err := os.WriteFile(filepath.Join(proto, f), []byte(s), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return data, proto
}

// startLive runs the servers in live mode (extra flags appended) and returns the page URL.
func startLive(t *testing.T, extra ...string) string {
	t.Helper()
	data, proto := writeDir(t)
	pr, pw := io.Pipe()
	out := &lineWriter{ch: make(chan string, 1)}
	done := make(chan error, 1)
	go func() {
		done <- run(append([]string{"-mode", "live", "-data", data, "-proto", proto}, extra...), pr, out)
	}()
	select {
	case line := <-out.ch:
		var u struct{ Page, Proto string }
		if err := json.Unmarshal([]byte(line), &u); err != nil {
			t.Fatalf("output %q: %v", line, err)
		}
		t.Cleanup(func() {
			pw.Close()
			select {
			case <-done:
			case <-time.After(3 * time.Second):
				t.Error("run did not exit when stdin closed")
			}
		})
		return u.Page
	case err := <-done:
		t.Fatalf("run exited early: %v", err)
	case <-time.After(5 * time.Second):
		t.Fatal("no URL line printed")
	}
	return ""
}

func getJSON(t *testing.T, u string) (int, any) {
	t.Helper()
	r, err := http.Get(u)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Body.Close()
	b, _ := io.ReadAll(r.Body)
	var v any
	if r.StatusCode == 200 {
		if err := json.Unmarshal(b, &v); err != nil {
			t.Fatalf("%s: %v in %q", u, err, b)
		}
	}
	return r.StatusCode, v
}

func snapField(t *testing.T, name string) any {
	t.Helper()
	i := strings.Index(stubData, "{")
	var snap map[string]any
	if err := json.Unmarshal([]byte(strings.TrimSuffix(stubData[i:], ";")), &snap); err != nil {
		t.Fatal(err)
	}
	return snap[name]
}

func TestStubLoopsEqualSnap(t *testing.T) {
	page := startLive(t)
	c, got := getJSON(t, page+"/api/loops")
	if c != 200 || !reflect.DeepEqual(got, snapField(t, "loops")) {
		t.Errorf("/api/loops = %d %v\nwant SNAP.loops %v", c, got, snapField(t, "loops"))
	}
	if c, got := getJSON(t, page+"/api/builds"); c != 200 || !reflect.DeepEqual(got, snapField(t, "builds")) {
		t.Errorf("/api/builds = %d %v\nwant SNAP.builds", c, got)
	}
}

func TestStubJobsAreCamelCase(t *testing.T) {
	page := startLive(t)
	c, got := getJSON(t, page+"/api/builds/777/jobs")
	jobs, _ := got.([]any)
	if c != 200 || len(jobs) != 1 {
		t.Fatalf("jobs = %d %v", c, got)
	}
	j := jobs[0].(map[string]any)
	for _, k := range []string{"startedAt", "completedAt", "conclusion", "name", "status", "steps"} {
		if _, ok := j[k]; !ok {
			t.Errorf("job lacks %q: %v", k, j)
		}
	}
	for k := range j {
		if strings.Contains(k, "_") {
			t.Errorf("job key %q is snake_case", k)
		}
	}
	s := j["steps"].([]any)[0].(map[string]any)
	if s["number"] != float64(1) || s["startedAt"] != "2026-11-17T15:56:35Z" {
		t.Errorf("step = %v, want number 1 and startedAt", s)
	}
	if c, _ := getJSON(t, page+"/api/builds/999/jobs"); c != 404 {
		t.Errorf("unknown run jobs = %d, want 404", c)
	}
}

func TestStubLoopDetailAndSteps(t *testing.T) {
	page := startLive(t)
	c, got := getJSON(t, page+"/api/loops/"+url.PathEscape("r1/alpha"))
	d, _ := got.(map[string]any)
	if c != 200 || d["id"] != "r1/alpha" || d["stepN"] != float64(2) || d["issue"].(map[string]any)["ref"] != "r1#1" {
		t.Fatalf("detail = %d %v", c, got)
	}
	if ag := d["agents"].([]any); len(ag) != 1 || ag[0].(map[string]any)["who"] != "coordinator" {
		t.Errorf("detail agents = %v", ag)
	}
	if f := d["feed"].([]any); len(f) != 1 || !reflect.DeepEqual(f[0], []any{"10:00:01", "coordinator", "Bash", "ls"}) {
		t.Errorf("detail feed = %v", f)
	}
	c, got = getJSON(t, page+"/api/loops/r1/alpha?step=1")
	d, _ = got.(map[string]any)
	if c != 200 || d["stepN"] != float64(1) {
		t.Fatalf("step 1 = %d %v", c, got)
	}
	if ag := d["agents"].([]any); len(ag) != 1 || ag[0].(map[string]any)["doing"] != "step one" {
		t.Errorf("step 1 agents = %v, want STEPS[r1/alpha][1]", ag)
	}
	if f := d["feed"].([]any); len(f) != 1 || !reflect.DeepEqual(f[0], []any{"09:00:00", "implementer", "Edit", "a.go"}) {
		t.Errorf("step 1 feed = %v", f)
	}
	if c, _ := getJSON(t, page+"/api/loops/r1/alpha?step=7"); c != 404 {
		t.Errorf("step 7 = %d, want 404 (not in STEPS)", c)
	}
}

func TestStubBoardAndBrain(t *testing.T) {
	page := startLive(t)
	c, got := getJSON(t, page+"/api/board")
	b, _ := got.(map[string]any)
	items, _ := b["items"].([]any)
	if c != 200 || len(items) != 2 {
		t.Fatalf("board = %d %v", c, got)
	}
	it := items[0].(map[string]any)
	if it["number"] != float64(5) || it["status"] != "Backlog" || it["title"] != "Five" || it["body"] != "body" || it["board"] == "" || it["id"] == "" {
		t.Errorf("item 0 = %v", it)
	}
	// Task 10: the items' board lists the statuses seen on items; a second, itemless board brings In review (tabs are the union).
	if bs := b["boards"].([]any); len(bs) != 2 || len(bs[0].(map[string]any)["statuses"].([]any)) != 2 || len(bs[1].(map[string]any)["statuses"].([]any)) != 5 {
		t.Errorf("boards = %v, want the items' board with the statuses seen on items, then an empty board with In review", b["boards"])
	}
	c, got = getJSON(t, page+"/api/brain")
	br, _ := got.(map[string]any)
	repos := br["commits"].(map[string]any)["repos"].([]any)
	if c != 200 || len(repos) != 2 {
		t.Fatalf("brain = %d %v", c, got)
	}
	// Task 11: repos come in the prototype's COMMITS order (r2 is listed first), not sorted: the page draws them in API order.
	if repos[1].(map[string]any)["repo"] != "r1" {
		t.Errorf("repos = %v, want source order r2, r1", repos)
	}
	r2 := repos[0].(map[string]any)
	if r2["repo"] != "r2" || len(r2["days"].([]any)) != 3 || r2["days"].([]any)[2].(map[string]any)["n"] != float64(3) {
		t.Errorf("commits r2 = %v", r2)
	}
}

func TestStubEmptyMode(t *testing.T) {
	page := startLive(t, "-empty")
	for path, key := range map[string]string{"/api/loops": "", "/api/builds": "active", "/api/board": "items", "/api/brain": ""} {
		c, got := getJSON(t, page+path)
		if c != 200 {
			t.Errorf("%s = %d", path, c)
			continue
		}
		switch v := got.(type) {
		case []any:
			if len(v) != 0 {
				t.Errorf("%s = %v, want empty", path, v)
			}
		case map[string]any:
			if key != "" {
				if l, _ := v[key].([]any); len(l) != 0 {
					t.Errorf("%s %s = %v, want empty", path, key, v[key])
				}
			} else if rs := v["commits"].(map[string]any)["repos"].([]any); len(rs) != 0 {
				t.Errorf("%s commits = %v, want none", path, rs)
			}
		}
	}
	if r, err := http.Post(page+"/__stub/emit", "text/plain", nil); err != nil || r.StatusCode >= 500 {
		t.Errorf("emit on an empty stub: %v %v", r, err)
	}
}

// sse opens /api/events and sends each complete frame ("event" name + data) on the channel until the stream ends.
func sse(t *testing.T, page string) (frames <-chan [2]string, closed <-chan struct{}) {
	t.Helper()
	r, err := http.Get(page + "/api/events")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { r.Body.Close() })
	fc, cc := make(chan [2]string, 256), make(chan struct{})
	go func() {
		defer close(cc)
		sc := bufio.NewScanner(r.Body)
		sc.Buffer(make([]byte, 1<<20), 1<<20)
		var ev string
		for sc.Scan() {
			line := sc.Text()
			if v, ok := strings.CutPrefix(line, "event: "); ok {
				ev = v
			} else if v, ok := strings.CutPrefix(line, "data: "); ok {
				fc <- [2]string{ev, v}
			}
		}
	}()
	return fc, cc
}

func TestStubEmitSendsFiftyLoopEvents(t *testing.T) {
	page := startLive(t)
	frames, _ := sse(t, page)
	time.Sleep(100 * time.Millisecond) // the subscription is made before the 200 header, but let the goroutine start
	r, err := http.Post(page+"/__stub/emit", "text/plain", nil)
	if err != nil || r.StatusCode/100 != 2 {
		t.Fatalf("emit: %v %v", r, err)
	}
	doing, states, n := map[string]bool{}, map[string]bool{}, 0
	deadline := time.After(5 * time.Second)
	for n < 50 {
		select {
		case f := <-frames:
			if f[0] != "loop" {
				continue
			}
			var m struct {
				Loop string
				Data struct {
					ID    string
					State string
					Stage *struct{ Doing string }
				}
			}
			if err := json.Unmarshal([]byte(f[1]), &m); err != nil || m.Loop == "" || m.Data.ID != m.Loop {
				t.Fatalf("loop frame %q: %v", f[1], err)
			}
			states[m.Loop+"="+m.Data.State] = true
			if m.Data.Stage != nil {
				doing[m.Data.Stage.Doing] = true
			}
			n++
		case <-deadline:
			t.Fatalf("got %d loop events in 5 s, want 50", n)
		}
	}
	if len(doing) < 10 {
		t.Errorf("only %d distinct stage.doing values over 50 events: %v", len(doing), doing)
	}
	if len(states) < 2 {
		t.Errorf("states seen %v: want a running loop's state change as well", states)
	}
	// The change sticks: /api/loops shows the last state.
	_, got := getJSON(t, page+"/api/loops")
	if d := got.([]any)[0].(map[string]any)["stage"].(map[string]any)["doing"]; !doing[d.(string)] {
		t.Errorf("/api/loops stage.doing = %v, not one of the emitted", d)
	}
}

func TestStubDropEndsStreamsOnce(t *testing.T) {
	page := startLive(t)
	_, closed := sse(t, page)
	time.Sleep(100 * time.Millisecond)
	r, err := http.Post(page+"/__stub/drop", "text/plain", nil)
	if err != nil || r.StatusCode/100 != 2 {
		t.Fatalf("drop: %v %v", r, err)
	}
	select {
	case <-closed:
	case <-time.After(3 * time.Second):
		t.Fatal("the SSE stream was not dropped")
	}
	// A reconnect works: a new stream stays open and gets pings/events again.
	frames, closed2 := sse(t, page)
	time.Sleep(100 * time.Millisecond)
	http.Post(page+"/__stub/emit", "text/plain", nil)
	select {
	case f := <-frames:
		if f[0] == "" {
			t.Errorf("frame without event name: %v", f)
		}
	case <-closed2:
		t.Fatal("the new stream was dropped too")
	case <-time.After(3 * time.Second):
		t.Fatal("no events on the reconnected stream")
	}
}

func TestStubEndpointsOnlyLiveAndPost(t *testing.T) {
	page := startLive(t)
	for _, p := range []string{"/__stub/emit", "/__stub/drop"} {
		if r, err := http.Get(page + p); err != nil || r.StatusCode != http.StatusMethodNotAllowed {
			t.Errorf("GET %s = %v %v, want 405", p, r, err)
		}
	}
	if r, err := http.Post(page+"/__stub/nope", "text/plain", nil); err != nil || r.StatusCode != 404 {
		t.Errorf("POST /__stub/nope = %v %v, want 404", r, err)
	}
	// Fixture mode (the default) has no stub endpoints and no /api.
	fpage, _ := start(t)
	for _, p := range []string{"/__stub/emit", "/__stub/drop"} {
		r, err := http.Post(fpage+p, "text/plain", nil)
		if err != nil || r.StatusCode == 200 || r.StatusCode == 204 {
			t.Errorf("fixture mode POST %s = %v %v, want a refusal", p, r, err)
		}
	}
	if c, _, _ := fetch(t, fpage+"/api/loops"); c == 200 {
		t.Errorf("fixture mode serves /api/loops")
	}
}

func TestStubBindsLoopbackOnly(t *testing.T) {
	page := startLive(t)
	u, err := url.Parse(page)
	if err != nil || !strings.HasPrefix(u.Host, "127.0.0.1:") {
		t.Errorf("live page URL %q, want 127.0.0.1:port", page)
	}
}
