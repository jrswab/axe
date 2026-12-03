package agentrun

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jrswab/axe/internal/budget"
	"github.com/jrswab/axe/internal/config"
	"github.com/jrswab/axe/internal/memory"
	"github.com/jrswab/axe/internal/provider"
	"github.com/jrswab/axe/internal/testutil"
	"github.com/jrswab/axe/internal/tool"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// nestedResultModel is the model line every characterization sub-agent uses.
const nestedResultModel = "model = \"anthropic/claude-sonnet-4-20250514\"\n"

// nestedResultSuffix ends every runtime wrapped sub-agent failure.
const nestedResultSuffix = ". You may retry or proceed without this result."

// nestedResultConfigSuffix ends every config wrapped sub-agent failure.
const nestedResultConfigSuffix = ". Retrying will not succeed; proceed without this result."

// nestedCall builds a call_agent tool call for agentName with task "T".
func nestedCall(agentName string) provider.ToolCall {
	return provider.ToolCall{
		ID:        "nested-1",
		Name:      tool.CallAgentToolName,
		Arguments: map[string]string{"agent": agentName, "task": "T"},
	}
}

// newListErrorMCPServer serves a real MCP session whose tools/list answer is
// replaced by a JSON-RPC error.
func newListErrorMCPServer(t *testing.T) *httptest.Server {
	t.Helper()
	s := mcp.NewServer(&mcp.Implementation{Name: "list-error", Version: "1.0.0"}, nil)
	h := mcp.NewStreamableHTTPHandler(func(_ *http.Request) *mcp.Server { return s }, nil)
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			body, err := io.ReadAll(r.Body)
			if err != nil {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}
			var msg struct {
				ID     json.RawMessage `json:"id"`
				Method string          `json:"method"`
			}
			if json.Unmarshal(body, &msg) == nil && msg.Method == "tools/list" {
				w.Header().Set("Content-Type", "application/json")
				_, _ = fmt.Fprintf(w, `{"jsonrpc":"2.0","id":%s,"error":{"code":-32603,"message":"list exploded"}}`, msg.ID)
				return
			}
			r.Body = io.NopCloser(bytes.NewReader(body))
		}
		h.ServeHTTP(w, r)
	}))
	t.Cleanup(ts.Close)
	return ts
}

