package board

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/ezjones/tyson-loop/internal/paths"
)

var t0 = time.Date(2026, 11, 17, 12, 0, 0, 0, time.UTC)

type clock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *clock) now() time.Time { c.mu.Lock(); defer c.mu.Unlock(); return c.t }
func (c *clock) add(d time.Duration) {
	c.mu.Lock()
	c.t = c.t.Add(d)
	c.mu.Unlock()
}

type obj = map[string]any

// fake serves canned GraphQL answers per "owner/number".
type fake struct {
	mu        sync.Mutex
	calls     int
	perBoard  map[string]int
	pages     map[string][][]obj // board -> pages of item nodes
	fail      map[string]error   // board -> error
	remaining int
	resetAt   time.Time
	single    map[string]obj // item id -> node
}

func newFake() *fake {
	return &fake{perBoard: map[string]int{}, pages: map[string][][]obj{}, fail: map[string]error{},
		remaining: 4000, resetAt: t0.Add(time.Hour), single: map[string]obj{}}
}

func argVal(args []string, name string) string {
	for i, a := range args {
		if i+1 < len(args) && (a == "-f" || a == "-F") && strings.HasPrefix(args[i+1], name+"=") {
			return strings.TrimPrefix(args[i+1], name+"=")
		}
	}
	return ""
}

func (f *fake) Run(ctx context.Context, args ...string) ([]byte, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls++
	if len(args) < 2 || args[0] != "api" || args[1] != "graphql" {
		return nil, fmt.Errorf("unexpected args %v", args)
	}
	rl := obj{"remaining": f.remaining, "resetAt": f.resetAt.Format(time.RFC3339)}
	if id := argVal(args, "id"); id != "" {
		n, ok := f.single[id]
		if !ok {
			return nil, errors.New("no such item")
		}
		return json.Marshal(obj{"data": obj{"node": n, "rateLimit": rl}})
	}
	key := argVal(args, "owner") + "/" + argVal(args, "number")
	f.perBoard[key]++
	if err := f.fail[key]; err != nil {
		return nil, err
	}
	pages := f.pages[key]
	pi := 0
	if after := argVal(args, "after"); after != "" {
		pi, _ = strconv.Atoi(after)
	}
	if pi >= len(pages) {
		return nil, errors.New("page out of range")
	}
	proj := obj{
		"id": "PVT_" + key, "title": "Board " + key,
		"field": obj{"id": "FLD_status", "options": []obj{
			{"id": "o1", "name": "Backlog"}, {"id": "o2", "name": "Ready"}, {"id": "o3", "name": "Done"}}},
		"items": obj{
			"pageInfo": obj{"hasNextPage": pi+1 < len(pages), "endCursor": strconv.Itoa(pi + 1)},
			"nodes":    pages[pi],
		},
	}
	return json.Marshal(obj{"data": obj{"repositoryOwner": obj{"projectV2": proj}, "rateLimit": rl}})
}

func node(id string, n int, state, status string, closedAt time.Time, body string) obj {
	c := obj{"__typename": "Issue", "number": n, "title": "T" + id, "url": "https://github.com/o/r/issues/" + strconv.Itoa(n),
		"state": state, "createdAt": "2026-10-01T00:00:00Z", "updatedAt": "2026-11-10T00:00:00Z",
		"labels": obj{"nodes": []obj{{"name": "bug"}}}, "comments": obj{"totalCount": 3}, "body": body,
		"repository": obj{"nameWithOwner": "o/r"}}
	if !closedAt.IsZero() {
		c["closedAt"] = closedAt.Format(time.RFC3339)
	}
	return obj{"id": id, "fieldValueByName": obj{"name": status}, "content": c}
}

func one(id string, n int) []obj { return []obj{node(id, n, "OPEN", "Ready", time.Time{}, "b")} }

func newPoller(f *fake, boards ...Board) (*Poller, *clock) {
	c := &clock{t: t0}
	return New(f, c.now, boards), c
}

func b(o string, n int) Board { return Board{Owner: o, Number: n} }

// ---- discovery ----

