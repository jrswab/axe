package resolve

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/jrswab/axe/internal/pathguard"
)

// ExpandPath expands ~ (tilde) and environment variables in a path string.
// Tilde expansion replaces a leading "~/" or bare "~" with the current user's
// home directory. Environment variables ($VAR and ${VAR}) are expanded via
// os.ExpandEnv. Tilde expansion happens before env var expansion.
func ExpandPath(path string) (string, error) {
	if path == "" {
		return "", nil
	}

	// Tilde expansion: only "~" or "~/..."
	if path == "~" {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", fmt.Errorf("failed to expand ~: %w", err)
		}
		path = home
	} else if strings.HasPrefix(path, "~/") {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", fmt.Errorf("failed to expand ~: %w", err)
		}
		path = home + path[1:] // replace ~ with home, keep /...
	}

	// Environment variable expansion
	path = os.ExpandEnv(path)

	return path, nil
}

// Workdir resolves the working directory using a priority chain:
// flagValue (from --workdir) > tomlValue (from agent TOML) > os.Getwd() > "."
// The selected path is expanded via ExpandPath before returning.
func Workdir(flagValue, tomlValue string) (string, error) {
	var raw string
	switch {
	case flagValue != "":
		raw = flagValue
	case tomlValue != "":
		raw = tomlValue
	default:
		cwd, err := os.Getwd()
		if err != nil {
			raw = "."
		} else {
			raw = cwd
		}
	}

	return ExpandPath(raw)
}

// FileContent holds a matched file's relative path and its text content.
type FileContent struct {
	Path    string
	Content string
}

// @anchor:config-trust:files-glob Skip any files match whose real path
// resolves outside the workdir, including matches reached through
// intermediate symlinked directories (a `leak -> /outside` directory joined
// by a glob), matching the documented promise below. Default-on for every
// config, trusted or not; untrusted configs additionally reject patterns
// and matches outside the project root via FilesWithin.
//
// Files resolves file glob patterns relative to workdir and returns their contents.
// It supports simple globs (via filepath.Glob) and ** patterns (via filepath.WalkDir).
// Binary files, symlinks pointing outside workdir, and duplicates are skipped.
func Files(patterns []string, workdir string) ([]FileContent, error) {
	return files(patterns, workdir, "", false)
}

// FilesWithin resolves file glob patterns like Files, but rejects any pattern
// or matched path that resolves outside root, including through symlinks.
func FilesWithin(patterns []string, workdir, root string) ([]FileContent, error) {
	return files(patterns, workdir, root, true)
}

