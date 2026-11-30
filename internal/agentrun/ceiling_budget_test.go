package agentrun

import (
	"context"
	"fmt"
	"io"
	"strings"
	"testing"

	"github.com/jrswab/axe/internal/budget"
	"github.com/jrswab/axe/internal/config"
	"github.com/jrswab/axe/internal/provider"
	"github.com/jrswab/axe/internal/testutil"
	"github.com/jrswab/axe/internal/tool"
)

// TestCallAgent_OmittedBudgetNeverTightens pins that a sub-agent's omitted,
// zero or larger own budget never changes the run the parent's budget allows
// (R1, D1).
func TestCallAgent_OmittedBudgetNeverTightens(t *testing.T) {
	tests := []struct {
		name string
		toml string
	}{
		{name: "omitted", toml: ""},
		{name: "zero is omitted", toml: "[budget]\nmax_tokens = 0\n"},
		{name: "explicit larger never loosens", toml: "[budget]\nmax_tokens = 1000\n"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			agentsDir := setupToolTestAgentsDir(t)
			writeToolTestAgent(t, agentsDir, "h", "name = \"h\"\n"+nestedResultModel+"tools = [\"read_file\"]\n"+tc.toml)
			var responses []testutil.MockLLMResponse
			for i := 1; i <= 3; i++ {
				responses = append(responses, testutil.AnthropicToolUseResponse(fmt.Sprintf("t%d", i), []testutil.MockToolCall{
					{ID: fmt.Sprintf("rf%d", i), Name: "read_file", Input: map[string]string{"path": "x.txt"}},
				}))
			}
			mock := testutil.NewMockLLMServer(t, responses)
			t.Setenv("ANTHROPIC_API_KEY", "k")
			t.Setenv("AXE_ANTHROPIC_BASE_URL", mock.URL())

			result := CallAgent(context.Background(), nestedCall("h"), Parent{
				AllowedAgents: []string{"h"},
				MaxDepth:      3,
				BudgetTracker: budget.New(50),
				GlobalConfig:  &config.GlobalConfig{},
			})

			if result.IsError || result.Content != "t2" {
				t.Errorf("result = {IsError: %v, Content: %q}, want {IsError: false, Content: %q}", result.IsError, result.Content, "t2")
			}
			if got := mock.RequestCount(); got != 2 {
				t.Errorf("LLM requests = %d, want 2", got)
			}
		})
	}
}

// TestRun_NestedBudgetWholeTree pins that the top-level budget counts every
// token of the whole tree, while the Outcome's token counts stay the
// top-level run's own (R1, D6), for an explicit and a TOML budget.
func TestRun_NestedBudgetWholeTree(t *testing.T) {
	thousand := 1000
	tests := []struct {
		name      string
		budget    string
		maxTokens *int
	}{
		{name: "explicit Spec.MaxTokens", maxTokens: &thousand},
		{name: "TOML budget", budget: "[budget]\nmax_tokens = 1000\n"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			setupNestedRun(t,
				"name = \"p\"\n"+nestedResultModel+"system_prompt = \"ROLE-P\"\nsub_agents = [\"c\"]\n"+tc.budget,
				map[string]string{
					"c": "name = \"c\"\n" + nestedResultModel + "system_prompt = \"ROLE-C\"\nsub_agents = [\"g\"]\n[budget]\nmax_tokens = 500\n",
					"g": "name = \"g\"\n" + nestedResultModel + "system_prompt = \"ROLE-G\"\n",
				},
			)
			srv := blockingAgentServer(t, "ROLE-NEVER", map[string][]testutil.MockLLMResponse{
				"ROLE-P": {delegateTo("c"), testutil.AnthropicResponseWithTokens("p done", 10, 5)},
				"ROLE-C": {delegateTo("g"), testutil.AnthropicResponseWithTokens("c done", 10, 5)},
				"ROLE-G": {testutil.AnthropicResponseWithTokens("g done", 7, 8)},
			})
			t.Setenv("AXE_ANTHROPIC_BASE_URL", srv.URL)

			o := Run(context.Background(), Spec{
				AgentName: "p",
				Prompt:    "hello",
				Stdin:     strings.NewReader(""),
				Stderr:    io.Discard,
				MaxTokens: tc.maxTokens,
				Construct: realAnthropic,
			})

			if o.Cause != CauseOK {
				t.Fatalf("Cause = %q, want ok (err %v)", o.Cause, o.Err)
			}
			if o.Budget.Used != 105 || o.Budget.Max != 1000 {
				t.Errorf("Budget = %+v, want Used 105 and Max 1000", o.Budget)
			}
			if o.InputTokens != 20 || o.OutputTokens != 25 {
				t.Errorf("tokens = %d input, %d output, want 20 and 25 (top-level calls only)", o.InputTokens, o.OutputTokens)
			}
		})
	}
}

// TestRun_NestedBudgetParallelTotals pins that parallel nested runs at every
// depth add exactly their tokens to the top-level budget.
func TestRun_NestedBudgetParallelTotals(t *testing.T) {
	setupNestedRun(t,
		"name = \"p\"\n"+nestedResultModel+"system_prompt = \"ROLE-P\"\nsub_agents = [\"a\", \"b\"]\n",
		map[string]string{
			"a": "name = \"a\"\n" + nestedResultModel + "system_prompt = \"ROLE-A\"\nsub_agents = [\"x\"]\n[budget]\nmax_tokens = 500\n",
			"b": "name = \"b\"\n" + nestedResultModel + "system_prompt = \"ROLE-B\"\nsub_agents = [\"x\"]\n[budget]\nmax_tokens = 500\n",
			"x": "name = \"x\"\n" + nestedResultModel + "system_prompt = \"ROLE-X\"\n",
		},
	)
	roles := []string{"ROLE-P", "ROLE-A", "ROLE-B", "ROLE-X"}
	delegates := map[string][2]string{
		"ROLE-P": {"a", "b"},
		"ROLE-A": {"x", "x"},
		"ROLE-B": {"x", "x"},
	}
	roleOf := func(req *provider.Request) string {
		for _, r := range roles {
			if strings.Contains(req.System, r) {
				return r
			}
		}
		return ""
	}
	fp := &funcProvider{fn: func(req *provider.Request) (*provider.Response, error) {
		role := roleOf(req)
		last := req.Messages[len(req.Messages)-1]
		targets, delegating := delegates[role]
		if !delegating || last.Role == "tool" {
			return &provider.Response{Content: role + " done", StopReason: "end_turn", InputTokens: 3, OutputTokens: 4}, nil
		}
		var calls []provider.ToolCall
		for i, target := range targets {
			calls = append(calls, provider.ToolCall{
				ID:        fmt.Sprintf("%s-%d", role, i),
				Name:      tool.CallAgentToolName,
				Arguments: map[string]string{"agent": target, "task": "T"},
			})
		}
		return &provider.Response{Content: "Delegating", ToolCalls: calls, StopReason: "tool_use", InputTokens: 3, OutputTokens: 4}, nil
	}}
	maxTokens := 1000

	o := Run(context.Background(), Spec{
		AgentName: "p",
		Prompt:    "hello",
		Stdin:     strings.NewReader(""),
		Stderr:    io.Discard,
		MaxTokens: &maxTokens,
		Construct: constructing(fp),
	})

	if o.Cause != CauseOK {
		t.Fatalf("Cause = %q, want ok (err %v)", o.Cause, o.Err)
	}
	if o.Budget.Used != 70 {
		t.Errorf("Budget.Used = %d, want 70", o.Budget.Used)
	}
	counts := map[string]int{}
	for _, req := range fp.Requests() {
		counts[roleOf(&req)]++
	}
	want := map[string]int{"ROLE-P": 2, "ROLE-A": 2, "ROLE-B": 2, "ROLE-X": 4}
	for role, n := range want {
		if counts[role] != n {
			t.Errorf("%s requests = %d, want %d (all %v)", role, counts[role], n, counts)
		}
	}
	if len(counts) != len(want) {
		t.Errorf("request roles = %v, want exactly %v", counts, want)
	}
}
