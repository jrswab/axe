package runner

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jrswab/axe/internal/agent"
	"github.com/jrswab/axe/internal/artifact"
	"github.com/jrswab/axe/internal/budget"
	"github.com/jrswab/axe/internal/config"
	"github.com/jrswab/axe/internal/emptyreply"
	"github.com/jrswab/axe/internal/memory"
	"github.com/jrswab/axe/internal/provider"
	"github.com/jrswab/axe/internal/tool"
)

// seamReply is one scripted provider reply.
type seamReply struct {
	resp *provider.Response
	err  error
}

// seamProvider is the injected provider function's return value: it records
// every request and serves scripted replies, so Nested Runs can be exercised
// without an HTTP server. It implements provider.StreamProvider so tests can
// exercise the streaming path a Nested Run's own TOML selects.
type seamProvider struct {
	mu       sync.Mutex
	requests []provider.Request
	replies  []seamReply
	send     func(context.Context, *provider.Request) (*provider.Response, error)

	streamCalls   int
	constructions []seamConstruction
	// beforeStreamDone, when set, runs as the stream drain asks for the Done
	// event, after every text event was consumed.
	beforeStreamDone func()
}

// seamConstruction is one call into the injected provider function: the
// provider name, API key and base URL the run resolved.
type seamConstruction struct {
	name    string
	apiKey  string
	baseURL string
}

// SendStream satisfies provider.StreamProvider. It records the request and
// serves the next scripted reply as stream events, so a run that streams can be
// asserted through the same seam as a run that sends.
func (p *seamProvider) SendStream(ctx context.Context, req *provider.Request) (*provider.EventStream, error) {
	p.mu.Lock()
	p.streamCalls++
	p.requests = append(p.requests, *req)
	send := p.send
	beforeDone := p.beforeStreamDone
	index := len(p.requests) - 1
	p.mu.Unlock()

	if send != nil {
		resp, err := send(ctx, req)
		if err != nil {
			return nil, err
		}
		return scriptedStream(resp, beforeDone), nil
	}

	p.mu.Lock()
	defer p.mu.Unlock()
	if index >= len(p.replies) {
		return nil, fmt.Errorf("unexpected provider stream request %d", index+1)
	}
	reply := p.replies[index]
	if reply.err != nil {
		return nil, reply.err
	}
	resp := *reply.resp
	if resp.Model == "" {
		resp.Model = req.Model
	}
	return scriptedStream(&resp, beforeDone), nil
}

// scriptedStream turns a scripted response into the text and done events the
// streaming path drains. beforeDone, if non-nil, runs just before the Done
// event is emitted.
func scriptedStream(resp *provider.Response, beforeDone func()) *provider.EventStream {
	events := []provider.StreamEvent{}
	if resp.Content != "" {
		events = append(events, provider.StreamEvent{Type: provider.StreamEventText, Text: resp.Content})
	}
	for _, call := range resp.ToolCalls {
		input, _ := json.Marshal(call.Arguments)
		events = append(events,
			provider.StreamEvent{Type: provider.StreamEventToolStart, ToolCallID: call.ID, ToolName: call.Name},
			provider.StreamEvent{Type: provider.StreamEventToolDelta, ToolCallID: call.ID, ToolInput: string(input)},
			provider.StreamEvent{Type: provider.StreamEventToolEnd, ToolCallID: call.ID},
		)
	}
	events = append(events, provider.StreamEvent{
		Type:             provider.StreamEventDone,
		InputTokens:      resp.InputTokens,
		OutputTokens:     resp.OutputTokens,
		CacheReadTokens:  resp.CacheReadTokens,
		CacheWriteTokens: resp.CacheWriteTokens,
		Cost:             resp.Cost,
		StopReason:       resp.StopReason,
		CacheStatus:      resp.CacheStatus,
	})
	next := 0
	return provider.NewEventStream(io.NopCloser(strings.NewReader("")), func() (provider.StreamEvent, error) {
		if next >= len(events) {
			return provider.StreamEvent{}, io.EOF
		}
		ev := events[next]
		next++
		if ev.Type == provider.StreamEventDone && beforeDone != nil {
			beforeDone()
		}
		return ev, nil
	})
}

func (p *seamProvider) StreamCalls() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.streamCalls
}

func (p *seamProvider) Constructions() []seamConstruction {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]seamConstruction(nil), p.constructions...)
}

func (p *seamProvider) Send(ctx context.Context, req *provider.Request) (*provider.Response, error) {
	p.mu.Lock()
	p.requests = append(p.requests, *req)
	send := p.send
	index := len(p.requests) - 1
	p.mu.Unlock()

	if send != nil {
		return send(ctx, req)
	}
	if index >= len(p.replies) {
		return nil, fmt.Errorf("unexpected provider request %d", index+1)
	}
	reply := p.replies[index]
	if reply.err != nil {
		return nil, reply.err
	}
	resp := *reply.resp
	if resp.Model == "" {
		resp.Model = req.Model
	}
	return &resp, nil
}

func (p *seamProvider) Requests() []provider.Request {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]provider.Request(nil), p.requests...)
}

func textReply(content string) seamReply {
	return seamReply{resp: &provider.Response{Content: content, StopReason: "end_turn"}}
}

func toolReply(content string, calls ...provider.ToolCall) seamReply {
	return seamReply{resp: &provider.Response{Content: content, ToolCalls: calls, StopReason: "tool_use"}}
}

func errReply(err error) seamReply {
	return seamReply{err: err}
}

// nestedSeam returns the injected provider function used by the Nested Run
// tests. It records the resolved provider name, API key and base URL so
// credential isolation can be asserted, and fails the test when the run
// resolves a different provider.
func nestedSeam(t *testing.T, prov *seamProvider) newProviderFunc {
	t.Helper()
	return func(s provider.Settings) (provider.Provider, error) {
		providerName := s.Provider
		prov.mu.Lock()
		prov.constructions = append(prov.constructions, seamConstruction{name: providerName, apiKey: s.APIKey, baseURL: s.BaseURL})
		prov.mu.Unlock()
		if providerName != "anthropic" {
			t.Errorf("nested provider = %q, want anthropic", providerName)
		}
		return prov, nil
	}
}

// nestedAgentEnv writes an agent definition into an isolated XDG config dir.
func nestedAgentEnv(t *testing.T, agentName, agentTOML string) {
	t.Helper()
	setupTestEnv(t, "[providers.anthropic]\napi_key = \"fake-key\"\n", agentName, agentTOML)
	t.Setenv("ANTHROPIC_API_KEY", "test-key")
}

// callNested executes one Nested Run through the moved entry point.
func callNested(t *testing.T, prov *seamProvider, agentName, task, taskContext string, ceil ceiling) provider.ToolResult {
	t.Helper()
	ceil.ctx = context.Background()
	return executeCallAgent(nestedRun{
		call: provider.ToolCall{
			ID:   "nested-call",
			Name: tool.CallAgentToolName,
			Arguments: map[string]string{
				"agent":   agentName,
				"task":    task,
				"context": taskContext,
			},
		},
		allowedAgents: []string{agentName},
		globalConfig:  &config.GlobalConfig{},
		stderr:        io.Discard,
		newProvider:   nestedSeam(t, prov),
		ceiling:       ceil,
	})
}

// --- Argument and depth validation ---

func TestNested_DepthLimitReached(t *testing.T) {
	got := executeCallAgent(nestedRun{
		call: provider.ToolCall{
			ID:        "test-4",
			Name:      tool.CallAgentToolName,
			Arguments: map[string]string{"agent": "helper", "task": "do something"},
		},
		allowedAgents: []string{"helper"},
		ceiling:       ceiling{ctx: context.Background(), depth: 4, maxDepth: 3},
	})
	if !got.IsError {
		t.Fatal("expected IsError=true for depth limit")
	}
	want := fmt.Sprintf("Error [ceiling]: sub-agent \"helper\" failed - maximum sub-agent depth (%d) reached. You may retry or proceed without this result.", 3)
	if got.Content != want {
		t.Errorf("Content = %q, want %q", got.Content, want)
	}
	if got.CallID != "test-4" {
		t.Errorf("CallID = %q, want %q", got.CallID, "test-4")
	}
}

func TestNested_AgentNotFound(t *testing.T) {
	setupTestEnv(t, "[providers.anthropic]\napi_key = \"fake-key\"\n", "unused", "name = \"unused\"\nmodel = \"anthropic/claude-sonnet-4-20250514\"\n")
	prov := &seamProvider{}
	got := executeCallAgent(nestedRun{
		call: provider.ToolCall{
			ID:        "test-5",
			Name:      tool.CallAgentToolName,
			Arguments: map[string]string{"agent": "nonexistent", "task": "do something"},
		},
		allowedAgents: []string{"nonexistent"},
		globalConfig:  &config.GlobalConfig{},
		stderr:        io.Discard,
		newProvider:   nestedSeam(t, prov),
		ceiling:       ceiling{ctx: context.Background(), maxDepth: 3},
	})
	if !got.IsError {
		t.Fatal("expected IsError=true for missing agent")
	}
	if !strings.HasPrefix(got.Content, "Error [config]:") {
		t.Errorf("Content = %q, want it to start with %q", got.Content, "Error [config]:")
	}
	if !strings.Contains(got.Content, "failed to load agent") {
		t.Errorf("Content = %q, want to contain 'failed to load agent'", got.Content)
	}
	if got.CallID != "test-5" {
		t.Errorf("CallID = %q, want %q", got.CallID, "test-5")
	}
	if len(prov.Requests()) != 0 {
		t.Error("missing agent reached the provider")
	}
}

// --- Execution through the injected provider seam ---

func TestNested_UsesInjectedProvider(t *testing.T) {
	nestedAgentEnv(t, "helper", `name = "helper"
model = "anthropic/claude-sonnet-4-20250514"
system_prompt = "You are a helper."
`)
	prov := &seamProvider{replies: []seamReply{textReply("Sub-agent result here")}}

	got := callNested(t, prov, "helper", "say hello", "", ceiling{maxDepth: 3})
	if got.IsError {
		t.Fatalf("expected IsError=false, got error: %s", got.Content)
	}
	if got.Content != "Sub-agent result here" {
		t.Errorf("Content = %q, want %q", got.Content, "Sub-agent result here")
	}
	if got.CallID != "nested-call" {
		t.Errorf("CallID = %q, want %q", got.CallID, "nested-call")
	}

	requests := prov.Requests()
	if len(requests) != 1 {
		t.Fatalf("provider requests = %d, want 1", len(requests))
	}
	if requests[0].Model != "claude-sonnet-4-20250514" {
		t.Errorf("Request.Model = %q, want the sub-agent's model", requests[0].Model)
	}
	if requests[0].System != "You are a helper." {
		t.Errorf("Request.System = %q, want the sub-agent's system prompt", requests[0].System)
	}
}

