// Package builds polls GitHub Actions (through gh) for the runs and
// self-hosted runners of some orgs, and keeps the latest result as a Snapshot
// the hub serves.
package builds

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"reflect"
	"sort"
	"strings"
	"sync"
	"time"
)

// Run states, the derived Run.State values.
const (
	StateRunning = "running" // status in_progress
	StateQueued  = "queued"  // queued, waiting, pending, requested
	StateOK      = "ok"      // completed, success
	StateFailed  = "failed"  // completed: failure, timed_out, startup_failure
	StateStopped = "stopped" // any other completed run (cancelled, skipped, ...)
)

const (
	historyMax  = 20
	repoRefresh = 10 * time.Minute
	activeEvery = 10 * time.Second
	idleEvery   = 60 * time.Second
	maxBackoff  = 5 * time.Minute
	ghTimeout   = 20 * time.Second
	runsPerRepo = 20
	perWorkflow = 10  // completed runs kept per repo+workflow
	archiveMax  = 200 // completed runs kept in all
	errMaxLen   = 160
)

// Runner runs gh with args and returns stdout.
type Runner interface {
	Run(ctx context.Context, args ...string) ([]byte, error)
}

// GH runs the real gh with a 20 s timeout.
type GH struct{}

// Run implements Runner.
func (GH) Run(ctx context.Context, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, ghTimeout)
	defer cancel()
	return exec.CommandContext(ctx, "gh", args...).Output()
}

// Run is one workflow run. Times are unix milliseconds (0 when unknown).
type Run struct {
	ID         int64  `json:"id"`
	Org        string `json:"org"`
	Repo       string `json:"repo"`       // short name, e.g. "betaweb"
	Workflow   string `json:"workflow"`   // the workflow's name
	Title      string `json:"title"`      // display_title: commit or PR title
	Branch     string `json:"branch"`     // head_branch
	Event      string `json:"event"`      // push, pull_request, ...
	Status     string `json:"status"`     // queued, in_progress, waiting, pending, requested, completed
	Conclusion string `json:"conclusion"` // success, failure, cancelled, ... or "" while not completed
	State      string `json:"state"`      // derived: running, queued, ok, failed or stopped
	URL        string `json:"url"`        // html_url
	Runner     string `json:"runner"`     // name of the runner that took the job, "" if unknown
	Created    int64  `json:"created"`
	Started    int64  `json:"started"`
	Updated    int64  `json:"updated"`
}

// Job is one job of a workflow run; times are RFC 3339 as GitHub sends them.
type Job struct {
	Name        string    `json:"name"`
	Status      string    `json:"status"`
	Conclusion  string    `json:"conclusion"`
	StartedAt   string    `json:"startedAt"`
	CompletedAt string    `json:"completedAt"`
	Runner      string    `json:"runner"`
	Steps       []JobStep `json:"steps"`
}

// JobStep is one step of a Job.
type JobStep struct {
	Number      int    `json:"number"`
	Name        string `json:"name"`
	Status      string `json:"status"`
	Conclusion  string `json:"conclusion"`
	StartedAt   string `json:"startedAt"`
	CompletedAt string `json:"completedAt"`
}

// RunnerInfo is one self-hosted runner of an org.
type RunnerInfo struct {
	Name   string `json:"name"`
	Online bool   `json:"online"`
	Busy   bool   `json:"busy"`
	// Set from the switch config and state (see Controller); zero without one.
	Switch   bool   `json:"switch"`   // the hub can turn this runner on and off
	Draining bool   `json:"draining"` // Off asked while busy: stops when the job ends
	Want     string `json:"want"`     // "on", "off" or "" (nothing asked yet)
	Err      string `json:"err"`      // last switch problem, "" when fine
	Pending  bool   `json:"pending"`  // a switch command is running right now

	org string // the org it belongs to
}

// Snapshot is everything the panel shows.
type Snapshot struct {
	Active  []Run        `json:"active"`  // running and queued, newest first
	History []Run        `json:"history"` // last 20 completed, newest by Updated first
	Runners []RunnerInfo `json:"runners"` // sorted by name
	Err     string       `json:"err"`     // last poll error, "" when fine
	At      int64        `json:"at"`      // unix ms of the last good poll, 0 before the first
}

