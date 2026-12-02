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
- Current phase: `execute`
- Current task: S1 and S2: projection and early rejection
- Task states — checklist checkboxes render from this list:
- T1.1: `unchecked`
- T1.2: `unchecked`
- T1.3: `unchecked`
- T1.4: `unchecked`
- T2.1: `unchecked`
- T2.2: `unchecked`
- T2.3: `unchecked`
- T3.1: `unchecked`
- T3.2: `unchecked`
- T3.3: `unchecked`
- T3.4: `unchecked`
- T3.5: `unchecked`
- T4.1: `unchecked`
- T4.2: `unchecked`
- T4.3: `unchecked`
- T5.1: `unchecked`
- T5.2: `unchecked`
- T6.1: `unchecked`
- T6.2: `unchecked`
- T6.3: `unchecked`
- T7.1: `unchecked`
- T7.2: `unchecked`
- T7.3: `unchecked`
- T7.4: `unchecked`
- T8.1: `unchecked`
- T8.2: `unchecked`
- T8.3: `unchecked`
- T8.4: `unchecked`
- T8.5: `unchecked`
- T8.6: `unchecked`
- Milestone checkbox: `unchecked`
- Next safe action: Commit restart intent and sync, then preserve S1 RED and continue projection
- Last completed phase/task/gate and timestamp: Restart validation, S1/S2 ledger, and sync intent, 2026-12-02T11:27:52.886808+00:00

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

### 005-only reopen and R4 fixes in flight

- Gate: 005-only reopen and R4 fixes in flight
- Commands/results:
Jaron: “ok, let's unmlock 005”. Scope: unblock 005 planning only; 006/P11 stays parked. Read-only RESTART reconciliation found 005 blocked against P10, 3/3 failing planning rounds, failed post-cap check, no implementation checklist or completed tasks. No 005 spec or code changes since the recorded P10 check. HEAD bc0bf7013f918a7ef81581891b0e72b06d9d13bb and clean git status before work. milestone-entries -- docs/plans/054_agent_run_milestones.md exit 0, six entries; 003 dependency checked. factory-preflight --fix exit 0, all seven checks pass, no warnings. factory-sync --wip exit 0: launch/result bc0bf7013f918a7ef81581891b0e72b06d9d13bb, origin/master, ahead 163, behind 0, shared_files [], conflicts [], synced true. Decision ledger before action: finish P10’s documented corrective resume, limited to the ambiguous R4 citation and documenting the exact output facts already required by round-3 F5 (no product or test-assertion change). Re-run spec-lint and the independent read-only post-cap fix check only after correction, on current files. The prior failed check remains on record. The correction is local, reversible, in scope, preserves all requirements/tests, bypasses no gate or independent check, and resets no cap. No fourth planning review authorized. Keep 005 unchecked.
- HEAD commit SHA: `bc0bf7013f918a7ef81581891b0e72b06d9d13bb`
- Relevant work: `committed` — stash ref `none` (tracked files except intent-to-add; never applied)
- `git status --porcelain` (before checkpoint/checkbox writes):

```text

```

- Untracked file Git objects (including intent-to-add; stored with hash-object -w, never applied):

```text

```

- Next action: Correct the two P10 R4 findings in 005 spec, then run spec-lint.

### 005 R4 fix and spec-lint passed / post-cap check in flight

- Gate: 005 R4 fix and spec-lint passed / post-cap check in flight
- Commands/results:
Spec writer changed only R4 at 054_agent_run_005_spec.md:319: replaced the bare run.go:255-270 citation and pinned the full ceiling line, exact partial text, and is_error true in both JSON projections with a fixture below the existing truncation limit. No source or test edits. git diff --check exit 0. spec-lint --root /home/jaron/dev/axe/20261126-arch-improve docs/plans/054_agent_run_005_spec.md exit 0: 153 citations, 2 -run patterns, 0 findings. Planning failing rounds still 3/3. In flight: independent read-only verification of all round-3 post-cap fixes on this correction. This is not round 4. Do not change the parked status until the check passes.
- HEAD commit SHA: `bc0bf7013f918a7ef81581891b0e72b06d9d13bb`
- Relevant work: `uncommitted` — stash ref `632de2fae1ce7fdf98fe217f08ffa885df77e813` (tracked files except intent-to-add; never applied)
- `git status --porcelain` (before checkpoint/checkbox writes):

