// Package emptyreply recovers a turn whose reply carries neither content nor
// tool calls: one cut off at its output-token limit, or one that ended
// normally with nothing in it (typically a reasoning model that spent its
// output on reasoning). Recovery is opt-in: a zero retry count keeps the
// pre-1.14 behaviour of ending the run on such a reply.
//
// @anchor:empty-reply:policy [opt-in retry of empty final replies: params.empty_reply_retries and Options.EmptyReplyRetries]
package emptyreply

import (
	"strings"

	"github.com/jrswab/axe/internal/provider"
)

// DefaultMaxTokens is the output cap a truncated retry asks for when the
// request set none and no cap is configured. The server's own default is
// unknown to axe, so it can't double it.
const DefaultMaxTokens = 16384

// Nudge is the user message added before a retry.
const Nudge = "Your last reply was empty: it ended before you answered. Answer now, and keep your reasoning short."

// Kind classifies a reply.
type Kind int

const (
	// NotEmpty is a reply with content or tool calls.
	NotEmpty Kind = iota
	// Truncated is an empty reply that hit its output-token limit.
	Truncated
	// Silent is an empty reply that ended for any other reason.
	Silent
)

// Classify reports whether resp is empty and why. Content that is only
// whitespace counts as empty.
func Classify(resp *provider.Response) Kind {
	if resp == nil || len(resp.ToolCalls) > 0 || strings.TrimSpace(resp.Content) != "" {
		return NotEmpty
	}
	if IsTokenLimit(resp.StopReason) {
		return Truncated
	}
	return Silent
}

// IsTokenLimit reports whether a provider stop reason means the output-token
// limit was reached: OpenAI-compatible and Ollama "length", Anthropic and
// Bedrock "max_tokens", Gemini "MAX_TOKENS". Compared case-insensitively.
func IsTokenLimit(stopReason string) bool {
	switch strings.ToLower(strings.TrimSpace(stopReason)) {
	case "length", "max_tokens":
		return true
	}
	return false
}

// RetryMaxTokens is the output cap for a retry after a truncated reply:
// configured when > 0, else double the request's cap, else DefaultMaxTokens.
// It never lowers the request's cap.
func RetryMaxTokens(current, configured int) int {
	next := configured
	if next <= 0 {
		next = DefaultMaxTokens
		if current > 0 {
			next = current * 2
		}
	}
	if next < current {
		next = current
	}
	return next
}

// Prepare readies req for a retry after an empty reply of kind k. When the
// last message is the empty assistant reply, it is dropped; the nudge is
// appended as a user message; a truncated reply also raises req.MaxTokens.
func Prepare(req *provider.Request, k Kind, configuredMax int) {
	if n := len(req.Messages); n > 0 {
		last := req.Messages[n-1]
		if last.Role == "assistant" && strings.TrimSpace(last.Content) == "" && len(last.ToolCalls) == 0 {
			req.Messages = req.Messages[:n-1]
		}
	}
	req.Messages = append(req.Messages, provider.Message{Role: "user", Content: Nudge})
	if k == Truncated {
		req.MaxTokens = RetryMaxTokens(req.MaxTokens, configuredMax)
	}
}

// Message is the error text when retries are spent and the reply is still empty.
func Message(k Kind) string {
	if k == Truncated {
		return "model gave no answer: its reply was cut off at its token limit"
	}
	return "model gave no answer: its reply was empty"
}
