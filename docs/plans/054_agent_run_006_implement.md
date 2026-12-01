# Milestone 006: Artifacts and memory behave the same at every depth — implementation checklist

## Identity

- Milestone: 006 (`docs/plans/054_agent_run_milestones.md:491-502`, spec `054_agent_run_006_spec.md` at `aa2039d`). Base / pre-existing changes: HEAD `aa2039d` ("docs(plans): verify 054/006 post-cap spec corrections"); `docs/plans/` is the only changed area since 004's completion commit `2db1ce7`. This checklist is written at `aa2039d`. Nothing under `*.go` changed since the spec's verified HEAD `e692bfbf`; every line citation below is valid at `aa2039d`.
- Scope: every R1–R9 acceptance, with S1→S2→S3 and S4/S5 prerequisites, S3 stderr serialization, R4 per-request origin isolation for the substituted header only. 005 is **not** included. No `.mem/` corpus exists, so no memory record is updated.
- May-write: `docs/plans/054_agent_run_006_implement.md` only (this file). No Go, no other docs, no index, no commit.

## Context summary

Today the artifact lifecycle lives in `agentrun` and runs only at the top level: `prepare` sets up artifacts only when `live`, `setupArtifacts` resolves `--artifact-dir`, then `artifacts.dir`, then a generated `<XDG cache>/axe/artifacts/<YYYYMMDDTHHMMSS>-<6 hex>` when only `enabled` is set, then nothing; it sets the process-wide `AXE_ARTIFACT_DIR`; cleanup prints `artifacts preserved: <dir>` under `--keep-artifacts` or removes the generated directory; each run gets one `artifact.NewTracker()`. Nested runs inherit the parent's directory, tracker and `default_write` from `Parent`, and deeper ones get none. Memory loads and warns only at the top level, saves only on `ok` at the top level, and nested warnings are `--verbose`-only. Milestone 006 makes artifacts and memory behave the same at every depth: one per-run lifecycle in `internal/artifact` (resolve, create, remove or keep, track), one per-run memory session in `internal/memory` (load, over-limit warning, save on `ok`), no process-wide variable, per-run `${AXE_ARTIFACT_DIR}` header expansion confined to the configured HTTP origin per outgoing request, sub-agent warnings printed without `--verbose`, no memory save on a non-`ok` cause. Exit codes, the `pkg/runner` API, TOML keys, `--json` field names and exact unaffected `call_agent` outcome texts are unchanged. 005 is parked (P8) and excluded; its D1/D4/D8 interactions are noted in the spec and are not re-evaluated.

## Execution and evidence rules

- Per-task gate: `go test -race` only on the packages the change touched, derived before commit; `gofmt -l` on changed Go files (must print nothing); `golangci-lint run` on the touched packages. Do not run `go test -race ./...` per task — the Factory completion gate runs it. Evidence runs in untouched packages (e.g. `cmd`) run without `-race`.
- All test-first tasks list **RED** (first run name + failing line) and the incremental GREEN cycles. A task records its RED before any production edit; if RED fails on compilation alone only because the test is new and wired wrong, fix the test first and re-record — never skip the behavioural failure.
- Every task names exact files and functions, focused executable Go commands, rollback/cleanup boundaries, and acceptance evidence. A task is not complete until its acceptance evidence is recorded in the checkpoint.
- Shell snippets are bash; zsh interactive shell means multi-line snippets run through `bash -c '…'`.
- Test-name patterns are `-run` patterns naming tests that exist at the base or are new in this milestone; new tests run by package.
- Per-task re-run discipline: unchanged-behaviour tasks must be re-run unchanged by later tasks that touch their files.

## Design choices fixed by this checklist (within the spec's decided interface)

- **Per-run artifact lifecycle.** One unexported or exported-internal entry in `internal/artifact` (e.g. `Lifecycle` / `SetupArtifacts`) used by both depths. Signature and return shape (directory, tracker, cleanup func, typed failure kinds, cause-classified `Failure`-mapping tables) are left to the code agent subject to D8: one entry resolves, creates, removes or keeps and tracks one run's directory; `agentrun` maps typed failures to causes/messages. The tracker type (`internal/artifact/tracker.go`) stays.
- **Per-run memory session.** One `internal/memory` session type (e.g. `Session`) used by both depths for load, the over-limit warning and save-on-`ok`; it takes the warning prefix and writer explicitly; free functions stay for `axe gc`.
- **Header expansion.** `internal/envinterp.ExpandHeaders` (or a sibling) accepts a run-supplied value for `AXE_ARTIFACT_DIR` only; every other variable reads the process environment. The substitution is delivered only to the configured HTTP origin of the connecting run's MCP server, per outgoing request, retained on same-origin requests and omitted on every other origin (including redirect targets). The general MCP redirect/credential policy is unchanged. `internal/mcpclient` builds only HTTP transports; no stdio changes.
- **Per-run stderr.** The top-level run owns one serialized stderr for itself and all descendants; it is the skeletal writer for `[sub-agent] Warning:` lines and the cleanup warning. Top-level nil stderr defaults to `os.Stderr` before the wrapper. Direct `CallAgent` with nil `Parent.Stderr` prints nothing.
- **Per-run header origin isolation** is delivered only in `internal/mcpclient`'s outbound request path; the substituted header is set and cleared per outgoing request, never persisted on shared state.
- **No new exported API** in `pkg/runner` and no new TOML key. `make apidiff` reports no change; a separate full exported-API comparison against pinned baseline `e692bfbf38189da079f9f94af78bc99cece05fdb` (no `pkg/runner` changes since) reports no change.
- **Anchors** per D12 on the lifecycle entry, the memory session type and the MCP-header handoff; `TAGS.md` registers `artifact` and `memory` and extends the `agentrun` entry.
- **No new `--keep-artifacts` reach into sub-agents.** Only top-level `Spec.KeepArtifacts` keeps the top-level generated directory and prints one `artifacts preserved:` line.
- **stderr not part of the contract** (`COMPATIBILITY.md:37-41`); docs/anchors per D10/D12 are part of S6 only.

---

## Slice S1 — Artifact lifecycle in `internal/artifact` (R1)

Enabling work for S2 and S3: one lifecycle entry both depths can call, which neither can share while it lives in `prepare`. Top level adopts it with byte-identical behaviour, still including the setenv, so this slice changes no assertion.

### T1. `internal/artifact` lifecycle entry + unit table (R1)

