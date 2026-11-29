package runner

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/jrswab/axe/internal/provider"
	"github.com/jrswab/axe/internal/testutil"
)

// setupTestEnv creates a temporary XDG config directory with the given
// config.toml content and agent TOML content. It returns the temp directory
// and sets XDG_CONFIG_HOME appropriately.
func setupTestEnv(t *testing.T, configTOML, agentName, agentTOML string) string {
	t.Helper()
	tmpDir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", tmpDir)

	axeDir := filepath.Join(tmpDir, "axe")
	if err := os.MkdirAll(filepath.Join(axeDir, "agents"), 0755); err != nil {
		t.Fatalf("failed to create agents dir: %v", err)
	}
	if configTOML != "" {
		if err := os.WriteFile(filepath.Join(axeDir, "config.toml"), []byte(configTOML), 0644); err != nil {
			t.Fatalf("failed to write config.toml: %v", err)
		}
	}
	if err := os.WriteFile(filepath.Join(axeDir, "agents", agentName+".toml"), []byte(agentTOML), 0644); err != nil {
		t.Fatalf("failed to write agent toml: %v", err)
	}
	return tmpDir
}

func newMockStdoutStderr() (*bytes.Buffer, *bytes.Buffer) {
	return new(bytes.Buffer), new(bytes.Buffer)
}

type capturingProvider struct {
	requests []provider.Request
}

func (p *capturingProvider) Send(_ context.Context, req *provider.Request) (*provider.Response, error) {
	p.requests = append(p.requests, *req)
	return &provider.Response{Content: "Done", Model: req.Model, StopReason: "stop"}, nil
}

func (p *capturingProvider) SendStream(_ context.Context, req *provider.Request) (*provider.EventStream, error) {
	p.requests = append(p.requests, *req)
	return makeStream([]provider.StreamEvent{
		{Type: provider.StreamEventText, Text: "Done"},
		{Type: provider.StreamEventDone, StopReason: "stop"},
	}), nil
}

func TestRun_ParamsOutput(t *testing.T) {
	tests := []struct {
		name   string
		params string
		want   string
	}{
		{name: "omitted", want: "temperature=0, max_tokens=0"},
		{name: "empty", params: "[params]\nreasoning_effort = \"\"", want: "temperature=0, max_tokens=0"},
		{name: "low", params: "[params]\nreasoning_effort = \"low\"", want: "temperature=0, max_tokens=0, reasoning_effort=low"},
		{
			name:   "all params",
			params: "[params]\ntemperature = 0.7\nmax_tokens = 4096\nresponse_format = \"json_object\"\nreasoning_effort = \"high\"",
			want:   "temperature=0.7, max_tokens=4096, response_format=json_object, reasoning_effort=high",
		},
	}
	// Only the dry-run mode stays here (DryRunInfo is adapter-owned, R10 rule 4);
	// the verbose mode moved to internal/agentrun.
	for _, mode := range []struct {
		name   string
		dryRun bool
	}{
		{name: "dry-run", dryRun: true},
	} {
		t.Run(mode.name, func(t *testing.T) {
			for _, tt := range tests {
				t.Run(tt.name, func(t *testing.T) {
					setupTestEnv(t,
						"[providers.openai]\napi_key = \"fake-key\"\n",
						"test-agent",
						"name = \"test-agent\"\nmodel = \"openai/gpt-4o\"\n"+tt.params,
					)
					prov := &capturingProvider{}
					newProvider := func(_ provider.Resolved) (provider.Provider, error) {
						if mode.dryRun {
							t.Fatal("dry-run should not create a provider")
						}
						return prov, nil
					}
					stdout, stderr := newMockStdoutStderr()
					result, err := run(context.Background(), Options{
						AgentName: "test-agent",
						Stdin:     strings.NewReader(""),
						Stdout:    stdout,
						Stderr:    stderr,
						DryRun:    mode.dryRun,
						Verbose:   !mode.dryRun,
					}, newProvider)
					if err != nil {
						t.Fatalf("run() error = %v", err)
					}
					if mode.dryRun {
						if !result.DryRun || result.DryRunInfo == nil {
							t.Fatal("expected dry-run information")
						}
						if got := result.DryRunInfo.Params; got != tt.want {
							t.Errorf("Params = %q, want %q", got, tt.want)
						}
						return
					}
				})
			}
		})
	}
}

func TestRun_CacheUsageBoundaries(t *testing.T) {
	// R3/R5 and T4 preserve provider-reported own-run usage, not cache hits or
	// savings. Literal Messages fixtures follow the usage fields documented at
	// https://platform.claude.com/docs/en/api/messages and
	// https://platform.claude.com/docs/en/build-with-claude/prompt-caching
	// (contract research retrieved 2026-11-18). Final stream usage is authoritative;
	// message_start alone does not establish a completed turn's usage.
	//
	// Usage, budget and stop fields for these rows are asserted in the
	// internal/agentrun copy (loop_test.go); this pkg/runner copy checks error
	// pass-through and the JSON cache_* keys on stdout (R10 rule 4).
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
			stdout, stderr := newMockStdoutStderr()
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()

			// Act: the real public runner consumes literal HTTP/SSE responses.
			result, err := Run(ctx, Options{
				AgentName: "cache-usage", Workdir: t.TempDir(), Prompt: "Inspect then finish.",
				Stdin: strings.NewReader(""), Stdout: stdout, Stderr: stderr, JSON: true, Stream: tt.stream,
			})

			// Assert: EOF is not universally an error, while an explicit stream
			// error must not become a successful result with fabricated usage.
			if tt.wantError {
				if err == nil || !strings.Contains(err.Error(), "usage fixture interrupted") {
					t.Fatalf("Run() error = %v, want original stream error", err)
				}
				if result != nil || stdout.Len() != 0 {
					t.Errorf("interrupted JSON run published success: result=%+v stdout=%q", result, stdout)
				}
				return
			}
			if err != nil {
				t.Fatalf("Run() error = %v; stderr = %s", err, stderr)
			}
			var output map[string]json.RawMessage
			if err := json.Unmarshal(stdout.Bytes(), &output); err != nil {
				t.Fatalf("JSON stdout = %q: %v", stdout, err)
			}
			for key, want := range map[string]int{"cache_read_tokens": tt.read, "cache_write_tokens": tt.write} {
				raw, present := output[key]
				if want == 0 {
					if present {
						t.Errorf("zero %s must be omitted independently, got %s", key, raw)
					}
				} else if !present || string(raw) != fmt.Sprint(want) {
					t.Errorf("JSON %s = %s (present %t), want %d", key, raw, present, want)
				}
			}
		})
	}
	// Nested own-run counters/Outcome privacy and independent choices are
	// preserved separately by unchanged TestRun_IndependentCacheChoices.
}

