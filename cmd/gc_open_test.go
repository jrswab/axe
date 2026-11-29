package cmd

import (
	"bytes"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/jrswab/axe/internal/provider"
)

// gcOpenAgentTOML returns a memory-enabled agent definition for gc provider tests.
func gcOpenAgentTOML(name, model, extra string) string {
	return "name = \"" + name + "\"\nmodel = \"" + model + "\"\n\n[memory]\nenabled = true\n" + extra
}

// setupGCOpenAgent writes the agent, isolates XDG data and populates three memory entries.
func setupGCOpenAgent(t *testing.T, name, model, extra string) string {
	t.Helper()
	tmpDir := setupGCTestAgent(t, name, gcOpenAgentTOML(name, model, extra))
	t.Setenv("XDG_DATA_HOME", filepath.Join(tmpDir, "data"))
	populateGCMemory(t, tmpDir, name, 3)
	return tmpDir
}

// writeGCConfig writes $XDG_CONFIG_HOME/axe/config.toml under tmpDir.
func writeGCConfig(t *testing.T, tmpDir, content string) {
	t.Helper()
	path := filepath.Join(tmpDir, "axe", "config.toml")
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("failed to write config.toml: %v", err)
	}
}

// executeGC runs `axe <args>` and returns stdout and the command error.
func executeGC(t *testing.T, args ...string) (string, error) {
	t.Helper()
	resetGCCmd(t)
	out := new(bytes.Buffer)
	rootCmd.SetOut(out)
	rootCmd.SetErr(new(bytes.Buffer))
	rootCmd.SetArgs(args)
	err := rootCmd.Execute()
	return out.String(), err
}

// requireGCExit asserts err is an *ExitError with the wanted code and returns its text.
func requireGCExit(t *testing.T, err error, want int) string {
	t.Helper()
	var exitErr *ExitError
	if !errors.As(err, &exitErr) {
		t.Fatalf("expected *ExitError with code %d, got %T: %v", want, err, err)
	}
	if exitErr.Code != want {
		t.Fatalf("exit code = %d, want %d (err: %v)", exitErr.Code, want, err)
	}
	return err.Error()
}

// clearGCProviderEnv unsets provider env vars that would leak from the developer's shell.
func clearGCProviderEnv(t *testing.T) {
	t.Helper()
	for _, key := range []string{
		"ANTHROPIC_API_KEY", "AXE_ANTHROPIC_BASE_URL",
		"GROQ_API_KEY", "AXE_GROQ_BASE_URL",
		"OPENROUTER_API_KEY", "AXE_OPENROUTER_BASE_URL",
		"AXE_OPENROUTER_REFERER", "AXE_OPENROUTER_TITLE", "AXE_OPENROUTER_CATEGORIES",
		"AWS_REGION", "AWS_DEFAULT_REGION", "AXE_BEDROCK_REGION",
		"BEDROCK_API_KEY", "AXE_BEDROCK_BASE_URL",
		"AWS_ACCESS_KEY_ID", "AWS_SECRET_ACCESS_KEY", "AWS_SESSION_TOKEN",
		"AWS_PROFILE", "AWS_SHARED_CREDENTIALS_FILE",
	} {
		t.Setenv(key, "")
	}
}

// --- T12b: exit-code characterization ---

func TestGC_MalformedModelExit1(t *testing.T) {
	clearGCProviderEnv(t)
	setupGCOpenAgent(t, "gc-malformed", "anthropic/claude-3", "")

	out, err := executeGC(t, "gc", "gc-malformed", "--model", "/")

	msg := requireGCExit(t, err, 1)
	if want := `invalid model format "/": empty provider`; msg != want {
		t.Errorf("error = %q, want %q", msg, want)
	}
	if !strings.Contains(out, "Entries: 3") {
		t.Errorf("stdout = %q, want the entry count printed before the model error", out)
	}
}

func TestGC_MissingKeyExit2(t *testing.T) {
	clearGCProviderEnv(t)
	setupGCOpenAgent(t, "gc-nokey", "anthropic/claude-3", "")

	_, err := executeGC(t, "gc", "gc-nokey")

	msg := requireGCExit(t, err, 2)
	if want := `API key for provider "anthropic" is not configured (set ANTHROPIC_API_KEY or add to config.toml)`; msg != want {
		t.Errorf("error = %q, want %q", msg, want)
	}
}

func TestGC_MissingRegionExit2(t *testing.T) {
	clearGCProviderEnv(t)
	t.Setenv("BEDROCK_API_KEY", "decoy-key")
	t.Setenv("AXE_BEDROCK_BASE_URL", "http://127.0.0.1:1")
	setupGCOpenAgent(t, "gc-noregion", "bedrock/anthropic.claude-3", "")

	_, err := executeGC(t, "gc", "gc-noregion")

	msg := requireGCExit(t, err, 2)
	if want := `region for provider "bedrock" is not configured (set AWS_REGION or add to config.toml)`; msg != want {
		t.Errorf("error = %q, want %q", msg, want)
	}
}

