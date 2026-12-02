package agentrun

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jrswab/axe/internal/config"
	"github.com/jrswab/axe/internal/provider"
	"github.com/jrswab/axe/internal/testutil"
	"github.com/jrswab/axe/internal/tool"
)

// nestedRunConfig is the config.toml every nested-run characterization uses.
const nestedRunConfig = "[providers.anthropic]\napi_key = \"fake-key\"\n"

// recordingReader is an io.Reader that counts Read calls and reports EOF.
type recordingReader struct {
	reads atomic.Int32
}

func (r *recordingReader) Read([]byte) (int, error) {
	r.reads.Add(1)
	return 0, io.EOF
}

// setupNestedRun writes the parent agent "p" and its sub-agents under one XDG
// config dir and returns the agents dir.
func setupNestedRun(t *testing.T, parentTOML string, subAgents map[string]string) string {
	t.Helper()
	tmpDir := setupTestEnv(t, nestedRunConfig, "p", parentTOML)
	agentsDir := filepath.Join(tmpDir, "axe", "agents")
	for name, toml := range subAgents {
		writeToolTestAgent(t, agentsDir, name, toml)
	}
	return agentsDir
}

// delegateTo is a parent tool-use reply calling agent once with task "T".
func delegateTo(agentName string) testutil.MockLLMResponse {
	return testutil.AnthropicToolUseResponse("Delegating", []testutil.MockToolCall{
		{ID: "ca-" + agentName, Name: tool.CallAgentToolName, Input: map[string]string{"agent": agentName, "task": "T"}},
	})
}

// TestRun_NestedNeverReadsStdin pins that a nested run never reads the
// parent's stdin.
func TestRun_NestedNeverReadsStdin(t *testing.T) {
	setupNestedRun(t,
		"name = \"p\"\n"+nestedResultModel+"system_prompt = \"PARENT\"\nsub_agents = [\"c\"]\n",
		map[string]string{"c": "name = \"c\"\n" + nestedResultModel + "system_prompt = \"CHILD\"\n"},
	)
	mock := testutil.NewMockLLMServer(t, []testutil.MockLLMResponse{
		delegateTo("c"),
		testutil.AnthropicResponse("child done"),
		testutil.AnthropicResponse("parent done"),
	})
	t.Setenv("AXE_ANTHROPIC_BASE_URL", mock.URL())
	stdin := &recordingReader{}

	o := Run(context.Background(), Spec{
		AgentName: "p",
		Messages:  []provider.Message{{Role: "user", Content: "hello"}},
		Stdin:     stdin,
		Stderr:    io.Discard,
		Construct: realAnthropic,
	})

	if o.Cause != CauseOK || o.Text != "parent done" {
		t.Fatalf("Outcome = {Cause: %q, Text: %q, Err: %v}, want ok with %q", o.Cause, o.Text, o.Err, "parent done")
	}
	if got := stdin.reads.Load(); got != 0 {
		t.Errorf("stdin reads = %d, want 0", got)
	}
}

