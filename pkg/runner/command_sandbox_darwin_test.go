//go:build darwin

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

func requireSandboxExecRunner(t *testing.T) {
	t.Helper()
	if err := tool.CommandSandboxAvailable(); err != nil {
		t.Skipf("sandbox-exec unavailable on this macOS host: %v", err)
	}
}

func runDarwinSandboxAgent(t *testing.T, tomlExtra string, opts Options) provider.ToolResult {
	t.Helper()
	workdir := t.TempDir()
	outside := t.TempDir()
	if err := os.WriteFile(filepath.Join(outside, "secret.txt"), []byte("OUTSIDE-SECRET"), 0o644); err != nil {
		t.Fatalf("write outside file: %v", err)
	}
	script := fmt.Sprintf("#!/bin/sh\ncat %s 2>/dev/null || echo OUTSIDE_BLOCKED\n", shellQuote(filepath.Join(outside, "secret.txt")))
	if err := os.WriteFile(filepath.Join(workdir, "run.sh"), []byte(script), 0o644); err != nil {
		t.Fatalf("write script: %v", err)
	}

	prov := &seamProvider{replies: []seamReply{
		toolReply("running", provider.ToolCall{
			ID:        "sandbox_1",
			Name:      "run_command",
			Arguments: map[string]string{"command": "sh run.sh"},
		}),
		textReply("done"),
	}}
	agentTOML := fmt.Sprintf(`name = "sandbox-agent"
model = "anthropic/claude-sonnet-4-20250514"
tools = ["run_command"]
%s`, tomlExtra)
	setupTestEnv(t, "[providers.anthropic]\napi_key = \"fake-key\"\n", "sandbox-agent", agentTOML)

	opts.AgentName = "sandbox-agent"
	opts.Workdir = workdir
	opts.Stdin = strings.NewReader("")
	stdout, stderr := newMockStdoutStderr()
	opts.Stdout = stdout
	opts.Stderr = stderr

	if _, err := run(context.Background(), opts, nestedSeam(t, prov)); err != nil {
		t.Fatalf("run() error = %v", err)
	}
	reqs := prov.Requests()
	if len(reqs) < 2 {
		t.Fatalf("provider requests = %d, want at least 2", len(reqs))
	}
	res, ok := toolResultFor(reqs[1], "sandbox_1")
	if !ok {
		t.Fatal("request 2 carries no result for sandbox_1")
	}
	return res
}

func TestCommandSandboxDarwin_TOMLKeyEnablesSandbox(t *testing.T) {
	requireSandboxExecRunner(t)
	res := runDarwinSandboxAgent(t, "command_sandbox = true\n", Options{})
	if strings.Contains(res.Content, "OUTSIDE-SECRET") {
		t.Fatalf("TOML command_sandbox did not block outside read: %q", res.Content)
	}
	if !strings.Contains(res.Content, "OUTSIDE_BLOCKED") {
		t.Errorf("result = %q, want OUTSIDE_BLOCKED", res.Content)
	}
}

func TestCommandSandboxDarwin_OptionsFieldEnablesSandbox(t *testing.T) {
	requireSandboxExecRunner(t)
	res := runDarwinSandboxAgent(t, "", Options{CommandSandbox: true})
	if strings.Contains(res.Content, "OUTSIDE-SECRET") {
		t.Fatalf("Options.CommandSandbox did not block outside read: %q", res.Content)
	}
	if !strings.Contains(res.Content, "OUTSIDE_BLOCKED") {
		t.Errorf("result = %q, want OUTSIDE_BLOCKED", res.Content)
	}
}

func TestCommandSandboxDarwin_ZeroValueKeepsHeuristicOnly(t *testing.T) {
	res := runDarwinSandboxAgent(t, "", Options{})
	if res.IsError {
		t.Fatalf("default run_command failed: %s", res.Content)
	}
	if !strings.Contains(res.Content, "OUTSIDE-SECRET") {
		t.Errorf("zero-value command sandbox changed default behavior: %q", res.Content)
	}
}

