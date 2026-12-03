# Milestone 002: `runner.Run` is a thin adapter over `internal/agentrun` — implementation checklist

## Context summary

The main Agent Run engine lives inside `pkg/runner/run.go` as one 780-line function, `run` (`pkg/runner/run.go:67`), plus helpers such as the 19-parameter `executeToolCalls` (`pkg/runner/run.go:966`). Milestone 002 moves that engine into a new internal package, `internal/agentrun`, with `Run(ctx, Spec) Outcome` and `Plan(Spec) (DryRunInfo, error)`. `runner.Run` becomes an adapter: it builds the `Spec` from `Options`, writes stdout or JSON, and maps the `Outcome` cause and error back to today's `ConfigError`, `RuntimeError` and `BudgetExceededError`. This is a pure refactor. Every observable result of `runner.Run` and `axe run` stays byte-identical: stdout, `--json` fields, error types and texts, exit codes, files written, provider and MCP requests, and pinned stderr lines. `call_agent` still runs through the old engine (`tool.ExecuteCallAgent`). Nested runs get no fake-provider seam until 003. Ceilings (004), nested cause text (005) and artifacts at every depth (006) are out of scope. Moved tests keep every assertion. Assertions on adapter-owned facts stay in `pkg/runner` (split rule R10.4). `make apidiff` and a full apidiff of `pkg/runner` from `6baadba` stay clean. Decisions D1–D12 in the [spec](054_agent_run_002_spec.md) are settled and are not re-evaluated here.

## Execution and evidence rules

- **Base.** Checklist written at HEAD `b098dbd`. `git diff --stat 6baadba HEAD -- '*.go'` is empty, so every line citation below is valid at `6baadba` too.
- **Per-task gate.** Per-task gate: run `go test -race` only on the packages this change touched, derived before commit. Do not run `go test -race ./...`; the Factory completion gate runs it.
  - Each task also runs `gofmt -l` on its changed files and `golangci-lint run` on the packages it touched.
  - Each task lists its package set. A task may also list targeted evidence runs in packages it does not touch, for example `cmd`, because the spec's acceptance names those tests.
