package api

import (
	"context"
	"sort"
	"strings"
	"time"

	"github.com/ezjones/tyson-loop/internal/issues"
)

// needsEvery is how often an SSE connection recomputes the needs list; the
// issues come from the cache, so this does not call gh each time.
var needsEvery = 30 * time.Second

// IssueSource lists a repo's waiting-on-you issues; *issues.Cache implements it.
type IssueSource interface {
	WaitingIssues(ctx context.Context, owner, repo string) ([]issues.NeedIssue, error)
}

// NeedLoop is a loop that is waiting on the user or has crashed.
type NeedLoop struct {
	ID    string `json:"id"`
	Repo  string `json:"repo"`
	Scope string `json:"scope"`
	State string `json:"state"`
	Item  string `json:"item"`
	Title string `json:"title"`
	Ask   string `json:"ask,omitempty"`
	Note  string `json:"note,omitempty"`
	Since int64  `json:"since"`
}

// NeedIssueRow is a waiting-on-you issue with its repo as owner/name.
type NeedIssueRow struct {
	Repo      string `json:"repo"`
	Number    int    `json:"number"`
	Title     string `json:"title"`
	URL       string `json:"url"`
	UpdatedAt string `json:"updatedAt"`
}

// Needs is what GET /api/needs serves, newest first.
type Needs struct {
	Loops  []NeedLoop     `json:"loops"`
	Issues []NeedIssueRow `json:"issues"`
}

type needsView struct {
	src Source
	bd  BoardSource
	rn  RepoNamer
	is  IssueSource
}

func (n *needsView) compute(ctx context.Context) Needs {
	out := Needs{Loops: []NeedLoop{}, Issues: []NeedIssueRow{}}
	seen := map[string]bool{}
	var slugs []string
	add := func(s string) {
		if k := strings.ToLower(s); s != "" && !seen[k] {
			seen[k] = true
			slugs = append(slugs, s)
		}
	}
	for _, l := range n.src.Snapshot() {
		if n.rn != nil {
			if s, ok := n.rn.Slug(ctx, l.Repo); ok {
				add(s)
			}
		}
		if l.State == "needs-you" || l.State == "crashed" {
			out.Loops = append(out.Loops, NeedLoop{ID: l.ID, Repo: l.Repo, Scope: l.Scope, State: l.State,
				Item: l.Item, Title: l.Title, Ask: l.Ask, Note: l.Note, Since: l.Since})
		}
	}
	if n.bd != nil {
		for _, it := range n.bd.Snapshot().Items {
			add(it.Repo)
		}
	}
	sort.SliceStable(out.Loops, func(i, j int) bool { return out.Loops[i].Since > out.Loops[j].Since })
	if n.is == nil {
		return out
	}
	sort.Slice(slugs, func(i, j int) bool { return strings.ToLower(slugs[i]) < strings.ToLower(slugs[j]) })
	for _, s := range slugs {
		owner, name, ok := strings.Cut(s, "/")
		if !ok {
			continue
		}
		rows, err := n.is.WaitingIssues(ctx, owner, name)
		if err != nil {
			continue
		}
		for _, r := range rows {
			out.Issues = append(out.Issues, NeedIssueRow{Repo: s, Number: r.Number, Title: r.Title, URL: r.URL, UpdatedAt: r.UpdatedAt})
		}
	}
	sort.SliceStable(out.Issues, func(i, j int) bool { return out.Issues[i].UpdatedAt > out.Issues[j].UpdatedAt })
	return out
}
