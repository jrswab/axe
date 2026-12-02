package agentrun

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jrswab/axe/internal/agent"
	"github.com/jrswab/axe/internal/config"
	"github.com/jrswab/axe/internal/provider"
	"github.com/jrswab/axe/internal/testutil"
)

// cancelOnWriter is an io.Writer, safe for concurrent use, that calls cancel
// once everything written to it contains needle.
type cancelOnWriter struct {
	mu     sync.Mutex
	buf    bytes.Buffer
	needle string
	cancel context.CancelFunc
	done   bool
}

func (w *cancelOnWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	n, err := w.buf.Write(p)
	if !w.done && strings.Contains(w.buf.String(), w.needle) {
		w.done = true
		w.cancel()
	}
	return n, err
}

// TestEndedCause pins how a failure's cause reads once its context ended
// (D4): only runtime changes, a passed deadline wins over a cancel.
func TestEndedCause(t *testing.T) {
	past := time.Now().Add(-time.Second)
	tests := []struct {
		name  string
		ctx   func(t *testing.T) context.Context
		cause Cause
		want  Cause
	}{
		{
			name:  "runtime with a live context",
			ctx:   func(*testing.T) context.Context { return context.Background() },
			cause: CauseRuntime,
			want:  CauseRuntime,
		},
		{
			name: "config with an ended context",
			ctx: func(t *testing.T) context.Context {
				ctx, cancel := context.WithCancel(context.Background())
				cancel()
				return ctx
			},
			cause: CauseConfig,
			want:  CauseConfig,
		},
		{
			name: "passed deadline",
			ctx: func(t *testing.T) context.Context {
				ctx, cancel := context.WithDeadline(context.Background(), past)
				t.Cleanup(cancel)
				return ctx
			},
			cause: CauseRuntime,
			want:  CauseCeiling,
		},
		{
			name: "cancel with no deadline",
			ctx: func(t *testing.T) context.Context {
				ctx, cancel := context.WithCancel(context.Background())
				cancel()
				return ctx
			},
			cause: CauseRuntime,
			want:  CauseCancelled,
		},
		{
			name: "cancel with a future deadline",
			ctx: func(t *testing.T) context.Context {
				ctx, cancelDeadline := context.WithTimeout(context.Background(), time.Hour)
				t.Cleanup(cancelDeadline)
				ctx, cancel := context.WithCancel(ctx)
				cancel()
				return ctx
			},
			cause: CauseRuntime,
			want:  CauseCancelled,
		},
		{
			name: "parent past its deadline with a cancel child",
			ctx: func(t *testing.T) context.Context {
				parent, cancelParent := context.WithDeadline(context.Background(), past)
				t.Cleanup(cancelParent)
				ctx, cancel := context.WithCancel(parent)
				t.Cleanup(cancel)
				return ctx
			},
			cause: CauseRuntime,
			want:  CauseCeiling,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := endedCause(tc.ctx(t), tc.cause); got != tc.want {
				t.Errorf("endedCause = %q, want %q", got, tc.want)
			}
		})
	}
}

// causeEnv is one fresh setup of a TestRunNested_ContextEndCauses row.
type causeEnv struct {
	ctx      context.Context
	opts     Parent
	call     provider.ToolCall
	requests func() int32
}

