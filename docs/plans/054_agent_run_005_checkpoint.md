# Milestone Checkpoint

## Identity

- Milestone ID: `005`
- Milestone source: `/home/jaron/dev/axe/20261126-arch-improve/docs/plans/054_agent_run_milestones.md`
- Repository root: `/home/jaron/dev/axe/20261126-arch-improve`
- Branch: `20261126-arch-improve`
- Baseline / pre-existing changes: `git status --porcelain` empty at setup; plan artifacts under `docs/plans/` are ignored (`.gitignore:59`) and force-tracked.
- Start / milestone review base: `14b9a9a727bde57e0bf6a737a229d14b77b994f0` (HEAD after 004 was parked).

## Artifacts

- Spec: `/home/jaron/dev/axe/20261126-arch-improve/docs/plans/054_agent_run_005_spec.md`
- Implementation checklist: `/home/jaron/dev/axe/20261126-arch-improve/docs/plans/054_agent_run_005_implement.md`
- Checkpoint: `/home/jaron/dev/axe/20261126-arch-improve/docs/plans/054_agent_run_005_checkpoint.md`

## State

- Lane: `full` — changes the call_agent tool-result text the parent LLM reads (external contract) and the failure-to-cause mapping; fast-lane conditions fail.
- Current phase: `blocked`
- Current task: 005 planning-cap stop at P10
- Task states — checklist checkboxes render from this list:
none
- Milestone checkbox: `unchecked`
- Next safe action: Keep 005 parked at P10. On an authorized resume, correct the R4 JSON assertions and qualify the source citation. Require spec-lint exit 0 and retain the recorded cap state.
- Last completed phase/task/gate and timestamp: 005 post-cap fix check and parking, 2026-12-01T15:25:28.399755+00:00

## Gate evidence

### Decision ledger

Current decisions: none yet.

Bootstrap (B005): `none`. Tool mapping as in 001-004.

### Cap-state summary

Current snapshot: no review gate yet; planning failing rounds `0`; code review none; next: write spec.

### Bootstrap evidence B005

- 005 `needs: 003`; 003 is checked (5a38798). 004 is parked (P5) and is not a dependency of 005.
- Pre-selection: 004 parked at 14b9a9a; HEAD `14b9a9a727bde57e0bf6a737a229d14b77b994f0`; `git status --porcelain` empty. Sync recorded at 003 completion (ahead 115, behind 0).

### spec draft; parked

- Gate: spec draft; parked
- Commands/results:
Spec written (spec-lint exit 0, 152 citations); Decisions D1-D12; approved 005 rows identified (call_agent_test.go:41,65,86, depth text :107, bedrock_parity :932 and cancellation row). Blocker B1: twelve 003-era assertions pin the text 005 changes and are outside the approved table; the record's stop rule applies. Parked as P6 with the full list and a recommendation to approve. 006 checked against its outcome: parked as P7 without a spec (003 characterization tests pin artifact routing, AXE_ARTIFACT_DIR, verbose-only memory warnings and memory on ceiling). No unchecked, unparked milestone remains: run end.
- HEAD commit SHA: `71f75f45a3695296e371110ddde42432558575fd`
- Relevant work: `uncommitted` — stash ref `4bd605f2a802ac0972ae096e47ed58792455aca8` (tracked files except intent-to-add; never applied)
- `git status --porcelain` (before checkpoint/checkbox writes):

```text
A  docs/plans/054_agent_run_005_spec.md
 M docs/plans/054_agent_run_milestones_parked.md
```

- Untracked file Git objects (including intent-to-add; stored with hash-object -w, never applied):

```text

```

- Next action: Jaron answers P5, P6, P7; then rerun Factory

### restart after approvals and 004

- Gate: restart after approvals and 004
- Commands/results:
Restart (RESTART.md): Jaron approved P6 (twelve 003-era assertions) and P4 (nested setup text path-free, in 005) on 2026-11-29; rows in the milestone record's table. 004 completed and pushed (2db1ce7). The 005 spec (a334ded) predates 004 and must be re-grounded: 004 already maps context end to ceiling/cancelled (endedCause, five sites) at every depth, tracks budget per subtree, and changed nested.go/loop.go; 005 spec D6 and its 004-overlap section need updating; P4 adds path-free setup details. Amendment dispatched to the spec agent.
- HEAD commit SHA: `2db1ce7c663becf166b32754e8f704bf0333ffcd`
- Relevant work: `committed` — stash ref `none` (tracked files except intent-to-add; never applied)
- `git status --porcelain` (before checkpoint/checkbox writes):

```text

```

- Untracked file Git objects (including intent-to-add; stored with hash-object -w, never applied):

```text

```

- Next action: Spec re-grounding, then planning review round 1

### spec re-grounded; parked

