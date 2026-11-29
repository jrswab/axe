package agentrun

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/jrswab/axe/internal/provider"
	"github.com/jrswab/axe/internal/testutil"
)

func TestRun_ConversationLoop_CacheTokensAccumulate(t *testing.T) {
	// First response: tool call with cache tokens
	// Second response: final text with different cache tokens
	prov := newScriptedProvider(
		&provider.Response{Content: "Let me list", Model: "claude-sonnet-4-20250514", StopReason: "tool_use", InputTokens: 20, OutputTokens: 10, CacheReadTokens: 15, CacheWriteTokens: 5, ToolCalls: []provider.ToolCall{
			{ID: "tool_1", Name: "list_directory", Arguments: map[string]string{"path": "."}},
		}},
		&provider.Response{Content: "Done", Model: "claude-sonnet-4-20250514", StopReason: "end_turn", InputTokens: 8, OutputTokens: 4, CacheReadTokens: 3, CacheWriteTokens: 1},
	)

	setupTestEnv(t,
		`[providers.anthropic]
api_key = "fake-key"
`,
		"test-agent",
		`name = "test-agent"
model = "anthropic/claude-sonnet-4-20250514"
tools = ["list_directory"]
`,
	)

	stdout, stderr := newMockStdoutStderr()

	spec := Spec{
		AgentName:    "test-agent",
		StreamWriter: stdout,
		Stderr:       stderr,
		Construct:    constructing(prov),
	}

	o := Run(context.Background(), spec)
	if o.Cause != CauseOK {
		t.Fatalf("Run() error = %v", o.Err)
	}

	if o.CacheReadTokens != 18 {
		t.Errorf("CacheReadTokens = %d, want 18 (15+3)", o.CacheReadTokens)
	}
	if o.CacheWriteTokens != 6 {
		t.Errorf("CacheWriteTokens = %d, want 6 (5+1)", o.CacheWriteTokens)
	}
}

func TestRun_ConversationLoop_OneToolCall(t *testing.T) {
	// First response: tool call for list_directory
	// Second response: final text
	prov := newScriptedProvider(
		&provider.Response{Content: "Let me list the directory", Model: "claude-sonnet-4-20250514", StopReason: "tool_use", InputTokens: 10, OutputTokens: 5, ToolCalls: []provider.ToolCall{
			{ID: "tool_1", Name: "list_directory", Arguments: map[string]string{"path": "."}},
		}},
		&provider.Response{Content: "Done listing", Model: "claude-sonnet-4-20250514", StopReason: "end_turn", InputTokens: 10, OutputTokens: 5},
	)

	setupTestEnv(t,
		`[providers.anthropic]
api_key = "fake-key"
`,
		"test-agent",
		`name = "test-agent"
model = "anthropic/claude-sonnet-4-20250514"
tools = ["list_directory"]
`,
	)

	stdout, stderr := newMockStdoutStderr()

	spec := Spec{
		AgentName:    "test-agent",
		StreamWriter: stdout,
		Stderr:       stderr,
		Construct:    constructing(prov),
	}

	o := Run(context.Background(), spec)
	if o.Cause != CauseOK {
		t.Fatalf("Run() error = %v", o.Err)
	}

	if o.Text != "Done listing" {
		t.Errorf("Content = %q, want %q", o.Text, "Done listing")
	}
	if o.ToolCalls != 1 {
		t.Errorf("ToolCalls = %d, want 1", o.ToolCalls)
	}
	if prov.RequestCount() != 2 {
		t.Errorf("RequestCount = %d, want 2", prov.RequestCount())
	}
}

func TestRun_BudgetTracking(t *testing.T) {
	prov := newScriptedProvider(&provider.Response{Content: "Within budget", Model: "claude-sonnet-4-20250514", StopReason: "end_turn", InputTokens: 8, OutputTokens: 7})

	setupTestEnv(t,
		`[providers.anthropic]
api_key = "fake-key"
`,
		"test-agent",
		`name = "test-agent"
model = "anthropic/claude-sonnet-4-20250514"

[budget]
max_tokens = 20
`,
	)

	stdout, stderr := newMockStdoutStderr()

	spec := Spec{
		AgentName:    "test-agent",
		StreamWriter: stdout,
		Stderr:       stderr,
		Construct:    constructing(prov),
	}

	o := Run(context.Background(), spec)
	if o.Cause != CauseOK {
		t.Fatalf("Run() error = %v", o.Err)
	}

	if o.Budget.Max != 20 {
		t.Errorf("Budget.Max = %d, want 20", o.Budget.Max)
	}
	if o.Budget.Used != 15 {
		t.Errorf("Budget.Used = %d, want 15", o.Budget.Used)
	}
	if o.Budget.Exceeded {
		t.Error("Budget.Exceeded = true, want false")
	}
}

