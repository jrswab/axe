package agentrun

import (
	"errors"
	"fmt"
	"testing"

	"github.com/jrswab/axe/internal/envinterp"
	"github.com/jrswab/axe/internal/mcpclient"
)

func TestClassifyConnectError(t *testing.T) {
	tests := []struct {
		name string
		err  error
		want Cause
	}{
		{name: "unset env sentinel", err: fmt.Errorf("header %q: %w", "A", envinterp.ErrUnsetEnv), want: CauseConfig},
		{name: "unsupported transport type", err: &mcpclient.UnsupportedTransportError{Transport: "x"}, want: CauseConfig},
		{name: "wrapped unsupported transport type", err: fmt.Errorf("wrap: %w", &mcpclient.UnsupportedTransportError{Transport: "x"}), want: CauseConfig},
		{name: "environment variable text fallback", err: errors.New("environment variable FOO missing"), want: CauseConfig},
		{name: "unsupported transport text fallback", err: errors.New("unsupported MCP transport \"x\""), want: CauseConfig},
		{name: "connection refused", err: errors.New("dial tcp: connection refused"), want: CauseRuntime},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := classifyConnectError(tt.err); got != tt.want {
				t.Errorf("classifyConnectError(%q) = %q, want %q", tt.err, got, tt.want)
			}
		})
	}
}