// TestCallAgent_CheckOrder breaks a sub-agent in two places and pins that the
// earlier setup check reports first (probes 4, 9-11).
func TestCallAgent_CheckOrder(t *testing.T) {
	longName := strings.Repeat("a", 4096)
	tests := []struct {
		name       string
		agentName  string
		toml       string
		homeEmpty  bool
		keyEmpty   bool
		want       string
		wantPrefix string
		wantSuffix string
		wantLen    int
	}{
		{
			name:      "model before workdir",
			agentName: "h",
			toml:      "name = \"h\"\nmodel = \"/\"\nworkdir = \"~/x\"\n",
			homeEmpty: true,
			want:      `Error: sub-agent "h" failed (cause: config) - invalid model for agent "h": invalid model format "/": empty provider` + nestedResultConfigSuffix,
		},
		{
			name:      "workdir before files",
			agentName: "h",
			toml:      "name = \"h\"\n" + nestedResultModel + "workdir = \"~/x\"\nfiles = [\"[\"]\n",
			homeEmpty: true,
			want:      `Error: sub-agent "h" failed (cause: config) - failed to resolve workdir for agent "h": failed to expand ~: $HOME is not defined` + nestedResultConfigSuffix,
		},
		{
			name:      "files before skill",
			agentName: "h",
			toml:      "name = \"h\"\n" + nestedResultModel + "workdir = %WORKDIR%\nfiles = [\"[\"]\nskill = \"missing/SKILL.md\"\n",
			want:      `Error: sub-agent "h" failed (cause: config) - failed to resolve files for agent "h": invalid glob pattern "[": syntax error in pattern` + nestedResultConfigSuffix,
		},
		{
			name:       "skill before provider open",
			agentName:  "h",
			toml:       "name = \"h\"\n" + nestedResultModel + "skill = \"missing/SKILL.md\"\n",
			keyEmpty:   true,
			wantPrefix: `Error: sub-agent "h" failed (cause: config) - failed to load skill for agent "h": skill not found: tried `,
			wantSuffix: nestedResultConfigSuffix,
		},
		{
			name:      "long name not allowed",
			agentName: longName,
			want:      `Error: sub-agent "` + longName + `" failed (cause: config) - agent "` + longName + `" is not in this agent's sub_agents list. Retrying will not succeed; proceed without this result.`,
			wantLen:   8341,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			agentsDir := setupToolTestAgentsDir(t)
			if tc.toml != "" {
				toml := strings.ReplaceAll(tc.toml, "%WORKDIR%", fmt.Sprintf("%q", t.TempDir()))
				writeToolTestAgent(t, agentsDir, tc.agentName, toml)
			}
			if tc.homeEmpty {
				t.Setenv("HOME", "")
			}
			if tc.keyEmpty {
				t.Setenv("ANTHROPIC_API_KEY", "")
			}

			result := CallAgent(context.Background(), nestedCall(tc.agentName), Parent{
				AllowedAgents: []string{"h"},
				MaxDepth:      3,
				GlobalConfig:  &config.GlobalConfig{},
			})

			if !result.IsError {
				t.Fatalf("IsError = false, want true (content %q)", result.Content)
			}
			if tc.want != "" && result.Content != tc.want {
				t.Errorf("Content = %q\nwant %q", result.Content, tc.want)
			}
			if tc.wantPrefix != "" && !strings.HasPrefix(result.Content, tc.wantPrefix) {
				t.Errorf("Content = %q, want prefix %q", result.Content, tc.wantPrefix)
			}
			if tc.wantSuffix != "" && !strings.HasSuffix(result.Content, tc.wantSuffix) {
				t.Errorf("Content = %q, want suffix %q", result.Content, tc.wantSuffix)
			}
			if tc.wantLen != 0 && len(result.Content) != tc.wantLen {
				t.Errorf("len(Content) = %d, want %d", len(result.Content), tc.wantLen)
			}
		})
	}
}

// TestCallAgent_SetupFailureText pins the wrapped text of each setup failure
// broken alone (probes 10-11).
func TestCallAgent_SetupFailureText(t *testing.T) {
	tests := []struct {
		name      string
		toml      string
		homeEmpty bool
		want      func(configHome string) string
	}{
		{
			name:      "workdir",
			toml:      "name = \"h\"\n" + nestedResultModel + "workdir = \"~/x\"\n",
			homeEmpty: true,
			want: func(string) string {
				return `Error: sub-agent "h" failed (cause: config) - failed to resolve workdir for agent "h": failed to expand ~: $HOME is not defined` + nestedResultConfigSuffix
			},
		},
		{
			name: "files",
			toml: "name = \"h\"\n" + nestedResultModel + "workdir = %WORKDIR%\nfiles = [\"[\"]\n",
			want: func(string) string {
				return `Error: sub-agent "h" failed (cause: config) - failed to resolve files for agent "h": invalid glob pattern "[": syntax error in pattern` + nestedResultConfigSuffix
			},
		},
		{
			name: "skill",
			toml: "name = \"h\"\n" + nestedResultModel + "skill = \"missing/SKILL.md\"\n",
			want: func(configHome string) string {
				return `Error: sub-agent "h" failed (cause: config) - failed to load skill for agent "h": skill not found: tried ` +
					filepath.Join(configHome, "axe", "missing", "SKILL.md") + nestedResultConfigSuffix
			},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			agentsDir := setupToolTestAgentsDir(t)
			writeToolTestAgent(t, agentsDir, "h", strings.ReplaceAll(tc.toml, "%WORKDIR%", fmt.Sprintf("%q", t.TempDir())))
			t.Setenv("ANTHROPIC_API_KEY", "k")
			if tc.homeEmpty {
				t.Setenv("HOME", "")
			}

			call := nestedCall("h")
			result := CallAgent(context.Background(), call, Parent{
				AllowedAgents: []string{"h"},
				MaxDepth:      3,
				GlobalConfig:  &config.GlobalConfig{},
			})

			if !result.IsError {
				t.Errorf("IsError = false, want true")
			}
			if want := tc.want(os.Getenv("XDG_CONFIG_HOME")); result.Content != want {
				t.Errorf("Content = %q\nwant %q", result.Content, want)
			}
			if result.CallID != call.ID {
				t.Errorf("CallID = %q, want %q", result.CallID, call.ID)
			}
		})
	}
}

