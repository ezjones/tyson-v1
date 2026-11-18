// Package board reads GitHub Project (v2) items for the boards the hub knows,
// through gh, with a call budget, staggered refresh and per-board backoff.
package board

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/ezjones/tyson-loop/internal/paths"
)

// ErrBudget means the hourly GraphQL call ceiling is reached.
var ErrBudget = errors.New("board: hourly gh call budget spent")

// ErrPaused means GitHub's rate limit is nearly spent; calls resume at its reset time.
var ErrPaused = errors.New("board: paused until the rate limit resets")

const (
	defaultOwner = "acme"
	refreshEvery = 15 * time.Minute
	hourlyCalls  = 300
	minRemaining = 1000
	keepClosed   = 30 * 24 * time.Hour
	bodyMax      = 1500
	baseBackoff  = time.Minute
	maxBackoff   = 5 * time.Minute
	tickEvery    = 20 * time.Second
	ghTimeout    = 30 * time.Second
	errMaxLen    = 160
	maxPages     = 30
	subBuffer    = 16
)

// Runner runs gh with args and returns stdout (same shape as issues.Runner).
type Runner interface {
	Run(ctx context.Context, args ...string) ([]byte, error)
}

// GH runs the real gh with a 30 s timeout.
type GH struct{}

// Run implements Runner.
func (GH) Run(ctx context.Context, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, ghTimeout)
	defer cancel()
	return exec.CommandContext(ctx, "gh", args...).Output()
}

// Board names a GitHub Project: an owner (user or org) and a project number.
type Board struct {
	Owner  string
	Number int
}

// Key is "owner/number".
func (b Board) Key() string { return b.Owner + "/" + strconv.Itoa(b.Number) }

// StatusOption is one option of the board's Status field.
type StatusOption struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// BoardInfo describes one board in a Snapshot.
type BoardInfo struct {
	ID            string         `json:"id"`
	Owner         string         `json:"owner"`
	Number        int            `json:"number"`
	Title         string         `json:"title"`
	ProjectID     string         `json:"projectId"`     // node id, for item-edit
	StatusFieldID string         `json:"statusFieldId"` // node id of the Status field
	Options       []StatusOption `json:"options"`       // Status options with ids
	Statuses      []string       `json:"statuses"`      // option names in board order
	Err           string         `json:"err"`           // last refresh problem, "" when fine
	At            int64          `json:"at"`            // unix ms of the last good refresh, 0 before
}

// Item is one issue on a board. Times are unix ms (0 when unknown).
type Item struct {
	Board    string   `json:"board"` // Board.Key
	ID       string   `json:"id"`    // project item node id
	Repo     string   `json:"repo"`  // owner/name
	Number   int      `json:"number"`
	Title    string   `json:"title"`
	URL      string   `json:"url"`
	State    string   `json:"state"`  // OPEN or CLOSED
	Status   string   `json:"status"` // the board's Status value, "" when unset
	Labels   []string `json:"labels"`
	Created  int64    `json:"created"`
	Updated  int64    `json:"updated"`
	Closed   int64    `json:"closed"`
	Comments int      `json:"comments"`
	Body     string   `json:"body"` // at most 1500 runes
}

// Snapshot is everything GET /api/board serves.
type Snapshot struct {
	Boards []BoardInfo `json:"boards"`
	Items  []Item      `json:"items"`
}

// Change is what one refresh changed on one board: new or altered items and
// the ids of items that left the board's list.
type Change struct {
	Board   string
	Items   []Item
	Removed []string
}

