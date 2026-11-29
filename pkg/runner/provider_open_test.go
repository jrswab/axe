package runner

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/jrswab/axe/internal/provider"
)

const openRouterAttributionConfig = `[providers.openrouter]
api_key = "or-config-key"
referer = "https://config.example"
title = "Config Title"
categories = "config-cat"
`

// setAttributionEnv sets the three AXE_OPENROUTER_* attribution variables.
func setAttributionEnv(t *testing.T, referer, title, categories string) {
	t.Helper()
	t.Setenv("AXE_OPENROUTER_REFERER", referer)
	t.Setenv("AXE_OPENROUTER_TITLE", title)
	t.Setenv("AXE_OPENROUTER_CATEGORIES", categories)
}

func TestRun_OpenRouterThroughSeam(t *testing.T) {
	setupTestEnv(t, openRouterAttributionConfig, "test-agent", "name = \"test-agent\"\nmodel = \"openrouter/test-model\"\n")
	t.Setenv("OPENROUTER_API_KEY", "")
	t.Setenv("AXE_OPENROUTER_BASE_URL", "http://127.0.0.1:1")
	setAttributionEnv(t, "https://env.example", "", "env-cat")

	var got []provider.Resolved
	seam := func(r provider.Resolved) (provider.Provider, error) {
		got = append(got, r)
		return &capturingProvider{}, nil
	}
	stdout, stderr := newMockStdoutStderr()
	_, err := run(context.Background(), Options{
		AgentName: "test-agent", Stdin: strings.NewReader(""), Stdout: stdout, Stderr: stderr,
	}, seam)
	if err != nil {
		t.Fatalf("run() error = %v", err)
	}
	if len(got) != 1 {
		t.Fatalf("seam called %d times, want 1", len(got))
	}
	want := provider.Resolved{
		Name:       "openrouter",
		APIKey:     "or-config-key",
		BaseURL:    "http://127.0.0.1:1",
		Referer:    "https://env.example",
		Title:      "Config Title",
		Categories: "env-cat",
	}
	if got[0] != want {
		t.Errorf("Resolved = %+v, want %+v", got[0], want)
	}
}

func TestRun_OpenRouterAttributionEnvOverConfig(t *testing.T) {
	tests := []struct {
		name                       string
		envReferer, envTitle, envC string
		wantReferer, wantTitle     string
		wantCategories             string
	}{
		{
			name:       "env set wins",
			envReferer: "https://env.example", envTitle: "Env Title", envC: "env-cat",
			wantReferer: "https://env.example", wantTitle: "Env Title", wantCategories: "env-cat",
		},
		{
			name:        "env empty uses config",
			wantReferer: "https://config.example", wantTitle: "Config Title", wantCategories: "config-cat",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var mu sync.Mutex
			var headers []http.Header
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				_, _ = io.Copy(io.Discard, r.Body)
				mu.Lock()
				headers = append(headers, r.Header.Clone())
				mu.Unlock()
				w.Header().Set("Content-Type", "application/json")
				_, _ = io.WriteString(w, `{"model":"test-model","choices":[{"message":{"content":"ok"},"finish_reason":"stop"}],"usage":{"prompt_tokens":1,"completion_tokens":1}}`)
			}))
			defer server.Close()

			setupTestEnv(t, openRouterAttributionConfig, "test-agent", "name = \"test-agent\"\nmodel = \"openrouter/test-model\"\n")
			t.Setenv("OPENROUTER_API_KEY", "")
			t.Setenv("AXE_OPENROUTER_BASE_URL", server.URL)
			setAttributionEnv(t, tt.envReferer, tt.envTitle, tt.envC)

			stdout, stderr := newMockStdoutStderr()
			if _, err := Run(context.Background(), Options{
				AgentName: "test-agent", Stdin: strings.NewReader(""), Stdout: stdout, Stderr: stderr,
			}); err != nil {
				t.Fatalf("Run() error = %v", err)
			}
			mu.Lock()
			defer mu.Unlock()
			if len(headers) != 1 {
				t.Fatalf("server saw %d requests, want 1", len(headers))
			}
			h := headers[0]
			if got := h.Get("HTTP-Referer"); got != tt.wantReferer {
				t.Errorf("HTTP-Referer = %q, want %q", got, tt.wantReferer)
			}
			if got := h.Get("X-OpenRouter-Title"); got != tt.wantTitle {
				t.Errorf("X-OpenRouter-Title = %q, want %q", got, tt.wantTitle)
			}
			if got := h.Get("X-OpenRouter-Categories"); got != tt.wantCategories {
				t.Errorf("X-OpenRouter-Categories = %q, want %q", got, tt.wantCategories)
			}
		})
	}
}

