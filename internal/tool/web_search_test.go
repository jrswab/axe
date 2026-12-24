package tool

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/jrswab/axe/internal/provider"
)

type webSearchRequestTarget struct {
	scheme string
	host   string
}

type webSearchFixtureTransport struct {
	base   http.RoundTripper
	target string
	record func(*http.Request)
}

func (f webSearchFixtureTransport) RoundTrip(request *http.Request) (*http.Response, error) {
	if f.record != nil {
		f.record(request)
	}
	copy := request.Clone(request.Context())
	copy.URL.Scheme = "http"
	copy.URL.Host = strings.TrimPrefix(f.target, "http://")
	return f.base.RoundTrip(copy)
}

func redirectWebSearchDefaultTransport(t *testing.T, target string) *[]webSearchRequestTarget {
	t.Helper()
	old := http.DefaultTransport
	var seen []webSearchRequestTarget
	http.DefaultTransport = webSearchFixtureTransport{
		base:   old,
		target: target,
		record: func(r *http.Request) {
			seen = append(seen, webSearchRequestTarget{scheme: r.URL.Scheme, host: r.URL.Host})
		},
	}
	t.Cleanup(func() { http.DefaultTransport = old })
	return &seen
}

// stubPublicWebSearchLookup makes the redirect preflight resolve any hostname
// to a public address. Fixture-transport tests redirect to reserved example
// hostnames that cannot resolve in the test environment, and the preflight
// fails closed on lookup errors.
func stubPublicWebSearchLookup(t *testing.T) {
	t.Helper()
	oldLookup := webSearchLookupIPAddr
	webSearchLookupIPAddr = func(_ context.Context, _ string) ([]net.IPAddr, error) {
		return []net.IPAddr{{IP: net.ParseIP("93.184.216.34")}}, nil
	}
	t.Cleanup(func() { webSearchLookupIPAddr = oldLookup })
}

func TestWebSearch_EmptyQuery(t *testing.T) {
	t.Setenv("TAVILY_API_KEY", "test-key")
	t.Setenv("AXE_WEB_SEARCH_PROVIDER", "tavily")

	entry := webSearchEntry()
	result := entry.Execute(context.Background(), provider.ToolCall{ID: "ws-empty", Arguments: map[string]string{}}, ExecContext{})

	if !result.IsError {
		t.Fatal("expected IsError true")
	}
	if !strings.Contains(result.Content, "query is required") {
		t.Errorf("Content = %q, want contains %q", result.Content, "query is required")
	}
}

func TestWebSearch_MissingQueryArgument(t *testing.T) {
	t.Setenv("TAVILY_API_KEY", "test-key")
	t.Setenv("AXE_WEB_SEARCH_PROVIDER", "tavily")

	entry := webSearchEntry()
	result := entry.Execute(context.Background(), provider.ToolCall{ID: "ws-missing-query", Arguments: map[string]string{"query": ""}}, ExecContext{})

	if !result.IsError {
		t.Fatal("expected IsError true")
	}
	if !strings.Contains(result.Content, "query is required") {
		t.Errorf("Content = %q, want contains %q", result.Content, "query is required")
	}
}

func TestWebSearch_MissingAPIKey(t *testing.T) {
	t.Setenv("TAVILY_API_KEY", "")
	t.Setenv("AXE_WEB_SEARCH_PROVIDER", "tavily")

	entry := webSearchEntry()
	result := entry.Execute(context.Background(), provider.ToolCall{ID: "ws-missing-key", Arguments: map[string]string{"query": "test"}}, ExecContext{})

	if !result.IsError {
		t.Fatal("expected IsError true")
	}
	if !strings.Contains(result.Content, "TAVILY_API_KEY environment variable is not set") {
		t.Errorf("Content = %q, want contains %q", result.Content, "TAVILY_API_KEY environment variable is not set")
	}
}

func TestWebSearch_Success(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"results":[{"title":"Result 1","url":"https://example.com/1","content":"Snippet 1"},{"title":"Result 2","url":"https://example.com/2","content":"Snippet 2"}]}`))
	}))
	defer ts.Close()

	t.Setenv("TAVILY_API_KEY", "test-key")
	t.Setenv("AXE_WEB_SEARCH_PROVIDER", "tavily")
	t.Setenv("AXE_TAVILY_BASE_URL", ts.URL)

	entry := webSearchEntry()
	call := provider.ToolCall{ID: "ws-success", Arguments: map[string]string{"query": "test query"}}
	result := entry.Execute(context.Background(), call, ExecContext{})

	if result.IsError {
		t.Fatalf("expected IsError false, got true with content %q", result.Content)
	}
	if !strings.Contains(result.Content, "Title: Result 1") {
		t.Errorf("Content = %q, want contains %q", result.Content, "Title: Result 1")
	}
	if !strings.Contains(result.Content, "URL: https://example.com/1") {
		t.Errorf("Content = %q, want contains %q", result.Content, "URL: https://example.com/1")
	}
	if !strings.Contains(result.Content, "Snippet: Snippet 1") {
		t.Errorf("Content = %q, want contains %q", result.Content, "Snippet: Snippet 1")
	}
	if !strings.Contains(result.Content, "Title: Result 2") {
		t.Errorf("Content = %q, want contains %q", result.Content, "Title: Result 2")
	}
	if result.CallID != call.ID {
		t.Errorf("CallID = %q, want %q", result.CallID, call.ID)
	}
}

func TestWebSearch_CallIDPassthrough(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"results":[{"title":"Result","url":"https://example.com","content":"Snippet"}]}`))
	}))
	defer ts.Close()

	t.Setenv("TAVILY_API_KEY", "test-key")
	t.Setenv("AXE_WEB_SEARCH_PROVIDER", "tavily")
	t.Setenv("AXE_TAVILY_BASE_URL", ts.URL)

	entry := webSearchEntry()
	call := provider.ToolCall{ID: "ws-unique-42", Arguments: map[string]string{"query": "test"}}
	result := entry.Execute(context.Background(), call, ExecContext{})

	if result.CallID != "ws-unique-42" {
		t.Errorf("CallID = %q, want %q", result.CallID, "ws-unique-42")
	}
}

