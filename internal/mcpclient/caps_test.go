package mcpclient

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/jrswab/axe/internal/provider"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func newCappedMCPTestServer(t *testing.T) *httptest.Server {
	t.Helper()

	s := mcp.NewServer(&mcp.Implementation{Name: "caps-server", Version: "1.0.0"}, nil)
	addTool := func(name string, body func() string) {
		s.AddTool(&mcp.Tool{Name: name, InputSchema: map[string]any{"type": "object"}},
			func(context.Context, *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
				return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: body()}}}, nil
			})
	}
	addTool("exact_result", func() string { return strings.Repeat("a", 100*1024) })
	addTool("over_result", func() string { return strings.Repeat("b", 100*1024+1) })
	addTool("multibyte_result", func() string { return strings.Repeat("🙂", 30000) })
	addTool("huge_result", func() string { return strings.Repeat("c", 10*1024*1024+1) })
	// The JSON-RPC envelope adds overhead around the text, so this stays a
	// few KiB under the 10 MiB body cap to exercise the full CallTool path
	// just under the limit; the exact-cap boundary is covered at the HTTP
	// seam by TestCappedBody_ExactCapBoundary.
	addTool("near_cap_result", func() string { return strings.Repeat("d", 10*1024*1024-4096) })

	h := mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return s }, nil)
	ts := httptest.NewServer(h)
	t.Cleanup(ts.Close)
	return ts
}

func TestCallTool_ResultCappedAt100KB(t *testing.T) {
	ts := newCappedMCPTestServer(t)
	client := mustConnectTestClient(t, ts.URL)
	if _, err := client.ListTools(context.Background()); err != nil {
		t.Fatalf("ListTools failed: %v", err)
	}

	const marker = "\n... [output truncated, exceeded 100KB]"

	t.Run("exactly 100 KB is unchanged", func(t *testing.T) {
		res, err := client.CallTool(context.Background(), provider.ToolCall{ID: "c1", Name: "exact_result"})
		if err != nil {
			t.Fatalf("CallTool error: %v", err)
		}
		if len(res.Content) != 100*1024 {
			t.Errorf("content len = %d, want %d", len(res.Content), 100*1024)
		}
		if res.Content != strings.Repeat("a", 100*1024) {
			t.Error("exact 100 KB result content changed")
		}
		if strings.HasSuffix(res.Content, marker) {
			t.Error("exact 100 KB result should not carry a truncation marker")
		}
	})

	t.Run("over 100 KB is truncated with marker", func(t *testing.T) {
		res, err := client.CallTool(context.Background(), provider.ToolCall{ID: "c2", Name: "over_result"})
		if err != nil {
			t.Fatalf("CallTool error: %v", err)
		}
		if len(res.Content) != maxMCPResultBytes {
			t.Errorf("content len = %d, want exactly %d", len(res.Content), maxMCPResultBytes)
		}
		if !strings.HasSuffix(res.Content, marker) {
			t.Errorf("content does not end with truncation marker: %q", res.Content[len(res.Content)-60:])
		}
		// The prefix before the marker is the original result, unchanged.
		if got := res.Content[:len(res.Content)-len(marker)]; got != strings.Repeat("b", len(got)) {
			t.Error("truncated result did not preserve the original prefix")
		}
		if !utf8.ValidString(res.Content) {
			t.Error("content is not valid UTF-8")
		}
	})

	t.Run("multibyte result is cut on a rune boundary", func(t *testing.T) {
		// The naive cut at the cap lands mid-emoji: 4-byte runes, cut point
		// maxMCPResultBytes-len(marker) is not a multiple of 4.
		raw := strings.Repeat("🙂", 30000)
		cut := maxMCPResultBytes - len(marker)
		if utf8.ValidString(raw[:cut]) {
			t.Fatalf("fixture does not exercise the rune boundary: naive cut at %d is valid UTF-8", cut)
		}

		res, err := client.CallTool(context.Background(), provider.ToolCall{ID: "c3", Name: "multibyte_result"})
		if err != nil {
			t.Fatalf("CallTool error: %v", err)
		}
		if len(res.Content) > maxMCPResultBytes {
			t.Errorf("content len = %d, want <= %d", len(res.Content), maxMCPResultBytes)
		}
		if !strings.HasSuffix(res.Content, marker) {
			t.Error("multibyte result missing truncation marker")
		}
		if !utf8.ValidString(res.Content) {
			t.Error("multibyte content is not valid UTF-8")
		}
	})
}

func TestCallTool_HTTPBodyCappedAt10MiB(t *testing.T) {
	ts := newCappedMCPTestServer(t)
	client := mustConnectTestClient(t, ts.URL)
	if _, err := client.ListTools(context.Background()); err != nil {
		t.Fatalf("ListTools failed: %v", err)
	}

	t.Run("over 10 MiB errors", func(t *testing.T) {
		_, err := client.CallTool(context.Background(), provider.ToolCall{ID: "huge", Name: "huge_result"})
		if err == nil {
			t.Fatal("expected an error for an MCP response body over 10 MiB, got nil")
		}
		if !strings.Contains(err.Error(), "10 MiB") {
			t.Errorf("error %q should mention the 10 MiB HTTP body limit", err.Error())
		}
	})

	t.Run("just under 10 MiB is accepted", func(t *testing.T) {
		res, err := client.CallTool(context.Background(), provider.ToolCall{ID: "near", Name: "near_cap_result"})
		if err != nil {
			t.Fatalf("CallTool error for a body under 10 MiB: %v", err)
		}
		if len(res.Content) != maxMCPResultBytes {
			t.Errorf("content len = %d, want result capped to %d", len(res.Content), maxMCPResultBytes)
		}
	})
}

