# Milestone 004: Sub-agents inherit Ceilings and may only tighten them

## Context & Constraints

### Scope

This spec covers milestone 004 of [the milestone record](054_agent_run_milestones.md) (`054_agent_run_milestones.md:464-473`). Its outcome, verbatim:

- Token, deadline, depth and cancellation behave as decided in t4:
  - child budget trackers charge their ancestors;
  - the deadline is the minimum of the three limits, with no nested 120s default;
  - depth is the min rule, and `call_agent` is not offered at 0;
  - an expired deadline gives `ceiling`, and an explicit cancel gives `cancelled` on the `Outcome`.
- Acceptance: new tests cover tightening and that omitted settings never tighten; the 004 rewrite is applied.

The approved-rewrite table holds four 004 rows (`054_agent_run_milestones.md:347`, `054_agent_run_milestones.md:353-355`). Jaron approved the last three on 2026-11-29 ("I agree with your recommendations"; parked items P5 and P3, `054_agent_run_milestones_parked.md:29-51`). The four rows:

- **Depth (row at `054_agent_run_milestones.md:347`).** `TestExecuteCallAgent_DepthLimitReached` (R3).
- **Own budget (row at `054_agent_run_milestones.md:353`, former B2).** The `own budget` row of `TestCallAgent_OwnCeilingsIgnored` becomes a tightening test (R1).
- **Top-level cancel cause (row at `054_agent_run_milestones.md:354`, former B1).** `TestToolObserverCancelDuringDecision` and `TestToolHookCancelDuringDecision` expect cause `cancelled` (R4).
- **Negative `MaxTokens` (row at `054_agent_run_milestones.md:355`, P3).** `TestRun_NegativeMaxTokensSingleShot`, and any test pinning a negative `MaxTokens`, expects a `ConfigError` (R8).

The depth row's wording: "The fixture is expressed as remaining depth 0. `call_agent` is not offered, and a forced call is rejected." Its milestone column reads "004 (text in 005)", so the rejection text stays today's text in 004. The record's citation points at line 213 of `internal/tool/tool_test.go`; milestone 003 moved the test, unchanged, to `internal/agentrun/call_agent_test.go:92-111`.

**Human checkpoint (settled).** If any other assertion that pins current behaviour would have to change, Factory stops the milestone and reports it instead of rewriting (`054_agent_run_milestones.md:338`). The two places where the milestone outcome itself forced such a change (former B1 and B2) are now approved rows.

**What 004 changes.** It changes the limits under which a Nested Run executes and the cause its `Outcome` reports. It does not change how the `call_agent` adapter projects that `Outcome` onto the tool result. The projection reads only `Text` and `Err.Error()` (`internal/agentrun/nested.go:114-118`). It has no cause text, so every parent-facing text format stays as it is today. A tighter limit can still end a run earlier than today, and the parent then sees today's text for that earlier ending.

**Order with 005.** Milestone 005 (Nested Outcome cause text) is planned to land after 004. 005 changes the projection: the cause line, per-cause advice, `Partial result:` and `IsError` for non-`ok` causes. 004 keeps today's projection text throughout. Where a 004 test asserts parent-facing text, it asserts today's text, and 005's approved rows update those expectations when 005 lands. For example, the `own budget` row's `IsError` and text "follow 005 once 005 lands" (`054_agent_run_milestones.md:353`). The 005 spec was written while 004 was parked. Its section "Overlap with the 004 spec" cites lines of this file that this revision moves, so the 005 spec needs a citation refresh when 004 lands.

**Out of scope.** Preserve today's behaviour at these boundaries:

- **005 (Nested Outcome cause text).** 004 keeps all of these unchanged:
  - No `(cause: …)` text, no per-cause advice, no `Partial result:`.
  - The `Error: sub-agent %q failed - %s. You may retry or proceed without this result.` wrapper (`internal/agentrun/nested.go:363`) is unchanged.
  - The `call_agent error: …` validation texts are unchanged, including `call_agent error: maximum sub-agent depth (N) reached` (`internal/agentrun/nested.go:90-97`).
  - The tool-resolve result and the partial-text-as-success result of a budget `ceiling` stay as they are.
  - The verbose `[sub-agent] "X" failed` line gains no cause.
  - §Failure Handling of `docs/design/sub-agent-pattern.md` (`docs/design/sub-agent-pattern.md:91-101`) is unchanged, including its `API timeout after 120s` example.
- **006 (Artifacts and memory at every depth).** Artifact routing, `AXE_ARTIFACT_DIR`, and nested memory warnings and saves keep today's rules. In particular, a nested run that ends in a budget `ceiling` after a response still saves memory, as today (`internal/agentrun/nested.go:331-345`).
- **P4** (nested setup-failure texts that expose absolute paths) is approved for 005, not 004 (`054_agent_run_milestones.md:357`). **P3** is now in scope (R8, D8); it supersedes 003's D-AG8 for 004 onward.
- Candidates 3 to 6 and the drift items under "Out of scope" in the milestone record (`054_agent_run_milestones.md:309-320`).

No `.mem/` corpus exists, so no project memory record needs updating. Where this document and the source disagree, the source wins.

### Codebase today (verified at HEAD `657bf35`)

HEAD `657bf35` changes only `docs/plans/` since `5a38798`, the 003 completion commit. 003's last code commit is `cef7b27`. "Today" means this tree.

**Inputs a Nested Run gets.** `Parent` (`internal/agentrun/nested.go:22-44`) is built once per batch of tool calls (`internal/agentrun/dispatch.go:76-89`) and carries:

- `Depth`, the calling run's depth, which is 0 for the top level;
- `MaxDepth`, the top-level run's effective max depth;
- `Timeout`, the top-level `sub_agents_config.timeout`;
- `BudgetTracker`, the one shared tracker.