func TestWebSearch_EmptyResults(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"results":[]}`))
	}))
	defer ts.Close()

	t.Setenv("TAVILY_API_KEY", "test-key")
	t.Setenv("AXE_WEB_SEARCH_PROVIDER", "tavily")
	t.Setenv("AXE_TAVILY_BASE_URL", ts.URL)

	entry := webSearchEntry()
	result := entry.Execute(context.Background(), provider.ToolCall{ID: "ws-empty-results", Arguments: map[string]string{"query": "test"}}, ExecContext{})

	if result.IsError {
		t.Fatalf("expected IsError false, got true with content %q", result.Content)
	}
	if result.Content != "No results found." {
		t.Errorf("Content = %q, want %q", result.Content, "No results found.")
	}
}

func TestWebSearch_NullResults(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"results":null}`))
	}))
	defer ts.Close()

	t.Setenv("TAVILY_API_KEY", "test-key")
	t.Setenv("AXE_WEB_SEARCH_PROVIDER", "tavily")
	t.Setenv("AXE_TAVILY_BASE_URL", ts.URL)

	entry := webSearchEntry()
	result := entry.Execute(context.Background(), provider.ToolCall{ID: "ws-null-results", Arguments: map[string]string{"query": "test"}}, ExecContext{})

	if result.IsError {
		t.Fatalf("expected IsError false, got true with content %q", result.Content)
	}
	if result.Content != "No results found." {
		t.Errorf("Content = %q, want %q", result.Content, "No results found.")
	}
}

func TestWebSearch_HTTPError_401(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"detail":{"error":"Invalid API key"}}`))
	}))
	defer ts.Close()

	t.Setenv("TAVILY_API_KEY", "bad-key")
	t.Setenv("AXE_WEB_SEARCH_PROVIDER", "tavily")
	t.Setenv("AXE_TAVILY_BASE_URL", ts.URL)

	entry := webSearchEntry()
	result := entry.Execute(context.Background(), provider.ToolCall{ID: "ws-401", Arguments: map[string]string{"query": "test"}}, ExecContext{})

	if !result.IsError {
		t.Fatal("expected IsError true")
	}
	if !strings.Contains(result.Content, "Tavily API error (HTTP 401)") {
		t.Errorf("Content = %q, want contains %q", result.Content, "Tavily API error (HTTP 401)")
	}
	if !strings.Contains(result.Content, "Invalid API key") {
		t.Errorf("Content = %q, want contains %q", result.Content, "Invalid API key")
	}
}

func TestWebSearch_HTTPError_429(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"detail":{"error":"Rate limit exceeded"}}`))
	}))
	defer ts.Close()

	t.Setenv("TAVILY_API_KEY", "test-key")
	t.Setenv("AXE_WEB_SEARCH_PROVIDER", "tavily")
	t.Setenv("AXE_TAVILY_BASE_URL", ts.URL)

	entry := webSearchEntry()
	result := entry.Execute(context.Background(), provider.ToolCall{ID: "ws-429", Arguments: map[string]string{"query": "test"}}, ExecContext{})

	if !result.IsError {
		t.Fatal("expected IsError true")
	}
	if !strings.Contains(result.Content, "Tavily API error (HTTP 429)") {
		t.Errorf("Content = %q, want contains %q", result.Content, "Tavily API error (HTTP 429)")
	}
}

func TestWebSearch_HTTPError_500(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte("internal error"))
	}))
	defer ts.Close()

	t.Setenv("TAVILY_API_KEY", "test-key")
	t.Setenv("AXE_WEB_SEARCH_PROVIDER", "tavily")
	t.Setenv("AXE_TAVILY_BASE_URL", ts.URL)

	entry := webSearchEntry()
	result := entry.Execute(context.Background(), provider.ToolCall{ID: "ws-500", Arguments: map[string]string{"query": "test"}}, ExecContext{})

	if !result.IsError {
		t.Fatal("expected IsError true")
	}
	if !strings.Contains(result.Content, "Tavily API error (HTTP 500)") {
		t.Errorf("Content = %q, want contains %q", result.Content, "Tavily API error (HTTP 500)")
	}
	if !strings.Contains(result.Content, "internal error") {
		t.Errorf("Content = %q, want contains %q", result.Content, "internal error")
	}
}

func TestWebSearch_InvalidJSON(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("not json"))
	}))
	defer ts.Close()

	t.Setenv("TAVILY_API_KEY", "test-key")
	t.Setenv("AXE_WEB_SEARCH_PROVIDER", "tavily")
	t.Setenv("AXE_TAVILY_BASE_URL", ts.URL)

	entry := webSearchEntry()
	result := entry.Execute(context.Background(), provider.ToolCall{ID: "ws-invalid-json", Arguments: map[string]string{"query": "test"}}, ExecContext{})

	if !result.IsError {
		t.Fatal("expected IsError true")
	}
	if !strings.Contains(result.Content, "failed to parse Tavily response") {
		t.Errorf("Content = %q, want contains %q", result.Content, "failed to parse Tavily response")
	}
}