- Files: new `internal/artifact/lifecycle.go` (package `artifact`); new `internal/artifact/lifecycle_test.go`. Existing `internal/artifact/tracker.go`, `internal/artifact/tracker_test.go` unchanged.
- Function: one lifecycle entry (name per D8; suggest `Setup`/`RunLifecycle`) that resolves, creates, removes or keeps and tracks one run's directory; reports failures as typed kinds (config / runtime kinds mirroring `setupArtifacts`' causes). The tracker stays `*artifact.Tracker`.
- RED: `TestArtifactLifecycle_ResolutionTable` (new, table-driven) — fails at `info.go` / the lifecycle entry being absent (compile failure on the new file; fix by stubbing the entry, then make it behavioural failing). Named first RED name: `TestArtifactLifecycle_ResolutionTable`.
- Cycles:
  - RED 1: table covering explicit flag wins over `artifacts.dir` (explicit value and omitted flag tested separately), relative vs absolute path against a workdir, `~` expansion, generated-directory creation and removal, keep, two generated directories never colliding (D4), and each failure kind (`failed to resolve --artifact-dir`, `failed to resolve artifacts.dir`, `failed to get cache dir for artifacts`, `failed to generate artifact run ID`, `failed to create artifact directory`).
  - GREEN 1: implement resolve/create/remove/keep/track with today's failure kinds and messages; run `go test ./internal/artifact/... -race -count=1`.
  - GREEN 2 (unchanged): `TestArtifactLifecycle_TwoGeneratedDirsDoNotCollide`.
- Files touched: `internal/artifact/*.go` only. Package race: `go test -race ./internal/artifact/... -count=1`. Lint: `golangci-lint run ./internal/artifact/...`. Commands: `go test -race ./internal/artifact/... -count=1 -v -run 'TestArtifactLifecycle|TestTracker'`.
- Acceptance (R1): table-driven `internal/artifact` tests cover each resolution step; explicit and omitted flag tested separately; relative vs absolute against a workdir; `~` expansion; generated-directory creation and removal; keep; two generated directories never colliding; each failure kind.
- Rollback: `internal/artifact` only; `git status` shows nothing else.

### T2. Top-level adoption — `prepare` / `setupArtifacts` call the lifecycle (R1)

- Files: `internal/agentrun/prepare.go` (`prepare` at lines 151-165, `setupArtifacts` at lines 292-358, nopCleanup at line 56), `internal/agentrun/artifacts_test.go` (comment edits D9 at lines 13-16), `internal/agentrun/concurrency_test.go` (comment edits D9 at lines 16-18 — comment only, setenv still present).
- Function: `prepare` keeps the same code path but calls the new lifecycle entry for the top-level run with today's `Spec.ArtifactDir`/`Spec.KeepArtifacts` and the process-wide setenv unchanged; cleanup keeps today's texts (`artifacts preserved: <dir>`, `Warning: failed to clean up artifact directory %q: %v`).
- RED: `TestRun_ArtifactLifecycle` (existing, `internal/agentrun/artifacts_test.go:17`) and `TestRun_ArtifactDirWorkdirResolution` (`cmd/run_test.go:2940`) pass unchanged (existing-green); the new unit path fails if `prepare` is bypassed by mistake. Do not add failing assertions to existing tests in S1.
- GREEN: `go test -race ./internal/agentrun/... -count=1 -run 'TestRun_ArtifactLifecycle|TestRun_ArtifactDirWorkdirResolution|TestRun_ArtifactEnvVar|TestRun_ArtifactsJSON|TestOutcomeMapping_ArtifactsNilVersusEmpty|TestPlan_NoDirectoryCreated|TestPlan_MemoryWarnings'`; `go test -run 'TestRun_ArtifactLifecycle|TestRun_ArtifactEnvVar|TestRun_ArtifactsJSON' ./cmd/... -count=1`.
- Comment edits: `prepare` and `setupArtifacts` doc comments (`internal/agentrun/prepare.go:58-63`, `internal/agentrun/prepare.go:292-295`) reflect the lifecycle entry.
- Files touched: `internal/agentrun/prepare.go`, comment-only edits. Package race: `go test -race ./internal/agentrun/...`. Lint on `./internal/agentrun/...` and `./internal/artifact/...`.
- Acceptance (R1): `TestRun_ArtifactLifecycle`, `TestRun_ArtifactDirWorkdirResolution`, `TestRun_ArtifactEnvVar`, `TestRun_ArtifactsJSON`, `TestIntegration_Artifacts_*`, `TestIntegration_DefaultArtifactWrite*` (`cmd/run_integration_test.go:2194-2450`), `TestOutcomeMapping_ArtifactsNilVersusEmpty` (`pkg/runner/outcome_mapping_test.go:361`), the `Plan` no-directory check (`internal/agentrun/plan_test.go:236-242`), and paired Plan/live count-failure observations all pass. No assertion change.
- Rollback: lifecycle entry intact; `prepare` switches back to its original code.

---

## Slice S2 — No process-wide variable; per-run MCP headers (R4)

Needs S1. Header expansion accepts a run-supplied value for `AXE_ARTIFACT_DIR` only. Applies approved rows 1-2 and ledger row 3.

### T3. Header expansion accepts a run-supplied `AXE_ARTIFACT_DIR` (R4)

- Files: new `internal/envinterp/expand_run.go` (or extend `expand.go` in place), `internal/envinterp/envinterp.go` (no other change), `internal/envinterp/envinterp_test.go` (or sibling).
- Function: `ExpandHeaders` gains an optional run-supplied map or a sibling `ExpandHeadersForRun(headers, runEnv map[string]string)` where only `AXE_ARTIFACT_DIR` is taken from the run value and every other variable still reads the process environment; unset or empty with neither is still a `ConfigError`.
- RED: `TestExpandHeaders_RunSuppliedArtifactDir` (new) — fails because the run-supplied value is never used.
- GREEN 1: `go test -race ./internal/envinterp/... -count=1`; GREEN 2: header-with-run-supplied-AXE_ARTIFACT_DIR concurrent test with a distinct value per run.
- Files touched: `internal/envinterp/*.go`. Package race: `./internal/envinterp/...`. Lint: `./internal/envinterp/...`. Commands: `go test -race ./internal/envinterp/... -count=1`.
- Acceptance (R4): sentinel preset in the environment, run-supplied value used only for `AXE_ARTIFACT_DIR` in the run's headers.

### T4. Per-run header delivery and origin isolation (R4)

