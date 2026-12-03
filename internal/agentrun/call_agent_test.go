package agentrun

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/jrswab/axe/internal/agent"
	"github.com/jrswab/axe/internal/artifact"
	"github.com/jrswab/axe/internal/config"
	"github.com/jrswab/axe/internal/memory"
	"github.com/jrswab/axe/internal/provider"
	"github.com/jrswab/axe/internal/testutil"
	"github.com/jrswab/axe/internal/tool"
)

func TestExecuteCallAgent_EmptyAgentName(t *testing.T) {
	call := provider.ToolCall{
		ID:        "test-1",
		Name:      tool.CallAgentToolName,
		Arguments: map[string]string{"agent": "", "task": "do something"},
	}
	opts := Parent{
		AllowedAgents: []string{"helper"},
		MaxDepth:      3,
		Depth:         0,
	}
	result := CallAgent(context.Background(), call, opts)
	if !result.IsError {
		t.Fatal("expected IsError=true for empty agent name")
	}
	want := `Error: sub-agent "" failed (cause: config) - "agent" argument is required. Retrying will not succeed; proceed without this result.`
	if result.Content != want {
		t.Errorf("Content = %q, want %q", result.Content, want)
	}
	if result.CallID != "test-1" {
		t.Errorf("CallID = %q, want %q", result.CallID, "test-1")
	}
}

func TestExecuteCallAgent_EmptyTask(t *testing.T) {
	call := provider.ToolCall{
		ID:        "test-2",
		Name:      tool.CallAgentToolName,
		Arguments: map[string]string{"agent": "helper", "task": ""},
	}
	opts := Parent{
		AllowedAgents: []string{"helper"},
		MaxDepth:      3,
		Depth:         0,
	}
	result := CallAgent(context.Background(), call, opts)
	if !result.IsError {
		t.Fatal("expected IsError=true for empty task")
	}
	want := `Error: sub-agent "helper" failed (cause: config) - "task" argument is required. Retrying will not succeed; proceed without this result.`
	if result.Content != want {
		t.Errorf("Content = %q, want %q", result.Content, want)
	}
}

func TestExecuteCallAgent_AgentNotAllowed(t *testing.T) {
	call := provider.ToolCall{
		ID:        "test-3",
		Name:      tool.CallAgentToolName,
		Arguments: map[string]string{"agent": "unknown", "task": "do something"},
	}
	opts := Parent{
		AllowedAgents: []string{"helper", "runner"},
		MaxDepth:      3,
		Depth:         0,
	}
	result := CallAgent(context.Background(), call, opts)
	if !result.IsError {
		t.Fatal("expected IsError=true for unknown agent")
	}
	want := `Error: sub-agent "unknown" failed (cause: config) - agent "unknown" is not in this agent's sub_agents list. Retrying will not succeed; proceed without this result.`
	if result.Content != want {
		t.Errorf("Content = %q, want %q", result.Content, want)
	}
}

func TestExecuteCallAgent_DepthLimitReached(t *testing.T) {
	t.Run("fixture", func(t *testing.T) {
		call := provider.ToolCall{
			ID:        "test-4",
			Name:      tool.CallAgentToolName,
			Arguments: map[string]string{"agent": "helper", "task": "do something"},
		}
		// Remaining depth 0 (MaxDepth - Depth) at depth 3.
		opts := Parent{
			AllowedAgents: []string{"helper"},
			MaxDepth:      3,
			Depth:         3,
		}
		result := CallAgent(context.Background(), call, opts)
		if !result.IsError {
			t.Fatal("expected IsError=true for depth limit")
		}
		want := `Error: sub-agent "helper" failed (cause: ceiling) - maximum sub-agent depth (3) reached. Retrying will not succeed; proceed without this result.`
		if result.Content != want {
			t.Errorf("Content = %q, want %q", result.Content, want)
		}
	})

	t.Run("not offered", func(t *testing.T) {
		agentsDir := setupToolTestAgentsDir(t)
		writeToolTestAgent(t, agentsDir, "h", "name = \"h\"\n"+nestedResultModel+"sub_agents = [\"x\"]\ntools = [\"read_file\"]\n")
		mock := testutil.NewMockLLMServer(t, []testutil.MockLLMResponse{testutil.AnthropicResponse("ok")})
		t.Setenv("ANTHROPIC_API_KEY", "k")
		t.Setenv("AXE_ANTHROPIC_BASE_URL", mock.URL())

		result := CallAgent(context.Background(), nestedCall("h"), Parent{
			AllowedAgents: []string{"h"},
			Depth:         2,
			MaxDepth:      3,
			GlobalConfig:  &config.GlobalConfig{},
		})

		if result.IsError || result.Content != "ok" {
			t.Fatalf("result = {IsError: %v, Content: %q}, want {IsError: false, Content: %q}", result.IsError, result.Content, "ok")
		}
		if got := mock.RequestCount(); got != 1 {
			t.Fatalf("LLM requests = %d, want 1", got)
		}
		if names := requestToolNames(t, mock.Requests[0].Body); !reflect.DeepEqual(names, []string{"read_file"}) {
			t.Errorf("tools = %v, want only read_file (remaining depth 0)", names)
		}
	})

	t.Run("run max_depth 1", func(t *testing.T) {
		setupNestedRun(t,
			"name = \"p\"\n"+nestedResultModel+"system_prompt = \"ROLE-P\"\nsub_agents = [\"c\"]\n[sub_agents_config]\nmax_depth = 1\n",
			map[string]string{
				"c": "name = \"c\"\n" + nestedResultModel + "system_prompt = \"ROLE-C\"\nsub_agents = [\"g\"]\ntools = [\"read_file\"]\n",
			},
		)
		mock := testutil.NewMockLLMServer(t, []testutil.MockLLMResponse{
			delegateTo("c"),
			delegateTo("g"),
			testutil.AnthropicResponse("c done"),
			testutil.AnthropicResponse("p done"),
		})
		t.Setenv("AXE_ANTHROPIC_BASE_URL", mock.URL())

		o := Run(context.Background(), Spec{
			AgentName: "p",
			Prompt:    "hello",
			Stdin:     strings.NewReader(""),
			Stderr:    io.Discard,
			Construct: realAnthropic,
		})

		if o.Cause != CauseOK {
			t.Fatalf("Cause = %q, want ok (err %v)", o.Cause, o.Err)
		}
		if got := mock.RequestCount(); got != 4 {
			t.Fatalf("LLM requests = %d, want 4 (no grandchild request)", got)
		}
		if !strings.Contains(mock.Requests[1].Body, "ROLE-C") || !strings.Contains(mock.Requests[2].Body, "ROLE-C") {
			t.Fatalf("requests 1 and 2 are not c's")
		}
		if names := requestToolNames(t, mock.Requests[1].Body); !reflect.DeepEqual(names, []string{"read_file"}) {
			t.Errorf("c tools = %v, want only read_file", names)
		}
		got := anthropicToolResults(t, mock.Requests[2].Body)["ca-g"]
		want := provider.ToolResult{CallID: "ca-g", Content: `Error: sub-agent "g" failed (cause: ceiling) - maximum sub-agent depth (1) reached. Retrying will not succeed; proceed without this result.`, IsError: true}
		if got != want {
			t.Errorf("c's call_agent result = %+v, want %+v", got, want)
		}
	})
}

