package cmd

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

func writeProjectCLIAgent(t *testing.T, projectDir, name, toml string) {
	t.Helper()
	dir := filepath.Join(projectDir, "axe", "agents")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, name+".toml"), []byte(toml), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestRun_TrustProjectAgentsFlag(t *testing.T) {
	resetRunCmd(t)
	if runCmd.Flags().Lookup("trust-project-agents") == nil {
		t.Fatal("run command lacks --trust-project-agents flag")
	}
	parent := t.TempDir()
	projectDir := filepath.Join(parent, "project")
	outsideDir := filepath.Join(parent, "outside")
	if err := os.MkdirAll(projectDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(outsideDir, 0o755); err != nil {
		t.Fatal(err)
	}
	writeProjectCLIAgent(t, projectDir, "proj-agent", `name = "proj-agent"
model = "anthropic/claude-sonnet-4-20250514"
workdir = "`+outsideDir+`"
`)
	setupRunTestAgent(t, "global-other", "name = \"global-other\"\nmodel = \"anthropic/claude-sonnet-4-20250514\"\n")
	t.Chdir(projectDir)

	buf := new(bytes.Buffer)
	rootCmd.SetOut(buf)
	rootCmd.SetErr(new(bytes.Buffer))
	rootCmd.SetArgs([]string{"run", "proj-agent", "--dry-run"})
	err := rootCmd.Execute()
	var exitErr *ExitError
	if !errors.As(err, &exitErr) {
		t.Fatalf("expected ExitError, got %T: %v", err, err)
	}
	if exitErr.Code != 2 {
		t.Errorf("exit code = %d, want 2", exitErr.Code)
	}
	for _, want := range []string{"workdir", "--trust-project-agents"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error = %q, want %q", err.Error(), want)
		}
	}

	resetRunCmd(t)
	buf = new(bytes.Buffer)
	rootCmd.SetOut(buf)
	rootCmd.SetErr(new(bytes.Buffer))
	rootCmd.SetArgs([]string{"run", "proj-agent", "--dry-run", "--trust-project-agents"})
	if err := rootCmd.Execute(); err != nil {
		t.Fatalf("trusted run error = %v", err)
	}
	if !strings.Contains(buf.String(), outsideDir) {
		t.Errorf("dry-run output = %q, want outside workdir %q", buf.String(), outsideDir)
	}
}

func TestRun_AgentsDirTrustedUnchanged(t *testing.T) {
	resetRunCmd(t)
	parent := t.TempDir()
	projectDir := filepath.Join(parent, "project")
	outsideDir := filepath.Join(parent, "outside")
	explicitDir := filepath.Join(parent, "explicit")
	for _, dir := range []string{projectDir, outsideDir, explicitDir} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(explicitDir, "explicit-agent.toml"), []byte(`name = "explicit-agent"
model = "anthropic/claude-sonnet-4-20250514"
workdir = "`+outsideDir+`"
`), 0o644); err != nil {
		t.Fatal(err)
	}
	setupRunTestAgent(t, "global-other", "name = \"global-other\"\nmodel = \"anthropic/claude-sonnet-4-20250514\"\n")
	t.Chdir(projectDir)

	buf := new(bytes.Buffer)
	rootCmd.SetOut(buf)
	rootCmd.SetErr(new(bytes.Buffer))
	rootCmd.SetArgs([]string{"run", "explicit-agent", "--dry-run", "--agents-dir", explicitDir})
	if err := rootCmd.Execute(); err != nil {
		t.Fatalf("--agents-dir config rejected: %v", err)
	}
	if !strings.Contains(buf.String(), outsideDir) {
		t.Errorf("dry-run output = %q, want outside workdir %q", buf.String(), outsideDir)
	}
}

