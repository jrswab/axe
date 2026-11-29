package agentrun

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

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
