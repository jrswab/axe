package agentrun

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/jrswab/axe/internal/agent"
	"github.com/jrswab/axe/internal/artifact"
	"github.com/jrswab/axe/internal/config"
	"github.com/jrswab/axe/internal/memory"
	"github.com/jrswab/axe/internal/provider"
	"github.com/jrswab/axe/internal/resolve"
	"github.com/jrswab/axe/internal/toolname"
	"github.com/jrswab/axe/internal/xdg"
)

// defaultUserMessage is sent when no stdin content is piped.
const defaultUserMessage = "Execute the task described in your instructions."

// defaultMaxConversationTurns is the default safety limit for the conversation loop.
const defaultMaxConversationTurns = 50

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
	memoryPath     string
	memoryCount    int
	stdinContent   string
	userMessage    string
	timeout        int
	maxTokens      int
	maxDepth       int
	maxTurns       int
	effectiveTools []string
	effectiveMCP   []agent.MCPServerConfig

	artifactDir     string
	artifactTracker *artifact.Tracker
}

// nopCleanup is the cleanup of a run without a live artifact directory.
func nopCleanup() {}

// prepare runs the shared resolution steps in today's order and returns the
// first failure with today's message and wrapped error. When live is true it
// also sets up the artifact directory; the returned cleanup unsets
// AXE_ARTIFACT_DIR and removes or reports a generated directory. prepare runs
// cleanup itself before returning a later failure; on success the caller
// must run it. cleanup is never nil.
func prepare(spec Spec, live bool) (*prepared, func(), *Failure) {
	stderr := spec.Stderr
	if stderr == nil {
		stderr = os.Stderr
	}

	// Step 1: Get current working directory for agent search
	cwd, err := os.Getwd()
	if err != nil {
		return nil, nopCleanup, &Failure{Cause: CauseConfig, Msg: "failed to get working directory", Err: err}
	}

	// Step 2: Load agent config
	searchDirs := agent.BuildSearchDirs("", cwd)
	if len(spec.AgentsDirs) > 0 {
		searchDirs = append(append([]string(nil), spec.AgentsDirs...), searchDirs...)
	}
	cfg, err := agent.Load(spec.AgentName, searchDirs)
	if err != nil {
		return nil, nopCleanup, &Failure{Cause: CauseConfig, Msg: "failed to load agent", Err: err}
	}
	if spec.ToolHook != nil && len(cfg.SubAgents) > 0 {
		return nil, nopCleanup, &Failure{Cause: CauseConfig, Msg: "tool hook is not supported with sub_agents"}
	}

	if err := agent.ValidateMCPServers(spec.MCPServers, "Options.MCPServers"); err != nil {
		return nil, nopCleanup, &Failure{Cause: CauseConfig, Msg: "invalid MCP server configuration", Err: err}
	}
	for _, optionServer := range spec.MCPServers {
		for _, tomlServer := range cfg.MCPServers {
			if optionServer.Name == tomlServer.Name {
				return nil, nopCleanup, &Failure{Cause: CauseConfig, Msg: fmt.Sprintf("MCP server name %q is in both mcp_servers and Options.MCPServers", optionServer.Name)}
			}
		}
	}
	validToolNames := toolname.ValidNames()
	for i, name := range spec.Tools {
		if !validToolNames[name] {
			return nil, nopCleanup, &Failure{Cause: CauseConfig, Msg: fmt.Sprintf("unknown tool %q in Options.Tools[%d]", name, i)}
		}
	}
	if spec.MaxTurns < 0 {
		return nil, nopCleanup, &Failure{Cause: CauseConfig, Msg: fmt.Sprintf("Options.MaxTurns must be non-negative, got %d", spec.MaxTurns)}
	}
	if spec.MaxTokens != nil && *spec.MaxTokens < 0 {
		return nil, nopCleanup, &Failure{Cause: CauseConfig, Msg: fmt.Sprintf("Options.MaxTokens must be non-negative, got %d", *spec.MaxTokens)}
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

	maxConversationTurns := cfg.MaxTurns
	if spec.MaxTurns > 0 {
		maxConversationTurns = spec.MaxTurns
	}
	if maxConversationTurns == 0 {
		maxConversationTurns = defaultMaxConversationTurns
	}

	// Step 4: Parse model
	provName, modelName, err := provider.ParseModel(cfg.Model)
	if err != nil {
		return nil, nopCleanup, &Failure{Cause: CauseConfig, Msg: "invalid model", Err: err}
	}

	// Step 5: Load global config
	globalCfg, err := config.Load()
	if err != nil {
		return nil, nopCleanup, &Failure{Cause: CauseConfig, Msg: "failed to load global config", Err: err}
	}

	// Step 6: Resolve working directory
	workdir, err := resolve.Workdir(spec.Workdir, cfg.Workdir)
	if err != nil {
		return nil, nopCleanup, &Failure{Cause: CauseConfig, Msg: "failed to resolve working directory", Err: err}
	}

	// Artifact directory lifecycle (live runs only)
	cleanup := nopCleanup
	var artifactDir string
	var artifactTracker *artifact.Tracker
	if live {
		var f *Failure
		artifactDir, artifactTracker, cleanup, f = setupArtifacts(spec, cfg, workdir, stderr)
		if f != nil {
			return nil, nopCleanup, f
		}
	}
	fail := func(f *Failure) (*prepared, func(), *Failure) {
		cleanup()
		return nil, nopCleanup, f
	}

	// Step 7: Resolve file globs
	files, err := resolve.Files(cfg.Files, workdir)
	if err != nil {
		return fail(&Failure{Cause: CauseConfig, Msg: "failed to resolve files", Err: err})
	}

	// Step 8: Load skill
	configDir, err := xdg.GetConfigDir()
	if err != nil {
		return fail(&Failure{Cause: CauseConfig, Msg: "failed to get config directory", Err: err})
	}
	skillContent, err := resolve.Skill(cfg.Skill, configDir)
	if err != nil {
		return fail(&Failure{Cause: CauseConfig, Msg: "failed to load skill", Err: err})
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
			return fail(&Failure{Cause: CauseRuntime, Msg: "failed to read stdin", Err: stdinErr})
		}
	}

	// Step 10: Build system prompt
	systemPrompt := resolve.BuildSystemPrompt(cfg.SystemPrompt, skillContent, files)

	// Step 10b: Memory — load entries into system prompt
	var memoryEntries string
	var memoryPath string
	var memoryCount int
	if cfg.Memory.Enabled {
		var memErr error
		memoryPath, memErr = memory.FilePath(spec.AgentName, cfg.Memory.Path)
		if memErr != nil {
			_, _ = fmt.Fprintf(stderr, "Warning: failed to load memory for %q: %v\n", spec.AgentName, memErr)
		} else {
			memoryEntries, memErr = memory.LoadEntries(memoryPath, cfg.Memory.LastN)
			if memErr != nil {
				_, _ = fmt.Fprintf(stderr, "Warning: failed to load memory for %q: %v\n", spec.AgentName, memErr)
			} else if memoryEntries != "" {
				systemPrompt += "\n\n---\n\n## Memory\n\n" + memoryEntries
			}

			memoryCount, memErr = memory.CountEntries(memoryPath)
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
			return fail(&Failure{Cause: CauseConfig, Msg: err.Error()})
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
		memoryPath:      memoryPath,
		memoryCount:     memoryCount,
		stdinContent:    stdinContent,
		artifactDir:     artifactDir,
		artifactTracker: artifactTracker,
		maxTurns:        maxConversationTurns,
		cfg:             cfg,
		globalCfg:       globalCfg,
		provName:        provName,
		modelName:       modelName,
		workdir:         workdir,
		files:           files,
		skillContent:    skillContent,
		systemPrompt:    systemPrompt,
		memoryEntries:   memoryEntries,
		userMessage:     userMessage,
		timeout:         timeout,
		maxTokens:       effectiveMaxTokens,
		maxDepth:        effectiveMaxDepth,
		effectiveTools:  effectiveTools,
		effectiveMCP:    effectiveMCP,
	}, cleanup, nil
}

// setupArtifacts resolves the artifact directory, creates it and sets
// AXE_ARTIFACT_DIR. It returns four values: the directory, its tracker, a
// cleanup func and a Failure. When no directory is configured, the directory
// is empty, the tracker is nil and cleanup is a no-op.
func setupArtifacts(spec Spec, cfg *agent.AgentConfig, workdir string, stderr io.Writer) (string, *artifact.Tracker, func(), *Failure) {
	var artifactDir string
	var artifactIsAutoGenerated bool

	// Resolution order:
	// 1. --artifact-dir flag (if non-empty) → persistent
	// 2. TOML artifacts.dir (if non-empty and enabled) → persistent
	// 3. TOML artifacts.enabled = true with no dir → auto-generate
	// 4. None → inactive
	if spec.ArtifactDir != "" {
		expanded, expandErr := resolve.ExpandPath(spec.ArtifactDir)
		if expandErr != nil {
			return "", nil, nopCleanup, &Failure{Cause: CauseConfig, Msg: "failed to resolve --artifact-dir", Err: expandErr}
		}
		if !filepath.IsAbs(expanded) {
			expanded = filepath.Join(workdir, expanded)
		}
		artifactDir = expanded
	} else if cfg.Artifacts.Enabled && cfg.Artifacts.Dir != "" {
		expanded, expandErr := resolve.ExpandPath(cfg.Artifacts.Dir)
		if expandErr != nil {
			return "", nil, nopCleanup, &Failure{Cause: CauseConfig, Msg: "failed to resolve artifacts.dir", Err: expandErr}
		}
		if !filepath.IsAbs(expanded) {
			expanded = filepath.Join(workdir, expanded)
		}
		artifactDir = expanded
	} else if cfg.Artifacts.Enabled {
		// Auto-generate under XDG cache
		cacheDir, cacheErr := xdg.GetCacheDir()
		if cacheErr != nil {
			return "", nil, nopCleanup, &Failure{Cause: CauseConfig, Msg: "failed to get cache dir for artifacts", Err: cacheErr}
		}
		var randBytes [3]byte
		if _, randErr := rand.Read(randBytes[:]); randErr != nil {
			return "", nil, nopCleanup, &Failure{Cause: CauseRuntime, Msg: "failed to generate artifact run ID", Err: randErr}
		}
		runID := time.Now().Format("20060102T150405") + "-" + hex.EncodeToString(randBytes[:])
		artifactDir = filepath.Join(cacheDir, "artifacts", runID)
		artifactIsAutoGenerated = true
	}

	if artifactDir == "" {
		return "", nil, nopCleanup, nil
	}
	if mkErr := os.MkdirAll(artifactDir, 0o755); mkErr != nil {
		return "", nil, nopCleanup, &Failure{Cause: CauseRuntime, Msg: "failed to create artifact directory", Err: mkErr}
	}
	if setErr := os.Setenv("AXE_ARTIFACT_DIR", artifactDir); setErr != nil {
		return "", nil, nopCleanup, &Failure{Cause: CauseRuntime, Msg: "failed to set AXE_ARTIFACT_DIR", Err: setErr}
	}
	cleanup := func() {
		if artifactIsAutoGenerated {
			if spec.KeepArtifacts {
				_, _ = fmt.Fprintf(stderr, "artifacts preserved: %s\n", artifactDir)
			} else if removeErr := os.RemoveAll(artifactDir); removeErr != nil {
				_, _ = fmt.Fprintf(stderr, "Warning: failed to clean up artifact directory %q: %v\n", artifactDir, removeErr)
			}
		}
		_ = os.Unsetenv("AXE_ARTIFACT_DIR")
	}
	return artifactDir, artifact.NewTracker(), cleanup, nil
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
