// Package launch starts a tyson loop in an hc terminal and stops it after its
// current step.
package launch

import (
	"context"
	"errors"

	"github.com/ezjones/tyson-loop/internal/hc"
	"github.com/ezjones/tyson-loop/internal/paths"
	"github.com/ezjones/tyson-loop/internal/procscan"
)

var errTodo = errors.New("launch: not implemented")

// Options are the inputs of Start.
type Options struct {
	RepoDir, Scope, Note string
	Knobs                map[string]string
	Force                bool
	Self                 string
	Caller               []string      // the caller's environment
	Interop              func() string // WSL_INTEROP picker
}

func Family(repoDir string) (family, script, noteStyle string, err error) {
	return "", "", "", errTodo
}

func LoopID(repo, scope string) string { return "" }

func ResolveID(s string) string { return "" }

func Env(roots paths.Roots, caller []string, knobs map[string]string, interop func() string) map[string]string {
	return nil
}

func legacyEngine(p procscan.Proc, repoDir string) bool { return false }

func Start(ctx context.Context, c *hc.Client, roots paths.Roots, procs []procscan.Proc, o Options) (hc.Terminal, error) {
	return hc.Terminal{}, errTodo
}
