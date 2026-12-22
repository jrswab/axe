package tool

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/jrswab/axe/internal/hostcheck"
	"github.com/jrswab/axe/internal/provider"
	"github.com/jrswab/axe/internal/textutil"
	"github.com/jrswab/axe/internal/toolname"
)

const (
	tavilyDefaultURL       = "https://api.tavily.com"
	tavilyMaxResults       = 10
	tavilyMaxResponseBytes = 102400
	tavilyErrorBodyMax     = 500
	webSearchQueryLogMax   = 80
)

type tavilySearchRequest struct {
	Query         string `json:"query"`
	MaxResults    int    `json:"max_results"`
	SearchDepth   string `json:"search_depth"`
	APIKey        string `json:"api_key"`
	IncludeImages bool   `json:"include_images"`
	IncludeVideos bool   `json:"include_videos"`
}

type tavilySearchResult struct {
	Title   string `json:"title"`
	URL     string `json:"url"`
	Content string `json:"content"`
}

type tavilySearchResponse struct {
	Results []tavilySearchResult `json:"results"`
}

func webSearchEntry() ToolEntry {
	return ToolEntry{
		Definition: webSearchDefinition,
		Execute:    webSearchExecute,
	}
}

func webSearchDefinition() provider.Tool {
	return provider.Tool{
		Name:        toolname.WebSearch,
		Description: "Search the web using Tavily and return text results including titles, URLs, and snippets.",
		Parameters: map[string]provider.ToolParameter{
			"query": {
				Type:        "string",
				Description: "The search query to perform.",
				Required:    true,
			},
		},
	}
}

func webSearchExecute(ctx context.Context, call provider.ToolCall, ec ExecContext) (result provider.ToolResult) {
	query := call.Arguments["query"]

	defer func() {
		loggedQuery := query
		if len(loggedQuery) > webSearchQueryLogMax {
			loggedQuery = textutil.TruncateBytes(loggedQuery, webSearchQueryLogMax) + "..."
		}
		summary := fmt.Sprintf("query %q", loggedQuery)
		if result.IsError {
			summary = fmt.Sprintf("%s: %s", summary, truncateResultSummary(result.Content, 120))
		}
		toolVerboseLog(ec, toolname.WebSearch, result, summary)
	}()

	if query == "" {
		return provider.ToolResult{CallID: call.ID, Content: "query is required", IsError: true}
	}

	apiKey := os.Getenv("TAVILY_API_KEY")
	if apiKey == "" {
		return provider.ToolResult{CallID: call.ID, Content: "TAVILY_API_KEY environment variable is not set", IsError: true}
	}

	baseURL := os.Getenv("AXE_TAVILY_BASE_URL")
	if baseURL == "" {
		baseURL = tavilyDefaultURL
	}
	parsedBaseURL, err := url.Parse(baseURL)
	if err != nil {
		return provider.ToolResult{CallID: call.ID, Content: err.Error(), IsError: true}
	}
	if parsedBaseURL.Scheme == "" || parsedBaseURL.Hostname() == "" {
		return provider.ToolResult{
			CallID:  call.ID,
			Content: fmt.Sprintf("AXE_TAVILY_BASE_URL %q must be an absolute URL with a host", baseURL),
			IsError: true,
		}
	}
	// @anchor:web-search:policy Enforce allowed_hosts on the effective base URL host (AXE_TAVILY_BASE_URL or api.tavily.com) and on redirect destinations, without a private-IP block on operator-configured paths.
	if len(ec.AllowedHosts) > 0 && !hostcheck.IsAllowed(parsedBaseURL.Hostname(), ec.AllowedHosts) {
		return provider.ToolResult{CallID: call.ID, Content: fmt.Sprintf("%s is not in allowed_hosts.", parsedBaseURL.Hostname()), IsError: true}
	}

	body, err := json.Marshal(tavilySearchRequest{
		Query:         query,
		MaxResults:    tavilyMaxResults,
		SearchDepth:   "basic",
		APIKey:        apiKey,
		IncludeImages: false,
		IncludeVideos: false,
	})
	if err != nil {
		return provider.ToolResult{CallID: call.ID, Content: err.Error(), IsError: true}
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, baseURL+"/search", bytes.NewReader(body))
	if err != nil {
		return provider.ToolResult{CallID: call.ID, Content: err.Error(), IsError: true}
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+apiKey)

	client := &http.Client{
		CheckRedirect: func(redirectReq *http.Request, via []*http.Request) error {
			if err := checkWebSearchRedirect(redirectReq, ec.AllowedHosts); err != nil {
				return err
			}
			if len(via) >= 10 {
				return fmt.Errorf("stopped after 10 redirects")
			}
			return nil
		},
	}
	resp, err := client.Do(req)
	if err != nil {
		return provider.ToolResult{CallID: call.ID, Content: err.Error(), IsError: true}
	}
	defer func() {
		_ = resp.Body.Close()
	}()

	respBody, err := io.ReadAll(io.LimitReader(resp.Body, tavilyMaxResponseBytes+1))
	if err != nil {
		return provider.ToolResult{CallID: call.ID, Content: err.Error(), IsError: true}
	}

	if len(respBody) > tavilyMaxResponseBytes {
		return provider.ToolResult{CallID: call.ID, Content: "Tavily response too large to process", IsError: true}
	}

	if resp.StatusCode < http.StatusOK || resp.StatusCode >= http.StatusMultipleChoices {
		errorBody := string(respBody)
		if len(errorBody) > tavilyErrorBodyMax {
			errorBody = textutil.TruncateBytes(errorBody, tavilyErrorBodyMax)
		}
		return provider.ToolResult{
			CallID:  call.ID,
			Content: fmt.Sprintf("Tavily API error (HTTP %d): %s", resp.StatusCode, errorBody),
			IsError: true,
		}
	}

	var parsed tavilySearchResponse
	if err := json.Unmarshal(respBody, &parsed); err != nil {
		return provider.ToolResult{CallID: call.ID, Content: fmt.Sprintf("failed to parse Tavily response: %v", err), IsError: true}
	}

	if len(parsed.Results) == 0 {
		return provider.ToolResult{CallID: call.ID, Content: "No results found.", IsError: false}
	}

	var b strings.Builder
	for i, item := range parsed.Results {
		if i > 0 {
			b.WriteString("\n\n")
		}
		fmt.Fprintf(&b, "Title: %s\nURL: %s\nSnippet: %s", item.Title, item.URL, item.Content)
	}

	return provider.ToolResult{CallID: call.ID, Content: strings.TrimSpace(b.String()), IsError: false}
}

