package provider

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"sort"
	"strconv"
	"strings"
)

const (
	// defaultOpenAIBaseURL is the default OpenAI API base URL.
	// Includes /v1 so custom base URLs (e.g. Gloo, Azure) can set their
	// own version prefix without the provider injecting /v1.
	defaultOpenAIBaseURL = "https://api.openai.com/v1"
)

// OpenAIOption is a functional option for configuring the OpenAI provider.
type OpenAIOption func(*OpenAI)

// WithOpenAIBaseURL sets a custom base URL for the OpenAI provider.
func WithOpenAIBaseURL(url string) OpenAIOption {
	return func(o *OpenAI) {
		o.baseURL = url
	}
}

// withOpenAICostHeader makes the provider read the request cost (USD) from a
// response header, for OpenAI-compatible gateways that report it.
func withOpenAICostHeader(header string) OpenAIOption {
	return func(o *OpenAI) {
		o.costHeader = header
	}
}

// OpenAI implements the Provider interface for the OpenAI Chat Completions API.
type OpenAI struct {
	apiKey     string
	baseURL    string
	costHeader string
	client     *http.Client
}

// responseCost parses the configured cost header; invalid costs are unavailable.
// @anchor:provider:policy Reject invalid optional cost metadata before it reaches run results.
func (o *OpenAI) responseCost(header http.Header) float64 {
	if o.costHeader == "" {
		return 0
	}
	cost, err := strconv.ParseFloat(strings.TrimSpace(header.Get(o.costHeader)), 64)
	if err != nil || cost < 0 || math.IsNaN(cost) || math.IsInf(cost, 0) {
		return 0
	}
	return cost
}

