//go:build darwin

package tool

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jrswab/axe/internal/provider"
	"golang.org/x/sys/unix"
)

func requireSandboxExec(t *testing.T) {
	t.Helper()
	if err := sandboxExecAvailable(context.Background()); err != nil {
		t.Skipf("sandbox-exec unavailable on this macOS host: %v", err)
	}
}

// withSandboxExecPath points the probe at path for the duration of the test.
// It does not touch the memoized-success flag; tests that need a fresh probe
// call resetSandboxExecProbeMemo as well.
func withSandboxExecPath(t *testing.T, path string) {
	t.Helper()
	orig := sandboxExecPath
	sandboxExecPath = path
	t.Cleanup(func() { sandboxExecPath = orig })
}

func resetSandboxExecProbeMemo(t *testing.T) {
	t.Helper()
	orig := sandboxExecProbeOK.Load()
	sandboxExecProbeOK.Store(false)
	t.Cleanup(func() { sandboxExecProbeOK.Store(orig) })
}

// TestHelperProcArgsQuery re-executes the test binary as a standalone helper
// and reads kern.procargs2 for the PARENT's pid (os.Getppid()): unsandboxed
// that is the go test process, sandboxed the wrapper that spawned the helper.
// It must not read its OWN pid: macOS exempts self-reads of procargs (a
// process already knows its own args/env, so the read is harmless), which
// would make the blocked assertion vacuous under the strict profile. Reading
// another process's procargs is the F6-equivalent environment-snooping
// vector, so the unsandboxed control succeeds (positive control) and the
// sandboxed run must be denied. The distinct stderr marker keeps an
// unrelated startup failure from satisfying the blocked assertion.
func TestHelperProcArgsQuery(t *testing.T) {
	query := false
	for _, arg := range os.Args {
		if arg == "-query" {
			query = true
			break
		}
	}
	if !query {
		t.Skip("helper process invoked only by sandbox procargs tests")
	}
	pid := os.Getppid()
	out, err := unix.SysctlRaw("kern.procargs2", pid)
	if err != nil {
		fmt.Fprintf(os.Stderr, "kern.procargs2 query failed pid=%d: %v\n", pid, err)
		os.Exit(1)
	}
	if len(out) == 0 {
		fmt.Fprintf(os.Stderr, "kern.procargs2 query failed pid=%d: returned no data\n", pid)
		os.Exit(1)
	}
	fmt.Fprintf(os.Stdout, "PROCARGS_OK pid=%d bytes=%d\n", pid, len(out))
	os.Exit(0)
}

func writeProcArgsHelper(t *testing.T, workdir string) string {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatalf("os.Executable: %v", err)
	}
	src, err := os.Open(exe)
	if err != nil {
		t.Fatalf("open test binary: %v", err)
	}
	defer func() { _ = src.Close() }()
	helper := filepath.Join(workdir, "procargs-helper")
	dst, err := os.OpenFile(helper, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o755)
	if err != nil {
		t.Fatalf("create procargs helper: %v", err)
	}
	if _, err := io.Copy(dst, src); err != nil {
		_ = dst.Close()
		t.Fatalf("copy procargs helper: %v", err)
	}
	if err := dst.Close(); err != nil {
		t.Fatalf("close procargs helper: %v", err)
	}
	return helper
}

func runProcArgsQuery(t *testing.T, helper, workdir string, sandboxed bool) (string, string, error) {
	t.Helper()
	args := []string{"-test.run=TestHelperProcArgsQuery", "--", "-query"}
	var cmd *exec.Cmd
	if sandboxed {
		absWorkdir, err := filepath.Abs(workdir)
		if err != nil {
			t.Fatalf("filepath.Abs: %v", err)
		}
		profileWorkdir := absWorkdir
		if resolved, err := filepath.EvalSymlinks(absWorkdir); err == nil {
			profileWorkdir = resolved
		}
		profile, err := sandboxExecProfile(profileWorkdir)
		if err != nil {
			t.Fatalf("sandboxExecProfile: %v", err)
		}
		cmd = exec.Command(sandboxExecPath, append([]string{"-p", profile, helper}, args...)...)
		cmd.Dir = absWorkdir
		cmd.Env = sandboxEnv(workdir)
	} else {
		cmd = exec.Command(helper, args...)
		cmd.Dir = workdir
		cmd.Env = os.Environ()
	}
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	return stdout.String(), stderr.String(), err
}

