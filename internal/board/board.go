// Package board reads GitHub Project (v2) items for the boards the hub knows,
// through gh, with a call budget, staggered refresh and per-board backoff.
package board

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/ezjones/tyson-loop/internal/paths"
)

// ErrBudget means the hourly GraphQL call ceiling is reached.
var ErrBudget = errors.New("board: hourly gh call budget spent")

// ErrPaused means GitHub's rate limit is nearly spent; calls resume at its reset time.
var ErrPaused = errors.New("board: paused until the rate limit resets")

// Runner runs gh with args and returns stdout (same shape as issues.Runner).
type Runner interface {
	Run(ctx context.Context, args ...string) ([]byte, error)
}

// Board names a GitHub Project: an owner (user or org) and a project number.
type Board struct {
	Owner  string
	Number int
}

// Key is "owner/number".
func (b Board) Key() string { return "" }

// StatusOption is one option of the board's Status field.
type StatusOption struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// BoardInfo describes one board in a Snapshot.
type BoardInfo struct {
	Key           string         `json:"key"`
	Owner         string         `json:"owner"`
	Number        int            `json:"number"`
	Title         string         `json:"title"`
	ProjectID     string         `json:"projectId"`
	StatusFieldID string         `json:"statusFieldId"`
	Options       []StatusOption `json:"options"`
	Statuses      []string       `json:"statuses"`
	Err           string         `json:"err"`
	At            int64          `json:"at"`
}

// Item is one issue on a board. Times are unix ms (0 when unknown).
type Item struct {
	Board    string   `json:"board"`
	ID       string   `json:"id"`
	Repo     string   `json:"repo"`
	Number   int      `json:"number"`
	Title    string   `json:"title"`
	URL      string   `json:"url"`
	State    string   `json:"state"`
	Status   string   `json:"status"`
	Labels   []string `json:"labels"`
	Created  int64    `json:"created"`
	Updated  int64    `json:"updated"`
	Closed   int64    `json:"closed"`
	Comments int      `json:"comments"`
	Body     string   `json:"body"`
}

// Snapshot is everything GET /api/board serves.
type Snapshot struct {
	Boards []BoardInfo `json:"boards"`
	Items  []Item      `json:"items"`
}

// Change is what a refresh changed on one board.
type Change struct {
	Board   string
	Items   []Item
	Removed []string
}

// Discover lists the boards: each repo's tools/loop.conf plus boards.conf.
func Discover(roots paths.Roots, logf func(format string, args ...any)) []Board { return nil }

// Poller refreshes boards. Safe for concurrent use.
type Poller struct{ mu sync.Mutex }

// New returns a Poller.
func New(r Runner, now func() time.Time, boards []Board) *Poller { return &Poller{} }

// SetBoards replaces the board list.
func (p *Poller) SetBoards(boards []Board) {}

// Poll refreshes the boards that are due.
func (p *Poller) Poll(ctx context.Context) {}

// Run polls until ctx ends.
func (p *Poller) Run(ctx context.Context) {}

// RefreshItem refetches one item right after a move.
func (p *Poller) RefreshItem(ctx context.Context, board, itemID string) (Item, error) {
	return Item{}, nil
}

// Snapshot returns a copy of the latest data.
func (p *Poller) Snapshot() Snapshot { return Snapshot{} }

// Subscribe returns a channel of changes and a cancel func.
func (p *Poller) Subscribe() (<-chan Change, func()) { return nil, func() {} }
