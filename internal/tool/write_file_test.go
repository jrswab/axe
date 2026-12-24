package tool

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jrswab/axe/internal/artifact"
	"github.com/jrswab/axe/internal/provider"
)

func TestWriteFile_CreateNewFile(t *testing.T) {
	tmpdir := t.TempDir()

	entry := writeFileEntry()
	result := entry.Execute(context.Background(), provider.ToolCall{
		ID:        "wf-1",
		Name:      "write_file",
		Arguments: map[string]string{"path": "output.txt", "content": "hello world"},
	}, ExecContext{Workdir: tmpdir})

	if result.IsError {
		t.Fatalf("unexpected error: %s", result.Content)
	}

	// Verify file on disk.
	data, err := os.ReadFile(filepath.Join(tmpdir, "output.txt"))
	if err != nil {
		t.Fatalf("failed to read written file: %v", err)
	}
	if string(data) != "hello world" {
		t.Errorf("file content: got %q, want %q", string(data), "hello world")
	}

	// Verify success message.
	want := "wrote 11 bytes to output.txt"
	if result.Content != want {
		t.Errorf("Content: got %q, want %q", result.Content, want)
	}

	// Verify CallID.
	if result.CallID != "wf-1" {
		t.Errorf("CallID: got %q, want %q", result.CallID, "wf-1")
	}
}

func TestWriteFile_OverwriteExisting(t *testing.T) {
	tmpdir := t.TempDir()
	if err := os.WriteFile(filepath.Join(tmpdir, "existing.txt"), []byte("old content"), 0o644); err != nil {
		t.Fatal(err)
	}

	entry := writeFileEntry()
	result := entry.Execute(context.Background(), provider.ToolCall{
		ID:        "wf-2",
		Name:      "write_file",
		Arguments: map[string]string{"path": "existing.txt", "content": "new content"},
	}, ExecContext{Workdir: tmpdir})

	if result.IsError {
		t.Fatalf("unexpected error: %s", result.Content)
	}

	// Verify old content is completely replaced.
	data, err := os.ReadFile(filepath.Join(tmpdir, "existing.txt"))
	if err != nil {
		t.Fatalf("failed to read written file: %v", err)
	}
	if string(data) != "new content" {
		t.Errorf("file content: got %q, want %q", string(data), "new content")
	}

	want := "wrote 11 bytes to existing.txt"
	if result.Content != want {
		t.Errorf("Content: got %q, want %q", result.Content, want)
	}
}

func TestWriteFile_CreateWithNestedDirs(t *testing.T) {
	tmpdir := t.TempDir()

	entry := writeFileEntry()
	result := entry.Execute(context.Background(), provider.ToolCall{
		ID:        "wf-3",
		Name:      "write_file",
		Arguments: map[string]string{"path": "a/b/c/deep.txt", "content": "nested"},
	}, ExecContext{Workdir: tmpdir})

	if result.IsError {
		t.Fatalf("unexpected error: %s", result.Content)
	}

	// Verify file on disk.
	data, err := os.ReadFile(filepath.Join(tmpdir, "a", "b", "c", "deep.txt"))
	if err != nil {
		t.Fatalf("failed to read written file: %v", err)
	}
	if string(data) != "nested" {
		t.Errorf("file content: got %q, want %q", string(data), "nested")
	}

	// Verify intermediate directories exist.
	for _, dir := range []string{"a", "a/b", "a/b/c"} {
		info, err := os.Stat(filepath.Join(tmpdir, dir))
		if err != nil {
			t.Errorf("directory %q does not exist: %v", dir, err)
		} else if !info.IsDir() {
			t.Errorf("%q is not a directory", dir)
		}
	}
}

func TestWriteFile_PathTraversalRejected(t *testing.T) {
	tmpdir := t.TempDir()

	entry := writeFileEntry()
	result := entry.Execute(context.Background(), provider.ToolCall{
		ID:        "wf-4",
		Name:      "write_file",
		Arguments: map[string]string{"path": "../../escape.txt", "content": "bad"},
	}, ExecContext{Workdir: tmpdir})

	if !result.IsError {
		t.Fatal("expected error, got success")
	}
	if !strings.Contains(result.Content, "path escapes workdir") {
		t.Errorf("Content %q should contain 'path escapes workdir'", result.Content)
	}
}

func TestWriteFile_AbsolutePathRejected(t *testing.T) {
	tmpdir := t.TempDir()

	entry := writeFileEntry()
	result := entry.Execute(context.Background(), provider.ToolCall{
		ID:        "wf-5",
		Name:      "write_file",
		Arguments: map[string]string{"path": "/tmp/absolute.txt", "content": "bad"},
	}, ExecContext{Workdir: tmpdir})

	if !result.IsError {
		t.Fatal("expected error, got success")
	}
	if !strings.Contains(result.Content, "absolute paths") {
		t.Errorf("Content %q should mention absolute paths", result.Content)
	}
}

