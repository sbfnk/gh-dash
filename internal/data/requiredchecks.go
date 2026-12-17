package data

import (
	"slices"

	gh "github.com/cli/go-gh/v2/pkg/api"
	graphql "github.com/cli/shurcooL-graphql"
	checks "github.com/dlvhdr/x/gh-checks"
)

// HasFailingRequiredCheck asks GitHub whether a check that has to pass before the PR can be merged has failed on its
// last commit. Search results can't say which checks are required, as that takes the PR's number as an argument. Only
// the first 100 checks are looked at.
func HasFailingRequiredCheck(owner, repo string, number int) (bool, error) {
	if client == nil {
		c, err := gh.DefaultGraphQLClient()
		if err != nil {
			return false, err
		}
		client = c
	}

	type checkContext struct {
		CheckRun struct {
			Conclusion string
			IsRequired bool `graphql:"isRequired(pullRequestNumber: $number)"`
		} `graphql:"... on CheckRun"`
		StatusContext struct {
			State      string
			IsRequired bool `graphql:"isRequired(pullRequestNumber: $number)"`
		} `graphql:"... on StatusContext"`
	}
	var result struct {
		Repository struct {
			PullRequest struct {
				Commits struct {
					Nodes []struct {
						Commit struct {
							StatusCheckRollup struct {
								Contexts struct {
									Nodes []checkContext
								} `graphql:"contexts(first: 100)"`
							}
						}
					}
				} `graphql:"commits(last: 1)"`
			} `graphql:"pullRequest(number: $number)"`
		} `graphql:"repository(owner: $owner, name: $repo)"`
	}
	err := client.Query("RequiredChecks", &result, map[string]any{
		"owner":  graphql.String(owner),
		"repo":   graphql.String(repo),
		"number": graphql.Int(number),
	})
	if err != nil {
		return false, err
	}

	for _, node := range result.Repository.PullRequest.Commits.Nodes {
		if slices.ContainsFunc(node.Commit.StatusCheckRollup.Contexts.Nodes, func(c checkContext) bool {
			state := checks.CommitState(c.StatusContext.State)
			return c.CheckRun.IsRequired && checks.IsConclusionAFailure(c.CheckRun.Conclusion) ||
				c.StatusContext.IsRequired &&
					(state == checks.CommitStateFailure || state == checks.CommitStateError)
		}) {
			return true, nil
		}
	}
	return false, nil
}