- Gate: spec re-grounded; parked
- Commands/results:
Spec re-grounded on 004's code (spec-lint exit 0, 144 citations): P6 resolved into requirements, P4 added as D8/R8 (path-free nested setup details), D6 builds on 004's endedCause, 004-overlap section removed. New blocker B1: eight 004-era assertions pin the call_agent text 005 changes and are not in P6's list. Parked as P8. 006 needs only 003 and P7 approved its category, so the run continues with 006.
- HEAD commit SHA: `3b101ef99a1e265ba01758a565cb02353ae05b2e`
- Relevant work: `uncommitted` — stash ref `9c464b3d68fe949f8028e05481e8f04015e36c6f` (tracked files except intent-to-add; never applied)
- `git status --porcelain` (before checkpoint/checkbox writes):

```text
M  docs/plans/054_agent_run_005_spec.md
 M docs/plans/054_agent_run_milestones_parked.md
```

- Untracked file Git objects (including intent-to-add; stored with hash-object -w, never applied):

```text

```

- Next action: Jaron answers P8; then planning review of the 005 spec

### restart preflight and parking

- Gate: restart preflight and parking
- Commands/results:
Restart at 40cc009d8cb07393a6ee937e490136ecbb00447b on 20261126-arch-improve. `repo-state --commits 3` exit 0: no operation and zero staged, unstaged, untracked, or conflicted paths. `milestone-entries -- /home/jaron/dev/axe/20261126-arch-improve/docs/plans/054_agent_run_milestones.md` exit 0: six entries. `factory-preflight --fix` exit 1: gates fail (`lint: golangci-lint not found`); disk, tmp, origin, Go, browsers, and sandbox passed. `factory-preflight` recheck without --fix exit 1 with the same failure. A subagent saw `/home/jaron/.cache/pi-go-bin/golangci-lint` on a different PATH; that is not a pass in the Factory execution environment. Milestone shared verification requires `golangci-lint run`. P8 remains unresolved and still parks 005. No 005 task, review, or completion gate ran and no counter was reset. Current blockers supersede the older setup summary: P8 assertion-change decision and failed lint prerequisite. Exact checks not run: `go test -race ./...`, `golangci-lint run`, `make apidiff`, `make check`, and the focused checks in the 005 spec.
- HEAD commit SHA: `40cc009d8cb07393a6ee937e490136ecbb00447b`
- Relevant work: `committed` — stash ref `none` (tracked files except intent-to-add; never applied)
- `git status --porcelain` (before checkpoint/checkbox writes):

```text

```

- Untracked file Git objects (including intent-to-add; stored with hash-object -w, never applied):

```text

```

- Next action: Keep 005 parked at P8. Before any later resume, resolve P8 and obtain a passing Factory preflight in the Factory execution environment.

### P8 resolution and interactive restart preflight

- Gate: P8 resolution and interactive restart preflight
- Commands/results:
Jaron replied "I approve" on 2026-12-01 to approval of all eight P8 assertion rewrites. The approved-rewrite table, P8 parking record, and 005 spec B1 record the decision. No code or tests changed. Reconciled prior checkpoint HEAD 40cc009 with a0914be: df6e102 and a0914be changed records only. Verified historical stash objects; did not apply them. No current stash or untracked work to restore. milestone-entries exited 0 (6 entries). Interactive factory-preflight exited 0 with fetch and both gate commands found. The earlier overnight lint failure was not retested in that environment. 006 remains parked and out of scope. spec-lint timed out in the first Go test listing; retry exited 0 (144 citations, 2 -run patterns, 0 findings). Planning: shared failing rounds 0; unresolved review findings none (round 1 not dispatched); post-cap fixes/check not applicable.
- HEAD commit SHA: `a0914be29783827c181b8c2701440bc08fca2d8e`
- Relevant work: `uncommitted` — stash ref `cd5b2b26558702aec0defd33a699ee29bee57ce4` (tracked files except intent-to-add; never applied)
- `git status --porcelain` (before checkpoint/checkbox writes):

```text
 M docs/plans/054_agent_run_005_spec.md
 M docs/plans/054_agent_run_milestones.md
 M docs/plans/054_agent_run_milestones_parked.md
```

- Untracked file Git objects (including intent-to-add; stored with hash-object -w, never applied):

```text

```

- Next action: Run planning review round 1 of the 005 spec in this interactive worktree. Do not select 006.

### 005 spec planning review round 1

- Gate: 005 spec planning review round 1
- Commands/results:
Planning review at c6ea16ff49483ef624b9fb5f2abb4fc4ad64c578 returned CHANGES REQUESTED, complete. Six blockers: F1 D6/R2/R5 and edge cases overstate context-end reclassification; F2 R9 overstates path privacy; F3 D8/R8 treats skipped directory-walk errors as reachable; F4 D10/R7 does not distinguish a failure diagnostic from a physical stderr line for multiline details; F5 R1 conflicts with R4's JSON acceptance and CLI/library distinction; F6 D1/R4 excludes whitespace-only partial text while t5 says any partial text. P8 stays approved. Planning: shared failing rounds 1; unresolved findings F1–F6; post-cap fixes/check not applicable.
- HEAD commit SHA: `c6ea16ff49483ef624b9fb5f2abb4fc4ad64c578`
- Relevant work: `committed` — stash ref `none` (tracked files except intent-to-add; never applied)
- `git status --porcelain` (before checkpoint/checkbox writes):

