package provider

const defaultMartLLMBaseURL = "https://api.martllm.com/v1"

// MartLLM is an OpenAI-compatible provider configured for MartLLM.
type MartLLM struct {
	*OpenAI
}

// NewMartLLM creates a MartLLM provider, using its default endpoint when baseURL is empty.
// @anchor:provider:entry Configure the MartLLM endpoint and require its API key.
func NewMartLLM(apiKey string, baseURL string) (*MartLLM, error) {
	if apiKey == "" {
		return nil, &ProviderError{
			Category: ErrCategoryAuth,
			Message:  "MartLLM API key is required; set MARTLLM_API_KEY",
		}
	}

	if baseURL == "" {
		baseURL = defaultMartLLMBaseURL
	}

	openAI, err := NewOpenAI(apiKey, WithOpenAIBaseURL(baseURL))
	if err != nil {
		return nil, err
	}

	return &MartLLM{OpenAI: openAI}, nil
}
