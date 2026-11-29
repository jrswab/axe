# Milestone 002: `runner.Run` is a thin adapter over `internal/agentrun`

## Context & Constraints

### Scope

This spec covers milestone 002 of [the milestone record](054_agent_run_milestones.md). Its outcome, verbatim from the record:

- `runner.run()` becomes `agentrun.Run` and `agentrun.Plan`, with `Spec` and `Outcome`.
- `runner.Run` maps the `Outcome` back to the unchanged error types and output.
- Moved tests drive `agentrun` with scripted fake providers through the 001 constructor seam.
- No user-visible behaviour change, apart from the D-AG6 documented bug fix (the run no longer writes into spare capacity of the caller's `Options.AgentsDirs`). `call_agent` still uses the old engine.
- Acceptance: no existing assertion changes, and `make apidiff` is clean.

This is a pure refactor. Apart from the D-AG6 documented bug fix, every observable result of `runner.Run` and `axe run` is the same before and after: stdout bytes, `--json` fields, returned error types and texts, exit codes, files written (memory, artifacts), requests sent to providers and MCP servers, and stderr lines that tests pin.

Out of scope (later milestones; preserve today's behaviour at these boundaries):

- **003.** `call_agent` running inside `agentrun`; deleting `tool.ExecuteCallAgent`, `ExecuteOptions` and `runConversationLoop`; writing the dispatch order and MCP error classification once (by type instead of substring); sub-agent `response_format` and parallel tools; the `GLOSSARY.md` sentence "`agentrun` is the single module behind …" (it would be false in 002, so it must not be added); the approved 003 rewrites.
- **004.** Ceilings: child budget trackers, deadline minimum, depth min rule, `ceiling` for an expired deadline, `cancelled` for an explicit cancel.
- **005.** Nested Outcome cause text on `call_agent` results.
- **006.** Artifacts and memory at every depth, including removing the process-wide `AXE_ARTIFACT_DIR` setenv (`pkg/runner/run.go:205-209`).
- Candidates 3–6 and the drift items under "Out of scope" in the milestone record.

Source code is authoritative where it disagrees with this document. No `.mem/` corpus exists, so no project memory record needs updating.

### Codebase today (verified at HEAD `58e2e3b`; no Go change since the 002 base `6baadba`)

**The main engine.** `Run` (`pkg/runner/run.go:48-50`) calls `run` (`pkg/runner/run.go:67`) with a nil constructor. `run` performs, in order:

1. working directory, agent search directories and `agent.Load`; `ToolHook` with `sub_agents` is a `ConfigError` (`pkg/runner/run.go:94-96`); `Options.MCPServers` validation and duplicate names, `Options.Tools` names, negative `MaxTurns` (`pkg/runner/run.go:98-116`);
2. effective tools (nil keeps TOML, non-nil including empty replaces it) and merged MCP list (`pkg/runner/run.go:117-121`); model and skill overrides; max turns resolution with default 50 (`pkg/runner/run.go:131-137`);
3. `provider.ParseModel` (`pkg/runner/run.go:140-143`), `config.Load` (`pkg/runner/run.go:146-149`), workdir (`pkg/runner/run.go:152-155`);
4. artifact directory resolution, creation, `AXE_ARTIFACT_DIR` setenv, tracker, and deferred cleanup or `artifacts preserved:` line — skipped on dry run (`pkg/runner/run.go:167-223`);
5. files, skill, stdin (only without pre-built messages; read failure is a `RuntimeError`) (`pkg/runner/run.go:226-258`);
6. system prompt and memory load with its warnings (`pkg/runner/run.go:261-287`);
7. pre-built message validation (`pkg/runner/run.go:291-295`) and user message resolution (`pkg/runner/run.go:297-308`);
8. timeout, effective max tokens and max depth (`pkg/runner/run.go:311-327`);
9. dry run returns `DryRunInfo` here, before any credential work (`pkg/runner/run.go:330-381`);
10. deadline context (`pkg/runner/run.go:383-384`); `provider.Open` with the `Construct` seam, config errors to `ConfigError`, construct errors to `RuntimeError{"failed to create provider"}` (`pkg/runner/run.go:387-408`);
11. request build, budget tracker, tool registry, `call_agent` injection, MCP connect/list/register with today's substring classification (`pkg/runner/run.go:411-507`);
12. stream decision via `SupportsStream` (`pkg/runner/run.go:510-513`) and verbose header (`pkg/runner/run.go:516-550`);
13. single-shot (`pkg/runner/run.go:584-617`) or the turn loop with budget checks, observer, JSON-only tool-call details, max turns `RuntimeError` (`pkg/runner/run.go:618-763`);
14. `Result` build (`pkg/runner/run.go:768-804`), output — JSON envelope or content unless already streamed (`pkg/runner/run.go:807-818`), `BudgetExceededError` after output (`pkg/runner/run.go:821-823`), memory append only on success (`pkg/runner/run.go:826-842`).

**Helpers in `pkg/runner/run.go`.** `callToolObserver` (`pkg/runner/run.go:847`), `writeReportedCacheCounts` (`pkg/runner/run.go:859`), `drainEventStream` (`pkg/runner/run.go:874`), `executeToolCalls` with 19 parameters (`pkg/runner/run.go:966`), `dispatchMCPToolCall` (`pkg/runner/run.go:1095`), `truncateOutput` (`pkg/runner/run.go:1108`), `mapProviderError` (`pkg/runner/run.go:1119`).

**Dispatch.** `executeToolCalls` builds `tool.ExecuteOptions` from the run (`pkg/runner/run.go:974-991`), runs hook decisions first (`pkg/runner/run.go:1003-1034`), then dispatches MCP → `call_agent` → registry, sequentially or in parallel (`pkg/runner/run.go:1036-1090`). `call_agent` goes to `ExecuteCallAgent` (`internal/tool/tool.go:91`) with `ExecuteOptions` (`internal/tool/tool.go:29-46`), which has no constructor seam, so nested providers are always real.

**Public adapter types.** `ConfigError`, `RuntimeError`, `BudgetExceededError` (`pkg/runner/errors.go:11-54`); `IsConfigError` (`pkg/runner/errors.go:57-59`) uses a direct type assertion rather than errors.As, so returned errors must be the concrete pointer types, unwrapped. `ToolHook` (`pkg/runner/hook.go:46`), `ToolObserver` (`pkg/runner/hook.go:69`) and `callToolHook` (`pkg/runner/hook.go:71`), whose contract is in the doc comments at `pkg/runner/hook.go:25-69`. `validateMessages` (`pkg/runner/messages.go:19`) returns `ConfigError`. `DryRunInfo` (`pkg/runner/result.go:30`) and `Result` (`pkg/runner/result.go:53`) with its custom `MarshalJSON` (`pkg/runner/result.go:117`). `Options` (`pkg/runner/options.go:16-86`).

**CLI adapter.** `axe run` builds `Options`, calls `runner.Run`, maps errors with `mapRunnerError` (`cmd/run.go:110-113`, `cmd/run.go:223-239`), and prints dry-run info itself (`cmd/run.go:115-124`). It needs no change in 002.

**Constructor seam (001, done).** `provider.Setup` has `Construct func(Resolved) (Provider, error)` (`internal/provider/open.go:29`); `Open` (`internal/provider/open.go:46`) skips it when a key or region is missing. Tests reach it today through `run(ctx, Options, construct)` at `pkg/runner/run_test.go:104`, `pkg/runner/run_test.go:165`, `pkg/runner/run_test.go:226`, `pkg/runner/credentials_option_test.go:205`, `pkg/runner/credentials_option_test.go:245`, `pkg/runner/provider_open_test.go:45`, `pkg/runner/provider_open_test.go:191`, `pkg/runner/provider_open_test.go:209`, `pkg/runner/provider_open_test.go:361`, and `pkg/runner/large_integer_args_test.go:400`. `capturingProvider` (`pkg/runner/run_test.go:49-63`) is the model for scripted fakes.

**`drainEventStream` tests.** Eleven in `pkg/runner/stream_test.go` (helpers `makeStream` (`pkg/runner/stream_test.go:21`) and `errStream` (`pkg/runner/stream_test.go:35`)) and five call sites in `pkg/runner/large_integer_args_test.go` (lines 665, 688, 990, 1372, 1390).

**Anchors.** `@anchor:provider:configuration` sits on the main path's `Open` call (`pkg/runner/run.go:387`). `TAGS.md` registers only the `provider` surface (`TAGS.md:17`).

**Concurrency.** `TestCredentialsOption_ParallelRun` (`pkg/runner/credentials_option_test.go:75`) runs `Run` concurrently. The `AXE_ARTIFACT_DIR` setenv is process-wide and stays until 006; two `cmd` tests read it during a run (`cmd/run_test.go:3239`, `cmd/run_test.go:3319`), and their rewrites are approved only for 006.

### Settled decisions (milestone record; not re-evaluated)

From **Agent Run module (t3)**:

- `internal/agentrun` exposes `Run(ctx, Spec) Outcome` and `Plan(Spec) (DryRunInfo, error)`.
- `Spec` holds the agent name and search directories; the top-level-only overrides (model, skill, workdir, tools, max turns, MCP servers, API key, base URL, stream, timeout, max tokens, artifact dir, keep artifacts); seed messages; Ceilings; the provider factory; ToolHook and ToolObserver; stderr and verbose; an optional stream writer.
- `Outcome` holds text, cause (one of `ok`, `ceiling`, `config`, `runtime`, `cancelled`), the underlying error, usage and cost, tool-call details, artifacts, and budget state.
- `runner.Run` builds the `Spec` from `Options`, keeps writing stdout or JSON, and maps the cause and error back to the unchanged error types. A budget `ceiling` writes the content first, then returns `BudgetExceededError` (exit 4). `axe run` stays an adapter over `runner.Run`.
- The module owns loading and resolution, the provider, MCP connect/merge/classification, the turn loop (sequential, parallel, hook, observer), dispatch, memory and artifacts. The 19-parameter `executeToolCalls` collapses into one run-state value.
- Dry run stays top-level only and runs before credentials. A reply with tool calls when no tools were sent counts as done (`pkg/runner/run.go:584`, the single-shot branch).

From **Standing decisions**, **Constraints**, **Rejected approaches**, **-ilities**:

- The Agent Run module is internal: no new `pkg/runner` exports, and no exported Ceilings or outcome type. GLOSSARY: the Nested Outcome is a projection, not a type in `pkg`.
- ToolHook with `sub_agents` stays a `ConfigError`.
- Gates for every milestone: `go test -race ./...`, `golangci-lint run`, `make apidiff` (no change to `pkg/runner`).
- Each setting's resolution order is preserved, with explicit and omitted values tested separately (AGENTS.md).
- An `// @anchor:` tag goes on the `agentrun` entry point in 002, following `TAGS.md`.
- 002 has no docs row in the milestone record's docs table and changes no intended behaviour. Its only CHANGELOG entry is the D-AG6 `### Fixed` line for the pre-existing `AgentsDirs` spare-capacity race that review found (COMPATIBILITY.md allows behaviour changes only as documented bug fixes).
- Rejected, settled: temporary switches that keep old nested behaviour during the engine merge; nested streaming; exported outcome types.
- Stability: concurrent `runner.Run` calls must be race-free under `go test -race`. The record pairs this with removing the setenv, which is assigned to 006; 002 must not add any new shared mutable state.
- Factory builds test-first in vertical slices.

From **Test inventory (t7)**:

- Groups: Move 118, Stay 160, Duplicate 16, Change on purpose 8. No approved rewrite is tagged 002; every approved rewrite belongs to 001 (applied), 003, 004, 005 or 006.
- **Human checkpoint.** If any assertion that pins current behaviour would have to change, Factory stops the milestone and reports it instead of rewriting.
- The runner's `newProvider` hook became the `Setup` constructor seam in 001; the constructor must still be skipped when a key or region is missing; `capturingProvider` is the model for fakes.
- `drainEventStream` must stay unit-testable wherever it lands.

### Decisions (Factory, 2026-11-29)

- **D1 — Package boundary.** `internal/agentrun` owns steps 1–13 above plus memory save on `ok`, artifact lifecycle (including the `AXE_ARTIFACT_DIR` setenv and `artifacts preserved:` line, unchanged until 006), `drainEventStream`, the turn loop, hook and observer semantics, dispatch, and all stderr diagnostics the run prints today. `pkg/runner` keeps every exported type, `Options`→`Spec` translation, `Outcome`→`Result` shaping (including `Messages` conversion, JSON-only `ToolCallDetails` with `truncateOutput`, refusal detection and `DurationMs`), stdout and JSON writing, `mapProviderError`, and error-type reconstruction. `pkg/runner` keeps `validateMessages` as a name only (D2). `agentrun` must not import `pkg/runner` (that would be an import cycle), so it has its own internal hook, observer, dry-run and error representations; `pkg/runner` converts them one to one.
- **D2 — Seed input.** "Seed messages" in the `Spec` means the prompt, the stdin source and the pre-built messages, so `agentrun` resolves the user message and reads stdin at today's step. This keeps the order of failures and side effects unchanged. Pre-built messages are validated inside `agentrun.Run` and `agentrun.Plan` at today's step (after memory load, before user-message resolution, `pkg/runner/run.go:291-295`), never earlier in the adapter. The single rule set (roles, tool-call and tool-result rules, message texts) lives in `agentrun`; `validateMessages` (`pkg/runner/messages.go:19`) delegates to it and wraps a failure into `*ConfigError` with today's `Msg`, so `pkg/runner/messages_test.go` keeps a zero diff.
- **D3 — Causes produced in 002.** `ok`; `config` for every failure that is a `ConfigError` today; `runtime` for every failure that is a `RuntimeError` today, including provider-call failures, deadline expiry, explicit cancellation, MCP connect/list failures, max turns, and `tool hook: run canceled`; `ceiling` only for token-budget exhaustion. `cancelled` is part of the closed cause set but is not produced until 004. The runner maps `runtime` and `cancelled` to `RuntimeError`.
- **D4 — Provider-call failures keep one mapping.** An `Outcome` from a failed provider call carries the unmapped provider error and marks it as a provider-call failure; `pkg/runner` applies its existing `mapProviderError`, so the `TestMapProviderError_*` tests stay unchanged and there is exactly one mapping. Other `runtime` and `config` outcomes carry today's message and wrapped error separately, so the runner rebuilds `{Msg, Err}` exactly.
- **D5 — No Ceilings value yet.** In 002 top-level limits come from the `Spec` overrides and TOML exactly as today (timeout, max tokens, max turns, `sub_agents_config.max_depth`). The Ceilings value arrives in 004; 002 adds no field that changes limits.
- **D6 — `call_agent` dispatch in 002.** The `agentrun` turn loop dispatches `call_agent` to the unchanged `tool.ExecuteCallAgent` with `ExecuteOptions` built from the run state with today's values (`pkg/runner/run.go:974-991`). The `Spec` constructor seam does not reach nested runs in 002; nested providers stay real, as today.
- **D7 — Memory save ordering.** Memory is saved inside `agentrun` on `ok`, before the runner writes stdout or JSON. The only theoretical difference is a `failed to marshal JSON output` error after a save; `Result` holds only strings, integers, booleans and finite floats (provider cost parsing rejects NaN and infinity, `internal/provider/openai.go:55-58`), so marshalling cannot fail for real runs. Artifact cleanup and MCP close likewise happen before the runner writes output; neither is observable in the output.
- **D8 — Test seam for Stay tests.** Stay tests keep a zero diff, so a package-`runner` entry with today's signature `run(ctx, Options, func(provider.Resolved) (provider.Provider, error)) (*Result, error)` remains, now as the adapter body that `Run` calls with a nil constructor; and `drainEventStream` stays callable from package-`runner` tests with today's signature while having exactly one implementation, in `agentrun`.
- **D9 — 002 move set.** 002 moves the 59 `pkg/runner` Move-group tests whose fixtures run no sub-agent (R10). The 7 `pkg/runner` Move-group tests that run a sub-agent, the 34 `cmd` and 15 `internal/tool` Move-group tests, and the 16 Duplicates stay unchanged in 002: nested runs have no fake-provider seam until 003, and the `cmd` and `internal/tool` tests keep guarding both adapters end to end while the engine moves. Their move, merge or removal is left to 003 or later.
- **D10 — Anchors.** A new `agentrun` surface: `@anchor:agentrun:entry` on `agentrun.Run` and on `agentrun.Plan`, and `@anchor:agentrun:integration` on the `pkg/runner` code that maps `Options` to `Spec` and `Outcome` to `Result` and error types. The `provider:configuration` anchor moves with the main path's `Open` call into `agentrun`, with its context naming Outcome causes instead of runner error types.

- **D11 — Real providers against the HTTP mock are allowed in moved tests.** The record says moved tests use scripted fake providers. Where a Move-set assertion reads the HTTP mock's request bodies or headers (for example the `tools` key check in `TestTools_EmptyListNoToolsKey`), a fake provider sees only `provider.Request`, not the encoded wire, so the assertion could not stay verbatim. Such a test builds the real provider through the same `Setup.Construct` seam against its existing mock server. The same applies where a Move-set test's fixtures are literal provider wire bodies and its assertions test how the real provider parses them (for example `TestRun_CacheUsageBoundaries`), because a fake would restate the expected values. Every other moved test uses a scripted fake. This keeps the acceptance rule "no existing assertion changes", which outranks the wording about fakes.
- **D12 — Required `AGENTS.md` update (standing authorization: required doc update).** `AGENTS.md:44` (execution or delegation) and `AGENTS.md:48` (artifact routing) point to `pkg/runner/run.go`. After 002 that logic lives in `internal/agentrun`. Both references must name `internal/agentrun` as the engine and keep `pkg/runner/run.go` as the public adapter. Apart from `TAGS.md`, no other doc changes.

### Blockers

None.

## Requirements

Requirement IDs are stable. "Today" means commit `6baadba`. "Adapter" means `runner.Run` (and through it `axe run`).

### R1 — `internal/agentrun` exists with `Run`, `Plan`, `Spec`, `Outcome`

- `internal/agentrun` exposes `Run(ctx, Spec) Outcome` and `Plan(Spec) (DryRunInfo, error)` where `DryRunInfo` is the package's own type.
- `Run` performs today's live run (steps 1–8 and 10–14 under "Codebase today", without the stdout/JSON write); `Plan` performs steps 1–9 and returns the dry-run information.
- `Run` never panics on a nil stderr or nil stream writer: a nil stderr means `os.Stderr`, a nil stream writer means no incremental text output and nothing else. It does not turn off the streaming transport: with `Stream` requested and `JSON` true, the run still calls `SendStream` and drains the stream without writing text, as today (`pkg/runner/run.go:558-577`).
- `agentrun` holds no package-level mutable state; everything a run needs arrives in the `Spec` or is created per call.
- **Acceptance.** `go build ./...` passes; `go list -deps ./internal/agentrun` does not include `github.com/jrswab/axe/pkg/runner`; `pkg/runner/run.go` no longer contains the turn loop, `executeToolCalls` or MCP connect code.

### R2 — `Spec` carries every `Options` input with today's explicit-versus-omitted meaning

| `Options` field | In the `Spec` | Omitted value and meaning (unchanged) |
|---|---|---|
| `AgentName`, `AgentsDirs` | agent name; extra search directories, searched first, in order | none |
| `Model`, `Skill`, `Workdir` | overrides | `""` = not overridden |
| `Prompt`, `Stdin`, `Messages` | seed input (D2) | `Prompt` blank or whitespace = absent; nil `Stdin` = process stdin; `Messages` nil or empty = absent |
| `Timeout` | timeout override | `0` = TOML, then 120 |
| `MaxTokens` | budget override | nil = TOML; non-nil (including 0) = explicit |
| `MaxTurns` | max-turns override | `0` = TOML, then 50; negative = `ConfigError` in live and dry-run modes |
| `Tools` | built-in tool list | nil = TOML list; non-nil (including empty) replaces it |
| `MCPServers` | extra MCP servers, after TOML servers | nil or empty adds none; the caller's slice and header maps are never mutated |
| `APIKey`, `BaseURL` | `Setup` overrides | `""` = env, then config |
| `Stream` | stream request, OR-ed with TOML | `false` = TOML |
| `ArtifactDir`, `KeepArtifacts` | artifact overrides | `""` / `false` |
| `ToolHook`, `ToolObserver` | internal hook and observer | nil = none |
| `Verbose`, `Stderr` | diagnostics | nil `Stderr` = `os.Stderr` |
| `Stdout` with `JSON` | stream writer = `Stdout` (nil = `os.Stdout`) only when `JSON` is false | `JSON` true = no stream writer |
| `DryRun` | selects `Plan` instead of `Run` | — |
| (test seam) | `Setup.Construct` | `runner.Run` never sets it |

- The public `ToolHook` contract (`pkg/runner/hook.go:25-69`) is kept exactly: arguments passed to the hook are a fresh copy; an error or panic denies with the fixed text `tool call denied by host policy`; an unknown or empty action is denied with that text and its content ignored; deny uses non-empty content, stub uses content as-is (including empty) with `IsError` false; hook calls are sequential, in model order, before any dispatch of that turn; observer calls are sequential, in model order, after the turn's calls finish, carry the effective action, untruncated content length, dispatch-only duration and zero-based turn, and a panic prints `Warning: tool observer panicked` and delivery continues.
- **Acceptance.** Moved tests build their own `Spec`, so they do not test this translation. New `pkg/runner` tests through `runner.Run` cover each row's explicit and omitted cases where no Stay-group or `cmd` test already pins them through `runner.Run`. Explicit and omitted values go in separate cases. They cover at least:
  - `Tools`: nil (TOML list sent), `[]string{}` (no built-ins, no `tools` key), and non-empty (replaces TOML);
  - `Messages`: nil and empty non-nil (both fall back to prompt, stdin or default);
  - `MaxTokens`: nil (TOML budget) and a pointer to 0 (unlimited despite a TOML budget);
  - `MCPServers`: nil and empty on the live path (only TOML servers connected);
  - `Stream`: false with TOML `stream = true` (streams) and true with TOML unset (streams);
  - `Timeout`: 0 (TOML, then 120) and explicit (wins over TOML).
  The evidence names, for each R2 row, the test that pins it through `runner.Run`.

### R3 — `Plan` (dry run)

- `Plan` returns information equal to today's `DryRunInfo` for every field (`pkg/runner/run.go:355-378`), and the adapter returns `Result{DryRun: true, DryRunInfo, DurationMs}` with nil error as today.
- `Plan` never resolves credentials and never calls `Construct`; it succeeds with no API key or region configured. It creates no artifact directory, connects no MCP server, reads no MCP header variables, and never calls the hook or observer.
- `Plan` still reads stdin (when no pre-built messages), loads memory and prints memory warnings, loads global config, and validates pre-built messages, at today's steps.
- `Plan` failures map to the same error type, text and wrapped error as today, in the same precedence (for example, a malformed model is `ConfigError` "invalid model" before global config is loaded).
- **Acceptance.** `TestRun_PreBuiltMessages_DryRun`, `TestMCPServers_DryRunMergedNoHeaders`, `TestToolObserverDryRunAndBudget` and the `cmd` dry-run tests pass unchanged; `TestRun_ParamsOutput` is split under R10 rule 4:
  - The `pkg/runner` copy keeps the dry-run assertions `result.DryRun`, `result.DryRunInfo != nil` and `result.DryRunInfo.Params` (`pkg/runner/run_test.go:177-182`) verbatim, through `run` with a constructor that fails the test if called.
  - The `agentrun` copy drives `agentrun.Plan` with the same failing constructor and asserts the returned `Params` equals the same expected strings.
  - Its verbose-mode `Params:` stderr assertion (`pkg/runner/run_test.go:185-186`) moves to `agentrun.Run`.

### R4 — `Outcome` and the adapter mapping

`Outcome` carries: final text; cause; underlying error (D4); input, output, cache-read and cache-write token totals; cost, model, stop reason, cache status; tool-call count and per-call details (name, arguments, untruncated output, `IsError`, turn, duration); final message history; retry attempts; artifacts (nil when the artifact system is inactive, non-nil when active, even if empty); budget max, used and exceeded; and whether text was already written to the stream writer.

The adapter maps it as follows:

| Cause | Adapter result |
|---|---|
| `ok` | `Result` with today's values; then JSON envelope (one line, `tool_call_details` as `[]` when none) when `JSON`, else the content written verbatim unless already streamed; nil error |
| `ceiling` (budget) | the same output as `ok`, then nil `Result` and `*BudgetExceededError{Used, Max}` |
| `config` | nil `Result`, `*ConfigError` with today's `Msg` and `Err` |
| `runtime`, `cancelled` | nil `Result`; provider-call failure → `mapProviderError(err)`; otherwise `*RuntimeError` with today's `Msg` and `Err` |

- `Result` fields: `Messages` only when `Options.Messages` is non-empty; `ToolCallDetails` only when `JSON` is true, with `Output` truncated by `truncateOutput` (`pkg/runner/run.go:1108-1117`); `Refused` from the final text; `Artifacts` nil when inactive, non-nil when active; `DurationMs` covers the whole call.
- Returned errors are the concrete `*ConfigError`, `*RuntimeError` or `*BudgetExceededError`, not wrapped, so `IsConfigError`, `IsRuntimeError`, `IsBudgetExceededError` (`pkg/runner/errors.go:57-72`), `ProviderCategory` and `errors.Is`/`errors.As` give today's answers, and `mapRunnerError` gives today's exit codes.
- Nothing is written to stdout on a `config` or `runtime` failure, except text already streamed before a mid-stream failure, as today.
- **Acceptance.** All Stay tests in `pkg/runner` and all `cmd` tests pass unchanged, including `TestRun_BudgetExceeded`, `TestRun_MaxTurnsExceeded`, `TestRun_JSONOutput`, `TestRun_Streaming`, the `TestMapProviderError_*` tests, `TestToolHookSubAgentConfigError`, and the `cmd` exit-code and JSON tests. New adapter tests in `pkg/runner` cover each cause-to-error row, the nil-versus-empty `Artifacts` rule, and the public hook and observer contract through `runner.Run`. Today deny and stub are exercised through `runner.Run` by `pkg/runner/run_test.go` hook tests, which move in 002. Allow is exercised by `pkg/runner/large_integer_args_test.go:270`, `pkg/runner/large_integer_args_test.go:402`, `pkg/runner/large_integer_args_test.go:556`, `pkg/runner/large_integer_args_test.go:739`, `pkg/runner/large_integer_args_test.go:872`, which stay. So the conversion needs its own adapter tests, which cover:
  - deny with content, and deny with empty content (fixed text);
  - stub with content, and stub with empty content (`IsError` false);
  - a hook error and a hook panic (both denied with the fixed text);
  - an unknown action and an empty action (denied with the fixed text, content ignored);
  - a hook that mutates its copied arguments, without changing the dispatched arguments or the history;
  - observer events carrying the effective `Action`, the untruncated `ContentLength`, the zero-based `Turn`, `CallID`, `Call.ID`/`Call.Name`/`Call.Arguments` and `IsError`.

### R5 — Provider through the 001 seam

- `agentrun` obtains the provider from `provider.Open` with the `Spec`'s model, settings, `APIKey`/`BaseURL` overrides, `[retry]`, verbose, stderr and `Construct`, at today's step (after the dry-run return and the deadline context).
- Open errors map as today: config kind → cause `config` with `Msg` equal to the Open error text and no wrapped error; construct kind → cause `runtime` with `Msg` `failed to create provider` and the Open error wrapped (`pkg/runner/run.go:400-402`). The contract guard → cause `runtime` with `Msg` `failed to create provider` and a wrapped error that reports which type Open returned instead of a retry provider (`pkg/runner/run.go:404-408`).
- `Construct` is never called when a key or region is missing or the model is malformed.
- **Acceptance.** `pkg/runner/credentials_option_test.go`, `pkg/runner/provider_open_test.go` and `pkg/runner/bedrock_parity_test.go` pass with a zero diff.

### R6 — Turn loop, streaming and `drainEventStream`

- Single-shot and turn-loop behaviour are today's: budget check before each call and before executing tools; tool calls when no tools were sent end the run; max turns gives `runtime` with `agent exceeded maximum conversation turns (N)`; token and cache totals accumulate; the `budget exceeded: used X of Y tokens` stderr line and the verbose lines are byte-identical.
- Streaming: when requested and supported, the stream is used; text goes to the stream writer only when no tools are sent. Without a stream writer (JSON), a requested and supported stream still uses `SendStream`. Otherwise, or when unsupported, the run behaves as today. A stream-capable fake and a send-only fake both work.
- `drainEventStream` has exactly one implementation, in `agentrun`, with today's behaviour, and remains unit-testable there and callable from package-`runner` tests with today's signature (D8).
- **Acceptance.** The eleven `pkg/runner/stream_test.go` tests run against the `agentrun` implementation with unchanged assertions; `pkg/runner/large_integer_args_test.go` passes with a zero diff; `TestRun_StreamDecisionThroughSupportsStream` passes unchanged.

### R7 — Dispatch, MCP, hook and observer

- Dispatch order is MCP → `call_agent` → registry, sequential when one call or `sub_agents_config.parallel = false`, otherwise parallel with results in model order (`pkg/runner/run.go:1036-1090`).
- MCP connect, list and register keep today's error classes and texts, including the substring classification (`pkg/runner/run.go:476-494`); the router closes when the run ends; MCP verbose lines are unchanged and never print header values.
- `call_agent` dispatch follows D6. Sub-agent failures stay tool results; `call_agent` result text is unchanged.
- Hook and observer follow R2. Cancellation during hook decisions gives `runtime` with `tool hook: run canceled` wrapping the context error, before any dispatch.
- **Acceptance.** `pkg/runner/bedrock_parity_test.go` (which exercises `call_agent` through `ExecuteCallAgent`), the deferred sub-agent tests listed in R10, and the moved hook, observer and MCP tests pass with unchanged assertions; `git diff 6baadba -- internal/tool` is empty.

### R8 — Memory and artifacts unchanged

- Memory loads and warns as today (always, not only with `--verbose`) and is saved only on `ok`, with the prompt, stdin text, default message, first pre-built user message, or `(pre-built message history with no user message)` as the task text (`pkg/runner/run.go:826-842`). Not saved on `config`, `runtime` or `ceiling`.
- Artifacts: resolution order `ArtifactDir` (relative to workdir), then `artifacts.dir` when enabled, then a generated directory under the XDG cache when only `enabled`, then none; `AXE_ARTIFACT_DIR` is set for the duration of the live run and unset afterwards; a generated directory is removed unless `KeepArtifacts`, which prints `artifacts preserved: <dir>`; dry run creates nothing. Sub-agents still receive the parent's artifact directory, tracker and `default_write` through `ExecuteOptions` (006 changes this).
- **Acceptance.** `TestRun_AutoGeneratedArtifactsCleanedUp`, `TestRun_KeepArtifactsPreservesDirectory` and the other `cmd` artifact and memory tests pass unchanged; moved memory tests keep their assertions.

### R9 — Concurrency

- `agentrun` adds no package-level mutable state. Concurrent runs still share process-wide inputs as today: working directory, environment (including `AXE_ARTIFACT_DIR`, unchanged until 006), XDG config and memory files. 002 neither adds to nor removes any of this.
- **Acceptance.** `go test -race ./...` passes; `go test -race -run 'TestCredentialsOption_ParallelRun' ./pkg/runner/` passes unchanged; a new `agentrun` test runs at least two `Run` calls concurrently with separate scripted fakes and shows each run's requests reach only its own fake.

### R10 — Test moves keep every assertion

**Move set (59 functions), from `pkg/runner` to `internal/agentrun`:**

- `pkg/runner/run_test.go` (35): `TestRun_ReasoningEffort`, `TestRun_ParamsOutput`, `TestRun_TemperaturePresence`, `TestRun_CacheUsageBoundaries`, `TestRun_SingleShot_CacheTokens`, `TestRun_ConversationLoop_CacheTokensAccumulate`, `TestRun_ConversationLoop_OneToolCall`, `TestRun_ParallelToolExecution`, `TestRun_SequentialToolExecution`, `TestRun_PreBuiltMessages_Streaming`, `TestRun_PreBuiltMessages_SingleShot`, `TestRun_PreBuiltMessages_ToolLoop`, `TestRun_PreBuiltMessages_EmptySlice_FallsBackToPrompt`, `TestRun_MaxTurnsConfigured`, `TestRun_BudgetTracking`, `TestRun_MemoryAppend`, `TestRun_PreBuiltMessages_MemoryAppend`, `TestRun_PreBuiltMessages_MemoryAppend_NoUserMessage`, `TestToolHookNilHookUnchanged`, `TestToolHookDenyWriteFile`, `TestToolHookArgumentsAsParsed`, `TestToolHookUnknownAction`, `TestToolHookErrorDenies`, `TestToolHookPanicDenies`, `TestToolHookParallelTurn`, `TestToolHookCancelDuringDecision`, `TestToolObserverOrderAndArguments`, `TestToolObserverFullContentLength`, `TestToolObserverNilUnchanged`, `TestToolObserverActionDecisions`, `TestToolObserverPanicLine`, `TestToolObserverNilHookAllow`, `TestToolObserverCancelDuringDecision`, `TestToolObserverDispatchCancel`, `TestToolObserverDispatchError`.
- `pkg/runner/stream_test.go` (11): every test in the file. The file keeps only the helpers that remaining `pkg/runner` tests use (`nopCloser`, `makeStream`), byte-identical, and no `Test` function; `errStream`, whose only caller moves, is deleted (it lives on in `internal/agentrun`).
- `pkg/runner/hook_mcp_test.go` (3): `TestToolHookMCPDeny`, `TestToolHookMCPStub`, `TestToolHookMCPAllow`. No remaining `pkg/runner` test uses its helpers, so the file is deleted, unless rule 4 splits one of its tests. In that case only the split functions and the helpers they use remain.
- `pkg/runner/mcp_servers_test.go` (6): `TestMCPServers_OptionsOnlyToolsInRequest`, `TestMCPServers_MergedDistinctNames`, `TestMCPServers_InvalidServerNoConnect`, `TestMCPServers_HeaderExpandedOnWire`, `TestMCPServers_EmptySliceUnchanged`, `TestMCPServers_VerboseNoHeaders`.
- `pkg/runner/tools_option_test.go` (4): `TestTools_OptionReplacesTOMLList`, `TestTools_EmptyListNoToolsKey`, `TestTools_NilUsesTOMLList`, `TestTools_MCPShadowingFollowsEffectiveList`.

**Not moved in 002, byte-identical (D9):** `TestRun_SubAgent`, `TestRun_IndependentCacheChoices`, `TestToolObserverSubAgentNoHook`, `TestMCPServers_SubAgentNotInherited`, `TestTools_SubAgentNotInherited`, `TestMaxTurnsOption_SubAgentNotInherited`, `TestRun_VerboseCacheCounts`; the three `TestParseModel_*` tests (inventoried for `internal/provider`, not `agentrun`); every Stay-group test; every test in `cmd/` and `internal/tool/`.

**Rules for a moved test:**

1. It keeps its name, its table rows and subtest names, its fixture inputs (agent TOML, config, env, prompts, scripted responses) and every expected value and comparison.
2. Its entry call becomes `agentrun.Run` or `agentrun.Plan` with the `Spec` built per R2. Its LLM is a scripted fake provider through `Setup.Construct`, unless any assertion reads the HTTP mock's request bodies or headers; then `Construct` builds the real provider against the same mock server, so those assertions stay verbatim.
3. Only these observed-value rewrites are allowed: a `Result` field that `Outcome` carries one to one (content, model, tokens, cache counts, cost, stop reason, cache status, tool-call count, retry attempts, budget, artifacts) is read from the `Outcome`; `err == nil` becomes cause `ok`; `mock.RequestCount()` becomes the fake's recorded request count; public hook and observer values become the internal ones with identical action strings (`allow`, `deny`, `stub`) and field values.
4. Assertions on adapter-owned facts are not moved: stdout and JSON bytes, `pkg/runner` error types and their `Error()` text, `Result.ToolCallDetails`, `Result.Messages`, `Result.Refused`, `Result.DurationMs`, and `Result.DryRun`/`DryRunInfo` shape. When a Move-set test contains one, the test is split: a `pkg/runner` test of the same name keeps the original fixture and those assertions verbatim, and the `agentrun` copy holds the rest. Every original assertion therefore exists at least once after the move.
5. Assertions may be added; none may be weakened, deleted without a surviving copy, or have its expected value changed. No approved rewrite applies in 002.
6. Test helpers that remaining `pkg/runner` tests use (`setupTestEnv`, `newMockStdoutStderr`, `capturingProvider`, `makeStream`) stay available there; copies in `agentrun` tests are allowed.

**Acceptance.**

- Every test function name present in `pkg/runner` at `6baadba` still exists in `pkg/runner` or `internal/agentrun`. This prints nothing:

  ```sh
  comm -23 \
    <(git grep -h -o -E '^func Test[A-Za-z0-9_]+' 6baadba -- 'pkg/runner/*_test.go' | sort -u) \
    <(git grep -h -o -E '^func Test[A-Za-z0-9_]+' -- 'pkg/runner/*_test.go' 'internal/agentrun/*_test.go' | sort -u)
  ```

- These print nothing: `git diff 6baadba -- cmd internal/tool` and `git diff 6baadba -- pkg/runner/bedrock_parity_test.go pkg/runner/comparability_test.go pkg/runner/credentials_option_test.go pkg/runner/errors_test.go pkg/runner/large_integer_args_test.go pkg/runner/max_turns_option_test.go pkg/runner/messages_test.go pkg/runner/provider_open_test.go pkg/runner/result_test.go pkg/runner/truncate_test.go pkg/runner/verbose_cache_test.go`.
- `pkg/runner/stream_test.go` and `pkg/runner/hook_mcp_test.go` follow the diff rules stated in the move set above. In `pkg/runner/run_test.go`, `pkg/runner/mcp_servers_test.go` and `pkg/runner/tools_option_test.go`, `git diff 6baadba` shows only the removal of whole Move-set functions (or their trimming under rule 4) and helpers no longer used; Stay and deferred functions are byte-identical.
- The milestone checkpoint records an assertion ledger: for each moved or split function, where each original assertion now lives.

### R11 — Public API and compatibility

- No exported identifier is added to, removed from or changed in `pkg/runner`; no new TOML key, CLI flag, `--json` field or exit code.
- **Acceptance.** `make apidiff` passes. A full apidiff of `pkg/runner` from `6baadba` to the result prints nothing (additions included):

  ```sh
  tmp=$(mktemp -d) && git archive 6baadba | tar -x -C "$tmp" \
    && (cd "$tmp" && go run golang.org/x/exp/cmd/apidiff@v0.0.0-20261106192419-47ce03d25ef0 -w "$tmp/old.export" github.com/jrswab/axe/pkg/runner) \
    && go run golang.org/x/exp/cmd/apidiff@v0.0.0-20261106192419-47ce03d25ef0 "$tmp/old.export" github.com/jrswab/axe/pkg/runner; rm -rf "$tmp"
  ```

### R12 — Anchors and registry

- `agentrun.Run` and `agentrun.Plan` each carry `// @anchor:agentrun:entry <one-line purpose>`; the `pkg/runner` mapping code carries `// @anchor:agentrun:integration <one-line purpose>` (D10).
- The `provider:configuration` anchor that sits at `pkg/runner/run.go:387` today moves with the `Open` call into `agentrun` and its context names Outcome causes; no anchor remains on code that no longer exists.
- `TAGS.md` registers the `agentrun` surface with a one-line meaning and the lookup `@anchor:agentrun:`; the `provider` entry still matches its anchors.
- **Acceptance.** The `TAGS.md` discovery command lists the three `agentrun` anchors and the moved `provider:configuration` anchor, and every registry entry matches at least one anchor.

### R13 — Gates

- `go test -race ./...`, `golangci-lint run`, `make apidiff`, and `.agents/scripts/ci-check integrity`, `vet` and `build` pass. Any gate not run is reported with the reason.
- CHANGELOG gains only the D-AG6 `### Fixed` line (`AgentsDirs` spare-capacity race). Other docs change only in `TAGS.md` (R12) and the two `AGENTS.md` references (D12): `AGENTS.md:44` and `AGENTS.md:48` name `internal/agentrun` for execution and artifact routing, and keep `pkg/runner/run.go` as the public adapter. `GLOSSARY.md` is unchanged.

### Edge cases

| Case | Required behaviour |
|---|---|
| Dry run with no API key or region configured | Succeeds; `Construct` never called; no artifact directory, MCP connection or hook call. |
| Dry run with malformed model, unknown agent, negative `MaxTurns`, invalid pre-built messages | Today's `ConfigError`, text and precedence. |
| Unreadable stdin, no pre-built messages | `RuntimeError` "failed to read stdin", in live and dry-run modes. |
| Stream requested, no tools, not JSON | Text written incrementally to stdout once; not written again. |
| Stream requested with JSON | No incremental output; one JSON line. |
| Stream requested with tools | No incremental output; content written after the run. |
| Stream requested, provider lacks streaming | Falls back to `Send`; verbose labels as today. |
| Mid-stream error | Already streamed text stays on stdout; provider error mapped by `mapProviderError`. |
| Budget exceeded after single shot or during the loop | Stderr budget line; content or JSON (with `budget_exceeded` true) written; `BudgetExceededError` (exit 4); no memory saved; tools of that turn not executed. |
| `MaxTokens` explicit 0 versus nil | Explicit 0 is unlimited even if TOML sets a budget; nil uses TOML. |
| Max turns reached with pending tool calls | `RuntimeError` `agent exceeded maximum conversation turns (N)`; nothing on stdout. |
| Reply with tool calls when no tools were sent | Treated as done (single-shot path). |
| Provider error (auth, rate limit, timeout, overloaded, server, bad request, other) | Today's `mapProviderError` text; exit 3 for the five categories, 1 otherwise. |
| Deadline expiry or parent context cancelled during a call | Today's error (cause `runtime` in 002). |
| Context cancelled during hook decisions | `RuntimeError` `tool hook: run canceled`; no dispatch. |
| Hook error, panic, unknown or empty action | Denied with the fixed text; observer sees `deny`; covered at both `agentrun` (moved tests) and the adapter (R4 tests). |
| Hook mutates its argument map | Dispatched arguments and history unchanged. |
| Observer panic | `Warning: tool observer panicked` on stderr; run continues. |
| ToolHook with `sub_agents` | `ConfigError` before any request. |
| MCP unset header env or unsupported transport | `ConfigError` "failed to connect MCP server". |
| MCP other connect failure or list failure | `RuntimeError`. |
| MCP tool name conflicts with a built-in | Built-in wins; verbose skip line; `Tools` removal stops shadowing. |
| `Tools` nil versus empty | Nil uses TOML; empty sends no built-ins (no `tools` key when nothing else is offered); pinned through `runner.Run` by R2 tests. |
| Pre-built messages: empty slice | Falls back to prompt/stdin/default. |
| Pre-built messages with no user message, memory enabled | Memory task text is the placeholder. |
| Artifacts inactive versus active with no files | `Result.Artifacts` nil versus empty non-nil; JSON omits both. |
| Generated artifact directory, with and without `KeepArtifacts` | Removed, or kept with `artifacts preserved:` line. |
| `call_agent` in a turn, parallel and sequential | Dispatched to `ExecuteCallAgent` with today's options; result text unchanged. |
| Nil `Stdout`, `Stderr`, `Stdin` | `os.Stdout`, `os.Stderr`, process stdin. |
| Concurrent runs | Race-free; no cross-run requests. |

### Vertical slices and parallel work

1. **S1 — `Spec`, resolution and `Plan` (R1, R2, R3).** Enabling: S2 and S3 need the `Spec` and the shared resolution steps. Test-first through `agentrun.Plan` and the adapter's dry-run path; the moved `TestRun_ParamsOutput` dry-run cases come here.
2. **S2 — `Run`, `Outcome` and the adapter (R4–R9).** Needs S1. Includes the provider via `Open`, turn loop, `drainEventStream`, dispatch with `call_agent` through the old engine, memory and artifacts, and the runner mapping. The new adapter tests in R4 and the concurrency test in R9 come here.
3. **S3 — Test moves (R10).** Needs S2. The file groups (`stream_test.go`; `run_test.go` request shaping, cache and loop; hook and observer; `hook_mcp_test.go`; `mcp_servers_test.go`; `tools_option_test.go`) are independent and can run in parallel. `stream_test.go` can move as soon as `drainEventStream` lands in `agentrun`.
4. **S4 — Anchors and `TAGS.md` (R12).** Can be done alongside S3.

R11 and R13 apply to every slice and are checked on the integrated milestone.