// TestRun_NestedNeverStreams pins that a sub-agent with stream = true sends
// non-streaming requests and its text reaches the parent's tool result.
func TestRun_NestedNeverStreams(t *testing.T) {
	setupNestedRun(t,
		"name = \"p\"\n"+nestedResultModel+"system_prompt = \"PARENT\"\nsub_agents = [\"c\"]\n",
		map[string]string{"c": "name = \"c\"\n" + nestedResultModel + "system_prompt = \"CHILD\"\nstream = true\n"},
	)
	mock := testutil.NewMockLLMServer(t, []testutil.MockLLMResponse{
		delegateTo("c"),
		testutil.AnthropicResponse("child text"),
		testutil.AnthropicResponse("parent done"),
	})
	t.Setenv("AXE_ANTHROPIC_BASE_URL", mock.URL())
	var buf bytes.Buffer

	o := Run(context.Background(), Spec{
		AgentName:    "p",
		Prompt:       "hello",
		Stdin:        strings.NewReader(""),
		Stderr:       io.Discard,
		StreamWriter: &buf,
		Construct:    realAnthropic,
	})

	if o.Cause != CauseOK {
		t.Fatalf("Cause = %q, want ok (err %v)", o.Cause, o.Err)
	}
	childRequests := 0
	for _, r := range mock.Requests {
		if !strings.Contains(r.Body, "CHILD") {
			continue
		}
		childRequests++
		if strings.Contains(r.Body, `"stream":true`) {
			t.Errorf("child request body streams: %s", r.Body)
		}
	}
	if childRequests != 1 {
		t.Errorf("child requests = %d, want 1", childRequests)
	}
	if len(o.Calls) != 1 || o.Calls[0].IsError || o.Calls[0].Output != "child text" {
		t.Errorf("Calls = %+v, want one call_agent result %q", o.Calls, "child text")
	}

	// fake row: the child's provider comes from Spec.Construct (D4) and
	// supports streaming, yet the nested run only sends.
	t.Run("fake", func(t *testing.T) {
		setupConstructRun(t, "name = \"c\"\nmodel = \"openai/gpt-4o\"\nsystem_prompt = \"CHILD\"\nstream = true\n")
		parentFake := newScriptedProvider(
			&provider.Response{ToolCalls: []provider.ToolCall{nestedCall("c")}, StopReason: "tool_use"},
			&provider.Response{Content: "parent done", StopReason: "end_turn"},
		)
		childFake := &scriptedStreamProvider{scriptedProvider: scriptedProvider{replies: []any{
			&provider.Response{Content: "child text", StopReason: "end_turn"},
		}}}
		var buf bytes.Buffer

		o := Run(context.Background(), Spec{
			AgentName:    "p",
			Prompt:       "hello",
			Stdin:        strings.NewReader(""),
			Stderr:       io.Discard,
			StreamWriter: &buf,
			Construct:    constructByName(map[string]provider.Provider{"anthropic": parentFake, "openai": childFake}),
		})

		if o.Cause != CauseOK {
			t.Fatalf("Cause = %q, want ok (err %v)", o.Cause, o.Err)
		}
		if got := childFake.Streams(); got != 0 {
			t.Errorf("child Streams() = %d, want 0", got)
		}
		if got := childFake.Sends(); got != 1 {
			t.Errorf("child Sends() = %d, want 1", got)
		}
		if len(o.Calls) != 1 || o.Calls[0].IsError || o.Calls[0].Output != "child text" {
			t.Errorf("Calls = %+v, want one call_agent result %q", o.Calls, "child text")
		}
	})
}

// TestCallAgent_NestedToolOrder pins the nested request's tool order:
// call_agent first, then the sub-agent's configured tools (D6).
func TestCallAgent_NestedToolOrder(t *testing.T) {
	agentsDir := setupToolTestAgentsDir(t)
	writeToolTestAgent(t, agentsDir, "h", "name = \"h\"\n"+nestedResultModel+"sub_agents = [\"g\"]\ntools = [\"read_file\"]\n")
	writeToolTestAgent(t, agentsDir, "g", "name = \"g\"\n"+nestedResultModel)
	mock := testutil.NewMockLLMServer(t, []testutil.MockLLMResponse{testutil.AnthropicResponse("ok")})
	t.Setenv("ANTHROPIC_API_KEY", "k")
	t.Setenv("AXE_ANTHROPIC_BASE_URL", mock.URL())

	result := CallAgent(context.Background(), nestedCall("h"), Parent{
		AllowedAgents: []string{"h"},
		MaxDepth:      3,
		GlobalConfig:  &config.GlobalConfig{},
	})

	if result.IsError {
		t.Fatalf("CallAgent() error = %s", result.Content)
	}
	var body struct {
		Tools []struct {
			Name string `json:"name"`
		} `json:"tools"`
	}
	if err := json.Unmarshal([]byte(mock.Requests[0].Body), &body); err != nil {
		t.Fatalf("decode request body: %v", err)
	}
	var names []string
	for _, tl := range body.Tools {
		names = append(names, tl.Name)
	}
	if want := []string{tool.CallAgentToolName, "read_file"}; strings.Join(names, ",") != strings.Join(want, ",") {
		t.Errorf("tool order = %q, want %q", names, want)
	}
}

