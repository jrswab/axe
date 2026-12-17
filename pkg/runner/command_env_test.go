package runner

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jrswab/axe/internal/provider"
	"github.com/jrswab/axe/internal/testutil"
)

// commandEnvPairs are the keys an embedding program needs for a credential
// proxy: proxy URLs, git config, gh settings, CA bundles and a no-proxy list.
func commandEnvPairs() []string {
	return []string{
		"HTTPS_PROXY=http://proxy.example:8443",
		"https_proxy=http://proxy.example:8443",
		"GIT_CONFIG_COUNT=2",
		"GIT_CONFIG_KEY_0=url.https://proxy.example/.insteadOf",
		"GIT_CONFIG_VALUE_0=https://github.com/",
		"GIT_CONFIG_KEY_1=http.https://proxy.example/.extraHeader",
		"GIT_CONFIG_VALUE_1=Authorization: Bearer tok=en@value/with:chars",
		"GH_HOST=proxy.example",
		"GH_ENTERPRISE_TOKEN=ghp_secret-sentinel-123",
		"GH_PROMPT_DISABLED=1",
		"SSL_CERT_FILE=/certs/ca.pem",
		"GIT_SSL_CAINFO=/certs/ca.pem",
		"REQUESTS_CA_BUNDLE=/certs/ca.pem",
		"PIP_CERT=/certs/ca.pem",
		"NODE_EXTRA_CA_CERTS=/certs/ca.pem",
		"NO_PROXY=localhost,127.0.0.1",
	}
}

func TestCommandEnv_ReachesRunCommand(t *testing.T) {
	mock := testutil.NewMockLLMServer(t, []testutil.MockLLMResponse{
		testutil.AnthropicToolUseResponse("reading env", []testutil.MockToolCall{
			{ID: "tool_1", Name: "run_command", Input: map[string]string{"command": "env"}},
		}),
		testutil.AnthropicResponse("Done"),
	})
	setupTestEnv(t, "[providers.anthropic]\napi_key = \"fake-key\"\n", "test-agent", `name = "test-agent"
model = "anthropic/claude-sonnet-4-20250514"
tools = ["run_command"]
`)
	t.Setenv("AXE_ANTHROPIC_BASE_URL", mock.URL())
	workdir := t.TempDir()
	stdout, stderr := newMockStdoutStderr()

	result, err := Run(context.Background(), Options{
		AgentName:  "test-agent",
		Workdir:    workdir,
		Stdin:      strings.NewReader(""),
		Stdout:     stdout,
		Stderr:     stderr,
		CommandEnv: commandEnvPairs(),
	})
	if err != nil {
		t.Fatalf("Run() error = %v", err)
	}
	if result.ToolCalls != 1 {
		t.Fatalf("ToolCalls = %d, want 1", result.ToolCalls)
	}
	if mock.RequestCount() != 2 {
		t.Fatalf("RequestCount = %d, want 2", mock.RequestCount())
	}

	// The second request carries the run_command result, which is env output.
	body := mock.Requests[1].Body
	for _, pair := range commandEnvPairs() {
		if !strings.Contains(body, pair) {
			t.Errorf("run_command environment missing %q", pair)
		}
	}
	for _, want := range []string{"HOME=" + workdir, "TMPDIR=" + workdir} {
		if !strings.Contains(body, want) {
			t.Errorf("run_command environment missing sandbox value %q", want)
		}
	}
}

