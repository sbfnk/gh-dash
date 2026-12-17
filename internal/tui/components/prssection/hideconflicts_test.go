package prssection

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	gh "github.com/cli/go-gh/v2/pkg/api"
	"github.com/stretchr/testify/require"

	"github.com/dlvhdr/gh-dash/v4/internal/config"
	"github.com/dlvhdr/gh-dash/v4/internal/data"
	"github.com/dlvhdr/gh-dash/v4/internal/tui/constants"
	"github.com/dlvhdr/gh-dash/v4/internal/tui/context"
	"github.com/dlvhdr/gh-dash/v4/internal/tui/theme"
)

type pagedSearch struct {
	pages    [][]string // the mergeable state of each PR, by page
	requests int
}

func (s *pagedSearch) RoundTrip(*http.Request) (*http.Response, error) {
	total, number := 0, 0
	nodes := []map[string]any{}
	for i, page := range s.pages {
		total += len(page)
		for _, mergeable := range page {
			number++
			if i == s.requests {
				nodes = append(nodes, map[string]any{
					"number": number, "state": "OPEN", "mergeable": mergeable,
				})
			}
		}
	}
	s.requests++
	body, err := json.Marshal(map[string]any{"data": map[string]any{"search": map[string]any{
		"nodes":      nodes,
		"issueCount": total,
		"pageInfo":   map[string]any{"hasNextPage": s.requests < len(s.pages), "endCursor": "next"},
	}}})
	return &http.Response{
		StatusCode: http.StatusOK,
		Header:     http.Header{"Content-Type": []string{"application/json"}},
		Body:       io.NopCloser(strings.NewReader(string(body))),
	}, err
}

func newFetchModel(t *testing.T, section config.PrsSectionConfig, search http.RoundTripper) *Model {
	t.Helper()
	client, err := gh.NewGraphQLClient(gh.ClientOptions{
		Host: "github.com", AuthToken: "fake-token", Transport: search,
	})
	require.NoError(t, err)
	data.SetClient(client)
	t.Cleanup(func() { data.SetClient(nil) })

	cfg, err := config.ParseConfig(config.Location{
		ConfigFlag:       "../../../config/testdata/test-config.yml",
		SkipGlobalConfig: true,
	})
	require.NoError(t, err)
	cfg.Defaults.PrsLimit = 2
	thm := theme.ParseTheme(&cfg)
	ctx := &context.ProgramContext{
		Config:    &cfg,
		Theme:     thm,
		Styles:    context.InitStyles(thm),
		StartTask: func(context.Task) tea.Cmd { return nil },
	}
	section.Title = "t"
	m := NewModel(1, ctx, section, time.Now(), time.Now())
	return &m
}

func fetchPage(t *testing.T, m *Model) {
	t.Helper()
	// The commands are: start the task, fetch, show the spinner.
	cmds := m.FetchNextPageSectionRows()
	require.Len(t, cmds, 3)
	msg, ok := cmds[1]().(constants.TaskFinishedMsg)
	require.True(t, ok)
	require.NoError(t, msg.Err)
	m.Update(msg.Msg)
}

func numbers(m *Model) []int {
	var out []int
	for _, pr := range m.Prs {
		out = append(out, pr.Primary.Number)
	}
	return out
}

func TestHideConflicts_OffShowsEverything(t *testing.T) {
	m := newFetchModel(t, config.PrsSectionConfig{}, &pagedSearch{pages: [][]string{{"CONFLICTING", "MERGEABLE"}}})
	fetchPage(t, m)
	require.Equal(t, []int{1, 2}, numbers(m))
	require.Equal(t, 2, m.TotalCount)
}

func TestHideConflicts_KeepsUnknownAndAdjustsTotal(t *testing.T) {
	m := newFetchModel(t, config.PrsSectionConfig{HideConflicts: true}, &pagedSearch{
		pages: [][]string{{"MERGEABLE", "UNKNOWN"}, {"MERGEABLE", "CONFLICTING"}},
	})
	fetchPage(t, m)
	require.Equal(t, []int{1, 2}, numbers(m))
	require.Equal(t, 4, m.TotalCount)

	fetchPage(t, m)
	require.Equal(t, []int{1, 2, 3}, numbers(m))
	require.Equal(t, 3, m.TotalCount)
}

func TestHideConflicts_FetchesOnUntilThePageIsFull(t *testing.T) {
	search := &pagedSearch{pages: [][]string{
		{"CONFLICTING", "CONFLICTING"},
		{"MERGEABLE", "CONFLICTING"},
		{"MERGEABLE", "MERGEABLE"},
		{"MERGEABLE"},
	}}
	m := newFetchModel(t, config.PrsSectionConfig{HideConflicts: true}, search)
	fetchPage(t, m)
	require.Equal(t, 3, search.requests)
	require.Equal(t, []int{3, 5, 6}, numbers(m))
	require.Equal(t, 4, m.TotalCount)
}

func TestHideConflicts_AllHidden(t *testing.T) {
	m := newFetchModel(t, config.PrsSectionConfig{HideConflicts: true}, &pagedSearch{pages: [][]string{{"CONFLICTING"}}})
	fetchPage(t, m)
	require.Empty(t, m.Prs)
	require.Equal(t, 0, m.TotalCount)
}

func TestHideConflicts_RefreshResetsHiddenCount(t *testing.T) {
	search := &pagedSearch{pages: [][]string{{"CONFLICTING", "MERGEABLE"}}}
	m := newFetchModel(t, config.PrsSectionConfig{HideConflicts: true}, search)
	fetchPage(t, m)
	m.PageInfo = nil
	search.requests = 0
	fetchPage(t, m)
	require.Equal(t, []int{2}, numbers(m))
	require.Equal(t, 1, m.TotalCount)
}
