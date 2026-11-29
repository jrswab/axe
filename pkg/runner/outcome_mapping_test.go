package runner

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/jrswab/axe/internal/provider"
	"github.com/jrswab/axe/internal/testutil"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// Characterization tests for the Outcome-to-Result mapping (R4, R8). Every
// test goes through public Run with the testutil Anthropic mock.

const outcomeMappingAnthropic = "[providers.anthropic]\napi_key = \"fake-key\"\n"

const outcomeMappingAgent = "name = \"test-agent\"\nmodel = \"anthropic/claude-sonnet-4-20250514\"\n"

// outcomeMappingMidStreamError is the error Run returns for the mid-stream
// row, recorded from the passing run before the adapter switch.
const outcomeMappingMidStreamError = "provider server error: retry with backoff (stream interrupted): server: stream interrupted"

type outcomeMappingErrReader struct{}

func (outcomeMappingErrReader) Read([]byte) (int, error) { return 0, errors.New("boom") }

// newOutcomeMappingListErrorServer serves a real MCP server whose tools/list
// answer is replaced by a JSON-RPC error.
func newOutcomeMappingListErrorServer(t *testing.T) *httptest.Server {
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

func TestOutcomeMapping_Causes(t *testing.T) {
	closed := httptest.NewServer(http.NotFoundHandler())
	closedURL := closed.URL
	closed.Close()

	midStream := testutil.MockLLMResponse{StatusCode: 200, ContentType: "text/event-stream", Body: "event: message_start\n" +
		"data: {\"type\":\"message_start\",\"message\":{\"id\":\"msg_mock\",\"type\":\"message\",\"role\":\"assistant\",\"model\":\"claude-sonnet-4-20250514\",\"content\":[],\"usage\":{\"input_tokens\":8,\"output_tokens\":0}}}\n\n" +
		"event: content_block_start\n" +
		"data: {\"type\":\"content_block_start\",\"index\":0,\"content_block\":{\"type\":\"text\",\"text\":\"\"}}\n\n" +
		"event: content_block_delta\n" +
		"data: {\"type\":\"content_block_delta\",\"index\":0,\"delta\":{\"type\":\"text_delta\",\"text\":\"partial\"}}\n\n" +
		"event: error\n" +
		"data: {\"type\":\"error\",\"error\":{\"type\":\"api_error\",\"message\":\"stream interrupted\"}}\n\n"}

	tests := []struct {
		name      string
		agentTOML string // appended to outcomeMappingAgent; "-" loads no test agent
		responses []testutil.MockLLMResponse
		opts      func(t *testing.T, opts *Options)
		wantReqs  int // -1 skips the request-count check
		check     func(t *testing.T, result *Result, err error, stdout, stderr *bytes.Buffer)
	}{
		{
			name:      "ok text",
			responses: []testutil.MockLLMResponse{testutil.AnthropicResponse("Hello, exact bytes.\n")},
			wantReqs:  1,
			check: func(t *testing.T, result *Result, err error, stdout, _ *bytes.Buffer) {
				if err != nil {
					t.Fatalf("Run() error = %v", err)
				}
				if result == nil {
					t.Fatal("Run() result = nil, want non-nil")
				}
				if got := stdout.String(); got != "Hello, exact bytes.\n" {
					t.Errorf("stdout = %q, want %q", got, "Hello, exact bytes.\n")
				}
			},
		},
		{
			name:      "ok JSON",
			responses: []testutil.MockLLMResponse{testutil.AnthropicResponse("Done")},
			opts:      func(_ *testing.T, opts *Options) { opts.JSON = true },
			wantReqs:  1,
			check: func(t *testing.T, result *Result, err error, stdout, _ *bytes.Buffer) {
				if err != nil {
					t.Fatalf("Run() error = %v", err)
				}
				if result == nil {
					t.Fatal("Run() result = nil, want non-nil")
				}
				out := stdout.String()
				if strings.Count(out, "\n") != 1 || !strings.HasSuffix(out, "\n") {
					t.Fatalf("stdout = %q, want exactly one line", out)
				}
				var m map[string]json.RawMessage
				if err := json.Unmarshal([]byte(out), &m); err != nil {
					t.Fatalf("decode stdout: %v", err)
				}
				if got := string(m["tool_call_details"]); got != "[]" {
					t.Errorf("tool_call_details = %s, want []", got)
				}
			},
		},
		{
			name:      "ceiling",
			agentTOML: "[budget]\nmax_tokens = 5\n",
			responses: []testutil.MockLLMResponse{testutil.AnthropicResponseWithTokens("Over budget", 10, 10)},
			wantReqs:  1,
			check: func(t *testing.T, result *Result, err error, stdout, stderr *bytes.Buffer) {
				if result != nil {
					t.Errorf("Run() result = %+v, want nil", result)
				}
				if !IsBudgetExceededError(err) {
					t.Fatalf("Run() error = %T %v, want *BudgetExceededError", err, err)
				}
				var be *BudgetExceededError
				if !errors.As(err, &be) || be.Used != 20 || be.Max != 5 {
					t.Errorf("BudgetExceededError = %+v, want Used 20, Max 5", be)
				}
				if got := stdout.String(); got != "Over budget" {
					t.Errorf("stdout = %q, want %q", got, "Over budget")
				}
				if !strings.Contains(stderr.String(), "budget exceeded: used 20 of 5 tokens") {
					t.Errorf("stderr = %q, want budget exceeded line", stderr.String())
				}
			},
		},
		{
			name:      "config unknown agent",
			agentTOML: "-",
			wantReqs:  0,
			opts:      func(_ *testing.T, opts *Options) { opts.AgentName = "no-such-agent" },
			check: func(t *testing.T, result *Result, err error, stdout, _ *bytes.Buffer) {
				if result != nil {
					t.Errorf("Run() result = %+v, want nil", result)
				}
				if !IsConfigError(err) {
					t.Fatalf("Run() error = %T %v, want *ConfigError", err, err)
				}
				ce := err.(*ConfigError)
				if ce.Msg != "failed to load agent" {
					t.Errorf("Msg = %q, want failed to load agent", ce.Msg)
				}
				if ce.Err == nil {
					t.Error("Err = nil, want the load error")
				}
				if stdout.Len() != 0 {
					t.Errorf("stdout = %q, want empty", stdout.String())
				}
			},
		},
		{
			name:      "runtime provider call",
			responses: []testutil.MockLLMResponse{testutil.AnthropicErrorResponse(500, "api_error", "boom")},
			wantReqs:  1,
			check: func(t *testing.T, result *Result, err error, stdout, _ *bytes.Buffer) {
				if result != nil {
					t.Errorf("Run() result = %+v, want nil", result)
				}
				if !IsRuntimeError(err) {
					t.Fatalf("Run() error = %T %v, want *RuntimeError", err, err)
				}
				if !strings.HasPrefix(err.Error(), "provider server error: retry with backoff (") {
					t.Errorf("Error() = %q, want provider server error prefix", err.Error())
				}
				var pe *provider.ProviderError
				if !errors.As(err, &pe) {
					t.Error("errors.As(*provider.ProviderError) = false, want true")
				}
				if cat, ok := ProviderCategory(err); !ok || cat != provider.ErrCategoryServer {
					t.Errorf("ProviderCategory = %q, %v, want server, true", cat, ok)
				}
				if stdout.Len() != 0 {
					t.Errorf("stdout = %q, want empty", stdout.String())
				}
			},
		},
		{
			name:      "runtime max turns",
			agentTOML: "tools = [\"list_directory\"]\n",
			responses: []testutil.MockLLMResponse{testutil.AnthropicToolUseResponse("Tool call", []testutil.MockToolCall{
				{ID: "tool_1", Name: "list_directory", Input: map[string]string{"path": "."}},
			})},
			opts:     func(_ *testing.T, opts *Options) { opts.MaxTurns = 1 },
			wantReqs: 1,
			check: func(t *testing.T, result *Result, err error, stdout, _ *bytes.Buffer) {
				if result != nil {
					t.Errorf("Run() result = %+v, want nil", result)
				}
				if !IsRuntimeError(err) {
					t.Fatalf("Run() error = %T %v, want *RuntimeError", err, err)
				}
				re := err.(*RuntimeError)
				if re.Msg != "agent exceeded maximum conversation turns (1)" {
					t.Errorf("Msg = %q, want agent exceeded maximum conversation turns (1)", re.Msg)
				}
				if re.Err != nil {
					t.Errorf("Err = %v, want nil", re.Err)
				}
				if stdout.Len() != 0 {
					t.Errorf("stdout = %q, want empty", stdout.String())
				}
			},
		},
		{
			name:     "runtime MCP connect",
			wantReqs: 0,
			opts: func(_ *testing.T, opts *Options) {
				opts.MCPServers = []MCPServer{{Name: "gone", URL: closedURL, Transport: "streamable-http"}}
			},
			check: func(t *testing.T, result *Result, err error, stdout, _ *bytes.Buffer) {
				if result != nil {
					t.Errorf("Run() result = %+v, want nil", result)
				}
				if !IsRuntimeError(err) {
					t.Fatalf("Run() error = %T %v, want *RuntimeError", err, err)
				}
				re := err.(*RuntimeError)
				if re.Msg != `failed to connect MCP server "gone"` {
					t.Errorf("Msg = %q, want failed to connect MCP server \"gone\"", re.Msg)
				}
				if re.Err == nil {
					t.Error("Err = nil, want the connect error")
				}
				if stdout.Len() != 0 {
					t.Errorf("stdout = %q, want empty", stdout.String())
				}
			},
		},
		{
			name:     "runtime MCP list",
			wantReqs: 0,
			opts: func(t *testing.T, opts *Options) {
				ts := newOutcomeMappingListErrorServer(t)
				opts.MCPServers = []MCPServer{{Name: "lister", URL: ts.URL, Transport: "streamable-http"}}
			},
			check: func(t *testing.T, result *Result, err error, stdout, _ *bytes.Buffer) {
				if result != nil {
					t.Errorf("Run() result = %+v, want nil", result)
				}
				if !IsRuntimeError(err) {
					t.Fatalf("Run() error = %T %v, want *RuntimeError", err, err)
				}
				re := err.(*RuntimeError)
				if re.Msg != `failed to list tools from MCP server "lister"` {
					t.Errorf("Msg = %q, want failed to list tools from MCP server \"lister\"", re.Msg)
				}
				if re.Err == nil || !strings.Contains(re.Err.Error(), "list exploded") {
					t.Errorf("Err = %v, want the list error", re.Err)
				}
				if stdout.Len() != 0 {
					t.Errorf("stdout = %q, want empty", stdout.String())
				}
			},
		},
		{
			name:     "runtime unreadable stdin",
			wantReqs: 0,
			opts:     func(_ *testing.T, opts *Options) { opts.Stdin = outcomeMappingErrReader{} },
			check: func(t *testing.T, result *Result, err error, stdout, _ *bytes.Buffer) {
				if result != nil {
					t.Errorf("Run() result = %+v, want nil", result)
				}
				if !IsRuntimeError(err) {
					t.Fatalf("Run() error = %T %v, want *RuntimeError", err, err)
				}
				re := err.(*RuntimeError)
				if re.Msg != "failed to read stdin" {
					t.Errorf("Msg = %q, want failed to read stdin", re.Msg)
				}
				if u := errors.Unwrap(err); u == nil || u.Error() != "failed to read stdin: boom" {
					t.Errorf("errors.Unwrap = %v, want failed to read stdin: boom", u)
				}
				if stdout.Len() != 0 {
					t.Errorf("stdout = %q, want empty", stdout.String())
				}
			},
		},
		{
			name:      "runtime mid-stream provider error",
			responses: []testutil.MockLLMResponse{midStream},
			opts:      func(_ *testing.T, opts *Options) { opts.Stream = true },
			wantReqs:  1,
			check: func(t *testing.T, result *Result, err error, stdout, _ *bytes.Buffer) {
				if result != nil {
					t.Errorf("Run() result = %+v, want nil", result)
				}
				if !IsRuntimeError(err) {
					t.Fatalf("Run() error = %T %v, want *RuntimeError", err, err)
				}
				if got := err.Error(); got != outcomeMappingMidStreamError {
					t.Errorf("Error() = %q, want %q", got, outcomeMappingMidStreamError)
				}
				if got := stdout.String(); got != "partial" {
					t.Errorf("stdout = %q, want %q", got, "partial")
				}
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if tt.agentTOML == "-" {
				setupTestEnv(t, outcomeMappingAnthropic, "other-agent", "name = \"other-agent\"\nmodel = \"anthropic/claude-sonnet-4-20250514\"\n")
			} else {
				setupTestEnv(t, outcomeMappingAnthropic, "test-agent", outcomeMappingAgent+tt.agentTOML)
			}
			t.Setenv("XDG_DATA_HOME", t.TempDir())
			t.Setenv("XDG_CACHE_HOME", t.TempDir())
			mock := testutil.NewMockLLMServer(t, tt.responses)
			t.Setenv("AXE_ANTHROPIC_BASE_URL", mock.URL())
			stdout, stderr := newMockStdoutStderr()
			opts := Options{
				AgentName: "test-agent",
				Workdir:   t.TempDir(),
				Stdin:     strings.NewReader(""),
				Stdout:    stdout,
				Stderr:    stderr,
			}
			if tt.opts != nil {
				tt.opts(t, &opts)
			}
			result, err := Run(context.Background(), opts)
			if tt.wantReqs >= 0 {
				if got := mock.RequestCount(); got != tt.wantReqs {
					t.Errorf("LLM requests = %d, want %d", got, tt.wantReqs)
				}
			}
			tt.check(t, result, err, stdout, stderr)
		})
	}
}

func TestOutcomeMapping_ArtifactsNilVersusEmpty(t *testing.T) {
	tests := []struct {
		name        string
		artifactDir bool
		wantNil     bool
	}{
		{name: "inactive", wantNil: true},
		{name: "active without writes", artifactDir: true, wantNil: false},
	}
	for _, tt := range tests {
		for _, jsonOut := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/json=%t", tt.name, jsonOut), func(t *testing.T) {
				setupTestEnv(t, outcomeMappingAnthropic, "test-agent", outcomeMappingAgent)
				t.Setenv("XDG_DATA_HOME", t.TempDir())
				t.Setenv("XDG_CACHE_HOME", t.TempDir())
				mock := testutil.NewMockLLMServer(t, []testutil.MockLLMResponse{testutil.AnthropicResponse("Done")})
				t.Setenv("AXE_ANTHROPIC_BASE_URL", mock.URL())
				stdout, stderr := newMockStdoutStderr()
				opts := Options{
					AgentName: "test-agent",
					Workdir:   t.TempDir(),
					Stdin:     strings.NewReader(""),
					Stdout:    stdout,
					Stderr:    stderr,
					JSON:      jsonOut,
				}
				if tt.artifactDir {
					opts.ArtifactDir = t.TempDir()
				}
				result, err := Run(context.Background(), opts)
				if err != nil {
					t.Fatalf("Run() error = %v", err)
				}
				if tt.wantNil {
					if result.Artifacts != nil {
						t.Errorf("Artifacts = %#v, want nil", result.Artifacts)
					}
				} else if result.Artifacts == nil || len(result.Artifacts) != 0 {
					t.Errorf("Artifacts = %#v, want non-nil and empty", result.Artifacts)
				}
				if jsonOut {
					var m map[string]json.RawMessage
					if err := json.Unmarshal(stdout.Bytes(), &m); err != nil {
						t.Fatalf("decode stdout %q: %v", stdout.String(), err)
					}
					if raw, ok := m["artifacts"]; ok {
						t.Errorf("JSON has artifacts key %s, want none", raw)
					}
				}
			})
		}
	}
}