func TestUntrustedProjectConfig_DarwinRunCommandRefusedWhenSandboxExecUnavailable(t *testing.T) {
	// A failing macOS availability probe (sandbox-exec missing or unable to
	// start) refuses an untrusted project config listing run_command at
	// load, with the sandbox-exec error text, before any provider call.
	old := commandSandboxAvailability
	commandSandboxAvailability = func() error {
		return fmt.Errorf("command_sandbox is enabled but sandbox-exec is unavailable on this system (/usr/bin/sandbox-exec probe failed: exit status 1): the run_command sandbox on macOS requires /usr/bin/sandbox-exec to exist and start; Apple has deprecated sandbox-exec and it may be missing in a future macOS; disable command_sandbox, use --trust-project-agents for an untrusted project config, or run axe in Docker for isolation")
	}
	t.Cleanup(func() { commandSandboxAvailability = old })

	projectDir := t.TempDir()
	writeProjectAgent(t, projectDir, "proj-agent", `name = "proj-agent"
model = "anthropic/claude-sonnet-4-20250514"
tools = ["run_command"]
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
	trustErrorChecks(t, err, "run_command")
	for _, want := range []string{
		"sandbox-exec is unavailable",
		"/usr/bin/sandbox-exec",
		"Docker",
		"--trust-project-agents",
		"untrusted-config policy forces the sandbox",
		"config cannot disable it",
	} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error = %q, want it to mention %q", err.Error(), want)
		}
	}
}

func TestUntrustedProjectConfig_DarwinForcesCommandSandbox(t *testing.T) {
	requireSandboxExecRunner(t)
	cases := []struct {
		name      string
		agentTOML string
		opts      Options
	}{
		{
			name: "default command_sandbox false",
			agentTOML: `name = "proj-agent"
model = "anthropic/claude-sonnet-4-20250514"
tools = ["run_command"]
`,
		},
		{
			name: "explicit command_sandbox false cannot disable",
			agentTOML: `name = "proj-agent"
model = "anthropic/claude-sonnet-4-20250514"
tools = ["run_command"]
command_sandbox = false
`,
			opts: Options{CommandSandbox: false},
		},
		{
			name: "Options.Tools adds run_command",
			agentTOML: `name = "proj-agent"
model = "anthropic/claude-sonnet-4-20250514"
tools = ["read_file"]
`,
			opts: Options{Tools: []string{"run_command"}},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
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
			writeProjectAgent(t, projectDir, "proj-agent", tc.agentTOML)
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
			opts := tc.opts
			opts.AgentName = "proj-agent"
			opts.Stdin = strings.NewReader("")
			stdout, stderr := newMockStdoutStderr()
			opts.Stdout = stdout
			opts.Stderr = stderr
			if _, err := run(context.Background(), opts, nestedSeam(t, prov)); err != nil {
				t.Fatalf("run() error = %v", err)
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
				t.Fatalf("run_command failed: %s", res.Content)
			}
			for _, want := range []string{"OUTSIDE_READ_BLOCKED", "INSIDE-OK"} {
				if !strings.Contains(res.Content, want) {
					t.Errorf("result = %q, want %q", res.Content, want)
				}
			}
			for _, forbidden := range []string{"OUTSIDE-SECRET", "OUTSIDE_READ_ALLOWED"} {
				if strings.Contains(res.Content, forbidden) {
					t.Errorf("result = %q, must not contain %q", res.Content, forbidden)
				}
			}
		})
	}
}

func TestUntrustedProjectConfig_DarwinNestedRunCommandForcesCommandSandbox(t *testing.T) {
	requireSandboxExecRunner(t)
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
	writeProjectAgent(t, projectDir, "child-agent", `name = "child-agent"
model = "anthropic/claude-sonnet-4-20250514"
tools = ["run_command"]
`)
	parentTOML := fmt.Sprintf(`name = "parent-agent"
model = "anthropic/claude-sonnet-4-20250514"
workdir = %q
tools = []
sub_agents = ["child-agent"]
`, projectDir)
	setupTestEnv(t, "[providers.anthropic]\napi_key = \"fake-key\"\n", "parent-agent", parentTOML)
	t.Chdir(projectDir)

	prov := &seamProvider{replies: []seamReply{
		toolReply("Call child", provider.ToolCall{
			ID: "call-1", Name: "call_agent",
			Arguments: map[string]string{"agent": "child-agent", "task": "do work"},
		}),
		toolReply("running", provider.ToolCall{
			ID:        "run_1",
			Name:      "run_command",
			Arguments: map[string]string{"command": "sh run.sh"},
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
	res, ok := toolResultFor(reqs[2], "run_1")
	if !ok {
		t.Fatal("request 3 carries no result for run_1")
	}
	if res.IsError {
		t.Fatalf("nested run_command failed: %s", res.Content)
	}
	for _, want := range []string{"OUTSIDE_READ_BLOCKED", "INSIDE-OK"} {
		if !strings.Contains(res.Content, want) {
			t.Errorf("nested result = %q, want %q", res.Content, want)
		}
	}
	for _, forbidden := range []string{"OUTSIDE-SECRET", "OUTSIDE_READ_ALLOWED"} {
		if strings.Contains(res.Content, forbidden) {
			t.Errorf("nested result = %q, must not contain %q", res.Content, forbidden)
		}
	}
}
