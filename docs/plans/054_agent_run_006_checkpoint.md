# Milestone Checkpoint

## Identity

- Milestone ID: `006`
- Milestone source: `/home/jaron/dev/axe/20261126-arch-improve/docs/plans/054_agent_run_milestones.md`
- Repository root: `/home/jaron/dev/axe/20261126-arch-improve`
- Branch: `20261126-arch-improve`
- Baseline / pre-existing changes: `git status --porcelain` empty at setup; plan artifacts under `docs/plans/` are ignored (`.gitignore:59`) and force-tracked.
- Start / milestone review base: `c55610758730435f0a2cd2237dbc1aa32f3899c0` (HEAD after 005 was parked again as P8).

## Artifacts

- Spec: `/home/jaron/dev/axe/20261126-arch-improve/docs/plans/054_agent_run_006_spec.md`
- Implementation checklist: `/home/jaron/dev/axe/20261126-arch-improve/docs/plans/054_agent_run_006_implement.md`
- Checkpoint: `/home/jaron/dev/axe/20261126-arch-improve/docs/plans/054_agent_run_006_checkpoint.md`

## State

- Lane: `full` — changes artifact and memory behaviour at every depth, removes the process-wide AXE_ARTIFACT_DIR setenv, adds internal/artifact lifecycle and internal/memory session types (concurrency, external behaviour); fast-lane conditions fail.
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
- T8: `unchecked`
- T9: `unchecked`
- T10: `unchecked`
- T11: `unchecked`
- T12: `unchecked`
- T13: `unchecked`
- T14: `unchecked`
- T15: `unchecked`
- Milestone checkbox: `unchecked`
- Next safe action: Implement T1
- Last completed phase/task/gate and timestamp: 006 checklist lint passed and T1 RED intent, 2026-12-01T22:22:04.308886+00:00

## Gate evidence

### Decision ledger

Current decisions: Jaron approved P7 on 2026-11-29 (category: 003-era assertions pinning nested artifact routing, AXE_ARTIFACT_DIR, verbose-only nested memory warnings and memory saved on a nested non-ok cause; the 006 spec lists them exactly). Row in the milestone record's table.

Bootstrap (B006): `none`. Tool mapping as in 001-005.

### Cap-state summary

Current snapshot: no review gate yet; planning failing rounds `0`; code review none; next: write spec.

### Bootstrap evidence B006

- 006 `needs: 003`; 003 is checked. 004 is checked (2db1ce7). 005 is parked (P8) and is not a dependency of 006.
- Pre-selection: HEAD `c55610758730435f0a2cd2237dbc1aa32f3899c0`; `git status --porcelain` empty; sync at 004 completion (ahead 144, behind 0).

### restart preflight and parking

- Gate: restart preflight and parking
- Commands/results:
Restart at 40cc009d8cb07393a6ee937e490136ecbb00447b on 20261126-arch-improve. Initial `repo-state --commits 3` exit 0: no operation and a clean worktree. `milestone-entries -- /home/jaron/dev/axe/20261126-arch-improve/docs/plans/054_agent_run_milestones.md` exit 0: six entries. `factory-preflight --fix` exit 1 and `factory-preflight` recheck exit 1: gates fail (`lint: golangci-lint not found`); disk, tmp, origin, Go, browsers, and sandbox passed. A subagent saw `/home/jaron/.cache/pi-go-bin/golangci-lint` on a different PATH; that does not verify Factory preflight. Milestone 006 needs 003, which is checked, and is not blocked by 005. Milestone 006 requires lint and is parked on the failed prerequisite. No spec, checklist, task, review, or completion gate ran and no counter was reset. Exact completion commands not run: `go test -race ./...`, `golangci-lint run`, and `make apidiff`.
- HEAD commit SHA: `40cc009d8cb07393a6ee937e490136ecbb00447b`
- Relevant work: `committed` — stash ref `cb01e13776f83c4090e91e23245e1d37db573a31` (tracked files except intent-to-add; never applied)
- `git status --porcelain` (before checkpoint/checkbox writes):

