package launch

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"

	"github.com/ezjones/tyson-loop/internal/paths"
	"github.com/ezjones/tyson-loop/internal/wrap"
)

var runIDRe = regexp.MustCompile(`^\d{8}-\d{6}$`)

// Stop creates STOP in the loop's current run folder, so the engine stops
// after the step it is on. It never signals anything.
func Stop(roots paths.Roots, id string) (string, error) {
	b, err := os.ReadFile(filepath.Join(roots.StateDir, "loops", id, "start.json"))
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return "", fmt.Errorf("no loop %q started by tyson", id)
		}
		return "", err
	}
	var sj struct {
		RepoDir string `json:"repoDir"`
	}
	if err := json.Unmarshal(b, &sj); err != nil || !filepath.IsAbs(sj.RepoDir) {
		return "", fmt.Errorf("loop %q: bad start.json", id)
	}
	recs, _ := filepath.Glob(filepath.Join(roots.ShareDir, "logs", id, "*.run.json"))
	if len(recs) == 0 {
		return "", errors.New("the run has not started yet; try again in a few seconds")
	}
	sort.Strings(recs)
	run, runDir, err := wrap.ReadRun(recs[len(recs)-1])
	if err != nil {
		return "", err
	}
	want := filepath.Join(filepath.Clean(sj.RepoDir), ".superpowers", "loop", run)
	if !runIDRe.MatchString(run) || runDir != want {
		return "", fmt.Errorf("refusing: run dir %q is not %s", runDir, want)
	}
	if st, err := os.Stat(runDir); err != nil || !st.IsDir() {
		return "", fmt.Errorf("run folder %s is gone", runDir)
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