func writeFile(t *testing.T, path, s string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(s), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestDiscover(t *testing.T) {
	dir := t.TempDir()
	roots := paths.Roots{GitRepos: filepath.Join(dir, "repos"), ConfigDir: filepath.Join(dir, "cfg")}
	writeFile(t, filepath.Join(roots.GitRepos, "alpha", "tools", "loop.conf"), "OWNER=acme\nPROJECT_NUM=16\n")
	writeFile(t, filepath.Join(roots.GitRepos, "beta", "tools", "loop.conf"), "export PROJECT_NUM=\"7\"\n")    // default owner
	writeFile(t, filepath.Join(roots.GitRepos, "gamma", "tools", "loop.conf"), "OWNER=acme\nPROJECT_NUM=16\n") // duplicate
	writeFile(t, filepath.Join(roots.GitRepos, "delta", "tools", "loop.conf"), "OWNER=$(rm -rf /)\nPROJECT_NUM=3\n")
	writeFile(t, filepath.Join(roots.GitRepos, "eps", "tools", "loop.conf"), "PROJECT_NUM=abc\n")
	writeFile(t, filepath.Join(roots.GitRepos, "zeta", "tools", "loop.conf"), "PROJECT_NUM=-4\n")
	writeFile(t, filepath.Join(roots.GitRepos, "noconf", "README"), "x")
	writeFile(t, filepath.Join(roots.ConfigDir, "tyson", "boards.conf"), strings.Join([]string{
		"# comment",
		"",
		"  acme/5  ",
		"acme/16",   // duplicate of alpha
		"acme/7", // duplicate of beta
		"nonsense",  // bad
		"a/b/c",     // bad
		"../etc/9",  // hostile owner
		"acme/0",    // bad number
		"acme/x1",   // bad number
		"o w/3",     // space in owner
		"mediakit/12 # trailing",
	}, "\n"))
	var logged []string
	got := Discover(roots, func(f string, a ...any) { logged = append(logged, fmt.Sprintf(f, a...)) })
	var keys []string
	for _, x := range got {
		keys = append(keys, x.Key())
	}
	want := "acme/16 acme/7 acme/5 mediakit/12"
	if strings.Join(keys, " ") != want {
		t.Fatalf("boards = %v, want %s", keys, want)
	}
	if len(logged) < 5 {
		t.Fatalf("expected bad lines logged, got %v", logged)
	}
}

func TestDiscoverNothing(t *testing.T) {
	dir := t.TempDir()
	if got := Discover(paths.Roots{GitRepos: dir + "/none", ConfigDir: dir + "/none2"}, nil); len(got) != 0 {
		t.Fatalf("got %v", got)
	}
}

// ---- polling ----

func TestPagingAndStatus(t *testing.T) {
	f := newFake()
	f.pages["o/1"] = [][]obj{
		{node("I1", 1, "OPEN", "Ready", time.Time{}, "one"), node("I2", 2, "OPEN", "Backlog", time.Time{}, "two")},
		{node("I3", 3, "OPEN", "", time.Time{}, "three")},
	}
	p, _ := newPoller(f, b("o", 1))
	p.Poll(context.Background())
	s := p.Snapshot()
	if len(s.Items) != 3 {
		t.Fatalf("items = %d, want 3", len(s.Items))
	}
	if f.perBoard["o/1"] != 2 {
		t.Fatalf("calls = %d, want 2 pages", f.perBoard["o/1"])
	}
	by := map[int]Item{}
	for _, it := range s.Items {
		by[it.Number] = it
	}
	if by[1].Status != "Ready" || by[2].Status != "Backlog" || by[3].Status != "" {
		t.Fatalf("statuses %q %q %q", by[1].Status, by[2].Status, by[3].Status)
	}
	it := by[1]
	if it.ID != "I1" || it.Board != "o/1" || it.Repo != "o/r" || it.Comments != 3 || len(it.Labels) != 1 || it.Labels[0] != "bug" ||
		it.Created == 0 || it.Updated == 0 || it.URL == "" || it.State != "OPEN" {
		t.Fatalf("item = %+v", it)
	}
	if len(s.Boards) != 1 {
		t.Fatalf("boards = %v", s.Boards)
	}
	bi := s.Boards[0]
	if bi.ProjectID != "PVT_o/1" || bi.StatusFieldID != "FLD_status" || len(bi.Options) != 3 || bi.Options[1].ID != "o2" ||
		strings.Join(bi.Statuses, ",") != "Backlog,Ready,Done" || bi.Err != "" || bi.At == 0 {
		t.Fatalf("board info = %+v", bi)
	}
}

func TestClosedOlderThan30DaysDropped(t *testing.T) {
	f := newFake()
	f.pages["o/1"] = [][]obj{{
		node("A", 1, "OPEN", "Ready", time.Time{}, ""),
		node("B", 2, "CLOSED", "Done", t0.Add(-10*24*time.Hour), ""),
		node("C", 3, "CLOSED", "Done", t0.Add(-31*24*time.Hour), ""),
		{"id": "D", "content": obj{}}, // draft / PR: no issue content
	}}
	p, _ := newPoller(f, b("o", 1))
	p.Poll(context.Background())
	var nums []int
	for _, it := range p.Snapshot().Items {
		nums = append(nums, it.Number)
	}
	if len(nums) != 2 || !(nums[0] == 1 && nums[1] == 2 || nums[0] == 2 && nums[1] == 1) {
		t.Fatalf("kept %v, want 1 and 2", nums)
	}
}

func TestBodyTrimOnRuneBoundary(t *testing.T) {
	long := strings.Repeat("é", 1600) // 2 bytes each
	exact := strings.Repeat("x", 1500)
	f := newFake()
	f.pages["o/1"] = [][]obj{{
		node("A", 1, "OPEN", "Ready", time.Time{}, long),
		node("B", 2, "OPEN", "Ready", time.Time{}, exact),
		node("C", 3, "OPEN", "Ready", time.Time{}, "short"),
	}}
	p, _ := newPoller(f, b("o", 1))
	p.Poll(context.Background())
	if n := len(p.Snapshot().Items); n != 3 {
		t.Fatalf("items = %d, want 3", n)
	}
	for _, it := range p.Snapshot().Items {
		switch it.Number {
		case 1:
			if it.Body != strings.Repeat("é", 1500) {
				t.Fatalf("long body len %d runes", len([]rune(it.Body)))
			}
		case 2:
			if it.Body != exact {
				t.Fatal("exact-length body changed")
			}
		case 3:
			if it.Body != "short" {
				t.Fatal("short body changed")
			}
		}
	}
}

func TestOneBoardErroringLeavesOthers(t *testing.T) {
	f := newFake()
	f.pages["o/1"] = [][]obj{one("A", 1)}
	f.pages["o/2"] = [][]obj{one("B", 2)}
	p, c := newPoller(f, b("o", 1), b("o", 2))
	ctx := context.Background()
	p.Poll(ctx)
	c.add(15 * time.Minute)
	p.Poll(ctx)
	if n := len(p.Snapshot().Items); n != 2 {
		t.Fatalf("items = %d", n)
	}
	f.fail["o/2"] = errors.New("boom\nsecond line")
	f.pages["o/1"] = [][]obj{{node("A", 1, "OPEN", "Done", time.Time{}, "x")}}
	c.add(15 * time.Minute)
	p.Poll(ctx)
	s := p.Snapshot()
	if len(s.Items) != 2 {
		t.Fatalf("failing board lost items: %d", len(s.Items))
	}
	errs := map[string]string{}
	for _, bi := range s.Boards {
		errs[bi.ID] = bi.Err
	}
	if errs["o/1"] != "" || !strings.Contains(errs["o/2"], "boom") || strings.Contains(errs["o/2"], "second") {
		t.Fatalf("errs = %v", errs)
	}
	for _, it := range s.Items {
		if it.Number == 1 && it.Status != "Done" {
			t.Fatal("healthy board not refreshed")
		}
	}
	// Recovery clears err.
	delete(f.fail, "o/2")
	c.add(15 * time.Minute)
	p.Poll(ctx)
	for _, bi := range p.Snapshot().Boards {
		if bi.Err != "" {
			t.Fatalf("err not cleared: %+v", bi)
		}
	}
}

func TestBackoffAfterError(t *testing.T) {
	f := newFake()
	f.fail["o/1"] = errors.New("boom")
	p, c := newPoller(f, b("o", 1))
	ctx := context.Background()
	p.Poll(ctx)
	if f.calls != 1 {
		t.Fatalf("calls = %d", f.calls)
	}
	c.add(10 * time.Second)
	p.Poll(ctx)
	if f.calls != 1 {
		t.Fatalf("retried inside the backoff: %d", f.calls)
	}
	c.add(2 * time.Minute)
	p.Poll(ctx)
	if f.calls != 2 {
		t.Fatalf("no retry after the backoff: %d", f.calls)
	}
}

func TestFirstLoadIsWholeThenStaggered(t *testing.T) {
	f := newFake()
	f.pages["o/1"] = [][]obj{one("A", 1)}
	f.pages["o/2"] = [][]obj{one("B", 2)}
	f.pages["o/3"] = [][]obj{one("C", 3)}
	p, c := newPoller(f, b("o", 1), b("o", 2), b("o", 3))
	ctx := context.Background()
	p.Poll(ctx)
	checkWhole := func(n int) {
		t.Helper()
		s := p.Snapshot()
		if len(s.Boards) != n || len(s.Items) != n {
			t.Fatalf("want %d boards and items, got %d and %d", n, len(s.Boards), len(s.Items))
		}
		for _, bi := range s.Boards {
			if bi.Title != "Board "+bi.ID || bi.At == 0 {
				t.Fatalf("board %s not loaded: %+v", bi.ID, bi)
			}
		}
	}
	checkWhole(3)
	c.add(14 * time.Minute)
	p.Poll(ctx)
	if f.perBoard["o/1"] != 1 || f.perBoard["o/2"] != 1 || f.perBoard["o/3"] != 1 {
		t.Fatalf("early second refresh: %v", f.perBoard)
	}
	// second refreshes: board 1 at 15 min, board 2 at 20, board 3 at 25
	c.add(2 * time.Minute) // 16
	p.Poll(ctx)
	if f.perBoard["o/1"] != 2 || f.perBoard["o/2"] != 1 || f.perBoard["o/3"] != 1 {
		t.Fatalf("second refresh not staggered: %v", f.perBoard)
	}
	c.add(5 * time.Minute) // 21
	p.Poll(ctx)
	if f.perBoard["o/2"] != 2 || f.perBoard["o/3"] != 1 {
		t.Fatalf("board 2 second refresh: %v", f.perBoard)
	}
	c.add(5 * time.Minute) // 26
	p.Poll(ctx)
	if f.perBoard["o/3"] != 2 {
		t.Fatalf("board 3 second refresh: %v", f.perBoard)
	}
}

func TestSetBoardsNewBoardsLoadAtOnce(t *testing.T) {
	f := newFake()
	for i := 1; i <= 3; i++ {
		f.pages["o/"+strconv.Itoa(i)] = [][]obj{one("I"+strconv.Itoa(i), i)}
	}
	p, c := newPoller(f, b("o", 1))
	ctx := context.Background()
	p.Poll(ctx)
	c.add(time.Minute)
	p.SetBoards([]Board{b("o", 1), b("o", 2), b("o", 3)})
	p.Poll(ctx)
	if f.perBoard["o/1"] != 1 || f.perBoard["o/2"] != 1 || f.perBoard["o/3"] != 1 {
		t.Fatalf("new boards not loaded at once: %v", f.perBoard)
	}
	s := p.Snapshot()
	if len(s.Items) != 3 {
		t.Fatalf("items %d", len(s.Items))
	}
	for _, bi := range s.Boards {
		if bi.Title == "" {
			t.Fatalf("no title on %s", bi.ID)
		}
	}
}

func TestRefreshItemAndChanges(t *testing.T) {
	f := newFake()
	f.pages["o/1"] = [][]obj{{node("A", 1, "OPEN", "Ready", time.Time{}, "x"), node("B", 2, "OPEN", "Ready", time.Time{}, "y")}}
	p, _ := newPoller(f, b("o", 1))
	ch, cancel := p.Subscribe()
	defer cancel()
	ctx := context.Background()
	p.Poll(ctx)
	first := recv(t, ch)
	if first.Board != "o/1" || len(first.Items) != 2 {
		t.Fatalf("first change = %+v", first)
	}
	// Unchanged refresh: nothing to send.
	f.calls = 0
	moved := node("A", 1, "OPEN", "Done", time.Time{}, "x")
	f.single["A"] = moved
	it, err := p.RefreshItem(ctx, "o/1", "A")
	if err != nil || it.Status != "Done" || it.ID != "A" || it.Board != "o/1" {
		t.Fatalf("it=%+v err=%v", it, err)
	}
	if f.calls != 1 {
		t.Fatalf("calls = %d, want 1", f.calls)
	}
	ch2 := recv(t, ch)
	if len(ch2.Items) != 1 || ch2.Items[0].ID != "A" || ch2.Items[0].Status != "Done" {
		t.Fatalf("change = %+v", ch2)
	}
	for _, x := range p.Snapshot().Items {
		if x.ID == "A" && x.Status != "Done" {
			t.Fatal("snapshot not updated")
		}
	}
}

func TestHourlyCeiling(t *testing.T) {
	f := newFake()
	f.pages["o/1"] = [][]obj{one("A", 1)}
	f.single["A"] = one("A", 1)[0]
	p, c := newPoller(f, b("o", 1))
	ctx := context.Background()
	p.Poll(ctx) // 1 call
	for i := 0; i < 299; i++ {
		if _, err := p.RefreshItem(ctx, "o/1", "A"); err != nil {
			t.Fatalf("call %d: %v", i, err)
		}
	}
	if f.calls != 300 {
		t.Fatalf("calls = %d", f.calls)
	}
	if _, err := p.RefreshItem(ctx, "o/1", "A"); !errors.Is(err, ErrBudget) {
		t.Fatalf("err = %v, want ErrBudget", err)
	}
	c.add(16 * time.Minute)
	p.Poll(ctx)
	if f.calls != 300 {
		t.Fatalf("poll made a call over the ceiling: %d", f.calls)
	}
	c.add(time.Hour)
	p.Poll(ctx)
	if f.calls != 301 {
		t.Fatalf("calls did not resume after the hour: %d", f.calls)
	}
	if bi := p.Snapshot().Boards[0]; bi.Err != "" {
		t.Fatalf("budget stop must not set err: %q", bi.Err)
	}
}

func TestRateLimitPause(t *testing.T) {
	f := newFake()
	f.pages["o/1"] = [][]obj{one("A", 1)}
	f.single["A"] = one("A", 1)[0]
	f.remaining = 999
	f.resetAt = t0.Add(40 * time.Minute)
	p, c := newPoller(f, b("o", 1))
	ctx := context.Background()
	p.Poll(ctx)
	if f.calls != 1 {
		t.Fatalf("calls = %d", f.calls)
	}
	c.add(16 * time.Minute)
	p.Poll(ctx)
	if _, err := p.RefreshItem(ctx, "o/1", "A"); !errors.Is(err, ErrPaused) {
		t.Fatalf("err = %v, want ErrPaused", err)
	}
	if f.calls != 1 {
		t.Fatalf("calls while paused: %d", f.calls)
	}
	f.remaining = 4000
	c.add(25 * time.Minute) // past resetAt
	p.Poll(ctx)
	if f.calls != 2 {
		t.Fatalf("calls after reset = %d", f.calls)
	}
}

func TestPollReportsChangedAndRemoved(t *testing.T) {
	f := newFake()
	f.pages["o/1"] = [][]obj{{node("A", 1, "OPEN", "Ready", time.Time{}, "x"), node("B", 2, "OPEN", "Ready", time.Time{}, "y")}}
	p, c := newPoller(f, b("o", 1))
	ch, cancel := p.Subscribe()
	defer cancel()
	ctx := context.Background()
	p.Poll(ctx)
	recv(t, ch)
	c.add(16 * time.Minute)
	p.Poll(ctx) // same data: no change
	select {
	case x := <-ch:
		t.Fatalf("unexpected change %+v", x)
	default:
	}
	f.pages["o/1"] = [][]obj{{node("A", 1, "OPEN", "Done", time.Time{}, "x")}}
	c.add(16 * time.Minute)
	p.Poll(ctx)
	x := recv(t, ch)
	if len(x.Items) != 1 || x.Items[0].ID != "A" || len(x.Removed) != 1 || x.Removed[0] != "B" {
		t.Fatalf("change = %+v", x)
	}
}

func recv(t *testing.T, ch <-chan Change) Change {
	t.Helper()
	select {
	case x := <-ch:
		return x
	case <-time.After(2 * time.Second):
		t.Fatal("no change delivered")
	}
	return Change{}
}

func TestDiscoverIgnore(t *testing.T) {
	dir := t.TempDir()
	roots := paths.Roots{GitRepos: filepath.Join(dir, "repos"), ConfigDir: filepath.Join(dir, "cfg")}
	writeFile(t, filepath.Join(roots.GitRepos, "alpha", "tools", "loop.conf"), "OWNER=acme\nPROJECT_NUM=16\n")
	writeFile(t, filepath.Join(roots.GitRepos, "atlas", "tools", "loop.conf"), "OWNER=other\nPROJECT_NUM=1\n")
	writeFile(t, filepath.Join(roots.ConfigDir, "tyson", "ignore.conf"), "# no\natlas\n")
	writeFile(t, filepath.Join(roots.ConfigDir, "tyson", "boards.conf"), "other/1\n")
	var keys []string
	for _, x := range Discover(roots, func(string, ...any) {}) {
		keys = append(keys, x.Key())
	}
	// atlas's loop.conf board is skipped, but its boards.conf line still adds it.
	if got := strings.Join(keys, " "); got != "acme/16 other/1" {
		t.Fatalf("boards = %s", got)
	}
	writeFile(t, filepath.Join(roots.ConfigDir, "tyson", "boards.conf"), "")
	keys = nil
	for _, x := range Discover(roots, func(string, ...any) {}) {
		keys = append(keys, x.Key())
	}
	if got := strings.Join(keys, " "); got != "acme/16" {
		t.Fatalf("boards without boards.conf line = %s", got)
	}
}
