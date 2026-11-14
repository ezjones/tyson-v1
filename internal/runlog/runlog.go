// Package runlog parses the "step-loop: " and "sweep: " lines of a run.log or
// of an engine's stdout (docs/input-shapes.md section 3).
package runlog

import (
	"bufio"
	"errors"
	"io"
	"os"
	"regexp"
	"strconv"
	"strings"
)

// Kind says what a line is.
type Kind int

const (
	RunStart Kind = iota
	StepBegin
	StepEnd
	Resumed
	UsageWait
	UsageResumed
	UsageStop
	ItemWaits
	Sidelined
	Idle
	LookAgain
	DirtyTree
	Nightly
	Measuring
	Stop
	HourCap
	StepCap
	NoProgress
	Done
	BoardRetry
	BoardFail
	Sweep
	Triage
	Other
)

var kindNames = [...]string{
	"RunStart", "StepBegin", "StepEnd", "Resumed", "UsageWait", "UsageResumed",
	"UsageStop", "ItemWaits", "Sidelined", "Idle", "LookAgain", "DirtyTree",
	"Nightly", "Measuring", "Stop", "HourCap", "StepCap", "NoProgress", "Done",
	"BoardRetry", "BoardFail", "Sweep", "Triage", "Other",
}

func (k Kind) String() string {
	if k >= 0 && int(k) < len(kindNames) {
		return kindNames[k]
	}
	return "Kind(" + strconv.Itoa(int(k)) + ")"
}

// Event is one parsed line. Which fields are set depends on Kind:
//
//	RunStart    Run, Scope (what the run is over), Title (repo path, shared engine only), Why (logs dir)
//	StepBegin   Step, Item, Title, Model, Clock
//	StepEnd     Step, Clock, RC, Cost, CostKnown, Why (the LOOP line or "no status line")
//	Resumed     Step, Why
//	UsageWait   Why (the limit text), Until
//	UsageResumed Step
//	UsageStop   Item (empty for the hour-cap variant)
//	ItemWaits   Item, URL
//	Sidelined   Item, Why
//	Idle        Scope, Why
//	LookAgain   Why (minutes), Clock and Until (the time it looks again)
//	DirtyTree   Scope (the tree), Step and Item (betaweb only)
//	Stop        Step (the step it stopped before)
//	HourCap     Step, Why (hours)
//	StepCap     Why (the cap)
//	NoProgress  Why (the count, or a cut-off reason), Step (cut-off variant)
//	Done        Scope
//	BoardRetry  Why (minutes)
//	BoardFail   Why (the count, empty when immediate)
//	Sweep       Why (freed, would free, or why it did not), Title (size), Scope (path)
//	Triage      Item, Why, Model, Clock, RC
//	Other       Scope, Item or Step where the line names one
type Event struct {
	Kind      Kind
	Raw       string
	Run       string
	Scope     string
	Item      string
	Title     string
	Model     string
	Why       string
	URL       string
	Step      int
	Clock     string
	RC        int
	Cost      float64
	CostKnown bool
	Until     string
}

type rule struct {
	re   *regexp.Regexp
	kind Kind
	fill func(e *Event, m []string)
}

func atoi(s string) int {
	n, _ := strconv.Atoi(s)
	return n
}

func r(pattern string, kind Kind, fill func(e *Event, m []string)) rule {
	return rule{regexp.MustCompile(pattern), kind, fill}
}

