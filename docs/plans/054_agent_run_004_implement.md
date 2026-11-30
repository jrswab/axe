# Milestone 004: Sub-agents inherit Ceilings and may only tighten them — implementation checklist

## Context summary

Since 003, every `call_agent` call runs as a Nested Run inside `internal/agentrun`. But a Nested Run still takes its limits from the top level alone. It shares the one top-level budget tracker (`internal/agentrun/run.go:76`, `internal/agentrun/nested.go:310`). It gets the top-level `sub_agents_config.timeout` at every depth, starting only after MCP connects (`internal/agentrun/nested.go:273-281`, `internal/agentrun/nested.go:315`). It checks depth against the top-level max depth (`internal/agentrun/nested.go:244-248`). It ignores its own `budget.max_tokens`, `timeout` and `max_depth`. Every context-ended failure reports cause runtime, both after a provider call (`internal/agentrun/loop.go:59-63`) and after a hook cancel (`internal/agentrun/dispatch.go:136-138`). Milestone 004 applies the settled t4 rule: a Nested Run inherits what its parent has left, and its own explicit settings may only tighten that. Omitted (or 0) settings never tighten. Concretely:
- child budget trackers charge every ancestor;
- the deadline is the earliest of the parent's remaining time, the direct parent's per-call `sub_agents_config.timeout` and the sub-agent's own `timeout`, measured from dispatch, with no 120s default;
- remaining depth follows the min rule, and `call_agent` is not offered at 0;
- an expired deadline reports `ceiling` and an explicit cancel reports `cancelled` on every `Outcome`, top level included.

The `call_agent` projection, its texts and every runner error, exit code, stdout and `--json` output stay as today (005 and 006 own those). There is one exception. A negative `MaxTokens` becomes a `ConfigError` (exit 2) before any request (P3, approved). A deadline `ceiling` never reaches the budget path that returns `BudgetExceededError`. Only the four approved 004 rows change existing assertions (`054_agent_run_milestones.md:347`, `054_agent_run_milestones.md:353-355`). `pkg/runner` gains no export. Decisions D1–D11 of the [spec](054_agent_run_004_spec.md) are settled and are not re-evaluated here.

## Execution and evidence rules

- **Base.** Checklist written at HEAD `370dfb6`. `git diff --stat 657bf35 HEAD -- '*.go'` is empty: since the spec's base `657bf35`, only `docs/plans/` changed. Every line citation below is valid at `657bf35`. The base for every diff and audit check is `657bf35`.
- **Per-task gate.** Per-task gate: run `go test -race` only on the packages this change touched, derived before commit. Do not run `go test -race ./...`; the Factory completion gate runs it.
  - Each task also runs `gofmt -l` on its changed Go files (it must print nothing) and `golangci-lint run` on the packages it touched.
  - Each task lists its package set. Evidence runs in packages a task does not touch (for example `cmd`) run **without** `-race`.
  - Shell snippets are written for bash. The interactive shell is zsh, so run multi-line snippets with `bash -c '…'`.
