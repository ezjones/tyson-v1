// Package commits counts commits per repo per local day from read-only git
// (spec section 6.6). It only ever asks git for `log`.
package commits

import (
	"bytes"
	"context"
	"strconv"
	"sync"
	"time"
)

const (
	commitDays = 30
	cacheFor   = 10 * time.Minute
)

// Git runs read-only git in dir; api.GitCLI is the real one.
type Git interface {
	Run(ctx context.Context, dir string, args ...string) ([]byte, error)
}

// Repo is a known repo: its short name and directory.
type Repo struct{ Name, Dir string }

// Day is one local day (YYYY-MM-DD) and its commit count.
type Day struct {
	Day string `json:"day"`
	N   int    `json:"n"`
}

// RepoDays is one repo's last commitDays days, oldest first, zero days kept.
type RepoDays struct {
	Repo string `json:"repo"`
	Days []Day  `json:"days"`
}

type entry struct {
	at   time.Time
	days []Day
}

// Counter counts commits, caching each repo for ten minutes.
type Counter struct {
	git  Git
	now  func() time.Time
	logf func(string, ...any)

	mu    sync.Mutex
	cache map[string]entry
}

// New returns a Counter. now is the clock (its location decides the day
// boundary); logf may be nil.
func New(git Git, now func() time.Time, logf func(string, ...any)) *Counter {
	if now == nil {
		now = time.Now
	}
	if logf == nil {
		logf = func(string, ...any) {}
	}
	return &Counter{git: git, now: now, logf: logf, cache: map[string]entry{}}
}

// Count returns the per-day commit counts of every repo whose git works; a
// repo whose git fails is logged and left out.
func (c *Counter) Count(ctx context.Context, repos []Repo) []RepoDays {
	out := []RepoDays{}
	now := c.now()
	for _, r := range repos {
		c.mu.Lock()
		e, ok := c.cache[r.Dir]
		c.mu.Unlock()
		if !ok || now.Sub(e.at) >= cacheFor || now.Before(e.at) {
			raw, err := c.git.Run(ctx, r.Dir, "log", "--all", "--since=30.days", "--format=%H%x09%ct")
			if err != nil {
				c.logf("commits: %s: %v (skipped)", r.Dir, err)
				continue
			}
			e = entry{at: now, days: bucket(raw, now)}
			c.mu.Lock()
			c.cache[r.Dir] = e
			c.mu.Unlock()
		}
		out = append(out, RepoDays{Repo: r.Name, Days: append([]Day(nil), e.days...)})
	}
	return out
}

// bucket counts the distinct SHAs of a log by the day of their commit time in
// now's location, for the commitDays days ending today.
func bucket(raw []byte, now time.Time) []Day {
	loc := now.Location()
	y, m, d := now.Date()
	today := time.Date(y, m, d, 0, 0, 0, 0, loc)
	days := make([]Day, commitDays)
	idx := map[string]int{}
	for i := range days {
		s := today.AddDate(0, 0, i-(commitDays-1)).Format("2006-01-02")
		days[i].Day = s
		idx[s] = i
	}
	seen := map[string]bool{}
	for _, ln := range bytes.Split(raw, []byte("\n")) {
		sha, ts, ok := bytes.Cut(bytes.TrimSpace(ln), []byte("\t"))
		if !ok || seen[string(sha)] {
			continue
		}
		sec, err := strconv.ParseInt(string(ts), 10, 64)
		if err != nil {
			continue
		}
		seen[string(sha)] = true
		if i, ok := idx[time.Unix(sec, 0).In(loc).Format("2006-01-02")]; ok {
			days[i].N++
		}
	}
	return days
}
