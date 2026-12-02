package agentrun

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"sync"
	"testing"

	"github.com/jrswab/axe/internal/config"
	"github.com/jrswab/axe/internal/provider"
	"github.com/jrswab/axe/internal/tool"
)

// unsetEnv clears key for the test and restores it afterwards.
func unsetEnv(t *testing.T, key string) {
	t.Helper()
	t.Setenv(key, "")
	if err := os.Unsetenv(key); err != nil {
		t.Fatalf("unset %s: %v", key, err)
	}
}

// headerRecorder captures request headers seen by a mock provider server.
type headerRecorder struct {
	mu      sync.Mutex
	headers []http.Header
}

func (h *headerRecorder) record(r *http.Request) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.headers = append(h.headers, r.Header.Clone())
}

func (h *headerRecorder) first(t *testing.T) http.Header {
	t.Helper()
	h.mu.Lock()
	defer h.mu.Unlock()
	if len(h.headers) == 0 {
		t.Fatal("mock server received no request")
	}
	return h.headers[0]
}

func newAnthropicTextServer(t *testing.T, rec *headerRecorder) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rec.record(r)
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"id": "msg_1", "type": "message", "model": "claude-test", "role": "assistant",
			"content":     []map[string]any{{"type": "text", "text": "done"}},
			"stop_reason": "end_turn",
			"usage":       map[string]int{"input_tokens": 1, "output_tokens": 1},
		})
	}))
	t.Cleanup(srv.Close)
	return srv
}

func newOllamaTextServer(t *testing.T, rec *headerRecorder) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rec.record(r)
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"model":       "llama3",
			"message":     map[string]any{"role": "assistant", "content": "done"},
			"done":        true,
			"done_reason": "stop",
		})
	}))
	t.Cleanup(srv.Close)
	return srv
}

func newOpenRouterTextServer(t *testing.T, rec *headerRecorder) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rec.record(r)
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"id": "gen-1", "model": "openai/gpt-4o",
			"choices": []map[string]any{{
				"index":         0,
				"message":       map[string]any{"role": "assistant", "content": "done"},
				"finish_reason": "stop",
			}},
			"usage": map[string]int{"prompt_tokens": 1, "completion_tokens": 1},
		})
	}))
	t.Cleanup(srv.Close)
	return srv
}

// runHelper writes a sub-agent named "helper" with model and calls it once.
func runHelper(t *testing.T, model string, globalCfg *config.GlobalConfig) provider.ToolResult {
	t.Helper()
	agentsDir := setupToolTestAgentsDir(t)
	writeToolTestAgent(t, agentsDir, "helper", "name = \"helper\"\nmodel = \""+model+"\"\n")
	return CallAgent(context.Background(), provider.ToolCall{
		ID:        "call-1",
		Name:      tool.CallAgentToolName,
		Arguments: map[string]string{"agent": "helper", "task": "say hello"},
	}, Parent{
		AllowedAgents: []string{"helper"},
		MaxDepth:      3,
		GlobalConfig:  globalCfg,
	})
}

func TestExecuteCallAgent_ConfigFileFallback(t *testing.T) {
	tests := []struct {
		name    string
		env     *string // nil: unset
		wantKey string
	}{
		{name: "no env uses config key", env: nil, wantKey: "cfg-key"},
		{name: "env set wins over config", env: strPtr("env-key"), wantKey: "env-key"},
		{name: "env empty uses config key", env: strPtr(""), wantKey: "cfg-key"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			rec := &headerRecorder{}
			srv := newAnthropicTextServer(t, rec)
			unsetEnv(t, "AXE_ANTHROPIC_BASE_URL")
			if tc.env == nil {
				unsetEnv(t, "ANTHROPIC_API_KEY")
			} else {
				t.Setenv("ANTHROPIC_API_KEY", *tc.env)
			}
			globalCfg := &config.GlobalConfig{Providers: map[string]config.ProviderConfig{
				"anthropic": {APIKey: "cfg-key", BaseURL: srv.URL},
			}}

			result := runHelper(t, "anthropic/claude-test", globalCfg)

			if result.IsError {
				t.Fatalf("CallAgent() error = %s", result.Content)
			}
			if got := rec.first(t).Get("X-Api-Key"); got != tc.wantKey {
				t.Errorf("x-api-key = %q, want %q", got, tc.wantKey)
			}
		})
	}
}

