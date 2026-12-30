package tool

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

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

// @anchor:command-validation:policy Treat a '/' as the start of an absolute path only when it begins a shell word or follows a shell expansion; a '/' elsewhere in a word is a relative path separator and stays allowed.
// lexCommand scans a command string once, shell-quote aware, and returns:
//
//   - operands: the shell words of the command with quotes removed and
//     adjacent quoted and unquoted fragments joined, so "sub/'../file'" yields
//     "sub/../file" and "'build(v1)-linux/output.txt'" stays a single operand
//     with its parentheses intact. Word boundaries are unquoted whitespace and
//     unquoted shell syntax; quoted metacharacters are plain operand content.
//   - absCandidates: one entry per '/' that starts an absolute path, extended
//     across path characters. A '/' starts an absolute path when it begins a
//     shell word — at the start of the command, after unquoted whitespace or
//     an operator ('=', ':', ';', '|', '&', '<', '>', '(', ')', '{', '}', ','
//     or a backtick), possibly through an opening quote — or when the word
//     prefix contains a shell expansion ('$NAME', '${...}', '$(...)', backtick
//     substitution), which can be empty or absolute ("$X/etc/passwd" with X
//     empty, "${p}etc/passwd" with p="/"). Any other '/' inside a word is a
//     relative path separator ("src/main.go").
//
// Quoting is honored throughout: nothing expands inside single quotes, so
// "'$X/etc/passwd'" is a literal relative filename, while '$' and backticks
// still expand inside double quotes. '\' escapes the next character outside
// single quotes.
func lexCommand(s string) (operands []string, absCandidates []string) {
	const (
		quotedNone = iota
		quotedSingle
		quotedDouble
	)
	state := quotedNone
	var operand []byte
	atWordStart := true    // the next content character starts a new shell word
	wordExpansion := false // the word so far contains a shell expansion

	appendContent := func(c byte) {
		operand = append(operand, c)
		atWordStart = false
	}
	flush := func() {
		if len(operand) > 0 {
			operands = append(operands, string(operand))
			operand = operand[:0]
		}
	}

	for i := 0; i < len(s); i++ {
		c := s[i]

		// '\' escapes the next character outside single quotes; the escaped
		// character is literal operand content.
		if c == '\\' && state != quotedSingle && i+1 < len(s) {
			i++
			appendContent(s[i])
			continue
		}

		// Quotes join with adjacent text into one shell word: they neither
		// flush the operand nor consume atWordStart, so "'/etc/passwd'" and
		// "''/etc/passwd" still begin with an absolute path.
		switch {
		case state == quotedNone && c == '\'':
			state = quotedSingle
			continue
		case state == quotedNone && c == '"':
			state = quotedDouble
			continue
		case state == quotedSingle && c == '\'':
			state = quotedNone
			continue
		case state == quotedDouble && c == '"':
			state = quotedNone
			continue
		}

		// Decide the '/' before other content: a '/' at a word start or with
		// an expansion in the word prefix starts an absolute path; anywhere
		// else in a word it is a relative path separator. The candidate is
		// recorded but scanning continues, so the operand text keeps the '/'
		// for the traversal and symlink checks.
		if c == '/' {
			if atWordStart || wordExpansion {
				j := i + 1
				for j < len(s) && isPathChar(s[j]) {
					j++
				}
				absCandidates = append(absCandidates, s[i:j])
			}
			appendContent(c)
			continue
		}

		switch state {
		case quotedSingle:
			// Everything inside single quotes is literal; nothing expands.
			appendContent(c)
		case quotedDouble:
			// '$' and backticks expand inside double quotes; other
			// metacharacters, including parentheses and braces, are literal.
			if c == '$' || c == '`' {
				wordExpansion = true
			}
			appendContent(c)
		default:
			switch c {
			case ' ', '\t', '\n', '\v', '\f', '\r', ';', '|', '&', '<', '>', '=':
				// The word ends here; the next content character starts a new
				// word with no expansion prefix.
				flush()
				atWordStart = true
				wordExpansion = false
			case '(', ')', '{', '}', '`':
				// Word-internal shell syntax: "$(cmd)text", "${x}text" and
				// "`cmd`text" are single words, so an expansion earlier in the
				// word persists past these characters, and a '/' right after
				// one of them still starts an absolute path.
				flush()
				atWordStart = true
				if c == '`' {
					wordExpansion = true
				}
			case ':', ',':
				// Not a word boundary ("HEAD:ref", "{a,b}"), but a '/' right
				// after one still starts an absolute path
				// ("PATH=/usr/bin:/bin", "{a,/etc}"). An expansion earlier in
				// the word persists.
				appendContent(c)
				atWordStart = true
			case '$':
				// Variable or parameter expansion begins the word.
				wordExpansion = true
				appendContent(c)
			default:
				appendContent(c)
			}
		}
	}
	flush()
	return operands, absCandidates
}

