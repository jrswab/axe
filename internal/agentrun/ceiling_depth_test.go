package agentrun

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"slices"
	"strings"
	"testing"

	"github.com/jrswab/axe/internal/config"
	"github.com/jrswab/axe/internal/provider"
	"github.com/jrswab/axe/internal/testutil"
	"github.com/jrswab/axe/internal/tool"
)

// requestToolNames decodes the tools[].name list of one Anthropic request body.
func requestToolNames(t *testing.T, body string) []string {
	t.Helper()
	var req struct {
		Tools []struct {
			Name string `json:"name"`
		} `json:"tools"`
	}
	if err := json.Unmarshal([]byte(body), &req); err != nil {
		t.Fatalf("decode request body: %v", err)
	}
	names := make([]string, 0, len(req.Tools))
	for _, tl := range req.Tools {
		names = append(names, tl.Name)
	}
	return names
}

// TestCallAgent_DepthCheckOrder pins that the argument, task and allow-list
// checks come before the depth check, and the depth check's text, at 0
// remaining depth (D2).
func TestCallAgent_DepthCheckOrder(t *testing.T) {
	tests := []struct {
		name string
		call provider.ToolCall
		opts Parent
		want string
	}{
		{
			name: "empty agent",
			call: provider.ToolCall{ID: "c1", Name: tool.CallAgentToolName, Arguments: map[string]string{"agent": "", "task": "T"}},
			opts: Parent{AllowedAgents: []string{"h"}, Depth: 3, MaxDepth: 3},
			want: `Error: sub-agent "" failed (cause: config) - "agent" argument is required. Retrying will not succeed; proceed without this result.`,
		},
		{
			name: "empty task",
			call: provider.ToolCall{ID: "c1", Name: tool.CallAgentToolName, Arguments: map[string]string{"agent": "h", "task": ""}},
			opts: Parent{AllowedAgents: []string{"h"}, Depth: 3, MaxDepth: 3},
			want: `Error: sub-agent "h" failed (cause: config) - "task" argument is required. Retrying will not succeed; proceed without this result.`,
		},
		{
			name: "agent not allowed",
			call: provider.ToolCall{ID: "c1", Name: tool.CallAgentToolName, Arguments: map[string]string{"agent": "z", "task": "T"}},
			opts: Parent{AllowedAgents: []string{"h"}, Depth: 3, MaxDepth: 3},
			want: `Error: sub-agent "z" failed (cause: config) - agent "z" is not in this agent's sub_agents list. Retrying will not succeed; proceed without this result.`,
		},
		{
			name: "remaining 0 at depth 0",
			call: nestedCall("h"),
			opts: Parent{AllowedAgents: []string{"h"}, Depth: 0, MaxDepth: 0},
			want: `Error: sub-agent "h" failed (cause: ceiling) - maximum sub-agent depth (0) reached. Retrying will not succeed; proceed without this result.`,
		},
		{
			name: "remaining 0 at depth 5",
			call: nestedCall("h"),
			opts: Parent{AllowedAgents: []string{"h"}, Depth: 5, MaxDepth: 5},
			want: `Error: sub-agent "h" failed (cause: ceiling) - maximum sub-agent depth (5) reached. Retrying will not succeed; proceed without this result.`,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			agentsDir := setupToolTestAgentsDir(t)
			writeToolTestAgent(t, agentsDir, "h", "name = \"h\"\n"+nestedResultModel)
			mock := testutil.NewMockLLMServer(t, nil)
			t.Setenv("ANTHROPIC_API_KEY", "k")
			t.Setenv("AXE_ANTHROPIC_BASE_URL", mock.URL())
			tc.opts.GlobalConfig = &config.GlobalConfig{}

			result := CallAgent(context.Background(), tc.call, tc.opts)

			if !result.IsError || result.Content != tc.want {
				t.Errorf("result = {IsError: %v, Content: %q}, want {IsError: true, Content: %q}", result.IsError, result.Content, tc.want)
			}
			if got := mock.RequestCount(); got != 0 {
				t.Errorf("LLM requests = %d, want 0", got)
			}
		})
	}
}

