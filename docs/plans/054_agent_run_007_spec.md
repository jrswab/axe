# Milestone 007: One serialized stderr shared by a top-level run and its descendants

## Context & Constraints

### Scope

This spec covers milestone 007 of [the milestone record](054_agent_run_milestones.md) (`054_agent_run_milestones.md:503`). Its outcome, verbatim:

- The top-level run owns one serialized stderr for itself and all its descendants, including the existing cleanup warning; one run-scoped wrapper, not independently wrapping each nested run.
- The top-level default stays `os.Stderr`; a direct `CallAgent` with nil `Parent.Stderr` prints nothing.
- Diagnostics stay byte-identical; no `pkg/runner` API change; no behavior or adoption change to cleanup, artifacts, memory or MCP work.

- **Acceptance.** A real focused `-race` RED before production proves both complete diagnostic records once, each, in either order — on an ordinary capture buffer through the existing 005 verbose-rejection path, via the new `internal/agentrun/stderr_serialization_test.go` and `TestRun_SerializesSiblingStderr` — and the proof does not replace 006's quiet-warning tests.

007 `needs: 003`. It is a new full-lane prerequisite for 005, not a replacement for 005 or 006. Jaron approved the split on 2026-12-02: "I approve a separate prerequisite to serialize shared stderr writes and prove the fix with a race test". The recorded 005 partial commit `3dec718d9eb85023fc670ca61cb2f2b187e417c9` is baseline, not adopted. 005 is re-recorded as `needs: 003, 007`; 006 keeps `needs: 003` and stays parked under P11 (`054_agent_run_milestones_parked.md` P11, P12).

**What 007 changes.** Exactly one thing: one run-scoped wrapper that serializes writes to the shared stderr owned by the top-level run, and is threaded through prepare, dispatch, and every descendant diagnostic, including the cleanup warning. It does not add or remove diagnostics, does not move ownership of artifacts/memory/MCP, and does not change 005's failure-line text or 005's verbose-line wording.

**Out of scope.** Preserve today's behavior at these boundaries:

- **005 (Nested Outcome cause text).** No `(cause: …)` change, no new line width, no new verbose-line wording. The failure projection at `internal/agentrun/nested.go:386-396` and its callers stay as they are.
- **006 (Artifacts and memory).** No `internal/memory` session, no `internal/artifact` lifecycle, no cleanup behavior change; 006 remains parked under P11. The serialized stderr writer is shared with the existing cleanup warning path, which lives in `prepare` today.
- **Top-level behavior.** `Options.Stderr` stays caller-owned; the top-level default stays `os.Stderr` (`pkg/runner/options.go:82-84`, `internal/agentrun/run.go:35-37`, `internal/agentrun/prepare.go:65-67`). Byte-identical diagnostics at every depth.
- No `pkg/runner` API change; `make apidiff` reports no change.

No `.mem/` corpus exists. Where this document and the source disagree, the source wins.

### Codebase today (verified at HEAD `95871e2`)

**The shared writer today.** The top-level run defaults its stderr once, in `prepare` (`internal/agentrun/prepare.go:64-68`), and again in `run.go` (`internal/agentrun/run.go:35-37`). Both use `os.Stderr` when `spec.Stderr` is nil. `Parent` carries `Stderr io.Writer` unchanged from the caller (`internal/agentrun/nested.go:27-42`); `dispatch.go` builds the `Parent` from the same `rs.stderr` (`internal/agentrun/dispatch.go:76-85`) and runs parallel sibling dispatches in goroutines (`internal/agentrun/dispatch.go:168-185`). Nothing serializes these writes.

**Diagnostics today.** A non-verbose run prints the existing cleanup warning and the top-level memory warnings (`internal/agentrun/prepare.go:213,217,224,226,350,352`). A verbose run prints the `[sub-agent] Calling` line (`internal/agentrun/nested.go:88-93`), the `[sub-agent] … completed in …` line (`internal/agentrun/nested.go:107-108`), the memory warnings prefixed `[sub-agent] ` (`internal/agentrun/nested.go:229,235,244,248,356,361`), and the failure projection's verbose line (`internal/agentrun/nested.go:386-396`). Direct `CallAgent` with nil `Parent.Stderr` prints nothing (`internal/agentrun/nested.go:27-42`).