func TestExecuteCallAgent_AgentNotFound(t *testing.T) {
	_ = setupToolTestAgentsDir(t)

	call := provider.ToolCall{
		ID:        "test-5",
		Name:      tool.CallAgentToolName,
		Arguments: map[string]string{"agent": "nonexistent", "task": "do something"},
	}
	opts := Parent{
		AllowedAgents: []string{"nonexistent"},
		MaxDepth:      3,
		Depth:         0,
	}
	result := CallAgent(context.Background(), call, opts)
	if !result.IsError {
		t.Fatal("expected IsError=true for missing agent")
	}
	if !strings.Contains(result.Content, "failed to load agent") {
		t.Errorf("Content = %q, want to contain 'failed to load agent'", result.Content)
	}
	if result.CallID != "test-5" {
		t.Errorf("CallID = %q, want %q", result.CallID, "test-5")
	}
}

func TestExecuteCallAgent_Success(t *testing.T) {
	agentsDir := setupToolTestAgentsDir(t)

	// Start mock provider server that returns a simple text response
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		resp := map[string]interface{}{
			"id":    "msg_123",
			"type":  "message",
			"model": "claude-sonnet-4-20250514",
			"role":  "assistant",
			"content": []map[string]interface{}{
				{"type": "text", "text": "Sub-agent result here"},
			},
			"stop_reason": "end_turn",
			"usage": map[string]int{
				"input_tokens":  10,
				"output_tokens": 5,
			},
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(resp)
	}))
	defer server.Close()

	// Write sub-agent TOML pointing at our test server
	toml := `name = "helper"
model = "anthropic/claude-sonnet-4-20250514"
system_prompt = "You are a helper."
`
	writeToolTestAgent(t, agentsDir, "helper", toml)

	// Set API key env var for anthropic
	t.Setenv("ANTHROPIC_API_KEY", "test-key")
	// Set base URL to our test server
	t.Setenv("AXE_ANTHROPIC_BASE_URL", server.URL)

	call := provider.ToolCall{
		ID:        "test-6",
		Name:      tool.CallAgentToolName,
		Arguments: map[string]string{"agent": "helper", "task": "say hello"},
	}
	opts := Parent{
		AllowedAgents: []string{"helper"},
		MaxDepth:      3,
		Depth:         0,
		GlobalConfig:  &config.GlobalConfig{},
	}
	result := CallAgent(context.Background(), call, opts)
	if result.IsError {
		t.Fatalf("expected IsError=false, got error: %s", result.Content)
	}
	if result.Content != "Sub-agent result here" {
		t.Errorf("Content = %q, want %q", result.Content, "Sub-agent result here")
	}
	if result.CallID != "test-6" {
		t.Errorf("CallID = %q, want %q", result.CallID, "test-6")
	}
}

func TestExecuteCallAgent_ParamsPresence(t *testing.T) {
	tests := []struct {
		name          string
		params        string
		wantRaw       string
		wantEffortRaw string
	}{
		{name: "explicit zero", params: "[params]\ntemperature = 0.0", wantRaw: "0"},
		{name: "nonzero", params: "[params]\ntemperature = 0.7", wantRaw: "0.7"},
		{name: "reasoning effort low", params: "[params]\nreasoning_effort = \"low\"", wantEffortRaw: `"low"`},
		{name: "unset"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			agentsDir := setupToolTestAgentsDir(t)
			var gotBody []byte
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				gotBody, _ = io.ReadAll(r.Body)
				_ = json.NewEncoder(w).Encode(map[string]interface{}{
					"model":   "gpt-4o",
					"choices": []map[string]interface{}{{"message": map[string]string{"content": "done"}, "finish_reason": "stop"}},
					"usage":   map[string]int{"prompt_tokens": 1, "completion_tokens": 1},
				})
			}))
			defer server.Close()

			writeToolTestAgent(t, agentsDir, "helper", "name = \"helper\"\nmodel = \"openai/gpt-4o\"\n"+tt.params)
			t.Setenv("OPENAI_API_KEY", "test-key")
			t.Setenv("AXE_OPENAI_BASE_URL", server.URL)
			result := CallAgent(context.Background(), provider.ToolCall{
				ID:        "params-test",
				Name:      tool.CallAgentToolName,
				Arguments: map[string]string{"agent": "helper", "task": "say hello"},
			}, Parent{
				AllowedAgents: []string{"helper"},
				MaxDepth:      3,
				GlobalConfig:  &config.GlobalConfig{},
			})
			if result.IsError {
				t.Fatalf("CallAgent() error = %s", result.Content)
			}
			var body map[string]json.RawMessage
			if err := json.Unmarshal(gotBody, &body); err != nil {
				t.Fatalf("failed to parse request body: %v", err)
			}
			if got := string(body["temperature"]); got != tt.wantRaw {
				t.Errorf("temperature = %q, want %q", got, tt.wantRaw)
			}
			if got := string(body["reasoning_effort"]); got != tt.wantEffortRaw {
				t.Errorf("reasoning_effort = %q, want %q", got, tt.wantEffortRaw)
			}
		})
	}
}

