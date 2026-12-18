package runner

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jrswab/axe/internal/budget"
	"github.com/jrswab/axe/internal/config"
	"github.com/jrswab/axe/internal/provider"
	"github.com/jrswab/axe/internal/tool"
)

// TestNested_DefaultToolDispatchIsSerial pins the Nested Run default: a
// sub-agent with no parallel setting in its TOML receives two tool calls in
// one turn and executes them serially, in call order. The first call sleeps
// before creating the file the second reads, so a successful read result is
// only possible if dispatch waited for the first call — parallel dispatch
// would stat the missing file and fail.
func TestNested_DefaultToolDispatchIsSerial(t *testing.T) {
	workdir := t.TempDir()
	nestedAgentEnv(t, "serial-helper", "name = \"serial-helper\"\nmodel = \"anthropic/claude-sonnet-4-20250514\"\nworkdir = "+strconv.Quote(workdir)+"\nmax_turns = 2\ntools = [\"run_command\", \"read_file\"]\n")
	prov := &seamProvider{replies: []seamReply{
		toolReply("Writing then reading.",
			provider.ToolCall{ID: "write-1", Name: "run_command", Arguments: map[string]string{"command": "sleep 0.05 && echo serial-note > note.txt"}},
			provider.ToolCall{ID: "read-1", Name: "read_file", Arguments: map[string]string{"path": "note.txt"}},
		),
		textReply("Done."),
	}}

	got := callNested(t, prov, "serial-helper",
		"Write note.txt with the text 'serial note', then read it back and report its contents.",
		"",
		ceiling{maxDepth: 3})
	if got.IsError || got.Content != "Done." {
		t.Fatalf("Nested Outcome = %+v, want successful final text", got)
	}

	requests := prov.Requests()
	if len(requests) != 2 {
		t.Fatalf("request count = %d, want 2", len(requests))
	}
	// Turn 1's reply carried both calls; turn 2 must show them as one tool
	// message with both results, ordered by call index.
	var toolMsg *provider.Message
	for i := range requests[1].Messages {
		if requests[1].Messages[i].Role == "tool" {
			toolMsg = &requests[1].Messages[i]
		}
	}
	if toolMsg == nil || len(toolMsg.ToolResults) != 2 {
		t.Fatalf("turn 2 tool message = %+v, want two results", toolMsg)
	}
	write, read := toolMsg.ToolResults[0], toolMsg.ToolResults[1]
	if write.CallID != "write-1" || write.IsError {
		t.Errorf("write result = %+v, want a successful command", write)
	}
	if read.CallID != "read-1" || read.IsError || !strings.Contains(read.Content, "serial-note") {
		t.Errorf("read result = %+v, want it to contain the written content", read)
	}
}

// TestParallelCallAgent_VerboseStderrIsRaceFree pins that a top-level verbose
// run dispatching two call_agent calls in parallel is race-free on stderr:
// parent, sub-agent and tool diagnostics from concurrent goroutines all write
// to the same plain *bytes.Buffer, which syncWriter guards. The test passes
// under -race.
func TestParallelCallAgent_VerboseStderrIsRaceFree(t *testing.T) {
	workdir := t.TempDir()
	tmpDir := setupTestEnv(t, "[providers.anthropic]\napi_key = \"fake-key\"\n", "verbose-parent", "name = \"verbose-parent\"\nmodel = \"anthropic/claude-sonnet-4-20250514\"\nworkdir = "+strconv.Quote(workdir)+"\nsub_agents = [\"verbose-child-a\", \"verbose-child-b\"]\nmax_turns = 2\n")
	for _, name := range []string{"verbose-child-a", "verbose-child-b"} {
		writeNestedAgent(t, tmpDir, name, "name = \""+name+"\"\nmodel = \"anthropic/claude-sonnet-4-20250514\"\nworkdir = "+strconv.Quote(workdir)+"\n")
	}
	t.Setenv("ANTHROPIC_API_KEY", "test-key")

	prov := &seamProvider{replies: []seamReply{
		toolReply("Delegating to both children.",
			provider.ToolCall{ID: "a", Name: tool.CallAgentToolName, Arguments: map[string]string{"agent": "verbose-child-a", "task": "say hi"}},
			provider.ToolCall{ID: "b", Name: tool.CallAgentToolName, Arguments: map[string]string{"agent": "verbose-child-b", "task": "say hi"}},
		),
		textReply("child A says hi"),
		textReply("child B says hi"),
		textReply("parent done"),
	}}

	stdout, stderr := newMockStdoutStderr()
	result, err := run(context.Background(), Options{
		AgentName: "verbose-parent",
		Prompt:    "delegate to both children",
		Stdin:     strings.NewReader(""),
		Stdout:    stdout,
		Stderr:    stderr,
		Verbose:   true,
	}, nestedSeam(t, prov))
	if err != nil {
		t.Fatalf("run() error = %v; stderr = %s", err, stderr)
	}
	if result.Content != "parent done" || result.ToolCalls != 2 {
		t.Errorf("result = %+v, want the final text and two tool calls", result)
	}
	if !strings.Contains(stderr.String(), "[sub-agent] Calling") {
		t.Errorf("stderr = %q, want verbose sub-agent diagnostics", stderr)
	}
}