func TestRun_PreBuiltMessages_ToolLoop(t *testing.T) {
	// Pre-built history: prior user + assistant tool call + tool result.
	// Then agent responds with another tool call, then final text.
	prov := newScriptedProvider(
		&provider.Response{Content: "Next tool", Model: "claude-sonnet-4-20250514", StopReason: "tool_use", InputTokens: 10, OutputTokens: 5, ToolCalls: []provider.ToolCall{
			{ID: "tool_2", Name: "list_directory", Arguments: map[string]string{"path": "."}},
		}},
		&provider.Response{Content: "All done", Model: "claude-sonnet-4-20250514", StopReason: "end_turn", InputTokens: 10, OutputTokens: 5},
	)

	setupTestEnv(t,
		`[providers.anthropic]
api_key = "fake-key"
`,
		"test-agent",
		`name = "test-agent"
model = "anthropic/claude-sonnet-4-20250514"
tools = ["list_directory"]
`,
	)

	stdout, stderr := newMockStdoutStderr()

	spec := Spec{
		AgentName:    "test-agent",
		StreamWriter: stdout,
		Stderr:       stderr,
		Messages: []provider.Message{
			{Role: "user", Content: "First turn"},
			{
				Role:    "assistant",
				Content: "Let me list",
				ToolCalls: []provider.ToolCall{
					{ID: "tool_1", Name: "list_directory", Arguments: map[string]string{"path": "/tmp"}},
				},
			},
			{
				Role: "tool",
				ToolResults: []provider.ToolResult{
					{CallID: "tool_1", Content: "a.txt\nb.txt"},
				},
			},
		},
		Construct: constructing(prov),
	}

	o := Run(context.Background(), spec)
	if o.Cause != CauseOK {
		t.Fatalf("Run() error = %v", o.Err)
	}
	if o.Text != "All done" {
		t.Errorf("Content = %q, want %q", o.Text, "All done")
	}
	if o.ToolCalls != 1 {
		t.Errorf("ToolCalls = %d, want 1", o.ToolCalls)
	}
}

func TestRun_MaxTurnsConfigured(t *testing.T) {
	responses := make([]any, 2)
	for i := range responses {
		responses[i] = &provider.Response{Content: "Tool call", Model: "claude-sonnet-4-20250514", StopReason: "tool_use", InputTokens: 10, OutputTokens: 5, ToolCalls: []provider.ToolCall{
			{ID: fmt.Sprintf("tool_%d", i), Name: "list_directory", Arguments: map[string]string{"path": "."}},
		}}
	}
	prov := newScriptedProvider(responses...)

	setupTestEnv(t,
		`[providers.anthropic]
api_key = "fake-key"
`,
		"test-agent",
		`name = "test-agent"
model = "anthropic/claude-sonnet-4-20250514"
max_turns = 2
tools = ["list_directory"]
`,
	)

	stdout, stderr := newMockStdoutStderr()
	spec := Spec{
		AgentName:    "test-agent",
		StreamWriter: stdout,
		Stderr:       stderr,
		Construct:    constructing(prov),
	}

	o := Run(context.Background(), spec)
	if o.Cause == CauseOK {
		t.Fatal("Run() expected error for configured max turns exceeded, got nil")
	}
	// Addition: the failure's cause and message.
	if o.Cause != CauseRuntime || o.Err == nil || o.Err.Msg != "agent exceeded maximum conversation turns (2)" {
		t.Errorf("Outcome = %q %v, want runtime agent exceeded maximum conversation turns (2)", o.Cause, o.Err)
	}
	if got := prov.RequestCount(); got != 2 {
		t.Errorf("RequestCount = %d, want 2", got)
	}
}