// webSearchLookupIPAddr is a test seam for redirect DNS resolution. It
// defaults to the system resolver.
var webSearchLookupIPAddr = func(ctx context.Context, host string) ([]net.IPAddr, error) {
	return net.DefaultResolver.LookupIPAddr(ctx, host)
}

// checkWebSearchRedirect enforces allowed_hosts when configured and always
// blocks redirect destinations that are or resolve to private/reserved IPs.
// The operator-set base URL itself remains exempt.
func checkWebSearchRedirect(redirectReq *http.Request, allowedHosts []string) error {
	host := redirectReq.URL.Hostname()
	if len(allowedHosts) > 0 && !hostcheck.IsAllowed(host, allowedHosts) {
		return fmt.Errorf("redirect host %s is not in allowed_hosts", host)
	}
	if ip := net.ParseIP(host); ip != nil {
		if hostcheck.IsPrivateIP(ip) {
			return fmt.Errorf("redirect host %s is a private/reserved IP", host)
		}
		return nil
	}
	if strings.EqualFold(strings.TrimSuffix(host, "."), "localhost") {
		return fmt.Errorf("redirect host %s is a private/reserved host", host)
	}
	lookupCtx, cancel := context.WithTimeout(redirectReq.Context(), 2*time.Second)
	defer cancel()
	addrs, err := webSearchLookupIPAddr(lookupCtx, host)
	if err != nil {
		// Resolution failure is not a positive non-public answer; the request
		// itself will fail unless a test transport handles it.
		return nil
	}
	for _, addr := range addrs {
		if hostcheck.IsPrivateIP(addr.IP) {
			return fmt.Errorf("redirect host %s resolves to private/reserved address %s", host, addr.IP)
		}
	}
	return nil
}

func truncateResultSummary(s string, maxLen int) string {
	if len(s) <= maxLen {
		return s
	}
	return textutil.TruncateBytes(s, maxLen) + "..."
}
