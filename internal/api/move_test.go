package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/ezjones/tyson-loop/internal/board"
	"github.com/ezjones/tyson-loop/internal/model"
)

type fakeMover struct {
	fakeBoard
	mu    sync.Mutex
	calls []string // board|item|status
	err   error
}

func (f *fakeMover) Move(_ context.Context, b, id, status string) (board.Item, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, b+"|"+id+"|"+status)
	if f.err != nil {
		return board.Item{}, f.err
	}
	return board.Item{Board: b, ID: id, Repo: "Acme/docReader", Number: 7, Status: status}, nil
}

func (f *fakeMover) n() int { f.mu.Lock(); defer f.mu.Unlock(); return len(f.calls) }

type fakeNames map[string]string

func (f fakeNames) Slug(_ context.Context, dir string) (string, bool) { s, ok := f[dir]; return s, ok }

func newMover() *fakeMover {
	fm := &fakeMover{}
	fm.snap = board.Snapshot{
		Boards: []board.BoardInfo{{Key: "o/3", Statuses: []string{"Backlog", "Ready", "Done"}}},
		Items: []board.Item{
			{Board: "o/3", ID: "I7", Repo: "acme/docreader", Number: 7, Status: "Ready"},
			{Board: "o/3", ID: "I8", Repo: "acme/docreader", Number: 8, Status: "Ready"},
		},
	}
	return fm
}

func moveHandler(fm *fakeMover, loops ...model.Loop) http.Handler {
	hs := NewHostSet()
	hs.Allow("127.0.0.1:7433")
	names := fakeNames{"docreader": "Acme/docReader", "other": "x/other"}
	return HandlerWithMove(&fakeSrc{loops: loops}, nil, nil, fm, names, hs)
}

