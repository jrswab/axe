package provider

import (
	"context"
	"fmt"
)

// ErrorCategory classifies provider errors for exit code mapping.
type ErrorCategory string

const (
	// ErrCategoryAuth indicates authentication failure (missing/invalid API key).
	ErrCategoryAuth ErrorCategory = "auth"
	// ErrCategoryRateLimit indicates the provider rate limited the request.
	ErrCategoryRateLimit ErrorCategory = "rate_limit"
	// ErrCategoryTimeout indicates the request timed out.
	ErrCategoryTimeout ErrorCategory = "timeout"
	// ErrCategoryOverloaded indicates the provider is overloaded (529).
	ErrCategoryOverloaded ErrorCategory = "overloaded"
	// ErrCategoryBadRequest indicates a malformed request (invalid model, etc.).
	ErrCategoryBadRequest ErrorCategory = "bad_request"
	// ErrCategoryServer indicates a provider server error (5xx).
	ErrCategoryServer ErrorCategory = "server"
)

// ToolParameter describes a single parameter of a tool definition.
type ToolParameter struct {
	Type        string
	Description string
	Required    bool
}

// Tool represents a tool definition sent to the LLM.
type Tool struct {
	Name        string
	Description string
	Parameters  map[string]ToolParameter
}

// ToolCall represents a tool invocation requested by the LLM.
type ToolCall struct {
	ID        string
	Name      string
	Arguments map[string]string
}

// ToolResult represents the result of a tool execution.
type ToolResult struct {
	CallID  string
	Content string
	IsError bool
}

// Message represents a single message in the conversation.
type Message struct {
	Role        string       `json:"role"`
	Content     string       `json:"content"`
	ToolCalls   []ToolCall   // Tool calls in an assistant message (non-nil when LLM called tools)
	ToolResults []ToolResult // Tool results in a tool-result message (non-nil when role is "tool")
}

// ResponseFormat specifies the desired output format for the LLM response.
// When Type is empty, no constraint is applied (default text behavior).
type ResponseFormat struct {
	// Type is one of "text", "json_object", or "json_schema".
	Type string
	// Schema is the JSON Schema definition, required when Type is "json_schema".
	Schema map[string]interface{}
}

// IsSet returns true if a response format has been configured.
func (r ResponseFormat) IsSet() bool {
	return r.Type != "" && r.Type != "text"
}

// Request represents an LLM completion request.
type Request struct {
	Model       string
	System      string
	Messages    []Message
	Temperature float64
	// TemperatureSet is true when the caller explicitly configured temperature, so providers that honor it can send an explicit 0.
	// Currently only OpenAI, Atlas Cloud, Cheaper Inference, Eden AI, LiteLLM, LLMTR, Morse, Runcrate, Standard Compute, and TrustedRouter honor it.
	TemperatureSet bool
	MaxTokens      int
	// ReasoningEffort is passed through unchanged; only OpenAI, Atlas Cloud, Cheaper Inference, Eden AI, LiteLLM, LLMTR, Morse, Runcrate, Standard Compute, and TrustedRouter send it. Empty means omit.
	ReasoningEffort string
	CacheConfig     bool
	Tools           []Tool         // Tool definitions to send to the LLM. If nil or empty, no tools are sent.
	ResponseFormat  ResponseFormat // Optional structured output constraint.
}

// Response represents an LLM completion response.
type Response struct {
	Content          string
	Model            string
	InputTokens      int
	OutputTokens     int
	CacheReadTokens  int
	CacheWriteTokens int
	Cost             float64
	StopReason       string
	CacheStatus      string
	ToolCalls        []ToolCall // Tool calls requested by the LLM. Empty if no tools called.
}

// Provider defines the interface for LLM providers.
type Provider interface {
	Send(ctx context.Context, req *Request) (*Response, error)
}

// ProviderError wraps provider-specific errors with categorization.
type ProviderError struct {
	Category ErrorCategory
	Status   int
	Message  string
	Err      error
}

// Error returns a formatted error message: "<category>: <message>".
func (e *ProviderError) Error() string {
	return fmt.Sprintf("%s: %s", e.Category, e.Message)
}

// Unwrap returns the wrapped error, supporting errors.Is and errors.As.
func (e *ProviderError) Unwrap() error {
	return e.Err
}
