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

func commandSandboxAvailability() error {
	return commandSandboxUnavailableError(fmt.Errorf("the Landlock sandbox is only available on Linux and macOS sandbox-exec is only available on macOS, not %s", runtime.GOOS))
}

func newCommandSandbox(_ context.Context, _, _ string, _ []string) (*exec.Cmd, error) {
	return nil, commandSandboxAvailability()
}
