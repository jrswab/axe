# Milestone 001: Every path builds providers through one `provider.Open`

## Context & Constraints

### Scope

This spec covers milestone 001 of [the milestone record](054_agent_run_milestones.md). Its outcome: the main run (`runner.Run`, and so `axe run`), the nested run (`call_agent`), and `axe gc` each obtain a fully set-up provider from one `provider.Open` in `internal/provider`. `gc` gains `[retry]`; `gc` and sub-agents gain OpenRouter attribution; sub-agents honour their own `[retry]` (P-B2, resolved 2026-11-29). The main path gains the Bedrock setup diagnostic and keeps the underlying detail. Missing key and missing region messages come from one source. Exit codes do not change.

Out of scope for 001 (later milestones; preserve today's behaviour at these boundaries):

- The nested run keeps its current engine (`tool.ExecuteCallAgent`, `runConversationLoop`) and its current result text and `errorResult` wording (`internal/tool/tool.go:500-509`). The t5 `(cause: …)` text and advice belong to milestone 005 and must not be introduced here. In this milestone, "`call_agent` cause config/runtime" means only that the nested path can tell the two error kinds apart by type; the visible text stays as it is today.
- `internal/agentrun`, Ceilings, artifact and memory changes (milestones 002–006).
- Candidates 3–6 and the drift items listed under "Out of scope" in the milestone record (wire codecs, tool environment, effective-config step, `EventStream.Collect`, `write_file` MkdirAll, OpenCode `ToolCalls[0]`, Ollama status mapping, `--stream=false`, bare assertions in `pkg/runner/errors.go`).

Source code is authoritative where it disagrees with this document. No `.mem/` corpus exists (milestone record, Provenance), so no project memory record needs updating.

### Codebase today (verified at HEAD `40a236a`)

**Three construction copies.**

| Path | Location | Today |
|---|---|---|
| Main | `pkg/runner/run.go:384-428` | `Options.APIKey`/`BaseURL` override env/config when non-empty; Bedrock region check gives `ConfigError`; key check gives `ConfigError`; OpenRouter is built with `provider.NewOpenRouterProvider` and attribution (`pkg/runner/run.go:410-411`), bypassing the `newProvider` seam; other providers go through `newProvider`; any construction error becomes `RuntimeError{Msg: "failed to create provider"}` (`pkg/runner/run.go:415-416`); the result is always wrapped in `provider.NewRetry` from the agent's `[retry]` (`pkg/runner/run.go:419-428`). |
| Nested | `internal/tool/tool.go:218-248` | nil `GlobalConfig` becomes an empty config (`internal/tool/tool.go:219-222`); env then config only; `provider.New` (no attribution); Bedrock construction errors pass through `provider.BedrockSetupDiagnostic` (`internal/tool/tool.go:244-246`); no retry wrapper. |
| gc | `cmd/gc.go:124-152` | env then config; missing region and missing key exit 2 (`cmd/gc.go:136-146`); construction error exit 1 (`cmd/gc.go:149-152`); no retry, no attribution; `Send` errors mapped by the `cmd/run.go` `mapProviderError` copy (`cmd/gc.go:166-169`). |

**Three hand-kept provider lists.** `supportedProviders` (`internal/provider/registry.go:5-21`), the `New` switch (`internal/provider/registry.go:30-107`), and `knownAPIKeyEnvVars` (`internal/config/config.go:58-73`). `config.APIKeyEnvVar` falls back to `<UPPER(name)>_API_KEY` for names not in the map (`internal/config/config.go:78-83`); ollama and bedrock have no entry and so resolve to the fallback. Some canonical names differ from the fallback, for example `cheaperinference` → `CHEAPER_INFERENCE_API_KEY` and `google` → `GEMINI_API_KEY`.

**Unsupported-provider message.** `internal/provider/registry.go:105` lists providers as `anthropic, atlascloud, cheaperinference, litellm, openai, ollama, opencode, google, minimax, bedrock, openrouter, runcrate, edenai, standardcompute`. This order is pinned by `cmd/run_test.go:145`; `internal/provider/registry_test.go:207`. Note the switch places `edenai` before `runcrate` (`internal/provider/registry.go:95-99`) while the message places `runcrate` first; the message order is the one that must be preserved.

**Duplicate helpers.** `parseModel` exists three times with identical rules and text: `cmd/run.go:243`, `pkg/runner/run.go:1147`, `internal/tool/tool.go:512`. `mapProviderError` exists at `cmd/run.go:263` (exit-code form; its only caller is the gc command at `cmd/gc.go:168`, which also calls `parseModel` at `cmd/gc.go:119`) and `pkg/runner/run.go:1163` (runner error-type form, unit-tested at `pkg/runner/run_test.go:1777-1812`). `parseModel` is unit-tested in the runner at `pkg/runner/run_test.go:1739-1773`.

**Stream assertions.** `pkg/runner/run.go:580`, `pkg/runner/run.go:658`, `pkg/runner/run.go:684` assert `provider.StreamProvider` on the retry wrapper, which always implements it, so they always pass. The real capability decision is already `retryProv.SupportsStream()` at `pkg/runner/run.go:531` (`internal/provider/retry.go:115-119`).

**Retry decorator.** `max_retries <= 0` passes straight through (`internal/provider/retry.go:51-54`). On a retriable error with a cancelled context, it returns `ctxCancelErr(ctx)` (`internal/provider/retry.go:66-68`), which is a plain `context.Canceled` unless the deadline expired (`internal/provider/retry.go:104-113`). `RetryProvider.Attempts()` feeds the top-level `retry_attempts` JSON field (`pkg/runner/run.go:810`).

**Bedrock diagnostic.** `provider.BedrockSetupDiagnostic` (`internal/provider/awscreds.go:28-40`) returns path-free guidance; the underlying credentials error can include the credentials file path (`internal/provider/awscreds.go:76-79`).

**Exit codes** (`cmd/run.go:224-240`): `ConfigError` → 2; `BudgetExceededError` → 4; provider error in category auth, rate limit, timeout, overloaded or server → 3; anything else → 1. `gc`: argument errors 1, agent load 2, malformed model 1 (`cmd/gc.go:119-122`), config load 2, missing region/key 2, construction 1, `Send` errors 3 or 1.

**Constructor seam.** `run(ctx, opts, newProvider func(name, key, baseURL string))` (`pkg/runner/run.go:65`); `Run` passes `provider.New` (`pkg/runner/run.go:48-50`). Seam users: `pkg/runner/run_test.go:97`, `pkg/runner/run_test.go:158`, `pkg/runner/run_test.go:222`, `pkg/runner/credentials_option_test.go:199`, `pkg/runner/credentials_option_test.go:236`, `pkg/runner/large_integer_args_test.go:400-412`. `capturingProvider` in `pkg/runner/run_test.go` is the model for scripted fakes.

**Existing anchors in scope.** `@anchor:provider:entry` on `New` (`internal/provider/registry.go:29-30`); `@anchor:provider:configuration` on `knownAPIKeyEnvVars` (`internal/config/config.go:59-60`) and on the nested construction block (`internal/tool/tool.go:225`); `@anchor:provider:policy` on `BedrockSetupDiagnostic` (`internal/provider/awscreds.go:29-30`). `TAGS.md` registers the `provider` surface.

### Settled decisions (milestone record; not re-evaluated)

From **Provider construction (t1, amended)**:

- **Interface.** `provider.Open(Setup) (Provider, modelName string, err error)` in `internal/provider`. `Setup` holds: the `provider/model` string; a `Settings` interface with APIKey, BaseURL, Region, Referer, Title and Categories lookups, which `*config.GlobalConfig` already satisfies, so `internal/provider` does not import `internal/config`; the explicit `APIKey` and `BaseURL` overrides; the agent's `RetryConfig`, plus verbose and stderr; an optional constructor func that is the test seam and sits below credential resolution.
- **Descriptor table.** One table replaces `supportedProviders`, the `New` switch and `knownAPIKeyEnvVars`. Each row holds the name, the API-key env var, the auth kind (key; none for ollama; region for bedrock), and a constructor that receives the attribution settings. The table keeps today's order so the `unsupported provider` message is identical. `config.APIKeyEnvVar` keeps the `<NAME>_API_KEY` fallback. `provider.New` stays as a thin wrapper.
- **Retry and streaming.** Retry always wraps the provider; `max_retries = 0` stays a pass-through, so the default is unchanged. Stream capability is read through `SupportsStream()`; the always-true assertions are deleted.
- **Errors.** Two kinds. *Config*: malformed model, missing key, missing region. *Construct*: unknown provider (kept at exit 1, as COMPATIBILITY requires) or constructor failure. Caller mapping:

  | Caller | config | construct |
  |---|---|---|
  | runner | `ConfigError` | `RuntimeError` |
  | `gc` | exit 2 | exit 1 |
  | `call_agent` | cause `config` | cause `runtime` |

  (See D-B1 for the `gc` malformed-model row.)
- **Bedrock diagnostic.** Applies on every path. Amended 2026-11-29: on the main path the diagnostic is followed by the underlying error, including the credentials file path; nested results stay path-free because that text goes to an LLM.
- **Duplicates.** One `provider.ParseModel`. The `cmd/run.go` copies of `parseModel` and `mapProviderError` are deleted. The runner keeps its own `mapProviderError`. `gc` keeps its own exit mapping.

From **Precedence inventory (t2)**, preserved exactly:

| Setting | Main | Nested | gc |
|---|---|---|---|
| API key | `Options.APIKey` if non-empty, then env, then config, then `""` | env, then config; does not inherit `Options` (`pkg/runner/options.go:69-73`) | env, then config |
| Base URL | `Options.BaseURL` if non-empty, then `AXE_<P>_BASE_URL`, then config, then `""` | env, then config | env, then config |

- Bedrock region: `AWS_REGION`, then `AWS_DEFAULT_REGION`, then `AXE_<P>_REGION`, then config, then `""` (`internal/config/config.go:123-146`). No override.
- Bedrock ignores the `Options.APIKey` and `BaseURL` overrides (`pkg/runner/options.go:72`, `pkg/runner/options.go:79`).
- OpenRouter referer, title and categories: env, then config (`internal/config/config.go:148-191`).
- A nil `GlobalConfig` on the nested path becomes an empty config, so only env vars apply.
- Steps with no test today, which 001 must add: `gc` beyond its env key and base URL; nested config fallback, missing key, and ollama; title and categories env-over-config; the main path's OpenRouter wiring.

From **Standing decisions**, **Constraints**, **Rejected approaches**:

- Every behaviour change is a documented bug fix with a CHANGELOG entry and no new opt-in key.
- No new `pkg/runner` exports; `make apidiff` must report no change to `pkg/runner`.
- ToolHook with `sub_agents` stays a `ConfigError` (`pkg/runner/run.go:92-94`).
- Candidate 2 lands first; its constructor seam is how later fake-provider tests plug in.
- Rejected, settled: an unknown provider as a config error (exit 2); changing the retry default; a `runner.Options` region override; exported Ceilings or outcome types; temporary switches preserving old nested behaviour.
- Each setting's resolution order is preserved, with tests that cover explicit values separately from omitted ones (AGENTS.md).
- Anchor tag on `provider.Open` following `TAGS.md`.
- Docs for 001: provider docs and the CHANGELOG, under bug fixes.
- Gates: `go test -race ./...`, `golangci-lint run`, `make apidiff`.
- Factory builds test-first in vertical slices.

From **Test inventory (t7)**:

- **Human checkpoint (Jaron, 2026-11-29).** Only the rewrites tagged 001 are approved for this milestone:

  | Site | Test | Old fact → new fact |
  |---|---|---|
  | `pkg/runner/bedrock_parity_test.go:911-913` | `TestBedrock_AWSRunParity/failure_boundaries/nested/*` | Old: a nested run makes exactly 1 attempt. New: nested attempts equal `mainAttempts`, because nested runs honour `[retry]`. |
  | `pkg/runner/credentials_option_test.go:221`, `pkg/runner/large_integer_args_test.go:408` | Bedrock seam tests | Old: the seam receives the region in the key slot. New: the same fact (resolved region `us-west-2` / `us-east-1`, empty base URL, overrides ignored) is expressed for the region auth kind. Seam only; behaviour unchanged. |

- `pkg/runner/bedrock_parity_test.go:458`, `pkg/runner/bedrock_parity_test.go:489` (`setup/main/missing_file`) need no rewrite: the main error keeps the path and `errors.Is(os.ErrNotExist)` still holds.
- The seam must still be skipped when a key or region is missing (`pkg/runner/credentials_option_test.go:236-238`).
- `cmd/gc_test.go` and the provider-specific `cmd/run_*_test.go` files were not inventoried; 001 checks them (done for this spec, see below).
- **If any other assertion that pins current behaviour would have to change, Factory must stop the milestone and report it instead of rewriting.**

### Test files checked for this spec

- `cmd/gc_test.go`: pins exit 2 for a missing agent (`cmd/gc_test.go:175`), exit 3 for an LLM error (`cmd/gc_test.go:428`), exit 1 for `--all` partial failure (`cmd/gc_test.go:940`), and the `--model` override (`cmd/gc_test.go:442-497`). No test covers `gc` malformed model, missing key, missing region, unknown provider, retry or attribution.
- `cmd/run_cheaperinference_integration_test.go:136-170`: pins exit 2 and the `CHEAPER_INFERENCE_API_KEY` hint for a missing key; the descriptor row must keep that env var.
- `cmd/run_litellm_test.go`, `cmd/run_runcrate_test.go`, `cmd/run_edenai_integration_test.go`, `cmd/run_standardcompute_integration_test.go`, `cmd/run_stream_test.go`, `cmd/run_mcp_integration_test.go`: main-path success and streaming tests; none depends on nested retry, attribution or construction text. They must pass unchanged.
- `cmd/run_integration_test.go:1967-2010` (`TestIntegration_RetrySuccess_After429`) pins top-level `retry_attempts`; it must pass unchanged.
- `internal/config/config_test.go:242-331` pins `APIKeyEnvVar` canonical names and the unknown-provider fallback; it must pass unchanged.
- `internal/provider/registry_test.go` pins `New` behaviour (including `API key is required` at `internal/provider/registry_test.go:229-247`, the empty and mixed-case names at `internal/provider/registry_test.go:212-227`) and `Supported` (`internal/provider/registry_test.go:249-265`); it must pass unchanged.

### Research claims checked against current code

All cited paths exist and the claims hold, with small line drift recorded above (the `supportedProviders` map is at `internal/provider/registry.go:5-21`; the Options inheritance note is at `pkg/runner/options.go:69-80`). Two findings conflict with the decided outcome and are resolved as D-B1 and parked as P-B2 below; one gap is decided as D-B3.

### Decisions and parked items (Factory, 2026-11-29)

- **D-B1 — `gc` malformed model keeps exit 1 (decided).** The t1 mapping says `gc` maps config errors to exit 2, but today `gc` exits 1 for a malformed model (`cmd/gc.go:119-122`). COMPATIBILITY ("existing exit codes are not … changed") and the milestone outcome "Exit codes are unchanged" are the stricter instruction, so R10 keeps exit 1 for a malformed model; missing key and missing region stay exit 2.
- **D-B3 — `gc` uses the main-path Bedrock diagnostic form (decided).** The 2026-11-29 amendment keeps nested results path-free only because that text goes to an LLM. `gc` writes to the user, as the main path does, and today's `gc` error already includes the underlying error, so `gc` uses the main-path form (diagnostic plus underlying error).
- **P-B2 — nested `[retry]` (resolved 2026-11-29).** Jaron approved the nested `cancellation_after_request` text `… failed - context canceled. …`; nested runs now honour `[retry]` and the 911-913 rewrite is applied. Original record: The parity fixture gives every failure row `max_retries = 2` (`pkg/runner/bedrock_parity_test.go:889`). Bedrock reports a cancelled request as a timeout `ProviderError` (`internal/provider/bedrock.go:347-348`), which is retriable, so once nested runs honour `[retry]` the decorator returns `ctxCancelErr` (`internal/provider/retry.go:62-68`), plain `context.Canceled`. The nested result would then read `… failed - context canceled. …` instead of `… failed - timeout: context canceled. …`, which `pkg/runner/bedrock_parity_test.go:925-929` asserts for the row at `pkg/runner/bedrock_parity_test.go:858`. That row's only approved rewrite is tagged 005, and the milestone record says Factory must stop rather than rewrite an unapproved assertion. Until a human decides, the nested path calls `Open` with a zero `RetryConfig` (pass-through, today's single attempt), the approved `bedrock_parity_test.go:911-913` rewrite is not applied, and milestone 001 stays unchecked. Everything else in this spec is built.

