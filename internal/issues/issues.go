// Package issues summarises the GitHub issues loops work on, through gh, with
// a cache, a call budget and per-repo backoff.
package issues

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/ezjones/tyson-loop/internal/model"
)

// ErrBudget means the gh call budget is spent and nothing is cached.
var ErrBudget = errors.New("issues: gh call budget spent")

// ErrBackoff means the repo is backing off after an error and nothing is cached.
var ErrBackoff = errors.New("issues: repo backing off")

const (
	ttl         = 5 * time.Minute
	budgetCalls = 20
	budgetSpan  = time.Minute
	maxBackoff  = 15 * time.Minute
	ghTimeout   = 20 * time.Second
)

// Runner runs gh with args and returns stdout.
type Runner interface {
	Run(ctx context.Context, args ...string) ([]byte, error)
}

// GH runs the real gh with a 20 s timeout.
type GH struct{}

// Run implements Runner.
func (GH) Run(ctx context.Context, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, ghTimeout)
	defer cancel()
	return exec.CommandContext(ctx, "gh", args...).Output()
}

type entry struct {
	issue   model.Issue
	fetched time.Time
	closed  bool
}

type waitEntry struct {
	items   []string
	fetched time.Time
}

// NeedIssue is one open issue labelled waiting-on-you.
type NeedIssue struct {
	Number    int    `json:"number"`
	Title     string `json:"title"`
	URL       string `json:"url"`
	UpdatedAt string `json:"updatedAt"`
}

type needEntry struct {
	items   []NeedIssue
	fetched time.Time
}

type progEntry struct {
	p       model.Progress
	fetched time.Time
}

type backoff struct {
	fails int
	until time.Time
}

// Cache holds summaries. It is safe for concurrent use. The mutex is never
// held while gh runs, so two callers asking for the same cold key may both
// call gh (each call is charged to the budget).
type Cache struct {
	r       Runner
	now     func() time.Time
	persist string

	mu      sync.Mutex
	issues  map[string]*entry
	waiting map[string]*waitEntry
	needs   map[string]*needEntry
	prog    map[string]*progEntry
	back    map[string]*backoff // by owner/repo
	calls   []time.Time         // gh calls in the rolling minute
}

// NewCache returns a Cache. Closed summaries are kept as JSON at persist
// ("" keeps them in memory only); a missing or garbled file is ignored.
func NewCache(r Runner, now func() time.Time, persist string) *Cache {
	c := &Cache{
		r: r, now: now, persist: persist,
		issues:  map[string]*entry{},
		waiting: map[string]*waitEntry{},
		needs:   map[string]*needEntry{},
		prog:    map[string]*progEntry{},
		back:    map[string]*backoff{},
	}
	if persist != "" {
		var m map[string]stored
		if b, err := os.ReadFile(persist); err == nil && json.Unmarshal(b, &m) == nil {
			for k, st := range m {
				c.issues[k] = &entry{issue: st.issue(), closed: true}
			}
		}
	}
	return c
}

func backoffFor(fails int) time.Duration {
	d := time.Minute
	for i := 1; i < fails; i++ {
		d *= 2
		if d >= maxBackoff {
			return maxBackoff
		}
	}
	return d
}

// reserve checks backoff and budget for repo and, when a call may go ahead,
// charges it. The caller holds c.mu.
func (c *Cache) reserve(repo string, now time.Time) error {
	if b := c.back[repo]; b != nil && now.Before(b.until) {
		return ErrBackoff
	}
	keep := c.calls[:0]
	for _, t := range c.calls {
		if now.Sub(t) < budgetSpan {
			keep = append(keep, t)
		}
	}
	c.calls = keep
	if len(c.calls) >= budgetCalls {
		return ErrBudget
	}
	c.calls = append(c.calls, now)
	return nil
}

// settle records the outcome of a call for repo. The caller holds c.mu.
func (c *Cache) settle(repo string, now time.Time, err error) {
	if err == nil {
		delete(c.back, repo)
		return
	}
	b := c.back[repo]
	if b == nil {
		b = &backoff{}
		c.back[repo] = b
	}
	b.fails++
	b.until = now.Add(backoffFor(b.fails))
}

// Summary returns the issue's summary. Stale values are served when the
// budget is spent or the repo is backing off; with nothing cached the error
// is returned. A failed gh call with a cached value returns that value.
func (c *Cache) Summary(ctx context.Context, owner, repo string, n int) (model.Issue, error) {
	key := fmt.Sprintf("%s/%s#%d", owner, repo, n)
	rk := owner + "/" + repo
	c.mu.Lock()
	now := c.now()
	e := c.issues[key]
	if e != nil && (e.closed || now.Sub(e.fetched) < ttl) {
		c.mu.Unlock()
		return e.issue, nil
	}
	if err := c.reserve(rk, now); err != nil {
		c.mu.Unlock()
		if e != nil {
			return e.issue, nil
		}
		return model.Issue{}, err
	}
	c.mu.Unlock()

	out, err := c.r.Run(ctx, "issue", "view", fmt.Sprint(n), "-R", rk, "--json",
		"title,url,state,labels,body,comments,projectItems")
	var is model.Issue
	closed := false
	if err == nil {
		is, closed, err = parseIssue(repo, n, out)
	}

	c.mu.Lock()
	c.settle(rk, c.now(), err)
	if err != nil {
		e = c.issues[key]
		c.mu.Unlock()
		if e != nil {
			return e.issue, nil
		}
		return model.Issue{}, err
	}
	c.issues[key] = &entry{issue: is, fetched: c.now(), closed: closed}
	var snap map[string]stored
	if closed && c.persist != "" {
		snap = map[string]stored{}
		for k, v := range c.issues {
			if v.closed {
				snap[k] = toStored(v.issue)
			}
		}
	}
	// Writing under the lock keeps two saves from racing on the temp file.
	if snap != nil {
		_ = writeAtomic(c.persist, snap)
	}
	c.mu.Unlock()
	return is, nil
}

