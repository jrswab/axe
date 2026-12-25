# Axe

![axe banner](banner.png)

A CLI tool for managing and running LLM-powered agents.

## Why Axe?

Most AI tooling assumes you want a chatbot. A long-running session with a massive context window doing everything at once. But that's not how good software works. Good software is small, focused, and composable.

Axe treats LLM agents the same way Unix treats programs. Each agent does one thing well. You define it in a TOML file, give it a focused skill, and run it from the command line. Pipe data in, get results out. Chain agents together. Trigger them from cron, git hooks, or CI. Whatever you already use. No daemon, no GUI, no framework to buy into. Just a binary and your configs.

## Overview

Axe orchestrates LLM-powered agents defined via TOML configuration files. Each agent has its own system prompt, model selection, skill files, context files, working directory, persistent memory, and the ability to delegate to sub-agents.

Axe is the executor, not the scheduler. It is designed to be composed with standard Unix tools — cron, git hooks, pipes, file watchers — rather than reinventing scheduling or workflow orchestration.

The compatibility promise for v1 releases is in [COMPATIBILITY.md](COMPATIBILITY.md).

## Features

- **Multi-provider support** — Anthropic, OpenAI, Ollama (local models), OpenCode, and AWS Bedrock
- **TOML-based agent configuration** — declarative, version-controllable agent definitions
- **Sub-agent delegation** — agents can call other agents via LLM tool use, with depth limiting and parallel execution
- **Persistent memory** — timestamped markdown logs that carry context across runs
- **Memory garbage collection** — LLM-assisted pattern analysis and trimming
- **Skill system** — reusable instruction sets that can be shared across agents
- **Stdin piping** — pipe any output directly into an agent (`git diff | axe run reviewer`)
- **Local agent directories** — auto-discovers agents from `<cwd>/axe/agents/` before the global config, or use `--agents-dir` to point anywhere
- **Dry-run mode** — inspect resolved context without calling the LLM
- **JSON output** — structured output with metadata for scripting
- **Built-in tools** — file operations (read, write, edit, list) sandboxed to working directory; shell command execution; URL fetching; web search
- **Artifact directories** — agents can write files outside the working directory; top-level runs keep or clean auto-created directories, and persistent sub-agent artifacts are attributed in the parent result
- **Output allowlist** — restrict `url_fetch` and `web_search` to specific hostnames; private/reserved IPs are always blocked (SSRF protection), except the operator-set `web_search` base URL (`AXE_TAVILY_BASE_URL`), while its redirect destinations are still checked
- **Token budgets** — cap cumulative token usage per agent run via `[budget]` config or `--max-tokens` flag
- **MCP tool support** — connect to external MCP servers for additional tools via SSE or streamable-HTTP transport
- **Configurable retry** — exponential, linear, or fixed backoff for transient provider errors (429, 5xx, timeouts)
- **Minimal dependencies** — four direct dependencies (cobra, toml, mcp-go-sdk, x/net); all LLM calls use the standard library

## Installation

Source builds and `pkg/runner` imports require Go 1.26.11 or later.

