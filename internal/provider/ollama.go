package provider

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
)

const (
	// defaultOllamaBaseURL is the default Ollama API base URL.
	defaultOllamaBaseURL = "http://localhost:11434"
)

// OllamaOption is a functional option for configuring the Ollama provider.
type OllamaOption func(*Ollama)

// WithOllamaBaseURL sets a custom base URL for the Ollama provider.
func WithOllamaBaseURL(url string) OllamaOption {
	return func(o *Ollama) {
		o.baseURL = url
	}
}

// Ollama implements the Provider interface for the Ollama Chat API.
type Ollama struct {
	baseURL string
	client  *http.Client
}

// NewOllama creates a new Ollama provider. Ollama does not require authentication.
func NewOllama(opts ...OllamaOption) (*Ollama, error) {
	o := &Ollama{
		baseURL: defaultOllamaBaseURL,
		client: &http.Client{
			CheckRedirect: func(req *http.Request, via []*http.Request) error {
				return http.ErrUseLastResponse
			},
		},
	}

	for _, opt := range opts {
		opt(o)
	}

	return o, nil
}

// ollamaOptions holds the optional parameters for the Ollama request.
type ollamaOptions struct {
	Temperature *float64 `json:"temperature,omitempty"`
	NumPredict  *int     `json:"num_predict,omitempty"`
}

// ollamaRequest is the JSON body sent to the Ollama Chat API.
type ollamaRequest struct {
	Model    string          `json:"model"`
	Messages []ollamaMessage `json:"messages"`
	Stream   bool            `json:"stream"`
	Options  *ollamaOptions  `json:"options,omitempty"`
	Tools    []ollamaToolDef `json:"tools,omitempty"`
	Format   interface{}     `json:"format,omitempty"`
}

// ollamaMessage is the wire format for a message in the Ollama API.
type ollamaMessage struct {
	Role      string               `json:"role"`
	Content   string               `json:"content"`
	ToolCalls []ollamaToolCallWire `json:"tool_calls,omitempty"`
}

// ollamaToolDef is the wire format for a tool definition in the Ollama API.
type ollamaToolDef struct {
	Type     string             `json:"type"`
	Function ollamaToolFunction `json:"function"`
}

// ollamaToolFunction is the function definition inside an Ollama tool.
type ollamaToolFunction struct {
	Name        string                 `json:"name"`
	Description string                 `json:"description"`
	Parameters  map[string]interface{} `json:"parameters"`
}

// ollamaToolCallWire is the wire format for a tool call in Ollama responses.
type ollamaToolCallWire struct {
	Function ollamaToolCallFunctionWire `json:"function"`
}

// ollamaToolCallFunctionWire is the function info inside an Ollama tool call.
type ollamaToolCallFunctionWire struct {
	Name      string                 `json:"name"`
	Arguments map[string]interface{} `json:"arguments"`
}

// ollamaResponse represents the JSON response from the Ollama Chat API.
type ollamaResponse struct {
	Model   string `json:"model"`
	Message struct {
		Content   string               `json:"content"`
		ToolCalls []ollamaToolCallWire `json:"tool_calls"`
	} `json:"message"`
	Done            bool   `json:"done"`
	DoneReason      string `json:"done_reason"`
	PromptEvalCount int    `json:"prompt_eval_count"`
	EvalCount       int    `json:"eval_count"`
	Error           string `json:"error"`
}

// ollamaErrorResponse represents an Ollama API error response.
type ollamaErrorResponse struct {
	Error string `json:"error"`
}

// convertToOllamaMessages converts provider Messages to the Ollama wire format.
func convertToOllamaMessages(msgs []Message) []ollamaMessage {
	var result []ollamaMessage
	for _, msg := range msgs {
		if msg.Role == "tool" && len(msg.ToolResults) > 0 {
			// Each ToolResult becomes a separate "tool" message.
			// Ollama does not support tool_call_id in tool messages.
			for _, tr := range msg.ToolResults {
				result = append(result, ollamaMessage{
					Role:    "tool",
					Content: tr.Content,
				})
			}
		} else if msg.Role == "assistant" && len(msg.ToolCalls) > 0 {
			// Assistant message with tool calls
			var toolCalls []ollamaToolCallWire
			for _, tc := range msg.ToolCalls {
				args := make(map[string]interface{})
				for k, v := range tc.Arguments {
					args[k] = v
				}
				toolCalls = append(toolCalls, ollamaToolCallWire{
					Function: ollamaToolCallFunctionWire{
						Name:      tc.Name,
						Arguments: args,
					},
				})
			}
			result = append(result, ollamaMessage{
				Role:      "assistant",
				Content:   msg.Content,
				ToolCalls: toolCalls,
			})
		} else {
			// Standard text message
			result = append(result, ollamaMessage{
				Role:    msg.Role,
				Content: msg.Content,
			})
		}
	}
	return result
}

