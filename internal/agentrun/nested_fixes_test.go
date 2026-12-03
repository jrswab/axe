package agentrun

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jrswab/axe/internal/config"
	"github.com/jrswab/axe/internal/provider"
	"github.com/jrswab/axe/internal/testutil"
)

// responseFormatOf returns the compacted response_format value of one request
// body and whether the key is present.
func responseFormatOf(t *testing.T, body string) (string, bool) {
	t.Helper()
	var fields map[string]json.RawMessage
	if err := json.Unmarshal([]byte(body), &fields); err != nil {
		t.Fatalf("decode request body: %v", err)
	}
	raw, ok := fields["response_format"]
	if !ok {
		return "", false
	}
	var buf bytes.Buffer
	if err := json.Compact(&buf, raw); err != nil {
		t.Fatalf("compact response_format: %v", err)
	}
	return buf.String(), true
}

// TestCallAgent_ResponseFormat pins that a Nested Run sends its own
// params.response_format exactly as the same TOML sends it at top level (R3).
func TestCallAgent_ResponseFormat(t *testing.T) {
	readFileCall := []testutil.MockToolCall{{ID: "rf-1", Name: "read_file", Input: map[string]string{"path": "missing.txt"}}}
	tests := []struct {
		name    string
		toml    string
		replies func() []testutil.MockLLMResponse
		wantSet bool
	}{
		{
			name:    "json_object",
			toml:    "[params]\nresponse_format = \"json_object\"\n",
			replies: func() []testutil.MockLLMResponse { return []testutil.MockLLMResponse{testutil.OpenAIResponse("{}")} },
			wantSet: true,
		},
		{
			name: "json_schema table",
			toml: "[params.response_format]\ntype = \"json_schema\"\n[params.response_format.schema]\ntype = \"object\"\n",
			replies: func() []testutil.MockLLMResponse {
				return []testutil.MockLLMResponse{testutil.OpenAIResponse("{}")}
			},
			wantSet: true,
		},
		{
			name:    "omitted",
			replies: func() []testutil.MockLLMResponse { return []testutil.MockLLMResponse{testutil.OpenAIResponse("done")} },
		},
		{
			name: "json_object with tools",
			toml: "tools = [\"read_file\"]\n[params]\nresponse_format = \"json_object\"\n",
			replies: func() []testutil.MockLLMResponse {
				return []testutil.MockLLMResponse{
					testutil.OpenAIToolCallResponse("", readFileCall),
					testutil.OpenAIResponse("{}"),
				}
			},
			wantSet: true,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			agentsDir := setupToolTestAgentsDir(t)
			writeToolTestAgent(t, agentsDir, "h", "name = \"h\"\nmodel = \"openai/gpt-4o\"\nworkdir = \""+t.TempDir()+"\"\n"+tc.toml)
			t.Setenv("OPENAI_API_KEY", "test-key")

			topMock := testutil.NewMockLLMServer(t, tc.replies())
			t.Setenv("AXE_OPENAI_BASE_URL", topMock.URL())
			o := Run(context.Background(), Spec{
				AgentName: "h",
				Prompt:    "hello",
				Stdin:     strings.NewReader(""),
				Stderr:    io.Discard,
			})
			if o.Cause != CauseOK {
				t.Fatalf("top-level Cause = %q, want ok (err %v)", o.Cause, o.Err)
			}
			want, wantOK := responseFormatOf(t, topMock.Requests[0].Body)
			if wantOK != tc.wantSet {
				t.Fatalf("top-level response_format present = %v, want %v", wantOK, tc.wantSet)
			}

			nestedMock := testutil.NewMockLLMServer(t, tc.replies())
			t.Setenv("AXE_OPENAI_BASE_URL", nestedMock.URL())
			result := CallAgent(context.Background(), nestedCall("h"), Parent{
				AllowedAgents: []string{"h"},
				MaxDepth:      3,
				GlobalConfig:  &config.GlobalConfig{},
			})
			if result.IsError {
				t.Fatalf("CallAgent() error = %s", result.Content)
			}
			if got, want := nestedMock.RequestCount(), len(tc.replies()); got != want {
				t.Fatalf("nested requests = %d, want %d", got, want)
			}
			for i, r := range nestedMock.Requests {
				got, gotOK := responseFormatOf(t, r.Body)
				if gotOK != wantOK || got != want {
					t.Errorf("nested request %d response_format = (%q, present %v), want (%q, present %v)", i, got, gotOK, want, wantOK)
				}
			}
		})
	}
}

// constructTestConfig carries keys for both providers the D4 tests use.
const constructTestConfig = "[providers.anthropic]\napi_key = \"fake-key\"\n[providers.openai]\napi_key = \"fake-key\"\n"

// closedServerURL returns the URL of an httptest server that is already
// closed, so any real request to it fails.
func closedServerURL(t *testing.T) string {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	srv.Close()
	return srv.URL
}