```text

```

- Untracked file Git objects (including intent-to-add; stored with hash-object -w, never applied):

```text

```

- Next action: Reconcile review findings with the approved 005 source. Park any change to an approved acceptance criterion that needs a new decision.

### 005 spec planning review round 2

- Gate: 005 spec planning review round 2
- Commands/results:
Planning review at b42ee1321005117b1b28398439d594ea0e6d4051 returned CHANGES REQUESTED, complete. F3 and F6 resolved. F1 edge cases still overstate endedCause sites; F2 exclude MCP pass-through diagnostics from the D8 local path assurance; F4 phrase acceptance per diagnostic, not per physical line; F5 include messages[].tool_results[] projection and separate library/CLI checks. The reviewer also requires preflight evidence for the resume environment. Interactive factory-preflight rerun at this HEAD exited 0 with fetch and both gate commands found. Any 005 implementation restart is interactive only. P9 remains open for the overnight environment and 006 is unchanged. Planning: shared failing rounds 2; unresolved findings F1, F2, F4, F5 plus requirement to state the interactive preflight boundary in the spec; post-cap fixes/check not applicable.
- HEAD commit SHA: `b42ee1321005117b1b28398439d594ea0e6d4051`
- Relevant work: `committed` — stash ref `none` (tracked files except intent-to-add; never applied)
- `git status --porcelain` (before checkpoint/checkbox writes):

```text

```

- Untracked file Git objects (including intent-to-add; stored with hash-object -w, never applied):

```text

```

- Next action: Correct the remaining four draft findings and record the verified interactive preflight scope in the spec. Run spec lint and planning review round 3.

### 005 spec planning review round 3

- Gate: 005 spec planning review round 3
- Commands/results:
Complete CHANGES REQUESTED at ab18f00c4496f037f8b9a82e5a6791cfeb9716ae. F1: require an actual runtime failure under the expired context at an existing provider or MCP endedCause site. F5: assert exact result text and error flag in both emitted JSON projections and test nested-only and top-level library/CLI outcomes separately. Nits: qualify MCP baseline path wording, count failure diagnostics rather than physical lines, and supersede stale P8 status summaries. P8 is resolved (c6ea16f); 005 interactive preflight passed and P9 remains open for overnight. 006 is out of scope. Planning: shared failing rounds 3; unresolved findings F1, F5 and listed nits; post-cap fixes/check pending. No fourth planning review. Apply the named fixes, require spec-lint exit 0, and verify every fix in one read-only explore. Park if any fix cannot be verified.
- HEAD commit SHA: `ab18f00c4496f037f8b9a82e5a6791cfeb9716ae`
- Relevant work: `committed` — stash ref `none` (tracked files except intent-to-add; never applied)
- `git status --porcelain` (before checkpoint/checkbox writes):

```text

```

- Untracked file Git objects (including intent-to-add; stored with hash-object -w, never applied):

```text

```

- Next action: Apply the round 3 draft fixes only, then run spec-lint and one read-only post-cap check.

### 005 post-cap fix check and parking

- Gate: 005 post-cap fix check and parking
- Commands/results:
The single required read-only post-cap check returned FAIL. It verified the deadline examples and the scoped privacy, logging, and status corrections. It could not verify F5: R4 still does not require the complete ceiling line and exact partial text in each emitted JSON projection with is_error true. spec-lint exited 1 at docs/plans/054_agent_run_005_spec.md:319: ambiguous file citation run.go:255-270. Record both in parking item P10. P8 was resolved by Jaron's approval, recorded at c6ea16f. Interactive preflight passed. Overnight P9 was not revalidated and 006 remains parked. This current status supersedes earlier unresolved P8 summaries without altering historical evidence. Planning: shared failing rounds 3; unresolved findings F5 and the R4 citation; post-cap fixes/check failed; no fourth review or cap reset.
- HEAD commit SHA: `ab18f00c4496f037f8b9a82e5a6791cfeb9716ae`
- Relevant work: `uncommitted` — stash ref `fdd4c5343470e4bc7c765b1c7546c99af849ca30` (tracked files except intent-to-add; never applied)
- `git status --porcelain` (before checkpoint/checkbox writes):

```text
 M docs/plans/054_agent_run_005_checkpoint.md
 M docs/plans/054_agent_run_005_spec.md
 M docs/plans/054_agent_run_milestones_parked.md
```

- Untracked file Git objects (including intent-to-add; stored with hash-object -w, never applied):

```text

```

- Next action: Keep 005 parked at P10. On an authorized resume, correct the R4 JSON assertions and qualify the source citation. Require spec-lint exit 0 and retain the recorded cap state.

## Limitations & blockers

- Limitations: none yet.
- Blockers: P8 unresolved assertion-change decision; P9 failed Factory preflight lint prerequisite (`golangci-lint not found`).
- Next action: Keep 005 parked at P10. On an authorized resume, correct the R4 JSON assertions and qualify the source citation. Require spec-lint exit 0 and retain the recorded cap state.
