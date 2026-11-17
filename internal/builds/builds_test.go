package builds

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"
)

type fake struct {
	mu    sync.Mutex
	resp  map[string]string
	err   error
	calls map[string]int
}

func newFake() *fake { return &fake{resp: map[string]string{}, calls: map[string]int{}} }

func (f *fake) Run(_ context.Context, args ...string) ([]byte, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	path := args[1]
	f.calls[path]++
	if f.err != nil {
		return nil, f.err
	}
	s, ok := f.resp[path]
	if !ok {
		return nil, fmt.Errorf("no canned response for %s", path)
	}
	return []byte(s), nil
}

func (f *fake) set(path, body string) { f.mu.Lock(); f.resp[path] = body; f.mu.Unlock() }
func (f *fake) n(path string) int     { f.mu.Lock(); defer f.mu.Unlock(); return f.calls[path] }

const (
	reposPath   = "orgs/o/repos?per_page=100"
	runnersPath = "orgs/o/actions/runners?per_page=100"
	runsA       = "repos/o/a/actions/runs?per_page=20"
)

func jobsPath(repo string, id int) string {
	return fmt.Sprintf("repos/o/%s/actions/runs/%d/jobs", repo, id)
}

func run(id int, status, concl, upd string) string {
	return fmt.Sprintf(`{"id":%d,"name":"CI","display_title":"t%d","head_branch":"main","event":"push","status":%q,"conclusion":%q,"html_url":"u%d","created_at":%q,"run_started_at":%q,"updated_at":%q}`,
		id, id, status, concl, id, upd, upd, upd)
}

func runs(rs ...string) string { return `{"workflow_runs":[` + strings.Join(rs, ",") + `]}` }

func setup() (*fake, *Poller, *time.Time) {
	f := newFake()
	f.set(reposPath, `[{"name":"a","archived":false},{"name":"old","archived":true}]`)
	f.set(runnersPath, `{"runners":[{"name":"runner2","status":"offline","busy":false},{"name":"fw","status":"online","busy":true}]}`)
	f.set(runsA, runs())
	now := time.Date(2026, 11, 16, 12, 0, 0, 0, time.UTC)
	return f, New(f, func() time.Time { return now }, []string{"o"}), &now
}

func TestStateMapping(t *testing.T) {
	cases := []struct{ status, concl, want string }{
		{"in_progress", "", "running"},
		{"queued", "", "queued"}, {"waiting", "", "queued"}, {"pending", "", "queued"}, {"requested", "", "queued"},
		{"completed", "success", "ok"},
		{"completed", "failure", "failed"}, {"completed", "timed_out", "failed"}, {"completed", "startup_failure", "failed"},
		{"completed", "cancelled", "stopped"}, {"completed", "skipped", "stopped"}, {"completed", "neutral", "stopped"},
		{"completed", "", "stopped"},
	}
	for _, c := range cases {
		if got := State(c.status, c.concl); got != c.want {
			t.Errorf("State(%s,%s)=%s want %s", c.status, c.concl, got, c.want)
		}
	}
}

func TestSplitOrderCapRunnersAndArchived(t *testing.T) {
	f, p, _ := setup()
	var rs []string
	for i := 1; i <= 25; i++ { // 25 completed, ids 1..25, later id = later update
		rs = append(rs, run(i, "completed", "success", fmt.Sprintf("2026-11-16T10:%02d:00Z", i)))
		f.set(jobsPath("a", i), `{"jobs":[]}`)
	}
	rs = append(rs, run(100, "queued", "", "2026-11-16T11:00:00Z"), run(101, "in_progress", "", "2026-11-16T11:05:00Z"))
	f.set(runsA, runs(rs...))
	f.set(jobsPath("a", 101), `{"jobs":[{"runner_name":""},{"runner_name":"fw"}]}`)
	p.Poll(context.Background())
	s := p.Snapshot()
	if s.Err != "" || s.At == 0 {
		t.Fatalf("err=%q at=%d", s.Err, s.At)
	}
	if len(s.Active) != 2 || s.Active[0].ID != 101 || s.Active[1].ID != 100 {
		t.Fatalf("active %+v", s.Active)
	}
	if s.Active[0].State != "running" || s.Active[0].Runner != "fw" || s.Active[1].State != "queued" {
		t.Fatalf("active %+v", s.Active)
	}
	if len(s.History) != 20 || s.History[0].ID != 25 || s.History[19].ID != 6 {
		t.Fatalf("history len %d first %d", len(s.History), s.History[0].ID)
	}
	if len(s.Runners) != 2 || s.Runners[0].Name != "fw" || !s.Runners[0].Online || !s.Runners[0].Busy || s.Runners[1].Name != "runner2" || s.Runners[1].Online || s.Runners[1].Busy {
		t.Fatalf("runners %+v", s.Runners)
	}
	if f.n("repos/o/old/actions/runs?per_page=20") != 0 {
		t.Fatal("archived repo polled")
	}
	if f.n(jobsPath("a", 3)) != 0 {
		t.Fatal("jobs fetched for a run outside history")
	}
	r := s.Active[0]
	if r.Repo != "a" || r.Org != "o" || r.Workflow != "CI" || r.Title != "t101" || r.Branch != "main" || r.URL != "u101" || r.Updated == 0 {
		t.Fatalf("fields %+v", r)
	}
}