func TestRun_CacheUsageBoundaries(t *testing.T) {
	// R3/R5 and T4 preserve provider-reported own-run usage, not cache hits or
	// savings. Literal Messages fixtures follow the usage fields documented at
	// https://platform.claude.com/docs/en/api/messages and
	// https://platform.claude.com/docs/en/build-with-claude/prompt-caching
	// (contract research retrieved 2026-11-18). Final stream usage is authoritative;
	// message_start alone does not establish a completed turn's usage.
	normal := func(body string) testutil.MockLLMResponse {
		return testutil.MockLLMResponse{StatusCode: 200, Body: body}
	}
	sse := func(body string) testutil.MockLLMResponse {
		return testutil.MockLLMResponse{StatusCode: 200, ContentType: "text/event-stream", Body: body}
	}
	const normalTool = `{"id":"msg_tool","type":"message","role":"assistant","model":"claude-sonnet-4-20250514","content":[{"type":"tool_use","id":"list-usage","name":"list_directory","input":{"path":"."}}],"stop_reason":"tool_use","usage":{"input_tokens":20,"output_tokens":10,"cache_read_input_tokens":150,"cache_creation_input_tokens":50}}`
	const normalFinal = `{"id":"msg_final","type":"message","role":"assistant","model":"claude-sonnet-4-20250514","content":[{"type":"text","text":"Done"}],"stop_reason":"end_turn","usage":{"input_tokens":8,"output_tokens":4,"cache_read_input_tokens":30,"cache_creation_input_tokens":10}}`
	const streamTool = `event: message_start
 data: {"type":"message_start","message":{"id":"msg_tool","type":"message","role":"assistant","model":"claude-sonnet-4-20250514","content":[],"usage":{"input_tokens":20,"output_tokens":0,"cache_read_input_tokens":150,"cache_creation_input_tokens":50}}}

 event: content_block_start
 data: {"type":"content_block_start","index":0,"content_block":{"type":"tool_use","id":"list-usage","name":"list_directory","input":{}}}

 event: content_block_delta
 data: {"type":"content_block_delta","index":0,"delta":{"type":"input_json_delta","partial_json":"{\"path\":\".\"}"}}

 event: content_block_stop
 data: {"type":"content_block_stop","index":0}

 event: message_delta
 data: {"type":"message_delta","delta":{"stop_reason":"tool_use"},"usage":{"output_tokens":10}}

 event: message_stop
 data: {"type":"message_stop"}

`
	const streamStart = `event: message_start
 data: {"type":"message_start","message":{"id":"msg_final","type":"message","role":"assistant","model":"claude-sonnet-4-20250514","content":[],"usage":{"input_tokens":8,"output_tokens":0,"cache_read_input_tokens":30,"cache_creation_input_tokens":10}}}

`
	const streamText = `event: content_block_start
 data: {"type":"content_block_start","index":0,"content_block":{"type":"text","text":""}}

 event: content_block_delta
 data: {"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"Done"}}

 event: content_block_stop
 data: {"type":"content_block_stop","index":0}

`
	const streamDone = `event: message_delta
 data: {"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"output_tokens":4}}

`
	const streamStop = `event: message_stop
 data: {"type":"message_stop"}

`
	// Strip indentation from literal SSE lines, without synthesizing usage.
	streamWire := func(parts ...string) testutil.MockLLMResponse {
		return sse(strings.ReplaceAll(strings.Join(parts, ""), "\n ", "\n"))
	}
	tests := []struct {
		name                       string
		stream, tools              bool
		responses                  []testutil.MockLLMResponse
		input, output, read, write int
		stop                       string
		wantError                  bool
	}{
		{
			name: "normal_multiturn_own_usage_and_budget", tools: true,
			responses: []testutil.MockLLMResponse{normal(normalTool), normal(normalFinal)},
			input:     28, output: 14, read: 180, write: 60, stop: "end_turn",
		},
		{
			name: "stream_multiturn_own_usage_and_budget", stream: true, tools: true,
			responses: []testutil.MockLLMResponse{streamWire(streamTool), streamWire(streamStart, streamText, streamDone, streamStop)},
			input:     28, output: 14, read: 180, write: 60, stop: "end_turn",
		},
		{
			name:      "normal_usage_absent",
			responses: []testutil.MockLLMResponse{normal(`{"content":[{"type":"text","text":"Done"}],"stop_reason":"end_turn"}`)},
			stop:      "end_turn",
		},
		{
			name:      "normal_usage_zero",
			responses: []testutil.MockLLMResponse{normal(`{"content":[{"type":"text","text":"Done"}],"stop_reason":"end_turn","usage":{"input_tokens":0,"output_tokens":0,"cache_read_input_tokens":0,"cache_creation_input_tokens":0}}`)},
			stop:      "end_turn",
		},
		{
			name:      "normal_read_only_omits_write_key",
			responses: []testutil.MockLLMResponse{normal(`{"content":[{"type":"text","text":"Done"}],"stop_reason":"end_turn","usage":{"input_tokens":8,"output_tokens":4,"cache_read_input_tokens":30,"cache_creation_input_tokens":0}}`)},
			input:     8, output: 4, read: 30, stop: "end_turn",
		},
		{
			name:      "normal_write_only_omits_read_key",
			responses: []testutil.MockLLMResponse{normal(`{"content":[{"type":"text","text":"Done"}],"stop_reason":"end_turn","usage":{"input_tokens":8,"output_tokens":4,"cache_read_input_tokens":0,"cache_creation_input_tokens":10}}`)},
			input:     8, output: 4, write: 10, stop: "end_turn",
		},
		{
			name: "stream_usage_absent", stream: true,
			responses: []testutil.MockLLMResponse{streamWire(streamText, `event: message_delta
 data: {"type":"message_delta","delta":{"stop_reason":"end_turn"}}

`, streamStop)}, stop: "end_turn",
		},
		{
			name: "stream_usage_zero", stream: true,
			responses: []testutil.MockLLMResponse{streamWire(`event: message_start
 data: {"type":"message_start","message":{"usage":{"input_tokens":0,"output_tokens":0,"cache_read_input_tokens":0,"cache_creation_input_tokens":0}}}

`, streamText, `event: message_delta
 data: {"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"output_tokens":0}}

`, streamStop)}, stop: "end_turn",
		},
		{
			name: "stream_eof_before_final_usage_does_not_invent_counts", stream: true,
			responses: []testutil.MockLLMResponse{streamWire(streamStart, streamText)},
		},
		{
			name: "stream_eof_after_final_usage_preserves_observed_counts", stream: true,
			responses: []testutil.MockLLMResponse{streamWire(streamStart, streamText, streamDone)},
			input:     8, output: 4, read: 30, write: 10, stop: "end_turn",
		},
		{
			name: "stream_partial_error_returns_no_success_usage", stream: true,
			responses: []testutil.MockLLMResponse{streamWire(streamStart, streamText, `event: error
 data: {"type":"error","error":{"type":"api_error","message":"usage fixture interrupted"}}

`)}, wantError: true,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Arrange: no live credentials, filesystem context, or provider traffic.
			toolConfig := ""
			if tt.tools {
				toolConfig = "tools = [\"list_directory\"]\n"
			}
			setupTestEnv(t, "[providers.anthropic]\napi_key = \"local-test-key\"\n", "cache-usage",
				"name = \"cache-usage\"\nmodel = \"anthropic/claude-sonnet-4-20250514\"\n"+toolConfig+"[budget]\nmax_tokens = 43\n")
			t.Setenv("XDG_DATA_HOME", t.TempDir())
			t.Setenv("XDG_CACHE_HOME", t.TempDir())
			t.Setenv("ANTHROPIC_API_KEY", "local-test-key")
			server := testutil.NewMockLLMServer(t, tt.responses)
			t.Setenv("AXE_ANTHROPIC_BASE_URL", server.URL())
			_, stderr := newMockStdoutStderr()
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()

			// Act: the real provider, built through Spec.Construct, consumes
			// literal HTTP/SSE responses. JSON output means no stream writer.
			o := Run(ctx, Spec{
				AgentName: "cache-usage", Workdir: t.TempDir(), Prompt: "Inspect then finish.",
				Stdin: strings.NewReader(""), Stderr: stderr, Stream: tt.stream,
				Construct: realAnthropic,
			})

			// Assert: EOF is not universally an error, while an explicit stream
			// error must not become a successful result with fabricated usage.
			if got := server.RequestCount(); got != len(tt.responses) {
				t.Errorf("requests = %d, want %d (no replay)", got, len(tt.responses))
			}
			if tt.wantError {
				// The error text, nil Result and empty stdout are adapter-owned
				// and stay in pkg/runner; the cause is asserted here (addition).
				if o.Cause != CauseRuntime || o.Err == nil || !strings.Contains(o.Err.Error(), "usage fixture interrupted") {
					t.Fatalf("Outcome = %q %v, want runtime with original stream error", o.Cause, o.Err)
				}
				return
			}
			if o.Cause != CauseOK {
				t.Fatalf("Run() error = %v; stderr = %s", o.Err, stderr)
			}
			if o.Text != "Done" || o.StopReason != tt.stop {
				t.Errorf("content/stop = %q/%q, want Done/%q", o.Text, o.StopReason, tt.stop)
			}
			if o.InputTokens != tt.input || o.OutputTokens != tt.output || o.CacheReadTokens != tt.read || o.CacheWriteTokens != tt.write {
				t.Errorf("usage input/output/read/write = %d/%d/%d/%d, want %d/%d/%d/%d", o.InputTokens, o.OutputTokens, o.CacheReadTokens, o.CacheWriteTokens, tt.input, tt.output, tt.read, tt.write)
			}
			// The two-turn fixture reports 240 cache tokens but only 42 budget
			// tokens: a 43-token budget must still allow both turns to finish.
			if o.Budget != (BudgetState{Max: 43, Used: tt.input + tt.output}) {
				t.Errorf("budget = %+v, want only reported input+output, max 43, not exceeded", o.Budget)
			}
			wantTools := 0
			if tt.tools {
				wantTools = 1
			}
			if o.ToolCalls != wantTools {
				t.Errorf("ToolCalls = %d, want %d", o.ToolCalls, wantTools)
			}
		})
	}
	// Nested own-run counters/Outcome privacy and independent choices are
	// preserved separately by unchanged TestRun_IndependentCacheChoices.
}

