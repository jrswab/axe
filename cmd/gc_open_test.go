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

func TestGC_SetupExitCodes(t *testing.T) {
	tests := []struct {
		name      string
		agent     string
		model     string
		env       map[string]string
		args      []string
		wantExit  int
		wantMsg   string // exact error text, when set
		wantPref  string // error text prefix, when set
		wantCount bool   // stdout must show the entry count
	}{
		{
			name: "TestGC_MalformedModelExit1", agent: "gc-malformed", model: "anthropic/claude-3",
			args: []string{"--model", "/"}, wantExit: 1,
			wantMsg: `invalid model format "/": empty provider`, wantCount: true,
		},
		{
			name: "TestGC_MissingKeyExit2", agent: "gc-nokey", model: "anthropic/claude-3", wantExit: 2,
			wantMsg: `API key for provider "anthropic" is not configured (set ANTHROPIC_API_KEY or add to config.toml)`,
		},
		{
			name: "TestGC_MissingRegionExit2", agent: "gc-noregion", model: "bedrock/anthropic.claude-3",
			env:      map[string]string{"BEDROCK_API_KEY": "decoy-key", "AXE_BEDROCK_BASE_URL": "http://127.0.0.1:1"},
			wantExit: 2,
			wantMsg:  `region for provider "bedrock" is not configured (set AWS_REGION or add to config.toml)`,
		},
		{
			name: "TestGC_UnknownProviderExit1", agent: "gc-unknown", model: "groq/m", wantExit: 1,
			wantPref: `unsupported provider "groq": supported providers are `,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			clearGCProviderEnv(t)
			for k, v := range tt.env {
				t.Setenv(k, v)
			}
			setupGCOpenAgent(t, tt.agent, tt.model, "")

			out, err := executeGC(t, append([]string{"gc", tt.agent}, tt.args...)...)

			msg := requireGCExit(t, err, tt.wantExit)
			if tt.wantMsg != "" && msg != tt.wantMsg {
				t.Errorf("error = %q, want %q", msg, tt.wantMsg)
			}
			if tt.wantPref != "" && !strings.HasPrefix(msg, tt.wantPref) {
				t.Errorf("error = %q, want prefix %q", msg, tt.wantPref)
			}
			if tt.wantCount && !strings.Contains(out, "Entries: 3") {
				t.Errorf("stdout = %q, want the entry count printed before the model error", out)
			}
		})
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

// --- T12a: gc builds its provider through provider.Open ---

func TestGC_RetryHonoured(t *testing.T) {
	tests := []struct {
		name      string
		retry     string
		wantCalls int
		wantExit  int
	}{
		{name: "max_retries_1_retries_once", retry: "\n[retry]\nmax_retries = 1\nbackoff = \"fixed\"\ninitial_delay_ms = 1\n", wantCalls: 2, wantExit: 0},
		{name: "max_retries_0_single_attempt", retry: "\n[retry]\nmax_retries = 0\nbackoff = \"fixed\"\ninitial_delay_ms = 1\n", wantCalls: 1, wantExit: 3},
		{name: "retry_omitted_single_attempt", retry: "", wantCalls: 1, wantExit: 3},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			clearGCProviderEnv(t)
			var mu sync.Mutex
			calls := 0
			var body string
			success := startGCMockServer(t, &body, &mu, "analysis result")
			t.Cleanup(success.Close)
			failOnce := startGCMockServerError(t)
			t.Cleanup(failOnce.Close)
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				mu.Lock()
				calls++
				n := calls
				mu.Unlock()
				if n == 1 {
					failOnce.Config.Handler.ServeHTTP(w, r)
					return
				}
				success.Config.Handler.ServeHTTP(w, r)
			}))
			t.Cleanup(server.Close)
			t.Setenv("ANTHROPIC_API_KEY", "test-key")
			t.Setenv("AXE_ANTHROPIC_BASE_URL", server.URL)
			setupGCOpenAgent(t, "gc-retry", "anthropic/claude-3", tt.retry)

			_, err := executeGC(t, "gc", "gc-retry", "--dry-run")

			if tt.wantExit == 0 {
				if err != nil {
					t.Fatalf("unexpected error: %v", err)
				}
			} else {
				requireGCExit(t, err, tt.wantExit)
			}
			mu.Lock()
			defer mu.Unlock()
			if calls != tt.wantCalls {
				t.Errorf("server saw %d requests, want %d", calls, tt.wantCalls)
			}
		})
	}
}

