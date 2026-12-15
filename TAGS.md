# Anchor tag registry

See [Anchor tags](AGENTS.md#anchor-tags) for the tagging policy.

## Discovery

Search tracked non-Markdown text files from the repository root:

```sh
git grep -n -I -F -e '@anchor:' -- . ':(exclude,glob)**/*.[mM][dD]' ':(exclude,glob)**/*.[mM][aA][rR][kK][dD][oO][wW][nN]'
```

This excludes Markdown documentation examples and binary files; exit 1 means no matches.

## Surfaces

- **provider** — Provider selection, credential configuration, Bedrock region validation and safe Nested credential diagnostics, compatible API responses, and optional gateway cost policy. Lookup: `@anchor:provider:`.
- **context-search** — Optional native Context.dev search entry, tool name and registration. Lookup: `@anchor:context-search:`.

- **command-env** — Host-supplied extra environment for model-chosen commands: policy for rejecting malformed or sandbox-owned `Options.CommandEnv` keys and the boundary where validated pairs join the run_command sandbox. Lookup: `@anchor:command-env:`.
- **empty-reply** — Opt-in recovery of a final reply with no content and no tool calls: when it counts as empty, how a retry nudges the model and raises the output cap, and the error when retries are spent. Lookup: `@anchor:empty-reply:`.
- **command-validation** — Heuristic shell command validation for run_command: which `/` occurrences count as absolute path starts versus relative path separators. Lookup: `@anchor:command-validation:`.

Once a surface has its first anchor, register its name, a one-line meaning, and its exact `@anchor:<surface>:` lookup pattern with the actual surface name. Search by this stable pattern rather than cached line numbers. Update the entry when anchors are added or renamed, and remove it when the last anchor for that surface is removed.

Completion: every implemented source surface is listed, and every registry entry matches at least one source anchor.
