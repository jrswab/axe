# Local Agent Directories

By default, agents are loaded from `$XDG_CONFIG_HOME/axe/agents/`. Axe also supports project-local agent directories for per-repo agent definitions.

## Auto-Discovery

If `<cwd>/axe/agents/` exists, axe searches it before the global config directory. A local agent with the same name as a global agent shadows the global one.

```
my-project/
└── axe/
    └── agents/
        └── my-agent.toml   ← found automatically
```

## Explicit Override

Use `--agents-dir` to point to any directory:

```bash
axe run my-agent --agents-dir ./custom/agents
```

This flag is available on all commands: `run`, `agents list`, `agents show`, `agents init`, `agents edit`, and `gc`.

## Resolution Order

1. `--agents-dir` (if provided)
2. `<cwd>/axe/agents/` (auto-discovered)
3. `$XDG_CONFIG_HOME/axe/agents/` (global fallback)

The first directory containing a matching `<name>.toml` wins.

## Trust Model

Configs auto-discovered from `<cwd>/axe/agents/` and `<workdir>/axe/agents/` (including sub-agents loaded from the parent workdir) are **untrusted by default**. Global configs (`$XDG_CONFIG_HOME/axe/agents/`), `--agents-dir`, and `Options.AgentsDirs` are always trusted.

For an untrusted config:

- `workdir`, `skill`, `memory.path`, `artifacts.dir`, and `files` patterns must resolve inside the project root (`<cwd>` for `<cwd>/axe/agents/`, or the parent workdir for `<workdir>/axe/agents/`). Absolute paths outside it, `..` escapes, and symlink escapes are rejected. `axe gc` applies the same `memory.path` confinement.
- MCP server header values may not use `${ENV}` expansion.
- MCP server hosts must be public; `hostcheck` blocks non-public addresses including loopback, RFC 1918 private, link-local, CGNAT (`100.64.0.0/10`), `0.0.0.0/8`, and IPv6 unique-local/link-local at connect and dial time.
- Listing `run_command` in the effective built-in tools list (the TOML `tools` field, or `Options.Tools` when set) forces the command sandbox on; `command_sandbox = false` and `Options.CommandSandbox` cannot disable it. Where the sandbox is unavailable (Linux kernels below 5.13 or without Landlock, and macOS before `sandbox-exec` support), the config is refused at load with an error naming `run_command` and `--trust-project-agents`. An omitted or empty `tools` field enables no built-in tools, so this restriction does not apply.

Every rejection names the offending field and `--trust-project-agents`. Use `axe run --trust-project-agents` or `axe gc --trust-project-agents` (or `Options.TrustProjectAgents` in `pkg/runner`) to trust auto-discovered project configs for the whole run, including nested sub-agents, restoring the previous behavior: absolute paths, env-expanded MCP headers, loopback/private MCP servers, and heuristic-only `run_command` unless the config opts into `command_sandbox`. The flag is off by default.

## Smart Scaffolding

`axe agents init <name>` writes to `<cwd>/axe/agents/` if that directory already exists, otherwise falls back to the global config directory.

The agent name must not be empty and must not contain path separators, `..`, quotes, or control characters. Such names are rejected with an error before the name is joined into the config path or interpolated into the scaffolded TOML, so a name like `../evil` cannot escape the agents directory and a quote cannot break out of the TOML `name` string. `axe agents edit <name>` validates the name the same way, before it is joined into the config path that `$EDITOR` opens.