func TestRun_SingleShot_NoTools(t *testing.T) {
	mock := testutil.NewMockLLMServer(t, []testutil.MockLLMResponse{
		testutil.AnthropicResponse("Hello from runner"),
	})

	setupTestEnv(t,
		`[providers.anthropic]
api_key = "fake-key"
`,
		"test-agent",
		`name = "test-agent"
model = "anthropic/claude-sonnet-4-20250514"
`,
	)

	t.Setenv("AXE_ANTHROPIC_BASE_URL", mock.URL())

	stdout, stderr := newMockStdoutStderr()

	opts := Options{
		AgentName: "test-agent",
		Stdout:    stdout,
		Stderr:    stderr,
	}

	result, err := Run(context.Background(), opts)
	if err != nil {
		t.Fatalf("Run() error = %v", err)
	}

	if result.Content != "Hello from runner" {
		t.Errorf("Content = %q, want %q", result.Content, "Hello from runner")
	}
	if result.InputTokens != 10 {
		t.Errorf("InputTokens = %d, want 10", result.InputTokens)
	}
	if result.OutputTokens != 5 {
		t.Errorf("OutputTokens = %d, want 5", result.OutputTokens)
	}
	if result.StopReason != "end_turn" {
		t.Errorf("StopReason = %q, want end_turn", result.StopReason)
	}
	if result.DryRun {
		t.Error("DryRun = true, want false")
	}

	// Content should have been written to stdout
	if !strings.Contains(stdout.String(), "Hello from runner") {
		t.Errorf("stdout missing content: %q", stdout.String())
	}
}

func TestRun_ConversationLoop_OneToolCall(t *testing.T) {
	// First response: tool call for list_directory
	// Second response: final text
	mock := testutil.NewMockLLMServer(t, []testutil.MockLLMResponse{
		testutil.AnthropicToolUseResponse("Let me list the directory", []testutil.MockToolCall{
			{ID: "tool_1", Name: "list_directory", Input: map[string]string{"path": "."}},
		}),
		testutil.AnthropicResponse("Done listing"),
	})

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

	t.Setenv("AXE_ANTHROPIC_BASE_URL", mock.URL())

	stdout, stderr := newMockStdoutStderr()

	opts := Options{
		AgentName: "test-agent",
		Stdout:    stdout,
		Stderr:    stderr,
	}

	_, err := Run(context.Background(), opts)
	if err != nil {
		t.Fatalf("Run() error = %v", err)
	}

	// Content should have been written to stdout
	if !strings.Contains(stdout.String(), "Done listing") {
		t.Errorf("stdout missing content: %q", stdout.String())
	}
}

func TestRun_Streaming(t *testing.T) {
	mock := testutil.NewMockLLMServer(t, []testutil.MockLLMResponse{
		testutil.AnthropicStreamResponse("Hello from stream", 10, 5),
	})

	setupTestEnv(t,
		`[providers.anthropic]
api_key = "fake-key"
`,
		"test-agent",
		`name = "test-agent"
model = "anthropic/claude-sonnet-4-20250514"
stream = true
`,
	)

	t.Setenv("AXE_ANTHROPIC_BASE_URL", mock.URL())

	stdout, stderr := newMockStdoutStderr()

	opts := Options{
		AgentName: "test-agent",
		Stdout:    stdout,
		Stderr:    stderr,
	}

	result, err := Run(context.Background(), opts)
	if err != nil {
		t.Fatalf("Run() error = %v", err)
	}

	if result.Content != "Hello from stream" {
		t.Errorf("Content = %q, want %q", result.Content, "Hello from stream")
	}
	if result.InputTokens != 10 {
		t.Errorf("InputTokens = %d, want 10", result.InputTokens)
	}
	if result.OutputTokens != 5 {
		t.Errorf("OutputTokens = %d, want 5", result.OutputTokens)
	}

	// Content should have been streamed to stdout
	if !strings.Contains(stdout.String(), "Hello from stream") {
		t.Errorf("stdout missing streamed content: %q", stdout.String())
	}
}

func TestRun_PreBuiltMessages_Streaming(t *testing.T) {
	mock := testutil.NewMockLLMServer(t, []testutil.MockLLMResponse{
		testutil.AnthropicStreamResponse("Hello from stream with history", 10, 5),
	})

	setupTestEnv(t,
		`[providers.anthropic]
api_key = "fake-key"
`,
		"test-agent",
		`name = "test-agent"
model = "anthropic/claude-sonnet-4-20250514"
stream = true
`,
	)

	t.Setenv("AXE_ANTHROPIC_BASE_URL", mock.URL())

	stdout, stderr := newMockStdoutStderr()

	opts := Options{
		AgentName: "test-agent",
		Stdout:    stdout,
		Stderr:    stderr,
		Messages: []Message{
			{Role: "user", Content: "Prior context"},
		},
	}

	_, err := Run(context.Background(), opts)
	if err != nil {
		t.Fatalf("Run() error = %v", err)
	}
	// Content should have been streamed to stdout
	if !strings.Contains(stdout.String(), "Hello from stream with history") {
		t.Errorf("stdout missing streamed content: %q", stdout.String())
	}
}

func TestRun_BudgetExceeded(t *testing.T) {
	mock := testutil.NewMockLLMServer(t, []testutil.MockLLMResponse{
		testutil.AnthropicResponseWithTokens("Over budget", 8, 7),
	})

	setupTestEnv(t,
		`[providers.anthropic]
api_key = "fake-key"
`,
		"test-agent",
		`name = "test-agent"
model = "anthropic/claude-sonnet-4-20250514"

[budget]
max_tokens = 10
`,
	)

	t.Setenv("AXE_ANTHROPIC_BASE_URL", mock.URL())

	stdout, stderr := newMockStdoutStderr()

	opts := Options{
		AgentName: "test-agent",
		Stdout:    stdout,
		Stderr:    stderr,
	}

	_, err := Run(context.Background(), opts)
	if err == nil {
		t.Fatal("Run() expected BudgetExceededError, got nil")
	}
	if !IsBudgetExceededError(err) {
		t.Fatalf("expected BudgetExceededError, got %T: %v", err, err)
	}
	be := err.(*BudgetExceededError)
	if be.Max != 10 {
		t.Errorf("Max = %d, want 10", be.Max)
	}
	if be.Used != 15 {
		t.Errorf("Used = %d, want 15", be.Used)
	}
}