// TestRun_NestedPrintsNoTopLevelDiagnostics pins that a nested run inside a
// verbose parent prints only [sub-agent] lines, never the parent's turn,
// token, duration, budget or MCP lines.
func TestRun_NestedPrintsNoTopLevelDiagnostics(t *testing.T) {
	setupNestedRun(t,
		"name = \"p\"\n"+nestedResultModel+"system_prompt = \"PARENT\"\nsub_agents = [\"c\"]\n",
		map[string]string{"c": "name = \"c\"\n" + nestedResultModel + "system_prompt = \"CHILD\"\n"},
	)
	mock := testutil.NewMockLLMServer(t, []testutil.MockLLMResponse{
		delegateTo("c"),
		testutil.AnthropicResponseWithTokens("child done", 10, 10),
	})
	t.Setenv("AXE_ANTHROPIC_BASE_URL", mock.URL())
	var stderr bytes.Buffer
	maxTokens := 45

	o := Run(context.Background(), Spec{
		AgentName: "p",
		Prompt:    "hello",
		Stdin:     strings.NewReader(""),
		Stderr:    &stderr,
		Verbose:   true,
		MaxTokens: &maxTokens,
		Construct: realAnthropic,
	})

	if o.Cause != CauseCeiling {
		t.Errorf("Cause = %q, want %q (err %v)", o.Cause, CauseCeiling, o.Err)
	}
	out := stderr.String()
	counts := []struct {
		needle string
		want   int
	}{
		{"[turn ", 2},
		{"[turn 1] ", 2},
		{"Tokens:", 1},
		{"Duration:", 1},
		{"budget exceeded: used 50 of 45 tokens", 1},
		{"[sub-agent] Calling", 1},
		{"completed in", 1},
		{"[mcp]", 0},
	}
	for _, c := range counts {
		if got := strings.Count(out, c.needle); got != c.want {
			t.Errorf("count(%q) = %d, want %d\nstderr:\n%s", c.needle, got, c.want, out)
		}
	}
}

// TestRun_NestedLeavesArtifactEnv pins that a nested run with its own
// [artifacts] section neither changes AXE_ARTIFACT_DIR nor creates a
// directory of its own.
func TestRun_NestedLeavesArtifactEnv(t *testing.T) {
	t.Setenv("AXE_ARTIFACT_DIR", "")
	cacheHome := t.TempDir()
	t.Setenv("XDG_CACHE_HOME", cacheHome)
	setupNestedRun(t,
		"name = \"p\"\n"+nestedResultModel+"system_prompt = \"PARENT\"\nsub_agents = [\"c\"]\n",
		map[string]string{"c": "name = \"c\"\n" + nestedResultModel + "system_prompt = \"CHILD\"\n[artifacts]\nenabled = true\n"},
	)
	mock := testutil.NewMockLLMServer(t, []testutil.MockLLMResponse{
		delegateTo("c"),
		testutil.AnthropicResponse("child done"),
		testutil.AnthropicResponse("parent done"),
	})
	t.Setenv("AXE_ANTHROPIC_BASE_URL", mock.URL())
	parentDir := t.TempDir()
	var seen []string

	o := Run(context.Background(), Spec{
		AgentName:   "p",
		Prompt:      "hello",
		Stdin:       strings.NewReader(""),
		Stderr:      io.Discard,
		ArtifactDir: parentDir,
		ToolObserver: func(_ context.Context, ev ToolEvent) {
			if ev.Call.Name == tool.CallAgentToolName {
				seen = append(seen, os.Getenv("AXE_ARTIFACT_DIR"))
			}
		},
		Construct: realAnthropic,
	})

	if o.Cause != CauseOK {
		t.Fatalf("Cause = %q, want ok (err %v)", o.Cause, o.Err)
	}
	if len(seen) != 1 || seen[0] != parentDir {
		t.Errorf("AXE_ARTIFACT_DIR at call_agent event = %q, want [%q]", seen, parentDir)
	}
	entries, err := os.ReadDir(cacheHome)
	if err != nil {
		t.Fatalf("read cache home: %v", err)
	}
	if len(entries) != 0 {
		t.Errorf("XDG_CACHE_HOME entries = %v, want none", entries)
	}
}

