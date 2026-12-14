package monitor

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/ezjones/tyson-v1/internal/engine"
	"github.com/ezjones/tyson-v1/internal/hc"
	"github.com/ezjones/tyson-v1/internal/issues"
	"github.com/ezjones/tyson-v1/internal/model"
	"github.com/ezjones/tyson-v1/internal/paths"
	"github.com/ezjones/tyson-v1/internal/procscan"
	"github.com/ezjones/tyson-v1/internal/runfolder"
	"github.com/ezjones/tyson-v1/internal/runlog"
	"github.com/ezjones/tyson-v1/internal/transcript"
	"github.com/ezjones/tyson-v1/internal/wrap"
)

const (
	defaultOwner  = ""
	runWindow     = 7 * 24 * time.Hour
	endedShown    = 24 * time.Hour
	feedKeep      = 500 // lines kept per step
	detailLines   = 300
	defaultLimit  = 500
	subBuffer     = 64
	hcCallTimeout = 3 * time.Second
	maxRedial     = 30 * time.Second
)

// LogFilter selects Log entries. Loop and Repo match exactly when set; Since
// is epoch ms; Limit defaults to 500 and keeps the newest entries.
type LogFilter struct {
	Loop, Repo string
	Since      int64
	Limit      int
}

// Event is published to subscribers. Type is loop, step or log.
type Event struct {
	Type string
	Loop string
	Data any
}

// rec is what Loop() needs about one loop, immutable once published.
type rec struct {
	loop    model.Loop
	info    engine.Info
	fam     engine.Family
	repoDir string
	secrets []string
	liveN   int // the live step, 0 when none
	feed    []model.FeedLine
	agents  []model.Agent
	issue   model.Issue
}

type state struct {
	loops []model.Loop
	recs  map[string]*rec
	log   []model.LogEntry
	hcOK  bool
}

// feedState is the incremental reader of one step's transcript.
type feedState struct {
	path  string
	off   int64
	lines []transcript.Line
	act   transcript.Activity
	actAt time.Time
}

// logState is the incremental reader of one wrapper log.
type logState struct {
	off int64
	evs []runlog.Event
}

// Monitor reads the machine and keeps a snapshot of every loop. It is
// read-only: it writes nothing into repos or run folders and signals nothing.
type Monitor struct {
	roots  paths.Roots
	iss    *issues.Cache
	hcSock string
	memo   *engine.ScopeMemo

	every    time.Duration // Run's poll interval
	debounce time.Duration // stream event -> Poll delay
	redial   time.Duration // first re-dial delay, doubling to 30 s
	polls    atomic.Int64  // completed Polls

	pollMu sync.Mutex // serialises Poll; guards the poll-private maps below
	feeds  map[string]*feedState
	logs   map[string]*logState
	descs  map[string]string
	titles map[string]map[string]string // runKey -> step prefix -> resolved title

	mu       sync.RWMutex // guards st and repoDirs
	st       state
	repoDirs []string // the repos of the last Poll

	subMu sync.Mutex
	subs  map[chan Event]struct{}
}

// New returns a Monitor. hcSock may be empty: hc is then unavailable.
func New(roots paths.Roots, iss *issues.Cache, hcSock string) *Monitor {
	if roots.Now == nil {
		roots.Now = time.Now
	}
	return &Monitor{
		roots: roots, iss: iss, hcSock: hcSock,
		memo:  engine.NewScopeMemo(filepath.Join(roots.CacheDir, "scopes.json")),
		every: 5 * time.Second, debounce: 500 * time.Millisecond, redial: time.Second,
		feeds: map[string]*feedState{}, logs: map[string]*logState{}, descs: map[string]string{}, titles: map[string]map[string]string{},
		st:   state{recs: map[string]*rec{}},
		subs: map[chan Event]struct{}{},
	}
}

// HC says whether the last Poll could reach hc: "ok" or "unavailable".
func (m *Monitor) HC() string {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if m.st.hcOK {
		return "ok"
	}
	return "unavailable"
}

// Subscribe returns a channel of events and an idempotent cancel. A
// subscriber that does not keep up loses events; publishing never blocks.
func (m *Monitor) Subscribe() (<-chan Event, func()) {
	ch := make(chan Event, subBuffer)
	m.subMu.Lock()
	m.subs[ch] = struct{}{}
	m.subMu.Unlock()
	return ch, func() {
		m.subMu.Lock()
		defer m.subMu.Unlock()
		if _, ok := m.subs[ch]; ok {
			delete(m.subs, ch)
			close(ch)
		}
	}
}