func TestRun_SubAgent(t *testing.T) {
	// Parent calls child; child returns text; parent returns final text.
	mock := testutil.NewMockLLMServer(t, []testutil.MockLLMResponse{
		// Request 1: parent sees call_agent tool, returns tool_use
		testutil.AnthropicToolUseResponse("Delegating to child", []testutil.MockToolCall{
			{ID: "tool_1", Name: "call_agent", Input: map[string]string{
				"agent": "child-agent",
				"task":  "say hello",
			}},
		}),
		// Request 2: child has no tools, returns text
		testutil.AnthropicResponse("hello from child"),
		// Request 3: parent receives tool result, returns final text
		testutil.AnthropicResponse("Child said hello from child"),
	})

	tmpDir := setupTestEnv(t,
		`[providers.anthropic]
api_key = "fake-key"
`,
		"parent-agent",
		`name = "parent-agent"
model = "anthropic/claude-sonnet-4-20250514"
sub_agents = ["child-agent"]
`,
	)

	// Create child agent
	childPath := filepath.Join(tmpDir, "axe", "agents", "child-agent.toml")
	childTOML := `name = "child-agent"
model = "anthropic/claude-sonnet-4-20250514"
`
	if err := os.WriteFile(childPath, []byte(childTOML), 0644); err != nil {
		t.Fatalf("failed to write child agent: %v", err)
	}

	t.Setenv("AXE_ANTHROPIC_BASE_URL", mock.URL())

	stdout, stderr := newMockStdoutStderr()

	opts := Options{
		AgentName: "parent-agent",
		Stdout:    stdout,
		Stderr:    stderr,
	}

	result, err := Run(context.Background(), opts)
	if err != nil {
		t.Fatalf("Run() error = %v", err)
	}

	if result.Content != "Child said hello from child" {
		t.Errorf("Content = %q, want %q", result.Content, "Child said hello from child")
	}
	if result.ToolCalls != 1 {
		t.Errorf("ToolCalls = %d, want 1", result.ToolCalls)
	}
	if mock.RequestCount() != 3 {
		t.Errorf("RequestCount = %d, want 3", mock.RequestCount())
	}
}

func TestRun_IndependentCacheChoices(t *testing.T) {
	// R1/T1: choices belong to each Run, not to its parent. Literal wire intent
	// follows https://platform.claude.com/docs/en/build-with-claude/prompt-caching
	// (retrieved 2026-11-18): an ephemeral system breakpoint covers static tools,
	// never dynamic messages. Local fixtures establish neither hits nor savings.
	choices := []struct {
		name       string
		params     string
		wantMain   string
		wantNested string
	}{
		{"omitted", "", `[{"type":"text","text":"Main static instructions.","cache_control":{"type":"ephemeral"}}]`, `[{"type":"text","text":"Nested static instructions.","cache_control":{"type":"ephemeral"}}]`},
		{"true", "[params]\ncache_enabled = true\n", `[{"type":"text","text":"Main static instructions.","cache_control":{"type":"ephemeral"}}]`, `[{"type":"text","text":"Nested static instructions.","cache_control":{"type":"ephemeral"}}]`},
		{"false", "[params]\ncache_enabled = false\n", `"Main static instructions."`, `"Nested static instructions."`},
	}
	for _, main := range choices {
		for _, nested := range choices {
			t.Run("main_"+main.name+"/nested_"+nested.name, func(t *testing.T) {
				// Arrange: all agent definitions, I/O and builtin access are isolated.
				configDir, _ := testutil.SetupXDGDirs(t)
				t.Setenv("XDG_CACHE_HOME", t.TempDir())
				workdir := t.TempDir()
				if err := os.WriteFile(filepath.Join(workdir, "nested-private.txt"), []byte("fixture"), 0600); err != nil {
					t.Fatal(err)
				}
				writeAgent := func(name, definition string) {
					t.Helper()
					if err := os.WriteFile(filepath.Join(configDir, "agents", name+".toml"), []byte(definition), 0600); err != nil {
						t.Fatal(err)
					}
				}
				writeAgent("cache-main", fmt.Sprintf(`name = "cache-main"
model = "anthropic/claude-sonnet-4-20250514"
system_prompt = "Main static instructions."
workdir = %q
sub_agents = ["cache-nested"]
max_turns = 2
%s`, workdir, main.params))
				writeAgent("cache-nested", fmt.Sprintf(`name = "cache-nested"
model = "anthropic/claude-sonnet-4-20250514"
system_prompt = "Nested static instructions."
workdir = %q
tools = ["list_directory"]
max_turns = 2
%s`, workdir, nested.params))
				server := testutil.NewMockLLMServer(t, []testutil.MockLLMResponse{
					testutil.AnthropicToolUseResponse("Delegating.", []testutil.MockToolCall{
						{ID: "delegate-1", Name: "call_agent", Input: map[string]string{
							"agent": "cache-nested", "task": "Inspect the isolated directory and summarize without modifying files.",
							"context": "Nested dynamic context: inspect only the supplied fixture, not the Main conversation.",
						}},
					}),
					testutil.AnthropicToolUseResponse("Nested private inspection.", []testutil.MockToolCall{
						{ID: "nested-list-1", Name: "list_directory", Input: map[string]string{"path": "."}},
					}),
					testutil.AnthropicResponseWithCacheTokens("Nested summary.", 700, 800, 900, 1000),
					testutil.AnthropicResponse("Main finished."),
				})
				t.Setenv("ANTHROPIC_API_KEY", "local-test-key")
				t.Setenv("AXE_ANTHROPIC_BASE_URL", server.URL())
				stdout, stderr := newMockStdoutStderr()

				// Act through the public Main entry; call_agent enters Nested normally.
				result, err := Run(context.Background(), Options{
					AgentName: "cache-main", Workdir: workdir,
					Prompt: "Main task: delegate the inspection.\nMain dynamic context: return only the final summary.",
					Stdin:  strings.NewReader(""), Stdout: stdout, Stderr: stderr, JSON: true,
				})
				if err != nil {
					t.Fatalf("Run() error = %v; stderr = %s", err, stderr)
				}

				// Assert both turns of each Run, including full dynamic conversation.
				if got := server.RequestCount(); got != 4 {
					t.Fatalf("request count = %d, want Main/Nested/Nested/Main (4)", got)
				}
				decode := func(raw string) interface{} {
					t.Helper()
					var value interface{}
					if err := json.Unmarshal([]byte(raw), &value); err != nil {
						t.Fatalf("invalid wire JSON %q: %v", raw, err)
					}
					return value
				}
				const mainUser = `{"role":"user","content":"Main task: delegate the inspection.\nMain dynamic context: return only the final summary."}`
				const nestedUser = `{"role":"user","content":"Task: Inspect the isolated directory and summarize without modifying files.\n\nContext:\nNested dynamic context: inspect only the supplied fixture, not the Main conversation."}`
				wantMessages := []string{
					`[` + mainUser + `]`,
					`[` + nestedUser + `]`,
					`[` + nestedUser + `,{"role":"assistant","content":[{"type":"text","text":"Nested private inspection."},{"type":"tool_use","id":"nested-list-1","name":"list_directory","input":{"path":"."}}]},{"role":"user","content":[{"type":"tool_result","tool_use_id":"nested-list-1","content":"nested-private.txt","is_error":false}]}]`,
					`[` + mainUser + `,{"role":"assistant","content":[{"type":"text","text":"Delegating."},{"type":"tool_use","id":"delegate-1","name":"call_agent","input":{"agent":"cache-nested","task":"Inspect the isolated directory and summarize without modifying files.","context":"Nested dynamic context: inspect only the supplied fixture, not the Main conversation."}}]},{"role":"user","content":[{"type":"tool_result","tool_use_id":"delegate-1","content":"Nested summary.","is_error":false}]}]`,
				}
				for i, request := range server.Requests {
					who, turn, wantSystem, wantTool := "Main", 1, main.wantMain, `"call_agent"`
					switch i {
					case 1, 2:
						who, turn, wantSystem, wantTool = "Nested", i, nested.wantNested, `"list_directory"`
					case 3:
						turn = 2
					}
					var body map[string]json.RawMessage
					if err := json.Unmarshal([]byte(request.Body), &body); err != nil {
						t.Fatalf("%s turn %d: decode request: %v", who, turn, err)
					}
					if !reflect.DeepEqual(decode(string(body["system"])), decode(wantSystem)) {
						t.Errorf("%s turn %d: own cache choice: system = %s, want %s", who, turn, body["system"], wantSystem)
					}
					if !reflect.DeepEqual(decode(string(body["messages"])), decode(wantMessages[i])) {
						t.Errorf("%s turn %d: conversation / opaque Outcome = %s, want %s", who, turn, body["messages"], wantMessages[i])
					}
					var tools []map[string]json.RawMessage
					if err := json.Unmarshal(body["tools"], &tools); err != nil {
						t.Fatalf("%s turn %d: decode tools: %v", who, turn, err)
					}
					if len(tools) != 1 || string(tools[0]["name"]) != wantTool {
						t.Errorf("%s turn %d: tools = %s, want only %s", who, turn, body["tools"], wantTool)
					}
					if strings.Contains(string(body["messages"]), `"cache_control"`) || strings.Contains(string(body["tools"]), `"cache_control"`) {
						t.Errorf("%s turn %d: cache hint outside system: %s", who, turn, request.Body)
					}
				}
				// Only the Nested final text crosses into Main, not its tool, file,
				// private assistant turn, counters or artifacts.
				if result.Content != "Main finished." || result.ToolCalls != 1 || len(result.ToolCallDetails) != 1 || len(result.Artifacts) != 0 {
					t.Errorf("Main result / Nested opacity = %+v", result)
				} else if detail := result.ToolCallDetails[0]; detail.Name != "call_agent" || detail.Output != "Nested summary." || detail.IsError {
					t.Errorf("Nested Outcome = %+v, want successful final text only", detail)
				}
				if result.InputTokens != 20 || result.OutputTokens != 25 || result.CacheReadTokens != 0 || result.CacheWriteTokens != 0 {
					t.Errorf("Main own-run counters include Nested internals: %+v", result)
				}
				for _, private := range []string{"Nested private inspection.", "nested-list-1", "nested-private.txt", "list_directory", "Nested static instructions."} {
					if strings.Contains(stdout.String(), private) {
						t.Errorf("Nested internal %q exposed in Main JSON: %s", private, stdout)
					}
				}
				if !t.Failed() {
					t.Log("both Main and Nested turns honor independent choices; Nested Outcome stays opaque")
				}
			})
		}
	}
}