func TestNested_WithContext(t *testing.T) {
	nestedAgentEnv(t, "helper", "name = \"helper\"\nmodel = \"anthropic/claude-sonnet-4-20250514\"\n")
	prov := &seamProvider{replies: []seamReply{textReply("done")}}

	got := callNested(t, prov, "helper", "analyze code", "The code is in main.go", ceiling{maxDepth: 3})
	if got.IsError {
		t.Fatalf("expected IsError=false, got error: %s", got.Content)
	}
	requests := prov.Requests()
	if len(requests) != 1 || len(requests[0].Messages) != 1 {
		t.Fatalf("requests = %+v, want one request with one message", requests)
	}
	content := requests[0].Messages[0].Content
	if !strings.Contains(content, "Task: analyze code") {
		t.Errorf("user message missing task: %q", content)
	}
	if !strings.Contains(content, "Context:\nThe code is in main.go") {
		t.Errorf("user message missing context: %q", content)
	}
}

func TestNested_WithoutContext(t *testing.T) {
	nestedAgentEnv(t, "helper", "name = \"helper\"\nmodel = \"anthropic/claude-sonnet-4-20250514\"\n")
	prov := &seamProvider{replies: []seamReply{textReply("done")}}

	got := callNested(t, prov, "helper", "analyze code", "", ceiling{maxDepth: 3})
	if got.IsError {
		t.Fatalf("expected IsError=false, got error: %s", got.Content)
	}
	content := prov.Requests()[0].Messages[0].Content
	if !strings.Contains(content, "Task: analyze code") {
		t.Errorf("user message missing task: %q", content)
	}
	if strings.Contains(content, "Context:") {
		t.Errorf("user message should not contain Context section: %q", content)
	}
}

func TestNested_ParamsPresence(t *testing.T) {
	tests := []struct {
		name          string
		params        string
		wantTemp      float64
		wantTempSet   bool
		wantEffortRaw string
	}{
		{name: "explicit zero", params: "[params]\ntemperature = 0.0", wantTempSet: true},
		{name: "nonzero", params: "[params]\ntemperature = 0.7", wantTemp: 0.7, wantTempSet: true},
		{name: "reasoning effort low", params: "[params]\nreasoning_effort = \"low\"", wantEffortRaw: "low"},
		{name: "unset"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			nestedAgentEnv(t, "helper", "name = \"helper\"\nmodel = \"anthropic/claude-sonnet-4-20250514\"\n"+tt.params)
			prov := &seamProvider{replies: []seamReply{textReply("done")}}

			got := callNested(t, prov, "helper", "say hello", "", ceiling{maxDepth: 3})
			if got.IsError {
				t.Fatalf("Nested Run error = %s", got.Content)
			}
			req := prov.Requests()[0]
			if req.Temperature != tt.wantTemp || req.TemperatureSet != tt.wantTempSet {
				t.Errorf("Temperature = %g (set %t), want %g (set %t)", req.Temperature, req.TemperatureSet, tt.wantTemp, tt.wantTempSet)
			}
			if req.ReasoningEffort != tt.wantEffortRaw {
				t.Errorf("ReasoningEffort = %q, want %q", req.ReasoningEffort, tt.wantEffortRaw)
			}
		})
	}
}

func TestNested_CacheChoicePerTurn(t *testing.T) {
	tests := []struct {
		name       string
		params     string
		wantCached bool
	}{
		{name: "omitted", wantCached: true},
		{name: "true", params: "[params]\ncache_enabled = true\n", wantCached: true},
		{name: "false", params: "[params]\ncache_enabled = false\n", wantCached: false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Arrange: a real, read-only builtin lists only an isolated fixture.
			workdir := t.TempDir()
			if err := os.WriteFile(filepath.Join(workdir, "entry.txt"), []byte("fixture"), 0600); err != nil {
				t.Fatal(err)
			}
			nestedAgentEnv(t, "cache-helper", fmt.Sprintf(`name = "cache-helper"
model = "anthropic/claude-sonnet-4-20250514"
system_prompt = "You are a cache-choice helper."
workdir = %q
max_turns = 2
tools = ["list_directory"]
%s`, workdir, tt.params))
			prov := &seamProvider{replies: []seamReply{
				toolReply("Inspecting the fixture.", provider.ToolCall{ID: "list-1", Name: "list_directory", Arguments: map[string]string{"path": "."}}),
				textReply("Inspection complete."),
			}}

			// Act through the Nested Run entry, allowing its normal two-turn loop.
			got := callNested(t, prov, "cache-helper",
				"List the isolated fixture and summarize its contents without modifying any files or reading outside the fixture directory.",
				"This is dynamic Nested context, not a static instruction. Preserve it in the conversation throughout the tool turn.",
				ceiling{maxDepth: 3})
			if got.IsError || got.Content != "Inspection complete." {
				t.Fatalf("Nested Outcome = %+v, want successful final text", got)
			}

			requests := prov.Requests()
			if len(requests) != 2 {
				t.Fatalf("request count = %d, want 2", len(requests))
			}
			wantUser := "Task: List the isolated fixture and summarize its contents without modifying any files or reading outside the fixture directory.\n\nContext:\nThis is dynamic Nested context, not a static instruction. Preserve it in the conversation throughout the tool turn."
			wantMessages := []provider.Message{
				{Role: "user", Content: wantUser},
				{Role: "user", Content: wantUser},
			}
			for turn, req := range requests {
				if req.CacheConfig != tt.wantCached {
					t.Errorf("turn %d: CacheConfig = %t, want %t", turn+1, req.CacheConfig, tt.wantCached)
				}
				if req.System != "You are a cache-choice helper." {
					t.Errorf("turn %d: System = %q, want the sub-agent's static prompt", turn+1, req.System)
				}
				if len(req.Tools) != 1 || req.Tools[0].Name != "list_directory" {
					t.Errorf("turn %d: Tools = %+v, want only list_directory", turn+1, req.Tools)
				}
				if !reflect.DeepEqual(req.Messages[:1], wantMessages[:1]) {
					t.Errorf("turn %d: first message = %+v, want %+v", turn+1, req.Messages[0], wantMessages[0])
				}
			}
			// The second turn preserves the dynamic conversation: assistant tool
			// call plus its tool result.
			second := requests[1].Messages
			if len(second) != 3 {
				t.Fatalf("turn 2 messages = %d, want 3", len(second))
			}
			if second[1].Role != "assistant" || len(second[1].ToolCalls) != 1 || second[1].ToolCalls[0].ID != "list-1" {
				t.Errorf("turn 2 assistant message = %+v, want the tool call", second[1])
			}
			if second[2].Role != "tool" || len(second[2].ToolResults) != 1 || second[2].ToolResults[0].Content != "entry.txt" {
				t.Errorf("turn 2 tool message = %+v, want the list result", second[2])
			}
		})
	}
}

func TestNested_DynamicContextOutsideStaticPrefix(t *testing.T) {
	cases := []struct {
		name, task, taskContext, assistant, callID, path, result, final string
	}{
		{
			name:        "long task and context",
			task:        "First task: " + strings.Repeat("inspect the alpha fixture carefully; ", 6),
			taskContext: "First context: " + strings.Repeat("alpha detail remains dynamic; ", 6),
			assistant:   "Private alpha inspection.",
			callID:      "alpha-call",
			path:        "alpha",
			result:      "alpha-entry.txt",
			final:       "Alpha outcome.",
		},
		{
			name:      "different task without context",
			task:      "Second task: inspect the beta fixture instead.",
			assistant: "Private beta inspection.",
			callID:    "beta-call",
			path:      "beta",
			result:    "beta-entry.txt",
			final:     "Beta outcome.",
		},
	}
	for _, cacheEnabled := range []bool{true, false} {
		t.Run(fmt.Sprintf("cache_enabled=%t", cacheEnabled), func(t *testing.T) {
			workdir := t.TempDir()
			var replies []seamReply
			for _, tc := range cases {
				if err := os.Mkdir(filepath.Join(workdir, tc.path), 0700); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(workdir, tc.path, tc.result), []byte("private fixture"), 0600); err != nil {
					t.Fatal(err)
				}
				replies = append(replies,
					toolReply(tc.assistant, provider.ToolCall{ID: tc.callID, Name: "list_directory", Arguments: map[string]string{"path": tc.path}}),
					textReply(tc.final),
				)
			}
			nestedAgentEnv(t, "prefix-helper", fmt.Sprintf(`name = "prefix-helper"
model = "anthropic/claude-sonnet-4-20250514"
system_prompt = "Static helper instructions."
workdir = %q
max_turns = 2
tools = ["list_directory"]
[params]
cache_enabled = %t
`, workdir, cacheEnabled))
			prov := &seamProvider{replies: replies}

			for _, tc := range cases {
				got := callNested(t, prov, "prefix-helper", tc.task, tc.taskContext, ceiling{maxDepth: 3})
				want := provider.ToolResult{CallID: "nested-call", Content: tc.final}
				if got != want {
					t.Errorf("%s: Nested Outcome = %+v, want final text only %+v", tc.name, got, want)
				}
			}

			requests := prov.Requests()
			if len(requests) != 2*len(cases) {
				t.Fatalf("request count = %d, want %d", len(requests), 2*len(cases))
			}
			var firstSystem string
			var firstTools []provider.Tool
			for i, req := range requests {
				tc := cases[i/2]
				if req.CacheConfig != cacheEnabled {
					t.Errorf("request %d: CacheConfig = %t, want %t", i+1, req.CacheConfig, cacheEnabled)
				}
				if req.System != "Static helper instructions." {
					t.Errorf("request %d: System = %q, want the static prompt", i+1, req.System)
				}
				if i == 0 {
					firstSystem, firstTools = req.System, req.Tools
				} else if req.System != firstSystem || !reflect.DeepEqual(req.Tools, firstTools) {
					t.Errorf("request %d: static prefix changed across turns or Nested Runs", i+1)
				}

				user := "Task: " + tc.task
				if tc.taskContext != "" {
					user += "\n\nContext:\n" + tc.taskContext
				}
				if len(req.Messages) == 0 || req.Messages[0].Content != user {
					t.Errorf("%s turn %d: first message = %+v, want %q", tc.name, i%2+1, req.Messages, user)
				}
				if i%2 == 0 {
					if len(req.Messages) != 1 {
						t.Errorf("%s turn 1: messages = %d, want the task only", tc.name, len(req.Messages))
					}
					continue
				}
				if len(req.Messages) != 3 {
					t.Fatalf("%s turn 2: messages = %d, want 3", tc.name, len(req.Messages))
				}
				assistant := req.Messages[1]
				if assistant.Role != "assistant" || assistant.Content != tc.assistant || len(assistant.ToolCalls) != 1 || assistant.ToolCalls[0].ID != tc.callID {
					t.Errorf("%s turn 2: assistant message = %+v", tc.name, assistant)
				}
				toolMsg := req.Messages[2]
				if toolMsg.Role != "tool" || len(toolMsg.ToolResults) != 1 || toolMsg.ToolResults[0].Content != tc.result {
					t.Errorf("%s turn 2: tool message = %+v", tc.name, toolMsg)
				}
			}
		})
	}
}

// --- Failure projection ---

