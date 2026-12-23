//go:build !linux

package tool

import (
	"os"
	"path/filepath"
	"testing"
)

// TestVerifyOpenedWithinRoot_NoRealPathIsGraceful pins the non-Linux
// behaviour: the OS does not expose an opened file's kernel-resolved real
// path (/proc/self/fd is Linux-only), so real-path re-verification is skipped
// gracefully instead of failing every open. The O_NOFOLLOW guard and the
// pre-open symlink validation still apply.
func TestVerifyOpenedWithinRoot_NoRealPathIsGraceful(t *testing.T) {
	root := t.TempDir()
	target := filepath.Join(root, "f.txt")
	if err := os.WriteFile(target, []byte("hello"), 0o644); err != nil {
		t.Fatal(err)
	}
	evalRoot, err := filepath.EvalSymlinks(root)
	if err != nil {
		t.Fatal(err)
	}
	f, err := os.Open(target)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()

	if err := verifyOpenedWithinRoot(f, evalRoot); err != nil {
		t.Errorf("verifyOpenedWithinRoot() error = %v, want nil (graceful skip without /proc/self/fd)", err)
	}
	if _, ok := openedRealPath(f); ok {
		t.Error("openedRealPath() reported a real path on a platform without /proc/self/fd")
	}
}
