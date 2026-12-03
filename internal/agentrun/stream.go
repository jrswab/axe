package agentrun

import (
	"io"
	"strings"

	"github.com/jrswab/axe/internal/provider"
)

// DrainEventStream consumes all events from a stream and constructs a Response.
// If w is non-nil, text events are written to it incrementally.
func DrainEventStream(stream *provider.EventStream, w io.Writer) (*provider.Response, error) {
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