**Depth today.**
- The top-level max depth is the agent's own `sub_agents_config.max_depth` when it is between 1 and 5, else 3 (`internal/agentrun/prepare.go:259-262`).
- The top level offers `call_agent` when `depth < maxDepth`, with depth 0 (`internal/agentrun/run.go:90-94`).
- A nested run offers it when `newDepth < opts.MaxDepth` (`internal/agentrun/nested.go:244-248`), and hands the same `maxDepth` down (`internal/agentrun/nested.go:301-302`).
- A forced call with `Depth >= MaxDepth` is rejected before any load with `call_agent error: maximum sub-agent depth (%d) reached`, where N is `MaxDepth` (`internal/agentrun/nested.go:90-97`). The argument, task and allow-list checks come first (`internal/agentrun/nested.go:56-88`).
- A sub-agent's own `max_depth` is ignored.
- TOML validation rejects a negative value and a value above 5 (`internal/agent/agent.go:170-175`). The record cites `internal/agent/agent.go:158` for the hard maximum; the check is now at `:173-174`.
- The verbose line `[sub-agent] Calling %q (depth %d)` prints the absolute depth (`internal/agentrun/nested.go:105`).

**Deadline today.**
- The top level resolves `Spec.Timeout`, then TOML `timeout`, then 120 (`internal/agentrun/prepare.go:246-253`). It sets the deadline before the provider opens and MCP connects (`internal/agentrun/run.go:40-41`, `internal/agentrun/run.go:96`).
- The top level passes its own `sub_agents_config.timeout` to its children (`internal/agentrun/run.go:231`).
- Every nested run passes the same `opts.Timeout` down (`internal/agentrun/nested.go:315`, `internal/agentrun/dispatch.go:80`), so the top-level value applies at every depth.
- A nested run's own deadline is `opts.Timeout` seconds when greater than 0, otherwise none. It is created after MCP connects (`internal/agentrun/nested.go:265-281`). The sub-agent's own `timeout` is ignored, and there is no 120s default in code.
- The docs nevertheless say `timeout = 120 # Per sub-agent timeout in seconds (default: 120)` (`docs/design/sub-agent-pattern.md:77`).
- Retry backoff waits on the context and returns `ctxCancelErr` when it ends (`internal/provider/retry.go:65-88`, `internal/provider/retry.go:100-111`).

**Budget today.**
- `BudgetTracker` is one mutex-guarded counter (`internal/budget/budget.go:7-11`). `Exceeded` is false when the maximum is 0 and otherwise `used >= max` (`internal/budget/budget.go:28-35`), so a negative maximum is exceeded from the start.
- The top level creates one tracker (`internal/agentrun/run.go:76`) from `Spec.MaxTokens` or else TOML (`internal/agentrun/prepare.go:255-258`) and hands it to every depth (`internal/agentrun/run.go:224`, `internal/agentrun/dispatch.go:84`, `internal/agentrun/nested.go:310`). A sub-agent's own `budget.max_tokens` is ignored.
- The turn loop checks the tracker before each LLM call and before tools execute (`internal/agentrun/loop.go:35-43`, `internal/agentrun/loop.go:94-98`). A nested run whose tracker is already exceeded before its first call fails with `budget exceeded before first LLM call` (`internal/agentrun/loop.go:37-39`). A later exceed stops the loop with `budgetExceeded`, and the nested `Outcome` has cause `ceiling` with no `Err`, so its text reaches the parent as success (`internal/agentrun/nested.go:347-353`).
- The top level sets cause `ceiling` when its tracker is exceeded (`internal/agentrun/run.go:268-272`), prints `budget exceeded: used X of Y tokens` (`internal/agentrun/run.go:251-253`), and reports the tracker's whole-tree `Used` in `Outcome.Budget` (`internal/agentrun/run.go:298-302`). Its token fields count only its own calls.
- TOML rejects a negative `budget.max_tokens` (`internal/agent/agent.go:218-219`). The `--max-tokens` flag is applied only when changed (`cmd/run.go:43`, `cmd/run.go:77`, `cmd/run.go:101-103`).

**Negative `MaxTokens` today (P3).**
- Nothing checks `Spec.MaxTokens` / `Options.MaxTokens` for a negative value. `prepare` copies it straight into the effective budget (`internal/agentrun/prepare.go:255-258`).
- A negative `Spec.MaxTurns` is already a config failure. The check is in `prepare`, after the agent loads and before any provider work: `Options.MaxTurns must be non-negative, got %d` (`internal/agentrun/prepare.go:105-107`). It is pinned by the `negative MaxTurns` row of the `Plan` failure table (`internal/agentrun/plan_test.go:50-55`).
- On a tool-using run, a negative budget is exceeded at turn 0. The loop breaks with no response, and `Run` then dereferences it, which panics (`054_agent_run_milestones_parked.md:29-37`).
- On the single-shot path, the run makes one request, writes the text and returns `BudgetExceededError`. 003 pinned that path (`pkg/runner/negative_max_tokens_test.go:15-47`).
- No `cmd` test passes a negative `--max-tokens`. The `cmd` budget tests use 100, 50000 or the omitted flag (`cmd/run_test.go:2372`, `cmd/run_test.go:2576`). `TestOptionsMapping_MaxTokens` covers nil and explicit 0 (`pkg/runner/options_mapping_test.go:169-178`).

**Causes today.**
- `CauseCancelled` exists but "is not produced yet" (`internal/agentrun/spec.go:65-66`).
- Every provider-call failure is `CauseRuntime` with `ProviderCall` (`internal/agentrun/loop.go:59-63`). That includes failures from an expired deadline or a cancelled context.
- The top-level hook path returns `tool hook: run canceled` as runtime (`internal/agentrun/dispatch.go:137`).

**Runner adapter today.**
- `runner.Run` treats every cause other than `ok` and `ceiling` as a failure (`pkg/runner/run.go:69-75`). `failureError` maps `ProviderCall` failures through `mapProviderError`, `config` to `ConfigError`, and everything else, `cancelled` included, to `RuntimeError` (`pkg/runner/run.go:292-300`). `TestFailureError_Causes` already has a `cancelled` row (`pkg/runner/failure_error_test.go:20`).
- A `ceiling` `Outcome` writes the output and then returns `BudgetExceededError` (`pkg/runner/run.go:93-96`).
- A top-level `--timeout 1` that expires during the provider call exits 3 (`cmd/run_integration_test.go:1009-1038`). A cancelled hook decision returns a `RuntimeError` that wraps `context.Canceled` (`pkg/runner/run_test.go:1538`, `pkg/runner/run_test.go:1706`).

**Concurrency today.**
- Parallel tool calls start one goroutine per call, with no cap (`internal/agentrun/dispatch.go:159-187`). Since 003 this holds at every depth.
- Verbose nested diagnostics write to the shared `Stderr` without a lock (for example `internal/agentrun/nested.go:105`).