func (m *Monitor) publish(ev Event) {
	m.subMu.Lock()
	defer m.subMu.Unlock()
	for ch := range m.subs {
		select {
		case ch <- ev:
		default:
		}
	}
}

// Run polls every 5 s until ctx ends. An hc event stream only triggers a
// Poll, debounced; the stream is re-dialled with a 1, 2, 4 ... 30 s backoff.
func (m *Monitor) Run(ctx context.Context) {
	trigger := make(chan struct{}, 1)
	var wg sync.WaitGroup
	if m.hcSock != "" {
		wg.Add(1)
		go func() {
			defer wg.Done()
			m.watchHC(ctx, trigger)
		}()
	}
	defer wg.Wait()

	m.Poll(ctx)
	tick := time.NewTicker(m.every)
	defer tick.Stop()
	var timer *time.Timer
	var fire <-chan time.Time
	defer func() {
		if timer != nil {
			timer.Stop()
		}
	}()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
			m.Poll(ctx)
		case <-trigger:
			if fire == nil {
				if timer == nil {
					timer = time.NewTimer(m.debounce)
				} else {
					timer.Reset(m.debounce)
				}
				fire = timer.C
			}
		case <-fire:
			fire = nil
			m.Poll(ctx)
		}
	}
}

func poke(trigger chan<- struct{}) {
	select {
	case trigger <- struct{}{}:
	default:
	}
}

func (m *Monitor) watchHC(ctx context.Context, trigger chan<- struct{}) {
	wait := m.redial
	sleep := func(d time.Duration) bool {
		t := time.NewTimer(d)
		defer t.Stop()
		select {
		case <-ctx.Done():
			return false
		case <-t.C:
			return true
		}
	}
	for ctx.Err() == nil {
		s, err := hc.Subscribe(ctx, m.hcSock, map[string]string{"tyson": "loop"})
		if err != nil {
			if !sleep(wait) {
				return
			}
			if wait *= 2; wait > maxRedial {
				wait = maxRedial
			}
			continue
		}
		wait = m.redial
		poke(trigger) // the state may have changed while the stream was down
	events:
		for {
			select {
			case <-ctx.Done():
				s.Close()
				return
			case _, ok := <-s.Events:
				if !ok {
					break events
				}
				poke(trigger)
			}
		}
		s.Close()
		if !sleep(wait) {
			return
		}
		if wait *= 2; wait > maxRedial {
			wait = maxRedial
		}
	}
}

// Snapshot returns the shown loops, needs-you first.
func (m *Monitor) Snapshot() []model.Loop {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return append([]model.Loop(nil), m.st.loops...)
}

// Loop returns one loop with the issue, agents and feed of a step; step 0 is
// the live or last step. A past step's transcript is read now (last 300 lines).
func (m *Monitor) Loop(id string, step int) (model.LoopDetail, bool) {
	m.mu.RLock()
	r := m.st.recs[id]
	m.mu.RUnlock()
	if r == nil {
		return model.LoopDetail{}, false
	}
	d := model.LoopDetail{Loop: r.loop, Issue: r.issue, Agents: r.agents, Feed: r.feed, StepN: r.loop.Step}
	if d.Agents == nil {
		d.Agents = []model.Agent{}
	}
	if d.Feed == nil {
		d.Feed = []model.FeedLine{}
	}
	if step == 0 {
		step = r.liveN
		if step == 0 {
			step = r.loop.Step
		}
	}
	if step == r.liveN && step != 0 {
		d.StepN = step
		return d, true
	}
	d.StepN = step
	d.Feed, d.Agents = []model.FeedLine{}, []model.Agent{}
	if r.fam == nil || step == 0 {
		return d, true
	}
	item := ""
	for _, s := range r.loop.Steps {
		if s.N == step {
			item = s.Item
		}
	}
	prefix := fmt.Sprintf("step-loop %s #%d ", r.loop.Run, step)
	path, _, ok := transcript.FindPrefix(m.roots.ClaudeProjects, r.fam.Workdir(r.info, item), prefix)
	if !ok {
		return d, true
	}
	lines, act, _, err := transcript.Read(path, 0, "coordinator", r.secrets)
	if err != nil {
		return d, true
	}
	if len(lines) > detailLines {
		lines = lines[len(lines)-detailLines:]
	}
	for _, l := range lines {
		d.Feed = append(d.Feed, model.FeedLine{Time: l.At, Who: l.Who, Kind: l.Kind, Text: l.Text})
	}
	ags, _ := transcript.Agents(path)
	d.Agents = redactRows(AgentRows(Input{Now: m.roots.Now(), Act: act, Agents: ags}), r.secrets)
	return d, true
}

