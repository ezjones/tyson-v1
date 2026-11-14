// Package runfolder reads a loop's run folders (docs/input-shapes.md sections
// 2 and 4). It is read-only.
package runfolder

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/ezjones/tyson-loop/internal/runlog"
)

// Result is one step-N.json (or .rK / .wK) object.
type Result struct {
	SessionID  string
	Cost       float64
	DurationMS int64
	IsError    bool
	APIError   string
	Text       string
	LoopLine   string // last non-empty line of Text when it starts with "LOOP:"
	Empty      bool   // zero-byte file: the step is running, or was killed
	Killed     int    // subagent_stats.killed parent+user+system
	Unfinished int    // spawned - completed - failed
}

type rawResult struct {
	SessionID  string  `json:"session_id"`
	Cost       float64 `json:"total_cost_usd"`
	DurationMS int64   `json:"duration_ms"`
	IsError    bool    `json:"is_error"`
	APIError   string  `json:"api_error"`
	Result     string  `json:"result"`
	Stats      struct {
		Spawned   int `json:"spawned"`
		Completed int `json:"completed"`
		Failed    int `json:"failed"`
		Killed    struct {
			Parent int `json:"parent"`
			User   int `json:"user"`
			System int `json:"system"`
		} `json:"killed"`
	} `json:"subagent_stats"`
}

// ReadResult reads one result file. A zero-byte file gives Empty with no
// error; bad JSON gives an error.
func ReadResult(path string) (Result, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return Result{}, err
	}
	if len(strings.TrimSpace(string(b))) == 0 {
		return Result{Empty: true}, nil
	}
	var raw rawResult
	if err := json.Unmarshal(b, &raw); err != nil {
		return Result{}, err
	}
	res := Result{
		SessionID:  raw.SessionID,
		Cost:       raw.Cost,
		DurationMS: raw.DurationMS,
		IsError:    raw.IsError,
		APIError:   raw.APIError,
		Text:       raw.Result,
		Killed:     raw.Stats.Killed.Parent + raw.Stats.Killed.User + raw.Stats.Killed.System,
		Unfinished: raw.Stats.Spawned - raw.Stats.Completed - raw.Stats.Failed,
	}
	lines := strings.Split(raw.Result, "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		l := strings.TrimSpace(lines[i])
		if l == "" {
			continue
		}
		if strings.HasPrefix(l, "LOOP:") {
			res.LoopLine = l
		}
		break
	}
	return res, nil
}

// Step is one numbered step of a run.
type Step struct {
	N       int
	Results []Result // base, .r1, .r2, then .w1 and on
	Pending bool     // the last result is Empty
	Dir     string   // step-N/ when it exists
	MTime   time.Time
}

// Run is one run folder.
type Run struct {
	ID, Dir, Repo string
	Steps         []Step
	Log           []runlog.Event
	HasRunLog     bool
	HasStop       bool
	StepPID       int // mediakit's STEP file; 0 when none
	Triage        []string
	MTime         time.Time
}

// Cost sums every Result of the run.
func (r Run) Cost() float64 {
	var sum float64
	for _, s := range r.Steps {
		for _, res := range s.Results {
			sum += res.Cost
		}
	}
	return sum
}

var (
	runIDRe  = regexp.MustCompile(`^\d{8}-\d{6}$`)
	stepRe   = regexp.MustCompile(`^step-(\d+)(?:\.([rw])(\d+))?\.json$`)
	stepDir  = regexp.MustCompile(`^step-(\d+)$`)
	triageRe = regexp.MustCompile(`^triage-\d{6}`)
)

