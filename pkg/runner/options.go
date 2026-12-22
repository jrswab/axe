package runner

import "io"

// MCPServer configures a Model Context Protocol server. Its fields match the
// agent's MCP server configuration. Headers uses ${VAR} syntax; header values
// are credentials and are never printed.
type MCPServer struct {
	Name      string
	URL       string
	Transport string
	Headers   map[string]string
}

// Options configures a single agent execution run.
type Options struct {
	// Agent loading
	AgentName  string   // Required: name of the agent to run
	AgentsDirs []string // Optional: additional directories to search for agent TOML files

	// TrustProjectAgents trusts auto-discovered project agent configs
	// (<cwd>/axe/agents and <workdir>/axe/agents) for this run and its
	// sub-agents, restoring the full previous behavior: absolute skill,
	// memory.path and artifacts.dir paths, env-expanded MCP headers, and
	// loopback/private MCP servers. Its zero value keeps the safe default:
	// auto-discovered project configs are untrusted and confined. Global
	// configs and AgentsDirs are always trusted.
	TrustProjectAgents bool

	// Overrides (zero value means "not overridden")
	Model         string // Override model (provider/model-name)
	Skill         string // Override skill path
	Workdir       string // Override working directory
	Prompt        string // Inline prompt (takes precedence over stdin)
	Timeout       int    // Request timeout in seconds (0 = use agent config or default)
	MaxTokens     *int   // Budget max tokens override (nil = use agent config)
	ArtifactDir   string // Override artifact directory
	KeepArtifacts bool   // Preserve auto-generated artifact directories
	Stream        bool   // Enable streaming
	DryRun        bool   // Show resolved context without calling LLM
	Verbose       bool   // Print debug info to stderr
	JSON          bool   // Wrap output in JSON envelope

	// Messages allows callers to seed the conversation with a pre-built
	// message history. When non-empty, Prompt and Stdin are ignored.
	Messages []Message

	// ToolHook decides each tool call before dispatch. It is ignored when nil
	// and is not called for dry runs (DryRun). A non-empty sub_agents list
	// with a non-nil hook is a ConfigError.
	ToolHook ToolHook

	// ToolObserver receives metadata after each turn's tool calls finish.
	// It is ignored when nil, is not called for dry runs (DryRun), and does
	// not change the result.
	ToolObserver ToolObserver

	// MCPServers adds servers merged after the agent's TOML servers in slice
	// order. A nil or empty value adds no servers. Duplicate names across or
	// within the two sources are a ConfigError. In dry runs, header variables
	// are not read, and sub-agents do not inherit the list.
	MCPServers []MCPServer

	// Tools replaces the agent's TOML built-in tool list when non-nil,
	// including an empty list. A nil value uses the agent's TOML tool list.
	// Each name is checked against the built-in set; an unknown or empty
	// name is a ConfigError. The list does not limit MCP tools or call_agent.
	// A built-in removed by the list no longer shadows a same-named MCP tool;
	// sub-agents do not inherit the list.
	Tools []string

	// MaxTurns overrides the agent's TOML max_turns when > 0. A value of 0
	// keeps the TOML value; a TOML value of 0 or unset means 50.
	// A negative value is a ConfigError in live and dry-run modes;
	// sub-agents do not inherit the value.
	MaxTurns int

	// EmptyReplyRetries overrides the agent's TOML params.empty_reply_retries
	// when > 0: how many times the run retries a final reply that has no
	// content and no tool calls. A retry drops the empty reply, adds a short
	// user nudge, and, when the reply hit its output-token limit, raises the
	// output cap. When retries are spent and the reply is still empty, Run
	// returns a RuntimeError instead of an empty result. 0 keeps the TOML
	// value; a TOML value of 0 keeps the v1.13 behaviour of ending the run on
	// an empty reply. Negative is a ConfigError; sub-agents do not inherit it.
	EmptyReplyRetries int

	// EmptyReplyMaxTokens overrides params.empty_reply_max_tokens when > 0:
	// the output cap for a retry after a reply cut off at its token limit.
	// When neither is set, the retry doubles the request's max_tokens, or
	// asks for 16384 when the request set none. Negative is a ConfigError;
	// sub-agents do not inherit it.
	EmptyReplyMaxTokens int

	// CommandEnv adds KEY=VALUE pairs to the environment of every command the
	// run_command tool executes. A nil or empty value keeps the v1.12.0 sandbox
	// environment unchanged. Pairs are appended after the sandbox entries, so
	// proxy, CA, git and gh settings reach model-chosen commands; each pair is
	// split at the first '=', so values may contain '=', ':', '/' and '@'. An
	// entry without '=', an empty key, a key containing '=', a NUL byte, or a key
	// the sandbox owns or inherits (HOME, TMPDIR, PATH, LANG, LC_ALL, USER,
	// LOGNAME, TERM) is a ConfigError in live and dry-run modes.
	// Values are treated as secrets. Validation errors name only the entry index
	// or key, never a value. Command output, model requests and Result can
	// contain values, so the runner does not redact them. Sub-agents started
	// through call_agent do not inherit CommandEnv; only a Run the embedder
	// starts receives its own Options.CommandEnv.
	CommandEnv []string

	// CommandSandbox enables the opt-in OS filesystem sandbox for the
	// run_command tool on this run, in addition to the agent's own
	// command_sandbox TOML key. On Linux the child runs under a strict Landlock
	// profile; on macOS it runs under a strict sandbox-exec profile. Both
	// confine read+write to the workdir, allow read+exec on the system runtime
	// allowlist, allow read+write on /dev, block writes outside the workdir,
	// and keep network access allowed. Its zero value keeps today's
	// heuristic-only guard unless the agent TOML sets command_sandbox = true.
	// Requesting the sandbox where the platform sandbox is unavailable (Linux
	// below 5.13/without Landlock, or macOS without a working
	// /usr/bin/sandbox-exec) fails with a hard, actionable error, never a
	// silent fallback. Sub-agents use their own command_sandbox TOML setting
	// and do not inherit this field.
	CommandSandbox bool

	// APIKey, when non-empty, is used instead of the provider's API key env var
	// and config.toml api_key.
	// Precedence is Options > env var > config.toml. An empty value means unset.
	// The value is never printed; sub-agents do not inherit the value.
	// Ignored when the provider is bedrock.
	APIKey string

	// BaseURL, when non-empty, is used instead of the base URL lookup
	// (AXE_<PROVIDER>_BASE_URL env var, then config.toml).
	// Precedence is Options > env var > config.toml. An empty value means unset.
	// The value is never printed; sub-agents do not inherit the value.
	// Ignored when the provider is bedrock.
	BaseURL string

	// I/O (nil defaults to os.Stdout / os.Stderr / os.Stdin)
	Stdout io.Writer
	Stderr io.Writer
	Stdin  io.Reader
}