// Log returns step markers and feed lines in time order.
func (m *Monitor) Log(f LogFilter) []model.LogEntry {
	m.mu.RLock()
	all := m.st.log
	m.mu.RUnlock()
	if f.Limit <= 0 {
		f.Limit = defaultLimit
	}
	var out []model.LogEntry
	for _, e := range all {
		if (f.Loop != "" && e.Loop != f.Loop) || (f.Repo != "" && e.Repo != f.Repo) || e.At < f.Since {
			continue
		}
		out = append(out, e)
	}
	if len(out) > f.Limit {
		out = out[len(out)-f.Limit:]
	}
	return out
}

var stateRank = map[string]int{"needs-you": 0, "running": 1, "waiting": 2, "crashed": 3, "stopped": 4, "done": 5}

func sortLoops(l []model.Loop) {
	sort.SliceStable(l, func(i, j int) bool {
		a, b := l[i], l[j]
		if stateRank[a.State] != stateRank[b.State] {
			return stateRank[a.State] < stateRank[b.State]
		}
		if a.Repo != b.Repo {
			return a.Repo < b.Repo
		}
		return a.ID < b.ID
	})
}

// cand is one loop (or ended run) found in a Poll.
type cand struct {
	info      engine.Info
	fam       engine.Family
	alive     bool
	run       runfolder.Run
	repoDir   string
	repo      string
	scope     string
	proc      procscan.Proc
	term      *hc.Terminal
	outcome   *wrap.Outcome
	steps     []model.Step
	procs     []procscan.Proc
	activity  time.Time // newest file change of the run
	classify  bool
	id        string
	liveN     map[int]bool
	loop      model.Loop
	rec       *rec
	begins    map[int]time.Time
	ends      map[int]time.Time
	hasRunLog bool
}

func runKey(c *cand) string { return c.repoDir + "|" + c.run.ID }

func (m *Monitor) listTerms(ctx context.Context) ([]hc.Terminal, bool) {
	if m.hcSock == "" {
		return nil, false
	}
	cctx, cancel := context.WithTimeout(ctx, hcCallTimeout)
	defer cancel()
	c, err := hc.Dial(cctx, m.hcSock)
	if err != nil {
		return nil, false
	}
	defer c.Close()
	terms, err := c.List(cctx, true, map[string]string{"tyson": "loop"})
	if err != nil {
		return nil, false
	}
	return terms, true
}

func fileTime(p string) time.Time {
	if st, err := os.Stat(p); err == nil {
		return st.ModTime()
	}
	return time.Time{}
}

func newer(a, b time.Time) time.Time {
	if b.After(a) {
		return b
	}
	return a
}

func runActivity(run runfolder.Run) time.Time {
	t := newer(run.MTime, fileTime(filepath.Join(run.Dir, "run.log")))
	for _, s := range run.Steps {
		t = newer(t, s.MTime)
	}
	return t
}

func famByName(name string) engine.Family {
	for _, f := range engine.Families() {
		if f.Name() == name {
			return f
		}
	}
	return nil
}

// readWrapperLog reads a wrapper log from its saved offset and returns every
// event so far.
func (m *Monitor) readWrapperLog(path string) []runlog.Event {
	ls := m.logs[path]
	if ls == nil {
		ls = &logState{}
		m.logs[path] = ls
	}
	f, err := os.Open(path)
	if err != nil {
		return ls.evs
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return ls.evs
	}
	if st.Size() < ls.off {
		ls.off, ls.evs = 0, nil
	}
	if _, err := f.Seek(ls.off, io.SeekStart); err != nil {
		return ls.evs
	}
	data, err := io.ReadAll(bufio.NewReader(f))
	if err != nil {
		return ls.evs
	}
	end := bytes.LastIndexByte(data, '\n') + 1
	for _, line := range strings.SplitAfter(string(data[:end]), "\n") {
		if ev, ok := runlog.Parse(wrap.Clean(line)); ok {
			ls.evs = append(ls.evs, ev)
		}
	}
	ls.off += int64(end)
	return ls.evs
}

