package agentrun

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"time"

	"github.com/jrswab/axe/internal/budget"
	"github.com/jrswab/axe/internal/provider"
	"github.com/jrswab/axe/internal/tool"
)

// failed is the Outcome of a run that ended with f.
func failed(f *Failure) Outcome {
	return Outcome{Cause: f.Cause, Err: f}
}

// Run executes one top-level Agent Run and reports its Outcome.
func Run(ctx context.Context, spec Spec) Outcome {
	p, f := prepare(spec)
	if f != nil {
		return failed(f)
	}
	cfg := p.cfg
	stderr := spec.Stderr
	if stderr == nil {
		stderr = os.Stderr
	}

	ctx, cancel := context.WithTimeout(ctx, time.Duration(p.timeout)*time.Second)
	defer cancel()

	// Resolve credentials and create the retry-wrapped provider.
	prov, _, err := provider.Open(provider.Setup{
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

	// cacheEnabled defaults to true; agent TOML can opt out via params.cache_enabled.
	cacheEnabled := true
	if cfg.Params.CacheEnabled != nil {
		cacheEnabled = *cfg.Params.CacheEnabled
	}

	req := &provider.Request{
		Model:           p.modelName,
		System:          p.systemPrompt,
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

	// Resolve whether streaming is actually usable.
	streamEnabled := spec.Stream || cfg.Stream
	if streamEnabled && !retryProv.SupportsStream() {
		streamEnabled = false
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

	// Single-shot: no tools, no conversation loop
	if err := sendRequest(); err != nil {
		return failed(&Failure{Cause: CauseRuntime, Err: err, ProviderCall: true})
	}
	req.Messages = append(req.Messages, provider.Message{
		Role:    "assistant",
		Content: resp.Content,
	})
	tracker.Add(resp.InputTokens, resp.OutputTokens)

	cause := CauseOK
	if tracker.Exceeded() {
		cause = CauseCeiling
	}
	return Outcome{
		Text:             resp.Content,
		Cause:            cause,
		Model:            resp.Model,
		StopReason:       resp.StopReason,
		CacheStatus:      resp.CacheStatus,
		InputTokens:      resp.InputTokens,
		OutputTokens:     resp.OutputTokens,
		CacheReadTokens:  resp.CacheReadTokens,
		CacheWriteTokens: resp.CacheWriteTokens,
		Cost:             resp.Cost,
		Messages:         req.Messages,
		RetryAttempts:    retryProv.Attempts(),
		Budget: BudgetState{
			Max:      tracker.Max(),
			Used:     tracker.Used(),
			Exceeded: tracker.Exceeded(),
		},
		Streamed: streamed,
	}
}
