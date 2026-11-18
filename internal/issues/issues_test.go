package issues

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/ezjones/tyson-loop/internal/model"
)

// fake is a Runner that counts calls and answers from a map keyed by the
// joined args. A missing key answers with err.
type fake struct {
	mu    sync.Mutex
	calls []string
	out   map[string]string
	err   error
}

func newFake() *fake { return &fake{out: map[string]string{}} }

func (f *fake) Run(_ context.Context, args ...string) ([]byte, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	k := strings.Join(args, " ")
	f.calls = append(f.calls, k)
	if f.err != nil {
		return nil, f.err
	}
	if s, ok := f.out[k]; ok {
		return []byte(s), nil
	}
	return nil, errors.New("no fixture for " + k)
}

func (f *fake) n() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.calls)
}

type clock struct{ t time.Time }

func (c *clock) now() time.Time      { return c.t }
func (c *clock) add(d time.Duration) { c.t = c.t.Add(d) }
func newClock() *clock               { return &clock{time.Date(2026, 11, 14, 12, 0, 0, 0, time.UTC)} }
func viewKey(repo string, n int) string {
	return fmt.Sprintf("issue view %d -R own/%s --json title,url,state,labels,body,comments,projectItems", n, repo)
}
func listKey(repo string) string {
	return fmt.Sprintf("issue list -R own/%s --label waiting-on-you --state open --json number", repo)
}

const full = `{"title":"Shimmer: Task 3: glow","url":"https://example.invalid/own/shimmer/issues/3","state":"OPEN",
"labels":[{"name":"bug"},{"name":"shimmer"},{"name":"other"}],
"body":"**Make** the \u0060glow\u0060 pulse. Then more text.\n\n- [ ] first\n- [x] second\n  - [X] third\nnot a box\n",
"comments":[{"createdAt":"2026-11-13T10:00:00Z","author":{"login":"old"},"body":"older"},
{"createdAt":"2026-11-14T09:30:00Z","author":{"login":"ez"},"body":"%s"}],
"projectItems":[{"status":{"name":"In progress","optionId":"abc"},"title":"Shimmer"}]}`

func TestSummaryFields(t *testing.T) {
	f := newFake()
	long := strings.Repeat("é", 250)
	f.out[viewKey("shimmer", 3)] = fmt.Sprintf(full, long)
	c := NewCache(f, newClock().now, "")
	is, err := c.Summary(context.Background(), "own", "shimmer", 3)
	if err != nil {
		t.Fatal(err)
	}
	if is.Ref != "shimmer#3" || is.Title != "Shimmer: Task 3: glow" || is.URL == "" || is.Status != "In progress" {
		t.Fatalf("basic fields: %+v", is)
	}
	if is.Plan != "shimmer" {
		t.Fatalf("plan %q", is.Plan)
	}
	if len(is.Labels) != 3 {
		t.Fatalf("labels %v", is.Labels)
	}
	want := []model.Criterion{{Done: false, Text: "first"}, {Done: true, Text: "second"}, {Done: true, Text: "third"}}
	if fmt.Sprint(is.Accept) != fmt.Sprint(want) {
		t.Fatalf("accept %v", is.Accept)
	}
	if is.Last.When != "2026-11-14T09:30:00Z" || is.Last.Who != "ez" || []rune(is.Last.Text) == nil || len([]rune(is.Last.Text)) != 200 {
		t.Fatalf("last %+v", is.Last)
	}
	if is.Desc != "Make the glow pulse." {
		t.Fatalf("desc %q", is.Desc)
	}
}

func TestDescRules(t *testing.T) {
	if got := desc("first line\nsecond"); got != "first line" {
		t.Fatal(got)
	}
	if got := desc("a.\nb"); got != "a." {
		t.Fatal(got)
	}
	if got := desc(strings.Repeat("x", 300)); len([]rune(got)) != 160 {
		t.Fatal(len(got))
	}
}

func TestNoProjectScope(t *testing.T) {
	f := newFake()
	f.out[viewKey("shimmer", 4)] = `{"title":"t","url":"u","state":"OPEN","labels":[],"body":"","comments":[],"projectItems":[]}`
	c := NewCache(f, newClock().now, "")
	is, err := c.Summary(context.Background(), "own", "shimmer", 4)
	if err != nil || is.Status != "" || is.Plan != "" || is.Last.When != "" {
		t.Fatalf("%+v %v", is, err)
	}
}