// redactRows applies the repo's own secret globs to agent rows; transcript.Agents
// only knows the built-in ones.
func redactRows(rows []model.Agent, secrets []string) []model.Agent {
	for i := range rows {
		rows[i].Doing = transcript.Redact(rows[i].Doing, secrets)
	}
	return rows
}

func secretsOf(repoDir string) []string {
	b, err := os.ReadFile(filepath.Join(repoDir, ".superpowers", "tyson-secrets"))
	if err != nil {
		return nil
	}
	var out []string
	for _, l := range strings.Split(string(b), "\n") {
		if l = strings.TrimSpace(l); l != "" && !strings.HasPrefix(l, "#") {
			out = append(out, l)
		}
	}
	return out
}

func ownerOf(repoDir string) string {
	b, err := os.ReadFile(filepath.Join(repoDir, "tools", "loop.conf"))
	if err != nil {
		return defaultOwner
	}
	for _, l := range strings.Split(string(b), "\n") {
		l = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(l), "export "))
		if v, ok := strings.CutPrefix(l, "OWNER="); ok {
			if v = strings.Trim(strings.TrimSpace(v), `"'`); v != "" {
				return v
			}
		}
	}
	return defaultOwner
}

func splitItem(item string) (repo string, n int, ok bool) {
	i := strings.LastIndexByte(item, '#')
	if i <= 0 {
		return "", 0, false
	}
	n, err := strconv.Atoi(item[i+1:])
	return item[:i], n, err == nil && n > 0
}

func fmtUp(d time.Duration) string {
	if d < 0 {
		d = 0
	}
	mins := int(d / time.Minute)
	if mins < 60 {
		return fmt.Sprintf("%dm", mins)
	}
	return fmt.Sprintf("%dh %02dm", mins/60, mins%60)
}

func runTime(id string) time.Time {
	t, _ := time.ParseInLocation("20060102-150405", id, time.Local)
	return t
}

