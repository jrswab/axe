package runner

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/jrswab/axe/internal/testutil"
)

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
	opts := Options{
		AgentName: "test-agent",
		Workdir:   t.TempDir(),
		Stdin:     strings.NewReader(""),
		Stdout:    stdout,
		Stderr:    stderr,
		Tools:     []string{"write_file"},
	}
	if _, err := Run(context.Background(), opts); err != nil {
		t.Fatalf("Run() error = %v", err)
	}

	opts.DryRun = true
	result, err := Run(context.Background(), opts)
	if err != nil {
		t.Fatalf("dry Run() error = %v", err)
	}
	if result.DryRunInfo == nil {
		t.Fatal("dry Run() returned no DryRunInfo")
	}
	if !reflect.DeepEqual(result.DryRunInfo.Tools, []string{"write_file"}) {
		t.Errorf("dry-run Tools = %v, want [write_file]", result.DryRunInfo.Tools)
	}
}

func TestTools_UnknownNameConfigError(t *testing.T) {
	for _, tt := range []struct {
		name string
		tool string
	}{
		{name: "bogus", tool: "bogus"},
		{name: "empty", tool: ""},
		{name: "call_agent", tool: "call_agent"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			for _, mode := range []struct {
				name   string
				dryRun bool
			}{
				{name: "live"},
				{name: "dry", dryRun: true},
			} {
				t.Run(mode.name, func(t *testing.T) {
					mock := testutil.NewMockLLMServer(t, []testutil.MockLLMResponse{
						testutil.AnthropicResponse("Done"),
					})
					setupTestEnv(t, "[providers.anthropic]\napi_key = \"fake-key\"\n", "test-agent", `name = "test-agent"
model = "anthropic/claude-sonnet-4-20250514"
tools = []
`)
					t.Setenv("AXE_ANTHROPIC_BASE_URL", mock.URL())
					stdout, stderr := newMockStdoutStderr()
					_, err := Run(context.Background(), Options{
						AgentName: "test-agent",
						Workdir:   t.TempDir(),
						Stdin:     strings.NewReader(""),
						Stdout:    stdout,
						Stderr:    stderr,
						DryRun:    mode.dryRun,
						Tools:     []string{tt.tool},
					})
					if !IsConfigError(err) {
						t.Errorf("Run() error = %v, want ConfigError for Options.Tools[0] = %q", err, tt.tool)
					}
					if err != nil && !strings.Contains(err.Error(), "Options.Tools[0]") {
						t.Errorf("Run() error = %v, want Options.Tools[0] in message", err)
					}
					if got := mock.RequestCount(); got != 0 {
						t.Errorf("LLM request count = %d, want 0 before validation", got)
					}
				})
			}
		})
	}
}

func TestTools_SubAgentNotInherited(t *testing.T) {
	mock := testutil.NewMockLLMServer(t, []testutil.MockLLMResponse{
		testutil.AnthropicToolUseResponse("Delegating", []testutil.MockToolCall{
			{ID: "tool_1", Name: "call_agent", Input: map[string]string{"agent": "child-agent", "task": "say hello"}},
		}),
		testutil.AnthropicResponse("hello from child"),
		testutil.AnthropicResponse("done"),
	})
	tmpDir := setupTestEnv(t, "[providers.anthropic]\napi_key = \"fake-key\"\n", "parent-agent", `name = "parent-agent"
model = "anthropic/claude-sonnet-4-20250514"
tools = []
sub_agents = ["child-agent"]
`)
	childTOML := `name = "child-agent"
model = "anthropic/claude-sonnet-4-20250514"
tools = ["read_file"]
`
	if err := os.WriteFile(filepath.Join(tmpDir, "axe", "agents", "child-agent.toml"), []byte(childTOML), 0644); err != nil {
		t.Fatalf("failed to write child agent: %v", err)
	}
	t.Setenv("AXE_ANTHROPIC_BASE_URL", mock.URL())
	stdout, stderr := newMockStdoutStderr()
	_, err := Run(context.Background(), Options{
		AgentName: "parent-agent",
		Workdir:   t.TempDir(),
		Stdin:     strings.NewReader(""),
		Stdout:    stdout,
		Stderr:    stderr,
		Tools:     []string{"write_file"},
	})
	if err != nil {
		t.Fatalf("Run() error = %v", err)
	}
	if mock.RequestCount() != 3 {
		t.Fatalf("LLM request count = %d, want parent, child, parent", mock.RequestCount())
	}
	if !strings.Contains(mock.Requests[0].Body, `"write_file"`) {
		t.Error("parent request lacks option tool write_file")
	}
	if !strings.Contains(mock.Requests[1].Body, `"read_file"`) {
		t.Error("child request lacks its TOML tool read_file")
	}
	if strings.Contains(mock.Requests[1].Body, `"write_file"`) {
		t.Error("child request inherited the parent's option tool write_file")
	}
}