// State derives Run.State from status and conclusion.
func State(status, conclusion string) string {
	switch status {
	case "in_progress":
		return StateRunning
	case "queued", "waiting", "pending", "requested":
		return StateQueued
	case "completed":
		switch conclusion {
		case "success":
			return StateOK
		case "failure", "timed_out", "startup_failure":
			return StateFailed
		}
	}
	return StateStopped
}

type orgRepos struct {
	names []string
	at    time.Time
}

// Poller polls GitHub and holds the latest Snapshot. Safe for concurrent use.
type Poller struct {
	r    Runner
	now  func() time.Time
	orgs []string

	mu       sync.Mutex // guards everything below
	overlay  overlay
	lastSent Snapshot // last applied snapshot subscribers were told about
	soon     time.Duration
	soonSet  bool
	wake     chan struct{}
	snap     Snapshot
	repos    map[string]orgRepos
	names    map[int64]string // runner name by run id
	final    map[int64]bool   // run ids whose runner name is settled
	jobs     map[int64][]Job  // jobs by run id, fetched while running and once on completion
	archive  map[int64]Run    // completed runs kept per repo+workflow (perWorkflow, archiveMax)
	fails    int
	subs     map[int]chan struct{}
	nextSub  int
}

// New returns a Poller for orgs.
func New(r Runner, now func() time.Time, orgs []string) *Poller {
	pl := &Poller{
		r: r, now: now, orgs: orgs,
		snap:  Snapshot{Active: []Run{}, History: []Run{}, Runners: []RunnerInfo{}},
		repos: map[string]orgRepos{}, names: map[int64]string{}, final: map[int64]bool{},
		jobs: map[int64][]Job{}, archive: map[int64]Run{},
		subs: map[int]chan struct{}{}, wake: make(chan struct{}, 1),
	}
	pl.lastSent = clone(pl.snap)
	return pl
}

// overlay decorates the runners of a snapshot (the switch state) and gets a
// turn after every good poll.
type overlay interface {
	apply(runners []RunnerInfo)
	afterPoll(ctx context.Context, runners []RunnerInfo)
}

func (p *Poller) setOverlay(o overlay) {
	p.mu.Lock()
	p.overlay = o
	p.mu.Unlock()
}

// applied returns a copy of the raw snapshot with the overlay on. Caller holds p.mu.
func (p *Poller) applied() Snapshot {
	s := clone(p.snap)
	if p.overlay != nil {
		p.overlay.apply(s.Runners)
	}
	return s
}

// Touch tells subscribers if the applied snapshot changed (switch state moved).
func (p *Poller) Touch() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.signalIfChanged()
}

// PollSoon asks the Run loop to poll again in d instead of at its usual pace.
func (p *Poller) PollSoon(d time.Duration) {
	p.mu.Lock()
	p.soon, p.soonSet = d, true
	p.mu.Unlock()
	select {
	case p.wake <- struct{}{}:
	default:
	}
}

func (p *Poller) takeSoon() (time.Duration, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	d, ok := p.soon, p.soonSet
	p.soonSet = false
	return d, ok
}

// Fresh asks GitHub now for the runners of org (never the cached snapshot).
func (p *Poller) Fresh(ctx context.Context, org string) ([]RunnerInfo, error) {
	return p.runnersOf(ctx, org)
}

func (p *Poller) signalIfChanged() {
	cur := p.applied()
	cur.At = 0
	if reflect.DeepEqual(cur, p.lastSent) {
		return
	}
	p.lastSent = cur
	for _, ch := range p.subs {
		select {
		case ch <- struct{}{}:
		default:
		}
	}
}

// Snapshot returns a copy of the latest data.
func (p *Poller) Snapshot() Snapshot {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.applied()
}

func clone(s Snapshot) Snapshot {
	s.Active = append([]Run{}, s.Active...)
	s.History = append([]Run{}, s.History...)
	s.Runners = append([]RunnerInfo{}, s.Runners...)
	return s
}

