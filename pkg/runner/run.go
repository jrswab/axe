package runner

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net"
	"os"
	"path/filepath"
	"runtime/debug"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/jrswab/axe/internal/agent"
	"github.com/jrswab/axe/internal/artifact"
	"github.com/jrswab/axe/internal/budget"
	"github.com/jrswab/axe/internal/config"
	"github.com/jrswab/axe/internal/emptyreply"
	"github.com/jrswab/axe/internal/envinterp"
	"github.com/jrswab/axe/internal/hostcheck"
	"github.com/jrswab/axe/internal/mcpclient"
	"github.com/jrswab/axe/internal/memory"
	"github.com/jrswab/axe/internal/pathguard"
	"github.com/jrswab/axe/internal/projecttrust"
	"github.com/jrswab/axe/internal/provider"
	"github.com/jrswab/axe/internal/refusal"
	"github.com/jrswab/axe/internal/resolve"
	"github.com/jrswab/axe/internal/tool"
	"github.com/jrswab/axe/internal/toolname"
	"github.com/jrswab/axe/internal/xdg"
)

// defaultUserMessage is sent when no stdin content is piped.
const defaultUserMessage = "Execute the task described in your instructions."

// defaultMaxConversationTurns is the default safety limit for the conversation loop.
const defaultMaxConversationTurns = 50

const maxToolOutputBytes = 1024

type toolExecResult struct {
	Result   provider.ToolResult
	Duration time.Duration
	Action   ToolAction
}

// Run executes an agent with the given options and returns the result.
func Run(ctx context.Context, opts Options) (*Result, error) {
	return run(ctx, opts, provider.Connect)
}

func mcpServerConfigs(in []MCPServer) []agent.MCPServerConfig {
	servers := make([]agent.MCPServerConfig, len(in))
	for i, server := range in {
		servers[i] = agent.MCPServerConfig{
			Name:      server.Name,
			URL:       server.URL,
			Transport: server.Transport,
			Headers:   maps.Clone(server.Headers),
		}
	}
	return servers
}

// effectiveMCPServer carries one MCP server plus its trust classification.
// TOML servers from an untrusted project config are untrusted; Options
// servers are always trusted.
type effectiveMCPServer struct {
	cfg       agent.MCPServerConfig
	untrusted bool
	field     string
}

// mcpHostResolver and mcpHostDialContext are test seams for the untrusted MCP
// host policy: they let tests supply DNS answers and a local dial target
// without real DNS lookups or external network access. Production uses
// net.DefaultResolver and the default dialer.
var (
	mcpHostResolver    hostcheck.Resolver = net.DefaultResolver
	mcpHostDialContext func(ctx context.Context, network, addr string) (net.Conn, error)
)

// commandSandboxAvailability is a test seam for the untrusted run_command
// policy: production queries the tool package's platform availability.
var commandSandboxAvailability = tool.CommandSandboxAvailable

// @anchor:agent-run:projection Entry adapter: projects the Result onto stdout
// (final text or JSON) and leaves dry-run presentation to the caller. Execution
// lives in execute; the injected provider function keeps the test seam. The
// projection runs while execute's artifact teardown is deferred: execute
// returns a finalize closure that commits memory (only when the projection
// succeeded) and tears the artifact directory down when run returns.
func run(ctx context.Context, opts Options, newProvider newProviderFunc) (result *Result, runErr error) {
	stdout := opts.Stdout
	if stdout == nil {
		stdout = os.Stdout
	}

	relay := &streamRelay{w: stdout}
	// writeErr records a failed final stdout write. Like a failed streamed
	// write (relay.err), it does not change Run's return value, but it
	// suppresses the memory commit: the caller never received the reply.
	var writeErr error
	execResult, finalize, execErr := execute(ctx, opts, relay, newProvider, nil)
	if finalize != nil {
		// The deferred finalize sees the projected error: a failed projection
		// (for example a JSON marshal error or a stdout write failure)
		// suppresses the memory commit, and the artifact teardown always runs.
		defer func() { finalize(errors.Join(runErr, relay.err, writeErr)) }()
	}
	if execResult == nil || execResult.DryRun {
		return execResult, execErr
	}
	result = execResult

	// JSON output or text. Streamed text already reached stdout through the
	// relay, so write the final content only when nothing was streamed.
	if opts.JSON {
		if result.ToolCallDetails == nil {
			result.ToolCallDetails = make([]ToolCallDetail, 0)
		}
		data, marshalErr := json.Marshal(result)
		if marshalErr != nil {
			return nil, &RuntimeError{Msg: "failed to marshal JSON output", Err: marshalErr}
		}
		_, writeErr = fmt.Fprintln(stdout, string(data))
	} else if relay.n == 0 && relay.err == nil {
		_, writeErr = io.WriteString(stdout, result.Content)
	}

	// A budget-exceeded run still projects its output before the error returns.
	if execErr != nil {
		return nil, execErr
	}
	return result, nil
}

// streamRelay forwards streamed text to the adapter's writer and counts the
// bytes, so the adapter can tell whether the final content already reached it.
// It keeps the first write error: the stream drain ignores write errors so the
// reply still assembles, and the adapter reads err to withhold the memory commit.
type streamRelay struct {
	w   io.Writer
	n   int
	err error
}

func (r *streamRelay) Write(p []byte) (int, error) {
	n, err := r.w.Write(p)
	r.n += n
	if err != nil && r.err == nil {
		r.err = err
	}
	return n, err
}

// syncWriter guards an io.Writer with a mutex so concurrent tool, retry and
// sub-agent diagnostics cannot race on the caller's writer — a plain
// *bytes.Buffer passed as Options.Stderr would otherwise race under -race.
type syncWriter struct {
	mu sync.Mutex
	w  io.Writer
}

func (s *syncWriter) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.w.Write(p)
}

// syncStderr wraps w so its writes are safe under concurrency. It is
// idempotent: a *syncWriter passes through unchanged.
func syncStderr(w io.Writer) io.Writer {
	if _, ok := w.(*syncWriter); ok {
		return w
	}
	return &syncWriter{w: w}
}

