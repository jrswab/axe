package agentrun

import (
	"context"
	"io"
	"time"

	"github.com/jrswab/axe/internal/agent"
	"github.com/jrswab/axe/internal/artifact"
	"github.com/jrswab/axe/internal/provider"
)

// Spec is everything one Agent Run needs. Each field mirrors one
// runner.Options input with the same explicit-versus-omitted meaning.
type Spec struct {
	AgentName  string   // agent to load
	AgentsDirs []string // extra search directories, searched first, in order

	Model   string // model override; "" keeps the agent's model
	Skill   string // skill override; "" keeps the agent's skill
	Workdir string // workdir override; "" keeps the agent's workdir

	Prompt   string             // blank or whitespace means absent
	Stdin    io.Reader          // nil reads the process stdin
	Messages []provider.Message // nil or empty means absent

	Timeout   int  // 0 uses TOML, then 120
	MaxTokens *int // nil uses TOML; non-nil (including 0) is explicit; negative is a config failure
	MaxTurns  int  // 0 uses TOML, then 50; negative is a config failure

	Tools      []string                // nil uses TOML; non-nil (including empty) replaces it
	MCPServers []agent.MCPServerConfig // added after the TOML servers

	APIKey  string // "" uses env, then config
	BaseURL string // "" uses env, then config
	Stream  bool   // OR-ed with TOML stream

	ArtifactDir   string // "" uses TOML artifact settings
	KeepArtifacts bool   // keep a generated artifact directory

	ToolHook     ToolHook     // nil means none
	ToolObserver ToolObserver // nil means none

	Verbose      bool
	Stderr       io.Writer // nil means os.Stderr
	StreamWriter io.Writer // nil means no incremental text output

	// Construct is the provider constructor seam; nil uses the built-in
	// constructor for the model's provider.
	Construct func(provider.Resolved) (provider.Provider, error)
}

// Cause classifies how a run ended.
type Cause string

const (
	// CauseOK is a successful run.
	CauseOK Cause = "ok"
	// CauseCeiling is a run stopped by its token budget or by an expired
	// deadline.
	CauseCeiling Cause = "ceiling"
	// CauseConfig is a configuration failure.
	CauseConfig Cause = "config"
	// CauseRuntime is a runtime failure.
	CauseRuntime Cause = "runtime"
	// CauseCancelled is a run whose context was cancelled with no passed
	// deadline.
	CauseCancelled Cause = "cancelled"
)

// Failure is the error of a run that ended with cause config, runtime,
// cancelled or ceiling (a deadline ceiling, and a nested budget ceiling
// before the first call). Msg and Err carry the message and wrapped error the
// runner reports. ProviderCall marks an unmapped error returned by a provider
// call; then Msg is empty.
type Failure struct {
	Cause        Cause
	Msg          string
	Err          error
	ProviderCall bool
}

// Error returns Msg, followed by the wrapped error's text when there is one.
// A provider-call failure has no Msg, so its text is the wrapped error's alone.
func (f *Failure) Error() string {
	if f.Err != nil {
		if f.Msg == "" {
			return f.Err.Error()
		}
		return f.Msg + ": " + f.Err.Error()
	}
	return f.Msg
}

// Unwrap returns the wrapped error.
func (f *Failure) Unwrap() error {
	return f.Err
}

// CallRecord describes one tool call of a turn, including denied and stubbed
// calls, with untruncated output.
type CallRecord struct {
	Name      string
	Arguments map[string]string
	Output    string
	IsError   bool
	Turn      int
	Duration  time.Duration
}

// BudgetState is the token budget status of a run.
type BudgetState struct {
	Max      int
	Used     int
	Exceeded bool
}

// Outcome is the result of a run.
type Outcome struct {
	Text  string
	Cause Cause
	Err   *Failure // nil for ok and for a budget ceiling once a provider call was made; non-nil for a deadline ceiling

	Model       string
	StopReason  string
	CacheStatus string

	InputTokens      int
	OutputTokens     int
	CacheReadTokens  int
	CacheWriteTokens int
	Cost             float64

	ToolCalls     int
	Calls         []CallRecord
	Messages      []provider.Message
	RetryAttempts int

	// Artifacts is nil when the artifact system is inactive and non-nil
	// when it is active, even if empty.
	Artifacts []artifact.Entry

	Budget BudgetState

	// Streamed is true when the text was already written to the stream writer.
	Streamed bool
}

// DryRunInfo is the resolved context of a dry run.
type DryRunInfo struct {
	Model           string
	Workdir         string
	Timeout         int
	Params          string
	Budget          int
	Stream          bool
	SystemPrompt    string
	Skill           string
	Files           []string
	UserMessage     string
	Memory          string
	MemoryEnabled   bool
	Tools           []string
	MCPServers      []string
	SubAgents       []string
	MaxDepth        int
	Parallel        bool
	SubAgentTimeout int
	MessageCount    int
}

// ToolAction specifies how the run handles a tool call.
type ToolAction string

const (
	// ToolAllow dispatches the tool call normally.
	ToolAllow ToolAction = "allow"
	// ToolDeny returns an error result without running the tool.
	ToolDeny ToolAction = "deny"
	// ToolStub substitutes a normal result without running the tool.
	ToolStub ToolAction = "stub"
)

// ToolCall is the tool call a ToolHook decides on.
type ToolCall struct {
	ID        string
	Name      string
	Arguments map[string]string
}

// ToolDecision is the host's decision for a tool call.
type ToolDecision struct {
	Action  ToolAction
	Content string
}

// ToolHook decides whether a tool call is allowed, denied or stubbed.
type ToolHook func(ctx context.Context, call ToolCall) (ToolDecision, error)

// ToolEvent contains metadata about a completed tool call, never result text.
type ToolEvent struct {
	Call          ToolCall
	Action        ToolAction
	CallID        string
	IsError       bool
	ContentLength int
	Duration      time.Duration
	Turn          int
}

// ToolObserver receives metadata about each completed tool call.
type ToolObserver func(ctx context.Context, ev ToolEvent)
