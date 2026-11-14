package ptyx

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// Member is one process of a tree. Start is the stat starttime in clock
// ticks; together with PID it identifies a process across pid reuse.
type Member struct {
	PID, PGID int
	Start     uint64
}

type entry struct {
	Member
	ppid int
}

func readEntry(procRoot string, pid int) (entry, bool) {
	b, err := os.ReadFile(filepath.Join(procRoot, strconv.Itoa(pid), "stat"))
	if err != nil {
		return entry{}, false
	}
	s := string(b)
	i := strings.LastIndexByte(s, ')') // comm may contain ')' and spaces
	if i < 0 {
		return entry{}, false
	}
	f := strings.Fields(s[i+1:]) // f[0] is field 3 (state)
	if len(f) < 20 {
		return entry{}, false
	}
	ppid, e1 := strconv.Atoi(f[1])
	pgid, e2 := strconv.Atoi(f[2])
	start, e3 := strconv.ParseUint(f[19], 10, 64)
	if e1 != nil || e2 != nil || e3 != nil {
		return entry{}, false
	}
	return entry{Member{pid, pgid, start}, ppid}, true
}

// Tree returns root and every descendant, found by walking PPid over
// <procRoot>/*/stat. It errors if root itself is not there.
func Tree(procRoot string, root int) ([]Member, error) {
	dirs, err := os.ReadDir(procRoot)
	if err != nil {
		return nil, err
	}
	kids := map[int][]entry{}
	var rootEntry *entry
	for _, d := range dirs {
		pid, err := strconv.Atoi(d.Name())
		if err != nil || pid <= 0 {
			continue
		}
		e, ok := readEntry(procRoot, pid)
		if !ok {
			continue // vanished mid-scan
		}
		if pid == root {
			c := e
			rootEntry = &c
		}
		kids[e.ppid] = append(kids[e.ppid], e)
	}
	if rootEntry == nil {
		return nil, fmt.Errorf("ptyx: pid %d not found in %s", root, procRoot)
	}
	out := []Member{rootEntry.Member}
	seen := map[int]bool{root: true}
	for q := []int{root}; len(q) > 0; q = q[1:] {
		for _, c := range kids[q[0]] {
			if !seen[c.PID] {
				seen[c.PID] = true
				out = append(out, c.Member)
				q = append(q, c.PID)
			}
		}
	}
	return out, nil
}

// TerminateTree stops root's descendants (never root, never root's process
// group): SIGTERM to every group and pid of a first snapshot, then at
// deadline SIGKILL to every pid of either snapshot that still exists with the
// same Start. kill is syscall.Kill in production.
func TerminateTree(procRoot string, root int, deadline time.Time, kill func(pid int, sig syscall.Signal) error) error {
	rootEntry, ok := readEntry(procRoot, root)
	if !ok {
		return fmt.Errorf("ptyx: pid %d not found in %s", root, procRoot)
	}
	snapshot := func() ([]Member, error) {
		ms, err := Tree(procRoot, root)
		if err != nil {
			return nil, err
		}
		out := ms[:0]
		for _, m := range ms {
			if m.PID != root && m.PGID != rootEntry.PGID {
				out = append(out, m)
			}
		}
		return out, nil
	}
	first, err := snapshot()
	if err != nil {
		return err
	}
	pgids := map[int]bool{}
	for _, m := range first {
		pgids[m.PGID] = true
	}
	var gl []int
	for g := range pgids {
		gl = append(gl, g)
	}
	sort.Ints(gl)
	for _, g := range gl {
		_ = kill(-g, syscall.SIGTERM)
	}
	for _, m := range first {
		_ = kill(m.PID, syscall.SIGTERM)
	}

	if d := time.Until(deadline); d > 0 {
		time.Sleep(d)
	}
	second, err := snapshot()
	if err != nil {
		second = nil // root gone: still KILL what the first walk found
	}
	want := map[int]uint64{}
	for _, m := range first {
		want[m.PID] = m.Start
	}
	for _, m := range second {
		if _, dup := want[m.PID]; !dup {
			want[m.PID] = m.Start
		}
	}
	var order []int
	for pid := range want {
		order = append(order, pid)
	}
	sort.Ints(order)
	for _, pid := range order {
		if e, ok := readEntry(procRoot, pid); ok && e.Start == want[pid] {
			_ = kill(pid, syscall.SIGKILL)
		}
	}
	return nil
}
