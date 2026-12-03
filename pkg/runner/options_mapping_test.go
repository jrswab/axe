package runner

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/jrswab/axe/internal/testutil"
)

// Characterization tests for the Options-to-Spec translation (R2). Every test
// goes through public Run; explicit and omitted values are separate rows.

const optionsMappingAnthropic = "[providers.anthropic]\napi_key = \"fake-key\"\n"

const optionsMappingAgent = "name = \"test-agent\"\nmodel = \"anthropic/claude-sonnet-4-20250514\"\n"

func optionsMappingBody(t *testing.T, mock *testutil.MockLLMServer, i int) map[string]json.RawMessage {
	t.Helper()
	if mock.RequestCount() <= i {
		t.Fatalf("LLM request count = %d, want at least %d", mock.RequestCount(), i+1)
	}
	var body map[string]json.RawMessage
	if err := json.Unmarshal([]byte(mock.Requests[i].Body), &body); err != nil {
		t.Fatalf("decode request %d: %v", i, err)
	}
	return body
}

func optionsMappingToolNames(t *testing.T, body map[string]json.RawMessage) []string {
	t.Helper()
	raw, ok := body["tools"]
	if !ok {
		return nil
	}
	var tools []struct {
		Name string `json:"name"`
	}
	if err := json.Unmarshal(raw, &tools); err != nil {
		t.Fatalf("decode tools: %v", err)
	}
	names := make([]string, len(tools))
	for i, tool := range tools {
		names[i] = tool.Name
	}
	return names
}

func optionsMappingFirstUserText(t *testing.T, body map[string]json.RawMessage) string {
	t.Helper()
	var msgs []struct {
		Role    string          `json:"role"`
		Content json.RawMessage `json:"content"`
	}
	if err := json.Unmarshal(body["messages"], &msgs); err != nil {
		t.Fatalf("decode messages: %v", err)
	}
	for _, m := range msgs {
		if m.Role != "user" {
			continue
		}
		var text string
		if err := json.Unmarshal(m.Content, &text); err == nil {
			return text
		}
		var blocks []struct {
			Type string `json:"type"`
			Text string `json:"text"`
		}
		if err := json.Unmarshal(m.Content, &blocks); err != nil {
			t.Fatalf("decode user content: %v", err)
		}
		var b strings.Builder
		for _, block := range blocks {
			if block.Type == "text" {
				b.WriteString(block.Text)
			}
		}
		return b.String()
	}
	t.Fatal("request has no user message")
	return ""
}

func TestOptionsMapping_Tools(t *testing.T) {
	tests := []struct {
		name      string
		tools     []string
		wantTools []string // nil means no tools key
	}{
		{name: "nil keeps TOML list", tools: nil, wantTools: []string{"read_file"}},
		{name: "empty sends no tools key", tools: []string{}, wantTools: nil},
		{name: "non-empty replaces TOML list", tools: []string{"write_file"}, wantTools: []string{"write_file"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			mock := testutil.NewMockLLMServer(t, []testutil.MockLLMResponse{
				testutil.AnthropicResponse("Done"),
			})
			setupTestEnv(t, optionsMappingAnthropic, "test-agent", optionsMappingAgent+"tools = [\"read_file\"]\n")
			t.Setenv("AXE_ANTHROPIC_BASE_URL", mock.URL())
			stdout, stderr := newMockStdoutStderr()
			_, err := Run(context.Background(), Options{
				AgentName: "test-agent",
				Workdir:   t.TempDir(),
				Stdin:     strings.NewReader(""),
				Stdout:    stdout,
				Stderr:    stderr,
				Tools:     tt.tools,
			})
			if err != nil {
				t.Fatalf("Run() error = %v", err)
			}
			body := optionsMappingBody(t, mock, 0)
			if tt.wantTools == nil {
				if _, ok := body["tools"]; ok {
					t.Error("first request has tools key, want none")
				}
				return
			}
			if got := optionsMappingToolNames(t, body); !reflect.DeepEqual(got, tt.wantTools) {
				t.Errorf("tools = %v, want %v", got, tt.wantTools)
			}
			if tt.wantTools[0] != "read_file" && strings.Contains(mock.Requests[0].Body, `"read_file"`) {
				t.Error("first request offers read_file, want the TOML list replaced")
			}
		})
	}
}