// List returns the runs under repoDir/.superpowers/loop whose mtime is at or
// after since, oldest first. A missing loop directory gives no runs.
func List(repoDir string, since time.Time) ([]Run, error) {
	loop := filepath.Join(repoDir, ".superpowers", "loop")
	ents, err := os.ReadDir(loop)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, err
	}
	var runs []Run
	for _, e := range ents {
		if !e.IsDir() || !runIDRe.MatchString(e.Name()) {
			continue
		}
		info, err := e.Info()
		if err != nil || info.ModTime().Before(since) {
			continue
		}
		run, err := Load(filepath.Join(loop, e.Name()))
		if err != nil {
			continue
		}
		run.Repo = repoDir
		runs = append(runs, run)
	}
	sort.Slice(runs, func(i, j int) bool { return runs[i].ID < runs[j].ID })
	return runs, nil
}

type resFile struct {
	kind  int // 0 base, 1 r, 2 w
	k     int
	path  string
	mtime time.Time
}

// Load reads one run folder.
func Load(dir string) (Run, error) {
	info, err := os.Stat(dir)
	if err != nil {
		return Run{}, err
	}
	run := Run{ID: filepath.Base(dir), Dir: dir, MTime: info.ModTime()}
	// <repo>/.superpowers/loop/<run>
	run.Repo = filepath.Dir(filepath.Dir(filepath.Dir(dir)))
	ents, err := os.ReadDir(dir)
	if err != nil {
		return Run{}, err
	}
	files := map[int][]resFile{}
	dirs := map[int]string{}
	nums := map[int]bool{}
	for _, e := range ents {
		name := e.Name()
		switch {
		case name == "run.log" && !e.IsDir():
			run.HasRunLog = true
		case name == "STOP":
			run.HasStop = true
		case name == "STEP" && !e.IsDir():
			if b, err := os.ReadFile(filepath.Join(dir, name)); err == nil {
				if n, err := strconv.Atoi(strings.TrimSpace(string(b))); err == nil && n > 0 {
					run.StepPID = n
				}
			}
		case triageRe.MatchString(name):
			run.Triage = append(run.Triage, name)
		case e.IsDir():
			if m := stepDir.FindStringSubmatch(name); m != nil {
				n, _ := strconv.Atoi(m[1])
				dirs[n] = filepath.Join(dir, name)
				nums[n] = true
			}
		default:
			m := stepRe.FindStringSubmatch(name)
			if m == nil {
				continue
			}
			n, _ := strconv.Atoi(m[1])
			f := resFile{path: filepath.Join(dir, name)}
			if m[2] != "" {
				f.kind = 1
				if m[2] == "w" {
					f.kind = 2
				}
				f.k, _ = strconv.Atoi(m[3])
			}
			if fi, err := e.Info(); err == nil {
				f.mtime = fi.ModTime()
			}
			files[n] = append(files[n], f)
			nums[n] = true
		}
	}
	sort.Strings(run.Triage)
	if run.HasRunLog {
		if evs, err := runlog.ParseFile(filepath.Join(dir, "run.log")); err == nil || len(evs) > 0 {
			run.Log = evs
		}
	}
	var order []int
	for n := range nums {
		order = append(order, n)
	}
	sort.Ints(order)
	for _, n := range order {
		st := Step{N: n, Dir: dirs[n]}
		if st.Dir != "" {
			if fi, err := os.Stat(st.Dir); err == nil {
				st.MTime = fi.ModTime()
			}
		}
		fs := files[n]
		sort.Slice(fs, func(i, j int) bool {
			if fs[i].kind != fs[j].kind {
				return fs[i].kind < fs[j].kind
			}
			return fs[i].k < fs[j].k
		})
		for _, f := range fs {
			res, err := ReadResult(f.path)
			if err != nil {
				// A half-written or garbled file is a result we cannot read yet.
				res = Result{Empty: true}
			}
			st.Results = append(st.Results, res)
			if f.mtime.After(st.MTime) {
				st.MTime = f.mtime
			}
		}
		st.Pending = len(st.Results) > 0 && st.Results[len(st.Results)-1].Empty
		run.Steps = append(run.Steps, st)
	}
	return run, nil
}
