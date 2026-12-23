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

const searchAPITestKey = "synthetic-searchapi-key"

func searchAPIFixture(t *testing.T, handler http.HandlerFunc) {
	t.Helper()
	server := httptest.NewServer(handler)
	old := http.DefaultTransport
	http.DefaultTransport = contextFixtureTransport{base: old, url: server.URL}
	t.Cleanup(func() { http.DefaultTransport = old; server.Close() })
	t.Setenv("SEARCHAPI_API_KEY", searchAPITestKey)
	t.Setenv("AXE_SEARCHAPI_RESOLVE_LINKS", "")
}

func searchAPIDispatch(t *testing.T, ctx context.Context, query string, ec ExecContext) provider.ToolResult {
	t.Helper()
	registry := NewRegistry()
	RegisterAll(registry)
	registry.Keep([]string{toolname.SearchAPISearch})
	definitions, err := registry.Resolve([]string{toolname.SearchAPISearch})
	if err != nil || len(definitions) != 1 || !definitions[0].Parameters["query"].Required {
		t.Fatalf("native tool definition failed: %v", err)
	}
	result, err := registry.Dispatch(ctx, provider.ToolCall{ID: "call", Name: toolname.SearchAPISearch, Arguments: map[string]string{"query": query}}, ec)
	if err != nil || result.CallID != "call" {
		t.Fatalf("native dispatch failed: %v", err)
	}
	return result
}

const searchAPIRedirectRows = `{"search_metadata":{"status":"Success"},"organic_results":[
	{"title":"Direct","link":"https://example.com/a","domain":"example.com","date":"Dec 1, 2026","snippet":"First"},
	{"title":"One","link":"https://www.google.com/goto?url=1","link_token":"t1","domain":"one.example","snippet":"Second"},
	{"title":"Two","link":"https://www.google.com/goto?url=2","link_token":"t2","domain":"two.example","snippet":"Third"},
	{"title":"Three","link":"https://www.google.com/goto?url=3","link_token":"t3","snippet":"Fourth"}]}`

func TestSearchAPISearchRequestAndRedirectsKept(t *testing.T) {
	requests := 0
	searchAPIFixture(t, func(w http.ResponseWriter, r *http.Request) {
		requests++
		q := r.URL.Query()
		if r.Method != http.MethodGet || r.URL.Path != "/api/v1/search" || q.Get("engine") != "google" || q.Get("q") != "site:example.com docs" || len(q) != 2 || r.Header.Get("Authorization") != "Bearer "+searchAPITestKey {
			t.Errorf("unexpected request: %s %s", r.Method, r.URL)
		}
		_, _ = io.WriteString(w, searchAPIRedirectRows)
	})
	t.Setenv("AXE_SEARCHAPI_RESOLVE_LINKS", "false")
	got := searchAPIDispatch(t, context.Background(), " site:example.com docs ", ExecContext{AllowedHosts: []string{"WWW.SEARCHAPI.IO"}})
	want := "Title: Direct\nURL: https://example.com/a\nDate: Dec 1, 2026\nSnippet: First\n\n" +
		"Title: One (one.example)\nURL: https://www.google.com/goto?url=1\nSnippet: Second\n\n" +
		"Title: Two (two.example)\nURL: https://www.google.com/goto?url=2\nSnippet: Third\n\n" +
		"Title: Three\nURL: https://www.google.com/goto?url=3\nSnippet: Fourth"
	if got.IsError || got.Content != want || requests != 1 {
		t.Fatalf("requests=%d, unexpected result:\n%s", requests, got.Content)
	}
}