func TestNested_ProviderErrorProjection(t *testing.T) {
	nestedAgentEnv(t, "helper", "name = \"helper\"\nmodel = \"anthropic/claude-sonnet-4-20250514\"\n")
	provErr := &provider.ProviderError{Category: provider.ErrCategoryServer, Status: 500, Message: "Internal server error"}
	prov := &seamProvider{replies: []seamReply{errReply(provErr)}}

	got := callNested(t, prov, "helper", "do something", "", ceiling{maxDepth: 3})
	want := `Error [runtime]: sub-agent "helper" failed - server: Internal server error. You may retry or proceed without this result.`
	if got != (provider.ToolResult{CallID: "nested-call", Content: want, IsError: true}) {
		t.Errorf("Nested failure = %+v, want %+v", got, want)
	}
	if len(prov.Requests()) != 1 {
		t.Errorf("provider attempts = %d, want 1 (this agent sets no [retry] block)", len(prov.Requests()))
	}
}

func TestNested_MaxTurns(t *testing.T) {
	nestedAgentEnv(t, "helper", `name = "helper"
model = "anthropic/claude-sonnet-4-20250514"
max_turns = 2
tools = ["list_directory"]
`)
	prov := &seamProvider{replies: []seamReply{
		toolReply("Tool call", provider.ToolCall{ID: "tool_1", Name: "list_directory", Arguments: map[string]string{"path": "."}}),
		toolReply("Tool call", provider.ToolCall{ID: "tool_2", Name: "list_directory", Arguments: map[string]string{"path": "."}}),
		toolReply("Tool call", provider.ToolCall{ID: "tool_3", Name: "list_directory", Arguments: map[string]string{"path": "."}}),
	}}

	got := callNested(t, prov, "helper", "loop until max turns", "", ceiling{maxDepth: 3})
	if !got.IsError {
		t.Fatal("expected IsError=true for max turns exceeded")
	}
	if !strings.HasPrefix(got.Content, "Error [runtime]:") {
		t.Errorf("Content = %q, want it to start with %q", got.Content, "Error [runtime]:")
	}
	if !strings.Contains(got.Content, "agent exceeded maximum conversation turns (2)") {
		t.Errorf("Content = %q, want configured max turns error", got.Content)
	}
	if len(prov.Requests()) != 2 {
		t.Errorf("request count = %d, want 2", len(prov.Requests()))
	}
}

func TestNested_Timeout(t *testing.T) {
	nestedAgentEnv(t, "helper", "name = \"helper\"\nmodel = \"anthropic/claude-sonnet-4-20250514\"\n")
	prov := &seamProvider{send: func(ctx context.Context, _ *provider.Request) (*provider.Response, error) {
		<-ctx.Done()
		return nil, ctx.Err()
	}}

	start := time.Now()
	got := callNested(t, prov, "helper", "do something", "", ceiling{timeout: 100 * time.Millisecond, maxDepth: 3})
	if elapsed := time.Since(start); elapsed > 3*time.Second {
		t.Errorf("Nested Run took %s, want the per-level deadline to cut it short", elapsed)
	}
	if !got.IsError {
		t.Fatal("expected IsError=true for timeout")
	}
	if !strings.HasPrefix(got.Content, "Error [ceiling]:") {
		t.Errorf("Content = %q, want it to start with %q", got.Content, "Error [ceiling]:")
	}
	if !strings.Contains(got.Content, "sub-agent") {
		t.Errorf("Content = %q, want to contain 'sub-agent'", got.Content)
	}
	if !strings.Contains(got.Content, context.DeadlineExceeded.Error()) {
		t.Errorf("Content = %q, want the deadline cause", got.Content)
	}
}

// --- Depth limits ---

// TestNested_DepthLimitNoTools verifies that a sub-agent at the depth limit
// runs without tools injected, even when the sub-agent has sub_agents
// configured. Tools are only injected when depth < maxDepth.
func TestNested_DepthLimitNoTools(t *testing.T) {
	nestedAgentEnv(t, "deep-helper", `name = "deep-helper"
model = "anthropic/claude-sonnet-4-20250514"
sub_agents = ["another-agent"]
`)
	prov := &seamProvider{replies: []seamReply{textReply("depth-limited result")}}

	// depth 3, maxDepth 3: no call_agent injection.
	got := callNested(t, prov, "deep-helper", "do something", "", ceiling{depth: 3, maxDepth: 3})
	if got.IsError {
		t.Fatalf("expected IsError=false, got error: %s", got.Content)
	}
	if got.Content != "depth-limited result" {
		t.Errorf("Content = %q, want %q", got.Content, "depth-limited result")
	}
	if req := prov.Requests()[0]; len(req.Tools) != 0 {
		t.Errorf("Tools = %+v, want none at the depth limit", req.Tools)
	}
}

// --- Memory ---

func TestNested_MemoryEnabled_LoadsIntoPrompt(t *testing.T) {
	dataDir := t.TempDir()
	t.Setenv("XDG_DATA_HOME", dataDir)
	memDir := filepath.Join(dataDir, "axe", "memory")
	if err := os.MkdirAll(memDir, 0755); err != nil {
		t.Fatalf("failed to create memory dir: %v", err)
	}
	memContent := "## 2026-02-28T10:00:00Z\n**Task:** previous task\n**Result:** previous result\n\n"
	if err := os.WriteFile(filepath.Join(memDir, "helper.md"), []byte(memContent), 0644); err != nil {
		t.Fatalf("failed to write memory file: %v", err)
	}

	nestedAgentEnv(t, "helper", `name = "helper"
model = "anthropic/claude-sonnet-4-20250514"
system_prompt = "You are a helper."

[memory]
enabled = true
`)
	prov := &seamProvider{replies: []seamReply{textReply("done")}}

	got := callNested(t, prov, "helper", "do something", "", ceiling{maxDepth: 3})
	if got.IsError {
		t.Fatalf("expected IsError=false, got error: %s", got.Content)
	}
	system := prov.Requests()[0].System
	for _, want := range []string{"## Memory", "previous task", "previous result"} {
		if !strings.Contains(system, want) {
			t.Errorf("system prompt missing %q: %q", want, system)
		}
	}
}

func TestNested_MemoryEnabled_AppendsEntry(t *testing.T) {
	dataDir := t.TempDir()
	t.Setenv("XDG_DATA_HOME", dataDir)

	origNow := memory.Now
	memory.Now = func() time.Time {
		return time.Date(2026, 2, 28, 12, 0, 0, 0, time.UTC)
	}
	defer func() { memory.Now = origNow }()

	nestedAgentEnv(t, "helper", `name = "helper"
model = "anthropic/claude-sonnet-4-20250514"
system_prompt = "You are a helper."

[memory]
enabled = true
`)
	prov := &seamProvider{replies: []seamReply{textReply("Sub-agent completed the task")}}

	got := callNested(t, prov, "helper", "do the thing", "", ceiling{maxDepth: 3})
	if got.IsError {
		t.Fatalf("expected IsError=false, got error: %s", got.Content)
	}

	data, err := os.ReadFile(filepath.Join(dataDir, "axe", "memory", "helper.md"))
	if err != nil {
		t.Fatalf("failed to read memory file: %v", err)
	}
	content := string(data)
	for _, want := range []string{"## 2026-02-28T12:00:00Z", "**Task:** Task: do the thing", "**Result:** Sub-agent completed the task"} {
		if !strings.Contains(content, want) {
			t.Errorf("memory file missing %q: %q", want, content)
		}
	}
}

func TestNested_MemoryDisabled_NoFileCreated(t *testing.T) {
	dataDir := t.TempDir()
	t.Setenv("XDG_DATA_HOME", dataDir)

	nestedAgentEnv(t, "helper", `name = "helper"
model = "anthropic/claude-sonnet-4-20250514"
system_prompt = "You are a helper."
`)
	prov := &seamProvider{replies: []seamReply{textReply("done")}}

	got := callNested(t, prov, "helper", "do something", "", ceiling{maxDepth: 3})
	if got.IsError {
		t.Fatalf("expected IsError=false, got error: %s", got.Content)
	}
	if _, err := os.Stat(filepath.Join(dataDir, "axe", "memory", "helper.md")); err == nil {
		t.Error("expected no memory file, but it exists")
	}
}

func TestNested_MemoryEnabled_Error_NoEntryAppended(t *testing.T) {
	dataDir := t.TempDir()
	t.Setenv("XDG_DATA_HOME", dataDir)

	nestedAgentEnv(t, "helper", `name = "helper"
model = "anthropic/claude-sonnet-4-20250514"
system_prompt = "You are a helper."

[memory]
enabled = true
`)
	prov := &seamProvider{replies: []seamReply{errReply(&provider.ProviderError{Category: provider.ErrCategoryServer, Status: 500, Message: "Internal server error"})}}

	got := callNested(t, prov, "helper", "do something", "", ceiling{maxDepth: 3})
	if !got.IsError {
		t.Fatal("expected IsError=true for API error")
	}
	if _, err := os.Stat(filepath.Join(dataDir, "axe", "memory", "helper.md")); err == nil {
		t.Error("expected no memory file after an error, but it exists")
	}
}

// --- Ceiling values ---

func TestNested_CeilingBudgetDuringTurnIsAnError(t *testing.T) {
	// write_file has an observable effect, so the test can prove the tool call
	// in the budget-spending reply never ran.
	workdir := t.TempDir()
	nestedAgentEnv(t, "helper", fmt.Sprintf(`name = "helper"
model = "anthropic/claude-sonnet-4-20250514"
max_turns = 5
tools = ["write_file"]
workdir = %q
`, workdir))
	tracker := budget.New(20)
	// This reply spends the shared budget; the tool call must not run.
	prov := &seamProvider{replies: []seamReply{
		{resp: &provider.Response{
			Content:      "partial text",
			StopReason:   "tool_use",
			ToolCalls:    []provider.ToolCall{{ID: "tool_1", Name: "write_file", Arguments: map[string]string{"path": "dispatched.txt", "content": "ran"}}},
			InputTokens:  10,
			OutputTokens: 10,
		}},
		textReply("must not be requested"),
	}}

	got := callNested(t, prov, "helper", "do something", "", ceiling{budget: tracker, maxDepth: 3})
	if !got.IsError {
		t.Fatalf("expected a ceiling error keeping the partial text, got success: %s", got.Content)
	}
	for _, want := range []string{
		"Error [ceiling]:",
		"budget exceeded: used 20 of 20 tokens",
		"Partial result:\npartial text",
	} {
		if !strings.Contains(got.Content, want) {
			t.Errorf("Content = %q, want it to contain %q", got.Content, want)
		}
	}
	if tracker.Used() != 20 || !tracker.Exceeded() {
		t.Errorf("shared budget = %d (exceeded %t), want 20 and exceeded", tracker.Used(), tracker.Exceeded())
	}
	if len(prov.Requests()) != 1 {
		t.Errorf("provider requests = %d, want 1", len(prov.Requests()))
	}
	if _, err := os.Stat(filepath.Join(workdir, "dispatched.txt")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the budget stop let write_file run: Stat error = %v", err)
	}
}

