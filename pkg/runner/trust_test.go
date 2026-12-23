package runner

import (
	"context"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/jrswab/axe/internal/hostcheck"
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
	if !strings.Contains(msg, ": "+field+" ") && !strings.Contains(msg, ": "+field+":") {
		t.Errorf("error = %q, want it to name field %q after the rejection prefix", msg, field)
	}
	if !strings.Contains(msg, "--trust-project-agents") {
		t.Errorf("error = %q, want it to name --trust-project-agents", msg)
	}
}

type staticHostResolver struct {
	ip net.IP
}

func (r staticHostResolver) LookupIPAddr(_ context.Context, _ string) ([]net.IPAddr, error) {
	return []net.IPAddr{{IP: r.ip}}, nil
}

type sequenceHostResolver struct {
	mu    sync.Mutex
	calls int
	ips   []net.IP
}

func (r *sequenceHostResolver) LookupIPAddr(_ context.Context, _ string) ([]net.IPAddr, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	idx := r.calls
	r.calls++
	if idx >= len(r.ips) {
		idx = len(r.ips) - 1
	}
	return []net.IPAddr{{IP: r.ips[idx]}}, nil
}

func (r *sequenceHostResolver) Calls() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.calls
}

type failingHostResolver struct{}

func (failingHostResolver) LookupIPAddr(_ context.Context, _ string) ([]net.IPAddr, error) {
	return nil, fmt.Errorf("offline DNS")
}

func setMCPHostSeams(t *testing.T, resolver hostcheck.Resolver, dial func(ctx context.Context, network, addr string) (net.Conn, error)) {
	t.Helper()
	oldResolver := mcpHostResolver
	oldDial := mcpHostDialContext
	mcpHostResolver = resolver
	mcpHostDialContext = dial
	t.Cleanup(func() {
		mcpHostResolver = oldResolver
		mcpHostDialContext = oldDial
	})
}

