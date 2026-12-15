package tool

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/jrswab/axe/internal/provider"
	"github.com/jrswab/axe/internal/toolname"
)

type contextFixtureTransport struct {
	base http.RoundTripper
	url  string
}

func (f contextFixtureTransport) RoundTrip(request *http.Request) (*http.Response, error) {
	copy := request.Clone(request.Context())
	copy.URL.Scheme = "http"
	copy.URL.Host = strings.TrimPrefix(f.url, "http://")
	return f.base.RoundTrip(copy)
}

func contextFixture(t *testing.T, handler http.HandlerFunc) {
	t.Helper()
	server := httptest.NewServer(handler)
	old := http.DefaultTransport
	http.DefaultTransport = contextFixtureTransport{base: old, url: server.URL}
	t.Cleanup(func() { http.DefaultTransport = old; server.Close() })
	t.Setenv("CONTEXT_DEV_API_KEY", "synthetic-context-key")
}

func contextDispatch(t *testing.T, ctx context.Context, query string, ec ExecContext) provider.ToolResult {
	t.Helper()
	registry := NewRegistry()
	RegisterAll(registry)
	registry.Keep([]string{toolname.ContextSearch})
	definitions, err := registry.Resolve([]string{toolname.ContextSearch})
	if err != nil || len(definitions) != 1 || !definitions[0].Parameters["query"].Required {
		t.Fatalf("native tool definition failed: %v", err)
	}
	result, err := registry.Dispatch(ctx, provider.ToolCall{ID: "context-call", Name: toolname.ContextSearch, Arguments: map[string]string{"query": query}}, ec)
	if err != nil || result.CallID != "context-call" {
		t.Fatalf("native dispatch failed: %v", err)
	}
	return result
}