func TestWebSearch_ContextCancellation(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		timer := time.NewTimer(10 * time.Second)
		defer timer.Stop()

		select {
		case <-r.Context().Done():
			return
		case <-timer.C:
			_, _ = w.Write([]byte(`{"results":[]}`))
		}
	}))
	defer ts.Close()

	t.Setenv("TAVILY_API_KEY", "test-key")
	t.Setenv("AXE_WEB_SEARCH_PROVIDER", "tavily")
	t.Setenv("AXE_TAVILY_BASE_URL", ts.URL)

	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()

	entry := webSearchEntry()
	result := entry.Execute(ctx, provider.ToolCall{ID: "ws-timeout", Arguments: map[string]string{"query": "test"}}, ExecContext{})

	if !result.IsError {
		t.Fatal("expected IsError true")
	}
}

func TestWebSearch_ConnectionRefused(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("net.Listen error: %v", err)
	}
	addr := listener.Addr().String()
	if err := listener.Close(); err != nil {
		t.Fatalf("listener.Close error: %v", err)
	}

	t.Setenv("TAVILY_API_KEY", "test-key")
	t.Setenv("AXE_WEB_SEARCH_PROVIDER", "tavily")
	t.Setenv("AXE_TAVILY_BASE_URL", "http://"+addr)

	entry := webSearchEntry()
	result := entry.Execute(context.Background(), provider.ToolCall{ID: "ws-refused", Arguments: map[string]string{"query": "test"}}, ExecContext{})

	if !result.IsError {
		t.Fatal("expected IsError true")
	}
	if result.Content == "" {
		t.Fatal("expected non-empty error content")
	}
}

func TestWebSearch_BaseURLOverride(t *testing.T) {
	reqPath := ""
	reqMethod := ""
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		reqPath = r.URL.Path
		reqMethod = r.Method
		_, _ = w.Write([]byte(`{"results":[]}`))
	}))
	defer ts.Close()

	t.Setenv("TAVILY_API_KEY", "test-key")
	t.Setenv("AXE_WEB_SEARCH_PROVIDER", "tavily")
	t.Setenv("AXE_TAVILY_BASE_URL", ts.URL)

	entry := webSearchEntry()
	_ = entry.Execute(context.Background(), provider.ToolCall{ID: "ws-base-url", Arguments: map[string]string{"query": "test"}}, ExecContext{})

	if reqPath != "/search" {
		t.Errorf("request path = %q, want %q", reqPath, "/search")
	}
	if reqMethod != http.MethodPost {
		t.Errorf("request method = %q, want %q", reqMethod, http.MethodPost)
	}
}

func TestWebSearch_RequestBody(t *testing.T) {
	type captured struct {
		Query       string `json:"query"`
		MaxResults  int    `json:"max_results"`
		SearchDepth string `json:"search_depth"`
		APIKey      string `json:"api_key"`
	}

	var got captured
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		if err != nil {
			t.Fatalf("ReadAll error: %v", err)
		}
		if err := json.Unmarshal(body, &got); err != nil {
			t.Fatalf("Unmarshal error: %v", err)
		}
		_, _ = w.Write([]byte(`{"results":[]}`))
	}))
	defer ts.Close()

	t.Setenv("TAVILY_API_KEY", "test-key")
	t.Setenv("AXE_WEB_SEARCH_PROVIDER", "tavily")
	t.Setenv("AXE_TAVILY_BASE_URL", ts.URL)

	entry := webSearchEntry()
	_ = entry.Execute(context.Background(), provider.ToolCall{ID: "ws-body", Arguments: map[string]string{"query": "my search"}}, ExecContext{})

	if got.Query != "my search" {
		t.Errorf("query = %q, want %q", got.Query, "my search")
	}
	if got.MaxResults != 10 {
		t.Errorf("max_results = %d, want %d", got.MaxResults, 10)
	}
	if got.SearchDepth != "basic" {
		t.Errorf("search_depth = %q, want %q", got.SearchDepth, "basic")
	}
	if got.APIKey != "test-key" {
		t.Errorf("api_key = %q, want %q", got.APIKey, "test-key")
	}
}

func TestWebSearch_AuthorizationHeader(t *testing.T) {
	authHeader := ""
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		authHeader = r.Header.Get("Authorization")
		_, _ = w.Write([]byte(`{"results":[]}`))
	}))
	defer ts.Close()

	t.Setenv("TAVILY_API_KEY", "test-key-123")
	t.Setenv("AXE_WEB_SEARCH_PROVIDER", "tavily")
	t.Setenv("AXE_TAVILY_BASE_URL", ts.URL)

	entry := webSearchEntry()
	_ = entry.Execute(context.Background(), provider.ToolCall{ID: "ws-auth", Arguments: map[string]string{"query": "test"}}, ExecContext{})

	if authHeader != "Bearer test-key-123" {
		t.Errorf("Authorization = %q, want %q", authHeader, "Bearer test-key-123")
	}
}

func TestWebSearch_VerboseLog(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"results":[]}`))
	}))
	defer ts.Close()

	t.Setenv("TAVILY_API_KEY", "secret-test-key")
	t.Setenv("AXE_WEB_SEARCH_PROVIDER", "tavily")
	t.Setenv("AXE_TAVILY_BASE_URL", ts.URL)

	var stderr bytes.Buffer
	entry := webSearchEntry()
	_ = entry.Execute(
		context.Background(),
		provider.ToolCall{ID: "ws-verbose", Arguments: map[string]string{"query": "my verbose test"}},
		ExecContext{Verbose: true, Stderr: &stderr},
	)

	logOutput := stderr.String()
	if !strings.Contains(logOutput, "my verbose test") {
		t.Errorf("verbose log missing query: %q", logOutput)
	}
	if strings.Contains(logOutput, "secret-test-key") {
		t.Errorf("verbose log leaked API key: %q", logOutput)
	}
}

func TestWebSearch_VerboseLogQueryTruncation(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"results":[]}`))
	}))
	defer ts.Close()

	t.Setenv("TAVILY_API_KEY", "test-key")
	t.Setenv("AXE_WEB_SEARCH_PROVIDER", "tavily")
	t.Setenv("AXE_TAVILY_BASE_URL", ts.URL)

	longQuery := strings.Repeat("q", 120)
	var stderr bytes.Buffer
	entry := webSearchEntry()
	_ = entry.Execute(
		context.Background(),
		provider.ToolCall{ID: "ws-verbose-trunc", Arguments: map[string]string{"query": longQuery}},
		ExecContext{Verbose: true, Stderr: &stderr},
	)

	logOutput := stderr.String()
	if strings.Contains(logOutput, longQuery) {
		t.Errorf("expected full query to be truncated in verbose log: %q", logOutput)
	}
	if !strings.Contains(logOutput, strings.Repeat("q", 80)) {
		t.Errorf("expected verbose log to contain 80-char query prefix: %q", logOutput)
	}
}

