# Changelog

All notable changes to this project will be documented in this file. The compatibility promise for v1 releases is in [COMPATIBILITY.md](COMPATIBILITY.md).

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/),
and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [Unreleased]

### Added
- Opt-in Linux Landlock sandbox for `run_command`: new per-agent TOML key `command_sandbox = true` and matching additive `Options.CommandSandbox` in `pkg/runner`. Its zero value keeps today's heuristic-only behavior. When enabled, `run_command` children run under a strict Landlock profile applied through a self-re-exec wrapper that confines only the child process: read+write is confined to the workdir, system runtime paths (`/usr`, `/lib`, `/lib64`, `/bin`, `/sbin`, `/etc/alternatives`, `/usr/local`) are read+exec, `/dev` is read+write, `/proc` and outside files are unreadable, and writes outside the workdir (such as `/tmp`) are blocked. Network access stays allowed. Requesting the sandbox on a kernel without Landlock (below Linux 5.13) fails with a hard, actionable error instead of silently falling back. Because `HOME` is the workdir, `git` may warn that it cannot read a `~/.gitconfig` outside the workdir; this is expected.
- `--trust-project-agents` CLI flag (for `run` and `gc`) and matching `Options.TrustProjectAgents` in `pkg/runner` trust auto-discovered project agent configs (`<cwd>/axe/agents/` and `<workdir>/axe/agents/`, including sub-agents) for the whole run, restoring the previous behavior: absolute `workdir`/`skill`/`memory.path`/`artifacts.dir` paths, env-expanded MCP headers, and loopback/private MCP servers. By default project configs are untrusted and confined to their project root; `axe gc` applies the same `memory.path` confinement. For untrusted configs, MCP header `${ENV}` expansion is rejected and MCP hosts must be public (checked at connect and dial time). Global, `--agents-dir`, and `Options.AgentsDirs` configs are unchanged.
- Opt-in macOS `sandbox-exec` containment for `run_command`, using the same `command_sandbox` TOML key and `Options.CommandSandbox` field as Linux (no new configuration surface). On macOS the child runs as `sandbox-exec -p <profile> /bin/sh -c <cmd>` under a strict profile mirroring Linux: read+write confined to the workdir, read+execute on `/usr`, `/System`, `/Library`, `/Applications`, `/bin`, `/sbin` plus the Homebrew prefixes `/opt/homebrew` and `/usr/local` (read+execute, never writable, so Homebrew-installed developer tools such as `git` and their dylib dependencies run) plus runtime files for certs, resolver configuration, hosts and timezone data, `/dev` read+write, `/Users` and other outside paths blocked except the root directory `/` listing (macOS 26 `dyld` enumerates volumes there to locate the shared cache; contents outside the allowlist remain unreadable), `sysctl-read` denied broadly with a small allowlist — the value keys plus `sysctl.name2oid` name resolution (`sysctlbyname`, used by every Go binary at startup; resolution maps names only, exposing no values) plus the `sysctl(1)` CLI's per-key format/name descriptors `sysctl.oidfmt.<oid>` / `sysctl.name.<oid>` keyed by numeric OID, without which the CLI's value fetch fails `EPERM`; sensitive process-environment keys (`kern.procargs2`, `kern.procinfo`, `kern.memstat`, `kern.boottime`) and their descriptors stay absent, so both CLI queries and direct reads of them remain denied, and `process-info` is denied explicitly because on macOS 26 cross-process `kern.procargs2` queries are classified under that operation, which `deny default` does not cover there (macOS exempts harmless self-reads; Docker remains the fallback for full isolation), unfiltered `mach-lookup` allowed because `dyld` and libsystem need Mach IPC service lookup at process startup, and network access allowed. The availability probe checks that `/usr/bin/sandbox-exec` exists and can start; when it is missing or fails, `run_command` fails with a hard, actionable error pointing at Docker or `--trust-project-agents`, never a silent fallback. Apple has deprecated `sandbox-exec`, so it may disappear in a future macOS; Docker remains the fallback for full isolation including network. Because `HOME` is the workdir, `git` may warn that it cannot read a `~/.gitconfig` outside the workdir; this is expected.
- Untrusted auto-discovered project agent configs may list `run_command` only with the command sandbox forced on: `command_sandbox = false` and `Options.CommandSandbox` cannot disable it. Where the sandbox is unavailable (Linux kernels below 5.13 or without Landlock, or macOS where `/usr/bin/sandbox-exec` is missing or fails to start), an untrusted config listing `run_command` is refused at load with an actionable error naming `run_command` and `--trust-project-agents`; the flag (or `Options.TrustProjectAgents`) restores the previous heuristic-only behavior. Trusted configs are unchanged, and an omitted or empty `tools` field enables no built-in tools so the restriction does not apply.

