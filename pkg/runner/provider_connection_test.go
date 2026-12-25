package runner

import (
	"context"
	"testing"

	"github.com/jrswab/axe/internal/provider"
)

// TestRun_ProviderConnectionThroughHook checks that every provider, OpenRouter
// included, reaches the injected hook with its resolved settings, and that
// connection errors keep their Agent Run error type and text.
func TestRun_ProviderConnectionThroughHook(t *testing.T) {
	tests := []struct {
		name       string
		configTOML string
		model      string
		env        map[string]string
		want       *provider.Settings // nil: the hook must not be called
		wantConfig bool
		wantErr    string
	}{
		{
			name:       "openrouter attribution resolves through the hook",
			configTOML: "[providers.openrouter]\napi_key = \"toml-key\"\nreferer = \"https://toml.example\"\ntitle = \"TomlTitle\"\ncategories = \"toml-cat\"\n",
			model:      "openrouter/openai/gpt-4o",
			env:        map[string]string{"OPENROUTER_API_KEY": "", "AXE_OPENROUTER_BASE_URL": "", "AXE_OPENROUTER_REFERER": "", "AXE_OPENROUTER_TITLE": "EnvTitle", "AXE_OPENROUTER_CATEGORIES": ""},
			want: &provider.Settings{Provider: "openrouter", Model: "openai/gpt-4o", APIKey: "toml-key",
				Attribution: provider.Attribution{Referer: "https://toml.example", Title: "EnvTitle", Categories: "toml-cat"}},
		},
		{
			name:       "missing api key is a config error",
			model:      "openrouter/openai/gpt-4o",
			env:        map[string]string{"OPENROUTER_API_KEY": ""},
			wantConfig: true,
			wantErr:    `API key for provider "openrouter" is not configured (set OPENROUTER_API_KEY or add to config.toml)`,
		},
		{
			name:    "unknown provider is a runtime error",
			model:   "groq/llama",
			wantErr: `failed to create provider: unsupported provider "groq": supported providers are anthropic, atlascloud, cheaperinference, litellm, openai, ollama, opencode, google, minimax, bedrock, openrouter, runcrate, edenai, standardcompute, llmtr, morse, trustedrouter`,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			setupTestEnv(t, tt.configTOML, "test-agent", "name = \"test-agent\"\nmodel = \""+tt.model+"\"\n")
			for k, v := range tt.env {
				t.Setenv(k, v)
			}
			var got *provider.Settings
			newProvider := func(s provider.Settings) (provider.Provider, error) {
				got = &s
				return &capturingProvider{}, nil
			}

			stdout, stderr := newMockStdoutStderr()
			_, err := run(context.Background(), Options{AgentName: "test-agent", Prompt: "hi", Stdout: stdout, Stderr: stderr}, newProvider)

			if tt.wantErr != "" {
				if tt.wantConfig && !IsConfigError(err) {
					t.Fatalf("expected ConfigError, got %T: %v", err, err)
				}
				if !tt.wantConfig && !IsRuntimeError(err) {
					t.Fatalf("expected RuntimeError, got %T: %v", err, err)
				}
				if err.Error() != tt.wantErr {
					t.Errorf("error = %q, want %q", err.Error(), tt.wantErr)
				}
			} else if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			switch {
			case tt.want == nil && got != nil:
				t.Errorf("hook called with %+v, want no call", *got)
			case tt.want != nil && got == nil:
				t.Fatal("hook not called")
			case tt.want != nil && *got != *tt.want:
				t.Errorf("hook settings = %+v, want %+v", *got, *tt.want)
			}
		})
	}
}
