package tool

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestValidateCommand_AbsolutePathOutsideWorkdir(t *testing.T) {
	workdir := t.TempDir()

	tests := []struct {
		name    string
		command string
	}{
		{"absolute file path", "cat /etc/passwd"},
		{"absolute directory path", "ls /tmp"},
		{"absolute output path", "echo hello > /tmp/out"},
		{"env var with absolute path", "FOO=/etc/passwd cmd"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := validateCommand(workdir, tt.command)
			if err == nil {
				t.Errorf("expected error for command %q, got nil", tt.command)
				return
			}
			if !strings.Contains(err.Error(), "absolute path") {
				t.Errorf("error should contain 'absolute path', got: %v", err)
			}
			// Check that the offending path is mentioned
			foundPath := false
			for _, part := range strings.Split(tt.command, " ") {
				// Check direct paths
				if strings.HasPrefix(part, "/") {
					if strings.Contains(err.Error(), part) {
						foundPath = true
						break
					}
				}
				// Check env var assignments like FOO=/etc/passwd
				if strings.Contains(part, "=") {
					parts := strings.SplitN(part, "=", 2)
					if len(parts) == 2 && strings.HasPrefix(parts[1], "/") {
						if strings.Contains(err.Error(), parts[1]) {
							foundPath = true
							break
						}
					}
				}
			}
			if !foundPath {
				t.Errorf("error should mention the offending path, got: %v", err)
			}
		})
	}
}

func TestValidateCommand_AbsolutePathInsideWorkdir(t *testing.T) {
	workdir := t.TempDir()

	tests := []struct {
		name    string
		command string
	}{
		{"file in workdir", fmt.Sprintf("cat %s/file.txt", workdir)},
		{"workdir itself", fmt.Sprintf("ls %s", workdir)},
		{"nested in workdir", fmt.Sprintf("ls %s", filepath.Join(workdir, "sub", "deep"))},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := validateCommand(workdir, tt.command)
			if err != nil {
				t.Errorf("expected nil error for command %q, got: %v", tt.command, err)
			}
		})
	}
}

func TestValidateCommand_ParentTraversalEscape(t *testing.T) {
	workdir := t.TempDir()

	tests := []struct {
		name    string
		command string
	}{
		{"double parent traversal", "cat ../../etc/passwd"},
		{"triple parent traversal", "cat ../../../etc/shadow"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := validateCommand(workdir, tt.command)
			if err == nil {
				t.Errorf("expected error for command %q, got nil", tt.command)
				return
			}
			if !strings.Contains(err.Error(), "parent traversal") {
				t.Errorf("error should contain 'parent traversal', got: %v", err)
			}
		})
	}
}

func TestValidateCommand_ParentTraversalInside(t *testing.T) {
	workdir := t.TempDir()

	err := validateCommand(workdir, "cat subdir/../file.txt")
	if err != nil {
		t.Errorf("expected nil error for safe parent traversal, got: %v", err)
	}
}

// TestValidateCommand_ParentTraversalAfterExpansionPrefix covers #118: operands such
// as $X/../path or ~+/../path pass the lexical .. check because the expansion text
// is treated as a literal directory name, while the shell expands the prefix elsewhere.
func TestValidateCommand_ParentTraversalAfterExpansionPrefix(t *testing.T) {
	workdir := t.TempDir()

	refused := []struct {
		name    string
		command string
	}{
		{"dollar var before parent", "cat $X/../etc/passwd"},
		{"braced var before parent", "cat ${X}/../etc/passwd"},
		{"command sub before parent", "cat $(cmd)/../etc/passwd"},
		{"tilde plus before parent", "cat ~+/../x"},
		{"tilde plus nested before parent", "cat ~+/subdir/../x"},
		{"tilde minus before parent", "cat ~-/../x"},
	}
	for _, tt := range refused {
		t.Run(tt.name, func(t *testing.T) {
			err := validateCommand(workdir, tt.command)
			if err == nil {
				t.Fatalf("expected error for command %q, got nil", tt.command)
			}
		})
	}

	allowed := []struct {
		name    string
		command string
	}{
		{"ordinary parent inside workdir", "cat subdir/../file.txt"},
	}
	for _, tt := range allowed {
		t.Run(tt.name, func(t *testing.T) {
			if err := validateCommand(workdir, tt.command); err != nil {
				t.Fatalf("expected nil error for command %q, got: %v", tt.command, err)
			}
		})
	}
}

