package agentrun

import (
	"context"
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/jrswab/axe/internal/agent"
	"github.com/jrswab/axe/internal/testutil"
)

func TestTools_EmptyListNoToolsKey(t *testing.T) {
	mock := testutil.NewMockLLMServer(t, []testutil.MockLLMResponse{
		testutil.AnthropicResponse("Done"),
	})
	setupTestEnv(t, "[providers.anthropic]\napi_key = \"fake-key\"\n", "test-agent", `name = "test-agent"
model = "anthropic/claude-sonnet-4-20250514"
tools = ["read_file"]
`)
	t.Setenv("AXE_ANTHROPIC_BASE_URL", mock.URL())
	stdout, stderr := newMockStdoutStderr()
	o := Run(context.Background(), Spec{
		AgentName:    "test-agent",
		Workdir:      t.TempDir(),
		Stdin:        strings.NewReader(""),
		StreamWriter: stdout,
		Stderr:       stderr,
		Tools:        []string{},
		Construct:    realAnthropic,
	})
	if o.Cause != CauseOK {
		t.Fatalf("Run() error = %v", o.Err)
	}
	if mock.RequestCount() != 1 {
		t.Fatalf("LLM request count = %d, want 1", mock.RequestCount())
	}
	var body map[string]json.RawMessage
	if err := json.Unmarshal([]byte(mock.Requests[0].Body), &body); err != nil {
		t.Fatalf("decode first request: %v", err)
	}
	if _, ok := body["tools"]; ok {
		t.Error("first request has tools key, want no tools key for empty Options.Tools")
	}
}

func TestTools_OptionReplacesTOMLList(t *testing.T) {
	mock := testutil.NewMockLLMServer(t, []testutil.MockLLMResponse{
		testutil.AnthropicResponse("Done"),
	})
	setupTestEnv(t, "[providers.anthropic]\napi_key = \"fake-key\"\n", "test-agent", `name = "test-agent"
model = "anthropic/claude-sonnet-4-20250514"
tools = ["list_directory", "read_file"]
`)
	t.Setenv("AXE_ANTHROPIC_BASE_URL", mock.URL())
	stdout, stderr := newMockStdoutStderr()
	spec := Spec{
		AgentName:    "test-agent",
		Workdir:      t.TempDir(),
		Stdin:        strings.NewReader(""),
		StreamWriter: stdout,
		Stderr:       stderr,
		Tools:        []string{"write_file"},
		Construct:    realAnthropic,
	}
	if o := Run(context.Background(), spec); o.Cause != CauseOK {
		t.Fatalf("Run() error = %v", o.Err)
	}
	if mock.RequestCount() != 1 {
		t.Fatalf("LLM request count = %d, want 1", mock.RequestCount())
	}
	body := mock.Requests[0].Body
	if !strings.Contains(body, `"write_file"`) {
		t.Error("first request lacks option tool write_file")
	}
	for _, name := range []string{`"read_file"`, `"list_directory"`} {
		if strings.Contains(body, name) {
			t.Errorf("first request contains replaced TOML tool %s", name)
		}
	}
	if !reflect.DeepEqual(spec.Tools, []string{"write_file"}) {
		t.Errorf("Run() mutated caller's Tools = %v, want [write_file]", spec.Tools)
	}
}

func TestTools_NilUsesTOMLList(t *testing.T) {
	mock := testutil.NewMockLLMServer(t, []testutil.MockLLMResponse{
		testutil.AnthropicResponse("Done"),
	})
	setupTestEnv(t, "[providers.anthropic]\napi_key = \"fake-key\"\n", "test-agent", `name = "test-agent"
model = "anthropic/claude-sonnet-4-20250514"
tools = ["read_file"]
`)
	t.Setenv("AXE_ANTHROPIC_BASE_URL", mock.URL())
	stdout, stderr := newMockStdoutStderr()
	o := Run(context.Background(), Spec{
		AgentName:    "test-agent",
		Workdir:      t.TempDir(),
		Stdin:        strings.NewReader(""),
		StreamWriter: stdout,
		Stderr:       stderr,
		Tools:        nil,
		Construct:    realAnthropic,
	})
	if o.Cause != CauseOK {
		t.Fatalf("Run() error = %v", o.Err)
	}
	if mock.RequestCount() != 1 {
		t.Fatalf("LLM request count = %d, want 1", mock.RequestCount())
	}
	if !strings.Contains(mock.Requests[0].Body, `"read_file"`) {
		t.Error("first request lacks TOML tool read_file with nil Options.Tools")
	}
}

func TestTools_MCPShadowingFollowsEffectiveList(t *testing.T) {
	for _, tt := range []struct {
		name    string
		tools   []string
		wantMCP bool
	}{
		// [guard] Keeping the built-in continues to shadow the MCP tool.
		{name: "a_builtin_kept", tools: []string{"read_file"}},
		{name: "b_builtin_removed", tools: []string{"list_directory"}, wantMCP: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			server, _ := newMCPServersTestServer(t, "read_file")
			responses := []testutil.MockLLMResponse{testutil.AnthropicResponse("Done")}
			if tt.wantMCP {
				responses = []testutil.MockLLMResponse{
					testutil.AnthropicToolUseResponse("Call MCP tool", []testutil.MockToolCall{
						{ID: "tool_1", Name: "read_file", Input: map[string]string{"name": "axe"}},
					}),
					testutil.AnthropicResponse("Done"),
				}
			}
			mock := testutil.NewMockLLMServer(t, responses)
			setupTestEnv(t, "[providers.anthropic]\napi_key = \"fake-key\"\n", "test-agent", `name = "test-agent"
model = "anthropic/claude-sonnet-4-20250514"
tools = ["read_file"]
`)
			t.Setenv("AXE_ANTHROPIC_BASE_URL", mock.URL())
			stdout, stderr := newMockStdoutStderr()
			o := Run(context.Background(), Spec{
				AgentName:    "test-agent",
				Workdir:      t.TempDir(),
				Stdin:        strings.NewReader(""),
				StreamWriter: stdout,
				Stderr:       stderr,
				Tools:        tt.tools,
				MCPServers: []agent.MCPServerConfig{
					{Name: "code-mcp", URL: server.URL, Transport: "streamable-http"},
				},
				Construct: realAnthropic,
			})
			if o.Cause != CauseOK {
				t.Fatalf("Run() error = %v", o.Err)
			}
			if mock.RequestCount() != len(responses) {
				t.Fatalf("LLM request count = %d, want %d", mock.RequestCount(), len(responses))
			}
			body := mock.Requests[0].Body
			if got := strings.Count(body, `"name":"read_file"`); got != 1 {
				t.Errorf("first request read_file definition count = %d, want 1", got)
			}
			if tt.wantMCP {
				if !strings.Contains(body, "Returns a greeting") {
					t.Error("first request lacks MCP read_file description Returns a greeting")
				}
				if !strings.Contains(mock.Requests[1].Body, "hello") {
					t.Error("second request lacks MCP read_file result hello")
				}
			} else if strings.Contains(body, "Returns a greeting") {
				t.Error("first request contains shadowed MCP read_file description Returns a greeting")
			}
		})
	}
}
