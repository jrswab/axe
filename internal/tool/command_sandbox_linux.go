//go:build linux

package tool

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"unsafe"

	"golang.org/x/sys/unix"
)

// probeLandlockABI is a seam for tests to simulate kernels without Landlock.
var probeLandlockABI = landlockABIVersion

// commandSandboxUnavailableError returns the hard error used whenever the
// sandbox is requested on a platform or kernel without Landlock.
func commandSandboxUnavailableError(cause error) error {
	return fmt.Errorf("command_sandbox is enabled but Landlock is unavailable on this system (%v): the run_command sandbox requires Linux 5.13 or newer with Landlock enabled; disable command_sandbox or run axe in Docker for isolation", cause)
}

// landlockABIVersion returns the Landlock ABI version supported by the running
// kernel, or an error when Landlock is unavailable.
func landlockABIVersion() (int, error) {
	r1, _, errno := unix.Syscall(unix.SYS_LANDLOCK_CREATE_RULESET, 0, 0, unix.LANDLOCK_CREATE_RULESET_VERSION)
	if errno != 0 {
		return 0, errno
	}
	return int(r1), nil
}

// landlockRuntimePaths is the read+execute allowlist for the system runtime
// shared libraries and executables commands need.
var landlockRuntimePaths = []string{
	"/usr",
	"/lib",
	"/lib64",
	"/bin",
	"/sbin",
	"/etc/alternatives",
	"/usr/local",
}

// landlockRulesetAttr mirrors the ABI-1 prefix of struct
// landlock_ruleset_attr. Only handled_access_fs is needed because network
// confinement is intentionally out of scope; passing 8 bytes keeps the call
// compatible with every Landlock kernel from 5.13 onward.
type landlockRulesetAttr struct {
	HandledAccessFS uint64
}

// landlockPathBeneathAttr mirrors the kernel's packed
// struct landlock_path_beneath_attr (12 bytes; Go's trailing padding is never
// read by the kernel).
type landlockPathBeneathAttr struct {
	AllowedAccess uint64
	ParentFD      int32
}

func landlockHandledFS(abi int) uint64 {
	mask := uint64(unix.LANDLOCK_ACCESS_FS_EXECUTE |
		unix.LANDLOCK_ACCESS_FS_WRITE_FILE |
		unix.LANDLOCK_ACCESS_FS_READ_FILE |
		unix.LANDLOCK_ACCESS_FS_READ_DIR |
		unix.LANDLOCK_ACCESS_FS_REMOVE_DIR |
		unix.LANDLOCK_ACCESS_FS_REMOVE_FILE |
		unix.LANDLOCK_ACCESS_FS_MAKE_CHAR |
		unix.LANDLOCK_ACCESS_FS_MAKE_DIR |
		unix.LANDLOCK_ACCESS_FS_MAKE_REG |
		unix.LANDLOCK_ACCESS_FS_MAKE_SOCK |
		unix.LANDLOCK_ACCESS_FS_MAKE_FIFO |
		unix.LANDLOCK_ACCESS_FS_MAKE_BLOCK |
		unix.LANDLOCK_ACCESS_FS_MAKE_SYM)
	if abi >= 2 {
		mask |= uint64(unix.LANDLOCK_ACCESS_FS_REFER)
	}
	if abi >= 3 {
		mask |= uint64(unix.LANDLOCK_ACCESS_FS_TRUNCATE)
	}
	if abi >= 5 {
		mask |= uint64(unix.LANDLOCK_ACCESS_FS_IOCTL_DEV)
	}
	return mask
}

// landlockRuntimeAccess is the read+execute access mask granted to the system
// runtime allowlist. It must never include write or mutation bits.
func landlockRuntimeAccess() uint64 {
	return uint64(unix.LANDLOCK_ACCESS_FS_EXECUTE |
		unix.LANDLOCK_ACCESS_FS_READ_FILE |
		unix.LANDLOCK_ACCESS_FS_READ_DIR)
}

// landlockDevAccess is the read+write access mask granted to /dev, including
// truncate and device ioctl when the running kernel's Landlock ABI handles them.
func landlockDevAccess(handled uint64) uint64 {
	access := uint64(unix.LANDLOCK_ACCESS_FS_READ_FILE |
		unix.LANDLOCK_ACCESS_FS_WRITE_FILE |
		unix.LANDLOCK_ACCESS_FS_READ_DIR)
	if handled&uint64(unix.LANDLOCK_ACCESS_FS_TRUNCATE) != 0 {
		access |= uint64(unix.LANDLOCK_ACCESS_FS_TRUNCATE)
	}
	if handled&uint64(unix.LANDLOCK_ACCESS_FS_IOCTL_DEV) != 0 {
		access |= uint64(unix.LANDLOCK_ACCESS_FS_IOCTL_DEV)
	}
	return access
}

