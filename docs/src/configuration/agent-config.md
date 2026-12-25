# Agent Configuration

Agents are defined as TOML files in `$XDG_CONFIG_HOME/axe/agents/`.

All fields except `name` and `model` are optional.

```toml
name = "pr-reviewer"
description = "Reviews pull requests for issues and improvements"
model = "anthropic/claude-sonnet-4-20250514"
system_prompt = "You are a senior code reviewer. Be concise and actionable."
skill = "skills/code-review/SKILL.md"
files = ["src/**/*.go", "CONTRIBUTING.md"]
workdir = "/home/user/projects/myapp"
tools = ["read_file", "list_directory", "run_command"]
command_sandbox = false  # opt-in OS sandbox for run_command: Linux Landlock or macOS sandbox-exec (default: false)
sub_agents = ["test-runner", "lint-checker"]
allowed_hosts = ["api.example.com", "docs.example.com"]
timeout = 120       # top-level request timeout in seconds (default: 120)
stream = false      # enable streaming responses (default: false)

[sub_agents_config]
max_depth = 3       # maximum nesting depth (hard max: 5)
parallel = true     # run sub-agents concurrently
timeout = 120       # per sub-agent timeout in seconds

[memory]
enabled = true
last_n = 10         # load last N entries into context
max_entries = 100   # warn when exceeded

[[mcp_servers]]
name = "my-tools"
url = "https://my-mcp-server.example.com/sse"
transport = "sse"
headers = { Authorization = "Bearer ${MY_TOKEN}" }

[params]
temperature = 0.3
reasoning_effort = "low"           # optional; OpenAI-compatible providers only (see below)
max_tokens = 4096
# response_format = "json_object"   # text, json_object, or json_schema
# empty_reply_retries = 1           # retry an empty final reply (0 = off, the default)
# empty_reply_max_tokens = 16384    # output cap for that retry when the reply was cut off

[budget]
max_tokens = 50000    # 0 = unlimited (default)

[retry]
max_retries = 3
backoff = "exponential"
initial_delay_ms = 500
max_delay_ms = 30000

[[mcp_servers]]
name = "filesystem"
transport = "stdio"
command = "/usr/local/bin/mcp-server-filesystem"
args = ["--root", "/home/user/projects"]
```

### Parameters

`reasoning_effort` is an optional string. Axe passes it through unchanged without value validation. Empty or omitted values mean the key is not sent. Only OpenAI, Atlas Cloud, Cheaper Inference, Eden AI, LiteLLM, LLMTR, Morse, Runcrate, Standard Compute, and TrustedRouter send it as top-level `reasoning_effort`. Anthropic, MiniMax, Ollama, OpenCode, Gemini, Bedrock, and OpenRouter ignore it. Supported values depend on the model, for example `low`, `none`, `high`, or `max`.

`empty_reply_retries` makes a run retry a final reply that has no content and no tool calls, up to that many times. Reasoning models produce such replies when they spend their whole output on reasoning. A retry drops the empty reply and adds a short user message asking for the answer. When the reply ended at its output-token limit (`length`, `max_tokens` or `MAX_TOKENS`), the retry also raises the output cap to `empty_reply_max_tokens`, or, when that is 0, to double `max_tokens`, or 16384 when `max_tokens` is unset. Each retry counts as a turn toward `max_turns` and its tokens toward the budget. When the retries are spent and the reply is still empty, the run fails with a runtime error instead of returning an empty answer. The default, 0, keeps the earlier behaviour: an empty reply ends the run successfully. `Options.EmptyReplyRetries` and `Options.EmptyReplyMaxTokens` override both keys for embedders. `--json` output reports `empty_reply_retries` when a retry happened.

OpenAI, Atlas Cloud, Cheaper Inference, Eden AI, LiteLLM, LLMTR, Morse, Runcrate, Standard Compute, and TrustedRouter send `temperature` when TOML explicitly sets it, including `"temperature": 0`. When TOML omits `temperature`, these providers omit the key. Other providers still omit zero temperatures.

`params.cache_enabled` defaults to `true` when omitted; set it to `true` or `false` explicitly to choose whether Axe uses applicable cache hints. Each run uses its own agent definition, so a sub-agent does not inherit its parent's choice. OpenAI Chat caching is provider-managed and automatic; setting this to `false` does not disable it.

`stream` and `[retry]` are also resolved per Agent Run from the agent's own definition. A sub-agent uses its own `stream` setting and `[retry]` block rather than its parent's. A Nested Run's streamed text stays internal: it never reaches the parent's stdout, and only the final text plus a closed cause crosses the Nested Outcome. The `call_agent` adapter projects that cause onto the tool result the parent model sees: `Error [ceiling]: ...` for a spent token budget, the depth limit or the per-level deadline (a mid-run budget stop keeps the partial text), `Error [config]: ...` for validation and load failures, `Error [runtime]: ...` for provider and execution failures, and `Error [cancelled]: ...` for a cancelled run context.