// convertToOllamaTools converts provider Tools to the Ollama wire format.
func convertToOllamaTools(tools []Tool) []ollamaToolDef {
	var result []ollamaToolDef
	for _, tool := range tools {
		properties := make(map[string]interface{})
		var required []string
		for name, param := range tool.Parameters {
			properties[name] = map[string]interface{}{
				"type":        param.Type,
				"description": param.Description,
			}
			if param.Required {
				required = append(required, name)
			}
		}

		params := map[string]interface{}{
			"type":       "object",
			"properties": properties,
		}
		if len(required) > 0 {
			params["required"] = required
		}

		result = append(result, ollamaToolDef{
			Type: "function",
			Function: ollamaToolFunction{
				Name:        tool.Name,
				Description: tool.Description,
				Parameters:  params,
			},
		})
	}
	return result
}

// Send makes a completion request to the Ollama Chat API.
func (o *Ollama) Send(ctx context.Context, req *Request) (*Response, error) {
	var messages []Message
	if req.System != "" {
		messages = append(messages, Message{Role: "system", Content: req.System})
	}
	messages = append(messages, req.Messages...)

	body := ollamaRequest{
		Model:    req.Model,
		Messages: convertToOllamaMessages(messages),
		Stream:   false,
	}

	// Build options only if needed
	var opts ollamaOptions
	hasOpts := false
	if req.Temperature != 0 {
		temp := req.Temperature
		opts.Temperature = &temp
		hasOpts = true
	}
	if req.MaxTokens != 0 {
		mt := req.MaxTokens
		opts.NumPredict = &mt
		hasOpts = true
	}
	if hasOpts {
		body.Options = &opts
	}

	if len(req.Tools) > 0 {
		body.Tools = convertToOllamaTools(req.Tools)
	}

	if req.ResponseFormat.IsSet() {
		f, fmtErr := buildOllamaFormat(req.ResponseFormat)
		if fmtErr != nil {
			return nil, fmtErr
		}
		body.Format = f
	}

	jsonBody, err := json.Marshal(body)
	if err != nil {
		return nil, fmt.Errorf("failed to marshal request: %w", err)
	}

	httpReq, err := http.NewRequestWithContext(ctx, "POST", o.baseURL+"/api/chat", bytes.NewReader(jsonBody))
	if err != nil {
		return nil, fmt.Errorf("failed to create request: %w", err)
	}

	httpReq.Header.Set("Content-Type", "application/json")

	httpResp, err := o.client.Do(httpReq)
	if err != nil {
		if ctx.Err() != nil {
			return nil, &ProviderError{
				Category: ErrCategoryTimeout,
				Message:  ctx.Err().Error(),
				Err:      ctx.Err(),
			}
		}
		// Check for connection refused
		if isConnectionRefused(err) {
			return nil, &ProviderError{
				Category: ErrCategoryServer,
				Message:  fmt.Sprintf("connection refused: is Ollama running? (expected at %s)", o.baseURL),
				Err:      err,
			}
		}
		return nil, &ProviderError{
			Category: ErrCategoryServer,
			Message:  err.Error(),
			Err:      err,
		}
	}
	defer func() { _ = httpResp.Body.Close() }()

	respBody, err := io.ReadAll(httpResp.Body)
	if err != nil {
		return nil, fmt.Errorf("failed to read response body: %w", err)
	}

	if httpResp.StatusCode < 200 || httpResp.StatusCode >= 300 {
		return nil, o.handleErrorResponse(httpResp.StatusCode, respBody)
	}

	var apiResp ollamaResponse
	if err := DecodeJSON(respBody, &apiResp); err != nil {
		return nil, &ProviderError{
			Category: ErrCategoryServer,
			Message:  fmt.Sprintf("failed to parse response: %s", err),
			Err:      err,
		}
	}

	// Parse tool calls from response
	var toolCalls []ToolCall
	for i, tc := range apiResp.Message.ToolCalls {
		args := make(map[string]string)
		for k, v := range tc.Function.Arguments {
			args[k] = FormatToolArgument(v)
		}
		toolCalls = append(toolCalls, ToolCall{
			ID:        fmt.Sprintf("ollama_%d", i),
			Name:      tc.Function.Name,
			Arguments: args,
		})
	}

	// If there are tool calls, return them (content may be empty)
	if len(toolCalls) > 0 {
		return &Response{
			Content:      apiResp.Message.Content,
			Model:        apiResp.Model,
			InputTokens:  apiResp.PromptEvalCount,
			OutputTokens: apiResp.EvalCount,
			StopReason:   apiResp.DoneReason,
			ToolCalls:    toolCalls,
		}, nil
	}

	// No tool calls: standard text response
	if apiResp.Message.Content == "" {
		return nil, &ProviderError{
			Category: ErrCategoryServer,
			Message:  "response contains no content",
		}
	}

	return &Response{
		Content:      apiResp.Message.Content,
		Model:        apiResp.Model,
		InputTokens:  apiResp.PromptEvalCount,
		OutputTokens: apiResp.EvalCount,
		StopReason:   apiResp.DoneReason,
	}, nil
}