func TestWriteFile_EmptyContent(t *testing.T) {
	tmpdir := t.TempDir()

	entry := writeFileEntry()
	result := entry.Execute(context.Background(), provider.ToolCall{
		ID:        "wf-6",
		Name:      "write_file",
		Arguments: map[string]string{"path": "empty.txt", "content": ""},
	}, ExecContext{Workdir: tmpdir})

	if result.IsError {
		t.Fatalf("unexpected error: %s", result.Content)
	}

	// Verify file exists with 0 bytes.
	data, err := os.ReadFile(filepath.Join(tmpdir, "empty.txt"))
	if err != nil {
		t.Fatalf("failed to read written file: %v", err)
	}
	if len(data) != 0 {
		t.Errorf("expected 0 bytes, got %d", len(data))
	}

	want := "wrote 0 bytes to empty.txt"
	if result.Content != want {
		t.Errorf("Content: got %q, want %q", result.Content, want)
	}
}

func TestWriteFile_MissingContentArgument(t *testing.T) {
	tmpdir := t.TempDir()

	entry := writeFileEntry()
	result := entry.Execute(context.Background(), provider.ToolCall{
		ID:        "wf-7",
		Name:      "write_file",
		Arguments: map[string]string{"path": "nokey.txt"},
	}, ExecContext{Workdir: tmpdir})

	if result.IsError {
		t.Fatalf("unexpected error: %s", result.Content)
	}

	// Verify file exists with 0 bytes.
	data, err := os.ReadFile(filepath.Join(tmpdir, "nokey.txt"))
	if err != nil {
		t.Fatalf("failed to read written file: %v", err)
	}
	if len(data) != 0 {
		t.Errorf("expected 0 bytes, got %d", len(data))
	}

	want := "wrote 0 bytes to nokey.txt"
	if result.Content != want {
		t.Errorf("Content: got %q, want %q", result.Content, want)
	}
}

func TestWriteFile_MissingPathArgument(t *testing.T) {
	tmpdir := t.TempDir()

	entry := writeFileEntry()
	result := entry.Execute(context.Background(), provider.ToolCall{
		ID:        "wf-8",
		Name:      "write_file",
		Arguments: map[string]string{},
	}, ExecContext{Workdir: tmpdir})

	if !result.IsError {
		t.Fatal("expected error, got success")
	}
	if !strings.Contains(result.Content, "path is required") {
		t.Errorf("Content %q should contain 'path is required'", result.Content)
	}
}

func TestWriteFile_SymlinkEscapeRejected(t *testing.T) {
	tmpdir := t.TempDir()
	outsideDir := t.TempDir()

	// Create symlink: workdir/link -> outsideDir
	linkPath := filepath.Join(tmpdir, "link")
	if err := os.Symlink(outsideDir, linkPath); err != nil {
		t.Fatal(err)
	}

	entry := writeFileEntry()
	result := entry.Execute(context.Background(), provider.ToolCall{
		ID:        "wf-9",
		Name:      "write_file",
		Arguments: map[string]string{"path": "link/escape.txt", "content": "bad"},
	}, ExecContext{Workdir: tmpdir})

	if !result.IsError {
		t.Fatal("expected error, got success")
	}

	// Verify no file was created in the outside directory.
	escapedFile := filepath.Join(outsideDir, "escape.txt")
	if _, err := os.Stat(escapedFile); err == nil {
		t.Error("file was created outside workdir via symlink escape")
	}
}

func TestWriteFile_CallIDPassthrough(t *testing.T) {
	tmpdir := t.TempDir()

	entry := writeFileEntry()
	callID := "wf-unique-99"
	result := entry.Execute(context.Background(), provider.ToolCall{
		ID:        callID,
		Name:      "write_file",
		Arguments: map[string]string{"path": "test.txt", "content": "x"},
	}, ExecContext{Workdir: tmpdir})

	if result.CallID != callID {
		t.Errorf("CallID: got %q, want %q", result.CallID, callID)
	}
}

func TestWriteFile_ByteCountAccurate(t *testing.T) {
	tmpdir := t.TempDir()

	entry := writeFileEntry()
	result := entry.Execute(context.Background(), provider.ToolCall{
		ID:        "wf-11",
		Name:      "write_file",
		Arguments: map[string]string{"path": "unicode.txt", "content": "日本語"},
	}, ExecContext{Workdir: tmpdir})

	if result.IsError {
		t.Fatalf("unexpected error: %s", result.Content)
	}

	// "日本語" is 3 characters × 3 bytes each = 9 bytes in UTF-8.
	want := "wrote 9 bytes to unicode.txt"
	if result.Content != want {
		t.Errorf("Content: got %q, want %q", result.Content, want)
	}

	// Verify on disk.
	data, err := os.ReadFile(filepath.Join(tmpdir, "unicode.txt"))
	if err != nil {
		t.Fatalf("failed to read written file: %v", err)
	}
	if len(data) != 9 {
		t.Errorf("file size: got %d bytes, want 9", len(data))
	}
}

