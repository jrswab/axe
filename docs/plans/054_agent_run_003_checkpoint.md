# Milestone Checkpoint

## Identity

- Milestone ID: `003`
- Milestone source: `/home/jaron/dev/axe/20261126-arch-improve/docs/plans/054_agent_run_milestones.md`
- Repository root: `/home/jaron/dev/axe/20261126-arch-improve`
- Branch: `20261126-arch-improve`
- Baseline / pre-existing changes: `git status --porcelain` empty at setup; plan artifacts under `docs/plans/` are ignored (`.gitignore:59`) and force-tracked.
- Start / milestone review base: `ab5334a33064c8127dca3b1fce2beb08ec4aae59` (HEAD after 002 completion and push).

## Artifacts

- Spec: `/home/jaron/dev/axe/20261126-arch-improve/docs/plans/054_agent_run_003_spec.md`
- Implementation checklist: `/home/jaron/dev/axe/20261126-arch-improve/docs/plans/054_agent_run_003_implement.md`
- Checkpoint: `/home/jaron/dev/axe/20261126-arch-improve/docs/plans/054_agent_run_003_checkpoint.md`

## State

- Lane: `full` — merges the nested engine into `internal/agentrun`, deletes `tool.ExecuteCallAgent`, and changes sub-agent behaviour (response_format, parallel tools) and the call_agent tool-result text (external contract to the parent LLM; concurrency); fast-lane conditions fail.
- Current phase: `complete`
- Current task: none
- Task states — checklist checkboxes render from this list:
- T1: `checked`
- T2: `checked`
- T3: `checked`
- T4: `checked`
- T5: `checked`
- T6: `checked`
- T7: `checked`
- T7a: `checked`
- T7b: `checked`
- T7c: `checked`
- T8: `checked`
- T8a: `checked`
- T8b: `checked`
- T8c: `checked`
- T9: `checked`
- T10: `checked`
- T11: `checked`
- T11a: `checked`
- T11b: `checked`
- T12: `checked`
- T13: `checked`
- T13a: `checked`
- T13b: `checked`
- T14: `checked`
- T15: `checked`
- T16: `checked`
- Milestone checkbox: `checked`
- Next safe action: Push; select milestone 004
- Last completed phase/task/gate and timestamp: completion, 2026-11-29T22:56:59.475663+00:00

## Gate evidence

### Decision ledger

Current decisions (details in the gate entries below; report `pending` until the run-end PR body): D-AG7 MCP classification type-first with today's text fallback, exit codes unchanged (COMPATIBILITY.md:15); D-AG8 negative MaxTokens top-level unchanged, P3 stays parked; D-AG9 two comment-only edits in internal/tool/tool_test.go allowed; D-AG10 duplicated verbose `[sub-agent] failed` line kept until 005; D-AG11 new pkg/runner/negative_max_tokens_test.go allowed (addition only); D-AG12 reviews batched per slice.

Bootstrap (B003): `none`. Tool mapping as in 001/002.

### Cap-state summary

Current snapshot (supersedes the bootstrap line below):
Planning: shared failing rounds `2` of 3 (spec r1, checklist r1); spec approved r2, checklist approved r2; unresolved `none`.
Code review per slice (all round 1): T1-T9 Spec APPROVED WITH NITS, Standards+Design APPROVED WITH NITS; T10-T11b Spec APPROVED, Standards APPROVED, Design APPROVED WITH NITS; T12-T13b Spec APPROVED, Standards APPROVED WITH NITS, Design APPROVED WITH NITS; T14-T15 covered by the milestone review.
Milestone review 339fcd5..83ad725 round 1 (split: production, tests, records): records CHANGES REQUESTED (this summary and the decision list stale; gate for T14/T15 unrecorded) - fixed in the following commit; production and tests in flight. Incomplete counts `0`. Round-four eligibility `not applicable`.

Bootstrap (B003): no review gate yet; blockers `none`; unreviewed `none`; incomplete `none`; next: write spec.
Planning: shared failing rounds `0`; unresolved findings `none`; post-cap fixes/check `not applicable`.
Code review: none; combined outcome `not applicable`; round-four eligibility `not applicable`; progress `not applicable`.

