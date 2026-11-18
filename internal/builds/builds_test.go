package builds

import (
	"context"
	"encoding/json"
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

const jobsReply = `{"total_count":1,"jobs":[{"id":901,"name":"build","status":"completed","conclusion":"failure","started_at":"2026-11-16T11:00:05Z","completed_at":"2026-11-16T11:03:00Z","runner_name":"fw","steps":[
{"number":1,"name":"Set up job","status":"completed","conclusion":"success","started_at":"2026-11-16T11:00:06Z","completed_at":"2026-11-16T11:00:08Z"},
{"number":2,"name":"Test","status":"completed","conclusion":"failure","started_at":"2026-11-16T11:00:08Z","completed_at":"2026-11-16T11:03:00Z"}]}]}`

func TestJobsParsed(t *testing.T) {
	f, p, _ := setup()
	f.set(runsA, runs(run(7, "completed", "failure", "2026-11-16T11:10:00Z")))
	f.set(jobsPath("a", 7), jobsReply)
	p.Poll(context.Background())
	js, ok := p.Jobs(7)
	if !ok || len(js) != 1 {
		t.Fatalf("jobs %+v ok=%v", js, ok)
	}
	j := js[0]
	if j.Name != "build" || j.Status != "completed" || j.Conclusion != "failure" || j.Runner != "fw" ||
		j.StartedAt != "2026-11-16T11:00:05Z" || j.CompletedAt != "2026-11-16T11:03:00Z" || len(j.Steps) != 2 {
		t.Fatalf("job %+v", j)
	}
	s := j.Steps[1]
	if s.Number != 2 || s.Name != "Test" || s.Conclusion != "failure" || s.StartedAt != "2026-11-16T11:00:08Z" || s.CompletedAt != "2026-11-16T11:03:00Z" {
		t.Fatalf("step %+v", s)
	}
	b, _ := json.Marshal(j)
	for _, k := range []string{`"startedAt"`, `"completedAt"`, `"runner"`, `"steps"`, `"number"`} {
		if !strings.Contains(string(b), k) {
			t.Fatalf("json lacks %s: %s", k, b)
		}
	}
	if _, ok := p.Jobs(12345); ok {
		t.Fatal("unknown run reported known")
	}
}

func TestJobsRefetchedWhileRunningNotAfterCompletion(t *testing.T) {
	f, p, _ := setup()
	ctx := context.Background()
	f.set(runsA, runs(run(7, "in_progress", "", "2026-11-16T11:00:00Z")))
	f.set(jobsPath("a", 7), `{"jobs":[{"name":"build","status":"in_progress","steps":[{"number":1,"name":"a","status":"in_progress"}]}]}`)
	p.Poll(ctx)
	p.Poll(ctx)
	if f.n(jobsPath("a", 7)) != 2 {
		t.Fatalf("%d job calls while running, want 2", f.n(jobsPath("a", 7)))
	}
	f.set(jobsPath("a", 7), jobsReply)
	f.set(runsA, runs(run(7, "completed", "failure", "2026-11-16T11:10:00Z")))
	p.Poll(ctx)
	p.Poll(ctx)
	p.Poll(ctx)
	if f.n(jobsPath("a", 7)) != 3 {
		t.Fatalf("%d job calls, want 3 (one on completion)", f.n(jobsPath("a", 7)))
	}
	js, ok := p.Jobs(7)
	if !ok || len(js) != 1 || js[0].Conclusion != "failure" {
		t.Fatalf("jobs after completion %+v", js)
	}
}

func TestQueuedRunKnownWithoutJobs(t *testing.T) {
	f, p, _ := setup()
	f.set(runsA, runs(run(8, "queued", "", "2026-11-16T11:00:00Z")))
	p.Poll(context.Background())
	js, ok := p.Jobs(8)
	if !ok || len(js) != 0 {
		t.Fatalf("%+v %v", js, ok)
	}
}

func TestPerWorkflowCap(t *testing.T) {
	f, p, _ := setup()
	var rs []string
	for i := 1; i <= 15; i++ {
		rs = append(rs, run(i, "completed", "success", fmt.Sprintf("2026-11-16T10:%02d:00Z", i)))
		f.set(jobsPath("a", i), `{"jobs":[]}`)
	}
	f.set(runsA, runs(rs...))
	p.Poll(context.Background())
	got := p.Runs("a", "CI")
	if len(got) != 10 || got[0].ID != 15 || got[9].ID != 6 {
		t.Fatalf("runs %d first %d", len(got), got[0].ID)
	}
	if len(p.Runs("a", "Other")) != 0 || len(p.Runs("zz", "CI")) != 0 {
		t.Fatal("other workflow or repo not empty")
	}
	if len(p.Snapshot().History) != 15 {
		t.Fatalf("history %d", len(p.Snapshot().History))
	}
	// kept across polls even when the next reply no longer lists them
	f.set(runsA, runs(run(16, "completed", "success", "2026-11-16T10:16:00Z")))
	f.set(jobsPath("a", 16), `{"jobs":[]}`)
	p.Poll(context.Background())
	got = p.Runs("a", "CI")
	if len(got) != 10 || got[0].ID != 16 || got[9].ID != 7 {
		t.Fatalf("after: %d first %d last %d", len(got), got[0].ID, got[len(got)-1].ID)
	}
}

func TestTotalCap(t *testing.T) {
	f, p, _ := setup()
	p.now = func() time.Time { return time.Date(2026, 11, 16, 12, 0, 0, 0, time.UTC) }
	// 25 repos x 10 runs = 250 completed, all in different repo+workflow slots
	var names []string
	for r := 0; r < 25; r++ {
		names = append(names, fmt.Sprintf(`{"name":"r%02d"}`, r))
	}
	f.set(reposPath, "["+strings.Join(names, ",")+"]")
	id := 1000
	for r := 0; r < 25; r++ {
		var rs []string
		for k := 0; k < 10; k++ {
			id++
			rs = append(rs, run(id, "completed", "success", fmt.Sprintf("2026-11-16T10:%02d:%02dZ", r, k)))
			f.set(jobsPath(fmt.Sprintf("r%02d", r), id), `{"jobs":[]}`)
		}
		f.set(fmt.Sprintf("repos/o/r%02d/actions/runs?per_page=20", r), runs(rs...))
	}
	p.Poll(context.Background())
	n := 0
	for r := 0; r < 25; r++ {
		n += len(p.Runs(fmt.Sprintf("r%02d", r), "CI"))
	}
	if n != 200 {
		t.Fatalf("total kept %d, want 200", n)
	}
	if len(p.Runs("r24", "CI")) != 10 || len(p.Runs("r00", "CI")) != 0 {
		t.Fatalf("oldest not dropped: r24=%d r00=%d", len(p.Runs("r24", "CI")), len(p.Runs("r00", "CI")))
	}
}

func TestRunsIncludesActiveOfSameWorkflow(t *testing.T) {
	f, p, _ := setup()
	f.set(runsA, runs(run(1, "completed", "success", "2026-11-16T10:00:00Z"), run(2, "queued", "", "2026-11-16T11:00:00Z")))
	f.set(jobsPath("a", 1), `{"jobs":[]}`)
	p.Poll(context.Background())
	got := p.Runs("a", "CI")
	if len(got) != 2 || got[0].ID != 2 || got[1].ID != 1 {
		t.Fatalf("%+v", got)
	}
}
