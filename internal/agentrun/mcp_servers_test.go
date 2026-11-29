package agentrun

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/jrswab/axe/internal/agent"
	"github.com/jrswab/axe/internal/provider"
	"github.com/jrswab/axe/internal/testutil"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type mcpServersRecorder struct {
	mu    sync.Mutex
	auth  []string
	count atomic.Int64
}

func newMCPServersTestServer(t *testing.T, toolName string) (*httptest.Server, *mcpServersRecorder) {
	t.Helper()

	recorder := new(mcpServersRecorder)
	s := mcp.NewServer(&mcp.Implementation{Name: "mcp-servers-test", Version: "1.0.0"}, nil)
	s.AddTool(&mcp.Tool{
		Name:        toolName,
		Description: "Returns a greeting",
		InputSchema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"name": map[string]any{"type": "string"},
			},
		},
	}, func(_ context.Context, _ *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		recorder.count.Add(1)
		return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: "hello"}}}, nil
	})

	h := mcp.NewStreamableHTTPHandler(func(_ *http.Request) *mcp.Server { return s }, nil)
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		recorder.mu.Lock()
		recorder.auth = append(recorder.auth, r.Header.Get("Authorization"))
		recorder.mu.Unlock()
		recorder.count.Add(1)
		h.ServeHTTP(w, r)
	}))
	t.Cleanup(ts.Close)
	return ts, recorder
}

func TestMCPServers_OptionsOnlyToolsInRequest(t *testing.T) {
	server, _ := newMCPServersTestServer(t, "mcp_echo")
	mock := testutil.NewMockLLMServer(t, []testutil.MockLLMResponse{
		testutil.AnthropicToolUseResponse("Call MCP tool", []testutil.MockToolCall{
			{ID: "tool_1", Name: "mcp_echo", Input: map[string]string{"name": "axe"}},
		}),
		testutil.AnthropicResponse("Done"),
	})
	setupTestEnv(t, "[providers.anthropic]\napi_key = \"fake-key\"\n", "test-agent", `name = "test-agent"
model = "anthropic/claude-sonnet-4-20250514"
tools = []
`)
	t.Setenv("AXE_ANTHROPIC_BASE_URL", mock.URL())
	stdout, stderr := newMockStdoutStderr()
	o := Run(context.Background(), Spec{
		AgentName:    "test-agent",
		Workdir:      t.TempDir(),
		Stdin:        strings.NewReader(""),
		StreamWriter: stdout,
		Stderr:       stderr,
		MCPServers: []agent.MCPServerConfig{
			{Name: "code-mcp", URL: server.URL, Transport: "streamable-http"},
		},
		Construct: realAnthropic,
	})
	if o.Cause != CauseOK {
		t.Fatalf("Run() error = %v", o.Err)
	}
	if mock.RequestCount() == 0 {
		t.Fatal("Run() sent no LLM request")
	}
	if !strings.Contains(mock.Requests[0].Body, "mcp_echo") {
		t.Error("first request lacks option server tool mcp_echo")
	}
}

func TestMCPServers_MergedDistinctNames(t *testing.T) {
	local, _ := newMCPServersTestServer(t, "mcp_echo")
	code, _ := newMCPServersTestServer(t, "mcp_other")
	mock := testutil.NewMockLLMServer(t, []testutil.MockLLMResponse{
		testutil.AnthropicToolUseResponse("Call MCP tool", []testutil.MockToolCall{
			{ID: "tool_1", Name: "mcp_echo", Input: map[string]string{"name": "axe"}},
		}),
		testutil.AnthropicResponse("Done"),
	})
	setupTestEnv(t, "[providers.anthropic]\napi_key = \"fake-key\"\n", "test-agent", fmt.Sprintf(`name = "test-agent"
model = "anthropic/claude-sonnet-4-20250514"
tools = []

[[mcp_servers]]
name = "local-mcp"
url = %q
transport = "streamable-http"
`, local.URL))
	t.Setenv("AXE_ANTHROPIC_BASE_URL", mock.URL())
	stdout, stderr := newMockStdoutStderr()
	spec := Spec{
		AgentName:    "test-agent",
		Workdir:      t.TempDir(),
		Stdin:        strings.NewReader(""),
		StreamWriter: stdout,
		Stderr:       stderr,
		MCPServers: []agent.MCPServerConfig{
			{Name: "code-mcp", URL: code.URL, Transport: "streamable-http"},
		},
		Construct: realAnthropic,
	}
	if o := Run(context.Background(), spec); o.Cause != CauseOK {
		t.Fatalf("Run() error = %v", o.Err)
	}
	if mock.RequestCount() == 0 {
		t.Fatal("Run() sent no LLM request")
	}
	for _, name := range []string{"mcp_echo", "mcp_other"} {
		if !strings.Contains(mock.Requests[0].Body, name) {
			t.Errorf("first request lacks merged server tool %s", name)
		}
	}
}

