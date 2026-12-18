package cmd

import (
	"bytes"
	"errors"
	"path/filepath"
	"strings"
	"testing"
)

// TestGC_ProviderConnectionErrors checks gc's exit codes and messages for
// provider setup failures: a missing setting exits 2, an unknown provider 1.
func TestGC_ProviderConnectionErrors(t *testing.T) {
	tests := []struct {
		name      string
		model     string
		env       map[string]string
		wantCode  int
		wantExact string
		wantSub   string
	}{
		{
			name:      "missing api key",
			model:     "anthropic/claude-sonnet-4-20250514",
			env:       map[string]string{"ANTHROPIC_API_KEY": ""},
			wantCode:  2,
			wantExact: `API key for provider "anthropic" is not configured (set ANTHROPIC_API_KEY or add to config.toml)`,
		},
		{
			name:      "missing bedrock region",
			model:     "bedrock/claude-test-model",
			env:       map[string]string{"AWS_REGION": "", "AWS_DEFAULT_REGION": "", "AXE_BEDROCK_REGION": ""},
			wantCode:  2,
			wantExact: `region for provider "bedrock" is not configured (set AWS_REGION or add to config.toml)`,
		},
		{
			name:     "unknown provider",
			model:    "fakeprovider/x",
			wantCode: 1,
			wantSub:  `unsupported provider "fakeprovider": supported providers are`,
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

			rootCmd.SetOut(new(bytes.Buffer))
			rootCmd.SetErr(new(bytes.Buffer))
			rootCmd.SetArgs([]string{"gc", "gc-conn"})

			err := rootCmd.Execute()
			var exitErr *ExitError
			if !errors.As(err, &exitErr) {
				t.Fatalf("expected ExitError, got %T: %v", err, err)
			}
			if exitErr.Code != tt.wantCode {
				t.Errorf("exit code = %d, want %d", exitErr.Code, tt.wantCode)
			}
			if tt.wantExact != "" && exitErr.Err.Error() != tt.wantExact {
				t.Errorf("error = %q, want %q", exitErr.Err.Error(), tt.wantExact)
			}
			if tt.wantSub != "" && !strings.Contains(exitErr.Err.Error(), tt.wantSub) {
				t.Errorf("error = %q, want it to contain %q", exitErr.Err.Error(), tt.wantSub)
			}
		})
	}
}
