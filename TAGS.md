# Anchor tag registry

See [Anchor tags](AGENTS.md#anchor-tags) for the tagging policy.

## Discovery

Search tracked non-Markdown text files from the repository root:

```sh
git grep -n -I -F -e '@anchor:' -- . ':(exclude,glob)**/*.[mM][dD]' ':(exclude,glob)**/*.[mM][aA][rR][kK][dD][oO][wW][nN]'
```

This excludes Markdown documentation examples and binary files; exit 1 means no matches.

## Surfaces

- **provider** — Provider setup through `Open` and the descriptor table, one setup call for Main and Nested runs and one for gc, credential configuration, Bedrock region validation and setup guidance (path-free for Nested results), cache placement, compatible API responses and tool schemas, and optional gateway cost policy. Lookup: `@anchor:provider:`.
- **artifact** — One per-run artifact lifecycle in `internal/artifact`: resolve, create, remove or keep, and track one run's directory at any depth. Lookup: `@anchor:artifact:`.
- **agentrun** — The internal Agent Run engine behind `runner.Run` and `call_agent`: Spec resolution, dry-run planning, the turn loop at every depth, Ceiling inheritance, context-end cause classification, MCP connect-error classification, the Options/Outcome adapter mapping and the Nested Outcome projection, one serialized stderr shared by the top-level Run and its descendants. Lookup: `@anchor:agentrun:`.

Once a surface has its first anchor, register its name, a one-line meaning, and its exact `@anchor:<surface>:` lookup pattern with the actual surface name. Search by this stable pattern rather than cached line numbers. Update the entry when anchors are added or renamed, and remove it when the last anchor for that surface is removed.

Completion: every implemented source surface is listed, and every registry entry matches at least one source anchor.