func writeDarwinSandboxScript(t *testing.T, workdir, script string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(workdir, "run.sh"), []byte(script), 0o644); err != nil {
		t.Fatalf("write script: %v", err)
	}
}

func runDarwinSandboxedScript(t *testing.T, workdir string, sandbox bool) provider.ToolResult {
	t.Helper()
	entry := runCommandEntry()
	return entry.Execute(context.Background(), provider.ToolCall{
		ID:        "darwin-sandbox-test",
		Name:      "run_command",
		Arguments: map[string]string{"command": "sh run.sh"},
	}, ExecContext{Workdir: workdir, CommandSandbox: sandbox})
}

func TestCommandSandboxDarwinAvailabilityProbeSeam(t *testing.T) {
	orig := probeSandboxExec
	t.Cleanup(func() { probeSandboxExec = orig })

	probeSandboxExec = func(context.Context) error { return nil }
	if err := CommandSandboxAvailable(); err != nil {
		t.Fatalf("CommandSandboxAvailable() with passing probe = %v, want nil", err)
	}

	probeSandboxExec = func(context.Context) error { return errors.New("simulated missing /usr/bin/sandbox-exec") }
	err := CommandSandboxAvailable()
	if err == nil {
		t.Fatal("CommandSandboxAvailable() with failing probe = nil, want error")
	}
	for _, want := range []string{"command_sandbox", "sandbox-exec", "Docker", "--trust-project-agents"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error %q should mention %q", err.Error(), want)
		}
	}

	cmd, cmdErr := newCommandSandbox(context.Background(), t.TempDir(), "echo hi", nil)
	if cmdErr == nil || cmd != nil {
		t.Fatalf("newCommandSandbox() with failing probe = (%v, %v), want (nil, error)", cmd, cmdErr)
	}
	if !strings.Contains(cmdErr.Error(), "sandbox-exec") {
		t.Errorf("newCommandSandbox() error %q should mention sandbox-exec", cmdErr)
	}
}

func TestCommandSandboxDarwinLiveProbe(t *testing.T) {
	requireSandboxExec(t)
	if err := CommandSandboxAvailable(); err != nil {
		t.Fatalf("CommandSandboxAvailable() on macOS with sandbox-exec = %v, want nil", err)
	}
}

func TestCommandSandboxDarwinCommandWrapper(t *testing.T) {
	orig := probeSandboxExec
	probeSandboxExec = func(context.Context) error { return nil }
	t.Cleanup(func() { probeSandboxExec = orig })

	workdir := t.TempDir()
	env := []string{"HOME=" + workdir, "PATH=/usr/bin:/bin"}
	cmd, err := newCommandSandbox(context.Background(), workdir, "echo sandbox-ok", env)
	if err != nil {
		t.Fatalf("newCommandSandbox() error = %v", err)
	}
	wantArgs := []string{sandboxExecPath, "-p", "", "/bin/sh", "-c", "echo sandbox-ok"}
	if len(cmd.Args) != len(wantArgs) {
		t.Fatalf("args = %q, want %d args", cmd.Args, len(wantArgs))
	}
	for i, want := range wantArgs {
		if i == 2 {
			continue
		}
		if cmd.Args[i] != want {
			t.Errorf("args[%d] = %q, want %q", i, cmd.Args[i], want)
		}
	}
	absWorkdir, err := filepath.Abs(workdir)
	if err != nil {
		t.Fatalf("filepath.Abs: %v", err)
	}
	if cmd.Dir != absWorkdir {
		t.Errorf("cmd.Dir = %q, want %q", cmd.Dir, absWorkdir)
	}
	if strings.Join(cmd.Env, "\x00") != strings.Join(env, "\x00") {
		t.Errorf("cmd.Env = %q, want %q", cmd.Env, env)
	}
	profileWorkdir := absWorkdir
	if resolved, err := filepath.EvalSymlinks(absWorkdir); err == nil {
		profileWorkdir = resolved
	}
	quoted, err := sbplQuote(profileWorkdir)
	if err != nil {
		t.Fatalf("sbplQuote: %v", err)
	}
	if !strings.Contains(cmd.Args[2], "(subpath "+quoted+")") {
		t.Errorf("profile does not interpolate workdir %q:\n%s", profileWorkdir, cmd.Args[2])
	}
}

