package wrap

import (
	"encoding/base64"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"testing"

	"github.com/ezjones/tyson-loop/internal/runlog"
)

// Synthetic lines copied from the shapes in docs/input-shapes.md section 3.
const (
	lnRunStart  = "step-loop: run 20261113-220227 over canvas in /h/repo, logs in /h/repo/.superpowers/loop/20261113-220227 (touch /h/repo/.superpowers/loop/20261113-220227/STOP to stop after a step)"
	lnStepBegin = "step-loop: step 14 on #165 (Canvas: Task 16: perf, e2e), coordinator sonnet, started 10:49"
	lnStepEnd   = "step-loop: step 14 ended 11:20, rc=0, cost $0.69: LOOP: CONTINUE"
	lnUsage     = "step-loop: usage limit: You've hit your 5-hour limit · resets 2:20pm (America/New_York); waiting until 14:22"
	lnItemWaits = "step-loop: #165 waits on you: https://github.com/o/r/issues/165"
	lnDone      = "step-loop: nothing in canvas is open; done"
	lnBlocked   = "step-loop: step 3 ended 10:00, rc=0, cost $0.5: LOOP: BLOCKED needs a decision"
)

var oscRe = regexp.MustCompile("\x1b\\]7501;([^\x1b]*)\x1b\\\\")

func oscFields(t *testing.T, s string) []string {
	t.Helper()
	var out []string
	for _, m := range oscRe.FindAllStringSubmatch(s, -1) {
		out = append(out, m[1])
	}
	return out
}

func b64(s string) string { return base64.StdEncoding.EncodeToString([]byte(s)) }

func TestCleanANSIAndCRLF(t *testing.T) {
	cases := map[string]string{
		"\x1b[1;32mstep-loop: ok\x1b[0m\r\n":                "step-loop: ok\n",
		"a\x1b]0;title\x07b\x1b]7501;state=idle\x1b\\c\r\n": "abc\n",
		"\x1b[?25l\x1b[2Kplain\r":                           "plain",
		"no escapes":                                        "no escapes",
	}
	for in, want := range cases {
		if got := Clean(in); got != want {
			t.Errorf("Clean(%q) = %q, want %q", in, got, want)
		}
	}
}

func feedAll(l *Lines, lines ...string) {
	for _, s := range lines {
		l.Feed(s + "\r")
	}
}

func TestOSCStates(t *testing.T) {
	var got []string
	l := NewLines(func(osc string) { got = append(got, osc) })
	feedAll(l, lnRunStart, lnStepBegin, lnStepEnd, lnStepBegin) // second begin: no change
	feedAll(l, lnUsage, lnItemWaits)
	l.Exit(0)
	want := []string{
		"\x1b]7501;state=working:app=tyson:msg=" + b64("step 14 · #165 Canvas: Task 16: perf, e2e") + "\x1b\\",
		"\x1b]7501;state=idle:app=tyson:msg=" + b64("usage limit · resumes 14:22") + "\x1b\\",
		"\x1b]7501;state=blocked:kind=question:app=tyson:msg=" + b64("#165 waits on you") + "\x1b\\",
		"\x1b]7501;state=done:app=tyson:msg=" + b64("done") + "\x1b\\",
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("records:\n got %q\nwant %q", got, want)
	}
}

func TestOSCItemWaitsHoldsUntilStepBegin(t *testing.T) {
	var got []string
	l := NewLines(func(osc string) { got = append(got, osc) })
	feedAll(l, lnItemWaits, "step-loop: looking again in 30 min (11:50); answer on the board (board.sh resume) or touch /x/STOP")
	if len(got) != 1 || !strings.Contains(got[0], "state=blocked") {
		t.Fatalf("records = %q, want only the blocked one", got)
	}
	feedAll(l, lnStepBegin)
	if len(got) != 2 || !strings.Contains(got[1], "state=working") {
		t.Errorf("records = %q, want working after StepBegin", got)
	}
}