func TestExecuteCallAgent_CacheChoicePerTurn(t *testing.T) {
	// R1/T1: each Nested Run resolves its own choice on every turn. Wire intent
	// follows https://platform.claude.com/docs/en/build-with-claude/prompt-caching
	// (retrieved 2026-11-18): a system breakpoint covers preceding static tools,
	// not dynamic messages. These local requests do not establish cache hits.
	tests := []struct {
		name       string
		params     string
		wantSystem string
	}{
		{
			name:       "omitted",
			wantSystem: `[{"type":"text","text":"You are a cache-choice helper.","cache_control":{"type":"ephemeral"}}]`,
		},
		{
			name:       "true",
			params:     "[params]\ncache_enabled = true\n",
			wantSystem: `[{"type":"text","text":"You are a cache-choice helper.","cache_control":{"type":"ephemeral"}}]`,
		},
		{
			name:       "false",
			params:     "[params]\ncache_enabled = false\n",
			wantSystem: `"You are a cache-choice helper."`,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Arrange: a real, read-only builtin lists only an isolated fixture.
			agentsDir := setupToolTestAgentsDir(t)
			workdir := t.TempDir()
			if err := os.WriteFile(filepath.Join(workdir, "entry.txt"), []byte("fixture"), 0600); err != nil {
				t.Fatal(err)
			}
			writeToolTestAgent(t, agentsDir, "cache-helper", fmt.Sprintf(`name = "cache-helper"
model = "anthropic/claude-sonnet-4-20250514"
system_prompt = "You are a cache-choice helper."
workdir = %q
max_turns = 2
tools = ["list_directory"]
%s`, workdir, tt.params))
			server := testutil.NewMockLLMServer(t, []testutil.MockLLMResponse{
				testutil.AnthropicToolUseResponse("Inspecting the fixture.", []testutil.MockToolCall{
					{ID: "list-1", Name: "list_directory", Input: map[string]string{"path": "."}},
				}),
				testutil.AnthropicResponse("Inspection complete."),
			})
			t.Setenv("ANTHROPIC_API_KEY", "test-key")
			t.Setenv("AXE_ANTHROPIC_BASE_URL", server.URL())

			// Act through the Nested Run entry, allowing its normal two-turn loop.
			result := CallAgent(context.Background(), provider.ToolCall{
				ID:   "cache-choice",
				Name: tool.CallAgentToolName,
				Arguments: map[string]string{
					"agent":   "cache-helper",
					"task":    "List the isolated fixture and summarize its contents without modifying any files or reading outside the fixture directory.",
					"context": "This is dynamic Nested context, not a static instruction. Preserve it in the conversation throughout the tool turn.",
				},
			}, Parent{
				AllowedAgents: []string{"cache-helper"},
				AgentsDir:     agentsDir,
				MaxDepth:      3,
				GlobalConfig:  &config.GlobalConfig{},
			})

			// Assert literal JSON contracts, independently of production wire types.
			if result.IsError || result.Content != "Inspection complete." {
				t.Fatalf("CallAgent() = %+v, want successful final text", result)
			}
			if got := server.RequestCount(); got != 2 {
				t.Fatalf("request count = %d, want 2", got)
			}
			decode := func(raw string) interface{} {
				t.Helper()
				var value interface{}
				if err := json.Unmarshal([]byte(raw), &value); err != nil {
					t.Fatalf("invalid JSON %q: %v", raw, err)
				}
				return value
			}
			wantMessages := []string{
				`[{"role":"user","content":"Task: List the isolated fixture and summarize its contents without modifying any files or reading outside the fixture directory.\n\nContext:\nThis is dynamic Nested context, not a static instruction. Preserve it in the conversation throughout the tool turn."}]`,
				`[{"role":"user","content":"Task: List the isolated fixture and summarize its contents without modifying any files or reading outside the fixture directory.\n\nContext:\nThis is dynamic Nested context, not a static instruction. Preserve it in the conversation throughout the tool turn."},{"role":"assistant","content":[{"type":"text","text":"Inspecting the fixture."},{"type":"tool_use","id":"list-1","name":"list_directory","input":{"path":"."}}]},{"role":"user","content":[{"type":"tool_result","tool_use_id":"list-1","content":"entry.txt","is_error":false}]}]`,
			}
			var firstTools interface{}
			for turn, request := range server.Requests {
				var body map[string]json.RawMessage
				if err := json.Unmarshal([]byte(request.Body), &body); err != nil {
					t.Fatalf("turn %d: decode request: %v", turn+1, err)
				}
				if !reflect.DeepEqual(decode(string(body["system"])), decode(tt.wantSystem)) {
					t.Errorf("turn %d: system = %s, want %s", turn+1, body["system"], tt.wantSystem)
				}
				if !reflect.DeepEqual(decode(string(body["messages"])), decode(wantMessages[turn])) {
					t.Errorf("turn %d: dynamic messages = %s, want %s", turn+1, body["messages"], wantMessages[turn])
				}
				var tools []map[string]json.RawMessage
				if err := json.Unmarshal(body["tools"], &tools); err != nil {
					t.Fatalf("turn %d: decode tools: %v", turn+1, err)
				}
				if len(tools) != 1 || string(tools[0]["name"]) != `"list_directory"` {
					t.Errorf("turn %d: tools = %s, want only list_directory", turn+1, body["tools"])
				}
				if strings.Contains(string(body["tools"]), `"cache_control"`) || strings.Contains(string(body["tools"]), "dynamic Nested context") || strings.Contains(string(body["tools"]), "List the isolated fixture") {
					t.Errorf("turn %d: tools contain a redundant cache hint or dynamic content: %s", turn+1, body["tools"])
				}
				if turn == 0 {
					firstTools = decode(string(body["tools"]))
				} else if !reflect.DeepEqual(decode(string(body["tools"])), firstTools) {
					t.Errorf("turn %d: static tools changed: %s", turn+1, body["tools"])
				}
			}
			if !t.Failed() {
				t.Logf("%s: both turns preserve the cache choice and dynamic conversation", tt.name)
			}
		})
	}
}

