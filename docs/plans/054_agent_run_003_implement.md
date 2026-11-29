# Milestone 003: `call_agent` runs inside `agentrun`, with one engine — implementation checklist

## Context summary

Axe has two engines today. Top-level runs go through `internal/agentrun` (built in 002), and every `call_agent` tool call goes through a second, older engine in `internal/tool`: `ExecuteCallAgent` (`internal/tool/tool.go:91`), its 16-field `ExecuteOptions` (`internal/tool/tool.go:30-47`), its own `runConversationLoop` (`internal/tool/tool.go:377`) and a second dispatch, `dispatchToolCall` (`internal/tool/tool.go:465`). Milestone 003 deletes that engine, so Nested Runs recurse through `agentrun`. Dispatch (MCP → `call_agent` → registry) and MCP connect and classification are written once. As a result, sub-agents gain their own `response_format` and parallel tool calls, and they report the merged loop's max-turns wording. All three are documented bug fixes. Everything else a parent, a provider, an MCP server, the file system or a user can observe stays byte-identical to `339fcd5`. Nested timeout, depth and budget keep today's rules (004). The `call_agent` result text keeps today's wrapper and has no cause text (005). Nested runs create no artifact directory, and memory warnings stay `--verbose`-only (006). The top-level response to a negative `MaxTokens` stays exactly as today (D-AG8; P3 stays parked). MCP classification checks error types first and keeps today's text match as a compatibility fallback, so every exit code is unchanged (D-AG7). Only two assertions change, the approved R7 rewrites. The 27 moved tests keep every assertion. `pkg/runner` gains no export, and `internal/tool` never imports `internal/agentrun`. Decisions D1–D11 and the orchestrator decisions D-AG7–D-AG11 in the [spec](054_agent_run_003_spec.md) are settled and are not re-evaluated here.

## Execution and evidence rules

- **Base.** Checklist written at HEAD `23a775f`. `git diff --stat 339fcd5 HEAD -- '*.go'` is empty, so every line citation below is valid at `339fcd5` too.
- **Per-task gate.** Per-task gate: run `go test -race` only on the packages this change touched, derived before commit. Do not run `go test -race ./...`; the Factory completion gate runs it.
  - Each task also runs `gofmt -l` on its changed Go files (must print nothing) and `golangci-lint run` on the packages it touched.
  - Each task lists its package set. Targeted evidence runs in packages a task does not touch (for example `cmd`) run without `-race`, because the spec's acceptance names those tests.
  - Shell snippets are written for bash. The interactive shell is zsh, so run multi-line snippets with `bash -c '…'`.
