//go:build linux

package tool

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestVerifyOpenedWithinRoot_RejectsIntermediateEscapeSymlink constructs the
// exact state an external race produces: an intermediate directory component
// swapped for a symlink pointing outside the root after validatePath ran. It
// calls openValidatedNoFollow directly (bypassing validatePath) so the kernel
// opens the outside file and /proc/self/fd exposes its real path, and asserts
// the re-verification rejects it before anything is read.
func TestVerifyOpenedWithinRoot_RejectsIntermediateEscapeSymlink(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()
	secret := filepath.Join(outside, "secret.txt")
	if err := os.WriteFile(secret, []byte("SECRET"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(root, "escape-link")); err != nil {
		t.Fatal(err)
	}

	// The path looks inside root lexically; only the intermediate symlink
	// leads outside.
	f, err := openValidatedNoFollow(root, filepath.Join(root, "escape-link", "secret.txt"), os.O_RDONLY, 0)
	if err == nil {
		_ = f.Close()
		t.Fatal("openValidatedNoFollow() opened a file resolving outside root, want rejection")
	}
	if !strings.Contains(err.Error(), "path escapes workdir") {
		t.Errorf("error = %q, want %q", err.Error(), "path escapes workdir")
	}
	if f != nil {
		t.Errorf("openValidatedNoFollow() returned a non-nil file with the error: %v", f)
	}
}

// TestWriteThroughVerifiedOpen_RaceCannotWriteOutside is the write-safety
// property: a caught race never truncates or writes the outside file. The
// open itself follows the intermediate symlink to the existing outside victim,
// but verification rejects it before Truncate/WriteAt, so the victim's
// contents stay intact.
// TestVerifyOpenedWithinRoot_RejectsDeletedSuffixSiblingDir pins that the
// " (deleted)" fallback cannot be satisfied by an outside sibling directory
// whose name ends in " (deleted)": trimming it lexically lands inside root,
// but the opened descriptor is a different inode than the trimmed path.
func TestVerifyOpenedWithinRoot_RejectsDeletedSuffixSiblingDir(t *testing.T) {
	parent := t.TempDir()
	root := filepath.Join(parent, "workdir")
	if err := os.MkdirAll(root, 0o755); err != nil {
		t.Fatal(err)
	}
	sibling := filepath.Join(parent, "workdir (deleted)")
	if err := os.MkdirAll(sibling, 0o755); err != nil {
		t.Fatal(err)
	}

	f, err := openValidatedNoFollow(root, sibling, os.O_RDONLY|dirFlag(), 0)
	if err == nil {
		_ = f.Close()
		t.Fatal("openValidatedNoFollow() accepted an outside sibling directory ending in ' (deleted)', want rejection")
	}
	if !strings.Contains(err.Error(), "path escapes workdir") {
		t.Errorf("error = %q, want %q", err.Error(), "path escapes workdir")
	}
	if f != nil {
		t.Errorf("openValidatedNoFollow() returned a non-nil file with the error: %v", f)
	}
}

func TestWriteThroughVerifiedOpen_RaceCannotWriteOutside(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()
	victim := filepath.Join(outside, "victim.txt")
	if err := os.WriteFile(victim, []byte("ORIGINAL"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(root, "escape-link")); err != nil {
		t.Fatal(err)
	}

	err := writeThroughVerifiedOpen(root, filepath.Join(root, "escape-link", "victim.txt"), []byte("EVIL"))
	if err == nil {
		t.Fatal("writeThroughVerifiedOpen() succeeded through an outside-pointing symlink, want rejection")
	}
	if !strings.Contains(err.Error(), "path escapes workdir") {
		t.Errorf("error = %q, want %q", err.Error(), "path escapes workdir")
	}
	got, readErr := os.ReadFile(victim)
	if readErr != nil {
		t.Fatal(readErr)
	}
	if string(got) != "ORIGINAL" {
		t.Errorf("outside file content = %q, want unchanged %q", got, "ORIGINAL")
	}
}

// TestWriteThroughVerifiedOpen_RaceMissingOutsideCreatesOnlyEmptyFile pins the
// documented accepted residual: the O_CREATE open creates a 0-byte file
// outside before verification rejects it, but nothing is ever written to it.
func TestWriteThroughVerifiedOpen_RaceMissingOutsideCreatesOnlyEmptyFile(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()
	if err := os.Symlink(outside, filepath.Join(root, "escape-link")); err != nil {
		t.Fatal(err)
	}
	created := filepath.Join(outside, "created.txt")

	err := writeThroughVerifiedOpen(root, filepath.Join(root, "escape-link", "created.txt"), []byte("EVIL"))
	if err == nil {
		t.Fatal("writeThroughVerifiedOpen() succeeded through an outside-pointing symlink, want rejection")
	}
	got, readErr := os.ReadFile(created)
	if readErr != nil {
		t.Fatalf("expected the documented residual 0-byte created file: %v", readErr)
	}
	if len(got) != 0 {
		t.Errorf("residual created file content = %q, want empty (nothing written)", got)
	}
}

// TestEditRaceCannotTruncateOutsideFile is the edit_file flavour of the write
// property: an edit path whose intermediate directory resolves outside the
// root is rejected at the open, so the outside file is neither read nor
// truncated.
func TestEditRaceCannotTruncateOutsideFile(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()
	victim := filepath.Join(outside, "victim.txt")
	if err := os.WriteFile(victim, []byte("ORIGINAL"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(root, "escape-link")); err != nil {
		t.Fatal(err)
	}

	// The post-validation state: openValidatedNoFollow is what edit_file
	// calls once validatePath has passed. The path is a regular file (final
	// component is not a symlink) reached through an intermediate symlink.
	f, err := openValidatedNoFollow(root, filepath.Join(root, "escape-link", "victim.txt"), os.O_RDWR, 0)
	if err == nil {
		_ = f.Close()
		t.Fatal("openValidatedNoFollow() opened the outside file for O_RDWR, want rejection")
	}
	if !strings.Contains(err.Error(), "path escapes workdir") {
		t.Errorf("error = %q, want %q", err.Error(), "path escapes workdir")
	}
	got, readErr := os.ReadFile(victim)
	if readErr != nil {
		t.Fatal(readErr)
	}
	if string(got) != "ORIGINAL" {
		t.Errorf("outside file content = %q, want unchanged %q", got, "ORIGINAL")
	}
}