// TestCallAgent_MCPFailureText pins the wrapped text of each MCP setup failure
// and that none of them reaches the provider (probe 12).
func TestCallAgent_MCPFailureText(t *testing.T) {
	const unsetVar = "AXE_T7A_UNSET_HEADER_ZZ"
	tests := []struct {
		name         string
		servers      func(t *testing.T) string
		want         string
		wantPrefix   string
		wantContains string
	}{
		{
			name: "connect refused",
			servers: func(t *testing.T) string {
				return "[[mcp_servers]]\nname = \"s\"\nurl = \"" + closedServerURL(t) + "/mcp\"\ntransport = \"streamable-http\"\n"
			},
			wantPrefix:   `Error: sub-agent "h" failed (cause: runtime) - failed to connect MCP server "s": connect MCP server "s": `,
			wantContains: "connection refused",
		},
		{
			name: "unset header variable",
			servers: func(*testing.T) string {
				return "[[mcp_servers]]\nname = \"s\"\nurl = \"http://127.0.0.1:1/mcp\"\ntransport = \"streamable-http\"\n[mcp_servers.headers]\nAuthorization = \"${" + unsetVar + "}\"\n"
			},
			want: `Error: sub-agent "h" failed (cause: config) - failed to connect MCP server "s": header "Authorization": environment variable "` + unsetVar + `" is not set or empty` + nestedResultConfigSuffix,
		},
		{
			name: "list error",
			servers: func(t *testing.T) string {
				srv := newListErrorMCPServer(t)
				return "[[mcp_servers]]\nname = \"s\"\nurl = \"" + srv.URL + "\"\ntransport = \"streamable-http\"\n"
			},
			want: `Error: sub-agent "h" failed (cause: runtime) - failed to list MCP tools from "s": calling "tools/list": list exploded` + nestedResultSuffix,
		},
		{
			name: "register collision",
			servers: func(t *testing.T) string {
				a, _ := newMCPServersTestServer(t, "greet")
				b, _ := newMCPServersTestServer(t, "greet")
				return "[[mcp_servers]]\nname = \"a\"\nurl = \"" + a.URL + "\"\ntransport = \"streamable-http\"\n" +
					"[[mcp_servers]]\nname = \"b\"\nurl = \"" + b.URL + "\"\ntransport = \"streamable-http\"\n"
			},
			want: `Error: sub-agent "h" failed (cause: config) - failed to register MCP tools from "b": MCP tool "greet" collision between servers "a" and "b"` + nestedResultConfigSuffix,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			agentsDir := setupToolTestAgentsDir(t)
			writeToolTestAgent(t, agentsDir, "h", "name = \"h\"\n"+nestedResultModel+tc.servers(t))
			unsetEnv(t, unsetVar)
			mock := testutil.NewMockLLMServer(t, nil)
			t.Setenv("ANTHROPIC_API_KEY", "k")
			t.Setenv("AXE_ANTHROPIC_BASE_URL", mock.URL())

			result := CallAgent(context.Background(), nestedCall("h"), Parent{
				AllowedAgents: []string{"h"},
				MaxDepth:      3,
				GlobalConfig:  &config.GlobalConfig{},
			})

			if !result.IsError {
				t.Errorf("IsError = false, want true")
			}
			if tc.want != "" && result.Content != tc.want {
				t.Errorf("Content = %q\nwant %q", result.Content, tc.want)
			}
			if tc.wantPrefix != "" {
				if !strings.HasPrefix(result.Content, tc.wantPrefix) {
					t.Errorf("Content = %q, want prefix %q", result.Content, tc.wantPrefix)
				}
				if !strings.Contains(result.Content, tc.wantContains) {
					t.Errorf("Content = %q, want it to contain %q", result.Content, tc.wantContains)
				}
				if !strings.HasSuffix(result.Content, nestedResultSuffix) {
					t.Errorf("Content = %q, want suffix %q", result.Content, nestedResultSuffix)
				}
			}
			if got := mock.RequestCount(); got != 0 {
				t.Errorf("LLM requests = %d, want 0", got)
			}
		})
	}
}