var (
	ownerRE = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9-]{0,38}$`)
	numRE   = regexp.MustCompile(`^[1-9][0-9]{0,8}$`)
)

// Discover lists the boards: the PROJECT_NUM (and OWNER, default "acme")
// of each repo under roots.GitRepos that has a tools/loop.conf (except repos
// named in ignore.conf), then the
// lines "<owner>/<number>" of <config dir>/tyson/boards.conf. Bad lines are
// skipped and reported to logf (log.Printf when nil). Duplicates are dropped.
func Discover(roots paths.Roots, logf func(format string, args ...any)) []Board {
	if logf == nil {
		logf = log.Printf
	}
	var out []Board
	seen := map[string]bool{}
	add := func(b Board) {
		if !seen[b.Key()] {
			seen[b.Key()] = true
			out = append(out, b)
		}
	}
	ignored := paths.LoadIgnore(roots, logf)
	ents, _ := os.ReadDir(roots.GitRepos)
	for _, e := range ents {
		if !e.IsDir() || strings.HasPrefix(e.Name(), ".") || ignored(e.Name()) {
			continue
		}
		conf := filepath.Join(roots.GitRepos, e.Name(), "tools", "loop.conf")
		data, err := os.ReadFile(conf)
		if err != nil {
			continue
		}
		owner, num := defaultOwner, ""
		for _, l := range strings.Split(string(data), "\n") {
			l = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(l), "export "))
			if v, ok := strings.CutPrefix(l, "OWNER="); ok {
				if v = unquote(v); v != "" {
					owner = v
				}
			} else if v, ok := strings.CutPrefix(l, "PROJECT_NUM="); ok {
				num = unquote(v)
			}
		}
		if num == "" {
			continue
		}
		if !ownerRE.MatchString(owner) || !numRE.MatchString(num) {
			logf("board: %s: bad OWNER/PROJECT_NUM %q/%q, skipped", conf, owner, num)
			continue
		}
		n, _ := strconv.Atoi(num)
		add(Board{Owner: owner, Number: n})
	}
	if roots.ConfigDir != "" {
		conf := filepath.Join(roots.ConfigDir, "tyson", "boards.conf")
		if data, err := os.ReadFile(conf); err == nil {
			for i, l := range strings.Split(string(data), "\n") {
				if j := strings.IndexByte(l, '#'); j >= 0 {
					l = l[:j]
				}
				l = strings.TrimSpace(l)
				if l == "" {
					continue
				}
				owner, num, ok := strings.Cut(l, "/")
				if !ok || !ownerRE.MatchString(owner) || !numRE.MatchString(num) {
					logf("board: %s:%d: bad line %q, skipped", conf, i+1, truncate(l, 60))
					continue
				}
				n, _ := strconv.Atoi(num)
				add(Board{Owner: owner, Number: n})
			}
		}
	}
	return out
}

func unquote(v string) string { return strings.Trim(strings.TrimSpace(v), `"'`) }

func truncate(s string, n int) string {
	if len(s) > n {
		return s[:n]
	}
	return s
}

type boardState struct {
	Board
	info   BoardInfo
	items  []Item
	nextAt time.Time
	offset time.Duration // this board's share of the stagger, added after its first good refresh
	loaded bool
	fails  int
}

// Poller refreshes boards. Safe for concurrent use.
type Poller struct {
	r   Runner
	now func() time.Time

	mu       sync.Mutex // guards everything below
	boards   []*boardState
	started  time.Time
	calls    []time.Time // gh call times in the last hour
	pauseTil time.Time
	subs     map[int]chan Change
	nextSub  int
}

// New returns a Poller for boards. Every board's first refresh is due at
// once; from the second refresh on they are staggered over one refresh interval.
func New(r Runner, now func() time.Time, boards []Board) *Poller {
	p := &Poller{r: r, now: now, subs: map[int]chan Change{}}
	p.started = now()
	p.SetBoards(boards)
	return p
}

// SetBoards replaces the board list; boards already known keep their items.
func (p *Poller) SetBoards(boards []Board) {
	p.mu.Lock()
	defer p.mu.Unlock()
	old := map[string]*boardState{}
	for _, s := range p.boards {
		old[s.Key()] = s
	}
	var next []*boardState
	for i, b := range boards {
		if s, ok := old[b.Key()]; ok {
			next = append(next, s)
			continue
		}
		next = append(next, &boardState{
			Board:  b,
			info:   BoardInfo{ID: b.Key(), Owner: b.Owner, Number: b.Number, Options: []StatusOption{}, Statuses: []string{}},
			nextAt: p.now(),
			offset: time.Duration(i) * refreshEvery / time.Duration(len(boards)),
		})
	}
	p.boards = next
}

// Snapshot returns a copy of the latest data: boards in list order, items
// newest-updated first.
func (p *Poller) Snapshot() Snapshot {
	p.mu.Lock()
	defer p.mu.Unlock()
	s := Snapshot{Boards: []BoardInfo{}, Items: []Item{}}
	for _, b := range p.boards {
		bi := b.info
		bi.Options = append([]StatusOption{}, bi.Options...)
		bi.Statuses = append([]string{}, bi.Statuses...)
		s.Boards = append(s.Boards, bi)
		s.Items = append(s.Items, b.items...)
	}
	sort.SliceStable(s.Items, func(i, j int) bool { return s.Items[i].Updated > s.Items[j].Updated })
	return s
}