// @anchor:agent-run:execution Agent Run core: context resolution, provider
// setup, retry, conversation loop, tool dispatch, result assembly and memory
// append. Returns a Result without writing stdout, JSON or dry-run output;
// streamed text goes only to the injected streamOut writer. Alongside a
// top-level, non-dry-run Result it returns a finalize closure the caller must
// invoke with its projection error: finalize commits the memory entry when the
// projection succeeded and tears the artifact directory down either way.
//
// A nil nested runs a top-level Agent Run. A non-nil nested runs a Nested Run
// through this same core: the request's Ceiling replaces the timeout, budget
// and depth resolutions, the run resolves its artifact lifecycle from its own
// agent definition, and retry, response_format and streaming are resolved from
// the agent's own TOML, exactly as for a top-level run. A Nested Run's streamed
// text goes only to the injected streamOut writer, which its adapter keeps nil.
func execute(ctx context.Context, opts Options, streamOut io.Writer, newProvider newProviderFunc, nested *nestedRun) (result *Result, finalize func(projectErr error), runErr error) {
	start := time.Now()

	stderr := opts.Stderr
	if stderr == nil {
		stderr = os.Stderr
	}
	// Concurrent tool, retry and sub-agent diagnostics all write here; guard
	// the caller's writer so a plain *bytes.Buffer cannot race.
	stderr = syncStderr(stderr)

	// teardown owns the artifact directory lifecycle: unsetting
	// AXE_ARTIFACT_DIR and removing (or preserving) auto-created artifacts.
	// appendMemory commits this run's memory entry. Both are declared here so
	// the return dispatcher below captures them; the run assigns them later,
	// once the artifact directory and the task text resolve.
	var teardown func()
	var appendMemory func()
	// mcpRouter is assigned once the MCP servers resolve. The return
	// dispatcher below owns its lifecycle: a Nested Run, an early error or a
	// dry run closes it here; a top-level run's finalize closure hands the
	// close to the caller so a slow close cannot withhold the stdout/JSON
	// projection.
	var mcpRouter *mcpclient.Router
	// cancel owns the run context the execute body creates below (the
	// top-level timeout or a Nested Run's per-level deadline). The return
	// dispatcher cancels it: finalize cancels a top-level run's context after
	// the caller projects stdout, and the inline path cancels every other
	// exit, so no path leaks it past the return.
	var cancel context.CancelFunc

	// @anchor:agent-run:finalize Return dispatcher: a top-level, non-dry-run
	// Result hands its finalization to the caller, which projects stdout while
	// the auto-created artifacts still exist and AXE_ARTIFACT_DIR is still set,
	// then commits memory, tears the artifacts down through finalize, and
	// cancels the run context. Every other exit — Nested Runs, early errors,
	// dry runs — finalizes here, so nothing leaks past the return.
	defer func() {
		if result != nil && nested == nil && !result.DryRun {
			finalize = func(projectErr error) {
				if projectErr == nil && appendMemory != nil {
					appendMemory()
				}
				if teardown != nil {
					teardown()
				}
				if mcpRouter != nil {
					_ = mcpRouter.Close()
				}
				if cancel != nil {
					cancel()
				}
			}
			return
		}
		if runErr == nil && result != nil && appendMemory != nil {
			appendMemory()
		}
		if teardown != nil {
			teardown()
		}
		if mcpRouter != nil {
			_ = mcpRouter.Close()
		}
		if cancel != nil {
			cancel()
		}
	}()
	// A Nested Run keeps today's quiet verbose profile: its adapter prints the
	// sub-agent lines, but the shared core's per-run diagnostics stay Main-only.
	verboseRun := opts.Verbose && nested == nil

	// Step 1: Get current working directory for agent search
	cwd, err := os.Getwd()
	if err != nil {
		return nil, nil, &ConfigError{Msg: "failed to get working directory", Err: err}
	}

	// Step 2: Load agent config
	// A Nested Run loads its agent through the parent's search order instead
	// of the top-level working directory resolution. Explicit AgentsDirs are
	// trusted; <cwd>/axe/agents and <workdir>/axe/agents are untrusted project
	// discovery unless this run trusts project agents.
	trustProjectAgents := opts.TrustProjectAgents
	if nested != nil {
		trustProjectAgents = nested.trustProjectAgents
	}
	var searchPlan []agent.SearchDir
	if nested != nil {
		searchPlan = nested.searchPlan
	} else {
		for _, dir := range opts.AgentsDirs {
			searchPlan = append(searchPlan, agent.SearchDir{Path: dir})
		}
		searchPlan = append(searchPlan, agent.BuildSearchDirsWithTrust("", cwd)...)
	}
	cfg, source, err := agent.LoadWithSource(opts.AgentName, searchPlan)
	if err != nil {
		return nil, nil, &ConfigError{Msg: "failed to load agent", Err: err}
	}
	untrusted := source.Untrusted && !trustProjectAgents
	projectRoot := source.ProjectRoot
	if untrusted {
		// @anchor:config-trust:policy Reject env-expanded MCP headers and
		// non-public MCP hosts for untrusted auto-discovered project configs.
		if err := projecttrust.CheckMCPHeaders(cfg.MCPServers); err != nil {
			return nil, nil, &ConfigError{Msg: "agent config rejected", Err: err}
		}
		for i, server := range cfg.MCPServers {
			field := fmt.Sprintf("mcp_servers[%d].url", i)
			if err := projecttrust.CheckMCPHost(ctx, field, server.URL, mcpHostResolver); err != nil {
				return nil, nil, &ConfigError{Msg: "agent config rejected", Err: err}
			}
		}
	}
	if opts.ToolHook != nil && len(cfg.SubAgents) > 0 {
		return nil, nil, &ConfigError{Msg: "tool hook is not supported with sub_agents"}
	}

	if err := agent.ValidateMCPServers(mcpServerConfigs(opts.MCPServers), "Options.MCPServers"); err != nil {
		return nil, nil, &ConfigError{Msg: "invalid MCP server configuration", Err: err}
	}
	for _, optionServer := range opts.MCPServers {
		for _, tomlServer := range cfg.MCPServers {
			if optionServer.Name == tomlServer.Name {
				return nil, nil, &ConfigError{Msg: fmt.Sprintf("MCP server name %q is in both mcp_servers and Options.MCPServers", optionServer.Name)}
			}
		}
	}
	validToolNames := toolname.ValidNames()
	for i, name := range opts.Tools {
		if !validToolNames[name] {
			return nil, nil, &ConfigError{Msg: fmt.Sprintf("unknown tool %q in Options.Tools[%d]", name, i)}
		}
	}
	if opts.MaxTurns < 0 {
		return nil, nil, &ConfigError{Msg: fmt.Sprintf("Options.MaxTurns must be non-negative, got %d", opts.MaxTurns)}
	}
	if opts.EmptyReplyRetries < 0 {
		return nil, nil, &ConfigError{Msg: fmt.Sprintf("Options.EmptyReplyRetries must be non-negative, got %d", opts.EmptyReplyRetries)}
	}
	if opts.EmptyReplyMaxTokens < 0 {
		return nil, nil, &ConfigError{Msg: fmt.Sprintf("Options.EmptyReplyMaxTokens must be non-negative, got %d", opts.EmptyReplyMaxTokens)}
	}
	if err := validateCommandEnv(opts.CommandEnv); err != nil {
		return nil, nil, err
	}
	effectiveTools := cfg.Tools
	if opts.Tools != nil {
		effectiveTools = append([]string{}, opts.Tools...)
	}
	commandSandbox := cfg.CommandSandbox || opts.CommandSandbox
	if untrusted && slices.Contains(effectiveTools, toolname.RunCommand) {
		// @anchor:config-trust:policy Untrusted auto-discovered project configs
		// may use run_command only with the command sandbox forced on; the
		// config cannot disable it, and where the sandbox is unavailable the
		// config is refused at load with an error naming the field and trust
		// flag. A config that does not list run_command is unaffected.
		if err := commandSandboxAvailability(); err != nil {
			return nil, nil, &ConfigError{
				Msg: "agent config rejected",
				Err: projecttrust.Error(toolname.RunCommand, fmt.Sprintf("is listed by an untrusted project config, which requires the command sandbox, but the sandbox is unavailable: the untrusted-config policy forces the sandbox; the config cannot disable it: %v", err)),
			}
		}
		commandSandbox = true
	}
	var effectiveMCP []effectiveMCPServer
	for i, server := range cfg.MCPServers {
		effectiveMCP = append(effectiveMCP, effectiveMCPServer{
			cfg:       server,
			untrusted: untrusted,
			field:     fmt.Sprintf("mcp_servers[%d].url", i),
		})
	}
	for _, server := range mcpServerConfigs(opts.MCPServers) {
		effectiveMCP = append(effectiveMCP, effectiveMCPServer{cfg: server})
	}

	// Step 3: Apply overrides
	if opts.Model != "" {
		cfg.Model = opts.Model
	}
	if opts.Skill != "" {
		cfg.Skill = opts.Skill
	}

	maxConversationTurns := cfg.MaxTurns
	if opts.MaxTurns > 0 {
		maxConversationTurns = opts.MaxTurns
	}
	if maxConversationTurns == 0 {
		maxConversationTurns = defaultMaxConversationTurns
	}
	emptyRetries := cfg.Params.EmptyReplyRetries
	if opts.EmptyReplyRetries > 0 {
		emptyRetries = opts.EmptyReplyRetries
	}
	emptyMaxTokens := cfg.Params.EmptyReplyMaxTokens
	if opts.EmptyReplyMaxTokens > 0 {
		emptyMaxTokens = opts.EmptyReplyMaxTokens
	}

	// Step 4: Parse model
	provName, modelName, err := parseModel(cfg.Model)
	if err != nil {
		return nil, nil, &ConfigError{Msg: "invalid model", Err: err}
	}

	// Step 5: Load global config. A Nested Run reuses the parent's loaded config,
	// as before the move, instead of reading it again.
	var globalCfg *config.GlobalConfig
	if nested != nil && nested.globalConfig != nil {
		globalCfg = nested.globalConfig
	} else {
		globalCfg, err = config.Load()
		if err != nil {
			return nil, nil, &ConfigError{Msg: "failed to load global config", Err: err}
		}
	}

	// Step 6: Resolve working directory
	var untrustedWorkdir string
	if untrusted && cfg.Workdir != "" {
		untrustedWorkdir, err = projecttrust.ResolvePath("workdir", projectRoot, projectRoot, cfg.Workdir)
		if err != nil {
			return nil, nil, &ConfigError{Msg: "agent config rejected", Err: err}
		}
	}
	var workdir string
	switch {
	case opts.Workdir != "":
		workdir, err = resolve.Workdir(opts.Workdir, cfg.Workdir)
	case untrusted && cfg.Workdir != "":
		workdir = untrustedWorkdir
	case untrusted:
		// An untrusted config and its caller both omitted workdir: default to
		// the project root, not the process cwd (which can differ for nested runs).
		workdir = projectRoot
	default:
		workdir, err = resolve.Workdir("", cfg.Workdir)
	}
	if err != nil {
		return nil, nil, &ConfigError{Msg: "failed to resolve working directory", Err: err}
	}

	var untrustedArtifactDir string
	if untrusted && cfg.Artifacts.Enabled && cfg.Artifacts.Dir != "" {
		untrustedArtifactDir, err = projecttrust.ResolvePath("artifacts.dir", projectRoot, workdir, cfg.Artifacts.Dir)
		if err != nil {
			return nil, nil, &ConfigError{Msg: "agent config rejected", Err: err}
		}
	}

	// @anchor:agent-run:artifacts Every Agent Run, top-level or Nested,
	// resolves its artifact lifecycle from its own agent definition. A top-level
	// run also accepts the --artifact-dir and --keep-artifacts overrides; a
	// Nested Run does not. A nested auto-created directory is always ephemeral,
	// and only persistent nested artifacts cross to the parent Result.
	var artifactDir string
	var artifactIsAutoGenerated bool
	var artifactTracker *artifact.Tracker
	var defaultArtifactWrite bool
	// nestedReporter collects persistent nested artifacts for a top-level run
	// that has no artifact directory of its own.
	var nestedReporter *artifact.Tracker

	defaultArtifactWrite = cfg.Artifacts.DefaultWrite

	// Resolution order:
	// 1. --artifact-dir flag (top-level only, if non-empty) → persistent
	// 2. TOML artifacts.dir (if non-empty and enabled) → persistent
	// 3. TOML artifacts.enabled = true with no dir → auto-generate
	// 4. None → inactive
	if !opts.DryRun {
		if nested == nil && opts.ArtifactDir != "" {
			expanded, expandErr := resolve.ExpandPath(opts.ArtifactDir)
			if expandErr != nil {
				return nil, nil, &ConfigError{Msg: "failed to resolve --artifact-dir", Err: expandErr}
			}
			if !filepath.IsAbs(expanded) {
				expanded = filepath.Join(workdir, expanded)
			}
			artifactDir = expanded
		} else if cfg.Artifacts.Enabled && cfg.Artifacts.Dir != "" {
			expanded, expandErr := resolve.ExpandPath(cfg.Artifacts.Dir)
			if expandErr != nil {
				return nil, nil, &ConfigError{Msg: "failed to resolve artifacts.dir", Err: expandErr}
			}
			if untrusted {
				expanded = untrustedArtifactDir
			} else if !filepath.IsAbs(expanded) {
				expanded = filepath.Join(workdir, expanded)
			}
			// @anchor:agent-run:artifact-containment A Nested Run's persistent
			// directory must outlive the run tree: reject one inside an
			// ancestor's auto-created directory, which that ancestor removes
			// before its Result reaches the caller.
			if nested != nil {
				if root, inside := withinAnyDir(expanded, nested.removedArtifactDirs); inside {
					return nil, nil, &ConfigError{Msg: fmt.Sprintf("artifacts.dir %q is inside the auto-created artifact directory %q, which is removed when its run ends; choose a directory outside it", expanded, root)}
				}
			}
			artifactDir = expanded
		} else if cfg.Artifacts.Enabled {
			// Auto-generate under XDG cache
			cacheDir, cacheErr := xdg.GetCacheDir()
			if cacheErr != nil {
				return nil, nil, &ConfigError{Msg: "failed to get cache dir for artifacts", Err: cacheErr}
			}
			var randBytes [3]byte
			if _, randErr := rand.Read(randBytes[:]); randErr != nil {
				return nil, nil, &RuntimeError{Msg: "failed to generate artifact run ID", Err: randErr}
			}
			runID := time.Now().Format("20060102T150405") + "-" + hex.EncodeToString(randBytes[:])
			artifactDir = filepath.Join(cacheDir, "artifacts", runID)
			artifactIsAutoGenerated = true
		}

		if artifactDir != "" {
			if mkErr := os.MkdirAll(artifactDir, 0o755); mkErr != nil {
				return nil, nil, &RuntimeError{Msg: "failed to create artifact directory", Err: mkErr}
			}
			artifactTracker = artifact.NewTracker()

			// @anchor:agent-run:artifact-report A Nested Run with a persistent
			// artifact directory reports its recorded entries into the parent's
			// tracker as soon as this run returns, attributed to this sub-agent.
			// Deferring the copy (instead of doing it at result assembly) keeps
			// the failure and budget-stopped paths attributed too.
			if nested != nil && !artifactIsAutoGenerated && nested.parentArtifactTracker != nil {
				parentTracker := nested.parentArtifactTracker
				agentName := opts.AgentName
				defer func() {
					for _, entry := range artifactTracker.Entries() {
						entry.Agent = agentName
						parentTracker.Record(entry)
					}
				}()
			}

			// Only a top-level Agent Run publishes AXE_ARTIFACT_DIR. A Nested Run
			// must not mutate the process environment: it would overwrite the
			// parent's value, and parallel nested runs would race. Nothing inside
			// the run reads the variable; tools receive artifactDir directly.
			if nested == nil {
				if setErr := os.Setenv("AXE_ARTIFACT_DIR", artifactDir); setErr != nil {
					return nil, nil, &RuntimeError{Msg: "failed to set AXE_ARTIFACT_DIR", Err: setErr}
				}
			}

			// @anchor:agent-run:artifact-teardown teardown owns the artifact
			// directory lifecycle: a top-level run unsets AXE_ARTIFACT_DIR, and an
			// auto-created directory is removed unless a top-level
			// --keep-artifacts preserves it (a nested auto-created directory is
			// always ephemeral: --keep-artifacts is a top-level flag). The
			// dispatcher at the top of execute decides whether teardown runs at
			// this return or inside the finalize handed to the caller.
			if nested == nil || artifactIsAutoGenerated {
				teardown = func() {
					if nested == nil {
						_ = os.Unsetenv("AXE_ARTIFACT_DIR")
					}
					if artifactIsAutoGenerated {
						if nested == nil && opts.KeepArtifacts {
							_, _ = fmt.Fprintf(stderr, "artifacts preserved: %s\n", artifactDir)
						} else if removeErr := os.RemoveAll(artifactDir); removeErr != nil {
							_, _ = fmt.Fprintf(stderr, "Warning: failed to clean up artifact directory %q: %v\n", artifactDir, removeErr)
						}
					}
				}
			}
		}
	}

	if nested == nil && artifactTracker == nil {
		nestedReporter = artifact.NewTracker()
	}

	// Step 7: Resolve file globs
	var files []resolve.FileContent
	if untrusted {
		files, err = resolve.FilesWithin(cfg.Files, workdir, projectRoot)
		if err != nil {
			if errors.Is(err, pathguard.ErrEscapesRoot) {
				return nil, nil, &ConfigError{Msg: "agent config rejected", Err: projecttrust.FieldError("files", err)}
			}
			return nil, nil, &ConfigError{Msg: "failed to resolve files", Err: err}
		}
	} else {
		files, err = resolve.Files(cfg.Files, workdir)
		if err != nil {
			return nil, nil, &ConfigError{Msg: "failed to resolve files", Err: err}
		}
	}

	// Step 8: Load skill
	configDir, err := xdg.GetConfigDir()
	if err != nil {
		return nil, nil, &ConfigError{Msg: "failed to get config directory", Err: err}
	}
	var skillContent string
	// Options.Skill is caller-provided and trusted; only a TOML skill value
	// from an untrusted project config is confined to the project root.
	confinedSkill := untrusted && opts.Skill == ""
	if confinedSkill {
		skillContent, err = resolve.SkillWithin(cfg.Skill, configDir, projectRoot)
	} else {
		skillContent, err = resolve.Skill(cfg.Skill, configDir)
	}
	if err != nil {
		if confinedSkill && errors.Is(err, pathguard.ErrEscapesRoot) {
			return nil, nil, &ConfigError{Msg: "agent config rejected", Err: projecttrust.FieldError("skill", err)}
		}
		return nil, nil, &ConfigError{Msg: "failed to load skill", Err: err}
	}

	// Step 9: Read stdin (only when not using pre-built messages)
	var stdinContent string
	var stdinErr error
	if len(opts.Messages) == 0 {
		if opts.Stdin != nil {
			data, readErr := io.ReadAll(opts.Stdin)
			if readErr != nil {
				stdinErr = fmt.Errorf("failed to read stdin: %w", readErr)
			} else {
				stdinContent = string(data)
			}
		} else {
			stdinContent, stdinErr = resolve.Stdin()
		}
		if stdinErr != nil {
			return nil, nil, &RuntimeError{Msg: "failed to read stdin", Err: stdinErr}
		}
	}

	// Step 10: Build system prompt
	systemPrompt := resolve.BuildSystemPrompt(cfg.SystemPrompt, skillContent, files)

	// Step 10b: Memory — load entries into system prompt
	memoryCustomPath := cfg.Memory.Path
	var confinedMemoryPath string
	memoryPathConfined := false
	if untrusted && memoryCustomPath != "" {
		resolved, memErr := projecttrust.ResolvePath("memory.path", projectRoot, projectRoot, memoryCustomPath)
		if memErr != nil {
			return nil, nil, &ConfigError{Msg: "agent config rejected", Err: memErr}
		}
		confinedMemoryPath = resolved
		memoryPathConfined = true
	}
	var memoryEntries string
	var memoryPath string
	var memoryCount int
	if cfg.Memory.Enabled {
		var memErr error
		switch {
		case memoryPathConfined && confinedMemoryPath != "":
			memoryPath = confinedMemoryPath
		case memoryPathConfined:
			// An untrusted path such as "$UNSET_VAR" expands to empty; keep
			// the default memory path rather than re-expanding the raw value.
			memoryPath, memErr = memory.FilePath(opts.AgentName, "")
		default:
			memoryPath, memErr = memory.FilePath(opts.AgentName, memoryCustomPath)
		}
		if memErr != nil {
			writeMemoryDiagnostic(stderr, nested != nil, opts.Verbose, "Warning: failed to load memory for %q: %v\n", opts.AgentName, memErr)
		} else {
			memoryEntries, memErr = memory.LoadEntries(memoryPath, cfg.Memory.LastN)
			if memErr != nil {
				writeMemoryDiagnostic(stderr, nested != nil, opts.Verbose, "Warning: failed to load memory for %q: %v\n", opts.AgentName, memErr)
			} else if memoryEntries != "" {
				systemPrompt += "\n\n---\n\n## Memory\n\n" + memoryEntries
			}

			memoryCount, memErr = memory.CountEntries(memoryPath)
			if memErr != nil {
				writeMemoryDiagnostic(stderr, nested != nil, opts.Verbose, "Warning: failed to load memory for %q: %v\n", opts.AgentName, memErr)
			} else if cfg.Memory.MaxEntries > 0 && memoryCount >= cfg.Memory.MaxEntries {
				// A Nested Run prints this advisory only when verbose, prefixed
				// with [sub-agent], as it did before the move.
				writeMemoryDiagnostic(stderr, nested != nil, opts.Verbose, "Warning: agent %q memory has %d entries (max_entries: %d). Run 'axe gc %s' to trim.\n", opts.AgentName, memoryCount, cfg.Memory.MaxEntries, opts.AgentName)
			}
		}
	}

	// Step 11: Build user message (or use pre-built history)
	// Validate pre-built messages early before any provider setup.
	if len(opts.Messages) > 0 {
		if err := validateMessages(opts.Messages); err != nil {
			return nil, nil, err
		}
	}

	var userMessage string
	if len(opts.Messages) > 0 {
		// skip Prompt/Stdin/default resolution
		userMessage = ""
	} else {
		userMessage = defaultUserMessage
		if strings.TrimSpace(opts.Prompt) != "" {
			userMessage = opts.Prompt
		} else if strings.TrimSpace(stdinContent) != "" {
			userMessage = stdinContent
		}
	}

	// Step 12: Resolve timeout
	timeout := 120
	if cfg.Timeout > 0 {
		timeout = cfg.Timeout
	}
	if opts.Timeout > 0 {
		timeout = opts.Timeout
	}
	if nested != nil {
		// A Nested Run uses the per-level deadline carried by its Ceiling
		// instead of its own timeout setting. The deadline is applied after
		// provider and MCP setup, around the conversation, as before the move.
		timeout = int(nested.ceiling.timeout / time.Second)
	}

	// Pre-compute values needed for dry-run and execution
	effectiveMaxTokens := cfg.Budget.MaxTokens
	if opts.MaxTokens != nil {
		effectiveMaxTokens = *opts.MaxTokens
	}
	effectiveMaxDepth := 3
	if cfg.SubAgentsConf.MaxDepth > 0 && cfg.SubAgentsConf.MaxDepth <= 5 {
		effectiveMaxDepth = cfg.SubAgentsConf.MaxDepth
	}

	// Step 13: Dry-run
	if opts.DryRun {
		streamVal := opts.Stream || cfg.Stream
		paramsLine := fmt.Sprintf("temperature=%g, max_tokens=%d", cfg.Params.Temperature, cfg.Params.MaxTokens)
		if cfg.Params.ResponseFormat.IsSet() {
			paramsLine += fmt.Sprintf(", response_format=%s", cfg.Params.ResponseFormat.Type)
		}
		if cfg.Params.ReasoningEffort != "" {
			paramsLine += fmt.Sprintf(", reasoning_effort=%s", cfg.Params.ReasoningEffort)
		}
		filePaths := make([]string, len(files))
		for i, f := range files {
			filePaths[i] = f.Path
		}
		parallel := true
		if cfg.SubAgentsConf.Parallel != nil {
			parallel = *cfg.SubAgentsConf.Parallel
		}
		mcpServers := make([]string, len(effectiveMCP))
		for i, entry := range effectiveMCP {
			s := entry.cfg
			mcpServers[i] = fmt.Sprintf("%s: %s (%s)", s.Name, s.URL, s.Transport)
		}
		dryRunUserMessage := userMessage
		if len(opts.Messages) > 0 {
			dryRunUserMessage = "(pre-built message history)"
		}
		return &Result{
			Content: "",
			DryRun:  true,
			DryRunInfo: &DryRunInfo{
				Model:           fmt.Sprintf("%s/%s", provName, modelName),
				Workdir:         workdir,
				Timeout:         timeout,
				Params:          paramsLine,
				Budget:          effectiveMaxTokens,
				Stream:          streamVal,
				SystemPrompt:    systemPrompt,
				Skill:           skillContent,
				Files:           filePaths,
				UserMessage:     dryRunUserMessage,
				Memory:          memoryEntries,
				MemoryEnabled:   cfg.Memory.Enabled,
				Tools:           effectiveTools,
				MCPServers:      mcpServers,
				SubAgents:       cfg.SubAgents,
				MaxDepth:        effectiveMaxDepth,
				Parallel:        parallel,
				SubAgentTimeout: cfg.SubAgentsConf.Timeout,
				MessageCount:    len(opts.Messages),
			},
			DurationMs: time.Since(start).Milliseconds(),
		}, nil, nil
	}

	if nested == nil {
		// The dispatcher's finalize closure cancels this context after the
		// caller projects stdout, so the timeout cannot truncate the
		// projection (see the @anchor:agent-run:finalize dispatcher). The
		// local cancel feeds the hoisted variable the dispatcher owns.
		timeoutCtx, timeoutCancel := context.WithTimeout(ctx, time.Duration(timeout)*time.Second)
		ctx = timeoutCtx
		cancel = timeoutCancel
	}

	// Step 14-15: Connect the provider.
	// @anchor:provider:configuration Main and Nested Runs connect through the
	// same Provider connection, so Bedrock region validation and AWS credential
	// setup match; only a Nested Bedrock setup error is cleaned up here.
	settings, err := provider.Resolve(cfg.Model, globalCfg.Providers[provName], os.Getenv, provider.Overrides{APIKey: opts.APIKey, BaseURL: opts.BaseURL})
	if err != nil {
		return nil, nil, providerSetupError(err, nested != nil && provName == "bedrock")
	}
	prov, err := newProvider(settings)
	if err != nil {
		return nil, nil, providerSetupError(err, nested != nil && provName == "bedrock")
	}

	// @anchor:provider:budget The budget guard sits under the retry decorator:
	// a backoff retry from a spent shared budget never reaches the wire,
	// because the guard refuses it with a non-retryable BudgetExceededError
	// that stops RetryProvider immediately.
	tracker := budget.New(effectiveMaxTokens)
	if nested != nil && nested.ceiling.budget != nil {
		// The Ceiling's remaining-tokens value is the parent's shared tracker,
		// so nested usage counts against one tree-wide budget as before.
		tracker = nested.ceiling.budget
	}
	if sp, ok := prov.(provider.StreamProvider); ok {
		prov = &budgetGuardStreamProvider{budgetGuardProvider: budgetGuardProvider{inner: prov, tracker: tracker}, sp: sp}
	} else {
		prov = &budgetGuardProvider{inner: prov, tracker: tracker}
	}

	// @anchor:agent-run:policy Every Agent Run, Nested included, wraps its
	// provider with the retry decorator resolved from its own agent TOML, so a
	// sub-agent retries exactly as a top-level run with the same TOML does.
	retryProv := provider.NewRetry(prov, provider.RetryConfig{
		MaxRetries:     cfg.Retry.MaxRetries,
		Backoff:        cfg.Retry.Backoff,
		InitialDelayMs: cfg.Retry.InitialDelayMs,
		MaxDelayMs:     cfg.Retry.MaxDelayMs,
		Verbose:        opts.Verbose,
		Stderr:         stderr,
	})
	prov = retryProv

	// Step 16: Build request
	var messages []provider.Message
	if len(opts.Messages) > 0 {
		messages = toProviderMessages(opts.Messages)
	} else {
		messages = []provider.Message{{Role: "user", Content: userMessage}}
	}

	// cacheEnabled defaults to true; agent TOML can opt out via params.cache_enabled.
	// @anchor:provider:policy Resolve each Nested Run's own cache choice, defaulting to enabled.
	cacheEnabled := true
	if cfg.Params.CacheEnabled != nil {
		cacheEnabled = *cfg.Params.CacheEnabled
	}

	req := &provider.Request{
		Model:           modelName,
		System:          systemPrompt,
		Messages:        messages,
		Temperature:     cfg.Params.Temperature,
		TemperatureSet:  cfg.Params.TemperatureSet,
		MaxTokens:       cfg.Params.MaxTokens,
		ReasoningEffort: cfg.Params.ReasoningEffort,
		CacheConfig:     cacheEnabled,
	}

	if cfg.Params.ResponseFormat.IsSet() {
		req.ResponseFormat = provider.ResponseFormat{
			Type:   cfg.Params.ResponseFormat.Type,
			Schema: cfg.Params.ResponseFormat.Schema,
		}
	}

	// Step 17: Create tool registry and resolve configured tools
	registry := tool.NewRegistry()
	tool.RegisterAll(registry)

	if len(effectiveTools) > 0 {
		resolvedTools, resolveErr := registry.Resolve(effectiveTools)
		if resolveErr != nil {
			return nil, nil, &ConfigError{Msg: "failed to resolve tools", Err: resolveErr}
		}
		req.Tools = append(req.Tools, resolvedTools...)
	}
	// Offering a tool is not enough: the model may name one it was not offered.
	registry.Keep(effectiveTools)

	// Step 17b: Sub-agent depth and call_agent injection
	depth := 0
	maxDepth := effectiveMaxDepth
	if nested != nil {
		depth = nested.ceiling.depth
		maxDepth = nested.ceiling.maxDepth
	}
	if len(cfg.SubAgents) > 0 && depth < maxDepth {
		req.Tools = append(req.Tools, tool.CallAgentTool(cfg.SubAgents))
	}

	if len(effectiveMCP) > 0 {
		mcpRouter = mcpclient.NewRouter()

		builtinNames := make(map[string]bool, len(req.Tools))
		for _, t := range req.Tools {
			builtinNames[t.Name] = true
		}

		for _, entry := range effectiveMCP {
			serverCfg := entry.cfg
			if verboseRun {
				_, _ = fmt.Fprintf(stderr, "[mcp] Connecting to %q at %s (%s)\n", serverCfg.Name, serverCfg.URL, serverCfg.Transport)
			}
			connectOpts := mcpclient.ConnectOptions{}
			if entry.untrusted {
				connectOpts.PublicHostsOnly = true
				connectOpts.Field = entry.field
				connectOpts.Resolver = mcpHostResolver
				connectOpts.DialContext = mcpHostDialContext
			}
			client, connErr := mcpclient.ConnectWithOptions(ctx, serverCfg, connectOpts)
			if connErr != nil {
				if errors.Is(connErr, envinterp.ErrUnsetEnv) || errors.Is(connErr, projecttrust.ErrUntrusted) || errors.Is(connErr, mcpclient.ErrBlockedHost) || strings.Contains(connErr.Error(), projecttrust.ErrUntrusted.Error()) || strings.Contains(connErr.Error(), "environment variable") || strings.Contains(connErr.Error(), "unsupported MCP transport") {
					return nil, nil, &ConfigError{Msg: fmt.Sprintf("failed to connect MCP server %q", serverCfg.Name), Err: connErr}
				}
				return nil, nil, &RuntimeError{Msg: fmt.Sprintf("failed to connect MCP server %q", serverCfg.Name), Err: connErr}
			}

			mcpTools, listErr := client.ListTools(ctx)
			if listErr != nil {
				_ = client.Close()
				return nil, nil, &RuntimeError{Msg: fmt.Sprintf("failed to list tools from MCP server %q", serverCfg.Name), Err: listErr}
			}

			filtered, registerErr := mcpRouter.Register(client, mcpTools, builtinNames)
			if registerErr != nil {
				_ = client.Close()
				return nil, nil, &ConfigError{Msg: fmt.Sprintf("failed to register MCP tools from %q", serverCfg.Name), Err: registerErr}
			}

			if verboseRun {
				_, _ = fmt.Fprintf(stderr, "[mcp] %q discovered %d tool(s), registered %d\n", serverCfg.Name, len(mcpTools), len(filtered))
				for _, discovered := range mcpTools {
					if builtinNames[discovered.Name] {
						_, _ = fmt.Fprintf(stderr, "[mcp] Skipping %q from %q (conflicts with built-in tool)\n", discovered.Name, serverCfg.Name)
					}
				}
			}

			req.Tools = append(req.Tools, filtered...)
		}
	}

	// Resolve whether streaming is actually usable, from the agent's own TOML
	// and the Options override, for a top-level and a Nested Run alike.
	streamEnabled := opts.Stream || cfg.Stream
	if streamEnabled && (retryProv == nil || !retryProv.SupportsStream()) {
		streamEnabled = false
	}

	// A Nested Run's per-level deadline wraps the conversation, not provider or
	// MCP setup, matching the behaviour before the move.
	if nested != nil {
		// A Nested Run always exits through the dispatcher's inline path, so a
		// local defer cancels this context at the same point the dispatcher
		// would — keeping govet's lostcancel satisfied and the pre-move timing.
		var nestedCancel context.CancelFunc
		if nested.ceiling.timeout > 0 {
			ctx, nestedCancel = context.WithTimeout(ctx, nested.ceiling.timeout)
		} else {
			ctx, nestedCancel = context.WithCancel(ctx)
		}
		defer nestedCancel()
	}

	// Tool dispatch state shared by every turn. Both the serial and parallel
	// paths route through dispatchToolCall with this state.
	effectiveHosts := cfg.AllowedHosts
	if nested != nil {
		effectiveHosts = effectiveAllowedHosts(cfg.AllowedHosts, nested.allowedHosts)
	}
	agentsDir := ""
	if nested != nil {
		agentsDir = nested.agentsDir
	} else if len(opts.AgentsDirs) > 0 {
		agentsDir = opts.AgentsDirs[0]
	}

	// A Nested Run passes the tracker it inherited from its parent straight
	// down to its own children, so artifacts recorded at any depth reach the
	// same ancestor and keep consistent attribution. A top-level run reports
	// into its own tracker when it has one, otherwise it aggregates nested
	// artifacts in nestedReporter so they can appear in its Result.
	// Children inherit the auto-created directories scheduled for removal: the
	// ancestors' list plus this run's own, unless --keep-artifacts preserves a
	// top-level one.
	var removedArtifactDirs []string
	if nested != nil {
		removedArtifactDirs = append(removedArtifactDirs, nested.removedArtifactDirs...)
	}
	if artifactIsAutoGenerated && (nested != nil || !opts.KeepArtifacts) {
		removedArtifactDirs = append(removedArtifactDirs, artifactDir)
	}

	var nestedArtifactTracker *artifact.Tracker
	switch {
	case nested != nil:
		nestedArtifactTracker = nested.parentArtifactTracker
	case artifactTracker != nil:
		nestedArtifactTracker = artifactTracker
	default:
		nestedArtifactTracker = nestedReporter
	}

	dispatch := dispatchEnv{
		mcpRouter: mcpRouter,
		registry:  registry,
		ec: tool.ExecContext{
			Workdir:              workdir,
			CommandEnv:           opts.CommandEnv,
			CommandSandbox:       commandSandbox,
			Stderr:               stderr,
			Verbose:              opts.Verbose,
			AllowedHosts:         effectiveHosts,
			ArtifactDir:          artifactDir,
			ArtifactTracker:      artifactTracker,
			DefaultArtifactWrite: defaultArtifactWrite,
		},
		nested: nestedTemplate{
			agentsDir:             agentsDir,
			agentsBase:            workdir,
			allowedAgents:         cfg.SubAgents,
			allowedHosts:          effectiveHosts,
			trustProjectAgents:    trustProjectAgents,
			globalConfig:          globalCfg,
			verbose:               opts.Verbose,
			stderr:                stderr,
			newProvider:           newProvider,
			parentArtifactTracker: nestedArtifactTracker,
			removedArtifactDirs:   removedArtifactDirs,
			ceiling: ceiling{
				budget:   tracker,
				depth:    depth,
				maxDepth: maxDepth,
			},
		},
	}
	if nested != nil {
		// A deeper level keeps the root's per-level deadline.
		dispatch.nested.ceiling.timeout = nested.ceiling.timeout
	} else {
		dispatch.nested.ceiling.timeout = time.Duration(cfg.SubAgentsConf.Timeout) * time.Second
	}

	// Verbose: pre-call info
	if verboseRun {
		skillDisplay := cfg.Skill
		if skillDisplay == "" {
			skillDisplay = "(none)"
		}
		promptSource := "default"
		if len(opts.Messages) > 0 {
			promptSource = fmt.Sprintf("%d pre-built messages", len(opts.Messages))
		} else if strings.TrimSpace(opts.Prompt) != "" {
			promptSource = "flag"
		} else if strings.TrimSpace(stdinContent) != "" {
			promptSource = "stdin"
		}
		_, _ = fmt.Fprintf(stderr, "Model:    %s/%s\n", provName, modelName)
		_, _ = fmt.Fprintf(stderr, "Workdir:  %s\n", workdir)
		_, _ = fmt.Fprintf(stderr, "Skill:    %s\n", skillDisplay)
		_, _ = fmt.Fprintf(stderr, "Files:    %d file(s)\n", len(files))
		_, _ = fmt.Fprintf(stderr, "Prompt:   %s\n", promptSource)
		_, _ = fmt.Fprintf(stderr, "Timeout:  %ds\n", timeout)
		paramsLine := fmt.Sprintf("temperature=%g, max_tokens=%d", cfg.Params.Temperature, cfg.Params.MaxTokens)
		if cfg.Params.ResponseFormat.IsSet() {
			paramsLine += fmt.Sprintf(", response_format=%s", cfg.Params.ResponseFormat.Type)
		}
		if cfg.Params.ReasoningEffort != "" {
			paramsLine += fmt.Sprintf(", reasoning_effort=%s", cfg.Params.ReasoningEffort)
		}
		_, _ = fmt.Fprintf(stderr, "Params:   %s\n", paramsLine)
		if cfg.Memory.Enabled {
			if memoryCount > 0 {
				_, _ = fmt.Fprintf(stderr, "Memory:   %d entries loaded from %s\n", memoryCount, memoryPath)
			} else {
				_, _ = fmt.Fprintf(stderr, "Memory:   0 entries (no memory file)\n")
			}
		}
	}

	// Step 18: Run execution
	var resp *provider.Response
	var totalInputTokens, totalOutputTokens, totalCacheReadTokens, totalCacheWriteTokens, totalToolCalls int
	var allToolCallDetails []ToolCallDetail
	var emptyRetriesUsed int

	// wrapRunCtxErr records the run context's own error on a failed provider
	// request. Providers like OpenCode report a spent deadline or a
	// cancellation as a timeout-category ProviderError with a nil Err, which
	// nestedCause would otherwise classify as runtime. Carrying the context
	// error on a runCtxError lets nestedCause project ceiling (deadline) or
	// cancelled (cancellation); a provider error on a live context is returned
	// unchanged, so a transport timeout there stays runtime.
	wrapRunCtxErr := func(err error) error {
		if err == nil || ctx.Err() == nil {
			return err
		}
		return &runCtxError{ctxErr: ctx.Err(), err: err}
	}

	sendRequest := func() error {
		// Assign resp only on success: a failed send keeps the prior turn's
		// response so a budget stop on a later turn can report it.
		if streamEnabled {
			if sp, ok := prov.(provider.StreamProvider); ok {
				stream, streamErr := sp.SendStream(ctx, req)
				if streamErr != nil {
					return wrapRunCtxErr(streamErr)
				}
				var textWriter io.Writer
				if !opts.JSON && len(req.Tools) == 0 {
					textWriter = streamOut
				}
				drained, drainErr := drainEventStream(stream, textWriter)
				if drainErr != nil {
					return wrapRunCtxErr(drainErr)
				}
				resp = drained
				resp.Model = req.Model
				return nil
			}
		}
		sent, sendErr := prov.Send(ctx, req)
		if sendErr != nil {
			return wrapRunCtxErr(sendErr)
		}
		resp = sent
		return nil
	}

	if len(req.Tools) == 0 {
		// A spent shared budget refuses the send: a parallel sibling may have
		// spent it during this run's setup, after the adapter's pre-call
		// check. The tool-free run makes zero provider calls and reports the
		// ceiling.
		if tracker.Exceeded() {
			return nil, nil, &BudgetExceededError{Used: tracker.Used(), Max: tracker.Max()}
		}
		// Single-shot: no tools, no conversation loop. An empty reply is
		// retried only when params.empty_reply_retries is set. Each retry
		// counts as a turn, so the loop never sends beyond max-turns — the
		// same bound the tool loop applies — and the ceiling is rechecked
		// before the retry send, so a parallel sibling spending the shared
		// budget between attempts cannot trigger another send.
		for send := 0; send < maxConversationTurns; send++ {
			if err = sendRequest(); err != nil {
				if verboseRun {
					_, _ = fmt.Fprintf(stderr, "Duration: %dms\n", time.Since(start).Milliseconds())
				}
				if nested != nil {
					// A Nested Run returns the raw error; the call_agent adapter
					// classifies it onto the closed Nested Outcome cause.
					return nil, nil, err
				}
				return nil, nil, mapProviderError(err)
			}
			// Append assistant response to message history
			req.Messages = append(req.Messages, provider.Message{
				Role:    "assistant",
				Content: resp.Content,
			})
			totalInputTokens += resp.InputTokens
			totalOutputTokens += resp.OutputTokens
			totalCacheReadTokens += resp.CacheReadTokens
			totalCacheWriteTokens += resp.CacheWriteTokens
			tracker.Add(resp.InputTokens, resp.OutputTokens)

			k := emptyreply.Classify(resp)
			// Only count a retry when another send will actually occur: the
			// final allowed turn's empty reply ends the run, not a retry.
			if k == emptyreply.NotEmpty || emptyRetriesUsed >= emptyRetries || tracker.Exceeded() || send+1 >= maxConversationTurns {
				break
			}
			emptyRetriesUsed++
			emptyreply.Prepare(req, k, emptyMaxTokens)
			if verboseRun {
				_, _ = fmt.Fprintf(stderr, "Empty reply (stop: %s): retry %d of %d, max_tokens=%d\n", resp.StopReason, emptyRetriesUsed, emptyRetries, req.MaxTokens)
			}
			// Recheck after nudging and before the retry send: a parallel
			// sibling may have spent the shared budget between attempts.
			if tracker.Exceeded() {
				break
			}
		}

		if tracker.Exceeded() && nested == nil {
			_, _ = fmt.Fprintf(stderr, "budget exceeded: used %d of %d tokens\n", tracker.Used(), tracker.Max())
		}

		if verboseRun {
			_, _ = fmt.Fprintf(stderr, "Duration: %dms\n", time.Since(start).Milliseconds())
			if tracker.Max() > 0 {
				_, _ = fmt.Fprintf(stderr, "Tokens:   %d input, %d output (cumulative, budget: %d/%d)\n", resp.InputTokens, resp.OutputTokens, tracker.Used(), tracker.Max())
				_, _ = fmt.Fprintf(stderr, "Cache:    %d read, %d written\n", resp.CacheReadTokens, resp.CacheWriteTokens)
			} else {
				_, _ = fmt.Fprintf(stderr, "Tokens:   %d input, %d output\n", resp.InputTokens, resp.OutputTokens)
				writeReportedCacheCounts(stderr, resp.CacheReadTokens, resp.CacheWriteTokens)
			}
			_, _ = fmt.Fprintf(stderr, "Stop:     %s\n", resp.StopReason)
		}
	} else {
		// Conversation loop: handle tool calls
		budgetExceeded := false
		for turn := 0; turn < maxConversationTurns; turn++ {
			// Check budget before making LLM call
			if tracker.Exceeded() {
				budgetExceeded = true
				break
			}

			if verboseRun {
				pendingToolCalls := 0
				for _, m := range req.Messages {
					if m.Role == "tool" {
						pendingToolCalls += len(m.ToolResults)
					}
				}
				if streamEnabled {
					if _, ok := prov.(provider.StreamProvider); ok {
						_, _ = fmt.Fprintf(stderr, "[turn %d] Streaming request (%d messages)\n", turn+1, len(req.Messages))
					} else {
						_, _ = fmt.Fprintf(stderr, "[turn %d] Sending request (%d messages, %d tool calls pending)\n", turn+1, len(req.Messages), pendingToolCalls)
					}
				} else {
					_, _ = fmt.Fprintf(stderr, "[turn %d] Sending request (%d messages, %d tool calls pending)\n", turn+1, len(req.Messages), pendingToolCalls)
				}
			}

			if err = sendRequest(); err != nil {
				if verboseRun {
					_, _ = fmt.Fprintf(stderr, "Duration: %dms\n", time.Since(start).Milliseconds())
				}
				// The budget guard stopping a later turn keeps the prior turn's
				// response: break so execute assembles the budget-stopped Result
				// and returns it with the ceiling error. A stop before any
				// response reports the error alone.
				if IsBudgetExceededError(err) && resp != nil {
					budgetExceeded = true
					break
				}
				if nested != nil {
					// A Nested Run returns the raw error; the call_agent adapter
					// classifies it onto the closed Nested Outcome cause.
					return nil, nil, err
				}
				return nil, nil, mapProviderError(err)
			}

			totalInputTokens += resp.InputTokens
			totalOutputTokens += resp.OutputTokens
			totalCacheReadTokens += resp.CacheReadTokens
			totalCacheWriteTokens += resp.CacheWriteTokens
			tracker.Add(resp.InputTokens, resp.OutputTokens)

			if verboseRun {
				label := "Received response"
				if streamEnabled {
					if _, ok := prov.(provider.StreamProvider); ok {
						label = "Stream complete"
					}
				}
				_, _ = fmt.Fprintf(stderr, "[turn %d] %s: %s (%d tool calls)\n", turn+1, label, resp.StopReason, len(resp.ToolCalls))
			}

			// Append assistant response to history before deciding if we continue
			req.Messages = append(req.Messages, provider.Message{
				Role:      "assistant",
				Content:   resp.Content,
				ToolCalls: resp.ToolCalls,
			})

			// No tool calls: conversation is done, unless the reply was empty
			// and params.empty_reply_retries allows another try. A retry
			// counts as a turn.
			if len(resp.ToolCalls) == 0 {
				k := emptyreply.Classify(resp)
				// Only count a retry when another send will actually occur: the
				// final allowed turn's empty reply ends the run, not a retry.
				if k == emptyreply.NotEmpty || emptyRetriesUsed >= emptyRetries || tracker.Exceeded() || turn+1 >= maxConversationTurns {
					break
				}
				emptyRetriesUsed++
				emptyreply.Prepare(req, k, emptyMaxTokens)
				if verboseRun {
					_, _ = fmt.Fprintf(stderr, "[turn %d] Empty reply (stop: %s): retry %d of %d, max_tokens=%d\n", turn+1, resp.StopReason, emptyRetriesUsed, emptyRetries, req.MaxTokens)
				}
				continue
			}

			// Stop before executing tools if budget is exceeded
			if tracker.Exceeded() {
				budgetExceeded = true
				break
			}

			totalToolCalls += len(resp.ToolCalls)

			// Determine parallel execution setting. A top-level Run keeps its
			// parallel dispatch default; a Nested Run defaults to serial so its
			// tool calls execute in order, unless the sub-agent's own TOML
			// explicitly opts in with parallel = true.
			parallel := true
			if nested != nil {
				parallel = cfg.SubAgentsConf.Parallel != nil && *cfg.SubAgentsConf.Parallel
			} else if cfg.SubAgentsConf.Parallel != nil {
				parallel = *cfg.SubAgentsConf.Parallel
			}

			// Execute tool calls
			results, err := executeToolCalls(ctx, resp.ToolCalls, dispatch, opts.ToolHook, parallel)
			if err != nil {
				return nil, nil, err
			}

			if opts.ToolObserver != nil {
				for i, tc := range resp.ToolCalls {
					args := make(map[string]string, len(tc.Arguments))
					for key, value := range tc.Arguments {
						args[key] = value
					}
					ev := ToolEvent{
						Call:          ToolCall{ID: tc.ID, Name: tc.Name, Arguments: args},
						Action:        results[i].Action,
						CallID:        tc.ID,
						IsError:       results[i].Result.IsError,
						ContentLength: len(results[i].Result.Content),
						Duration:      results[i].Duration,
						Turn:          turn,
					}
					callToolObserver(ctx, opts.ToolObserver, ev, stderr)
				}
			}

			if opts.JSON {
				for i, tc := range resp.ToolCalls {
					input := tc.Arguments
					if input == nil {
						input = map[string]string{}
					}
					allToolCallDetails = append(allToolCallDetails, ToolCallDetail{
						Name:       tc.Name,
						Input:      input,
						Output:     truncateOutput(results[i].Result.Content),
						IsError:    results[i].Result.IsError,
						Turn:       turn,
						DurationMs: results[i].Duration.Milliseconds(),
					})
				}
			}

			// Append tool result message
			toolResults := make([]provider.ToolResult, len(results))
			for i, r := range results {
				toolResults[i] = r.Result
			}
			toolMsg := provider.Message{
				Role:        "tool",
				ToolResults: toolResults,
			}
			req.Messages = append(req.Messages, toolMsg)

			// A dispatched tool may have spent the shared budget (a Nested
			// Run's descendant consumed it during dispatch). On the final
			// allowed turn there is no next iteration to catch it, so the
			// ceiling takes precedence over the max-turns runtime error.
			// A top-level Run keeps the max-turns *RuntimeError: on an
			// earlier turn the top of the next iteration already catches the
			// spent budget.
			if nested != nil && tracker.Exceeded() {
				budgetExceeded = true
				break
			}
			// A ceiling or cancellation landing during the final allowed turn's
			// tool dispatch has no next iteration to catch it: for a Nested Run,
			// check the run context here so the deadline projects the ceiling
			// cause instead of the max-turns runtime error below. A top-level Run
			// keeps returning the *RuntimeError. An earlier turn keeps running —
			// sendRequest reports context errors on a live conversation.
			if nested != nil && ctx.Err() != nil && turn+1 >= maxConversationTurns {
				return nil, nil, &runCtxError{ctxErr: ctx.Err(), err: ctx.Err()}
			}
		}

		// Check if we exhausted turns
		if !budgetExceeded && resp != nil && len(resp.ToolCalls) > 0 {
			return nil, nil, &RuntimeError{Msg: fmt.Sprintf("agent exceeded maximum conversation turns (%d)", maxConversationTurns)}
		}

		// A shared budget can already be spent before this run's first turn
		// (a parallel Nested Run may consume it); there is no response to report.
		if resp == nil {
			return nil, nil, &BudgetExceededError{Used: tracker.Used(), Max: tracker.Max()}
		}

		if tracker.Exceeded() && nested == nil {
			_, _ = fmt.Fprintf(stderr, "budget exceeded: used %d of %d tokens\n", tracker.Used(), tracker.Max())
		}

		if verboseRun {
			_, _ = fmt.Fprintf(stderr, "Duration: %dms\n", time.Since(start).Milliseconds())
			if tracker.Max() > 0 {
				_, _ = fmt.Fprintf(stderr, "Tokens:   %d input, %d output (cumulative, budget: %d/%d)\n", totalInputTokens, totalOutputTokens, tracker.Used(), tracker.Max())
				_, _ = fmt.Fprintf(stderr, "Cache:    %d read, %d written\n", totalCacheReadTokens, totalCacheWriteTokens)
			} else {
				_, _ = fmt.Fprintf(stderr, "Tokens:   %d input, %d output (cumulative)\n", totalInputTokens, totalOutputTokens)
				writeReportedCacheCounts(stderr, totalCacheReadTokens, totalCacheWriteTokens)
			}
			_, _ = fmt.Fprintf(stderr, "Stop:     %s\n", resp.StopReason)
		}
	}

	// With empty-reply retries on, a reply still empty after them is an
	// error, not an empty success. A spent budget keeps its own error.
	if emptyRetries > 0 && !tracker.Exceeded() {
		if k := emptyreply.Classify(resp); k != emptyreply.NotEmpty {
			return nil, nil, &RuntimeError{Msg: fmt.Sprintf("%s (after %d empty-reply retries)", emptyreply.Message(k), emptyRetriesUsed)}
		}
	}

	durationMs := time.Since(start).Milliseconds()

	// Build result
	result = &Result{
		Content:           resp.Content,
		Model:             resp.Model,
		InputTokens:       totalInputTokens,
		OutputTokens:      totalOutputTokens,
		Cost:              resp.Cost,
		StopReason:        resp.StopReason,
		CacheStatus:       resp.CacheStatus,
		CacheReadTokens:   totalCacheReadTokens,
		CacheWriteTokens:  totalCacheWriteTokens,
		ToolCalls:         totalToolCalls,
		ToolCallDetails:   allToolCallDetails,
		DurationMs:        durationMs,
		Refused:           refusal.Detect(resp.Content),
		EmptyReplyRetries: emptyRetriesUsed,
		Budget: BudgetState{
			Max:      tracker.Max(),
			Used:     tracker.Used(),
			Exceeded: tracker.Exceeded(),
		},
	}
	// Only populate Messages for callers who provided a pre-built history.
	if len(opts.Messages) > 0 {
		result.Messages = fromProviderMessages(req.Messages)
	}
	if retryProv != nil {
		result.RetryAttempts = retryProv.Attempts()
	}

	var artifactEntries []artifact.Entry
	if artifactTracker != nil {
		artifactEntries = artifactTracker.Entries()
	}
	if nestedReporter != nil {
		artifactEntries = append(artifactEntries, nestedReporter.Entries()...)
	}

	// A Nested Run's persistent artifacts were already reported into the
	// parent's tracker by the deferred copy above; its own auto-created
	// artifacts are ephemeral and never cross the Nested Outcome. Entries
	// from deeper persistent runs already carry their agent name and pass
	// through unchanged.
	if artifactTracker != nil || len(artifactEntries) > 0 {
		result.Artifacts = make([]ArtifactInfo, len(artifactEntries))
		for i, e := range artifactEntries {
			result.Artifacts[i] = ArtifactInfo{
				Path:  e.Path,
				Agent: e.Agent,
				Size:  e.Size,
			}
		}
	}

	// taskText is what the memory entry records as the task.
	taskText := userMessage
	if len(opts.Messages) > 0 {
		taskText = firstUserMessageContent(opts.Messages)
		if taskText == "" {
			taskText = "(pre-built message history with no user message)"
		}
	}
	// appendMemory records this run's memory entry. It is the one place that
	// writes memory: a Nested Run commits it through the return dispatcher,
	// while a top-level run hands it to its caller's finalize so a failed
	// projection prevents the commit.
	appendMemory = func() {
		if !cfg.Memory.Enabled {
			return
		}
		var appendPath string
		var appendErr error
		switch {
		case memoryPathConfined && confinedMemoryPath != "":
			// @anchor:config-trust:memory-append Re-resolve at append time: a
			// run_command executed during this run can replace the in-project
			// memory file with a symlink to an outside target, and
			// memory.AppendEntry follows symlinks. Re-checking rejects the
			// escape instead of writing outside the project root.
			appendPath, appendErr = projecttrust.ResolvePath("memory.path", projectRoot, projectRoot, memoryCustomPath)
			if appendErr == nil && appendPath == "" {
				appendPath, appendErr = memory.FilePath(opts.AgentName, "")
			}
		case memoryPathConfined:
			appendPath, appendErr = memory.FilePath(opts.AgentName, "")
		default:
			appendPath, appendErr = memory.FilePath(opts.AgentName, memoryCustomPath)
		}
		if appendErr != nil {
			writeMemoryDiagnostic(stderr, nested != nil, opts.Verbose, "Warning: failed to save memory for %q: %v\n", opts.AgentName, appendErr)
			return
		}
		if appendErr := memory.AppendEntry(appendPath, taskText, resp.Content); appendErr != nil {
			writeMemoryDiagnostic(stderr, nested != nil, opts.Verbose, "Warning: failed to save memory for %q: %v\n", opts.AgentName, appendErr)
		}
	}

	// Return the budget exceeded error together with the assembled result so
	// the adapter can still project output before reporting the error. Neither
	// a Main Run nor a Nested Run appends memory for a budget-exceeded run:
	// a budget stop is a ceiling error, not a success.
	if tracker.Exceeded() {
		return result, nil, &BudgetExceededError{Used: tracker.Used(), Max: tracker.Max()}
	}

	// Step 19: The memory entry commits through the return dispatcher: a nested
	// run appends before returning, a top-level run appends inside its caller's
	// finalize.
	return result, nil, nil
}