func TestValidateCommand_TildeExpansion(t *testing.T) {
	workdir := t.TempDir()

	tests := []struct {
		name    string
		command string
	}{
		{"tilde at start", "cat ~/secrets"},
		{"tilde as directory", "ls ~/"},
		{"env var with tilde", "FOO=~/bar cmd"},
		{"tilde pwd form", "cat ~+/secrets"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := validateCommand(workdir, tt.command)
			if err == nil {
				t.Errorf("expected error for command %q, got nil", tt.command)
				return
			}
			if !strings.Contains(err.Error(), "home directory") && !strings.Contains(err.Error(), "tilde") {
				t.Errorf("error should contain 'home directory' or 'tilde', got: %v", err)
			}
		})
	}
}

func TestValidateCommand_TildeInFilename(t *testing.T) {
	workdir := t.TempDir()

	tests := []struct {
		name    string
		command string
	}{
		{"file with tilde in name", "cat file~backup"},
		{"echo with tilde", "echo hello~world"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := validateCommand(workdir, tt.command)
			if err != nil {
				t.Errorf("expected nil error for command %q, got: %v", tt.command, err)
			}
		})
	}
}

func TestValidateCommand_DoubleDotInFilename(t *testing.T) {
	workdir := t.TempDir()

	err := validateCommand(workdir, "cat file..bak")
	if err != nil {
		t.Errorf("expected nil error for filename with double dots, got: %v", err)
	}
}

func TestValidateCommand_RelativeCommands(t *testing.T) {
	workdir := t.TempDir()

	tests := []struct {
		name    string
		command string
	}{
		{"echo command", "echo hello"},
		{"ls command", "ls"},
		{"cat relative file", "cat file.txt"},
		{"grep recursive", "grep -r pattern ."},
		{"piped commands", "ls | grep foo"},
		{"redirect output", "echo hello > output.txt"},
		{"semicolon commands", "echo a; echo b"},
		{"and operator", "echo a && echo b"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := validateCommand(workdir, tt.command)
			if err != nil {
				t.Errorf("expected nil error for command %q, got: %v", tt.command, err)
			}
		})
	}
}

func TestValidateCommand_RootWorkdir(t *testing.T) {
	err := validateCommand("/", "cat /etc/passwd")
	if err != nil {
		t.Errorf("expected nil error for root workdir with absolute path, got: %v", err)
	}
}

func TestValidateCommand_ErrorFormat(t *testing.T) {
	workdir := t.TempDir()

	err := validateCommand(workdir, "cat /etc/passwd")
	if err == nil {
		t.Fatal("expected error, got nil")
	}

	errStr := err.Error()

	// Check for pattern type (absolute path)
	if !strings.Contains(errStr, "absolute path") {
		t.Errorf("error should contain pattern type 'absolute path', got: %v", errStr)
	}

	// Check for offending token (/etc/passwd)
	if !strings.Contains(errStr, "/etc/passwd") {
		t.Errorf("error should contain offending token '/etc/passwd', got: %v", errStr)
	}

	// Check for workdir restriction message
	if !strings.Contains(errStr, "working directory") {
		t.Errorf("error should contain workdir restriction message, got: %v", errStr)
	}
}

// envContains checks if a specific environment entry exists in the slice
func envContains(env []string, entry string) bool {
	for _, e := range env {
		if e == entry {
			return true
		}
	}
	return false
}

// envHasPrefix checks if any environment entry starts with the given prefix
func envHasPrefix(env []string, prefix string) bool {
	for _, e := range env {
		if strings.HasPrefix(e, prefix) {
			return true
		}
	}
	return false
}

func TestSandboxEnv_HomeSetToWorkdir(t *testing.T) {
	workdir := t.TempDir()
	env := sandboxEnv(workdir)
	if !envContains(env, "HOME="+workdir) {
		t.Errorf("expected HOME=%q in env, got: %v", workdir, env)
	}
}

func TestSandboxEnv_TmpdirSetToWorkdir(t *testing.T) {
	workdir := t.TempDir()
	env := sandboxEnv(workdir)
	if !envContains(env, "TMPDIR="+workdir) {
		t.Errorf("expected TMPDIR=%q in env, got: %v", workdir, env)
	}
}

func TestSandboxEnv_PathInherited(t *testing.T) {
	t.Setenv("PATH", "/usr/bin:/bin")
	workdir := t.TempDir()
	env := sandboxEnv(workdir)
	if !envContains(env, "PATH=/usr/bin:/bin") {
		t.Errorf("expected PATH=/usr/bin:/bin in env, got: %v", env)
	}
}

