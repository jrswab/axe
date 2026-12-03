package agentrun

import (
	"context"
	"errors"
	"fmt"
	"io"
	"maps"
	"time"

	"github.com/jrswab/axe/internal/agent"
	"github.com/jrswab/axe/internal/artifact"
	"github.com/jrswab/axe/internal/budget"
	"github.com/jrswab/axe/internal/config"
	"github.com/jrswab/axe/internal/mcpclient"
	"github.com/jrswab/axe/internal/provider"
	"github.com/jrswab/axe/internal/tool"
)

// observerPanicLine is the fixed stderr line for a recovered observer panic.
const observerPanicLine = "Warning: tool observer panicked"

// toolDenyText is the tool result of a denied call without host content.
const toolDenyText = "tool call denied by host policy"

// toolExecResult is one tool call's result, its dispatch duration and the
// effective action applied.
type toolExecResult struct {
	Result   provider.ToolResult
	Duration time.Duration
	Action   ToolAction
}

// runState holds what tool dispatch needs for one Run. It is built once per
// Run.
type runState struct {
	cfg             *agent.AgentConfig
	globalCfg       *config.GlobalConfig
	registry        *tool.Registry
	mcpRouter       *mcpclient.Router
	depth           int
	maxDepth        int
	parallel        bool
	verbose         bool
	stderr          io.Writer
	workdir         string
	allowedHosts    []string
	artifactDir     string
	artifactTracker *artifact.Tracker
	budgetTracker   *budget.BudgetTracker
	agentsDirs      []string
	hook            ToolHook
	maxTurns        int
	observer        ToolObserver
	streamEnabled   bool
	construct       func(provider.Resolved) (provider.Provider, error)
	// nested is true for a Nested Run: it prints no [mcp] routing or [turn N]
	// lines, fails with a ceiling when the budget is spent before its first
	// call, and passes no artifact routing to its own sub-agents.
	nested               bool
	subAgentTimeout      int
	defaultArtifactWrite bool
}