// TestRun_NestedArtifactRouting pins today's artifact routing: a first-level
// sub-agent writes to the parent's artifact directory, not its own, and a
// grandchild has no artifact directory.
func TestRun_NestedArtifactRouting(t *testing.T) {
	t.Setenv("AXE_ARTIFACT_DIR", "")
	childDir := t.TempDir()
	setupNestedRun(t,
		"name = \"p\"\n"+nestedResultModel+"system_prompt = \"PARENT\"\nsub_agents = [\"c\"]\n",
		map[string]string{
			"c": "name = \"c\"\n" + nestedResultModel + "system_prompt = \"CHILD\"\ntools = [\"write_file\"]\nsub_agents = [\"g\"]\n" +
				"[artifacts]\nenabled = true\ndir = \"" + childDir + "\"\n",
			"g": "name = \"g\"\n" + nestedResultModel + "system_prompt = \"GRANDCHILD\"\ntools = [\"write_file\"]\n",
		},
	)
	writeA := testutil.AnthropicToolUseResponse("writing", []testutil.MockToolCall{
		{ID: "wf-c", Name: "write_file", Input: map[string]string{"path": "a.txt", "content": "A", "artifact": "true"}},
	})
	writeB := testutil.AnthropicToolUseResponse("writing", []testutil.MockToolCall{
		{ID: "wf-g", Name: "write_file", Input: map[string]string{"path": "b.txt", "content": "B", "artifact": "true"}},
	})
	mock := testutil.NewMockLLMServer(t, []testutil.MockLLMResponse{
		delegateTo("c"),                      // parent
		writeA,                               // child turn 1
		delegateTo("g"),                      // child turn 2
		writeB,                               // grandchild turn 1
		testutil.AnthropicResponse("g done"), // grandchild turn 2
		testutil.AnthropicResponse("c done"), // child turn 3
		testutil.AnthropicResponse("p done"), // parent turn 2
	})
	t.Setenv("AXE_ANTHROPIC_BASE_URL", mock.URL())
	parentDir := t.TempDir()

	o := Run(context.Background(), Spec{
		AgentName:   "p",
		Prompt:      "hello",
		Stdin:       strings.NewReader(""),
		Stderr:      io.Discard,
		ArtifactDir: parentDir,
		Construct:   realAnthropic,
	})

	if o.Cause != CauseOK || o.Text != "p done" {
		t.Fatalf("Outcome = {Cause: %q, Text: %q, Err: %v}, want ok with %q", o.Cause, o.Text, o.Err, "p done")
	}
	if _, err := os.Stat(filepath.Join(parentDir, "a.txt")); err != nil {
		t.Errorf("parent artifact dir lacks a.txt: %v", err)
	}
	if _, err := os.Stat(filepath.Join(childDir, "a.txt")); !os.IsNotExist(err) {
		t.Errorf("child's own artifact dir has a.txt (stat err %v), want none", err)
	}
	var paths []string
	for _, e := range o.Artifacts {
		paths = append(paths, e.Path)
	}
	if strings.Join(paths, ",") != "a.txt" {
		t.Errorf("Outcome.Artifacts paths = %q, want [a.txt]", paths)
	}
	var grandchildBodies []string
	for _, r := range mock.Requests {
		if strings.Contains(r.Body, "GRANDCHILD") {
			grandchildBodies = append(grandchildBodies, r.Body)
		}
	}
	if len(grandchildBodies) != 2 {
		t.Fatalf("grandchild requests = %d, want 2", len(grandchildBodies))
	}
	got := anthropicToolResults(t, grandchildBodies[1])["wf-g"]
	want := provider.ToolResult{CallID: "wf-g", Content: "artifact directory not configured for this agent", IsError: true}
	if got != want {
		t.Errorf("grandchild write_file result = %+v, want %+v", got, want)
	}
}

