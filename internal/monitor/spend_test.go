package monitor

import (
	"path/filepath"
	"strings"
	"context"
	"testing"
	"time"
)

func spendOf(s SpendResult, repo, day string) (float64, bool) {
	for _, r := range s.Repos {
		if r.Repo != repo {
			continue
		}
		for _, d := range r.Days {
			if d.Day == day {
				return d.Cost, true
			}
		}
	}
	return 0, false
}

// The fixture: a run that starts 2026-11-15 at 23:40 (the run id), whose steps
// end 23:55 (day 15), 00:20 (day 16, the clock went backwards) and 09:00
// (day 16); step 3 has an unknown cost.
func TestSpendSumsFixtureByDay(t *testing.T) {
	m := newMachine(t)
	m.now = time.Date(2026, 11, 17, 10, 0, 0, 0, time.Local)
	m.roots.Now = func() time.Time { return m.now }
	id := "20261115-234000"
	dir := m.run("shimmer", id,
		startLine("shimmer", id, "all"),
		"step-loop: step 1 on #1 (Task 1: a), coordinator opus, started 23:41",
		"step-loop: step 1 ended 23:55, rc=0, cost $0.50: LOOP: CONTINUE",
		"step-loop: step 2 on #2 (Task 2: b), coordinator opus, started 00:01",
		"step-loop: step 2 ended 00:20, rc=0, cost $1.25: LOOP: CONTINUE",
		"step-loop: step 3 on #3 (Task 3: c), coordinator opus, started 08:00",
		"step-loop: step 3 ended 09:00, rc=0, cost $0.75: LOOP: CONTINUE",
		"step-loop: step 4 on #4 (Task 4: d), coordinator opus, started 09:01",
		"step-loop: step 4 ended 09:10, rc=0, cost $?: LOOP: CONTINUE",
	)
	m.age(dir, time.Hour)
	// A run older than the window is not read.
	oid := "20261101-100000"
	od := m.run("shimmer", oid, startLine("shimmer", oid, "all"),
		"step-loop: step 1 on #1 (Task 1: a), coordinator opus, started 10:01",
		"step-loop: step 1 ended 10:09, rc=0, cost $9.00: LOOP: CONTINUE")
	m.age(od, 10*24*time.Hour)

	mon := New(m.roots, m.cache(nil), "")
	if err := mon.Poll(context.Background()); err != nil {
		t.Fatal(err)
	}
	s := mon.Spend()
	if s.Days != spendDays {
		t.Fatalf("days = %d", s.Days)
	}
	if c, ok := spendOf(s, "shimmer", "2026-11-15"); !ok || c != 0.50 {
		t.Errorf("15th = %v %v", c, ok)
	}
	if c, ok := spendOf(s, "shimmer", "2026-11-16"); !ok || c != 2.00 {
		t.Errorf("16th = %v %v (unknown cost must not count)", c, ok)
	}
	if c, ok := spendOf(s, "shimmer", "2026-11-17"); !ok || c != 0 {
		t.Errorf("17th = %v %v", c, ok)
	}
	if _, ok := spendOf(s, "shimmer", "2026-11-01"); ok {
		t.Error("a day outside the 7-day window is listed")
	}
	if len(s.Repos[0].Days) != spendDays {
		t.Errorf("days listed = %d", len(s.Repos[0].Days))
	}
}

func TestSpendNothingKnownIsEmpty(t *testing.T) {
	m := newMachine(t)
	mon := New(m.roots, m.cache(nil), "")
	s := mon.Spend()
	if s.Repos == nil || len(s.Repos) != 0 {
		t.Fatalf("%+v", s)
	}
}

func TestIgnoreLeavesRepoOutOfSpendButNotLoops(t *testing.T) {
	m := newMachine(t)
	m.roots.ConfigDir = filepath.Join(filepath.Dir(m.roots.GitRepos), "cfg")
	m.write(filepath.Join(m.roots.ConfigDir, "tyson", "ignore.conf"), "atlas\n")
	for _, repo := range []string{"atlas", "shimmer"} {
		id := m.runID(time.Hour)
		dir := m.run(repo, id,
			startLine(repo, id, "all"),
			"step-loop: step 1 on #1 (Task 1: a), coordinator opus, started 10:01",
			"step-loop: step 1 ended 10:09, rc=0, cost $1.00: LOOP: CONTINUE")
		m.age(dir, time.Minute)
	}
	mon := New(m.roots, m.cache(nil), "")
	if err := mon.Poll(context.Background()); err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, r := range mon.Spend().Repos {
		names = append(names, r.Repo)
	}
	if strings.Join(names, " ") != "shimmer" {
		t.Errorf("spend repos = %v, want [shimmer]", names)
	}
	// Loops are not filtered: the hub is where a loop in an ignored repo is stopped.
	var inAtlas bool
	for _, l := range mon.Snapshot() {
		if strings.Contains(l.Repo, "atlas") {
			inAtlas = true
		}
	}
	if !inAtlas {
		t.Errorf("loop in ignored repo missing from Snapshot: %+v", mon.Snapshot())
	}
}
