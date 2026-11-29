package agentrun

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jrswab/axe/internal/provider"
)

// TestRun_ConcurrentRunsUseOwnProviders checks that concurrent runs share no
// provider or request state (R9). Artifact isolation is out of scope until
// milestone 006: AXE_ARTIFACT_DIR is still process-wide.
func TestRun_ConcurrentRunsUseOwnProviders(t *testing.T) {
	setupTestEnv(t,
		"[providers.anthropic]\napi_key = \"fake-key\"\n",
		"test-agent",
		"name = \"test-agent\"\nmodel = \"anthropic/claude-sonnet-4-20250514\"\n",
	)
	names := []string{"alpha", "beta"}
	provs := make([]*scriptedProvider, len(names))
	outcomes := make([]Outcome, len(names))
	for i, n := range names {
		provs[i] = newScriptedProvider(&provider.Response{Content: "reply-" + n, StopReason: "end_turn"})
	}
	// Each run's constructor waits until both runs have reached it, so the
	// two runs really overlap.
	var arrived sync.WaitGroup
	arrived.Add(len(names))
	both := make(chan struct{})
	go func() { arrived.Wait(); close(both) }()
	overlapped := make([]bool, len(names))
	var wg sync.WaitGroup
	for i, n := range names {
		wg.Add(1)
		go func(i int, n string) {
			defer wg.Done()
			stdout, stderr := newMockStdoutStderr()
			outcomes[i] = Run(context.Background(), Spec{
				AgentName:    "test-agent",
				Prompt:       "prompt-" + n,
				Stdin:        strings.NewReader(""),
				StreamWriter: stdout,
				Stderr:       stderr,
				Construct: func(provider.Resolved) (provider.Provider, error) {
					arrived.Done()
					select {
					case <-both:
						overlapped[i] = true
					case <-time.After(10 * time.Second):
					}
					return provs[i], nil
				},
			})
		}(i, n)
	}
	wg.Wait()
	for i, n := range names {
		if !overlapped[i] {
			t.Errorf("%s: run did not overlap the other run", n)
		}
		if outcomes[i].Cause != CauseOK {
			t.Fatalf("%s: Cause = %q, want ok (err %v)", n, outcomes[i].Cause, outcomes[i].Err)
		}
		if got := outcomes[i].Text; got != "reply-"+n {
			t.Errorf("%s: Text = %q, want %q", n, got, "reply-"+n)
		}
		reqs := provs[i].Requests()
		if len(reqs) != 1 {
			t.Fatalf("%s: requests = %d, want 1", n, len(reqs))
		}
		msgs := reqs[0].Messages
		if len(msgs) != 1 || msgs[0].Content != "prompt-"+n {
			t.Errorf("%s: request messages = %+v, want only its own prompt", n, msgs)
		}
	}
}