// Waiting returns the open issues labelled waiting-on-you as "<repo>#<n>".
func (c *Cache) Waiting(ctx context.Context, owner, repo string) ([]string, error) {
	rk := owner + "/" + repo
	c.mu.Lock()
	now := c.now()
	e := c.waiting[rk]
	if e != nil && now.Sub(e.fetched) < ttl {
		c.mu.Unlock()
		return e.items, nil
	}
	if err := c.reserve(rk, now); err != nil {
		c.mu.Unlock()
		if e != nil {
			return e.items, nil
		}
		return nil, err
	}
	c.mu.Unlock()

	out, err := c.r.Run(ctx, "issue", "list", "-R", rk, "--label", "waiting-on-you",
		"--state", "open", "--json", "number")
	var items []string
	if err == nil {
		var rows []struct {
			Number int `json:"number"`
		}
		if err = json.Unmarshal(out, &rows); err == nil {
			items = []string{}
			for _, r := range rows {
				items = append(items, fmt.Sprintf("%s#%d", repo, r.Number))
			}
		}
	}

	c.mu.Lock()
	defer c.mu.Unlock()
	c.settle(rk, c.now(), err)
	if err != nil {
		if e := c.waiting[rk]; e != nil {
			return e.items, nil
		}
		return nil, err
	}
	c.waiting[rk] = &waitEntry{items: items, fetched: c.now()}
	return items, nil
}

// WaitingIssues returns the open issues labelled waiting-on-you with title,
// url and update time. It is cached like Waiting and served stale when the
// budget is spent, the repo is backing off or gh fails.
func (c *Cache) WaitingIssues(ctx context.Context, owner, repo string) ([]NeedIssue, error) {
	rk := owner + "/" + repo
	c.mu.Lock()
	now := c.now()
	e := c.needs[rk]
	if e != nil && now.Sub(e.fetched) < ttl {
		c.mu.Unlock()
		return e.items, nil
	}
	if err := c.reserve(rk, now); err != nil {
		c.mu.Unlock()
		if e != nil {
			return e.items, nil
		}
		return nil, err
	}
	c.mu.Unlock()

	out, err := c.r.Run(ctx, "issue", "list", "-R", rk, "--label", "waiting-on-you",
		"--state", "open", "--json", "number,title,url,updatedAt")
	var items []NeedIssue
	if err == nil {
		items = []NeedIssue{}
		err = json.Unmarshal(out, &items)
		if items == nil {
			items = []NeedIssue{}
		}
	}

	c.mu.Lock()
	defer c.mu.Unlock()
	c.settle(rk, c.now(), err)
	if err != nil {
		if e := c.needs[rk]; e != nil {
			return e.items, nil
		}
		return nil, err
	}
	c.needs[rk] = &needEntry{items: items, fetched: c.now()}
	return items, nil
}

var taskTitle = regexp.MustCompile(`: Task [0-9]+`)

// Progress counts the task issues (titles holding ": Task <n>") labelled plan,
// and how many of them are closed. Stale values are served when the budget is
// spent, the repo is backing off or gh fails; with nothing cached the error
// is returned.
func (c *Cache) Progress(ctx context.Context, owner, repo, plan string) (model.Progress, error) {
	rk := owner + "/" + repo
	key := rk + "|" + plan
	c.mu.Lock()
	now := c.now()
	e := c.prog[key]
	if e != nil && now.Sub(e.fetched) < ttl {
		c.mu.Unlock()
		return e.p, nil
	}
	if err := c.reserve(rk, now); err != nil {
		c.mu.Unlock()
		if e != nil {
			return e.p, nil
		}
		return model.Progress{}, err
	}
	c.mu.Unlock()

	out, err := c.r.Run(ctx, "issue", "list", "-R", rk, "--label", plan, "--state", "all",
		"--json", "number,state,title", "--limit", "1000")
	p := model.Progress{Plan: plan}
	if err == nil {
		var rows []struct {
			State string `json:"state"`
			Title string `json:"title"`
		}
		if err = json.Unmarshal(out, &rows); err == nil {
			for _, r := range rows {
				if !taskTitle.MatchString(r.Title) {
					continue
				}
				p.Total++
				if strings.EqualFold(r.State, "closed") {
					p.Done++
				}
			}
		}
	}

	c.mu.Lock()
	defer c.mu.Unlock()
	c.settle(rk, c.now(), err)
	if err != nil {
		if e := c.prog[key]; e != nil {
			return e.p, nil
		}
		return model.Progress{}, err
	}
	c.prog[key] = &progEntry{p: p, fetched: c.now()}
	return p, nil
}