func TestOptionsMapping_Messages(t *testing.T) {
	tests := []struct {
		name     string
		messages []Message
	}{
		{name: "nil", messages: nil},
		{name: "empty non-nil", messages: []Message{}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			mock := testutil.NewMockLLMServer(t, []testutil.MockLLMResponse{
				testutil.AnthropicResponse("Done"),
			})
			setupTestEnv(t, optionsMappingAnthropic, "test-agent", optionsMappingAgent)
			t.Setenv("AXE_ANTHROPIC_BASE_URL", mock.URL())
			stdout, stderr := newMockStdoutStderr()
			_, err := Run(context.Background(), Options{
				AgentName: "test-agent",
				Prompt:    "hello",
				Messages:  tt.messages,
				Stdin:     strings.NewReader(""),
				Stdout:    stdout,
				Stderr:    stderr,
			})
			if err != nil {
				t.Fatalf("Run() error = %v", err)
			}
			if got := optionsMappingFirstUserText(t, optionsMappingBody(t, mock, 0)); got != "hello" {
				t.Errorf("first user text = %q, want %q", got, "hello")
			}
		})
	}
}

func TestOptionsMapping_MaxTokens(t *testing.T) {
	zero := 0
	neg := -1
	tests := []struct {
		name       string
		maxTokens  *int
		wantErr    *BudgetExceededError // nil means success
		wantConfig string               // non-empty: want this ConfigError and no request
	}{
		{name: "nil uses TOML budget", maxTokens: nil, wantErr: &BudgetExceededError{Used: 20, Max: 5}},
		{name: "explicit zero is unlimited", maxTokens: &zero},
		{name: "negative is a config error", maxTokens: &neg, wantConfig: "Options.MaxTokens must be non-negative, got -1"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			mock := testutil.NewMockLLMServer(t, []testutil.MockLLMResponse{
				testutil.AnthropicResponseWithTokens("Done", 10, 10),
			})
			setupTestEnv(t, optionsMappingAnthropic, "test-agent", optionsMappingAgent+"\n[budget]\nmax_tokens = 5\n")
			t.Setenv("AXE_ANTHROPIC_BASE_URL", mock.URL())
			stdout, stderr := newMockStdoutStderr()
			result, err := Run(context.Background(), Options{
				AgentName: "test-agent",
				MaxTokens: tt.maxTokens,
				Stdin:     strings.NewReader(""),
				Stdout:    stdout,
				Stderr:    stderr,
			})
			if tt.wantConfig != "" {
				if !IsConfigError(err) {
					t.Fatalf("Run() error = %T %v, want *ConfigError", err, err)
				}
				if err.Error() != tt.wantConfig {
					t.Errorf("Run() error = %q, want %q", err.Error(), tt.wantConfig)
				}
				if got := mock.RequestCount(); got != 0 {
					t.Errorf("RequestCount = %d, want 0", got)
				}
				return
			}
			if tt.wantErr != nil {
				var be *BudgetExceededError
				if !errors.As(err, &be) || !IsBudgetExceededError(err) {
					t.Fatalf("Run() error = %T %v, want *BudgetExceededError", err, err)
				}
				if *be != *tt.wantErr {
					t.Errorf("BudgetExceededError = %+v, want %+v", *be, *tt.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("Run() error = %v, want nil", err)
			}
			if result.Budget.Max != 0 {
				t.Errorf("Budget.Max = %d, want 0", result.Budget.Max)
			}
		})
	}
}

func TestOptionsMapping_MCPServers(t *testing.T) {
	tests := []struct {
		name    string
		servers []MCPServer
	}{
		{name: "nil", servers: nil},
		{name: "empty non-nil", servers: []MCPServer{}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			server, _ := newMCPServersTestServer(t, "mcp_echo")
			mock := testutil.NewMockLLMServer(t, []testutil.MockLLMResponse{
				testutil.AnthropicResponse("Done"),
			})
			setupTestEnv(t, optionsMappingAnthropic, "test-agent", optionsMappingAgent+fmt.Sprintf(`tools = []

[[mcp_servers]]
name = "local-mcp"
url = %q
transport = "streamable-http"
`, server.URL))
			t.Setenv("AXE_ANTHROPIC_BASE_URL", mock.URL())
			stdout, stderr := newMockStdoutStderr()
			_, err := Run(context.Background(), Options{
				AgentName:  "test-agent",
				Workdir:    t.TempDir(),
				Stdin:      strings.NewReader(""),
				Stdout:     stdout,
				Stderr:     stderr,
				MCPServers: tt.servers,
			})
			if err != nil {
				t.Fatalf("Run() error = %v", err)
			}
			if got := optionsMappingToolNames(t, optionsMappingBody(t, mock, 0)); !reflect.DeepEqual(got, []string{"mcp_echo"}) {
				t.Errorf("tools = %v, want [mcp_echo]", got)
			}
		})
	}
}

