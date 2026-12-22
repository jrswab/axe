package tool

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"

	"github.com/jrswab/axe/internal/provider"
	"github.com/jrswab/axe/internal/textutil"
	"github.com/jrswab/axe/internal/toolname"
)

// readFileEntry returns the ToolEntry for the read_file tool.
func readFileEntry() ToolEntry {
	return ToolEntry{
		Definition: readFileDefinition,
		Execute:    readFileExecute,
	}
}

func readFileDefinition() provider.Tool {
	return provider.Tool{
		Name:        toolname.ReadFile,
		Description: "Read the contents of a file relative to the working directory. Returns line-numbered output in the format 'N: content' for each line.",
		Parameters: map[string]provider.ToolParameter{
			"path": {
				Type:        "string",
				Description: "Relative path to the file to read.",
				Required:    true,
			},
			"offset": {
				Type:        "string",
				Description: "1-indexed line number to start reading from. Defaults to 1.",
				Required:    false,
			},
			"limit": {
				Type:        "string",
				Description: "Maximum number of lines to return. Defaults to 2000.",
				Required:    false,
			},
			"artifact": {
				Type:        "string",
				Required:    false,
				Description: `When "true", read from the artifact directory instead of the working directory.`,
			},
		},
	}
}

// errReadFileDiskCap is returned when a file's content exceeds the 10 MiB
// read cap, whether the Stat size check or the bounded read catches it.
var errReadFileDiskCap = errors.New("file exceeds the 10 MiB read limit; split it into smaller files or remove it from the working directory")

// readBounded reads at most maxReadFileDiskBytes bytes from r. Reading one
// byte past the cap detects content that outgrew the Stat size check — a file
// that grew between the Stat and the read, or a filesystem reporting a stale
// size — and returns errReadFileDiskCap instead of buffering it. The seam is
// also what makes the post-read length check testable: an on-disk file over
// the cap is caught by the Stat branch first, so the executor path cannot
// reach it deterministically.
func readBounded(r io.Reader) ([]byte, error) {
	content, err := io.ReadAll(io.LimitReader(r, maxReadFileDiskBytes+1))
	if err != nil {
		return nil, err
	}
	if len(content) > maxReadFileDiskBytes {
		return nil, errReadFileDiskCap
	}
	return content, nil
}

