// Package monitor turns run folders, logs and transcripts into model values.
package monitor

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/ezjones/tyson-loop/internal/model"
	"github.com/ezjones/tyson-loop/internal/runfolder"
	"github.com/ezjones/tyson-loop/internal/runlog"
)

// NormalizeItem gives an item in the model's form, <repo>#<n>. A bare "#165"
// gets repo added; "shimmer#165" is kept.
func NormalizeItem(item, repo string) string {
	item = strings.TrimSpace(item)
	if strings.HasPrefix(item, "#") {
		return repo + item
	}
	return item
}

// clockMins is the minutes from clock a to clock b (HH:MM), across midnight.
func clockMins(a, b string) (int, bool) {
	parse := func(s string) (int, bool) {
		h, m, ok := strings.Cut(s, ":")
		if !ok {
			return 0, false
		}
		hh, e1 := strconv.Atoi(h)
		mm, e2 := strconv.Atoi(m)
		if e1 != nil || e2 != nil {
			return 0, false
		}
		return hh*60 + mm, true
	}
	x, ok1 := parse(a)
	y, ok2 := parse(b)
	if !ok1 || !ok2 {
		return 0, false
	}
	return ((y-x)%1440 + 1440) % 1440, true
}

// Steps builds the step rows of a run. liveN holds the step numbers a step
// claude is running for; find looks a transcript title up by prefix.
func Steps(run runfolder.Run, repo string, liveN map[int]bool, find func(prefix string) (title string, ok bool)) []model.Step {
	type row struct {
		n          int
		begin      *runlog.Event
		end        *runlog.Event
		after      []runlog.Event // events between this begin and the next
		hasBegin   bool
		hasEndLine bool
	}
	rows := map[int]*row{}
	var order []int
	get := func(n int) *row {
		r := rows[n]
		if r == nil {
			r = &row{n: n}
			rows[n] = r
			order = append(order, n)
		}
		return r
	}
	cur := -1
	for i := range run.Log {
		ev := run.Log[i]
		switch ev.Kind {
		case runlog.StepBegin:
			r := get(ev.Step)
			r.begin, r.hasBegin, r.after = &run.Log[i], true, nil
			cur = ev.Step
		case runlog.StepEnd:
			r := get(ev.Step)
			r.end, r.hasEndLine = &run.Log[i], true
		case runlog.Sidelined, runlog.ItemWaits:
			if cur >= 0 {
				rows[cur].after = append(rows[cur].after, ev)
			}
		}
	}
	files := map[int]runfolder.Step{}
	for _, s := range run.Steps {
		files[s.N] = s
		get(s.N)
	}
	// Order by step number.
	for i := 1; i < len(order); i++ {
		for j := i; j > 0 && order[j] < order[j-1]; j-- {
			order[j], order[j-1] = order[j-1], order[j]
		}
	}

	out := make([]model.Step, 0, len(order))
	for _, n := range order {
		r := rows[n]
		fs, hasFile := files[n]
		st := model.Step{N: n}
		if r.begin != nil {
			st.Item = NormalizeItem(r.begin.Item, repo)
			st.What = r.begin.Title
		} else if find != nil {
			prefix := fmt.Sprintf("step-loop %s #%d ", run.ID, n)
			if title, ok := find(prefix); ok {
				st.Item = NormalizeItem(strings.TrimPrefix(title, prefix), repo)
			}
		}
		// Cost and minutes: the run.log end line first, then the json.
		var jsonCost float64
		var jsonMS int64
		for _, res := range fs.Results {
			jsonCost += res.Cost
			jsonMS += res.DurationMS
		}
		switch {
		case r.end != nil && r.end.CostKnown:
			st.Cost = r.end.Cost
		default:
			st.Cost = jsonCost
		}
		if r.begin != nil && r.end != nil {
			if m, ok := clockMins(r.begin.Clock, r.end.Clock); ok {
				st.Mins = m
			}
		} else if jsonMS > 0 {
			st.Mins = int(jsonMS / 60000)
		}

		// How it ended.
		pending := hasFile && fs.Pending
		loopLine := ""
		if r.end != nil {
			loopLine = r.end.Why
		}
		if hasFile && !fs.Pending && len(fs.Results) > 0 {
			if l := fs.Results[len(fs.Results)-1].LoopLine; l != "" {
				loopLine = l
			}
		}
		switch {
		case pending || (r.end == nil && !(hasFile && len(fs.Results) > 0)):
			if liveN[n] {
				st.End = "live"
			} else {
				st.End = "cut"
			}
		case strings.HasPrefix(loopLine, "LOOP: CONTINUE"):
			st.End = "ok"
		case strings.HasPrefix(loopLine, "LOOP: BLOCKED"):
			st.End = "blocked"
			st.Why = strings.TrimSpace(strings.TrimPrefix(loopLine, "LOOP: BLOCKED"))
		default:
			st.End = "cut"
			st.Why = "no status line"
		}
		if st.End != "live" {
			for _, ev := range r.after {
				if NormalizeItem(ev.Item, repo) != st.Item {
					continue
				}
				if ev.Kind == runlog.Sidelined {
					st.End, st.Why = "sidelined", ev.Why
					break
				}
				if ev.Kind == runlog.ItemWaits {
					st.End, st.Why = "waits", "waits on you"
				}
			}
		}
		out = append(out, st)
	}
	return out
}