**The sibling race.** Parallel sibling dispatch runs each `dispatch(call)` in its own goroutine (`internal/agentrun/dispatch.go:168-185`). Each goroutine calls `CallAgent`, which writes to the same `Parent.Stderr` via the `[sub-agent]` diagnostics, and `failureResult` (`internal/agentrun/nested.go:386-396`) plus the verbose `Calling` line (`internal/agentrun/nested.go:88-93`) emit to it too. Under `--verbose` on an ordinary capture buffer, concurrent `fmt.Fprintf` calls can interleave without a lock, and can tear a line.

**The cleanup warning.** The top-level cleanup path prints `artifacts preserved: <dir>` or `Warning: failed to clean up artifact directory %q: %v` through the same serialized writer (`internal/agentrun/prepare.go:350-356`; the lifecycle implementation `internal/artifact/lifecycle.go:179-181`).

### Settled decisions (milestone record; not re-evaluated)

- `compCompatibility`: stderr is outside the contract; the public API does not change (`COMPATIBILITY.md`; `pkg/runner/options.go:82-84`).
- Nested runs never stream; `[sub-agent]` diagnostics stay on stderr.
- One behavioral change is a documented bug fix with a CHANGELOG entry (`054_agent_run_milestones.md:116`).
- The `007` acceptance is the race test only; cleanup/artifact/memory/MCP behavior is untouched.

### Decisions (Factory, 2026-12-02)