func TestExecuteCallAgent_DynamicContextOutsideStaticPrefix(t *testing.T) {
	// Anthropic's documented prefix order is tools, system, then messages:
	// https://platform.claude.com/docs/en/build-with-claude/prompt-caching
	// (retrieved 2026-11-18). These local wire checks do not prove a cache hit.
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
			agentsDir := setupToolTestAgentsDir(t)
			workdir := t.TempDir()
			var responses []testutil.MockLLMResponse
			for _, tc := range cases {
				if err := os.Mkdir(filepath.Join(workdir, tc.path), 0700); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(workdir, tc.path, tc.result), []byte("private fixture"), 0600); err != nil {
					t.Fatal(err)
				}
				responses = append(responses,
					testutil.AnthropicToolUseResponse(tc.assistant, []testutil.MockToolCall{
						{ID: tc.callID, Name: "list_directory", Input: map[string]string{"path": tc.path}},
					}),
					testutil.AnthropicResponseWithCacheTokens(tc.final, 10, 5, 3, 4),
				)
			}
			writeToolTestAgent(t, agentsDir, "prefix-helper", fmt.Sprintf(`name = "prefix-helper"
model = "anthropic/claude-sonnet-4-20250514"
system_prompt = "Static helper instructions."
workdir = %q
max_turns = 2
tools = ["list_directory"]
[params]
cache_enabled = %t
`, workdir, cacheEnabled))
			server := testutil.NewMockLLMServer(t, responses)
			t.Setenv("ANTHROPIC_API_KEY", "test-key")
			t.Setenv("AXE_ANTHROPIC_BASE_URL", server.URL())

			for _, tc := range cases {
				args := map[string]string{"agent": "prefix-helper", "task": tc.task}
				if tc.taskContext != "" {
					args["context"] = tc.taskContext
				}
				outcome := CallAgent(context.Background(), provider.ToolCall{
					ID: "parent-" + tc.callID, Name: tool.CallAgentToolName, Arguments: args,
				}, Parent{AllowedAgents: []string{"prefix-helper"}, AgentsDir: agentsDir, MaxDepth: 3, GlobalConfig: &config.GlobalConfig{}})
				want := provider.ToolResult{CallID: "parent-" + tc.callID, Content: tc.final}
				if outcome != want {
					t.Errorf("%s: Nested Outcome = %+v, want final text only %+v", tc.name, outcome, want)
				}
			}
			if got := server.RequestCount(); got != 2*len(cases) {
				t.Fatalf("request count = %d, want %d", got, 2*len(cases))
			}

			decode := func(raw string) interface{} {
				t.Helper()
				var value interface{}
				if err := json.Unmarshal([]byte(raw), &value); err != nil {
					t.Fatalf("invalid JSON %q: %v", raw, err)
				}
				return value
			}
			wantSystem := `"Static helper instructions."`
			if cacheEnabled {
				wantSystem = `[{"type":"text","text":"Static helper instructions.","cache_control":{"type":"ephemeral"}}]`
			}
			wantTools := `[{"name":"list_directory","description":"List the contents of a directory relative to the working directory. Returns one entry per line; subdirectories are suffixed with /.","input_schema":{"type":"object","properties":{"path":{"type":"string","description":"Relative path to the directory to list. Use \".\" to list the working directory root."},"artifact":{"type":"string","description":"When \"true\", list the artifact directory instead of the working directory."}},"required":["path"]}}]`
			var firstSystem, firstTools interface{}
			for i, request := range server.Requests {
				tc := cases[i/2]
				var body map[string]json.RawMessage
				if err := json.Unmarshal([]byte(request.Body), &body); err != nil {
					t.Fatalf("request %d: decode: %v", i+1, err)
				}
				system, tools := decode(string(body["system"])), decode(string(body["tools"]))
				if !reflect.DeepEqual(system, decode(wantSystem)) || !reflect.DeepEqual(tools, decode(wantTools)) {
					t.Errorf("request %d: static system/tools = %s / %s", i+1, body["system"], body["tools"])
				}
				if i == 0 {
					firstSystem, firstTools = system, tools
				} else if !reflect.DeepEqual(system, firstSystem) || !reflect.DeepEqual(tools, firstTools) {
					t.Errorf("request %d: static prefix changed across turns or Nested Runs", i+1)
				}

				user := "Task: " + tc.task
				if tc.taskContext != "" {
					user += "\n\nContext:\n" + tc.taskContext
				}
				messages := []interface{}{map[string]interface{}{"role": "user", "content": user}}
				if i%2 == 1 {
					messages = append(messages,
						map[string]interface{}{"role": "assistant", "content": []interface{}{
							map[string]interface{}{"type": "text", "text": tc.assistant},
							map[string]interface{}{"type": "tool_use", "id": tc.callID, "name": "list_directory", "input": map[string]interface{}{"path": tc.path}},
						}},
						map[string]interface{}{"role": "user", "content": []interface{}{
							map[string]interface{}{"type": "tool_result", "tool_use_id": tc.callID, "content": tc.result, "is_error": false},
						}},
					)
				}
				if got := decode(string(body["messages"])); !reflect.DeepEqual(got, messages) {
					t.Errorf("%s turn %d: messages = %s, want %#v", tc.name, i%2+1, body["messages"], messages)
				}
			}
		})
	}
}

func TestExecuteCallAgent_WithContext(t *testing.T) {
	agentsDir := setupToolTestAgentsDir(t)

	var receivedBody map[string]interface{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewDecoder(r.Body).Decode(&receivedBody)
		resp := map[string]interface{}{
			"id":    "msg_123",
			"type":  "message",
			"model": "claude-sonnet-4-20250514",
			"role":  "assistant",
			"content": []map[string]interface{}{
				{"type": "text", "text": "done"},
			},
			"stop_reason": "end_turn",
			"usage":       map[string]int{"input_tokens": 10, "output_tokens": 5},
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(resp)
	}))
	defer server.Close()

	writeToolTestAgent(t, agentsDir, "helper", `name = "helper"`+"\n"+`model = "anthropic/claude-sonnet-4-20250514"`)
	t.Setenv("ANTHROPIC_API_KEY", "test-key")
	t.Setenv("AXE_ANTHROPIC_BASE_URL", server.URL)

	call := provider.ToolCall{
		ID:   "test-7",
		Name: tool.CallAgentToolName,
		Arguments: map[string]string{
			"agent":   "helper",
			"task":    "analyze code",
			"context": "The code is in main.go",
		},
	}
	opts := Parent{
		AllowedAgents: []string{"helper"},
		MaxDepth:      3,
		Depth:         0,
		GlobalConfig:  &config.GlobalConfig{},
	}
	result := CallAgent(context.Background(), call, opts)
	if result.IsError {
		t.Fatalf("expected IsError=false, got error: %s", result.Content)
	}

	// Verify the user message contains both task and context
	messages, ok := receivedBody["messages"].([]interface{})
	if !ok || len(messages) == 0 {
		t.Fatal("no messages in request body")
	}
	firstMsg, ok := messages[0].(map[string]interface{})
	if !ok {
		t.Fatal("first message is not a map")
	}
	content, _ := firstMsg["content"].(string)
	if !strings.Contains(content, "Task: analyze code") {
		t.Errorf("user message missing task: %q", content)
	}
	if !strings.Contains(content, "Context:\nThe code is in main.go") {
		t.Errorf("user message missing context: %q", content)
	}
}