func TestNested_SpentBudgetBeforeFirstCallIsAnError(t *testing.T) {
	nestedAgentEnv(t, "helper", "name = \"helper\"\nmodel = \"anthropic/claude-sonnet-4-20250514\"\n")
	tracker := budget.New(10)
	tracker.Add(10, 0)
	prov := &seamProvider{}

	got := callNested(t, prov, "helper", "do something", "", ceiling{budget: tracker, maxDepth: 3})
	if !got.IsError {
		t.Fatal("expected IsError=true for an already spent budget")
	}
	if !strings.HasPrefix(got.Content, "Error [ceiling]:") {
		t.Errorf("Content = %q, want it to start with %q", got.Content, "Error [ceiling]:")
	}
	if !strings.Contains(got.Content, "budget exceeded before first LLM call") {
		t.Errorf("Content = %q, want the pre-call budget error", got.Content)
	}
	if len(prov.Requests()) != 0 {
		t.Error("a spent budget reached the provider")
	}
}

// --- Hosts, search order, dispatch ---

func TestEffectiveAllowedHosts(t *testing.T) {
	tests := []struct {
		name      string
		subAgent  []string
		parent    []string
		wantHosts []string
	}{
		{name: "nil sub-agent inherits parent list", parent: []string{"api.example.com"}, wantHosts: []string{"api.example.com"}},
		{name: "empty sub-agent clears parent list", subAgent: []string{}, parent: []string{"api.example.com"}, wantHosts: []string{}},
		{name: "populated sub-agent uses own list", subAgent: []string{"docs.example.com"}, parent: []string{"api.example.com"}, wantHosts: []string{"docs.example.com"}},
		{name: "nil sub-agent with nil parent stays nil"},
		{name: "populated sub-agent with multiple hosts", subAgent: []string{"a.example.com", "b.example.com"}, parent: []string{"api.example.com"}, wantHosts: []string{"a.example.com", "b.example.com"}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := effectiveAllowedHosts(tc.subAgent, tc.parent); !reflect.DeepEqual(got, tc.wantHosts) {
				t.Errorf("effectiveAllowedHosts(%v, %v) = %v, want %v", tc.subAgent, tc.parent, got, tc.wantHosts)
			}
		})
	}
}

func TestNested_LocalDirPropagated(t *testing.T) {
	// XDG fallback holds a global-only agent.
	xdgDir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", xdgDir)
	xdgAgentsDir := filepath.Join(xdgDir, "axe", "agents")
	if err := os.MkdirAll(xdgAgentsDir, 0755); err != nil {
		t.Fatalf("failed to create XDG agents dir: %v", err)
	}
	writeAgent := func(dir, name string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name+".toml"), []byte(fmt.Sprintf("name = %q\nmodel = \"anthropic/claude-sonnet-4-20250514\"\n", name)), 0644); err != nil {
			t.Fatalf("failed to write agent: %v", err)
		}
	}
	writeAgent(xdgAgentsDir, "global-helper")

	agentsBaseDir := t.TempDir()
	localAgentsDir := filepath.Join(agentsBaseDir, "axe", "agents")
	if err := os.MkdirAll(localAgentsDir, 0755); err != nil {
		t.Fatalf("failed to create local agents dir: %v", err)
	}
	writeAgent(localAgentsDir, "local-helper")
	t.Setenv("ANTHROPIC_API_KEY", "test-key")

	run := func(agentName, baseDir string) provider.ToolResult {
		prov := &seamProvider{replies: []seamReply{textReply("Sub-agent result")}}
		return executeCallAgent(nestedRun{
			call: provider.ToolCall{
				ID: "call-" + agentName, Name: tool.CallAgentToolName,
				Arguments: map[string]string{"agent": agentName, "task": "do something"},
			},
			allowedAgents: []string{agentName},
			searchPlan:    agent.BuildSearchDirsWithTrust("", baseDir),
			globalConfig:  &config.GlobalConfig{},
			stderr:        io.Discard,
			newProvider:   nestedSeam(t, prov),
			ceiling:       ceiling{ctx: context.Background(), maxDepth: 3},
		})
	}

	if got := run("local-helper", agentsBaseDir); got.IsError {
		t.Fatalf("local agent: expected success, got %s", got.Content)
	}
	if got := run("global-helper", agentsBaseDir); got.IsError {
		t.Fatalf("global fallback: expected success, got %s", got.Content)
	}
	got := run("local-helper", t.TempDir())
	if !got.IsError || !strings.Contains(got.Content, "failed to load agent") {
		t.Fatalf("local agent outside its base: got %+v, want a load error", got)
	}
}

func TestNestedTemplateRequestRaisesDepth(t *testing.T) {
	tpl := nestedTemplate{
		agentsDir:  "/tmp/agents",
		agentsBase: "/tmp/base",
		ceiling:    ceiling{budget: budget.New(10), timeout: time.Second, depth: 2, maxDepth: 4},
	}
	parent := context.Background()
	req := tpl.request(parent, provider.ToolCall{ID: "x", Name: tool.CallAgentToolName})
	if req.ceiling.depth != 3 || req.ceiling.maxDepth != 4 {
		t.Errorf("child ceiling = %+v, want depth 3 of 4", req.ceiling)
	}
	if req.ceiling.ctx != parent {
		t.Error("child ceiling lost the parent cancellation context")
	}
	if req.ceiling.budget != tpl.ceiling.budget || req.ceiling.timeout != time.Second {
		t.Errorf("child ceiling lost the shared budget or deadline: %+v", req.ceiling)
	}
	if want := agent.BuildSearchDirsWithTrust("/tmp/agents", "/tmp/base"); !reflect.DeepEqual(req.searchPlan, want) {
		t.Errorf("searchPlan = %v, want %v", req.searchPlan, want)
	}
}

// TestDispatchToolCall_PassesArtifactContext verifies that the one dispatch
// function passes ArtifactDir and ArtifactTracker to registry tools.
func TestDispatchToolCall_PassesArtifactContext(t *testing.T) {
	var capturedEC tool.ExecContext
	registry := tool.NewRegistry()
	registry.Register("test_artifact_capture", tool.ToolEntry{
		Definition: func() provider.Tool {
			return provider.Tool{Name: "test_artifact_capture", Description: "captures ExecContext", Parameters: map[string]provider.ToolParameter{}}
		},
		Execute: func(_ context.Context, call provider.ToolCall, ec tool.ExecContext) provider.ToolResult {
			capturedEC = ec
			return provider.ToolResult{CallID: call.ID, Content: "captured"}
		},
	})

	artifactDir := "/tmp/test-artifacts"
	tracker := &artifact.Tracker{}
	env := dispatchEnv{
		registry: registry,
		ec: tool.ExecContext{
			Workdir:              "/tmp/workdir",
			Verbose:              true,
			AllowedHosts:         []string{"example.com"},
			ArtifactDir:          artifactDir,
			ArtifactTracker:      tracker,
			DefaultArtifactWrite: true,
		},
	}

	got := dispatchToolCall(context.Background(), provider.ToolCall{ID: "test-artifact-1", Name: "test_artifact_capture"}, env)
	if got.IsError {
		t.Fatalf("expected no error, got: %s", got.Content)
	}
	if capturedEC.ArtifactDir != artifactDir {
		t.Errorf("ArtifactDir = %q, want %q", capturedEC.ArtifactDir, artifactDir)
	}
	if capturedEC.ArtifactTracker != tracker {
		t.Error("ArtifactTracker not passed through to ExecContext")
	}
	if capturedEC.Workdir != "/tmp/workdir" || !capturedEC.Verbose || !capturedEC.DefaultArtifactWrite {
		t.Errorf("ExecContext = %+v, want the dispatch context passed through", capturedEC)
	}
}

// TestDispatchToolCall_RoutesCallAgentThroughSeam verifies the one dispatch
// function routes call_agent into the shared execution core.
func TestDispatchToolCall_RoutesCallAgentThroughSeam(t *testing.T) {
	nestedAgentEnv(t, "helper", "name = \"helper\"\nmodel = \"anthropic/claude-sonnet-4-20250514\"\n")
	prov := &seamProvider{replies: []seamReply{textReply("nested text")}}
	env := dispatchEnv{
		registry: tool.NewRegistry(),
		ec:       tool.ExecContext{Stderr: io.Discard},
		nested: nestedTemplate{
			allowedAgents: []string{"helper"},
			globalConfig:  &config.GlobalConfig{},
			stderr:        io.Discard,
			newProvider:   nestedSeam(t, prov),
			ceiling:       ceiling{maxDepth: 3},
		},
	}

	got := dispatchToolCall(context.Background(), provider.ToolCall{
		ID: "delegate-1", Name: tool.CallAgentToolName,
		Arguments: map[string]string{"agent": "helper", "task": "do it"},
	}, env)
	if got != (provider.ToolResult{CallID: "delegate-1", Content: "nested text"}) {
		t.Errorf("dispatch = %+v, want the nested final text", got)
	}
}

// TestNested_ResponseFormatAndStreamAreApplied pins that a Nested Run honours
// its own params.response_format and stream settings exactly as a top-level
// Agent Run with the same TOML does. The fake provider implements the streaming
// capability, so the stream assertion can fail.
func TestNested_ResponseFormatAndStreamAreApplied(t *testing.T) {
	nestedAgentEnv(t, "helper", `name = "helper"
model = "anthropic/claude-sonnet-4-20250514"
stream = true
[params]
response_format = "json_object"
`)
	prov := &seamProvider{replies: []seamReply{textReply("ok")}}
	got := callNested(t, prov, "helper", "do it", "", ceiling{maxDepth: 3})
	if got.IsError {
		t.Fatalf("Nested Run error = %s", got.Content)
	}
	if got.Content != "ok" {
		t.Errorf("Nested Outcome = %q, want the final streamed text", got.Content)
	}
	if sends, streams := len(prov.Requests()), prov.StreamCalls(); sends != 1 || streams != 1 {
		t.Errorf("sends = %d, streams = %d, want the streaming path selected by the sub-agent's TOML", sends, streams)
	}
	req := prov.Requests()[0]
	if req.ResponseFormat.Type != "json_object" {
		t.Errorf("ResponseFormat = %+v, want the sub-agent's json_object", req.ResponseFormat)
	}
	if len(req.Tools) != 0 {
		t.Errorf("Tools = %+v, want none inherited", req.Tools)
	}
}

// TestNested_RetryHonoursAgentTOML pins that a sub-agent's [retry] block retries
// transient provider errors exactly as a top-level Agent Run does.
func TestNested_RetryHonoursAgentTOML(t *testing.T) {
	nestedAgentEnv(t, "helper", `name = "helper"
model = "anthropic/claude-sonnet-4-20250514"

[retry]
max_retries = 1
backoff = "fixed"
initial_delay_ms = 1
max_delay_ms = 1
`)
	prov := &seamProvider{replies: []seamReply{
		errReply(&provider.ProviderError{Category: provider.ErrCategoryServer, Status: 500, Message: "transient"}),
		textReply("recovered"),
	}}

	got := callNested(t, prov, "helper", "do it", "", ceiling{maxDepth: 3})
	if got.IsError {
		t.Fatalf("Nested Run error = %s", got.Content)
	}
	if got.Content != "recovered" {
		t.Errorf("Nested Outcome = %q, want the retried final text", got.Content)
	}
	if requests := len(prov.Requests()); requests != 2 {
		t.Errorf("provider attempts = %d, want 2 (initial plus one retry)", requests)
	}
}

