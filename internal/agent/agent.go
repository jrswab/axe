package agent

import (
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	"github.com/BurntSushi/toml"
	"github.com/jrswab/axe/internal/toolname"
	"github.com/jrswab/axe/internal/xdg"
)

// ValidationError represents an agent configuration validation failure.
type ValidationError struct {
	msg string
}

func (e *ValidationError) Error() string {
	return e.msg
}

// MemoryConfig holds memory sub-configuration for an agent.
type MemoryConfig struct {
	Enabled    bool   `toml:"enabled"`
	Path       string `toml:"path"`
	LastN      int    `toml:"last_n"`
	MaxEntries int    `toml:"max_entries"`
}

// ResponseFormatConfig holds response format configuration for structured output.
// It supports two TOML forms:
//
//	[params]
//	response_format = "json_object"          # string shorthand
//
//	[params.response_format]                  # table form (required for json_schema)
//	type = "json_schema"
//	[params.response_format.schema]
//	name = "my_schema"
//	type = "object"
type ResponseFormatConfig struct {
	Type string `toml:"type"`
	// Schema holds an inline JSON Schema object for type = "json_schema".
	Schema map[string]interface{} `toml:"schema"`
}

// UnmarshalTOML allows response_format to be either a string shorthand
// (e.g. response_format = "json_object") or a full table with type and schema.
func (r *ResponseFormatConfig) UnmarshalTOML(data interface{}) error {
	switch v := data.(type) {
	case string:
		r.Type = v
	case map[string]interface{}:
		if t, ok := v["type"].(string); ok {
			r.Type = t
		}
		if s, ok := v["schema"].(map[string]interface{}); ok {
			r.Schema = s
		}
	default:
		return fmt.Errorf("response_format must be a string or table, got %T", data)
	}
	return nil
}

// IsSet returns true if a response format type has been configured
// and is not the default "text" (which is equivalent to omitted).
func (r ResponseFormatConfig) IsSet() bool {
	return r.Type != "" && r.Type != "text"
}

// ParamsConfig holds model parameter overrides for an agent.
type ParamsConfig struct {
	Temperature float64 `toml:"temperature"`
	// TemperatureSet reports whether the agent TOML explicitly configured temperature, including zero.
	TemperatureSet  bool                 `toml:"-"`
	MaxTokens       int                  `toml:"max_tokens"`
	ReasoningEffort string               `toml:"reasoning_effort"`
	CacheEnabled    *bool                `toml:"cache_enabled"`
	ResponseFormat  ResponseFormatConfig `toml:"response_format"`
	// EmptyReplyRetries is how many times a run retries a reply with no
	// content and no tool calls before failing. 0 (the default) keeps the
	// pre-1.14 behaviour: such a reply ends the run successfully.
	EmptyReplyRetries int `toml:"empty_reply_retries"`
	// EmptyReplyMaxTokens is the output cap for a retry after a reply cut off
	// at its token limit. 0 means double max_tokens, or 16384 when unset.
	EmptyReplyMaxTokens int `toml:"empty_reply_max_tokens"`
}

// RetryConfig holds retry sub-configuration for an agent.
type RetryConfig struct {
	MaxRetries     int    `toml:"max_retries"`
	Backoff        string `toml:"backoff"`
	InitialDelayMs int    `toml:"initial_delay_ms"`
	MaxDelayMs     int    `toml:"max_delay_ms"`
}

// BudgetConfig holds budget sub-configuration for an agent.
type BudgetConfig struct {
	MaxTokens int `toml:"max_tokens"`
}

// ArtifactsConfig holds artifact sub-configuration for an agent.
type ArtifactsConfig struct {
	Enabled      bool   `toml:"enabled"`
	Dir          string `toml:"dir"`
	DefaultWrite bool   `toml:"default_write"`
}

// SubAgentsConfig holds sub-agent execution configuration for an agent.
type SubAgentsConfig struct {
	MaxDepth int   `toml:"max_depth"`
	Parallel *bool `toml:"parallel"`
	Timeout  int   `toml:"timeout"`
}

// MCPServerConfig holds Model Context Protocol server configuration.
type MCPServerConfig struct {
	Name      string            `toml:"name"`
	URL       string            `toml:"url"`
	Transport string            `toml:"transport"`
	Headers   map[string]string `toml:"headers"`
}

