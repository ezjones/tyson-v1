package wrap

import (
	"bufio"
	"errors"
	"io"
	"os"
	"strconv"
	"strings"
	"sync"

	"github.com/ezjones/tyson-loop/internal/runlog"
)

const stepLoopPrefix = "step-loop: "

// Lines is the line-side state machine: it parses engine lines and reports
// the loop's state through Emit as OSC 7501 records, on each change only.
type Lines struct {
	// OnRun is called on each RunStart line with the run id and its logs dir.
	OnRun func(run, runDir string)

	emit func(osc string)

	mu       sync.Mutex
	evs      []runlog.Event
	lastLoop string // last cleaned "step-loop: " line
	cur      string // last emitted record
	held     bool   // ItemWaits holds until the next StepBegin
	seen     bool   // any loop line parsed
}

// NewLines makes a machine that hands each record to emit.
func NewLines(emit func(osc string)) *Lines { return &Lines{emit: emit} }

func (l *Lines) set(state, kind, msg string) {
	rec := OSC(state, kind, msg)
	if rec == l.cur {
		return
	}
	l.cur = rec
	if l.emit != nil {
		l.emit(rec)
	}
}

// Feed takes one complete raw output line (ANSI and \r are cleaned here).
func (l *Lines) Feed(raw string) {
	line := Clean(raw)
	ev, ok := runlog.Parse(line)
	if !ok {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	l.seen = true
	l.evs = append(l.evs, ev)
	if strings.HasPrefix(line, stepLoopPrefix) {
		l.lastLoop = line
	}
	rest := strings.TrimPrefix(line, stepLoopPrefix)
	switch ev.Kind {
	case runlog.RunStart:
		if l.OnRun != nil {
			l.OnRun(ev.Run, ev.Why)
		}
	case runlog.StepBegin:
		l.held = false
		l.set("working", "", "step "+strconv.Itoa(ev.Step)+" · "+ev.Item+" "+ev.Title)
	case runlog.UsageWait:
		if !l.held {
			l.set("idle", "", "usage limit · resumes "+ev.Until)
		}
	case runlog.LookAgain, runlog.Idle, runlog.DirtyTree:
		if !l.held {
			l.set("idle", "", rest)
		}
	case runlog.ItemWaits:
		l.held = true
		l.set("blocked", "question", ev.Item+" waits on you")
	}
}

// Exit reports the end of the engine with its exit code. It returns the final
// line for the outcome: the last run-ending line or, on exit 2 with none, the
// last "step-loop: " line. It emits the closing record only when the engine
// printed loop lines (this is cosmetic: hc clears status on exit).
func (l *Lines) Exit(code int) string {
	l.mu.Lock()
	defer l.mu.Unlock()
	final := ""
	if fe, ok := runlog.Final(l.evs); ok {
		final = fe.Raw
	} else if code == 2 {
		final = l.lastLoop
	}
	if !l.seen {
		return final
	}
	rest := strings.TrimPrefix(final, stepLoopPrefix)
	switch code {
	case 0:
		l.set("done", "", "done")
	case 2, 3:
		l.set("idle", "", rest)
	default:
		if rest == "" {
			rest = "exit " + strconv.Itoa(code)
		}
		l.set("error", "", rest)
	}
	return final
}

// ParseLog parses a wrapper log (raw pty bytes) with the same cleaning.
func ParseLog(path string) ([]runlog.Event, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var evs []runlog.Event
	br := bufio.NewReader(f)
	for {
		line, err := br.ReadString('\n')
		if ev, ok := runlog.Parse(Clean(line)); ok {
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
