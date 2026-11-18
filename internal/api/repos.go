package api

import (
	"context"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"
)

// GitRunner runs read-only git in a directory (git -C dir args...); the real
// one is GitCLI, tests pass a fake.
type GitRunner interface {
	Run(ctx context.Context, dir string, args ...string) ([]byte, error)
}

// GitCLI runs the real git with a 10 s timeout.
type GitCLI struct{}

// Run implements GitRunner.
func (GitCLI) Run(ctx context.Context, dir string, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	return exec.CommandContext(ctx, "git", append([]string{"-C", dir}, args...)...).Output()
}

// RepoNamer maps a known repo's directory name (a loop's Repo) to its GitHub
// "owner/name".
type RepoNamer interface {
	Slug(ctx context.Context, repoDir string) (string, bool)
}

// Resolver is the RepoNamer that asks git for each repo's origin remote. A
// result is cached for the life of the hub; a failure is not.
type Resolver struct {
	git   GitRunner
	repos string

	mu    sync.Mutex
	cache map[string]string
}

// NewResolver returns a Resolver for the repos under gitRepos.
func NewResolver(git GitRunner, gitRepos string) *Resolver {
	return &Resolver{git: git, repos: gitRepos, cache: map[string]string{}}
}

var remoteRE = regexp.MustCompile(`^(?:https://(?:[^/@]+@)?github\.com/|ssh://git@github\.com/|git@github\.com:)([A-Za-z0-9][A-Za-z0-9-]*)/([A-Za-z0-9._-]+?)(?:\.git)?/?$`)

// Slug implements RepoNamer.
func (r *Resolver) Slug(ctx context.Context, repoDir string) (string, bool) {
	if repoDir == "" || repoDir != filepath.Base(repoDir) || repoDir == "." || repoDir == ".." {
		return "", false
	}
	r.mu.Lock()
	s, ok := r.cache[repoDir]
	r.mu.Unlock()
	if ok {
		return s, true
	}
	out, err := r.git.Run(ctx, filepath.Join(r.repos, repoDir), "remote", "get-url", "origin")
	if err != nil {
		return "", false
	}
	m := remoteRE.FindStringSubmatch(strings.TrimSpace(string(out)))
	if m == nil {
		return "", false
	}
	s = m[1] + "/" + m[2]
	r.mu.Lock()
	r.cache[repoDir] = s
	r.mu.Unlock()
	return s, true
}