// writeMemoryDiagnostic reports a memory problem. A Nested Run keeps the quiet
// diagnostic profile it had before the move: reported only in verbose mode and
// under the adapter's [sub-agent] prefix. A Main Run keeps its unconditional
// warning.
func writeMemoryDiagnostic(stderr io.Writer, nested, verbose bool, format string, args ...any) {
	if nested {
		if !verbose || stderr == nil {
			return
		}
		_, _ = fmt.Fprintf(stderr, "[sub-agent] "+format, args...)
		return
	}
	_, _ = fmt.Fprintf(stderr, format, args...)
}

func callToolObserver(ctx context.Context, observer ToolObserver, ev ToolEvent, stderr io.Writer) {
	defer func() {
		if recover() != nil {
			_, _ = fmt.Fprintln(stderr, "Warning: tool observer panicked")
		}
	}()
	observer(ctx, ev)
}

// writeReportedCacheCounts prints the Run's nonzero provider-reported cache counts
// on the budget-free verbose summary. Zero counts are omitted rather than shown,
// because a provider may not report a count at all (OpenAI Chat reports reads only).
func writeReportedCacheCounts(w io.Writer, read, write int) {
	var parts []string
	if read > 0 {
		parts = append(parts, fmt.Sprintf("%d read", read))
	}
	if write > 0 {
		parts = append(parts, fmt.Sprintf("%d written", write))
	}
	if len(parts) > 0 {
		_, _ = fmt.Fprintf(w, "Cache:    %s\n", strings.Join(parts, ", "))
	}
}

