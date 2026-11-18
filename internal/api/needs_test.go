package api

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/ezjones/tyson-loop/internal/board"
	"github.com/ezjones/tyson-loop/internal/issues"
	"github.com/ezjones/tyson-loop/internal/model"
)

type fakeIssues struct {
	mu    sync.Mutex
	rows  map[string][]issues.NeedIssue
	asked []string
}

func (f *fakeIssues) WaitingIssues(_ context.Context, owner, repo string) ([]issues.NeedIssue, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.asked = append(f.asked, owner+"/"+repo)
	return f.rows[owner+"/"+repo], nil
}

func (f *fakeIssues) set(slug string, r ...issues.NeedIssue) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.rows[slug] = r
}

func needsServer(t *testing.T, src Source, bd BoardSource, is IssueSource) *httptest.Server {
	t.Helper()
	hs := NewHostSet()
	names := fakeNames{"shimmer": "Own/Shimmer", "idle": "own/idle"}
	srv := httptest.NewServer(HandlerWithNeeds(src, nil, nil, bd, names, is, hs))
	t.Cleanup(srv.Close)
	hs.Allow(strings.TrimPrefix(srv.URL, "http://"))
	return srv
}

type needsBody struct {
	Loops []struct {
		ID, Repo, State, Ask, Note string
		Since                      int64
	}
	Issues []struct {
		Repo      string
		Number    int
		Title     string
		URL       string
		UpdatedAt string
	}
}

func getNeeds(t *testing.T, srv *httptest.Server) (needsBody, string) {
	t.Helper()
	raw, _ := io.ReadAll(get(t, srv.URL+"/api/needs", "").Body)
	var nb needsBody
	if err := json.Unmarshal(raw, &nb); err != nil {
		t.Fatalf("%v: %s", err, raw)
	}
	return nb, string(raw)
}

func TestNeedsEmptyIsArraysNotNull(t *testing.T) {
	srv := needsServer(t, &fakeSrc{}, nil, nil)
	_, raw := getNeeds(t, srv)
	if !strings.Contains(raw, `"loops":[]`) || !strings.Contains(raw, `"issues":[]`) {
		t.Fatal(raw)
	}
}

func TestNeedsLoopsStatesAndOrder(t *testing.T) {
	src := &fakeSrc{loops: []model.Loop{
		{ID: "a", Repo: "shimmer", State: "running", Since: 9},
		{ID: "b", Repo: "shimmer", State: "needs-you", Ask: "pick one", Since: 100},
		{ID: "c", Repo: "idle", State: "crashed", Note: "exit 1", Since: 300},
		{ID: "d", Repo: "idle", State: "waiting", Since: 400},
	}}
	nb, _ := getNeeds(t, needsServer(t, src, nil, &fakeIssues{rows: map[string][]issues.NeedIssue{}}))
	if len(nb.Loops) != 2 || nb.Loops[0].ID != "c" || nb.Loops[0].Note != "exit 1" ||
		nb.Loops[1].ID != "b" || nb.Loops[1].Ask != "pick one" {
		t.Fatalf("%+v", nb.Loops)
	}
}

func TestNeedsRepoWithoutLoopContributesIssues(t *testing.T) {
	fi := &fakeIssues{rows: map[string][]issues.NeedIssue{}}
	fi.set("Own/Shimmer", issues.NeedIssue{Number: 1, Title: "old", URL: "u1", UpdatedAt: "2026-11-10T00:00:00Z"})
	fi.set("acme/boardonly", issues.NeedIssue{Number: 2, Title: "new", URL: "u2", UpdatedAt: "2026-11-16T00:00:00Z"})
	src := &fakeSrc{loops: []model.Loop{{ID: "a", Repo: "shimmer", State: "running"}}}
	bd := &fakeBoard{ch: make(chan board.Change), snap: board.Snapshot{Items: []board.Item{
		{Repo: "acme/boardonly", Number: 5}, {Repo: "ACME/BoardOnly", Number: 6}, // case-insensitive dupe
		{Repo: "own/shimmer", Number: 7}, // dupes the loop's repo
	}}}
	nb, _ := getNeeds(t, needsServer(t, src, bd, fi))
	if len(nb.Issues) != 2 || nb.Issues[0].Number != 2 || nb.Issues[0].Repo != "acme/boardonly" ||
		nb.Issues[1].Repo != "Own/Shimmer" {
		t.Fatalf("%+v", nb.Issues)
	}
	if len(fi.asked) != 2 {
		t.Fatalf("each repo asked once: %v", fi.asked)
	}
}

func TestSSENeedsOnlyOnChange(t *testing.T) {
	old := needsEvery
	needsEvery = 15 * time.Millisecond
	t.Cleanup(func() { needsEvery = old })
	fi := &fakeIssues{rows: map[string][]issues.NeedIssue{}}
	fi.set("Own/Shimmer", issues.NeedIssue{Number: 1, Title: "a", UpdatedAt: "2026-11-10T00:00:00Z"})
	src := &fakeSrc{loops: []model.Loop{{ID: "a", Repo: "shimmer", State: "running"}}}
	srv := needsServer(t, src, nil, fi)
	resp := get(t, srv.URL+"/api/events", "")
	lines := make(chan string, 64)
	go func() {
		sc := bufio.NewScanner(resp.Body)
		for sc.Scan() {
			lines <- sc.Text()
		}
		close(lines)
	}()
	next := func(wait time.Duration) (string, bool) {
		to := time.After(wait)
		for {
			select {
			case l, ok := <-lines:
				if !ok {
					return "", false
				}
				if l == "event: needs" {
					return <-lines, true
				}
			case <-to:
				return "", false
			}
		}
	}
	if d, ok := next(5 * time.Second); !ok || !strings.Contains(d, `"Own/Shimmer"`) && !strings.Contains(d, `"title":"a"`) {
		t.Fatalf("first needs event: %q %v", d, ok)
	}
	if d, ok := next(300 * time.Millisecond); ok {
		t.Fatalf("identical refresh must not send: %s", d)
	}
	fi.set("Own/Shimmer") // issue closed
	if d, ok := next(5 * time.Second); !ok || strings.Contains(d, `"title":"a"`) {
		t.Fatalf("change must send: %q %v", d, ok)
	}
}