// Subscribe returns a channel that gets a signal whenever the snapshot changes
// in content (a poll that finds the same data signals nothing), and a cancel
// func. Signals coalesce: the channel holds at most one.
func (p *Poller) Subscribe() (<-chan struct{}, func()) {
	p.mu.Lock()
	defer p.mu.Unlock()
	id := p.nextSub
	p.nextSub++
	ch := make(chan struct{}, 1)
	p.subs[id] = ch
	return ch, func() {
		p.mu.Lock()
		defer p.mu.Unlock()
		delete(p.subs, id)
	}
}

// Run polls until ctx ends: every 10 s while a run is active, else every 60 s;
// after an error it backs off (doubling, up to 5 min).
func (p *Poller) Run(ctx context.Context) {
	for {
		p.Poll(ctx)
		t := time.NewTimer(p.delay())
		for waiting := true; waiting; {
			select {
			case <-ctx.Done():
				t.Stop()
				return
			case <-p.wake:
				t.Stop()
				d, ok := p.takeSoon()
				if !ok {
					d = p.delay()
				}
				t = time.NewTimer(d)
			case <-t.C:
				waiting = false
			}
		}
	}
}

func (p *Poller) delay() time.Duration {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.fails > 0 {
		d := idleEvery
		for i := 1; i < p.fails && d < maxBackoff; i++ {
			d *= 2
		}
		if d > maxBackoff {
			d = maxBackoff
		}
		return d
	}
	if len(p.snap.Active) > 0 {
		return activeEvery
	}
	return idleEvery
}

// Poll does one polling iteration. On error the previous data stays and Err is set.
func (p *Poller) Poll(ctx context.Context) {
	next, err := p.fetch(ctx)
	p.mu.Lock()
	if err != nil {
		p.fails++
		p.snap.Err = errText(err)
	} else {
		p.fails = 0
		p.snap = next
	}
	p.signalIfChanged()
	o := p.overlay
	var raw []RunnerInfo
	if err == nil {
		raw = append(raw, p.snap.Runners...)
	}
	p.mu.Unlock()
	if o != nil && err == nil {
		o.afterPoll(ctx, raw)
	}
}

func errText(err error) string {
	msg := err.Error()
	var ee *exec.ExitError
	if errors.As(err, &ee) {
		msg = strings.TrimSpace(string(ee.Stderr))
		if msg == "" {
			msg = ee.Error()
		}
	}
	if i := strings.IndexByte(msg, '\n'); i >= 0 {
		msg = msg[:i]
	}
	if len(msg) > errMaxLen {
		msg = msg[:errMaxLen]
	}
	return "gh: " + strings.TrimPrefix(msg, "gh: ")
}

type apiRun struct {
	ID           int64  `json:"id"`
	Name         string `json:"name"`
	DisplayTitle string `json:"display_title"`
	HeadBranch   string `json:"head_branch"`
	Event        string `json:"event"`
	Status       string `json:"status"`
	Conclusion   string `json:"conclusion"`
	HTMLURL      string `json:"html_url"`
	CreatedAt    string `json:"created_at"`
	RunStartedAt string `json:"run_started_at"`
	UpdatedAt    string `json:"updated_at"`
}

func ms(s string) int64 {
	t, err := time.Parse(time.RFC3339, s)
	if err != nil {
		return 0
	}
	return t.UnixMilli()
}

func (p *Poller) get(ctx context.Context, path string, v any) error {
	b, err := p.r.Run(ctx, "api", path)
	if err != nil {
		return err
	}
	if err := json.Unmarshal(b, v); err != nil {
		return fmt.Errorf("%s: bad JSON: %v", path, err)
	}
	return nil
}

func (p *Poller) repoNames(ctx context.Context, org string) ([]string, error) {
	p.mu.Lock()
	cur, ok := p.repos[org]
	p.mu.Unlock()
	if ok && p.now().Sub(cur.at) < repoRefresh {
		return cur.names, nil
	}
	var list []struct {
		Name     string `json:"name"`
		Archived bool   `json:"archived"`
	}
	if err := p.get(ctx, "orgs/"+org+"/repos?per_page=100", &list); err != nil {
		return nil, err
	}
	var names []string
	for _, r := range list {
		if !r.Archived {
			names = append(names, r.Name)
		}
	}
	p.mu.Lock()
	p.repos[org] = orgRepos{names: names, at: p.now()}
	p.mu.Unlock()
	return names, nil
}