func TestOSCIdleMessageMinusPrefix(t *testing.T) {
	var got []string
	l := NewLines(func(osc string) { got = append(got, osc) })
	feedAll(l, "step-loop: looking again in 30 min (11:50); answer on the board (board.sh resume) or touch /x/STOP")
	want := "\x1b]7501;state=idle:app=tyson:msg=" + b64("looking again in 30 min (11:50); answer on the board (board.sh resume) or touch /x/STOP") + "\x1b\\"
	if len(got) != 1 || got[0] != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestFinalLineExit2NoReason(t *testing.T) {
	l := NewLines(func(string) {})
	feedAll(l, lnRunStart, lnStepBegin, lnBlocked)
	if got, want := l.Exit(2), lnBlocked; got != want {
		t.Errorf("final = %q, want the last step-loop line %q", got, want)
	}
	// A run-ending line wins over a later plain line.
	l = NewLines(func(string) {})
	feedAll(l, lnStepBegin, lnDone, "step-loop: sweep noise")
	if got, want := l.Exit(0), lnDone; got != want {
		t.Errorf("final = %q, want %q", got, want)
	}
}

func TestRunRecord(t *testing.T) {
	var run, dir string
	l := NewLines(func(string) {})
	l.OnRun = func(r, d string) { run, dir = r, d }
	feedAll(l, lnRunStart)
	if run != "20261113-220227" || dir != "/h/repo/.superpowers/loop/20261113-220227" {
		t.Errorf("OnRun = %q, %q", run, dir)
	}
	p := filepath.Join(t.TempDir(), "x.run.json")
	if err := writeRun(p, run, dir); err != nil {
		t.Fatal(err)
	}
	r2, d2, err := ReadRun(p)
	if err != nil || r2 != run || d2 != dir {
		t.Errorf("ReadRun = %q, %q, %v", r2, d2, err)
	}
	b, _ := os.ReadFile(p)
	if !strings.Contains(string(b), `"run"`) || !strings.Contains(string(b), `"runDir"`) {
		t.Errorf("record = %s", b)
	}
}

func TestParseLogRawPty(t *testing.T) {
	dir := t.TempDir()
	clean := lnRunStart + "\n" + lnStepBegin + "\n" + lnStepEnd + "\n" + lnDone + "\n"
	var raw strings.Builder
	for _, ln := range strings.Split(strings.TrimSuffix(clean, "\n"), "\n") {
		raw.WriteString("\x1b[1m\x1b[32m" + ln + "\x1b[0m\x1b]0;t\x07\r\n")
	}
	raw.WriteString("not a loop line\r\n")
	rawP, cleanP := filepath.Join(dir, "raw.log"), filepath.Join(dir, "clean.log")
	os.WriteFile(rawP, []byte(raw.String()), 0o600)
	os.WriteFile(cleanP, []byte(clean), 0o600)
	got, err := ParseLog(rawP)
	if err != nil {
		t.Fatal(err)
	}
	want, err := runlog.ParseFile(cleanP)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 4 || !reflect.DeepEqual(got, want) {
		t.Errorf("events differ:\n got %+v\nwant %+v", got, want)
	}
}

func TestWrapperEndToEndLines(t *testing.T) {
	logDir := filepath.Join(t.TempDir(), "logs", "L1")
	body := "printf '%s\\n' " + strings.Join([]string{
		shq(lnRunStart), shq(lnStepBegin), shq(lnItemWaits), shq(lnDone)}, " ") + "\nexit 0\n"
	eng := writeScript(t, "eng.sh", body)
	out, rc := runHelper(t, logDir, nil, eng)
	if rc != 0 {
		t.Fatalf("rc = %d", rc)
	}
	recs := oscFields(t, out)
	wantStates := []string{"state=working", "state=blocked:kind=question", "state=done"}
	if len(recs) != len(wantStates) {
		t.Fatalf("records = %q", recs)
	}
	for i, w := range wantStates {
		if !strings.HasPrefix(recs[i], w+":app=tyson:msg=") {
			t.Errorf("record %d = %q, want prefix %q", i, recs[i], w)
		}
	}
	// The record follows its own line.
	if i, j := strings.Index(out, lnStepBegin), strings.Index(out, "\x1b]7501;state=working"); i < 0 || j < i {
		t.Errorf("working record not after the step line: %q", out)
	}
	o, err := ReadOutcome(glob1(t, logDir, "*.outcome.json"))
	if err != nil || o.Final != lnDone {
		t.Errorf("outcome = %+v, %v; want final %q", o, err, lnDone)
	}
	run, rdir, err := ReadRun(glob1(t, logDir, "*.run.json"))
	if err != nil || run != "20261113-220227" || rdir != "/h/repo/.superpowers/loop/20261113-220227" {
		t.Errorf("run record = %q, %q, %v", run, rdir, err)
	}
	// The log keeps the engine's bytes only, without the OSC records.
	b, _ := os.ReadFile(glob1(t, logDir, "*.log"))
	if strings.Contains(string(b), "7501") {
		t.Errorf("log holds OSC records")
	}
}

func shq(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }
