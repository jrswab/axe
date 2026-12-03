package agentrun

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/jrswab/axe/internal/config"
	"github.com/jrswab/axe/internal/provider"
)

// deadlineInlineProvider pins the S4 (R5, D4) contract with the deadline
// transitioning during the second Send: the first Send records that it ran
// live and returns the tool-use response, the second Send waits for the
// passed deadline (and only then returns the explicit expired-context error).
type deadlineInlineProvider struct {
	mu                sync.Mutex
	sends             int
	firstLive         bool
	secondSawDeadline bool
}

func (p *deadlineInlineProvider) Send(ctx context.Context, _ *provider.Request) (*provider.Response, error) {
	p.mu.Lock()
	p.sends++
	send := p.sends
	p.mu.Unlock()
	if send == 1 {
		p.mu.Lock() // the first call is live: it was reached and returned a response
		p.firstLive = true
		p.mu.Unlock()
		return &provider.Response{
			Content:    "first response",
			StopReason: "tool_use",
			ToolCalls: []provider.ToolCall{
				{ID: "rc1", Name: "run_command", Arguments: map[string]string{"command": "echo ok"}},
			},
		}, nil
	}
	// The deadline must pass while the second provider call is in flight.
	<-ctx.Done()
	p.mu.Lock()
	p.secondSawDeadline = true
	p.mu.Unlock()
	return nil, ctx.Err()
}

func (p *deadlineInlineProvider) Sends() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.sends
}

func (p *deadlineInlineProvider) facts() (firstLive, secondSawDeadline bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.firstLive, p.secondSawDeadline
}

// TestCallAgent_DeadlinePartialTextAfterSecondTurn pins the S4 (R5, D4) contract:
// the first provider call is live, the deadline passes during the second
// Send, the second turn's provider call fails explicitly under the expired
// context (the turn loop's endedCause site), and the run yields the ceiling
// line, the first response's text as the Partial result, IsError, and CallID.
func TestCallAgent_DeadlinePartialTextAfterSecondTurn(t *testing.T) {
	agentsDir := setupToolTestAgentsDir(t)
	t.Setenv("ANTHROPIC_API_KEY", "k")
	writeToolTestAgent(t, agentsDir, "h", "name = \"h\"\n"+nestedResultModel+"tools = [\"run_command\"]\n")

	dp := &deadlineInlineProvider{}

	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	t.Cleanup(cancel)

	result := CallAgent(ctx, nestedCall("h"), Parent{
		AllowedAgents: []string{"h"},
		MaxDepth:      3,
		GlobalConfig:  &config.GlobalConfig{},
		Construct:     constructing(dp),
	})

	firstLive, secondSawDeadline := dp.facts()
	if !firstLive {
		t.Error("first provider call did not run live")
	}
	if !secondSawDeadline {
		t.Error("second provider call did not observe the passed deadline")
	}

	wantContent := "Error: sub-agent \"h\" failed (cause: ceiling) - context deadline exceeded. Retrying will not succeed; proceed without this result.\nPartial result:\nfirst response"

	if !result.IsError {
		t.Errorf("IsError = false, want true")
	}
	if result.CallID != "nested-1" {
		t.Errorf("CallID = %q, want %q", result.CallID, "nested-1")
	}
	if result.Content != wantContent {
		t.Errorf("Content = %q\nwant %q", result.Content, wantContent)
	}
	if got := dp.Sends(); got != 2 {
		t.Errorf("Send calls = %d, want 2", got)
	}
}
