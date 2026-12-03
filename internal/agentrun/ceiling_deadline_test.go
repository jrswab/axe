package agentrun

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jrswab/axe/internal/budget"
	"github.com/jrswab/axe/internal/config"
	"github.com/jrswab/axe/internal/provider"
	"github.com/jrswab/axe/internal/testutil"
	"github.com/jrswab/axe/internal/tool"
)

// deadlineProvider is a Send-only fake, safe for concurrent use, that records
// each request and its context's deadline and answers through fn.
type deadlineProvider struct {
	fn        func(*provider.Request) (*provider.Response, error)
	mu        sync.Mutex
	requests  []provider.Request
	deadlines []time.Time // zero when the context had no deadline
}

func (p *deadlineProvider) Send(ctx context.Context, req *provider.Request) (*provider.Response, error) {
	cp := *req
	cp.Messages = append([]provider.Message(nil), req.Messages...)
	d, _ := ctx.Deadline()
	p.mu.Lock()
	p.requests = append(p.requests, cp)
	p.deadlines = append(p.deadlines, d)
	p.mu.Unlock()
	return p.fn(&cp)
}

// Requests returns a copy of the recorded requests.
func (p *deadlineProvider) Requests() []provider.Request {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]provider.Request(nil), p.requests...)
}

// Deadlines returns a copy of the recorded deadlines.
func (p *deadlineProvider) Deadlines() []time.Time {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]time.Time(nil), p.deadlines...)
}

// TestCallAgent_NoNestedDefaultDeadline pins that a Nested Run with no
// per-call, own or parent limit gets no deadline: there is no 120 s nested
// default (R2).
func TestCallAgent_NoNestedDefaultDeadline(t *testing.T) {
	parentDeadline := time.Now().Add(30 * time.Second)
	tests := []struct {
		name string
		ctx  func(t *testing.T) context.Context
		want time.Time
	}{
		{
			name: "no parent deadline",
			ctx:  func(*testing.T) context.Context { return context.Background() },
		},
		{
			name: "parent deadline",
			ctx: func(t *testing.T) context.Context {
				ctx, cancel := context.WithDeadline(context.Background(), parentDeadline)
				t.Cleanup(cancel)
				return ctx
			},
			want: parentDeadline,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			agentsDir := setupToolTestAgentsDir(t)
			writeToolTestAgent(t, agentsDir, "h", "name = \"h\"\n"+nestedResultModel)
			t.Setenv("ANTHROPIC_API_KEY", "k")
			dp := &deadlineProvider{fn: func(*provider.Request) (*provider.Response, error) {
				return &provider.Response{Content: "final", StopReason: "end_turn"}, nil
			}}

			result := CallAgent(tc.ctx(t), nestedCall("h"), Parent{
				AllowedAgents: []string{"h"},
				MaxDepth:      3,
				Timeout:       0,
				GlobalConfig:  &config.GlobalConfig{},
				Construct:     constructing(dp),
			})

			if result.IsError || result.Content != "final" {
				t.Errorf("result = {IsError: %v, Content: %q}, want {IsError: false, Content: %q}", result.IsError, result.Content, "final")
			}
			got := dp.Deadlines()
			if len(got) != 1 {
				t.Fatalf("requests = %d, want 1", len(got))
			}
			if !got[0].Equal(tc.want) {
				t.Errorf("recorded deadline = %v, want %v (zero means none)", got[0], tc.want)
			}
		})
	}
}

