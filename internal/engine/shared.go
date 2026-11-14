package engine

import (
	"fmt"
	"path/filepath"
	"regexp"

	"github.com/ezjones/tyson-loop/internal/paths"
	"github.com/ezjones/tyson-loop/internal/procscan"
)

var frozenRe = regexp.MustCompile(`^(.*)/\.superpowers/loop/(\d{8}-\d{6})/engine/step-loop\.sh$`)

type sharedFamily struct{}

func (sharedFamily) Name() string    { return "shared" }
func (sharedFamily) HasRunLog() bool { return true }

func (sharedFamily) Match(p procscan.Proc) bool {
	s, ok := bashScript(p)
	return ok && frozenRe.MatchString(s)
}

func (sharedFamily) Describe(p procscan.Proc, t *procscan.Tree, roots paths.Roots) (Info, error) {
	s, ok := bashScript(p)
	if !ok {
		return Info{}, fmt.Errorf("pid %d is not a bash script", p.PID)
	}
	m := frozenRe.FindStringSubmatch(s)
	if m == nil {
		return Info{}, fmt.Errorf("pid %d: %s is not a frozen engine copy", p.PID, s)
	}
	p = norm(p)
	info := Info{Family: "shared", Repo: filepath.Base(m[1]), RepoDir: m[1], Run: m[2], PID: p.PID, Started: p.Start,
		RunDir: filepath.Join(m[1], ".superpowers", "loop", m[2])}
	if len(p.Argv) > 2 {
		info.Scope = p.Argv[2]
	}
	if len(p.Argv) > 3 {
		info.Note = p.Argv[3]
	}
	return info, nil
}

// Workdir: steps of a shared engine run in the plan's worktree; the plan label
// is the scope when the scope is a label. Otherwise the checkout itself.
func (sharedFamily) Workdir(info Info, item string) string { return planWorkdir(info) }

func planWorkdir(info Info) string {
	s := info.Scope
	if s == "" || s == "all" || s == "ready" || s[0] == '#' {
		return info.RepoDir
	}
	return filepath.Join(info.RepoDir, ".worktrees", s)
}
