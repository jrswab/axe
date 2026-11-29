package provider

// Supported reports whether providerName is a known provider.
func Supported(providerName string) bool {
	_, ok := lookup(providerName)
	return ok
}

// New creates a Provider from the descriptor table. For bedrock, apiKey carries
// the region and baseURL is ignored.
func New(providerName, apiKey, baseURL string) (Provider, error) {
	d, ok := lookup(providerName)
	if !ok {
		return nil, unsupportedProviderError(providerName)
	}
	r := Resolved{Name: providerName, APIKey: apiKey, BaseURL: baseURL}
	if d.auth == AuthRegion {
		r = Resolved{Name: providerName, Region: apiKey}
	}
	return d.construct(r)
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
