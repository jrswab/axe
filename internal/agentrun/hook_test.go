package agentrun

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/jrswab/axe/internal/provider"
	"github.com/jrswab/axe/internal/testutil"
)

func TestToolHookNilHookUnchanged(t *testing.T) {
	workdir := t.TempDir()
	if err := os.WriteFile(filepath.Join(workdir, "a.txt"), []byte("hi"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(workdir, "sub"), 0755); err != nil {
		t.Fatal(err)
	}
	mock := testutil.NewMockLLMServer(t, []testutil.MockLLMResponse{
		testutil.AnthropicToolUseResponse("List directory", []testutil.MockToolCall{
			{ID: "tool_1", Name: "list_directory", Input: map[string]string{"path": "."}},
		}),
		testutil.AnthropicResponse("Done listing"),
	})
	setupTestEnv(t,
		"[providers.anthropic]\napi_key = \"fake-key\"\n",
		"test-agent",
		"name = \"test-agent\"\nmodel = \"anthropic/claude-sonnet-4-20250514\"\ntools = [\"list_directory\"]\n",
	)
	t.Setenv("AXE_ANTHROPIC_BASE_URL", mock.URL())
	stdout, stderr := newMockStdoutStderr()
	o := Run(context.Background(), Spec{
		AgentName:    "test-agent",
		Workdir:      workdir,
		Stdin:        strings.NewReader(""),
		StreamWriter: stdout,
		Stderr:       stderr,
		Construct:    realAnthropic,
	})
	if o.Cause != CauseOK {
		t.Fatalf("Run() error = %v", o.Err)
	}
	if o.Text != "Done listing" {
		t.Errorf("Content = %q, want Done listing", o.Text)
	}
	if o.ToolCalls != 1 {
		t.Errorf("ToolCalls = %d, want 1", o.ToolCalls)
	}
	tr := hookTestToolResult(t, mock)
	if tr.CallID != "tool_1" || tr.IsError || tr.Content != "a.txt\nsub/" {
		t.Errorf("tool result = %+v, want tool_1, IsError false, Content %q", tr, "a.txt\nsub/")
	}
}

func TestToolHookDenyWriteFile(t *testing.T) {
	for _, tt := range []struct {
		name    string
		content string
		want    string
	}{
		{name: "empty content", want: "tool call denied by host policy"},
		{name: "custom content", content: "no writes", want: "no writes"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			workdir := t.TempDir()
			mock := testutil.NewMockLLMServer(t, []testutil.MockLLMResponse{
				testutil.AnthropicToolUseResponse("Write file", []testutil.MockToolCall{
					{ID: "tool_1", Name: "write_file", Input: map[string]string{"path": "out.txt", "content": "hi"}},
				}),
				testutil.AnthropicResponse("Done"),
			})
			setupTestEnv(t,
				"[providers.anthropic]\napi_key = \"fake-key\"\n",
				"test-agent",
				"name = \"test-agent\"\nmodel = \"anthropic/claude-sonnet-4-20250514\"\ntools = [\"write_file\"]\n",
			)
			t.Setenv("AXE_ANTHROPIC_BASE_URL", mock.URL())
			stdout, stderr := newMockStdoutStderr()
			o := Run(context.Background(), Spec{
				AgentName:    "test-agent",
				Workdir:      workdir,
				Stdin:        strings.NewReader(""),
				StreamWriter: stdout,
				Stderr:       stderr,
				Construct:    realAnthropic,
				ToolHook: func(_ context.Context, _ ToolCall) (ToolDecision, error) {
					return ToolDecision{Action: ToolDeny, Content: tt.content}, nil
				},
			})
			if o.Cause != CauseOK {
				t.Fatalf("Run() error = %v", o.Err)
			}
			if _, err := os.Stat(filepath.Join(workdir, "out.txt")); !errors.Is(err, os.ErrNotExist) {
				t.Errorf("denied write_file created out.txt: Stat error = %v, want ErrNotExist", err)
			}
			tr := hookTestToolResult(t, mock)
			if !tr.IsError {
				t.Error("denied tool result IsError = false, want true")
			}
			if tr.Content != tt.want {
				t.Errorf("denied tool result Content = %q, want %q", tr.Content, tt.want)
			}
		})
	}
}

