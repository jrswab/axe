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
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/jrswab/axe/internal/hostcheck"
	"github.com/jrswab/axe/internal/provider"
	"github.com/jrswab/axe/internal/toolname"
)

// @anchor:context-search:entry Explicitly selected Context.dev search; Tavily web_search is unchanged.
func contextSearchEntry() ToolEntry {
	return ToolEntry{
		Definition: func() provider.Tool {
			return provider.Tool{
				Name:        toolname.ContextSearch,
				Description: "Search the web with Context.dev and return titles, source URLs and query-relevant Highlights.",
				Parameters: map[string]provider.ToolParameter{
					"query": {Type: "string", Description: "Search query (1 to 500 characters).", Required: true},
				},
			}
		},
		Execute: contextSearchExecute,
	}
}

func contextSearchExecute(ctx context.Context, call provider.ToolCall, ec ExecContext) (result provider.ToolResult) {
	result.CallID = call.ID
	fail := func(message string) provider.ToolResult {
		return provider.ToolResult{CallID: call.ID, Content: message, IsError: true}
	}
	defer func() { toolVerboseLog(ec, toolname.ContextSearch, result, "Context.dev search") }()
	query := call.Arguments["query"]
	if !utf8.ValidString(query) || strings.TrimSpace(query) == "" || utf8.RuneCountInString(query) > 500 {
		return fail("Context query must contain 1 to 500 characters.")
	}
	key := os.Getenv("CONTEXT_DEV_API_KEY")
	if key == "" || strings.HasPrefix(key, "<") || strings.EqualFold(key, "YOUR_CONTEXT_API_KEY") || strings.EqualFold(key, "YOUR_API_KEY") || strings.ContainsFunc(key, func(c rune) bool { return c < 33 || c > 126 }) {
		return fail("Set a valid CONTEXT_DEV_API_KEY (replace any placeholder).")
	}
	if len(ec.AllowedHosts) > 0 && !hostcheck.IsAllowed("api.context.dev", ec.AllowedHosts) {
		return fail("api.context.dev is not in allowed_hosts.")
	}
	body, err := json.Marshal(map[string]any{"query": query, "numResults": 10, "highlightsOptions": map[string]bool{"enabled": true}})
	if err != nil {
		return fail("Context search request could not be encoded.")
	}
	requestCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	request, err := http.NewRequestWithContext(requestCtx, http.MethodPost, "https://api.context.dev/v1/web/search", bytes.NewReader(body))
	if err != nil {
		return fail("Context search request could not be created.")
	}
	request.Header.Set("Authorization", "Bearer "+key)
	request.Header.Set("Content-Type", "application/json")
	client := &http.Client{Timeout: 30 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	response, err := client.Do(request)
	if err != nil {
		return fail("Context search failed or was canceled; try again later.")
	}
	defer func() { _ = response.Body.Close() }()
	if response.StatusCode != http.StatusOK {
		message := "request failed"
		switch response.StatusCode {
		case 401, 403:
			message = "authentication failed; check your API key and permissions"
		case 402:
			message = "credits exhausted; check your Context account"
		case 429:
			message = "rate limit exceeded; try again later"
		}
		return fail(fmt.Sprintf("Context search %s (HTTP %d).", message, response.StatusCode))
	}
	const maxBytes = 2 * 1024 * 1024
	data, err := io.ReadAll(io.LimitReader(response.Body, maxBytes+1))
	if err != nil || len(data) > maxBytes {
		return fail("Context search failed or exceeded the 2 MiB response limit.")
	}
	var envelope struct {
		Results json.RawMessage `json:"results"`
		Partial json.RawMessage `json:"partial"`
	}
	if json.Unmarshal(data, &envelope) != nil || len(envelope.Results) == 0 || bytes.Equal(envelope.Results, []byte("null")) || (len(envelope.Partial) > 0 && !bytes.Equal(envelope.Partial, []byte("false"))) {
		return fail("Context search returned invalid or partial results.")
	}
	var rows []*struct {
		Title       *string `json:"title"`
		URL         *string `json:"url"`
		Description *string `json:"description"`
		Highlights  *struct {
			Code     string     `json:"code"`
			Passages *[]*string `json:"highlights"`
		} `json:"highlights"`
	}
	if json.Unmarshal(envelope.Results, &rows) != nil {
		return fail("Context search returned invalid results.")
	}
	results := make([]string, 0, min(len(rows), 10))
	for _, row := range rows {
		if row == nil || row.Title == nil || row.URL == nil || !validContextCitation(*row.URL) {
			return fail("Context search returned invalid results.")
		}
		var passages []string
		if row.Highlights != nil {
			if row.Highlights.Code == "" || (row.Highlights.Code == "SUCCESS" && row.Highlights.Passages == nil) {
				return fail("Context search returned invalid Highlights.")
			}
			if row.Highlights.Code == "SUCCESS" {
				for _, passage := range *row.Highlights.Passages {
					if passage == nil {
						return fail("Context search returned invalid Highlights.")
					}
					if strings.TrimSpace(*passage) != "" {
						passages = append(passages, *passage)
					}
				}
			}
		}
		snippet := strings.Join(passages, "\n")
		if len(passages) == 0 {
			snippet = "Search description: "
			if row.Description != nil {
				snippet += *row.Description
			}
		}
		if len(results) < 10 {
			results = append(results, fmt.Sprintf("Title: %s\nURL: %s\nSnippet: %s", *row.Title, *row.URL, snippet))
		}
	}
	if len(results) == 0 {
		result.Content = "No results found."
	} else {
		result.Content = strings.Join(results, "\n\n")
	}
	return result
}

func validContextCitation(raw string) bool {
	if strings.ContainsFunc(raw, func(c rune) bool { return unicode.IsControl(c) || unicode.IsSpace(c) || c == '\\' }) {
		return false
	}
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" || u.User != nil {
		return false
	}
	if port := u.Port(); port != "" {
		n, err := strconv.Atoi(port)
		if err != nil || n < 1 || n > 65535 {
			return false
		}
	}
	return true
}
