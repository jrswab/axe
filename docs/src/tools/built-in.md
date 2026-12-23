# Built-in Tools

When tools are enabled, the agent enters a conversation loop — the LLM can make tool calls, receive results, and continue reasoning for up to `max_turns` turns (default: 50).

Enable tools by adding them to the agent's `tools` field:

```toml
tools = ["read_file", "list_directory", "run_command"]
```

## Available Tools

| Tool | Description |
|---|---|
| `list_directory` | List contents of a directory relative to the working directory |
| `read_file` | Read file contents with line-numbered output and optional pagination (offset/limit) |
| `write_file` | Create or overwrite a file, creating parent directories as needed |
| `edit_file` | Find and replace exact text in a file, with optional replace-all mode |
| `run_command` | Execute a shell command via `sh -c` and return combined output |
| `url_fetch` | Fetch URL content with HTML stripping and truncation |
| `web_search` | Search the web and return results |
| `context_search` | Search Context.dev with Highlights and source URLs; requires `CONTEXT_DEV_API_KEY` |
| `searchapi_search` | Search Google through SearchApi; requires `SEARCHAPI_API_KEY` |
| `tinyfish_search` | Search the web with TinySearch and return titles, source URLs and snippets; requires `TINYFISH_API_KEY` |
| `call_agent` | Delegate a task to a sub-agent (controlled via `sub_agents`, not `tools`) |

> **Note:** The `call_agent` tool is not listed in `tools` — it is automatically available when `sub_agents` is configured and the depth limit has not been reached.
>
> A successful sub-agent returns its final text unwrapped. A failed one returns `Error [<cause>]: sub-agent "<name>" failed - <detail>. You may retry or proceed without this result.`, where `<cause>` is one of `ceiling` (a spent token budget, the depth limit or the per-level deadline), `config`, `runtime` or `cancelled`. A budget spent mid-run keeps the partial text under a `Partial result:` marker, and validation failures return `Error [config]: <detail>` without a sub-agent name.

## Context search

Select `tools = ["context_search"]` to use Context.dev; the existing Tavily `web_search` is unchanged. Set `CONTEXT_DEV_API_KEY` in the environment. Requests consume Context API credits.

Queries accept 1–500 characters and return up to ten results with Highlights enabled. Missing or unsuccessful Highlights use labelled search descriptions. Empty results are reported explicitly; malformed or partial responses fail. Search has a 30-second overall deadline and a 2 MiB decoded-response limit. Pages are not fetched automatically.

If `allowed_hosts` is configured, include `api.context.dev` for the outbound search request. Returned source URLs are citations, not fetched destinations; `url_fetch` applies its own host checks when selected separately.

## SearchApi search

Select `tools = ["searchapi_search"]` to search Google through [SearchApi](https://www.searchapi.io/docs/google); the existing Tavily `web_search` is unchanged. Set `SEARCHAPI_API_KEY` in the environment.

Each call returns the first page of organic results (up to ten) with title, URL, date when present and snippet. Results default to the United States and English. The search has a 30-second deadline and a 2 MiB decoded-response limit. Pages are not fetched automatically.

Google returns some results as `google.com/goto` redirects that often open a Google page instead of the site. The tool sends those links to SearchApi's [Google Resolve API](https://www.searchapi.io/docs/google-resolve-api) in one batch to get the publisher URL. This can take tens of seconds, so it stops after 45 seconds or half of the time the agent has left, whichever is shorter. A link that is not resolved keeps the redirect and shows its site in the title. Set `AXE_SEARCHAPI_RESOLVE_LINKS=false` to skip this step.

If `allowed_hosts` is configured, include `www.searchapi.io` for the outbound requests. Returned source URLs are citations, not fetched destinations; `url_fetch` applies its own host checks when selected separately.

## TinyFish search

Select `tools = ["tinyfish_search"]` to use [TinySearch](https://docs.tinyfish.ai/tinysearch/api/search), TinyFish's web search API for agents; the existing Tavily `web_search` is unchanged. Set `TINYFISH_API_KEY` in the environment.

Queries accept 1–2000 characters. No location or language is sent, so results default to US/English. The API has no result-count parameter; every returned result is listed with its title, URL, publication date when present, and snippet. Empty results are reported explicitly; malformed responses fail. Search has a 30-second overall deadline and a 2 MiB decoded-response limit. Pages are not fetched automatically. Requests send `X-TF-Client-Name: axe` so TinyFish can identify traffic from Axe.

If `allowed_hosts` is configured, include `api.search.tinyfish.ai` for the outbound search request. Returned source URLs are citations, not fetched destinations; `url_fetch` applies its own host checks when selected separately.

## Path Security

All file tools (`list_directory`, `read_file`, `write_file`, `edit_file`) are sandboxed to the agent's working directory. Absolute paths, `..` traversal, and symlink escapes are rejected.

### run_command Sandbox

`run_command` also applies heuristic path validation — it rejects commands containing:

- `..` path components that would escape the working directory
- Absolute paths outside the working directory
- `~` in shell expansion position (home directory expansion)

> **Note:** This is a heuristic guard, not airtight sandboxing. Shell is Turing-complete, and sufficiently creative constructs (variable expansion, command substitution, `eval`, aliases) can bypass it. For full sandboxing, run axe inside Docker.

### Command environment

`run_command` builds an explicit environment: `HOME` and `TMPDIR` are set to the working directory, `PATH` and locale/identity/terminal variables (`LANG`, `LC_ALL`, `USER`, `LOGNAME`, `TERM`) are inherited from the parent process, and everything else is stripped.

Embedding programs can add pairs to this environment with `runner.Options.CommandEnv` (`KEY=VALUE`, split at the first `=`), so proxy, CA, `git` and `gh` settings reach the commands an agent runs. A nil or empty list keeps the environment unchanged. Entries for keys the sandbox sets or inherits (`HOME`, `TMPDIR`, `PATH`, `LANG`, `LC_ALL`, `USER`, `LOGNAME`, `TERM`) are rejected. Values are treated as secrets: the runner's own diagnostics and config errors never print them, but command output, model requests and `Result` can contain them. Sub-agents started through `call_agent` do not inherit the pairs.

## Tool Output Truncation

Tool call outputs are truncated to **1024 bytes**. Truncated outputs end with `... (truncated)`. This affects the `tool_call_details` array in JSON output — plan accordingly if you're scripting against it.

## Parallel Execution

When an LLM returns multiple tool calls in a single turn, they run concurrently by default. This applies to both built-in tools and sub-agent calls. Disable with `parallel = false` in `[sub_agents_config]`. A nested run (a sub-agent started through `call_agent`) is the exception: its tool calls default to serial dispatch unless `[sub_agents_config] parallel = true` is explicitly set.