// TestRun_ConstructReachesNestedRuns pins that Spec.Construct builds the
// providers of Nested Runs too (D4).
func TestRun_ConstructReachesNestedRuns(t *testing.T) {
	setupConstructRun(t, "name = \"c\"\nmodel = \"openai/gpt-4o\"\nsystem_prompt = \"CHILD\"\n")
	t.Setenv("AXE_OPENAI_BASE_URL", closedServerURL(t))

	parentFake := newScriptedProvider(
		&provider.Response{ToolCalls: []provider.ToolCall{nestedCall("c")}, StopReason: "tool_use"},
		&provider.Response{Content: "parent done", StopReason: "end_turn"},
	)
	childFake := newScriptedProvider(&provider.Response{Content: "child text", StopReason: "end_turn"})

	o := Run(context.Background(), Spec{
		AgentName: "p",
		Prompt:    "hello",
		Stdin:     strings.NewReader(""),
		Stderr:    io.Discard,
		Construct: constructByName(map[string]provider.Provider{"anthropic": parentFake, "openai": childFake}),
	})

	if o.Cause != CauseOK {
		t.Fatalf("Cause = %q, want ok (err %v)", o.Cause, o.Err)
	}
	if got := childFake.RequestCount(); got != 1 {
		t.Errorf("child requests = %d, want 1", got)
	}
	reqs := parentFake.Requests()
	if len(reqs) != 2 {
		t.Fatalf("parent requests = %d, want 2", len(reqs))
	}
	last := reqs[1].Messages[len(reqs[1].Messages)-1]
	if last.Role != "tool" || len(last.ToolResults) != 1 {
		t.Fatalf("parent second request last message = %+v, want one tool result", last)
	}
	if r := last.ToolResults[0]; r.IsError || r.Content != "child text" {
		t.Errorf("tool result = {IsError: %v, Content: %q}, want {IsError: false, Content: %q}", r.IsError, r.Content, "child text")
	}
}

// setupConstructRun writes parent "p" (Anthropic, sub-agent "c") and the
// given child TOML under a config that has keys for both providers.
func setupConstructRun(t *testing.T, childTOML string) {
	t.Helper()
	tmpDir := setupTestEnv(t, constructTestConfig, "p", "name = \"p\"\n"+nestedResultModel+"system_prompt = \"PARENT\"\nsub_agents = [\"c\"]\n")
	writeToolTestAgent(t, filepath.Join(tmpDir, "axe", "agents"), "c", childTOML)
}

// TestCallAgent_ParallelToolCalls pins that a Nested Run dispatches the tool
// calls of one turn through the single dispatch and follows its own
// [sub_agents_config] parallel setting (R3).
func TestCallAgent_ParallelToolCalls(t *testing.T) {
	tests := []struct {
		name       string
		parentTOML string // "" runs the child through CallAgent
		childTOML  string
		polls      int  // 0.1 s polls each call waits for the other's file
		wantA      bool // call A's result contains saw-b
		wantB      bool // call B's result contains saw-a
	}{
		{name: "parallel omitted", polls: 100, wantA: true, wantB: true},
		{name: "child parallel = false", childTOML: "[sub_agents_config]\nparallel = false\n", polls: 10, wantA: false, wantB: true},
		{name: "through Run, parent parallel = false", parentTOML: "[sub_agents_config]\nparallel = false\n", polls: 100, wantA: true, wantB: true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			childTOML := "name = \"c\"\n" + nestedResultModel + "system_prompt = \"CHILD\"\ntools = [\"run_command\"]\nworkdir = \"" + t.TempDir() + "\"\n" + tc.childTOML
			agentsDir := setupNestedRun(t,
				"name = \"p\"\n"+nestedResultModel+"system_prompt = \"PARENT\"\nsub_agents = [\"c\"]\n"+tc.parentTOML,
				map[string]string{"c": childTOML},
			)
			childReplies := []testutil.MockLLMResponse{
				testutil.AnthropicToolUseResponse("two commands", []testutil.MockToolCall{
					{ID: "call_a", Name: "run_command", Input: map[string]string{"command": overlapCommand("a", "b", tc.polls)}},
					{ID: "call_b", Name: "run_command", Input: map[string]string{"command": overlapCommand("b", "a", tc.polls)}},
				}),
				testutil.AnthropicResponse("child done"),
			}
			var replies []testutil.MockLLMResponse
			if tc.parentTOML != "" {
				replies = append(replies, delegateTo("c"))
				replies = append(replies, childReplies...)
				replies = append(replies, testutil.AnthropicResponse("parent done"))
			} else {
				replies = childReplies
			}
			mock := testutil.NewMockLLMServer(t, replies)
			t.Setenv("AXE_ANTHROPIC_BASE_URL", mock.URL())

			if tc.parentTOML != "" {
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
			} else {
				t.Setenv("ANTHROPIC_API_KEY", "fake-key")
				result := CallAgent(context.Background(), nestedCall("c"), Parent{
					AllowedAgents: []string{"c"},
					MaxDepth:      3,
					AgentsDir:     agentsDir,
					GlobalConfig:  &config.GlobalConfig{},
				})
				if result.IsError {
					t.Fatalf("CallAgent() error = %s", result.Content)
				}
			}

			var childBodies []string
			for _, r := range mock.Requests {
				if strings.Contains(r.Body, "CHILD") {
					childBodies = append(childBodies, r.Body)
				}
			}
			if len(childBodies) != 2 {
				t.Fatalf("child requests = %d, want 2", len(childBodies))
			}
			results := anthropicToolResults(t, childBodies[1])
			if got := strings.Contains(results["call_a"].Content, "saw-b"); got != tc.wantA {
				t.Errorf("call A saw b = %t, want %t (result %q)", got, tc.wantA, results["call_a"].Content)
			}
			if got := strings.Contains(results["call_b"].Content, "saw-a"); got != tc.wantB {
				t.Errorf("call B saw a = %t, want %t (result %q)", got, tc.wantB, results["call_b"].Content)
			}
		})
	}
}
