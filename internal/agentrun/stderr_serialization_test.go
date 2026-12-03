// @anchor:agentrun:integration Concurrent sibling rejection writes serialize through the shared top-level stderr.
package agentrun

import (
	"bytes"
	"context"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/jrswab/axe/internal/provider"
	"github.com/jrswab/axe/internal/tool"
)

// TestRun_SerializesSiblingStderr proves concurrent rejection writes: two
// parallel sibling call_agent calls rejected early under --verbose go through
// the same serialized stderr, and the ordered transcript is compared byte for
// byte, allowing only the reversed order of the two adjacent exact failure
// lines, the Duration millisecond value, and the unique generated component
// of the single artifacts-preserved record.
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
	artifactsRe := regexp.MustCompile(`^artifacts preserved: ` + regexp.QuoteMeta(filepath.Join(cacheDir, "axe", "artifacts")+string(filepath.Separator)) + `[0-9]{8}T[0-9]{6}-[0-9a-f]{6}$`)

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
		if strings.HasPrefix(line, "[sub-agent] Calling ") {
			t.Fatalf("unexpected Calling line in stderr: %q", line)
		}
	}

	// Index the two adjacent failure records; everything else is compared
	// byte for byte, with direct validation of the dynamic Duration and
	// artifacts-preserved records at their expected positions.
	failIdx := []int{}
	for i, line := range raw {
		if line == wantA || line == wantB {
			failIdx = append(failIdx, i)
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
	if len(raw) != len(want) {
		t.Fatalf("stderr transcript has %d records, want %d: %q", len(raw), len(want), buf.String())
	}
	for i := range want {
		if want[i] == "__FAILURE__" {
			continue
		}
		body := strings.TrimSuffix(raw[i], "\n")
		if want[i] == "Duration: <ms>" {
			if !durationRe.MatchString(body) {
				t.Errorf("record %d = %q, want Duration: <ms> matching %q", i, raw[i], durationRe)
			}
			continue
		}
		if want[i] == "artifacts preserved: <dir>" {
			if !artifactsRe.MatchString(body) {
				t.Errorf("record %d = %q, want artifacts preserved record matching %q", i, raw[i], artifactsRe)
			}
			continue
		}
		if body != want[i] {
			t.Errorf("record %d = %q, want %q", i, raw[i], want[i]+"\n")
		}
	}
	if len(failIdx) == 2 {
		gotFail := []string{raw[failIdx[0]], raw[failIdx[1]]}
		if (gotFail[0] != wantA && gotFail[0] != wantB) || (gotFail[1] != wantA && gotFail[1] != wantB) || gotFail[0] == gotFail[1] {
			t.Errorf("failure records = %q, want exactly one of each", gotFail)
		}
	}
}