func TestCacheHit(t *testing.T) {
	f := newFake()
	f.out[viewKey("shimmer", 3)] = fmt.Sprintf(full, "x")
	ck := newClock()
	c := NewCache(f, ck.now, "")
	for i := 0; i < 3; i++ {
		if _, err := c.Summary(context.Background(), "own", "shimmer", 3); err != nil {
			t.Fatal(err)
		}
	}
	if f.n() != 1 {
		t.Fatalf("calls %d", f.n())
	}
	ck.add(5*time.Minute + time.Second)
	if _, err := c.Summary(context.Background(), "own", "shimmer", 3); err != nil || f.n() != 2 {
		t.Fatalf("after ttl: calls %d err %v", f.n(), err)
	}
}

func TestClosedPersists(t *testing.T) {
	f := newFake()
	f.out[viewKey("shimmer", 5)] = strings.Replace(fmt.Sprintf(full, "x"), `"OPEN"`, `"CLOSED"`, 1)
	p := filepath.Join(t.TempDir(), "sub", "closed.json")
	ck := newClock()
	c := NewCache(f, ck.now, p)
	if _, err := c.Summary(context.Background(), "own", "shimmer", 5); err != nil {
		t.Fatal(err)
	}
	fi, err := os.Stat(p)
	if err != nil || fi.Mode().Perm() != 0o600 {
		t.Fatalf("persist file: %v %v", fi, err)
	}
	ck.add(24 * time.Hour)
	if _, err := c.Summary(context.Background(), "own", "shimmer", 5); err != nil || f.n() != 1 {
		t.Fatalf("no TTL: calls %d err %v", f.n(), err)
	}
	// A new cache reads the file, with no gh call.
	f2 := newFake()
	c2 := NewCache(f2, ck.now, p)
	is, err := c2.Summary(context.Background(), "own", "shimmer", 5)
	if err != nil || f2.n() != 0 || is.Ref != "shimmer#5" {
		t.Fatalf("reload: %+v calls %d err %v", is, f2.n(), err)
	}
	// Garbled file is tolerated.
	if err := os.WriteFile(p, []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	f3 := newFake()
	f3.out[viewKey("shimmer", 5)] = fmt.Sprintf(full, "x")
	c3 := NewCache(f3, ck.now, p)
	if _, err := c3.Summary(context.Background(), "own", "shimmer", 5); err != nil || f3.n() != 1 {
		t.Fatalf("garbled: calls %d err %v", f3.n(), err)
	}
	// Missing file too.
	NewCache(f3, ck.now, filepath.Join(t.TempDir(), "none.json"))
}

func TestBudget(t *testing.T) {
	f := newFake()
	for n := 1; n <= 21; n++ {
		f.out[viewKey("shimmer", n)] = fmt.Sprintf(full, "x")
	}
	ck := newClock()
	c := NewCache(f, ck.now, "")
	for n := 1; n <= 20; n++ {
		if _, err := c.Summary(context.Background(), "own", "shimmer", n); err != nil {
			t.Fatal(err)
		}
	}
	_, err := c.Summary(context.Background(), "own", "shimmer", 21)
	if !errors.Is(err, ErrBudget) || f.n() != 20 {
		t.Fatalf("21st: err %v calls %d", err, f.n())
	}
	// A minute later the window has emptied.
	ck.add(61 * time.Second)
	if _, err := c.Summary(context.Background(), "own", "shimmer", 21); err != nil || f.n() != 21 {
		t.Fatalf("after a minute: err %v calls %d", err, f.n())
	}
}

func TestBudgetServesStale(t *testing.T) {
	f := newFake()
	for n := 1; n <= 25; n++ {
		f.out[viewKey("shimmer", n)] = fmt.Sprintf(full, "x")
	}
	ck := newClock()
	c := NewCache(f, ck.now, "")
	if _, err := c.Summary(context.Background(), "own", "shimmer", 1); err != nil {
		t.Fatal(err)
	}
	ck.add(5*time.Minute + time.Second) // 1 is stale now
	for n := 2; n <= 20; n++ {
		if _, err := c.Summary(context.Background(), "own", "shimmer", n); err != nil {
			t.Fatal(err)
		}
	}
	// 20 calls inside the minute? call 1 is older than a minute, so one slot is free.
	if _, err := c.Summary(context.Background(), "own", "shimmer", 21); err != nil {
		t.Fatal(err)
	}
	is, err := c.Summary(context.Background(), "own", "shimmer", 1)
	if err != nil || is.Ref != "shimmer#1" || f.n() != 21 {
		t.Fatalf("stale: %+v %v calls %d", is, err, f.n())
	}
}

func TestBackoffKeepsLastGood(t *testing.T) {
	f := newFake()
	f.out[viewKey("shimmer", 3)] = fmt.Sprintf(full, "x")
	ck := newClock()
	c := NewCache(f, ck.now, "")
	good, err := c.Summary(context.Background(), "own", "shimmer", 3)
	if err != nil {
		t.Fatal(err)
	}
	f.err = errors.New("boom")
	ck.add(6 * time.Minute)
	got, err := c.Summary(context.Background(), "own", "shimmer", 3)
	if err != nil || got.Title != good.Title || f.n() != 2 {
		t.Fatalf("first failure: %v calls %d", err, f.n())
	}
	ck.add(30 * time.Second) // inside the 1 min backoff
	if _, err := c.Summary(context.Background(), "own", "shimmer", 3); err != nil || f.n() != 2 {
		t.Fatalf("in backoff: %v calls %d", err, f.n())
	}
	ck.add(31 * time.Second) // backoff over; fails again, now 2 min
	if _, err := c.Summary(context.Background(), "own", "shimmer", 3); err != nil || f.n() != 3 {
		t.Fatalf("second failure: %v calls %d", err, f.n())
	}
	ck.add(90 * time.Second)
	c.Summary(context.Background(), "own", "shimmer", 3)
	if f.n() != 3 {
		t.Fatalf("2 min backoff not held: calls %d", f.n())
	}
	f.err = nil
	ck.add(31 * time.Second)
	if _, err := c.Summary(context.Background(), "own", "shimmer", 3); err != nil || f.n() != 4 {
		t.Fatalf("recovery: %v calls %d", err, f.n())
	}
	// No last good value: the error is reported.
	f.err = errors.New("boom")
	if _, err := c.Summary(context.Background(), "own", "shimmer", 9); err == nil {
		t.Fatal("want error with nothing cached")
	}
	// Backoff caps at 15 minutes.
	if d := backoffFor(10); d != 15*time.Minute {
		t.Fatal(d)
	}
}

func TestWaitingItems(t *testing.T) {
	f := newFake()
	f.out[listKey("shimmer")] = `[{"number":7},{"number":12}]`
	f.out[listKey("quiet")] = `[]`
	c := NewCache(f, newClock().now, "")
	got, err := c.Waiting(context.Background(), "own", "shimmer")
	if err != nil || fmt.Sprint(got) != "[shimmer#7 shimmer#12]" {
		t.Fatalf("%v %v", got, err)
	}
	if _, err := c.Waiting(context.Background(), "own", "shimmer"); err != nil || f.n() != 1 {
		t.Fatalf("cache: calls %d", f.n())
	}
	got, err = c.Waiting(context.Background(), "own", "quiet")
	if err != nil || got == nil || len(got) != 0 {
		t.Fatalf("empty: %#v %v", got, err)
	}
}

func progKey(plan string) string {
	return fmt.Sprintf("issue list -R own/shimmer --label %s --state all --json number,state,title --limit 1000", plan)
}

const progRows = `[
{"number":1,"state":"CLOSED","title":"Shimmer: Task 1: a"},
{"number":2,"state":"CLOSED","title":"Shimmer: Task 2: b"},
{"number":3,"state":"CLOSED","title":"Shimmer: Task 3: c"},
{"number":4,"state":"OPEN","title":"Shimmer: Task 4: d"},
{"number":5,"state":"OPEN","title":"Shimmer: Task 5: e"},
{"number":6,"state":"OPEN","title":"Shimmer: tracking issue"}]`

func TestProgressCountsTasksOnly(t *testing.T) {
	f := newFake()
	f.out[progKey("m3-kit")] = progRows
	c := NewCache(f, newClock().now, "")
	got, err := c.Progress(context.Background(), "own", "shimmer", "m3-kit")
	want := model.Progress{Plan: "m3-kit", Done: 3, Total: 5}
	if err != nil || got != want {
		t.Fatalf("got %+v %v, want %+v", got, err, want)
	}
}

func TestProgressCached(t *testing.T) {
	f := newFake()
	f.out[progKey("m3-kit")] = progRows
	ck := newClock()
	c := NewCache(f, ck.now, "")
	c.Progress(context.Background(), "own", "shimmer", "m3-kit")
	ck.add(time.Minute)
	if _, err := c.Progress(context.Background(), "own", "shimmer", "m3-kit"); err != nil || f.n() != 1 {
		t.Fatalf("within ttl: %v calls %d", err, f.n())
	}
	ck.add(5 * time.Minute)
	c.Progress(context.Background(), "own", "shimmer", "m3-kit")
	if f.n() != 2 {
		t.Fatalf("after ttl: calls %d", f.n())
	}
}

func TestProgressKeepsLastOnError(t *testing.T) {
	f := newFake()
	f.out[progKey("m3-kit")] = progRows
	ck := newClock()
	c := NewCache(f, ck.now, "")
	good, _ := c.Progress(context.Background(), "own", "shimmer", "m3-kit")
	f.err = errors.New("boom")
	ck.add(6 * time.Minute)
	got, err := c.Progress(context.Background(), "own", "shimmer", "m3-kit")
	if err != nil || got != good || f.n() != 2 {
		t.Fatalf("got %+v %v calls %d", got, err, f.n())
	}
	if _, err := c.Progress(context.Background(), "own", "shimmer", "other"); err == nil {
		t.Fatal("want error with nothing cached")
	}
}

func needKey(repo string) string {
	return fmt.Sprintf("issue list -R own/%s --label waiting-on-you --state open --json number,title,url,updatedAt", repo)
}

func TestWaitingIssuesArgvAndRows(t *testing.T) {
	f := newFake()
	f.out[needKey("shimmer")] = `[{"number":7,"title":"Pick","url":"https://x/7","updatedAt":"2026-11-14T10:00:00Z"}]`
	c := NewCache(f, newClock().now, "")
	got, err := c.WaitingIssues(context.Background(), "own", "shimmer")
	want := []NeedIssue{{Number: 7, Title: "Pick", URL: "https://x/7", UpdatedAt: "2026-11-14T10:00:00Z"}}
	if err != nil || fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("%v %v", got, err)
	}
	if len(f.calls) != 1 || f.calls[0] != needKey("shimmer") {
		t.Fatalf("argv %q", f.calls)
	}
	c.WaitingIssues(context.Background(), "own", "shimmer")
	if f.n() != 1 {
		t.Fatalf("cache: calls %d", f.n())
	}
}

