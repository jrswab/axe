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

Every rejection names the offending field and `--trust-project-agents`. Use `axe run --trust-project-agents` or `axe gc --trust-project-agents` (or `Options.TrustProjectAgents` in `pkg/runner`) to trust auto-discovered project configs for the whole run, including nested sub-agents, restoring the previous behavior: absolute paths, env-expanded MCP headers, and loopback/private MCP servers. The flag is off by default.

## Smart Scaffolding

`axe agents init <name>` writes to `<cwd>/axe/agents/` if that directory already exists, otherwise falls back to the global config directory.