// Subscribe returns a channel that receives a Change after each refresh that
// altered a board's items, and a cancel func. A slow reader loses changes
// (the channel buffers 16); the reader should refetch the Snapshot then.
func (p *Poller) Subscribe() (<-chan Change, func()) {
	p.mu.Lock()
	defer p.mu.Unlock()
	id := p.nextSub
	p.nextSub++
	ch := make(chan Change, subBuffer)
	p.subs[id] = ch
	return ch, func() {
		p.mu.Lock()
		defer p.mu.Unlock()
		delete(p.subs, id)
	}
}

// Run polls until ctx ends.
func (p *Poller) Run(ctx context.Context) {
	t := time.NewTicker(tickEvery)
	defer t.Stop()
	for {
		p.Poll(ctx)
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// Poll refreshes every board that is due, unless the budget or the rate-limit
// pause forbids it.
func (p *Poller) Poll(ctx context.Context) {
	p.mu.Lock()
	var due []*boardState
	for _, b := range p.boards {
		if !p.now().Before(b.nextAt) {
			due = append(due, b)
		}
	}
	p.mu.Unlock()
	for _, b := range due {
		if ctx.Err() != nil {
			return
		}
		p.refresh(ctx, b)
	}
}

// admit takes one call from the budget. Caller holds p.mu.
func (p *Poller) admit() error {
	now := p.now()
	if now.Before(p.pauseTil) {
		return ErrPaused
	}
	cut := now.Add(-time.Hour)
	i := 0
	for i < len(p.calls) && !p.calls[i].After(cut) {
		i++
	}
	p.calls = p.calls[i:]
	if len(p.calls) >= hourlyCalls {
		return ErrBudget
	}
	p.calls = append(p.calls, now)
	return nil
}

// gql runs one GraphQL call within the budget and notes the rate limit.
func (p *Poller) gql(ctx context.Context, query string, vars ...string) (json.RawMessage, error) {
	p.mu.Lock()
	err := p.admit()
	p.mu.Unlock()
	if err != nil {
		return nil, err
	}
	args := []string{"api", "graphql", "-f", "query=" + query}
	args = append(args, vars...)
	out, err := p.r.Run(ctx, args...)
	if err != nil {
		return nil, err
	}
	var env struct {
		Data struct {
			RateLimit *struct {
				Remaining int    `json:"remaining"`
				ResetAt   string `json:"resetAt"`
			} `json:"rateLimit"`
		} `json:"data"`
		Errors []struct {
			Message string `json:"message"`
		} `json:"errors"`
	}
	if err := json.Unmarshal(out, &env); err != nil {
		return nil, fmt.Errorf("bad JSON: %v", err)
	}
	if rl := env.Data.RateLimit; rl != nil && rl.Remaining < minRemaining {
		if t, err := time.Parse(time.RFC3339, rl.ResetAt); err == nil {
			p.mu.Lock()
			if t.After(p.pauseTil) {
				p.pauseTil = t
			}
			p.mu.Unlock()
		}
	}
	if len(env.Errors) > 0 {
		return nil, errors.New(env.Errors[0].Message)
	}
	return out, nil
}

const itemFields = `id
fieldValueByName(name: "Status") { ... on ProjectV2ItemFieldSingleSelectValue { name } }
content { __typename ... on Issue { number title url state createdAt updatedAt closedAt body
  labels(first: 20) { nodes { name } } comments { totalCount } repository { nameWithOwner } } }`

const boardQuery = `query($owner: String!, $number: Int!, $after: String) {
  repositoryOwner(login: $owner) { ... on ProjectV2Owner { projectV2(number: $number) {
    id title
    field(name: "Status") { ... on ProjectV2SingleSelectField { id options { id name } } }
    items(first: 100, after: $after) { pageInfo { hasNextPage endCursor } nodes { ` + itemFields + ` } }
  } } }
  rateLimit { remaining resetAt }
}`

const itemQuery = `query($id: ID!) {
  node(id: $id) { ... on ProjectV2Item { ` + itemFields + ` } }
  rateLimit { remaining resetAt }
}`

type apiProject struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	Field *struct {
		ID      string         `json:"id"`
		Options []StatusOption `json:"options"`
	} `json:"field"`
	Items struct {
		PageInfo struct {
			HasNextPage bool   `json:"hasNextPage"`
			EndCursor   string `json:"endCursor"`
		} `json:"pageInfo"`
		Nodes []apiItem `json:"nodes"`
	} `json:"items"`
}

type apiItem struct {
	ID               string `json:"id"`
	FieldValueByName *struct {
		Name string `json:"name"`
	} `json:"fieldValueByName"`
	Content struct {
		Number    int    `json:"number"`
		Title     string `json:"title"`
		URL       string `json:"url"`
		State     string `json:"state"`
		CreatedAt string `json:"createdAt"`
		UpdatedAt string `json:"updatedAt"`
		ClosedAt  string `json:"closedAt"`
		Body      string `json:"body"`
		Labels    struct {
			Nodes []struct {
				Name string `json:"name"`
			} `json:"nodes"`
		} `json:"labels"`
		Comments struct {
			TotalCount int `json:"totalCount"`
		} `json:"comments"`
		Repository struct {
			NameWithOwner string `json:"nameWithOwner"`
		} `json:"repository"`
	} `json:"content"`
}

func (a apiItem) item(board string) (Item, bool) {
	c := a.Content
	if a.ID == "" || c.Number == 0 {
		return Item{}, false // draft, PR or redacted
	}
	it := Item{
		Board: board, ID: a.ID, Repo: c.Repository.NameWithOwner, Number: c.Number, Title: c.Title, URL: c.URL,
		State: c.State, Labels: []string{}, Created: ms(c.CreatedAt), Updated: ms(c.UpdatedAt), Closed: ms(c.ClosedAt),
		Comments: c.Comments.TotalCount, Body: trimBody(c.Body),
	}
	if a.FieldValueByName != nil {
		it.Status = a.FieldValueByName.Name
	}
	for _, l := range c.Labels.Nodes {
		it.Labels = append(it.Labels, l.Name)
	}
	return it, true
}

func ms(s string) int64 {
	t, err := time.Parse(time.RFC3339, s)
	if err != nil {
		return 0
	}
	return t.UnixMilli()
}

// trimBody cuts s to bodyMax runes, on a rune boundary.
func trimBody(s string) string {
	n := 0
	for i := range s {
		if n == bodyMax {
			return s[:i]
		}
		n++
	}
	return s
}

// keep reports whether an item is shown: open, or closed in the last 30 days.
func (p *Poller) keep(it Item) bool {
	if it.State == "OPEN" {
		return true
	}
	if it.State != "CLOSED" || it.Closed == 0 {
		return false
	}
	return p.now().Sub(time.UnixMilli(it.Closed)) <= keepClosed
}

func (p *Poller) refresh(ctx context.Context, b *boardState) {
	info, items, err := p.fetchBoard(ctx, b.Board)
	p.mu.Lock()
	defer p.mu.Unlock()
	switch {
	case err == nil:
		b.fails = 0
		b.nextAt = p.now().Add(refreshEvery)
		if !b.loaded {
			b.nextAt = b.nextAt.Add(b.offset)
			b.loaded = true
		}
		info.Err = ""
		b.info = info
		b.info.At = p.now().UnixMilli()
		p.apply(b, items)
	case errors.Is(err, ErrBudget) || errors.Is(err, ErrPaused):
		// Not the board's fault: keep data and err, try again soon.
		b.nextAt = p.now().Add(tickEvery)
	default:
		b.fails++
		d := baseBackoff
		for i := 1; i < b.fails && d < maxBackoff; i++ {
			d *= 2
		}
		if d > maxBackoff {
			d = maxBackoff
		}
		b.nextAt = p.now().Add(d)
		b.info.Err = errText(err)
	}
}

// apply replaces b's items and tells subscribers what changed. Caller holds p.mu.
func (p *Poller) apply(b *boardState, items []Item) {
	old := map[string]Item{}
	for _, it := range b.items {
		old[it.ID] = it
	}
	var ch Change
	ch.Board = b.Key()
	for _, it := range items {
		if o, ok := old[it.ID]; !ok || !reflect.DeepEqual(o, it) {
			ch.Items = append(ch.Items, it)
		}
		delete(old, it.ID)
	}
	for id := range old {
		ch.Removed = append(ch.Removed, id)
	}
	sort.Strings(ch.Removed)
	b.items = items
	if len(ch.Items) > 0 || len(ch.Removed) > 0 {
		p.notify(ch)
	}
}

func (p *Poller) notify(ch Change) {
	for _, s := range p.subs {
		select {
		case s <- ch:
		default:
		}
	}
}

func (p *Poller) fetchBoard(ctx context.Context, b Board) (BoardInfo, []Item, error) {
	info := BoardInfo{ID: b.Key(), Owner: b.Owner, Number: b.Number, Options: []StatusOption{}, Statuses: []string{}}
	items := []Item{}
	after := ""
	for page := 0; ; page++ {
		if page >= maxPages {
			return info, nil, errors.New("board has too many pages")
		}
		vars := []string{"-f", "owner=" + b.Owner, "-F", "number=" + strconv.Itoa(b.Number)}
		if after != "" {
			vars = append(vars, "-f", "after="+after)
		}
		out, err := p.gql(ctx, boardQuery, vars...)
		if err != nil {
			return info, nil, err
		}
		var resp struct {
			Data struct {
				RepositoryOwner *struct {
					ProjectV2 *apiProject `json:"projectV2"`
				} `json:"repositoryOwner"`
			} `json:"data"`
		}
		if err := json.Unmarshal(out, &resp); err != nil {
			return info, nil, fmt.Errorf("bad JSON: %v", err)
		}
		var pr *apiProject
		if o := resp.Data.RepositoryOwner; o != nil {
			pr = o.ProjectV2
		}
		if pr == nil {
			return info, nil, errors.New("project not found")
		}
		if page == 0 {
			info.ProjectID, info.Title = pr.ID, pr.Title
			if pr.Field != nil {
				info.StatusFieldID = pr.Field.ID
				for _, o := range pr.Field.Options {
					info.Options = append(info.Options, o)
					info.Statuses = append(info.Statuses, o.Name)
				}
			}
		}
		for _, n := range pr.Items.Nodes {
			if it, ok := n.item(b.Key()); ok && p.keep(it) {
				items = append(items, it)
			}
		}
		if !pr.Items.PageInfo.HasNextPage || pr.Items.PageInfo.EndCursor == "" {
			return info, items, nil
		}
		after = pr.Items.PageInfo.EndCursor
	}
}

// RefreshItem refetches one item of board (by project item id) right after a
// move, updates the snapshot and notifies subscribers. It costs one call.
func (p *Poller) RefreshItem(ctx context.Context, board, itemID string) (Item, error) {
	p.mu.Lock()
	var b *boardState
	for _, s := range p.boards {
		if s.Key() == board {
			b = s
		}
	}
	p.mu.Unlock()
	if b == nil {
		return Item{}, fmt.Errorf("board %q not configured", board)
	}
	out, err := p.gql(ctx, itemQuery, "-f", "id="+itemID)
	if err != nil {
		return Item{}, err
	}
	var resp struct {
		Data struct {
			Node *apiItem `json:"node"`
		} `json:"data"`
	}
	if err := json.Unmarshal(out, &resp); err != nil {
		return Item{}, fmt.Errorf("bad JSON: %v", err)
	}
	if resp.Data.Node == nil {
		return Item{}, errors.New("item not found")
	}
	it, ok := resp.Data.Node.item(board)
	if !ok {
		return Item{}, errors.New("item is not an issue")
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	var next []Item
	found := false
	for _, x := range b.items {
		if x.ID == it.ID {
			found = true
			if p.keep(it) {
				next = append(next, it)
			}
			continue
		}
		next = append(next, x)
	}
	if !found && p.keep(it) {
		next = append(next, it)
	}
	if next == nil {
		next = []Item{}
	}
	p.apply(b, next)
	return it, nil
}

func errText(err error) string {
	msg := err.Error()
	var ee *exec.ExitError
	if errors.As(err, &ee) {
		msg = strings.TrimSpace(string(ee.Stderr))
		if msg == "" {
			msg = ee.Error()
		}
	}
	if i := strings.IndexByte(msg, '\n'); i >= 0 {
		msg = msg[:i]
	}
	if len(msg) > errMaxLen {
		msg = msg[:errMaxLen]
	}
	return "gh: " + strings.TrimPrefix(msg, "gh: ")
}