func TestWaitingIssuesClosedGoneAfterExpiry(t *testing.T) {
	f := newFake()
	clk := newClock()
	f.out[needKey("shimmer")] = `[{"number":7,"title":"a","url":"u","updatedAt":"t"}]`
	c := NewCache(f, clk.now, "")
	c.WaitingIssues(context.Background(), "own", "shimmer")
	f.out[needKey("shimmer")] = `[]`
	if got, _ := c.WaitingIssues(context.Background(), "own", "shimmer"); len(got) != 1 {
		t.Fatalf("fresh cache must hold: %v", got)
	}
	clk.add(ttl + time.Second)
	got, err := c.WaitingIssues(context.Background(), "own", "shimmer")
	if err != nil || got == nil || len(got) != 0 {
		t.Fatalf("closed issue must be gone: %#v %v", got, err)
	}
}

func TestWaitingIssuesStaleOnFailure(t *testing.T) {
	f := newFake()
	clk := newClock()
	f.out[needKey("shimmer")] = `[{"number":7,"title":"a","url":"u","updatedAt":"t"}]`
	c := NewCache(f, clk.now, "")
	c.WaitingIssues(context.Background(), "own", "shimmer")
	clk.add(ttl + time.Second)
	f.err = errors.New("boom")
	got, err := c.WaitingIssues(context.Background(), "own", "shimmer")
	if err != nil || len(got) != 1 {
		t.Fatalf("stale: %v %v", got, err)
	}
	if _, err := NewCache(f, clk.now, "").WaitingIssues(context.Background(), "own", "other"); err == nil {
		t.Fatal("cold failure must error")
	}
}
