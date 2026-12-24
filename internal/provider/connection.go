package provider

import (
	"errors"
	"fmt"
	"strings"

	"github.com/jrswab/axe/internal/config"
)

// Settings are the resolved inputs for one Provider connection.
type Settings struct {
	// Provider is the model-string prefix, for example "anthropic".
	Provider string
	// Model is the model name after the provider prefix.
	Model string
	// APIKey is empty for providers that take no key (bedrock) or have none
	// configured (ollama).
	APIKey string
	// BaseURL is the resolved override; empty means the provider default.
	// Always empty for bedrock.
	BaseURL string
	// Region is the AWS region; set only for bedrock.
	Region string
	// Attribution holds the OpenRouter app attribution headers; set only for
	// openrouter.
	Attribution Attribution
}

// Attribution holds OpenRouter app attribution header values. Empty values
// are not sent.
type Attribution struct {
	Referer    string
	Title      string
	Categories string
}

// Overrides are caller-supplied values that win over env vars and
// config.toml. An empty value means unset. Bedrock ignores both.
type Overrides struct {
	APIKey  string
	BaseURL string
}

// ErrorKind marks a Provider connection error as a configuration or runtime
// failure.
type ErrorKind int

const (
	// KindConfig marks a missing or invalid setting the user must configure.
	KindConfig ErrorKind = iota + 1
	// KindRuntime marks a failure to construct the provider.
	KindRuntime
)

// ConnectionError is an error from Resolve or Connect, marked with its kind.
// Its message is the wrapped error's message.
type ConnectionError struct {
	Kind ErrorKind
	Err  error
}

func (e *ConnectionError) Error() string { return e.Err.Error() }

func (e *ConnectionError) Unwrap() error { return e.Err }

// ClassifyConnectionError returns the kind of a Provider connection error and
// the underlying error, whose message is the one to report. An error not
// marked by Resolve or Connect, such as one from a test hook, is KindRuntime
// and returned unchanged.
func ClassifyConnectionError(err error) (ErrorKind, error) {
	var connErr *ConnectionError
	if errors.As(err, &connErr) {
		return connErr.Kind, connErr.Err
	}
	return KindRuntime, err
}

// ParseModel splits a "provider/model-name" string into provider and model
// parts. Only the first slash separates them.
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

// Resolve turns a model string into provider Settings. Each value resolves in
// a fixed order, where an empty value counts as unset:
//
//   - API key: overrides.APIKey > the row's key env var > entry.APIKey.
//   - Base URL: overrides.BaseURL > AXE_<PROVIDER>_BASE_URL > entry.BaseURL.
//   - Bedrock region: AWS_REGION > AWS_DEFAULT_REGION > AXE_BEDROCK_REGION >
//     entry.Region. Bedrock takes no API key or base URL.
//   - OpenRouter attribution: AXE_OPENROUTER_REFERER, _TITLE and _CATEGORIES
//     > entry.Referer, entry.Title and entry.Categories.
//
// entry is the provider's config.toml entry (the zero value when absent) and
// env looks up environment variables (os.Getenv in production). A missing
// required key or region is a KindConfig error; an unparsable model string is
// also KindConfig; an unknown provider is a KindRuntime error.
// @anchor:provider:configuration Resolve each provider setting in its fixed order: override where one exists, env vars, then config.toml.
func Resolve(model string, entry config.ProviderConfig, env func(string) string, overrides Overrides) (Settings, error) {
	provName, modelName, err := ParseModel(model)
	if err != nil {
		return Settings{}, &ConnectionError{Kind: KindConfig, Err: err}
	}
	row, err := lookupProvider(provName)
	if err != nil {
		return Settings{}, &ConnectionError{Kind: KindRuntime, Err: err}
	}

	s := Settings{Provider: provName, Model: modelName}
	upper := strings.ToUpper(provName)

	if row.extra == extraRegion {
		s.Region = firstSet(env("AWS_REGION"), env("AWS_DEFAULT_REGION"), env("AXE_"+upper+"_REGION"), entry.Region)
		if s.Region == "" {
			return Settings{}, &ConnectionError{Kind: KindConfig, Err: fmt.Errorf("region for provider %q is not configured (set AWS_REGION or add to config.toml)", provName)}
		}
		return s, nil
	}

	keyFromEnv := ""
	if row.keyEnv != "" {
		keyFromEnv = env(row.keyEnv)
	}
	s.APIKey = firstSet(overrides.APIKey, keyFromEnv, entry.APIKey)
	s.BaseURL = firstSet(overrides.BaseURL, env("AXE_"+upper+"_BASE_URL"), entry.BaseURL)

	if row.extra == extraAttribution {
		s.Attribution = Attribution{
			Referer:    firstSet(env("AXE_"+upper+"_REFERER"), entry.Referer),
			Title:      firstSet(env("AXE_"+upper+"_TITLE"), entry.Title),
			Categories: firstSet(env("AXE_"+upper+"_CATEGORIES"), entry.Categories),
		}
	}

	if row.keyRequired && s.APIKey == "" {
		return Settings{}, &ConnectionError{Kind: KindConfig, Err: fmt.Errorf("API key for provider %q is not configured (set %s or add to config.toml)", provName, row.keyEnv)}
	}
	return s, nil
}

// Connect builds the provider described by s, using the provider's default
// base URL when s.BaseURL is empty. Every error is KindRuntime, including an
// unknown provider.
// @anchor:provider:entry Construct the provider implementation for resolved settings.
func Connect(s Settings) (Provider, error) {
	row, err := lookupProvider(s.Provider)
	if err != nil {
		return nil, &ConnectionError{Kind: KindRuntime, Err: err}
	}
	if s.BaseURL == "" {
		s.BaseURL = row.defaultURL
	}
	prov, err := row.build(s)
	if err != nil {
		return nil, &ConnectionError{Kind: KindRuntime, Err: err}
	}
	return prov, nil
}

// firstSet returns the first non-empty value, or "".
func firstSet(values ...string) string {
	for _, v := range values {
		if v != "" {
			return v
		}
	}
	return ""
}
