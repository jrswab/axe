# Retry

Agents can retry on transient LLM provider errors — rate limits (429), server errors (5xx), and timeouts. Retry is opt-in and disabled by default.

| Field | Default | Description |
|---|---|---|
| `max_retries` | 0 | Number of retry attempts after the initial request. 0 disables retry. |
| `backoff` | `"exponential"` | Strategy: `"exponential"` (with jitter), `"linear"`, or `"fixed"` |
| `initial_delay_ms` | 500 | Base delay in milliseconds before the first retry |
| `max_delay_ms` | 30000 | Maximum delay cap in milliseconds |

Only transient errors are retried. Authentication errors (401/403) and bad requests (400) are never retried.

Each Agent Run resolves its own `[retry]` block from its agent definition. A sub-agent retries according to its own settings; it does not inherit its parent's, and a sub-agent with `stream = true` does not retry stream failures.

When `--verbose` is enabled, each retry attempt is logged to stderr. The `--json` envelope includes a `retry_attempts` field for observability.

```toml
[retry]
max_retries = 3
backoff = "exponential"
initial_delay_ms = 500
max_delay_ms = 30000
```