func TestGC_TrustProjectAgentsFlag(t *testing.T) {
	resetGCCmd(t)
	if gcCmd.Flags().Lookup("trust-project-agents") == nil {
		t.Fatal("gc command lacks --trust-project-agents flag")
	}
	parent := t.TempDir()
	projectDir := filepath.Join(parent, "project")
	outsideDir := filepath.Join(parent, "outside")
	if err := os.MkdirAll(projectDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(outsideDir, 0o755); err != nil {
		t.Fatal(err)
	}
	memPath := filepath.Join(outsideDir, "mem.md")
	original := generateGCEntries(3)
	if err := os.WriteFile(memPath, []byte(original), 0o600); err != nil {
		t.Fatal(err)
	}
	writeProjectCLIAgent(t, projectDir, "mem-agent", `name = "mem-agent"
model = "anthropic/claude-sonnet-4-20250514"

[memory]
enabled = true
path = "`+memPath+`"
last_n = 1
`)
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_DATA_HOME", filepath.Join(parent, "data"))
	t.Chdir(projectDir)

	rootCmd.SetOut(new(bytes.Buffer))
	rootCmd.SetErr(new(bytes.Buffer))
	rootCmd.SetArgs([]string{"gc", "mem-agent", "--dry-run"})
	err := rootCmd.Execute()
	var exitErr *ExitError
	if !errors.As(err, &exitErr) {
		t.Fatalf("expected ExitError, got %T: %v", err, err)
	}
	if exitErr.Code != 2 {
		t.Errorf("exit code = %d, want 2", exitErr.Code)
	}
	for _, want := range []string{"memory.path", "--trust-project-agents"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error = %q, want %q", err.Error(), want)
		}
	}
	if data, readErr := os.ReadFile(memPath); readErr != nil || string(data) != original {
		t.Fatalf("untrusted gc modified memory file: err=%v data=%q", readErr, data)
	}

	// Trust flag restores access to the outside memory path.
	resetGCCmd(t)
	captured := ""
	server := startGCMockServer(t, &captured, new(sync.Mutex), "analysis")
	defer server.Close()
	t.Setenv("ANTHROPIC_API_KEY", "test-key")
	t.Setenv("AXE_ANTHROPIC_BASE_URL", server.URL)
	buf := new(bytes.Buffer)
	rootCmd.SetOut(buf)
	rootCmd.SetErr(new(bytes.Buffer))
	rootCmd.SetArgs([]string{"gc", "mem-agent", "--dry-run", "--trust-project-agents"})
	if err := rootCmd.Execute(); err != nil {
		t.Fatalf("trusted gc error = %v", err)
	}
	if !strings.Contains(buf.String(), "Analysis") {
		t.Errorf("gc output = %q, want analysis", buf.String())
	}
	if data, readErr := os.ReadFile(memPath); readErr != nil || string(data) != original {
		t.Fatalf("dry-run gc modified memory file: err=%v data=%q", readErr, data)
	}
}

