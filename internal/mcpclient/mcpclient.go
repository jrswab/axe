package mcpclient

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/jrswab/axe/internal/agent"
	"github.com/jrswab/axe/internal/envinterp"
	"github.com/jrswab/axe/internal/hostcheck"
	"github.com/jrswab/axe/internal/projecttrust"
	"github.com/jrswab/axe/internal/provider"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// Client wraps an MCP session for one configured server.
type Client struct {
	name        string
	session     *mcp.ClientSession
	closeFn     func() error
	toolSchemas map[string]map[string]string // tool name -> param name -> type
}

// @anchor:config-trust:boundary Check untrusted project config MCP server
// hosts at connect time and again at dial time, dialing the validated IP.
// ErrBlockedHost identifies an MCP connection refused because an untrusted
// project config targets a non-public host.
var ErrBlockedHost = errors.New("MCP server host blocked")

// ConnectOptions configures MCP connection policy for one server.
type ConnectOptions struct {
	// PublicHostsOnly restricts the server host to public addresses, checked
	// at connect time and again at dial time (defeating DNS rebinding and
	// redirects to private hosts).
	PublicHostsOnly bool
	// Resolver performs DNS lookups for the public-host checks. Nil uses
	// net.DefaultResolver.
	Resolver hostcheck.Resolver
	// Field is the config field named in an untrusted-host rejection.
	Field string
	// DialContext dials the validated target address. Nil uses a net.Dialer.
	DialContext func(ctx context.Context, network, addr string) (net.Conn, error)
}

// Connect initializes an MCP client session for one server config.
func Connect(ctx context.Context, cfg agent.MCPServerConfig) (*Client, error) {
	return ConnectWithOptions(ctx, cfg, ConnectOptions{})
}

// ConnectWithOptions initializes an MCP client session with connection policy.
func ConnectWithOptions(ctx context.Context, cfg agent.MCPServerConfig, opts ConnectOptions) (*Client, error) {
	headers, err := envinterp.ExpandHeaders(cfg.Headers)
	if err != nil {
		return nil, err
	}

	transportBase := http.RoundTripper(http.DefaultTransport)
	if opts.PublicHostsOnly {
		resolver := opts.Resolver
		if resolver == nil {
			resolver = net.DefaultResolver
		}
		parsed, parseErr := url.Parse(strings.TrimSpace(cfg.URL))
		if parseErr != nil {
			return nil, projecttrust.FieldError(opts.Field, fmt.Errorf("invalid URL: %w", parseErr))
		}
		host := parsed.Hostname()
		if host == "" {
			return nil, projecttrust.Error(opts.Field, "has no host")
		}
		if _, checkErr := hostcheck.CheckHost(ctx, host, nil, resolver); checkErr != nil {
			return nil, fmt.Errorf("%w: %w", ErrBlockedHost, projecttrust.Error(opts.Field, fmt.Sprintf("host %q is not public: %v", host, checkErr)))
		}
		base, ok := http.DefaultTransport.(*http.Transport)
		if ok {
			base = base.Clone()
		} else {
			base = &http.Transport{}
		}
		// Match url_fetch: an environment proxy must not bypass the public-host
		// check by accepting the proxy address while reaching a private target.
		base.Proxy = nil
		dial := opts.DialContext
		if dial == nil {
			dial = (&net.Dialer{}).DialContext
		}
		base.DialContext = func(dialCtx context.Context, network, addr string) (net.Conn, error) {
			dialHost, port, splitErr := net.SplitHostPort(addr)
			if splitErr != nil {
				return nil, splitErr
			}
			dialIP, checkErr := hostcheck.CheckHost(dialCtx, dialHost, nil, resolver)
			if checkErr != nil {
				return nil, fmt.Errorf("%w: %w", ErrBlockedHost, projecttrust.Error(opts.Field, fmt.Sprintf("host %q is not public: %v", dialHost, checkErr)))
			}
			target := addr
			if dialIP != nil && port != "" {
				target = net.JoinHostPort(dialIP.String(), port)
			}
			return dial(dialCtx, network, target)
		}
		transportBase = base
	}

	httpClient := &http.Client{Transport: &headerRoundTripper{base: transportBase, headers: headers}}

	var transport mcp.Transport
	switch cfg.Transport {
	case "sse":
		transport = &mcp.SSEClientTransport{Endpoint: cfg.URL, HTTPClient: httpClient}
	case "streamable-http":
		transport = &mcp.StreamableClientTransport{Endpoint: cfg.URL, HTTPClient: httpClient}
	default:
		return nil, fmt.Errorf("unsupported MCP transport %q", cfg.Transport)
	}

	client := mcp.NewClient(&mcp.Implementation{Name: "axe", Version: "1.15.0"}, nil)
	session, err := client.Connect(ctx, transport, nil)
	if err != nil {
		return nil, fmt.Errorf("connect MCP server %q: %w", cfg.Name, err)
	}

	return &Client{name: cfg.Name, session: session}, nil
}