- **Seams (from the spec's acceptance boundaries; confirmed, no further confirmation needed):**
  - `internal/agentrun`: `Run`, `Plan`, `DrainEventStream` and `ValidateMessages`. The provider comes from scripted fakes through `Spec.Construct`. A real provider built through `Spec.Construct` against the existing `testutil` mock is used only where an assertion reads the mock's request bodies or headers, or where the fixtures are literal provider wire bodies whose parsing the assertions test (amended D11; today only `TestRun_CacheUsageBoundaries`, copied in T8a).
  - `pkg/runner`: public `Run`, and the package seam `run(ctx, Options, construct)` (D8), with `testutil.NewMockLLMServer` and the existing helpers.
  - `cmd`: `rootCmd.Execute()`, unchanged and read-only (zero diff).
  - Do not mock internal collaborators. Do not add production injection points beyond `Spec.Construct`.
- **Test-first.** A task that adds behaviour to `internal/agentrun` first lands its driver tests against a stub, then records the RED run. A RED must fail on behaviour, not on compilation: for example, a stub `Run` that returns a zero `Outcome`, or a stub `Plan` that returns a zero `DryRunInfo`. Only then does the task implement.
  - Characterization tests (T3, T6a, T6b) pin today's behaviour through `runner.Run` before the engine moves. Record that they passed before the switch (T4 or T11).
  - Pure refactor steps (T1's delegation, T4, T5, T11) have no RED. Their evidence is the unchanged existing tests, named per task.
- **Drivers are copies; S3 completes the moves.** In S1 and S2, each engine piece is driven by `internal/agentrun` copies of the Move-set tests that exercise it, converted under R10 rules 1–3. The `pkg/runner` originals stay unchanged until the adapter switch (T11), so they keep guarding the old engine and then the adapter. S3 completes each move: it takes out the `pkg/runner` original, or trims it to the adapter-owned assertions (rule 4). Every original assertion therefore exists at least once at every commit.
- **Assertion discipline (R10, human checkpoint).** No assertion that pins current behaviour may change. Allowed are only:
  - the entry-call and observed-value rewrites in R10 rules 2–3;
  - the rule-4 splits listed in T13–T17;
  - additions.
  - **Any other assertion change is a blocker.** Stop the milestone and report the site and reason; do not rewrite.
- **Anchors.** Follow `TAGS.md`. Discovery command: `git grep -n -I -F -e '@anchor:' -- . ':(exclude,glob)**/*.[mM][dD]' ':(exclude,glob)**/*.[mM][aA][rR][kK][dD][oO][wW][nN]'`.
- **No `.mem/` corpus** exists, so no project memory record is updated.
- **Test-name patterns** given to `go test` in this checklist name only tests that exist at the base. New tests are run by package, because `internal/agentrun` does not exist yet.

### Design choices fixed by this checklist (within the spec's decided interface)

These names are binding so that parallel lanes agree. All are in `internal/agentrun` (internal; not covered by apidiff) unless stated.

- **Files.**
  - `spec.go`: `Spec`, `Cause`, `Failure`, `Outcome`, `DryRunInfo`, `CallRecord`, `BudgetState`, and the hook and observer types.
  - `messages.go`: `ValidateMessages`, `firstUserMessageContent`.
  - `prepare.go`: `prepare`, `paramsLine`.
  - `plan.go`: `Plan`.
  - `run.go`: `Run`, the single-shot path and the turn loop, `writeReportedCacheCounts`, the Outcome build and the memory save.
  - `stream.go`: `DrainEventStream`.
  - `dispatch.go`: `runState`, `(*runState).executeToolCalls`, `dispatchMCPToolCall`, `callToolHook`, `callToolObserver`.
  - `mcp.go`: `connectMCP`.
- **`Cause`** is `type Cause string` with `CauseOK = "ok"`, `CauseCeiling = "ceiling"`, `CauseConfig = "config"`, `CauseRuntime = "runtime"` and `CauseCancelled = "cancelled"`. `CauseCancelled` is declared but never produced in 002 (D3).
- **`Failure`** is `struct{ Cause Cause; Msg string; Err error; ProviderCall bool }`.
  - `Error()` returns `Msg + ": " + Err.Error()` when `Err` is non-nil, else `Msg`. `Unwrap()` returns `Err`.
  - `ProviderCall` is true only for an error returned by `Send`, `SendStream` or `DrainEventStream`. Then `Err` is the unmapped provider error and `Msg` is empty (D4).
  - Every other failure carries today's `Msg` and wrapped `Err` exactly as the `ConfigError` or `RuntimeError` literal at its step in `pkg/runner/run.go` does today.
- **`Spec`** has one field per R2 row:
  - `AgentName string`, `AgentsDirs []string`;
  - `Model`, `Skill`, `Workdir string`;
  - `Prompt string`, `Stdin io.Reader`, `Messages []provider.Message`;
  - `Timeout int`, `MaxTokens *int`, `MaxTurns int`;
  - `Tools []string`, `MCPServers []agent.MCPServerConfig`;
  - `APIKey`, `BaseURL string`, `Stream bool`;
  - `ArtifactDir string`, `KeepArtifacts bool`;
  - `ToolHook ToolHook`, `ToolObserver ToolObserver`;
  - `Verbose bool`, `Stderr io.Writer`, `StreamWriter io.Writer`;
  - `Construct func(provider.Resolved) (provider.Provider, error)`.

  No Ceilings field (D5). A nil `Stderr` means `os.Stderr`. A nil `StreamWriter` means no incremental text and nothing else (R1). The validation texts keep the literal `Options.` names (`Options.MCPServers`, `Options.Tools[%d]`, `Options.MaxTurns`) because they are today's error text.
- **`Outcome`** fields:
  - `Text string`, `Cause Cause`, `Err *Failure` (nil for `ok` and `ceiling`);
  - `Model`, `StopReason`, `CacheStatus string`;
  - `InputTokens`, `OutputTokens`, `CacheReadTokens`, `CacheWriteTokens int`, `Cost float64`;
  - `ToolCalls int`, `Calls []CallRecord`, `Messages []provider.Message`, `RetryAttempts int`;
  - `Artifacts []artifact.Entry`: nil when the artifact system is inactive, non-nil when active even if empty;
  - `Budget BudgetState{Max, Used int; Exceeded bool}`;
  - `Streamed bool`: true when text was already written to `StreamWriter`.
- **`CallRecord`** is `{Name string; Arguments map[string]string; Output string; IsError bool; Turn int; Duration time.Duration}`. It is recorded for every call in the turn, including hook-denied and stubbed calls (`TestToolHookErrorDenies` expects one `ToolCallDetails` entry for a denied call), with untruncated output. Unlike today, it is not limited to JSON runs; the adapter decides what to expose.
- **`DryRunInfo`** has exactly the 19 fields of `runner.DryRunInfo` (`pkg/runner/result.go:30`), with the same names and types.
- **Hook and observer types** mirror `pkg/runner/hook.go:13-69` one to one: `ToolCall`, `ToolAction` (`ToolAllow = "allow"`, `ToolDeny = "deny"`, `ToolStub = "stub"`), `ToolDecision`, `ToolHook`, `ToolEvent` and `ToolObserver`. The fixed deny text `tool call denied by host policy` and the observer panic line `Warning: tool observer panicked` live in `dispatch.go`.
- **No package-level `var`** in non-test `internal/agentrun` files (R1, R9). `validRoles` becomes a `switch` inside `validRole(role string) bool`. The hook panic is recorded with an `errors.New` value created inside the deferred recover, not a package sentinel.
- **`runState`** holds what the 19 parameters of `executeToolCalls` (`pkg/runner/run.go:966`) carry today:
  - `cfg`, `globalCfg`, `registry`, `mcpRouter`;
  - `depth`, `maxDepth`, `parallel`, `verbose`, `stderr`, `workdir`;
  - `budgetTracker`, `agentsDirs`, `artifactDir`, `artifactTracker`, `hook`.

  It is built once per `Run`. `(*runState).executeToolCalls(ctx, calls []provider.ToolCall) ([]toolExecResult, *Failure)` builds `tool.ExecuteOptions` and `tool.ExecContext` with today's values (`pkg/runner/run.go:974-1001`), as D6 requires.
  - Fields land with their first use, so `unused` stays quiet: T8a adds `cfg`, `registry`, `verbose`, `stderr`, `workdir`, `artifactDir` and `artifactTracker` (the `tool.ExecContext` inputs); T8b adds `parallel`, `globalCfg`, `depth`, `maxDepth`, `budgetTracker` and `agentsDirs` (the `tool.ExecuteOptions` inputs); T9 adds `mcpRouter`; T10a adds `hook`.
  - The same rule holds for the unexported constants: the deny text lands in T10a and the observer panic line in T10b.
- **Adapter functions** live in `pkg/runner/run.go`, which stays the public adapter:
  - `run(ctx, opts, construct)` is the adapter body and keeps its signature (D8);
  - `specFromOptions(opts Options, construct func(provider.Resolved) (provider.Provider, error)) agentrun.Spec`;
  - `hookFromOptions(ToolHook) agentrun.ToolHook` and `observerFromOptions(ToolObserver) agentrun.ToolObserver`. Each returns nil for a nil input;
  - `dryRunInfoFromPlan(agentrun.DryRunInfo) *DryRunInfo`;
  - `resultFromOutcome(o agentrun.Outcome, opts Options, start time.Time) *Result`;
  - `failureError(*agentrun.Failure) error`.

  `drainEventStream` (`pkg/runner/run.go:874`) stays as a one-line forwarder to `agentrun.DrainEventStream` with today's signature (D8). `validateMessages` (`pkg/runner/messages.go:19`) delegates (D2).
- **Hook conversion.** The `pkg/runner` closure calls the public hook with `ToolCall{ID, Name, Arguments}` built from the internal call. The internal call's `Arguments` map is already the fresh copy that `agentrun.callToolHook` makes, and `agentrun.callToolHook` also recovers a panic raised inside the public hook. The decision converts with `agentrun.ToolAction(d.Action)`, so unknown and empty actions pass through and are denied inside `agentrun`. The observer closure converts `ToolEvent` field by field. A panic there is recovered by `agentrun.callToolObserver`.
- **Import direction.** `internal/agentrun` imports `internal/agent`, `artifact`, `budget`, `config`, `envinterp`, `mcpclient`, `memory`, `provider`, `resolve`, `tool`, `toolname` and `xdg`. It never imports `pkg/runner`.
- **Test helpers in `internal/agentrun`** (rule 6 copies). Each lands in the task of its first caller and never earlier, because `unused` also checks test files:

  | Helper | File | Lands in | First caller |
  |---|---|---|---|
  | `setupTestEnv`, `newMockStdoutStderr` | `helpers_test.go` | T2 | T2 copy of `TestRun_ParamsOutput`; `TestPlan_FailurePrecedence` |
  | `capturingProvider`, `nopCloser`, `makeStream` | `helpers_test.go` | T2 | T2 copy of `TestRun_ParamsOutput` (`capturingProvider.SendStream` calls `makeStream`) |
  | `newMCPServersTestServer`, `mcpServersRecorder` | `mcp_servers_test.go` (created by T2 with only these helpers) | T2 | `TestPlan_NoCredentialsNoSideEffects` (asserts the recorder count stays 0) |
  | `scriptedProvider` (Send-only: mutex, queue of `*provider.Response` or errors, recorded `[]provider.Request`, `RequestCount()`) | `helpers_test.go` | T7a | `TestRun_ConcurrentRunsUseOwnProviders` |
  | `scriptedStreamProvider` (embeds `scriptedProvider`, adds `SendStream` from queued event slices) | `helpers_test.go` | T7a | `TestRun_NilWritersStillStream` |
  | `hookTestToolResult` (returns `provider.ToolResult`) | `helpers_test.go` | T9 | T9 copy of `TestMCPServers_EmptySliceUnchanged` (live part, `pkg/runner/mcp_servers_test.go:471`) |
  | `newHookTestMCPServer`, `runHookTestMCP` | `hook_mcp_test.go` | T10a | T10a copies of `TestToolHookMCP*` |
  | `errStream` | `stream_test.go` | T12 | T12 copy of `TestDrainEventStream_MidStreamError` |

## Phase 2 gate: changed signatures and complete caller lists

Searches ran repository-wide at HEAD `b098dbd` with `rg -n '<pattern>' --glob '*.go'`, tests included. Patterns: `drainEventStream\(`, `[^.A-Za-z]run\(ctx|[^.A-Za-z]run\(context`, `executeToolCalls\(`, `dispatchMCPToolCall\(`, `callToolHook\(`, `callToolObserver\(`, `writeReportedCacheCounts\(`, `toolExecResult`, `defaultUserMessage`, `defaultMaxConversationTurns`, `firstUserMessageContent\(`, `validRoles`, `errHookPanic`, `toolDenyText`, `mcpServerConfigs\(`, `toProviderMessages\(`, `fromProviderMessages\(`, `truncateOutput\(`, `mapProviderError\(`, `validateMessages\(`, `ExecuteCallAgent\(`. No exported `pkg/runner` signature changes.

| Symbol | Change | Callers (file: function, line) | Task |
|---|---|---|---|
| `run` (`pkg/runner/run.go:67`) | Signature kept; body becomes the adapter (dry run in T4, live in T11) | `pkg/runner/run.go:49` `Run` | T4, T11 (unchanged call) |
| | | `pkg/runner/run_test.go:104`, `pkg/runner/run_test.go:165`, `pkg/runner/run_test.go:226` (`TestRun_ReasoningEffort`, `TestRun_ParamsOutput`, `TestRun_TemperaturePresence`) | unchanged until S3. T13 takes out the first and third and keeps `:165` in the trimmed `TestRun_ParamsOutput` |
| | | `pkg/runner/credentials_option_test.go:205`, `pkg/runner/credentials_option_test.go:245`, `pkg/runner/provider_open_test.go:45`, `pkg/runner/provider_open_test.go:191`, `pkg/runner/provider_open_test.go:209`, `pkg/runner/provider_open_test.go:361`, `pkg/runner/large_integer_args_test.go:400` | zero diff; must pass after T4 and T11 |
| `drainEventStream` (`pkg/runner/run.go:874`) | Signature kept; becomes a forwarder | `pkg/runner/run.go:569` (inside `run`) | T5 keeps the call; T11 takes it out with the loop |
| | | `pkg/runner/stream_test.go:54`, `:84`, `:116`, `:142`, `:163`, `:181`, `:197`, `:211`, `:231`, `:254`, `:322` | T12 moves them to `agentrun.DrainEventStream` |
| | | `pkg/runner/large_integer_args_test.go:665`, `:688`, `:990`, `:1372`, `:1390` | zero diff; reach the forwarder |
| `validateMessages` (`pkg/runner/messages.go:19`) | Signature kept; delegates to `agentrun.ValidateMessages` | `pkg/runner/run.go:292` (`run` live path) | T1 (unchanged call); T11 takes out the call (validation runs inside `agentrun.Run`) |
| | | `pkg/runner/messages_test.go:152-304` (`TestValidateMessages_*`) | zero diff |
| `validRoles` (`pkg/runner/messages.go:11`) | Leaves `pkg/runner`; becomes `agentrun.validRole` | `pkg/runner/messages.go:23` `validateMessages` | T1 (same task as the delegation) |
| `firstUserMessageContent` (`pkg/runner/messages.go:69`) | Leaves `pkg/runner`; `agentrun` copy on `provider.Message` | `pkg/runner/run.go:833` `run` | copy added T7b; runner copy goes in T11 |
| `executeToolCalls` (`pkg/runner/run.go:966`) | Leaves `pkg/runner`; becomes `(*runState).executeToolCalls` | `pkg/runner/run.go:690` `run` | T8a/T8b add the method; T11 takes out the runner function |
| `dispatchMCPToolCall` (`pkg/runner/run.go:1095`) | Moves | `pkg/runner/run.go:1044`, `pkg/runner/run.go:1072` (`executeToolCalls`) | T9 adds; T11 |
| `callToolHook` (`pkg/runner/hook.go:71`) | Moves | `pkg/runner/run.go:1007` (`executeToolCalls`) | T10a adds; T11 |
| `errHookPanic` (`pkg/runner/hook.go:11`), `toolDenyText` (`pkg/runner/hook.go:9`) | Move (no package `var` in `agentrun`) | `pkg/runner/hook.go:80`; `pkg/runner/run.go:1014` | T10a adds; T11 |
| `callToolObserver` (`pkg/runner/run.go:847`) | Moves | `pkg/runner/run.go:710` `run` | T10b adds; T11 |
| `writeReportedCacheCounts` (`pkg/runner/run.go:859`) | Moves | `pkg/runner/run.go:614`, `pkg/runner/run.go:759` `run` | T7b adds; T11 |
| `toolExecResult` (`pkg/runner/run.go:41`) | Moves | `pkg/runner/run.go:967`, `:1029`, `:1055`, `:1060`, `:1083` | T8a adds; T11 |
| `defaultUserMessage` (`pkg/runner/run.go:34`) | Moves | `pkg/runner/run.go:302` `run` | T2 adds the `agentrun` constant (`Plan` needs it); T11 takes out the runner one |
| `defaultMaxConversationTurns` (`pkg/runner/run.go:37`) | Moves | `pkg/runner/run.go:136` `run` | T8a adds (first use); T11 |
| `mcpServerConfigs` (`pkg/runner/run.go:52`) | Kept; used by `specFromOptions` | `pkg/runner/run.go:98`, `pkg/runner/run.go:121` `run` | T4 adds the adapter call; T11 takes out the two engine calls |
| `toProviderMessages` (`pkg/runner/messages.go:112`) | Kept | `pkg/runner/run.go:413` (inside `run`), and the tests at `pkg/runner/messages_test.go:78`, `:141` | T1 and T4 add adapter calls; T11 takes out the call inside `run` |
| `fromProviderMessages` (`pkg/runner/messages.go:79`) | Kept | `pkg/runner/run.go:791` `run` | T11 moves the call into `resultFromOutcome` |
| `truncateOutput` (`pkg/runner/run.go:1108`) | Kept | `pkg/runner/run.go:723`; `pkg/runner/truncate_test.go:59` | T11 moves the call into `resultFromOutcome` |
| `mapProviderError` (`pkg/runner/run.go:1119`) | Kept, the only mapping (D4) | `pkg/runner/run.go:590`, `pkg/runner/run.go:646`; `pkg/runner/run_test.go:1777`, `:1788`, `:1796`, `:1804`, `:1812` | T11 moves the calls into `failureError` |
| `tool.ExecuteCallAgent` (`internal/tool/tool.go:91`) | Unchanged (D6) | `pkg/runner/run.go:1046`, `pkg/runner/run.go:1074`; `internal/tool/tool.go:448` | T8b adds the `agentrun` callers; T11 takes out the runner ones; `internal/tool` zero diff |
| `provider.Open` (`internal/provider/open.go:46`) | Unchanged | `pkg/runner/run.go:388` `run` | T7a adds the `agentrun` caller; T11 takes out the runner one with its anchor |
| `agentrun.Run`, `Plan`, `DrainEventStream`, `ValidateMessages`, `Spec`, `Outcome` and the other types | New (internal) | `pkg/runner` adapter only | T1, T2, T5, T7a |

No caller is unassigned.

## Phase 2 gate: extreme-input probes

The probes are read-only against HEAD `b098dbd`. `go test -overlay` adds one scratch test file, `pkg/runner/zz_probe_test.go`, so no repository file was written, and `git status --porcelain` stayed empty. Probe file: `/tmp/claude-1001/-home-jaron-dev-axe-20261126-arch-improve/2ae59032-48fc-408e-ab8c-c430d7dcaf7a/scratchpad/probe002/overlay/zz_probe_test.go`. It ran with the `run` seam and a failing constructor, so dry runs prove no provider was built.

| Input | Observed today | Spec-expected after 002 | Pinned by |
|---|---|---|---|
| `Timeout` 0, TOML unset / TOML 7 / TOML 7 with option 9 / option -1 | `DryRunInfo.Timeout` 120 / 7 / 9 / 120 | Unchanged (R2) | T3 `TestOptionsMapping_Timeout`; cmd `TestRun_TimeoutPrecedence` |
| `MaxTokens` nil vs pointer to 0, TOML `max_tokens = 5`, response 10+10 tokens | nil: dry `Budget` 5; live `*BudgetExceededError` `budget exceeded: used 20 of 5 tokens; …`, stderr `budget exceeded: used 20 of 5 tokens`. Pointer to 0: dry `Budget` 0; live nil error, no stderr line | Unchanged (R2, edge "`MaxTokens` explicit 0 versus nil") | T3 `TestOptionsMapping_MaxTokens`; T6a ceiling row |
| `Messages` nil vs `[]Message{}` with `Prompt` "hello" | Both: `UserMessage` "hello", `MessageCount` 0 | Unchanged | T3 `TestOptionsMapping_Messages`; moved `TestRun_PreBuiltMessages_EmptySlice_FallsBackToPrompt` |
| `Prompt` "" and whitespace-only `"   \n\t"` | Default user message | Unchanged | T3; cmd `TestRun_PromptFlag` |
| `Prompt` of 1 MiB | `UserMessage` length 1048576, not the default | Unchanged; no truncation | T2 `TestPlan_FailurePrecedence` long-prompt row |
| `MaxTurns` -1 (dry run) | `*ConfigError` `Options.MaxTurns must be non-negative, got -1` | Unchanged, live and dry | T2; `TestMaxTurnsOption_NegativeConfigError` |
| `Tools` nil / `[]string{}` / `{"write_file"}` / `{""}`, TOML `["read_file"]` | `[read_file]` / `[]` / `[write_file]` / `*ConfigError` `unknown tool "" in Options.Tools[0]` | Unchanged | T2, T3 `TestOptionsMapping_Tools`; `TestTools_UnknownNameConfigError` |
| `Stream` false with TOML `stream = true` / true with TOML unset / both false | `DryRunInfo.Stream` true / true / false | Unchanged | T3 `TestOptionsMapping_Stream` |
| `MCPServers` nil vs `[]MCPServer{}`, no TOML servers | `DryRunInfo.MCPServers` `[]string{}` for both | Unchanged | T3 `TestOptionsMapping_MCPServers`; `TestMCPServers_EmptySliceUnchanged` (moved and split) |
| `AgentName` of 4096 bytes | `*ConfigError` beginning `failed to load agent: failed to parse ag` (8341 bytes) | Unchanged type and prefix | T2 long-name row |
| Malformed model `/` with malformed `config.toml` | `*ConfigError` `invalid model: invalid model format "/": empty provider` (model checked before global config) | Same precedence (R3) | T2 |
| Unreadable stdin, no pre-built messages, dry and live | `*RuntimeError` `failed to read stdin: failed to read stdin: boom` in both modes | Unchanged (edge row) | T2 (Plan); T6a (live) |

Pre-flight: no checklist command runs `go install` or sets `GOPROXY=`; `make apidiff` and the R11 command use `go run` with a pinned module. As a precaution, `~/.agents/scripts/go-toolchain-check /home/jaron/dev/axe/20261126-arch-improve` ran with the default `PATH` and `GOTOOLCHAIN`. It printed `PASS: module loads read-only`, `No vulnerabilities found.` and `PASS: Go pre-flight checks.`

Lint probe (evidence for blocker B1): a scratch copy of HEAD (`git archive`) with `TestDrainEventStream_MidStreamError` taken out of `pkg/runner/stream_test.go` makes `golangci-lint run ./pkg/runner/...` fail. Its finding line is `pkg/runner/stream_test.go:35:6: func errStream is unused (unused)`.

## Implementation checklist

### S1 — `Spec`, resolution and `Plan` (R1, R2, R3)

S1 is the enabling slice: S2 and S3 need the `Spec`, the shared resolution steps and the adapter's mapping functions. Readiness proof: after T4, `go test -race ./internal/agentrun/... ./pkg/runner/...` passes and every dry run goes through `agentrun.Plan`.

- [x] T1: seed-message rule set in `agentrun`; `validateMessages` delegates — **R2 (D2), R1**. Budget: 30 min
  - New `internal/agentrun/messages.go`:
    - `ValidateMessages(msgs []provider.Message) error` carries the rules and the eight message texts verbatim from `pkg/runner/messages.go:19-65`. Each failure is a plain `error` whose `Error()` is today's `Msg`.
    - `validRole(role string) bool` is a `switch`, so there is no package `var`.
  - Switch `pkg/runner/messages.go: validateMessages` to `if err := agentrun.ValidateMessages(toProviderMessages(msgs)); err != nil { return &ConfigError{Msg: err.Error()} }`.
  - The `validRoles` map (`pkg/runner/messages.go:10-15`) leaves `pkg/runner` in the same edit.
    - Depends on reads: `pkg/runner/messages.go:23` `validateMessages`, switched in this task. No other reader.
  - Test first: `internal/agentrun/messages_test.go: TestValidateMessages_Texts`. It is a table with one row per rule (invalid role, user with tool_calls, user with tool_results, assistant with tool_results, tool with content, tool with tool_calls, tool with no preceding assistant, unmatched call_id) plus a valid history. Expected strings are the literals at `pkg/runner/messages.go:24-58`. RED against a stub that returns nil.
  - Existing tests must pass unchanged (zero diff in `pkg/runner/messages_test.go`): `go test -race -run 'TestValidateMessages|TestRun_PreBuiltMessages_InvalidRole|TestRun_PreBuiltMessages_DanglingCallID' ./pkg/runner`.
  - Verify: `go test -race ./internal/agentrun/... ./pkg/runner/...`; `golangci-lint run ./internal/agentrun/... ./pkg/runner/...`.

- [x] T2: `Spec`, `DryRunInfo`, `Failure`, `prepare` and `Plan` — **R1, R2, R3**. Budget: 30 min
  - New `internal/agentrun/spec.go` with the types fixed above. The hook and observer types are declared here because `Spec` references them; they get no behaviour until T10.
  - New `internal/agentrun/prepare.go: prepare(spec Spec) (*prepared, *Failure)`. It runs steps 1–3 and 5–8 of the spec's "Codebase today" list in today's order, with today's `Msg`/`Err` pairs (`pkg/runner/run.go:79-327`, without the artifact block at `pkg/runner/run.go:157-223`). T7b adds the artifact step.
    - `Spec.Stdin` nil reads `resolve.Stdin()`. Stdin is read only when `len(spec.Messages) == 0`.
    - Pre-built messages are validated after the memory load, with `Failure{Cause: CauseConfig, Msg: err.Error()}`.
    - The user message comes from the prompt, then stdin, then `defaultUserMessage`.
    - `paramsLine(cfg)` builds the params text exactly as the dry-run code does (`pkg/runner/run.go:332-338`).
    - Max turns: T2 keeps only the negative-value check (`pkg/runner/run.go:114-116`) at its place in the order. The resolution to TOML and then the default 50 (`pkg/runner/run.go:131-137`) lands in T8a with its first reader, the loop.
    - `prepared` gains each field in the task of its first reader.
  - New `internal/agentrun/plan.go: Plan(spec Spec) (DryRunInfo, error)` fills every field as `pkg/runner/run.go:331-378` does. On failure the `error` is always a non-nil `*Failure`. On success `Plan` returns a literal `nil`, never a typed-nil `*Failure` in the interface. It never calls `Construct`, never opens the provider, creates no artifact directory, connects no MCP server, reads no header variables, and never calls the hook or observer.
  - Test first (RED against a stub `Plan` that returns a zero `DryRunInfo` and nil):
    - `internal/agentrun/run_test.go: TestRun_ParamsOutput`, the agentrun copy (R3), dry-run mode only. Same table rows and fixture as `pkg/runner/run_test.go:127-193`. Entry `Plan(Spec{…, Construct: <the original constructor verbatim, `pkg/runner/run_test.go:157-163`, which references `capturingProvider`; Plan never calls it>})`, asserting `DryRunInfo.Params == tt.want`. T7b adds the verbose mode.
    - `internal/agentrun/plan_test.go: TestPlan_FailurePrecedence`. Expected values come from the probe table. Each failure row asserts that `errors.As(err, &f)` finds a `*Failure`, then `f.Cause`, `f.Msg` and `errors.Unwrap` text. Success rows assert `err == nil`:
      - malformed model `/` with a malformed `config.toml` → `config`, `invalid model`;
      - `MaxTurns` -1 → `config`;
      - `Tools` `{""}` → `config`;
      - pre-built messages with role `system` → `config`, `invalid message role "system" at index 1`;
      - unreadable stdin → `runtime`, `failed to read stdin`;
      - non-nil `ToolHook` with TOML `sub_agents` → `config`, `tool hook is not supported with sub_agents`;
      - a 4096-byte agent name → `config` beginning `failed to load agent`;
      - a 1 MiB prompt → success with `UserMessage` unchanged.
    - `internal/agentrun/plan_test.go: TestPlan_NoCredentialsNoSideEffects` (edge row 1):
      - setup: no API key anywhere; a constructor, hook and observer that each fail the test if called; TOML `[artifacts] enabled = true` with `XDG_CACHE_HOME=t.TempDir()`; a `Spec.MCPServers` entry whose header is `${AXE_PROBE_UNSET}`;
      - the MCP server is `newMCPServersTestServer` (landed by this task, see the helper table);
      - expected: success; the cache directory stays empty; the recorder count stays 0.
  - Verify: `go test -race ./internal/agentrun/...`; `golangci-lint run ./internal/agentrun/...`.

- [x] T3: R2 explicit/omitted adapter tests (characterization, test-only) — **R2**. Budget: 30 min
  - New `pkg/runner/options_mapping_test.go`. Every test goes through public `Run`. Live rows use `testutil.NewMockLLMServer` with Anthropic responses and `AXE_ANTHROPIC_BASE_URL`, and read `mock.Requests[i].Body`. Explicit and omitted values are separate table rows:
    - `TestOptionsMapping_Tools`, TOML `tools = ["read_file"]`:
      - nil → the body contains `"read_file"`;
      - `[]string{}` → the body has no `tools` key;
      - `{"write_file"}` → `"write_file"` present, `"read_file"` absent.
    - `TestOptionsMapping_Messages`: nil and `[]Message{}`, each with `Prompt` "hello" → the first request's user text is "hello".
    - `TestOptionsMapping_MaxTokens`, TOML `[budget] max_tokens = 5`, response 10+10 tokens:
      - nil → `*BudgetExceededError{Used: 20, Max: 5}`;
      - pointer to 0 → nil error and `Result.Budget.Max == 0`.
    - `TestOptionsMapping_MCPServers`, live, one TOML server from `newMCPServersTestServer`: nil and `[]MCPServer{}` → the request offers only the TOML server's tool.
    - `TestOptionsMapping_Stream`, mock `testutil.AnthropicStreamResponse`:
      - `Stream: false` with TOML `stream = true` → the body contains `"stream":true` and stdout gets the text once;
      - `Stream: true` with TOML unset → same.
    - `TestOptionsMapping_Timeout` (dry run), observed through `DryRunInfo.Timeout`, which `Plan` resolves the same way as the live path:
      - 0 with TOML unset → 120;
      - 0 with TOML 7 → 7;
      - 9 with TOML 7 → 9.
    - `TestOptionsMapping_NilWriters` (dry run): `Stdout` and `Stderr` nil → succeeds without panic.
  - All pass before T4 and T11. Record the passing run: `go test -race ./pkg/runner/...`.
  - **R2 evidence table.** Confirm each existing name with `go test -list` and record the table in the checkpoint. Candidate pins through `runner.Run`:

    | `Options` row | Explicit pinned by | Omitted pinned by |
    |---|---|---|
    | `AgentName`, `AgentsDirs` | `TestCredentialsOption_ParallelRun` (`AgentsDirs`); every Run test | cmd `TestRun_Success` (no extra dirs) |
    | `Model`, `Skill`, `Workdir` | cmd `TestRun_ModelOverride`, `TestRun_SkillOverride`, `TestRun_WorkdirOverride` | cmd `TestRun_Success` |
    | `Prompt`, `Stdin`, `Messages` | cmd `TestRun_PromptFlag`, `TestRun_StdinPiped`; `TestRun_PreBuiltMessages_DryRun` | T3 `TestOptionsMapping_Messages`; cmd `TestRun_Success` (nil `Stdin`, `rootCmd.SetIn(os.Stdin)`) |
    | `Timeout` | T3; cmd `TestRun_TimeoutPrecedence` | T3 |
    | `MaxTokens` | T3; cmd `TestRun_BudgetExceeded_FlagOverridesToml` | T3; cmd `TestRun_BudgetTomlUsedWhenFlagZero` |
    | `MaxTurns` | `TestMaxTurnsOption_OverridesTOML`, `TestMaxTurnsOption_NegativeConfigError` | `TestMaxTurnsOption_ZeroKeepsTOMLAndDefault` |
    | `Tools` | T3; `TestTools_UnknownNameConfigError` | T3 |
    | `MCPServers` | `TestMCPServers_DuplicateNameConfigError`, `TestMCPServers_DryRunMergedNoHeaders`, `TestMCPServers_RunDoesNotMutateOptions` | T3 |
    | `APIKey`, `BaseURL` | `TestCredentialsOption_LiveRunUsesOptions`, `TestCredentialsOption_OptionsWinOverEnv` | `TestCredentialsOption_UnsetUsesLookup` |
    | `Stream` | T3; `TestRun_Streaming` | T3 |
    | `ArtifactDir`, `KeepArtifacts` | cmd `TestRun_ArtifactDirWorkdirResolution`, `TestRun_KeepArtifactsPreservesDirectory` | cmd `TestRun_AutoGeneratedArtifactsCleanedUp` |
    | `ToolHook`, `ToolObserver` | T6b; allow sites at `pkg/runner/large_integer_args_test.go:270`, `:402`, `:556`, `:739`, `:872` | `TestRun_SingleShot_NoTools`; `TestToolHookSubAgentConfigError` (hook with sub-agents) |
    | `Verbose`, `Stderr` | `TestRun_VerboseCacheCounts` | T3 `TestOptionsMapping_NilWriters` |
    | `Stdout` with `JSON` | `TestRun_JSONOutput`; cmd `TestIntegration_Streaming_JSON_Buffers` (no stream writer) | `TestRun_Streaming` (stream writer is `Stdout`) |
    | `DryRun` | `TestRun_PreBuiltMessages_DryRun` | every live test |
    | `Setup.Construct` | — | T19 audit: `rg -n 'Construct' pkg/runner/run.go` shows only `specFromOptions` passing the `run` parameter, and `Run` passes nil |
  - Verify: `go test -race ./pkg/runner/...`; `golangci-lint run ./pkg/runner/...`.

- [x] T4: the adapter's dry-run path goes through `Plan` — **R2, R3**. Budget: 30 min
  - In `pkg/runner/run.go`, add the adapter functions `specFromOptions`, `hookFromOptions`, `observerFromOptions`, `dryRunInfoFromPlan` and `failureError`:
    - `specFromOptions` follows the R2 table. `StreamWriter` is `Stdout` (nil → `os.Stdout`) only when `JSON` is false. `Messages` comes from `toProviderMessages(opts.Messages)`. `MCPServers` comes from `mcpServerConfigs(opts.MCPServers)`, which clones the header maps.
    - `failureError(f *agentrun.Failure) error` maps `CauseConfig` → `&ConfigError{Msg, Err}` and `CauseRuntime` or `CauseCancelled` → `&RuntimeError{Msg, Err}`. It is only called with a non-nil `f` and always returns one of those concrete pointers, unwrapped. T11 adds the provider-call branch.
  - At the top of `run`, when `opts.DryRun`: `info, err := agentrun.Plan(specFromOptions(opts, construct))`. When `err != nil`, recover the failure with `var f *agentrun.Failure; errors.As(err, &f)` and return `nil, failureError(f)`. Otherwise return `&Result{Content: "", DryRun: true, DryRunInfo: dryRunInfoFromPlan(info), DurationMs: time.Since(start).Milliseconds()}`.
  - The engine's own dry-run block (`pkg/runner/run.go:329-381`) goes in the same edit, and the `if !opts.DryRun` guard around the artifact block (`pkg/runner/run.go:167`) becomes unconditional.
    - Depends on reads: none. The block is the only dry-run return, and nothing reads its locals afterwards.
  - Test first: `pkg/runner/failure_error_test.go: TestFailureError_Causes` calls `failureError` directly (the only adapter test for `cancelled`, which `agentrun` never produces in 002). Rows: `CauseConfig` → `IsConfigError`, same `Msg`, `errors.Is` reaches `Err`; `CauseRuntime` → `IsRuntimeError`, same `Msg` and `Err`; `CauseCancelled` → `IsRuntimeError`, same `Msg` and `Err`. RED against a stub `failureError` that returns `&RuntimeError{}` for every cause.
  - The dry-run switch itself is a refactor with no RED. T2's tests drove `Plan`; T3 and the tests below are the evidence and pass unchanged:
    - `go test -race -run 'TestRun_ParamsOutput|TestRun_PreBuiltMessages_DryRun|TestMCPServers_DryRunMergedNoHeaders|TestToolObserverDryRunAndBudget|TestMaxTurnsOption_NegativeConfigError|TestMCPServers_InvalidServerNoConnect|TestTools_UnknownNameConfigError|TestRun_OpenErrorMapping' ./pkg/runner`
    - evidence in `cmd` (not touched, so without `-race`): `go test -run 'TestRun_DryRun|TestRunCmd_DryRun|TestRun_MemoryEnabled_DryRun|TestIntegration_DryRun_ShowsTools|TestRun_InvalidModelFormat|TestRun_MissingAgent' ./cmd`
  - Verify: `go test -race ./internal/agentrun/... ./pkg/runner/...`; `golangci-lint run ./internal/agentrun/... ./pkg/runner/...`.

### S2 — `Run`, `Outcome` and the adapter (R4–R9)

After T4. T5 lands first. T6a then T6b are test-only in `pkg/runner` and can run alongside T7–T10, which touch only `internal/agentrun`. T11 is last in S2.

- [x] T5: `DrainEventStream` has its one implementation in `agentrun` — **R6 (D8)**. Budget: 20 min
  - New `internal/agentrun/stream.go: DrainEventStream(stream *provider.EventStream, w io.Writer) (*provider.Response, error)`. Its body is `drainEventStream` (`pkg/runner/run.go:874`), moved verbatim from `pkg/runner/run.go:872-962`.
  - `pkg/runner/run.go: drainEventStream` keeps its signature and becomes `return agentrun.DrainEventStream(stream, w)`.
  - No RED (pure move). Existing tests pass unchanged: `go test -race -run 'TestDrainEventStream|TestLargeIntegerArgs_DrainErrors|TestLargeIntegerArgs_Ollama_StreamHistory|TestLargeIntegerArgs_Gemini_StreamHistory|TestLargeIntegerArgs_OpenAI_StreamHistory|TestRun_Streaming' ./pkg/runner`.
  - Verify: `go test -race ./internal/agentrun/... ./pkg/runner/...`; `golangci-lint run ./internal/agentrun/... ./pkg/runner/...`.

- [x] T6: R4 adapter tests (parent; characterization, test-only, before T11) — **R4, R8**
  - [x] T6a: cause rows and artifacts — **R4, R8**. Budget: 30 min
    - New `pkg/runner/outcome_mapping_test.go`, through public `Run` with the `testutil` Anthropic mock.
    - `TestOutcomeMapping_Causes` (table). Every error row asserts the concrete unwrapped type with `IsConfigError`, `IsRuntimeError` or `IsBudgetExceededError`, plus `errors.Is`/`errors.As` where noted. Rows:
      - `ok` text: non-nil `Result`, nil error, stdout equals the content byte for byte.
      - `ok` JSON: stdout is exactly one line, and `tool_call_details` is `[]`.
      - `ceiling`: TOML `max_tokens = 5`, response 10+10 tokens. stdout holds the content, then nil `Result` and `*BudgetExceededError{Used: 20, Max: 5}`. stderr has `budget exceeded: used 20 of 5 tokens`.
      - `config`: unknown agent → `*ConfigError` with `Msg` `failed to load agent` and non-nil `Err`; stdout empty.
      - `runtime`, provider call: mock `AnthropicErrorResponse(500, "api_error", "boom")` with `[retry]` omitted → `Error()` starts with `provider server error: retry with backoff (`; `ProviderCategory` gives `server`; stdout empty.
      - `runtime`, not a provider call: `MaxTurns: 1` with a tool-use reply → `*RuntimeError` with `Msg` `agent exceeded maximum conversation turns (1)` and nil `Err`; stdout empty.
      - `runtime`, MCP connect: a closed `httptest` server URL in `Options.MCPServers` → `*RuntimeError` with `Msg` `failed to connect MCP server "<name>"` (edge row "MCP other connect failure").
      - `runtime`, MCP list: an inline `httptest` MCP handler that initializes and then answers `tools/list` with a JSON-RPC error → `*RuntimeError` with `Msg` `failed to list tools from MCP server "<name>"`.
      - `runtime`, unreadable stdin (live, no pre-built messages): `Stdin` is a reader whose `Read` returns an error → `*RuntimeError` with `Msg` `failed to read stdin`, `errors.Unwrap` text `failed to read stdin: <reader error>` (probe value); no request reaches the mock; stdout empty.
      - `runtime`, mid-stream provider error, not JSON, no tools: `Stream: true`, mock SSE body (`ContentType: "text/event-stream"`) that sends a text delta "partial" and then an `event: error` frame, as in `pkg/runner/run_test.go:375-382` → stdout is exactly "partial" (already streamed, not written again), nil `Result`, `IsRuntimeError`, and `err.Error()` equals the literal text observed before T11 (record it from the passing pre-switch run; it is today's `mapProviderError` output).
    - `TestOutcomeMapping_ArtifactsNilVersusEmpty`:
      - no artifact config → `Result.Artifacts == nil`;
      - `ArtifactDir: t.TempDir()` and no writes → `Result.Artifacts != nil && len == 0`;
      - with `JSON: true`, neither JSON line has an `artifacts` key.
    - Record that these pass before T11. Verify: `go test -race ./pkg/runner/...`; `golangci-lint run ./pkg/runner/...`.
  - [x] T6b: public hook and observer contract through `runner.Run` — **R4, R2 (hook rows), R7**. Budget: 30 min
    - In `pkg/runner/outcome_mapping_test.go`, through public `Run` with the Anthropic mock: a tool-use reply for `write_file`, then a final reply. Tool results are read with `hookTestToolResult` (`pkg/runner/run_test.go:1821`).
    - `TestOutcomeMapping_ToolHookContract` (table). Each row asserts the tool result's `Content` and `IsError`, and that the target file was not written:
      - deny with content X → X, `IsError` true;
      - deny with empty content → `tool call denied by host policy`;
      - stub with content Y → Y, `IsError` false;
      - stub with empty content → empty, `IsError` false;
      - hook error → fixed text;
      - hook panic → fixed text;
      - action `"bogus"` with content Z → fixed text, Z absent;
      - empty action → fixed text.
    - `TestOutcomeMapping_ToolHookMutatesCopy`: the hook overwrites and adds keys in `call.Arguments` and returns allow. The dispatched write uses the model's arguments, and the next request's history carries the original arguments.
    - `TestOutcomeMapping_ToolObserverEvents`: two calls in one turn (deny and allow) with a non-nil hook. The observer gets events in model order with:
      - the effective `Action`;
      - `ContentLength` equal to the untruncated result length (a result over 1024 bytes);
      - zero-based `Turn`;
      - `CallID`, `Call.ID`, `Call.Name` and `Call.Arguments`;
      - `IsError`.
    - Record that these pass before T11. Verify: `go test -race ./pkg/runner/...`; `golangci-lint run ./pkg/runner/...`.

- [x] T7: `agentrun.Run` single-shot (parent; split below) — **R1, R4, R5, R6, R8, R9**
  - [x] T7a: `Run`, `Outcome`, provider, single-shot send and stream — **R1, R5, R6, R9**. Budget: 30 min
    - Test first, in `internal/agentrun`. RED against a stub `Run` that returns `Outcome{}`:
      - Copies (R10 rules 1–3), in `run_test.go`:
        - `TestRun_ReasoningEffort` and `TestRun_TemperaturePresence` use `capturingProvider` through `Spec.Construct`.
        - `TestRun_SingleShot_CacheTokens`, `TestRun_PreBuiltMessages_SingleShot` (assertions other than `Result.Messages`), `TestRun_PreBuiltMessages_Streaming` (assertions other than stdout) and `TestRun_PreBuiltMessages_EmptySlice_FallsBackToPrompt` use a scripted fake.
      - `tools_option_test.go: TestTools_EmptyListNoToolsKey` (copy) uses the real Anthropic provider built through `Spec.Construct` against its mock, because it reads the request body (D11).
      - `concurrency_test.go: TestRun_ConcurrentRunsUseOwnProviders` (R9): two goroutines run `Run` at the same time, each with its own `scriptedProvider` and a distinct prompt. Each fake sees exactly one request, carrying only its own prompt, and each `Outcome.Text` is its own fake's reply.
      - `run_test.go: TestRun_NilWritersStillStream` (R1, R6):
        - setup: `Stream: true`, `Stderr: nil`, `StreamWriter: nil`, and a `scriptedStreamProvider`;
        - expected: no panic, `SendStream` called once and `Send` never called, cause `ok`, `Streamed` false.
    - Implement `internal/agentrun/run.go: Run`:
      - Call `prepare`, then the deadline context (`pkg/runner/run.go:383-384`).
      - Call `provider.Open` with `Spec.Construct`. Open errors map as `pkg/runner/run.go:396-408`: a config kind is `Failure{config, Msg: err.Error()}`; a construct kind is `Failure{runtime, "failed to create provider", err}`; the contract guard is the same runtime failure.
      - Build the request (`pkg/runner/run.go:410-440`), then the budget tracker and the registry with `effectiveTools` (`pkg/runner/run.go:442-454`).
      - Stream decision (`pkg/runner/run.go:509-513`). `sendRequest` writes to `StreamWriter` only when it is non-nil and no tools were sent, and then sets `Streamed`.
      - Single-shot branch (`pkg/runner/run.go:584-606`). A provider-call error is `Failure{runtime, ProviderCall: true, Err: err}`.
      - Outcome build (`pkg/runner/run.go:768-788`, minus the adapter-owned fields).
    - Verify: `go test -race ./internal/agentrun/...`; `golangci-lint run ./internal/agentrun/...`.
  - [x] T7b: verbose lines, memory and artifacts in `Run`; verbose `Params` copy — **R6, R8, R3**. Budget: 30 min
    - Test first, RED against T7a's `Run`:
      - Extend the `internal/agentrun` copy of `TestRun_ParamsOutput` with the verbose mode: entry `Run` with `Verbose: true`, and the `Params:` stderr assertion from `pkg/runner/run_test.go:185-186` verbatim.
      - Copy `TestRun_MemoryAppend`, `TestRun_PreBuiltMessages_MemoryAppend` and `TestRun_PreBuiltMessages_MemoryAppend_NoUserMessage` with scripted fakes.
      - New `internal/agentrun/artifacts_test.go: TestRun_ArtifactLifecycle`, with TOML `[artifacts] enabled = true` and `XDG_CACHE_HOME=t.TempDir()` (no `t.Parallel`, because the setenv is process-wide):
        - success row: `Outcome.Artifacts` is non-nil and empty; after `Run` returns, `AXE_ARTIFACT_DIR` is unset and `<cache>/axe/artifacts` holds no run directory. RED against T7a, whose `Outcome.Artifacts` is nil.
        - `KeepArtifacts` row: the run directory remains and stderr has `artifacts preserved: <dir>`.
        - later-failure row: TOML `skill = "missing/SKILL.md"` gives cause `config` with `Msg` `failed to load skill`; afterwards `AXE_ARTIFACT_DIR` is unset and no run directory remains.
    - Implement:
      - the verbose header (`pkg/runner/run.go:515-550`) and the single-shot verbose and budget lines (`pkg/runner/run.go:603-617`), with `writeReportedCacheCounts` moved;
      - the memory load warnings, already in `prepare`, and the memory save on `ok` only (`pkg/runner/run.go:825-842`), with `firstUserMessageContent` on `provider.Message` and the placeholder text;
      - the artifact step in `prepare` between workdir and files, live only (`pkg/runner/run.go:157-223`): resolution order, `AXE_ARTIFACT_DIR` setenv (unchanged until 006) and tracker. `prepare` now returns a `cleanup func()` (a no-op when inactive) that unsets `AXE_ARTIFACT_DIR` and removes the generated directory or prints `artifacts preserved: <dir>`. `prepare` calls `cleanup` itself before returning any later failure (files, skill, stdin, memory, message validation), because today's deferred cleanup (`pkg/runner/run.go:209-221`) also runs on those returns. `Run` defers `cleanup` for every return after `prepare` succeeds, so it runs before `Run` returns;
      - `Outcome.Artifacts` non-nil when the tracker exists (`append([]artifact.Entry{}, tracker.Entries()...)`).
    - Artifact behaviour has no `agentrun` copy in the Move set. Its evidence is T11 (cmd artifact tests and T6a).
    - Verify: `go test -race ./internal/agentrun/...`; `golangci-lint run ./internal/agentrun/...`.

- [x] T8: turn loop and dispatch (parent; split below) — **R6, R7 (D6), R4**
  - [x] T8a: the turn loop with sequential registry dispatch — **R6**. Budget: 30 min
    - Test first, with these copies (rules 1–3). RED against T7's `Run`, which has no loop:
      - with scripted fakes: `TestRun_ConversationLoop_OneToolCall` (assertions other than stdout), `TestRun_ConversationLoop_CacheTokensAccumulate`, `TestRun_PreBuiltMessages_ToolLoop` (assertions other than `Result.Messages`), `TestRun_MaxTurnsConfigured` (fake request count), `TestRun_BudgetTracking`;
      - `TestRun_CacheUsageBoundaries` (assertions other than error text, nil `Result` and stdout JSON): it builds the real Anthropic provider through `Spec.Construct` against the same mock (B2 resolved).
    - Implement:
      - the loop (`pkg/runner/run.go:618-763`): budget checks before each call and before tools, the verbose turn lines, the max-turns `Failure{runtime, "agent exceeded maximum conversation turns (N)"}`, the budget stderr line and the summary;
      - `defaultMaxConversationTurns` and the max-turns resolution (TOML, then 50; `pkg/runner/run.go:131-137`) in `prepare`, next to T2's negative-value check;
      - `runState` with T8a's fields only (see the design choices), and `(*runState).executeToolCalls` taking the sequential path only: registry dispatch, `toolExecResult` and `CallRecord`.
    - Ceiling: when the tracker is exceeded, the Outcome has cause `ceiling`, a nil `Err` and every output field filled, and memory is not saved.
    - Verify: `go test -race ./internal/agentrun/...`; `golangci-lint run ./internal/agentrun/...`.
  - [x] T8b: parallel dispatch and `call_agent` through the old engine — **R7 (D6)**. Budget: 30 min
    - Test first:
      - Copies with scripted fakes: `TestRun_ParallelToolExecution` and `TestRun_SequentialToolExecution`. These check content, tool-call count and request count only (`pkg/runner/run_test.go:647-743`), never concurrency, so they pass against T8a and are not the RED.
      - Copies with the real provider against the mock (D11), in `internal/agentrun/tools_option_test.go`: `TestTools_OptionReplacesTOMLList` (live part; the dry-run part is adapter-owned) and `TestTools_NilUsesTOMLList`.
      - New `internal/agentrun/dispatch_test.go: TestRun_ParallelCallsOverlap` (table), with TOML `tools = ["run_command"]`, `Workdir: t.TempDir()` and a `scriptedProvider` whose first reply has two `run_command` calls and whose second reply is final text. Call A runs `touch a; i=0; while [ ! -f b ] && [ $i -lt 100 ]; do sleep 0.1; i=$((i+1)); done; [ -f b ] && echo saw-b`, and call B is the mirror (`touch b`, waits for `a`, prints `saw-a`). The commands use only relative paths, so they pass `internal/tool/command_validation.go`. Each call waits at most 10 s (generous for `-race` on a loaded runner). Read both tool results from the fake's second recorded request:
        - parallel (no `[sub_agents_config]`): both results contain their `saw-` marker. RED against T8a, where call A waits out its bound before B starts, so A has no `saw-b`.
        - `parallel = false`: call A's result has no `saw-b`, and call B's has `saw-a`. This passes before and after (the sequential guard).
      - New `internal/agentrun/dispatch_test.go: TestRun_CallAgentToolOffered`: TOML `sub_agents = ["helper"]` and no hook, with a `scriptedProvider` that returns final text, so no nested run starts. The first recorded request's `Tools` contains a tool named `call_agent`. RED against T8a, which does no injection.
    - Implement:
      - the parallel branch with results in model order (`pkg/runner/run.go:1036-1090`);
      - dispatch order MCP → `call_agent` → registry (MCP lands in T9);
      - `call_agent` → `tool.ExecuteCallAgent(ctx, tc, execOpts)`, with `execOpts` built from `runState` exactly as `pkg/runner/run.go:974-991`. `AgentsDir` is the first of `Spec.AgentsDirs`, and `AgentsBase` is the workdir.
      - the `call_agent` tool injection (`pkg/runner/run.go:456-460`).
    - Dispatching a `call_agent` call needs a nested run, which has no fake seam until 003, so it has no `agentrun` copy (D9). Its evidence is T11: `TestBedrock_AWSRunParity`, `TestRun_SubAgent`, and the cmd sub-agent tests.
    - Verify: `go test -race ./internal/agentrun/...`; `golangci-lint run ./internal/agentrun/...`.

- [x] T9: MCP connect, classification, register and dispatch — **R7**. Budget: 30 min
  - Test first, in `internal/agentrun/mcp_servers_test.go` (its helpers landed in T2). This task lands `hookTestToolResult` in `helpers_test.go` for the `TestMCPServers_EmptySliceUnchanged` copy. RED against T8's `Run`, which connects no MCP:
    - with the real provider against the mock (D11), because they read request bodies: `TestMCPServers_OptionsOnlyToolsInRequest`, `TestMCPServers_MergedDistinctNames` (live part), `TestMCPServers_HeaderExpandedOnWire`, `TestMCPServers_EmptySliceUnchanged` (live part), `TestMCPServers_VerboseNoHeaders`;
    - with a scripted fake: `TestMCPServers_InvalidServerNoConnect` (request-count assertions; error type is adapter-owned);
    - in `internal/agentrun/tools_option_test.go`, with the real provider: `TestTools_MCPShadowingFollowsEffectiveList`.
  - Implement `internal/agentrun/mcp.go: connectMCP`. It covers `pkg/runner/run.go:462-507` verbatim:
    - the substring classification at `pkg/runner/run.go:478`;
    - the `config` or `runtime` `Msg` texts;
    - the verbose lines, which never print header values;
    - router close via `defer` when `Run` returns.
  - Also move `dispatchMCPToolCall` and the MCP-first dispatch branch.
  - Verify: `go test -race ./internal/agentrun/...`; `golangci-lint run ./internal/agentrun/...`.

- [x] T10: hook and observer (parent; split below) — **R2 (hook contract), R7**
  - [x] T10a: hook decisions — **R7, R2**. Budget: 30 min
    - Test first. Copies of the eight `TestToolHook*` Move-set functions in `pkg/runner/run_test.go` (`TestToolHookNilHookUnchanged`, `TestToolHookDenyWriteFile`, `TestToolHookArgumentsAsParsed`, `TestToolHookUnknownAction`, `TestToolHookErrorDenies`, `TestToolHookPanicDenies`, `TestToolHookParallelTurn`, `TestToolHookCancelDuringDecision`), plus `internal/agentrun/hook_mcp_test.go` copies of `TestToolHookMCPDeny`, `TestToolHookMCPStub` and `TestToolHookMCPAllow` with their helpers.
      - Tests that call `hookTestToolResult` or read `mock.Requests` use the real provider against the mock (D11). The others use scripted fakes.
      - The hook is an `agentrun.ToolHook`, and the action strings are identical (rule 3).
      - The adapter-owned parts stay in `pkg/runner`: `TestToolHookErrorDenies` `ToolCallDetails` (`pkg/runner/run_test.go:2101-2108`) and `TestToolHookCancelDuringDecision` error type (`pkg/runner/run_test.go:3012-3020`). The `agentrun` copy asserts `Failure.Cause == CauseRuntime`, `Msg` `tool hook: run canceled` and `errors.Is(…, context.Canceled)` (addition).
      - RED against T9's `Run`, which ignores the hook.
    - Implement:
      - `callToolHook`: fresh argument copy, and panic recovery to a deny;
      - the decision pass before dispatch (`pkg/runner/run.go:1003-1034`), with the fixed deny text and unknown actions denied;
      - cancellation → `Failure{runtime, "tool hook: run canceled", ctx.Err()}`.
    - Verify: `go test -race ./internal/agentrun/...`; `golangci-lint run ./internal/agentrun/...`.
  - [x] T10b: observer events — **R7, R2**. Budget: 30 min
    - Test first. Copies of the nine `TestToolObserver*` Move-set functions (`TestToolObserverOrderAndArguments`, `TestToolObserverFullContentLength`, `TestToolObserverNilUnchanged`, `TestToolObserverActionDecisions`, `TestToolObserverPanicLine`, `TestToolObserverNilHookAllow`, `TestToolObserverCancelDuringDecision`, `TestToolObserverDispatchCancel`, `TestToolObserverDispatchError`). They use the real provider where they read request bodies (D11) and scripted fakes otherwise.
      - The adapter-owned parts stay in `pkg/runner`:
        - `ToolCallDetails` nil (`pkg/runner/run_test.go:2396-2398`, `pkg/runner/run_test.go:2449-2451`);
        - the error type and nil `Result` (`pkg/runner/run_test.go:2731-2736`).
      - RED against T10a's `Run`, which calls no observer.
    - Implement `callToolObserver` (panic → `Warning: tool observer panicked`) and the per-turn event loop after dispatch (`pkg/runner/run.go:695-712`). Events carry the effective action, the untruncated length, dispatch-only duration and the zero-based turn.
    - Verify: `go test -race ./internal/agentrun/...`; `golangci-lint run ./internal/agentrun/...`.

- [x] T11: `runner.Run` live path becomes the adapter over `agentrun.Run` — **R1, R4, R5, R6, R7, R8, R9, R11, R12 (provider anchor)**. Budget: 30 min
  - Depends on reads: every reader of the code taken out here is inside the code taken out, and the Phase 2 table names each one. Specifically:
    - `executeToolCalls`, `dispatchMCPToolCall`, `callToolObserver`, `writeReportedCacheCounts`, `toolExecResult`, `defaultUserMessage` and `defaultMaxConversationTurns` are read only inside `run`'s live body.
    - `callToolHook`, `errHookPanic` and `toolDenyText` (`pkg/runner/hook.go:9-11`, `pkg/runner/hook.go:71-84`) are read only by `executeToolCalls`.
    - `firstUserMessageContent` (`pkg/runner/messages.go:67-76`) is read only at `pkg/runner/run.go:833`.
    - All of these have `agentrun` replacements from T7–T10, so this task runs after T10b. The hook.go doc comments and exported types stay byte-identical; its `errors` import goes with `errHookPanic`, and `run.go` drops imports left unused.
  - The live body of `run` (`pkg/runner/run.go:79-845`) becomes:
    1. `o := agentrun.Run(ctx, specFromOptions(opts, construct))`.
    2. On `CauseConfig`, `CauseRuntime` or `CauseCancelled`, return `nil, failureError(o.Err)`. Add the provider-call branch: `ProviderCall` → `mapProviderError(o.Err.Err)`.
    3. `result := resultFromOutcome(o, opts, start)`:
       - `Refused` comes from `refusal.Detect(o.Text)`.
       - `Messages` comes from `fromProviderMessages(o.Messages)`, only when `len(opts.Messages) > 0`.
       - `ToolCallDetails` is set only when `opts.JSON`. Nil arguments become `{}`, `Output` is `truncateOutput(c.Output)`, and `DurationMs` is `c.Duration.Milliseconds()`.
       - `Artifacts` is nil when `o.Artifacts` is nil, else `make([]ArtifactInfo, len)`.
       - `DurationMs` is `time.Since(start)`.
    4. Output as `pkg/runner/run.go:806-818`: JSON with `[]` details, or the content unless `o.Streamed`. `failed to marshal JSON output` stays a `RuntimeError`.
    5. On `CauseCeiling`, return `nil, &BudgetExceededError{Used: o.Budget.Used, Max: o.Budget.Max}` after the output.
  - Move the `@anchor:provider:configuration` tag from `pkg/runner/run.go:387` onto the `provider.Open` call in `internal/agentrun/run.go`, with the context "Open the Main Run's provider from its model, overrides and [retry], mapping setup errors to Outcome causes." (R12).
  - No RED (switch). Evidence, all unchanged and passing:
    - `go test -race ./pkg/runner/...`. This covers every Stay, deferred and not-yet-moved Move test, plus T3, T6a and T6b.
    - `go test -race ./internal/agentrun/...`.
    - evidence in `cmd` (not touched, so without `-race`; R4 acceptance requires every cmd test): `go test ./cmd/...`.
  - Acceptance checks (R1):
    - `go list -deps ./internal/agentrun | grep -c 'jrswab/axe/pkg/runner'` prints `0`.
    - `rg -n 'executeToolCalls|mcpclient\.Connect|for turn :=' pkg/runner/run.go` prints nothing.
    - `rg -n '^var ' internal/agentrun --glob '!*_test.go'` prints nothing.
  - Verify: `golangci-lint run ./internal/agentrun/... ./pkg/runner/...`.

### S3 — Completing the test moves (R10)

The lanes run in parallel by file. T12 runs right after T5. T13–T17 run after T11. T13 and T14 edit different functions of `pkg/runner/run_test.go`; in one worktree, run them in sequence. Each task records its rows of the assertion ledger in the checkpoint: for each moved or split function, the file and function where each original assertion now lives.

- [x] T12: `stream_test.go` tests move to `agentrun` — **R6, R10**. Budget: 20 min
  - New `internal/agentrun/stream_test.go` with `errStream` and the eleven tests from `pkg/runner/stream_test.go:47-342`: the ten `TestDrainEventStream_*` plus `TestLargeIntegerArgs_DrainErrors`. `nopCloser` and `makeStream` are already in `internal/agentrun/helpers_test.go` (T2). The only call-shape change is `drainEventStream(` → `DrainEventStream(`. Every assertion is byte-identical.
  - `pkg/runner/stream_test.go` keeps the helpers that remaining `pkg/runner` tests use, byte-identical (`pkg/runner/stream_test.go:14-31`), and no `Test` function. Its import block shrinks to what those helpers use. `errStream` (`pkg/runner/stream_test.go:33-45`) is deleted (B1 resolved).
  - Verify: `go test -race ./internal/agentrun/... ./pkg/runner/...`; `golangci-lint run ./internal/agentrun/... ./pkg/runner/...`.

- [x] T13: `run_test.go` request shaping, cache, loop and memory group — **R10, R3**. Budget: 30 min
  - Take out these whole `pkg/runner` originals, whose `agentrun` copies hold every assertion (T7a–T8b): `TestRun_ReasoningEffort`, `TestRun_TemperaturePresence`, `TestRun_SingleShot_CacheTokens`, `TestRun_ConversationLoop_CacheTokensAccumulate`, `TestRun_ParallelToolExecution`, `TestRun_SequentialToolExecution`, `TestRun_PreBuiltMessages_EmptySlice_FallsBackToPrompt`, `TestRun_BudgetTracking`, `TestRun_MemoryAppend`, `TestRun_PreBuiltMessages_MemoryAppend`, `TestRun_PreBuiltMessages_MemoryAppend_NoUserMessage`.
  - Rule-4 splits. Each `pkg/runner` function keeps its name, its original fixture and these assertions verbatim; everything else lives in the `agentrun` copy:
    - `TestRun_ParamsOutput`: only the dry-run mode row and `pkg/runner/run_test.go:176-184` remain (R3).
    - `TestRun_CacheUsageBoundaries`: the error text and nil-`Result`/empty-stdout checks (`pkg/runner/run_test.go:411-418`) and the JSON stdout checks (`pkg/runner/run_test.go:441-454`).
    - `TestRun_ConversationLoop_OneToolCall`: the stdout check (`pkg/runner/run_test.go:641-644`).
    - `TestRun_PreBuiltMessages_Streaming`: the stdout check (`pkg/runner/run_test.go:833-836`).
    - `TestRun_PreBuiltMessages_SingleShot`: the `Result.Messages` checks (`pkg/runner/run_test.go:1314-1322`).
    - `TestRun_PreBuiltMessages_ToolLoop`: the `Result.Messages` checks (`pkg/runner/run_test.go:1382-1400`).
    - `TestRun_MaxTurnsConfigured`: the error type and text checks (`pkg/runner/run_test.go:1723-1731`).
  - `capturingProvider`, `setupTestEnv` and `newMockStdoutStderr` stay; Stay tests use them. Stay and deferred functions are byte-identical.
  - Verify: `go test -race ./pkg/runner/...`; `golangci-lint run ./pkg/runner/...`.

- [x] T14: `run_test.go` hook and observer group — **R10**. Budget: 30 min
  - Take out these whole originals (copies from T10a/T10b): `TestToolHookNilHookUnchanged`, `TestToolHookDenyWriteFile`, `TestToolHookArgumentsAsParsed`, `TestToolHookUnknownAction`, `TestToolHookPanicDenies`, `TestToolHookParallelTurn`, `TestToolObserverOrderAndArguments`, `TestToolObserverActionDecisions`, `TestToolObserverPanicLine`, `TestToolObserverNilHookAllow`, `TestToolObserverDispatchCancel`, `TestToolObserverDispatchError`.
  - Rule-4 splits (fixture plus these assertions, verbatim):
    - `TestToolHookErrorDenies`: `pkg/runner/run_test.go:2101-2108`.
    - `TestToolObserverFullContentLength`: `pkg/runner/run_test.go:2396-2398`.
    - `TestToolObserverNilUnchanged`: `pkg/runner/run_test.go:2449-2451`.
    - `TestToolObserverCancelDuringDecision`: `pkg/runner/run_test.go:2731-2736`.
    - `TestToolHookCancelDuringDecision`: `pkg/runner/run_test.go:3012-3020`.
  - `hookTestToolResult` stays, because T6b uses it.
  - Verify: `go test -race ./pkg/runner/...`; `golangci-lint run ./pkg/runner/...`.

- [x] T15: `hook_mcp_test.go` — **R10**. Budget: 10 min
  - No function in this file is split, so `pkg/runner/hook_mcp_test.go` (`pkg/runner/hook_mcp_test.go:1-133`) is deleted whole. Its copies and helpers have been in `internal/agentrun/hook_mcp_test.go` since T10a.
  - Verify: `go test -race ./pkg/runner/...`; `golangci-lint run ./pkg/runner/...`.

- [x] T16: `mcp_servers_test.go` — **R10**. Budget: 20 min
  - Take out these whole originals: `TestMCPServers_OptionsOnlyToolsInRequest`, `TestMCPServers_HeaderExpandedOnWire`, `TestMCPServers_VerboseNoHeaders`.
  - Rule-4 splits (fixture plus these assertions, verbatim):
    - `TestMCPServers_MergedDistinctNames`: the dry-run block (`pkg/runner/mcp_servers_test.go:136-151`).
    - `TestMCPServers_InvalidServerNoConnect`: the `IsConfigError` check (`pkg/runner/mcp_servers_test.go:246-248`) in both modes.
    - `TestMCPServers_EmptySliceUnchanged`: the dry-run block (`pkg/runner/mcp_servers_test.go:487-517`).
  - `newMCPServersTestServer` and `mcpServersRecorder` stay; Stay tests and T3 use them.
  - Verify: `go test -race ./pkg/runner/...`; `golangci-lint run ./pkg/runner/...`.

- [x] T17: `tools_option_test.go` — **R10**. Budget: 15 min
  - Take out these whole originals: `TestTools_EmptyListNoToolsKey`, `TestTools_NilUsesTOMLList`, `TestTools_MCPShadowingFollowsEffectiveList`.
  - Rule-4 split: `TestTools_OptionReplacesTOMLList` keeps its fixture and the dry-run block (`pkg/runner/tools_option_test.go:52-62`).
  - `TestTools_UnknownNameConfigError` and `TestTools_SubAgentNotInherited` are byte-identical.
  - Verify: `go test -race ./pkg/runner/...`; `golangci-lint run ./pkg/runner/...`.

### S4 — Anchors, `TAGS.md` and `AGENTS.md` (R12, R13, D10, D12)

Can be drafted alongside S3 after T11.

- [x] T18: anchors and registry; `AGENTS.md` references — **R12, R13**. Budget: 20 min
  - Add `// @anchor:agentrun:entry Run one top-level Agent Run from a Spec and report its Outcome.` on `internal/agentrun/run.go: Run`.
  - Add `// @anchor:agentrun:entry Resolve a Spec for a dry run without credentials, artifacts, MCP connections or hook calls.` on `internal/agentrun/plan.go: Plan`.
  - Add `// @anchor:agentrun:integration Map runner Options to an agentrun Spec and an Outcome back to Result, stdout and runner error types.` on `pkg/runner/run.go: specFromOptions` (the mapping block that also holds `resultFromOutcome` and `failureError`).
  - `TAGS.md`, under Surfaces: add **agentrun**, with the meaning "The internal Agent Run engine behind `runner.Run`: Spec resolution, dry-run planning, the turn loop and the Options/Outcome adapter mapping" and the lookup `@anchor:agentrun:`. The `provider` entry (`TAGS.md:17`) stays; it still matches its anchors.
  - `AGENTS.md:44` and `AGENTS.md:48`: name `internal/agentrun` as the engine for execution and artifact routing, and keep `pkg/runner/run.go` as the public adapter. No other doc changes. `GLOSSARY.md` is unchanged; `CHANGELOG.md` gains only the D-AG6 `### Fixed` line (`AgentsDirs` spare-capacity race).
  - Discovery command: it lists the two `agentrun:entry` anchors, the `agentrun:integration` anchor, and `provider:configuration` in `internal/agentrun/run.go`. It does not list `pkg/runner/run.go:387`. Every registry entry matches at least one anchor.
  - Verify: `~/.agents/scripts/docs-lint --since 6baadba` exits 0; `golangci-lint run ./internal/agentrun/... ./pkg/runner/...`.

### Final — Integrated audit and milestone gates (R10, R11, R13)

- [x] T19: mechanical audit and gates — **R1, R9, R10, R11, R12, R13**. Budget: 30 min
  - Test-name check (R10). This must print nothing:

    ```sh
    comm -23 \
      <(git grep -h -o -E '^func Test[A-Za-z0-9_]+' 6baadba -- 'pkg/runner/*_test.go' | sort -u) \
      <(git grep -h -o -E '^func Test[A-Za-z0-9_]+' -- 'pkg/runner/*_test.go' 'internal/agentrun/*_test.go' | sort -u)
    ```

  - Zero-diff checks. Both must print nothing:

    ```sh
    git diff 6baadba -- cmd internal/tool
    git diff 6baadba -- pkg/runner/bedrock_parity_test.go pkg/runner/comparability_test.go pkg/runner/credentials_option_test.go pkg/runner/errors_test.go pkg/runner/large_integer_args_test.go pkg/runner/max_turns_option_test.go pkg/runner/messages_test.go pkg/runner/provider_open_test.go pkg/runner/result_test.go pkg/runner/truncate_test.go pkg/runner/verbose_cache_test.go
    ```

  - Diff shape: in `git diff 6baadba -- pkg/runner/run_test.go pkg/runner/mcp_servers_test.go pkg/runner/tools_option_test.go`, every hunk is either the removal of a whole Move-set function, a T13/T14/T16/T17 trim, or a helper with no remaining caller. Stay and deferred functions are byte-identical. `pkg/runner/stream_test.go` holds only helpers, and `pkg/runner/hook_mcp_test.go` is gone.
  - Assertion ledger: the checkpoint holds one row per moved or split function (from T12–T17), naming where each original assertion now lives. Any assertion without a surviving copy is a blocker: stop and report.
  - Full apidiff of `pkg/runner` from `6baadba` (R11). This must print nothing, additions included:

    ```sh
    tmp=$(mktemp -d) && git archive 6baadba | tar -x -C "$tmp" \
      && (cd "$tmp" && go run golang.org/x/exp/cmd/apidiff@v0.0.0-20261106192419-47ce03d25ef0 -w "$tmp/old.export" github.com/jrswab/axe/pkg/runner) \
      && go run golang.org/x/exp/cmd/apidiff@v0.0.0-20261106192419-47ce03d25ef0 "$tmp/old.export" github.com/jrswab/axe/pkg/runner; rm -rf "$tmp"
    ```

  - R1 and R9 checks:
    - `go list -deps ./internal/agentrun | grep -c 'jrswab/axe/pkg/runner'` prints `0`.
    - `rg -n '^var ' internal/agentrun --glob '!*_test.go'` prints nothing.
    - `go test -race -run 'TestCredentialsOption_ParallelRun' ./pkg/runner/` passes.
    - `rg -n 'Construct' pkg/runner/run.go` shows only the `run` parameter passed through `specFromOptions`.
  - Docs: `AGENTS.md:44` and `AGENTS.md:48` name `internal/agentrun`. `TAGS.md` registers `agentrun`. `git diff 6baadba -- GLOSSARY.md docs/src` prints nothing, and `git diff 6baadba -- CHANGELOG.md` adds only the `### Fixed` line for the `AgentsDirs` spare-capacity race (decision D-AG6: the S2 review found and fixed a real pre-existing bug, and CONTRIBUTING.md/COMPATIBILITY.md require a documented fix).
  - Gates (R13), in order, recording each command's exit status:
    1. The declared test gate in `.agents/factory-gates.json` (`go test -race ./...`): do not run it here. The Factory completion gate runs it; record its result and exit status from the orchestrator's evidence.
    2. `golangci-lint run` (declared gate)
    3. `make apidiff`, which must report no change to `pkg/runner`
    4. `.agents/scripts/ci-check integrity` (gofmt, `go mod verify`, `go mod tidy -diff`)
    5. `.agents/scripts/ci-check vet`
    6. `.agents/scripts/ci-check build`
    7. `~/.agents/scripts/docs-lint --since 6baadba`
  - `.agents/scripts/ci-check test` is `go test -race -v ./...`, the same suite as gate 1, so it is not run here either; say so. Report any gate not run, with the reason:
    - Docker smoke, actionlint and the Python helper tests apply only to workflow, container or script changes, and 002 has none.
    - `mdbook` does not apply, because `docs/src` is unchanged.

## Requirement and decision coverage

| ID | Tasks |
|---|---|
| R1 | T1, T2, T7a (nil writers), T11 (run.go no longer holds the engine), T19 (deps and no `var`) |
| R2 | T1 (seed messages), T2, T3 (explicit/omitted tests and evidence table), T4, T6b and T10a/T10b (hook contract) |
| R3 | T2, T4, T7b (verbose `Params`), T13 (`TestRun_ParamsOutput` split) |
| R4 | T4 (`TestFailureError_Causes`, incl. `cancelled`), T6a, T6b, T7a, T8a (ceiling), T11 |
| R5 | T7a, T11 (zero diff for `credentials_option_test.go`, `provider_open_test.go`, `bedrock_parity_test.go`) |
| R6 | T5, T7a, T7b, T8a, T12, T11 (`large_integer_args_test.go` zero diff, `TestRun_StreamDecisionThroughSupportsStream`) |
| R7 | T8b, T9, T10a, T10b, T6b, T11 (`internal/tool` zero diff, parity and deferred sub-agent tests) |
| R8 | T7b (`TestRun_ArtifactLifecycle`), T6a (artifacts nil/empty), T11 (cmd artifact and memory tests) |
| R9 | T7a (concurrency test), T11, T19 |
| R10 | T7a–T10b (copies), T12–T17 (moves and splits), T19 (name check, diffs, ledger) |
| R11 | every task; T19 (full apidiff, `make apidiff`) |
| R12 | T11 (provider anchor), T18 |
| R13 | T18 (docs), T19 (gates) |
| D1 | T2, T4, T5, T7–T11 (engine in `agentrun`; adapter-owned facts stay in `pkg/runner`) |
| D2 | T1, T2 |
| D3 | design choices (`Cause`); T4 (`failureError`, `TestFailureError_Causes`) and T11 |
| D4 | design choices (`Failure.ProviderCall`); T7a, T11; `TestMapProviderError_*` unchanged |
| D5 | design choices (no Ceilings field); T2, T8a |
| D6 | T8b |
| D7 | T7b (memory, artifacts and MCP close before `Run` returns); T11 (output after) |
| D8 | T5, T11 (`run` and `drainEventStream` keep their signatures) |
| D9 | T13–T17 move only the 59 listed functions; deferred tests stay byte-identical (T19 diff checks) |
| D10 | T11, T18 |
| D11 (amended) | T7a, T8b, T9, T10a, T10b (real provider where request bodies or headers are read); T8a `TestRun_CacheUsageBoundaries` (literal wire fixtures whose parsing is tested; B2 resolved) |
| D12 | T18 |

| Edge case | Tasks / pinning tests |
|---|---|
| Dry run with no API key or region | T2 `TestPlan_NoCredentialsNoSideEffects`; `TestRun_ParamsOutput` (fails if constructed) |
| Dry run with malformed model, unknown agent, negative `MaxTurns`, invalid messages | T2 `TestPlan_FailurePrecedence`; T4 evidence (`TestMaxTurnsOption_NegativeConfigError`, cmd `TestRun_InvalidModelFormat`, `TestRun_MissingAgent`) |
| Unreadable stdin, no pre-built messages | T2 (Plan row); T6a live stdin row through `runner.Run` |
| Stream requested, no tools, not JSON | T3 `TestOptionsMapping_Stream`; `TestRun_Streaming`; cmd `TestIntegration_Streaming_SingleShot_Anthropic` |
| Stream requested with JSON | T7a `TestRun_NilWritersStillStream`; cmd `TestIntegration_Streaming_JSON_Buffers` |
| Stream requested with tools | cmd `TestIntegration_Streaming_WithTools` (T11 evidence) |
| Stream requested, provider lacks streaming | `TestRun_StreamDecisionThroughSupportsStream` (zero diff) |
| Mid-stream error | T6a mid-stream row (non-JSON: streamed text stays on stdout, error from `mapProviderError`); `TestRun_CacheUsageBoundaries` (JSON case; T8a copy, T13 split); T12 `TestDrainEventStream_MidStreamError` |
| Budget exceeded after single shot or in the loop | T6a ceiling row; T8a; `TestRun_BudgetExceeded`; cmd `TestRun_BudgetExceeded_ConversationLoop`, `TestRun_BudgetExceeded_NoMemoryAppend` |
| `MaxTokens` explicit 0 versus nil | T3 `TestOptionsMapping_MaxTokens` |
| Max turns with pending tool calls | T6a; `TestRun_MaxTurnsExceeded`; T8a copy of `TestRun_MaxTurnsConfigured` |
| Tool calls when no tools were sent | T7a (single-shot branch); `TestRun_SingleShot_NoTools` |
| Provider error categories | T6a provider row; `TestMapProviderError_*`; cmd `TestIntegration_ErrorMapping_*` |
| Deadline expiry or parent cancelled | cmd `TestIntegration_Timeout_ContextDeadlineExceeded`, `TestRun_TimeoutExceeded` (T11 evidence) |
| Context cancelled during hook decisions | T10a; `TestToolHookCancelDuringDecision` split (T14) |
| Hook error, panic, unknown or empty action | T10a (agentrun), T6b (adapter) |
| Hook mutates its argument map | T10a `TestToolHookArgumentsAsParsed`; T6b `TestOutcomeMapping_ToolHookMutatesCopy` |
| Observer panic | T10b `TestToolObserverPanicLine` |
| ToolHook with `sub_agents` | T2; `TestToolHookSubAgentConfigError` |
| MCP unset header env or unsupported transport | `TestMCPServers_UnsetHeaderEnvConfigError`; cmd `TestIntegration_MCP_RunVerboseAndJSON`; T9 keeps the substring classification |
| MCP other connect failure or list failure | T6a MCP connect and list rows |
| MCP name conflict with a built-in | T9 `TestTools_MCPShadowingFollowsEffectiveList` |
| `Tools` nil versus empty | T3 `TestOptionsMapping_Tools` |
| Pre-built messages: empty slice | T3; T7a copy |
| Pre-built messages with no user message, memory enabled | T7b copy of `TestRun_PreBuiltMessages_MemoryAppend_NoUserMessage` |
| Artifacts inactive versus active with no files | T6a `TestOutcomeMapping_ArtifactsNilVersusEmpty` |
| Generated artifact directory with and without `KeepArtifacts` | cmd `TestRun_AutoGeneratedArtifactsCleanedUp`, `TestRun_KeepArtifactsPreservesDirectory` (T11 evidence) |
| `call_agent` in a turn, parallel and sequential | T8b (`TestRun_ParallelCallsOverlap`, `TestRun_CallAgentToolOffered`); `TestBedrock_AWSRunParity`; cmd `TestIntegration_Tools_MixedWithSubAgents_Sequential`, `TestIntegration_Tools_MixedWithSubAgents_Parallel` |
| Nil `Stdout`, `Stderr`, `Stdin` | T3 `TestOptionsMapping_NilWriters`; T7a; cmd `TestRun_Success` (nil `Stdin`) |
| Concurrent runs | T7a `TestRun_ConcurrentRunsUseOwnProviders`; `TestCredentialsOption_ParallelRun`; the Factory completion gate (recorded in T19) |

| Acceptance check (spec) | Task |
|---|---|
| R1: build, `go list -deps`, `run.go` without the engine | T11, T19 |
| R2: explicit/omitted tests and evidence table | T3 |
| R3: dry-run tests unchanged; `TestRun_ParamsOutput` split | T4, T13 |
| R4: Stay and cmd tests unchanged; new cause, artifact, hook and observer tests | T6a, T6b, T11 |
| R5: three provider test files zero diff | T11, T19 |
| R6: stream tests on `agentrun`; `large_integer_args_test.go` zero diff | T12, T19 |
| R7: parity, deferred, hook, observer and MCP tests; `internal/tool` zero diff | T11, T19 |
| R8: cmd artifact and memory tests | T11 |
| R9: race-clean suite (Factory completion gate, recorded in T19), `TestCredentialsOption_ParallelRun`, the concurrency test | T7a, T19 |
| R10: `comm`, zero-diff and diff-shape checks; ledger | T12–T17, T19 |
| R11: `make apidiff` and full apidiff | T19 |
| R12: discovery lists the anchors; registry matches | T18 |
| R13: gates; docs only in `TAGS.md` and `AGENTS.md` | T18, T19 |

## Ordering and parallel work

1. **S1, in order:** T1 → T2 → T3 → T4. T3 is test-only and may run in parallel with T1–T2, but it must pass before T4 lands.
2. **S2:** T5, then T7a → T7b → T8a → T8b → T9 → T10a → T10b → T11. These all edit `internal/agentrun/run.go`, `prepare.go` or `dispatch.go`, so they run in sequence.
   - T6a → T6b, in that order: T6a creates `pkg/runner/outcome_mapping_test.go` and T6b adds to it. They touch only that file, run in parallel with T7–T10, and must pass before T11.
   - T12 (S3) can run any time after T5, in parallel with T7–T11; it touches only the two `stream_test.go` files.
3. **S3, after T11, in parallel by file:** T13/T14 (`run_test.go`; in sequence if they share a worktree), T15, T16 and T17. T12 needs only T5.
4. **S4:** T18 can be drafted after T11, alongside S3.
5. **T19** runs last.

The build and `go test -race` on the touched packages stay green after every task. Each task is committable alone:
- Helpers that lose their last caller go in the same task as that caller: `validRoles` in T1; the runner engine helpers in T11; the moved test helpers in T12–T17.
- No `agentrun` helper lands before its first use: `defaultMaxConversationTurns` and the max-turns resolution land in T8a, `firstUserMessageContent` and `writeReportedCacheCounts` in T7b, `runState` fields as listed in the design choices, the deny text in T10a, the observer panic line in T10b, and the test helpers per the helper table.

## Blockers

- **B1 — resolved by the orchestrator (decision D-AG2): yes, in T12 the `errStream` helper leaves `pkg/runner/stream_test.go` and lives only in `internal/agentrun`.** Original record: R10 says `pkg/runner/stream_test.go` keeps `nopCloser`, `makeStream` and `errStream` byte-identical. It also says the file keeps "only the helpers that remaining `pkg/runner` tests use". After the move, `errStream` (`pkg/runner/stream_test.go:35`) has no caller in `pkg/runner`; its only user is `TestDrainEventStream_MidStreamError` (`pkg/runner/stream_test.go:190-197`). The lint probe above shows `golangci-lint` then fails with `func errStream is unused (unused)`.
  - **Question:** should T12 take `errStream` out of `pkg/runner/stream_test.go` (it lives on in `internal/agentrun/stream_test.go`), following the "only the helpers remaining tests use" rule and the lint gate?
  - Recommended: yes. The alternative is a `//nolint:unused` comment, which changes the helper's bytes anyway.
- **B2 — resolved by the orchestrator (decision D-AG3): yes, the `agentrun` copy builds the real Anthropic provider through `Spec.Construct` against the same mock (spec D11 amended).** Original record: Rule 2 and D11 allow a real provider only when an assertion reads the mock's request bodies or headers. `TestRun_CacheUsageBoundaries` (`pkg/runner/run_test.go:250`) reads neither. But its fixtures are literal Anthropic HTTP/SSE wire bodies, and its usage, EOF and partial-error assertions test how the real provider parses them. A scripted fake would have to restate the expected counts as `provider.Response` values, which weakens the assertions (rule 5) and changes the fixtures (rule 1).
  - **Question:** may the `agentrun` copy of `TestRun_CacheUsageBoundaries` build the real Anthropic provider through `Spec.Construct` against the same mock, as D11 does for request-body reads?
  - Recommended: yes, on the D11 reasoning that "no existing assertion changes" outranks the wording about fakes.
- **Unresolved acceptance behaviour:** none other. Every probe has an unambiguous spec-expected result. **Unassigned caller updates:** none.
- **Stop rule:** if any task needs an assertion change outside R10 rules 2–4, it becomes a blocker. Stop and report the site and reason.