func TestSandboxEnv_StripsNonAllowlisted(t *testing.T) {
	t.Setenv("SECRET_API_KEY", "leaked")
	t.Setenv("EDITOR", "vim")
	workdir := t.TempDir()
	env := sandboxEnv(workdir)
	if envHasPrefix(env, "SECRET_API_KEY=") {
		t.Errorf("SECRET_API_KEY should not be in env, got: %v", env)
	}
	if envHasPrefix(env, "EDITOR=") {
		t.Errorf("EDITOR should not be in env, got: %v", env)
	}
}

func TestValidateCommand_DevPathAllowed(t *testing.T) {
	workdir := t.TempDir()

	tests := []struct {
		name    string
		command string
	}{
		{"dev zero", "dd if=/dev/zero bs=1024 count=1"},
		{"dev null", "echo hello > /dev/null"},
		{"dev urandom", "head -c 16 /dev/urandom"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := validateCommand(workdir, tt.command)
			if err != nil {
				t.Errorf("expected nil error for command %q, got: %v", tt.command, err)
			}
		})
	}
}

func TestValidateCommand_CompoundCommandOneBad(t *testing.T) {
	workdir := t.TempDir()

	tests := []struct {
		name    string
		command string
	}{
		{"semicolon with bad path", "echo ok; cat /etc/passwd"},
		{"and with bad path", "echo ok && cat /etc/passwd"},
		{"pipe with bad path", "echo ok | tee /tmp/out"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := validateCommand(workdir, tt.command)
			if err == nil {
				t.Errorf("expected error for command %q, got nil", tt.command)
			}
		})
	}
}

func TestValidateCommand_URLs(t *testing.T) {
	workdir := t.TempDir()

	tests := []struct {
		name    string
		command string
		wantErr bool
	}{
		{"https URL with path", `curl https://api.example.com/api/v2/data`, false},
		{"http localhost URL", `curl http://localhost:8080/graphql`, false},
		{"URL inside quotes", `node -e 'fetch("https://youtube.com/api/v2/transcripts")'`, false},
		{"URL with sensitive-looking path", `curl https://example.com/etc/passwd`, false},
		{"URL with query tilde and slash", `curl 'https://example.com/?u=~alice/x'`, false},
		{"URL then spaced redirect to bad path", `curl https://example.com/api/v2 > /tmp/out`, true},
		{"no-space redirect after URL", `curl https://example.com/api>/tmp/out`, true},
		{"ftp scheme not masked", `curl ftp://example.com/etc/passwd`, true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := validateCommand(workdir, tt.command)
			if tt.wantErr && err == nil {
				t.Errorf("expected error for command %q, got nil", tt.command)
			}
			if !tt.wantErr && err != nil {
				t.Errorf("expected nil error for command %q, got: %v", tt.command, err)
			}
		})
	}
}

// TestValidateCommand_RelativePathsWithSlash covers commands whose relative
// paths contain '/'. In axe v1.13.0 every one of these was refused because the
// absolute-path scan treated the text after any '/' as an absolute path.
func TestValidateCommand_RelativePathsWithSlash(t *testing.T) {
	workdir := t.TempDir()

	tests := []struct {
		name    string
		command string
	}{
		{"git checkout branch with slash", "git checkout -b agent/run_123"},
		{"git push refspec", "git push origin HEAD:agent/run_123"},
		{"git push branch", "git push origin agent/run_123"},
		{"git log remote branch", "git log origin/main"},
		{"gh api repo path", "gh api repos/owner/repo/pulls"},
		{"gh api with flags", "gh api -X POST repos/o/r/pulls -f head=agent/run_1 -f base=main"},
		{"cat source file", "cat src/main.go"},
		{"redirect into relative dir", "echo hi > out/notes.txt"},
		{"mkdir nested dirs", "mkdir -p a/b/c"},
		{"npm scoped package", "npm install @scope/pkg"},
		{"tar with relative dir", "tar -C sub/dir -xf a.tgz"},
		{"cp relative paths", "cp a/x.txt b/y.txt"},
		{"redirect attached to relative dir", "cat<src/main.go"},
		{"quoted traversal that stays inside", `echo "subdir/../file"`},
		{"quoted fragment traversal that stays inside", `cat sub/'../file'`},
		{"quoted literal parens in filename", `cat 'build(v1)-linux/output.txt'`},
		{"double-quoted literal parens in filename", `cat "build(v1)-linux/output.txt"`},
		{"literal braces in filename", `cat {x}etc/passwd`},
		{"single-quoted dollar is literal", `cat '$X/etc/passwd'`},
		// Cases that were already allowed and must stay allowed.
		{"dot slash", "go test ./..."},
		{"dot slash nested", "ls ./a/b"},
		{"https URL", "curl -fsS https://example.com/a/b"},
		{"dev null", "cat /dev/null"},
		{"absolute path inside workdir", fmt.Sprintf("cat %s/file", workdir)},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := validateCommand(workdir, tt.command)
			if err != nil {
				t.Errorf("expected nil error for command %q, got: %v", tt.command, err)
			}
		})
	}
}

