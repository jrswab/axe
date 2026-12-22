package tool

import (
	"context"
	"errors"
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

// TestReadFile_BoundedReadCap covers readBounded, the post-Stat bounded read
// (read_file.go's LimitReader max+1 + length check). The executor's Stat
// check catches an on-disk file over the cap first, so the length check —
// which guards a file that grew after Stat, or a filesystem reporting a
// stale size — is only reachable at the readBounded seam with a reader that
// yields more bytes than Stat reported. That is the deterministic seam test.
func TestReadFile_BoundedReadCap(t *testing.T) {
	t.Run("exactly 10 MiB accepted", func(t *testing.T) {
		content, err := readBounded(strings.NewReader(strings.Repeat("a", maxReadFileDiskBytes)))
		if err != nil {
			t.Fatalf("readBounded() error = %v, want nil at exactly the cap", err)
		}
		if len(content) != maxReadFileDiskBytes {
			t.Errorf("read %d bytes, want %d", len(content), maxReadFileDiskBytes)
		}
	})

	t.Run("one byte over 10 MiB rejected", func(t *testing.T) {
		_, err := readBounded(strings.NewReader(strings.Repeat("a", maxReadFileDiskBytes+1)))
		if err == nil {
			t.Fatal("readBounded() succeeded past the cap, want an error")
		}
		if !errors.Is(err, errReadFileDiskCap) || !strings.Contains(err.Error(), "10 MiB") {
			t.Errorf("error = %v, want errReadFileDiskCap mentioning the 10 MiB limit", err)
		}
	})
}

// TestReadFile_OverflowSweep sweeps the remaining integer edge cases of
// offset/limit parsing and selection: MaxInt64 offsets, MaxInt64+1 strings
// (Atoi out of range), and huge limits on an empty file. None may panic; the
// process must survive every input.
func TestReadFile_OverflowSweep(t *testing.T) {
	tmpdir := t.TempDir()
	if err := os.WriteFile(filepath.Join(tmpdir, "f.txt"), []byte("a\nb\nc\nd\ne\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(tmpdir, "empty.txt"), nil, 0o644); err != nil {
		t.Fatal(err)
	}

	maxInt := strconv.FormatInt(math.MaxInt64, 10)
	outOfRange := "9223372036854775808" // MaxInt64 + 1: Atoi out of range

	tests := []struct {
		name    string
		path    string
		offset  string
		limit   string
		want    string
		wantErr string
	}{
		{
			name:    "offset MaxInt64 rejected",
			path:    "f.txt",
			offset:  maxInt,
			wantErr: "offset 9223372036854775807 exceeds file length of 5 lines",
		},
		{
			name:    "offset and limit MaxInt64 rejected",
			path:    "f.txt",
			offset:  maxInt,
			limit:   maxInt,
			wantErr: "offset 9223372036854775807 exceeds file length of 5 lines",
		},
		{
			name:   "limit MaxInt64 clamps to end",
			path:   "f.txt",
			offset: "1",
			limit:  maxInt,
			want:   "1: a\n2: b\n3: c\n4: d\n5: e",
		},
		{
			name:   "empty file with MaxInt64 limit",
			path:   "empty.txt",
			offset: "1",
			limit:  maxInt,
			want:   "",
		},
		{
			name:    "empty file with MaxInt64 offset",
			path:    "empty.txt",
			offset:  maxInt,
			limit:   maxInt,
			wantErr: "offset 9223372036854775807 exceeds file length of 0 lines",
		},
		{
			name:    "limit Atoi out of range",
			path:    "f.txt",
			offset:  "1",
			limit:   outOfRange,
			wantErr: `invalid limit "9223372036854775808"`,
		},
		{
			name:    "offset Atoi out of range",
			path:    "f.txt",
			offset:  outOfRange,
			limit:   "1",
			wantErr: `invalid offset "9223372036854775808"`,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := readFileEntry().Execute(context.Background(), provider.ToolCall{
				ID:        "rf-sweep",
				Name:      "read_file",
				Arguments: map[string]string{"path": tt.path, "offset": tt.offset, "limit": tt.limit},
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

// TestReadFile_ExactAtCapContent pins the exact at-cap boundary: a result of
// exactly 102400 bytes is returned byte-for-byte, with no truncation marker.
func TestReadFile_ExactAtCapContent(t *testing.T) {
	const maxOutput = 100 * 1024
	const marker = "\n... [output truncated, exceeded 100KB]"

	line := strings.Repeat("a", maxOutput-len("1: "))
	want := "1: " + line
	if len(want) != maxOutput {
		t.Fatalf("fixture is %d bytes, want %d", len(want), maxOutput)
	}

	tmpdir := t.TempDir()
	if err := os.WriteFile(filepath.Join(tmpdir, "exact.txt"), []byte(line+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	result := readFileEntry().Execute(context.Background(), provider.ToolCall{
		ID:        "rf-exact",
		Name:      "read_file",
		Arguments: map[string]string{"path": "exact.txt"},
	}, ExecContext{Workdir: tmpdir})
	if result.IsError {
		t.Fatalf("unexpected error: %s", result.Content)
	}
	if result.Content != want {
		t.Errorf("content len = %d, want exactly %d and byte-identical", len(result.Content), maxOutput)
	}
	if strings.HasSuffix(result.Content, marker) {
		t.Error("exact-at-cap output should not carry a truncation marker")
	}
}

// TestReadFile_ModelOutputCap_MultibyteRuneBoundary uses a single line of
// 4-byte emoji one byte over the cap: the cap fill and the final truncation
// both cut inside an emoji, so without the rune-boundary backup the result
// would be invalid UTF-8.
func TestReadFile_ModelOutputCap_MultibyteRuneBoundary(t *testing.T) {
	const maxOutput = 100 * 1024
	const marker = "\n... [output truncated, exceeded 100KB]"

	// Fixture sanity: a naive byte cut at the final truncation point lands
	// mid-rune (the "1: " prefix shifts the 4-byte alignment), so this
	// fixture genuinely exercises the rune-boundary logic.
	line := strings.Repeat("🙂", (maxOutput-len("1: "))/4+1)
	naive := "1: " + line
	if utf8.ValidString(naive[:maxOutput-len(marker)]) {
		t.Fatalf("fixture does not exercise the rune boundary: naive cut at %d is valid", maxOutput-len(marker))
	}

	tmpdir := t.TempDir()
	if err := os.WriteFile(filepath.Join(tmpdir, "emoji.txt"), []byte(line+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	result := readFileEntry().Execute(context.Background(), provider.ToolCall{
		ID:        "rf-emoji",
		Name:      "read_file",
		Arguments: map[string]string{"path": "emoji.txt"},
	}, ExecContext{Workdir: tmpdir})
	if result.IsError {
		t.Fatalf("unexpected error: %s", result.Content)
	}
	if len(result.Content) > maxOutput {
		t.Errorf("output = %d bytes, want <= %d", len(result.Content), maxOutput)
	}
	if !strings.HasSuffix(result.Content, marker) {
		t.Error("missing truncation marker")
	}
	if !utf8.ValidString(result.Content) {
		t.Error("output is not valid UTF-8")
	}
}

// TestListDirectory_ExactAtCap pins the exact at-cap boundary: 7877 entries
// with 12-byte names give 7877*12 + 7876 separators = 102400 bytes exactly,
// returned byte-for-byte with no truncation marker.
func TestListDirectory_ExactAtCap(t *testing.T) {
	const maxOutput = 100 * 1024
	const marker = "\n... [output truncated, exceeded 100KB]"
	const entries = 7877

	names := make([]string, 0, entries)
	tmpdir := t.TempDir()
	for i := 0; i < entries; i++ {
		name := fmt.Sprintf("%04d%s", i, strings.Repeat("x", 8))
		names = append(names, name)
		if err := os.WriteFile(filepath.Join(tmpdir, name), nil, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want := strings.Join(names, "\n")
	if len(want) != maxOutput {
		t.Fatalf("fixture listing is %d bytes, want exactly %d", len(want), maxOutput)
	}

	result := listDirectoryEntry().Execute(context.Background(), provider.ToolCall{
		ID:        "ld-exact",
		Name:      "list_directory",
		Arguments: map[string]string{"path": "."},
	}, ExecContext{Workdir: tmpdir})
	if result.IsError {
		t.Fatalf("unexpected error: %s", result.Content)
	}
	if result.Content != want {
		t.Errorf("content len = %d, want exactly %d and byte-identical", len(result.Content), maxOutput)
	}
	if strings.HasSuffix(result.Content, marker) {
		t.Error("exact-at-cap listing should not carry a truncation marker")
	}
}

// TestListDirectory_ExactContent pins exact under-cap content: one file and
// one subdirectory, sorted, with the directory suffix.
func TestListDirectory_ExactContent(t *testing.T) {
	tmpdir := t.TempDir()
	if err := os.WriteFile(filepath.Join(tmpdir, "a.txt"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(tmpdir, "b.txt"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(tmpdir, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}

	result := listDirectoryEntry().Execute(context.Background(), provider.ToolCall{
		ID:        "ld-small",
		Name:      "list_directory",
		Arguments: map[string]string{"path": "."},
	}, ExecContext{Workdir: tmpdir})
	if result.IsError {
		t.Fatalf("unexpected error: %s", result.Content)
	}
	if want := "a.txt\nb.txt\nsub/"; result.Content != want {
		t.Errorf("Content = %q, want %q", result.Content, want)
	}
}

// TestListDirectory_RegularFileRejected covers the directory-open error path:
// listing a regular file fails at the O_DIRECTORY open instead of returning
// the file as a listing.
func TestListDirectory_RegularFileRejected(t *testing.T) {
	tmpdir := t.TempDir()
	if err := os.WriteFile(filepath.Join(tmpdir, "f.txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	result := listDirectoryEntry().Execute(context.Background(), provider.ToolCall{
		ID:        "ld-file",
		Name:      "list_directory",
		Arguments: map[string]string{"path": "f.txt"},
	}, ExecContext{Workdir: tmpdir})
	if !result.IsError {
		t.Fatalf("listing a regular file succeeded, want an error: %+v", result)
	}
	if strings.TrimSpace(result.Content) == "" {
		t.Errorf("error content is empty: %+v", result)
	}
}

// TestListDirectory_OutputCap_MultibyteRuneBoundary names entries out of
// 4-byte emoji so the cap fill breaks inside a name: the remaining budget
// cuts mid-rune and only the rune-boundary backup keeps the output valid
// UTF-8.
func TestListDirectory_OutputCap_MultibyteRuneBoundary(t *testing.T) {
	const maxOutput = 100 * 1024
	const marker = "\n... [output truncated, exceeded 100KB]"
	const entries = 404

	// 404 entries of 62 emoji + 5 digits (253 bytes): the fill breaks on the
	// 404th entry with 39 bytes of budget left, cutting inside an emoji.
	names := make([]string, 0, entries)
	tmpdir := t.TempDir()
	for i := 0; i < entries; i++ {
		name := strings.Repeat("🙂", 62) + fmt.Sprintf("%05d", i)
		names = append(names, name)
		if err := os.WriteFile(filepath.Join(tmpdir, name), nil, 0o644); err != nil {
			t.Fatal(err)
		}
	}

	// Fixture sanity: the fill breaks on entry 403 with 39 bytes of budget
	// left (102361 bytes written before it). A naive byte cut 39 bytes into
	// the full listing lands mid-emoji (1 separator byte + 38 of the 4-byte
	// runes), so the fixture genuinely exercises the rune-boundary logic.
	naive := strings.Join(names, "\n")
	if utf8.ValidString(naive[:102361+39]) {
		t.Fatalf("fixture does not exercise the rune boundary: naive cut at %d is valid", 102361+39)
	}

	result := listDirectoryEntry().Execute(context.Background(), provider.ToolCall{
		ID:        "ld-emoji",
		Name:      "list_directory",
		Arguments: map[string]string{"path": "."},
	}, ExecContext{Workdir: tmpdir})
	if result.IsError {
		t.Fatalf("unexpected error: %s", result.Content)
	}
	if len(result.Content) > maxOutput {
		t.Errorf("output = %d bytes, want <= %d", len(result.Content), maxOutput)
	}
	if !strings.HasSuffix(result.Content, marker) {
		t.Error("missing truncation marker")
	}
	if !utf8.ValidString(result.Content) {
		t.Error("output is not valid UTF-8")
	}
}