// TestRun_OmittedMaxDepthNeverTightens pins that sub-agents without their own
// max_depth keep the depth the top level allows, down to its last level (R3).
func TestRun_OmittedMaxDepthNeverTightens(t *testing.T) {
	subAgents := map[string]string{}
	for i := 1; i <= 5; i++ {
		subAgents[fmt.Sprintf("a%d", i)] = fmt.Sprintf("name = \"a%d\"\n%ssystem_prompt = \"ROLE-A%d\"\nsub_agents = [\"a%d\"]\ntools = [\"read_file\"]\n", i, nestedResultModel, i, i+1)
	}
	setupNestedRun(t,
		"name = \"p\"\n"+nestedResultModel+"system_prompt = \"ROLE-P\"\nsub_agents = [\"a1\"]\n[sub_agents_config]\nmax_depth = 5\n",
		subAgents,
	)
	responses := []testutil.MockLLMResponse{delegateTo("a1")}
	for i := 1; i <= 4; i++ {
		responses = append(responses, delegateTo(fmt.Sprintf("a%d", i+1)))
	}
	responses = append(responses, testutil.AnthropicResponse("a5 done"))
	for i := 4; i >= 1; i-- {
		responses = append(responses, testutil.AnthropicResponse(fmt.Sprintf("a%d done", i)))
	}
	responses = append(responses, testutil.AnthropicResponse("p done"))
	mock := testutil.NewMockLLMServer(t, responses)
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
	if got := mock.RequestCount(); got != 11 {
		t.Fatalf("LLM requests = %d, want 11", got)
	}
	if !strings.Contains(mock.Requests[4].Body, "ROLE-A4") {
		t.Fatalf("request 4 is not a4's: %s", mock.Requests[4].Body)
	}
	if names := requestToolNames(t, mock.Requests[4].Body); !slices.Contains(names, tool.CallAgentToolName) {
		t.Errorf("a4 tools = %v, want call_agent offered (remaining 1)", names)
	}
	if !strings.Contains(mock.Requests[5].Body, "ROLE-A5") {
		t.Fatalf("request 5 is not a5's: %s", mock.Requests[5].Body)
	}
	if names := requestToolNames(t, mock.Requests[5].Body); !slices.Equal(names, []string{"read_file"}) {
		t.Errorf("a5 tools = %v, want only read_file (remaining 0)", names)
	}
}