- **Seams (from the spec's acceptance boundaries):**
  - `internal/budget`: the tracker's exported methods.
  - `internal/agentrun`: `CallAgent`, `Run` and `Plan`. Nested `Outcome` causes are read through `runNested`, which returns the Nested Run's `Outcome` before projection (R4: "In-package tests assert the Nested Run's `Outcome` cause"). `endedCause` gets a direct unit table.
  - `pkg/runner`: public `Run`.
  - `cmd`: `rootCmd.Execute` (T6 only).
  - Providers are real (`realAnthropic`, or the default constructor against `testutil.NewMockLLMServer` / `httptest` servers) where a test reads request bodies or needs real context behaviour. Scripted fakes go through `Spec.Construct` / `Parent.Construct`. Add no production injection point.
- **Test-first.**
  - **Characterization tests** pin today's behaviour, landing first and passing at `657bf35`: T2a, T3a, T4a and T5a. They are re-run unchanged after every later switch task, and that re-run is part of each later task's evidence. The guard tests that the spec allows to pass at the base (omitted never tightens, explicit larger never loosens, whole tree) are among them.
  - **New behaviour** gets a behavioural RED: T1, T2b, T3b, T4b, T4c, T5c, T5d and T6. Each RED fails on the behaviour, against the previous task's tree, never on compilation alone. T1 has a new API, so its tests are first observed failing against a stub (see T1). Each RED is made green in the same task, so no commit holds a failing test. Record the failing line in the checkpoint.
- **Blocking tests are bounded.** Every test that uses a server or provider that blocks until its request context ends runs under an outer guard context of 10 s (spec R2). Its elapsed-time assertion uses a bound well below 10 s, so a regression fails fast instead of hanging. A 10 s guard can never end such a run inside the asserted bound, so it never masks the limit under test. One exception: `TestRun_SequentialCallTimersStartPerCall` (T4a) uses a 15 s guard, because its server delays each reply 2 s rather than blocking, and the run needs at least 4 s by design; its upper bound is still asserted well below the guard. Tests that cancel on an event use a channel or writer signal, never a sleep. Every wait on a signal goes through a `select` with a 10 s timeout that calls `t.Fatal`.
- **Concurrency tests** use a Send-only fake that is safe for concurrent use (`funcProvider`, `internal/agentrun/helpers_test.go:287-307`), or real servers. They share no unsynchronized buffer between concurrent verbose runs (D7). Verbose assertions appear only in runs where every nested call is sequential.
- **Assertion discipline (human checkpoint).** Only the four approved rows change an existing assertion: T2b (`own budget` row), T3b (`TestExecuteCallAgent_DepthLimitReached`), T5d (two cause checks) and T6 (`TestRun_NegativeMaxTokensSingleShot`). Each gets an old-to-new fact map in its task. Two other kinds of edit to existing tests are allowed:
  - table **rows added** to `TestOptionsMapping_MaxTokens` and the `Plan` failure table, with no existing row changed (spec R7, "Added rows");
  - **comment-only** edits that 004 makes false (D9), listed per task.

  **Any other assertion change is a blocker.** Stop the milestone and report the site and reason; do not rewrite.
- **Fixture translation (D9): none needed.** This checklist keeps the shape of `Parent`; see the design choices. Every existing `Parent{…}` literal therefore keeps its meaning byte for byte, including `pkg/runner/bedrock_parity_test.go:140`.
- **Test-name patterns.** `-run` patterns name only tests that exist at the base and are not renamed by this milestone. New tests, and tests whose name changes, are run by package.
- **Anchors.** Follow `TAGS.md`. Discovery command: `git grep -n -I -F -e '@anchor:' -- . ':(exclude,glob)**/*.[mM][dD]' ':(exclude,glob)**/*.[mM][aA][rR][kK][dD][oO][wW][nN]'`.
- **No `.mem/` corpus** exists, so no project memory record is updated.

### Design choices fixed by this checklist (within the spec's decided interface)

These names and placements are binding, so that parallel lanes agree. Everything below is unexported or internal; `pkg/runner` gains nothing exported.

- **`internal/budget`.** `BudgetTracker` gains an unexported `parent *BudgetTracker` field and one method:

  ```go
  // Child returns a budget for a Nested Run: every token added to it is also
  // added to b and to each of b's ancestors, and it counts as exceeded when
  // its own maximum or any ancestor's is met. maxTokens 0 means no limit of
  // its own. A nil b returns a root budget, as New(maxTokens) does.
  func (b *BudgetTracker) Child(maxTokens int) *BudgetTracker
  ```

  - `Add` walks `b, b.parent, …`, locking one tracker at a time and never two at once, so it cannot deadlock.
  - `Exceeded` is true when any tracker on that chain has a non-zero maximum that its own `used` meets or exceeds. That is today's per-budget rule (`internal/budget/budget.go:28-35`) applied at every level.
  - `Used` and `Max` stay per-tracker. `New` is unchanged. `Child` is the only nil-receiver-safe method. Callers keep their nil checks (`internal/agentrun/loop.go:36`, `internal/agentrun/loop.go:70`).
  - `internal/budget` gets no anchor (D11 leaves it optional).
- **Depth keeps `Parent{Depth, MaxDepth}`.** The invariant becomes: `Parent.MaxDepth − Parent.Depth` is the calling run's remaining depth, so `MaxDepth` is the depth at which the caller can no longer delegate. That is exactly what the two fields mean today at every reachable depth, so existing fixtures keep their meaning (D9). A Nested Run computes its own limit with:

  ```go
  // nestedMaxDepth returns the depth at which a Nested Run started from opts
  // can no longer delegate: its remaining depth is the caller's remaining depth
  // minus one, lowered to own when own > 0 (t4 min rule; D1).
  func nestedMaxDepth(opts Parent, own int) int
  ```

  It returns `newDepth + min(opts.MaxDepth − newDepth, own when own > 0)`, where `newDepth = opts.Depth + 1`. The nested `runState.maxDepth` and the `call_agent` offer use it. The forced-call check stays `opts.Depth >= opts.MaxDepth`, and its text uses `opts.Depth` (D2).
- **Deadline.** `Parent.Timeout` now carries the **calling run's own** `sub_agents_config.timeout`, so a nested `runState.subAgentTimeout` is `cfg.SubAgentsConf.Timeout`. One helper sets both per-call and own deadlines:

  ```go
  // ceilingContext bounds ctx to seconds after start when seconds > 0, and
  // otherwise only adds a cancel. The earlier deadline always wins, so it never
  // loosens ctx.
  func ceilingContext(ctx context.Context, start time.Time, seconds int) (context.Context, context.CancelFunc)
  ```

  From T4c on, `runNested` takes `start := time.Now()` as its first statement and applies `ceilingContext(ctx, start, opts.Timeout)` (the per-call value). Directly after the sub-agent loads, it applies `ceilingContext(callCtx, start, cfg.Timeout)` (its own value). Every later step uses that context: MCP connect, the provider and the turn loop. This is D3: each call's timers start when that call starts executing.
- **Ceilings block.** In `runNested`, the three derivations that need the loaded config sit together directly after the load at `internal/agentrun/nested.go:144-148`, as "Step 6b: Ceilings": the own deadline (T4c), the child budget (T2b) and `nestedMaxDepth` (T3b). T7 puts the D11 anchor on that block.
- **Causes (D4).**

  ```go
  // endedCause returns c, except that a runtime failure after ctx ended
  // becomes ceiling when ctx's deadline has passed and cancelled otherwise.
  func endedCause(ctx context.Context, c Cause) Cause
  ```

  - It returns `c` unchanged unless `c == CauseRuntime` and `ctx.Err() != nil`.
  - Otherwise it returns `CauseCeiling` when `errors.Is(ctx.Err(), context.DeadlineExceeded)`, or when `ctx.Deadline()` is set and not after `time.Now()` (deadline wins).
  - Anything else gives `CauseCancelled`.

  It is applied at exactly these sites and no others:
  - provider-call failures: `internal/agentrun/loop.go:61` (T5c) and `internal/agentrun/run.go:176` (T5d);
  - MCP setup failures through `mainFailure()`'s cause: nested at `internal/agentrun/nested.go:267` (T5c) and top level at `internal/agentrun/run.go:98` (T5d). Connect and list are runtime unless `classifyConnectError` says config, and register stays config, so only the D4 steps move;
  - the hook cancellation at `internal/agentrun/dispatch.go:137` (T5d).

  `Failure.Msg`, `Err` and `ProviderCall` never change, so every text and runner error stays the same.
- **Runner guard (D5).** `pkg/runner/run.go:69` becomes `if o.Err != nil || (o.Cause != agentrun.CauseOK && o.Cause != agentrun.CauseCeiling)`, with the unreachable nil-`Err` branch kept. An `Outcome` with a `Failure` therefore always goes through `failureError`, and only a budget `ceiling` (which has no `Err`) reaches the write-then-`BudgetExceededError` path (`pkg/runner/run.go:93-96`).
- **Negative `MaxTokens` (D8).** It is checked in `prepare` directly after the `MaxTurns` check (`internal/agentrun/prepare.go:105-107`): `if spec.MaxTokens != nil && *spec.MaxTokens < 0`. That returns `&Failure{Cause: CauseConfig, Msg: fmt.Sprintf("Options.MaxTokens must be non-negative, got %d", *spec.MaxTokens)}`.
- **No package-level `var`** in non-test `internal/agentrun` files (unchanged).
- **Test helpers.** `unused` also checks test files, so each helper lands with its first caller and lives in that caller's new file. No helper is added to `internal/agentrun/helpers_test.go`.

  | Helper | File | Lands in | First caller | Later callers |
  |---|---|---|---|---|
  | `requestToolNames(t, body string) []string` (decodes `tools[].name` from one Anthropic request body) | `internal/agentrun/ceiling_depth_test.go` | T3a | `TestRun_OmittedMaxDepthNeverTightens` | T3b |
  | `deadlineProvider` (a Send-only fake, mutex-guarded, that records `ctx.Deadline()` for each request and answers through a `func(*provider.Request) (*provider.Response, error)`) | `internal/agentrun/ceiling_deadline_test.go` | T4a | `TestCallAgent_NoNestedDefaultDeadline` | T4a |
  | `newMCPStallServer(t, method string) *httptest.Server` (proxies to `newMCPServersTestServer(t, "greet")` (`internal/agentrun/mcp_servers_test.go:25`). A JSON-RPC request whose body contains `"method":"<method>"` blocks until `r.Context().Done()` or 10 s) | `internal/agentrun/ceiling_deadline_test.go` | T4c | `TestCallAgent_DeadlineCoversSetup` (`"initialize"`) | T5c (`"initialize"`, `"tools/list"`), T5d (`"initialize"`) |
  | `cancelOnWriter` (an `io.Writer`, mutex-guarded, that calls a cancel func once its buffer contains a needle) | `internal/agentrun/cause_test.go` | T5c | `TestRunNested_ContextEndCauses` | — |

## Phase 2 gate: changed signatures and complete caller lists

Searches ran repository-wide at HEAD `370dfb6` with `rg -n '<pattern>' --glob '*.go'`, tests included. Patterns: `Parent\{`, `budget\.New\(`, `connectMCP\(`, `mainFailure\(`, `\.turnLoop\(`, `runNested\(`, `subAgentTimeout|\.maxDepth|maxDepth:`, `MaxDepth`, `CauseRuntime|CauseCeiling|CauseCancelled`, `maximum sub-agent depth`. No existing exported signature changes, and no `pkg/runner` identifier changes.

| Symbol | Change | Callers / readers (file: function, line) | Task |
|---|---|---|---|
| `budget.BudgetTracker` (`internal/budget/budget.go:7-11`) | gains `parent` and `Child`; `Add` and `Exceeded` walk ancestors | `budget.New`: `internal/agentrun/run.go:76` (`Run`, root, unchanged); `internal/agentrun/nested_result_test.go:331`, `internal/agentrun/nested_result_test.go:418` (fixtures, unchanged). `Add` and `Exceeded`: `internal/agentrun/run.go:187-189`, `internal/agentrun/run.go:251`, `internal/agentrun/run.go:270`, `internal/agentrun/run.go:301`, `internal/agentrun/loop.go:36`, `internal/agentrun/loop.go:71`, `internal/agentrun/loop.go:95` (unchanged calls) | T1; `Child` first used in T2b at `runNested` |
| `Parent` (`internal/agentrun/nested.go:26-44`) | same fields; doc comment states the remaining-depth invariant, `Timeout` as the caller's own per-call value, and `BudgetTracker` as the caller's budget | literal at `internal/agentrun/dispatch.go:76-89` (`executeToolCalls`, unchanged code). Test literals: `internal/agentrun/call_agent_test.go` (22), `internal/agentrun/nested_result_test.go` (10), `internal/agentrun/nested_run_test.go` (3), `internal/agentrun/nested_fixes_test.go` (2), `internal/agentrun/call_agent_open_test.go` (2), `pkg/runner/bedrock_parity_test.go:140` (1); every literal is unchanged (D9) | T2b, T3b, T4b (comment) |
| depth check and offer (`internal/agentrun/nested.go:90-97`, `internal/agentrun/nested.go:244-248`, `internal/agentrun/nested.go:302`) | text N from `opts.Depth`; offer and `runState.maxDepth` from `nestedMaxDepth` | readers of `rs.maxDepth`: `internal/agentrun/dispatch.go:79` (grandchild `Parent`), `internal/agentrun/run.go:92`, `internal/agentrun/run.go:216` (top level, unchanged) | T3b |
| `runState.subAgentTimeout` (`internal/agentrun/dispatch.go:61`) | nested value becomes `cfg.SubAgentsConf.Timeout` | writer `internal/agentrun/nested.go:315` (changed); `internal/agentrun/run.go:231` (top level, unchanged); reader `internal/agentrun/dispatch.go:80` | T4b |
| nested deadline (`internal/agentrun/nested.go:273-281`) | `ceilingContext`; moves to dispatch time | `internal/agentrun/nested.go:320` (the `turnLoop` call); `internal/agentrun/nested.go:265` (the `connectMCP` call) | T4b, T4c |
| `connectMCP` / `(*mcpSetupError).mainFailure` (`internal/agentrun/mcp.go:66`, `internal/agentrun/mcp.go:38`) | same signatures; callers pass the cause through `endedCause` | `internal/agentrun/run.go:96-98` (`Run`); `internal/agentrun/nested.go:265-267` (`runNested`) | T5d, T5c |
| `(*runState).turnLoop` (`internal/agentrun/loop.go:30`) | same signature; send failure cause through `endedCause` | `internal/agentrun/run.go:236` (`Run`), `internal/agentrun/nested.go:320` (`runNested`) | T5c |
| hook cancel (`internal/agentrun/dispatch.go:136-138`) | cause through `endedCause` | `executeToolCalls`, top level only (nested runs have no hook) | T5d |
| `runner.Run` guard (`pkg/runner/run.go:69-75`) | condition also routes `o.Err != nil` | internal; public signature unchanged | T5a |
| `prepare` (`internal/agentrun/prepare.go:64`), next to the check at `internal/agentrun/prepare.go:105-107` | adds the negative `MaxTokens` check | `Run` (`internal/agentrun/run.go:27-29`), `Plan` (`internal/agentrun/plan.go:10-11`) | T6 |
| `TestCallAgent_OwnCeilingsIgnored` → `TestCallAgent_OwnCeilingsTighten` | test name (spec R1 allows it) | no Go caller | T2b |
| `TestRun_NegativeMaxTokensSingleShot` → `TestRun_NegativeMaxTokensConfigError` | test name (spec R8 requires it to follow the behaviour) | no Go caller | T6 |
| `Child`, `nestedMaxDepth`, `ceilingContext`, `endedCause` | new | as listed in the design choices | T1, T3b, T4b, T5c |

No caller is unassigned. Only `internal/agentrun/call_agent_test.go:107` asserts `maximum sub-agent depth`, and T3b covers it.

## Phase 2 gate: extreme-input probes

The probes are read-only against HEAD `370dfb6`, whose Go tree equals `657bf35`. Each scratch test file was added with `go test -overlay`, so no repository file was written, and `git status --porcelain` stayed empty. The probe files are in `/tmp/claude-1001/-home-jaron-dev-axe-20261126-arch-improve/2ae59032-48fc-408e-ab8c-c430d7dcaf7a/scratchpad/probe004/`: `zz_probe_agentrun_test.go`, `zz_probe2_test.go` and `zz_probe3_test.go` (package `agentrun`), `zz_probe_runner_test.go` and `zz_probe_runner2_test.go` (package `runner`), and `zz_probe_cmd_test.go` (package `cmd`). Each ran through `go test` on its package with an overlay JSON file, `-count=1`, `-v` and a `-run` filter naming only the probe function.

| # | Input | Observed today | Spec-expected after 004 | Pinned by |
|---|---|---|---|---|
| 1 | Forced call, `Parent{Depth: 0, MaxDepth: 0}` | `call_agent error: maximum sub-agent depth (0) reached`, `IsError` true | Unchanged (N = `Depth` = 0) | T3a `TestCallAgent_DepthCheckOrder` (row `remaining 0 at depth 0`) |
| 2 | Forced call, `Parent{Depth: 5, MaxDepth: 5}` (hard maximum) | `… depth (5) reached` | Unchanged | T3a (row `remaining 0 at depth 5`) |
| 3 | Forced call, `Parent{Depth: 4, MaxDepth: 3}` (unreachable fixture; no test uses it) | `… depth (3) reached` | `… depth (4) reached` (D2: N is the caller's depth). Unreachable in any run, so not test-pinned | — |
| 4 | `budget.New(0)` after `Add(1<<30, 1<<30)` | not exceeded, `Used` 2147483648 | Unchanged; `Child(0)` has no own limit (D1) | T1 rows `unlimited parent, limited child` and `limited parent, unlimited child` |
| 5 | `budget.New(1)`: fresh, then after `Add(1, 0)` | not exceeded, then exceeded | Unchanged per-budget rule at every level | T1 |
| 6 | `Parent.Timeout` 1, blocking server, guard 10 s | `Error: sub-agent "h" failed - timeout: context deadline exceeded. You may retry or proceed without this result.`, about 1 s; `runNested` cause `runtime` | Same text; cause `ceiling` | T5c row `per-call expiry` |
| 7 | Sub-agent `timeout = 1` only, `Parent.Timeout` 0, guard 10 s | Same text, but only when the guard ends it (8 s observed, the remainder of a shared guard) | Ends in under 5 s, same text, cause `ceiling` | T4b `TestCallAgent_OwnTimeoutTightens`; T5c row `own timeout expiry` |
| 8 | Parent context with a 1 s deadline, no other limit | Same text as row 6 | Same text; cause `ceiling` | T5c row `inherited parent deadline` |
| 9 | Parent context cancelled about 300 ms into the call | `Error: sub-agent "h" failed - timeout: context canceled. You may retry or proceed without this result.` | Same text; cause `cancelled` | T5c row `cancelled during call` |
| 10 | `[retry]` 3 × 5000 ms fixed, 429 server, cancelled at the verbose `[retry] Attempt` line | `Error: sub-agent "r" failed - context canceled. You may retry or proceed without this result.` at once | Same text; cause `cancelled`; under 3 s | T5c row `cancelled during backoff` |
| 11 | `testutil.AnthropicErrorResponse(500, "api_error", "boom")`, no `[retry]`, live context | `Error: sub-agent "h" failed - server: boom. You may retry or proceed without this result.` | Same text; cause `runtime` | T5c row `provider error, live context` |
| 12 | Unknown agent `missing` under an already-expired context | cause `config`; `Error: sub-agent "missing" failed - failed to load agent "missing": agent config not found: missing. You may retry or proceed without this result.` | Unchanged | T5c row `load failure, expired context` |
| 13 | Context already expired at dispatch, agent without MCP | Row 6's text, 0 requests | Same; cause `ceiling` | T5c row `expired at dispatch` |
| 14 | `Parent.Timeout` 1; sub-agent runs `run_command` `sleep 2; echo done` | Tool finishes (2 s, the tool ignores the context); next provider call fails with `timeout: context deadline exceeded`; 1 request; cause `runtime` | Same text and count; cause `ceiling` | T5c row `deadline passes during a tool` |
| 15 | `runner.Run`, `Options.Timeout` 1 or TOML `timeout = 1`, single-shot or `tools = ["read_file"]`, text or `JSON` | nil `Result`, `*RuntimeError` `provider timeout error: retry with backoff (context deadline exceeded): timeout: context deadline exceeded`, `errors.Is(err, context.DeadlineExceeded)`, stdout and stderr empty | Unchanged (D5) | T5a `TestRun_ContextEndErrorsUnchanged` |
| 16 | `runner.Run`, caller cancels when the request arrives | nil `Result`, `*RuntimeError` `provider timeout error: retry with backoff (context canceled): timeout: context canceled`, `errors.Is(err, context.Canceled)`, stdout and stderr empty | Unchanged (D5) | T5a |
| 17 | `runner.Run` `DryRun` with `MaxTokens` -1 | success, `DryRunInfo.Budget` -1 | `ConfigError` `Options.MaxTokens must be non-negative, got -1` (D8) | T6 (pkg/runner `dry run` row; `Plan` row) |
| 18 | `runner.Run` `DryRun` with `MaxTokens` 1<<40 | success, `DryRunInfo.Budget` 1099511627776 | Unchanged (positive values unchanged) | not pinned; R8 changes only negative values |
| 19 | `axe run budget-toml --max-tokens -1` and `--max-tokens=-1`, TOML `max_tokens = 5` | exit 4, 1 request, stdout `Over`, error `budget exceeded: used 6000 of -1 tokens; increase --max-tokens or reduce prompt/tool output` | exit 2, 0 requests, stdout empty | T6 `TestRun_MaxTokensFlagExplicitValues` |
| 20 | `axe run budget-toml --max-tokens 0`, TOML `max_tokens = 5`, reply of 6000 tokens | exit 0, 1 request, stdout `Over` | Unchanged (explicit 0 is unlimited) | T6 (row `explicit zero`) |
| 21 | Top level, `MaxTokens` -1, `tools = ["read_file"]` | nil-pointer panic after 0 requests (003 probe 13; `054_agent_run_milestones_parked.md:29-37`) | `ConfigError`, 0 requests, no panic | T6 (pkg/runner `tool-using` row) |

Pre-flight: no checklist command runs `go install` or sets `GOPROXY=`. `make apidiff` and the T8 apidiff command use `go run` with a pinned module. As a precaution, `~/.agents/scripts/go-toolchain-check /home/jaron/dev/axe/20261126-arch-improve` ran with the default `PATH` and `GOTOOLCHAIN`. It printed `PASS: release go1.26.11 installed or downloadable`, `PASS: repository go version`, `PASS: module loads read-only`, `PASS: govulncheck ./...` and `PASS: Go pre-flight checks.`, and it exited 0.

## Implementation checklist

### S1 — Budget hierarchy (R1, D1, D6)

T1 enables the S1 wiring, because a Nested Run needs a budget that charges its ancestors and sees their exhaustion. Readiness proof: after T1, `go test -race ./internal/budget/...` passes, and `TestBudgetTracker_Child` shows that a grandchild's tokens reach the root.

- [x] T1: parent/child trackers in `internal/budget` — **R1 (enabling)**. Budget: 30 min. Package: `internal/budget`. Runs in parallel with T2a–T6.
  - Test first, in the new `internal/budget/hierarchy_test.go`:
    - `TestBudgetTracker_Child` (table). Each row builds its trackers, adds tokens, and asserts `Exceeded`, `Used` and `Max` at every level:
      - `child limit stops child not parent`: root `New(100)`, child `Child(10)`, `child.Add(6, 4)`. The child is exceeded and the root is not. Root `Used` is 10.
      - `parent limit stops every descendant`: root `New(10)`; child and grandchild `Child(0)`; a second child `Child(0)` that adds nothing; `grandchild.Add(5, 5)`. Grandchild, child, second child and root are all exceeded.
      - `grandchild tokens reach the root`: root `New(0)`, child `Child(0)`, grandchild `Child(0)`, `grandchild.Add(3, 4)`. `Used` is 7 at all three levels, and nothing is exceeded.
      - `unlimited parent, limited child`: root `New(0)`, child `Child(5)`, `child.Add(5, 0)`. The child is exceeded and the root is not. Root `Used` is 5.
      - `limited parent, unlimited child`: root `New(5)`, child `Child(0)`. After `child.Add(2, 2)` neither is exceeded. After `child.Add(1, 0)` both are.
      - `nil parent`: `(*BudgetTracker)(nil).Child(5)` has `Max` 5 and is exceeded after `Add(5, 0)` (edge row "`Parent.BudgetTracker` nil").
      - `Max is per tracker`: root `New(50)`, child `Child(7)`. `child.Max()` is 7 and `root.Max()` is 50.
    - `TestBudgetTracker_ConcurrentChildCharges`. Root `New(0)` has 8 children, and each child has 4 grandchildren. A start channel releases one goroutine per grandchild, each running `Add(1, 1)` 500 times, and one per child, each running `Add(1, 0)` 500 times. A `sync.WaitGroup` waits for all of them. Expected:
      - each grandchild's `Used` is 1000;
      - each child's `Used` is 4500;
      - the root's `Used` is 36000.
  - RED: first add a stub `Child` that returns `New(maxTokens)`, with no parent link. Observe the rows `child limit stops child not parent`, `parent limit stops every descendant`, `grandchild tokens reach the root`, `unlimited parent, limited child` and `limited parent, unlimited child` fail, and the concurrent totals fail at the child and root levels. Then implement `Child`, and make `Add` and `Exceeded` walk the chain, as the design choices say.
  - `internal/budget/budget_test.go` is unchanged.
  - Verify: `go test -race ./internal/budget/...`; `golangci-lint run ./internal/budget/...`.

- [x] T2: nested budget (parent; split below) — **R1, D1, D6**
  - [x] T2a: characterization — budget guards that pass at `657bf35`. Budget: 30 min. Package: `internal/agentrun` (new test file only). Runs in parallel with T1, T3a, T4a, T5a and T6.
    - New `internal/agentrun/ceiling_budget_test.go`:
      - `TestCallAgent_OmittedBudgetNeverTightens` (table). The sub-agent `h` has `tools = ["read_file"]`, and the call uses `Parent{AllowedAgents: []string{"h"}, MaxDepth: 3, BudgetTracker: budget.New(50), GlobalConfig: &config.GlobalConfig{}}`. The mock queues three `testutil.AnthropicToolUseResponse` replies (10+20 tokens each) with texts `t1`, `t2` and `t3`, each calling `read_file`. Every row expects result `t2`, `IsError` false and exactly 2 requests: the shared 50 is spent after the second reply, before its tools. Rows:
        - `omitted`: no `[budget]` (R1 "Omitted never tightens");
        - `zero is omitted`: `[budget] max_tokens = 0` (D1);
        - `explicit larger never loosens`: `[budget] max_tokens = 1000` (R1).
      - `TestRun_NestedBudgetWholeTree` (table; AGENTS.md explicit versus omitted). The chain is p → c → g through `setupNestedRun` (`internal/agentrun/nested_run_test.go:41-50`) and `blockingAgentServer(t, "ROLE-NEVER", …)` (`internal/agentrun/nested_run_test.go:383-416`), routed by system prompt markers `ROLE-P`, `ROLE-C` and `ROLE-G`.
        - Replies: p sends `delegateTo("c")` (10+20), then `AnthropicResponseWithTokens("p done", 10, 5)`. c sends `delegateTo("g")` (10+20), then `AnthropicResponseWithTokens("c done", 10, 5)`. g sends `AnthropicResponseWithTokens("g done", 7, 8)`.
        - c has its own `[budget] max_tokens = 500`, so the child-tracker path is exercised from T2b.
        - Rows: `explicit Spec.MaxTokens` sets `MaxTokens` to 1000 with no TOML budget. `TOML budget` sets p's `[budget] max_tokens = 1000` with `MaxTokens` nil.
        - Both rows expect: cause `ok`; `Budget.Used` 105 and `Budget.Max` 1000; `InputTokens` 20 and `OutputTokens` 25, p's own calls only (D6).
      - `TestRun_NestedBudgetParallelTotals` (edge row "Parallel nested runs at every depth"). p has `sub_agents = ["a", "b"]`. a and b each have `sub_agents = ["x"]` and their own `[budget] max_tokens = 500`. Parallel is the default everywhere, and `Spec.MaxTokens` is 1000.
        - `Construct` is `constructing(fp)` (`internal/agentrun/helpers_test.go:183-187`), where `fp` is a `funcProvider`. It answers by system prompt marker and by whether the last message has role `tool`:
          - p, a and b answer their first turn with two `call_agent` calls with unique IDs (p calls a and b; a and b each call x twice), and their second turn with final text;
          - x answers with final text at once;
          - every response has 3+4 tokens.
        - Expected: cause `ok` and `Budget.Used` exactly 70 (10 responses × 7). `fp` saw exactly 2 requests each for p, a and b, and 4 for x. Run it under `-race`.
    - Expected values come from the spec's arithmetic. There is no RED: each test must pass at `657bf35`. Record the passing run in the checkpoint before T2b.
    - Verify: `go test -race ./internal/agentrun/...`; `golangci-lint run ./internal/agentrun/...`.
  - [x] T2b: child budgets charge their ancestors; the approved `own budget` rewrite — **R1, D1**. Budget: 30 min. Package: `internal/agentrun`. After T1 and T2a; first in the nested-setup chain (T2b → T3b → T4b → T4c → T5c).
    - Test first:
      - **Approved rewrite** (`054_agent_run_milestones.md:353`), in `internal/agentrun/nested_result_test.go`. Its old-to-new fact map:

        | Fact | Old (`657bf35`) | New |
        |---|---|---|
        | function name | `TestCallAgent_OwnCeilingsIgnored` | `TestCallAgent_OwnCeilingsTighten` |
        | doc comment (`internal/agentrun/nested_result_test.go:660-661`) | own `max_depth` and budget "do not apply" | a sub-agent's own `max_depth` and budget only tighten what its parent has left (R1, R3) |
        | `own budget` row `wantContent` (`internal/agentrun/nested_result_test.go:688`) | `final` | `reading` |
        | `own budget` row `wantRequests` (`internal/agentrun/nested_result_test.go:689`) | 2 | 1 |
        | `IsError` (loop check at `internal/agentrun/nested_result_test.go:708`) | false | false (unchanged check) |
        | row fixture (TOML, the two queued replies, nil `BudgetTracker`) | as is | byte-identical; the second reply stays queued and unused |
        | `own max_depth` row | `ok`, 1 request, `call_agent` offered | unchanged (min(2, 1) = 1) |

        RED against T2a: today's run answers `final` after 2 requests.
      - `TestCallAgent_OwnBudgetTightens` (table) in `internal/agentrun/ceiling_budget_test.go`:
        - row `own limit under unlimited parent` (through `Run`, so the parent's cause is observable). p has no budget and `sub_agents = ["c"]`. c has `tools = ["read_file"]` and `[budget] max_tokens = 40`. Requests go through `blockingAgentServer(t, "ROLE-NEVER", …)`:
          - replies: p sends `delegateTo("c")` then `p done`; c sends two `read_file` tool uses, `c1` and `c2` (30 tokens each);
          - expected: p's cause is `ok`; c's `call_agent` result (`o.Calls[0]`) is `c2` with `IsError` false; and c made exactly 2 requests. `blockingAgentServer` keeps no count: the 2-request check is that its "unexpected request" `t.Errorf` (`internal/agentrun/nested_run_test.go:383-416`) never fires, because c's queue holds exactly two replies. With the 40 limit, c stops after its second reply, before tools.
          - RED: today c sends a third request, which the server reports as unexpected.
        - row `child limit stops a grandchild before its first call` (spec R1 deterministic setup; edge rows "Parent has no budget; child has one" and "Child's own budget spent, parent budget not"). It runs `CallAgent` with `Parent{AllowedAgents: []string{"c"}, MaxDepth: 3, BudgetTracker: nil, Verbose: true, Stderr: &buf, GlobalConfig: &config.GlobalConfig{}}`. Every call in it is sequential, so a `bytes.Buffer` is safe.
          - c has `sub_agents = ["g1", "g2"]`, `[sub_agents_config] parallel = false` and `[budget] max_tokens = 45`.
          - c, g1 and g2 have system prompts `ROLE-C`, `ROLE-G1` and `ROLE-G2`. A `testutil.NewMockLLMServer` queues exactly two replies: c's first reply, one `AnthropicToolUseResponse("Delegating", …)` with `call_agent` to g1 and then g2 (30 tokens), and g1's `AnthropicResponseWithTokens("g1 done", 10, 10)`.
          - expected:
            - the result is `Delegating` with `IsError` false;
            - exactly 2 requests are made, and none carries `ROLE-G2`;
            - `buf` contains `[sub-agent] "g2" failed: budget exceeded before first LLM call`.
          - RED: today g2 makes a request.
    - Implement in `internal/agentrun/nested.go: runNested`:
      - add "Step 6b: Ceilings" directly after the load (`internal/agentrun/nested.go:144-148`), with `tracker := opts.BudgetTracker.Child(cfg.Budget.MaxTokens)`;
      - `runState.budgetTracker` (`internal/agentrun/nested.go:310`) reads `tracker`. The grandchild `Parent.BudgetTracker` (`internal/agentrun/dispatch.go:84`) passes it on unchanged;
      - comment only: the `Parent` doc (`internal/agentrun/nested.go:22-25`) says that `BudgetTracker` is the calling run's budget, that a Nested Run charges a child of it, and that nil means no ancestor limit.
    - Evidence, unchanged: T2a; `TestCallAgent_BudgetBeforeFirstCall`, `TestCallAgent_BudgetAfterResponse` (all three rows), `TestRun_NestedBudgetSiblings` and `TestRun_NestedPrintsNoTopLevelDiagnostics` (`go test -race -run 'TestCallAgent_BudgetBeforeFirstCall|TestCallAgent_BudgetAfterResponse|TestRun_NestedBudgetSiblings|TestRun_NestedPrintsNoTopLevelDiagnostics|TestCallAgent_ConcurrentNestedRuns' ./internal/agentrun`); `go test -run 'TestOutcomeMapping_Causes|TestOptionsMapping_MaxTokens|TestBedrock_AWSRunParity' ./pkg/runner` (not touched, so without `-race`); cmd evidence `go test -run 'TestRun_Budget|TestIntegration_SubAgent' ./cmd`.
    - Ledger rows for the checkpoint: the approved row (fact map above) and the comment-only `Parent` doc.
    - Verify: `go test -race ./internal/agentrun/...`; `golangci-lint run ./internal/agentrun/...`.

### S2 — Depth (R3, D1, D2)

- [x] T3: depth (parent; split below) — **R3, D1, D2**
  - [x] T3a: characterization — depth guards that pass at `657bf35`. Budget: 30 min. Package: `internal/agentrun` (new test file only). Runs in parallel with T1, T2a, T4a, T5a and T6.
    - New `internal/agentrun/ceiling_depth_test.go`, with `requestToolNames` landing here:
      - `TestCallAgent_DepthCheckOrder` (table, D2 "argument, task and allow-list checks still come first"). Every row has 0 remaining depth (`Depth == MaxDepth`):
        - empty `agent` → `call_agent error: "agent" argument is required`;
        - empty `task` → `call_agent error: "task" argument is required`;
        - agent not in `AllowedAgents` → `call_agent error: agent "z" is not in this agent's sub_agents list`;
        - `remaining 0 at depth 0` (`Parent{Depth: 0, MaxDepth: 0}`) → `call_agent error: maximum sub-agent depth (0) reached` (probe 1);
        - `remaining 0 at depth 5` → `… depth (5) reached` (probe 2).

        Every row has `IsError` true, and no LLM request is made: `AXE_ANTHROPIC_BASE_URL` points at a `testutil.NewMockLLMServer(t, nil)` whose count stays 0.
      - `TestRun_OmittedMaxDepthNeverTightens` (R3 "Omitted never tightens"). The chain is p → a1 → a2 → a3 → a4 → a5, built with `setupNestedRun` and `testutil.NewMockLLMServer` replies in sequential order:
        - p has `[sub_agents_config] max_depth = 5`. Each `a<i>` has `sub_agents = ["a<i+1>"]` and `tools = ["read_file"]`, with no `max_depth`;
        - each agent delegates once; a5 answers `a5 done`; then each parent answers final text: 11 requests;
        - expected: a4's first request (request index 4) lists `call_agent` (remaining 1). a5's first request (index 5) lists `read_file` and no `call_agent` (remaining 0). The cause is `ok`.
      - `TestRun_ExplicitLargerMaxDepthNeverLoosens` (R3). p has `max_depth = 2` and `sub_agents = ["c"]`. c has its own `max_depth = 5` and `sub_agents = ["g"]`. g has `sub_agents = ["x"]` and `tools = ["read_file"]`.
        - The sequence is p → c → g, then `g done`, `c done`, `p done`: 5 requests.
        - Expected: c's request lists `call_agent`, and g's request lists only `read_file`.
      - `TestCallAgent_CallAgentWithoutToolsCountsAsDone` (edge row "A model calls `call_agent` while the request offered no tools"). It uses `Parent{Depth: 2, MaxDepth: 3}`. The sub-agent has `sub_agents = ["x"]` and no tools.
        - The mock answers with `testutil.AnthropicToolUseResponse("partial", <call_agent x>)`.
        - Expected: result `partial`, `IsError` false, 1 request, and a body with no `"tools"` key.
    - No RED. Record the passing run before T3b.
    - Verify: `go test -race ./internal/agentrun/...`; `golangci-lint run ./internal/agentrun/...`.
  - [x] T3b: the min rule, the D2 text and the approved depth rewrite — **R3, D2**. Budget: 30 min. Package: `internal/agentrun`. After T2b and T3a.
    - Test first:
      - **Approved rewrite** (`054_agent_run_milestones.md:347`) of `internal/agentrun/call_agent_test.go: TestExecuteCallAgent_DepthLimitReached` (`internal/agentrun/call_agent_test.go:92-111`). The test becomes three subtests under the same function name. Its old-to-new fact map:

        | Fact | Old (`657bf35`) | New |
        |---|---|---|
        | fixture | `Parent{AllowedAgents: ["helper"], MaxDepth: 3, Depth: 3}`, described as "the depth limit" | the same literal, described in a comment as "remaining depth 0 (`MaxDepth − Depth`) at depth 3" (subtest `fixture`) |
        | forced-call text | exactly `call_agent error: maximum sub-agent depth (3) reached` | the same, now from `Depth` (D2) |
        | `IsError` | true | true |
        | not offered at 0 (new subtest `not offered`) | — | `CallAgent` with `Parent{Depth: 2, MaxDepth: 3}` on a sub-agent with `sub_agents = ["x"]` and `tools = ["read_file"]`. Its request lists only `read_file`, so a run with 0 remaining depth is not offered `call_agent` |
        | Run level (new subtest `run max_depth 1`) | — | p has `max_depth = 1` and `sub_agents = ["c"]`; c has `sub_agents = ["g"]` and `tools = ["read_file"]`. Replies in sequential order: p delegates to c; c forces `call_agent` g; c answers `c done`; p answers `p done`. Expected: c's first request lists only `read_file`; c's second request carries the tool result `call_agent error: maximum sub-agent depth (1) reached` with `IsError` true, read with `anthropicToolResults` (`internal/agentrun/helpers_test.go:255`); exactly 4 requests, so no grandchild request |

        All three subtests pass at T3a's tree, which is expected for a fixture rewrite. The behavioural RED of this task is the next test.
      - `TestRun_OwnMaxDepthTightens` in `internal/agentrun/ceiling_depth_test.go` (R3 "Tighten"):
        - setup: p has `max_depth = 3` and `sub_agents = ["c"]`. c has its own `max_depth = 1` and `sub_agents = ["g"]`. g has `sub_agents = ["x"]` and `tools = ["read_file"]`. p is verbose with a `bytes.Buffer`; every call is sequential.
        - replies in order: p delegates to c; c delegates to g; g forces `call_agent` x; g answers `g done`; c answers `c done`; p answers `p done`.
        - expected:
          - g's first request lists only `read_file`;
          - g's second request carries `call_agent error: maximum sub-agent depth (2) reached` with `IsError` true;
          - exactly 6 requests, so no great-grandchild request;
          - the buffer has `[sub-agent] Calling "g" (depth 2)`, because the verbose line keeps the absolute depth (R3 "Unchanged").
        - RED against T3a: g is offered `call_agent` today, and the forced call loads x.
    - Implement in `internal/agentrun/nested.go`:
      - add `nestedMaxDepth` (design choices) and call it in Step 6b: `maxDepth := nestedMaxDepth(opts, cfg.SubAgentsConf.MaxDepth)`;
      - the offer at `internal/agentrun/nested.go:246` uses `newDepth < maxDepth`, and `runState.maxDepth` (`internal/agentrun/nested.go:302`) is `maxDepth`;
      - the depth text at `internal/agentrun/nested.go:94` formats `opts.Depth` (D2). The check at line 91 and its position after the argument, task and allow-list checks are unchanged;
      - comment only: the `Parent` doc states that `MaxDepth − Depth` is the calling run's remaining depth.
    - Evidence, unchanged: T3a; `go test -race -run 'TestExecuteCallAgent_DepthLimitNoTools|TestCallAgent_NestedToolOrder|TestRun_CallAgentToolOffered|TestCallAgent_VerboseFailureLineCount|TestExecuteCallAgent_EmptyAgentName|TestExecuteCallAgent_AgentNotAllowed' ./internal/agentrun`; `go test -run 'TestBedrock_AWSRunParity|TestRun_SubAgent' ./pkg/runner` (not touched, so without `-race`); cmd evidence `go test -run 'TestIntegration_SubAgent_DepthLimit|TestRun_DryRun_ShowsSubAgents|TestIntegration_SubAgent' ./cmd` (`DryRunInfo.MaxDepth` unchanged).
    - Ledger rows: the approved row (fact map above) and the `Parent` doc comment.
    - Verify: `go test -race ./internal/agentrun/...`; `golangci-lint run ./internal/agentrun/...`.

### S3 — Deadline (R2, D1, D3)

- [x] T4: deadline (parent; split below) — **R2, D1, D3**
  - [x] T4a: characterization — deadline and zero-setting guards that pass at `657bf35`. Budget: 30 min. Package: `internal/agentrun` (new test file only). Runs in parallel with T1, T2a, T3a, T5a and T6.
    - New `internal/agentrun/ceiling_deadline_test.go`, with `deadlineProvider` landing here:
      - `TestCallAgent_NoNestedDefaultDeadline` (table, R2 "No 120s nested default"). It calls `CallAgent` with `Parent{…, Timeout: 0, Construct: constructing(dp)}`, and the sub-agent has no `timeout`. `dp` answers `final` at once.
        - row `no parent deadline`: the context is `context.Background()`, and `dp` recorded no deadline;
        - row `parent deadline`: the context has `context.WithDeadline` at now + 30 s, and `dp` recorded exactly that deadline.
      - `TestCallAgent_ZeroOwnSettingsNeverTighten` (D1; every setting is 0 at once). The sub-agent has `timeout = 0`, `[sub_agents_config] max_depth = 0, timeout = 0`, `[budget] max_tokens = 0`, `sub_agents = ["g"]` and `tools = ["read_file"]`. The call uses `Parent{Depth: 0, MaxDepth: 3, BudgetTracker: budget.New(50), Construct: constructing(dp)}` under a context with a 30 s deadline D.
        - `dp` answers two `read_file` tool uses (10+20 tokens each, as `provider.Response`).
        - Expected:
          - the first request's tools include `call_agent` (remaining 2);
          - every request's recorded deadline is exactly D;
          - exactly 2 requests are made, and the result is the second reply's text. The shared 50 alone stops it.
      - `TestCallAgent_ExplicitLargerTimeoutNeverLoosens` (table, R2; under a 10 s guard; the sub-agent has its own `timeout = 100` and its server is `blockingAgentServer`):
        - row `under per-call 1`: `Parent.Timeout` 1;
        - row `under parent with 1 s left`: the context has a 1 s deadline and `Parent.Timeout` is 0.

        Both rows expect a wrapped failure containing `context deadline exceeded` in under 5 s.
      - `TestRun_TopLevelDeadlineReachesDescendants` (table; AGENTS.md explicit versus omitted; under a 10 s guard). The chain p → c → g has no per-call or own limits; g blocks (`blockingAgentServer(t, "ROLE-G", …)`), and p and c each delegate once. Queue `c done` and `p done` too, in case a request slips through.
        - row `explicit Spec.Timeout`: `Spec.Timeout` 1;
        - row `TOML timeout`: p's TOML `timeout = 1` and `Spec.Timeout` 0.

        Both rows expect: `Run` returns in under 5 s, and `o.Cause` is not `ok` (the cause is asserted in T5d).
      - `TestRun_SequentialCallTimersStartPerCall` (edge row "Several `call_agent` calls in one batch with `parallel = false`"; D3).
        - (As built in 4fc31a9 after review: replies take 2.5 s under `timeout = 4`, elapsed bounds [5 s, 10 s); the original plan below said 2 s / 3 s / ≥4 s.) - setup: p has `sub_agents = ["a", "b"]` and `[sub_agents_config] parallel = false, timeout = 3`. p's first reply calls a and then b in one turn. An `httptest` server answers a and b, each after a 2 s delay that ends early only if the request context ends, and answers p from a queue. The test runs under a 15 s guard (the stated exception to the 10 s rule) and asserts an elapsed time under 10 s.
        - expected: both tool results (`o.Calls`) are the children's texts with `IsError` false, and the elapsed time is at least 4 s and under 10 s. If one timer covered the whole batch, b would fail at 3 s.
    - No RED. Record the passing run before T4b.
    - Verify: `go test -race ./internal/agentrun/...`; `golangci-lint run ./internal/agentrun/...`.
  - [x] T4b: own `timeout` and the direct parent's per-call value — **R2, D1**. Budget: 30 min. Package: `internal/agentrun`. After T3b and T4a.
    - Test first, in `internal/agentrun/ceiling_deadline_test.go` (every test under a 10 s guard):
      - `TestCallAgent_OwnTimeoutTightens` (R2): the sub-agent has `timeout = 1`, `Parent.Timeout` is 0, and the server is `blockingAgentServer`. Expected: a wrapped failure containing `context deadline exceeded` in under 5 s. RED: today only the 10 s guard ends it (probe 7).
      - `TestRun_PerCallOnlyAtDirectParent` (R2):
        - setup: p has `sub_agents_config.timeout = 100` and `sub_agents = ["c"]`. c has `sub_agents_config.timeout = 1` and `sub_agents = ["g"]`. g blocks. p delegates to c, and c delegates to g, then answers `c done`; p answers `p done`. The server is an inline `httptest` handler in this test, not `blockingAgentServer` (which records no bodies): it routes by the markers `ROLE-P`, `ROLE-C` and `ROLE-G`, appends each request body to a mutex-guarded per-marker slice, answers p and c from queues, and blocks `ROLE-G` requests until `r.Context().Done()`.
        - expected: c's tool result for g is a wrapped failure containing `context deadline exceeded`, read with `anthropicToolResults` from c's second recorded body; p's `o.Calls[0]` is `c done` with `IsError` false; the cause is `ok`; elapsed under 5 s.
        - RED: today g gets p's 100 s, so the 10 s guard ends the run.
      - `TestCallAgent_RetriesWithinOwnTimeout` (R2 "Retries within deadline"): the sub-agent has `[retry] max_retries = 3, backoff = "fixed", initial_delay_ms = 5000, max_delay_ms = 5000` and its own `timeout = 1`; the server always answers 429 `rate_limit_error`; `Parent.Timeout` is 0. Expected: a wrapped failure in under 5 s. RED: today the backoff runs until the guard.
    - Implement in `internal/agentrun/nested.go`:
      - add `ceilingContext` (design choices). At Step 13 (`internal/agentrun/nested.go:273-281`), take `start := time.Now()`, then `callCtx, cancel := ceilingContext(ctx, start, opts.Timeout)` and `callCtx, cancelOwn := ceilingContext(callCtx, start, cfg.Timeout)`, deferring both cancels. The position after MCP connect is unchanged until T4c;
      - `runState.subAgentTimeout` (`internal/agentrun/nested.go:315`) becomes `cfg.SubAgentsConf.Timeout`, so a grandchild's `Parent.Timeout` (`internal/agentrun/dispatch.go:80`) is its own parent's value;
      - comment only:
        - the `Parent` doc says `Timeout` is the calling run's own `sub_agents_config.timeout`, applied per call;
        - the doc of `TestCallAgent_DeadlineFromTopLevel` (`internal/agentrun/nested_run_test.go:418-420`) says it pins that a deep nested run is bounded by its direct parent's per-call value or by the time its parent has left, whatever its own larger `timeout` (R2). The two row comments stay true and stay as they are.
    - Evidence, unchanged: T4a; `go test -race -run 'TestCallAgent_DeadlineFromTopLevel|TestExecuteCallAgent_Timeout|TestCallAgent_ZeroTimeoutUsesParentContext|TestCallAgent_RetryWithinDeadline|TestRun_NestedBudgetSiblings' ./internal/agentrun`; `go test -run 'TestBedrock_AWSRunParity' ./pkg/runner` (not touched, so without `-race`); cmd evidence `go test -run 'TestIntegration_SubAgent|TestIntegration_Timeout_ContextDeadlineExceeded' ./cmd`.
    - Ledger rows: the comment-only edits above.
    - Verify: `go test -race ./internal/agentrun/...`; `golangci-lint run ./internal/agentrun/...`.
  - [x] T4c: the deadline starts at dispatch and covers setup — **R2, D3**. Budget: 30 min. Package: `internal/agentrun`. After T4b.
    - Test first: `TestCallAgent_DeadlineCoversSetup` in `internal/agentrun/ceiling_deadline_test.go`, with `newMCPStallServer` landing here.
      - setup: the sub-agent has one `[[mcp_servers]]` entry, `name = "s"`, `transport = "streamable-http"`, at `newMCPStallServer(t, "initialize")`. `Parent.Timeout` is 1, under a 10 s guard.
      - expected: in under 5 s, a wrapped failure whose content starts with `Error: sub-agent "h" failed - failed to connect MCP server "s": ` and ends with `. You may retry or proceed without this result.`, and 0 LLM requests.
      - RED: today the per-call timer starts after connect, so the guard ends it.
    - Implement in `internal/agentrun/nested.go: runNested`:
      - `start := time.Now()` and `callCtx, cancel := ceilingContext(ctx, start, opts.Timeout)` become the first statements;
      - `ceilingContext(callCtx, start, cfg.Timeout)` moves into Step 6b;
      - `connectMCP` (`internal/agentrun/nested.go:265`) receives `callCtx`. The Step 13 block is gone, and the turn loop and `prov.Send` keep using `callCtx`;
      - the deferred router close stays after the cancels are deferred, so the router closes before the context is cancelled.
    - Evidence, unchanged: T4a, T4b and `TestRun_NestedBudgetSiblings` (its gated MCP server in the `parallel omitted` row connects under no per-call value); `go test -race -run 'TestCallAgent_MCPFailureText|TestCallAgent_CheckOrder|TestCallAgent_SetupFailureText|TestMCPServers_SubAgentNotInherited' ./internal/agentrun`; `go test -run 'TestMCPServers_SubAgentNotInherited|TestOutcomeMapping_Causes' ./pkg/runner` (not touched, so without `-race`); cmd evidence `go test -run 'TestIntegration_MCP|TestIntegration_SubAgent' ./cmd`.
    - Verify: `go test -race ./internal/agentrun/...`; `golangci-lint run ./internal/agentrun/...`.

### S4 — Causes (R4, D4, D5)

S4 needs S3, because its deadline cases need nested deadlines.

- [x] T5a: characterization of runner errors on deadline and cancel, then the runner guard — **R4, D5**. Budget: 30 min. Package: `pkg/runner`. Runs in parallel with T1–T4c and T6; lands before T5c.
  - New `pkg/runner/context_end_test.go: TestRun_ContextEndErrorsUnchanged` (table, through public `Run`). The provider server blocks until the request context ends or 8 s, and signals each arrival on a channel. Every row expects:
    - nil `Result`;
    - `IsRuntimeError(err)`, and not `IsBudgetExceededError(err)`;
    - stdout and stderr empty.

    Rows (probe rows 15–16):
    - `Options.Timeout 1`: `err.Error()` is `provider timeout error: retry with backoff (context deadline exceeded): timeout: context deadline exceeded`, and `errors.Is(err, context.DeadlineExceeded)`;
    - `Options.Timeout 1, JSON`: the same;
    - `Options.Timeout 1, tools`: the agent has `tools = ["read_file"]`; the same;
    - `TOML timeout 1`: the agent has `timeout = 1`, and `Options.Timeout` is 0; the same;
    - `caller cancel`: the context is cancelled once the request arrives (a `select` with a 10 s timeout). `err.Error()` is `provider timeout error: retry with backoff (context canceled): timeout: context canceled`, and `errors.Is(err, context.Canceled)`.
  - It passes at `657bf35`. Record that run.
  - Then change `pkg/runner/run.go: Run` at line 69 as the design choices say (D5 guard). This is a no-op today: no top-level `Outcome` carries both `ceiling` and `Err`. The test passes unchanged after the edit.
  - Evidence, unchanged: `go test -race -run 'TestOutcomeMapping_Causes|TestFailureError_Causes|TestToolObserverCancelDuringDecision|TestToolHookCancelDuringDecision|TestRun_BudgetExceeded' ./pkg/runner`; cmd evidence `go test -run 'TestIntegration_Timeout_ContextDeadlineExceeded|TestRun_BudgetExceeded' ./cmd`.
  - Verify: `go test -race ./pkg/runner/...`; `golangci-lint run ./pkg/runner/...`; `git diff 657bf35 -- pkg/runner/run.go` shows only the one condition.

- [x] T5: context-end causes (parent; split below) — **R4, D4, D5**
  - [x] T5c: `endedCause`, the turn loop and Nested Run causes — **R4, D4**. Budget: 30 min. Package: `internal/agentrun`. After T4c and T5a.
    - Test first, in the new `internal/agentrun/cause_test.go`, with `cancelOnWriter` landing here:
      - `TestEndedCause` (table): runtime with a live context → `runtime`; `config` with an ended context → `config`; a passed deadline → `ceiling`; a cancel with no deadline → `cancelled`; a cancel with a future deadline → `cancelled`; a parent past its deadline with a `WithCancel` child → `ceiling` (deadline wins).
      - `TestRunNested_ContextEndCauses` (table). Each row runs twice on a fresh setup (servers, contexts, signal channels): `runNested` for the `Outcome` cause, and `CallAgent` for the text. Each text must equal the probe's text byte for byte. Blocking rows run under a 10 s guard and assert under 5 s. Rows:
        - `own timeout expiry` (`timeout = 1`) → `ceiling`, probe 6 text;
        - `per-call expiry` (`Parent.Timeout` 1) → `ceiling`, probe 6 text;
        - `inherited parent deadline` (context deadline 1 s) → `ceiling`, probe 6 text;
        - `expired at dispatch` → `ceiling`, probe 6 text, 0 requests (edge row);
        - `deadline passes during a tool` (`Parent.Timeout` 1, `run_command` `sleep 2; echo done`) → `ceiling`, probe 6 text, 1 request (edge row);
        - `cancelled during call` (cancel when the request arrives) → `cancelled`, probe 9 text;
        - `cancelled during backoff` (`[retry]` 3 × 5000 ms fixed, 429 server, `Parent{Verbose: true, Stderr: cancelOnWriter("[retry] Attempt")}`) → `cancelled`, probe 10 text, under 3 s (edge row);
        - `provider error, live context` (500 `boom`, no `[retry]`) → `runtime`, probe 11 text;
        - `load failure, expired context` → `config`, probe 12 text;
        - `MCP connect stalls` (`newMCPStallServer(t, "initialize")`, `Parent.Timeout` 1) → `ceiling`; text prefix `Error: sub-agent "h" failed - failed to connect MCP server "s": ` and the wrapper suffix (D4);
        - `MCP list stalls` (`newMCPStallServer(t, "tools/list")`, `Parent.Timeout` 1) → `ceiling`; text prefix `Error: sub-agent "h" failed - failed to list MCP tools from "s": ` and the wrapper suffix (D4).
      - RED against T4c: every `ceiling` and `cancelled` row reports `runtime`, and `TestEndedCause` fails against a stub that returns `c`.
    - Implement:
      - add `endedCause` to `internal/agentrun/loop.go`. Apply it at `internal/agentrun/loop.go:61` (`Cause: endedCause(ctx, CauseRuntime)`) and at `internal/agentrun/nested.go:267` (`endedCause(callCtx, setupErr.mainFailure().Cause)`);
      - the top-level tool path also goes through `turnLoop`, so a top-level tool-path deadline now reports `ceiling` with its `Failure`. T5a's guard keeps every runner error unchanged; T5a's `tools` row is the evidence;
      - comment only (D9): `internal/agentrun/spec.go:59` says `CauseCeiling` is a run stopped by its token budget or by an expired deadline; `internal/agentrun/spec.go:65` says `CauseCancelled` is a run whose context was cancelled with no passed deadline (the "not produced yet" text goes). Three more comments become false in this task and are updated: the `Failure` doc (`internal/agentrun/spec.go:69-70`) lists ceiling among the causes a `Failure` can carry (a deadline ceiling, and a nested budget ceiling before the first call); the `Outcome.Err` comment (`internal/agentrun/spec.go:119`) says Err is nil for ok and for a budget ceiling once a provider call was made, and non-nil for a deadline ceiling; the comment at `internal/agentrun/run.go:268` says a budget ceiling Outcome carries every output field (a deadline ceiling returns through `failed`).
    - Evidence, unchanged:
      - T5a (`go test -run 'TestOutcomeMapping_Causes|TestToolObserverCancelDuringDecision|TestToolHookCancelDuringDecision' ./pkg/runner` and `go test ./pkg/runner/...`, not touched here, so without `-race`);
      - `go test -race -run 'TestCallAgent_DeadlineFromTopLevel|TestCallAgent_ZeroTimeoutUsesParentContext|TestCallAgent_RetryWithinDeadline|TestExecuteCallAgent_Timeout|TestExecuteCallAgent_APIError|TestRun_CacheUsage' ./internal/agentrun`;
      - `go test -run 'TestBedrock_AWSRunParity' ./pkg/runner` (the `cancellation_after_request` text, `pkg/runner/bedrock_parity_test.go:861`);
      - cmd evidence `go test -run 'TestIntegration_Timeout_ContextDeadlineExceeded|TestIntegration_SubAgent' ./cmd`.
    - Ledger rows: the five comment edits above (`internal/agentrun/spec.go:59`, `internal/agentrun/spec.go:65`, `internal/agentrun/spec.go:69-70`, `internal/agentrun/spec.go:119`, `internal/agentrun/run.go:268`).
    - Verify: `go test -race ./internal/agentrun/...`; `golangci-lint run ./internal/agentrun/...`.
  - [x] T5d: top-level causes and the approved cancel-cause rewrites — **R4, D5**. Budget: 30 min. Package: `internal/agentrun`. After T5c.
    - Test first:
      - **Approved rewrite** (`054_agent_run_milestones.md:354`). Its old-to-new fact map:

        | Site | Old (`657bf35`) | New |
        |---|---|---|
        | `internal/agentrun/observer_test.go:508` (`TestToolObserverCancelDuringDecision`) | `o.Cause != CauseRuntime` | `o.Cause != CauseCancelled` |
        | same line, `errors.Is(o.Err, context.Canceled)` | kept | kept |
        | failure message at the next line | "want runtime cancellation" | "want cancelled cancellation"; message text only |
        | `internal/agentrun/hook_test.go:423` (`TestToolHookCancelDuringDecision`) | `o.Cause != CauseRuntime` | `o.Cause != CauseCancelled` |
        | same line, `o.Err != nil` and `o.Err.Msg == "tool hook: run canceled"` | kept | kept |
        | failure message at `internal/agentrun/hook_test.go:424` | "want runtime tool hook: run canceled" | "want cancelled tool hook: run canceled"; message text only |
        | `internal/agentrun/hook_test.go:426-428` `errors.Is(o.Err, context.Canceled)`, and every hook-log, observer and file check in both tests | kept | kept |

        RED against T5c: both report `runtime`.
      - `TestRun_ContextEndCauses` (table) in `internal/agentrun/cause_test.go`, through `Run`. Blocking rows run under a 10 s guard and assert under 5 s:
        - `explicit Spec.Timeout`: single-shot, `Spec.Timeout` 1 → `ceiling`, `Err.ProviderCall` true, `errors.Is(o.Err, context.DeadlineExceeded)`;
        - `TOML timeout`: TOML `timeout = 1`, `Spec.Timeout` 0 → the same;
        - `tools`: `tools = ["read_file"]`, `Spec.Timeout` 1 → the same (already green after T5c);
        - `caller cancel`: cancelled when the request arrives → `cancelled`, `errors.Is(o.Err, context.Canceled)`;
        - `MCP connect stalls`: `Spec.MCPServers` holds `newMCPStallServer(t, "initialize")`, `Spec.Timeout` 1 → `ceiling`, `Err.Msg` `failed to connect MCP server "s"`.

        RED against T5c: the single-shot, cancel and MCP rows report `runtime`.
    - Implement in `internal/agentrun`:
      - `internal/agentrun/run.go:176` becomes `Cause: endedCause(ctx, CauseRuntime)`;
      - `internal/agentrun/run.go:98` passes the result of `setupErr.mainFailure()` through `endedCause(ctx, f.Cause)` before `failed(f)`;
      - `internal/agentrun/dispatch.go:137` becomes `Cause: endedCause(ctx, CauseRuntime)`.
    - Evidence, unchanged:
      - T5a: `go test ./pkg/runner/...` (not touched, so without `-race`), including `pkg/runner/run_test.go:1538`, `pkg/runner/run_test.go:1706`, which still see a `RuntimeError` wrapping `context.Canceled`;
      - cmd evidence `go test -run 'TestIntegration_Timeout_ContextDeadlineExceeded|TestRun_BudgetExceeded|TestIntegration_MCP' ./cmd` (still exit 3 for `--timeout 1`; budget still exit 4).
    - Ledger rows: the approved row (fact map above).
    - Verify: `go test -race ./internal/agentrun/...`; `golangci-lint run ./internal/agentrun/...`; `git diff 657bf35 -- internal/agentrun/observer_test.go internal/agentrun/hook_test.go` shows only the fact-map lines.

### S6 — Negative `MaxTokens` (R8, D8)

- [x] T6: a negative `MaxTokens` is a config error — **R8, D8**. Budget: 30 min. Packages: `internal/agentrun`, `pkg/runner`, `cmd` (three packages, one R-ID). Independent of S1–S4: it touches `prepare.go`, `plan_test.go`, two `pkg/runner` test files and one new `cmd` test file, and none of them is edited by another task. It runs in parallel with any task.
  - Test first:
    - `internal/agentrun/plan_test.go: TestPlan_FailurePrecedence` gains three rows after the `negative MaxTurns` row (`internal/agentrun/plan_test.go:50-55`); no existing row changes. A local `neg := -1` is added at the top of the function. The rows:
      - `negative MaxTokens`: `Spec{MaxTokens: &neg}` → `config`, `Options.MaxTokens must be non-negative, got -1`, no wrapped error;
      - `negative MaxTurns and MaxTokens`: `Spec{MaxTurns: -1, MaxTokens: &neg}` → `Options.MaxTurns must be non-negative, got -1` (D8 order);
      - `unknown agent with negative MaxTokens`: `Spec{AgentName: "missing", MaxTokens: &neg}` → `config` with the `failed to load agent` prefix (`wantPrefix`; R8 order).
    - **Approved rewrite** (`054_agent_run_milestones.md:355`) of `pkg/runner/negative_max_tokens_test.go`. Its old-to-new fact map:

      | Fact | Old (`657bf35`, `pkg/runner/negative_max_tokens_test.go:12-47`) | New |
      |---|---|---|
      | function name and doc comment | `TestRun_NegativeMaxTokensSingleShot`; pins D-AG8 | `TestRun_NegativeMaxTokensConfigError`; pins the R8 `ConfigError` |
      | shape | one single-shot run | table: `single-shot` (the old fixture), `tool-using` (the agent adds `tools = ["read_file"]`; probe 21) and `dry run` (`DryRun: true`; probe 17) |
      | requests | exactly 1 | 0 |
      | stdout | `hello` | empty |
      | error | `IsBudgetExceededError`, `budget exceeded: used 7 of -1 tokens; …` | `IsConfigError`, `err.Error()` exactly `Options.MaxTokens must be non-negative, got -1`, `errors.Unwrap(err)` nil, nil `Result` |
      | stderr | `budget exceeded: used 7 of -1 tokens\n` | contains no `budget exceeded:` |

      RED: every row fails today, and the `tool-using` row panics.
    - `pkg/runner/options_mapping_test.go: TestOptionsMapping_MaxTokens` (`pkg/runner/options_mapping_test.go:169-211`) gains a `-1` row. The anonymous struct gets a `wantConfig string` field, and the loop a branch taken only when it is set. That branch asserts `IsConfigError(err)`, `err.Error() == wantConfig` and `mock.RequestCount() == 0`. The `nil uses TOML budget` and `explicit zero is unlimited` rows and their checks are unchanged (spec R7 "Added rows").
    - New `cmd/max_tokens_flag_test.go: TestRun_MaxTokensFlagExplicitValues` (table). It uses `resetRunCmd`, `setupRunTestAgent` and an agent with TOML `[budget] max_tokens = 5`. The mock queues `AnthropicResponseWithTokens("Over", 3000, 3000)`. Rows:
      - `--max-tokens -1` → `ExitError` code 2, the error text contains `Options.MaxTokens must be non-negative, got -1`, 0 requests, stdout empty (probe 19);
      - `--dry-run --max-tokens=-1` → code 2, 0 requests;
      - `explicit zero`: `--max-tokens 0` → nil error, 1 request, stdout `Over`. Explicit 0 is unlimited and overrides TOML (probe 20; passes before and after).

      The omitted-flag case stays pinned by `TestRun_BudgetTomlUsedWhenFlagZero` (`cmd/run_test.go:2576`), which is unchanged.
  - Implement: `internal/agentrun/prepare.go: prepare`, add the check after line 107, as the design choices say.
  - Evidence, unchanged: `go test -run 'TestRun_BudgetTomlUsedWhenFlagZero|TestRun_BudgetExceeded|TestRun_BudgetJSON_IncludesFields|TestRun_DryRun' ./cmd` (the package is touched, but these are existing tests); `go test -race -run 'TestOptionsMapping_|TestOutcomeMapping_Causes' ./pkg/runner`.
  - Ledger rows: the approved row (fact map above); the added rows of `TestPlan_FailurePrecedence` and `TestOptionsMapping_MaxTokens`.
  - Verify: `go test -race ./internal/agentrun/... ./pkg/runner/... ./cmd/...`; `golangci-lint run ./internal/agentrun/... ./pkg/runner/... ./cmd/...`.

### S5 — Docs, CHANGELOG, anchors and ledger (R6, R7, D10, D11)

- [x] T7: docs, CHANGELOG, anchor and `TAGS.md` — **R6, D10, D11**. Budget: 30 min. After T2b, T3b, T4c, T5d and T6. The docs text may be drafted earlier, but it lands here, so `CHANGELOG.md` and `nested.go` have one writer.
  - `docs/design/sub-agent-pattern.md`:
    - §Config (`docs/design/sub-agent-pattern.md:68-78`): the sample's comments say:
      - `max_depth` defaults to 3 for the top-level agent, with a hard maximum of 5;
      - `timeout` is the per-call limit in seconds for each of this agent's direct sub-agents, with no default, and 0 or omitted means no per-call limit. The `(default: 120)` claim at `docs/design/sub-agent-pattern.md:77` goes.

      One sentence follows: a sub-agent inherits what its parent has left (tokens, time and depth), and its own `timeout`, `max_depth` and `budget.max_tokens` can only tighten that.
    - §Depth Limiting (`docs/design/sub-agent-pattern.md:80-85`) states four facts:
      - the default max depth of 3 applies to the top-level agent;
      - a sub-agent without `max_depth` inherits the remaining depth;
      - a sub-agent's own `max_depth` can only lower it;
      - at 0 remaining depth `call_agent` is not offered, and a call made anyway is rejected. The hard maximum of 5 stays.
    - §Failure Handling (`docs/design/sub-agent-pattern.md:91-101`) is unchanged.
  - `docs/src/configuration/token-budget.md`: after line 3, one sentence (D10): "A sub-agent's own `[budget] max_tokens` caps the tokens of that sub-agent and its own sub-agents, within what its parent has left; their tokens still count toward every ancestor's budget."
  - `CHANGELOG.md`, `## [Unreleased]` → `### Fixed` (`CHANGELOG.md:17`): append these six entries verbatim, after the existing last `Fixed` entry (spec R6):
    1. "A sub-agent's own `[budget] max_tokens` now caps the tokens of that sub-agent and its own sub-agents, within what its parent has left, and their tokens still count toward every ancestor's budget. Previously a sub-agent's own budget was ignored."
    2. "A sub-agent's own `timeout` now bounds its run, within the time its parent has left. Previously it was ignored."
    3. "Each agent's `[sub_agents_config] timeout` now applies per call to its own direct sub-agents. Previously every sub-agent, at any depth, got the top-level agent's value."
    4. "The per-call sub-agent timeout now also covers the sub-agent's setup, including connecting its MCP servers. Previously its timer started after the MCP servers connected."
    5. "A sub-agent's own `[sub_agents_config] max_depth` now limits nesting below it, within its parent's remaining depth. Previously it was ignored."
    6. "A negative `--max-tokens` or `Options.MaxTokens` is now rejected as a configuration error (exit 2) before any request. Previously a run with tools panicked, and a run without tools made a request and then reported the budget as exceeded."
  - Anchor (D11), comment only: on the "Step 6b: Ceilings" block in `internal/agentrun/nested.go: runNested`, add `// @anchor:agentrun:policy Derive a Nested Run's budget, deadline and remaining depth from what its parent has left; its own explicit settings only tighten them.`
  - `TAGS.md`: the `agentrun` meaning (`TAGS.md:18`) gains "Ceiling inheritance" after "the turn loop at every depth". No new surface, because `internal/budget` has no anchor.
  - Discovery command: it lists two `@anchor:agentrun:policy` lines (`internal/agentrun/mcp.go`, `internal/agentrun/nested.go`), and every registry entry matches at least one anchor.
  - Verify: `~/.agents/scripts/docs-lint --since 657bf35` exits 0; `gofmt -l internal/agentrun/nested.go` prints nothing; `golangci-lint run ./internal/agentrun/...`; `go test -race ./internal/agentrun/...`.

### Final — Integrated audit and milestone gates (R5, R6, R7)

- [ ] T8: mechanical audit and gates — **R5, R6, R7**. Budget: 30 min. Last.
  - Spec mechanical checks:
    - `go build ./...` passes;
    - `rg -n '^var ' internal/agentrun --glob '!*_test.go'` prints nothing;
    - `rg -n 'endedCause\(' internal/agentrun --glob '!*_test.go'` shows the definition in `loop.go` and exactly five call sites: `loop.go` (one), `nested.go` (one), `run.go` (two) and `dispatch.go` (one) (D4 is exhaustive);
    - `rg -n 'maximum sub-agent depth' internal/agentrun/nested.go` shows the one format, with `opts.Depth` (D2);
    - `rg -n 'default: 120' docs/design/sub-agent-pattern.md` prints nothing (R6).
  - Test-name check. It must print exactly `TestCallAgent_OwnCeilingsIgnored` and `TestRun_NegativeMaxTokensSingleShot`, the two names that T2b and T6 changed. Run under bash:

    ```sh
    comm -23 \
      <(git grep -h -o -E '^func Test[A-Za-z0-9_]+' 657bf35 -- 'internal/*_test.go' 'pkg/runner/*_test.go' 'cmd/*_test.go' | sort -u) \
      <(git grep -h -o -E '^func Test[A-Za-z0-9_]+' -- 'internal/*_test.go' 'pkg/runner/*_test.go' 'cmd/*_test.go' | sort -u)
    ```

  - Zero-diff and diff-shape checks against `657bf35`:
    - `git diff --stat 657bf35 -- cmd` lists only the new `cmd/max_tokens_flag_test.go`;
    - `git diff --stat 657bf35 -- pkg/runner` lists only `pkg/runner/run.go` (the T5a condition), `pkg/runner/negative_max_tokens_test.go` (T6), `pkg/runner/options_mapping_test.go` (T6 row and branch) and the new `pkg/runner/context_end_test.go`. In particular, `git diff 657bf35 -- pkg/runner/bedrock_parity_test.go` prints nothing (no fixture translation, D9);
    - `git diff --stat 657bf35 -- internal/agent internal/provider internal/mcpclient internal/tool internal/testutil` prints nothing;
    - in `internal/agentrun`, existing test files change only at:
      - `call_agent_test.go`: `TestExecuteCallAgent_DepthLimitReached` only;
      - `nested_result_test.go`: the T2b fact-map lines;
      - `nested_run_test.go`: the `TestCallAgent_DeadlineFromTopLevel` doc comment only;
      - `observer_test.go` and `hook_test.go`: the T5d fact-map lines;
      - `plan_test.go`: the three added rows and `neg`.

      Every other existing `internal/agentrun/*_test.go` file has no diff (`git diff --stat 657bf35 -- internal/agentrun`);
    - `git diff --stat 657bf35 -- internal/budget` lists `budget.go` and the new `hierarchy_test.go`; `budget_test.go` has no diff.
  - Assertion ledger (R7): the checkpoint holds:
    - the four approved rows with their fact maps (T2b, T3b, T5d, T6);
    - the added rows (T6);
    - the comment-only edits: the `Parent` doc (T2b, T3b, T4b), the `TestCallAgent_DeadlineFromTopLevel` doc (T4b), and the comments at `internal/agentrun/spec.go:59`, `internal/agentrun/spec.go:65`, `internal/agentrun/spec.go:69-70`, `internal/agentrun/spec.go:119`, `internal/agentrun/run.go:268` (T5c);
    - the passing-unchanged list of spec R7, each with the task whose evidence ran it.

    Any other assertion change is a blocker: stop and report.
  - R5, full apidiff of `pkg/runner` from `657bf35`. Run under bash. It must print nothing, additions included:

    ```sh
    tmp=$(mktemp -d) && git archive 657bf35 | tar -x -C "$tmp" \
      && (cd "$tmp" && go run golang.org/x/exp/cmd/apidiff@v0.0.0-20261106192419-47ce03d25ef0 -w "$tmp/old.export" github.com/jrswab/axe/pkg/runner) \
      && go run golang.org/x/exp/cmd/apidiff@v0.0.0-20261106192419-47ce03d25ef0 "$tmp/old.export" github.com/jrswab/axe/pkg/runner; rm -rf "$tmp"
    ```

  - R6 docs:
    - `git diff 657bf35 -- CHANGELOG.md` adds exactly the six T7 entries under `### Fixed`;
    - `git diff --stat 657bf35 -- docs/src docs/design` lists only `docs/src/configuration/token-budget.md` and `docs/design/sub-agent-pattern.md`;
    - `git diff 657bf35 -- GLOSSARY.md AGENTS.md COMPATIBILITY.md` prints nothing;
    - `TAGS.md` matches T7, and the discovery command shows the new anchor.
  - Record, without fixing, that the 005 spec's "Overlap with the 004 spec" section cites lines of the 004 spec and needs a citation refresh before 005 starts (spec Context, "Order with 005").
  - Gates, in order, recording each command's exit status:
    1. The declared test gate in `.agents/factory-gates.json` (`go test -race ./...`): do not run it here. The Factory completion gate runs it; record its result and exit status from the orchestrator's evidence.
    2. `golangci-lint run` (declared gate)
    3. `make apidiff`, which must report no change to `pkg/runner`
    4. `.agents/scripts/ci-check integrity` (gofmt, `go mod verify`, `go mod tidy -diff`)
    5. `.agents/scripts/ci-check vet`
    6. `.agents/scripts/ci-check build`
    7. `~/.agents/scripts/docs-lint --since 657bf35`
  - `.agents/scripts/ci-check test` is `go test -race -v ./...`, the same suite as gate 1, so it is not run here either; say so. Report every gate not run, with the reason:
    - Docker smoke, actionlint and the Python helper tests apply only to workflow, container or script changes, and 004 has none.
    - `mdbook build docs/` applies because `docs/src/configuration/token-budget.md` changes. `mdbook` is not installed locally (`which mdbook` finds nothing at `370dfb6`), so it is not run; the `docs.yml` workflow builds it in CI. Report it as not run.

## Requirement and decision coverage

| ID | Tasks |
|---|---|
| R1 | T1 (trackers), T2a (guards: omitted, zero, larger, whole tree, parallel totals), T2b (wiring, approved row, tighten) |
| R2 | T4a (no default, larger never loosens, top-level deadline, per-call start), T4b (own, direct parent, retries), T4c (setup) |
| R3 | T3a (check order, omitted, larger, no-tools), T3b (min rule, D2 text, approved rewrite, tighten) |
| R4 | T5a (runner errors unchanged, guard), T5c (nested causes, `endedCause`), T5d (top level, approved row) |
| R5 | T2a, T3a, T4a (never loosen); T5a (runner); T8 (apidiff, zero-diff); evidence lists in every task |
| R6 | T7, T8 |
| R7 | T2b, T3b, T5d, T6 (approved rows and ledger rows); T8 (ledger, name check, diff shape, gates) |
| R8 | T6 |
| D1 | T1 (`Child(0)`), T2a (`zero is omitted`), T4a (`TestCallAgent_ZeroOwnSettingsNeverTighten`), T3b and T4b (`own > 0` / `seconds > 0` rules) |
| D2 | T3a (check order, probes 1–2), T3b |
| D3 | T4a (per-call start with `parallel = false`), T4c |
| D4 | T5c (`TestEndedCause`; nested rows including MCP connect and list), T5d (top-level provider, MCP, hook) |
| D5 | T5a (guard and characterization), T5d; cmd evidence `TestIntegration_Timeout_ContextDeadlineExceeded` |
| D6 | T2a (`TestRun_NestedBudgetWholeTree`); evidence `TestRun_NestedPrintsNoTopLevelDiagnostics` in T2b |
| D7 | design rules (concurrency tests); T2a parallel totals; no cap added |
| D8 | T6 |
| D9 | design choices (no translation); comment edits in T2b, T3b, T4b, T5c (five production comments); T8 ledger and `bedrock_parity_test.go` zero diff |
| D10 | T7 |
| D11 | T7 |

| Edge case (spec) | Tasks / pinning tests |
|---|---|
| Parent remaining time shorter than the per-call value or own `timeout` | T4a `TestCallAgent_ExplicitLargerTimeoutNeverLoosens`; existing `TestCallAgent_DeadlineFromTopLevel` |
| Deadline already passed when the call is dispatched | T5c row `expired at dispatch` |
| Deadline passes during a tool call inside the Nested Run | T5c row `deadline passes during a tool` |
| Explicit cancel during retry backoff | T5c row `cancelled during backoff` |
| A sibling spends the shared budget while another runs | existing `TestRun_NestedBudgetSiblings` (both rows; evidence in T2b) |
| Child's own budget spent, parent's not | T2b `TestCallAgent_OwnBudgetTightens` (both rows) |
| Parent has no budget; child has one | T2b row `child limit stops a grandchild before its first call`; T1 row `nil parent` |
| `budget.max_tokens = 0`, `timeout = 0`, `max_depth = 0` on a sub-agent | T2a `zero is omitted`; T4a `TestCallAgent_ZeroOwnSettingsNeverTighten` |
| Own `max_depth` larger than parent remaining − 1 | T3a `TestRun_ExplicitLargerMaxDepthNeverLoosens` |
| Forced `call_agent` at 0 remaining depth | T3b (approved rewrite, `TestRun_OwnMaxDepthTightens`); T3a check order |
| A model calls `call_agent` while the request offered no tools | T3a `TestCallAgent_CallAgentWithoutToolsCountsAsDone`; existing `TestCallAgent_ToolCallsWithoutToolsCountAsDone` |
| Negative `--max-tokens` / `Options.MaxTokens` | T6 (all three tests; `Plan` row) |
| `--max-tokens 0` explicit | T6 row `explicit zero`; existing `TestOptionsMapping_MaxTokens` explicit-zero row |
| `Parent.BudgetTracker` nil at the nested entry | T1 row `nil parent`; T2b grandchild row (nil tracker) |
| Parallel nested runs at every depth | T1 `TestBudgetTracker_ConcurrentChildCharges`; T2a `TestRun_NestedBudgetParallelTotals`; existing `TestCallAgent_ConcurrentNestedRuns`; Factory completion gate |
| Verbose with nil `Stderr` | existing `TestCallAgent_VerboseFailureLineCount` nil-`Stderr` row (evidence in T3b) |
| Several `call_agent` calls in one batch with `parallel = false` | T4a `TestRun_SequentialCallTimersStartPerCall` |

| Acceptance check (spec) | Task |
|---|---|
| R1 `internal/budget` table (six cases) | T1 |
| R1 approved `own budget` row | T2b |
| R1 tighten, more cases (own under unlimited parent; grandchild before first call) | T2b |
| R1 omitted never tightens; explicit larger never loosens | T2a |
| R1 whole tree at the root, explicit and TOML | T2a |
| R2 guard context of 10 s on blocking tests | every blocking test in T4a–T5d |
| R2 own timeout tightens | T4b |
| R2 per-call only at the direct parent | T4b |
| R2 no 120s nested default | T4a |
| R2 explicit larger never loosens; existing deadline tests unchanged | T4a; evidence in T4b |
| R2 top-level deadline reaches descendants, explicit and TOML | T4a |
| R2 retries within the deadline | T4b; existing `TestCallAgent_RetryWithinDeadline` |
| R2 deadline covers setup | T4c |
| R3 approved `TestExecuteCallAgent_DepthLimitReached` rewrite (fixture, not offered, Run level) | T3b |
| R3 tighten, with `(2)` | T3b |
| R3 omitted never tightens; explicit larger never loosens | T3a |
| R3 kept unchanged (`DepthLimitNoTools`, `TestIntegration_SubAgent_DepthLimit`, `own max_depth` row) | evidence in T3b; T2b fact map |
| R4 nested causes with byte-identical text | T5c |
| R4 approved observer and hook rows | T5d |
| R4 top-level `ceiling` and `cancelled`; `pkg/runner` errors unchanged; cmd unchanged | T5d, T5a; cmd evidence in T5a and T5d |
| R5 no new surface; `make apidiff` | T8 |
| R6 docs, CHANGELOG, anchors, `TAGS.md`, docs-lint | T7, T8 |
| R7 ledger and gates; written-first discrimination | every task's test-first step; T8 |
| R8 approved rewrite, tool-using run, `Options`, flag, `Plan`, order | T6 |

## Ordering and parallel work

1. **Characterization and independent lanes, in parallel:** T1, T2a, T3a, T4a, T5a and T6. Each touches its own files. T2a, T3a and T4a each add one new `internal/agentrun` test file. T5a touches `pkg/runner/run.go` and one new `pkg/runner` file. T6 touches `prepare.go`, `plan_test.go`, two existing `pkg/runner` test files and one new `cmd` file. No two of them edit the same file.
2. **The Nested Run setup chain, in sequence** (all edit `internal/agentrun/nested.go: runNested` and the `Parent` doc): T2b (after T1, T2a) → T3b (after T3a) → T4b (after T4a) → T4c → T5c (after T5a) → T5d. The spec allows S1, S2 and S3 in any order; this order is fixed so that lanes agree. T5c needs T4c, because its deadline rows need nested deadlines. T5c and T5d share `cause_test.go`.
3. **T7** runs after T2b, T3b, T4c, T5d and T6. It is the only writer of `CHANGELOG.md`, `docs/` and `TAGS.md`, and it is the last writer of `nested.go`.
4. **T8** runs last.

The build, `go test -race` on the touched packages and `golangci-lint` stay green after every task, and each task can be committed alone:
- Helpers land with their first caller (see the helper table), and no helper loses its last caller in this milestone. `Child` lands in T1 with its tests. `nestedMaxDepth` lands in T3b, `ceilingContext` in T4b and `endedCause` in T5c, each with its first production caller.
- The T4b deadline block at Step 13 is superseded in T4c by the dispatch-time start, in the same function. Depends on reads: none outside `runNested`.
- RED tests are written and observed failing inside their task, then made green in the same task, so no commit holds a failing test.

## Blockers

- **None open.** Each of the four approved rows has its fact map (T2b, T3b, T5d, T6). Analysis at `657bf35` found no other existing assertion that 004 changes:
  - The depth encoding keeps every `Parent` literal's meaning.
  - No other test asserts `CauseRuntime` for a context-ended failure (`internal/agentrun/loop_test.go:410` is a live-context stream error).
  - Every runner error text is unchanged under the T5a guard.
  - No existing test sets a sub-agent's own `timeout`, `budget.max_tokens` or `max_depth` except the rows traced in spec R7. Those are `internal/agentrun/nested_result_test.go:673`, `internal/agentrun/nested_result_test.go:681`, `internal/agentrun/nested_run_test.go:432`, `internal/agentrun/nested_run_test.go:454`.
- **Unresolved acceptance behaviour:** none; every probe has an unambiguous spec-expected result. Probe 3 is unreachable in any run, and D2 defines its text. **Unassigned caller updates:** none.
- **Stop rule:** if any task needs an assertion change beyond the four approved rows, the added rows and the listed comment-only edits, it becomes a blocker. Stop and report the site and reason.