// TestValidateCommand_AbsoluteAfterBoundaryOrExpansion covers '/' that still
// starts an absolute path: at a shell word boundary or right after a shell
// expansion. These must stay refused.
func TestValidateCommand_AbsoluteAfterBoundaryOrExpansion(t *testing.T) {
	workdir := t.TempDir()

	tests := []struct {
		name    string
		command string
	}{
		{"absolute path", "cat /etc/passwd"},
		{"root directory", "ls /"},
		{"cd absolute", "cd /tmp"},
		{"redirect without space", "echo x >/tmp/out"},
		{"flag value", "cmd --out=/tmp/x"},
		{"env assignment", "PATH=/usr/bin:/bin ls"},
		{"semicolon", "x;/bin/sh"},
		{"pipe", "a|/bin/cat"},
		{"double quoted", `cat "/etc/passwd"`},
		{"single quoted", `cat '/etc/passwd'`},
		{"variable expansion", "cat $X/etc/passwd"},
		{"braced variable expansion", "cat ${X}/etc/passwd"},
		{"command substitution", "cat $(echo)/etc/passwd"},
		{"backtick substitution", "cat `echo`/etc/passwd"},
		{"parent traversal in relative path", "cat agent/../../etc/passwd"},
		{"parent traversal after redirect operator", "cat<../secret"},
		{"parent traversal in double quotes", `cat "../secret"`},
		{"parent traversal after redirect without space", "echo x >../out"},
		{"tilde", "cat ~/x"},
		{"named-user tilde", "cat ~alice/.profile"},
		{"named-user tilde at end", "cat ~root"},
		{"expansion with literal suffix", "cat ${p}etc/passwd"},
		{"command substitution with literal suffix", "cat $(echo)etc/passwd"},
		{"quoted substitution with literal suffix", `cat "$(pwd)etc/passwd"`},
		{"substitution with quoted paren argument", `cat "$(printf '\057' '(')etc/passwd"`},
		{"variable then quoted fragment", `cat $p'etc/passwd'`},
		{"octal slash via variable then literal suffix", `p=$(printf '\057'); cat ${p}etc/passwd`},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := validateCommand(workdir, tt.command)
			if err == nil {
				t.Errorf("expected error for command %q, got nil", tt.command)
			}
		})
	}
}

func TestValidateCommand_QuotedAbsolutePathRejected(t *testing.T) {
	workdir := t.TempDir()

	// Per spec: quoted paths are still detected. This is a known conservative
	// false positive — the path is a string argument, not a file access.
	err := validateCommand(workdir, `echo "/etc/passwd"`)
	if err == nil {
		t.Error("expected error for quoted absolute path (conservative rejection per spec), got nil")
	}
}

