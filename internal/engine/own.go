package engine

import (
	"fmt"
	"path/filepath"
	"strings"

	"github.com/ezjones/tyson-v1/internal/paths"
	"github.com/ezjones/tyson-v1/internal/procscan"
)

type ownFamily struct{}

func (ownFamily) Name() string    { return "own" }
func (ownFamily) HasRunLog() bool { return false }

func (ownFamily) Match(p procscan.Proc) bool {
	_, ok := ownScript(p)
	return ok
}

func (ownFamily) Describe(p procscan.Proc, t *procscan.Tree, roots paths.Roots) (Info, error) {
	d, ok := ownScript(p)
	if !ok {
		return Info{}, fmt.Errorf("pid %d is not an own engine", p.PID)
	}
	p = norm(p)
	info := Info{Family: "own", Repo: filepath.Base(d), RepoDir: d, PID: p.PID, Started: p.Start}
	args := p.Argv[2:]
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case a == "--note" && i+1 < len(args):
			i++
			info.Note = args[i]
		case info.Scope == "" && (scopeRe.MatchString(a) || hashScope(a)):
			info.Scope = a
		case !strings.HasPrefix(a, "--") && info.Note == "":
			info.Note = a
		}
	}
	info.Run, info.RunDir = ownRun(p, t, d, false)
	return info, nil
}

func hashScope(a string) bool {
	return len(a) > 1 && a[0] == '#' && scopeRe.MatchString("x"+a)
}

func (ownFamily) Workdir(info Info, item string) string {
	if strings.Contains(info.Scope, "#") {
		return info.RepoDir
	}
	return planWorkdir(info)
}