### Fixed
- MCP tool parameters that take a list or an object now work when the model fills them with JSON text. They are still declared to the model as strings, but the text is sent to the server as the JSON array or object instead of a quoted string, which servers that validate their input rejected. The parameter type is also recognized when it is nullable (`"type": ["array", "null"]`, `anyOf`/`oneOf` with `null`) or a local `$ref`, so an optional number or boolean is declared and sent with its own type. Text that is not valid JSON of that kind is sent unchanged.
- `web_search` now enforces `allowed_hosts` (when configured) against the host of the effective Tavily base URL — `AXE_TAVILY_BASE_URL` when set, otherwise `api.tavily.com` — before making a request, with an error naming the host to add. A self-hosted proxy therefore needs its host listed in `allowed_hosts`; the operator-set base URL is not subject to the private-IP block. This matches the documented allowlist behavior for `url_fetch` and `web_search`.
- The `hostcheck` private/reserved IP guard now blocks the complete reserved range list, adding `192.0.0.0/24`, `198.18.0.0/15`, `224.0.0.0/4`, `240.0.0.0/4`, `255.255.255.255/32`, `::/128`, `ff00::/8`, and `64:ff9b::/96` for raw IP literals and DNS answers, covering `url_fetch` and untrusted MCP hosts.
- `read_file` no longer overflows or panics for any `offset`/`limit` integer: line selection compares `limit` against the remaining lines, so a huge limit such as `offset=2, limit=MaxInt64` clamps to the end of the file instead of panicking with a slice bounds error.
- A panic in any tool dispatch — built-in, MCP, or `call_agent`, serial or parallel — is caught and returned to the model as an error tool result naming the tool with a generic "panicked" message; the raw panic value (which can carry secrets) never reaches the model and is written to stderr diagnostics with a stack trace instead. The process and run continue instead of the process exiting.
- Default-on tool I/O caps (fixed constants, no new TOML key or `Options` field): `read_file` reads at most 10 MiB from disk per call (larger files return a clear error) and returns at most 100 KB model-visible; `list_directory` returns at most 100 KB model-visible; MCP tool results return at most 100 KB model-visible with MCP HTTP response body reads capped at 10 MiB. `run_command` (100 KB), `url_fetch` (10,000 bytes) and `--json` `tool_call_details` (1024 bytes) are unchanged. Truncation markers follow the existing `... [truncated...]` convention and cut on rune boundaries.
- File tools (`read_file`, `write_file`, `edit_file`, `list_directory`) open the final path component with `O_NOFOLLOW` and re-verify the opened file's real path through `/proc/self/fd` on Linux, narrowing the validate-then-open TOCTOU window. The residual race (an external process racing intermediate directories) is accepted and documented in `docs/src/tools/built-in.md`; `write_file` and `edit_file` still follow final-component symlinks whose targets stay inside the workdir.
- `run_command` validation now rejects quoted commands passed to nested shells and `eval` (`sh -c 'cat /etc/passwd'`, `sh -c "cat /etc/passwd"`, `eval 'cat /etc/passwd'`), absolute paths containing `..` (such as `/dev/../etc/hostname`), and bare relative symlinks that resolve outside the working directory (`cat link` where `link -> /etc/passwd`). Legitimate relative commands keep working. The default guard remains best-effort; `docs/src/tools/built-in.md` documents the accepted bypass classes and points to the opt-in `command_sandbox` setting or Docker for real containment.
- Agent `files` glob matches reached through intermediate symlinked directories that point outside the workdir are now skipped, for every config trusted or not, matching the documented promise that symlinks pointing outside the workdir are skipped. Previously a `leak -> /outside` directory inside the workdir joined by a glob (such as `files = ["leak/*.txt"]`) leaked the outside files' contents into the system prompt. A symlinked directory whose target stays inside the workdir keeps resolving.
- Configured MCP headers are never forwarded on a cross-host redirect, for every config trusted or not. When a redirect target's host (hostname, compared case-insensitively, and effective port) differs from the configured server's, the configured headers are stripped from the redirected request, so credentials such as `Authorization` values cannot leak to another host. A redirect within the configured host still carries them.
- `axe agents init <name>` rejects names containing path separators, `..`, quotes, or control characters (and empty names) with an actionable error, before the name is joined into the config path or interpolated into the scaffolded TOML. Previously a name such as `../evil` wrote a config file outside the agents directory and a quote broke out of the TOML `name` string. `axe agents edit <name>` applies the same validation before the name is joined into the config path that `$EDITOR` opens; previously a crafted name such as `../evil` opened a TOML outside the agents directory.
- Optional `searchapi_search` tool for Google results through SearchApi; select it in `tools` and set `SEARCHAPI_API_KEY`. Existing Tavily `web_search` is unchanged.
- Optional `tinyfish_search` tool using TinySearch, TinyFish's web search API for agents; select it in `tools` and set `TINYFISH_API_KEY`. Existing Tavily `web_search` is unchanged.