func TestGC_OpenRouterAttribution(t *testing.T) {
	const cfg = "[providers.openrouter]\nreferer = \"https://cfg.example\"\ntitle = \"Cfg Title\"\ncategories = \"cfg-cat\"\n"
	tests := []struct {
		name                            string
		env                             bool
		wantReferer, wantTitle, wantCat string
	}{
		{name: "env_over_config", env: true, wantReferer: "https://env.example", wantTitle: "Env Title", wantCat: "env-cat"},
		{name: "config_when_env_empty", env: false, wantReferer: "https://cfg.example", wantTitle: "Cfg Title", wantCat: "cfg-cat"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			clearGCProviderEnv(t)
			var mu sync.Mutex
			var gotReferer, gotTitle, gotCat string
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				mu.Lock()
				gotReferer = r.Header.Get("HTTP-Referer")
				gotTitle = r.Header.Get("X-OpenRouter-Title")
				gotCat = r.Header.Get("X-OpenRouter-Categories")
				mu.Unlock()
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"analysis result"},"finish_reason":"stop"}],"usage":{"prompt_tokens":1,"completion_tokens":1}}`))
			}))
			t.Cleanup(server.Close)
			t.Setenv("OPENROUTER_API_KEY", "test-key")
			t.Setenv("AXE_OPENROUTER_BASE_URL", server.URL)
			if tt.env {
				t.Setenv("AXE_OPENROUTER_REFERER", "https://env.example")
				t.Setenv("AXE_OPENROUTER_TITLE", "Env Title")
				t.Setenv("AXE_OPENROUTER_CATEGORIES", "env-cat")
			}
			tmpDir := setupGCOpenAgent(t, "gc-openrouter", "openrouter/some/model", "")
			writeGCConfig(t, tmpDir, cfg)

			_, err := executeGC(t, "gc", "gc-openrouter", "--dry-run")
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}

			mu.Lock()
			defer mu.Unlock()
			if gotReferer != tt.wantReferer || gotTitle != tt.wantTitle || gotCat != tt.wantCat {
				t.Errorf("attribution = (%q, %q, %q), want (%q, %q, %q)", gotReferer, gotTitle, gotCat, tt.wantReferer, tt.wantTitle, tt.wantCat)
			}
		})
	}
}

func TestGC_BedrockSetupGuidance(t *testing.T) {
	const guidance = "if AWS_SHARED_CREDENTIALS_FILE is set, correct or unset it"
	const profileMsg = `profile "nonexistent" not found or missing credentials`
	tests := []struct {
		name  string
		setup func(t *testing.T, home string) []string // returns substrings that must each appear exactly once, in order
	}{
		{name: "missing_credentials_file", setup: func(t *testing.T, home string) []string {
			missing := filepath.Join(home, "does-not-exist.ini")
			t.Setenv("AWS_SHARED_CREDENTIALS_FILE", missing)
			return []string{guidance, missing}
		}},
		{name: "missing_profile", setup: func(t *testing.T, home string) []string {
			shared := filepath.Join(home, "credentials.ini")
			if err := os.WriteFile(shared, []byte("[default]\naws_access_key_id = FAKE\naws_secret_access_key = fake-secret\n"), 0o600); err != nil {
				t.Fatalf("write credentials: %v", err)
			}
			t.Setenv("AWS_SHARED_CREDENTIALS_FILE", shared)
			t.Setenv("AWS_PROFILE", "nonexistent")
			return []string{guidance, profileMsg}
		}},
		{name: "invalid_region", setup: func(t *testing.T, home string) []string {
			t.Setenv("AWS_REGION", "us_east_1")
			return []string{"invalid Bedrock region: use a single lowercase DNS label"}
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			clearGCProviderEnv(t)
			home := t.TempDir()
			t.Setenv("HOME", home)
			t.Setenv("AWS_REGION", "us-west-2")
			wants := tt.setup(t, home)
			setupGCOpenAgent(t, "gc-bedrock", "bedrock/anthropic.claude-3", "")

			_, err := executeGC(t, "gc", "gc-bedrock")

			msg := requireGCExit(t, err, 1)
			for _, want := range wants {
				if n := strings.Count(msg, want); n != 1 {
					t.Errorf("error contains %q %d times, want once; error: %q", want, n, msg)
				}
			}
			for i := 1; i < len(wants); i++ {
				if strings.Index(msg, wants[i-1]) > strings.Index(msg, wants[i]) {
					t.Errorf("error has %q after %q, want guidance first; error: %q", wants[i-1], wants[i], msg)
				}
			}
		})
	}
}
