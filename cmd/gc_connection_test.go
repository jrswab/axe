package cmd

import (
	"bytes"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jrswab/axe/internal/agent"
	"github.com/jrswab/axe/internal/config"
	"github.com/jrswab/axe/internal/provider"
)

// TestGC_ProviderConnectionErrors checks gc's exit codes and messages for
// failures before the analysis request: a model parse error exits 1, a
// missing setting 2, an unknown provider 1.
func TestGC_ProviderConnectionErrors(t *testing.T) {
	// The unsupported-provider text comes from the Provider connection, so
	// the expected message follows the provider table.
	_, unsupported := provider.Resolve("fakeprovider/x", config.ProviderConfig{}, func(string) string { return "" }, provider.Overrides{})
	if unsupported == nil {
		t.Fatal("Resolve(fakeprovider/x) succeeded, want unsupported provider")
	}
	// An independent check on the derived text's shape.
	if wantPrefix := `unsupported provider "fakeprovider": supported providers are anthropic, `; !strings.HasPrefix(unsupported.Error(), wantPrefix) {
		t.Fatalf("unsupported-provider text = %q, want prefix %q", unsupported.Error(), wantPrefix)
	}

	tests := []struct {
		name     string
		model    string
		args     []string
		env      map[string]string
		wantCode int
		wantText string
	}{
		{
			name:     "missing api key",
			model:    "anthropic/claude-sonnet-4-20250514",
			env:      map[string]string{"ANTHROPIC_API_KEY": ""},
			wantCode: 2,
			wantText: `API key for provider "anthropic" is not configured (set ANTHROPIC_API_KEY or add to config.toml)`,
		},
		{
			name:     "missing bedrock region",
			model:    "bedrock/claude-test-model",
			env:      map[string]string{"AWS_REGION": "", "AWS_DEFAULT_REGION": "", "AXE_BEDROCK_REGION": ""},
			wantCode: 2,
			wantText: `region for provider "bedrock" is not configured (set AWS_REGION or add to config.toml)`,
		},
		{
			name:     "unknown provider",
			model:    "fakeprovider/x",
			wantCode: 1,
			wantText: unsupported.Error(),
		},
		{
			name:     "model parse error",
			model:    "anthropic/claude-sonnet-4-20250514",
			args:     []string{"--model", "nomodel"},
			wantCode: 1,
			wantText: `invalid model format "nomodel": expected provider/model-name`,
		},
		{
			name:     "all agents with a missing api key",
			model:    "anthropic/claude-sonnet-4-20250514",
			args:     []string{"--all"},
			env:      map[string]string{"ANTHROPIC_API_KEY": ""},
			wantCode: 1,
			wantText: "gc completed with errors: 1 of 1 agents failed",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			resetGCCmd(t)
			tmpDir := setupGCTestAgent(t, "gc-conn", "name = \"gc-conn\"\nmodel = \""+tt.model+"\"\n\n[memory]\nenabled = true\n")
			t.Setenv("XDG_DATA_HOME", filepath.Join(tmpDir, "data"))
			for k, v := range tt.env {
				t.Setenv(k, v)
			}
			populateGCMemory(t, tmpDir, "gc-conn", 3)

			args := []string{"gc"}
			if len(tt.args) == 0 || tt.args[0] != "--all" {
				args = append(args, "gc-conn")
			}
			rootCmd.SetOut(new(bytes.Buffer))
			rootCmd.SetErr(new(bytes.Buffer))
			rootCmd.SetArgs(append(args, tt.args...))

			err := rootCmd.Execute()
			var exitErr *ExitError
			if !errors.As(err, &exitErr) {
				t.Fatalf("expected ExitError, got %T: %v", err, err)
			}
			if exitErr.Code != tt.wantCode {
				t.Errorf("exit code = %d, want %d", exitErr.Code, tt.wantCode)
			}
			if exitErr.Err.Error() != tt.wantText {
				t.Errorf("error = %q, want %q", exitErr.Err.Error(), tt.wantText)
			}
		})
	}
}

const gcAnthropicOK = `{"id":"msg_gc","type":"message","role":"assistant","content":[{"type":"text","text":"analysis"}],"model":"claude-sonnet-4-20250514","stop_reason":"end_turn","usage":{"input_tokens":10,"output_tokens":5}}`

const gcOpenRouterOK = `{"id":"gen-gc","model":"openai/gpt-4o","choices":[{"message":{"role":"assistant","content":"analysis"},"finish_reason":"stop"}],"usage":{"prompt_tokens":10,"completion_tokens":5}}`