func TestExecuteCallAgent_WithoutContext(t *testing.T) {
	agentsDir := setupToolTestAgentsDir(t)

	var receivedBody map[string]interface{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewDecoder(r.Body).Decode(&receivedBody)
		resp := map[string]interface{}{
			"id":    "msg_123",
			"type":  "message",
			"model": "claude-sonnet-4-20250514",
			"role":  "assistant",
			"content": []map[string]interface{}{
				{"type": "text", "text": "done"},
			},
			"stop_reason": "end_turn",
			"usage":       map[string]int{"input_tokens": 10, "output_tokens": 5},
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(resp)
	}))
	defer server.Close()

	writeToolTestAgent(t, agentsDir, "helper", `name = "helper"`+"\n"+`model = "anthropic/claude-sonnet-4-20250514"`)
	t.Setenv("ANTHROPIC_API_KEY", "test-key")
	t.Setenv("AXE_ANTHROPIC_BASE_URL", server.URL)

	call := provider.ToolCall{
		ID:        "test-8",
		Name:      tool.CallAgentToolName,
		Arguments: map[string]string{"agent": "helper", "task": "analyze code"},
	}
	opts := Parent{
		AllowedAgents: []string{"helper"},
		MaxDepth:      3,
		Depth:         0,
		GlobalConfig:  &config.GlobalConfig{},
	}
	result := CallAgent(context.Background(), call, opts)
	if result.IsError {
		t.Fatalf("expected IsError=false, got error: %s", result.Content)
	}

	// Verify the user message contains only task (no context section)
	messages, ok := receivedBody["messages"].([]interface{})
	if !ok || len(messages) == 0 {
		t.Fatal("no messages in request body")
	}
	firstMsg, ok := messages[0].(map[string]interface{})
	if !ok {
		t.Fatal("first message is not a map")
	}
	content, _ := firstMsg["content"].(string)
	if !strings.Contains(content, "Task: analyze code") {
		t.Errorf("user message missing task: %q", content)
	}
	if strings.Contains(content, "Context:") {
		t.Errorf("user message should not contain Context section: %q", content)
	}
}

func TestExecuteCallAgent_APIError(t *testing.T) {
	agentsDir := setupToolTestAgentsDir(t)

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte(`{"type":"error","error":{"type":"server_error","message":"Internal server error"}}`))
	}))
	defer server.Close()

	writeToolTestAgent(t, agentsDir, "helper", `name = "helper"`+"\n"+`model = "anthropic/claude-sonnet-4-20250514"`)
	t.Setenv("ANTHROPIC_API_KEY", "test-key")
	t.Setenv("AXE_ANTHROPIC_BASE_URL", server.URL)

	call := provider.ToolCall{
		ID:        "test-9",
		Name:      tool.CallAgentToolName,
		Arguments: map[string]string{"agent": "helper", "task": "do something"},
	}
	opts := Parent{
		AllowedAgents: []string{"helper"},
		MaxDepth:      3,
		Depth:         0,
		GlobalConfig:  &config.GlobalConfig{},
	}
	result := CallAgent(context.Background(), call, opts)
	if !result.IsError {
		t.Fatal("expected IsError=true for API error")
	}
	if !strings.Contains(result.Content, "sub-agent") {
		t.Errorf("Content = %q, want to contain 'sub-agent'", result.Content)
	}
	if !strings.Contains(result.Content, "You may retry or proceed without this result") {
		t.Errorf("Content missing retry suggestion: %q", result.Content)
	}
}

func TestExecuteCallAgent_MaxTurnsConfigured(t *testing.T) {
	agentsDir := setupToolTestAgentsDir(t)

	requestCount := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requestCount++
		w.Header().Set("Content-Type", "application/json")
		_, _ = fmt.Fprintf(w, `{"id":"msg_%d","type":"message","role":"assistant","content":[{"type":"text","text":"Tool call"},{"type":"tool_use","id":"tool_%d","name":"list_directory","input":{"path":"."}}],"model":"claude-sonnet-4-20250514","stop_reason":"tool_use","usage":{"input_tokens":10,"output_tokens":20}}`, requestCount, requestCount)
	}))
	defer server.Close()

	writeToolTestAgent(t, agentsDir, "helper", `name = "helper"
model = "anthropic/claude-sonnet-4-20250514"
max_turns = 2
tools = ["list_directory"]
`)
	t.Setenv("ANTHROPIC_API_KEY", "test-key")
	t.Setenv("AXE_ANTHROPIC_BASE_URL", server.URL)

	call := provider.ToolCall{
		ID:        "test-max-turns",
		Name:      tool.CallAgentToolName,
		Arguments: map[string]string{"agent": "helper", "task": "loop until max turns"},
	}
	opts := Parent{
		AllowedAgents: []string{"helper"},
		MaxDepth:      3,
		Depth:         0,
		GlobalConfig:  &config.GlobalConfig{},
	}
	result := CallAgent(context.Background(), call, opts)
	if !result.IsError {
		t.Fatal("expected IsError=true for max turns exceeded")
	}
	if !strings.Contains(result.Content, "failed (cause: runtime) - agent exceeded maximum conversation turns (2). You may retry or proceed without this result.") {
		t.Errorf("Content = %q, want configured max turns error", result.Content)
	}
	if requestCount != 2 {
		t.Errorf("requestCount = %d, want 2", requestCount)
	}
}