func postBody(h http.Handler, path, body string, hdr map[string]string, unix bool) *httptest.ResponseRecorder {
	r := httptest.NewRequest("POST", path, bytes.NewReader([]byte(body)))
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

const mv = `{"board":"o/3","item":"I7","status":"Done"}`

func TestMoveOK(t *testing.T) {
	fm := newMover()
	w := postBody(moveHandler(fm), "/api/board/move", mv, okHdr, false)
	var it board.Item
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &it) != nil || it.Status != "Done" || it.ID != "I7" {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	if len(fm.calls) != 1 || fm.calls[0] != "o/3|I7|Done" {
		t.Fatalf("%v", fm.calls)
	}
}

func TestMoveBadRequestsAndUnknowns(t *testing.T) {
	for name, c := range map[string]struct {
		body string
		code int
	}{
		"unknown board":  {`{"board":"x/1","item":"I7","status":"Done"}`, 400},
		"unknown status": {`{"board":"o/3","item":"I7","status":"Nope"}`, 400},
		"no status":      {`{"board":"o/3","item":"I7"}`, 400},
		"bad json":       {`{`, 400},
		"unknown item":   {`{"board":"o/3","item":"I99","status":"Done"}`, 404},
	} {
		fm := newMover()
		if w := postBody(moveHandler(fm), "/api/board/move", c.body, okHdr, false); w.Code != c.code || fm.n() != 0 {
			t.Errorf("%s: %d, gh calls %v", name, w.Code, fm.calls)
		}
	}
}

func TestMovePostGate(t *testing.T) {
	for name, hdr := range map[string]map[string]string{
		"no origin":      {"X-Tyson-Action": "1"},
		"no header":      {"Origin": "http://127.0.0.1:7433"},
		"foreign origin": {"Origin": "http://evil.example", "X-Tyson-Action": "1"},
		"neither":        nil,
	} {
		fm := newMover()
		if w := postBody(moveHandler(fm), "/api/board/move", mv, hdr, false); w.Code != 403 || fm.n() != 0 {
			t.Errorf("%s: %d %v", name, w.Code, fm.calls)
		}
	}
}

func TestMoveOverUnixSocketNeedsNothing(t *testing.T) {
	fm := newMover()
	if w := postBody(moveHandler(fm), "/api/board/move", mv, nil, true); w.Code != 200 || fm.n() != 1 {
		t.Fatalf("%d %v", w.Code, fm.calls)
	}
}

func TestMoveLiveLoopIs409UntilForce(t *testing.T) {
	loop := model.Loop{ID: "docreader/cv", Repo: "docreader", Scope: "cv", State: "running", Item: "docreader#7"}
	fm := newMover()
	h := moveHandler(fm, loop)
	w := postBody(h, "/api/board/move", mv, okHdr, false)
	if w.Code != 409 || fm.n() != 0 || !strings.Contains(w.Body.String(), "docreader · cv") {
		t.Fatalf("%d %s %v", w.Code, w.Body, fm.calls)
	}
	w = postBody(h, "/api/board/move", `{"board":"o/3","item":"I7","status":"Done","force":true}`, okHdr, false)
	if w.Code != 200 || fm.n() != 1 {
		t.Fatalf("force: %d %s", w.Code, w.Body)
	}
}

func TestMoveLoopCheckStatesAndMatching(t *testing.T) {
	for name, c := range map[string]struct {
		loop model.Loop
		code int
	}{
		"waiting":         {model.Loop{Repo: "docreader", Scope: "a", State: "waiting", Item: "docreader#7"}, 409},
		"needs-you":       {model.Loop{Repo: "docreader", Scope: "a", State: "needs-you", Item: "docreader#7"}, 409},
		"done":            {model.Loop{Repo: "docreader", Scope: "a", State: "done", Item: "docreader#7"}, 200},
		"stopped":         {model.Loop{Repo: "docreader", Scope: "a", State: "stopped", Item: "docreader#7"}, 200},
		"other number":    {model.Loop{Repo: "docreader", Scope: "a", State: "running", Item: "docreader#9"}, 200},
		"other repo":      {model.Loop{Repo: "other", Scope: "a", State: "running", Item: "other#7"}, 200},
		"unresolved repo": {model.Loop{Repo: "mystery", Scope: "a", State: "running", Item: "mystery#7"}, 200},
		"no item":         {model.Loop{Repo: "docreader", Scope: "a", State: "running", Item: ""}, 200},
		"garbage item":    {model.Loop{Repo: "docreader", Scope: "a", State: "running", Item: "docreader#x"}, 200},
	} {
		fm := newMover()
		if w := postBody(moveHandler(fm, c.loop), "/api/board/move", mv, okHdr, false); w.Code != c.code {
			t.Errorf("%s: %d %s", name, w.Code, w.Body)
		}
	}
}

func TestMoveGhFailureIs502AndTypedErrorsMap(t *testing.T) {
	for _, c := range []struct {
		err  error
		code int
	}{
		{fmt.Errorf("%w: boom", board.ErrGH), 502},
		{board.ErrUnknownItem, 404},
		{board.ErrUnknownStatus, 400},
		{board.ErrUnknownBoard, 400},
		{errors.New("other"), 502},
	} {
		fm := newMover()
		fm.err = c.err
		if w := postBody(moveHandler(fm), "/api/board/move", mv, okHdr, false); w.Code != c.code {
			t.Errorf("%v: %d", c.err, w.Code)
		}
	}
}

func TestMoveLogsOneLine(t *testing.T) {
	var lines []string
	old := moveLog
	moveLog = func(format string, a ...any) { lines = append(lines, fmt.Sprintf(format, a...)) }
	defer func() { moveLog = old }()
	postBody(moveHandler(newMover()), "/api/board/move", mv, okHdr, false)
	if len(lines) != 1 || !strings.Contains(lines[0], "o/3") || !strings.Contains(lines[0], "I7") ||
		!strings.Contains(lines[0], "Ready → Done") || !strings.Contains(lines[0], "100.64.0.9:5555") {
		t.Fatalf("%q", lines)
	}
}

func TestOtherPostPathsStay405(t *testing.T) {
	h := moveHandler(newMover())
	for _, p := range []string{"/api/board", "/api/loops", "/api/board/move/x", "/api/board/moves", "/api/health"} {
		if w := postBody(h, p, mv, okHdr, false); w.Code != 405 {
			t.Errorf("POST %s: %d", p, w.Code)
		}
	}
}