func TestCommandEnv_SubAgentDoesNotInherit(t *testing.T) {
	prov := &seamProvider{replies: []seamReply{
		// Parent: read env, then delegate to the child.
		toolReply("reading env", provider.ToolCall{ID: "parent_tool_1", Name: "run_command", Arguments: map[string]string{"command": "env"}}),
		toolReply("delegating", provider.ToolCall{ID: "parent_tool_2", Name: "call_agent", Arguments: map[string]string{
			"agent": "child-agent", "task": "read your environment",
		}}),
		// Child: read env, then finish.
		toolReply("reading env", provider.ToolCall{ID: "child_tool_1", Name: "run_command", Arguments: map[string]string{"command": "env"}}),
		textReply("child done"),
		// Parent: finish.
		textReply("parent done"),
	}}
	tmpDir := setupTestEnv(t, "[providers.anthropic]\napi_key = \"fake-key\"\n", "parent-agent", `name = "parent-agent"
model = "anthropic/claude-sonnet-4-20250514"
tools = ["run_command"]
sub_agents = ["child-agent"]
`)
	childTOML := `name = "child-agent"
model = "anthropic/claude-sonnet-4-20250514"
tools = ["run_command"]
`
	if err := os.WriteFile(filepath.Join(tmpDir, "axe", "agents", "child-agent.toml"), []byte(childTOML), 0644); err != nil {
		t.Fatalf("failed to write child agent: %v", err)
	}
	stdout, stderr := newMockStdoutStderr()

	const sentinel = "secret-sentinel-123"
	if _, err := run(context.Background(), Options{
		AgentName:  "parent-agent",
		Workdir:    t.TempDir(),
		Stdin:      strings.NewReader(""),
		Stdout:     stdout,
		Stderr:     stderr,
		CommandEnv: []string{"GH_ENTERPRISE_TOKEN=" + sentinel},
	}, nestedSeam(t, prov)); err != nil {
		t.Fatalf("run() error = %v", err)
	}
	requests := prov.Requests()
	if got := len(requests); got != 5 {
		t.Fatalf("provider requests = %d, want 5", got)
	}

	// Request 2 carries the parent's env output; request 4 the child's.
	if !strings.Contains(toolResultText(requests[1]), "GH_ENTERPRISE_TOKEN="+sentinel) {
		t.Error("parent run_command environment missing CommandEnv entry")
	}
	// The isolation check is only meaningful if the child's command ran and
	// printed its sandbox environment.
	childResult, ok := toolResultFor(requests[3], "child_tool_1")
	if !ok {
		t.Fatal("request 4 carries no result for child_tool_1")
	}
	if childResult.IsError {
		t.Fatalf("child run_command failed: %s", childResult.Content)
	}
	if !strings.Contains(childResult.Content, "TMPDIR=") {
		t.Fatalf("child run_command output lacks the sandbox TMPDIR entry: %q", childResult.Content)
	}
	if strings.Contains(childResult.Content, sentinel) {
		t.Error("child run_command environment inherited the parent's CommandEnv")
	}
}

// toolResultFor returns the tool result for callID recorded in a request.
func toolResultFor(req provider.Request, callID string) (provider.ToolResult, bool) {
	for _, m := range req.Messages {
		for _, r := range m.ToolResults {
			if r.CallID == callID {
				return r, true
			}
		}
	}
	return provider.ToolResult{}, false
}
func TestCommandEnv_InvalidEntriesConfigError(t *testing.T) {
	const sentinel = "secret-sentinel-123"
	tests := []struct {
		name      string
		entry     string
		wantInMsg string
	}{
		{name: "no separator", entry: sentinel, wantInMsg: "no '=' separator"},
		{name: "empty key", entry: "=" + sentinel, wantInMsg: "empty key"},
		{name: "NUL in key", entry: "TO\x00KEN=" + sentinel, wantInMsg: "NUL"},
		{name: "NUL in value", entry: "GH_ENTERPRISE_TOKEN=abc\x00" + sentinel, wantInMsg: "NUL"},
		{name: "HOME reserved", entry: "HOME=" + sentinel, wantInMsg: `"HOME"`},
		{name: "TMPDIR reserved", entry: "TMPDIR=" + sentinel, wantInMsg: `"TMPDIR"`},
		{name: "PATH reserved", entry: "PATH=/custom/bin:" + sentinel, wantInMsg: `"PATH"`},
		{name: "LANG reserved", entry: "LANG=C." + sentinel, wantInMsg: `"LANG"`},
	}
	for _, tt := range tests {
		for _, mode := range []struct {
			name   string
			dryRun bool
		}{
			{name: "live"},
			{name: "dry", dryRun: true},
		} {
			t.Run(tt.name+"/"+mode.name, func(t *testing.T) {
				mock := testutil.NewMockLLMServer(t, []testutil.MockLLMResponse{
					testutil.AnthropicResponse("Done"),
				})
				setupTestEnv(t, "[providers.anthropic]\napi_key = \"fake-key\"\n", "test-agent", `name = "test-agent"
model = "anthropic/claude-sonnet-4-20250514"
`)
				t.Setenv("AXE_ANTHROPIC_BASE_URL", mock.URL())
				stdout, stderr := newMockStdoutStderr()
				_, err := Run(context.Background(), Options{
					AgentName:  "test-agent",
					Workdir:    t.TempDir(),
					Stdin:      strings.NewReader(""),
					Stdout:     stdout,
					Stderr:     stderr,
					DryRun:     mode.dryRun,
					CommandEnv: []string{"GH_HOST=proxy.example", tt.entry},
				})
				if !IsConfigError(err) {
					t.Fatalf("Run() error = %v, want ConfigError for %q", err, tt.name)
				}
				msg := err.Error()
				if !strings.Contains(msg, "Options.CommandEnv[1]") {
					t.Errorf("Run() error = %q, want Options.CommandEnv[1]", msg)
				}
				if !strings.Contains(msg, tt.wantInMsg) {
					t.Errorf("Run() error = %q, want %q", msg, tt.wantInMsg)
				}
				if strings.Contains(msg, sentinel) {
					t.Errorf("Run() error leaked a CommandEnv value: %q", msg)
				}
				if got := mock.RequestCount(); got != 0 {
					t.Errorf("LLM request count = %d, want 0 before validation", got)
				}
			})
		}
	}
}