// TestCallAgent_ZeroOwnSettingsNeverTighten pins that a sub-agent whose own
// timeout, max_depth, per-call timeout and budget are all 0 runs with exactly
// what its parent allows (D1).
func TestCallAgent_ZeroOwnSettingsNeverTighten(t *testing.T) {
	agentsDir := setupToolTestAgentsDir(t)
	writeToolTestAgent(t, agentsDir, "h", "name = \"h\"\n"+nestedResultModel+
		"timeout = 0\nsub_agents = [\"g\"]\ntools = [\"read_file\"]\n"+
		"[sub_agents_config]\nmax_depth = 0\ntimeout = 0\n[budget]\nmax_tokens = 0\n")
	t.Setenv("ANTHROPIC_API_KEY", "k")
	var mu sync.Mutex
	n := 0
	dp := &deadlineProvider{fn: func(*provider.Request) (*provider.Response, error) {
		mu.Lock()
		n++
		i := n
		mu.Unlock()
		text := "t1"
		if i > 1 {
			text = "t2"
		}
		return &provider.Response{
			Content:      text,
			StopReason:   "tool_use",
			InputTokens:  10,
			OutputTokens: 20,
			ToolCalls: []provider.ToolCall{
				{ID: "rf-" + text, Name: "read_file", Arguments: map[string]string{"path": "x.txt"}},
			},
		}, nil
	}}
	deadline := time.Now().Add(30 * time.Second)
	ctx, cancel := context.WithDeadline(context.Background(), deadline)
	defer cancel()

	result := CallAgent(ctx, nestedCall("h"), Parent{
		AllowedAgents: []string{"h"},
		Depth:         0,
		MaxDepth:      3,
		BudgetTracker: budget.New(50),
		GlobalConfig:  &config.GlobalConfig{},
		Construct:     constructing(dp),
	})

	want := "Error: sub-agent \"h\" failed (cause: ceiling) - budget exceeded. Retrying will not succeed; proceed without this result.\nPartial result:\nt2"
	if !result.IsError || result.Content != want {
		t.Errorf("result = {IsError: %v, Content: %q}, want {IsError: true, Content: %q}", result.IsError, result.Content, want)
	}
	reqs := dp.Requests()
	if len(reqs) != 2 {
		t.Fatalf("requests = %d, want 2", len(reqs))
	}
	var names []string
	for _, tl := range reqs[0].Tools {
		names = append(names, tl.Name)
	}
	if !slices.Contains(names, tool.CallAgentToolName) {
		t.Errorf("first request tools = %v, want call_agent offered (remaining 2)", names)
	}
	for i, d := range dp.Deadlines() {
		if !d.Equal(deadline) {
			t.Errorf("request %d deadline = %v, want %v", i, d, deadline)
		}
	}
}

// TestCallAgent_ExplicitLargerTimeoutNeverLoosens pins that a sub-agent's own
// larger timeout never outlasts the per-call value or the time its parent
// has left (R2).
func TestCallAgent_ExplicitLargerTimeoutNeverLoosens(t *testing.T) {
	tests := []struct {
		name    string
		timeout int
		ctx     func(guard context.Context, t *testing.T) context.Context
	}{
		{
			name:    "under per-call 1",
			timeout: 1,
			ctx:     func(guard context.Context, _ *testing.T) context.Context { return guard },
		},
		{
			name: "under parent with 1 s left",
			ctx: func(guard context.Context, t *testing.T) context.Context {
				ctx, cancel := context.WithTimeout(guard, time.Second)
				t.Cleanup(cancel)
				return ctx
			},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			agentsDir := setupToolTestAgentsDir(t)
			writeToolTestAgent(t, agentsDir, "h", "name = \"h\"\n"+nestedResultModel+"system_prompt = \"ROLE-H\"\ntimeout = 100\n")
			srv := blockingAgentServer(t, "ROLE-H", nil)
			t.Setenv("ANTHROPIC_API_KEY", "k")
			t.Setenv("AXE_ANTHROPIC_BASE_URL", srv.URL)
			guard, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()

			start := time.Now()
			result := CallAgent(tc.ctx(guard, t), nestedCall("h"), Parent{
				AllowedAgents: []string{"h"},
				MaxDepth:      3,
				Timeout:       tc.timeout,
				GlobalConfig:  &config.GlobalConfig{},
			})
			elapsed := time.Since(start)

			if !result.IsError || !strings.HasPrefix(result.Content, "Error: sub-agent ") || !strings.Contains(result.Content, "context deadline exceeded") {
				t.Errorf("result = {IsError: %v, Content: %q}, want a wrapped context deadline exceeded failure", result.IsError, result.Content)
			}
			if elapsed >= 5*time.Second {
				t.Errorf("elapsed = %v, want under 5s", elapsed)
			}
		})
	}
}