func TestCommandSandboxDarwinProbeMemoizesSuccess(t *testing.T) {
	if err := sandboxExecAvailable(context.Background()); err != nil {
		t.Skipf("sandbox-exec unavailable on this macOS host: %v", err)
	}
	// Once a probe succeeds it is remembered for the process; breaking the
	// path afterwards must not trigger another spawn or a failure.
	withSandboxExecPath(t, filepath.Join(t.TempDir(), "no-such-sandbox-exec"))
	if err := sandboxExecAvailable(context.Background()); err != nil {
		t.Errorf("memoized availability re-probed after success: %v", err)
	}
}

func TestCommandSandboxDarwinProbeMissingBinary(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "no-such-sandbox-exec")
	withSandboxExecPath(t, missing)
	resetSandboxExecProbeMemo(t)

	err := sandboxExecAvailable(context.Background())
	if err == nil {
		t.Fatal("sandboxExecAvailable() with missing binary = nil, want error")
	}
	if !strings.Contains(err.Error(), missing) {
		t.Errorf("probe error %q should name the missing path %q", err.Error(), missing)
	}

	availErr := commandSandboxAvailability(context.Background())
	if availErr == nil {
		t.Fatal("commandSandboxAvailability() with missing binary = nil, want actionable error")
	}
	for _, want := range []string{"command_sandbox", "sandbox-exec is unavailable", "/usr/bin/sandbox-exec", "Docker", "--trust-project-agents"} {
		if !strings.Contains(availErr.Error(), want) {
			t.Errorf("availability error %q should mention %q", availErr.Error(), want)
		}
	}
}

func TestCommandSandboxDarwinProbeNonzeroExit(t *testing.T) {
	if _, err := os.Stat("/usr/bin/false"); err != nil {
		t.Skipf("/usr/bin/false is missing on this macOS host: %v", err)
	}
	withSandboxExecPath(t, "/usr/bin/false")
	resetSandboxExecProbeMemo(t)

	err := sandboxExecAvailable(context.Background())
	if err == nil {
		t.Fatal("sandboxExecAvailable() with nonzero-exit binary = nil, want error")
	}
	for _, want := range []string{"probe failed", "exit status"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("probe error %q should mention %q", err.Error(), want)
		}
	}

	availErr := commandSandboxAvailability(context.Background())
	if availErr == nil {
		t.Fatal("commandSandboxAvailability() with nonzero-exit binary = nil, want actionable error")
	}
	for _, want := range []string{"command_sandbox", "sandbox-exec is unavailable", "/usr/bin/sandbox-exec", "Docker", "--trust-project-agents"} {
		if !strings.Contains(availErr.Error(), want) {
			t.Errorf("availability error %q should mention %q", availErr.Error(), want)
		}
	}
}

func TestCommandSandboxDarwinProbeFailureRefusesRunCommand(t *testing.T) {
	withSandboxExecPath(t, filepath.Join(t.TempDir(), "no-such-sandbox-exec"))
	resetSandboxExecProbeMemo(t)

	workdir := t.TempDir()
	writeDarwinSandboxScript(t, workdir, "#!/bin/sh\necho hi\n")
	result := runDarwinSandboxedScript(t, workdir, true)
	if !result.IsError {
		t.Fatalf("run_command with failing darwin probe = %q, want error", result.Content)
	}
	for _, want := range []string{"command_sandbox", "sandbox-exec is unavailable", "/usr/bin/sandbox-exec", "Docker", "--trust-project-agents"} {
		if !strings.Contains(result.Content, want) {
			t.Errorf("run_command error %q should mention %q", result.Content, want)
		}
	}
}