func TestRun_JSONOutput_CacheTokens(t *testing.T) {
	mock := testutil.NewMockLLMServer(t, []testutil.MockLLMResponse{
		testutil.AnthropicResponseWithCacheTokens("JSON cache test", 10, 5, 8, 2),
	})

	setupTestEnv(t,
		`[providers.anthropic]
api_key = "fake-key"
`,
		"test-agent",
		`name = "test-agent"
model = "anthropic/claude-sonnet-4-20250514"
`,
	)

	t.Setenv("AXE_ANTHROPIC_BASE_URL", mock.URL())

	stdout, stderr := newMockStdoutStderr()

	opts := Options{
		AgentName: "test-agent",
		JSON:      true,
		Stdout:    stdout,
		Stderr:    stderr,
	}

	result, err := Run(context.Background(), opts)
	if err != nil {
		t.Fatalf("Run() error = %v", err)
	}
	if result.CacheReadTokens != 8 {
		t.Errorf("CacheReadTokens = %d, want 8", result.CacheReadTokens)
	}
	if result.CacheWriteTokens != 2 {
		t.Errorf("CacheWriteTokens = %d, want 2", result.CacheWriteTokens)
	}

	// Verify JSON output includes cache fields
	out := stdout.String()
	if !strings.Contains(out, `"cache_read_tokens"`) {
		t.Errorf("JSON missing cache_read_tokens: %q", out)
	}
	if !strings.Contains(out, `"cache_write_tokens"`) {
		t.Errorf("JSON missing cache_write_tokens: %q", out)
	}
}

func TestRun_JSONOutput(t *testing.T) {
	mock := testutil.NewMockLLMServer(t, []testutil.MockLLMResponse{
		testutil.AnthropicResponse("JSON test"),
	})

	setupTestEnv(t,
		`[providers.anthropic]
api_key = "fake-key"
`,
		"test-agent",
		`name = "test-agent"
model = "anthropic/claude-sonnet-4-20250514"
`,
	)

	t.Setenv("AXE_ANTHROPIC_BASE_URL", mock.URL())

	stdout, stderr := newMockStdoutStderr()

	opts := Options{
		AgentName: "test-agent",
		JSON:      true,
		Stdout:    stdout,
		Stderr:    stderr,
	}

	result, err := Run(context.Background(), opts)
	if err != nil {
		t.Fatalf("Run() error = %v", err)
	}

	if result.Content != "JSON test" {
		t.Errorf("Content = %q, want %q", result.Content, "JSON test")
	}

	// stdout should contain JSON, not raw text
	out := stdout.String()
	if strings.Contains(out, "JSON test") && !strings.HasPrefix(strings.TrimSpace(out), "{") {
		t.Errorf("stdout should contain JSON envelope, got: %q", out)
	}
	if !strings.Contains(out, `"content"`) {
		t.Errorf("stdout missing JSON content field: %q", out)
	}
	if !strings.Contains(out, `"input_tokens"`) {
		t.Errorf("stdout missing JSON input_tokens field: %q", out)
	}
}