func TestWebSearch_LargeResponseTruncation(t *testing.T) {
	largeBody := strings.Repeat("A", 102401)
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(largeBody))
	}))
	defer ts.Close()

	t.Setenv("TAVILY_API_KEY", "test-key")
	t.Setenv("AXE_WEB_SEARCH_PROVIDER", "tavily")
	t.Setenv("AXE_TAVILY_BASE_URL", ts.URL)

	entry := webSearchEntry()
	result := entry.Execute(context.Background(), provider.ToolCall{ID: "ws-large", Arguments: map[string]string{"query": "test"}}, ExecContext{})

	if !result.IsError {
		t.Fatal("expected IsError true")
	}
	if !strings.Contains(result.Content, "Tavily response too large to process") {
		t.Errorf("Content = %q, want contains %q", result.Content, "Tavily response too large to process")
	}
}

func TestWebSearch_ErrorBodyTruncation(t *testing.T) {
	largeErrBody := strings.Repeat("E", 1000)
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(largeErrBody))
	}))
	defer ts.Close()

	t.Setenv("TAVILY_API_KEY", "test-key")
	t.Setenv("AXE_WEB_SEARCH_PROVIDER", "tavily")
	t.Setenv("AXE_TAVILY_BASE_URL", ts.URL)

	entry := webSearchEntry()
	result := entry.Execute(context.Background(), provider.ToolCall{ID: "ws-err-trunc", Arguments: map[string]string{"query": "test"}}, ExecContext{})

	if !result.IsError {
		t.Fatal("expected IsError true")
	}
	prefix := "Tavily API error (HTTP 400): "
	if !strings.HasPrefix(result.Content, prefix) {
		t.Fatalf("Content = %q, want prefix %q", result.Content, prefix)
	}
	if len(result.Content)-len(prefix) > 500 {
		t.Errorf("error body length = %d, want <= 500", len(result.Content)-len(prefix))
	}
}

func TestWebSearch_Definition(t *testing.T) {
	t.Setenv("AXE_WEB_SEARCH_PROVIDER", "tavily")
	entry := webSearchEntry()
	def := entry.Definition()

	if def.Name != "web_search" {
		t.Errorf("Name = %q, want %q", def.Name, "web_search")
	}
	param, ok := def.Parameters["query"]
	if !ok {
		t.Fatal("missing query parameter")
	}
	if param.Type != "string" {
		t.Errorf("query type = %q, want %q", param.Type, "string")
	}
	if !param.Required {
		t.Error("query required = false, want true")
	}
}

func TestWebSearch_AllowedHosts(t *testing.T) {
	requests := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++
		_, _ = w.Write([]byte(`{"results":[{"title":"Result","url":"https://example.com","content":"Snippet"}]}`))
	}))
	defer server.Close()
	seen := redirectWebSearchDefaultTransport(t, server.URL)

	parsed, err := url.Parse(server.URL)
	if err != nil {
		t.Fatalf("url.Parse(%q): %v", server.URL, err)
	}
	overrideHost := parsed.Hostname()

	tests := []struct {
		name           string
		baseURLEnv     string
		allowedHosts   []string
		wantErrs       []string
		wantRequestURL string
	}{
		{
			name:         "default host not in allowlist",
			baseURLEnv:   "",
			allowedHosts: []string{"example.com"},
			wantErrs:     []string{"api.tavily.com is not in allowed_hosts."},
		},
		{
			name:           "default host in allowlist",
			baseURLEnv:     "",
			allowedHosts:   []string{"api.tavily.com"},
			wantRequestURL: "https://api.tavily.com",
		},
		{
			name:           "default host in allowlist case-insensitive",
			baseURLEnv:     "",
			allowedHosts:   []string{"API.TAVILY.COM"},
			wantRequestURL: "https://api.tavily.com",
		},
		{
			name:         "env override host not in allowlist",
			baseURLEnv:   server.URL,
			allowedHosts: []string{"api.tavily.com"},
			wantErrs:     []string{overrideHost + " is not in allowed_hosts."},
		},
		{
			name:         "env override host in allowlist without private-IP block",
			baseURLEnv:   server.URL,
			allowedHosts: []string{overrideHost},
		},
		{
			name:         "empty allowlist permits env override host",
			baseURLEnv:   server.URL,
			allowedHosts: nil,
		},
		{
			name:         "IPv6 bracketed base URL in allowlist",
			baseURLEnv:   fmt.Sprintf("http://[::1]:%s", parsed.Port()),
			allowedHosts: []string{"::1"},
		},
		{
			name:         "malformed base URL without scheme",
			baseURLEnv:   "api.example.com",
			allowedHosts: []string{"api.example.com"},
			wantErrs:     []string{"AXE_TAVILY_BASE_URL", "must be an absolute URL with a host"},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			requests = 0
			*seen = nil
			t.Setenv("TAVILY_API_KEY", "test-key")
			t.Setenv("AXE_TAVILY_BASE_URL", tc.baseURLEnv)

			entry := webSearchEntry()
			result := entry.Execute(
				context.Background(),
				provider.ToolCall{ID: "ws-allowed-hosts", Arguments: map[string]string{"query": "test"}},
				ExecContext{AllowedHosts: tc.allowedHosts},
			)

			if len(tc.wantErrs) > 0 {
				if !result.IsError {
					t.Fatalf("expected IsError true, got content %q", result.Content)
				}
				for _, wantErr := range tc.wantErrs {
					if !strings.Contains(result.Content, wantErr) {
						t.Errorf("Content = %q, want contains %q", result.Content, wantErr)
					}
				}
				if requests != 0 {
					t.Errorf("made %d requests; want 0", requests)
				}
				return
			}

			if result.IsError {
				t.Fatalf("expected IsError false, got true with content %q", result.Content)
			}
			if requests != 1 {
				t.Errorf("made %d requests; want 1", requests)
			}
			if tc.wantRequestURL != "" {
				if len(*seen) != 1 {
					t.Fatalf("recorded %d requests; want 1: %+v", len(*seen), *seen)
				}
				got := (*seen)[0].scheme + "://" + (*seen)[0].host
				if got != tc.wantRequestURL {
					t.Errorf("request target = %q, want %q", got, tc.wantRequestURL)
				}
			}
			if !strings.Contains(result.Content, "Title: Result") {
				t.Errorf("Content = %q, want contains %q", result.Content, "Title: Result")
			}
		})
	}
}

