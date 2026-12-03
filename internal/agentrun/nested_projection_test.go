package agentrun

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/jrswab/axe/internal/budget"
	"github.com/jrswab/axe/internal/config"
	"github.com/jrswab/axe/internal/provider"
	"github.com/jrswab/axe/internal/testutil"
)

// TestCallAgent_OutcomeProjection verifies that CallAgent projects a Nested
// Run's Outcome onto the call_agent result per t5/D1-D5: ok passthrough, and
// config/runtime/ceiling/cancelled failures rendered as exactly one
// "Error: sub-agent <name> failed (cause: <cause>) - <detail>. <advice>"
// line, with no Partial result: block for a budget ceiling before the first
// call.
func TestCallAgent_OutcomeProjection(t *testing.T) {
	tests := []struct {
		name    string
		setup   func(t *testing.T) (Parent, context.Context, func())
		want    string
		wantErr bool
	}{
		{
			name: "ok",
			setup: func(t *testing.T) (Parent, context.Context, func()) {
				agentsDir := setupToolTestAgentsDir(t)
				writeToolTestAgent(t, agentsDir, "h", "name = \"h\"\n"+nestedResultModel)
				mock := testutil.NewMockLLMServer(t, []testutil.MockLLMResponse{testutil.AnthropicResponse("Done")})
				t.Setenv("ANTHROPIC_API_KEY", "k")
				t.Setenv("AXE_ANTHROPIC_BASE_URL", mock.URL())
				return Parent{AllowedAgents: []string{"h"}, MaxDepth: 3, GlobalConfig: &config.GlobalConfig{}}, context.Background(), func() {}
			},
			want:    "Done",
			wantErr: false,
		},
		{
			name: "config",
			setup: func(t *testing.T) (Parent, context.Context, func()) {
				agentsDir := setupToolTestAgentsDir(t)
				writeToolTestAgent(t, agentsDir, "h", "name = \"h\"\nmodel = \"/\"\n")
				t.Setenv("ANTHROPIC_API_KEY", "k")
				return Parent{AllowedAgents: []string{"h"}, MaxDepth: 3, GlobalConfig: &config.GlobalConfig{}}, context.Background(), func() {}
			},
			want:    `Error: sub-agent "h" failed (cause: config) - invalid model for agent "h": invalid model format "/": empty provider. Retrying will not succeed; proceed without this result.`,
			wantErr: true,
		},
		{
			name: "runtime",
			setup: func(t *testing.T) (Parent, context.Context, func()) {
				agentsDir := setupToolTestAgentsDir(t)
				writeToolTestAgent(t, agentsDir, "h", "name = \"h\"\n"+nestedResultModel)
				mock := testutil.NewMockLLMServer(t, []testutil.MockLLMResponse{
					testutil.AnthropicErrorResponse(http.StatusInternalServerError, "api_error", "boom"),
				})
				t.Setenv("ANTHROPIC_API_KEY", "k")
				t.Setenv("AXE_ANTHROPIC_BASE_URL", mock.URL())
				return Parent{AllowedAgents: []string{"h"}, MaxDepth: 3, GlobalConfig: &config.GlobalConfig{}}, context.Background(), func() {}
			},
			want:    `Error: sub-agent "h" failed (cause: runtime) - server: boom. You may retry or proceed without this result.`,
			wantErr: true,
		},
		{
			name: "ceiling before first call, no partial text",
			setup: func(t *testing.T) (Parent, context.Context, func()) {
				agentsDir := setupToolTestAgentsDir(t)
				writeToolTestAgent(t, agentsDir, "h", "name = \"h\"\n"+nestedResultModel)
				mock := testutil.NewMockLLMServer(t, nil)
				t.Setenv("ANTHROPIC_API_KEY", "k")
				t.Setenv("AXE_ANTHROPIC_BASE_URL", mock.URL())
				tracker := budget.New(5)
				tracker.Add(3, 3)
				return Parent{
					AllowedAgents: []string{"h"},
					MaxDepth:      3,
					GlobalConfig:  &config.GlobalConfig{},
					BudgetTracker: tracker,
				}, context.Background(), func() {}
			},
			want:    `Error: sub-agent "h" failed (cause: ceiling) - budget exceeded before first LLM call. Retrying will not succeed; proceed without this result.`,
			wantErr: true,
		},
		{
			name: "cancelled during call",
			setup: func(t *testing.T) (Parent, context.Context, func()) {
				agentsDir := setupToolTestAgentsDir(t)
				writeToolTestAgent(t, agentsDir, "h", "name = \"h\"\n"+nestedResultModel)
				ctx, cancel := context.WithCancel(context.Background())
				var count atomic.Int32
				srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					_, _ = io.ReadAll(r.Body)
					if count.Add(1) == 1 {
						cancel()
					}
					<-r.Context().Done()
				}))
				t.Cleanup(srv.Close)
				t.Setenv("ANTHROPIC_API_KEY", "k")
				t.Setenv("AXE_ANTHROPIC_BASE_URL", srv.URL)
				return Parent{AllowedAgents: []string{"h"}, MaxDepth: 3, GlobalConfig: &config.GlobalConfig{}}, ctx, func() { cancel() }
			},
			want:    `Error: sub-agent "h" failed (cause: cancelled) - timeout: context canceled. The run was cancelled.`,
			wantErr: true,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			parent, ctx, cleanup := tc.setup(t)
			defer cleanup()
			call := provider.ToolCall{
				ID:        "proj-1",
				Name:      "call_agent",
				Arguments: map[string]string{"agent": "h", "task": "T"},
			}
			result := CallAgent(ctx, call, parent)
			if result.IsError != tc.wantErr {
				t.Errorf("IsError = %v, want %v (content %q)", result.IsError, tc.wantErr, result.Content)
			}
			if result.Content != tc.want {
				t.Errorf("Content = %q\nwant %q", result.Content, tc.want)
			}
			if result.CallID != call.ID {
				t.Errorf("CallID = %q, want %q", result.CallID, call.ID)
			}
			if tc.wantErr && strings.Contains(result.Content, "Partial result:") {
				t.Errorf("Content = %q, want no Partial result: block", result.Content)
			}
		})
	}
}
