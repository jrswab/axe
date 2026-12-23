package tool

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/jrswab/axe/internal/hostcheck"
	"github.com/jrswab/axe/internal/provider"
	"github.com/jrswab/axe/internal/toolname"
)

const (
	searchAPIHost           = "www.searchapi.io"
	searchAPIEndpoint       = "https://" + searchAPIHost + "/api/v1/search"
	searchAPITimeout        = 30 * time.Second
	searchAPIResolveTimeout = 45 * time.Second
	searchAPIMaxBytes       = 2 * 1024 * 1024
	searchAPINoResults      = "Google didn't return any results."
)

var errSearchAPIStatus = errors.New("unexpected HTTP status")

type searchAPIRow struct {
	Title     string `json:"title"`
	Link      string `json:"link"`
	LinkToken string `json:"link_token"`
	Domain    string `json:"domain"`
	Date      string `json:"date"`
	Snippet   string `json:"snippet"`
}

// @anchor:searchapi-search:entry Explicitly selected Google search through SearchApi; Tavily web_search is unchanged.
func searchAPISearchEntry() ToolEntry {
	return ToolEntry{
		Definition: func() provider.Tool {
			return provider.Tool{
				Name:        toolname.SearchAPISearch,
				Description: "Search Google with SearchApi and return titles, source URLs and snippets.",
				Parameters: map[string]provider.ToolParameter{
					"query": {Type: "string", Description: "The Google search query. Operators such as site: are supported.", Required: true},
				},
			}
		},
		Execute: searchAPISearchExecute,
	}
}

func searchAPISearchExecute(ctx context.Context, call provider.ToolCall, ec ExecContext) (result provider.ToolResult) {
	result.CallID = call.ID
	fail := func(message string) provider.ToolResult {
		return provider.ToolResult{CallID: call.ID, Content: message, IsError: true}
	}
	defer func() { toolVerboseLog(ec, toolname.SearchAPISearch, result, "SearchApi search") }()

	query := strings.TrimSpace(call.Arguments["query"])
	if query == "" {
		return fail("query is required")
	}
	key := os.Getenv("SEARCHAPI_API_KEY")
	if key == "" || strings.HasPrefix(key, "<") || strings.ContainsFunc(key, func(c rune) bool { return c < 33 || c > 126 }) {
		return fail("Set a valid SEARCHAPI_API_KEY (replace any placeholder).")
	}
	if len(ec.AllowedHosts) > 0 && !hostcheck.IsAllowed(searchAPIHost, ec.AllowedHosts) {
		return fail(searchAPIHost + " is not in allowed_hosts.")
	}

	searchCtx, cancel := context.WithTimeout(ctx, searchAPITimeout)
	defer cancel()
	params := url.Values{"engine": {"google"}, "q": {query}}
	status, data, err := searchAPIDo(searchCtx, http.MethodGet, params, key, nil)
	if errors.Is(err, errSearchAPIStatus) {
		message := "request failed"
		switch status {
		case http.StatusUnauthorized, http.StatusForbidden:
			message = "authentication failed; check SEARCHAPI_API_KEY"
		case http.StatusTooManyRequests:
			message = "rate limit exceeded; try again later"
		}
		return fail(fmt.Sprintf("SearchApi search %s (HTTP %d).", message, status))
	}
	if err != nil {
		return fail("SearchApi search failed or was canceled; try again later.")
	}
	rows, err := parseSearchAPIRows(data)
	if err != nil {
		return fail(err.Error())
	}
	if len(rows) == 0 {
		result.Content = "No results found."
		return result
	}
	if resolve, err := strconv.ParseBool(os.Getenv("AXE_SEARCHAPI_RESOLVE_LINKS")); err != nil || resolve {
		resolveSearchAPILinks(ctx, key, rows)
	}

	blocks := make([]string, 0, len(rows))
	for _, row := range rows {
		title := row.Title
		if row.LinkToken != "" && row.Domain != "" {
			title = fmt.Sprintf("%s (%s)", title, row.Domain)
		}
		block := fmt.Sprintf("Title: %s\nURL: %s", title, row.Link)
		if row.Date != "" {
			block += "\nDate: " + row.Date
		}
		blocks = append(blocks, block+"\nSnippet: "+row.Snippet)
	}
	result.Content = strings.Join(blocks, "\n\n")
	return result
}