- **D1 — One wrapper, run-scoped.** The top-level run owns one serialized stderr for itself and all its descendants. A single small wrapper type (`serializedStderr`) wraps the top-level writer, and prepare/dispatch thread the wrapper into every descendant instead of the raw writer. It is not created per nested run and is never re-wrapped per depth. The wrapper is a mutex-guarded writer with identity semantics: `Parent.Stderr` remains a `io.Writer`, `prepare`/`dispatch` pass the wrapper through, and the wrapper delegates writes to the underlying writer byte-identically.
- **D2 — Top-level default and direct-`CallAgent` silence.** A nil `spec.Stderr` defaults to `os.Stderr` before the wrapper is created (exactly as today). Direct `CallAgent` with nil `Parent.Stderr` prints nothing (today's behavior). Neither changes.
- **D3 — No deletion logic, no reordering.** The wrapper preserves every existing write's order per writer; no diagnostic is moved, added or removed. The existing `[mcp]` routing line (`internal/agentrun/dispatch.go:190-199`) and the top-level verbose diagnostics are byte-identical.
- **D4 — Serialization covers the cleanup warning.** The top-level cleanup warning and the nested cleanup path (today the same shared writer) use the serialized writer, so they never interleave with sibling diagnostics.
- **D5 — No API change.** No new `pkg/runner` exports; no `Parent` field change; no `Spec` field change.

## Requirements

### R1 — One serialized stderr per top-level run

- The top-level run owns one serialized writer. It wraps the writer prepared in `prepare`/`run.go` (after the `os.Stderr` default) and is threaded through `dispatch` into every `Parent` and through every descendant diagnostic, including the existing cleanup warning.
- Direct `CallAgent` with nil `Parent.Stderr` prints nothing. A non-nil `Parent.Stderr` uses exactly the writer the top-level run threaded down.
- Concurrent sibling dispatches never interleave a line in the shared writer. Each write is atomic enough that no partial line or torn record is observed.

**Acceptance.**
- A table-driven or fixture test through `CallAgent` under `parallel = true` with two overlapping siblings prints both complete diagnostic records once each, in either order, on an ordinary capture buffer, under `go test -race`.
- The top-level run's own verbose diagnostics (`[mcp] Routing tool …`, `Model: …`, `Tokens: …`, and the artifact preserved/warning lines) remain byte-identical.

### R2 — Race test proves both complete records once, each, in either order

- A real focused `-race` RED before production proves both complete diagnostic records once, each, in either order on an ordinary capture buffer, via `internal/agentrun/stderr_serialization_test.go` and `TestRun_SerializesSiblingStderr` — the focused proof path for this milestone, not a fixture inside the 005 or 006 suites. (If the orchestrator instead justifies an existing fixture path in review, that justification is recorded here; a bare fixture without this name would not satisfy this requirement.)
- The proof uses the existing 005 verbose-rejection path — a call whose verbose failure diagnostic is emitted by `failureResult` (`internal/agentrun/nested.go:386-396`) — with two parallel sibling calls that are each rejected under `--verbose`, never elapsed sleeps and never concurrent readers. Each of the two siblings emits its own exact, complete, single-line failure diagnostic `[sub-agent] <name> failed (cause: <cause>): <detail>` once each; either order is acceptable because sibling writes must be fully serialized, so the two records appear either as A-then-B or B-then-A and never interleave or tear. The rejection fixture is a single-line diagnostic, fixing the historical precedence of 005's multiline-detail behavior — this requirement must not change multiline production semantics (`nested.go:386-396` keeps its current multiline behavior; the fixture uses a single-line detail so both records are byte-exact and order-independent).
- The deterministic seam is a started top-level `Run` with actual parallel siblings (parent agent with `sub_agents = ["a", "b"]`, parent `parallel = true`, each sibling rejected verbosely as in `TestCallAgent_ParallelToolCalls` / the parallel-dispatch fixture in `internal/agentrun/nested_fixes_test.go`): `internal/agentrun/dispatch.go:168-185` launches parallel sibling dispatches as goroutines through `loop → dispatch → CallAgent`, so parallel writes to the shared writer are genuinely concurrent. This must not be read as standalone `CallAgent` dispatching siblings by itself — `CallAgent` (`internal/agentrun/nested.go`) handles a single tool call and dispatches at most one nested run; the sibling concurrency lives in the parent's dispatch loop. The test is deterministic only because it requires the started top-level run with two overlapping siblings, not because of `CallAgent` alone.
- The test does not depend on 006's quiet-warning tests and does not replace them. 006's serialized-stderr proof stays in 006's scope.
- The focused command is `-race` and fails before the fix.

**S1 (first vertical slice).** One slice: a started top-level Run with two parallel rejected siblings on an ordinary capture buffer, asserting both complete single-line failure diagnostics once each in either order under `go test -race`, paired with the run-scoped wrapper that serializes the shared stderr — end-to-end through the real dispatch path (not a unit test of the wrapper alone), and nothing else in the slice.

**Acceptance.**
- The focused test exits 1 before production and exits 0 after the wrapper is in place, on `go test -race` for the focused package.

### R3 — Byte-identical diagnostics and no API change

- Every existing diagnostic text, ordering and verbosity rule is byte-identical. Existing tests of verbose lines (`internal/agentrun/nested_verbose_projection_test.go`, `internal/agentrun/nested_result_test.go`, `internal/agentrun/run_test.go`) pass unchanged.
- `make apidiff` reports no change to `pkg/runner`.

**Acceptance.** The existing focused and package tests pass without edits; `make apidiff` is clean.

### R4 — No cleanup/artifacts/memory/MCP behavior change

- No cleanup, artifact, memory or MCP behavior change. The wrapper does not delete, skip, or reorder anything.
- No new `pkg/runner` exports; no CLI flag or flag-behavior change.

**Acceptance.** The existing cleanup warning, artifact and memory paths (`prepare.go:350-356`, `internal/agentrun/prepare.go:213-226`, `internal/artifact/lifecycle.go:179-181`) pass unchanged.

### R5 — Docs and gates

- CHANGELOG under `### Fixed` or `### Changed`, one entry, noting the serialization of shared stderr writes (a race-fix bug; stderr is outside the contract).
- `go test -race ./...`, `golangci-lint run`, `make apidiff` pass (`docs/plans/054_agent_run_milestones.md:392`).

**Acceptance.** Gates pass; 005 remains parked under P12 until it can be un-parked.

## Blockers

- None. The 005 partial commit `3dec718d9eb85023fc670ca61cb2f2b187e417c9` is baseline and is not adopted. 005 is not started by 007; 007 lands first and 005 then addresses its own remaining round-1 findings.
