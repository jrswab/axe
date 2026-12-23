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

func tinyfishFixture(t *testing.T, handler http.HandlerFunc) {
	t.Helper()
	server := httptest.NewServer(handler)
	old := http.DefaultTransport
	http.DefaultTransport = contextFixtureTransport{base: old, url: server.URL}
	t.Cleanup(func() { http.DefaultTransport = old; server.Close() })
	t.Setenv("TINYFISH_API_KEY", "synthetic-tinyfish-key")
}

func tinyfishDispatch(t *testing.T, ctx context.Context, query string, ec ExecContext) provider.ToolResult {
	t.Helper()
	registry := NewRegistry()
	RegisterAll(registry)
	registry.Keep([]string{toolname.TinyFishSearch})
	definitions, err := registry.Resolve([]string{toolname.TinyFishSearch})
	if err != nil || len(definitions) != 1 || !definitions[0].Parameters["query"].Required {
		t.Fatalf("native tool definition failed: %v", err)
	}
	result, err := registry.Dispatch(ctx, provider.ToolCall{ID: "tinyfish-call", Name: toolname.TinyFishSearch, Arguments: map[string]string{"query": query}}, ec)
	if err != nil || result.CallID != "tinyfish-call" {
		t.Fatalf("native dispatch failed: %v", err)
	}
	return result
}

func TestTinyFishSearchNativeRequestAndResults(t *testing.T) {
	requests := 0
	tinyfishFixture(t, func(w http.ResponseWriter, r *http.Request) {
		requests++
		if r.Method != http.MethodGet || r.URL.Path != "/" || r.URL.Query().Get("query") != "Python docs & more" || len(r.URL.Query()) != 1 ||
			r.Header.Get("X-API-Key") != "synthetic-tinyfish-key" || r.Header.Get("X-TF-Client-Name") != "axe" || r.Header.Get("Authorization") != "" {
			t.Errorf("unexpected request contract: %s %s", r.Method, r.URL)
		}
		_, _ = io.WriteString(w, `{"query":"Python docs & more","results":[{"position":1,"site_name":"Python","title":"Python","snippet":"Official docs","url":"https://docs.python.org/","date":"2026-12-01"},{"position":2,"title":"No snippet","url":"https://example.com/"}],"total_results":2,"page":0}`)
	})
	got := tinyfishDispatch(t, context.Background(), "Python docs & more", ExecContext{})
	want := "Title: Python\nURL: https://docs.python.org/\nDate: 2026-12-01\nSnippet: Official docs\n\nTitle: No snippet\nURL: https://example.com/\nSnippet: "
	if got.IsError || got.Content != want || requests != 1 {
		t.Fatalf("unexpected result: %+v; requests=%d", got, requests)
	}
}

func TestTinyFishSearchPreflightNoNetwork(t *testing.T) {
	requests := 0
	tinyfishFixture(t, func(w http.ResponseWriter, r *http.Request) { requests++; _, _ = io.WriteString(w, `{"results":[]}`) })
	for _, query := range []string{"", " ", strings.Repeat("é", 2001), "\xff"} {
		if !tinyfishDispatch(t, context.Background(), query, ExecContext{}).IsError {
			t.Fatalf("invalid query accepted: %q", query)
		}
	}
	for _, key := range []string{"", " ", "<your-tinyfish-api-key>", "YOUR_TINYFISH_API_KEY", "bad\nkey", "é"} {
		t.Setenv("TINYFISH_API_KEY", key)
		got := tinyfishDispatch(t, context.Background(), "query", ExecContext{})
		if !got.IsError || (len(strings.TrimSpace(key)) > 1 && strings.Contains(got.Content, key)) {
			t.Fatalf("invalid key accepted or echoed: %+v", got)
		}
	}
	t.Setenv("TINYFISH_API_KEY", "synthetic-tinyfish-key")
	if !tinyfishDispatch(t, context.Background(), "query", ExecContext{AllowedHosts: []string{"docs.python.org"}}).IsError {
		t.Fatal("disallowed API host accepted")
	}
	if requests != 0 {
		t.Fatalf("preflight made %d requests", requests)
	}
	if got := tinyfishDispatch(t, context.Background(), strings.Repeat("é", 2000), ExecContext{AllowedHosts: []string{"API.SEARCH.TINYFISH.AI"}}); got.IsError || requests != 1 {
		t.Fatalf("2000-character query or allowed host refused: %+v", got)
	}
}