func TestWriteFile_Artifact_VerboseLogging(t *testing.T) {
	var stderr bytes.Buffer
	tmpdir := t.TempDir()
	artifactDir := t.TempDir()

	tracker := artifact.NewTracker()

	entry := writeFileEntry()
	result := entry.Execute(context.Background(), provider.ToolCall{
		ID:   "wf-artifact-verbose",
		Name: "write_file",
		Arguments: map[string]string{
			"path":     "test.txt",
			"content":  "hello artifact",
			"artifact": "true",
		},
	}, ExecContext{
		Workdir:         tmpdir,
		ArtifactDir:     artifactDir,
		ArtifactTracker: tracker,
		Verbose:         true,
		Stderr:          &stderr,
	})

	if result.IsError {
		t.Fatalf("unexpected error: %s", result.Content)
	}

	// Verify verbose log was written to stderr for artifact write
	got := stderr.String()
	want := `[tool] write_file: path "test.txt" (14 bytes) (success)` + "\n"
	if got != want {
		t.Errorf("verbose log: got %q, want %q", got, want)
	}
}

func TestWriteFile_DefaultArtifactWrite_True(t *testing.T) {
	tmpdir := t.TempDir()
	artifactDir := t.TempDir()
	tracker := artifact.NewTracker()

	entry := writeFileEntry()
	result := entry.Execute(context.Background(), provider.ToolCall{
		ID:   "wf-default-artifact",
		Name: "write_file",
		Arguments: map[string]string{
			"path":    "test.txt",
			"content": "hello default artifact",
		},
	}, ExecContext{
		Workdir:              tmpdir,
		ArtifactDir:          artifactDir,
		ArtifactTracker:      tracker,
		DefaultArtifactWrite: true,
	})

	if result.IsError {
		t.Fatalf("unexpected error: %s", result.Content)
	}

	if !strings.Contains(result.Content, "(artifact)") {
		t.Errorf("expected artifact marker in content, got %q", result.Content)
	}

	data, err := os.ReadFile(filepath.Join(artifactDir, "test.txt"))
	if err != nil {
		t.Fatalf("file not found in artifact dir: %v", err)
	}
	if string(data) != "hello default artifact" {
		t.Errorf("artifact content: got %q, want %q", string(data), "hello default artifact")
	}

	if _, err := os.Stat(filepath.Join(tmpdir, "test.txt")); err == nil {
		t.Error("file should not exist in workdir when DefaultArtifactWrite=true")
	}
}

func TestWriteFile_DefaultArtifactWrite_ExplicitFalse(t *testing.T) {
	tmpdir := t.TempDir()
	artifactDir := t.TempDir()
	tracker := artifact.NewTracker()

	entry := writeFileEntry()
	result := entry.Execute(context.Background(), provider.ToolCall{
		ID:   "wf-default-artifact-false",
		Name: "write_file",
		Arguments: map[string]string{
			"path":     "test.txt",
			"content":  "hello workdir",
			"artifact": "false",
		},
	}, ExecContext{
		Workdir:              tmpdir,
		ArtifactDir:          artifactDir,
		ArtifactTracker:      tracker,
		DefaultArtifactWrite: true,
	})

	if result.IsError {
		t.Fatalf("unexpected error: %s", result.Content)
	}

	if strings.Contains(result.Content, "(artifact)") {
		t.Errorf("did not expect artifact marker in content, got %q", result.Content)
	}

	data, err := os.ReadFile(filepath.Join(tmpdir, "test.txt"))
	if err != nil {
		t.Fatalf("file not found in workdir: %v", err)
	}
	if string(data) != "hello workdir" {
		t.Errorf("workdir content: got %q, want %q", string(data), "hello workdir")
	}

	if _, err := os.Stat(filepath.Join(artifactDir, "test.txt")); err == nil {
		t.Error("file should not exist in artifact dir when artifact=false")
	}
}

func TestWriteFile_DefaultArtifactWrite_False(t *testing.T) {
	tmpdir := t.TempDir()
	artifactDir := t.TempDir()
	tracker := artifact.NewTracker()

	entry := writeFileEntry()
	result := entry.Execute(context.Background(), provider.ToolCall{
		ID:   "wf-default-artifact-false",
		Name: "write_file",
		Arguments: map[string]string{
			"path":    "test.txt",
			"content": "hello workdir",
		},
	}, ExecContext{
		Workdir:              tmpdir,
		ArtifactDir:          artifactDir,
		ArtifactTracker:      tracker,
		DefaultArtifactWrite: false,
	})

	if result.IsError {
		t.Fatalf("unexpected error: %s", result.Content)
	}

	if strings.Contains(result.Content, "(artifact)") {
		t.Errorf("did not expect artifact marker in content, got %q", result.Content)
	}

	data, err := os.ReadFile(filepath.Join(tmpdir, "test.txt"))
	if err != nil {
		t.Fatalf("file not found in workdir: %v", err)
	}
	if string(data) != "hello workdir" {
		t.Errorf("workdir content: got %q, want %q", string(data), "hello workdir")
	}

	if _, err := os.Stat(filepath.Join(artifactDir, "test.txt")); err == nil {
		t.Error("file should not exist in artifact dir when DefaultArtifactWrite=false")
	}
}