func TestSearchAPISearchResolvesRedirects(t *testing.T) {
	var rounds []int
	searchAPIFixture(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			_, _ = io.WriteString(w, searchAPIRedirectRows)
			return
		}
		var body struct {
			Results []struct {
				ID        string `json:"id"`
				LinkToken string `json:"link_token"`
			} `json:"results"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil || r.URL.Query().Get("engine") != "google_resolve" || r.Header.Get("Authorization") != "Bearer "+searchAPITestKey {
			t.Errorf("unexpected resolve request: %s", r.URL)
		}
		rounds = append(rounds, len(body.Results))
		if len(rounds) == 1 {
			_, _ = io.WriteString(w, `{"results":[{"id":"1","link":"https://one.example/page"},{"id":"2","link_token":"t2b"},{"id":"3","link_token":"t3","error":"expired"}],"retry_after":1}`)
			return
		}
		if len(body.Results) != 1 || body.Results[0].LinkToken != "t2b" {
			t.Errorf("unexpected second round: %+v", body.Results)
		}
		w.WriteHeader(http.StatusInternalServerError)
	})
	got := searchAPIDispatch(t, context.Background(), "query", ExecContext{})
	if got.IsError || len(rounds) != 2 || rounds[0] != 3 {
		t.Fatalf("rounds=%v result=%+v", rounds, got)
	}
	for _, want := range []string{"Title: One\nURL: https://one.example/page", "Title: Two (two.example)\nURL: https://www.google.com/goto?url=2", "Title: Three\nURL: https://www.google.com/goto?url=3"} {
		if !strings.Contains(got.Content, want) {
			t.Errorf("missing %q in:\n%s", want, got.Content)
		}
	}
}

func TestSearchAPISearchResolveIsBestEffort(t *testing.T) {
	for name, reply := range map[string]string{
		"unsafe link": `{"results":[{"id":"1","link":"javascript:alert(1)"},{"id":"99","link":"https://other.example/"}]}`,
		"not JSON":    `<html>`,
		"no progress": `{"results":[{"id":"1","link_token":"a"},{"id":"2","link_token":"b"},{"id":"3","link_token":"c"}]}`,
	} {
		t.Run(name, func(t *testing.T) {
			posts := 0
			searchAPIFixture(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method == http.MethodGet {
					_, _ = io.WriteString(w, searchAPIRedirectRows)
					return
				}
				posts++
				_, _ = io.WriteString(w, reply)
			})
			got := searchAPIDispatch(t, context.Background(), "query", ExecContext{})
			if got.IsError || strings.Count(got.Content, "google.com/goto") != 3 || posts > 2 {
				t.Fatalf("posts=%d result=%+v", posts, got)
			}
		})
	}
}

func TestSearchAPISearchResolveLeavesTimeForTheAgent(t *testing.T) {
	searchAPIFixture(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			_, _ = io.WriteString(w, searchAPIRedirectRows)
			return
		}
		_, _ = io.Copy(io.Discard, r.Body)
		select {
		case <-r.Context().Done():
		case <-time.After(5 * time.Second):
		}
	})
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	got := searchAPIDispatch(t, ctx, "query", ExecContext{})
	if got.IsError || ctx.Err() != nil || !strings.Contains(got.Content, "https://example.com/a") {
		t.Fatalf("resolving used the whole deadline: ctx=%v result=%+v", ctx.Err(), got)
	}
}

func TestSearchAPISearchPreflightNoNetwork(t *testing.T) {
	requests := 0
	searchAPIFixture(t, func(w http.ResponseWriter, r *http.Request) { requests++ })
	for _, query := range []string{"", "  "} {
		if !searchAPIDispatch(t, context.Background(), query, ExecContext{}).IsError {
			t.Fatalf("accepted query %q", query)
		}
	}
	if !searchAPIDispatch(t, context.Background(), "query", ExecContext{AllowedHosts: []string{"example.com"}}).IsError {
		t.Fatal("disallowed API host accepted")
	}
	for _, key := range []string{"", " ", "<your-key>", "SECRET\nkey", "SECRÉT"} {
		t.Setenv("SEARCHAPI_API_KEY", key)
		if got := searchAPIDispatch(t, context.Background(), "query", ExecContext{}); !got.IsError || strings.Contains(got.Content, "SECR") {
			t.Fatalf("invalid key accepted or repeated: %+v", got)
		}
	}
	if requests != 0 {
		t.Fatalf("preflight made %d requests", requests)
	}
}

func TestSearchAPISearchEmptyAndMalformed(t *testing.T) {
	response := ""
	searchAPIFixture(t, func(w http.ResponseWriter, r *http.Request) { _, _ = io.WriteString(w, response) })
	for _, tt := range []struct {
		body    string
		isError bool
	}{
		{`{"search_metadata":{},"error":"Google didn't return any results."}`, false},
		{`{"search_metadata":{}}`, false},
		{`{"search_metadata":{},"organic_results":[]}`, false},
		{`{}`, true},
		{`null`, true},
		{`[]`, true},
		{`<html>`, true},
		{`{"search_metadata":{},"error":"broken ` + searchAPITestKey + `"}`, true},
		{`{"search_metadata":{},"error":{"code":1}}`, true},
		{`{"organic_results":[{"title":"No link"},{"title":"Unsafe","link":"file:///etc/passwd"}]}`, true},
		{`{"search_metadata":{}}` + strings.Repeat(" ", searchAPIMaxBytes), true},
	} {
		response = tt.body
		got := searchAPIDispatch(t, context.Background(), "query", ExecContext{})
		if got.IsError != tt.isError || strings.Contains(got.Content, searchAPITestKey) || (!tt.isError && got.Content != "No results found.") {
			t.Errorf("body %.80s: %+v", tt.body, got)
		}
	}
}

func TestSearchAPISearchHTTPFailuresAreSafe(t *testing.T) {
	status, requests := 0, 0
	searchAPIFixture(t, func(w http.ResponseWriter, r *http.Request) {
		requests++
		w.Header().Set("Location", "https://redirect.example/")
		w.WriteHeader(status)
		_, _ = io.WriteString(w, searchAPITestKey)
	})
	for _, code := range []int{302, 400, 401, 429, 500} {
		status = code
		before := requests
		var stderr bytes.Buffer
		got := searchAPIDispatch(t, context.Background(), "query", ExecContext{Verbose: true, Stderr: &stderr})
		if !got.IsError || requests != before+1 || strings.Contains(got.Content+stderr.String(), searchAPITestKey) {
			t.Errorf("HTTP %d: unsafe failure or redirect followed: %+v", code, got)
		}
	}
}