func TestGC_UnknownProviderExit1(t *testing.T) {
	clearGCProviderEnv(t)
	setupGCOpenAgent(t, "gc-unknown", "groq/m", "")

	_, err := executeGC(t, "gc", "gc-unknown")

	msg := requireGCExit(t, err, 1)
	want := `unsupported provider "groq": supported providers are anthropic, atlascloud, cheaperinference, litellm, openai, ollama, opencode, google, minimax, bedrock, openrouter, runcrate, edenai, standardcompute`
	if msg != want {
		t.Errorf("error = %q, want %q", msg, want)
	}
}

// startGCKeyServer is a successful Anthropic mock that records each request's x-api-key.
func startGCKeyServer(t *testing.T, keys *[]string, mu *sync.Mutex) *httptest.Server {
	t.Helper()
	var body string
	var bodyMu sync.Mutex
	inner := startGCMockServer(t, &body, &bodyMu, "analysis result")
	t.Cleanup(inner.Close)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		*keys = append(*keys, r.Header.Get("x-api-key"))
		mu.Unlock()
		inner.Config.Handler.ServeHTTP(w, r)
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestGC_ConfigFileKeyAndBaseURLFallback(t *testing.T) {
	tests := []struct {
		name       string
		envSet     bool
		wantKey    string
		wantEnvHit bool
	}{
		{name: "env_set_wins", envSet: true, wantKey: "env-key", wantEnvHit: true},
		{name: "env_empty_uses_config", envSet: false, wantKey: "cfg-key", wantEnvHit: false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			clearGCProviderEnv(t)
			var mu sync.Mutex
			var cfgKeys, envKeys []string
			cfgServer := startGCKeyServer(t, &cfgKeys, &mu)
			envServer := startGCKeyServer(t, &envKeys, &mu)

			tmpDir := setupGCOpenAgent(t, "gc-cfgfile", "anthropic/claude-3", "")
			writeGCConfig(t, tmpDir, "[providers.anthropic]\napi_key = \"cfg-key\"\nbase_url = \""+cfgServer.URL+"\"\n")
			if tt.envSet {
				t.Setenv("ANTHROPIC_API_KEY", "env-key")
				t.Setenv("AXE_ANTHROPIC_BASE_URL", envServer.URL)
			}

			_, err := executeGC(t, "gc", "gc-cfgfile", "--dry-run")
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}

			mu.Lock()
			defer mu.Unlock()
			got := cfgKeys
			if tt.wantEnvHit {
				got = envKeys
				if len(cfgKeys) != 0 {
					t.Errorf("config base URL received %d requests, want 0", len(cfgKeys))
				}
			} else if len(envKeys) != 0 {
				t.Errorf("env base URL received %d requests, want 0", len(envKeys))
			}
			if len(got) != 1 || got[0] != tt.wantKey {
				t.Errorf("x-api-key values = %q, want [%q]", got, tt.wantKey)
			}
		})
	}
}

// --- T12c: gc Send exit mapping ---

func TestGCSendExitError(t *testing.T) {
	provErr := func(cat provider.ErrorCategory) error {
		return &provider.ProviderError{Category: cat, Message: "boom"}
	}
	tests := []struct {
		name string
		err  error
		want int
	}{
		{name: "auth", err: provErr(provider.ErrCategoryAuth), want: 3},
		{name: "rate_limit", err: provErr(provider.ErrCategoryRateLimit), want: 3},
		{name: "timeout", err: provErr(provider.ErrCategoryTimeout), want: 3},
		{name: "overloaded", err: provErr(provider.ErrCategoryOverloaded), want: 3},
		{name: "server", err: provErr(provider.ErrCategoryServer), want: 3},
		{name: "bad_request", err: provErr(provider.ErrCategoryBadRequest), want: 1},
		{name: "unknown_category", err: provErr(provider.ErrorCategory("other")), want: 1},
		{name: "wrapped_server", err: fmt.Errorf("send: %w", provErr(provider.ErrCategoryServer)), want: 3},
		{name: "non_provider_error", err: errors.New("plain failure"), want: 1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := gcSendExitError(tt.err)

			requireGCExit(t, got, tt.want)
			if !strings.Contains(got.Error(), strings.TrimPrefix(tt.err.Error(), "send: ")) {
				t.Errorf("error text = %q, want it to keep %q", got.Error(), tt.err.Error())
			}
		})
	}
}