func TestWriteFile_DefaultArtifactWrite_NonTrueValue(t *testing.T) {
	tmpdir := t.TempDir()
	artifactDir := t.TempDir()
	tracker := artifact.NewTracker()

	entry := writeFileEntry()
	result := entry.Execute(context.Background(), provider.ToolCall{
		ID:   "wf-default-artifact-no",
		Name: "write_file",
		Arguments: map[string]string{
			"path":     "test.txt",
			"content":  "hello workdir",
			"artifact": "no",
		},
	}, ExecContext{
		Workdir:              tmpdir,
		ArtifactDir:          artifactDir,
		ArtifactTracker:      tracker,
		DefaultArtifactWrite: true,
	})

	if result.IsError {
		t.Fatalf("unexpected error: %s", result.Content)
	}

	if strings.Contains(result.Content, "(artifact)") {
		t.Errorf("did not expect artifact marker in content, got %q", result.Content)
	}

	data, err := os.ReadFile(filepath.Join(tmpdir, "test.txt"))
	if err != nil {
		t.Fatalf("file not found in workdir: %v", err)
	}
	if string(data) != "hello workdir" {
		t.Errorf("workdir content: got %q, want %q", string(data), "hello workdir")
	}

	if _, err := os.Stat(filepath.Join(artifactDir, "test.txt")); err == nil {
		t.Error("file should not exist in artifact dir when artifact=no")
	}
}

func TestWriteFile_DefaultArtifactWrite_NoArtifactDir(t *testing.T) {
	tmpdir := t.TempDir()
	tracker := artifact.NewTracker()

	entry := writeFileEntry()
	result := entry.Execute(context.Background(), provider.ToolCall{
		ID:   "wf-default-artifact-no-dir",
		Name: "write_file",
		Arguments: map[string]string{
			"path":    "test.txt",
			"content": "hello default artifact",
		},
	}, ExecContext{
		Workdir:              tmpdir,
		ArtifactTracker:      tracker,
		DefaultArtifactWrite: true,
	})

	if !result.IsError {
		t.Fatal("expected error, got success")
	}
	if !strings.Contains(result.Content, "artifact directory not configured") {
		t.Errorf("error content %q should contain 'artifact directory not configured'", result.Content)
	}
}

