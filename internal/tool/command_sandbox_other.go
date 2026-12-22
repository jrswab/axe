//go:build !linux

package tool

import (
	"context"
	"fmt"
	"os/exec"
	"runtime"
)

func commandSandboxAvailability() error {
	return commandSandboxUnavailableError(fmt.Errorf("the Landlock sandbox is only available on Linux, not %s", runtime.GOOS))
}

func newCommandSandbox(_ context.Context, _, _ string, _ []string) (*exec.Cmd, error) {
	return nil, commandSandboxAvailability()
}