// NewOpenAI creates a new OpenAI provider. Returns an error if apiKey is empty.
func NewOpenAI(apiKey string, opts ...OpenAIOption) (*OpenAI, error) {
	if apiKey == "" {
		return nil, fmt.Errorf("API key is required")
	}

	o := &OpenAI{
		apiKey:  apiKey,
		baseURL: defaultOpenAIBaseURL,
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

// openaiResponseFormat is the wire format for the response_format parameter.
type openaiResponseFormat struct {
	Type       string                  `json:"type"`
	JSONSchema *openaiJSONSchemaConfig `json:"json_schema,omitempty"`
}

// openaiJSONSchemaConfig holds the schema definition for json_schema response format.
type openaiJSONSchemaConfig struct {
	Name   string                 `json:"name"`
	Strict bool                   `json:"strict"`
	Schema map[string]interface{} `json:"schema"`
}

// openaiRequest is the JSON body sent to the OpenAI Chat Completions API.
type openaiRequest struct {
	Model           string                `json:"model"`
	Messages        []openaiMessage       `json:"messages"`
	Temperature     *float64              `json:"temperature,omitempty"`
	MaxTokens       *int                  `json:"max_completion_tokens,omitempty"`
	ReasoningEffort string                `json:"reasoning_effort,omitempty"`
	Tools           []openaiToolDef       `json:"tools,omitempty"`
	Stream          bool                  `json:"stream,omitempty"`
	StreamOptions   *openaiStreamOptions  `json:"stream_options,omitempty"`
	ResponseFormat  *openaiResponseFormat `json:"response_format,omitempty"`
}

// openaiMessage is the wire format for a message in the OpenAI API.
type openaiMessage struct {
	Role       string               `json:"role"`
	Content    *string              `json:"content"`                // nullable for assistant tool-call messages
	ToolCallID string               `json:"tool_call_id,omitempty"` // for role "tool" messages
	ToolCalls  []openaiToolCallWire `json:"tool_calls,omitempty"`   // for assistant messages with tool calls
}

// openaiToolDef is the wire format for a tool definition in the OpenAI API.
type openaiToolDef struct {
	Type     string             `json:"type"`
	Function openaiToolFunction `json:"function"`
}

// openaiToolFunction is the function definition inside an OpenAI tool.
type openaiToolFunction struct {
	Name        string                 `json:"name"`
	Description string                 `json:"description"`
	Parameters  map[string]interface{} `json:"parameters"`
}

// openaiToolCallWire is the wire format for a tool call in OpenAI request/response.
type openaiToolCallWire struct {
	ID       string                     `json:"id"`
	Type     string                     `json:"type"`
	Function openaiToolCallFunctionWire `json:"function"`
}

// openaiToolCallFunctionWire is the function info inside a tool call.
type openaiToolCallFunctionWire struct {
	Name      string `json:"name"`
	Arguments string `json:"arguments"`
}

// openaiResponse represents the JSON response from the OpenAI Chat Completions API.
type openaiResponse struct {
	Model   string `json:"model"`
	Choices []struct {
		Message struct {
			Content   *string              `json:"content"`
			ToolCalls []openaiToolCallWire `json:"tool_calls"`
		} `json:"message"`
		FinishReason string `json:"finish_reason"`
	} `json:"choices"`
	Usage struct {
		PromptTokens        int `json:"prompt_tokens"`
		CompletionTokens    int `json:"completion_tokens"`
		PromptTokensDetails struct {
			CachedTokens int `json:"cached_tokens"`
		} `json:"prompt_tokens_details"`
	} `json:"usage"`
}

// openaiErrorResponse represents an OpenAI API error response.
type openaiErrorResponse struct {
	Error struct {
		Message string `json:"message"`
		Type    string `json:"type"`
		Code    string `json:"code"`
	} `json:"error"`
}

// convertToOpenAIMessages converts provider Messages to the OpenAI wire format.
func convertToOpenAIMessages(msgs []Message) []openaiMessage {
	var result []openaiMessage
	for _, msg := range msgs {
		if msg.Role == "tool" && len(msg.ToolResults) > 0 {
			// Each ToolResult becomes a separate "tool" message
			for _, tr := range msg.ToolResults {
				content := tr.Content
				result = append(result, openaiMessage{
					Role:       "tool",
					Content:    &content,
					ToolCallID: tr.CallID,
				})
			}
		} else if msg.Role == "assistant" && len(msg.ToolCalls) > 0 {
			// Assistant message with tool calls
			var toolCalls []openaiToolCallWire
			for _, tc := range msg.ToolCalls {
				// Encode arguments as JSON string
				argsMap := make(map[string]interface{})
				for k, v := range tc.Arguments {
					argsMap[k] = v
				}
				argsJSON, _ := json.Marshal(argsMap)
				toolCalls = append(toolCalls, openaiToolCallWire{
					ID:   tc.ID,
					Type: "function",
					Function: openaiToolCallFunctionWire{
						Name:      tc.Name,
						Arguments: string(argsJSON),
					},
				})
			}
			var contentPtr *string
			if msg.Content != "" {
				contentPtr = &msg.Content
			}
			result = append(result, openaiMessage{
				Role:      "assistant",
				Content:   contentPtr,
				ToolCalls: toolCalls,
			})
		} else {
			// Standard text message
			content := msg.Content
			result = append(result, openaiMessage{
				Role:    msg.Role,
				Content: &content,
			})
		}
	}
	return result
}

// convertToOpenAITools converts provider Tools to the OpenAI wire format.
// @anchor:provider:integration Keep generated required names stable in OpenAI-compatible tool schemas.
func convertToOpenAITools(tools []Tool) []openaiToolDef {
	var result []openaiToolDef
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
			sort.Strings(required)
			params["required"] = required
		}

		result = append(result, openaiToolDef{
			Type: "function",
			Function: openaiToolFunction{
				Name:        tool.Name,
				Description: tool.Description,
				Parameters:  params,
			},
		})
	}
	return result
}

