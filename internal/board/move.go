package board

import (
	"context"
	"errors"
	"fmt"
)

// Move's typed errors: the API maps them to 400, 400, 404 and 502.
var (
	ErrUnknownBoard  = errors.New("board: unknown board")
	ErrUnknownStatus = errors.New("board: unknown status")
	ErrUnknownItem   = errors.New("board: unknown item")
	ErrGH            = errors.New("board: gh failed")
)

// Move sets the Status of a board item. The ids passed to gh (project, field,
// option, item) all come from the poller's own data, selected by the board key,
// the item id and the status name the caller gave; the caller's text never
// reaches gh. It then refetches the item and returns it.
func (p *Poller) Move(ctx context.Context, board, itemID, status string) (Item, error) {
	p.mu.Lock()
	var b *boardState
	for _, s := range p.boards {
		if s.Key() == board {
			b = s
		}
	}
	if b == nil {
		p.mu.Unlock()
		return Item{}, ErrUnknownBoard
	}
	option := ""
	for _, o := range b.info.Options {
		if o.Name == status {
			option = o.ID
		}
	}
	project, field := b.info.ProjectID, b.info.StatusFieldID
	if option == "" || project == "" || field == "" {
		p.mu.Unlock()
		return Item{}, ErrUnknownStatus
	}
	var cur *Item
	for i := range b.items {
		if b.items[i].ID == itemID {
			c := b.items[i]
			cur = &c
		}
	}
	p.mu.Unlock()
	if cur == nil {
		return Item{}, ErrUnknownItem
	}
	_, err := p.r.Run(ctx, "project", "item-edit", "--id", cur.ID, "--project-id", project,
		"--field-id", field, "--single-select-option-id", option)
	if err != nil {
		return Item{}, fmt.Errorf("%w: %s", ErrGH, errText(err))
	}
	it, err := p.RefreshItem(ctx, board, cur.ID)
	if err != nil {
		// The edit went through; the refetch (budget, network) did not. Show the edit.
		it = *cur
		it.Status = status
		p.mu.Lock()
		for i := range b.items {
			if b.items[i].ID == it.ID {
				items := append([]Item{}, b.items...)
				items[i] = it
				p.apply(b, items)
				break
			}
		}
		p.mu.Unlock()
	}
	return it, nil
}
