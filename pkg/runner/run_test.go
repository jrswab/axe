package runner

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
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

func TestRun_ReasoningEffort(t *testing.T) {
	tests := []struct {
		name   string
		params string
		want   string
	}{
		{name: "omitted"},
		{name: "empty", params: "[params]\nreasoning_effort = \"\""},
		{name: "low", params: "[params]\nreasoning_effort = \"low\"", want: "low"},
		{name: "none", params: "[params]\nreasoning_effort = \"none\"", want: "none"},
		{name: "high", params: "[params]\nreasoning_effort = \"high\"", want: "high"},
		{name: "max", params: "[params]\nreasoning_effort = \"max\"", want: "max"},
		{name: "custom", params: "[params]\nreasoning_effort = \"provider-specific\"", want: "provider-specific"},
		{name: "whitespace and case", params: "[params]\nreasoning_effort = \" LOW \"", want: " LOW "},
	}
	for _, mode := range []struct {
		name   string
		stream bool
	}{
		{name: "send"},
		{name: "stream", stream: true},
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
					newProvider := func(s provider.Settings) (provider.Provider, error) {
						if name := s.Provider; name != "openai" {
							t.Fatalf("provider = %q, want openai", name)
						}
						return prov, nil
					}
					stdout, stderr := newMockStdoutStderr()
					_, err := run(context.Background(), Options{
						AgentName: "test-agent",
						Prompt:    "Test reasoning effort",
						Stdin:     strings.NewReader(""),
						Stdout:    stdout,
						Stderr:    stderr,
						Stream:    mode.stream,
					}, newProvider)
					if err != nil {
						t.Fatalf("run() error = %v", err)
					}
					if len(prov.requests) != 1 {
						t.Fatalf("got %d requests, want 1", len(prov.requests))
					}
					if got := prov.requests[0].ReasoningEffort; got != tt.want {
						t.Errorf("Request.ReasoningEffort = %q, want %q", got, tt.want)
					}
				})
			}
		})
	}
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
	for _, mode := range []struct {
		name   string
		dryRun bool
	}{
		{name: "dry-run", dryRun: true},
		{name: "verbose"},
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
					newProvider := func(provider.Settings) (provider.Provider, error) {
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
					if !strings.Contains(stderr.String(), "Params:   "+tt.want+"\n") {
						t.Errorf("verbose output missing Params line %q:\n%s", tt.want, stderr.String())
					}
				})
			}
		})
	}
}

