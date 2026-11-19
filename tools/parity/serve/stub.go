package main

// In-memory api sources built from the prototype's four data files (and COMMITS from its app.js), for the parity
// run's live leg. They feed the real api.HandlerWithBrain, so the page talks to the same routes the hub serves.
// The /__stub/ endpoints exist only here, on the loopback listener of a live-mode run.

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/ezjones/tyson-loop/internal/board"
	"github.com/ezjones/tyson-loop/internal/builds"
	"github.com/ezjones/tyson-loop/internal/commits"
	"github.com/ezjones/tyson-loop/internal/model"
	"github.com/ezjones/tyson-loop/internal/monitor"
)

const (
	stubBoardID   = "fx"
	commitsStart  = "2026-10-20" // the first day of the prototype's COMMITS arrays (same as tools/parity/lib.mjs)
	emitCount     = 50
	stubRepoOwner = "acmeorg"
)

// stub implements api.Source, api.BuildsSource, api.BoardSource and api.BrainSource.
type stub struct {
	mu      sync.Mutex
	loops   []model.Loop
	details map[string]detailIn
	steps   map[string]map[int]stepIn
	builds  builds.Snapshot
	jobs    map[int64][]builds.Job
	board   board.Snapshot
	commits []commits.RepoDays

	subs  map[chan monitor.Event]struct{}
	bsubs map[chan struct{}]struct{}
	dsubs map[chan board.Change]struct{}
	emits int
}

type stepIn struct {
	Agents []model.Agent `json:"agents"`
	Feed   [][]string    `json:"feed"`
}

type detailIn struct {
	Agents []model.Agent `json:"agents"`
	Issue  struct {
		Ref, Title, URL, Status string
		Labels                  []string
		Plan                    string
		Accept                  [][]any
		Last                    []*string
		Desc                    string
	} `json:"issue"`
	StepN int        `json:"stepN"`
	Note  string     `json:"note"`
	Feed  [][]string `json:"feed"`
}

// jsObject decodes the one object literal of a data file ("window.SNAP={...};", "const BOARD={...};").
func jsObject(src []byte, into any) error {
	i, j := strings.IndexByte(string(src), '{'), strings.LastIndexByte(string(src), '}')
	if i < 0 || j < i {
		return fmt.Errorf("no object literal")
	}
	return json.Unmarshal(src[i:j+1], into)
}

func readData(dir, name string, into any) error {
	b, err := os.ReadFile(filepath.Join(dir, name))
	if err != nil {
		return err
	}
	if err := jsObject(b, into); err != nil {
		return fmt.Errorf("%s: %w", name, err)
	}
	return nil
}