// blockingAgentServer answers Anthropic requests by system prompt: requests
// whose body contains block hang until their context ends, and every other
// request takes the next reply queued for the first marker it contains.
// Markers must not overlap (use ROLE-CHILD and ROLE-GRAND, not CHILD and
// GRANDCHILD), because map order picks the first match.
func blockingAgentServer(t *testing.T, block string, replies map[string][]testutil.MockLLMResponse) *httptest.Server {
	t.Helper()
	var mu sync.Mutex
	next := map[string]int{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		if strings.Contains(string(body), block) {
			<-r.Context().Done()
			return
		}
		for marker, queue := range replies {
			if !strings.Contains(string(body), marker) {
				continue
			}
			mu.Lock()
			i := next[marker]
			next[marker]++
			mu.Unlock()
			if i >= len(queue) {
				t.Errorf("unexpected request #%d for %s", i+1, marker)
				http.Error(w, "unexpected", http.StatusInternalServerError)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(queue[i].StatusCode)
			_, _ = io.WriteString(w, queue[i].Body)
			return
		}
		t.Errorf("request matched no agent: %s", body)
		http.Error(w, "unknown agent", http.StatusInternalServerError)
	}))
	t.Cleanup(srv.Close)
	return srv
}

// TestCallAgent_DeadlineFromTopLevel pins that a deep nested run is bounded
// by its direct parent's per-call value or by the time its parent has left,
// whatever its own larger timeout (R2).
func TestCallAgent_DeadlineFromTopLevel(t *testing.T) {
	tests := []struct {
		name string
		run  func(t *testing.T) provider.ToolResult
	}{
		{
			// Discriminating: with no context deadline, only Parent.Timeout
			// can end a depth-2 run in time.
			name: "CallAgent at depth 2",
			run: func(t *testing.T) provider.ToolResult {
				agentsDir := setupToolTestAgentsDir(t)
				writeToolTestAgent(t, agentsDir, "h", "name = \"h\"\n"+nestedResultModel+"system_prompt = \"ROLE-CHILD\"\ntimeout = 100\n")
				srv := blockingAgentServer(t, "ROLE-CHILD", nil)
				t.Setenv("ANTHROPIC_API_KEY", "k")
				t.Setenv("AXE_ANTHROPIC_BASE_URL", srv.URL)
				return CallAgent(context.Background(), nestedCall("h"), Parent{
					AllowedAgents: []string{"h"},
					Depth:         1,
					MaxDepth:      3,
					Timeout:       1,
					GlobalConfig:  &config.GlobalConfig{},
				})
			},
		},
		{
			// Supporting only: the child's own 1 s deadline also bounds the
			// grandchild.
			name: "Run child to grandchild",
			run: func(t *testing.T) provider.ToolResult {
				setupNestedRun(t,
					"name = \"p\"\n"+nestedResultModel+"system_prompt = \"ROLE-PARENT\"\nsub_agents = [\"c\"]\n[sub_agents_config]\ntimeout = 1\n",
					map[string]string{
						"c": "name = \"c\"\n" + nestedResultModel + "system_prompt = \"ROLE-CHILD\"\nsub_agents = [\"g\"]\n",
						"g": "name = \"g\"\n" + nestedResultModel + "system_prompt = \"ROLE-GRAND\"\ntimeout = 100\n",
					},
				)
				srv := blockingAgentServer(t, "ROLE-GRAND", map[string][]testutil.MockLLMResponse{
					"ROLE-PARENT": {delegateTo("c"), testutil.AnthropicResponse("p done")},
					"ROLE-CHILD":  {delegateTo("g"), testutil.AnthropicResponse("c done")},
				})
				t.Setenv("AXE_ANTHROPIC_BASE_URL", srv.URL)
				o := Run(context.Background(), Spec{
					AgentName: "p",
					Prompt:    "hello",
					Stdin:     strings.NewReader(""),
					Stderr:    io.Discard,
					Construct: realAnthropic,
				})
				if o.Cause != CauseOK {
					t.Fatalf("Cause = %q, want ok (err %v)", o.Cause, o.Err)
				}
				if len(o.Calls) != 1 {
					t.Fatalf("Calls = %+v, want one call_agent call", o.Calls)
				}
				return provider.ToolResult{Content: o.Calls[0].Output, IsError: o.Calls[0].IsError}
			},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			start := time.Now()
			result := tc.run(t)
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

// newMCPGateServer proxies to target only once the file at path exists,
// polling for up to 10 s or until the request's context ends.
func newMCPGateServer(t *testing.T, target *httptest.Server, path string) *httptest.Server {
	t.Helper()
	u, err := url.Parse(target.URL)
	if err != nil {
		t.Fatalf("parse target URL: %v", err)
	}
	proxy := httputil.NewSingleHostReverseProxy(u)
	proxy.FlushInterval = -1
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		deadline := time.Now().Add(10 * time.Second)
		for {
			if _, err := os.Stat(path); err == nil {
				break
			}
			if time.Now().After(deadline) {
				http.Error(w, "gate timed out", http.StatusServiceUnavailable)
				return
			}
			select {
			case <-r.Context().Done():
				return
			case <-time.After(10 * time.Millisecond):
			}
		}
		proxy.ServeHTTP(w, r)
	}))
	t.Cleanup(srv.Close)
	return srv
}