// TestRun_TopLevelDeadlineReachesDescendants pins that the top-level timeout,
// explicit or from TOML, bounds a grandchild with no limits of its own (R2),
// and that the top-level Outcome then reports ceiling (R4).
func TestRun_TopLevelDeadlineReachesDescendants(t *testing.T) {
	tests := []struct {
		name    string
		toml    string
		timeout int
	}{
		{name: "explicit Spec.Timeout", timeout: 1},
		{name: "TOML timeout", toml: "timeout = 1\n"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			setupNestedRun(t,
				"name = \"p\"\n"+nestedResultModel+"system_prompt = \"ROLE-P\"\nsub_agents = [\"c\"]\n"+tc.toml,
				map[string]string{
					"c": "name = \"c\"\n" + nestedResultModel + "system_prompt = \"ROLE-C\"\nsub_agents = [\"g\"]\n",
					"g": "name = \"g\"\n" + nestedResultModel + "system_prompt = \"ROLE-G\"\n",
				},
			)
			srv := blockingAgentServer(t, "ROLE-G", map[string][]testutil.MockLLMResponse{
				"ROLE-P": {delegateTo("c"), testutil.AnthropicResponse("p done")},
				"ROLE-C": {delegateTo("g"), testutil.AnthropicResponse("c done")},
			})
			t.Setenv("AXE_ANTHROPIC_BASE_URL", srv.URL)
			guard, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()

			start := time.Now()
			o := Run(guard, Spec{
				AgentName: "p",
				Prompt:    "hello",
				Stdin:     strings.NewReader(""),
				Stderr:    io.Discard,
				Timeout:   tc.timeout,
				Construct: realAnthropic,
			})
			elapsed := time.Since(start)

			if elapsed >= 5*time.Second {
				t.Errorf("elapsed = %v, want under 5s", elapsed)
			}
			if o.Cause == CauseOK {
				t.Errorf("Cause = ok (text %q), want a failure", o.Text)
			}
			if o.Cause != CauseCeiling {
				t.Errorf("Cause = %q, want %q (err %v)", o.Cause, CauseCeiling, o.Err)
			}
			if o.Err == nil || !errors.Is(o.Err, context.DeadlineExceeded) {
				t.Errorf("Err = %v, want errors.Is(context.DeadlineExceeded)", o.Err)
			}
		})
	}
}

