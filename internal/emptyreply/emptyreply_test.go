package emptyreply

import (
	"testing"

	"github.com/jrswab/axe/internal/provider"
)

func TestClassify(t *testing.T) {
	tests := []struct {
		name string
		resp *provider.Response
		want Kind
	}{
		{"nil", nil, NotEmpty},
		{"content", &provider.Response{Content: "hi", StopReason: "length"}, NotEmpty},
		{"tool calls", &provider.Response{ToolCalls: []provider.ToolCall{{Name: "x"}}, StopReason: "length"}, NotEmpty},
		{"openai length", &provider.Response{StopReason: "length"}, Truncated},
		{"anthropic max_tokens", &provider.Response{StopReason: "max_tokens"}, Truncated},
		{"gemini MAX_TOKENS", &provider.Response{StopReason: "MAX_TOKENS"}, Truncated},
		{"whitespace only", &provider.Response{Content: " \n\t", StopReason: "length"}, Truncated},
		{"stop", &provider.Response{StopReason: "stop"}, Silent},
		{"end_turn", &provider.Response{StopReason: "end_turn"}, Silent},
		{"no reason", &provider.Response{}, Silent},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := Classify(tt.resp); got != tt.want {
				t.Fatalf("Classify() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestRetryMaxTokens(t *testing.T) {
	tests := []struct {
		name                string
		current, configured int
		want                int
	}{
		{"configured wins", 8192, 14000, 14000},
		{"double the request", 8192, 0, 16384},
		{"default when unset", 0, 0, DefaultMaxTokens},
		{"never lowers", 20000, 14000, 20000},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := RetryMaxTokens(tt.current, tt.configured); got != tt.want {
				t.Fatalf("RetryMaxTokens(%d, %d) = %d, want %d", tt.current, tt.configured, got, tt.want)
			}
		})
	}
}

func TestPrepare(t *testing.T) {
	t.Run("truncated drops the empty reply, nudges and raises the cap", func(t *testing.T) {
		req := &provider.Request{MaxTokens: 0, Messages: []provider.Message{
			{Role: "user", Content: "task"},
			{Role: "assistant", Content: ""},
		}}
		Prepare(req, Truncated, 0)
		if len(req.Messages) != 2 || req.Messages[1].Role != "user" || req.Messages[1].Content != Nudge {
			t.Fatalf("messages = %+v", req.Messages)
		}
		if req.MaxTokens != DefaultMaxTokens {
			t.Fatalf("MaxTokens = %d, want %d", req.MaxTokens, DefaultMaxTokens)
		}
	})
	t.Run("silent nudges and keeps the cap", func(t *testing.T) {
		req := &provider.Request{MaxTokens: 4096, Messages: []provider.Message{{Role: "user", Content: "task"}}}
		Prepare(req, Silent, 0)
		if len(req.Messages) != 2 || req.Messages[1].Content != Nudge {
			t.Fatalf("messages = %+v", req.Messages)
		}
		if req.MaxTokens != 4096 {
			t.Fatalf("MaxTokens = %d, want 4096", req.MaxTokens)
		}
	})
	t.Run("keeps an assistant message that called tools", func(t *testing.T) {
		req := &provider.Request{Messages: []provider.Message{
			{Role: "assistant", ToolCalls: []provider.ToolCall{{Name: "x"}}},
		}}
		Prepare(req, Silent, 0)
		if len(req.Messages) != 2 || len(req.Messages[0].ToolCalls) != 1 {
			t.Fatalf("messages = %+v", req.Messages)
		}
	})
}