// TestRun_NestedBudgetSiblings pins that a sibling whose run starts after
// another sibling spent the shared budget fails before its first call, in
// both sequential and parallel dispatch (R6).
func TestRun_NestedBudgetSiblings(t *testing.T) {
	tests := []struct {
		name     string
		parallel string
		gateB    bool
	}{
		{name: "parent parallel = false", parallel: "[sub_agents_config]\nparallel = false\n"},
		{name: "parallel omitted", gateB: true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			dataHome := t.TempDir()
			t.Setenv("XDG_DATA_HOME", dataHome)
			bTOML := "name = \"b\"\n" + nestedResultModel + "system_prompt = \"SIBLING-B\"\n"
			if tc.gateB {
				mcpSrv, _ := newMCPServersTestServer(t, "greet")
				gate := newMCPGateServer(t, mcpSrv, filepath.Join(dataHome, "axe", "memory", "a.md"))
				bTOML += "[[mcp_servers]]\nname = \"gate\"\nurl = \"" + gate.URL + "\"\ntransport = \"streamable-http\"\n"
			}
			setupNestedRun(t,
				"name = \"p\"\n"+nestedResultModel+"system_prompt = \"PARENT\"\nsub_agents = [\"a\", \"b\"]\n"+tc.parallel,
				map[string]string{
					"a": "name = \"a\"\n" + nestedResultModel + "system_prompt = \"SIBLING-A\"\n[memory]\nenabled = true\n",
					"b": bTOML,
				},
			)
			mock := testutil.NewMockLLMServer(t, []testutil.MockLLMResponse{
				testutil.AnthropicToolUseResponse("Delegating", []testutil.MockToolCall{
					{ID: "ca-a", Name: tool.CallAgentToolName, Input: map[string]string{"agent": "a", "task": "T"}},
					{ID: "ca-b", Name: tool.CallAgentToolName, Input: map[string]string{"agent": "b", "task": "T"}},
				}),
				testutil.AnthropicResponseWithTokens("a done", 10, 10),
			})
			t.Setenv("AXE_ANTHROPIC_BASE_URL", mock.URL())
			var stderr bytes.Buffer
			maxTokens := 45

			o := Run(context.Background(), Spec{
				AgentName: "p",
				Prompt:    "hello",
				Stdin:     strings.NewReader(""),
				Stderr:    &stderr,
				MaxTokens: &maxTokens,
				Construct: realAnthropic,
			})

			if o.Cause != CauseCeiling {
				t.Errorf("Cause = %q, want %q (err %v)", o.Cause, CauseCeiling, o.Err)
			}
			if len(o.Calls) != 2 {
				t.Fatalf("Calls = %+v, want two call_agent calls", o.Calls)
			}
			if a := o.Calls[0]; a.IsError || a.Output != "a done" {
				t.Errorf("A result = {IsError: %v, Output: %q}, want {IsError: false, Output: %q}", a.IsError, a.Output, "a done")
			}
			assertOneMemoryEntry(t, dataHome, "a", "a done")
			wantB := `Error: sub-agent "b" failed (cause: ceiling) - budget exceeded before first LLM call. Retrying will not succeed; proceed without this result.`
			if b := o.Calls[1]; !b.IsError || b.Output != wantB {
				t.Errorf("B result = {IsError: %v, Output: %q}, want {IsError: true, Output: %q}", b.IsError, b.Output, wantB)
			}
			for _, r := range mock.Requests {
				if strings.Contains(r.Body, "SIBLING-B") {
					t.Errorf("a request carries B's system prompt: %s", r.Body)
				}
			}
			if got := mock.RequestCount(); got != 2 {
				t.Errorf("LLM requests = %d, want 2 (parent, A)", got)
			}
			if got := strings.Count(stderr.String(), "budget exceeded:"); got != 1 {
				t.Errorf("budget exceeded lines = %d, want 1\nstderr:\n%s", got, stderr.String())
			}
		})
	}
}

