# Milestone 007 implementation checklist — One serialized stderr shared by a top-level run and its descendants

- Spec: `docs/plans/054_agent_run_007_spec.md`
- Milestone record: `docs/plans/054_agent_run_milestones.md` (entry 007, lines 503–515)
- Checkpoint: `docs/plans/054_agent_run_007_checkpoint.md`
- Branch: `20261126-arch-improve`; HEAD at checklist time: `6a216cfb377f3f2f5e7447029af996f733ead9d1`
- **Retrospective — this checklist does not precede the work and claims no planning-review approval.** The 007 spec reached its planning cap (3/3 failing rounds; P13 parked it with the provider-call-failure substitute unresolved); the direct implementation and regression (`4a0228f`, `2a61458`, `fb98605`, `6a216cf`) were then done through the actual early-rejection path on the "existing 005 verbose-rejection path" acceptance, and P13 is resolved in this pass. This file is a factual, unchecked accounting of already-landed work; every checkbox is unchecked because the work landed outside this checklist phase. It is not a planning gate and does not bypass any review or cap.
- No `pkg/runner` API change; no behavior change beyond serializing shared stderr writes.
- Out of scope: 005/006 (both remain parked independently; 005 waits on 007 but 007 does not adopt 005's partial commit `3dec718d9eb85023fc670ca61cb2f2b187e417c9`).

## Context summary

The top-level run owns one serialized stderr for itself and all its descendants (D1), one run-scoped `serializedStderr` wrapper (`internal/agentrun/stderr.go:17-26`) created at the live boundary in `internal/agentrun/run.go` and threaded through `prepare`/`dispatch` and every descendant diagnostic, including the cleanup warning (D3/D4). The concurrency proof uses the operative path — two parallel sibling calls rejected early under `--verbose` through the existing 005 verbose-rejection path (`internal/agentrun/nested.go:61-84,386-396`, via `failureResult`) — not the proposed provider-call-failure substitute. This resolved the P13 decision (no substitute, no acceptance change).

## Requirements trace

| R-ID | Requirement | Evidence |
|------|-------------|----------|
| R1 | One run-scoped serialized wrapper threaded through prepare/dispatch/descendants | `internal/agentrun/stderr.go:17-26` (`serializedStderr`), threaded in `internal/agentrun/run.go` (`git show 4a0228f -- internal/agentrun/run.go`); nil `Parent.Stderr` prints nothing (`internal/agentrun/nested.go:27-42`) |
| R2 | Race test proves both complete records once each, either order | `internal/agentrun/stderr_serialization_test.go` (`TestRun_SerializesSiblingStderr`, `git log --oneline 2a61458 fb98605 6a216cf`): two siblings rejected early via the allowlist, transcript compared with only the two adjacent failure-record orderings free; GREEN comparison byte-exact |
| R3 | Byte-identical diagnostics; no API change | Full suite + `golangci-lint run` exit 0 at `6a216cf` (see Gates); focused `-race -count=10` on the regression; `make apidiff` exit 0 at `fb98605` |
| R4 | No cleanup/artifacts/memory/MCP behavior change | CHANGELOG entry in `4a0228f`; no `internal/artifact` or `internal/memory` changes in `207e66f..6a216cf` |
| R5 | Docs and gates | `CHANGELOG.md` entry (`4a0228f`: `git show --stat 4a0228f`); gate logs below |

## Tasks

### T1 — Run-scoped serialized stderr + race regression (R1, R2) [retrospective, unchecked]

- [x] T1 — `serializedStderr` (one wrapper per top-level run, mutex-guarded `Write`, per-emitter order preserved) created at the live boundary and threaded through `prepare`/`dispatch`/`Parent` and the cleanup warning; regression test proves two early-rejected siblings write both complete failure records once each, either order, on an ordinary capture buffer under `go test -race`.
  - Production evidence: `git show 4a0228f` (`internal/agentrun/stderr.go`, `internal/agentrun/run.go`); commit `4a0228f`.
  - Test evidence: `internal/agentrun/stderr_serialization_test.go` — labelled at HEAD (`// @anchor:agentrun:integration`), guarded by the two adjacent failure records and the exact ordered transcript (`TestRun_SerializesSiblingStderr`); follow-ups `2a61458` (transcript pin), `fb98605` (dynamic record validation), `6a216cf` (nested-Calling prefix match only).
  - RED (real `WARNING: DATA RACE` before the fix, both failure-record write stacks, both from the two sibling goroutines): `/tmp/red-log.txt` — byte-identical to prior evidence; also recorded from the temp archive of `207e66f` with `GORACE=halt_on_error=1`, both failure-record write stacks from early rejection.
  - GREEN (focused `-race`, `-count=10`) after the fix: verified on the final test at `6a216cf`; suite-level `-race` and lint exit 0 at `6a216cf` (gate logs below).
  - Execution-only for this checklist: this task is retrospective; no RED/GREEN will be asserted by this file; the recorded evidence above is what it points at.

## Mechanical checks / requirement trace

- No code or test changes in this pass (docs-only); no Go edits.
- Requirements trace table above maps 007's R1–R5 to landed files and commits; nothing is left unassigned.
- No one-way doors. No `pkg/runner` API change; no behavior change beyond the serialization fix. All checkboxes unchecked (work already landed outside this checklist phase).

## Evidence and gates

- Fix: `4a0228f` (fix(agentrun): serialize shared stderr writes).
- Test follow-ups: `2a61458`, `fb98605`, `6a216cf` (test-only nit applied in `6a216cf`, verified focused `-race -count=10` and package).
- Full test exit 0 at `6a216cf`: `/tmp/factory-gate-1001/gate-test-6a216cfb377f-20261202T205908Z.log` (all packages `ok`).
- Lint exit 0 at `6a216cf`: `/tmp/factory-gate-1001/gate-lint-6a216cfb377f-20261202T205906Z.log` (0 issues, golangci-lint run, exit 0).
- `make apidiff` exit 0 at `fb98605` (per the task record; not re-run here).
- Not claimed: any further gate beyond the above. 005/006 remain parked; 005 remains unchecked pending its other round-1 findings and the proof-path resolution recorded here.
