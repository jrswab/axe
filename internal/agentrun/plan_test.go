package agentrun

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jrswab/axe/internal/agent"
	"github.com/jrswab/axe/internal/provider"
)

type failingReader struct{ err error }

func (r failingReader) Read([]byte) (int, error) { return 0, r.err }

func TestPlan_FailurePrecedence(t *testing.T) {
	const agentTOML = "name = \"test-agent\"\nmodel = \"openai/gpt-4o\"\n"
	longPrompt := strings.Repeat("p", 1<<20)
	neg := -1
	failConstruct := func(t *testing.T) func(provider.Resolved) (provider.Provider, error) {
		return func(provider.Resolved) (provider.Provider, error) {
			t.Fatal("Plan must not construct a provider")
			return nil, nil
		}
	}
	tests := []struct {
		name       string
		configTOML string
		agentTOML  string
		spec       Spec
		wantCause  Cause
		wantMsg    string
		wantPrefix bool   // wantMsg is a prefix of Error()
		wantErr    string // errors.Unwrap text; "" means nil
		wantUser   string // success rows: DryRunInfo.UserMessage
	}{
		{
			name:       "malformed model before malformed config.toml",
			configTOML: "this is [not toml",
			agentTOML:  agentTOML,
			spec:       Spec{Model: "/"},
			wantCause:  CauseConfig,
			wantMsg:    "invalid model",
			wantErr:    `invalid model format "/": empty provider`,
		},
		{
			name:      "negative MaxTurns",
			agentTOML: agentTOML,
			spec:      Spec{MaxTurns: -1},
			wantCause: CauseConfig,
			wantMsg:   "Options.MaxTurns must be non-negative, got -1",
		},
		{
			name:      "negative MaxTokens",
			agentTOML: agentTOML,
			spec:      Spec{MaxTokens: &neg},
			wantCause: CauseConfig,
			wantMsg:   "Options.MaxTokens must be non-negative, got -1",
		},
		{
			name:      "negative MaxTurns and MaxTokens",
			agentTOML: agentTOML,
			spec:      Spec{MaxTurns: -1, MaxTokens: &neg},
			wantCause: CauseConfig,
			wantMsg:   "Options.MaxTurns must be non-negative, got -1",
		},
		{
			name:       "unknown agent with negative MaxTokens",
			agentTOML:  agentTOML,
			spec:       Spec{AgentName: "missing", MaxTokens: &neg},
			wantCause:  CauseConfig,
			wantMsg:    "failed to load agent",
			wantPrefix: true,
		},
		{
			name:      "empty tool name",
			agentTOML: agentTOML,
			spec:      Spec{Tools: []string{""}},
			wantCause: CauseConfig,
			wantMsg:   `unknown tool "" in Options.Tools[0]`,
		},
		{
			name:      "pre-built message with system role",
			agentTOML: agentTOML,
			spec: Spec{Messages: []provider.Message{
				{Role: "user", Content: "hello"},
				{Role: "system", Content: "bad"},
			}},
			wantCause: CauseConfig,
			wantMsg:   `invalid message role "system" at index 1`,
		},
		{
			name:      "unreadable stdin",
			agentTOML: agentTOML,
			spec:      Spec{Stdin: failingReader{err: errors.New("boom")}},
			wantCause: CauseRuntime,
			wantMsg:   "failed to read stdin",
			wantErr:   "failed to read stdin: boom",
		},
		{
			name:      "tool hook with sub_agents",
			agentTOML: agentTOML + "sub_agents = [\"helper\"]\n",
			spec: Spec{ToolHook: func(context.Context, ToolCall) (ToolDecision, error) {
				return ToolDecision{Action: ToolAllow}, nil
			}},
			wantCause: CauseConfig,
			wantMsg:   "tool hook is not supported with sub_agents",
		},
		{
			name:       "4096-byte agent name",
			agentTOML:  agentTOML,
			spec:       Spec{AgentName: strings.Repeat("a", 4096)},
			wantCause:  CauseConfig,
			wantMsg:    "failed to load agent",
			wantPrefix: true,
		},
		{
			name:      "1 MiB prompt",
			agentTOML: agentTOML,
			spec:      Spec{Prompt: longPrompt},
			wantUser:  longPrompt,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			setupTestEnv(t, tt.configTOML, "test-agent", tt.agentTOML)
			spec := tt.spec
			if spec.AgentName == "" {
				spec.AgentName = "test-agent"
			}
			if spec.Stdin == nil {
				spec.Stdin = strings.NewReader("")
			}
			_, stderr := newMockStdoutStderr()
			spec.Stderr = stderr
			spec.Construct = failConstruct(t)

			info, err := Plan(spec)
			if tt.wantCause == "" {
				if err != nil {
					t.Fatalf("Plan() error = %v, want nil", err)
				}
				if len(info.UserMessage) != len(tt.wantUser) || info.UserMessage != tt.wantUser {
					t.Errorf("UserMessage length = %d, want %d (unchanged prompt)", len(info.UserMessage), len(tt.wantUser))
				}
				return
			}
			if err == nil {
				t.Fatalf("Plan() error = nil, want cause %q", tt.wantCause)
			}
			var f *Failure
			if !errors.As(err, &f) {
				t.Fatalf("Plan() error type = %T, want *Failure", err)
			}
			if f.Cause != tt.wantCause {
				t.Errorf("Cause = %q, want %q", f.Cause, tt.wantCause)
			}
			if f.ProviderCall {
				t.Error("ProviderCall = true, want false")
			}
			if tt.wantPrefix {
				if f.Msg != tt.wantMsg {
					t.Errorf("Msg = %q, want %q", f.Msg, tt.wantMsg)
				}
				if !strings.HasPrefix(err.Error(), tt.wantMsg+": ") {
					t.Errorf("Error() = %.80q, want prefix %q", err.Error(), tt.wantMsg+": ")
				}
				if errors.Unwrap(err) == nil {
					t.Error("errors.Unwrap() = nil, want the load error")
				}
				return
			}
			if f.Msg != tt.wantMsg {
				t.Errorf("Msg = %q, want %q", f.Msg, tt.wantMsg)
			}
			inner := errors.Unwrap(err)
			if tt.wantErr == "" {
				if inner != nil {
					t.Errorf("errors.Unwrap() = %v, want nil", inner)
				}
				return
			}
			if inner == nil || inner.Error() != tt.wantErr {
				t.Errorf("errors.Unwrap() = %v, want %q", inner, tt.wantErr)
			}
		})
	}
}

