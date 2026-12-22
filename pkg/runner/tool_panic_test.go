package runner

import (
	"context"
	"io"
	"strings"
	"testing"

	"github.com/jrswab/axe/internal/provider"
	"github.com/jrswab/axe/internal/tool"
)

func panicTestEnv() dispatchEnv {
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
	return dispatchEnv{registry: reg, ec: tool.ExecContext{Stderr: io.Discard}}
}

func assertPanicResult(t *testing.T, res toolExecResult, wantCallID string) {
	t.Helper()
	if !res.Result.IsError {
		t.Fatalf("panicking tool result IsError = false: %+v", res.Result)
	}
	if res.Result.CallID != wantCallID {
		t.Errorf("CallID = %q, want %q", res.Result.CallID, wantCallID)
	}
	if !strings.Contains(res.Result.Content, "panicked") || !strings.Contains(res.Result.Content, "injected tool panic") {
		t.Errorf("content = %q, want actionable panic message", res.Result.Content)
	}
}

func TestExecuteToolCalls_PanicGuard_Serial(t *testing.T) {
	results, err := executeToolCalls(context.Background(), []provider.ToolCall{
		{ID: "p1", Name: "panic_tool"},
		{ID: "ok1", Name: "ok_tool"},
	}, panicTestEnv(), nil, false)
	if err != nil {
		t.Fatalf("executeToolCalls() error = %v", err)
	}
	if len(results) != 2 {
		t.Fatalf("got %d results, want 2", len(results))
	}
	assertPanicResult(t, results[0], "p1")
	if results[1].Result.IsError || results[1].Result.Content != "ok" {
		t.Errorf("second result = %+v, want ok", results[1].Result)
	}
}

func TestExecuteToolCalls_PanicGuard_Parallel(t *testing.T) {
	results, err := executeToolCalls(context.Background(), []provider.ToolCall{
		{ID: "p1", Name: "panic_tool"},
		{ID: "p2", Name: "panic_tool"},
		{ID: "ok1", Name: "ok_tool"},
	}, panicTestEnv(), nil, true)
	if err != nil {
		t.Fatalf("executeToolCalls() error = %v", err)
	}
	if len(results) != 3 {
		t.Fatalf("got %d results, want 3", len(results))
	}
	assertPanicResult(t, results[0], "p1")
	assertPanicResult(t, results[1], "p2")
	if results[2].Result.IsError || results[2].Result.Content != "ok" {
		t.Errorf("third result = %+v, want ok", results[2].Result)
	}
}
