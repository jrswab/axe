package agentrun

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/jrswab/axe/internal/agent"
	"github.com/jrswab/axe/internal/artifact"
	"github.com/jrswab/axe/internal/budget"
	"github.com/jrswab/axe/internal/memory"
	"github.com/jrswab/axe/internal/provider"
	"github.com/jrswab/axe/internal/tool"
)

// failed is the Outcome of a run that ended with f.
func failed(f *Failure) Outcome {
	return Outcome{Cause: f.Cause, Err: f}
}

// Run executes one top-level Agent Run and reports its Outcome.
// @anchor:agentrun:entry Run one top-level Agent Run from a Spec and report its Outcome.
func Run(ctx context.Context, spec Spec) Outcome {
	start := time.Now()
	p, cleanup, f := prepare(spec, true)
	if f != nil {
		return failed(f)
	}
	defer cleanup()
	cfg := p.cfg
	stderr := spec.Stderr
	if stderr == nil {
		stderr = os.Stderr
	}

	ctx, cancel := context.WithTimeout(ctx, time.Duration(p.timeout)*time.Second)
	defer cancel()

	// Resolve credentials and create the retry-wrapped provider.
	prov, _, err := openProvider(provider.Setup{
		Model:     cfg.Model,
		Settings:  p.globalCfg,
		APIKey:    spec.APIKey,
		BaseURL:   spec.BaseURL,
		Retry:     cfg.Retry.ProviderRetry(spec.Verbose, stderr),
		Construct: spec.Construct,
	})
	if err != nil {
		var configErr *provider.SetupConfigError
		if errors.As(err, &configErr) {
			return failed(&Failure{Cause: CauseConfig, Msg: err.Error()})
		}
		// Every other Open error is a *provider.SetupConstructError.
		return failed(&Failure{Cause: CauseRuntime, Msg: "failed to create provider", Err: err})
	}
	// Contract guard: Open always returns a *provider.RetryProvider.
	retryProv, ok := prov.(*provider.RetryProvider)
	if !ok {
		return failed(&Failure{Cause: CauseRuntime, Msg: "failed to create provider", Err: fmt.Errorf("provider.Open returned %T, want *provider.RetryProvider", prov)})
	}

	// Build request
	var messages []provider.Message
	if len(spec.Messages) > 0 {
		messages = append([]provider.Message(nil), spec.Messages...)
	} else {
		messages = []provider.Message{{Role: "user", Content: p.userMessage}}
	}

	req := newRequest(cfg, p.modelName, p.systemPrompt, messages)

	tracker := budget.New(p.maxTokens)

	// Create tool registry and resolve configured tools
	registry := tool.NewRegistry()
	tool.RegisterAll(registry)

	if len(p.effectiveTools) > 0 {
		resolvedTools, resolveErr := registry.Resolve(p.effectiveTools)
		if resolveErr != nil {
			return failed(&Failure{Cause: CauseConfig, Msg: "failed to resolve tools", Err: resolveErr})
		}
		req.Tools = append(req.Tools, resolvedTools...)
	}

	// Sub-agent depth and call_agent injection
	depth := 0 // a top-level Run is always depth 0
	if len(cfg.SubAgents) > 0 && depth < p.maxDepth {
		req.Tools = append(req.Tools, tool.CallAgentTool(cfg.SubAgents))
	}

	mcpRouter, setupErr := connectMCP(ctx, p.effectiveMCP, req, spec.Verbose, stderr)
	if setupErr != nil {
		return failed(setupErr.mainFailure())
	}
	if mcpRouter != nil {
		defer func() { _ = mcpRouter.Close() }()
	}

	// Resolve whether streaming is actually usable.
	streamEnabled := spec.Stream || cfg.Stream
	if streamEnabled && !retryProv.SupportsStream() {
		streamEnabled = false
	}

	// Verbose: pre-call info
	if spec.Verbose {
		skillDisplay := cfg.Skill
		if skillDisplay == "" {
			skillDisplay = "(none)"
		}
		promptSource := "default"
		if len(spec.Messages) > 0 {
			promptSource = fmt.Sprintf("%d pre-built messages", len(spec.Messages))
		} else if strings.TrimSpace(spec.Prompt) != "" {
			promptSource = "flag"
		} else if strings.TrimSpace(p.stdinContent) != "" {
			promptSource = "stdin"
		}
		_, _ = fmt.Fprintf(stderr, "Model:    %s/%s\n", p.provName, p.modelName)
		_, _ = fmt.Fprintf(stderr, "Workdir:  %s\n", p.workdir)
		_, _ = fmt.Fprintf(stderr, "Skill:    %s\n", skillDisplay)
		_, _ = fmt.Fprintf(stderr, "Files:    %d file(s)\n", len(p.files))
		_, _ = fmt.Fprintf(stderr, "Prompt:   %s\n", promptSource)
		_, _ = fmt.Fprintf(stderr, "Timeout:  %ds\n", p.timeout)
		_, _ = fmt.Fprintf(stderr, "Params:   %s\n", paramsLine(cfg))
		if cfg.Memory.Enabled {
			if p.memoryCount > 0 {
				_, _ = fmt.Fprintf(stderr, "Memory:   %d entries loaded from %s\n", p.memoryCount, p.memoryPath)
			} else {
				_, _ = fmt.Fprintf(stderr, "Memory:   0 entries (no memory file)\n")
			}
		}
	}

	var resp *provider.Response
	var streamed bool

	sendRequest := func() error {
		if streamEnabled {
			stream, streamErr := retryProv.SendStream(ctx, req)
			if streamErr != nil {
				return streamErr
			}
			var textWriter io.Writer
			if spec.StreamWriter != nil && len(req.Tools) == 0 {
				textWriter = spec.StreamWriter
			}
			var drainErr error
			resp, drainErr = DrainEventStream(stream, textWriter)
			if drainErr != nil {
				return drainErr
			}
			resp.Model = req.Model
			if textWriter != nil {
				streamed = true
			}
			return nil
		}
		var sendErr error
		resp, sendErr = retryProv.Send(ctx, req)
		return sendErr
	}

	var totalInputTokens, totalOutputTokens, totalCacheReadTokens, totalCacheWriteTokens, totalToolCalls int
	var calls []CallRecord

	if len(req.Tools) == 0 {
		// Single-shot: no tools, no conversation loop
		if err := sendRequest(); err != nil {
			if spec.Verbose {
				_, _ = fmt.Fprintf(stderr, "Duration: %dms\n", time.Since(start).Milliseconds())
			}
			return failed(&Failure{Cause: CauseRuntime, Err: err, ProviderCall: true})
		}
		// Append assistant response to message history
		req.Messages = append(req.Messages, provider.Message{
			Role:    "assistant",
			Content: resp.Content,
		})
		totalInputTokens = resp.InputTokens
		totalOutputTokens = resp.OutputTokens
		totalCacheReadTokens = resp.CacheReadTokens
		totalCacheWriteTokens = resp.CacheWriteTokens
		tracker.Add(resp.InputTokens, resp.OutputTokens)

		if tracker.Exceeded() {
			_, _ = fmt.Fprintf(stderr, "budget exceeded: used %d of %d tokens\n", tracker.Used(), tracker.Max())
		}

		if spec.Verbose {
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
		// Determine parallel execution setting
		parallel := true
		if cfg.SubAgentsConf.Parallel != nil {
			parallel = *cfg.SubAgentsConf.Parallel
		}
		rs := &runState{
			cfg:             cfg,
			globalCfg:       p.globalCfg,
			registry:        registry,
			mcpRouter:       mcpRouter,
			depth:           depth,
			maxDepth:        p.maxDepth,
			parallel:        parallel,
			verbose:         spec.Verbose,
			stderr:          stderr,
			workdir:         p.workdir,
			allowedHosts:    cfg.AllowedHosts,
			artifactDir:     p.artifactDir,
			artifactTracker: p.artifactTracker,
			budgetTracker:   tracker,
			agentsDirs:      spec.AgentsDirs,
			hook:            spec.ToolHook,
		}

		// Conversation loop: handle tool calls
		budgetExceeded := false
		for turn := 0; turn < p.maxTurns; turn++ {
			// Check budget before making LLM call
			if tracker.Exceeded() {
				budgetExceeded = true
				break
			}

			if spec.Verbose {
				pendingToolCalls := 0
				for _, m := range req.Messages {
					if m.Role == "tool" {
						pendingToolCalls += len(m.ToolResults)
					}
				}
				if streamEnabled {
					_, _ = fmt.Fprintf(stderr, "[turn %d] Streaming request (%d messages)\n", turn+1, len(req.Messages))
				} else {
					_, _ = fmt.Fprintf(stderr, "[turn %d] Sending request (%d messages, %d tool calls pending)\n", turn+1, len(req.Messages), pendingToolCalls)
				}
			}

			if err := sendRequest(); err != nil {
				if spec.Verbose {
					_, _ = fmt.Fprintf(stderr, "Duration: %dms\n", time.Since(start).Milliseconds())
				}
				return failed(&Failure{Cause: CauseRuntime, Err: err, ProviderCall: true})
			}

			totalInputTokens += resp.InputTokens
			totalOutputTokens += resp.OutputTokens
			totalCacheReadTokens += resp.CacheReadTokens
			totalCacheWriteTokens += resp.CacheWriteTokens
			tracker.Add(resp.InputTokens, resp.OutputTokens)

			if spec.Verbose {
				label := "Received response"
				if streamEnabled {
					label = "Stream complete"
				}
				_, _ = fmt.Fprintf(stderr, "[turn %d] %s: %s (%d tool calls)\n", turn+1, label, resp.StopReason, len(resp.ToolCalls))
			}

			// Append assistant response to history before deciding if we continue
			req.Messages = append(req.Messages, provider.Message{
				Role:      "assistant",
				Content:   resp.Content,
				ToolCalls: resp.ToolCalls,
			})

			// No tool calls: conversation is done
			if len(resp.ToolCalls) == 0 {
				break
			}

			// Stop before executing tools if budget is exceeded
			if tracker.Exceeded() {
				budgetExceeded = true
				break
			}

			totalToolCalls += len(resp.ToolCalls)

			// Execute tool calls
			results, f := rs.executeToolCalls(ctx, resp.ToolCalls)
			if f != nil {
				return failed(f)
			}

			if spec.ToolObserver != nil {
				for i, tc := range resp.ToolCalls {
					ev := ToolEvent{
						Call:          ToolCall{ID: tc.ID, Name: tc.Name, Arguments: cloneArguments(tc.Arguments)},
						Action:        results[i].Action,
						CallID:        tc.ID,
						IsError:       results[i].Result.IsError,
						ContentLength: len(results[i].Result.Content),
						Duration:      results[i].Duration,
						Turn:          turn,
					}
					callToolObserver(ctx, spec.ToolObserver, ev, stderr)
				}
			}

			for i, tc := range resp.ToolCalls {
				calls = append(calls, CallRecord{
					Name:      tc.Name,
					Arguments: tc.Arguments,
					Output:    results[i].Result.Content,
					IsError:   results[i].Result.IsError,
					Turn:      turn,
					Duration:  results[i].Duration,
				})
			}

			// Append tool result message
			toolResults := make([]provider.ToolResult, len(results))
			for i, r := range results {
				toolResults[i] = r.Result
			}
			req.Messages = append(req.Messages, provider.Message{
				Role:        "tool",
				ToolResults: toolResults,
			})
		}

		// Check if we exhausted turns
		if !budgetExceeded && resp != nil && len(resp.ToolCalls) > 0 {
			return failed(&Failure{Cause: CauseRuntime, Msg: fmt.Sprintf("agent exceeded maximum conversation turns (%d)", p.maxTurns)})
		}

		if tracker.Exceeded() {
			_, _ = fmt.Fprintf(stderr, "budget exceeded: used %d of %d tokens\n", tracker.Used(), tracker.Max())
		}

		if spec.Verbose {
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

	// A ceiling Outcome carries every output field; memory is not saved.
	cause := CauseOK
	if tracker.Exceeded() {
		cause = CauseCeiling
	}
	var artifacts []artifact.Entry
	if p.artifactTracker != nil {
		artifacts = append([]artifact.Entry{}, p.artifactTracker.Entries()...)
	}

	// Append memory entry after a successful response
	if cause == CauseOK && cfg.Memory.Enabled {
		saveMemory(spec, cfg.Memory.Path, p.userMessage, resp.Content, stderr)
	}

	return Outcome{
		Text:             resp.Content,
		Cause:            cause,
		Model:            resp.Model,
		StopReason:       resp.StopReason,
		CacheStatus:      resp.CacheStatus,
		InputTokens:      totalInputTokens,
		OutputTokens:     totalOutputTokens,
		CacheReadTokens:  totalCacheReadTokens,
		CacheWriteTokens: totalCacheWriteTokens,
		Cost:             resp.Cost,
		ToolCalls:        totalToolCalls,
		Calls:            calls,
		Messages:         req.Messages,
		RetryAttempts:    retryProv.Attempts(),
		Budget: BudgetState{
			Max:      tracker.Max(),
			Used:     tracker.Used(),
			Exceeded: tracker.Exceeded(),
		},
		Artifacts: artifacts,
		Streamed:  streamed,
	}
}

// openProvider opens the retry-wrapped provider for one run. Each caller maps
// its own Open errors.
//
// @anchor:provider:configuration Open the provider of a Main or Nested Run from its model, [retry] and the constructor seam; Main Runs also pass overrides, and Nested setup text stays path-free.
func openProvider(s provider.Setup) (provider.Provider, string, error) {
	return provider.Open(s)
}

// newRequest builds the first request of a run from the agent's params.
func newRequest(cfg *agent.AgentConfig, model, system string, messages []provider.Message) *provider.Request {
	// cacheEnabled defaults to true; agent TOML can opt out via params.cache_enabled.
	// @anchor:provider:policy Resolve each run's own cache choice, defaulting to enabled, at every depth.
	cacheEnabled := true
	if cfg.Params.CacheEnabled != nil {
		cacheEnabled = *cfg.Params.CacheEnabled
	}

	req := &provider.Request{
		Model:           model,
		System:          system,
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
	return req
}

// saveMemory appends the run's task and result to the agent's memory file.
func saveMemory(spec Spec, path, userMessage, result string, stderr io.Writer) {
	appendPath, appendErr := memory.FilePath(spec.AgentName, path)
	if appendErr != nil {
		_, _ = fmt.Fprintf(stderr, "Warning: failed to save memory for %q: %v\n", spec.AgentName, appendErr)
		return
	}
	taskText := userMessage
	if len(spec.Messages) > 0 {
		taskText = firstUserMessageContent(spec.Messages)
		if taskText == "" {
			taskText = "(pre-built message history with no user message)"
		}
	}
	if appendErr = memory.AppendEntry(appendPath, taskText, result); appendErr != nil {
		_, _ = fmt.Fprintf(stderr, "Warning: failed to save memory for %q: %v\n", spec.AgentName, appendErr)
	}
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
