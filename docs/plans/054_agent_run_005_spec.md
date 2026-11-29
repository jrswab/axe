# Milestone 005: `call_agent` results report the Nested Outcome cause

## Context & Constraints

### Scope

This spec covers milestone 005 of [the milestone record](054_agent_run_milestones.md) (`054_agent_run_milestones.md:468-476`). Its outcome, verbatim:

- The failure line, the advice for each cause, `Partial result:` on a `ceiling`, and `IsError` follow t5.
- Every failure maps to a cause by error type.
- The verbose failure line gains the cause.
- §Failure Handling in `docs/design/sub-agent-pattern.md` is rewritten to match.
- Exit codes are unchanged.
- Acceptance: the approved 005 rewrites are applied.

005 needs only 003, which is complete. Milestone 004 (Ceilings) is parked on P5 (`054_agent_run_milestones_parked.md:41-51`). 005 therefore stands on today's limits:

- 005 maps every Nested Run failure to a cause and projects it onto the `call_agent` result.
- 005 implements no Ceiling inheritance: no child budgets, no deadline minimum, no own `timeout`, no min rule for depth.
- 005 does not change any top-level `Outcome` cause.

**Human checkpoint (settled).** If any other assertion that pins current behaviour would have to change, Factory stops the milestone and reports it instead of rewriting (`054_agent_run_milestones.md:338`). Blocker B1 lists every assertion of that kind that the 005 outcome forces.

**Out of scope.** Preserve today's behaviour at these boundaries:

- **004 (Ceilings).** Budget sharing, the per-call timeout, depth limits and when each is checked keep today's rules. One limit is not 004: a limit that *already* ends a Nested Run today now reports cause `ceiling` (R5). See "Overlap with the 004 spec" below.
- **006 (Artifacts and memory).** A Nested Run that ends in a budget `ceiling` after a response still saves memory, as today (`internal/agentrun/nested.go:331-345`). Memory warnings stay `--verbose`-only (`internal/agentrun/nested.go:182-209`). Artifact routing is unchanged.
- **The top-level `Outcome`.** Causes and runner errors stay as they are (D6). Top-level cancel and deadline causes belong to 004 B1.
- **Parked P4** (a missing sub-agent skill shows an absolute path, `054_agent_run_milestones_parked.md:31-39`). 005 is the milestone P4 suggests, but P4 is not decided. Every failure detail, the skill path included, keeps today's text (D8).
- **Parked P3** (negative `--max-tokens` panic) stays parked.
- Candidates 3 to 6 and the drift items under "Out of scope" in the record (`054_agent_run_milestones.md:309-320`).

No `.mem/` corpus exists, so no project memory record needs updating. Where this document and the source disagree, the source wins.

### Codebase today (verified at HEAD `71f75f4`)

HEAD `71f75f4` adds only plan files on top of `cef7b27`, which is 003's last code commit. "Today" means this tree.

**The projection.** `CallAgent` (`internal/agentrun/nested.go:51-127`) is the `call_agent` adapter. It carries `@anchor:agentrun:integration` (`internal/agentrun/nested.go:50`). Tool dispatch reaches it (`internal/agentrun/dispatch.go:146-147`) with a `Parent` built per tool batch (`internal/agentrun/dispatch.go:76-89`).

- **Argument and depth checks** return bare texts with `IsError` true. They run before the `Calling` verbose line and print no failure line (`internal/agentrun/nested.go:56-97`):
  - `call_agent error: "agent" argument is required`;
  - `call_agent error: "task" argument is required`;
  - `call_agent error: agent %q is not in this agent's sub_agents list`;
  - `call_agent error: maximum sub-agent depth (%d) reached`, where N is `Parent.MaxDepth`.
- **Wrapped failures.** A failed `Outcome` goes through `nestedErrorResult` (`internal/agentrun/nested.go:116-118`, `internal/agentrun/nested.go:357-366`): `Error: sub-agent %q failed - %s. You may retry or proceed without this result.` with `IsError` true, whatever the cause. The comment at `internal/agentrun/nested.go:114-115` says the cause text waits for 005.
- **Tool-resolve failure** returns a bare `failed to resolve tools for agent %q: …` with no wrapper (`internal/agentrun/nested.go:251-263`). It is defensive: TOML validation already rejects unknown tools (`internal/agent/agent_test.go:941`). No test reaches it.
- **Success** returns the text with `IsError` false and prints `[sub-agent] %q completed in …` under verbose (`internal/agentrun/nested.go:119-126`).

**Causes a Nested Run sets today.** Each failure gets its cause where it is created, from the error's kind, never from its text:

| Failure | Where | Cause today |
|---|---|---|
| Agent load | `internal/agentrun/nested.go:145-148` | `config` |
| Malformed model | `internal/agentrun/nested.go:152-154` | `config` |
| Workdir, files, skill | `internal/agentrun/nested.go:159-177` | `config` |
| Config dir lookup | `internal/agentrun/nested.go:169-172` | `runtime` |
| `provider.Open`: `*provider.SetupConstructError` (unknown provider, constructor failure) | `internal/agentrun/nested.go:225-229` | `runtime` |
| `provider.Open`: any other error (missing key or region) | `internal/agentrun/nested.go:230` | `config` |
| MCP connect: classified by type, then a text fallback | `internal/agentrun/mcp.go:115-132` | `config` or `runtime` |
| MCP list | `internal/agentrun/mcp.go:40-41` | `runtime` |
| MCP register (tool collision) | `internal/agentrun/mcp.go:42-43` | `config` |
| Budget spent before the first call | `internal/agentrun/loop.go:36-39` | `ceiling`, with `Failure` |
| Provider call (any category, retry and backoff included) | `internal/agentrun/loop.go:59-62` | `runtime`, `ProviderCall` |
| Max turns | `internal/agentrun/loop.go:147-148` | `runtime` |
| Budget spent after a response, before tools or a later turn | `internal/agentrun/loop.go:40-41`, `internal/agentrun/loop.go:94-96`, `internal/agentrun/nested.go:349-353` | `ceiling`, no `Failure`; the text reaches the parent as success |