// TestExecuteCallAgent_DepthLimitNoTools verifies that a sub-agent at the depth limit
// runs without tools injected, even when the sub-agent has sub_agents configured.
// This tests Req 10.3: tools are only injected when newDepth < MaxDepth.
func TestExecuteCallAgent_DepthLimitNoTools(t *testing.T) {
	agentsDir := setupToolTestAgentsDir(t)

	var receivedBody string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		bodyBytes, _ := io.ReadAll(r.Body)
		receivedBody = string(bodyBytes)
		resp := map[string]interface{}{
			"id":    "msg_depth",
			"type":  "message",
			"model": "claude-sonnet-4-20250514",
			"role":  "assistant",
			"content": []map[string]interface{}{
				{"type": "text", "text": "depth-limited result"},
			},
			"stop_reason": "end_turn",
			"usage":       map[string]int{"input_tokens": 10, "output_tokens": 5},
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(resp)
	}))
	defer server.Close()

	// Sub-agent has sub_agents configured, but depth should prevent tool injection
	writeToolTestAgent(t, agentsDir, "deep-helper", `name = "deep-helper"
model = "anthropic/claude-sonnet-4-20250514"
sub_agents = ["another-agent"]
`)
	t.Setenv("ANTHROPIC_API_KEY", "test-key")
	t.Setenv("AXE_ANTHROPIC_BASE_URL", server.URL)

	call := provider.ToolCall{
		ID:        "test-depth-tools",
		Name:      tool.CallAgentToolName,
		Arguments: map[string]string{"agent": "deep-helper", "task": "do something"},
	}

	// Depth=2, MaxDepth=3: newDepth will be 3, which is NOT < 3, so no tools should be injected
	opts := Parent{
		AllowedAgents: []string{"deep-helper"},
		MaxDepth:      3,
		Depth:         2,
		GlobalConfig:  &config.GlobalConfig{},
	}
	result := CallAgent(context.Background(), call, opts)
	if result.IsError {
		t.Fatalf("expected IsError=false, got error: %s", result.Content)
	}
	if result.Content != "depth-limited result" {
		t.Errorf("Content = %q, want %q", result.Content, "depth-limited result")
	}

	// The request sent to the mock server should NOT contain tools
	if strings.Contains(receivedBody, `"tools"`) {
		t.Errorf("expected no 'tools' in request body when at depth limit, but found tools in: %s", receivedBody)
	}
}

func TestExecuteCallAgent_Timeout(t *testing.T) {
	agentsDir := setupToolTestAgentsDir(t)

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(3 * time.Second)
		resp := map[string]interface{}{
			"id":          "msg_123",
			"type":        "message",
			"model":       "claude-sonnet-4-20250514",
			"role":        "assistant",
			"content":     []map[string]interface{}{{"type": "text", "text": "done"}},
			"stop_reason": "end_turn",
			"usage":       map[string]int{"input_tokens": 10, "output_tokens": 5},
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(resp)
	}))
	defer server.Close()

	writeToolTestAgent(t, agentsDir, "helper", `name = "helper"`+"\n"+`model = "anthropic/claude-sonnet-4-20250514"`)
	t.Setenv("ANTHROPIC_API_KEY", "test-key")
	t.Setenv("AXE_ANTHROPIC_BASE_URL", server.URL)

	call := provider.ToolCall{
		ID:        "test-10",
		Name:      tool.CallAgentToolName,
		Arguments: map[string]string{"agent": "helper", "task": "do something"},
	}
	opts := Parent{
		AllowedAgents: []string{"helper"},
		MaxDepth:      3,
		Depth:         0,
		Timeout:       1, // 1 second timeout
		GlobalConfig:  &config.GlobalConfig{},
	}
	result := CallAgent(context.Background(), call, opts)
	if !result.IsError {
		t.Fatal("expected IsError=true for timeout")
	}
	if !strings.Contains(result.Content, "sub-agent") {
		t.Errorf("Content = %q, want to contain 'sub-agent'", result.Content)
	}
}

func TestExecuteCallAgent_MemoryEnabled_LoadsIntoPrompt(t *testing.T) {
	agentsDir := setupToolTestAgentsDir(t)

	// Set up XDG_DATA_HOME for memory file
	dataDir := t.TempDir()
	t.Setenv("XDG_DATA_HOME", dataDir)

	// Pre-populate the sub-agent's memory file
	memDir := filepath.Join(dataDir, "axe", "memory")
	if err := os.MkdirAll(memDir, 0755); err != nil {
		t.Fatalf("failed to create memory dir: %v", err)
	}
	memContent := "## 2026-02-28T10:00:00Z\n**Task:** previous task\n**Result:** previous result\n\n"
	memPath := filepath.Join(memDir, "helper.md")
	if err := os.WriteFile(memPath, []byte(memContent), 0644); err != nil {
		t.Fatalf("failed to write memory file: %v", err)
	}

	// Mock provider that captures the system prompt from the request body
	var receivedBody map[string]interface{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewDecoder(r.Body).Decode(&receivedBody)
		resp := map[string]interface{}{
			"id":    "msg_mem",
			"type":  "message",
			"model": "claude-sonnet-4-20250514",
			"role":  "assistant",
			"content": []map[string]interface{}{
				{"type": "text", "text": "done"},
			},
			"stop_reason": "end_turn",
			"usage":       map[string]int{"input_tokens": 10, "output_tokens": 5},
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(resp)
	}))
	defer server.Close()

	// Write sub-agent config with memory enabled
	toml := `name = "helper"
model = "anthropic/claude-sonnet-4-20250514"
system_prompt = "You are a helper."

[memory]
enabled = true
`
	writeToolTestAgent(t, agentsDir, "helper", toml)
	t.Setenv("ANTHROPIC_API_KEY", "test-key")
	t.Setenv("AXE_ANTHROPIC_BASE_URL", server.URL)

	call := provider.ToolCall{
		ID:        "test-mem-load",
		Name:      tool.CallAgentToolName,
		Arguments: map[string]string{"agent": "helper", "task": "do something"},
	}
	opts := Parent{
		AllowedAgents: []string{"helper"},
		MaxDepth:      3,
		Depth:         0,
		GlobalConfig:  &config.GlobalConfig{},
	}
	result := CallAgent(context.Background(), call, opts)
	if result.IsError {
		t.Fatalf("expected IsError=false, got error: %s", result.Content)
	}

	// Verify system prompt contains the memory section
	blocks, ok := receivedBody["system"].([]interface{})
	if !ok || len(blocks) != 1 {
		t.Fatalf("system = %#v, want exactly one text block", receivedBody["system"])
	}
	block, ok := blocks[0].(map[string]interface{})
	if !ok || block["type"] != "text" {
		t.Fatalf("system block = %#v, want text block", blocks[0])
	}
	system, ok := block["text"].(string)
	if !ok {
		t.Fatalf("system block text = %#v, want string", block["text"])
	}
	if !strings.Contains(system, "## Memory") {
		t.Errorf("system prompt missing '## Memory' section: %q", system)
	}
	if !strings.Contains(system, "previous task") {
		t.Errorf("system prompt missing memory entry content: %q", system)
	}
	if !strings.Contains(system, "previous result") {
		t.Errorf("system prompt missing memory entry result: %q", system)
	}
}