func TestSandboxEnvKeys_CoversSandboxEnv(t *testing.T) {
	// Set every inherited key so sandboxEnv emits it.
	t.Setenv("PATH", "/usr/bin:/bin")
	t.Setenv("LANG", "C.UTF-8")
	t.Setenv("LC_ALL", "C.UTF-8")
	t.Setenv("USER", "tester")
	t.Setenv("LOGNAME", "tester")
	t.Setenv("TERM", "xterm")

	workdir := t.TempDir()
	env := sandboxEnv(workdir)

	for _, key := range SandboxEnvKeys() {
		if !envHasPrefix(env, key+"=") {
			t.Errorf("SandboxEnvKeys lists %q but sandboxEnv does not emit it: %v", key, env)
		}
	}
	for _, entry := range env {
		key, _, _ := strings.Cut(entry, "=")
		found := false
		for _, k := range SandboxEnvKeys() {
			if k == key {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("sandboxEnv emits %q which SandboxEnvKeys does not list", key)
		}
	}
}

// TestValidateCommand_SymlinkEscape verifies that relative operands containing
// '/' are refused when they resolve through a symlink outside the workdir,
// mirroring the EvalSymlinks containment check used by the file tools.
func TestValidateCommand_SymlinkEscape(t *testing.T) {
	workdir := t.TempDir()
	outside := t.TempDir()

	// A symlink inside the workdir pointing to a directory outside it.
	if err := os.Symlink(outside, filepath.Join(workdir, "public")); err != nil {
		t.Fatalf("failed to create symlink: %v", err)
	}
	if err := os.WriteFile(filepath.Join(outside, "passwd"), []byte("x"), 0644); err != nil {
		t.Fatalf("failed to write outside file: %v", err)
	}

	refused := []struct {
		name    string
		command string
	}{
		{"existing file through symlink", "cat public/passwd"},
		{"new file through symlink", "echo hi > public/newfile"},
		// Lexical cleaning would collapse "public/.." before the symlink is
		// resolved, hiding the escape; the check must walk components in
		// filesystem order.
		{"symlink then parent step", "cat public/../secret"},
	}

	for _, tt := range refused {
		t.Run(tt.name, func(t *testing.T) {
			err := validateCommand(workdir, tt.command)
			if err == nil {
				t.Errorf("expected error for command %q, got nil", tt.command)
			}
		})
	}

	// A real directory inside the workdir keeps relative paths allowed.
	realDir := filepath.Join(workdir, "sub")
	if err := os.MkdirAll(realDir, 0755); err != nil {
		t.Fatalf("failed to create dir: %v", err)
	}
	for _, command := range []string{"cat sub/notes.txt", "mkdir -p sub/a/b", "cat sub/../file"} {
		if err := validateCommand(workdir, command); err != nil {
			t.Errorf("expected nil error for command %q with a real directory, got: %v", command, err)
		}
	}

	// Quoted metacharacters stay part of one operand, so the symlink check
	// inspects the same path the shell opens.
	quoted := filepath.Join(workdir, "build(v1)-linux")
	if err := os.Symlink(outside, quoted); err != nil {
		t.Fatalf("failed to create quoted-name symlink: %v", err)
	}
	if err := validateCommand(workdir, `cat 'build(v1)-linux/output.txt'`); err == nil {
		t.Error("expected error for relative path through quoted-name symlink, got nil")
	}
	if err := os.Remove(quoted); err != nil {
		t.Fatalf("failed to remove quoted-name symlink: %v", err)
	}
	if err := os.MkdirAll(quoted, 0755); err != nil {
		t.Fatalf("failed to create real quoted-name dir: %v", err)
	}
	if err := validateCommand(workdir, `cat 'build(v1)-linux/output.txt'`); err != nil {
		t.Errorf("expected nil error for real quoted-name directory, got: %v", err)
	}
}

// TestValidateCommand_RejectsSecurityBypasses covers the default-on fixes for
// F1 (quoted nested shell/eval), F2 (absolute path containing ".."), and F5
// (bare relative symlink) from the security-hardening plan.
func TestValidateCommand_RejectsSecurityBypasses(t *testing.T) {
	workdir := t.TempDir()
	outside := t.TempDir()
	outsideFile := filepath.Join(outside, "passwd")
	if err := os.WriteFile(outsideFile, []byte("secret"), 0644); err != nil {
		t.Fatalf("failed to write outside file: %v", err)
	}
	if err := os.Symlink(outsideFile, filepath.Join(workdir, "link")); err != nil {
		t.Fatalf("failed to create bare symlink: %v", err)
	}

	tests := []struct {
		name        string
		command     string
		wantMessage string
		wantToken   string
	}{
		{"nested shell single quoted", `sh -c 'cat /etc/passwd'`, "absolute path", "/etc/passwd"},
		{"nested shell double quoted", `sh -c "cat /etc/passwd"`, "absolute path", "/etc/passwd"},
		{"eval single quoted", `eval 'cat /etc/passwd'`, "absolute path", "/etc/passwd"},
		{"nested shell traversal", `sh -c 'cat ../../etc/passwd'`, "parent traversal", "../../etc/passwd"},
		{"nested eval bare symlink", `eval 'cat link'`, "symlink", "link"},
		{"absolute path containing parent traversal", `cat /dev/../etc/hostname`, "absolute path", "/dev/../etc/hostname"},
		{"bare relative symlink", `cat link`, "symlink", "link"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := validateCommand(workdir, tt.command)
			if err == nil {
				t.Fatalf("expected error for command %q, got nil", tt.command)
			}
			if !strings.Contains(err.Error(), tt.wantMessage) {
				t.Errorf("error for %q should contain %q, got: %v", tt.command, tt.wantMessage, err)
			}
			if !strings.Contains(err.Error(), tt.wantToken) {
				t.Errorf("error for %q should mention offending token %q, got: %v", tt.command, tt.wantToken, err)
			}
			if !strings.Contains(err.Error(), "working directory") {
				t.Errorf("error for %q should be actionable and name the working directory, got: %v", tt.command, err)
			}
		})
	}
}