// AgentConfig represents a parsed agent TOML configuration file.
type AgentConfig struct {
	Name           string            `toml:"name"`
	Description    string            `toml:"description"`
	Model          string            `toml:"model"`
	SystemPrompt   string            `toml:"system_prompt"`
	Skill          string            `toml:"skill"`
	Files          []string          `toml:"files"`
	Workdir        string            `toml:"workdir"`
	Timeout        int               `toml:"timeout"`
	MaxTurns       int               `toml:"max_turns"`
	Stream         bool              `toml:"stream"`
	Tools          []string          `toml:"tools"`
	CommandSandbox bool              `toml:"command_sandbox"`
	AllowedHosts   []string          `toml:"allowed_hosts"`
	MCPServers     []MCPServerConfig `toml:"mcp_servers"`
	SubAgents      []string          `toml:"sub_agents"`
	SubAgentsConf  SubAgentsConfig   `toml:"sub_agents_config"`
	Memory         MemoryConfig      `toml:"memory"`
	Params         ParamsConfig      `toml:"params"`
	Retry          RetryConfig       `toml:"retry"`
	Budget         BudgetConfig      `toml:"budget"`
	Artifacts      ArtifactsConfig   `toml:"artifacts"`
}

// Validate checks that required fields are present in the agent configuration.
// It checks name first (fail-fast): if name is missing, it returns that error
// without checking model.
func Validate(cfg *AgentConfig) error {
	if strings.TrimSpace(cfg.Name) == "" {
		return &ValidationError{msg: "agent config missing required field: name"}
	}
	if strings.TrimSpace(cfg.Model) == "" {
		return &ValidationError{msg: "agent config missing required field: model"}
	}
	if cfg.SubAgentsConf.MaxDepth < 0 {
		return &ValidationError{msg: "sub_agents_config.max_depth must be non-negative"}
	}
	if cfg.SubAgentsConf.MaxDepth > 5 {
		return &ValidationError{msg: "sub_agents_config.max_depth cannot exceed 5"}
	}
	if cfg.SubAgentsConf.Timeout < 0 {
		return &ValidationError{msg: "sub_agents_config.timeout must be non-negative"}
	}
	if cfg.Timeout < 0 {
		return &ValidationError{msg: "timeout must be non-negative"}
	}
	if cfg.MaxTurns < 0 {
		return &ValidationError{msg: "max_turns must be non-negative"}
	}
	if cfg.Memory.LastN < 0 {
		return &ValidationError{msg: "memory.last_n must be non-negative"}
	}
	if cfg.Memory.MaxEntries < 0 {
		return &ValidationError{msg: "memory.max_entries must be non-negative"}
	}
	validTools := toolname.ValidNames()
	for _, name := range cfg.Tools {
		if !validTools[name] {
			return &ValidationError{msg: fmt.Sprintf("unknown tool %q in tools config", name)}
		}
	}

	if err := ValidateMCPServers(cfg.MCPServers, "mcp_servers"); err != nil {
		return err
	}

	if cfg.Retry.MaxRetries < 0 {
		return &ValidationError{msg: "retry.max_retries must be non-negative"}
	}
	if cfg.Retry.Backoff != "" && cfg.Retry.Backoff != "exponential" && cfg.Retry.Backoff != "linear" && cfg.Retry.Backoff != "fixed" {
		return &ValidationError{msg: "retry.backoff must be one of: exponential, linear, fixed"}
	}
	if cfg.Retry.InitialDelayMs < 0 {
		return &ValidationError{msg: "retry.initial_delay_ms must be non-negative"}
	}
	if cfg.Retry.MaxDelayMs < 0 {
		return &ValidationError{msg: "retry.max_delay_ms must be non-negative"}
	}
	if cfg.Retry.InitialDelayMs > 0 && cfg.Retry.MaxDelayMs > 0 && cfg.Retry.MaxDelayMs < cfg.Retry.InitialDelayMs {
		return &ValidationError{msg: "retry.max_delay_ms must be >= retry.initial_delay_ms"}
	}

	if cfg.Budget.MaxTokens < 0 {
		return &ValidationError{msg: "budget.max_tokens must be non-negative"}
	}

	if cfg.Params.EmptyReplyRetries < 0 {
		return &ValidationError{msg: "params.empty_reply_retries must be non-negative"}
	}
	if cfg.Params.EmptyReplyMaxTokens < 0 {
		return &ValidationError{msg: "params.empty_reply_max_tokens must be non-negative"}
	}

	if len(cfg.Params.ResponseFormat.Schema) > 0 && cfg.Params.ResponseFormat.Type == "" {
		return &ValidationError{msg: "params.response_format.type is required when params.response_format.schema is set"}
	}
	if cfg.Params.ResponseFormat.IsSet() {
		switch cfg.Params.ResponseFormat.Type {
		case "text", "json_object", "json_schema":
		default:
			return &ValidationError{msg: fmt.Sprintf("params.response_format.type must be one of: text, json_object, json_schema; got %q", cfg.Params.ResponseFormat.Type)}
		}
		if cfg.Params.ResponseFormat.Type == "json_schema" && len(cfg.Params.ResponseFormat.Schema) == 0 {
			return &ValidationError{msg: "params.response_format.schema is required when type is json_schema"}
		}
	}

	if cfg.Artifacts.Dir != "" && !cfg.Artifacts.Enabled {
		return &ValidationError{msg: "artifacts.dir is set but artifacts.enabled is false"}
	}
	if strings.Contains(cfg.Artifacts.Dir, "..") {
		return &ValidationError{msg: "artifacts.dir must not contain path traversal sequences"}
	}

	return nil
}