### Bootstrap evidence B003

- Pre-selection sync: `factory-sync --wip` exit 0 (ahead 80, behind 0, no change). 002 checked at ab5334a and pushed (`factory-gh push --require-open-pr` → PR 114).
- 003 `needs: 002`; 002 is checked. Preflight from this run's B001 still applies (same session, same worktree).
- HEAD `ab5334a33064c8127dca3b1fce2beb08ec4aae59`; `git status --porcelain` empty.

### spec draft

- Gate: spec draft
- Commands/results:
Spec written by spec agent (interrupted once by a usage limit, resumed). spec-lint exit 0 (144 citations). Decisions D1-D11 in spec. Orchestrator decisions: D-AG7: spec D9 amended so MCP classification checks error types first and keeps today's substring match as a compatibility fallback, preserving every exit code (COMPATIBILITY.md:15; the record settles the same conflict for unknown providers in COMPATIBILITY's favour); stricter instruction followed; report pending. D-AG8: spec blocker B1 (negative MaxTokens at top level = parked P3) not decided; 003 keeps today's top-level behaviour exactly and applies the before-first-call check to nested runs only; report pending. Planning review round 1 in flight.
- HEAD commit SHA: `339fcd5458fe51ae98b95d8c189619492df349b8`
- Relevant work: `uncommitted` — stash ref `none` (tracked files except intent-to-add; never applied)
- `git status --porcelain` (before checkpoint/checkbox writes):

```text

```

- Untracked file Git objects (including intent-to-add; stored with hash-object -w, never applied):

```text

```

- Next action: Planning review round 1 of 003 spec

### planning review r1

- Gate: planning review r1
- Commands/results:
Planning review round 1 (spec, c8279e4): CHANGES REQUESTED. Blockers: D-AG7 not applied at spec:24 and inventory row 4; R1 grep vs R8 byte-identity on tool_test.go comments; D7 single verbose failure line is an unlisted change. Orchestrator decisions: D-AG9 allow editing the two tool_test.go comments naming ExecuteCallAgent (comment-only; report pending); D-AG10 keep today's duplicated verbose [sub-agent] failed line in 003 (no behaviour change; 005 owns failure text). Nits 1-7 sent. Cap snapshot: Planning shared failing rounds 1; fix dispatched to spec agent.
- HEAD commit SHA: `c8279e4515262b98b5ba265d5c0810b456ddf188`
- Relevant work: `committed` — stash ref `none` (tracked files except intent-to-add; never applied)
- `git status --porcelain` (before checkpoint/checkbox writes):

```text

```

- Untracked file Git objects (including intent-to-add; stored with hash-object -w, never applied):

```text

```

- Next action: Spec fixes, then planning review round 2

### planning review r2

- Gate: planning review r2
- Commands/results:
Planning review round 2 (spec, c05b16c): APPROVED WITH NITS; all round-1 findings resolved. Nits applied by orchestrator: check-order test limited to fixture-reachable pairs; tool-resolve row marked defensive (unreachable after load, text kept, not fixture-tested); D9 duplicate wording left (consistent). spec-lint exit 0. Cap snapshot: Planning shared failing rounds 1; unresolved none. Next: checklist.
- HEAD commit SHA: `c05b16ca24e9bffab0fa2a238f1d213f621e125e`
- Relevant work: `uncommitted` — stash ref `42d6f93562282376a67409c4b41d5daa8c13b521` (tracked files except intent-to-add; never applied)
- `git status --porcelain` (before checkpoint/checkbox writes):

```text
 M docs/plans/054_agent_run_003_checkpoint.md
 M docs/plans/054_agent_run_003_spec.md
```

- Untracked file Git objects (including intent-to-add; stored with hash-object -w, never applied):

```text

```

- Next action: Write 003 implementation checklist

### checklist draft