func TestCommandSandboxDarwinStrictProfile(t *testing.T) {
	requireSandboxExec(t)

	workdir := t.TempDir()
	outside := t.TempDir()
	if err := os.WriteFile(filepath.Join(outside, "secret.txt"), []byte("OUTSIDE-SECRET"), 0o644); err != nil {
		t.Fatalf("write outside file: %v", err)
	}
	tmpTarget := filepath.Join("/tmp", fmt.Sprintf("axe-sandbox-exec-test-%d-%d", os.Getpid(), time.Now().UnixNano()))
	t.Cleanup(func() { _ = os.Remove(tmpTarget) })
	_ = os.Remove(tmpTarget)

	script := fmt.Sprintf(`#!/bin/sh
if cat %s/secret.txt 2>/dev/null; then echo OUTSIDE_READ_ALLOWED; else echo OUTSIDE_READ_BLOCKED; fi
if cat /etc/passwd 2>/dev/null; then echo PASSWD_READ_ALLOWED; else echo PASSWD_READ_BLOCKED; fi
if sysctl -n kern.boottime 2>/dev/null; then echo BOOTTIME_READ_ALLOWED; else echo BOOTTIME_READ_BLOCKED; fi
if echo wrote > %s 2>/dev/null; then echo TMP_WRITE_ALLOWED; else echo TMP_WRITE_BLOCKED; fi
echo INSIDE-OK > inside.txt && cat inside.txt
echo DEV-OK > /dev/null && echo DEV_NULL_OK
sysctl -n kern.ostype
`, outside, tmpTarget)
	writeDarwinSandboxScript(t, workdir, script)
	helper := writeProcArgsHelper(t, workdir)

	// Positive control: the helper reads its PARENT's kern.procargs2 (the
	// unsandboxed test process) successfully outside the profile, so the
	// sandboxed blocked assertion is not vacuous. Reading the helper's own
	// pid would prove nothing: macOS exempts self-reads of procargs even
	// under the profile.
	controlOut, controlErrOut, controlErr := runProcArgsQuery(t, helper, workdir, false)
	if controlErr != nil || !strings.Contains(controlOut, "PROCARGS_OK") {
		t.Fatalf("unsandboxed kern.procargs2 helper failed (err=%v, out=%q, stderr=%q); the sandboxed blocked assertion would be vacuous", controlErr, controlOut, controlErrOut)
	}

	result := runDarwinSandboxedScript(t, workdir, true)
	if result.IsError {
		t.Fatalf("sandboxed script failed: %s", result.Content)
	}
	for _, want := range []string{
		"OUTSIDE_READ_BLOCKED",
		"PASSWD_READ_BLOCKED",
		"BOOTTIME_READ_BLOCKED",
		"TMP_WRITE_BLOCKED",
		"INSIDE-OK",
		"DEV_NULL_OK",
		"Darwin",
	} {
		if !strings.Contains(result.Content, want) {
			t.Errorf("output missing %q:\n%s", want, result.Content)
		}
	}
	for _, forbidden := range []string{
		"OUTSIDE-SECRET",
		"OUTSIDE_READ_ALLOWED",
		"root:",
		"PASSWD_READ_ALLOWED",
		"BOOTTIME_READ_ALLOWED",
		"TMP_WRITE_ALLOWED",
	} {
		if strings.Contains(result.Content, forbidden) {
			t.Errorf("output leaked or allowed %q:\n%s", forbidden, result.Content)
		}
	}
	// Sandboxed: the helper's parent (the unsandboxed process that spawned
	// it) is a DIFFERENT process, so the self-read exemption does not apply
	// and the kern.procargs2 value read must be denied — the F6-equivalent
	// parent-environment snooping assertion.
	sandboxedOut, sandboxedErrOut, sandboxedErr := runProcArgsQuery(t, helper, workdir, true)
	if sandboxedErr == nil || strings.Contains(sandboxedOut, "PROCARGS_OK") {
		t.Fatalf("sandboxed kern.procargs2 query succeeded (err=%v, out=%q, stderr=%q), want blocked", sandboxedErr, sandboxedOut, sandboxedErrOut)
	}
	if !strings.Contains(sandboxedErrOut, "kern.procargs2 query failed") {
		t.Fatalf("sandboxed kern.procargs2 helper stderr = %q, want query-failure marker %q so an unrelated startup failure cannot satisfy the blocked assertion", sandboxedErrOut, "kern.procargs2 query failed")
	}
	if _, err := os.Stat(tmpTarget); !os.IsNotExist(err) {
		t.Errorf("sandboxed write to %s happened (stat err=%v)", tmpTarget, err)
	}
}

