package provider

const defaultAtlaraBaseURL = "https://api.atlara.ai/v1"

// Atlara is an OpenAI-compatible provider configured for Atlara.
type Atlara struct {
	*OpenAI
}

// NewAtlara creates an Atlara provider with an optional base URL override.
// @anchor:provider:configuration Require Atlara credentials and select its compatible API endpoint.
func NewAtlara(apiKey string, baseURL string) (*Atlara, error) {
	if apiKey == "" {
		return nil, &ProviderError{
			Category: ErrCategoryAuth,
			Message:  "Atlara API key is required; set ATLARA_API_KEY",
		}
	}

	if baseURL == "" {
		baseURL = defaultAtlaraBaseURL
	}

	openAI, err := NewOpenAI(apiKey, WithOpenAIBaseURL(baseURL))
	if err != nil {
		return nil, err
	}

	return &Atlara{OpenAI: openAI}, nil
}