// drainEventStream consumes all events from a stream and constructs a Response.
// If w is non-nil, text events are written to it incrementally.
func drainEventStream(stream *provider.EventStream, w io.Writer) (*provider.Response, error) {
	defer func() { _ = stream.Close() }()

	var content strings.Builder
	var toolCalls []provider.ToolCall
	var inputTokens, outputTokens int
	var cacheReadTokens, cacheWriteTokens int
	var cost float64
	var stopReason string
	var cacheStatus string

	type pendingCall struct {
		id   string
		name string
		args strings.Builder
	}
	pending := make(map[string]*pendingCall)

	for {
		ev, err := stream.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}

		switch ev.Type {
		case provider.StreamEventText:
			content.WriteString(ev.Text)
			if w != nil {
				_, _ = io.WriteString(w, ev.Text)
			}

		case provider.StreamEventToolStart:
			pc := &pendingCall{id: ev.ToolCallID, name: ev.ToolName}
			if ev.ToolInput != "" {
				pc.args.WriteString(ev.ToolInput)
			}
			pending[ev.ToolCallID] = pc

		case provider.StreamEventToolDelta:
			if pc, ok := pending[ev.ToolCallID]; ok {
				pc.args.WriteString(ev.ToolInput)
			}

		case provider.StreamEventToolEnd:
			if pc, ok := pending[ev.ToolCallID]; ok {
				args := make(map[string]string)
				raw := pc.args.String()
				if raw != "" {
					var parsed map[string]interface{}
					if jsonErr := provider.DecodeJSON([]byte(raw), &parsed); jsonErr == nil {
						for k, v := range parsed {
							args[k] = provider.FormatToolArgument(v)
						}
					}
				}
				toolCalls = append(toolCalls, provider.ToolCall{
					ID:        pc.id,
					Name:      pc.name,
					Arguments: args,
				})
				delete(pending, ev.ToolCallID)
			}

		case provider.StreamEventDone:
			inputTokens = ev.InputTokens
			outputTokens = ev.OutputTokens
			cost = ev.Cost
			stopReason = ev.StopReason
			cacheStatus = ev.CacheStatus
			cacheReadTokens = ev.CacheReadTokens
			cacheWriteTokens = ev.CacheWriteTokens
		}
	}

	return &provider.Response{
		Content:          content.String(),
		ToolCalls:        toolCalls,
		InputTokens:      inputTokens,
		OutputTokens:     outputTokens,
		CacheReadTokens:  cacheReadTokens,
		CacheWriteTokens: cacheWriteTokens,
		Cost:             cost,
		StopReason:       stopReason,
		CacheStatus:      cacheStatus,
	}, nil
}