func TestOptionsMapping_Stream(t *testing.T) {
	tests := []struct {
		name       string
		stream     bool
		tomlStream bool
	}{
		{name: "option false with TOML stream", stream: false, tomlStream: true},
		{name: "option true with TOML unset", stream: true, tomlStream: false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			mock := testutil.NewMockLLMServer(t, []testutil.MockLLMResponse{
				testutil.AnthropicStreamResponse("Hello from stream", 10, 5),
			})
			agentTOML := optionsMappingAgent
			if tt.tomlStream {
				agentTOML += "stream = true\n"
			}
			setupTestEnv(t, optionsMappingAnthropic, "test-agent", agentTOML)
			t.Setenv("AXE_ANTHROPIC_BASE_URL", mock.URL())
			stdout, stderr := newMockStdoutStderr()
			_, err := Run(context.Background(), Options{
				AgentName: "test-agent",
				Stream:    tt.stream,
				Stdin:     strings.NewReader(""),
				Stdout:    stdout,
				Stderr:    stderr,
			})
			if err != nil {
				t.Fatalf("Run() error = %v", err)
			}
			if mock.RequestCount() != 1 {
				t.Fatalf("LLM request count = %d, want 1", mock.RequestCount())
			}
			if !strings.Contains(mock.Requests[0].Body, `"stream":true`) {
				t.Errorf("request body lacks \"stream\":true: %s", mock.Requests[0].Body)
			}
			if got := strings.Count(stdout.String(), "Hello from stream"); got != 1 {
				t.Errorf("stdout has the text %d times, want 1: %q", got, stdout.String())
			}
		})
	}
}

func TestOptionsMapping_Timeout(t *testing.T) {
	tests := []struct {
		name     string
		timeout  int
		tomlLine string
		want     int
	}{
		{name: "zero with TOML unset", timeout: 0, want: 120},
		{name: "zero with TOML 7", timeout: 0, tomlLine: "timeout = 7\n", want: 7},
		{name: "explicit 9 with TOML 7", timeout: 9, tomlLine: "timeout = 7\n", want: 9},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			setupTestEnv(t, optionsMappingAnthropic, "test-agent", optionsMappingAgent+tt.tomlLine)
			stdout, stderr := newMockStdoutStderr()
			result, err := Run(context.Background(), Options{
				AgentName: "test-agent",
				Timeout:   tt.timeout,
				DryRun:    true,
				Stdin:     strings.NewReader(""),
				Stdout:    stdout,
				Stderr:    stderr,
			})
			if err != nil {
				t.Fatalf("Run() error = %v", err)
			}
			if result.DryRunInfo == nil {
				t.Fatal("DryRunInfo = nil, want dry-run information")
			}
			if result.DryRunInfo.Timeout != tt.want {
				t.Errorf("DryRunInfo.Timeout = %d, want %d", result.DryRunInfo.Timeout, tt.want)
			}
		})
	}
}

func TestOptionsMapping_NilWriters(t *testing.T) {
	setupTestEnv(t, optionsMappingAnthropic, "test-agent", optionsMappingAgent)
	result, err := Run(context.Background(), Options{
		AgentName: "test-agent",
		DryRun:    true,
		Stdin:     strings.NewReader(""),
	})
	if err != nil {
		t.Fatalf("Run() error = %v", err)
	}
	if result == nil || !result.DryRun {
		t.Fatalf("Run() result = %+v, want a dry-run result", result)
	}
}
