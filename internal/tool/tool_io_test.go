package tool

import (
	"context"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/jrswab/axe/internal/provider"
)

// The tests in this file cover milestone 005 tool I/O safety: read_file
// offset/limit overflow, model-visible output caps, the 10 MiB read_file disk
// cap, and the O_NOFOLLOW + real-path re-verify file-open path.

func TestReadFile_HugeLimitClampsToEnd(t *testing.T) {
	tmpdir := t.TempDir()
	if err := os.WriteFile(filepath.Join(tmpdir, "f.txt"), []byte("a\nb\nc\nd\ne\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	tests := []struct {
		name    string
		offset  string
		limit   string
		want    string
		wantErr string
	}{
		{
			name:   "offset 2 with MaxInt64 limit clamps to end",
			offset: "2",
			limit:  strconv.FormatInt(math.MaxInt64, 10),
			want:   "2: b\n3: c\n4: d\n5: e",
		},
		{
			name:   "offset 1 with MaxInt64 limit returns all lines",
			offset: "1",
			limit:  strconv.FormatInt(math.MaxInt64, 10),
			want:   "1: a\n2: b\n3: c\n4: d\n5: e",
		},
		{
			name:   "last line with MaxInt64 limit",
			offset: "5",
			limit:  strconv.FormatInt(math.MaxInt64, 10),
			want:   "5: e",
		},
		{
			name:   "limit one selects a single line",
			offset: "2",
			limit:  "1",
			want:   "2: b",
		},
		{
			name:    "zero limit rejected",
			offset:  "1",
			limit:   "0",
			wantErr: "limit must be >= 1",
		},
		{
			name:    "negative limit rejected",
			offset:  "1",
			limit:   "-1",
			wantErr: "limit must be >= 1",
		},
		{
			name:    "zero offset rejected",
			offset:  "0",
			limit:   "1",
			wantErr: "offset must be >= 1",
		},
		{
			name:    "negative offset rejected",
			offset:  "-3",
			limit:   "1",
			wantErr: "offset must be >= 1",
		},
		{
			name:    "offset beyond EOF rejected",
			offset:  "6",
			limit:   strconv.FormatInt(math.MaxInt64, 10),
			wantErr: "offset 6 exceeds file length of 5 lines",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := readFileEntry().Execute(context.Background(), provider.ToolCall{
				ID:        "rf-overflow",
				Name:      "read_file",
				Arguments: map[string]string{"path": "f.txt", "offset": tt.offset, "limit": tt.limit},
			}, ExecContext{Workdir: tmpdir})

			if tt.wantErr != "" {
				if !result.IsError || !strings.Contains(result.Content, tt.wantErr) {
					t.Fatalf("result = %+v, want error containing %q", result, tt.wantErr)
				}
				return
			}
			if result.IsError {
				t.Fatalf("unexpected error: %s", result.Content)
			}
			if result.Content != tt.want {
				t.Errorf("Content:\ngot  %q\nwant %q", result.Content, tt.want)
			}
		})
	}
}

func TestReadFile_HugeLimitSingleLineFile(t *testing.T) {
	tmpdir := t.TempDir()
	if err := os.WriteFile(filepath.Join(tmpdir, "one.txt"), []byte("only\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	result := readFileEntry().Execute(context.Background(), provider.ToolCall{
		ID:        "rf-one",
		Name:      "read_file",
		Arguments: map[string]string{"path": "one.txt", "offset": "1", "limit": strconv.FormatInt(math.MaxInt64, 10)},
	}, ExecContext{Workdir: tmpdir})
	if result.IsError {
		t.Fatalf("unexpected error: %s", result.Content)
	}
	if result.Content != "1: only" {
		t.Errorf("Content = %q, want %q", result.Content, "1: only")
	}
}