// TestRun_SequentialCallTimersStartPerCall pins that each call of a
// sequential batch gets its own per-call timer (D3): two 2.5 s calls under a
// 4 s per-call timeout both succeed, though together they outlast it.
func TestRun_SequentialCallTimersStartPerCall(t *testing.T) {
	setupNestedRun(t,
		"name = \"p\"\n"+nestedResultModel+"system_prompt = \"ROLE-P\"\nsub_agents = [\"a\", \"b\"]\n[sub_agents_config]\nparallel = false\ntimeout = 4\n",
		map[string]string{
			"a": "name = \"a\"\n" + nestedResultModel + "system_prompt = \"ROLE-A\"\n",
			"b": "name = \"b\"\n" + nestedResultModel + "system_prompt = \"ROLE-B\"\n",
		},
	)
	parentReplies := []testutil.MockLLMResponse{
		testutil.AnthropicToolUseResponse("Delegating", []testutil.MockToolCall{
			{ID: "ca-a", Name: tool.CallAgentToolName, Input: map[string]string{"agent": "a", "task": "T"}},
			{ID: "ca-b", Name: tool.CallAgentToolName, Input: map[string]string{"agent": "b", "task": "T"}},
		}),
		testutil.AnthropicResponse("p done"),
	}
	var mu sync.Mutex
	next := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		var reply testutil.MockLLMResponse
		switch {
		case strings.Contains(string(body), "ROLE-A"), strings.Contains(string(body), "ROLE-B"):
			select {
			case <-time.After(2500 * time.Millisecond):
			case <-r.Context().Done():
				return
			}
			text := "a done"
			if strings.Contains(string(body), "ROLE-B") {
				text = "b done"
			}
			reply = testutil.AnthropicResponse(text)
		case strings.Contains(string(body), "ROLE-P"):
			mu.Lock()
			i := next
			next++
			mu.Unlock()
			if i >= len(parentReplies) {
				t.Errorf("unexpected parent request #%d", i+1)
				http.Error(w, "unexpected", http.StatusInternalServerError)
				return
			}
			reply = parentReplies[i]
		default:
			t.Errorf("request matched no agent: %s", body)
			http.Error(w, "unknown agent", http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(reply.StatusCode)
		_, _ = io.WriteString(w, reply.Body)
	}))
	t.Cleanup(srv.Close)
	t.Setenv("AXE_ANTHROPIC_BASE_URL", srv.URL)
	guard, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	start := time.Now()
	o := Run(guard, Spec{
		AgentName: "p",
		Prompt:    "hello",
		Stdin:     strings.NewReader(""),
		Stderr:    io.Discard,
		Construct: realAnthropic,
	})
	elapsed := time.Since(start)

	if o.Cause != CauseOK {
		t.Fatalf("Cause = %q, want ok (err %v)", o.Cause, o.Err)
	}
	if len(o.Calls) != 2 {
		t.Fatalf("Calls = %+v, want two call_agent calls", o.Calls)
	}
	for i, want := range []string{"a done", "b done"} {
		if c := o.Calls[i]; c.IsError || c.Output != want {
			t.Errorf("Calls[%d] = {IsError: %v, Output: %q}, want {IsError: false, Output: %q}", i, c.IsError, c.Output, want)
		}
	}
	if elapsed < 5*time.Second || elapsed >= 10*time.Second {
		t.Errorf("elapsed = %v, want at least 5s and under 10s", elapsed)
	}
}

// TestCallAgent_OwnTimeoutTightens pins that a sub-agent's own timeout bounds
// its run when no per-call value applies (R2).
func TestCallAgent_OwnTimeoutTightens(t *testing.T) {
	agentsDir := setupToolTestAgentsDir(t)
	writeToolTestAgent(t, agentsDir, "h", "name = \"h\"\n"+nestedResultModel+"system_prompt = \"ROLE-H\"\ntimeout = 1\n")
	srv := blockingAgentServer(t, "ROLE-H", nil)
	t.Setenv("ANTHROPIC_API_KEY", "k")
	t.Setenv("AXE_ANTHROPIC_BASE_URL", srv.URL)
	guard, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	start := time.Now()
	result := CallAgent(guard, nestedCall("h"), Parent{
		AllowedAgents: []string{"h"},
		MaxDepth:      3,
		Timeout:       0,
		GlobalConfig:  &config.GlobalConfig{},
	})
	elapsed := time.Since(start)

	if !result.IsError || !strings.HasPrefix(result.Content, "Error: sub-agent ") || !strings.Contains(result.Content, "context deadline exceeded") {
		t.Errorf("result = {IsError: %v, Content: %q}, want a wrapped context deadline exceeded failure", result.IsError, result.Content)
	}
	if elapsed >= 5*time.Second {
		t.Errorf("elapsed = %v, want under 5s", elapsed)
	}
}