// SendStream makes a streaming completion request to the Ollama Chat API.
func (o *Ollama) SendStream(ctx context.Context, req *Request) (*EventStream, error) {
	var messages []Message
	if req.System != "" {
		messages = append(messages, Message{Role: "system", Content: req.System})
	}
	messages = append(messages, req.Messages...)

	body := ollamaRequest{
		Model:    req.Model,
		Messages: convertToOllamaMessages(messages),
		Stream:   true,
	}

	var opts ollamaOptions
	hasOpts := false
	if req.Temperature != 0 {
		temp := req.Temperature
		opts.Temperature = &temp
		hasOpts = true
	}
	if req.MaxTokens != 0 {
		mt := req.MaxTokens
		opts.NumPredict = &mt
		hasOpts = true
	}
	if hasOpts {
		body.Options = &opts
	}

	if len(req.Tools) > 0 {
		body.Tools = convertToOllamaTools(req.Tools)
	}

	if req.ResponseFormat.IsSet() {
		f, fmtErr := buildOllamaFormat(req.ResponseFormat)
		if fmtErr != nil {
			return nil, fmtErr
		}
		body.Format = f
	}

	jsonBody, err := json.Marshal(body)
	if err != nil {
		return nil, fmt.Errorf("failed to marshal request: %w", err)
	}

	httpReq, err := http.NewRequestWithContext(ctx, "POST", o.baseURL+"/api/chat", bytes.NewReader(jsonBody))
	if err != nil {
		return nil, fmt.Errorf("failed to create request: %w", err)
	}

	httpReq.Header.Set("Content-Type", "application/json")

	httpResp, err := o.client.Do(httpReq)
	if err != nil {
		if ctx.Err() != nil {
			return nil, &ProviderError{
				Category: ErrCategoryTimeout,
				Message:  ctx.Err().Error(),
				Err:      ctx.Err(),
			}
		}
		if isConnectionRefused(err) {
			return nil, &ProviderError{
				Category: ErrCategoryServer,
				Message:  fmt.Sprintf("connection refused: is Ollama running? (expected at %s)", o.baseURL),
				Err:      err,
			}
		}
		return nil, &ProviderError{
			Category: ErrCategoryServer,
			Message:  err.Error(),
			Err:      err,
		}
	}

	if httpResp.StatusCode < 200 || httpResp.StatusCode >= 300 {
		respBody, err := io.ReadAll(httpResp.Body)
		_ = httpResp.Body.Close()
		if err != nil {
			return nil, &ProviderError{
				Category: ErrCategoryServer,
				Message:  fmt.Sprintf("failed to read error response: %s", err),
				Err:      err,
			}
		}
		return nil, o.handleErrorResponse(httpResp.StatusCode, respBody)
	}

	scanner := bufio.NewScanner(httpResp.Body)
	toolCallIdx := 0
	var pending []StreamEvent

	nextFunc := func() (StreamEvent, error) {
		for {
			if len(pending) > 0 {
				ev := pending[0]
				pending = pending[1:]
				return ev, nil
			}

			if !scanner.Scan() {
				if ctx.Err() != nil {
					return StreamEvent{}, &ProviderError{
						Category: ErrCategoryTimeout,
						Message:  ctx.Err().Error(),
						Err:      ctx.Err(),
					}
				}
				if err := scanner.Err(); err != nil {
					return StreamEvent{}, &ProviderError{
						Category: ErrCategoryServer,
						Message:  fmt.Sprintf("stream read error: %s", err),
						Err:      err,
					}
				}
				return StreamEvent{}, io.EOF
			}

			line := scanner.Text()
			if line == "" {
				continue
			}

			var chunk ollamaResponse
			if err := DecodeJSON([]byte(line), &chunk); err != nil {
				return StreamEvent{}, &ProviderError{
					Category: ErrCategoryServer,
					Message:  fmt.Sprintf("failed to parse streaming chunk: %s", err),
					Err:      err,
				}
			}
			if chunk.Error != "" {
				return StreamEvent{}, &ProviderError{
					Category: ErrCategoryServer,
					Message:  chunk.Error,
				}
			}

			if len(chunk.Message.ToolCalls) > 0 {
				for _, tc := range chunk.Message.ToolCalls {
					id := fmt.Sprintf("ollama_%d", toolCallIdx)
					toolCallIdx++
					pending = append(pending, StreamEvent{
						Type:       StreamEventToolStart,
						ToolCallID: id,
						ToolName:   tc.Function.Name,
						ToolInput:  mustMarshal(tc.Function.Arguments),
					})
					pending = append(pending, StreamEvent{
						Type:       StreamEventToolEnd,
						ToolCallID: id,
					})
				}
				continue
			}

			if chunk.Done {
				return StreamEvent{
					Type:         StreamEventDone,
					StopReason:   chunk.DoneReason,
					InputTokens:  chunk.PromptEvalCount,
					OutputTokens: chunk.EvalCount,
				}, nil
			}

			if chunk.Message.Content != "" {
				return StreamEvent{
					Type: StreamEventText,
					Text: chunk.Message.Content,
				}, nil
			}

			continue
		}
	}

	return NewEventStream(httpResp.Body, nextFunc), nil
}

