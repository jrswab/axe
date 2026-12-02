package agentrun

import (
	"bytes"
	"context"
	"regexp"
	"strings"
	"testing"

	"github.com/jrswab/axe/internal/provider"
	"github.com/jrswab/axe/internal/tool"
)

// TestRun_SerializesSiblingStderr is the milestone 007 R2/S1 proof: a real
// started top-level Run with two parallel sibling call_agent calls rejected
// under --verbose through the existing 005 verbose-rejection path
// (nested.go step 4, failureResult at nested.go:386-396). The two siblings run
// in goroutines via dispatch.go:168-185, so their failure-diagnostic writes to
// the shared buffer are genuinely concurrent.
//
// The rejection is early: neither nested run starts, so no child provider is
// ever consulted. The fake installed for Spec.Construct serves only the
// parent, which answers the first request with the two ordered call_agent
// tool calls (bad-a, bad-b) and the second request — after the two ordered
// tool results return — with end_turn.
//
// RED (before the fix): -race reports both failure-record write stacks; the
// racy buffer is NOT used for the two-record comparison.
// GREEN (after the fix): after Run returns, all known non-failure records are
// accounted for and every remaining byte is exactly the two complete
// newline-terminated single-line config-rejection diagnostics, once each, in
// either order.
func TestRun_SerializesSiblingStderr(t *testing.T) {
	setupTestEnv(t,
		"[providers.anthropic]\napi_key = \"fake-key\"\n",
		"p",
		"name = \"p\"\n"+nestedResultModel+"system_prompt = \"SYS-p\"\n"+
			"sub_agents = [\"a\", \"b\"]\n"+
			"[sub_agents_config]\nparallel = true\n",
	)

	var buf bytes.Buffer
	fake := &funcProvider{fn: func(req *provider.Request) (*provider.Response, error) {
		if len(req.Messages) == 1 {
			return &provider.Response{StopReason: "tool_use", ToolCalls: []provider.ToolCall{
				{ID: "ca-bad-a", Name: tool.CallAgentToolName, Arguments: map[string]string{"agent": "bad-a", "task": "task-a"}},
				{ID: "ca-bad-b", Name: tool.CallAgentToolName, Arguments: map[string]string{"agent": "bad-b", "task": "task-b"}},
			}}, nil
		}
		return &provider.Response{Content: "parent done", StopReason: "end_turn"}, nil
	}}

	outcome := Run(context.Background(), Spec{
		AgentName: "p",
		Prompt:    "prompt",
		Stdin:     strings.NewReader(""),
		Stderr:    &buf,
		Verbose:   true,
		Construct: constructing(fake),
	})

	if outcome.Cause != CauseOK {
		t.Fatalf("Cause = %q, want ok (err %v)", outcome.Cause, outcome.Err)
	}

	wantA := `[sub-agent] "bad-a" failed (cause: config): agent "bad-a" is not in this agent's sub_agents list` + "\n"
	wantB := `[sub-agent] "bad-b" failed (cause: config): agent "bad-b" is not in this agent's sub_agents list` + "\n"
	lineA := strings.TrimSuffix(wantA, "\n")
	lineB := strings.TrimSuffix(wantB, "\n")

	// Known non-failure records are pinned exactly, except the two volatile
	// fields: the absolute workdir (checkout-dependent) and the duration (ms).
	// Anything else — including extra or damaged sub-agent output — is a
	// failure.
	knownExact := []string{
		"Model:    anthropic/claude-sonnet-4-20250514",
		"Skill:    (none)",
		"Files:    0 file(s)",
		"Prompt:   flag",
		"Timeout:  120s",
		"Params:   temperature=0, max_tokens=0",
		"[turn 1] Sending request (1 messages, 0 tool calls pending)",
		"[turn 1] Received response: tool_use (2 tool calls)",
		"[turn 2] Sending request (3 messages, 2 tool calls pending)",
		"[turn 2] Received response: end_turn (0 tool calls)",
		"Tokens:   0 input, 0 output (cumulative)",
		"Stop:     end_turn",
	}
	knownVolatile := []*regexp.Regexp{
		regexp.MustCompile(`^Workdir:  .+$`),
		regexp.MustCompile(`^Duration: [0-9]+ms$`),
	}
	isKnown := func(line string) bool {
		for _, known := range knownExact {
			if line == known {
				return true
			}
		}
		for _, re := range knownVolatile {
			if re.MatchString(line) {
				return true
			}
		}
		return false
	}

	var remaining []string
	chunks := strings.SplitAfter(buf.String(), "\n")
	for i, chunk := range chunks {
		if chunk == "" {
			if i == len(chunks)-1 {
				continue // trailing-newline artifact
			}
			t.Errorf("blank line at position %d (missing newline or double newline)", i)
			continue
		}
		if !strings.HasSuffix(chunk, "\n") {
			t.Errorf("non-newline-terminated record %q (missing final record newline)", chunk)
			continue
		}
		line := strings.TrimSuffix(chunk, "\n")
		if line == lineA || line == lineB {
			remaining = append(remaining, chunk)
			continue
		}
		if !isKnown(line) {
			t.Errorf("unexpected stderr line %q", line)
		}
	}

	if len(remaining) != 2 ||
		(remaining[0] != wantA && remaining[0] != wantB) ||
		(remaining[1] != wantA && remaining[1] != wantB) ||
		remaining[0] == remaining[1] {
		t.Errorf("remaining stderr = %q, want exactly the two failure records once each, in either order", remaining)
	}
}
