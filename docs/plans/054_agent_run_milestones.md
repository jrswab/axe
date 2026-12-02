# One Provider Construction Module, Then One Agent Run Module — Milestones

## Research Findings

### Provenance

This is a planning record. It does not authorize a release.

**Where it came from.**
- Candidates 2 and 1 of the architecture review dated 2026-11-26.
- Planned with the wayfinder map `.scratch/arch-improve/arch-improve.md` and its eight closed tickets t1–t8, between 2026-11-26 and 2026-11-29.
- Two research assets support the tickets: `assets/credential-precedence.md` (t2) and `assets/test-inventory.md` (t7).

**Why it is self-contained.** `.scratch/` is ignored by `.gitignore:62` and is local-only. Every finding and approval this plan depends on is therefore repeated below.

**Baseline.**
- HEAD is `333f13c`, and the working tree was clean.
- `docs/plans/` is ignored by `.gitignore:59`. The 053 plan files are force-tracked, and 054 is the next unused ID.
- Every repository path cited below exists at HEAD, and its cited line was read.
- No `.mem/` corpus exists.

**Policies.**
- `COMPATIBILITY.md` is additive-only for the `pkg/runner` API, CLI flags and exit codes, TOML, and `--json`. Default behaviour changes only through documented bug fixes, and stderr is not part of the contract.
- `GLOSSARY.md` defines Agent Run, Nested Run, Nested Outcome and Ceiling.
- Anchor tag conventions are in `TAGS.md`.

### Codebase today

#### Two execution engines

- **The main run** is `pkg/runner/run.go` (`run()`).
- **The nested run** is `internal/tool/tool.go` (`ExecuteCallAgent`, `runConversationLoop`). It is reached through the 16-field `ExecuteOptions` (`internal/tool/tool.go:29-46`).

Drift between the two engines:

**Retry and provider features**
- Nested runs have no retry, no `response_format`, no OpenRouter attribution, and no parallel tools.

**Error text**
- **Max turns.** Main returns `RuntimeError` "agent exceeded maximum conversation turns" (`pkg/runner/run.go:773`). Nested returns a plain "sub-agent exceeded maximum conversation turns" error.
- **Budget exhaustion.** A nested run hands its partial text back as success (`internal/tool/tool.go:395-399,423-426`).
- **Failure text.** Most nested failures go through `errorResult` (`internal/tool/tool.go:500-509`) and read: `Error: sub-agent %q failed - %s. You may retry or proceed without this result.` with `IsError` true.
  - Validation failures read `call_agent error: …` instead.
  - Tool-resolve failure skips `errorResult` (`internal/tool/tool.go:288-292`).

**Limits**
- The top-level `sub_agents_config.timeout` is passed unchanged to every depth (`internal/tool/tool.go:334-335,447`).
- A sub-agent's own `timeout`, `max_depth` and `budget.max_tokens` are ignored.
- The budget is one shared mutex tracker (`internal/budget/budget.go`).

**Artifacts**
- First-level sub-agents write into the parent's artifact directory and tracker, using the parent's `default_write` (`pkg/runner/run.go:1002-1019` → `internal/tool/tool.go:488`).
- Sub-agents two or more levels down get no artifact directory.
- The main run sets the process-wide `AXE_ARTIFACT_DIR` (`pkg/runner/run.go:203`). It races between concurrent runs.
  - The shell tool's `sandboxEnv` never passes the variable on (`internal/tool/command_validation.go:123-138`).
  - Stdio MCP servers inherit the process environment, so they can read it.

**Memory**
- The main run always warns about memory problems (`pkg/runner/run.go:262-285`). The nested run warns only with `--verbose` (`internal/tool/tool.go:189-216`).
- Both runs append a memory entry only after success (`pkg/runner/run.go:854-870`, `internal/tool/tool.go:356-369`).

#### Provider construction is copied three times

The three copies are main (`pkg/runner/run.go:385-428`), nested (`internal/tool/tool.go:218-248`) and gc (`cmd/gc.go:124-152`).

**Three hand-kept provider name lists:**
- `internal/provider/registry.go:5-20`;
- the `provider.New` switch;
- `internal/config/config.go:61-72`.

**Duplicate helpers:**
- `parseModel` is copied at `cmd/run.go:243`, `pkg/runner/run.go:1147` and `internal/tool/tool.go:512`.
- `mapProviderError` is copied at `cmd/run.go:263` and `pkg/runner/run.go:1163`.

**Dead checks.** The stream type assertions at `pkg/runner/run.go:580,658,684` always pass, because retry wraps every provider.

**Where each special case applies:**
- The Bedrock setup diagnostic (`internal/provider/awscreds.go:30`) applies only on the nested path.
- OpenRouter attribution applies only on the main path.