// ValidateMCPServers checks MCP server configuration, using prefix to label errors.
func ValidateMCPServers(servers []MCPServerConfig, prefix string) error {
	seenMCPNames := make(map[string]struct{}, len(servers))
	for i, server := range servers {
		if strings.TrimSpace(server.Name) == "" {
			return &ValidationError{msg: fmt.Sprintf("%s[%d].name is required", prefix, i)}
		}
		if strings.TrimSpace(server.URL) == "" {
			return &ValidationError{msg: fmt.Sprintf("%s[%d].url is required", prefix, i)}
		}
		parsedURL, err := url.ParseRequestURI(strings.TrimSpace(server.URL))
		if err != nil {
			return &ValidationError{msg: fmt.Sprintf("%s[%d].url is invalid: %v", prefix, i, err)}
		}
		if parsedURL.Scheme != "http" && parsedURL.Scheme != "https" {
			return &ValidationError{msg: fmt.Sprintf("%s[%d].url must use http or https scheme, got %q", prefix, i, parsedURL.Scheme)}
		}
		if parsedURL.Host == "" {
			return &ValidationError{msg: fmt.Sprintf("%s[%d].url must include a host", prefix, i)}
		}
		if server.Transport != "sse" && server.Transport != "streamable-http" {
			return &ValidationError{msg: fmt.Sprintf("%s[%d].transport must be one of: sse, streamable-http", prefix, i)}
		}
		if _, exists := seenMCPNames[server.Name]; exists {
			return &ValidationError{msg: fmt.Sprintf("%s names must be unique: %q", prefix, server.Name)}
		}
		seenMCPNames[server.Name] = struct{}{}
	}
	return nil
}

// loadFromPath reads and parses an agent TOML configuration file from a specific path.
// It returns the raw read/parse/validate errors (without any wrapping) so the caller
// can handle them appropriately.
func loadFromPath(path string) (*AgentConfig, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}

	var cfg AgentConfig
	md, err := toml.Decode(string(data), &cfg)
	if err != nil {
		return nil, err
	}
	cfg.Params.TemperatureSet = md.IsDefined("params", "temperature")

	if err := Validate(&cfg); err != nil {
		return nil, err
	}

	return &cfg, nil
}

// SearchDir is one directory in an agent search order. Untrusted marks a
// project-local auto-discovery directory (<base>/axe/agents): configs found
// there are untrusted project configs unless the run trusts project agents.
// ProjectRoot is the directory such configs are confined to.
type SearchDir struct {
	Path        string
	Untrusted   bool
	ProjectRoot string
}

// Source describes where LoadWithSource found an agent configuration.
type Source struct {
	Path        string
	Untrusted   bool
	ProjectRoot string
}

// Load reads and parses an agent TOML configuration file by name.
// The name parameter is the agent name without the .toml extension.
// searchDirs is a list of directories to search first, before falling back to the global XDG config dir.
// All searchDirs passed to Load are treated as trusted; use LoadWithSource
// with SearchDir entries to classify auto-discovered project directories.
func Load(name string, searchDirs []string) (*AgentConfig, error) {
	dirs := make([]SearchDir, len(searchDirs))
	for i, dir := range searchDirs {
		dirs[i] = SearchDir{Path: dir}
	}
	cfg, _, err := LoadWithSource(name, dirs)
	return cfg, err
}

