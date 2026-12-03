package agentrun

import (
	"bytes"
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/jrswab/axe/internal/config"
	"github.com/jrswab/axe/internal/provider"
	"github.com/jrswab/axe/internal/testutil"
)

// TestCallAgent_VerboseFailureDiagnostic pins R7/T6.1 (D10) at the CallAgent
// seam: under --verbose with a non-nil stderr, each non-ok result prints
// exactly one failure diagnostic,
// `[sub-agent] <name> failed (cause: <cause>): <detail>`, with no completion
// diagnostic, no partial text and no `Calling` line for rejections. A
// rejection without a `Calling` line, a multiline runtime detail that still
// produces one diagnostic, a preserved prior `Calling` line, an ok result
// printing only `completed in`, a nil stderr and a ceiling whose content
// carries a Partial result block each pin one behavior.
func TestCallAgent_VerboseFailureDiagnostic(t *testing.T) {
	t.Run("bad-argument rejection, no Calling line", func(t *testing.T) {
		var stderr bytes.Buffer
		result := CallAgent(context.Background(), provider.ToolCall{
			ID:        "v-1",
			Name:      "call_agent",
			Arguments: map[string]string{"agent": "", "task": ""},
		}, Parent{
			AllowedAgents: []string{"h"},
			MaxDepth:      3,
			GlobalConfig:  &config.GlobalConfig{},
			Verbose:       true,
			Stderr:        &stderr,
		})

		if !result.IsError {
			t.Errorf("IsError = false, want true")
		}
		want := `[sub-agent] "" failed (cause: config): "agent" argument is required` + "\n"
		if got := stderr.String(); got != want {
			t.Errorf("stderr = %q, want exactly %q (one diagnostic, no Calling line)", got, want)
		}
	})

	t.Run("rejection with prior emission never happens; provider failure keeps Calling", func(t *testing.T) {
		agentsDir := setupToolTestAgentsDir(t)
		writeToolTestAgent(t, agentsDir, "h", "name = \"h\"\n"+nestedResultModel)
		mock := testutil.NewMockLLMServer(t, []testutil.MockLLMResponse{
			testutil.AnthropicErrorResponse(http.StatusInternalServerError, "api_error", "boom\nline two"),
		})
		t.Setenv("ANTHROPIC_API_KEY", "k")
		t.Setenv("AXE_ANTHROPIC_BASE_URL", mock.URL())

		var stderr bytes.Buffer
		result := CallAgent(context.Background(), nestedCall("h"), Parent{
			AllowedAgents: []string{"h"},
			MaxDepth:      3,
			GlobalConfig:  &config.GlobalConfig{},
			Verbose:       true,
			Stderr:        &stderr,
		})

		if !result.IsError {
			t.Errorf("IsError = false, want true")
		}
		out := stderr.String()
		if !strings.Contains(out, "[sub-agent] Calling \"h\"") {
			t.Errorf("stderr = %q, want the prior Calling diagnostic preserved", out)
		}
		if got := strings.Count(out, "[sub-agent] \"h\" failed (cause:"); got != 1 {
			t.Errorf("failed diagnostics = %d, want 1 (stderr %q)", got, out)
		}
		if !strings.Contains(out, "boom\nline two") {
			t.Errorf("stderr = %q, want the multiline detail preserved with newlines", out)
		}
		if strings.Contains(out, "completed in") {
			t.Errorf("stderr = %q, want no completion diagnostic for a failed call", out)
		}
	})

	t.Run("ok prints only completed in", func(t *testing.T) {
		agentsDir := setupToolTestAgentsDir(t)
		writeToolTestAgent(t, agentsDir, "h", "name = \"h\"\n"+nestedResultModel)
		mock := testutil.NewMockLLMServer(t, []testutil.MockLLMResponse{testutil.AnthropicResponse("Done")})
		t.Setenv("ANTHROPIC_API_KEY", "k")
		t.Setenv("AXE_ANTHROPIC_BASE_URL", mock.URL())

		var stderr bytes.Buffer
		result := CallAgent(context.Background(), nestedCall("h"), Parent{
			AllowedAgents: []string{"h"},
			MaxDepth:      3,
			GlobalConfig:  &config.GlobalConfig{},
			Verbose:       true,
			Stderr:        &stderr,
		})

		if result.IsError {
			t.Errorf("IsError = true, want false (content %q)", result.Content)
		}
		out := stderr.String()
		if !strings.Contains(out, "completed in") {
			t.Errorf("stderr = %q, want a completed in diagnostic", out)
		}
		if strings.Contains(out, "failed (cause:") {
			t.Errorf("stderr = %q, want no failure diagnostic for an ok result", out)
		}
	})

	t.Run("nil stderr prints nothing and does not panic", func(t *testing.T) {
		agentsDir := setupToolTestAgentsDir(t)
		writeToolTestAgent(t, agentsDir, "h", "name = \"h\"\nmodel = \"/\"\n")
		t.Setenv("ANTHROPIC_API_KEY", "k")

		var result provider.ToolResult
		func() {
			defer func() {
				if r := recover(); r != nil {
					t.Errorf("CallAgent panicked with nil Stderr: %v", r)
				}
			}()
			result = CallAgent(context.Background(), nestedCall("h"), Parent{
				AllowedAgents: []string{"h"},
				MaxDepth:      3,
				GlobalConfig:  &config.GlobalConfig{},
				Verbose:       true,
				Stderr:        nil,
			})
		}()
		if !result.IsError {
			t.Errorf("IsError = false, want true")
		}
	})

	t.Run("ceiling diagnostic carries no Partial text", func(t *testing.T) {
		agentsDir := setupToolTestAgentsDir(t)
		t.Setenv("ANTHROPIC_API_KEY", "k")
		writeToolTestAgent(t, agentsDir, "h", "name = \"h\"\n"+nestedResultModel+"tools = [\"run_command\"]\n")

		dp := &deadlineInlineProvider{}
		ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
		t.Cleanup(cancel)

		var stderr bytes.Buffer
		result := CallAgent(ctx, nestedCall("h"), Parent{
			AllowedAgents: []string{"h"},
			MaxDepth:      3,
			GlobalConfig:  &config.GlobalConfig{},
			Construct:     constructing(dp),
			Verbose:       true,
			Stderr:        &stderr,
		})

		if !result.IsError {
			t.Errorf("IsError = false, want true (content %q)", result.Content)
		}
		if !strings.Contains(result.Content, "Partial result:\nfirst response") {
			t.Errorf("Content = %q, want the Partial result block", result.Content)
		}
		out := stderr.String()
		if got := strings.Count(out, "[sub-agent] \"h\" failed (cause: ceiling): "); got != 1 {
			t.Errorf("failed diagnostics = %d, want 1 (stderr %q)", got, out)
		}
		if strings.Contains(out, "first response") {
			t.Errorf("stderr = %q, want no partial text in the diagnostic", out)
		}
		if strings.Contains(out, "completed in") {
			t.Errorf("stderr = %q, want no completion diagnostic for a failed call", out)
		}
	})
}
