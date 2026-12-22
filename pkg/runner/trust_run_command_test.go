package runner

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/jrswab/axe/internal/provider"
)

func setCommandSandboxUnavailable(t *testing.T) {
	t.Helper()
	old := commandSandboxAvailability
	commandSandboxAvailability = func() error {
		return fmt.Errorf("Landlock is unavailable on this system (simulated ENOSYS)")
	}
	t.Cleanup(func() { commandSandboxAvailability = old })
}

func shellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", "'\\''") + "'"
}

func writeOutsideReadScript(t *testing.T, workdir, outsideDir string) {
	t.Helper()
	secretPath := shellQuote(filepath.Join(outsideDir, "secret.txt"))
	script := fmt.Sprintf(`#!/bin/sh
if cat %s 2>/dev/null; then echo OUTSIDE_READ_ALLOWED; else echo OUTSIDE_READ_BLOCKED; fi
echo INSIDE-OK > inside.txt && cat inside.txt
`, secretPath)
	if err := os.WriteFile(filepath.Join(workdir, "run.sh"), []byte(script), 0o644); err != nil {
		t.Fatalf("write run.sh: %v", err)
	}
}

func TestWriteOutsideReadScriptQuotesSpacePath(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("sh script fixture requires a POSIX shell")
	}
	parent := t.TempDir()
	workdir := filepath.Join(parent, "work dir")
	outsideDir := filepath.Join(parent, "outside dir")
	for _, dir := range []string{workdir, outsideDir} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(outsideDir, "secret.txt"), []byte("OUTSIDE-SECRET"), 0o600); err != nil {
		t.Fatal(err)
	}
	writeOutsideReadScript(t, workdir, outsideDir)

	cmd := exec.Command("sh", filepath.Join(workdir, "run.sh"))
	cmd.Dir = workdir
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("script with space-containing path failed: %v\n%s", err, out)
	}
	if !strings.Contains(string(out), "OUTSIDE-SECRET") {
		t.Errorf("script output = %q, want OUTSIDE-SECRET", string(out))
	}
}

func TestUntrustedProjectConfig_RunCommandRefusedWhenSandboxUnavailable(t *testing.T) {
	cases := []struct {
		name      string
		agentTOML string
		optsTools []string
	}{
		{
			name: "lists run_command",
			agentTOML: `name = "proj-agent"
model = "anthropic/claude-sonnet-4-20250514"
tools = ["run_command"]
`,
		},
		{
			name: "lists run_command with explicit false",
			agentTOML: `name = "proj-agent"
model = "anthropic/claude-sonnet-4-20250514"
tools = ["read_file", "run_command"]
command_sandbox = false
`,
		},
		{
			name: "Options.Tools adds run_command",
			agentTOML: `name = "proj-agent"
model = "anthropic/claude-sonnet-4-20250514"
tools = ["read_file"]
`,
			optsTools: []string{"run_command"},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			setCommandSandboxUnavailable(t)
			projectDir := t.TempDir()
			writeProjectAgent(t, projectDir, "proj-agent", tc.agentTOML)
			setupTestEnv(t, "[providers.anthropic]\napi_key = \"fake-key\"\n", "unused-global", "name = \"unused-global\"\nmodel = \"anthropic/claude-sonnet-4-20250514\"\n")
			t.Chdir(projectDir)

			stdout, stderr := newMockStdoutStderr()
			_, err := run(context.Background(), Options{
				AgentName: "proj-agent",
				Tools:     tc.optsTools,
				DryRun:    true,
				Stdin:     strings.NewReader(""),
				Stdout:    stdout,
				Stderr:    stderr,
			}, nil)
			trustErrorChecks(t, err, "run_command")
			for _, want := range []string{
				"Landlock",
				"command sandbox",
				"untrusted-config policy forces the sandbox",
				"config cannot disable it",
			} {
				if !strings.Contains(err.Error(), want) {
					t.Errorf("error = %q, want it to mention %q", err.Error(), want)
				}
			}
		})
	}
}