// LoadWithSource reads and parses an agent TOML configuration file by name,
// returning the config and its source classification. The global XDG config
// fallback is always trusted.
func LoadWithSource(name string, searchDirs []SearchDir) (*AgentConfig, Source, error) {
	// Validate name: must be non-empty and must not contain path separators or traversal sequences
	if strings.TrimSpace(name) == "" {
		return nil, Source{}, fmt.Errorf("agent name must not be empty")
	}
	if strings.ContainsAny(name, "/\\") || strings.Contains(name, "..") {
		return nil, Source{}, fmt.Errorf("agent name %q must not contain path separators or traversal sequences", name)
	}
	for _, dir := range searchDirs {
		path := filepath.Join(dir.Path, name+".toml")
		cfg, err := loadFromPath(path)
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				continue // file doesn't exist in this dir, try next
			}
			// File exists but failed to load (parse error, validation error, etc.)
			// Check if it's a validation error - pass through unchanged
			var valErr *ValidationError
			if errors.As(err, &valErr) {
				return nil, Source{}, err
			}
			// Wrap other errors with context
			return nil, Source{}, fmt.Errorf("failed to parse agent config %q: %w", name, err)
		}
		root := dir.ProjectRoot
		if dir.Untrusted && root == "" {
			root = "."
		}
		return cfg, Source{Path: path, Untrusted: dir.Untrusted, ProjectRoot: root}, nil
	}

	// Fall back to global XDG config dir
	configDir, err := xdg.GetConfigDir()
	if err != nil {
		return nil, Source{}, err
	}
	path := filepath.Join(configDir, "agents", name+".toml")
	cfg, err := loadFromPath(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, Source{}, fmt.Errorf("agent config not found: %s", name)
		}
		var valErr *ValidationError
		if errors.As(err, &valErr) {
			return nil, Source{}, err
		}
		return nil, Source{}, fmt.Errorf("failed to parse agent config %q: %w", name, err)
	}
	return cfg, Source{Path: path}, nil
}

// List returns all valid agent configurations from the agents directory.
// Invalid files are silently skipped. If the agents directory does not exist,
// an empty slice is returned.
// searchDirs is a list of directories to search first, before falling back to the global XDG config dir.
func List(searchDirs []string) ([]AgentConfig, error) {
	seen := make(map[string]struct{})
	var agents []AgentConfig

	// Collect all directories to search: searchDirs first, then global XDG dir
	var allDirs []string
	allDirs = append(allDirs, searchDirs...)

	configDir, err := xdg.GetConfigDir()
	if err != nil {
		return nil, err
	}
	allDirs = append(allDirs, filepath.Join(configDir, "agents"))

	// Process directories in order (earlier = higher precedence)
	for _, agentsDir := range allDirs {
		entries, err := os.ReadDir(agentsDir)
		if err != nil {
			// Silently skip non-existent directories
			if os.IsNotExist(err) {
				continue
			}
			return nil, err
		}

		for _, entry := range entries {
			if entry.IsDir() {
				continue
			}
			if !strings.HasSuffix(entry.Name(), ".toml") {
				continue
			}
			name := strings.TrimSuffix(entry.Name(), ".toml")

			// Skip if we've already seen this agent name (first occurrence wins)
			if _, exists := seen[name]; exists {
				continue
			}

			// Try to load from this specific path
			path := filepath.Join(agentsDir, entry.Name())
			cfg, err := loadFromPath(path)
			if err != nil {
				continue // skip invalid files
			}

			seen[name] = struct{}{}
			agents = append(agents, *cfg)
		}
	}

	return agents, nil
}

// @anchor:config-trust:agent-name ValidateName rejects agent names that
// could escape the agents directory or break out of the scaffolded TOML
// string before the name is joined into a path or interpolated into TOML:
// names containing path separators, "..", quotes, or control characters
// (including an empty name) are refused with an actionable error.
// Default-on for every caller of `axe agents init`, `axe agents edit`, and
// Scaffold.
func ValidateName(name string) error {
	if name == "" {
		return errors.New(`invalid agent name "": name must not be empty`)
	}
	if strings.ContainsAny(name, `\/`) {
		return fmt.Errorf("invalid agent name %q: name must not contain path separators", name)
	}
	if strings.Contains(name, "..") {
		return fmt.Errorf(`invalid agent name %q: name must not contain ".."`, name)
	}
	if strings.ContainsAny(name, `"'`) {
		return fmt.Errorf("invalid agent name %q: name must not contain quotes", name)
	}
	for _, r := range name {
		if r < 0x20 || r == 0x7f {
			return fmt.Errorf("invalid agent name %q: name must not contain control characters", name)
		}
	}
	return nil
}