// Poll runs one synchronous pass over the machine and publishes what changed.
func (m *Monitor) Poll(ctx context.Context) error {
	m.pollMu.Lock()
	defer m.pollMu.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	now := m.roots.Now()
	terms, hcOK := m.listTerms(ctx)
	procs, scanErr := procscan.Scan(m.roots.Proc)
	repos, lives := engine.Discover(m.roots, procs, terms)
	tree := procscan.NewTree(procs)
	_, err := os.Stat(filepath.Join(m.roots.Home, ".cache", "crafted", "NIGHTLY"))
	nightly := err == nil

	// Step claudes by run id.
	stepProcs := map[string][]procscan.Proc{}
	for _, p := range procs {
		if name, ok := procscan.StepName(p); ok {
			if f := strings.Fields(name); len(f) >= 2 && f[0] == "step-loop" {
				stepProcs[f[1]] = append(stepProcs[f[1]], p)
			}
		}
	}

	runsByRepo := map[string][]runfolder.Run{}
	for _, r := range repos {
		runsByRepo[r], _ = runfolder.List(r, now.Add(-runWindow))
	}

	var cands []*cand
	liveRun := map[string]bool{} // repoDir|run owned by a Live
	for _, l := range lives {
		c := &cand{info: l.Info, fam: l.Family, alive: l.Alive, proc: l.Proc, repoDir: l.Info.RepoDir}
		c.repo = l.Info.Repo
		if c.repo == "" {
			c.repo = filepath.Base(c.repoDir)
		}
		c.scope = l.Info.Scope
		for i := range runsByRepo[c.repoDir] {
			if runsByRepo[c.repoDir][i].ID == l.Info.Run {
				c.run = runsByRepo[c.repoDir][i]
			}
		}
		if c.run.ID == "" && l.Info.RunDir != "" {
			if r, err := runfolder.Load(l.Info.RunDir); err == nil {
				c.run = r
			}
		}
		if c.run.ID == "" {
			c.run.ID = l.Info.Run
		}
		c.hasRunLog = c.run.HasRunLog
		if l.Info.Source == "hc" {
			for i := range terms {
				if terms[i].Address == l.Info.Terminal && l.Info.Terminal != "" {
					c.term = &terms[i]
				}
			}
			if l.Info.LogPath != "" {
				if evs := m.readWrapperLog(l.Info.LogPath); len(evs) > 0 || c.run.Log == nil {
					c.run.Log = evs
				}
				if o, err := wrap.ReadOutcome(strings.TrimSuffix(l.Info.LogPath, ".log") + ".outcome.json"); err == nil {
					c.outcome = &o
				}
			}
			c.hasRunLog = true
			c.activity = fileTime(l.Info.LogPath)
		} else if l.Info.Run != "" {
			m.rememberScope(l.Info)
		}
		if l.Family != nil && l.Info.Source != "hc" {
			c.hasRunLog = l.Family.HasRunLog()
		}
		if c.scope == "" {
			c.scope = runScope(c.run)
		}
		c.activity = newer(c.activity, runActivity(c.run))
		liveRun[c.repoDir+"|"+c.run.ID] = true
		cands = append(cands, c)
	}
	var claimed map[string]bool
	if len(lives) > 0 {
		claimed = lives[0].Claimed
	}
	for _, repoDir := range repos {
		for _, run := range runsByRepo[repoDir] {
			if claimed[run.ID] || liveRun[repoDir+"|"+run.ID] {
				continue
			}
			c := &cand{run: run, repoDir: repoDir, repo: filepath.Base(repoDir), hasRunLog: run.HasRunLog, activity: runActivity(run)}
			c.info = engine.Info{Source: "legacy", Repo: c.repo, RepoDir: repoDir, Run: run.ID, RunDir: run.Dir, Started: runTime(run.ID)}
			if prev, ok := m.memo.Lookup(c.repo, run.ID); ok {
				c.info.Scope, c.info.Family, c.info.Note, c.info.Host = prev.Scope, prev.Family, prev.Note, prev.Host
				c.fam = famByName(prev.Family)
			}
			if c.info.Scope == "" {
				c.info.Scope = runScope(run)
			}
			if c.fam == nil {
				if run.HasRunLog {
					c.fam = famByName("shared")
				} else {
					c.fam = famByName("own")
				}
			}
			c.scope = c.info.Scope
			if loopID, start, ok := startOf(m.roots.ShareDir, run.ID); ok {
				// An earlier start of an hc loop: its own log and outcome.
				c.info.Source, c.info.LoopID = "hc", loopID
				c.info.LogPath = start + ".log"
				if evs := m.readWrapperLog(c.info.LogPath); len(evs) > 0 || c.run.Log == nil {
					c.run.Log = evs
				}
				if o, err := wrap.ReadOutcome(start + ".outcome.json"); err == nil {
					c.outcome = &o
				}
				c.hasRunLog = true
				c.activity = newer(c.activity, fileTime(c.info.LogPath))
			}
			cands = append(cands, c)
		}
	}

	// Which candidates are classified: alive ones, orphans, and ended runs of
	// the last 24 h (newest per repo and scope).
	newestEnded := map[string]*cand{}
	for _, c := range cands {
		c.procs = stepProcs[c.run.ID]
		if c.run.ID == "" {
			c.procs = nil
		}
		if c.alive || len(c.procs) > 0 {
			c.classify = true
			continue
		}
		if now.Sub(c.activity) > endedShown {
			continue
		}
		k := c.repoDir + "|" + c.scope
		if b := newestEnded[k]; b == nil || c.run.ID > b.run.ID {
			newestEnded[k] = c
		}
	}
	for _, c := range newestEnded {
		c.classify = true
	}

	// Waiting-on-you items, once per repo with something shown.
	waits := map[string][]string{}
	for _, c := range cands {
		if !c.classify {
			continue
		}
		if _, done := waits[c.repoDir]; done {
			continue
		}
		if owner := ownerOf(c.repoDir); owner != "" {
			w, err := m.iss.Waiting(ctx, owner, c.repo)
			if err != nil {
				w = nil
			}
			waits[c.repoDir] = w
		}
	}

	liveKeys := map[string]bool{}
	for _, c := range cands {
		liveKeys[runKey(c)] = true
		m.build(c, tree, now, waits[c.repoDir], nightly)
	}
	for k := range m.titles {
		if !liveKeys[k] {
			delete(m.titles, k)
		}
	}
	for k := range m.feeds {
		if !liveKeys[k[:strings.LastIndexByte(k, '|')]] {
			delete(m.feeds, k)
		}
	}

	// Ids, shown loops, summaries.
	var shown []*cand
	for _, c := range cands {
		if c.classify {
			shown = append(shown, c)
		}
	}
	count := map[string]int{}
	for _, c := range shown {
		count[c.repo+"/"+orAll(c.scope)]++
	}
	for _, c := range cands {
		base := c.repo + "/" + orAll(c.scope)
		c.id = base
		if !c.classify || count[base] > 1 {
			c.id = base + "@" + c.run.ID
		}
		c.loop.ID = c.id
		if c.rec != nil {
			c.rec.loop.ID = c.id
		}
	}
	for _, c := range shown {
		c.rec.issue = model.Issue{Ref: c.loop.Item}
		if rn, n, ok := splitItem(c.loop.Item); ok {
			if owner := ownerOf(filepath.Join(m.roots.GitRepos, rn)); owner != "" {
				is, err := m.iss.Summary(ctx, owner, rn, n)
				if err == nil {
					c.rec.issue = is
					m.descs[c.loop.Item] = is.Desc
				}
			}
		}
	}

	for _, c := range shown {
		plan := c.rec.issue.Plan
		if plan == "" {
			plan = scopePlan(c.scope)
		}
		if plan == "" {
			continue
		}
		rn := c.repo
		if r, _, ok := splitItem(c.loop.Item); ok {
			rn = r
		}
		if owner := ownerOf(filepath.Join(m.roots.GitRepos, rn)); owner != "" {
			if p, err := m.iss.Progress(ctx, owner, rn, plan); err == nil && p.Total > 0 {
				c.rec.loop.Progress = &p
				c.loop.Progress = &p
			}
		}
	}

	next := state{recs: map[string]*rec{}, hcOK: hcOK}
	for _, c := range shown {
		next.loops = append(next.loops, c.rec.loop)
		next.recs[c.id] = c.rec
	}
	sortLoops(next.loops)
	next.log = m.buildLog(cands)

	m.mu.Lock()
	old := m.st
	m.st = next
	m.repoDirs = append([]string(nil), repos...)
	m.mu.Unlock()
	m.diff(old, next)
	m.polls.Add(1)
	if scanErr != nil {
		return scanErr
	}
	return ctx.Err()
}

