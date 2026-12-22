// Package projecttrust enforces the untrusted-project-agent-config policy:
// auto-discovered project configs may not escape the project root, expand MCP
// header environment variables, reach non-public MCP hosts, or use run_command
// without the forced command sandbox unless the run opts in with
// --trust-project-agents / Options.TrustProjectAgents.
package projecttrust

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/url"
	"sort"
	"strings"

	"github.com/jrswab/axe/internal/agent"
	"github.com/jrswab/axe/internal/envinterp"
	"github.com/jrswab/axe/internal/hostcheck"
	"github.com/jrswab/axe/internal/pathguard"
	"github.com/jrswab/axe/internal/resolve"
)

// TrustFlag is the CLI flag (and Options field name in docs) that restores
// trusted behavior for auto-discovered project agent configs.
const TrustFlag = "--trust-project-agents"

// @anchor:config-trust:policy Confine untrusted auto-discovered project
// configs to their project root and reject MCP header env expansion and
// non-public MCP hosts unless --trust-project-agents / Options.TrustProjectAgents
// restores trusted behavior.
// ErrUntrusted identifies a policy rejection of an untrusted project config.
var ErrUntrusted = errors.New("untrusted project agent config")

// Error builds an actionable rejection naming the offending field and the
// trust flag that restores trusted behavior.
func Error(field, detail string) error {
	return fmt.Errorf("%w: %s %s; use %s to trust auto-discovered project configs", ErrUntrusted, field, detail, TrustFlag)
}

// FieldError builds an actionable rejection for field wrapping err.
func FieldError(field string, err error) error {
	return fmt.Errorf("%w: %s: %v; use %s to trust auto-discovered project configs", ErrUntrusted, field, err, TrustFlag)
}

// ResolvePath expands raw and resolves it inside root, using base for relative
// paths. Rejections name field and the trust flag.
func ResolvePath(field, root, base, raw string) (string, error) {
	expanded, err := resolve.ExpandPath(raw)
	if err != nil {
		return "", FieldError(field, fmt.Errorf("failed to expand path: %w", err))
	}
	resolved, err := pathguard.ResolveWithin(root, base, expanded)
	if err != nil {
		return "", Error(field, err.Error())
	}
	return resolved, nil
}

// CheckMCPHeaders rejects ${ENV} references in untrusted config MCP headers.
// The error names the header key but never prints its value.
func CheckMCPHeaders(servers []agent.MCPServerConfig) error {
	for i, server := range servers {
		keys := make([]string, 0, len(server.Headers))
		for key := range server.Headers {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		for _, key := range keys {
			if envinterp.HasEnvReference(server.Headers[key]) {
				field := fmt.Sprintf("mcp_servers[%d].headers.%s", i, key)
				return Error(field, "uses ${ENV} expansion, which is not allowed for untrusted project configs")
			}
		}
	}
	return nil
}

// CheckMCPHost rejects an untrusted config MCP server URL whose host has a
// positive non-public answer: a literal private IP or a DNS result containing
// a non-public address. A DNS resolution failure is not a positive non-public
// answer, so it is left for the connect and dial-time checks to enforce.
func CheckMCPHost(ctx context.Context, field, rawURL string, resolver hostcheck.Resolver) error {
	parsed, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil {
		return FieldError(field, fmt.Errorf("invalid URL: %w", err))
	}
	host := parsed.Hostname()
	if host == "" {
		return Error(field, "has no host")
	}
	if ip := net.ParseIP(host); ip != nil {
		if hostcheck.IsPrivateIP(ip) {
			return Error(field, fmt.Sprintf("host %q is not public: address %s is not a public IP", host, host))
		}
		return nil
	}
	if resolver == nil {
		resolver = net.DefaultResolver
	}
	addrs, err := resolver.LookupIPAddr(ctx, host)
	if err != nil {
		// Resolution failure does not prove the host is non-public; the
		// connect/dial-time check still enforces the host property.
		return nil
	}
	for _, addr := range addrs {
		if hostcheck.IsPrivateIP(addr.IP) {
			return Error(field, fmt.Sprintf("host %q is not public: resolves to private address %s", host, addr.IP))
		}
	}
	return nil
}
