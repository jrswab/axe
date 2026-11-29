# Milestone 001: Every path builds providers through one `provider.Open` — implementation checklist

## Context summary

Axe builds providers in three hand-kept copies: the main run (`pkg/runner/run.go:384-428`), the nested `call_agent` run (`internal/tool/tool.go:218-248`) and `axe gc` (`cmd/gc.go:124-152`). Each copy resolves credentials, checks keys and regions, and wraps errors a little differently. Provider names are listed three times (`supportedProviders`, the `New` switch, `knownAPIKeyEnvVars`), and `parseModel` exists three times. Milestone 001 replaces all of this with one descriptor table and one `provider.Open(Setup)` in `internal/provider`. Every path gets the same precedence, the same missing-key and missing-region text, and two error kinds (config, construct) that callers map to today's exit codes. Results: `gc` gains `[retry]`, `gc` and sub-agents gain OpenRouter attribution, and the main path gains the Bedrock setup guidance while keeping the underlying detail. Decisions settled in the [spec](054_agent_run_001_spec.md) are not re-evaluated here. `gc` keeps exit 1 for a malformed model (D-B1). `gc` uses the main-path Bedrock form (D-B3). Nested `[retry]` was parked (P-B2) and, after Jaron approved it on 2026-11-29, is built by T16 with the approved `pkg/runner/bedrock_parity_test.go:911-913` and `:925-929` rewrites. No new `pkg/runner` exports, TOML keys, flags, JSON fields or exit codes. Every behaviour change is a CHANGELOG bug fix.

## Execution and evidence rules