func newStub(dataDir, appJS string, empty bool) (*stub, error) {
	s := &stub{subs: map[chan monitor.Event]struct{}{}, bsubs: map[chan struct{}]struct{}{}, dsubs: map[chan board.Change]struct{}{},
		details: map[string]detailIn{}, steps: map[string]map[int]stepIn{}, jobs: map[int64][]builds.Job{}}
	s.builds = builds.Snapshot{Active: []builds.Run{}, History: []builds.Run{}, Runners: []builds.RunnerInfo{}}
	s.board = board.Snapshot{Boards: []board.BoardInfo{}, Items: []board.Item{}}
	if empty {
		return s, nil
	}
	var snap struct {
		Loops   []model.Loop        `json:"loops"`
		Details map[string]detailIn `json:"details"`
		Builds  builds.Snapshot     `json:"builds"`
	}
	if err := readData(dataDir, "data.js", &snap); err != nil {
		return nil, err
	}
	s.loops, s.details, s.builds = snap.Loops, snap.Details, snap.Builds
	var steps map[string]map[string]stepIn
	if err := readData(dataDir, "steps.js", &steps); err != nil {
		return nil, err
	}
	for id, m := range steps {
		s.steps[id] = map[int]stepIn{}
		for k, v := range m {
			if n, err := strconv.Atoi(k); err == nil {
				s.steps[id][n] = v
			}
		}
	}
	var jobs map[string][]struct {
		Name        string `json:"name"`
		Status      string `json:"status"`
		Conclusion  string `json:"conclusion"`
		StartedAt   string `json:"started_at"`
		CompletedAt string `json:"completed_at"`
		Runner      string `json:"runner"`
		Steps       []struct {
			N           int    `json:"n"`
			Name        string `json:"name"`
			Status      string `json:"status"`
			Conclusion  string `json:"conclusion"`
			StartedAt   string `json:"started_at"`
			CompletedAt string `json:"completed_at"`
		} `json:"steps"`
	}
	if err := readData(dataDir, "jobs.js", &jobs); err != nil {
		return nil, err
	}
	for k, js := range jobs {
		id, err := strconv.ParseInt(k, 10, 64)
		if err != nil {
			continue
		}
		out := []builds.Job{}
		for _, j := range js {
			bj := builds.Job{Name: j.Name, Status: j.Status, Conclusion: j.Conclusion, StartedAt: j.StartedAt, CompletedAt: j.CompletedAt, Runner: j.Runner, Steps: []builds.JobStep{}}
			for _, st := range j.Steps {
				bj.Steps = append(bj.Steps, builds.JobStep{Number: st.N, Name: st.Name, Status: st.Status, Conclusion: st.Conclusion, StartedAt: st.StartedAt, CompletedAt: st.CompletedAt})
			}
			out = append(out, bj)
		}
		s.jobs[id] = out
	}
	// The board: the compact items expanded the way the fixture path expands them; statuses in order of first sight.
	var bd struct {
		At    int64 `json:"at"`
		Items []struct {
			R  string   `json:"r"`
			N  int      `json:"n"`
			T  string   `json:"t"`
			U  string   `json:"u"`
			S  string   `json:"s"`
			St string   `json:"st"`
			L  []string `json:"l"`
			Cm int      `json:"cm"`
			Cr int64    `json:"cr"`
			Up int64    `json:"up"`
			B  string   `json:"b"`
		} `json:"items"`
	}
	if err := readData(dataDir, "board.js", &bd); err != nil {
		return nil, err
	}
	statuses := []string{}
	seen := map[string]bool{}
	for _, c := range bd.Items {
		if c.S != "" && !seen[c.S] {
			seen[c.S] = true
			statuses = append(statuses, c.S)
		}
		labels := c.L
		if labels == nil {
			labels = []string{}
		}
		s.board.Items = append(s.board.Items, board.Item{Board: stubBoardID, ID: "fx-" + c.R + "-" + strconv.Itoa(c.N), Repo: stubRepoOwner + "/" + c.R, Number: c.N,
			Title: c.T, URL: c.U, State: c.St, Status: c.S, Labels: labels, Created: c.Cr, Updated: c.Up, Comments: c.Cm, Body: c.B})
	}
	opts := []board.StatusOption{}
	for _, n := range statuses {
		opts = append(opts, board.StatusOption{ID: n, Name: n})
	}
	// A second board with no items and the default Status options, In review among them: the page's tabs are the union
	// over the boards (the prototype's tab row has In review at 0), while an item's moves are its own board's statuses.
	other := []string{"Backlog", "Ready", "In progress", "In review", "Done"}
	otherOpts := []board.StatusOption{}
	for _, n := range other {
		otherOpts = append(otherOpts, board.StatusOption{ID: n, Name: n})
	}
	s.board.Boards = []board.BoardInfo{
		{ID: stubBoardID, Owner: "fixture", Number: 1, Title: "Fixture", Options: opts, Statuses: statuses, At: bd.At},
		{ID: "fx2", Owner: "fixture", Number: 2, Title: "Fixture 2", Options: otherOpts, Statuses: other, At: bd.At},
	}
	// The brain: COMMITS from the prototype's app.js, oldest day first from commitsStart.
	m := regexp.MustCompile(`(?s)const COMMITS=(\{.*?\});`).FindStringSubmatch(appJS)
	if m == nil {
		return nil, fmt.Errorf("no const COMMITS= in the prototype app.js")
	}
	var cm map[string][]int
	if err := json.Unmarshal([]byte(m[1]), &cm); err != nil {
		return nil, fmt.Errorf("COMMITS: %w", err)
	}
	t0, err := time.Parse("2006-01-02", commitsStart)
	if err != nil {
		return nil, err
	}
	order, err := keyOrder(m[1])
	if err != nil {
		return nil, fmt.Errorf("COMMITS: %w", err)
	}
	for _, repo := range order {
		rd := commits.RepoDays{Repo: repo, Days: []commits.Day{}}
		for i, n := range cm[repo] {
			rd.Days = append(rd.Days, commits.Day{Day: t0.AddDate(0, 0, i).Format("2006-01-02"), N: n})
		}
		s.commits = append(s.commits, rd)
	}
	return s, nil
}