func TestReadFile_ModelOutputCap(t *testing.T) {
	const maxOutput = 100 * 1024
	const marker = "\n... [output truncated, exceeded 100KB]"

	tests := []struct {
		name          string
		lineLen       int
		wantTruncated bool
	}{
		{
			name:          "output exactly at cap is not truncated",
			lineLen:       maxOutput - len("1: "),
			wantTruncated: false,
		},
		{
			name:          "output one byte over cap is truncated",
			lineLen:       maxOutput - len("1: ") + 1,
			wantTruncated: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tmpdir := t.TempDir()
			line := strings.Repeat("a", tt.lineLen)
			if err := os.WriteFile(filepath.Join(tmpdir, "big.txt"), []byte(line+"\n"), 0o644); err != nil {
				t.Fatal(err)
			}
			result := readFileEntry().Execute(context.Background(), provider.ToolCall{
				ID:        "rf-cap",
				Name:      "read_file",
				Arguments: map[string]string{"path": "big.txt"},
			}, ExecContext{Workdir: tmpdir})
			if result.IsError {
				t.Fatalf("unexpected error: %s", result.Content)
			}
			if len(result.Content) > maxOutput {
				t.Errorf("model-visible output = %d bytes, want <= %d", len(result.Content), maxOutput)
			}
			gotTruncated := strings.HasSuffix(result.Content, marker)
			if gotTruncated != tt.wantTruncated {
				t.Errorf("truncated = %v, want %v (len=%d)", gotTruncated, tt.wantTruncated, len(result.Content))
			}
			if !utf8.ValidString(result.Content) {
				t.Error("output is not valid UTF-8")
			}
			if tt.wantTruncated && len(result.Content) != maxOutput {
				t.Errorf("truncated output len = %d, want %d", len(result.Content), maxOutput)
			}
		})
	}
}

func TestReadFile_ModelOutputCapManyLines(t *testing.T) {
	tmpdir := t.TempDir()
	var b strings.Builder
	for i := 0; i < 5000; i++ {
		fmt.Fprintf(&b, "%s\n", strings.Repeat("x", 40))
	}
	if err := os.WriteFile(filepath.Join(tmpdir, "many.txt"), []byte(b.String()), 0o644); err != nil {
		t.Fatal(err)
	}
	result := readFileEntry().Execute(context.Background(), provider.ToolCall{
		ID:        "rf-many",
		Name:      "read_file",
		Arguments: map[string]string{"path": "many.txt", "limit": "5000"},
	}, ExecContext{Workdir: tmpdir})
	if result.IsError {
		t.Fatalf("unexpected error: %s", result.Content)
	}
	if len(result.Content) > 100*1024 {
		t.Errorf("output = %d bytes, want <= 102400", len(result.Content))
	}
	if !strings.HasSuffix(result.Content, "\n... [output truncated, exceeded 100KB]") {
		t.Errorf("missing truncation marker: %q", result.Content[len(result.Content)-60:])
	}
	if !utf8.ValidString(result.Content) {
		t.Error("output is not valid UTF-8")
	}
}