#### Exit codes

`cmd/run.go:224-240` (`mapRunnerError`) maps errors to exit codes:

| Error | Exit code |
|---|---|
| `ConfigError` | 2 |
| `BudgetExceededError` | 4 |
| Provider error in category auth, rate limit, timeout, overloaded or server | 3 |
| Anything else | 1 |

#### Precedence inventory (t2)

| Setting | Main | Nested | gc |
|---|---|---|---|
| API key | `Options.APIKey` if non-empty, then env, then config, then `""` | env, then config. Does not inherit `Options` (`pkg/runner/options.go:72`) | env, then config |
| Base URL | `Options.BaseURL`, then env `AXE_<P>_BASE_URL`, then config, then `""` | env, then config | env, then config |

- **Bedrock region** resolves `AWS_REGION`, then `AWS_DEFAULT_REGION`, then `AXE_<P>_REGION`, then config, then `""` (`internal/config/config.go:123-146`). There is no override.
- **Bedrock ignores the `Options.APIKey` and `BaseURL` overrides.**
- **OpenRouter referer, title and categories** resolve env, then config.
- **A nil `GlobalConfig` on the nested path** becomes an empty config, so only env vars apply.

**Steps with no test today**, which milestone 001 must add:
- gc beyond its env key and base URL;
- nested config fallback, missing key, and ollama;
- title and categories env-over-config;
- the main path's OpenRouter wiring.

### Key decisions

#### Standing decisions

These were made at charting and apply to every milestone:

- **Every behaviour change is a documented bug fix.** It gets a CHANGELOG entry and needs no new opt-in key.
- **The Agent Run module is internal.** There are no new `pkg/runner` exports, and no exported Ceilings or outcome type.
- **ToolHook combined with `sub_agents` stays a `ConfigError`.** Sub-agents stay opaque.
- **Candidate 2 (provider construction) lands first.** Its constructor seam is how the Agent Run's fake-provider tests plug in.

#### Provider construction (t1, amended)

**Interface.** `provider.Open(Setup) (Provider, modelName string, err error)` in `internal/provider`. `Setup` holds:

- the `provider/model` string;
- a `Settings` interface with APIKey, BaseURL, Region, Referer, Title and Categories lookups. `*config.GlobalConfig` already satisfies it, so `internal/provider` does not import `internal/config`;
- the explicit `APIKey` and `BaseURL` overrides;
- the agent's `RetryConfig`, plus verbose and stderr;
- an optional constructor func. This is the test seam, and it sits below credential resolution.

**Descriptor table.** One table replaces `supportedProviders`, the `New` switch and `knownAPIKeyEnvVars`. Each row holds:

- the name;
- the API-key env var;
- the auth kind: key, none (ollama), or region (bedrock);
- a constructor that receives the attribution settings.

Further rules:

- The table keeps today's provider order, so the `unsupported provider` message stays identical. This is pinned by `cmd/run_test.go:145` and `internal/provider/registry_test.go:207`.
- `config.APIKeyEnvVar` keeps the `<NAME>_API_KEY` fallback.
- `provider.New` stays as a thin wrapper.

**Retry and streaming.**
- Retry always wraps the provider. `max_retries = 0` stays a pass-through, so the default is unchanged.
- Stream capability is read through `SupportsStream()`, and the always-true assertions are deleted.

**Errors.** There are two kinds:

- *Config*: malformed model, missing key, missing region.
- *Construct*: unknown provider (kept at exit 1, as COMPATIBILITY requires), or constructor failure.

| Caller | config | construct |
|---|---|---|
| runner | `ConfigError` | `RuntimeError` |
| `gc` | exit 2 | exit 1 |
| `call_agent` | cause `config` | cause `runtime` |

**Bedrock diagnostic.**
- The setup diagnostic applies on every path.
- Amended 2026-11-29: on the main path, the diagnostic is followed by the underlying error, including the credentials file path. Nested results stay path-free, because that text goes to an LLM.

**Duplicates.**
- There is one `provider.ParseModel`.
- The `cmd/run.go` copies of `parseModel` and `mapProviderError` are deleted.
- The runner keeps its own `mapProviderError`.
- `gc` keeps its own exit mapping.

#### Agent Run module (t3)

**Interface.** `internal/agentrun` exposes `Run(ctx, Spec) Outcome` and `Plan(Spec) (DryRunInfo, error)`.

**`Spec` holds:**
- the agent name and search directories;
- top-level-only overrides: model, skill, workdir, tools, max turns, MCP servers, API key, base URL, stream, timeout, max tokens, artifact dir, keep artifacts;
- seed messages;
- Ceilings;
- the provider factory;
- ToolHook and ToolObserver;
- stderr and verbose;
- an optional stream writer.