// resolveOperand walks the operand's '/'-separated components from base in
// filesystem order, resolving symlinks as each component is reached, and
// returns the resulting path. Components that do not exist yet are kept
// lexically. Walking in order matters: lexical cleaning would collapse
// "public/.." before the "public" symlink is resolved, hiding an escape the
// shell still performs.
func resolveOperand(base, operand string) string {
	cur := base
	for _, part := range strings.Split(operand, "/") {
		switch part {
		case "", ".":
			continue
		case "..":
			cur = filepath.Dir(cur)
		default:
			next := filepath.Join(cur, part)
			if resolved, err := filepath.EvalSymlinks(next); err == nil {
				next = resolved
			}
			cur = next
		}
	}
	return cur
}

// Regex to match HTTP/HTTPS URLs so their path segments can be masked before the
// absolute-path scan. Stops at whitespace, quotes, and shell metacharacters so
// redirections like >/tmp/out are not swallowed into the URL match.
var urlRe = regexp.MustCompile(`https?://[^\s'` + "`" + `";<>|&()]+`)

// Regex to match .. as a path component (not inside a filename like file..bak)
// Matches: standalone "..", "../something", "something/..", "something/../other"
var dotDotRe = regexp.MustCompile(`(?:^|/)\.\.(?:/|$)`)

// Regex to match tilde in shell expansion position: a bare "~", a named-user
// "~user", or the PWD/OLDPWD forms "~+" and "~-", at the start of a token
// (after whitespace, a quote, '=' or ':', or at the start of the command)
// followed by '/', the end of the token, or whitespace. A tilde inside a
// filename such as "file~backup" is not in expansion position and is left alone.
var tildeRe = regexp.MustCompile(`(?:^|[\s=:'"])~(?:\+|\-|[\w.-]+)?(?:/|$|\s)`)

// prefixBeforeParentTraversal returns the operand text before the first ".."
// path component matched by dotDotRe.
func prefixBeforeParentTraversal(token string) string {
	loc := dotDotRe.FindStringIndex(token)
	if loc == nil {
		return ""
	}
	return strings.TrimSuffix(token[:loc[0]], "/")
}

// hasShellExpansionBeforeParentTraversal reports whether prefix (the text
// before a ".." path component) contains shell syntax that can expand to an
// arbitrary path, so a following ".." cannot be validated lexically.
func hasShellExpansionBeforeParentTraversal(prefix string) bool {
	if prefix == "" {
		return false
	}
	if strings.Contains(prefix, "$") || strings.Contains(prefix, "`") {
		return true
	}
	if strings.HasPrefix(prefix, "~+") || strings.HasPrefix(prefix, "~-") {
		return true
	}
	if strings.Contains(prefix, "/~+") || strings.Contains(prefix, "/~-") {
		return true
	}
	return false
}

