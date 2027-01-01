# Built-in Tools

When tools are enabled, the agent enters a conversation loop — the LLM can make tool calls, receive results, and continue reasoning for up to `max_turns` turns (default: 50).

Enable tools by adding them to the agent's `tools` field:

```toml
tools = ["read_file", "list_directory", "run_command"]
```

## Available Tools

| Tool | Description |
|---|---|
| `list_directory` | List contents of a directory relative to the working directory |
| `read_file` | Read file contents with line-numbered output and optional pagination (offset/limit) |
| `write_file` | Create or overwrite a file, creating parent directories as needed |
| `edit_file` | Find and replace exact text in a file, with optional replace-all mode |
| `run_command` | Execute a shell command via `sh -c` and return combined output |
| `url_fetch` | Fetch URL content with HTML stripping and truncation |
| `web_search` | Search the web and return results |
| `context_search` | Search Context.dev with Highlights and source URLs; requires `CONTEXT_DEV_API_KEY` |
| `searchapi_search` | Search Google through SearchApi; requires `SEARCHAPI_API_KEY` |
| `serpapi_search` | Search Google through SerpApi; requires `SERPAPI_API_KEY` |
| `tinyfish_search` | Search the web with TinySearch and return titles, source URLs and snippets; requires `TINYFISH_API_KEY` |
| `call_agent` | Delegate a task to a sub-agent (controlled via `sub_agents`, not `tools`) |

> **Note:** The `call_agent` tool is not listed in `tools` — it is automatically available when `sub_agents` is configured and the depth limit has not been reached.
>
> A successful sub-agent returns its final text unwrapped. A failed one returns `Error [<cause>]: sub-agent "<name>" failed - <detail>. You may retry or proceed without this result.`, where `<cause>` is one of `ceiling` (a spent token budget, the depth limit or the per-level deadline), `config`, `runtime` or `cancelled`. A budget spent mid-run keeps the partial text under a `Partial result:` marker, and validation failures return `Error [config]: <detail>` without a sub-agent name.

## Web search

`web_search` uses Tavily and requires `TAVILY_API_KEY`. It posts to `AXE_TAVILY_BASE_URL` when set, otherwise `https://api.tavily.com`.

When `allowed_hosts` is configured, the host of that effective base URL must be listed: include `api.tavily.com` for the default endpoint, or the proxy's hostname when `AXE_TAVILY_BASE_URL` is set. A disallowed host fails before any request with an error naming the host to add. Because the base URL is operator-set through the environment, it is exempt from the private/reserved-IP block; redirect destinations are always checked for private/reserved IPs and against `allowed_hosts` when configured.

## URL host checks

`url_fetch`, the MCP host guard for untrusted configs, and `web_search` redirect destinations reject loopback, private, and reserved IP addresses (the operator-set `web_search` base URL is exempt). The blocked ranges are `0.0.0.0/8`, `10.0.0.0/8`, `100.64.0.0/10`, `127.0.0.0/8`, `169.254.0.0/16`, `172.16.0.0/12`, `192.0.0.0/24`, `192.168.0.0/16`, `198.18.0.0/15`, `224.0.0.0/4`, `240.0.0.0/4`, `255.255.255.255/32`, `::/128`, `::1/128`, `64:ff9b::/96`, `fc00::/7`, `fe80::/10`, and `ff00::/8`. Raw IP literals are checked without DNS, and a hostname is rejected if any DNS answer falls in one of these ranges.

## Context search

Select `tools = ["context_search"]` to use Context.dev; the existing Tavily `web_search` is unchanged. Set `CONTEXT_DEV_API_KEY` in the environment. Requests consume Context API credits.

Queries accept 1–500 characters and return up to ten results with Highlights enabled. Missing or unsuccessful Highlights use labelled search descriptions. Empty results are reported explicitly; malformed or partial responses fail. Search has a 30-second overall deadline and a 2 MiB decoded-response limit. Pages are not fetched automatically.

If `allowed_hosts` is configured, include `api.context.dev` for the outbound search request. Returned source URLs are citations, not fetched destinations; `url_fetch` applies its own host checks when selected separately.

## SearchApi search

