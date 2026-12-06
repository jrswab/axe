package provider

import (
	"strings"
	"testing"
)

func TestNew_Anthropic(t *testing.T) {
	p, err := New("anthropic", "test-key", "")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if p == nil {
		t.Fatal("expected non-nil provider")
	}
}

func TestNew_LiteLLM(t *testing.T) {
	tests := []struct {
		name  string
		input string
		want  string
	}{
		{name: "default base URL", want: defaultLiteLLMBaseURL},
		{name: "proxy root", input: "http://litellm:4000", want: "http://litellm:4000/v1"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p, err := New("litellm", "sk-virtual", tt.input)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			liteLLM, ok := p.(*LiteLLM)
			if !ok {
				t.Fatalf("provider type = %T, want *LiteLLM", p)
			}
			if liteLLM.baseURL != tt.want {
				t.Errorf("baseURL = %q, want %q", liteLLM.baseURL, tt.want)
			}
		})
	}
}

func TestNew_AtlasCloud(t *testing.T) {
	tests := []struct {
		name  string
		input string
		want  string
	}{
		{name: "default base URL", want: defaultAtlasCloudBaseURL},
		{name: "custom base URL", input: "http://custom:8080", want: "http://custom:8080"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p, err := New("atlascloud", "test-key", tt.input)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			atlasCloud, ok := p.(*AtlasCloud)
			if !ok {
				t.Fatalf("provider type = %T, want *AtlasCloud", p)
			}
			if atlasCloud.baseURL != tt.want {
				t.Errorf("baseURL = %q, want %q", atlasCloud.baseURL, tt.want)
			}
		})
	}
}

func TestNew_CheaperInference(t *testing.T) {
	tests := []struct {
		name  string
		input string
		want  string
	}{
		{name: "default base URL", want: defaultCheaperInferenceBaseURL},
		{name: "custom base URL", input: "http://custom:8080", want: "http://custom:8080"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p, err := New("cheaperinference", "test-key", tt.input)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			cheaperInference, ok := p.(*CheaperInference)
			if !ok {
				t.Fatalf("provider type = %T, want *CheaperInference", p)
			}
			if cheaperInference.baseURL != tt.want {
				t.Errorf("baseURL = %q, want %q", cheaperInference.baseURL, tt.want)
			}
		})
	}
}

func TestNew_Morse(t *testing.T) {
	tests := []struct {
		name  string
		input string
		want  string
	}{
		{name: "default base URL", want: defaultMorseBaseURL},
		{name: "custom base URL", input: "http://custom:8080", want: "http://custom:8080"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p, err := New("morse", "test-key", tt.input)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			morse, ok := p.(*Morse)
			if !ok {
				t.Fatalf("provider type = %T, want *Morse", p)
			}
			if morse.baseURL != tt.want {
				t.Errorf("baseURL = %q, want %q", morse.baseURL, tt.want)
			}
		})
	}
}

func TestNew_ImpactRelay(t *testing.T) {
	tests := []struct {
		name  string
		input string
		want  string
	}{
		{name: "default base URL", want: defaultImpactRelayBaseURL},
		{name: "custom base URL", input: "http://custom:8080", want: "http://custom:8080"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p, err := New("impactrelay", "test-key", tt.input)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			impactRelay, ok := p.(*ImpactRelay)
			if !ok {
				t.Fatalf("provider type = %T, want *ImpactRelay", p)
			}
			if impactRelay.baseURL != tt.want {
				t.Errorf("baseURL = %q, want %q", impactRelay.baseURL, tt.want)
			}
		})
	}
}

func TestNew_Runcrate(t *testing.T) {
	tests := []struct {
		name  string
		input string
		want  string
	}{
		{name: "default base URL", want: defaultRuncrateBaseURL},
		{name: "custom base URL", input: "http://custom:8080", want: "http://custom:8080"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p, err := New("runcrate", "test-key", tt.input)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			runcrate, ok := p.(*Runcrate)
			if !ok {
				t.Fatalf("provider type = %T, want *Runcrate", p)
			}
			if runcrate.baseURL != tt.want {
				t.Errorf("baseURL = %q, want %q", runcrate.baseURL, tt.want)
			}
		})
	}
}

func TestNew_StandardCompute(t *testing.T) {
	tests := []struct {
		name  string
		input string
		want  string
	}{
		{name: "default base URL", want: defaultStandardComputeBaseURL},
		{name: "custom base URL", input: "http://custom:8080", want: "http://custom:8080"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p, err := New("standardcompute", "test-key", tt.input)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			standardCompute, ok := p.(*StandardCompute)
			if !ok {
				t.Fatalf("provider type = %T, want *StandardCompute", p)
			}
			if standardCompute.baseURL != tt.want {
				t.Errorf("baseURL = %q, want %q", standardCompute.baseURL, tt.want)
			}
		})
	}
}

