package runner

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jrswab/axe/internal/testutil"
)

// TestRun_NestedBudgetCeiling_JSONProjections pins the R4 acceptance: one
// bounded fixture (tool output well under the 1024-byte truncation threshold)
// drives a sub-agent whose own budget stops it after a response, and the
// exact ceiling line with its verbatim partial text appears with
// is_error: true in BOTH emitted JSON projections:
// tool_call_details[].output and messages[].tool_results[].content.
// Nested-only: the run produces no runner error.
func TestRun_NestedBudgetCeiling_JSONProjections(t *testing.T) {
	mock := testutil.NewMockLLMServer(t, []testutil.MockLLMResponse{
		// Request 1: parent offers call_agent and delegates to the child.
		testutil.AnthropicToolUseResponse("Delegating", []testutil.MockToolCall{
			{ID: "ca-1", Name: "call_agent", Input: map[string]string{
				"agent": "child",
				"task":  "T",
			}},
		}),
		// Request 2: child responds with a tool call that spends its budget.
		testutil.AnthropicToolUseResponse("reading", []testutil.MockToolCall{
			{ID: "ld-1", Name: "list_directory", Input: map[string]string{"path": "."}},
		}),
		// Request 3: parent returns its final text.
		testutil.AnthropicResponse("Parent done"),
	})

	tmpDir := setupTestEnv(t,
		`[providers.anthropic]
api_key = "fake-key"
`,
		"parent",
		`name = "parent"
model = "anthropic/claude-sonnet-4-20250514"
sub_agents = ["child"]
`,
	)
	childPath := filepath.Join(tmpDir, "axe", "agents", "child.toml")
	childTOML := `name = "child"
model = "anthropic/claude-sonnet-4-20250514"
tools = ["list_directory"]
[budget]
max_tokens = 1
`
	if err := os.WriteFile(childPath, []byte(childTOML), 0644); err != nil {
		t.Fatalf("failed to write child agent: %v", err)
	}
	t.Setenv("AXE_ANTHROPIC_BASE_URL", mock.URL())

	stdout, stderr := newMockStdoutStderr()
	result, err := Run(context.Background(), Options{
		AgentName: "parent",
		Stdout:    stdout,
		Stderr:    stderr,
		JSON:      true,
		Messages: []Message{
			{Role: "user", Content: "seed"},
		},
	})
	if err != nil {
		t.Fatalf("Run() error = %v (nested path produces no runner error)", err)
	}
	if result.Content != "Parent done" {
		t.Errorf("Content = %q, want %q", result.Content, "Parent done")
	}
	if got := mock.RequestCount(); got != 3 {
		t.Fatalf("RequestCount = %d, want 3", got)
	}

	wantContent := "Error: sub-agent \"child\" failed (cause: ceiling) - budget exceeded. Retrying will not succeed; proceed without this result.\nPartial result:\nreading"

	var output struct {
		ToolCallDetails []struct {
			Name    string `json:"name"`
			Output  string `json:"output"`
			IsError bool   `json:"is_error"`
		} `json:"tool_call_details"`
		Messages []struct {
			Role        string `json:"role"`
			ToolResults []struct {
				CallID  string `json:"call_id"`
				Content string `json:"content"`
				IsError bool   `json:"is_error"`
			} `json:"tool_results"`
		} `json:"messages"`
	}
	if err := json.Unmarshal(stdout.Bytes(), &output); err != nil {
		t.Fatalf("stdout is not valid JSON: %v\n%s", err, stdout.String())
	}

	// tool_call_details[].output projection.
	if len(output.ToolCallDetails) != 1 {
		t.Fatalf("tool_call_details = %+v, want exactly 1 entry", output.ToolCallDetails)
	}
	if output.ToolCallDetails[0].Name != "call_agent" || output.ToolCallDetails[0].Output != wantContent || !output.ToolCallDetails[0].IsError {
		t.Errorf("tool_call_details[0] = %+v, want {call_agent, IsError: true, Output: %q}", output.ToolCallDetails[0], wantContent)
	}

	// messages[].tool_results[].content projection. The matching tool message
	// is the one carrying the ca-1 result.
	found := false
	for _, m := range output.Messages {
		for _, tr := range m.ToolResults {
			if tr.CallID == "ca-1" {
				found = true
				if tr.Content != wantContent {
					t.Errorf("tool result content = %q, want %q", tr.Content, wantContent)
				}
				if !tr.IsError {
					t.Errorf("tool result is_error = false, want true")
				}
			}
		}
	}
	if !found {
		t.Errorf("no messages[].tool_results[] entry carries ca-1: %+v", output.Messages)
	}

	// Bounded: every emitted tool output stays under the 1024-byte
	// truncation threshold, so nothing is truncated.
	for _, d := range output.ToolCallDetails {
		if len(d.Output) > 1024 {
			t.Errorf("tool_call_details output = %d bytes, want under the 1024-byte threshold", len(d.Output))
		}
	}
	for _, m := range output.Messages {
		for _, tr := range m.ToolResults {
			if len(tr.Content) > 1024 {
				t.Errorf("tool result content = %d bytes, want under the 1024-byte threshold", len(tr.Content))
			}
		}
	}
	t.Logf("bounded fixture stdout size = %d bytes", stdout.Len())
	if !strings.Contains(stdout.String(), "Partial result:") {
		t.Errorf("stdout does not carry the partial text: %s", stdout.String())
	}
}