func newRedirectingWebSearchServer(t *testing.T, location string) *httptest.Server {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/search" {
			http.Redirect(w, r, location, http.StatusFound)
			return
		}
		_, _ = w.Write([]byte(`{"results":[{"title":"Redirected","url":"https://example.com","content":"Snippet"}]}`))
	}))
	t.Cleanup(server.Close)
	return server
}

func TestWebSearch_RedirectAllowedHost(t *testing.T) {
	server := newRedirectingWebSearchServer(t, "https://redirect.example.com/result")
	seen := redirectWebSearchDefaultTransport(t, server.URL)
	stubPublicWebSearchLookup(t)

	t.Setenv("TAVILY_API_KEY", "test-key")
	t.Setenv("AXE_TAVILY_BASE_URL", "https://base.example.com")

	entry := webSearchEntry()
	result := entry.Execute(
		context.Background(),
		provider.ToolCall{ID: "ws-redirect-allowed", Arguments: map[string]string{"query": "test"}},
		ExecContext{AllowedHosts: []string{"base.example.com", "redirect.example.com"}},
	)

	if result.IsError {
		t.Fatalf("expected IsError false, got true with content %q", result.Content)
	}
	if !strings.Contains(result.Content, "Title: Redirected") {
		t.Errorf("Content = %q, want contains %q", result.Content, "Title: Redirected")
	}
	if len(*seen) != 2 {
		t.Fatalf("recorded %d requests; want 2: %+v", len(*seen), *seen)
	}
	if got := (*seen)[0].scheme + "://" + (*seen)[0].host; got != "https://base.example.com" {
		t.Errorf("first request target = %q, want %q", got, "https://base.example.com")
	}
	if got := (*seen)[1].scheme + "://" + (*seen)[1].host; got != "https://redirect.example.com" {
		t.Errorf("redirect request target = %q, want %q", got, "https://redirect.example.com")
	}
}

func TestWebSearch_RedirectDisallowedHost(t *testing.T) {
	server := newRedirectingWebSearchServer(t, "https://evil.example.com/result")
	seen := redirectWebSearchDefaultTransport(t, server.URL)

	t.Setenv("TAVILY_API_KEY", "test-key")
	t.Setenv("AXE_TAVILY_BASE_URL", "https://base.example.com")

	entry := webSearchEntry()
	result := entry.Execute(
		context.Background(),
		provider.ToolCall{ID: "ws-redirect-disallowed", Arguments: map[string]string{"query": "test"}},
		ExecContext{AllowedHosts: []string{"base.example.com"}},
	)

	if !result.IsError {
		t.Fatalf("expected IsError true, got content %q", result.Content)
	}
	if !strings.Contains(result.Content, "redirect host evil.example.com is not in allowed_hosts") {
		t.Errorf("Content = %q, want contains %q", result.Content, "redirect host evil.example.com is not in allowed_hosts")
	}
	if len(*seen) != 1 {
		t.Errorf("recorded %d requests; want 1: %+v", len(*seen), *seen)
	}
}

func TestWebSearch_RedirectEmptyAllowlist(t *testing.T) {
	server := newRedirectingWebSearchServer(t, "https://redirect.example.com/result")
	seen := redirectWebSearchDefaultTransport(t, server.URL)
	stubPublicWebSearchLookup(t)

	t.Setenv("TAVILY_API_KEY", "test-key")
	t.Setenv("AXE_TAVILY_BASE_URL", "https://base.example.com")

	entry := webSearchEntry()
	result := entry.Execute(
		context.Background(),
		provider.ToolCall{ID: "ws-redirect-empty", Arguments: map[string]string{"query": "test"}},
		ExecContext{},
	)

	if result.IsError {
		t.Fatalf("expected IsError false, got true with content %q", result.Content)
	}
	if !strings.Contains(result.Content, "Title: Redirected") {
		t.Errorf("Content = %q, want contains %q", result.Content, "Title: Redirected")
	}
	if len(*seen) != 2 {
		t.Fatalf("recorded %d requests; want 2: %+v", len(*seen), *seen)
	}
}

