# Milestone 003: `call_agent` runs inside `agentrun`, with one engine

## Context & Constraints

### Scope

This spec covers milestone 003 of [the milestone record](054_agent_run_milestones.md) (`054_agent_run_milestones.md:448-457`). Its outcome, verbatim:

- Nested Runs recurse through `agentrun`.
- `tool.ExecuteCallAgent`, `ExecuteOptions` and `runConversationLoop` are deleted.
- The dispatch order and MCP error classification are written once.
- Sub-agents gain `response_format` and parallel tool calls, documented as bug fixes.
- The `GLOSSARY.md` sentence is added.
- The no-tools-sent rule is kept.
- Acceptance: the approved 003 rewrites are applied.

The approved 003 rewrites are exactly two (`054_agent_run_milestones.md:345-346`):

- `internal/tool/tool_test.go:805` (`TestExecuteCallAgent_MaxTurnsConfigured`): the nested-only max-turns text is replaced by the merged loop's wording.
- `pkg/runner/max_turns_option_test.go:191` (`TestMaxTurnsOption_SubAgentNotInherited`): the negative check is updated to the new max-turns wording, so it does not pass vacuously.

**Human checkpoint (settled).** If any other assertion that pins current behaviour would have to change, Factory stops the milestone and reports it instead of rewriting (`054_agent_run_milestones.md:338`).

This milestone merges two engines. Apart from the behaviour the outcome names (`response_format`, parallel tool calls, the max-turns wording), every observable result of `runner.Run`, `axe run` and a `call_agent` tool call stays as it is today. That covers the parent-facing `call_agent` result text and `IsError`, requests sent to providers and MCP servers, files written (memory, artifacts), exit codes, stdout, `--json` and pinned stderr lines.

Out of scope. Preserve today's behaviour at these boundaries:

- **004 (Ceilings).** Nested timeout, depth and token budget keep today's rules: the top-level `sub_agents_config.timeout` at every depth, no nested 120s default, the top-level max depth with a sub-agent's own `max_depth` ignored, one shared budget tracker with a sub-agent's own `budget.max_tokens` ignored, the `call_agent error: maximum sub-agent depth (N) reached` rejection, and no `cancelled` cause.
- **005 (Nested Outcome cause text).** No `(cause: …)` text, no per-cause advice, no `Partial result:`. The `call_agent error: …` validation texts, the tool-resolve path, and the partial-text-as-success result on budget exhaustion stay as they are. The verbose `[sub-agent] "X" failed` line does not gain the cause. §Failure Handling of `docs/design/sub-agent-pattern.md` is unchanged.
- **006 (Artifacts and memory at every depth).** Nested runs create no artifact directory and never touch `AXE_ARTIFACT_DIR`. First-level sub-agents keep writing into the parent's directory and tracker with the parent's `default_write`, and deeper sub-agents get none. Nested memory warnings stay `--verbose`-only and keep the `[sub-agent]` prefix. A nested run that ends on an exhausted budget with text still saves memory, as today.
- Parked item P3 (negative `--max-tokens`) is not decided here. B1 is settled for 003 by D-AG8: top-level behaviour for a negative value is unchanged.
- Candidates 3 to 6 and the drift items under "Out of scope" in the milestone record (`054_agent_run_milestones.md:309-320`).

No `.mem/` corpus exists, so no project memory record needs updating. Where this document and the source disagree, the source wins.

### Codebase today (verified at HEAD `339fcd5`)

HEAD `c8279e4` adds only this spec on top of `339fcd5`.

"Today" means commit `339fcd5`. Milestone 002 is complete. Its last code commit is `39acf46`, and the later commits change only `docs/plans/`.

**Top-level engine (`internal/agentrun`, built in 002).**

- **Entry points.** `Run` (`internal/agentrun/run.go:26`) and `Plan` (`internal/agentrun/plan.go:10`) share `prepare` (`internal/agentrun/prepare.go:64`).
- **What `prepare` does, in order.** It searches the extra `AgentsDirs` first, then the process cwd (`internal/agentrun/prepare.go:77-81`). It loads global config (`internal/agentrun/prepare.go:137-140`). On a live run it sets up artifacts (`internal/agentrun/prepare.go:148-158`) through `setupArtifacts`, which creates the directory, sets `AXE_ARTIFACT_DIR` and later unsets it (`internal/agentrun/prepare.go:293-355`). It reads stdin when there are no pre-built messages (`internal/agentrun/prepare.go:180-197`). It loads memory and always prints unprefixed warnings (`internal/agentrun/prepare.go:202-226`). It resolves the timeout (Spec, then TOML, then 120) (`internal/agentrun/prepare.go:246-253`) and the max depth (own value, else 3) (`internal/agentrun/prepare.go:259-262`).
- **`Run`, in order.**
  1. Sets the deadline (`internal/agentrun/run.go:39-40`).
  2. Opens the provider with the overrides and `Construct` (`internal/agentrun/run.go:44-59`).
  3. Builds the request, with `response_format` when set (`internal/agentrun/run.go:80-96`).
  4. Resolves the built-in tools, then appends `call_agent` (`internal/agentrun/run.go:104-116`).
  5. Connects MCP (`internal/agentrun/run.go:118-124`).
  6. Decides whether to stream (`internal/agentrun/run.go:127-130`) and prints the verbose header (`internal/agentrun/run.go:133-160`).
  7. Runs single-shot when no tools are sent (`internal/agentrun/run.go:194-227`), with no budget check before the call. Otherwise it runs the turn loop (`internal/agentrun/run.go:228-379`), which checks the budget before each call (`internal/agentrun/run.go:256-259`) and gives the max-turns failure `agent exceeded maximum conversation turns (N)` (`internal/agentrun/run.go:360-362`).
  8. Prints the `budget exceeded: used X of Y tokens` line (`internal/agentrun/run.go:214`, `internal/agentrun/run.go:364-366`).
  9. Sets cause `ceiling` when the tracker is exceeded (`internal/agentrun/run.go:382-385`) and saves memory only when the cause is ok (`internal/agentrun/run.go:391-394`).
- **One run-state value.** The per-run `runState` (`internal/agentrun/dispatch.go:36-52`) feeds `executeToolCalls` (`internal/agentrun/dispatch.go:57`).
  - Hook decisions come first. Then the dispatch closure routes MCP → `call_agent` → registry (`internal/agentrun/dispatch.go:127-143`), sequentially or in parallel (`internal/agentrun/dispatch.go:145-173`).
  - `call_agent` goes to `tool.ExecuteCallAgent` with a `tool.ExecuteOptions` that is built from the run state (`internal/agentrun/dispatch.go:65-82`).
    - It passes only the first `AgentsDirs` entry (`internal/agentrun/dispatch.go:60-63`).
    - It passes the parent's own `allowed_hosts`, artifact directory, tracker and `default_write` setting, all from the parent (`internal/agentrun/dispatch.go:78-81`).