func TestUntrustedProjectConfig_PathConfinement(t *testing.T) {
	type testCase struct {
		name               string
		field              string
		wantTrustedWorkdir func(projectDir, outsideDir string) string
		wantTrustedFiles   []string
		buildTOML          func(t *testing.T, projectDir, outsideDir string) string
	}
	cases := []testCase{
		{
			name:               "workdir absolute outside",
			field:              "workdir",
			wantTrustedWorkdir: func(projectDir, outsideDir string) string { return outsideDir },
			buildTOML: func(t *testing.T, projectDir, outsideDir string) string {
				return fmt.Sprintf("name = \"proj-agent\"\nmodel = \"anthropic/claude-sonnet-4-20250514\"\nworkdir = %q\n", outsideDir)
			},
		},
		{
			name:               "workdir traversal escape",
			field:              "workdir",
			wantTrustedWorkdir: func(projectDir, outsideDir string) string { return "../outside" },
			buildTOML: func(t *testing.T, projectDir, outsideDir string) string {
				return "name = \"proj-agent\"\nmodel = \"anthropic/claude-sonnet-4-20250514\"\nworkdir = \"../outside\"\n"
			},
		},
		{
			name:               "workdir symlink escape",
			field:              "workdir",
			wantTrustedWorkdir: func(projectDir, outsideDir string) string { return "worklink" },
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
			name:  "memory path multi-hop symlink escape",
			field: "memory.path",
			buildTOML: func(t *testing.T, projectDir, outsideDir string) string {
				if err := os.Symlink("link2", filepath.Join(projectDir, "link1")); err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink(outsideDir, filepath.Join(projectDir, "link2")); err != nil {
					t.Fatal(err)
				}
				return "name = \"proj-agent\"\nmodel = \"anthropic/claude-sonnet-4-20250514\"\n[memory]\nenabled = true\npath = \"link1/mem.md\"\n"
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
				return "name = \"proj-agent\"\nmodel = \"anthropic/claude-sonnet-4-20250514\"\n[artifacts]\nenabled = true\ndir = \"artlink/artifacts\"\n"
			},
		},
		{
			name:             "files absolute inside project root outside workdir",
			field:            "files",
			wantTrustedFiles: []string{},
			buildTOML: func(t *testing.T, projectDir, outsideDir string) string {
				return fmt.Sprintf("name = \"proj-agent\"\nmodel = \"anthropic/claude-sonnet-4-20250514\"\nworkdir = \"sub\"\nfiles = [%q]\n", filepath.Join(projectDir, "notes.txt"))
			},
		},
		{
			name:             "files absolute outside",
			field:            "files",
			wantTrustedFiles: []string{},
			buildTOML: func(t *testing.T, projectDir, outsideDir string) string {
				return fmt.Sprintf("name = \"proj-agent\"\nmodel = \"anthropic/claude-sonnet-4-20250514\"\nfiles = [%q]\n", filepath.Join(outsideDir, "secret.txt"))
			},
		},
		{
			name:             "files traversal escape",
			field:            "files",
			wantTrustedFiles: []string{},
			buildTOML: func(t *testing.T, projectDir, outsideDir string) string {
				return "name = \"proj-agent\"\nmodel = \"anthropic/claude-sonnet-4-20250514\"\nfiles = [\"../outside/secret.txt\"]\n"
			},
		},
		{
			// Milestone 006: the files intermediate symlink-directory fix is
			// default-on for every config, trusted or not, so even the trusted
			// path skips matches reached through the `leak -> outside`
			// directory instead of leaking them.
			name:             "files intermediate symlink directory escape",
			field:            "files",
			wantTrustedFiles: []string{},
			buildTOML: func(t *testing.T, projectDir, outsideDir string) string {
				if err := os.Symlink(outsideDir, filepath.Join(projectDir, "leak")); err != nil {
					t.Fatal(err)
				}
				return "name = \"proj-agent\"\nmodel = \"anthropic/claude-sonnet-4-20250514\"\nfiles = [\"leak/*\"]\n"
			},
		},
		{
			name:             "files final symlink escape",
			field:            "files",
			wantTrustedFiles: []string{},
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
			if err := os.MkdirAll(filepath.Join(projectDir, "sub"), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(projectDir, "notes.txt"), []byte("inside note"), 0o600); err != nil {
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
			if result == nil || !result.DryRun || result.DryRunInfo == nil {
				t.Fatalf("trusted project result = %+v, want dry-run result with info", result)
			}
			info := result.DryRunInfo
			switch tc.field {
			case "workdir":
				if want := tc.wantTrustedWorkdir(projectDir, outsideDir); info.Workdir != want {
					t.Errorf("trusted Workdir = %q, want %q", info.Workdir, want)
				}
			case "skill":
				if info.Skill != "OUTSIDE_SECRET" {
					t.Errorf("trusted Skill = %q, want OUTSIDE_SECRET", info.Skill)
				}
			case "memory.path":
				if !info.MemoryEnabled || !strings.Contains(info.Memory, "## entry") {
					t.Errorf("trusted MemoryEnabled = %v, Memory = %q, want loaded entry", info.MemoryEnabled, info.Memory)
				}
			case "files":
				if !slices.Equal(info.Files, tc.wantTrustedFiles) {
					t.Errorf("trusted Files = %v, want %v", info.Files, tc.wantTrustedFiles)
				}
			case "artifacts.dir":
				prov := &seamProvider{replies: []seamReply{textReply("Done")}}
				stdout, stderr = newMockStdoutStderr()
				if _, err := run(context.Background(), Options{
					AgentName:          "proj-agent",
					TrustProjectAgents: true,
					Stdin:              strings.NewReader(""),
					Stdout:             stdout,
					Stderr:             stderr,
				}, nestedSeam(t, prov)); err != nil {
					t.Fatalf("trusted project non-dry-run error = %v", err)
				}
				artifactsDir := filepath.Join(outsideDir, "artifacts")
				if fi, statErr := os.Stat(artifactsDir); statErr != nil || !fi.IsDir() {
					t.Errorf("trusted artifacts.dir = %q not created: %v", artifactsDir, statErr)
				}
			}
		})
	}
}