```text
 M docs/plans/054_agent_run_005_checkpoint.md
 M docs/plans/054_agent_run_005_spec.md
```

- Untracked file Git objects (including intent-to-add; stored with hash-object -w, never applied):

```text

```

- Next action: Verify round-3 fixes and both P10 corrections.

### 005 post-cap check returned a stale status note / mechanical correction in flight

- Gate: 005 post-cap check returned a stale status note / mechanical correction in flight
- Commands/results:
Independent post-cap fix check at bc0bf70 and corrected R4: F1 runtime deadline, F5 exact two JSON projections and nested/top-level separation, qualified citation, MCP scope and diagnostic count all verified. Overall FAIL solely for stale current-facing checkpoint text listing resolved P8 as an unresolved assertion-change decision. No cap reset and no fourth planning review. Decision ledger before action: annotate only the stale current-facing status as superseded by the recorded P8 approval; retain historical evidence verbatim. This fixes a local, reversible documentation contradiction inside P10, changes no assertion/acceptance, and bypasses no gate or independent check. Independently verify only that note afterward; do not rerun passed review scope.
- HEAD commit SHA: `bc0bf7013f918a7ef81581891b0e72b06d9d13bb`
- Relevant work: `uncommitted` — stash ref `c0a16c10110dbb3d0e0f05ef94e77859a45f3751` (tracked files except intent-to-add; never applied)
- `git status --porcelain` (before checkpoint/checkbox writes):

```text
 M docs/plans/054_agent_run_005_checkpoint.md
 M docs/plans/054_agent_run_005_spec.md
```

- Untracked file Git objects (including intent-to-add; stored with hash-object -w, never applied):

```text

```

- Next action: Correct and independently verify the stale current-facing P8 note.

### 005 P8 note verified / status reconciliation in flight

- Gate: 005 P8 note verified / status reconciliation in flight
- Commands/results:
Independent follow-up verified removal of the stale P8 string and the recorded approval. Final launch inspection found two stale cross-references: the checkpoint still lists historical P9 as an active blocker and historical P11 refers to 005 as still parked. In flight: update only current-facing status (mark P9 superseded; append a cross-reference preserving P11 history and 006 parking). Also replace the conditional-sounding clause in R4 with an explicit requirement that the bounded fixture emit both projections, preserving exact ceiling, partial text and error assertions and the distinction between nested and top-level. This local, reversible wording clarification changes no expected fact or assertion, stays inside existing F5, bypasses no gate, and resets no cap. Verify the changed lines independently and rerun spec-lint. No fourth planning review.
- HEAD commit SHA: `bc0bf7013f918a7ef81581891b0e72b06d9d13bb`
- Relevant work: `uncommitted` — stash ref `76915f868d0f504d5ba70982b1f411251cc9e36a` (tracked files except intent-to-add; never applied)
- `git status --porcelain` (before checkpoint/checkbox writes):

```text
 M docs/plans/054_agent_run_005_checkpoint.md
 M docs/plans/054_agent_run_005_spec.md
 M docs/plans/054_agent_run_milestones_parked.md
```

- Untracked file Git objects (including intent-to-add; stored with hash-object -w, never applied):

```text

```

- Next action: Reconcile current status and make the R4 fixture requirement explicit.

### P10 resolved / 005 ready for implementation checklist

- Gate: P10 resolved / 005 ready for implementation checklist
- Commands/results:
Independent read-only post-cap verification confirmed the F1 runtime deadline and F5 JSON projection fixes, the qualified citation, and the MCP and diagnostic wording. The initially failing stale P8 status note and related historical P9/P11 cross-references were corrected and independently verified. Final R4 verification confirmed the bounded fixture must emit both JSON projections, with exact ceiling and partial text and is_error true in each. Nested versus top-level checks unchanged. spec-lint --root /home/jaron/dev/axe/20261126-arch-improve docs/plans/054_agent_run_005_spec.md exit 0 (153 citations, 2 test patterns, 0 findings). docs-lint --since bc0bf70 exit 0 (docs-lint 1, 83 Markdown files, 0 findings). git diff --check exit 0, empty index and only the three 005 documentation records modified. P10 resolved. Prior failures remain recorded, planning failing rounds 3/3, no fourth planning review or cap reset. 005 stays unchecked, with strict per-task TDD and execution review gates still required. 006 stays parked under P11. Scope of the requested unlock ends here. In flight: commit only these records, sync clean and push to existing open PR #114.
- HEAD commit SHA: `bc0bf7013f918a7ef81581891b0e72b06d9d13bb`
- Relevant work: `uncommitted` — stash ref `1042c5ace9651933f83f5c13cf240244ba053620` (tracked files except intent-to-add; never applied)
- `git status --porcelain` (before checkpoint/checkbox writes):

