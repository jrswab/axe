package tool

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/jrswab/axe/internal/hostcheck"
	"github.com/jrswab/axe/internal/provider"
	"github.com/jrswab/axe/internal/toolname"
)

const (
	serpAPIHost      = "serpapi.com"
	serpAPIMaxBytes  = 2 * 1024 * 1024
	serpAPIResultCap = 10
)

// @anchor:serpapi-search:entry Explicitly selected SerpApi search; Tavily web_search is unchanged.
func serpAPISearchEntry() ToolEntry {
	return ToolEntry{
		Definition: func() provider.Tool {
			return provider.Tool{
				Name:        toolname.SerpAPISearch,
				Description: "Search Google through SerpApi and return organic results with titles, source URLs and snippets.",
				Parameters: map[string]provider.ToolParameter{
					"query": {Type: "string", Description: "Search query.", Required: true},
				},
			}
		},
		Execute: serpAPISearchExecute,
	}
}

func serpAPISearchExecute(ctx context.Context, call provider.ToolCall, ec ExecContext) (result provider.ToolResult) {
	result.CallID = call.ID
	fail := func(message string) provider.ToolResult {
		return provider.ToolResult{CallID: call.ID, Content: message, IsError: true}
	}
	defer func() { toolVerboseLog(ec, toolname.SerpAPISearch, result, "SerpApi search") }()
	query := strings.TrimSpace(call.Arguments["query"])
	if query == "" {
		return fail("query is required")
	}
	key := os.Getenv("SERPAPI_API_KEY")
	if key == "" || strings.HasPrefix(key, "<") || strings.ContainsFunc(key, func(c rune) bool { return c < 33 || c > 126 }) {
		return fail("Set a valid SERPAPI_API_KEY (replace any placeholder).")
	}
	if len(ec.AllowedHosts) > 0 && !hostcheck.IsAllowed(serpAPIHost, ec.AllowedHosts) {
		return fail(serpAPIHost + " is not in allowed_hosts.")
	}

	params := url.Values{"engine": {"google_light"}, "q": {query}, "api_key": {key}}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://"+serpAPIHost+"/search.json?"+params.Encode(), nil)
	if err != nil {
		return fail("SerpApi search request could not be created.")
	}
	request.Header.Set("Accept", "application/json")
	client := &http.Client{
		Timeout:       30 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	response, err := client.Do(request)
	if err != nil {
		// net/http errors can contain the complete request URL, including the key.
		return fail("SerpApi search failed or was canceled; try again later.")
	}
	defer func() { _ = response.Body.Close() }()
	if response.StatusCode != http.StatusOK {
		message := "request failed"
		switch response.StatusCode {
		case http.StatusUnauthorized:
			message = "authentication failed; check SERPAPI_API_KEY"
		case http.StatusForbidden:
			message = "access denied; check your SerpApi account"
		case http.StatusTooManyRequests:
			message = "rate limited or out of searches; check your SerpApi account"
		}
		return fail(fmt.Sprintf("SerpApi search %s (HTTP %d).", message, response.StatusCode))
	}
	data, err := io.ReadAll(io.LimitReader(response.Body, serpAPIMaxBytes+1))
	if err != nil || len(data) > serpAPIMaxBytes {
		return fail("SerpApi search failed or exceeded the 2 MiB response limit.")
	}

	var envelope struct {
		Metadata struct {
			Status string `json:"status"`
		} `json:"search_metadata"`
		Error string `json:"error"`
		Rows  []struct {
			Title   string `json:"title"`
			Link    string `json:"link"`
			Date    string `json:"date"`
			Snippet string `json:"snippet"`
		} `json:"organic_results"`
	}
	if json.Unmarshal(data, &envelope) != nil {
		return fail("SerpApi search returned an invalid response.")
	}
	switch envelope.Error {
	case "Google Light hasn't returned any results for this query.", "Google hasn't returned any results for this query.":
		result.Content = "No results found."
		return result
	case "":
		// Continue with the organic results.
	default:
		return fail("SerpApi search failed: the API reported an error.")
	}
	if len(envelope.Rows) == 0 {
		if envelope.Rows == nil && envelope.Metadata.Status != "Success" {
			return fail("SerpApi search returned an invalid response.")
		}
		result.Content = "No results found."
		return result
	}

	var content strings.Builder
	count := 0
	for _, row := range envelope.Rows {
		if row.Title == "" || !validContextCitation(row.Link) {
			continue
		}
		if count > 0 {
			content.WriteString("\n\n")
		}
		content.WriteString("Title: ")
		content.WriteString(row.Title)
		content.WriteString("\nURL: ")
		content.WriteString(row.Link)
		if row.Date != "" {
			content.WriteString("\nDate: ")
			content.WriteString(row.Date)
		}
		content.WriteString("\nSnippet: ")
		content.WriteString(row.Snippet)
		count++
		if count == serpAPIResultCap {
			break
		}
	}
	if count == 0 {
		return fail("SerpApi search returned invalid results.")
	}
	result.Content = content.String()
	return result
}