func TestRun_ParallelToolExecution(t *testing.T) {
	// Single response with two tool calls, then final text
	prov := newScriptedProvider(
		&provider.Response{Content: "Let me list two directories", Model: "claude-sonnet-4-20250514", StopReason: "tool_use", InputTokens: 10, OutputTokens: 5, ToolCalls: []provider.ToolCall{
			{ID: "tool_1", Name: "list_directory", Arguments: map[string]string{"path": "."}},
			{ID: "tool_2", Name: "list_directory", Arguments: map[string]string{"path": "."}},
		}},
		&provider.Response{Content: "Done with both", Model: "claude-sonnet-4-20250514", StopReason: "end_turn", InputTokens: 10, OutputTokens: 5},
	)

	setupTestEnv(t,
		`[providers.anthropic]
api_key = "fake-key"
`,
		"test-agent",
		`name = "test-agent"
model = "anthropic/claude-sonnet-4-20250514"
tools = ["list_directory"]
`,
	)

	stdout, stderr := newMockStdoutStderr()

	spec := Spec{
		AgentName:    "test-agent",
		StreamWriter: stdout,
		Stderr:       stderr,
		Construct:    constructing(prov),
	}

	o := Run(context.Background(), spec)
	if o.Cause != CauseOK {
		t.Fatalf("Run() error = %v", o.Err)
	}

	if o.Text != "Done with both" {
		t.Errorf("Content = %q, want %q", o.Text, "Done with both")
	}
	if o.ToolCalls != 2 {
		t.Errorf("ToolCalls = %d, want 2", o.ToolCalls)
	}
	if prov.RequestCount() != 2 {
		t.Errorf("RequestCount = %d, want 2", prov.RequestCount())
	}
}

