package runner

import (
	"bytes"
	"context"
	"io"
	"strings"
	"testing"

	"github.com/jrswab/axe/internal/mcpclient"
	"github.com/jrswab/axe/internal/provider"
	"github.com/jrswab/axe/internal/tool"
)

// panicTestEnv builds a dispatchEnv whose built-in registry has one panicking
// and one working tool, with stderr captured. The returned buffer receives
// the panic diagnostics (raw value and stack) that must never leak into the
// model-visible result.
func panicTestEnv() (dispatchEnv, *bytes.Buffer) {
	var stderr bytes.Buffer
	reg := tool.NewRegistry()
	reg.Register("panic_tool", tool.ToolEntry{
		Execute: func(context.Context, provider.ToolCall, tool.ExecContext) provider.ToolResult {
			panic("injected tool panic")
		},
	})
	reg.Register("ok_tool", tool.ToolEntry{
		Execute: func(_ context.Context, call provider.ToolCall, _ tool.ExecContext) provider.ToolResult {
			return provider.ToolResult{CallID: call.ID, Content: "ok"}
		},
	})
	env := dispatchEnv{registry: reg, ec: tool.ExecContext{Stderr: syncStderr(&stderr)}}
	return env, &stderr
}

func assertPanicResult(t *testing.T, res toolExecResult, wantCallID string, stderr *bytes.Buffer) {
	t.Helper()
	if !res.Result.IsError {
		t.Fatalf("panicking tool result IsError = false: %+v", res.Result)
	}
	if res.Result.CallID != wantCallID {
		t.Errorf("CallID = %q, want %q", res.Result.CallID, wantCallID)
	}
	if !strings.Contains(res.Result.Content, "panicked") {
		t.Errorf("content = %q, want an actionable panic message", res.Result.Content)
	}
	// The raw panic value is model-visible only as the tool name and a
	// generic "panicked"; it must never reach the result (the hook and
	// observer guards keep secrets out of model-visible output the same way).
	if strings.Contains(res.Result.Content, "injected tool panic") {
		t.Errorf("content %q leaked the raw panic value", res.Result.Content)
	}
	// The detail goes to stderr diagnostics instead, with a stack.
	if !strings.Contains(stderr.String(), "injected tool panic") {
		t.Errorf("stderr %q missing the panic detail", stderr.String())
	}
	if !strings.Contains(stderr.String(), "goroutine") {
		t.Errorf("stderr %q missing the panic stack", stderr.String())
	}
}

func TestExecuteToolCalls_PanicGuard_Serial(t *testing.T) {
	env, stderr := panicTestEnv()
	results, err := executeToolCalls(context.Background(), []provider.ToolCall{
		{ID: "p1", Name: "panic_tool"},
		{ID: "ok1", Name: "ok_tool"},
	}, env, nil, false)
	if err != nil {
		t.Fatalf("executeToolCalls() error = %v", err)
	}
	if len(results) != 2 {
		t.Fatalf("got %d results, want 2", len(results))
	}
	assertPanicResult(t, results[0], "p1", stderr)
	if results[1].Result.IsError || results[1].Result.Content != "ok" {
		t.Errorf("second result = %+v, want ok", results[1].Result)
	}
}

func TestExecuteToolCalls_PanicGuard_Parallel(t *testing.T) {
	env, stderr := panicTestEnv()
	results, err := executeToolCalls(context.Background(), []provider.ToolCall{
		{ID: "p1", Name: "panic_tool"},
		{ID: "p2", Name: "panic_tool"},
		{ID: "ok1", Name: "ok_tool"},
	}, env, nil, true)
	if err != nil {
		t.Fatalf("executeToolCalls() error = %v", err)
	}
	if len(results) != 3 {
		t.Fatalf("got %d results, want 3", len(results))
	}
	assertPanicResult(t, results[0], "p1", stderr)
	assertPanicResult(t, results[1], "p2", stderr)
	if results[2].Result.IsError || results[2].Result.Content != "ok" {
		t.Errorf("third result = %+v, want ok", results[2].Result)
	}
}

// TestDispatchToolCall_PanicGuard_MCPBranch covers the recover around the MCP
// dispatch branch: the injected panic (through the dispatchEnv seam, since a
// live MCP session is not reachable in a unit test) becomes an IsError result
// without the raw panic value, and the run's stderr gets the detail.
func TestDispatchToolCall_PanicGuard_MCPBranch(t *testing.T) {
	var stderr bytes.Buffer
	router := mcpclient.NewRouter()
	if _, err := router.Register(&mcpclient.Client{}, []provider.Tool{{Name: "mcp_panic"}}, nil); err != nil {
		t.Fatalf("router.Register() error = %v", err)
	}
	env := dispatchEnv{
		mcpRouter: router,
		ec:        tool.ExecContext{Stderr: &stderr},
		mcpDispatch: func(context.Context, provider.ToolCall, *mcpclient.Router, bool, io.Writer) provider.ToolResult {
			panic("injected mcp panic")
		},
	}
	res := dispatchToolCall(context.Background(), provider.ToolCall{ID: "m1", Name: "mcp_panic"}, env)
	if !res.IsError {
		t.Fatalf("MCP panic result IsError = false: %+v", res)
	}
	if res.CallID != "m1" {
		t.Errorf("CallID = %q, want %q", res.CallID, "m1")
	}
	if !strings.Contains(res.Content, "panicked") || strings.Contains(res.Content, "injected mcp panic") {
		t.Errorf("content = %q, want generic panic message without the raw value", res.Content)
	}
	if !strings.Contains(stderr.String(), "injected mcp panic") {
		t.Errorf("stderr %q missing the panic detail", stderr.String())
	}
}

// TestDispatchToolCall_PanicGuard_CallAgentBranch covers the recover around
// the call_agent branch via the dispatchEnv seam (executeCallAgent itself
// needs a full Nested Run to reach).
func TestDispatchToolCall_PanicGuard_CallAgentBranch(t *testing.T) {
	var stderr bytes.Buffer
	env := dispatchEnv{
		ec: tool.ExecContext{Stderr: &stderr},
		callAgent: func(nestedRun) provider.ToolResult {
			panic("injected call_agent panic")
		},
	}
	res := dispatchToolCall(context.Background(), provider.ToolCall{ID: "ca1", Name: tool.CallAgentToolName}, env)
	if !res.IsError {
		t.Fatalf("call_agent panic result IsError = false: %+v", res)
	}
	if res.CallID != "ca1" {
		t.Errorf("CallID = %q, want %q", res.CallID, "ca1")
	}
	if !strings.Contains(res.Content, "panicked") || strings.Contains(res.Content, "injected call_agent panic") {
		t.Errorf("content = %q, want generic panic message without the raw value", res.Content)
	}
	if !strings.Contains(stderr.String(), "injected call_agent panic") {
		t.Errorf("stderr %q missing the panic detail", stderr.String())
	}
}