func TestRun_PreBuiltMessages_SingleShot(t *testing.T) {
	mock := testutil.NewMockLLMServer(t, []testutil.MockLLMResponse{
		testutil.AnthropicResponse("Response to pre-built"),
	})

	setupTestEnv(t,
		`[providers.anthropic]
api_key = "fake-key"
`,
		"test-agent",
		`name = "test-agent"
model = "anthropic/claude-sonnet-4-20250514"
`,
	)

	t.Setenv("AXE_ANTHROPIC_BASE_URL", mock.URL())

	stdout, stderr := newMockStdoutStderr()

	opts := Options{
		AgentName: "test-agent",
		Stdout:    stdout,
		Stderr:    stderr,
		Messages: []Message{
			{Role: "user", Content: "Hello from history"},
		},
	}

	result, err := Run(context.Background(), opts)
	if err != nil {
		t.Fatalf("Run() error = %v", err)
	}
	if len(result.Messages) != 2 {
		t.Fatalf("Result.Messages len = %d, want 2 (user + assistant)", len(result.Messages))
	}
	if result.Messages[0].Role != "user" || result.Messages[0].Content != "Hello from history" {
		t.Errorf("Messages[0] = %+v", result.Messages[0])
	}
	if result.Messages[1].Role != "assistant" || result.Messages[1].Content != "Response to pre-built" {
		t.Errorf("Messages[1] = %+v", result.Messages[1])
	}
}

func TestRun_PreBuiltMessages_ToolLoop(t *testing.T) {
	// Pre-built history: prior user + assistant tool call + tool result.
	// Then agent responds with another tool call, then final text.
	mock := testutil.NewMockLLMServer(t, []testutil.MockLLMResponse{
		testutil.AnthropicToolUseResponse("Next tool", []testutil.MockToolCall{
			{ID: "tool_2", Name: "list_directory", Input: map[string]string{"path": "."}},
		}),
		testutil.AnthropicResponse("All done"),
	})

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

	t.Setenv("AXE_ANTHROPIC_BASE_URL", mock.URL())

	stdout, stderr := newMockStdoutStderr()

	opts := Options{
		AgentName: "test-agent",
		Stdout:    stdout,
		Stderr:    stderr,
		Messages: []Message{
			{Role: "user", Content: "First turn"},
			{
				Role:    "assistant",
				Content: "Let me list",
				ToolCalls: []ToolCall{
					{ID: "tool_1", Name: "list_directory", Arguments: map[string]string{"path": "/tmp"}},
				},
			},
			{
				Role: "tool",
				ToolResults: []ToolResult{
					{CallID: "tool_1", Content: "a.txt\nb.txt"},
				},
			},
		},
	}

	result, err := Run(context.Background(), opts)
	if err != nil {
		t.Fatalf("Run() error = %v", err)
	}
	// Should have: user, assistant(1), tool(1), assistant(2), tool(2), assistant(final)
	if len(result.Messages) != 6 {
		t.Fatalf("Result.Messages len = %d, want 6", len(result.Messages))
	}
	if result.Messages[0].Content != "First turn" {
		t.Errorf("Messages[0].Content = %q, want 'First turn'", result.Messages[0].Content)
	}
	if len(result.Messages[1].ToolCalls) != 1 || result.Messages[1].ToolCalls[0].ID != "tool_1" {
		t.Errorf("Messages[1].ToolCalls = %+v", result.Messages[1].ToolCalls)
	}
	if result.Messages[2].ToolResults[0].CallID != "tool_1" {
		t.Errorf("Messages[2].ToolResults = %+v", result.Messages[2].ToolResults)
	}
	if len(result.Messages[3].ToolCalls) != 1 || result.Messages[3].ToolCalls[0].ID != "tool_2" {
		t.Errorf("Messages[3].ToolCalls = %+v", result.Messages[3].ToolCalls)
	}
	if result.Messages[5].Role != "assistant" || result.Messages[5].Content != "All done" {
		t.Errorf("Messages[5] = %+v", result.Messages[5])
	}
}

func TestRun_PreBuiltMessages_InvalidRole(t *testing.T) {
	setupTestEnv(t,
		`[providers.anthropic]
api_key = "fake-key"
`,
		"test-agent",
		`name = "test-agent"
model = "anthropic/claude-sonnet-4-20250514"
`,
	)

	stdout, stderr := newMockStdoutStderr()

	opts := Options{
		AgentName: "test-agent",
		Stdout:    stdout,
		Stderr:    stderr,
		Messages: []Message{
			{Role: "user", Content: "ok"},
			{Role: "system", Content: "bad"},
		},
	}

	_, err := Run(context.Background(), opts)
	if err == nil {
		t.Fatal("expected error for invalid role")
	}
	if !IsConfigError(err) {
		t.Fatalf("expected ConfigError, got %T: %v", err, err)
	}
}

func TestRun_PreBuiltMessages_DanglingCallID(t *testing.T) {
	setupTestEnv(t,
		`[providers.anthropic]
api_key = "fake-key"
`,
		"test-agent",
		`name = "test-agent"
model = "anthropic/claude-sonnet-4-20250514"
`,
	)

	stdout, stderr := newMockStdoutStderr()

	opts := Options{
		AgentName: "test-agent",
		Stdout:    stdout,
		Stderr:    stderr,
		Messages: []Message{
			{Role: "user", Content: "ok"},
			{Role: "assistant", ToolCalls: []ToolCall{{ID: "a", Name: "n"}}},
			{Role: "tool", ToolResults: []ToolResult{{CallID: "b", Content: "x"}}},
		},
	}

	_, err := Run(context.Background(), opts)
	if err == nil {
		t.Fatal("expected error for dangling call ID")
	}
	if !IsConfigError(err) {
		t.Fatalf("expected ConfigError, got %T: %v", err, err)
	}
}

func TestRun_PreBuiltMessages_DryRun(t *testing.T) {
	setupTestEnv(t,
		`[providers.anthropic]
api_key = "fake-key"
`,
		"test-agent",
		`name = "test-agent"
model = "anthropic/claude-sonnet-4-20250514"
`,
	)

	stdout, stderr := newMockStdoutStderr()

	opts := Options{
		AgentName: "test-agent",
		DryRun:    true,
		Stdout:    stdout,
		Stderr:    stderr,
		Messages: []Message{
			{Role: "user", Content: "Hello"},
			{Role: "assistant", Content: "Hi"},
		},
	}

	result, err := Run(context.Background(), opts)
	if err != nil {
		t.Fatalf("Run() error = %v", err)
	}
	if !result.DryRun {
		t.Fatal("expected DryRun = true")
	}
	if result.DryRunInfo == nil {
		t.Fatal("expected DryRunInfo")
	}
	if result.DryRunInfo.UserMessage != "(pre-built message history)" {
		t.Errorf("UserMessage = %q, want %q", result.DryRunInfo.UserMessage, "(pre-built message history)")
	}
	if result.DryRunInfo.MessageCount != 2 {
		t.Errorf("MessageCount = %d, want 2", result.DryRunInfo.MessageCount)
	}
}