func TestRunnerNameFetchedWhileRunningThenCached(t *testing.T) {
	f, p, _ := setup()
	ctx := context.Background()
	f.set(runsA, runs(run(7, "in_progress", "", "2026-11-16T11:00:00Z")))
	f.set(jobsPath("a", 7), `{"jobs":[{"runner_name":""}]}`)
	p.Poll(ctx)
	p.Poll(ctx)
	if f.n(jobsPath("a", 7)) != 2 {
		t.Fatalf("running run: %d job calls, want 2", f.n(jobsPath("a", 7)))
	}
	f.set(jobsPath("a", 7), `{"jobs":[{"runner_name":"runner2"}]}`)
	p.Poll(ctx)
	if got := p.Snapshot().Active[0].Runner; got != "runner2" {
		t.Fatalf("runner %q", got)
	}
	f.set(runsA, runs(run(7, "completed", "success", "2026-11-16T11:10:00Z")))
	p.Poll(ctx) // first seen completed: one more fetch
	p.Poll(ctx)
	p.Poll(ctx)
	if f.n(jobsPath("a", 7)) != 4 {
		t.Fatalf("%d job calls, want 4", f.n(jobsPath("a", 7)))
	}
	if got := p.Snapshot().History[0].Runner; got != "runner2" {
		t.Fatalf("history runner %q", got)
	}
}

func TestRepoRefreshInterval(t *testing.T) {
	f, p, now := setup()
	ctx := context.Background()
	p.Poll(ctx)
	f.set(reposPath, `[{"name":"a"},{"name":"b"}]`)
	f.set("repos/o/b/actions/runs?per_page=20", runs(run(9, "queued", "", "2026-11-16T11:00:00Z")))
	*now = now.Add(9 * time.Minute)
	p.Poll(ctx)
	if len(p.Snapshot().Active) != 0 || f.n(reposPath) != 1 {
		t.Fatal("repo list refreshed too early")
	}
	*now = now.Add(2 * time.Minute)
	p.Poll(ctx)
	s := p.Snapshot()
	if f.n(reposPath) != 2 || len(s.Active) != 1 || s.Active[0].Repo != "b" {
		t.Fatalf("calls=%d active=%+v", f.n(reposPath), s.Active)
	}
}

func TestErrorKeepsDataThenClears(t *testing.T) {
	f, p, _ := setup()
	ctx := context.Background()
	f.set(runsA, runs(run(1, "queued", "", "2026-11-16T11:00:00Z")))
	p.Poll(ctx)
	f.mu.Lock()
	f.err = errors.New("boom\nsecond line")
	f.mu.Unlock()
	p.Poll(ctx)
	s := p.Snapshot()
	if s.Err != "gh: boom" || len(s.Active) != 1 || len(s.Runners) != 2 {
		t.Fatalf("%+v", s)
	}
	if p.delay() != time.Minute { // one failure: 60 s
		t.Fatalf("delay %v", p.delay())
	}
	p.Poll(ctx)
	p.Poll(ctx)
	p.Poll(ctx)
	p.Poll(ctx)
	p.Poll(ctx)
	if p.delay() != 5*time.Minute {
		t.Fatalf("delay %v", p.delay())
	}
	f.mu.Lock()
	f.err = nil
	f.mu.Unlock()
	p.Poll(ctx)
	if s := p.Snapshot(); s.Err != "" || p.delay() != 10*time.Second {
		t.Fatalf("err %q delay %v", s.Err, p.delay())
	}
}

func TestSubscribeOnChangeOnly(t *testing.T) {
	f, p, now := setup()
	ctx := context.Background()
	ch, cancel := p.Subscribe()
	defer cancel()
	recv := func() bool {
		select {
		case <-ch:
			return true
		default:
			return false
		}
	}
	f.set(runsA, runs(run(1, "queued", "", "2026-11-16T11:00:00Z")))
	p.Poll(ctx)
	if !recv() {
		t.Fatal("no signal on first data")
	}
	*now = now.Add(time.Second) // At moves, content does not
	p.Poll(ctx)
	if recv() {
		t.Fatal("signal on identical poll")
	}
	f.set(runsA, runs(run(1, "in_progress", "", "2026-11-16T11:01:00Z")))
	f.set(jobsPath("a", 1), `{"jobs":[]}`)
	p.Poll(ctx)
	if !recv() {
		t.Fatal("no signal on change")
	}
	f.mu.Lock()
	f.err = errors.New("x")
	f.mu.Unlock()
	p.Poll(ctx)
	if !recv() {
		t.Fatal("no signal when Err appears")
	}
}

func TestSnapshotIsACopy(t *testing.T) {
	f, p, _ := setup()
	f.set(runsA, runs(run(1, "queued", "", "2026-11-16T11:00:00Z")))
	p.Poll(context.Background())
	s := p.Snapshot()
	s.Active[0].Title = "changed"
	if p.Snapshot().Active[0].Title == "changed" {
		t.Fatal("snapshot shares memory")
	}
}