func TestExecuteCallAgent_MemoryEnabled_AppendsEntry(t *testing.T) {
	agentsDir := setupToolTestAgentsDir(t)

	// Set up XDG_DATA_HOME for memory file
	dataDir := t.TempDir()
	t.Setenv("XDG_DATA_HOME", dataDir)

	// Override Now for deterministic timestamps
	origNow := memory.Now
	memory.Now = func() time.Time {
		return time.Date(2026, 2, 28, 12, 0, 0, 0, time.UTC)
	}
	defer func() { memory.Now = origNow }()

	// Mock provider returning a known response
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		resp := map[string]interface{}{
			"id":    "msg_append",
			"type":  "message",
			"model": "claude-sonnet-4-20250514",
			"role":  "assistant",
			"content": []map[string]interface{}{
				{"type": "text", "text": "Sub-agent completed the task"},
			},
			"stop_reason": "end_turn",
			"usage":       map[string]int{"input_tokens": 10, "output_tokens": 5},
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(resp)
	}))
	defer server.Close()

	// Write sub-agent config with memory enabled
	toml := `name = "helper"
model = "anthropic/claude-sonnet-4-20250514"
system_prompt = "You are a helper."

[memory]
enabled = true
`
	writeToolTestAgent(t, agentsDir, "helper", toml)
	t.Setenv("ANTHROPIC_API_KEY", "test-key")
	t.Setenv("AXE_ANTHROPIC_BASE_URL", server.URL)

	call := provider.ToolCall{
		ID:        "test-mem-append",
		Name:      tool.CallAgentToolName,
		Arguments: map[string]string{"agent": "helper", "task": "do the thing"},
	}
	opts := Parent{
		AllowedAgents: []string{"helper"},
		MaxDepth:      3,
		Depth:         0,
		GlobalConfig:  &config.GlobalConfig{},
	}
	result := CallAgent(context.Background(), call, opts)
	if result.IsError {
		t.Fatalf("expected IsError=false, got error: %s", result.Content)
	}

	// Verify memory file was created with the correct entry
	memPath := filepath.Join(dataDir, "axe", "memory", "helper.md")
	data, err := os.ReadFile(memPath)
	if err != nil {
		t.Fatalf("failed to read memory file: %v", err)
	}
	content := string(data)

	if !strings.Contains(content, "## 2026-02-28T12:00:00Z") {
		t.Errorf("memory file missing timestamp: %q", content)
	}
	if !strings.Contains(content, "**Task:** Task: do the thing") {
		t.Errorf("memory file missing task: %q", content)
	}
	if !strings.Contains(content, "**Result:** Sub-agent completed the task") {
		t.Errorf("memory file missing result: %q", content)
	}
}

func TestExecuteCallAgent_MemoryDisabled_NoFileCreated(t *testing.T) {
	agentsDir := setupToolTestAgentsDir(t)

	// Set up XDG_DATA_HOME for memory file
	dataDir := t.TempDir()
	t.Setenv("XDG_DATA_HOME", dataDir)

	// Mock provider
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		resp := map[string]interface{}{
			"id":    "msg_nomem",
			"type":  "message",
			"model": "claude-sonnet-4-20250514",
			"role":  "assistant",
			"content": []map[string]interface{}{
				{"type": "text", "text": "done"},
			},
			"stop_reason": "end_turn",
			"usage":       map[string]int{"input_tokens": 10, "output_tokens": 5},
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(resp)
	}))
	defer server.Close()

	// Write sub-agent config with memory DISABLED (default)
	toml := `name = "helper"
model = "anthropic/claude-sonnet-4-20250514"
system_prompt = "You are a helper."
`
	writeToolTestAgent(t, agentsDir, "helper", toml)
	t.Setenv("ANTHROPIC_API_KEY", "test-key")
	t.Setenv("AXE_ANTHROPIC_BASE_URL", server.URL)

	call := provider.ToolCall{
		ID:        "test-mem-disabled",
		Name:      tool.CallAgentToolName,
		Arguments: map[string]string{"agent": "helper", "task": "do something"},
	}
	opts := Parent{
		AllowedAgents: []string{"helper"},
		MaxDepth:      3,
		Depth:         0,
		GlobalConfig:  &config.GlobalConfig{},
	}
	result := CallAgent(context.Background(), call, opts)
	if result.IsError {
		t.Fatalf("expected IsError=false, got error: %s", result.Content)
	}

	// Verify no memory file was created
	memPath := filepath.Join(dataDir, "axe", "memory", "helper.md")
	if _, err := os.Stat(memPath); err == nil {
		t.Errorf("expected no memory file at %s, but it exists", memPath)
	}
}

func TestExecuteCallAgent_MemoryEnabled_Error_NoEntryAppended(t *testing.T) {
	agentsDir := setupToolTestAgentsDir(t)

	// Set up XDG_DATA_HOME for memory file
	dataDir := t.TempDir()
	t.Setenv("XDG_DATA_HOME", dataDir)

	// Mock provider that returns an error
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte(`{"type":"error","error":{"type":"server_error","message":"Internal server error"}}`))
	}))
	defer server.Close()

	// Write sub-agent config with memory enabled
	toml := `name = "helper"
model = "anthropic/claude-sonnet-4-20250514"
system_prompt = "You are a helper."

[memory]
enabled = true
`
	writeToolTestAgent(t, agentsDir, "helper", toml)
	t.Setenv("ANTHROPIC_API_KEY", "test-key")
	t.Setenv("AXE_ANTHROPIC_BASE_URL", server.URL)

	call := provider.ToolCall{
		ID:        "test-mem-error",
		Name:      tool.CallAgentToolName,
		Arguments: map[string]string{"agent": "helper", "task": "do something"},
	}
	opts := Parent{
		AllowedAgents: []string{"helper"},
		MaxDepth:      3,
		Depth:         0,
		GlobalConfig:  &config.GlobalConfig{},
	}
	result := CallAgent(context.Background(), call, opts)
	if !result.IsError {
		t.Fatal("expected IsError=true for API error")
	}

	// Verify no memory file was created (error should prevent memory append)
	memPath := filepath.Join(dataDir, "axe", "memory", "helper.md")
	if _, err := os.Stat(memPath); err == nil {
		t.Errorf("expected no memory file at %s after error, but it exists", memPath)
	}
}