func TestMCPServers_InvalidServerNoConnect(t *testing.T) {
	for _, tt := range []struct {
		name      string
		server    agent.MCPServerConfig
		useServer bool
	}{
		{name: "transport_ws", server: agent.MCPServerConfig{Name: "code-mcp", Transport: "ws"}, useServer: true},
		{name: "scheme_ftp", server: agent.MCPServerConfig{Name: "code-mcp", URL: "ftp://host/mcp", Transport: "streamable-http"}},
		{name: "empty_url", server: agent.MCPServerConfig{Name: "code-mcp", Transport: "streamable-http"}},
		{name: "empty_name", server: agent.MCPServerConfig{Transport: "streamable-http"}, useServer: true},
		{name: "no_host", server: agent.MCPServerConfig{Name: "code-mcp", URL: "http:///mcp", Transport: "streamable-http"}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			local, localRecorder := newMCPServersTestServer(t, "mcp_echo")
			code, codeRecorder := newMCPServersTestServer(t, "mcp_other")
			server := tt.server
			if tt.useServer {
				server.URL = code.URL
			}
			prov := newScriptedProvider(&provider.Response{Content: "Done", Model: "claude-sonnet-4-20250514", StopReason: "end_turn", InputTokens: 10, OutputTokens: 5})
			setupTestEnv(t, "[providers.anthropic]\napi_key = \"fake-key\"\n", "test-agent", fmt.Sprintf(`name = "test-agent"
model = "anthropic/claude-sonnet-4-20250514"
tools = []

[[mcp_servers]]
name = "local-mcp"
url = %q
transport = "streamable-http"
`, local.URL))
			for _, mode := range []struct {
				name   string
				dryRun bool
			}{
				{name: "live"},
				{name: "dry", dryRun: true},
			} {
				t.Run(mode.name, func(t *testing.T) {
					stdout, stderr := newMockStdoutStderr()
					spec := Spec{
						AgentName:    "test-agent",
						Workdir:      t.TempDir(),
						Stdin:        strings.NewReader(""),
						StreamWriter: stdout,
						Stderr:       stderr,
						MCPServers:   []agent.MCPServerConfig{server},
						Construct:    constructing(prov),
					}
					// The runner error type is adapter-owned; the cause is an addition.
					var cause Cause
					if mode.dryRun {
						if _, err := Plan(spec); err != nil {
							cause = err.(*Failure).Cause
						}
					} else {
						cause = Run(context.Background(), spec).Cause
					}
					if cause != CauseConfig {
						t.Errorf("cause = %q, want config for invalid option server", cause)
					}
					if !mode.dryRun {
						if got := localRecorder.count.Load(); got != 0 {
							t.Errorf("TOML server requests = %d, want 0 before validation", got)
						}
						if got := codeRecorder.count.Load(); got != 0 {
							t.Errorf("option server requests = %d, want 0 before validation", got)
						}
					}
				})
			}
		})
	}
}

func TestMCPServers_HeaderExpandedOnWire(t *testing.T) {
	t.Setenv("MCP_TEST_TOKEN", "tok-123")
	server, recorder := newMCPServersTestServer(t, "mcp_echo")
	mock := testutil.NewMockLLMServer(t, []testutil.MockLLMResponse{
		testutil.AnthropicToolUseResponse("Call MCP tool", []testutil.MockToolCall{
			{ID: "tool_1", Name: "mcp_echo", Input: map[string]string{"name": "axe"}},
		}),
		testutil.AnthropicResponse("Done"),
	})
	setupTestEnv(t, "[providers.anthropic]\napi_key = \"fake-key\"\n", "test-agent", `name = "test-agent"
model = "anthropic/claude-sonnet-4-20250514"
tools = []
`)
	t.Setenv("AXE_ANTHROPIC_BASE_URL", mock.URL())
	stdout, stderr := newMockStdoutStderr()
	o := Run(context.Background(), Spec{
		AgentName:    "test-agent",
		Workdir:      t.TempDir(),
		Stdin:        strings.NewReader(""),
		StreamWriter: stdout,
		Stderr:       stderr,
		MCPServers: []agent.MCPServerConfig{{
			Name: "code-mcp", URL: server.URL, Transport: "streamable-http",
			Headers: map[string]string{"Authorization": "Bearer ${MCP_TEST_TOKEN}"},
		}},
		Construct: realAnthropic,
	})
	if o.Cause != CauseOK {
		t.Fatalf("Run() error = %v", o.Err)
	}
	recorder.mu.Lock()
	defer recorder.mu.Unlock()
	if len(recorder.auth) == 0 {
		t.Error("option MCP server recorded no requests")
	}
	for _, auth := range recorder.auth {
		if auth != "Bearer tok-123" {
			t.Errorf("Authorization = %q, want Bearer tok-123", auth)
		}
	}
	if mock.RequestCount() == 0 {
		t.Fatal("Run() sent no LLM request")
	}
	if !strings.Contains(mock.Requests[0].Body, "mcp_echo") {
		t.Error("first request lacks option server tool mcp_echo")
	}
}