// TestNested_StreamStaysInternal pins the Nested Outcome boundary: a sub-agent
// that streams internally must not write its text to the parent's stdout, and
// the parent must receive only the final text as the tool result.
func TestNested_StreamStaysInternal(t *testing.T) {
	tmpDir := setupTestEnv(t, "[providers.anthropic]\napi_key = \"fake-key\"\n", "stream-parent", `name = "stream-parent"
model = "anthropic/claude-sonnet-4-20250514"
sub_agents = ["stream-child"]
max_turns = 2
`)
	if err := os.WriteFile(filepath.Join(tmpDir, "axe", "agents", "stream-child.toml"), []byte(`name = "stream-child"
model = "anthropic/claude-sonnet-4-20250514"
stream = true
`), 0644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("ANTHROPIC_API_KEY", "test-key")

	prov := &seamProvider{replies: []seamReply{
		toolReply("Delegating.", provider.ToolCall{ID: "delegate-1", Name: tool.CallAgentToolName, Arguments: map[string]string{"agent": "stream-child", "task": "say hi"}}),
		textReply("child streamed text"),
		textReply("parent final"),
	}}
	stdout, stderr := newMockStdoutStderr()
	result, err := run(context.Background(), Options{
		AgentName: "stream-parent",
		Prompt:    "go",
		Stdin:     strings.NewReader(""),
		Stdout:    stdout,
		Stderr:    stderr,
	}, nestedSeam(t, prov))
	if err != nil {
		t.Fatalf("run() error = %v; stderr = %s", err, stderr)
	}
	if result.Content != "parent final" {
		t.Errorf("Content = %q, want the parent final text", result.Content)
	}
	if got := stdout.String(); got != "parent final" {
		t.Errorf("stdout = %q, want only the parent's final text", got)
	}
	if strings.Contains(stdout.String(), "child streamed text") {
		t.Error("the sub-agent's streamed text leaked to the parent's stdout")
	}
	if streams := prov.StreamCalls(); streams != 1 {
		t.Errorf("stream calls = %d, want 1 for the streaming sub-agent", streams)
	}

	requests := prov.Requests()
	if len(requests) != 3 {
		t.Fatalf("provider requests = %d, want 3 (parent, child, parent)", len(requests))
	}
	var nestedResult *provider.ToolResult
	for i := range requests[2].Messages {
		if requests[2].Messages[i].Role == "tool" {
			nestedResult = &requests[2].Messages[i].ToolResults[0]
		}
	}
	if nestedResult == nil || nestedResult.Content != "child streamed text" || nestedResult.IsError {
		t.Errorf("Nested Outcome = %+v, want the final text only", nestedResult)
	}
}

// TestAgentRun_TopLevelPolicyUnchanged pins that the top-level Agent Run still
// resolves retry, response_format and stream from its own agent TOML.
func TestAgentRun_TopLevelPolicyUnchanged(t *testing.T) {
	t.Run("retry and response_format", func(t *testing.T) {
		nestedAgentEnv(t, "top-level", `name = "top-level"
model = "anthropic/claude-sonnet-4-20250514"

[params]
response_format = "json_object"

[retry]
max_retries = 1
backoff = "fixed"
initial_delay_ms = 1
max_delay_ms = 1
`)
		prov := &seamProvider{replies: []seamReply{
			errReply(&provider.ProviderError{Category: provider.ErrCategoryServer, Status: 500, Message: "transient"}),
			textReply("top-level recovered"),
		}}
		stdout, stderr := newMockStdoutStderr()
		result, err := run(context.Background(), Options{
			AgentName: "top-level",
			Prompt:    "go",
			Stdin:     strings.NewReader(""),
			Stdout:    stdout,
			Stderr:    stderr,
		}, nestedSeam(t, prov))
		if err != nil {
			t.Fatalf("run() error = %v; stderr = %s", err, stderr)
		}
		if result.Content != "top-level recovered" || stdout.String() != "top-level recovered" {
			t.Errorf("result/stdout = %q / %q, want the retried final text", result.Content, stdout.String())
		}
		requests := prov.Requests()
		if len(requests) != 2 {
			t.Fatalf("provider attempts = %d, want 2", len(requests))
		}
		if requests[0].ResponseFormat.Type != "json_object" {
			t.Errorf("ResponseFormat = %+v, want the agent's json_object", requests[0].ResponseFormat)
		}
	})

	t.Run("stream to stdout", func(t *testing.T) {
		nestedAgentEnv(t, "top-level", `name = "top-level"
model = "anthropic/claude-sonnet-4-20250514"
stream = true
`)
		prov := &seamProvider{replies: []seamReply{textReply("top-level streamed text")}}
		stdout, stderr := newMockStdoutStderr()
		// The text must reach stdout while the stream is still open, not be
		// printed from the final reply after the drain.
		var streamedBeforeDone string
		prov.beforeStreamDone = func() { streamedBeforeDone = stdout.String() }
		result, err := run(context.Background(), Options{
			AgentName: "top-level",
			Prompt:    "go",
			Stdin:     strings.NewReader(""),
			Stdout:    stdout,
			Stderr:    stderr,
		}, nestedSeam(t, prov))
		if err != nil {
			t.Fatalf("run() error = %v; stderr = %s", err, stderr)
		}
		if result.Content != "top-level streamed text" || stdout.String() != "top-level streamed text" {
			t.Errorf("result/stdout = %q / %q, want the streamed final text", result.Content, stdout.String())
		}
		if streams := prov.StreamCalls(); streams != 1 {
			t.Errorf("stream calls = %d, want 1", streams)
		}
		if streamedBeforeDone != "top-level streamed text" {
			t.Errorf("stdout before Done = %q, want the streamed text written during the stream", streamedBeforeDone)
		}
	})
}

// toolResultText concatenates the tool results in a recorded request.
func toolResultText(req provider.Request) string {
	var b strings.Builder
	for _, m := range req.Messages {
		if m.Role == "tool" {
			for _, r := range m.ToolResults {
				b.WriteString(r.Content)
			}
		}
	}
	return b.String()
}

// requestText concatenates every message body, tool call name and tool result.
func requestText(req provider.Request) string {
	var b strings.Builder
	for _, m := range req.Messages {
		b.WriteString(m.Content)
		for _, tc := range m.ToolCalls {
			b.WriteString(tc.Name)
		}
		for _, r := range m.ToolResults {
			b.WriteString(r.Content)
		}
	}
	return b.String()
}

func containsTool(req provider.Request, name string) bool {
	for _, offered := range req.Tools {
		if offered.Name == name {
			return true
		}
	}
	return false
}

// TestNested_EmptyReply pins the Nested Run's empty-reply recovery, now run by
// the shared execution core.
func TestNested_EmptyReply(t *testing.T) {
	cut := provider.Response{StopReason: "length"}
	answer := provider.Response{Content: "ok", StopReason: "stop"}
	tests := []struct {
		name      string
		retries   int
		responses []seamReply
		wantText  string
		wantErr   string
		wantSends int
	}{
		{name: "off keeps the empty reply", retries: 0, responses: []seamReply{{resp: &cut}}, wantSends: 1},
		{name: "retry recovers", retries: 1, responses: []seamReply{{resp: &cut}, {resp: &answer}}, wantText: "ok", wantSends: 2},
		{name: "spent retries fail", retries: 1, responses: []seamReply{{resp: &cut}, {resp: &cut}}, wantErr: "cut off at its token limit", wantSends: 2},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			nestedAgentEnv(t, "helper", fmt.Sprintf("name = \"helper\"\nmodel = \"anthropic/claude-sonnet-4-20250514\"\n[params]\nempty_reply_retries = %d\n", tt.retries))
			prov := &seamProvider{replies: tt.responses}

			got := callNested(t, prov, "helper", "task", "", ceiling{maxDepth: 3})
			if len(prov.Requests()) != tt.wantSends {
				t.Fatalf("sends = %d, want %d", len(prov.Requests()), tt.wantSends)
			}
			if tt.wantErr != "" {
				if !got.IsError || !strings.Contains(got.Content, tt.wantErr) {
					t.Fatalf("Nested failure = %+v, want %q", got, tt.wantErr)
				}
				return
			}
			if got.IsError {
				t.Fatalf("Nested failure = %s", got.Content)
			}
			if got.Content != tt.wantText {
				t.Fatalf("content = %q, want %q", got.Content, tt.wantText)
			}
			if tt.wantSends == 2 {
				retry := prov.Requests()[1]
				if last := retry.Messages[len(retry.Messages)-1]; last.Content != emptyreply.Nudge {
					t.Errorf("retry's last message = %+v, want the nudge", last)
				}
				if retry.MaxTokens != emptyreply.DefaultMaxTokens {
					t.Errorf("retry MaxTokens = %d, want %d", retry.MaxTokens, emptyreply.DefaultMaxTokens)
				}
			}
		})
	}
}

// --- Memory on a budget-stopped Nested Run ---

// TestNested_BudgetExceededDoesNotAppendMemory pins the behaviour after the
// cause projection: a Nested Run that stops on a spent shared budget reports a
// ceiling error keeping its partial text, and — like a Main Run — records no
// memory entry for the stopped run.
func TestNested_BudgetExceededDoesNotAppendMemory(t *testing.T) {
	dataDir := t.TempDir()
	t.Setenv("XDG_DATA_HOME", dataDir)

	nestedAgentEnv(t, "helper", `name = "helper"
model = "anthropic/claude-sonnet-4-20250514"
max_turns = 5
tools = ["list_directory"]

[memory]
enabled = true
`)
	tracker := budget.New(20)
	prov := &seamProvider{replies: []seamReply{
		{resp: &provider.Response{
			Content:      "partial text",
			StopReason:   "tool_use",
			ToolCalls:    []provider.ToolCall{{ID: "tool_1", Name: "list_directory", Arguments: map[string]string{"path": "."}}},
			InputTokens:  10,
			OutputTokens: 10,
		}},
		textReply("must not be requested"),
	}}

	got := callNested(t, prov, "helper", "do the thing", "", ceiling{budget: tracker, maxDepth: 3})
	if !got.IsError {
		t.Fatalf("expected a ceiling error keeping the partial text, got success: %s", got.Content)
	}
	if !strings.HasPrefix(got.Content, "Error [ceiling]:") {
		t.Errorf("Content = %q, want it to start with %q", got.Content, "Error [ceiling]:")
	}
	if !strings.Contains(got.Content, "Partial result:\npartial text") {
		t.Errorf("Content = %q, want the partial text kept under 'Partial result:'", got.Content)
	}

	if _, statErr := os.Stat(filepath.Join(dataDir, "axe", "memory", "helper.md")); !errors.Is(statErr, os.ErrNotExist) {
		t.Errorf("a budget-stopped Nested Run must not append memory: Stat error = %v", statErr)
	}
}