```text
 M docs/plans/054_agent_run_005_checkpoint.md
```

- Untracked file Git objects (including intent-to-add; stored with hash-object -w, never applied):

```text

```

- Next action: Keep 006 parked until Factory preflight can find golangci-lint in the Factory execution environment.

### run-end records lint and sync intent

- Gate: run-end records lint and sync intent
- Commands/results:
Run-end records check in flight: `docs-lint --since 40cc009d8cb07393a6ee937e490136ecbb00447b` on parking records. Run-end sync in flight after the parking commit on a clean tree: `factory-sync --wip` against origin/master. This sync does not reopen either milestone. The open draft is https://github.com/jrswab/axe/pull/114 as verified by `factory-gh gh pr view 114`. The CONTRIBUTING.md:227 submission checklist requires a CHANGELOG update, so this record-only change adds one Internal line without a product claim. No scope, acceptance, or assertions changed.
- HEAD commit SHA: `40cc009d8cb07393a6ee937e490136ecbb00447b`
- Relevant work: `committed` — stash ref `40c4444fa6454c0b27e29a3a9d4853d4618bdfb0` (tracked files except intent-to-add; never applied)
- `git status --porcelain` (before checkpoint/checkbox writes):

```text
 M CHANGELOG.md
 M docs/plans/054_agent_run_005_checkpoint.md
 M docs/plans/054_agent_run_006_checkpoint.md
 M docs/plans/054_agent_run_milestones_parked.md
```

- Untracked file Git objects (including intent-to-add; stored with hash-object -w, never applied):

```text

```

- Next action: Check the parking records, commit the run-end records, and sync before pushing to the open draft PR.

### run-end records lint result

- Gate: run-end records lint result
- Commands/results:
`docs-lint --since 40cc009d8cb07393a6ee937e490136ecbb00447b` exit 0. Header: `docs-lint 1: checks task-id, stale-milestone, broken-mem-link, stale-citation; changed since 40cc009d8cb07393a6ee937e490136ecbb00447b (merge-base 40cc009d8cb0)`. Result: 82 Markdown files, 0 findings. This records check is not the milestone completion gate.
- HEAD commit SHA: `40cc009d8cb07393a6ee937e490136ecbb00447b`
- Relevant work: `committed` — stash ref `294a2d11574f7f0fa550aaf28cfe8e6417294f45` (tracked files except intent-to-add; never applied)
- `git status --porcelain` (before checkpoint/checkbox writes):

```text
 M CHANGELOG.md
 M docs/plans/054_agent_run_005_checkpoint.md
 M docs/plans/054_agent_run_006_checkpoint.md
 M docs/plans/054_agent_run_milestones_parked.md
```

- Untracked file Git objects (including intent-to-add; stored with hash-object -w, never applied):

```text

```

- Next action: Sync the committed parking records before pushing to the open draft PR. Keep 005 and 006 parked.

### run-end sync result and push intent

- Gate: run-end sync result and push intent
- Commands/results:
`factory-sync --wip` exit 0: {"branch":"20261126-arch-improve","base":"origin/master","head_before":"df6e1027e78f16ce0b0ced51fe06d2b1fb687982","ahead":148,"behind":0,"shared_files":[],"conflicts":[],"synced":true}. HEAD stayed at df6e1027e78f16ce0b0ced51fe06d2b1fb687982. No merge or WIP commit was needed. In flight: commit this sync record, repeat `factory-sync --wip` on the resulting clean HEAD, then `factory-gh push --require-open-pr` for draft PR #114. The existing draft body does not reflect the latest milestone status. `factory-gh` provides no operation to edit it, so the committed parking file and checkpoints carry the current state.
- HEAD commit SHA: `df6e1027e78f16ce0b0ced51fe06d2b1fb687982`
- Relevant work: `committed` — stash ref `none` (tracked files except intent-to-add; never applied)
- `git status --porcelain` (before checkpoint/checkbox writes):

```text

```

- Untracked file Git objects (including intent-to-add; stored with hash-object -w, never applied):

```text

```

- Next action: Keep 006 parked at P9. Resume only after Factory preflight can find golangci-lint in the Factory execution environment.

