//go:build !linux

package tool

import (
	"context"
	"fmt"
	"os/exec"
	"runtime"
)

func newCommandSandbox(_ context.Context, _, _ string, _ []string) (*exec.Cmd, error) {
	return nil, commandSandboxUnavailableError(fmt.Errorf("the Landlock sandbox is only available on Linux, not %s", runtime.GOOS))
}
