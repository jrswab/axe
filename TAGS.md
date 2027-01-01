# Anchor tag registry

See [Anchor tags](AGENTS.md#anchor-tags) for the tagging policy.

## Discovery

Search tracked non-Markdown text files from the repository root:

```sh
git grep -n -I -F -e '@anchor:' -- . ':(exclude,glob)**/*.[mM][dD]' ':(exclude,glob)**/*.[mM][aA][rR][kK][dD][oO][wW][nN]'
```

This excludes Markdown documentation examples and binary files; exit 1 means no matches.

## Surfaces

- **agent-run** — Agent Run core/adapter split: `execute` performs one Agent Run (context resolution, provider setup, retry, conversation loop, tool dispatch, result assembly, memory append) and returns a `*Result` without output projection, plus — for a top-level, non-dry-run Result — a `finalize` closure the caller invokes with its projection error to commit memory, tear the artifact directory down, and cancel the run context; a Nested Run, an early error and a dry run finalize inside `execute` itself. Retry, response_format, streaming and the artifact lifecycle are resolved from that run's own agent definition, Nested included. `run`/`Run` project stdout, JSON and dry-run behaviour while the auto-created artifacts still exist. One `dispatchToolCall` routes MCP → `call_agent` → registry for serial and parallel turns; `executeCallAgent` runs a Nested Run through the same core with an internal Ceiling carrying remaining tokens, deadline, depth and cancellation, projects the closed Nested Outcome cause (`ok | ceiling | config | runtime | cancelled`) onto the tool result, and `internal/tool` keeps only the `call_agent` schema and argument validation. Lookup: `@anchor:agent-run:`.
- **provider** — Provider selection, credential configuration, Bedrock region validation and safe Nested credential diagnostics, compatible API responses, optional gateway cost policy, and the budget guard that refuses a send once the shared token budget is spent (sitting under the retry decorator so a backoff retry never reaches the wire). Lookup: `@anchor:provider:`.
- **context-search** — Optional native Context.dev search entry, tool name and registration. Lookup: `@anchor:context-search:`.
- **hostcheck** — Private and reserved IP range list and exact hostname allowlist matching used by URL and MCP host guards. Lookup: `@anchor:hostcheck:`.
- **web-search** — Tavily `web_search` effective base URL selection and `allowed_hosts` policy. Lookup: `@anchor:web-search:`.
- **searchapi-search** — Optional native SearchApi (Google) search entry, tool name and registration. Lookup: `@anchor:searchapi-search:`.
- **serpapi-search** — Optional native SerpApi (Google) search entry, tool name and registration. Lookup: `@anchor:serpapi-search:`.
- **tinyfish-search** — Optional native TinySearch (TinyFish) search entry, tool name and registration. Lookup: `@anchor:tinyfish-search:`.
- **command-env** — Host-supplied extra environment for model-chosen commands: policy for rejecting malformed or sandbox-owned `Options.CommandEnv` keys and the boundary where validated pairs join the run_command sandbox. Lookup: `@anchor:command-env:`.
- **command-sandbox** — Opt-in OS filesystem sandbox for `run_command` (`command_sandbox` TOML key and `Options.CommandSandbox`): strict Linux Landlock profile with its self-re-exec child-only wrapper, strict macOS `sandbox-exec` profile with workdir SBPL escaping, the platform availability query and macOS `/usr/bin/sandbox-exec` probe, network-allowed scope, and the hard actionable error when the platform sandbox is unavailable. Lookup: `@anchor:command-sandbox:`.
- **empty-reply** — Opt-in recovery of a final reply with no content and no tool calls: when it counts as empty, how a retry nudges the model and raises the output cap, and the error when retries are spent. Lookup: `@anchor:empty-reply:`.
- **command-validation** — Heuristic shell command validation for run_command: which `/` occurrences count as absolute path starts versus relative path separators, and the boundary that validates quoted nested shell/eval commands and refuses absolute paths containing `..`, traversal, and symlink escapes including bare relative operands. Lookup: `@anchor:command-validation:`.
- **config-trust** — Untrusted auto-discovered project agent configs: classification of trusted explicit/global sources versus untrusted `<cwd>/axe/agents` and `<workdir>/axe/agents`, project-root confinement for path fields (including `axe gc` memory paths), rejection of MCP header env expansion and non-public MCP hosts at connect and dial time, forced command sandbox for `run_command` with load-time refusal where the sandbox is unavailable, and the `--trust-project-agents` / `Options.TrustProjectAgents` opt-in — plus the default-on (every config, trusted or not) trust-boundary bug fixes: `files` matches reached through intermediate symlinked directories pointing outside the workdir are skipped, configured MCP headers are never forwarded on cross-host redirects, and `axe agents init` rejects names containing path separators, `..`, quotes, or control characters before joining into a path or interpolating into TOML (the same validation guards the `axe agents edit` path join). Lookup: `@anchor:config-trust:`.
- **tool-io** — Tool input/output safety: `read_file` offset/limit overflow clamping, fixed default-on model-visible output caps (`read_file`/`list_directory`/MCP 100 KB, `read_file` disk reads and MCP HTTP response bodies 10 MiB), the dispatch panic guard that turns a tool panic into an `IsError` result for serial and parallel dispatch, and the `O_NOFOLLOW` + Linux `/proc/self/fd` real-path file-open hardening with its accepted residual race. Lookup: `@anchor:tool-io:`.

Once a surface has its first anchor, register its name, a one-line meaning, and its exact `@anchor:<surface>:` lookup pattern with the actual surface name. Search by this stable pattern rather than cached line numbers. Update the entry when anchors are added or renamed, and remove it when the last anchor for that surface is removed.

Completion: every implemented source surface is listed, and every registry entry matches at least one source anchor.
