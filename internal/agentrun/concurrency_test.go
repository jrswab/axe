package agentrun

import (
	"context"
	"fmt"
	"io"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jrswab/axe/internal/provider"
	"github.com/jrswab/axe/internal/tool"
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
	// Each run marks its arrival exactly once, at Construct or, if it fails
	// earlier, when Run returns, so the waiter above never leaks.
	marks := make([]sync.Once, len(names))
	overlapped := make([]bool, len(names))
	var wg sync.WaitGroup
	for i, n := range names {
		wg.Add(1)
		go func(i int, n string) {
			defer wg.Done()
			defer marks[i].Do(arrived.Done)
			stdout, stderr := newMockStdoutStderr()
			outcomes[i] = Run(context.Background(), Spec{
				AgentName:    "test-agent",
				Prompt:       "prompt-" + n,
				Stdin:        strings.NewReader(""),
				StreamWriter: stdout,
				Stderr:       stderr,
				Construct: func(provider.Resolved) (provider.Provider, error) {
					marks[i].Do(arrived.Done)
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

// overlapBarrier returns a wait func that reports true once n callers have
// reached it, or false after 10 seconds.
func overlapBarrier(n int) func() bool {
	var mu sync.Mutex
	arrived := 0
	all := make(chan struct{})
	return func() bool {
		mu.Lock()
		arrived++
		if arrived == n {
			close(all)
		}
		mu.Unlock()
		select {
		case <-all:
			return true
		case <-time.After(10 * time.Second):
			return false
		}
	}
}

// TestCallAgent_ConcurrentNestedRuns runs parallel Nested Runs that each make
// parallel tool calls, through scripted fakes, so -race sees every shared
// path (R9). Each fake answers by system prompt and message count, so the
// order of parallel calls never matters.
func TestCallAgent_ConcurrentNestedRuns(t *testing.T) {
	children := []string{"c1", "c2"}
	tests := []struct {
		name string
		runs []string // one top-level Run per entry, all started together
	}{
		{name: "parallel siblings", runs: []string{"solo"}},
		{name: "concurrent runs", runs: []string{"alpha", "beta"}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			workdir := t.TempDir()
			childTOML := func(c string) string {
				return "name = \"" + c + "\"\n" + nestedResultModel + "system_prompt = \"SYS-" + c + "\"\ntools = [\"run_command\"]\nworkdir = \"" + workdir + "\"\n"
			}
			setupNestedRun(t,
				"name = \"p\"\n"+nestedResultModel+"system_prompt = \"SYS-p\"\nsub_agents = [\"c1\", \"c2\"]\n",
				map[string]string{"c1": childTOML("c1"), "c2": childTOML("c2")},
			)

			// Every run's parent waits for the other runs' parents, and each
			// run's children wait for each other, so the runs and the
			// siblings really overlap.
			parentsMet := overlapBarrier(len(tc.runs))
			fakes := make([]*funcProvider, len(tc.runs))
			outcomes := make([]Outcome, len(tc.runs))
			for i, run := range tc.runs {
				siblingsMet := overlapBarrier(len(children))
				fakes[i] = &funcProvider{fn: func(req *provider.Request) (*provider.Response, error) {
					first := len(req.Messages) == 1
					for _, c := range children {
						if !strings.Contains(req.System, "SYS-"+c) {
							continue
						}
						if !first {
							return &provider.Response{Content: "done-" + run + "-" + c, StopReason: "end_turn"}, nil
						}
						if !siblingsMet() {
							t.Errorf("%s: sub-agent %s did not overlap its sibling", run, c)
						}
						return &provider.Response{StopReason: "tool_use", ToolCalls: []provider.ToolCall{
							{ID: c + "-a", Name: "run_command", Arguments: map[string]string{"command": "echo a"}},
							{ID: c + "-b", Name: "run_command", Arguments: map[string]string{"command": "echo b"}},
						}}, nil
					}
					if !strings.Contains(req.System, "SYS-p") {
						return nil, fmt.Errorf("unrouted system prompt %q", req.System)
					}
					if !first {
						return &provider.Response{Content: "parent-" + run, StopReason: "end_turn"}, nil
					}
					if !parentsMet() {
						t.Errorf("%s: run did not overlap the other runs", run)
					}
					calls := make([]provider.ToolCall, len(children))
					for j, c := range children {
						calls[j] = provider.ToolCall{ID: "ca-" + c, Name: tool.CallAgentToolName, Arguments: map[string]string{"agent": c, "task": "task-" + run + "-" + c}}
					}
					return &provider.Response{StopReason: "tool_use", ToolCalls: calls}, nil
				}}
			}

			var wg sync.WaitGroup
			for i, run := range tc.runs {
				wg.Add(1)
				go func(i int, run string) {
					defer wg.Done()
					fake := fakes[i]
					outcomes[i] = Run(context.Background(), Spec{
						AgentName: "p",
						Prompt:    "prompt-" + run,
						Stdin:     strings.NewReader(""),
						Stderr:    io.Discard,
						Construct: func(provider.Resolved) (provider.Provider, error) { return fake, nil },
					})
				}(i, run)
			}
			wg.Wait()

			for i, run := range tc.runs {
				if outcomes[i].Cause != CauseOK {
					t.Fatalf("%s: Cause = %q, want ok (err %v)", run, outcomes[i].Cause, outcomes[i].Err)
				}
				if got, want := outcomes[i].Text, "parent-"+run; got != want {
					t.Errorf("%s: Text = %q, want %q", run, got, want)
				}
				byPrompt := map[string][]provider.Request{}
				for _, req := range fakes[i].Requests() {
					// Isolation: each run's fake sees only its own run's requests.
					if !strings.Contains(req.Messages[0].Content, run) {
						t.Errorf("%s: fake saw a foreign request starting %q", run, req.Messages[0].Content)
					}
					for _, who := range append([]string{"p"}, children...) {
						if strings.Contains(req.System, "SYS-"+who) {
							byPrompt[who] = append(byPrompt[who], req)
						}
					}
				}

				parent := byPrompt["p"]
				if len(parent) != 2 {
					t.Fatalf("%s: parent requests = %d, want 2", run, len(parent))
				}
				last := parent[1].Messages[len(parent[1].Messages)-1]
				results := map[string]provider.ToolResult{}
				for _, r := range last.ToolResults {
					results[r.CallID] = r
				}
				for _, c := range children {
					want := "done-" + run + "-" + c
					if r := results["ca-"+c]; r.IsError || r.Content != want {
						t.Errorf("%s: parent got %s result {IsError: %v, Content: %q}, want {false, %q}", run, c, r.IsError, r.Content, want)
					}

					reqs := byPrompt[c]
					if len(reqs) != 2 {
						t.Fatalf("%s: %s requests = %d, want 2", run, c, len(reqs))
					}
					if got, want := reqs[0].Messages[0].Content, "Task: task-"+run+"-"+c; got != want {
						t.Errorf("%s: %s task message = %q, want %q", run, c, got, want)
					}
					tail := reqs[1].Messages[len(reqs[1].Messages)-1]
					got := map[string]provider.ToolResult{}
					for _, r := range tail.ToolResults {
						got[r.CallID] = r
					}
					for _, suffix := range []string{"a", "b"} {
						r := got[c+"-"+suffix]
						if r.IsError || strings.TrimSpace(r.Content) != suffix {
							t.Errorf("%s: %s echo %s result {IsError: %v, Content: %q}, want %q", run, c, suffix, r.IsError, r.Content, suffix)
						}
					}
				}
			}
		})
	}
}
