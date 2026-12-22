//go:build unix

package tool

import (
	"context"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/jrswab/axe/internal/provider"
)

func executeWithTimeout(t *testing.T, fn func() provider.ToolResult) provider.ToolResult {
	t.Helper()
	done := make(chan provider.ToolResult, 1)
	go func() {
		done <- fn()
	}()
	select {
	case result := <-done:
		return result
	case <-time.After(2 * time.Second):
		t.Fatal("tool call hung on FIFO instead of rejecting it promptly")
		return provider.ToolResult{}
	}
}

func TestReadFile_FIFORejectedPromptly(t *testing.T) {
	dir := t.TempDir()
	if err := syscall.Mkfifo(filepath.Join(dir, "pipe"), 0o600); err != nil {
		t.Fatalf("mkfifo: %v", err)
	}
	result := executeWithTimeout(t, func() provider.ToolResult {
		return readFileEntry().Execute(context.Background(), provider.ToolCall{
			ID:        "rf-fifo",
			Name:      "read_file",
			Arguments: map[string]string{"path": "pipe"},
		}, ExecContext{Workdir: dir})
	})
	if !result.IsError {
		t.Fatalf("read_file on FIFO succeeded with %q, want error", result.Content)
	}
	if !strings.Contains(strings.ToLower(result.Content), "regular file") {
		t.Errorf("read_file FIFO error = %q, want actionable non-regular-file message", result.Content)
	}
}

func TestWriteFile_FIFORejectedPromptly(t *testing.T) {
	dir := t.TempDir()
	if err := syscall.Mkfifo(filepath.Join(dir, "pipe"), 0o600); err != nil {
		t.Fatalf("mkfifo: %v", err)
	}
	result := executeWithTimeout(t, func() provider.ToolResult {
		return writeFileEntry().Execute(context.Background(), provider.ToolCall{
			ID:        "wf-fifo",
			Name:      "write_file",
			Arguments: map[string]string{"path": "pipe", "content": "data"},
		}, ExecContext{Workdir: dir})
	})
	if !result.IsError {
		t.Fatalf("write_file on FIFO succeeded with %q, want error", result.Content)
	}
	if !strings.Contains(strings.ToLower(result.Content), "regular file") {
		t.Errorf("write_file FIFO error = %q, want actionable non-regular-file message", result.Content)
	}
}

func TestEditFile_FIFORejectedPromptly(t *testing.T) {
	dir := t.TempDir()
	if err := syscall.Mkfifo(filepath.Join(dir, "pipe"), 0o600); err != nil {
		t.Fatalf("mkfifo: %v", err)
	}
	result := executeWithTimeout(t, func() provider.ToolResult {
		return editFileEntry().Execute(context.Background(), provider.ToolCall{
			ID:   "ef-fifo",
			Name: "edit_file",
			Arguments: map[string]string{
				"path":       "pipe",
				"old_string": "a",
				"new_string": "b",
			},
		}, ExecContext{Workdir: dir})
	})
	if !result.IsError {
		t.Fatalf("edit_file on FIFO succeeded with %q, want error", result.Content)
	}
	if !strings.Contains(strings.ToLower(result.Content), "regular file") {
		t.Errorf("edit_file FIFO error = %q, want actionable non-regular-file message", result.Content)
	}
}
