package cli

import (
	"context"
	"fmt"
	"io"
	"net/url"

	"github.com/ezjones/tyson-loop/internal/model"
)

// Watch prints the detail header of loop id and its feed, then follows the
// loop's log lines until the stream ends.
func (c Client) Watch(ctx context.Context, w io.Writer, id string, color bool) error {
	var d struct {
		model.Loop
		Issue struct {
			Title string `json:"title"`
		} `json:"issue"`
		Feed [][4]string `json:"feed"` // time, who, kind, text
	}
	if err := c.getJSON(ctx, "/api/loops/"+url.PathEscape(id), &d); err != nil {
		return err
	}
	fmt.Fprintf(w, "%s %s · %s  %s  %s  step %d  up %s  $%.2f  restarts %d\n",
		icon(d.State), clean(d.Repo), clean(d.Scope), clean(d.State), clean(d.ID), d.Step, clean(dash(d.Up)), d.Cost, d.Restarts)
	if d.Ask != "" {
		fmt.Fprintf(w, "ask: %s\n", clean(d.Ask))
	}
	if d.Item != "" {
		fmt.Fprintf(w, "%s %s\n", clean(d.Item), clean(d.Issue.Title))
	}
	for _, f := range d.Feed {
		fmt.Fprintf(w, "%s %s %s %s\n", clean(f[0]), clean(d.Repo), paint(color, clean(f[1])), clean(f[3]))
	}
	return c.followLog(ctx, w, url.Values{"loop": {id}}, true, false, color, func(e entry) bool { return e.Loop == id })
}