For Anthropic Messages, an enabled hint marks the system prompt and preceding ordered tools as the static prefix. If the system is empty, it marks the last tool instead; if both are empty, Axe adds no breakpoint. Conversation messages, including tasks and sub-agent context, remain outside that breakpoint. Eligibility depends on provider and model constraints and cache availability; a hint does not guarantee a hit or savings.

### Command Sandbox

`command_sandbox = true` enables the opt-in OS filesystem sandbox for `run_command` children: strict Landlock on Linux and strict `sandbox-exec` on macOS. The default `false` keeps the heuristic-only guard. `Options.CommandSandbox` in `pkg/runner` enables the sandbox for that run in addition to the TOML key; sub-agents use their own `command_sandbox` setting and do not inherit the `Options` field. For untrusted auto-discovered project configs that list `run_command`, the sandbox is forced on regardless of `command_sandbox` or `Options.CommandSandbox`; see [Path Security and Untrusted Project Configs](#path-security-and-untrusted-project-configs).

When enabled on Linux, children are confined to read+write inside the working directory, with read+execute on the system runtime allowlist (`/usr`, `/lib`, `/lib64`, `/bin`, `/sbin`, `/etc/alternatives`, `/usr/local`) and read+write on `/dev`. `/proc` and files outside the working directory are unreadable, and writes outside the working directory are blocked. Network access stays allowed. Because `HOME` is the working directory, `git` may warn that it cannot read a `~/.gitconfig` outside the workdir; this warning is expected.

When enabled on macOS, children run as `sandbox-exec -p <profile> /bin/sh -c <cmd>` with a matching strict profile: read+write confined to the working directory, read+execute on `/usr`, `/System`, `/Library`, `/Applications`, `/bin`, `/sbin` plus the Homebrew prefixes `/opt/homebrew` and `/usr/local` (read+execute, never writable, so Homebrew-installed developer tools such as `git` run) plus runtime files for certs, resolver configuration, hosts and timezone data, `/dev` read+write, `/Users` and other outside paths blocked, `sysctl-read` denied broadly with a small allowlist — the value keys plus `sysctl.name2oid` name resolution (`sysctlbyname`, used by every Go binary at startup; resolution exposes no values) plus the `sysctl(1)` CLI's per-key format/name descriptors `sysctl.oidfmt.<oid>` / `sysctl.name.<oid>` keyed by numeric OID, without which the CLI's value fetch fails `EPERM`; sensitive process-environment keys (`kern.procargs2`, `kern.procinfo`, `kern.memstat`, `kern.boottime`) and their descriptors stay absent, so both CLI queries and direct reads of them remain denied (macOS has no `/proc`), `hw.pagesize_compat` is allowed because the Go runtime reads it at startup via `sysctlbyname` (every Go binary needs the system page size before `mallocinit`; the key exposes only the page size), and macOS exempts self-reads of `kern.procargs2` — a process may read its OWN procargs (harmless, its args/env are not secret from itself), while reading any OTHER process's procargs, the environment-snooping vector, is blocked by an explicit `(deny process-info*)` rule (on macOS 26 per-PID procargs queries are classified under the `process-info` operation, which `(deny default)` does not cover there; the explicit deny blocks cross-process reads while sandboxed binaries still run), and network allowed. Apple has deprecated `sandbox-exec`, so it may disappear in a future macOS; the probe requires `/usr/bin/sandbox-exec` to exist and start, and otherwise fails with a hard, actionable error pointing at Docker rather than silently falling back.

The sandbox requires Linux 5.13 or newer with Landlock enabled on Linux, or a working `/usr/bin/sandbox-exec` on macOS. Requesting it where the platform sandbox is unavailable fails with a hard, actionable error naming the requirement; it never silently falls back to the heuristic guard. An untrusted auto-discovered project config that lists `run_command` is refused at load where the sandbox is unavailable unless `--trust-project-agents` / `Options.TrustProjectAgents` is set. See [run_command Sandbox](../tools/built-in.md#os-command-sandbox-opt-in).

### Response Format

Constrain LLM output to a specific format via the `[params]` section. Each Agent Run resolves `params.response_format` from its own agent definition, so a sub-agent sends the format its TOML sets. Forwarded by OpenAI, Atlas Cloud, Cheaper Inference, Eden AI, LiteLLM, LLMTR, Morse, Ollama, OpenRouter, Runcrate, Standard Compute, and TrustedRouter providers; other providers ignore this setting. For gateways, support depends on the selected model and backend.

```toml
# String shorthand
[params]
response_format = "json_object"

# Table form (required for json_schema)
[params.response_format]
type = "json_schema"
[params.response_format.schema]
name = "my_schema"
type = "object"
```

| Type | Description |
|---|---|
| `text` | Default free-form text output |
| `json_object` | Valid JSON object (provider-enforced at decoding time) |
| `json_schema` | JSON matching the provided schema; requires `[params.response_format.schema]` |

### Artifacts

Artifacts let an agent write files outside its working directory. Enable the system and optionally pin a directory:

```toml
[artifacts]
enabled = true
dir = "artifacts"          # optional; a relative path resolves against the working directory
default_write = false      # optional; write_file defaults to the artifact directory
```

Every Agent Run resolves its artifact lifecycle from its own definition:

- With `dir` set, the directory persists after the run. A Nested Run's persistent artifacts are attributed to the sub-agent in the parent `Result` and `--json` `artifacts`. A Nested Run's `dir` must not lie inside an ancestor's auto-created directory that will be removed (for example `${AXE_ARTIFACT_DIR}/child` under an auto-created top-level directory without `--keep-artifacts`); the delegation fails with `Error [config]: ...` instead of reporting files that are about to be deleted.
- With `enabled = true` and no `dir`, Axe creates a temporary directory under the XDG cache. A top-level run removes it at the end unless `--keep-artifacts` is set. A Nested Run's auto-created directory is always removed before the Nested Outcome returns, so its artifacts never reach the parent.
- With artifacts disabled, artifact tool calls return `artifact directory not configured for this agent`.

A sub-agent does not inherit its parent's artifact directory or settings; it uses its own `[artifacts]` block. `--artifact-dir` and `--keep-artifacts` apply only to the top-level Agent Run.

### Path Security and Untrusted Project Configs

For trusted configs, `files` glob matches reached through intermediate symlinked directories that point outside the workdir are skipped (a `leak -> /outside` directory joined by a glob), matching the long-documented promise that symlinks pointing outside the workdir are skipped. For untrusted configs, static-prefix escapes such as `leak/*` (where `leak` links outside the project root) are rejected at config load, matches inside the project root but outside the workdir are skipped, and matches that leave the project root fail config load. A symlinked directory whose target stays inside the workdir keeps resolving.

Agents loaded from the global config directory (`$XDG_CONFIG_HOME/axe/agents/`), `--agents-dir`, or `Options.AgentsDirs` are trusted and keep the full path behavior: `workdir`, `skill`, `memory.path`, and `artifacts.dir` may be absolute or outside the project, and `files` globs resolve from `workdir`.

Agents auto-discovered from `<cwd>/axe/agents/` or `<workdir>/axe/agents/` (including sub-agents) are untrusted by default. Their `workdir`, `skill`, `memory.path`, `artifacts.dir`, and `files` patterns must resolve inside the project root (`<cwd>` for `<cwd>/axe/agents/`, or the parent workdir for `<workdir>/axe/agents/`). Absolute paths outside it, `..` escapes, and symlink escapes are rejected with an error naming the field and `--trust-project-agents`. Relative `skill` paths resolve from the config directory (`$XDG_CONFIG_HOME/axe/skills/...` or bare-name lookup), so an untrusted project config needs an absolute `skill` path inside the project root (or `--trust-project-agents`). `axe gc` applies the same `memory.path` confinement. An untrusted config that lists `run_command` in its effective built-in tools (the TOML `tools` field, or `Options.Tools` when set) may use it only with the command sandbox forced on; `command_sandbox = false` and `Options.CommandSandbox` cannot disable it. Where the sandbox is unavailable (Linux kernels below 5.13 or without Landlock, or macOS where `/usr/bin/sandbox-exec` is missing or fails to start), the config is refused at load with an error naming `run_command` and `--trust-project-agents`. An omitted or empty `tools` field enables no built-in tools, so this restriction does not apply. The flag (or `Options.TrustProjectAgents`) applies to the whole run including nested sub-agents and restores the trusted behavior.

### MCP Servers

MCP servers are declared in `[[mcp_servers]]` with a `name`, `url`, `transport`, and optional `headers`; header values support `${ENV_VAR}` expansion for trusted configs.

For every config, trusted or not, configured headers are never forwarded on a cross-host redirect: when a redirect target's host (hostname, compared case-insensitively, and effective port) differs from the configured server's, the configured headers are stripped from the redirected request, so credentials such as `Authorization` values cannot leak to another host. A redirect within the configured host still carries them.

For untrusted auto-discovered project configs:

- `${ENV_VAR}` expansion in `headers` is rejected with an error naming the header field and `--trust-project-agents`.
- The server host must be public. `hostcheck` blocks loopback, private, and reserved IP ranges both before connecting and again at dial time (and redirects are rechecked at dial time).

Trusted configs keep the previous behavior, including env-expanded headers and loopback/private MCP servers. `--trust-project-agents` / `Options.TrustProjectAgents` restores that behavior for project configs.