- **MCP.** `connectMCP` (`internal/agentrun/mcp.go:20`) classifies connect failures by `errors.Is(envinterp.ErrUnsetEnv)` *or* by the substrings `environment variable` and `unsupported MCP transport` (`internal/agentrun/mcp.go:38`). A list failure reads `failed to list tools from MCP server %q` (`internal/agentrun/mcp.go:48`).
- **Imports.** `agentrun` imports `internal/tool` (`internal/agentrun/run.go:16`), so `internal/tool` must never import `internal/agentrun`.

**Nested engine (`internal/tool/tool.go`).**

- **Options.** `ExecuteOptions` has 16 fields (`internal/tool/tool.go:30-47`). `ParentModel` is set but never read, and `MCPRouter` is overwritten with the sub-agent's own router (`internal/tool/tool.go:333-335`).
- **`ExecuteCallAgent` (`internal/tool/tool.go:91`), in order.**
  1. Validates the arguments (`internal/tool/tool.go:97-129`) and the depth (`internal/tool/tool.go:131-138`).
  2. Prints the verbose `[sub-agent] Calling` line (`internal/tool/tool.go:140-147`).
  3. Loads the sub-agent from `BuildSearchDirs(AgentsDir, AgentsBase)` (`internal/tool/tool.go:151-156`) and checks its model early (`internal/tool/tool.go:158-162`).
  4. Inherits the parent's allowed hosts when the sub-agent's own list is nil (`internal/tool/tool.go:164`).
  5. Resolves the workdir with no override, then the files, config dir and skill (`internal/tool/tool.go:167-185`).
  6. Loads memory with `[sub-agent]` warnings printed only under `--verbose` (`internal/tool/tool.go:189-217`).
  7. Uses the parent's global config, or an empty one when it is nil (`internal/tool/tool.go:219-224`).
  8. Opens the provider with no overrides and no `Construct` seam, from the model and `[retry]` only (`internal/tool/tool.go:228-239`).
  9. Builds the user message `Task: …` with `\n\nContext:\n…` added only when the context is not blank (`internal/tool/tool.go:241-247`).
  10. Builds a request without `response_format`, which the request literal leaves out (`internal/tool/tool.go:256-265`).
  11. Puts `call_agent` *before* the resolved built-ins (`internal/tool/tool.go:267-286`). A tool-resolve failure returns plain text with no `Error: sub-agent` wrapper and no verbose failure line (`internal/tool/tool.go:279-283`).
  12. Connects MCP with no `[mcp]` verbose lines (`internal/tool/tool.go:288-320`).
  13. Sets a deadline only when `Timeout` > 0, after MCP connects (`internal/tool/tool.go:322-330`).
  14. Runs `runConversationLoop` and prints the verbose failure line itself (`internal/tool/tool.go:336-344`).
  15. Saves memory whenever the loop returned no error (`internal/tool/tool.go:346-360`).
  16. Prints the verbose `completed` line (`internal/tool/tool.go:362-372`).
- **`runConversationLoop` (`internal/tool/tool.go:377`).**
  - It checks the budget before *every* call, including the first and including single-shot. With no earlier response it fails `budget exceeded before first LLM call`; otherwise it returns the last response as success (`internal/tool/tool.go:385-391`).
  - The no-tools-sent rule is at `internal/tool/tool.go:409-412`.
  - A budget exceeded after a tool-call response returns that response as success (`internal/tool/tool.go:414-417`).
  - Tool calls are dispatched one at a time (`internal/tool/tool.go:428-452`). Grandchildren get options with no artifact fields, the parent's `AllowedHosts`, and the same `Timeout` and `MaxDepth` (`internal/tool/tool.go:433-447`).
  - The max-turns failure reads `sub-agent exceeded maximum conversation turns (N)` (`internal/tool/tool.go:462`).
- **`dispatchToolCall` (`internal/tool/tool.go:465-488`)** is the second dispatch implementation.
- **`errorResult` (`internal/tool/tool.go:491-500`)** prints the verbose failure line and wraps the detail as `Error: sub-agent %q failed - %s. You may retry or proceed without this result.` On a loop failure the verbose line is printed twice: once at `internal/tool/tool.go:340`, then again inside `errorResult`.
- **Anchors.**
  - `@anchor:provider:configuration` sits on the nested `Open` call (`internal/tool/tool.go:227`).
  - `@anchor:provider:policy` sits on the nested cache choice (`internal/tool/tool.go:250`).
  - The main path's `Open` anchor is `internal/agentrun/run.go:43`.

**Callers of the old engine outside `internal/tool`.**

- `dispatch.go` (`internal/agentrun/dispatch.go:133`).
- The Bedrock parity helper `parityNested` (`pkg/runner/bedrock_parity_test.go:131-141`). Every nested parity row uses it, including the P1-approved failure rows (`pkg/runner/bedrock_parity_test.go:925-935`).
- A comment in `internal/tool/registry.go:94`.

**Adapter.** `runner.Run` builds the `Spec` in `specFromOptions` (`pkg/runner/run.go:138`) and calls the engine with a nil constructor (`pkg/runner/run.go:23-24`). No 003 change is needed there.

**Docs.**

- `GLOSSARY.md:11` already says the three entry points are adapters into the same Agent Run.
- `TAGS.md:17-18` describe the `provider` and `agentrun` surfaces.
- `AGENTS.md:44` lists `internal/tool/tool.go` as an execution file.
- `docs/src/tools/built-in.md:46` already claims that parallel tool calls apply to sub-agent calls.
- The CHANGELOG `[Unreleased]` section has a `### Fixed` list (`CHANGELOG.md:17-31`).

### Behaviour inventory: top level, nested today, and in 003

