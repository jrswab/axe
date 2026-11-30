package agentrun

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
	"github.com/jrswab/axe/internal/memory"
	"github.com/jrswab/axe/internal/provider"
	"github.com/jrswab/axe/internal/resolve"
	"github.com/jrswab/axe/internal/tool"
	"github.com/jrswab/axe/internal/xdg"
)

// Parent is the input a Nested Run inherits from the run that calls it.
// Depth is the calling run's depth (0 for a top-level parent), and
// MaxDepth - Depth is the calling run's remaining depth: MaxDepth is the depth
// at which the caller can no longer delegate. Timeout is the calling run's own
// sub_agents_config.timeout, applied per call to each of its direct
// sub-agents; 0 means no per-call limit. A nil Stderr prints nothing.
// BudgetTracker is the calling run's budget: a Nested Run charges a child of
// it, and nil means no ancestor limit.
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
	// Construct is the provider constructor seam; nil uses the built-in
	// constructor for the sub-agent's model.
	Construct func(provider.Resolved) (provider.Provider, error)
}

// CallAgent runs one call_agent tool call as a Nested Run and returns its
// result for the parent. It never returns an error: failures travel in the
// result's Content with IsError set.
//
// @anchor:agentrun:integration Project a Nested Run's Outcome onto the call_agent tool result.
func CallAgent(ctx context.Context, call provider.ToolCall, opts Parent) provider.ToolResult {
	// Step 1: Extract arguments
	agentName := call.Arguments["agent"]
	task := call.Arguments["task"]

	// Step 2: Validate agent name
	if agentName == "" {
		return provider.ToolResult{
			CallID:  call.ID,
			Content: `call_agent error: "agent" argument is required`,
			IsError: true,
		}
	}

	// Step 3: Validate task
	if task == "" {
		return provider.ToolResult{
			CallID:  call.ID,
			Content: `call_agent error: "task" argument is required`,
			IsError: true,
		}
	}

	// Step 4: Validate agent is allowed
	allowed := false
	for _, a := range opts.AllowedAgents {
		if a == agentName {
			allowed = true
			break
		}
	}
	if !allowed {
		return provider.ToolResult{
			CallID:  call.ID,
			Content: fmt.Sprintf("call_agent error: agent %q is not in this agent's sub_agents list", agentName),
			IsError: true,
		}
	}

	// Step 5: Check depth limit
	if opts.Depth >= opts.MaxDepth {
		return provider.ToolResult{
			CallID:  call.ID,
			Content: fmt.Sprintf("call_agent error: maximum sub-agent depth (%d) reached", opts.Depth),
			IsError: true,
		}
	}

	// Verbose: log before sub-agent call
	if opts.Verbose && opts.Stderr != nil {
		taskPreview := task
		if len(taskPreview) > 80 {
			taskPreview = taskPreview[:80] + "..."
		}
		_, _ = fmt.Fprintf(opts.Stderr, "[sub-agent] Calling %q (depth %d) with task: %s\n", agentName, opts.Depth+1, taskPreview)
	}

	start := time.Now()
	o, plain := runNested(ctx, call, opts)
	if plain != nil {
		return *plain
	}

	// Project the Outcome: only Text and Err.Error() decide the result until
	// 005 adds the cause to the text.
	if o.Err != nil {
		return nestedErrorResult(call.ID, agentName, o.Err.Error(), opts)
	}
	if opts.Verbose && opts.Stderr != nil {
		_, _ = fmt.Fprintf(opts.Stderr, "[sub-agent] %q completed in %dms (%d chars returned)\n", agentName, time.Since(start).Milliseconds(), len(o.Text))
	}
	return provider.ToolResult{
		CallID:  call.ID,
		Content: o.Text,
		IsError: false,
	}
}