## [1.15.0] - 2026-12-20

### Added
- Optional `context_search` tool using Context.dev Highlights and source URLs; select it in `tools` and set `CONTEXT_DEV_API_KEY`. Existing Tavily `web_search` is unchanged.

### Fixed
- `axe gc` now sends the OpenRouter attribution headers (`HTTP-Referer`, `X-OpenRouter-Title`, `X-OpenRouter-Categories`) configured through `AXE_OPENROUTER_REFERER`, `AXE_OPENROUTER_TITLE`, `AXE_OPENROUTER_CATEGORIES` or `config.toml`, as an Agent Run already does. Nothing is sent when they are unset.
- `axe gc` now retries per the agent's `[retry]` block, as an Agent Run does. Retries stay off unless `[retry]` is set.
- `axe gc` now uses the agent's `timeout` for its analysis request instead of always 120 seconds. It stays 120 seconds when `timeout` is unset.
- Honour a sub-agent's own `[retry]`, `params.response_format` and `stream` settings. A Nested Run now retries transient provider errors, sends its configured response format, and streams internally exactly as a top-level Agent Run with the same TOML does. Streamed text stays inside the Nested Run and the Nested Outcome remains the final text.
- A Nested Run now resolves its own artifact lifecycle. An explicitly configured `artifacts.dir` persists and its files appear in the parent `Result` attributed to the sub-agent; an auto-created nested artifact directory is removed before the Nested Outcome returns. Artifact routing works at any nesting depth, and a sub-agent no longer writes into its parent's artifact directory.
- A Nested Run rejects an `artifacts.dir` inside an ancestor's auto-created artifact directory that is removed when that ancestor ends, with `Error [config]: ...`, instead of reporting artifacts in the parent `Result` that no longer exist. `--keep-artifacts` keeps such a top-level directory, so the same configuration is accepted with it.
- A top-level run no longer commits its memory entry when writing the reply to stdout fails (final text, `--json`, or streamed text). The exit status is unchanged.
- `write_file` again writes through symlinks whose targets stay inside the workdir or artifact directory, including absolute targets under a relative `--workdir` and targets that do not exist yet; targets outside it, including through a dangling link chain, are still rejected.
- A verbose Nested Run again prints the `[sub-agent]` `max_entries` memory warning with the `axe gc` hint.
- The `call_agent` tool result now names a closed cause: `Error [ceiling]: ...` for a spent token budget, the depth limit or the per-level deadline, `Error [config]: ...` for validation and load failures, `Error [runtime]: ...` for provider and execution failures, and `Error [cancelled]: ...` for a cancelled run context. A token-ceiling stop is no longer reported as success; a mid-run budget stop keeps the partial text under a `Partial result:` marker. Top-level Agent Runs and `--json` field names, types and meanings are unchanged.
- Report mid-stream Ollama errors instead of treating partial output as a successful response.
- Truncating `run_command` output, `url_fetch` responses, memory entries and verbose log previews no longer splits a multi-byte character, so Arabic, CJK and emoji text stays valid UTF-8 in tool results and memory files.

## [1.14.0] - 2026-12-09