func TestWebSearch_BaseURLDefault(t *testing.T) {
	t.Setenv("TAVILY_API_KEY", "test-key")
	t.Setenv("AXE_WEB_SEARCH_PROVIDER", "tavily")
	t.Setenv("AXE_TAVILY_BASE_URL", "")

	entry := webSearchEntry()
	result := entry.Execute(context.Background(), provider.ToolCall{ID: "ws-default-url", Arguments: map[string]string{"query": "test"}}, ExecContext{})

	if !result.IsError {
		t.Fatal("expected IsError true because default URL is unreachable in test")
	}
	if result.Content == "" {
		t.Fatal("expected non-empty error content")
	}
}

func TestWebSearch_Non2xxBodyFormatting(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadGateway)
		_, _ = w.Write([]byte("upstream error"))
	}))
	defer ts.Close()

	t.Setenv("TAVILY_API_KEY", "test-key")
	t.Setenv("AXE_WEB_SEARCH_PROVIDER", "tavily")
	t.Setenv("AXE_TAVILY_BASE_URL", ts.URL)

	entry := webSearchEntry()
	result := entry.Execute(context.Background(), provider.ToolCall{ID: "ws-502", Arguments: map[string]string{"query": "test"}}, ExecContext{})

	if !result.IsError {
		t.Fatal("expected IsError true")
	}
	want := fmt.Sprintf("Tavily API error (HTTP %d): %s", http.StatusBadGateway, "upstream error")
	if result.Content != want {
		t.Errorf("Content = %q, want %q", result.Content, want)
	}
}

func TestWebSearch_RedirectReservedIPBlockedEmptyAllowlist(t *testing.T) {
	server := newRedirectingWebSearchServer(t, "https://127.0.0.1/result")
	seen := redirectWebSearchDefaultTransport(t, server.URL)

	t.Setenv("TAVILY_API_KEY", "test-key")
	t.Setenv("AXE_TAVILY_BASE_URL", "https://base.example.com")

	entry := webSearchEntry()
	result := entry.Execute(
		context.Background(),
		provider.ToolCall{ID: "ws-redirect-reserved", Arguments: map[string]string{"query": "test"}},
		ExecContext{},
	)

	if !result.IsError {
		t.Fatalf("expected IsError true for redirect to reserved IP, got content %q", result.Content)
	}
	if !strings.Contains(result.Content, "127.0.0.1") || !strings.Contains(result.Content, "private") && !strings.Contains(result.Content, "reserved") {
		t.Errorf("Content = %q, want private/reserved IP rejection naming 127.0.0.1", result.Content)
	}
	if len(*seen) != 1 {
		t.Errorf("recorded %d requests; want 1 (redirect must be blocked): %+v", len(*seen), *seen)
	}
}

func TestWebSearch_RedirectLocalhostBlockedEmptyAllowlist(t *testing.T) {
	server := newRedirectingWebSearchServer(t, "https://localhost/result")
	seen := redirectWebSearchDefaultTransport(t, server.URL)

	t.Setenv("TAVILY_API_KEY", "test-key")
	t.Setenv("AXE_TAVILY_BASE_URL", "https://base.example.com")

	entry := webSearchEntry()
	result := entry.Execute(
		context.Background(),
		provider.ToolCall{ID: "ws-redirect-localhost", Arguments: map[string]string{"query": "test"}},
		ExecContext{},
	)

	if !result.IsError {
		t.Fatalf("expected IsError true for redirect to localhost, got content %q", result.Content)
	}
	if !strings.Contains(result.Content, "localhost") || !strings.Contains(result.Content, "private/reserved host") {
		t.Errorf("Content = %q, want private/reserved host rejection naming localhost", result.Content)
	}
	if len(*seen) != 1 {
		t.Errorf("recorded %d requests; want 1 (redirect must be blocked): %+v", len(*seen), *seen)
	}
}

func TestWebSearch_RedirectHostnameResolvingPrivateBlockedEmptyAllowlist(t *testing.T) {
	server := newRedirectingWebSearchServer(t, "https://internal.example.test/result")
	seen := redirectWebSearchDefaultTransport(t, server.URL)

	oldLookup := webSearchLookupIPAddr
	webSearchLookupIPAddr = func(_ context.Context, host string) ([]net.IPAddr, error) {
		if host != "internal.example.test" {
			return nil, fmt.Errorf("unexpected lookup host %q", host)
		}
		return []net.IPAddr{{IP: net.ParseIP("10.0.0.5")}}, nil
	}
	t.Cleanup(func() { webSearchLookupIPAddr = oldLookup })

	t.Setenv("TAVILY_API_KEY", "test-key")
	t.Setenv("AXE_TAVILY_BASE_URL", "https://base.example.com")

	entry := webSearchEntry()
	result := entry.Execute(
		context.Background(),
		provider.ToolCall{ID: "ws-redirect-private-dns", Arguments: map[string]string{"query": "test"}},
		ExecContext{},
	)

	if !result.IsError {
		t.Fatalf("expected IsError true for redirect to private-resolving hostname, got content %q", result.Content)
	}
	if !strings.Contains(result.Content, "internal.example.test") || !strings.Contains(result.Content, "resolves to private/reserved address 10.0.0.5") {
		t.Errorf("Content = %q, want private-resolving hostname rejection", result.Content)
	}
	if len(*seen) != 1 {
		t.Errorf("recorded %d requests; want 1 (redirect must be blocked): %+v", len(*seen), *seen)
	}
}