func TestWriteFile_Artifact(t *testing.T) {
	tests := []struct {
		name             string
		artifactArg      string
		artifactDir      string
		path             string
		content          string
		wantError        bool
		wantErrorContain string
		wantContent      string
		wantInArtifact   bool
		wantRecorded     bool
	}{
		{
			name:           "artifact true with valid dir writes to artifact",
			artifactArg:    "true",
			artifactDir:    "",
			path:           "test.txt",
			content:        "hello artifact",
			wantError:      false,
			wantContent:    "wrote 14 bytes to test.txt (artifact)",
			wantInArtifact: true,
			wantRecorded:   true,
		},
		{
			name:             "artifact true with no artifact dir errors",
			artifactArg:      "true",
			artifactDir:      "",
			path:             "test.txt",
			content:          "hello",
			wantError:        true,
			wantErrorContain: "artifact directory not configured for this agent",
			wantInArtifact:   false,
			wantRecorded:     false,
		},
		{
			name:             "artifact true with path traversal rejected",
			artifactArg:      "true",
			artifactDir:      "artifact",
			path:             "../escape.txt",
			content:          "bad",
			wantError:        true,
			wantErrorContain: "path escapes artifact directory",
			wantInArtifact:   false,
			wantRecorded:     false,
		},
		{
			name:           "artifact false writes to workdir",
			artifactArg:    "false",
			artifactDir:    "artifact",
			path:           "workdir.txt",
			content:        "in workdir",
			wantError:      false,
			wantContent:    "wrote 10 bytes to workdir.txt",
			wantInArtifact: false,
			wantRecorded:   false,
		},
		{
			name:           "artifact absent writes to workdir",
			artifactArg:    "",
			artifactDir:    "artifact",
			path:           "nowhere.txt",
			content:        "in workdir",
			wantError:      false,
			wantContent:    "wrote 10 bytes to nowhere.txt",
			wantInArtifact: false,
			wantRecorded:   false,
		},
		{
			name:           "artifact TRUE uppercase treated as true",
			artifactArg:    "TRUE",
			artifactDir:    "",
			path:           "upper.txt",
			content:        "uppercase",
			wantError:      false,
			wantContent:    "wrote 9 bytes to upper.txt (artifact)",
			wantInArtifact: true,
			wantRecorded:   true,
		},
		{
			name:             "artifact true with empty path errors",
			artifactArg:      "true",
			artifactDir:      "artifact",
			path:             "",
			content:          "content",
			wantError:        true,
			wantErrorContain: "path is required",
			wantInArtifact:   false,
			wantRecorded:     false,
		},
		{
			name:             "artifact true with absolute path rejected",
			artifactArg:      "true",
			artifactDir:      "artifact",
			path:             "/tmp/absolute.txt",
			content:          "bad",
			wantError:        true,
			wantErrorContain: "absolute paths are not allowed",
			wantInArtifact:   false,
			wantRecorded:     false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tmpdir := t.TempDir()
			artifactDir := tt.artifactDir
			if artifactDir == "" && (tt.artifactArg == "true" || tt.artifactArg == "TRUE") && !tt.wantError {
				// For successful artifact tests, create an artifact dir
				artifactDir = t.TempDir()
			} else if artifactDir == "artifact" {
				// For error tests that still need an artifact dir set
				artifactDir = t.TempDir()
			}

			tracker := artifact.NewTracker()

			args := map[string]string{
				"path":    tt.path,
				"content": tt.content,
			}
			if tt.artifactArg != "" {
				args["artifact"] = tt.artifactArg
			}

			entry := writeFileEntry()
			result := entry.Execute(context.Background(), provider.ToolCall{
				ID:        "wf-artifact",
				Name:      "write_file",
				Arguments: args,
			}, ExecContext{
				Workdir:         tmpdir,
				ArtifactDir:     artifactDir,
				ArtifactTracker: tracker,
			})

			if tt.wantError {
				if !result.IsError {
					t.Errorf("expected error, got success with content: %s", result.Content)
					return
				}
				if !strings.Contains(result.Content, tt.wantErrorContain) {
					t.Errorf("error content %q should contain %q", result.Content, tt.wantErrorContain)
				}
				return
			}

			if result.IsError {
				t.Fatalf("unexpected error: %s", result.Content)
			}

			if result.Content != tt.wantContent {
				t.Errorf("Content: got %q, want %q", result.Content, tt.wantContent)
			}

			// Verify file location
			if tt.wantInArtifact {
				data, err := os.ReadFile(filepath.Join(artifactDir, tt.path))
				if err != nil {
					t.Errorf("file not found in artifact dir: %v", err)
				} else if string(data) != tt.content {
					t.Errorf("artifact file content: got %q, want %q", string(data), tt.content)
				}

				// Verify NOT in workdir
				if _, err := os.Stat(filepath.Join(tmpdir, tt.path)); err == nil {
					t.Error("file should not exist in workdir when artifact=true")
				}
			} else {
				// Verify in workdir
				data, err := os.ReadFile(filepath.Join(tmpdir, tt.path))
				if err != nil {
					t.Errorf("file not found in workdir: %v", err)
				} else if string(data) != tt.content {
					t.Errorf("workdir file content: got %q, want %q", string(data), tt.content)
				}
			}

			// Verify tracker
			if tt.wantRecorded {
				entries := tracker.Entries()
				if len(entries) != 1 {
					t.Errorf("expected 1 tracker entry, got %d", len(entries))
				} else {
					if entries[0].Path != tt.path {
						t.Errorf("tracker path: got %q, want %q", entries[0].Path, tt.path)
					}
					if entries[0].Size != int64(len(tt.content)) {
						t.Errorf("tracker size: got %d, want %d", entries[0].Size, len(tt.content))
					}
				}
			} else {
				entries := tracker.Entries()
				if len(entries) != 0 {
					t.Errorf("expected 0 tracker entries, got %d", len(entries))
				}
			}
		})
	}
}

// TestWriteFile_Artifact_FinalSymlinkEscapeRejected pins that a pre-existing
// symlink at the final file path is rejected when it points outside the
// artifact dir, and the external target is left untouched.
func TestWriteFile_Artifact_FinalSymlinkEscapeRejected(t *testing.T) {
	tmpdir := t.TempDir()
	artifactDir := t.TempDir()
	outsideDir := t.TempDir()

	outsideFile := filepath.Join(outsideDir, "target.txt")
	if err := os.WriteFile(outsideFile, []byte("external"), 0o644); err != nil {
		t.Fatal(err)
	}
	// Pre-existing symlink at the final component: artifactDir/link.txt -> outsideDir/target.txt
	if err := os.Symlink(outsideFile, filepath.Join(artifactDir, "link.txt")); err != nil {
		t.Fatal(err)
	}

	tracker := artifact.NewTracker()
	entry := writeFileEntry()
	result := entry.Execute(context.Background(), provider.ToolCall{
		ID:        "wf-symlink-final",
		Name:      "write_file",
		Arguments: map[string]string{"path": "link.txt", "content": "new content", "artifact": "true"},
	}, ExecContext{
		Workdir:         tmpdir,
		ArtifactDir:     artifactDir,
		ArtifactTracker: tracker,
	})

	if !result.IsError {
		t.Fatalf("expected error for final symlink escaping the artifact dir, got success: %s", result.Content)
	}
	if !strings.Contains(result.Content, "path escapes artifact directory") {
		t.Errorf("Content %q should contain 'path escapes artifact directory'", result.Content)
	}

	// The external target must be untouched.
	data, err := os.ReadFile(outsideFile)
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != "external" {
		t.Errorf("external target content: got %q, want %q (symlink at final component must not be written through)", string(data), "external")
	}
	if len(tracker.Entries()) != 0 {
		t.Errorf("expected 0 tracker entries, got %d", len(tracker.Entries()))
	}
}

