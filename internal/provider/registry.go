package provider

import (
	"fmt"
	"strings"
)

// extraSetting names the provider-specific settings a row resolves beyond the
// API key and base URL.
type extraSetting int

const (
	// The zero value resolves only the API key and base URL.
	_ extraSetting = iota
	// extraRegion resolves Settings.Region and nothing else: the row takes
	// no API key and ignores any base URL (AWS Bedrock).
	extraRegion
	// extraAttribution also resolves Settings.Attribution (OpenRouter).
	extraAttribution
)

// providerRow is one entry in the provider table.
type providerRow struct {
	// name is the model-string prefix, for example "anthropic".
	name string
	// keyEnv is the environment variable holding the API key; empty means
	// the API key comes only from an override or config.toml.
	keyEnv string
	// keyRequired makes a missing API key a configuration error.
	keyRequired bool
	// defaultURL is used when no base URL is resolved; empty means the
	// constructor derives it (Bedrock derives it from the region).
	defaultURL string
	extra      extraSetting
	// build constructs the provider from settings whose BaseURL already
	// carries the row's default.
	build func(s Settings) (Provider, error)
}

// providerTable lists every supported provider. Its order is the order of the
// names in the unsupported-provider error.
// @anchor:provider:configuration Provider table: model prefix, credential env var, key requirement, default URL and extra settings.
var providerTable = []providerRow{
	{name: "anthropic", keyEnv: "ANTHROPIC_API_KEY", keyRequired: true, defaultURL: defaultBaseURL,
		build: func(s Settings) (Provider, error) { return NewAnthropic(s.APIKey, WithBaseURL(s.BaseURL)) }},
	{name: "atlascloud", keyEnv: "ATLASCLOUD_API_KEY", keyRequired: true, defaultURL: defaultAtlasCloudBaseURL,
		build: func(s Settings) (Provider, error) { return NewAtlasCloud(s.APIKey, s.BaseURL) }},
	{name: "cheaperinference", keyEnv: "CHEAPER_INFERENCE_API_KEY", keyRequired: true, defaultURL: defaultCheaperInferenceBaseURL,
		build: func(s Settings) (Provider, error) { return NewCheaperInference(s.APIKey, s.BaseURL) }},
	{name: "litellm", keyEnv: "LITELLM_API_KEY", keyRequired: true, defaultURL: defaultLiteLLMBaseURL,
		build: func(s Settings) (Provider, error) { return NewLiteLLM(s.APIKey, s.BaseURL) }},
	{name: "openai", keyEnv: "OPENAI_API_KEY", keyRequired: true, defaultURL: defaultOpenAIBaseURL,
		build: func(s Settings) (Provider, error) { return NewOpenAI(s.APIKey, WithOpenAIBaseURL(s.BaseURL)) }},
	{name: "ollama", defaultURL: defaultOllamaBaseURL,
		build: func(s Settings) (Provider, error) { return NewOllama(WithOllamaBaseURL(s.BaseURL)) }},
	{name: "opencode", keyEnv: "OPENCODE_API_KEY", keyRequired: true, defaultURL: defaultOpenCodeBaseURL,
		build: func(s Settings) (Provider, error) { return NewOpenCode(s.APIKey, WithOpenCodeBaseURL(s.BaseURL)) }},
	{name: "google", keyEnv: "GEMINI_API_KEY", keyRequired: true, defaultURL: defaultGeminiBaseURL,
		build: func(s Settings) (Provider, error) { return NewGemini(s.APIKey, WithGeminiBaseURL(s.BaseURL)) }},
	{name: "minimax", keyEnv: "MINIMAX_API_KEY", keyRequired: true, defaultURL: defaultMiniMaxBaseURL,
		build: func(s Settings) (Provider, error) { return NewMiniMax(s.APIKey, WithBaseURL(s.BaseURL)) }},
	{name: "bedrock", extra: extraRegion,
		build: func(s Settings) (Provider, error) { return NewBedrock(s.Region) }},
	{name: "openrouter", keyEnv: "OPENROUTER_API_KEY", keyRequired: true, defaultURL: defaultOpenRouterBaseURL, extra: extraAttribution,
		build: func(s Settings) (Provider, error) {
			opts := []OpenRouterOption{WithOpenRouterBaseURL(s.BaseURL)}
			if s.Attribution.Referer != "" {
				opts = append(opts, WithReferer(s.Attribution.Referer))
			}
			if s.Attribution.Title != "" {
				opts = append(opts, WithTitle(s.Attribution.Title))
			}
			if s.Attribution.Categories != "" {
				opts = append(opts, WithCategories(s.Attribution.Categories))
			}
			return NewOpenRouter(s.APIKey, opts...)
		}},
	{name: "runcrate", keyEnv: "RUNCRATE_API_KEY", keyRequired: true, defaultURL: defaultRuncrateBaseURL,
		build: func(s Settings) (Provider, error) { return NewRuncrate(s.APIKey, s.BaseURL) }},
	{name: "edenai", keyEnv: "EDENAI_API_KEY", keyRequired: true, defaultURL: defaultEdenAIBaseURL,
		build: func(s Settings) (Provider, error) { return NewEdenAI(s.APIKey, s.BaseURL) }},
	{name: "standardcompute", keyEnv: "STANDARDCOMPUTE_API_KEY", keyRequired: true, defaultURL: defaultStandardComputeBaseURL,
		build: func(s Settings) (Provider, error) { return NewStandardCompute(s.APIKey, s.BaseURL) }},
	{name: "llmtr", keyEnv: "LLMTR_API_KEY", keyRequired: true, defaultURL: defaultLLMTRBaseURL,
		build: func(s Settings) (Provider, error) { return NewLLMTR(s.APIKey, s.BaseURL) }},
	{name: "morse", keyEnv: "MORSE_API_KEY", keyRequired: true, defaultURL: defaultMorseBaseURL,
		build: func(s Settings) (Provider, error) { return NewMorse(s.APIKey, s.BaseURL) }},
}

// lookupProvider returns the table row for name, or an unsupported-provider
// error listing every supported name.
func lookupProvider(name string) (providerRow, error) {
	names := make([]string, len(providerTable))
	for i, row := range providerTable {
		if row.name == name {
			return row, nil
		}
		names[i] = row.name
	}
	return providerRow{}, fmt.Errorf("unsupported provider %q: supported providers are %s", name, strings.Join(names, ", "))
}

// New creates a Provider from a provider name, API key and base URL. For
// bedrock, apiKey carries the region and baseURL is ignored. It is a
// compatibility path kept only for the existing provider tests and has no
// production callers; production code uses Resolve and Connect. It is slated
// for removal once its remaining tests move to Connect.
func New(providerName, apiKey, baseURL string) (Provider, error) {
	s := Settings{Provider: providerName, APIKey: apiKey, BaseURL: baseURL}
	if providerName == "bedrock" {
		s = Settings{Provider: providerName, Region: apiKey}
	}
	return Connect(s)
}