// Send makes a completion request to the OpenAI Chat Completions API.
// @anchor:provider:integration Map OpenAI-compatible responses and opt-in gateway cost to provider results.
func (o *OpenAI) Send(ctx context.Context, req *Request) (*Response, error) {
	var messages []Message
	if req.System != "" {
		messages = append(messages, Message{Role: "system", Content: req.System})
	}
	messages = append(messages, req.Messages...)

	body := openaiRequest{
		Model:           req.Model,
		Messages:        convertToOpenAIMessages(messages),
		ReasoningEffort: req.ReasoningEffort,
	}

	if req.Temperature != 0 || req.TemperatureSet {
		temp := req.Temperature
		body.Temperature = &temp
	}

	if req.MaxTokens != 0 {
		mt := req.MaxTokens
		body.MaxTokens = &mt
	}

	if len(req.Tools) > 0 {
		body.Tools = convertToOpenAITools(req.Tools)
	}

	if req.ResponseFormat.IsSet() {
		rf, rfErr := buildOpenAIResponseFormat(req.ResponseFormat)
		if rfErr != nil {
			return nil, rfErr
		}
		body.ResponseFormat = rf
	}

	jsonBody, err := json.Marshal(body)
	if err != nil {
		return nil, fmt.Errorf("failed to marshal request: %w", err)
	}

	httpReq, err := http.NewRequestWithContext(ctx, "POST", o.baseURL+"/chat/completions", bytes.NewReader(jsonBody))
	if err != nil {
		return nil, fmt.Errorf("failed to create request: %w", err)
	}

	httpReq.Header.Set("Authorization", "Bearer "+o.apiKey)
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

	var apiResp openaiResponse
	if err := DecodeJSON(respBody, &apiResp); err != nil {
		return nil, &ProviderError{
			Category: ErrCategoryServer,
			Message:  fmt.Sprintf("failed to parse response: %s", err),
			Err:      err,
		}
	}

	if len(apiResp.Choices) == 0 {
		return nil, &ProviderError{
			Category: ErrCategoryServer,
			Message:  "response contains no choices",
		}
	}

	// Parse content (may be null for tool-call responses)
	var content string
	if apiResp.Choices[0].Message.Content != nil {
		content = *apiResp.Choices[0].Message.Content
	}

	// Parse tool calls from response
	var toolCalls []ToolCall
	for _, tc := range apiResp.Choices[0].Message.ToolCalls {
		args := make(map[string]string)
		var rawArgs map[string]interface{}
		if err := DecodeJSON([]byte(tc.Function.Arguments), &rawArgs); err == nil {
			for k, v := range rawArgs {
				args[k] = FormatToolArgument(v)
			}
		}
		toolCalls = append(toolCalls, ToolCall{
			ID:        tc.ID,
			Name:      tc.Function.Name,
			Arguments: args,
		})
	}

	return &Response{
		Content:         content,
		Model:           apiResp.Model,
		InputTokens:     apiResp.Usage.PromptTokens,
		OutputTokens:    apiResp.Usage.CompletionTokens,
		CacheReadTokens: apiResp.Usage.PromptTokensDetails.CachedTokens,
		Cost:            o.responseCost(httpResp.Header),
		StopReason:      apiResp.Choices[0].FinishReason,
		ToolCalls:       toolCalls,
	}, nil
}

// buildOpenAIResponseFormat converts a provider ResponseFormat to the OpenAI wire format.
func buildOpenAIResponseFormat(rf ResponseFormat) (*openaiResponseFormat, error) {
	orf := &openaiResponseFormat{Type: rf.Type}
	if rf.Type == "json_schema" {
		if len(rf.Schema) == 0 {
			return nil, &ProviderError{
				Category: ErrCategoryBadRequest,
				Message:  "response_format.schema is required when type is json_schema",
			}
		}
		name, _ := rf.Schema["name"].(string)
		if name == "" {
			name = "response"
		}
		schema := make(map[string]interface{})
		for k, v := range rf.Schema {
			if k != "name" {
				schema[k] = v
			}
		}
		orf.JSONSchema = &openaiJSONSchemaConfig{
			Name:   name,
			Strict: true,
			Schema: schema,
		}
	}
	return orf, nil
}

// handleErrorResponse maps HTTP error responses to ProviderError.
func (o *OpenAI) handleErrorResponse(status int, body []byte) *ProviderError {
	message := http.StatusText(status)
	var errResp openaiErrorResponse
	if err := json.Unmarshal(body, &errResp); err == nil && errResp.Error.Message != "" {
		message = errResp.Error.Message
	}

	return &ProviderError{
		Category: o.mapStatusToCategory(status),
		Status:   status,
		Message:  message,
	}
}