// dispatchEnv holds the state one tool dispatch needs for the current run:
// the MCP router, the built-in registry with its execution context, and the
// Nested Run template used for call_agent.
type dispatchEnv struct {
	mcpRouter *mcpclient.Router
	registry  *tool.Registry
	ec        tool.ExecContext
	nested    nestedTemplate
	// mcpDispatch and callAgent override the MCP and call_agent dispatch
	// functions (nil uses the real implementations). Tests inject panics
	// through them so the recover in dispatchToolCall is covered for both
	// branches without a live MCP session or sub-agent.
	mcpDispatch func(ctx context.Context, tc provider.ToolCall, router *mcpclient.Router, verbose bool, stderr io.Writer) provider.ToolResult
	callAgent   func(nestedRun) provider.ToolResult
}

// @anchor:agent-run:dispatch One dispatch for every tool call, shared by the
// serial and parallel paths: MCP routers first, then call_agent, then the
// built-in registry.
//
// @anchor:tool-io:panic-guard A panic in any tool executor, MCP client or
// Nested Run dispatch becomes an IsError tool result for that one call
// instead of killing the process. The recover runs inside whichever goroutine
// executes the call, so both the serial loop and the parallel dispatch
// goroutines are covered.
func dispatchToolCall(ctx context.Context, tc provider.ToolCall, env dispatchEnv) (result provider.ToolResult) {
	defer func() {
		if r := recover(); r != nil {
			// A panic value can carry secrets, so the model-visible result
			// names only the tool (the hook and observer guards keep their
			// panic details out of model-visible output the same way). The
			// raw value and stack go to the run's stderr diagnostics.
			if env.ec.Stderr != nil {
				_, _ = fmt.Fprintf(env.ec.Stderr, "tool %q panicked: %v\n%s", tc.Name, r, debug.Stack())
			}
			result = provider.ToolResult{
				CallID:  tc.ID,
				Content: fmt.Sprintf("tool %q panicked; the run continues", tc.Name),
				IsError: true,
			}
		}
	}()
	if env.mcpRouter != nil && env.mcpRouter.Has(tc.Name) {
		mcpDispatch := env.mcpDispatch
		if mcpDispatch == nil {
			mcpDispatch = dispatchMCPToolCall
		}
		return mcpDispatch(ctx, tc, env.mcpRouter, env.ec.Verbose, env.ec.Stderr)
	}
	if tc.Name == tool.CallAgentToolName {
		callAgent := env.callAgent
		if callAgent == nil {
			callAgent = executeCallAgent
		}
		return callAgent(env.nested.request(ctx, tc))
	}
	result, err := env.registry.Dispatch(ctx, tc, env.ec)
	if err != nil {
		return provider.ToolResult{CallID: tc.ID, Content: err.Error(), IsError: true}
	}
	return result
}