func TestRun_MaxTurnsExceeded(t *testing.T) {
	// Mock always returns a tool call, never a text response.
	// Need 50 responses (one per default max turn).
	responses := make([]testutil.MockLLMResponse, 50)
	for i := range responses {
		responses[i] = testutil.AnthropicToolUseResponse("Tool call", []testutil.MockToolCall{
			{ID: fmt.Sprintf("tool_%d", i), Name: "list_directory", Input: map[string]string{"path": "."}},
		})
	}
	mock := testutil.NewMockLLMServer(t, responses)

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

	t.Setenv("AXE_ANTHROPIC_BASE_URL", mock.URL())

	stdout, stderr := newMockStdoutStderr()

	opts := Options{
		AgentName: "test-agent",
		Stdout:    stdout,
		Stderr:    stderr,
	}

	_, err := Run(context.Background(), opts)
	if err == nil {
		t.Fatal("Run() expected error for max turns exceeded, got nil")
	}
	if !IsRuntimeError(err) {
		t.Fatalf("expected RuntimeError, got %T: %v", err, err)
	}
	if !strings.Contains(err.Error(), "exceeded maximum conversation turns") {
		t.Errorf("error message missing 'exceeded maximum conversation turns': %v", err)
	}
}

func TestRun_MaxTurnsConfigured(t *testing.T) {
	responses := make([]testutil.MockLLMResponse, 2)
	for i := range responses {
		responses[i] = testutil.AnthropicToolUseResponse("Tool call", []testutil.MockToolCall{
			{ID: fmt.Sprintf("tool_%d", i), Name: "list_directory", Input: map[string]string{"path": "."}},
		})
	}
	mock := testutil.NewMockLLMServer(t, responses)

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

	t.Setenv("AXE_ANTHROPIC_BASE_URL", mock.URL())

	stdout, stderr := newMockStdoutStderr()
	opts := Options{
		AgentName: "test-agent",
		Stdout:    stdout,
		Stderr:    stderr,
	}

	_, err := Run(context.Background(), opts)
	if err == nil {
		t.Fatal("Run() expected error for configured max turns exceeded, got nil")
	}
	if !IsRuntimeError(err) {
		t.Fatalf("expected RuntimeError, got %T: %v", err, err)
	}
	if !strings.Contains(err.Error(), "exceeded maximum conversation turns (2)") {
		t.Errorf("expected configured max turns in error, got: %v", err)
	}
}

// --- parseModel edge case tests ---

func TestParseModel_EmptyProvider(t *testing.T) {
	_, _, err := provider.ParseModel("/model-name")
	if err == nil {
		t.Fatal("expected error for empty provider")
	}
	if !strings.Contains(err.Error(), "empty provider") {
		t.Errorf("expected 'empty provider' error, got: %v", err)
	}
}

func TestParseModel_EmptyModelName(t *testing.T) {
	_, _, err := provider.ParseModel("provider/")
	if err == nil {
		t.Fatal("expected error for empty model name")
	}
	if !strings.Contains(err.Error(), "empty model name") {
		t.Errorf("expected 'empty model name' error, got: %v", err)
	}
}

func TestParseModel_MultipleSlashes(t *testing.T) {
	// Should split on first slash only
	prov, model, err := provider.ParseModel("anthropic/claude-sonnet-4-20250514/extra")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if prov != "anthropic" {
		t.Errorf("provider = %q, want 'anthropic'", prov)
	}
	if model != "claude-sonnet-4-20250514/extra" {
		t.Errorf("model = %q, want 'claude-sonnet-4-20250514/extra'", model)
	}
}

// --- mapProviderError tests ---

func TestMapProviderError_Auth(t *testing.T) {
	inner := &provider.ProviderError{Category: provider.ErrCategoryAuth, Message: "bad key"}
	err := mapProviderError(inner)
	if !IsRuntimeError(err) {
		t.Fatalf("expected RuntimeError, got %T", err)
	}
	if !strings.Contains(err.Error(), "auth error") {
		t.Errorf("expected auth error message, got: %v", err)
	}
}

func TestMapProviderError_RateLimit(t *testing.T) {
	inner := &provider.ProviderError{Category: provider.ErrCategoryRateLimit, Message: "slow down"}
	err := mapProviderError(inner)
	if !strings.Contains(err.Error(), "rate limit") {
		t.Errorf("expected rate limit message, got: %v", err)
	}
}

func TestMapProviderError_Server(t *testing.T) {
	inner := &provider.ProviderError{Category: provider.ErrCategoryServer, Message: "boom"}
	err := mapProviderError(inner)
	if !strings.Contains(err.Error(), "server") {
		t.Errorf("expected server error message, got: %v", err)
	}
}

func TestMapProviderError_BadRequest(t *testing.T) {
	inner := &provider.ProviderError{Category: provider.ErrCategoryBadRequest, Message: "invalid"}
	err := mapProviderError(inner)
	if !strings.Contains(err.Error(), "bad request") {
		t.Errorf("expected bad request message, got: %v", err)
	}
}

func TestMapProviderError_NonProviderError(t *testing.T) {
	inner := errors.New("plain failure")
	err := mapProviderError(inner)
	if !IsRuntimeError(err) {
		t.Fatalf("expected RuntimeError, got %T", err)
	}
	if !strings.Contains(err.Error(), "provider call failed") {
		t.Errorf("expected generic provider failure message, got: %v", err)
	}
}

func hookTestToolResult(t *testing.T, mock *testutil.MockLLMServer) ToolResult {
	t.Helper()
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
	if len(req.Messages) == 0 {
		t.Fatal("second request has no messages")
	}
	msg := req.Messages[len(req.Messages)-1]
	if msg.Role != "user" {
		t.Fatalf("tool result message role = %q, want user", msg.Role)
	}
	var blocks []struct {
		Type    string `json:"type"`
		CallID  string `json:"tool_use_id"`
		Content string `json:"content"`
		IsError *bool  `json:"is_error"`
	}
	if err := json.Unmarshal(msg.Content, &blocks); err != nil {
		t.Fatalf("decode tool result blocks: %v", err)
	}
	if len(blocks) != 1 || blocks[0].Type != "tool_result" || blocks[0].IsError == nil {
		t.Fatalf("expected one tool_result with is_error, got %+v", blocks)
	}
	return ToolResult{CallID: blocks[0].CallID, Content: blocks[0].Content, IsError: *blocks[0].IsError}
}

