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
		`(allow file-read* file-write* (subpath "/dev"))`,
		`(literal "/etc/resolv.conf")`,
		`(literal "/private/var/run/resolv.conf")`,
		`(literal "/etc/hosts")`,
		`(literal "/etc/ssl/cert.pem")`,
		`(allow sysctl-read`,
		`(sysctl-name "kern.osrelease")`,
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
	} {
		if strings.Contains(profile, forbidden) {
			t.Errorf("profile must not contain %q:\n%s", forbidden, profile)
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