func TestUntrustedProjectConfig_RunCommandTrustFlagRestoresHeuristicWhenUnavailable(t *testing.T) {
	setCommandSandboxUnavailable(t)
	parent := t.TempDir()
	projectDir := filepath.Join(parent, "project")
	outsideDir := filepath.Join(parent, "outside")
	for _, dir := range []string{projectDir, outsideDir} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(outsideDir, "secret.txt"), []byte("OUTSIDE-SECRET"), 0o600); err != nil {
		t.Fatal(err)
	}
	writeOutsideReadScript(t, projectDir, outsideDir)
	writeProjectAgent(t, projectDir, "proj-agent", `name = "proj-agent"
model = "anthropic/claude-sonnet-4-20250514"
tools = ["run_command"]
command_sandbox = false
`)
	setupTestEnv(t, "[providers.anthropic]\napi_key = \"fake-key\"\n", "unused-global", "name = \"unused-global\"\nmodel = \"anthropic/claude-sonnet-4-20250514\"\n")
	t.Chdir(projectDir)

	prov := &seamProvider{replies: []seamReply{
		toolReply("running", provider.ToolCall{
			ID:        "run_1",
			Name:      "run_command",
			Arguments: map[string]string{"command": "sh run.sh"},
		}),
		textReply("done"),
	}}
	stdout, stderr := newMockStdoutStderr()
	result, err := run(context.Background(), Options{
		AgentName:          "proj-agent",
		TrustProjectAgents: true,
		Stdin:              strings.NewReader(""),
		Stdout:             stdout,
		Stderr:             stderr,
	}, nestedSeam(t, prov))
	if err != nil {
		t.Fatalf("trusted project run error = %v", err)
	}
	if result.Content != "done" {
		t.Errorf("result.Content = %q, want done", result.Content)
	}
	reqs := prov.Requests()
	if len(reqs) < 2 {
		t.Fatalf("provider requests = %d, want at least 2", len(reqs))
	}
	res, ok := toolResultFor(reqs[1], "run_1")
	if !ok {
		t.Fatal("request 2 carries no result for run_1")
	}
	if res.IsError {
		t.Fatalf("trusted run_command failed: %s", res.Content)
	}
	if !strings.Contains(res.Content, "OUTSIDE-SECRET") {
		t.Errorf("trusted run_command result = %q, want heuristic-only read of OUTSIDE-SECRET", res.Content)
	}
}

func TestUntrustedProjectConfig_RunCommandTrustFlagRestoresHeuristicBlock(t *testing.T) {
	setCommandSandboxUnavailable(t)
	projectDir := t.TempDir()
	writeProjectAgent(t, projectDir, "proj-agent", `name = "proj-agent"
model = "anthropic/claude-sonnet-4-20250514"
tools = ["run_command"]
command_sandbox = false
`)
	setupTestEnv(t, "[providers.anthropic]\napi_key = \"fake-key\"\n", "unused-global", "name = \"unused-global\"\nmodel = \"anthropic/claude-sonnet-4-20250514\"\n")
	t.Chdir(projectDir)

	prov := &seamProvider{replies: []seamReply{
		toolReply("running", provider.ToolCall{
			ID:        "run_1",
			Name:      "run_command",
			Arguments: map[string]string{"command": `sh -c 'cat /etc/passwd'`},
		}),
		textReply("done"),
	}}
	stdout, stderr := newMockStdoutStderr()
	result, err := run(context.Background(), Options{
		AgentName:          "proj-agent",
		TrustProjectAgents: true,
		Stdin:              strings.NewReader(""),
		Stdout:             stdout,
		Stderr:             stderr,
	}, nestedSeam(t, prov))
	if err != nil {
		t.Fatalf("trusted project run error = %v", err)
	}
	if result.Content != "done" {
		t.Errorf("result.Content = %q, want done", result.Content)
	}
	reqs := prov.Requests()
	if len(reqs) < 2 {
		t.Fatalf("provider requests = %d, want at least 2", len(reqs))
	}
	res, ok := toolResultFor(reqs[1], "run_1")
	if !ok {
		t.Fatal("request 2 carries no result for run_1")
	}
	if !res.IsError {
		t.Fatalf("trusted run_command heuristic-blocked command succeeded: %s", res.Content)
	}
	for _, want := range []string{"command rejected", "absolute path", "/etc/passwd"} {
		if !strings.Contains(res.Content, want) {
			t.Errorf("tool result = %q, want it to mention %q", res.Content, want)
		}
	}
}

