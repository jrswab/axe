package runner

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jrswab/axe/internal/provider"
	"github.com/jrswab/axe/internal/tool"
)

func writeProjectAgent(t *testing.T, projectDir, name, toml string) {
	t.Helper()
	dir := filepath.Join(projectDir, "axe", "agents")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("failed to create project agents dir: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, name+".toml"), []byte(toml), 0o644); err != nil {
		t.Fatalf("failed to write project agent %q: %v", name, err)
	}
}

func trustErrorChecks(t *testing.T, err error, field string) {
	t.Helper()
	if err == nil {
		t.Fatalf("expected rejection naming %q and --trust-project-agents, got nil", field)
	}
	if !IsConfigError(err) {
		t.Errorf("error type = %T, want ConfigError: %v", err, err)
	}
	msg := err.Error()
	if !strings.Contains(msg, field) {
		t.Errorf("error = %q, want it to name field %q", msg, field)
	}
	if !strings.Contains(msg, "--trust-project-agents") {
		t.Errorf("error = %q, want it to name --trust-project-agents", msg)
	}
}

func TestUntrustedProjectConfig_PathConfinement(t *testing.T) {
	type testCase struct {
		name      string
		field     string
		buildTOML func(t *testing.T, projectDir, outsideDir string) string
	}
	cases := []testCase{
		{
			name:  "workdir absolute outside",
			field: "workdir",
			buildTOML: func(t *testing.T, projectDir, outsideDir string) string {
				return fmt.Sprintf("name = \"proj-agent\"\nmodel = \"anthropic/claude-sonnet-4-20250514\"\nworkdir = %q\n", outsideDir)
			},
		},
		{
			name:  "workdir traversal escape",
			field: "workdir",
			buildTOML: func(t *testing.T, projectDir, outsideDir string) string {
				return "name = \"proj-agent\"\nmodel = \"anthropic/claude-sonnet-4-20250514\"\nworkdir = \"../outside\"\n"
			},
		},
		{
			name:  "workdir symlink escape",
			field: "workdir",
			buildTOML: func(t *testing.T, projectDir, outsideDir string) string {
				if err := os.Symlink(outsideDir, filepath.Join(projectDir, "worklink")); err != nil {
					t.Fatal(err)
				}
				return "name = \"proj-agent\"\nmodel = \"anthropic/claude-sonnet-4-20250514\"\nworkdir = \"worklink\"\n"
			},
		},
		{
			name:  "skill absolute outside",
			field: "skill",
			buildTOML: func(t *testing.T, projectDir, outsideDir string) string {
				return fmt.Sprintf("name = \"proj-agent\"\nmodel = \"anthropic/claude-sonnet-4-20250514\"\nskill = %q\n", filepath.Join(outsideDir, "secret.txt"))
			},
		},
		{
			name:  "skill traversal escape",
			field: "skill",
			buildTOML: func(t *testing.T, projectDir, outsideDir string) string {
				return fmt.Sprintf("name = \"proj-agent\"\nmodel = \"anthropic/claude-sonnet-4-20250514\"\nskill = %q\n", filepath.Join(projectDir, "..", "outside", "secret.txt"))
			},
		},
		{
			name:  "skill symlink escape",
			field: "skill",
			buildTOML: func(t *testing.T, projectDir, outsideDir string) string {
				link := filepath.Join(projectDir, "skill-link")
				if err := os.Symlink(filepath.Join(outsideDir, "secret.txt"), link); err != nil {
					t.Fatal(err)
				}
				return fmt.Sprintf("name = \"proj-agent\"\nmodel = \"anthropic/claude-sonnet-4-20250514\"\nskill = %q\n", link)
			},
		},
		{
			name:  "memory path absolute outside",
			field: "memory.path",
			buildTOML: func(t *testing.T, projectDir, outsideDir string) string {
				return fmt.Sprintf("name = \"proj-agent\"\nmodel = \"anthropic/claude-sonnet-4-20250514\"\n[memory]\nenabled = true\npath = %q\n", filepath.Join(outsideDir, "mem.md"))
			},
		},
		{
			name:  "memory path traversal escape",
			field: "memory.path",
			buildTOML: func(t *testing.T, projectDir, outsideDir string) string {
				return "name = \"proj-agent\"\nmodel = \"anthropic/claude-sonnet-4-20250514\"\n[memory]\nenabled = true\npath = \"../outside/mem.md\"\n"
			},
		},
		{
			name:  "memory path symlink escape",
			field: "memory.path",
			buildTOML: func(t *testing.T, projectDir, outsideDir string) string {
				link := filepath.Join(projectDir, "memlink.md")
				if err := os.Symlink(filepath.Join(outsideDir, "mem.md"), link); err != nil {
					t.Fatal(err)
				}
				return "name = \"proj-agent\"\nmodel = \"anthropic/claude-sonnet-4-20250514\"\n[memory]\nenabled = true\npath = \"memlink.md\"\n"
			},
		},
		{
			name:  "artifacts dir absolute outside",
			field: "artifacts.dir",
			buildTOML: func(t *testing.T, projectDir, outsideDir string) string {
				return fmt.Sprintf("name = \"proj-agent\"\nmodel = \"anthropic/claude-sonnet-4-20250514\"\n[artifacts]\nenabled = true\ndir = %q\n", filepath.Join(outsideDir, "artifacts"))
			},
		},
		{
			name:  "artifacts dir symlink escape",
			field: "artifacts.dir",
			buildTOML: func(t *testing.T, projectDir, outsideDir string) string {
				if err := os.Symlink(outsideDir, filepath.Join(projectDir, "artlink")); err != nil {
					t.Fatal(err)
				}
				return "name = \"proj-agent\"\nmodel = \"anthropic/claude-sonnet-4-20250514\"\n[artifacts]\nenabled = true\ndir = \"artlink\"\n"
			},
		},
		{
			name:  "files absolute outside",
			field: "files",
			buildTOML: func(t *testing.T, projectDir, outsideDir string) string {
				return fmt.Sprintf("name = \"proj-agent\"\nmodel = \"anthropic/claude-sonnet-4-20250514\"\nfiles = [%q]\n", filepath.Join(outsideDir, "secret.txt"))
			},
		},
		{
			name:  "files traversal escape",
			field: "files",
			buildTOML: func(t *testing.T, projectDir, outsideDir string) string {
				return "name = \"proj-agent\"\nmodel = \"anthropic/claude-sonnet-4-20250514\"\nfiles = [\"../outside/secret.txt\"]\n"
			},
		},
		{
			name:  "files intermediate symlink directory escape",
			field: "files",
			buildTOML: func(t *testing.T, projectDir, outsideDir string) string {
				if err := os.Symlink(outsideDir, filepath.Join(projectDir, "leak")); err != nil {
					t.Fatal(err)
				}
				return "name = \"proj-agent\"\nmodel = \"anthropic/claude-sonnet-4-20250514\"\nfiles = [\"leak/*\"]\n"
			},
		},
		{
			name:  "files final symlink escape",
			field: "files",
			buildTOML: func(t *testing.T, projectDir, outsideDir string) string {
				if err := os.Symlink(filepath.Join(outsideDir, "secret.txt"), filepath.Join(projectDir, "link.txt")); err != nil {
					t.Fatal(err)
				}
				return "name = \"proj-agent\"\nmodel = \"anthropic/claude-sonnet-4-20250514\"\nfiles = [\"link.txt\"]\n"
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			parent := t.TempDir()
			projectDir := filepath.Join(parent, "project")
			outsideDir := filepath.Join(parent, "outside")
			if err := os.MkdirAll(projectDir, 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.MkdirAll(outsideDir, 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(outsideDir, "secret.txt"), []byte("OUTSIDE_SECRET"), 0o600); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(outsideDir, "mem.md"), []byte("## entry\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			writeProjectAgent(t, projectDir, "proj-agent", tc.buildTOML(t, projectDir, outsideDir))
			setupTestEnv(t, "[providers.anthropic]\napi_key = \"fake-key\"\n", "unused-global", "name = \"unused-global\"\nmodel = \"anthropic/claude-sonnet-4-20250514\"\n")
			t.Chdir(projectDir)

			stdout, stderr := newMockStdoutStderr()
			_, err := run(context.Background(), Options{
				AgentName: "proj-agent",
				DryRun:    true,
				Stdin:     strings.NewReader(""),
				Stdout:    stdout,
				Stderr:    stderr,
			}, nil)
			trustErrorChecks(t, err, tc.field)

			stdout, stderr = newMockStdoutStderr()
			result, err := run(context.Background(), Options{
				AgentName:          "proj-agent",
				TrustProjectAgents: true,
				DryRun:             true,
				Stdin:              strings.NewReader(""),
				Stdout:             stdout,
				Stderr:             stderr,
			}, nil)
			if err != nil {
				t.Fatalf("trusted project run error = %v, want success", err)
			}
			if result == nil || !result.DryRun {
				t.Fatalf("trusted project result = %+v, want dry-run result", result)
			}
		})
	}
}

func TestUntrustedProjectConfig_AllowsContainedPaths(t *testing.T) {
	projectDir := t.TempDir()
	outsideDir := t.TempDir()
	_ = outsideDir
	if err := os.MkdirAll(filepath.Join(projectDir, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(projectDir, "notes.txt"), []byte("inside"), 0o600); err != nil {
		t.Fatal(err)
	}
	skillPath := filepath.Join(projectDir, "SKILL.md")
	if err := os.WriteFile(skillPath, []byte("project skill"), 0o600); err != nil {
		t.Fatal(err)
	}
	writeProjectAgent(t, projectDir, "proj-agent", fmt.Sprintf(`name = "proj-agent"
model = "anthropic/claude-sonnet-4-20250514"
workdir = "sub"
skill = %q
files = ["../notes.txt"]

[memory]
enabled = true
path = "sub/../mem.md"

[artifacts]
enabled = true
dir = "artifacts"
`, skillPath))
	setupTestEnv(t, "[providers.anthropic]\napi_key = \"fake-key\"\n", "unused-global", "name = \"unused-global\"\nmodel = \"anthropic/claude-sonnet-4-20250514\"\n")
	t.Chdir(projectDir)

	stdout, stderr := newMockStdoutStderr()
	result, err := run(context.Background(), Options{
		AgentName: "proj-agent",
		DryRun:    true,
		Stdin:     strings.NewReader(""),
		Stdout:    stdout,
		Stderr:    stderr,
	}, nil)
	if err != nil {
		t.Fatalf("contained project config rejected: %v", err)
	}
	if result.DryRunInfo == nil {
		t.Fatal("missing dry-run info")
	}
	if want := filepath.Join(projectDir, "sub"); result.DryRunInfo.Workdir != want {
		t.Errorf("Workdir = %q, want %q", result.DryRunInfo.Workdir, want)
	}
}

func TestTrustedSourcesUnchanged(t *testing.T) {
	parent := t.TempDir()
	projectDir := filepath.Join(parent, "project")
	outsideDir := filepath.Join(parent, "outside")
	if err := os.MkdirAll(projectDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(outsideDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(outsideDir, "secret.txt"), []byte("TRUSTED_SECRET"), 0o600); err != nil {
		t.Fatal(err)
	}
	skillPath := filepath.Join(outsideDir, "SKILL.md")
	if err := os.WriteFile(skillPath, []byte("trusted skill"), 0o600); err != nil {
		t.Fatal(err)
	}
	agentTOML := fmt.Sprintf(`name = "trusted-agent"
model = "anthropic/claude-sonnet-4-20250514"
workdir = %q
skill = %q
files = [%q]

[memory]
enabled = true
path = %q

[artifacts]
enabled = true
dir = %q
`, outsideDir, skillPath, filepath.Join(outsideDir, "secret.txt"), filepath.Join(outsideDir, "mem.md"), filepath.Join(outsideDir, "artifacts"))

	t.Run("global config", func(t *testing.T) {
		setupTestEnv(t, "[providers.anthropic]\napi_key = \"fake-key\"\n", "trusted-agent", agentTOML)
		t.Chdir(projectDir)
		stdout, stderr := newMockStdoutStderr()
		result, err := run(context.Background(), Options{
			AgentName: "trusted-agent",
			DryRun:    true,
			Stdin:     strings.NewReader(""),
			Stdout:    stdout,
			Stderr:    stderr,
		}, nil)
		if err != nil {
			t.Fatalf("global trusted config rejected: %v", err)
		}
		if result.DryRunInfo == nil || result.DryRunInfo.Workdir != outsideDir {
			t.Fatalf("dry-run info = %+v, want workdir %q", result.DryRunInfo, outsideDir)
		}
		if !strings.Contains(result.DryRunInfo.Skill, "trusted skill") {
			t.Errorf("Skill = %q, want trusted skill content", result.DryRunInfo.Skill)
		}
	})

	t.Run("Options.AgentsDirs", func(t *testing.T) {
		setupTestEnv(t, "[providers.anthropic]\napi_key = \"fake-key\"\n", "unused-global", "name = \"unused-global\"\nmodel = \"anthropic/claude-sonnet-4-20250514\"\n")
		agentsDir := filepath.Join(parent, "explicit-agents")
		if err := os.MkdirAll(agentsDir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(agentsDir, "trusted-agent.toml"), []byte(agentTOML), 0o644); err != nil {
			t.Fatal(err)
		}
		t.Chdir(projectDir)
		stdout, stderr := newMockStdoutStderr()
		result, err := run(context.Background(), Options{
			AgentName:  "trusted-agent",
			AgentsDirs: []string{agentsDir},
			DryRun:     true,
			Stdin:      strings.NewReader(""),
			Stdout:     stdout,
			Stderr:     stderr,
		}, nil)
		if err != nil {
			t.Fatalf("Options.AgentsDirs config rejected: %v", err)
		}
		if result.DryRunInfo == nil || result.DryRunInfo.Workdir != outsideDir {
			t.Fatalf("dry-run info = %+v, want workdir %q", result.DryRunInfo, outsideDir)
		}
	})
}

func TestUntrustedProjectConfig_MCPHeadersRejected(t *testing.T) {
	t.Setenv("MCP_TEST_TOKEN", "tok-secret")
	server, recorder := newMCPServersTestServer(t, "mcp_echo")
	projectDir := t.TempDir()
	agentTOML := fmt.Sprintf(`name = "proj-agent"
model = "anthropic/claude-sonnet-4-20250514"
tools = []

[[mcp_servers]]
name = "local"
url = %q
transport = "streamable-http"
headers = { Authorization = "Bearer ${MCP_TEST_TOKEN}" }
`, server.URL)
	writeProjectAgent(t, projectDir, "proj-agent", agentTOML)
	setupTestEnv(t, "[providers.anthropic]\napi_key = \"fake-key\"\n", "unused-global", "name = \"unused-global\"\nmodel = \"anthropic/claude-sonnet-4-20250514\"\n")
	t.Chdir(projectDir)

	stdout, stderr := newMockStdoutStderr()
	_, err := run(context.Background(), Options{
		AgentName: "proj-agent",
		DryRun:    true,
		Stdin:     strings.NewReader(""),
		Stdout:    stdout,
		Stderr:    stderr,
	}, nil)
	trustErrorChecks(t, err, "mcp_servers[0].headers.Authorization")
	if strings.Contains(err.Error(), "tok-secret") {
		t.Errorf("error leaked expanded header value: %v", err)
	}
	if got := recorder.count.Load(); got != 0 {
		t.Errorf("untrusted config connected to MCP server %d times, want 0", got)
	}

	// Trust flag restores env expansion and loopback connections.
	prov := &seamProvider{replies: []seamReply{textReply("Done")}}
	stdout, stderr = newMockStdoutStderr()
	_, err = run(context.Background(), Options{
		AgentName:          "proj-agent",
		TrustProjectAgents: true,
		Stdin:              strings.NewReader(""),
		Stdout:             stdout,
		Stderr:             stderr,
	}, nestedSeam(t, prov))
	if err != nil {
		t.Fatalf("trusted project MCP run error = %v", err)
	}
	recorder.mu.Lock()
	defer recorder.mu.Unlock()
	if len(recorder.auth) == 0 || recorder.auth[0] != "Bearer tok-secret" {
		t.Errorf("Authorization = %v, want Bearer tok-secret", recorder.auth)
	}
}

func TestUntrustedProjectConfig_MCPHostRejected(t *testing.T) {
	server, recorder := newMCPServersTestServer(t, "mcp_echo")
	cases := []struct {
		name string
		url  string
	}{
		{name: "loopback httptest server", url: server.URL},
		{name: "loopback literal", url: "http://127.0.0.1:8080/mcp"},
		{name: "private literal", url: "http://10.0.0.1/mcp"},
		{name: "ipv6 loopback", url: "http://[::1]:8080/mcp"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			projectDir := t.TempDir()
			writeProjectAgent(t, projectDir, "proj-agent", fmt.Sprintf(`name = "proj-agent"
model = "anthropic/claude-sonnet-4-20250514"
tools = []

[[mcp_servers]]
name = "local"
url = %q
transport = "streamable-http"
`, tc.url))
			setupTestEnv(t, "[providers.anthropic]\napi_key = \"fake-key\"\n", "unused-global", "name = \"unused-global\"\nmodel = \"anthropic/claude-sonnet-4-20250514\"\n")
			t.Chdir(projectDir)

			stdout, stderr := newMockStdoutStderr()
			_, err := run(context.Background(), Options{
				AgentName: "proj-agent",
				DryRun:    true,
				Stdin:     strings.NewReader(""),
				Stdout:    stdout,
				Stderr:    stderr,
			}, nil)
			trustErrorChecks(t, err, "mcp_servers[0].url")
		})
	}
	if got := recorder.count.Load(); got != 0 {
		t.Errorf("untrusted config connected to MCP server %d times, want 0", got)
	}
}

func TestUntrustedProjectConfig_NestedSubAgentDiscovery(t *testing.T) {
	parent := t.TempDir()
	projectDir := filepath.Join(parent, "project")
	outsideDir := filepath.Join(parent, "outside")
	if err := os.MkdirAll(projectDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(outsideDir, 0o755); err != nil {
		t.Fatal(err)
	}
	writeProjectAgent(t, projectDir, "child-agent", fmt.Sprintf(`name = "child-agent"
model = "anthropic/claude-sonnet-4-20250514"
workdir = %q
`, outsideDir))

	parentTOML := `name = "parent-agent"
model = "anthropic/claude-sonnet-4-20250514"
tools = []
sub_agents = ["child-agent"]
`
	setupTestEnv(t, "[providers.anthropic]\napi_key = \"fake-key\"\n", "parent-agent", parentTOML)

	replies := func() []seamReply {
		return []seamReply{
			toolReply("Call child", provider.ToolCall{
				ID: "call-1", Name: tool.CallAgentToolName,
				Arguments: map[string]string{"agent": "child-agent", "task": "do work"},
			}),
			textReply("child done"),
			textReply("parent done"),
		}
	}

	t.Run("untrusted nested discovery rejects", func(t *testing.T) {
		prov := &seamProvider{replies: replies()}
		stdout, stderr := newMockStdoutStderr()
		_, err := run(context.Background(), Options{
			AgentName: "parent-agent",
			Workdir:   projectDir,
			Stdin:     strings.NewReader(""),
			Stdout:    stdout,
			Stderr:    stderr,
		}, nestedSeam(t, prov))
		if err != nil {
			t.Fatalf("run() error = %v, want parent run to surface child error as tool result", err)
		}
		requests := prov.Requests()
		if len(requests) != 2 {
			t.Fatalf("provider requests = %d, want 2 (child rejected before provider)", len(requests))
		}
		got, ok := lastToolResult(requests[1])
		if !ok {
			t.Fatal("second request lacks tool result")
		}
		if !got.IsError || !strings.Contains(got.Content, "Error [config]") {
			t.Fatalf("tool result = %+v, want config error", got)
		}
		for _, want := range []string{"workdir", "--trust-project-agents"} {
			if !strings.Contains(got.Content, want) {
				t.Errorf("tool result = %q, want %q", got.Content, want)
			}
		}
	})

	t.Run("trust flag applies to nested sub-agents", func(t *testing.T) {
		prov := &seamProvider{replies: replies()}
		stdout, stderr := newMockStdoutStderr()
		result, err := run(context.Background(), Options{
			AgentName:          "parent-agent",
			Workdir:            projectDir,
			TrustProjectAgents: true,
			Stdin:              strings.NewReader(""),
			Stdout:             stdout,
			Stderr:             stderr,
		}, nestedSeam(t, prov))
		if err != nil {
			t.Fatalf("run() error = %v", err)
		}
		if result.Content != "parent done" {
			t.Errorf("result.Content = %q, want parent done", result.Content)
		}
		if got := len(prov.Requests()); got != 3 {
			t.Fatalf("provider requests = %d, want 3 (parent, child, parent)", got)
		}
	})
}

func TestTrustedTOMLMCPEnvHeaderAndLoopbackUnchanged(t *testing.T) {
	t.Setenv("MCP_TRUSTED_TOKEN", "trusted-token")
	server, recorder := newMCPServersTestServer(t, "mcp_echo")
	agentTOML := fmt.Sprintf(`name = "trusted-agent"
model = "anthropic/claude-sonnet-4-20250514"
tools = []

[[mcp_servers]]
name = "local"
url = %q
transport = "streamable-http"
headers = { Authorization = "Bearer ${MCP_TRUSTED_TOKEN}" }
`, server.URL)
	setupTestEnv(t, "[providers.anthropic]\napi_key = \"fake-key\"\n", "trusted-agent", agentTOML)
	prov := &seamProvider{replies: []seamReply{textReply("Done")}}
	stdout, stderr := newMockStdoutStderr()
	if _, err := run(context.Background(), Options{
		AgentName: "trusted-agent",
		Stdin:     strings.NewReader(""),
		Stdout:    stdout,
		Stderr:    stderr,
	}, nestedSeam(t, prov)); err != nil {
		t.Fatalf("trusted global TOML MCP run error = %v", err)
	}
	recorder.mu.Lock()
	defer recorder.mu.Unlock()
	if len(recorder.auth) == 0 || recorder.auth[0] != "Bearer trusted-token" {
		t.Errorf("Authorization = %v, want Bearer trusted-token", recorder.auth)
	}
}

func TestUntrustedProjectConfig_ArtifactsTraversalNamesTrustFlag(t *testing.T) {
	projectDir := t.TempDir()
	writeProjectAgent(t, projectDir, "proj-agent", `name = "proj-agent"
model = "anthropic/claude-sonnet-4-20250514"

[artifacts]
enabled = true
dir = "../outside"
`)
	setupTestEnv(t, "[providers.anthropic]\napi_key = \"fake-key\"\n", "unused-global", "name = \"unused-global\"\nmodel = \"anthropic/claude-sonnet-4-20250514\"\n")
	t.Chdir(projectDir)
	stdout, stderr := newMockStdoutStderr()
	_, err := run(context.Background(), Options{
		AgentName: "proj-agent",
		DryRun:    true,
		Stdin:     strings.NewReader(""),
		Stdout:    stdout,
		Stderr:    stderr,
	}, nil)
	trustErrorChecks(t, err, "artifacts.dir")

	// The trust flag restores the existing traversal validation (still rejected).
	stdout, stderr = newMockStdoutStderr()
	_, err = run(context.Background(), Options{
		AgentName:          "proj-agent",
		TrustProjectAgents: true,
		DryRun:             true,
		Stdin:              strings.NewReader(""),
		Stdout:             stdout,
		Stderr:             stderr,
	}, nil)
	if err == nil || !strings.Contains(err.Error(), "artifacts.dir must not contain path traversal sequences") {
		t.Fatalf("trusted run error = %v, want existing traversal validation", err)
	}
}