### Settled decisions (milestone record; not re-evaluated)

**t4 Ceilings** (`054_agent_run_milestones.md:212-237`). The governing rule: a Nested Run inherits what its parent has left. Its own explicit settings may tighten that, never loosen it. Omitted settings never tighten.

- **Tokens.**
  - Each nested run gets a child budget tracker, and every token it uses is also charged to every ancestor.
  - The sub-agent's own `budget.max_tokens` caps its own subtree. If the parent has no budget, it applies to the subtree only.
  - Parallel siblings draw first come, first served, with nothing reserved.
  - Checks run before each LLM call and before tools execute. A single call may overshoot.
  - `internal/budget` grows parent and child trackers.
  - `--json` and `Result` report only the top-level run's own tokens, but the budget counts the whole tree.
- **Deadline.** A nested run's deadline is the earliest of:
  - the parent's remaining time;
  - the direct parent's `sub_agents_config.timeout`, applied per call when greater than 0;
  - the sub-agent's own `timeout`, when greater than 0.

  Grandchildren use their own parent's setting. Nested runs get no 120s default. Retries and backoff consume the deadline.
- **Depth.**
  - Remaining depth is min(parent remaining − 1, own `max_depth` if set), under the hard maximum of 5.
  - At 0 remaining, `call_agent` is not offered. A call made anyway is still rejected, as a defensive check.
  - An omitted `max_depth` inherits the parent's remaining depth instead of defaulting to 3.
- **Cancellation.** It is always inherited. An expired deadline gives cause `ceiling`. An explicit cancel gives `cancelled`.

**Other settled points:**
- **t3** (`054_agent_run_milestones.md:169-210`):
  - `Spec` holds Ceilings.
  - `Outcome` causes are `ok`, `ceiling`, `config`, `runtime` and `cancelled`.
  - `runner.Run` maps the cause and error back to the unchanged error types.
  - A *budget* `ceiling` writes the content first and then returns `BudgetExceededError` (exit 4).
  - `call_agent` reads only the text and the cause.
- **Standing decisions** (`054_agent_run_milestones.md:112-119`):
  - Every behaviour change is a documented bug fix, with a CHANGELOG entry and no opt-in key.
  - The module is internal: no new `pkg/runner` exports, and no exported Ceilings or outcome type.
- **Rejected** (`054_agent_run_milestones.md:303`): exported Ceilings or an exported outcome type in `pkg`. GLOSSARY says the Nested Outcome is a projection, not a type (`GLOSSARY.md:25`). The GLOSSARY Ceiling entry already states the t4 rule (`GLOSSARY.md:28-29`) and needs no change.
- **-ilities** (`054_agent_run_milestones.md:424-429`):
  - A Nested Run's retries never exceed its own deadline.
  - Concurrent `runner.Run` calls are race-free under `go test -race`.
- **Docs and CHANGELOG** (`054_agent_run_milestones.md:390-400`):
  - 004 updates the depth and timeout sections of `docs/design/sub-agent-pattern.md`.
  - The milestone has its own CHANGELOG entry under bug fixes.
- **Changes with no test today**, written first (`054_agent_run_milestones.md:362-366`): ceiling tightening; no 120s nested default; the per-call timeout applying only at the direct parent.
- **Gates** (`054_agent_run_milestones.md:384`): `go test -race ./...`, `golangci-lint run`, and `make apidiff` with no change to `pkg/runner`.
- **AGENTS.md:** each setting's resolution order is preserved. Explicit values are tested separately from omitted ones.

### Inputs carried from 003

The 003 record lists three follow-ups for 004 (`054_agent_run_003_checkpoint.md:300`). t4 decides how far 004 goes with each:

| Item | t4 says | 004 does |
|---|---|---|
| Nested parallel tool calls multiply concurrency at every depth: unbounded goroutines and concurrent provider requests. | Nothing. Ceilings cover tokens, time, depth and cancellation. | Not addressed. A cap would be new behaviour that needs its own key or default, which is a product decision outside t4. Depth tightening (R3) and deadlines (R2) bound the tree more tightly than today, never more loosely. Recorded as a remaining limitation (D7). |
| Siblings check the shared budget before adding tokens, so overshoot grows with depth. | "Parallel siblings draw first come, first served, with nothing reserved. … A single call may overshoot." | The overshoot is accepted as decided. 004 bounds it: no LLM call and no tool batch starts after a check has seen the run's own budget or any ancestor's spent (R1). Each run that is already past its check can still finish one call. Recorded as a remaining limitation (D7). |
| Concurrent verbose stderr writes race with a non-thread-safe `Options.Stderr`. | Nothing. | Not addressed. It predates 003 at the top level, and stderr is outside the contract (`COMPATIBILITY.md:37-41`). New 004 tests do not share an unsynchronized buffer between concurrent verbose runs (D7). |

### Decisions (Factory, 2026-11-29)

These settle what the record leaves open. D5 and D8 carry Jaron's 2026-11-29 approvals. D3 is a user-visible change: a sub-agent's MCP connect is now bounded by the per-call timeout. It is a defensible reading of t4's "applied per call" and gets its own CHANGELOG entry (R6). The others change no product promise.

- **D1 — Zero means omitted.** A sub-agent's `sub_agents_config.max_depth = 0`, `timeout = 0`, `budget.max_tokens = 0` and `sub_agents_config.timeout = 0` count as omitted and never tighten. TOML cannot tell 0 from unset, and validation already gives 0 these meanings (`internal/agent/agent.go:170-181`, `internal/agent/agent.go:218-219`). The top level keeps today's meanings: max depth 0 means 3, timeout 0 means 120, budget 0 means unlimited.
- **D2 — Depth-limit text until 005.** A forced `call_agent` call from a run with 0 remaining depth is rejected before any load, with today's wording `call_agent error: maximum sub-agent depth (N) reached` and `IsError` true. N is the calling run's depth below the top-level run.
  - Today the check fires only when the calling run's depth equals the top-level max depth, so N matches today's text in every case that is reachable today.
  - Tightening adds new reachable cases. For those, N is the depth at which the limit was reached.
  - The argument, task and allow-list checks still come first.
  - 005 owns the final wording.
