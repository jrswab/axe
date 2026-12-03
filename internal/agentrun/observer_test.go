package agentrun

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jrswab/axe/internal/provider"
	"github.com/jrswab/axe/internal/testutil"
)

func TestToolObserverOrderAndArguments(t *testing.T) {
	for _, tt := range []struct {
		name       string
		sequential bool
		postJoin   bool
		arguments  bool
		mutate     bool
	}{
		{name: "1a", sequential: true},
		{name: "1b", postJoin: true},
		{name: "1c", arguments: true},
		{name: "1d", mutate: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			workdir := t.TempDir()
			calls := []testutil.MockToolCall{
				{ID: "tool_1", Name: "write_file", Input: map[string]string{"path": "a.txt", "content": "x"}},
				{ID: "tool_2", Name: "write_file", Input: map[string]string{"path": "b.txt", "content": "x"}},
				{ID: "tool_3", Name: "write_file", Input: map[string]string{"path": "c.txt", "content": "x"}},
			}
			mock := testutil.NewMockLLMServer(t, []testutil.MockLLMResponse{
				testutil.AnthropicToolUseResponse("Write three files", calls),
				testutil.AnthropicResponse("Done"),
			})
			agentTOML := "name = \"test-agent\"\nmodel = \"anthropic/claude-sonnet-4-20250514\"\ntools = [\"write_file\"]\n"
			if tt.sequential {
				agentTOML += "\n[sub_agents_config]\nparallel = false\n"
			}
			setupTestEnv(t, "[providers.anthropic]\napi_key = \"fake-key\"\n", "test-agent", agentTOML)
			t.Setenv("AXE_ANTHROPIC_BASE_URL", mock.URL())
			var events []ToolEvent
			stdout, stderr := newMockStdoutStderr()
			o := Run(context.Background(), Spec{
				AgentName:    "test-agent",
				Workdir:      workdir,
				Stdin:        strings.NewReader(""),
				StreamWriter: stdout,
				Stderr:       stderr,
				Construct:    realAnthropic,
				ToolObserver: func(_ context.Context, ev ToolEvent) {
					events = append(events, ev)
					if tt.postJoin {
						for _, call := range calls {
							if _, err := os.Stat(filepath.Join(workdir, call.Input["path"])); err != nil {
								t.Errorf("observer %s called before all files exist: %v", ev.CallID, err)
							}
						}
					}
					if tt.mutate {
						ev.Call.Arguments["injected"] = "observer mutation"
					}
				},
			})
			if o.Cause != CauseOK {
				t.Fatalf("Run() error = %v", o.Err)
			}
			if tt.mutate {
				if got := mock.RequestCount(); got != 2 {
					t.Fatalf("RequestCount = %d, want 2", got)
				}
				var req struct {
					Messages []struct {
						Role    string          `json:"role"`
						Content json.RawMessage `json:"content"`
					} `json:"messages"`
				}
				if err := json.Unmarshal([]byte(mock.Requests[1].Body), &req); err != nil {
					t.Fatalf("decode second request: %v", err)
				}
				var seen int
				for _, msg := range req.Messages {
					if msg.Role != "assistant" {
						continue
					}
					var blocks []struct {
						Type  string            `json:"type"`
						ID    string            `json:"id"`
						Input map[string]string `json:"input"`
					}
					if err := json.Unmarshal(msg.Content, &blocks); err != nil {
						t.Fatalf("decode assistant content: %v", err)
					}
					for _, block := range blocks {
						if block.Type != "tool_use" {
							continue
						}
						if seen >= len(calls) {
							t.Fatal("second request has extra tool_use blocks")
						}
						want := calls[seen]
						if block.ID != want.ID || !maps.Equal(block.Input, want.Input) {
							t.Errorf("history tool_use = %s %v, want %s %v", block.ID, block.Input, want.ID, want.Input)
						}
						seen++
					}
				}
				if seen != len(calls) {
					t.Errorf("history tool_use count = %d, want %d", seen, len(calls))
				}
				return
			}
			if len(events) != len(calls) {
				t.Fatalf("observer events = %d, want %d", len(events), len(calls))
			}
			for i, ev := range events {
				want := calls[i]
				if ev.CallID != want.ID || ev.Call.ID != want.ID || ev.Call.Name != want.Name {
					t.Errorf("event %d call = %+v, CallID = %q, want %s %s", i, ev.Call, ev.CallID, want.ID, want.Name)
				}
				if ev.Turn != 0 || ev.Action != ToolAllow || ev.IsError || ev.Duration < 0 {
					t.Errorf("event %d = %+v, want turn 0, allow, no error, non-negative duration", i, ev)
				}
				if tt.arguments && !maps.Equal(ev.Call.Arguments, want.Input) {
					t.Errorf("event %d arguments = %v, want %v", i, ev.Call.Arguments, want.Input)
				}
			}
		})
	}
}

