package prssection

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/dlvhdr/gh-dash/v4/internal/config"
)

// checksServer answers the search with one PR per rollup state, and the lookup of a PR's checks from checks, by number.
type checksServer struct {
	rollups []string
	checks  map[int]string

	mu       sync.Mutex
	lookedUp []int
}

func (s *checksServer) RoundTrip(req *http.Request) (*http.Response, error) {
	var query struct {
		Query     string
		Variables struct{ Number int }
	}
	if err := json.NewDecoder(req.Body).Decode(&query); err != nil {
		return nil, err
	}

	const commits = `"commits":{"nodes":[{"commit":{"statusCheckRollup":{%s}}}]}`
	status := http.StatusOK
	var body string
	if strings.Contains(query.Query, "isRequired") {
		number := query.Variables.Number
		s.mu.Lock()
		s.lookedUp = append(s.lookedUp, number)
		s.mu.Unlock()
		nodes, ok := s.checks[number]
		if !ok {
			status = http.StatusBadGateway
		}
		body = fmt.Sprintf(`{"data":{"repository":{"pullRequest":{`+commits+`}}}}`,
			`"contexts":{"nodes":[`+nodes+`]}`)
	} else {
		prs := make([]string, len(s.rollups))
		for i, state := range s.rollups {
			prs[i] = fmt.Sprintf(`{"number":%d,"state":"OPEN","mergeable":"MERGEABLE",`+commits+`}`,
				i+1, `"state":"`+state+`"`)
		}
		body = fmt.Sprintf(`{"data":{"search":{"nodes":[%s],"issueCount":%d,"pageInfo":{"hasNextPage":false}}}}`,
			strings.Join(prs, ","), len(prs))
	}
	return &http.Response{
		StatusCode: status,
		Request:    req,
		Header:     http.Header{"Content-Type": []string{"application/json"}},
		Body:       io.NopCloser(strings.NewReader(body)),
	}, nil
}

func TestHideFailingRequiredChecks(t *testing.T) {
	server := &checksServer{
		rollups: []string{"SUCCESS", "FAILURE", "FAILURE", "PENDING", "PENDING", "FAILURE", "FAILURE"},
		checks: map[int]string{
			2: `{"conclusion":"SUCCESS","isRequired":true},{"conclusion":"FAILURE","isRequired":true}`,
			3: `{"conclusion":"SUCCESS","isRequired":true},{"conclusion":"FAILURE","isRequired":false}`,
			4: `{"conclusion":null,"isRequired":true},{"conclusion":"TIMED_OUT","isRequired":true}`,
			5: `{"conclusion":null,"isRequired":true}`,
			6: `{"state":"ERROR","isRequired":true}`,
			// 7 is missing, so its lookup fails and the PR has to stay.
		},
	}
	m := newFetchModel(t, config.PrsSectionConfig{HideFailingRequiredChecks: true}, server)
	fetchPage(t, m)

	require.Equal(t, []int{1, 3, 5, 7}, numbers(m))
	require.Equal(t, 4, m.TotalCount)
	require.ElementsMatch(t, []int{2, 3, 4, 5, 6, 7}, server.lookedUp)
}

func TestHideFailingRequiredChecks_OffLooksNothingUp(t *testing.T) {
	server := &checksServer{rollups: []string{"FAILURE"}}
	m := newFetchModel(t, config.PrsSectionConfig{HideConflicts: true}, server)
	fetchPage(t, m)

	require.Equal(t, []int{1}, numbers(m))
	require.Empty(t, server.lookedUp)
}