// assertOneMemoryEntry checks that agentName's memory file under dataHome
// holds exactly one entry with task "Task: T" and the given result.
func assertOneMemoryEntry(t *testing.T, dataHome, agentName, result string) {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(dataHome, "axe", "memory", agentName+".md"))
	if err != nil {
		t.Fatalf("read memory file: %v", err)
	}
	text := string(data)
	if got := strings.Count(text, "## "); got != 1 {
		t.Errorf("memory entries = %d, want 1 (file %q)", got, text)
	}
	if want := "**Task:** Task: T\n**Result:** " + result + "\n"; !strings.Contains(text, want) {
		t.Errorf("memory file = %q, want it to contain %q", text, want)
	}
}

// TestCallAgent_BudgetBeforeFirstCall pins the nested result, request count
// and verbose failure lines when the shared budget is already spent (probe 6).
func TestCallAgent_BudgetBeforeFirstCall(t *testing.T) {
	agentsDir := setupToolTestAgentsDir(t)
	writeToolTestAgent(t, agentsDir, "h", "name = \"h\"\n"+nestedResultModel)
	mock := testutil.NewMockLLMServer(t, nil)
	t.Setenv("ANTHROPIC_API_KEY", "k")
	t.Setenv("AXE_ANTHROPIC_BASE_URL", mock.URL())
	tracker := budget.New(5)
	tracker.Add(3, 3)
	var stderr bytes.Buffer

	result := CallAgent(context.Background(), nestedCall("h"), Parent{
		AllowedAgents: []string{"h"},
		MaxDepth:      3,
		GlobalConfig:  &config.GlobalConfig{},
		BudgetTracker: tracker,
		Verbose:       true,
		Stderr:        &stderr,
	})

	want := `Error: sub-agent "h" failed (cause: ceiling) - budget exceeded before first LLM call. Retrying will not succeed; proceed without this result.`
	if !result.IsError || result.Content != want {
		t.Errorf("result = {IsError: %v, Content: %q}, want {IsError: true, Content: %q}", result.IsError, result.Content, want)
	}
	if got := mock.RequestCount(); got != 0 {
		t.Errorf("LLM requests = %d, want 0", got)
	}
	if got := strings.Count(stderr.String(), "[sub-agent] \"h\" failed (cause: ceiling): budget exceeded before first LLM call\n"); got != 1 {
		t.Errorf("failed lines = %d, want 1 (stderr %q)", got, stderr.String())
	}
}

