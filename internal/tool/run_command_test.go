package tool

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/jrswab/axe/internal/provider"
)

func TestRunCommand_Success(t *testing.T) {
	tmpdir := t.TempDir()

	entry := runCommandEntry()
	result := entry.Execute(context.Background(), provider.ToolCall{
		ID:        "rc-1",
		Name:      "run_command",
		Arguments: map[string]string{"command": "echo hello"},
	}, ExecContext{Workdir: tmpdir})

	if result.IsError {
		t.Fatalf("unexpected error: %s", result.Content)
	}
	if result.Content != "hello\n" {
		t.Errorf("Content: got %q, want %q", result.Content, "hello\n")
	}
	if result.CallID != "rc-1" {
		t.Errorf("CallID: got %q, want %q", result.CallID, "rc-1")
	}
}

func TestRunCommand_FailingCommand(t *testing.T) {
	tmpdir := t.TempDir()

	entry := runCommandEntry()
	result := entry.Execute(context.Background(), provider.ToolCall{
		ID:        "rc-2",
		Name:      "run_command",
		Arguments: map[string]string{"command": "exit 42"},
	}, ExecContext{Workdir: tmpdir})

	if !result.IsError {
		t.Fatal("expected error, got success")
	}
	if !strings.Contains(result.Content, "exit code 42") {
		t.Errorf("Content %q should contain 'exit code 42'", result.Content)
	}
}

func TestRunCommand_OutputCapture(t *testing.T) {
	tmpdir := t.TempDir()

	entry := runCommandEntry()
	result := entry.Execute(context.Background(), provider.ToolCall{
		ID:        "rc-3",
		Name:      "run_command",
		Arguments: map[string]string{"command": "echo stdout; echo stderr >&2"},
	}, ExecContext{Workdir: tmpdir})

	if result.IsError {
		t.Fatalf("unexpected error: %s", result.Content)
	}
	if !strings.Contains(result.Content, "stdout") {
		t.Errorf("Content %q should contain 'stdout'", result.Content)
	}
	if !strings.Contains(result.Content, "stderr") {
		t.Errorf("Content %q should contain 'stderr'", result.Content)
	}
}

func TestRunCommand_Timeout(t *testing.T) {
	tmpdir := t.TempDir()

	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()

	entry := runCommandEntry()
	result := entry.Execute(ctx, provider.ToolCall{
		ID:        "rc-4",
		Name:      "run_command",
		Arguments: map[string]string{"command": "sleep 60"},
	}, ExecContext{Workdir: tmpdir})

	if !result.IsError {
		t.Fatal("expected error, got success")
	}
}

func TestRunCommand_LargeOutputTruncation(t *testing.T) {
	tmpdir := t.TempDir()

	entry := runCommandEntry()
	result := entry.Execute(context.Background(), provider.ToolCall{
		ID:        "rc-5",
		Name:      "run_command",
		Arguments: map[string]string{"command": "dd if=/dev/zero bs=1024 count=200 2>/dev/null | tr '\\0' 'A'"},
	}, ExecContext{Workdir: tmpdir})

	if result.IsError {
		t.Fatalf("unexpected error: %s", result.Content)
	}
	if !strings.Contains(result.Content, "[output truncated, exceeded 100KB]") {
		t.Error("Content should contain truncation notice")
	}
	contentLen := len(result.Content)
	if contentLen <= 102400 {
		t.Errorf("Content length %d should be > 102400 (includes truncation notice)", contentLen)
	}
	if contentLen > 150000 {
		t.Errorf("Content length %d should be significantly less than 200KB (proving truncation)", contentLen)
	}
}

func TestRunCommand_MissingCommand(t *testing.T) {
	tmpdir := t.TempDir()

	entry := runCommandEntry()
	result := entry.Execute(context.Background(), provider.ToolCall{
		ID:        "rc-6",
		Name:      "run_command",
		Arguments: map[string]string{},
	}, ExecContext{Workdir: tmpdir})

	if !result.IsError {
		t.Fatal("expected error, got success")
	}
	if !strings.Contains(result.Content, "command is required") {
		t.Errorf("Content %q should contain 'command is required'", result.Content)
	}
}