func mustMarshal(v interface{}) string {
	b, _ := json.Marshal(v)
	return string(b)
}

// handleErrorResponse maps HTTP error responses to ProviderError.
func (o *Ollama) handleErrorResponse(status int, body []byte) *ProviderError {
	message := http.StatusText(status)
	var errResp ollamaErrorResponse
	if err := json.Unmarshal(body, &errResp); err == nil && errResp.Error != "" {
		message = errResp.Error
	}

	return &ProviderError{
		Category: o.mapStatusToCategory(status),
		Status:   status,
		Message:  message,
	}
}

// mapStatusToCategory maps HTTP status codes to error categories.
func (o *Ollama) mapStatusToCategory(status int) ErrorCategory {
	switch status {
	case 400, 404:
		return ErrCategoryBadRequest
	case 500:
		return ErrCategoryServer
	default:
		return ErrCategoryServer
	}
}

// buildOllamaFormat converts a provider ResponseFormat to the Ollama format field.
// Ollama accepts "json" for unstructured JSON or a JSON Schema object for structured output.
func buildOllamaFormat(rf ResponseFormat) (interface{}, error) {
	switch rf.Type {
	case "json_object":
		return "json", nil
	case "json_schema":
		if len(rf.Schema) == 0 {
			return nil, &ProviderError{
				Category: ErrCategoryBadRequest,
				Message:  "response_format.schema is required when type is json_schema",
			}
		}
		schema := make(map[string]interface{})
		for k, v := range rf.Schema {
			if k != "name" {
				schema[k] = v
			}
		}
		return schema, nil
	default:
		return nil, &ProviderError{
			Category: ErrCategoryBadRequest,
			Message:  fmt.Sprintf("unsupported response_format type %q for Ollama provider", rf.Type),
		}
	}
}

// isConnectionRefused checks if the error is a connection refused error.
func isConnectionRefused(err error) bool {
	if err == nil {
		return false
	}
	var opErr *net.OpError
	if errors.As(err, &opErr) {
		return strings.Contains(opErr.Err.Error(), "connection refused")
	}
	return strings.Contains(err.Error(), "connection refused")
}