func TestToolObserverFullContentLength(t *testing.T) {
	workdir := t.TempDir()
	if err := os.WriteFile(filepath.Join(workdir, "big.txt"), []byte(strings.Repeat("a", 4096)), 0644); err != nil {
		t.Fatal(err)
	}
	mock := testutil.NewMockLLMServer(t, []testutil.MockLLMResponse{
		testutil.AnthropicToolUseResponse("", []testutil.MockToolCall{
			{ID: "tool_1", Name: "read_file", Input: map[string]string{"path": "big.txt"}},
		}),
		testutil.AnthropicResponse("Done"),
	})
	setupTestEnv(t,
		"[providers.anthropic]\napi_key = \"fake-key\"\n",
		"test-agent",
		"name = \"test-agent\"\nmodel = \"anthropic/claude-sonnet-4-20250514\"\ntools = [\"read_file\"]\n",
	)
	t.Setenv("AXE_ANTHROPIC_BASE_URL", mock.URL())
	var events []ToolEvent
	stdout, stderr := newMockStdoutStderr()
	o := Run(context.Background(), Spec{
		AgentName:    "test-agent",
		Workdir:      workdir,
		Stdin:        strings.NewReader(""),
		StreamWriter: stdout,
		Stderr:       stderr,
		Construct:    realAnthropic,
		ToolObserver: func(_ context.Context, ev ToolEvent) {
			events = append(events, ev)
		},
	})
	if o.Cause != CauseOK {
		t.Fatalf("Run() cause = %q, error = %v, want ok and nil error", o.Cause, o.Err)
	}
	// ToolCallDetails is adapter-owned and stays in pkg/runner.
	wantLength := len(hookTestToolResult(t, mock).Content)
	if len(events) != 1 {
		t.Fatalf("observer events = %d, want 1", len(events))
	}
	if events[0].ContentLength <= 1024 {
		t.Errorf("ContentLength = %d, want > 1024", events[0].ContentLength)
	}
	if events[0].ContentLength != wantLength {
		t.Errorf("ContentLength = %d, want full tool result length %d", events[0].ContentLength, wantLength)
	}
}

func TestToolObserverNilUnchanged(t *testing.T) {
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
		t.Fatalf("Run() cause = %q, error = %v, want ok and nil error", o.Cause, o.Err)
	}
	if o.Text != "Done listing" || o.ToolCalls != 1 {
		t.Errorf("Result Content = %q, ToolCalls = %d, want Done listing, 1", o.Text, o.ToolCalls)
	}
	tr := hookTestToolResult(t, mock)
	if tr.CallID != "tool_1" || tr.IsError || tr.Content != "a.txt\nsub/" {
		t.Errorf("tool result = %+v, want tool_1, IsError false, Content %q", tr, "a.txt\nsub/")
	}
	// ToolCallDetails is adapter-owned and stays in pkg/runner.
}

