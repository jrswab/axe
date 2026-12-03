package runner

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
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

// outcomeMappingHookRun runs one write_file tool-use turn and a final reply
// with the given hook, and returns the mock and the workdir.
func outcomeMappingHookRun(t *testing.T, hook ToolHook) (*testutil.MockLLMServer, string) {
	t.Helper()
	workdir := t.TempDir()
	mock := testutil.NewMockLLMServer(t, []testutil.MockLLMResponse{
		testutil.AnthropicToolUseResponse("Write file", []testutil.MockToolCall{
			{ID: "tool_1", Name: "write_file", Input: map[string]string{"path": "out.txt", "content": "hi"}},
		}),
		testutil.AnthropicResponse("Done"),
	})
	setupTestEnv(t, outcomeMappingAnthropic, "test-agent", outcomeMappingAgent+"tools = [\"write_file\"]\n")
	t.Setenv("AXE_ANTHROPIC_BASE_URL", mock.URL())
	stdout, stderr := newMockStdoutStderr()
	if _, err := Run(context.Background(), Options{
		AgentName: "test-agent",
		Workdir:   workdir,
		Stdin:     strings.NewReader(""),
		Stdout:    stdout,
		Stderr:    stderr,
		ToolHook:  hook,
	}); err != nil {
		t.Fatalf("Run() error = %v", err)
	}
	return mock, workdir
}

func TestOutcomeMapping_ToolHookContract(t *testing.T) {
	const fixed = "tool call denied by host policy"
	tests := []struct {
		name        string
		hook        ToolHook
		wantContent string
		wantIsError bool
		absent      string
	}{
		{name: "deny with content", hook: func(context.Context, ToolCall) (ToolDecision, error) {
			return ToolDecision{Action: ToolDeny, Content: "X denied"}, nil
		}, wantContent: "X denied", wantIsError: true},
		{name: "deny empty content", hook: func(context.Context, ToolCall) (ToolDecision, error) {
			return ToolDecision{Action: ToolDeny}, nil
		}, wantContent: fixed, wantIsError: true},
		{name: "stub with content", hook: func(context.Context, ToolCall) (ToolDecision, error) {
			return ToolDecision{Action: ToolStub, Content: "Y stubbed"}, nil
		}, wantContent: "Y stubbed", wantIsError: false},
		{name: "stub empty content", hook: func(context.Context, ToolCall) (ToolDecision, error) {
			return ToolDecision{Action: ToolStub}, nil
		}, wantContent: "", wantIsError: false},
		{name: "hook error", hook: func(context.Context, ToolCall) (ToolDecision, error) {
			return ToolDecision{Action: ToolAllow}, errors.New("hook error text")
		}, wantContent: fixed, wantIsError: true, absent: "hook error text"},
		{name: "hook panic", hook: func(context.Context, ToolCall) (ToolDecision, error) {
			panic("hook panic text")
		}, wantContent: fixed, wantIsError: true, absent: "hook panic text"},
		{name: "bogus action", hook: func(context.Context, ToolCall) (ToolDecision, error) {
			return ToolDecision{Action: ToolAction("bogus"), Content: "Z bogus"}, nil
		}, wantContent: fixed, wantIsError: true, absent: "Z bogus"},
		{name: "empty action", hook: func(context.Context, ToolCall) (ToolDecision, error) {
			return ToolDecision{}, nil
		}, wantContent: fixed, wantIsError: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			mock, workdir := outcomeMappingHookRun(t, tt.hook)
			tr := hookTestToolResult(t, mock)
			if tr.Content != tt.wantContent || tr.IsError != tt.wantIsError {
				t.Errorf("tool result = %+v, want Content %q, IsError %t", tr, tt.wantContent, tt.wantIsError)
			}
			if tt.absent != "" && strings.Contains(mock.Requests[1].Body, tt.absent) {
				t.Errorf("second request contains %q", tt.absent)
			}
			if _, err := os.Stat(filepath.Join(workdir, "out.txt")); !errors.Is(err, os.ErrNotExist) {
				t.Errorf("out.txt Stat error = %v, want ErrNotExist", err)
			}
		})
	}
}