// TestNested_MemoryWarningIsVerboseOnly pins the nested adapter's diagnostic
// profile: a failed memory save is reported only in verbose mode and under the
// [sub-agent] prefix, as before the move.
func TestNested_MemoryWarningIsVerboseOnly(t *testing.T) {
	blocker := filepath.Join(t.TempDir(), "blocker")
	if err := os.WriteFile(blocker, []byte("not a directory"), 0600); err != nil {
		t.Fatal(err)
	}
	nestedAgentEnv(t, "helper", fmt.Sprintf(`name = "helper"
model = "anthropic/claude-sonnet-4-20250514"

[memory]
enabled = true
path = %q
`, filepath.Join(blocker, "helper.md")))

	for _, verbose := range []bool{false, true} {
		t.Run(fmt.Sprintf("verbose=%t", verbose), func(t *testing.T) {
			prov := &seamProvider{replies: []seamReply{textReply("done")}}
			var stderr bytes.Buffer

			got := executeCallAgent(nestedRun{
				call: provider.ToolCall{
					ID:        "nested-call",
					Name:      tool.CallAgentToolName,
					Arguments: map[string]string{"agent": "helper", "task": "do something"},
				},
				allowedAgents: []string{"helper"},
				globalConfig:  &config.GlobalConfig{},
				verbose:       verbose,
				stderr:        &stderr,
				newProvider:   nestedSeam(t, prov),
				ceiling:       ceiling{ctx: context.Background(), maxDepth: 3},
			})
			if got.IsError {
				t.Fatalf("a failed memory save must not fail the Nested Run: %s", got.Content)
			}

			warning := `[sub-agent] Warning: failed to save memory for "helper"`
			if verbose {
				if !strings.Contains(stderr.String(), warning) {
					t.Errorf("stderr = %q, want the verbose [sub-agent] memory warning", stderr.String())
				}
				return
			}
			if strings.Contains(stderr.String(), "failed to save memory") {
				t.Errorf("stderr = %q, want no memory warning without verbose", stderr.String())
			}
		})
	}
}

// TestRun_BudgetExceededDoesNotAppendMemory keeps the Main Run's budget rule:
// a top-level run that stops on a spent budget records no memory entry.
func TestRun_BudgetExceededDoesNotAppendMemory(t *testing.T) {
	dataDir := t.TempDir()
	t.Setenv("XDG_DATA_HOME", dataDir)

	prov := &seamProvider{replies: []seamReply{
		{resp: &provider.Response{Content: "over budget", StopReason: "end_turn", InputTokens: 8, OutputTokens: 7}},
	}}
	setupTestEnv(t, "[providers.anthropic]\napi_key = \"fake-key\"\n", "test-agent", `name = "test-agent"
model = "anthropic/claude-sonnet-4-20250514"

[budget]
max_tokens = 10

[memory]
enabled = true
`)

	stdout, stderr := newMockStdoutStderr()
	_, err := run(context.Background(), Options{
		AgentName: "test-agent",
		Prompt:    "do something",
		Stdin:     strings.NewReader(""),
		Stdout:    stdout,
		Stderr:    stderr,
	}, nestedSeam(t, prov))
	if !IsBudgetExceededError(err) {
		t.Fatalf("run() error = %v, want BudgetExceededError", err)
	}
	if _, statErr := os.Stat(filepath.Join(dataDir, "axe", "memory", "test-agent.md")); !errors.Is(statErr, os.ErrNotExist) {
		t.Errorf("a Main Run that stopped on a spent budget must not append memory: Stat error = %v", statErr)
	}
}

// --- Validation through the entry point ---

// TestNested_ValidationErrorsThroughEntry pins that the entry adapter turns
// each validation failure into an error tool result with the call's ID, before
// any provider work.
func TestNested_ValidationErrorsThroughEntry(t *testing.T) {
	tests := []struct {
		name          string
		arguments     map[string]string
		allowedAgents []string
		want          string
	}{
		{
			name:          "missing agent",
			arguments:     map[string]string{"task": "do something"},
			allowedAgents: []string{"helper"},
			want:          `Error [config]: "agent" argument is required`,
		},
		{
			name:          "missing task",
			arguments:     map[string]string{"agent": "helper"},
			allowedAgents: []string{"helper"},
			want:          `Error [config]: "task" argument is required`,
		},
		{
			name:          "disallowed agent",
			arguments:     map[string]string{"agent": "other", "task": "do something"},
			allowedAgents: []string{"helper"},
			want:          `Error [config]: agent "other" is not in this agent's sub_agents list`,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			prov := &seamProvider{}
			got := executeCallAgent(nestedRun{
				call: provider.ToolCall{
					ID:        "bad-call",
					Name:      tool.CallAgentToolName,
					Arguments: tt.arguments,
				},
				allowedAgents: tt.allowedAgents,
				globalConfig:  &config.GlobalConfig{},
				stderr:        io.Discard,
				newProvider:   nestedSeam(t, prov),
				ceiling:       ceiling{ctx: context.Background(), maxDepth: 3},
			})
			if !got.IsError {
				t.Fatalf("expected IsError=true, got %+v", got)
			}
			if got.Content != tt.want {
				t.Errorf("Content = %q, want %q", got.Content, tt.want)
			}
			if got.CallID != "bad-call" {
				t.Errorf("CallID = %q, want %q", got.CallID, "bad-call")
			}
			if len(prov.Requests()) != 0 || len(prov.Constructions()) != 0 {
				t.Error("a validation failure reached the provider")
			}
		})
	}
}

// --- Parallel dispatch ---

