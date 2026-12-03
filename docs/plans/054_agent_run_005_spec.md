# Milestone 005: `call_agent` results report the Nested Outcome cause

## Context & Constraints

### Scope

This spec covers milestone 005 of [the milestone record](054_agent_run_milestones.md) (`054_agent_run_milestones.md:474-482`). Its outcome, verbatim:

- The failure line, the advice for each cause, `Partial result:` on a `ceiling`, and `IsError` follow t5.
- Every failure maps to a cause by error type.
- The verbose failure line gains the cause.
- §Failure Handling in `docs/design/sub-agent-pattern.md` is rewritten to match.
- Exit codes are unchanged.
- Acceptance: the approved 005 rewrites are applied.

005 needs 003, which is complete. Milestone 004 (Ceilings) is also complete (`054_agent_run_milestones.md:464`). 004's code already classifies most failures as described below, so 005 builds on it. 005 also carries Jaron's P4 decision: nested setup-failure details become path-free (`054_agent_run_milestones.md:357`).

**What 005 changes.** 005 changes how the `call_agent` adapter projects a Nested Run's `Outcome` onto the tool result and onto the verbose failure line. It also gives a cause to the three rejections that have none today: bad arguments, the depth limit and the tool-resolve path. It changes no Ceiling, no limit check, no top-level `Outcome` cause and no runner error.

**Human checkpoint (settled).** If any other assertion that pins current behaviour would have to change, Factory stops the milestone and reports it instead of rewriting (`054_agent_run_milestones.md:338`). Blocker B1 lists the assertions of that kind that 004 added.

**Out of scope.** Preserve today's behaviour at these boundaries:

- **004 (Ceilings), done.** Budget hierarchy, deadlines, the depth rule and context-end classification stay as 004 built them.
- **006 (Artifacts and memory).** A Nested Run that ends in a budget `ceiling` after a response still saves memory, as today (`internal/agentrun/nested.go:361-375`). Memory warnings stay `--verbose`-only (`internal/agentrun/nested.go:221-249`). Artifact routing is unchanged.
- **Top-level messages.** Every top-level error and its exit code stay as they are, including the top-level skill-not-found text with its paths (P4 covers only nested text).
- **Parked P3** (negative `--max-tokens`) stays parked.
- Candidates 3 to 6 and the drift items under "Out of scope" in the record (`054_agent_run_milestones.md:309-320`).

No `.mem/` corpus exists, so no project memory record needs updating. Where this document and the source disagree, the source wins.

### Codebase today (verified at HEAD `3b101ef`)

HEAD `3b101ef` is 004's completion (`2db1ce7`) plus a docs-only restart commit. "Today" means this tree.

**The projection.** `CallAgent` (`internal/agentrun/nested.go:55-131`) is the `call_agent` adapter. It carries `@anchor:agentrun:integration` (`internal/agentrun/nested.go:54`). Tool dispatch reaches it (`internal/agentrun/dispatch.go:147`) with a `Parent` built per tool batch (`internal/agentrun/dispatch.go:76`).

- **Argument and depth checks** run before the `Calling` verbose line, print no failure line, and return bare texts with `IsError` true (`internal/agentrun/nested.go:60-101`):
  - `call_agent error: "agent" argument is required`;
  - `call_agent error: "task" argument is required`;
  - `call_agent error: agent %q is not in this agent's sub_agents list`;
  - `call_agent error: maximum sub-agent depth (%d) reached`, where N is `Parent.Depth`, the calling run's depth (004).
- **Wrapped failures.** A failed `Outcome` goes through the projection helper (`internal/agentrun/nested.go:120-122`, `internal/agentrun/nested.go:386-396`): `Error: sub-agent %q failed - %s. You may retry or proceed without this result.` with `IsError` true, whatever the cause. The comment at `internal/agentrun/nested.go:118-119` says the cause text waits for 005.
- **Tool-resolve failure.** It returns a bare `failed to resolve tools for agent %q: …` with no wrapper (`internal/agentrun/nested.go:293-301`). It is defensive, because TOML validation already rejects unknown tools (`internal/agent/agent_test.go:941`). No test reaches it.
- **Success** returns the text with `IsError` false and prints `[sub-agent] %q completed in …` under verbose (`internal/agentrun/nested.go:123-130`).

**Causes today (after 004).** Each failure gets its cause where it is created, from its kind:

| Failure | Where | Cause today |
|---|---|---|
| Agent load | `internal/agentrun/nested.go:177-180` | `config` |
| Malformed model | `internal/agentrun/nested.go:192-194` | `config` |
| Workdir, files, skill | `internal/agentrun/nested.go:199-217` | `config` |
| Config dir lookup | `internal/agentrun/nested.go:209-212` | `runtime` |
| `provider.Open`: `*provider.SetupConstructError` | `internal/agentrun/nested.go:265-269` | `runtime` (path-free `SafeMessage`) |
| `provider.Open`: any other error (missing key or region) | `internal/agentrun/nested.go:270` | `config` |
| MCP connect, list or register | `internal/agentrun/nested.go:305-308` | `config` or `runtime` from the setup step and the connect classifier (`internal/agentrun/mcp.go:38-47`, `internal/agentrun/mcp.go:115-132`), then context-end classification |
| Budget spent before the first call | `internal/agentrun/loop.go:38-41` | `ceiling`, with a `Failure` |
| Provider call (retry and backoff included) | `internal/agentrun/loop.go:61-64` | `runtime`, or `ceiling`/`cancelled` once the context ended, with a `Failure` that keeps the error (`ProviderCall`) |
| Max turns | `internal/agentrun/loop.go:149-150` | `runtime` |
| Budget spent after a response, before tools or a later turn | `internal/agentrun/loop.go:43`, `internal/agentrun/loop.go:97-98`, `internal/agentrun/nested.go:377-383` | `ceiling`, `Err` nil; the text reaches the parent as success |

Further rules 004 put in place:

