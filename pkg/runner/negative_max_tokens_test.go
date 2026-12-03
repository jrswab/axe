package runner

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/jrswab/axe/internal/testutil"
)

// TestRun_NegativeMaxTokensConfigError pins that a negative MaxTokens is a
// ConfigError before any request (R8): on the single-shot path, on the
// tool-using path (which panicked before) and in a dry run.
func TestRun_NegativeMaxTokensConfigError(t *testing.T) {
	tests := []struct {
		name   string
		toml   string
		dryRun bool
	}{
		{name: "single-shot"},
		{name: "tool-using", toml: "tools = [\"read_file\"]\n"},
		{name: "dry run", dryRun: true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			setupTestEnv(t, "", "neg", "name = \"neg\"\nmodel = \"anthropic/claude-sonnet-4-20250514\"\n"+tc.toml)
			mock := testutil.NewMockLLMServer(t, []testutil.MockLLMResponse{testutil.AnthropicResponseWithTokens("hello", 3, 4)})
			t.Setenv("ANTHROPIC_API_KEY", "k")
			t.Setenv("AXE_ANTHROPIC_BASE_URL", mock.URL())
			maxTokens := -1
			var stdout, stderr bytes.Buffer

			result, err := Run(context.Background(), Options{
				AgentName: "neg",
				Prompt:    "hi",
				Stdin:     strings.NewReader(""),
				Stdout:    &stdout,
				Stderr:    &stderr,
				MaxTokens: &maxTokens,
				DryRun:    tc.dryRun,
			})

			if got := mock.RequestCount(); got != 0 {
				t.Errorf("RequestCount = %d, want 0", got)
			}
			if got := stdout.String(); got != "" {
				t.Errorf("stdout = %q, want empty", got)
			}
			if strings.Contains(stderr.String(), "budget exceeded:") {
				t.Errorf("stderr = %q, want no budget exceeded line", stderr.String())
			}
			if result != nil {
				t.Errorf("Result = %+v, want nil", result)
			}
			if !IsConfigError(err) {
				t.Fatalf("err = %T %v, want *ConfigError", err, err)
			}
			if want := "Options.MaxTokens must be non-negative, got -1"; err.Error() != want {
				t.Errorf("err = %q, want %q", err.Error(), want)
			}
			if inner := errors.Unwrap(err); inner != nil {
				t.Errorf("errors.Unwrap(err) = %v, want nil", inner)
			}
		})
	}
}