### takeover and restart sync intent

- Gate: takeover and restart sync intent
- Commands/results:
User approvals: Q1 “yes take it over” grants this run sole writer for the worktree; Q2 “yes it may” approves replacing the planned stdio environment handoff with expansion of ${AXE_ARTIFACT_DIR} in configured HTTP MCP headers to the current run’s directory, leaving process and shell environments unchanged. No stdio support in this milestone. Full lane: filesystem lifecycle, nested run state, memory, and MCP integration. Restart at b1ddff2, upstream +0/-0, no operation, git status and cached diff empty. The ignored 006 spec is pre-existing local work; preserve it and track it as the canonical approved planning artifact. No 006 planning rounds, no code rounds. 005 P10 post-cap check failed; preserve three failing rounds and its parked state. 006 needs 003, not 005. factory-preflight --fix exited 0: disk 49.7 GB, tmp ext4, origin SSH, two gates, Go, three browsers, sandbox write all pass; no warnings; Go/uv/npm caches pruned and three stale tmp entries removed. P9 historical lint-tool prerequisite did not recur. milestone-entries --handoff /tmp/handoff-054.latest.md exited 0 with PASS six entries and RESOLVED_TARGET_JSON=/home/jaron/dev/axe/20261126-arch-improve/docs/plans/054_agent_run_milestones.md. In flight: commit checkpoint intent only, then factory-sync --wip on the clean launch HEAD.
- HEAD commit SHA: `b1ddff2836eac3ec9a845291e60cee8c767b67d5`
- Relevant work: `uncommitted` — stash ref `none` (tracked files except intent-to-add; never applied)
- `git status --porcelain` (before checkpoint/checkbox writes):

```text

```

- Untracked file Git objects (including intent-to-add; stored with hash-object -w, never applied):

```text

```

- Next action: Run factory-sync --wip after committing the intent.

### restart sync outcome and spec grounding intent

- Gate: restart sync outcome and spec grounding intent
- Commands/results:
factory-sync --wip exit 0. JSON: {"branch":"20261126-arch-improve","base":"origin/master","head_before":"e692bfbf38189da079f9f94af78bc99cece05fdb","ahead":154,"behind":0,"shared_files":[],"conflicts":[],"synced":true}. HEAD unchanged e692bfb, no merge or WIP. In flight: ground existing 006 spec under spec skill and record Q2/P9/ownership without editing checkboxes or assertions. Only 006 planning docs and parking record; do not reopen 005 P10.
- HEAD commit SHA: `e692bfbf38189da079f9f94af78bc99cece05fdb`
- Relevant work: `uncommitted` — stash ref `none` (tracked files except intent-to-add; never applied)
- `git status --porcelain` (before checkpoint/checkbox writes):

```text

```

- Untracked file Git objects (including intent-to-add; stored with hash-object -w, never applied):

```text

```

- Next action: Ground 006 spec and lint it before planning review round 1.

### 006 spec lint result and planning review round 1 intent

- Gate: 006 spec lint result and planning review round 1 intent
- Commands/results:
Spec skill grounding complete, Q2 recorded in plan and spec, P9 marked historical for this environment. git diff --check and git diff --cached --check exited 0; index holds only the 006 spec intent-to-add with empty cached diff. spec-lint --root /home/jaron/dev/axe/20261126-arch-improve docs/plans/054_agent_run_006_spec.md exit 0: 186 citations, 0 findings. docs-lint --since b1ddff2 exit 0: docs-lint 1, 82 Markdown files, 0 findings. In flight: commit these exact four records, then independent 006 spec planning review round 1; failing rounds 0 before review.
- HEAD commit SHA: `e692bfbf38189da079f9f94af78bc99cece05fdb`
- Relevant work: `uncommitted` — stash ref `1e7c617f2a41382f4a490b4911a3741f82ac0bea` (tracked files except intent-to-add; never applied)
- `git status --porcelain` (before checkpoint/checkbox writes):