- **D3 — When the nested deadline starts.** A nested run's deadline is fixed when its own `call_agent` call starts executing. That is not when the batch's `Parent` value is built (`internal/agentrun/dispatch.go:76-89`). With `parallel = false`, each call's timer starts when that call starts, after the previous call has returned. It bounds everything the nested run does after that, MCP connect included. Today the per-call timer starts only after MCP connects (`internal/agentrun/nested.go:265-281`). The top level already sets its deadline before the provider opens and MCP connects (`internal/agentrun/run.go:40`, `internal/agentrun/run.go:96`), and t4 calls the per-call timeout "applied per call". This is documented with the other deadline fixes.
- **D4 — How context end maps to a cause.** A run gets cause `ceiling` or `cancelled` only when a runtime failure occurs after its own context has ended. The list is exhaustive. It covers:
  - provider-call failures, retry and backoff included;
  - MCP setup failures at the connect step and at the list-tools step. The list-tools step is runtime today (`internal/agentrun/mcp.go:41-42`), so a list-tools failure after the context has ended becomes `ceiling` or `cancelled` too. The register step is `config` and keeps it;
  - the top-level hook cancellation.

  Any other runtime failure keeps `runtime`. The run's context error decides the cause: a passed deadline gives `ceiling`, and a cancel without a passed deadline gives `cancelled`.
  - `config` failures and the max-turns failure keep their causes.
  - A run that returns a final response keeps `ok`.
  - The `Failure`'s message and wrapped error stay exactly as today, so `Err.Error()`, the `call_agent` text and every runner error stay unchanged.
  - Budget `ceiling` is unchanged.
- **D5 — The top-level `Outcome` (approved, `054_agent_run_milestones.md:354`).** D4 applies to every `Outcome`, the top level included. `runner.Run` keeps returning today's error for a deadline or cancel, with the same type, message, wrapped error and exit code. Stdout and `--json` output are unchanged from today. A non-streamed run and a `--json` run write nothing. A streamed run may already have written partial text, as today, and no test asserts empty stdout on a streamed run. A top-level `--timeout` expiry still exits 3. A deadline `ceiling` must never reach the budget path that writes output and returns `BudgetExceededError` (exit 4). Only a budget `ceiling` takes that path.
- **D6 — Budget reporting.**
  - The top-level `Result`, `--json` token fields and the `Tokens:` verbose line keep counting the top-level run's own calls.
  - `Outcome.Budget`, `budget_used_tokens` and the `budget exceeded: used X of Y tokens` line keep reporting the root tracker, which now receives every descendant's tokens through the child trackers. That is the same number as today.
  - A Nested Run prints no `budget exceeded:` line, as today (`internal/agentrun/nested_run_test.go:236-248`).
  - A nested budget `ceiling` still projects as today: the text as a success result, memory saved, no error (005 and 006 own changes).
- **D7 — 003 limitations.** As in the table above. Concurrency stays uncapped, overshoot follows t4, and the stderr race stays recorded. The 004 tests that run nested calls in parallel use a non-verbose run or a writer safe for concurrent use.
- **D8 — P3: a negative `MaxTokens` is a config error (approved, `054_agent_run_milestones.md:355`).** This supersedes 003's D-AG8 and the earlier "P3 untouched" decision.
  - **Where.** The check sits next to the negative `MaxTurns` check and mirrors it. It runs after the agent loads, before credentials, artifacts, MCP or any request (`internal/agentrun/prepare.go:105-107`).
  - **Message.** The wording mirrors it too: `Options.MaxTokens must be non-negative, got N`, as a config failure with no wrapped error. The `--max-tokens` flag reaches the same check through `Options.MaxTokens`.
  - **Exit code.** `runner.Run` returns a `ConfigError`, and `axe run` exits 2.
  - **Dry run.** `Plan` shares `prepare`, so `--dry-run` with a negative value fails the same way, as a negative `MaxTurns` already does.
  - **Both negative.** When `MaxTurns` and `MaxTokens` are both negative, the `MaxTurns` check runs first, keeping today's step order, so its error is the one reported.
  - **Zero and omitted.** Explicit 0 stays unlimited, and nil or an omitted flag still uses TOML.
  - **No trackers.** After the check no budget can start negative: TOML already rejects one (`internal/agent/agent.go:218-219`). 004's parent/child trackers therefore never see a negative maximum.
- **D9 — Fixture translation and comments.** If the shape or meaning of the nested-run inputs changes, existing fixtures are translated to equivalent inputs with every assertion unchanged. Examples are `Parent{… Depth, MaxDepth, Timeout, BudgetTracker …}` literals in `internal/agentrun`, plus the one in the Bedrock parity test (`pkg/runner/bedrock_parity_test.go:140`).
  - Comment-only edits are allowed where 004 makes a test comment false. Examples are the doc comments of `TestCallAgent_OwnCeilingsIgnored` and `TestCallAgent_DeadlineFromTopLevel`, and the `Parent` field comments. Production comments that 004 makes false are updated too, including two in `internal/agentrun/spec.go`. The `CauseCeiling` comment says a run "stopped by its token budget" (`internal/agentrun/spec.go:59`); it now also covers an expired deadline. The `CauseCancelled` comment says it "is not produced yet" (`internal/agentrun/spec.go:65`); it is now produced. This follows 003's D-AG9 precedent.
  - Every translated or comment-edited test is listed in the assertion ledger (R7).
- **D10 — Docs scope.**
  - `docs/design/sub-agent-pattern.md` gets 004's depth and timeout changes: §Config (`docs/design/sub-agent-pattern.md:68-78`) and §Depth Limiting (`docs/design/sub-agent-pattern.md:80-85`).
  - `docs/src/configuration/token-budget.md` gains one sentence that a sub-agent's own `[budget]` caps its subtree under the parent's remaining budget (`docs/src/configuration/token-budget.md:3`). Otherwise the user docs would not mention the behaviour 004 adds.
  - The `# timeout = 120` sample under `[sub_agents_config]` in the scaffold template (`internal/agent/agent.go:447-451`) is a sample value, not a default claim, and stays.
  - §Failure Handling waits for 005.
- **D11 — Anchors.** The boundary where a Nested Run's Ceilings are derived from its parent and its own settings gets `// @anchor:agentrun:policy …` with a one-line purpose. The `agentrun` meaning in `TAGS.md:18` gains "Ceiling inheritance". If `internal/budget` gets an anchor of its own, it reuses an existing surface or is registered in `TAGS.md`.