func TestOutcomeMapping_ToolHookMutatesCopy(t *testing.T) {
	var seen map[string]string
	mock, workdir := outcomeMappingHookRun(t, func(_ context.Context, call ToolCall) (ToolDecision, error) {
		seen = maps.Clone(call.Arguments)
		call.Arguments["path"] = "evil.txt"
		call.Arguments["content"] = "evil"
		call.Arguments["extra"] = "added"
		return ToolDecision{Action: ToolAllow}, nil
	})
	if !reflect.DeepEqual(seen, map[string]string{"path": "out.txt", "content": "hi"}) {
		t.Errorf("hook saw %v, want the model's arguments", seen)
	}
	data, err := os.ReadFile(filepath.Join(workdir, "out.txt"))
	if err != nil || string(data) != "hi" {
		t.Errorf("out.txt = %q, %v, want hi", data, err)
	}
	if _, err := os.Stat(filepath.Join(workdir, "evil.txt")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("evil.txt Stat error = %v, want ErrNotExist", err)
	}
	tr := hookTestToolResult(t, mock)
	if tr.IsError {
		t.Errorf("tool result = %+v, want IsError false", tr)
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
	var found bool
	for _, m := range req.Messages {
		var blocks []struct {
			Type  string            `json:"type"`
			Input map[string]string `json:"input"`
		}
		if json.Unmarshal(m.Content, &blocks) != nil {
			continue // plain string content
		}
		for _, b := range blocks {
			if b.Type == "tool_use" {
				found = true
				if !reflect.DeepEqual(b.Input, map[string]string{"path": "out.txt", "content": "hi"}) {
					t.Errorf("history tool_use input = %v, want the original arguments", b.Input)
				}
			}
		}
	}
	if !found {
		t.Error("second request has no tool_use block")
	}
}

func TestOutcomeMapping_ToolObserverEvents(t *testing.T) {
	workdir := t.TempDir()
	big := strings.Repeat("0123456789abcdef", 128) // 2048 bytes
	if err := os.WriteFile(filepath.Join(workdir, "big.txt"), []byte(big), 0o644); err != nil {
		t.Fatal(err)
	}
	mock := testutil.NewMockLLMServer(t, []testutil.MockLLMResponse{
		testutil.AnthropicToolUseResponse("Two calls", []testutil.MockToolCall{
			{ID: "tool_deny", Name: "write_file", Input: map[string]string{"path": "out.txt", "content": "hi"}},
			{ID: "tool_allow", Name: "read_file", Input: map[string]string{"path": "big.txt"}},
		}),
		testutil.AnthropicResponse("Done"),
	})
	setupTestEnv(t, outcomeMappingAnthropic, "test-agent", outcomeMappingAgent+"tools = [\"write_file\", \"read_file\"]\n")
	t.Setenv("AXE_ANTHROPIC_BASE_URL", mock.URL())
	var events []ToolEvent
	stdout, stderr := newMockStdoutStderr()
	_, err := Run(context.Background(), Options{
		AgentName: "test-agent",
		Workdir:   workdir,
		Stdin:     strings.NewReader(""),
		Stdout:    stdout,
		Stderr:    stderr,
		JSON:      true,
		ToolHook: func(_ context.Context, call ToolCall) (ToolDecision, error) {
			if call.Name == "write_file" {
				return ToolDecision{Action: ToolDeny}, nil
			}
			return ToolDecision{Action: ToolAllow}, nil
		},
		ToolObserver: func(_ context.Context, ev ToolEvent) { events = append(events, ev) },
	})
	if err != nil {
		t.Fatalf("Run() error = %v", err)
	}
	var req struct {
		Messages []struct {
			Content json.RawMessage `json:"content"`
		} `json:"messages"`
	}
	if err := json.Unmarshal([]byte(mock.Requests[1].Body), &req); err != nil {
		t.Fatalf("decode second request: %v", err)
	}
	var blocks []struct {
		CallID  string `json:"tool_use_id"`
		Content string `json:"content"`
	}
	if err := json.Unmarshal(req.Messages[len(req.Messages)-1].Content, &blocks); err != nil {
		t.Fatalf("decode tool results: %v", err)
	}
	lengths := map[string]int{}
	for _, b := range blocks {
		lengths[b.CallID] = len(b.Content)
	}
	if lengths["tool_allow"] <= maxToolOutputBytes {
		t.Fatalf("allowed result length = %d, want over %d", lengths["tool_allow"], maxToolOutputBytes)
	}
	want := []struct {
		id, name string
		args     map[string]string
		action   ToolAction
		isError  bool
	}{
		{id: "tool_deny", name: "write_file", args: map[string]string{"path": "out.txt", "content": "hi"}, action: ToolDeny, isError: true},
		{id: "tool_allow", name: "read_file", args: map[string]string{"path": "big.txt"}, action: ToolAllow, isError: false},
	}
	if len(events) != len(want) {
		t.Fatalf("events = %d, want %d", len(events), len(want))
	}
	for i, w := range want {
		ev := events[i]
		if ev.CallID != w.id || ev.Call.ID != w.id || ev.Call.Name != w.name || !reflect.DeepEqual(ev.Call.Arguments, w.args) {
			t.Errorf("event %d call = %q %+v, want %s %s %v", i, ev.CallID, ev.Call, w.id, w.name, w.args)
		}
		if ev.Action != w.action || ev.IsError != w.isError || ev.Turn != 0 {
			t.Errorf("event %d = action %q, IsError %t, Turn %d, want %q, %t, 0", i, ev.Action, ev.IsError, ev.Turn, w.action, w.isError)
		}
		if ev.ContentLength != lengths[w.id] {
			t.Errorf("event %d ContentLength = %d, want %d", i, ev.ContentLength, lengths[w.id])
		}
	}
	if _, err := os.Stat(filepath.Join(workdir, "out.txt")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("out.txt Stat error = %v, want ErrNotExist", err)
	}
}
