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

## P3 — 002: Negative `--max-tokens` panics a tool-using run (pre-existing bug; decision) — RESOLVED

**Resolution (2026-11-29).** Jaron: "I agree with your recommendations." Recorded in the approved-rewrite table of `054_agent_run_milestones.md`.

- **Milestone:** 002 (does not block it; recorded for a later fix).
- **Kind:** decision (fixing it changes user-visible behaviour, which milestone 002 forbids).
- **Evidence.** S2 design review: a negative `Options.MaxTokens` (CLI `--max-tokens -1`) on an agent with tools makes `budget.Exceeded` true at turn 0, the loop breaks with `resp == nil`, and `internal/agentrun/run.go` reads `resp.Content` (and `resp.StopReason` with `--verbose`), a nil dereference. The old engine did the same (`git show 6baadba:pkg/runner/run.go`: the loop's budget break at lines 623-624, then `resp.StopReason` at 761 under verbose and `resp.Content` at 769). `prepare` rejects a negative `MaxTurns` and TOML rejects a negative `budget.max_tokens` (`internal/agent/agent.go`), but nothing checks the flag/option value.
- **Recommendation.** Reject `MaxTokens < 0` in `agentrun.prepare` as a config error (exit 2), mirroring the negative `MaxTurns` check, with tests for the flag and the `runner.Options` value, plus a CHANGELOG Fixed entry. Today the process panics, so no working caller depends on the current behaviour.
- **What the run did instead.** Left the behaviour unchanged in 002 (no user-visible change allowed).

## P4 — 003: A sub-agent's missing-skill error shows an absolute path to the parent LLM (pre-existing; decision) — RESOLVED

**Resolution (2026-11-29).** Jaron: "I agree with your recommendations." Recorded in the approved-rewrite table of `054_agent_run_milestones.md`.

- **Milestone:** 003 (does not block it; recorded for a later decision).
- **Kind:** decision (security/opacity boundary; changing the text is a behaviour change outside 003's outcome).
- **Evidence.** 003 T1–T9 design review: when a sub-agent's `skill` file is missing, the `call_agent` tool result returned to the parent LLM reads `skill not found: tried <absolute config path>/axe/<skill>/SKILL.md`. AGENTS.md says sub-agent execution stays opaque and results do not expose files. The 003 characterization tests (`internal/agentrun/nested_result_test.go`, `TestCallAgent_SetupFailureText` skill row and `TestCallAgent_CheckOrder` skill row) pin today's text. Spec row 24 makes only provider-construct errors path-free (milestone 001).
- **Recommendation.** Decide whether nested setup failures (skill, files, workdir) should become path-free like the provider-construct errors. If yes, do it in 005 (Nested Outcome text), which already rewrites nested failure text, and update those two test rows as an approved rewrite.
- **What the run did instead.** Kept today's text in 003 (no behaviour change beyond the 003 outcome).

## P5 — 004: Two assertion changes outside the approved table (decision; milestone 004 parked) — RESOLVED

**Resolution (2026-11-29).** Jaron: "I agree with your recommendations." Recorded in the approved-rewrite table of `054_agent_run_milestones.md`.

- **Milestone:** 004 (parked; spec written at `docs/plans/054_agent_run_004_spec.md`, no code). 005 and 006 need only 003 and continue.
- **Kind:** decision (assertion changes outside the approved rewrite table; the milestone record says Factory must stop the milestone and report).
- **B2 (forces the park).** The 004 outcome requires a sub-agent's own `budget.max_tokens` to cap its subtree. The `own budget` row of `TestCallAgent_OwnCeilingsIgnored` (`internal/agentrun/nested_result_test.go:680-690`, asserted at `:708` and `:711`), added in 003 to pin today's "own budget ignored" behaviour, would change from content `final` / 2 requests to content `reading` / 1 request / `IsError` false. **Question:** approve this rewrite for 004? **Recommendation: approve** — the row exists to pin exactly the behaviour 004 is meant to change, and it becomes a tightening test.
- **B1 (avoidable; asked for completeness).** Should an explicit cancel of a top-level run report `cancelled`, and an expired top-level deadline `ceiling`, on the internal `Outcome`? That rewrites two internal assertions from `CauseRuntime` to `CauseCancelled` (`internal/agentrun/observer_test.go:508` `TestToolObserverCancelDuringDecision`, `internal/agentrun/hook_test.go:423` `TestToolHookCancelDuringDecision`), keeping their `errors.Is(context.Canceled)` and message checks. `runner.Run` errors and exit codes stay the same. **Recommendation: yes** (the outcome says "on the Outcome" without limiting it to sub-agents). If declined, 004 applies the new causes to Nested Runs only and both assertions stay.
- **What the run did instead.** Committed the 004 spec (spec-lint exit 0, not yet planning-reviewed) and moved on to 005 and 006. To resume: answer B2 (and B1), then rerun Factory; it restarts 004 at the spec's planning review.

## P6 — 005: Twelve 003-era assertions pin the text 005 changes (decision; milestone 005 parked) — RESOLVED

**Resolution (2026-11-29).** Jaron: "I agree with your recommendations." Recorded in the approved-rewrite table of `054_agent_run_milestones.md`.

- **Milestone:** 005 (parked; spec written at `docs/plans/054_agent_run_005_spec.md`, spec-lint exit 0, not yet planning-reviewed; no code). Needs only 003.
- **Kind:** decision (assertion changes outside the approved rewrite table; the record's stop rule).
- **Evidence.** The 005 outcome (t5: `Error: sub-agent "X" failed (cause: <cause>) - <detail>. <advice>`, `Partial result:` on `ceiling`, `IsError` true for every non-`ok`, verbose line with cause printed once) changes these assertions, all added or moved in 003 after the t7 inventory and none in the approved table (full detail in the 005 spec, blocker B1):
  1. `internal/agentrun/nested_result_test.go` `TestCallAgent_CheckOrder` (all rows; long-name `wantLen` 4161 → 8341).
  2. `TestCallAgent_SetupFailureText` (:174, :181, :188-189) → `config` lines.
  3. `TestCallAgent_MCPFailureText` (:238 `runtime`, :246 `config`, :254 `runtime`, :264 `config`).
  4. `TestCallAgent_BudgetBeforeFirstCall` (:344-346 ceiling line; verbose count :351-352 2 → 1).
  5. `TestCallAgent_BudgetAfterResponse` rows "stop before tools" and "budget check before a later turn" (:421-422: `IsError` true, ceiling line plus `Partial result:`).
  6. `TestCallAgent_VerboseFailureLineCount` (:453 count 2 → 1; :522 needle `failed (cause: `).
  7. `internal/agentrun/call_agent_test.go:695` `TestExecuteCallAgent_MaxTurnsConfigured` (`failed (cause: runtime) - agent exceeded…`).
  8. `internal/agentrun/call_agent_open_test.go:201` `TestExecuteCallAgent_NilGlobalConfigEnvOnly` (`config` line).
  9. `call_agent_open_test.go` `TestExecuteCallAgent_SetupErrorText` (suffix :267; MissingKey, MissingRegion, MalformedModel `config`; UnknownProviderNoKey `runtime`).
  10. `internal/agentrun/nested_run_test.go:586-588` `TestRun_NestedBudgetSiblings` (sibling B ceiling line).
  11. `nested_run_test.go:629` `TestCallAgent_RetryWithinDeadline` (ceiling line).
  12. The shared constant `nestedResultSuffix` (`nested_result_test.go:30`).
- **Recommendation.** Approve all twelve as one decision: each pins exactly the text 005 is meant to change, and the new values follow from t5. The approved 005 rows (EmptyAgentName/EmptyTask/AgentNotAllowed, the depth text, the Bedrock parity nested rows and cancellation row) need no further approval.
- **What the run did instead.** Committed the 005 spec and parked 005. To resume: approve (or amend) the list, then rerun Factory; it restarts 005 at the spec's planning review. 005 overlaps with 004 are recorded in the 005 spec.

## P7 — 006: 003-era assertions pin the artifact and memory behaviour 006 changes (decision; milestone 006 parked, no spec) — RESOLVED

**Resolution (2026-11-29).** Jaron: "I agree with your recommendations." Recorded in the approved-rewrite table of `054_agent_run_milestones.md`.

- **Milestone:** 006 (parked before its spec; no artifacts or code). Needs only 003.
- **Kind:** decision (assertion changes outside the approved rewrite table; the record's stop rule). The approved 006 rows are only `cmd/run_test.go:3239,3294` and `:3319,3374`.
- **Evidence.** The 006 outcome (t6) changes behaviour that these 003 characterization tests pin:
  - `internal/agentrun/nested_run_test.go` `TestRun_NestedLeavesArtifactEnv` (assertion at :294): `AXE_ARTIFACT_DIR` equals the parent's directory during the parent's turn — 006 removes the setenv.
  - `nested_run_test.go` `TestRun_NestedArtifactRouting` (:349-350 parent dir has `a.txt` written by the child; :359 `Outcome.Artifacts` = `[a.txt]`; :372-374 grandchild `write_file` gets `artifact directory not configured`) — 006 gives each run its own `[artifacts]` settings and tracker, so the child no longer writes into the parent's directory and the parent's Artifacts no longer include it.
  - `internal/agentrun/nested_result_test.go` `TestCallAgent_MemoryWarnings` (:642 verbose-off rows want empty stderr) — 006 prints `[sub-agent]` memory warnings without `--verbose`.
  - `nested_result_test.go` `TestCallAgent_BudgetAfterResponse` (:427 memory entry written on the budget-ceiling rows) — 006 saves memory only on `ok`.
  - Likely also `TestRun_NestedBudgetSiblings` (A's memory entry) and any other 003 test asserting a nested memory entry on a non-`ok` cause; a 006 spec would produce the exact list.
- **Recommendation.** Approve rewriting the assertions that pin today's nested artifact routing, `AXE_ARTIFACT_DIR`, verbose-only nested memory warnings, and memory saved on nested `ceiling`, as one decision, and let the 006 spec list them exactly for confirmation. They were added in 003 to pin today's behaviour until 006.
- **What the run did instead.** Parked 006 without writing a spec (the stop rule would apply to the spec's output). To resume: approve the category above, then rerun Factory on this document.

## P8 — 005: Eight 004-era assertions pin the text 005 changes (decision) — RESOLVED

**Resolution (2026-12-01).** Jaron replied "I approve" to "Do you approve all eight?". All eight are approved as one decision, recorded in the approved-rewrite table of `054_agent_run_milestones.md` and in blocker B1 of the 005 spec. P9 (failed lint prerequisite) is unchanged and still open.

- **Milestone:** 005 (parked; spec re-grounded on 004's code at `docs/plans/054_agent_run_005_spec.md`, spec-lint exit 0, not yet planning-reviewed; no code). P6 and P4 are applied in the spec.
- **Kind:** decision (assertion changes outside the approved table; P6 was a specific list written before 004 added these tests).
- **Evidence (full detail in the 005 spec, blocker B1).** 004 wrote these to keep `call_agent` text byte-identical until 005:
  1. `internal/agentrun/cause_test.go` `TestRunNested_ContextEndCauses` "text" subtest, every row (shared suffix and deadline constants :136-137; deadline rows :199, :210, :221, :230, :250 — :250 also gains `Partial result:\nrunning`; cancelled rows :266, :284; runtime :297; config :308; MCP prefixes :321, :335; asserted :370-381).
  2. `ceiling_budget_test.go:51-52` `TestCallAgent_OmittedBudgetNeverTightens` (three rows → ceiling line + `Partial result:\nt2`).
  3. `ceiling_budget_test.go` `TestCallAgent_OwnBudgetTightens` (:229-230 partial `c2`; :262-263 partial `Delegating`; verbose line :273-275 → `[sub-agent] "g2" failed (cause: ceiling): budget exceeded before first LLM call`).
  4. `ceiling_deadline_test.go:157-158` `TestCallAgent_ZeroOwnSettingsNeverTighten` (ceiling + partial `t2`).
  5. `ceiling_deadline_test.go:576-579` `TestCallAgent_DeadlineCoversSetup` (ceiling prefix and advice).
  6. `ceiling_depth_test.go` `TestCallAgent_DepthCheckOrder` (:51, :57, :63 → `config` lines; :69, :75 → depth lines N 0 and 5; asserted :89).
  7. `ceiling_depth_test.go:274` `TestRun_OwnMaxDepthTightens` (depth line, N 2).
  8. `nested_result_test.go` `TestCallAgent_OwnCeilingsTighten` own-budget row (:688, asserted :708-709: `IsError` true, partial `reading`).
  - The spec treats 004's `run max_depth 1` subtest of `TestExecuteCallAgent_DepthLimitReached` as covered by the existing approved "004 (text in 005)" row.
- **Recommendation.** Approve all eight: each pins exactly the text (or the budget-ceiling-as-success result) that 005 changes; no cause, request-count, timing or order check changes, and after the rewrite they serve as 005's acceptance tests.
- **Evidence of approval.** Jaron's exact reply (2026-12-01): "I approve".
- **What the run did instead.** Committed the re-grounded 005 spec and moved on to 006 (needs only 003; P7 approved its assertion category).

## P9 — 005 and 006: Factory preflight lint prerequisite failed (failed gate)

- **Milestones (superseding status):** 005 is parked by P10 (planning-cap parking) — P8 is resolved (all eight P8 rewrites approved by Jaron) and the interactive 005 preflight passed, but 005's spec reached the planning review cap (round 3 CHANGES REQUESTED, post-cap explore check failed) and is parked at `docs/plans/054_agent_run_milestones_parked.md` P10; 005 remains unchecked and 006 remains parked pending P9 in the overnight environment; 006 needs only completed 003 and does not depend on 005. The historical P9 result below (failed gate) is unchanged.
- **Kind:** failed gate.
- **Evidence.** At startup HEAD `40cc009d8cb07393a6ee937e490136ecbb00447b`, the allowlisted Factory `factory-preflight --fix` and `factory-preflight` each exited 1 with `lint: golangci-lint not found`. Shared milestone verification requires lint (`docs/plans/054_agent_run_milestones.md:384`).
- **Recommendation.** The Factory script environment needs to resolve the declared `golangci-lint` binary, and preflight must pass before resuming 006. A subagent's cache binary on another PATH is not a Factory pass.
- **What the run did instead.** Parked 006 without implementation or completion checks and did not reopen P8.

- **Resolution (2026-12-01, current environment).** Current `factory-preflight --fix` exits 0 with all checks pass and no warnings at HEAD `e692bfbf`; the original P9 result above (exit 1, `lint: golangci-lint not found` at `40cc009`) is historical and remains unchanged. 006 does not depend on 005 and does not need to reopen P8 or P9.

## P10 — 005: Planning review cap — parked (cap)

- **Milestone:** 005 (parked; spec re-grounded on 004's code at `docs/plans/054_agent_run_005_spec.md`, no code). P6 and P8 rewrites are approved. 005 remains unchecked; 006 is unaffected and remains parked pending P9.
- **Kind:** cap (planning review cap reached; the record says stop reviewing and park when the post-cap check fails).
- **Cap state.** Round 3 returned complete CHANGES REQUESTED. Per the Factory skill, round 3 is the stop point: no fourth review and no cap reset. The single post-cap explore was run to check the fixes and failed.
- **Evidence.**
  - `docs/plans/054_agent_run_005_spec.md:319` (R4 acceptance) does not require both the complete ceiling line plus the exact partial text in each of `tool_call_details[].output` and `messages[].tool_results[].content` (both with `is_error` true).
  - `docs/plans/054_agent_run_005_spec.md:319` — spec-lint exited 1: ambiguous file citation `run.go:255-270` (should be `pkg/runner/run.go:255-270`).
- **Recommendation.** On a later resume, correct both issues in R4: (1) require the full expected ceiling line plus the exact partial text in each of `tool_call_details[].output` and `messages[].tool_results[].content` (both with `is_error` true); (2) fix the ambiguous citation `run.go:255-270` → `pkg/runner/run.go:255-270`. Then rerun spec-lint and require exit 0 before planning review resumes. Do not run a fourth review or reset the cap; the recorded cap state stands.
- **What the run did instead.** Recorded this parking, corrected the P9 superseding-status line (P9's historical failed-gate evidence unchanged), and left the 005 checkpoint and spec edits intact. No fourth review, no cap reset.

**Resolution (2026-12-01, current environment).** The R4 citation was qualified and both JSON projections now require the whole ceiling line, exact partial text, and `is_error: true` for the bounded fixture. spec-lint exit 0, 153 citations and zero findings. Independent post-cap verification passed the specification corrections and found one stale P8 status note. That note was corrected and independently verified. P10 no longer parks 005, which remains unchecked and is ready for the checklist phase under the existing three-failure planning cap. No fourth planning review or cap reset. P11 remains unchanged.

## P11 — 006: T1 test-first chronology unproven and cleanup root trust undefined (blockers; milestone 006 parked)

- **Milestone:** 006 (parked, `full` lane; spec `docs/plans/054_agent_run_006_spec.md`, checklist `docs/plans/054_agent_run_006_implement.md` at `aa2039d`; no adoption of the partial commit; no 005/006 code started beyond T1). 005 remains parked P10 (P8 resolved). 001–004 checked.
- **Kind:** blocker (failed prerequisite / review-gate evidence; no one-way doors; acceptance and caps unchanged).
- **Retained partial commit.** `d25d67eeda581d7086060ae955379d4be47a704d` — TAGS.md, checkpoint and `internal/artifact/lifecycle{,_test}.go`; T1 scope only. Whole-suite gate at `5d494b6` passed (`go test -race ./...`, docs-lint 0 findings, records-stale-check 0 findings). No task review rounds started beyond round 1; planning failing rounds remain 3/3; no cap reset.
- **Review round 1 (range `95c0a73..5d494b6`, all three axes CHANGES REQUESTED, task failing rounds 1, none pass).** Cite checkpoint `docs/plans/054_agent_run_006_checkpoint.md` (T1 review round 1 failed / T1 reconciliation outcome sections). Specific findings:
  - Standards: typed operation discriminators; generated tracker and leaf-error coverage; missing incremental RED sequence; duplicate/middle-man nit.
  - Spec: typed operation discriminators; table coverage and leaf-error coverage; unproved RED chronology.
  - Design risk: leaf error; collision exhaustion and format coverage; nil diagnostic writer; cleanup root trust/data integrity; typed operation discriminators.
- **Blocker 1 — required T1 test-first chronology for expanded assertions is unavailable.** The exact initial RED (`TestArtifactLifecycle_ResolutionTable`, blob `6e914f5fcf73f58743d9fce785a8f524c363dedd`) and the new D4 RED (`TestArtifactLifecycle_GeneratedLeafClaimIsExclusive`, blob `5e56c2c988b3197ad75534b57da9665edb09fb0c`) are verified; the passing suite is verified; the chronology for the expanded T1 assertions is not. `054_agent_run_006_implement.md:15–17` and `:44–50` require a per-task RED before any production edit and the incremental GREEN cycles. No contemporaneous RED evidence remains recoverable for the expanded assertions. Do not claim chronology or loosen requirements.
- **Blocker 2 — cleanup root trust / data integrity (security decision needed).** High stakes: which directory may the generated cleanup remove if a cache ancestor is replaced between claim and cleanup? `054_agent_run_006_spec.md:165–168` (D4) defines the location, format and non-takeover; D8 (`054_agent_run_006_spec.md:180–183`) defines the package-boundary entry but neither specifies what cleanup may delete if a cache ancestor changes after the claim. Design risk found that `RemoveAll` resolves the pathname again, so removal could delete a different tree. Recommend: verify the original ownership boundary before removal and skip removal if verification fails, versus keeping the current pathname cleanup which could delete a different tree. No adoption or further tasks started.
- **What the run did instead.** Parked 006 under P11; retained the partial commit `d25d67e` without adopting it; no further review rounds were started. No scope, acceptance, or assertions changed. 005 remains parked (P10) and 006 remains unchecked.
- **Recommendation.** On resume: recover the missing incremental RED chronology for the expanded T1 assertions (or record it explicitly as unproven and do not claim it), and decide the cleanup ownership boundary (verify-then-remove or skip-if-unverified, vs current pathname cleanup) before any implementation. Require a complete behavioral RED before the corresponding scoped implementation. No cap reset; acceptance and caps unchanged.

**Note (2026-12-01, current environment).** References above to 005 as parked (P10) are historical; P10 is resolved as of the P10 resolution note and 005 remains unchecked and ready for the checklist phase under the existing three-failure planning cap. This P11 entry still parks 006 unchanged.

## P12 — 005: Shared stderr ownership boundary (blocker; milestone 005 parked, no adoption of the passing partial commit)

- **Milestone:** 005 (parked; spec `docs/plans/054_agent_run_005_spec.md`, checklist `docs/plans/054_agent_run_005_implement.md`; 001–004 complete; no further 005 implementation beyond the retained passing partial commit; no adoption).
- **Kind:** blocker (ownership/serialization decision, failed review gate; no one-way doors; acceptance and caps unchanged).
- **Retained partial commit.** `3dec718d9eb85023fc670ca61cb2f2b187e417c9` — S1–S6 coupled implementation, 19 files; whole-suite gate passed at that HEAD (`go test -race ./...` exit 0, docs-lint 0 findings, records-stale-check 0 findings). Retained without adoption of a final milestone result; 005 remains unchecked.
- **Three non-passing review axes.** Round 1 at `3dec718d` (range `f73b23d..3dec718d`, all three axes CHANGES REQUESTED, task failing rounds 1, none pass): Standards CHANGES REQUESTED, Spec CHANGES REQUESTED, Design risk CHANGES REQUESTED (incomplete result, cannot count as a pass). No fourth review or cap reset; planning failures remain 3/3.
- **Ownership boundary / stderr race.** Round 1 found that new early rejection diagnostics can write concurrently to caller-owned stderr: `internal/agentrun/nested.go:61–84` (early validation/rejection `failureResult` paths) and `failureResult`, and `internal/agentrun/dispatch.go:76–85` (Parent built with `rs.stderr`) and `dispatch.go:168–185` (parallel sibling dispatch goroutines), with `pkg/runner/options.go:82–84` on the runner side. 005 R7 defines the verbose failure line but does not assign shared-writer ownership for overlapping sibling runs. 006 spec R5 (`054_agent_run_006_spec.md:278–283`) assigns this exact boundary: the top-level run owns one serialized stderr for itself and all its descendants (the same writer the cleanup warning uses), with an ordinary capture buffer fixture that forces quiet siblings to overlap printing both full expected warning lines once each, in either order, under `go test -race`.
- **Why 006 owns it.** The fix belongs to 006 (which owns serialization/artifact/memory ownership), not 005: 005's R7 line is the diagnostic, but writer ownership for overlapping siblings is 006's serialized-stderr boundary. 006 is already parked under P11 (T1 test-first chronology unproven and cleanup root trust undefined), so 005 must not import 006 work to make 005 green. P11 remains unchanged.
- **Remaining round-1 findings (not waived; no items are waived or delivered as completed).**
  - R1 (`internal/agentrun/nested.go`): T1.1 and T1.2 missing full direct matrix and the CallAgent partial ceiling row.
  - R2: missing config-dir and invalid MCP transport path assertions.
  - R4: no nested-budget CLI assertion.
  - R5: T4.1 context-liveness checks insufficient.
  - R6: T5.1 missing a real behavioral RED of the defensive path (coverage unproven; S5 limits remain explicit).
  - R7: T6.1 missing the verbose table and exact ordered multiline diagnostic.
  - New early rejection diagnostics race with parallel sibling writes to caller-owned stderr (the blocker above).
  - CHANGELOG.md:44 inaccuracy (this parking record corrects the wording; no source/test edits made).
- **Recommendation.** Keep the boundary with 006: implement serialized stderr ownership and the overlapping ordinary capture buffer proof in 006 (spec R5, lines 278–283) before rerunning 005 reviews. Do not suppress a required diagnostic, waive a blocker, or import 006 work to make 005 green. On resume: recover the missing 005 round-1 evidence (R1/R2/R4/R5/R6/R7), keep 005 unchecked, and only then rerun reviews.
- **Run summary (short).** 001–004 complete (checked). 005 parked under P12 (coupled slices in one passing commit: S1–S6 shipped as 3dec718d with one passing gate; fact-preserving approved rewrites only, e.g. P6/P8 approved rewrites and the coupled S3/S4/S6 pins). 006 parked under P11 (partial commit d25d67e retained, not adopted). Factory preflight: exit 0, all checks pass, no warnings (current environment; historical P9 failed-lint prerequisite remains unchanged). Decisions: coupled slices allowed in one passing commit; fact-preserving approved rewrites; retained 006 boundary (serialized shared stderr owned by 006, not 005).
- **What the run did instead.** Parked 005 under P12; retained `3dec718d` without adoption; no S7/S8 work, no final milestone review, no completion tests claimed; no code/tests touched for this record.

**Note (2026-12-02, current environment).** P12 parks 005 unchanged. P9 (historical failed Factory preflight lint prerequisite) remains unchanged and historical; current preflight exits 0 with no warnings. P11 remains unchanged and 006 stays parked.

**Pending proposed resolution/decision request (2026-12-02, current environment).** Low stakes — Q1. Approve carving out only 006's shared stderr ownership as a separately tested prerequisite for 005? Recommend yes: retain 005's required diagnostic, test and prove serialization with overlapping sibling diagnostics, and leave all cleanup, artifacts, memory, MCP header work, and remaining 006 acceptance parked under P11. A no keeps 005 parked until 006 can proceed in its existing order. Both milestones remain parked until the prerequisite decision and required gates, and 005 must still address its other review findings. This is a pending decision request only — not an approval, an ownership change, a plan split, a restart, or implementation; no checklist or checkpoint edits, no commits, no sync, no remote changes.

**Approval recorded (2026-12-02, durable).** Jaron approved the pending Q1 decision: "I approve a separate prerequisite to serialize shared stderr writes and prove the fix with a race test". Recorded as milestone 007 (`needs: 003`; full lane; spec `docs/plans/054_agent_run_007_spec.md`; checkpoint `docs/plans/054_agent_run_007_checkpoint.md`). Consequences: 005 `needs: 003` becomes `needs: 003, 007`; the 005 partial commit `3dec718d9eb85023fc670ca61cb2f2b187e417c9` remains baseline, not adopted; all cleanup, artifacts, memory, MCP header work, and the rest of 006's acceptance stay parked under P11; 006 keeps `needs: 003` unchanged and remains parked under P11.

**Pending proof (not closed).** 007 is not started and 005 remains parked under this P12 until it passes. Pending: the run-scoped serialized stderr wrapper (top-level run owns one serialized writer for itself and all descendants, including the existing cleanup warning), the race test proving both complete diagnostic records once, each, in either order on an ordinary capture buffer through the existing 005 verbose-rejection path (two parallel sibling calls, each rejected under `--verbose`, through `failureResult`, via the focused `internal/agentrun/stderr_serialization_test.go` and `TestRun_SerializesSiblingStderr`; the provider-call-failure candidate is proposed-only, not accepted scope — see P13), with a real focused `-race` RED before production reporting both racing failure-record writes and intact GREEN comparison of the two complete records after `Run` returns, and 005's remaining round-1 findings (R1/R2/R4/R5/R6/R7) plus its other tasks before 005 can be reviewed. 005 stays unchecked. This P12 entry is not a resolution; do not close it until 007 lands and 005 re-enters its checklist phase.

## P13 — 007: Proposed provider-failure substitute is not accepted scope (decision; milestone 007 parked) — RESOLVED (moot)

- **Milestone:** 007 (parked; spec `docs/plans/054_agent_run_007_spec.md`; checklist `docs/plans/054_agent_run_007_implement.md` not started; no code or tests started; 007 remains unchecked; 005/006 remain parked independently).
- **Kind:** decision (proof-path substitution; no one-way doors; no changes to assertions or acceptance; caps unchanged).
- **Evidence.** The round-3 review found that the operative proof path recorded at `2f0a70b` ("existing 005 verbose-rejection path" at `internal/agentrun/nested.go:386-396`) was substituted by provider-call-failure wording: `054_agent_run_007_spec.md` originally read "The proof uses existing provider-call failures in two actual sibling Nested Runs" (spec:70), and milestone:509 and P12:182 substituted "real sibling provider-failure diagnostics through the same formatter" for "existing 005 verbose-rejection path". Source evidence: the early validation/rejection `failureResult` paths at `internal/agentrun/nested.go:61–84` return before any fake provider can coordinate both siblings (the single fake provider is constructed outside the Run and cannot coordinate pre-write across parallel siblings on the early path), while `nested.go:104–105` sends provider failures through the same formatter — no usable pre-write per-sibling rendezvous was found on the early path; this is not an impossibility claim and the early path remains the operative requirement pending approval. The last documented early-rejection proof requirement is at 2f0a70b (`docs/plans/054_agent_run_milestones.md:509` and `docs/plans/054_agent_run_milestones_parked.md:182`): "existing 005 verbose-rejection path".
- **Question (needs Jaron).** Should 007's operative proof path accept the proposed provider-call-failure substitute (two actual sibling Nested Runs whose provider calls fail at `internal/agentrun/nested.go:345` with distinct permanent errors, through the same formatter at `nested.go:104-105`, with the pinned literal records and the P13 abort semantics), or keep the existing 005 verbose-rejection path (two parallel sibling calls each rejected under `--verbose`, through `failureResult`) as the operative path?
- **Why repository and prior quote do not decide it.** Milestone:511 (Jaron's durable approval, "I approve a separate prerequisite to serialize shared stderr writes and prove the fix with a race test") covers the serialization prerequisite and a race test in general terms — it does not approve this specific fixture substitution. The P12 approval note is scoped to Q1 (carving out the serialized-stderr prerequisite), not to a proof-path change.
- **Recommendation.** Keep the existing 005 verbose-rejection path as operative; treat the provider-call-failure candidate as a proposed substitute only, out of operative acceptance and GREEN comparison; do not waive or silently change 007's acceptance or any 005/006 assertion. If Jaron approves the substitute, record it here and update the spec's operative wording accordingly, keeping 006's quiet-warning proof and P12's other findings unchanged.
- **What the run did instead.** Parked 007 under P13 with the provider-failure substitute marked proposed-only; recorded the unresolved proof-path decision in the spec (P13 note, proof-path decision, operative rejection path restored, RED/GREEN separated, proposed-fixture abort semantics defined); no checklist, checkpoint, code, or test changes; 005/006 remain parked independently. No changes to assertions or acceptance, and 007 remains unchecked.

**Resolution (2026-12-02, current environment — moot/resolved).** No provider-call-failure substitute is needed or accepted. The original operative path — the existing 005 verbose-rejection path, two parallel sibling calls each rejected under `--verbose` through `failureResult` (`internal/agentrun/nested.go:61-84,104-105,386-396`) — reproduced the race on the real dispatch path: `TestRun_SerializesSiblingStderr` (`internal/agentrun/stderr_serialization_test.go`, commits `4a0228f`, `2a61458`, `fb98605`, `6a216cf`) runs a started top-level `Run` with `sub_agents = ["a", "b"]` and `parallel = true`, two early allowlist rejections (`bad-a`/`bad-b`) under `--verbose`, and asserts the two adjacent failure records plus the ordered transcript. The real focused `-race` RED before production reported both racing failure-record writes, both from the two sibling goroutines (`/tmp/red-log.txt`, byte-identical to the prior evidence; also recorded from the temp archive of `207e66f` with `GORACE=halt_on_error=1`); GREEN passed. This resolves the P13 question with no substitution: no acceptance change, no waiver, 005/006 untouched. The original findings above are preserved as history; this resolution supersedes the parked-at-P13 status only. 007 remains unchecked and no milestone approval is claimed; 005/006 remain parked independently.

## P14 — Independent agents unavailable (2026-12-02)

- **005 — Failed prerequisite.** The 007 closeout in `d80056c` satisfies the shared-stderr dependency in P12. The T1.1 test dispatch returned `Unknown agent: "test". Available agents: "code".` The 007 closeout review dispatch also returned `Unknown agent: "review". Available agents: "code".` Restore the independent agents. Then resume the missing T1.1 test and the remaining P12 review findings. The run kept `3dec718d` without adopting it. T1.1 did not run. See `054_agent_run_005_checkpoint.md`.
- **006 — Failed prerequisite and open data-loss decision.** P11 still applies. The initial and D4 REDs do not prove the test-first order for the expanded T1 assertions. The spec does not say how to confirm that a cleanup path still names the original run directory before removal. The recommendation is to verify ownership and skip removal if verification fails. A later test run cannot prove earlier chronology. S4 permits independent T10 memory work, but T10 needs the same unavailable test and review agents. The run kept `d25d67e` without adopting it. Cleanup and T10 did not run. See `054_agent_run_006_checkpoint.md`.
- **Scope.** The run did not change acceptance, assertions, or review caps. Both milestones stay unchecked. This restart made no source changes.

## P15 — Run-end push conflict (2026-12-02)

- **007 / run end — Conflict.** The handoff says the earlier no-push wording applied only to that turn. The intervening `d80056c` closeout in `054_agent_run_007_checkpoint.md` says `Keep the no-push hold` without an expiry or attribution. The existing draft PR #114 is open at `6afcf82`. The run kept the branch local and made no PR edit. Resolve whether the closeout hold still applies before a clean sync and push to the existing draft. This does not change the completed 007 state or the parked 005 and 006 states.