func TestGC_TrustProjectAgentsPathEscapes(t *testing.T) {
	cases := []struct {
		name  string
		setup func(t *testing.T, projectDir, outsideDir string) string
	}{
		{
			name: "traversal escape",
			setup: func(t *testing.T, projectDir, outsideDir string) string {
				return "../outside/mem.md"
			},
		},
		{
			name: "symlink escape",
			setup: func(t *testing.T, projectDir, outsideDir string) string {
				if err := os.Symlink(filepath.Join(outsideDir, "mem.md"), filepath.Join(projectDir, "memlink.md")); err != nil {
					t.Fatal(err)
				}
				return "memlink.md"
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			resetGCCmd(t)
			parent := t.TempDir()
			projectDir := filepath.Join(parent, "project")
			outsideDir := filepath.Join(parent, "outside")
			for _, dir := range []string{projectDir, outsideDir} {
				if err := os.MkdirAll(dir, 0o755); err != nil {
					t.Fatal(err)
				}
			}
			memPath := filepath.Join(outsideDir, "mem.md")
			original := generateGCEntries(3)
			if err := os.WriteFile(memPath, []byte(original), 0o600); err != nil {
				t.Fatal(err)
			}
			tomlPath := tc.setup(t, projectDir, outsideDir)
			writeProjectCLIAgent(t, projectDir, "mem-agent", fmt.Sprintf(`name = "mem-agent"
model = "anthropic/claude-sonnet-4-20250514"

[memory]
enabled = true
path = %q
last_n = 1
`, tomlPath))
			t.Setenv("XDG_CONFIG_HOME", t.TempDir())
			t.Setenv("XDG_DATA_HOME", filepath.Join(parent, "data"))
			t.Chdir(projectDir)

			rootCmd.SetOut(new(bytes.Buffer))
			rootCmd.SetErr(new(bytes.Buffer))
			rootCmd.SetArgs([]string{"gc", "mem-agent", "--dry-run"})
			err := rootCmd.Execute()
			var exitErr *ExitError
			if !errors.As(err, &exitErr) {
				t.Fatalf("expected ExitError, got %T: %v", err, err)
			}
			if exitErr.Code != 2 {
				t.Errorf("exit code = %d, want 2", exitErr.Code)
			}
			for _, want := range []string{"memory.path", "--trust-project-agents"} {
				if !strings.Contains(err.Error(), want) {
					t.Errorf("error = %q, want %q", err.Error(), want)
				}
			}
			if data, readErr := os.ReadFile(memPath); readErr != nil || string(data) != original {
				t.Fatalf("untrusted gc modified memory file: err=%v data=%q", readErr, data)
			}

			// Trust flag restores access to the escaped memory path.
			resetGCCmd(t)
			captured := ""
			server := startGCMockServer(t, &captured, new(sync.Mutex), "analysis")
			defer server.Close()
			t.Setenv("ANTHROPIC_API_KEY", "test-key")
			t.Setenv("AXE_ANTHROPIC_BASE_URL", server.URL)
			buf := new(bytes.Buffer)
			rootCmd.SetOut(buf)
			rootCmd.SetErr(new(bytes.Buffer))
			rootCmd.SetArgs([]string{"gc", "mem-agent", "--dry-run", "--trust-project-agents"})
			if err := rootCmd.Execute(); err != nil {
				t.Fatalf("trusted gc error = %v", err)
			}
			if !strings.Contains(buf.String(), "Analysis") {
				t.Errorf("gc output = %q, want analysis", buf.String())
			}
			if data, readErr := os.ReadFile(memPath); readErr != nil || string(data) != original {
				t.Fatalf("dry-run gc modified memory file: err=%v data=%q", readErr, data)
			}
		})
	}
}

