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
)

func TestUntrustedProjectConfig_ForcesCommandSandbox(t *testing.T) {
	requireLandlockRunner(t)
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

func TestUntrustedProjectConfig_NestedRunCommandForcesCommandSandbox(t *testing.T) {
	requireLandlockRunner(t)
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