- Files: `internal/mcpclient/mcpclient.go` (the `headerRoundTripper` / `Connect` path, `internal/mcpclient/mcpclient.go:26`, `internal/mcpclient/mcpclient.go:212-231`), `internal/mcpclient/mcpclient_test.go` (or sibling); header expansion call sites in `internal/agentrun` (`internal/agentrun/run.go:96`, `internal/agentrun/nested.go:305`).
- Function: `Connect` / the RoundTripper accepts the run's substituted header value, sets it per outgoing request, retains it on same-origin requests and omits it on every other origin (including redirect targets); the general MCP redirect/credential policy unchanged. `internal/agentrun` hands the run's own directory to MCP only. No stdio changes.
- RED 1: `TestMCPHeader_RunSuppliedArtifactDir` (new) — an MCP test server records the header; fails because the substituted value never reaches the request.
- RED 2: `TestMCPHeader_PerRequestOriginIsolation` (new) — for each redirect response and the SSE session POST independently: original and same-origin header retained; a reached cross-origin target receives no substituted header; unrelated headers preserved; follow behavior unchanged; fails because origin isolation is not enforced.
- GREEN 1-2: `go test -race ./internal/mcpclient/... -count=1` and `go test -race ./internal/agentrun/... -count=1 -run 'TestMCP|TestConnect|TestRun_PerRunHeader'`.
- Files touched: `internal/mcpclient/*.go`, `internal/agentrun/*.go` (header call sites). Package race: `./internal/mcpclient/...`. Lint on both packages.
- Acceptance (R4): top-level run with a directory sends its own path; sub-agent with its own directory sends its own path, not the parent's; sub-agent with no directory and the variable unset fails MCP setup with today's unset-variable config failure; per-request origin isolation; `run_command` still prints no `AXE_ARTIFACT_DIR`; `TestRun_NestedLeavesArtifactEnv` ledger row 3 check (spec R9 row 3) with `[""]`; approved rows 1-2 (`TestRun_AutoGeneratedArtifactsCleanedUp`, `TestRun_KeepArtifactsPreservesDirectory`) at their exact capture/verification sites.

### T5. Remove the process-wide setenv and clean up env effects (R4)

- Files: `internal/agentrun/prepare.go` (the setenv and unset in `setupArtifacts`, lines 344-346, plus cleanup), `internal/agentrun/run.go` (`Run` defers cleanup), `internal/agentrun/plan.go` (Plan stays setenv-free — confirm), `internal/agentrun/prepare.go` doc comments (D9), `internal/agentrun/nested.go` (nested `AXE_ARTIFACT_DIR`-related paths), `cmd/run_test.go` (harmless `os.Unsetenv` calls may stay), `internal/agentrun/concurrency_test.go` (comment edit D9).
- Function: no run sets or unsets `AXE_ARTIFACT_DIR`; a preset sentinel is unchanged during and after the run; `runner.Run` and `Plan` and `runNested` no longer touch the process variable.
- RED 1: `TestRun_ArtifactEnvVar` (existing, `cmd/run_test.go:2859`) — updated per approved row 1 (capture at `cmd/run_test.go:3239`, fatal `cmd/run_test.go:3293-3295`): "finds the temporary directory without `AXE_ARTIFACT_DIR`"; removal check at `cmd/run_test.go:3297-3299` stays.
- RED 2: `TestRun_KeepArtifactsPreservesDirectory` (existing, `cmd/run_test.go:3305`) — updated per approved row 2 (capture `cmd/run_test.go:3319`, fatal `cmd/run_test.go:3373-3375`): "parses the directory from the `artifacts preserved:` stderr line"; checks at `cmd/run_test.go:3377-3386` stay.
- RED 3: `TestRun_NestedLeavesArtifactEnv` (`internal/agentrun/nested_run_test.go:259`) — ledger row 3: the check at `internal/agentrun/nested_run_test.go:293-295` changes from "variable equals the parent's directory at the `call_agent` event" to "variable unchanged: `[""]`, the value the test set"; cache check at `internal/agentrun/nested_run_test.go:296-302` changes from "`XDG_CACHE_HOME` has no entries" to "no run directory remains under `<cache>/axe/artifacts/`". Row 3 is S2's; row 4 is S3's — land row 3 here, leave the cache-absence assertion for S3.
- RED 4: `TestRun_ArtifactEnvVar` / `TestRun_KeepArtifactsPreservesDirectory` run through `cmd` (without `-race`; `cmd` is outside the per-package race).
- GREEN (baseline existing tests): `go test -race ./internal/agentrun/... -count=1 -run 'TestRun_NestedLeavesArtifactEnv'`; `go test -count=1 ./cmd/... -run 'TestRun_ArtifactEnvVar|TestRun_KeepArtifactsPreservesDirectory'`; `go test -race ./pkg/runner/... -count=1` (concurrency coverage through `runner.Run`). Planned new test `TestRun_ConcurrentArtifacts` (two concurrent `Run` calls with different `ArtifactDir` values): run by package once it exists; focused `-run 'TestRun_ConcurrentArtifacts'` command constructed at RED dispatch when the test is created.
- Files touched: `internal/agentrun/prepare.go`, `internal/agentrun/run.go`, `internal/agentrun/nested.go`, `internal/agentrun/concurrency_test.go`, `cmd/run_test.go`. Package race: `./internal/agentrun/...`. Lint: `./internal/agentrun/...`.
- Acceptance (R4): With the variable preset to a sentinel, a run with an artifact directory leaves it equal to the sentinel; a host `ToolObserver` and the provider seam observe the sentinel during the run. Two concurrent `Run` calls with different `ArtifactDir` values each write one file; each `Outcome.Artifacts` lists only its own file; each file is in its own directory; `go test -race` is clean. `run_command` prints no `AXE_ARTIFACT_DIR`, as today.
- Rollback: setenv returns; ledger rows 1-2 revert with the pair.

---

## Slice S3 — Nested artifacts (R2, R3)

