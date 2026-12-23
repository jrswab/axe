package tool

import (
	"fmt"
	"strings"
)

// @anchor:command-sandbox:profile Strict macOS sandbox-exec profile template: read/write confined to the workdir, read+exec on the system runtime allowlist plus the Homebrew prefixes (/opt/homebrew, /usr/local), /dev read+write, sysctl-read denied broadly with a small value allowlist where each allowed key also allows its sysctl.oidfmt.<key> format descriptor, unfiltered mach-lookup allowed for dyld/libsystem IPC, and network allowed.
//
// The workdir is interpolated as a single quoted SBPL string literal via
// sbplQuote, so parentheses or quotes in the path cannot inject profile rules.
// /Applications is readable and executable only because Xcode-installed
// developer tools (such as git on CI) live there; it is never writable.
// /opt/homebrew and /usr/local are likewise readable and executable (never
// writable) so Homebrew-installed developer tools such as git, and their
// dylib dependencies, can start under the sandbox.
// Runtime files cover CA certificates, resolver configuration, hosts, timezone
// data, and the Xcode developer-dir link that the /usr/bin/git shim reads.
// sysctl-read is denied by default and allows only the small subset commands
// need; sensitive process-environment keys (kern.procargs2, kern.procinfo,
// kern.memstat, kern.boottime) are intentionally absent because macOS has no
// /proc. Seatbelt matches sysctl queries by their fully-qualified name, so
// each allowed value key also allows its sysctl.oidfmt.<key> format
// descriptor, which the sysctl CLI fetches before reading a value (XNU
// kern_newsysctl.c registers top-level node "sysctl" with child 4 "oidfmt";
// the CLI's "sysctl fmt ..." error text is not the node name). The bare
// sysctl.oidfmt node stays allowed for the same reason; it exposes formats,
// not values, while value reads remain limited to the small allowlist.
// mach-lookup is allowed without a name filter because dyld and libsystem
// require Mach IPC service lookup at process startup; the profile confines
// files and sysctl, not the Mach IPC surface.
// On macOS 26 (Tahoe) dyld4's CacheFinder reads the root directory / itself
// to enumerate volumes and locate the dyld shared cache: without a single
// (literal "/") read allow, every child aborts during dyld startup with
// SIGABRT (CacheFinder -> ignite -> boot_boot -> ignition_halt ->
// __abort_with_payload). Reading / only exposes the top-level directory
// listing, so file contents outside the workdir and the runtime allowlist
// remain unreadable and the confidentiality posture is otherwise intact.
// sysctlAllowKeys lists the sysctl value keys the macOS sandbox allows, in a
// stable order. Sensitive process-environment keys (kern.procargs2,
// kern.procinfo, kern.memstat, kern.boottime) are intentionally absent.
var sysctlAllowKeys = []string{
	"hw.cputype",
	"hw.cpusubtype",
	"hw.machine",
	"hw.model",
	"hw.ncpu",
	"hw.physicalcpu",
	"hw.logicalcpu",
	"hw.memsize",
	"hw.pagesize",
	"kern.argmax",
	"kern.hostname",
	"kern.osproductversion",
	"kern.osrelease",
	"kern.ostype",
	"kern.osvariant_status",
	"kern.osversion",
	"kern.securelevel",
	"kern.version",
}

// sysctlReadRule builds the (allow sysctl-read ...) rule from sysctlAllowKeys.
// Seatbelt matches sysctl queries by fully-qualified name, so each allowed
// value key K also allows "sysctl.oidfmt.K": the sysctl CLI fetches that
// format descriptor before reading K's value (formats expose no values).
// The bare "sysctl.oidfmt" node is allowed as well. The names are internal
// constants, so no SBPL escaping is needed.
func sysctlReadRule() string {
	var b strings.Builder
	b.WriteString("(allow sysctl-read")
	for _, key := range sysctlAllowKeys {
		fmt.Fprintf(&b, " (sysctl-name %q) (sysctl-name %q)", key, "sysctl.oidfmt."+key)
	}
	b.WriteString(` (sysctl-name "sysctl.oidfmt")`)
	b.WriteString(")")
	return b.String()
}

const sandboxExecProfileTemplate = `(version 1)
(deny default)
(allow process-exec*)
(allow process-fork)
(allow signal (target self))
(allow file-read-metadata)
(allow file-read* file-write* (subpath %[1]s))
(allow file-read* (literal "/"))
(allow file-read* (subpath "/usr") (subpath "/System") (subpath "/Library") (subpath "/Applications") (subpath "/bin") (subpath "/sbin") (subpath "/opt/homebrew") (subpath "/usr/local") (subpath "/private/var/db/dyld"))
(allow file-read* (literal "/etc/resolv.conf") (literal "/private/etc/resolv.conf") (literal "/private/var/run/resolv.conf") (literal "/etc/hosts") (literal "/private/etc/hosts") (literal "/etc/ssl/cert.pem") (literal "/private/etc/ssl/cert.pem") (subpath "/private/etc/ssl") (literal "/etc/localtime") (literal "/private/etc/localtime") (subpath "/private/var/db/timezone") (literal "/var/db/xcode_select_link") (literal "/private/var/db/xcode_select_link"))
(allow file-read* file-write* (subpath "/dev"))
%[2]s
(allow mach-lookup)
(allow network*)
`

// sandboxExecProfile builds the strict macOS sandbox-exec profile for workdir.
// workdir must already be an absolute path; it is escaped as an SBPL string.
func sandboxExecProfile(workdir string) (string, error) {
	quoted, err := sbplQuote(workdir)
	if err != nil {
		return "", fmt.Errorf("command_sandbox failed to build the macOS sandbox profile for workdir %q: %w", workdir, err)
	}
	return fmt.Sprintf(sandboxExecProfileTemplate, quoted, sysctlReadRule()), nil
}

// sbplQuote returns s as a double-quoted SBPL string literal. Backslashes and
// double quotes are escaped; control characters are rejected because embedding
// them in a profile is never needed for a real workdir and keeps the output
// unambiguous.
func sbplQuote(s string) (string, error) {
	var b strings.Builder
	b.WriteByte('"')
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case c == '\\' || c == '"':
			b.WriteByte('\\')
			b.WriteByte(c)
		case c < 0x20 || c == 0x7f:
			return "", fmt.Errorf("path contains control character %q, which sandbox-exec profiles cannot represent", c)
		default:
			b.WriteByte(c)
		}
	}
	b.WriteByte('"')
	return b.String(), nil
}