### Blockers

None open. B1 and B2 below are resolved; Jaron approved both recommendations on 2026-11-29, and they are rows in the approved-rewrite table. They stay here for the record.

- **B1 — Top-level cancel cause (RESOLVED: approved, `054_agent_run_milestones.md:354`; now D5 and R4).** Should an explicit cancel of a top-level `agentrun.Run` report cause `cancelled`, and an expired top-level deadline report `ceiling`, rewriting two assertions from `CauseRuntime` to `CauseCancelled`? The assertions are `internal/agentrun/observer_test.go:508` (`TestToolObserverCancelDuringDecision`) and `internal/agentrun/hook_test.go:423` (`TestToolHookCancelDuringDecision`). Their `errors.Is(…, context.Canceled)` checks and the `tool hook: run canceled` message check stay.
  - **Recommendation: yes.**
    - The outcome says "on the `Outcome`" without limiting it to nested runs.
    - t3 implies a non-budget top-level `ceiling` exists ("A budget `ceiling` writes the content first").
    - 002 already maps `cancelled` to a runtime error; see the `cancelled` row (`pkg/runner/failure_error_test.go:20`).
    - Every runner error type, message and exit code stays the same (D5).
  - **Why the record does not answer it.** t4 is written for Nested Runs ("Cancellation. It is always inherited."). Both assertions were added in 002 to pin the top-level cause, and neither is in the approved table.
- **B2 — The `own budget` row (RESOLVED: approved, `054_agent_run_milestones.md:353`; now R1 acceptance and the R7 ledger).** Should the `own budget` row of `TestCallAgent_OwnCeilingsIgnored`, defined in its table (`internal/agentrun/nested_result_test.go:680-690`) and asserted in its loop (`internal/agentrun/nested_result_test.go:708`, `internal/agentrun/nested_result_test.go:711`), take the t4 result? Today it expects content `final` and 2 requests. Under t4 it gets content `reading`, 1 request and `IsError` false. The sub-agent's own `budget.max_tokens = 1` stops it before its tools run, and the budget-`ceiling` projection stays success text until 005.
  - **Recommendation: yes.** 003 added this row to pin "a sub-agent's own … budget [does] not apply", which is exactly the behaviour the 004 outcome changes. The row then serves as a tightening test.
  - **Why the record does not answer it.** The row postdates the t7 inventory, and the approved table holds only the depth rewrite for 004.
  - **Not affected.** The `own max_depth` row of the same test keeps its assertions: own 1 under parent remaining 3 gives remaining min(2, 1) = 1, so `call_agent` is still offered. Only its comment becomes false (D9).

No other existing assertion changes beyond the four approved rows; R7 lists the analysis.

## Requirements

"Remaining depth" of a run is how many further levels of Nested Runs it may start. The top-level run's remaining depth is its effective max depth (today's rule). "Remaining time" is the time left until the run's deadline. "Subtree" is a run and all its Nested Runs, at any depth.

### R1 — Tokens: child budgets charge their ancestors

- Every Nested Run gets its own budget, which is a child of its parent's budget.
  - Its limit is the sub-agent's own `budget.max_tokens` when greater than 0. Otherwise it has no limit of its own (D1).
  - Every token a run's provider calls report (input plus output) is counted by that run and by every ancestor, up to the top-level run.
- **Exhaustion.** A run's budget counts as spent when its own limit, or the limit of any ancestor, is met or exceeded, under today's per-budget rule (`internal/budget/budget.go:28-35`). Spending a child's own limit does not spend its parent's.
- **Checks.** The checks run where they run today, before each LLM call and before a turn's tools execute. A Nested Run whose budget is already spent before its first call fails with today's `budget exceeded before first LLM call`. A later exhaustion stops its loop with cause `ceiling`, and the text projects as today (D6).
- **Siblings.** Parallel siblings draw first come, first served, with nothing reserved. No call starts after a check has seen the budget spent.
- **Reporting.** The top-level budget reports the whole tree, and token fields stay per-run (D6).
- **Concurrency.** Concurrent charges are never lost, and `go test -race` is clean.
- **Acceptance.**
  - `internal/budget` tests are table-driven and cover:
    - a child limit stops the child and not the parent;
    - a parent limit stops every descendant;
    - a grandchild's tokens reach the root;
    - an unlimited parent with a limited child;
    - a limited parent with an unlimited child;
    - concurrent charges from many children total exactly at every level.
  - `agentrun` tests:
    - **Tighten, the approved row** (`054_agent_run_milestones.md:353`). The `own budget` row of `TestCallAgent_OwnCeilingsIgnored`, whose table row is at `internal/agentrun/nested_result_test.go:680-690` with assertions in its loop at `internal/agentrun/nested_result_test.go:708`, `internal/agentrun/nested_result_test.go:711`, becomes a tightening test.
      - The sub-agent's own `budget.max_tokens = 1` stops it after its first response and before its tools run.
      - Expected: content `reading`, 1 request, and `IsError` false under today's projection. The row previously expected `final` and 2 requests.
      - The test's doc comment and name may say "tighten" instead of "ignored" (D9).
    - **Tighten, more cases:** a sub-agent with its own `budget.max_tokens` under an unlimited parent stops at its own limit, and the parent ends `ok`. A child's own limit also stops a grandchild before that grandchild's first call. The setup is deterministic:
      - the child has `budget.max_tokens = 45` and `sub_agents_config.parallel = false`;
      - its first response delegates two grandchild calls in one batch (30 tokens);
      - the first grandchild's response (20 tokens) brings the child's subtree to 50;
      - the second grandchild therefore fails with `budget exceeded before first LLM call` and makes no request.

      A gate like the one in `TestRun_NestedBudgetSiblings` is an acceptable alternative.
    - **Omitted never tightens:** a sub-agent with no `[budget]` under a parent with budget B runs until the shared budget B is spent, not earlier.
    - **Explicit larger never loosens:** a sub-agent with an own limit larger than the parent's remaining budget still stops when the parent's budget is spent.
    - **Whole tree at the root:** a parent → child → grandchild run with a top-level budget reports `Outcome.Budget.Used` equal to the sum of all three runs' tokens. Its own token fields count only its own calls. Cover the top-level budget once from an explicit `Spec.MaxTokens` and once from TOML with `MaxTokens` nil (AGENTS.md explicit versus omitted).