## Requirements

Requirements use stable IDs. "All three paths" means main (`runner.Run` / `axe run`), nested (`call_agent`), and `gc`.

### R1 — The descriptor table is the only provider list

- One descriptor table in `internal/provider` is the only place a provider name, its API-key env var, its auth kind and its constructor are listed. `supportedProviders`, the `New` switch's per-provider cases and `knownAPIKeyEnvVars` no longer exist as separate lists.
- The unsupported-provider error text is byte-identical to today's, including the name order in the message (`internal/provider/registry.go:105`). The message's name list is generated from the table, and the table uses the message's order (runcrate before edenai), so no hand-written name list remains. `cmd/run_test.go:145`; `internal/provider/registry_test.go:207` pass unchanged.
- `provider.Supported`, `provider.New` and `config.APIKeyEnvVar` keep their current results for every input, including unknown, empty and mixed-case names and the `<UPPER(name)>_API_KEY` fallback for names without a canonical entry (ollama, bedrock, unknown). The existing tests for them pass unchanged.
- Auth kinds: key for every provider except ollama (none) and bedrock (region).
- **Acceptance.** A repository search finds provider names enumerated only in the descriptor table (tests and docs excepted). A table-driven test proves every row's env var equals today's canonical name and that `Supported` is true exactly for the table's names.