func TestMCPServers_EmptySliceUnchanged(t *testing.T) {
	for _, tt := range []struct {
		name    string
		servers []agent.MCPServerConfig
	}{
		{name: "nil"},
		{name: "empty", servers: []agent.MCPServerConfig{}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			workdir := t.TempDir()
			live := func(servers []agent.MCPServerConfig, set bool) (string, Cause) {
				server, _ := newMCPServersTestServer(t, "mcp_echo")
				mock := testutil.NewMockLLMServer(t, []testutil.MockLLMResponse{
					testutil.AnthropicToolUseResponse("Call MCP tool", []testutil.MockToolCall{
						{ID: "tool_1", Name: "mcp_echo", Input: map[string]string{"name": "axe"}},
					}),
					testutil.AnthropicResponse("Done"),
				})
				setupTestEnv(t, "[providers.anthropic]\napi_key = \"fake-key\"\n", "test-agent", fmt.Sprintf(`name = "test-agent"
model = "anthropic/claude-sonnet-4-20250514"
tools = []

[[mcp_servers]]
name = "local-mcp"
url = %q
transport = "streamable-http"
`, server.URL))
				t.Setenv("AXE_ANTHROPIC_BASE_URL", mock.URL())
				stdout, stderr := newMockStdoutStderr()
				spec := Spec{
					AgentName:    "test-agent",
					Workdir:      workdir,
					Stdin:        strings.NewReader(""),
					StreamWriter: stdout,
					Stderr:       stderr,
					Construct:    realAnthropic,
				}
				if set {
					spec.MCPServers = servers
				}
				o := Run(context.Background(), spec)
				if o.Cause != CauseOK {
					t.Fatalf("live Run() error = %v", o.Err)
				}
				if mock.RequestCount() != 2 {
					t.Fatalf("live LLM request count = %d, want 2", mock.RequestCount())
				}
				tr := hookTestToolResult(t, mock)
				if tr.IsError || tr.Content != "hello" {
					t.Fatalf("TOML MCP tool result = %+v, want hello without error", tr)
				}
				return mock.Requests[0].Body, o.Cause
			}

			wantBody, wantErr := live(nil, false)
			gotBody, gotErr := live(tt.servers, true)
			if gotBody != wantBody {
				t.Errorf("first request = %q, want unset request %q", gotBody, wantBody)
			}
			if gotErr != wantErr {
				t.Errorf("live Run() error = %v, want unset error %v", gotErr, wantErr)
			}
		})
	}
}

func TestMCPServers_VerboseNoHeaders(t *testing.T) {
	server, _ := newMCPServersTestServer(t, "mcp_echo")
	mock := testutil.NewMockLLMServer(t, []testutil.MockLLMResponse{
		testutil.AnthropicToolUseResponse("Call MCP tool", []testutil.MockToolCall{
			{ID: "tool_1", Name: "mcp_echo", Input: map[string]string{"name": "axe"}},
		}),
		testutil.AnthropicResponse("Done"),
	})
	setupTestEnv(t, "[providers.anthropic]\napi_key = \"fake-key\"\n", "test-agent", `name = "test-agent"
model = "anthropic/claude-sonnet-4-20250514"
tools = []
`)
	t.Setenv("AXE_ANTHROPIC_BASE_URL", mock.URL())
	stdout, stderr := newMockStdoutStderr()
	o := Run(context.Background(), Spec{
		AgentName:    "test-agent",
		Workdir:      t.TempDir(),
		Stdin:        strings.NewReader(""),
		StreamWriter: stdout,
		Stderr:       stderr,
		Verbose:      true,
		MCPServers: []agent.MCPServerConfig{{
			Name: "code-mcp", URL: server.URL, Transport: "streamable-http",
			Headers: map[string]string{"Authorization": "Bearer secret-literal-value"},
		}},
		Construct: realAnthropic,
	})
	if o.Cause != CauseOK {
		t.Fatalf("Run() error = %v", o.Err)
	}
	if !strings.Contains(stderr.String(), server.URL) {
		t.Error("verbose stderr lacks option MCP server URL")
	}
	if strings.Contains(stderr.String(), "secret-literal-value") {
		t.Error("verbose stderr contains a literal header secret")
	}
	if mock.RequestCount() == 0 {
		t.Fatal("Run() sent no LLM request")
	}
	if !strings.Contains(mock.Requests[0].Body, "mcp_echo") {
		t.Error("first request lacks option server tool mcp_echo")
	}
}
