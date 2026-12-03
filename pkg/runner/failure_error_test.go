package runner

import (
	"errors"
	"testing"

	"github.com/jrswab/axe/internal/agentrun"
	"github.com/jrswab/axe/internal/provider"
)

func TestFailureError_Causes(t *testing.T) {
	inner := errors.New("inner failure")
	tests := []struct {
		name       string
		cause      agentrun.Cause
		wantConfig bool
	}{
		{name: "config", cause: agentrun.CauseConfig, wantConfig: true},
		{name: "runtime", cause: agentrun.CauseRuntime},
		{name: "cancelled", cause: agentrun.CauseCancelled},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := failureError(&agentrun.Failure{Cause: tt.cause, Msg: "step failed", Err: inner})
			if tt.wantConfig {
				if !IsConfigError(err) {
					t.Fatalf("failureError() = %T, want *ConfigError", err)
				}
				ce := err.(*ConfigError)
				if ce.Msg != "step failed" {
					t.Errorf("Msg = %q, want %q", ce.Msg, "step failed")
				}
				if ce.Err != inner {
					t.Errorf("Err = %v, want %v", ce.Err, inner)
				}
			} else {
				if !IsRuntimeError(err) {
					t.Fatalf("failureError() = %T, want *RuntimeError", err)
				}
				re := err.(*RuntimeError)
				if re.Msg != "step failed" {
					t.Errorf("Msg = %q, want %q", re.Msg, "step failed")
				}
				if re.Err != inner {
					t.Errorf("Err = %v, want %v", re.Err, inner)
				}
			}
			if !errors.Is(err, inner) {
				t.Errorf("errors.Is(failureError(), inner) = false, want true")
			}
			if got, want := err.Error(), "step failed: inner failure"; got != want {
				t.Errorf("Error() = %q, want %q", got, want)
			}
		})
	}
}

// TestFailureError_ProviderCall checks that a provider-call failure goes
// through mapProviderError (D4), not the Msg/Err mapping.
func TestFailureError_ProviderCall(t *testing.T) {
	provErr := &provider.ProviderError{Category: provider.ErrCategoryServer, Message: "boom"}
	plain := errors.New("connection reset")
	tests := []struct {
		name    string
		err     error
		wantMsg string
	}{
		{name: "provider error", err: provErr, wantMsg: "provider server error: retry with backoff (boom)"},
		{name: "other error", err: plain, wantMsg: "provider call failed"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := failureError(&agentrun.Failure{Cause: agentrun.CauseRuntime, Err: tt.err, ProviderCall: true})
			if !IsRuntimeError(err) {
				t.Fatalf("failureError() = %T, want *RuntimeError", err)
			}
			re := err.(*RuntimeError)
			if re.Msg != tt.wantMsg {
				t.Errorf("Msg = %q, want %q", re.Msg, tt.wantMsg)
			}
			if !errors.Is(err, tt.err) {
				t.Errorf("errors.Is(failureError(), err) = false, want true")
			}
			if want := mapProviderError(tt.err).Error(); err.Error() != want {
				t.Errorf("Error() = %q, want mapProviderError text %q", err.Error(), want)
			}
		})
	}
}
