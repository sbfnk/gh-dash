package prssection

import (
	"sync"

	"charm.land/log/v2"
	checks "github.com/dlvhdr/x/gh-checks"

	"github.com/dlvhdr/gh-dash/v4/internal/config"
	"github.com/dlvhdr/gh-dash/v4/internal/data"
	"github.com/dlvhdr/gh-dash/v4/internal/tui/components/prrow"
)

func hidesPRs(cfg config.PrsSectionConfig) bool {
	return cfg.HideConflicts || cfg.HideFailingRequiredChecks
}

// visiblePRs leaves out the PRs that the section is configured to hide.
func visiblePRs(cfg config.PrsSectionConfig, prs []data.PullRequestData) []prrow.Data {
	hidden := make([]bool, len(prs))
	var wg sync.WaitGroup
	for i := range prs {
		pr := &prrow.PullRequest{Data: &prrow.Data{Primary: &prs[i]}}
		if cfg.HideConflicts && pr.HasConflicts() {
			hidden[i] = true
			continue
		}
		if cfg.HideFailingRequiredChecks && mayHaveFailingCheck(pr) {
			wg.Go(func() { hidden[i] = hasFailingRequiredCheck(prs[i]) })
		}
	}
	wg.Wait()

	visible := make([]prrow.Data, 0, len(prs))
	for i := range prs {
		if !hidden[i] {
			visible = append(visible, prrow.Data{Primary: &prs[i]})
		}
	}
	return visible
}

// mayHaveFailingCheck saves looking up the checks of a PR where all have passed or there are none. Pending counts, as a
// check can have failed while others still run.
func mayHaveFailingCheck(pr *prrow.PullRequest) bool {
	if pr.Data.Primary.State != "OPEN" {
		return false
	}
	switch pr.GetStatusChecksRollup() {
	case checks.CommitStateFailure, checks.CommitStateError,
		checks.CommitStatePending, checks.CommitStateExpected:
		return true
	}
	return false
}

// hasFailingRequiredCheck reports false when the lookup fails, so that the PR stays in the list.
func hasFailingRequiredCheck(pr data.PullRequestData) bool {
	owner, repo := pr.GetRepoNameAndOwner()
	failing, err := data.HasFailingRequiredCheck(owner, repo, pr.Number)
	if err != nil {
		log.Error("Failed looking up required checks", "repo", pr.GetRepoNameWithOwner(), "pr", pr.Number, "err", err)
		return false
	}
	return failing
}
