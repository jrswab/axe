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
- Current phase: `blocked`
- Current task: none
- Task states — checklist checkboxes render from this list:
none
- Milestone checkbox: `unchecked`
- Next safe action: Jaron answers P5 (B2, B1); then planning review of the 004 spec
- Last completed phase/task/gate and timestamp: spec draft; parked, 2026-11-29T23:08:51.414027+00:00

## Gate evidence

### Decision ledger

Current decisions: none yet.

Bootstrap (B004): `none`. Tool mapping as in 001-003.

### Cap-state summary

Current snapshot: no review gate yet; planning failing rounds `0`; code review none; next: write spec.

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

## Limitations & blockers

- Limitations: none yet.
- Blockers: none.
- Next action: Jaron answers P5 (B2, B1); then planning review of the 004 spec