func TestCommandEnv_ValuesNeverPrinted(t *testing.T) {
	const sentinel = "secret-sentinel-123"
	pairs := []string{"GH_ENTERPRISE_TOKEN=" + sentinel}

	t.Run("live verbose and json", func(t *testing.T) {
		mock := testutil.NewMockLLMServer(t, []testutil.MockLLMResponse{
			testutil.AnthropicToolUseResponse("running", []testutil.MockToolCall{
				// The command deliberately does not print the environment.
				{ID: "tool_1", Name: "run_command", Input: map[string]string{"command": "true"}},
			}),
			testutil.AnthropicResponse("Done"),
		})
		setupTestEnv(t, "[providers.anthropic]\napi_key = \"fake-key\"\n", "test-agent", `name = "test-agent"
model = "anthropic/claude-sonnet-4-20250514"
tools = ["run_command"]
`)
		t.Setenv("AXE_ANTHROPIC_BASE_URL", mock.URL())
		stdout, stderr := newMockStdoutStderr()
		if _, err := Run(context.Background(), Options{
			AgentName:  "test-agent",
			Workdir:    t.TempDir(),
			Stdin:      strings.NewReader(""),
			Stdout:     stdout,
			Stderr:     stderr,
			Verbose:    true,
			JSON:       true,
			CommandEnv: pairs,
		}); err != nil {
			t.Fatalf("Run() error = %v", err)
		}
		for label, output := range map[string]string{"stdout": stdout.String(), "stderr": stderr.String()} {
			if strings.Contains(output, sentinel) {
				t.Errorf("%s leaked a CommandEnv value: %q", label, output)
			}
		}
	})

	t.Run("dry run", func(t *testing.T) {
		setupTestEnv(t, "[providers.anthropic]\napi_key = \"fake-key\"\n", "test-agent", `name = "test-agent"
model = "anthropic/claude-sonnet-4-20250514"
`)
		stdout, stderr := newMockStdoutStderr()
		result, err := Run(context.Background(), Options{
			AgentName:  "test-agent",
			Workdir:    t.TempDir(),
			Stdin:      strings.NewReader(""),
			Stdout:     stdout,
			Stderr:     stderr,
			DryRun:     true,
			Verbose:    true,
			CommandEnv: pairs,
		})
		if err != nil {
			t.Fatalf("Run() error = %v", err)
		}
		data, err := json.Marshal(result)
		if err != nil {
			t.Fatalf("json.Marshal(result) error = %v", err)
		}
		for label, output := range map[string]string{
			"stdout": stdout.String(),
			"stderr": stderr.String(),
			"result": string(data),
		} {
			if strings.Contains(output, sentinel) {
				t.Errorf("%s leaked a CommandEnv value: %q", label, output)
			}
		}
	})
}

func TestValidateCommandEnv_AcceptsExpectedKeys(t *testing.T) {
	if err := validateCommandEnv(commandEnvPairs()); err != nil {
		t.Fatalf("validateCommandEnv() error = %v", err)
	}
	// Values may contain '='; only the key is split off at the first '='.
	if err := validateCommandEnv([]string{"GH_ENTERPRISE_TOKEN=abc=def"}); err != nil {
		t.Errorf("validateCommandEnv() rejected a value containing '=': %v", err)
	}
	for _, pairs := range [][]string{nil, {}} {
		if err := validateCommandEnv(pairs); err != nil {
			t.Errorf("validateCommandEnv(%v) error = %v", pairs, err)
		}
	}
}