- Gate: checklist draft
- Commands/results:
Checklist written (T1-T16, 21 leaves). spec-lint exit 0 on spec and checklist. Decision D-AG11: checklist blocker B1 resolved - T9 adds new file pkg/runner/negative_max_tokens_test.go for the D-AG8 characterisation test; spec R8 pkg/runner diff rule amended (addition only, no assertion change); report pending. Planning review round 1 of checklist in flight (shared failing rounds so far 1).
- HEAD commit SHA: `23a775f0f48bea3c21647bf1c59f2715f077143d`
- Relevant work: `uncommitted` — stash ref `5f3923965bea5e67135add51aca60d1b5de826fe` (tracked files except intent-to-add; never applied)
- `git status --porcelain` (before checkpoint/checkbox writes):

```text
A  docs/plans/054_agent_run_003_implement.md
 M docs/plans/054_agent_run_003_spec.md
```

- Untracked file Git objects (including intent-to-add; stored with hash-object -w, never applied):

```text

```

- Next action: Planning review of 003 checklist

### planning review checklist r1

- Gate: planning review checklist r1
- Commands/results:
Planning review round 1 (checklist, 5af950b): CHANGES REQUESTED. Blockers: nested Duration: line unguarded in turnLoop; budget-branch characterisation missing; per-task gate -race on untouched pkg/runner; T2/T3 both edit run.go in parallel. 11 nits. Cap snapshot: Planning shared failing rounds 2 of 3 (spec r1, checklist r1); fix dispatched; next round is the last.
- HEAD commit SHA: `5af950b5d0f86c911e8c1e8d4aaec75f3917a87c`
- Relevant work: `committed` — stash ref `none` (tracked files except intent-to-add; never applied)
- `git status --porcelain` (before checkpoint/checkbox writes):

```text

```

- Untracked file Git objects (including intent-to-add; stored with hash-object -w, never applied):

```text

```

- Next action: Checklist fixes, then planning review round 2 (shared round 3, last)

### planning review checklist r2

- Gate: planning review checklist r2
- Commands/results:
Planning review round 2 (checklist, 67d5ba1; shared round 3, last): APPROVED WITH NITS; all round-1 blockers and nits resolved; reviewer traced both budget rows through today's engine (deterministic). Nit applied by orchestrator: T12 fake row's child uses openai/gpt-4o so constructByName distinguishes parent and child. spec-lint exit 0. Cap snapshot: Planning shared failing rounds 2 of 3; unresolved none. Phase 3 begins. Decision D-AG12: reviews batched per slice (as D-AG4); report pending.
- HEAD commit SHA: `67d5ba1a1a14f0a86f0239e08c66d8105ff4bf70`
- Relevant work: `uncommitted` — stash ref `30e4134d77769cd90deabd2e7b2cf78140bb5e12` (tracked files except intent-to-add; never applied)
- `git status --porcelain` (before checkpoint/checkbox writes):

```text
 M docs/plans/054_agent_run_003_checkpoint.md
 M docs/plans/054_agent_run_003_implement.md
```

- Untracked file Git objects (including intent-to-add; stored with hash-object -w, never applied):

```text

```

- Next action: Implement T1

### T1-T9