// nestedMaxDepth returns the depth at which a Nested Run started from opts
// can no longer delegate: its remaining depth is the caller's remaining depth
// minus one, lowered to own when own > 0 (t4 min rule; D1).
func nestedMaxDepth(opts Parent, own int) int {
	newDepth := opts.Depth + 1
	remaining := opts.MaxDepth - newDepth
	if own > 0 {
		remaining = min(remaining, own)
	}
	return newDepth + remaining
}

// ceilingContext bounds ctx to seconds after start when seconds > 0, and
// otherwise only adds a cancel. The earlier deadline always wins, so it never
// loosens ctx.
func ceilingContext(ctx context.Context, start time.Time, seconds int) (context.Context, context.CancelFunc) {
	if seconds > 0 {
		return context.WithDeadline(ctx, start.Add(time.Duration(seconds)*time.Second))
	}
	return context.WithCancel(ctx)
}

// nestedFailed is the Outcome of a Nested Run that failed during setup with
// msg as its whole text.
func nestedFailed(cause Cause, msg string) (Outcome, *provider.ToolResult) {
	return failed(&Failure{Cause: cause, Msg: msg}), nil
}

// runNested runs a validated call_agent call from the sub-agent load on and
// returns its Outcome. A non-nil ToolResult is the defensive tool-resolve
// failure, which CallAgent returns as is, without the wrapper.
func runNested(ctx context.Context, call provider.ToolCall, opts Parent) (Outcome, *provider.ToolResult) {
	// The direct parent's per-call timer starts when this call starts, so it
	// covers setup too (D3).
	start := time.Now()
	callCtx, cancel := ceilingContext(ctx, start, opts.Timeout)
	defer cancel()

	agentName := call.Arguments["agent"]
	task := call.Arguments["task"]
	taskContext := call.Arguments["context"]

	// Step 6: Load sub-agent config using parent's agents resolution context
	searchDirs := agent.BuildSearchDirs(opts.AgentsDir, opts.AgentsBase)
	cfg, err := agent.Load(agentName, searchDirs)
	if err != nil {
		return nestedFailed(CauseConfig, fmt.Sprintf("failed to load agent %q: %s", agentName, err))
	}

	// @anchor:agentrun:policy Derive a Nested Run's budget, deadline and remaining depth from what its parent has left; its own explicit settings only tighten them.
	// Step 6b: Ceilings. The sub-agent inherits what its parent has left; its
	// own explicit settings only tighten that.
	callCtx, cancelOwn := ceilingContext(callCtx, start, cfg.Timeout)
	defer cancelOwn()
	tracker := opts.BudgetTracker.Child(cfg.Budget.MaxTokens)
	maxDepth := nestedMaxDepth(opts, cfg.SubAgentsConf.MaxDepth)

	// Step 7: Validate the sub-agent's model early to keep today's check order
	// and wording; provider.Open parses it again below.
	if _, _, err := provider.ParseModel(cfg.Model); err != nil {
		return nestedFailed(CauseConfig, fmt.Sprintf("invalid model for agent %q: %s", agentName, err))
	}

	effectiveAllowedHosts := tool.EffectiveAllowedHosts(cfg.AllowedHosts, opts.AllowedHosts)

	// Step 8: Resolve sub-agent's working directory, files, skill, system prompt
	workdir, err := resolve.Workdir("", cfg.Workdir)
	if err != nil {
		return nestedFailed(CauseConfig, fmt.Sprintf("failed to resolve workdir for agent %q: %s", agentName, err))
	}

	files, err := resolve.Files(cfg.Files, workdir)
	if err != nil {
		return nestedFailed(CauseConfig, fmt.Sprintf("failed to resolve files for agent %q: %s", agentName, err))
	}

	configDir, err := xdg.GetConfigDir()
	if err != nil {
		return nestedFailed(CauseRuntime, fmt.Sprintf("failed to get config dir: %s", err))
	}

	skillContent, err := resolve.Skill(cfg.Skill, configDir)
	if err != nil {
		return nestedFailed(CauseConfig, fmt.Sprintf("failed to load skill for agent %q: %s", agentName, err))
	}

	systemPrompt := resolve.BuildSystemPrompt(cfg.SystemPrompt, skillContent, files)

	// Step 8b: Memory — load entries into system prompt
	if cfg.Memory.Enabled {
		memPath, memErr := memory.FilePath(agentName, cfg.Memory.Path)
		if memErr != nil {
			if opts.Verbose && opts.Stderr != nil {
				_, _ = fmt.Fprintf(opts.Stderr, "[sub-agent] Warning: failed to load memory for %q: %v\n", agentName, memErr)
			}
		} else {
			entries, memErr := memory.LoadEntries(memPath, cfg.Memory.LastN)
			if memErr != nil {
				if opts.Verbose && opts.Stderr != nil {
					_, _ = fmt.Fprintf(opts.Stderr, "[sub-agent] Warning: failed to load memory for %q: %v\n", agentName, memErr)
				}
			} else if entries != "" {
				systemPrompt += "\n\n---\n\n## Memory\n\n" + entries
			}

			memCount, memErr := memory.CountEntries(memPath)
			if memErr != nil {
				if opts.Verbose && opts.Stderr != nil {
					_, _ = fmt.Fprintf(opts.Stderr, "[sub-agent] Warning: failed to count memory entries for %q: %v\n", agentName, memErr)
				}
			} else if cfg.Memory.MaxEntries > 0 && memCount >= cfg.Memory.MaxEntries {
				if opts.Verbose && opts.Stderr != nil {
					_, _ = fmt.Fprintf(opts.Stderr, "[sub-agent] Warning: agent %q memory has %d entries (max_entries: %d). Run 'axe gc %s' to trim.\n", agentName, memCount, cfg.Memory.MaxEntries, agentName)
				}
			}
		}
	}

	// Step 9: Default a nil GlobalConfig. A typed nil inside the Settings
	// interface would bypass Open's nil-Settings handling.
	globalCfg := opts.GlobalConfig
	if globalCfg == nil {
		globalCfg = &config.GlobalConfig{}
	}

	// Step 10: Create provider
	prov, modelName, err := openProvider(provider.Setup{
		Model:     cfg.Model,
		Settings:  globalCfg,
		Retry:     cfg.Retry.ProviderRetry(opts.Verbose, opts.Stderr),
		Construct: opts.Construct,
	})
	if err != nil {
		var ce *provider.SetupConstructError
		if errors.As(err, &ce) {
			return nestedFailed(CauseRuntime, fmt.Sprintf("failed to create provider for agent %q: %s", agentName, ce.SafeMessage()))
		}
		return nestedFailed(CauseConfig, err.Error())
	}

	// Step 11: Build user message
	var userMessage string
	if strings.TrimSpace(taskContext) != "" {
		userMessage = fmt.Sprintf("Task: %s\n\nContext:\n%s", task, taskContext)
	} else {
		userMessage = fmt.Sprintf("Task: %s", task)
	}

	// Step 12: Build request
	req := newRequest(cfg, modelName, systemPrompt, []provider.Message{{Role: "user", Content: userMessage}})

	// Inject tools if sub-agent has sub_agents and depth allows
	newDepth := opts.Depth + 1
	if len(cfg.SubAgents) > 0 && newDepth < maxDepth {
		req.Tools = []provider.Tool{tool.CallAgentTool(cfg.SubAgents)}
	}

	// Resolve configured tools for the sub-agent
	registry := tool.NewRegistry()
	tool.RegisterAll(registry)
	if len(cfg.Tools) > 0 {
		resolvedTools, resolveErr := registry.Resolve(cfg.Tools)
		if resolveErr != nil {
			return Outcome{}, &provider.ToolResult{
				CallID:  call.ID,
				Content: fmt.Sprintf("failed to resolve tools for agent %q: %s", agentName, resolveErr),
				IsError: true,
			}
		}
		req.Tools = append(req.Tools, resolvedTools...)
	}

	mcpRouter, setupErr := connectMCP(callCtx, cfg.MCPServers, req, false, nil)
	if setupErr != nil {
		return nestedFailed(endedCause(callCtx, setupErr.mainFailure().Cause), setupErr.nestedDetail())
	}
	if mcpRouter != nil {
		defer func() { _ = mcpRouter.Close() }()
	}

	// Step 14: Run the shared turn loop (nested runs have no single-shot path)
	parallel := true
	if cfg.SubAgentsConf.Parallel != nil {
		parallel = *cfg.SubAgentsConf.Parallel
	}
	var agentsDirs []string
	if opts.AgentsDir != "" {
		agentsDirs = []string{opts.AgentsDir}
	}
	maxTurns := cfg.MaxTurns
	if maxTurns == 0 {
		maxTurns = defaultMaxConversationTurns
	}
	rs := &runState{
		cfg:                  cfg,
		globalCfg:            globalCfg,
		registry:             registry,
		mcpRouter:            mcpRouter,
		depth:                newDepth,
		maxDepth:             maxDepth,
		parallel:             parallel,
		verbose:              opts.Verbose,
		stderr:               opts.Stderr,
		workdir:              workdir,
		allowedHosts:         effectiveAllowedHosts,
		artifactDir:          opts.ArtifactDir,
		artifactTracker:      opts.ArtifactTracker,
		budgetTracker:        tracker,
		agentsDirs:           agentsDirs,
		maxTurns:             maxTurns,
		construct:            opts.Construct,
		nested:               true,
		subAgentTimeout:      cfg.SubAgentsConf.Timeout,
		defaultArtifactWrite: opts.DefaultArtifactWrite,
	}
	// Every request goes through the shared turn loop and is never streamed,
	// which covers the single-shot case too.
	lr := rs.turnLoop(callCtx, req, func() (*provider.Response, error) { return prov.Send(callCtx, req) })
	if lr.failure != nil {
		// D7: the loop failure's first verbose line; the projection prints
		// the second.
		if opts.Verbose && opts.Stderr != nil {
			_, _ = fmt.Fprintf(opts.Stderr, "[sub-agent] %q failed: %s\n", agentName, lr.failure)
		}
		return failed(lr.failure), nil
	}
	resp := lr.resp

	// Step 14b: Memory — append entry after successful response
	if cfg.Memory.Enabled {
		appendPath, appendErr := memory.FilePath(agentName, cfg.Memory.Path)
		if appendErr != nil {
			if opts.Verbose && opts.Stderr != nil {
				_, _ = fmt.Fprintf(opts.Stderr, "[sub-agent] Warning: failed to save memory for %q: %v\n", agentName, appendErr)
			}
		} else {
			if appendErr = memory.AppendEntry(appendPath, userMessage, resp.Content); appendErr != nil {
				if opts.Verbose && opts.Stderr != nil {
					_, _ = fmt.Fprintf(opts.Stderr, "[sub-agent] Warning: failed to save memory for %q: %v\n", agentName, appendErr)
				}
			}
		}
	}

	// Step 15: Return the Outcome; a budget spent after a provider call is a
	// ceiling with no Err, and its text still reaches the parent.
	cause := CauseOK
	if lr.budgetExceeded {
		cause = CauseCeiling
	}
	return Outcome{Text: resp.Content, Cause: cause}, nil
}

// nestedErrorResult creates an error ToolResult for a sub-agent failure.
func nestedErrorResult(callID, agentName, errMsg string, opts Parent) provider.ToolResult {
	if opts.Verbose && opts.Stderr != nil {
		_, _ = fmt.Fprintf(opts.Stderr, "[sub-agent] %q failed: %s\n", agentName, errMsg)
	}
	return provider.ToolResult{
		CallID:  callID,
		Content: fmt.Sprintf("Error: sub-agent %q failed - %s. You may retry or proceed without this result.", agentName, errMsg),
		IsError: true,
	}
}
