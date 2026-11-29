package agentrun

import (
	"testing"

	"github.com/jrswab/axe/internal/provider"
)

func TestValidateMessages_Texts(t *testing.T) {
	cases := []struct {
		name string
		msgs []provider.Message
		want string
	}{
		{
			name: "valid history",
			msgs: []provider.Message{
				{Role: "user", Content: "list files"},
				{Role: "assistant", ToolCalls: []provider.ToolCall{{ID: "a", Name: "list_directory", Arguments: map[string]string{"path": "."}}}},
				{Role: "tool", ToolResults: []provider.ToolResult{{CallID: "a", Content: "ok"}}},
				{Role: "assistant", Content: "done"},
			},
			want: "",
		},
		{
			name: "invalid role",
			msgs: []provider.Message{
				{Role: "user", Content: "hello"},
				{Role: "system", Content: "bad"},
			},
			want: `invalid message role "system" at index 1`,
		},
		{
			name: "user with tool_calls",
			msgs: []provider.Message{
				{Role: "user", Content: "hello", ToolCalls: []provider.ToolCall{{ID: "a", Name: "n"}}},
			},
			want: "user message at index 0 must not have tool_calls",
		},
		{
			name: "user with tool_results",
			msgs: []provider.Message{
				{Role: "user", Content: "hello", ToolResults: []provider.ToolResult{{CallID: "a", Content: "x"}}},
			},
			want: "user message at index 0 must not have tool_results",
		},
		{
			name: "assistant with tool_results",
			msgs: []provider.Message{
				{Role: "user", Content: "hello"},
				{Role: "assistant", Content: "hi", ToolResults: []provider.ToolResult{{CallID: "a", Content: "x"}}},
			},
			want: "assistant message at index 1 must not have tool_results",
		},
		{
			name: "tool with content",
			msgs: []provider.Message{
				{Role: "assistant", ToolCalls: []provider.ToolCall{{ID: "a", Name: "n"}}},
				{Role: "tool", Content: "bad", ToolResults: []provider.ToolResult{{CallID: "a", Content: "x"}}},
			},
			want: "tool message at index 1 must have empty content",
		},
		{
			name: "tool with tool_calls",
			msgs: []provider.Message{
				{Role: "assistant", ToolCalls: []provider.ToolCall{{ID: "a", Name: "n"}}},
				{Role: "tool", ToolCalls: []provider.ToolCall{{ID: "a", Name: "n"}}, ToolResults: []provider.ToolResult{{CallID: "a", Content: "x"}}},
			},
			want: "tool message at index 1 must not have tool_calls",
		},
		{
			name: "tool with no preceding assistant",
			msgs: []provider.Message{
				{Role: "tool", ToolResults: []provider.ToolResult{{CallID: "a", Content: "x"}}},
			},
			want: "tool message at index 0 has no preceding assistant message with tool calls",
		},
		{
			name: "unmatched call_id",
			msgs: []provider.Message{
				{Role: "user", Content: "list"},
				{Role: "assistant", ToolCalls: []provider.ToolCall{{ID: "a", Name: "n"}}},
				{Role: "tool", ToolResults: []provider.ToolResult{{CallID: "b", Content: "x"}}},
			},
			want: `tool result at index 2 has unmatched call_id "b"`,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := ValidateMessages(tc.msgs)
			if tc.want == "" {
				if err != nil {
					t.Fatalf("ValidateMessages() = %v, want nil", err)
				}
				return
			}
			if err == nil {
				t.Fatalf("ValidateMessages() = nil, want %q", tc.want)
			}
			if got := err.Error(); got != tc.want {
				t.Errorf("ValidateMessages() error = %q, want %q", got, tc.want)
			}
		})
	}
}