// TestExecuteCallAgent_LocalDirPropagated verifies that when AgentsBase is set,
// sub-agent configs are loaded from AgentsBase/axe/agents/ before falling back to global config.
func TestExecuteCallAgent_LocalDirPropagated(t *testing.T) {
	// Set up a temp XDG config dir (for fallback)
	xdgDir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", xdgDir)
	xdgAgentsDir := filepath.Join(xdgDir, "axe", "agents")
	if err := os.MkdirAll(xdgAgentsDir, 0755); err != nil {
		t.Fatalf("failed to create XDG agents dir: %v", err)
	}

	// Set up a temp AgentsBase dir with a sub-agent in axe/agents/
	agentsBaseDir := t.TempDir()
	localAgentsDir := filepath.Join(agentsBaseDir, "axe", "agents")
	if err := os.MkdirAll(localAgentsDir, 0755); err != nil {
		t.Fatalf("failed to create local agents dir: %v", err)
	}

	// Start mock provider server
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		resp := map[string]interface{}{
			"id":    "msg_local",
			"type":  "message",
			"model": "claude-sonnet-4-20250514",
			"role":  "assistant",
			"content": []map[string]interface{}{
				{"type": "text", "text": "Sub-agent result"},
			},
			"stop_reason": "end_turn",
			"usage":       map[string]int{"input_tokens": 10, "output_tokens": 5},
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(resp)
	}))
	defer server.Close()

	// Write a local-only agent in the local dir
	writeToolTestAgent(t, localAgentsDir, "local-helper", `name = "local-helper"
model = "anthropic/claude-sonnet-4-20250514"
`)

	// Write a global-only agent in XDG dir
	writeToolTestAgent(t, xdgAgentsDir, "global-helper", `name = "global-helper"
model = "anthropic/claude-sonnet-4-20250514"
`)

	t.Setenv("ANTHROPIC_API_KEY", "test-key")
	t.Setenv("AXE_ANTHROPIC_BASE_URL", server.URL)

	// Test 1: With AgentsBase set, local agent should be found in local dir
	call := provider.ToolCall{
		ID:        "test-local-found",
		Name:      tool.CallAgentToolName,
		Arguments: map[string]string{"agent": "local-helper", "task": "do something"},
	}
	opts := Parent{
		AllowedAgents: []string{"local-helper"},
		MaxDepth:      3,
		Depth:         0,
		GlobalConfig:  &config.GlobalConfig{},
		AgentsBase:    agentsBaseDir, // This should find local-helper in agentsBaseDir/axe/agents/
	}
	result := CallAgent(context.Background(), call, opts)
	if result.IsError {
		t.Fatalf("expected IsError=false for local agent, got error: %s", result.Content)
	}

	// Test 2: With AgentsBase set, fallback to XDG still works for global-only agents
	call2 := provider.ToolCall{
		ID:        "test-global-fallback",
		Name:      tool.CallAgentToolName,
		Arguments: map[string]string{"agent": "global-helper", "task": "do something"},
	}
	opts2 := Parent{
		AllowedAgents: []string{"global-helper"},
		MaxDepth:      3,
		Depth:         0,
		GlobalConfig:  &config.GlobalConfig{},
		AgentsBase:    agentsBaseDir, // Should fall back to XDG and find global-helper
	}
	result2 := CallAgent(context.Background(), call2, opts2)
	if result2.IsError {
		t.Fatalf("expected IsError=false for global agent (fallback), got error: %s", result2.Content)
	}

	// Test 3: With AgentsBase set but NOT pointing to local dir, local agent should not be found
	// (Using a different AgentsBase that doesn't have the agent)
	otherBaseDir := t.TempDir()
	call3 := provider.ToolCall{
		ID:        "test-local-not-found",
		Name:      tool.CallAgentToolName,
		Arguments: map[string]string{"agent": "local-helper", "task": "do something"},
	}
	opts3 := Parent{
		AllowedAgents: []string{"local-helper"},
		MaxDepth:      3,
		Depth:         0,
		GlobalConfig:  &config.GlobalConfig{},
		AgentsBase:    otherBaseDir, // This dir doesn't have local-helper, so XDG fallback should fail too
	}
	result3 := CallAgent(context.Background(), call3, opts3)
	if !result3.IsError {
		t.Fatal("expected IsError=true for agent not found")
	}
	if !strings.Contains(result3.Content, "failed to load agent") {
		t.Errorf("Content = %q, want to contain 'failed to load agent'", result3.Content)
	}
}

// TestDispatchToolCall_PassesArtifactContext verifies that executeToolCalls passes
// ArtifactDir and ArtifactTracker from the run state to ExecContext.
func TestDispatchToolCall_PassesArtifactContext(t *testing.T) {
	// Register a test tool that captures the ExecContext
	var capturedEC tool.ExecContext
	registry := tool.NewRegistry()
	registry.Register("test_artifact_capture", tool.ToolEntry{
		Definition: func() provider.Tool {
			return provider.Tool{
				Name:        "test_artifact_capture",
				Description: "Captures ExecContext for testing",
				Parameters:  map[string]provider.ToolParameter{},
			}
		},
		Execute: func(ctx context.Context, call provider.ToolCall, ec tool.ExecContext) provider.ToolResult {
			capturedEC = ec
			return provider.ToolResult{CallID: call.ID, Content: "captured"}
		},
	})

	// Create artifact tracker and directory for testing
	artifactDir := "/tmp/test-artifacts"
	tracker := &artifact.Tracker{}

	// Build the run state with artifact fields
	rs := &runState{
		cfg:             &agent.AgentConfig{},
		registry:        registry,
		verbose:         true,
		stderr:          os.Stderr,
		workdir:         "/tmp/workdir",
		allowedHosts:    []string{"example.com"},
		artifactDir:     artifactDir,
		artifactTracker: tracker,
	}

	// Create a tool call
	tc := provider.ToolCall{
		ID:        "test-artifact-1",
		Name:      "test_artifact_capture",
		Arguments: map[string]string{},
	}

	// Call executeToolCalls on the run state (the function we're testing)
	results, f := rs.executeToolCalls(context.Background(), []provider.ToolCall{tc})
	if f != nil {
		t.Fatalf("executeToolCalls() failure = %v", f)
	}
	result := results[0].Result

	// Verify result is not an error
	if result.IsError {
		t.Fatalf("expected no error, got: %s", result.Content)
	}

	// Verify artifact fields were passed through to ExecContext
	if capturedEC.ArtifactDir != artifactDir {
		t.Errorf("ArtifactDir = %q, want %q", capturedEC.ArtifactDir, artifactDir)
	}
	if capturedEC.ArtifactTracker != tracker {
		t.Error("ArtifactTracker not passed through to ExecContext")
	}

	// Verify other fields are also set correctly
	if capturedEC.Workdir != "/tmp/workdir" {
		t.Errorf("Workdir = %q, want %q", capturedEC.Workdir, "/tmp/workdir")
	}
	if !capturedEC.Verbose {
		t.Error("Verbose = false, want true")
	}
}
