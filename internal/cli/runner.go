package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"regexp"
)

var runnerName = regexp.MustCompile(`^[A-Za-z0-9._-]+$`)

// RunnerAction asks the hub to turn a runner "on" or "off", or to
// "cancel-drain", and prints the answer. A non-nil error means it did not work.
func (c Client) RunnerAction(ctx context.Context, w io.Writer, name, action string) error {
	if !runnerName.MatchString(name) || name == "." || name == ".." {
		return fmt.Errorf("bad runner name %q", name)
	}
	resp, err := c.do(ctx, http.MethodPost, "/api/runners/"+name+"/"+action)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	var res struct{ Runner, State, Err string }
	switch resp.StatusCode {
	case http.StatusOK, http.StatusConflict:
		if err := json.NewDecoder(resp.Body).Decode(&res); err != nil {
			return fmt.Errorf("hub: bad answer: %v", err)
		}
	case http.StatusNotFound:
		return fmt.Errorf("hub: no runner %q or action %q (runners are listed in runners.conf)", name, action)
	case http.StatusForbidden:
		return fmt.Errorf("hub: refused (%s)", resp.Status)
	default:
		return fmt.Errorf("hub: %s %s", action, resp.Status)
	}
	if res.Err != "" {
		return fmt.Errorf("%s: %s", name, res.Err)
	}
	switch res.State {
	case "draining":
		fmt.Fprintf(w, "%s: draining (off after this job; cancel-drain to keep it)\n", name)
	case "":
		fmt.Fprintf(w, "%s: ok\n", name)
	default:
		fmt.Fprintf(w, "%s: %s\n", name, res.State)
	}
	return nil
}