// TestRun_PerCallOnlyAtDirectParent pins that each agent's
// sub_agents_config.timeout applies to its own direct sub-agents: a
// grandchild gets its parent's 1 s, not the top level's 100 s (R2).
func TestRun_PerCallOnlyAtDirectParent(t *testing.T) {
	setupNestedRun(t,
		"name = \"p\"\n"+nestedResultModel+"system_prompt = \"ROLE-P\"\nsub_agents = [\"c\"]\n[sub_agents_config]\ntimeout = 100\n",
		map[string]string{
			"c": "name = \"c\"\n" + nestedResultModel + "system_prompt = \"ROLE-C\"\nsub_agents = [\"g\"]\n[sub_agents_config]\ntimeout = 1\n",
			"g": "name = \"g\"\n" + nestedResultModel + "system_prompt = \"ROLE-G\"\n",
		},
	)
	replies := map[string][]testutil.MockLLMResponse{
		"ROLE-P": {delegateTo("c"), testutil.AnthropicResponse("p done")},
		"ROLE-C": {delegateTo("g"), testutil.AnthropicResponse("c done")},
	}
	var mu sync.Mutex
	bodies := map[string][]string{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		body := string(raw)
		marker := ""
		for _, m := range []string{"ROLE-P", "ROLE-C", "ROLE-G"} {
			if strings.Contains(body, m) {
				marker = m
				break
			}
		}
		if marker == "" {
			t.Errorf("request matched no agent: %s", body)
			http.Error(w, "unknown agent", http.StatusInternalServerError)
			return
		}
		mu.Lock()
		i := len(bodies[marker])
		bodies[marker] = append(bodies[marker], body)
		mu.Unlock()
		if marker == "ROLE-G" {
			<-r.Context().Done()
			return
		}
		queue := replies[marker]
		if i >= len(queue) {
			t.Errorf("unexpected request #%d for %s", i+1, marker)
			http.Error(w, "unexpected", http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(queue[i].StatusCode)
		_, _ = io.WriteString(w, queue[i].Body)
	}))
	t.Cleanup(srv.Close)
	t.Setenv("AXE_ANTHROPIC_BASE_URL", srv.URL)
	guard, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	start := time.Now()
	o := Run(guard, Spec{
		AgentName: "p",
		Prompt:    "hello",
		Stdin:     strings.NewReader(""),
		Stderr:    io.Discard,
		Construct: realAnthropic,
	})
	elapsed := time.Since(start)

	if elapsed >= 5*time.Second {
		t.Errorf("elapsed = %v, want under 5s", elapsed)
	}
	if o.Cause != CauseOK {
		t.Fatalf("Cause = %q, want ok (err %v)", o.Cause, o.Err)
	}
	if len(o.Calls) == 0 {
		t.Fatalf("Calls is empty, want the call_agent record")
	}
	if c := o.Calls[0]; c.IsError || c.Output != "c done" {
		t.Errorf("Calls[0] = {IsError: %v, Output: %q}, want {IsError: false, Output: %q}", c.IsError, c.Output, "c done")
	}
	mu.Lock()
	cBodies := append([]string(nil), bodies["ROLE-C"]...)
	mu.Unlock()
	if len(cBodies) != 2 {
		t.Fatalf("c requests = %d, want 2", len(cBodies))
	}
	got := anthropicToolResults(t, cBodies[1])["ca-g"]
	if !got.IsError || !strings.HasPrefix(got.Content, "Error: sub-agent ") || !strings.Contains(got.Content, "context deadline exceeded") {
		t.Errorf("c's call_agent result = %+v, want a wrapped context deadline exceeded failure", got)
	}
}