// TestWriteFile_Artifact_SymlinkedDirEscapeRejected pins that a pre-existing
// symlinked subdirectory pointing outside the artifact dir is rejected without
// creating nested directories outside the root: containment is checked before
// any directory creation.
func TestWriteFile_Artifact_SymlinkedDirEscapeRejected(t *testing.T) {
	tmpdir := t.TempDir()
	artifactDir := t.TempDir()
	outsideDir := t.TempDir()

	// Pre-existing symlinked subdirectory: artifactDir/linkdir -> outsideDir
	if err := os.Symlink(outsideDir, filepath.Join(artifactDir, "linkdir")); err != nil {
		t.Fatal(err)
	}

	tracker := artifact.NewTracker()
	entry := writeFileEntry()
	result := entry.Execute(context.Background(), provider.ToolCall{
		ID:        "wf-symlink-dir",
		Name:      "write_file",
		Arguments: map[string]string{"path": "linkdir/nested/deep.txt", "content": "bad", "artifact": "true"},
	}, ExecContext{
		Workdir:         tmpdir,
		ArtifactDir:     artifactDir,
		ArtifactTracker: tracker,
	})

	if !result.IsError {
		t.Fatalf("expected error for symlinked dir escaping the artifact dir, got success: %s", result.Content)
	}
	if !strings.Contains(result.Content, "path escapes artifact directory") {
		t.Errorf("Content %q should contain 'path escapes artifact directory'", result.Content)
	}

	// No nested directories may have been created outside the root.
	if _, err := os.Stat(filepath.Join(outsideDir, "nested")); err == nil {
		t.Error("nested directory was created outside the artifact dir via the symlink before containment was checked")
	}
	if _, err := os.Stat(filepath.Join(artifactDir, "linkdir", "nested")); err == nil {
		t.Error("nested directory should not exist")
	}
	if len(tracker.Entries()) != 0 {
		t.Errorf("expected 0 tracker entries, got %d", len(tracker.Entries()))
	}
}

// TestWriteFile_CreatesMissingWorkdir pins that a write into a configured
// workdir that does not exist yet creates the workdir (with any missing
// parents) and writes the file, instead of failing the symlink-resolution
// step on the missing base.
func TestWriteFile_CreatesMissingWorkdir(t *testing.T) {
	tmpdir := t.TempDir()
	workdir := filepath.Join(tmpdir, "missing", "workdir")

	entry := writeFileEntry()
	result := entry.Execute(context.Background(), provider.ToolCall{
		ID:        "wf-missing-wd",
		Name:      "write_file",
		Arguments: map[string]string{"path": "note.txt", "content": "created"},
	}, ExecContext{Workdir: workdir})

	if result.IsError {
		t.Fatalf("unexpected error writing into a missing workdir: %s", result.Content)
	}
	data, err := os.ReadFile(filepath.Join(workdir, "note.txt"))
	if err != nil {
		t.Fatalf("failed to read written file: %v", err)
	}
	if string(data) != "created" {
		t.Errorf("file content: got %q, want %q", string(data), "created")
	}
}