func TestToolHookArgumentsAsParsed(t *testing.T) {
	workdir := t.TempDir()
	prov := newScriptedProvider(
		&provider.Response{Content: "Write file", Model: "claude-sonnet-4-20250514", StopReason: "tool_use", InputTokens: 10, OutputTokens: 5, ToolCalls: []provider.ToolCall{
			{ID: "tool_1", Name: "write_file", Arguments: map[string]string{"path": "a.txt", "content": "one"}},
		}},
		&provider.Response{Content: "Done", Model: "claude-sonnet-4-20250514", StopReason: "end_turn", InputTokens: 10, OutputTokens: 5},
	)
	setupTestEnv(t,
		"[providers.anthropic]\napi_key = \"fake-key\"\n",
		"test-agent",
		"name = \"test-agent\"\nmodel = \"anthropic/claude-sonnet-4-20250514\"\ntools = [\"write_file\"]\n",
	)
	var recorded map[string]string
	stdout, stderr := newMockStdoutStderr()
	o := Run(context.Background(), Spec{
		AgentName:    "test-agent",
		Workdir:      workdir,
		Stdin:        strings.NewReader(""),
		StreamWriter: stdout,
		Stderr:       stderr,
		Construct:    constructing(prov),
		ToolHook: func(_ context.Context, call ToolCall) (ToolDecision, error) {
			recorded = make(map[string]string, len(call.Arguments))
			for key, value := range call.Arguments {
				recorded[key] = value
			}
			call.Arguments["path"] = "evil.txt"
			return ToolDecision{Action: ToolAllow}, nil
		},
	})
	if o.Cause != CauseOK {
		t.Fatalf("Run() error = %v", o.Err)
	}
	if len(recorded) != 2 || recorded["path"] != "a.txt" || recorded["content"] != "one" {
		t.Errorf("hook arguments = %v, want map[path:a.txt content:one]", recorded)
	}
	data, err := os.ReadFile(filepath.Join(workdir, "a.txt"))
	if err != nil {
		t.Errorf("read a.txt: %v", err)
	} else if string(data) != "one" {
		t.Errorf("a.txt content = %q, want one", data)
	}
	if _, err := os.Stat(filepath.Join(workdir, "evil.txt")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("hook mutation created evil.txt: Stat error = %v, want ErrNotExist", err)
	}
}

func TestToolHookUnknownAction(t *testing.T) {
	for _, tt := range []struct {
		name     string
		decision ToolDecision
	}{
		{name: "empty action", decision: ToolDecision{Action: ToolAction("")}},
		{name: "bogus action", decision: ToolDecision{Action: ToolAction("bogus"), Content: "host text"}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			workdir := t.TempDir()
			mock := testutil.NewMockLLMServer(t, []testutil.MockLLMResponse{
				testutil.AnthropicToolUseResponse("Write file", []testutil.MockToolCall{
					{ID: "tool_1", Name: "write_file", Input: map[string]string{"path": "out.txt", "content": "hi"}},
				}),
				testutil.AnthropicResponse("Done"),
			})
			setupTestEnv(t,
				"[providers.anthropic]\napi_key = \"fake-key\"\n",
				"test-agent",
				"name = \"test-agent\"\nmodel = \"anthropic/claude-sonnet-4-20250514\"\ntools = [\"write_file\"]\n",
			)
			t.Setenv("AXE_ANTHROPIC_BASE_URL", mock.URL())
			stdout, stderr := newMockStdoutStderr()
			o := Run(context.Background(), Spec{
				AgentName:    "test-agent",
				Workdir:      workdir,
				Stdin:        strings.NewReader(""),
				StreamWriter: stdout,
				Stderr:       stderr,
				Construct:    realAnthropic,
				ToolHook: func(_ context.Context, _ ToolCall) (ToolDecision, error) {
					return tt.decision, nil
				},
			})
			if o.Cause != CauseOK {
				t.Fatalf("Run() error = %v", o.Err)
			}
			if _, err := os.Stat(filepath.Join(workdir, "out.txt")); !errors.Is(err, os.ErrNotExist) {
				t.Errorf("unknown action created out.txt: Stat error = %v, want ErrNotExist", err)
			}
			tr := hookTestToolResult(t, mock)
			if !tr.IsError {
				t.Error("unknown action tool result IsError = false, want true")
			}
			if tr.Content != "tool call denied by host policy" {
				t.Errorf("unknown action tool result Content = %q, want tool call denied by host policy", tr.Content)
			}
			if tt.decision.Content != "" && strings.Contains(mock.Requests[1].Body, tt.decision.Content) {
				t.Errorf("unknown action leaked %q in second request", tt.decision.Content)
			}
		})
	}
}