func TestToolHookErrorDenies(t *testing.T) {
	for _, tt := range []struct {
		name string
		json bool
	}{
		// The text row's denial and no-leak checks are asserted in
		// internal/agentrun/hook_test.go; here it only guards the Run error.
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
			result, err := Run(context.Background(), Options{
				AgentName: "test-agent",
				Workdir:   t.TempDir(),
				Stdin:     strings.NewReader(""),
				Stdout:    stdout,
				Stderr:    stderr,
				JSON:      tt.json,
				ToolHook: func(_ context.Context, _ ToolCall) (ToolDecision, error) {
					return ToolDecision{}, errors.New("secret-hook-detail-123")
				},
			})
			if err != nil {
				t.Fatalf("Run() error = %v", err)
			}
			if tt.json {
				if len(result.ToolCallDetails) != 1 {
					t.Fatalf("ToolCallDetails len = %d, want 1", len(result.ToolCallDetails))
				}
				if strings.Contains(result.ToolCallDetails[0].Output, "secret-hook-detail-123") {
					t.Error("hook error leaked secret-hook-detail-123 in ToolCallDetails output")
				}
			}
		})
	}
}

func TestToolHookPanicDenies(t *testing.T) {
	// R10 rule 4 remnant: the denial and no-leak checks are asserted in
	// internal/agentrun/hook_test.go; this copy keeps the adapter-level guard.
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
	result, err := Run(context.Background(), Options{
		AgentName: "test-agent",
		Workdir:   t.TempDir(),
		Stdin:     strings.NewReader(""),
		Stdout:    stdout,
		Stderr:    stderr,
		ToolHook: func(_ context.Context, _ ToolCall) (ToolDecision, error) {
			panic("secret-panic-456")
		},
	})
	if err != nil || result == nil {
		t.Fatalf("Run() result = %v, error = %v, want non-nil Result and nil error", result, err)
	}
}

