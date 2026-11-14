// Package procscan reads a /proc tree (docs/input-shapes.md section 1). It
// only reads; the proc root is injected so tests never touch the real /proc.
package procscan

import (
	"bytes"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// Proc is one process.
type Proc struct {
	PID, PPID, PGID int
	Argv            []string
	Cwd             string
	Env             map[string]string // only STEP_LOOP_FROZEN, LOOP_REPO, STEP_LOOP_*; bash only
	Start           time.Time
}

// Scan reads every numeric directory of procRoot. A pid that vanishes
// mid-scan is skipped; an unreadable cwd or environ is left empty.
func Scan(procRoot string) ([]Proc, error) {
	entries, err := os.ReadDir(procRoot)
	if err != nil {
		return nil, err
	}
	btime := readBtime(procRoot)
	var out []Proc
	for _, e := range entries {
		pid, err := strconv.Atoi(e.Name())
		if err != nil || pid <= 0 {
			continue
		}
		if p, ok := readProc(procRoot, pid, btime); ok {
			out = append(out, p)
		}
	}
	return out, nil
}

func readBtime(procRoot string) int64 {
	b, err := os.ReadFile(filepath.Join(procRoot, "stat"))
	if err != nil {
		return 0
	}
	for _, line := range strings.Split(string(b), "\n") {
		if f := strings.Fields(line); len(f) == 2 && f[0] == "btime" {
			n, _ := strconv.ParseInt(f[1], 10, 64)
			return n
		}
	}
	return 0
}

func readProc(procRoot string, pid int, btime int64) (Proc, bool) {
	dir := filepath.Join(procRoot, strconv.Itoa(pid))
	stat, err := os.ReadFile(filepath.Join(dir, "stat"))
	if err != nil {
		return Proc{}, false
	}
	// comm may contain ") (" and spaces: the fields start after the last ')'.
	s := string(stat)
	i := strings.LastIndexByte(s, ')')
	if i < 0 {
		return Proc{}, false
	}
	f := strings.Fields(s[i+1:]) // f[0] is field 3 (state)
	if len(f) < 3 {
		return Proc{}, false
	}
	ppid, err1 := strconv.Atoi(f[1])
	pgid, err2 := strconv.Atoi(f[2])
	if err1 != nil || err2 != nil {
		return Proc{}, false
	}
	p := Proc{PID: pid, PPID: ppid, PGID: pgid}
	if len(f) > 19 { // field 22, starttime, in clock ticks (100 Hz)
		if ticks, err := strconv.ParseInt(f[19], 10, 64); err == nil {
			p.Start = time.Unix(btime, 0).Add(time.Duration(ticks) * 10 * time.Millisecond)
		}
	}
	cmd, err := os.ReadFile(filepath.Join(dir, "cmdline"))
	if err != nil {
		return Proc{}, false
	}
	p.Argv = splitNUL(cmd)
	if c, err := os.Readlink(filepath.Join(dir, "cwd")); err == nil {
		p.Cwd = c
	}
	if len(p.Argv) > 0 && filepath.Base(p.Argv[0]) == "bash" {
		if env, err := os.ReadFile(filepath.Join(dir, "environ")); err == nil {
			p.Env = filterEnv(env)
		}
	}
	return p, true
}

func splitNUL(b []byte) []string {
	b = bytes.TrimSuffix(b, []byte{0})
	if len(b) == 0 {
		return nil
	}
	parts := bytes.Split(b, []byte{0})
	out := make([]string, len(parts))
	for i, x := range parts {
		out[i] = string(x)
	}
	return out
}

func filterEnv(b []byte) map[string]string {
	m := map[string]string{}
	for _, kv := range splitNUL(b) {
		k, v, ok := strings.Cut(kv, "=")
		if !ok {
			continue
		}
		if k == "STEP_LOOP_FROZEN" || k == "LOOP_REPO" || strings.HasPrefix(k, "STEP_LOOP_") {
			m[k] = v
		}
	}
	return m
}

// Tree indexes processes by parent.
type Tree struct {
	kids map[int][]Proc
}

// NewTree builds the parent index.
func NewTree(ps []Proc) *Tree {
	t := &Tree{kids: map[int][]Proc{}}
	for _, p := range ps {
		t.kids[p.PPID] = append(t.kids[p.PPID], p)
	}
	return t
}

// Children returns the direct children of pid.
func (t *Tree) Children(pid int) []Proc { return t.kids[pid] }

// Descendants returns every process below pid, breadth first, not pid itself.
func (t *Tree) Descendants(pid int) []Proc {
	seen := map[int]bool{pid: true}
	var out []Proc
	queue := []int{pid}
	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]
		for _, c := range t.kids[cur] {
			if seen[c.PID] {
				continue
			}
			seen[c.PID] = true
			out = append(out, c)
			queue = append(queue, c.PID)
		}
	}
	return out
}

func isStepClaude(p Proc) bool {
	if len(p.Argv) == 0 || filepath.Base(p.Argv[0]) != "claude" {
		return false
	}
	for _, a := range p.Argv[1:] {
		if a == "-p" {
			return true
		}
	}
	return false
}

// StepName returns the element after --name when p is a step claude
// (argv[0] base claude, -p present).
func StepName(p Proc) (string, bool) {
	if !isStepClaude(p) {
		return "", false
	}
	for i, a := range p.Argv {
		if a == "--name" && i+1 < len(p.Argv) {
			return p.Argv[i+1], true
		}
	}
	return "", false
}

// IsResume reports a step claude started with --resume <sid> (IS section 1).
// An interactive "claude --resume" has no -p and is not a step.
func IsResume(p Proc) bool {
	if _, ok := StepName(p); !ok {
		return false
	}
	for _, a := range p.Argv {
		if a == "--resume" {
			return true
		}
	}
	return false
}
