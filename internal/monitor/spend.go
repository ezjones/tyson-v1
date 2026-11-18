package monitor

import (
	"path/filepath"
	"sort"
	"time"

	"github.com/ezjones/tyson-loop/internal/paths"
	"github.com/ezjones/tyson-loop/internal/runfolder"
	"github.com/ezjones/tyson-loop/internal/runlog"
)

// spendDays is the window of Spend: today and the six days before it, the
// same runWindow of run folders the monitor reads.
const spendDays = 7

// SpendDay is one local day's cost.
type SpendDay struct {
	Day  string  `json:"day"`
	Cost float64 `json:"cost"`
}

// SpendRepo is one repo's last spendDays days, oldest first, zero days kept.
type SpendRepo struct {
	Repo string     `json:"repo"`
	Days []SpendDay `json:"days"`
}

// SpendResult is what Spend returns.
type SpendResult struct {
	Days  int         `json:"days"`
	Repos []SpendRepo `json:"repos"`
}

// Repos returns the directories of the repos the last Poll found loops in.
func (m *Monitor) Repos() []string {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return append([]string(nil), m.repoDirs...)
}

// Spend sums the cost of every step in the run folders of the known repos by
// local day and repo. A step's cost is its run.log end line when that names
// one ("cost $?" is unknown and not counted); a step with no end line cost
// falls back to its result json, dated by the file's mtime. A run.log line has
// only a clock time, so the date comes from the run id (the run's start,
// YYYYMMDD-HHMMSS, local): the day starts there and moves forward each time
// the step clocks go backwards past midnight.
func (m *Monitor) Spend() SpendResult {
	now := m.roots.Now()
	y, mo, d := now.Date()
	today := time.Date(y, mo, d, 0, 0, 0, 0, now.Location())
	idx := map[string]int{}
	var order []string
	for i := 0; i < spendDays; i++ {
		s := today.AddDate(0, 0, i-(spendDays-1)).Format("2006-01-02")
		idx[s] = i
		order = append(order, s)
	}
	out := SpendResult{Days: spendDays, Repos: []SpendRepo{}}
	ignored := paths.LoadIgnore(m.roots, nil)
	for _, dir := range m.Repos() {
		if ignored(filepath.Base(dir)) {
			continue
		}
		runs, _ := runfolder.List(dir, now.Add(-runWindow))
		costs := make([]float64, spendDays)
		for _, run := range runs {
			for _, sc := range stepCosts(run) {
				if i, ok := idx[sc.day.In(now.Location()).Format("2006-01-02")]; ok {
					costs[i] += sc.cost
				}
			}
		}
		days := make([]SpendDay, spendDays)
		for i, s := range order {
			days[i] = SpendDay{Day: s, Cost: costs[i]}
		}
		out.Repos = append(out.Repos, SpendRepo{Repo: filepath.Base(dir), Days: days})
	}
	sort.SliceStable(out.Repos, func(i, j int) bool { return out.Repos[i].Repo < out.Repos[j].Repo })
	return out
}

type stepCost struct {
	day  time.Time
	cost float64
}

// stepCosts lists the known cost and day of each step of a run.
func stepCosts(run runfolder.Run) []stepCost {
	var out []stepCost
	counted := map[int]bool{}
	day, _ := time.ParseInLocation("20060102-150405", run.ID, time.Local)
	prev := -1
	for _, ev := range run.Log {
		if ev.Kind != runlog.StepBegin && ev.Kind != runlog.StepEnd {
			continue
		}
		mins, ok := clockMinutes(ev.Clock)
		if !ok {
			continue
		}
		if prev >= 0 && mins < prev {
			day = day.AddDate(0, 0, 1)
		}
		prev = mins
		if ev.Kind == runlog.StepEnd && ev.CostKnown {
			out = append(out, stepCost{day: day, cost: ev.Cost})
			counted[ev.Step] = true
		}
	}
	for _, s := range run.Steps {
		if counted[s.N] {
			continue
		}
		var sum float64
		for _, r := range s.Results {
			sum += r.Cost
		}
		if sum > 0 && !s.MTime.IsZero() {
			out = append(out, stepCost{day: s.MTime, cost: sum})
		}
	}
	return out
}

func clockMinutes(s string) (int, bool) {
	m, ok := clockMins("00:00", s)
	return m, ok
}