// stepLoopRules is the ordered table for lines after "step-loop: ".
var stepLoopRules = []rule{
	r(`^run (\S+) over (.+?) in (\S+), logs in (\S+) \(touch `, RunStart, func(e *Event, m []string) {
		e.Run, e.Scope, e.Title, e.Why = m[1], m[2], m[3], m[4]
	}),
	r(`^run (\S+) over (.+?), logs in (\S+) \(touch `, RunStart, func(e *Event, m []string) {
		e.Run, e.Scope, e.Why = m[1], m[2], m[3]
	}),
	r(`^step (\d+) on (\S+) \((.*)\), coordinator (\S+), started (\d\d:\d\d)$`, StepBegin, func(e *Event, m []string) {
		e.Step, e.Item, e.Title, e.Model, e.Clock = atoi(m[1]), m[2], m[3], m[4], m[5]
	}),
	r(`^step (\d+) ended (\d\d:\d\d), rc=(\d+), cost \$([0-9.]+|\?)(?:, \d+ resumes)?: (LOOP: .*|no status line)$`, StepEnd, func(e *Event, m []string) {
		e.Step, e.Clock, e.RC, e.Why = atoi(m[1]), m[2], atoi(m[3]), m[5]
		if m[4] != "?" {
			if c, err := strconv.ParseFloat(m[4], 64); err == nil {
				e.Cost, e.CostKnown = c, true
			}
		}
	}),
	r(`^step (\d+) resumed \(\d/\d\): (no LOOP line after a clean exit|cut off)$`, Resumed, func(e *Event, m []string) {
		e.Step, e.Why = atoi(m[1]), m[2]
	}),
	r(`^usage limit: (.*); waiting until (\d\d:\d\d)$`, UsageWait, func(e *Event, m []string) {
		e.Why, e.Until = m[1], m[2]
	}),
	r(`^step (\d+) goes on after the usage limit \(\d\)$`, UsageResumed, func(e *Event, m []string) {
		e.Step = atoi(m[1])
	}),
	r(`^the usage limit resets after the run's hour cap$`, UsageStop, nil),
	r(`^stopping on the usage limit; (\S+) is left as it is `, UsageStop, func(e *Event, m []string) {
		e.Item = m[1]
	}),
	r(`^nothing workable is left in (.+?); waiting on you: (.*)$`, Idle, func(e *Event, m []string) {
		e.Scope, e.Why = m[1], m[2]
	}),
	r(`^looking again in (\d+) min \((\d\d:\d\d)\)`, LookAgain, func(e *Event, m []string) {
		e.Why, e.Clock, e.Until = m[1], m[2], m[2]
	}),
	r(`^(\S+) waits on you: (https://github\.com/\S+)$`, ItemWaits, func(e *Event, m []string) {
		e.Item, e.URL = m[1], m[2]
	}),
	r(`^(\S+) sidelined: (.*)$`, Sidelined, func(e *Event, m []string) {
		e.Item, e.Why = m[1], m[2]
	}),
	r(`^worktree (\S+) has uncommitted changes from this run; not starting step (\d+) on (\S+)$`, DirtyTree, func(e *Event, m []string) {
		e.Scope, e.Step, e.Item = m[1], atoi(m[2]), m[3]
	}),
	r(`^worktree (\S+) has uncommitted changes made during this run `, DirtyTree, func(e *Event, m []string) {
		e.Scope = m[1]
	}),
	r(`^(\S+) was already dirty when the run began; left alone$`, DirtyTree, func(e *Event, m []string) {
		e.Scope = m[1]
	}),
	r(`^(\S+) has uncommitted changes from this run; its items wait$`, DirtyTree, func(e *Event, m []string) {
		e.Scope = m[1]
	}),
	r(`^(\S+) is clean again; its items can run$`, Other, func(e *Event, m []string) {
		e.Scope = m[1]
	}),
	r(`^the nightly started; waiting$`, Nightly, nil),
	r(`^a console sitting is running \(\S+\); stopping$`, Measuring, nil),
	r(`^STOP file found; stopping before step (\d+)$`, Stop, func(e *Event, m []string) {
		e.Step = atoi(m[1])
	}),
	r(`^(\d+) h cap reached; stopping before step (\d+)$`, HourCap, func(e *Event, m []string) {
		e.Why, e.Step = m[1], atoi(m[2])
	}),
	r(`^(\d+)-step cap reached$`, StepCap, func(e *Event, m []string) {
		e.Why = m[1]
	}),
	r(`^(\d+) steps in a row made no progress; stopping `, NoProgress, func(e *Event, m []string) {
		e.Why = m[1]
	}),
	r(`^two steps in a row changed neither HEAD nor their issue; stopping$`, NoProgress, nil),
	r(`^step (\d+) cut off: (.*); stopping \(see .*\)$`, NoProgress, func(e *Event, m []string) {
		e.Step, e.Why = atoi(m[1]), m[2]
	}),
	r(`^nothing in (.+?) is open; done$`, Done, func(e *Event, m []string) {
		e.Scope = m[1]
	}),
	r(`^reading the board failed \(see the gh error above\); trying again in (\d+) min$`, BoardRetry, func(e *Event, m []string) {
		e.Why = m[1]
	}),
	r(`^reading the board failed (\d) times; stopping$`, BoardFail, func(e *Event, m []string) {
		e.Why = m[1]
	}),
	r(`^reading the board failed \(see the gh error above\); stopping$`, BoardFail, nil),
	r(`^labelling (\S+) waiting failed; `, Other, func(e *Event, m []string) {
		e.Item = m[1]
	}),
	r(`^step (\d+) gave no status line `, Other, func(e *Event, m []string) {
		e.Step = atoi(m[1])
	}),
	r(`^triage of feedback #\d+(?: #\d+)*, (\S+), started (\d\d:\d\d)$`, Triage, func(e *Event, m []string) {
		e.Model, e.Clock = m[1], m[2]
	}),
	r(`^triage: (#\d+) (is Feedback fixes: Task .*|waits on you|closed)$`, Triage, func(e *Event, m []string) {
		e.Item, e.Why = m[1], m[2]
	}),
	r(`^triage done (\d\d:\d\d)$`, Triage, func(e *Event, m []string) {
		e.Clock = m[1]
	}),
	r(`^triage did not finish \(rc=(\d+); `, Triage, func(e *Event, m []string) {
		e.RC = atoi(m[1])
	}),
	r(`^(\S+): (WAIT|DONE)\b.*; going on with feedback-fixes$`, Triage, func(e *Event, m []string) {
		e.Item, e.Why = m[1], m[2]
	}),
	r(`^prune: `, Other, nil),
	r(`^prune exited \d+`, Other, nil),
}

