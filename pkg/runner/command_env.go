package runner

import (
	"fmt"
	"strings"

	"github.com/jrswab/axe/internal/tool"
)

// run_command is the only place axe starts a process for the agent's model:
// MCP transports are HTTP-only, and `axe agents` starts $EDITOR for the human
// operator, not for an agent. Options.CommandEnv therefore applies only to the
// run_command tool.
//
// @anchor:command-env:policy Reject malformed or sandbox-owned CommandEnv keys before any dispatch; errors name the index or key, never the value.
func validateCommandEnv(pairs []string) error {
	reserved := make(map[string]struct{}, len(tool.SandboxEnvKeys()))
	for _, key := range tool.SandboxEnvKeys() {
		reserved[key] = struct{}{}
	}
	for i, pair := range pairs {
		// Split at the first '=' so values may contain '='. A key can never
		// contain '=' after this split; the check below is defensive.
		key, _, ok := strings.Cut(pair, "=")
		if !ok {
			return &ConfigError{Msg: fmt.Sprintf("Options.CommandEnv[%d] has no '=' separator", i)}
		}
		if key == "" {
			return &ConfigError{Msg: fmt.Sprintf("Options.CommandEnv[%d] has an empty key", i)}
		}
		if strings.ContainsAny(key, "=\x00") {
			return &ConfigError{Msg: fmt.Sprintf("Options.CommandEnv[%d] key contains '=' or NUL", i)}
		}
		// os/exec rejects any environment entry with a NUL byte, in the key or
		// the value, so catch it here with an error that names the index only.
		if strings.ContainsRune(pair, '\x00') {
			return &ConfigError{Msg: fmt.Sprintf("Options.CommandEnv[%d] contains a NUL byte", i)}
		}
		if _, ok := reserved[key]; ok {
			return &ConfigError{Msg: fmt.Sprintf("Options.CommandEnv[%d] key %q is reserved by the command sandbox; HOME and TMPDIR are set to the workdir and PATH, LANG, LC_ALL, USER, LOGNAME and TERM are inherited from the embedding process", i, key)}
		}
	}
	return nil
}