func TestToolHookErrorDenies(t *testing.T) {
	for _, tt := range []struct {
		name string
		json bool
	}{
		{name: "text"},
		{name: "JSON", json: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			mock := testutil.NewMockLLMServer(t, []testutil.MockLLMResponse{
				testutil.AnthropicToolUseResponse("List directory", []testutil.MockToolCall{
					{ID: "tool_1", Name: "list_directory", Input: map[string]string{"path": "."}},
				}),
				testutil.AnthropicResponse("Done"),
			})
			setupTestEnv(t,
				"[providers.anthropic]\napi_key = \"fake-key\"\n",
				"test-agent",
				"name = \"test-agent\"\nmodel = \"anthropic/claude-sonnet-4-20250514\"\ntools = [\"list_directory\"]\n",
			)
			t.Setenv("AXE_ANTHROPIC_BASE_URL", mock.URL())
			stdout, stderr := newMockStdoutStderr()
			var streamWriter io.Writer = stdout
			if tt.json {
				streamWriter = nil // JSON runs have no stream writer
			}
			o := Run(context.Background(), Spec{
				AgentName:    "test-agent",
				Workdir:      t.TempDir(),
				Stdin:        strings.NewReader(""),
				StreamWriter: streamWriter,
				Stderr:       stderr,
				Construct:    realAnthropic,
				ToolHook: func(_ context.Context, _ ToolCall) (ToolDecision, error) {
					return ToolDecision{}, errors.New("secret-hook-detail-123")
				},
			})
			if o.Cause != CauseOK {
				t.Fatalf("Run() error = %v", o.Err)
			}
			tr := hookTestToolResult(t, mock)
			if !tr.IsError {
				t.Error("hook error tool result IsError = false, want true")
			}
			if tr.Content != "tool call denied by host policy" {
				t.Errorf("hook error tool result Content = %q, want tool call denied by host policy", tr.Content)
			}
			if strings.Contains(mock.Requests[1].Body, "secret-hook-detail-123") {
				t.Error("hook error leaked secret-hook-detail-123 in second request")
			}
			if strings.Contains(o.Text, "secret-hook-detail-123") {
				t.Error("hook error leaked secret-hook-detail-123 in result.Content")
			}
			// ToolCallDetails is adapter-owned and stays in pkg/runner; the
			// engine's untruncated call record is checked instead (addition).
			if tt.json {
				if len(o.Calls) != 1 {
					t.Fatalf("Calls len = %d, want 1", len(o.Calls))
				}
				if strings.Contains(o.Calls[0].Output, "secret-hook-detail-123") {
					t.Error("hook error leaked secret-hook-detail-123 in Calls output")
				}
			}
		})
	}
}

func TestToolHookPanicDenies(t *testing.T) {
	mock := testutil.NewMockLLMServer(t, []testutil.MockLLMResponse{
		testutil.AnthropicToolUseResponse("List directory", []testutil.MockToolCall{
			{ID: "tool_1", Name: "list_directory", Input: map[string]string{"path": "."}},
		}),
		testutil.AnthropicResponse("Done"),
	})
	setupTestEnv(t,
		"[providers.anthropic]\napi_key = \"fake-key\"\n",
		"test-agent",
		"name = \"test-agent\"\nmodel = \"anthropic/claude-sonnet-4-20250514\"\ntools = [\"list_directory\"]\n",
	)
	t.Setenv("AXE_ANTHROPIC_BASE_URL", mock.URL())
	stdout, stderr := newMockStdoutStderr()
	o := Run(context.Background(), Spec{
		AgentName:    "test-agent",
		Workdir:      t.TempDir(),
		Stdin:        strings.NewReader(""),
		StreamWriter: stdout,
		Stderr:       stderr,
		Construct:    realAnthropic,
		ToolHook: func(_ context.Context, _ ToolCall) (ToolDecision, error) {
			panic("secret-panic-456")
		},
	})
	if o.Cause != CauseOK {
		t.Fatalf("Run() cause = %q, error = %v, want ok and nil error", o.Cause, o.Err)
	}
	tr := hookTestToolResult(t, mock)
	if !tr.IsError {
		t.Error("hook panic tool result IsError = false, want true")
	}
	if tr.Content != "tool call denied by host policy" {
		t.Errorf("hook panic tool result Content = %q, want tool call denied by host policy", tr.Content)
	}
	if strings.Contains(mock.Requests[1].Body, "secret-panic-456") {
		t.Error("hook panic leaked secret-panic-456 in second request")
	}
	if strings.Contains(o.Text, "secret-panic-456") {
		t.Error("hook panic leaked secret-panic-456 in result.Content")
	}
}

