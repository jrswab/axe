# 054 Agent Run — Parked Items

Factory run on branch `20261126-arch-improve`, started 2026-11-29. Each item needs a decision from Jaron.

## P1 — 001: Nested `[retry]` changes an unapproved assertion (decision)

- **Milestone:** 001 (stays unchecked; 002–006 are blocked by 001 through their `needs:` chain).
- **Kind:** decision (assertion change outside the approved 001 rewrite list).
- **Evidence.**
  - The parity fixture gives every failure row `max_retries = 2` (`pkg/runner/bedrock_parity_test.go:889`).
  - Bedrock reports a cancelled request as a retriable timeout `ProviderError` (`internal/provider/bedrock.go:347-348`).
  - Once a nested run is wrapped in retry, `RetryProvider.Send` sees `ctx.Err() != nil` and returns `ctxCancelErr(ctx)`, which is plain `context.Canceled` (`internal/provider/retry.go:62-68`, `:101-113`).
  - The nested result text for row `cancellation_after_request` (`pkg/runner/bedrock_parity_test.go:858`) then changes from `failed - timeout: context canceled.` to `failed - context canceled.`, breaking `pkg/runner/bedrock_parity_test.go:925-929`. That row's only approved rewrite is tagged 005. The milestone record (`docs/plans/054_agent_run_milestones.md:338`) says Factory must stop rather than rewrite an unapproved assertion.
- **Recommendation.** Approve, for 001, the nested `cancellation_after_request` expectation `… failed - context canceled. You may retry or proceed without this result.` It matches what the main path already gets from the same retry decorator, and milestone 005 replaces the whole line anyway.
- **What the run did instead.** Built the rest of 001. The nested path calls `provider.Open` with a zero `RetryConfig` (today's single attempt), and the approved `bedrock_parity_test.go:911-913` rewrite is not applied. To finish: pass the sub-agent's `[retry]` to `Open` in the nested path, apply the 911-913 rewrite plus the cancellation text above, and update the CHANGELOG and `docs/src/configuration/retry.md:5` (which says sub-agent runs make one attempt). No separate one-attempt pin test exists; the 911-913 assertion is the only one.