// stored is the on-disk form of a closed summary. model.Issue marshals in the
// API's shape (arrays) and has no unmarshaller, so it is not used directly.
type stored struct {
	Ref, Title, URL, Status, Plan, Desc string
	Labels                              []string
	Accept                              []struct {
		Done bool
		Text string
	}
	LastWhen, LastWho, LastText string
}

func toStored(is model.Issue) stored {
	st := stored{Ref: is.Ref, Title: is.Title, URL: is.URL, Status: is.Status, Plan: is.Plan,
		Desc: is.Desc, Labels: is.Labels,
		LastWhen: is.Last.When, LastWho: is.Last.Who, LastText: is.Last.Text}
	for _, c := range is.Accept {
		st.Accept = append(st.Accept, struct {
			Done bool
			Text string
		}{c.Done, c.Text})
	}
	return st
}

func (st stored) issue() model.Issue {
	is := model.Issue{Ref: st.Ref, Title: st.Title, URL: st.URL, Status: st.Status, Plan: st.Plan,
		Desc: st.Desc, Labels: st.Labels,
		Last: model.Last{When: st.LastWhen, Who: st.LastWho, Text: st.LastText}}
	for _, c := range st.Accept {
		is.Accept = append(is.Accept, model.Criterion{Done: c.Done, Text: c.Text})
	}
	return is
}

var generic = map[string]bool{
	"bug": true, "enhancement": true, "documentation": true, "question": true,
	"waiting-on-you": true, "duplicate": true, "invalid": true, "wontfix": true,
	"accessibility": true, "help wanted": true, "good first issue": true,
}

func parseIssue(repo string, n int, b []byte) (model.Issue, bool, error) {
	var v struct {
		Title    string                  `json:"title"`
		URL      string                  `json:"url"`
		State    string                  `json:"state"`
		Body     string                  `json:"body"`
		Labels   []struct{ Name string } `json:"labels"`
		Comments []struct {
			CreatedAt string                 `json:"createdAt"`
			Author    struct{ Login string } `json:"author"`
			Body      string                 `json:"body"`
		} `json:"comments"`
		ProjectItems []struct {
			Status *struct{ Name string } `json:"status"`
		} `json:"projectItems"`
	}
	if err := json.Unmarshal(b, &v); err != nil {
		return model.Issue{}, false, err
	}
	is := model.Issue{Ref: fmt.Sprintf("%s#%d", repo, n), Title: v.Title, URL: v.URL, Desc: desc(v.Body)}
	for _, l := range v.Labels {
		is.Labels = append(is.Labels, l.Name)
		if is.Plan == "" && !generic[l.Name] {
			is.Plan = l.Name
		}
	}
	if len(v.ProjectItems) > 0 && v.ProjectItems[0].Status != nil {
		is.Status = v.ProjectItems[0].Status.Name
	}
	for _, ln := range strings.Split(v.Body, "\n") {
		ln = strings.TrimSpace(ln)
		switch {
		case strings.HasPrefix(ln, "- [ ]"):
			is.Accept = append(is.Accept, model.Criterion{Text: strings.TrimSpace(ln[5:])})
		case strings.HasPrefix(ln, "- [x]"), strings.HasPrefix(ln, "- [X]"):
			is.Accept = append(is.Accept, model.Criterion{Done: true, Text: strings.TrimSpace(ln[5:])})
		}
	}
	if len(v.Comments) > 0 {
		lc := v.Comments[len(v.Comments)-1]
		is.Last = model.Last{When: lc.CreatedAt, Who: lc.Author.Login, Text: truncate(lc.Body, 200)}
	}
	return is, strings.EqualFold(v.State, "closed"), nil
}

func truncate(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n])
	}
	return s
}

// desc is the body's first sentence: up to ". ", ".\n" or a newline (the
// period is kept), at most 160 runes, without ** and backticks.
func desc(body string) string {
	s := strings.TrimSpace(body)
	cut := len(s)
	if i := strings.Index(s, "\n"); i >= 0 {
		cut = i
	}
	if i := strings.Index(s, ". "); i >= 0 && i+1 < cut {
		cut = i + 1
	}
	s = strings.TrimSpace(s[:cut])
	s = strings.NewReplacer("**", "", "`", "").Replace(s)
	return truncate(s, 160)
}

func writeAtomic(path string, v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(path), ".closed-*.tmp")
	if err != nil {
		return err
	}
	name := f.Name()
	_, werr := f.Write(b)
	cerr := f.Close()
	if err := errors.Join(werr, cerr, os.Chmod(name, 0o600)); err != nil {
		os.Remove(name)
		return err
	}
	if err := os.Rename(name, path); err != nil {
		os.Remove(name)
		return err
	}
	return nil
}