- A reply with no tool calls ends the loop before the second budget check (`internal/agentrun/loop.go:90`). So a Nested Run whose *final* reply pushes the shared budget over ends with `CauseOK` (`internal/agentrun/nested.go:349-353`).
- A deadline that passes, or a cancel, surfaces as a provider-call failure with cause `runtime`. Retry returns the plain context error once the context has ended (`internal/provider/retry.go:65-88`). `CauseCancelled` "is not produced yet" (`internal/agentrun/spec.go:65-66`). `CauseCeiling` is documented as "stopped by its token budget" (`internal/agentrun/spec.go:59`). `Failure` is documented for config, runtime and cancelled (`internal/agentrun/spec.go:69-78`).
- The nested context: MCP connect runs under the incoming `ctx` (`internal/agentrun/nested.go:265`). The turn loop runs under `callCtx`, which adds `Parent.Timeout` when it is greater than 0 (`internal/agentrun/nested.go:273-281`, `internal/agentrun/nested.go:320`).
- MCP classification checks `envinterp.ErrUnsetEnv` and `*mcpclient.UnsupportedTransportError` first, then falls back to a text match (`internal/agentrun/mcp.go:121-128`). 003 decision D-AG7 kept that fallback so no exit code changes (`054_agent_run_003_checkpoint.md:58`). `TestClassifyConnectError` pins the fallback rows (`internal/agentrun/mcp_classify_test.go:18-24`).

**Verbose failure line today (D-AG10).** A failure from the turn loop prints `[sub-agent] %q failed: %s` twice: once inside the nested run (`internal/agentrun/nested.go:321-326`) and once in the projection helper (`internal/agentrun/nested.go:357-360`). Every other wrapped failure prints it once. 003 kept the duplicate "until 005" (`054_agent_run_003_spec.md:178`).

**Who sees the result.**
- The parent LLM reads the tool result.
- `runner.Result.ToolCallDetails` copies `Output` and `IsError` (`pkg/runner/run.go:264`, `pkg/runner/result.go:10`), and so does `--json` `tool_call_details[].is_error` (`pkg/runner/result.go:107`).
- `Result.Messages` carries tool results (`pkg/runner/messages.go:124`), and `ToolEvent.IsError` reaches the observer (`pkg/runner/run.go:197`).
- A `call_agent` result never changes the parent's exit code. `mapRunnerError` reads only the top-level error (`cmd/run.go:223-239`).

**Runner mapping of top-level causes.** `runner.Run` treats `ok` and `ceiling` as success with output (`pkg/runner/run.go:69`). A top-level `ceiling` writes output and then returns `BudgetExceededError`, exit 4 (`pkg/runner/run.go:94-96`). So a top-level deadline must never become `ceiling` without 004's D5 work. 005 leaves the top level alone (D6).

**Docs today.**
- §Failure Handling still shows `failed — API timeout after 120s. You may retry or proceed without this result.` (`docs/design/sub-agent-pattern.md:91-101`).
- `docs/src/configuration/token-budget.md:21-23` describes only the top-level budget.
- `TAGS.md:18` already names "the Nested Outcome projection" in the `agentrun` surface.
- `GLOSSARY.md:24-26` defines the Nested Outcome as text plus a closed cause, and `GLOSSARY.md:28-30` defines Ceiling. Neither needs a change.

### Settled decisions (milestone record; not re-evaluated)

**t5 Nested Outcome projection** (`054_agent_run_milestones.md:239-276`):

