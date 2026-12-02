// @anchor:stderr-serialization:integration [test]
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
// RED (before the fix): against a fresh git archive of 207e66f (the commit
// before the run-scoped wrapper), copy this exact test over the archive's
// internal/agentrun/stderr_serialization_test.go, confirm the copied file's
// SHA256 matches the worktree's, then run
// GORACE=halt_on_error=1 go test -race -count=1 -timeout=30s -run
// '^TestRun_SerializesSiblingStderr$' ./internal/agentrun. The first race
// report must show both failureResult write stacks from the two sibling
// goroutines, and the test must reject early rather than pass. The racy buffer
// is never read by the test; the two-record comparison runs only in GREEN,
// after Run returns. Bounded retries on a clean timing miss only, never on a
// fixture error. The worktree is not touched.
// GREEN (after the fix, in the worktree): after Run returns, the complete
// ordered stderr transcript is compared byte for byte, allowing only the
// reversed order of the two adjacent exact failure lines and normalizing only
// the Duration line and the unique generated component of the single
// artifacts-preserved record.
func TestRun_SerializesSiblingStderr(t *testing.T) {
	tmpDir := setupTestEnv(t,
		"[providers.anthropic]\napi_key = \"fake-key\"\n",
		"p",
		"name = \"p\"\n"+nestedResultModel+"system_prompt = \"SYS-p\"\n"+
			"sub_agents = [\"a\", \"b\"]\n"+
			"[sub_agents_config]\nparallel = true\n"+
			"[artifacts]\nenabled = true\n",
	)
	agentsDir := tmpDir + "/axe/agents"
	cacheDir := tmpDir + "/cache"
	t.Setenv("XDG_CACHE_HOME", cacheDir)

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
		AgentName:     "p",
		Prompt:        "prompt",
		Stdin:         strings.NewReader(""),
		Stderr:        &buf,
		Verbose:       true,
		Construct:     constructing(fake),
		Workdir:       tmpDir,
		AgentsDirs:    []string{agentsDir},
		KeepArtifacts: true,
	})

	if outcome.Cause != CauseOK {
		t.Fatalf("Cause = %q, want ok (err %v)", outcome.Cause, outcome.Err)
	}

	wantA := `[sub-agent] "bad-a" failed (cause: config): agent "bad-a" is not in this agent's sub_agents list` + "\n"
	wantB := `[sub-agent] "bad-b" failed (cause: config): agent "bad-b" is not in this agent's sub_agents list` + "\n"

	durationRe := regexp.MustCompile(`^Duration: [0-9]+ms$`)
	artifactsRe := regexp.MustCompile(`^artifacts preserved: ` + regexp.QuoteMeta(cacheDir+"/axe/artifacts/") + `[0-9]{8}T[0-9]{6}-[0-9a-f]{6}$`)

	// Split into newline-terminated records; every record must end in \n.
	raw := strings.SplitAfter(buf.String(), "\n")
	if raw[len(raw)-1] == "" {
		raw = raw[:len(raw)-1] // trailing-newline artifact
	}
	for i, line := range raw {
		if line == "" {
			t.Errorf("blank line at position %d (missing newline or double newline)", i)
			continue
		}
		if !strings.HasSuffix(line, "\n") {
			t.Errorf("non-newline-terminated record %q (missing final record newline)", line)
		}
	}

	// Early allowlist: no line may be a Calling line.
	for _, line := range raw {
		if strings.Contains(line, "Calling ") {
			t.Fatalf("unexpected Calling line in stderr: %q", line)
		}
	}

	// Normalize only the Duration line and the artifacts-preserved line's
	// unique generated component; pin everything else verbatim.
	normalized := make([]string, len(raw))
	failIdx := []int{}
	for i, line := range raw {
		body := strings.TrimSuffix(line, "\n")
		switch {
		case line == wantA || line == wantB:
			normalized[i] = "__FAILURE__"
			failIdx = append(failIdx, i)
		case durationRe.MatchString(body):
			normalized[i] = "Duration: <ms>"
		case artifactsRe.MatchString(body):
			normalized[i] = "artifacts preserved: <dir>"
		default:
			normalized[i] = body
		}
	}

	if len(failIdx) != 2 || failIdx[1] != failIdx[0]+1 {
		t.Errorf("expected exactly two adjacent failure records, got %d at %v in %q", len(failIdx), failIdx, buf.String())
	}

	want := []string{
		"Model:    anthropic/claude-sonnet-4-20250514",
		"Workdir:  " + tmpDir,
		"Skill:    (none)",
		"Files:    0 file(s)",
		"Prompt:   flag",
		"Timeout:  120s",
		"Params:   temperature=0, max_tokens=0",
		"[turn 1] Sending request (1 messages, 0 tool calls pending)",
		"[turn 1] Received response: tool_use (2 tool calls)",
		"__FAILURE__",
		"__FAILURE__",
		"[turn 2] Sending request (3 messages, 2 tool calls pending)",
		"[turn 2] Received response: end_turn (0 tool calls)",
		"Duration: <ms>",
		"Tokens:   0 input, 0 output (cumulative)",
		"Stop:     end_turn",
		"artifacts preserved: <dir>",
	}
	if len(normalized) != len(want) {
		t.Fatalf("stderr transcript has %d records, want %d: %q", len(normalized), len(want), buf.String())
	}
	for i := range want {
		if want[i] == "__FAILURE__" {
			continue
		}
		if normalized[i] != want[i] {
			t.Errorf("record %d = %q, want %q", i, normalized[i], want[i])
		}
	}
	if len(failIdx) == 2 {
		gotFail := []string{raw[failIdx[0]], raw[failIdx[1]]}
		if (gotFail[0] != wantA && gotFail[0] != wantB) || (gotFail[1] != wantA && gotFail[1] != wantB) || gotFail[0] == gotFail[1] {
			t.Errorf("failure records = %q, want exactly one of each", gotFail)
		}
	}
}
