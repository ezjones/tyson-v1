package top

import (
	"context"

	tea "charm.land/bubbletea/v2"
	"github.com/ezjones/tyson-loop/internal/cli"
)

func fetchLoops(ctx context.Context, c cli.Client) tea.Cmd { return func() tea.Msg { return nil } }
func fetchDetail(ctx context.Context, c cli.Client, id string) tea.Cmd {
	return func() tea.Msg { return nil }
}
func fetchLog(ctx context.Context, c cli.Client) tea.Cmd    { return func() tea.Msg { return nil } }
func fetchHealth(ctx context.Context, c cli.Client) tea.Cmd { return func() tea.Msg { return nil } }

// follow runs one SSE follower until the stream ends, then sends followDoneMsg.
func follow(ctx context.Context, c cli.Client, out chan<- tea.Msg) {}