// @anchor:command-validation:boundary Validate the top-level command and any quoted commands passed to nested shells or eval, and refuse absolute paths containing "..", traversal, and symlink escapes including bare relative operands.
// validateCommand performs heuristic validation of a shell command string to detect
// attempts to access files outside the given workdir. It scans the raw command string
// for: (1) absolute paths not within workdir, including absolute paths containing "..",
// (2) ".." path components that resolve outside workdir, (3) tilde "~" in shell
// expansion position, and (4) relative operands (with or without "/") that resolve
// through symlinks outside workdir. Quoted commands passed to nested shells (sh -c,
// bash -c, and similar) or eval are validated recursively with the same rules.
//
// This is a heuristic guard — not airtight. Shell is Turing-complete, and static
// command text cannot close script/interpreted indirection (sh run.sh, python3 x.py,
// make, . ./x), encoded or constructed paths (base64, printf-built slashes), or
// parent-environment /proc reads. It also does not track directory changes within one
// command: "cd sub; cat x" validates x against the workdir, not against sub. For real
// containment, use the command_sandbox setting (when available) or Docker/container
// isolation.
//
// Returns nil if the command passes validation, or an error with an actionable message
// including the pattern type, offending token, and workdir restriction note.
func validateCommand(workdir, command string) error {
	return validateCommandDepth(workdir, command, 0, &nestedValidationBudget{})
}

const (
	maxNestedValidationDepth = 32
	maxNestedValidationWork  = 10_000
)

// nestedValidationBudget shares a bounded work counter across nestedCommands
// scans and recursive nested validation, so a command with many shell-looking
// operands cannot trigger quadratic candidate scanning.
type nestedValidationBudget struct {
	work int
}

func (b *nestedValidationBudget) spend() error {
	b.work++
	if b.work > maxNestedValidationWork {
		return fmt.Errorf("command rejected: nested shell or eval command scan exceeds the validation work limit; simplify the command and keep nested shell or eval arguments within the working directory")
	}
	return nil
}

func isShellCommand(word string) bool {
	switch filepath.Base(word) {
	case "sh", "bash", "dash", "zsh", "ksh", "ash", "mksh", "fish", "csh", "tcsh":
		return true
	default:
		return false
	}
}

// nestedCommands returns the command strings passed to eval or a shell's -c flag
// from the lexed operands, so quoted nested commands can be validated recursively.
func nestedCommands(operands []string, budget *nestedValidationBudget) ([]string, error) {
	if budget == nil {
		budget = &nestedValidationBudget{}
	}
	var nested []string
	appendNested := func(candidate string) error {
		if err := budget.spend(); err != nil {
			return err
		}
		nested = append(nested, candidate)
		return nil
	}
	for i, op := range operands {
		if err := budget.spend(); err != nil {
			return nil, err
		}
		if op == "eval" {
			if i+1 < len(operands) {
				if err := appendNested(strings.Join(operands[i+1:], " ")); err != nil {
					return nil, err
				}
			}
			// eval consumes the rest of its command line; validating the joined
			// string recursively covers later eval tokens without re-validating
			// every token as a separate nested command.
			break
		}
		if !isShellCommand(op) {
			continue
		}
		hasC := false
		for j := i + 1; j < len(operands); j++ {
			if err := budget.spend(); err != nil {
				return nil, err
			}
			arg := operands[j]
			if arg == "--" {
				// Options end here; when -c was seen, the next operand is the
				// command string, not another option.
				if hasC && j+1 < len(operands) {
					if err := appendNested(operands[j+1]); err != nil {
						return nil, err
					}
				}
				break
			}
			// Capture before the "--"-prefix skip below: after -c, a command
			// string may itself start with "--" ('sh -c '--; cat /etc/passwd'').
			// Keeping the exact "--" separator branch first and this capture
			// ahead of the prefix skip is deliberate; swapping them lets
			// --prefixed command strings escape nested validation.
			if hasC {
				if err := appendNested(arg); err != nil {
					return nil, err
				}
			}
			if strings.HasPrefix(arg, "--") {
				continue
			}
			// Shell options are '-' or '+' prefixed: '+' turns a set-option back
			// off ('sh +e -c ...'), so it is an option token too. A bare '-'
			// (stdin) or '+' is an operand.
			if (!strings.HasPrefix(arg, "-") && !strings.HasPrefix(arg, "+")) || arg == "-" || arg == "+" {
				// The first non-option operand is the command string when -c
				// was requested; otherwise it is a script name.
				break
			}
			// Once -c was seen, a '-'/'+'-prefixed token may be the command
			// string itself rather than an option: 'sh -c '-x; cmd'' hands the
			// shell a command string that starts with '-', and a required-option
			// argument convention consumes the token after -c regardless of a
			// leading '-'. It was captured above; keep scanning: when the shell
			// instead parses the token as an option ('sh -c -x 'cmd''), the first
			// non-option operand below is still the command string, and a token
			// consumed as a trailing -o option name is skipped before it is ever
			// seen here.
			// Scan the flag cluster before any attached option name. -o/-O (and
			// +o/+O) consume the rest of the token as an attached option name
			// ('zsh -oerrexit'), so a 'c' there is option-name text, not the -c
			// command flag. A trailing o/O takes the next operand as its option
			// name ('bash -o pipefail', 'sh +o errexit').
			flags := arg[1:]
			if k := strings.IndexAny(flags, "oO"); k >= 0 {
				if strings.ContainsRune(flags[:k], 'c') {
					hasC = true
				}
				if k == len(flags)-1 && j+1 < len(operands) {
					j++
				}
			} else if strings.ContainsRune(flags, 'c') {
				hasC = true
			}
		}
	}
	return nested, nil
}

