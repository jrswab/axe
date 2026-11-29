package agentrun

import (
	"context"
	"io"
	"time"

	"github.com/jrswab/axe/internal/agent"
	"github.com/jrswab/axe/internal/artifact"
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
	registry        *tool.Registry
	verbose         bool
	stderr          io.Writer
	workdir         string
	artifactDir     string
	artifactTracker *artifact.Tracker
}

// executeToolCalls dispatches the turn's tool calls and returns their results
// in model order.
func (rs *runState) executeToolCalls(ctx context.Context, toolCalls []provider.ToolCall) ([]toolExecResult, *Failure) {
	results := make([]toolExecResult, len(toolCalls))

	ec := tool.ExecContext{
		Workdir:              rs.workdir,
		Stderr:               rs.stderr,
		Verbose:              rs.verbose,
		AllowedHosts:         rs.cfg.AllowedHosts,
		ArtifactDir:          rs.artifactDir,
		ArtifactTracker:      rs.artifactTracker,
		DefaultArtifactWrite: rs.cfg.Artifacts.DefaultWrite,
	}

	for i, tc := range toolCalls {
		start := time.Now()
		var r provider.ToolResult
		result, dispatchErr := rs.registry.Dispatch(ctx, tc, ec)
		if dispatchErr != nil {
			r = provider.ToolResult{CallID: tc.ID, Content: dispatchErr.Error(), IsError: true}
		} else {
			r = result
		}
		results[i] = toolExecResult{Result: r, Duration: time.Since(start), Action: ToolAllow}
	}

	return results, nil
}