- **Context-end classification.** `endedCause` (`internal/agentrun/loop.go:155-171`) turns a `runtime` cause into `ceiling` when the context's deadline has passed, and into `cancelled` otherwise. It carries `@anchor:agentrun:policy` (`internal/agentrun/loop.go:157`). It never changes `config`.
  - It is applied at five sites: the nested MCP setup (`internal/agentrun/nested.go:307`), the turn loop's provider call (`internal/agentrun/loop.go:63`), the top-level MCP setup (`internal/agentrun/run.go:99`), the top-level single-shot call (`internal/agentrun/run.go:178`) and the top-level hook cancel (`internal/agentrun/dispatch.go:137`).
  - `TestEndedCause` (`internal/agentrun/cause_test.go:45-121`) and `TestRunNested_ContextEndCauses` (`internal/agentrun/cause_test.go:134-385`) pin it.
- **The nested context.** The direct parent's per-call timer and the sub-agent's own `timeout` start when the call starts. They bound setup, MCP and the loop (`internal/agentrun/nested.go:165-186`).
- **The `Cause` and `Failure` doc comments** already describe `ceiling` as budget or deadline and `cancelled` as a cancel with no passed deadline (`internal/agentrun/spec.go:59-81`).
- **A final reply** that has no tool calls ends the loop before the second budget check (`internal/agentrun/loop.go:92`). So a Nested Run whose final reply spends the budget ends with `CauseOK` (`internal/agentrun/nested.go:379-383`).
- **A failed loop drops the text it received.** When the loop fails after earlier responses, the nested `Outcome` carries only the loop failure (`internal/agentrun/nested.go:351-358`).
- **MCP classification** checks types first and keeps the 003 D-AG7 text fallback (`internal/agentrun/mcp.go:121-128`). `TestClassifyConnectError` pins the fallback (`internal/agentrun/mcp_classify_test.go:18-24`).

**Verbose failure line today (D-AG10).** A failure from the turn loop prints `[sub-agent] %q failed: %s` twice: once inside the nested run (`internal/agentrun/nested.go:351-356`) and once in the projection helper (`internal/agentrun/nested.go:388-390`). Every other wrapped failure prints it once. 003 kept the duplicate "until 005" (`054_agent_run_003_spec.md:178`).

**Paths in nested setup details today (P4).** The nested detail embeds the underlying error text, so several texts can expose local paths:

- **Skill not found.** It lists every candidate path tried, under the config dir (`internal/resolve/resolve.go:424`). `TestCallAgent_SetupFailureText` pins one (`internal/agentrun/nested_result_test.go:185-190`).
- **Skill read errors** wrap OS errors that name the file (`internal/resolve/resolve.go:392`).
- **Files.**
  - Workdir resolution wraps OS errors that name the directory (`internal/resolve/resolve.go:78-88`).
  - A directory walk failure wraps an OS error that names a path (`internal/resolve/resolve.go:200`).
  - A bad glob is reported with the *expanded* pattern, so `~` or `$VAR` become a home path (`internal/resolve/resolve.go:94-97`, `internal/resolve/resolve.go:158`, `internal/resolve/resolve.go:171`).
- **Agent load.** A read error other than not-exist is wrapped as `failed to parse agent config %q: <OS error naming the file>` (`internal/agent/agent.go:313-325`).
- **Paths that never appear.**
  - The workdir step itself fails only on `~` expansion, with a path-free reason (`internal/resolve/resolve.go:16-38`, `internal/resolve/resolve.go:45-61`).
  - Config-dir errors are path-free.
  - Provider-construct errors are already path-free through `SafeMessage` (`internal/provider/open.go:140-146`).
  - MCP texts carry the server name and URL from the agent TOML; underlying MCP error strings may contain local paths and sit outside D8.

**Who sees the result.**
- The parent LLM reads the tool result.
- `runner.Result.ToolCallDetails` copies `Output` and `IsError` (`pkg/runner/run.go:264`, `pkg/runner/result.go:10`), and so does `--json` `tool_call_details[].is_error` (`pkg/runner/result.go:107`).
- `Result.Messages` carries tool results (`pkg/runner/messages.go:124`), and `ToolEvent.IsError` reaches the observer (`pkg/runner/run.go:197`).
- A `call_agent` result never changes the parent's exit code. `mapRunnerError` reads only the top-level error (`cmd/run.go:223-239`).

**Docs today.**
- §Failure Handling still shows `failed — API timeout after 120s. You may retry or proceed without this result.` (`docs/design/sub-agent-pattern.md:95-105`).
- `docs/src/configuration/token-budget.md:21-23` describes only the top-level budget behaviour.
- `TAGS.md:18` already names "context-end cause classification" and "the Nested Outcome projection".
- `GLOSSARY.md:24-30` defines the Nested Outcome and Ceiling and needs no change.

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

**Approved rewrites for 005** (`054_agent_run_milestones.md:347-357`). The table rows are listed under R9. They include P6 (the twelve 003-era assertions) and P4 (path-free nested setup details), both approved by Jaron on 2026-11-29.

**Other settled points:**
- **t3 and t4** (`054_agent_run_milestones.md:169-237`):
  - `call_agent` reads the text and the cause; 003's D2 adds the failure's detail text (`054_agent_run_003_spec.md:173`).
  - An expired deadline gives `ceiling`, and an explicit cancel gives `cancelled`. 004 built this.
- **Standing decisions** (`054_agent_run_milestones.md:112-119`):
  - Every behaviour change is a documented bug fix with a CHANGELOG entry and no opt-in key.
  - There are no new `pkg/runner` exports.
- **Rejected** (`054_agent_run_milestones.md:307`): saving partial results to memory on `ceiling` as a rule. 006 owns memory. 005 neither adds nor stops a save.
- **Docs** (`054_agent_run_milestones.md:397-400`): 005 rewrites §Failure Handling and has its own CHANGELOG entry under bug fixes.
- **Changes with no test today** (`054_agent_run_milestones.md:366`, `054_agent_run_milestones.md:370`): budget exhaustion producing `ceiling` with `Partial result:`, and the cause on the verbose failure line.
- **Gates** (`054_agent_run_milestones.md:384`): `go test -race ./...`, `golangci-lint run`, and `make apidiff` with no change to `pkg/runner`.
- **COMPATIBILITY.**
  - `--json` fields keep their names, types and meaning (`COMPATIBILITY.md:22-25`).
  - Default behaviour changes only through documented bug fixes (`COMPATIBILITY.md:27-29`).
  - Exit codes are unchanged (`COMPATIBILITY.md:12-15`).
  - Stderr is outside the contract (`COMPATIBILITY.md:37-41`).

