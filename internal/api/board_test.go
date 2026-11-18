package api

import (
	"bufio"
	"encoding/json"
	"io"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/ezjones/tyson-loop/internal/board"
)

type fakeBoard struct {
	snap board.Snapshot
	ch   chan board.Change
}

func (f *fakeBoard) Snapshot() board.Snapshot { return f.snap }
func (f *fakeBoard) Subscribe() (<-chan board.Change, func()) {
	return f.ch, func() {}
}

func boardServer(t *testing.T, bd BoardSource) *httptest.Server {
	t.Helper()
	hs := NewHostSet()
	srv := httptest.NewServer(HandlerWithBoard(&fakeSrc{}, nil, nil, bd, hs))
	t.Cleanup(srv.Close)
	hs.Allow(strings.TrimPrefix(srv.URL, "http://"))
	return srv
}

func TestBoardEndpoint(t *testing.T) {
	// no source: empty arrays, not null
	srv := boardServer(t, nil)
	b, _ := io.ReadAll(get(t, srv.URL+"/api/board", "").Body)
	for _, k := range []string{`"boards":[]`, `"items":[]`} {
		if !strings.Contains(string(b), k) {
			t.Fatalf("empty snapshot lacks %s: %s", k, b)
		}
	}
	// with a source
	fb := &fakeBoard{ch: make(chan board.Change, 1), snap: board.Snapshot{
		Boards: []board.BoardInfo{{Key: "acme/3", Title: "T"}},
		Items:  []board.Item{{Board: "acme/3", ID: "PVTI_1", Number: 9, Title: "x"}},
	}}
	srv = boardServer(t, fb)
	raw, _ := io.ReadAll(get(t, srv.URL+"/api/board", "").Body)
	if !strings.Contains(string(raw), `"boards":[{"id":"acme/3"`) || strings.Contains(string(raw), `"key"`) {
		t.Fatalf("boards[] must carry id and no key: %s", raw)
	}
	var got board.Snapshot
	if err := json.Unmarshal(raw, &got); err != nil ||
		len(got.Items) != 1 || got.Items[0].Number != 9 || got.Boards[0].Key != "acme/3" {
		t.Fatalf("%+v %v", got, err)
	}
}

func TestSSEDeliversBoardEvent(t *testing.T) {
	fb := &fakeBoard{ch: make(chan board.Change, 1)}
	srv := boardServer(t, fb)
	resp := get(t, srv.URL+"/api/events", "")
	fb.ch <- board.Change{Board: "acme/3", Items: []board.Item{{ID: "PVTI_1", Number: 4}}, Removed: []string{"PVTI_2"}}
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
	if ev != "board" {
		t.Fatalf("event %q", ev)
	}
	var w struct {
		Loop string
		Data struct {
			Board   string
			Items   []board.Item
			Removed []string
		}
	}
	if err := json.Unmarshal([]byte(data), &w); err != nil || w.Data.Board != "acme/3" ||
		len(w.Data.Items) != 1 || w.Data.Items[0].ID != "PVTI_1" || len(w.Data.Removed) != 1 {
		t.Fatalf("%s %v", data, err)
	}
}
