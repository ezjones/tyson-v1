package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/url"
	"os"
	"time"
)

// LogOpts selects what Log prints.
type LogOpts struct {
	Follow bool
	Repo   string
	Loop   string
	// Color turns on 24-bit role colours; see UseColor.
	Color bool
}

// UseColor says whether f is a terminal and NO_COLOR is unset.
func UseColor(f *os.File) bool {
	if _, ok := os.LookupEnv("NO_COLOR"); ok {
		return false
	}
	st, err := f.Stat()
	return err == nil && st.Mode()&os.ModeCharDevice != 0
}

// Role colours, spec §9.
var roleRGB = map[string][3]int{
	"coordinator": {0x5b, 0x9c, 0xff},
	"implementer": {0xc6, 0x78, 0xdd},
	"reviewer":    {0xff, 0x7e, 0xb6},
	"gate":        {0x3f, 0xb8, 0xaf},
	"compare":     {0x4f, 0xc1, 0xe9},
}

func paint(on bool, who string) string {
	c, ok := roleRGB[who]
	if !on || !ok {
		return who
	}
	return fmt.Sprintf("\x1b[38;2;%d;%d;%dm%s\x1b[0m", c[0], c[1], c[2], who)
}

// Entry is the part of a /api/log row (or a log event's data) the CLI prints.
type Entry struct {
	At     int64  `json:"at"`
	Loop   string `json:"loop"`
	Repo   string `json:"repo"`
	Step   int    `json:"step"`
	Marker string `json:"marker"`
	Who    string `json:"who"`
	Text   string `json:"text"`
	Item   string `json:"item"`
	What   string `json:"what"`
	End    string `json:"end"`
}

func writeEntry(w io.Writer, e Entry, color bool) {
	who, text := e.Who, e.Text
	if e.Marker != "" {
		who = "step"
		text = fmt.Sprintf("%d %s %s", e.Step, e.Marker, e.Item)
		if e.What != "" {
			text += " " + e.What
		}
	}
	fmt.Fprintf(w, "%s %s %s %s\n", time.UnixMilli(e.At).Local().Format("15:04:05"), Clean(e.Repo), paint(color, Clean(who)), Clean(text))
}

// followLog prints the backlog of query, then the log events of the hub that
// match keep, until the stream ends. A backlog and an event never print twice.
func (c Client) followLog(ctx context.Context, w io.Writer, q url.Values, follow, backlog, color bool, keep func(Entry) bool) error {
	var stream io.ReadCloser
	if follow {
		resp, err := c.get(ctx, "/api/events")
		if err != nil {
			return err
		}
		stream = resp.Body
		defer stream.Close()
		q.Set("limit", "20")
	}
	var back []Entry
	if backlog {
		if err := c.GetJSON(ctx, "/api/log?"+q.Encode(), &back); err != nil {
			return err
		}
	}
	var max int64
	for _, e := range back {
		writeEntry(w, e, color)
		if e.At > max {
			max = e.At
		}
	}
	if stream == nil {
		return nil
	}
	return events(stream, func(ev string, data []byte) {
		if ev != "log" {
			return
		}
		var m struct {
			Data Entry `json:"data"`
		}
		if json.Unmarshal(data, &m) != nil || m.Data.At < max || !keep(m.Data) {
			return
		}
		if max > 0 && m.Data.At == max {
			// Already printed from the backlog (same millisecond: assume so).
			return
		}
		writeEntry(w, m.Data, color)
	})
}

// Log prints the hub's log lines; with Follow it then follows /api/events.
func (c Client) Log(ctx context.Context, w io.Writer, o LogOpts) error {
	q := url.Values{}
	if o.Repo != "" {
		q.Set("repo", o.Repo)
	}
	if o.Loop != "" {
		q.Set("loop", o.Loop)
	}
	return c.followLog(ctx, w, q, o.Follow, true, o.Color, func(e Entry) bool {
		return (o.Repo == "" || e.Repo == o.Repo) && (o.Loop == "" || e.Loop == o.Loop)
	})
}
