// Package agentrun is the Agent Run engine behind runner.Run.
package agentrun

import (
	"fmt"
	"strings"

	"github.com/jrswab/axe/internal/provider"
)

// validRole reports whether role is an allowed message role.
func validRole(role string) bool {
	switch role {
	case "user", "assistant", "tool":
		return true
	default:
		return false
	}
}

// ValidateMessages checks a pre-built message history against the seed
// message rules. A failure's Error() text is the message the runner reports
// as a ConfigError.
func ValidateMessages(msgs []provider.Message) error {
	var activeCallIDs map[string]bool

	for i, m := range msgs {
		if !validRole(m.Role) {
			return fmt.Errorf("invalid message role %q at index %d", m.Role, i)
		}

		switch m.Role {
		case "user":
			if len(m.ToolCalls) > 0 {
				return fmt.Errorf("user message at index %d must not have tool_calls", i)
			}
			if len(m.ToolResults) > 0 {
				return fmt.Errorf("user message at index %d must not have tool_results", i)
			}

		case "assistant":
			if len(m.ToolResults) > 0 {
				return fmt.Errorf("assistant message at index %d must not have tool_results", i)
			}
			// Collect CallIDs from this assistant message for subsequent tool messages
			activeCallIDs = make(map[string]bool, len(m.ToolCalls))
			for _, tc := range m.ToolCalls {
				activeCallIDs[tc.ID] = true
			}

		case "tool":
			if strings.TrimSpace(m.Content) != "" {
				return fmt.Errorf("tool message at index %d must have empty content", i)
			}
			if len(m.ToolCalls) > 0 {
				return fmt.Errorf("tool message at index %d must not have tool_calls", i)
			}
			if activeCallIDs == nil {
				return fmt.Errorf("tool message at index %d has no preceding assistant message with tool calls", i)
			}
			for _, tr := range m.ToolResults {
				if !activeCallIDs[tr.CallID] {
					return fmt.Errorf("tool result at index %d has unmatched call_id %q", i, tr.CallID)
				}
			}
		}
	}

	return nil
}

// firstUserMessageContent returns the Content of the first user message
// in the slice, or empty string if none exists.
func firstUserMessageContent(msgs []provider.Message) string {
	for _, m := range msgs {
		if m.Role == "user" {
			return m.Content
		}
	}
	return ""
}