func TestToolObserverActionDecisions(t *testing.T) {
	for _, tt := range []struct {
		name    string
		hook    ToolHook
		action  ToolAction
		isError bool
		content string
	}{
		{
			name: "a deny", action: ToolDeny, isError: true, content: "tool call denied by host policy",
			hook: func(_ context.Context, _ ToolCall) (ToolDecision, error) {
				return ToolDecision{Action: ToolDeny}, nil
			},
		},
		{
			name: "b stub", action: ToolStub, content: "stub text",
			hook: func(_ context.Context, _ ToolCall) (ToolDecision, error) {
				return ToolDecision{Action: ToolStub, Content: "stub text"}, nil
			},
		},
		{
			name: "c error", action: ToolDeny, isError: true, content: "tool call denied by host policy",
			hook: func(_ context.Context, _ ToolCall) (ToolDecision, error) {
				return ToolDecision{}, errors.New("secret-hook-detail-123")
			},
		},
		{
			name: "d bogus", action: ToolDeny, isError: true, content: "tool call denied by host policy",
			hook: func(_ context.Context, _ ToolCall) (ToolDecision, error) {
				return ToolDecision{Action: ToolAction("bogus"), Content: "host text"}, nil
			},
		},
		{
			name: "e panic", action: ToolDeny, isError: true, content: "tool call denied by host policy",
			hook: func(_ context.Context, _ ToolCall) (ToolDecision, error) {
				panic("secret-panic-456")
			},
		},
		{
			name: "f allow", action: ToolAllow,
			hook: func(_ context.Context, _ ToolCall) (ToolDecision, error) {
				return ToolDecision{Action: ToolAllow}, nil
			},
		},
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
			var events []ToolEvent
			stdout, stderr := newMockStdoutStderr()
			o := Run(context.Background(), Spec{
				AgentName:    "test-agent",
				Workdir:      workdir,
				Stdin:        strings.NewReader(""),
				StreamWriter: stdout,
				Stderr:       stderr,
				Construct:    realAnthropic,
				ToolHook:     tt.hook,
				ToolObserver: func(_ context.Context, ev ToolEvent) {
					events = append(events, ev)
				},
			})
			if o.Cause != CauseOK {
				t.Fatalf("Run() error = %v", o.Err)
			}
			tr := hookTestToolResult(t, mock)
			if tr.IsError != tt.isError {
				t.Errorf("tool result IsError = %v, want %v", tr.IsError, tt.isError)
			}
			if tt.action == ToolAllow {
				data, err := os.ReadFile(filepath.Join(workdir, "out.txt"))
				if err != nil || string(data) != "hi" {
					t.Errorf("out.txt = %q, error = %v, want hi and nil error", data, err)
				}
			} else {
				if _, err := os.Stat(filepath.Join(workdir, "out.txt")); !errors.Is(err, os.ErrNotExist) {
					t.Errorf("non-dispatched write created out.txt: Stat error = %v, want ErrNotExist", err)
				}
				if tr.Content != tt.content {
					t.Errorf("tool result Content = %q, want %q", tr.Content, tt.content)
				}
			}
			for _, secret := range []string{"secret-hook-detail-123", "secret-panic-456", "host text"} {
				if strings.Contains(fmt.Sprintf("%+v", events), secret) {
					t.Errorf("observer events leaked %q", secret)
				}
			}
			if len(events) != 1 {
				t.Fatalf("observer events = %d, want 1", len(events))
			}
			ev := events[0]
			if ev.Action != tt.action || ev.IsError != tt.isError {
				t.Errorf("event Action = %q, IsError = %v, want %q, %v", ev.Action, ev.IsError, tt.action, tt.isError)
			}
			if ev.CallID != "tool_1" || ev.Call.ID != "tool_1" || ev.Turn != 0 {
				t.Errorf("event = %+v, want tool_1 identity and turn 0", ev)
			}
			if ev.ContentLength != len(tr.Content) {
				t.Errorf("ContentLength = %d, want %d", ev.ContentLength, len(tr.Content))
			}
			if tt.action != ToolAllow && ev.Duration != 0 {
				t.Errorf("non-dispatched Duration = %v, want 0", ev.Duration)
			}
			if tt.action == ToolAllow && ev.Duration < 0 {
				t.Errorf("dispatched Duration = %v, want non-negative", ev.Duration)
			}
		})
	}
}

