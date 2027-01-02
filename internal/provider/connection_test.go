package provider

import (
	"errors"
	"testing"

	"github.com/jrswab/axe/internal/config"
)

// envMap returns an injected env lookup backed by m.
func envMap(m map[string]string) func(string) string {
	return func(k string) string { return m[k] }
}

func TestProviderTable(t *testing.T) {
	// wantKeyEnv is the canonical API key env var of every key-taking row,
	// unchanged from the former config.knownAPIKeyEnvVars.
	wantKeyEnv := map[string]string{
		"anthropic":        "ANTHROPIC_API_KEY",
		"atlascloud":       "ATLASCLOUD_API_KEY",
		"cheaperinference": "CHEAPER_INFERENCE_API_KEY",
		"litellm":          "LITELLM_API_KEY",
		"openai":           "OPENAI_API_KEY",
		"opencode":         "OPENCODE_API_KEY",
		"google":           "GEMINI_API_KEY",
		"minimax":          "MINIMAX_API_KEY",
		"openrouter":       "OPENROUTER_API_KEY",
		"edenai":           "EDENAI_API_KEY",
		"runcrate":         "RUNCRATE_API_KEY",
		"standardcompute":  "STANDARDCOMPUTE_API_KEY",
		"infron":           "INFRON_API_KEY",
		"morse":            "MORSE_API_KEY",
		"llmtr":            "LLMTR_API_KEY",
	}
	keyless := map[string]bool{"ollama": true, "bedrock": true}

	if got, want := len(providerTable), len(wantKeyEnv)+len(keyless); got != want {
		t.Fatalf("provider table has %d rows, want %d", got, want)
	}
	for _, row := range providerTable {
		t.Run(row.name, func(t *testing.T) {
			if _, err := lookupProvider(row.name); err != nil {
				t.Fatalf("lookupProvider(%q) error: %v", row.name, err)
			}
			if row.keyEnv != wantKeyEnv[row.name] {
				t.Errorf("keyEnv = %q, want %q", row.keyEnv, wantKeyEnv[row.name])
			}
			if row.keyRequired == keyless[row.name] {
				t.Errorf("keyRequired = %t, want %t", row.keyRequired, !keyless[row.name])
			}
			if row.defaultURL == "" && row.name != "bedrock" {
				t.Errorf("defaultURL is empty")
			}
		})
	}

	for _, name := range []string{"groq", "", "Anthropic"} {
		if _, err := lookupProvider(name); err == nil {
			t.Errorf("lookupProvider(%q) succeeded, want unsupported provider", name)
		}
	}
}

