package tool

import (
	"fmt"
	"strings"
)

// @anchor:command-sandbox:profile Strict macOS sandbox-exec profile template: read/write confined to the workdir, read+exec on the system runtime allowlist plus the Homebrew prefixes (/opt/homebrew, /usr/local), /dev read+write, sysctl-read denied broadly with a small value-key allowlist plus sysctl.name2oid name resolution and per-key numeric format/name descriptors (sysctl.oidfmt.<oid>, sysctl.name.<oid>), process-info denied explicitly (macOS 26 deny default does not cover cross-process procargs reads), unfiltered mach-lookup allowed for dyld/libsystem IPC, and network allowed.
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
// kern.memstat, kern.boottime) and their descriptors are intentionally
// absent, so both the sysctl CLI and direct reads of them stay denied because
// macOS has no /proc. Seatbelt matches sysctl queries by their
// fully-qualified name: value reads match by plain key name ("kern.ostype"),
// name resolution matches "sysctl.name2oid", and the sysctl(1) CLI fetches
// the per-OID format descriptor "sysctl.oidfmt.<oid>" and name descriptor
// "sysctl.name.<oid>" for the target OID before reading a value. The name2oid
// node is allowed because sysctlbyname (used by every Go binary, e.g. for
// hw.pagesize_compat) resolves names at startup and resolution maps names
// only, so no values are exposed; each allowed key therefore also emits its
// numeric descriptors. Allowing the descriptors for one key does not unblock
// other keys: boottime/procargs2 CLI queries still fail EPERM without their
// own descriptors. hw.pagesize_compat is in the value-key allowlist because
// the Go runtime reads it at startup via sysctlbyname: without it every Go
// binary (including this repo's test helpers) fatals in mallocinit with
// "failed to get system page size" before any tool code runs; the key
// exposes only the page size. Procargs confidentiality note: macOS exempts
// self-reads, so a sandboxed process may read its OWN kern.procargs2
// regardless of the profile (harmless — a process already knows its own
// args/env). Reading OTHER processes' procargs — the environment-snooping
// vector — is classified under the process-info operation on macOS 26,
// which deny default does NOT cover there, so the profile denies
// process-info explicitly; that is the only working mechanism (sysctl-name
// filters, including regex and pid-suffixed forms, do not match per-pid
// procargs queries), verified via CI probes on a macOS 26.7 runner where
// the explicit deny blocks cross-process reads while sandboxed binaries
// still start and run.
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
// sysctlKey is an allowed sysctl value key with its stable numeric OID.
// The OIDs were dumped via libc sysctlnametomib on a macOS 26.7 runner and
// are stable sys/sysctl.h constants.
type sysctlKey struct{ name, oid string }

// sysctlAllowKeys lists the sysctl value keys the macOS sandbox allows, in a
// stable order. Sensitive process-environment keys (kern.procargs2,
// kern.procinfo, kern.memstat, kern.boottime) are intentionally absent; a
// process may still read its OWN procargs because macOS exempts self-reads,
// but any other process's procargs stays denied.
var sysctlAllowKeys = []sysctlKey{
	{"hw.cputype", "6.108"},
	{"hw.cpusubtype", "6.109"},
	{"hw.machine", "6.1"},
	{"hw.model", "6.2"},
	{"hw.ncpu", "6.3"},
	{"hw.physicalcpu", "6.104"},
	{"hw.logicalcpu", "6.106"},
	{"hw.memsize", "6.24"},
	{"hw.pagesize", "6.115"},
	// The Go runtime reads hw.pagesize_compat at startup via sysctlbyname;
	// without it a Go child fatals in mallocinit before tool code runs.
	// OID dumped via sysctlnametomib on the macOS 26.7 runner.
	{"hw.pagesize_compat", "6.7"},
	{"kern.argmax", "1.8"},
	{"kern.hostname", "1.10"},
	{"kern.osproductversion", "1.141"},
	{"kern.osrelease", "1.2"},
	{"kern.ostype", "1.1"},
	{"kern.osvariant_status", "1.144"},
	{"kern.osversion", "1.65"},
	{"kern.securelevel", "1.9"},
	{"kern.version", "1.4"},
}

// sysctlReadRule builds the (allow sysctl-read ...) rule from sysctlAllowKeys.
// Seatbelt matches sysctl queries by fully-qualified name: per allowed key K
// the rule allows K's plain name (the value read), plus "sysctl.oidfmt.K's
// OID" and "sysctl.name.K's OID" so the sysctl(1) CLI can fetch the format
// descriptor and name for the target OID before reading the value (proven:
// with them `sysctl -n kern.ostype` prints Darwin; without them it fails
// EPERM). A single "sysctl.name2oid" entry is allowed because sysctlbyname
// (used by every Go binary) resolves names at startup and resolution maps
// names only, exposing no values. The names are internal constants, so no
// SBPL escaping is needed.
func sysctlReadRule() string {
	var b strings.Builder
	b.WriteString(`(allow sysctl-read (sysctl-name "sysctl.name2oid")`)
	for _, key := range sysctlAllowKeys {
		fmt.Fprintf(&b, " (sysctl-name %q) (sysctl-name %q) (sysctl-name %q)", key.name, "sysctl.oidfmt."+key.oid, "sysctl.name."+key.oid)
	}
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
(deny process-info*)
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