func TestToolObserverPanicLine(t *testing.T) {
	workdir := t.TempDir()
	mock := testutil.NewMockLLMServer(t, []testutil.MockLLMResponse{
		testutil.AnthropicToolUseResponse("List twice", []testutil.MockToolCall{
			{ID: "tool_1", Name: "list_directory", Input: map[string]string{"path": "."}},
			{ID: "tool_2", Name: "list_directory", Input: map[string]string{"path": "."}},
		}),
		testutil.AnthropicResponse("Done"),
	})
	setupTestEnv(t,
		"[providers.anthropic]\napi_key = \"fake-key\"\n",
		"test-agent",
		"name = \"test-agent\"\nmodel = \"anthropic/claude-sonnet-4-20250514\"\ntools = [\"list_directory\"]\n",
	)
	t.Setenv("AXE_ANTHROPIC_BASE_URL", mock.URL())
	var observed int
	stdout, stderr := newMockStdoutStderr()
	o := Run(context.Background(), Spec{
		AgentName:    "test-agent",
		Workdir:      workdir,
		Stdin:        strings.NewReader(""),
		StreamWriter: stdout,
		Stderr:       stderr,
		Construct:    realAnthropic,
		ToolObserver: func(_ context.Context, _ ToolEvent) {
			observed++
			if observed == 1 {
				panic("secret-observer-789")
			}
		},
	})
	if o.Cause != CauseOK {
		t.Fatalf("Run() cause = %q, error = %v, want ok and nil error", o.Cause, o.Err)
	}
	if observed != 2 {
		t.Errorf("observer calls = %d, want 2 even after panic", observed)
	}
	lines := strings.Split(stderr.String(), "\n")
	if len(lines) != 2 || lines[0] != "Warning: tool observer panicked" || lines[1] != "" {
		t.Errorf("stderr = %q, want exactly Warning: tool observer panicked followed by newline", stderr.String())
	}
	for _, secret := range []string{"secret-observer-789", "tool_1", "list_directory", ".", workdir} {
		if strings.Contains(stderr.String(), secret) {
			t.Errorf("observer panic stderr leaked %q", secret)
		}
	}
	if got := mock.RequestCount(); got != 2 {
		t.Fatalf("RequestCount = %d, want 2", got)
	}
	var req struct {
		Messages []struct {
			Role    string          `json:"role"`
			Content json.RawMessage `json:"content"`
		} `json:"messages"`
	}
	if err := json.Unmarshal([]byte(mock.Requests[1].Body), &req); err != nil {
		t.Fatalf("decode second request: %v", err)
	}
	if len(req.Messages) == 0 || req.Messages[len(req.Messages)-1].Role != "user" {
		t.Fatal("second request missing tool result message")
	}
	var blocks []struct {
		Type    string `json:"type"`
		CallID  string `json:"tool_use_id"`
		IsError *bool  `json:"is_error"`
	}
	if err := json.Unmarshal(req.Messages[len(req.Messages)-1].Content, &blocks); err != nil {
		t.Fatalf("decode tool result blocks: %v", err)
	}
	if len(blocks) != 2 {
		t.Fatalf("tool results = %d, want 2", len(blocks))
	}
	for i, block := range blocks {
		if block.Type != "tool_result" || block.CallID != fmt.Sprintf("tool_%d", i+1) || block.IsError == nil || *block.IsError {
			t.Errorf("tool result %d = %+v, want original identity and IsError false", i, block)
		}
	}
}