func TestRun_SequentialToolExecution(t *testing.T) {
	// Single response with two tool calls, but parallel = false
	prov := newScriptedProvider(
		&provider.Response{Content: "Let me list sequentially", Model: "claude-sonnet-4-20250514", StopReason: "tool_use", InputTokens: 10, OutputTokens: 5, ToolCalls: []provider.ToolCall{
			{ID: "tool_1", Name: "list_directory", Arguments: map[string]string{"path": "."}},
			{ID: "tool_2", Name: "list_directory", Arguments: map[string]string{"path": "."}},
		}},
		&provider.Response{Content: "Done sequentially", Model: "claude-sonnet-4-20250514", StopReason: "end_turn", InputTokens: 10, OutputTokens: 5},
	)

	setupTestEnv(t,
		`[providers.anthropic]
api_key = "fake-key"
`,
		"test-agent",
		`name = "test-agent"
model = "anthropic/claude-sonnet-4-20250514"
tools = ["list_directory"]

[sub_agents_config]
parallel = false
`,
	)

	stdout, stderr := newMockStdoutStderr()

	spec := Spec{
		AgentName:    "test-agent",
		StreamWriter: stdout,
		Stderr:       stderr,
		Construct:    constructing(prov),
	}

	o := Run(context.Background(), spec)
	if o.Cause != CauseOK {
		t.Fatalf("Run() error = %v", o.Err)
	}

	if o.Text != "Done sequentially" {
		t.Errorf("Content = %q, want %q", o.Text, "Done sequentially")
	}
	if o.ToolCalls != 2 {
		t.Errorf("ToolCalls = %d, want 2", o.ToolCalls)
	}
	if prov.RequestCount() != 2 {
		t.Errorf("RequestCount = %d, want 2", prov.RequestCount())
	}
}