func TestPlan_NoCredentialsNoSideEffects(t *testing.T) {
	for _, key := range []string{"OPENAI_API_KEY", "ANTHROPIC_API_KEY", "AXE_PROBE_UNSET"} {
		t.Setenv(key, "")
		if err := os.Unsetenv(key); err != nil {
			t.Fatalf("unset %s: %v", key, err)
		}
	}
	cacheDir := t.TempDir()
	t.Setenv("XDG_CACHE_HOME", cacheDir)
	setupTestEnv(t, "", "test-agent", "name = \"test-agent\"\nmodel = \"openai/gpt-4o\"\n\n[artifacts]\nenabled = true\n")
	server, recorder := newMCPServersTestServer(t, "mcp_echo")

	_, stderr := newMockStdoutStderr()
	info, err := Plan(Spec{
		AgentName: "test-agent",
		Stdin:     strings.NewReader(""),
		Stderr:    stderr,
		MCPServers: []agent.MCPServerConfig{{
			Name:      "probe-mcp",
			URL:       server.URL,
			Transport: "streamable-http",
			Headers:   map[string]string{"Authorization": "${AXE_PROBE_UNSET}"},
		}},
		ToolHook: func(context.Context, ToolCall) (ToolDecision, error) {
			t.Error("Plan must not call the tool hook")
			return ToolDecision{}, nil
		},
		ToolObserver: func(context.Context, ToolEvent) {
			t.Error("Plan must not call the tool observer")
		},
		Construct: func(provider.Resolved) (provider.Provider, error) {
			t.Error("Plan must not construct a provider")
			return nil, errors.New("unexpected construct")
		},
	})
	if err != nil {
		t.Fatalf("Plan() error = %v, want nil", err)
	}
	wantServer := fmt.Sprintf("probe-mcp: %s (streamable-http)", server.URL)
	if len(info.MCPServers) != 1 || info.MCPServers[0] != wantServer {
		t.Errorf("MCPServers = %v, want [%s]", info.MCPServers, wantServer)
	}
	entries, err := os.ReadDir(cacheDir)
	if err != nil {
		t.Fatalf("read cache dir: %v", err)
	}
	if len(entries) != 0 {
		t.Errorf("cache dir has %d entries, want 0 (no artifact directory)", len(entries))
	}
	if got := recorder.count.Load(); got != 0 {
		t.Errorf("MCP server saw %d requests, want 0", got)
	}
}

// TestPlan_AgentsDirsSpareCapacityUntouched checks that prepare does not
// append into spare capacity of the caller's Spec.AgentsDirs, which concurrent
// runs sharing one slice would race on.
func TestPlan_AgentsDirsSpareCapacityUntouched(t *testing.T) {
	setupTestEnv(t, "", "other-agent", "name = \"other-agent\"\nmodel = \"openai/gpt-4o\"\n")
	agentsDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(agentsDir, "test-agent.toml"), []byte("name = \"test-agent\"\nmodel = \"openai/gpt-4o\"\n"), 0644); err != nil {
		t.Fatalf("write agent toml: %v", err)
	}
	const sentinel = "caller-owned"
	backing := []string{agentsDir, sentinel, sentinel, sentinel}
	dirs := backing[:1:4]

	_, stderr := newMockStdoutStderr()
	if _, err := Plan(Spec{
		AgentName:  "test-agent",
		AgentsDirs: dirs,
		Stdin:      strings.NewReader(""),
		Stderr:     stderr,
	}); err != nil {
		t.Fatalf("Plan() error = %v, want nil", err)
	}
	for i, got := range backing[1:] {
		if got != sentinel {
			t.Errorf("backing[%d] = %q, want %q (caller's spare capacity overwritten)", i+1, got, sentinel)
		}
	}
}