func TestGC_AgentsDirTrustedUnchanged(t *testing.T) {
	resetGCCmd(t)
	parent := t.TempDir()
	projectDir := filepath.Join(parent, "project")
	outsideDir := filepath.Join(parent, "outside")
	explicitDir := filepath.Join(parent, "explicit")
	for _, dir := range []string{projectDir, outsideDir, explicitDir} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	memPath := filepath.Join(outsideDir, "mem.md")
	if err := os.WriteFile(memPath, []byte(generateGCEntries(2)), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(explicitDir, "mem-agent.toml"), []byte(`name = "mem-agent"
model = "anthropic/claude-sonnet-4-20250514"

[memory]
enabled = true
path = "`+memPath+`"
last_n = 1
`), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_DATA_HOME", filepath.Join(parent, "data"))
	captured := ""
	server := startGCMockServer(t, &captured, new(sync.Mutex), "analysis")
	defer server.Close()
	t.Setenv("ANTHROPIC_API_KEY", "test-key")
	t.Setenv("AXE_ANTHROPIC_BASE_URL", server.URL)
	t.Chdir(projectDir)

	buf := new(bytes.Buffer)
	rootCmd.SetOut(buf)
	rootCmd.SetErr(new(bytes.Buffer))
	rootCmd.SetArgs([]string{"gc", "mem-agent", "--dry-run", "--agents-dir", explicitDir})
	if err := rootCmd.Execute(); err != nil {
		t.Fatalf("--agents-dir gc rejected: %v", err)
	}
	if !strings.Contains(buf.String(), "Analysis") {
		t.Errorf("gc output = %q, want analysis", buf.String())
	}
}

func TestGC_UntrustedMemoryPathLiteralDollarHome(t *testing.T) {
	resetGCCmd(t)
	parent := t.TempDir()
	projectDir := filepath.Join(parent, "project$HOME")
	if err := os.MkdirAll(projectDir, 0o755); err != nil {
		t.Fatal(err)
	}
	original := generateGCEntries(1)
	if err := os.WriteFile(filepath.Join(projectDir, "mem.md"), []byte(original), 0o600); err != nil {
		t.Fatal(err)
	}
	writeProjectCLIAgent(t, projectDir, "mem-agent", `name = "mem-agent"
model = "anthropic/claude-sonnet-4-20250514"

[memory]
enabled = true
path = "mem.md"
last_n = 1
`)
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_DATA_HOME", filepath.Join(parent, "data"))
	t.Chdir(projectDir)

	captured := ""
	server := startGCMockServer(t, &captured, new(sync.Mutex), "analysis")
	defer server.Close()
	t.Setenv("ANTHROPIC_API_KEY", "test-key")
	t.Setenv("AXE_ANTHROPIC_BASE_URL", server.URL)

	buf := new(bytes.Buffer)
	rootCmd.SetOut(buf)
	rootCmd.SetErr(new(bytes.Buffer))
	rootCmd.SetArgs([]string{"gc", "mem-agent", "--dry-run"})
	if err := rootCmd.Execute(); err != nil {
		t.Fatalf("gc with literal $HOME in project dir error = %v", err)
	}
	if !strings.Contains(buf.String(), "--- Analysis ---") {
		t.Errorf("gc output = %q, want analysis (memory under literal $HOME project dir loaded)", buf.String())
	}
	if !strings.Contains(captured, "## ") {
		t.Errorf("gc request did not include memory entries: %q", captured)
	}
}

func TestGC_UntrustedMemoryPathUnsetEnvUsesDefault(t *testing.T) {
	resetGCCmd(t)
	parent := t.TempDir()
	projectDir := filepath.Join(parent, "project")
	dataHome := filepath.Join(parent, "data")
	if err := os.MkdirAll(projectDir, 0o755); err != nil {
		t.Fatal(err)
	}
	defaultMem := filepath.Join(dataHome, "axe", "memory", "mem-agent.md")
	if err := os.MkdirAll(filepath.Dir(defaultMem), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(defaultMem, []byte(generateGCEntries(1)), 0o600); err != nil {
		t.Fatal(err)
	}
	writeProjectCLIAgent(t, projectDir, "mem-agent", `name = "mem-agent"
model = "anthropic/claude-sonnet-4-20250514"

[memory]
enabled = true
path = "$AXE_UNSET_VAR_XYZ"
last_n = 1
`)
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_DATA_HOME", dataHome)
	t.Setenv("AXE_UNSET_VAR_XYZ", "")
	t.Chdir(projectDir)

	captured := ""
	server := startGCMockServer(t, &captured, new(sync.Mutex), "analysis")
	defer server.Close()
	t.Setenv("ANTHROPIC_API_KEY", "test-key")
	t.Setenv("AXE_ANTHROPIC_BASE_URL", server.URL)

	buf := new(bytes.Buffer)
	rootCmd.SetOut(buf)
	rootCmd.SetErr(new(bytes.Buffer))
	rootCmd.SetArgs([]string{"gc", "mem-agent", "--dry-run"})
	if err := rootCmd.Execute(); err != nil {
		t.Fatalf("gc with unset-env memory.path error = %v", err)
	}
	if !strings.Contains(buf.String(), "--- Analysis ---") {
		t.Errorf("gc output = %q, want analysis (default memory path loaded)", buf.String())
	}
	if !strings.Contains(captured, "## ") {
		t.Errorf("gc request did not include default memory entries: %q", captured)
	}
}