// sweepRules is the table for lines after "sweep: ".
var sweepRules = []rule{
	r(`^(freed|would free) ([\d.]+ (?:GB|MB)) in (\S+)$`, Sweep, func(e *Event, m []string) {
		e.Why, e.Title, e.Scope = m[1], m[2], m[3]
	}),
	r(`^(a build (?:runs in .*|holds the shared folder .*)); not sweeping$`, Sweep, func(e *Event, m []string) {
		e.Why = m[1]
	}),
}

const (
	stepLoopPrefix = "step-loop: "
	sweepPrefix    = "sweep: "
)

// Parse reads one line. ok is false when the line lacks the "step-loop: " or
// "sweep: " prefix. A prefixed line that no pattern knows is Kind Other.
func Parse(line string) (Event, bool) {
	line = strings.TrimRight(line, "\r\n")
	var rules []rule
	var rest string
	ev := Event{Raw: line, Kind: Other}
	switch {
	case strings.HasPrefix(line, stepLoopPrefix):
		rules, rest = stepLoopRules, line[len(stepLoopPrefix):]
	case strings.HasPrefix(line, sweepPrefix):
		rules, rest = sweepRules, line[len(sweepPrefix):]
		ev.Kind = Sweep
	default:
		return Event{}, false
	}
	for _, ru := range rules {
		m := ru.re.FindStringSubmatch(rest)
		if m == nil {
			continue
		}
		ev.Kind = ru.kind
		if ru.fill != nil {
			ru.fill(&ev, m)
		}
		break
	}
	return ev, true
}

// ParseFile parses every prefixed line of a file, in order. Other lines are
// skipped. A final line without a newline still counts.
func ParseFile(path string) ([]Event, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var evs []Event
	br := bufio.NewReader(f)
	for {
		line, err := br.ReadString('\n')
		if ev, ok := Parse(line); ok {
			evs = append(evs, ev)
		}
		if err != nil {
			if errors.Is(err, io.EOF) {
				return evs, nil
			}
			return evs, err
		}
	}
}

// Final returns the last run-ending event.
func Final(evs []Event) (Event, bool) {
	for i := len(evs) - 1; i >= 0; i-- {
		switch evs[i].Kind {
		case Done, Stop, HourCap, StepCap, NoProgress, UsageStop, Measuring, BoardFail:
			return evs[i], true
		}
	}
	return Event{}, false
}
