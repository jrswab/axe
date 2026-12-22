package tool

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
)

// @anchor:command-sandbox:policy command_sandbox enables an opt-in OS filesystem sandbox for run_command: Landlock on Linux with a strict profile (workdir read+write, system runtime paths read+exec, /dev read+write, network allowed), and a hard actionable error when Landlock is unavailable.
// @anchor:command-sandbox:availability Platform-agnostic availability query used by the runner to refuse an untrusted config's run_command where the forced sandbox cannot run, returning the same actionable error execution would.
const (
	commandSandboxWrapperEnv = "AXE_INTERNAL_COMMAND_SANDBOX_WRAPPER"
	commandSandboxWrapperArg = "--axe-command-sandbox-exec"
)

// commandSandboxUnavailableError returns the hard error used whenever the
// sandbox is requested on a platform or kernel without Landlock.
func commandSandboxUnavailableError(cause error) error {
	return fmt.Errorf("command_sandbox is enabled but Landlock is unavailable on this system (%v): the run_command sandbox requires Linux 5.13 or newer with Landlock enabled; disable command_sandbox or run axe in Docker for isolation", cause)
}

// CommandSandboxAvailable reports whether the OS command sandbox can run on
// this platform and kernel, returning the same actionable error execution
// would return when it cannot. The runner uses it to refuse an untrusted
// config that lists run_command where the forced sandbox is unavailable.
func CommandSandboxAvailable() error {
	return commandSandboxAvailability()
}

// selfReexecSandboxCommand builds the child wrapper command: the axe binary
// (or embedding/test binary) re-execs itself in a hidden mode that applies the
// Landlock ruleset to the child only, then execs sh -c. Landlock is
// irreversible per-thread, so it must never be applied in the parent process.
func selfReexecSandboxCommand(ctx context.Context, workdir, command string, env []string) (*exec.Cmd, error) {
	exe, err := os.Executable()
	if err != nil {
		return nil, fmt.Errorf("command_sandbox failed to locate the axe executable for its self-re-exec wrapper: %w", err)
	}
	// Resolve the workdir once so the wrapper's Landlock path rule and the
	// child's cmd.Dir refer to the same absolute directory. Passing a relative
	// path would make the wrapper resolve it again against cmd.Dir.
	absWorkdir, err := filepath.Abs(workdir)
	if err != nil {
		return nil, fmt.Errorf("command_sandbox failed to resolve workdir %q: %w", workdir, err)
	}
	cmd := exec.CommandContext(ctx, exe, commandSandboxWrapperArg, absWorkdir, command)
	cmd.Dir = absWorkdir
	cmd.Env = append(append([]string{}, env...), commandSandboxWrapperEnv+"=1")
	return cmd, nil
}
