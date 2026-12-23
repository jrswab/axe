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

func TestRunCommand_CommandSandboxRelativeWorkdir(t *testing.T) {
	requireLandlock(t)

	tests := []struct {
		name            string
		workdir         string
		setup           func(t *testing.T) (cwd, workdirAbs, secretPath string)
		script          func(secretPath string) string
		wantInsidePath  func(cwd, workdirAbs string) string
		wantSecretLabel string
	}{
		{
			name:    "relative child workdir",
			workdir: "sub",
			setup: func(t *testing.T) (string, string, string) {
				parent := t.TempDir()
				child := filepath.Join(parent, "sub")
				if err := os.MkdirAll(child, 0755); err != nil {
					t.Fatalf("mkdir child: %v", err)
				}
				outside := t.TempDir()
				secret := filepath.Join(outside, "secret.txt")
				if err := os.WriteFile(secret, []byte("OUTSIDE-SECRET"), 0644); err != nil {
					t.Fatalf("write outside secret: %v", err)
				}
				return parent, child, secret
			},
			script: func(secret string) string {
				return fmt.Sprintf(`#!/bin/sh
echo INSIDE-OK > inside.txt && cat inside.txt
if cat %s 2>/dev/null; then echo OUTSIDE_READ_ALLOWED; else echo OUTSIDE_READ_BLOCKED; fi
`, secret)
			},
			wantInsidePath:  func(_, workdirAbs string) string { return filepath.Join(workdirAbs, "inside.txt") },
			wantSecretLabel: "OUTSIDE_READ_BLOCKED",
		},
		{
			name:    "parent relative workdir",
			workdir: "..",
			setup: func(t *testing.T) (string, string, string) {
				grandparent := t.TempDir()
				parent := filepath.Join(grandparent, "parent")
				child := filepath.Join(parent, "child")
				if err := os.MkdirAll(child, 0755); err != nil {
					t.Fatalf("mkdir child: %v", err)
				}
				if err := os.WriteFile(filepath.Join(parent, "marker.txt"), []byte("PARENT-MARKER"), 0644); err != nil {
					t.Fatalf("write parent marker: %v", err)
				}
				secret := filepath.Join(grandparent, "secret.txt")
				if err := os.WriteFile(secret, []byte("GRANDPARENT-SECRET"), 0644); err != nil {
					t.Fatalf("write grandparent secret: %v", err)
				}
				return child, parent, secret
			},
			script: func(secret string) string {
				return fmt.Sprintf(`#!/bin/sh
cat marker.txt
echo INSIDE-OK > inside.txt && cat inside.txt
if cat %s 2>/dev/null; then echo GRANDPARENT_READ_ALLOWED; else echo GRANDPARENT_READ_BLOCKED; fi
`, secret)
			},
			wantInsidePath:  func(_, workdirAbs string) string { return filepath.Join(workdirAbs, "inside.txt") },
			wantSecretLabel: "GRANDPARENT_READ_BLOCKED",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cwd, workdirAbs, secretPath := tt.setup(t)
			writeSandboxScript(t, workdirAbs, tt.script(secretPath))
			t.Chdir(cwd)

			entry := runCommandEntry()
			result := entry.Execute(context.Background(), provider.ToolCall{
				ID:        "sandbox-relative-" + tt.name,
				Name:      "run_command",
				Arguments: map[string]string{"command": "sh run.sh"},
			}, ExecContext{Workdir: tt.workdir, CommandSandbox: true})
			if result.IsError {
				t.Fatalf("sandboxed command with relative workdir %q failed: %s", tt.workdir, result.Content)
			}
			for _, want := range []string{"INSIDE-OK", tt.wantSecretLabel} {
				if !strings.Contains(result.Content, want) {
					t.Errorf("output missing %q:\n%s", want, result.Content)
				}
			}
			if tt.workdir == ".." && !strings.Contains(result.Content, "PARENT-MARKER") {
				t.Errorf("output missing actual workdir marker:\n%s", result.Content)
			}
			for _, forbidden := range []string{"OUTSIDE-SECRET", "GRANDPARENT-SECRET", "OUTSIDE_READ_ALLOWED", "GRANDPARENT_READ_ALLOWED"} {
				if strings.Contains(result.Content, forbidden) {
					t.Errorf("output leaked or allowed %q:\n%s", forbidden, result.Content)
				}
			}
			insidePath := tt.wantInsidePath(cwd, workdirAbs)
			got, err := os.ReadFile(insidePath)
			if err != nil {
				t.Fatalf("read inside file %s: %v", insidePath, err)
			}
			if strings.TrimSpace(string(got)) != "INSIDE-OK" {
				t.Errorf("inside file content = %q, want INSIDE-OK", string(got))
			}
		})
	}
}

