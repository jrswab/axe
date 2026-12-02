# Milestone 007: One serialized stderr shared by a top-level run and its descendants

## Context & Constraints

### Scope

This spec covers milestone 007 of [the milestone record](054_agent_run_milestones.md) (`054_agent_run_milestones.md:503`). Its outcome, verbatim:

- The top-level run owns one serialized stderr for itself and all its descendants, including the existing cleanup warning; one run-scoped wrapper, not independently wrapping each nested run.
- The top-level default stays `os.Stderr`; a direct `CallAgent` with nil `Parent.Stderr` prints nothing.
- Diagnostics stay byte-identical; no `pkg/runner` API change; no behavior or adoption change to cleanup, artifacts, memory or MCP work.

- **Acceptance.** A real focused `-race` RED before production proves both complete diagnostic records once, each, in either order — on an ordinary capture buffer via the new `internal/agentrun/stderr_serialization_test.go` and `TestRun_SerializesSiblingStderr` (two actual sibling Nested Runs, both failing their provider call with distinct permanent errors) — and the proof does not replace 006's quiet-warning tests.

007 `needs: 003`. It is a new full-lane prerequisite for 005, not a replacement for 005 or 006. Jaron approved the split on 2026-12-02: "I approve a separate prerequisite to serialize shared stderr writes and prove the fix with a race test". The recorded 005 partial commit `3dec718d9eb85023fc670ca61cb2f2b187e417c9` is baseline, not adopted. **Draft-vs-approved distinction (2026-12-02).** Git chronology confirms the draft wording 'existing 005 verbose-rejection path' appeared after Jaron's exact approval of serialization and a race test, as a draft choice — not as an approved acceptance constraint or an existing assertion. Live proof wording is aligned to the real sibling provider-failure diagnostics through the same formatter and unchanged ordinary buffer; prior draft history is not re-scoped by this note. 005/006 remain parked; this is a wording/proof alignment, not a scope change.

005 is re-recorded as `needs: 003, 007`; 006 keeps `needs: 003` and stays parked under P11 (`054_agent_run_milestones_parked.md` P11, P12).

**What 007 changes.** Exactly one thing: one run-scoped wrapper that serializes writes to the shared stderr owned by the top-level run, and is threaded through prepare, dispatch, and every descendant diagnostic, including the cleanup warning. It does not add or remove diagnostics, does not move ownership of artifacts/memory/MCP, and does not change 005's failure-line text or 005's verbose-line wording.

**Out of scope.** Preserve today's behavior at these boundaries:

- **005 (Nested Outcome cause text).** No `(cause: …)` change, no new line width, no new verbose-line wording. The failure projection at `internal/agentrun/nested.go:386-396` and its callers stay as they are.
- **006 (Artifacts and memory).** No `internal/memory` session, no `internal/artifact` lifecycle, no cleanup behavior change; 006 remains parked under P11. The serialized stderr writer is shared with the existing cleanup warning path, which lives in `prepare` today.
- **Top-level behavior.** `Options.Stderr` stays caller-owned; the top-level default stays `os.Stderr` (`pkg/runner/options.go:82-84`, `internal/agentrun/run.go:35-38`, `internal/agentrun/prepare.go:65-68`). Byte-identical diagnostics at every depth.
- No `pkg/runner` API change; `make apidiff` shows no incompatible change against v1.11.0. Relative to the recorded 005 partial-commit baseline (`3dec718d9eb85023fc670ca61cb2f2b187e417c9`), no exported `pkg/runner` declaration changes — verified separately from any `make apidiff` clearance.

No `.mem/` corpus exists. Where this document and the source disagree, the source wins.

### Codebase today (verified at HEAD `03d9162`)

**The shared writer today.** The top-level run defaults its stderr once (`internal/agentrun/prepare.go:65-68`), and again in `run.go` (`internal/agentrun/run.go:35-38`). Both use `os.Stderr` when `spec.Stderr` is nil. `Parent` carries `Stderr io.Writer` unchanged from the caller (`internal/agentrun/nested.go:30-51`); `dispatch.go` builds the `Parent` from the same `rs.stderr` (`internal/agentrun/dispatch.go:76-85`) and runs parallel sibling dispatches in goroutines (`internal/agentrun/dispatch.go:168-185`). Nothing serializes these writes.

