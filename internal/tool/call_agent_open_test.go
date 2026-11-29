package tool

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

// runHelper writes a sub-agent named "helper" with model and calls it once.
func runHelper(t *testing.T, model string, globalCfg *config.GlobalConfig) provider.ToolResult {
	t.Helper()
	agentsDir := setupToolTestAgentsDir(t)
	writeToolTestAgent(t, agentsDir, "helper", "name = \"helper\"\nmodel = \""+model+"\"\n")
	return ExecuteCallAgent(context.Background(), provider.ToolCall{
		ID:        "call-1",
		Name:      CallAgentToolName,
		Arguments: map[string]string{"agent": "helper", "task": "say hello"},
	}, ExecuteOptions{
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
				t.Fatalf("ExecuteCallAgent() error = %s", result.Content)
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
				t.Fatalf("ExecuteCallAgent() error = %s", result.Content)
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
			t.Fatalf("ExecuteCallAgent() error = %s", result.Content)
		}
		if got := rec.first(t).Get("X-Api-Key"); got != "env-key" {
			t.Errorf("x-api-key = %q, want %q", got, "env-key")
		}
	})
	t.Run("no env gives missing key text", func(t *testing.T) {
		unsetEnv(t, "ANTHROPIC_API_KEY")
		unsetEnv(t, "AXE_ANTHROPIC_BASE_URL")

		result := runHelper(t, "anthropic/claude-test", nil)

		want := `Error: sub-agent "helper" failed - API key for provider "anthropic" is not configured (set ANTHROPIC_API_KEY or add to config.toml). You may retry or proceed without this result.`
		if !result.IsError || result.Content != want {
			t.Errorf("result = {IsError: %v, Content: %q}, want {IsError: true, Content: %q}", result.IsError, result.Content, want)
		}
	})
}

func strPtr(s string) *string { return &s }
