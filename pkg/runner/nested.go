package runner

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/jrswab/axe/internal/agent"
	"github.com/jrswab/axe/internal/artifact"
	"github.com/jrswab/axe/internal/budget"
	"github.com/jrswab/axe/internal/config"
	"github.com/jrswab/axe/internal/provider"
	"github.com/jrswab/axe/internal/textutil"
	"github.com/jrswab/axe/internal/tool"
)

// newProviderFunc constructs a provider from resolved Provider connection
// settings. Run injects provider.Connect; tests inject a fake so a run can be
// exercised without an HTTP server and its resolved settings asserted.
type newProviderFunc func(settings provider.Settings) (provider.Provider, error)

// @anchor:agent-run:ceiling The Ceiling-shaped value a Nested Run request
// carries: remaining tokens (the parent's shared tracker), the per-level
// deadline, the remaining nesting depth and cancellation (the run context).
// It holds today's values and adds no tightening semantics; follow-up work
// replaces its internals without moving it out of the request.
type ceiling struct {
	// ctx is the cancellation signal the run observes, normally the parent
	// tool call's context.
	ctx context.Context
	// budget is the parent's token tracker, shared by the whole tree. Nil
	// means the run is unbudgeted.
	budget *budget.BudgetTracker
	// timeout is the per-level deadline. Zero means the run is only
	// cancellable, matching today's nested timeout behaviour.
	timeout time.Duration
	// depth is the nesting depth of the run this request starts.
	depth int
	// maxDepth is the root run's resolved nesting limit.
	maxDepth int
}

// nestedRun is the internal request for one Nested Run entered through
// call_agent. A Nested Run inherits none of the parent Options policy fields;
// only the values carried here cross the seam, including the run-wide
// TrustProjectAgents switch.
type nestedRun struct {
	call               provider.ToolCall
	allowedAgents      []string
	searchDirs         []string
	searchPlan         []agent.SearchDir
	agentsDir          string
	allowedHosts       []string
	trustProjectAgents bool
	globalConfig       *config.GlobalConfig
	verbose            bool
	stderr             io.Writer
	newProvider        newProviderFunc
	// parentArtifactTracker receives the persistent artifacts this Nested Run
	// must report to its parent, attributed to the sub-agent. It is nil when no
	// ancestor has an artifact tracker.
	parentArtifactTracker *artifact.Tracker
	// removedArtifactDirs lists the ancestors' auto-created artifact
	// directories that are removed when their runs end. A persistent artifact
	// directory inside one of them would be deleted under the parent's Result.
	removedArtifactDirs []string
	ceiling             ceiling
}

// nestedTemplate is what one Agent Run contributes to a child Nested Run
// request. Its ceiling depth is the current run's depth; the child runs one
// level deeper.
type nestedTemplate struct {
	agentsDir          string
	agentsBase         string
	allowedAgents      []string
	allowedHosts       []string
	trustProjectAgents bool
	globalConfig       *config.GlobalConfig
	verbose            bool
	stderr             io.Writer
	newProvider        newProviderFunc

	// parentArtifactTracker is the tracker this run's persistent nested
	// artifacts must reach. A Nested Run always forwards the tracker it
	// inherited from its parent straight down; a top-level run supplies its
	// own tracker, or a nestedReporter that copies persistent artifacts into
	// the run's Result.
	parentArtifactTracker *artifact.Tracker

	// removedArtifactDirs lists this run's and its ancestors' auto-created
	// artifact directories that are removed when those runs end.
	removedArtifactDirs []string

	ceiling ceiling
}

// request builds the Nested Run request for one call_agent tool call.
func (t nestedTemplate) request(ctx context.Context, call provider.ToolCall) nestedRun {
	ceil := t.ceiling
	ceil.ctx = ctx
	ceil.depth++
	return nestedRun{
		call:                  call,
		allowedAgents:         t.allowedAgents,
		searchDirs:            agent.BuildSearchDirs(t.agentsDir, t.agentsBase),
		searchPlan:            agent.BuildSearchDirsWithTrust(t.agentsDir, t.agentsBase),
		agentsDir:             t.agentsDir,
		allowedHosts:          t.allowedHosts,
		trustProjectAgents:    t.trustProjectAgents,
		globalConfig:          t.globalConfig,
		verbose:               t.verbose,
		stderr:                t.stderr,
		newProvider:           t.newProvider,
		parentArtifactTracker: t.parentArtifactTracker,
		removedArtifactDirs:   t.removedArtifactDirs,
		ceiling:               ceil,
	}
}

