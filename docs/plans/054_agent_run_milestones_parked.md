# 054 Agent Run — Parked Items

Factory run on branch `20261126-arch-improve`, started 2026-11-29. Each item needs a decision from Jaron.

## P1 — 001: Nested `[retry]` changes an unapproved assertion (decision) — RESOLVED

**Resolution (2026-11-29).** Jaron replied "approved" to the recommendation below. The nested path now passes the sub-agent's `[retry]` to `Open`; the 911-913 rewrite and the cancellation text are applied; CHANGELOG and `retry.md` are updated; the milestone record lists the approval.

- **Milestone:** 001 (stays unchecked; 002–006 are blocked by 001 through their `needs:` chain).
- **Kind:** decision (assertion change outside the approved 001 rewrite list).
- **Evidence.**
  - The parity fixture gives every failure row `max_retries = 2` (`pkg/runner/bedrock_parity_test.go:889`).
  - Bedrock reports a cancelled request as a retriable timeout `ProviderError` (`internal/provider/bedrock.go:347-348`).
  - Once a nested run is wrapped in retry, `RetryProvider.Send` sees `ctx.Err() != nil` and returns `ctxCancelErr(ctx)`, which is plain `context.Canceled` (`internal/provider/retry.go:62-68`, `:101-113`).
  - The nested result text for row `cancellation_after_request` (`pkg/runner/bedrock_parity_test.go:858`) then changes from `failed - timeout: context canceled.` to `failed - context canceled.`, breaking `pkg/runner/bedrock_parity_test.go:925-929`. That row's only approved rewrite is tagged 005. The milestone record (`docs/plans/054_agent_run_milestones.md:338`) says Factory must stop rather than rewrite an unapproved assertion.
- **Recommendation.** Approve, for 001, the nested `cancellation_after_request` expectation `… failed - context canceled. You may retry or proceed without this result.` It matches what the main path already gets from the same retry decorator, and milestone 005 replaces the whole line anyway.
- **What the run did instead.** Built the rest of 001. The nested path calls `provider.Open` with a zero `RetryConfig` (today's single attempt), and the approved `bedrock_parity_test.go:911-913` rewrite is not applied. To finish: pass the sub-agent's `[retry]` to `Open` in the nested path, apply the 911-913 rewrite plus the cancellation text above, and update the CHANGELOG and `docs/src/configuration/retry.md:5` (which says sub-agent runs make one attempt). No separate one-attempt pin test exists; the 911-913 assertion is the only one.

## P2 — 002–006: blocked by 001 — RESOLVED

**Resolution (2026-11-29).** Unblocked by P1's resolution; the Factory run continues with 002.

- **Milestones:** 002 (`needs: 001`), 003 (`needs: 002`), 004, 005 and 006 (each `needs: 003`).
- **Kind:** blocker (dependency on parked milestone 001).
- **Evidence.** `docs/plans/054_agent_run_milestones.md:440,448,458,468,477`: each milestone needs 001 directly or through 002 and 003. Milestone 001 is unchecked because P1 is open.
- **Recommendation.** Decide P1. After that, finish 001's nested-retry step (listed under P1) and rerun Factory on this document. Every other 001 task is built, reviewed and gated on this branch.
- **What the run did instead.** Ended the run after 001. No work on 002–006 was started.

## P3 — 002: Negative `--max-tokens` panics a tool-using run (pre-existing bug; decision)

- **Milestone:** 002 (does not block it; recorded for a later fix).
- **Kind:** decision (fixing it changes user-visible behaviour, which milestone 002 forbids).
- **Evidence.** S2 design review: a negative `Options.MaxTokens` (CLI `--max-tokens -1`) on an agent with tools makes `budget.Exceeded` true at turn 0, the loop breaks with `resp == nil`, and `internal/agentrun/run.go` reads `resp.Content` (and `resp.StopReason` with `--verbose`), a nil dereference. The old engine did the same (`git show 6baadba:pkg/runner/run.go`: the loop's budget break at lines 623-624, then `resp.StopReason` at 761 under verbose and `resp.Content` at 769). `prepare` rejects a negative `MaxTurns` and TOML rejects a negative `budget.max_tokens` (`internal/agent/agent.go`), but nothing checks the flag/option value.
- **Recommendation.** Reject `MaxTokens < 0` in `agentrun.prepare` as a config error (exit 2), mirroring the negative `MaxTurns` check, with tests for the flag and the `runner.Options` value, plus a CHANGELOG Fixed entry. Today the process panics, so no working caller depends on the current behaviour.
- **What the run did instead.** Left the behaviour unchanged in 002 (no user-visible change allowed).

## P4 — 003: A sub-agent's missing-skill error shows an absolute path to the parent LLM (pre-existing; decision)

- **Milestone:** 003 (does not block it; recorded for a later decision).
- **Kind:** decision (security/opacity boundary; changing the text is a behaviour change outside 003's outcome).
- **Evidence.** 003 T1–T9 design review: when a sub-agent's `skill` file is missing, the `call_agent` tool result returned to the parent LLM reads `skill not found: tried <absolute config path>/axe/<skill>/SKILL.md`. AGENTS.md says sub-agent execution stays opaque and results do not expose files. The 003 characterization tests (`internal/agentrun/nested_result_test.go`, `TestCallAgent_SetupFailureText` skill row and `TestCallAgent_CheckOrder` skill row) pin today's text. Spec row 24 makes only provider-construct errors path-free (milestone 001).
- **Recommendation.** Decide whether nested setup failures (skill, files, workdir) should become path-free like the provider-construct errors. If yes, do it in 005 (Nested Outcome text), which already rewrites nested failure text, and update those two test rows as an approved rewrite.
- **What the run did instead.** Kept today's text in 003 (no behaviour change beyond the 003 outcome).

## P5 — 004: Two assertion changes outside the approved table (decision; milestone 004 parked)

- **Milestone:** 004 (parked; spec written at `docs/plans/054_agent_run_004_spec.md`, no code). 005 and 006 need only 003 and continue.
- **Kind:** decision (assertion changes outside the approved rewrite table; the milestone record says Factory must stop the milestone and report).
- **B2 (forces the park).** The 004 outcome requires a sub-agent's own `budget.max_tokens` to cap its subtree. The `own budget` row of `TestCallAgent_OwnCeilingsIgnored` (`internal/agentrun/nested_result_test.go:680-690`, asserted at `:708` and `:711`), added in 003 to pin today's "own budget ignored" behaviour, would change from content `final` / 2 requests to content `reading` / 1 request / `IsError` false. **Question:** approve this rewrite for 004? **Recommendation: approve** — the row exists to pin exactly the behaviour 004 is meant to change, and it becomes a tightening test.
- **B1 (avoidable; asked for completeness).** Should an explicit cancel of a top-level run report `cancelled`, and an expired top-level deadline `ceiling`, on the internal `Outcome`? That rewrites two internal assertions from `CauseRuntime` to `CauseCancelled` (`internal/agentrun/observer_test.go:508` `TestToolObserverCancelDuringDecision`, `internal/agentrun/hook_test.go:423` `TestToolHookCancelDuringDecision`), keeping their `errors.Is(context.Canceled)` and message checks. `runner.Run` errors and exit codes stay the same. **Recommendation: yes** (the outcome says "on the Outcome" without limiting it to sub-agents). If declined, 004 applies the new causes to Nested Runs only and both assertions stay.
- **What the run did instead.** Committed the 004 spec (spec-lint exit 0, not yet planning-reviewed) and moved on to 005 and 006. To resume: answer B2 (and B1), then rerun Factory; it restarts 004 at the spec's planning review.
