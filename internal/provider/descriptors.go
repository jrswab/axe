package provider

import (
	"fmt"
	"strings"
)

// authKind says which credential a provider needs before it can be built.
type authKind int

const (
	// authKey providers need an API key.
	authKey authKind = iota
	// authNone providers need no credential (for example a local Ollama server).
	authNone
	// authRegion providers need a region and resolve their own credentials (Bedrock).
	authRegion
)

// Resolved holds the already-resolved values handed to a provider constructor.
type Resolved struct {
	Name, APIKey, BaseURL, Region, Referer, Title, Categories string
}

// descriptor is one provider's row: its name, API-key env var, auth kind and constructor.
// diagnose gives path-free setup text for Nested results; prefix gives the generic
// guidance printed before the underlying error on the main and gc paths.
type descriptor struct {
	name, envVar     string
	auth             authKind
	construct        func(Resolved) (Provider, error)
	diagnose, prefix func(error) string
}

// descriptors lists every supported provider in unsupported-provider message order.
// @anchor:provider:configuration List each provider's name, API-key env var, auth kind and constructor.
var descriptors = []descriptor{
	{name: "anthropic", envVar: "ANTHROPIC_API_KEY", auth: authKey, construct: func(r Resolved) (Provider, error) {
		var opts []AnthropicOption
		if r.BaseURL != "" {
			opts = append(opts, WithBaseURL(r.BaseURL))
		}
		return NewAnthropic(r.APIKey, opts...)
	}},
	{name: "atlascloud", envVar: "ATLASCLOUD_API_KEY", auth: authKey, construct: func(r Resolved) (Provider, error) {
		return NewAtlasCloud(r.APIKey, r.BaseURL)
	}},
	{name: "cheaperinference", envVar: "CHEAPER_INFERENCE_API_KEY", auth: authKey, construct: func(r Resolved) (Provider, error) {
		return NewCheaperInference(r.APIKey, r.BaseURL)
	}},
	{name: "litellm", envVar: "LITELLM_API_KEY", auth: authKey, construct: func(r Resolved) (Provider, error) {
		return NewLiteLLM(r.APIKey, r.BaseURL)
	}},
	{name: "openai", envVar: "OPENAI_API_KEY", auth: authKey, construct: func(r Resolved) (Provider, error) {
		var opts []OpenAIOption
		if r.BaseURL != "" {
			opts = append(opts, WithOpenAIBaseURL(r.BaseURL))
		}
		return NewOpenAI(r.APIKey, opts...)
	}},
	{name: "ollama", auth: authNone, construct: func(r Resolved) (Provider, error) {
		var opts []OllamaOption
		if r.BaseURL != "" {
			opts = append(opts, WithOllamaBaseURL(r.BaseURL))
		}
		return NewOllama(opts...)
	}},
	{name: "opencode", envVar: "OPENCODE_API_KEY", auth: authKey, construct: func(r Resolved) (Provider, error) {
		var opts []OpenCodeOption
		if r.BaseURL != "" {
			opts = append(opts, WithOpenCodeBaseURL(r.BaseURL))
		}
		return NewOpenCode(r.APIKey, opts...)
	}},
	{name: "google", envVar: "GEMINI_API_KEY", auth: authKey, construct: func(r Resolved) (Provider, error) {
		var opts []GeminiOption
		if r.BaseURL != "" {
			opts = append(opts, WithGeminiBaseURL(r.BaseURL))
		}
		return NewGemini(r.APIKey, opts...)
	}},
	{name: "minimax", envVar: "MINIMAX_API_KEY", auth: authKey, construct: func(r Resolved) (Provider, error) {
		var opts []AnthropicOption
		if r.BaseURL != "" {
			opts = append(opts, WithBaseURL(r.BaseURL))
		}
		return NewMiniMax(r.APIKey, opts...)
	}},
	{name: "bedrock", auth: authRegion, diagnose: BedrockSetupDiagnostic, prefix: bedrockSetupGuidance, construct: func(r Resolved) (Provider, error) {
		return NewBedrock(r.Region)
	}},
	{name: "openrouter", envVar: "OPENROUTER_API_KEY", auth: authKey, construct: func(r Resolved) (Provider, error) {
		return NewOpenRouterProvider(r.APIKey, r.BaseURL, r.Referer, r.Title, r.Categories)
	}},
	{name: "runcrate", envVar: "RUNCRATE_API_KEY", auth: authKey, construct: func(r Resolved) (Provider, error) {
		return NewRuncrate(r.APIKey, r.BaseURL)
	}},
	{name: "edenai", envVar: "EDENAI_API_KEY", auth: authKey, construct: func(r Resolved) (Provider, error) {
		return NewEdenAI(r.APIKey, r.BaseURL)
	}},
	{name: "standardcompute", envVar: "STANDARDCOMPUTE_API_KEY", auth: authKey, construct: func(r Resolved) (Provider, error) {
		return NewStandardCompute(r.APIKey, r.BaseURL)
	}},
}

// resolved maps credentials onto a Resolved by auth kind: region providers take
// only the region; the others take the API key and base URL.
func (d descriptor) resolved(name, apiKey, baseURL, region string) Resolved {
	if d.auth == authRegion {
		return Resolved{Name: name, Region: region}
	}
	return Resolved{Name: name, APIKey: apiKey, BaseURL: baseURL}
}

// lookup returns the descriptor for an exact-case provider name.
func lookup(name string) (descriptor, bool) {
	for _, d := range descriptors {
		if d.name == name {
			return d, true
		}
	}
	return descriptor{}, false
}

// APIKeyEnvVar returns the environment variable that holds a provider's API key.
// Table rows use their canonical name; other providers, and rows without one,
// use the convention <PROVIDER_UPPER>_API_KEY.
func APIKeyEnvVar(name string) string {
	if d, ok := lookup(name); ok && d.envVar != "" {
		return d.envVar
	}
	return strings.ToUpper(name) + "_API_KEY"
}

// unsupportedProviderError names the provider and lists the supported ones in table order.
func unsupportedProviderError(name string) error {
	names := make([]string, len(descriptors))
	for i, d := range descriptors {
		names[i] = d.name
	}
	return fmt.Errorf("unsupported provider %q: supported providers are %s", name, strings.Join(names, ", "))
}
