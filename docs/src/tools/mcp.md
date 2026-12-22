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

## Configuration Fields

| Field | Required | Description |
|---|---|---|
| `name` | Yes | Human-readable identifier for the server |
| `url` | Yes | MCP server endpoint URL |
| `transport` | Yes | `"sse"` or `"streamable-http"` |
| `headers` | No | HTTP headers; values support `${ENV_VAR}` interpolation (trusted configs only) |

Auto-discovered project configs (`<cwd>/axe/agents/`, `<workdir>/axe/agents/`) are untrusted by default: `${ENV_VAR}` expansion in `headers` is rejected, and server hosts must be public (`hostcheck` blocks non-public addresses including loopback, RFC 1918 private, link-local, CGNAT `100.64.0.0/10`, `0.0.0.0/8`, and IPv6 unique-local/link-local at connect and dial time). Use `--trust-project-agents` (or `Options.TrustProjectAgents`) to restore env-expanded headers and loopback/private MCP servers for project configs.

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
