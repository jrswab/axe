//go:build !linux && !darwin

package tool

import (
	"context"
	"fmt"
	"os/exec"
	"runtime"
)

// commandSandboxUnavailableError returns the hard error used whenever the
// sandbox is requested on a platform without an OS sandbox implementation.
func commandSandboxUnavailableError(cause error) error {
	return fmt.Errorf("command_sandbox is enabled but the OS command sandbox is unavailable on %s (%v): the run_command sandbox is only available on Linux (Landlock) and macOS (sandbox-exec); disable command_sandbox or run axe in Docker for isolation", runtime.GOOS, cause)
}

func commandSandboxAvailability(_ context.Context) error {
	return commandSandboxUnavailableError(fmt.Errorf("no OS command sandbox on %s (Linux uses Landlock; macOS uses sandbox-exec)", runtime.GOOS))
}

func newCommandSandbox(ctx context.Context, _, _ string, _ []string) (*exec.Cmd, error) {
	return nil, commandSandboxAvailability(ctx)
}