### Decisions (Factory, 2026-11-29)

These settle what the record leaves open.

- **D1 — Line layout.** Every non-`ok` result is exactly `Error: sub-agent <name> failed (cause: <cause>) - <detail>. <advice>`, where:
  - `<name>` is the `agent` argument rendered as a Go quoted string, as today;
  - `<detail>` is the failure's text (R2 table);
  - `<advice>` is the t5 advice for the cause.

  On a `ceiling` with partial text, the content is that line, a newline, `Partial result:`, a newline, then the partial text verbatim. Partial text that is nonempty — including whitespace-only text — is rendered verbatim. An empty partial text omits the block. No trailing newline is added. Partial text appears only for `ceiling`.
- **D2 — Empty agent name.** An empty `agent` argument renders as `""`, with no placeholder and no special case. Example: `Error: sub-agent "" failed (cause: config) - "agent" argument is required. Retrying will not succeed; proceed without this result.`
- **D3 — Details keep today's wording, except P4 and one new detail.**
  - Each detail is today's text after `call_agent error: ` or `failed - `.
  - The exceptions are the D8 path-free texts and `budget exceeded`, the detail for a run the budget stops after a response.
  - `budget exceeded` carries no numbers. A shared tree's totals depend on sibling timing, and the limit that fired may be the run's own or an ancestor's.
- **D4 — What partial text is.** Partial text is the text of the last response the Nested Run received before it stopped.
  - Examples: the reply a budget stops before its tools run, or a reply received before a later turn's deadline passed.
  - A deadline `ceiling` after one or more responses therefore carries partial text, which today's failed loop drops (`internal/agentrun/nested.go:351-358`).
  - A `ceiling` with no response has no partial text: budget before the first call, depth limit, a deadline during setup or the first call.
- **D5 — Depth-limit text.** The depth rejection gives `Error: sub-agent "X" failed (cause: ceiling) - maximum sub-agent depth (N) reached. Retrying will not succeed; proceed without this result.` N keeps 004's meaning, the calling run's depth (`internal/agentrun/nested.go:95-98`).
  - The approved row "004 (text in 005)" covers the text of every subtest of `TestExecuteCallAgent_DepthLimitReached`. 004 rewrote that test's fixture and added its `run max_depth 1` subtest under the same row.
- **D6 — 005 adds no context-end classification.** The `ceiling`/`cancelled` cause of a nested runtime failure is whatever 004's `endedCause` gives, at the same sites as 004: provider-call and MCP connect or list failures at an ended context. Load, construction and other setup steps keep their causes. 005 only projects the cause.
  - 005's own cause assignments are the three rejections that have none today: bad arguments (`config`), the depth limit (`ceiling`) and the tool-resolve path (`config`).
  - Top-level causes and runner errors are untouched.
- **D7 — A final reply that overshoots the budget stays `ok`.** This is today's cause (`internal/agentrun/nested.go:379-383`). The text is complete, and the parent's next check stops the parent. `ceiling` applies when the budget stopped the run: before the first call, before tools, or before a later turn. These stay unchanged:
  - the `final response pushes the budget over` row of `TestCallAgent_BudgetAfterResponse`;
  - sibling A of `TestRun_NestedBudgetSiblings`;
  - `TestRun_NestedPrintsNoTopLevelDiagnostics`.
- **D8 — Path-free nested setup details (P4).** No diagnostic enumerated in the D8 table below contains a filesystem path that axe resolved, or OS file-error text. This guarantee is strictly for the local load and resolution diagnostics in the D8 table; pass-through MCP connect/list error strings, provider errors and verbatim model success/partial text are not scrubbed. Resolved paths are the config dir, agent search dirs, the workdir, expanded patterns, matched or walked files and skill candidates. Values exactly as written in the agent TOML may appear: a glob pattern, a server name, a URL. The exact details are:

  | Step | Failure | Detail |
  |---|---|---|
  | Agent load | not found | `failed to load agent "X": agent config not found: X` (unchanged) |
  | Agent load | TOML parse or validation error | today's text (unchanged; neither names a path) |
  | Agent load | any other read failure | `failed to load agent "X": agent config could not be read` |
  | Workdir | `~` cannot be expanded | `failed to resolve workdir for agent "X": failed to expand ~: <reason>` (unchanged) |
  | Workdir | any other failure | `failed to resolve workdir for agent "X": workdir could not be resolved` |
  | Files | the workdir cannot be resolved | `failed to resolve files for agent "X": workdir could not be resolved` |
  | Files | a pattern's `~` cannot be expanded | `failed to resolve files for agent "X": failed to expand ~: <reason>` (unchanged) |
  | Files | bad glob syntax | `failed to resolve files for agent "X": invalid glob pattern "<pattern as written>": syntax error in pattern` |
  | Files | directory walk fails (defensive; unreachable by the current resolver) | `failed to resolve files for agent "X": failed to walk directory for pattern "<pattern as written>"` |
  | Skill | `~` cannot be expanded | `failed to load skill for agent "X": failed to expand ~: <reason>` (unchanged) |
  | Skill | not found | `failed to load skill for agent "X": skill not found` |
  | Skill | found but unreadable | `failed to load skill for agent "X": skill could not be read` |

  - `<reason>` is the home-directory lookup's own text, which names no path (for example `$HOME is not defined`).
  - The failure kinds are told apart by error type, not by text (D9). The top-level texts for the same failures, including `skill not found: tried <paths>`, are unchanged.