// TestNested_ParallelDispatchProjectsCallAgent pins the parallel dispatch
// branch: one turn with a builtin call and a call_agent call must project the
// Nested Outcome, not a registry error.
func TestNested_ParallelDispatchProjectsCallAgent(t *testing.T) {
	workdir := t.TempDir()
	if err := os.WriteFile(filepath.Join(workdir, "entry.txt"), []byte("fixture"), 0600); err != nil {
		t.Fatal(err)
	}
	tmpDir := setupTestEnv(t, "[providers.anthropic]\napi_key = \"fake-key\"\n", "parallel-parent", `name = "parallel-parent"
model = "anthropic/claude-sonnet-4-20250514"
tools = ["list_directory"]
sub_agents = ["parallel-child"]
max_turns = 2

[sub_agents_config]
parallel = true
`)
	if err := os.WriteFile(filepath.Join(tmpDir, "axe", "agents", "parallel-child.toml"),
		[]byte("name = \"parallel-child\"\nmodel = \"anthropic/claude-sonnet-4-20250514\"\n"), 0644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("ANTHROPIC_API_KEY", "test-key")

	prov := &seamProvider{replies: []seamReply{
		toolReply("Delegating and listing.",
			provider.ToolCall{ID: "list-1", Name: "list_directory", Arguments: map[string]string{"path": "."}},
			provider.ToolCall{ID: "delegate-1", Name: tool.CallAgentToolName, Arguments: map[string]string{"agent": "parallel-child", "task": "say hi"}},
		),
		textReply("child says hi"),
		textReply("parent done"),
	}}

	stdout, stderr := newMockStdoutStderr()
	result, err := run(context.Background(), Options{
		AgentName: "parallel-parent",
		Workdir:   workdir,
		Prompt:    "delegate and list",
		Stdin:     strings.NewReader(""),
		Stdout:    stdout,
		Stderr:    stderr,
	}, nestedSeam(t, prov))
	if err != nil {
		t.Fatalf("run() error = %v; stderr = %s", err, stderr)
	}
	if result.Content != "parent done" || result.ToolCalls != 2 {
		t.Errorf("result = %+v, want the final text and two tool calls", result)
	}

	requests := prov.Requests()
	if len(requests) != 3 {
		t.Fatalf("provider requests = %d, want 3 (parent, nested, parent)", len(requests))
	}
	var toolMsg *provider.Message
	for i := range requests[2].Messages {
		if requests[2].Messages[i].Role == "tool" {
			toolMsg = &requests[2].Messages[i]
		}
	}
	if toolMsg == nil || len(toolMsg.ToolResults) != 2 {
		t.Fatalf("parent turn 2 tool message = %+v, want two results", toolMsg)
	}
	byCallID := make(map[string]provider.ToolResult, len(toolMsg.ToolResults))
	for _, r := range toolMsg.ToolResults {
		byCallID[r.CallID] = r
	}
	if got := byCallID["list-1"]; got.Content != "entry.txt" || got.IsError {
		t.Errorf("list result = %+v, want the builtin result", got)
	}
	if got := byCallID["delegate-1"]; got.Content != "child says hi" || got.IsError {
		t.Errorf("call_agent result = %+v, want the Nested Outcome text", got)
	}
}

// TestNested_ParallelDispatchSpentBudget pins the concurrency branch where a
// sibling Nested Run spends the shared budget before this run's first turn:
// both runs report ceiling errors — one keeps its partial text and the other
// reports the spent budget with no response to report.
func TestNested_ParallelDispatchSpentBudget(t *testing.T) {
	tmpDir := setupTestEnv(t, "[providers.anthropic]\napi_key = \"fake-key\"\n", "budget-a", `name = "budget-a"
model = "anthropic/claude-sonnet-4-20250514"
tools = ["list_directory"]
max_turns = 2
`)
	if err := os.WriteFile(filepath.Join(tmpDir, "axe", "agents", "budget-b.toml"), []byte(`name = "budget-b"
model = "anthropic/claude-sonnet-4-20250514"
tools = ["list_directory"]
max_turns = 2
`), 0644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("ANTHROPIC_API_KEY", "test-key")

	tracker := budget.New(10)
	var constructions int32
	prov := &seamProvider{}
	prov.send = func(context.Context, *provider.Request) (*provider.Response, error) {
		// Wait until both Nested Runs passed their pre-call budget check, so the
		// loser cannot fall into the "budget exceeded before first LLM call"
		// branch instead of the shared-budget branch under test.
		deadline := time.Now().Add(5 * time.Second)
		for atomic.LoadInt32(&constructions) < 2 {
			if time.Now().After(deadline) {
				return nil, fmt.Errorf("safety: the second Nested Run never reached provider setup")
			}
			time.Sleep(time.Millisecond)
		}
		return &provider.Response{
			Content:      "partial text",
			StopReason:   "tool_use",
			ToolCalls:    []provider.ToolCall{{ID: "tool_1", Name: "list_directory", Arguments: map[string]string{"path": "."}}},
			InputTokens:  10,
			OutputTokens: 0,
		}, nil
	}
	newProv := func(s provider.Settings) (provider.Provider, error) {
		providerName := s.Provider
		if n := atomic.AddInt32(&constructions, 1); n == 2 {
			deadline := time.Now().Add(5 * time.Second)
			for !tracker.Exceeded() {
				if time.Now().After(deadline) {
					t.Error("safety: the shared budget was never spent")
					break
				}
				time.Sleep(time.Millisecond)
			}
		}
		if providerName != "anthropic" {
			t.Errorf("nested provider = %q, want anthropic", providerName)
		}
		return prov, nil
	}
	env := dispatchEnv{
		registry: tool.NewRegistry(),
		ec:       tool.ExecContext{Stderr: io.Discard},
		nested: nestedTemplate{
			allowedAgents: []string{"budget-a", "budget-b"},
			globalConfig:  &config.GlobalConfig{},
			stderr:        io.Discard,
			newProvider:   newProv,
			ceiling:       ceiling{budget: tracker, maxDepth: 3},
		},
	}

	results, err := executeToolCalls(context.Background(), []provider.ToolCall{
		{ID: "call-a", Name: tool.CallAgentToolName, Arguments: map[string]string{"agent": "budget-a", "task": "go"}},
		{ID: "call-b", Name: tool.CallAgentToolName, Arguments: map[string]string{"agent": "budget-b", "task": "go"}},
	}, env, nil, true)
	if err != nil {
		t.Fatalf("executeToolCalls() error = %v", err)
	}
	if !tracker.Exceeded() || tracker.Used() != 10 {
		t.Fatalf("shared budget = %d (exceeded %t), want 10 and exceeded", tracker.Used(), tracker.Exceeded())
	}
	if got := len(prov.Requests()); got != 1 {
		t.Errorf("provider requests = %d, want 1 (the sibling never sent)", got)
	}

	ceilingErrors, partial, spentWithoutResponse := 0, 0, 0
	for _, r := range results {
		if !r.Result.IsError || !strings.HasPrefix(r.Result.Content, "Error [ceiling]:") {
			t.Errorf("result = %+v, want a ceiling error ToolResult", r.Result)
			continue
		}
		ceilingErrors++
		if strings.Contains(r.Result.Content, "Partial result:\npartial text") {
			partial++
		}
		if strings.Contains(r.Result.Content, "budget exceeded: used 10 of 10 tokens") && !strings.Contains(r.Result.Content, "Partial result") {
			spentWithoutResponse++
		}
	}
	if ceilingErrors != 2 || partial != 1 || spentWithoutResponse != 1 {
		t.Errorf("results = %+v, want one ceiling error with partial text and one spent-budget ceiling error without a response", results)
	}
}

// --- Depth 2 through the real dispatch path ---

// TestNested_DepthTwoThroughDispatch runs Main -> child -> grandchild through
// the public entry, proving provider injection, depth increments and the
// shared budget at level 2.
func TestNested_DepthTwoThroughDispatch(t *testing.T) {
	tmpDir := setupTestEnv(t, "[providers.anthropic]\napi_key = \"fake-key\"\n", "depth-main", `name = "depth-main"
model = "anthropic/claude-sonnet-4-20250514"
system_prompt = "main system"
sub_agents = ["depth-child"]
max_turns = 2
`)
	writeAgent := func(name, definition string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(tmpDir, "axe", "agents", name+".toml"), []byte(definition), 0644); err != nil {
			t.Fatal(err)
		}
	}
	writeAgent("depth-child", `name = "depth-child"
model = "anthropic/claude-3-5-haiku-20241022"
system_prompt = "child system"
sub_agents = ["depth-grandchild"]
max_turns = 2
`)
	writeAgent("depth-grandchild", `name = "depth-grandchild"
model = "anthropic/claude-3-opus-20240229"
system_prompt = "grandchild system"
`)
	t.Setenv("ANTHROPIC_API_KEY", "test-key")

	delegate := func(id, agentName string) provider.ToolCall {
		return provider.ToolCall{ID: id, Name: tool.CallAgentToolName, Arguments: map[string]string{"agent": agentName, "task": "do it"}}
	}
	prov := &seamProvider{replies: []seamReply{
		{resp: &provider.Response{Content: "main delegates", StopReason: "tool_use", InputTokens: 1, OutputTokens: 1, ToolCalls: []provider.ToolCall{delegate("main-call", "depth-child")}}},
		{resp: &provider.Response{Content: "child delegates", StopReason: "tool_use", InputTokens: 2, OutputTokens: 2, ToolCalls: []provider.ToolCall{delegate("child-call", "depth-grandchild")}}},
		{resp: &provider.Response{Content: "grandchild result", StopReason: "end_turn", InputTokens: 5, OutputTokens: 5}},
		{resp: &provider.Response{Content: "child result", StopReason: "end_turn", InputTokens: 3, OutputTokens: 3}},
		{resp: &provider.Response{Content: "main result", StopReason: "end_turn", InputTokens: 4, OutputTokens: 4}},
	}}

	maxTokens := 1000
	var stdout, stderr bytes.Buffer
	result, err := run(context.Background(), Options{
		AgentName: "depth-main",
		Prompt:    "delegate twice",
		Stdin:     strings.NewReader(""),
		Stdout:    &stdout,
		Stderr:    &stderr,
		Verbose:   true,
		MaxTokens: &maxTokens,
	}, nestedSeam(t, prov))
	if err != nil {
		t.Fatalf("run() error = %v; stderr = %s", err, stderr.String())
	}
	if result.Content != "main result" {
		t.Errorf("Content = %q, want the Main final text", result.Content)
	}

	requests := prov.Requests()
	if len(requests) != 5 {
		t.Fatalf("provider requests = %d, want 5 (main, child, grandchild, child, main)", len(requests))
	}
	wantLevels := []struct{ system, model string }{
		{"main system", "claude-sonnet-4-20250514"},
		{"child system", "claude-3-5-haiku-20241022"},
		{"grandchild system", "claude-3-opus-20240229"},
		{"child system", "claude-3-5-haiku-20241022"},
		{"main system", "claude-sonnet-4-20250514"},
	}
	for i, want := range wantLevels {
		if requests[i].System != want.system || requests[i].Model != want.model {
			t.Errorf("request %d = {%q, %q}, want {%q, %q}", i+1, requests[i].System, requests[i].Model, want.system, want.model)
		}
	}
	// call_agent is offered at level 1 but not to the leaf at level 2.
	if !containsTool(requests[1], tool.CallAgentToolName) {
		t.Error("level 1 was not offered call_agent")
	}
	if containsTool(requests[2], tool.CallAgentToolName) {
		t.Error("the leaf at level 2 was offered call_agent")
	}
	for _, want := range []string{`[sub-agent] Calling "depth-child" (depth 1)`, `[sub-agent] Calling "depth-grandchild" (depth 2)`} {
		if !strings.Contains(stderr.String(), want) {
			t.Errorf("stderr missing %q: %s", want, stderr.String())
		}
	}
	// Every level counts against one shared budget.
	if result.Budget.Max != 1000 || result.Budget.Used != 30 || result.Budget.Exceeded {
		t.Errorf("Budget = %+v, want 30 of 1000 from all three levels", result.Budget)
	}
}

// --- Cancellation ---

// TestNested_ParentCancellationReachesDepthTwo cancels the parent context while
// the level-2 run is in flight and asserts the grandchild observes it.
func TestNested_ParentCancellationReachesDepthTwo(t *testing.T) {
	tmpDir := setupTestEnv(t, "[providers.anthropic]\napi_key = \"fake-key\"\n", "cancel-main", `name = "cancel-main"
model = "anthropic/claude-sonnet-4-20250514"
system_prompt = "main system"
sub_agents = ["cancel-child"]
max_turns = 2
`)
	writeAgent := func(name, definition string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(tmpDir, "axe", "agents", name+".toml"), []byte(definition), 0644); err != nil {
			t.Fatal(err)
		}
	}
	writeAgent("cancel-child", `name = "cancel-child"
model = "anthropic/claude-sonnet-4-20250514"
system_prompt = "child system"
sub_agents = ["cancel-grandchild"]
max_turns = 2
`)
	writeAgent("cancel-grandchild", `name = "cancel-grandchild"
model = "anthropic/claude-sonnet-4-20250514"
system_prompt = "grandchild system"
`)
	t.Setenv("ANTHROPIC_API_KEY", "test-key")

	grandchildStarted := make(chan struct{})
	var startOnce sync.Once
	delegate := func(id, agentName string) provider.ToolCall {
		return provider.ToolCall{ID: id, Name: tool.CallAgentToolName, Arguments: map[string]string{"agent": agentName, "task": "do it"}}
	}
	prov := &seamProvider{}
	prov.send = func(ctx context.Context, req *provider.Request) (*provider.Response, error) {
		switch req.System {
		case "grandchild system":
			startOnce.Do(func() { close(grandchildStarted) })
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-time.After(5 * time.Second):
				return nil, fmt.Errorf("safety: the level-2 run observed no cancellation")
			}
		case "child system":
			if toolResultText(*req) == "" {
				return &provider.Response{Content: "child delegates", StopReason: "tool_use", ToolCalls: []provider.ToolCall{delegate("child-call", "cancel-grandchild")}}, nil
			}
			return &provider.Response{Content: "child recovered", StopReason: "end_turn"}, nil
		default:
			if toolResultText(*req) == "" {
				return &provider.Response{Content: "main delegates", StopReason: "tool_use", ToolCalls: []provider.ToolCall{delegate("main-call", "cancel-child")}}, nil
			}
			return &provider.Response{Content: "main done", StopReason: "end_turn"}, nil
		}
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	type runResult struct {
		result *Result
		err    error
	}
	done := make(chan runResult, 1)
	go func() {
		var stdout, stderr bytes.Buffer
		result, err := run(ctx, Options{
			AgentName: "cancel-main",
			Prompt:    "delegate",
			Stdin:     strings.NewReader(""),
			Stdout:    &stdout,
			Stderr:    &stderr,
		}, nestedSeam(t, prov))
		done <- runResult{result: result, err: err}
	}()

	select {
	case <-grandchildStarted:
	case <-time.After(5 * time.Second):
		t.Fatal("the level-2 run never started")
	}
	cancel()

	var got runResult
	select {
	case got = <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("the run did not finish after cancellation")
	}
	if got.err != nil {
		t.Fatalf("run() error = %v, want the fake to finish the Main Run", got.err)
	}

	var cancelled int
	for _, req := range prov.Requests() {
		for _, msg := range req.Messages {
			if msg.Role != "tool" {
				continue
			}
			for _, r := range msg.ToolResults {
				if r.IsError && strings.Contains(r.Content, context.Canceled.Error()) {
					cancelled++
					if !strings.HasPrefix(r.Content, "Error [cancelled]:") {
						t.Errorf("cancellation tool result = %q, want it to start with %q", r.Content, "Error [cancelled]:")
					}
					if req.System != "child system" {
						t.Errorf("cancellation surfaced at %q, want the level-1 run that called the grandchild", req.System)
					}
				}
			}
		}
	}
	if cancelled != 1 {
		t.Errorf("cancellation tool results = %d, want 1 recorded by the level-1 run", cancelled)
	}
}

// --- Credential and policy isolation ---

