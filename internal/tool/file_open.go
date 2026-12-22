package tool

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// @anchor:tool-io:file-open File tools open the final component of an
// already-validated path with O_NOFOLLOW and re-verify the opened file's real
// path where the OS exposes it (Linux /proc/self/fd), so an external process
// cannot race the validate-then-open gap by swapping the final component for a
// symlink or an intermediate directory for one pointing outside the root. The
// residual race — an external process moving the opened file or swapping
// intermediate directories after verification, or platforms without
// /proc/self/fd — is accepted and documented in docs/src/tools/built-in.md;
// real containment is the command sandbox or Docker.
//
// openValidatedNoFollow opens path (already resolved and validated within
// root) with the O_NOFOLLOW final-component guard, then re-verifies that the
// file the OS actually opened still resolves inside root.
func openValidatedNoFollow(root, path string, flags int, perm fs.FileMode) (*os.File, error) {
	// Anchor the root absolutely before resolving symlinks: EvalSymlinks keeps
	// a symlink-free relative path relative, which would never match the
	// absolute real path re-read from /proc/self/fd.
	absRoot, err := filepath.Abs(root)
	if err != nil {
		return nil, fmt.Errorf("failed to resolve root %q: %w", root, err)
	}
	evalRoot, err := filepath.EvalSymlinks(absRoot)
	if err != nil {
		return nil, fmt.Errorf("failed to resolve root %q: %w", absRoot, err)
	}

	f, err := os.OpenFile(path, flags|noFollowFlag(), perm)
	if err != nil {
		if isFinalSymlinkError(err) {
			return nil, fmt.Errorf("final path component %q is a symlink; not following it", filepath.Base(path))
		}
		return nil, err
	}

	if err := verifyOpenedWithinRoot(f, evalRoot); err != nil {
		_ = f.Close()
		return nil, err
	}
	return f, nil
}

// verifyOpenedWithinRoot re-reads the opened file's kernel-resolved real path
// (Linux /proc/self/fd) and rejects a file that now resolves outside root.
// Where the OS does not expose the real path, verification is skipped
// gracefully and the O_NOFOLLOW open remains the guard.
func verifyOpenedWithinRoot(f *os.File, evalRoot string) error {
	real, ok := openedRealPath(f)
	if !ok {
		return nil
	}
	if isWithinDir(filepath.Clean(real), evalRoot) {
		return nil
	}
	trimmed := strings.TrimSuffix(real, " (deleted)")
	if trimmed != real && isWithinDir(filepath.Clean(trimmed), evalRoot) {
		// The kernel appends " (deleted)" to an unlinked file's real path.
		// Only accept the fallback when the trimmed path still names the same
		// file as the opened descriptor (dev+inode): an outside sibling whose
		// literal name ends in " (deleted)" trims lexically into root but is a
		// different file.
		fdInfo, fdErr := f.Stat()
		pathInfo, pathErr := os.Stat(trimmed)
		if fdErr == nil && pathErr == nil && os.SameFile(fdInfo, pathInfo) {
			return nil
		}
	}
	return fmt.Errorf("path escapes workdir: opened file resolves to %s", real)
}
