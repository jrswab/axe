package tool

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"path/filepath"

	"github.com/jrswab/axe/internal/provider"
	"github.com/jrswab/axe/internal/textutil"
	"github.com/jrswab/axe/internal/toolname"
)

// truncateCommand truncates a command string to maxLen chars, appending "..." if longer.
func truncateCommand(cmd string, maxLen int) string {
	if len(cmd) <= maxLen {
		return cmd
	}
	return textutil.TruncateBytes(cmd, maxLen) + "..."
}

// maxOutputBytes is run_command's output cap. Unlike read_file and
// list_directory (whose 100 KB cap includes the marker, via
// textutil.TruncateModelOutput), run_command truncates at the cap and then
// appends the shared marker; the constant and marker are shared so they
// cannot drift from the other tools.
const maxOutputBytes = textutil.MaxModelVisibleBytes

// runCommandEntry returns the ToolEntry for the run_command tool.
func runCommandEntry() ToolEntry {
	return ToolEntry{
		Definition: runCommandDefinition,
		Execute:    runCommandExecute,
	}
}

func runCommandDefinition() provider.Tool {
	return provider.Tool{
		Name:        toolname.RunCommand,
		Description: "Execute a shell command in the agent's working directory via sh -c and return the combined stdout/stderr output. Commands are sandboxed to the working directory: absolute paths outside it are rejected, parent traversal (..) escaping it is rejected, and all file operations should use relative paths.",
		Parameters: map[string]provider.ToolParameter{
			"command": {
				Type:        "string",
				Description: "The shell command to execute.",
				Required:    true,
			},
		},
	}
}

func runCommandExecute(ctx context.Context, call provider.ToolCall, ec ExecContext) (result provider.ToolResult) {
	command := call.Arguments["command"]
	truncCmd := truncateCommand(command, 60)
	var cmdErr error

	defer func() {
		var summary string
		if result.IsError {
			var exitErr *exec.ExitError
			if errors.As(cmdErr, &exitErr) {
				summary = fmt.Sprintf("%q (exit %d)", truncCmd, exitErr.ExitCode())
			} else if cmdErr != nil {
				summary = fmt.Sprintf("%q (%s)", truncCmd, cmdErr.Error())
			} else {
				summary = fmt.Sprintf("%q (%s)", truncCmd, result.Content)
			}
		} else {
			summary = fmt.Sprintf("%q (exit 0)", truncCmd)
		}
		toolVerboseLog(ec, toolname.RunCommand, result, summary)
	}()

	if command == "" {
		return provider.ToolResult{
			CallID:  call.ID,
			Content: "command is required",
			IsError: true,
		}
	}

	if err := validateCommand(ec.Workdir, command); err != nil {
		return provider.ToolResult{
			CallID:  call.ID,
			Content: err.Error(),
			IsError: true,
		}
	}

	// Resolve the workdir once so the child's cwd, sandbox environment, and
	// Landlock rules all refer to the same directory when ec.Workdir is relative.
	workdir, err := filepath.Abs(ec.Workdir)
	if err != nil {
		return provider.ToolResult{
			CallID:  call.ID,
			Content: fmt.Sprintf("failed to resolve workdir %q: %v", ec.Workdir, err),
			IsError: true,
		}
	}

	// @anchor:command-env:boundary Append the host-supplied pairs after the sandbox so opt-in proxy, CA, git and gh settings reach model-chosen commands.
	env := append(sandboxEnv(workdir), ec.CommandEnv...)
	var cmd *exec.Cmd
	if ec.CommandSandbox {
		// @anchor:command-sandbox:boundary Run the child through the platform sandbox wrapper (Linux self-re-exec Landlock; macOS sandbox-exec) so only the command process is confined, never axe.
		cmd, err = newCommandSandbox(ctx, workdir, command, env)
		if err != nil {
			return provider.ToolResult{
				CallID:  call.ID,
				Content: err.Error(),
				IsError: true,
			}
		}
	} else {
		cmd = exec.CommandContext(ctx, "sh", "-c", command)
		cmd.Dir = workdir
		cmd.Env = env
	}

	output, err := cmd.CombinedOutput()

	// Truncate output if it exceeds 100KB.
	outStr := string(output)
	if len(output) > maxOutputBytes {
		outStr = textutil.TruncateBytes(outStr, maxOutputBytes) + textutil.ModelTruncationMarker
	}

	if err == nil {
		return provider.ToolResult{
			CallID:  call.ID,
			Content: outStr,
			IsError: false,
		}
	}

	cmdErr = err

	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		return provider.ToolResult{
			CallID:  call.ID,
			Content: fmt.Sprintf("exit code %d\n%s", exitErr.ExitCode(), outStr),
			IsError: true,
		}
	}

	return provider.ToolResult{
		CallID:  call.ID,
		Content: err.Error(),
		IsError: true,
	}
}
