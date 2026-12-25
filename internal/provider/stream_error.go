package provider

import (
	"bytes"
	"encoding/json"
	"math"
)

// streamChunkError converts the error field of a Chat Completions stream chunk
// into a ProviderError, or returns nil when the chunk carries none. Once a
// stream has started the HTTP status is already 200, so gateways report later
// failures this way; code is the HTTP status when it is numeric.
// Callers check it before choices and usage: the run fails, so text or usage in
// the same chunk is dropped. OpenRouter documents an empty delta there.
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
	// json.Number accepts a number or a string that holds one; a named code fails.
	var code json.Number
	if json.Unmarshal(detail.Code, &code) != nil {
		return provErr
	}
	status, err := code.Float64()
	if err == nil && status == math.Trunc(status) && status >= 400 && status <= 599 {
		provErr.Status = int(status)
		provErr.Category = categorize(provErr.Status)
	}
	return provErr
}