func TestCommandSandboxDarwinNormalCommands(t *testing.T) {
	requireSandboxExec(t)

	workdir := t.TempDir()
	if err := os.WriteFile(filepath.Join(workdir, "marker.txt"), []byte("x"), 0o644); err != nil {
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
				ID:        "darwin-sandbox-normal-" + tt.name,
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

func TestCommandSandboxDarwinBlocksRealHomeRead(t *testing.T) {
	requireSandboxExec(t)

	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		t.Skipf("cannot resolve real user home directory: %v", err)
	}
	homeFile, err := os.CreateTemp(home, ".axe-sandbox-exec-home-test-*")
	if err != nil {
		t.Skipf("cannot create temp file in real user home %q: %v", home, err)
	}
	t.Cleanup(func() { _ = os.Remove(homeFile.Name()) })
	if err := homeFile.Close(); err != nil {
		t.Fatalf("close real home temp file: %v", err)
	}
	if err := os.WriteFile(homeFile.Name(), []byte("REAL-HOME-SECRET"), 0o644); err != nil {
		t.Fatalf("write real home temp file: %v", err)
	}

	workdir := t.TempDir()
	script := fmt.Sprintf(`#!/bin/sh
if cat %s 2>/dev/null; then echo HOME_READ_ALLOWED; else echo HOME_READ_BLOCKED; fi
`, homeFile.Name())
	writeDarwinSandboxScript(t, workdir, script)

	result := runDarwinSandboxedScript(t, workdir, true)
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

func TestCommandSandboxDarwinWorkdirUnderUsers(t *testing.T) {
	requireSandboxExec(t)

	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		t.Skipf("cannot resolve real user home directory: %v", err)
	}
	workdir, err := os.MkdirTemp(home, ".axe-sandbox-users-workdir-*")
	if err != nil {
		t.Skipf("real user home %q is not writable: %v", home, err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(workdir) })

	script := `#!/bin/sh
echo INSIDE-OK > inside.txt && cat inside.txt
if cat /etc/passwd 2>/dev/null; then echo PASSWD_READ_ALLOWED; else echo PASSWD_READ_BLOCKED; fi
`
	writeDarwinSandboxScript(t, workdir, script)

	result := runDarwinSandboxedScript(t, workdir, true)
	if result.IsError {
		t.Fatalf("sandboxed script with workdir under %q failed: %s", home, result.Content)
	}
	for _, want := range []string{"INSIDE-OK", "PASSWD_READ_BLOCKED"} {
		if !strings.Contains(result.Content, want) {
			t.Errorf("output missing %q:\n%s", want, result.Content)
		}
	}
	for _, forbidden := range []string{"root:", "PASSWD_READ_ALLOWED"} {
		if strings.Contains(result.Content, forbidden) {
			t.Errorf("output leaked or allowed %q:\n%s", forbidden, result.Content)
		}
	}
	if got, err := os.ReadFile(filepath.Join(workdir, "inside.txt")); err != nil || strings.TrimSpace(string(got)) != "INSIDE-OK" {
		t.Errorf("inside-workdir file = %q, %v; want INSIDE-OK", string(got), err)
	}
}

func TestCommandSandboxDarwinNetworkAllowed(t *testing.T) {
	requireSandboxExec(t)

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen on loopback: %v", err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			_ = conn.SetDeadline(time.Now().Add(5 * time.Second))
			br := bufio.NewReader(conn)
			for {
				line, err := br.ReadString('\n')
				if err != nil || line == "\r\n" || line == "\n" {
					break
				}
			}
			_, _ = conn.Write([]byte("HTTP/1.0 200 OK\r\nContent-Length: 2\r\nConnection: close\r\n\r\nok"))
			_ = conn.Close()
		}
	}()
	port := ln.Addr().(*net.TCPAddr).Port

	// curl ships with macOS at /usr/bin/curl, so the live loopback check
	// needs no extra tooling. The IP literal avoids DNS.
	workdir := t.TempDir()
	script := fmt.Sprintf(`#!/bin/sh
curl -s --max-time 10 http://127.0.0.1:%d/ && echo NETWORK_OK
`, port)
	writeDarwinSandboxScript(t, workdir, script)

	result := runDarwinSandboxedScript(t, workdir, true)
	if result.IsError {
		t.Fatalf("sandboxed curl to loopback failed: %s", result.Content)
	}
	if !strings.Contains(result.Content, "ok") || !strings.Contains(result.Content, "NETWORK_OK") {
		t.Errorf("sandboxed loopback connection did not succeed: %q", result.Content)
	}
}

func TestCommandSandboxDarwinDefaultKeepsHeuristicOnly(t *testing.T) {
	workdir := t.TempDir()
	outside := t.TempDir()
	if err := os.WriteFile(filepath.Join(outside, "secret.txt"), []byte("OUTSIDE-SECRET"), 0o644); err != nil {
		t.Fatalf("write outside file: %v", err)
	}
	writeDarwinSandboxScript(t, workdir, fmt.Sprintf("#!/bin/sh\ncat %s/secret.txt\n", outside))

	result := runDarwinSandboxedScript(t, workdir, false)
	if result.IsError {
		t.Fatalf("heuristic-only script failed: %s", result.Content)
	}
	if !strings.Contains(result.Content, "OUTSIDE-SECRET") {
		t.Errorf("zero-value sandbox should keep heuristic-only behavior, got %q", result.Content)
	}
}