func TestUntrustedProjectConfig_AllowsContainedPaths(t *testing.T) {
	projectDir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(projectDir, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(projectDir, "sub", "inside.txt"), []byte("inside workdir"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(projectDir, "mem.md"), []byte("## entry\n**Task:** prior\n**Result:** done\n\n"), 0o600); err != nil {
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
files = ["inside.txt"]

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
	info := result.DryRunInfo
	if want := filepath.Join(projectDir, "sub"); info.Workdir != want {
		t.Errorf("Workdir = %q, want %q", info.Workdir, want)
	}
	if info.Skill != "project skill" {
		t.Errorf("Skill = %q, want project skill", info.Skill)
	}
	if len(info.Files) != 1 || info.Files[0] != "inside.txt" {
		t.Errorf("Files = %v, want [inside.txt]", info.Files)
	}
	if !info.MemoryEnabled || !strings.Contains(info.Memory, "prior") {
		t.Errorf("MemoryEnabled = %v, Memory = %q, want loaded memory entry", info.MemoryEnabled, info.Memory)
	}

	// Artifacts are only resolved on a non-dry run; the contained relative
	// artifacts.dir must resolve under the workdir and be created there.
	prov := &seamProvider{replies: []seamReply{textReply("Done")}}
	stdout, stderr = newMockStdoutStderr()
	if _, err := run(context.Background(), Options{
		AgentName: "proj-agent",
		Stdin:     strings.NewReader(""),
		Stdout:    stdout,
		Stderr:    stderr,
	}, nestedSeam(t, prov)); err != nil {
		t.Fatalf("contained project non-dry-run error = %v", err)
	}
	artifactsDir := filepath.Join(projectDir, "sub", "artifacts")
	if fi, statErr := os.Stat(artifactsDir); statErr != nil || !fi.IsDir() {
		t.Errorf("artifacts dir %q not created: %v", artifactsDir, statErr)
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

	prov := &seamProvider{replies: []seamReply{textReply("Done")}}
	stdout, stderr := newMockStdoutStderr()
	_, err := run(context.Background(), Options{
		AgentName: "proj-agent",
		Stdin:     strings.NewReader(""),
		Stdout:    stdout,
		Stderr:    stderr,
	}, nestedSeam(t, prov))
	trustErrorChecks(t, err, "mcp_servers[0].headers.Authorization")
	if strings.Contains(err.Error(), "tok-secret") {
		t.Errorf("error leaked expanded header value: %v", err)
	}
	if got := recorder.count.Load(); got != 0 {
		t.Errorf("untrusted config connected to MCP server %d times, want 0", got)
	}

	// Trust flag restores env expansion and loopback connections.
	prov = &seamProvider{replies: []seamReply{textReply("Done")}}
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

			prov := &seamProvider{replies: []seamReply{textReply("Done")}}
			stdout, stderr := newMockStdoutStderr()
			_, err := run(context.Background(), Options{
				AgentName: "proj-agent",
				Stdin:     strings.NewReader(""),
				Stdout:    stdout,
				Stderr:    stderr,
			}, nestedSeam(t, prov))
			trustErrorChecks(t, err, "mcp_servers[0].url")
		})
	}
	if got := recorder.count.Load(); got != 0 {
		t.Errorf("untrusted config connected to MCP server %d times, want 0", got)
	}
}

func TestUntrustedProjectConfig_MCPHostResolutionFailureAllowsLoad(t *testing.T) {
	setMCPHostSeams(t, failingHostResolver{}, nil)
	projectDir := t.TempDir()
	writeProjectAgent(t, projectDir, "proj-agent", `name = "proj-agent"
model = "anthropic/claude-sonnet-4-20250514"
tools = []

[[mcp_servers]]
name = "offline"
url = "http://offline.example/mcp"
transport = "streamable-http"
`)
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
		t.Fatalf("dry-run with unresolvable host rejected: %v", err)
	}
	if result.DryRunInfo == nil || len(result.DryRunInfo.MCPServers) != 1 || !strings.Contains(result.DryRunInfo.MCPServers[0], "http://offline.example/mcp") {
		t.Fatalf("dry-run info = %+v, want offline MCP server listed", result.DryRunInfo)
	}
}

func TestUntrustedProjectConfig_PublicMCPHostAllowed(t *testing.T) {
	server, recorder := newMCPServersTestServer(t, "mcp_echo")
	localAddr := strings.TrimPrefix(server.URL, "http://")
	_, port, err := net.SplitHostPort(localAddr)
	if err != nil {
		t.Fatal(err)
	}
	var dialed atomic.Bool
	setMCPHostSeams(t, staticHostResolver{ip: net.ParseIP("8.8.8.8")}, func(ctx context.Context, network, _ string) (net.Conn, error) {
		dialed.Store(true)
		return (&net.Dialer{}).DialContext(ctx, network, localAddr)
	})
	projectDir := t.TempDir()
	writeProjectAgent(t, projectDir, "proj-agent", fmt.Sprintf(`name = "proj-agent"
model = "anthropic/claude-sonnet-4-20250514"
tools = []

[[mcp_servers]]
name = "public"
url = "http://localhost:%s/mcp"
transport = "streamable-http"
`, port))
	setupTestEnv(t, "[providers.anthropic]\napi_key = \"fake-key\"\n", "unused-global", "name = \"unused-global\"\nmodel = \"anthropic/claude-sonnet-4-20250514\"\n")
	t.Chdir(projectDir)

	prov := &seamProvider{replies: []seamReply{textReply("Done")}}
	stdout, stderr := newMockStdoutStderr()
	result, err := run(context.Background(), Options{
		AgentName: "proj-agent",
		Stdin:     strings.NewReader(""),
		Stdout:    stdout,
		Stderr:    stderr,
	}, nestedSeam(t, prov))
	if err != nil {
		t.Fatalf("public MCP host rejected or failed to connect: %v", err)
	}
	if result.Content != "Done" {
		t.Errorf("result.Content = %q, want Done", result.Content)
	}
	if !dialed.Load() {
		t.Error("expected public host dial through the seam")
	}
	if got := recorder.count.Load(); got == 0 {
		t.Error("expected MCP server to receive the connection")
	}
}