**Pre-built binaries** (no Go required) are available for Linux, macOS, and Windows on the [GitHub Releases page](https://github.com/jrswab/axe/releases/latest).

Install via Go:

```bash
go install github.com/jrswab/axe@latest
```

> For a checkout, Go's default automatic toolchain selection may use an available `go1.26.11` on `PATH` or download it if the installed toolchain is older. A blocked or unverifiable download can fail even with cached dependencies. `GOTOOLCHAIN=local` disables switching and requires an installed Go version at least 1.26.11. Versioned `go install` uses the target module's minimum but not its toolchain suggestion. If installation fails, check the Go version and toolchain availability, upgrade from [go.dev/dl](https://go.dev/dl/), or use a pre-built binary.

Or build from source:

```bash
git clone https://github.com/jrswab/axe.git
cd axe
go build .
```

## Quick Start

Initialize the configuration directory:

```bash
axe config init
```

This creates the directory structure at `$XDG_CONFIG_HOME/axe/` with a sample skill and a default `config.toml` for provider credentials.

Scaffold a new agent:

```bash
axe agents init my-agent
```

Edit its configuration:

```bash
axe agents edit my-agent
```

Run the agent:

```bash
axe run my-agent
```

Pipe input from other tools:

```bash
git diff --cached | axe run pr-reviewer
cat error.log | axe run log-analyzer
```

## Examples

The [`examples/`](examples/) directory contains ready-to-run agents you can copy into your config and use immediately. Includes a code reviewer, commit message generator, and text summarizer — each with a focused SKILL.md.

```bash
# Copy an example agent into your config
cp examples/code-reviewer/code-reviewer.toml "$(axe config path)/agents/"
cp -r examples/code-reviewer/skills/ "$(axe config path)/skills/"

# Set your API key and run
export ANTHROPIC_API_KEY="your-key-here"
git diff | axe run code-reviewer
```

See [`examples/README.md`](examples/README.md) for full setup instructions.

## Docker

Axe provides a Docker image for running agents in an isolated, hardened container.

> **Note:** `run_command`'s default path guard is best-effort, not containment. It only scans command text, so it accepts script and interpreted indirection (`sh run.sh`, `python3 x.py`, `make`, `. ./x`), encoded or constructed paths (base64, `printf`-built slashes), and parent-environment `/proc` reads (`/proc/<axe-pid>/environ`). Values supplied through `runner.Options.CommandEnv` are visible to model-chosen commands by design. For real containment, enable the opt-in `command_sandbox` setting (Linux 5.13+ Landlock or macOS `sandbox-exec`, which Apple has deprecated; network stays allowed) or use this Docker image with an explicit Docker network restriction (such as `--network=none`) or egress policy for full isolation including network.

### Build the Image

```bash
docker build -t axe .
```

Multi-architecture builds (linux/amd64, linux/arm64) are supported via buildx:

```bash
docker buildx build --platform linux/amd64,linux/arm64 -t axe:latest .
```

### Run an Agent

Mount your config directory and pass API keys as environment variables:

```bash
docker run --rm \
  -v ./my-config:/home/axe/.config/axe \
  -e ANTHROPIC_API_KEY \
  axe run my-agent
```

Pipe stdin with the `-i` flag:

```bash
git diff | docker run --rm -i \
  -v ./my-config:/home/axe/.config/axe \
  -e ANTHROPIC_API_KEY \
  axe run pr-reviewer
```

Without a config volume mounted, axe exits with code 2 (config error) because no agent TOML files exist.

### Running a Single Agent

The examples above mount the entire config directory. If you only need to run one agent with one skill, mount just those files to their expected XDG paths inside the container. No `config.toml` is needed when API keys are passed via environment variables.

```bash
docker run --rm -i \
  -e ANTHROPIC_API_KEY \
  -v ./agents/reviewer.toml:/home/axe/.config/axe/agents/reviewer.toml:ro \
  -v ./skills/code-review/:/home/axe/.config/axe/skills/code-review/:ro \
  axe run reviewer
```

The agent's `skill` field resolves automatically against the XDG config path inside the container, so no `--skill` flag is needed.

To use a **different skill** than the one declared in the agent's TOML, use the `--skill` flag to override it. In this case you only mount the replacement skill — the original skill declared in the TOML is ignored entirely:

```bash
docker run --rm -i \
  -e ANTHROPIC_API_KEY \
  -v ./agents/reviewer.toml:/home/axe/.config/axe/agents/reviewer.toml:ro \
  -v ./alt-review.md:/home/axe/alt-review.md:ro \
  axe run reviewer --skill /home/axe/alt-review.md
```

If the agent declares `sub_agents`, all referenced agent TOMLs and their skills must also be mounted.

### Persistent Data

Agent memory persists across runs when you mount a data volume:

```bash
docker run --rm \
  -v ./my-config:/home/axe/.config/axe \
  -v axe-data:/home/axe/.local/share/axe \
  -e ANTHROPIC_API_KEY \
  axe run my-agent
```

### Docker Compose

A `docker-compose.yml` is included for running axe alongside a local Ollama instance.

**Cloud provider only (no Ollama):**

```bash
docker compose run --rm axe run my-agent
```

**With Ollama sidecar:**

```bash
docker compose --profile ollama up -d ollama
docker compose --profile cli run --rm axe run my-agent
```

**Pull an Ollama model:**

```bash
docker compose --profile ollama exec ollama ollama pull llama3
```

> **Note:** The compose `axe` service declares `depends_on: ollama`. Docker Compose will attempt to start the Ollama service whenever axe is started via compose, even for cloud-only runs. For cloud-only usage without Ollama, use `docker run` directly instead of `docker compose run`.

### Ollama on the Host

If Ollama runs directly on the host (not via compose), point to it with:

- **Linux:** `--add-host=host.docker.internal:host-gateway -e AXE_OLLAMA_BASE_URL=http://host.docker.internal:11434`
- **macOS / Windows (Docker Desktop):** `-e AXE_OLLAMA_BASE_URL=http://host.docker.internal:11434`

### Security

The container runs with the following hardening by default (via compose):

- **Non-root user** — UID 10001
- **Read-only root filesystem** — writable locations are the config mount, data mount, and `/tmp/axe` tmpfs
- **All capabilities dropped** — `cap_drop: ALL`
- **No privilege escalation** — `no-new-privileges:true`

These settings do not restrict outbound network access. To isolate an agent that only talks to a local Ollama instance, add `--network=none` and connect it to the shared Docker network manually.

### Volume Mounts

| Container Path | Purpose | Default Access |
|---|---|---|
| `/home/axe/.config/axe/` | Agent TOML files, skills, `config.toml` | Read-write |
| `/home/axe/.local/share/axe/` | Persistent memory files | Read-write |

Config is read-write because `axe config init` and `axe agents init` write into it. Mount as `:ro` if you only run agents.

### Environment Variables

| Variable | Required | Purpose |
|---|---|---|
| `ANTHROPIC_API_KEY` | If using Anthropic | API authentication |
| `OPENAI_API_KEY` | If using OpenAI | API authentication |
| `AXE_OLLAMA_BASE_URL` | If using Ollama | Ollama endpoint (default in compose: `http://ollama:11434`) |
| `AXE_ANTHROPIC_BASE_URL` | No | Override Anthropic API endpoint |
| `AXE_OPENAI_BASE_URL` | No | Override OpenAI API endpoint |
| `AXE_OPENCODE_BASE_URL` | No | Override OpenCode API endpoint |
| `TAVILY_API_KEY` | If using web_search | Tavily web search API key |
| `CONTEXT_DEV_API_KEY` | If using context_search | Context.dev search API key; requests consume API credits |
| `SEARCHAPI_API_KEY` | If using searchapi_search | SearchApi API key |
| `AXE_SEARCHAPI_RESOLVE_LINKS` | No | Set to `false` to keep Google redirect links in `searchapi_search` results |
| `TINYFISH_API_KEY` | If using tinyfish_search | TinyFish API key for TinySearch |
| `AXE_WEB_SEARCH_BASE_URL` | No | Override web search endpoint |

## CLI Reference

### Commands

| Command | Description |
|---|---|
| `axe run <agent>` | Run an agent |
| `axe agents list` | List all configured agents |
| `axe agents show <agent>` | Display an agent's full configuration |
| `axe agents init <agent>` | Scaffold a new agent TOML file |
| `axe agents edit <agent>` | Open an agent TOML in `$EDITOR` |
| `axe config path` | Print the configuration directory path |
| `axe config init` | Initialize the config directory with defaults |
| `axe gc <agent>` | Run memory garbage collection for an agent |
| `axe gc --all` | Run GC on all memory-enabled agents |
| `axe version` | Print the current version |

### Run Flags

| Flag | Default | Description |
|---|---|---|
| `--model <provider/model>` | from TOML | Override the model (e.g. `anthropic/claude-sonnet-4-20250514`) |
| `--skill <path>` | from TOML | Override the skill file path |
| `--workdir <path>` | from TOML or cwd | Override the working directory |
| `--timeout <seconds>` | 120 | Request timeout |
| `--max-tokens <int>` | 0 (unlimited) | Cap cumulative token usage for the run (exit code 4 if exceeded) |
| `--dry-run` | false | Show resolved context without calling the LLM |
| `--verbose` / `-v` | false | Print debug info (model, timing, tokens, provider-reported cache counts, retries) to stderr; without a budget only nonzero cache counts are shown |
| `--json` | false | Wrap output in a JSON envelope with metadata |
| `-p` / `--prompt <string>` | (none) | Inline prompt used as the user message; takes precedence over stdin |
| `--agents-dir <path>` | (auto-discover) | Override agent search directory |
| `--trust-project-agents` | false | Trust auto-discovered project agent configs (`<cwd>/axe/agents/`, `<workdir>/axe/agents/`); restores full path, MCP header, MCP host, and heuristic-only `run_command` behavior for the whole run including sub-agents |

#### User Message Precedence

The user message sent to the LLM is resolved in this order:

1. **`-p` / `--prompt` flag** — If provided with a non-empty, non-whitespace value, it is used as the user message.
2. **Piped stdin** — If `-p` is absent or empty/whitespace-only, piped stdin is used.
3. **Built-in default** — If neither `-p` nor stdin provides content, the default message `"Execute the task described in your instructions."` is used.

When `-p` is provided alongside piped stdin, the piped stdin is silently ignored (no warning is emitted). An empty or whitespace-only `-p` value is treated as absent and falls through to stdin, then the default.

**Example:**
```bash
axe run my-agent -p "Summarize the README"
```

### Exit Codes

| Code | Meaning |
|---|---|
| 0 | Success |
| 1 | Runtime error |
| 2 | Configuration error |
| 3 | Provider/network error |
| 4 | Token budget exceeded |

## Agent Configuration

Agents are defined as TOML files in `$XDG_CONFIG_HOME/axe/agents/`.

```toml
name = "pr-reviewer"
description = "Reviews pull requests for issues and improvements"
model = "anthropic/claude-sonnet-4-20250514"
system_prompt = "You are a senior code reviewer. Be concise and actionable."
skill = "skills/code-review/SKILL.md"
files = ["src/**/*.go", "CONTRIBUTING.md"]
workdir = "/home/user/projects/myapp"
max_turns = 75                # optional; defaults to 50 when unset
tools = ["read_file", "list_directory", "run_command"]
command_sandbox = false       # opt-in OS sandbox for run_command (Linux Landlock or macOS sandbox-exec)
sub_agents = ["test-runner", "lint-checker"]
allowed_hosts = ["api.example.com", "docs.example.com"]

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
headers = { Authorization = "Bearer ${MY_TOKEN}" }  # trusted/global configs only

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
max_retries = 3           # retry up to 3 times on transient errors
backoff = "exponential"   # "exponential", "linear", or "fixed"
initial_delay_ms = 500    # base delay before first retry
max_delay_ms = 30000      # maximum delay cap

[[mcp_servers]]
name = "filesystem"
transport = "stdio"
command = "/usr/local/bin/mcp-server-filesystem"
args = ["--root", "/home/user/projects"]
```

All fields except `name` and `model` are optional.

### Parameters

`reasoning_effort` is an optional string. Axe passes it through unchanged without value validation. Empty or omitted values mean the key is not sent. Only OpenAI, Atlas Cloud, Cheaper Inference, Eden AI, LiteLLM, LLMTR, Morse, Runcrate, Standard Compute, and TrustedRouter send it as top-level `reasoning_effort`. Anthropic, MiniMax, Ollama, OpenCode, Gemini, Bedrock, and OpenRouter ignore it. Supported values depend on the model, for example `low`, `none`, `high`, or `max`.

`empty_reply_retries` makes a run retry a final reply that has no content and no tool calls, up to that many times. Reasoning models produce such replies when they spend their whole output on reasoning. A retry drops the empty reply and adds a short user message asking for the answer. When the reply ended at its output-token limit (`length`, `max_tokens` or `MAX_TOKENS`), the retry also raises the output cap to `empty_reply_max_tokens`, or, when that is 0, to double `max_tokens`, or 16384 when `max_tokens` is unset. Each retry counts as a turn toward `max_turns` and its tokens toward the budget. When the retries are spent and the reply is still empty, the run fails with a runtime error instead of returning an empty answer. The default, 0, keeps the earlier behaviour: an empty reply ends the run successfully. `Options.EmptyReplyRetries` and `Options.EmptyReplyMaxTokens` override both keys for embedders. `--json` output reports `empty_reply_retries` when a retry happened.

OpenAI, Atlas Cloud, Cheaper Inference, Eden AI, LiteLLM, LLMTR, Morse, Runcrate, Standard Compute, and TrustedRouter send `temperature` when TOML explicitly sets it, including `"temperature": 0`. When TOML omits `temperature`, these providers omit the key. Other providers still omit zero temperatures.

`params.cache_enabled` defaults to `true` when omitted; set it to `true` or `false` explicitly to choose whether Axe uses applicable cache hints. Each run uses its own agent definition, so a sub-agent does not inherit its parent's choice. OpenAI Chat caching is provider-managed and automatic; setting this to `false` does not disable it.

For Anthropic Messages, an enabled hint marks the system prompt and preceding ordered tools as the static prefix. If the system is empty, it marks the last tool instead; if both are empty, Axe adds no breakpoint. Conversation messages, including tasks and sub-agent context, remain outside that breakpoint. Eligibility depends on provider and model constraints and cache availability; a hint does not guarantee a hit or savings.

For Bedrock Converse, enabled hints add separate default checkpoints after the system text and after the ordered tool specifications when each is present; empty static inputs add no checkpoint. Tool schema required names have stable ordering, and changing conversation messages remain outside these static prefixes. AWS model, API, region and routing determine support, checkpoint limits, minimum prefix sizes and TTL; shorter prefixes may not be cached. Cache reads and writes are provider-reported counts, not proof of hits or savings. See the [AWS prompt caching guide](https://docs.aws.amazon.com/bedrock/latest/userguide/prompt-caching.html) for current eligibility.

Cache counts are provider reports for this Agent Run only. With `--verbose` and no token budget, a `Cache:` line shows only the nonzero counts, for example `Cache:    120 read, 40 written` or `Cache:    120 read`; with a budget it always shows both counts, including zeros. `--json` reports the same cumulative counts as `cache_read_tokens` and `cache_write_tokens`, omitted when zero. A Nested Run's counts stay inside that Nested Run and do not reach the parent. Axe reports Anthropic and Bedrock cache reads and writes, and only OpenAI Chat cache reads. Counts are not proof of hits or savings.

#### Optional cache probe

To observe caching yourself, run the same agent twice with an identical system prompt and tools and a different task, using `--verbose` or `--json`, and compare the counts. Each run makes paid provider calls with your own credentials. Results are point-in-time and depend on model, region and provider limits; a zero count does not prove caching is disabled or unsupported. Do not include API keys or other secrets when you record results.

### Retry

Agents can retry on transient LLM provider errors — rate limits (429), server
errors (5xx), and timeouts. Retry is opt-in and disabled by default.

| Field | Default | Description |
|---|---|---|
| `max_retries` | 0 | Number of retry attempts after the initial request. 0 disables retry. |
| `backoff` | `"exponential"` | Strategy: `"exponential"` (with jitter), `"linear"`, or `"fixed"` |
| `initial_delay_ms` | 500 | Base delay in milliseconds before the first retry |
| `max_delay_ms` | 30000 | Maximum delay cap in milliseconds |

Only transient errors are retried. Authentication errors (401/403) and bad
requests (400) are never retried. When `--verbose` is enabled, each retry
attempt is logged to stderr. The `--json` envelope includes a `retry_attempts`
field for observability.

### Output Allowlist

Agents that use `url_fetch` or `web_search` can be restricted to specific hostnames with the `allowed_hosts` field:

```toml
allowed_hosts = ["api.example.com", "docs.example.com"]
```

| Behavior | Detail |
|---|---|
| Empty or absent | All public hostnames allowed |
| Non-empty list | Only exact hostname matches permitted (case-insensitive, no wildcard subdomains) |
| Private/reserved IPs | `url_fetch` blocks loopback, link-local, RFC 1918, CGNAT, multicast, broadcast, unspecified, and other reserved IPv4/IPv6 ranges regardless of allowlist; `web_search` always checks redirect destinations for reserved IPs while the operator-set base URL (`AXE_TAVILY_BASE_URL`) is exempt |
| Redirects | Each redirect destination is re-validated against `allowed_hosts` when configured and checked for private/reserved IPs |
| Sub-agents | Inherit the parent's `allowed_hosts` unless the sub-agent TOML explicitly sets its own |

### Token Budget

Cap cumulative token usage (input + output, across all turns and sub-agent calls) for a single run:

```toml
[budget]
max_tokens = 50000   # 0 = unlimited (default)
```

Or override via flag:

```bash
axe run my-agent --max-tokens 10000
```

The flag takes precedence over TOML when set to a value greater than zero.

When the budget is exceeded, the current response is returned but no further tool calls execute. The process exits with **code 4**. Memory is not appended on a budget-exceeded run.

With `--verbose`, each turn logs cumulative usage to stderr. With `--json`, the output envelope includes `budget_max_tokens`, `budget_used_tokens`, and `budget_exceeded` fields (omitted when unlimited).

### Response Format

Constrain LLM output to a specific format via the `[params]` section. Forwarded by OpenAI, Atlas Cloud, Cheaper Inference, Eden AI, LiteLLM, LLMTR, Morse, Ollama, OpenRouter, Runcrate, Standard Compute, and TrustedRouter providers; other providers ignore this setting. For gateways, support depends on the selected model and backend.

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

## Tools

Agents can use built-in tools to interact with the filesystem and run commands. When tools are enabled, the agent enters a conversation loop — the LLM can make tool calls, receive results, and continue reasoning for up to `max_turns` turns (default: 50).

### Built-in Tools

| Tool | Description |
|---|---|
| `list_directory` | List contents of a directory relative to the working directory |
| `read_file` | Read file contents with line-numbered output and optional pagination (offset/limit) |
| `write_file` | Create or overwrite a file, creating parent directories as needed |
| `edit_file` | Find and replace exact text in a file, with optional replace-all mode |
| `run_command` | Execute a shell command via `sh -c` and return combined output |
| `url_fetch` | Fetch URL content with HTML stripping and truncation |
| `web_search` | Search the web and return results |
| `call_agent` | Delegate a task to a sub-agent (controlled via `sub_agents`, not `tools`) |

Enable tools by adding them to the agent's `tools` field:

```toml
tools = ["read_file", "list_directory", "run_command"]
```

The `call_agent` tool is not listed in `tools` — it is automatically available when `sub_agents` is configured and the depth limit has not been reached. A successful sub-agent returns its final text unwrapped; a failed one returns `Error [<cause>]: sub-agent "<name>" failed - <detail>. You may retry or proceed without this result.`, where `<cause>` is one of `ceiling` (a spent token budget, the depth limit or the per-level deadline), `config`, `runtime` or `cancelled`. A budget spent mid-run keeps the partial text under a `Partial result:` marker.

### Path Security

All file tools (`list_directory`, `read_file`, `write_file`, `edit_file`) are sandboxed to the agent's working directory. Absolute paths, `..` traversal, and symlink escapes are rejected.

For trusted configs, agent `files` glob matches reached through intermediate symlinked directories that point outside the workdir are skipped (a `leak -> /outside` directory joined by a glob), so context files cannot read outside the workdir that way. For untrusted configs, static-prefix escapes such as `leak/*` (where `leak` links outside the project root) are rejected at config load, matches inside the project root but outside the workdir are skipped, and matches that leave the project root fail config load. A symlinked directory whose target stays inside the workdir keeps resolving.

`run_command` keeps its best-effort heuristic guard by default and supports an opt-in OS sandbox: set `command_sandbox = true` in agent TOML or `Options.CommandSandbox` in `pkg/runner`. On Linux it runs children under a strict Landlock profile: it confines child reads and writes to the workdir, allows read+execute on the system runtime paths and read+write on `/dev`, makes `/proc` and outside files unreadable, blocks writes outside the workdir (such as `/tmp`), and keeps network access allowed. Because the Linux runtime allowlist omits `/etc/resolv.conf`, `/etc/hosts`, `/etc/nsswitch.conf` and CA certificate bundles, commands that need DNS resolution or CA trust may fail under the sandbox; raw IP connections work. On macOS it wraps the child as `sandbox-exec -p <profile> /bin/sh -c <cmd>` with a matching strict profile: read/write confined to the workdir, read+execute on the system runtime allowlist (`/usr`, `/System`, `/Library`, `/Applications`, `/bin`, `/sbin`) plus the Homebrew prefixes `/opt/homebrew` and `/usr/local` (read+execute, never writable, so Homebrew-installed developer tools such as `git` run) plus runtime files for certs, resolver configuration, hosts and timezone data, `/dev` read+write, `/Users` and other outside paths blocked, `sysctl-read` denied broadly with a small allowlist — the value keys plus `sysctl.name2oid` name resolution (`sysctlbyname`, used by every Go binary at startup; resolution exposes no values) plus the `sysctl(1)` CLI's per-key format/name descriptors `sysctl.oidfmt.<oid>` / `sysctl.name.<oid>` keyed by numeric OID, without which the CLI's value fetch fails `EPERM`; sensitive process-environment keys (`kern.procargs2`, `kern.procinfo`, `kern.memstat`, `kern.boottime`) and their descriptors stay absent, so both CLI queries and direct reads of them remain denied (macOS has no `/proc`), `hw.pagesize_compat` is allowed because the Go runtime reads it at startup via `sysctlbyname` (every Go binary needs the system page size before `mallocinit`; the key exposes only the page size), and macOS exempts self-reads of `kern.procargs2` — a process may read its OWN procargs (harmless, its args/env are not secret from itself), while reading any OTHER process's procargs, the environment-snooping vector, is blocked by an explicit `(deny process-info*)` rule (on macOS 26 per-PID procargs queries are classified under the `process-info` operation, which `(deny default)` does not cover there; the explicit deny blocks cross-process reads while sandboxed binaries still run), `mach-lookup` allowed without a name filter because `dyld` and libsystem require Mach IPC service lookup at process startup (the Mach IPC surface is not confined), the root directory `/` itself readable because on macOS 26 (Tahoe) `dyld` enumerates volumes there to locate the shared cache — only the top-level directory listing is exposed, and file contents outside the workdir and runtime allowlist remain unreadable (discovered on macOS 26.7, where deny-default profiles otherwise abort at dyld startup), and network allowed. Apple has deprecated `sandbox-exec`, so it may disappear in a future macOS; the availability probe requires `/usr/bin/sandbox-exec` to exist and start, and otherwise fails with a hard, actionable error pointing at Docker (Docker remains the fallback for full isolation; add an explicit Docker network restriction such as `--network=none` or an egress policy for network isolation) rather than silently falling back. On Linux the sandbox requires Linux 5.13+ with Landlock and fails with a hard, actionable error when unavailable. Because `HOME` is the workdir, `git` may warn that it cannot read a `~/.gitconfig` outside the workdir; this is expected. See [`docs/src/tools/built-in.md`](docs/src/tools/built-in.md#os-command-sandbox-opt-in).

Auto-discovered project configs (`<cwd>/axe/agents/` and `<workdir>/axe/agents/`, including sub-agents) are untrusted by default: their `workdir`, `skill`, `memory.path`, `artifacts.dir`, and `files` patterns must resolve inside the project root, with no absolute paths outside it, `..` escapes, or symlink escapes. `axe gc` applies the same `memory.path` confinement. An untrusted config that lists `run_command` in its effective built-in tools (TOML `tools`, or `Options.Tools` when set) forces the command sandbox on and cannot disable it with `command_sandbox = false` or `Options.CommandSandbox`; where the sandbox is unavailable (Linux below 5.13 or without Landlock, or macOS where `/usr/bin/sandbox-exec` is missing or fails to start), the config is refused at load with an actionable error naming `run_command` and `--trust-project-agents`. An omitted or empty `tools` field enables no built-in tools, so the restriction does not apply. Global configs, `--agents-dir`, and `Options.AgentsDirs` are always trusted.

### Parallel Execution

When an LLM returns multiple tool calls in a single turn, they run concurrently by default. This applies to both built-in tools and sub-agent calls. Disable with `parallel = false` in `[sub_agents_config]`.

### MCP Tools

Agents can use tools from external [MCP](https://modelcontextprotocol.io/)
servers. Declare servers in the agent TOML with `[[mcp_servers]]`:

```toml
[[mcp_servers]]
name = "my-tools"
url = "https://my-mcp-server.example.com/sse"
transport = "sse"
headers = { Authorization = "Bearer ${MY_TOKEN}" }  # trusted/global configs only
```

At startup, axe connects to each declared server, discovers available tools via
`tools/list`, and makes them available to the LLM alongside built-in tools.

| Field | Required | Description |
|---|---|---|
| `name` | Yes | Human-readable identifier for the server |
| `url` | Yes | MCP server endpoint URL |
| `transport` | Yes | `"sse"` or `"streamable-http"` |
| `headers` | No | HTTP headers; values support `${ENV_VAR}` interpolation (trusted configs only) |

For untrusted auto-discovered project configs, `${ENV_VAR}` expansion in MCP
headers is rejected, and MCP server hosts must be public. `hostcheck` blocks
loopback, private, and reserved IP ranges (including RFC 1918, link-local,
CGNAT, multicast, and IPv6 unique-local/link-local) at connect and dial time. Trusted configs keep the previous behavior. Use
`--trust-project-agents` (or `Options.TrustProjectAgents`) to restore
env-expanded headers and loopback/private MCP servers for project configs.

For every config, trusted or not, configured MCP headers are never forwarded on
a cross-host redirect: when a redirect target's host (hostname and effective
port) differs from the configured server's, the configured headers are stripped
from the redirected request, so credentials such as `Authorization` values
cannot leak to another host. A redirect within the configured host still carries
them.

MCP tools are controlled entirely by `[[mcp_servers]]` — they are not listed in
the `tools` field. If an MCP tool has the same name as an enabled built-in tool,
the built-in takes precedence.

## Skills

Skills are reusable instruction sets that provide an agent with domain-specific knowledge and workflows. They are defined as `SKILL.md` files following the community SKILL.md format.

### Skill Resolution

The `skill` field in an agent TOML is resolved in order:

1. **Absolute path** — used as-is (e.g. `/home/user/skills/SKILL.md`)
2. **Relative to config dir** — e.g. `skills/code-review/SKILL.md` resolves to `$XDG_CONFIG_HOME/axe/skills/code-review/SKILL.md`
3. **Bare name** — e.g. `code-review` resolves to `$XDG_CONFIG_HOME/axe/skills/code-review/SKILL.md`

### Script Paths

Skills often reference helper scripts. Since `run_command` executes in the agent's `workdir` (not the skill directory), **script paths in SKILL.md must be absolute**. Relative paths will fail because the scripts don't exist in the agent's working directory.

```
# Correct — absolute path
/home/user/.config/axe/skills/my-skill/scripts/fetch.sh <args>

# Wrong — relative path won't resolve from the agent's workdir
scripts/fetch.sh <args>
```

### Directory Structure

```
$XDG_CONFIG_HOME/axe/
├── config.toml
├── agents/
│   └── my-agent.toml
└── skills/
    └── my-skill/
        ├── SKILL.md
        └── scripts/
            └── fetch.sh
```

## Local Agent Directories

By default, agents are loaded from `$XDG_CONFIG_HOME/axe/agents/`. Axe also supports project-local agent directories for per-repo agent definitions.

### Auto-Discovery

If `<cwd>/axe/agents/` exists, axe searches it before the global config directory. A local agent with the same name as a global agent shadows the global one.

```
my-project/
└── axe/
    └── agents/
        └── my-agent.toml   ← found automatically
```

### Explicit Override

Use `--agents-dir` to point to any directory:

```bash
axe run my-agent --agents-dir ./custom/agents
```

This flag is available on all commands: `run`, `agents list`, `agents show`, `agents init`, `agents edit`, and `gc`.

### Resolution Order

1. `--agents-dir` (if provided)
2. `<cwd>/axe/agents/` (auto-discovered)
3. `$XDG_CONFIG_HOME/axe/agents/` (global fallback)

The first directory containing a matching `<name>.toml` wins.

### Trust Model

Configs auto-discovered from `<cwd>/axe/agents/` and `<workdir>/axe/agents/` (including sub-agents loaded from the parent workdir) are **untrusted by default**. Global configs (`$XDG_CONFIG_HOME/axe/agents/`), `--agents-dir`, and `Options.AgentsDirs` are always trusted.

For an untrusted config:

- `workdir`, `skill`, `memory.path`, `artifacts.dir`, and `files` patterns must resolve inside the project root (`<cwd>` for `<cwd>/axe/agents/`, or the parent workdir for `<workdir>/axe/agents/`). Absolute paths outside it, `..` escapes, and symlink escapes are rejected. `axe gc` applies the same `memory.path` confinement.
- MCP server header values may not use `${ENV}` expansion.
- MCP server hosts must be public; `hostcheck` blocks loopback, private, and reserved IP ranges at connect and dial time.
- Listing `run_command` in the effective built-in tools list (TOML `tools`, or `Options.Tools` when set) forces the command sandbox on; `command_sandbox = false` and `Options.CommandSandbox` cannot disable it. Where the sandbox is unavailable (Linux below 5.13 or without Landlock, or macOS where `/usr/bin/sandbox-exec` is missing or fails to start), the config is refused at load with an error naming `run_command` and `--trust-project-agents`. An omitted or empty `tools` field enables no built-in tools, so this restriction does not apply.

Every rejection names the offending field and `--trust-project-agents`. `axe run --trust-project-agents`, `axe gc --trust-project-agents`, or `Options.TrustProjectAgents` trusts auto-discovered project configs for the whole run, including nested sub-agents, restoring absolute paths, env-expanded MCP headers, loopback/private MCP servers, and heuristic-only `run_command` unless the config opts into `command_sandbox`. The flag is off by default.

### Smart Scaffolding

`axe agents init <name>` writes to `<cwd>/axe/agents/` if that directory already exists, otherwise falls back to the global config directory.

The agent name must not be empty and must not contain path separators, `..`, quotes, or control characters. Such names are rejected with an error before the name is joined into the config path or interpolated into the scaffolded TOML.

## Providers

| Provider | API Key Env Var | Default Base URL |
|---|---|---|
| Anthropic | `ANTHROPIC_API_KEY` | `https://api.anthropic.com` |
| Atlas Cloud | `ATLASCLOUD_API_KEY` | `https://api.atlascloud.ai/v1` |
| Cheaper Inference | `CHEAPER_INFERENCE_API_KEY` | `https://api.cheaperinference.com/v1` |
| Eden AI | `EDENAI_API_KEY` | `https://api.edenai.run/v3` |
| LiteLLM (proxy) | `LITELLM_API_KEY` | `http://localhost:4000/v1` |
| Morse | `MORSE_API_KEY` | `https://inference.trymorse.ai/v1` |
| OpenAI | `OPENAI_API_KEY` | `https://api.openai.com` |
| Ollama | (none required) | `http://localhost:11434` |
| OpenCode | `OPENCODE_API_KEY` | Configurable |
| Runcrate | `RUNCRATE_API_KEY` | `https://api.runcrate.ai/v1` |
| Standard Compute | `STANDARDCOMPUTE_API_KEY` | `https://api.stdcmpt.com/v1` |
| LLMTR | `LLMTR_API_KEY` | `https://llmtr.com/v1` |
| TrustedRouter | `TRUSTEDROUTER_API_KEY` | `https://api.trustedrouter.com/v1` |
| AWS Bedrock | (uses AWS credentials) | Region-based |

**AWS Bedrock Configuration:**

Main and Nested Runs use the same AWS setup; neither uses an ordinary API key or base URL override.

- Region: `AWS_REGION` → `AWS_DEFAULT_REGION` → `AXE_BEDROCK_REGION` → `[providers.bedrock] region` in `config.toml`. A region is required and must be a single lowercase DNS label (1–63 lowercase ASCII letters, digits or hyphens, without a leading or trailing hyphen).
- Credentials: A complete `AWS_ACCESS_KEY_ID` and `AWS_SECRET_ACCESS_KEY` environment pair takes precedence, with optional `AWS_SESSION_TOKEN`. Otherwise, Axe reads `AWS_SHARED_CREDENTIALS_FILE` or `~/.aws/credentials`, selecting `AWS_PROFILE` or `default`; the profile must contain both keys. This is not the full AWS SDK credential chain. Nested setup failures provide guidance without revealing local credential-file paths to the parent.
- Model IDs: Use full Bedrock model IDs (e.g., `bedrock/anthropic.claude-3-5-sonnet-20241022-v2:0`).

For providers other than Bedrock, base URLs can be overridden with `AXE_<PROVIDER>_BASE_URL` environment variables or in `config.toml`.

For Atlas Cloud, use model names such as `atlascloud/qwen/qwen3.8-max` in agent TOML.

For Cheaper Inference, use model names such as `cheaperinference/gpt-5.4-mini` in agent TOML.

For Eden AI, model ids carry the upstream vendor as a prefix, such as `edenai/openai/gpt-4o-mini` or `edenai/anthropic/claude-haiku-4-5`. Custom Eden AI base URLs require HTTPS, except for `localhost` and loopback/private IP literals (for local proxies).

[Morse](https://trymorse.ai/inference?src=gh-axe) is a private OpenAI-compatible API whose catalog includes uncensored open-weight models. Use model names such as `morse/z-ai/glm-5.3-flash-uncensored` in agent TOML.

For Runcrate, use model names such as `runcrate/deepseek-ai/DeepSeek-V4.1-Flash` in agent TOML.

Standard Compute uses the OpenAI-compatible Chat Completions API. Set an agent model to `standardcompute/StandardCompute` to route each request to the cheapest enabled model that can handle it, with automatic fallback, or pin a model with any id from `GET https://api.stdcmpt.com/v1/models` (for example `standardcompute/<model-id>`). See https://standardcompute.com.

LLMTR is a prepaid gateway with an OpenAI-compatible Chat Completions API. Set an agent model to `llmtr/<vendor>/<model>`, for example `llmtr/qwen/qwen3.8-flash`; the model ids are listed by `GET https://llmtr.com/v1/models`. A few newer models only accept the Responses API and will not work with Axe. See https://llmtr.com.

[TrustedRouter](https://trustedrouter.com?utm_source=axe) is an OpenAI-compatible router whose gateways run in attested enclaves. Set an agent model to `trustedrouter/<vendor>/<model>`, for example `trustedrouter/deepseek/deepseek-v4-flash`, `trustedrouter/anthropic/claude-sonnet-5.5` or `trustedrouter/openai/gpt-5.4-mini`. Any chat model listed by `GET https://api.trustedrouter.com/v1/models` works.

For a [LiteLLM](https://github.com/BerriAI/litellm) proxy, set `LITELLM_API_KEY` (or `[providers.litellm] api_key`) and optionally `AXE_LITELLM_BASE_URL` (or `[providers.litellm] base_url`). The default URL is `http://localhost:4000/v1`; URLs without `/v1` work too. Use the proxy's model names, e.g. `litellm/claude-sonnet`.

When available, the run result's JSON `cost` field reports the **final response's cost**, not the total across earlier requests in a run with tool calls. Streaming falls back to `usage.cost` when no positive cost header is available. To enable that metadata, set this in the **LiteLLM proxy's YAML configuration**, not Axe's `config.toml`:

```yaml
litellm_settings:
  include_cost_in_streaming_usage: true
```

If the proxy does not report a valid cost, the JSON `cost` field is omitted.

## License

Apache-2.0. See [LICENSE](LICENSE).
