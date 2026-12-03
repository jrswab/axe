package agent

import (
	"bytes"
	"io"
	"testing"

	"github.com/jrswab/axe/internal/provider"
)

func TestRetryConfig_ProviderRetry(t *testing.T) {
	var buf bytes.Buffer
	tests := []struct {
		name    string
		retry   RetryConfig
		verbose bool
		stderr  io.Writer
		want    provider.RetryConfig
	}{
		{name: "zero_value_single_attempt", want: provider.RetryConfig{}},
		{
			name:    "all_fields_copied",
			retry:   RetryConfig{MaxRetries: 2, Backoff: "linear", InitialDelayMs: 10, MaxDelayMs: 50},
			verbose: true,
			stderr:  &buf,
			want:    provider.RetryConfig{MaxRetries: 2, Backoff: "linear", InitialDelayMs: 10, MaxDelayMs: 50, Verbose: true, Stderr: &buf},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := tt.retry.ProviderRetry(tt.verbose, tt.stderr); got != tt.want {
				t.Errorf("ProviderRetry() = %+v, want %+v", got, tt.want)
			}
		})
	}
}