**`Outcome` holds:** text, cause (one of `ok`, `ceiling`, `config`, `runtime`, `cancelled`), the underlying error, usage and cost, tool-call details, artifacts, and budget state.

**Adapters.**
- **`runner.Run`** builds the `Spec` from `Options`. It keeps writing stdout or JSON, and maps the cause and error back to the unchanged error types. A budget `ceiling` writes the content first, then returns `BudgetExceededError` (exit 4).
- **`axe run`** stays an adapter over `runner.Run`.
- **`call_agent`** lives inside `agentrun`, because the module recurses into itself. It reads only the text and the cause.
- **Deleted:** `tool.ExecuteCallAgent`, `ExecuteOptions` and `runConversationLoop`. `internal/tool` keeps only the `call_agent` definition.

**What the module owns internally:**
- loading and resolution;
- the provider;
- MCP connect, merge, and error classification, by error type rather than substring;
- the turn loop: sequential, parallel, hook and observer;
- the dispatch order MCP → `call_agent` → registry, written once;
- memory and artifacts.

The 19-parameter `executeToolCalls` and `ExecuteOptions` collapse into one run-state value.

**Unchanged on purpose.**
- A sub-agent with no `workdir` still runs in the process cwd, and agents are looked up from different bases at the top and nested levels.
- Dry-run stays top-level only and runs before credentials.

**Nested runs.**
- They never stream.
- Hook and observer are top-level only.
- `[sub-agent]` verbose diagnostics stay on stderr.

**Behaviour the merged loop must keep.** A reply with tool calls when no tools were sent counts as done (`internal/tool/tool.go:418-420`, `pkg/runner/run.go:606`).

#### Ceilings (t4)

The governing rule: a Nested Run inherits what its parent has left. Its own explicit settings may tighten that, never loosen it. Omitted settings never tighten.

**Tokens.**
- Each nested run gets a child budget tracker, and every token it uses is also charged to every ancestor.
- The sub-agent's own `budget.max_tokens` caps its own subtree.
- If the parent has no budget, the sub-agent's budget applies to its own subtree only.
- Parallel siblings draw first come, first served, with nothing reserved.
- Checks run before each LLM call and before tools execute. A single call may overshoot.
- `internal/budget` grows parent and child trackers.
- `--json` and `Result` still report only the top-level run's own tokens, but the budget counts the whole tree.

**Deadline.** A nested run's deadline is the earliest of:
- the parent's remaining time;
- the direct parent's `sub_agents_config.timeout`, applied per call when greater than 0;
- the sub-agent's own `timeout`, when greater than 0.

Grandchildren use their own parent's setting. Nested runs get no 120s default. Retries and backoff consume the deadline.

**Depth.**
- Remaining depth = min(parent remaining − 1, own `max_depth` if set). The hard maximum of 5 still applies (`internal/agent/agent.go:158`).
- At 0 remaining, `call_agent` is not offered. A call made anyway is still rejected, as a defensive check.
- An omitted `max_depth` inherits the parent's remaining depth instead of defaulting to 3.

**Cancellation.** It is always inherited. An expired deadline gives cause `ceiling`. An explicit cancel gives `cancelled`.

#### Nested Outcome projection (t5)

**Result text.**
- **`ok`:** the sub-agent's text, unchanged, with `IsError` false.
- **Every other cause:** `IsError` is true, and the text is:

  `Error: sub-agent "X" failed (cause: <cause>) - <detail>. <advice>`

**Advice by cause:**

| Cause | Advice |
|---|---|
| `runtime` | You may retry or proceed without this result. |
| `config`, `ceiling` | Retrying will not succeed; proceed without this result. |
| `cancelled` | The run was cancelled. |

**Partial text.** On a `ceiling`, any partial text follows the error line as `Partial result:\n<text>`.

**Other changes.**
- Bad call arguments use the same line with cause `config`, which replaces the `call_agent error:` wording.
- The tool-resolve path goes through the same projection.

**Mapping, by error type:**

