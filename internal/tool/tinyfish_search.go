package tool

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jrswab/axe/internal/hostcheck"
	"github.com/jrswab/axe/internal/provider"
	"github.com/jrswab/axe/internal/toolname"
)

// @anchor:tinyfish-search:entry Explicitly selected TinySearch search; Tavily web_search is unchanged.
func tinyfishSearchEntry() ToolEntry {
	return ToolEntry{
		Definition: func() provider.Tool {
			return provider.Tool{
				Name:        toolname.TinyFishSearch,
				Description: "Search the web with TinySearch (TinyFish) and return titles, source URLs and snippets.",
				Parameters: map[string]provider.ToolParameter{
					"query": {Type: "string", Description: "Search query (1 to 2000 characters).", Required: true},
				},
			}
		},
		Execute: tinyfishSearchExecute,
	}
}

func tinyfishSearchExecute(ctx context.Context, call provider.ToolCall, ec ExecContext) (result provider.ToolResult) {
	result.CallID = call.ID
	fail := func(message string) provider.ToolResult {
		return provider.ToolResult{CallID: call.ID, Content: message, IsError: true}
	}
	defer func() { toolVerboseLog(ec, toolname.TinyFishSearch, result, "TinySearch search") }()
	query := call.Arguments["query"]
	if !utf8.ValidString(query) || strings.TrimSpace(query) == "" || utf8.RuneCountInString(query) > 2000 {
		return fail("TinySearch query must contain 1 to 2000 characters.")
	}
	key := os.Getenv("TINYFISH_API_KEY")
	if key == "" || strings.HasPrefix(key, "<") || strings.EqualFold(key, "YOUR_TINYFISH_API_KEY") || strings.EqualFold(key, "YOUR_API_KEY") || strings.ContainsFunc(key, func(c rune) bool { return c < 33 || c > 126 }) {
		return fail("Set a valid TINYFISH_API_KEY (replace any placeholder).")
	}
	if len(ec.AllowedHosts) > 0 && !hostcheck.IsAllowed("api.search.tinyfish.ai", ec.AllowedHosts) {
		return fail("api.search.tinyfish.ai is not in allowed_hosts.")
	}
	requestCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	endpoint := "https://api.search.tinyfish.ai?" + url.Values{"query": {query}}.Encode()
	request, err := http.NewRequestWithContext(requestCtx, http.MethodGet, endpoint, nil)
	if err != nil {
		return fail("TinySearch request could not be created.")
	}
	request.Header.Set("X-API-Key", key)
	request.Header.Set("X-TF-Client-Name", "axe")
	client := &http.Client{Timeout: 30 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	response, err := client.Do(request)
	if err != nil {
		return fail("TinySearch search failed or was canceled; try again later.")
	}
	defer func() { _ = response.Body.Close() }()
	if response.StatusCode != http.StatusOK {
		message := "request failed"
		switch response.StatusCode {
		case 401:
			message = "authentication failed; check TINYFISH_API_KEY"
		case 402:
			message = "credits exhausted; check your TinyFish account"
		case 403:
			message = "request refused"
		case 429:
			message = "rate limited; check your TinyFish account"
		case 503:
			message = "temporarily unavailable; try again later"
		}
		return fail(fmt.Sprintf("TinySearch search %s (HTTP %d).", message, response.StatusCode))
	}
	const maxBytes = 2 * 1024 * 1024
	data, err := io.ReadAll(io.LimitReader(response.Body, maxBytes+1))
	if err != nil || len(data) > maxBytes {
		return fail("TinySearch search failed or exceeded the 2 MiB response limit.")
	}
	var envelope struct {
		Results json.RawMessage `json:"results"`
	}
	if json.Unmarshal(data, &envelope) != nil || len(envelope.Results) == 0 {
		return fail("TinySearch search returned an invalid response.")
	}
	var rows []*struct {
		Title   *string `json:"title"`
		URL     *string `json:"url"`
		Snippet *string `json:"snippet"`
		Date    *string `json:"date"`
	}
	if !bytes.Equal(envelope.Results, []byte("null")) && json.Unmarshal(envelope.Results, &rows) != nil {
		return fail("TinySearch search returned invalid results.")
	}
	results := make([]string, 0, len(rows))
	for _, row := range rows {
		if row == nil || row.Title == nil || row.URL == nil || !validContextCitation(*row.URL) {
			return fail("TinySearch search returned invalid results.")
		}
		entry := fmt.Sprintf("Title: %s\nURL: %s", *row.Title, *row.URL)
		if row.Date != nil && strings.TrimSpace(*row.Date) != "" {
			entry += "\nDate: " + *row.Date
		}
		snippet := ""
		if row.Snippet != nil {
			snippet = *row.Snippet
		}
		results = append(results, entry+"\nSnippet: "+snippet)
	}
	if len(results) == 0 {
		result.Content = "No results found."
	} else {
		result.Content = strings.Join(results, "\n\n")
	}
	return result
}