- Gate: T1-T9
- Commands/results:
Commits a2ce260 (T1), 382cc5f (T2), 97a85c7 (T3), e287a59 (T4), 53c65d2 (T5), 84cb6f1 (T6), 6d7ff74 (T7a), 66f3fd6 (T7b), 2aca658 (T7c), a03bf3e (T8a), c4ca01e (T8b), 7325acb (T8c), f59c74f (T9). RED: T1 transport_error_test.go:18 and mcp_classify_test.go:28 against stubs; moves T4-T6 ledger (27 tests, same names, only qualifier/Parent{/CallAgent( and message-prefix edits, TestDispatchToolCall_PassesArtifactContext rule-4 harness, two D-AG9 comments); characterization T7a-T9 pass against today's engine. Gate gate-test-f59c74fd9727-20261129T221258Z go test -race ./... exit 0. Reviews round 1 (11de9fd..f59c74f): Spec APPROVED WITH NITS (every moved assertion preserved; D-AG7 holds; boundaries ok); Standards+Design APPROVED WITH NITS (anchor role on CallAgent -> integration in T13a; TAGS.md in T15; mcpSetupError name comment; gate server should honour r.Context(); non-overlapping markers in blockingAgentServer; skill-path leak parked as P4). Nits folded into T12-T13b dispatch.
- HEAD commit SHA: `a1f0088b5c1079078f1fb976ca2550b9f919bb8b`
- Relevant work: `committed` — stash ref `c5f61db28d83f39315d420b1cb40e9a15afa9d46` (tracked files except intent-to-add; never applied)
- `git status --porcelain` (before checkpoint/checkbox writes):

```text
 M docs/plans/054_agent_run_milestones_parked.md
```

- Untracked file Git objects (including intent-to-add; stored with hash-object -w, never applied):

```text

```

- Next action: Gate at a1f0088, T10-T11b reviews, T12-T13b

### T10-T11b

- Gate: T10-T11b
- Commands/results:
Commits 91d9c5e (T10), 7975ff5 (T11a), a1f0088 (T11b). Refactors (no RED): all T4-T9 tests and the 27 moved tests pass unchanged; R1 grep empty; internal/tool imports no agentrun. Gate gate-test-a255dcaec224-20261129T222103Z go test -race ./... exit 0. Review round 1 (f59c74f..a1f0088): Spec APPROVED, Standards APPROVED, Design APPROVED WITH NITS (turnLoop nil tracker - fixed in T13b 96c0be5 with nil guards loop.go:36,70,95, covered by moved tests with nil BudgetTracker).
- HEAD commit SHA: `96c0be50b9b32fb528ee15e38cc9afdaa4766dcc`
- Relevant work: `committed` — stash ref `none` (tracked files except intent-to-add; never applied)
- `git status --porcelain` (before checkpoint/checkbox writes):

```text

```

- Untracked file Git objects (including intent-to-add; stored with hash-object -w, never applied):

```text

```

- Next action: Gate at 96c0be5; T12-T13b review; T14-T15

### T12-T15

- Gate: T12-T15
- Commands/results:
Commits 1ee8e1e (T12), cc46b8c (T13a), 96c0be5 (T13b), 6226f3d (T14), 4e145d8 (T15), c7b09ff (review comment nits).
RED: T12 TestCallAgent_ResponseFormat (nested response_format absent) and TestRun_ConstructReachesNestedRuns (child requests 0); T13a TestCallAgent_ParallelToolCalls (call A saw b=false); T13b call_agent_test.go:695 (failure reported at :696) max-turns wording; T14 meaningful by two local breaks (shared provider var; sequential nested dispatch) both failing, reverted.
Approved rewrites (T13b): internal/agentrun/call_agent_test.go:695 needle "sub-agent exceeded maximum conversation turns (2)" -> "failed - agent exceeded maximum conversation turns (2). You may retry or proceed without this result."; pkg/runner/max_turns_option_test.go:191 "sub-agent exceeded maximum conversation turns" -> "agent exceeded maximum conversation turns" (non-vacuous: matches old and new).
CHANGELOG: three Fixed entries (response_format, parallel, max-turns wording). TAGS.md agentrun meaning adds "MCP connect-error classification" for the new agentrun:policy anchor (TAGS rule).
Assertion ledger (R8, 27 moved tests, internal/tool -> internal/agentrun, same names): call_agent_open_test.go (renamed file) TestExecuteCallAgent_{ConfigFileFallback,OllamaNoKey,NilGlobalConfigEnvOnly,OpenRouterAttribution,SetupErrorText,NestedRetry}; call_agent_test.go TestExecuteCallAgent_{EmptyAgentName,EmptyTask,AgentNotAllowed,DepthLimitReached,AgentNotFound,Success,ParamsPresence,CacheChoicePerTurn,DynamicContextOutsideStaticPrefix,WithContext,WithoutContext,APIError,MaxTurnsConfigured,DepthLimitNoTools,Timeout,MemoryEnabled_LoadsIntoPrompt,MemoryEnabled_AppendsEntry,MemoryDisabled_NoFileCreated,MemoryEnabled_Error_NoEntryAppended,LocalDirPropagated}, TestDispatchToolCall_PassesArtifactContext (rule-4 runState harness). Only edits: tool. qualifier, Parent{, CallAgent( entry, failure-message prefix, two D-AG9 comments, and the approved MaxTurnsConfigured needle. Verified by the T1-T9 Spec review (function-by-function diff).
Gate gate-test-bb58bf42608b-20261129T224302Z go test -race ./... exit 0 (at T13b). Reviews round 1 (a1f0088..96c0be5): Spec APPROVED; Standards APPROVED WITH NITS (comments fixed c7b09ff; cause() method and nestedFailed signature refactors not applied - judgment calls); Design APPROVED WITH NITS (unbounded nested concurrency and sibling budget overshoot now reachable at every depth - note for 004; concurrent stderr writes with non-thread-safe Options.Stderr - pre-existing at top level).
T16 non-gate audit at 4e145d8: R1 grep empty; internal/tool imports no agentrun; R2 single Connect/Dispatch; R8 comm empty; cmd diff empty; pkg/runner diff only parityNested, :191, new negative_max_tokens_test.go; no package var; full apidiff from 339fcd5 empty; golangci-lint 0; make apidiff 0; ci-check integrity/vet/build 0; docs-lint --since 339fcd5 0 findings.
- HEAD commit SHA: `c7b09ff9a70ddc9cd43d02a02b95f62c810bd2a3`
- Relevant work: `committed` — stash ref `none` (tracked files except intent-to-add; never applied)
- `git status --porcelain` (before checkpoint/checkbox writes):

```text

```

- Untracked file Git objects (including intent-to-add; stored with hash-object -w, never applied):

```text

```

- Next action: Milestone review and T16 completion gate

### completion

- Gate: completion
- Commands/results:
Milestone review 339fcd5..83ad725 round 1 (split): production APPROVED WITH NITS; tests APPROVED WITH NITS; records CHANGES REQUESTED -> fixed df9bf03 -> round 2 APPROVED WITH NITS (stray semicolon fixed in this commit). Production/tests nits applied cef7b27 (barrier waiter cannot leak via sync.Once marks; connect-refused MCP row uses closedServerURL; stale step comment); not applied: openProvider thin wrapper, runNested two-value return (005 follow-up), Parent rebuilt per executeToolCalls (trivial), deadline/no-deadline test naming (characterisation limits). Gates: gate-test-83ad72596f44-20261129T224955Z exit 0 (covers T14/T15); completion gate at cef7b27: factory-sync --wip exit 0 (ahead 114, behind 0); gate-test-cef7b27a0886-20261129T225455Z go test -race ./... exit 0; golangci-lint run 0 issues; make apidiff 0; ci-check integrity/vet/build 0; docs-lint --since 339fcd5 0 findings. T16 mechanical audit at 4e145d8 (R1 grep empty, import graph, comm, zero-diffs, full apidiff empty) - later commits are comments, tests and docs. Git status clean. This commit changes docs/plans only. Cap snapshot: planning failing rounds 2/3; milestone review round 1 failing (records), round 2 passing.
- HEAD commit SHA: `cef7b27a08865e2f0a787805b6e486d3c927a2ea`
- Relevant work: `committed` — stash ref `61cce3a316fa511201717cabe9ad150ef4a9fd40` (tracked files except intent-to-add; never applied)
- `git status --porcelain` (before checkpoint/checkbox writes):

```text
 M docs/plans/054_agent_run_003_spec.md
```

- Untracked file Git objects (including intent-to-add; stored with hash-object -w, never applied):

```text

```

- Next action: Push; select milestone 004

## Limitations & blockers

- Limitations: P3 (negative --max-tokens panic, kept by D-AG8) and P4 (nested skill-path text) parked. Follow-ups for 004 from the T12-T13b design review: nested parallel tool calls now multiply concurrency at every depth (unbounded goroutines and concurrent provider requests), and sibling runs check the shared budget before adding tokens, so overshoot grows with depth; concurrent verbose stderr writes race with a non-thread-safe Options.Stderr (pre-existing at the top level). spec-lint stale-citation drift on spec/checklist is expected (citations valid at base 339fcd5).
- Blockers: none.
- Next action: Push; select milestone 004