func readFileExecute(ctx context.Context, call provider.ToolCall, ec ExecContext) (result provider.ToolResult) {
	path := call.Arguments["path"]

	defer func() {
		var summary string
		if result.IsError {
			summary = fmt.Sprintf("path %q: %s", path, result.Content)
		} else {
			lineCount := 0
			if result.Content != "" {
				lineCount = strings.Count(result.Content, "\n") + 1
			}
			summary = fmt.Sprintf("path %q (%d lines)", path, lineCount)
		}
		toolVerboseLog(ec, toolname.ReadFile, result, summary)
	}()

	// Determine which directory to resolve against.
	baseDir := ec.Workdir
	if strings.EqualFold(call.Arguments["artifact"], "true") {
		if ec.ArtifactDir == "" {
			return provider.ToolResult{
				CallID:  call.ID,
				Content: "artifact directory not configured for this agent",
				IsError: true,
			}
		}
		baseDir = ec.ArtifactDir
	}
	resolved, err := validatePath(baseDir, path)
	if err != nil {
		msg := err.Error()
		if strings.EqualFold(call.Arguments["artifact"], "true") {
			msg = rewriteArtifactError(msg)
		}
		return provider.ToolResult{
			CallID:  call.ID,
			Content: msg,
			IsError: true,
		}
	}

	// @anchor:tool-io:file-open Open the validated path with O_NOFOLLOW on the
	// final component and re-verify the opened file's real path (see
	// openValidatedNoFollow), instead of racing between validation and
	// os.ReadFile.
	file, err := openValidatedNoFollow(baseDir, resolved, os.O_RDONLY|nonBlockFlag(), 0)
	if err != nil {
		msg := err.Error()
		if strings.EqualFold(call.Arguments["artifact"], "true") {
			msg = rewriteArtifactError(msg)
		}
		return provider.ToolResult{
			CallID:  call.ID,
			Content: msg,
			IsError: true,
		}
	}
	defer func() { _ = file.Close() }()

	info, err := file.Stat()
	if err != nil {
		return provider.ToolResult{
			CallID:  call.ID,
			Content: err.Error(),
			IsError: true,
		}
	}

	if info.IsDir() {
		return provider.ToolResult{
			CallID:  call.ID,
			Content: "path is a directory, not a file",
			IsError: true,
		}
	}
	if !info.Mode().IsRegular() {
		return provider.ToolResult{
			CallID:  call.ID,
			Content: fmt.Sprintf("path is not a regular file (mode %s); only regular files can be read", info.Mode()),
			IsError: true,
		}
	}

	// @anchor:tool-io:output-cap Read at most 10 MiB from disk per call: a
	// fast size check plus a bounded read, so a file growing during the read
	// cannot load an arbitrarily large buffer into memory.
	if info.Size() > maxReadFileDiskBytes {
		return provider.ToolResult{
			CallID:  call.ID,
			Content: errReadFileDiskCap.Error(),
			IsError: true,
		}
	}
	content, err := readBounded(file)
	if err != nil {
		return provider.ToolResult{
			CallID:  call.ID,
			Content: err.Error(),
			IsError: true,
		}
	}

	// Binary detection: scan first 512 bytes for NUL byte.
	peek := content
	if len(peek) > 512 {
		peek = peek[:512]
	}
	if bytes.ContainsRune(peek, '\x00') {
		return provider.ToolResult{
			CallID:  call.ID,
			Content: "binary file detected",
			IsError: true,
		}
	}

	// Parse offset (default 1).
	offset := 1
	if v := call.Arguments["offset"]; v != "" {
		offset, err = strconv.Atoi(v)
		if err != nil {
			return provider.ToolResult{
				CallID:  call.ID,
				Content: fmt.Sprintf("invalid offset %q: %s", v, err.Error()),
				IsError: true,
			}
		}
		if offset < 1 {
			return provider.ToolResult{
				CallID:  call.ID,
				Content: "offset must be >= 1",
				IsError: true,
			}
		}
	}

	// Parse limit (default 2000).
	limit := 2000
	if v := call.Arguments["limit"]; v != "" {
		limit, err = strconv.Atoi(v)
		if err != nil {
			return provider.ToolResult{
				CallID:  call.ID,
				Content: fmt.Sprintf("invalid limit %q: %s", v, err.Error()),
				IsError: true,
			}
		}
		if limit < 1 {
			return provider.ToolResult{
				CallID:  call.ID,
				Content: "limit must be >= 1",
				IsError: true,
			}
		}
	}

	// Empty file early return.
	if len(content) == 0 {
		if offset > 1 {
			return provider.ToolResult{
				CallID:  call.ID,
				Content: fmt.Sprintf("offset %d exceeds file length of 0 lines", offset),
				IsError: true,
			}
		}
		return provider.ToolResult{
			CallID:  call.ID,
			Content: "",
			IsError: false,
		}
	}

	// Split into lines and handle trailing newline.
	lines := strings.Split(string(content), "\n")
	if len(content) > 0 && content[len(content)-1] == '\n' {
		lines = lines[:len(lines)-1]
	}

	totalLines := len(lines)

	// Offset bounds check.
	if offset > totalLines {
		return provider.ToolResult{
			CallID:  call.ID,
			Content: fmt.Sprintf("offset %d exceeds file length of %d lines", offset, totalLines),
			IsError: true,
		}
	}

	// Line selection. Compare limit against the remaining lines instead of
	// computing start+limit, which overflows for huge limits (for example
	// offset=2, limit=MaxInt64) and panicked with a slice bounds error. A huge
	// limit clamps to the end of the file.
	start := offset - 1
	remaining := totalLines - start
	count := limit
	if count > remaining {
		count = remaining
	}
	selected := lines[start : start+count]

	// Output formatting, capped at maxModelVisibleBytes model-visible: stop
	// at the first entry that would exceed the cap, fill the remaining budget
	// from it on a rune boundary, and mark the output truncated, so an
	// oversized file never builds an oversized result string.
	var b strings.Builder
	truncated := false
	for i, line := range selected {
		num := strconv.Itoa(start + i + 1)
		sep := ""
		if i > 0 {
			sep = "\n"
		}
		if b.Len()+len(sep)+len(num)+2+len(line) > maxModelVisibleBytes {
			if remaining := maxModelVisibleBytes - b.Len(); remaining > 0 {
				prefix := sep + num + ": "
				if remaining <= len(prefix) {
					b.WriteString(textutil.TruncateBytes(prefix, remaining))
				} else {
					b.WriteString(prefix)
					b.WriteString(textutil.TruncateBytes(line, remaining-len(prefix)))
				}
			}
			truncated = true
			break
		}
		b.WriteString(sep)
		b.WriteString(num)
		b.WriteString(": ")
		b.WriteString(line)
	}
	out := b.String()
	if truncated {
		out = truncateModelOutput(out)
	}

	return provider.ToolResult{
		CallID:  call.ID,
		Content: out,
		IsError: false,
	}
}