// TestNested_ToolFreeChildSpentBudgetDuringSetupMakesZeroCalls pins that a
// tool-free Nested Run whose parallel sibling spent the shared budget during
// this run's setup — after the adapter's pre-call check, here simulated by
// spending the budget when the run's own provider construction happens —
// makes zero provider calls and projects the ceiling cause, instead of
// sending anyway and reporting a partial result.
func TestNested_ToolFreeChildSpentBudgetDuringSetupMakesZeroCalls(t *testing.T) {
	nestedAgentEnv(t, "quiet", `name = "quiet"
model = "anthropic/claude-sonnet-4-20250514"
`)
	prov := &seamProvider{replies: []seamReply{textReply("should never be sent")}}
	tracker := budget.New(20)
	// The sibling spends the shared budget while this run's setup constructs
	// the provider: the last setup step before the send.
	newProvider := func(s provider.Settings) (provider.Provider, error) {
		providerName := s.Provider
		if providerName != "anthropic" {
			t.Errorf("nested provider = %q, want anthropic", providerName)
		}
		tracker.Add(20, 0)
		return prov, nil
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	got := executeCallAgent(nestedRun{
		call: provider.ToolCall{
			ID:        "nested-call",
			Name:      tool.CallAgentToolName,
			Arguments: map[string]string{"agent": "quiet", "task": "do something"},
		},
		allowedAgents: []string{"quiet"},
		globalConfig:  &config.GlobalConfig{},
		stderr:        io.Discard,
		newProvider:   newProvider,
		ceiling:       ceiling{ctx: ctx, budget: tracker, maxDepth: 3},
	})
	if len(prov.Requests()) != 0 {
		t.Errorf("provider requests = %d, want 0", len(prov.Requests()))
	}
	if !got.IsError {
		t.Fatalf("expected IsError=true, got %+v", got)
	}
	wantContent := `Error [ceiling]: sub-agent "quiet" failed - budget exceeded: used 20 of 20 tokens; increase --max-tokens or reduce prompt/tool output. You may retry or proceed without this result.`
	if got.Content != wantContent {
		t.Errorf("Content = %q, want %q", got.Content, wantContent)
	}
}

// TestNested_FinalTurnDescendantSpendsBudgetReturnsCeiling pins that a child
// on its final allowed turn whose descendant spends the last tokens during
// tool dispatch reports the ceiling — the spent budget with the partial
// result preserved — instead of the max-turns runtime error.
func TestNested_FinalTurnDescendantSpendsBudgetReturnsCeiling(t *testing.T) {
	tmpDir := setupTestEnv(t, "[providers.anthropic]\napi_key = \"fake-key\"\n", "helper", `name = "helper"
model = "anthropic/claude-sonnet-4-20250514"
max_turns = 1
sub_agents = ["deep"]
`)
	writeNestedAgent(t, tmpDir, "deep", `name = "deep"
model = "anthropic/claude-sonnet-4-20250514"
`)
	t.Setenv("ANTHROPIC_API_KEY", "test-key")

	prov := &seamProvider{replies: []seamReply{
		// helper's only allowed turn: a call_agent delegation, no tokens.
		toolReply("Delegating.", delegateCall("deep")),
		// deep's reply spends the whole shared budget during dispatch.
		{resp: &provider.Response{Content: "deep result", StopReason: "end_turn", InputTokens: 20}},
	}}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	got := executeCallAgent(nestedRun{
		call: provider.ToolCall{
			ID:        "nested-call",
			Name:      tool.CallAgentToolName,
			Arguments: map[string]string{"agent": "helper", "task": "do something"},
		},
		allowedAgents: []string{"helper"},
		globalConfig:  &config.GlobalConfig{},
		stderr:        io.Discard,
		newProvider:   nestedSeam(t, prov),
		ceiling:       ceiling{ctx: ctx, budget: budget.New(20), maxDepth: 3},
	})
	if !got.IsError {
		t.Fatalf("expected IsError=true, got %+v", got)
	}
	if !strings.HasPrefix(got.Content, "Error [ceiling]:") {
		t.Errorf("Content = %q, want it to start with %q", got.Content, "Error [ceiling]:")
	}
	for _, want := range []string{
		"budget exceeded: used 20 of 20 tokens",
		"Partial result:\nDelegating.",
	} {
		if !strings.Contains(got.Content, want) {
			t.Errorf("Content = %q, want it to contain %q", got.Content, want)
		}
	}
	if strings.Contains(got.Content, "maximum conversation turns") {
		t.Errorf("Content = %q, want the ceiling cause, not the max-turns runtime error", got.Content)
	}
}

// writeFunc adapts a function to io.Writer.
type writeFunc func(p []byte) (int, error)

func (f writeFunc) Write(p []byte) (int, error) { return f(p) }

// TestRun_ProviderTimeoutPreservesProviderErrorCategory pins that a top-level
// Agent Run whose deadline expires while the provider reports a
// timeout-category ProviderError with a nil Err still exposes the
// *provider.ProviderError through the mapped error: the run-context error is
// carried on a runCtxError wrapper, and both AsProviderError (preserving CLI
// exit code 3 via cmd/run.go's ProviderCategory) and errors.As on the
// runCtxError must succeed.
func TestRun_ProviderTimeoutPreservesProviderErrorCategory(t *testing.T) {
	nestedAgentEnv(t, "timeout-parent", "name = \"timeout-parent\"\nmodel = \"anthropic/claude-sonnet-4-20250514\"\n")
	prov := &seamProvider{}
	prov.send = func(ctx context.Context, _ *provider.Request) (*provider.Response, error) {
		<-ctx.Done()
		return nil, &provider.ProviderError{Category: provider.ErrCategoryTimeout, Message: "context deadline exceeded"}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()

	stdout, stderr := newMockStdoutStderr()
	_, err := run(ctx, Options{
		AgentName: "timeout-parent",
		Prompt:    "say something",
		Stdin:     strings.NewReader(""),
		Stdout:    stdout,
		Stderr:    stderr,
	}, nestedSeam(t, prov))
	if err == nil {
		t.Fatal("run() error = nil; want the provider timeout failure")
	}

	var pe *provider.ProviderError
	if !AsProviderError(err, &pe) {
		t.Fatalf("AsProviderError(%v) found no *provider.ProviderError", err)
	}
	if pe.Category != provider.ErrCategoryTimeout {
		t.Errorf("provider error category = %q, want %q", pe.Category, provider.ErrCategoryTimeout)
	}
	var rce *runCtxError
	if !errors.As(err, &rce) {
		t.Fatalf("errors.As(%v) found no *runCtxError", err)
	}
	if rce.ctxErr != context.DeadlineExceeded {
		t.Errorf("runCtxError.ctxErr = %v, want context.DeadlineExceeded", rce.ctxErr)
	}
	if cat, ok := ProviderCategory(err); !ok || cat != provider.ErrCategoryTimeout {
		t.Errorf("ProviderCategory(%v) = (%q, %v), want (%q, true)", err, cat, ok, provider.ErrCategoryTimeout)
	}
}

// TestNested_TransportDeadlineWhileRunCtxLiveIsRuntime pins that a nested run
// whose provider returns a timeout-category ProviderError carrying
// context.DeadlineExceeded as its transport error, while the run's own context
// is still live, projects the runtime cause: only a spent run context
// (a *runCtxError) makes a deadline a ceiling, never a transport timeout on a
// live context.
func TestNested_TransportDeadlineWhileRunCtxLiveIsRuntime(t *testing.T) {
	nestedAgentEnv(t, "helper", causeHelperTOML)
	prov := &seamProvider{replies: []seamReply{errReply(&provider.ProviderError{
		Category: provider.ErrCategoryTimeout,
		Message:  "transport timeout",
		Err:      context.DeadlineExceeded,
	})}}
	got := callNested(t, prov, "helper", "do something", "", ceiling{maxDepth: 3})
	if !got.IsError {
		t.Fatalf("expected IsError=true, got %+v", got)
	}
	if !strings.HasPrefix(got.Content, "Error [runtime]:") {
		t.Errorf("Content = %q, want it to start with %q", got.Content, "Error [runtime]:")
	}
	if strings.HasPrefix(got.Content, "Error [ceiling]:") {
		t.Errorf("Content = %q, want the runtime cause, not ceiling", got.Content)
	}
}

// TestTopLevel_StdoutProjectionSeesAutoArtifactsBeforeTeardown pins that a
// top-level run with an auto-created artifact directory projects its final
// text while AXE_ARTIFACT_DIR is still set and the written artifact still
// exists on disk; the environment variable and the directory are torn down
// only after the projection and the memory commit complete.
func TestTopLevel_StdoutProjectionSeesAutoArtifactsBeforeTeardown(t *testing.T) {
	workdir := t.TempDir()
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	nestedAgentEnv(t, "projection-parent", "name = \"projection-parent\"\nmodel = \"anthropic/claude-sonnet-4-20250514\"\nworkdir = "+strconv.Quote(workdir)+"\ntools = [\"write_file\"]\n\n[artifacts]\nenabled = true\n")
	prov := &seamProvider{replies: []seamReply{
		toolReply("Writing the artifact.", writeArtifactCall("note.txt", "artifact-content")),
		textReply("done"),
	}}

	var artifactDirAtProjection string
	var artifactOnDiskAtProjection bool
	stdout := writeFunc(func(p []byte) (int, error) {
		artifactDirAtProjection = os.Getenv("AXE_ARTIFACT_DIR")
		if _, statErr := os.Stat(filepath.Join(artifactDirAtProjection, "note.txt")); statErr == nil {
			artifactOnDiskAtProjection = true
		}
		return len(p), nil
	})

	result, err := run(context.Background(), Options{
		AgentName: "projection-parent",
		Prompt:    "write note.txt as an artifact, then report done",
		Stdin:     strings.NewReader(""),
		Stdout:    stdout,
		Stderr:    io.Discard,
	}, nestedSeam(t, prov))
	if err != nil {
		t.Fatalf("run() error = %v", err)
	}
	if result == nil || result.Content != "done" {
		t.Fatalf("result = %+v, want the final text", result)
	}

	// The projection saw the live artifact directory and its file.
	if artifactDirAtProjection == "" {
		t.Fatal("AXE_ARTIFACT_DIR was empty during the stdout projection; want the auto-created dir still published")
	}
	if !artifactOnDiskAtProjection {
		t.Errorf("artifact note.txt was missing at %s during the projection; want it on disk until teardown", artifactDirAtProjection)
	}

	// The teardown ran after run returned.
	if got := os.Getenv("AXE_ARTIFACT_DIR"); got != "" {
		t.Errorf("AXE_ARTIFACT_DIR = %q after run(); want unset", got)
	}
	if _, statErr := os.Stat(artifactDirAtProjection); !os.IsNotExist(statErr) {
		t.Errorf("auto-created artifact dir %s survived run() (statErr = %v); want removed", artifactDirAtProjection, statErr)
	}
}

// TestNested_ToolFreeEmptyReplyRespectsBudgetAndMaxTurns pins two bounds on
// the tool-free empty-reply retry loop: a parallel sibling spending the
// shared budget between attempts skips the retry send (the ceiling is
// reported), and max-turns bounds the retries exactly as in the tool loop —
// a tool-free child with max_turns = 1 and empty_reply_retries = 1 makes
// only one request, because the retry counts as a turn.
func TestNested_ToolFreeEmptyReplyRespectsBudgetAndMaxTurns(t *testing.T) {
	t.Run("SiblingSpendsBudgetBetweenAttemptsSkipsRetry", func(t *testing.T) {
		nestedAgentEnv(t, "budget-quiet", `name = "budget-quiet"
model = "anthropic/claude-sonnet-4-20250514"

[params]
empty_reply_retries = 1
`)
		prov := &seamProvider{}
		tracker := budget.New(20)
		// The first (empty) reply's send is where a parallel sibling spends
		// the shared budget: by the time the loop classifies the reply, the
		// ceiling is already spent and the retry send must be skipped.
		prov.send = func(_ context.Context, _ *provider.Request) (*provider.Response, error) {
			tracker.Add(20, 0)
			return &provider.Response{Content: "", StopReason: "end_turn"}, nil
		}
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		got := executeCallAgent(nestedRun{
			call: provider.ToolCall{
				ID:        "nested-call",
				Name:      tool.CallAgentToolName,
				Arguments: map[string]string{"agent": "budget-quiet", "task": "do something"},
			},
			allowedAgents: []string{"budget-quiet"},
			globalConfig:  &config.GlobalConfig{},
			stderr:        io.Discard,
			newProvider:   nestedSeam(t, prov),
			ceiling:       ceiling{ctx: ctx, budget: tracker, maxDepth: 3},
		})
		if len(prov.Requests()) != 1 {
			t.Fatalf("provider requests = %d, want 1 (the retry send must be skipped)", len(prov.Requests()))
		}
		if !got.IsError {
			t.Fatalf("expected IsError=true, got %+v", got)
		}
		if !strings.Contains(got.Content, "Error [ceiling]:") {
			t.Errorf("Content = %q, want it to start with %q", got.Content, "Error [ceiling]:")
		}
		if !strings.Contains(got.Content, "budget exceeded: used 20 of 20 tokens") {
			t.Errorf("Content = %q, want the budget-exceeded ceiling message", got.Content)
		}
	})

	t.Run("MaxTurnsOneMakesOnlyOneRequest", func(t *testing.T) {
		nestedAgentEnv(t, "one-turn-quiet", `name = "one-turn-quiet"
model = "anthropic/claude-sonnet-4-20250514"
max_turns = 1

[params]
empty_reply_retries = 1
`)
		prov := &seamProvider{replies: []seamReply{
			{resp: &provider.Response{Content: "", StopReason: "end_turn"}},
			{resp: &provider.Response{Content: "never sent", StopReason: "end_turn"}},
		}}
		got := callNested(t, prov, "one-turn-quiet", "do something", "", ceiling{maxDepth: 3})
		if len(prov.Requests()) != 1 {
			t.Fatalf("provider requests = %d, want 1 (max_turns = 1 must not allow a 2nd request)", len(prov.Requests()))
		}
		if !got.IsError {
			t.Fatalf("expected IsError=true, got %+v", got)
		}
		if !strings.Contains(got.Content, "Error [runtime]:") {
			t.Errorf("Content = %q, want it to start with %q", got.Content, "Error [runtime]:")
		}
		if !strings.Contains(got.Content, "model gave no answer: its reply was empty (after 0 empty-reply retries)") {
			t.Errorf("Content = %q, want the empty-reply error recording no retry (max_turns stopped it)", got.Content)
		}
	})
}

// TestNested_RetryBackoffStopsWhenSiblingSpendsBudget pins that the budget
// guard sits inside the retry decorator: attempt 1 spends the shared budget
// and fails with a retriable server error, and the backoff retry must never
// reach the provider — the non-retryable BudgetExceededError stops
// RetryProvider immediately and projects the ceiling cause.
func TestNested_RetryBackoffStopsWhenSiblingSpendsBudget(t *testing.T) {
	nestedAgentEnv(t, "retry-helper", `name = "retry-helper"
model = "anthropic/claude-sonnet-4-20250514"

[retry]
max_retries = 2
backoff = "fixed"
initial_delay_ms = 10
max_delay_ms = 10
`)
	tracker := budget.New(20)
	prov := &seamProvider{}
	// Attempt 1 spends the whole shared budget, then fails retriable: the
	// send itself plays the parallel sibling that spent the budget, so the
	// guard must refuse the backoff retry before it reaches the wire.
	prov.send = func(_ context.Context, _ *provider.Request) (*provider.Response, error) {
		tracker.Add(20, 0)
		return nil, &provider.ProviderError{Category: provider.ErrCategoryServer, Message: "server error"}
	}
	got := callNested(t, prov, "retry-helper", "do something", "", ceiling{budget: tracker, maxDepth: 3})
	if len(prov.Requests()) != 1 {
		t.Fatalf("provider requests = %d, want 1 (the backoff retry must not reach the provider)", len(prov.Requests()))
	}
	if !got.IsError {
		t.Fatalf("expected IsError=true, got %+v", got)
	}
	if !strings.HasPrefix(got.Content, "Error [ceiling]:") {
		t.Errorf("Content = %q, want it to start with %q", got.Content, "Error [ceiling]:")
	}
	if !strings.Contains(got.Content, "budget exceeded: used 20 of 20 tokens") {
		t.Errorf("Content = %q, want the budget-exceeded ceiling message", got.Content)
	}
}

// TestNested_FinalTurnToolDeadlineProjectsCeiling pins that a deadline
// expiring while the final allowed turn's tool runs projects the ceiling
// cause instead of the max-turns runtime error: the run context is checked
// after tool dispatch, before the turn-exhaustion error.
func TestNested_FinalTurnToolDeadlineProjectsCeiling(t *testing.T) {
	workdir := t.TempDir()
	nestedAgentEnv(t, "deadline-helper", "name = \"deadline-helper\"\nmodel = \"anthropic/claude-sonnet-4-20250514\"\nworkdir = "+strconv.Quote(workdir)+"\nmax_turns = 1\ntools = [\"run_command\"]\n")
	prov := &seamProvider{replies: []seamReply{
		toolReply("Sleeping past the deadline.", provider.ToolCall{ID: "sleep-1", Name: "run_command", Arguments: map[string]string{"command": "sleep 0.15"}}),
	}}
	got := executeCallAgent(nestedRun{
		call: provider.ToolCall{
			ID:        "nested-call",
			Name:      tool.CallAgentToolName,
			Arguments: map[string]string{"agent": "deadline-helper", "task": "do something"},
		},
		allowedAgents: []string{"deadline-helper"},
		globalConfig:  &config.GlobalConfig{},
		stderr:        io.Discard,
		newProvider:   nestedSeam(t, prov),
		ceiling:       ceiling{ctx: context.Background(), budget: budget.New(0), maxDepth: 3, timeout: 50 * time.Millisecond},
	})
	if !got.IsError {
		t.Fatalf("expected IsError=true, got %+v", got)
	}
	if !strings.HasPrefix(got.Content, "Error [ceiling]:") {
		t.Errorf("Content = %q, want it to start with %q", got.Content, "Error [ceiling]:")
	}
	if strings.Contains(got.Content, "maximum conversation turns") {
		t.Errorf("Content = %q, want the ceiling cause, not the max-turns runtime error", got.Content)
	}
}

// TestTopLevel_RunContextStaysAliveThroughProjection pins that a top-level
// run's timeout context outlives execute's return: the cancellation runs
// inside finalize, after the caller has projected stdout, so a writer
// observing the run context during the projection still sees it live — and
// finalize cancels it once, with no leak past the return.
func TestTopLevel_RunContextStaysAliveThroughProjection(t *testing.T) {
	nestedAgentEnv(t, "ctx-projection-parent", "name = \"ctx-projection-parent\"\nmodel = \"anthropic/claude-sonnet-4-20250514\"\n")
	var runCtx context.Context
	prov := &seamProvider{}
	prov.send = func(ctx context.Context, _ *provider.Request) (*provider.Response, error) {
		runCtx = ctx
		return &provider.Response{Content: "done", StopReason: "end_turn"}, nil
	}
	var ctxErrDuringProjection error
	stdout := writeFunc(func(p []byte) (int, error) {
		ctxErrDuringProjection = runCtx.Err()
		return len(p), nil
	})

	result, err := run(context.Background(), Options{
		AgentName: "ctx-projection-parent",
		Prompt:    "say something",
		Stdin:     strings.NewReader(""),
		Stdout:    stdout,
		Stderr:    io.Discard,
	}, nestedSeam(t, prov))
	if err != nil {
		t.Fatalf("run() error = %v", err)
	}
	if result == nil || result.Content != "done" {
		t.Fatalf("result = %+v, want the final text", result)
	}
	if ctxErrDuringProjection != nil {
		t.Errorf("run context error during projection = %v, want nil (the context must stay alive until finalize)", ctxErrDuringProjection)
	}
	if runCtx.Err() != context.Canceled {
		t.Errorf("run context error after run() = %v, want context.Canceled (finalize must cancel it)", runCtx.Err())
	}
}

// TestNested_BudgetGuardOnLaterTurnPreservesPartialReply pins that the budget
// guard stopping a later turn keeps the prior turn's response: turn 1 emits
// partial text plus a tool call, turn 2's first attempt fails with a retriable
// server error while a sibling spends the shared budget during the backoff,
// and the guard refuses the retry. The run must break the tool loop with the
// turn 1 response intact so the Nested Outcome reports the ceiling with the
// partial text instead of losing it.
func TestNested_BudgetGuardOnLaterTurnPreservesPartialReply(t *testing.T) {
	workdir := t.TempDir()
	nestedAgentEnv(t, "retry-helper", "name = \"retry-helper\"\nmodel = \"anthropic/claude-sonnet-4-20250514\"\nworkdir = "+strconv.Quote(workdir)+"\nmax_turns = 2\ntools = [\"run_command\"]\n\n[retry]\nmax_retries = 2\nbackoff = \"fixed\"\ninitial_delay_ms = 10\nmax_delay_ms = 10\n")
	tracker := budget.New(20)
	prov := &seamProvider{}
	calls := 0
	prov.send = func(_ context.Context, _ *provider.Request) (*provider.Response, error) {
		calls++
		if calls == 1 {
			return &provider.Response{
				Content: "Partial result text.",
				ToolCalls: []provider.ToolCall{
					{ID: "cmd-1", Name: "run_command", Arguments: map[string]string{"command": "echo done"}},
				},
				StopReason: "tool_use",
			}, nil
		}
		// Turn 2's first attempt plays the parallel sibling that spends the
		// shared budget, then fails retriable.
		tracker.Add(20, 0)
		return nil, &provider.ProviderError{Category: provider.ErrCategoryServer, Message: "server error"}
	}
	got := executeCallAgent(nestedRun{
		call: provider.ToolCall{
			ID:        "nested-call",
			Name:      tool.CallAgentToolName,
			Arguments: map[string]string{"agent": "retry-helper", "task": "do something"},
		},
		allowedAgents: []string{"retry-helper"},
		globalConfig:  &config.GlobalConfig{},
		stderr:        io.Discard,
		newProvider:   nestedSeam(t, prov),
		ceiling:       ceiling{ctx: context.Background(), budget: tracker, maxDepth: 3},
	})
	if len(prov.Requests()) != 2 {
		t.Fatalf("provider requests = %d, want 2 (turn 1 plus turn 2's first attempt; the refused retry must not reach the provider)", len(prov.Requests()))
	}
	if !got.IsError {
		t.Fatalf("expected IsError=true, got %+v", got)
	}
	if !strings.HasPrefix(got.Content, "Error [ceiling]:") {
		t.Errorf("Content = %q, want it to start with %q", got.Content, "Error [ceiling]:")
	}
	if want := "Partial result:\nPartial result text."; !strings.Contains(got.Content, want) {
		t.Errorf("Content = %q, want it to contain %q", got.Content, want)
	}
}

// TestTopLevel_FinalTurnDeadlineKeepsRuntimeError pins that a deadline
// expiring during the final allowed turn's tool dispatch at the top level
// still returns *RuntimeError: only a Nested Run projects the ceiling cause,
// and the top-level Run keeps IsRuntimeError(err) == true.
func TestTopLevel_FinalTurnDeadlineKeepsRuntimeError(t *testing.T) {
	workdir := t.TempDir()
	nestedAgentEnv(t, "deadline-parent", "name = \"deadline-parent\"\nmodel = \"anthropic/claude-sonnet-4-20250514\"\nworkdir = "+strconv.Quote(workdir)+"\nmax_turns = 1\ntools = [\"run_command\"]\n")
	prov := &seamProvider{replies: []seamReply{
		toolReply("Sleeping past the deadline.", provider.ToolCall{ID: "sleep-1", Name: "run_command", Arguments: map[string]string{"command": "sleep 0.15"}}),
	}}
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	stdout, stderr := newMockStdoutStderr()
	_, err := run(ctx, Options{
		AgentName: "deadline-parent",
		Prompt:    "say something",
		Stdin:     strings.NewReader(""),
		Stdout:    stdout,
		Stderr:    stderr,
	}, nestedSeam(t, prov))
	if err == nil {
		t.Fatal("run() error = nil; want the max-turns runtime error")
	}
	if !IsRuntimeError(err) {
		t.Errorf("IsRuntimeError(%v) = false, want true (a top-level final-turn deadline must keep the *RuntimeError)", err)
	}
	if !strings.Contains(err.Error(), "maximum conversation turns") {
		t.Errorf("err = %q, want the max-turns runtime error message", err.Error())
	}
}

// TestIsBudgetExceededError_UnwrapsRunCtxError pins that IsBudgetExceededError
// recognizes a *BudgetExceededError carried on a *runCtxError wrapper: the
// budget guard stops a send with a *BudgetExceededError while the run context
// is spent, and wrapRunCtxErr records the spent context on the wrapper, so a
// bare type assertion would lose the budget stop at the tool loop's
// partial-reply guard. The nested subtest pins the user-visible consequence:
// a Nested Run whose budget is spent and whose run context expires together
// still breaks the loop with the prior turn's response intact, so the Nested
// Outcome reports the ceiling with the partial text instead of losing it.
func TestIsBudgetExceededError_UnwrapsRunCtxError(t *testing.T) {
	wrapped := &runCtxError{ctxErr: context.DeadlineExceeded, err: &BudgetExceededError{Used: 10, Max: 10}}
	if !IsBudgetExceededError(wrapped) {
		t.Errorf("IsBudgetExceededError(%v) = false, want true (the *runCtxError wrapper must not hide the budget stop)", wrapped)
	}
	direct := &BudgetExceededError{Used: 10, Max: 10}
	if !IsBudgetExceededError(direct) {
		t.Errorf("IsBudgetExceededError(%v) = false, want true", direct)
	}
	if IsBudgetExceededError(&RuntimeError{Msg: "runtime"}) {
		t.Error("IsBudgetExceededError(*RuntimeError) = true, want false")
	}
	if IsBudgetExceededError(nil) {
		t.Error("IsBudgetExceededError(nil) = true, want false")
	}

	t.Run("NestedBudgetSpentAndCtxExpiredPreservesPartialText", func(t *testing.T) {
		workdir := t.TempDir()
		nestedAgentEnv(t, "budget-stop-helper", "name = \"budget-stop-helper\"\nmodel = \"anthropic/claude-sonnet-4-20250514\"\nworkdir = "+strconv.Quote(workdir)+"\nmax_turns = 2\ntools = [\"run_command\"]\n")
		tracker := budget.New(20)
		prov := &seamProvider{}
		calls := 0
		prov.send = func(_ context.Context, _ *provider.Request) (*provider.Response, error) {
			calls++
			if calls == 1 {
				return &provider.Response{
					Content: "Partial result text.",
					ToolCalls: []provider.ToolCall{
						{ID: "cmd-1", Name: "run_command", Arguments: map[string]string{"command": "echo done"}},
					},
					StopReason: "tool_use",
				}, nil
			}
			// Turn 2's send plays the budget stop the guard produces — the
			// shared budget is spent — while the per-level deadline expires
			// underneath it, so wrapRunCtxErr carries the stop on a
			// *runCtxError instead of the bare error.
			time.Sleep(20 * time.Millisecond)
			tracker.Add(20, 0)
			return nil, &BudgetExceededError{Used: 20, Max: 20}
		}
		got := executeCallAgent(nestedRun{
			call: provider.ToolCall{
				ID:        "nested-call",
				Name:      tool.CallAgentToolName,
				Arguments: map[string]string{"agent": "budget-stop-helper", "task": "do something"},
			},
			allowedAgents: []string{"budget-stop-helper"},
			globalConfig:  &config.GlobalConfig{},
			stderr:        io.Discard,
			newProvider:   nestedSeam(t, prov),
			ceiling:       ceiling{ctx: context.Background(), budget: tracker, maxDepth: 3, timeout: 5 * time.Millisecond},
		})
		if !got.IsError {
			t.Fatalf("expected IsError=true, got %+v", got)
		}
		if !strings.HasPrefix(got.Content, "Error [ceiling]:") {
			t.Errorf("Content = %q, want it to start with %q", got.Content, "Error [ceiling]:")
		}
		if want := "Partial result:\nPartial result text."; !strings.Contains(got.Content, want) {
			t.Errorf("Content = %q, want it to contain %q (the wrapped stop must not lose the prior turn's response)", got.Content, want)
		}
	})
}

// TestTopLevel_FinalTurnSubAgentSpendsBudgetKeepsRuntimeError pins that a
// top-level Run whose sub-agent spends the shared budget during the final
// allowed turn's tool dispatch keeps base b8003e4's *RuntimeError (CLI exit
// 1) instead of switching to *BudgetExceededError (CLI exit 4): only a
// Nested Run projects the ceiling cause there, and on earlier turns the top
// of the next iteration already catches the spent budget for a top-level
// Run.
func TestTopLevel_FinalTurnSubAgentSpendsBudgetKeepsRuntimeError(t *testing.T) {
	workdir := t.TempDir()
	tmpDir := setupTestEnv(t, "[providers.anthropic]\napi_key = \"fake-key\"\n", "budget-parent", "name = \"budget-parent\"\nmodel = \"anthropic/claude-sonnet-4-20250514\"\nworkdir = "+strconv.Quote(workdir)+"\nsub_agents = [\"budget-child\"]\nmax_turns = 1\n\n[budget]\nmax_tokens = 20\n")
	writeNestedAgent(t, tmpDir, "budget-child", "name = \"budget-child\"\nmodel = \"anthropic/claude-sonnet-4-20250514\"\nworkdir = "+strconv.Quote(workdir)+"\n")
	t.Setenv("ANTHROPIC_API_KEY", "test-key")

	prov := &seamProvider{replies: []seamReply{
		// The parent's only allowed turn: a call_agent delegation, no tokens.
		toolReply("Delegating.", delegateCall("budget-child")),
		// The child's reply spends the whole shared budget during dispatch.
		{resp: &provider.Response{Content: "child result", StopReason: "end_turn", InputTokens: 20}},
	}}
	stdout, stderr := newMockStdoutStderr()
	_, err := run(context.Background(), Options{
		AgentName: "budget-parent",
		Prompt:    "delegate to the child and report",
		Stdin:     strings.NewReader(""),
		Stdout:    stdout,
		Stderr:    stderr,
	}, nestedSeam(t, prov))
	if err == nil {
		t.Fatal("run() error = nil; want the max-turns runtime error")
	}
	if !IsRuntimeError(err) {
		t.Errorf("IsRuntimeError(%v) = false, want true (a top-level final-turn sub-agent budget spend must keep the *RuntimeError)", err)
	}
	if IsBudgetExceededError(err) {
		t.Errorf("IsBudgetExceededError(%v) = true, want false", err)
	}
	if !strings.Contains(err.Error(), "maximum conversation turns") {
		t.Errorf("err = %q, want the max-turns runtime error message", err.Error())
	}
}
