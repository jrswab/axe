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
	description := "Search the web using Tavily and return text results including titles, URLs, and snippets."
	if name, err := webSearchProvider(); err == nil && name == webSearchProviderKeen {
		description = "Search the web using Keenable and return text results including titles, URLs, and snippets."
	}
	return provider.Tool{
		Name:        toolname.WebSearch,
		Description: description,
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

	searchProvider, err := webSearchProvider()
	if err != nil {
		return provider.ToolResult{CallID: call.ID, Content: err.Error(), IsError: true}
	}
	if searchProvider == webSearchProviderKeen {
		return keenableSearch(ctx, call, ec, query)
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
	// @anchor:web-search:policy Enforce allowed_hosts on the effective base URL host (AXE_TAVILY_BASE_URL or api.tavily.com) and on redirect destinations, without a private-IP block on operator-configured paths. Redirect connections are dialed through webSearchTransport, which validates and pins the destination address so a DNS answer cannot change between check and connect.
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
		Transport: webSearchTransport(parsedBaseURL.Hostname()),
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

// webSearchDialContext is a test seam for the dialer behind the guarded web
// search transport. It defaults to a net.Dialer.
var webSearchDialContext = func(ctx context.Context, network, addr string) (net.Conn, error) {
	return (&net.Dialer{}).DialContext(ctx, network, addr)
}

// webSearchResolverFunc adapts the webSearchLookupIPAddr seam to the
// hostcheck.Resolver interface.
type webSearchResolverFunc func(ctx context.Context, host string) ([]net.IPAddr, error)

// LookupIPAddr implements hostcheck.Resolver.
func (f webSearchResolverFunc) LookupIPAddr(ctx context.Context, host string) ([]net.IPAddr, error) {
	return f(ctx, host)
}

// webSearchTransport returns the HTTP transport for web search requests. On
// the default transport it installs a guarded DialContext that validates every
// dialed host (except the operator-configured base URL host, which stays
// exempt from the private-IP check) and dials the validated address, so a
// redirect destination cannot resolve to a different address between the
// redirect check and the connection. A replaced http.DefaultTransport (as used
// by test fixtures) is passed through unchanged.
func webSearchTransport(baseHost string) http.RoundTripper {
	base := http.DefaultTransport
	transport, ok := base.(*http.Transport)
	if !ok {
		return base
	}
	transport = transport.Clone()
	// Match mcpclient: an environment proxy must not bypass the host checks by
	// accepting the proxy address while reaching a private target.
	transport.Proxy = nil
	transport.DialContext = webSearchGuardedDialContext(baseHost)
	return transport
}

// webSearchGuardedDialContext returns a DialContext that resolves the dialed
// host, rejects non-public addresses (failing closed on resolution errors),
// and dials the validated IP so the connection is pinned to the address that
// passed the check. baseHost — the operator-configured base URL host — is the
// only host exempt from the check, and that exemption never extends to a
// redirect to a different host.
func webSearchGuardedDialContext(baseHost string) func(ctx context.Context, network, addr string) (net.Conn, error) {
	return func(ctx context.Context, network, addr string) (net.Conn, error) {
		host, port, err := net.SplitHostPort(addr)
		if err != nil {
			return nil, err
		}
		target := addr
		if !strings.EqualFold(host, baseHost) {
			ip, checkErr := hostcheck.CheckHost(ctx, host, nil, webSearchResolverFunc(webSearchLookupIPAddr))
			if checkErr != nil {
				return nil, fmt.Errorf("redirect host %q blocked: %w", host, checkErr)
			}
			if ip != nil && port != "" {
				target = net.JoinHostPort(ip.String(), port)
			}
		}
		return webSearchDialContext(ctx, network, target)
	}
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
		// Fail closed: an unresolvable redirect destination must not fall
		// through to an unchecked connection. The guarded dialer enforces the
		// same policy at connect time.
		return fmt.Errorf("redirect host %s could not be resolved: %w", host, err)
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
