package agentrun

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/jrswab/axe/internal/testutil"
)

func TestTools_EmptyListNoToolsKey(t *testing.T) {
	mock := testutil.NewMockLLMServer(t, []testutil.MockLLMResponse{
		testutil.AnthropicResponse("Done"),
	})
	setupTestEnv(t, "[providers.anthropic]\napi_key = \"fake-key\"\n", "test-agent", `name = "test-agent"
model = "anthropic/claude-sonnet-4-20250514"
tools = ["read_file"]
`)
	t.Setenv("AXE_ANTHROPIC_BASE_URL", mock.URL())
	stdout, stderr := newMockStdoutStderr()
	o := Run(context.Background(), Spec{
		AgentName:    "test-agent",
		Workdir:      t.TempDir(),
		Stdin:        strings.NewReader(""),
		StreamWriter: stdout,
		Stderr:       stderr,
		Tools:        []string{},
		Construct:    realAnthropic,
	})
	if o.Cause != CauseOK {
		t.Fatalf("Run() error = %v", o.Err)
	}
	if mock.RequestCount() != 1 {
		t.Fatalf("LLM request count = %d, want 1", mock.RequestCount())
	}
	var body map[string]json.RawMessage
	if err := json.Unmarshal([]byte(mock.Requests[0].Body), &body); err != nil {
		t.Fatalf("decode first request: %v", err)
	}
	if _, ok := body["tools"]; ok {
		t.Error("first request has tools key, want no tools key for empty Options.Tools")
	}
}