### R2 — One `provider.ParseModel`

- `provider.ParseModel` is the only model-string parser. Its rules and error text equal today's: split at the first `/`; no `/` → `invalid model format %q: expected provider/model-name`; empty provider → `… empty provider`; empty model name → `… empty model name`; the model name may contain further `/` (for example `edenai/<vendor>/<model>`).
- The copies at `cmd/run.go:243`, `pkg/runner/run.go:1147`, `internal/tool/tool.go:512` are deleted; the runner tests at `pkg/runner/run_test.go:1739-1773` keep their assertions against the shared parser's behaviour.
- The point at which each path reports a malformed model, relative to its other validation, is unchanged: main reports `ConfigError` "invalid model" before loading global config and before dry-run returns; nested reports it before workdir, files and skill resolution, with today's `invalid model for agent %q: …` wording; `gc` reports it after printing the entry count.
- **Acceptance.** Table-driven tests for `ParseModel` cover each rule, including empty string, `/`, `a/`, `/b`, and a multi-slash model. Path tests show malformed model behaviour above unchanged, including main with `DryRun`.

### R3 — `provider.Open(Setup)` resolves credentials and builds the provider

- `provider.Open(Setup) (Provider, modelName string, err error)` exists in `internal/provider` with the `Setup` contents decided in t1, and `internal/provider` does not import `internal/config`.
- Resolution follows the precedence table above exactly, per path:
  - An explicit non-empty `APIKey` / `BaseURL` override wins over env and config; an empty override is "omitted" and does not mask env or config. Tests cover explicit and omitted separately.
  - Only the main path supplies overrides; nested and `gc` supply none.
  - Bedrock uses the resolved region and ignores both overrides and any ordinary API key or base URL, from env or config.
  - Ollama needs no key; a resolved key, if any, is ignored by its constructor; its base URL override and env/config base URL still apply.
  - OpenRouter receives referer, title and categories resolved env-over-config, on all three paths.
  - Settings that are absent behave as an empty config: a nil `*config.GlobalConfig` on the nested path yields env-only resolution and does not panic.
