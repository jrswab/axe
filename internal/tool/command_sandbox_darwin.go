//go:build darwin

package tool

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

const sandboxExecPath = "/usr/bin/sandbox-exec"

// @anchor:command-sandbox:darwin-availability Probe that /usr/bin/sandbox-exec exists and can start; failures return the same hard actionable error as Linux instead of a silent fallback.
var probeSandboxExec = sandboxExecAvailable

// sandboxExecAvailable reports whether /usr/bin/sandbox-exec exists and can
// start a trivial command. The probe uses a permissive profile so it tests the
// binary and OS support, not our strict profile's rules.
func sandboxExecAvailable() error {
	if _, err := os.Stat(sandboxExecPath); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, sandboxExecPath, "-p", "(version 1)(allow default)", "/usr/bin/true")
	out, err := cmd.CombinedOutput()
	if err != nil {
		if msg := strings.TrimSpace(string(out)); msg != "" {
			return fmt.Errorf("%s probe failed: %w: %s", sandboxExecPath, err, msg)
		}
		return fmt.Errorf("%s probe failed: %w", sandboxExecPath, err)
	}
	return nil
}

// commandSandboxUnavailableError returns the hard error used whenever
// sandbox-exec is missing or cannot start on macOS.
func commandSandboxUnavailableError(cause error) error {
	return fmt.Errorf("command_sandbox is enabled but sandbox-exec is unavailable on this system (%v): the run_command sandbox on macOS requires /usr/bin/sandbox-exec to exist and start; Apple has deprecated sandbox-exec and it may be missing in a future macOS; disable command_sandbox, use --trust-project-agents for an untrusted project config, or run axe in Docker for isolation", cause)
}

func commandSandboxAvailability() error {
	if err := probeSandboxExec(); err != nil {
		return commandSandboxUnavailableError(err)
	}
	return nil
}

// newCommandSandbox wraps the child as sandbox-exec -p <profile> /bin/sh -c
// <command>. sandbox-exec itself is the child-only wrapper, so no self-re-exec
// is needed on macOS.
func newCommandSandbox(ctx context.Context, workdir, command string, env []string) (*exec.Cmd, error) {
	if err := commandSandboxAvailability(); err != nil {
		return nil, err
	}
	absWorkdir, err := filepath.Abs(workdir)
	if err != nil {
		return nil, fmt.Errorf("command_sandbox failed to resolve workdir %q: %w", workdir, err)
	}
	// macOS TMPDIR/t.TempDir paths often go through /var or /tmp symlinks.
	// Seatbelt matches canonical paths, so interpolate the resolved workdir
	// when it exists, falling back to the absolute path.
	profileWorkdir := absWorkdir
	if resolved, err := filepath.EvalSymlinks(absWorkdir); err == nil {
		profileWorkdir = resolved
	}
	profile, err := sandboxExecProfile(profileWorkdir)
	if err != nil {
		return nil, err
	}
	cmd := exec.CommandContext(ctx, sandboxExecPath, "-p", profile, "/bin/sh", "-c", command)
	cmd.Dir = absWorkdir
	cmd.Env = env
	return cmd, nil
}