// startOf finds the hc start that ran a run: the <start> stem (path without
// .run.json) in logs/<loop>/ whose run.json names run.
func startOf(shareDir, run string) (loopID, start string, ok bool) {
	m, _ := filepath.Glob(filepath.Join(shareDir, "logs", "*", "*.run.json"))
	sort.Strings(m)
	for _, f := range m {
		if r, _, err := wrap.ReadRun(f); err == nil && r == run {
			return filepath.Base(filepath.Dir(f)), strings.TrimSuffix(f, ".run.json"), true
		}
	}
	return "", "", false
}

// scopePlan is the scope when it names a plan label: not all, ready or #n.
func scopePlan(scope string) string {
	if scope == "" || scope == "all" || scope == "ready" || strings.HasPrefix(scope, "#") {
		return ""
	}
	return scope
}

func orAll(s string) string {
	if s == "" {
		return "all"
	}
	return s
}

func runScope(run runfolder.Run) string {
	for _, e := range run.Log {
		if e.Kind == runlog.RunStart {
			return e.Scope
		}
	}
	return ""
}

func (m *Monitor) rememberScope(i engine.Info) {
	if cur, ok := m.memo.Lookup(i.Repo, i.Run); !ok || cur.Scope != i.Scope || cur.Family != i.Family {
		m.memo.Remember(i)
	}
}

