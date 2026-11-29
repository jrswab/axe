package provider

import "fmt"

// Settings resolves per-provider values from the environment and config file.
// *config.GlobalConfig satisfies it. A nil Settings resolves every value to "".
type Settings interface {
	ResolveAPIKey(providerName string) string
	ResolveBaseURL(providerName string) string
	ResolveRegion(providerName string) string
	ResolveReferer(providerName string) string
	ResolveTitle(providerName string) string
	ResolveCategories(providerName string) string
}

// Setup is everything Open needs to build a provider for one run.
type Setup struct {
	// Model is the provider/model-name string.
	Model string
	// Settings resolves env and config values; nil acts as all-empty.
	Settings Settings
	// APIKey and BaseURL are explicit overrides; empty means omitted.
	APIKey, BaseURL string
	// Retry is the calling agent's retry policy plus verbose output settings.
	Retry RetryConfig
	// Construct is the test seam: when non-nil it replaces the descriptor
	// constructor. It runs after credential resolution and receives the
	// Resolved values; its errors pass through without Bedrock guidance.
	Construct func(Resolved) (Provider, error)
}

// emptySettings stands in for a nil Settings and resolves every value to "".
type emptySettings struct{}

func (emptySettings) ResolveAPIKey(string) string     { return "" }
func (emptySettings) ResolveBaseURL(string) string    { return "" }
func (emptySettings) ResolveRegion(string) string     { return "" }
func (emptySettings) ResolveReferer(string) string    { return "" }
func (emptySettings) ResolveTitle(string) string      { return "" }
func (emptySettings) ResolveCategories(string) string { return "" }

// Open parses the model, resolves credentials, builds the provider and wraps it
// in the retry policy. It returns the provider and the model name without its
// provider prefix. The returned provider is always a *RetryProvider.
// @anchor:provider:entry Build every path's provider from one model string, credential lookup and retry policy.
func Open(s Setup) (Provider, string, error) {
	name, model, err := ParseModel(s.Model)
	if err != nil {
		return nil, "", &SetupConfigError{Msg: err.Error(), Err: err}
	}
	d, ok := lookup(name)
	if !ok {
		return nil, "", &SetupConstructError{Err: unsupportedProviderError(name)}
	}

	settings := s.Settings
	if settings == nil {
		settings = emptySettings{}
	}
	var apiKey, baseURL, region string
	if d.auth == authRegion {
		region = settings.ResolveRegion(name)
	} else {
		apiKey, baseURL = s.APIKey, s.BaseURL
		if apiKey == "" {
			apiKey = settings.ResolveAPIKey(name)
		}
		if baseURL == "" {
			baseURL = settings.ResolveBaseURL(name)
		}
	}
	r := d.resolved(name, apiKey, baseURL, region)
	r.Referer = settings.ResolveReferer(name)
	r.Title = settings.ResolveTitle(name)
	r.Categories = settings.ResolveCategories(name)

	switch {
	case d.auth == authKey && r.APIKey == "":
		return nil, "", &SetupConfigError{Msg: fmt.Sprintf("API key for provider %q is not configured (set %s or add to config.toml)", name, APIKeyEnvVar(name))}
	case d.auth == authRegion && r.Region == "":
		return nil, "", &SetupConfigError{Msg: fmt.Sprintf("region for provider %q is not configured (set AWS_REGION or add to config.toml)", name)}
	}

	construct, annotate := d.construct, true
	if s.Construct != nil {
		// Seam errors pass through unannotated.
		construct, annotate = s.Construct, false
	}
	p, err := construct(r)
	if err != nil {
		ce := &SetupConstructError{Err: err}
		if annotate && d.diagnose != nil {
			ce.Guidance = d.diagnose(err)
		}
		if annotate && d.prefix != nil {
			ce.Prefix = d.prefix(err)
		}
		return nil, "", ce
	}
	if p == nil {
		return nil, "", &SetupConstructError{Err: fmt.Errorf("provider %q constructor returned no provider", name)}
	}
	return NewRetry(p, s.Retry), model, nil
}

// SetupConfigError reports a setup problem the user fixes in configuration:
// a malformed model, a missing API key or a missing region.
type SetupConfigError struct {
	Msg string
	Err error
}

func (e *SetupConfigError) Error() string { return e.Msg }

// Unwrap returns the underlying cause, if any.
func (e *SetupConfigError) Unwrap() error { return e.Err }

// SetupConstructError reports an unknown provider or a constructor failure.
// Guidance is path-free setup text for Nested results; Prefix is the generic
// guidance printed before the underlying error on the main and gc paths.
type SetupConstructError struct {
	Err      error
	Guidance string
	Prefix   string
}

// Error returns Prefix and the underlying error, or the underlying error alone
// when there is no prefix or the prefix repeats it.
func (e *SetupConstructError) Error() string {
	msg := e.Err.Error()
	if e.Prefix != "" && e.Prefix != msg {
		return e.Prefix + ": " + msg
	}
	return msg
}

// Unwrap returns the underlying constructor error.
func (e *SetupConstructError) Unwrap() error { return e.Err }

// SafeMessage returns text free of local credential-file details for Nested results.
func (e *SetupConstructError) SafeMessage() string {
	if e.Guidance != "" {
		return e.Guidance
	}
	return e.Err.Error()
}