// TestCallAgent_RetryWithinDeadline pins that a nested run's retry backoff
// stays inside Parent.Timeout (R9).
func TestCallAgent_RetryWithinDeadline(t *testing.T) {
	agentsDir := setupToolTestAgentsDir(t)
	writeToolTestAgent(t, agentsDir, "h", "name = \"h\"\n"+nestedResultModel+
		"[retry]\nmax_retries = 3\nbackoff = \"fixed\"\ninitial_delay_ms = 5000\nmax_delay_ms = 5000\n")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = io.WriteString(w, `{"type":"error","error":{"type":"rate_limit_error","message":"slow down"}}`)
	}))
	t.Cleanup(srv.Close)
	t.Setenv("ANTHROPIC_API_KEY", "k")
	t.Setenv("AXE_ANTHROPIC_BASE_URL", srv.URL)

	start := time.Now()
	result := CallAgent(context.Background(), nestedCall("h"), Parent{
		AllowedAgents: []string{"h"},
		MaxDepth:      3,
		Timeout:       1,
		GlobalConfig:  &config.GlobalConfig{},
	})
	elapsed := time.Since(start)

	want := `Error: sub-agent "h" failed (cause: ceiling) - timeout: context deadline exceeded. Retrying will not succeed; proceed without this result.`
	if !result.IsError || result.Content != want {
		t.Errorf("result = {IsError: %v, Content: %q}, want {IsError: true, Content: %q}", result.IsError, result.Content, want)
	}
	if elapsed >= 5*time.Second {
		t.Errorf("elapsed = %v, want under 5s (the backoff)", elapsed)
	}
}
