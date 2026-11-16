// Package paths holds the injected filesystem roots, the Claude Code project
// slug rule, and the run.log clock rules.
package paths

import (
	"os"
	"path/filepath"
	"strconv"
	"time"
)

// Roots carries every filesystem root the monitor reads or writes. Tests build
// their own Roots under t.TempDir(); only Default() points at the machine.
type Roots struct {
	GitRepos       string
	ClaudeProjects string
	Proc           string
	Home           string
	RuntimeDir     string
	ConfigDir      string // $XDG_CONFIG_HOME or ~/.config
	CacheDir       string
	StateDir       string // ~/.local/state/tyson-loop
	ShareDir       string // ~/.local/share/tyson-loop
	Now            func() time.Time
}

// Default returns the roots for this machine.
func Default() Roots {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		home = os.Getenv("HOME")
	}
	run := os.Getenv("XDG_RUNTIME_DIR")
	if run == "" {
		run = "/run/user/" + strconv.Itoa(os.Getuid())
	}
	cfg := os.Getenv("XDG_CONFIG_HOME")
	if cfg == "" {
		cfg = filepath.Join(home, ".config")
	}
	return Roots{
		ConfigDir:      cfg,
		GitRepos:       filepath.Join(home, "gitrepos"),
		ClaudeProjects: filepath.Join(home, ".claude", "projects"),
		Proc:           "/proc",
		Home:           home,
		RuntimeDir:     run,
		CacheDir:       filepath.Join(home, ".cache", "tyson-loop"),
		StateDir:       filepath.Join(home, ".local", "state", "tyson-loop"),
		ShareDir:       filepath.Join(home, ".local", "share", "tyson-loop"),
		Now:            time.Now,
	}
}

// Slug maps every byte outside [A-Za-z0-9] to '-', the way Claude Code names
// a project directory from the cwd.
func Slug(absPath string) string {
	b := []byte(absPath)
	for i, c := range b {
		switch {
		case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', c >= '0' && c <= '9':
		default:
			b[i] = '-'
		}
	}
	return string(b)
}

// parseHHMM reads a bare "HH:MM".
func parseHHMM(s string) (h, m int, ok bool) {
	if len(s) != 5 || s[2] != ':' {
		return 0, 0, false
	}
	h, err1 := strconv.Atoi(s[:2])
	m, err2 := strconv.Atoi(s[3:])
	if err1 != nil || err2 != nil || h < 0 || h > 23 || m < 0 || m > 59 {
		return 0, 0, false
	}
	return h, m, true
}

// Clock turns the bare local HH:MM times of one run.log into full times,
// anchored on the run id's date and rolling forward a day whenever a time is
// earlier than the one before it.
type Clock struct {
	base   time.Time // midnight of the run id's date, local; zero if the id is bad
	days   int
	prev   int // minutes of the previous time, -1 before the first
	hasRun bool
}

// NewClock reads a run id of the form YYYYMMDD-HHMMSS.
func NewClock(runID string) *Clock {
	c := &Clock{prev: -1}
	t, err := time.ParseInLocation("20060102-150405", runID, time.Local)
	if err != nil {
		return c
	}
	c.base = time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.Local)
	c.hasRun = true
	return c
}

// At returns the time for hhmm. Call it once per line, in file order. It
// returns the zero time for a bad hhmm or a bad run id.
func (c *Clock) At(hhmm string) time.Time {
	h, m, ok := parseHHMM(hhmm)
	if !ok || !c.hasRun {
		return time.Time{}
	}
	mins := h*60 + m
	if c.prev >= 0 && mins < c.prev {
		c.days++
	}
	c.prev = mins
	d := c.base.AddDate(0, 0, c.days)
	return time.Date(d.Year(), d.Month(), d.Day(), h, m, 0, 0, time.Local)
}

// Next returns the first local time of day hhmm strictly after `after`, in
// after's location. It returns the zero time for a bad hhmm.
func Next(hhmm string, after time.Time) time.Time {
	h, m, ok := parseHHMM(hhmm)
	if !ok {
		return time.Time{}
	}
	loc := after.Location()
	t := time.Date(after.Year(), after.Month(), after.Day(), h, m, 0, 0, loc)
	for !t.After(after) {
		t = time.Date(t.Year(), t.Month(), t.Day()+1, h, m, 0, 0, loc)
	}
	return t
}
