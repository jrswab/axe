package provider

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
	// Construct replaces the descriptor constructor when non-nil (test seam).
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

// Open parses the model, resolves credentials and builds the provider.
// It returns the provider and the model name without its provider prefix.
func Open(s Setup) (Provider, string, error) {
	name, model, err := ParseModel(s.Model)
	if err != nil {
		return nil, "", err
	}
	d, ok := lookup(name)
	if !ok {
		return nil, "", unsupportedProviderError(name)
	}

	settings := s.Settings
	if settings == nil {
		settings = emptySettings{}
	}
	r := Resolved{
		Name:       name,
		Referer:    settings.ResolveReferer(name),
		Title:      settings.ResolveTitle(name),
		Categories: settings.ResolveCategories(name),
	}
	if d.auth == AuthRegion {
		r.Region = settings.ResolveRegion(name)
	} else {
		r.APIKey, r.BaseURL = s.APIKey, s.BaseURL
		if r.APIKey == "" {
			r.APIKey = settings.ResolveAPIKey(name)
		}
		if r.BaseURL == "" {
			r.BaseURL = settings.ResolveBaseURL(name)
		}
	}

	construct := d.construct
	if s.Construct != nil {
		construct = s.Construct
	}
	p, err := construct(r)
	if err != nil {
		return nil, "", err
	}
	return p, model, nil
}