// TestWebSearch_RedirectDNSLookupFailureBlocked pins that a DNS resolution
// failure on a redirect destination fails closed instead of falling through to
// an unchecked connection.
func TestWebSearch_RedirectDNSLookupFailureBlocked(t *testing.T) {
	server := newRedirectingWebSearchServer(t, "https://unresolvable.example.test/result")
	seen := redirectWebSearchDefaultTransport(t, server.URL)

	oldLookup := webSearchLookupIPAddr
	webSearchLookupIPAddr = func(_ context.Context, host string) ([]net.IPAddr, error) {
		return nil, fmt.Errorf("offline DNS for %s", host)
	}
	t.Cleanup(func() { webSearchLookupIPAddr = oldLookup })

	t.Setenv("TAVILY_API_KEY", "test-key")
	t.Setenv("AXE_TAVILY_BASE_URL", "https://base.example.com")

	entry := webSearchEntry()
	result := entry.Execute(
		context.Background(),
		provider.ToolCall{ID: "ws-redirect-dns-fail-closed", Arguments: map[string]string{"query": "test"}},
		ExecContext{},
	)

	if !result.IsError {
		t.Fatalf("expected DNS lookup failure on redirect to fail closed, got content %q", result.Content)
	}
	if !strings.Contains(result.Content, "could not be resolved") {
		t.Errorf("Content = %q, want unresolvable redirect rejection", result.Content)
	}
	if len(*seen) != 1 {
		t.Fatalf("recorded %d requests; want 1 (redirect must not be followed): %+v", len(*seen), *seen)
	}
}

func TestWebSearch_RedirectPublicIPAllowedEmptyAllowlist(t *testing.T) {
	server := newRedirectingWebSearchServer(t, "https://93.184.216.34/result")
	seen := redirectWebSearchDefaultTransport(t, server.URL)

	t.Setenv("TAVILY_API_KEY", "test-key")
	t.Setenv("AXE_TAVILY_BASE_URL", "https://base.example.com")

	entry := webSearchEntry()
	result := entry.Execute(
		context.Background(),
		provider.ToolCall{ID: "ws-redirect-public", Arguments: map[string]string{"query": "test"}},
		ExecContext{},
	)

	if result.IsError {
		t.Fatalf("expected IsError false for public redirect with empty allowlist, got %q", result.Content)
	}
	if len(*seen) != 2 {
		t.Fatalf("recorded %d requests; want 2: %+v", len(*seen), *seen)
	}
}

// TestWebSearchGuardedDialContext_PinsValidatedAddress pins that the guarded
// dialer connects to the address that passed the public-IP check instead of
// letting the transport resolve the hostname a second time.
func TestWebSearchGuardedDialContext_PinsValidatedAddress(t *testing.T) {
	oldLookup := webSearchLookupIPAddr
	webSearchLookupIPAddr = func(_ context.Context, host string) ([]net.IPAddr, error) {
		if host != "redirect.example.test" {
			return nil, fmt.Errorf("unexpected lookup host %q", host)
		}
		return []net.IPAddr{{IP: net.ParseIP("93.184.216.34")}}, nil
	}
	t.Cleanup(func() { webSearchLookupIPAddr = oldLookup })

	oldDial := webSearchDialContext
	var dialed []string
	webSearchDialContext = func(_ context.Context, _, addr string) (net.Conn, error) {
		dialed = append(dialed, addr)
		return nil, nil
	}
	t.Cleanup(func() { webSearchDialContext = oldDial })

	dial := webSearchGuardedDialContext("base.example.com")
	if _, err := dial(context.Background(), "tcp", "redirect.example.test:443"); err != nil {
		t.Fatalf("guarded dial error = %v, want pinned dial", err)
	}
	if len(dialed) != 1 || dialed[0] != "93.184.216.34:443" {
		t.Errorf("dialed addresses = %v, want [93.184.216.34:443]", dialed)
	}
}

// TestWebSearchGuardedDialContext_ExemptBaseHostSkipsLookup pins that only the
// operator-configured base URL host bypasses the private-IP check.
func TestWebSearchGuardedDialContext_ExemptBaseHostSkipsLookup(t *testing.T) {
	oldLookup := webSearchLookupIPAddr
	webSearchLookupIPAddr = func(_ context.Context, host string) ([]net.IPAddr, error) {
		return nil, fmt.Errorf("lookup must not run for exempt base host %s", host)
	}
	t.Cleanup(func() { webSearchLookupIPAddr = oldLookup })

	oldDial := webSearchDialContext
	var dialed []string
	webSearchDialContext = func(_ context.Context, _, addr string) (net.Conn, error) {
		dialed = append(dialed, addr)
		return nil, nil
	}
	t.Cleanup(func() { webSearchDialContext = oldDial })

	dial := webSearchGuardedDialContext("base.example.com")
	if _, err := dial(context.Background(), "tcp", "base.example.com:443"); err != nil {
		t.Fatalf("guarded dial of exempt base host error = %v", err)
	}
	if len(dialed) != 1 || dialed[0] != "base.example.com:443" {
		t.Errorf("dialed addresses = %v, want [base.example.com:443]", dialed)
	}
}

// TestWebSearchGuardedDialContext_PrivateLiteralBlocked pins that a redirect
// to a literal private IP is refused before any connection is made.
func TestWebSearchGuardedDialContext_PrivateLiteralBlocked(t *testing.T) {
	oldDial := webSearchDialContext
	dialCalls := 0
	webSearchDialContext = func(_ context.Context, _, _ string) (net.Conn, error) {
		dialCalls++
		return nil, nil
	}
	t.Cleanup(func() { webSearchDialContext = oldDial })

	dial := webSearchGuardedDialContext("base.example.com")
	if _, err := dial(context.Background(), "tcp", "10.0.0.5:443"); err == nil {
		t.Fatal("guarded dial of private literal succeeded, want rejection")
	}
	if dialCalls != 0 {
		t.Errorf("dialer called %d times for blocked private literal, want 0", dialCalls)
	}
}

