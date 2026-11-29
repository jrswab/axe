package provider_test

import (
	"context"
	"testing"

	"github.com/jrswab/axe/internal/config"
	"github.com/jrswab/axe/internal/provider"
)

type openConfigStub struct{}

func (openConfigStub) Send(context.Context, *provider.Request) (*provider.Response, error) {
	return &provider.Response{}, nil
}

// openConfigEnvVars are every env var GlobalConfig consults for the providers below.
var openConfigEnvVars = []string{
	"OLLAMA_API_KEY", "ANTHROPIC_API_KEY", "AXE_ANTHROPIC_BASE_URL",
	"AWS_REGION", "AWS_DEFAULT_REGION", "AXE_BEDROCK_REGION",
	"OPENROUTER_API_KEY", "AXE_OPENROUTER_REFERER", "AXE_OPENROUTER_TITLE", "AXE_OPENROUTER_CATEGORIES",
}

func TestOpen_EnvOverConfigWithGlobalConfig(t *testing.T) {
	apiKey := func(r provider.Resolved) string { return r.APIKey }
	baseURL := func(r provider.Resolved) string { return r.BaseURL }
	region := func(r provider.Resolved) string { return r.Region }
	referer := func(r provider.Resolved) string { return r.Referer }
	title := func(r provider.Resolved) string { return r.Title }
	categories := func(r provider.Resolved) string { return r.Categories }

	tests := []struct {
		name  string
		model string
		env   map[string]string
		cfg   map[string]config.ProviderConfig
		field func(provider.Resolved) string
		want  string
	}{
		// API key (ollama needs no key, so every step reaches the seam).
		{name: "key env wins", model: "ollama/m", env: map[string]string{"OLLAMA_API_KEY": "env-key"}, cfg: map[string]config.ProviderConfig{"ollama": {APIKey: "cfg-key"}}, field: apiKey, want: "env-key"},
		{name: "key empty env falls to config", model: "ollama/m", env: map[string]string{"OLLAMA_API_KEY": ""}, cfg: map[string]config.ProviderConfig{"ollama": {APIKey: "cfg-key"}}, field: apiKey, want: "cfg-key"},
		{name: "key config entry with empty field", model: "ollama/m", cfg: map[string]config.ProviderConfig{"ollama": {}}, field: apiKey, want: ""},
		{name: "key absent everywhere", model: "ollama/m", field: apiKey, want: ""},

		// Base URL.
		{name: "base URL env wins", model: "anthropic/m", env: map[string]string{"ANTHROPIC_API_KEY": "k", "AXE_ANTHROPIC_BASE_URL": "http://env"}, cfg: map[string]config.ProviderConfig{"anthropic": {BaseURL: "http://cfg"}}, field: baseURL, want: "http://env"},
		{name: "base URL empty env falls to config", model: "anthropic/m", env: map[string]string{"ANTHROPIC_API_KEY": "k"}, cfg: map[string]config.ProviderConfig{"anthropic": {BaseURL: "http://cfg"}}, field: baseURL, want: "http://cfg"},
		{name: "base URL config entry with empty field", model: "anthropic/m", env: map[string]string{"ANTHROPIC_API_KEY": "k"}, cfg: map[string]config.ProviderConfig{"anthropic": {}}, field: baseURL, want: ""},

		// Region: AWS_REGION > AWS_DEFAULT_REGION > AXE_BEDROCK_REGION > config.
		{name: "region AWS_REGION wins", model: "bedrock/m", env: map[string]string{"AWS_REGION": "us-east-1", "AWS_DEFAULT_REGION": "us-east-2", "AXE_BEDROCK_REGION": "us-west-1"}, cfg: map[string]config.ProviderConfig{"bedrock": {Region: "eu-west-1"}}, field: region, want: "us-east-1"},
		{name: "region AWS_DEFAULT_REGION next", model: "bedrock/m", env: map[string]string{"AWS_DEFAULT_REGION": "us-east-2", "AXE_BEDROCK_REGION": "us-west-1"}, cfg: map[string]config.ProviderConfig{"bedrock": {Region: "eu-west-1"}}, field: region, want: "us-east-2"},
		{name: "region AXE_BEDROCK_REGION next", model: "bedrock/m", env: map[string]string{"AXE_BEDROCK_REGION": "us-west-1"}, cfg: map[string]config.ProviderConfig{"bedrock": {Region: "eu-west-1"}}, field: region, want: "us-west-1"},
		{name: "region config last", model: "bedrock/m", cfg: map[string]config.ProviderConfig{"bedrock": {Region: "eu-west-1"}}, field: region, want: "eu-west-1"},

		// OpenRouter attribution.
		{name: "referer env wins", model: "openrouter/m", env: map[string]string{"OPENROUTER_API_KEY": "k", "AXE_OPENROUTER_REFERER": "https://env"}, cfg: map[string]config.ProviderConfig{"openrouter": {Referer: "https://cfg"}}, field: referer, want: "https://env"},
		{name: "referer empty env falls to config", model: "openrouter/m", env: map[string]string{"OPENROUTER_API_KEY": "k"}, cfg: map[string]config.ProviderConfig{"openrouter": {Referer: "https://cfg"}}, field: referer, want: "https://cfg"},
		{name: "referer absent", model: "openrouter/m", env: map[string]string{"OPENROUTER_API_KEY": "k"}, field: referer, want: ""},
		{name: "title env wins", model: "openrouter/m", env: map[string]string{"OPENROUTER_API_KEY": "k", "AXE_OPENROUTER_TITLE": "EnvTitle"}, cfg: map[string]config.ProviderConfig{"openrouter": {Title: "CfgTitle"}}, field: title, want: "EnvTitle"},
		{name: "title empty env falls to config", model: "openrouter/m", env: map[string]string{"OPENROUTER_API_KEY": "k"}, cfg: map[string]config.ProviderConfig{"openrouter": {Title: "CfgTitle"}}, field: title, want: "CfgTitle"},
		{name: "title absent", model: "openrouter/m", env: map[string]string{"OPENROUTER_API_KEY": "k"}, field: title, want: ""},
		{name: "categories env wins", model: "openrouter/m", env: map[string]string{"OPENROUTER_API_KEY": "k", "AXE_OPENROUTER_CATEGORIES": "env-cat"}, cfg: map[string]config.ProviderConfig{"openrouter": {Categories: "cfg-cat"}}, field: categories, want: "env-cat"},
		{name: "categories empty env falls to config", model: "openrouter/m", env: map[string]string{"OPENROUTER_API_KEY": "k"}, cfg: map[string]config.ProviderConfig{"openrouter": {Categories: "cfg-cat"}}, field: categories, want: "cfg-cat"},
		{name: "categories absent", model: "openrouter/m", env: map[string]string{"OPENROUTER_API_KEY": "k"}, field: categories, want: ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			for _, k := range openConfigEnvVars {
				t.Setenv(k, "")
			}
			for k, v := range tt.env {
				t.Setenv(k, v)
			}
			cfg := &config.GlobalConfig{Providers: tt.cfg}
			var got []provider.Resolved
			seam := func(r provider.Resolved) (provider.Provider, error) {
				got = append(got, r)
				return openConfigStub{}, nil
			}

			if _, _, err := provider.Open(provider.Setup{Model: tt.model, Settings: cfg, Construct: seam}); err != nil {
				t.Fatalf("Open(%q) error = %v, want nil", tt.model, err)
			}

			if len(got) != 1 {
				t.Fatalf("seam called %d times, want 1", len(got))
			}
			if v := tt.field(got[0]); v != tt.want {
				t.Errorf("resolved value = %q, want %q", v, tt.want)
			}
		})
	}
}