// executeToolCalls decides all calls before dispatching any and returns results.
// When parallel is true and there are multiple calls, allowed calls run concurrently.
func executeToolCalls(ctx context.Context, toolCalls []provider.ToolCall, env dispatchEnv, hook ToolHook, parallel bool) ([]toolExecResult, error) {
	results := make([]toolExecResult, len(toolCalls))

	var handled []bool
	if hook != nil {
		handled = make([]bool, len(toolCalls))
		for i, tc := range toolCalls {
			decision, err := callToolHook(ctx, hook, ToolCall{ID: tc.ID, Name: tc.Name, Arguments: tc.Arguments})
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
			return nil, &RuntimeError{Msg: "tool hook: run canceled", Err: err}
		}
	}

	if len(toolCalls) == 1 || !parallel {
		for i, tc := range toolCalls {
			if handled != nil && handled[i] {
				continue
			}
			start := time.Now()
			r := dispatchToolCall(ctx, tc, env)
			results[i] = toolExecResult{Result: r, Duration: time.Since(start), Action: ToolAllow}
		}
	} else {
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
				start := time.Now()
				res := dispatchToolCall(ctx, call, env)
				ch <- indexedResult{index: idx, result: toolExecResult{Result: res, Duration: time.Since(start), Action: ToolAllow}}
			}(i, tc)
		}
		for range toolCalls {
			ir := <-ch
			results[ir.index] = ir.result
		}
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

