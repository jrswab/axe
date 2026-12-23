package tool

import (
	"strings"
	"testing"
)

func TestCommandSandboxProfileInterpolatesWorkdirAndAllowlists(t *testing.T) {
	profile, err := sandboxExecProfile("/Users/alice/project")
	if err != nil {
		t.Fatalf("sandboxExecProfile() error = %v", err)
	}
	for _, want := range []string{
		"(version 1)",
		"(deny default)",
		`(allow file-read* file-write* (subpath "/Users/alice/project"))`,
		`(subpath "/usr")`,
		`(subpath "/System")`,
		`(subpath "/Library")`,
		`(subpath "/bin")`,
		`(subpath "/sbin")`,
		// Homebrew prefixes: read+exec only (never writable) so
		// Homebrew-installed developer tools (e.g. CI git) can run.
		`(subpath "/opt/homebrew")`,
		`(subpath "/usr/local")`,
		// macOS 26 (Tahoe): dyld4's CacheFinder reads the root directory
		// itself to enumerate volumes and locate the dyld shared cache;
		// without this single literal allow the child aborts during dyld
		// startup (SIGABRT). Removing the rule fails this test on Linux.
		`(allow file-read* (literal "/"))`,
		`(allow file-read* file-write* (subpath "/dev"))`,
		`(literal "/etc/resolv.conf")`,
		`(literal "/private/var/run/resolv.conf")`,
		`(literal "/etc/hosts")`,
		`(literal "/etc/ssl/cert.pem")`,
		`(allow sysctl-read`,
		`(sysctl-name "kern.osrelease")`,
		// Plain value keys must stay allowed alongside their descriptors.
		`(sysctl-name "kern.ostype")`,
		// Seatbelt matches sysctl queries by fully-qualified name: the CLI's
		// format-descriptor fetch for a value is "sysctl.oidfmt.<key>", so
		// each allowed key also allows that descriptor. XNU
		// kern_newsysctl.c registers it as sysctl child 4 "oidfmt".
		`(sysctl-name "sysctl.oidfmt.kern.ostype")`,
		`(sysctl-name "sysctl.oidfmt.hw.cputype")`,
		`(sysctl-name "sysctl.oidfmt")`,
		`(allow network*)`,
	} {
		if !strings.Contains(profile, want) {
			t.Errorf("profile missing %q:\n%s", want, profile)
		}
	}
	for _, forbidden := range []string{
		`(subpath "/Users")`,
		`(subpath "/tmp")`,
		`(allow default)`,
		`(allow sysctl-read)`,
		`kern.procargs2`,
		`kern.procinfo`,
		`kern.memstat`,
		`kern.boottime`,
		// Sensitive keys must not gain generated format descriptors either.
		`sysctl.oidfmt.kern.procargs2`,
		`sysctl.oidfmt.kern.procinfo`,
		`sysctl.oidfmt.kern.memstat`,
		`sysctl.oidfmt.kern.boottime`,
	} {
		if strings.Contains(profile, forbidden) {
			t.Errorf("profile must not contain %q:\n%s", forbidden, profile)
		}
	}
}

func TestCommandSandboxProfileRuntimeAllowlistIsReadOnly(t *testing.T) {
	profile, err := sandboxExecProfile("/Users/alice/project")
	if err != nil {
		t.Fatalf("sandboxExecProfile() error = %v", err)
	}
	// The runtime allowlist must be one exact read-only rule; a change to
	// file-read* file-write* on those subpaths fails this assertion on Linux.
	wantRule := `(allow file-read* (subpath "/usr") (subpath "/System") (subpath "/Library") (subpath "/Applications") (subpath "/bin") (subpath "/sbin") (subpath "/opt/homebrew") (subpath "/usr/local") (subpath "/private/var/db/dyld"))`
	if !strings.Contains(profile, wantRule) {
		t.Errorf("profile missing exact read-only runtime allowlist rule %q:\n%s", wantRule, profile)
	}
	// The root-directory read (dyld shared-cache volume enumeration on
	// macOS 26) must stay one exact read-only rule: no file-write* on "/".
	wantRootRule := `(allow file-read* (literal "/"))`
	if !strings.Contains(profile, wantRootRule) {
		t.Errorf("profile missing exact read-only root-directory read rule %q:\n%s", wantRootRule, profile)
	}
	// /dev keeps its read+write rule.
	if !strings.Contains(profile, `(allow file-read* file-write* (subpath "/dev"))`) {
		t.Errorf("profile missing /dev read+write rule:\n%s", profile)
	}
	// No write rule may reference the runtime allowlist subpaths, the root
	// directory as a whole, or /Users as a whole (the workdir rule may name
	// a directory under /Users).
	writeForbidden := []string{"/usr", "/System", "/Library", "/bin", "/sbin", "/opt/homebrew", "/usr/local", "/Applications", "/private/var/db/dyld", "/", "/Users"}
	for _, line := range strings.Split(profile, "\n") {
		if !strings.Contains(line, "file-write*") {
			continue
		}
		for _, sub := range writeForbidden {
			if strings.Contains(line, `(subpath "`+sub+`")`) {
				t.Errorf("write-access rule references %q: %s", sub, line)
			}
		}
	}
}

func TestCommandSandboxProfileEscapesWorkdir(t *testing.T) {
	tests := []struct {
		name          string
		workdir       string
		wantSubpath   string
		forbidContent string
	}{
		{
			name:          "quote and parentheses cannot break out of string",
			workdir:       `/tmp/evil") (allow default) ("`,
			wantSubpath:   `(subpath "/tmp/evil\") (allow default) (\"")`,
			forbidContent: `(subpath "/tmp/evil") (allow default)`,
		},
		{
			name:          "backslash is escaped",
			workdir:       `/tmp/back\slash`,
			wantSubpath:   `(subpath "/tmp/back\\slash")`,
			forbidContent: `(subpath "/tmp/back\slash")`,
		},
		{
			name:          "spaces stay inside the quoted string",
			workdir:       `/tmp/work dir (v1)`,
			wantSubpath:   `(subpath "/tmp/work dir (v1)")`,
			forbidContent: `(subpath "/tmp/work dir (v1)") (allow default)`,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			profile, err := sandboxExecProfile(tt.workdir)
			if err != nil {
				t.Fatalf("sandboxExecProfile(%q) error = %v", tt.workdir, err)
			}
			if !strings.Contains(profile, tt.wantSubpath) {
				t.Errorf("profile missing escaped workdir %q:\n%s", tt.wantSubpath, profile)
			}
			if strings.Contains(profile, tt.forbidContent) {
				t.Errorf("profile contains unescaped/injected content %q:\n%s", tt.forbidContent, profile)
			}
		})
	}
}

func TestCommandSandboxProfileRejectsControlCharacters(t *testing.T) {
	for _, workdir := range []string{"/tmp/line\nbreak", "/tmp/tab\tchar", "/tmp/nul\x00char"} {
		if _, err := sandboxExecProfile(workdir); err == nil {
			t.Errorf("sandboxExecProfile(%q) = nil error, want control-character error", workdir)
		}
	}
}