// Name returns the configured server name.
func (c *Client) Name() string {
	return c.name
}

// Close closes the underlying MCP session.
func (c *Client) Close() error {
	if c == nil {
		return nil
	}
	if c.closeFn != nil {
		return c.closeFn()
	}
	if c.session == nil {
		return nil
	}
	return c.session.Close()
}

// ListTools returns MCP tools converted to provider tools.
func (c *Client) ListTools(ctx context.Context) ([]provider.Tool, error) {
	res, err := c.session.ListTools(ctx, &mcp.ListToolsParams{})
	if err != nil {
		return nil, err
	}

	c.toolSchemas = make(map[string]map[string]string, len(res.Tools))
	tools := make([]provider.Tool, 0, len(res.Tools))
	for _, tool := range res.Tools {
		pt := convertTool(tool)
		tools = append(tools, pt)

		paramTypes := make(map[string]string, len(pt.Parameters))
		for name, param := range pt.Parameters {
			paramTypes[name] = param.Type
		}
		c.toolSchemas[tool.Name] = paramTypes
	}
	return tools, nil
}

// CallTool calls an MCP tool and converts the response into provider format.
func (c *Client) CallTool(ctx context.Context, call provider.ToolCall) (provider.ToolResult, error) {
	args := make(map[string]any, len(call.Arguments))
	schema := c.toolSchemas[call.Name] // nil-safe: index on nil map returns ""
	for key, value := range call.Arguments {
		args[key] = coerceArg(value, schema[key])
	}

	res, err := c.session.CallTool(ctx, &mcp.CallToolParams{Name: call.Name, Arguments: args})
	if err != nil {
		return provider.ToolResult{}, err
	}

	textParts := make([]string, 0, len(res.Content))
	for _, content := range res.Content {
		text, ok := content.(*mcp.TextContent)
		if !ok {
			continue
		}
		textParts = append(textParts, text.Text)
	}

	if len(textParts) == 0 {
		return provider.ToolResult{CallID: call.ID, IsError: true, Content: "MCP tool returned no text content"}, nil
	}

	return provider.ToolResult{CallID: call.ID, IsError: res.IsError, Content: strings.Join(textParts, "\n")}, nil
}

// coerceArg converts a string argument value to the type declared in the schema.
// If conversion fails the original string is returned.
func coerceArg(value, typeName string) any {
	switch typeName {
	case "integer":
		if v, err := strconv.ParseInt(value, 10, 64); err == nil {
			return v
		}
	case "number":
		if v, err := strconv.ParseFloat(value, 64); err == nil {
			return v
		}
	case "boolean":
		if v, err := strconv.ParseBool(value); err == nil {
			return v
		}
	}
	return value
}

func convertTool(tool *mcp.Tool) provider.Tool {
	out := provider.Tool{
		Name:        tool.Name,
		Description: tool.Description,
		Parameters:  map[string]provider.ToolParameter{},
	}

	schema, ok := tool.InputSchema.(map[string]any)
	if !ok {
		return out
	}

	required := map[string]bool{}
	if reqList, ok := schema["required"].([]any); ok {
		for _, item := range reqList {
			if name, ok := item.(string); ok {
				required[name] = true
			}
		}
	} else if reqList, ok := schema["required"].([]string); ok {
		for _, name := range reqList {
			required[name] = true
		}
	}

	properties, ok := schema["properties"].(map[string]any)
	if !ok {
		return out
	}

	for name, raw := range properties {
		param := provider.ToolParameter{Type: "string", Required: required[name]}
		property, ok := raw.(map[string]any)
		if !ok {
			param.Description = "Type unknown"
			out.Parameters[name] = param
			continue
		}

		desc, _ := property["description"].(string)
		if typeName, ok := property["type"].(string); ok {
			switch typeName {
			case "string", "integer", "number", "boolean":
				param.Type = typeName
				param.Description = desc
			default:
				param.Description = prependTypeDescription(typeName, desc)
			}
		} else {
			param.Description = prependTypeDescription("unknown", desc)
		}

		out.Parameters[name] = param
	}

	return out
}

func prependTypeDescription(typeName, desc string) string {
	if desc == "" {
		return fmt.Sprintf("Type %s", typeName)
	}
	return fmt.Sprintf("Type %s: %s", typeName, desc)
}

type headerRoundTripper struct {
	base    http.RoundTripper
	headers map[string]string
}

func (h *headerRoundTripper) RoundTrip(req *http.Request) (*http.Response, error) {
	clone := req.Clone(req.Context())
	for key, value := range h.headers {
		clone.Header.Set(key, value)
	}

	base := h.base
	if base == nil {
		base = http.DefaultTransport
	}
	return base.RoundTrip(clone)
}