func files(patterns []string, workdir, root string, confined bool) ([]FileContent, error) {
	if len(patterns) == 0 {
		return []FileContent{}, nil
	}

	absWorkdir, err := filepath.Abs(workdir)
	if err != nil {
		return nil, fmt.Errorf("failed to resolve workdir: %w", err)
	}

	// Resolve symlinks in workdir so containment checks work when the
	// workdir path itself traverses symlinks (e.g. /tmp -> /private/tmp on macOS).
	absWorkdir, err = filepath.EvalSymlinks(absWorkdir)
	if err != nil {
		return nil, fmt.Errorf("failed to resolve workdir symlinks: %w", err)
	}

	if confined {
		// Canonicalize the project root the same way as workdir so containment
		// checks compare real paths when the root itself is reached through a
		// symlink alias.
		root, err = filepath.Abs(root)
		if err != nil {
			return nil, fmt.Errorf("failed to resolve project root: %w", err)
		}
		root, err = filepath.EvalSymlinks(root)
		if err != nil {
			return nil, fmt.Errorf("failed to resolve project root symlinks: %w", err)
		}
	}

	seen := make(map[string]bool)
	var results []FileContent

	for _, pattern := range patterns {
		pattern, err = ExpandPath(pattern)
		if err != nil {
			return nil, err
		}

		if confined {
			if err := pathguard.CheckGlobWithin(root, absWorkdir, pattern); err != nil {
				return nil, err
			}
			if filepath.IsAbs(pattern) {
				relToWorkdir, relErr := filepath.Rel(absWorkdir, pattern)
				if relErr != nil {
					return nil, fmt.Errorf("%w: pattern %q cannot be resolved relative to workdir %q: %v", pathguard.ErrEscapesRoot, pattern, absWorkdir, relErr)
				}
				if strings.HasPrefix(relToWorkdir, "..") {
					return nil, fmt.Errorf("%w: pattern %q is inside project root but outside workdir %q", pathguard.ErrEscapesRoot, pattern, absWorkdir)
				}
				pattern = relToWorkdir
			}
		}

		var matches []string
		var matchErr error

		if strings.Contains(pattern, "**") {
			matches, matchErr = doubleStarGlob(pattern, absWorkdir)
		} else {
			matches, matchErr = simpleGlob(pattern, absWorkdir)
		}

		if matchErr != nil {
			return nil, matchErr
		}

		for _, absPath := range matches {
			if confined && !pathguard.Within(root, absPath) {
				return nil, fmt.Errorf("%w: pattern %q matched %q outside %q", pathguard.ErrEscapesRoot, pattern, absPath, root)
			}
			relPath, err := filepath.Rel(absWorkdir, absPath)
			if err != nil {
				continue
			}

			// Block path traversal: skip any match that resolves outside the workdir.
			if strings.HasPrefix(relPath, "..") {
				continue
			}

			if seen[relPath] {
				continue
			}

			// Skip matches that resolve outside the workdir through symlinks:
			// a final-component symlink pointing outside, or a match reached
			// through an intermediate symlinked directory (a `leak -> /outside`
			// directory joined by a glob). Within checks the cleaned path and
			// the symlink-resolved real path, so both forms are covered.
			if !pathguard.Within(absWorkdir, absPath) {
				continue
			}

			content, err := readTextFile(absPath)
			if err != nil {
				// Skip files that can't be read
				continue
			}

			seen[relPath] = true
			results = append(results, FileContent{
				Path:    filepath.ToSlash(relPath),
				Content: content,
			})
		}
	}

	sort.Slice(results, func(i, j int) bool {
		return results[i].Path < results[j].Path
	})

	return results, nil
}

// simpleGlob resolves a single-level glob pattern relative to workdir.
func simpleGlob(pattern, absWorkdir string) ([]string, error) {
	fullPattern := filepath.Join(absWorkdir, pattern)
	matches, err := filepath.Glob(fullPattern)
	if err != nil {
		return nil, fmt.Errorf("invalid glob pattern %q: %w", pattern, err)
	}
	return matches, nil
}

// doubleStarGlob resolves a ** glob pattern by walking the directory tree.
func doubleStarGlob(pattern, absWorkdir string) ([]string, error) {
	// Validate each non-** segment of the pattern before walking.
	for _, part := range strings.Split(pattern, "/") {
		if part == "**" {
			continue
		}
		if _, err := filepath.Match(part, ""); err != nil {
			return nil, fmt.Errorf("invalid glob pattern %q: %w", pattern, err)
		}
	}

	// Split the pattern on ** segments and match via WalkDir
	var matches []string

	err := filepath.WalkDir(absWorkdir, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return nil // skip inaccessible entries
		}

		if d.IsDir() {
			return nil
		}

		relPath, err := filepath.Rel(absWorkdir, path)
		if err != nil {
			return nil
		}

		if doubleStarMatch(pattern, filepath.ToSlash(relPath)) {
			matches = append(matches, path)
		}

		return nil
	})

	if err != nil {
		return nil, fmt.Errorf("failed to walk directory for pattern %q: %w", pattern, err)
	}

	return matches, nil
}

// doubleStarMatch checks if a relative path matches a pattern containing **.
// It supports patterns like **/*.go, a/**/b.go, **/*.ext, etc.
func doubleStarMatch(pattern, path string) bool {
	// Split pattern and path into segments
	patParts := strings.Split(pattern, "/")
	pathParts := strings.Split(path, "/")

	return matchParts(patParts, pathParts)
}