Select `tools = ["searchapi_search"]` to search Google through [SearchApi](https://www.searchapi.io/docs/google); the existing Tavily `web_search` is unchanged. Set `SEARCHAPI_API_KEY` in the environment.

Each call returns the first page of organic results (up to ten) with title, URL, date when present and snippet. Results default to the United States and English. The search has a 30-second deadline and a 2 MiB decoded-response limit. Pages are not fetched automatically.

Google returns some results as `google.com/goto` redirects that often open a Google page instead of the site. The tool sends those links to SearchApi's [Google Resolve API](https://www.searchapi.io/docs/google-resolve-api) in one batch to get the publisher URL. This can take tens of seconds, so it stops after 45 seconds or half of the time the agent has left, whichever is shorter. A link that is not resolved keeps the redirect and shows its site in the title. Set `AXE_SEARCHAPI_RESOLVE_LINKS=false` to skip this step.

If `allowed_hosts` is configured, include `www.searchapi.io` for the outbound requests. Returned source URLs are citations, not fetched destinations; `url_fetch` applies its own host checks when selected separately.

## SerpApi search

Select `tools = ["serpapi_search"]` to search Google through [SerpApi](https://serpapi.com/google-light-api); the existing Tavily `web_search` is unchanged. Set `SERPAPI_API_KEY` in the environment. You can get a key from the [SerpApi dashboard](https://serpapi.com/manage-api-key).

Each call returns up to ten organic results with titles, URLs, dates when present, and snippets. Empty results are reported explicitly. The search has a 30-second deadline and a 2 MiB decoded-response limit. The tool does not follow redirects or fetch result pages.

If `allowed_hosts` is configured, include `serpapi.com` for the outbound request. Returned source URLs are citations, not fetched destinations; `url_fetch` applies its own host checks when selected separately.

## TinyFish search

Select `tools = ["tinyfish_search"]` to use [TinySearch](https://docs.tinyfish.ai/tinysearch/api/search), TinyFish's web search API for agents; the existing Tavily `web_search` is unchanged. Set `TINYFISH_API_KEY` in the environment.

Queries accept 1–2000 characters. No location or language is sent, so results default to US/English. The API has no result-count parameter; every returned result is listed with its title, URL, publication date when present, and snippet. Empty results are reported explicitly; malformed responses fail. Search has a 30-second overall deadline and a 2 MiB decoded-response limit. Pages are not fetched automatically. Requests send `X-TF-Client-Name: axe` so TinyFish can identify traffic from Axe.

If `allowed_hosts` is configured, include `api.search.tinyfish.ai` for the outbound search request. Returned source URLs are citations, not fetched destinations; `url_fetch` applies its own host checks when selected separately.

## Path Security

All file tools (`list_directory`, `read_file`, `write_file`, `edit_file`) are sandboxed to the agent's working directory. Absolute paths, `..` traversal, and symlink escapes are rejected.

### File-open TOCTOU hardening

File tools open the final path component with `O_NOFOLLOW` and, on Linux, re-verify the opened file's real path through `/proc/self/fd` against the working (or artifact) directory before reading or writing. A concurrent filesystem change cannot swap the validated final component for a symlink, and on Linux an opened file whose real path now resolves outside the directory is rejected before its content is read, truncated, or written. On platforms without `/proc/self/fd` the real-path re-verification is skipped gracefully and the `O_NOFOLLOW` open plus the path validation remain. `write_file` and `edit_file` still follow a final-component symlink whose target stays inside the working or artifact directory; only escaping targets are rejected.

The residual TOCTOU race is accepted: an external process that can write the working directory can still race intermediate directories, or move an already-opened file after verification, between validation and the open. This hardening narrows that window but does not close it. For real containment against a hostile local process, run axe inside Docker or another sandbox.

### run_command Sandbox

`run_command` also applies heuristic path validation — it rejects commands containing:

- `..` path components that would escape the working directory
- Absolute paths outside the working directory, including absolute paths that contain `..`
- Symlink escapes, including bare relative symlinks that resolve outside the working directory
- `~` in shell expansion position (home directory expansion)
- Quoted commands passed to a nested shell (`sh -c`, `bash -c`, and similar) or `eval` that contain any of the above; these are validated recursively

> **Note:** This is a best-effort heuristic guard, not airtight sandboxing. It only scans command text, so it accepts script and interpreted indirection (for example `sh run.sh`, `python3 x.py`, `make`, or `. ./x`), encoded or constructed paths (for example `$(printf '\57')etc/passwd` or base64-decoded paths), and parent-environment `/proc` reads (for example `/proc/<axe-pid>/environ`, because only the child environment is stripped). Values supplied through `runner.Options.CommandEnv` are also visible to model-chosen commands by design. For real containment, enable the opt-in `command_sandbox` setting or run axe inside Docker.

#### OS command sandbox (opt-in)

Set `command_sandbox = true` in the agent TOML, or `Options.CommandSandbox` for an embedder run, to run `run_command` children under an OS filesystem sandbox in addition to the heuristic guard. The default `false` (zero value) keeps the heuristic-only behavior. Each sub-agent uses its own TOML setting; `Options.CommandSandbox` is not inherited.

For an untrusted auto-discovered project config (`<cwd>/axe/agents/` or `<workdir>/axe/agents/`, including sub-agents), listing `run_command` in the effective built-in tools list (the TOML `tools` field, or `Options.Tools` when set) forces the sandbox on: `command_sandbox = false` and `Options.CommandSandbox = false` cannot disable it. Where the sandbox is unavailable (Linux kernels below 5.13 or without Landlock, or macOS where `/usr/bin/sandbox-exec` is missing or fails to start), the config is refused at load with an actionable error naming `run_command` and `--trust-project-agents`. An omitted or empty `tools` field enables no built-in tools, so the restriction does not apply. Trusted configs (global, `--agents-dir`, `Options.AgentsDirs`, or any config when `--trust-project-agents` / `Options.TrustProjectAgents` is set) keep the heuristic-only default unless they opt into `command_sandbox`.

On Linux the child runs under a strict Landlock profile applied by a self-re-exec wrapper that confines only the child process (Landlock is irreversible per-thread, so it is never applied to the axe process):

- read and write are confined to the working directory (`HOME` and `TMPDIR` already point there);
- the system runtime allowlist (`/usr`, `/lib`, `/lib64`, `/bin`, `/sbin`, `/etc/alternatives`, `/usr/local`) is readable and executable so dynamically linked commands can start;
- `/dev` is readable and writable for device files such as `/dev/null`;
- `/proc` and files outside the working directory (such as `/etc/passwd` or a home-directory file outside the workdir) are unreadable, and writes outside the working directory (such as `/tmp`) are blocked.

Network access stays allowed: the sandbox does not apply Landlock TCP rules, so use Docker when you need network isolation. Because the Linux runtime allowlist does not include `/etc/resolv.conf`, `/etc/hosts`, `/etc/nsswitch.conf`, or CA certificate bundles, commands that need DNS resolution or CA trust may fail under the sandbox; raw IP connections work. Because `HOME` is the working directory, `git` may warn that it cannot read a `~/.gitconfig` outside the workdir; that warning is expected and does not fail the command.

On macOS the same `command_sandbox` setting wraps the child as `sandbox-exec -p <profile> /bin/sh -c <cmd>` (no self-re-exec is needed because `sandbox-exec` is the child-only wrapper) with a strict profile that mirrors Linux:

- read and write are confined to the working directory (`HOME` and `TMPDIR` already point there);
- the system runtime allowlist (`/usr`, `/System`, `/Library`, `/Applications`, `/bin`, `/sbin`) is readable and executable, plus the Homebrew prefixes `/opt/homebrew` and `/usr/local` (readable and executable, never writable) so Homebrew-installed developer tools such as `git` and their dylib dependencies can run, plus the runtime files common commands need (CA certificates, resolver configuration, `/etc/hosts`, and timezone data);
- `/dev` is readable and writable for device files such as `/dev/null`;
- `/Users` and other paths outside the working directory (such as `/etc/passwd`) are unreadable, and writes outside the working directory (such as `/tmp`) are blocked;
- `sysctl-read` is denied broadly with a small allowlist: for each allowed key, the value key itself (such as `kern.ostype` or `hw.pagesize`), the name-resolution node `sysctl.name2oid` (`sysctlbyname`, used by every Go binary at startup, maps names only and exposes no values), and the `sysctl(1)` CLI's per-key format/name descriptors `sysctl.oidfmt.<oid>` and `sysctl.name.<oid>`, keyed by the key's numeric OID (the CLI fetches them before reading a value; without them its fetch fails `EPERM`, while allowing them for one key does not unblock others). Sensitive process-environment keys (`kern.procargs2`, `kern.procinfo`, `kern.memstat`, `kern.boottime`) and their descriptors stay absent, so both CLI queries and direct reads remain denied — the macOS equivalent of blocking parent-environment snooping, since macOS has no `/proc`. Two nuances: `hw.pagesize_compat` is in the allowlist because the Go runtime reads it at startup via `sysctlbyname` (every Go binary needs the system page size before `mallocinit`); the key exposes only the page size. And macOS exempts self-reads: a process may read its OWN `kern.procargs2` regardless of the profile (harmless — its args/env are not secret from itself), while reading any OTHER process's procargs — the environment-snooping vector — is blocked by an explicit `(deny process-info*)` rule: on macOS 26 those per-PID queries are classified under the `process-info` operation, which `(deny default)` does not cover there (verified via CI probes on a macOS 26.7 runner, where the explicit deny blocks cross-process reads while sandboxed binaries still start and run);
- `mach-lookup` (Mach IPC service lookup) is allowed without a name filter because `dyld` and libsystem require it to start a process; the sandbox confines filesystem and sysctl access, not the Mach IPC surface. `process-info` is denied explicitly (see the sysctl bullet above).
- The root directory `/` itself is readable: on macOS 26 (Tahoe) `dyld` enumerates volumes there to locate the shared cache, so without this literal allow the child aborts at dyld startup (discovered on macOS 26.7, where deny-default profiles otherwise abort). Only the top-level directory listing is exposed — file contents outside the workdir and the runtime allowlist remain unreadable.

Network access stays allowed on macOS too: the profile allows network operations and does not confine network traffic, so use Docker when you need network isolation. Because `HOME` is the working directory, `git` may warn that it cannot read a `~/.gitconfig` outside the workdir; that warning is expected and does not fail the command.

Apple has deprecated `sandbox-exec`, so it may disappear in a future macOS. The availability probe checks that `/usr/bin/sandbox-exec` exists and can start (a successful probe is remembered for the lifetime of the process); when it is missing or fails, `run_command` fails with a hard, actionable error pointing at Docker (or `--trust-project-agents` for an untrusted config) and never silently falls back to the heuristic-only guard. Docker remains the fallback for full isolation; add an explicit Docker network restriction such as `--network=none` or an egress policy for network isolation.

The sandbox requires Linux 5.13 or newer with Landlock enabled on Linux, or a working `/usr/bin/sandbox-exec` on macOS. If `command_sandbox` is requested where the platform sandbox is unavailable, `run_command` fails with a hard, actionable error naming the requirement; it never silently falls back to the heuristic-only guard. An untrusted project config that lists `run_command` is refused at load in that situation unless `--trust-project-agents` / `Options.TrustProjectAgents` is set.

### Command environment

`run_command` builds an explicit environment: `HOME` and `TMPDIR` are set to the working directory, `PATH` and locale/identity/terminal variables (`LANG`, `LC_ALL`, `USER`, `LOGNAME`, `TERM`) are inherited from the parent process, and everything else is stripped.

Embedding programs can add pairs to this environment with `runner.Options.CommandEnv` (`KEY=VALUE`, split at the first `=`), so proxy, CA, `git` and `gh` settings reach the commands an agent runs. A nil or empty list keeps the environment unchanged. Entries for keys the sandbox sets or inherits (`HOME`, `TMPDIR`, `PATH`, `LANG`, `LC_ALL`, `USER`, `LOGNAME`, `TERM`) are rejected. Values are treated as secrets: the runner's own diagnostics and config errors never print them, but command output, model requests and `Result` can contain them. Sub-agents started through `call_agent` do not inherit the pairs.

## Tool Output Truncation

Model-visible tool results are capped with fixed constants (no TOML key or `Options` field) so a large file, directory listing, or MCP response cannot flood the conversation. Truncated output is cut on a UTF-8 rune boundary and ends with the shared `... [output truncated, exceeded 100KB]` marker (or the tool's existing marker).

| Tool | Limit |
|---|---|
| `read_file` | Reads at most **10 MiB** from disk per call; a larger file returns a clear error instead of being loaded. Model-visible output is capped at **100 KB**. |
| `list_directory` | Model-visible output is capped at **100 KB**. |
| MCP tools | Model-visible result is capped at **100 KB**; each MCP HTTP response body read is capped at **10 MiB**. |
| `run_command` | Combined output is capped at **100 KB** (`... [output truncated, exceeded 100KB]`), unchanged. |
| `url_fetch` | Response body is capped at **10,000 bytes** (`... [response truncated, exceeded 10000 characters]`), unchanged. |
| `--json` `tool_call_details` | Truncated to **1024 bytes** (`... (truncated)`), unchanged. |

A panic in any tool dispatch — built-in, MCP, or `call_agent`, serial or parallel — is caught and returned to the model as an error tool result naming the tool and a generic "panicked" message (the raw panic value never reaches the model); the panic detail and stack trace go to stderr diagnostics, and the run continues instead of the process exiting.

Plan accordingly if you're scripting against `--json` output.

## Parallel Execution

When an LLM returns multiple tool calls in a single turn, they run concurrently by default. This applies to both built-in tools and sub-agent calls. Disable with `parallel = false` in `[sub_agents_config]`. A nested run (a sub-agent started through `call_agent`) is the exception: its tool calls default to serial dispatch unless `[sub_agents_config] parallel = true` is explicitly set.