| Failure | Cause |
|---|---|
| Missing argument, agent not in `sub_agents`, load or validation error, malformed model, missing key or region, unresolvable tool, MCP config error | `config` |
| Unknown provider, construction failure, MCP connection failure, any provider error category, max turns, other failures | `runtime` |
| Budget exhausted (own or an ancestor's), deadline passed, depth limit | `ceiling` |
| Explicit cancel | `cancelled` |

**Unaffected:**
- Exit codes. A sub-agent failure is only a tool result.

**Also changes:**
- The verbose stderr line `[sub-agent] "X" failed` gains the cause.

**Left to the implementer:** how `"X"` renders when the agent name is empty.

#### Artifacts and memory at every depth (t6)

**Artifacts.**
- Each run follows its own `[artifacts]` settings.
  - The top level resolves `--artifact-dir`, then `artifacts.dir`, then a temporary directory when only `enabled` is set, then none.
  - Sub-agents use the same order without the flag.
  - A sub-agent with no `[artifacts]` settings gets no artifact directory.
- A sub-agent's temporary directory is removed before it returns, whatever the cause. An explicit `artifacts.dir` persists.
- `--keep-artifacts` applies only at the top level.
- Each run has its own tracker. Parent `Result.Artifacts` and `--json` no longer include files written by sub-agents.
- `default_write` comes from each run's own settings.
- `os.Setenv("AXE_ARTIFACT_DIR")` is removed. Each run expands `${AXE_ARTIFACT_DIR}` for the MCP servers it connects so headers see that run's own directory (Q2 substitution, 2026-12-01). No stdio transport exists; the process and shell environments are unchanged.
- `internal/artifact` takes over the lifecycle in one call used at every depth: resolve, create, remove or keep, and track.

**Memory.**
- Every depth loads memory and warns the same way. Sub-agent warnings are prefixed `[sub-agent]` and no longer need `--verbose`.
- Memory is saved only on `ok`, at every depth.
- Entry formats stay as they are: nested saves `Task: …\n\nContext:\n…`, and the top level saves its user message.
- `internal/memory` gains a small session type: load, over-limit warning, save on `ok`.

### Rejected approaches

- **An unknown provider as a config error (exit 2).** Rejected because COMPATIBILITY forbids changing an existing exit code. It stays a construct error (exit 1).
- **Changing the retry default.** Rejected; `max_retries = 0` stays the default.
- **A `runner.Options` region override.** Rejected as new public API that nobody has asked for.
- **Exported Ceilings or an exported outcome type in `pkg`.** Rejected; GLOSSARY says the Nested Outcome is a projection, not a type.
- **A separate slice that keeps today's nested behaviour during the engine merge, behind temporary switches.** Rejected. `response_format` and parallel tools come for free with the merge, and the switches would only be deleted later.
- **Nested runs streaming, and so `EventStream.Collect` (candidate 6).** Rejected; nested runs use `Send`.
- **Inheriting the parent's artifact directory when a sub-agent has none.** Rejected, because files must not cross the Nested Outcome. Migration: a sub-agent that needs this can set its `artifacts.dir` to the same path.
- **Saving partial results to memory on `ceiling`.** Rejected.

### Out of scope

- Candidate 3: wire-format codecs.
- Candidate 4: the tool environment, root selection and path validation.
- Candidate 5: a general effective-config step.
- Candidate 6: `EventStream.Collect`.
- Inheriting the sub-agent working directory, and the different lookup bases at the top and nested levels.
- Drift to file separately:
  - `write_file` runs MkdirAll before its symlink check;
  - OpenCode reads only `ToolCalls[0]`;
  - Ollama's status-code-to-category mapping is wrong;
  - `--stream=false` cannot override TOML;
  - bare type assertions in `pkg/runner/errors.go`.

### Test inventory (t7) and approved assertion rewrites

**Counts.** 302 test functions:

| Group | Count | Where they go |
|---|---:|---|
| Move | 118 | fake-provider tests at `agentrun` |
| Stay | 160 | adapter smoke tests, or not affected |
| Duplicate | 16 | removed, or merged into a named twin |
| Change on purpose | 8 | 12 assertion sites, listed below |

The duplicates are:
- `cmd/run_test.go`: `TestRun_APIError`, `TestRun_OpenAIProviderSuccess`, `TestRun_MissingAPIKeyOpenAI`, `TestRun_ConversationLoop_ToolCall`, `TestRun_JSON_IncludesToolCalls`, `TestRun_MemoryEnabled_AppendsEntry`, `TestRun_BudgetExceeded_ConversationLoop`;
- `cmd/run_integration_test.go`: `TestIntegration_SingleShot_StdinPiped`, `TestIntegration_ConversationLoop_SingleToolCall`, `TestIntegration_ConversationLoop_MaxTurnsExceeded`, `TestIntegration_SubAgent_ParallelExecution`, `TestIntegration_SubAgent_SequentialExecution`, `TestIntegration_MemoryAppend_AfterSuccessfulRun`, `TestIntegration_MemoryAppend_NotOnError`, `TestIntegration_MemoryLoad_IntoSystemPrompt`, `TestIntegration_Timeout_ContextDeadlineExceeded`.

**Human checkpoint.** Jaron approved the rewrites in the table below on 2026-11-29. **If any other assertion that pins current behaviour would have to change, Factory must stop that milestone and report it instead of rewriting.**

| Site | Test | Rewrite approved | Milestone |
|---|---|---|---|
| `pkg/runner/bedrock_parity_test.go:911-913` | `TestBedrock_AWSRunParity/failure_boundaries/nested/*` | Nested attempts equal `mainAttempts`, because nested runs honour `[retry]`. | 001 |
| `pkg/runner/bedrock_parity_test.go:925-929` | `nested/cancellation_after_request` | Approved by Jaron on 2026-11-29 (Factory P1): with nested `[retry]`, the text is `… failed - context canceled. You may retry or proceed without this result.` (no `timeout:` prefix), as on the main path. | 001 |
| `pkg/runner/credentials_option_test.go:221` and `pkg/runner/large_integer_args_test.go:408` | Bedrock seam tests | "Region in the key slot" is re-expressed for the region auth kind. Seam only; behaviour is unchanged. | 001 |
| `internal/tool/tool_test.go:805` | `TestExecuteCallAgent_MaxTurnsConfigured` | The nested-only max-turns text is replaced by the merged loop's wording. | 003 |
| `pkg/runner/max_turns_option_test.go:191` | `TestMaxTurnsOption_SubAgentNotInherited` | The negative check is updated to the new max-turns wording, so it does not pass vacuously. | 003 |
| `internal/tool/tool_test.go:213` | `TestExecuteCallAgent_DepthLimitReached` | The fixture is expressed as remaining depth 0. `call_agent` is not offered, and a forced call is rejected. | 004 (text in 005) |
| `internal/tool/tool_test.go:147,171,192` | `EmptyAgentName`, `EmptyTask`, `AgentNotAllowed` | `call_agent error: …` becomes the cause-`config` line with the config advice. | 005 |
| `pkg/runner/bedrock_parity_test.go:929` | nested failure rows | The old exact text gains `(cause: runtime)`. | 005 |
| `pkg/runner/bedrock_parity_test.go:858,929` | `nested/cancellation_after_request` | `(cause: cancelled) - … The run was cancelled.` | 005 |
| `cmd/run_test.go:3239,3294` | `TestRun_AutoGeneratedArtifactsCleanedUp` | Finds the temporary directory without `AXE_ARTIFACT_DIR`. | 006 |
| `cmd/run_test.go:3319,3374` | `TestRun_KeepArtifactsPreservesDirectory` | Parses the directory from the `artifacts preserved:` stderr line. | 006 |
| `internal/agentrun/nested_result_test.go` `TestCallAgent_OwnCeilingsIgnored` `own budget` row | P5 B2, approved by Jaron 2026-11-29 | The row becomes a tightening test: the sub-agent's own `max_tokens = 1` stops it before tools (content `reading`, 1 request). Its IsError/text follow 005 once 005 lands. | 004 |
| `internal/agentrun/observer_test.go` `TestToolObserverCancelDuringDecision`, `internal/agentrun/hook_test.go` `TestToolHookCancelDuringDecision` | P5 B1, approved by Jaron 2026-11-29 | The top-level Outcome cause becomes `cancelled` (an expired top-level deadline gives `ceiling`); `errors.Is(context.Canceled)` and message checks stay; runner errors and exit codes unchanged. | 004 |
| `pkg/runner/negative_max_tokens_test.go` `TestRun_NegativeMaxTokensSingleShot` (and any test pinning a negative `MaxTokens`) | P3, approved by Jaron 2026-11-29 | A negative `Options.MaxTokens` / `--max-tokens` is rejected as a `ConfigError` (exit 2) before any request, with a CHANGELOG Fixed entry. | 004 |
| The twelve `internal/agentrun` assertions listed in `054_agent_run_milestones_parked.md` P6 (`TestCallAgent_CheckOrder`, `TestCallAgent_SetupFailureText`, `TestCallAgent_MCPFailureText`, `TestCallAgent_BudgetBeforeFirstCall`, `TestCallAgent_BudgetAfterResponse`, `TestCallAgent_VerboseFailureLineCount`, `TestExecuteCallAgent_MaxTurnsConfigured`, `TestExecuteCallAgent_NilGlobalConfigEnvOnly`, `TestExecuteCallAgent_SetupErrorText`, `TestRun_NestedBudgetSiblings`, `TestCallAgent_RetryWithinDeadline`, `nestedResultSuffix`) | P6, approved by Jaron 2026-11-29 | Expected texts follow t5 (cause line, advice, `Partial result:`, `IsError`, one verbose failure line with the cause). | 005 |
| Nested setup-failure texts that expose absolute paths (skill, files, workdir), e.g. the skill rows of `TestCallAgent_SetupFailureText` and `TestCallAgent_CheckOrder` | P4, approved by Jaron 2026-11-29 | Nested setup-failure details become path-free, as provider-construct errors already are. | 005 |
| `internal/agentrun/cause_test.go` `TestRunNested_ContextEndCauses` `text` subtest (:136-137, :199, :210, :221, :230, :250, :266, :284, :297, :308, :321, :335; asserted :370-381) | P8, approved by Jaron 2026-12-01 | Every row's expected text follows R1–R7: ceiling rows take the ceiling advice (:250 gains `Partial result:` followed by `running`), cancelled rows take the cancelled advice, :297 a `runtime` line, :308 a `config` line, :321/:335 `ceiling` prefixes. Cause, request-count, timing and order checks unchanged. | 005 |
| `internal/agentrun/ceiling_budget_test.go:51-52` `TestCallAgent_OmittedBudgetNeverTightens` (three rows) | P8, approved by Jaron 2026-12-01 | `IsError` true, the `budget exceeded` ceiling line, then `Partial result:` followed by `t2`. Request count unchanged. | 005 |
| `internal/agentrun/ceiling_budget_test.go` `TestCallAgent_OwnBudgetTightens` (:229-230, :262-263, verbose line :273-275) | P8, approved by Jaron 2026-12-01 | `IsError` true, ceiling line and `Partial result:` followed by `c2` / `Partial result:` followed by `Delegating`; verbose line becomes `[sub-agent] "g2" failed (cause: ceiling): budget exceeded before first LLM call`. | 005 |
| `internal/agentrun/ceiling_deadline_test.go:157-158` `TestCallAgent_ZeroOwnSettingsNeverTighten` | P8, approved by Jaron 2026-12-01 | `IsError` true, ceiling line plus `Partial result:` followed by `t2`. Request, tool and deadline checks unchanged. | 005 |
| `internal/agentrun/ceiling_deadline_test.go:576-579` `TestCallAgent_DeadlineCoversSetup` | P8, approved by Jaron 2026-12-01 | Prefix gains `(cause: ceiling)` and the suffix becomes the ceiling advice. | 005 |
| `internal/agentrun/ceiling_depth_test.go` `TestCallAgent_DepthCheckOrder` (:51, :57, :63, :69, :75; asserted :89) | P8, approved by Jaron 2026-12-01 | `empty agent`/`empty task`/`agent not allowed` become `config` lines; `remaining 0 at depth 0`/`remaining 0 at depth 5` become the D5 line with N 0 and 5. Check order and zero request count unchanged. | 005 |
| `internal/agentrun/ceiling_depth_test.go:274` `TestRun_OwnMaxDepthTightens` | P8, approved by Jaron 2026-12-01 | Grandchild `g`'s forced-call result becomes the D5 line for agent `x` with N 2. | 005 |
| `internal/agentrun/nested_result_test.go` `TestCallAgent_OwnCeilingsTighten` `own budget` row (:688, asserted :708-709) | P8, approved by Jaron 2026-12-01 | `IsError` true, ceiling line plus `Partial result:` followed by `reading`. Request count (1) unchanged; `own max_depth` row unchanged. | 005 |
| `internal/agentrun` 003-era assertions pinning nested artifact routing, `AXE_ARTIFACT_DIR`, verbose-only nested memory warnings, and memory saved on a nested non-`ok` cause (e.g. `TestRun_NestedLeavesArtifactEnv`, `TestRun_NestedArtifactRouting`, `TestCallAgent_MemoryWarnings`, `TestCallAgent_BudgetAfterResponse` memory checks, `TestRun_NestedBudgetSiblings` memory checks) | P7, approved by Jaron 2026-11-29 (category; the 006 spec lists them exactly) | Expected behaviour follows t6. | 006 |

`pkg/runner/bedrock_parity_test.go:458,489` (`setup/main/missing_file`) needs no rewrite: under the t1 amendment the main error keeps the path, and `errors.Is(os.ErrNotExist)` still holds.

**Changes with no test today.** These need new tests, written first:
- Ceiling tightening;
- no 120s nested default;
- the per-call timeout applying only at the direct parent;
- budget exhaustion producing `ceiling` with `Partial result:`;
- sub-agents no longer writing into the parent's artifact directory and tracker;
- a nested temporary directory being removed, and `--keep-artifacts` applying only at the top level;
- `[sub-agent]` memory warnings without `--verbose`;
- the cause on the verbose failure line;
- nested `response_format`, attribution and parallel tools;
- gc retry and attribution.

**Seams.**
- **The runner's `newProvider func(name, key, baseURL string)` hook becomes the `Setup` constructor seam.** Its users are `pkg/runner/run_test.go:97,158,222`, `pkg/runner/credentials_option_test.go:199,236` and `pkg/runner/large_integer_args_test.go:400-412`.
  - The constructor must still be skipped when a key or region is missing.
  - `capturingProvider` in `pkg/runner/run_test.go` is the model for scripted fake providers.
- **`drainEventStream` must stay unit-testable wherever it lands.** It is covered by 11 tests in `stream_test.go` and 5 call sites in `large_integer_args_test.go`.

**Not inventoried in detail:** `cmd/gc_test.go` and the provider-specific `cmd/run_*_test.go` files. Milestone 001 checks them.

### Constraints and assumptions

**Gates.** Every milestone runs `go test -race ./...`, `golangci-lint run` and `make apidiff`. `make apidiff` must report no change to `pkg/runner`.

**Explicit vs omitted.** Each setting's resolution order is preserved, with tests that cover explicit flag values separately from omitted ones (AGENTS.md).

**Anchor tags.** `// @anchor:` tags go on `provider.Open` (milestone 001) and the `agentrun` entry point (002), following `TAGS.md`.

**Docs by milestone:**

| Milestone | Docs |
|---|---|
| 001 | provider docs and the CHANGELOG |
| 003 | the `GLOSSARY.md` Agent Run sentence: "`agentrun` is the single module behind the `axe run`, `Run`, and `call_agent` adapters." |
| 004 | depth and timeout sections of `docs/design/sub-agent-pattern.md` |
| 005 | §Failure Handling of the same file |
| 006 | `docs/design/memory-system.md` and the artifact notes |

Each behaviour-changing milestone has its own CHANGELOG entry under bug fixes.

**Assumption.** Factory builds each milestone test-first, in vertical slices (tdd skill).

### Resolved questions

Every question below was decided with Jaron, from the wayfinder tickets.

- **t1, t2: provider construction interface, precedence and errors.**
  - The unknown-provider exit code is kept (amendment of 2026-11-26).
  - The main Bedrock error keeps the file path (amendment of 2026-11-29).
- **t3: the Agent Run interface and adapters.**
- **t4: Ceiling semantics.**
- **t5: Nested Outcome text, causes and `IsError`.** Exit codes are unaffected.
- **t6: artifact and memory lifecycle.**
- **t7: test inventory.**
- **t8: milestone order and the up-front checkpoint list.**

### UI/UX

No UI. The user-visible surfaces are:
- stderr diagnostics, which are not part of the contract;
- the `call_agent` tool-result text the parent LLM reads, decided in t5.

### -ilities

- **Performance and memory:** no constraint.
- **Stability:** concurrent `runner.Run` calls must be race-free under `go test -race`. Removing the process-wide setenv is part of this.
- **Retries:** a Nested Run's retries never exceed its own deadline.
- **Scalability and availability:** no constraint.

## Milestones

- [x] 001: Every path builds providers through one `provider.Open`
  - needs: none
  - **Outcome.**
    - The runner, `gc` and `call_agent` each get a fully set-up provider from `provider.Open`.
    - `gc` and sub-agents honour `[retry]` and send OpenRouter attribution.
    - The main path gets the Bedrock setup diagnostic and keeps the underlying detail.
    - The missing key and missing region messages are identical everywhere.
    - Exit codes are unchanged, including exit 1 for an unknown provider.
  - **Acceptance.**
    - The descriptor table is the only provider list, and the provider order is unchanged.
    - The duplicate `parseModel` and `mapProviderError` copies in `cmd/run.go` are deleted.
    - The precedence steps that had no test are now tested.
    - The approved 001 rewrites are applied.
- [x] 002: `runner.Run` is a thin adapter over `internal/agentrun`
  - needs: 001
  - **Outcome.**
    - `runner.run()` becomes `agentrun.Run` and `agentrun.Plan`, with `Spec` and `Outcome`.
    - `runner.Run` maps the `Outcome` back to the unchanged error types and output.
    - Moved tests drive `agentrun` with scripted fake providers through the 001 constructor seam.
    - No user-visible behaviour change. `call_agent` still uses the old engine.
  - **Acceptance.** No existing assertion changes, and `make apidiff` is clean.
- [x] 003: `call_agent` runs inside `agentrun`, with one engine
  - needs: 002
  - **Outcome.**
    - Nested Runs recurse through `agentrun`.
    - `tool.ExecuteCallAgent`, `ExecuteOptions` and `runConversationLoop` are deleted.
    - The dispatch order and MCP error classification are written once.
    - Sub-agents gain `response_format` and parallel tool calls, documented as bug fixes.
    - The `GLOSSARY.md` sentence is added.
    - The no-tools-sent rule is kept.
  - **Acceptance.** The approved 003 rewrites are applied.
- [x] 004: Sub-agents inherit Ceilings and may only tighten them
  - needs: 003
  - **Outcome.** Token, deadline, depth and cancellation behave as decided in t4:
    - child budget trackers charge their ancestors;
    - the deadline is the minimum of the three limits, with no nested 120s default;
    - depth is the min rule, and `call_agent` is not offered at 0;
    - an expired deadline gives `ceiling`, and an explicit cancel gives `cancelled` on the `Outcome`.
  - **Acceptance.**
    - New tests cover tightening and that omitted settings never tighten.
    - The 004 rewrite is applied.
- [ ] 005: `call_agent` results report the Nested Outcome cause
  - needs: 003, 007
  - **Outcome.**
    - The failure line, the advice for each cause, `Partial result:` on a `ceiling`, and `IsError` follow t5.
    - Every failure maps to a cause by error type.
    - The verbose failure line gains the cause.
    - §Failure Handling in `docs/design/sub-agent-pattern.md` is rewritten to match.
    - Exit codes are unchanged.
  - **Acceptance.** The approved 005 rewrites are applied.
- [ ] 006: Artifacts and memory behave the same at every depth
  - needs: 003
  - **Outcome.**
    - Each run follows its own `[artifacts]` settings and has its own tracker.
    - A nested temporary directory is removed before it returns, and `--keep-artifacts` applies only at the top level.
    - The `AXE_ARTIFACT_DIR` setenv is replaced by per-run expansion of `${AXE_ARTIFACT_DIR}` in the headers of the MCP servers that run connects (Q2 substitution, 2026-12-01).
    - Memory warnings print at every depth, and memory is saved only on `ok`.
    - `internal/artifact` owns the lifecycle, and `internal/memory` has a session type.
    - The CHANGELOG includes the migration note for sub-agents that wrote into the parent's directory.
  - **Acceptance.** The approved 006 rewrites are applied.

  - **Q2 (approved 2026-12-01, durable).** Jaron approved substituting per-run HTTP MCP header expansion for the outcome's stdio clause, and Q1 ("yes take it over") authorized the sole writer. No stdio transport exists at HEAD (`MCPServerConfig` carries only `name`, `url`, `transport` and `headers`; validation accepts only `sse` and `streamable-http`), so the `AXE_ARTIFACT_DIR` setenv is replaced by per-run expansion of `${AXE_ARTIFACT_DIR}` in the headers of the MCP servers that run connects. The configured variable expands to the connecting run's own directory; the process and shell environments are unchanged (the shell tool never sees the variable); no stdio support is added. This changes the delivery mechanism named in the outcome, not the 006 acceptance; it adds no new acceptance or security decision. The stale stdio examples in docs/README remain a separate issue.
- [ ] 007: One serialized stderr shared by a top-level run and its descendants
  - needs: 003
  - **Outcome.**
    - The top-level run owns one serialized stderr for itself and all its descendants, including the existing cleanup warning; one run-scoped wrapper, not independently wrapping each nested run.
    - The top-level default stays `os.Stderr`; a direct `CallAgent` with nil `Parent.Stderr` prints nothing.
    - Diagnostics stay byte-identical; no `pkg/runner` API change; no behavior or adoption change to cleanup, artifacts, memory or MCP work.
  - **Acceptance.** On an ordinary capture buffer via the focused `internal/agentrun/stderr_serialization_test.go` and `TestRun_SerializesSiblingStderr`, a real focused `-race` RED before production reports both racing failure-record writes once per sibling, with both race stacks from the two sibling goroutines — RED reports without requiring intact racy output; GREEN then accounts separately for all known non-failure records after `Run` returns and compares every remaining byte to exactly the two complete diagnostic records, once each, in either order. The operative proof path is the existing 005 verbose-rejection path (two parallel sibling calls, each rejected under `--verbose`, through `failureResult`); the provider-call-failure candidate is proposed-only (P13), not accepted scope. The proof does not replace 006's quiet-warning tests.

  - **Approval (2026-12-02, durable).** Jaron: "I approve a separate prerequisite to serialize shared stderr writes and prove the fix with a race test". 003 is the retained dependency; 007 is not 005's or 006's replacement milestone and 006 stays parked under P11. The 005 partial commit `3dec718d9eb85023fc670ca61cb2f2b187e417c9` is baseline, not adopted. 005 waits on 007 (`needs: 003, 007`); 006 keeps `needs: 003` and remains parked under P11.
