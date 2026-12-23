// Package pathguard resolves paths and reports whether they stay inside a
// project root, including through symlinks in existing path components.
package pathguard

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// ErrEscapesRoot identifies a path that resolves outside the allowed root.
var ErrEscapesRoot = errors.New("path escapes project root")

// @anchor:config-trust:policy ResolveWithin checks both cleaned and raw path
// prefixes so symlink+.. payloads cannot escape project confinement.
//
// ResolveWithin resolves raw against base when raw is relative, then reports
// whether the result stays inside root. It checks both the cleaned path and
// symlinks in the longest existing prefix, so a symlink cannot escape root.
// The returned path is absolute and cleaned; raw itself is not expanded.
func ResolveWithin(root, base, raw string) (string, error) {
	if raw == "" {
		return "", nil
	}
	absRoot, err := filepath.Abs(root)
	if err != nil {
		return "", fmt.Errorf("failed to resolve project root %q: %w", root, err)
	}
	candidate := raw
	if !filepath.IsAbs(candidate) {
		absBase, err := filepath.Abs(base)
		if err != nil {
			return "", fmt.Errorf("failed to resolve base directory %q: %w", base, err)
		}
		candidate = joinRaw(absBase, candidate)
	}
	cleaned := filepath.Clean(candidate)
	if !withinAbs(cleaned, absRoot) {
		return "", fmt.Errorf("%w: %q is outside %q", ErrEscapesRoot, raw, root)
	}
	if !withinAbs(EvalExistingPrefix(cleaned), EvalExistingPrefix(absRoot)) {
		return "", fmt.Errorf("%w: %q resolves outside %q via symlink", ErrEscapesRoot, raw, root)
	}
	// Evaluate the raw path too, before Clean collapses components such as
	// "link/.." that the OS resolves through the symlink before "..".
	if !withinAbs(EvalExistingPrefix(candidate), EvalExistingPrefix(absRoot)) {
		return "", fmt.Errorf("%w: %q resolves outside %q via symlink", ErrEscapesRoot, raw, root)
	}
	return cleaned, nil
}

// joinRaw joins base and raw without cleaning, preserving ".." components so
// callers can evaluate the OS resolution of the raw path.
func joinRaw(base, raw string) string {
	if base == "" {
		return raw
	}
	sep := string(filepath.Separator)
	if strings.HasSuffix(base, sep) {
		return base + raw
	}
	return base + sep + raw
}

// Within reports whether candidate stays inside root, checking both its
// cleaned path and its symlink-resolved existing prefix.
func Within(root, candidate string) bool {
	absRoot, err := filepath.Abs(root)
	if err != nil {
		return false
	}
	absCandidate, err := filepath.Abs(candidate)
	if err != nil {
		return false
	}
	absCandidate = filepath.Clean(absCandidate)
	if !withinAbs(absCandidate, absRoot) {
		return false
	}
	return withinAbs(EvalExistingPrefix(absCandidate), EvalExistingPrefix(absRoot))
}

// CheckGlobWithin validates that a glob pattern resolves inside root. It
// checks the lexical pattern path and any non-glob static prefix for symlink
// escapes; callers that enumerate matches must also check each match with
// Within before reading it.
func CheckGlobWithin(root, base, pattern string) error {
	absRoot, err := filepath.Abs(root)
	if err != nil {
		return fmt.Errorf("failed to resolve project root %q: %w", root, err)
	}
	var full string
	if filepath.IsAbs(pattern) {
		full = filepath.Clean(pattern)
	} else {
		absBase, err := filepath.Abs(base)
		if err != nil {
			return fmt.Errorf("failed to resolve base directory %q: %w", base, err)
		}
		full = filepath.Clean(filepath.Join(absBase, pattern))
	}
	if !withinAbs(full, absRoot) {
		return fmt.Errorf("%w: pattern %q resolves outside %q", ErrEscapesRoot, pattern, root)
	}
	prefix := staticPrefix(full)
	if !withinAbs(EvalExistingPrefix(prefix), EvalExistingPrefix(absRoot)) {
		return fmt.Errorf("%w: pattern %q resolves outside %q via symlink", ErrEscapesRoot, pattern, root)
	}
	return nil
}

// EvalExistingPrefix resolves symlinks in the longest existing prefix of path
// and rejoins the missing remainder. A symlink in the remainder is followed
// even when its target does not exist yet, so dangling escapes are still seen.
func EvalExistingPrefix(path string) string {
	return evalExistingPrefix(path, 0)
}

func evalExistingPrefix(path string, depth int) string {
	if depth > 40 {
		return path
	}
	if resolved, err := filepath.EvalSymlinks(path); err == nil {
		return resolved
	}
	var rest []string
	cur := path
	for {
		parent, base, ok := splitLastComponent(cur)
		if !ok || parent == cur {
			return path
		}
		rest = append(rest, base)
		cur = parent
		if resolved, err := filepath.EvalSymlinks(cur); err == nil {
			resolvedPath := resolved
			for i := len(rest) - 1; i >= 0; i-- {
				part := rest[i]
				resolvedPath = filepath.Join(resolvedPath, part)
				if info, statErr := os.Lstat(resolvedPath); statErr == nil && info.Mode()&os.ModeSymlink != 0 {
					if target, linkErr := os.Readlink(resolvedPath); linkErr == nil {
						if !filepath.IsAbs(target) {
							target = filepath.Join(filepath.Dir(resolvedPath), target)
						}
						resolvedPath = evalExistingPrefix(target, depth+1)
					}
				}
			}
			return resolvedPath
		}
	}
}

// splitLastComponent splits path into its parent and last component without
// cleaning the path, so raw ".." components survive the prefix walk.
func splitLastComponent(path string) (parent, base string, ok bool) {
	vol := filepath.VolumeName(path)
	start := len(vol)
	end := len(path)
	for end > start && os.IsPathSeparator(path[end-1]) {
		end--
	}
	if end <= start {
		return path, "", false
	}
	i := end - 1
	for i >= start && !os.IsPathSeparator(path[i]) {
		i--
	}
	if i < start {
		return ".", path[:end], true
	}
	if i == start {
		return path[:i+1], path[i+1 : end], true
	}
	return path[:i], path[i+1 : end], true
}

func staticPrefix(path string) string {
	vol := filepath.VolumeName(path)
	rest := strings.TrimPrefix(path, vol)
	sep := string(filepath.Separator)
	prefix := vol
	if strings.HasPrefix(rest, sep) {
		prefix += sep
		rest = strings.TrimPrefix(rest, sep)
	}
	for _, part := range strings.Split(rest, sep) {
		if part == "" {
			continue
		}
		if strings.ContainsAny(part, "*?[") {
			break
		}
		if prefix == "" || strings.HasSuffix(prefix, sep) {
			prefix += part
		} else {
			prefix += sep + part
		}
	}
	if prefix == "" {
		return "."
	}
	return prefix
}

func withinAbs(child, parent string) bool {
	child = filepath.Clean(child)
	parent = filepath.Clean(parent)
	if child == parent {
		return true
	}
	rel, err := filepath.Rel(parent, child)
	if err != nil {
		return false
	}
	return rel != "." && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}
