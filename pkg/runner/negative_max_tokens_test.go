package runner

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"github.com/jrswab/axe/internal/testutil"
)

// TestRun_NegativeMaxTokensSingleShot pins today's top-level response to a
// negative MaxTokens on the single-shot path (D-AG8, probe 13): one request,
// the text on stdout, and a budget-exceeded error.
func TestRun_NegativeMaxTokensSingleShot(t *testing.T) {
	setupTestEnv(t, "", "neg", "name = \"neg\"\nmodel = \"anthropic/claude-sonnet-4-20250514\"\n")
	mock := testutil.NewMockLLMServer(t, []testutil.MockLLMResponse{testutil.AnthropicResponseWithTokens("hello", 3, 4)})
	t.Setenv("ANTHROPIC_API_KEY", "k")
	t.Setenv("AXE_ANTHROPIC_BASE_URL", mock.URL())
	maxTokens := -1
	var stdout, stderr bytes.Buffer

	_, err := Run(context.Background(), Options{
		AgentName: "neg",
		Prompt:    "hi",
		Stdin:     strings.NewReader(""),
		Stdout:    &stdout,
		Stderr:    &stderr,
		MaxTokens: &maxTokens,
	})

	if got := mock.RequestCount(); got != 1 {
		t.Errorf("RequestCount = %d, want 1", got)
	}
	if got := stdout.String(); got != "hello" {
		t.Errorf("stdout = %q, want %q", got, "hello")
	}
	if !IsBudgetExceededError(err) {
		t.Fatalf("err = %T %v, want *BudgetExceededError", err, err)
	}
	if want := "budget exceeded: used 7 of -1 tokens; increase --max-tokens or reduce prompt/tool output"; err.Error() != want {
		t.Errorf("err = %q, want %q", err.Error(), want)
	}
	if want := "budget exceeded: used 7 of -1 tokens\n"; stderr.String() != want {
		t.Errorf("stderr = %q, want %q", stderr.String(), want)
	}
}
