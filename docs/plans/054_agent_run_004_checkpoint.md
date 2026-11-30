# Milestone Checkpoint

## Identity

- Milestone ID: `004`
- Milestone source: `/home/jaron/dev/axe/20261126-arch-improve/docs/plans/054_agent_run_milestones.md`
- Repository root: `/home/jaron/dev/axe/20261126-arch-improve`
- Branch: `20261126-arch-improve`
- Baseline / pre-existing changes: `git status --porcelain` empty at setup; plan artifacts under `docs/plans/` are ignored (`.gitignore:59`) and force-tracked.
- Start / milestone review base: `5a38798ba0373c0af4ffa0dc319515e4ab4a0e2d` (HEAD after 003 completion and push).

## Artifacts

- Spec: `/home/jaron/dev/axe/20261126-arch-improve/docs/plans/054_agent_run_004_spec.md`
- Implementation checklist: `/home/jaron/dev/axe/20261126-arch-improve/docs/plans/054_agent_run_004_implement.md`
- Checkpoint: `/home/jaron/dev/axe/20261126-arch-improve/docs/plans/054_agent_run_004_checkpoint.md`

## State

- Lane: `full` — changes sub-agent budget, deadline, depth and cancellation semantics (concurrency, external behaviour of call_agent, internal/budget); fast-lane conditions fail.
- Current phase: `complete`
- Current task: none
- Task states — checklist checkboxes render from this list:
- T1: `checked`
- T2: `checked`
- T2a: `checked`
- T2b: `checked`
- T3: `checked`
- T3a: `checked`
- T3b: `checked`
- T4: `checked`
- T4a: `checked`
- T4b: `checked`
- T4c: `checked`
- T5a: `checked`
- T5: `checked`
- T5c: `checked`
- T5d: `checked`
- T6: `checked`
- T7: `checked`
- T8: `checked`
- Milestone checkbox: `checked`
- Next safe action: Push; resume 005 (refresh its 004-spec citations, then planning review)
- Last completed phase/task/gate and timestamp: completion, 2026-11-30T02:49:24.100148+00:00

## Gate evidence

### Decision ledger