// TestCallAgent_BudgetAfterResponse pins that a nested run whose response
// spends the shared budget still returns that response and saves memory.
func TestCallAgent_BudgetAfterResponse(t *testing.T) {
	tests := []struct {
		name         string
		toml         string
		extraAgents  map[string]string
		limit        int
		responses    []testutil.MockLLMResponse
		wantContent  string
		wantMemory   string
		wantIsError  bool
		wantRequests int
	}{
		{
			name:         "final response pushes the budget over",
			toml:         "",
			limit:        5,
			responses:    []testutil.MockLLMResponse{testutil.AnthropicResponseWithTokens("final", 10, 10)},
			wantContent:  "final",
			wantMemory:   "final",
			wantIsError:  false,
			wantRequests: 1,
		},
		{
			name:  "stop before tools",
			toml:  "tools = [\"read_file\"]\n",
			limit: 5,
			responses: []testutil.MockLLMResponse{testutil.AnthropicToolUseResponseWithTokens("reading", []testutil.MockToolCall{
				{ID: "rf1", Name: "read_file", Input: map[string]string{"path": "x.txt"}},
			}, 10, 10)},
			wantContent: `Error: sub-agent "h" failed (cause: ceiling) - budget exceeded. Retrying will not succeed; proceed without this result.
Partial result:
reading`,
			wantMemory:   "reading",
			wantIsError:  true,
			wantRequests: 1,
		},
		{
			name:        "budget check before a later turn",
			toml:        "sub_agents = [\"g\"]\n",
			extraAgents: map[string]string{"g": "name = \"g\"\n" + nestedResultModel},
			limit:       45,
			responses: []testutil.MockLLMResponse{
				testutil.AnthropicToolUseResponse("Delegating", []testutil.MockToolCall{
					{ID: "ca1", Name: tool.CallAgentToolName, Input: map[string]string{"agent": "g", "task": "G"}},
				}),
				testutil.AnthropicResponseWithTokens("g done", 10, 10),
			},
			wantContent: `Error: sub-agent "h" failed (cause: ceiling) - budget exceeded. Retrying will not succeed; proceed without this result.
Partial result:
Delegating`,
			wantMemory:   "Delegating",
			wantIsError:  true,
			wantRequests: 2,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			agentsDir := setupToolTestAgentsDir(t)
			writeToolTestAgent(t, agentsDir, "h", "name = \"h\"\n"+nestedResultModel+tc.toml+"[memory]\nenabled = true\n")
			for name, toml := range tc.extraAgents {
				writeToolTestAgent(t, agentsDir, name, toml)
			}
			dataHome := t.TempDir()
			t.Setenv("XDG_DATA_HOME", dataHome)
			mock := testutil.NewMockLLMServer(t, tc.responses)
			t.Setenv("ANTHROPIC_API_KEY", "k")
			t.Setenv("AXE_ANTHROPIC_BASE_URL", mock.URL())

			result := CallAgent(context.Background(), nestedCall("h"), Parent{
				AllowedAgents: []string{"h"},
				MaxDepth:      3,
				GlobalConfig:  &config.GlobalConfig{},
				BudgetTracker: budget.New(tc.limit),
			})

			if result.IsError != tc.wantIsError || result.Content != tc.wantContent {
				t.Errorf("result = {IsError: %v, Content: %q}, want {IsError: %v, Content: %q}", result.IsError, result.Content, tc.wantIsError, tc.wantContent)
			}
			if got := mock.RequestCount(); got != tc.wantRequests {
				t.Errorf("LLM requests = %d, want %d", got, tc.wantRequests)
			}
			assertOneMemoryEntry(t, dataHome, "h", tc.wantMemory)
		})
	}
}

