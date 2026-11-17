package top

import (
	"context"
	"encoding/json"
	"net/url"
	"strconv"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/ezjones/tyson-loop/internal/builds"
	"github.com/ezjones/tyson-loop/internal/cli"
	"github.com/ezjones/tyson-loop/internal/model"
)

const (
	retryEvery = 2 * time.Second
	logLimit   = 500
)

func fetchLoops(ctx context.Context, c cli.Client) tea.Cmd {
	return func() tea.Msg {
		var l []model.Loop
		if err := c.GetJSON(ctx, "/api/loops", &l); err != nil {
			return hubDownMsg{err}
		}
		return loopsMsg(l)
	}
}

func fetchDetail(ctx context.Context, c cli.Client, id string) tea.Cmd {
	return fetchDetailStep(ctx, c, id, 0)
}

// fetchDetailStep fetches the detail of step n (0: the live or last step).
func fetchDetailStep(ctx context.Context, c cli.Client, id string, n int) tea.Cmd {
	return func() tea.Msg {
		var d Detail
		path := "/api/loops/" + url.PathEscape(id)
		if n > 0 {
			path += "?step=" + strconv.Itoa(n)
		}
		if err := c.GetJSON(ctx, path, &d); err != nil {
			return hubDownMsg{err}
		}
		return detailMsg(d)
	}
}

func fetchLog(ctx context.Context, c cli.Client) tea.Cmd {
	return func() tea.Msg {
		var e []cli.Entry
		if err := c.GetJSON(ctx, "/api/log?limit=500", &e); err != nil {
			return hubDownMsg{err}
		}
		return logsMsg(e)
	}
}

func fetchHealth(ctx context.Context, c cli.Client) tea.Cmd {
	return func() tea.Msg {
		var h Health
		if err := c.GetJSON(ctx, "/api/health", &h); err != nil {
			return hubDownMsg{err}
		}
		return healthMsg(h)
	}
}

// fetchBuilds gets the Builds panel. Its errors are dropped: a hub without
// /api/builds is not down, and a hub that is down is reported by the others.
func fetchBuilds(ctx context.Context, c cli.Client) tea.Cmd {
	return func() tea.Msg {
		var b builds.Snapshot
		if err := c.GetJSON(ctx, "/api/builds", &b); err != nil {
			return nil // the other fetches report a hub that is down
		}
		return buildsMsg(b)
	}
}

// follow runs one SSE follower on /api/events until the stream ends or ctx is
// done, sending the events as messages to out, then followDoneMsg. Callers
// start the next follower only after reading followDoneMsg.
func follow(ctx context.Context, c cli.Client, out chan<- tea.Msg) {
	send := func(m tea.Msg) {
		select {
		case out <- m:
		case <-ctx.Done():
		}
	}
	err := c.Events(ctx, "/api/events", func(ev string, data []byte) {
		switch ev {
		case "loop":
			var m struct {
				Loop string      `json:"loop"`
				Data *model.Loop `json:"data"`
			}
			if json.Unmarshal(data, &m) == nil {
				send(loopMsg{ID: m.Loop, Loop: m.Data})
			}
		case "step":
			var m struct {
				Loop string       `json:"loop"`
				Data []model.Step `json:"data"`
			}
			if json.Unmarshal(data, &m) == nil {
				send(stepMsg{ID: m.Loop, Steps: m.Data})
			}
		case "builds":
			var m struct {
				Data builds.Snapshot `json:"data"`
			}
			if json.Unmarshal(data, &m) == nil {
				send(buildsMsg(m.Data))
			}
		case "log":
			var m struct {
				Data cli.Entry `json:"data"`
			}
			if json.Unmarshal(data, &m) == nil {
				send(logMsg(m.Data))
			}
		}
	})
	send(followDoneMsg{err})
}

// streamMsg carries a message from the follower's channel; Update unwraps it
// and re-arms the read.
type streamMsg struct{ msg tea.Msg }

// waitEvent reads one message from the follower channel.
func waitEvent(ch <-chan tea.Msg) tea.Cmd {
	return func() tea.Msg { return streamMsg{<-ch} }
}

// startFollower runs a follower in its own goroutine.
func startFollower(ctx context.Context, c cli.Client, out chan<- tea.Msg) tea.Cmd {
	return func() tea.Msg {
		go follow(ctx, c, out)
		return nil
	}
}

func retryAfter() tea.Cmd {
	return tea.Tick(retryEvery, func(time.Time) tea.Msg { return retryMsg{} })
}
