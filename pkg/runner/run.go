package runner

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"time"
	"unicode/utf8"

	"github.com/jrswab/axe/internal/agent"
	"github.com/jrswab/axe/internal/agentrun"
	"github.com/jrswab/axe/internal/provider"
	"github.com/jrswab/axe/internal/refusal"
)

const maxToolOutputBytes = 1024

// Run executes an agent with the given options and returns the result.
func Run(ctx context.Context, opts Options) (*Result, error) {
	return run(ctx, opts, nil)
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

// run executes the agent. construct is the provider constructor seam; nil uses
// the built-in constructor for the model's provider.
func run(ctx context.Context, opts Options, construct func(provider.Resolved) (provider.Provider, error)) (*Result, error) {
	start := time.Now()

	if opts.DryRun {
		info, err := agentrun.Plan(specFromOptions(opts, construct))
		if err != nil {
			var f *agentrun.Failure
			if !errors.As(err, &f) {
				// Unreachable: Plan only returns *agentrun.Failure; guards against a nil dereference.
				return nil, &RuntimeError{Msg: "dry run failed", Err: err}
			}
			return nil, failureError(f)
		}
		return &Result{
			Content:    "",
			DryRun:     true,
			DryRunInfo: dryRunInfoFromPlan(info),
			DurationMs: time.Since(start).Milliseconds(),
		}, nil
	}

	stdout := opts.Stdout
	if stdout == nil {
		stdout = os.Stdout
	}

	o := agentrun.Run(ctx, specFromOptions(opts, construct))
	if o.Err != nil || (o.Cause != agentrun.CauseOK && o.Cause != agentrun.CauseCeiling) {
		if o.Err == nil {
			// Unreachable: a failed Outcome always carries Err; guards against a nil dereference.
			return nil, &RuntimeError{Msg: "agent run failed"}
		}
		return nil, failureError(o.Err)
	}

	result := resultFromOutcome(o, opts, start)

	// JSON output or text
	if opts.JSON {
		if result.ToolCallDetails == nil {
			result.ToolCallDetails = make([]ToolCallDetail, 0)
		}
		data, err := json.Marshal(result)
		if err != nil {
			return nil, &RuntimeError{Msg: "failed to marshal JSON output", Err: err}
		}
		_, _ = fmt.Fprintln(stdout, string(data))
	} else if !o.Streamed {
		_, _ = io.WriteString(stdout, o.Text)
	}

	// Return budget exceeded error after the output
	if o.Cause == agentrun.CauseCeiling {
		return nil, &BudgetExceededError{Used: o.Budget.Used, Max: o.Budget.Max}
	}

	return result, nil
}

// drainEventStream consumes all events from a stream and constructs a Response.
// If w is non-nil, text events are written to it incrementally.
func drainEventStream(stream *provider.EventStream, w io.Writer) (*provider.Response, error) {
	return agentrun.DrainEventStream(stream, w)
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

func mapProviderError(err error) error {
	var provErr *provider.ProviderError
	if AsProviderError(err, &provErr) {
		switch provErr.Category {
		case provider.ErrCategoryAuth:
			return &RuntimeError{Msg: "provider auth error: check credentials/token (" + provErr.Message + ")", Err: provErr}
		case provider.ErrCategoryRateLimit:
			return &RuntimeError{Msg: "provider rate limit error: backoff or increase quota (" + provErr.Message + ")", Err: provErr}
		case provider.ErrCategoryTimeout, provider.ErrCategoryOverloaded, provider.ErrCategoryServer:
			return &RuntimeError{Msg: "provider " + string(provErr.Category) + " error: retry with backoff (" + provErr.Message + ")", Err: provErr}
		case provider.ErrCategoryBadRequest:
			return &RuntimeError{Msg: "bad request: validate request parameters (" + provErr.Message + ")", Err: provErr}
		}
	}
	return &RuntimeError{Msg: "provider call failed", Err: err}
}

// specFromOptions translates Options into an agentrun.Spec, keeping each
// field's explicit-versus-omitted meaning.
// @anchor:agentrun:integration Map runner Options to an agentrun Spec and an Outcome back to Result, stdout and runner error types.
func specFromOptions(opts Options, construct func(provider.Resolved) (provider.Provider, error)) agentrun.Spec {
	var streamWriter io.Writer
	if !opts.JSON {
		streamWriter = opts.Stdout
		if streamWriter == nil {
			streamWriter = os.Stdout
		}
	}
	return agentrun.Spec{
		AgentName:     opts.AgentName,
		AgentsDirs:    opts.AgentsDirs,
		Model:         opts.Model,
		Skill:         opts.Skill,
		Workdir:       opts.Workdir,
		Prompt:        opts.Prompt,
		Stdin:         opts.Stdin,
		Messages:      toProviderMessages(opts.Messages),
		Timeout:       opts.Timeout,
		MaxTokens:     opts.MaxTokens,
		MaxTurns:      opts.MaxTurns,
		Tools:         opts.Tools,
		MCPServers:    mcpServerConfigs(opts.MCPServers),
		APIKey:        opts.APIKey,
		BaseURL:       opts.BaseURL,
		Stream:        opts.Stream,
		ArtifactDir:   opts.ArtifactDir,
		KeepArtifacts: opts.KeepArtifacts,
		ToolHook:      hookFromOptions(opts.ToolHook),
		ToolObserver:  observerFromOptions(opts.ToolObserver),
		Verbose:       opts.Verbose,
		Stderr:        opts.Stderr,
		StreamWriter:  streamWriter,
		Construct:     construct,
	}
}

// hookFromOptions converts a public ToolHook into the engine's hook. It
// returns nil for a nil hook.
func hookFromOptions(hook ToolHook) agentrun.ToolHook {
	if hook == nil {
		return nil
	}
	return func(ctx context.Context, call agentrun.ToolCall) (agentrun.ToolDecision, error) {
		d, err := hook(ctx, ToolCall{ID: call.ID, Name: call.Name, Arguments: call.Arguments})
		return agentrun.ToolDecision{Action: agentrun.ToolAction(d.Action), Content: d.Content}, err
	}
}

// observerFromOptions converts a public ToolObserver into the engine's
// observer. It returns nil for a nil observer.
func observerFromOptions(observer ToolObserver) agentrun.ToolObserver {
	if observer == nil {
		return nil
	}
	return func(ctx context.Context, ev agentrun.ToolEvent) {
		observer(ctx, ToolEvent{
			Call:          ToolCall{ID: ev.Call.ID, Name: ev.Call.Name, Arguments: ev.Call.Arguments},
			Action:        ToolAction(ev.Action),
			CallID:        ev.CallID,
			IsError:       ev.IsError,
			ContentLength: ev.ContentLength,
			Duration:      ev.Duration,
			Turn:          ev.Turn,
		})
	}
}

// dryRunInfoFromPlan converts the engine's dry-run information field by field.
func dryRunInfoFromPlan(info agentrun.DryRunInfo) *DryRunInfo {
	return &DryRunInfo{
		Model:           info.Model,
		Workdir:         info.Workdir,
		Timeout:         info.Timeout,
		Params:          info.Params,
		Budget:          info.Budget,
		Stream:          info.Stream,
		SystemPrompt:    info.SystemPrompt,
		Skill:           info.Skill,
		Files:           info.Files,
		UserMessage:     info.UserMessage,
		Memory:          info.Memory,
		MemoryEnabled:   info.MemoryEnabled,
		Tools:           info.Tools,
		MCPServers:      info.MCPServers,
		SubAgents:       info.SubAgents,
		MaxDepth:        info.MaxDepth,
		Parallel:        info.Parallel,
		SubAgentTimeout: info.SubAgentTimeout,
		MessageCount:    info.MessageCount,
	}
}

// resultFromOutcome builds the public Result from an ok or ceiling Outcome.
// ToolCallDetails is set only for JSON runs, Messages only when the caller
// passed a pre-built history, and Artifacts is nil when the artifact system
// was inactive.
func resultFromOutcome(o agentrun.Outcome, opts Options, start time.Time) *Result {
	result := &Result{
		Content:          o.Text,
		Model:            o.Model,
		InputTokens:      o.InputTokens,
		OutputTokens:     o.OutputTokens,
		Cost:             o.Cost,
		StopReason:       o.StopReason,
		CacheStatus:      o.CacheStatus,
		CacheReadTokens:  o.CacheReadTokens,
		CacheWriteTokens: o.CacheWriteTokens,
		ToolCalls:        o.ToolCalls,
		Refused:          refusal.Detect(o.Text),
		RetryAttempts:    o.RetryAttempts,
		Budget: BudgetState{
			Max:      o.Budget.Max,
			Used:     o.Budget.Used,
			Exceeded: o.Budget.Exceeded,
		},
	}
	if opts.JSON {
		for _, c := range o.Calls {
			input := c.Arguments
			if input == nil {
				input = map[string]string{}
			}
			result.ToolCallDetails = append(result.ToolCallDetails, ToolCallDetail{
				Name:       c.Name,
				Input:      input,
				Output:     truncateOutput(c.Output),
				IsError:    c.IsError,
				Turn:       c.Turn,
				DurationMs: c.Duration.Milliseconds(),
			})
		}
	}
	// Only populate Messages for callers who provided a pre-built history.
	if len(opts.Messages) > 0 {
		result.Messages = fromProviderMessages(o.Messages)
	}
	if o.Artifacts != nil {
		result.Artifacts = make([]ArtifactInfo, len(o.Artifacts))
		for i, e := range o.Artifacts {
			result.Artifacts[i] = ArtifactInfo{
				Path:  e.Path,
				Agent: e.Agent,
				Size:  e.Size,
			}
		}
	}
	result.DurationMs = time.Since(start).Milliseconds()
	return result
}

// failureError rebuilds the runner error type for a non-nil engine failure:
// a provider-call failure goes through mapProviderError (D4); otherwise config
// is a *ConfigError and every other cause a *RuntimeError, both with the
// failure's Msg and Err and never wrapped.
func failureError(f *agentrun.Failure) error {
	if f.ProviderCall {
		return mapProviderError(f.Err)
	}
	if f.Cause == agentrun.CauseConfig {
		return &ConfigError{Msg: f.Msg, Err: f.Err}
	}
	return &RuntimeError{Msg: f.Msg, Err: f.Err}
}