// TestCallAgent_VerboseFailureLineCount pins the verbose lines a nested run
// prints: two failed lines for a provider-call failure, one for a load
// failure, the task preview and a nil Stderr (probe 5, D7).
func TestCallAgent_VerboseFailureLineCount(t *testing.T) {
	tests := []struct {
		name            string
		agentName       string
		toml            string
		responses       []testutil.MockLLMResponse
		task            string
		nilStderr       bool
		wantCause       string
		wantFailedLines int
		wantCallingLine string
		wantNoneOf      []string
	}{
		{
			name:            "provider call failure",
			agentName:       "h",
			toml:            "name = \"h\"\n" + nestedResultModel,
			responses:       []testutil.MockLLMResponse{testutil.AnthropicErrorResponse(500, "api_error", "boom")},
			task:            "T",
			wantCause:       "runtime",
			wantFailedLines: 1,
			wantNoneOf:      []string{"Duration:", "[turn", "Tokens:"},
		},
		{
			name:            "load failure",
			agentName:       "missing",
			task:            "T",
			wantCause:       "config",
			wantFailedLines: 1,
		},
		{
			name:            "task of 80 characters",
			agentName:       "missing",
			task:            strings.Repeat("x", 80),
			wantCause:       "config",
			wantFailedLines: 1,
			wantCallingLine: `[sub-agent] Calling "missing" (depth 1) with task: ` + strings.Repeat("x", 80) + "\n",
		},
		{
			name:            "task of 81 characters",
			agentName:       "missing",
			task:            strings.Repeat("y", 81),
			wantCause:       "config",
			wantFailedLines: 1,
			wantCallingLine: `[sub-agent] Calling "missing" (depth 1) with task: ` + strings.Repeat("y", 80) + "...\n",
		},
		{
			name:      "nil stderr",
			agentName: "missing",
			task:      "T",
			nilStderr: true,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			agentsDir := setupToolTestAgentsDir(t)
			if tc.toml != "" {
				writeToolTestAgent(t, agentsDir, tc.agentName, tc.toml)
			}
			mock := testutil.NewMockLLMServer(t, tc.responses)
			t.Setenv("ANTHROPIC_API_KEY", "k")
			t.Setenv("AXE_ANTHROPIC_BASE_URL", mock.URL())
			call := provider.ToolCall{
				ID:        "nested-1",
				Name:      tool.CallAgentToolName,
				Arguments: map[string]string{"agent": tc.agentName, "task": tc.task},
			}
			parent := Parent{
				AllowedAgents: []string{tc.agentName},
				MaxDepth:      3,
				GlobalConfig:  &config.GlobalConfig{},
				AgentsDir:     t.TempDir(),
				Verbose:       true,
			}

			var stderr bytes.Buffer
			parent.Stderr = &stderr
			result := CallAgent(context.Background(), call, parent)
			if !result.IsError {
				t.Fatalf("IsError = false, want true (content %q)", result.Content)
			}

			if tc.nilStderr {
				parent.Stderr = nil
				nilResult := CallAgent(context.Background(), call, parent)
				if nilResult != result {
					t.Errorf("nil Stderr result = %+v, want %+v", nilResult, result)
				}
				return
			}

			out := stderr.String()
			needle := `[sub-agent] "` + tc.agentName + `" failed (cause: ` + tc.wantCause + `): `
			if got := strings.Count(out, needle); got != tc.wantFailedLines {
				t.Errorf("failed lines = %d, want %d (stderr %q)", got, tc.wantFailedLines, out)
			}
			if tc.wantCallingLine != "" && !strings.Contains(out, tc.wantCallingLine) {
				t.Errorf("stderr = %q, want calling line %q", out, tc.wantCallingLine)
			}
			for _, s := range tc.wantNoneOf {
				if strings.Contains(out, s) {
					t.Errorf("stderr = %q, want no %q", out, s)
				}
			}
		})
	}
}