// matchParts recursively matches pattern parts against path parts.
func matchParts(patParts, pathParts []string) bool {
	for len(patParts) > 0 && len(pathParts) > 0 {
		if patParts[0] == "**" {
			// ** matches zero or more path segments
			rest := patParts[1:]
			// Try matching rest against every suffix of pathParts
			for i := 0; i <= len(pathParts); i++ {
				if matchParts(rest, pathParts[i:]) {
					return true
				}
			}
			return false
		}

		matched, err := filepath.Match(patParts[0], pathParts[0])
		if err != nil || !matched {
			return false
		}

		patParts = patParts[1:]
		pathParts = pathParts[1:]
	}

	// Handle trailing ** which matches zero segments
	for len(patParts) > 0 && patParts[0] == "**" {
		patParts = patParts[1:]
	}

	return len(patParts) == 0 && len(pathParts) == 0
}

// readTextFile reads a file and returns its content, or an error if it's binary.
// Binary detection: if any null byte exists in the first 512 bytes, it's binary.
// Only the header is read initially to avoid loading large binary files into memory.
func readTextFile(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer func() { _ = f.Close() }()

	// Read only the first 512 bytes for binary detection.
	header := make([]byte, 512)
	n, err := f.Read(header)
	if err != nil && err != io.EOF {
		return "", err
	}
	for i := 0; i < n; i++ {
		if header[i] == 0 {
			return "", fmt.Errorf("binary file detected: %s", path)
		}
	}

	// File is text; read the remainder and combine with the header.
	rest, err := io.ReadAll(f)
	if err != nil {
		return "", err
	}

	return string(header[:n]) + string(rest), nil
}

// Stdin reads stdin content if it is piped (not a terminal).
// Returns empty string if stdin is a terminal (interactive).
func Stdin() (string, error) {
	info, err := os.Stdin.Stat()
	if err != nil {
		return "", fmt.Errorf("failed to stat stdin: %w", err)
	}

	// If ModeCharDevice is set, stdin is a terminal (not piped)
	if info.Mode()&os.ModeCharDevice != 0 {
		return "", nil
	}

	data, err := io.ReadAll(os.Stdin)
	if err != nil {
		return "", fmt.Errorf("failed to read stdin: %w", err)
	}

	return string(data), nil
}

// BuildSystemPrompt assembles a single system prompt string from non-empty sections.
// Sections are: system prompt (as-is), skill (with delimiter), files (with delimiter and code blocks).
func BuildSystemPrompt(systemPrompt, skillContent string, files []FileContent) string {
	var b strings.Builder

	if systemPrompt != "" {
		b.WriteString(systemPrompt)
	}

	if skillContent != "" {
		b.WriteString("\n\n---\n\n## Skill\n\n")
		b.WriteString(skillContent)
	}

	if len(files) > 0 {
		b.WriteString("\n\n---\n\n## Context Files\n\n")
		for i, f := range files {
			if i > 0 {
				b.WriteString("\n\n")
			}
			ext := strings.TrimPrefix(filepath.Ext(f.Path), ".")
			b.WriteString("### ")
			b.WriteString(f.Path)
			b.WriteString("\n```")
			b.WriteString(ext)
			b.WriteString("\n")
			b.WriteString(f.Content)
			b.WriteString("\n```")
		}
	}

	return b.String()
}

// Skill loads skill content from a file path using a fallback chain:
//  1. Direct resolution: if absolute use as-is, if relative join with configDir.
//     If the resolved path is a regular file, read and return it.
//  2. Directory with SKILL.md: if the resolved path is a directory,
//     try SKILL.md inside it.
//  3. Bare name in skills directory: if skillPath has no path separators,
//     try configDir/skills/<skillPath>/SKILL.md.
//
// Returns ("", nil) if skillPath is empty.
func Skill(skillPath, configDir string) (string, error) {
	return skill(skillPath, configDir, "")
}