func TestCommandSandboxRuntimeAccessMask(t *testing.T) {
	got := landlockRuntimeAccess()
	for _, bit := range []struct {
		name string
		mask uint64
	}{
		{"WRITE_FILE", unix.LANDLOCK_ACCESS_FS_WRITE_FILE},
		{"TRUNCATE", unix.LANDLOCK_ACCESS_FS_TRUNCATE},
		{"IOCTL_DEV", unix.LANDLOCK_ACCESS_FS_IOCTL_DEV},
		{"MAKE_DIR", unix.LANDLOCK_ACCESS_FS_MAKE_DIR},
		{"MAKE_REG", unix.LANDLOCK_ACCESS_FS_MAKE_REG},
		{"MAKE_SOCK", unix.LANDLOCK_ACCESS_FS_MAKE_SOCK},
		{"MAKE_FIFO", unix.LANDLOCK_ACCESS_FS_MAKE_FIFO},
		{"MAKE_BLOCK", unix.LANDLOCK_ACCESS_FS_MAKE_BLOCK},
		{"MAKE_CHAR", unix.LANDLOCK_ACCESS_FS_MAKE_CHAR},
		{"MAKE_SYM", unix.LANDLOCK_ACCESS_FS_MAKE_SYM},
		{"REMOVE_DIR", unix.LANDLOCK_ACCESS_FS_REMOVE_DIR},
		{"REMOVE_FILE", unix.LANDLOCK_ACCESS_FS_REMOVE_FILE},
		{"REFER", unix.LANDLOCK_ACCESS_FS_REFER},
	} {
		t.Run("excludes_"+bit.name, func(t *testing.T) {
			if got&uint64(bit.mask) != 0 {
				t.Errorf("runtime allowlist mask %#x includes %s", got, bit.name)
			}
		})
	}
	for _, bit := range []struct {
		name string
		mask uint64
	}{
		{"EXECUTE", unix.LANDLOCK_ACCESS_FS_EXECUTE},
		{"READ_FILE", unix.LANDLOCK_ACCESS_FS_READ_FILE},
		{"READ_DIR", unix.LANDLOCK_ACCESS_FS_READ_DIR},
	} {
		t.Run("includes_"+bit.name, func(t *testing.T) {
			if got&uint64(bit.mask) == 0 {
				t.Errorf("runtime allowlist mask %#x is missing %s", got, bit.name)
			}
		})
	}
}

func TestCommandSandboxDevAccessMask(t *testing.T) {
	for _, abi := range []int{1, 2, 3, 4, 5} {
		t.Run(fmt.Sprintf("abi%d", abi), func(t *testing.T) {
			got := landlockDevAccess(landlockHandledFS(abi))
			for _, bit := range []struct {
				name string
				mask uint64
			}{
				{"READ_FILE", unix.LANDLOCK_ACCESS_FS_READ_FILE},
				{"WRITE_FILE", unix.LANDLOCK_ACCESS_FS_WRITE_FILE},
				{"READ_DIR", unix.LANDLOCK_ACCESS_FS_READ_DIR},
			} {
				if got&uint64(bit.mask) == 0 {
					t.Errorf("/dev rule mask %#x is missing %s", got, bit.name)
				}
			}
			for _, bit := range []struct {
				name string
				mask uint64
				want bool
			}{
				{"TRUNCATE", unix.LANDLOCK_ACCESS_FS_TRUNCATE, abi >= 3},
				{"IOCTL_DEV", unix.LANDLOCK_ACCESS_FS_IOCTL_DEV, abi >= 5},
			} {
				has := got&uint64(bit.mask) != 0
				if has != bit.want {
					t.Errorf("/dev rule mask %#x includes %s = %v, want %v for ABI %d", got, bit.name, has, bit.want, abi)
				}
			}
		})
	}
}

func TestRunCommand_CommandSandboxBlocksRealHomeRead(t *testing.T) {
	requireLandlock(t)

	// HOME is set to the workdir for the child, but the real user home remains
	// outside the workdir. The Landlock workdir rule does not grant access to
	// the real home directory, so reading a file there must fail even though it
	// is not the usual ~/.bashrc fixture.
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		t.Skipf("cannot resolve real user home directory: %v", err)
	}
	homeFile, err := os.CreateTemp(home, ".axe-landlock-home-test-*")
	if err != nil {
		t.Skipf("cannot create temp file in real user home %q: %v", home, err)
	}
	t.Cleanup(func() { _ = os.Remove(homeFile.Name()) })
	if err := homeFile.Close(); err != nil {
		t.Fatalf("close real home temp file: %v", err)
	}
	if err := os.WriteFile(homeFile.Name(), []byte("REAL-HOME-SECRET"), 0644); err != nil {
		t.Fatalf("write real home temp file: %v", err)
	}

	workdir := t.TempDir()
	script := fmt.Sprintf(`#!/bin/sh
if cat %s 2>/dev/null; then echo HOME_READ_ALLOWED; else echo HOME_READ_BLOCKED; fi
`, homeFile.Name())
	writeSandboxScript(t, workdir, script)

	result := runSandboxedScript(t, workdir, true)
	if result.IsError {
		t.Fatalf("sandboxed script failed: %s", result.Content)
	}
	if !strings.Contains(result.Content, "HOME_READ_BLOCKED") {
		t.Errorf("output missing HOME_READ_BLOCKED:\n%s", result.Content)
	}
	for _, forbidden := range []string{"REAL-HOME-SECRET", "HOME_READ_ALLOWED"} {
		if strings.Contains(result.Content, forbidden) {
			t.Errorf("output leaked or allowed %q:\n%s", forbidden, result.Content)
		}
	}
}

func TestCommandSandboxAvailable(t *testing.T) {
	requireLandlock(t)
	if err := CommandSandboxAvailable(); err != nil {
		t.Fatalf("CommandSandboxAvailable() on Landlock kernel = %v, want nil", err)
	}

	orig := probeLandlockABI
	probeLandlockABI = func() (int, error) { return 0, unix.ENOSYS }
	t.Cleanup(func() { probeLandlockABI = orig })

	err := CommandSandboxAvailable()
	if err == nil {
		t.Fatal("CommandSandboxAvailable() with ENOSYS = nil, want error")
	}
	for _, want := range []string{"command_sandbox", "Landlock", "Linux 5.13"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error %q should mention %q", err.Error(), want)
		}
	}
}
