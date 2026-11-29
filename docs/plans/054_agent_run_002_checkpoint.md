# Milestone Checkpoint

## Identity

- Milestone ID: `002`
- Milestone source: `/home/jaron/dev/axe/20261126-arch-improve/docs/plans/054_agent_run_milestones.md`
- Repository root: `/home/jaron/dev/axe/20261126-arch-improve`
- Branch: `20261126-arch-improve`
- Baseline / pre-existing changes: `git status --porcelain` empty at setup; plan artifacts under `docs/plans/` are ignored (`.gitignore:59`) and force-tracked.
- Start / milestone review base: `6baadba117f8bf754042e25cab86192910d5f079` (HEAD after 001 completion and push).

## Artifacts

- Spec: `/home/jaron/dev/axe/20261126-arch-improve/docs/plans/054_agent_run_002_spec.md`
- Implementation checklist: `/home/jaron/dev/axe/20261126-arch-improve/docs/plans/054_agent_run_002_implement.md`
- Checkpoint: `/home/jaron/dev/axe/20261126-arch-improve/docs/plans/054_agent_run_002_checkpoint.md`

## State

- Lane: `full` — moves the main execution engine into a new package (`internal/agentrun`) behind the public `runner.Run` contract (external contract, concurrency); fast-lane conditions fail.
- Current phase: `execute`
- Current task: none
- Task states — checklist checkboxes render from this list:
- T1: `checked`
- T2: `checked`
- T3: `checked`
- T4: `checked`
- T5: `unchecked`
- T6: `unchecked`
- T6a: `unchecked`
- T6b: `unchecked`
- T7: `unchecked`
- T7a: `unchecked`
- T7b: `unchecked`
- T8: `unchecked`
- T8a: `unchecked`
- T8b: `unchecked`
- T9: `unchecked`
- T10: `unchecked`
- T10a: `unchecked`
- T10b: `unchecked`
- T11: `unchecked`
- T12: `unchecked`
- T13: `unchecked`
- T14: `unchecked`
- T15: `unchecked`
- T16: `unchecked`
- T17: `unchecked`
- T18: `unchecked`
- T19: `unchecked`
- Milestone checkbox: `unchecked`
- Next safe action: S2 gate and reviews
- Last completed phase/task/gate and timestamp: S1 T1-T4, 2026-11-29T18:32:37.454242+00:00

## Gate evidence

### Decision ledger

Bootstrap (B002): `none`. Tool mapping as in 001: no `run_script` tool; Factory scripts run from `~/.agents/scripts/` with cwd = repository root. `code` → general-purpose, `review` → general-purpose briefed read-only, `explore` → Explore.

### Cap-state summary

Bootstrap (B002): no review gate yet; blockers `none`; unreviewed `none`; incomplete `none`; next: write spec.
Planning: shared failing rounds `0`; unresolved findings `none`; post-cap fixes/check `not applicable`.
Code review: none; combined outcome `not applicable`; round-four eligibility `not applicable`; progress `not applicable`.

### Bootstrap evidence B002

- Pre-selection sync (recorded in 001 completion): `factory-sync --wip` exit 0, ahead 40, behind 0, no change. 001 checked at 6baadba and pushed (`factory-gh push --require-open-pr` → PR 114).
- 002 `needs: 001`; 001 is checked. Preflight from this run's B001 still applies (same session, same worktree).
- HEAD `6baadba117f8bf754042e25cab86192910d5f079`; `git status --porcelain` empty.

### spec draft

- Gate: spec draft
- Commands/results:
Spec written by spec agent. spec-lint --root . docs/plans/054_agent_run_002_spec.md exit 0 (86 citations, 0 findings). Decisions D1-D10 in spec; blockers none. Planning review round 1 in flight.
- HEAD commit SHA: `58e2e3b8d68e2ea3e53d9a5c46be14fadc5743e9`
- Relevant work: `uncommitted` — stash ref `none` (tracked files except intent-to-add; never applied)
- `git status --porcelain` (before checkpoint/checkbox writes):

```text

```

- Untracked file Git objects (including intent-to-add; stored with hash-object -w, never applied):

```text

```

- Next action: Planning review round 1 of 002 spec

### planning review r1