```text
 M docs/plans/054_agent_run_006_checkpoint.md
 A docs/plans/054_agent_run_006_spec.md
 M docs/plans/054_agent_run_milestones.md
 M docs/plans/054_agent_run_milestones_parked.md
```

- Untracked file Git objects (including intent-to-add; stored with hash-object -w, never applied):

```text

```

- Next action: Run 006 spec planning review round 1.

### 006 spec planning round 1 outcome and fix intent

- Gate: 006 spec planning round 1 outcome and fix intent
- Commands/results:
Complete CHANGES REQUESTED at d2803be; shared failing rounds 1 of 3. F1 affected R4 outcomes vs unchanged formatter and dry-run diagnostics; F2 memory-enabled append attempt/success/failure; F3 distinguish library result and stdout JSON and CLI smoke; F4 restrict substituted directory to configured HTTP origin; F5 serialize warnings shared by sibling runs; F6 observe creation and cleanup before result and add runtime/remove-error evidence; F7 order lifecycle and HTTP handoff slices; F8 make apidiff plus exact pre-006 API comparison; N1 fix P7 citation. Decision ledger: Clarify only intended R4 outcome changes; preserve existing dry-run diagnostic text, since t6 changes live Run warnings. Implement the approved Q2 recipient boundary narrowly: only a header carrying a substituted run-local directory is origin-bound; preserve unrelated headers and existing general redirect/credential policy. Keep sibling serialization confined to run-owned diagnostics and do not require a concurrency-safe caller writer. No test assertion or approved acceptance is removed. In flight: address and independently verify reviewed spec fixes; no source changes.
- HEAD commit SHA: `d2803beaf794e65c9e187a187e6834379ab9a95c`
- Relevant work: `committed` — stash ref `none` (tracked files except intent-to-add; never applied)
- `git status --porcelain` (before checkpoint/checkbox writes):

```text

```

- Untracked file Git objects (including intent-to-add; stored with hash-object -w, never applied):

```text

```

- Next action: Fix round 1 spec findings and rerun planning lint.

### 006 spec fixes and round 2 intent

- Gate: 006 spec fixes and round 2 intent
- Commands/results:
Round 1 corrections F1–F8 and N1 applied; independent check identified ambiguous append text and compatible API gate naming, then both corrected. Retain make apidiff and compare the full exported API without the incompatible filter against e692bfb. git diff --check exited 0, no unrelated paths staged. spec-lint --root /home/jaron/dev/axe/20261126-arch-improve docs/plans/054_agent_run_006_spec.md exit 0: 187 citations, 0 findings. In flight: commit exact spec and checkpoint paths and dispatch planning review round 2, shared failing rounds 1 of 3.
- HEAD commit SHA: `d2803beaf794e65c9e187a187e6834379ab9a95c`
- Relevant work: `uncommitted` — stash ref `582ace18893327bc9eb9311a839744f391a4fa86` (tracked files except intent-to-add; never applied)
- `git status --porcelain` (before checkpoint/checkbox writes):

```text
 M docs/plans/054_agent_run_006_checkpoint.md
 M docs/plans/054_agent_run_006_spec.md
```

- Untracked file Git objects (including intent-to-add; stored with hash-object -w, never applied):

```text

```

- Next action: Dispatch independent planning review round 2 on the committed 006 spec.

### 006 spec planning round 2 outcome and fix intent

- Gate: 006 spec planning round 2 outcome and fix intent
- Commands/results:
Complete CHANGES REQUESTED at 4dda6fc; shared failing rounds 2 of 3. Findings: scope/R7 needs outcome exceptions for routing/setup/env while preserving templates; D7 and R6 must distinguish save attempt from append and assert actual CauseOK; both library cases must observe writes and check Result and stdout independently; origin binding must apply per request including SSE endpoint and redirects; split cleanup success cases and removal failure; preserve top-level stderr default vs direct nested nil; serialize before either quiet warning slice; paired Plan/live count warning fixture. No requests to broaden Q2: enforce its configured-recipient boundary per outgoing request, keep unrelated headers and redirect behavior. In flight: correct these exact findings only, independently inspect the edits, run spec-lint, then round 3. No acceptance or assertion weakened.
- HEAD commit SHA: `4dda6fcf60f63daa2df24581e2e3601cd2d2aae7`
- Relevant work: `committed` — stash ref `none` (tracked files except intent-to-add; never applied)
- `git status --porcelain` (before checkpoint/checkbox writes):