// Scaffold returns a TOML template string for a new agent configuration.
// The name argument is interpolated into the template.
func Scaffold(name string) (string, error) {
	if err := ValidateName(name); err != nil {
		return "", err
	}
	tmpl := `name = "` + name + `"
description = ""

# Full provider/model per models.dev
model = "provider/model-name"

# Agent persona (optional)
# system_prompt = ""

# Default skill (optional, can be overridden with --skill flag)
# skill = ""

# Context files - glob patterns resolved from workdir or cwd (optional)
# files = []

# Working directory (optional)
# workdir = ""

# Run timeout in seconds (optional, default: 120)
# timeout = 120

# Maximum conversation turns when tools are enabled (optional, default: 50)
# max_turns = 50

# Enable streaming responses (optional, default: false)
# stream = false

# Tools this agent can use (optional)
# Valid: list_directory, read_file, write_file, edit_file, run_command, url_fetch, web_search, context_search, searchapi_search, serpapi_search, tinyfish_search
# tools = []

# Restrict url_fetch hosts (optional, omit to inherit parent's list)
# For context_search, include api.context.dev in a nonempty list.
# For searchapi_search, include www.searchapi.io.
# For serpapi_search, include serpapi.com in a nonempty list.
# For tinyfish_search, include api.search.tinyfish.ai in a nonempty list.
# This restricts the API destination, not returned citation hosts.
# allowed_hosts = []

# Sub-agents this agent can invoke (optional)
# sub_agents = []

# [sub_agents_config]
# max_depth = 3
# parallel = true
# timeout = 120

# MCP server connections (optional)
# [[mcp_servers]]
# name = "my-tools"
# url = "https://my-mcp-server.example.com/sse"
# transport = "sse"
# headers = { Authorization = "Bearer ${MY_TOKEN}" }

# [memory]
# enabled = false
# path = ""
# last_n = 10
# max_entries = 100

# [params]
# temperature = 0.3
# max_tokens = 4096
# reasoning_effort = "low" # Optional, passed through unchanged. Empty means omit.
# empty_reply_retries = 0 # Retries of a reply with no content and no tool calls. 0 = off.
# empty_reply_max_tokens = 0 # Output cap for a retry after a cut-off reply. 0 = double max_tokens, or 16384.
# response_format = "json_object"
# For json_schema with validation, use the table form instead:
# [params.response_format]
# type = "json_schema"
# [params.response_format.schema]
# name = "my_schema"
# type = "object"

# [retry]
# max_retries = 0
# backoff = "exponential"
# initial_delay_ms = 500
# max_delay_ms = 30000

# [budget]
# max_tokens = 0

# [artifacts]
# enabled = false
# dir = ""
# default_write = false
`
	return tmpl, nil
}

// BuildSearchDirs builds the search directories slice from a flag value and base directory.
// If flagDir is non-empty, it is appended as the first element.
// The auto-discovery path (baseDir/axe/agents) is always appended.
func BuildSearchDirs(flagDir string, baseDir string) []string {
	var dirs []string
	if flagDir != "" {
		dirs = append(dirs, flagDir)
	}
	dirs = append(dirs, filepath.Join(baseDir, "axe", "agents"))
	return dirs
}

// @anchor:config-trust:configuration Classify --agents-dir/Options.AgentsDirs
// as trusted and auto-discovered <base>/axe/agents as untrusted project configs.
// BuildSearchDirsWithTrust builds the classified search order for execution:
// flagDir (--agents-dir / Options.AgentsDirs) is trusted, and the
// auto-discovered <baseDir>/axe/agents directory is marked untrusted and
// confined to baseDir as its project root.
func BuildSearchDirsWithTrust(flagDir string, baseDir string) []SearchDir {
	var dirs []SearchDir
	if flagDir != "" {
		dirs = append(dirs, SearchDir{Path: flagDir})
	}
	dirs = append(dirs, SearchDir{
		Path:        filepath.Join(baseDir, "axe", "agents"),
		Untrusted:   true,
		ProjectRoot: baseDir,
	})
	return dirs
}

// tomlDecode is a package-level wrapper for toml.Decode, used by tests.
var tomlDecode = toml.Decode