func TestNew_LLMTR(t *testing.T) {
	tests := []struct {
		name  string
		input string
		want  string
	}{
		{name: "default base URL", want: defaultLLMTRBaseURL},
		{name: "custom base URL", input: "http://custom:8080", want: "http://custom:8080"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p, err := New("llmtr", "test-key", tt.input)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			llmtr, ok := p.(*LLMTR)
			if !ok {
				t.Fatalf("provider type = %T, want *LLMTR", p)
			}
			if llmtr.baseURL != tt.want {
				t.Errorf("baseURL = %q, want %q", llmtr.baseURL, tt.want)
			}
		})
	}
}

func TestNew_Bedrock(t *testing.T) {
	t.Setenv("AWS_ACCESS_KEY_ID", "AKID")
	t.Setenv("AWS_SECRET_ACCESS_KEY", "SECRET")
	p, err := New("bedrock", "us-east-1", "")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if p == nil {
		t.Fatal("expected non-nil provider")
	}
}

func TestNew_OpenAI(t *testing.T) {
	p, err := New("openai", "test-key", "")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if p == nil {
		t.Fatal("expected non-nil provider")
	}
}

func TestNew_Ollama(t *testing.T) {
	p, err := New("ollama", "", "")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if p == nil {
		t.Fatal("expected non-nil provider")
	}
}