- **Base.** Checklist written at HEAD `e346f12` (spec verified at `40a236a`; the commits between them change only `docs/plans/`).
- **Seams (from the spec's acceptance boundaries; confirmed, no further confirmation needed):**
  - `internal/provider`: `Open(Setup)` with a fake `Settings` and a recording constructor seam. For env-over-config steps, an external test package (`package provider_test`) may import `internal/config` and use a real `*config.GlobalConfig` with `t.Setenv`. That import is legal only in test files.
  - `pkg/runner`: the package-local `run(ctx, opts, construct)` seam and public `Run`, with `httptest` servers and the existing parity fixture helpers (`newParityFixture`, `parityIntercept`, `paritySetupError`).
  - `internal/tool`: `ExecuteCallAgent` with `setupToolTestAgentsDir`/`writeToolTestAgent` and `httptest` servers.
  - `cmd`: `rootCmd.Execute()` with the `cmd/gc_test.go` helpers (`resetGCCmd`, `setupGCTestAgent`, `populateGCMemory`, `startGCMockServer`).
  - Do not mock internal collaborators. Do not add production injection points beyond the spec's `Setup` constructor seam.
- **Test-first.** Each task writes its named tests first, records the RED run (a missing behaviour, not a compile or setup failure), and then implements. Characterization tests that pin today's behaviour on a step with no test today ("Steps with no test today, which 001 must add") are expected to pass before and after. Record that they passed before the change.
- **Assertion discipline (R11).** Only the two approved 001 rewrites below may change an existing assertion. Call-shape changes at seam users and at the runner `parseModel` tests are allowed. **Any other assertion change is a blocker.** Stop the milestone and report the site and reason; do not rewrite.
- **Per-task gate.** `gofmt -l` on the changed files. Run `go test -race` only on the packages the task touches, for example `go test -race ./internal/provider/...`; never `./...` per task. Run `golangci-lint run` on the changed packages, for example `golangci-lint run ./internal/provider/...`. Every task lists its exact package set.
- **Anchors.** Follow `TAGS.md`. Discovery command: `git grep -n -I -F -e '@anchor:' -- . ':(exclude,glob)**/*.[mM][dD]' ':(exclude,glob)**/*.[mM][aA][rR][kK][dD][oO][wW][nN]'`.
- **No `.mem/` corpus** exists, so no project memory record is updated.

### Design choices fixed by this checklist (within the spec's decided interface)

These names are binding for all tasks so that parallel slices agree. They add nothing outside `internal/provider` except as stated.

- `internal/provider/descriptors.go`: `type AuthKind int` with `AuthKey`, `AuthNone`, `AuthRegion`.
- `type Resolved struct{ Name, APIKey, BaseURL, Region, Referer, Title, Categories string }`: the already-resolved values handed to a constructor.
- Unexported `type descriptor struct{ name, envVar string; auth AuthKind; construct func(Resolved) (Provider, error); diagnose, prefix func(error) string }`. `diagnose` gives the path-free text for nested results. `prefix` gives the generic guidance printed before the underlying error on main and `gc`.
- `var descriptors = []descriptor{…}` in the message order: anthropic, atlascloud, cheaperinference, litellm, openai, ollama, opencode, google, minimax, bedrock, openrouter, runcrate, edenai, standardcompute.
- Unexported `lookup(name string) (descriptor, bool)`, which is exact-case.
- `APIKeyEnvVar(name string) string`: the row's `envVar` when non-empty, else `strings.ToUpper(name) + "_API_KEY"`. The ollama and bedrock rows have an empty `envVar`, so they resolve to the fallback exactly as today.
- Unexported `unsupportedProviderError(name string) error`, which builds today's text from the table order.
- The openrouter row's constructor calls the existing `NewOpenRouterProvider` (`internal/provider/registry.go:110`) with `Resolved.Referer/Title/Categories`.
- The bedrock row's constructor calls `NewBedrock(r.Region)`. Its `diagnose` is `BedrockSetupDiagnostic`. Its `prefix` is a new unexported `bedrockSetupGuidance(err error) string` in `internal/provider/awscreds.go`, which returns the invalid-region text for an invalid region, else the generic guidance constant without the profile suffix. Lift the constant out of `BedrockSetupDiagnostic` to package level so both share one text; `BedrockSetupDiagnostic` output does not change (`internal/provider/bedrock_setup_test.go` passes unchanged).
- `internal/provider/model.go`: `ParseModel(model string) (providerName, modelName string, err error)`, with today's rules and text.
- `internal/provider/open.go`:
  - `type Settings interface{ ResolveAPIKey, ResolveBaseURL, ResolveRegion, ResolveReferer, ResolveTitle, ResolveCategories (string) string }`.
  - `type Setup struct{ Model string; Settings Settings; APIKey, BaseURL string; Retry RetryConfig; Construct func(Resolved) (Provider, error) }`. `Retry` carries the agent's `[retry]` values plus `Verbose` and `Stderr`, which `RetryConfig` already holds (`internal/provider/retry.go:13-20`).
  - `func Open(s Setup) (Provider, string, error)`.
  - Errors: `*SetupConfigError{Msg string; Err error}` (config kind) and `*SetupConstructError{Err error; Guidance, Prefix string}` (construct kind). Both have `Unwrap`.
  - `SetupConstructError.Error()` is `Prefix + ": " + Err.Error()` when `Prefix` is non-empty and differs from `Err.Error()`. Otherwise it is `Err.Error()`. `Prefix` never carries the profile message, so a missing-profile error prints `profile "x" not found or missing credentials` once: `BedrockSetupDiagnostic` appends it (`internal/provider/awscreds.go:36-37`) and the underlying error already wraps the same profile error with `%w` (`internal/provider/awscreds.go:78`). The equality rule avoids doubling the invalid-region text. `errors.Is` and `errors.As` still reach the cause through `Unwrap`.
  - `SetupConstructError.SafeMessage()` returns `Guidance` when it is non-empty, else `Err.Error()`. Only the nested path uses it.
- **`Open` order.**
  1. `ParseModel` failure → config error.
  2. `lookup` miss → construct error carrying `unsupportedProviderError`. This comes before any key check, so an unknown provider with no key still reads as unsupported.
  3. Resolve by auth kind:
     - Key and none: `APIKey` is `s.APIKey` if non-empty, else `Settings.ResolveAPIKey`. `BaseURL` is `s.BaseURL` if non-empty, else `Settings.ResolveBaseURL`.
     - Region (bedrock): `Region` is `Settings.ResolveRegion`. `APIKey` and `BaseURL` are left empty, so overrides and ordinary key or base-URL values are ignored.
     - Attribution: `Referer`, `Title` and `Categories` always come from `Settings`.
  4. Missing key (key kind only) or missing region (region kind only) → config error with the shared text.
  5. Construct with `s.Construct` if non-nil, else the row's `construct`. On error, return a construct error. Set `Guidance` and `Prefix` only for errors from the row's own constructor when the row has `diagnose`/`prefix`, so seam errors pass through unannotated.
  6. Return `NewRetry(p, s.Retry)` and the model name.
- **A nil `Settings` interface** makes every lookup `""` without panicking. Env lookups live in `*config.GlobalConfig` methods, so the nested caller keeps today's nil-to-`&config.GlobalConfig{}` conversion (`internal/tool/tool.go:219-222`). That keeps nested resolution env-only for a nil config. The probe below shows a typed-nil `*config.GlobalConfig` panics, so callers must never pass one.
- **Runner reads of retry state.** `Open` always returns a `*RetryProvider` as its dynamic type. The runner keeps a `retryProv` variable from one checked type assertion (`prov.(*provider.RetryProvider)`). If the assertion fails, that is a `RuntimeError` "failed to create provider". `retryProv` is read for `SupportsStream()` (`pkg/runner/run.go:531`) and for `Attempts()` (`pkg/runner/run.go:810`).
- **Import direction.** `internal/config` imports `internal/provider` for `APIKeyEnvVar` and for the compile-time check that `*GlobalConfig` satisfies `provider.Settings`. `internal/provider` never imports `internal/config` in non-test code (`go list -deps ./internal/provider` today shows no internal imports).

## Approved 001 assertion rewrites (old fact → new fact)

| Site | Test | Old fact | New fact |
|---|---|---|---|
| `pkg/runner/credentials_option_test.go:221` | `TestCredentialsOption_BedrockIgnoresOptions` | The seam's key slot equals `AWS_REGION` (`us-west-2`), with `Options.APIKey = "fake"` and `Options.BaseURL` set. | The seam's `Resolved.Region == "us-west-2"` and `Resolved.APIKey == ""`. The name check (`:218`) and the empty base-URL check (`:224`) change only call shape (`r.Name`, `r.BaseURL`). The overrides stay ignored. |
| `pkg/runner/large_integer_args_test.go:408` | `TestLargeIntegerArgs_Bedrock_BufferedHistory` | The seam receives `name == "bedrock"`, region `us-east-1` in the key slot, and an empty base URL. | The seam receives `r.Name == "bedrock"`, `r.Region == "us-east-1"`, `r.APIKey == ""` and `r.BaseURL == ""`. Line 411 changes call shape to build `NewBedrock(r.Region, …)`. |

- Applied in T16 (P-B2 resolved 2026-11-29): the `pkg/runner/bedrock_parity_test.go:911-913` rewrite and the `:925-929` nested cancellation text. Until T16, `pkg/runner/bedrock_parity_test.go` showed no diff.
- Allowed call-shape changes:
  - The seam closures at `pkg/runner/run_test.go:97`, `pkg/runner/run_test.go:158`, `pkg/runner/run_test.go:222`, `pkg/runner/credentials_option_test.go:199`, `pkg/runner/credentials_option_test.go:236` take `func(provider.Resolved) (provider.Provider, error)`. Their bodies and assertions are unchanged except for reading `r.Name`.
  - The three runner `parseModel` tests (`pkg/runner/run_test.go:1739-1773`) call `provider.ParseModel`.
- **Any other assertion change is a blocker.**

## Phase 2 gate: changed signatures and complete caller lists

Searches were run repository-wide at HEAD `e346f12` with `rg -n '<pattern>' --glob '*.go'`, tests included. The patterns were `provider\.New\(`, `provider\.Supported\(`, `supportedProviders`, `knownAPIKeyEnvVars`, `APIKeyEnvVar\(`, `parseModel\(`, `mapProviderError\(`, `NewOpenRouterProvider\(`, `BedrockSetupDiagnostic\(`, `newProvider`, `provider\.StreamProvider`, `provider\.NewRetry\(`, and in-package `(^|[^.\w])(New|Supported)\(` under `internal/provider`.

| Signature / symbol | Change | Callers (file: function, line) | Task |
|---|---|---|---|
| `provider.New(name, apiKey, baseURL)` | Signature kept; body becomes a thin wrapper over the table (region kind: `apiKey` → `Resolved.Region`) | `internal/tool/tool.go:242` `ExecuteCallAgent` | T10a (replaced by `Open`) |
| | | `cmd/gc.go:149` `runSingleAgentGC` | T12a (replaced by `Open`) |
| | | `pkg/runner/run.go:49` `Run` (passed as the seam value) | T6a (passes nil; nil falls back to `New` until T6) |
| | | `internal/provider/registry_test.go` (`TestNew_*`, 33 call sites) | T2: unchanged, must pass |
| `provider.Supported(name)` | Kept; reads the table | `internal/tool/tool.go:235` `ExecuteCallAgent` | T10a (removed with the block) |
| | | `pkg/runner/run.go:403` `run` | T6 (removed with the block) |
| | | `cmd/gc.go:143` `runSingleAgentGC` | T12a (removed with the block) |
| | | `internal/provider/registry_test.go:251`, `:258`, `:261`, `:264`, `:300`, `:336`, `:384`, `:420`, `:463` (`TestSupported_*`) | T2: unchanged, must pass |
| `supportedProviders` (var) | Removed | `internal/provider/registry.go:25` `Supported` | switched T2, removed T4 |
| `knownAPIKeyEnvVars` (var) | Removed | `internal/config/config.go:79` `APIKeyEnvVar` | switched T3, removed T4 |
| `config.APIKeyEnvVar(name)` | Signature kept; delegates to `provider.APIKeyEnvVar` | `pkg/runner/run.go:404` `run` | T6 (call removed; text now from `Open`) |
| | | `cmd/gc.go:144` `runSingleAgentGC` | T12a (call removed) |
| | | `internal/tool/tool.go:236` `ExecuteCallAgent` | T10a (call removed) |
| | | `internal/config/config.go:88` `ResolveAPIKey` | T3: kept, unchanged |
| | | `internal/config/config_test.go:260`, `:268`, `:293`, `:299`, `:331` | T3: unchanged, must pass |
| `parseModel` (cmd copy, `cmd/run.go:243`) | Removed | `cmd/gc.go:119` `runSingleAgentGC` | switched T12a, removed T13 |
| `parseModel` (runner copy, `pkg/runner/run.go:1147`) | Removed | `pkg/runner/run.go:138` `run` | switched T8, removed T9 |
| | | `pkg/runner/run_test.go:1740`, `:1750`, `:1761` (`TestParseModel_EmptyProvider`, `TestParseModel_EmptyModelName`, `TestParseModel_MultipleSlashes`) | switched T8, removed T9 |
| `parseModel` (tool copy, `internal/tool/tool.go:512`) | Removed | `internal/tool/tool.go:158` `ExecuteCallAgent` | switched T10a, removed T11 |
| `mapProviderError` (cmd copy, `cmd/run.go:263`) | Removed; `gc` gets its own mapping `gcSendExitError` in `cmd/gc.go` | `cmd/gc.go:168` `runSingleAgentGC` | switched T12c, removed T13 |
| `mapProviderError` (runner copy, `pkg/runner/run.go:1163`) | Unchanged | `pkg/runner/run.go:612`, `pkg/runner/run.go:672` (both in function run); tests `pkg/runner/run_test.go:1777`, `:1788`, `:1796`, `:1804`, `:1812` | none; must pass |
| `run(ctx, opts, newProvider func(string,string,string)…)` (`pkg/runner/run.go:65`) | Seam becomes `construct func(provider.Resolved) (provider.Provider, error)`, passed as `Setup.Construct` | `pkg/runner/run.go:49` `Run` (nil) | T6a |
| | | `pkg/runner/run.go:413` (seam call inside `run`) | T6 (removed) |
| | | `pkg/runner/run_test.go:97`/`:104-111` `TestRun_ReasoningEffort` | T6a (call shape) |
| | | `pkg/runner/run_test.go:158`/`:165-172` `TestRun_ParamsOutput` | T6a (call shape) |
| | | `pkg/runner/run_test.go:222`/`:226-233` `TestRun_TemperaturePresence` | T6a (call shape) |
| | | `pkg/runner/credentials_option_test.go:199`/`:205-211` `TestCredentialsOption_BedrockIgnoresOptions` | T6a (call shape + approved rewrite at `:221`) |
| | | `pkg/runner/credentials_option_test.go:236`/`:242-247` `TestCredentialsOption_BedrockNoRegionIsConfigError` | T6a (call shape) |
| | | `pkg/runner/large_integer_args_test.go:400-412` `TestLargeIntegerArgs_Bedrock_BufferedHistory` | T6a (call shape + approved rewrite at `:408`) |
| `internal/tool` provider construction (`internal/tool/tool.go:218-248`) | Replaced by `provider.Open` | `ExecuteCallAgent` only (`ExecuteOptions` and the signature are unchanged, so its callers `internal/tool/tool.go:448`, `pkg/runner/run.go:1008` are unaffected) | T10a |
| `provider.NewOpenRouterProvider` | Kept; called by the openrouter row | `pkg/runner/run.go:411` `run` | T6 (call removed); T2 (row calls it) |
| `provider.BedrockSetupDiagnostic` | Kept; called by `Open` via the bedrock row's `diagnose` | `internal/tool/tool.go:245` `ExecuteCallAgent` | T10a (call removed) |
| | | `internal/provider/bedrock_setup_test.go:86` | unchanged |
| `provider.StreamProvider` assertions on the retry wrapper | Removed | `pkg/runner/run.go:580` (`sendRequest`), `pkg/runner/run.go:658`, `pkg/runner/run.go:684` (verbose labels) | T7 |
| `provider.NewRetry` | Wrapping moves into `Open` | `pkg/runner/run.go:420` `run` | T6 |
| `provider.ParseModel`, `provider.Open`, `provider.APIKeyEnvVar`, `Setup`, `Settings`, `Resolved`, `AuthKind`, `SetupConfigError`, `SetupConstructError` | New (internal package; not covered by apidiff) | none yet | T1, T2, T5a-T5c |

No caller is unassigned. `pkg/runner` exports do not change.

## Phase 2 gate: extreme-input probes

Probes are read-only against HEAD `e346f12`. The package probes use `go test -overlay` with scratch test files, so no repository file was written; `git status --porcelain` stayed empty. Probe scripts:

- `/tmp/claude-1001/-home-jaron-dev-axe-20261126-arch-improve/2ae59032-48fc-408e-ab8c-c430d7dcaf7a/scratchpad/probe/run-probes.sh` (package probes: runner, tool and cmd `parseModel`; `provider.New`/`Supported`; `config.APIKeyEnvVar`/`ResolveAPIKey`; nested `ExecuteCallAgent`)
- `/tmp/claude-1001/-home-jaron-dev-axe-20261126-arch-improve/2ae59032-48fc-408e-ab8c-c430d7dcaf7a/scratchpad/probe/cli-probes.sh` (CLI exit codes for `axe run` and `axe gc`, using a binary built from HEAD and isolated XDG dirs)

| Input | Probe | Observed today | Spec-expected after 001 | Pinned by |
|---|---|---|---|---|
| Empty model `""` | `run-probes.sh` (all three `parseModel` copies) | `invalid model format "": expected provider/model-name` | Same text from `provider.ParseModel`. On the CLI an empty TOML model is rejected first by the agent loader (`cli-probes.sh`: `run` and `gc` exit 2 `agent config missing required field: model`); unchanged | T1 `TestParseModel` |
| `/` | both scripts | text `… "/": empty provider`. run exit 2 `invalid model: …` (also with `--dry-run`); gc exit 1; nested `invalid model for agent "helper": …` | Unchanged on every path | T1; T6 (main + DryRun); T12b (`gc` exit 1, D-B1); T10a (nested) |
| `a/` | both | `… "a/": empty model name`. run 2, gc 1, nested as above | Unchanged | T1 |
| `/b` | both | `… "/b": empty provider`. run 2, gc 1 | Unchanged | T1 |
| Multi-slash `a/b/c`, `edenai/openai/gpt-4o`, `groq/a/b` | both | Split at the first `/` (`a`, `b/c`). `groq/a/b` via run: exit 1 unsupported | Unchanged | T1 |
| Empty provider name in `New("")` | `run-probes.sh` | `unsupported provider "": supported providers are anthropic, atlascloud, cheaperinference, litellm, openai, ollama, opencode, google, minimax, bedrock, openrouter, runcrate, edenai, standardcompute`; `Supported("")` false | Byte-identical (message built from table order) | `internal/provider/registry_test.go:212-227` unchanged; T2 table test |
| Mixed case `Anthropic`, `OLLAMA` | both | `New` unsupported. run `Anthropic/m` exit 1 (with or without a key); gc exit 1; nested `failed to create provider for agent "helper": unsupported provider "Anthropic": …`. `APIKeyEnvVar("Anthropic")` = `ANTHROPIC_API_KEY` (fallback upper-case, not a table hit) | Unchanged; exact-case `lookup`; fallback kept | T2, T3, T5b |
| Unknown provider `groq`, no key | both | run exit 1 `failed to create provider: unsupported provider "groq": …`; gc exit 1; nested construct text; `APIKeyEnvVar("groq")` = `GROQ_API_KEY` | Construct kind, same text; never a missing-key error | T5b, T6, T10a, T12b |
| Missing key (`anthropic/m`, no env, no config) | both | run 2 / gc 2 / nested: `API key for provider "anthropic" is not configured (set ANTHROPIC_API_KEY or add to config.toml)` | Config kind, same text from one source | T5b, T6, T10a, T12b |
| Env var set to empty (`ANTHROPIC_API_KEY=`) | both, and the config probe | Treated as unset. With a config entry, `ResolveAPIKey` returns `cfg-key`; with no config, run/gc exit 2 missing key; nested missing-key text | Unchanged | T5a (`provider_test` real-config rows), existing `TestResolveAPIKey_EmptyEnvVar` |
| Bedrock, no region | both | run 2 / gc 2 / nested: `region for provider "bedrock" is not configured (set AWS_REGION or add to config.toml)` | Config kind, same text; a decoy key does not rescue it | T5b; T10a `TestExecuteCallAgent_MissingRegionText`; T12b; existing `TestCredentialsOption_BedrockNoRegionIsConfigError` |
| `APIKeyEnvVar("")`, `"ollama"`, `"bedrock"` | `run-probes.sh` | `_API_KEY`, `OLLAMA_API_KEY`, `BEDROCK_API_KEY` (fallback) | Unchanged (empty row `envVar` → fallback) | T2 table test, `internal/config/config_test.go:242-331` |
| Nil `*config.GlobalConfig` method call | `run-probes.sh` (config) | Panics: `runtime error: invalid memory address or nil pointer dereference` | Never reached: the nested caller keeps the nil → empty conversion, and `Open` treats a nil `Settings` interface as all-empty without a panic | T5a `TestOpen_NilSettings`, T10b |
| Nested ollama, nil `GlobalConfig`, `AXE_OLLAMA_BASE_URL` set | `run-probes.sh` (nested) | No config error; reaches the provider (connection refused at the env base URL) | Unchanged: no key needed, env base URL applies | T10b |
| Verbose with nil stderr | read of `internal/provider/retry.go:72` (guards `r.cfg.Stderr != nil`) | No write when stderr is nil | No panic through `Open` | T5c |

No checklist command runs `go install` or sets `GOPROXY=`. `make apidiff` uses `go run` with a pinned module. As a precaution the pre-flight was still run with the PATH and GOTOOLCHAIN those commands use: `~/.agents/scripts/go-toolchain-check /home/jaron/dev/axe/20261126-arch-improve` exited 0 with `PASS: Go pre-flight checks.` It reported go1.26.11 available, the repository go version matching, the module loading read-only, and govulncheck finding no vulnerabilities.

## Implementation checklist

### S1 — `Open` and the descriptor table (enabling slice for S2–S4; R1–R5, R12 for `Open`)

S1 enables S2, S3 and S4: none of them can adopt the shared construction path until T5c is done. Its readiness proof is `go test -race ./internal/provider/... ./internal/config/...` green, with every existing `registry_test.go` and `config_test.go` assertion unchanged.

- [x] T1: `provider.ParseModel` — **R2**. Budget: 30 min
  - New `internal/provider/model.go: ParseModel`, with today's split-at-first-`/` rules and the exact three error texts.
  - Test first: `internal/provider/model_test.go: TestParseModel`. It is table-driven with rows `""`, `/`, `a/`, `/b`, `anthropic/claude-sonnet-4-20250514/extra`, `edenai/openai/gpt-4o` and `ollama/llama3`. It asserts the exact error string or the provider/model pair; expected values are the probe outputs above.
  - Verify: `go test -race ./internal/provider/...`; `golangci-lint run ./internal/provider/...`.

- [x] T2: descriptor table; `Supported` and `New` read it — **R1**. Budget: 30 min
  - New `internal/provider/descriptors.go`: `AuthKind`, `Resolved`, `descriptor`, `descriptors` (message order), `lookup`, `APIKeyEnvVar`, `unsupportedProviderError`. Row constructors are lifted from the `New` switch (`internal/provider/registry.go:31-106`), and the openrouter row calls `NewOpenRouterProvider`.
  - Switch `internal/provider/registry.go: Supported` to `lookup`.
  - Rewrite `internal/provider/registry.go: New` as a thin wrapper: on a lookup miss, return `unsupportedProviderError`; otherwise call the row constructor with `Resolved{Name, APIKey: apiKey, BaseURL: baseURL}`, putting `apiKey` in `Region` for the region kind. This keeps `TestNew_Bedrock` (`internal/provider/registry_test.go:153-163`).
  - The per-provider switch cases inside New go away in the same edit. They are the body being replaced, and New is their only reader.
  - Leave the `supportedProviders` map for T4.
  - Move the `@anchor:provider:entry` tag off `New` (`internal/provider/registry.go:28-30`); T5c places it on `Open`.
  - Test first: `internal/provider/descriptors_test.go`:
    - `TestDescriptors_APIKeyEnvVarCanonical`: every row's `APIKeyEnvVar` equals today's literal (`ANTHROPIC_API_KEY`, `ATLASCLOUD_API_KEY`, `CHEAPER_INFERENCE_API_KEY`, `LITELLM_API_KEY`, `OPENAI_API_KEY`, `OPENCODE_API_KEY`, `GEMINI_API_KEY`, `MINIMAX_API_KEY`, `OPENROUTER_API_KEY`, `EDENAI_API_KEY`, `RUNCRATE_API_KEY`, `STANDARDCOMPUTE_API_KEY`, `OLLAMA_API_KEY`, `BEDROCK_API_KEY`), plus `groq` → `GROQ_API_KEY` and `""` → `_API_KEY`.
    - `TestDescriptors_SupportedExactlyTableNames`: `Supported` is true for exactly the 14 names and false for `""`, `Anthropic`, `OLLAMA` and `groq`.
    - `TestDescriptors_AuthKinds`: ollama is none, bedrock is region, the rest are key.
    - `TestUnsupportedProviderMessage_Text`: byte-equal to the probe's literal message for `groq`.
  - Existing tests must pass unchanged: `go test -race -run 'TestNew|TestSupported' ./internal/provider`.
  - Verify: `go test -race ./internal/provider/...`; `golangci-lint run ./internal/provider/...`.

- [x] T3: `config.APIKeyEnvVar` reads the table — **R1**. Budget: 30 min
  - Switch `internal/config/config.go: APIKeyEnvVar` (`internal/config/config.go:78-83`) to `return provider.APIKeyEnvVar(providerName)`. `ResolveAPIKey` (`internal/config/config.go:87-88`) is unchanged.
  - Test first: none new. The existing `internal/config/config_test.go:242-331` assertions are the contract and must pass unchanged: `go test -race -run 'TestAPIKeyEnvVar|TestResolveAPIKey' ./internal/config`.
  - Verify: `go test -race ./internal/config/... ./internal/provider/...`; `golangci-lint run ./internal/config/... ./internal/provider/...`.

- [x] T4: remove the hand-kept lists — **R1, R12**. Budget: 30 min
  - Depends on reads:
    - `internal/provider/registry.go:25` `Supported` reads `supportedProviders`; switched to `lookup` in T2, so this task runs after T2.
    - `internal/config/config.go:79` `APIKeyEnvVar` reads `knownAPIKeyEnvVars`; switched in T3, so this task runs after T3.
    - No other reader exists (rg above).
  - Remove the `supportedProviders` map (`internal/provider/registry.go:5-21`) and the `knownAPIKeyEnvVars` map (`internal/config/config.go:58-73`).
  - Move its `@anchor:provider:configuration` tag (`internal/config/config.go:59`) onto `descriptors` in `internal/provider/descriptors.go`, with the context "List each provider's name, API-key env var, auth kind and constructor."
  - Acceptance check: `rg -n '"(anthropic|atlascloud|cheaperinference|litellm|openai|ollama|opencode|google|minimax|bedrock|openrouter|edenai|runcrate|standardcompute)"' --glob '*.go' --glob '!*_test.go'` lists provider names only in `internal/provider/descriptors.go`, plus the provider-specific uses that S2–S4 remove (`pkg/runner/run.go:395`, `pkg/runner/run.go:403`, `pkg/runner/run.go:410`, `internal/tool/tool.go:226`, `internal/tool/tool.go:235`, `internal/tool/tool.go:244`, `cmd/gc.go:135`, `cmd/gc.go:143`) and the SigV4 service name in `internal/provider/bedrock.go:343`. Re-run after T6, T10a and T12a; then only the table and the SigV4 service name remain.
  - Verify: `go test -race ./internal/provider/... ./internal/config/...`; `golangci-lint run ./internal/provider/... ./internal/config/...`.

- [x] T5: `provider.Open` (parent; split below) — **R3, R4, R5, R7 (provider part), R12**
  - [x] T5a: `Setup`, `Settings`, resolution and the seam — **R3**. Budget: 30 min
    - New `internal/provider/open.go`: `Settings`, `Setup` and `Open`, covering steps 1–3 and 5 of the order above, without error kinds beyond a plain error placeholder or the retry wrap. Nil `Settings` acts as all-empty.
    - Add `var _ provider.Settings = (*GlobalConfig)(nil)` in `internal/config/config.go`.
    - Test first: `internal/provider/open_test.go`, using a map-backed `fakeSettings` and a recording seam that stores the `Resolved` it receives.
      - `TestOpen_APIKeyPrecedence` covers each case separately: explicit override wins; empty override falls to settings; settings empty → `""`.
      - `TestOpen_BaseURLPrecedence` covers the same rows for the base URL.
      - `TestOpen_BedrockUsesRegionIgnoresOverrides`: region from settings; `APIKey`/`BaseURL` empty although overrides and settings key/URL are set.
      - `TestOpen_OllamaNoKeyRequired`: the seam is called with an empty key; the base-URL override and settings URL still apply.
      - `TestOpen_AttributionFromSettings`: openrouter receives `Referer`, `Title` and `Categories`, including empty values.
      - `TestOpen_NilSettings`: no panic, env-free empty resolution.
      - `TestOpen_SeamReceivesResolvedForEveryProvider`: one row per table name, including openrouter and bedrock.
    - Test first: `internal/provider/open_config_test.go` (`package provider_test`). `TestOpen_EnvOverConfigWithGlobalConfig` uses a real `*config.GlobalConfig` and `t.Setenv` to cover each step: env, then config, then empty, for key, base URL, region (`AWS_REGION` → `AWS_DEFAULT_REGION` → `AXE_BEDROCK_REGION` → config) and the three `AXE_OPENROUTER_*` values. It includes an env var set to `""` falling through to config, and a config entry with an empty field resolving to `""`.
    - Verify: `go test -race ./internal/provider/... ./internal/config/...`; `golangci-lint run ./internal/provider/... ./internal/config/...`.
  - [x] T5b: two error kinds, shared text, Bedrock guidance — **R4, R7**. Budget: 30 min
    - In `internal/provider/open.go`, add `SetupConfigError`, `SetupConstructError` (`Error`, `Unwrap`, `SafeMessage`), the missing-key and missing-region checks (step 4) with the exact R4 texts using `APIKeyEnvVar`, the unknown-provider construct error (step 2), and guidance from the row's `diagnose` on descriptor-constructor errors.
    - Test first in `internal/provider/open_test.go`:
      - `TestOpen_ErrorKinds` (table) asserts `errors.As` kind and exact `Error()` text. Rows:
        - malformed model (`/`, `a/`, `""`) → config
        - `anthropic` with no key → config, `API key for provider "anthropic" is not configured (set ANTHROPIC_API_KEY or add to config.toml)`
        - `cheaperinference` with no key → config naming `CHEAPER_INFERENCE_API_KEY`
        - bedrock with no region but a decoy key → config, region text
        - `groq` with no key → construct, unsupported text
        - `Anthropic` → construct, unsupported text
        - seam returns an error → construct, no guidance
      - `TestOpen_SeamNotCalledOnConfigError`: the seam fails the test if called for any config row.
      - `TestOpen_BedrockGuidance`: the real bedrock row. Setup: `t.Setenv` clears `AWS_ACCESS_KEY_ID`, `AWS_SECRET_ACCESS_KEY`, `AWS_SESSION_TOKEN` and `AWS_PROFILE`, sets `HOME=t.TempDir()` and `AWS_REGION=us-west-2`. Rows:
        - `AWS_SHARED_CREDENTIALS_FILE` set to a missing temp file: `Error()` contains the guidance phrase `if AWS_SHARED_CREDENTIALS_FILE is set, correct or unset it` and the file path; `errors.Is(err, os.ErrNotExist)` holds; `SafeMessage()` contains neither the path nor its base name.
        - missing profile (`AWS_PROFILE=nonexistent`, credentials file present without that profile): `Error()` contains the guidance and `profile "nonexistent" not found or missing credentials` exactly once (`strings.Count` == 1); `SafeMessage()` contains it once too.
        - invalid region (`us_east_1`): `Error()` equals `invalid Bedrock region: use a single lowercase DNS label`, not doubled.
    - Verify: `go test -race ./internal/provider/...`; `golangci-lint run ./internal/provider/...`.
  - [x] T5c: retry always wraps; anchor — **R5, R12**. Budget: 30 min
    - In `internal/provider/open.go: Open`, step 6 returns `NewRetry(p, s.Retry)`.
    - Add `// @anchor:provider:entry Build every path's provider from one model string, credential lookup and retry policy.` on `Open`.
    - Test first in `internal/provider/open_test.go`:
      - `TestOpen_AlwaysRetryWrapped`: the dynamic type is `*RetryProvider`.
      - `TestOpen_ZeroRetryPassThrough`: with a scripted seam provider that fails once with a server `ProviderError`, `MaxRetries` 0 (and the zero `RetryConfig`) gives exactly one `Send` and the unchanged error.
      - `TestOpen_RetriesWhenConfigured`: `MaxRetries` 2, `Backoff` "fixed" and `InitialDelayMs` 1 give two `Send` calls and success.
      - `TestOpen_VerboseNilStderrNoPanic`: `Verbose` true, `Stderr` nil, `MaxRetries` 1 and a forced retry give no panic.
    - Verify: `go test -race ./internal/provider/...`; `golangci-lint run ./internal/provider/...`.

### S2 — Main path (R6, R7 main, R8)

After T5c. Runs in parallel with S3 and S4. Touches only `pkg/runner`. Planned order: T6a → T6 → T6b → T7 → T8 → T9.

- [x] T6a: seam call shape and the two approved rewrites (no behaviour change) — **R8**. Budget: 30 min
  - Change the `run` seam (`pkg/runner/run.go:65`) to `construct func(provider.Resolved) (provider.Provider, error)`, and make `Run` (`pkg/runner/run.go:48-50`) pass `nil`.
  - Inside today's Step 14–15 (`pkg/runner/run.go:384-417`), build a `provider.Resolved` from the values already resolved there. For bedrock, put the region in `Region` with an empty `APIKey` and `BaseURL`. When `construct` is non-nil, call it. When it is nil, call `provider.New(name, key-or-region, baseURL)` as today. OpenRouter still bypasses the seam in this subtask, exactly as today (`pkg/runner/run.go:410-411`).
  - Update the seam users' call shape, and apply only the two approved rewrites (table above): `pkg/runner/run_test.go:97`, `pkg/runner/run_test.go:158`, `pkg/runner/run_test.go:222`, `pkg/runner/credentials_option_test.go:199`, `pkg/runner/credentials_option_test.go:236`, `pkg/runner/large_integer_args_test.go:400-412`.
  - Test first: no new test. This is a refactor of the test seam, and the rewritten tests state the same facts in the region form.
  - Existing tests must pass: `go test -race -run 'TestCredentialsOption|TestRun_ReasoningEffort|TestRun_ParamsOutput|TestRun_TemperaturePresence|TestLargeIntegerArgs_Bedrock_BufferedHistory' ./pkg/runner`.
  - Verify: `go test -race ./pkg/runner/...`; `golangci-lint run ./pkg/runner/...`.

- [x] T6: `runner.run` obtains its provider from `Open` — **R8, R2 (main)**. Budget: 30 min
  - Replace Step 14–15b (`pkg/runner/run.go:384-428`) with one `provider.Open(provider.Setup{Model: cfg.Model, Settings: globalCfg, APIKey: opts.APIKey, BaseURL: opts.BaseURL, Retry: RetryConfig{cfg.Retry…, Verbose: opts.Verbose, Stderr: stderr}, Construct: construct})`. Place it where Step 14 is now, after the dry-run return, so dry-run still never resolves credentials or calls the seam.
  - Map `*provider.SetupConfigError` → `&ConfigError{Msg: err.Error()}`, so the text is identical to today's.
  - Map `*provider.SetupConstructError` `ce` → `&RuntimeError{Msg: "failed to create provider", Err: ce.Err}`. This keeps today's main text; T6b adds the guidance.
  - Bind `retryProv` via the checked assertion. After this, the replaced block (lines 403-428 of pkg/runner/run.go) no longer calls provider.Supported, config.APIKeyEnvVar, NewOpenRouterProvider or NewRetry. OpenRouter now goes through the seam.
  - Test first, in `pkg/runner/provider_open_test.go`:
    - RED: `TestRun_OpenRouterThroughSeam`. A recording seam with an openrouter model sees `Resolved` with the env-over-config `Referer`, `Title` and `Categories`. Before T6 the seam is never called for openrouter.
    - Characterization (passes before and after): `TestRun_OpenRouterAttributionEnvOverConfig`. Public `Run` hits an `httptest` OpenRouter server via `AXE_OPENROUTER_BASE_URL`, with `config.toml` `[providers.openrouter]` referer, title and categories set. One row has env set (env wins); the other has env unset or empty (config applies). It asserts the `HTTP-Referer`, `X-OpenRouter-Title` and `X-OpenRouter-Categories` headers.
    - Characterization: `TestRun_OpenErrorMapping`. Rows:
      - unknown provider `groq` with no key → `IsRuntimeError`, and the text contains `failed to create provider: unsupported provider "groq"`
      - missing key → `IsConfigError` with the exact R4 text
      - explicit `Options.APIKey` with an env key also set → the seam sees the option
      - empty `Options.APIKey` → the seam sees env
      - malformed model with `DryRun` → `ConfigError` "invalid model", and the seam is not called
  - Existing tests must pass: `go test -race -run 'TestCredentialsOption|TestLargeIntegerArgs_Bedrock_BufferedHistory|TestBedrock_AWSRunParity|TestMapProviderError' ./pkg/runner`.
  - Verify: `go test -race ./pkg/runner/...`; `golangci-lint run ./pkg/runner/...`. `git diff --stat -- pkg/runner/bedrock_parity_test.go` must be empty.

- [x] T6b: main-path Bedrock guidance with underlying detail — **R7 (main)**. Budget: 30 min
  - Test first (RED after T6, before this change): `pkg/runner/provider_open_test.go: TestRun_BedrockSetupGuidance`. It uses the parity fixture helpers (`newParityFixture`, `parityIntercept`) and public `Run`, with AWS credential env vars cleared and `HOME` isolated. Rows:
    - missing credentials file: the error contains `failed to create provider`, then the guidance phrase `if AWS_SHARED_CREDENTIALS_FILE is set, correct or unset it`, then the file path; `errors.Is(err, os.ErrNotExist)` holds. RED, because the T6 text lacks the phrase.
    - missing profile: the guidance phrase, and `profile "nonexistent" not found or missing credentials` exactly once. RED.
    - invalid region `us_east_1`: the invalid-region diagnostic, not doubled. Passes before and after.
  - Change the construct mapping in `pkg/runner/run.go: run` to `&RuntimeError{Msg: "failed to create provider", Err: ce}`.
  - Existing `TestBedrock_AWSRunParity` must pass unchanged (`pkg/runner/bedrock_parity_test.go:458-493`, `pkg/runner/credentials_option_test.go:212-216`).
  - Verify: `go test -race ./pkg/runner/...`; `golangci-lint run ./pkg/runner/...`.

- [x] T7: stream capability through `SupportsStream` only — **R6**. Budget: 30 min
  - Depends on reads: none remaining after T6. The three assertions at `pkg/runner/run.go:580`, `pkg/runner/run.go:658`, `pkg/runner/run.go:684` read `prov.(provider.StreamProvider)` on the retry wrapper. After T6, `streamEnabled` is already gated by `retryProv.SupportsStream()` (`pkg/runner/run.go:531`).
  - In `pkg/runner/run.go: run`, make `sendRequest` call `retryProv.SendStream` when `streamEnabled`, and choose the verbose labels from `streamEnabled` alone. Remove the three assertions.
  - This is a behaviour-preserving cleanup, so no RED is expected. Test first: `pkg/runner/provider_open_test.go: TestRun_StreamDecisionThroughSupportsStream`. It goes through the seam with `capturingProvider` (stream-capable) and a new send-only fake. All three cases pass before and after:
    - stream requested and supported: `Streaming request` / `Stream complete` labels, and `SendStream` is used
    - stream requested but unsupported: falls back to `Send`, with the `Sending request` / `Received response` labels
    - not requested: `Send`
  - Existing tests must pass: `go test -race -run 'TestRun_Streaming|TestRun_PreBuiltMessages_Streaming' ./pkg/runner`.
  - Verify: `go test -race ./pkg/runner/...`; `golangci-lint run ./pkg/runner/...`.

- [x] T8: runner model parsing switches to `provider.ParseModel` — **R2**. Budget: 30 min
  - Switch `pkg/runner/run.go:138` (Step 4 of `run`) to `provider.ParseModel`. Keep the same `ConfigError{Msg: "invalid model"}` and its position before `config.Load` and the dry-run return.
  - Switch the three runner tests (`pkg/runner/run_test.go:1739-1773`) to call `provider.ParseModel`; their assertions are unchanged.
  - No behaviour change, so no RED. The T6 malformed-model `DryRun` row covers the path.
  - Verify: `go test -race ./pkg/runner/...`; `golangci-lint run ./pkg/runner/...`.

- [x] T9: remove the runner `parseModel` copy — **R2**. Budget: 30 min
  - Depends on reads: `pkg/runner/run.go:138` `run` Step 4, and the three tests at `pkg/runner/run_test.go:1740`, `:1750`, `:1761`. All are switched in T8, so this task runs after T8.
  - Remove the function at `pkg/runner/run.go:1147-1161`. The runner's own `mapProviderError` (`pkg/runner/run.go:1163`) stays.
  - Verify: `go test -race ./pkg/runner/...`; `golangci-lint run ./pkg/runner/...`; `rg -n 'func parseModel' pkg/runner` is empty.

### S3 — Nested path (R7 nested, R9)

After T5c. Runs in parallel with S2 and S4. Touches only `internal/tool`; the `pkg/runner` parity tests are used read-only for evidence. Nested `[retry]` stays parked (P-B2). Planned order: T10b → T10a → T11. T10b is test-only, so it lands first as a safety net.

- [x] T10: nested path uses `Open` (parent; split below) — **R9, R7 nested, R2 nested**
  - [x] T10b: nested characterization tests (test-only, before the switch) — **R9**. Budget: 30 min
    - Every test here passes before and after T10a. Record the passing run before T10a. In `internal/tool/call_agent_open_test.go`:
      - `TestExecuteCallAgent_ConfigFileFallback`: no env, and `GlobalConfig.Providers["anthropic"]` holds a key and an `httptest` base URL; the request reaches the server with that key. Separate rows: env set (env wins) and env empty (config applies).
      - `TestExecuteCallAgent_OllamaNoKey`: ollama with no key anywhere, and `AXE_OLLAMA_BASE_URL` pointing at an `httptest` Ollama server; it succeeds. Rows: populated empty `GlobalConfig`, and nil `GlobalConfig` (env-only resolution, no panic).
      - `TestExecuteCallAgent_NilGlobalConfigEnvOnly`: nil `GlobalConfig` with the env key and base URL succeeds without a panic. With no env, it gives the missing-key text.
    - No nested retry test is added (P-B2; spec R9 says no new pin).
    - Verify: `go test -race ./internal/tool/...`; `golangci-lint run ./internal/tool/...`.
  - [x] T10a: switch `ExecuteCallAgent` to `Open` — **R9, R7**. Budget: 30 min
    - Test first, in `internal/tool/call_agent_open_test.go`:
      - RED: `TestExecuteCallAgent_OpenRouterAttribution`. An `httptest` OpenRouter server, with env-over-config rows for `AXE_OPENROUTER_REFERER`, `AXE_OPENROUTER_TITLE` and `AXE_OPENROUTER_CATEGORIES` against `GlobalConfig.Providers["openrouter"]`. It fails before the switch, because sub-agents send no attribution today.
      - Characterization (pass before and after):
        - `TestExecuteCallAgent_MissingKeyText`: exact `Content` `Error: sub-agent "helper" failed - API key for provider "anthropic" is not configured (set ANTHROPIC_API_KEY or add to config.toml). You may retry or proceed without this result.`, with `IsError` true.
        - `TestExecuteCallAgent_MissingRegionText`: a bedrock sub-agent with `AWS_REGION`, `AWS_DEFAULT_REGION` and `AXE_BEDROCK_REGION` empty and a decoy `BEDROCK_API_KEY` set. Exact `Content` `Error: sub-agent "helper" failed - region for provider "bedrock" is not configured (set AWS_REGION or add to config.toml). You may retry or proceed without this result.`, with `IsError` true. This matches today's wording (`internal/tool/tool.go:228-230`) and the probe output.
        - `TestExecuteCallAgent_UnknownProviderNoKey`: `failed to create provider for agent "helper": unsupported provider "groq": …`.
        - `TestExecuteCallAgent_MalformedModelText`: the `/` row from the probe.
    - In `internal/tool/tool.go: ExecuteCallAgent`:
      - Step 7 (`internal/tool/tool.go:158`) calls `provider.ParseModel`. The `invalid model for agent %q: …` wording and its position before workdir, files and skill stay the same.
      - Steps 9–10 (`internal/tool/tool.go:218-248`) keep the nil → `&config.GlobalConfig{}` conversion, then call `provider.Open(provider.Setup{Model: cfg.Model, Settings: globalCfg, Retry: provider.RetryConfig{Verbose: opts.Verbose, Stderr: opts.Stderr}})`. There are no overrides, and `MaxRetries` is zero per P-B2.
    - Map `*provider.SetupConfigError` → `errorResult(call.ID, agentName, err.Error(), opts)`, which is today's bare missing-key and missing-region text.
    - Map `*provider.SetupConstructError` → `errorResult(…, fmt.Sprintf("failed to create provider for agent %q: %s", agentName, ce.SafeMessage()), opts)`.
    - The `@anchor:provider:configuration` tag at `internal/tool/tool.go:225` goes away with the deleted block (R12).
    - Bedrock evidence, from existing tests that stay unchanged: `pkg/runner/bedrock_parity_test.go:481-487` (no path in the nested text), `pkg/runner/bedrock_parity_test.go:394-422` (invalid region), `pkg/runner/bedrock_parity_test.go:911-913` (one nested attempt).
    - Verify: `go test -race ./internal/tool/...`; separate evidence command `go test -race -run TestBedrock_AWSRunParity ./pkg/runner/` (the parity suite lives in `pkg/runner`, which this task does not touch); `golangci-lint run ./internal/tool/...`. `git diff --stat -- pkg/runner/bedrock_parity_test.go` must be empty.

- [x] T11: remove the tool `parseModel` copy — **R2**. Budget: 30 min
  - Depends on reads: `internal/tool/tool.go:158` `ExecuteCallAgent` Step 7, which T10a switches, so this task runs after T10a. No test calls the tool copy.
  - Remove the function at `internal/tool/tool.go:511-529`.
  - Verify: `go test -race ./internal/tool/...`; `golangci-lint run ./internal/tool/...`; `rg -n 'func parseModel' internal/tool` is empty.

### S4 — `gc` and `cmd` cleanup (R7 gc, R10, R5 gc)

After T5c. Runs in parallel with S2 and S3. Touches only `cmd`. D-B1 keeps exit 1 for a malformed model; D-B3 uses the main-path Bedrock form. Planned order: T12b → T12c → T12a → T13. T12b and T12c land first with no behaviour change; T12a holds the RED tests.

- [x] T12: `gc` uses `Open` (parent; split below) — **R10, R5, R7 gc**
  - [x] T12b: `gc` exit-code characterization tests (test-only, before the switch) — **R10**. Budget: 30 min
    - Every test here passes before and after T12a. Record the passing run before T12a. In `cmd/gc_open_test.go`, using the `cmd/gc_test.go` helpers:
      - `TestGC_MalformedModelExit1`: `--model /` → exit 1 after `Entries:` is printed (D-B1).
      - `TestGC_MissingKeyExit2`: the exact R4 text.
      - `TestGC_MissingRegionExit2`: bedrock with the AWS region env vars empty and a decoy key → the exact region text.
      - `TestGC_UnknownProviderExit1`: `groq/m` with no key → the unsupported text.
      - `TestGC_ConfigFileKeyAndBaseURLFallback`: the `config.toml` `[providers.anthropic]` key and base URL point at `startGCMockServer` with no env. Rows: env set (env wins) and env empty.
    - Verify: `go test -race ./cmd/...`; `golangci-lint run ./cmd/...`.
  - [x] T12c: `gc` owns its `Send` exit mapping (refactor, before the switch) — **R10**. Budget: 30 min
    - Add `cmd/gc.go: gcSendExitError(err error) error` with the body of today's `cmd/run.go: mapProviderError`: auth, rate limit, timeout, overloaded and server → 3; otherwise 1. Call it at `cmd/gc.go:168`.
    - No behaviour change, so no RED. Test first: `cmd/gc_open_test.go: TestGCSendExitError`, a table over each `provider.ErrorCategory` plus a non-provider error. Expected codes come from today's `mapProviderError` (`cmd/run.go:262-276`), and the test passes before and after.
    - `cmd/gc_test.go` must pass unchanged: `go test -race -run 'TestGC_' ./cmd`.
    - Verify: `go test -race ./cmd/...`; `golangci-lint run ./cmd/...`.
  - [x] T12a: switch `runSingleAgentGC` to `Open` — **R10, R5, R7 (gc)**. Budget: 30 min
    - Test first in `cmd/gc_open_test.go`. All three tests are RED before this change:
      - `TestGC_RetryHonoured`: an `httptest` server returns 500 once, then success. The agent sets `[retry] max_retries = 1`, `backoff = "fixed"`, `initial_delay_ms = 1`. The server sees 2 requests and gc exits 0. Rows with `max_retries = 0` and with `[retry]` omitted see 1 request and exit 3. RED because gc has no retry today.
      - `TestGC_OpenRouterAttribution`: `AXE_OPENROUTER_BASE_URL` points at an `httptest` server, and env-over-config rows assert the `HTTP-Referer`, `X-OpenRouter-Title` and `X-OpenRouter-Categories` headers. RED because gc sends no attribution today.
      - `TestGC_BedrockSetupGuidance` (D-B3): `AWS_REGION=us-west-2`; `t.Setenv` clears `AWS_ACCESS_KEY_ID`, `AWS_SECRET_ACCESS_KEY`, `AWS_SESSION_TOKEN` and `AWS_PROFILE`; `HOME=t.TempDir()`. Rows:
        - `AWS_SHARED_CREDENTIALS_FILE` set to a missing temp file: exit 1; the error contains the guidance phrase `if AWS_SHARED_CREDENTIALS_FILE is set, correct or unset it` and the file path. RED.
        - missing profile: exit 1; guidance plus `profile "nonexistent" not found or missing credentials` exactly once. RED.
        - `AWS_REGION=us_east_1`: exit 1; the invalid-region diagnostic, not doubled. Passes before and after.
    - In `cmd/gc.go: runSingleAgentGC`:
      - Step 6 (`cmd/gc.go:119`) calls `provider.ParseModel` and still exits 1 after printing the entry count (D-B1).
      - Steps 7–8 (`cmd/gc.go:124-152`) keep `config.Load` (exit 2), then call `provider.Open(provider.Setup{Model: modelStr, Settings: globalCfg, Retry: provider.RetryConfig{MaxRetries: cfg.Retry.MaxRetries, Backoff: cfg.Retry.Backoff, InitialDelayMs: cfg.Retry.InitialDelayMs, MaxDelayMs: cfg.Retry.MaxDelayMs, Verbose: false, Stderr: cmd.ErrOrStderr()}})`. There are no overrides.
    - Map `*provider.SetupConfigError` → `&ExitError{Code: 2, Err: err}` and `*provider.SetupConstructError` → `&ExitError{Code: 1, Err: err}`. The second carries the prefix and the underlying error (D-B3).
    - T12b's tests and `cmd/gc_test.go` must pass unchanged: `go test -race -run 'TestGC_' ./cmd`.
    - Verify: `go test -race ./cmd/...`; `golangci-lint run ./cmd/...`.

- [x] T13: delete the two cmd copies (parseModel and mapProviderError in cmd/run.go) — **R10, R2**. Budget: 30 min
  - Depends on reads: `cmd/gc.go:119` (`runSingleAgentGC` reads `parseModel`; switched in T12a) and `cmd/gc.go:168` (`runSingleAgentGC` reads `mapProviderError`; switched in T12c). This task runs after T12a and T12c. No other reader and no test exists (rg above).
  - Delete the line ranges `cmd/run.go:242-260` (parseModel) and `cmd/run.go:262-276` (mapProviderError). `mapRunnerError` (`cmd/run.go:224-240`) stays. Drop any imports left unused.
  - Verify: `go test -race ./cmd/...`; `golangci-lint run ./cmd/...`; `rg -n 'func (parseModel|mapProviderError)' cmd` is empty.

### S5 — Docs, CHANGELOG, anchors, final gates (R11–R14)

T14 can be drafted alongside S2–S4 once S1 is done. Check it against the integrated result before T15.

- [x] T14: docs, CHANGELOG and `TAGS.md` — **R12, R13**. Budget: 30 min
  - `CHANGELOG.md` `[Unreleased]` → `### Fixed` gains three entries:
    - `axe gc` honours the collected agent's `[retry]`.
    - Sub-agents and `axe gc` send OpenRouter attribution (`AXE_OPENROUTER_REFERER`/`TITLE`/`CATEGORIES` or `[providers.openrouter]`).
    - Main Run (`axe run` and `pkg/runner`) and `axe gc` Bedrock setup failures include the setup guidance and keep the underlying detail (D-B3).
  - `docs/src/providers.md`:
    - In the AWS Bedrock section, state that setup guidance appears on `axe run`, sub-agents and `axe gc`, and that only nested (sub-agent) results omit credential-file details.
    - Add an OpenRouter attribution subsection that lists `AXE_OPENROUTER_REFERER`, `AXE_OPENROUTER_TITLE` and `AXE_OPENROUTER_CATEGORIES`, then the `[providers.openrouter]` `referer`, `title` and `categories` entries, in env-over-config order (`internal/config/config.go:148-191`). It applies to `axe run`, sub-agents and `axe gc`.
  - `docs/src/configuration/retry.md`: `[retry]` applies to the agent's own top-level runs and under `axe gc`, and not yet to sub-agent runs.
  - No doc claims new exit codes, keys or flags.
  - `TAGS.md` `provider` surface line: replace "safe Nested credential diagnostics" with wording that covers per-path Bedrock setup guidance, for example "Bedrock setup guidance (path-free for Nested results)". Then run the discovery command: it must list the `Open` entry anchor and the `descriptors` configuration anchor, and must not list either removed site (`internal/config/config.go:59`; `internal/tool/tool.go:225`). Keep the `BedrockSetupDiagnostic` policy anchor and update its context only if the scope wording changed.
  - Verify: `~/.agents/scripts/docs-lint --since e346f12` exits 0. `mdbook build docs/` if `mdbook` is installed; otherwise report it as not run with that reason.

- [x] T15: integrated assertion audit and milestone gates — **R11, R14**. Budget: 30 min
  - R11 audit: in `git diff e346f12 -- '*_test.go'`, every removed or changed line is either a call-shape change at a seam user (table above), the `provider.ParseModel` switch in `pkg/runner/run_test.go:1739-1773`, or one of the two approved rewrites. `pkg/runner/bedrock_parity_test.go`, `cmd/gc_test.go`, `internal/provider/registry_test.go` and `internal/config/config_test.go` have no diff. Any other assertion change is a blocker: stop and report.
  - The R1 acceptance `rg` from T4 lists provider names only in `internal/provider/descriptors.go` (plus the SigV4 service name).
  - Unchanged-test spot checks:
    - `go test -race -run 'TestRun_UnsupportedProvider' ./cmd` (`cmd/run_test.go:145`)
    - `go test -race -run 'TestIntegration_RetrySuccess_After429' ./cmd`
    - `go test -race -run 'TestNew_UnsupportedProvider_ErrorMessage' ./internal/provider`
  - Gates (R14), in order, recording each command's exit status:
    1. `go test -race ./...` (declared gate in `.agents/factory-gates.json`)
    2. `golangci-lint run` (declared gate)
    3. `make apidiff`, which must report no change to `pkg/runner`
    4. `.agents/scripts/ci-check integrity` (gofmt, `go mod verify`, `go mod tidy -diff`)
    5. `.agents/scripts/ci-check vet`
    6. `.agents/scripts/ci-check build`
  - `.agents/scripts/ci-check` offers `test|build|vet|integrity`. Its `test` subcommand is `go test -race -v ./...`, the same suite as gate 1, so it may be skipped as a duplicate; say so. Gates not run must be named with their reason. Docker smoke, actionlint and the Python helper tests apply only to workflow or script changes, and this milestone changes neither. `mdbook` follows T14.
  - (Superseded by T16.) The milestone checkbox stayed unchecked until P-B2 was resolved (see `docs/plans/054_agent_run_milestones_parked.md`).
- [ ] T16: nested `[retry]` after P1 approval — **R11** (P-B2 resolved 2026-11-29). Budget: 20 min
  - RED: in `pkg/runner/bedrock_parity_test.go`, nested attempts equal `tt.mainAttempts` (approved rewrite 911-913), and the nested `cancellation_after_request` text has no `timeout:` prefix (approved by Jaron for 001). With the old nested `Open` call, `go test -race -run 'TestBedrock_AWSRunParity/failure_boundaries/nested' ./pkg/runner` fails.
  - GREEN: `internal/tool/tool.go` Step 10 passes `cfg.Retry.ProviderRetry(opts.Verbose, opts.Stderr)` to `provider.Open`; update its `@anchor:provider:configuration` context.
  - Docs: `docs/src/configuration/retry.md:5` and a CHANGELOG Fixed entry; `retry_attempts` docs say sub-agent retries are not counted.
  - Tests: `TestExecuteCallAgent_NestedRetry` (`[retry]` omitted, `max_retries = 0`, `max_retries = 1`) and `nested/accepted_then_lost_without_retries`.
  - Gates: `go test -race ./pkg/runner ./internal/tool`, then the full T15 gate list.

## Requirement mapping

| Requirement | Tasks |
|---|---|
| R1 | T2, T3, T4 |
| R2 | T1, T6 (DryRun row), T8, T9, T10a, T11, T12a, T12b, T13 |
| R3 | T5a |
| R4 | T5b; path checks in T6, T10a, T12b |
| R5 | T5c; `gc` in T12a; nested zero config in T10a (P-B2) |
| R6 | T7 |
| R7 | T5b; main T6b; nested T10a; `gc` T12a |
| R8 | T6a, T6, T6b |
| R9 | T10a, T10b |
| R10 | T12b, T12c, T12a, T13 |
| R11 | every task; audited in T15 |
| R12 | T2, T4, T5c, T10a, T14 |
| R13 | T14 |
| R14 | T15 |

## Ordering and parallel work

1. **S1, in order with one parallel pair:** T1 ∥ T2, which touch disjoint files (`model.go` vs `descriptors.go`/`registry.go`). Then T3 (after T2). Then T4 (after T2 and T3). Then T5a (after T1 and T4). Then T5b, then T5c.
2. **After T5c, three parallel lanes** with disjoint packages:
   - S2 (`pkg/runner`): T6a → T6 → T6b → T7 → T8 → T9. All of these edit `pkg/runner/run.go`, so they run in sequence. T6b must follow T6 so that its RED is observed.
   - S3 (`internal/tool`): T10b → T10a → T11.
   - S4 (`cmd`): T12b → T12c → T12a → T13. T12b and T12c can swap order, but both must come before T12a.
3. **T14** can be drafted any time after T5c, alongside the lanes, and finalized after S2–S4 are done.
4. **T15** runs last, after every other task.

T6a, T6, T10a, T12c and T12a do not edit `internal/provider`. If a lane finds an `Open` defect, it goes back to S1 as a fix task rather than being patched in a lane.

## Blockers

- **None new.** Unresolved acceptance behaviour: none. Every probe has an unambiguous spec-expected result. Unassigned caller updates: none.
- **P-B2 resolved 2026-11-29.** Jaron approved the nested cancellation text; T16 builds nested `[retry]` (`docs/plans/054_agent_run_milestones_parked.md`).
- **Stop rule:** if any task needs an assertion change outside the approved table, it becomes a blocker. Stop and report the site and reason.