func TestValidateCommand_NestedShellVariants(t *testing.T) {
	workdir := t.TempDir()

	tests := []struct {
		name      string
		command   string
		wantToken string
	}{
		{"bash -c", `bash -c 'cat /etc/passwd'`, "/etc/passwd"},
		{"ash -c", `ash -c 'cat /etc/passwd'`, "/etc/passwd"},
		{"mksh -c", `mksh -c 'cat /etc/passwd'`, "/etc/passwd"},
		{"fish -c", `fish -c 'cat /etc/passwd'`, "/etc/passwd"},
		{"csh -c", `csh -c 'cat /etc/passwd'`, "/etc/passwd"},
		{"tcsh -c", `tcsh -c 'cat /etc/passwd'`, "/etc/passwd"},
		{"combined -ec flags", `sh -ec 'cat /etc/passwd'`, "/etc/passwd"},
		{"combined -lc flags", `sh -lc 'cat /etc/passwd'`, "/etc/passwd"},
		{"single-quoted outer mixed quotes", `sh -c 'cat "/etc/passwd"'`, "/etc/passwd"},
		{"double-quoted outer mixed quotes", `sh -c "cat '/etc/passwd'"`, "/etc/passwd"},
		{"command string after double dash", `sh -c -- 'cat /etc/passwd'`, "/etc/passwd"},
		{"combined flags with double dash", `sh -ec -- 'cat /etc/passwd'`, "/etc/passwd"},
		{"command string starting with dash", `sh -c '-x; cat /etc/passwd'`, "/etc/passwd"},
		{"cluster flags with dash-leading command string", `sh -ec '-x; cat /etc/passwd'`, "/etc/passwd"},
		{"dash-leading command string after double dash", `sh -c -- '-x; cat /etc/passwd'`, "/etc/passwd"},
		{"command string starting with double dash", `sh -c '--; cat /etc/passwd'`, "/etc/passwd"},
		{"command string starting with triple dash", `sh -c '---x; cat /etc/passwd'`, "/etc/passwd"},
		{"option argument before -c", `bash -o pipefail -c 'cat /etc/passwd'`, "/etc/passwd"},
		{"plus-prefixed option before -c", `sh +e -c 'cat /etc/passwd'`, "/etc/passwd"},
		{"plus-prefixed -o with argument before -c", `sh +o errexit -c 'cat /etc/passwd'`, "/etc/passwd"},
		{"attached -o option name before -c", `zsh -oerrexit -c 'cat /etc/passwd'`, "/etc/passwd"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := validateCommand(workdir, tt.command)
			if err == nil {
				t.Fatalf("expected error for command %q, got nil", tt.command)
			}
			if !strings.Contains(err.Error(), "absolute path") {
				t.Errorf("error for %q should contain 'absolute path', got: %v", tt.command, err)
			}
			if !strings.Contains(err.Error(), tt.wantToken) {
				t.Errorf("error for %q should mention offending token %q, got: %v", tt.command, tt.wantToken, err)
			}
			if !strings.Contains(err.Error(), "working directory") {
				t.Errorf("error for %q should name the working directory, got: %v", tt.command, err)
			}
		})
	}
}

func TestValidateCommand_DoubleDashBeforeCommandFlag(t *testing.T) {
	workdir := t.TempDir()

	// After "--", -c is a script-name operand rather than an option, so the
	// trailing text is not executed as a nested command string.
	if err := validateCommand(workdir, `sh -- -c 'cat /etc/passwd'`); err != nil {
		t.Errorf("expected nil error when -- ends shell options before -c, got: %v", err)
	}
}