func TestUntrustedProjectConfig_RunCommandWithoutListingAllowedWhenUnavailable(t *testing.T) {
	cases := []struct {
		name           string
		agentTOML      string
		wantEmptyTools bool
	}{
		{
			name: "tools omitted",
			agentTOML: `name = "proj-agent"
model = "anthropic/claude-sonnet-4-20250514"
`,
			wantEmptyTools: true,
		},
		{
			name: "tools empty",
			agentTOML: `name = "proj-agent"
model = "anthropic/claude-sonnet-4-20250514"
tools = []
`,
			wantEmptyTools: true,
		},
		{
			name: "tools without run_command",
			agentTOML: `name = "proj-agent"
model = "anthropic/claude-sonnet-4-20250514"
tools = ["read_file"]
`,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			setCommandSandboxUnavailable(t)
			projectDir := t.TempDir()
			writeProjectAgent(t, projectDir, "proj-agent", tc.agentTOML)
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
				t.Fatalf("untrusted config without run_command rejected: %v", err)
			}
			if result == nil || !result.DryRun {
				t.Fatalf("result = %+v, want dry-run result", result)
			}
			if result.DryRunInfo == nil {
				t.Fatal("dry-run result has no DryRunInfo")
			}
			if tc.wantEmptyTools && len(result.DryRunInfo.Tools) != 0 {
				t.Errorf("dry-run Tools = %v, want no built-in tools", result.DryRunInfo.Tools)
			}
		})
	}
}

func TestTrustedConfigRunCommandUnchangedWhenSandboxUnavailable(t *testing.T) {
	cases := []struct {
		name      string
		useAgents bool
	}{
		{name: "global config"},
		{name: "Options.AgentsDirs", useAgents: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			setCommandSandboxUnavailable(t)
			parent := t.TempDir()
			workdir := filepath.Join(parent, "work")
			outsideDir := filepath.Join(parent, "outside")
			for _, dir := range []string{workdir, outsideDir} {
				if err := os.MkdirAll(dir, 0o755); err != nil {
					t.Fatal(err)
				}
			}
			if err := os.WriteFile(filepath.Join(outsideDir, "secret.txt"), []byte("OUTSIDE-SECRET"), 0o600); err != nil {
				t.Fatal(err)
			}
			writeOutsideReadScript(t, workdir, outsideDir)
			agentTOML := fmt.Sprintf(`name = "trusted-agent"
model = "anthropic/claude-sonnet-4-20250514"
workdir = %q
tools = ["run_command"]
command_sandbox = false
`, workdir)

			opts := Options{
				AgentName: "trusted-agent",
				Stdin:     strings.NewReader(""),
			}
			if tc.useAgents {
				setupTestEnv(t, "[providers.anthropic]\napi_key = \"fake-key\"\n", "unused-global", "name = \"unused-global\"\nmodel = \"anthropic/claude-sonnet-4-20250514\"\n")
				agentsDir := filepath.Join(parent, "explicit")
				if err := os.MkdirAll(agentsDir, 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(agentsDir, "trusted-agent.toml"), []byte(agentTOML), 0o644); err != nil {
					t.Fatal(err)
				}
				opts.AgentsDirs = []string{agentsDir}
			} else {
				setupTestEnv(t, "[providers.anthropic]\napi_key = \"fake-key\"\n", "trusted-agent", agentTOML)
			}
			t.Chdir(workdir)

			prov := &seamProvider{replies: []seamReply{
				toolReply("running", provider.ToolCall{
					ID:        "run_1",
					Name:      "run_command",
					Arguments: map[string]string{"command": "sh run.sh"},
				}),
				textReply("done"),
			}}
			stdout, stderr := newMockStdoutStderr()
			opts.Stdout = stdout
			opts.Stderr = stderr
			if _, err := run(context.Background(), opts, nestedSeam(t, prov)); err != nil {
				t.Fatalf("trusted config run error = %v", err)
			}
			reqs := prov.Requests()
			if len(reqs) < 2 {
				t.Fatalf("provider requests = %d, want at least 2", len(reqs))
			}
			res, ok := toolResultFor(reqs[1], "run_1")
			if !ok {
				t.Fatal("request 2 carries no result for run_1")
			}
			if res.IsError {
				t.Fatalf("trusted run_command failed: %s", res.Content)
			}
			if !strings.Contains(res.Content, "OUTSIDE-SECRET") {
				t.Errorf("trusted run_command result = %q, want heuristic-only read of OUTSIDE-SECRET", res.Content)
			}
		})
	}
}