- `ok`: the sub-agent's text unchanged, with `IsError` false.
- Every other cause: `IsError` true and the line `Error: sub-agent "X" failed (cause: <cause>) - <detail>. <advice>`.
- Advice: `runtime` → `You may retry or proceed without this result.`; `config` and `ceiling` → `Retrying will not succeed; proceed without this result.`; `cancelled` → `The run was cancelled.`
- On a `ceiling`, any partial text follows the error line as `Partial result:\n<text>`.
- Bad call arguments use the same line with cause `config`, which supersedes the `call_agent error:` wording. The tool-resolve path goes through the same projection.
- Mapping by error type:
  - `config`: missing argument, agent not in `sub_agents`, load or validation error, malformed model, missing key or region, unresolvable tool, MCP config error.
  - `runtime`: unknown provider, construction failure, MCP connection failure, any provider error category, max turns, other failures.
  - `ceiling`: budget exhausted (own or an ancestor's), deadline passed, depth limit.
  - `cancelled`: explicit cancel.
- Exit codes are unaffected. The verbose stderr line `[sub-agent] "X" failed` gains the cause. How `"X"` renders for an empty agent name is left to the implementer (settled by D2).

**Other settled points:**
- **t3** (`054_agent_run_milestones.md:169-210`). Outcome causes are `ok`, `ceiling`, `config`, `runtime` and `cancelled`, and `call_agent` reads only the text and the cause. 003's D2 extends this to the failure's detail text (`054_agent_run_003_spec.md:173`).
- **t4** (`054_agent_run_milestones.md:237`). An expired deadline gives `ceiling`, and an explicit cancel gives `cancelled`.
- **Standing decisions** (`054_agent_run_milestones.md:112-119`):
  - Every behaviour change is a documented bug fix with a CHANGELOG entry and no opt-in key.
  - There are no new `pkg/runner` exports and no exported outcome type.
- **Rejected** (`054_agent_run_milestones.md:307`): saving partial results to memory on `ceiling` *as a rule*. 006 owns the memory change. 005 neither adds nor stops a save (see Out of scope).
- **Docs** (`054_agent_run_milestones.md:391-394`): 005 rewrites §Failure Handling and has its own CHANGELOG entry under bug fixes.
- **Changes with no test today** (`054_agent_run_milestones.md:356-364`): budget exhaustion producing `ceiling` with `Partial result:`, and the cause on the verbose failure line. 003 later added characterization tests that pin the *old* behaviour of both (B1).
- **Gates** (`054_agent_run_milestones.md:378`): `go test -race ./...`, `golangci-lint run`, and `make apidiff` with no change to `pkg/runner`.
- **COMPATIBILITY.** `--json` fields keep their names, types and meaning (`COMPATIBILITY.md:22-25`). Default behaviour changes only through documented bug fixes (`COMPATIBILITY.md:27-29`). Exit codes are unchanged (`COMPATIBILITY.md:12-15`). Stderr is outside the contract (`COMPATIBILITY.md:37-41`).

### Approved 005 rewrites (`054_agent_run_milestones.md:347-350`)

The record cites pre-003 locations. 003 moved the tests unchanged, and the parity lines moved by three.

| Record site | Test today | Approved change |
|---|---|---|
| `internal/tool/tool_test.go` lines 147, 171 and 192 | `TestExecuteCallAgent_EmptyAgentName` (`internal/agentrun/call_agent_test.go:26-48`), `TestExecuteCallAgent_EmptyTask` (`internal/agentrun/call_agent_test.go:50-69`) and `TestExecuteCallAgent_AgentNotAllowed` (`internal/agentrun/call_agent_test.go:71-90`), each asserted at its `want` line (`internal/agentrun/call_agent_test.go:41`, `internal/agentrun/call_agent_test.go:65`, `internal/agentrun/call_agent_test.go:86`) | The cause-`config` line with the config advice (R3). |
| `internal/tool/tool_test.go` line 213 (marked "004 (text in 005)") | `TestExecuteCallAgent_DepthLimitReached` (`internal/agentrun/call_agent_test.go:92-111`), asserted at `internal/agentrun/call_agent_test.go:107` | 005 changes the expected text only (D5). |
| `pkg/runner/bedrock_parity_test.go:929` | the nested failure rows of `bedrockParityFailure`, asserted at `pkg/runner/bedrock_parity_test.go:932` | Today's exact text gains `(cause: runtime)`. |
| `pkg/runner/bedrock_parity_test.go:858,929` | `nested/cancellation_after_request`, row `pkg/runner/bedrock_parity_test.go:861`, asserted at `pkg/runner/bedrock_parity_test.go:932` | `(cause: cancelled) - context canceled. The run was cancelled.` 001's approved P1 text (no `timeout:` prefix, `054_agent_run_milestones.md:343`) is today's detail. |

### Decisions (Factory, 2026-11-29)

These settle what the record leaves open.

- **D1 — Line layout.** Every non-`ok` result is exactly `Error: sub-agent <name> failed (cause: <cause>) - <detail>. <advice>`, where:
  - `<name>` is the `agent` argument rendered as a Go quoted string, as today;
  - `<detail>` is the failure's text (R2 table);
  - `<advice>` is the t5 advice for the cause.

  On a `ceiling` with partial text, the content is that line, a newline, `Partial result:`, a newline, then the partial text verbatim. Partial text that is empty or only whitespace adds nothing. No trailing newline is added. Partial text appears only for `ceiling`.
- **D2 — Empty agent name.** An empty `agent` argument renders as `""`. That is the quoted-string rendering of the empty name, with no placeholder and no special case. Example: `Error: sub-agent "" failed (cause: config) - "agent" argument is required. Retrying will not succeed; proceed without this result.`
- **D3 — Details keep today's wording.** Each detail is the text that follows `call_agent error: ` or `failed - ` today. Only new situations get new detail text:
  - `budget exceeded` when the budget stops a run after a response;
  - none for the tool-resolve path, whose text stays the same inside the line.

  So the D4 `Partial result:` case is the only new detail. `budget exceeded` carries no numbers, because the shared tracker's totals depend on sibling timing, and 004 will add per-run budgets.
- **D4 — What partial text is.** Partial text is the text of the last response the Nested Run received before it stopped. Examples are the `reading` reply a budget stops before its tools run, or a reply received before a later turn's deadline passed. A ceiling with no response (budget before the first call, depth limit, or a deadline during the first call) has no partial text.
- **D5 — Depth-limit row: text only, today's fixture.** The approved row moves the fixture to "remaining depth 0" in 004 and the text in 005. 005 rewrites only the expected text of `TestExecuteCallAgent_DepthLimitReached`, with its fixture `Depth: 3, MaxDepth: 3` unchanged (`internal/agentrun/call_agent_test.go:97-101`). The new text is `Error: sub-agent "helper" failed (cause: ceiling) - maximum sub-agent depth (3) reached. Retrying will not succeed; proceed without this result.` N stays `Parent.MaxDepth`, as today. 004 D2 makes N the depth reached, which equals today's N in every case reachable before 004. The rejection still happens before any load, after the argument and allow-list checks. That stays inside the approved row, so it is not a blocker.
- **D6 — Context end maps to a cause for Nested Runs only.** A Nested Run gets `ceiling` or `cancelled` when a runtime failure happens after the context that bounded the failing step has ended. Today those failures are provider calls (retry and backoff included), MCP connect and MCP list.
  - The cause comes from the typed context error: `context.DeadlineExceeded` gives `ceiling`, and `context.Canceled` gives `cancelled`.
  - A runtime failure while that context is live keeps `runtime`, even when the error itself says "timeout". One example is a provider HTTP client timeout, which retrying could fix.
  - `config` failures and the max-turns failure keep their causes under an ended context.
  - The detail keeps today's error text.

  This is 004's D4 rule restricted to Nested Runs (`054_agent_run_004_spec.md:151-155`). Top-level `Outcome` causes stay as they are. That keeps `pkg/runner/run.go:69-96` from treating a top-level deadline as a budget `ceiling`. It also leaves both 004 B1 assertions alone (`internal/agentrun/observer_test.go:508`, `internal/agentrun/hook_test.go:423`).
- **D7 — A final reply that overshoots the budget stays `ok`.** A Nested Run whose last reply has no tool calls ends `ok` even if that reply's tokens spend the shared budget. This is today's cause (`internal/agentrun/nested.go:349-353`). The text is a complete answer, not a partial one, and the parent's own next budget check stops the parent. `ceiling` applies when the budget *stopped* the run: before the first call, before tools, or before a later turn. These assertions are therefore unchanged:
  - the `final response pushes the budget over` row of `TestCallAgent_BudgetAfterResponse`;
  - sibling A in `TestRun_NestedBudgetSiblings`;
  - `TestRun_NestedPrintsNoTopLevelDiagnostics`.
- **D8 — P4 untouched.** The skill-not-found detail keeps its absolute path. Every setup detail keeps today's text inside the new line.
- **D9 — Classification by type.** Every cause is chosen from the kind of failure where it is created, never by reading message text. The kinds are: the check that failed, the `provider.Open` error type, the MCP setup step and its typed checks, the loop's budget and turn states, and the typed context error (D6). The one exception is the D-AG7 MCP text fallback, which stays. It applies only to connect errors that carry no type. Removing it could change a top-level exit code, which COMPATIBILITY forbids (`COMPATIBILITY.md:15`), and it would change `TestClassifyConnectError`.
- **D10 — The verbose failure line prints once (D-AG10 settled).**
  - Under `--verbose` with a non-nil stderr, every non-`ok` `call_agent` result prints exactly one line, `[sub-agent] <name> failed (cause: <cause>): <detail>`. The partial text is not printed.
  - Rejected calls print it too: bad arguments and the depth limit. They still print no `Calling` line.
  - The `completed in` line prints only for `ok`.
  - 003 kept the duplicate only to avoid a behaviour change. 005 owns the line, and stderr is outside the contract. This changes two existing count assertions (B1).
- **D11 — Comments.** Comment-only edits are allowed where 005 makes a comment false, following 003's D-AG9 precedent. The cases are:
  - the `Cause` and `Failure` doc comments (`internal/agentrun/spec.go:59`, `internal/agentrun/spec.go:65`, `internal/agentrun/spec.go:69-72`);
  - the projection comment (`internal/agentrun/nested.go:114-115`);
  - the doc comments of the B1 tests.
- **D12 — Docs, CHANGELOG and anchors.**
  - §Failure Handling of `docs/design/sub-agent-pattern.md` is rewritten (R8).
  - `docs/src/configuration/token-budget.md` §Behavior gains one sentence. A sub-agent stopped by the budget returns an error result to its parent, with its partial text. Without it, the user docs would not mention the new result.
  - The boundary that picks a Nested Run failure's cause gets `// @anchor:agentrun:policy` with a one-line purpose, and the `agentrun` entry in `TAGS.md:18` gains "Nested failure causes". The existing `@anchor:agentrun:integration` at the projection keeps its tag. Its context may be updated to mention the cause line.

### Overlap with the 004 spec

004 is parked with a spec that assumes 005 has not landed. When 004 resumes after 005, these 004 points need a refresh. None of them changes 005:

- **004 D2 and R3** expect the forced-call text `call_agent error: maximum sub-agent depth (N) reached` (`054_agent_run_004_spec.md:145-149`, `054_agent_run_004_spec.md:254-256`). After 005 that text is the D5 line. 004 keeps its N rule.
- **004 D4 and R4.** 005 D6 already implements the Nested Run part (`054_agent_run_004_spec.md:151-155`, `054_agent_run_004_spec.md:264-279`). 004 keeps the top-level part (B1, D5). Its acceptance "text byte-identical to today's" then means byte-identical to the 005 text. 005's rule reads "the context that bounded the failing step", so it still holds when 004 D3 moves the per-call deadline before MCP connect.
- **004 D6** says a nested budget `ceiling` "still projects as today: the text as a success result" (`054_agent_run_004_spec.md:161`). After 005 it projects per R4.
- **004 B2.** The recommended result for the `own budget` row is content `reading`, `IsError` false (`054_agent_run_004_spec.md:189`). After 005 it is `IsError` true with `reading` as the partial result.
- **004 R1.** "Own or an ancestor's" budget exhaustion. 005's detail `budget exceeded` names neither, so it fits both.

### Blockers

The record does not settle B1, because the assertions it lists were added in 003, after the t7 inventory (`054_agent_run_milestones.md:338-353`). The milestone outcome requires each of these changes.

- **B1 — Approve the 005 text for the 003 characterization assertions?** These assertions pin exactly the texts the 005 outcome changes: the wrapper, the advice, the budget result and the duplicated verbose line. None is in the approved table. Should Factory rewrite each one to the R1–R7 text?
  - **Assertions that would change:**
    1. `internal/agentrun/nested_result_test.go`, `TestCallAgent_CheckOrder`. Every row changes: `model before workdir` (`internal/agentrun/nested_result_test.go:91`), `workdir before files` (`internal/agentrun/nested_result_test.go:98`), `files before skill` (`internal/agentrun/nested_result_test.go:104`) and `skill before provider open` (`internal/agentrun/nested_result_test.go:111-112`) are `config` lines with the config advice. The `long name not allowed` row (`internal/agentrun/nested_result_test.go:117-118`) is a `config` line, and its `wantLen` goes from 4161 to 8341. The assertions are at `internal/agentrun/nested_result_test.go:141-155`.
    2. `internal/agentrun/nested_result_test.go`, `TestCallAgent_SetupFailureText`: rows `workdir` (`internal/agentrun/nested_result_test.go:174`), `files` (`internal/agentrun/nested_result_test.go:181`) and `skill` (`internal/agentrun/nested_result_test.go:188-189`), all `config`. The skill path stays (D8). Asserted at `internal/agentrun/nested_result_test.go:212`.
    3. `internal/agentrun/nested_result_test.go`, `TestCallAgent_MCPFailureText`:
       - `connect refused` prefix (`internal/agentrun/nested_result_test.go:238`), now `runtime`; its suffix check at `internal/agentrun/nested_result_test.go:295` is unchanged;
       - `unset header variable` (`internal/agentrun/nested_result_test.go:246`), `config`;
       - `list error` (`internal/agentrun/nested_result_test.go:254`), `runtime`;
       - `register collision` (`internal/agentrun/nested_result_test.go:264`), `config`.

       Asserted at `internal/agentrun/nested_result_test.go:285-297`.
    4. `internal/agentrun/nested_result_test.go`, `TestCallAgent_BudgetBeforeFirstCall`:
       - the result (`internal/agentrun/nested_result_test.go:344-346`) becomes `Error: sub-agent "h" failed (cause: ceiling) - budget exceeded before first LLM call. Retrying will not succeed; proceed without this result.`;
       - the verbose count (`internal/agentrun/nested_result_test.go:351-352`) becomes one line `[sub-agent] "h" failed (cause: ceiling): budget exceeded before first LLM call`, down from two.
    5. `internal/agentrun/nested_result_test.go`, `TestCallAgent_BudgetAfterResponse`: rows `stop before tools` (`internal/agentrun/nested_result_test.go:377-385`) and `budget check before a later turn` (`internal/agentrun/nested_result_test.go:386-399`). Asserted at `internal/agentrun/nested_result_test.go:421-422`, both become `IsError` true, with the `budget exceeded` ceiling line followed by `Partial result:` and `reading` or `Delegating`. The memory assertion at `internal/agentrun/nested_result_test.go:427` keeps its expected value (`reading` or `Delegating`, 006 owns memory). It needs its own field instead of reusing `wantContent`. The `final response pushes the budget over` row is unchanged (D7).
    6. `internal/agentrun/nested_result_test.go`, `TestCallAgent_VerboseFailureLineCount`:
       - the `provider call failure` row count (`internal/agentrun/nested_result_test.go:453`) goes from 2 to 1 (D10);
       - the counted needle (`internal/agentrun/nested_result_test.go:522`) becomes `[sub-agent] "<agent>" failed (cause: `. The other rows keep a count of 1 with the new needle.
    7. `internal/agentrun/call_agent_test.go:695`, `TestExecuteCallAgent_MaxTurnsConfigured`: the substring becomes `failed (cause: runtime) - agent exceeded maximum conversation turns (2). You may retry or proceed without this result.` This is the 003-approved max-turns text, plus the cause.
    8. `internal/agentrun/call_agent_open_test.go:201`, `TestExecuteCallAgent_NilGlobalConfigEnvOnly` `no env gives missing key text`: a `config` line.
    9. `internal/agentrun/call_agent_open_test.go`, `TestExecuteCallAgent_SetupErrorText`:
       - the shared suffix (`internal/agentrun/call_agent_open_test.go:267`);
       - rows `MissingKeyText` (`internal/agentrun/call_agent_open_test.go:276-279`), `MissingRegionText` (`internal/agentrun/call_agent_open_test.go:282-286`) and `MalformedModelText` (`internal/agentrun/call_agent_open_test.go:296-298`) become `config` lines;
       - `UnknownProviderNoKey` (`internal/agentrun/call_agent_open_test.go:289-293`) becomes a `runtime` line.

       Asserted at `internal/agentrun/call_agent_open_test.go:312`.
    10. `internal/agentrun/nested_run_test.go:586-588`, `TestRun_NestedBudgetSiblings`: sibling B's result becomes the same `ceiling` line as item 4, for agent `b`.
    11. `internal/agentrun/nested_run_test.go:629`, `TestCallAgent_RetryWithinDeadline`: the prefix becomes `Error: sub-agent "h" failed (cause: ceiling) - ` and the suffix becomes the ceiling advice. The per-call deadline ends the backoff (D6).
    12. The shared constant `nestedResultSuffix` (`internal/agentrun/nested_result_test.go:30`) feeds items 1–4 and 10–11. It is not an assertion itself. It splits per cause, or its users name the advice directly.
  - **Recommendation: approve all twelve as one decision.**
    - Each one exists to pin today's nested result text or verbose line until 005, as 003's D1 and D7 say (`054_agent_run_003_spec.md:169`, `054_agent_run_003_spec.md:178`). 005 is meant to change exactly that.
    - Each new value follows mechanically from t5 and D1–D10. No other assertion in the item changes: request counts, `CallID`, memory files, elapsed-time bounds and `IsError` true stay as they are.
    - After the rewrite they serve as the R1–R7 acceptance tests.
  - **If declined:** Factory stops 005 per the human checkpoint. No subset can meet the outcome, because each item pins a text the outcome changes.

No other existing assertion changes; R9 lists the analysis.

## Requirements

Terms: the "line" is the D1 error line. "Ceiling advice" and "config advice" are both `Retrying will not succeed; proceed without this result.` "Runtime advice" is `You may retry or proceed without this result.` "Cancelled advice" is `The run was cancelled.`

### R1 — One result format for every `call_agent` outcome

- **`ok`:** the content is the sub-agent's text, byte-identical to today, with `IsError` false.
- **Every other cause:** `IsError` is true, and the content is the D1 line with the advice for its cause. On `ceiling`, D1's partial text follows. `CallID` is the call's ID in every case.
- No result uses the `call_agent error:` prefix or the cause-less `failed - ` wrapper any more. No other text is added to a result.
- The result stays a tool result only. No exit code, top-level error, stdout text or top-level `Outcome` cause changes because a sub-agent failed.
- **Acceptance.**
  - A table-driven test drives one call per cause through `CallAgent` and asserts the whole content and `IsError`. It covers `ok`, `config` (load failure), `runtime` (provider 500), `ceiling` (with and without partial text) and `cancelled`.
  - The approved Bedrock parity rewrite: every nested failure row of `bedrockParityFailure` expects today's exact text with `(cause: runtime)` after `failed`.
  - The cancellation row expects `Error: sub-agent "parity-nested" failed (cause: cancelled) - context canceled. The run was cancelled.` The test's row table may carry the cause and advice per row. The main-path rows are unchanged.
  - Checks that need no change: `parityNestedFailureNamesAgent` (`pkg/runner/bedrock_parity_test.go:527-532`) and the `empty_nested_task` check (`pkg/runner/bedrock_parity_test.go:625`) still pass unchanged.

### R2 — Every failure maps to a cause by its kind

Each failure gets the cause below, chosen as D9 describes. Its detail is today's text unless noted.

| Failure | Cause | Detail |
|---|---|---|
| `agent` argument empty | `config` | `"agent" argument is required` |
| `task` argument empty | `config` | `"task" argument is required` |
| Agent not in `sub_agents` | `config` | `agent "X" is not in this agent's sub_agents list` |
| Depth limit (`Parent.Depth >= Parent.MaxDepth`) | `ceiling` | `maximum sub-agent depth (N) reached` (D5) |
| Agent load or validation error | `config` | `failed to load agent "X": …` |
| Malformed model | `config` | `invalid model for agent "X": …` |
| Workdir, files or skill resolution | `config` | today's text (D8) |
| Missing key or region | `config` | today's `provider.Open` text |
| Unknown provider or constructor failure | `runtime` | `failed to create provider for agent "X": …` (path-free, as today) |
| Unresolvable tool | `config` | `failed to resolve tools for agent "X": …` (R6) |
| MCP connect: unset header variable or unsupported transport | `config` | today's nested MCP text |
| MCP connect, other errors; MCP list | `runtime` | today's nested MCP text |
| MCP register (tool collision) | `config` | today's nested MCP text |
| Config dir lookup and any other failure | `runtime` | today's text |
| Provider call, any error category, while the context is live | `runtime` | today's text |
| Max turns | `runtime` | `agent exceeded maximum conversation turns (N)` |
| Budget spent before the first call | `ceiling` | `budget exceeded before first LLM call` |
| Budget spent before tools or before a later turn | `ceiling` | `budget exceeded`, plus partial text (R4) |
| Runtime failure after the bounding context passed its deadline | `ceiling` | today's error text, plus partial text if any (R5) |
| Runtime failure after the bounding context was cancelled | `cancelled` | today's error text (R5) |

- **Check order is unchanged:** agent, task, allow-list, depth, then load, model, workdir, files, config dir, skill, provider, tools, MCP and the loop.
- **Acceptance.** A table-driven test reaches every row through `CallAgent`, except the defensive tool-resolve row (R6). It asserts the `(cause: …)` text and the advice. Existing tests that already cover a row may serve, once rewritten (B1). `TestClassifyConnectError` stays unchanged.

### R3 — Bad arguments and the depth limit use the line

- **Bad arguments.** An empty agent, an empty task, or an agent not in `sub_agents` gives the `config` line with the config advice. An empty agent name renders as `""` (D2).
- **Depth limit.** The depth limit gives the `ceiling` line with the ceiling advice (D5).
- All four are rejected before any load and before any provider request, as today.
- **Acceptance.** The approved rewrites:
  - `TestExecuteCallAgent_EmptyAgentName` expects `Error: sub-agent "" failed (cause: config) - "agent" argument is required. Retrying will not succeed; proceed without this result.`
  - `TestExecuteCallAgent_EmptyTask` expects `Error: sub-agent "helper" failed (cause: config) - "task" argument is required. Retrying will not succeed; proceed without this result.`
  - `TestExecuteCallAgent_AgentNotAllowed` expects `Error: sub-agent "unknown" failed (cause: config) - agent "unknown" is not in this agent's sub_agents list. Retrying will not succeed; proceed without this result.`
  - `TestExecuteCallAgent_DepthLimitReached` expects the D5 text with its fixture unchanged.
  - Every other assertion in these four tests (`IsError`, `CallID`) is unchanged.
  - The B1 item-1 `long name not allowed` row covers a long name without truncation.

### R4 — A budget `ceiling` is an error with its partial text

- A Nested Run that the shared budget stops gives `IsError` true. That covers before tools and before a later turn.
- Its content is the `ceiling` line with detail `budget exceeded` and the ceiling advice. D4's partial text follows it as `Partial result:`.
- A Nested Run whose budget was spent before its first call gives the `ceiling` line with no partial text.
- A run that ends with a final reply stays `ok` (D7).
- Memory behaviour is unchanged (006).
- **Acceptance.**
  - The B1 item-5 rows, rewritten:
    - `stop before tools` gives `Error: sub-agent "h" failed (cause: ceiling) - budget exceeded. Retrying will not succeed; proceed without this result.\nPartial result:\nreading`, with `IsError` true and 1 request.
    - `budget check before a later turn` gives the same with `Delegating` and 2 requests. The grandchild's own result to `h` stays `g done`, `ok`.
    - Memory still holds one entry with the raw text.
  - The `final response pushes the budget over` row is unchanged.
  - A new test shows that whitespace-only partial text adds no `Partial result:` block.
  - Through `Run`: a parent whose sub-agent the budget stops sees `IsError` true in `Outcome.Calls`. `runner.Run` with `--json` reports `tool_call_details[].is_error` true for that call, and the exit code is unchanged (4 when the top-level budget is also spent, as today).

### R5 — Deadline gives `ceiling`, cancel gives `cancelled`, for Nested Runs

- D6 applies to every Nested Run, using the context that bounded the failing step: the incoming context for MCP connect and list, and the per-call context for the turn loop.
- A deadline that passes in an ancestor reaches the Nested Run as a passed deadline, so it gives `ceiling`.
- A `ceiling` from a deadline after one or more responses carries D4's partial text.
- `cancelled` never carries partial text.
- **Acceptance.** In-package tests assert the cause text, with the detail unchanged from today:
  - `ceiling` for `Parent.Timeout` expiry;
  - `ceiling` for a parent-context deadline with `Parent.Timeout` 0;
  - `cancelled` for a parent context cancelled during the provider call and during retry backoff;
  - `runtime` for a provider 500 under a live context;
  - `config` for a load failure under an already-ended context;
  - a deadline after a first response yields `Partial result:` with that response's text.
  - The approved parity cancellation row (R1) and B1 item 11 cover the rest.
  - These tests pass unchanged: `TestCallAgent_DeadlineFromTopLevel`, `TestCallAgent_ZeroTimeoutUsesParentContext`, `TestExecuteCallAgent_Timeout` and `TestExecuteCallAgent_APIError`.
  - The top-level cancel tests pass unchanged: `TestToolObserverCancelDuringDecision`, `TestToolHookCancelDuringDecision` and the `pkg/runner` cancel tests (`pkg/runner/run_test.go:1538`, `pkg/runner/run_test.go:1706`).

### R6 — The tool-resolve path goes through the projection

- A sub-agent whose configured tools cannot be resolved gives the `config` line. Its detail is `failed to resolve tools for agent "X": <error>`, with the config advice and `IsError` true.
- It prints the D10 verbose line, and no provider request is made.
- **Acceptance.** TOML validation rejects unknown tools before this point, so public inputs cannot reach this path. A test therefore shows it at the narrowest level that can reach it: a `config` failure with that detail projects to exactly the line above. A review confirms that the resolve failure produces such a failure and no bare result.

### R7 — The verbose failure line gains the cause and prints once

- Under `--verbose` with a non-nil stderr, each non-`ok` `call_agent` result prints exactly one line: `[sub-agent] <name> failed (cause: <cause>): <detail>` (D10).
- Validation and depth rejections print it too, without a `Calling` line.
- An `ok` result prints today's `completed in` line. A `ceiling` with partial text prints the failure line and no `completed in` line.
- A nil stderr prints nothing and never panics. Other `[sub-agent]` lines (`Calling`, memory warnings) are unchanged.
- **Acceptance.**
  - B1 items 4 and 6, rewritten.
  - A new table-driven test prints one line per cause, including a bad-argument row and the empty-name row (`[sub-agent] "" failed (cause: config): "agent" argument is required`).
  - The nil-stderr row of `TestCallAgent_VerboseFailureLineCount` stays as it is.

### R8 — Docs, CHANGELOG and anchors

- **§Failure Handling** of `docs/design/sub-agent-pattern.md` (`docs/design/sub-agent-pattern.md:91-101`) states:
  - a failure never crashes the parent;
  - the line format, the four causes with their advice, and what each cause covers (the R2 groups);
  - `Partial result:` on `ceiling`;
  - that a rejected call (bad arguments, depth limit) uses the same line.

  Its examples are real 005 lines. The `API timeout after 120s` example goes, because no such text exists. No other section of the file changes (004 owns §Config and §Depth Limiting).
- **`docs/src/configuration/token-budget.md`** gets the D12 sentence.
- **`CHANGELOG.md`**, under `## [Unreleased]` / `### Fixed`:
  - `call_agent` failure results name their cause and give per-cause advice. A sub-agent's missing argument, unknown agent and depth limit now use the same line as other sub-agent failures.
  - A sub-agent stopped by the token budget now returns an error result with its partial text after `Partial result:`. That result shows `is_error: true` in `--json` `tool_call_details` and to tool observers. Previously the partial text came back as a successful result.
  - A sub-agent whose request is cancelled reports `cancelled`, and one that runs out of time reports `ceiling`. Previously both read as retryable failures.
- **`CHANGELOG.md`**, under `### Changed`: the `--verbose` `[sub-agent] "X" failed` line shows the cause and prints once per failure.
- **Anchors and `TAGS.md`** per D12.
- **Acceptance.** `docs-lint` on the changed docs reports no findings. `TAGS.md` lists every anchor surface used, and the `git grep` discovery command in `TAGS.md` finds the new anchor.

### R9 — Assertion ledger and gates

- **Ledger.** Every existing test that pins a `call_agent` result or the verbose failure line is accounted for:
  - **Changed, approved:** the four `call_agent_test.go` tests (R3) and the Bedrock parity nested failure rows (R1).
  - **Changed, pending B1:** items 1–12.
  - **Passing unchanged** (traced against R1–R7):
    - `TestExecuteCallAgent_AgentNotFound` and `TestExecuteCallAgent_LocalDirPropagated` (substring `failed to load agent`);
    - `TestExecuteCallAgent_APIError` (runtime advice);
    - `TestExecuteCallAgent_Timeout`, `TestCallAgent_DeadlineFromTopLevel` and `TestCallAgent_ZeroTimeoutUsesParentContext` (prefix `Error: sub-agent ` and the detail);
    - `TestExecuteCallAgent_NestedRetry` and `TestExecuteCallAgent_MemoryEnabled_Error_NoEntryAppended` (`IsError` only);
    - `TestCallAgent_OwnCeilingsIgnored`, `TestCallAgent_MemoryWarnings` and `TestCallAgent_ToolCallsWithoutToolsCountAsDone`;
    - `TestRun_NestedPrintsNoTopLevelDiagnostics` (D7);
    - `TestClassifyConnectError`;
    - every success-path nested test in `internal/agentrun`, `pkg/runner` and `cmd`;
    - `TestRun_SubAgent_Error_PropagatesAsToolResult` (`cmd/run_test.go:1195`, final output only);
    - `TestIntegration_SubAgent_DepthLimit`;
    - `parityNestedFailureNamesAgent` and `empty_nested_task`;
    - the top-level cancel and observer tests (R5).
  - **Comment-only edits** (D11) are listed by file and test.
- If implementation shows any further assertion must change, Factory stops and reports it (human checkpoint).
- **Gates:**
  - `go test -race ./...`;
  - `golangci-lint run`;
  - `make apidiff`, with no `pkg/runner` change;
  - the `Makefile` `check` target (`Makefile:12`).
- **Focused runs while building:** `go test ./internal/agentrun -run 'TestCallAgent_|TestExecuteCallAgent_|TestRun_Nested'` and `go test ./pkg/runner -run 'TestBedrock_AWSRunParity'`.
- New tests are written first. Each new cause, advice, partial and verbose-once test must fail against `71f75f4`.

### Edge cases

| Case | Required behaviour |
|---|---|
| Empty `agent` argument | The `config` line with `""` as the name (D2). |
| Agent name that is very long or contains quotes | Quoted as today, not truncated. |
| Detail that already ends with `.` | Rendered as today, followed by `. <advice>`. No de-duplication. |
| Budget stops a run whose last reply has no text | The `ceiling` line without `Partial result:`. |
| Partial text with newlines or leading spaces | Kept verbatim after `Partial result:\n`. |
| Final reply overshoots the budget | `ok`, text unchanged (D7). |
| Budget spent before the first call | The `ceiling` line, no partial text, 0 requests. |
| Deadline passes during MCP connect (today: parent context only) | `ceiling`, today's MCP detail. |
| Parent cancelled while a sibling runs in parallel | Each sibling whose step fails after the cancel reports `cancelled`. Siblings that finished keep their result. |
| Provider timeout category while the context is live | `runtime` with the runtime advice (D6). |
| Load failure under an already-ended context | `config` (D6). |
| A grandchild fails | Only its parent's tool result changes. The parent's own cause is unaffected. |
| Nil stderr with verbose on | Nothing printed, and the result is identical to the non-nil case. |
| Top-level run cancelled or times out | Unchanged: today's error, exit code and `Outcome` cause (D6). |
| Missing sub-agent skill | Today's detail with the absolute path (D8, P4 parked). |

### Vertical slices and parallel work

Each slice is test-first (tdd skill). Fixtures use scripted fakes through the `Construct` seam or `testutil` mock servers.

1. **S1 — The line and its advice (R1, R2 setup rows).**
   - Enabling work: one projection from cause, detail and partial text to the result. Every later slice renders through it.
   - Then wrapped setup, MCP, provider and max-turns failures. This slice covers the approved parity runtime rows and B1 items 1–3 and 7–9.
2. **S2 — Bad arguments and the depth limit (R3).** The four approved rewrites and B1's long-name row.
3. **S3 — Budget `ceiling` with partial text (R4).** B1 items 4, 5 and 10.
4. **S4 — Deadline and cancel causes (R5).** D6 classification for Nested Runs, the parity cancellation row, and B1 item 11.
5. **S5 — Tool-resolve path (R6).**
6. **S6 — Verbose line once, with the cause (R7).** B1 items 4 and 6, stderr part.
7. **S7 — Docs, CHANGELOG, anchors and ledger (R8, R9).**

**Parallelism.**
- S1 comes first, because S2–S6 render through its projection.
- S2–S6 all edit the nested entry and projection, so their production edits run one after another, in any order. Their tests can be written in parallel.
- S4 is independent of S3 apart from that shared file.
- S7's docs text can be drafted in parallel with S2–S6 once R1–R7 are settled. Its ledger runs last.
