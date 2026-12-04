package provider

const defaultMorseBaseURL = "https://inference.trymorse.ai/v1"

// Morse is an OpenAI-compatible provider configured for Morse.
type Morse struct {
	*OpenAI
}

// NewMorse creates a Morse provider with an optional base URL override.
// @anchor:provider:configuration Require Morse credentials and select its compatible API endpoint.
func NewMorse(apiKey string, baseURL string) (*Morse, error) {
	if apiKey == "" {
		return nil, &ProviderError{
			Category: ErrCategoryAuth,
			Message:  "Morse API key is required; set MORSE_API_KEY",
		}
	}

	if baseURL == "" {
		baseURL = defaultMorseBaseURL
	}

	openAI, err := NewOpenAI(apiKey, WithOpenAIBaseURL(baseURL))
	if err != nil {
		return nil, err
	}

	return &Morse{OpenAI: openAI}, nil
}