// executeToolCalls decides all calls before dispatching any and returns their
// results in model order. When parallel is true and there are multiple calls,
// allowed calls run concurrently.
func (rs *runState) executeToolCalls(ctx context.Context, toolCalls []provider.ToolCall) ([]toolExecResult, *Failure) {
	results := make([]toolExecResult, len(toolCalls))

	agentsDir := ""
	if len(rs.agentsDirs) > 0 {
		agentsDir = rs.agentsDirs[0]
	}

	parent := Parent{
		AllowedAgents: rs.cfg.SubAgents,
		Depth:         rs.depth,
		MaxDepth:      rs.maxDepth,
		Timeout:       rs.subAgentTimeout,
		GlobalConfig:  rs.globalCfg,
		Verbose:       rs.verbose,
		Stderr:        rs.stderr,
		BudgetTracker: rs.budgetTracker,
		AgentsDir:     agentsDir,
		AgentsBase:    rs.workdir,
		AllowedHosts:  rs.allowedHosts,
		Construct:     rs.construct,
	}
	// First-level sub-agents inherit the top-level artifact routing; deeper
	// ones get none.
	if !rs.nested {
		parent.ArtifactDir = rs.artifactDir
		parent.ArtifactTracker = rs.artifactTracker
		parent.DefaultArtifactWrite = rs.defaultArtifactWrite
	}

	ec := tool.ExecContext{
		Workdir:              rs.workdir,
		Stderr:               rs.stderr,
		Verbose:              rs.verbose,
		AllowedHosts:         rs.allowedHosts,
		ArtifactDir:          rs.artifactDir,
		ArtifactTracker:      rs.artifactTracker,
		DefaultArtifactWrite: rs.defaultArtifactWrite,
	}

	var handled []bool
	if rs.hook != nil {
		handled = make([]bool, len(toolCalls))
		for i, tc := range toolCalls {
			decision, err := callToolHook(ctx, rs.hook, ToolCall{ID: tc.ID, Name: tc.Name, Arguments: tc.Arguments})
			if ctx.Err() != nil {
				break
			}
			if err != nil {
				decision = ToolDecision{Action: ToolDeny}
			}
			r := provider.ToolResult{CallID: tc.ID, Content: toolDenyText, IsError: true}
			switch decision.Action {
			case ToolAllow:
				continue
			case ToolDeny:
				if decision.Content != "" {
					r.Content = decision.Content
				}
			case ToolStub:
				r.Content = decision.Content
				r.IsError = false
			default:
				decision.Action = ToolDeny
			}
			handled[i] = true
			results[i] = toolExecResult{Result: r, Action: decision.Action}
		}
		if err := ctx.Err(); err != nil {
			return nil, &Failure{Cause: endedCause(ctx, CauseRuntime), Msg: "tool hook: run canceled", Err: err}
		}
	}

	dispatch := func(call provider.ToolCall) toolExecResult {
		start := time.Now()
		var r provider.ToolResult
		if rs.mcpRouter != nil && rs.mcpRouter.Has(call.Name) {
			r = dispatchMCPToolCall(ctx, call, rs.mcpRouter, rs.verbose && !rs.nested, rs.stderr)
		} else if call.Name == tool.CallAgentToolName {
			r = CallAgent(ctx, call, parent)
		} else {
			result, dispatchErr := rs.registry.Dispatch(ctx, call, ec)
			if dispatchErr != nil {
				r = provider.ToolResult{CallID: call.ID, Content: dispatchErr.Error(), IsError: true}
			} else {
				r = result
			}
		}
		return toolExecResult{Result: r, Duration: time.Since(start), Action: ToolAllow}
	}

	if len(toolCalls) == 1 || !rs.parallel {
		for i, tc := range toolCalls {
			if handled != nil && handled[i] {
				continue
			}
			results[i] = dispatch(tc)
		}
		return results, nil
	}

	type indexedResult struct {
		index  int
		result toolExecResult
	}
	ch := make(chan indexedResult, len(toolCalls))
	for i, tc := range toolCalls {
		if handled != nil && handled[i] {
			ch <- indexedResult{index: i, result: results[i]}
			continue
		}
		go func(idx int, call provider.ToolCall) {
			ch <- indexedResult{index: idx, result: dispatch(call)}
		}(i, tc)
	}
	for range toolCalls {
		ir := <-ch
		results[ir.index] = ir.result
	}
	return results, nil
}

func dispatchMCPToolCall(ctx context.Context, tc provider.ToolCall, mcpRouter *mcpclient.Router, verbose bool, stderr io.Writer) provider.ToolResult {
	if verbose && stderr != nil {
		if serverName, ok := mcpRouter.ServerName(tc.Name); ok {
			_, _ = fmt.Fprintf(stderr, "[mcp] Routing tool %q to server %q\n", tc.Name, serverName)
		}
	}
	result, err := mcpRouter.Dispatch(ctx, tc)
	if err != nil {
		return provider.ToolResult{CallID: tc.ID, Content: err.Error(), IsError: true}
	}
	return result
}

// callToolHook calls the hook with a fresh copy of the call's arguments and
// turns a panic into an error, which denies the call.
func callToolHook(ctx context.Context, hook ToolHook, call ToolCall) (decision ToolDecision, err error) {
	call.Arguments = cloneArguments(call.Arguments)

	defer func() {
		if r := recover(); r != nil {
			err = errors.New("tool hook panicked")
		}
	}()
	return hook(ctx, call)
}

// cloneArguments returns a copy of args that is never nil, so a hook or
// observer always gets its own non-nil map.
func cloneArguments(args map[string]string) map[string]string {
	if args == nil {
		return map[string]string{}
	}
	return maps.Clone(args)
}

// callToolObserver delivers one event and turns a panic into the fixed
// stderr line, so delivery continues.
func callToolObserver(ctx context.Context, observer ToolObserver, ev ToolEvent, stderr io.Writer) {
	defer func() {
		if recover() != nil {
			_, _ = fmt.Fprintln(stderr, observerPanicLine)
		}
	}()
	observer(ctx, ev)
}