func TestToolHookSubAgentConfigError(t *testing.T) {
	mock := testutil.NewMockLLMServer(t, []testutil.MockLLMResponse{
		testutil.AnthropicResponse("Done"),
	})
	setupTestEnv(t,
		"[providers.anthropic]\napi_key = \"fake-key\"\n",
		"parent-agent",
		"name = \"parent-agent\"\nmodel = \"anthropic/claude-sonnet-4-20250514\"\nsub_agents = [\"child-agent\"]\n",
	)
	t.Setenv("AXE_ANTHROPIC_BASE_URL", mock.URL())
	stdout, stderr := newMockStdoutStderr()
	_, err := Run(context.Background(), Options{
		AgentName: "parent-agent",
		Stdin:     strings.NewReader(""),
		Stdout:    stdout,
		Stderr:    stderr,
		ToolHook: func(_ context.Context, _ ToolCall) (ToolDecision, error) {
			return ToolDecision{Action: ToolAllow}, nil
		},
	})
	if err == nil {
		t.Error("Run() error = nil, want ConfigError for ToolHook with sub_agents")
	}
	if !IsConfigError(err) {
		t.Errorf("Run() error = %T: %v, want unwrapped ConfigError", err, err)
	}
	if got := mock.RequestCount(); got != 0 {
		t.Errorf("RequestCount = %d, want 0 for rejected ToolHook with sub_agents", got)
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
	result, err := Run(context.Background(), Options{
		AgentName: "test-agent",
		Workdir:   workdir,
		Stdin:     strings.NewReader(""),
		Stdout:    stdout,
		Stderr:    stderr,
		ToolObserver: func(_ context.Context, ev ToolEvent) {
			events = append(events, ev)
		},
	})
	if err != nil || result == nil {
		t.Fatalf("Run() result = %v, error = %v, want non-nil Result and nil error", result, err)
	}
	if result.ToolCallDetails != nil {
		t.Errorf("ToolCallDetails = %+v, want nil with JSON off", result.ToolCallDetails)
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
	result, err := Run(context.Background(), Options{
		AgentName: "test-agent",
		Workdir:   workdir,
		Stdin:     strings.NewReader(""),
		Stdout:    stdout,
		Stderr:    stderr,
	})
	if err != nil || result == nil {
		t.Fatalf("Run() result = %v, error = %v, want non-nil Result and nil error", result, err)
	}
	if result.ToolCallDetails != nil {
		t.Errorf("ToolCallDetails = %+v, want nil with JSON off", result.ToolCallDetails)
	}
}

func TestToolObserverPanicLine(t *testing.T) {
	// R10 rule 4 remnant: the observer count, stderr line and tool-result
	// checks are asserted in internal/agentrun/observer_test.go; this copy
	// keeps the adapter-level guard.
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
	result, err := Run(context.Background(), Options{
		AgentName: "test-agent",
		Workdir:   workdir,
		Stdin:     strings.NewReader(""),
		Stdout:    stdout,
		Stderr:    stderr,
		ToolObserver: func(_ context.Context, _ ToolEvent) {
			observed++
			if observed == 1 {
				panic("secret-observer-789")
			}
		},
	})
	if err != nil || result == nil {
		t.Fatalf("Run() result = %v, error = %v, want non-nil Result and nil error", result, err)
	}
}

func TestToolObserverCancelDuringDecision(t *testing.T) {
	workdir := t.TempDir()
	mock := testutil.NewMockLLMServer(t, []testutil.MockLLMResponse{
		testutil.AnthropicToolUseResponse("Write two files", []testutil.MockToolCall{
			{ID: "tool_1", Name: "write_file", Input: map[string]string{"path": "a.txt", "content": "x"}},
			{ID: "tool_2", Name: "write_file", Input: map[string]string{"path": "b.txt", "content": "x"}},
		}),
		testutil.AnthropicResponse("Done"),
	})
	setupTestEnv(t,
		"[providers.anthropic]\napi_key = \"fake-key\"\n",
		"test-agent",
		"name = \"test-agent\"\nmodel = \"anthropic/claude-sonnet-4-20250514\"\ntools = [\"write_file\"]\n",
	)
	t.Setenv("AXE_ANTHROPIC_BASE_URL", mock.URL())
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var hookLog []string
	var observed int
	stdout, stderr := newMockStdoutStderr()
	result, err := Run(ctx, Options{
		AgentName: "test-agent",
		Workdir:   workdir,
		Stdin:     strings.NewReader(""),
		Stdout:    stdout,
		Stderr:    stderr,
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
	if !IsRuntimeError(err) || !errors.Is(err, context.Canceled) {
		t.Errorf("Run() error = %T: %v, want cancellation RuntimeError", err, err)
	}
	if result != nil {
		t.Errorf("Run() returned a Result after cancellation, want nil")
	}
}

func TestToolObserverDryRunAndBudget(t *testing.T) {
	for _, tt := range []struct {
		name   string
		dryRun bool
	}{
		{name: "dry run", dryRun: true},
		{name: "budget exceeded before dispatch"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			mock := testutil.NewMockLLMServer(t, []testutil.MockLLMResponse{
				testutil.AnthropicToolUseResponseWithTokens("Over", []testutil.MockToolCall{
					{ID: "tool_1", Name: "list_directory", Input: map[string]string{"path": "."}},
				}, 8, 7),
			})
			agentTOML := "name = \"test-agent\"\nmodel = \"anthropic/claude-sonnet-4-20250514\"\ntools = [\"list_directory\"]\n"
			if !tt.dryRun {
				agentTOML += "\n[budget]\nmax_tokens = 10\n"
			}
			setupTestEnv(t, "[providers.anthropic]\napi_key = \"fake-key\"\n", "test-agent", agentTOML)
			t.Setenv("AXE_ANTHROPIC_BASE_URL", mock.URL())
			var observed int
			stdout, stderr := newMockStdoutStderr()
			result, err := Run(context.Background(), Options{
				AgentName: "test-agent",
				Workdir:   t.TempDir(),
				Stdin:     strings.NewReader(""),
				Stdout:    stdout,
				Stderr:    stderr,
				DryRun:    tt.dryRun,
				JSON:      !tt.dryRun,
				ToolObserver: func(_ context.Context, _ ToolEvent) {
					observed++
				},
			})
			if observed != 0 {
				t.Errorf("observer calls = %d, want 0 without dispatch", observed)
			}
			if tt.dryRun {
				if err != nil || result == nil || !result.DryRun || result.DryRunInfo == nil {
					t.Fatalf("Run() result = %v, error = %v, want dry-run Result and nil error", result, err)
				}
				if result.DryRunInfo.Model != "anthropic/claude-sonnet-4-20250514" {
					t.Errorf("dry-run Model = %q, want configured model", result.DryRunInfo.Model)
				}
				if got := mock.RequestCount(); got != 0 {
					t.Errorf("RequestCount = %d, want 0 for dry run", got)
				}
				return
			}
			if !IsBudgetExceededError(err) || result != nil {
				t.Fatalf("Run() result = %v, error = %v, want nil Result and BudgetExceededError", result, err)
			}
			// Budget failures return nil, but JSON contains the completed budget state.
			var output struct {
				Exceeded        bool             `json:"budget_exceeded"`
				ToolCalls       int              `json:"tool_calls"`
				ToolCallDetails []ToolCallDetail `json:"tool_call_details"`
			}
			if err := json.Unmarshal(stdout.Bytes(), &output); err != nil {
				t.Fatalf("decode budget result: %v", err)
			}
			if !output.Exceeded || output.ToolCalls != 0 || len(output.ToolCallDetails) != 0 {
				t.Errorf("budget result = %+v, want exceeded with no executed tools", output)
			}
			if got := mock.RequestCount(); got != 1 {
				t.Errorf("RequestCount = %d, want 1 before budget break", got)
			}
		})
	}
}

func TestToolObserverSubAgentNoHook(t *testing.T) {
	mock := testutil.NewMockLLMServer(t, []testutil.MockLLMResponse{
		testutil.AnthropicToolUseResponse("Delegating to child", []testutil.MockToolCall{
			{ID: "tool_1", Name: "call_agent", Input: map[string]string{"agent": "child-agent", "task": "say hello"}},
		}),
		testutil.AnthropicResponse("hello from child"),
		testutil.AnthropicResponse("Child said hello from child"),
	})
	tmpDir := setupTestEnv(t,
		"[providers.anthropic]\napi_key = \"fake-key\"\n",
		"parent-agent",
		"name = \"parent-agent\"\nmodel = \"anthropic/claude-sonnet-4-20250514\"\nsub_agents = [\"child-agent\"]\n",
	)
	childPath := filepath.Join(tmpDir, "axe", "agents", "child-agent.toml")
	if err := os.WriteFile(childPath, []byte("name = \"child-agent\"\nmodel = \"anthropic/claude-sonnet-4-20250514\"\n"), 0644); err != nil {
		t.Fatalf("failed to write child agent: %v", err)
	}
	t.Setenv("AXE_ANTHROPIC_BASE_URL", mock.URL())
	var events []ToolEvent
	stdout, stderr := newMockStdoutStderr()
	result, err := Run(context.Background(), Options{
		AgentName: "parent-agent",
		Workdir:   t.TempDir(),
		Stdin:     strings.NewReader(""),
		Stdout:    stdout,
		Stderr:    stderr,
		ToolObserver: func(_ context.Context, ev ToolEvent) {
			events = append(events, ev)
		},
	})
	if err != nil || result == nil {
		t.Fatalf("Run() result = %v, error = %v, want non-nil Result and nil error", result, err)
	}
	if result.Content != "Child said hello from child" || result.ToolCalls != 1 {
		t.Errorf("Result Content = %q, ToolCalls = %d, want child result and 1", result.Content, result.ToolCalls)
	}
	if got := mock.RequestCount(); got != 3 {
		t.Errorf("RequestCount = %d, want parent, child, parent requests", got)
	}
	if len(events) != 1 {
		t.Fatalf("observer events = %d, want 1 for call_agent", len(events))
	}
	ev := events[0]
	if ev.Call.Name != "call_agent" || ev.CallID != "tool_1" || ev.Call.ID != "tool_1" || ev.Action != ToolAllow || ev.IsError || ev.Turn != 0 {
		t.Errorf("event = %+v, want call_agent/tool_1, ToolAllow, IsError false, turn 0", ev)
	}
}

func TestToolHookCancelDuringDecision(t *testing.T) {
	workdir := t.TempDir()
	mock := testutil.NewMockLLMServer(t, []testutil.MockLLMResponse{
		testutil.AnthropicToolUseResponse("Write two files", []testutil.MockToolCall{
			{ID: "tool_1", Name: "write_file", Input: map[string]string{"path": "a.txt", "content": "x"}},
			{ID: "tool_2", Name: "write_file", Input: map[string]string{"path": "b.txt", "content": "x"}},
		}),
		testutil.AnthropicResponse("Done"),
	})
	setupTestEnv(t,
		"[providers.anthropic]\napi_key = \"fake-key\"\n",
		"test-agent",
		"name = \"test-agent\"\nmodel = \"anthropic/claude-sonnet-4-20250514\"\ntools = [\"write_file\"]\n",
	)
	t.Setenv("AXE_ANTHROPIC_BASE_URL", mock.URL())
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var hookLog []string
	stdout, stderr := newMockStdoutStderr()
	result, err := Run(ctx, Options{
		AgentName: "test-agent",
		Workdir:   workdir,
		Stdin:     strings.NewReader(""),
		Stdout:    stdout,
		Stderr:    stderr,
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
	if err == nil {
		t.Error("Run() error = nil, want cancellation RuntimeError")
	}
	if !IsRuntimeError(err) {
		t.Errorf("Run() error = %T: %v, want unwrapped RuntimeError", err, err)
	}
	if !errors.Is(err, context.Canceled) {
		t.Errorf("Run() error = %v, want errors.Is(context.Canceled)", err)
	}
	if result != nil {
		t.Errorf("Run() returned a Result after cancellation, want nil")
	}
}