// fetchJobs reads the jobs of a run.
func (p *Poller) fetchJobs(ctx context.Context, org, repo string, id int64) ([]Job, error) {
	var resp struct {
		Jobs []struct {
			Name        string `json:"name"`
			Status      string `json:"status"`
			Conclusion  string `json:"conclusion"`
			StartedAt   string `json:"started_at"`
			CompletedAt string `json:"completed_at"`
			RunnerName  string `json:"runner_name"`
			Steps       []struct {
				Number      int    `json:"number"`
				Name        string `json:"name"`
				Status      string `json:"status"`
				Conclusion  string `json:"conclusion"`
				StartedAt   string `json:"started_at"`
				CompletedAt string `json:"completed_at"`
			} `json:"steps"`
		} `json:"jobs"`
	}
	if err := p.get(ctx, fmt.Sprintf("repos/%s/%s/actions/runs/%d/jobs", org, repo, id), &resp); err != nil {
		return nil, err
	}
	out := make([]Job, 0, len(resp.Jobs))
	for _, j := range resp.Jobs {
		job := Job{Name: j.Name, Status: j.Status, Conclusion: j.Conclusion, StartedAt: j.StartedAt,
			CompletedAt: j.CompletedAt, Runner: j.RunnerName, Steps: make([]JobStep, 0, len(j.Steps))}
		for _, s := range j.Steps {
			job.Steps = append(job.Steps, JobStep{Number: s.Number, Name: s.Name, Status: s.Status,
				Conclusion: s.Conclusion, StartedAt: s.StartedAt, CompletedAt: s.CompletedAt})
		}
		out = append(out, job)
	}
	return out, nil
}

func firstRunner(jobs []Job) string {
	for _, j := range jobs {
		if j.Runner != "" {
			return j.Runner
		}
	}
	return ""
}

// Jobs returns the jobs last read for run id. ok is false when the run is
// unknown; a known run that has no jobs read yet (queued) gives an empty list.
func (p *Poller) Jobs(id int64) ([]Job, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	known := false
	if _, ok := p.archive[id]; ok {
		known = true
	}
	for _, list := range [][]Run{p.snap.Active, p.snap.History} {
		for _, r := range list {
			if r.ID == id {
				known = true
			}
		}
	}
	if !known {
		return nil, false
	}
	out := make([]Job, 0, len(p.jobs[id]))
	for _, j := range p.jobs[id] {
		j.Steps = append([]JobStep{}, j.Steps...)
		out = append(out, j)
	}
	return out, true
}

// Runs returns the runs of one repo+workflow: the active ones and the kept
// completed ones (last 10), newest created first.
func (p *Poller) Runs(repo, workflow string) []Run {
	p.mu.Lock()
	defer p.mu.Unlock()
	out := []Run{}
	for _, r := range p.snap.Active {
		if r.Repo == repo && r.Workflow == workflow {
			out = append(out, r)
		}
	}
	for _, r := range p.archive {
		if r.Repo == repo && r.Workflow == workflow {
			out = append(out, r)
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Created != out[j].Created {
			return out[i].Created > out[j].Created
		}
		return out[i].ID > out[j].ID
	})
	return out
}

// keepArchive merges done into the archive and applies both caps. Caller holds p.mu.
func (p *Poller) keepArchive(done []Run) {
	for _, r := range done {
		p.archive[r.ID] = r
	}
	all := make([]Run, 0, len(p.archive))
	for _, r := range p.archive {
		all = append(all, r)
	}
	sort.Slice(all, func(i, j int) bool {
		if all[i].Updated != all[j].Updated {
			return all[i].Updated > all[j].Updated
		}
		return all[i].ID > all[j].ID
	})
	per := map[string]int{}
	kept := 0
	for _, r := range all {
		k := r.Org + "/" + r.Repo + "\x00" + r.Workflow
		if per[k] >= perWorkflow || kept >= archiveMax {
			delete(p.archive, r.ID)
			continue
		}
		per[k]++
		kept++
	}
}