| # | Behaviour | Top level today | Nested today | In 003 |
|---|---|---|---|---|
| 1 | `params.response_format` | sent (`internal/agentrun/run.go:91-96`) | never sent (`internal/tool/tool.go:256-265`) | **nested sends it** (bug fix) |
| 2 | Several tool calls in one turn | parallel per own `sub_agents_config.parallel`, default true (`internal/agentrun/dispatch.go:145-173`) | always sequential (`internal/tool/tool.go:428-452`) | **nested follows its own setting** (bug fix) |
| 3 | Max-turns detail | `agent exceeded maximum conversation turns (N)` | `sub-agent exceeded maximum conversation turns (N)` | **nested uses the top-level wording** inside the unchanged wrapper (approved rewrites) |
| 4 | MCP connect classification | type or substring (`internal/agentrun/mcp.go:38`) | not visible | classified once, type checks first, then today's text match as a compatibility fallback (D9/D-AG7); top-level cause and exit code unchanged; nested result text unchanged |
| 5 | Dispatch MCP → `call_agent` → registry | `internal/agentrun/dispatch.go:127-143` | `internal/tool/tool.go:428-452`, `internal/tool/tool.go:465-488` | **one implementation** |
| 6 | Streaming | `Spec.Stream` or TOML `stream` | never | unchanged: nested never streams, whatever its TOML says |
| 7 | Hook and observer | top level | none | unchanged |
| 8 | No-tools-sent rule | single-shot (`internal/agentrun/run.go:194`) | `internal/tool/tool.go:409-412` | unchanged at every depth |
| 9 | Budget check before the first call | none in single-shot | always (`internal/tool/tool.go:386-391`) | nested unchanged; top level unchanged (D-AG8) |
| 10 | Budget exhausted after a response | cause `ceiling` | that response's text as success, memory saved | unchanged (005, 006) |
| 11 | `budget exceeded: used …` stderr line | printed | never | unchanged |
| 12 | Verbose header, `[turn N]`, `Duration`/`Tokens`/`Cache`/`Stop`, `[mcp]` lines | printed | never | unchanged: never for nested |
| 13 | Memory warnings | always, unprefixed | `--verbose` only, `[sub-agent] Warning: …` | unchanged (006) |
| 14 | Memory task text | prompt, stdin, default or first pre-built message | `Task: …[\n\nContext:\n…]` | unchanged |
| 15 | Global config | loaded per run | the parent's; nil → empty | unchanged |
| 16 | Stdin | read when no pre-built messages | never read | unchanged |
| 17 | Agent lookup | `AgentsDirs`, then cwd | first `AgentsDirs` entry, then the parent's workdir | unchanged (settled "unchanged on purpose") |
| 18 | Workdir | `Spec.Workdir`, then TOML | TOML only (process cwd when unset) | unchanged |
| 19 | Deadline | Spec, then TOML, then 120s, set before `Open` | top-level `sub_agents_config.timeout` at every depth, 0 = none, own `timeout` ignored, set after MCP connects | unchanged (004) |
| 20 | Max depth | own value, else 3 | top-level value; own ignored; checked on entry | unchanged (004) |
| 21 | Budget tracker | own | the top-level tracker, shared | unchanged (004) |
| 22 | Artifacts | resolved, created, `AXE_ARTIFACT_DIR` set and cleaned up | none created; first level uses the parent's dir, tracker and `default_write`; deeper get none | unchanged (006) |
| 23 | `allowed_hosts` | own | own if non-nil, else the parent's effective list | unchanged |
| 24 | Provider setup | overrides, `Construct`, raw construct errors | no overrides, path-free `SafeMessage` construct errors | texts unchanged; `Construct` reaches nested runs (D4) |
| 25 | Request tool order | built-ins, `call_agent`, MCP | `call_agent`, built-ins, MCP | unchanged per depth (D6) |
| 26 | Token totals and retry attempts in `Result` | own run only | not reported | unchanged |
| 27 | Verbose `[sub-agent] "X" failed` line | — | printed twice on a loop failure | unchanged: still printed twice (D7; 005 owns failure text) |

### Settled decisions (milestone record; not re-evaluated)

From **Agent Run module (t3)** (`054_agent_run_milestones.md:169-210`):

- `call_agent` lives inside `agentrun`, because the module recurses into itself. It reads only the text and the cause. `internal/tool` keeps only the `call_agent` definition.
- The module owns MCP connect, merge and error classification, by error type rather than substring. It owns the dispatch order MCP → `call_agent` → registry, written once. The 19-parameter `executeToolCalls` and `ExecuteOptions` collapse into one run-state value.
- Unchanged on purpose: a sub-agent with no `workdir` runs in the process cwd, and agents are looked up from different bases at the top and nested levels. Dry run stays top-level only and runs before credentials.
- Nested runs never stream. Hook and observer are top-level only. `[sub-agent]` verbose diagnostics stay on stderr.
- The merged loop keeps the rule that a reply with tool calls when no tools were sent counts as done.

From **Standing decisions**, **Rejected approaches**, **Constraints** and **-ilities**:

- Every behaviour change is a documented bug fix with its own CHANGELOG entry under bug fixes, and needs no opt-in key. The Agent Run module is internal: no new `pkg/runner` exports and no exported outcome type. ToolHook with `sub_agents` stays a `ConfigError`.
- Rejected, settled: temporary switches that keep today's nested `response_format` and parallel-tool behaviour during the merge (`054_agent_run_milestones.md:304`); nested streaming (`054_agent_run_milestones.md:305`); saving partial results to memory on `ceiling` as a *new* rule (that change belongs to 006).
- Gates: `go test -race ./...`, `golangci-lint run`, `make apidiff` (no change to `pkg/runner`).
- Docs for 003: the `GLOSSARY.md` Agent Run sentence "`agentrun` is the single module behind the `axe run`, `Run`, and `call_agent` adapters." (`054_agent_run_milestones.md:389`).
- Stability: concurrent `runner.Run` calls stay race-free under `go test -race`. Retries: a Nested Run's retries never exceed its own deadline (`054_agent_run_milestones.md:422`).
- Factory builds test-first in vertical slices.

From **Test inventory (t7)**: the Move, Stay and Duplicate groups and the approved-rewrite table (`054_agent_run_milestones.md:323-353`). From the 002 spec, D9 left these for 003 or later: the 7 `pkg/runner` sub-agent Move tests, the 34 `cmd` and 15 `internal/tool` Move tests, and the 16 Duplicates (`054_agent_run_002_spec.md:102`).

### Decisions (Factory, 2026-11-29)

- **D1 — Why 003 changes only the named behaviour.** Later milestones' outcomes assume today's nested behaviour still exists when they start:
  - 005 introduces `Partial result:` on a `ceiling` and moves the tool-resolve path into the projection (`054_agent_run_milestones.md:471`, `054_agent_run_milestones.md:259`);
  - 006 makes memory warnings print at every depth and saves memory only on `ok` (`054_agent_run_milestones.md:483`).

  So rows 9–23 of the inventory keep today's behaviour in 003. None of them follows unavoidably from one engine, because each one is either an input to the nested run (rows 15–23) or how the `call_agent` adapter projects the Outcome (rows 10, 13). The rejected "temporary switches" approach is about keeping nested `response_format` and sequential tools. It is not a reason to pull 004–006 changes into 003.