// TestGC_ProviderSend checks that gc sends through the same Provider
// connection as the Agent Run, with the agent's [retry] and timeout.
func TestGC_ProviderSend(t *testing.T) {
	type reply func(w http.ResponseWriter, r *http.Request, n int)
	// release unblocks a stalled handler when its subtest ends, so the
	// server can close without waiting out the stall. Subtests run
	// sequentially, so each one sets it before starting its server.
	var release chan struct{}
	okReply := func(body string) reply {
		return func(w http.ResponseWriter, _ *http.Request, _ int) {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(body))
		}
	}
	errorReply := func(status int, errType, message string) reply {
		return func(w http.ResponseWriter, _ *http.Request, _ int) {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(status)
			_, _ = w.Write([]byte(`{"type":"error","error":{"type":"` + errType + `","message":"` + message + `"}}`))
		}
	}
	serverError := func(w http.ResponseWriter, r *http.Request) {
		errorReply(http.StatusInternalServerError, "api_error", "internal server error")(w, r, 0)
	}

	tests := []struct {
		name         string
		agentTop     string // top-level agent TOML keys
		agentTables  string // agent TOML tables after [memory]
		model        string
		configTOML   string
		env          map[string]string
		reply        reply
		wantCode     int // 0 means success
		wantCategory provider.ErrorCategory
		wantRequests int
		wantText     string // exact error text when non-empty
		wantHeaders  map[string]string
		wantNoHeader []string
	}{
		{
			name:       "openrouter attribution headers from env and toml",
			model:      "openrouter/openai/gpt-4o",
			configTOML: "[providers.openrouter]\nreferer = \"https://toml.example\"\ntitle = \"TomlTitle\"\n",
			env: map[string]string{
				"OPENROUTER_API_KEY": "test-key", "AXE_OPENROUTER_REFERER": "https://env.example",
				"AXE_OPENROUTER_TITLE": "", "AXE_OPENROUTER_CATEGORIES": "env-cat",
			},
			reply:        okReply(gcOpenRouterOK),
			wantRequests: 1,
			wantHeaders: map[string]string{
				"HTTP-Referer":            "https://env.example",
				"X-OpenRouter-Title":      "TomlTitle",
				"X-OpenRouter-Categories": "env-cat",
			},
		},
		{
			name:  "openrouter attribution unset sends no headers",
			model: "openrouter/openai/gpt-4o",
			env: map[string]string{
				"OPENROUTER_API_KEY": "test-key", "AXE_OPENROUTER_REFERER": "",
				"AXE_OPENROUTER_TITLE": "", "AXE_OPENROUTER_CATEGORIES": "",
			},
			reply:        okReply(gcOpenRouterOK),
			wantRequests: 1,
			wantNoHeader: []string{"HTTP-Referer", "X-OpenRouter-Title", "X-OpenRouter-Categories"},
		},
		{
			name:         "bad request exits 1",
			model:        "anthropic/claude-sonnet-4-20250514",
			reply:        errorReply(http.StatusBadRequest, "invalid_request_error", "max_tokens: too large"),
			wantCode:     1,
			wantCategory: provider.ErrCategoryBadRequest,
			wantRequests: 1,
			wantText:     "bad_request: max_tokens: too large",
		},
		{
			name:         "overloaded exits 3 without retry",
			model:        "anthropic/claude-sonnet-4-20250514",
			reply:        errorReply(529, "overloaded_error", "Overloaded"),
			wantCode:     3,
			wantCategory: provider.ErrCategoryOverloaded,
			wantRequests: 1,
			wantText:     "overloaded: Overloaded",
		},
		{
			name:        "retry set retries a server error",
			agentTables: "\n[retry]\nmax_retries = 1\nbackoff = \"fixed\"\ninitial_delay_ms = 1\n",
			model:       "anthropic/claude-sonnet-4-20250514",
			reply: func(w http.ResponseWriter, r *http.Request, n int) {
				if n == 1 {
					serverError(w, r)
					return
				}
				okReply(gcAnthropicOK)(w, r, n)
			},
			wantRequests: 2,
		},
		{
			name:         "retry unset sends once",
			model:        "anthropic/claude-sonnet-4-20250514",
			reply:        func(w http.ResponseWriter, r *http.Request, _ int) { serverError(w, r) },
			wantCode:     3,
			wantCategory: provider.ErrCategoryServer,
			wantRequests: 1,
		},
		{
			name:     "agent timeout is honoured",
			agentTop: "timeout = 1\n",
			model:    "anthropic/claude-sonnet-4-20250514",
			// The handler stalls until the request or subtest ends. The
			// 5s bound only keeps a regression (a timeout above 1s) from
			// hanging: gc then succeeds and the expected exit 3 fails.
			reply: func(w http.ResponseWriter, r *http.Request, n int) {
				select {
				case <-r.Context().Done():
				case <-release:
				case <-time.After(5 * time.Second):
					okReply(gcAnthropicOK)(w, r, n)
				}
			},
			wantCode:     3,
			wantCategory: provider.ErrCategoryTimeout,
			wantRequests: 1,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			resetGCCmd(t)
			release = make(chan struct{})
			var mu sync.Mutex
			requests := 0
			var headers http.Header
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				mu.Lock()
				requests++
				n := requests
				headers = r.Header.Clone()
				mu.Unlock()
				tt.reply(w, r, n)
			}))
			defer server.Close()
			defer close(release)

			agentTOML := "name = \"gc-send\"\nmodel = \"" + tt.model + "\"\n" + tt.agentTop +
				"\n[memory]\nenabled = true\n" + tt.agentTables
			tmpDir := setupGCTestAgent(t, "gc-send", agentTOML)
			if tt.configTOML != "" {
				if err := os.WriteFile(filepath.Join(tmpDir, "axe", "config.toml"), []byte(tt.configTOML), 0644); err != nil {
					t.Fatalf("write config.toml: %v", err)
				}
			}
			t.Setenv("XDG_DATA_HOME", filepath.Join(tmpDir, "data"))
			t.Setenv("ANTHROPIC_API_KEY", "test-key")
			t.Setenv("AXE_ANTHROPIC_BASE_URL", server.URL)
			t.Setenv("AXE_OPENROUTER_BASE_URL", server.URL)
			for k, v := range tt.env {
				t.Setenv(k, v)
			}
			populateGCMemory(t, tmpDir, "gc-send", 3)

			rootCmd.SetOut(new(bytes.Buffer))
			rootCmd.SetErr(new(bytes.Buffer))
			rootCmd.SetArgs([]string{"gc", "gc-send", "--dry-run"})
			err := rootCmd.Execute()

			if tt.wantCode == 0 {
				if err != nil {
					t.Fatalf("unexpected error: %v", err)
				}
			} else {
				var exitErr *ExitError
				if !errors.As(err, &exitErr) {
					t.Fatalf("expected ExitError, got %T: %v", err, err)
				}
				if exitErr.Code != tt.wantCode {
					t.Errorf("exit code = %d, want %d (%v)", exitErr.Code, tt.wantCode, err)
				}
				var provErr *provider.ProviderError
				if !errors.As(err, &provErr) || provErr.Category != tt.wantCategory {
					t.Errorf("error = %v, want provider category %q", err, tt.wantCategory)
				}
				if tt.wantText != "" && exitErr.Err.Error() != tt.wantText {
					t.Errorf("error text = %q, want %q", exitErr.Err.Error(), tt.wantText)
				}
			}

			mu.Lock()
			defer mu.Unlock()
			if requests != tt.wantRequests {
				t.Errorf("requests = %d, want %d", requests, tt.wantRequests)
			}
			for k, want := range tt.wantHeaders {
				if got := headers.Get(k); got != want {
					t.Errorf("header %s = %q, want %q", k, got, want)
				}
			}
			for _, k := range tt.wantNoHeader {
				if v, ok := headers[http.CanonicalHeaderKey(k)]; ok {
					t.Errorf("header %s = %q, want absent", k, v)
				}
			}
		})
	}
}

func TestGCTimeout(t *testing.T) {
	tests := []struct {
		name    string
		timeout int
		want    time.Duration
	}{
		{name: "omitted stays 120s", want: 120 * time.Second},
		{name: "explicit agent timeout", timeout: 7, want: 7 * time.Second},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := gcTimeout(&agent.AgentConfig{Timeout: tt.timeout}); got != tt.want {
				t.Errorf("gcTimeout = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestProviderErrorExitCode(t *testing.T) {
	tests := []struct {
		cat  provider.ErrorCategory
		want int
	}{
		{provider.ErrCategoryAuth, 3},
		{provider.ErrCategoryRateLimit, 3},
		{provider.ErrCategoryTimeout, 3},
		{provider.ErrCategoryOverloaded, 3},
		{provider.ErrCategoryServer, 3},
		{provider.ErrCategoryBadRequest, 1},
		{"", 1},
		{"unknown_category", 1},
	}
	for _, tt := range tests {
		t.Run(string(tt.cat), func(t *testing.T) {
			if got := providerErrorExitCode(tt.cat); got != tt.want {
				t.Errorf("providerErrorExitCode(%q) = %d, want %d", tt.cat, got, tt.want)
			}
		})
	}
}