- Gate: planning review r1
- Commands/results:
Planning review round 1 (spec): CHANGES REQUESTED. Blockers: (1) Options->Spec explicit/omitted mapping untested through runner.Run; (2) public hook->internal hook contract untested beyond allow/deny/stub. Nits 3-11: AGENTS.md:44,48 stale refs; validateMessages home; TestRun_ParamsOutput split; real-provider-via-Construct decision; stream_test.go/hook_mcp_test.go diff rule; R5 guard wording; R4 allow claim; R9 shared-state overclaim; nil stream writer vs SendStream. Decision D-AG1: update AGENTS.md:44,48 to name internal/agentrun (standing authorization: required doc update; report pending). Cap snapshot: Planning shared failing rounds 1; unresolved findings 1-11; fix dispatched to spec agent.
- HEAD commit SHA: `94028b909305293165047861819ad9cf8dce9638`
- Relevant work: `committed` — stash ref `none` (tracked files except intent-to-add; never applied)
- `git status --porcelain` (before checkpoint/checkbox writes):

```text

```

- Untracked file Git objects (including intent-to-add; stored with hash-object -w, never applied):

```text

```

- Next action: Spec fixes for review round 1, then planning review round 2

### planning review r2

- Gate: planning review r2
- Commands/results:
Planning review round 2 (spec, f1e17dc): APPROVED WITH NITS. All 11 round-1 findings resolved. Nits: (a) report D-AG1/D12 AGENTS.md edit to Jaron (PR Decided for you); (b) R4 allow-site list adds large_integer_args_test.go:402,:872 - fixed. spec-lint exit 0. Cap snapshot: Planning shared failing rounds 1; unresolved none. Next: checklist.
- HEAD commit SHA: `f1e17dc905337da4eca3382fce6aadfd7c95a6c6`
- Relevant work: `uncommitted` — stash ref `bd005f340ecd77d1aa75fded860c315b5592a046` (tracked files except intent-to-add; never applied)
- `git status --porcelain` (before checkpoint/checkbox writes):

```text
 M docs/plans/054_agent_run_002_checkpoint.md
 M docs/plans/054_agent_run_002_spec.md
```

- Untracked file Git objects (including intent-to-add; stored with hash-object -w, never applied):

```text

```

- Next action: Write 002 implementation checklist

### checklist draft

- Gate: checklist draft
- Commands/results:
Checklist written (T1-T19, 27 boxes) at fcac002. spec-lint exit 0 on spec and checklist. Decision D-AG2: exception lint repair; scope pkg/runner/stream_test.go errStream helper (no assertion) leaves pkg/runner in T12 because its only caller moves and golangci-lint fails on unused; eligibility local/reversible/in scope/no assertion change/no gate bypassed; report pending. Decision D-AG3: spec D11 extended so the agentrun copy of TestRun_CacheUsageBoundaries builds the real Anthropic provider via Spec.Construct against the same mock; keeps every fixture and assertion verbatim; report pending. Planning review round 1 of checklist in flight (shared failing rounds so far 1).
- HEAD commit SHA: `fcac002ea4308374dd34418281200324ece627d4`
- Relevant work: `committed` — stash ref `none` (tracked files except intent-to-add; never applied)
- `git status --porcelain` (before checkpoint/checkbox writes):

```text

```

- Untracked file Git objects (including intent-to-add; stored with hash-object -w, never applied):

```text

```

- Next action: Planning review of 002 checklist

### planning review checklist r1

- Gate: planning review checklist r1
- Commands/results:
Planning review round 1 (checklist, d0730bc): CHANGES REQUESTED. Blockers: T8b RED/concurrency test missing; test-helper landing schedule (lint between tasks); edge rows live-stdin-error and mid-stream-text-on-stdout lack tests. Nits 1-9 (T19 gate wording, D11 line 14/555, T6a-before-T6b, max-turns in T2 vs T8a, cancelled adapter test, T4 Failure recovery, prepare cleanup on failure, CallRecord wording, runState fields with first use). Cap snapshot: Planning shared failing rounds 2 (spec r1, checklist r1); fix dispatched to checklist agent; next is round 3 (last).
- HEAD commit SHA: `d0730bcda01e58a7f36d4b0b95fdd9ffd0fa933b`
- Relevant work: `committed` — stash ref `none` (tracked files except intent-to-add; never applied)
- `git status --porcelain` (before checkpoint/checkbox writes):

```text

```

- Untracked file Git objects (including intent-to-add; stored with hash-object -w, never applied):

```text

```

- Next action: Checklist fixes, then planning review round 2 of checklist (shared round 3)