func TestRun_TemperaturePresence(t *testing.T) {
	tests := []struct {
		name    string
		params  string
		want    float64
		wantSet bool
	}{
		{name: "explicit zero", params: "[params]\ntemperature = 0.0", wantSet: true},
		{name: "nonzero", params: "[params]\ntemperature = 0.7", want: 0.7, wantSet: true},
		{name: "field omitted", params: "[params]\nmax_tokens = 4096"},
		{name: "params omitted"},
	}
	for _, mode := range []struct {
		name   string
		stream bool
	}{
		{name: "send"},
		{name: "stream", stream: true},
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
					newProvider := func(provider.Settings) (provider.Provider, error) {
						return prov, nil
					}
					stdout, stderr := newMockStdoutStderr()
					_, err := run(context.Background(), Options{
						AgentName: "test-agent",
						Prompt:    "Test temperature presence",
						Stdin:     strings.NewReader(""),
						Stdout:    stdout,
						Stderr:    stderr,
						Stream:    mode.stream,
					}, newProvider)
					if err != nil {
						t.Fatalf("run() error = %v", err)
					}
					if len(prov.requests) != 1 {
						t.Fatalf("got %d requests, want 1", len(prov.requests))
					}
					req := prov.requests[0]
					if req.Temperature != tt.want || req.TemperatureSet != tt.wantSet {
						t.Errorf("Request temperature = %g, set = %t, want %g, %t", req.Temperature, req.TemperatureSet, tt.want, tt.wantSet)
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
			if got := server.RequestCount(); got != len(tt.responses) {
				t.Errorf("requests = %d, want %d (no replay)", got, len(tt.responses))
			}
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
			if result.Content != "Done" || result.StopReason != tt.stop {
				t.Errorf("content/stop = %q/%q, want Done/%q", result.Content, result.StopReason, tt.stop)
			}
			if result.InputTokens != tt.input || result.OutputTokens != tt.output || result.CacheReadTokens != tt.read || result.CacheWriteTokens != tt.write {
				t.Errorf("usage input/output/read/write = %d/%d/%d/%d, want %d/%d/%d/%d", result.InputTokens, result.OutputTokens, result.CacheReadTokens, result.CacheWriteTokens, tt.input, tt.output, tt.read, tt.write)
			}
			// The two-turn fixture reports 240 cache tokens but only 42 budget
			// tokens: a 43-token budget must still allow both turns to finish.
			if result.Budget != (BudgetState{Max: 43, Used: tt.input + tt.output}) {
				t.Errorf("budget = %+v, want only reported input+output, max 43, not exceeded", result.Budget)
			}
			wantTools := 0
			if tt.tools {
				wantTools = 1
			}
			if result.ToolCalls != wantTools {
				t.Errorf("ToolCalls = %d, want %d", result.ToolCalls, wantTools)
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

func TestRun_SingleShot_CacheTokens(t *testing.T) {
	mock := testutil.NewMockLLMServer(t, []testutil.MockLLMResponse{
		testutil.AnthropicResponseWithCacheTokens("Hello with cache", 10, 5, 8, 2),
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

	if result.CacheReadTokens != 8 {
		t.Errorf("CacheReadTokens = %d, want 8", result.CacheReadTokens)
	}
	if result.CacheWriteTokens != 2 {
		t.Errorf("CacheWriteTokens = %d, want 2", result.CacheWriteTokens)
	}
}

func TestRun_ConversationLoop_CacheTokensAccumulate(t *testing.T) {
	// First response: tool call with cache tokens
	// Second response: final text with different cache tokens
	mock := testutil.NewMockLLMServer(t, []testutil.MockLLMResponse{
		testutil.AnthropicToolUseResponseWithCacheTokens("Let me list", []testutil.MockToolCall{
			{ID: "tool_1", Name: "list_directory", Input: map[string]string{"path": "."}},
		}, 20, 10, 15, 5),
		testutil.AnthropicResponseWithCacheTokens("Done", 8, 4, 3, 1),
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

	result, err := Run(context.Background(), opts)
	if err != nil {
		t.Fatalf("Run() error = %v", err)
	}

	if result.CacheReadTokens != 18 {
		t.Errorf("CacheReadTokens = %d, want 18 (15+3)", result.CacheReadTokens)
	}
	if result.CacheWriteTokens != 6 {
		t.Errorf("CacheWriteTokens = %d, want 6 (5+1)", result.CacheWriteTokens)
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

	result, err := Run(context.Background(), opts)
	if err != nil {
		t.Fatalf("Run() error = %v", err)
	}

	if result.Content != "Done listing" {
		t.Errorf("Content = %q, want %q", result.Content, "Done listing")
	}
	if result.ToolCalls != 1 {
		t.Errorf("ToolCalls = %d, want 1", result.ToolCalls)
	}
	if mock.RequestCount() != 2 {
		t.Errorf("RequestCount = %d, want 2", mock.RequestCount())
	}

	// Content should have been written to stdout
	if !strings.Contains(stdout.String(), "Done listing") {
		t.Errorf("stdout missing content: %q", stdout.String())
	}
}

func TestRun_ParallelToolExecution(t *testing.T) {
	// Single response with two tool calls, then final text
	mock := testutil.NewMockLLMServer(t, []testutil.MockLLMResponse{
		testutil.AnthropicToolUseResponse("Let me list two directories", []testutil.MockToolCall{
			{ID: "tool_1", Name: "list_directory", Input: map[string]string{"path": "."}},
			{ID: "tool_2", Name: "list_directory", Input: map[string]string{"path": "."}},
		}),
		testutil.AnthropicResponse("Done with both"),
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

	result, err := Run(context.Background(), opts)
	if err != nil {
		t.Fatalf("Run() error = %v", err)
	}

	if result.Content != "Done with both" {
		t.Errorf("Content = %q, want %q", result.Content, "Done with both")
	}
	if result.ToolCalls != 2 {
		t.Errorf("ToolCalls = %d, want 2", result.ToolCalls)
	}
	if mock.RequestCount() != 2 {
		t.Errorf("RequestCount = %d, want 2", mock.RequestCount())
	}
}

func TestRun_SequentialToolExecution(t *testing.T) {
	// Single response with two tool calls, but parallel = false
	mock := testutil.NewMockLLMServer(t, []testutil.MockLLMResponse{
		testutil.AnthropicToolUseResponse("Let me list sequentially", []testutil.MockToolCall{
			{ID: "tool_1", Name: "list_directory", Input: map[string]string{"path": "."}},
			{ID: "tool_2", Name: "list_directory", Input: map[string]string{"path": "."}},
		}),
		testutil.AnthropicResponse("Done sequentially"),
	})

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

	if result.Content != "Done sequentially" {
		t.Errorf("Content = %q, want %q", result.Content, "Done sequentially")
	}
	if result.ToolCalls != 2 {
		t.Errorf("ToolCalls = %d, want 2", result.ToolCalls)
	}
	if mock.RequestCount() != 2 {
		t.Errorf("RequestCount = %d, want 2", mock.RequestCount())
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

	result, err := Run(context.Background(), opts)
	if err != nil {
		t.Fatalf("Run() error = %v", err)
	}
	if result.Content != "Hello from stream with history" {
		t.Errorf("Content = %q, want %q", result.Content, "Hello from stream with history")
	}
	if result.InputTokens != 10 {
		t.Errorf("InputTokens = %d, want 10", result.InputTokens)
	}
	if result.OutputTokens != 5 {
		t.Errorf("OutputTokens = %d, want 5", result.OutputTokens)
	}
	// Content should have been streamed to stdout
	if !strings.Contains(stdout.String(), "Hello from stream with history") {
		t.Errorf("stdout missing streamed content: %q", stdout.String())
	}
}

func TestRun_BudgetTracking(t *testing.T) {
	mock := testutil.NewMockLLMServer(t, []testutil.MockLLMResponse{
		testutil.AnthropicResponseWithTokens("Within budget", 8, 7),
	})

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

	if result.Budget.Max != 20 {
		t.Errorf("Budget.Max = %d, want 20", result.Budget.Max)
	}
	if result.Budget.Used != 15 {
		t.Errorf("Budget.Used = %d, want 15", result.Budget.Used)
	}
	if result.Budget.Exceeded {
		t.Error("Budget.Exceeded = true, want false")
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

func TestRun_MemoryAppend(t *testing.T) {
	mock := testutil.NewMockLLMServer(t, []testutil.MockLLMResponse{
		testutil.AnthropicResponse("Remember this"),
	})

	tmpDir := setupTestEnv(t,
		`[providers.anthropic]
api_key = "fake-key"
`,
		"test-agent",
		`name = "test-agent"
model = "anthropic/claude-sonnet-4-20250514"

[memory]
enabled = true
`,
	)

	dataDir := filepath.Join(tmpDir, "data")
	t.Setenv("XDG_DATA_HOME", dataDir)
	t.Setenv("AXE_ANTHROPIC_BASE_URL", mock.URL())

	stdout, stderr := newMockStdoutStderr()

	opts := Options{
		AgentName: "test-agent",
		Prompt:    "Test prompt for memory",
		Stdout:    stdout,
		Stderr:    stderr,
	}

	_, err := Run(context.Background(), opts)
	if err != nil {
		t.Fatalf("Run() error = %v", err)
	}

	// Check memory file was created
	memPath := filepath.Join(dataDir, "axe", "memory", "test-agent.md")
	data, err := os.ReadFile(memPath)
	if err != nil {
		t.Fatalf("memory file not created: %v", err)
	}
	content := string(data)
	if !strings.Contains(content, "Test prompt for memory") {
		t.Errorf("memory missing task: %q", content)
	}
	if !strings.Contains(content, "Remember this") {
		t.Errorf("memory missing result: %q", content)
	}
}

func TestRun_SubAgent(t *testing.T) {
	// Parent calls child; child returns text; parent returns final text. Both
	// runs resolve the injected provider, so no HTTP server is involved.
	prov := &seamProvider{replies: []seamReply{
		// Request 1: parent sees call_agent tool, returns tool_use
		toolReply("Delegating to child", provider.ToolCall{
			ID: "tool_1", Name: "call_agent",
			Arguments: map[string]string{"agent": "child-agent", "task": "say hello"},
		}),
		// Request 2: child has no tools, returns text
		textReply("hello from child"),
		// Request 3: parent receives tool result, returns final text
		textReply("Child said hello from child"),
	}}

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

	stdout, stderr := newMockStdoutStderr()

	opts := Options{
		AgentName: "parent-agent",
		Stdin:     strings.NewReader(""),
		Stdout:    stdout,
		Stderr:    stderr,
	}

	result, err := run(context.Background(), opts, nestedSeam(t, prov))
	if err != nil {
		t.Fatalf("run() error = %v", err)
	}

	if result.Content != "Child said hello from child" {
		t.Errorf("Content = %q, want %q", result.Content, "Child said hello from child")
	}
	if result.ToolCalls != 1 {
		t.Errorf("ToolCalls = %d, want 1", result.ToolCalls)
	}
	if got := len(prov.Requests()); got != 3 {
		t.Errorf("provider requests = %d, want 3", got)
	}
}

func TestRun_IndependentCacheChoices(t *testing.T) {
	// Each Run resolves its own cache choice; the Nested Outcome stays opaque.
	// Both runs resolve the injected provider, so no HTTP server is involved.
	choices := []struct {
		name       string
		params     string
		wantCached bool
	}{
		{"omitted", "", true},
		{"true", "[params]\ncache_enabled = true\n", true},
		{"false", "[params]\ncache_enabled = false\n", false},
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
				prov := &seamProvider{replies: []seamReply{
					{resp: &provider.Response{Content: "Delegating.", StopReason: "tool_use", InputTokens: 10, OutputTokens: 5,
						ToolCalls: []provider.ToolCall{{ID: "delegate-1", Name: "call_agent", Arguments: map[string]string{
							"agent": "cache-nested", "task": "Inspect the isolated directory and summarize without modifying files.",
							"context": "Nested dynamic context: inspect only the supplied fixture, not the Main conversation.",
						}}}}},
					{resp: &provider.Response{Content: "Nested private inspection.", StopReason: "tool_use", InputTokens: 7, OutputTokens: 8, CacheReadTokens: 90, CacheWriteTokens: 100,
						ToolCalls: []provider.ToolCall{{ID: "nested-list-1", Name: "list_directory", Arguments: map[string]string{"path": "."}}}}},
					{resp: &provider.Response{Content: "Nested summary.", StopReason: "end_turn", InputTokens: 11, OutputTokens: 12, CacheReadTokens: 130, CacheWriteTokens: 140}},
					{resp: &provider.Response{Content: "Main finished.", StopReason: "end_turn", InputTokens: 20, OutputTokens: 25}},
				}}
				t.Setenv("ANTHROPIC_API_KEY", "local-test-key")
				stdout, stderr := newMockStdoutStderr()

				// Act through the public Main entry; call_agent enters Nested normally.
				result, err := run(context.Background(), Options{
					AgentName: "cache-main", Workdir: workdir,
					Prompt: "Main task: delegate the inspection.\nMain dynamic context: return only the final summary.",
					Stdin:  strings.NewReader(""), Stdout: stdout, Stderr: stderr, JSON: true,
				}, nestedSeam(t, prov))
				if err != nil {
					t.Fatalf("run() error = %v; stderr = %s", err, stderr)
				}

				requests := prov.Requests()
				if got := len(requests); got != 4 {
					t.Fatalf("request count = %d, want Main/Nested/Nested/Main (4)", got)
				}
				// Each request carries its own Run's cache choice, static prompt and tools.
				for i, req := range requests {
					wantCached, wantSystem, wantTool := main.wantCached, "Main static instructions.", "call_agent"
					if i == 1 || i == 2 {
						wantCached, wantSystem, wantTool = nested.wantCached, "Nested static instructions.", "list_directory"
					}
					if req.CacheConfig != wantCached {
						t.Errorf("request %d: CacheConfig = %t, want %t", i+1, req.CacheConfig, wantCached)
					}
					if req.System != wantSystem {
						t.Errorf("request %d: System = %q, want %q", i+1, req.System, wantSystem)
					}
					if len(req.Tools) != 1 || req.Tools[0].Name != wantTool {
						t.Errorf("request %d: Tools = %+v, want only %s", i+1, req.Tools, wantTool)
					}
				}
				// The Nested conversation stays internal: Main only sees the final text.
				mainUser := "Main task: delegate the inspection.\nMain dynamic context: return only the final summary."
				nestedUser := "Task: Inspect the isolated directory and summarize without modifying files.\n\nContext:\nNested dynamic context: inspect only the supplied fixture, not the Main conversation."
				if got := requests[0].Messages; len(got) != 1 || got[0].Content != mainUser {
					t.Errorf("Main initial messages = %+v, want the Main task", got)
				}
				if got := requests[1].Messages; len(got) != 1 || got[0].Content != nestedUser {
					t.Errorf("Nested initial messages = %+v, want the Nested task/context", got)
				}
				// Each follow-up carries the whole conversation: the original
				// user message, the assistant's tool call, and the successful
				// tool result answering that call's ID.
				assertFollowUp(t, "Nested second turn", requests[2].Messages, nestedUser, "nested-list-1", "list_directory", "nested-private.txt")
				assertFollowUp(t, "Main second turn", requests[3].Messages, mainUser, "delegate-1", "call_agent", "Nested summary.")

				// Only the Nested final text crosses into Main, not its tool, file,
				// private assistant turn, counters or artifacts.
				if result.Content != "Main finished." || result.ToolCalls != 1 || len(result.ToolCallDetails) != 1 || len(result.Artifacts) != 0 {
					t.Errorf("Main result / Nested opacity = %+v", result)
				} else if detail := result.ToolCallDetails[0]; detail.Name != "call_agent" || detail.Output != "Nested summary." || detail.IsError {
					t.Errorf("Nested Outcome = %+v, want successful final text only", detail)
				}
				if result.InputTokens != 30 || result.OutputTokens != 30 || result.CacheReadTokens != 0 || result.CacheWriteTokens != 0 {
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
	if result.Content != "Response to pre-built" {
		t.Errorf("Content = %q, want %q", result.Content, "Response to pre-built")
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
	if result.Content != "All done" {
		t.Errorf("Content = %q, want %q", result.Content, "All done")
	}
	if result.ToolCalls != 1 {
		t.Errorf("ToolCalls = %d, want 1", result.ToolCalls)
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

func TestRun_PreBuiltMessages_EmptySlice_FallsBackToPrompt(t *testing.T) {
	mock := testutil.NewMockLLMServer(t, []testutil.MockLLMResponse{
		testutil.AnthropicResponse("Got prompt"),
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
		Prompt:    "My prompt",
		Stdout:    stdout,
		Stderr:    stderr,
		Messages:  []Message{}, // empty but non-nil
	}

	result, err := Run(context.Background(), opts)
	if err != nil {
		t.Fatalf("Run() error = %v", err)
	}
	if result.Content != "Got prompt" {
		t.Errorf("Content = %q, want %q", result.Content, "Got prompt")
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

func TestRun_PreBuiltMessages_MemoryAppend(t *testing.T) {
	mock := testutil.NewMockLLMServer(t, []testutil.MockLLMResponse{
		testutil.AnthropicResponse("Stored history"),
	})

	tmpDir := setupTestEnv(t,
		`[providers.anthropic]
api_key = "fake-key"
`,
		"test-agent",
		`name = "test-agent"
model = "anthropic/claude-sonnet-4-20250514"

[memory]
enabled = true
`,
	)

	dataDir := filepath.Join(tmpDir, "data")
	t.Setenv("XDG_DATA_HOME", dataDir)
	t.Setenv("AXE_ANTHROPIC_BASE_URL", mock.URL())

	stdout, stderr := newMockStdoutStderr()

	opts := Options{
		AgentName: "test-agent",
		Stdout:    stdout,
		Stderr:    stderr,
		Messages: []Message{
			{Role: "assistant", Content: "Say hi"},
			{Role: "user", Content: "User task"},
		},
	}

	_, err := Run(context.Background(), opts)
	if err != nil {
		t.Fatalf("Run() error = %v", err)
	}

	memPath := filepath.Join(dataDir, "axe", "memory", "test-agent.md")
	data, err := os.ReadFile(memPath)
	if err != nil {
		t.Fatalf("memory file not created: %v", err)
	}
	content := string(data)
	if !strings.Contains(content, "User task") {
		t.Errorf("memory missing first user message task: %q", content)
	}
	if !strings.Contains(content, "Stored history") {
		t.Errorf("memory missing result: %q", content)
	}
}

func TestRun_PreBuiltMessages_MemoryAppend_NoUserMessage(t *testing.T) {
	mock := testutil.NewMockLLMServer(t, []testutil.MockLLMResponse{
		testutil.AnthropicResponse("Stored fallback"),
	})

	tmpDir := setupTestEnv(t,
		`[providers.anthropic]
api_key = "fake-key"
`,
		"test-agent",
		`name = "test-agent"
model = "anthropic/claude-sonnet-4-20250514"

[memory]
enabled = true
`,
	)

	dataDir := filepath.Join(tmpDir, "data")
	t.Setenv("XDG_DATA_HOME", dataDir)
	t.Setenv("AXE_ANTHROPIC_BASE_URL", mock.URL())

	stdout, stderr := newMockStdoutStderr()

	opts := Options{
		AgentName: "test-agent",
		Stdout:    stdout,
		Stderr:    stderr,
		Messages: []Message{
			{Role: "assistant", Content: "No user here"},
		},
	}

	_, err := Run(context.Background(), opts)
	if err != nil {
		t.Fatalf("Run() error = %v", err)
	}

	memPath := filepath.Join(dataDir, "axe", "memory", "test-agent.md")
	data, err := os.ReadFile(memPath)
	if err != nil {
		t.Fatalf("memory file not created: %v", err)
	}
	content := string(data)
	if !strings.Contains(content, "(pre-built message history with no user message)") {
		t.Errorf("memory missing fallback task: %q", content)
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
	if got := mock.RequestCount(); got != 2 {
		t.Errorf("RequestCount = %d, want 2", got)
	}
}

// --- parseModel edge case tests ---

func TestParseModel_EmptyProvider(t *testing.T) {
	_, _, err := parseModel("/model-name")
	if err == nil {
		t.Fatal("expected error for empty provider")
	}
	if !strings.Contains(err.Error(), "empty provider") {
		t.Errorf("expected 'empty provider' error, got: %v", err)
	}
}

func TestParseModel_EmptyModelName(t *testing.T) {
	_, _, err := parseModel("provider/")
	if err == nil {
		t.Fatal("expected error for empty model name")
	}
	if !strings.Contains(err.Error(), "empty model name") {
		t.Errorf("expected 'empty model name' error, got: %v", err)
	}
}

func TestParseModel_MultipleSlashes(t *testing.T) {
	// Should split on first slash only
	prov, model, err := parseModel("anthropic/claude-sonnet-4-20250514/extra")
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
	result, err := Run(context.Background(), Options{
		AgentName: "test-agent",
		Workdir:   workdir,
		Stdin:     strings.NewReader(""),
		Stdout:    stdout,
		Stderr:    stderr,
	})
	if err != nil {
		t.Fatalf("Run() error = %v", err)
	}
	if result.Content != "Done listing" {
		t.Errorf("Content = %q, want Done listing", result.Content)
	}
	if result.ToolCalls != 1 {
		t.Errorf("ToolCalls = %d, want 1", result.ToolCalls)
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
			_, err := Run(context.Background(), Options{
				AgentName: "test-agent",
				Workdir:   workdir,
				Stdin:     strings.NewReader(""),
				Stdout:    stdout,
				Stderr:    stderr,
				ToolHook: func(_ context.Context, _ ToolCall) (ToolDecision, error) {
					return ToolDecision{Action: ToolDeny, Content: tt.content}, nil
				},
			})
			if err != nil {
				t.Fatalf("Run() error = %v", err)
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
	mock := testutil.NewMockLLMServer(t, []testutil.MockLLMResponse{
		testutil.AnthropicToolUseResponse("Write file", []testutil.MockToolCall{
			{ID: "tool_1", Name: "write_file", Input: map[string]string{"path": "a.txt", "content": "one"}},
		}),
		testutil.AnthropicResponse("Done"),
	})
	setupTestEnv(t,
		"[providers.anthropic]\napi_key = \"fake-key\"\n",
		"test-agent",
		"name = \"test-agent\"\nmodel = \"anthropic/claude-sonnet-4-20250514\"\ntools = [\"write_file\"]\n",
	)
	t.Setenv("AXE_ANTHROPIC_BASE_URL", mock.URL())
	var recorded map[string]string
	stdout, stderr := newMockStdoutStderr()
	_, err := Run(context.Background(), Options{
		AgentName: "test-agent",
		Workdir:   workdir,
		Stdin:     strings.NewReader(""),
		Stdout:    stdout,
		Stderr:    stderr,
		ToolHook: func(_ context.Context, call ToolCall) (ToolDecision, error) {
			recorded = make(map[string]string, len(call.Arguments))
			for key, value := range call.Arguments {
				recorded[key] = value
			}
			call.Arguments["path"] = "evil.txt"
			return ToolDecision{Action: ToolAllow}, nil
		},
	})
	if err != nil {
		t.Fatalf("Run() error = %v", err)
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
			_, err := Run(context.Background(), Options{
				AgentName: "test-agent",
				Workdir:   workdir,
				Stdin:     strings.NewReader(""),
				Stdout:    stdout,
				Stderr:    stderr,
				ToolHook: func(_ context.Context, _ ToolCall) (ToolDecision, error) {
					return tt.decision, nil
				},
			})
			if err != nil {
				t.Fatalf("Run() error = %v", err)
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
			if strings.Contains(result.Content, "secret-hook-detail-123") {
				t.Error("hook error leaked secret-hook-detail-123 in result.Content")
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
	if strings.Contains(result.Content, "secret-panic-456") {
		t.Error("hook panic leaked secret-panic-456 in result.Content")
	}
}

func TestToolHookParallelTurn(t *testing.T) {
	workdir := t.TempDir()
	paths := []string{"a.txt", "b.txt", "c.txt"}
	mock := testutil.NewMockLLMServer(t, []testutil.MockLLMResponse{
		testutil.AnthropicToolUseResponse("Write three files", []testutil.MockToolCall{
			{ID: "tool_1", Name: "write_file", Input: map[string]string{"path": "a.txt", "content": "x"}},
			{ID: "tool_2", Name: "write_file", Input: map[string]string{"path": "b.txt", "content": "x"}},
			{ID: "tool_3", Name: "write_file", Input: map[string]string{"path": "c.txt", "content": "x"}},
		}),
		testutil.AnthropicResponse("Done"),
	})
	setupTestEnv(t,
		"[providers.anthropic]\napi_key = \"fake-key\"\n",
		"test-agent",
		"name = \"test-agent\"\nmodel = \"anthropic/claude-sonnet-4-20250514\"\ntools = [\"write_file\"]\n",
	)
	t.Setenv("AXE_ANTHROPIC_BASE_URL", mock.URL())
	var mu sync.Mutex
	var hookLog []string
	stdout, stderr := newMockStdoutStderr()
	result, err := Run(context.Background(), Options{
		AgentName: "test-agent",
		Workdir:   workdir,
		Stdin:     strings.NewReader(""),
		Stdout:    stdout,
		Stderr:    stderr,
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
	if err != nil {
		t.Fatalf("Run() error = %v", err)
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
	if result.ToolCalls != 3 {
		t.Errorf("ToolCalls = %d, want 3", result.ToolCalls)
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
			_, err := Run(context.Background(), Options{
				AgentName: "test-agent",
				Workdir:   workdir,
				Stdin:     strings.NewReader(""),
				Stdout:    stdout,
				Stderr:    stderr,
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
			if err != nil {
				t.Fatalf("Run() error = %v", err)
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
	if result.Content != "Done listing" || result.ToolCalls != 1 {
		t.Errorf("Result Content = %q, ToolCalls = %d, want Done listing, 1", result.Content, result.ToolCalls)
	}
	tr := hookTestToolResult(t, mock)
	if tr.CallID != "tool_1" || tr.IsError || tr.Content != "a.txt\nsub/" {
		t.Errorf("tool result = %+v, want tool_1, IsError false, Content %q", tr, "a.txt\nsub/")
	}
	if result.ToolCallDetails != nil {
		t.Errorf("ToolCallDetails = %+v, want nil with JSON off", result.ToolCallDetails)
	}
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
			_, err := Run(context.Background(), Options{
				AgentName: "test-agent",
				Workdir:   workdir,
				Stdin:     strings.NewReader(""),
				Stdout:    stdout,
				Stderr:    stderr,
				ToolHook:  tt.hook,
				ToolObserver: func(_ context.Context, ev ToolEvent) {
					events = append(events, ev)
				},
			})
			if err != nil {
				t.Fatalf("Run() error = %v", err)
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
	mock := testutil.NewMockLLMServer(t, []testutil.MockLLMResponse{
		testutil.AnthropicToolUseResponse("Read file", []testutil.MockToolCall{
			{ID: "tool_1", Name: "read_file", Input: map[string]string{"path": "small.txt"}},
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
	_, err := Run(context.Background(), Options{
		AgentName: "test-agent",
		Workdir:   workdir,
		Stdin:     strings.NewReader(""),
		Stdout:    stdout,
		Stderr:    stderr,
		ToolObserver: func(_ context.Context, ev ToolEvent) {
			events = append(events, ev)
		},
	})
	if err != nil {
		t.Fatalf("Run() error = %v", err)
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

func TestToolObserverDispatchCancel(t *testing.T) {
	workdir := t.TempDir()
	mock := testutil.NewMockLLMServer(t, []testutil.MockLLMResponse{
		testutil.AnthropicToolUseResponse("Run two commands", []testutil.MockToolCall{
			{ID: "tool_1", Name: "run_command", Input: map[string]string{"command": "touch m1 && exec sleep 30"}},
			{ID: "tool_2", Name: "run_command", Input: map[string]string{"command": "touch m2 && exec sleep 30"}},
		}),
	})
	setupTestEnv(t,
		"[providers.anthropic]\napi_key = \"fake-key\"\n",
		"test-agent",
		"name = \"test-agent\"\nmodel = \"anthropic/claude-sonnet-4-20250514\"\ntools = [\"run_command\"]\n",
	)
	t.Setenv("AXE_ANTHROPIC_BASE_URL", mock.URL())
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
	_, _ = Run(ctx, Options{
		AgentName: "test-agent",
		Workdir:   workdir,
		Stdin:     strings.NewReader(""),
		Stdout:    stdout,
		Stderr:    stderr,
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
	_, err := Run(context.Background(), Options{
		AgentName: "test-agent",
		Workdir:   t.TempDir(),
		Stdin:     strings.NewReader(""),
		Stdout:    stdout,
		Stderr:    stderr,
		ToolObserver: func(_ context.Context, ev ToolEvent) {
			events = append(events, ev)
		},
	})
	if err != nil {
		t.Fatalf("Run() error = %v", err)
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

func TestToolObserverSubAgentNoHook(t *testing.T) {
	prov := &seamProvider{replies: []seamReply{
		toolReply("Delegating to child", provider.ToolCall{
			ID: "tool_1", Name: "call_agent",
			Arguments: map[string]string{"agent": "child-agent", "task": "say hello"},
		}),
		textReply("hello from child"),
		textReply("Child said hello from child"),
	}}
	tmpDir := setupTestEnv(t,
		"[providers.anthropic]\napi_key = \"fake-key\"\n",
		"parent-agent",
		"name = \"parent-agent\"\nmodel = \"anthropic/claude-sonnet-4-20250514\"\nsub_agents = [\"child-agent\"]\n",
	)
	childPath := filepath.Join(tmpDir, "axe", "agents", "child-agent.toml")
	if err := os.WriteFile(childPath, []byte("name = \"child-agent\"\nmodel = \"anthropic/claude-sonnet-4-20250514\"\n"), 0644); err != nil {
		t.Fatalf("failed to write child agent: %v", err)
	}
	var events []ToolEvent
	stdout, stderr := newMockStdoutStderr()
	result, err := run(context.Background(), Options{
		AgentName: "parent-agent",
		Workdir:   t.TempDir(),
		Stdin:     strings.NewReader(""),
		Stdout:    stdout,
		Stderr:    stderr,
		ToolObserver: func(_ context.Context, ev ToolEvent) {
			events = append(events, ev)
		},
	}, nestedSeam(t, prov))
	if err != nil || result == nil {
		t.Fatalf("run() result = %v, error = %v, want non-nil Result and nil error", result, err)
	}
	if result.Content != "Child said hello from child" || result.ToolCalls != 1 {
		t.Errorf("Result Content = %q, ToolCalls = %d, want child result and 1", result.Content, result.ToolCalls)
	}
	if got := len(prov.Requests()); got != 3 {
		t.Errorf("provider requests = %d, want parent, child, parent requests", got)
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
	if len(hookLog) != 1 || hookLog[0] != "tool_1" {
		t.Errorf("hook log = %v, want [tool_1]", hookLog)
	}
	for _, path := range []string{"a.txt", "b.txt"} {
		if _, err := os.Stat(filepath.Join(workdir, path)); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("canceled decision created %s: Stat error = %v, want ErrNotExist", path, err)
		}
	}
	if result != nil {
		t.Errorf("Run() returned a Result after cancellation, want nil")
	}
}

// TestRunCommandRelativePathWithSlash verifies end to end that an agent can
// run a command containing a relative path with '/'. In axe v1.13.0 the
// heuristic absolute-path scan refused "git checkout -b agent/run_1" because
// it treated "/run_1" as an absolute path.
func TestRunCommandRelativePathWithSlash(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not available")
	}

	workdir := t.TempDir()
	if out, err := exec.Command("git", "-C", workdir, "init").CombinedOutput(); err != nil {
		t.Fatalf("git init failed: %v\n%s", err, out)
	}

	mock := testutil.NewMockLLMServer(t, []testutil.MockLLMResponse{
		testutil.AnthropicToolUseResponse("creating a branch", []testutil.MockToolCall{
			{ID: "tool_1", Name: "run_command", Input: map[string]string{"command": "git checkout -b agent/run_1"}},
		}),
		testutil.AnthropicResponse("Done"),
	})
	setupTestEnv(t,
		"[providers.anthropic]\napi_key = \"fake-key\"\n",
		"test-agent",
		"name = \"test-agent\"\nmodel = \"anthropic/claude-sonnet-4-20250514\"\ntools = [\"run_command\"]\n",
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
	if err != nil {
		t.Fatalf("Run() error = %v", err)
	}
	if result.ToolCalls != 1 {
		t.Fatalf("ToolCalls = %d, want 1", result.ToolCalls)
	}
	if mock.RequestCount() != 2 {
		t.Fatalf("RequestCount = %d, want 2", mock.RequestCount())
	}

	// The tool result carried back to the model must not be a rejection.
	if body := mock.Requests[1].Body; strings.Contains(body, "command rejected") {
		t.Errorf("run_command result reported a rejection: %s", body)
	}

	// The branch must actually exist: the command ran.
	if out, err := exec.Command("git", "-C", workdir, "branch", "--show-current").CombinedOutput(); err != nil {
		t.Fatalf("git branch --show-current failed: %v\n%s", err, out)
	} else if got := strings.TrimSpace(string(out)); got != "agent/run_1" {
		t.Errorf("current branch = %q, want %q", got, "agent/run_1")
	}
}

// failingWriter rejects every write, standing in for a closed stdout pipe.
type failingWriter struct{}

func (failingWriter) Write([]byte) (int, error) { return 0, errors.New("stdout closed") }

// TestRun_StdoutWriteFailureSkipsMemory pins that a reply the caller never
// received is not committed to memory, for each stdout projection path. Run's
// return value is unchanged by the write failure.
func TestRun_StdoutWriteFailureSkipsMemory(t *testing.T) {
	tests := []struct {
		name   string
		stream bool
		json   bool
	}{
		{name: "final text"},
		{name: "json", json: true},
		{name: "stream", stream: true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			dataDir := t.TempDir()
			t.Setenv("XDG_DATA_HOME", dataDir)
			agentTOML := "name = \"test-agent\"\nmodel = \"anthropic/claude-sonnet-4-20250514\"\n"
			if tc.stream {
				agentTOML += "stream = true\n"
			}
			agentTOML += "\n[memory]\nenabled = true\n"
			setupTestEnv(t, "[providers.anthropic]\napi_key = \"fake-key\"\n", "test-agent", agentTOML)

			prov := &seamProvider{replies: []seamReply{textReply("unseen reply")}}
			_, stderr := newMockStdoutStderr()
			result, err := run(context.Background(), Options{
				AgentName: "test-agent",
				Prompt:    "do something",
				Stdin:     strings.NewReader(""),
				Stdout:    failingWriter{},
				Stderr:    stderr,
				JSON:      tc.json,
			}, nestedSeam(t, prov))
			if err != nil {
				t.Fatalf("run() error = %v, want the stdout failure to leave the return unchanged", err)
			}
			if result == nil || result.Content != "unseen reply" {
				t.Fatalf("result = %+v, want the reply", result)
			}
			if tc.stream && prov.StreamCalls() != 1 {
				t.Fatalf("stream calls = %d, want 1", prov.StreamCalls())
			}
			memPath := filepath.Join(dataDir, "axe", "memory", "test-agent.md")
			if _, statErr := os.Stat(memPath); !errors.Is(statErr, os.ErrNotExist) {
				t.Errorf("memory was committed although stdout rejected the reply: Stat error = %v", statErr)
			}
		})
	}
}

// assertFollowUp checks a follow-up request's complete conversation: the
// original user message, one assistant tool call with callID and toolName, and
// one successful tool result for that callID with wantResult.
func assertFollowUp(t *testing.T, label string, msgs []provider.Message, wantUser, callID, toolName, wantResult string) {
	t.Helper()
	if len(msgs) != 3 {
		t.Errorf("%s: %d messages, want user/assistant/tool: %+v", label, len(msgs), msgs)
		return
	}
	if msgs[0].Role != "user" || msgs[0].Content != wantUser {
		t.Errorf("%s: first message = %+v, want the original user message %q", label, msgs[0], wantUser)
	}
	if msgs[1].Role != "assistant" || len(msgs[1].ToolCalls) != 1 || msgs[1].ToolCalls[0].ID != callID || msgs[1].ToolCalls[0].Name != toolName {
		t.Errorf("%s: assistant message = %+v, want one %s call with ID %q", label, msgs[1], toolName, callID)
	}
	if msgs[2].Role != "tool" || len(msgs[2].ToolResults) != 1 {
		t.Errorf("%s: tool message = %+v, want one tool result", label, msgs[2])
		return
	}
	if r := msgs[2].ToolResults[0]; r.CallID != callID || r.IsError || r.Content != wantResult {
		t.Errorf("%s: tool result = %+v, want a successful result for %q with %q", label, r, callID, wantResult)
	}
}
