package agentrun

import (
	"context"
	"io"

	"github.com/jrswab/axe/internal/artifact"
	"github.com/jrswab/axe/internal/budget"
	"github.com/jrswab/axe/internal/config"
	"github.com/jrswab/axe/internal/provider"
	"github.com/jrswab/axe/internal/tool"
)

// Parent is the input a Nested Run inherits from the run that calls it.
// Depth is the calling run's depth (0 for a top-level parent). Timeout is the
// top-level sub_agents_config.timeout. A nil Stderr prints nothing, and a nil
// BudgetTracker means no limit.
type Parent struct {
	AllowedAgents        []string
	Depth                int
	MaxDepth             int
	Timeout              int
	GlobalConfig         *config.GlobalConfig
	Verbose              bool
	Stderr               io.Writer
	BudgetTracker        *budget.BudgetTracker
	AgentsDir            string // value of --agents-dir flag (may be empty)
	AgentsBase           string // parent agent's resolved workdir (for auto-discovery)
	AllowedHosts         []string
	ArtifactDir          string
	ArtifactTracker      *artifact.Tracker
	DefaultArtifactWrite bool
}

// CallAgent runs one call_agent tool call as a Nested Run and returns its
// result for the parent. It never returns an error: failures travel in the
// result's Content with IsError set.
//
// @anchor:agentrun:entry Run one call_agent tool call as a Nested Run and return its tool result to the parent.
func CallAgent(ctx context.Context, call provider.ToolCall, parent Parent) provider.ToolResult {
	return tool.ExecuteCallAgent(ctx, call, tool.ExecuteOptions{
		AllowedAgents:        parent.AllowedAgents,
		Depth:                parent.Depth,
		MaxDepth:             parent.MaxDepth,
		Timeout:              parent.Timeout,
		GlobalConfig:         parent.GlobalConfig,
		Verbose:              parent.Verbose,
		Stderr:               parent.Stderr,
		BudgetTracker:        parent.BudgetTracker,
		AgentsDir:            parent.AgentsDir,
		AgentsBase:           parent.AgentsBase,
		AllowedHosts:         parent.AllowedHosts,
		ArtifactDir:          parent.ArtifactDir,
		ArtifactTracker:      parent.ArtifactTracker,
		DefaultArtifactWrite: parent.DefaultArtifactWrite,
	})
}