### planning review checklist r2

- Gate: planning review checklist r2
- Commands/results:
Planning review round 2 (checklist, 544e952; shared round 3): APPROVED WITH NITS; all round-1 findings resolved. Nits applied by orchestrator: T2 ParamsOutput copy keeps original constructor (run_test.go:157-163) so capturingProvider has a caller; T4 unreachable 'dry run failed' branch dropped; TestRun_ParallelCallsOverlap bound 3s -> 10s. spec-lint exit 0. Cap snapshot: Planning shared failing rounds 2 of 3; unresolved none. Phase 3 begins. Decision D-AG4: per-task reviews batched per slice (S1 T1-T4, S2 T5-T11, S3 T12-T17, S4 T18-T19) with full coverage, as in 001 D1; report pending.
- HEAD commit SHA: `544e952c0448c6e589fd5df2e82b4463f021165e`
- Relevant work: `uncommitted` — stash ref `a33c599d1be531c62336088e327ff2fcf46a8447` (tracked files except intent-to-add; never applied)
- `git status --porcelain` (before checkpoint/checkbox writes):

```text
 M docs/plans/054_agent_run_002_checkpoint.md
 M docs/plans/054_agent_run_002_implement.md
```

- Untracked file Git objects (including intent-to-add; stored with hash-object -w, never applied):

```text

```

- Next action: Implement T1

### S1 T1-T4

- Gate: S1 T1-T4
- Commands/results:
S1 commits cf67dfd (T1), 5fb8379 (T2), 71f2a79 (T3), 53e1650 (T4). RED: T1 messages_test.go:98 stub nil; T2 run_test.go:61 / plan_test.go:129 stub Plan; T3 characterization passed pre-switch (go test -race -count=1 -run TestOptionsMapping ./pkg/runner); T4 failure_error_test.go:26 stub. Per-task gates ok; gofmt clean; golangci-lint 0. Gate gate-test-53e1650974b3-20261129T181120Z go test -race ./... exit 0. R2 evidence table (T3): new pkg/runner/options_mapping_test.go TestOptionsMapping_{Tools,Messages,MaxTokens,MCPServers,Stream,Timeout,NilWriters} through runner.Run; existing pins confirmed by go test -list: pkg/runner TestCredentialsOption_ParallelRun, TestRun_PreBuiltMessages_DryRun, TestMaxTurnsOption_{OverridesTOML,NegativeConfigError,ZeroKeepsTOMLAndDefault}, TestTools_UnknownNameConfigError, TestMCPServers_{DuplicateNameConfigError,DryRunMergedNoHeaders,RunDoesNotMutateOptions}, TestCredentialsOption_{LiveRunUsesOptions,OptionsWinOverEnv,UnsetUsesLookup}, TestRun_Streaming, TestRun_SingleShot_NoTools, TestToolHookSubAgentConfigError, TestRun_VerboseCacheCounts, TestRun_JSONOutput; cmd TestRun_{Success,ModelOverride,SkillOverride,WorkdirOverride,PromptFlag,StdinPiped,TimeoutPrecedence,BudgetExceeded_FlagOverridesToml,BudgetTomlUsedWhenFlagZero,ArtifactDirWorkdirResolution,KeepArtifactsPreservesDirectory,AutoGeneratedArtifactsCleanedUp}, TestIntegration_Streaming_JSON_Buffers. Reviews round 1 range 326fb65..53e1650: Standards APPROVED WITH NITS, Spec APPROVED WITH NITS, Design APPROVED WITH NITS. Nits: errors.As guard (stricter reviewer instruction over checklist T4 wording, Decision D-AG5, report pending), ProviderCall via mapProviderError, stale comment, AgentsDirs aliasing copy -> applied in S2 (T11 4835a85, 5d23ba7). Accepted smells: transitional duplication (removed T11), DryRunInfo double declaration (spec-mandated), long prepare (inherited).
- HEAD commit SHA: `5d23ba7f5d4fc049df1121183ac375d1276825ab`
- Relevant work: `committed` — stash ref `none` (tracked files except intent-to-add; never applied)
- `git status --porcelain` (before checkpoint/checkbox writes):

```text

```

- Untracked file Git objects (including intent-to-add; stored with hash-object -w, never applied):

```text

```

- Next action: S2 gate and reviews

## Limitations & blockers

- Limitations: none yet.
- Blockers: none.
- Next action: S2 gate and reviews