// @anchor:agent-run:nested Entry adapter for a Nested Run: validates the
// call_agent arguments, then executes the sub-agent through the shared
// execution core with the injected provider function and projects the Nested
// Outcome — the final text plus a closed cause — onto a tool result. It never
// writes stdout.
func executeCallAgent(nReq nestedRun) provider.ToolResult {
	ctx := nReq.ceiling.ctx
	args, err := tool.ValidateCallAgentArgs(nReq.call, nReq.allowedAgents)
	if err != nil {
		// Validation fails before an agent name is known: a config cause.
		return provider.ToolResult{CallID: nReq.call.ID, Content: "Error [config]: " + err.Error(), IsError: true}
	}

	if nReq.ceiling.depth > nReq.ceiling.maxDepth {
		return nestedError(nReq, args.Agent, "ceiling", fmt.Sprintf("maximum sub-agent depth (%d) reached", nReq.ceiling.maxDepth))
	}

	if nReq.verbose && nReq.stderr != nil {
		taskPreview := args.Task
		if len(taskPreview) > 80 {
			taskPreview = textutil.TruncateBytes(taskPreview, 80) + "..."
		}
		_, _ = fmt.Fprintf(nReq.stderr, "[sub-agent] Calling %q (depth %d) with task: %s\n", args.Agent, nReq.ceiling.depth, taskPreview)
	}

	// A spent shared budget refuses to start the run, before any provider
	// call: a ceiling cause.
	if nReq.ceiling.budget != nil && nReq.ceiling.budget.Exceeded() {
		return nestedError(nReq, args.Agent, "ceiling", "budget exceeded before first LLM call")
	}

	var userMessage string
	if strings.TrimSpace(args.Context) != "" {
		userMessage = fmt.Sprintf("Task: %s\n\nContext:\n%s", args.Task, args.Context)
	} else {
		userMessage = fmt.Sprintf("Task: %s", args.Task)
	}

	start := time.Now()

	// Isolation: only the agent name, prompt and I/O diagnostics are set. A
	// Nested Run inherits no ToolHook, ToolObserver, CommandEnv, APIKey,
	// BaseURL, Tools, MCPServers, MaxTurns, EmptyReply*, Stream, or its
	// parent's [retry] and params.response_format policy.
	opts := Options{
		AgentName:          args.Agent,
		Prompt:             userMessage,
		TrustProjectAgents: nReq.trustProjectAgents,
		// An empty reader keeps the parent's real stdin from being consumed.
		Stdin:   strings.NewReader(""),
		Verbose: nReq.verbose,
		Stderr:  nReq.stderr,
	}

	// A nested run finalizes inside execute: its auto-created artifacts are
	// removed and its memory entry committed before the Nested Outcome returns.
	result, _, err := execute(ctx, opts, nil, nReq.newProvider, &nReq)
	if err != nil {
		// A budget spent during a turn is a ceiling stop: the partial text is
		// kept for the parent model, but reported as an error.
		var budgetErr *BudgetExceededError
		if errors.As(err, &budgetErr) && result != nil {
			out := nestedError(nReq, args.Agent, "ceiling", budgetErr.Error())
			if strings.TrimSpace(result.Content) != "" {
				out.Content += "\n\nPartial result:\n" + result.Content
			}
			nestedCompleted(nReq, args.Agent, start, out.Content)
			return out
		}
		return nestedError(nReq, args.Agent, nestedCause(err), err.Error())
	}

	nestedCompleted(nReq, args.Agent, start, result.Content)
	return provider.ToolResult{CallID: nReq.call.ID, Content: result.Content}
}

func nestedCompleted(nReq nestedRun, agentName string, start time.Time, content string) {
	if nReq.verbose && nReq.stderr != nil {
		_, _ = fmt.Fprintf(nReq.stderr, "[sub-agent] %q completed in %dms (%d chars returned)\n", agentName, time.Since(start).Milliseconds(), len(content))
	}
}

// runCtxError records the run context's own error alongside the error the
// execution core produced. nestedCause reads ctxErr to tell a spent run
// context (ceiling or cancelled) from a provider transport timeout reported
// on a live context (runtime). Error reports only the inner error, keeping
// the projected message free of a duplicated context error.
type runCtxError struct {
	ctxErr error
	err    error
}

func (e *runCtxError) Error() string { return e.err.Error() }

func (e *runCtxError) Unwrap() error { return e.err }

// nestedCause classifies the error a Nested Run's execution core returned
// onto the closed cause set: cancelled for a cancelled run context, ceiling
// for the per-level deadline or a spent shared budget, config for a
// configuration failure, and runtime for everything else. A *runCtxError is
// authoritative for the run-context cause; a *provider.ProviderError without
// one means the run context was still live when the provider failed (for
// example a transport timeout matching context.DeadlineExceeded), which is a
// runtime failure.
func nestedCause(err error) string {
	var rce *runCtxError
	if errors.As(err, &rce) {
		switch rce.ctxErr {
		case context.Canceled:
			return "cancelled"
		case context.DeadlineExceeded:
			return "ceiling"
		}
	}
	if rce == nil {
		if _, ok := ProviderCategory(err); ok {
			return "runtime"
		}
	}
	switch {
	case errors.Is(err, context.Canceled):
		return "cancelled"
	case errors.Is(err, context.DeadlineExceeded):
		return "ceiling"
	case IsBudgetExceededError(err):
		return "ceiling"
	case IsConfigError(err):
		return "config"
	default:
		return "runtime"
	}
}

// nestedError creates an error ToolResult for a sub-agent failure, projecting
// the closed cause onto the content so the parent model can tell a
// ceiling stop from a config error, a runtime failure and a cancellation.
func nestedError(nReq nestedRun, agentName, cause, errMsg string) provider.ToolResult {
	if nReq.verbose && nReq.stderr != nil {
		_, _ = fmt.Fprintf(nReq.stderr, "[sub-agent] %q failed: %s\n", agentName, errMsg)
	}
	return provider.ToolResult{
		CallID:  nReq.call.ID,
		Content: fmt.Sprintf("Error [%s]: sub-agent %q failed - %s. You may retry or proceed without this result.", cause, agentName, errMsg),
		IsError: true,
	}
}

// effectiveAllowedHosts returns the allowed hosts for a Nested Run. A
// sub-agent that sets the key (even to an empty list) uses its own list; one
// that omits it inherits the parent's.
func effectiveAllowedHosts(subAgent, parent []string) []string {
	if subAgent == nil {
		return parent
	}
	return subAgent
}
