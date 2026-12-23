//go:build unix

package tool

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestOpenValidatedNoFollow_FinalSymlinkRejected calls openValidatedNoFollow
// directly with a final-component symlink. validatePath resolves symlinks
// before the open, so this is the post-validation race state: an external
// process swapped the final component for a symlink after validation. The
// O_NOFOLLOW open returns ELOOP and the helper maps it to the actionable
// "is a symlink" error (file_open.go isFinalSymlinkError branch).
func TestOpenValidatedNoFollow_FinalSymlinkRejected(t *testing.T) {
	root := t.TempDir()
	target := filepath.Join(root, "real.txt")
	if err := os.WriteFile(target, []byte("secret"), 0o644); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(root, "link.txt")
	if err := os.Symlink("real.txt", link); err != nil {
		t.Fatal(err)
	}

	f, err := openValidatedNoFollow(root, link, os.O_RDONLY, 0)
	if err == nil {
		_ = f.Close()
		t.Fatal("openValidatedNoFollow() succeeded on a final-component symlink, want rejection")
	}
	if !strings.Contains(err.Error(), "is a symlink") {
		t.Errorf("error = %q, want the actionable final-symlink message", err.Error())
	}
	if !strings.Contains(err.Error(), "link.txt") {
		t.Errorf("error = %q, want it to name the symlink component", err.Error())
	}
}

// TestOpenValidatedNoFollow_FinalSymlinkWriteRejected is the write-flavoured
// version: a final-component symlink pointing outside the root must not be
// opened for writing (nor followed to its target).
func TestOpenValidatedNoFollow_FinalSymlinkWriteRejected(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()
	victim := filepath.Join(outside, "victim.txt")
	if err := os.WriteFile(victim, []byte("ORIGINAL"), 0o644); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(root, "link.txt")
	if err := os.Symlink(victim, link); err != nil {
		t.Fatal(err)
	}

	if err := writeThroughVerifiedOpen(root, link, []byte("EVIL")); err == nil {
		t.Fatal("writeThroughVerifiedOpen() succeeded through a final-component symlink, want rejection")
	}
	got, err := os.ReadFile(victim)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "ORIGINAL" {
		t.Errorf("outside file content = %q, want %q", got, "ORIGINAL")
	}
}
