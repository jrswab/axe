package provider

import (
	"bytes"
	"encoding/json"
	"strconv"
)

// streamChunkError converts the error field of a Chat Completions stream chunk
// into a ProviderError, or returns nil when the chunk carries none. Once a
// stream has started the HTTP status is already 200, so gateways report later
// failures this way; code is the HTTP status when it is numeric.
// @anchor:provider:policy Surface errors reported inside a started stream instead of ending the reply early.
func streamChunkError(raw json.RawMessage, categorize func(status int) ErrorCategory) *ProviderError {
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 || bytes.Equal(raw, []byte("null")) {
		return nil
	}

	provErr := &ProviderError{Category: ErrCategoryServer, Message: "unknown stream error"}

	var text string
	if json.Unmarshal(raw, &text) == nil {
		if text != "" {
			provErr.Message = text
		}
		return provErr
	}

	var detail struct {
		Message string          `json:"message"`
		Code    json.RawMessage `json:"code"`
	}
	if json.Unmarshal(raw, &detail) != nil {
		return provErr
	}
	if detail.Message != "" {
		provErr.Message = detail.Message
	}
	status, err := strconv.Atoi(string(bytes.Trim(detail.Code, `"`)))
	if err == nil && status >= 400 && status <= 599 {
		provErr.Status = status
		provErr.Category = categorize(status)
	}
	return provErr
}