// SkillWithin resolves a skill like Skill, but rejects any candidate path that
// resolves outside projectRoot, including through symlinks.
func SkillWithin(skillPath, configDir, projectRoot string) (string, error) {
	return skill(skillPath, configDir, projectRoot)
}

// joinRaw joins base and raw without cleaning, preserving ".." components so
// confined resolution can evaluate the OS resolution of the raw path.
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

func skill(skillPath, configDir, projectRoot string) (string, error) {
	if skillPath == "" {
		return "", nil
	}

	// Expand ~ and $VAR before resolution.
	expanded, err := ExpandPath(skillPath)
	if err != nil {
		return "", err
	}
	skillPath = expanded

	checkConfined := func(candidate string) (string, error) {
		if projectRoot == "" {
			return candidate, nil
		}
		// @anchor:config-trust:skill-io-base Anchor a relative candidate to its
		// actual I/O base (the process working directory) before validation so
		// ResolveWithin checks the same file the later os.Stat/os.ReadFile open;
		// resolving it against projectRoot would validate a different path.
		if !filepath.IsAbs(candidate) {
			wd, wdErr := os.Getwd()
			if wdErr != nil {
				return "", fmt.Errorf("failed to resolve working directory: %w", wdErr)
			}
			candidate = joinRaw(wd, candidate)
		}
		if _, err := pathguard.ResolveWithin(projectRoot, projectRoot, candidate); err != nil {
			return "", err
		}
		// Keep the validated raw path so the OS resolves components such as
		// "link/.." through the symlink instead of reading the lexically
		// cleaned path (a different file).
		return candidate, nil
	}

	var tried []string

	// Step 1: Direct resolution.
	resolved := skillPath
	if !filepath.IsAbs(skillPath) {
		if projectRoot == "" {
			resolved = filepath.Join(configDir, skillPath)
		} else {
			resolved = joinRaw(configDir, skillPath)
		}
	}
	resolved, err = checkConfined(resolved)
	if err != nil {
		return "", err
	}

	info, err := os.Stat(resolved)
	if err == nil && !info.IsDir() {
		data, readErr := os.ReadFile(resolved)
		if readErr != nil {
			return "", fmt.Errorf("failed to read skill: %w", readErr)
		}
		return string(data), nil
	}
	tried = append(tried, resolved)

	// Step 2: Directory with SKILL.md.
	if err == nil && info.IsDir() {
		skillFile := filepath.Join(resolved, "SKILL.md")
		if projectRoot != "" {
			skillFile = joinRaw(resolved, "SKILL.md")
		}
		candidate, checkErr := checkConfined(skillFile)
		if checkErr != nil {
			return "", checkErr
		}
		if fi, statErr := os.Stat(candidate); statErr == nil && !fi.IsDir() {
			data, readErr := os.ReadFile(candidate)
			if readErr != nil {
				return "", fmt.Errorf("failed to read skill: %w", readErr)
			}
			return string(data), nil
		}
		tried = append(tried, candidate)
	}

	// Step 3: Bare name in skills directory.
	if !strings.Contains(skillPath, "/") && !strings.Contains(skillPath, string(filepath.Separator)) {
		skillFile := filepath.Join(configDir, "skills", skillPath, "SKILL.md")
		if projectRoot != "" {
			skillFile = joinRaw(joinRaw(joinRaw(configDir, "skills"), skillPath), "SKILL.md")
		}
		candidate, checkErr := checkConfined(skillFile)
		if checkErr != nil {
			return "", checkErr
		}
		if fi, statErr := os.Stat(candidate); statErr == nil && !fi.IsDir() {
			data, readErr := os.ReadFile(candidate)
			if readErr != nil {
				return "", fmt.Errorf("failed to read skill: %w", readErr)
			}
			return string(data), nil
		}
		tried = append(tried, candidate)
	}

	return "", fmt.Errorf("skill not found: tried %s", strings.Join(tried, ", "))
}