// TestCallAgent_RetriesWithinOwnTimeout pins that retry backoff stays within
// the sub-agent's own timeout (R2).
func TestCallAgent_RetriesWithinOwnTimeout(t *testing.T) {
	agentsDir := setupToolTestAgentsDir(t)
	writeToolTestAgent(t, agentsDir, "h", "name = \"h\"\n"+nestedResultModel+"timeout = 1\n"+
		"[retry]\nmax_retries = 3\nbackoff = \"fixed\"\ninitial_delay_ms = 5000\nmax_delay_ms = 5000\n")
	rateLimited := testutil.AnthropicErrorResponse(http.StatusTooManyRequests, "rate_limit_error", "slow down")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(rateLimited.StatusCode)
		_, _ = io.WriteString(w, rateLimited.Body)
	}))
	t.Cleanup(srv.Close)
	t.Setenv("ANTHROPIC_API_KEY", "k")
	t.Setenv("AXE_ANTHROPIC_BASE_URL", srv.URL)
	guard, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	start := time.Now()
	result := CallAgent(guard, nestedCall("h"), Parent{
		AllowedAgents: []string{"h"},
		MaxDepth:      3,
		Timeout:       0,
		GlobalConfig:  &config.GlobalConfig{},
	})
	elapsed := time.Since(start)

	if !result.IsError || !strings.HasPrefix(result.Content, "Error: sub-agent ") {
		t.Errorf("result = {IsError: %v, Content: %q}, want a wrapped failure", result.IsError, result.Content)
	}
	if elapsed >= 5*time.Second {
		t.Errorf("elapsed = %v, want under 5s", elapsed)
	}
}

// newMCPStallServer proxies to a working MCP test server, except that a
// JSON-RPC request whose body names method blocks until its context ends or
// 10 s pass.
func newMCPStallServer(t *testing.T, method string) *httptest.Server {
	t.Helper()
	upstream, _ := newMCPServersTestServer(t, "greet")
	target, err := url.Parse(upstream.URL)
	if err != nil {
		t.Fatalf("parse upstream URL: %v", err)
	}
	proxy := httputil.NewSingleHostReverseProxy(target)
	proxy.FlushInterval = -1
	needle := `"method":"` + method + `"`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		if strings.Contains(string(body), needle) {
			select {
			case <-r.Context().Done():
			case <-time.After(10 * time.Second):
			}
			return
		}
		r.Body = io.NopCloser(bytes.NewReader(body))
		r.ContentLength = int64(len(body))
		proxy.ServeHTTP(w, r)
	}))
	t.Cleanup(srv.Close)
	return srv
}

// TestCallAgent_DeadlineCoversSetup pins that the per-call timer starts at
// dispatch and covers connecting the sub-agent's MCP servers (R2, D3).
func TestCallAgent_DeadlineCoversSetup(t *testing.T) {
	stall := newMCPStallServer(t, "initialize")
	agentsDir := setupToolTestAgentsDir(t)
	writeToolTestAgent(t, agentsDir, "h", "name = \"h\"\n"+nestedResultModel+
		"[[mcp_servers]]\nname = \"s\"\nurl = \""+stall.URL+"\"\ntransport = \"streamable-http\"\n")
	mock := testutil.NewMockLLMServer(t, nil)
	t.Setenv("ANTHROPIC_API_KEY", "k")
	t.Setenv("AXE_ANTHROPIC_BASE_URL", mock.URL())
	guard, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	start := time.Now()
	result := CallAgent(guard, nestedCall("h"), Parent{
		AllowedAgents: []string{"h"},
		MaxDepth:      3,
		Timeout:       1,
		GlobalConfig:  &config.GlobalConfig{},
	})
	elapsed := time.Since(start)

	prefix := `Error: sub-agent "h" failed (cause: ceiling) - failed to connect MCP server "s": `
	suffix := ". Retrying will not succeed; proceed without this result."
	if !result.IsError || !strings.HasPrefix(result.Content, prefix) || !strings.HasSuffix(result.Content, suffix) {
		t.Errorf("result = {IsError: %v, Content: %q}, want a wrapped MCP connect failure", result.IsError, result.Content)
	}
	if elapsed >= 5*time.Second {
		t.Errorf("elapsed = %v, want under 5s", elapsed)
	}
	if got := mock.RequestCount(); got != 0 {
		t.Errorf("LLM requests = %d, want 0", got)
	}
}