**Diagnostics today.** A non-verbose run prints the existing cleanup warning and the top-level memory warnings (`internal/agentrun/prepare.go:213,217,224,226,350,352`). A verbose run prints the `[sub-agent] Calling` line (`internal/agentrun/nested.go:88-93`), the `[sub-agent] … completed in …` line (`internal/agentrun/nested.go:107-108`), the memory warnings prefixed `[sub-agent] ` (`internal/agentrun/nested.go:229,235,244,248,356,361`), and the failure projection's verbose line (`internal/agentrun/nested.go:386-396`). Direct `CallAgent` with nil `Parent.Stderr` prints nothing (`internal/agentrun/nested.go:27-42`).

**The sibling race.** Parallel sibling dispatch runs each `dispatch(call)` in its own goroutine (`internal/agentrun/dispatch.go:168-185`). Each goroutine calls `CallAgent`, which writes to the same `Parent.Stderr` via the `[sub-agent]` diagnostics, and `failureResult` (`internal/agentrun/nested.go:386-396`) plus the verbose `Calling` line (`internal/agentrun/nested.go:88-93`) emit to it too. Under `--verbose` on an ordinary capture buffer, concurrent `fmt.Fprintf` calls can interleave without a lock, and can tear a line.

**The cleanup warning.** The top-level cleanup path prints `artifacts preserved: <dir>` or `Warning: failed to clean up artifact directory %q: %v` through the serialized writer: the wrapper `Run` assigns before the live `prepare` call, captured by the existing top-level cleanup — the failure-path cleanup on a preparation failure, and the deferred cleanup on success (`internal/agentrun/prepare.go:347-356`) — the same instance threaded through runtime dispatch and every descendant diagnostic. `Plan` (dry-run, lifecycle disabled) and the retained unadopted artifact lifecycle are untouched; no nested cleanup path exists today, so any future nested warning is out of scope.

### Settled decisions (milestone record; not re-evaluated)

- `compCompatibility`: stderr is outside the contract; the public API does not change (`COMPATIBILITY.md`; `pkg/runner/options.go:82-84`).
- Nested runs never stream; `[sub-agent]` diagnostics stay on stderr.
- One behavioral change is a documented bug fix with a CHANGELOG entry (`054_agent_run_milestones.md:116`).
- The `007` acceptance is the race test only; cleanup/artifact/memory/MCP behavior is untouched.

### Decisions (Factory, 2026-12-02)

