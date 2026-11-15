// Package engine tells which loop engine a process is (docs/input-shapes.md
// section 1) and finds every running loop, started by hc or by hand. It only
// reads: no signals, no writes into repos or run folders.
package engine

import (
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/ezjones/tyson-loop/internal/paths"
	"github.com/ezjones/tyson-loop/internal/procscan"
)

// Info describes one loop.
type Info struct {
	Family   string // shared, mediakit or own
	Repo     string // the main checkout's base name
	RepoDir  string
	Host     string // the Crafted repo of a mediakit item
	Run      string
	RunDir   string
	Scope    string
	Note     string
	Source   string // hc (started by tyson start) or legacy
	Terminal string // hc loops only
	LoopID   string // hc loops only
	Runner   string // from start.json: hc, tmux; empty means hc
	LogPath  string // the wrapper log, hc loops only
	PID      int
	Started  time.Time
}

// Family is one engine kind.
type Family interface {
	Name() string
	HasRunLog() bool
	Match(p procscan.Proc) bool
	Describe(p procscan.Proc, t *procscan.Tree, roots paths.Roots) (Info, error)
	// Workdir is the dir whose slug holds the step transcripts of item.
	Workdir(info Info, item string) string
}

// Families returns shared, mediakit and own. The first match wins.
func Families() []Family { return []Family{sharedFamily{}, mediakitFamily{}, ownFamily{}} }

// byName finds a family by its Name.
func byName(name string) Family {
	for _, f := range Families() {
		if f.Name() == name {
			return f
		}
	}
	return nil
}

// norm resolves a relative argv[1] against the process's cwd. A relative
// script with no cwd stays relative (and so matches nothing).
func norm(p procscan.Proc) procscan.Proc {
	if len(p.Argv) < 2 || filepath.IsAbs(p.Argv[1]) || p.Cwd == "" {
		return p
	}
	argv := append([]string(nil), p.Argv...)
	argv[1] = filepath.Join(p.Cwd, argv[1])
	p.Argv = argv
	return p
}

func hasPick(argv []string) bool {
	for _, a := range argv {
		if a == "--pick" {
			return true
		}
	}
	return false
}

// bashScript reports a bash process running an absolute script, and gives the
// script path. --pick runs are never engines.
func bashScript(p procscan.Proc) (string, bool) {
	p = norm(p)
	if len(p.Argv) < 2 || filepath.Base(p.Argv[0]) != "bash" || hasPick(p.Argv) || !filepath.IsAbs(p.Argv[1]) {
		return "", false
	}
	return filepath.Clean(p.Argv[1]), true
}

// ownScript gives the repo dir of a <repo>/tools/step-loop.sh process.
func ownScript(p procscan.Proc) (string, bool) {
	s, ok := bashScript(p)
	if !ok || !strings.HasSuffix(s, "/tools/step-loop.sh") {
		return "", false
	}
	return filepath.Dir(filepath.Dir(s)), true
}

var scopeRe = regexp.MustCompile(`^[A-Za-z0-9._-]+(#\d+)?$`)

// stepRun reads the run id from the name of a step claude below pid.
func stepRun(t *procscan.Tree, pid int) string {
	for _, d := range t.Descendants(pid) {
		if n, ok := procscan.StepName(d); ok {
			f := strings.Fields(n)
			if len(f) >= 2 && f[0] == "step-loop" {
				return f[1]
			}
		}
	}
	return ""
}

// ownRun finds the run of an engine with no run id in its argv: a STEP file
// holding the pid (mediakit), a child's step name, else the newest run dir
// modified after the process started.
func ownRun(p procscan.Proc, t *procscan.Tree, repoDir string, useStep bool) (run, runDir string) {
	runs := listRuns(repoDir, p.Start)
	if useStep {
		for i := len(runs) - 1; i >= 0; i-- {
			if runs[i].StepPID == p.PID {
				return runs[i].ID, runs[i].Dir
			}
		}
	}
	if r := stepRun(t, p.PID); r != "" {
		return r, filepath.Join(repoDir, ".superpowers", "loop", r)
	}
	if len(runs) > 0 {
		r := runs[len(runs)-1]
		return r.ID, r.Dir
	}
	return "", ""
}