func TestValidateCommand_NestedValidationDepthLimit(t *testing.T) {
	workdir := t.TempDir()

	tests := []struct {
		name        string
		command     string
		wantErr     bool
		wantMessage string
		wantToken   string
	}{
		{
			name:        "chained eval rejected",
			command:     `eval 'eval "cat /etc/passwd"'`,
			wantErr:     true,
			wantMessage: "absolute path",
			wantToken:   "/etc/passwd",
		},
		{
			name:    "nesting at limit allowed",
			command: strings.Repeat("eval ", maxNestedValidationDepth) + "echo hi",
		},
		{
			name:        "nesting beyond limit rejected",
			command:     strings.Repeat("eval ", maxNestedValidationDepth+1) + "echo hi",
			wantErr:     true,
			wantMessage: "nested too deeply",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := validateCommand(workdir, tt.command)
			if !tt.wantErr {
				if err != nil {
					t.Errorf("expected nil error for command %q, got: %v", tt.command, err)
				}
				return
			}
			if err == nil {
				t.Fatalf("expected error for command %q, got nil", tt.command)
			}
			if !strings.Contains(err.Error(), tt.wantMessage) {
				t.Errorf("error for %q should contain %q, got: %v", tt.command, tt.wantMessage, err)
			}
			if tt.wantToken != "" && !strings.Contains(err.Error(), tt.wantToken) {
				t.Errorf("error for %q should mention offending token %q, got: %v", tt.command, tt.wantToken, err)
			}
			if !strings.Contains(err.Error(), "working directory") {
				t.Errorf("error for %q should name the working directory, got: %v", tt.command, err)
			}
		})
	}
}

func TestValidateCommand_AbsolutePathTraversalShapes(t *testing.T) {
	workdir := t.TempDir()
	workdirTraversal := workdir + "/../etc/hostname"

	tests := []struct {
		name      string
		command   string
		wantToken string
	}{
		{"workdir with parent traversal", "cat " + workdirTraversal, workdirTraversal},
		{"tmp with parent traversal", "cat /tmp/../etc/hostname", "/tmp/../etc/hostname"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := validateCommand(workdir, tt.command)
			if err == nil {
				t.Fatalf("expected error for command %q, got nil", tt.command)
			}
			if !strings.Contains(err.Error(), "absolute path") {
				t.Errorf("error for %q should contain 'absolute path', got: %v", tt.command, err)
			}
			if !strings.Contains(err.Error(), tt.wantToken) {
				t.Errorf("error for %q should mention offending token %q, got: %v", tt.command, tt.wantToken, err)
			}
			if !strings.Contains(err.Error(), "working directory") {
				t.Errorf("error for %q should name the working directory, got: %v", tt.command, err)
			}
		})
	}
}

func TestValidateCommand_SymlinkChainBareOperand(t *testing.T) {
	workdir := t.TempDir()
	if err := os.Symlink("/etc/passwd", filepath.Join(workdir, "link2")); err != nil {
		t.Fatalf("failed to create link2: %v", err)
	}
	if err := os.Symlink("link2", filepath.Join(workdir, "link1")); err != nil {
		t.Fatalf("failed to create link1: %v", err)
	}

	err := validateCommand(workdir, "cat link1")
	if err == nil {
		t.Fatal("expected error for bare relative operand through symlink chain, got nil")
	}
	if !strings.Contains(err.Error(), "symlink") {
		t.Errorf("error should contain 'symlink', got: %v", err)
	}
	if !strings.Contains(err.Error(), "link1") {
		t.Errorf("error should mention offending token 'link1', got: %v", err)
	}
	if !strings.Contains(err.Error(), "working directory") {
		t.Errorf("error should name the working directory, got: %v", err)
	}
}

// TestValidateCommand_AllowsLegitimateRelativeForms guards the no-regression
// list from milestone 001, including inside nested shell/eval commands.
func TestValidateCommand_AllowsLegitimateRelativeForms(t *testing.T) {
	workdir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(workdir, "src"), 0755); err != nil {
		t.Fatalf("failed to create src dir: %v", err)
	}
	if err := os.WriteFile(filepath.Join(workdir, "src", "main.go"), []byte("package main\n"), 0644); err != nil {
		t.Fatalf("failed to write main.go: %v", err)
	}

	tests := []struct {
		name    string
		command string
	}{
		{"git branch with slash", "git checkout -b agent/run_1"},
		{"gh api path", "gh api repos/owner/repo/pulls"},
		{"cat relative source file", "cat src/main.go"},
		{"nested shell relative command", `sh -c 'cat src/main.go'`},
		{"nested eval relative command", `eval 'cat src/main.go'`},
		{"nested shell with option flags", `sh -e -c 'cat src/main.go'`},
		{"nested shell with attached option", `zsh -oerrexit -c 'cat src/main.go'`},
		{"nested shell long option before -c", `bash --norc -c 'cat src/main.go'`},
		{"nested shell dash-leading command string", `sh -c '-x; cat src/main.go'`},
		{"nested shell cluster flags dash-leading command string", `sh -ec '-x; cat src/main.go'`},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if err := validateCommand(workdir, tt.command); err != nil {
				t.Errorf("expected nil error for command %q, got: %v", tt.command, err)
			}
		})
	}
}