- **D1 — One wrapper, run-scoped.** The top-level run owns one serialized stderr for itself and all its descendants. A single small wrapper type (`serializedStderr`) wraps the top-level writer, and prepare/dispatch thread the wrapper into every descendant instead of the raw writer. It is not created per nested run and is never re-wrapped per depth. The wrapper is a mutex-guarded writer with identity semantics: `Parent.Stderr` remains a `io.Writer`, `prepare`/`dispatch` pass the wrapper through, and the wrapper delegates writes to the underlying writer byte-identically.
- **D2 — Top-level default and direct-`CallAgent` silence.** A nil `spec.Stderr` defaults to `os.Stderr` before the wrapper is created (exactly as today). Direct `CallAgent` with nil `Parent.Stderr` prints nothing (today's behavior). Neither changes.
- **D3 — No deletion logic; per-emitter order only.** The wrapper serializes every write on the Run's stderr tree: per-emitter order is preserved (for a given emitter, its writes complete in its own order), writes across sibling goroutines are fully serialized but their relative order is unspecified, and external writers — anything outside the Run tree — are excluded. There is no cross-sibling ordering guarantee and no guarantee over anything outside the Run tree. No diagnostic is moved, added or removed. The existing `[mcp]` routing line (`internal/agentrun/dispatch.go:190-199`) and the top-level verbose diagnostics are byte-identical.
- **D4 — Serialization covers the cleanup warning.** The top-level cleanup warning uses the serialized writer, so it never interleaves with sibling diagnostics. There is no nested cleanup path today; when one exists it uses the same shared writer.
- **D5 — No API change.** No new `pkg/runner` exports; no `Parent` field change; no `Spec` field change.

## Requirements

### R1 — One serialized stderr per top-level run

- The top-level run owns one serialized writer. It wraps the writer prepared in `prepare`/`run.go` (after the `os.Stderr` default) and is threaded through `dispatch` into every `Parent` and through every descendant diagnostic, including the existing cleanup warning.
- Direct `CallAgent` with nil `Parent.Stderr` prints nothing. A non-nil `Parent.Stderr` uses exactly the writer the top-level run threaded down.
- Concurrent sibling dispatches never interleave a line in the shared writer. Each write is atomic enough that no partial line or torn record is observed.

**Acceptance.**
- A fixture test through the started top-level `Run` (the `TestRun_SerializesSiblingStderr` fixture in `internal/agentrun/stderr_serialization_test.go`) with two overlapping parallel siblings prints both complete diagnostic records once each, in either order, on an ordinary capture buffer, under `go test -race`.
- The top-level run's own verbose diagnostics (`[mcp] Routing tool …`, `Model: …`, `Tokens: …`, and the artifact preserved/warning lines) remain byte-identical.

### R2 — Race test proves both complete records once, each, in either order

- A real focused `-race` RED before production proves both complete diagnostic records once, each, in either order on an ordinary capture buffer, via `internal/agentrun/stderr_serialization_test.go` and `TestRun_SerializesSiblingStderr` — the focused proof path for this milestone, not a fixture inside the 005 or 006 suites. (If the orchestrator instead justifies an existing fixture path in review, that justification is recorded here; a bare fixture without this name would not satisfy this requirement.)
- The proof uses existing provider-call failures in two actual sibling Nested Runs — each nested run's provider call (`prov.Send` at `internal/agentrun/nested.go:345`) fails with a distinct, permanent, single-line error — through the verbose failure diagnostic emitted by `failureResult` (`internal/agentrun/nested.go:386-404`). No elapsed sleeps, no concurrent readers during `Run`, no production hook, no `[mcp]` routing line. The failure diagnostic stays single-line in the fixture; production multiline behavior is preserved unchanged (`nested.go:402-404` keeps its current multiline-compatible `[sub-agent] <name> failed (cause: <cause>): <detail>` formatting; the fixture's single-line detail keeps both records byte-exact and order-independent).
- Two literal, newline-terminated records are pinned — exactly one of each, in either order, each exactly once:
  - ``[sub-agent] "a" failed (cause: runtime): sibling-a provider failure`` (newline-terminated)
  - ``[sub-agent] "b" failed (cause: runtime): sibling-b provider failure`` (newline-terminated)

  The records carry `cause: runtime` because a provider-call failure is classified `Cause: endedCause(ctx, CauseRuntime)` at `internal/agentrun/loop.go:63` and the run is not in deadline context; the failure `Msg` is empty (`spec.go:74-85` — ProviderCall leaves Msg empty), so the detail is exactly the wrapped error text, e.g. `"sibling-a provider failure"`. The fixture errors are permanent and distinct — passed with no `[retry]` config, so the `Retry` decorator's `MaxRetries <= 0` passthrough applies (`internal/provider/retry.go:44-46`) and the raw inner `Send` error travels to the diagnostic. The fixture agents set no `[retry]`, `[budget]`, or MCP config and each sibling makes exactly one provider call.
- `[sub-agent] Calling …` lines and the top-level verbose diagnostics (`Model: …`, `Workdir: …`, `Skill: …`, `Files: …`, `Prompt: …`, `Timeout: …`, `Params: …`, the `[turn …]` lines, `Tokens: …`, and the artifact preserved/warning lines) also appear on the buffer and are accounted for separately — they are byte-identical production output and are NOT counted in the two-record assertion. The assertion accounts for the exact known nonfailure output byte-for-byte and compares all remaining bytes to exactly the two literal records above, either order — GREEN only; the RED buffer is not trusted for the two-record comparison.
- The deterministic seam is a started top-level `Run` with two actual parallel siblings:
  - Parent agent `"p"` with `sub_agents = ["a", "b"]` and `[sub_agents_config] parallel = true`; `Run` at `internal/agentrun/run.go:27` defaults, and `internal/agentrun/spec.go` threads `Verbose: true` (via `Spec`) so both siblings and the top-level run emit verbose diagnostics.
  - `internal/agentrun/dispatch.go:168-185` launches the two sibling `dispatch` calls as goroutines through `loop → dispatch → CallAgent`, so the sibling writes are genuinely concurrent. This must not be read as standalone `CallAgent` dispatching siblings — a single `CallAgent` handles one call and dispatches at most one nested run; the sibling concurrency lives in the parent's dispatch loop.
  - The test's `Spec.Construct` fake (the `funcProvider` pattern in `internal/agentrun/concurrency_test.go`) routes by system prompt: SYS-p emits one real turn of two `call_agent` tool calls (`agent`, `task` = `"task-a"`, `"task-b"`) with stop_reason `tool_use`, then, after receiving both tool results, emits a final `end_turn` turn; SYS-a and SYS-b each record the request, signal arrival on a shared `arrivals` channel (buffered, one send each), then wait — on a separate `release` channel — for BOTH named arrivals (`a` and `b`) before failing, and finally return a distinct error per sibling: `sibling-a provider failure` for a, `sibling-b provider failure` for b. A single coordinator goroutine waits for both distinct named arrivals (an `arrivals` channel carrying the sibling name), then releases both; the wait is bounded by a timeout, and a missing arrival is a fixture failure — the coordinator and the fakes are cancelled/cleaned up (wait-groups, channel-close, `t.Cleanup`) before the test fails. The error is returned from the fake's `Send`, which is the provider-call failure path. This is the race seam — an outside-stderr rendezvous, no sleeps, no output reads during `Run`, no concurrent readers — before the matched provider failures.
  - The test is executed synchronously: `Run(context.Background(), Spec{AgentName: "p", Prompt: ..., Stdin: strings.NewReader(""), Stderr: &buf, Verbose: true, Construct: fake})` — ordinary `bytes.Buffer` passed via `Spec.Stderr`, `Verbose: true` (via `Spec`), no race-reliant ordering assumptions. After `Run` returns (the bounded wait is cancelled and the coordinator and the fakes are cleaned up via wait-groups, channel-close and `t.Cleanup`), the test asserts from the buffer — GREEN only; there is no production hook in the fixture.