// TestRunNested_ContextEndCauses pins a Nested Run's Outcome cause when its
// context ends, and that the call_agent text carries the cause line and
// advice (R4, D4).
func TestRunNested_ContextEndCauses(t *testing.T) {
	const (
		suffix      = ". You may retry or proceed without this result."
		ceilingSuf  = ". Retrying will not succeed; proceed without this result."
		deadlineTxt = `Error: sub-agent "h" failed (cause: ceiling) - timeout: context deadline exceeded` + ceilingSuf
	)

	// serve starts an Anthropic stand-in that counts requests and answers
	// through h.
	serve := func(t *testing.T, h func(w http.ResponseWriter, r *http.Request, n int32)) *atomic.Int32 {
		t.Helper()
		var count atomic.Int32
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = io.ReadAll(r.Body)
			h(w, r, count.Add(1))
		}))
		t.Cleanup(srv.Close)
		t.Setenv("ANTHROPIC_API_KEY", "k")
		t.Setenv("AXE_ANTHROPIC_BASE_URL", srv.URL)
		return &count
	}
	block := func(_ http.ResponseWriter, r *http.Request, _ int32) { <-r.Context().Done() }
	reply := func(w http.ResponseWriter, resp testutil.MockLLMResponse) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(resp.StatusCode)
		_, _ = io.WriteString(w, resp.Body)
	}
	guarded := func(t *testing.T) context.Context {
		guard, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		t.Cleanup(cancel)
		return guard
	}
	expired := func(t *testing.T) context.Context {
		ctx, cancel := context.WithDeadline(guarded(t), time.Now().Add(-time.Second))
		t.Cleanup(cancel)
		return ctx
	}
	parent := func(agentName string) Parent {
		return Parent{AllowedAgents: []string{agentName}, MaxDepth: 3, GlobalConfig: &config.GlobalConfig{}}
	}
	agent := func(t *testing.T, name, extra string) {
		t.Helper()
		writeToolTestAgent(t, setupToolTestAgentsDir(t), name, "name = \""+name+"\"\n"+nestedResultModel+extra)
	}
	mcpAgent := func(t *testing.T, method string) {
		t.Helper()
		stall := newMCPStallServer(t, method)
		agent(t, "h", "[[mcp_servers]]\nname = \"s\"\nurl = \""+stall.URL+"\"\ntransport = \"streamable-http\"\n")
	}

	tests := []struct {
		name       string
		setup      func(t *testing.T) causeEnv
		wantCause  Cause
		wantText   string // exact; empty when wantPrefix is used
		wantPrefix string // with the wrapper suffix
		wantReqs   int32  // -1 skips the check
		maxElapsed time.Duration
	}{
		{
			name: "own timeout expiry",
			setup: func(t *testing.T) causeEnv {
				agent(t, "h", "timeout = 1\n")
				n := serve(t, block)
				return causeEnv{ctx: guarded(t), opts: parent("h"), call: nestedCall("h"), requests: n.Load}
			},
			wantCause: CauseCeiling, wantText: deadlineTxt, wantReqs: 1, maxElapsed: 5 * time.Second,
		},
		{
			name: "per-call expiry",
			setup: func(t *testing.T) causeEnv {
				agent(t, "h", "")
				n := serve(t, block)
				opts := parent("h")
				opts.Timeout = 1
				return causeEnv{ctx: guarded(t), opts: opts, call: nestedCall("h"), requests: n.Load}
			},
			wantCause: CauseCeiling, wantText: deadlineTxt, wantReqs: 1, maxElapsed: 5 * time.Second,
		},
		{
			name: "inherited parent deadline",
			setup: func(t *testing.T) causeEnv {
				agent(t, "h", "")
				n := serve(t, block)
				ctx, cancel := context.WithTimeout(guarded(t), time.Second)
				t.Cleanup(cancel)
				return causeEnv{ctx: ctx, opts: parent("h"), call: nestedCall("h"), requests: n.Load}
			},
			wantCause: CauseCeiling, wantText: deadlineTxt, wantReqs: 1, maxElapsed: 5 * time.Second,
		},
		{
			name: "expired at dispatch",
			setup: func(t *testing.T) causeEnv {
				agent(t, "h", "")
				n := serve(t, block)
				return causeEnv{ctx: expired(t), opts: parent("h"), call: nestedCall("h"), requests: n.Load}
			},
			wantCause: CauseCeiling, wantText: deadlineTxt, wantReqs: 0, maxElapsed: 5 * time.Second,
		},
		{
			name: "deadline passes during a tool",
			setup: func(t *testing.T) causeEnv {
				agent(t, "h", "tools = [\"run_command\"]\n")
				toolUse := testutil.AnthropicToolUseResponse("running", []testutil.MockToolCall{
					{ID: "rc1", Name: "run_command", Input: map[string]string{"command": "sleep 2; echo done"}},
				})
				n := serve(t, func(w http.ResponseWriter, r *http.Request, i int32) {
					if i == 1 {
						reply(w, toolUse)
						return
					}
					<-r.Context().Done()
				})
				opts := parent("h")
				opts.Timeout = 1
				return causeEnv{ctx: guarded(t), opts: opts, call: nestedCall("h"), requests: n.Load}
			},
			wantCause: CauseCeiling, wantText: deadlineTxt + "\nPartial result:\nrunning", wantReqs: 1, maxElapsed: 5 * time.Second,
		},
		{
			name: "cancelled during call",
			setup: func(t *testing.T) causeEnv {
				agent(t, "h", "")
				ctx, cancel := context.WithCancel(guarded(t))
				t.Cleanup(cancel)
				// The server cancels the run once the request arrives.
				n := serve(t, func(_ http.ResponseWriter, r *http.Request, _ int32) {
					cancel()
					<-r.Context().Done()
				})
				return causeEnv{ctx: ctx, opts: parent("h"), call: nestedCall("h"), requests: n.Load}
			},
			wantCause:  CauseCancelled,
			wantText:   `Error: sub-agent "h" failed (cause: cancelled) - timeout: context canceled. The run was cancelled.`,
			wantReqs:   1,
			maxElapsed: 5 * time.Second,
		},
		{
			name: "cancelled during backoff",
			setup: func(t *testing.T) causeEnv {
				agent(t, "r", "[retry]\nmax_retries = 3\nbackoff = \"fixed\"\ninitial_delay_ms = 5000\nmax_delay_ms = 5000\n")
				limited := testutil.AnthropicErrorResponse(http.StatusTooManyRequests, "rate_limit_error", "slow down")
				n := serve(t, func(w http.ResponseWriter, _ *http.Request, _ int32) { reply(w, limited) })
				ctx, cancel := context.WithCancel(guarded(t))
				t.Cleanup(cancel)
				opts := parent("r")
				opts.Verbose = true
				opts.Stderr = &cancelOnWriter{needle: "[retry] Attempt", cancel: cancel}
				return causeEnv{ctx: ctx, opts: opts, call: nestedCall("r"), requests: n.Load}
			},
			wantCause:  CauseCancelled,
			wantText:   `Error: sub-agent "r" failed (cause: cancelled) - context canceled. The run was cancelled.`,
			wantReqs:   1,
			maxElapsed: 3 * time.Second,
		},
		{
			name: "provider error, live context",
			setup: func(t *testing.T) causeEnv {
				agent(t, "h", "")
				boom := testutil.AnthropicErrorResponse(http.StatusInternalServerError, "api_error", "boom")
				n := serve(t, func(w http.ResponseWriter, _ *http.Request, _ int32) { reply(w, boom) })
				return causeEnv{ctx: guarded(t), opts: parent("h"), call: nestedCall("h"), requests: n.Load}
			},
			wantCause: CauseRuntime,
			wantText:  `Error: sub-agent "h" failed (cause: runtime) - server: boom` + suffix,
			wantReqs:  -1,
		},
		{
			name: "load failure, expired context",
			setup: func(t *testing.T) causeEnv {
				agent(t, "h", "")
				n := serve(t, block)
				return causeEnv{ctx: expired(t), opts: parent("missing"), call: nestedCall("missing"), requests: n.Load}
			},
			wantCause: CauseConfig,
			wantText:  `Error: sub-agent "missing" failed (cause: config) - failed to load agent "missing": agent config not found: missing` + ceilingSuf,
			wantReqs:  0,
		},
		{
			name: "MCP connect stalls",
			setup: func(t *testing.T) causeEnv {
				mcpAgent(t, "initialize")
				n := serve(t, block)
				opts := parent("h")
				opts.Timeout = 1
				return causeEnv{ctx: guarded(t), opts: opts, call: nestedCall("h"), requests: n.Load}
			},
			wantCause:  CauseCeiling,
			wantPrefix: `Error: sub-agent "h" failed (cause: ceiling) - failed to connect MCP server "s": `,
			wantReqs:   0,
			maxElapsed: 5 * time.Second,
		},
		{
			name: "MCP list stalls",
			setup: func(t *testing.T) causeEnv {
				mcpAgent(t, "tools/list")
				n := serve(t, block)
				opts := parent("h")
				opts.Timeout = 1
				return causeEnv{ctx: guarded(t), opts: opts, call: nestedCall("h"), requests: n.Load}
			},
			wantCause:  CauseCeiling,
			wantPrefix: `Error: sub-agent "h" failed (cause: ceiling) - failed to list MCP tools from "s": `,
			wantReqs:   0,
			maxElapsed: 5 * time.Second,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			check := func(t *testing.T, env causeEnv, start time.Time) {
				t.Helper()
				if elapsed := time.Since(start); tc.maxElapsed > 0 && elapsed >= tc.maxElapsed {
					t.Errorf("elapsed = %v, want under %v", elapsed, tc.maxElapsed)
				}
				if tc.wantReqs >= 0 {
					if got := env.requests(); got != tc.wantReqs {
						t.Errorf("LLM requests = %d, want %d", got, tc.wantReqs)
					}
				}
			}
			t.Run("outcome", func(t *testing.T) {
				env := tc.setup(t)
				start := time.Now()
				o, plain := runNested(env.ctx, env.call, env.opts)
				check(t, env, start)
				if plain != nil {
					t.Fatalf("runNested returned a plain result %+v", *plain)
				}
				if o.Cause != tc.wantCause {
					t.Errorf("Cause = %q, want %q (err %v)", o.Cause, tc.wantCause, o.Err)
				}
			})
			t.Run("text", func(t *testing.T) {
				env := tc.setup(t)
				start := time.Now()
				result := CallAgent(env.ctx, env.call, env.opts)
				check(t, env, start)
				if !result.IsError {
					t.Errorf("IsError = false, want true (content %q)", result.Content)
				}
				if tc.wantPrefix != "" {
					if !strings.HasPrefix(result.Content, tc.wantPrefix) || !strings.HasSuffix(result.Content, ceilingSuf) {
						t.Errorf("Content = %q, want prefix %q and suffix %q", result.Content, tc.wantPrefix, ceilingSuf)
					}
					return
				}
				if result.Content != tc.wantText {
					t.Errorf("Content = %q\nwant      %q", result.Content, tc.wantText)
				}
			})
		})
	}
}