// TestRun_ExplicitLargerMaxDepthNeverLoosens pins that a sub-agent's own
// max_depth larger than what its parent has left never adds depth (R3).
func TestRun_ExplicitLargerMaxDepthNeverLoosens(t *testing.T) {
	setupNestedRun(t,
		"name = \"p\"\n"+nestedResultModel+"system_prompt = \"ROLE-P\"\nsub_agents = [\"c\"]\n[sub_agents_config]\nmax_depth = 2\n",
		map[string]string{
			"c": "name = \"c\"\n" + nestedResultModel + "system_prompt = \"ROLE-C\"\nsub_agents = [\"g\"]\n[sub_agents_config]\nmax_depth = 5\n",
			"g": "name = \"g\"\n" + nestedResultModel + "system_prompt = \"ROLE-G\"\nsub_agents = [\"x\"]\ntools = [\"read_file\"]\n",
		},
	)
	mock := testutil.NewMockLLMServer(t, []testutil.MockLLMResponse{
		delegateTo("c"),
		delegateTo("g"),
		testutil.AnthropicResponse("g done"),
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
	if got := mock.RequestCount(); got != 5 {
		t.Fatalf("LLM requests = %d, want 5", got)
	}
	if !strings.Contains(mock.Requests[1].Body, "ROLE-C") || !strings.Contains(mock.Requests[2].Body, "ROLE-G") {
		t.Fatalf("requests 1 and 2 are not c's and g's")
	}
	if names := requestToolNames(t, mock.Requests[1].Body); !slices.Contains(names, tool.CallAgentToolName) {
		t.Errorf("c tools = %v, want call_agent offered", names)
	}
	if names := requestToolNames(t, mock.Requests[2].Body); !slices.Equal(names, []string{"read_file"}) {
		t.Errorf("g tools = %v, want only read_file", names)
	}
}

// TestCallAgent_CallAgentWithoutToolsCountsAsDone pins that a call_agent call
// in a reply to a request that offered no tools ends the Nested Run with that
// reply's text.
func TestCallAgent_CallAgentWithoutToolsCountsAsDone(t *testing.T) {
	agentsDir := setupToolTestAgentsDir(t)
	writeToolTestAgent(t, agentsDir, "h", "name = \"h\"\n"+nestedResultModel+"sub_agents = [\"x\"]\n")
	mock := testutil.NewMockLLMServer(t, []testutil.MockLLMResponse{
		testutil.AnthropicToolUseResponse("partial", []testutil.MockToolCall{
			{ID: "ca-x", Name: tool.CallAgentToolName, Input: map[string]string{"agent": "x", "task": "T"}},
		}),
	})
	t.Setenv("ANTHROPIC_API_KEY", "k")
	t.Setenv("AXE_ANTHROPIC_BASE_URL", mock.URL())

	result := CallAgent(context.Background(), nestedCall("h"), Parent{
		AllowedAgents: []string{"h"},
		Depth:         2,
		MaxDepth:      3,
		GlobalConfig:  &config.GlobalConfig{},
	})

	if result.IsError || result.Content != "partial" {
		t.Errorf("result = {IsError: %v, Content: %q}, want {IsError: false, Content: %q}", result.IsError, result.Content, "partial")
	}
	if got := mock.RequestCount(); got != 1 {
		t.Fatalf("LLM requests = %d, want 1", got)
	}
	var body map[string]json.RawMessage
	if err := json.Unmarshal([]byte(mock.Requests[0].Body), &body); err != nil {
		t.Fatalf("decode request body: %v", err)
	}
	if _, ok := body["tools"]; ok {
		t.Errorf("request body has a tools key: %s", mock.Requests[0].Body)
	}
}

// TestRun_OwnMaxDepthTightens pins that a sub-agent's own max_depth lowers the
// depth left below it, while verbose lines keep the absolute depth (R3).
func TestRun_OwnMaxDepthTightens(t *testing.T) {
	setupNestedRun(t,
		"name = \"p\"\n"+nestedResultModel+"system_prompt = \"ROLE-P\"\nsub_agents = [\"c\"]\n[sub_agents_config]\nmax_depth = 3\n",
		map[string]string{
			"c": "name = \"c\"\n" + nestedResultModel + "system_prompt = \"ROLE-C\"\nsub_agents = [\"g\"]\n[sub_agents_config]\nmax_depth = 1\n",
			"g": "name = \"g\"\n" + nestedResultModel + "system_prompt = \"ROLE-G\"\nsub_agents = [\"x\"]\ntools = [\"read_file\"]\n",
		},
	)
	mock := testutil.NewMockLLMServer(t, []testutil.MockLLMResponse{
		delegateTo("c"),
		delegateTo("g"),
		delegateTo("x"),
		testutil.AnthropicResponse("g done"),
		testutil.AnthropicResponse("c done"),
		testutil.AnthropicResponse("p done"),
	})
	t.Setenv("AXE_ANTHROPIC_BASE_URL", mock.URL())
	// Every call is sequential, so a plain buffer is safe.
	var buf bytes.Buffer

	o := Run(context.Background(), Spec{
		AgentName: "p",
		Prompt:    "hello",
		Stdin:     strings.NewReader(""),
		Stderr:    &buf,
		Verbose:   true,
		Construct: realAnthropic,
	})

	if o.Cause != CauseOK {
		t.Fatalf("Cause = %q, want ok (err %v)", o.Cause, o.Err)
	}
	if got := mock.RequestCount(); got != 6 {
		t.Fatalf("LLM requests = %d, want 6 (no great-grandchild request)", got)
	}
	if !strings.Contains(mock.Requests[2].Body, "ROLE-G") || !strings.Contains(mock.Requests[3].Body, "ROLE-G") {
		t.Fatalf("requests 2 and 3 are not g's")
	}
	if names := requestToolNames(t, mock.Requests[2].Body); !slices.Equal(names, []string{"read_file"}) {
		t.Errorf("g tools = %v, want only read_file", names)
	}
	got := anthropicToolResults(t, mock.Requests[3].Body)["ca-x"]
	want := provider.ToolResult{CallID: "ca-x", Content: `Error: sub-agent "x" failed (cause: ceiling) - maximum sub-agent depth (2) reached. Retrying will not succeed; proceed without this result.`, IsError: true}
	if got != want {
		t.Errorf("g's call_agent result = %+v, want %+v", got, want)
	}
	if line := `[sub-agent] Calling "g" (depth 2)`; !strings.Contains(buf.String(), line) {
		t.Errorf("stderr = %q, want it to contain %q", buf.String(), line)
	}
}