// init implements the hidden self-re-exec wrapper mode. It applies the
// Landlock ruleset to this child process and replaces itself with sh -c; the
// parent axe process is never confined.
func init() {
	if os.Getenv(commandSandboxWrapperEnv) != "1" {
		return
	}
	if len(os.Args) != 4 || os.Args[1] != commandSandboxWrapperArg {
		fmt.Fprintln(os.Stderr, "axe command sandbox wrapper: unexpected invocation")
		os.Exit(2)
	}
	workdir, command := os.Args[2], os.Args[3]
	if err := applyLandlock(workdir); err != nil {
		fmt.Fprintf(os.Stderr, "axe command sandbox: %v\n", err)
		os.Exit(125)
	}
	env := make([]string, 0, len(os.Environ()))
	for _, kv := range os.Environ() {
		if strings.HasPrefix(kv, commandSandboxWrapperEnv+"=") {
			continue
		}
		env = append(env, kv)
	}
	if err := syscall.Exec("/bin/sh", []string{"sh", "-c", command}, env); err != nil {
		fmt.Fprintf(os.Stderr, "axe command sandbox: exec /bin/sh: %v\n", err)
		os.Exit(127)
	}
}

func commandSandboxAvailability(_ context.Context) error {
	abi, err := probeLandlockABI()
	if err != nil {
		return commandSandboxUnavailableError(err)
	}
	if abi < 1 {
		return commandSandboxUnavailableError(fmt.Errorf("reported Landlock ABI version %d", abi))
	}
	return nil
}

func newCommandSandbox(ctx context.Context, workdir, command string, env []string) (*exec.Cmd, error) {
	if err := commandSandboxAvailability(ctx); err != nil {
		return nil, err
	}
	return selfReexecSandboxCommand(ctx, workdir, command, env)
}

func applyLandlock(workdir string) error {
	abi, err := probeLandlockABI()
	if err != nil {
		return commandSandboxUnavailableError(err)
	}
	if abi < 1 {
		return commandSandboxUnavailableError(fmt.Errorf("reported Landlock ABI version %d", abi))
	}

	handled := landlockHandledFS(abi)
	attr := landlockRulesetAttr{HandledAccessFS: handled}
	fd, _, errno := unix.Syscall(unix.SYS_LANDLOCK_CREATE_RULESET, uintptr(unsafe.Pointer(&attr)), unsafe.Sizeof(attr), 0)
	if errno != 0 {
		return fmt.Errorf("landlock_create_ruleset: %w", errno)
	}
	rulesetFD := int(fd)
	defer func() { _ = unix.Close(rulesetFD) }()

	if err := addLandlockPathRule(rulesetFD, workdir, handled); err != nil {
		return fmt.Errorf("workdir rule %q: %w", workdir, err)
	}

	runtimeAccess := landlockRuntimeAccess()
	for _, path := range landlockRuntimePaths {
		if err := addLandlockPathRule(rulesetFD, path, runtimeAccess); err != nil {
			if errors.Is(err, unix.ENOENT) || errors.Is(err, unix.ENOTDIR) {
				continue
			}
			return fmt.Errorf("runtime rule %q: %w", path, err)
		}
	}

	devAccess := landlockDevAccess(handled)
	if err := addLandlockPathRule(rulesetFD, "/dev", devAccess); err != nil {
		if !errors.Is(err, unix.ENOENT) {
			return fmt.Errorf("/dev rule: %w", err)
		}
	}

	if err := unix.Prctl(unix.PR_SET_NO_NEW_PRIVS, 1, 0, 0, 0); err != nil {
		return fmt.Errorf("prctl PR_SET_NO_NEW_PRIVS: %w", err)
	}
	_, _, errno = unix.Syscall(unix.SYS_LANDLOCK_RESTRICT_SELF, uintptr(rulesetFD), 0, 0)
	if errno != 0 {
		return fmt.Errorf("landlock_restrict_self: %w", errno)
	}
	return nil
}

func addLandlockPathRule(rulesetFD int, path string, access uint64) error {
	dirFD, err := unix.Open(path, unix.O_PATH|unix.O_CLOEXEC|unix.O_DIRECTORY, 0)
	if err != nil {
		return err
	}
	defer func() { _ = unix.Close(dirFD) }()
	attr := landlockPathBeneathAttr{AllowedAccess: access, ParentFD: int32(dirFD)}
	_, _, errno := unix.Syscall6(
		unix.SYS_LANDLOCK_ADD_RULE,
		uintptr(rulesetFD),
		uintptr(unix.LANDLOCK_RULE_PATH_BENEATH),
		uintptr(unsafe.Pointer(&attr)),
		0, 0, 0,
	)
	if errno != 0 {
		return fmt.Errorf("landlock_add_rule %q: %w", path, errno)
	}
	return nil
}
