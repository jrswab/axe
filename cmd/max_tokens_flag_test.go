package cmd

import (
	"bytes"
	"errors"
	"strings"
	"testing"

	"github.com/jrswab/axe/internal/testutil"
)

// TestRun_MaxTokensFlagExplicitValues pins explicit --max-tokens values over
// a TOML budget: a negative value is a config error (exit 2) before any
// request, and an explicit 0 is unlimited (R8). The omitted flag is pinned by
// TestRun_BudgetTomlUsedWhenFlagZero.
func TestRun_MaxTokensFlagExplicitValues(t *testing.T) {
	tests := []struct {
		name         string
		args         []string
		wantCode     int // 0 means success
		wantErrText  string
		wantRequests int
		wantStdout   string
	}{
		{
			name:        "--max-tokens -1",
			args:        []string{"run", "budget-toml", "--max-tokens", "-1"},
			wantCode:    2,
			wantErrText: "Options.MaxTokens must be non-negative, got -1",
		},
		{
			name:        "--dry-run --max-tokens=-1",
			args:        []string{"run", "budget-toml", "--dry-run", "--max-tokens=-1"},
			wantCode:    2,
			wantErrText: "Options.MaxTokens must be non-negative, got -1",
		},
		{
			name:         "explicit zero",
			args:         []string{"run", "budget-toml", "--max-tokens", "0"},
			wantRequests: 1,
			wantStdout:   "Over",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			resetRunCmd(t)
			server := testutil.NewMockLLMServer(t, []testutil.MockLLMResponse{
				testutil.AnthropicResponseWithTokens("Over", 3000, 3000),
			})
			setupRunTestAgent(t, "budget-toml", "name = \"budget-toml\"\nmodel = \"anthropic/claude-sonnet-4-20250514\"\n\n[budget]\nmax_tokens = 5\n")
			t.Setenv("ANTHROPIC_API_KEY", "test-key")
			t.Setenv("AXE_ANTHROPIC_BASE_URL", server.URL())
			buf := new(bytes.Buffer)
			errBuf := new(bytes.Buffer)
			rootCmd.SetOut(buf)
			rootCmd.SetErr(errBuf)
			rootCmd.SetArgs(tc.args)

			err := rootCmd.Execute()

			if got := server.RequestCount(); got != tc.wantRequests {
				t.Errorf("RequestCount = %d, want %d", got, tc.wantRequests)
			}
			// No row may reach the budget path: an explicit value replaces the
			// TOML budget of 5, and a negative one fails before any request.
			if got := errBuf.String(); strings.Contains(got, "budget exceeded:") {
				t.Errorf("stderr = %q, want no budget exceeded line", got)
			}
			if tc.wantCode == 0 {
				if err != nil {
					t.Fatalf("Execute() error = %v, want nil", err)
				}
				if got := buf.String(); got != tc.wantStdout {
					t.Errorf("stdout = %q, want %q", got, tc.wantStdout)
				}
				return
			}
			var exitErr *ExitError
			if !errors.As(err, &exitErr) {
				t.Fatalf("expected ExitError, got %T: %v", err, err)
			}
			if exitErr.Code != tc.wantCode {
				t.Errorf("exit code = %d, want %d", exitErr.Code, tc.wantCode)
			}
			if !strings.Contains(err.Error(), tc.wantErrText) {
				t.Errorf("error = %q, want it to contain %q", err.Error(), tc.wantErrText)
			}
			if got := buf.String(); got != "" {
				t.Errorf("stdout = %q, want empty", got)
			}
		})
	}
}