// build fills in a candidate's steps and, when it is classified, its loop.
func (m *Monitor) build(c *cand, tree *procscan.Tree, now time.Time, waits []string, nightly bool) {
	c.liveN = map[int]bool{}
	liveItem := map[int]string{} // item from a live step's --name; mediakit has no run.log to say it
	for _, p := range c.procs {
		if name, ok := procscan.StepName(p); ok {
			f := strings.Fields(name)
			if len(f) >= 3 && strings.HasPrefix(f[2], "#") {
				if n, err := strconv.Atoi(f[2][1:]); err == nil {
					c.liveN[n] = true
					if len(f) >= 4 {
						liveItem[n] = f[3]
					}
				}
			}
		}
	}
	var find func(string) (string, bool)
	if c.fam != nil {
		wd := c.fam.Workdir(c.info, "")
		find = func(prefix string) (string, bool) {
			var n int
			if _, err := fmt.Sscanf(prefix, "step-loop "+c.run.ID+" #%d ", &n); err == nil && liveItem[n] != "" {
				return prefix + liveItem[n], true
			}
			// A resolved title is final for the run; misses are not kept (the
			// step may not have started). build runs under pollMu.
			rk := runKey(c)
			if t, ok := m.titles[rk][prefix]; ok {
				return t, true
			}
			_, title, ok := transcript.FindPrefix(m.roots.ClaudeProjects, wd, prefix)
			if ok {
				if m.titles[rk] == nil {
					m.titles[rk] = map[string]string{}
				}
				m.titles[rk][prefix] = title
			}
			return title, ok
		}
	}
	c.steps = Steps(c.run, c.repo, c.liveN, find)

	// Times of step markers.
	clock := paths.NewClock(c.run.ID)
	c.begins, c.ends = map[int]time.Time{}, map[int]time.Time{}
	for _, e := range c.run.Log {
		switch e.Kind {
		case runlog.StepBegin:
			c.begins[e.Step] = clock.At(e.Clock)
		case runlog.StepEnd:
			c.ends[e.Step] = clock.At(e.Clock)
		}
	}
	if !c.classify {
		return
	}

	in := Input{Info: c.info, HasRunLog: c.hasRunLog, Alive: c.alive, Run: c.run, Steps: c.steps,
		StepProcs: c.procs, Waits: waits, NightlyLock: nightly, Now: now, Outcome: c.outcome}
	if c.term != nil {
		in.TermReason = c.term.Reason
	}
	for _, p := range c.procs {
		in.Children = append(in.Children, tree.Descendants(p.PID)...)
	}
	r := &rec{info: c.info, fam: c.fam, repoDir: c.repoDir, secrets: secretsOf(c.repoDir)}
	var live model.Step
	hasLive := false
	for i := len(c.steps) - 1; i >= 0; i-- {
		if c.steps[i].End == "live" {
			live, hasLive = c.steps[i], true
			break
		}
	}
	if hasLive {
		r.liveN = live.N
		if fs := m.readFeed(c, live, r.secrets); fs != nil {
			in.Act, in.ActAt = fs.act, fs.actAt
			if ags, err := transcript.Agents(fs.path); err == nil {
				in.Agents = ags
			}
			from := 0
			if len(fs.lines) > detailLines {
				from = len(fs.lines) - detailLines
			}
			for _, l := range fs.lines[from:] {
				r.feed = append(r.feed, model.FeedLine{Time: l.At, Who: l.Who, Kind: l.Kind, Text: l.Text})
			}
		}
		r.agents = redactRows(AgentRows(in), r.secrets)
	}
	st, phase, item, ask, wait := Classify(in)
	stage := Stage(in, st)

	l := model.Loop{LoopID: c.info.LoopID, Repo: c.repo, Host: c.info.Host, Scope: orAll(c.scope), State: st, Item: item, Phase: phase,
		Ask: ask, Wait: wait, Note: c.info.Note, Run: c.run.ID, Cost: c.run.Cost(), Family: c.info.Family, Runner: c.info.Runner,
		Stage: &stage, Steps: c.steps}
	if l.Steps == nil {
		l.Steps = []model.Step{}
	}
	if n := len(c.steps); n > 0 {
		cur := c.steps[n-1]
		if hasLive {
			cur = live
		}
		l.Step, l.Title = cur.N, cur.What
		if l.Item == "" && st == "running" {
			l.Item = cur.Item
		}
	}
	started := c.info.Started
	if started.IsZero() {
		started = runTime(c.run.ID)
	}
	end := now
	since := c.activity
	if st == "running" && len(c.procs) > 0 && !c.procs[0].Start.IsZero() {
		since = c.procs[0].Start
	}
	if !c.alive && len(c.procs) == 0 {
		end = c.activity
	}
	if !started.IsZero() {
		l.Started = started.UnixMilli()
		l.Up = fmtUp(end.Sub(started))
	} else {
		l.Up = "0m"
	}
	if !since.IsZero() {
		l.Since = since.UnixMilli()
	}
	r.loop = l
	c.loop, c.rec = l, r
}

