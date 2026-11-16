package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/ezjones/tyson-loop/internal/builds"
)

type fakeRC struct {
	mu    sync.Mutex
	calls []string // name/action@source
}

func (f *fakeRC) Do(_ context.Context, name, action, source string) (builds.Result, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, name+"/"+action+"@"+source)
	switch name {
	case "fw", "runner2":
		if action != "on" && action != "off" && action != "cancel-drain" {
			return builds.Result{}, builds.ErrUnknownAction
		}
		return builds.Result{Runner: name, State: action}, nil
	case "busy":
		return builds.Result{}, builds.ErrBusy
	}
	return builds.Result{}, builds.ErrUnknownRunner
}

func (f *fakeRC) n() int { f.mu.Lock(); defer f.mu.Unlock(); return len(f.calls) }

func rcHandler(rc RunnerControl) http.Handler {
	hs := NewHostSet()
	hs.Allow("127.0.0.1:7433")
	return HandlerFull(&fakeSrc{}, nil, rc, hs)
}

func post(h http.Handler, path string, hdr map[string]string, unix bool) *httptest.ResponseRecorder {
	r := httptest.NewRequest("POST", path, strings.NewReader("{}"))
	r.Host = "127.0.0.1:7433"
	r.RemoteAddr = "100.64.0.9:5555"
	for k, v := range hdr {
		r.Header.Set(k, v)
	}
	if unix {
		r = r.WithContext(context.WithValue(r.Context(), unixKey{}, true))
		r.Host = "irrelevant"
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

var okHdr = map[string]string{"Origin": "http://127.0.0.1:7433", "X-Tyson-Action": "1"}

func TestRunnerPostOverTCPNeedsOriginAndHeader(t *testing.T) {
	cases := []struct {
		name string
		hdr  map[string]string
		code int
	}{
		{"both right", okHdr, 200},
		{"no origin", map[string]string{"X-Tyson-Action": "1"}, 403},
		{"no header", map[string]string{"Origin": "http://127.0.0.1:7433"}, 403},
		{"neither", nil, 403},
		{"foreign origin", map[string]string{"Origin": "http://evil.example", "X-Tyson-Action": "1"}, 403},
		{"https origin", map[string]string{"Origin": "https://127.0.0.1:7433", "X-Tyson-Action": "1"}, 403},
		{"origin null", map[string]string{"Origin": "null", "X-Tyson-Action": "1"}, 403},
		{"other port origin", map[string]string{"Origin": "http://127.0.0.1:9999", "X-Tyson-Action": "1"}, 403},
		{"header value wrong", map[string]string{"Origin": "http://127.0.0.1:7433", "X-Tyson-Action": "0"}, 403},
		{"origin with suffix", map[string]string{"Origin": "http://127.0.0.1:7433.evil.example", "X-Tyson-Action": "1"}, 403},
	}
	for _, c := range cases {
		rc := &fakeRC{}
		w := post(rcHandler(rc), "/api/runners/fw/off", c.hdr, false)
		if w.Code != c.code {
			t.Errorf("%s: %d", c.name, w.Code)
		}
		if c.code == 403 && rc.n() != 0 {
			t.Errorf("%s: Do called %v", c.name, rc.calls)
		}
	}
}

func TestRunnerPostBadHostIs421(t *testing.T) {
	rc := &fakeRC{}
	r := httptest.NewRequest("POST", "/api/runners/fw/off", nil)
	r.Host = "evil.example"
	r.Header.Set("Origin", "http://evil.example")
	r.Header.Set("X-Tyson-Action", "1")
	w := httptest.NewRecorder()
	rcHandler(rc).ServeHTTP(w, r)
	if w.Code != 421 || rc.n() != 0 {
		t.Fatalf("%d %v", w.Code, rc.calls)
	}
}

func TestRunnerPostOverUnixSocketNeedsNothing(t *testing.T) {
	rc := &fakeRC{}
	w := post(rcHandler(rc), "/api/runners/runner2/cancel-drain", nil, true)
	if w.Code != 200 || rc.n() != 1 || !strings.HasSuffix(rc.calls[0], "@unix socket") {
		t.Fatalf("%d %v", w.Code, rc.calls)
	}
	var got struct{ Runner, State, Err string }
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil || got.Runner != "runner2" || got.State != "cancel-drain" {
		t.Errorf("body %s", w.Body)
	}
	if ct := w.Header().Get("Content-Type"); !strings.HasPrefix(ct, "application/json") {
		t.Errorf("content type %q", ct)
	}
}

func TestRunnerPostSourceNamesRemoteAndOrigin(t *testing.T) {
	rc := &fakeRC{}
	post(rcHandler(rc), "/api/runners/fw/on", okHdr, false)
	if len(rc.calls) != 1 || !strings.Contains(rc.calls[0], "100.64.0.9:5555") || !strings.Contains(rc.calls[0], "http://127.0.0.1:7433") {
		t.Fatalf("%v", rc.calls)
	}
}

func TestRunnerPostErrors(t *testing.T) {
	rc := &fakeRC{}
	h := rcHandler(rc)
	for path, code := range map[string]int{
		"/api/runners/nope/off":     404,
		"/api/runners/fw/restart":   404,
		"/api/runners/busy/off":     409,
		"/api/runners/fw":           404,
		"/api/runners/fw/off/extra": 404,
		"/api/runners/fw;id/off":    404,
		"/api/runners/..%2Ffw/off":  404,
	} {
		if w := post(h, path, okHdr, false); w.Code != code {
			t.Errorf("%s: %d, want %d", path, w.Code, code)
		}
	}
}

func TestRunnerRouteOtherMethodsAndNoCORS(t *testing.T) {
	rc := &fakeRC{}
	h := rcHandler(rc)
	for _, m := range []string{"GET", "PUT", "DELETE", "PATCH", "OPTIONS", "HEAD"} {
		r := httptest.NewRequest(m, "/api/runners/fw/off", nil)
		r.Host = "127.0.0.1:7433"
		r.Header.Set("Origin", "http://127.0.0.1:7433")
		r.Header.Set("X-Tyson-Action", "1")
		r.Header.Set("Access-Control-Request-Method", "POST")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != 405 {
			t.Errorf("%s: %d", m, w.Code)
		}
		for k := range w.Header() {
			if strings.HasPrefix(strings.ToLower(k), "access-control-") {
				t.Errorf("%s: CORS header %s", m, k)
			}
		}
	}
	if rc.n() != 0 {
		t.Fatalf("Do called: %v", rc.calls)
	}
	// success and failure answers carry no CORS headers either
	for _, hdr := range []map[string]string{okHdr, nil} {
		w := post(h, "/api/runners/fw/off", hdr, false)
		for k := range w.Header() {
			if strings.HasPrefix(strings.ToLower(k), "access-control-") {
				t.Errorf("CORS header %s", k)
			}
		}
	}
}

func TestPostStillRejectedElsewhere(t *testing.T) {
	h := rcHandler(&fakeRC{})
	for _, p := range []string{"/api/loops", "/api/builds", "/api/events", "/api/health", "/", "/api/runners", "/api/runners/", "/api/runnersX/fw/off"} {
		if w := post(h, p, okHdr, false); w.Code != 405 {
			t.Errorf("POST %s: %d", p, w.Code)
		}
	}
}

func TestNoRunnerControlMeansNoRoute(t *testing.T) {
	hs := NewHostSet()
	hs.Allow("127.0.0.1:7433")
	h := HandlerWithBuilds(&fakeSrc{}, nil, hs)
	if w := post(h, "/api/runners/fw/off", okHdr, false); w.Code != 404 && w.Code != 405 {
		t.Errorf("%d", w.Code)
	}
}