// TestWriteFile_RelativeWorkdirSymlinks checks that a relative workdir compares
// symlink targets in absolute form: absolute symlinks into the workdir are
// allowed, and absolute symlinks out of it are still rejected.
func TestWriteFile_RelativeWorkdirSymlinks(t *testing.T) {
	tests := []struct {
		name    string
		setup   func(t *testing.T, absWork, outside string)
		path    string
		wantErr bool
		check   string // file (relative to absWork or outside) that must hold "data"
		outside bool
	}{
		{
			name: "final symlink to absolute target inside workdir",
			setup: func(t *testing.T, absWork, _ string) {
				target := filepath.Join(absWork, "target.txt")
				if err := os.WriteFile(target, []byte("old"), 0o644); err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink(target, filepath.Join(absWork, "link.txt")); err != nil {
					t.Fatal(err)
				}
			},
			path:  "link.txt",
			check: "target.txt",
		},
		{
			name: "ancestor symlink to absolute directory inside workdir",
			setup: func(t *testing.T, absWork, _ string) {
				real := filepath.Join(absWork, "real")
				if err := os.Mkdir(real, 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink(real, filepath.Join(absWork, "alias")); err != nil {
					t.Fatal(err)
				}
			},
			path:  "alias/out.txt",
			check: "real/out.txt",
		},
		{
			name: "final symlink to absolute target outside workdir",
			setup: func(t *testing.T, absWork, outside string) {
				target := filepath.Join(outside, "escape.txt")
				if err := os.WriteFile(target, []byte("old"), 0o644); err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink(target, filepath.Join(absWork, "link.txt")); err != nil {
					t.Fatal(err)
				}
			},
			path:    "link.txt",
			wantErr: true,
			check:   "escape.txt",
			outside: true,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			outside := t.TempDir()
			t.Chdir(root)
			if err := os.Mkdir("work", 0o755); err != nil {
				t.Fatal(err)
			}
			absWork := filepath.Join(root, "work")
			tc.setup(t, absWork, outside)

			result := writeFileEntry().Execute(context.Background(), provider.ToolCall{
				ID:        "wf-rel",
				Name:      "write_file",
				Arguments: map[string]string{"path": tc.path, "content": "data"},
			}, ExecContext{Workdir: "work"})

			checkPath := filepath.Join(absWork, tc.check)
			if tc.outside {
				checkPath = filepath.Join(outside, tc.check)
			}
			if tc.wantErr {
				if !result.IsError || !strings.Contains(result.Content, "path escapes workdir") {
					t.Fatalf("result = %+v, want path escapes workdir error", result)
				}
				if got, _ := os.ReadFile(checkPath); string(got) != "old" {
					t.Fatalf("file outside the workdir was changed: %q", got)
				}
				return
			}
			if result.IsError {
				t.Fatalf("unexpected error: %s", result.Content)
			}
			got, err := os.ReadFile(checkPath)
			if err != nil {
				t.Fatalf("read %s: %v", checkPath, err)
			}
			if string(got) != "data" {
				t.Fatalf("content = %q, want %q", got, "data")
			}
		})
	}
}

// TestWriteFile_SymlinkToMissingTarget pins that a final-component symlink
// whose target does not exist yet is written through when the target would be
// created inside the root, and rejected when it would land outside, including
// through a chain whose middle link dangles out of the root.
func TestWriteFile_SymlinkToMissingTarget(t *testing.T) {
	tests := []struct {
		name     string
		artifact bool
		// link returns the symlink's target, given the root and an outside dir.
		link func(t *testing.T, root, outside string) string
		// want is the file that must hold "data" (accepted) or must not exist
		// (rejected), given the root and outside dir.
		want    func(root, outside string) string
		wantErr string
	}{
		{
			name: "relative target inside workdir",
			link: func(*testing.T, string, string) string { return "target.txt" },
			want: func(root, _ string) string { return filepath.Join(root, "target.txt") },
		},
		{
			name: "absolute target inside workdir",
			link: func(_ *testing.T, root, _ string) string { return filepath.Join(root, "sub", "target.txt") },
			want: func(root, _ string) string { return filepath.Join(root, "sub", "target.txt") },
		},
		{
			name:     "relative target inside artifact dir",
			artifact: true,
			link:     func(*testing.T, string, string) string { return "target.txt" },
			want:     func(root, _ string) string { return filepath.Join(root, "target.txt") },
		},
		{
			name:    "missing target outside workdir",
			link:    func(_ *testing.T, _, outside string) string { return filepath.Join(outside, "escape.txt") },
			want:    func(_, outside string) string { return filepath.Join(outside, "escape.txt") },
			wantErr: "path escapes workdir",
		},
		{
			name: "chain through a dangling link outside workdir",
			link: func(t *testing.T, root, outside string) string {
				if err := os.Symlink(filepath.Join(outside, "escape.txt"), filepath.Join(root, "hop")); err != nil {
					t.Fatal(err)
				}
				return "hop"
			},
			want:    func(_, outside string) string { return filepath.Join(outside, "escape.txt") },
			wantErr: "path escapes workdir",
		},
		{
			name:     "missing target outside artifact dir",
			artifact: true,
			link:     func(_ *testing.T, _, outside string) string { return filepath.Join(outside, "escape.txt") },
			want:     func(_, outside string) string { return filepath.Join(outside, "escape.txt") },
			wantErr:  "path escapes artifact directory",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			workdir, artifactDir, outside := t.TempDir(), t.TempDir(), t.TempDir()
			root := workdir
			if tc.artifact {
				root = artifactDir
			}
			if err := os.Mkdir(filepath.Join(root, "sub"), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(tc.link(t, root, outside), filepath.Join(root, "link.txt")); err != nil {
				t.Fatal(err)
			}

			result := writeFileEntry().Execute(context.Background(), provider.ToolCall{
				ID:        "wf-dangling",
				Name:      "write_file",
				Arguments: map[string]string{"path": "link.txt", "content": "data", "artifact": fmt.Sprint(tc.artifact)},
			}, ExecContext{Workdir: workdir, ArtifactDir: artifactDir, ArtifactTracker: artifact.NewTracker()})

			want := tc.want(root, outside)
			if tc.wantErr != "" {
				if !result.IsError || !strings.Contains(result.Content, tc.wantErr) {
					t.Fatalf("result = %+v, want %q", result, tc.wantErr)
				}
				if _, err := os.Lstat(want); !os.IsNotExist(err) {
					t.Fatalf("a file was created outside the root at %s (Lstat err %v)", want, err)
				}
				return
			}
			if result.IsError {
				t.Fatalf("unexpected error: %s", result.Content)
			}
			if got, err := os.ReadFile(want); err != nil || string(got) != "data" {
				t.Fatalf("target %s = %q (err %v), want %q", want, got, err, "data")
			}
		})
	}
}