- The optional constructor seam receives the already-resolved values for every provider, including openrouter and bedrock, and is never called when a required key or region is missing or the model is malformed. When the seam is omitted, the descriptor constructor is used.
- **Acceptance.** Table-driven `internal/provider` tests with a fake `Settings` and a recording seam cover each precedence step for key, base URL, region and the three attribution values, including empty values at each step and the nil-settings case.

### R4 — Two error kinds with one set of messages

- `Open` errors are one of two kinds, distinguishable by type without inspecting message text:
  - *config*: malformed model, missing key (key auth kind only), missing region (region auth kind only);
  - *construct*: unknown provider, or the constructor returned an error.
- Message text, identical on all three paths because it has one source:
  - missing key: `API key for provider %q is not configured (set <ENV_VAR> or add to config.toml)`, with the descriptor's env var;
  - missing region: `region for provider %q is not configured (set AWS_REGION or add to config.toml)`;
  - unknown provider: today's unsupported-provider text (R1).
- An unknown provider is reported as unknown even when no key is configured (no missing-key error for names outside the table), on every path.
- A Bedrock region that resolves but is invalid stays a construct error (`internal/provider/bedrock.go:45`).
- **Acceptance.** `internal/provider` tests assert the kind and exact text for each case. Each path has a test showing the same missing-key and missing-region text.