func TestExecuteCallAgent_OllamaNoKey(t *testing.T) {
	tests := []struct {
		name      string
		globalCfg *config.GlobalConfig
	}{
		{name: "empty global config", globalCfg: &config.GlobalConfig{Providers: map[string]config.ProviderConfig{}}},
		{name: "nil global config", globalCfg: nil},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			rec := &headerRecorder{}
			srv := newOllamaTextServer(t, rec)
			unsetEnv(t, "OLLAMA_API_KEY")
			t.Setenv("AXE_OLLAMA_BASE_URL", srv.URL)

			result := runHelper(t, "ollama/llama3", tc.globalCfg)

			if result.IsError {
				t.Fatalf("CallAgent() error = %s", result.Content)
			}
			if result.Content != "done" {
				t.Errorf("Content = %q, want %q", result.Content, "done")
			}
			rec.first(t)
		})
	}
}

func TestExecuteCallAgent_NilGlobalConfigEnvOnly(t *testing.T) {
	t.Run("env key and base url succeed", func(t *testing.T) {
		rec := &headerRecorder{}
		srv := newAnthropicTextServer(t, rec)
		t.Setenv("ANTHROPIC_API_KEY", "env-key")
		t.Setenv("AXE_ANTHROPIC_BASE_URL", srv.URL)

		result := runHelper(t, "anthropic/claude-test", nil)

		if result.IsError {
			t.Fatalf("CallAgent() error = %s", result.Content)
		}
		if got := rec.first(t).Get("X-Api-Key"); got != "env-key" {
			t.Errorf("x-api-key = %q, want %q", got, "env-key")
		}
	})
	t.Run("no env gives missing key text", func(t *testing.T) {
		unsetEnv(t, "ANTHROPIC_API_KEY")
		unsetEnv(t, "AXE_ANTHROPIC_BASE_URL")

		result := runHelper(t, "anthropic/claude-test", nil)

		want := `Error: sub-agent "helper" failed (cause: config) - API key for provider "anthropic" is not configured (set ANTHROPIC_API_KEY or add to config.toml). Retrying will not succeed; proceed without this result.`
		if !result.IsError || result.Content != want {
			t.Errorf("result = {IsError: %v, Content: %q}, want {IsError: true, Content: %q}", result.IsError, result.Content, want)
		}
	})
}

func strPtr(s string) *string { return &s }

func TestExecuteCallAgent_OpenRouterAttribution(t *testing.T) {
	cfgEntry := config.ProviderConfig{APIKey: "or-key", Referer: "https://cfg.example", Title: "Cfg Title", Categories: "cfg-cat"}
	tests := []struct {
		name           string
		env            map[string]string
		wantReferer    string
		wantTitle      string
		wantCategories string
	}{
		{
			name:        "config only",
			wantReferer: "https://cfg.example", wantTitle: "Cfg Title", wantCategories: "cfg-cat",
		},
		{
			name: "env wins over config",
			env: map[string]string{
				"AXE_OPENROUTER_REFERER":    "https://env.example",
				"AXE_OPENROUTER_TITLE":      "Env Title",
				"AXE_OPENROUTER_CATEGORIES": "env-cat",
			},
			wantReferer: "https://env.example", wantTitle: "Env Title", wantCategories: "env-cat",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			rec := &headerRecorder{}
			srv := newOpenRouterTextServer(t, rec)
			for _, k := range []string{"OPENROUTER_API_KEY", "AXE_OPENROUTER_BASE_URL", "AXE_OPENROUTER_REFERER", "AXE_OPENROUTER_TITLE", "AXE_OPENROUTER_CATEGORIES"} {
				unsetEnv(t, k)
			}
			for k, v := range tc.env {
				t.Setenv(k, v)
			}
			entry := cfgEntry
			entry.BaseURL = srv.URL
			globalCfg := &config.GlobalConfig{Providers: map[string]config.ProviderConfig{"openrouter": entry}}

			result := runHelper(t, "openrouter/openai/gpt-4o", globalCfg)

			if result.IsError {
				t.Fatalf("CallAgent() error = %s", result.Content)
			}
			h := rec.first(t)
			if got := h.Get("HTTP-Referer"); got != tc.wantReferer {
				t.Errorf("HTTP-Referer = %q, want %q", got, tc.wantReferer)
			}
			if got := h.Get("X-OpenRouter-Title"); got != tc.wantTitle {
				t.Errorf("X-OpenRouter-Title = %q, want %q", got, tc.wantTitle)
			}
			if got := h.Get("X-OpenRouter-Categories"); got != tc.wantCategories {
				t.Errorf("X-OpenRouter-Categories = %q, want %q", got, tc.wantCategories)
			}
		})
	}
}