func TestNew_OllamaIgnoresAPIKey(t *testing.T) {
	_, err := New("ollama", "ignored-key", "")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestNew_WithBaseURL(t *testing.T) {
	_, err := New("openai", "test-key", "http://custom:8080")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestNew_UnsupportedProvider(t *testing.T) {
	_, err := New("groq", "key", "")
	if err == nil {
		t.Fatal("expected error for unsupported provider")
	}
	if !strings.Contains(err.Error(), `unsupported provider "groq"`) {
		t.Errorf("expected error to mention 'unsupported provider \"groq\"', got %q", err.Error())
	}
	if !strings.Contains(err.Error(), "anthropic, atlascloud, cheaperinference, litellm, openai, ollama, opencode, google, minimax, bedrock, openrouter, runcrate, edenai, standardcompute, llmtr, morse, impactrelay") {
		t.Errorf("expected error to list supported providers, got %q", err.Error())
	}
}

func TestNew_EmptyProviderName(t *testing.T) {
	_, err := New("", "key", "")
	if err == nil {
		t.Fatal("expected error for empty provider name")
	}
	if !strings.Contains(err.Error(), `unsupported provider ""`) {
		t.Errorf("expected error message about empty provider, got %q", err.Error())
	}
}

func TestNew_CaseSensitive(t *testing.T) {
	_, err := New("Anthropic", "key", "")
	if err == nil {
		t.Fatal("expected error for mixed-case provider name")
	}
}

func TestNew_MissingAPIKeyAnthropic(t *testing.T) {
	_, err := New("anthropic", "", "")
	if err == nil {
		t.Fatal("expected error for missing API key")
	}
	if !strings.Contains(err.Error(), "API key is required") {
		t.Errorf("expected 'API key is required', got %q", err.Error())
	}
}

func TestNew_MissingAPIKeyOpenAI(t *testing.T) {
	_, err := New("openai", "", "")
	if err == nil {
		t.Fatal("expected error for missing API key")
	}
	if !strings.Contains(err.Error(), "API key is required") {
		t.Errorf("expected 'API key is required', got %q", err.Error())
	}
}

func TestSupported_KnownProviders(t *testing.T) {
	for _, name := range []string{"anthropic", "atlascloud", "cheaperinference", "litellm", "openai", "ollama", "google", "minimax", "bedrock", "openrouter", "opencode", "runcrate", "edenai", "standardcompute", "llmtr", "morse", "impactrelay"} {
		if !Supported(name) {
			t.Errorf("expected %q to be supported", name)
		}
	}
}

func TestSupported_UnknownProvider(t *testing.T) {
	if Supported("groq") {
		t.Error("expected 'groq' to not be supported")
	}
	if Supported("") {
		t.Error("expected empty string to not be supported")
	}
	if Supported("Anthropic") {
		t.Error("expected 'Anthropic' (mixed case) to not be supported")
	}
}

func TestNew_OpenRouter(t *testing.T) {
	p, err := New("openrouter", "test-key", "")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if p == nil {
		t.Fatal("expected non-nil provider")
	}
}

func TestNew_OpenRouterWithBaseURL(t *testing.T) {
	p, err := New("openrouter", "test-key", "http://custom:8080")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if p == nil {
		t.Fatal("expected non-nil provider")
	}
}

func TestNew_OpenRouterMissingAPIKey(t *testing.T) {
	_, err := New("openrouter", "", "")
	if err == nil {
		t.Fatal("expected error for missing API key")
	}
	if !strings.Contains(err.Error(), "API key is required") {
		t.Errorf("expected 'API key is required', got %q", err.Error())
	}
}

func TestSupported_OpenRouter(t *testing.T) {
	if !Supported("openrouter") {
		t.Error("expected 'openrouter' to be supported")
	}
}

func TestNew_OpenCode(t *testing.T) {
	p, err := New("opencode", "test-key", "")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if p == nil {
		t.Fatal("expected non-nil provider")
	}
}

func TestNew_OpenCodeWithBaseURL(t *testing.T) {
	p, err := New("opencode", "test-key", "http://custom:8080")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if p == nil {
		t.Fatal("expected non-nil provider")
	}
}

func TestNew_OpenCodeMissingAPIKey(t *testing.T) {
	_, err := New("opencode", "", "")
	if err == nil {
		t.Fatal("expected error for missing API key")
	}
	if !strings.Contains(err.Error(), "API key is required") {
		t.Errorf("expected 'API key is required', got %q", err.Error())
	}
}

func TestSupported_OpenCode(t *testing.T) {
	if !Supported("opencode") {
		t.Error("expected 'opencode' to be supported")
	}
}

func TestNew_UnsupportedProvider_ErrorMessage(t *testing.T) {
	_, err := New("groq", "key", "")
	if err == nil {
		t.Fatal("expected error for unsupported provider")
	}
	for _, name := range []string{"anthropic", "atlascloud", "cheaperinference", "litellm", "openai", "ollama", "opencode", "google", "minimax", "bedrock", "openrouter", "runcrate", "edenai", "standardcompute", "llmtr", "morse", "impactrelay"} {
		if !strings.Contains(err.Error(), name) {
			t.Errorf("expected error to mention %q, got %q", name, err.Error())
		}
	}
}

func TestNew_Google(t *testing.T) {
	p, err := New("google", "test-key", "")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if p == nil {
		t.Fatal("expected non-nil provider")
	}
}

func TestNew_GoogleWithBaseURL(t *testing.T) {
	p, err := New("google", "test-key", "http://custom:8080")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if p == nil {
		t.Fatal("expected non-nil provider")
	}
}

func TestNew_GoogleMissingAPIKey(t *testing.T) {
	_, err := New("google", "", "")
	if err == nil {
		t.Fatal("expected error for missing API key")
	}
	if !strings.Contains(err.Error(), "API key is required") {
		t.Errorf("expected 'API key is required', got %q", err.Error())
	}
}

func TestSupported_Google(t *testing.T) {
	if !Supported("google") {
		t.Error("expected 'google' to be supported")
	}
}

func TestNew_MiniMax(t *testing.T) {
	p, err := New("minimax", "test-key", "")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if p == nil {
		t.Fatal("expected non-nil provider")
	}
}

func TestNew_MiniMaxWithBaseURL(t *testing.T) {
	p, err := New("minimax", "test-key", "http://custom:8080")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if p == nil {
		t.Fatal("expected non-nil provider")
	}
}

func TestNew_MiniMaxMissingAPIKey(t *testing.T) {
	_, err := New("minimax", "", "")
	if err == nil {
		t.Fatal("expected error for missing API key")
	}
	if !strings.Contains(err.Error(), "API key is required") {
		t.Errorf("expected 'API key is required', got %q", err.Error())
	}
}

func TestSupported_MiniMax(t *testing.T) {
	if !Supported("minimax") {
		t.Error("expected 'minimax' to be supported")
	}
}

func TestNew_EdenAI(t *testing.T) {
	tests := []struct {
		name  string
		input string
		want  string
	}{
		{name: "default base URL", want: defaultEdenAIBaseURL},
		{name: "custom base URL", input: "http://localhost:8080", want: "http://localhost:8080"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p, err := New("edenai", "test-key", tt.input)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			edenAI, ok := p.(*EdenAI)
			if !ok {
				t.Fatalf("provider type = %T, want *EdenAI", p)
			}
			if edenAI.baseURL != tt.want {
				t.Errorf("baseURL = %q, want %q", edenAI.baseURL, tt.want)
			}
		})
	}
}

func TestNew_EdenAIMissingAPIKey(t *testing.T) {
	_, err := New("edenai", "", "")
	if err == nil {
		t.Fatal("expected error for missing API key")
	}
	if !strings.Contains(err.Error(), "API key is required") {
		t.Errorf("expected 'API key is required', got %q", err.Error())
	}
}

func TestSupported_EdenAI(t *testing.T) {
	if !Supported("edenai") {
		t.Error("expected 'edenai' to be supported")
	}
}
