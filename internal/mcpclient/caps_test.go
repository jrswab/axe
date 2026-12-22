package mcpclient

import (
	"context"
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
	addTool("huge_result", func() string { return strings.Repeat("c", 10*1024*1024+1) })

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
		if strings.HasSuffix(res.Content, marker) {
			t.Error("exact 100 KB result should not carry a truncation marker")
		}
	})

	t.Run("over 100 KB is truncated with marker", func(t *testing.T) {
		res, err := client.CallTool(context.Background(), provider.ToolCall{ID: "c2", Name: "over_result"})
		if err != nil {
			t.Fatalf("CallTool error: %v", err)
		}
		if len(res.Content) > 100*1024 {
			t.Errorf("content len = %d, want <= %d", len(res.Content), 100*1024)
		}
		if !strings.HasSuffix(res.Content, marker) {
			t.Errorf("content does not end with truncation marker: %q", res.Content[len(res.Content)-60:])
		}
		if !utf8.ValidString(res.Content) {
			t.Error("content is not valid UTF-8")
		}
	})
}

func TestCallTool_HTTPBodyCappedAt10MiB(t *testing.T) {
	ts := newCappedMCPTestServer(t)
	client := mustConnectTestClient(t, ts.URL)
	if _, err := client.ListTools(context.Background()); err != nil {
		t.Fatalf("ListTools failed: %v", err)
	}

	_, err := client.CallTool(context.Background(), provider.ToolCall{ID: "huge", Name: "huge_result"})
	if err == nil {
		t.Fatal("expected an error for an MCP response body over 10 MiB, got nil")
	}
	if !strings.Contains(err.Error(), "10 MiB") {
		t.Errorf("error %q should mention the 10 MiB HTTP body limit", err.Error())
	}
}
