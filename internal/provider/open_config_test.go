package provider_test

import (
	"context"
	"errors"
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
	"OLLAMA_API_KEY", "AXE_OLLAMA_BASE_URL", "ANTHROPIC_API_KEY", "AXE_ANTHROPIC_BASE_URL",
	"AWS_REGION", "AWS_DEFAULT_REGION", "AXE_BEDROCK_REGION",
	"OPENROUTER_API_KEY", "AXE_OPENROUTER_BASE_URL", "AXE_OPENROUTER_REFERER", "AXE_OPENROUTER_TITLE", "AXE_OPENROUTER_CATEGORIES",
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

// TestOpen_NilGlobalConfigResolvesEnvOnly covers a typed-nil *config.GlobalConfig:
// env values still apply, config lookup is skipped, and nothing panics.
func TestOpen_NilGlobalConfigResolvesEnvOnly(t *testing.T) {
	var nilCfg *config.GlobalConfig

	tests := []struct {
		name  string
		model string
		env   map[string]string
		want  provider.Resolved
	}{
		{name: "key provider env only", model: "anthropic/m", env: map[string]string{"ANTHROPIC_API_KEY": "env-key", "AXE_ANTHROPIC_BASE_URL": "http://env"}, want: provider.Resolved{Name: "anthropic", APIKey: "env-key", BaseURL: "http://env"}},
		{name: "keyless provider nothing set", model: "ollama/m", want: provider.Resolved{Name: "ollama"}},
		{name: "region provider env only", model: "bedrock/m", env: map[string]string{"AXE_BEDROCK_REGION": "us-west-1"}, want: provider.Resolved{Name: "bedrock", Region: "us-west-1"}},
		{name: "openrouter attribution env only", model: "openrouter/m", env: map[string]string{"OPENROUTER_API_KEY": "k", "AXE_OPENROUTER_REFERER": "https://env", "AXE_OPENROUTER_TITLE": "T", "AXE_OPENROUTER_CATEGORIES": "c"}, want: provider.Resolved{Name: "openrouter", APIKey: "k", Referer: "https://env", Title: "T", Categories: "c"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			for _, k := range openConfigEnvVars {
				t.Setenv(k, "")
			}
			for k, v := range tt.env {
				t.Setenv(k, v)
			}
			var got []provider.Resolved
			seam := func(r provider.Resolved) (provider.Provider, error) {
				got = append(got, r)
				return openConfigStub{}, nil
			}

			if _, _, err := provider.Open(provider.Setup{Model: tt.model, Settings: nilCfg, Construct: seam}); err != nil {
				t.Fatalf("Open(%q) error = %v, want nil", tt.model, err)
			}
			if len(got) != 1 {
				t.Fatalf("seam called %d times, want 1", len(got))
			}
			if got[0] != tt.want {
				t.Errorf("resolved = %+v, want %+v", got[0], tt.want)
			}
		})
	}

	t.Run("missing key reports config error", func(t *testing.T) {
		for _, k := range openConfigEnvVars {
			t.Setenv(k, "")
		}
		_, _, err := provider.Open(provider.Setup{Model: "anthropic/m", Settings: nilCfg})
		var cfgErr *provider.SetupConfigError
		if !errors.As(err, &cfgErr) {
			t.Fatalf("Open error = %v, want *SetupConfigError", err)
		}
	})
}

// TestGlobalConfig_NilReceiverResolvers calls each Resolve* method on a nil
// *config.GlobalConfig: env applies and an unset env gives "".
func TestGlobalConfig_NilReceiverResolvers(t *testing.T) {
	var c *config.GlobalConfig
	tests := []struct {
		name    string
		resolve func(string) string
		envVar  string
	}{
		{name: "ResolveAPIKey", resolve: c.ResolveAPIKey, envVar: "OPENROUTER_API_KEY"},
		{name: "ResolveBaseURL", resolve: c.ResolveBaseURL, envVar: "AXE_OPENROUTER_BASE_URL"},
		{name: "ResolveRegion", resolve: c.ResolveRegion, envVar: "AXE_OPENROUTER_REGION"},
		{name: "ResolveReferer", resolve: c.ResolveReferer, envVar: "AXE_OPENROUTER_REFERER"},
		{name: "ResolveTitle", resolve: c.ResolveTitle, envVar: "AXE_OPENROUTER_TITLE"},
		{name: "ResolveCategories", resolve: c.ResolveCategories, envVar: "AXE_OPENROUTER_CATEGORIES"},
	}
	for _, tt := range tests {
		t.Run(tt.name+" unset", func(t *testing.T) {
			for _, k := range []string{"AWS_REGION", "AWS_DEFAULT_REGION", tt.envVar} {
				t.Setenv(k, "")
			}
			if got := tt.resolve("openrouter"); got != "" {
				t.Errorf("%s = %q, want empty", tt.name, got)
			}
		})
		t.Run(tt.name+" env set", func(t *testing.T) {
			for _, k := range []string{"AWS_REGION", "AWS_DEFAULT_REGION"} {
				t.Setenv(k, "")
			}
			t.Setenv(tt.envVar, "from-env")
			if got := tt.resolve("openrouter"); got != "from-env" {
				t.Errorf("%s = %q, want %q", tt.name, got, "from-env")
			}
		})
	}
}
