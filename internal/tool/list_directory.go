package tool

import (
	"context"
	"fmt"
	"os"
	"slices"
	"strings"

	"github.com/jrswab/axe/internal/provider"
	"github.com/jrswab/axe/internal/textutil"
	"github.com/jrswab/axe/internal/toolname"
)

// listDirectoryEntry returns the ToolEntry for the list_directory tool.
func listDirectoryEntry() ToolEntry {
	return ToolEntry{
		Definition: listDirectoryDefinition,
		Execute:    listDirectoryExecute,
	}
}

func listDirectoryDefinition() provider.Tool {
	return provider.Tool{
		Name:        toolname.ListDirectory,
		Description: "List the contents of a directory relative to the working directory. Returns one entry per line; subdirectories are suffixed with /.",
		Parameters: map[string]provider.ToolParameter{
			"path": {
				Type:        "string",
				Description: "Relative path to the directory to list. Use \".\" to list the working directory root.",
				Required:    true,
			},
			"artifact": {
				Type:        "string",
				Required:    false,
				Description: `When "true", list the artifact directory instead of the working directory.`,
			},
		},
	}
}

func listDirectoryExecute(ctx context.Context, call provider.ToolCall, ec ExecContext) (result provider.ToolResult) {
	path := call.Arguments["path"]

	defer func() {
		var summary string
		if result.IsError {
			summary = fmt.Sprintf("path %q: %s", path, result.Content)
		} else {
			summary = fmt.Sprintf("path %q", path)
		}
		toolVerboseLog(ec, toolname.ListDirectory, result, summary)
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

	// @anchor:tool-io:file-open Open the validated directory with O_NOFOLLOW
	// on the final component and re-verify the opened directory's real path
	// (see openValidatedNoFollow) instead of racing os.ReadDir against a
	// concurrent filesystem change.
	dir, err := openValidatedNoFollow(baseDir, resolved, os.O_RDONLY|dirFlag(), 0)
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
	defer func() { _ = dir.Close() }()

	entries, err := dir.ReadDir(-1)
	if err != nil {
		return provider.ToolResult{
			CallID:  call.ID,
			Content: err.Error(),
			IsError: true,
		}
	}
	// os.ReadDir sorts entries by name; File.ReadDir returns directory order,
	// so sort here to keep the previous listing order.
	slices.SortFunc(entries, func(a, b os.DirEntry) int {
		return strings.Compare(a.Name(), b.Name())
	})

	if len(entries) == 0 {
		return provider.ToolResult{
			CallID:  call.ID,
			Content: "",
			IsError: false,
		}
	}

	// @anchor:tool-io:output-cap Build the listing with the 100 KB
	// model-visible cap: stop at the first entry that would exceed the cap,
	// fill the remaining budget from it on a rune boundary, and mark the
	// output truncated.
	var b strings.Builder
	truncated := false
	for i, entry := range entries {
		name := entry.Name()
		if entry.IsDir() {
			name += "/"
		}
		sep := ""
		if i > 0 {
			sep = "\n"
		}
		if b.Len()+len(sep)+len(name) > maxModelVisibleBytes {
			if remaining := maxModelVisibleBytes - b.Len(); remaining > 0 {
				b.WriteString(textutil.TruncateBytes(sep+name, remaining))
			}
			truncated = true
			break
		}
		b.WriteString(sep)
		b.WriteString(name)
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
