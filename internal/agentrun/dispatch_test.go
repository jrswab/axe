package agentrun

import (
	"context"
	"strconv"
	"strings"
	"testing"

	"github.com/jrswab/axe/internal/provider"
)

// overlapCommand touches mine, then polls every 0.1 s, up to polls times, for
// other and prints saw-<other> when it appears.
func overlapCommand(mine, other string, polls int) string {
	return "touch " + mine + "; i=0; while [ ! -f " + other + " ] && [ $i -lt " + strconv.Itoa(polls) + " ]; do sleep 0.1; i=$((i+1)); done; [ -f " + other + " ] && echo saw-" + other
}

func TestRun_ParallelCallsOverlap(t *testing.T) {
	tests := []struct {
		name      string
		extraTOML string
		polls     int  // 0.1 s polls each call waits for the other's file
		wantA     bool // call A's result contains saw-b
		wantB     bool // call B's result contains saw-a
	}{
		{name: "parallel", polls: 100, wantA: true, wantB: true},
		{name: "sequential", extraTOML: "\n[sub_agents_config]\nparallel = false\n", polls: 10, wantA: false, wantB: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			setupTestEnv(t,
				"[providers.anthropic]\napi_key = \"fake-key\"\n",
				"test-agent",
				"name = \"test-agent\"\nmodel = \"anthropic/claude-sonnet-4-20250514\"\ntools = [\"run_command\"]\n"+tt.extraTOML,
			)
			prov := newScriptedProvider(
				&provider.Response{Content: "two commands", StopReason: "tool_use", ToolCalls: []provider.ToolCall{
					{ID: "call_a", Name: "run_command", Arguments: map[string]string{"command": overlapCommand("a", "b", tt.polls)}},
					{ID: "call_b", Name: "run_command", Arguments: map[string]string{"command": overlapCommand("b", "a", tt.polls)}},
				}},
				&provider.Response{Content: "Done", StopReason: "end_turn"},
			)
			stdout, stderr := newMockStdoutStderr()
			o := Run(context.Background(), Spec{
				AgentName:    "test-agent",
				Workdir:      t.TempDir(),
				Prompt:       "run both",
				Stdin:        strings.NewReader(""),
				StreamWriter: stdout,
				Stderr:       stderr,
				Construct:    constructing(prov),
			})
			if o.Cause != CauseOK {
				t.Fatalf("Cause = %q, want ok (err %v)", o.Cause, o.Err)
			}
			reqs := prov.Requests()
			if len(reqs) != 2 {
				t.Fatalf("requests = %d, want 2", len(reqs))
			}
			msgs := reqs[1].Messages
			results := map[string]string{}
			for _, r := range msgs[len(msgs)-1].ToolResults {
				results[r.CallID] = r.Content
			}
			if got := strings.Contains(results["call_a"], "saw-b"); got != tt.wantA {
				t.Errorf("call A saw b = %t, want %t (result %q)", got, tt.wantA, results["call_a"])
			}
			if got := strings.Contains(results["call_b"], "saw-a"); got != tt.wantB {
				t.Errorf("call B saw a = %t, want %t (result %q)", got, tt.wantB, results["call_b"])
			}
		})
	}
}

func TestRun_CallAgentToolOffered(t *testing.T) {
	setupTestEnv(t,
		"[providers.anthropic]\napi_key = \"fake-key\"\n",
		"test-agent",
		"name = \"test-agent\"\nmodel = \"anthropic/claude-sonnet-4-20250514\"\nsub_agents = [\"helper\"]\n",
	)
	prov := newScriptedProvider(&provider.Response{Content: "Done", StopReason: "end_turn"})
	stdout, stderr := newMockStdoutStderr()
	o := Run(context.Background(), Spec{
		AgentName:    "test-agent",
		Prompt:       "hello",
		Stdin:        strings.NewReader(""),
		StreamWriter: stdout,
		Stderr:       stderr,
		Construct:    constructing(prov),
	})
	if o.Cause != CauseOK {
		t.Fatalf("Cause = %q, want ok (err %v)", o.Cause, o.Err)
	}
	reqs := prov.Requests()
	if len(reqs) == 0 {
		t.Fatal("no request recorded")
	}
	var found bool
	for _, tl := range reqs[0].Tools {
		if tl.Name == "call_agent" {
			found = true
		}
	}
	if !found {
		t.Errorf("first request tools = %+v, want call_agent", reqs[0].Tools)
	}
}
