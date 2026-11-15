package launch

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/ezjones/tyson-loop/internal/paths"
	"github.com/ezjones/tyson-loop/internal/wrap"
)

var runIDRe = regexp.MustCompile(`^\d{8}-\d{6}$`)

// currentRun resolves the loop's current run from start.json and the run
// records: its id and folder, checked against the repo. It writes nothing.
func currentRun(roots paths.Roots, id string) (run, runDir string, err error) {
	b, err := os.ReadFile(filepath.Join(roots.StateDir, "loops", id, "start.json"))
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return "", "", fmt.Errorf("no loop %q started by tyson", id)
		}
		return "", "", err
	}
	var sj struct {
		RepoDir string `json:"repoDir"`
		Started string `json:"started"`
	}
	if err := json.Unmarshal(b, &sj); err != nil || !filepath.IsAbs(sj.RepoDir) {
		return "", "", fmt.Errorf("loop %q: bad start.json", id)
	}
	recs, _ := filepath.Glob(filepath.Join(roots.ShareDir, "logs", id, "*.run.json"))
	recs = sinceStart(recs, sj.Started)
	if len(recs) == 0 {
		return "", "", errors.New("the run has not started yet; try again in a few seconds")
	}
	sort.Strings(recs)
	run, runDir, err = wrap.ReadRun(recs[len(recs)-1])
	if err != nil {
		return "", "", err
	}
	want := filepath.Join(filepath.Clean(sj.RepoDir), ".superpowers", "loop", run)
	if !runIDRe.MatchString(run) || runDir != want {
		return "", "", fmt.Errorf("refusing: run dir %q is not %s", runDir, want)
	}
	if st, err := os.Stat(runDir); err != nil || !st.IsDir() {
		return "", "", fmt.Errorf("run folder %s is gone", runDir)
	}
	return run, runDir, nil
}

// CurrentRun is the run id Stop would stop for this loop. It is read-only and
// refuses for the same causes as Stop.
func CurrentRun(roots paths.Roots, id string) (string, error) {
	run, _, err := currentRun(roots, id)
	return run, err
}

// Stop creates STOP in the loop's current run folder, so the engine stops
// after the step it is on. It never signals anything.
func Stop(roots paths.Roots, id string) (string, error) {
	_, runDir, err := currentRun(roots, id)
	if err != nil {
		return "", err
	}
	stop := filepath.Join(runDir, "STOP")
	f, err := os.OpenFile(stop, os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return "", err
	}
	if err := f.Close(); err != nil {
		return "", err
	}
	return stop, nil
}

// startSlack is how far a run record's stamp may precede this start's time.
const startSlack = 5 * time.Second

// sinceStart drops run records written before this start (a loop id is reused
// once its old terminal is gone). A record's name is its local-time stamp. An
// unparseable start time keeps every record.
func sinceStart(recs []string, started string) []string {
	st, err := time.Parse(time.RFC3339, started)
	if err != nil {
		return recs
	}
	var out []string
	for _, r := range recs {
		stamp := strings.TrimSuffix(filepath.Base(r), ".run.json")
		ts, err := time.ParseInLocation("20060102-150405", stamp, time.Local)
		if err == nil && !ts.Before(st.Add(-startSlack)) {
			out = append(out, r)
		}
	}
	return out
}