// TestNested_DoesNotInheritParentCredentials pins that a Nested Run resolves its
// own API key and base URL instead of the parent's Options overrides.
func TestNested_DoesNotInheritParentCredentials(t *testing.T) {
	tmpDir := setupTestEnv(t, `[providers.anthropic]
api_key = "config-key"
base_url = "https://config.example"
`, "cred-parent", `name = "cred-parent"
model = "anthropic/claude-sonnet-4-20250514"
sub_agents = ["cred-child"]
`)
	if err := os.WriteFile(filepath.Join(tmpDir, "axe", "agents", "cred-child.toml"),
		[]byte("name = \"cred-child\"\nmodel = \"anthropic/claude-sonnet-4-20250514\"\n"), 0644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("ANTHROPIC_API_KEY", "")
	t.Setenv("AXE_ANTHROPIC_BASE_URL", "")

	prov := &seamProvider{replies: []seamReply{
		toolReply("Delegating.", provider.ToolCall{ID: "delegate-1", Name: tool.CallAgentToolName, Arguments: map[string]string{"agent": "cred-child", "task": "say hi"}}),
		textReply("child ok"),
		textReply("parent ok"),
	}}
	stdout, stderr := newMockStdoutStderr()
	_, err := run(context.Background(), Options{
		AgentName: "cred-parent",
		Prompt:    "go",
		Stdin:     strings.NewReader(""),
		Stdout:    stdout,
		Stderr:    stderr,
		APIKey:    "parent-key",
		BaseURL:   "https://parent.example",
	}, nestedSeam(t, prov))
	if err != nil {
		t.Fatalf("run() error = %v; stderr = %s", err, stderr)
	}

	constructions := prov.Constructions()
	if len(constructions) != 2 {
		t.Fatalf("provider constructions = %d, want Main and Nested", len(constructions))
	}
	wantMain := seamConstruction{name: "anthropic", apiKey: "parent-key", baseURL: "https://parent.example"}
	if constructions[0] != wantMain {
		t.Errorf("Main construction = %+v, want %+v", constructions[0], wantMain)
	}
	wantNested := seamConstruction{name: "anthropic", apiKey: "config-key", baseURL: "https://config.example"}
	if constructions[1] != wantNested {
		t.Errorf("Nested construction = %+v, want its own resolved values %+v", constructions[1], wantNested)
	}
}

// TestNested_DoesNotInheritParentPolicy pins that a Nested Run resolves its own
// stream, [retry] and params.response_format from its own TOML instead of the
// parent's TOML or Options. The fake provider implements streaming, so the
// stream assertion can fail.
func TestNested_DoesNotInheritParentPolicy(t *testing.T) {
	tmpDir := setupTestEnv(t, "[providers.anthropic]\napi_key = \"fake-key\"\n", "policy-parent", `name = "policy-parent"
model = "anthropic/claude-sonnet-4-20250514"
sub_agents = ["policy-child"]
max_turns = 2
stream = true

[params]
response_format = "json_object"

[retry]
max_retries = 1
backoff = "fixed"
initial_delay_ms = 1
max_delay_ms = 1
`)
	if err := os.WriteFile(filepath.Join(tmpDir, "axe", "agents", "policy-child.toml"),
		[]byte("name = \"policy-child\"\nmodel = \"anthropic/claude-sonnet-4-20250514\"\n"), 0644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("ANTHROPIC_API_KEY", "test-key")

	prov := &seamProvider{replies: []seamReply{
		toolReply("Delegating.", provider.ToolCall{ID: "delegate-1", Name: tool.CallAgentToolName, Arguments: map[string]string{"agent": "policy-child", "task": "say hi"}}),
		errReply(&provider.ProviderError{Category: provider.ErrCategoryServer, Status: 500, Message: "transient"}),
		textReply("parent done"),
	}}
	stdout, stderr := newMockStdoutStderr()
	result, err := run(context.Background(), Options{
		AgentName: "policy-parent",
		Prompt:    "go",
		Stdin:     strings.NewReader(""),
		Stdout:    stdout,
		Stderr:    stderr,
		Stream:    true,
	}, nestedSeam(t, prov))
	if err != nil {
		t.Fatalf("run() error = %v; stderr = %s", err, stderr)
	}
	if result.Content != "parent done" {
		t.Errorf("Content = %q, want the parent final text", result.Content)
	}

	requests := prov.Requests()
	if len(requests) != 3 {
		t.Fatalf("provider requests = %d, want 3 (the Nested Run must not inherit the parent's retry)", len(requests))
	}
	if got := requests[0].ResponseFormat.Type; got != "json_object" {
		t.Errorf("parent ResponseFormat = %q, want json_object", got)
	}
	if got := requests[1].ResponseFormat.Type; got != "" {
		t.Errorf("Nested ResponseFormat = %q, want none inherited", got)
	}
	if streams := prov.StreamCalls(); streams != 2 {
		t.Errorf("stream calls = %d, want 2 for the parent only; the Nested Run must not inherit stream", streams)
	}
}

// TestNested_DoesNotInheritParentEmptyReplyRetries pins that a Nested Run keeps
// its own params.empty_reply_retries rather than the parent Options override.
func TestNested_DoesNotInheritParentEmptyReplyRetries(t *testing.T) {
	tmpDir := setupTestEnv(t, "[providers.anthropic]\napi_key = \"fake-key\"\n", "reply-parent", `name = "reply-parent"
model = "anthropic/claude-sonnet-4-20250514"
sub_agents = ["reply-child"]
max_turns = 2
`)
	if err := os.WriteFile(filepath.Join(tmpDir, "axe", "agents", "reply-child.toml"),
		[]byte("name = \"reply-child\"\nmodel = \"anthropic/claude-sonnet-4-20250514\"\n"), 0644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("ANTHROPIC_API_KEY", "test-key")

	prov := &seamProvider{replies: []seamReply{
		toolReply("Delegating.", provider.ToolCall{ID: "delegate-1", Name: tool.CallAgentToolName, Arguments: map[string]string{"agent": "reply-child", "task": "say hi"}}),
		{resp: &provider.Response{StopReason: "length"}},
		textReply("parent done"),
	}}
	stdout, stderr := newMockStdoutStderr()
	result, err := run(context.Background(), Options{
		AgentName:         "reply-parent",
		Prompt:            "go",
		Stdin:             strings.NewReader(""),
		Stdout:            stdout,
		Stderr:            stderr,
		EmptyReplyRetries: 2,
	}, nestedSeam(t, prov))
	if err != nil {
		t.Fatalf("run() error = %v; stderr = %s", err, stderr)
	}
	if got := len(prov.Requests()); got != 3 {
		t.Fatalf("provider requests = %d, want 3 (the Nested Run must not inherit the retry count)", got)
	}
	var nestedResult *provider.ToolResult
	for _, msg := range prov.Requests()[2].Messages {
		if msg.Role == "tool" && len(msg.ToolResults) == 1 {
			nestedResult = &msg.ToolResults[0]
		}
	}
	if nestedResult == nil || nestedResult.IsError || nestedResult.Content != "" {
		t.Errorf("Nested Outcome = %+v, want today's empty success without retries", nestedResult)
	}
	if result.Content != "parent done" {
		t.Errorf("Content = %q, want the Main final text", result.Content)
	}
}

// TestNested_TimeoutFromSubAgentsConfig pins the only wiring from the parent's
// [sub_agents_config] timeout to the Nested Run's per-level deadline.
func TestNested_TimeoutFromSubAgentsConfig(t *testing.T) {
	tmpDir := setupTestEnv(t, "[providers.anthropic]\napi_key = \"fake-key\"\n", "timeout-parent", `name = "timeout-parent"
model = "anthropic/claude-sonnet-4-20250514"
sub_agents = ["timeout-child"]
max_turns = 2

[sub_agents_config]
timeout = 1
`)
	if err := os.WriteFile(filepath.Join(tmpDir, "axe", "agents", "timeout-child.toml"),
		[]byte("name = \"timeout-child\"\nmodel = \"anthropic/claude-sonnet-4-20250514\"\nsystem_prompt = \"timeout child\"\n"), 0644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("ANTHROPIC_API_KEY", "test-key")

	prov := &seamProvider{}
	prov.send = func(ctx context.Context, req *provider.Request) (*provider.Response, error) {
		if req.System == "timeout child" {
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-time.After(5 * time.Second):
				return nil, fmt.Errorf("safety: the Nested Run observed no deadline")
			}
		}
		if toolResultText(*req) == "" {
			return &provider.Response{
				Content:    "Delegating.",
				StopReason: "tool_use",
				ToolCalls: []provider.ToolCall{{
					ID: "delegate-1", Name: tool.CallAgentToolName,
					Arguments: map[string]string{"agent": "timeout-child", "task": "do it"},
				}},
			}, nil
		}
		return &provider.Response{Content: "parent done", StopReason: "end_turn"}, nil
	}

	start := time.Now()
	stdout, stderr := newMockStdoutStderr()
	result, err := run(context.Background(), Options{
		AgentName: "timeout-parent",
		Prompt:    "delegate",
		Stdin:     strings.NewReader(""),
		Stdout:    stdout,
		Stderr:    stderr,
	}, nestedSeam(t, prov))
	elapsed := time.Since(start)
	if err != nil {
		t.Fatalf("run() error = %v; stderr = %s", err, stderr)
	}
	if elapsed < 900*time.Millisecond || elapsed > 4*time.Second {
		t.Errorf("run took %s, want the 1s [sub_agents_config] deadline to cut the Nested Run short", elapsed)
	}

	requests := prov.Requests()
	if len(requests) != 3 {
		t.Fatalf("provider requests = %d, want 3 (parent, nested, parent)", len(requests))
	}
	var nestedResult *provider.ToolResult
	for _, msg := range requests[2].Messages {
		if msg.Role == "tool" && len(msg.ToolResults) == 1 {
			nestedResult = &msg.ToolResults[0]
		}
	}
	if nestedResult == nil || !nestedResult.IsError {
		t.Fatalf("Nested Outcome = %+v, want a deadline error", nestedResult)
	}
	if !strings.Contains(nestedResult.Content, context.DeadlineExceeded.Error()) {
		t.Errorf("Nested Outcome = %q, want the deadline cause", nestedResult.Content)
	}
	if result.Content != "parent done" {
		t.Errorf("Content = %q, want the Main final text", result.Content)
	}
}

// TestNested_MemoryLimitWarningIsVerboseOnly pins the max_entries advisory for
// Nested Runs: quiet runs stay silent, verbose runs get the [sub-agent] axe gc
// guidance.
func TestNested_MemoryLimitWarningIsVerboseOnly(t *testing.T) {
	memPath := filepath.Join(t.TempDir(), "helper.md")
	if err := memory.AppendEntry(memPath, "earlier task", "earlier result"); err != nil {
		t.Fatal(err)
	}
	nestedAgentEnv(t, "helper", fmt.Sprintf(`name = "helper"
model = "anthropic/claude-sonnet-4-20250514"

[memory]
enabled = true
max_entries = 1
path = %q
`, memPath))

	for _, verbose := range []bool{false, true} {
		t.Run(fmt.Sprintf("verbose=%t", verbose), func(t *testing.T) {
			prov := &seamProvider{replies: []seamReply{textReply("done")}}
			var stderr bytes.Buffer

			got := executeCallAgent(nestedRun{
				call: provider.ToolCall{
					ID:        "nested-call",
					Name:      tool.CallAgentToolName,
					Arguments: map[string]string{"agent": "helper", "task": "do something"},
				},
				allowedAgents: []string{"helper"},
				globalConfig:  &config.GlobalConfig{},
				verbose:       verbose,
				stderr:        &stderr,
				newProvider:   nestedSeam(t, prov),
				ceiling:       ceiling{ctx: context.Background(), maxDepth: 3},
			})
			if got.IsError {
				t.Fatalf("Nested Run failed: %s", got.Content)
			}

			warning := `[sub-agent] Warning: agent "helper" memory has`
			if verbose {
				if !strings.Contains(stderr.String(), warning) || !strings.Contains(stderr.String(), "axe gc helper") {
					t.Errorf("stderr = %q, want the verbose [sub-agent] max_entries warning", stderr.String())
				}
				return
			}
			if strings.Contains(stderr.String(), "max_entries") {
				t.Errorf("stderr = %q, want no max_entries warning without verbose", stderr.String())
			}
		})
	}
}
