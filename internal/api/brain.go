package api

import (
	"context"

	"github.com/ezjones/tyson-loop/internal/commits"
	"github.com/ezjones/tyson-loop/internal/monitor"
)

// BrainSource supplies the Brain page: commits per day from read-only git and
// spend per day from run folders.
type BrainSource interface {
	Commits(ctx context.Context) []commits.RepoDays
	Spend() monitor.SpendResult
}

type brainCommits struct {
	Days  int                `json:"days"`
	Repos []commits.RepoDays `json:"repos"`
}

// Brain is what GET /api/brain serves.
type Brain struct {
	Commits brainCommits        `json:"commits"`
	Spend   monitor.SpendResult `json:"spend"`
}

func brainSnap(ctx context.Context, br BrainSource) Brain {
	out := Brain{Commits: brainCommits{Days: 30, Repos: []commits.RepoDays{}}, Spend: monitor.SpendResult{Days: 7, Repos: []monitor.SpendRepo{}}}
	if br == nil {
		return out
	}
	if c := br.Commits(ctx); c != nil {
		out.Commits.Repos = c
	}
	if s := br.Spend(); s.Repos != nil {
		out.Spend.Repos = s.Repos
	}
	return out
}
