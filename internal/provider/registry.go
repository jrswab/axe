package provider

import "fmt"

// supportedProviders lists all provider names accepted by New.
var supportedProviders = map[string]bool{
	"anthropic":        true,
	"atlascloud":       true,
	"cheaperinference": true,
	"litellm":          true,
	"openai":           true,
	"ollama":           true,
	"opencode":         true,
	"google":           true,
	"minimax":          true,
	"bedrock":          true,
	"openrouter":       true,
	"edenai":           true,
	"runcrate":         true,
	"standardcompute":  true,
	"morse":            true,
	"impactrelay":      true,
	"llmtr":            true,
}

// Supported reports whether providerName is a known provider.
func Supported(providerName string) bool {
	return supportedProviders[providerName]
}

// New creates a Provider by dispatching to the correct constructor based on providerName.
// @anchor:provider:entry Select the provider implementation for a configured model prefix.
func New(providerName, apiKey, baseURL string) (Provider, error) {
	switch providerName {
	case "anthropic":
		var opts []AnthropicOption
		if baseURL != "" {
			opts = append(opts, WithBaseURL(baseURL))
		}
		return NewAnthropic(apiKey, opts...)

	case "atlascloud":
		return NewAtlasCloud(apiKey, baseURL)

	case "cheaperinference":
		return NewCheaperInference(apiKey, baseURL)

	case "litellm":
		return NewLiteLLM(apiKey, baseURL)

	case "openai":
		var opts []OpenAIOption
		if baseURL != "" {
			opts = append(opts, WithOpenAIBaseURL(baseURL))
		}
		return NewOpenAI(apiKey, opts...)

	case "ollama":
		var opts []OllamaOption
		if baseURL != "" {
			opts = append(opts, WithOllamaBaseURL(baseURL))
		}
		return NewOllama(opts...)

	case "opencode":
		var opts []OpenCodeOption
		if baseURL != "" {
			opts = append(opts, WithOpenCodeBaseURL(baseURL))
		}
		return NewOpenCode(apiKey, opts...)

	case "google":
		var opts []GeminiOption
		if baseURL != "" {
			opts = append(opts, WithGeminiBaseURL(baseURL))
		}
		return NewGemini(apiKey, opts...)

	case "minimax":
		var opts []AnthropicOption
		if baseURL != "" {
			opts = append(opts, WithBaseURL(baseURL))
		}
		return NewMiniMax(apiKey, opts...)

	case "bedrock":
		// For bedrock, apiKey contains the region (set by cmd/run.go and cmd/gc.go)
		// baseURL is not used for bedrock
		return NewBedrock(apiKey)

	case "openrouter":
		var opts []OpenRouterOption
		if baseURL != "" {
			opts = append(opts, WithOpenRouterBaseURL(baseURL))
		}
		return NewOpenRouter(apiKey, opts...)

	case "edenai":
		return NewEdenAI(apiKey, baseURL)

	case "runcrate":
		return NewRuncrate(apiKey, baseURL)

	case "standardcompute":
		return NewStandardCompute(apiKey, baseURL)

	case "morse":
		return NewMorse(apiKey, baseURL)

	case "impactrelay":
		return NewImpactRelay(apiKey, baseURL)

	case "llmtr":
		return NewLLMTR(apiKey, baseURL)

	default:
		return nil, fmt.Errorf("unsupported provider %q: supported providers are anthropic, atlascloud, cheaperinference, litellm, openai, ollama, opencode, google, minimax, bedrock, openrouter, runcrate, edenai, standardcompute, llmtr, morse, impactrelay", providerName)
	}
}

// NewOpenRouterProvider creates an OpenRouter provider with attribution headers.
func NewOpenRouterProvider(apiKey, baseURL, referer, title, categories string) (Provider, error) {
	var opts []OpenRouterOption
	if baseURL != "" {
		opts = append(opts, WithOpenRouterBaseURL(baseURL))
	}
	if referer != "" {
		opts = append(opts, WithReferer(referer))
	}
	if title != "" {
		opts = append(opts, WithTitle(title))
	}
	if categories != "" {
		opts = append(opts, WithCategories(categories))
	}
	return NewOpenRouter(apiKey, opts...)
}