func TestRunCommand_EmptyCommand(t *testing.T) {
	tmpdir := t.TempDir()

	entry := runCommandEntry()
	result := entry.Execute(context.Background(), provider.ToolCall{
		ID:        "rc-7",
		Name:      "run_command",
		Arguments: map[string]string{"command": ""},
	}, ExecContext{Workdir: tmpdir})

	if !result.IsError {
		t.Fatal("expected error, got success")
	}
	if !strings.Contains(result.Content, "command is required") {
		t.Errorf("Content %q should contain 'command is required'", result.Content)
	}
}

func TestRunCommand_WorkdirRespected(t *testing.T) {
	tmpdir := t.TempDir()

	// Resolve symlinks since t.TempDir() may involve symlinks on some platforms
	resolvedTmpdir, err := filepath.EvalSymlinks(tmpdir)
	if err != nil {
		t.Fatal(err)
	}

	entry := runCommandEntry()
	result := entry.Execute(context.Background(), provider.ToolCall{
		ID:        "rc-8",
		Name:      "run_command",
		Arguments: map[string]string{"command": "pwd"},
	}, ExecContext{Workdir: tmpdir})

	if result.IsError {
		t.Fatalf("unexpected error: %s", result.Content)
	}
	outputDir := strings.TrimSpace(result.Content)
	resolvedOutputDir, err := filepath.EvalSymlinks(outputDir)
	if err != nil {
		t.Fatalf("failed to resolve output path %q: %v", outputDir, err)
	}
	if resolvedOutputDir != resolvedTmpdir {
		t.Errorf("pwd output %q resolved to %q, want %q", outputDir, resolvedOutputDir, resolvedTmpdir)
	}
}

func TestRunCommand_CallIDPassthrough(t *testing.T) {
	tmpdir := t.TempDir()

	entry := runCommandEntry()
	result := entry.Execute(context.Background(), provider.ToolCall{
		ID:        "rc-unique-77",
		Name:      "run_command",
		Arguments: map[string]string{"command": "true"},
	}, ExecContext{Workdir: tmpdir})

	if result.CallID != "rc-unique-77" {
		t.Errorf("CallID: got %q, want %q", result.CallID, "rc-unique-77")
	}
}

func TestRunCommand_FailingCommandWithOutput(t *testing.T) {
	tmpdir := t.TempDir()

	entry := runCommandEntry()
	result := entry.Execute(context.Background(), provider.ToolCall{
		ID:        "rc-10",
		Name:      "run_command",
		Arguments: map[string]string{"command": "echo before-fail; exit 1"},
	}, ExecContext{Workdir: tmpdir})

	if !result.IsError {
		t.Fatal("expected error, got success")
	}
	if !strings.Contains(result.Content, "exit code 1") {
		t.Errorf("Content %q should contain 'exit code 1'", result.Content)
	}
	if !strings.Contains(result.Content, "before-fail") {
		t.Errorf("Content %q should contain 'before-fail'", result.Content)
	}
}

func TestRunCommand_RejectsAbsolutePathOutsideWorkdir(t *testing.T) {
	tmpdir := t.TempDir()

	entry := runCommandEntry()
	result := entry.Execute(context.Background(), provider.ToolCall{
		ID:        "sandbox-1",
		Name:      "run_command",
		Arguments: map[string]string{"command": "cat /etc/passwd"},
	}, ExecContext{Workdir: tmpdir})

	if !result.IsError {
		t.Fatal("expected error for absolute path outside workdir, got success")
	}
	if !strings.Contains(result.Content, "absolute path") {
		t.Errorf("Content %q should contain 'absolute path'", result.Content)
	}
}