func parseSearchAPIRows(data []byte) ([]searchAPIRow, error) {
	invalid := errors.New("SearchApi search returned an invalid response")
	var envelope struct {
		Metadata json.RawMessage `json:"search_metadata"`
		Error    any             `json:"error"`
		Rows     *[]searchAPIRow `json:"organic_results"`
	}
	if json.Unmarshal(data, &envelope) != nil {
		return nil, invalid
	}
	if envelope.Error == searchAPINoResults {
		return nil, nil
	}
	if envelope.Error != nil && envelope.Error != "" {
		return nil, errors.New("SearchApi search failed: the API reported an error")
	}
	if envelope.Rows == nil {
		if len(envelope.Metadata) == 0 {
			return nil, invalid
		}
		return nil, nil // a completed search without organic results
	}
	rows := make([]searchAPIRow, 0, len(*envelope.Rows))
	for _, row := range *envelope.Rows {
		if row.Title != "" && validContextCitation(row.Link) {
			rows = append(rows, row)
		}
	}
	if len(rows) == 0 && len(*envelope.Rows) > 0 {
		return nil, invalid
	}
	return rows, nil
}

// resolveSearchAPILinks replaces Google's google.com/goto redirects, which
// often open a Google page instead of the site, with the publisher URL.
// It is best effort: a row that is not resolved keeps its redirect and token.
func resolveSearchAPILinks(ctx context.Context, key string, rows []searchAPIRow) {
	budget := searchAPIResolveTimeout
	if deadline, ok := ctx.Deadline(); ok {
		budget = min(budget, time.Until(deadline)/2) // leave time for the agent's answer
	}
	ctx, cancel := context.WithTimeout(ctx, budget)
	defer cancel()

	type item struct {
		ID        string `json:"id"`
		LinkToken string `json:"link_token,omitempty"`
		Link      string `json:"link,omitempty"`
		Error     any    `json:"error,omitempty"`
	}
	var pending []item
	for i, row := range rows {
		if row.LinkToken != "" {
			pending = append(pending, item{ID: strconv.Itoa(i), LinkToken: row.LinkToken})
		}
	}
	for stalled := 0; len(pending) > 0 && stalled < 2; {
		body, err := json.Marshal(map[string]any{"results": pending})
		if err != nil {
			return
		}
		_, data, err := searchAPIDo(ctx, http.MethodPost, url.Values{"engine": {"google_resolve"}}, key, body)
		if err != nil {
			return
		}
		var reply struct {
			Results    []item  `json:"results"`
			RetryAfter float64 `json:"retry_after"`
		}
		if json.Unmarshal(data, &reply) != nil {
			return
		}
		answers := make(map[string]item, len(reply.Results))
		for _, answer := range reply.Results {
			answers[answer.ID] = answer
		}
		var next []item
		for _, sent := range pending {
			answer, ok := answers[sent.ID]
			i, err := strconv.Atoi(sent.ID)
			switch {
			case !ok || err != nil || answer.Error != nil:
				// This link will not resolve; keep the redirect.
			case answer.LinkToken != "":
				next = append(next, item{ID: sent.ID, LinkToken: answer.LinkToken})
			case validContextCitation(answer.Link):
				rows[i].Link, rows[i].LinkToken = answer.Link, ""
			}
		}
		if len(next) == len(pending) {
			stalled++
		} else {
			stalled = 0
		}
		pending = next
		if len(pending) == 0 || stalled == 2 {
			return
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(time.Duration(max(reply.RetryAfter, 1) * float64(time.Second))):
		}
	}
}

func searchAPIDo(ctx context.Context, method string, params url.Values, key string, body []byte) (int, []byte, error) {
	request, err := http.NewRequestWithContext(ctx, method, searchAPIEndpoint+"?"+params.Encode(), bytes.NewReader(body))
	if err != nil {
		return 0, nil, err
	}
	request.Header.Set("Authorization", "Bearer "+key)
	request.Header.Set("Accept", "application/json")
	if body != nil {
		request.Header.Set("Content-Type", "application/json")
	}
	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	response, err := client.Do(request)
	if err != nil {
		return 0, nil, err
	}
	defer func() { _ = response.Body.Close() }()
	if response.StatusCode != http.StatusOK {
		return response.StatusCode, nil, errSearchAPIStatus
	}
	data, err := io.ReadAll(io.LimitReader(response.Body, searchAPIMaxBytes+1))
	if err == nil && len(data) > searchAPIMaxBytes {
		err = errors.New("response too large")
	}
	return response.StatusCode, data, err
}