func TestTinyFishSearchEmptyAndMalformed(t *testing.T) {
	response := ""
	tinyfishFixture(t, func(w http.ResponseWriter, r *http.Request) { _, _ = io.WriteString(w, response) })
	for _, body := range []string{`{"results":[]}`, `{"results":null}`} {
		response = body
		if got := tinyfishDispatch(t, context.Background(), "query", ExecContext{}); got.IsError || got.Content != "No results found." {
			t.Fatalf("empty result %s: %+v", body, got)
		}
	}
	for _, body := range []string{"", "null", "[]", "{}", `{"results":{}}`, `{"results":[]} trailing`, `{"results":[null]}`, `{"results":[{"title":1,"url":"https://example.com/"}]}`, `{"results":[{"title":"Title"}]}`, `{"results":[{"title":"Title","url":"https://example.com/","snippet":1}]}`, `{"results":[{"title":"Title","url":"file:///etc/passwd"}]}`, `{"results":[{"title":"Title","url":"https://u:p@example.com/"}]}`} {
		response = body
		if got := tinyfishDispatch(t, context.Background(), "query", ExecContext{}); !got.IsError {
			t.Fatalf("accepted malformed response: %s", body)
		}
	}
}

func TestTinyFishSearchFailuresAndRedirectsAreSafe(t *testing.T) {
	status := 401
	requests := 0
	key := `synthetic-"\-tinyfish-key`
	tinyfishFixture(t, func(w http.ResponseWriter, r *http.Request) {
		requests++
		w.Header().Set("Location", "https://redirect.example/")
		w.WriteHeader(status)
		_ = json.NewEncoder(w).Encode(map[string]any{"error": map[string]string{"code": "INVALID_API_KEY", "message": key}})
	})
	t.Setenv("TINYFISH_API_KEY", key)
	wants := map[int]string{301: "request failed", 400: "request failed", 401: "check TINYFISH_API_KEY", 402: "credits exhausted", 403: "request refused", 429: "rate limit", 500: "request failed", 503: "temporarily unavailable"}
	for code, want := range wants {
		status = code
		var stderr bytes.Buffer
		before := requests
		got := tinyfishDispatch(t, context.Background(), "query", ExecContext{Verbose: true, Stderr: &stderr})
		escaped, _ := json.Marshal(key)
		if !got.IsError || requests != before+1 || !strings.Contains(got.Content, want) || strings.Contains(got.Content+stderr.String(), key) || strings.Contains(got.Content+stderr.String(), string(escaped[1:len(escaped)-1])) {
			t.Fatalf("HTTP %d: unsafe failure, wrong message or redirect followed: %+v", code, got)
		}
	}
}

func TestTinyFishSearchBodyBoundAndCancellation(t *testing.T) {
	stall := false
	tinyfishFixture(t, func(w http.ResponseWriter, r *http.Request) {
		if stall {
			select {
			case <-r.Context().Done():
			case <-time.After(time.Second):
			}
			return
		}
		_, _ = io.WriteString(w, `{"results":[]}`+strings.Repeat(" ", 2*1024*1024))
	})
	if got := tinyfishDispatch(t, context.Background(), "query", ExecContext{}); !got.IsError {
		t.Fatal("oversized valid JSON prefix accepted")
	}
	stall = true
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
	defer cancel()
	start := time.Now()
	got := tinyfishDispatch(t, ctx, "query", ExecContext{})
	if !got.IsError || time.Since(start) > time.Second {
		t.Fatalf("caller cancellation failed: %+v", got)
	}
}