func TestRunCommand_RejectsParentTraversal(t *testing.T) {
	tmpdir := t.TempDir()

	entry := runCommandEntry()
	result := entry.Execute(context.Background(), provider.ToolCall{
		ID:        "sandbox-2",
		Name:      "run_command",
		Arguments: map[string]string{"command": "cat ../../etc/passwd"},
	}, ExecContext{Workdir: tmpdir})

	if !result.IsError {
		t.Fatal("expected error for parent traversal, got success")
	}
	if !strings.Contains(result.Content, "parent traversal") {
		t.Errorf("Content %q should contain 'parent traversal'", result.Content)
	}
}

func TestRunCommand_RejectsTildeExpansion(t *testing.T) {
	tmpdir := t.TempDir()

	entry := runCommandEntry()
	result := entry.Execute(context.Background(), provider.ToolCall{
		ID:        "sandbox-3",
		Name:      "run_command",
		Arguments: map[string]string{"command": "cat ~/secrets"},
	}, ExecContext{Workdir: tmpdir})

	if !result.IsError {
		t.Fatal("expected error for tilde expansion, got success")
	}
}

func TestRunCommand_AllowsAbsolutePathInsideWorkdir(t *testing.T) {
	tmpdir := t.TempDir()

	// Create a file inside tmpdir
	testFile := filepath.Join(tmpdir, "file.txt")
	if err := os.WriteFile(testFile, []byte("test content"), 0644); err != nil {
		t.Fatal(err)
	}

	entry := runCommandEntry()
	result := entry.Execute(context.Background(), provider.ToolCall{
		ID:        "sandbox-4",
		Name:      "run_command",
		Arguments: map[string]string{"command": "cat " + tmpdir + "/file.txt"},
	}, ExecContext{Workdir: tmpdir})

	if result.IsError {
		t.Fatalf("unexpected error: %s", result.Content)
	}
	if !strings.Contains(result.Content, "test content") {
		t.Errorf("Content %q should contain 'test content'", result.Content)
	}
}

func TestRunCommand_HomeSetToWorkdir(t *testing.T) {
	tmpdir := t.TempDir()

	entry := runCommandEntry()
	result := entry.Execute(context.Background(), provider.ToolCall{
		ID:        "sandbox-5",
		Name:      "run_command",
		Arguments: map[string]string{"command": "echo $HOME"},
	}, ExecContext{Workdir: tmpdir})

	if result.IsError {
		t.Fatalf("unexpected error: %s", result.Content)
	}

	outputDir := strings.TrimSpace(result.Content)
	resolvedOutput, err := filepath.EvalSymlinks(outputDir)
	if err != nil {
		t.Fatalf("failed to resolve output path %q: %v", outputDir, err)
	}
	resolvedTmpdir, err := filepath.EvalSymlinks(tmpdir)
	if err != nil {
		t.Fatalf("failed to resolve tmpdir %q: %v", tmpdir, err)
	}

	if resolvedOutput != resolvedTmpdir {
		t.Errorf("HOME %q resolved to %q, want %q", outputDir, resolvedOutput, resolvedTmpdir)
	}
}

func TestRunCommand_RelativeWorkdirSetsHomeAndTmpdirToActualWorkdir(t *testing.T) {
	parent := t.TempDir()
	workdirAbs := filepath.Join(parent, "sub")
	if err := os.MkdirAll(workdirAbs, 0755); err != nil {
		t.Fatalf("mkdir workdir: %v", err)
	}
	t.Chdir(parent)

	entry := runCommandEntry()
	result := entry.Execute(context.Background(), provider.ToolCall{
		ID:        "rc-relative-env",
		Name:      "run_command",
		Arguments: map[string]string{"command": `sh -c 'cd "$HOME" && pwd && cd "$TMPDIR" && printf TMPFILE > marker.txt && pwd'`},
	}, ExecContext{Workdir: "sub"})

	if result.IsError {
		t.Fatalf("unexpected error: %s", result.Content)
	}

	wantAbs, err := filepath.EvalSymlinks(workdirAbs)
	if err != nil {
		t.Fatalf("resolve workdir %q: %v", workdirAbs, err)
	}
	lines := strings.Split(strings.TrimSpace(result.Content), "\n")
	if len(lines) != 2 {
		t.Fatalf("expected two pwd lines, got %q", result.Content)
	}
	for i, line := range lines {
		got, err := filepath.EvalSymlinks(line)
		if err != nil {
			t.Fatalf("resolve pwd line %d %q: %v", i, line, err)
		}
		if got != wantAbs {
			t.Errorf("pwd line %d resolved to %q, want %q", i, got, wantAbs)
		}
	}
	marker, err := os.ReadFile(filepath.Join(workdirAbs, "marker.txt"))
	if err != nil {
		t.Fatalf("read marker in workdir: %v", err)
	}
	if string(marker) != "TMPFILE" {
		t.Errorf("marker.txt content = %q, want TMPFILE", string(marker))
	}
}