Current decisions (report `pending` until the run-end PR body): Jaron approved P5 B1 and B2 and P3 on 2026-11-29 (rows in the milestone record's table); D-AG13 reviews batched per slice. Spec decisions D1-D11 in the spec (D3 user-visible: per-call deadline now covers sub-agent setup incl. MCP connect, with CHANGELOG).

Bootstrap (B004): `none`. Tool mapping as in 001-003.

### Cap-state summary

Current snapshot: planning failing rounds `1` of 3 (spec approved r1; checklist r1 CHANGES REQUESTED, r2 APPROVED); unresolved `none`. Code review per slice: group 1 (T1-T6 part) Spec APPROVED, Standards and Design APPROVED WITH NITS (nits applied 4fc31a9); group 2 (T2b-T5d) Spec APPROVED WITH NITS (p->c->g ceiling assertion added 4fc31a9), Standards APPROVED, Design APPROVED WITH NITS (timing margin widened 4fc31a9; endedCause reads context at classification time - accepted under D4). T7/T8 covered by the milestone review. Milestone review: pending.

### Bootstrap evidence B004

- Pre-selection sync: `factory-sync --wip` exit 0 (ahead 115, behind 0, no change). 003 checked at 5a38798 and pushed (PR 114).
- 004 `needs: 003`; 003 is checked. Preflight from B001 still applies.
- Inputs carried from 003 (`054_agent_run_003_checkpoint.md` Limitations): nested parallel tool calls multiply concurrency at every depth; siblings check the shared budget before adding tokens, so overshoot grows with depth; concurrent verbose stderr writes race with a non-thread-safe Options.Stderr (pre-existing at top level). Parked P3 and P4 remain open.
- HEAD `5a38798ba0373c0af4ffa0dc319515e4ab4a0e2d`; `git status --porcelain` empty.

### spec draft; parked

- Gate: spec draft; parked
- Commands/results:
Spec written (spec-lint exit 0, 105 citations); Decisions D1-D11. Blockers B1 (top-level cancelled/ceiling causes: two internal assertions CauseRuntime->CauseCancelled) and B2 (TestCallAgent_OwnCeilingsIgnored own-budget row must change under the t4 outcome). Neither is in the approved rewrite table; the milestone record requires Factory to stop the milestone and report. Parked as P5 in 054_agent_run_milestones_parked.md with recommendations (approve both). 005 and 006 need only 003, so the run continues with 005.
- HEAD commit SHA: `432fb28eb58718a99fd8b1202899b2a1d1e9aa7f`
- Relevant work: `uncommitted` — stash ref `ddbdaaf0ae551e55c7221c048d5bfa26d54800e9` (tracked files except intent-to-add; never applied)
- `git status --porcelain` (before checkpoint/checkbox writes):

```text
A  docs/plans/054_agent_run_004_spec.md
M  docs/plans/054_agent_run_milestones_parked.md
```

- Untracked file Git objects (including intent-to-add; stored with hash-object -w, never applied):

```text

```

- Next action: Jaron answers P5 (B2, B1); then planning review of the 004 spec

### restart after approvals

- Gate: restart after approvals
- Commands/results:
Restart (RESTART.md): Jaron approved P5 B1 and B2 and P3 on 2026-11-29 ('I agree with your recommendations'); rows added to the milestone record's approved table (b2d2659). HEAD b2d2659, git status clean; code unchanged since cef7b27 (last completion gate, exit 0). Spec amendment dispatched to the spec agent (B1, B2 resolved; P3 added: negative MaxTokens -> ConfigError exit 2). Next: planning review round 1 of the 004 spec.
- HEAD commit SHA: `b2d26591c2b3b45808a843f794a5001bfa95b1d0`
- Relevant work: `committed` — stash ref `none` (tracked files except intent-to-add; never applied)
- `git status --porcelain` (before checkpoint/checkbox writes):

```text

```

- Untracked file Git objects (including intent-to-add; stored with hash-object -w, never applied):

```text

```

- Next action: Spec amendments, then planning review round 1

### planning review spec r1

- Gate: planning review spec r1
- Commands/results:
Planning review round 1 (spec, 657bf35): APPROVED WITH NITS (no blockers). Nits 1-10 applied by the spec agent (guard contexts for blocking tests; D4 exhaustive incl. MCP list-tools; deterministic grandchild budget case; depth (2) forced-call assertion; streamed stdout unchanged; D3 flagged as user-visible with CHANGELOG; per-call timer start with parallel=false; docs-lint path; spec.go comments; ordering). spec-lint exit 0 (141 citations). Cap snapshot: planning failing rounds 0.
- HEAD commit SHA: `657bf350c5f84bab34705ea9d1aaf481eb7bf184`
- Relevant work: `uncommitted` — stash ref `1ceea2df6937239a29b9da374a0b727a4ec77e0c` (tracked files except intent-to-add; never applied)
- `git status --porcelain` (before checkpoint/checkbox writes):

```text
 M docs/plans/054_agent_run_004_checkpoint.md
 M docs/plans/054_agent_run_004_spec.md
```

- Untracked file Git objects (including intent-to-add; stored with hash-object -w, never applied):

```text

```

- Next action: Write 004 implementation checklist

### checklist draft

- Gate: checklist draft
- Commands/results:
Checklist written (14 tasks, 18 boxes). spec-lint exit 0 (120 citations). No blockers; four approved rewrites each with an old-to-new fact map (T2b own-budget row, T3b DepthLimitReached, T5d observer/hook causes, T6 negative MaxTokens). Planning review round 1 of the checklist in flight.
- HEAD commit SHA: `370dfb6ce242aa02b55cde8dd57c5a5b7cdfe161`
- Relevant work: `uncommitted` — stash ref `a26dfecc7f53c01aede4fee045f7c1cc434e60ae` (tracked files except intent-to-add; never applied)
- `git status --porcelain` (before checkpoint/checkbox writes):

```text
A  docs/plans/054_agent_run_004_implement.md
```

- Untracked file Git objects (including intent-to-add; stored with hash-object -w, never applied):

```text

```

- Next action: Planning review of 004 checklist

### planning review checklist r1

- Gate: planning review checklist r1
- Commands/results:
Planning review round 1 (checklist, 968376d): CHANGES REQUESTED. Blocker: D9 comment list misses spec.go:119, spec.go:69-70, run.go:268. Nits: recording server for T4b, counter wording T2b, hook_test.go:424 message row, run.go:301 reader, 15 s guard exception. Reviewer verified arithmetic, caller counts, exit-code guard, tracker race-freedom. Cap snapshot: planning failing rounds 1 of 3; fix dispatched.
- HEAD commit SHA: `968376d75ccfb5d21ae5e8ea5628ec8d64ba7b13`
- Relevant work: `committed` — stash ref `none` (tracked files except intent-to-add; never applied)
- `git status --porcelain` (before checkpoint/checkbox writes):

```text

```

- Untracked file Git objects (including intent-to-add; stored with hash-object -w, never applied):

```text

```

- Next action: Checklist fixes, then planning review round 2

### planning review checklist r2

- Gate: planning review checklist r2
- Commands/results:
Planning review round 2 (checklist, d3cb0ab): APPROVED, no new findings. Cap snapshot: planning failing rounds 1 of 3; unresolved none. Phase 3 begins; Decision D-AG13: reviews batched per slice (as D-AG4/D-AG12); report pending.
- HEAD commit SHA: `d3cb0aba0e38f0f882d202d3f0490b0c9a9c09f7`
- Relevant work: `committed` — stash ref `6fcc7d62db572a179c3c62442950b7f6ff4368cd` (tracked files except intent-to-add; never applied)
- `git status --porcelain` (before checkpoint/checkbox writes):

```text
 M docs/plans/054_agent_run_004_checkpoint.md
```

- Untracked file Git objects (including intent-to-add; stored with hash-object -w, never applied):

```text

```

- Next action: Implement T1

### groups 1-2 (T1-T6)

- Gate: groups 1-2 (T1-T6)
- Commands/results:
Group 1: 2c6aa2f (T1), 87372a0 (T2a), 737f83f (T3a), 6968b26 (T4a), da963bd (T5a), 70a0532 (T6; approved P3 rewrite of TestRun_NegativeMaxTokensSingleShot -> TestRun_NegativeMaxTokensConfigError per fact map). Gate gate-test-70a0532cbfe0-20261130T021145Z exit 0. Review round 1 (1776384..70a0532): Spec APPROVED; Standards APPROVED WITH NITS (context_end_test elapsed checks; unused errBuf); Design APPROVED WITH NITS (guard untested until T5d - resolved, mutation check shows TestRun_ContextEndErrorsUnchanged and the exit-3 cmd test fail without it; SequentialCallTimersStartPerCall margin). Group 2: d631f61 (T2b; approved own-budget row rewrite, test renamed TestCallAgent_OwnCeilingsTighten), e7fa1fe (T3b; approved DepthLimitReached rewrite as 3 subtests), 00b7d51 (T4b), 76ad018 (T4c), c85235f (T5c; D9 comments), f17632e (T5d; approved observer/hook cause rewrites, 2 lines each). RED observed per task; group-1 characterization re-run green after each task. endedCause at exactly 5 sites.
- HEAD commit SHA: `f17632ef583ccb0787781d55fdbb0c4c5c9b0da6`
- Relevant work: `committed` — stash ref `none` (tracked files except intent-to-add; never applied)
- `git status --porcelain` (before checkpoint/checkbox writes):

```text

```

- Untracked file Git objects (including intent-to-add; stored with hash-object -w, never applied):

```text

```

- Next action: Gate at f17632e; group-2 review; T7 + group-1 nits; T8

### T7 and review nits

- Gate: T7 and review nits
- Commands/results:
b53bae8 (T7): six CHANGELOG Fixed entries verbatim; sub-agent-pattern.md Config and Depth Limiting (no '(default: 120)'); token-budget.md D10 sentence; @anchor:agentrun:policy at nested.go:182; TAGS.md 'Ceiling inheritance'; extra comment-only edit spec.go:28 (MaxTokens: negative is a config failure) - ledger row added here. 4fc31a9 (review nits, tests only, no existing assertion changed): context_end_test elapsed <5s and 15s result wait; max_tokens_flag_test asserts no 'budget exceeded:' line; SequentialCallTimersStartPerCall 2.5s replies under 4s timer, bounds [5s,10s) (test new in 004); TopLevelDeadlineReachesDescendants adds Cause==ceiling and errors.Is DeadlineExceeded (mutation at loop.go:63 fails it). Gates per commit ok. Gate at f17632e: gate-test-b46d453b7e27-20261130T022839Z exit 0. T8 non-gate audit at 4fc31a9: endedCause 5 sites; test-name check shows only the two renamed tests; cmd/pkg runner/other package diffs as allowed; existing test files changed only at approved rows, fact-map lines and D9 comments; full pkg/runner apidiff from 657bf35 empty; golangci-lint 0; make apidiff 0; ci-check integrity/vet/build 0; docs-lint --since 657bf35 0 findings.
- HEAD commit SHA: `4fc31a900560419bb07e58f9598744d2a988e1f8`
- Relevant work: `committed` — stash ref `b34caa0175dd6e9f5ac9fdc3af33559c3ffb92de` (tracked files except intent-to-add; never applied)
- `git status --porcelain` (before checkpoint/checkbox writes):

```text
 M docs/plans/054_agent_run_004_checkpoint.md
```

- Untracked file Git objects (including intent-to-add; stored with hash-object -w, never applied):

```text

```

- Next action: Completion gate and milestone review

### milestone review and ledger

- Gate: milestone review and ledger
- Commands/results:
R7 assertion ledger (base 657bf35, verified by the 004 milestone tests review):
Approved rewrites (milestone record rows tagged 004, Jaron 2026-11-29), each per its fact map:
- T3b internal/agentrun/call_agent_test.go TestExecuteCallAgent_DepthLimitReached: subtest `fixture` keeps the old literal/text/IsError verbatim (+ "remaining depth 0" comment); added subtests `not offered` (only read_file) and `run max_depth 1` (text (1), IsError true, 4 requests).
- T2b internal/agentrun/nested_result_test.go TestCallAgent_OwnCeilingsIgnored -> TestCallAgent_OwnCeilingsTighten: own-budget row final/2 -> reading/1; fixture, IsError check and own max_depth row unchanged.
- T5d internal/agentrun/observer_test.go:508-509 and hook_test.go:423-424: CauseRuntime -> CauseCancelled and message text; errors.Is(context.Canceled) and Msg/Err checks kept.
- T6 pkg/runner/negative_max_tokens_test.go TestRun_NegativeMaxTokensSingleShot -> TestRun_NegativeMaxTokensConfigError: 1 -> 0 requests, hello -> empty stdout, BudgetExceededError -> ConfigError (exact message, nil unwrap, nil Result), budget stderr line -> none; rows single-shot (old fixture), tool-using, dry run.
Added rows in existing tests: TestOptionsMapping_MaxTokens (-1 row + wantConfig branch; gofmt realignment only), TestPlan_FailurePrecedence (3 rows).
Comment-only edits: D9 list (spec.go:59,:65,:69-70,:119; run.go:268), TestCallAgent_DeadlineFromTopLevel doc (nested_run_test.go:418-420), extra spec.go:28 MaxTokens comment (T7), loop.go endedCause comment and anchor (4c9e5ed).
New-in-004 tests later adjusted (not pre-existing assertions): 4fc31a9 context_end_test elapsed <5s; max_tokens_flag_test no 'budget exceeded:'; SequentialCallTimersStartPerCall 2.5s/4s/[5s,10s); TopLevelDeadlineReachesDescendants adds Cause==ceiling and errors.Is DeadlineExceeded.
Passing unchanged: every other pre-existing test, incl. the 003 characterization suites, Bedrock parity, TestIntegration_Timeout_ContextDeadlineExceeded (exit 3), TestRun_BudgetTomlUsedWhenFlagZero; run in every per-task gate and the completion gates.
- HEAD commit SHA: `4c9e5ed40696b560846b7854707be327b2ab4f33`
- Relevant work: `uncommitted` — stash ref `d9203151f01aa29a5a8974bf363396aa6ace7bbd` (tracked files except intent-to-add; never applied)
- `git status --porcelain` (before checkpoint/checkbox writes):

```text
 M docs/plans/054_agent_run_004_implement.md
```

- Untracked file Git objects (including intent-to-add; stored with hash-object -w, never applied):

```text

```

- Next action: Final completion gate at the nits HEAD

### milestone review round 1

- Gate: milestone review round 1
- Commands/results:
Milestone review 657bf35..a6cbf94 round 1 (split): production APPROVED WITH NITS (endedCause anchor and branch comment - applied 4c9e5ed); tests APPROVED WITH NITS (accepted: TopLevelDeadlineReachesDescendants does not assert g was reached; cause_test tool row uses sh/sleep ~4s; positional level literals in hierarchy_test); records APPROVED WITH NITS (structured R7 ledger written in the previous entry; the T7 entry's 'Gate at f17632e' log gate-test-b46d453b7e27 ran at b46d453 = f17632e plus a docs/plans-only commit; agent-config.md timeout comments fixed 4c9e5ed; checklist T4a timing note added). Gate at a6cbf94: gate-test-a6cbf94cd5ae-20261130T023733Z exit 0. spec-lint on the checklist reports 4 stale citations after code moved (expected; base 657bf35). An interrupted shell command (stray stdin read) was stopped; only the ledger entry had been written, and this entry and the commit were rerun.
- HEAD commit SHA: `4c9e5ed40696b560846b7854707be327b2ab4f33`
- Relevant work: `uncommitted` — stash ref `be4cb59d75dd1fe888e232ce5d059bcf80fd87f7` (tracked files except intent-to-add; never applied)
- `git status --porcelain` (before checkpoint/checkbox writes):

```text
 M docs/plans/054_agent_run_004_checkpoint.md
 M docs/plans/054_agent_run_004_implement.md
```

- Untracked file Git objects (including intent-to-add; stored with hash-object -w, never applied):

```text

```

- Next action: Final completion gate at the nits HEAD

### completion

- Gate: completion
- Commands/results:
Completion gate at 1491155: factory-sync --wip exit 0 (ahead 143, behind 0); gate-test-1491155f8b38-20261130T024700Z go test -race ./... exit 0; golangci-lint run 0 issues; make apidiff 0; ci-check integrity/vet/build 0; docs-lint --since 657bf35 0 findings. Spec comparison: R1-R8 met per the three milestone review slices and slice reviews; Jaron's 004 approvals applied (B1, B2, P3); T8 mechanical audit at 4fc31a9 plus the 4c9e5ed comment/doc nits. Git status clean. Cap snapshot: planning failing rounds 1/3; milestone review round 1 passing (all slices APPROVED WITH NITS).
- HEAD commit SHA: `1491155f8b3838d28db5d72e641d1ab6f7a3d32c`
- Relevant work: `committed` — stash ref `none` (tracked files except intent-to-add; never applied)
- `git status --porcelain` (before checkpoint/checkbox writes):

```text

```

- Untracked file Git objects (including intent-to-add; stored with hash-object -w, never applied):

```text

```

- Next action: Push; resume 005 (refresh its 004-spec citations, then planning review)

## Limitations & blockers

- Limitations: 005 spec cites lines of the 004 spec that moved; refresh before 005 starts. mdbook not installed (docs.yml builds token-budget.md in CI). endedCause classifies by context state at classification time, so a provider error arriving just before a deadline/cancel may be labelled ceiling/cancelled (text and wrapped error unchanged).
- Blockers: none.
- Next action: Push; resume 005 (refresh its 004-spec citations, then planning review)
