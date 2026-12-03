# Changelog

All notable changes to this project will be documented in this file. The compatibility promise for v1 releases is in [COMPATIBILITY.md](COMPATIBILITY.md).

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/),
and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [Unreleased]

### Internal
- Factory plan records 005 and 006 remain parked.

### Added
- Cheaper Inference provider using the OpenAI-compatible Chat Completions API
- LiteLLM proxy provider (`litellm/<model>`), with the final response's cost reported from the proxy when available (#95).
- Runcrate provider using the OpenAI-compatible Chat Completions API
- Eden AI provider (`edenai/<vendor>/<model>`) using the OpenAI-compatible Chat Completions API, with `EDENAI_API_KEY`, streaming, and HTTPS custom endpoints (HTTP is restricted to localhost and loopback/private IP literals).
- Standard Compute provider using the OpenAI-compatible Chat Completions API

### Fixed
- Serialize writes to the shared stderr of a top-level Run and all its descendants (including the cleanup warning), so parallel sibling `call_agent` dispatches no longer interleave or tear diagnostics on an ordinary capture buffer. Diagnostics remain byte-identical.
- Stop `runner.Run` from writing into spare capacity of the caller's `Options.AgentsDirs` slice, which could race between concurrent runs.
- Sign Bedrock requests correctly for model IDs that contain `:` (such as `anthropic.claude-3-5-sonnet-20241022-v2:0`) by URI-encoding the SigV4 canonical path.
- Validate resolved Bedrock regions before endpoint construction, keep Nested credential-file details out of parent-facing setup errors, and send Converse tool results with the user role.
- Use the same AWS region and credential resolution for Nested Bedrock Runs as Main Runs, without an ordinary API key or base URL override.
- Omit empty tool descriptions from Bedrock Converse requests while preserving nonempty descriptions.
- Serialize Bedrock Converse static checkpoints as separate union entries, wrap tool schemas, and keep required names stable; cache eligibility remains subject to the [AWS prompt caching guide](https://docs.aws.amazon.com/bedrock/latest/userguide/prompt-caching.html).
- Resolve each Nested Run's cache choice independently and mark the complete Anthropic static prefix, including tools-only requests.
- Keep required tool-schema names in stable order for Anthropic Messages and OpenAI Chat.
- Preserve all tool-call arguments, text, finish reasons, and usage when OpenAI-compatible streaming chunks combine them (#95).
- Ignore malformed optional gateway cost metadata without breaking OpenAI-compatible streams or JSON results (#95).
- Honor the collected agent's `[retry]` settings in `axe gc`.
- Honor each sub-agent's own `[retry]` settings; sub-agent runs previously made a single attempt. A sub-agent whose request is cancelled now reports `context canceled` without the `timeout:` prefix, as Main Runs already did.
- Send OpenRouter attribution from `AXE_OPENROUTER_REFERER`, `AXE_OPENROUTER_TITLE` and `AXE_OPENROUTER_CATEGORIES` or `[providers.openrouter]` for sub-agents and `axe gc`, as `axe run` already did.
- Include the setup guidance, followed by the underlying error, in Bedrock setup failures for Main Runs (`axe run` and `pkg/runner`) and `axe gc`.
- Sub-agents now send their own `params.response_format`. Previously it was ignored for sub-agent runs.
- Sub-agents now run several tool calls from one turn concurrently, following their own `[sub_agents_config] parallel` setting (default true). Previously they always ran them one at a time.
- A sub-agent that reaches its turn limit now reports `agent exceeded maximum conversation turns (N)` in the `call_agent` result, the same wording as top-level runs. Previously it read `sub-agent exceeded maximum conversation turns (N)`.
- A sub-agent's own `[budget] max_tokens` now caps the tokens of that sub-agent and its own sub-agents, within what its parent has left, and their tokens still count toward every ancestor's budget. Previously a sub-agent's own budget was ignored.
- A sub-agent's own `timeout` now bounds its run, within the time its parent has left. Previously it was ignored.
- Each agent's `[sub_agents_config] timeout` now applies per call to its own direct sub-agents. Previously every sub-agent, at any depth, got the top-level agent's value.
- The per-call sub-agent timeout now also covers the sub-agent's setup, including connecting its MCP servers. Previously its timer started after the MCP servers connected.
- A sub-agent's own `[sub_agents_config] max_depth` now limits nesting below it, within its parent's remaining depth. Previously it was ignored.
- A negative `--max-tokens` or `Options.MaxTokens` is now rejected as a configuration error (exit 2) before any request. Previously a run with tools panicked, and a run without tools made a request and then reported the budget as exceeded.
- `call_agent` failures now report a cause-bearing result (config, runtime, ceiling, or cancelled) with matching advice and a single verbose diagnostic, and, on a budget or deadline ceiling, may include partial text after a response; cancellation never does. Previously the parent saw an unlabeled error with generic retry advice and no partial text.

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

[unreleased]: https://github.com/jrswab/axe/compare/v1.12.0...HEAD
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