```text

```

- Untracked file Git objects (including intent-to-add; stored with hash-object -w, never applied):

```text

```

- Next action: Apply and inspect round 2 spec corrections.

### 006 spec fixes and round 3 intent

- Gate: 006 spec fixes and round 3 intent
- Commands/results:
Round 2 F1–F8 corrections applied and independently inspected. git diff --check and cached diff check exit 0; no unrelated staged paths. spec-lint --root /home/jaron/dev/axe/20261126-arch-improve docs/plans/054_agent_run_006_spec.md exit 0, 187 citations and 0 findings. In flight: commit the exact spec/checkpoint, then round 3 independent spec planning review. Shared failing rounds remain 2 of 3.
- HEAD commit SHA: `4dda6fcf60f63daa2df24581e2e3601cd2d2aae7`
- Relevant work: `uncommitted` — stash ref `9607a64e39ecbed5f5a287893609c984a827f166` (tracked files except intent-to-add; never applied)
- `git status --porcelain` (before checkpoint/checkbox writes):

```text
 M docs/plans/054_agent_run_006_checkpoint.md
 M docs/plans/054_agent_run_006_spec.md
```

- Untracked file Git objects (including intent-to-add; stored with hash-object -w, never applied):

```text

```

- Next action: Dispatch independent spec review round 3 on the committed 006 spec.

### 006 planning cap and post-cap correction intent

- Gate: 006 planning cap and post-cap correction intent
- Commands/results:
Complete CHANGES REQUESTED at 3a68c05. Shared planning failing rounds 3 of 3: no further planning reviews, no reset. Unresolved: (1) Scope and edge-case row still overstate unchanged results. (2) Save-path error uses save warning, not load warning; add actual CauseOK/no run error observations for path and append failures at each depth. (3) Both library fixtures must assert active parent tracking as applicable, exact Result and JSON independently, with writes observed. (4) Assert the new substituted header's origin boundary separately for redirects and SSE session POSTs; do not characterize this as a separate user-approved security policy. (5) Parallel nonverbose siblings must produce both exact warning lines once each in either order. Prior cleanup, slice ordering, and Plan/live count warnings resolved. Decision ledger: apply only required post-cap document corrections, keep acceptance and old assertions intact, run spec-lint and one independent explore check on every correction. If both pass, prepare checklist without another planning review and use strict per-task TDD. In flight: post-cap document corrections to 006 spec only.
- HEAD commit SHA: `3a68c051ee493955459560d0b24c418191a387a4`
- Relevant work: `committed` — stash ref `none` (tracked files except intent-to-add; never applied)
- `git status --porcelain` (before checkpoint/checkbox writes):

```text

```

- Untracked file Git objects (including intent-to-add; stored with hash-object -w, never applied):

```text

```

- Next action: Correct five remaining findings and verify every correction under the cap protocol.

### 006 post-cap independent check intent

- Gate: 006 post-cap independent check intent
- Commands/results:
The five required post-cap document corrections are applied. git diff --check and cached check exit 0. spec-lint --root /home/jaron/dev/axe/20261126-arch-improve docs/plans/054_agent_run_006_spec.md exit 0, 187 citations, zero findings. In flight: one read-only explore verifies each correction against cited source and milestone. This is the post-cap verification, not a fourth planning review. Shared failing rounds remain 3 of 3.
- HEAD commit SHA: `3a68c051ee493955459560d0b24c418191a387a4`
- Relevant work: `uncommitted` — stash ref `18c6f36622a5242a39b222ec5c421f0229b53b76` (tracked files except intent-to-add; never applied)
- `git status --porcelain` (before checkpoint/checkbox writes):

```text
 M docs/plans/054_agent_run_006_checkpoint.md
 M docs/plans/054_agent_run_006_spec.md
```