// SendStream makes a streaming completion request to the OpenAI Chat Completions API.
// @anchor:provider:integration Preserve text, tool calls, finish reasons, and usage from each compatible SSE chunk.
func (o *OpenAI) SendStream(ctx context.Context, req *Request) (*EventStream, error) {
	var messages []Message
	if req.System != "" {
		messages = append(messages, Message{Role: "system", Content: req.System})
	}
	messages = append(messages, req.Messages...)

	body := openaiRequest{
		Model:           req.Model,
		Messages:        convertToOpenAIMessages(messages),
		ReasoningEffort: req.ReasoningEffort,
		Stream:          true,
		StreamOptions:   &openaiStreamOptions{IncludeUsage: true},
	}

	if req.Temperature != 0 || req.TemperatureSet {
		temp := req.Temperature
		body.Temperature = &temp
	}

	if req.MaxTokens != 0 {
		mt := req.MaxTokens
		body.MaxTokens = &mt
	}

	if len(req.Tools) > 0 {
		body.Tools = convertToOpenAITools(req.Tools)
	}

	if req.ResponseFormat.IsSet() {
		rf, rfErr := buildOpenAIResponseFormat(req.ResponseFormat)
		if rfErr != nil {
			return nil, rfErr
		}
		body.ResponseFormat = rf
	}

	jsonBody, err := json.Marshal(body)
	if err != nil {
		return nil, fmt.Errorf("failed to marshal request: %w", err)
	}

	httpReq, err := http.NewRequestWithContext(ctx, "POST", o.baseURL+"/chat/completions", bytes.NewReader(jsonBody))
	if err != nil {
		return nil, fmt.Errorf("failed to create request: %w", err)
	}

	httpReq.Header.Set("Authorization", "Bearer "+o.apiKey)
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

	cost := o.responseCost(httpResp.Header)
	parser := NewSSEParser(httpResp.Body)
	toolCalls := make(map[int]struct{ id, name string })
	var finishReason string
	var gotUsage bool
	// Usage that arrived on a chunk that also carried choices (LiteLLM does
	// this); reported with the done event at [DONE].
	var trailingUsage *openaiStreamUsage
	var pendingEvents []StreamEvent

	nextFunc := func() (StreamEvent, error) {
		for {
			if len(pendingEvents) > 0 {
				ev := pendingEvents[0]
				pendingEvents = pendingEvents[1:]
				return ev, nil
			}

			sseEvent, err := parser.Next()
			if err != nil {
				if ctx.Err() != nil {
					return StreamEvent{}, &ProviderError{
						Category: ErrCategoryTimeout,
						Message:  ctx.Err().Error(),
						Err:      ctx.Err(),
					}
				}
				if err == io.EOF {
					return StreamEvent{}, io.EOF
				}
				return StreamEvent{}, &ProviderError{
					Category: ErrCategoryServer,
					Message:  fmt.Sprintf("stream read error: %s", err),
					Err:      err,
				}
			}

			if sseEvent.Data == "[DONE]" {
				if !gotUsage {
					gotUsage = true
					done := StreamEvent{
						Type:       StreamEventDone,
						StopReason: finishReason,
						Cost:       o.streamCost(cost, trailingUsage),
					}
					if trailingUsage != nil {
						done.InputTokens = trailingUsage.PromptTokens
						done.OutputTokens = trailingUsage.CompletionTokens
						done.CacheReadTokens = trailingUsage.PromptTokensDetails.CachedTokens
					}
					return done, nil
				}
				return StreamEvent{}, io.EOF
			}

			var chunk openaiStreamChunk
			if err := json.Unmarshal([]byte(sseEvent.Data), &chunk); err != nil {
				return StreamEvent{}, &ProviderError{
					Category: ErrCategoryServer,
					Message:  fmt.Sprintf("failed to parse streaming chunk: %s", err),
					Err:      err,
				}
			}

			if provErr := streamChunkError(chunk.Error, o.mapStatusToCategory); provErr != nil {
				return StreamEvent{}, provErr
			}

			if len(chunk.Choices) == 0 {
				if chunk.Usage != nil {
					gotUsage = true
					return StreamEvent{
						Type:            StreamEventDone,
						InputTokens:     chunk.Usage.PromptTokens,
						OutputTokens:    chunk.Usage.CompletionTokens,
						CacheReadTokens: chunk.Usage.PromptTokensDetails.CachedTokens,
						Cost:            o.streamCost(cost, chunk.Usage),
						StopReason:      finishReason,
					}, nil
				}
				continue
			}

			if chunk.Usage != nil {
				usage := *chunk.Usage
				trailingUsage = &usage
			}

			choice := chunk.Choices[0]

			if choice.Delta.Content != nil && *choice.Delta.Content != "" {
				pendingEvents = append(pendingEvents, StreamEvent{
					Type: StreamEventText,
					Text: *choice.Delta.Content,
				})
			}

			if len(choice.Delta.ToolCalls) > 0 {
				// Some backends (Gemini through LiteLLM, among others) send a
				// whole call, id and arguments, in one delta, and may send
				// several calls per chunk; queue every event instead of only
				// the first.
				for _, tc := range choice.Delta.ToolCalls {
					args := ""
					if tc.Function != nil {
						args = tc.Function.Arguments
					}
					if tc.ID != "" {
						name := ""
						if tc.Function != nil {
							name = tc.Function.Name
						}
						toolCalls[tc.Index] = struct{ id, name string }{id: tc.ID, name: name}
						pendingEvents = append(pendingEvents, StreamEvent{
							Type:       StreamEventToolStart,
							ToolCallID: tc.ID,
							ToolName:   name,
						})
						if args == "" {
							continue
						}
					}
					pendingEvents = append(pendingEvents, StreamEvent{
						Type:       StreamEventToolDelta,
						ToolCallID: toolCalls[tc.Index].id,
						ToolInput:  args,
					})
				}
			}

			if choice.FinishReason != nil {
				fr := *choice.FinishReason
				finishReason = fr
				if fr == "tool_calls" {
					indices := make([]int, 0, len(toolCalls))
					for idx := range toolCalls {
						indices = append(indices, idx)
					}
					sort.Ints(indices)
					for _, idx := range indices {
						info := toolCalls[idx]
						pendingEvents = append(pendingEvents, StreamEvent{
							Type:       StreamEventToolEnd,
							ToolCallID: info.id,
						})
					}
				}
				continue
			}

			continue
		}
	}

	return NewEventStream(httpResp.Body, nextFunc), nil
}