// TestCallAgent_ToolCallsWithoutToolsCountAsDone pins that a sub-agent sent
// no tools treats a tool-use reply as its final answer.
func TestCallAgent_ToolCallsWithoutToolsCountAsDone(t *testing.T) {
	agentsDir := setupToolTestAgentsDir(t)
	writeToolTestAgent(t, agentsDir, "h", "name = \"h\"\n"+nestedResultModel)
	mock := testutil.NewMockLLMServer(t, []testutil.MockLLMResponse{
		testutil.AnthropicToolUseResponse("partial", []testutil.MockToolCall{
			{ID: "rf1", Name: "read_file", Input: map[string]string{"path": "x.txt"}},
		}),
	})
	t.Setenv("ANTHROPIC_API_KEY", "k")
	t.Setenv("AXE_ANTHROPIC_BASE_URL", mock.URL())

	result := CallAgent(context.Background(), nestedCall("h"), Parent{
		AllowedAgents: []string{"h"},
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
		t.Errorf("request body has a \"tools\" key, want none: %s", mock.Requests[0].Body)
	}
}

// TestCallAgent_MemoryWarnings pins the nested memory warnings: printed only
// under --verbose (probes 14-15).
func TestCallAgent_MemoryWarnings(t *testing.T) {
	tests := []struct {
		name      string
		dirPath   bool
		maxOne    bool
		verbose   bool
		wantLines func(dir string) []string
	}{
		{
			name:      "memory path is a directory, verbose off",
			dirPath:   true,
			wantLines: func(string) []string { return nil },
		},
		{
			name:    "memory path is a directory, verbose on",
			dirPath: true,
			verbose: true,
			wantLines: func(dir string) []string {
				return []string{
					`[sub-agent] Warning: failed to load memory for "h": read ` + dir + `: is a directory`,
					`[sub-agent] Warning: failed to count memory entries for "h": read ` + dir + `: is a directory`,
					`[sub-agent] Warning: failed to save memory for "h": failed to open memory file: open ` + dir + `: is a directory`,
				}
			},
		},
		{
			name:    "max_entries reached, verbose on",
			maxOne:  true,
			verbose: true,
			wantLines: func(string) []string {
				return []string{`[sub-agent] Warning: agent "h" memory has 1 entries (max_entries: 1). Run 'axe gc h' to trim.`}
			},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			agentsDir := setupToolTestAgentsDir(t)
			dataHome := t.TempDir()
			t.Setenv("XDG_DATA_HOME", dataHome)
			memDir := t.TempDir()
			memTOML := "[memory]\nenabled = true\n"
			if tc.dirPath {
				memTOML += fmt.Sprintf("path = %q\n", memDir)
			}
			if tc.maxOne {
				memTOML += "max_entries = 1\n"
				if err := memory.AppendEntry(filepath.Join(dataHome, "axe", "memory", "h.md"), "Task: earlier", "earlier"); err != nil {
					t.Fatalf("seed memory: %v", err)
				}
			}
			writeToolTestAgent(t, agentsDir, "h", "name = \"h\"\n"+nestedResultModel+memTOML)
			mock := testutil.NewMockLLMServer(t, []testutil.MockLLMResponse{testutil.AnthropicResponse("ok")})
			t.Setenv("ANTHROPIC_API_KEY", "k")
			t.Setenv("AXE_ANTHROPIC_BASE_URL", mock.URL())
			var stderr bytes.Buffer

			result := CallAgent(context.Background(), nestedCall("h"), Parent{
				AllowedAgents: []string{"h"},
				MaxDepth:      3,
				GlobalConfig:  &config.GlobalConfig{},
				Verbose:       tc.verbose,
				Stderr:        &stderr,
			})

			if result.IsError || result.Content != "ok" {
				t.Errorf("result = {IsError: %v, Content: %q}, want {IsError: false, Content: %q}", result.IsError, result.Content, "ok")
			}
			if !tc.verbose {
				if stderr.Len() != 0 {
					t.Errorf("stderr = %q, want empty", stderr.String())
				}
				return
			}
			var got []string
			for _, line := range strings.Split(stderr.String(), "\n") {
				if strings.Contains(line, "Warning:") {
					got = append(got, line)
				}
			}
			want := tc.wantLines(memDir)
			if strings.Join(got, "\n") != strings.Join(want, "\n") {
				t.Errorf("warning lines = %q\nwant %q", got, want)
			}
		})
	}
}

