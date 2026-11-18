package commits

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"
)

type fakeGit struct {
	mu    sync.Mutex
	out   map[string]string
	fail  map[string]bool
	calls [][]string // dir, args...
}

func (f *fakeGit) Run(_ context.Context, dir string, args ...string) ([]byte, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, append([]string{dir}, args...))
	if f.fail[dir] {
		return nil, errors.New("not a git repo")
	}
	return []byte(f.out[dir]), nil
}

var zone = time.FixedZone("T", 5*3600)

// now is 2026-11-17 10:00 in zone.
func clock() func() time.Time {
	t := time.Date(2026, 11, 17, 10, 0, 0, 0, zone)
	return func() time.Time { return t }
}

func at(y int, mo time.Month, d, h, mi, s int) int64 {
	return time.Date(y, mo, d, h, mi, s, 0, zone).Unix()
}

func line(sha string, ct int64) string { return fmt.Sprintf("%s\t%d\n", sha, ct) }

func dayN(r RepoDays, day string) int {
	for _, d := range r.Days {
		if d.Day == day {
			return d.N
		}
	}
	return -1
}

func TestGitArgv(t *testing.T) {
	g := &fakeGit{out: map[string]string{}}
	c := New(g, clock(), nil)
	c.Count(context.Background(), []Repo{{Name: "shimmer", Dir: "/r/shimmer"}})
	want := [][]string{{"/r/shimmer", "log", "--all", "--since=30.days", "--format=%H%x09%ct"}}
	if !reflect.DeepEqual(g.calls, want) {
		t.Fatalf("calls = %q, want %q", g.calls, want)
	}
}

func TestShapeIs30DaysOldestFirstZeroFilled(t *testing.T) {
	g := &fakeGit{out: map[string]string{"/r/a": line("a1", at(2026, 11, 17, 9, 0, 0))}}
	got := New(g, clock(), nil).Count(context.Background(), []Repo{{Name: "a", Dir: "/r/a"}})
	if len(got) != 1 || got[0].Repo != "a" || len(got[0].Days) != commitDays {
		t.Fatalf("got %+v", got)
	}
	if got[0].Days[0].Day != "2026-10-19" || got[0].Days[29].Day != "2026-11-17" {
		t.Fatalf("range %s..%s", got[0].Days[0].Day, got[0].Days[29].Day)
	}
	if dayN(got[0], "2026-11-17") != 1 || dayN(got[0], "2026-11-16") != 0 {
		t.Fatalf("%+v", got[0].Days)
	}
}

func TestDedupeBySHAAcrossBranches(t *testing.T) {
	ct := at(2026, 11, 16, 12, 0, 0)
	out := line("aaa", ct) + line("bbb", ct) + line("aaa", ct) + "\n"
	g := &fakeGit{out: map[string]string{"/r/a": out}}
	got := New(g, clock(), nil).Count(context.Background(), []Repo{{Name: "a", Dir: "/r/a"}})
	if n := dayN(got[0], "2026-11-16"); n != 2 {
		t.Fatalf("n = %d, want 2", n)
	}
}

func TestBucketsByLocalDayAcrossMidnight(t *testing.T) {
	out := line("a", at(2026, 11, 15, 23, 59, 59)) + line("b", at(2026, 11, 16, 0, 0, 1)) +
		line("c", at(2026, 11, 16, 23, 30, 0))
	g := &fakeGit{out: map[string]string{"/r/a": out}}
	got := New(g, clock(), nil).Count(context.Background(), []Repo{{Name: "a", Dir: "/r/a"}})
	if dayN(got[0], "2026-11-15") != 1 || dayN(got[0], "2026-11-16") != 2 {
		t.Fatalf("%+v", got[0].Days)
	}
}

func TestFailingRepoSkippedAndLogged(t *testing.T) {
	g := &fakeGit{out: map[string]string{"/r/ok": line("a", at(2026, 11, 17, 1, 0, 0))}, fail: map[string]bool{"/r/bad": true}}
	var logs []string
	c := New(g, clock(), func(f string, a ...any) { logs = append(logs, fmt.Sprintf(f, a...)) })
	got := c.Count(context.Background(), []Repo{{Name: "bad", Dir: "/r/bad"}, {Name: "ok", Dir: "/r/ok"}})
	if len(got) != 1 || got[0].Repo != "ok" {
		t.Fatalf("got %+v", got)
	}
	if len(logs) != 1 || !strings.Contains(logs[0], "/r/bad") {
		t.Fatalf("logs = %q", logs)
	}
}

func TestCacheTenMinutes(t *testing.T) {
	now := time.Date(2026, 11, 17, 10, 0, 0, 0, zone)
	g := &fakeGit{out: map[string]string{"/r/a": line("a", at(2026, 11, 17, 9, 0, 0))}}
	c := New(g, func() time.Time { return now }, nil)
	repos := []Repo{{Name: "a", Dir: "/r/a"}}
	c.Count(context.Background(), repos)
	now = now.Add(9 * time.Minute)
	c.Count(context.Background(), repos)
	if len(g.calls) != 1 {
		t.Fatalf("calls within 10 min = %d, want 1", len(g.calls))
	}
	now = now.Add(2 * time.Minute)
	c.Count(context.Background(), repos)
	if len(g.calls) != 2 {
		t.Fatalf("calls after 10 min = %d, want 2", len(g.calls))
	}
}