- **D9 — Classification by type.** Every cause and every D8 detail is chosen from the kind of failure where it is created, never by reading message text. The kinds are: the check that failed, the `provider.Open` error type, the MCP setup step and its typed checks, the loop's budget and turn states, the resolve or load step's error kind, and 004's typed context check. The one exception is the D-AG7 MCP text fallback, which stays: removing it could change a top-level exit code (`COMPATIBILITY.md:15`), and `TestClassifyConnectError` pins it.
- **D10 — The verbose failure line prints once (D-AG10 settled).**
  - Under `--verbose` with a non-nil stderr, every non-`ok` `call_agent` result prints one failure diagnostic per failed call, `[sub-agent] <name> failed (cause: <cause>): <detail>`. The partial text and any completion diagnostic are not printed. The detail's newlines are preserved; the detail may contain newlines unless an approved source requires physical-line escaping. A `Calling` line already emitted for the call is preserved.
  - Bad-argument and depth rejections print it too, without a `Calling` line.
  - The `completed in` line prints only for `ok`.
  - The P6 approval covers the count changes in the 003-era tests (R9).
- **D11 — Comments.** Comment-only edits are allowed where 005 makes a comment false, following 003's D-AG9 precedent. The cases are:
  - the projection comment (`internal/agentrun/nested.go:118-119`);
  - the `runNested` doc comment on the tool-resolve path (`internal/agentrun/nested.go:161-163`);
  - the loop-failure comment (`internal/agentrun/nested.go:352-353`);
  - the Step 15 comment (`internal/agentrun/nested.go:377-378`);
  - the doc comments of rewritten tests.
- **D12 — Docs, CHANGELOG and anchors.**
  - §Failure Handling of `docs/design/sub-agent-pattern.md` is rewritten (R8).
  - `docs/src/configuration/token-budget.md` §Behavior gains one sentence: a sub-agent stopped by the budget returns an error result to its parent with its partial text.
  - The existing `@anchor:agentrun:integration` at the projection keeps its tag. Its one-line context names the cause line.
  - The boundary that renders path-free nested setup details gets `// @anchor:agentrun:policy` with a one-line purpose. The `agentrun` entry in `TAGS.md:18` gains "path-free nested failure details".

### Blockers

- **B1 — Approve the 005 text for 004-era assertions? — APPROVED (2026-12-01).** Jaron replied "I approve" to "Do you approve all eight?" (8 items below). The eight items are approved as one decision, recorded in the approved-rewrite table of `054_agent_run_milestones.md`.
  - 004 added these assertions after the P6 list was approved. They pin today's `call_agent` text or a budget `ceiling` result as success. The 005 outcome changes each one. P6 names a specific list of twelve, and the approved table names no 004 test other than the depth row. Should Factory rewrite each one to the R1–R7 text?
  - **Assertions that would change:**
    1. `internal/agentrun/cause_test.go`, `TestRunNested_ContextEndCauses`, `text` subtest. Every row's expected text changes:
       - the shared suffix and deadline text (`internal/agentrun/cause_test.go:136-137`);
       - the ceiling rows `own timeout expiry`, `per-call expiry`, `inherited parent deadline`, `expired at dispatch` and `deadline passes during a tool` (`internal/agentrun/cause_test.go:199`, `internal/agentrun/cause_test.go:210`, `internal/agentrun/cause_test.go:221`, `internal/agentrun/cause_test.go:230`, `internal/agentrun/cause_test.go:250`). The last one also gains `Partial result:\nrunning` (D4);
       - `cancelled during call` (`internal/agentrun/cause_test.go:266`) and `cancelled during backoff` (`internal/agentrun/cause_test.go:284`), which take the cancelled advice;
       - `provider error, live context` (`internal/agentrun/cause_test.go:297`), a `runtime` line;
       - `load failure, expired context` (`internal/agentrun/cause_test.go:308`), a `config` line;
       - the `MCP connect stalls` and `MCP list stalls` prefixes (`internal/agentrun/cause_test.go:321`, `internal/agentrun/cause_test.go:335`), now `ceiling` with the ceiling advice.

       All are asserted at `internal/agentrun/cause_test.go:370-381`. The `outcome` subtest's cause checks and the request and time checks are unchanged.
    2. `internal/agentrun/ceiling_budget_test.go:51-52`, `TestCallAgent_OmittedBudgetNeverTightens`, all three rows: `IsError` true and the `budget exceeded` ceiling line, then `Partial result:\nt2`. The request count is unchanged.
    3. `internal/agentrun/ceiling_budget_test.go`, `TestCallAgent_OwnBudgetTightens`:
       - row `own limit under unlimited parent` (`internal/agentrun/ceiling_budget_test.go:229-230`): the `call_agent` record has `IsError` true, the ceiling line and `Partial result:\nc2`;
       - row `child limit stops a grandchild before its first call` (`internal/agentrun/ceiling_budget_test.go:262-263`): ceiling line plus `Partial result:\nDelegating`;
       - its verbose line (`internal/agentrun/ceiling_budget_test.go:273-275`) becomes `[sub-agent] "g2" failed (cause: ceiling): budget exceeded before first LLM call`.
    4. `internal/agentrun/ceiling_deadline_test.go:157-158`, `TestCallAgent_ZeroOwnSettingsNeverTighten`: `IsError` true, ceiling line plus `Partial result:\nt2`. The request, tool and deadline checks are unchanged.
    5. `internal/agentrun/ceiling_deadline_test.go:576-579`, `TestCallAgent_DeadlineCoversSetup`: the prefix gains `(cause: ceiling)` and the suffix becomes the ceiling advice.
    6. `internal/agentrun/ceiling_depth_test.go`, `TestCallAgent_DepthCheckOrder`:
       - rows `empty agent`, `empty task` and `agent not allowed` (`internal/agentrun/ceiling_depth_test.go:51`, `internal/agentrun/ceiling_depth_test.go:57`, `internal/agentrun/ceiling_depth_test.go:63`) become `config` lines;
       - rows `remaining 0 at depth 0` and `remaining 0 at depth 5` (`internal/agentrun/ceiling_depth_test.go:69`, `internal/agentrun/ceiling_depth_test.go:75`) become the D5 line with N 0 and 5.

       Asserted at `internal/agentrun/ceiling_depth_test.go:89`. The check order and the zero request count are unchanged.
    7. `internal/agentrun/ceiling_depth_test.go:274`, `TestRun_OwnMaxDepthTightens`: grandchild `g`'s forced-call result becomes the D5 line for agent `x` with N 2.
    8. `internal/agentrun/nested_result_test.go`, `TestCallAgent_OwnCeilingsTighten`, row `own budget` (`internal/agentrun/nested_result_test.go:688`, asserted at `internal/agentrun/nested_result_test.go:708-709`): `IsError` true, ceiling line plus `Partial result:\nreading`. The request count (1) is unchanged, and so is the `own max_depth` row.
  - **Recommendation — approved by Jaron 2026-12-01.** Approve all eight as one decision.
    - Each one pins exactly the text, or the budget-`ceiling`-as-success result, that 005 is meant to change.
    - 004 wrote them to show the text stayed byte-identical *until* 005. Its R4 required "the `call_agent` text is byte-identical to today's".
    - The new values follow mechanically from t5 and D1–D10. No cause, request count, timing or ordering check changes.
    - After the rewrite they serve as R1–R7 acceptance.
  - **Why the record does not answer it.** These tests postdate both the t7 inventory and the P6 list. The approved table names only the depth test among 004's work.
  - **If declined:** (not applicable — approved) Factory would stop 005 per the human checkpoint. No subset meets the outcome, because each item pins a text or `IsError` value the outcome changes.