- The required RED is an actual `WARNING: DATA RACE` from the race detector on the sibling diagnostic writes to the buffer, with actual race stacks from the two sibling goroutines covering the two failure-record writes — not merely a test exit 1. Pre-rendezvous `[sub-agent] Calling` lines are a same-class race candidate (both siblings emit one before either reaches the fake), but are NOT a substitute for a RED covering the post-release failure writes if the race detector reports both — the acceptance requires the post-release failure-record writes to race.
- The test does not depend on 006's quiet-warning tests and does not replace them. 006's serialized-stderr proof stays in 006's scope.
- The focused command is `-race` and fails before the fix.

**S1 (first vertical slice).** One slice: a started top-level Run with two actual parallel sibling Nested Runs whose provider calls fail — on an ordinary `bytes.Buffer` passed through `Spec.Stderr`, asserting both complete single-line failure diagnostics once each in either order, under `go test -race` and a real `WARNING: DATA RACE` RED before production, paired with the run-scoped wrapper — end-to-end through the real dispatch path (not a unit test of the wrapper alone), and nothing else in the slice.

**Acceptance.**
- The focused test exits 1 before production and exits 0 after the wrapper is in place, on `go test -race` for the focused package.

### R3 — Byte-identical diagnostics and no API change

- Every existing diagnostic text, per-emitter ordering and verbosity rule is byte-identical. Existing tests of verbose lines (`internal/agentrun/nested_verbose_projection_test.go`, `internal/agentrun/nested_result_test.go`, `internal/agentrun/run_test.go`) pass unchanged.
- `make apidiff` shows no incompatible change to `pkg/runner` against v1.11.0. Relative to the recorded 005 partial-commit baseline (`3dec718d9eb85023fc670ca61cb2f2b187e417c9`), verify separately that no exported `pkg/runner` declaration changed — this is checked against the baseline, not merely via `make apidiff`.

**Acceptance.** The existing focused and package tests pass without edits; `make apidiff` shows no incompatible change against v1.11.0; no exported `pkg/runner` declaration differs from the baseline.

### R4 — No cleanup/artifacts/memory/MCP behavior change

- No cleanup, artifact, memory or MCP behavior change. The wrapper does not delete or skip anything; per-emitter order is preserved, writes across sibling goroutines are serialized with unspecified relative order, and external writers are excluded.
- No new `pkg/runner` exports; no CLI flag or flag-behavior change.

**Acceptance.** The existing cleanup warning, artifact and memory paths (`internal/agentrun/prepare.go:347-356`, `internal/agentrun/prepare.go:213-226`) pass unchanged.

### R5 — Docs and gates

- CHANGELOG under `### Fixed` or `### Changed`, one entry, noting the serialization of shared stderr writes (a race-fix bug; stderr is outside the contract).
- `go test -race ./...`, `golangci-lint run`, `make apidiff` pass (`docs/plans/054_agent_run_milestones.md:392`).

**Acceptance.** Gates pass; 005 remains parked under P12 until it can be un-parked.

## Blockers

- None. The 005 partial commit `3dec718d9eb85023fc670ca61cb2f2b187e417c9` is baseline and is not adopted. 005 is not started by 007; 007 lands first and 005 then addresses its own remaining round-1 findings.