func TestToolObserverNilHookAllow(t *testing.T) {
	workdir := t.TempDir()
	if err := os.WriteFile(filepath.Join(workdir, "small.txt"), []byte("hi"), 0644); err != nil {
		t.Fatal(err)
	}
	prov := newScriptedProvider(
		&provider.Response{Content: "Read file", Model: "claude-sonnet-4-20250514", StopReason: "tool_use", InputTokens: 10, OutputTokens: 5, ToolCalls: []provider.ToolCall{
			{ID: "tool_1", Name: "read_file", Arguments: map[string]string{"path": "small.txt"}},
		}},
		&provider.Response{Content: "Done", Model: "claude-sonnet-4-20250514", StopReason: "end_turn", InputTokens: 10, OutputTokens: 5},
	)
	setupTestEnv(t,
		"[providers.anthropic]\napi_key = \"fake-key\"\n",
		"test-agent",
		"name = \"test-agent\"\nmodel = \"anthropic/claude-sonnet-4-20250514\"\ntools = [\"read_file\"]\n",
	)
	var events []ToolEvent
	stdout, stderr := newMockStdoutStderr()
	o := Run(context.Background(), Spec{
		AgentName:    "test-agent",
		Workdir:      workdir,
		Stdin:        strings.NewReader(""),
		StreamWriter: stdout,
		Stderr:       stderr,
		Construct:    constructing(prov),
		ToolObserver: func(_ context.Context, ev ToolEvent) {
			events = append(events, ev)
		},
	})
	if o.Cause != CauseOK {
		t.Fatalf("Run() error = %v", o.Err)
	}
	if len(events) != 1 {
		t.Fatalf("observer events = %d, want 1", len(events))
	}
	if events[0].Action != ToolAllow || events[0].IsError {
		t.Errorf("event = %+v, want ToolAllow and IsError false with nil hook", events[0])
	}
}

func TestToolObserverCancelDuringDecision(t *testing.T) {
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
	var observed int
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
		ToolObserver: func(_ context.Context, _ ToolEvent) {
			observed++
		},
	})
	// The runner error type and nil Result are adapter-owned; the cause is
	// asserted here (addition).
	if o.Cause != CauseCancelled || !errors.Is(o.Err, context.Canceled) {
		t.Errorf("Run() = %q %v, want cancelled cancellation", o.Cause, o.Err)
	}
	if len(hookLog) != 1 || hookLog[0] != "tool_1" {
		t.Errorf("hook log = %v, want [tool_1]", hookLog)
	}
	if observed != 0 {
		t.Errorf("observer calls = %d, want 0 for canceled decision pass", observed)
	}
	for _, path := range []string{"a.txt", "b.txt"} {
		if _, err := os.Stat(filepath.Join(workdir, path)); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("canceled decision created %s: Stat error = %v, want ErrNotExist", path, err)
		}
	}
}