func TestReadFile_DiskReadCap(t *testing.T) {
	const maxRead = 10 * 1024 * 1024
	// 1024 bytes per line * 10240 lines = exactly 10 MiB.
	content := strings.Repeat(strings.Repeat("a", 1023)+"\n", maxRead/1024)
	if len(content) != maxRead {
		t.Fatalf("fixture is %d bytes, want %d", len(content), maxRead)
	}

	t.Run("exactly 10 MiB is readable", func(t *testing.T) {
		tmpdir := t.TempDir()
		if err := os.WriteFile(filepath.Join(tmpdir, "exact.txt"), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
		result := readFileEntry().Execute(context.Background(), provider.ToolCall{
			ID:        "rf-10m",
			Name:      "read_file",
			Arguments: map[string]string{"path": "exact.txt", "limit": "1"},
		}, ExecContext{Workdir: tmpdir})
		if result.IsError {
			t.Fatalf("unexpected error: %s", result.Content)
		}
		if !strings.HasPrefix(result.Content, "1: aaa") {
			t.Errorf("unexpected content prefix: %q", result.Content[:20])
		}
	})

	t.Run("over 10 MiB returns clear error", func(t *testing.T) {
		tmpdir := t.TempDir()
		if err := os.WriteFile(filepath.Join(tmpdir, "over.txt"), []byte(content+"x"), 0o644); err != nil {
			t.Fatal(err)
		}
		result := readFileEntry().Execute(context.Background(), provider.ToolCall{
			ID:        "rf-over",
			Name:      "read_file",
			Arguments: map[string]string{"path": "over.txt"},
		}, ExecContext{Workdir: tmpdir})
		if !result.IsError {
			t.Fatalf("expected error for file over 10 MiB, got len=%d", len(result.Content))
		}
		if !strings.Contains(result.Content, "10 MiB") {
			t.Errorf("error %q should mention the 10 MiB limit", result.Content)
		}
	})
}

func TestReadFile_SymlinkedDirWithinWorkdir(t *testing.T) {
	root := t.TempDir()
	if err := os.Mkdir(filepath.Join(root, "real"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "real", "f.txt"), []byte("hello\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("real", filepath.Join(root, "alias")); err != nil {
		t.Fatal(err)
	}

	result := readFileEntry().Execute(context.Background(), provider.ToolCall{
		ID:        "rf-alias",
		Name:      "read_file",
		Arguments: map[string]string{"path": "alias/f.txt"},
	}, ExecContext{Workdir: root})
	if result.IsError {
		t.Fatalf("unexpected error: %s", result.Content)
	}
	if result.Content != "1: hello" {
		t.Errorf("Content = %q, want %q", result.Content, "1: hello")
	}
}

func TestEditFile_SymlinkedDirWithinWorkdir(t *testing.T) {
	root := t.TempDir()
	if err := os.Mkdir(filepath.Join(root, "real"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "real", "f.txt"), []byte("old text\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("real", filepath.Join(root, "alias")); err != nil {
		t.Fatal(err)
	}

	result := editFileEntry().Execute(context.Background(), provider.ToolCall{
		ID:        "ef-alias",
		Name:      "edit_file",
		Arguments: map[string]string{"path": "alias/f.txt", "old_string": "old", "new_string": "new"},
	}, ExecContext{Workdir: root})
	if result.IsError {
		t.Fatalf("unexpected error: %s", result.Content)
	}
	got, err := os.ReadFile(filepath.Join(root, "real", "f.txt"))
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "new text\n" {
		t.Errorf("file content = %q, want %q", got, "new text\n")
	}
}

func TestListDirectory_OutputCap(t *testing.T) {
	const maxOutput = 100 * 1024
	const marker = "\n... [output truncated, exceeded 100KB]"

	tests := []struct {
		name          string
		entries       int
		wantTruncated bool
	}{
		{
			// 400 entries * 255 chars + 399 newlines = 102399 = cap - 1.
			name:          "output one byte under cap is not truncated",
			entries:       400,
			wantTruncated: false,
		},
		{
			name:          "output over cap is truncated",
			entries:       401,
			wantTruncated: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tmpdir := t.TempDir()
			for i := 0; i < tt.entries; i++ {
				name := fmt.Sprintf("%03d%s", i, strings.Repeat("x", 252))
				if err := os.WriteFile(filepath.Join(tmpdir, name), nil, 0o644); err != nil {
					t.Fatal(err)
				}
			}
			result := listDirectoryEntry().Execute(context.Background(), provider.ToolCall{
				ID:        "ld-cap",
				Name:      "list_directory",
				Arguments: map[string]string{"path": "."},
			}, ExecContext{Workdir: tmpdir})
			if result.IsError {
				t.Fatalf("unexpected error: %s", result.Content)
			}
			if len(result.Content) > maxOutput {
				t.Errorf("output = %d bytes, want <= %d", len(result.Content), maxOutput)
			}
			gotTruncated := strings.HasSuffix(result.Content, marker)
			if gotTruncated != tt.wantTruncated {
				t.Errorf("truncated = %v, want %v (len=%d)", gotTruncated, tt.wantTruncated, len(result.Content))
			}
			if tt.wantTruncated && len(result.Content) != maxOutput {
				t.Errorf("truncated output len = %d, want %d", len(result.Content), maxOutput)
			}
			if !utf8.ValidString(result.Content) {
				t.Error("output is not valid UTF-8")
			}
		})
	}
}
