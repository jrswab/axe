package tool

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"github.com/jrswab/axe/internal/artifact"
	"github.com/jrswab/axe/internal/provider"
	"github.com/jrswab/axe/internal/toolname"
)

// resolveWritePath validates and resolves a write path relative to baseDir.
// It creates parent directories and checks for symlink escapes. The returned
// path is the one to open: when the final component is a symlink that stays
// inside the root, the symlink's fully resolved write target is returned, so
// the caller's O_NOFOLLOW open applies to the final non-symlink component;
// otherwise the resolved path itself is returned.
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

	// A pre-existing symlink at the final path component is written through
	// only when its target stays inside the root; its target may not exist
	// yet, in which case the write creates it. Return the resolved target as
	// the open path so the O_NOFOLLOW open below never follows a symlink.
	info, err := os.Lstat(resolved)
	if err == nil && info.Mode()&os.ModeSymlink != 0 {
		target, err := writeTarget(resolved)
		if err != nil {
			return "", err
		}
		if !isWithinDir(target, evalBase) {
			return "", errors.New("path escapes workdir")
		}
		return target, nil
	}

	return resolved, nil
}

// maxSymlinkHops bounds the symlinks writeTarget follows.
const maxSymlinkHops = 40

// writeTarget returns the absolute, symlink-resolved path that os.WriteFile
// writes when given path. It walks the path the way the OS does: starting from
// the physically resolved parent directory, it takes one component at a time,
// applies ".." to the directory actually reached so far, and splices each
// symlink's target into the remaining components. Lexically cleaning a link
// target first would be wrong: "pivot/../victim" names pivot's real parent,
// not the link's directory. Unlike filepath.EvalSymlinks, a missing final
// component is allowed, because os.WriteFile creates it.
func writeTarget(path string) (string, error) {
	dir, err := filepath.EvalSymlinks(filepath.Dir(path))
	if err != nil {
		return "", err
	}
	pending := []string{filepath.Base(path)}
	hops := 0
	for len(pending) > 0 {
		comp := pending[0]
		pending = pending[1:]
		switch comp {
		case "", ".":
			continue
		case "..":
			dir = filepath.Dir(dir)
			continue
		}

		next := filepath.Join(dir, comp)
		info, err := os.Lstat(next)
		if errors.Is(err, os.ErrNotExist) && len(pending) == 0 {
			return next, nil
		}
		if err != nil {
			return "", err
		}
		if info.Mode()&os.ModeSymlink == 0 {
			if len(pending) > 0 && !info.IsDir() {
				return "", fmt.Errorf("%s: not a directory", next)
			}
			dir = next
			continue
		}

		hops++
		if hops > maxSymlinkHops {
			return "", errors.New("too many levels of symbolic links")
		}
		link, err := os.Readlink(next)
		if err != nil {
			return "", err
		}
		if filepath.IsAbs(link) {
			vol := filepath.VolumeName(link)
			dir = vol + string(filepath.Separator)
			link = link[len(vol):]
		}
		pending = append(strings.FieldsFunc(link, func(r rune) bool { return r < utf8.RuneSelf && os.IsPathSeparator(uint8(r)) }), pending...)
	}
	return dir, nil
}

// @anchor:tool-io:file-open Write through an O_NOFOLLOW open of the
// validated target (see openValidatedNoFollow): create the file without
// truncating, re-verify the opened file's real path stays inside the root,
// and only then truncate and write, so a race caught by verification can
// never write content outside the working directory.
func writeThroughVerifiedOpen(baseDir, target string, data []byte) (err error) {
	f, err := openValidatedNoFollow(baseDir, target, os.O_WRONLY|os.O_CREATE|nonBlockFlag(), 0o644)
	if err != nil {
		// A write-only O_NONBLOCK open of a FIFO with no reader fails with
		// ENXIO before there is an fd to Stat; map it to the same actionable
		// non-regular-file error as the f.Stat check below.
		if isNoReaderError(err) {
			if info, statErr := os.Lstat(target); statErr == nil && !info.Mode().IsRegular() {
				return fmt.Errorf("path is not a regular file (mode %s); only regular files can be written", info.Mode())
			}
		}
		return err
	}
	defer func() {
		if closeErr := f.Close(); err == nil && closeErr != nil {
			err = fmt.Errorf("failed to close file: %w", closeErr)
		}
	}()

	info, err := f.Stat()
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("path is not a regular file (mode %s); only regular files can be written", info.Mode())
	}

	if err := f.Truncate(0); err != nil {
		return err
	}
	if _, err := f.WriteAt(data, 0); err != nil {
		return err
	}
	return nil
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
	if err := writeThroughVerifiedOpen(ec.Workdir, resolved, data); err != nil {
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
	if err := writeThroughVerifiedOpen(ec.ArtifactDir, resolved, data); err != nil {
		return provider.ToolResult{
			CallID:  call.ID,
			Content: rewriteArtifactError(err.Error()),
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