- Untracked file Git objects (including intent-to-add; stored with hash-object -w, never applied):

```text

```

- Next action: Independently verify each of the five post-cap corrections.

### 006 post-cap verification passed and checklist intent

- Gate: 006 post-cap verification passed and checklist intent
- Commands/results:
Independent read-only explore verified all five post-cap corrections against the spec and code, PASS for F1–F5; spec-lint exit 0 (187 citations). Shared planning failing rounds remain 3 of 3. Decision ledger: no fourth planning review and no cap reset. Use the Factory post-cap path: checklist with strict per-task TDD, verification of precise assertion rewrites before code, and all execution review axes/gates intact. In flight: read implement skill and draft the 006 checklist using the verified specification. Commit exact spec/checkpoint paths first.
- HEAD commit SHA: `3a68c051ee493955459560d0b24c418191a387a4`
- Relevant work: `uncommitted` — stash ref `f2263f5e6c9e6c7f4bdab8a4ae3c59bf5b700ce2` (tracked files except intent-to-add; never applied)
- `git status --porcelain` (before checkpoint/checkbox writes):

```text
 M docs/plans/054_agent_run_006_checkpoint.md
 M docs/plans/054_agent_run_006_spec.md
```

- Untracked file Git objects (including intent-to-add; stored with hash-object -w, never applied):

```text

```

- Next action: Write and lint the 006 implementation checklist under the post-cap protocol.

### 006 checklist draft and mechanical lint repair intent

- Gate: 006 checklist draft and mechanical lint repair intent
- Commands/results:
Checklist draft exists (ignored) with 15 pending tasks. spec-lint --root /home/jaron/dev/axe/20261126-arch-improve docs/plans/054_agent_run_006_implement.md exit 1, 54 findings: ambiguous run.go at 81, stale Parent at 110 and memory test name at 173, -run selections 97/139/150, and marker at 275 incorrectly treats retained fields as removed strings. Decision ledger: repair references and lint markup locally within 006 without changing gates, tests, assertions, or acceptance. Preserve executable TDD checks and exact existing test paths. Shared failing rounds stay 3 of 3. In flight: repair draft findings only.
- HEAD commit SHA: `aa2039d1da57f073842e123bd3d562d882fbbcc2`
- Relevant work: `uncommitted` — stash ref `none` (tracked files except intent-to-add; never applied)
- `git status --porcelain` (before checkpoint/checkbox writes):

```text

```

- Untracked file Git objects (including intent-to-add; stored with hash-object -w, never applied):

```text

```

- Next action: Resolve checklist lint findings, then rerun lint.

### 006 checklist lint passed and T1 RED intent

- Gate: 006 checklist lint passed and T1 RED intent
- Commands/results:
spec-lint --root /home/jaron/dev/axe/20261126-arch-improve docs/plans/054_agent_run_006_implement.md exit 0, 100 citations, 13 -run patterns, 0 findings. Mechanical corrections only: precise references, baseline vs new test selections, qualified retired fields, explicit prerequisite ordering for serialized cleanup diagnostics. Index verified: 006 checklist intent-to-add only, empty cached diff; sole pending tracked change is checkpoint. Git diff --check and cached check exit 0. Shared planning 3/3 with verified post-cap corrections and checklist lint pass. In flight: commit exact records, dispatch T1 one behavioral RED, no changed existing assertions.
- HEAD commit SHA: `aa2039d1da57f073842e123bd3d562d882fbbcc2`
- Relevant work: `uncommitted` — stash ref `635c33583380f14053900685add282c8dc34b413` (tracked files except intent-to-add; never applied)
- `git status --porcelain` (before checkpoint/checkbox writes):

```text
 M docs/plans/054_agent_run_006_checkpoint.md
 A docs/plans/054_agent_run_006_implement.md
```

- Untracked file Git objects (including intent-to-add; stored with hash-object -w, never applied):

```text

```

- Next action: Implement T1

## Limitations & blockers

- Limitations: none yet.
- Blockers: P9 failed Factory preflight lint prerequisite (`golangci-lint not found`).
- Next action: Implement T1