// TestNestedCommands_OptionFlagScanning checks how nestedCommands scans shell
// option tokens: '+' turns a set-option back off and is an option prefix just
// like '-'; a trailing '-o'/'+o' takes the next operand as its option name; an
// attached option name after '-o' ("-oerrexit") does not hide a following -c
// and its own text is not mistaken for the -c flag.
func TestNestedCommands_OptionFlagScanning(t *testing.T) {
	tests := []struct {
		name     string
		operands []string
		want     []string
	}{
		{"plus-prefixed option", []string{"sh", "+e", "-c", "cat file"}, []string{"cat file"}},
		{"plus-prefixed -o with argument", []string{"sh", "+o", "errexit", "-c", "cat file"}, []string{"cat file"}},
		{"attached -o option name", []string{"zsh", "-oerrexit", "-c", "cat file"}, []string{"cat file"}},
		{"-o with argument operand", []string{"bash", "-o", "pipefail", "-c", "cat file"}, []string{"cat file"}},
		{"combined -ec flags", []string{"sh", "-ec", "cat file"}, []string{"cat file"}},
		{"combined -lc flags", []string{"sh", "-lc", "cat file"}, []string{"cat file"}},
		{"-c flag inside option name is not the command flag", []string{"zsh", "-onoclobber", "script.sh", "arg1"}, nil},
		{"script name without -c is not a nested command", []string{"sh", "script.sh"}, nil},
		{"double dash ends options", []string{"sh", "--", "-c", "cat file"}, nil},
		{"dash-leading command string after -c", []string{"sh", "-c", "-x; cat /etc/passwd"}, []string{"-x; cat /etc/passwd"}},
		{"dash-leading command string after cluster -ec", []string{"sh", "-ec", "-x; cat file"}, []string{"-x; cat file"}},
		{"option token after -c is also a nested candidate", []string{"sh", "-c", "-x", "cat file"}, []string{"-x", "cat file"}},
		{"trailing -o option name after -c is not a nested candidate", []string{"sh", "-c", "-o", "errexit", "cat file"}, []string{"-o", "cat file"}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := nestedCommands(tt.operands, &nestedValidationBudget{})
			if err != nil {
				t.Fatalf("nestedCommands(%q) error = %v", tt.operands, err)
			}
			if len(got) != len(tt.want) {
				t.Fatalf("nestedCommands(%q) = %q, want %q", tt.operands, got, tt.want)
			}
			for k := range got {
				if got[k] != tt.want[k] {
					t.Errorf("nestedCommands(%q) = %q, want %q", tt.operands, got, tt.want)
					break
				}
			}
		})
	}
}

func TestValidateCommand_AbsoluteTraversalInsideWorkdirAllowed(t *testing.T) {
	workdir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(workdir, "sub"), 0755); err != nil {
		t.Fatalf("failed to create sub dir: %v", err)
	}
	if err := os.WriteFile(filepath.Join(workdir, "file.txt"), []byte("ok"), 0644); err != nil {
		t.Fatalf("failed to write file: %v", err)
	}
	command := fmt.Sprintf("cat %s/sub/../file.txt", workdir)
	if err := validateCommand(workdir, command); err != nil {
		t.Errorf("expected nil error for absolute path staying inside workdir, got: %v", err)
	}
}

func TestValidateCommand_NestedCandidateScanBudget(t *testing.T) {
	workdir := t.TempDir()
	command := "echo " + strings.Repeat("-c/sh ", 10000) + "true"
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	start := time.Now()
	err := validateCommand(workdir, command)
	elapsed := time.Since(start)
	runtime.ReadMemStats(&after)
	if err == nil {
		t.Fatal("expected validation error for nested candidate scan budget payload")
	}
	for _, want := range []string{"validation work limit", "working directory"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error = %q, want actionable message containing %q", err.Error(), want)
		}
	}
	if elapsed > 10*time.Second {
		t.Errorf("validateCommand took %v, want bounded fast rejection", elapsed)
	}
	if allocated := after.TotalAlloc - before.TotalAlloc; allocated > 256<<20 {
		t.Errorf("validateCommand allocated %d bytes, want bounded allocation", allocated)
	}
}