No other existing assertion changes; R9 lists the analysis.

## Requirements

Terms: the "line" is the D1 error line. "Ceiling advice" and "config advice" are both `Retrying will not succeed; proceed without this result.` "Runtime advice" is `You may retry or proceed without this result.` "Cancelled advice" is `The run was cancelled.`

### R1 — One result format for every `call_agent` outcome

- **`ok`:** the content is the sub-agent's text, byte-identical to today, with `IsError` false.
- **Every other cause:** `IsError` is true, and the content is the D1 line with the advice for its cause. On `ceiling`, D1's partial text follows. `CallID` is the call's ID in every case.
- No result uses the `call_agent error:` prefix or the cause-less `failed - ` wrapper any more.
- A sub-agent failure stays a tool result only. The top-level plain-text handling, the `--json` schema, the top-level error/cause mapping and the exit-code mapping are unchanged. Only the requested tool-result JSON values change: `tool_call_details[].output`/`.is_error` for `--json`, and `messages[].tool_results[].content`/`.is_error` for prebuilt-history calls (`messages[].tool_results[]` is a second existing projection of the same values). The schema, output handling and the top-level error/cause mapping are unchanged.
- **Acceptance.**
  - A table-driven test drives one call per cause through `CallAgent` and asserts the whole content and `IsError`. It covers `ok`, `config`, `runtime`, `ceiling` (with and without partial text) and `cancelled`.
  - The approved Bedrock parity rewrites (R9):
    - every nested failure row of `bedrockParityFailure` expects today's exact text with `(cause: runtime)` after `failed`;
    - the `cancellation_after_request` row (`pkg/runner/bedrock_parity_test.go:861`) expects `Error: sub-agent "parity-nested" failed (cause: cancelled) - context canceled. The run was cancelled.`

    The assertion is at `pkg/runner/bedrock_parity_test.go:932`. The row table may carry cause and advice per row, and the main-path rows are unchanged.
  - Checks that need no change: `parityNestedFailureNamesAgent` (`pkg/runner/bedrock_parity_test.go:527-532`) and the `empty_nested_task` check (`pkg/runner/bedrock_parity_test.go:625`) still pass unchanged.

### R2 — Every failure maps to a cause by its kind

Each failure gets the cause below, chosen as D9 describes. Its detail is today's text unless D3 or D8 says otherwise.

| Failure | Cause | Detail |
|---|---|---|
| `agent` argument empty | `config` | `"agent" argument is required` |
| `task` argument empty | `config` | `"task" argument is required` |
| Agent not in `sub_agents` | `config` | `agent "X" is not in this agent's sub_agents list` |
| Depth limit (no remaining depth) | `ceiling` | `maximum sub-agent depth (N) reached` (D5) |
| Agent load or validation error | `config` | D8 |
| Malformed model | `config` | `invalid model for agent "X": …` |
| Workdir, files or skill resolution | `config` | D8 |
| Missing key or region | `config` | today's `provider.Open` text |
| Unknown provider or constructor failure | `runtime` | `failed to create provider for agent "X": …` (path-free, as today) |
| Unresolvable tool | `config` | `failed to resolve tools for agent "X": …` (R6) |
| MCP config error (unset header variable, unsupported transport, tool collision) | `config` | today's nested MCP text |
| MCP connect or list failure, live context | `runtime` | today's nested MCP text |
| Config dir lookup and any other failure | `runtime` | today's text |
| Provider call, any error category, live context | `runtime` | today's text |
| Max turns | `runtime` | `agent exceeded maximum conversation turns (N)` |
| Budget spent before the first call | `ceiling` | `budget exceeded before first LLM call` |
| Budget spent before tools or a later turn | `ceiling` | `budget exceeded`, plus partial text (R4) |
| Runtime failure at an `endedCause` site after a passed deadline (004 D4: provider call, MCP connect or list; deadline wins a race with a cancel) | `ceiling` | today's error text, plus partial text if any (R5) |
| Runtime failure at an `endedCause` site after a cancel with no passed deadline (004 `endedCause`) | `cancelled` | today's error text (R5) |

- **Check order is unchanged:** agent, task, allow-list, depth, then load, model, workdir, files, config dir, skill, provider, tools, MCP and the loop.
- **Acceptance.** A table-driven test reaches every row through `CallAgent`, except the defensive tool-resolve row (R6), and asserts the `(cause: …)` text and the advice. Rewritten existing tests may serve. `TestClassifyConnectError` and `TestEndedCause` stay unchanged.

### R3 — Bad arguments and the depth limit use the line