- **Seams (from the spec's acceptance boundaries; confirmed, no further confirmation needed):**
  - `internal/agentrun`: the nested entry `CallAgent` (D5), `Run`, `(*runState).executeToolCalls` (only for the moved `TestDispatchToolCall_PassesArtifactContext`, R8 rule 4), and `classifyConnectError` (the R2 classification test).
  - `internal/mcpclient`: `Connect`.
  - `pkg/runner`: public `Run` (T9 only) and the parity helper's call (T3). Everything else there is zero diff except the R7 line.
  - `cmd`: read-only, zero diff.
  - Do not mock internal collaborators. Add no production injection point; `Spec.Construct` already exists and reaches nested runs from T12 (D4).
- **Real providers versus fakes.** Characterization tests (T7–T9) and the R3 tests (T12, T13a) use real providers against `testutil.NewMockLLMServer` or `httptest` servers. There are two reasons:
  - They must pass unchanged before and after the engine work. `Construct` reaches nested runs only from T12, so before T12 a fake can never reach a nested run.
  - They read request bodies (R8 rule 3).

  A test that passes `Spec.Construct` together with a sub-agent fixture uses `realAnthropic` (`internal/agentrun/helpers_test.go:84-90`), which builds the same provider the default constructor builds, until T12. Scripted fakes for nested runs appear only from T12 (the D4 test) and in T14.
- **Test-first.**
  - New behaviour gets a behavioural RED first: T1 (typed transport error, classification), T12 (`response_format`, `Construct`), T13a (nested parallel calls) and T13b (the R7 wording). Each RED fails on the behaviour against the previous task's code, never on compilation. Record the failing line in the checkpoint, then implement.
  - Characterization tests (T7a–T7c, T8a–T8c, T9) pin today's nested and top-level behaviour. They land and pass before T10, and they re-run unchanged after T10, T11a, T11b, T12, T13a and T13b. That re-run is the evidence for those tasks.
  - Pure refactors (T2, T3, T10, T11a, T11b) have no RED. Their evidence is the unchanged tests each task names.
- **Assertion discipline (human checkpoint).** Only the two R7 rewrites change an assertion (T13b). A moved test may change only these things:
  - its entry call, which becomes `CallAgent` (rule 2);
  - its `ExecuteOptions{…}` literal, which becomes `Parent{…}` with the same field names and values (`ParentModel` and `MCPRouter` have no counterpart, and no test sets them);
  - package qualifiers (`tool.CallAgentToolName`, `tool.ExecContext`, `tool.NewRegistry`, `tool.ToolEntry`);
  - failure-message prefixes `ExecuteCallAgent()` → `CallAgent()`, and comments that name a deleted identifier. These are not assertions, and the R1 grep requires the change;
  - the R8 rule-4 harness of `TestDispatchToolCall_PassesArtifactContext` (T6).

  **Any other assertion change is a blocker.** Stop the milestone and report the site and the reason; do not rewrite.
- **Order-dependence stop rule.** If T13a's parallel nested dispatch makes an existing test order-dependent or flaky (for example a sub-agent issuing two `call_agent` calls in one turn against an order-dependent mock), stop and report. Do not rewrite the test.
- **Anchors.** Follow `TAGS.md`. Discovery command: `git grep -n -I -F -e '@anchor:' -- . ':(exclude,glob)**/*.[mM][dD]' ':(exclude,glob)**/*.[mM][aA][rR][kK][dD][oO][wW][nN]'`.
- **No `.mem/` corpus** exists, so no project memory record is updated.
- **Test-name patterns.** Test-name patterns in `go test` commands name only tests that exist at the base, in their base package. New and moved tests in `internal/agentrun` are run by package.

### Design choices fixed by this checklist (within the spec's decided interface)

These names are binding, so that parallel lanes agree. All are in `internal/agentrun` (internal, not covered by apidiff) unless stated otherwise.

- **Files.**
  - `nested.go`: `Parent`, `CallAgent`, and the nested run with its projection.
  - `mcp.go`: `connectMCP`, `classifyConnectError`, `mcpSetupError`.
  - `run.go`: `Run`, `openProvider`, `newRequest`.
  - `loop.go` (new in T11b): `(*runState).turnLoop` and `loopResult`.
  - `dispatch.go`: `runState` and `(*runState).executeToolCalls`, the single dispatch.
- **`Parent`** is the D3 input of a Nested Run. Its exported fields carry the same names as today's `ExecuteOptions` (`internal/tool/tool.go:30-47`), without `ParentModel` and `MCPRouter`:
  - `AllowedAgents []string`; `Depth`, `MaxDepth`, `Timeout int`;
  - `GlobalConfig *config.GlobalConfig`; `Verbose bool`; `Stderr io.Writer`;
  - `BudgetTracker *budget.BudgetTracker`; `AgentsDir`, `AgentsBase string`; `AllowedHosts []string`;
  - `ArtifactDir string`; `ArtifactTracker *artifact.Tracker`; `DefaultArtifactWrite bool`;
  - `Construct func(provider.Resolved) (provider.Provider, error)`, added in T12.

  `Depth` is the calling run's depth (0 for a top-level parent). `Timeout` is the top-level `sub_agents_config.timeout`. A nil `Stderr` prints nothing, and a nil `BudgetTracker` means no limit.
- **`CallAgent(ctx context.Context, call provider.ToolCall, parent Parent) provider.ToolResult`** is the one nested entry (D5). Dispatch calls it, and so do `parityNested` and the `agentrun` tests. It never returns an error; failures travel in `Content` and `IsError`, as today.
- **`mcpclient.UnsupportedTransportError`** (in `internal/mcpclient/mcpclient.go`) is `struct{ Transport string }`. Its `Error()` is `fmt.Sprintf("unsupported MCP transport %q", e.Transport)`, so the text is unchanged. `Connect` returns `&UnsupportedTransportError{Transport: cfg.Transport}` where it builds that error today (`internal/mcpclient/mcpclient.go:40`).
- **`classifyConnectError(err error) Cause`** returns `CauseConfig` or `CauseRuntime`. The checks run in this order (D9 as amended by D-AG7):
  1. `errors.Is(err, envinterp.ErrUnsetEnv)` → config;
  2. `errors.As` finds a `*mcpclient.UnsupportedTransportError` → config;
  3. the text contains `environment variable` or `unsupported MCP transport` → config (compatibility fallback);
  4. anything else → runtime.
- **`mcpSetupError`** is `struct{ step mcpStep; server string; err error }`, where `mcpStep` is one of `mcpStepConnect`, `mcpStepList` or `mcpStepRegister`. `connectMCP` returns it in place of a `*Failure` (T2). It has two methods:
  - `mainFailure() *Failure` (T2) gives today's top-level `Msg` texts and causes. Connect failures use `classifyConnectError`, list failures are runtime, and register failures are config.
  - `nestedDetail() string` (T13a) gives today's nested texts: `failed to connect MCP server %q: %s`, `failed to list MCP tools from %q: %s` and `failed to register MCP tools from %q: %s`.

  `connectMCP` keeps its `verbose` parameter. Nested runs pass `false`, so they print no `[mcp]` lines.
- **`runState` fields.** Each new field lands with its first reader, and its top-level value reproduces today's behaviour:

  | Field | Lands in | Top-level value | Nested value |
  |---|---|---|---|
  | `allowedHosts []string` | T3 | `cfg.AllowedHosts` | `tool.EffectiveAllowedHosts(cfg.AllowedHosts, parent.AllowedHosts)` |
  | `maxTurns int`, `observer ToolObserver`, `streamEnabled bool` | T11b | resolved as today | sub-agent `max_turns`, else 50; nil; false |
  | `construct` | T12 | `spec.Construct` | `parent.Construct` |
  | `nested bool`, `subAgentTimeout int`, `defaultArtifactWrite bool` | T13a | false; `cfg.SubAgentsConf.Timeout`; `cfg.Artifacts.DefaultWrite` | true; `parent.Timeout`; `parent.DefaultArtifactWrite` |

  - Dispatch builds a grandchild's `Parent` from the running `runState`:
    - `AllowedAgents` is `cfg.SubAgents`, `Depth` is `rs.depth` and `MaxDepth` is `rs.maxDepth`;
    - `Timeout` is `rs.subAgentTimeout` (from T13a; before that, `cfg.SubAgentsConf.Timeout`);
    - `GlobalConfig`, `Verbose`, `Stderr` and `BudgetTracker` come from the matching `runState` fields;
    - `AgentsDir` is the first `agentsDirs` entry (`internal/agentrun/dispatch.go:60-63`), and `AgentsBase` is `rs.workdir`;
    - `AllowedHosts` is `rs.allowedHosts`, and `Construct` is `rs.construct`;
    - the three artifact fields are set only when `!rs.nested`. That gives today's routing: first-level sub-agents get the top-level directory, tracker and `default_write`, and deeper ones get none.
  - A nested `runState` has `depth = parent.Depth + 1`, `maxDepth = parent.MaxDepth`, and `agentsDirs = []string{parent.AgentsDir}` when that is non-empty (else nil). Its `parallel` comes from the sub-agent's own `sub_agents_config.parallel` (default true), and `hook` is nil.
- **`openProvider(s provider.Setup) (provider.Provider, string, error)`** holds the one `provider.Open` call. `newRequest(cfg *agent.AgentConfig, model, system string, messages []provider.Message) *provider.Request` holds the one cache-choice resolution and sets `ResponseFormat` when the TOML sets it. Each adapter maps its own `Open` errors:
  - top level as `internal/agentrun/run.go:52-64`;
  - nested as `internal/tool/tool.go:233-239`, which wraps `SafeMessage()` for a construct error and uses `err.Error()` otherwise.
- **`(*runState).turnLoop(ctx context.Context, req *provider.Request, send func() (*provider.Response, error)) loopResult`.**
  - `loopResult` holds `resp *provider.Response`, `budgetExceeded bool`, the four token totals, `toolCalls int`, `calls []CallRecord` and `failure *Failure`.
  - It owns the budget check before each call and before tools, the token accounting, the no-tools-sent rule, dispatch through `executeToolCalls`, the observer events and call records, and the max-turns failure `agent exceeded maximum conversation turns (N)`.
  - The `[turn N]` lines print only when `rs.verbose && !rs.nested`.
  - `turnLoop` prints no `Duration:` line; it has no run start time. On a send failure it returns `Failure{Cause: CauseRuntime, Err: err, ProviderCall: true}`, and `Run` (top level only) prints `Duration: %dms` under `--verbose` exactly when `loopResult.failure.ProviderCall` is true, as `internal/agentrun/run.go:275-279` does today. A hook-cancel failure (`internal/agentrun/run.go:317-320`) and the max-turns failure print no `Duration:` line, as today.
  - A nil `budgetTracker` means no check and no accounting.
  - At turn 0 with an exhausted budget:
    - a nested run returns `Failure{Cause: CauseCeiling, Msg: "budget exceeded before first LLM call"}`;
    - a top-level run breaks with `budgetExceeded` and a nil `resp`, exactly as today. `Run` then keeps today's nil dereference (P3, D-AG8; probe row 13).
- **Nested Outcome (D2).** The nested run returns an `Outcome`. The projection inside `CallAgent` reads only `Text`, `Cause` and `Err.Error()`:
  - `Err != nil` gives the wrapped text `Error: sub-agent %q failed - <Err.Error()>. You may retry or proceed without this result.`, with `IsError` true and one verbose `failed:` line.
  - `Err == nil` gives `Text`, with `IsError` false and the verbose `completed in %dms (%d chars returned)` line.
  - A failure from the turn loop (provider call, budget before the first call, max turns) prints its first verbose `failed:` line inside the nested run, so the projection's line is the second (D7, D-AG10).
  - The budget-before-first-call Outcome has `Cause: CauseCeiling` with a non-nil `Err`. T13b updates the `Outcome.Err` comment (`internal/agentrun/spec.go:119`) to "nil for ok, and for ceiling once a provider call was made".
  - The defensive tool-resolve path returns today's plain result (`internal/tool/tool.go:279-283`) straight from `CallAgent`, not through the projection.
- **No package-level `var`** in non-test `internal/agentrun` files (unchanged from 002).
- **Import direction.** `internal/agentrun` keeps importing `internal/tool`. `internal/tool/tool.go` drops its imports of `agent`, `artifact`, `budget`, `config`, `mcpclient`, `memory`, `resolve` and `xdg` in T10 (other `internal/tool` files, such as `registry.go` and `write_file.go`, keep the imports they use), and it never imports `internal/agentrun`.
- **Test helpers in `internal/agentrun`.** `unused` also checks test files, so each helper lands in the task of its first caller and never earlier:

  | Helper | File | Lands in | First caller |
  |---|---|---|---|
  | `setupToolTestAgentsDir`, `writeToolTestAgent` (copies of `internal/tool/tool_test.go:24-42`) | `helpers_test.go` | T4 | `runHelper` |
  | `unsetEnv`, `headerRecorder`, `newAnthropicTextServer`, `newOllamaTextServer`, `newOpenRouterTextServer`, `runHelper`, `strPtr` (moved with their file) | `call_agent_open_test.go` | T4 | the six moved tests |
  | `newListErrorMCPServer` (copy of `newOutcomeMappingListErrorServer`, `pkg/runner/outcome_mapping_test.go:40-67`) | `nested_result_test.go` | T7a | `TestCallAgent_MCPFailureText` list row |
  | `recordingReader` (an `io.Reader` that counts `Read` calls) | `nested_run_test.go` | T8a | `TestRun_NestedNeverReadsStdin` |
  | `anthropicToolResults(t, body string) map[string]provider.ToolResult` (decodes every `tool_result` block of one Anthropic request body, keyed by call ID) | `helpers_test.go` | T8b | `TestRun_NestedArtifactRouting` |
  | `constructByName(map[string]provider.Provider)` (a `Spec.Construct` that returns the fake for `Resolved.Name`) | `helpers_test.go` | T12 | `TestRun_ConstructReachesNestedRuns` |
  | `funcProvider` (Send-only, mutex-guarded, answers through a `func(*provider.Request) (*provider.Response, error)` and records requests) | `helpers_test.go` | T14 | `TestCallAgent_ConcurrentNestedRuns` |

  - In `internal/tool`, the helpers of `call_agent_open_test.go` go with that file in T4.
  - `setupToolTestAgentsDir` and `writeToolTestAgent` leave `internal/tool/tool_test.go` in T6, with their last callers.

## Phase 2 gate: changed signatures and complete caller lists

Searches ran repository-wide at HEAD `23a775f` with `rg -n '<pattern>' --glob '*.go'`, tests included. Patterns: `ExecuteCallAgent\(`, `ExecuteOptions\{`, `dispatchToolCall\(`, `runConversationLoop\(`, `errorResult\(`, `mcpclient\.Connect\(`, `connectMCP\(`, `executeToolCalls\(`, `defaultMaxConversationTurns`. No exported `pkg/runner` identifier changes.

| Symbol | Change | Callers (file: function, line) | Task |
|---|---|---|---|
| `tool.ExecuteCallAgent` (`internal/tool/tool.go:91`) | Deleted | `internal/agentrun/dispatch.go:133` (`executeToolCalls`) | T3 switches it to `CallAgent` |
| | | `internal/tool/tool.go:448` (`runConversationLoop`, grandchildren) | moves with the engine in T10 and recurses through `CallAgent` |
| | | `pkg/runner/bedrock_parity_test.go:137` (`parityNested`) | T3 |
| | | `internal/tool/call_agent_open_test.go:103` (`runHelper`), `:357` (`TestExecuteCallAgent_NestedRetry`) | T4 |
| | | `internal/tool/tool_test.go:143`, `:167`, `:188`, `:209`, `:234`, `:293`, `:334`, `:410`, `:543`, `:650`, `:710` | T5 |
| | | `internal/tool/tool_test.go:759`, `:801`, `:860`, `:909`, `:981`, `:1065`, `:1134`, `:1183`, `:1309`, `:1327`, `:1347` | T6 |
| `tool.ExecuteOptions` (`internal/tool/tool.go:30`) | Deleted, no successor in `internal/tool` (D5) | `internal/agentrun/dispatch.go:65` | T3 (`Parent`) |
| | | `pkg/runner/bedrock_parity_test.go:140` | T3 |
| | | `internal/tool/tool.go:433` (grandchild options) | T10 (becomes a `Parent` literal) |
| | | `internal/tool/call_agent_open_test.go:107`, `:361`; `internal/tool/tool_test.go` literals beside each call above | T4, T5, T6 |
| `runConversationLoop` (`internal/tool/tool.go:377`) | Deleted | `internal/tool/tool.go:336` | T10 moves it as `nestedConversationLoop`; T13b deletes it after switching to `turnLoop` |
| `dispatchToolCall` (`internal/tool/tool.go:465`) | Deleted | `internal/tool/tool.go:431`, `:450`; `internal/tool/tool_test.go:1397` | T6 rewrites the test call to `executeToolCalls`; T10 moves the function as `dispatchNestedToolCall`; T13a deletes it |
| `errorResult` (`internal/tool/tool.go:491`) | Moves | 12 call sites in `ExecuteCallAgent`, for example `internal/tool/tool.go:155`, `internal/tool/tool.go:343` | T10 moves it as `nestedErrorResult`; T13b makes it the projection's wrapper |
| `defaultMaxConversationTurns` in `internal/tool` (`internal/tool/tool.go:27`) | Deleted | `internal/tool/tool.go:380` | T10 reuses the `agentrun` constant (`internal/agentrun/prepare.go:27`, same value 50) |
| `connectMCP` (`internal/agentrun/mcp.go:20`) | Returns `*mcpSetupError` | `internal/agentrun/run.go:118` (`Run`) | T2 (`mainFailure`); T13a adds the nested caller |
| `mcpclient.Connect` (`internal/mcpclient/mcpclient.go:25`) | Same signature; unsupported transport becomes a typed error with the same text | `internal/agentrun/mcp.go:35`; `internal/tool/tool.go:302` | T1; the nested caller moves in T10 and is replaced by `connectMCP` in T13a |
| | | `pkg/runner/large_integer_args_test.go:116` | zero diff (`streamable-http`, unaffected) |
| `(*runState).executeToolCalls` (`internal/agentrun/dispatch.go:57`) | Same signature; body changes | `internal/agentrun/run.go:317` | T3, T11b (the call moves into `turnLoop`), T12, T13a |
| `CallAgent`, `Parent`, `classifyConnectError`, `mcpSetupError`, `openProvider`, `newRequest`, `turnLoop`, `mcpclient.UnsupportedTransportError` | New | as listed in the design choices | T1, T2, T3, T11a, T11b |

No caller is unassigned.

## Phase 2 gate: extreme-input probes

The probes are read-only against HEAD `23a775f`. Each scratch test file was added with `go test -overlay`, so no repository file was written, and `git status --porcelain` stayed empty. The probe files are `/tmp/claude-1001/-home-jaron-dev-axe-20261126-arch-improve/2ae59032-48fc-408e-ab8c-c430d7dcaf7a/scratchpad/probe003/zz_probe_tool_test.go` (package `tool`, using `ExecuteCallAgent`), `zz_probe_agentrun_test.go` and `zz_probe_runner_test.go` in the same directory. Each ran through `go test -overlay <overlay>.json -v` on its package, selecting only the probe function.

| # | Input | Observed today | Spec-expected after 003 | Pinned by |
|---|---|---|---|---|
| 1 | `context` = `" \t\n"` | The user message is exactly `Task: T` | Unchanged | `TestBedrock_AWSRunParity` row at `pkg/runner/bedrock_parity_test.go:599` |
| 2 | Empty `task`, non-empty `context` | `call_agent error: "task" argument is required` | Unchanged | parity row at `pkg/runner/bedrock_parity_test.go:624`; moved `TestExecuteCallAgent_EmptyTask` |
| 3 | `MaxDepth` 0, `Depth` 0 | `call_agent error: maximum sub-agent depth (0) reached` | Unchanged | moved `TestExecuteCallAgent_DepthLimitReached` (same rule) |
| 4 | Agent name of 4096 bytes, not allowed | A 4161-byte result beginning `call_agent error: agent "aaa…` | Unchanged; no truncation | T7a `TestCallAgent_CheckOrder` long-name row |
| 5 | Verbose task of 80 and 81 characters; nil `Stderr` | 80 characters are printed whole; 81 print as 80 plus `...`; nil `Stderr` prints nothing and does not panic | Unchanged | T7b `TestCallAgent_VerboseFailureLineCount` (preview rows and nil-stderr row) |
| 6 | Tracker already exceeded (`budget.New(5)`, 6 used) | `Error: sub-agent "h" failed - budget exceeded before first LLM call. You may retry or proceed without this result.`; 0 requests; 2 verbose `failed:` lines | Unchanged (R5, R6, D7) | T7b `TestCallAgent_BudgetBeforeFirstCall` |
| 7 | `budget.New(5)`, response 10+10 tokens, memory enabled | `final`, `IsError` false, memory file `h.md` written | Unchanged (R5, 006) | T7b `TestCallAgent_BudgetAfterResponse` |
| 8 | Sub-agent `max_turns = 1`, tool-use reply | `… failed - sub-agent exceeded maximum conversation turns (1). …`; 2 verbose `failed:` lines | Wording becomes `agent exceeded maximum conversation turns (1)` in the same wrapper (R7); still 2 lines | T13b (moved `TestExecuteCallAgent_MaxTurnsConfigured`, rewritten) |
| 9 | Model `/` with workdir `~/x` and `HOME` unset | `invalid model for agent "h2": invalid model format "/": empty provider` (wrapped) | Unchanged order | T7a `TestCallAgent_CheckOrder` |
| 10 | Workdir `~/x` with `HOME` unset, files `["["]` | `failed to resolve workdir for agent "h": failed to expand ~: $HOME is not defined` (wrapped) | Unchanged | T7a |
| 11 | Files `["["]` with skill `missing/SKILL.md`; skill missing with no API key | `failed to resolve files for agent "h": invalid glob pattern "[": syntax error in pattern`; `failed to load skill for agent "h": skill not found: tried <path>` (both wrapped) | Unchanged | T7a |
| 12 | MCP: refused URL; unset header variable; `tools/list` error; two servers with the same tool | Wrapped `failed to connect MCP server "s": connect MCP server "s": …connection refused`; wrapped `failed to connect MCP server "s": header "Authorization": environment variable "AXE_PROBE_UNSET_ZZ" is not set or empty`; wrapped `failed to list MCP tools from "s": calling "tools/list": list exploded`; wrapped `failed to register MCP tools from "b": MCP tool "greet" collision between servers "a" and "b"` | Unchanged (R5) | T7a `TestCallAgent_MCPFailureText` |
| 13 | Top level, `runner.Run`, `MaxTokens` -1: no tools / `tools = ["read_file"]` | No tools: one request, stdout `hello`, `*BudgetExceededError` `budget exceeded: used 7 of -1 tokens; increase --max-tokens or reduce prompt/tool output`, stderr `budget exceeded: used 7 of -1 tokens`. With tools: 0 requests, then a nil-pointer panic | Both unchanged (D-AG8; P3 parked) | T9 (no-tools path); the with-tools path is kept by T11b's unchanged turn-0 branch and is not test-pinned, because pinning a panic is P3's decision |
| 14 | Memory `path` is a directory; verbose off / on | Off: stderr empty. On: `[sub-agent] Warning: failed to load memory for "h": read <dir>: is a directory`, `[sub-agent] Warning: failed to count memory entries for "h": …`, `[sub-agent] Warning: failed to save memory for "h": failed to open memory file: …` | Unchanged (006) | T7c `TestCallAgent_MemoryWarnings` |
| 15 | Memory `max_entries = 1` with one stored entry, verbose | `[sub-agent] Warning: agent "h" memory has 1 entries (max_entries: 1). Run 'axe gc h' to trim.` | Unchanged | T7c |

Pre-flight: no checklist command runs `go install` or sets `GOPROXY=`. `make apidiff` and the T16 command use `go run` with a pinned module. As a precaution, `~/.agents/scripts/go-toolchain-check /home/jaron/dev/axe/20261126-arch-improve` ran with the default `PATH` and `GOTOOLCHAIN`. It printed `PASS: module loads read-only`, `No vulnerabilities found.` and `PASS: Go pre-flight checks.`, and it exited 0.

## Implementation checklist

### S1 — MCP classification written once (R2, D9, D-AG7)

S1 enables S2: T13a routes nested MCP through `connectMCP`. T1 runs in parallel with T3–T9. T2 and T3 both edit `internal/agentrun/run.go`, so T2 lands before T3 (see Ordering). Readiness proof: after T2, `go test -race ./internal/agentrun/... ./internal/mcpclient/...` passes, and `connectMCP` returns `*mcpSetupError`.

- [x] T1: typed unsupported-transport error and `classifyConnectError` — **R2, D9, D-AG7**. Budget: 30 min
  - Test first:
    - New `internal/mcpclient/transport_error_test.go: TestConnect_UnsupportedTransportErrorType`. `Connect(ctx, agent.MCPServerConfig{Name: "s", URL: "http://127.0.0.1", Transport: "bogus"})` returns an error for which `errors.As` finds `*UnsupportedTransportError` with `Transport == "bogus"`, and `err.Error()` is exactly `unsupported MCP transport "bogus"`. RED: today's `fmt.Errorf` (`internal/mcpclient/mcpclient.go:40`) fails `errors.As`.
    - New `internal/agentrun/mcp_classify_test.go: TestClassifyConnectError` (table). The behavioural RED of this task is `TestConnect_UnsupportedTransportErrorType` above; classification is outcome-neutral by D-AG7 (every input keeps today's cause). This table is still written first and observed failing against a stub that returns `CauseRuntime`:
      - `fmt.Errorf("header %q: %w", "A", envinterp.ErrUnsetEnv)` → config;
      - `&mcpclient.UnsupportedTransportError{Transport: "x"}`, also wrapped with `%w` → config;
      - `errors.New("environment variable FOO missing")` → config (fallback, D-AG7);
      - `errors.New("unsupported MCP transport \"x\"")`, not the type → config (fallback, D-AG7);
      - `errors.New("dial tcp: connection refused")` → runtime.
  - Implement:
    - `internal/mcpclient/mcpclient.go`: add `UnsupportedTransportError` and return it at line 40.
    - `internal/agentrun/mcp.go`: add `classifyConnectError` and replace the inline condition at `internal/agentrun/mcp.go:38` with `classifyConnectError(connErr) == CauseConfig`.
  - No CHANGELOG entry (D-AG7).
  - Evidence, unchanged: `go test -race ./internal/mcpclient/...` (`internal/mcpclient/mcpclient_test.go` zero diff); `go test -run 'TestMCPServers_UnsetHeaderEnvConfigError|TestMCPServers_InvalidServerNoConnect|TestOutcomeMapping_Causes' ./pkg/runner` (not touched, so without `-race`); cmd evidence `go test -run 'TestIntegration_MCP' ./cmd`.
  - Verify: `go test -race ./internal/mcpclient/... ./internal/agentrun/...`; `golangci-lint run ./internal/mcpclient/... ./internal/agentrun/...`.

- [x] T2: `connectMCP` reports a structured setup error — **R2**. Budget: 20 min
  - `internal/agentrun/mcp.go: connectMCP` returns `(*mcpclient.Router, *mcpSetupError)`. It keeps its order, its verbose lines and the router close on failure (`internal/agentrun/mcp.go:35-56`).
  - Add `mcpSetupError` with `mainFailure() *Failure`, which gives today's `Msg`/`Err`/cause for connect, list and register (`internal/agentrun/mcp.go:37-55`). The call site at `internal/agentrun/run.go:118-121` uses it.
  - `nestedDetail` is not added here: it has no reader until T13a.
  - No RED (refactor). Evidence, unchanged: `go test -run 'TestOutcomeMapping_Causes|TestMCPServers_UnsetHeaderEnvConfigError|TestMCPServers_DuplicateNameConfigError' ./pkg/runner` (not touched, so without `-race`); `go test -race ./internal/agentrun/...` (`mcp_servers_test.go`, `hook_mcp_test.go`, `tools_option_test.go` unchanged).
  - Verify: `go test -race ./internal/agentrun/...`; `golangci-lint run ./internal/agentrun/...`.

### S2 — Nested Runs through `agentrun` (R1, R4, R5, R6, R8)

Order: T2 → T3 → T4 → T5 → T6. T7a–T7c and T8a–T8c start after T4 (they use its helpers) and touch only new test files, so they can run in parallel with T5–T6. T9 runs any time before T11b. T10 needs T6, T7 and T8. T11a → T11b follow T10 and T2.

- [x] T3: the nested entry `CallAgent` lands as an adapter over today's engine — **R1 (D5), R8 (parity helper), D3**. Budget: 30 min
  - New `internal/agentrun/nested.go`:
    - `Parent` with the fields fixed above, without `Construct`;
    - `CallAgent(ctx, call, parent)`, which returns `tool.ExecuteCallAgent(ctx, call, tool.ExecuteOptions{…})` with every `Parent` field copied to the field of the same name. `ParentModel` and `MCPRouter` stay zero; today's values have no effect (`internal/tool/tool.go:333-335`, and `ParentModel` is never read).
  - `internal/agentrun/dispatch.go: executeToolCalls`: replace the `execOpts` literal (`internal/agentrun/dispatch.go:65-82`) with a `Parent` literal built as the design choices say. Dispatch calls `CallAgent` at line 133. Add `runState.allowedHosts`, which `Run` sets to `cfg.AllowedHosts`. `tool.ExecContext.AllowedHosts` (`internal/agentrun/dispatch.go:88`) and `Parent.AllowedHosts` read it.
  - `pkg/runner/bedrock_parity_test.go: parityNested` (`pkg/runner/bedrock_parity_test.go:131-141`) calls `agentrun.CallAgent(ctx, <the same ToolCall>, agentrun.Parent{GlobalConfig: cfg, AllowedAgents: []string{"parity-nested"}, MaxDepth: 3, Stderr: io.Discard})`. Depth is 0, there is no budget and no artifacts, and the call ID `direct-delegation` and the arguments are the same. The import block swaps `internal/tool` for `internal/agentrun`. No other line in the file changes.
  - No RED (adapter; same engine). Evidence, unchanged:
    - `go test -race -run 'TestBedrock_AWSRunParity|TestRun_SubAgent|TestRun_IndependentCacheChoices|TestToolObserverSubAgentNoHook|TestMCPServers_SubAgentNotInherited|TestTools_SubAgentNotInherited|TestRun_VerboseCacheCounts|TestMaxTurnsOption_SubAgentNotInherited' ./pkg/runner`;
    - `go test ./internal/tool/...` (not touched);
    - cmd evidence: `go test -run 'TestIntegration_SubAgent|TestIntegration_Tools_MixedWithSubAgents|TestRun_SubAgent' ./cmd`.
  - Verify: `go test -race ./internal/agentrun/... ./pkg/runner/...`; `golangci-lint run ./internal/agentrun/... ./pkg/runner/...`.

- [x] T4: move `call_agent_open_test.go` to `agentrun` — **R8**. Budget: 20 min
  - New `internal/agentrun/call_agent_open_test.go`. It holds the six tests from `internal/tool/call_agent_open_test.go:114-377` (`TestExecuteCallAgent_ConfigFileFallback`, `TestExecuteCallAgent_OllamaNoKey`, `TestExecuteCallAgent_NilGlobalConfigEnvOnly`, `TestExecuteCallAgent_OpenRouterAttribution`, `TestExecuteCallAgent_SetupErrorText`, `TestExecuteCallAgent_NestedRetry`) and that file's helpers (`internal/tool/call_agent_open_test.go:16-112`, plus `strPtr` at line 207).
    - The only edits are those the assertion-discipline rule allows: `ExecuteCallAgent(` → `CallAgent(`, `ExecuteOptions{` → `Parent{`, `CallAgentToolName` → `tool.CallAgentToolName`, and the `ExecuteCallAgent()` message prefix at lines 141, 168, 188 and 249.
    - Every table row, server body, env value and expected string is byte-identical.
  - `setupToolTestAgentsDir` and `writeToolTestAgent` are copied byte-identical into `internal/agentrun/helpers_test.go` (helper table).
  - Delete `internal/tool/call_agent_open_test.go`. Depends on reads: its helpers (`unsetEnv`, `headerRecorder`, the three text-server constructors, `runHelper`, `strPtr`) have no caller elsewhere in `internal/tool` (repository search at HEAD).
  - Pre-move evidence: `go test -race -run 'TestExecuteCallAgent_ConfigFileFallback|TestExecuteCallAgent_OllamaNoKey|TestExecuteCallAgent_NilGlobalConfigEnvOnly|TestExecuteCallAgent_OpenRouterAttribution|TestExecuteCallAgent_SetupErrorText|TestExecuteCallAgent_NestedRetry' ./internal/tool` passes at the base.
  - Record the six functions' assertion-ledger rows in the checkpoint: each original assertion and the file and function where it now lives.
  - Verify: `go test -race ./internal/agentrun/... ./internal/tool/...`; `golangci-lint run ./internal/agentrun/... ./internal/tool/...`.

- [x] T5: move the validation, success and request-shaping group of `tool_test.go` — **R8, D-AG9**. Budget: 30 min
  - New `internal/agentrun/call_agent_test.go`, holding these 11 functions from `internal/tool/tool_test.go:132-731` under the same edit rules: `TestExecuteCallAgent_EmptyAgentName`, `TestExecuteCallAgent_EmptyTask`, `TestExecuteCallAgent_AgentNotAllowed`, `TestExecuteCallAgent_DepthLimitReached`, `TestExecuteCallAgent_AgentNotFound`, `TestExecuteCallAgent_Success`, `TestExecuteCallAgent_ParamsPresence`, `TestExecuteCallAgent_CacheChoicePerTurn`, `TestExecuteCallAgent_DynamicContextOutsideStaticPrefix`, `TestExecuteCallAgent_WithContext`, `TestExecuteCallAgent_WithoutContext`.
    - The `ExecuteCallAgent()` message prefixes at `internal/tool/tool_test.go:344`, `internal/tool/tool_test.go:427` become `CallAgent()`.
  - In `internal/tool/tool_test.go`:
    - delete those 11 whole functions;
    - change the section comment at `internal/tool/tool_test.go:130` to `// --- Phase 7a: call_agent argument validation tests ---` (D-AG9, comment-only);
    - leave the section comments at lines 219, 733 and 918 byte-identical. R8 allows no other edit; they are cosmetic and stay;
    - trim only the imports that no remaining code uses.
  - Pre-move evidence: `go test -race -run 'TestExecuteCallAgent_' ./internal/tool` passes at the base.
  - Record the 11 ledger rows.
  - Verify: `go test -race ./internal/agentrun/... ./internal/tool/...`; `golangci-lint run ./internal/agentrun/... ./internal/tool/...`.

- [x] T6: move the error, memory, lookup and dispatch group of `tool_test.go` — **R8 (rule 4), D-AG9**. Budget: 30 min
  - Append to `internal/agentrun/call_agent_test.go` these 10 functions under the same edit rules: `TestExecuteCallAgent_APIError`, `TestExecuteCallAgent_MaxTurnsConfigured` (with its **unchanged** needle `sub-agent exceeded maximum conversation turns (2)` at `internal/tool/tool_test.go:805`; R7 rewrites it in T13b), `TestExecuteCallAgent_DepthLimitNoTools`, `TestExecuteCallAgent_Timeout`, `TestExecuteCallAgent_MemoryEnabled_LoadsIntoPrompt`, `TestExecuteCallAgent_MemoryEnabled_AppendsEntry`, `TestExecuteCallAgent_MemoryDisabled_NoFileCreated`, `TestExecuteCallAgent_MemoryEnabled_Error_NoEntryAppended`, `TestExecuteCallAgent_LocalDirPropagated`, `TestDispatchToolCall_PassesArtifactContext`.
  - `TestDispatchToolCall_PassesArtifactContext` follows R8 rule 4:
    - The `tool.ToolEntry` capture registry is byte-identical apart from qualifiers.
    - The run state is `&runState{cfg: &agent.AgentConfig{}, registry: registry, verbose: true, stderr: os.Stderr, workdir: "/tmp/workdir", allowedHosts: []string{"example.com"}, artifactDir: artifactDir, artifactTracker: tracker}`.
    - The call is `results, f := rs.executeToolCalls(context.Background(), []provider.ToolCall{tc})`, with `t.Fatalf` when `f != nil` (harness), then `result := results[0].Result`.
    - The non-error check and the four `capturedEC` assertions (`internal/tool/tool_test.go:1399-1418`) are unchanged.
    - Its doc comment (`internal/tool/tool_test.go:1356-1357`) and the inline comments at lines 1380 and 1396 are reworded to name `executeToolCalls` and the run state.
  - In `internal/tool/tool_test.go`:
    - delete those 10 whole functions;
    - the two helpers at `internal/tool/tool_test.go:24-42` leave the file. Depends on reads: their last callers are the functions moved in T4–T6. `TestCallAgentTool_Definition`, `TestCallAgentTool_EmptyAgents` and `TestEffectiveAllowedHosts` do not call them;
    - change the doc comment at `internal/tool/tool_test.go:1195` to `// TestEffectiveAllowedHosts tests the nil-vs-empty-slice inheritance logic used when a call_agent Nested Run starts.` (D-AG9, comment-only; the function body is byte-identical);
    - the import block shrinks to `reflect`, `strings` and `testing`.
  - Diff check (R8): `git diff 339fcd5 -- internal/tool/tool_test.go` shows only whole-function removals, the helper and import removals, and the two comment lines.
  - Pre-move evidence: `go test -race -run 'TestExecuteCallAgent_|TestDispatchToolCall_PassesArtifactContext' ./internal/tool` passes at the base.
  - Record the 10 ledger rows.
  - Verify: `go test -race ./internal/agentrun/... ./internal/tool/...`; `golangci-lint run ./internal/agentrun/... ./internal/tool/...`.

- [x] T7: characterization of nested results through `CallAgent` (parent; split below) — **R5, R6, R4, D7, D-AG10**
  - All three subtasks add tests to new files only. Each records its passing run before T10. Expected values are the probe table's observed values; there is no RED.
  - Fixtures: sub-agents written with `writeToolTestAgent`; providers are real, against `testutil.NewMockLLMServer` through `AXE_ANTHROPIC_BASE_URL`; `GlobalConfig: &config.GlobalConfig{}` unless a row says otherwise.
  - [x] T7a: setup failure text and check order — **R5**. Budget: 30 min
    - New `internal/agentrun/nested_result_test.go`:
      - `TestCallAgent_CheckOrder` (table, one row per fixture-reachable adjacent pair, plus the long-name row). Each row breaks the sub-agent in two places and asserts the exact wrapped text of the earlier failure (probes 4, 9–11):
        - model `/` with workdir `~/x` and `HOME` empty → the `invalid model for agent` text;
        - workdir `~/x` with `HOME` empty, plus files `["["]` → the `failed to resolve workdir for agent` text;
        - files `["["]` plus skill `missing/SKILL.md` → the `failed to resolve files for agent` text;
        - skill `missing/SKILL.md` plus `ANTHROPIC_API_KEY` empty and no config key → prefix `Error: sub-agent "h" failed - failed to load skill for agent "h": skill not found: tried ` and suffix `. You may retry or proceed without this result.`;
        - a 4096-byte agent name not in `AllowedAgents` → `call_agent error: agent "<name>" is not in this agent's sub_agents list`, 4161 bytes.
      - `TestCallAgent_SetupFailureText` (table): workdir, files and skill, each broken alone, with the exact wrapped texts from probes 10–11. `IsError` is true and `CallID` is the call's ID.
      - `TestCallAgent_MCPFailureText` (table) uses one sub-agent TOML server per row and the exact or prefix/suffix texts of probe 12:
        - connect refused (a local URL on closed port 1);
        - unset header variable;
        - list error, through `newListErrorMCPServer` (lands here);
        - register collision, through two `newMCPServersTestServer(t, "greet")` servers.

        Each row also asserts that no LLM request was made.
    - Verify: `go test -race ./internal/agentrun/...`; `golangci-lint run ./internal/agentrun/...`.
  - [x] T7b: budget rows, verbose line counts and the no-tools-sent rule — **R5, R6, D7, D-AG10**. Budget: 30 min
    - In `internal/agentrun/nested_result_test.go`:
      - `TestCallAgent_BudgetBeforeFirstCall`: `BudgetTracker` from `budget.New(5)` with `Add(3, 3)`, verbose stderr buffer. The result is the probe 6 text with `IsError` true, the mock count is 0, and the stderr buffer has exactly two `[sub-agent] "h" failed: budget exceeded before first LLM call` lines.
      - `TestCallAgent_BudgetAfterResponse` (table). Memory is enabled with `XDG_DATA_HOME=t.TempDir()` in every row, and each row asserts the memory file holds one entry whose task is `Task: T` and whose result is the row's result text:
        - final-text row: `budget.New(5)`, one `testutil.AnthropicResponseWithTokens("final", 10, 10)`. Result `final`, `IsError` false, 1 request (edge row "final response pushes the budget over").
        - tool-use row (the stop-before-tools branch, `internal/tool/tool.go:414-417`): sub-agent `tools = ["read_file"]`, `budget.New(5)`, one `testutil.AnthropicToolUseResponseWithTokens("reading", <one read_file call>, 10, 10)`. Result `reading`, `IsError` false, exactly 1 request (the tool never runs).
        - turn > 0 row (the before-call branch with an earlier response, `internal/tool/tool.go:386-388`): sub-agent `sub_agents = ["g"]` with `Parent{MaxDepth: 3}` and `budget.New(45)`. The sub-agent's first reply is `testutil.AnthropicToolUseResponse("Delegating", <call_agent g>)` (10+20 tokens); the grandchild answers `testutil.AnthropicResponseWithTokens("g done", 10, 10)`, which exhausts the shared tracker (50 of 45). The sub-agent's turn-2 check then stops it: result `Delegating`, `IsError` false, exactly 2 requests (sub-agent, grandchild).

        All rows pass against today's engine through T3's adapter, before T10.
      - `TestCallAgent_VerboseFailureLineCount` (table):
        - provider-call failure (`testutil.AnthropicErrorResponse(500, "api_error", "boom")`, `[retry]` omitted) → 2 `failed:` lines, and no `Duration:`, `[turn` or `Tokens:` line in the buffer (pins the top-level-only `Duration:` print of the design choices);
        - load failure (unknown agent dir) → 1 line;
        - task of 80 characters → the `Calling` line shows it whole;
        - 81 characters → the first 80 plus `...`;
        - nil `Stderr` with `Verbose` true → no panic, and the same result text.
      - `TestCallAgent_ToolCallsWithoutToolsCountAsDone`: a sub-agent with no `tools` and no `sub_agents`; the mock replies with `testutil.AnthropicToolUseResponse("partial", <one read_file call>)`. The result is `partial` with `IsError` false, there is 1 request, and the request body has no `"tools"` key (edge row).
    - Verify: `go test -race ./internal/agentrun/...`; `golangci-lint run ./internal/agentrun/...`.
  - [x] T7c: memory warnings, ignored own ceilings and a zero timeout — **R4**. Budget: 30 min
    - In `internal/agentrun/nested_result_test.go`:
      - `TestCallAgent_MemoryWarnings` (table):
        - memory `path` set to a directory, verbose off → stderr buffer empty (edge row);
        - same, verbose on → the three `[sub-agent] Warning:` lines of probe 14, in that order, with the directory path in place of `<dir>`;
        - `max_entries = 1` with one stored entry, verbose on → the probe 15 line.
      - `TestCallAgent_OwnCeilingsIgnored` (table):
        - sub-agent `sub_agents = ["g"]` with `[sub_agents_config] max_depth = 1`, `Parent{Depth: 0, MaxDepth: 3}` → the nested request offers `call_agent`, so its own `max_depth` is ignored;
        - sub-agent `[budget] max_tokens = 1`, `tools = ["read_file"]`, nil `BudgetTracker`, replies tool-use then `final` → 2 requests and result `final`, so its own budget is ignored.
      - `TestCallAgent_ZeroTimeoutUsesParentContext` (table, `Parent.Timeout` 0). The server blocks until `r.Context().Done()` or for 1.5 s:
        - parent context with a 300 ms deadline → wrapped text containing `context deadline exceeded`, returned in under 3 s;
        - no parent deadline and a server delay of 1.2 s → success. This shows there is no own deadline.
    - Verify: `go test -race ./internal/agentrun/...`; `golangci-lint run ./internal/agentrun/...`.

- [x] T8: characterization of nested runs inside a parent run (parent; split below) — **R4, R5, R6, R9**
  - Tests go in the new `internal/agentrun/nested_run_test.go`. They drive `Run` with a parent and real sub-agents, with `Construct: nil` or `realAnthropic` and the Anthropic mock. They identify each agent's requests by its system prompt in the body.
  - Each subtask records its passing run before T10. There is no RED.
  - [x] T8a: stdin, streaming, tool order and diagnostics — **R4, R5**. Budget: 30 min
    - `TestRun_NestedNeverReadsStdin`: the parent `Spec` has pre-built `Messages` and `Stdin: &recordingReader{}`, and the parent delegates once. Afterwards the reader's count is 0.
    - `TestRun_NestedNeverStreams`: the child TOML has `stream = true`, and the parent `Spec` has `StreamWriter: buf`. The child's request bodies have no `"stream":true` and the parent's tool result for the child is the child's text (edge row "`stream = true`"). The request-body check is the pre-switch evidence; `buf` is not asserted, because a parent with tools never streams to it. T12 adds a fake row asserting `Streams() == 0`.
    - `TestCallAgent_NestedToolOrder`: the sub-agent has `sub_agents = ["g"]` and `tools = ["read_file"]`. Its request's `tools[].name` order is `call_agent`, then `read_file` (D6).
    - `TestRun_NestedPrintsNoTopLevelDiagnostics`: a verbose parent with `MaxTokens` 45, a parent tool-use reply of 10+20 tokens and a child reply of 10+10 tokens. Parent stderr has exactly:
      - 2 `[turn ` lines (both turn 1);
      - 1 `Tokens:` line and 1 `Duration:` line;
      - 1 `budget exceeded: used 50 of 45 tokens` line;
      - 1 `[sub-agent] Calling` line and 1 `completed in` line;
      - 0 `[mcp]` lines.

      The Outcome cause is `ceiling`.
    - Verify: `go test -race ./internal/agentrun/...`; `golangci-lint run ./internal/agentrun/...`.
  - [x] T8b: artifact environment and routing — **R4 (row 22)**. Budget: 30 min
    - Both tests set `t.Setenv("AXE_ARTIFACT_DIR", "")` first, and neither uses `t.Parallel`.
    - `TestRun_NestedLeavesArtifactEnv`:
      - setup: parent `Spec.ArtifactDir: t.TempDir()`, the parent delegates once, and the child has `[artifacts] enabled = true`;
      - a `ToolObserver` reads `os.Getenv("AXE_ARTIFACT_DIR")` when the `call_agent` event arrives;
      - expected: the value equals the parent's directory, and no other directory is created under `XDG_CACHE_HOME`.
    - `TestRun_NestedArtifactRouting`:
      - setup: parent `Spec.ArtifactDir` P. The child has `tools = ["write_file"]`, `sub_agents = ["g"]` and its own `[artifacts] enabled = true` with `dir` set to another temp dir Q. The grandchild has `tools = ["write_file"]`. Each agent makes one call per turn, so the mock order is fixed.
      - the child writes `a.txt` with `artifact = "true"`: `P/a.txt` exists, `Q/a.txt` does not, and the parent's `Outcome.Artifacts` lists `a.txt`;
      - the grandchild's `write_file` result, read with `anthropicToolResults` (lands here) from the grandchild's second request, is `artifact directory not configured for this agent` with `IsError` true (`internal/tool/write_file.go:141-147`).
    - Verify: `go test -race ./internal/agentrun/...`; `golangci-lint run ./internal/agentrun/...`.
  - [x] T8c: deadline, sibling budget and retry under a deadline — **R4, R6, R9, D-AG8 (nested only)**. Budget: 30 min
    - `TestCallAgent_DeadlineFromTopLevel` (table):
      - `CallAgent` with `Parent{Depth: 1, MaxDepth: 3, Timeout: 1}`; the sub-agent has its own `timeout = 100`, and the server blocks until the request context ends. The result is a wrapped failure containing `context deadline exceeded`, returned in under 5 s. This row is the discriminating one: with a context that has no deadline, only `Parent.Timeout` can end a depth-2 run in time;
      - `Run` with a top-level `sub_agents_config.timeout = 1`, child → grandchild, and a grandchild with `timeout = 100` whose server blocks. The parent's tool result for the child is a wrapped failure, and `Run` returns in under 5 s. This row is supporting evidence only: the child's own 1 s deadline also bounds the grandchild, so it cannot tell the two deadlines apart.
    - `TestRun_NestedBudgetSiblings` (table). The parent sends two `call_agent` calls (A and B) in one turn, and `Spec.MaxTokens` is 45. Parent tool-use is 10+20 tokens; A's reply is 10+10 tokens, so A's response pushes the budget over. A has memory enabled.
      - row `parent parallel = false`: the calls run in model order;
      - row `parallel omitted`: B's sub-agent has one MCP server reached through a gate `httptest` server. The gate polls (up to 10 s) for A's memory file before proxying to `newMCPServersTestServer`. A's memory is saved only after A's turn loop has added its tokens, and B checks the budget only after its MCP servers connect (`internal/tool/tool.go:288-336`), so B's check deterministically sees the exhausted budget.
      - Both rows assert:
        - A's result is A's text with `IsError` false, and A's memory entry exists;
        - B's result is the probe 6 wrapped text, and no request carries B's system prompt;
        - the parent makes no further request, stderr has exactly one `budget exceeded:` line, and the cause is `ceiling`.
    - `TestCallAgent_RetryWithinDeadline` (R9):
      - setup: the sub-agent has `[retry] max_retries = 3`, `backoff = "fixed"`, `initial_delay_ms = 5000`, `max_delay_ms = 5000`; the server always answers 429 (`rate_limit_error`); `Parent.Timeout` is 1;
      - expected: a wrapped failure, returned in under 5 s (the backoff).
    - Verify: `go test -race ./internal/agentrun/...`; `golangci-lint run ./internal/agentrun/...`.

- [x] T9: D-AG8 characterization at the top level — **R6, D-AG8**. Budget: 15 min. Location per decision D-AG11 (new file in `pkg/runner`).
  - New `pkg/runner/negative_max_tokens_test.go: TestRun_NegativeMaxTokensSingleShot`. It goes through public `Run` with an agent that has no tools, `MaxTokens` pointing to -1, and one `testutil.AnthropicResponseWithTokens("hello", 3, 4)`. Assert the probe 13 values:
    - exactly 1 request, and stdout `hello`;
    - `IsBudgetExceededError(err)`, with `Error()` equal to `budget exceeded: used 7 of -1 tokens; increase --max-tokens or reduce prompt/tool output`;
    - stderr `budget exceeded: used 7 of -1 tokens\n`.

    `axe run` maps this error to exit 4, which the existing cmd budget tests pin (`go test -run 'TestRun_BudgetExceeded' ./cmd`).
  - Passes before T11b, and again unchanged after T11b and T13b.
  - Verify: `go test -race ./pkg/runner/...`; `golangci-lint run ./pkg/runner/...`.

- [ ] T10: the nested engine moves into `agentrun`; the old engine leaves `internal/tool` — **R1**. Budget: 30 min
  - Pure move, no behaviour change. In `internal/agentrun/nested.go`, the body of `CallAgent` becomes today's `ExecuteCallAgent` body (`internal/tool/tool.go:92-372`), with `opts` typed `Parent`.
  - The helpers move as:
    - `runConversationLoop` → `nestedConversationLoop`. Its grandchild `ExecuteOptions` literal (`internal/tool/tool.go:433-447`) becomes a `Parent` literal without `ParentModel` and `MCPRouter`, and it recurses through `CallAgent`.
    - `dispatchToolCall` → `dispatchNestedToolCall`.
    - `errorResult` → `nestedErrorResult`.
  - Qualifiers become `tool.NewRegistry`, `tool.RegisterAll`, `tool.CallAgentTool`, `tool.CallAgentToolName`, `tool.EffectiveAllowedHosts` and `tool.ExecContext`.
  - The local `defaultMaxConversationTurns` is dropped in favour of `internal/agentrun/prepare.go:27`.
  - The two nested anchors move with their code unchanged; T12 consolidates them (D10).
  - `internal/tool/tool.go` keeps only `CallAgentToolName`, `CallAgentTool` and `EffectiveAllowedHosts` (`internal/tool/tool.go:23-86`). Everything else in the file leaves with the move: the options type, the entry, the loop, the second dispatch, the error wrapper, the turn-limit constant, and the imports nothing else uses.
    - Depends on reads: `internal/agentrun/dispatch.go:133` (switched in T3); `pkg/runner/bedrock_parity_test.go:137-140` (T3); `internal/tool/call_agent_open_test.go` (deleted in T4); the `internal/tool/tool_test.go` callers (moved in T5 and T6). Every remaining reader is inside the deleted code. Runs after T6.
  - `internal/tool/registry.go:94`: the comment reads `// Both cmd/run.go and internal/agentrun call this after NewRegistry().` (D11).
  - No RED (move). Evidence, all unchanged: `go test -race ./internal/agentrun/... ./internal/tool/...` (every T4–T8 test), `go test ./pkg/runner/...` (not touched, so without `-race`), and cmd evidence `go test ./cmd/...`.
  - R1 checks after this task:
    - `go build ./...` passes;
    - `go list -deps ./internal/tool | grep -c internal/agentrun` prints `0`;
    - `git grep -n -E '\bExecuteCallAgent\b|\bExecuteOptions\b|\brunConversationLoop\b|\bdispatchToolCall\b' -- '*.go'` prints nothing.
  - Verify: `golangci-lint run ./internal/agentrun/... ./internal/tool/...`.

- [ ] T11: top-level pieces the nested run will share (parent; split below) — **R2, R6 (enabling S3)**
  - [ ] T11a: `openProvider` and `newRequest` — **D10**. Budget: 20 min
    - In `internal/agentrun/run.go`, add `openProvider` around the one `provider.Open` call (`internal/agentrun/run.go:43-51`). It carries `// @anchor:provider:configuration Open the provider of a Main or Nested Run from its model, [retry] and the constructor seam; Main Runs also pass overrides, and Nested setup text stays path-free.` This anchor replaces the one at `internal/agentrun/run.go:43`, which moves with the call and is not left behind.
    - Add `newRequest`. It builds the request of `internal/agentrun/run.go:74-96` and carries `// @anchor:provider:policy Resolve each run's own cache choice, defaulting to enabled, at every depth.` on the cache choice.
    - `Run` uses both, and its error mapping stays where it is. The nested code still has its own `Open` and request until T12.
    - No RED (refactor). Evidence, unchanged: `go test -race ./internal/agentrun/...`; `go test -run 'TestRun_OpenErrorMapping|TestRun_ParamsOutput|TestBedrock_AWSRunParity|TestCredentialsOption_' ./pkg/runner` (not touched, so without `-race`).
    - Verify: `go test -race ./internal/agentrun/...`; `golangci-lint run ./internal/agentrun/...`.
  - [ ] T11b: `turnLoop` — **R6, D-AG8**. Budget: 30 min
    - New `internal/agentrun/loop.go`. Move the turn loop (`internal/agentrun/run.go:252-362`) out of `Run` and into `(*runState).turnLoop`, as the design choices say. Add the `runState` fields `maxTurns`, `observer` and `streamEnabled`. The verbose `Duration:` print on a send failure (`internal/agentrun/run.go:276-278`) stays in `Run`, which prints it only when `loopResult.failure.ProviderCall` is true; `turnLoop` has no start time and prints no `Duration:` line.
    - `Run` keeps the single-shot path (`internal/agentrun/run.go:194-227`, no budget check before its call), the post-loop budget line and summary (`internal/agentrun/run.go:364-378`), and the Outcome build.
    - The turn-0 path for an exhausted budget is unchanged. It breaks with `budgetExceeded` and a nil response, so the top-level behaviour with a negative `MaxTokens` and tools is kept exactly (D-AG8).
    - No nested branch is added yet; it lands in T13b with its first reader.
    - No RED (refactor). Evidence, unchanged:
      - `go test -race ./internal/agentrun/...` (`TestRun_BudgetTracking`, `TestRun_MaxTurnsConfigured`, `TestRun_ParallelCallsOverlap` and the hook and observer copies);
      - `go test ./pkg/runner/...` (not touched, so without `-race`; T9, `TestRun_BudgetExceeded`, `TestToolObserverDryRunAndBudget`);
      - cmd evidence: `go test -run 'TestRun_BudgetExceeded|TestRun_BudgetJSON_IncludesFields|TestRun_BudgetTomlUsedWhenFlagZero|TestRun_MaxTurns' ./cmd`.
    - Verify: `golangci-lint run ./internal/agentrun/...`.

### S3 — Bug fixes and approved rewrites (R3, R7; completes R2 and R6)

T12 → T13a → T13b, in sequence (all edit `nested.go`). Each lands one behaviour change, and its RED is observed against the previous task.

- [ ] T12: nested runs open their provider and build their request through the shared pieces — **R3 (`response_format`), D4, D10**. Budget: 30 min
  - Test first, in the new `internal/agentrun/nested_fixes_test.go`:
    - `TestCallAgent_ResponseFormat` (table). The sub-agent model is `openai/gpt-4o` with `AXE_OPENAI_BASE_URL` pointing at the mock and `testutil.OpenAIResponse` replies. Each row first runs the same TOML as a top-level `Run` against the same mock and takes the `response_format` value from its first request body. Rows:
      - `response_format = "json_object"`: the nested first request's `response_format` JSON equals the top-level value (compare compacted `json.RawMessage`);
      - table form `type = "json_schema"` with a `[params.response_format.schema]`: equal as above;
      - key omitted: the nested body has no `response_format` key (guard; passes before and after);
      - `json_object` with `tools = ["read_file"]`, replies tool-call then final: both nested request bodies carry the top-level value (edge row).

      RED against T11b on the first, second and fourth rows: the nested request carries no response format, because the request literal at `internal/tool/tool.go:256-265` leaves it out.
    - `TestRun_ConstructReachesNestedRuns` (D4):
      - setup: the parent model is `anthropic/…` and the child model is `openai/gpt-4o`, with API keys for both in `config.toml`. `AXE_OPENAI_BASE_URL` points at a closed `httptest` server, so nothing leaves the machine before the switch. `Construct` is `constructByName(map[string]provider.Provider{"anthropic": parentFake, "openai": childFake})`, both `scriptedProvider`. `constructByName` lands here.
      - expected: `childFake.RequestCount()` is 1, and the parent's second request carries the tool result `child text` with `IsError` false.
      - RED against T11b: the child uses the default constructor and fails with connection refused.
    - Add a `fake` row to T8a's `TestRun_NestedNeverStreams` (an addition; the pre-switch row is unchanged). Same TOMLs except that, in this row only, the child uses `model = "openai/gpt-4o"` with an OpenAI key in `config.toml` (keeping `stream = true`) so `constructByName` can tell parent and child apart, as `TestRun_ConstructReachesNestedRuns` does; `Construct: constructByName` returning a `scriptedProvider` for the parent and a `scriptedStreamProvider` (`internal/agentrun/helpers_test.go:155-180`) for the child, whose queue holds one `*provider.Response`. Expected: the child fake's `Streams()` is 0 and `Sends()` is 1. Before T12 this row cannot reach the child, so it lands here and passes at once; the behaviour it pins (no nested streaming) is unchanged.
  - Implement in `internal/agentrun/nested.go`:
    - the nested `Open` goes through `openProvider` with `Construct: parent.Construct`, keeping today's error texts (`internal/tool/tool.go:233-239`);
    - the nested request goes through `newRequest`;
    - add `Parent.Construct` and `runState.construct`. `Run` sets it from `spec.Construct`. Dispatch and the grandchild `Parent` in `nestedConversationLoop` pass it on;
    - delete the two moved nested anchors. The `openProvider` and `newRequest` anchors now cover both depths (D10). Depends on reads: none; the anchored code is replaced in this task.
  - `CHANGELOG.md` `[Unreleased]` → `### Fixed` gains the R11 `response_format` entry verbatim: "Sub-agents now send their own `params.response_format`. Previously it was ignored for sub-agent runs."
  - Evidence, unchanged: every T4–T9 test; `go test -run 'TestBedrock_AWSRunParity|TestRun_IndependentCacheChoices|TestCredentialsOption_' ./pkg/runner` (not touched, so without `-race`).
  - Verify: `go test -race ./internal/agentrun/...`; `golangci-lint run ./internal/agentrun/...`.

- [ ] T13: one dispatch, one MCP setup and one loop at every depth (parent; split below) — **R2, R3, R6, R7**
  - [ ] T13a: nested dispatch and MCP through the single implementations — **R2, R3 (parallel tool calls)**. Budget: 30 min
    - Test first, in `internal/agentrun/nested_fixes_test.go`: `TestCallAgent_ParallelToolCalls` (table). It follows `TestRun_ParallelCallsOverlap` (`internal/agentrun/dispatch_test.go:18`) and reuses `overlapCommand` (`internal/agentrun/dispatch_test.go:14-16`).
      - setup: the sub-agent has `tools = ["run_command"]` and `workdir` set to a temp dir. The mock's child replies are an Anthropic tool use with two `run_command` calls (`call_a`, `call_b`), then a final text. The results come from the child's second request through `anthropicToolResults`.
      - Poll counts follow `TestRun_ParallelCallsOverlap`: 100 polls for the overlapping rows (1 and 3), 10 polls for the sequential row (2).
      - row 1, sub-agent `parallel` omitted, through `CallAgent`: both results contain their `saw-` marker. RED against T12, where call A waits out its bound before B starts.
      - row 2, sub-agent `[sub_agents_config] parallel = false`: `call_a` has no `saw-b`, and `call_b` has `saw-a` (the sequential guard, which passes before and after).
      - row 3, through `Run`: the parent sets `parallel = false` and the sub-agent omits it. Both markers are present. RED against T12.
    - Implement:
      - T13a splits `runNested` out of `CallAgent`: `CallAgent` keeps argument validation, the depth check and the verbose `Calling` line, and calls `runNested` for everything from the sub-agent load on (still ending in `nestedConversationLoop` and `nestedErrorResult` until T13b). `runNested` builds a nested `runState` (design choices; add `nested`, `subAgentTimeout` and `defaultArtifactWrite`). Its tool calls go through `(*runState).executeToolCalls`, which replaces `dispatchNestedToolCall` and the inline grandchild `Parent` in `nestedConversationLoop`. The loop itself stays until T13b.
      - In `executeToolCalls`: the `[mcp] Routing` line prints only when `!rs.nested`; `tool.ExecContext.DefaultArtifactWrite` reads `rs.defaultArtifactWrite`; the grandchild `Parent` takes `Timeout` from `rs.subAgentTimeout` and sets its artifact fields only when `!rs.nested`.
      - Nested MCP goes through `connectMCP(ctx, cfg.MCPServers, req, false, nil)`. Failures are wrapped with `mcpSetupError.nestedDetail()`, and the router closes when the nested run returns. The deadline still starts after MCP connects (`internal/tool/tool.go:322-330`).
      - Delete `dispatchNestedToolCall`. Depends on reads: `nestedConversationLoop`'s two dispatch calls, switched in this task.
    - `CHANGELOG.md` `### Fixed` gains the R11 parallel entry verbatim: "Sub-agents now run several tool calls from one turn concurrently, following their own `[sub_agents_config] parallel` setting (default true). Previously they always ran them one at a time."
    - Evidence, unchanged: T7a MCP rows, T8b routing, every moved test; `go test -run 'TestMCPServers_SubAgentNotInherited|TestTools_SubAgentNotInherited|TestToolObserverSubAgentNoHook|TestRun_SubAgent|TestOutcomeMapping_Causes' ./pkg/runner` (not touched, so without `-race`); cmd evidence `go test -run 'TestIntegration_SubAgent|TestIntegration_Tools_MixedWithSubAgents|TestRun_SubAgent|TestIntegration_MCP' ./cmd`. Apply the order-dependence stop rule.
    - Verify: `go test -race ./internal/agentrun/...`; `golangci-lint run ./internal/agentrun/...`.
  - [ ] T13b: the merged loop at every depth, the projection and the R7 rewrites — **R6, R7, R1 (no second loop), D2, D7, D10**. Budget: 30 min
    - Test first (the approved rewrites):
      - In `internal/agentrun/call_agent_test.go: TestExecuteCallAgent_MaxTurnsConfigured`, change only the needle `sub-agent exceeded maximum conversation turns (2)` to `failed - agent exceeded maximum conversation turns (2). You may retry or proceed without this result.` The `IsError` and request-count checks are unchanged. RED against T13a.
      - In `pkg/runner/max_turns_option_test.go` at line 191, change only the needle `sub-agent exceeded maximum conversation turns` to `agent exceeded maximum conversation turns`. It passes before and after; the point is that it is not vacuous.
    - Implement:
      - `turnLoop` gains the nested branches. At turn 0 with an exhausted, non-nil tracker, a nested run returns the ceiling failure. A nil tracker means no check and no accounting, and the `[turn N]` lines are guarded by `!rs.nested`.
      - `runNested` sends every request through `turnLoop` with `send` set to `prov.Send` (never streaming). That covers nested single-shot, so the no-tools-sent rule and the before-first-call check apply as today. On a loop failure, `runNested` prints the first verbose `failed:` line (D7).
      - `runNested` returns an `Outcome`; the projection in `CallAgent` follows the design choices. Memory is saved when `Err == nil`, with the `Task: …` user message and the result text, and only verbose warnings (`internal/tool/tool.go:346-360`).
      - Add `// @anchor:agentrun:integration Project a Nested Run's Outcome onto the call_agent tool result.` on `CallAgent` (D10).
      - Update the `Outcome.Err` comment (`internal/agentrun/spec.go:119`).
      - Delete `nestedConversationLoop`. Depends on reads: `runNested`, switched in this task.
    - `CHANGELOG.md` `### Fixed` gains the R11 max-turns entry verbatim: "A sub-agent that reaches its turn limit now reports `agent exceeded maximum conversation turns (N)` in the `call_agent` result, the same wording as top-level runs. Previously it read `sub-agent exceeded maximum conversation turns (N)`."
    - Evidence, unchanged:
      - every T4–T9 and T12–T13a test;
      - `go test -race ./pkg/runner/...` (including `TestBedrock_AWSRunParity`, `options_mapping_test.go` and `outcome_mapping_test.go`);
      - cmd evidence `go test ./cmd/...`.
    - `git diff 339fcd5 -- pkg/runner/max_turns_option_test.go` shows only line 191. Record the R7 row in the assertion ledger.
    - Verify: `go test -race ./internal/agentrun/... ./pkg/runner/...`; `golangci-lint run ./internal/agentrun/... ./pkg/runner/...`.

### S4 — Concurrency (R9)

- [ ] T14: race test for parallel nested runs — **R9**. Budget: 30 min. After T13b; may run in parallel with T15.
  - In `internal/agentrun/concurrency_test.go`, add `TestCallAgent_ConcurrentNestedRuns` (table). `funcProvider` lands here. Each fake answers by the request's system prompt and message count, so the order of parallel calls never matters.
    - row `parallel siblings`: the parent sends two `call_agent` calls in one turn. Each sub-agent has `tools = ["run_command"]` and makes two `run_command` calls (`echo a`, `echo b`) in one turn, then answers. One `Construct` serves the parent and both children: it returns a single `funcProvider` that routes each request by its system prompt (parent, child 1, child 2) and counts requests per prompt. Expected: the Outcome cause is `ok`, the parent's second request carries both children's texts, and each child's fake saw exactly 2 requests.
    - row `concurrent runs`: two goroutines run `Run` at the same time, each with its own constructor and its own parent and child fakes, and distinct prompts. Each run's fakes see only their own run's requests (edge row "Concurrent `runner.Run` calls with sub-agents").
  - New behaviour is covered by T12 and T13a. This test has no RED of its own; it must pass under `-race`.
  - Verify: `go test -race ./internal/agentrun/...`; `golangci-lint run ./internal/agentrun/...`.

### S5 — Docs and anchors (R11, D10, D11)

- [ ] T15: `GLOSSARY.md`, `AGENTS.md` and `TAGS.md` — **R11, D10, D11**. Budget: 20 min. After T13b; may run in parallel with T14.
  - `GLOSSARY.md:11`: append the sentence verbatim to the Agent Run entry: "`agentrun` is the single module behind the `axe run`, `Run`, and `call_agent` adapters." No other glossary change.
  - `AGENTS.md:44`: describe `internal/agentrun` as the engine for top-level and nested runs, and `internal/tool/tool.go` as the `call_agent` definition.
  - `TAGS.md`:
    - the `agentrun` meaning (`TAGS.md:18`) becomes "The internal Agent Run engine behind `runner.Run` and `call_agent`: Spec resolution, dry-run planning, the turn loop at every depth, the Options/Outcome adapter mapping and the Nested Outcome projection";
    - the `provider` meaning (`TAGS.md:17`) replaces "per-path setup calls for Main, Nested and gc runs" with "one setup call for Main and Nested runs and one for gc".
  - `docs/design/sub-agent-pattern.md` and `docs/src` are not changed (D11).
  - Discovery command:
    - it lists `@anchor:agentrun:integration` in `internal/agentrun/nested.go`, `provider:configuration` and `provider:policy` in `internal/agentrun/run.go`, and nothing in `internal/tool/tool.go`;
    - every registry entry matches at least one anchor.
  - Verify: `~/.agents/scripts/docs-lint --since 339fcd5` exits 0.

### Final — Integrated audit and milestone gates (R1, R8, R10, R11, R12)

- [ ] T16: mechanical audit and gates — **R1, R2, R8, R10, R11, R12**. Budget: 30 min
  - R1:
    - `go build ./...` passes;
    - `go list -deps ./internal/tool | grep -c internal/agentrun` prints `0`. That is the import-graph check: `internal/tool` does not import `internal/agentrun`;
    - this prints nothing: `git grep -n -E '\bExecuteCallAgent\b|\bExecuteOptions\b|\brunConversationLoop\b|\bdispatchToolCall\b' -- '*.go'`.
  - R2: `rg -n 'mcpclient\.Connect\(' internal/agentrun --glob '!*_test.go'` shows only `internal/agentrun/mcp.go`, and `rg -n 'registry\.Dispatch\(|\.Dispatch\(ctx' internal/agentrun --glob '!*_test.go'` shows only `dispatch.go`.
  - R8 test-name check. This must print nothing:

    ```sh
    comm -23 \
      <(git grep -h -o -E '^func Test[A-Za-z0-9_]+' 339fcd5 -- 'internal/tool/*_test.go' 'internal/agentrun/*_test.go' 'pkg/runner/*_test.go' 'cmd/*_test.go' | sort -u) \
      <(git grep -h -o -E '^func Test[A-Za-z0-9_]+' -- 'internal/tool/*_test.go' 'internal/agentrun/*_test.go' 'pkg/runner/*_test.go' 'cmd/*_test.go' | sort -u)
    ```

  - Zero-diff checks:
    - `git diff 339fcd5 -- cmd` prints nothing.
    - `git diff --stat 339fcd5 -- pkg/runner` lists only `pkg/runner/max_turns_option_test.go` (line 191) and `pkg/runner/bedrock_parity_test.go` (imports and the `parityNested` body), plus the new `pkg/runner/negative_max_tokens_test.go` (decision D-AG11; spec R8 as amended).
    - `git diff 339fcd5 -- internal/mcpclient/mcpclient_test.go` prints nothing.
    - In `git diff 339fcd5 -- internal/tool/tool_test.go`, every hunk is a whole moved function, a removed helper or import, or one of the two D-AG9 comment lines. `TestCallAgentTool_Definition`, `TestCallAgentTool_EmptyAgents` and the body of `TestEffectiveAllowedHosts` are byte-identical, and `git diff 339fcd5 -- internal/tool/verbose_test.go` prints nothing.
  - Assertion ledger: the checkpoint holds one row per moved function (27, from T4–T6), naming where each original assertion now lives, plus the one R7 change (T13b). Any assertion without a surviving copy is a blocker: stop and report.
  - R10, full apidiff of `pkg/runner` from the 003 base `339fcd5`. Run under bash. It must print nothing, additions included:

    ```sh
    tmp=$(mktemp -d) && git archive 339fcd5 | tar -x -C "$tmp" \
      && (cd "$tmp" && go run golang.org/x/exp/cmd/apidiff@v0.0.0-20261106192419-47ce03d25ef0 -w "$tmp/old.export" github.com/jrswab/axe/pkg/runner) \
      && go run golang.org/x/exp/cmd/apidiff@v0.0.0-20261106192419-47ce03d25ef0 "$tmp/old.export" github.com/jrswab/axe/pkg/runner; rm -rf "$tmp"
    ```

  - R11 docs:
    - `git diff 339fcd5 -- GLOSSARY.md` adds exactly the one sentence;
    - `git diff 339fcd5 -- CHANGELOG.md` adds exactly the three `### Fixed` entries from T12, T13a and T13b, and no MCP classification entry (D-AG7) and no negative-`MaxTokens` entry (D-AG8);
    - `AGENTS.md` and `TAGS.md` match T15, and the discovery command shows no `@anchor:` in `internal/tool/tool.go`;
    - `git diff 339fcd5 -- docs/src docs/design` prints nothing.
  - `rg -n '^var ' internal/agentrun --glob '!*_test.go'` prints nothing (R9: no package-level mutable state).
  - Gates (R12), in order, recording each command's exit status:
    1. The declared test gate in `.agents/factory-gates.json` (`go test -race ./...`): do not run it here. The Factory completion gate runs it; record its result and exit status from the orchestrator's evidence.
    2. `golangci-lint run` (declared gate)
    3. `make apidiff`, which must report no change to `pkg/runner`
    4. `.agents/scripts/ci-check integrity` (gofmt, `go mod verify`, `go mod tidy -diff`)
    5. `.agents/scripts/ci-check vet`
    6. `.agents/scripts/ci-check build`
    7. `~/.agents/scripts/docs-lint --since 339fcd5`
  - `.agents/scripts/ci-check test` is `go test -race -v ./...`, the same suite as gate 1, so it is not run here either; say so. Report every gate not run, with the reason:
    - Docker smoke, actionlint and the Python helper tests apply only to workflow, container or script changes, and 003 has none.
    - `mdbook` does not apply, because `docs/src` is unchanged.

## Requirement and decision coverage

| ID | Tasks |
|---|---|
| R1 | T3 (entry), T10 (old engine deleted; grep, deps), T13b (no second loop), T16 |
| R2 | T1 (classification), T2 (`connectMCP` structured), T13a (one dispatch and one MCP setup at every depth), T16 |
| R3 | T12 (`response_format`), T13a (parallel tool calls) |
| R4 | T3, T7c, T8a, T8b, T8c, T12 (`Construct`), T13a, T13b; moved tests (T4–T6); deferred `pkg/runner` and cmd sub-agent tests as evidence in T3, T10, T13a, T13b |
| R5 | T7a, T7b, T8a (diagnostics), T13b (projection); moved tests (T4–T6) |
| R6 | T7b, T8c (siblings), T9, T11b, T13b |
| R7 | T6 (moved unchanged), T13b (both rewrites) |
| R8 | T3 (`parityNested`), T4, T5, T6, T16 (name, diff and ledger checks) |
| R9 | T8c (retry within deadline), T14 (race), T16 (no package `var`); Factory completion gate |
| R10 | T16 (`make apidiff`, full apidiff, mapping tests unchanged) |
| R11 | T12, T13a, T13b (CHANGELOG), T13b (anchor), T15, T16 |
| R12 | every task (per-task gate), T16 |
| D1 | T7–T9 pin rows 9–23 unchanged; only T12, T13a and T13b change behaviour |
| D2 | design choices (projection); T13b |
| D3 | design choices (`Parent`, `runState` table); T3, T13a |
| D4 | T12 (`TestRun_ConstructReachesNestedRuns`); `runner.Run` keeps passing nil (`pkg/runner` zero diff outside R7, R8) |
| D5 | T3 (`CallAgent`, `Parent`), T10 |
| D6 | T8a (`TestCallAgent_NestedToolOrder`); T12 keeps the per-depth order |
| D7 | T7b (`TestCallAgent_VerboseFailureLineCount`, `TestCallAgent_BudgetBeforeFirstCall`), T13b |
| D8 | T4, T5, T6 (moves); T16 (byte-identity of Stay tests, cmd zero diff) |
| D9 | T1, T2, T13a |
| D10 | T11a (anchors), T12 (nested anchors removed), T13b (`agentrun:integration`), T15 |
| D11 | T10 (registry comment), T15 |
| D-AG7 | T1 (fallback rows), T16 (no CHANGELOG entry) |
| D-AG8 | T9, T11b (unchanged turn-0 path), T13b (nested-only branch), T16 (no CHANGELOG entry) |
| D-AG9 | T5 (comment at `internal/tool/tool_test.go:130`), T6 (comment at `internal/tool/tool_test.go:1195`) |
| D-AG10 | T7b, T13b |

| Edge case | Tasks / pinning tests |
|---|---|
| `context` blank or whitespace | `TestBedrock_AWSRunParity` (row at `pkg/runner/bedrock_parity_test.go:599`); moved `TestExecuteCallAgent_WithoutContext` |
| Empty `task` with non-empty `context` | parity row at `pkg/runner/bedrock_parity_test.go:624`; moved `TestExecuteCallAgent_EmptyTask` |
| Sub-agent with `sub_agents` at the depth limit | moved `TestExecuteCallAgent_DepthLimitNoTools`; cmd `TestIntegration_SubAgent_DepthLimit` |
| Reply with tool calls when no tools were sent | T7b `TestCallAgent_ToolCallsWithoutToolsCountAsDone` |
| Sub-agent TOML `stream = true` | T8a `TestRun_NestedNeverStreams` |
| Sub-agent with `response_format` and tools | T12 `TestCallAgent_ResponseFormat` (tools row) |
| Sub-agent `parallel = false`, parent default | T13a `TestCallAgent_ParallelToolCalls` row 2; parent side `TestRun_ParallelCallsOverlap` |
| Two parallel siblings, the first exhausts the budget | T8c `TestRun_NestedBudgetSiblings` (both rows) |
| Sub-agent's final response pushes the budget over | T7b `TestCallAgent_BudgetAfterResponse`; T8c siblings (A's result, parent `ceiling`); exit 4 via cmd `TestRun_BudgetExceeded_FlagOverridesToml` and `TestOutcomeMapping_Causes` |
| Parent context cancelled during a nested call | parity row `nested/cancellation_after_request` (`pkg/runner/bedrock_parity_test.go:925-935`) |
| `sub_agents_config.timeout` = 0 | T7c `TestCallAgent_ZeroTimeoutUsesParentContext` |
| Own `timeout`, `max_depth`, `budget.max_tokens`, `[artifacts]` ignored | T8c `TestCallAgent_DeadlineFromTopLevel` (timeout); T7c `TestCallAgent_OwnCeilingsIgnored` (max_depth, budget); T8b `TestRun_NestedArtifactRouting` (artifacts) |
| Memory load fails, not verbose | T7c `TestCallAgent_MemoryWarnings` |
| Nil global config at the nested entry | moved `TestExecuteCallAgent_NilGlobalConfigEnvOnly` |
| Missing key, region, unknown provider, malformed model | moved `TestExecuteCallAgent_SetupErrorText`; parity setup rows |
| MCP connect error text mentions "environment variable" | T1 `TestClassifyConnectError` (fallback row); `TestMCPServers_UnsetHeaderEnvConfigError`; T7a unset-header row (nested text) |
| Concurrent `runner.Run` calls with sub-agents | T14 `concurrent runs` row; `TestCredentialsOption_ParallelRun`; the Factory completion gate |
| ToolHook with `sub_agents` | `TestToolHookSubAgentConfigError` (zero diff) |
| Negative `MaxTokens` at the top level | T9 `TestRun_NegativeMaxTokensSingleShot`; T11b keeps the with-tools path (probe row 13) |

| Acceptance check (spec) | Task |
|---|---|
| R1: build, `go list -deps`, grep | T10, T16 |
| R2: MCP and hook tests unchanged; classification test; `mcpclient_test.go` unchanged | T1, T2, T13a, T16 |
| R3: `response_format` body tests; overlap tests | T12, T13a |
| R4: moved, deferred, cmd and parity tests unchanged; seven new tests (stdin, streaming, artifact env, routing, tool order, `Construct`, deadline) | T8a, T8b, T8c, T12; evidence in T10, T13a, T13b |
| R5: moved tests; parity; check-order table; workdir, files, skill, MCP and budget rows; verbose counts and absent diagnostics | T7a, T7b, T8a |
| R6: budget tests unchanged; D-AG8 characterization; sibling scenarios | T7b, T8c, T9, T11b, T13b |
| R7: both rewrites; `max_turns_option_test.go` diff | T13b, T16 |
| R8: `comm`, zero diffs, diff shape, ledger | T4, T5, T6, T16 |
| R9: race suite (Factory completion gate, recorded in T16); race test; retry within deadline | T8c, T14, T16 |
| R10: `make apidiff`, full apidiff, mapping tests | T16 |
| R11: GLOSSARY sentence, CHANGELOG entries, TAGS discovery | T12, T13a, T13b, T15, T16 |
| R12: gates | T16 |

## Ordering and parallel work

1. **S1:** T1 → T2, then T2 → T3. T1 may run in parallel with T3–T9 (it edits only `internal/mcpclient` and `internal/agentrun/mcp.go`). T2 and T3 both edit `internal/agentrun/run.go` (T2 the `connectMCP` call site, T3 the `allowedHosts` field set in `Run`), so they are serialised: T2 lands before T3. T2 also lands before T11a.
2. **S2:** T3 → T4 → T5 → T6, in sequence (T5 and T6 edit the same two files).
   - After T4: T7a → T7b → T7c (same new file) and T8a → T8b → T8c (same new file), the two chains in parallel with each other and with T5–T6.
   - T9 is independent (`pkg/runner` only) and runs any time before T11b.
   - T10 runs after T6, T7c and T8c. Then T11a → T11b (after T2).
3. **S3:** T12 → T13a → T13b, in sequence.
4. **S4 and S5:** T14 and T15 run in parallel after T13b.
5. **T16** runs last.

The build, `go test -race` on the touched packages and `golangci-lint` stay green after every task, and each task is committable alone:
- Helpers that lose their last caller go in the same task as that caller: the `call_agent_open_test.go` helpers in T4; `setupToolTestAgentsDir` and `writeToolTestAgent` in `internal/tool` in T6; the old engine in T10; `dispatchNestedToolCall` in T13a; `nestedConversationLoop` in T13b.
- No helper lands before its first use. Test helpers follow the helper table. `runState` fields and `Parent.Construct` follow the field table. `nestedDetail` lands in T13a, and the nested `turnLoop` branches land in T13b.
- RED tests for T12, T13a and T13b are written and observed failing inside their task, then made green in the same task, so no commit holds a failing test.

## Blockers

- **B1 — resolved by the orchestrator (decision D-AG11): yes, T9 adds `pkg/runner/negative_max_tokens_test.go`; spec R8's `pkg/runner` diff rule amended to allow that one new file.** Original record — Where the D-AG8 characterization test lives.
  - R6 acceptance requires a new test "through `runner.Run`" for a negative `MaxTokens` on the single-shot path.
  - R8 acceptance says `git diff 339fcd5 -- pkg/runner` changes only `pkg/runner/max_turns_option_test.go` and `pkg/runner/bedrock_parity_test.go`.
  - `internal/agentrun` tests cannot import `pkg/runner` from package `agentrun` (import cycle), so a test through `runner.Run` needs a file in `pkg/runner`.
  - **Question:** may T9 add the new file `pkg/runner/negative_max_tokens_test.go`, with R8's `pkg/runner` diff check read as "existing files: only those two change; this one new test file is added"?
  - **Recommended:** yes. R8's check protects existing `pkg/runner` tests, which stay byte-identical; a new file changes none of them, and the public contract D-AG8 protects is best pinned at the public `Run`. The alternative is an `agentrun.Run` test asserting cause `ceiling`, one request and `Budget{Used: 7, Max: -1}`, relying on `TestOutcomeMapping_Causes` for the mapping. That does not satisfy "through `runner.Run`". This checklist applies the recommended answer in T9 and T16.
- **Unresolved acceptance behaviour:** none other. Every probe has an unambiguous spec-expected result. **Unassigned caller updates:** none.
- **Stop rule:** if any task needs an assertion change other than the two R7 rewrites and the allowed moved-test edits, it becomes a blocker. Stop and report the site and reason.
