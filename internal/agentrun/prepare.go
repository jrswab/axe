package agentrun

import (
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/jrswab/axe/internal/agent"
	"github.com/jrswab/axe/internal/config"
	"github.com/jrswab/axe/internal/memory"
	"github.com/jrswab/axe/internal/provider"
	"github.com/jrswab/axe/internal/resolve"
	"github.com/jrswab/axe/internal/toolname"
	"github.com/jrswab/axe/internal/xdg"
)

// defaultUserMessage is sent when no stdin content is piped.
const defaultUserMessage = "Execute the task described in your instructions."

// prepared holds the resolved inputs shared by Plan and Run.
type prepared struct {
	cfg            *agent.AgentConfig
	globalCfg      *config.GlobalConfig
	provName       string
	modelName      string
	workdir        string
	files          []resolve.FileContent
	skillContent   string
	systemPrompt   string
	memoryEntries  string
	userMessage    string
	timeout        int
	maxTokens      int
	maxDepth       int
	effectiveTools []string
	effectiveMCP   []agent.MCPServerConfig
}

// prepare runs the shared resolution steps in today's order and returns the
// first failure with today's message and wrapped error.
func prepare(spec Spec) (*prepared, *Failure) {
	stderr := spec.Stderr
	if stderr == nil {
		stderr = os.Stderr
	}

	// Step 1: Get current working directory for agent search
	cwd, err := os.Getwd()
	if err != nil {
		return nil, &Failure{Cause: CauseConfig, Msg: "failed to get working directory", Err: err}
	}

	// Step 2: Load agent config
	searchDirs := agent.BuildSearchDirs("", cwd)
	if len(spec.AgentsDirs) > 0 {
		searchDirs = append(spec.AgentsDirs, searchDirs...)
	}
	cfg, err := agent.Load(spec.AgentName, searchDirs)
	if err != nil {
		return nil, &Failure{Cause: CauseConfig, Msg: "failed to load agent", Err: err}
	}
	if spec.ToolHook != nil && len(cfg.SubAgents) > 0 {
		return nil, &Failure{Cause: CauseConfig, Msg: "tool hook is not supported with sub_agents"}
	}

	if err := agent.ValidateMCPServers(spec.MCPServers, "Options.MCPServers"); err != nil {
		return nil, &Failure{Cause: CauseConfig, Msg: "invalid MCP server configuration", Err: err}
	}
	for _, optionServer := range spec.MCPServers {
		for _, tomlServer := range cfg.MCPServers {
			if optionServer.Name == tomlServer.Name {
				return nil, &Failure{Cause: CauseConfig, Msg: fmt.Sprintf("MCP server name %q is in both mcp_servers and Options.MCPServers", optionServer.Name)}
			}
		}
	}
	validToolNames := toolname.ValidNames()
	for i, name := range spec.Tools {
		if !validToolNames[name] {
			return nil, &Failure{Cause: CauseConfig, Msg: fmt.Sprintf("unknown tool %q in Options.Tools[%d]", name, i)}
		}
	}
	if spec.MaxTurns < 0 {
		return nil, &Failure{Cause: CauseConfig, Msg: fmt.Sprintf("Options.MaxTurns must be non-negative, got %d", spec.MaxTurns)}
	}
	effectiveTools := cfg.Tools
	if spec.Tools != nil {
		effectiveTools = append([]string{}, spec.Tools...)
	}
	effectiveMCP := append(append([]agent.MCPServerConfig{}, cfg.MCPServers...), spec.MCPServers...)

	// Step 3: Apply overrides
	if spec.Model != "" {
		cfg.Model = spec.Model
	}
	if spec.Skill != "" {
		cfg.Skill = spec.Skill
	}

	// Step 4: Parse model
	provName, modelName, err := provider.ParseModel(cfg.Model)
	if err != nil {
		return nil, &Failure{Cause: CauseConfig, Msg: "invalid model", Err: err}
	}

	// Step 5: Load global config
	globalCfg, err := config.Load()
	if err != nil {
		return nil, &Failure{Cause: CauseConfig, Msg: "failed to load global config", Err: err}
	}

	// Step 6: Resolve working directory
	workdir, err := resolve.Workdir(spec.Workdir, cfg.Workdir)
	if err != nil {
		return nil, &Failure{Cause: CauseConfig, Msg: "failed to resolve working directory", Err: err}
	}

	// Step 7: Resolve file globs
	files, err := resolve.Files(cfg.Files, workdir)
	if err != nil {
		return nil, &Failure{Cause: CauseConfig, Msg: "failed to resolve files", Err: err}
	}

	// Step 8: Load skill
	configDir, err := xdg.GetConfigDir()
	if err != nil {
		return nil, &Failure{Cause: CauseConfig, Msg: "failed to get config directory", Err: err}
	}
	skillContent, err := resolve.Skill(cfg.Skill, configDir)
	if err != nil {
		return nil, &Failure{Cause: CauseConfig, Msg: "failed to load skill", Err: err}
	}

	// Step 9: Read stdin (only when not using pre-built messages)
	var stdinContent string
	var stdinErr error
	if len(spec.Messages) == 0 {
		if spec.Stdin != nil {
			data, readErr := io.ReadAll(spec.Stdin)
			if readErr != nil {
				stdinErr = fmt.Errorf("failed to read stdin: %w", readErr)
			} else {
				stdinContent = string(data)
			}
		} else {
			stdinContent, stdinErr = resolve.Stdin()
		}
		if stdinErr != nil {
			return nil, &Failure{Cause: CauseRuntime, Msg: "failed to read stdin", Err: stdinErr}
		}
	}

	// Step 10: Build system prompt
	systemPrompt := resolve.BuildSystemPrompt(cfg.SystemPrompt, skillContent, files)

	// Step 10b: Memory — load entries into system prompt
	var memoryEntries string
	if cfg.Memory.Enabled {
		memoryPath, memErr := memory.FilePath(spec.AgentName, cfg.Memory.Path)
		if memErr != nil {
			_, _ = fmt.Fprintf(stderr, "Warning: failed to load memory for %q: %v\n", spec.AgentName, memErr)
		} else {
			memoryEntries, memErr = memory.LoadEntries(memoryPath, cfg.Memory.LastN)
			if memErr != nil {
				_, _ = fmt.Fprintf(stderr, "Warning: failed to load memory for %q: %v\n", spec.AgentName, memErr)
			} else if memoryEntries != "" {
				systemPrompt += "\n\n---\n\n## Memory\n\n" + memoryEntries
			}

			memoryCount, memErr := memory.CountEntries(memoryPath)
			if memErr != nil {
				_, _ = fmt.Fprintf(stderr, "Warning: failed to load memory for %q: %v\n", spec.AgentName, memErr)
			} else if cfg.Memory.MaxEntries > 0 && memoryCount >= cfg.Memory.MaxEntries {
				_, _ = fmt.Fprintf(stderr, "Warning: agent %q memory has %d entries (max_entries: %d). Run 'axe gc %s' to trim.\n", spec.AgentName, memoryCount, cfg.Memory.MaxEntries, spec.AgentName)
			}
		}
	}

	// Step 11: Build user message (or use pre-built history)
	// Validate pre-built messages early before any provider setup.
	if len(spec.Messages) > 0 {
		if err := ValidateMessages(spec.Messages); err != nil {
			return nil, &Failure{Cause: CauseConfig, Msg: err.Error()}
		}
	}

	var userMessage string
	if len(spec.Messages) == 0 {
		userMessage = defaultUserMessage
		if strings.TrimSpace(spec.Prompt) != "" {
			userMessage = spec.Prompt
		} else if strings.TrimSpace(stdinContent) != "" {
			userMessage = stdinContent
		}
	}

	// Step 12: Resolve timeout
	timeout := 120
	if cfg.Timeout > 0 {
		timeout = cfg.Timeout
	}
	if spec.Timeout > 0 {
		timeout = spec.Timeout
	}

	effectiveMaxTokens := cfg.Budget.MaxTokens
	if spec.MaxTokens != nil {
		effectiveMaxTokens = *spec.MaxTokens
	}
	effectiveMaxDepth := 3
	if cfg.SubAgentsConf.MaxDepth > 0 && cfg.SubAgentsConf.MaxDepth <= 5 {
		effectiveMaxDepth = cfg.SubAgentsConf.MaxDepth
	}

	return &prepared{
		cfg:            cfg,
		globalCfg:      globalCfg,
		provName:       provName,
		modelName:      modelName,
		workdir:        workdir,
		files:          files,
		skillContent:   skillContent,
		systemPrompt:   systemPrompt,
		memoryEntries:  memoryEntries,
		userMessage:    userMessage,
		timeout:        timeout,
		maxTokens:      effectiveMaxTokens,
		maxDepth:       effectiveMaxDepth,
		effectiveTools: effectiveTools,
		effectiveMCP:   effectiveMCP,
	}, nil
}

// paramsLine renders the agent's model parameters for dry-run and verbose
// output.
func paramsLine(cfg *agent.AgentConfig) string {
	line := fmt.Sprintf("temperature=%g, max_tokens=%d", cfg.Params.Temperature, cfg.Params.MaxTokens)
	if cfg.Params.ResponseFormat.IsSet() {
		line += fmt.Sprintf(", response_format=%s", cfg.Params.ResponseFormat.Type)
	}
	if cfg.Params.ReasoningEffort != "" {
		line += fmt.Sprintf(", reasoning_effort=%s", cfg.Params.ReasoningEffort)
	}
	return line
}