- **D2 — What the projection reads.** The `call_agent` adapter reads only the Outcome's text, its cause, and the failure's detail text. The record's `Outcome` holds "text, cause …, the underlying error" (`054_agent_run_milestones.md:183`), so reading the failure detail stays within what the record puts on the Outcome. The detail is needed because today's per-failure wording (R5) must survive until 005 rewrites the line. It reads no tokens, tool calls, artifacts or messages.
- **D3 — The nested run's inputs come from its parent, not from `runner.Options`.** A nested run is the same engine entered through `call_agent`. It takes these from the parent's run state: the allowed agents, the parent's depth and the top-level max depth, the top-level `sub_agents_config.timeout`, global config, verbose and stderr (nil = nothing printed), the shared budget tracker (nil = no limit, as the nil guards at `internal/tool/tool.go:386` and at `internal/tool/tool.go:415` do today), the first `AgentsDirs` entry and the parent's workdir, the parent's effective allowed hosts, and the artifact routing of row 22. Its seed is the task and context, never stdin. No `runner.Options` field, other than the constructor seam below, reaches a nested run (unchanged: tests `TestTools_SubAgentNotInherited`, `TestMCPServers_SubAgentNotInherited`, `TestMaxTurnsOption_SubAgentNotInherited`). The `Spec`-to-`Options` mapping is unchanged.
- **D4 — The constructor seam reaches nested runs.** `Spec.Construct` is passed to every nested run, so `agentrun` tests can script parent and child with fakes. `runner.Run` passes a nil constructor (`pkg/runner/run.go:23-24`), so real runs are unaffected. No existing test passes a constructor together with a sub-agent fixture.
- **D5 — One run-state value and one nested entry.** `tool.ExecuteOptions` has no successor in `internal/tool`. The run-state value in `agentrun` carries what a nested call needs. `agentrun` exposes one entry that runs a single `call_agent` tool call on behalf of a parent and returns the tool result. Dispatch uses this entry, and so do tests in `pkg/runner` (the Bedrock parity helper) and in `internal/agentrun`. It is exported only within this module (`internal/`), never from `pkg/runner`. Its name and shape are left to the implementer, within R1–R5.
- **D6 — Request tool order stays per depth.** Nested requests keep `call_agent` before the built-ins. Top-level requests keep the built-ins before `call_agent`. Tool order is wire-visible and affects the provider's cache prefix. No milestone decides to change it, so per D1 it is kept.
- **D7 — The verbose failure line keeps today's duplicate (orchestrator decision D-AG10).** On a nested run failure after the conversation loop starts, the `[sub-agent] "X" failed: …` line is printed twice under `--verbose`, as today (`internal/tool/tool.go:340`, then `internal/tool/tool.go:492-494`). Every other wrapped failure prints it once, as today. 003 makes no behaviour change here; 005 owns the failure text and line.
- **D8 — Test moves in 003.**
  - These tests call deleted functions, so they move to `internal/agentrun`: the 21 `internal/tool/tool_test.go` tests that call `ExecuteCallAgent` or `dispatchToolCall`, and the 6 tests in `internal/tool/call_agent_open_test.go`.
    - The 21 are the 15 Move tests, `TestExecuteCallAgent_Success` (inventoried as Stay "moved next to the adapter"), and the 5 Changing tests.
    - The 6 `call_agent_open_test.go` tests were added in 001 and are not inventoried.
  - `TestCallAgentTool_Definition`, `TestCallAgentTool_EmptyAgents`, `TestEffectiveAllowedHosts` (`tool.EffectiveAllowedHosts` stays in `internal/tool` and `agentrun` calls it) and `TestToolVerboseLog` stay in `internal/tool` with byte-identical bodies (the two comment-only edits in R8 are allowed).
  - These stay byte-identical in their files, apart from the two approved rewrites and the parity helper's call: the 7 `pkg/runner` sub-agent tests, the 34 `cmd` Move tests and the 16 Duplicates. They are the end-to-end guard that the merge preserves nested behaviour through `runner.Run` and `axe run`. The milestone record assigns no milestone to their move or removal, so this spec leaves them in place.