### R2 — Deadline: the earliest of three limits

- A Nested Run's deadline is the earliest of:
  - the parent's remaining time;
  - its direct parent's `sub_agents_config.timeout` seconds, when greater than 0;
  - its own `timeout` seconds, when greater than 0.
- Each per-call and own value is measured from the moment the call is dispatched (D3).
- When neither the direct parent's per-call value nor its own value is greater than 0, the run has no deadline of its own. Only the parent's remaining time applies, and there is no 120s default.
- **Grandchildren.** A grandchild uses its own parent's `sub_agents_config.timeout`. The top-level value applies only to the top level's direct children. The top-level `--timeout` / `Spec.Timeout` / TOML `timeout` / 120 resolution is unchanged and reaches descendants only as remaining time.
- **Retries.** Retries and backoff consume the deadline. No retry attempt starts after a run's deadline.
- **Failure.** A Nested Run that fails because its deadline passed reports today's failure text (D4). Its `Outcome` cause is `ceiling` (R4).
- **Acceptance.** These tests observe the deadline through the context the provider receives, or through elapsed time against a blocking server. Each must finish in seconds.
  - Any test that uses a blocking server (`blockingAgentServer`, `internal/agentrun/nested_run_test.go:383-391`) runs under an outer guard context of 10 s. Without the fix, the "own timeout tightens" test has no deadline and the per-call test blocks for 100 s. With the guard, the RED run and later regressions fail fast with an elapsed-time failure instead of hanging.
  - **Own timeout tightens:** a sub-agent with `timeout = 1`, under a parent with no deadline and no per-call value, fails in under 5 s against a blocking server. Today it waits.
  - **Per-call only at the direct parent:** top level `sub_agents_config.timeout = 100`, child `sub_agents_config.timeout = 1`, blocking grandchild. The grandchild fails in under 5 s, and the child and the top level still finish `ok`. Today the grandchild gets the top-level 100 s.
  - **No 120s nested default:** with no parent deadline, no per-call value and no own `timeout`, the provider of the Nested Run sees a context without a deadline. With a parent deadline, it sees exactly the parent's deadline.
  - **Explicit larger never loosens:** own `timeout = 100` under a per-call value of 1, and own `timeout = 100` under a parent with 1 s remaining, both end within the smaller limit. The existing `TestCallAgent_DeadlineFromTopLevel` and `TestExecuteCallAgent_Timeout` must keep passing unchanged.
  - **Top-level deadline reaches descendants:** the deadline is set once from an explicit `Spec.Timeout` and once from TOML `timeout` with `Spec.Timeout` 0. Either way a grandchild with no limits of its own ends no later than the top-level deadline.
  - **Retries within deadline:** a sub-agent with `[retry]` backoff longer than its own `timeout` ends within the timeout. `TestCallAgent_RetryWithinDeadline` covers the per-call case and stays unchanged.
  - **Deadline covers setup (D3):** a Nested Run whose MCP server stalls during connect ends within its per-call value.

### R3 — Depth: the min rule, and no `call_agent` at 0

- A Nested Run's remaining depth is min(parent's remaining depth − 1, its own `sub_agents_config.max_depth` when greater than 0). An omitted or 0 value inherits parent remaining − 1 and never defaults to 3 (D1). The hard maximum of 5 holds, because validation is unchanged and the min only lowers values.
- **Offered.** A run is offered `call_agent` only when its agent has `sub_agents` and its remaining depth is greater than 0. Tool order is unchanged: `call_agent` first when offered.
- **Forced call.** A `call_agent` call from a run with 0 remaining depth is rejected before any load and before any provider request, with the D2 text and `IsError` true.
- **Unchanged.** The top-level effective max depth and `DryRunInfo.MaxDepth` are unchanged. So is the verbose `[sub-agent] Calling %q (depth %d)` line, which keeps the absolute depth.
- **Acceptance.**
  - **The approved rewrite** of `TestExecuteCallAgent_DepthLimitReached` (`internal/agentrun/call_agent_test.go:92-111`):
    - Its fixture is a parent with remaining depth 0 at depth 3. A forced call returns exactly `call_agent error: maximum sub-agent depth (3) reached` with `IsError` true.
    - The test also shows that a run with 0 remaining depth is not offered `call_agent`.
    - A Run-level case runs top level `max_depth = 1` with a child that has `sub_agents` and a built-in tool. The child's request lists no `call_agent`. A forced `call_agent` from the child yields `call_agent error: maximum sub-agent depth (1) reached`, and no grandchild request is made.
  - **Tighten:** top level `max_depth = 3` and child own `max_depth = 1`. The grandchild's request lists no `call_agent`; today it is offered. The grandchild has `sub_agents` and a built-in tool, so its request carries tools. A forced `call_agent` from the grandchild yields `call_agent error: maximum sub-agent depth (2) reached` (D2), and no great-grandchild request is made.
  - **Omitted never tightens:** top level `max_depth = 5` and every descendant without `max_depth`. A depth-4 run is still offered `call_agent`, and a depth-5 run is not.
  - **Explicit larger never loosens:** top level `max_depth = 2` and child own `max_depth = 5`. The grandchild is not offered `call_agent`.
  - Kept unchanged: `TestExecuteCallAgent_DepthLimitNoTools`, `TestIntegration_SubAgent_DepthLimit` (`cmd/run_integration_test.go:330`), and the `own max_depth` row of `TestCallAgent_OwnCeilingsIgnored`.

### R4 — Causes: `ceiling` for an expired deadline, `cancelled` for an explicit cancel

- **Nested Run `Outcome`s follow D4:**
  - a runtime failure after the run's context passed its deadline gives cause `ceiling`;
  - a runtime failure after an explicit cancel gives `cancelled`.
  - The `Failure` message and wrapped error are unchanged, so the `call_agent` text is byte-identical to today's text for the same failure. One example is `TestCallAgent_ZeroTimeoutUsesParentContext`'s `context deadline exceeded`. Another is the Bedrock parity `cancellation_after_request` row (`pkg/runner/bedrock_parity_test.go:861`).
