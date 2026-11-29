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
- Current phase: `execute`
- Current task: none
- Task states — checklist checkboxes render from this list:
- T1: `unchecked`
- T2: `unchecked`
- T3: `unchecked`
- T4: `unchecked`
- T5: `unchecked`
- T6: `unchecked`
- T7: `unchecked`
- T7a: `unchecked`
- T7b: `unchecked`
- T7c: `unchecked`
- T8: `unchecked`
- T8a: `unchecked`
- T8b: `unchecked`
- T8c: `unchecked`
- T9: `unchecked`
- T10: `unchecked`
- T11: `unchecked`
- T11a: `unchecked`
- T11b: `unchecked`
- T12: `unchecked`
- T13: `unchecked`
- T13a: `unchecked`
- T13b: `unchecked`
- T14: `unchecked`
- T15: `unchecked`
- T16: `unchecked`
- Milestone checkbox: `unchecked`
- Next safe action: Implement T1
- Last completed phase/task/gate and timestamp: planning review checklist r2, 2026-11-29T21:53:35.387390+00:00

## Gate evidence

### Decision ledger

Bootstrap (B003): `none`. Tool mapping as in 001/002.

### Cap-state summary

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

## Limitations & blockers

- Limitations: none yet.
- Blockers: none.
- Next action: Implement T1
