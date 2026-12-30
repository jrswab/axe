# MCP Tools

Agents can use tools from external [MCP](https://modelcontextprotocol.io/) servers. Declare servers in the agent TOML with `[[mcp_servers]]`:

```toml
[[mcp_servers]]
name = "my-tools"
url = "https://my-mcp-server.example.com/sse"
transport = "sse"
headers = { Authorization = "Bearer ${MY_TOKEN}" }  # trusted/global configs only
```

At startup, axe connects to each declared server, discovers available tools via `tools/list`, and makes them available to the LLM alongside built-in tools.

For every config, trusted or not, configured headers are never forwarded on a cross-host redirect: when a redirect target's host (hostname, compared case-insensitively, and effective port) differs from the configured server's, the configured headers are stripped from the redirected request. A redirect within the configured host still carries them.

## Tool Parameters

Parameters that take a list or an object are declared to the LLM as strings, with the real type at the start of the description (for example `Type array: ...`). When the LLM fills them with JSON text such as `["a.txt", "b.txt"]`, axe sends the server the JSON value. Any other text is sent unchanged as a string, and the server decides whether to accept it.

## Configuration Fields

| Field | Required | Description |
|---|---|---|
| `name` | Yes | Human-readable identifier for the server |
| `url` | Yes | MCP server endpoint URL |
| `transport` | Yes | `"sse"` or `"streamable-http"` |
| `headers` | No | HTTP headers; values support `${ENV_VAR}` interpolation (trusted configs only) |

Auto-discovered project configs (`<cwd>/axe/agents/`, `<workdir>/axe/agents/`) are untrusted by default: `${ENV_VAR}` expansion in `headers` is rejected, and server hosts must be public (`hostcheck` blocks loopback, private, and reserved IP ranges at connect and dial time). Use `--trust-project-agents` (or `Options.TrustProjectAgents`) to restore env-expanded headers and loopback/private MCP servers for project configs.

## stdio Transport

For local MCP servers using stdio transport:

```toml
[[mcp_servers]]
name = "filesystem"
transport = "stdio"
command = "/usr/local/bin/mcp-server-filesystem"
args = ["--root", "/home/user/projects"]
```

## Precedence

MCP tools are controlled entirely by `[[mcp_servers]]` — they are not listed in the `tools` field. If an MCP tool has the same name as an enabled built-in tool, the built-in takes precedence.