- **Deadline wins.** A deadline that passes in an ancestor reaches the Nested Run as an expired deadline (`ceiling`), not as a cancel.
- **Top-level `Outcome` (approved, D5).**
  - An expired top-level deadline gives `ceiling` with the `Failure` kept, and an explicit cancel gives `cancelled`.
  - `runner.Run` returns exactly today's error for both. The `--timeout 1` case still exits 3 (`cmd/run_integration_test.go:1035`), and the cancelled hook case still returns a `RuntimeError` wrapping `context.Canceled`. Stdout and `--json` are unchanged from today. Non-streamed and `--json` runs write nothing. No test asserts empty stdout on a streamed run.
  - A budget `ceiling` still writes output and then returns `BudgetExceededError` (exit 4).
- **Acceptance.**
  - In-package tests assert the Nested Run's `Outcome` cause:
    - `ceiling` for own-timeout expiry, per-call expiry and inherited parent-deadline expiry;
    - `cancelled` for a parent context cancelled during the call and during retry backoff;
    - `runtime` for a provider error while the context is live;
    - `config` for a load failure under an already-expired context.
  - Each case also asserts that the `call_agent` text is byte-identical to today's.
  - The approved row (`054_agent_run_milestones.md:354`) is applied. `TestToolObserverCancelDuringDecision` and `TestToolHookCancelDuringDecision` expect `CauseCancelled` where they expected `CauseRuntime` (cause checks: `internal/agentrun/observer_test.go:508`, `internal/agentrun/hook_test.go:423`). Their `errors.Is(…, context.Canceled)` checks and the `tool hook: run canceled` message check are unchanged.
  - New top-level tests assert `ceiling` for a `Spec.Timeout` expiry and `cancelled` for a caller cancel. `pkg/runner` tests assert the unchanged error type, message, `errors.Is` chain and nil `Result` for both. The exit-code tests in `cmd` stay unchanged.

### R5 — Nothing loosens, and nothing else changes

- **No limit is looser than today for any tree.** Depth, deadline and budget can only end a Nested Run at the same point or earlier than today.
- **Unchanged by 004:**
  - `call_agent` text formats, `IsError`, the check order, and the verbose `[sub-agent]` lines (005);
  - artifact routing and memory (006);
  - top-level resolution of timeout, max depth and turns, and of max tokens except the negative-value rejection (R8);
  - `Plan` / dry-run output;
  - exit codes, stdout and `--json`, except that a negative `MaxTokens` now fails with exit 2 before any request (R8).
- **No new surface.** There is no new `pkg/runner` export, TOML key, CLI flag or `Options` field, and Ceilings stay internal. `make apidiff` reports no change.

### R6 — Docs, CHANGELOG and anchors

- **`docs/design/sub-agent-pattern.md`** §Config and §Depth Limiting state the t4 rules:
  - `sub_agents_config.timeout` applies to each of this agent's direct sub-agents per call, with no default; 0 or omitted means no per-call limit;
  - a sub-agent's own `timeout`, `max_depth` and `budget.max_tokens` can only tighten what its parent has left;
  - the default max depth of 3 applies to the top-level agent, and a sub-agent without `max_depth` inherits the remaining depth;
  - at 0 remaining depth `call_agent` is not offered.

  The false "(default: 120)" claim at `docs/design/sub-agent-pattern.md:77` goes. §Failure Handling is unchanged.
- **`docs/src/configuration/token-budget.md`** gets the D10 sentence.
- **`CHANGELOG.md`** gets entries under `## [Unreleased]` / `### Fixed` (`CHANGELOG.md:17`), one per user-visible fix:
  - a sub-agent's own `budget.max_tokens` now caps its subtree, and its tokens still count toward every ancestor's budget;
  - a sub-agent's own `timeout` now bounds its run;
  - each agent's `sub_agents_config.timeout` now applies to its own direct sub-agents, which previously got the top-level value at every depth;
  - the per-call timeout now covers the sub-agent's setup, MCP connect included (D3);
  - a sub-agent's own `max_depth` now limits nesting below it;
  - a negative `--max-tokens` or `Options.MaxTokens` is now rejected as a configuration error (exit 2) before any request. Previously a tool-using run panicked, and a single-shot run made a request and reported the budget exceeded (R8).
- **Anchors and `TAGS.md`** per D11.
- **Acceptance.** `~/.agents/scripts/docs-lint` (not on `PATH`) on the changed docs reports no findings, and `TAGS.md` lists every anchor surface used.

### R7 — Assertion ledger and gates

- **Ledger.** Every existing test that pins nested limits is accounted for:
  - **Changed (all approved; `054_agent_run_milestones.md:347`, `054_agent_run_milestones.md:353-355`):**
    - `TestExecuteCallAgent_DepthLimitReached`: the depth rewrite (R3).
    - `TestCallAgent_OwnCeilingsIgnored`, `own budget` row: content `reading`, 1 request, `IsError` false (R1).
    - `TestToolObserverCancelDuringDecision` and `TestToolHookCancelDuringDecision`: the cause check expects `CauseCancelled` (R4).
    - `TestRun_NegativeMaxTokensSingleShot`: expects the `ConfigError` (R8).
  - **Added rows (no assertion change):** the `-1` row of `TestOptionsMapping_MaxTokens` and the `negative MaxTokens` row of the `Plan` failure table (R8).
  - **Passing unchanged.** Traced against t4:
    - `TestCallAgent_OwnCeilingsIgnored` `own max_depth` row: min(2, 1) = 1, still offered.
    - `TestCallAgent_DeadlineFromTopLevel`: the per-call 1 s is the direct parent's value in row 1. In row 2 the child's 1 s remaining bounds the grandchild.
    - `TestCallAgent_ZeroTimeoutUsesParentContext`.
    - `TestCallAgent_RetryWithinDeadline`.
    - `TestExecuteCallAgent_Timeout`.
    - `TestRun_NestedBudgetSiblings`: B's budget sees the root spent before its first call.
    - `TestCallAgent_BudgetBeforeFirstCall`.
    - `TestCallAgent_BudgetAfterResponse`: all three rows; the limits sit on the parent.
    - `TestRun_NestedPrintsNoTopLevelDiagnostics`: the root still totals 50 of 45.
    - `TestExecuteCallAgent_DepthLimitNoTools`.
    - `TestIntegration_SubAgent_DepthLimit`.
    - `TestIntegration_Timeout_ContextDeadlineExceeded`.
    - The `pkg/runner` cancel tests (`pkg/runner/run_test.go:1538`, `pkg/runner/run_test.go:1706`).
    - `TestBedrock_AWSRunParity`.
  - **Fixture translations and comment-only edits** (D9) are listed by file and test.