// keyOrder returns the keys of a JSON object in source order (a map loses it): the page draws repos in API order, so the
// stub must serve them as the prototype's COMMITS lists them for the live leg to match fixture mode.
func keyOrder(src string) ([]string, error) {
	dec := json.NewDecoder(strings.NewReader(src))
	if _, err := dec.Token(); err != nil {
		return nil, err
	}
	var out []string
	for dec.More() {
		k, err := dec.Token()
		if err != nil {
			return nil, err
		}
		out = append(out, k.(string))
		var skip json.RawMessage
		if err := dec.Decode(&skip); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// ---- api.Source ----

func (s *stub) Snapshot() []model.Loop {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]model.Loop(nil), s.loops...)
}

func feedLines(in [][]string) []model.FeedLine {
	out := []model.FeedLine{}
	for _, f := range in {
		if len(f) < 4 {
			continue
		}
		var h, m, sec int
		fmt.Sscanf(f[0], "%d:%d:%d", &h, &m, &sec)
		out = append(out, model.FeedLine{Time: time.Date(2026, 1, 1, h, m, sec, 0, time.Local), Who: f[1], Kind: f[2], Text: f[3]})
	}
	return out
}

func (s *stub) Loop(id string, step int) (model.LoopDetail, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var l *model.Loop
	for i := range s.loops {
		if s.loops[i].ID == id {
			l = &s.loops[i]
		}
	}
	if l == nil {
		return model.LoopDetail{}, false
	}
	d := s.details[id]
	out := model.LoopDetail{Loop: *l, Agents: []model.Agent{}, Feed: []model.FeedLine{}, StepN: d.StepN}
	if d.Note != "" {
		out.Note = d.Note
	}
	out.Issue = model.Issue{Ref: d.Issue.Ref, Title: d.Issue.Title, URL: d.Issue.URL, Status: d.Issue.Status, Labels: d.Issue.Labels, Plan: d.Issue.Plan, Desc: d.Issue.Desc}
	if out.Issue.Labels == nil {
		out.Issue.Labels = []string{}
	}
	for _, a := range d.Issue.Accept {
		if len(a) == 2 {
			done, _ := a[0].(bool)
			text, _ := a[1].(string)
			out.Issue.Accept = append(out.Issue.Accept, model.Criterion{Done: done, Text: text})
		}
	}
	if len(d.Issue.Last) == 3 {
		str := func(p *string) string {
			if p == nil {
				return ""
			}
			return *p
		}
		out.Issue.Last = model.Last{When: str(d.Issue.Last[0]), Who: str(d.Issue.Last[1]), Text: str(d.Issue.Last[2])}
	}
	if step == 0 {
		out.Agents = append(out.Agents, d.Agents...)
		out.Feed = feedLines(d.Feed)
		return out, true
	}
	st, ok := s.steps[id][step]
	if !ok {
		return model.LoopDetail{}, false
	}
	out.StepN = step
	out.Agents = append(out.Agents, st.Agents...)
	out.Feed = feedLines(st.Feed)
	return out, true
}

func (s *stub) Log(monitor.LogFilter) []model.LogEntry { return nil }

func (s *stub) Subscribe() (<-chan monitor.Event, func()) {
	ch := make(chan monitor.Event, 4*emitCount)
	s.mu.Lock()
	s.subs[ch] = struct{}{}
	s.mu.Unlock()
	return ch, func() { s.mu.Lock(); delete(s.subs, ch); s.mu.Unlock() }
}

// ---- api.BuildsSource (+ the jobs routes) ----

func (s *stub) buildsSnapshot() builds.Snapshot {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.builds
}

func (s *stub) Jobs(id int64) ([]builds.Job, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	j, ok := s.jobs[id]
	return j, ok
}

func (s *stub) Runs(repo, workflow string) []builds.Run { return nil }

