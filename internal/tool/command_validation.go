package tool

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"unicode"
)

// absPathBoundaryChars are the characters after which a '/' begins an absolute
// path: shell word separators (whitespace, quotes), operators (=, :, ;, |, &,
// <, >, comma, brace), and the ends of shell expansions (')' for $(...), '}'
// for ${...}, '`' for backtick substitution). A '/' right after one of these is
// the start of an absolute path, so it is checked against the workdir.
const absPathBoundaryChars = " \t\n\v\f\r'\"=:;|&(){}<>,`"

// isPlainWordChar reports whether c is a plain word character: one that can
// appear in a command token or relative path component (as in "src/main.go")
// without being able to start or expand into an absolute path prefix.
func isPlainWordChar(c byte) bool {
	switch {
	case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', c >= '0' && c <= '9':
		return true
	case c == '_' || c == '.' || c == '@' || c == '+' || c == '-' || c == '%':
		return true
	default:
		return false
	}
}

// isPathChar reports whether c can appear in a path candidate, matching the
// [\w./_-] character class the absolute-path scan has always extended across.
func isPathChar(c byte) bool {
	switch {
	case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', c >= '0' && c <= '9':
		return true
	case c == '_' || c == '.' || c == '-' || c == '/':
		return true
	default:
		return false
	}
}

// @anchor:command-validation:policy Treat a '/' as the start of an absolute path only when it begins a shell word or follows a shell expansion; a '/' after a plain word character is a relative path separator and stays allowed.
// slashStartsAbsPath reports whether the '/' at s[i] starts an absolute path:
//
//   - at the start of the command, or right after a boundary character
//     (whitespace, quote, '=', ':', ';', '|', '&', parenthesis, redirect,
//     brace, comma, or backtick) — so ">/tmp/x", "--out=/tmp/x",
//     "PATH=/usr/bin:/bin", "x;/bin/sh" and "\"/etc\"" are still caught;
//   - right after a shell expansion ('$NAME', '${...}', '$(...)', backtick
//     substitution, '$1'-style parameters) — an expansion can be empty or
//     absolute ("$X/etc/passwd" with X empty, "${p}etc/passwd" with p="/"), so
//     these are refused.
//
// A '/' that follows a plain word character that is not part of an expansion
// is a relative path separator ("src/main.go") and is allowed.
func slashStartsAbsPath(s string, i int) bool {
	if i == 0 {
		return true
	}
	prev := s[i-1]
	if strings.IndexByte(absPathBoundaryChars, prev) >= 0 {
		return true
	}
	if !isPlainWordChar(prev) {
		// Anything else ('$', '?', '*', '[', ...) means the preceding token
		// could be or expand into an absolute prefix; treat it as absolute.
		return true
	}
	// The '/' follows plain word characters. A '$' earlier in that run means
	// the '/' comes right after a variable or parameter expansion ($NAME, $1),
	// which can be empty or absolute, so treat it as absolute too.
	for j := i - 1; j >= 0; j-- {
		if s[j] == '$' {
			return true
		}
		if !isPlainWordChar(s[j]) {
			// The word characters before the '/' end at an expansion closer
			// ('}', ')' or '`') possibly followed by literal text
			// ("${p}etc/passwd" with p="/"), so the '/' still follows an
			// expansion that can be empty or absolute.
			if s[j] == '}' || s[j] == ')' || s[j] == '`' {
				return true
			}
			break
		}
	}
	return false
}

// absPathCandidates returns absolute-path candidates from the (URL-masked)
// command text: every '/' that starts a shell word or follows a shell
// expansion, extended across path characters. A '/' inside a relative path
// ("agent/run_123") is not returned.
func absPathCandidates(s string) []string {
	var candidates []string
	for i := 0; i < len(s); i++ {
		if s[i] != '/' {
			continue
		}
		if !slashStartsAbsPath(s, i) {
			continue
		}
		j := i + 1
		for j < len(s) && isPathChar(s[j]) {
			j++
		}
		candidates = append(candidates, s[i:j])
		i = j
	}
	return candidates
}

// Regex to match HTTP/HTTPS URLs so their path segments can be masked before the
// absolute-path scan. Stops at whitespace, quotes, and shell metacharacters so
// redirections like >/tmp/out are not swallowed into the URL match.
var urlRe = regexp.MustCompile(`https?://[^\s'` + "`" + `";<>|&()]+`)

// Regex to match .. as a path component (not inside a filename like file..bak)
// Matches: standalone "..", "../something", "something/..", "something/../other"
var dotDotRe = regexp.MustCompile(`(?:^|/)\.\.(?:/|$)`)

// Regex to match tilde in shell expansion position: a bare "~" or a
// named-user "~user", at the start of a token (after whitespace, a quote, '='
// or ':', or at the start of the command) followed by '/', the end of the
// token, or whitespace. A tilde inside a filename such as "file~backup" is not
// in expansion position and is left alone.
var tildeRe = regexp.MustCompile(`(?:^|[\s=:'"])~(?:[\w.-]+)?(?:/|$|\s)`)