```text
 M docs/plans/054_agent_run_005_checkpoint.md
 M docs/plans/054_agent_run_005_spec.md
 M docs/plans/054_agent_run_milestones_parked.md
```

- Untracked file Git objects (including intent-to-add; stored with hash-object -w, never applied):

```text

```

- Next action: Write the 005 implementation checklist from the corrected specification, under the existing planning cap and strict per-task TDD.

### 005 restart validated / checklist authoring in flight

- Gate: 005 restart validated / checklist authoring in flight
- Commands/results:
Jaron requested execution now. milestone-entries direct absolute path exit 0, six entries. factory-preflight --fix exit 0, seven passes and no warnings. repo-state and read-only RESTART verification: clean HEAD 6afcf82919dc23bc86232ffcb42a066821447b2c on 20261126-arch-improve, 005 unchecked/checklist-pending, 003 satisfied, P10 resolved, existing 3/3 planning cap, no task work or unresolved dispatch, 006 still parked P11. factory-sync --wip exit 0, base origin/master, same launch/result SHA, 164 ahead/0 behind, shared_files [], conflicts [], synced true. Full lane (public JSON result behavior and multiple execution paths). In flight: write the 005 implementation checklist from the verified spec, using strict behavioral RED→GREEN per task and the approved rewrite ledger. Planning cap remains 3/3; no fourth review. Require exit 0 spec-lint and independently verify the checklist against every requirement, including prior post-cap fixes. Keep 005 unchecked; no production edits yet.
- HEAD commit SHA: `6afcf82919dc23bc86232ffcb42a066821447b2c`
- Relevant work: `committed` — stash ref `none` (tracked files except intent-to-add; never applied)
- `git status --porcelain` (before checkpoint/checkbox writes):

```text

```

- Untracked file Git objects (including intent-to-add; stored with hash-object -w, never applied):

```text

```

- Next action: Draft and validate the 005 implementation checklist.

### 005 checklist lint failed / correction in flight

- Gate: 005 checklist lint failed / correction in flight
- Commands/results:
005 checklist created. spec-lint exit 1: six citation errors and twelve existing legacy-prefix occurrences reported by a premature Removed strings directive. An attempted checklist-pending update exited 2 because the checklist now exists; read-only inspection confirmed no checkbox or phase changed. Phase implement here is checklist authoring, not execution. Repair citations and retain the exact prefix check as an implementation acceptance gate. No source edits, no fourth planning review, and no 3/3 cap reset.
- HEAD commit SHA: `6afcf82919dc23bc86232ffcb42a066821447b2c`
- Relevant work: `uncommitted` — stash ref `e4c2dfe4fec849bb026e709df162363fe45876c0` (tracked files except intent-to-add; never applied)
- `git status --porcelain` (before checkpoint/checkbox writes):

```text
 M docs/plans/054_agent_run_005_checkpoint.md
```

- Untracked file Git objects (including intent-to-add; stored with hash-object -w, never applied):

```text

```

- Next action: Fix checklist lint findings and independently verify the checklist.

### 005 checklist verified / S1 test preparation in flight

- Gate: 005 checklist verified / S1 test preparation in flight
- Commands/results:
spec-lint --root /home/jaron/dev/axe/20261126-arch-improve docs/plans/054_agent_run_005_implement.md exit 0, 70 citations, 2 test patterns, 0 findings. Independent read-only verifier passed checklist coverage R1–R9, approved rewrites, explicit actual deadline failure, both bounded exact JSON projections, and strict RED-before-production sequencing. Three failing planning rounds retained, no additional planning review. Decision ledger: preserve the checklist in Git like the existing force-tracked 001–004 and 006 records; local reversible bookkeeping, no coverage or acceptance changes and no gate or cap bypass. Commit the two planning records only. In flight: pin the S1 fixed point, identify the approved old-to-new assertion facts for the first execution unit, then establish an independent behavioral RED before any S1 production edit. 006 remains parked.
- HEAD commit SHA: `6afcf82919dc23bc86232ffcb42a066821447b2c`
- Relevant work: `uncommitted` — stash ref `a6cecaccd9c1e9f00f5bf60988a8d119d1061545` (tracked files except intent-to-add; never applied)
- `git status --porcelain` (before checkpoint/checkbox writes):

