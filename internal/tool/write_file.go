package tool

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/jrswab/axe/internal/artifact"
	"github.com/jrswab/axe/internal/provider"
	"github.com/jrswab/axe/internal/toolname"
)

// resolveWritePath validates and resolves a write path relative to baseDir.
// It creates parent directories and checks for symlink escapes.
func resolveWritePath(baseDir, path string) (resolved string, err error) {
	if path == "" {
		return "", errors.New("path is required")
	}

	if filepath.IsAbs(path) {
		return "", errors.New("absolute paths are not allowed")
	}

	// Anchor the base to an absolute path so every containment check below
	// compares absolute, symlink-resolved paths: EvalSymlinks returns absolute
	// targets for absolute symlinks, which never match a relative base.
	cleanBase, err := filepath.Abs(baseDir)
	if err != nil {
		return "", err
	}
	resolved = filepath.Clean(filepath.Join(cleanBase, path))

	if !isWithinDir(resolved, cleanBase) {
		return "", errors.New("path escapes workdir")
	}

	evalBase, err := filepath.EvalSymlinks(cleanBase)
	if err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			return "", err
		}
		// The configured workdir does not exist yet: create it (with any
		// missing parents) so the containment checks below can resolve it.
		// The relative target already passed the escape check above.
		if mkErr := os.MkdirAll(cleanBase, 0o755); mkErr != nil {
			return "", mkErr
		}
		if evalBase, err = filepath.EvalSymlinks(cleanBase); err != nil {
			return "", err
		}
	}

	parent := filepath.Dir(resolved)

	// Verify existing ancestor components are not symlinks escaping the
	// root BEFORE creating any directories, so a symlinked directory
	// cannot cause nested directories to be created outside the root.
	if rel := strings.TrimPrefix(strings.TrimPrefix(parent, cleanBase), string(filepath.Separator)); rel != "" {
		dir := cleanBase
		for _, comp := range strings.Split(rel, string(filepath.Separator)) {
			dir = filepath.Join(dir, comp)
			info, err := os.Lstat(dir)
			if err != nil {
				// First nonexistent component; nothing deeper exists yet.
				break
			}
			if info.Mode()&os.ModeSymlink != 0 {
				target, err := filepath.EvalSymlinks(dir)
				if err != nil {
					return "", err
				}
				if !isWithinDir(target, evalBase) {
					return "", errors.New("path escapes workdir")
				}
			}
			if dir == parent {
				break
			}
		}
	}

	if err := os.MkdirAll(parent, 0o755); err != nil {
		return "", err
	}

	evalParent, err := filepath.EvalSymlinks(parent)
	if err != nil {
		return "", err
	}

	if !isWithinDir(evalParent, evalBase) {
		return "", errors.New("path escapes workdir")
	}

	// Reject a pre-existing symlink at the final path component that
	// resolves outside the root, so writes cannot escape through it. Its
	// target may not exist yet: os.WriteFile then creates it, so the check
	// resolves the file that write would create.
	info, err := os.Lstat(resolved)
	if err == nil && info.Mode()&os.ModeSymlink != 0 {
		target, err := writeTarget(resolved)
		if err != nil {
			return "", err
		}
		if !isWithinDir(target, evalBase) {
			return "", errors.New("path escapes workdir")
		}
	}

	return resolved, nil
}

// maxSymlinkHops bounds writeTarget's walk along a symlink chain.
const maxSymlinkHops = 40

// writeTarget returns the absolute, symlink-resolved path that os.WriteFile
// writes when given path. It follows each link in the chain itself instead of
// calling EvalSymlinks on the whole path, which fails with ENOENT when the
// final target is missing. A missing final component resolves through its
// existing parent directory, so a dangling link into an outside directory is
// still caught.
func writeTarget(path string) (string, error) {
	for range maxSymlinkHops {
		info, err := os.Lstat(path)
		if errors.Is(err, os.ErrNotExist) {
			parent, err := filepath.EvalSymlinks(filepath.Dir(path))
			if err != nil {
				return "", err
			}
			return filepath.Join(parent, filepath.Base(path)), nil
		}
		if err != nil {
			return "", err
		}
		if info.Mode()&os.ModeSymlink == 0 {
			return filepath.EvalSymlinks(path)
		}
		link, err := os.Readlink(path)
		if err != nil {
			return "", err
		}
		if !filepath.IsAbs(link) {
			link = filepath.Join(filepath.Dir(path), link)
		}
		path = filepath.Clean(link)
	}
	return "", errors.New("too many levels of symbolic links")
}