// validateCommand performs heuristic validation of a shell command string to detect
// attempts to access files outside the given workdir. It scans the raw command string
// for: (1) absolute paths not within workdir, (2) ".." path components that resolve
// outside workdir, and (3) tilde "~" in shell expansion position.
//
// This is a heuristic guard — not airtight. Shell is Turing-complete, and sufficiently
// creative constructs (variable expansion, command substitution, encoding tricks, eval,
// aliases) can bypass this check. For full sandboxing, use Docker/container isolation.
//
// Returns nil if the command passes validation, or an error with an actionable message
// including the pattern type, offending token, and workdir restriction note.
func validateCommand(workdir, command string) error {
	cleanWorkdir := filepath.Clean(workdir)

	// Special case: if workdir is root, allow all absolute paths
	// since everything is within root
	if cleanWorkdir == string(filepath.Separator) {
		return nil
	}

	// Mask HTTP/HTTPS URLs so their path segments are not mistaken for
	// filesystem paths, and so tildes inside URLs (e.g. "?u=~alice") do not
	// look like named-user tilde expansion.
	masked := urlRe.ReplaceAllStringFunc(command, func(match string) string {
		return strings.Repeat("_", len(match))
	})

	// Check for tilde expansion (before absolute path check)
	// This catches cases like "~/secrets" and "~user/.profile" which would
	// otherwise be missed as absolute paths until after shell expansion
	if tildeRe.MatchString(masked) {
		// Find the offending token
		loc := tildeRe.FindStringIndex(masked)
		// Extract context around the match
		start := loc[0]
		end := loc[1]
		offending := strings.TrimSpace(masked[start:end])
		// Strip leading non-tilde prefix character (e.g., '=' from '=~/')
		if idx := strings.Index(offending, "~"); idx > 0 {
			offending = offending[idx:]
		}
		return fmt.Errorf("command rejected: home directory expansion %q is not allowed; use relative paths from the working directory instead", offending)
	}

	// Check for .. traversal escaping workdir
	// Split into shell operands and check each one that contains ..
	// This runs on the unmasked command so URL path segments are still
	// subject to the same containment check as before
	tokens := extractTokens(command)
	for _, token := range tokens {
		if dotDotRe.MatchString(token) {
			resolved := filepath.Clean(filepath.Join(cleanWorkdir, token))
			if !isWithinDir(resolved, cleanWorkdir) {
				return fmt.Errorf("command rejected: parent traversal in %q escapes the working directory %q; use relative paths that stay within the workdir", token, workdir)
			}
		}
	}

	// Check for absolute paths outside workdir
	// Skip tokens that contain ".." as they were already handled above
	// Allow /dev/ paths (device files are system resources, not file system traversal)
	matches := absPathCandidates(masked)
	for _, match := range matches {
		// Skip if this match is part of a parent traversal
		if strings.Contains(match, "..") {
			continue
		}
		// Allow /dev/ device paths
		if strings.HasPrefix(match, "/dev/") {
			continue
		}
		cleanPath := filepath.Clean(match)
		if !isWithinDir(cleanPath, cleanWorkdir) {
			return fmt.Errorf("command rejected: absolute path %q is outside the working directory %q; use relative paths instead", match, workdir)
		}
	}

	return nil
}

// extractTokens splits a command string into shell operands. It splits on
// whitespace and on shell syntax that can be attached to an operand: variable
// assignment '=', quotes, redirection operators, pipes, separators, command
// substitution parentheses, braces, and backticks. This exposes operands such
// as "../secret" in "cat<../secret" and `cat "../secret"` to the parent
// traversal check.
func extractTokens(command string) []string {
	return strings.FieldsFunc(command, func(r rune) bool {
		switch r {
		case '=', '\'', '"', '<', '>', '|', ';', '&', '(', ')', '{', '}', '`':
			return true
		}
		return unicode.IsSpace(r)
	})
}

const (
	envHome   = "HOME"
	envTmpdir = "TMPDIR"
)

// sandboxFixedEnvKeys are always set by sandboxEnv, to the work directory.
var sandboxFixedEnvKeys = []string{envHome, envTmpdir}

// sandboxInheritedEnvKeys are copied from the parent process when non-empty.
var sandboxInheritedEnvKeys = []string{"PATH", "LANG", "LC_ALL", "USER", "LOGNAME", "TERM"}

// SandboxEnvKeys returns every key sandboxEnv sets or inherits. Callers use it
// to reject extra command environment that would duplicate a sandbox entry.
func SandboxEnvKeys() []string {
	keys := make([]string, 0, len(sandboxFixedEnvKeys)+len(sandboxInheritedEnvKeys))
	keys = append(keys, sandboxFixedEnvKeys...)
	return append(keys, sandboxInheritedEnvKeys...)
}

// sandboxEnv builds an explicit environment variable list for sandboxed command execution.
// It sets HOME and TMPDIR to the workdir, inherits PATH and locale/identity/terminal
// variables from the parent process (if set), and strips all other variables.
func sandboxEnv(workdir string) []string {
	env := []string{
		envHome + "=" + workdir,
		envTmpdir + "=" + workdir,
	}

	// Inherit these from parent process if they are set and non-empty
	for _, key := range sandboxInheritedEnvKeys {
		if val := os.Getenv(key); val != "" {
			env = append(env, key+"="+val)
		}
	}

	return env
}