Needs S2 and S1. Own settings, tracker and `default_write`, the D3 step, removal, ownership of the serialization and the nested wire tests (the sub-agent's directory reaching its MCP header). Applies ledger rows 4–7.

### T6. Nested Run resolves its own directory (R2)

- Files: `internal/agentrun/nested.go` (`Parent` at `internal/agentrun/nested.go:30-44`, the Nested Run copy at `internal/agentrun/nested.go:338-346`, the artifact section at `internal/agentrun/nested.go:199-207`), `internal/agentrun/dispatch.go` (`Parent` construction at `internal/agentrun/dispatch.go:90-96`, `nested` flag comment at `internal/agentrun/dispatch.go:57-60`, `Parent` doc comment at `internal/agentrun/dispatch.go:90-91`), `internal/agentrun/artifacts_test.go` (D9 fixture translation only if fields move; assertions at `internal/agentrun/call_agent_test.go:1318-1323` stay).
- Function: `Parent` no longer carries the parent's directory, tracker or `default_write`; `Parent` carries the sub-agent's own `artifacts.dir`, `default_write` and its own resolved run state; `runNested` resolves its own directory per D2, creates it in the D3 position (after its workdir, before its files), gives its tools its own directory, tracker and `default_write` via `tool.ExecContext` (`internal/tool/registry.go:13-22`).
- RED 1: `TestRun_NestedArtifactRouting` (`internal/agentrun/nested_run_test.go:308`) — ledger rows 5–7: parent-directory check at `internal/agentrun/nested_run_test.go:349-351` changes "parent's directory has the child's `a.txt`" → "parent's directory has no `a.txt`"; child-directory check at `internal/agentrun/nested_run_test.go:352-354` changes "child's own `artifacts.dir` has no `a.txt`" → "it has `a.txt`"; outcome check at `internal/agentrun/nested_run_test.go:355-361` changes "parent `Outcome.Artifacts` is `[a.txt]`" → "non-nil and empty".
- RED 2: `TestRun_NestedLeavesArtifactEnv` cache check at `internal/agentrun/nested_run_test.go:296-302` — ledger row 4: "`XDG_CACHE_HOME` has no entries" → "no run directory remains under `<cache>/axe/artifacts/`".
- RED 3: new table — R2 acceptance children (own `artifacts.dir`, no `[artifacts]`, grandchild with its own settings, `default_write` child with and without a directory) — new file `internal/agentrun/nested_artifacts_test.go`.
- GREEN 1: `go test -race ./internal/agentrun/... -count=1 -run 'TestRun_NestedArtifactRouting|TestRun_NestedLeavesArtifactEnv|TestRun_NestedArtifactRouting|TestRun_NestedArtifacts'`.
- Files touched: `internal/agentrun/nested.go`, `internal/agentrun/dispatch.go`, new `internal/agentrun/nested_artifacts_test.go`. Package race: `./internal/agentrun/...`. Lint on both packages.
- Acceptance (R2): child with its own `artifacts.dir` writes there, not into the parent's directory; parent `Outcome.Artifacts` non-nil and empty when the parent wrote nothing; child without `[artifacts]` under a parent with a directory gets the not-configured result; grandchild with its own settings gets its own directory; `default_write` child with its own directory writes there without an `artifact` argument; child with `default_write` omitted under a parent with `default_write = true` writes to its own workdir.

### T7. Nested artifacts through `runner.Run` and `--json` (R2)

- Files: `pkg/runner/run.go` (the `Artifacts` mapping at `pkg/runner/run.go:274-283`), `pkg/runner/result.go` (the `--json` artifacts handling at `pkg/runner/result.go:153-155`), `cmd/run_integration_test.go` (`TestIntegration_Artifacts_*`, `TestIntegration_DefaultArtifactWrite*`), new `pkg/runner/nested_artifacts_test.go` (or `pkg/runner/bedrock_parity_test.go` sibling).
- Function: parent `Outcome.Artifacts`, `Result.Artifacts` and `--json` `artifacts` list only files the parent's own tools wrote.
- RED 1: `TestRunner_NestedArtifacts_ResultArtifacts` (new, through `runner.Run`) — parent fixture observes writes by parent and sub-agent; returned `Result.Artifacts` names only the parent's file exactly.
- RED 2: `TestRunner_NestedArtifacts_JSONArtifacts` (new) — through `runner.Run` with `Options.JSON`; parent and sub-agent both wrote → `Result.Artifacts` and decoded stdout each name only the parent's file; nested-only case → returned `Result.Artifacts` asserted a non-nil empty slice, decoded stdout has no `artifacts` key.
- RED 3: new CLI smoke `TestIntegration_NestedArtifacts_JSONOmitted` (`cmd/run_integration_test.go`) — a `--json` run whose parent wrote nothing and whose sub-agent wrote a file shows no `artifacts` key in the decoded stdout.
- GREEN: `go test -race ./pkg/runner/... -count=1 -run 'TestRunner_NestedArtifacts|TestOutcomeMapping_ArtifactsNilVersusEmpty'`; `go test -count=1 ./cmd/... -run 'TestIntegration_NestedArtifacts_JSONOmitted|TestIntegration_Artifacts_|TestIntegration_DefaultArtifactWrite'`.
- Files touched: `pkg/runner`, `cmd/run_integration_test.go`. Package race: `./pkg/runner/...`; `cmd` without `-race`. Lint on both.
- Acceptance (R2): the exact returned `Result` and the decoded stdout checked independently of any stdout decoding; nested-only case asserts non-nil empty slice; separate CLI smoke.

### T8. Nested MCP header handoff and nested serialization (R4, R3)

- Files: `internal/agentrun/nested.go` (the MCP connect section at `internal/agentrun/nested.go:305`, the serialization of `[sub-agent] Warning:` lines), `internal/agentrun/stderr.go` (or sibling) — the top-level run owns one serialized stderr for itself and all its descendants; top-level nil stderr defaults to `os.Stderr` before the wrapper; direct `CallAgent` with nil `Parent.Stderr` prints nothing.
- Depends on: S2's header channel (T3/T4). This task lands first, before T9: the serialization must be live before any non-verbose cleanup diagnostic — T9's RED 3 below prints the D5 cleanup warning on the serialized stderr without `--verbose`.
- Function: the sub-agent's directory reaches its own MCP headers through the same run-supplied channel (T3/T4); not the parent's.
- RED 1: `TestRunNested_MCPHeaderReceivesOwnDir` (new) — sub-agent with its own directory sends its own path, not the parent's.
- RED 2: `TestRunNested_NilParentStderrPrintsNothing` (new) — direct `CallAgent` with nil `Parent.Stderr` prints nothing.
- RED 3: `TestRunNested_TwoOverlappingSiblings_WarningsOnceEach` (new) — an ordinary capture buffer that forces quiet siblings to overlap prints both full expected warning lines once each, in either order, under `go test -race`.
- GREEN (baseline existing tests): `go test -race ./internal/mcpclient/... -count=1`; `go test -race ./internal/agentrun/... -count=1`. Planned new tests `TestRunNested_MCPHeaderReceivesOwnDir`, `TestRunNested_NilParentStderrPrintsNothing` and `TestRunNested_TwoOverlappingSiblings_WarningsOnceEach` (not in current files): run by package once they exist; focused commands constructed at RED dispatch when the test is created.
- Files touched: `internal/agentrun/nested.go`, `internal/agentrun/stderr.go`, `internal/mcpclient/mcpclient.go` only if needed. Package race: `./internal/agentrun/...` and `./internal/mcpclient/...`. Lint on both.
- Acceptance (R3/R4): nested MCP header handoff, per-run serialization, nil-parent-Stderr silence, overlapping siblings printing each line once.

### T9. D3 step, nested removal, D5 keep, and loop causes (R2, R3)

- Depends on: T8 — the serialization must be live before any non-verbose cleanup diagnostic; the D5 cleanup warning in RED 3 prints on the serialized stderr.
- Files: `internal/agentrun/nested.go` (artifact setup at `internal/agentrun/nested.go:199-207`, the D3 cause/text table, removal cleanup in the Nested Run), `internal/agentrun/artifacts_test.go` (D9 comment-only edits), new `internal/agentrun/nested_removal_test.go`.
- Function: nested artifact setup after the sub-agent's workdir and before its files (the D3 position); D3 causes and path-free details under today's wrapper with `IsError` true; the nested generated directory is removed before `CallAgent` returns its result for every cause: setup failure after creation, loop failure, `ceiling`, `cancelled` and `ok`; explicit `artifacts.dir` persists at every depth; final results never carry the path or the underlying error.
- RED 1: `TestRunNested_D3Failures` (new) — each failure kind (`failed to resolve artifacts.dir for agent "X"`, `failed to get cache dir for artifacts for agent "X"`, `failed to generate artifact run ID for agent "X"`, `failed to create artifact directory for agent "X"`) with `IsError` true and no path in the text.
- RED 2: `TestRunNested_GeneratedDirRemoved_*` (new) — success, `ceiling`, `cancelled`, loop runtime failure, and pre-tool setup failure (missing skill) each observe the exact generated leaf directory after creation through a case-specific fixture and the lifecycle seam, and the directory is gone immediately after `CallAgent` returns.
- RED 3: `TestRunNested_GeneratedDirRemoved_RemovalError` (new) — a separately injected remove-error prints the exact `[sub-agent] Warning: failed to clean up artifact directory %q: %v` line on the serialized stderr without `--verbose`, leaves the result text unchanged and makes no absence promise.
- RED 4: `TestRun_NestedKeepArtifacts` (new) — explicit `KeepArtifacts` true and omitted cases; top-level generated directory remains, child's is gone, exactly one `artifacts preserved:` line naming the top level's directory.
- RED 5: `TestRunNested_ParallelSiblingsDistinct` (new) — two parallel siblings of the same agent with `enabled = true` get distinct directories, both removed.
- GREEN (baseline existing tests): `go test -race ./internal/agentrun/... -count=1`. Planned new tests `TestRunNested_D3Failures`, `TestRunNested_GeneratedDirRemoved_*`, `TestRunNested_GeneratedDirRemoved_RemovalError`, `TestRun_NestedKeepArtifacts` and `TestRunNested_ParallelSiblingsDistinct` (not in current files): run by package once they exist; focused commands constructed at RED dispatch when the test is created.
- Files touched: `internal/agentrun/nested.go`, `internal/agentrun/artifacts_test.go` (D9 comment-only), new test file. Package race: `./internal/agentrun/...`. Lint: `./internal/agentrun/...`.
- Acceptance (R3): generated directory existed during its run and is gone before `CallAgent` returns; explicit `artifacts.dir` persists; `--keep-artifacts` keeps only the top level's directory; parallel siblings get distinct directories.

---

## Slice S4 — Memory session in `internal/memory` (R5)

Enabling work for S5: one session both depths call. Top level adopts it, including the D6 count wording.

### T10. `internal/memory` session type + unit table (R5)

- Files: new `internal/memory/session.go`, `internal/memory/session_test.go`; comments D9 at `internal/memory/memory.go` and `internal/memory/memory_test.go` if D9 makes any false (comment only).
- Function: `internal/memory` gains a session type (e.g. `Session`) used by both depths for load, the over-limit warning and save-on-`ok`; it takes the warning prefix and writer explicitly; the free functions stay for `axe gc`.
- RED: `TestMemorySession_Table` (new, table-driven) — load (absent file, `last_n` 0 and N), each warning (path failure, load failure, count failure, `max_entries` reached and not reached), save success and save failure, each with and without a prefix.
- GREEN 1: session implementation + unit tests: `go test -race ./internal/memory/... -count=1`.
- Files touched: `internal/memory/*.go`. Package race: `./internal/memory/...`. Lint: `./internal/memory/...`.
- Acceptance (R5): table-driven session tests cover load, each warning, save success and save failure, with and without a prefix.

### T11. Top-level adoption of the session (R5)

- Files: `internal/agentrun/prepare.go` (memory block at `internal/agentrun/prepare.go:205-229`, top-level warnings at `internal/agentrun/prepare.go:213-226`), `internal/agentrun/run.go` (memory save path at `internal/agentrun/run.go:270-284` and `internal/agentrun/run.go:348-365`), `internal/agentrun/plan.go` (Plan keeps today's wording), `internal/agentrun/run_test.go` (top-level memory tests unchanged).
- Function: top level uses the session for load, the over-limit warning, save-on-`ok`; the top-level live count-failure line changes from the load wording to the D6 count wording (`Warning: failed to count memory entries for %q: %v`); `Plan` keeps today's load wording.
- RED: no new assertion failure; the count-failure line change is tested by the live count-failure observation paired with Plan's (`internal/agentrun/plan_test.go:236-242` and `prepare.go` live path). `TestRun_MemoryEnabled_MaxEntriesWarning` (`cmd/run_test.go:1997`) and `TestRun_MemoryEnabled_MaxEntriesNoWarningWhenBelow` (`cmd/run_test.go:2048`) stay unchanged.
- GREEN: `go test -race ./internal/agentrun/... -count=1 -run 'TestRun_Memory|TestRun_MemoryEnabled|TestExecuteCallAgent_MemoryEnabled_LoadsIntoPrompt|TestRun_CountFailure'`; `go test -count=1 ./cmd/... -run 'TestRun_MemoryEnabled_MaxEntriesWarning|TestRun_MemoryEnabled_MaxEntriesNoWarningWhenBelow'`; `go test -race ./pkg/runner/... -count=1`.
- Files touched: `internal/agentrun/prepare.go`, `internal/agentrun/run.go`, `internal/agentrun/plan.go`. Package race: `./internal/agentrun/...`. Lint: `./internal/agentrun/...`.
- Acceptance (R5): top-level count-failure line uses the D6 count wording; `Plan` keeps today's load wording; `TestRun_MemoryEnabled_MaxEntriesWarning`, `TestRun_MemoryEnabled_MaxEntriesNoWarningWhenBelow`, `TestExecuteCallAgent_MemoryEnabled_LoadsIntoPrompt` (`internal/agentrun/call_agent_test.go:878`) and the top-level memory tests (`internal/agentrun/run_test.go:380-525`) pass unchanged.

---

## Slice S5 — Nested memory (R5, R6)

Needs S3 and S4. Warnings without verbose and save only on `ok`. Applies ledger rows 8–9.

### T12. Nested memory session, warnings without `--verbose` (R5)

- Files: `internal/agentrun/nested.go` (the memory block at `internal/agentrun/nested.go:221-249`), `internal/agentrun/nested_result_test.go`, `internal/agentrun/nested_run_test.go` (D9 comment-only edits and the ledger rows 8 and 9).
- Function: nested warnings (`Warning: failed to load memory for %q: %v`, `Warning: failed to count memory entries for %q: %v`, `Warning: agent %q memory has %d entries (max_entries: %d). Run 'axe gc %s' to trim.`, `Warning: failed to save memory for %q: %v`) print prefixed `[sub-agent] ` on the top-level run's single serialized stderr without `--verbose`. The verbose-on rows of `TestCallAgent_MemoryWarnings` stay unchanged.
- RED 1: `TestCallAgent_MemoryWarnings` (`internal/agentrun/nested_result_test.go:573`) — ledger row 8: the row `memory path is a directory, verbose off` (`internal/agentrun/nested_result_test.go:581-585`) and its branch at `internal/agentrun/nested_result_test.go:640-645` change from "stderr empty without `--verbose`" to "the same three `[sub-agent] Warning:` lines as the verbose-on row".
- RED 2: new nested warning tests (over-limit warning, load-failure warning, count-failure warning, save-failure warning) — each prints without `--verbose`, prefixed `[sub-agent] `, and identically with it.
- GREEN: `go test -race ./internal/agentrun/... -count=1 -run 'TestCallAgent_MemoryWarnings|TestRunNested_MemoryWarnings'`.
- Files touched: `internal/agentrun/nested.go`, `internal/agentrun/nested_result_test.go`, `internal/agentrun/nested_run_test.go` (comment-only). Package race: `./internal/agentrun/...`. Lint on `./internal/agentrun/...` and `./internal/memory/...`.
- Acceptance (R5): two overlapping siblings of the same agent print their non-verbose warnings on an explicit ordinary capture buffer that forces their overlap; both full expected warning lines appear once each, in either order, under `go test -race`; top-level count-failure line uses the D6 count wording.

### T13. Nested memory save only on `ok` (R6)

- Files: `internal/agentrun/nested.go` (save path at `internal/agentrun/nested.go:361-375`), `internal/agentrun/nested_result_test.go`, `internal/agentrun/nested_run_test.go`.
- Function: a run makes one save attempt iff memory is enabled and the run's actual `Outcome` cause is `ok`; a path-resolution failure emits the exact save warning and makes no append; exactly one append happens if the path resolves, adding exactly one new entry on success and warning the exact save warning (`Warning: failed to save memory for %q: %v`, prefixed `[sub-agent] ` at nested depth) and leaving the run `ok` on an append failure; no append attempt is made when memory is disabled or the cause is `ceiling`, `config`, `runtime` or `cancelled`.
- RED 1: `TestCallAgent_BudgetAfterResponse` (`internal/agentrun/nested_result_test.go:358`) — ledger row 9: the memory check at `internal/agentrun/nested_result_test.go:427` for rows `stop before tools` (`internal/agentrun/nested_result_test.go:377`) and `budget check before a later turn` (`internal/agentrun/nested_result_test.go:387`) changes from "one entry with the partial text (cause `ceiling`)" to "no memory file"; the row `final response pushes the budget over` (`internal/agentrun/nested_result_test.go:369`) keeps one entry (cause `ok`).
- RED 2: new table — nested run stopped by the budget before tools and one stopped before a later turn write no entry; nested final reply overshoot writes one; nested deadline `ceiling` after a response and nested `cancelled` run write none.
- RED 3: new top-level and nested cases for both save failure points — path-resolution failure emits the exact save warning (`Warning: failed to save memory for %q: %v`, prefixed `[sub-agent] ` at nested depth) and makes no append; append failure emits the same exact warning, leaves the run `ok` and adds no entry. Both assert the actual `Outcome` cause is `ok` and that no run error is reported.
- GREEN: `go test -race ./internal/agentrun/... -count=1 -run 'TestCallAgent_BudgetAfterResponse|TestRunNested_SaveOnlyOnOk|TestExecuteCallAgent_MemoryEnabled_AppendsEntry|TestExecuteCallAgent_MemoryDisabled_NoFileCreated|TestExecuteCallAgent_MemoryEnabled_Error_NoEntryAppended'`.
- Files touched: `internal/agentrun/nested.go`, `internal/agentrun/nested_result_test.go`, `internal/agentrun/nested_run_test.go`. Package race: `./internal/agentrun/...`. Lint on `./internal/agentrun/...` and `./internal/memory/...`.
- Acceptance (R6): nested budget-stopped and final-reply-overshoot cases write no entry / one entry; nested deadline `ceiling` after a response and nested `cancelled` write none; save-failure points covered; `TestExecuteCallAgent_MemoryEnabled_AppendsEntry`, `TestExecuteCallAgent_MemoryDisabled_NoFileCreated`, `TestExecuteCallAgent_MemoryEnabled_Error_NoEntryAppended` (`internal/agentrun/call_agent_test.go:968,1047,1104`), `TestRun_NestedBudgetSiblings` (`internal/agentrun/nested_run_test.go:530`), `TestIntegration_MemoryAppend_NotOnError` (`cmd/run_integration_test.go:558`) and the top-level memory tests pass unchanged.

---

## Slice S6 — Docs, CHANGELOG, anchors, ledger (R8, R9)

Last. Owns the docs/anchors/ledger closeout; no Go changes except comment-only edits already listed.

### T14. Docs, CHANGELOG, anchors, `TAGS.md` (R8)

- Files: `docs/src/cli/run-flags.md` (rows at `docs/src/cli/run-flags.md:16-17` — both say top-level only), a new `[artifacts]` section in `docs/src/configuration/agent-config.md` (resolution order, the relative base, `default_write`, the sub-agent rules and the migration), `docs/src/tools/mcp.md` (one sentence on `${AXE_ARTIFACT_DIR}` in headers), `docs/design/memory-system.md` (depth, cause and warning rules: every run, sub-agents included, saves only when it ends `ok`; sub-agent warnings print prefixed `[sub-agent]` without `--verbose`; a sub-agent's entry task is `Task: …` with its context), `CHANGELOG.md` (one entry per user-visible fix, under `## [Unreleased]` / `### Fixed`: sub-agent own `[artifacts]` settings/directory/tracker/`default_write` with previously first-level-parent inheritance; **the migration note** — a sub-agent that relied on writing into its parent's directory sets its own `[artifacts] enabled = true` and `dir` to the same path, plus `default_write` if it relied on the parent's; parent `Result.Artifacts` and `--json` `artifacts` list only the parent's own files; sub-agent generated directory removed before it returns, `--keep-artifacts` applies only to the top-level run; no process-wide `AXE_ARTIFACT_DIR`, `${AXE_ARTIFACT_DIR}` in an MCP header expands to the connecting run's own directory, `$AXE_ARTIFACT_DIR` in path settings reads only the real environment; sub-agent memory warnings print without `--verbose`; a sub-agent stopped by its token budget no longer saves a memory entry), `TAGS.md` (register `artifact` and `memory` surfaces with lookups; extend the `agentrun` entry with "per-run artifact directory for MCP headers").
- Function: anchors per D12 — `// @anchor:artifact:policy` on the lifecycle entry (context "Resolve, create, remove or keep, and track one run's artifact directory at any depth"); `// @anchor:memory:policy` on the session type (context "Load, warn and save one run's memory at any depth; save only on ok"); `// @anchor:agentrun:integration` where a run hands its directory to its MCP header expansion.
- RED: n/a (no tests); the checklist command `~/.agents/scripts/docs-lint` (not on `PATH`) on the changed docs reports no findings — recorded as the acceptance evidence.
- GREEN: run `~/.agents/scripts/docs-lint` on the changed docs; run `git grep -n -I -F -e '@anchor:' -- . ':(exclude,glob)**/*.[mM][dD]' ':(exclude,glob)**/*.[mM][aA][rR][kK][dD][oO][wW][nN]'` and confirm `TAGS.md` lists every surface with a source anchor.
- Files touched: docs/anchors/TAGS.md/CHANGELOG only. No Go changes.
- Acceptance (R8): `TAGS.md` lists every anchor surface used, each entry matching a source anchor; the changed docs report no findings.

### T15. Ledger verification, full gates (R9)

- Files: `docs/plans/054_agent_run_006_implement.md` (this file) only; no code edits.
- Function: re-read the R9 ledger and verify each row's class and the original→new fact map; verify R7 unaffected outcomes (`call_agent` text unchanged for every case 006 does not change); run the gates.
- RED: n/a. GREEN:
  - `go test -race ./...` (Factory completion gate).
  - `golangci-lint run ./...` (whole-repo lint, not per-package, at completion).
  - `make apidiff` (incompatible filter; the separate full exported-API comparison uses the Makefile's pinned apidiff tool without the incompatible filter, against the pinned pre-006 baseline `e692bfbf38189da079f9f94af78bc99cece05fdb`; no network incantation — if the tool cache is missing, the gap is reported, not fetched).
  - `bash -c 'git diff --check && git diff --cached --check && git status --porcelain && git rev-parse --short HEAD && git check-ignore -q docs/plans/054_agent_run_006_implement.md && echo IGNORED || echo NOT-IGNORED'`.
- Files touched: none.
- Acceptance (R9): every R9 row's class a or b is reflected in the final diff; no class (c); the full API comparison reports no change.

---

## R-to-task coverage

| Requirement | Task |
|---|---|
| R1 | T1, T2 |
| R2 | T6, T7, T9 |
| R3 | T8, T9 |
| R4 | T3, T4, T5, T8 |
| R5 | T10, T11, T12 |
| R6 | T13 |
| R7 | T15 (verification only) |
| R8 | T14 |
| R9 | T14, T15 |

Slices: S1 = T1, T2; S2 = T3, T4, T5; S3 = T6, T7, T8, T9; S4 = T10, T11; S5 = T12, T13; S6 = T14, T15.

## R9 ledger verification (original → new fact maps)

| # | File:line (today) | Class | Original fact | New fact | Task |
|---|---|---|---|---|---|
| 1 | `cmd/run_test.go:3239`, `cmd/run_test.go:3293-3295` | a (approved row) | directory read from `AXE_ARTIFACT_DIR` | directory found without the variable, under `<XDG cache>/axe/artifacts/` during the run; removal check at `cmd/run_test.go:3297-3299` stays | T5 |
| 2 | `cmd/run_test.go:3319`, `cmd/run_test.go:3373-3375` | a (approved row) | directory read from `AXE_ARTIFACT_DIR` | directory parsed from the `artifacts preserved: <dir>` stderr line; checks at `cmd/run_test.go:3377-3386` stay | T5 |
| 3 | `internal/agentrun/nested_run_test.go:293-295` | b (P7) | variable equals the parent's directory at the `call_agent` event | variable unchanged: `[""]`, the value the test set | T5 |
| 4 | `internal/agentrun/nested_run_test.go:296-302` | b (P7) | `XDG_CACHE_HOME` has no entries | no run directory remains under `<cache>/axe/artifacts/` | T6 |
| 5 | `internal/agentrun/nested_run_test.go:349-351` | b (P7) | the parent's directory has the child's `a.txt` | the parent's directory has no `a.txt` | T6 |
| 6 | `internal/agentrun/nested_run_test.go:352-354` | b (P7) | the child's own `artifacts.dir` has no `a.txt` | it has `a.txt` | T6 |
| 7 | `internal/agentrun/nested_run_test.go:355-361` | b (P7) | parent `Outcome.Artifacts` is `[a.txt]` | non-nil and empty | T6 |
| 8 | `internal/agentrun/nested_result_test.go:581-585`, `internal/agentrun/nested_result_test.go:640-645` | b (P7) | stderr empty without `--verbose` | the same three `[sub-agent] Warning:` lines as the verbose-on row | T12 |
| 9 | `internal/agentrun/nested_result_test.go:377`, `internal/agentrun/nested_result_test.go:387`, `internal/agentrun/nested_result_test.go:427` | b (P7) | one entry with the partial text (cause `ceiling`) | no memory file; row `final response pushes the budget over` (`internal/agentrun/nested_result_test.go:369`) keeps one entry (cause `ok`) | T13 |

Spec cites: rows 1-2 approved 2026-11-29 (`054_agent_run_milestones.md:351-352`; spec rows 1-2). Rows 3-9 in P7 (`054_agent_run_milestones.md:366`; spec rows `054_agent_run_006_spec.md` R9).

**Checked and unchanged (spec R9):** `TestRun_NestedArtifactRouting`'s grandchild check (`internal/agentrun/nested_run_test.go:362-375`); `TestRun_NestedBudgetSiblings`'s memory check (`internal/agentrun/nested_run_test.go:585`); the verbose-on rows (`internal/agentrun/nested_result_test.go:586-605`); `TestRun_ArtifactLifecycle`'s unset check (`internal/agentrun/artifacts_test.go:63-65`); `TestDispatchToolCall_PassesArtifactContext`'s assertions (`internal/agentrun/call_agent_test.go:1318-1323`); the `Plan` cache check (`internal/agentrun/plan_test.go:240-242`); parity and runner checks (`pkg/runner/bedrock_parity_test.go:753`, `pkg/runner/run_test.go:732`); every 004-era test; every top-level memory and artifact test named in R1, R5 and R6.

## Callers and changed signatures

| Symbol | Change | Callers (file: function) | Task |
|---|---|---|---|
| `artifact.NewTracker` / `Tracker` | unchanged | `internal/agentrun/prepare.go:357`, `internal/agentrun/nested.go:346` | T1, T2 |
| New lifecycle entry (name TBD) | new | `internal/agentrun/prepare.go`, `internal/agentrun/nested.go` | T1, T2 |
| New memory session type (name TBD) | new | `internal/agentrun/prepare.go`, `internal/agentrun/run.go`, `internal/agentrun/nested.go` | T10, T11, T12 |
| `Parent` (`internal/agentrun/nested.go:26-44`) | drops the old nested `Parent.ArtifactDir`, `Parent.ArtifactTracker` and `Parent.DefaultArtifactWrite` fields (the three inherited `Parent` artifact fields); gains own `artifacts` settings | `internal/agentrun/dispatch.go:76-89` (constructs); `internal/agentrun/nested_run_test.go` (fixtures); `pkg/runner/bedrock_parity_test.go:140` | T6 |
| `Parent.Stderr` / `Parent.Verbose` | unchanged meaning; owned per run | `internal/agentrun/dispatch.go`, `internal/agentrun/nested.go` | T8 |
| `envinterp.ExpandHeaders` / run-supplied form | accepts a run-supplied `AXE_ARTIFACT_DIR` only | `internal/mcpclient/mcpclient.go`, any header-expansion call site | T3, T4 |
| `runNested` (`internal/agentrun/nested.go:164`) | resolves own directory and memory | `internal/agentrun/dispatch.go`, `internal/agentrun/call_agent.go` | T6, T12 |
| `tool.ExecContext` (`internal/tool/registry.go:13-22`) | unchanged type; per-run directory, tracker and `default_write` | `internal/agentrun/dispatch.go:98-106`, `internal/tool/write_file.go`, `internal/tool/read_file.go` | T6 |

No `pkg/runner` identifier changes; `make apidiff` and the separate full comparison report no change.

## Extreme-input probes (spec edge cases)

| Input | Today (verified at base) | Spec-expected after 006 | Pinned by |
|---|---|---|---|
| Sub-agent with `enabled = true` and no `dir` | dies at the parent's directory | generated directory for its run only, removed before it returns | T6/T9 |
| Sub-agent with explicit `artifacts.dir` equal to the parent's | shares directory | both write there; each tracker lists only its own run's writes; directory persists | T9 |
| Sub-agent with a relative `artifacts.dir` and no `workdir` | resolves against process cwd | same (D2) | T6 |
| Sub-agent with `default_write = true` and no directory | fails not-configured | same | T6 |
| Top-level `--artifact-dir` + sub-agent with no `[artifacts]` | sub-agent inherits parent directory | sub-agent has no directory; flag never reaches it | T6 |
| Top-level `--keep-artifacts` + sub-agent generates a directory | child ignored the flag, used parent's dir | child removed; only top-level preserved and reported | T5/T9 |
| Nested generated directory + setup failure (skill, provider, tool resolve, MCP) | setup failure after the directory exists removes nothing | D3 path-free failure; generated directory removed | T9 |
| Nested `ceiling`/`cancelled` | directory already tied to parent | directory removed; no memory entry | T9/T13 |
| Nested removal fails | no warning | `[sub-agent] Warning: failed to clean up artifact directory …` | T9 |
| Parallel siblings of one agent | none | distinct directories, both removed | T9 |
| Variable preset in process, run has no directory | headers read the process value | headers still read the process value (D1) | T3/T4 |
| Variable unset, run has no directory, header references it | unset-variable `ConfigError` | unchanged | T4 |
| Nested memory over `max_entries`, no `--verbose` | silent | `[sub-agent] Warning: agent "X" memory has N entries …` | T12 |
| Nested memory with nil `Parent.Stderr` | silent | nothing printed | T8 |
| Nested final reply overshoots budget | saves memory | saves memory (D7) | T13 |
| Top-level overshoot | ceiling, no save | ceiling, no save (unchanged) | T11 |
| Dry run of an agent with `[artifacts] enabled` | no directory created | unchanged | T2/T11 |
| Concurrent top-level runs with different directories | race on setenv | race-free, each sees its own | T5 |

## Gates and evidence

- `go test -race ./...` (Factory completion gate, T15).
- `golangci-lint run ./...` (T15).
- `make apidiff` (T15).
- Separate full exported-API comparison against the pinned pre-006 baseline `e692bfbf38189da079f9f94af78bc99cece05fdb`, without the incompatible filter, using the Makefile's pinned apidiff tool (its approved local draft use only); no network incantation; gap reported if the tool cache is missing (T15).
- Per-task: `go test -race` on touched packages only; `gofmt -l` on changed Go files; `golangci-lint run` on touched packages; evidence runs in untouched packages without `-race`.
- Shell snippets: bash; multi-line via `bash -c '…'`.
- Docs: `~/.agents/scripts/docs-lint` (not on `PATH`) on the changed docs reports no findings; `TAGS.md` lists every anchor surface used; each entry matches a source anchor.

## No-changes checklist (spec R7)

Every existing `call_agent` result text with the same formatter and verbose failure line is byte-identical for every case 006 does not change; unaffected cases keep their `IsError` value. Only the R2/R3/R4 routing/new setup/removed-env outcomes may change. The only additions are the D3 texts and the D5 and D6 warnings. Exit codes, `runner.Run` errors, `Result` fields and `--json` field names unchanged. `Plan` creates no directory and prints today's memory warnings, including the count-failure warning in today-format load wording. Nested runs still never stream and still print no top-level diagnostics (`TestRun_NestedPrintsNoTopLevelDiagnostics`, `internal/agentrun/nested_run_test.go:209`).

## Approvals and checkboxes

All checkboxes below are **unchecked** on creation. The milestone checkbox is unchecked.

### S1 — Artifact lifecycle

- [ ] T1 — `internal/artifact` lifecycle entry + unit table (R1)
- [ ] T2 — Top-level adoption of the lifecycle (R1)

### S2 — Process-wide variable removed; per-run MCP headers

- [ ] T3 — Header expansion accepts a run-supplied `AXE_ARTIFACT_DIR` only (R4)
- [ ] T4 — Per-run header delivery and origin isolation (R4)
- [ ] T5 — Remove the process-wide setenv; clean up env effects (R4)

### S3 — Nested artifacts

- [ ] T6 — Nested Run resolves its own directory (R2)
- [ ] T7 — Nested artifacts through `runner.Run` and `--json` (R2)
- [ ] T8 — Nested MCP header handoff and nested serialization (R4, R3)
- [ ] T9 — D3 step, nested removal, D5 keep, and loop causes (R2, R3)

### S4 — Memory session

- [ ] T10 — `internal/memory` session type + unit table (R5)
- [ ] T11 — Top-level adoption of the session (R5)

### S5 — Nested memory

- [ ] T12 — Nested memory session, warnings without `--verbose` (R5)
- [ ] T13 — Nested memory save only on `ok` (R6)

### S6 — Docs, CHANGELOG, anchors, ledger

- [ ] T14 — Docs, CHANGELOG, anchors, `TAGS.md` (R8)
- [ ] T15 — Ledger verification, full gates (R9)

## Factory restart note

This file is the checklist; no checkpoint/restart is performed here. Execution proceeds one slice at a time; S1 and S4 may run in either order (both edit `prepare`); S2 → S3 in order; S5 after S3; S6 last. Ledger row 3 belongs to S2 and row 4 to S3, both in `TestRun_NestedLeavesArtifactEnv`. If any further assertion would change, Factory stops the milestone and reports it (human checkpoint); do not rewrite.
