package agentrun

import (
	"context"
	"fmt"

	"github.com/jrswab/axe/internal/provider"
)

// loopResult is what the turn loop reports to its run.
type loopResult struct {
	resp             *provider.Response
	budgetExceeded   bool
	inputTokens      int
	outputTokens     int
	cacheReadTokens  int
	cacheWriteTokens int
	toolCalls        int
	calls            []CallRecord
	failure          *Failure
}

// turnLoop runs the conversation loop of a run with tools: it sends req
// through send, dispatches tool calls through executeToolCalls and stops on a
// final response, the budget or the turn limit. It prints no Duration line;
// the run that owns the start time does.
func (rs *runState) turnLoop(ctx context.Context, req *provider.Request, send func() (*provider.Response, error)) loopResult {
	var lr loopResult
	tracker := rs.budgetTracker

	for turn := 0; turn < rs.maxTurns; turn++ {
		// Check budget before making LLM call
		if tracker.Exceeded() {
			lr.budgetExceeded = true
			break
		}

		if rs.verbose {
			pendingToolCalls := 0
			for _, m := range req.Messages {
				if m.Role == "tool" {
					pendingToolCalls += len(m.ToolResults)
				}
			}
			if rs.streamEnabled {
				_, _ = fmt.Fprintf(rs.stderr, "[turn %d] Streaming request (%d messages)\n", turn+1, len(req.Messages))
			} else {
				_, _ = fmt.Fprintf(rs.stderr, "[turn %d] Sending request (%d messages, %d tool calls pending)\n", turn+1, len(req.Messages), pendingToolCalls)
			}
		}

		resp, err := send()
		if err != nil {
			lr.failure = &Failure{Cause: CauseRuntime, Err: err, ProviderCall: true}
			return lr
		}
		lr.resp = resp

		lr.inputTokens += resp.InputTokens
		lr.outputTokens += resp.OutputTokens
		lr.cacheReadTokens += resp.CacheReadTokens
		lr.cacheWriteTokens += resp.CacheWriteTokens
		tracker.Add(resp.InputTokens, resp.OutputTokens)

		if rs.verbose {
			label := "Received response"
			if rs.streamEnabled {
				label = "Stream complete"
			}
			_, _ = fmt.Fprintf(rs.stderr, "[turn %d] %s: %s (%d tool calls)\n", turn+1, label, resp.StopReason, len(resp.ToolCalls))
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
			lr.budgetExceeded = true
			break
		}

		lr.toolCalls += len(resp.ToolCalls)

		// Execute tool calls
		results, f := rs.executeToolCalls(ctx, resp.ToolCalls)
		if f != nil {
			lr.failure = f
			return lr
		}

		if rs.observer != nil {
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
				callToolObserver(ctx, rs.observer, ev, rs.stderr)
			}
		}

		for i, tc := range resp.ToolCalls {
			lr.calls = append(lr.calls, CallRecord{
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
	if !lr.budgetExceeded && lr.resp != nil && len(lr.resp.ToolCalls) > 0 {
		lr.failure = &Failure{Cause: CauseRuntime, Msg: fmt.Sprintf("agent exceeded maximum conversation turns (%d)", rs.maxTurns)}
	}
	return lr
}