```text
 M docs/plans/054_agent_run_005_checkpoint.md
```

- Untracked file Git objects (including intent-to-add; stored with hash-object -w, never applied):

```text

```

- Next action: Implement T1.1

### S1 fixed point and first behavioral RED in flight

- Gate: S1 fixed point and first behavioral RED in flight
- Commands/results:
Planning records committed e5201d4e9a5f433c3f81f20487b12bf9caa68777; clean launch for S1. Decision ledger: the literal no-legacy-prefix grep lists S2-owned sites at nested.go:64,73,89,98 and ceiling_depth_test.go:51–75,274. Preserve the exact gate and move its launch after the last planned S2 rewrite, not waive it. S1 adoption gates still run. Use real existing CallAgent fixture for behavioral RED, never compilation-only. S1 keeps partial response wiring in later approved R4/R5 slices; projection helper handles the partial-text contract now. Keep tests unchanged until an exact approved old-to-new ledger is recorded. Planning failures 3/3, task review failures 0, 006 not in scope.
- HEAD commit SHA: `e5201d4e9a5f433c3f81f20487b12bf9caa68777`
- Relevant work: `committed` — stash ref `none` (tracked files except intent-to-add; never applied)
- `git status --porcelain` (before checkpoint/checkbox writes):

```text

```

- Untracked file Git objects (including intent-to-add; stored with hash-object -w, never applied):

```text

```

- Next action: Prepare S1 table behavioral RED.

### S1 behavioral RED verified / handoff interruption

- Gate: S1 behavioral RED verified / handoff interruption
- Commands/results:
Independent test agent wrote new untracked internal/agentrun/nested_projection_test.go only. At e5201d4e9a5f433c3f81f20487b12bf9caa68777, go test ./internal/agentrun -run '^TestCallAgent_OutcomeProjection$' -v exited 1: four wrapped failures (config, runtime, ceiling before first call without partial text, cancelled during call) gave the old cause-less result and generic retry advice. The ok case passed. The test exercises real CallAgent with deterministic local fixtures, exact content, IsError and CallID. No production edits or existing assertion edits; all tasks remain unchecked. No partial-with-text or verbose behavior RED yet. User requested handoff at this point. Preserve the test and checkpoint, map each approved assertion before changing it, and resolve the S1/S2–S4 coupling with unchanged gates and strict behavioral RED before corresponding production edits. No new task or planning review dispatched. Planning failures 3/3; task reviews not started. 006 stays parked.
- HEAD commit SHA: `e5201d4e9a5f433c3f81f20487b12bf9caa68777`
- Relevant work: `uncommitted` — stash ref `7951b8da642387dfbe968651a21c13989d469ce5` (tracked files except intent-to-add; never applied)
- `git status --porcelain` (before checkpoint/checkbox writes):

```text
 M docs/plans/054_agent_run_005_checkpoint.md
?? internal/agentrun/nested_projection_test.go
```

- Untracked file Git objects (including intent-to-add; stored with hash-object -w, never applied):

```text
1dad613cd2bd66e3f4cbbcfbcf0b236e243cf5ed  "internal/agentrun/nested_projection_test.go"
```

- Next action: Preserve S1 RED and record approved fact map before production edits.

### Restart validation, S1/S2 ledger, and sync intent