### R5 — Retry always wraps

- `Open` always returns a retry-wrapped provider built from the calling agent's own `[retry]` settings, with the caller's verbose flag and stderr.
- `max_retries = 0` (including an omitted `[retry]`) is a pass-through: exactly one `Send` per request, no delay, unchanged error.
- `gc` uses the `[retry]` of the agent being collected. Nested runs pass the sub-agent's own `[retry]` (P-B2 resolved); a parent's `[retry]` never reaches a sub-agent.
- Top-level `retry_attempts` in `--json` and `Result` counts only the top-level provider's retries; sub-agent retries never appear in it.
- A nil stderr with verbose enabled does not panic.
- **Acceptance.** An `internal/provider` test calls `Open` with verbose true, nil stderr and `max_retries > 0`, forces a retry, and does not panic. Nested retry is pinned by `TestBedrock_AWSRunParity/failure_boundaries/nested/*` (attempts equal the main path's) and by `TestExecuteCallAgent_NestedRetry` (`[retry]` omitted and `max_retries = 0` make one attempt; `max_retries = 1` retries a 429 once). Tests show retries for `gc` with `max_retries > 0` and a single attempt with `max_retries = 0` or omitted; `TestIntegration_RetrySuccess_After429` passes unchanged.

### R6 — Stream capability through `SupportsStream`

- The main path decides streaming from `SupportsStream()` only; the always-true `provider.StreamProvider` assertions at `pkg/runner/run.go:580`, `pkg/runner/run.go:658`, `pkg/runner/run.go:684` are gone.
- Behaviour is unchanged: when streaming is requested and supported, the stream path and the `Streaming request` / `Stream complete` verbose labels are used; when unsupported, the run falls back to `Send` with the `Sending request` / `Received response` labels; when not requested, `Send` is used.
- **Acceptance.** Tests with a stream-capable and a non-stream fake through the seam cover all three cases; existing stream tests pass unchanged.

### R7 — Bedrock setup diagnostic on every path

- Every Bedrock construct error from the descriptor's constructor carries the `BedrockSetupDiagnostic` guidance on every path. Errors returned by an injected test constructor (the seam) need no particular wording.
- Main: the error is a `RuntimeError` whose text still contains `failed to create provider`, then the diagnostic, then the underlying error including any credentials file path; `errors.Is` still reaches the underlying cause (for example `os.ErrNotExist`). `pkg/runner/bedrock_parity_test.go:458-493`; `pkg/runner/credentials_option_test.go:212-216` pass unchanged.
- Nested: the result text is today's path-free form (`internal/tool/tool.go:244-246`); no credentials file path or file name appears (`pkg/runner/bedrock_parity_test.go:481-487`).
- `gc`: per D-B3, the main-path form (diagnostic plus underlying error), exit 1.
- Invalid region keeps its specific diagnostic on every path (`pkg/runner/bedrock_parity_test.go:394-422`).
- **Acceptance.** Tests per path for missing credentials file, missing profile and invalid region assert the guidance; main and `gc` also assert the underlying detail; nested asserts its absence.

### R8 — Main path uses `Open`

- `runner.run` obtains its provider from `Open`. Mapping: config → `ConfigError`, construct → `RuntimeError` with `failed to create provider`; exit codes via `mapRunnerError` unchanged (unknown provider exit 1, missing key or region exit 2).
- The `newProvider` seam becomes the `Setup` constructor seam; OpenRouter construction now goes through it.
- The runner keeps its own `mapProviderError` for `Send` errors, unchanged (`pkg/runner/run_test.go:1777-1812` pass).
- Dry-run still returns before credentials are resolved and never calls the seam (`pkg/runner/run_test.go:158-161`).
- Apply exactly the approved rewrites at `pkg/runner/credentials_option_test.go:221`, `pkg/runner/large_integer_args_test.go:408`: the seam observes the resolved region in its region form with an empty base URL and the `Options` overrides ignored. Other seam users change only their call shape, not their assertions.
- New test: the main path's OpenRouter wiring sends referer, title and categories resolved from env over config.
- **Acceptance.** `go test -race ./pkg/runner/...` passes with only the approved rewrites.

### R9 — Nested path uses `Open`

- `call_agent` obtains its provider from `Open` with no overrides, the sub-agent's own `[retry]` (P-B2 resolved), and verbose and stderr from `ExecuteOptions`.
- Config and construct errors are distinguished by type. The visible result text, `IsError`, and the order of checks are today's, using `errorResult`; milestone 005 owns any cause text.
- Sub-agents now send OpenRouter attribution. They honour their own `[retry]` (P-B2 resolved).
- The approved rewrites at `pkg/runner/bedrock_parity_test.go:911-913` (nested attempts) and `:925-929` (nested cancellation text without `timeout:`, approved 2026-11-29) are applied.
- New tests: nested config-file fallback for key and base URL; nested missing key text; nested ollama with no key succeeds; nested nil `GlobalConfig` uses env only; nested OpenRouter attribution env-over-config.
- **Acceptance.** `go test -race ./internal/tool/... ./pkg/runner/...` passes with no change to `pkg/runner/bedrock_parity_test.go`.

### R10 — `gc` uses `Open`

- `gc` obtains its provider from `Open` with no overrides, the collected agent's `[retry]`, verbose false (gc has no verbose flag), and `cmd.ErrOrStderr()`.
- Exit codes unchanged: missing key and missing region exit 2; unknown provider and construction failure exit 1; malformed model exit 1 (D-B1); `Send` errors exit 3 for auth, rate limit, timeout, overloaded or server, and 1 otherwise; `--all` partial failure exit 1.
- `gc` keeps its own exit mapping in `cmd`; the `cmd/run.go` `parseModel` and `mapProviderError` copies are deleted.
- `gc` now retries per `[retry]` and sends OpenRouter attribution.
- New tests: `gc` config-file key and base URL fallback; missing key and missing region exit 2 with the shared text; unknown provider exit 1; malformed model exit 1 (D-B1); retry with `max_retries > 0` and none with 0; OpenRouter attribution headers.
- **Acceptance.** `go test -race ./cmd/...` passes; `cmd/gc_test.go` passes unchanged.

### R11 — Assertion discipline

- No existing assertion that pins current behaviour changes, except the approved 001 rewrites in R8.
- Moving a duplicated helper's test to `internal/provider` is allowed only if each original assertion's fact is kept.
- If any other assertion would have to change, Factory stops the milestone and reports the site and reason.
- **Acceptance.** The diff of `*_test.go` files shows only additions, call-shape changes at seam users, and the approved rewrites.

### R12 — Anchor tags

- `provider.Open` carries `// @anchor:provider:<role> <context>` with a role from the existing set (entry fits) and a one-line purpose.
- Anchors on deleted or moved code (`internal/config/config.go:59`, `internal/tool/tool.go:225`, and the one on `New` if `New` no longer selects the implementation) are moved to the descriptor table or removed so that each remaining anchor describes code that exists.
- `TAGS.md`'s `provider` surface line still matches; update it if "safe Nested credential diagnostics" no longer describes the diagnostic's scope.
- **Acceptance.** The `TAGS.md` discovery command lists the `provider.Open` anchor and no anchor on removed code.

### R13 — Docs and CHANGELOG

- `CHANGELOG.md` `[Unreleased]` → `### Fixed` gains entries for: `axe gc` honours `[retry]`; sub-agents and `axe gc` send OpenRouter attribution; Main Run (`axe run` and `pkg/runner`) and `axe gc` Bedrock setup failures include the setup guidance and keep the underlying detail (D-B3).
- `docs/src/providers.md`: the Bedrock section states that guidance appears on every path and that only nested results omit file details. A new OpenRouter attribution subsection lists `AXE_OPENROUTER_REFERER`, `AXE_OPENROUTER_TITLE` and `AXE_OPENROUTER_CATEGORIES`, then the `[providers.openrouter]` config entries, in env-over-config order (`internal/config/config.go:148-191`), applying to `axe run`, sub-agents and `axe gc`.
- `docs/src/configuration/retry.md` states that `[retry]` applies to the agent's own top-level runs and under `axe gc`, and to sub-agent runs, which use their own `[retry]`.
- No doc claims new exit codes, keys or flags.
- **Acceptance.** Each statement above is present and matches tested behaviour.

### R14 — Gates and compatibility

- `go test -race ./...`, `golangci-lint run` and `make apidiff` pass; `make apidiff` reports no change to `pkg/runner`. Also run `.agents/scripts/ci-check integrity`, `vet` and `build` per CONTRIBUTING.md, and report any gate not run and why.
- No new `pkg/runner` exports, TOML keys, CLI flags, `--json` fields or exit codes.

### Edge cases

| Case | Required behaviour |
|---|---|
| Empty model string, `/`, `a/`, `/b` | Config error, today's text, on every path (R2). |
| Model with several `/` | Provider is text before the first `/`; the rest is the model name. |
| Unknown provider, no key | Unsupported-provider text, construct kind; main exit 1, `gc` exit 1, nested `errorResult` text. |
| Empty or mixed-case provider name in `New` | Unsupported-provider error, unchanged. |
| Missing key, key provider | Config kind; shared text with the canonical env var; constructor not called; main and `gc` exit 2. |
| Ollama, no key anywhere | No error; constructor called; base URL precedence applies. |
| Bedrock, no region | Config kind; shared region text; constructor not called; a decoy API key does not rescue it. |
| Bedrock, invalid region | Construct kind with the invalid-region diagnostic. |
| Bedrock with `Options.APIKey`/`BaseURL` set | Overrides ignored; region and AWS credentials used. |
| `Options.APIKey`/`BaseURL` empty (omitted) | Env then config apply. |
| `Options.APIKey`/`BaseURL` non-empty (explicit) | Wins over env and config on the main path only; never inherited by sub-agents. |
| Env var set to empty string | Treated as unset; config value applies. |
| Config entry present with empty field | Resolves to `""`, then missing-key rules apply. |
| Nil `GlobalConfig` on nested path | Env-only resolution; no panic. |
| `[retry]` omitted or `max_retries = 0` | One attempt, pass-through. |
| Nested `[retry]` set (any value) | The sub-agent's own `[retry]` applies; omitted or `max_retries = 0` makes one attempt. |
| Stream requested, provider lacks streaming | Falls back to `Send`; verbose labels as today. |
| Verbose with nil stderr | No panic. |

### Vertical slices and parallel work

1. **S1 — `Open` and the descriptor table (enabling; R1–R5, R12 for `Open`).** Enables S2–S4: they cannot adopt one construction path until it exists. Built test-first in `internal/provider` with a fake `Settings` and the recording seam.
2. **S2 — Main path (R6, R7 main, R8).** Needs S1.
3. **S3 — Nested path (R7 nested, R9).** Needs S1; nested retry added by T16 after P-B2 was resolved.
4. **S4 — `gc` and `cmd` cleanup (R7 `gc`, R10).** Needs S1; malformed model per D-B1, Bedrock form per D-B3.
5. **S5 — Docs, CHANGELOG, anchors (R12, R13).** Can be written alongside S2–S4 and checked against the integrated result.

S2, S3 and S4 touch disjoint callers (`pkg/runner`, `internal/tool`, `cmd`) and can run in parallel after S1. R11 and R14 apply to every slice and are checked on the integrated milestone.