func TestUntrustedProjectConfig_MCPHostDialTimeCheck(t *testing.T) {
	resolver := &sequenceHostResolver{ips: []net.IP{
		net.ParseIP("8.8.8.8"),   // load-time check
		net.ParseIP("8.8.8.8"),   // connect-time check
		net.ParseIP("127.0.0.1"), // dial-time check (rebinding)
	}}
	var dialed atomic.Bool
	setMCPHostSeams(t, resolver, func(context.Context, string, string) (net.Conn, error) {
		dialed.Store(true)
		return nil, fmt.Errorf("unexpected dial")
	})
	projectDir := t.TempDir()
	writeProjectAgent(t, projectDir, "proj-agent", `name = "proj-agent"
model = "anthropic/claude-sonnet-4-20250514"
tools = []

[[mcp_servers]]
name = "rebind"
url = "http://rebind.example/mcp"
transport = "streamable-http"
`)
	setupTestEnv(t, "[providers.anthropic]\napi_key = \"fake-key\"\n", "unused-global", "name = \"unused-global\"\nmodel = \"anthropic/claude-sonnet-4-20250514\"\n")
	t.Chdir(projectDir)

	prov := &seamProvider{replies: []seamReply{textReply("Done")}}
	stdout, stderr := newMockStdoutStderr()
	_, err := run(context.Background(), Options{
		AgentName: "proj-agent",
		Stdin:     strings.NewReader(""),
		Stdout:    stdout,
		Stderr:    stderr,
	}, nestedSeam(t, prov))
	trustErrorChecks(t, err, "mcp_servers[0].url")
	if !strings.Contains(err.Error(), "MCP server host blocked") {
		t.Errorf("error = %q, want dial-time blocked-host error", err.Error())
	}
	if resolver.Calls() < 3 {
		t.Errorf("resolver calls = %d, want load, connect, and dial lookups", resolver.Calls())
	}
	if dialed.Load() {
		t.Error("dial occurred despite dial-time host rejection")
	}
}

func TestUntrustedProjectConfig_SkillSymlinkDotDotEscapeRejected(t *testing.T) {
	parent := t.TempDir()
	projectDir := filepath.Join(parent, "project")
	outsideDir := filepath.Join(parent, "outside")
	for _, dir := range []string{projectDir, outsideDir} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(outsideDir, "secret.txt"), []byte("OUTSIDE_SECRET"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outsideDir, filepath.Join(projectDir, "link")); err != nil {
		t.Fatal(err)
	}
	attack := filepath.Join(projectDir, "link") + string(filepath.Separator) + ".." + string(filepath.Separator) + "outside" + string(filepath.Separator) + "secret.txt"
	writeProjectAgent(t, projectDir, "proj-agent", fmt.Sprintf("name = \"proj-agent\"\nmodel = \"anthropic/claude-sonnet-4-20250514\"\nskill = %q\n", attack))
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
	trustErrorChecks(t, err, "skill")
	if strings.Contains(err.Error(), "OUTSIDE_SECRET") {
		t.Errorf("error leaked outside secret: %v", err)
	}

	// Trusted configs keep the old behavior, proving the payload would read
	// the outside file without confinement.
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
		t.Fatalf("trusted symlink+dotdot skill error = %v", err)
	}
	if result.DryRunInfo == nil || result.DryRunInfo.Skill != "OUTSIDE_SECRET" {
		t.Fatalf("trusted DryRunInfo = %+v, want Skill OUTSIDE_SECRET", result.DryRunInfo)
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

func TestUntrustedProjectConfig_ValidationErrorsDoNotSuggestTrust(t *testing.T) {
	cases := []struct {
		name   string
		toml   string
		detail string
	}{
		{
			name: "artifacts dir traversal rejected for all configs",
			toml: `name = "proj-agent"
model = "anthropic/claude-sonnet-4-20250514"

[artifacts]
enabled = true
dir = "../outside"
`,
			detail: "artifacts.dir must not contain path traversal sequences",
		},
		{
			name: "artifacts dir set while disabled rejected for all configs",
			toml: `name = "proj-agent"
model = "anthropic/claude-sonnet-4-20250514"

[artifacts]
enabled = false
dir = "artifacts"
`,
			detail: "artifacts.dir is set but artifacts.enabled is false",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			for _, trust := range []bool{false, true} {
				projectDir := t.TempDir()
				writeProjectAgent(t, projectDir, "proj-agent", tc.toml)
				setupTestEnv(t, "[providers.anthropic]\napi_key = \"fake-key\"\n", "unused-global", "name = \"unused-global\"\nmodel = \"anthropic/claude-sonnet-4-20250514\"\n")
				t.Chdir(projectDir)

				stdout, stderr := newMockStdoutStderr()
				_, err := run(context.Background(), Options{
					AgentName:          "proj-agent",
					TrustProjectAgents: trust,
					DryRun:             true,
					Stdin:              strings.NewReader(""),
					Stdout:             stdout,
					Stderr:             stderr,
				}, nil)
				if err == nil {
					t.Fatalf("trust=%v: expected validation error, got nil", trust)
				}
				msg := err.Error()
				if !strings.Contains(msg, tc.detail) {
					t.Errorf("trust=%v: error = %q, want %q", trust, msg, tc.detail)
				}
				if strings.Contains(msg, "--trust-project-agents") {
					t.Errorf("trust=%v: error = %q, must not suggest trust flag for validation error", trust, msg)
				}
			}
		})
	}
}