func TestRunCommand_StripsEnvVars(t *testing.T) {
	tmpdir := t.TempDir()

	t.Setenv("SECRET_TOKEN", "leaked")

	entry := runCommandEntry()
	result := entry.Execute(context.Background(), provider.ToolCall{
		ID:        "sandbox-6",
		Name:      "run_command",
		Arguments: map[string]string{"command": "echo $SECRET_TOKEN"},
	}, ExecContext{Workdir: tmpdir})

	if result.IsError {
		t.Fatalf("unexpected error: %s", result.Content)
	}
	if strings.TrimSpace(result.Content) != "" {
		t.Errorf("Content %q should be empty (env var stripped)", result.Content)
	}
}

func TestRunCommand_DefaultEnvMatchesV112Sandbox(t *testing.T) {
	workdir := t.TempDir()

	entry := runCommandEntry()
	result := entry.Execute(context.Background(), provider.ToolCall{
		ID:        "rc-env-1",
		Name:      "run_command",
		Arguments: map[string]string{"command": "env"},
	}, ExecContext{Workdir: workdir})
	if result.IsError {
		t.Fatalf("unexpected error: %s", result.Content)
	}

	// Reference: the v1.12.0 behavior, cmd.Env = sandboxEnv(workdir).
	ref := exec.Command("sh", "-c", "env")
	ref.Dir = workdir
	ref.Env = sandboxEnv(workdir)
	want, err := ref.CombinedOutput()
	if err != nil {
		t.Fatalf("reference command failed: %v", err)
	}
	if result.Content != string(want) {
		t.Errorf("command environment changed with nil CommandEnv.\ngot:  %q\nwant: %q", result.Content, want)
	}
}

func TestRunCommand_CommandEnvAppendedAfterSandbox(t *testing.T) {
	workdir := t.TempDir()
	commandEnv := []string{
		"HTTPS_PROXY=http://user:pa=ss@proxy.example:8443/a=b?x=1",
		"https_proxy=http://proxy.example:8443",
		"NO_PROXY=localhost,127.0.0.1",
	}

	entry := runCommandEntry()
	result := entry.Execute(context.Background(), provider.ToolCall{
		ID:        "rc-env-2",
		Name:      "run_command",
		Arguments: map[string]string{"command": "printenv HTTPS_PROXY https_proxy NO_PROXY HOME TMPDIR"},
	}, ExecContext{Workdir: workdir, CommandEnv: commandEnv})
	if result.IsError {
		t.Fatalf("unexpected error: %s", result.Content)
	}

	want := strings.Join([]string{
		"http://user:pa=ss@proxy.example:8443/a=b?x=1",
		"http://proxy.example:8443",
		"localhost,127.0.0.1",
		workdir,
		workdir,
	}, "\n") + "\n"
	if result.Content != want {
		t.Errorf("command environment mismatch.\ngot:  %q\nwant: %q", result.Content, want)
	}
}