func TestExecuteCallAgent_SetupErrorText(t *testing.T) {
	const suffix = ". You may retry or proceed without this result."
	const configSuffix = ". Retrying will not succeed; proceed without this result."
	tests := []struct {
		name  string
		model string
		unset []string
		env   map[string]string
		want  string
	}{
		{
			name:  "MissingKeyText",
			model: "anthropic/claude-test",
			unset: []string{"ANTHROPIC_API_KEY", "AXE_ANTHROPIC_BASE_URL"},
			want:  `Error: sub-agent "helper" failed (cause: config) - API key for provider "anthropic" is not configured (set ANTHROPIC_API_KEY or add to config.toml)` + configSuffix,
		},
		{
			name:  "MissingRegionText",
			model: "bedrock/anthropic.claude-test",
			unset: []string{"AWS_REGION", "AWS_DEFAULT_REGION", "AXE_BEDROCK_REGION"},
			env:   map[string]string{"BEDROCK_API_KEY": "decoy-key"},
			want:  `Error: sub-agent "helper" failed (cause: config) - region for provider "bedrock" is not configured (set AWS_REGION or add to config.toml)` + configSuffix,
		},
		{
			name:  "UnknownProviderNoKey",
			model: "groq/llama-3",
			unset: []string{"GROQ_API_KEY"},
			want: `Error: sub-agent "helper" failed (cause: runtime) - failed to create provider for agent "helper": unsupported provider "groq": supported providers are ` +
				`anthropic, atlascloud, cheaperinference, litellm, openai, ollama, opencode, google, minimax, bedrock, openrouter, runcrate, edenai, standardcompute` + suffix,
		},
		{
			name:  "MalformedModelText",
			model: "/",
			want:  `Error: sub-agent "helper" failed (cause: config) - invalid model for agent "helper": invalid model format "/": empty provider` + configSuffix,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			for _, k := range tc.unset {
				unsetEnv(t, k)
			}
			for k, v := range tc.env {
				t.Setenv(k, v)
			}

			result := runHelper(t, tc.model, &config.GlobalConfig{})

			if !result.IsError || result.Content != tc.want {
				t.Errorf("result = {IsError: %v, Content: %q}\nwant {IsError: true, Content: %q}", result.IsError, result.Content, tc.want)
			}
		})
	}
}

// TestExecuteCallAgent_NestedRetry shows a sub-agent applies its own [retry]:
// omitted and explicit max_retries = 0 make one attempt; max_retries = 1
// retries a 429 once and succeeds.
func TestExecuteCallAgent_NestedRetry(t *testing.T) {
	tests := []struct {
		name         string
		retry        string
		wantRequests int
		wantError    bool
	}{
		{name: "retry omitted", retry: "", wantRequests: 1, wantError: true},
		{name: "max_retries 0", retry: "[retry]\nmax_retries = 0\n", wantRequests: 1, wantError: true},
		{name: "max_retries 1", retry: "[retry]\nmax_retries = 1\nbackoff = \"fixed\"\ninitial_delay_ms = 1\nmax_delay_ms = 1\n", wantRequests: 2, wantError: false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			rec := &headerRecorder{}
			ok := newAnthropicTextServer(t, rec)
			var mu sync.Mutex
			requests := 0
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				mu.Lock()
				requests++
				n := requests
				mu.Unlock()
				if n == 1 {
					w.Header().Set("Content-Type", "application/json")
					w.WriteHeader(http.StatusTooManyRequests)
					_, _ = w.Write([]byte(`{"type":"error","error":{"type":"rate_limit_error","message":"slow down"}}`))
					return
				}
				ok.Config.Handler.ServeHTTP(w, r)
			}))
			t.Cleanup(srv.Close)
			t.Setenv("ANTHROPIC_API_KEY", "env-key")
			t.Setenv("AXE_ANTHROPIC_BASE_URL", srv.URL)

			agentsDir := setupToolTestAgentsDir(t)
			writeToolTestAgent(t, agentsDir, "helper", "name = \"helper\"\nmodel = \"anthropic/claude-test\"\n"+tc.retry)
			result := CallAgent(context.Background(), provider.ToolCall{
				ID:        "call-1",
				Name:      tool.CallAgentToolName,
				Arguments: map[string]string{"agent": "helper", "task": "say hello"},
			}, Parent{AllowedAgents: []string{"helper"}, MaxDepth: 3})

			mu.Lock()
			got := requests
			mu.Unlock()
			if got != tc.wantRequests {
				t.Errorf("requests = %d, want %d", got, tc.wantRequests)
			}
			if result.IsError != tc.wantError {
				t.Errorf("IsError = %v, want %v (content %q)", result.IsError, tc.wantError, result.Content)
			}
			if !tc.wantError && result.Content != "done" {
				t.Errorf("Content = %q, want %q", result.Content, "done")
			}
		})
	}
}
