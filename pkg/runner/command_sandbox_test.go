//go:build linux

package runner

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jrswab/axe/internal/provider"
	"golang.org/x/sys/unix"
)

func requireLandlockRunner(t *testing.T) {
	t.Helper()
	r1, _, errno := unix.Syscall(unix.SYS_LANDLOCK_CREATE_RULESET, 0, 0, unix.LANDLOCK_CREATE_RULESET_VERSION)
	if errno != 0 || r1 < 1 {
		t.Skipf("Landlock unavailable on this kernel: abi=%d errno=%v", r1, errno)
	}
}

func runSandboxAgent(t *testing.T, tomlExtra string, opts Options) provider.ToolResult {
	t.Helper()
	workdir := t.TempDir()
	outside := t.TempDir()
	if err := os.WriteFile(filepath.Join(outside, "secret.txt"), []byte("OUTSIDE-SECRET"), 0644); err != nil {
		t.Fatalf("write outside file: %v", err)
	}
	script := fmt.Sprintf("#!/bin/sh\ncat %s 2>/dev/null || echo OUTSIDE_BLOCKED\n", shellQuote(filepath.Join(outside, "secret.txt")))
	if err := os.WriteFile(filepath.Join(workdir, "run.sh"), []byte(script), 0644); err != nil {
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

func TestCommandSandbox_TOMLKeyEnablesSandbox(t *testing.T) {
	requireLandlockRunner(t)
	res := runSandboxAgent(t, "command_sandbox = true\n", Options{})
	if strings.Contains(res.Content, "OUTSIDE-SECRET") {
		t.Fatalf("TOML command_sandbox did not block outside read: %q", res.Content)
	}
	if !strings.Contains(res.Content, "OUTSIDE_BLOCKED") {
		t.Errorf("result = %q, want OUTSIDE_BLOCKED", res.Content)
	}
}

func TestCommandSandbox_OptionsFieldEnablesSandbox(t *testing.T) {
	requireLandlockRunner(t)
	res := runSandboxAgent(t, "", Options{CommandSandbox: true})
	if strings.Contains(res.Content, "OUTSIDE-SECRET") {
		t.Fatalf("Options.CommandSandbox did not block outside read: %q", res.Content)
	}
	if !strings.Contains(res.Content, "OUTSIDE_BLOCKED") {
		t.Errorf("result = %q, want OUTSIDE_BLOCKED", res.Content)
	}
}

func TestCommandSandbox_ZeroValueKeepsHeuristicOnly(t *testing.T) {
	res := runSandboxAgent(t, "", Options{})
	if res.IsError {
		t.Fatalf("default run_command failed: %s", res.Content)
	}
	if !strings.Contains(res.Content, "OUTSIDE-SECRET") {
		t.Errorf("zero-value command sandbox changed default behavior: %q", res.Content)
	}
}
