package agentrun

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type mcpServersRecorder struct {
	mu    sync.Mutex
	auth  []string
	count atomic.Int64
}

func newMCPServersTestServer(t *testing.T, toolName string) (*httptest.Server, *mcpServersRecorder) {
	t.Helper()

	recorder := new(mcpServersRecorder)
	s := mcp.NewServer(&mcp.Implementation{Name: "mcp-servers-test", Version: "1.0.0"}, nil)
	s.AddTool(&mcp.Tool{
		Name:        toolName,
		Description: "Returns a greeting",
		InputSchema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"name": map[string]any{"type": "string"},
			},
		},
	}, func(_ context.Context, _ *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		recorder.count.Add(1)
		return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: "hello"}}}, nil
	})

	h := mcp.NewStreamableHTTPHandler(func(_ *http.Request) *mcp.Server { return s }, nil)
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		recorder.mu.Lock()
		recorder.auth = append(recorder.auth, r.Header.Get("Authorization"))
		recorder.mu.Unlock()
		recorder.count.Add(1)
		h.ServeHTTP(w, r)
	}))
	t.Cleanup(ts.Close)
	return ts, recorder
}