func validateCommandDepth(workdir, command string, depth int, budget *nestedValidationBudget) error {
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

	// Shell-lex the unmasked command into operands for the traversal and
	// symlink checks, and the URL-masked text into absolute-path candidates.
	// The unmasked text keeps URL path segments subject to the same ".."
	// containment check as earlier versions; the masked text keeps URL paths
	// from looking like filesystem paths.
	operands, _ := lexCommand(command)
	_, candidates := lexCommand(masked)

	// Check for .. traversal escaping workdir (lexically, as before)
	for _, token := range operands {
		if dotDotRe.MatchString(token) {
			if hasShellExpansionBeforeParentTraversal(prefixBeforeParentTraversal(token)) {
				return fmt.Errorf("command rejected: parent traversal in %q after a shell expansion prefix is not allowed; use relative paths that stay within the workdir", token)
			}
			resolved := filepath.Clean(filepath.Join(cleanWorkdir, token))
			if !isWithinDir(resolved, cleanWorkdir) {
				return fmt.Errorf("command rejected: parent traversal in %q escapes the working directory %q; use relative paths that stay within the workdir", token, workdir)
			}
		}
	}

	// Resolve relative operands through symlinks, component by component in
	// filesystem order, and refuse those that leave the workdir: a symlink named
	// "public" pointing outside makes "cat public/passwd" and "cat public/../secret"
	// read outside even though both look relative, and a bare relative symlink
	// ("cat link" where link points outside) must be resolved too. Mirrors the
	// EvalSymlinks containment approach in path_validation.go. Absolute operands
	// are handled by the absolute-path scan below.
	if evalWorkdir, err := filepath.EvalSymlinks(cleanWorkdir); err == nil {
		for _, token := range operands {
			if filepath.IsAbs(token) {
				continue
			}
			if resolved := resolveOperand(evalWorkdir, token); !isWithinDir(resolved, evalWorkdir) {
				return fmt.Errorf("command rejected: path %q resolves through a symlink outside the working directory %q; use paths that stay within the workdir", token, workdir)
			}
		}
	}

	// Check for absolute paths outside workdir. Clean first so a path containing
	// ".." (such as "/dev/../etc/hostname") is checked at its real location and
	// cannot hide behind the /dev/ allowance. Allow cleaned /dev/ device paths.
	for _, match := range candidates {
		cleanPath := filepath.Clean(match)
		if strings.HasPrefix(cleanPath, "/dev/") {
			continue
		}
		if !isWithinDir(cleanPath, cleanWorkdir) {
			return fmt.Errorf("command rejected: absolute path %q is outside the working directory %q; use relative paths instead", match, workdir)
		}
	}

	// Validate quoted commands passed to nested shells or eval with the same rules.
	nested, err := nestedCommands(operands, budget)
	if err != nil {
		return err
	}
	for _, nestedCommand := range nested {
		if depth >= maxNestedValidationDepth {
			return fmt.Errorf("command rejected: nested shell or eval command is nested too deeply to validate; use a single shell command with relative paths inside the working directory %q", workdir)
		}
		if err := validateCommandDepth(workdir, nestedCommand, depth+1, budget); err != nil {
			return err
		}
	}

	return nil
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
