package provider

const defaultImpactRelayBaseURL = "https://api.impact-relay.com/v1"

// ImpactRelay is an OpenAI-compatible provider configured for Impact Relay.
type ImpactRelay struct {
	*OpenAI
}

// NewImpactRelay creates an Impact Relay provider with an optional base URL override.
// @anchor:provider:configuration Require Impact Relay credentials and select its compatible API endpoint.
func NewImpactRelay(apiKey string, baseURL string) (*ImpactRelay, error) {
	if apiKey == "" {
		return nil, &ProviderError{
			Category: ErrCategoryAuth,
			Message:  "Impact Relay API key is required; set IMPACT_API_KEY",
		}
	}

	if baseURL == "" {
		baseURL = defaultImpactRelayBaseURL
	}

	openAI, err := NewOpenAI(apiKey, WithOpenAIBaseURL(baseURL))
	if err != nil {
		return nil, err
	}

	return &ImpactRelay{OpenAI: openAI}, nil
}