### Added
- Opt-in retry of empty final replies: `params.empty_reply_retries` and `params.empty_reply_max_tokens` in agent TOML, and `Options.EmptyReplyRetries` and `Options.EmptyReplyMaxTokens` in `pkg/runner`. A final reply with no content and no tool calls, typical of a reasoning model that spent its output on reasoning, is retried with a short nudge; a reply cut off at its output-token limit is also retried with a larger cap. When retries are spent and the reply is still empty, the run fails with a runtime error. Retries count toward `max_turns` and the token budget, sub-agents read their own TOML, and `--json` reports `empty_reply_retries` when non-zero. The default, 0, keeps today's behaviour.

## [1.13.1] - 2026-12-05

### Fixed
- Allow relative paths in `run_command` validation: a `/` inside a shell word is now treated as a relative path separator instead of the start of an absolute path, so commands such as `git checkout -b agent/run_1`, `gh api repos/owner/repo/pulls`, and `cat src/main.go` are no longer refused (#117). Absolute paths at a word start or after a shell expansion ("$X/etc/passwd"), quoted fragments, and traversal or symlink escapes out of the working directory are still rejected.

## [1.13.0] - 2026-12-04

### Added
- Morse provider using the OpenAI-compatible Chat Completions API
- Cheaper Inference provider using the OpenAI-compatible Chat Completions API
- LiteLLM proxy provider (`litellm/<model>`), with the final response's cost reported from the proxy when available (#95).
- Runcrate provider using the OpenAI-compatible Chat Completions API
- Eden AI provider (`edenai/<vendor>/<model>`) using the OpenAI-compatible Chat Completions API, with `EDENAI_API_KEY`, streaming, and HTTPS custom endpoints (HTTP is restricted to localhost and loopback/private IP literals).
- Standard Compute provider using the OpenAI-compatible Chat Completions API
- LLMTR provider using the OpenAI-compatible Chat Completions API
- `Options.CommandEnv` in `pkg/runner` adds `KEY=VALUE` pairs (split at the first `=`) to the environment of each `run_command` execution, so embedding programs can pass proxy, CA and `git`/`gh` settings to those commands. A nil value keeps the v1.12.0 environment unchanged; entries for sandbox-owned or inherited keys (`HOME`, `TMPDIR`, `PATH`, `LANG`, `LC_ALL`, `USER`, `LOGNAME`, `TERM`) are a `ConfigError`; the runner's own diagnostics and config errors never print values, but command output, model requests and `Result` can contain them; sub-agents do not inherit the pairs.

### Fixed
- Sign Bedrock requests correctly for model IDs that contain `:` (such as `anthropic.claude-3-5-sonnet-20241022-v2:0`) by URI-encoding the SigV4 canonical path.
- Validate resolved Bedrock regions before endpoint construction, keep Nested credential-file details out of parent-facing setup errors, and send Converse tool results with the user role.
- Use the same AWS region and credential resolution for Nested Bedrock Runs as Main Runs, without an ordinary API key or base URL override.
- Omit empty tool descriptions from Bedrock Converse requests while preserving nonempty descriptions.
- Serialize Bedrock Converse static checkpoints as separate union entries, wrap tool schemas, and keep required names stable; cache eligibility remains subject to the [AWS prompt caching guide](https://docs.aws.amazon.com/bedrock/latest/userguide/prompt-caching.html).
- Resolve each Nested Run's cache choice independently and mark the complete Anthropic static prefix, including tools-only requests.
- Keep required tool-schema names in stable order for Anthropic Messages and OpenAI Chat.
- Preserve all tool-call arguments, text, finish reasons, and usage when OpenAI-compatible streaming chunks combine them (#95).
- Ignore malformed optional gateway cost metadata without breaking OpenAI-compatible streams or JSON results (#95).

### Changed
- Document provider-reported cache usage and its per-Run JSON scope.
- `--verbose` diagnostics on stderr now show nonzero provider-reported cache counts without a token budget, matching the counts already shown with a budget; with a budget the existing `Cache:` line is unchanged. Output without `--verbose`, `--json` fields and budget accounting are unchanged.

## [1.12.0] - 2026-11-16

### Added
- Scheduled `provider-key-check` workflow. It makes one minimal call per smoke-test provider key (Anthropic, OpenAI, OpenRouter, Tavily) and opens or updates one issue when a key fails with an auth, billing, or missing-secret error.
- `make check` and CI now run a pinned apidiff check of `pkg/runner` against `v1.11.0`; incompatible changes fail the check.
- `Options.ToolHook` in `pkg/runner` lets a host allow, deny, or stub each tool call before dispatch. A denied call is not run and returns an error result. A hook with a non-empty `sub_agents` list is a `ConfigError`.
- `Options.ToolObserver` in `pkg/runner` receives one metadata-only `ToolEvent` per tool call after each turn's calls finish: the call, the effective action, the call ID, whether it failed, the result length, the dispatch duration, and the turn. It never includes result text. A nil observer changes nothing.
- `Options.MCPServers` in `pkg/runner` adds MCP servers from code, merged after the agent's TOML servers. A duplicate name is a `ConfigError`. Header values are never printed, and a header variable that is unset is a `ConfigError`. A nil or empty list changes nothing.
- `Options.Tools` in `pkg/runner` replaces the agent's TOML built-in tool list for one run when non-nil. Names are checked like TOML tools, and an unknown or empty name is a `ConfigError`. A nil list keeps the TOML list, and an empty list gives no built-in tools. The list does not limit MCP tools or `call_agent`. A built-in removed by the list no longer shadows a same-named MCP tool, which is now registered.
- `Options.MaxTurns` in `pkg/runner` overrides the agent's TOML `max_turns` for one run when greater than 0. Zero keeps the TOML value, and a TOML value of 0 or unset means 50. A negative value is a `ConfigError`. Sub-agents do not inherit the value.
- `Options.APIKey` and `Options.BaseURL` in `pkg/runner` override the provider key and base URL for one run; precedence is Options, then env var, then `config.toml`; an empty value means unset; neither value is printed; both are ignored for `bedrock`.

### Changed
- `pkg/runner` imports and source builds require Go 1.26.11 (previously 1.25.0). With automatic toolchain switching disabled, an older installed Go version fails to build.
- Gate tagged releases on changelog and ancestry admission, reusable CI checks, and a nonpublishing package smoke check before publication.

### Fixed
- Preserve eligible large top-level integer tool arguments without float64 rounding or scientific notation.

## [1.11.0] - 2026-10-21

### Added
- Atlas Cloud provider using the OpenAI-compatible Chat Completions API
- OpenRouter provider support with streaming, configurable app attribution, and `cost` / `cache_status` in `--json` output (#85)
- `reasoning_effort` in agent TOML `[params]`, passed through unchanged without validation. OpenAI and Atlas Cloud send it as a top-level field when non-empty. Other providers ignore it.
- Pre-built message history in `pkg/runner` via `Options.Messages`, with updated history returned in `Result.Messages` (#86)
- Prompt caching for Anthropic and Bedrock (`cache_enabled` in `[params]`, default: true), plus OpenAI cache reporting. Non-zero `cache_read_tokens` and `cache_write_tokens` appear in `--json` output (#87)
- Configurable `max_turns` in agent TOML (default: 50 when unset or zero) (#88)

### Changed
- OpenAI and Atlas Cloud send `"temperature": 0` when agent TOML explicitly sets `temperature = 0`. Unset temperature remains omitted, and other providers are unchanged. This changes behavior for agents that set `temperature = 0.0`.

## [1.10.0] - 2026-05-05

### Added
- Extract runner logic into pkg/runner package (#81)

## [1.9.0] - 2026-04-25

### Added
- Artifacts default write option (#77)

## [1.8.0] - 2026-04-21

### Added
- Response format parameter in `[params]` config for structured output (#76)

## [1.7.1] - 2026-04-06

### Fixed
- Mask URLs in command path validation (#70)

### Changed
- Add streaming, timeout, and tool_call_details fields to v1.7.0 docs (#69)

## [1.7.0] - 2026-04-01

### Added
- Response streaming support (#68)
- Smoke-test CI workflow (#55)
- Top-level timeout for agent TOML (#63)

### Changed
- Add turn and duration_ms to tool_call_details in --json output (#64)

## [1.6.1] - 2026-03-26

### Fixed
- Resolve relative artifact dirs against agent workdir, not process CWD

## [1.6.0] - 2026-03-24

### Added
- Artifact management system (#47)
- Inline prompt flag for `axe run` (#46)
- mdBook documentation site and deploy workflow (#50)

### Changed
- Expanded release skill with version bump, README, and GHCR steps

## [1.5.0] - 2026-03-20

### Added
- Output allowlist for outgoing connections (#45)
- Local agent directory support (#41)
- Token budget limits per agent run (#37)

### Changed
- Consolidate Docker release workflow (#44)
- Bump github.com/modelcontextprotocol/go-sdk from 1.4.0 to 1.4.1 (#39)

## [1.4.0] - 2026-03-17

### Added
- AWS Bedrock provider support (#18)
- Retry logic for intermittent LLM provider failures (#35)

### Fixed
- Add path sandbox enforcement to `run_command` tool (#31)
- Update Dockerfile to Go 1.25 and bump CI actions to Node 24

## [1.3.0] - 2026-03-15

### Added
- Google Gemini provider support
- MiniMax provider support (#27)
- GHCR docker publish workflow on version tags (#33)

### Fixed
- Use max_completion_tokens for OpenAI provider (#34)

## [1.2.0] - 2026-03-10

### Added
- OpenCode provider support
- HTTP request timeout (15s per-request) for `url_fetch` tool
- HTML tag stripping for `url_fetch` responses

## [1.1.1] - 2026-03-06

### Fixed
- Remove hardcoded `/v1` from OpenAI provider URL path

## [1.1.0] - 2026-03-06

### Added
- MCP tool support
- `web_search` built-in tool using Tavily Search API
- `url_fetch` built-in tool
- JSON `tool_call_details` in run output
- Refusal detection in JSON output
- Executable examples

### Changed
- Docker docs for running a single agent with selective mounts

## [1.0.0] - 2026-03-02

### Added
- Core CLI with `run`, `agents list`, `agents show`, `agents init`, `agents edit`, `gc`, and `config init` commands
- TOML-based agent configuration with SKILL.md context support
- Multi-provider LLM support: Anthropic, OpenAI, and Ollama
- Tool-calling system with `read_file`, `write_file`, `edit_file`, `list_directory`, and `run_command` tools
- Sub-agent orchestration with `call_agent` tool and depth-limited execution
- Agent memory system with XDG-compliant data storage and garbage collection
- Path security: `~` and `$VAR` expansion for user-supplied paths
- Stdin piping support for composing with Unix tools
- Dry-run mode and per-tool verbose logging
- Docker containerization support
- CI workflows: lint, test, build, and GoReleaser

### Fixed
- Arg validation UX and skill path resolution
- staticcheck/errcheck lint issues
- Duplicate error silencing, glob validation, and nil ExitError guard

[unreleased]: https://github.com/jrswab/axe/compare/v1.15.0...HEAD
[1.15.0]: https://github.com/jrswab/axe/compare/v1.14.0...v1.15.0
[1.14.0]: https://github.com/jrswab/axe/compare/v1.13.1...v1.14.0
[1.13.1]: https://github.com/jrswab/axe/compare/v1.13.0...v1.13.1
[1.13.0]: https://github.com/jrswab/axe/compare/v1.12.0...v1.13.0
[1.12.0]: https://github.com/jrswab/axe/compare/v1.11.0...v1.12.0
[1.11.0]: https://github.com/jrswab/axe/compare/v1.10.0...v1.11.0
[1.10.0]: https://github.com/jrswab/axe/compare/v1.9.0...v1.10.0
[1.9.0]: https://github.com/jrswab/axe/compare/v1.8.0...v1.9.0
[1.8.0]: https://github.com/jrswab/axe/compare/v1.7.1...v1.8.0
[1.7.1]: https://github.com/jrswab/axe/compare/v1.7.0...v1.7.1
[1.7.0]: https://github.com/jrswab/axe/compare/v1.6.1...v1.7.0
[1.6.1]: https://github.com/jrswab/axe/compare/v1.6.0...v1.6.1
[1.6.0]: https://github.com/jrswab/axe/compare/v1.5.0...v1.6.0
[1.5.0]: https://github.com/jrswab/axe/compare/v1.4.0...v1.5.0
[1.4.0]: https://github.com/jrswab/axe/compare/v1.3.0...v1.4.0
[1.3.0]: https://github.com/jrswab/axe/compare/v1.2.0...v1.3.0
[1.2.0]: https://github.com/jrswab/axe/compare/v1.1.1...v1.2.0
[1.1.1]: https://github.com/jrswab/axe/compare/v1.1.0...v1.1.1
[1.1.0]: https://github.com/jrswab/axe/compare/v1.0.0...v1.1.0
[1.0.0]: https://github.com/jrswab/axe/releases/tag/v1.0.0