func TestRunCommand_CommandEnvDoesNotMutateCallerSlice(t *testing.T) {
	workdir := t.TempDir()
	commandEnv := []string{"HTTPS_PROXY=http://proxy.example:8443"}

	entry := runCommandEntry()
	result := entry.Execute(context.Background(), provider.ToolCall{
		ID:        "rc-env-3",
		Name:      "run_command",
		Arguments: map[string]string{"command": "printenv HTTPS_PROXY"},
	}, ExecContext{Workdir: workdir, CommandEnv: commandEnv})
	if result.IsError {
		t.Fatalf("unexpected error: %s", result.Content)
	}
	if want := "http://proxy.example:8443\n"; result.Content != want {
		t.Errorf("Content = %q, want %q", result.Content, want)
	}
	if !reflect.DeepEqual(commandEnv, []string{"HTTPS_PROXY=http://proxy.example:8443"}) {
		t.Errorf("caller's CommandEnv slice mutated: %v", commandEnv)
	}
}

// Arabic output is 2 bytes per letter, so the 100KB cut lands inside a rune
// and used to leave a lone byte that JSON encoding turns into U+FFFD.
func TestRunCommand_OutputTruncationKeepsUTF8(t *testing.T) {
	tmpdir := t.TempDir()

	entry := runCommandEntry()
	result := entry.Execute(context.Background(), provider.ToolCall{
		ID:        "rc-utf8",
		Name:      "run_command",
		Arguments: map[string]string{"command": "printf a; yes 'م' | head -n 60000 | tr -d '\\n'"},
	}, ExecContext{Workdir: tmpdir})

	if result.IsError {
		t.Fatalf("unexpected error: %s", result.Content)
	}
	if !strings.Contains(result.Content, "[output truncated, exceeded 100KB]") {
		t.Fatal("Content should contain truncation notice")
	}
	if !utf8.ValidString(result.Content) {
		t.Error("truncated output is not valid UTF-8")
	}
}

func TestRunCommand_RejectsSecurityBypassForms(t *testing.T) {
	workdir := t.TempDir()
	outside := t.TempDir()
	outsideFile := filepath.Join(outside, "passwd")
	if err := os.WriteFile(outsideFile, []byte("secret"), 0644); err != nil {
		t.Fatalf("failed to write outside file: %v", err)
	}
	if err := os.Symlink(outsideFile, filepath.Join(workdir, "link")); err != nil {
		t.Fatalf("failed to create bare symlink: %v", err)
	}

	commands := []string{
		`sh -c 'cat /etc/passwd'`,
		`sh -c "cat /etc/passwd"`,
		`eval 'cat /etc/passwd'`,
		`cat /dev/../etc/hostname`,
		`cat link`,
	}

	entry := runCommandEntry()
	for _, command := range commands {
		t.Run(command, func(t *testing.T) {
			result := entry.Execute(context.Background(), provider.ToolCall{
				ID:        "rc-bypass",
				Name:      "run_command",
				Arguments: map[string]string{"command": command},
			}, ExecContext{Workdir: workdir})
			if !result.IsError {
				t.Fatalf("expected error for command %q, got success: %s", command, result.Content)
			}
			if !strings.Contains(result.Content, "command rejected:") {
				t.Errorf("Content %q should contain actionable rejection prefix", result.Content)
			}
			if !strings.Contains(result.Content, "working directory") {
				t.Errorf("Content %q should name the working directory", result.Content)
			}
		})
	}
}

func TestRunCommand_AllowsRelativePathWithSlash(t *testing.T) {
	workdir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(workdir, "src"), 0755); err != nil {
		t.Fatalf("failed to create src dir: %v", err)
	}
	if err := os.WriteFile(filepath.Join(workdir, "src", "main.go"), []byte("package main\n"), 0644); err != nil {
		t.Fatalf("failed to write main.go: %v", err)
	}

	entry := runCommandEntry()
	result := entry.Execute(context.Background(), provider.ToolCall{
		ID:        "rc-relative",
		Name:      "run_command",
		Arguments: map[string]string{"command": "cat src/main.go"},
	}, ExecContext{Workdir: workdir})
	if result.IsError {
		t.Fatalf("unexpected error: %s", result.Content)
	}
	if result.Content != "package main\n" {
		t.Errorf("Content = %q, want %q", result.Content, "package main\n")
	}
}