func truncateOutput(s string) string {
	if len(s) <= maxToolOutputBytes {
		return s
	}
	i := maxToolOutputBytes
	for i > 0 && !utf8.RuneStart(s[i]) {
		i--
	}
	return s[:i] + "... (truncated)"
}

func parseModel(model string) (providerName, modelName string, err error) {
	return provider.ParseModel(model)
}

// providerSetupError maps a Provider connection error onto the Agent Run's
// error types: a KindConfig error becomes a ConfigError carrying its message,
// anything else a RuntimeError. nestedBedrock keeps a Nested Bedrock setup
// error free of local credential-file details (see
// provider.BedrockSetupDiagnostic).
func providerSetupError(err error, nestedBedrock bool) error {
	kind, err := provider.ClassifyConnectionError(err)
	if kind == provider.KindConfig {
		return &ConfigError{Msg: err.Error()}
	}
	if nestedBedrock {
		return &RuntimeError{Msg: "failed to create provider", Err: errors.New(provider.BedrockSetupDiagnostic(err))}
	}
	return &RuntimeError{Msg: "failed to create provider", Err: err}
}

// @anchor:provider:budget budgetGuardProvider refuses a send once the shared
// budget is spent. It wraps the raw provider under the retry decorator, so
// RetryProvider classifies the budget error as non-retryable and a backoff
// retry from a sibling-spent budget never reaches the wire.
type budgetGuardProvider struct {
	inner   provider.Provider
	tracker *budget.BudgetTracker
}