func TestToolObserverDispatchCancel(t *testing.T) {
	workdir := t.TempDir()
	prov := newScriptedProvider(
		&provider.Response{Content: "Run two commands", Model: "claude-sonnet-4-20250514", StopReason: "tool_use", InputTokens: 10, OutputTokens: 5, ToolCalls: []provider.ToolCall{
			{ID: "tool_1", Name: "run_command", Arguments: map[string]string{"command": "touch m1 && exec sleep 30"}},
			{ID: "tool_2", Name: "run_command", Arguments: map[string]string{"command": "touch m2 && exec sleep 30"}},
		}},
	)
	setupTestEnv(t,
		"[providers.anthropic]\napi_key = \"fake-key\"\n",
		"test-agent",
		"name = \"test-agent\"\nmodel = \"anthropic/claude-sonnet-4-20250514\"\ntools = [\"run_command\"]\n",
	)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	markerWait := make(chan error, 1)
	go func() {
		defer cancel()
		timer := time.NewTimer(10 * time.Second)
		defer timer.Stop()
		ticker := time.NewTicker(10 * time.Millisecond)
		defer ticker.Stop()
		for {
			_, err1 := os.Stat(filepath.Join(workdir, "m1"))
			_, err2 := os.Stat(filepath.Join(workdir, "m2"))
			if err1 == nil && err2 == nil {
				markerWait <- nil
				return
			}
			select {
			case <-timer.C:
				markerWait <- fmt.Errorf("markers did not both appear within 10s: m1: %v, m2: %v", err1, err2)
				return
			case <-ticker.C:
			}
		}
	}()
	var events []ToolEvent
	stdout, stderr := newMockStdoutStderr()
	_ = Run(ctx, Spec{
		AgentName:    "test-agent",
		Workdir:      workdir,
		Stdin:        strings.NewReader(""),
		StreamWriter: stdout,
		Stderr:       stderr,
		Construct:    constructing(prov),
		ToolObserver: func(_ context.Context, ev ToolEvent) {
			events = append(events, ev)
		},
	})
	if err := <-markerWait; err != nil {
		t.Fatal(err)
	}
	if len(events) != 2 {
		t.Fatalf("observer events = %d, want 2 for dispatch cancellation", len(events))
	}
	for i, ev := range events {
		wantID := fmt.Sprintf("tool_%d", i+1)
		if ev.CallID != wantID || ev.Call.ID != wantID || ev.Action != ToolAllow || ev.Turn != 0 || !ev.IsError {
			t.Errorf("event %d = %+v, want %s, ToolAllow, turn 0, IsError true", i, ev, wantID)
		}
	}
}

func TestToolObserverDispatchError(t *testing.T) {
	mock := testutil.NewMockLLMServer(t, []testutil.MockLLMResponse{
		testutil.AnthropicToolUseResponse("Unknown tool", []testutil.MockToolCall{
			{ID: "tool_1", Name: "no_such_tool", Input: map[string]string{}},
		}),
		testutil.AnthropicResponse("Done"),
	})
	setupTestEnv(t,
		"[providers.anthropic]\napi_key = \"fake-key\"\n",
		"test-agent",
		"name = \"test-agent\"\nmodel = \"anthropic/claude-sonnet-4-20250514\"\ntools = [\"write_file\"]\n",
	)
	t.Setenv("AXE_ANTHROPIC_BASE_URL", mock.URL())
	var events []ToolEvent
	stdout, stderr := newMockStdoutStderr()
	o := Run(context.Background(), Spec{
		AgentName:    "test-agent",
		Workdir:      t.TempDir(),
		Stdin:        strings.NewReader(""),
		StreamWriter: stdout,
		Stderr:       stderr,
		Construct:    realAnthropic,
		ToolObserver: func(_ context.Context, ev ToolEvent) {
			events = append(events, ev)
		},
	})
	if o.Cause != CauseOK {
		t.Fatalf("Run() error = %v", o.Err)
	}
	tr := hookTestToolResult(t, mock)
	if !tr.IsError || tr.Content != `unknown tool "no_such_tool"` {
		t.Errorf("tool result = %+v, want unknown-tool error", tr)
	}
	if len(events) != 1 {
		t.Fatalf("observer events = %d, want 1 for dispatch error", len(events))
	}
	ev := events[0]
	if ev.Action != ToolAllow || !ev.IsError || ev.CallID != "tool_1" || ev.Call.ID != "tool_1" || ev.Call.Name != "no_such_tool" || ev.Turn != 0 {
		t.Errorf("event = %+v, want ToolAllow, IsError true, tool_1/no_such_tool, turn 0", ev)
	}
	if ev.ContentLength != len(tr.Content) {
		t.Errorf("ContentLength = %d, want error content length %d", ev.ContentLength, len(tr.Content))
	}
}
