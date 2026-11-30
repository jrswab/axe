package runner

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// TestRun_ContextEndErrorsUnchanged pins the runner error, stdout and stderr
// of a run whose context ends at a deadline or by a caller cancel (D5): a
// RuntimeError wrapping the context error, never a budget error, and no
// output.
func TestRun_ContextEndErrorsUnchanged(t *testing.T) {
	const (
		deadlineText = "provider timeout error: retry with backoff (context deadline exceeded): timeout: context deadline exceeded"
		cancelText   = "provider timeout error: retry with backoff (context canceled): timeout: context canceled"
	)
	tests := []struct {
		name    string
		toml    string
		timeout int
		json    bool
		cancel  bool
		wantMsg string
		wantErr error
	}{
		{name: "Options.Timeout 1", timeout: 1, wantMsg: deadlineText, wantErr: context.DeadlineExceeded},
		{name: "Options.Timeout 1, JSON", timeout: 1, json: true, wantMsg: deadlineText, wantErr: context.DeadlineExceeded},
		{name: "Options.Timeout 1, tools", toml: "tools = [\"read_file\"]\n", timeout: 1, wantMsg: deadlineText, wantErr: context.DeadlineExceeded},
		{name: "TOML timeout 1", toml: "timeout = 1\n", wantMsg: deadlineText, wantErr: context.DeadlineExceeded},
		{name: "caller cancel", cancel: true, wantMsg: cancelText, wantErr: context.Canceled},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			setupTestEnv(t, "", "ce", "name = \"ce\"\nmodel = \"anthropic/claude-sonnet-4-20250514\"\n"+tc.toml)
			arrived := make(chan struct{}, 16)
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				_, _ = io.ReadAll(r.Body) // a read body lets the server see the client go away
				arrived <- struct{}{}
				select {
				case <-r.Context().Done():
				case <-time.After(8 * time.Second):
				}
			}))
			t.Cleanup(srv.Close)
			t.Setenv("ANTHROPIC_API_KEY", "k")
			t.Setenv("AXE_ANTHROPIC_BASE_URL", srv.URL)
			guard, cancelGuard := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancelGuard()
			ctx, cancel := context.WithCancel(guard)
			defer cancel()
			var stdout, stderr bytes.Buffer

			type runResult struct {
				res *Result
				err error
			}
			done := make(chan runResult, 1)
			start := time.Now()
			go func() {
				res, err := Run(ctx, Options{
					AgentName: "ce",
					Prompt:    "hi",
					Stdin:     strings.NewReader(""),
					Stdout:    &stdout,
					Stderr:    &stderr,
					Timeout:   tc.timeout,
					JSON:      tc.json,
				})
				done <- runResult{res, err}
			}()
			if tc.cancel {
				select {
				case <-arrived:
				case <-time.After(10 * time.Second):
					t.Fatal("no request arrived within 10s")
				}
				cancel()
			}
			// The wait outlasts the 10s guard, so a hung run ends at the guard
			// and fails the elapsed or error checks below rather than racing it.
			var got runResult
			select {
			case got = <-done:
			case <-time.After(15 * time.Second):
				t.Fatal("Run did not return within 15s")
			}
			elapsed := time.Since(start)
			if !tc.cancel && elapsed >= 5*time.Second {
				t.Errorf("Run took %v, want < 5s from a 1s timeout", elapsed)
			}

			if got.res != nil {
				t.Errorf("Result = %+v, want nil", got.res)
			}
			if !IsRuntimeError(got.err) || IsBudgetExceededError(got.err) {
				t.Fatalf("err = %T %v, want *RuntimeError", got.err, got.err)
			}
			if got.err.Error() != tc.wantMsg {
				t.Errorf("err = %q, want %q", got.err.Error(), tc.wantMsg)
			}
			if !errors.Is(got.err, tc.wantErr) {
				t.Errorf("errors.Is(err, %v) = false", tc.wantErr)
			}
			if stdout.Len() != 0 || stderr.Len() != 0 {
				t.Errorf("stdout = %q, stderr = %q, want both empty", stdout.String(), stderr.String())
			}
		})
	}
}