- **D9 — MCP classification written once, type first (as amended by D-AG7).**
  - Config errors, checked by type first:
    - an unset header variable (`errors.Is(…, envinterp.ErrUnsetEnv)`);
    - an unsupported transport, recognised by its own error type in `internal/mcpclient`, which keeps the text `unsupported MCP transport %q`.
  - After the type checks, today's text match keeps any remaining connect failure that mentions `environment variable` or `unsupported MCP transport` a config error. Every other connect failure, and every list failure, is a runtime error. A register failure stays a config error. Causes and exit codes are therefore unchanged for every input.
  - **Amended by the orchestrator (decision D-AG7, COMPATIBILITY.md:15 "existing exit codes are not removed or changed in v1"; the record resolves the same conflict for unknown providers in COMPATIBILITY's favour).** Classification is written once and checks the error types first. Today's text match (`environment variable`, `unsupported MCP transport`) stays as a compatibility fallback after the type checks, so every input keeps today's cause and exit code. No CHANGELOG entry for MCP classification.
  - Unsupported transports are already rejected when the agent loads (`internal/agent/agent.go:266-267`), so at connect time that check is defensive.
- **D10 — Anchors.** The nested `provider:configuration` and `provider:policy` anchors (`internal/tool/tool.go:227`, `internal/tool/tool.go:250`) are not kept as separate tags, because their code no longer exists. The one `Open` call and the one cache-choice resolution in `agentrun` each carry one anchor whose context covers Main and Nested runs (path-free nested setup text). The nested entry carries `@anchor:agentrun:integration` with the purpose "project a Nested Run's Outcome onto the `call_agent` tool result". `TAGS.md` updates the `agentrun` meaning to include `call_agent`, and the `provider` meaning so it no longer describes a separate nested setup call.
- **D11 — Required doc updates (standing authorization: required doc update).**
  - `GLOSSARY.md` gains the 003 sentence in the Agent Run entry.
  - `AGENTS.md:44` describes `internal/agentrun` as the engine for top-level and nested runs, and `internal/tool/tool.go` as the `call_agent` definition.
  - The `internal/tool/registry.go:94` comment names `agentrun` instead of the deleted function.
  - `docs/design/sub-agent-pattern.md` is not changed in 003: the docs table gives it to 004 and 005, and no statement in it becomes false in 003.
  - User docs need no change: `docs/src/tools/built-in.md:46` already describes parallel calls in sub-agents.

### Blockers

- **B1 — The top-level response to a negative `MaxTokens` (P3). Resolved by the orchestrator for 003 (decision D-AG8): not decided here; it stays parked as P3 for Jaron. 003 keeps today's top-level behaviour for a negative value exactly (one request then exit 4 without tools; the existing nil dereference with tools), applies the before-first-call check to Nested Runs only, and adds no CHANGELOG entry for it. R6 is complete on that basis.** Original record:

  > **Question.** When merging the engines, may 003 adopt the P3 recommendation, rejecting a negative `Options.MaxTokens` (CLI `--max-tokens`) as a `ConfigError` (exit 2) with a CHANGELOG Fixed entry? Or must the top-level behaviour for a negative value stay exactly as it is?

  **Why it comes up.** The merged loop needs one rule for a budget that is already exhausted before the first call. Nested runs reach that state today (the tracker is shared) and must keep `budget exceeded before first LLM call` (R5). For the top level, the only way to reach it is a negative `MaxTokens`. Today that sends one request and then exits 4 when no tools are sent. With tools it panics (P3, `054_agent_run_milestones_parked.md:29-35`), which ends the process with Go's panic status 2.

  **Why the record does not answer it.**
  - Applying the nested rule to the top level would turn both of those into a no-request ceiling (exit 4 with empty output), which changes a user-visible exit status outside the 003 outcome.
  - Keeping the top level as it is needs depth-specific budget handling that preserves a panic.
  - P3 is parked as Jaron's decision.

  **Recommendation (superseded by D-AG8; kept for the record).** Adopt P3 in 003. A negative value becomes a `ConfigError` (exit 2, the same status the panic gives today). Then the top level can never start with an exhausted budget, and the "check before the first call" rule applies uniformly without changing any other top-level result.

  **Until answered (superseded by D-AG8, which makes this the final rule for 003).** R6 applies to nested runs only, and the top-level result for a negative `MaxTokens` must not change.

## Requirements

Requirement IDs are stable. "Nested result" means the `provider.ToolResult` returned for one `call_agent` tool call. "Unchanged" means byte-identical to today at `339fcd5`.

### R1 — One engine; the old nested engine no longer exists

- `call_agent` tool calls at every depth run a Nested Run through `internal/agentrun`. Nested runs recurse through the same entry.
- `tool.ExecuteCallAgent`, `tool.ExecuteOptions`, `runConversationLoop` and `dispatchToolCall` are deleted from `internal/tool`. `internal/tool` keeps `CallAgentToolName`, `CallAgentTool` and `EffectiveAllowedHosts`.
- `internal/tool` does not import `internal/agentrun`.
- **Acceptance.**
  - `go build ./...` passes.
  - `go list -deps ./internal/tool | grep -c internal/agentrun` prints `0`.
  - `git grep -n -E '\bExecuteCallAgent\b|\bExecuteOptions\b|\brunConversationLoop\b|\bdispatchToolCall\b' -- '*.go'` prints nothing. Test names such as `TestExecuteCallAgent_Success` do not match, because they have no word boundary before `Execute`.

### R2 — Dispatch and MCP are written once

- Every run, top-level or nested, dispatches tool calls through one implementation. The order is MCP tool → `call_agent` → built-in registry. Calls run sequentially when there is one call or the running agent's own `sub_agents_config.parallel` is false; otherwise they run in parallel. Results are returned in model order.
- Every run connects, lists and registers its MCP servers through one implementation, with the classification in D9. Top-level failure types and texts are unchanged (`failed to connect MCP server %q`, `failed to list tools from MCP server %q`, `failed to register MCP tools from %q`). The router closes when the run ends. Header values are never printed.
- **Acceptance.**
  - The moved and existing MCP tests pass unchanged (`TestMCPServers_*`, `TestToolHookMCP*`, `TestTools_MCPShadowingFollowsEffectiveList`).
  - A new classification test shows each case:
    - a wrapped `envinterp.ErrUnsetEnv` gives config;
    - the unsupported-transport error type gives config;
    - an error whose text contains `environment variable` but wraps neither still gives config (compatibility fallback, D-AG7);
    - an error whose text contains `unsupported MCP transport` but is not that type still gives config (compatibility fallback, D-AG7);
    - any other connect error gives runtime.
  - `internal/mcpclient/mcpclient_test.go` passes unchanged.

### R3 — Nested runs gain `response_format` and parallel tool calls (bug fixes)

- A nested run sends its own `params.response_format` (type and schema) exactly as a top-level run with the same TOML does, and sends no `response_format` when the key is unset.
- A nested run that gets several tool calls in one turn runs them concurrently unless its own `sub_agents_config.parallel` is false, and returns results in model order. The parallel setting is the sub-agent's own, not the parent's.
- **Acceptance (new tests, written first).**
  - Through the nested entry with a real provider against an HTTP mock, the first nested request body:
    - has `response_format` equal to what a top-level run sends, for `json_object`;
    - has it equal to what a top-level run sends, for `json_schema` with a schema;
    - has no `response_format` key when the key is omitted.
  - A nested run with two overlapping tool calls proves they overlap when `parallel` is omitted, and that they do not overlap when the sub-agent sets `parallel = false`. The test follows the overlap technique of `TestRun_ParallelCallsOverlap` (`internal/agentrun/dispatch_test.go`). A parent with `parallel = false` and a sub-agent with `parallel` omitted still overlaps in the sub-agent.

### R4 — Nested runs keep today's inputs and limits

Each item keeps today's behaviour (inventory rows 6, 7, 11, 12 and 14–26):

- **Seed.** The user message is `Task: <task>`, with `\n\nContext:\n<context>` added only when the context is not blank after trimming. A nested run never reads stdin, neither the caller's `Spec.Stdin` nor the process stdin.
- **Lookup and workdir.** The sub-agent is loaded from the first `AgentsDirs` entry (when present), then `<parent workdir>/axe/agents`, then the usual fallbacks. Its workdir comes from its TOML alone; when unset, it is the process cwd.
- **Config.** A nested run reuses the parent's global config and never reloads it. A nil global config at the nested entry behaves as an empty config, so only env vars apply.
- **Provider.** The provider is opened from the sub-agent's model, its `[retry]`, verbose and stderr, and `Construct` (D4), with no `APIKey` or `BaseURL` override.
- **Request.** The request carries the sub-agent's own temperature, max tokens, reasoning effort and cache choice, plus `response_format` (R3). Its tool order is `call_agent` (when offered), then built-ins, then MCP tools (D6).
- **Depth.** `call_agent` is offered to a nested run only when its depth is below the top-level max depth. A call at or beyond that depth is rejected before any load with `call_agent error: maximum sub-agent depth (N) reached`. The sub-agent's own `max_depth` is ignored.
- **Deadline.** The deadline is the top-level `sub_agents_config.timeout` in seconds when greater than 0, applied at every depth, starting after the nested run's MCP servers connect. A value of 0 means no deadline of the nested run's own; the parent's context still applies. The sub-agent's own `timeout` is ignored, and there is no 120s default.
- **Budget.** Every provider call at every depth adds to the one tracker of the top-level run. A nil tracker at the nested entry means no limit and no accounting. The sub-agent's own `budget.max_tokens` is ignored.
- **Turn limit.** A nested run's turn limit is the sub-agent's own `max_turns`, with 0 or unset meaning 50 (`internal/tool/tool.go:378-381`). `Options.MaxTurns` never applies to a nested run.
- **Streaming, hook and observer.** A nested run never streams, even when its TOML sets `stream = true`. It always uses the non-streaming call. It has no hook or observer, and the parent's observer sees only the parent's own `call_agent` call.
- **Artifacts.** A nested run never creates, removes or reports an artifact directory, and never sets or unsets `AXE_ARTIFACT_DIR`. A first-level sub-agent's tools get the top-level run's artifact directory, tracker and `default_write`. Deeper sub-agents' tools get no artifact directory, no tracker and `default_write` false. The sub-agent's own `[artifacts]` table is ignored.
- **Allowed hosts.** The effective allowed hosts are the sub-agent's own list when non-nil (even if empty), else the parent's effective list.
- **Memory.**
  - It is loaded into the system prompt when the sub-agent's memory is enabled.
  - Warnings print only under `--verbose`, with today's `[sub-agent] Warning: …` texts. That includes `failed to count memory entries for %q` and the `max_entries` hint.
  - The memory entry's task is the user message above, and its result is the nested result text.
- **Reporting.** A nested run's tokens, cache counts, retry attempts and tool calls are not added to the parent's `Outcome` or `Result`. Only the shared budget tracker sees its tokens.
- **Acceptance.**
  - The moved tests (R8) pass. So do the deferred `pkg/runner` sub-agent tests (`TestRun_SubAgent`, `TestRun_IndependentCacheChoices`, `TestToolObserverSubAgentNoHook`, `TestMCPServers_SubAgentNotInherited`, `TestTools_SubAgentNotInherited`, `TestRun_VerboseCacheCounts`), the `cmd` sub-agent tests and `TestBedrock_AWSRunParity`, with no assertion changes.
  - New `agentrun` tests cover the items that no existing test pins:
    - **No stdin read:** a parent `Spec` with pre-built messages and a `Stdin` reader that records reads ends with zero reads after the nested run.
    - **No streaming:** a sub-agent with `stream = true` makes only non-streaming calls on a fake that counts streamed and non-streamed calls.
    - **`AXE_ARTIFACT_DIR` untouched:** with a parent that has an artifact directory, the variable still equals the parent's directory during the parent's turn after the nested run returns.
    - **Artifact routing:** a first-level sub-agent's `write_file` lands in the parent's directory and tracker; a second-level one finds no artifact directory.
    - **Tool order:** a nested request with both `sub_agents` and `tools` lists `call_agent` first.
    - **`Construct` reaches nested runs:** one constructor serves parent and child fakes.
    - **Deadline from the top level:** a grandchild's deadline is still the top-level `sub_agents_config.timeout`.

### R5 — Nested result text is unchanged except for max turns

The nested result for each case below is byte-identical to today, `IsError` included. "Wrapped" means `Error: sub-agent "<agent>" failed - <detail>. You may retry or proceed without this result.` with `IsError` true. The `CallID` is always the tool call's ID.

| Case | Result | Today's source |
|---|---|---|
| success | the final text, `IsError` false | `internal/tool/tool.go:368-372` |
| `agent` argument empty | `call_agent error: "agent" argument is required` | `internal/tool/tool.go:98-104` |
| `task` argument empty | `call_agent error: "task" argument is required` | `internal/tool/tool.go:107-113` |
| agent not in `sub_agents` | `call_agent error: agent "<agent>" is not in this agent's sub_agents list` | `internal/tool/tool.go:123-129` |
| depth reached | `call_agent error: maximum sub-agent depth (N) reached` | `internal/tool/tool.go:132-138` |
| load failure | wrapped `failed to load agent "<agent>": <err>` | `internal/tool/tool.go:153-156` |
| malformed model | wrapped `invalid model for agent "<agent>": <err>` | `internal/tool/tool.go:160-162` |
| workdir, files, skill | wrapped `failed to resolve workdir for agent …`, `failed to resolve files for agent …`, `failed to load skill for agent …` | `internal/tool/tool.go:167-185` |
| config dir | wrapped `failed to get config dir: <err>` | `internal/tool/tool.go:177-180` |
| missing key or region | wrapped Open error text | `internal/tool/tool.go:238` |
| unknown provider or constructor failure | wrapped `failed to create provider for agent "<agent>": <path-free message>` | `internal/tool/tool.go:234-237` |
| tool resolve failure (defensive: unreachable after a successful load, so its text is kept unchanged but not fixture-tested) | `failed to resolve tools for agent "<agent>": <err>` with `IsError` true, no wrapper, no verbose failure line | `internal/tool/tool.go:279-283` |
| MCP connect, list, register | wrapped `failed to connect MCP server "<name>": <err>`, `failed to list MCP tools from "<name>": <err>`, `failed to register MCP tools from "<name>": <err>` | `internal/tool/tool.go:302-317` |
| provider call failure (including deadline and cancellation) | wrapped provider error text | `internal/tool/tool.go:393-396` |
| budget exhausted before the first call | wrapped `budget exceeded before first LLM call`, with no provider call made | `internal/tool/tool.go:386-391` |
| budget exhausted after a response | that response's text with `IsError` false; memory saved when enabled | `internal/tool/tool.go:386-388`, `internal/tool/tool.go:414-417` |
| max turns reached | **wrapped `agent exceeded maximum conversation turns (N)`** | was `internal/tool/tool.go:462` |

- The nested check order is unchanged. Today it is: argument validation, depth, load, model, allowed hosts, workdir, files, config dir, skill, memory, `Open`, tool resolve, MCP connect/list/register, deadline, then the loop (`internal/tool/tool.go:97-336`). When several inputs are bad, the first failure in that order is the nested result.
- The nested list-failure wording `failed to list MCP tools from` stays, even though the top level says `failed to list tools from MCP server` (R2). The two adapters keep their own texts until 005.
- Verbose `[sub-agent]` lines keep today's texts and conditions: `Calling %q (depth %d) with task: …` (task cut to 80 characters plus `...`), `%q failed: <detail>` for every wrapped case (twice for a failure from the conversation loop, once otherwise, as today; D7), and `%q completed in %dms (%d chars returned)` for every `IsError` false result. A nil stderr at the nested entry prints nothing and never panics.
- A nested run prints none of the top-level diagnostics: verbose header, `[turn N]`, `Duration`, `Tokens`, `Cache`, `Stop`, the `budget exceeded: used …` line, `[mcp]` lines, or `artifacts preserved`. Retry lines under `--verbose` and `[tool]` lines from built-in tools print as today.
- **Acceptance.**
  - The moved tests (R8) pass with unchanged assertions, except the approved rewrite in R7. That includes `TestExecuteCallAgent_SetupErrorText`, `TestExecuteCallAgent_AgentNotFound`, `TestExecuteCallAgent_LocalDirPropagated`, `TestExecuteCallAgent_APIError`, `TestExecuteCallAgent_Timeout`, `TestExecuteCallAgent_EmptyAgentName`, `TestExecuteCallAgent_EmptyTask`, `TestExecuteCallAgent_AgentNotAllowed` and `TestExecuteCallAgent_DepthLimitReached`.
  - `TestBedrock_AWSRunParity` passes with unchanged assertions.
  - A new table test pins the check order where practical: for each adjacent pair that a fixture can reach (model before workdir, workdir before files, files before skill, skill before `Open`), a sub-agent broken in both places returns the earlier failure's text. A load failure leaves nothing later to break, and tool resolve cannot fail after a successful load (`internal/agent/agent.go:191-195` rejects unknown names; `internal/tool/registry.go:98-104` registers every valid name), so pairs involving them are not tested.
  - New tests pin the rows that no existing test pins exactly: workdir, files and skill failures; MCP connect, list and register; budget before the first call (no request made); budget after a response (text, `IsError` false, memory entry written).
  - New tests show the verbose failure line count per D7 (two for a provider-call failure, one for a load failure), and that the nested run's own `[turn`/`Tokens:`/`budget exceeded:` lines are absent while the parent's are present.

### R6 — Budget handling in the merged loop

- Every run checks the budget before each provider call in the turn loop, including turn 0, and before executing a turn's tools. At the top level this is today's loop check (`internal/agentrun/run.go:255-259`); a top-level run reaches an exhausted budget at turn 0 only with a negative `MaxTokens` (P3), whose behaviour stays as today. The top-level single-shot path makes no check before its call, as today.
- **Nested runs** also check before the first call, including single-shot, as today. When it is exhausted there, no request is sent and the R5 row applies.
- **Top-level runs.** Every `MaxTokens` ≥ 0 behaves exactly as today. A negative `MaxTokens` behaves exactly as today (D-AG8; P3 stays parked).
- A nested run whose budget is exhausted ends without a `runtime` failure. Its Outcome lets the projection produce the two budget rows of R5.
- **Acceptance.**
  - The `pkg/runner` and `cmd` budget tests pass unchanged (`TestRun_BudgetExceeded`, `TestRun_BudgetExceeded_FlagOverridesToml`, `TestRun_BudgetJSON_IncludesFields`, `TestRun_BudgetTomlUsedWhenFlagZero`, `TestToolObserverDryRunAndBudget`), and so does `TestRun_BudgetTracking` (`internal/agentrun/loop_test.go:103`).
  - A new characterisation test pins D-AG8 on the single-shot path: an agent with no tools and a negative `MaxTokens` through `runner.Run` sends exactly one request, writes the content, and returns `BudgetExceededError`, which `axe run` maps to exit 4.
  - The new R5 budget tests pass. Each case includes a parallel-sibling scenario: one sibling exhausts the shared budget, and the other then starts with no request sent.

### R7 — The approved rewrites

- `TestExecuteCallAgent_MaxTurnsConfigured` moves to `internal/agentrun` (R8). Its assertion at `internal/tool/tool_test.go:805` changes in exactly one way.
  - **Today:** it requires the content to contain `sub-agent exceeded maximum conversation turns (2)`.
  - **After 003:** it requires the content to contain `failed - agent exceeded maximum conversation turns (2). You may retry or proceed without this result.` That proves the merged wording sits inside today's wrapper.
  - The assertion must fail against today's engine. `IsError` true and the request count of 2 stay as they are.
- `pkg/runner/max_turns_option_test.go:191` changes its negative check's needle from `sub-agent exceeded maximum conversation turns` to `agent exceeded maximum conversation turns`. The new needle matches both old and new wordings, so the check is not vacuous. All other lines of `TestMaxTurnsOption_SubAgentNotInherited` are unchanged.
- **Acceptance.** Both tests pass. `git diff 339fcd5 -- pkg/runner/max_turns_option_test.go` shows only the line at 191 (and its error message, if the message quotes the needle).

### R8 — Test moves keep every assertion

**Move set: 27 functions, from `internal/tool` to `internal/agentrun`.**

- From `internal/tool/tool_test.go` (21):
  - `TestExecuteCallAgent_EmptyAgentName`, `TestExecuteCallAgent_EmptyTask`, `TestExecuteCallAgent_AgentNotAllowed`, `TestExecuteCallAgent_DepthLimitReached`, `TestExecuteCallAgent_AgentNotFound`, `TestExecuteCallAgent_Success`, `TestExecuteCallAgent_ParamsPresence`;
  - `TestExecuteCallAgent_CacheChoicePerTurn`, `TestExecuteCallAgent_DynamicContextOutsideStaticPrefix`, `TestExecuteCallAgent_WithContext`, `TestExecuteCallAgent_WithoutContext`, `TestExecuteCallAgent_APIError`, `TestExecuteCallAgent_MaxTurnsConfigured`, `TestExecuteCallAgent_DepthLimitNoTools`;
  - `TestExecuteCallAgent_Timeout`, `TestExecuteCallAgent_MemoryEnabled_LoadsIntoPrompt`, `TestExecuteCallAgent_MemoryEnabled_AppendsEntry`, `TestExecuteCallAgent_MemoryDisabled_NoFileCreated`, `TestExecuteCallAgent_MemoryEnabled_Error_NoEntryAppended`, `TestExecuteCallAgent_LocalDirPropagated`, `TestDispatchToolCall_PassesArtifactContext`.
- From `internal/tool/call_agent_open_test.go` (6): `TestExecuteCallAgent_ConfigFileFallback`, `TestExecuteCallAgent_OllamaNoKey`, `TestExecuteCallAgent_NilGlobalConfigEnvOnly`, `TestExecuteCallAgent_OpenRouterAttribution`, `TestExecuteCallAgent_SetupErrorText`, `TestExecuteCallAgent_NestedRetry`. The file is deleted from `internal/tool`.

**Rules for a moved test.**

1. It keeps its name, table rows, subtest names, fixtures (agent TOML, env, HTTP mock servers and their bodies, call IDs, task and context strings) and every expected value and comparison. The only exception is the R7 rewrite.
2. Its entry call becomes the nested entry (D5). The input that was its `ExecuteOptions` literal maps field for field to the parent inputs of D3: same allowed agents, depth, max depth, timeout, global config (including nil), budget tracker (nil = no limit), agents dir and base, allowed hosts, verbose, stderr (nil = nothing printed), and artifact fields. `ParentModel` and `MCPRouter` had no effect and have no counterpart.
3. Tests that read HTTP request bodies, headers or attempt counts keep their real provider against the same mock. This follows 002 D11.
4. `TestDispatchToolCall_PassesArtifactContext` drives the single dispatch (R2) with a run state that holds the same artifact directory, tracker, workdir, verbose flag and allowed hosts, and a registry with the same capturing tool. Its four assertions on the captured execution context, and its non-error check, are unchanged.
5. Helpers (`setupToolTestAgentsDir`, `writeToolTestAgent`, `runHelper`, `headerRecorder`, `unsetEnv`, the text-server constructors) may be copied into `internal/agentrun` tests. Helpers no longer used in `internal/tool` are deleted with their last caller.

**Not moved (byte-identical, D8).**

- `internal/tool`: `TestCallAgentTool_Definition`, `TestCallAgentTool_EmptyAgents`, `TestEffectiveAllowedHosts` (function body byte-identical; its doc comment may change, see Acceptance), `TestToolVerboseLog`.
- Every test in `cmd/`.
- Every test in `pkg/runner/`, except:
  - the R7 line;
  - the body of `parityNested` (`pkg/runner/bedrock_parity_test.go:131-141`) and the file's imports. The helper calls the nested entry with inputs equivalent to today's: the loaded fixture config, allowed agents `parity-nested`, depth 0, max depth 3, stderr discarded, no budget, no artifacts, the same call ID `direct-delegation` and the same arguments.

**Acceptance.**

- Every test function name present at `339fcd5` in the four packages still exists in one of them. This prints nothing:

  ```sh
  comm -23 \
    <(git grep -h -o -E '^func Test[A-Za-z0-9_]+' 339fcd5 -- 'internal/tool/*_test.go' 'internal/agentrun/*_test.go' 'pkg/runner/*_test.go' 'cmd/*_test.go' | sort -u) \
    <(git grep -h -o -E '^func Test[A-Za-z0-9_]+' -- 'internal/tool/*_test.go' 'internal/agentrun/*_test.go' 'pkg/runner/*_test.go' 'cmd/*_test.go' | sort -u)
  ```

- `git diff 339fcd5 -- cmd` prints nothing.
- `git diff 339fcd5 -- pkg/runner` changes only `pkg/runner/max_turns_option_test.go` (R7) and `pkg/runner/bedrock_parity_test.go` (imports and the `parityNested` body), and adds one new test file for the D-AG8 characterisation test (`pkg/runner/negative_max_tokens_test.go`; decision D-AG11: an added test changes no existing assertion).
- In `internal/tool/tool_test.go`, `git diff 339fcd5` shows only the removal of whole moved functions and of imports and helpers they alone used, plus two comment-only edits (orchestrator decision D-AG9;) so the R1 grep stays strict: the section comment at `internal/tool/tool_test.go:130` and the doc comment of `TestEffectiveAllowedHosts` at `internal/tool/tool_test.go:1195` stop naming the deleted function. No code or assertion line of `TestEffectiveAllowedHosts` changes.
- The milestone checkpoint records an assertion ledger: for each moved function, where each original assertion now lives, and the one R7 change.

### R9 — Concurrency and the -ilities

- Nested runs add no package-level mutable state. Parallel nested runs, including parallel tool calls inside a nested run (R3), share only what they share today: the budget tracker, the first-level artifact tracker, and process-wide inputs (cwd, env, XDG files).
- A nested run's retries and backoff never outlast its deadline when one is set (R4).
- **Acceptance.**
  - `go test -race ./...` passes.
  - A new race test runs a parent whose two parallel `call_agent` calls each make parallel tool calls inside the sub-agent, with scripted fakes through `Construct`.
  - A new test gives a sub-agent `[retry]` with a long fixed backoff against a server that always answers 429. With a top-level `sub_agents_config.timeout` of 1 second, the nested result is a wrapped failure returned in under the backoff time.

### R10 — Public API and compatibility

- No exported identifier is added to, removed from or changed in `pkg/runner`. There is no new TOML key, CLI flag, `--json` field or exit code. `Options`-to-`Spec` mapping and `Outcome`-to-`Result` mapping are unchanged.
- **Acceptance.**
  - `make apidiff` passes.
  - The full `pkg/runner` apidiff from `339fcd5`, run the way 002 R11 runs it, prints nothing.
  - `pkg/runner/options_mapping_test.go` and `pkg/runner/outcome_mapping_test.go` pass unchanged.

### R11 — Docs, CHANGELOG and anchors

- **`GLOSSARY.md`.** The Agent Run entry (`GLOSSARY.md:11`) gains the sentence, verbatim: "`agentrun` is the single module behind the `axe run`, `Run`, and `call_agent` adapters." No other glossary change.
- **`CHANGELOG.md`.** `[Unreleased]` → `### Fixed` gains these entries:
  - Sub-agents now send their own `params.response_format`. Previously it was ignored for sub-agent runs.
  - Sub-agents now run several tool calls from one turn concurrently, following their own `[sub_agents_config] parallel` setting (default true). Previously they always ran them one at a time.
  - A sub-agent that reaches its turn limit now reports `agent exceeded maximum conversation turns (N)` in the `call_agent` result, the same wording as top-level runs. Previously it read `sub-agent exceeded maximum conversation turns (N)`.
- **`AGENTS.md`, `TAGS.md` and the registry comment.** These follow D10 and D11. Every `TAGS.md` registry entry matches at least one anchor, and the discovery command lists the new `agentrun:integration` anchor on the nested entry.
- **Acceptance.** `git diff 339fcd5 -- GLOSSARY.md` adds exactly the sentence. The CHANGELOG entries exist under `### Fixed`. The `TAGS.md` discovery command shows no `@anchor:` in `internal/tool/tool.go`.

### R12 — Gates

- `go test -race ./...`, `golangci-lint run`, `make apidiff`, and `.agents/scripts/ci-check integrity`, `vet` and `build` pass. Any gate not run is reported with the reason.

### Edge cases

| Case | Required behaviour |
|---|---|
| `context` blank or whitespace | User message is `Task: <task>` only (parity row `pkg/runner/bedrock_parity_test.go:599`). |
| Empty `task` with non-empty `context` | `call_agent error: "task" argument is required` (`pkg/runner/bedrock_parity_test.go:624`). |
| Sub-agent with `sub_agents` at the depth limit | No `call_agent` offered; with no other tools, no `tools` key sent (`TestExecuteCallAgent_DepthLimitNoTools`, `TestIntegration_SubAgent_DepthLimit`). |
| Sub-agent reply with tool calls when no tools were sent | Counts as done; its text is the nested result. |
| Sub-agent TOML `stream = true` | Non-streaming call only; text never reaches the parent's stdout. |
| Sub-agent with `response_format` and tools | `response_format` sent on every nested request. |
| Sub-agent `parallel = false`, parent default | Sub-agent's calls sequential; parent's calls parallel. |
| Two parallel siblings, the first exhausts the shared budget | The second, if it has not yet called, returns the wrapped `budget exceeded before first LLM call` with no request. The parent stops before its next call and prints one `budget exceeded:` line. |
| Sub-agent's final response pushes the budget over | Nested result is that text, `IsError` false, memory saved when enabled; the parent then ends with `BudgetExceededError` (exit 4) as today. |
| Parent context cancelled during a nested call | Wrapped provider error text (P1-approved `context canceled` form); parent continues per today's rules. |
| `sub_agents_config.timeout` = 0 | No nested deadline beyond the parent's. |
| Sub-agent's own `timeout`, `max_depth`, `budget.max_tokens`, `[artifacts]` set | Ignored (004, 006). |
| Sub-agent memory load fails, not verbose | No warning printed (006 changes this). |
| Nil global config at the nested entry | Env-only resolution (`TestExecuteCallAgent_NilGlobalConfigEnvOnly`). |
| Missing key, missing region, unknown provider, malformed model in a sub-agent | R5 texts; credential-file paths never appear (`TestExecuteCallAgent_SetupErrorText`, parity setup rows). |
| MCP connect error text mentions "environment variable" | Unchanged: top level `ConfigError` (exit 2) via the compatibility fallback (D-AG7); nested wrapped connect text. |
| Concurrent `runner.Run` calls with sub-agents | Race-free; each run's nested providers are its own. |
| ToolHook with `sub_agents` | Still a `ConfigError` before any request (`TestToolHookSubAgentConfigError`). |
| Negative `MaxTokens` at the top level | Unchanged from today (D-AG8; P3 parked). |

### Vertical slices and parallel work

1. **S1 — MCP classification written once, type first with the compatibility fallback (R2, D9).** This is enabling work: S2 must route nested MCP connect through the single classifier, and `internal/mcpclient` needs an unsupported-transport error type first. Write the classification tests first. It is independent of S2 and can run in parallel with it.
2. **S2 — Nested Runs through `agentrun` (R1, R4, R5, R6, R8).**
   - Move the 27 tests first, against the new nested entry. They fail to compile until the entry exists, which is the red step.
   - Then make them green with the merged engine, delete the old engine, adapt `parityNested`, and add the R4, R5 and R6 tests.
   - Needs S1 only for the final MCP wiring. The rest can proceed alongside S1.
3. **S3 — Bug fixes and approved rewrites (R3, R7).** Needs S2. The `response_format` and parallel tests can be written red during S2, because the old engine fails them. The two R7 rewrites land with the merged loop's max-turns path.
4. **S4 — Concurrency and retry-deadline tests (R9).** Needs S2. Can run in parallel with S3.
5. **S5 — Docs, CHANGELOG and anchors (R11).** Needs S2 for the anchor locations. Can run in parallel with S3 and S4.

R10 and R12 apply to every slice and are checked on the integrated milestone.  B1 is settled for 003 by D-AG8 (top level unchanged).