func TestContextSearchNativeRequestAndHighlights(t *testing.T) {
	requests := 0
	contextFixture(t, func(w http.ResponseWriter, r *http.Request) {
		requests++
		if r.Method != http.MethodPost || r.URL.Path != "/v1/web/search" || r.Header.Get("Authorization") != "Bearer synthetic-context-key" {
			t.Errorf("unexpected request contract")
		}
		var body struct {
			Query      string `json:"query"`
			NumResults int    `json:"numResults"`
			Highlights struct {
				Enabled bool `json:"enabled"`
			} `json:"highlightsOptions"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.Query != "Python docs" || body.NumResults != 10 || !body.Highlights.Enabled {
			t.Errorf("request body does not enable Highlights")
		}
		_, _ = io.WriteString(w, `{"results":[{"title":"Python","url":"https://docs.python.org/","description":"Search description","highlights":{"code":"SUCCESS","highlights":["Relevant passage","Second passage"]}}]}`)
	})
	got := contextDispatch(t, context.Background(), "Python docs", ExecContext{})
	if got.IsError || got.Content != "Title: Python\nURL: https://docs.python.org/\nSnippet: Relevant passage\nSecond passage" || requests != 1 {
		t.Fatalf("unexpected result: %+v; requests=%d", got, requests)
	}
}

func TestContextSearchPreflightNoNetwork(t *testing.T) {
	requests := 0
	contextFixture(t, func(w http.ResponseWriter, r *http.Request) { requests++; _, _ = io.WriteString(w, `{"results":[]}`) })
	for _, query := range []string{"", " ", strings.Repeat("é", 501)} {
		if !contextDispatch(t, context.Background(), query, ExecContext{}).IsError {
			t.Fatal("invalid query accepted")
		}
	}
	for _, key := range []string{"", " ", "<your-context-api-key>", "YOUR_CONTEXT_API_KEY", "bad\nkey", "é"} {
		t.Setenv("CONTEXT_DEV_API_KEY", key)
		if !contextDispatch(t, context.Background(), "query", ExecContext{}).IsError {
			t.Fatal("invalid key accepted")
		}
	}
	t.Setenv("CONTEXT_DEV_API_KEY", "synthetic-context-key")
	if !contextDispatch(t, context.Background(), "query", ExecContext{AllowedHosts: []string{"docs.python.org"}}).IsError {
		t.Fatal("disallowed API host accepted")
	}
	if requests != 0 {
		t.Fatalf("preflight made %d requests", requests)
	}
}

func TestContextSearchEmptyAndUnavailableHighlights(t *testing.T) {
	response := `{"results":[]}`
	contextFixture(t, func(w http.ResponseWriter, r *http.Request) { _, _ = io.WriteString(w, response) })
	if got := contextDispatch(t, context.Background(), "query", ExecContext{}); got.IsError || got.Content != "No results found." {
		t.Fatalf("empty result: %+v", got)
	}
	for _, highlights := range []string{"null", `{"code":"FAILED"}`, `{"code":"SUCCESS","highlights":[]}`, `{"code":"SUCCESS","highlights":[" "]}`} {
		response = `{"results":[{"title":"Title","url":"https://example.com/","description":"Fallback","highlights":` + highlights + `}]}`
		got := contextDispatch(t, context.Background(), "query", ExecContext{AllowedHosts: []string{"API.CONTEXT.DEV"}})
		if got.IsError || !strings.Contains(got.Content, "Snippet: Search description: Fallback") {
			t.Fatalf("fallback not labelled: %+v", got)
		}
	}
}

func TestContextSearchMalformedAndPartialFail(t *testing.T) {
	response := ""
	contextFixture(t, func(w http.ResponseWriter, r *http.Request) { _, _ = io.WriteString(w, response) })
	for _, body := range []string{"null", "[]", "{}", `{"results":null}`, `{"results":[] ,"partial":true}`, `{"results":[],"partial":null}`, `{"results":[]} trailing`, `{"results":[null]}`, `{"results":[{"title":1,"url":"https://example.com/"}]}`, `{"results":[{"title":"Title","url":"https://example.com/","description":1}]}`, `{"results":[{"title":"Title","url":"https://example.com/","highlights":{}}]}`, `{"results":[{"title":"Title","url":"https://example.com/","highlights":{"code":"SUCCESS"}}]}`, `{"results":[{"title":"Title","url":"https://example.com/","highlights":{"code":"SUCCESS","highlights":[1]}}]}`} {
		response = body
		if got := contextDispatch(t, context.Background(), "query", ExecContext{}); !got.IsError {
			t.Fatalf("accepted malformed response: %s", body)
		}
	}
}

func TestContextSearchCitationURLsAndResultCap(t *testing.T) {
	response := ""
	contextFixture(t, func(w http.ResponseWriter, r *http.Request) { _, _ = io.WriteString(w, response) })
	for _, url := range []string{"", "file:///tmp/file", "https://u:p@example.com/", "https://example.com/a b", "https://example.com/\\x", "https://example.com/\u007f", "https://example.com:0/", "https://example.com:65536/", "https://exa%20mple.com"} {
		row, _ := json.Marshal(map[string]any{"results": []any{map[string]any{"title": "Title", "url": url}}})
		response = string(row)
		if got := contextDispatch(t, context.Background(), "query", ExecContext{}); !got.IsError {
			t.Fatalf("accepted unsafe citation %q", url)
		}
	}
	rows := make([]map[string]string, 11)
	for i := range rows {
		rows[i] = map[string]string{"title": "Title", "url": "https://example.com:8443/path", "description": "Description"}
	}
	encoded, _ := json.Marshal(map[string]any{"results": rows})
	response = string(encoded)
	got := contextDispatch(t, context.Background(), strings.Repeat("é", 500), ExecContext{})
	if got.IsError || strings.Count(got.Content, "Title: Title") != 10 {
		t.Fatalf("result cap/Unicode boundary: %+v", got)
	}
}

func TestContextSearchFailuresAndRedirectsAreSafe(t *testing.T) {
	status := 401
	requests := 0
	key := `synthetic-"\-context-key`
	contextFixture(t, func(w http.ResponseWriter, r *http.Request) {
		requests++
		w.Header().Set("Location", "https://redirect.example/")
		w.WriteHeader(status)
		_ = json.NewEncoder(w).Encode(map[string]string{"error": key})
	})
	t.Setenv("CONTEXT_DEV_API_KEY", key)
	for _, code := range []int{301, 400, 401, 402, 403, 429, 500} {
		status = code
		var stderr bytes.Buffer
		before := requests
		got := contextDispatch(t, context.Background(), "query", ExecContext{Verbose: true, Stderr: &stderr})
		escaped, _ := json.Marshal(key)
		if !got.IsError || requests != before+1 || strings.Contains(got.Content+stderr.String(), key) || strings.Contains(got.Content+stderr.String(), string(escaped[1:len(escaped)-1])) {
			t.Fatalf("unsafe failure or redirect followed: %+v", got)
		}
	}
}

func TestContextSearchBodyBoundAndCancellation(t *testing.T) {
	stall := false
	contextFixture(t, func(w http.ResponseWriter, r *http.Request) {
		if stall {
			_, _ = io.Copy(io.Discard, r.Body)
			select {
			case <-r.Context().Done():
			case <-time.After(time.Second):
			}
			return
		}
		_, _ = io.WriteString(w, `{"results":[]}`+strings.Repeat(" ", 2*1024*1024))
	})
	if got := contextDispatch(t, context.Background(), "query", ExecContext{}); !got.IsError {
		t.Fatal("oversized valid JSON prefix accepted")
	}
	stall = true
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
	defer cancel()
	start := time.Now()
	got := contextDispatch(t, ctx, "query", ExecContext{})
	if !got.IsError || time.Since(start) > time.Second {
		t.Fatalf("caller cancellation failed: %+v", got)
	}
}