- **Bad arguments.** An empty agent, an empty task, or an agent not in `sub_agents` gives the `config` line with the config advice. An empty name renders as `""` (D2).
- **Depth limit.** The depth limit gives the D5 `ceiling` line.
- All four are rejected before any load and before any provider request, as today.
- **Acceptance.** The approved rewrites:
  - `TestExecuteCallAgent_EmptyAgentName` (`internal/agentrun/call_agent_test.go:26-48`) expects `Error: sub-agent "" failed (cause: config) - "agent" argument is required. Retrying will not succeed; proceed without this result.`
  - `TestExecuteCallAgent_EmptyTask` (`internal/agentrun/call_agent_test.go:50-69`) expects `Error: sub-agent "helper" failed (cause: config) - "task" argument is required. Retrying will not succeed; proceed without this result.`
  - `TestExecuteCallAgent_AgentNotAllowed` (`internal/agentrun/call_agent_test.go:71-90`) expects `Error: sub-agent "unknown" failed (cause: config) - agent "unknown" is not in this agent's sub_agents list. Retrying will not succeed; proceed without this result.`
  - `TestExecuteCallAgent_DepthLimitReached` (`internal/agentrun/call_agent_test.go:92-180`) changes the text only:
    - the `fixture` subtest (`internal/agentrun/call_agent_test.go:109`) expects `Error: sub-agent "helper" failed (cause: ceiling) - maximum sub-agent depth (3) reached. Retrying will not succeed; proceed without this result.`;
    - the `run max_depth 1` subtest (`internal/agentrun/call_agent_test.go:176`) expects the same line for agent `g` with N 1.
  - Every other assertion in these tests (`IsError`, `CallID`, request counts, offered tools) is unchanged.
  - B1 items 6 and 7 extend the coverage to every check-order row and to N 0, 2 and 5.

### R4 — A budget `ceiling` is an error with its partial text

- A Nested Run that the budget stops gives `IsError` true. That covers before tools and before a later turn, from its own budget or an ancestor's.
- Its content is the `ceiling` line with detail `budget exceeded` and the ceiling advice. D4's partial text follows as `Partial result:`.
- A Nested Run whose budget was spent before its first call gives the `ceiling` line with no partial text.
- A run that ends with a final reply stays `ok` (D7).
- Memory behaviour is unchanged (006).
- **Acceptance.**
  - P6-approved rows of `TestCallAgent_BudgetAfterResponse`:
    - `stop before tools` gives `Error: sub-agent "h" failed (cause: ceiling) - budget exceeded. Retrying will not succeed; proceed without this result.\nPartial result:\nreading`, with `IsError` true and 1 request;
    - `budget check before a later turn` gives the same with `Delegating` and 2 requests;
    - the memory check keeps the raw text in its own field (`internal/agentrun/nested_result_test.go:421-427`).
  - The other P6 budget rows: `TestCallAgent_BudgetBeforeFirstCall` and sibling B of `TestRun_NestedBudgetSiblings`.
  - B1 items 2, 3, 4 and 8.
  - A new test shows that nonempty partial text — including whitespace-only text — is rendered verbatim, and that an empty partial text omits the `Partial result:` block.
  - Through `runner.Run` with `Options.JSON` and prebuilt `Options.Messages`, a sub-agent the budget stops emits both projections in one run: decode the exact emitted stdout and require, for a fixture bounded under the existing 1024-byte truncation threshold (`pkg/runner/run.go:20,108`), the complete expected ceiling line plus the exact partial text with `is_error: true` for the matching call in both `tool_call_details[].output` and `messages[].tool_results[].content` with the bounded fixture required to emit both projections (`pkg/runner/run.go:79-98`, `pkg/runner/run.go:255-270`, `pkg/runner/result.go:107`, `pkg/runner/messages.go:33,58,70`). Assert this separately from the library outcome. Separate from nested-only runs, under the nested path the call failure produces no runner error and no CLI budget-exit path; a top-level budget spent yields the library `BudgetExceededError` (`pkg/runner/run.go:92-95`) and CLI exit 4 (`cmd/run.go:223-229`). Only the requested tool-result JSON values change.

### R5 — Deadline and cancel causes reach the text

- The `call_agent` result shows the cause 004 already assigns, at the same sites as 004's `endedCause`: provider-call and MCP connect or list failures at an ended context. Load, construction and other setup steps keep their causes. A passed deadline wins a race with a cancel.
  - A runtime failure after a passed deadline gives the `ceiling` line with the ceiling advice and today's detail. D4's partial text follows when the run had received a response.
  - A runtime failure after a cancel with no passed deadline gives the `cancelled` line with the cancelled advice and no partial text.