// TestCappedBody_ExactCapBoundary drives the HTTP response body cap over a
// real HTTP server at the exact byte boundaries: a body of exactly 10 MiB is
// accepted (the cap peeks one byte and sees EOF), cap-1 is accepted, and
// cap+1 fails with errMCPBodyTooLarge and publishes the per-response flag
// that CallTool uses to surface the cause.
func TestCappedBody_ExactCapBoundary(t *testing.T) {
	tests := []struct {
		name      string
		size      int64
		wantErr   bool
		wantLimit bool
	}{
		{name: "exactly 10 MiB accepted", size: maxMCPBodyBytes},
		{name: "one byte under 10 MiB accepted", size: maxMCPBodyBytes - 1},
		{name: "one byte over 10 MiB rejected", size: maxMCPBodyBytes + 1, wantErr: true, wantLimit: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				body := bytes.NewReader(make([]byte, tt.size))
				_, _ = io.Copy(w, body)
			}))
			defer ts.Close()

			rt := &headerRoundTripper{base: http.DefaultTransport}
			req, err := http.NewRequestWithContext(context.Background(), http.MethodGet, ts.URL, nil)
			if err != nil {
				t.Fatal(err)
			}
			resp, err := rt.RoundTrip(req)
			if err != nil {
				t.Fatalf("RoundTrip() error = %v", err)
			}
			defer func() { _ = resp.Body.Close() }()

			n, readErr := io.Copy(io.Discard, resp.Body)
			if tt.wantErr {
				if !errors.Is(readErr, errMCPBodyTooLarge) {
					t.Fatalf("read error = %v, want errMCPBodyTooLarge", readErr)
				}
				if n != tt.size-1 {
					t.Errorf("read %d bytes before failing, want %d (cap bytes only)", n, tt.size-1)
				}
			} else {
				if readErr != nil {
					t.Fatalf("read error = %v, want nil for a %d-byte body", readErr, tt.size)
				}
				if n != tt.size {
					t.Errorf("read %d bytes, want %d", n, tt.size)
				}
			}

			limited := rt.limitedBody.Load()
			if tt.wantLimit {
				if limited == nil || !limited.Load() {
					t.Error("body cap tripped but the per-response limited flag was not published")
				}
			} else if limited != nil {
				t.Errorf("limited flag published for an accepted body of %d bytes", tt.size)
			}
		})
	}
}

// TestHeaderRoundTripper_LimitedFlagPerResponse checks that the body cap
// flag is scoped to the specific limited response: an unrelated response
// completing on the same transport must not consume or report another
// response's limit cause.
func TestHeaderRoundTripper_LimitedFlagPerResponse(t *testing.T) {
	newServer := func(size int64) *httptest.Server {
		ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			_, _ = io.Copy(w, bytes.NewReader(make([]byte, size)))
		}))
		t.Cleanup(ts.Close)
		return ts
	}
	small := newServer(16)
	big := newServer(maxMCPBodyBytes + 1)

	rt := &headerRoundTripper{base: http.DefaultTransport}

	// First, an unrelated small response completes cleanly: no limit flag.
	req, err := http.NewRequestWithContext(context.Background(), http.MethodGet, small.URL, nil)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := rt.RoundTrip(req)
	if err != nil {
		t.Fatalf("RoundTrip(small) error = %v", err)
	}
	if _, err := io.Copy(io.Discard, resp.Body); err != nil {
		t.Fatalf("small body read error = %v", err)
	}
	_ = resp.Body.Close()
	if rt.limitedBody.Load() != nil {
		t.Fatal("limited flag set by a response within the cap")
	}

	// Now the over-cap response trips its own flag.
	req, err = http.NewRequestWithContext(context.Background(), http.MethodGet, big.URL, nil)
	if err != nil {
		t.Fatal(err)
	}
	resp, err = rt.RoundTrip(req)
	if err != nil {
		t.Fatalf("RoundTrip(big) error = %v", err)
	}
	if _, err := io.Copy(io.Discard, resp.Body); !errors.Is(err, errMCPBodyTooLarge) {
		t.Fatalf("big body read error = %v, want errMCPBodyTooLarge", err)
	}
	_ = resp.Body.Close()

	// The first consumer takes the limited response's flag; a second lookup
	// sees nil, so one limited response cannot misattribute to a later error.
	limited := rt.limitedBody.Swap(nil)
	if limited == nil || !limited.Load() {
		t.Fatal("expected the limited response flag after the over-cap body")
	}
	if rt.limitedBody.Swap(nil) != nil {
		t.Error("limited flag was reported more than once")
	}
}
