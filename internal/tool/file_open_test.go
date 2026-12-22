package tool

import (
	"io"
	"os"
	"path/filepath"
	"testing"
)

// The tests in this file and its platform companions (file_open_unix_test.go,
// file_open_linux_test.go, file_open_other_test.go) cover the O_NOFOLLOW open
// and /proc/self/fd real-path re-verification path in file_open.go directly,
// bypassing validatePath: they exercise the post-validation state an external
// filesystem race produces, which the public tool executors cannot reach
// deterministically.

func TestOpenValidatedNoFollow_NormalFile(t *testing.T) {
	root := t.TempDir()
	target := filepath.Join(root, "f.txt")
	if err := os.WriteFile(target, []byte("hello"), 0o644); err != nil {
		t.Fatal(err)
	}

	f, err := openValidatedNoFollow(root, target, os.O_RDONLY, 0)
	if err != nil {
		t.Fatalf("openValidatedNoFollow() error = %v", err)
	}
	defer func() { _ = f.Close() }()

	got, err := io.ReadAll(f)
	if err != nil {
		t.Fatalf("ReadAll() error = %v", err)
	}
	if string(got) != "hello" {
		t.Errorf("content = %q, want %q", got, "hello")
	}
}

func TestVerifyOpenedWithinRoot_NormalFileOK(t *testing.T) {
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
		t.Errorf("verifyOpenedWithinRoot() error = %v, want nil for a file inside root", err)
	}
}