// writeFileEntry returns the ToolEntry for the write_file tool.
func writeFileEntry() ToolEntry {
	return ToolEntry{
		Definition: writeFileDefinition,
		Execute:    writeFileExecute,
	}
}

func writeFileDefinition() provider.Tool {
	return provider.Tool{
		Name:        toolname.WriteFile,
		Description: "Create or overwrite a file relative to the working directory. Creates parent directories as needed. Overwrites the file if it already exists.",
		Parameters: map[string]provider.ToolParameter{
			"path": {
				Type:        "string",
				Description: "Relative path to the file to write.",
				Required:    true,
			},
			"content": {
				Type:        "string",
				Description: "The content to write to the file.",
				Required:    false,
			},
			"artifact": {
				Type:        "string",
				Required:    false,
				Description: `When "true", write to the artifact directory; when "false", write to the working directory. If omitted, respects the agent-level default_write setting.`,
			},
		},
	}
}

func writeFileExecute(ctx context.Context, call provider.ToolCall, ec ExecContext) (result provider.ToolResult) {
	path := call.Arguments["path"]

	defer func() {
		var summary string
		if result.IsError {
			summary = fmt.Sprintf("path %q: %s", path, result.Content)
		} else {
			summary = fmt.Sprintf("path %q (%d bytes)", path, len(call.Arguments["content"]))
		}
		toolVerboseLog(ec, toolname.WriteFile, result, summary)
	}()

	artifactArg := call.Arguments["artifact"]
	useArtifact := strings.EqualFold(artifactArg, "true")
	if artifactArg == "" && ec.DefaultArtifactWrite {
		useArtifact = true
	}
	if useArtifact {
		return writeFileArtifact(ctx, call, ec, path)
	}

	// Validate and resolve the path.
	resolved, err := resolveWritePath(ec.Workdir, path)
	if err != nil {
		return provider.ToolResult{
			CallID:  call.ID,
			Content: err.Error(),
			IsError: true,
		}
	}

	// Extract content (missing or empty key writes 0-byte file).
	content := call.Arguments["content"]

	// Write file.
	data := []byte(content)
	if err := os.WriteFile(resolved, data, 0o644); err != nil {
		return provider.ToolResult{
			CallID:  call.ID,
			Content: err.Error(),
			IsError: true,
		}
	}

	return provider.ToolResult{
		CallID:  call.ID,
		Content: fmt.Sprintf("wrote %d bytes to %s", len(data), path),
		IsError: false,
	}
}

func writeFileArtifact(ctx context.Context, call provider.ToolCall, ec ExecContext, path string) provider.ToolResult {
	if ec.ArtifactDir == "" {
		return provider.ToolResult{
			CallID:  call.ID,
			Content: "artifact directory not configured for this agent",
			IsError: true,
		}
	}

	// Validate and resolve the path.
	resolved, err := resolveWritePath(ec.ArtifactDir, path)
	if err != nil {
		msg := rewriteArtifactError(err.Error())
		return provider.ToolResult{
			CallID:  call.ID,
			Content: msg,
			IsError: true,
		}
	}

	// Extract content.
	content := call.Arguments["content"]
	data := []byte(content)

	// Write file.
	if err := os.WriteFile(resolved, data, 0o644); err != nil {
		return provider.ToolResult{
			CallID:  call.ID,
			Content: err.Error(),
			IsError: true,
		}
	}

	// Record in tracker if available.
	if ec.ArtifactTracker != nil {
		ec.ArtifactTracker.Record(artifact.Entry{
			Path:  path,
			Agent: "",
			Size:  int64(len(data)),
		})
	}

	return provider.ToolResult{
		CallID:  call.ID,
		Content: fmt.Sprintf("wrote %d bytes to %s (artifact)", len(data), path),
		IsError: false,
	}
}
