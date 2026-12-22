//go:build linux

package tool

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jrswab/axe/internal/provider"
	"golang.org/x/sys/unix"
)

func requireLandlock(t *testing.T) {
	t.Helper()
	abi, err := probeLandlockABI()
	if err != nil || abi < 1 {
		t.Skipf("Landlock unavailable on this kernel: abi=%d err=%v", abi, err)
	}
}

func writeSandboxScript(t *testing.T, workdir, script string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(workdir, "run.sh"), []byte(script), 0644); err != nil {
		t.Fatalf("write script: %v", err)
	}
}

func runSandboxedScript(t *testing.T, workdir string, sandbox bool) provider.ToolResult {
	t.Helper()
	entry := runCommandEntry()
	return entry.Execute(context.Background(), provider.ToolCall{
		ID:        "sandbox-test",
		Name:      "run_command",
		Arguments: map[string]string{"command": "sh run.sh"},
	}, ExecContext{Workdir: workdir, CommandSandbox: sandbox})
}

func TestRunCommand_CommandSandboxStrictProfile(t *testing.T) {
	requireLandlock(t)

	workdir := t.TempDir()
	outside := t.TempDir()
	if err := os.WriteFile(filepath.Join(outside, "secret.txt"), []byte("OUTSIDE-SECRET"), 0644); err != nil {
		t.Fatalf("write outside file: %v", err)
	}
	tmpTarget := filepath.Join("/tmp", fmt.Sprintf("axe-landlock-test-%d-%d", os.Getpid(), time.Now().UnixNano()))
	t.Cleanup(func() { _ = os.Remove(tmpTarget) })
	_ = os.Remove(tmpTarget)

	script := fmt.Sprintf(`#!/bin/sh
if cat %s/secret.txt 2>/dev/null; then echo OUTSIDE_READ_ALLOWED; else echo OUTSIDE_READ_BLOCKED; fi
if cat /etc/passwd 2>/dev/null; then echo PASSWD_READ_ALLOWED; else echo PASSWD_READ_BLOCKED; fi
if cat /proc/self/environ 2>/dev/null; then echo PROC_READ_ALLOWED; else echo PROC_READ_BLOCKED; fi
if echo wrote > %s 2>/dev/null; then echo TMP_WRITE_ALLOWED; else echo TMP_WRITE_BLOCKED; fi
echo INSIDE-OK > inside.txt && cat inside.txt
echo DEV-OK > /dev/null && echo DEV_NULL_OK
`, outside, tmpTarget)
	writeSandboxScript(t, workdir, script)

	result := runSandboxedScript(t, workdir, true)
	if result.IsError {
		t.Fatalf("sandboxed script failed: %s", result.Content)
	}
	for _, want := range []string{
		"OUTSIDE_READ_BLOCKED",
		"PASSWD_READ_BLOCKED",
		"PROC_READ_BLOCKED",
		"TMP_WRITE_BLOCKED",
		"INSIDE-OK",
		"DEV_NULL_OK",
	} {
		if !strings.Contains(result.Content, want) {
			t.Errorf("output missing %q:\n%s", want, result.Content)
		}
	}
	for _, forbidden := range []string{"OUTSIDE-SECRET", "OUTSIDE_READ_ALLOWED", "root:", "TMP_WRITE_ALLOWED"} {
		if strings.Contains(result.Content, forbidden) {
			t.Errorf("output leaked or allowed %q:\n%s", forbidden, result.Content)
		}
	}
	if _, err := os.Stat(tmpTarget); !os.IsNotExist(err) {
		t.Errorf("sandboxed write to %s happened (stat err=%v)", tmpTarget, err)
	}
}

func TestRunCommand_CommandSandboxNormalCommands(t *testing.T) {
	requireLandlock(t)

	workdir := t.TempDir()
	if err := os.WriteFile(filepath.Join(workdir, "marker.txt"), []byte("x"), 0644); err != nil {
		t.Fatalf("write marker: %v", err)
	}

	tests := []struct {
		name    string
		command string
		want    string
	}{
		{name: "sh", command: "sh -c 'echo sandbox-sh-ok'", want: "sandbox-sh-ok"},
		{name: "ls", command: "ls", want: "marker.txt"},
		{name: "git", command: "git --version", want: "git version"},
	}
	entry := runCommandEntry()
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := entry.Execute(context.Background(), provider.ToolCall{
				ID:        "sandbox-normal-" + tt.name,
				Name:      "run_command",
				Arguments: map[string]string{"command": tt.command},
			}, ExecContext{Workdir: workdir, CommandSandbox: true})
			if result.IsError {
				t.Fatalf("%q failed under sandbox: %s", tt.command, result.Content)
			}
			if !strings.Contains(result.Content, tt.want) {
				t.Errorf("%q output = %q, want %q", tt.command, result.Content, tt.want)
			}
		})
	}
}

func TestRunCommand_CommandSandboxDefaultKeepsHeuristicOnly(t *testing.T) {
	workdir := t.TempDir()
	outside := t.TempDir()
	if err := os.WriteFile(filepath.Join(outside, "secret.txt"), []byte("OUTSIDE-SECRET"), 0644); err != nil {
		t.Fatalf("write outside file: %v", err)
	}
	writeSandboxScript(t, workdir, fmt.Sprintf("#!/bin/sh\ncat %s/secret.txt\n", outside))

	result := runSandboxedScript(t, workdir, false)
	if result.IsError {
		t.Fatalf("heuristic-only script failed: %s", result.Content)
	}
	if !strings.Contains(result.Content, "OUTSIDE-SECRET") {
		t.Errorf("zero-value sandbox should keep heuristic-only behavior, got %q", result.Content)
	}
}

func TestRunCommand_CommandSandboxUnavailableKernelError(t *testing.T) {
	orig := probeLandlockABI
	probeLandlockABI = func() (int, error) { return 0, unix.ENOSYS }
	t.Cleanup(func() { probeLandlockABI = orig })

	workdir := t.TempDir()
	writeSandboxScript(t, workdir, "#!/bin/sh\necho hi\n")
	result := runSandboxedScript(t, workdir, true)
	if !result.IsError {
		t.Fatalf("expected hard error when Landlock is unavailable, got %q", result.Content)
	}
	for _, want := range []string{"command_sandbox", "Landlock", "Linux 5.13"} {
		if !strings.Contains(result.Content, want) {
			t.Errorf("error %q should mention %q", result.Content, want)
		}
	}
}