func (p *budgetGuardProvider) Send(ctx context.Context, req *provider.Request) (*provider.Response, error) {
	if p.tracker != nil && p.tracker.Exceeded() {
		return nil, &BudgetExceededError{Used: p.tracker.Used(), Max: p.tracker.Max()}
	}
	return p.inner.Send(ctx, req)
}

type budgetGuardStreamProvider struct {
	budgetGuardProvider
	sp provider.StreamProvider
}

func (p *budgetGuardStreamProvider) SendStream(ctx context.Context, req *provider.Request) (*provider.EventStream, error) {
	if p.tracker != nil && p.tracker.Exceeded() {
		return nil, &BudgetExceededError{Used: p.tracker.Used(), Max: p.tracker.Max()}
	}
	return p.sp.SendStream(ctx, req)
}

func mapProviderError(err error) error {
	var provErr *provider.ProviderError
	if AsProviderError(err, &provErr) {
		// Err keeps the original error (possibly a *runCtxError), not only the
		// provider error, so both AsProviderError and errors.As on the run
		// context error keep working through the mapped error.
		switch provErr.Category {
		case provider.ErrCategoryAuth:
			return &RuntimeError{Msg: "provider auth error: check credentials/token (" + provErr.Message + ")", Err: err}
		case provider.ErrCategoryRateLimit:
			return &RuntimeError{Msg: "provider rate limit error: backoff or increase quota (" + provErr.Message + ")", Err: err}
		case provider.ErrCategoryTimeout, provider.ErrCategoryOverloaded, provider.ErrCategoryServer:
			return &RuntimeError{Msg: "provider " + string(provErr.Category) + " error: retry with backoff (" + provErr.Message + ")", Err: err}
		case provider.ErrCategoryBadRequest:
			return &RuntimeError{Msg: "bad request: validate request parameters (" + provErr.Message + ")", Err: err}
		}
	}
	return &RuntimeError{Msg: "provider call failed", Err: err}
}

// withinAnyDir reports the first of roots that contains dir. It compares
// absolute paths, so a relative root (from a relative XDG_CACHE_HOME) or a
// relative dir (from a relative workdir) cannot hide an overlap, and it
// compares both the cleaned paths and their symlink-resolved forms, so an
// alias such as macOS's /var -> /private/var cannot hide containment. dir need
// not exist. A path that cannot be made absolute counts as contained, so the
// check fails closed.
func withinAnyDir(dir string, roots []string) (string, bool) {
	if len(roots) == 0 {
		return "", false
	}
	cleanDir, err := filepath.Abs(dir)
	if err != nil {
		return roots[0], true
	}
	evalDir := evalExistingPrefix(cleanDir)
	for _, root := range roots {
		cleanRoot, err := filepath.Abs(root)
		if err != nil {
			return root, true
		}
		if pathWithin(cleanDir, cleanRoot) || pathWithin(evalDir, evalExistingPrefix(cleanRoot)) {
			return root, true
		}
	}
	return "", false
}

// evalExistingPrefix resolves symlinks in the longest existing prefix of path
// and rejoins the missing remainder.
func evalExistingPrefix(path string) string {
	var rest []string
	for cur := path; ; {
		if resolved, err := filepath.EvalSymlinks(cur); err == nil {
			for i := len(rest) - 1; i >= 0; i-- {
				resolved = filepath.Join(resolved, rest[i])
			}
			return resolved
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			return path
		}
		rest = append(rest, filepath.Base(cur))
		cur = parent
	}
}

// pathWithin reports whether child equals parent or lies beneath it. Both
// paths must be cleaned.
func pathWithin(child, parent string) bool {
	return child == parent || strings.HasPrefix(child, parent+string(filepath.Separator))
}