// TestWebSearchGuardedDialContext_LookupFailureFailsClosed pins that a
// resolution failure at dial time refuses the connection.
func TestWebSearchGuardedDialContext_LookupFailureFailsClosed(t *testing.T) {
	oldLookup := webSearchLookupIPAddr
	webSearchLookupIPAddr = func(_ context.Context, host string) ([]net.IPAddr, error) {
		return nil, fmt.Errorf("offline DNS for %s", host)
	}
	t.Cleanup(func() { webSearchLookupIPAddr = oldLookup })

	oldDial := webSearchDialContext
	dialCalls := 0
	webSearchDialContext = func(_ context.Context, _, _ string) (net.Conn, error) {
		dialCalls++
		return nil, nil
	}
	t.Cleanup(func() { webSearchDialContext = oldDial })

	dial := webSearchGuardedDialContext("base.example.com")
	if _, err := dial(context.Background(), "tcp", "unresolvable.example.test:443"); err == nil {
		t.Fatal("guarded dial with failing lookup succeeded, want fail-closed rejection")
	}
	if dialCalls != 0 {
		t.Errorf("dialer called %d times after failed lookup, want 0", dialCalls)
	}
}

// TestWebSearch_RedirectDNSRebindingBlocked exercises the full client path
// against the real default transport: the redirect preflight resolves a public
// address, then the dial-time resolution returns a private address. The
// guarded transport must block the connection rather than re-resolve and dial
// the private address.
func TestWebSearch_RedirectDNSRebindingBlocked(t *testing.T) {
	server := newRedirectingWebSearchServer(t, "https://rebind.example.test/result")

	oldLookup := webSearchLookupIPAddr
	lookupCalls := 0
	webSearchLookupIPAddr = func(_ context.Context, host string) ([]net.IPAddr, error) {
		if host != "rebind.example.test" {
			return nil, fmt.Errorf("unexpected lookup host %q", host)
		}
		lookupCalls++
		if lookupCalls == 1 {
			// Preflight answer: public, so CheckRedirect accepts the hop.
			return []net.IPAddr{{IP: net.ParseIP("93.184.216.34")}}, nil
		}
		// Rebinding answer at dial time.
		return []net.IPAddr{{IP: net.ParseIP("10.0.0.5")}}, nil
	}
	t.Cleanup(func() { webSearchLookupIPAddr = oldLookup })

	oldDial := webSearchDialContext
	var dialed []string
	webSearchDialContext = func(ctx context.Context, network, addr string) (net.Conn, error) {
		dialed = append(dialed, addr)
		return (&net.Dialer{}).DialContext(ctx, network, addr)
	}
	t.Cleanup(func() { webSearchDialContext = oldDial })

	t.Setenv("TAVILY_API_KEY", "test-key")
	t.Setenv("AXE_TAVILY_BASE_URL", server.URL)

	entry := webSearchEntry()
	result := entry.Execute(
		context.Background(),
		provider.ToolCall{ID: "ws-redirect-rebind", Arguments: map[string]string{"query": "test"}},
		ExecContext{},
	)

	if !result.IsError {
		t.Fatalf("expected rebinding redirect to be blocked, got content %q", result.Content)
	}
	if !strings.Contains(result.Content, "rebind.example.test") || !strings.Contains(result.Content, "private") {
		t.Errorf("Content = %q, want rebinding host private-address rejection", result.Content)
	}
	for _, addr := range dialed {
		if strings.Contains(addr, "10.0.0.5") || strings.Contains(addr, "rebind.example.test") {
			t.Errorf("dialed rebinding destination %q, want no connection to it (all dials: %v)", addr, dialed)
		}
	}
	if lookupCalls < 2 {
		t.Errorf("lookup calls = %d, want preflight + dial-time lookups", lookupCalls)
	}
}

// TestWebSearchTransport_InstallsGuardedDialAndNoProxy pins the structural
// guarantees of the guarded transport: the dialer is replaced and the
// environment proxy is dropped so a proxy address cannot bypass the
// redirect host checks.
func TestWebSearchTransport_InstallsGuardedDialAndNoProxy(t *testing.T) {
	rt := webSearchTransport("base.example.com")
	transport, ok := rt.(*http.Transport)
	if !ok {
		t.Fatalf("webSearchTransport returned %T, want *http.Transport", rt)
	}
	if transport.Proxy != nil {
		t.Error("guarded transport Proxy != nil, want nil (env proxy must not bypass host checks)")
	}
	if transport.DialContext == nil {
		t.Error("guarded transport DialContext == nil, want the guarded dialer installed")
	}
}

// TestWebSearchGuardedDialContext_ExemptCoversPrivateBaseHost pins that the
// base-host exemption is the only bypass: a private literal that equals the
// configured base host dials through, while the same literal as a redirect
// destination (non-exempt host) is refused.
func TestWebSearchGuardedDialContext_ExemptCoversPrivateBaseHost(t *testing.T) {
	oldDial := webSearchDialContext
	var dialed []string
	webSearchDialContext = func(_ context.Context, _, addr string) (net.Conn, error) {
		dialed = append(dialed, addr)
		return nil, nil
	}
	t.Cleanup(func() { webSearchDialContext = oldDial })

	exemptDial := webSearchGuardedDialContext("127.0.0.1")
	if _, err := exemptDial(context.Background(), "tcp", "127.0.0.1:8443"); err != nil {
		t.Fatalf("guarded dial of exempt private base host error = %v, want exemption", err)
	}
	if len(dialed) != 1 || dialed[0] != "127.0.0.1:8443" {
		t.Fatalf("dialed addresses = %v, want [127.0.0.1:8443]", dialed)
	}

	redirectDial := webSearchGuardedDialContext("base.example.com")
	if _, err := redirectDial(context.Background(), "tcp", "127.0.0.1:8443"); err == nil {
		t.Fatal("guarded dial of private literal as redirect destination succeeded, want rejection")
	}
	if len(dialed) != 1 {
		t.Errorf("dialed addresses = %v, want no additional dial for the rejected redirect", dialed)
	}
}