// readFeed advances the transcript reader of the live step.
func (m *Monitor) readFeed(c *cand, st model.Step, secrets []string) *feedState {
	key := fmt.Sprintf("%s|%d", runKey(c), st.N)
	fs := m.feeds[key]
	if fs == nil {
		fs = &feedState{}
		m.feeds[key] = fs
	}
	if fs.path == "" && c.fam != nil {
		prefix := fmt.Sprintf("step-loop %s #%d ", c.run.ID, st.N)
		if p, _, ok := transcript.FindPrefix(m.roots.ClaudeProjects, c.fam.Workdir(c.info, st.Item), prefix); ok {
			fs.path = p
		}
	}
	if fs.path == "" {
		return nil
	}
	lines, act, next, err := transcript.Read(fs.path, fs.off, "coordinator", secrets)
	if err != nil {
		return fs
	}
	if next < fs.off || (fs.off > 0 && next == 0) {
		fs.lines, fs.act = nil, transcript.Activity{}
	}
	fs.off = next
	if len(lines) > 0 || !act.Last.IsZero() {
		old := fs.act
		act.Tools += old.Tools
		if act.Model == "" {
			act.Model = old.Model
		}
		fs.act = act
	}
	fs.lines = append(fs.lines, lines...)
	if len(fs.lines) > feedKeep {
		fs.lines = append([]transcript.Line(nil), fs.lines[len(fs.lines)-feedKeep:]...)
	}
	fs.actAt = fileTime(fs.path)
	return fs
}

// buildLog makes the Log: markers of every loaded run plus the feed lines
// read so far.
func (m *Monitor) buildLog(cands []*cand) []model.LogEntry {
	var out []model.LogEntry
	for _, c := range cands {
		stepFile := map[int]runfolder.Step{}
		for _, s := range c.run.Steps {
			stepFile[s.N] = s
		}
		for _, s := range c.steps {
			base := model.LogEntry{Loop: c.id, Repo: c.repo, Scope: orAll(c.scope), Step: s.N, Item: s.Item, What: s.What, Desc: m.descs[s.Item]}
			mt := stepFile[s.N].MTime
			end := c.ends[s.N]
			if end.IsZero() {
				end = mt
			}
			start := c.begins[s.N]
			if start.IsZero() && !end.IsZero() {
				start = end.Add(-time.Duration(s.Mins) * time.Minute)
			}
			if start.IsZero() {
				continue
			}
			b := base
			b.At, b.Marker = start.UnixMilli(), "started"
			out = append(out, b)
			if s.End != "live" && !end.IsZero() {
				e := base
				e.At, e.Marker, e.Why, e.Mins, e.Cost = end.UnixMilli(), s.End, s.Why, s.Mins, s.Cost
				out = append(out, e)
			}
			if fs := m.feeds[fmt.Sprintf("%s|%d", runKey(c), s.N)]; fs != nil {
				for _, l := range fs.lines {
					e := base
					e.Item, e.What, e.Desc = "", "", ""
					e.At, e.Who, e.Kind, e.Text = l.At.UnixMilli(), l.Who, l.Kind, l.Text
					out = append(out, e)
				}
			}
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].At < out[j].At })
	return out
}

func logKey(e model.LogEntry) string {
	return fmt.Sprintf("%d|%s|%d|%s|%s|%s", e.At, e.Loop, e.Step, e.Marker, e.Kind, e.Text)
}

// diff publishes what changed between two states.
func (m *Monitor) diff(old, next state) {
	oldLoops := map[string]model.Loop{}
	for _, l := range old.loops {
		oldLoops[l.ID] = l
	}
	seen := map[string]bool{}
	for _, l := range next.loops {
		seen[l.ID] = true
		o, had := oldLoops[l.ID]
		if had && reflect.DeepEqual(o, l) {
			continue
		}
		m.publish(Event{Type: "loop", Loop: l.ID, Data: l})
		if !had || o.Step != l.Step || !reflect.DeepEqual(o.Steps, l.Steps) {
			m.publish(Event{Type: "step", Loop: l.ID, Data: l.Steps})
		}
	}
	for _, o := range old.loops {
		if !seen[o.ID] {
			m.publish(Event{Type: "loop", Loop: o.ID})
		}
	}
	had := make(map[string]bool, len(old.log))
	for _, e := range old.log {
		had[logKey(e)] = true
	}
	for _, e := range next.log {
		if !had[logKey(e)] {
			m.publish(Event{Type: "log", Loop: e.Loop, Data: e})
		}
	}
}
