package pathguard

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestResolveWithin(t *testing.T) {
	parent := t.TempDir()
	root := filepath.Join(parent, "project")
	outside := filepath.Join(parent, "outside")
	for _, dir := range []string{filepath.Join(root, "sub"), outside} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(outside, filepath.Join(root, "link")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(outside, "missing.txt"), filepath.Join(root, "dangling")); err != nil {
		t.Fatal(err)
	}

	tests := []struct {
		name    string
		raw     string
		wantErr bool
	}{
		{name: "relative inside", raw: "sub/file.txt"},
		{name: "absolute inside", raw: filepath.Join(root, "sub", "file.txt")},
		{name: "traversal escape", raw: "../outside/file.txt", wantErr: true},
		{name: "absolute outside", raw: filepath.Join(outside, "file.txt"), wantErr: true},
		{name: "symlink directory escape", raw: "link/file.txt", wantErr: true},
		{name: "dangling symlink escape", raw: "dangling", wantErr: true},
		{name: "raw symlink dotdot escape with missing tail", raw: "link/../outside/file", wantErr: true},
		{name: "absolute raw symlink dotdot escape with missing tail", raw: filepath.Join(root, "link") + string(filepath.Separator) + ".." + string(filepath.Separator) + "outside" + string(filepath.Separator) + "file", wantErr: true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, err := ResolveWithin(root, root, tc.raw)
			if (err != nil) != tc.wantErr {
				t.Fatalf("ResolveWithin(%q) error = %v, wantErr %v", tc.raw, err, tc.wantErr)
			}
			if tc.wantErr && !errors.Is(err, ErrEscapesRoot) {
				t.Errorf("error = %v, want ErrEscapesRoot", err)
			}
		})
	}
}

func TestCheckGlobWithin(t *testing.T) {
	parent := t.TempDir()
	root := filepath.Join(parent, "project")
	outside := filepath.Join(parent, "outside")
	for _, dir := range []string{root, outside} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(outside, filepath.Join(root, "leak")); err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name    string
		pattern string
		wantErr bool
	}{
		{name: "inside glob", pattern: "*.txt"},
		{name: "inside double star", pattern: "**/*.go"},
		{name: "traversal escape", pattern: "../outside/*", wantErr: true},
		{name: "absolute outside", pattern: filepath.Join(outside, "*.txt"), wantErr: true},
		{name: "symlink directory escape", pattern: "leak/*", wantErr: true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			err := CheckGlobWithin(root, root, tc.pattern)
			if (err != nil) != tc.wantErr {
				t.Fatalf("CheckGlobWithin(%q) error = %v, wantErr %v", tc.pattern, err, tc.wantErr)
			}
		})
	}
}

func TestWithin_FilesystemRootAndSiblingPrefix(t *testing.T) {
	tests := []struct {
		name      string
		root      string
		candidate string
		want      bool
	}{
		{name: "root accepts absolute descendant", root: "/", candidate: "/etc/hosts", want: true},
		{name: "root accepts top-level file", root: "/", candidate: "/file.txt", want: true},
		{name: "sibling prefix rejected", root: "/project", candidate: "/project-other/file", want: false},
		{name: "descendant accepted", root: "/project", candidate: "/project/file", want: true},
		{name: "root itself accepted", root: "/", candidate: "/", want: true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := Within(tc.root, tc.candidate); got != tc.want {
				t.Errorf("Within(%q, %q) = %v, want %v", tc.root, tc.candidate, got, tc.want)
			}
		})
	}
}
