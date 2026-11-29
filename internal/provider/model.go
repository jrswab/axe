package provider

import (
	"fmt"
	"strings"
)

// ParseModel splits a provider/model-name string at the first slash.
// Everything after the first slash is the model name, so gateway model paths
// such as "edenai/openai/gpt-4o" keep their inner slashes.
func ParseModel(model string) (providerName, modelName string, err error) {
	idx := strings.Index(model, "/")
	if idx < 0 {
		return "", "", fmt.Errorf("invalid model format %q: expected provider/model-name", model)
	}
	providerName = model[:idx]
	modelName = model[idx+1:]
	if providerName == "" {
		return "", "", fmt.Errorf("invalid model format %q: empty provider", model)
	}
	if modelName == "" {
		return "", "", fmt.Errorf("invalid model format %q: empty model name", model)
	}
	return providerName, modelName, nil
}