// TestCallAgent_OwnCeilingsTighten pins that a sub-agent's own max_depth and
// budget only tighten what its parent has left (R1, R3).
func TestCallAgent_OwnCeilingsTighten(t *testing.T) {
	tests := []struct {
		name         string
		toml         string
		responses    []testutil.MockLLMResponse
		wantContent  string
		wantRequests int
		wantCallTool bool
		wantError    bool
	}{
		{
			name:         "own max_depth",
			toml:         "sub_agents = [\"g\"]\n[sub_agents_config]\nmax_depth = 1\n",
			responses:    []testutil.MockLLMResponse{testutil.AnthropicResponse("ok")},
			wantContent:  "ok",
			wantRequests: 1,
			wantCallTool: true,
		},
		{
			name: "own budget",
			toml: "tools = [\"read_file\"]\n[budget]\nmax_tokens = 1\n",
			responses: []testutil.MockLLMResponse{
				testutil.AnthropicToolUseResponse("reading", []testutil.MockToolCall{
					{ID: "rf1", Name: "read_file", Input: map[string]string{"path": "x.txt"}},
				}),
				testutil.AnthropicResponse("final"),
			},
			wantContent:  "Error: sub-agent \"h\" failed (cause: ceiling) - budget exceeded. Retrying will not succeed; proceed without this result.\nPartial result:\nreading",
			wantRequests: 1,
			wantError:    true,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			agentsDir := setupToolTestAgentsDir(t)
			writeToolTestAgent(t, agentsDir, "h", "name = \"h\"\n"+nestedResultModel+tc.toml)
			writeToolTestAgent(t, agentsDir, "g", "name = \"g\"\n"+nestedResultModel)
			mock := testutil.NewMockLLMServer(t, tc.responses)
			t.Setenv("ANTHROPIC_API_KEY", "k")
			t.Setenv("AXE_ANTHROPIC_BASE_URL", mock.URL())

			result := CallAgent(context.Background(), nestedCall("h"), Parent{
				AllowedAgents: []string{"h"},
				Depth:         0,
				MaxDepth:      3,
				GlobalConfig:  &config.GlobalConfig{},
			})

			if result.IsError != tc.wantError || result.Content != tc.wantContent {
				t.Errorf("result = {IsError: %v, Content: %q}, want {IsError: %v, Content: %q}", result.IsError, result.Content, tc.wantError, tc.wantContent)
			}
			if got := mock.RequestCount(); got != tc.wantRequests {
				t.Fatalf("LLM requests = %d, want %d", got, tc.wantRequests)
			}
			if tc.wantCallTool {
				var body struct {
					Tools []struct {
						Name string `json:"name"`
					} `json:"tools"`
				}
				if err := json.Unmarshal([]byte(mock.Requests[0].Body), &body); err != nil {
					t.Fatalf("decode request body: %v", err)
				}
				offered := false
				for _, tl := range body.Tools {
					if tl.Name == tool.CallAgentToolName {
						offered = true
					}
				}
				if !offered {
					t.Errorf("nested request tools = %+v, want %q offered", body.Tools, tool.CallAgentToolName)
				}
			}
		})
	}
}

// TestCallAgent_ZeroTimeoutUsesParentContext pins that Parent.Timeout 0 sets
// no deadline of its own: the parent context alone bounds the nested run.
func TestCallAgent_ZeroTimeoutUsesParentContext(t *testing.T) {
	tests := []struct {
		name           string
		parentDeadline time.Duration
		serverDelay    time.Duration
		wantError      bool
	}{
		{name: "parent deadline ends the run", parentDeadline: 300 * time.Millisecond, serverDelay: 1500 * time.Millisecond, wantError: true},
		{name: "no parent deadline waits for the server", serverDelay: 1200 * time.Millisecond},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			agentsDir := setupToolTestAgentsDir(t)
			writeToolTestAgent(t, agentsDir, "h", "name = \"h\"\n"+nestedResultModel)
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				select {
				case <-r.Context().Done():
					return
				case <-time.After(tc.serverDelay):
				}
				w.Header().Set("Content-Type", "application/json")
				_, _ = fmt.Fprint(w, testutil.AnthropicResponse("slow ok").Body)
			}))
			t.Cleanup(srv.Close)
			t.Setenv("ANTHROPIC_API_KEY", "k")
			t.Setenv("AXE_ANTHROPIC_BASE_URL", srv.URL)

			ctx := context.Background()
			if tc.parentDeadline > 0 {
				var cancel context.CancelFunc
				ctx, cancel = context.WithTimeout(ctx, tc.parentDeadline)
				defer cancel()
			}
			start := time.Now()
			result := CallAgent(ctx, nestedCall("h"), Parent{
				AllowedAgents: []string{"h"},
				MaxDepth:      3,
				Timeout:       0,
				GlobalConfig:  &config.GlobalConfig{},
			})
			elapsed := time.Since(start)

			if tc.wantError {
				if !result.IsError || !strings.Contains(result.Content, "context deadline exceeded") {
					t.Errorf("result = {IsError: %v, Content: %q}, want a wrapped context deadline exceeded failure", result.IsError, result.Content)
				}
				if elapsed >= 3*time.Second {
					t.Errorf("elapsed = %v, want under 3s", elapsed)
				}
				return
			}
			if result.IsError || result.Content != "slow ok" {
				t.Errorf("result = {IsError: %v, Content: %q}, want {IsError: false, Content: %q}", result.IsError, result.Content, "slow ok")
			}
		})
	}
}