func TestResolve(t *testing.T) {
	tests := []struct {
		name      string
		model     string
		entry     config.ProviderConfig
		env       map[string]string
		overrides Overrides
		want      Settings
		wantKind  ErrorKind
		wantErr   string
	}{
		// API key: Options > env > config.toml.
		{
			name:      "api key override wins over env and toml",
			model:     "anthropic/claude",
			entry:     config.ProviderConfig{APIKey: "toml-key"},
			env:       map[string]string{"ANTHROPIC_API_KEY": "env-key"},
			overrides: Overrides{APIKey: "override-key"},
			want:      Settings{Provider: "anthropic", Model: "claude", APIKey: "override-key"},
		},
		{
			name:  "api key env wins over toml",
			model: "anthropic/claude",
			entry: config.ProviderConfig{APIKey: "toml-key"},
			env:   map[string]string{"ANTHROPIC_API_KEY": "env-key"},
			want:  Settings{Provider: "anthropic", Model: "claude", APIKey: "env-key"},
		},
		{
			name:  "api key empty env falls back to toml",
			model: "openai/gpt",
			entry: config.ProviderConfig{APIKey: "toml-key"},
			env:   map[string]string{"OPENAI_API_KEY": ""},
			want:  Settings{Provider: "openai", Model: "gpt", APIKey: "toml-key"},
		},
		{
			name:  "api key from canonical env var with a different name",
			model: "google/gemini",
			env:   map[string]string{"GEMINI_API_KEY": "gemini-key", "GOOGLE_API_KEY": "wrong"},
			want:  Settings{Provider: "google", Model: "gemini", APIKey: "gemini-key"},
		},
		{
			name:  "infron keeps the upstream prefix and uses its own key",
			model: "infron/openai/gpt-4.1-mini",
			env:   map[string]string{"INFRON_API_KEY": "infron-key", "OPENAI_API_KEY": "wrong"},
			want:  Settings{Provider: "infron", Model: "openai/gpt-4.1-mini", APIKey: "infron-key"},
		},
		{
			name:     "missing api key is a config error naming the env var",
			model:    "cheaperinference/m",
			wantKind: KindConfig,
			wantErr:  `API key for provider "cheaperinference" is not configured (set CHEAPER_INFERENCE_API_KEY or add to config.toml)`,
		},
		{
			name:  "ollama needs no api key",
			model: "ollama/llama3",
			want:  Settings{Provider: "ollama", Model: "llama3"},
		},
		// Base URL: Options > AXE_<PROVIDER>_BASE_URL > config.toml.
		{
			name:      "base url override wins over env and toml",
			model:     "openai/gpt",
			entry:     config.ProviderConfig{APIKey: "k", BaseURL: "http://toml"},
			env:       map[string]string{"AXE_OPENAI_BASE_URL": "http://env"},
			overrides: Overrides{BaseURL: "http://override"},
			want:      Settings{Provider: "openai", Model: "gpt", APIKey: "k", BaseURL: "http://override"},
		},
		{
			name:  "base url env wins over toml",
			model: "openai/gpt",
			entry: config.ProviderConfig{APIKey: "k", BaseURL: "http://toml"},
			env:   map[string]string{"AXE_OPENAI_BASE_URL": "http://env"},
			want:  Settings{Provider: "openai", Model: "gpt", APIKey: "k", BaseURL: "http://env"},
		},
		{
			name:  "base url falls back to toml",
			model: "ollama/llama3",
			entry: config.ProviderConfig{BaseURL: "http://toml"},
			want:  Settings{Provider: "ollama", Model: "llama3", BaseURL: "http://toml"},
		},
		// Bedrock region: AWS_REGION > AWS_DEFAULT_REGION > AXE_BEDROCK_REGION > config.toml.
		{
			name:  "bedrock AWS_REGION wins",
			model: "bedrock/claude",
			entry: config.ProviderConfig{Region: "toml-region"},
			env:   map[string]string{"AWS_REGION": "us-west-2", "AWS_DEFAULT_REGION": "us-east-1", "AXE_BEDROCK_REGION": "ap-northeast-1"},
			want:  Settings{Provider: "bedrock", Model: "claude", Region: "us-west-2"},
		},
		{
			name:  "bedrock AWS_DEFAULT_REGION wins over AXE_BEDROCK_REGION",
			model: "bedrock/claude",
			entry: config.ProviderConfig{Region: "toml-region"},
			env:   map[string]string{"AWS_DEFAULT_REGION": "us-east-1", "AXE_BEDROCK_REGION": "ap-northeast-1"},
			want:  Settings{Provider: "bedrock", Model: "claude", Region: "us-east-1"},
		},
		{
			name:  "bedrock AXE_BEDROCK_REGION wins over toml",
			model: "bedrock/claude",
			entry: config.ProviderConfig{Region: "toml-region"},
			env:   map[string]string{"AXE_BEDROCK_REGION": "ap-northeast-1"},
			want:  Settings{Provider: "bedrock", Model: "claude", Region: "ap-northeast-1"},
		},
		{
			name:  "bedrock region falls back to toml",
			model: "bedrock/claude",
			entry: config.ProviderConfig{Region: "eu-central-1"},
			want:  Settings{Provider: "bedrock", Model: "claude", Region: "eu-central-1"},
		},
		{
			name:      "bedrock ignores api key and base url from every source",
			model:     "bedrock/claude",
			entry:     config.ProviderConfig{Region: "eu-central-1", APIKey: "toml-key", BaseURL: "http://toml"},
			env:       map[string]string{"BEDROCK_API_KEY": "env-key", "AXE_BEDROCK_BASE_URL": "http://env"},
			overrides: Overrides{APIKey: "override-key", BaseURL: "http://override"},
			want:      Settings{Provider: "bedrock", Model: "claude", Region: "eu-central-1"},
		},
		{
			name:      "bedrock missing region is a config error",
			model:     "bedrock/claude",
			overrides: Overrides{APIKey: "override-key"},
			wantKind:  KindConfig,
			wantErr:   `region for provider "bedrock" is not configured (set AWS_REGION or add to config.toml)`,
		},
		// OpenRouter attribution: AXE_OPENROUTER_* > config.toml.
		{
			name:  "openrouter attribution env wins over toml",
			model: "openrouter/openai/gpt-4o",
			entry: config.ProviderConfig{APIKey: "k", Referer: "https://toml.example", Title: "TomlTitle", Categories: "toml-cat"},
			env:   map[string]string{"AXE_OPENROUTER_REFERER": "https://env.example", "AXE_OPENROUTER_TITLE": "EnvTitle", "AXE_OPENROUTER_CATEGORIES": "env-cat"},
			want: Settings{Provider: "openrouter", Model: "openai/gpt-4o", APIKey: "k",
				Attribution: Attribution{Referer: "https://env.example", Title: "EnvTitle", Categories: "env-cat"}},
		},
		{
			name:  "openrouter attribution falls back to toml",
			model: "openrouter/openai/gpt-4o",
			entry: config.ProviderConfig{APIKey: "k", Referer: "https://toml.example", Title: "TomlTitle", Categories: "toml-cat"},
			want: Settings{Provider: "openrouter", Model: "openai/gpt-4o", APIKey: "k",
				Attribution: Attribution{Referer: "https://toml.example", Title: "TomlTitle", Categories: "toml-cat"}},
		},
		{
			name:  "attribution is resolved only for openrouter",
			model: "openai/gpt",
			entry: config.ProviderConfig{APIKey: "k", Referer: "https://toml.example"},
			env:   map[string]string{"AXE_OPENAI_REFERER": "https://env.example"},
			want:  Settings{Provider: "openai", Model: "gpt", APIKey: "k"},
		},
		{
			name:  "multi-word provider reads its key and base url env vars",
			model: "cheaperinference/m",
			entry: config.ProviderConfig{APIKey: "toml-key", BaseURL: "http://toml"},
			env:   map[string]string{"CHEAPER_INFERENCE_API_KEY": "env-key", "AXE_CHEAPERINFERENCE_BASE_URL": "http://env"},
			want:  Settings{Provider: "cheaperinference", Model: "m", APIKey: "env-key", BaseURL: "http://env"},
		},
		// Errors.
		{
			name:     "unknown provider is a runtime error",
			model:    "groq/llama",
			entry:    config.ProviderConfig{APIKey: "k"},
			wantKind: KindRuntime,
			wantErr:  `unsupported provider "groq": supported providers are anthropic, atlascloud, cheaperinference, litellm, openai, ollama, opencode, google, minimax, bedrock, openrouter, runcrate, edenai, standardcompute, llmtr, morse, infron`,
		},
		{
			name:     "empty provider is a config error",
			model:    "/model",
			wantKind: KindConfig,
			wantErr:  `invalid model format "/model": empty provider`,
		},
		{
			name:     "empty model name is a config error",
			model:    "provider/",
			wantKind: KindConfig,
			wantErr:  `invalid model format "provider/": empty model name`,
		},
		{
			name:     "invalid model is a config error",
			model:    "no-slash",
			wantKind: KindConfig,
			wantErr:  `invalid model format "no-slash": expected provider/model-name`,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := Resolve(tt.model, tt.entry, envMap(tt.env), tt.overrides)
			if tt.wantErr != "" {
				var connErr *ConnectionError
				if !errors.As(err, &connErr) {
					t.Fatalf("error = %T %v, want *ConnectionError", err, err)
				}
				if connErr.Kind != tt.wantKind {
					t.Errorf("kind = %d, want %d", connErr.Kind, tt.wantKind)
				}
				if err.Error() != tt.wantErr {
					t.Errorf("error = %q, want %q", err.Error(), tt.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if got != tt.want {
				t.Errorf("settings = %+v, want %+v", got, tt.want)
			}
		})
	}
}

func TestConnect(t *testing.T) {
	t.Run("openrouter attribution and base url", func(t *testing.T) {
		p, err := Connect(Settings{Provider: "openrouter", Model: "m", APIKey: "k", BaseURL: "http://custom",
			Attribution: Attribution{Referer: "https://r.example", Title: "T", Categories: "c"}})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		or, ok := p.(*OpenRouter)
		if !ok {
			t.Fatalf("provider type = %T, want *OpenRouter", p)
		}
		if or.baseURL != "http://custom" || or.referer != "https://r.example" || or.title != "T" || or.categories != "c" {
			t.Errorf("openrouter = baseURL %q referer %q title %q categories %q", or.baseURL, or.referer, or.title, or.categories)
		}
	})

	t.Run("default base url", func(t *testing.T) {
		p, err := Connect(Settings{Provider: "openai", APIKey: "k"})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if got := p.(*OpenAI).baseURL; got != defaultOpenAIBaseURL {
			t.Errorf("baseURL = %q, want %q", got, defaultOpenAIBaseURL)
		}
	})

	t.Run("bedrock region", func(t *testing.T) {
		t.Setenv("AWS_ACCESS_KEY_ID", "AKID")
		t.Setenv("AWS_SECRET_ACCESS_KEY", "SECRET")
		p, err := Connect(Settings{Provider: "bedrock", Region: "us-east-1"})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if got := p.(*Bedrock).region; got != "us-east-1" {
			t.Errorf("region = %q, want us-east-1", got)
		}
	})

	errTests := []struct {
		name    string
		s       Settings
		wantErr string
	}{
		{name: "unknown provider", s: Settings{Provider: "groq", APIKey: "k"}, wantErr: `unsupported provider "groq": supported providers are anthropic, atlascloud, cheaperinference, litellm, openai, ollama, opencode, google, minimax, bedrock, openrouter, runcrate, edenai, standardcompute, llmtr, morse, infron`},
		{name: "constructor error", s: Settings{Provider: "morse"}, wantErr: "auth: Morse API key is required; set MORSE_API_KEY"},
	}
	for _, tt := range errTests {
		t.Run(tt.name, func(t *testing.T) {
			p, err := Connect(tt.s)
			if p != nil {
				t.Errorf("provider = %T, want nil", p)
			}
			var connErr *ConnectionError
			if !errors.As(err, &connErr) || connErr.Kind != KindRuntime {
				t.Fatalf("error = %T %v, want KindRuntime *ConnectionError", err, err)
			}
			if err.Error() != tt.wantErr {
				t.Errorf("error = %q, want %q", err.Error(), tt.wantErr)
			}
		})
	}
}

// TestConnect_DefaultBaseURL checks that Connect, given no base URL, builds
// each provider with the same base URL its constructor uses when given none,
// or, for the OpenAI-compatible gateway rows that have no constructor of
// their own, with the gateway's literal endpoint. A wrong default cannot send
// a key to another host.
func TestConnect_DefaultBaseURL(t *testing.T) {
	const key = "k"
	ctorDefault := map[string]func() (Provider, error){
		"anthropic":  func() (Provider, error) { return NewAnthropic(key) },
		"litellm":    func() (Provider, error) { return NewLiteLLM(key, "") },
		"openai":     func() (Provider, error) { return NewOpenAI(key) },
		"ollama":     func() (Provider, error) { return NewOllama() },
		"opencode":   func() (Provider, error) { return NewOpenCode(key) },
		"google":     func() (Provider, error) { return NewGemini(key) },
		"minimax":    func() (Provider, error) { return NewMiniMax(key) },
		"openrouter": func() (Provider, error) { return NewOpenRouter(key) },
		"edenai":     func() (Provider, error) { return NewEdenAI(key, "") },
	}
	// These literals deliberately duplicate TestGatewayRows: an independent
	// check of the gateway rows' default URLs.
	gatewayDefault := map[string]string{
		"atlascloud":       "https://api.atlascloud.ai/v1",
		"cheaperinference": "https://api.cheaperinference.com/v1",
		"runcrate":         "https://api.runcrate.ai/v1",
		"standardcompute":  "https://api.stdcmpt.com/v1",
		"llmtr":            "https://llmtr.com/v1",
		"infron":           "https://llm.onerouter.pro/v1",
		"morse":            "https://inference.trymorse.ai/v1",
	}

	for _, row := range providerTable {
		if row.name == "bedrock" {
			continue
		}
		t.Run(row.name, func(t *testing.T) {
			want, isGateway := gatewayDefault[row.name]
			if !isGateway {
				ctor, ok := ctorDefault[row.name]
				if !ok {
					t.Fatalf("no constructor default registered for %q", row.name)
				}
				p, err := ctor()
				if err != nil {
					t.Fatalf("constructor error: %v", err)
				}
				want = baseURLOf(t, p)
			}
			got, err := Connect(Settings{Provider: row.name, APIKey: key})
			if err != nil {
				t.Fatalf("Connect error: %v", err)
			}
			if g := baseURLOf(t, got); g != want {
				t.Errorf("base URL = %q, want default %q", g, want)
			}
		})
	}
}

// baseURLOf returns the base URL a built provider sends requests to.
func baseURLOf(t *testing.T, p Provider) string {
	t.Helper()
	switch v := p.(type) {
	case *Anthropic:
		return v.baseURL
	case *OpenAI:
		return v.baseURL
	case *LiteLLM:
		return v.baseURL
	case *EdenAI:
		return v.baseURL
	case *Ollama:
		return v.baseURL
	case *OpenCode:
		return v.baseURL
	case *Gemini:
		return v.baseURL
	case *OpenRouter:
		return v.baseURL
	default:
		t.Fatalf("unhandled provider type %T", p)
		return ""
	}
}