func (p *Poller) runnersOf(ctx context.Context, org string) ([]RunnerInfo, error) {
	var rr struct {
		Runners []struct {
			Name   string `json:"name"`
			Status string `json:"status"`
			Busy   bool   `json:"busy"`
		} `json:"runners"`
	}
	if err := p.get(ctx, "orgs/"+org+"/actions/runners?per_page=100", &rr); err != nil {
		return nil, err
	}
	var out []RunnerInfo
	for _, r := range rr.Runners {
		out = append(out, RunnerInfo{Name: r.Name, Online: r.Status == "online", Busy: r.Busy, org: org})
	}
	return out, nil
}

func (p *Poller) fetch(ctx context.Context) (Snapshot, error) {
	var all []Run
	var runners []RunnerInfo
	for _, org := range p.orgs {
		names, err := p.repoNames(ctx, org)
		if err != nil {
			return Snapshot{}, err
		}
		for _, repo := range names {
			var resp struct {
				Runs []apiRun `json:"workflow_runs"`
			}
			if err := p.get(ctx, fmt.Sprintf("repos/%s/%s/actions/runs?per_page=%d", org, repo, runsPerRepo), &resp); err != nil {
				return Snapshot{}, err
			}
			for _, a := range resp.Runs {
				all = append(all, Run{
					ID: a.ID, Org: org, Repo: repo, Workflow: a.Name, Title: a.DisplayTitle,
					Branch: a.HeadBranch, Event: a.Event, Status: a.Status, Conclusion: a.Conclusion,
					State: State(a.Status, a.Conclusion), URL: a.HTMLURL,
					Created: ms(a.CreatedAt), Started: ms(a.RunStartedAt), Updated: ms(a.UpdatedAt),
				})
			}
		}
		rs, err := p.runnersOf(ctx, org)
		if err != nil {
			return Snapshot{}, err
		}
		runners = append(runners, rs...)
	}

	snap := Snapshot{Active: []Run{}, History: []Run{}, Runners: runners}
	var done []Run
	for _, r := range all {
		if r.State == StateRunning || r.State == StateQueued {
			snap.Active = append(snap.Active, r)
		} else {
			done = append(done, r)
		}
	}
	if snap.Runners == nil {
		snap.Runners = []RunnerInfo{}
	}
	sort.SliceStable(snap.Runners, func(i, j int) bool { return snap.Runners[i].Name < snap.Runners[j].Name })
	sort.SliceStable(snap.Active, func(i, j int) bool { return snap.Active[i].Created > snap.Active[j].Created })
	sort.SliceStable(done, func(i, j int) bool { return done[i].Updated > done[j].Updated })
	allDone := done
	if len(done) > historyMax {
		done = done[:historyMax]
	}
	snap.History = append(snap.History, done...)

	// Runner names: running runs every poll, finished ones (only those shown) once.
	for _, list := range [][]Run{snap.Active, snap.History} {
		for i := range list {
			r := &list[i]
			p.mu.Lock()
			name, settled := p.names[r.ID], p.final[r.ID]
			p.mu.Unlock()
			switch {
			case r.State == StateRunning || (r.State != StateQueued && !settled):
				js, err := p.fetchJobs(ctx, r.Org, r.Repo, r.ID)
				if err != nil {
					return Snapshot{}, err
				}
				if n := firstRunner(js); n != "" {
					name = n
				}
				p.mu.Lock()
				p.jobs[r.ID] = js
				p.names[r.ID] = name
				p.final[r.ID] = r.State != StateRunning
				p.mu.Unlock()
			}
			r.Runner = name
		}
	}
	p.mu.Lock()
	for i := range allDone {
		allDone[i].Runner = p.names[allDone[i].ID]
	}
	p.keepArchive(allDone)
	live := map[int64]bool{}
	for _, list := range [][]Run{snap.Active, snap.History} {
		for _, r := range list {
			live[r.ID] = true
		}
	}
	for id := range p.archive {
		live[id] = true
	}
	for id := range p.names {
		if !live[id] {
			delete(p.names, id)
			delete(p.final, id)
			delete(p.jobs, id)
		}
	}
	p.mu.Unlock()
	snap.At = p.now().UnixMilli()
	return snap, nil
}