// TestWriteFile_SymlinkDotDotResolvesPhysically pins that ".." inside a
// symlink's target applies to the directory the OS actually reaches, not to
// the link text: a ".." after a symlinked directory, or a relative link reached
// through a directory alias, must be judged by where os.WriteFile writes.
func TestWriteFile_SymlinkDotDotResolvesPhysically(t *testing.T) {
	tests := []struct {
		name string
		// setup builds links under root and returns the write_file path.
		setup func(t *testing.T, root, outside string)
		path  string
		// want is where the OS would write; it must hold "data" when accepted
		// and must not exist when rejected.
		want    func(root, outside string) string
		wantErr bool
	}{
		{
			name: "dot-dot after a symlinked directory pointing outside",
			setup: func(t *testing.T, root, outside string) {
				mustMkdir(t, filepath.Join(outside, "sub"))
				mustSymlink(t, filepath.Join(outside, "sub"), filepath.Join(root, "pivot"))
				mustSymlink(t, "pivot/../victim", filepath.Join(root, "x"))
			},
			path:    "x",
			want:    func(_, outside string) string { return filepath.Join(outside, "victim") },
			wantErr: true,
		},
		{
			name: "relative link reached through a directory alias",
			setup: func(t *testing.T, root, _ string) {
				mustSymlink(t, root, filepath.Join(root, "alias"))
				mustSymlink(t, "../outside/victim", filepath.Join(root, "link"))
			},
			path:    "alias/link",
			want:    func(_, outside string) string { return filepath.Join(outside, "victim") },
			wantErr: true,
		},
		{
			name: "dot-dot after a symlinked directory staying inside",
			setup: func(t *testing.T, root, _ string) {
				mustMkdir(t, filepath.Join(root, "real", "sub"))
				mustSymlink(t, filepath.Join(root, "real", "sub"), filepath.Join(root, "pivot"))
				mustSymlink(t, "pivot/../victim", filepath.Join(root, "x"))
			},
			path: "x",
			want: func(root, _ string) string { return filepath.Join(root, "real", "victim") },
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			base := t.TempDir()
			root, outside := filepath.Join(base, "root"), filepath.Join(base, "outside")
			mustMkdir(t, root)
			mustMkdir(t, outside)
			tc.setup(t, root, outside)

			result := writeFileEntry().Execute(context.Background(), provider.ToolCall{
				ID:        "wf-dotdot",
				Name:      "write_file",
				Arguments: map[string]string{"path": tc.path, "content": "data"},
			}, ExecContext{Workdir: root})

			want := tc.want(root, outside)
			if tc.wantErr {
				if !result.IsError || !strings.Contains(result.Content, "path escapes workdir") {
					t.Fatalf("result = %+v, want path escapes workdir", result)
				}
				if _, err := os.Lstat(want); !os.IsNotExist(err) {
					t.Fatalf("a file was written outside the workdir at %s (Lstat err %v)", want, err)
				}
				return
			}
			if result.IsError {
				t.Fatalf("unexpected error: %s", result.Content)
			}
			if got, err := os.ReadFile(want); err != nil || string(got) != "data" {
				t.Fatalf("target %s = %q (err %v), want %q", want, got, err, "data")
			}
		})
	}
}

func mustMkdir(t *testing.T, path string) {
	t.Helper()
	if err := os.MkdirAll(path, 0o755); err != nil {
		t.Fatal(err)
	}
}

func mustSymlink(t *testing.T, target, link string) {
	t.Helper()
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
}

// TestWriteFile_SymlinkLoopRejected pins that a final-component symlink loop
// ends in an error instead of walking forever.
func TestWriteFile_SymlinkLoopRejected(t *testing.T) {
	root := t.TempDir()
	mustSymlink(t, "b", filepath.Join(root, "a"))
	mustSymlink(t, "a", filepath.Join(root, "b"))

	result := writeFileEntry().Execute(context.Background(), provider.ToolCall{
		ID:        "wf-loop",
		Name:      "write_file",
		Arguments: map[string]string{"path": "a", "content": "data"},
	}, ExecContext{Workdir: root})
	if !result.IsError || !strings.Contains(result.Content, "too many levels of symbolic links") {
		t.Fatalf("result = %+v, want a symlink loop error", result)
	}
}
