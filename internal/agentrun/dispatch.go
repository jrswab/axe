package agentrun

import (
	"context"
	"fmt"
	"io"
	"time"

	"github.com/jrswab/axe/internal/agent"
	"github.com/jrswab/axe/internal/artifact"
	"github.com/jrswab/axe/internal/budget"
	"github.com/jrswab/axe/internal/config"
	"github.com/jrswab/axe/internal/mcpclient"
	"github.com/jrswab/axe/internal/provider"
	"github.com/jrswab/axe/internal/tool"
)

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
	artifactDir     string
	artifactTracker *artifact.Tracker
	budgetTracker   *budget.BudgetTracker
	agentsDirs      []string
}

// executeToolCalls dispatches the turn's tool calls and returns their results
// in model order. When parallel is true and there are multiple calls, they
// run concurrently.
func (rs *runState) executeToolCalls(ctx context.Context, toolCalls []provider.ToolCall) ([]toolExecResult, *Failure) {
	results := make([]toolExecResult, len(toolCalls))

	agentsDir := ""
	if len(rs.agentsDirs) > 0 {
		agentsDir = rs.agentsDirs[0]
	}

	execOpts := tool.ExecuteOptions{
		AllowedAgents:        rs.cfg.SubAgents,
		ParentModel:          rs.cfg.Model,
		Depth:                rs.depth,
		MaxDepth:             rs.maxDepth,
		Timeout:              rs.cfg.SubAgentsConf.Timeout,
		GlobalConfig:         rs.globalCfg,
		MCPRouter:            rs.mcpRouter,
		Verbose:              rs.verbose,
		Stderr:               rs.stderr,
		BudgetTracker:        rs.budgetTracker,
		AgentsDir:            agentsDir,
		AgentsBase:           rs.workdir,
		AllowedHosts:         rs.cfg.AllowedHosts,
		ArtifactDir:          rs.artifactDir,
		ArtifactTracker:      rs.artifactTracker,
		DefaultArtifactWrite: rs.cfg.Artifacts.DefaultWrite,
	}

	ec := tool.ExecContext{
		Workdir:              rs.workdir,
		Stderr:               rs.stderr,
		Verbose:              rs.verbose,
		AllowedHosts:         rs.cfg.AllowedHosts,
		ArtifactDir:          rs.artifactDir,
		ArtifactTracker:      rs.artifactTracker,
		DefaultArtifactWrite: rs.cfg.Artifacts.DefaultWrite,
	}

	dispatch := func(call provider.ToolCall) toolExecResult {
		start := time.Now()
		var r provider.ToolResult
		if rs.mcpRouter != nil && rs.mcpRouter.Has(call.Name) {
			r = dispatchMCPToolCall(ctx, call, rs.mcpRouter, rs.verbose, rs.stderr)
		} else if call.Name == tool.CallAgentToolName {
			r = tool.ExecuteCallAgent(ctx, call, execOpts)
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