// TestRun_ContextEndCauses pins a top-level run's Outcome cause when its
// context ends: a passed deadline is ceiling and an explicit cancel is
// cancelled, with the Failure the runner reports unchanged (R4, D4, D5).
func TestRun_ContextEndCauses(t *testing.T) {
	const model = "model = \"anthropic/claude-sonnet-4-20250514\"\n"
	tests := []struct {
		name      string
		toml      string
		timeout   int
		mcp       bool // Spec.MCPServers holds a server that stalls on initialize
		cancelOn  bool // the server cancels the run when the request arrives
		wantCause Cause
		wantErr   error
		wantMsg   string // checked when set; otherwise Err.ProviderCall must be true
	}{
		{name: "explicit Spec.Timeout", timeout: 1, wantCause: CauseCeiling, wantErr: context.DeadlineExceeded},
		{name: "TOML timeout", toml: "timeout = 1\n", wantCause: CauseCeiling, wantErr: context.DeadlineExceeded},
		{name: "tools", toml: "tools = [\"read_file\"]\n", timeout: 1, wantCause: CauseCeiling, wantErr: context.DeadlineExceeded},
		{name: "caller cancel", cancelOn: true, wantCause: CauseCancelled, wantErr: context.Canceled},
		{name: "MCP connect stalls", timeout: 1, mcp: true, wantCause: CauseCeiling, wantErr: context.DeadlineExceeded, wantMsg: `failed to connect MCP server "s"`},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			setupTestEnv(t, nestedRunConfig, "p", "name = \"p\"\n"+model+tc.toml)
			guard, cancelGuard := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancelGuard()
			ctx, cancel := context.WithCancel(guard)
			defer cancel()
			srv := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
				_, _ = io.ReadAll(r.Body)
				if tc.cancelOn {
					cancel()
				}
				<-r.Context().Done()
			}))
			t.Cleanup(srv.Close)
			t.Setenv("AXE_ANTHROPIC_BASE_URL", srv.URL)
			var servers []agent.MCPServerConfig
			if tc.mcp {
				stall := newMCPStallServer(t, "initialize")
				servers = []agent.MCPServerConfig{{Name: "s", URL: stall.URL, Transport: "streamable-http"}}
			}

			start := time.Now()
			o := Run(ctx, Spec{
				AgentName:  "p",
				Prompt:     "hello",
				Stdin:      strings.NewReader(""),
				Stderr:     io.Discard,
				Timeout:    tc.timeout,
				MCPServers: servers,
				Construct:  realAnthropic,
			})
			elapsed := time.Since(start)

			if elapsed >= 5*time.Second {
				t.Errorf("elapsed = %v, want under 5s", elapsed)
			}
			if o.Cause != tc.wantCause {
				t.Errorf("Cause = %q, want %q (err %v)", o.Cause, tc.wantCause, o.Err)
			}
			if o.Err == nil {
				t.Fatalf("Err = nil, want a Failure")
			}
			if !errors.Is(o.Err, tc.wantErr) {
				t.Errorf("Err = %v, want errors.Is(%v)", o.Err, tc.wantErr)
			}
			if tc.wantMsg != "" {
				if o.Err.Msg != tc.wantMsg {
					t.Errorf("Err.Msg = %q, want %q", o.Err.Msg, tc.wantMsg)
				}
			} else if !o.Err.ProviderCall {
				t.Errorf("Err.ProviderCall = false, want true (err %v)", o.Err)
			}
		})
	}
}