func (s *stub) buildsSubscribe() (<-chan struct{}, func()) {
	ch := make(chan struct{}, 1)
	s.mu.Lock()
	s.bsubs[ch] = struct{}{}
	s.mu.Unlock()
	return ch, func() { s.mu.Lock(); delete(s.bsubs, ch); s.mu.Unlock() }
}

// buildsSrc adapts the stub to api.BuildsSource (Snapshot clashes with api.Source's).
type buildsSrc struct{ s *stub }

func (b buildsSrc) Snapshot() builds.Snapshot            { return b.s.buildsSnapshot() }
func (b buildsSrc) Subscribe() (<-chan struct{}, func()) { return b.s.buildsSubscribe() }
func (b buildsSrc) Jobs(id int64) ([]builds.Job, bool)   { return b.s.Jobs(id) }
func (b buildsSrc) Runs(repo, wf string) []builds.Run    { return b.s.Runs(repo, wf) }

// boardSrc adapts the stub to api.BoardSource.
type boardSrc struct{ s *stub }

func (b boardSrc) Snapshot() board.Snapshot {
	b.s.mu.Lock()
	defer b.s.mu.Unlock()
	return b.s.board
}

func (b boardSrc) Subscribe() (<-chan board.Change, func()) {
	ch := make(chan board.Change, 1)
	b.s.mu.Lock()
	b.s.dsubs[ch] = struct{}{}
	b.s.mu.Unlock()
	return ch, func() { b.s.mu.Lock(); delete(b.s.dsubs, ch); b.s.mu.Unlock() }
}

// ---- api.BrainSource ----

func (s *stub) Commits(context.Context) []commits.RepoDays { return s.commits }
func (s *stub) Spend() monitor.SpendResult                 { return monitor.SpendResult{Days: 7} }

// ---- the stub endpoints ----

// emit publishes emitCount "loop" events: a running loop's stage.doing changes on each, it goes to "waiting" for the
// middle stretch (a state change that reorders the list) and back to "running". Each event carries the whole loop,
// like the hub's.
func (s *stub) emit() {
	s.mu.Lock()
	defer s.mu.Unlock()
	run := -1
	for i, l := range s.loops {
		if l.State == "running" || l.State == "waiting" {
			run = i
			break
		}
	}
	if run < 0 {
		return
	}
	for i := 0; i < emitCount; i++ {
		s.emits++
		l := &s.loops[run]
		st := model.Stage{Icon: "implementer", Who: "implementer", Doing: fmt.Sprintf("stub step %d", s.emits), Working: true}
		if l.Stage != nil {
			st.Icon, st.Who = l.Stage.Icon, l.Stage.Who
		}
		l.Stage = &st
		l.Phase = "implementer " + st.Doing
		switch {
		case i == emitCount/2:
			l.State = "waiting"
		case i == emitCount/2+10:
			l.State = "running"
		}
		s.publish(monitor.Event{Type: "loop", Loop: l.ID, Data: *l})
	}
}

func (s *stub) publish(ev monitor.Event) {
	for ch := range s.subs {
		select {
		case ch <- ev:
		default:
		}
	}
}

// drop ends every open event stream once (the hub restarting); clients reconnect and reload.
func (s *stub) drop() {
	s.mu.Lock()
	defer s.mu.Unlock()
	for ch := range s.subs {
		delete(s.subs, ch)
		close(ch)
	}
	for ch := range s.bsubs {
		delete(s.bsubs, ch)
	}
	for ch := range s.dsubs {
		delete(s.dsubs, ch)
		close(ch)
	}
}

// stubEndpoints wraps next with POST /__stub/emit and /__stub/drop.
func stubEndpoints(s *stub, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		act, ok := strings.CutPrefix(r.URL.Path, "/__stub/")
		if !ok {
			next.ServeHTTP(w, r)
			return
		}
		if act != "emit" && act != "drop" {
			http.NotFound(w, r)
			return
		}
		if r.Method != http.MethodPost {
			w.Header().Set("Allow", "POST")
			http.Error(w, "POST only", http.StatusMethodNotAllowed)
			return
		}
		if act == "emit" {
			s.emit()
		} else {
			s.drop()
		}
		w.WriteHeader(http.StatusNoContent)
	})
}