- If implementation shows any further assertion must change, Factory stops and reports it (human checkpoint).
- **Gates.** `go test -race ./...`, `golangci-lint run`, `make apidiff` (no `pkg/runner` change), and the `Makefile` checks named in CONTRIBUTING. New tests are written first and fail against `657bf35` where they discriminate. The tighten tests, the R2 per-call test, the R4 cause tests and the R8 negative-value tests discriminate. The omitted and never-loosen tests are guards and may pass at `657bf35`.

### R8 — A negative `MaxTokens` is a config error (P3)

- `Spec.MaxTokens` / `Options.MaxTokens` / `--max-tokens` below 0 fail before any provider request, credential lookup, artifact directory or MCP connection (D8):
  - the `Outcome` has cause `config` and the message `Options.MaxTokens must be non-negative, got N`;
  - `runner.Run` returns a `ConfigError` with a nil `Result` and writes nothing to stdout;
  - `axe run` exits 2.
- **Dry run.** A dry run with a negative value fails the same way.
- **Unchanged.** nil (omitted flag) uses TOML `budget.max_tokens`. Explicit 0 is unlimited and overrides TOML. Positive values are unchanged.
- **Acceptance.** Explicit negative, explicit 0 and omitted are tested separately (AGENTS.md):
  - **The approved rewrite** (`054_agent_run_milestones.md:355`): `TestRun_NegativeMaxTokensSingleShot` (`pkg/runner/negative_max_tokens_test.go:15-47`) expects a `ConfigError` with that message, 0 requests, empty stdout and no `budget exceeded:` stderr line. It no longer expects one request, the text on stdout and a `BudgetExceededError`. The test name and doc comment follow the new behaviour.
  - **Tool-using run:** a negative `Options.MaxTokens` on an agent with tools returns the same `ConfigError` with 0 requests and no panic.
  - **`Options` path:** `TestOptionsMapping_MaxTokens` gains a `-1` row expecting the `ConfigError`. Its nil and explicit-zero rows are unchanged.
  - **Flag path:** `axe run <agent> --max-tokens -1` exits 2 with 0 requests. `--max-tokens 0` with TOML `budget.max_tokens = 5` is unlimited. The omitted flag still uses TOML: `TestRun_BudgetTomlUsedWhenFlagZero` is unchanged.
  - **`agentrun` / `Plan`:** the `Plan` failure table gains a `negative MaxTokens` row next to `negative MaxTurns` (`internal/agentrun/plan_test.go:50-55`).
  - **Order:** an unknown agent still reports its load failure first, as with `MaxTurns`.

### Edge cases

| Case | Required behaviour |
|---|---|
| Parent remaining time is shorter than the per-call value or own `timeout` | The parent's remaining time wins (R2). |
| Deadline already passed when the call is dispatched | The run proceeds until its first context-bound step fails. Its cause is `ceiling` and its text is today's text for that failure (D4). |
| Deadline passes during a tool call inside the Nested Run | The tool returns as today, and the next provider call fails. Cause `ceiling`. |
| Explicit cancel during retry backoff | Backoff ends at once with cause `cancelled` and today's text (R4). |
| A sibling spends the shared budget while another sibling runs | The other sibling stops at its next check. It may finish one call already past its check (t4 overshoot). |
| Child's own budget spent, parent budget not | The child ends `ceiling` and projects as success text. The parent continues and its cause is unaffected. |
| Parent has no budget; child has one | The child's budget caps its subtree only (R1). |
| `budget.max_tokens = 0`, `timeout = 0`, `max_depth = 0` on a sub-agent | Omitted. Never tightens (D1). |
| Own `max_depth` larger than parent remaining − 1 | min applies. Never loosens. |
| Forced `call_agent` at 0 remaining depth | Rejected before load with the D2 text. No provider request. |
| A model calls `call_agent` while the request offered no tools | Unchanged: the reply counts as done (`internal/agentrun/loop.go:89-92`). |
| Negative `--max-tokens` / `Options.MaxTokens` | `ConfigError`, exit 2, before any request; the same in a dry run (R8). |
| `--max-tokens 0` explicit | Unlimited, overriding TOML (unchanged). |
| `Parent.BudgetTracker` nil at the nested entry | No ancestor limit. The sub-agent's own `[budget]` still caps its subtree. |
| Parallel nested runs at every depth | Race-free, with totals exact (R1). Concurrency stays uncapped (D7). |
| Verbose with nil `Stderr` | Prints nothing, as today. |
| Several `call_agent` calls in one batch with `parallel = false` | Each call's per-call and own timers start when that call starts, not when the batch's `Parent` is built (D3). |

### Vertical slices and parallel work

Each slice is test-first (tdd skill). Fixtures use scripted fakes through the `Construct` seam or `testutil` mock servers.

1. **S1 — Budget hierarchy (R1).**
   - Enabling work: parent/child trackers in `internal/budget`. It enables the S1 wiring, because a Nested Run needs a budget that charges ancestors and sees their exhaustion.
   - Then the nested wiring, the B2 row, and the R1 `agentrun` tests.
2. **S2 — Depth (R3).** The min rule, not offered at 0, the forced-call text (D2), and the approved rewrite.
3. **S3 — Deadline (R2).** The three-way minimum, the direct-parent per-call value, the own `timeout`, no 120s default, and dispatch-time start (D3).
4. **S4 — Causes (R4).** Context-end classification for nested runs, then the top-level part and the runner mapping (D5).
5. **S6 — Negative `MaxTokens` (R8).** Independent of S1–S4.
6. **S5 — Docs, CHANGELOG, anchors, ledger (R6, R7).**

**Parallelism.**
- The `internal/budget` enabling work of S1 is independent of S2 and S3 and can run in parallel with them.
- The nested-run wiring of S1, S2 and S3 edits the same Nested Run setup and `Parent` construction, so those edits run one after another. Any order works.
- S4 needs S3, because its deadline cases need nested deadlines.
- S6 can run in parallel with any slice. It touches `prepare`, `pkg/runner` tests and `cmd` tests, not the Nested Run setup.
- S5 runs last. Its docs text can be drafted in parallel once R2 and R3 are settled.