- Gate: Restart validation, S1/S2 ledger, and sync intent
- Commands/results:
Milestone-entries --handoff /tmp/handoff-054.latest.md exit 0; 6 entries; resolved /home/jaron/dev/axe/20261126-arch-improve/docs/plans/054_agent_run_milestones.md. Preflight --fix exit 0; disk, tmp, origin, gates, Go, browsers and sandbox pass; no warnings. Restart: HEAD e5201d4e9a5f433c3f81f20487b12bf9caa68777, branch 20261126-arch-improve, upstream ahead 1/behind 0, base origin/master ahead 165/behind 0. Empty staged diff, no stash; expected checkpoint change and untracked RED test only. `git hash-object internal/agentrun/nested_projection_test.go` matches last gate (1dad613cd2bd66e3f4cbbcfbcf0b236e243cf5ed). Planning cap 3/3 preserved; no implementation reviews yet; 003 satisfied, 006 parked P11, milestone review base 14b9a9a727bde57e0bf6a737a229d14b77b994f0. PR read exit 0: #114 OPEN draft, head 6afcf82919dc23bc86232ffcb42a066821447b2c. In flight: commit only bookkeeping and run factory-sync --wip; setup sync ignores the known untracked RED, which stays in place and is not committed before passing. Do not apply checkpoint stash records.
Decision ledger S1/S2: execute the existing S1 then S2 implementation and couple any inseparable passing commit/review, measuring each slice independently. S1's exact legacy prefix grep runs at S2 close because the remaining early rejections are explicitly S2 scope. This is a local, reversible reorder on this branch, inside R1–R3, leaves every test, threshold and expected output intact, retains the exact grep and all tests and independent axes, and does not reset a cap. If passing requires a different acceptance/assertion change, park it. Retain existing S1 behavioral RED unchanged.
Approved fact map S1 (R1/R2, spec R9/B1, P6/P8, checklist T1.1–T1.4): P6 1–3,7–9: TestCallAgent_CheckOrder retains rejection vs later checks, bounded length (approved 4161→8341) and all side-effect checks; TestCallAgent_SetupFailureText and MCPFailureText retain their exact details, IDs/error flags and cases, with D1 cause labels and corresponding D2 advice (P4 skill details only in S7); TestExecuteCallAgent_MaxTurnsConfigured, NilGlobalConfigEnvOnly and SetupErrorText retain the same failed condition/detail, counts, IDs and error flags with D1/D2 runtime/config text. P8/B1 item 5 DeadlineCoversSetup retains deadline detail, prefix/suffix facts and time assertions, adds ceiling label and ceiling advice. P8/B1 item 1 cause_test.go text rows keep per-row deadline/ceiling, cancelled, live provider/runtime, expired-context config, and MCP-stall ceiling facts and all outcome assertions; only wrapper/advice changes now, partial running text only in S4. Bedrock parity R1/T1.2: nested failure rows retain exact agent/detail and runtime advice with runtime label; cancellation_after_request retains agent and context-cancel detail, uses cancelled label/advice; other rows and comparisons keep assertions unchanged.
Approved fact map S2 (R3/D5, T2.1–T2.3): EmptyAgentName, EmptyTask, AgentNotAllowed retain their distinct validation details, any IsError/CallID/request assertions, and exact check order; replace call_agent error prefix with config label, quoted agent and config advice. DepthLimitReached retains fixture/run limit decisions and all no-request/tool assertions; report D5 caller depth N=3 and N=1. P8/B1 items 6/7 DepthCheckOrder retains five rows and counts: first three become config as above; two depth rows retain N=0/N=5 under D5. OwnMaxDepthTightens retains grandchild rejection for x and caller depth N=2 under D5; other assertions unchanged. P6 item 6 verbose assertions stay for S6, not S2. Map does not authorize any other assertion changes.
- HEAD commit SHA: `e5201d4e9a5f433c3f81f20487b12bf9caa68777`
- Relevant work: `uncommitted` — stash ref `1274d1c1a2b1677d8cae06e094e3003f5d2e431d` (tracked files except intent-to-add; never applied)
- `git status --porcelain` (before checkpoint/checkbox writes):

```text
 M docs/plans/054_agent_run_005_checkpoint.md
?? internal/agentrun/nested_projection_test.go
```

- Untracked file Git objects (including intent-to-add; stored with hash-object -w, never applied):

```text
1dad613cd2bd66e3f4cbbcfbcf0b236e243cf5ed  "internal/agentrun/nested_projection_test.go"
```

- Next action: Commit restart intent and sync, then preserve S1 RED and continue projection

## Limitations & blockers

- Limitations: none yet.
- Blockers: P8 superseded — all eight P8 assertion rewrites approved by Jaron on 2026-12-01 (see `docs/plans/054_agent_run_milestones_parked.md` P8 resolution and `054_agent_run_milestones.md` approved-rewrite table); P9 superseded — historical failed Factory preflight lint prerequisite (`golangci-lint not found`); current Factory preflight lint prerequisite exit 0.
- Next action: Commit restart intent and sync, then preserve S1 RED and continue projection