// openaiStreamChunk represents a single SSE chunk from the OpenAI streaming API.
type openaiStreamChunk struct {
	Model   string               `json:"model"`
	Choices []openaiStreamChoice `json:"choices"`
	Usage   *openaiStreamUsage   `json:"usage,omitempty"`
	Error   json.RawMessage      `json:"error,omitempty"`
}

// openaiStreamChoice is a single choice entry in a streaming chunk.
type openaiStreamChoice struct {
	Index        int               `json:"index"`
	Delta        openaiStreamDelta `json:"delta"`
	FinishReason *string           `json:"finish_reason"`
}

// openaiStreamDelta is the delta object within a streaming choice.
type openaiStreamDelta struct {
	Content   *string                `json:"content,omitempty"`
	Role      string                 `json:"role,omitempty"`
	ToolCalls []openaiStreamToolCall `json:"tool_calls,omitempty"`
}

// openaiStreamToolCall is a tool call entry within a streaming delta.
type openaiStreamToolCall struct {
	Index    int                           `json:"index"`
	ID       string                        `json:"id,omitempty"`
	Type     string                        `json:"type,omitempty"`
	Function *openaiStreamToolCallFunction `json:"function,omitempty"`
}

// openaiStreamToolCallFunction holds function info within a streaming tool call.
type openaiStreamToolCallFunction struct {
	Name      string `json:"name,omitempty"`
	Arguments string `json:"arguments,omitempty"`
}

// openaiStreamUsage holds token usage info from the streaming usage chunk.
type openaiStreamUsage struct {
	PromptTokens        int `json:"prompt_tokens"`
	CompletionTokens    int `json:"completion_tokens"`
	PromptTokensDetails struct {
		CachedTokens int `json:"cached_tokens"`
	} `json:"prompt_tokens_details"`
	// Keep optional gateway cost opaque so malformed metadata cannot break
	// ordinary OpenAI streams or discard otherwise valid token usage.
	Cost json.RawMessage `json:"cost"`
}

// streamCost prefers the response header; gateways that report cost fall back
// to the usage block. Plain OpenAI reports neither.
// @anchor:provider:policy Decode optional usage cost only for gateways with cost reporting enabled.
func (o *OpenAI) streamCost(headerCost float64, usage *openaiStreamUsage) float64 {
	if headerCost > 0 || o.costHeader == "" || usage == nil {
		return headerCost
	}
	var cost float64
	// JSON decoding rejects nonnumeric and overflowing values, including
	// strings. Missing, null, or invalid cost metadata means unavailable.
	if err := json.Unmarshal(usage.Cost, &cost); err != nil || cost < 0 {
		return 0
	}
	return cost
}

// openaiStreamOptions controls streaming behavior in the request.
type openaiStreamOptions struct {
	IncludeUsage bool `json:"include_usage"`
}

// mapStatusToCategory maps HTTP status codes to error categories.
func (o *OpenAI) mapStatusToCategory(status int) ErrorCategory {
	switch status {
	case 401, 403:
		return ErrCategoryAuth
	case 400, 404:
		return ErrCategoryBadRequest
	case 429:
		return ErrCategoryRateLimit
	case 500, 502, 503:
		return ErrCategoryServer
	default:
		return ErrCategoryServer
	}
}