- 005 adds no classification (D6).
- **Acceptance.**
  - B1 item 1 (`TestRunNested_ContextEndCauses` text rows). Its `deadline passes during a tool` row shows the partial text.
  - B1 item 5 and the P6 item `TestCallAgent_RetryWithinDeadline`.
  - The approved parity cancellation row.
  - A new test: a deadline that passes on the second turn, with the provider call of the second turn explicitly failing under the expired context (the turn loop's `endedCause` site), yields `Partial result:` with the first response's text.
  - These pass unchanged:
    - `TestCallAgent_DeadlineFromTopLevel`, `TestCallAgent_ZeroTimeoutUsesParentContext`, `TestExecuteCallAgent_Timeout` and `TestExecuteCallAgent_APIError`;
    - `TestCallAgent_ExplicitLargerTimeoutNeverLoosens`, `TestCallAgent_OwnTimeoutTightens`, `TestRun_PerCallOnlyAtDirectParent` and `TestCallAgent_RetriesWithinOwnTimeout`;
    - `TestRun_ContextEndCauses` and the `pkg/runner` context-end tests.

### R6 — The tool-resolve path goes through the projection

- A sub-agent whose configured tools cannot be resolved gives the `config` line. Its detail is `failed to resolve tools for agent "X": <error>`, with the config advice and `IsError` true.
- It prints the D10 verbose line, and no provider request is made.
- **Acceptance.** TOML validation rejects unknown tools before this point, so public inputs cannot reach this path. A test therefore shows it at the narrowest level that can reach it: a `config` failure with that detail projects to exactly the line above. A review confirms that the resolve failure produces such a failure and no bare result.

### R7 — The verbose failure line gains the cause and prints once

- Under `--verbose` with a non-nil stderr, each non-`ok` `call_agent` result prints one failure diagnostic with the cause: `[sub-agent] <name> failed (cause: <cause>): <detail>` (D10).
- Rejections print it too, without a `Calling` line. Pre-existing unrelated `Calling` lines for non-rejections are preserved.
- An `ok` result prints today's `completed in` line. A `ceiling` with partial text prints no partial text and no completion diagnostic.
- The detail may contain newlines unless an approved source requires physical-line escaping. One failure diagnostic per failed call; the partial text and any completion diagnostic are not printed.
- A nil stderr prints nothing and never panics. Other `[sub-agent]` lines are unchanged.
- **Acceptance.**
  - The P6 rows of `TestCallAgent_BudgetBeforeFirstCall` and `TestCallAgent_VerboseFailureLineCount`: one matching failure diagnostic where there were two, with the new needle.
  - B1 item 3's verbose line.
  - A new table-driven test prints one failure diagnostic per failed call, including a bad-argument row and the empty-name row (`[sub-agent] "" failed (cause: config): "agent" argument is required`).
  - A multiline provider error detail produces exactly one failure diagnostic, preserves the detail's newlines, and preserves the prior `Calling` diagnostic when one was already emitted for the call. Not a physical-line count.

### R8 — Path-free nested setup details (P4)

- Every diagnostic in the D8 table follows D8. No diagnostic in that table shown to the parent contains a resolved filesystem path or OS file-error text. This is the P4/D8 privacy limit, scoped strictly to Axe's local load and resolution diagnostics enumerated in the D8 table: pass-through MCP connect/list error strings, provider errors and verbatim model success/partial text are not scrubbed.
- Top-level errors for the same failures keep today's text and exit code.
- **Acceptance.**
  - The P4-approved skill rows:
    - `TestCallAgent_SetupFailureText` `skill` (`internal/agentrun/nested_result_test.go:185-190`) expects exactly `Error: sub-agent "h" failed (cause: config) - failed to load skill for agent "h": skill not found. Retrying will not succeed; proceed without this result.`
    - `TestCallAgent_CheckOrder` `skill before provider open` (`internal/agentrun/nested_result_test.go:106-113`) expects the same exact text.
  - The `workdir` and `files` rows keep today's details inside the new line. Their reasons are already path-free.
  - New table-driven tests, one per reachable D8 row that today embeds a path, with the config dir and workdir under `t.TempDir()`:
    - an unreadable skill;
    - a skill directory without `SKILL.md`;
    - an unreadable agent TOML;
    - a configured workdir that does not exist with `files` set;
    - a `~/[` pattern under a set `HOME`.

    Each asserts the exact D8 detail, and that the content contains neither the temp root nor `HOME`.
  - The D8 directory-walk row is defensive and unreachable by the current resolver: it is not covered by a reachable run test. If its formatter is built, it is covered at the narrow typed-error boundary instead.
  - Existing top-level tests of these failures pass unchanged. One example is the `failed to load skill` row of the artifacts test (`internal/agentrun/artifacts_test.go:27`).

### R9 — Docs, CHANGELOG, anchors, ledger and gates

- **§Failure Handling** of `docs/design/sub-agent-pattern.md` (`docs/design/sub-agent-pattern.md:95-105`) states:
  - a failure never crashes the parent;
  - the line format, the four causes with their advice, and what each cause covers;
  - `Partial result:` on `ceiling`;
  - that rejected calls use the same line;
  - that Axe's local load and resolution diagnostics enumerated in the D8 table carry no Axe-resolved path or OS file-error text (the P4/D8 privacy limit); success text, partial text and remote error details (including pass-through MCP connect/list error strings and provider errors) are not scrubbed.

  Its examples are real 005 lines, and the `API timeout after 120s` example goes. No other section changes.
- **`docs/src/configuration/token-budget.md`** gets the D12 sentence.
- **`CHANGELOG.md`**, under `## [Unreleased]` / `### Fixed`:
  - `call_agent` failure results name their cause (`config`, `runtime`, `ceiling`, `cancelled`) and give per-cause advice, so a parent agent can tell a retryable failure from one that will not succeed. A sub-agent's missing argument, unknown agent and depth limit now use the same line.
  - A sub-agent stopped by the token budget now returns an error result with its partial text after `Partial result:`. Previously it returned a successful result. It shows `is_error: true` in `--json` `tool_call_details` and to tool observers.
  - Sub-agent setup failures enumerated in the D8 table no longer show Axe-resolved local file paths or OS file-error text to the parent agent: a missing or unreadable skill, files or workdir that cannot be resolved, and an agent config that cannot be read. `axe run` errors for the top-level agent are unchanged.
- **`CHANGELOG.md`**, under `### Changed`: the `--verbose` `[sub-agent] "X" failed` line shows the cause and prints once per failure.
- **Anchors and `TAGS.md`** per D12.
- **Docs acceptance.** `docs-lint` on the changed docs reports no findings. The `TAGS.md` discovery command finds every anchor, and each surface is registered.
- **Ledger.** Every test that pins a `call_agent` result or the verbose failure line is accounted for:
  - **Changed, approved by the record** (`054_agent_run_milestones.md:347-357`):
    - `TestExecuteCallAgent_EmptyAgentName`, `_EmptyTask`, `_AgentNotAllowed` and `_DepthLimitReached` (R3);
    - the Bedrock parity nested failure rows and the cancellation row (R1);
    - P6, the twelve 003-era assertions:
      1. `TestCallAgent_CheckOrder`, all rows; the long-name `wantLen` goes from 4161 to 8341.
      2. `TestCallAgent_SetupFailureText`.
      3. `TestCallAgent_MCPFailureText`.
      4. `TestCallAgent_BudgetBeforeFirstCall`.
      5. `TestCallAgent_BudgetAfterResponse`, two rows.
      6. `TestCallAgent_VerboseFailureLineCount`.
      7. `TestExecuteCallAgent_MaxTurnsConfigured`, now at `internal/agentrun/call_agent_test.go:765`.
      8. `TestExecuteCallAgent_NilGlobalConfigEnvOnly`.
      9. `TestExecuteCallAgent_SetupErrorText`.
      10. `TestRun_NestedBudgetSiblings`.
      11. `TestCallAgent_RetryWithinDeadline`.
      12. `nestedResultSuffix`.
    - P4, the skill rows of `TestCallAgent_SetupFailureText` and `TestCallAgent_CheckOrder` (R8).
  - **Changed, approved by the record (P8, Jaron 'I approve' 2026-12-01):** items 1–8.
  - **Passing unchanged** (traced against R1–R8):
    - `TestExecuteCallAgent_AgentNotFound` and `TestExecuteCallAgent_LocalDirPropagated` (substring `failed to load agent`);
    - `TestExecuteCallAgent_APIError` (runtime advice);
    - the prefix-and-detail checks of the deadline tests listed in R5;
    - `TestExecuteCallAgent_NestedRetry` and `TestExecuteCallAgent_MemoryEnabled_Error_NoEntryAppended` (`IsError` only);
    - the `own max_depth` row of `TestCallAgent_OwnCeilingsTighten`;
    - `TestCallAgent_MemoryWarnings` and `TestCallAgent_ToolCallsWithoutToolsCountAsDone`;
    - `TestRun_NestedPrintsNoTopLevelDiagnostics` and the `final response pushes the budget over` row (D7);
    - `TestRun_NestedBudgetWholeTree`, `TestRun_NestedBudgetParallelTotals`, `TestRun_SequentialCallTimersStartPerCall`, `TestRun_TopLevelDeadlineReachesDescendants` and `TestCallAgent_NoNestedDefaultDeadline` (`ok` results or causes only);
    - `TestRun_OmittedMaxDepthNeverTightens`, `TestRun_ExplicitLargerMaxDepthNeverLoosens` and `TestCallAgent_CallAgentWithoutToolsCountsAsDone`;
    - `TestEndedCause`, `TestRun_ContextEndCauses` and `TestClassifyConnectError`;
    - every success-path nested test in `internal/agentrun`, `pkg/runner` and `cmd`;
    - `TestRun_SubAgent_Error_PropagatesAsToolResult` (`cmd/run_test.go:1195`, final output only) and `TestIntegration_SubAgent_DepthLimit`;
    - `parityNestedFailureNamesAgent` and `empty_nested_task`;
    - the top-level observer and hook cancel tests.
  - **Comment-only edits** (D11) are listed by file and test.
- If implementation shows any further assertion must change, Factory stops and reports it (human checkpoint).
- **Execution evidence (preflight).** Interactive-only resume of 005 is the scope. Require and record a passing Factory preflight in the environment that will resume 005 before implementation starts. `factory-preflight` already passed with fetch at b42ee132 (005 checkpoint round 2); it did not run under factory-night. P9 remains open there and 006 remains parked.
- **Gates:**
  - `go test -race ./...`;
  - `golangci-lint run`;
  - `make apidiff`, with no `pkg/runner` change;
  - the `Makefile` `check` target (`Makefile:12`).
- **Focused runs while building:** `go test ./internal/agentrun -run 'TestCallAgent_|TestExecuteCallAgent_|TestRun_Nested|TestRunNested_'` and `go test ./pkg/runner -run 'TestBedrock_AWSRunParity'`.
- New tests are written first. Each new cause, advice, partial, verbose-once and path-free test must fail against `3b101ef`.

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
| Deadline passes during MCP connect or list | `ceiling`, today's detail, no partial text. Specifically: a runtime connect/list failure occurring under an already-ended context after the deadline passes, classified by the existing `endedCause` site (`internal/agentrun/nested.go:305-308`, `internal/agentrun/loop.go:155-171`); a successful setup or a config/setup-classification error does not become `ceiling`. |
| Deadline passes during load or provider construction | Unchanged causes: setup failures keep their causes; no blanket reclassification. |
| A runtime failure at an `endedCause` site (the provider call in the turn loop, or the nested MCP connect/list step) occurs after a passed deadline, e.g. a deadline passed while a tool ran and the next provider call fails under the elapsed context | `ceiling`, today's detail, the last response as partial text (D4). |
| Parent cancelled while siblings run in parallel | Each sibling whose provider-call or MCP connect/list runtime failure occurs at an ended context reports `ceiling` if the deadline passed, `cancelled` otherwise. Siblings that finished keep their result. |
| Provider timeout category while the context is live | `runtime` with the runtime advice (004 `endedCause`). |
| Load failure under an already-ended context | `config`. |
| Glob pattern written as `~/…` with bad syntax | Detail shows the pattern as written, never the expanded home path (D8). |
| Skill set to an absolute path that does not exist | `skill not found`, no path (D8). |
| A grandchild fails | Only its parent's tool result changes. The parent's own cause is unaffected. |
| Nil stderr with verbose on | Nothing printed, and the result is identical to the non-nil case. |
| Top-level run fails for any reason | Unchanged error, text and exit code. |

### Vertical slices and parallel work

Each slice is test-first (tdd skill). Fixtures use scripted fakes through the `Construct` seam or `testutil` mock servers.

1. **S1 — The line and its advice (R1, R2).**
   - Enabling work: one projection from cause, detail and partial text to the result and the verbose line. Every later slice renders through it.
   - Then every wrapped failure and the approved parity rows. This slice covers P6 items 1–3 and 7–9 and B1 items 1 (text) and 5.
2. **S2 — Bad arguments and the depth limit (R3).** The approved `call_agent_test.go` rewrites, P6's long-name row, and B1 items 6 and 7.
3. **S3 — Budget `ceiling` with partial text (R4).** P6 items 4, 5 and 10, and B1 items 2, 3, 4 and 8.
4. **S4 — Deadline partial text (R5, D4).** The failed loop's last response reaches the projection. This covers B1 item 1's `deadline passes during a tool` row and P6 item 11.
5. **S5 — Tool-resolve path (R6).**
6. **S6 — Verbose line once, with the cause (R7).**
7. **S7 — Path-free setup details (R8).**
   - Enabling work: the resolve and load steps let the nested adapter tell the D8 failure kinds apart by type. It enables S7 because D9 forbids reading message text.
   - Then the nested details, while top-level texts are kept.
8. **S8 — Docs, CHANGELOG, anchors and ledger (R9).**

**Parallelism.**
- S1 comes first, because S2–S7 render through it.
- S7's enabling work in `internal/resolve` and `internal/agent` is independent of S1–S6 and can run in parallel with them.
- S2–S7's edits to the nested entry and projection run one after another, in any order. Their tests can be written in parallel.
- S8's docs text can be drafted in parallel once R1–R8 are settled. Its ledger runs last.