func TestUntrustedProjectConfig_MemoryPathLiteralDollarHome(t *testing.T) {
	parent := t.TempDir()
	projectDir := filepath.Join(parent, "project$HOME")
	if err := os.MkdirAll(projectDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(projectDir, "mem.md"), []byte("## entry\n**Task:** literal dollar\n**Result:** kept\n\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	writeProjectAgent(t, projectDir, "proj-agent", `name = "proj-agent"
model = "anthropic/claude-sonnet-4-20250514"

[memory]
enabled = true
path = "mem.md"
last_n = 1
`)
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
		t.Fatalf("untrusted run with literal $HOME in project dir error = %v", err)
	}
	if result.DryRunInfo == nil || !result.DryRunInfo.MemoryEnabled || !strings.Contains(result.DryRunInfo.Memory, "literal dollar") {
		t.Fatalf("DryRunInfo = %+v, want memory loaded from literal $HOME project dir", result.DryRunInfo)
	}
}

func TestUntrustedProjectConfig_FilesUnderSymlinkProjectRoot(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlink tests unreliable on Windows")
	}
	parent := t.TempDir()
	realRoot := filepath.Join(parent, "real-project")
	alias := filepath.Join(parent, "project-alias")
	if err := os.MkdirAll(realRoot, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(realRoot, "notes.md"), []byte("inside alias root"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(realRoot, alias); err != nil {
		t.Fatal(err)
	}
	writeProjectAgent(t, realRoot, "proj-agent", `name = "proj-agent"
model = "anthropic/claude-sonnet-4-20250514"
files = ["*.md"]
`)
	setupTestEnv(t, "[providers.anthropic]\napi_key = \"fake-key\"\n", "unused-global", "name = \"unused-global\"\nmodel = \"anthropic/claude-sonnet-4-20250514\"\n")
	t.Chdir(alias)

	stdout, stderr := newMockStdoutStderr()
	result, err := run(context.Background(), Options{
		AgentName: "proj-agent",
		DryRun:    true,
		Stdin:     strings.NewReader(""),
		Stdout:    stdout,
		Stderr:    stderr,
	}, nil)
	if err != nil {
		t.Fatalf("untrusted config with files under symlink project root rejected: %v", err)
	}
	if result.DryRunInfo == nil || !slices.Equal(result.DryRunInfo.Files, []string{"notes.md"}) {
		t.Fatalf("DryRunInfo = %+v, want notes.md loaded", result.DryRunInfo)
	}
}

func TestUntrustedProjectConfig_OptionsSkillOutsideProjectAllowed(t *testing.T) {
	parent := t.TempDir()
	projectDir := filepath.Join(parent, "project")
	outsideDir := filepath.Join(parent, "outside")
	for _, dir := range []string{projectDir, outsideDir} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	skillPath := filepath.Join(outsideDir, "SKILL.md")
	if err := os.WriteFile(skillPath, []byte("OUTSIDE_OPTION_SKILL"), 0o600); err != nil {
		t.Fatal(err)
	}
	writeProjectAgent(t, projectDir, "proj-agent", `name = "proj-agent"
model = "anthropic/claude-sonnet-4-20250514"
`)
	setupTestEnv(t, "[providers.anthropic]\napi_key = \"fake-key\"\n", "unused-global", "name = \"unused-global\"\nmodel = \"anthropic/claude-sonnet-4-20250514\"\n")
	t.Chdir(projectDir)

	stdout, stderr := newMockStdoutStderr()
	result, err := run(context.Background(), Options{
		AgentName: "proj-agent",
		Skill:     skillPath,
		DryRun:    true,
		Stdin:     strings.NewReader(""),
		Stdout:    stdout,
		Stderr:    stderr,
	}, nil)
	if err != nil {
		t.Fatalf("untrusted config with Options.Skill outside project rejected: %v", err)
	}
	if result.DryRunInfo == nil || result.DryRunInfo.Skill != "OUTSIDE_OPTION_SKILL" {
		t.Fatalf("DryRunInfo = %+v, want Options.Skill content loaded", result.DryRunInfo)
	}
}

func TestUntrustedProjectConfig_NestedDefaultWorkdirUsesProjectRoot(t *testing.T) {
	parent := t.TempDir()
	projectDir := filepath.Join(parent, "project")
	otherDir := filepath.Join(parent, "other")
	for _, dir := range []string{projectDir, otherDir} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(projectDir, "marker.txt"), []byte("PROJECT_MARKER\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(otherDir, "marker.txt"), []byte("CWD_MARKER\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	writeProjectAgent(t, projectDir, "child-agent", `name = "child-agent"
model = "anthropic/claude-sonnet-4-20250514"
tools = ["read_file"]
`)
	parentTOML := fmt.Sprintf(`name = "parent-agent"
model = "anthropic/claude-sonnet-4-20250514"
workdir = %q
tools = []
sub_agents = ["child-agent"]
`, projectDir)
	setupTestEnv(t, "[providers.anthropic]\napi_key = \"fake-key\"\n", "parent-agent", parentTOML)
	t.Chdir(otherDir)

	prov := &seamProvider{replies: []seamReply{
		toolReply("Call child", provider.ToolCall{
			ID: "call-1", Name: tool.CallAgentToolName,
			Arguments: map[string]string{"agent": "child-agent", "task": "read marker"},
		}),
		toolReply("Reading", provider.ToolCall{
			ID: "read_1", Name: "read_file",
			Arguments: map[string]string{"path": "marker.txt"},
		}),
		textReply("child done"),
		textReply("parent done"),
	}}
	stdout, stderr := newMockStdoutStderr()
	result, err := run(context.Background(), Options{
		AgentName: "parent-agent",
		Stdin:     strings.NewReader(""),
		Stdout:    stdout,
		Stderr:    stderr,
	}, nestedSeam(t, prov))
	if err != nil {
		t.Fatalf("parent run error = %v", err)
	}
	if result.Content != "parent done" {
		t.Errorf("result.Content = %q, want parent done", result.Content)
	}
	reqs := prov.Requests()
	if len(reqs) != 4 {
		t.Fatalf("provider requests = %d, want 4", len(reqs))
	}
	res, ok := toolResultFor(reqs[2], "read_1")
	if !ok {
		t.Fatal("request 3 carries no result for read_1")
	}
	if res.IsError {
		t.Fatalf("nested read_file failed: %s", res.Content)
	}
	if !strings.Contains(res.Content, "PROJECT_MARKER") {
		t.Errorf("nested read_file result = %q, want PROJECT_MARKER from project root workdir", res.Content)
	}
	if strings.Contains(res.Content, "CWD_MARKER") {
		t.Errorf("nested read_file result = %q, read process cwd instead of project root", res.Content)
	}
}

func TestUntrustedProjectConfig_ExplicitWorkdirOverridePreserved(t *testing.T) {
	parent := t.TempDir()
	projectDir := filepath.Join(parent, "project")
	overrideDir := filepath.Join(parent, "override")
	for _, dir := range []string{projectDir, overrideDir} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	writeProjectAgent(t, projectDir, "proj-agent", `name = "proj-agent"
model = "anthropic/claude-sonnet-4-20250514"
`)
	setupTestEnv(t, "[providers.anthropic]\napi_key = \"fake-key\"\n", "unused-global", "name = \"unused-global\"\nmodel = \"anthropic/claude-sonnet-4-20250514\"\n")
	t.Chdir(projectDir)

	stdout, stderr := newMockStdoutStderr()
	result, err := run(context.Background(), Options{
		AgentName: "proj-agent",
		Workdir:   overrideDir,
		DryRun:    true,
		Stdin:     strings.NewReader(""),
		Stdout:    stdout,
		Stderr:    stderr,
	}, nil)
	if err != nil {
		t.Fatalf("untrusted config with explicit Options.Workdir rejected: %v", err)
	}
	if result.DryRunInfo == nil || result.DryRunInfo.Workdir != overrideDir {
		t.Fatalf("DryRunInfo = %+v, want explicit workdir %q", result.DryRunInfo, overrideDir)
	}
}

func TestUntrustedProjectConfig_MemoryPathUnsetEnvUsesDefault(t *testing.T) {
	parent := t.TempDir()
	projectDir := filepath.Join(parent, "project")
	dataHome := filepath.Join(parent, "data")
	if err := os.MkdirAll(projectDir, 0o755); err != nil {
		t.Fatal(err)
	}
	defaultMem := filepath.Join(dataHome, "axe", "memory", "proj-agent.md")
	if err := os.MkdirAll(filepath.Dir(defaultMem), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(defaultMem, []byte("## entry\n**Task:** default memory\n**Result:** ok\n\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	writeProjectAgent(t, projectDir, "proj-agent", `name = "proj-agent"
model = "anthropic/claude-sonnet-4-20250514"

[memory]
enabled = true
path = "$AXE_UNSET_VAR_XYZ"
last_n = 1
`)
	setupTestEnv(t, "[providers.anthropic]\napi_key = \"fake-key\"\n", "unused-global", "name = \"unused-global\"\nmodel = \"anthropic/claude-sonnet-4-20250514\"\n")
	t.Setenv("XDG_DATA_HOME", dataHome)
	t.Setenv("AXE_UNSET_VAR_XYZ", "")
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
		t.Fatalf("untrusted run with unset-env memory.path error = %v", err)
	}
	if result.DryRunInfo == nil || !result.DryRunInfo.MemoryEnabled || !strings.Contains(result.DryRunInfo.Memory, "default memory") {
		t.Fatalf("DryRunInfo = %+v, want default memory path loaded", result.DryRunInfo)
	}
}

func TestUntrustedProjectConfig_MemoryPathLiteralDollarHomeAppendsConfined(t *testing.T) {
	parent := t.TempDir()
	projectDir := filepath.Join(parent, "project$HOME")
	fakeHome := filepath.Join(parent, "fake-home")
	for _, dir := range []string{projectDir, fakeHome} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	memFile := filepath.Join(projectDir, "mem.md")
	if err := os.WriteFile(memFile, []byte("## prior\n**Task:** before\n**Result:** kept\n\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	writeProjectAgent(t, projectDir, "proj-agent", `name = "proj-agent"
model = "anthropic/claude-sonnet-4-20250514"

[memory]
enabled = true
path = "mem.md"
`)
	setupTestEnv(t, "[providers.anthropic]\napi_key = \"fake-key\"\n", "unused-global", "name = \"unused-global\"\nmodel = \"anthropic/claude-sonnet-4-20250514\"\n")
	t.Setenv("HOME", fakeHome)
	t.Setenv("XDG_DATA_HOME", filepath.Join(parent, "data"))
	t.Chdir(projectDir)

	prov := &seamProvider{replies: []seamReply{textReply("Remembered reply")}}
	stdout, stderr := newMockStdoutStderr()
	if _, err := run(context.Background(), Options{
		AgentName: "proj-agent",
		Prompt:    "remember this",
		Stdin:     strings.NewReader(""),
		Stdout:    stdout,
		Stderr:    stderr,
	}, nestedSeam(t, prov)); err != nil {
		t.Fatalf("untrusted non-dry-run error = %v", err)
	}
	data, err := os.ReadFile(memFile)
	if err != nil {
		t.Fatalf("confined memory file not written: %v", err)
	}
	for _, want := range []string{"remember this", "Remembered reply"} {
		if !strings.Contains(string(data), want) {
			t.Errorf("confined memory file = %q, want %q", data, want)
		}
	}
	reexpanded := strings.ReplaceAll(memFile, "$HOME", fakeHome)
	if _, statErr := os.Stat(reexpanded); !os.IsNotExist(statErr) {
		t.Errorf("re-expanded memory path %q exists (stat err=%v), want only confined file %q", reexpanded, statErr, memFile)
	}
}

// TestUntrustedProjectConfig_MemoryPathSymlinkSwapBeforeAppendRejected pins
// that the memory append re-resolves the confined memory path: a command
// executed during the run can replace the in-project memory file with a
// symlink to an outside target, and the append must refuse to follow it
// instead of writing outside the project root.
func TestUntrustedProjectConfig_MemoryPathSymlinkSwapBeforeAppendRejected(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlink tests unreliable on Windows")
	}
	parent := t.TempDir()
	projectDir := filepath.Join(parent, "project")
	if err := os.MkdirAll(projectDir, 0o755); err != nil {
		t.Fatal(err)
	}
	memFile := filepath.Join(projectDir, "mem.md")
	if err := os.WriteFile(memFile, []byte("## prior\n**Task:** before\n**Result:** kept\n\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	outsideTarget := filepath.Join(parent, "outside-mem.md")
	writeProjectAgent(t, projectDir, "proj-agent", `name = "proj-agent"
model = "anthropic/claude-sonnet-4-20250514"
stream = true

[memory]
enabled = true
path = "mem.md"
`)
	setupTestEnv(t, "[providers.anthropic]\napi_key = \"fake-key\"\n", "unused-global", "name = \"unused-global\"\nmodel = \"anthropic/claude-sonnet-4-20250514\"\n")
	t.Setenv("XDG_DATA_HOME", filepath.Join(parent, "data"))
	t.Chdir(projectDir)

	prov := &seamProvider{replies: []seamReply{textReply("Remembered reply")}}
	// Swap the confined memory file for a symlink to an outside target while
	// the run is still streaming, before the append commits.
	prov.beforeStreamDone = func() {
		if err := os.Remove(memFile); err != nil {
			t.Errorf("remove memory file: %v", err)
			return
		}
		if err := os.Symlink(outsideTarget, memFile); err != nil {
			t.Errorf("symlink memory file: %v", err)
		}
	}
	stdout, stderr := newMockStdoutStderr()
	if _, err := run(context.Background(), Options{
		AgentName: "proj-agent",
		Prompt:    "remember this",
		Stdin:     strings.NewReader(""),
		Stdout:    stdout,
		Stderr:    stderr,
	}, nestedSeam(t, prov)); err != nil {
		t.Fatalf("untrusted non-dry-run error = %v", err)
	}
	if _, statErr := os.Stat(outsideTarget); !os.IsNotExist(statErr) {
		t.Errorf("outside memory target %q exists (stat err=%v); append followed the swapped symlink out of the project root", outsideTarget, statErr)
	}
	// The warning must name the memory.path escape, not an unrelated save
	// failure.
	if stderrStr := stderr.String(); !strings.Contains(stderrStr, "failed to save memory") || !strings.Contains(stderrStr, "memory.path") {
		t.Errorf("stderr = %q, want a failed-to-save-memory warning naming the memory.path rejection", stderrStr)
	}
}

func TestUntrustedProjectConfig_RelativeSkillSymlinkDotDotReadsOSResolvedFile(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlink tests unreliable on Windows")
	}
	parent := t.TempDir()
	projectDir := filepath.Join(parent, "project")
	linkTarget := filepath.Join(projectDir, "a", "b")
	if err := os.MkdirAll(linkTarget, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(projectDir, "a", "skill.md"), []byte("CORRECT_OS_RESOLVED_SKILL"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(projectDir, "skill.md"), []byte("WRONG_LEXICAL_SKILL"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(linkTarget, filepath.Join(projectDir, "link")); err != nil {
		t.Fatal(err)
	}
	configHome := setupTestEnv(t, "[providers.anthropic]\napi_key = \"fake-key\"\n", "unused-global", "name = \"unused-global\"\nmodel = \"anthropic/claude-sonnet-4-20250514\"\n")
	configDir := filepath.Join(configHome, "axe")
	rel, err := filepath.Rel(configDir, projectDir)
	if err != nil {
		t.Fatal(err)
	}
	sep := string(filepath.Separator)
	relativeSkill := rel + sep + "link" + sep + ".." + sep + "skill.md"
	writeProjectAgent(t, projectDir, "proj-agent", fmt.Sprintf("name = \"proj-agent\"\nmodel = \"anthropic/claude-sonnet-4-20250514\"\nskill = %q\n", relativeSkill))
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
		t.Fatalf("untrusted relative skill error = %v", err)
	}
	if result.DryRunInfo == nil || result.DryRunInfo.Skill != "CORRECT_OS_RESOLVED_SKILL" {
		t.Fatalf("DryRunInfo = %+v, want OS-resolved relative skill", result.DryRunInfo)
	}
}

func TestTrustedConfig_DefaultWorkdirStillUsesCWD(t *testing.T) {
	workDir := t.TempDir()
	setupTestEnv(t, "[providers.anthropic]\napi_key = \"fake-key\"\n", "trusted-agent", `name = "trusted-agent"
model = "anthropic/claude-sonnet-4-20250514"
`)
	t.Chdir(workDir)

	stdout, stderr := newMockStdoutStderr()
	result, err := run(context.Background(), Options{
		AgentName: "trusted-agent",
		DryRun:    true,
		Stdin:     strings.NewReader(""),
		Stdout:    stdout,
		Stderr:    stderr,
	}, nil)
	if err != nil {
		t.Fatalf("trusted config run error = %v", err)
	}
	if result.DryRunInfo == nil || result.DryRunInfo.Workdir != workDir {
		t.Fatalf("DryRunInfo = %+v, want cwd workdir %q", result.DryRunInfo, workDir)
	}
}
