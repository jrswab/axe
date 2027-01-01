package tool

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/jrswab/axe/internal/provider"
	"github.com/jrswab/axe/internal/toolname"
)

const serpAPITestKey = "synthetic-serpapi+key"

type serpAPITestTransport func(*http.Request) (*http.Response, error)

func (f serpAPITestTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	return f(req)
}

func setSerpAPITestTransport(t *testing.T, transport http.RoundTripper) {
	t.Helper()
	original := http.DefaultTransport
	http.DefaultTransport = transport
	t.Cleanup(func() { http.DefaultTransport = original })
	t.Setenv("SERPAPI_API_KEY", serpAPITestKey)
}

func serpAPIFixture(t *testing.T, handler http.HandlerFunc) {
	t.Helper()
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	setSerpAPITestTransport(t, contextFixtureTransport{base: http.DefaultTransport, url: server.URL})
}

func serpAPIDispatch(t *testing.T, query string, ec ExecContext) provider.ToolResult {
	t.Helper()
	registry := NewRegistry()
	RegisterAll(registry)
	registry.Keep([]string{toolname.SerpAPISearch})
	got, err := registry.Dispatch(context.Background(), provider.ToolCall{
		ID: "call", Name: toolname.SerpAPISearch, Arguments: map[string]string{"query": query},
	}, ec)
	if err != nil {
		t.Fatalf("native dispatch: %v", err)
	}
	if got.CallID != "call" {
		t.Fatalf("call ID = %q, want call", got.CallID)
	}
	return got
}

func TestSerpAPISearchRequestAndResults(t *testing.T) {
	serpAPIFixture(t, func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if r.Method != http.MethodGet || r.URL.Path != "/search.json" || q.Get("engine") != "google_light" || q.Get("q") != "Go & café" || q.Get("api_key") != serpAPITestKey || len(q) != 3 {
			t.Error("unexpected SerpApi request")
		}
		_, _ = io.WriteString(w, `{"organic_results":[{"title":"Go","link":"https://go.dev/","date":"Jan 1, 2027","snippet":"Go docs"},{"title":"Unsafe","link":"file:///tmp/unsafe"}`)
		for i := 2; i <= 11; i++ {
			_, _ = fmt.Fprintf(w, `,{"title":"Result %d","link":"https://example.com/%d"}`, i, i)
		}
		_, _ = io.WriteString(w, `]}`)
	})
	got := serpAPIDispatch(t, " Go & café ", ExecContext{AllowedHosts: []string{"SERPAPI.COM"}})
	want := "Title: Go\nURL: https://go.dev/\nDate: Jan 1, 2027\nSnippet: Go docs"
	for i := 2; i <= 10; i++ {
		want += fmt.Sprintf("\n\nTitle: Result %d\nURL: https://example.com/%d\nSnippet: ", i, i)
	}
	if got.IsError || got.Content != want {
		t.Fatalf("unexpected result: %+v", got)
	}
}

func TestSerpAPISearchResponses(t *testing.T) {
	for _, tc := range []struct {
		name   string
		status int
		body   string
		want   string
	}{
		{"Google Light no results", 200, `{"search_metadata":{"status":"Success"},"search_information":{"organic_results_state":"Fully empty"},"error":"Google Light hasn't returned any results for this query."}`, "No results found."},
		{"Google no results", 200, `{"error":"Google hasn't returned any results for this query."}`, "No results found."},
		{"empty array", 200, `{"organic_results":[]}`, "No results found."},
		{"no organic results", 200, `{"search_metadata":{"status":"Success"}}`, "No results found."},
		{"invalid response", 200, `<html>`, "invalid response"},
		{"missing results", 200, `{}`, "invalid response"},
		{"oversized response", 200, `{"organic_results":[]}` + strings.Repeat(" ", serpAPIMaxBytes), "2 MiB response limit"},
		{"unauthorized", 401, serpAPITestKey, "authentication failed; check SERPAPI_API_KEY (HTTP 401)"},
		{"forbidden", 403, serpAPITestKey, "access denied; check your SerpApi account (HTTP 403)"},
		{"rate limited", 429, serpAPITestKey, "rate limited or out of searches; check your SerpApi account (HTTP 429)"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			serpAPIFixture(t, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(tc.status)
				_, _ = io.WriteString(w, tc.body)
			})
			got := serpAPIDispatch(t, "query", ExecContext{})
			if got.IsError != (tc.want != "No results found.") || !strings.Contains(got.Content, tc.want) || strings.Contains(got.Content, serpAPITestKey) {
				t.Fatalf("unexpected result: %+v", got)
			}
		})
	}
}

func TestSerpAPISearchPreflight(t *testing.T) {
	setSerpAPITestTransport(t, serpAPITestTransport(func(*http.Request) (*http.Response, error) {
		t.Fatal("preflight made a network request")
		return nil, nil
	}))
	if got := serpAPIDispatch(t, "  ", ExecContext{}); !got.IsError || !strings.Contains(got.Content, "query is required") {
		t.Fatalf("unexpected result for blank query: %+v", got)
	}
	if got := serpAPIDispatch(t, "query", ExecContext{AllowedHosts: []string{"example.com"}}); !got.IsError || !strings.Contains(got.Content, "serpapi.com is not in allowed_hosts") {
		t.Fatalf("unexpected result for disallowed host: %+v", got)
	}
	t.Setenv("SERPAPI_API_KEY", "")
	if got := serpAPIDispatch(t, "query", ExecContext{}); !got.IsError || !strings.Contains(got.Content, "SERPAPI_API_KEY") {
		t.Fatalf("unexpected result for missing key: %+v", got)
	}
}

func TestSerpAPISearchRefusesRedirect(t *testing.T) {
	var redirected atomic.Bool
	serpAPIFixture(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/landing" {
			redirected.Store(true)
			_, _ = io.WriteString(w, `{"organic_results":[]}`)
			return
		}
		w.Header().Set("Location", "https://redirect.example/landing?"+r.URL.RawQuery)
		w.WriteHeader(http.StatusFound)
	})
	got := serpAPIDispatch(t, "query", ExecContext{})
	if redirected.Load() || !got.IsError || !strings.Contains(got.Content, "HTTP 302") {
		t.Fatalf("redirect was not refused: %+v", got)
	}
}

func TestSerpAPISearchRedactsKey(t *testing.T) {
	encoded := url.QueryEscape(serpAPITestKey)
	for _, tc := range []struct {
		name string
		body string
	}{
		{name: "transport URL"},
		{name: "API error", body: `{"error":"credential ` + serpAPITestKey + `"}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if tc.body == "" {
				setSerpAPITestTransport(t, serpAPITestTransport(func(req *http.Request) (*http.Response, error) {
					return nil, fmt.Errorf("request failed: %s", req.URL)
				}))
			} else {
				serpAPIFixture(t, func(w http.ResponseWriter, r *http.Request) { _, _ = io.WriteString(w, tc.body) })
			}
			var stderr bytes.Buffer
			got := serpAPIDispatch(t, "query", ExecContext{Verbose: true, Stderr: &stderr})
			output := got.Content + stderr.String()
			if !got.IsError || strings.Contains(output, serpAPITestKey) || strings.Contains(output, encoded) || strings.Contains(output, "/search.json") {
				t.Fatal("request unexpectedly succeeded or exposed sensitive request data")
			}
		})
	}
}