func TestRun_OpenErrorMapping(t *testing.T) {
	t.Run("unknown provider without key is a runtime error", func(t *testing.T) {
		setupTestEnv(t, "", "test-agent", "name = \"test-agent\"\nmodel = \"groq/m\"\n")
		t.Setenv("GROQ_API_KEY", "")
		stdout, stderr := newMockStdoutStderr()
		_, err := Run(context.Background(), Options{AgentName: "test-agent", Stdin: strings.NewReader(""), Stdout: stdout, Stderr: stderr})
		if !IsRuntimeError(err) {
			t.Fatalf("expected RuntimeError, got %T: %v", err, err)
		}
		if !strings.Contains(err.Error(), `failed to create provider: unsupported provider "groq"`) {
			t.Errorf("error = %q, want unsupported provider text", err)
		}
	})

	t.Run("missing key is a config error with the shared text", func(t *testing.T) {
		setupTestEnv(t, "", "test-agent", "name = \"test-agent\"\nmodel = \"anthropic/m\"\n")
		t.Setenv("ANTHROPIC_API_KEY", "")
		stdout, stderr := newMockStdoutStderr()
		_, err := Run(context.Background(), Options{AgentName: "test-agent", Stdin: strings.NewReader(""), Stdout: stdout, Stderr: stderr})
		if !IsConfigError(err) {
			t.Fatalf("expected ConfigError, got %T: %v", err, err)
		}
		want := `API key for provider "anthropic" is not configured (set ANTHROPIC_API_KEY or add to config.toml)`
		if err.Error() != want {
			t.Errorf("error = %q, want %q", err, want)
		}
	})

	keyTests := []struct {
		name    string
		option  string
		wantKey string
	}{
		{name: "explicit option wins over env", option: "option-key", wantKey: "option-key"},
		{name: "empty option falls to env", wantKey: "env-key"},
	}
	for _, tt := range keyTests {
		t.Run(tt.name, func(t *testing.T) {
			setupTestEnv(t, "", "test-agent", "name = \"test-agent\"\nmodel = \"anthropic/m\"\n")
			t.Setenv("ANTHROPIC_API_KEY", "env-key")
			var gotKey string
			seam := func(r provider.Resolved) (provider.Provider, error) {
				gotKey = r.APIKey
				return &capturingProvider{}, nil
			}
			stdout, stderr := newMockStdoutStderr()
			if _, err := run(context.Background(), Options{
				AgentName: "test-agent", Stdin: strings.NewReader(""), Stdout: stdout, Stderr: stderr, APIKey: tt.option,
			}, seam); err != nil {
				t.Fatalf("run() error = %v", err)
			}
			if gotKey != tt.wantKey {
				t.Errorf("seam API key = %q, want %q", gotKey, tt.wantKey)
			}
		})
	}

	t.Run("malformed model with dry run is a config error before the seam", func(t *testing.T) {
		setupTestEnv(t, "", "test-agent", "name = \"test-agent\"\nmodel = \"anthropic/m\"\n")
		seam := func(provider.Resolved) (provider.Provider, error) {
			t.Fatal("seam must not be called for a malformed model")
			return nil, nil
		}
		stdout, stderr := newMockStdoutStderr()
		_, err := run(context.Background(), Options{
			AgentName: "test-agent", Model: "/", DryRun: true, Stdin: strings.NewReader(""), Stdout: stdout, Stderr: stderr,
		}, seam)
		if !IsConfigError(err) {
			t.Fatalf("expected ConfigError, got %T: %v", err, err)
		}
		want := `invalid model: invalid model format "/": empty provider`
		if err.Error() != want {
			t.Errorf("error = %q, want %q", err, want)
		}
	})
}