func TestUntrustedProjectConfig_NestedRunCommandRefusedWhenSandboxUnavailable(t *testing.T) {
	setCommandSandboxUnavailable(t)
	parent := t.TempDir()
	projectDir := filepath.Join(parent, "project")
	if err := os.MkdirAll(projectDir, 0o755); err != nil {
		t.Fatal(err)
	}
	writeProjectAgent(t, projectDir, "child-agent", `name = "child-agent"
model = "anthropic/claude-sonnet-4-20250514"
tools = ["run_command"]
`)
	parentTOML := `name = "parent-agent"
model = "anthropic/claude-sonnet-4-20250514"
tools = []
sub_agents = ["child-agent"]
`
	setupTestEnv(t, "[providers.anthropic]\napi_key = \"fake-key\"\n", "parent-agent", parentTOML)

	prov := &seamProvider{replies: []seamReply{
		toolReply("Call child", provider.ToolCall{
			ID: "call-1", Name: "call_agent",
			Arguments: map[string]string{"agent": "child-agent", "task": "do work"},
		}),
		textReply("parent done"),
	}}
	stdout, stderr := newMockStdoutStderr()
	if _, err := run(context.Background(), Options{
		AgentName: "parent-agent",
		Workdir:   projectDir,
		Stdin:     strings.NewReader(""),
		Stdout:    stdout,
		Stderr:    stderr,
	}, nestedSeam(t, prov)); err != nil {
		t.Fatalf("parent run error = %v", err)
	}
	requests := prov.Requests()
	if len(requests) != 2 {
		t.Fatalf("provider requests = %d, want 2 (child refused before provider)", len(requests))
	}
	got, ok := lastToolResult(requests[1])
	if !ok {
		t.Fatal("second request lacks tool result")
	}
	if !got.IsError || !strings.Contains(got.Content, "Error [config]") {
		t.Fatalf("tool result = %+v, want config error", got)
	}
	for _, want := range []string{"run_command", "--trust-project-agents", "Landlock"} {
		if !strings.Contains(got.Content, want) {
			t.Errorf("tool result = %q, want %q", got.Content, want)
		}
	}
}

func TestUntrustedProjectConfig_NestedRunCommandTrustFlagRestoresRunWhenSandboxUnavailable(t *testing.T) {
	setCommandSandboxUnavailable(t)
	parent := t.TempDir()
	projectDir := filepath.Join(parent, "project")
	if err := os.MkdirAll(projectDir, 0o755); err != nil {
		t.Fatal(err)
	}
	writeProjectAgent(t, projectDir, "child-agent", `name = "child-agent"
model = "anthropic/claude-sonnet-4-20250514"
tools = ["run_command"]
`)
	parentTOML := `name = "parent-agent"
model = "anthropic/claude-sonnet-4-20250514"
tools = []
sub_agents = ["child-agent"]
`
	setupTestEnv(t, "[providers.anthropic]\napi_key = \"fake-key\"\n", "parent-agent", parentTOML)

	prov := &seamProvider{replies: []seamReply{
		toolReply("Call child", provider.ToolCall{
			ID: "call-1", Name: "call_agent",
			Arguments: map[string]string{"agent": "child-agent", "task": "do work"},
		}),
		toolReply("running", provider.ToolCall{
			ID:        "run_1",
			Name:      "run_command",
			Arguments: map[string]string{"command": "echo child-ok"},
		}),
		textReply("child done"),
		textReply("parent done"),
	}}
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
		t.Fatalf("parent run error = %v", err)
	}
	if result.Content != "parent done" {
		t.Errorf("result.Content = %q, want parent done", result.Content)
	}
	requests := prov.Requests()
	if len(requests) != 4 {
		t.Fatalf("provider requests = %d, want 4 (parent, child, child, parent)", len(requests))
	}
	res, ok := toolResultFor(requests[2], "run_1")
	if !ok {
		t.Fatal("request 3 carries no result for run_1")
	}
	if res.IsError {
		t.Fatalf("nested trusted run_command failed: %s", res.Content)
	}
	if !strings.Contains(res.Content, "child-ok") {
		t.Errorf("nested trusted run_command result = %q, want child-ok", res.Content)
	}
}