func TestToolHookParallelTurn(t *testing.T) {
	workdir := t.TempDir()
	paths := []string{"a.txt", "b.txt", "c.txt"}
	prov := newScriptedProvider(
		&provider.Response{Content: "Write three files", Model: "claude-sonnet-4-20250514", StopReason: "tool_use", InputTokens: 10, OutputTokens: 5, ToolCalls: []provider.ToolCall{
			{ID: "tool_1", Name: "write_file", Arguments: map[string]string{"path": "a.txt", "content": "x"}},
			{ID: "tool_2", Name: "write_file", Arguments: map[string]string{"path": "b.txt", "content": "x"}},
			{ID: "tool_3", Name: "write_file", Arguments: map[string]string{"path": "c.txt", "content": "x"}},
		}},
		&provider.Response{Content: "Done", Model: "claude-sonnet-4-20250514", StopReason: "end_turn", InputTokens: 10, OutputTokens: 5},
	)
	setupTestEnv(t,
		"[providers.anthropic]\napi_key = \"fake-key\"\n",
		"test-agent",
		"name = \"test-agent\"\nmodel = \"anthropic/claude-sonnet-4-20250514\"\ntools = [\"write_file\"]\n",
	)
	var mu sync.Mutex
	var hookLog []string
	stdout, stderr := newMockStdoutStderr()
	o := Run(context.Background(), Spec{
		AgentName:    "test-agent",
		Workdir:      workdir,
		Stdin:        strings.NewReader(""),
		StreamWriter: stdout,
		Stderr:       stderr,
		Construct:    constructing(prov),
		ToolHook: func(_ context.Context, call ToolCall) (ToolDecision, error) {
			mu.Lock()
			defer mu.Unlock()
			hookLog = append(hookLog, call.ID)
			for _, path := range paths {
				if _, err := os.Stat(filepath.Join(workdir, path)); !errors.Is(err, os.ErrNotExist) {
					t.Errorf("hook %s observed %s before decision pass finished: Stat error = %v, want ErrNotExist", call.ID, path, err)
				}
			}
			return ToolDecision{Action: ToolAllow}, nil
		},
	})
	if o.Cause != CauseOK {
		t.Fatalf("Run() error = %v", o.Err)
	}
	mu.Lock()
	if got := strings.Join(hookLog, ","); got != "tool_1,tool_2,tool_3" {
		t.Errorf("hook log = %q, want tool_1,tool_2,tool_3", got)
	}
	mu.Unlock()
	for _, path := range paths {
		data, err := os.ReadFile(filepath.Join(workdir, path))
		if err != nil {
			t.Errorf("read %s: %v", path, err)
		} else if string(data) != "x" {
			t.Errorf("%s content = %q, want x", path, data)
		}
	}
	if o.ToolCalls != 3 {
		t.Errorf("ToolCalls = %d, want 3", o.ToolCalls)
	}
}

func TestToolHookCancelDuringDecision(t *testing.T) {
	workdir := t.TempDir()
	prov := newScriptedProvider(
		&provider.Response{Content: "Write two files", Model: "claude-sonnet-4-20250514", StopReason: "tool_use", InputTokens: 10, OutputTokens: 5, ToolCalls: []provider.ToolCall{
			{ID: "tool_1", Name: "write_file", Arguments: map[string]string{"path": "a.txt", "content": "x"}},
			{ID: "tool_2", Name: "write_file", Arguments: map[string]string{"path": "b.txt", "content": "x"}},
		}},
		&provider.Response{Content: "Done", Model: "claude-sonnet-4-20250514", StopReason: "end_turn", InputTokens: 10, OutputTokens: 5},
	)
	setupTestEnv(t,
		"[providers.anthropic]\napi_key = \"fake-key\"\n",
		"test-agent",
		"name = \"test-agent\"\nmodel = \"anthropic/claude-sonnet-4-20250514\"\ntools = [\"write_file\"]\n",
	)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var hookLog []string
	stdout, stderr := newMockStdoutStderr()
	o := Run(ctx, Spec{
		AgentName:    "test-agent",
		Workdir:      workdir,
		Stdin:        strings.NewReader(""),
		StreamWriter: stdout,
		Stderr:       stderr,
		Construct:    constructing(prov),
		ToolHook: func(_ context.Context, call ToolCall) (ToolDecision, error) {
			hookLog = append(hookLog, call.ID)
			if call.ID == "tool_1" {
				cancel()
			} else {
				t.Errorf("hook called for %s after cancellation", call.ID)
			}
			return ToolDecision{Action: ToolAllow}, nil
		},
	})
	if o.Cause == CauseOK {
		t.Error("Run() error = nil, want cancellation RuntimeError")
	}
	// The runner error type is adapter-owned; cause and Msg are additions.
	if o.Cause != CauseCancelled || o.Err == nil || o.Err.Msg != "tool hook: run canceled" {
		t.Errorf("Outcome = %q %v, want cancelled tool hook: run canceled", o.Cause, o.Err)
	}
	if !errors.Is(o.Err, context.Canceled) {
		t.Errorf("Run() error = %v, want errors.Is(context.Canceled)", o.Err)
	}
	if len(hookLog) != 1 || hookLog[0] != "tool_1" {
		t.Errorf("hook log = %v, want [tool_1]", hookLog)
	}
	for _, path := range []string{"a.txt", "b.txt"} {
		if _, err := os.Stat(filepath.Join(workdir, path)); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("canceled decision created %s: Stat error = %v, want ErrNotExist", path, err)
		}
	}
}
