package mcpclient

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync/atomic"

	"github.com/jrswab/axe/internal/agent"
	"github.com/jrswab/axe/internal/envinterp"
	"github.com/jrswab/axe/internal/hostcheck"
	"github.com/jrswab/axe/internal/projecttrust"
	"github.com/jrswab/axe/internal/provider"
	"github.com/jrswab/axe/internal/textutil"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// @anchor:tool-io:body-cap Fixed, default-on caps for MCP tool I/O: results
// are capped at 100 KB model-visible (matching the built-in tool output caps,
// shared via internal/textutil so the constant and marker cannot drift) and
// every MCP HTTP response body read is capped at 10 MiB. There is
// deliberately no configuration surface for these limits.
//
// The body cap is per HTTP response body. For the "streamable-http"
// transport each request has its own body; for the "sse" transport the
// session's GET event stream is a single response body that lives as long as
// the session, so there the 10 MiB cap is a cumulative per-session budget on
// everything received over that stream, not per call.
const (
	maxMCPResultBytes = textutil.MaxModelVisibleBytes
	maxMCPBodyBytes   = 10 * 1024 * 1024
)

// Client wraps an MCP session for one configured server.
type Client struct {
	name        string
	session     *mcp.ClientSession
	closeFn     func() error
	transport   *headerRoundTripper
	toolSchemas map[string]map[string]string // tool name -> param name -> JSON Schema type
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

	parsedURL, parseErr := url.Parse(strings.TrimSpace(cfg.URL))
	if parseErr != nil {
		if opts.PublicHostsOnly {
			return nil, projecttrust.FieldError(opts.Field, fmt.Errorf("invalid URL: %w", parseErr))
		}
		return nil, fmt.Errorf("connect MCP server %q: invalid URL: %w", cfg.Name, parseErr)
	}

	transportBase := http.RoundTripper(http.DefaultTransport)
	if opts.PublicHostsOnly {
		resolver := opts.Resolver
		if resolver == nil {
			resolver = net.DefaultResolver
		}
		host := parsedURL.Hostname()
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

	rt := &headerRoundTripper{base: transportBase, headers: headers, configuredHost: hostKey(parsedURL)}
	httpClient := &http.Client{Transport: rt}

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

	return &Client{name: cfg.Name, session: session, transport: rt}, nil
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
		pt, paramTypes := convertTool(tool)
		tools = append(tools, pt)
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
		// Some transports (for example the streamable HTTP SSE reader) replace
		// a body read error with a generic "request terminated without
		// response". When the transport's body cap tripped, surface the
		// actionable cause instead.
		if c.transport != nil && !strings.Contains(err.Error(), errMCPBodyTooLarge.Error()) {
			if limited := c.transport.limitedBody.Swap(nil); limited != nil && limited.Load() {
				return provider.ToolResult{}, fmt.Errorf("%w: %v", errMCPBodyTooLarge, err)
			}
		}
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

	result := strings.Join(textParts, "\n")
	if len(result) > maxMCPResultBytes {
		result = textutil.TruncateModelOutput(result)
	}

	return provider.ToolResult{CallID: call.ID, IsError: res.IsError, Content: result}, nil
}

// coerceArg converts a string argument value to the type declared in the schema.
// Arrays and objects are declared to the model as strings, so their value is
// expected to be JSON text. It is forwarded as raw JSON rather than decoded, so
// large integers inside it stay exact.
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
	case "array", "object":
		opening := "["
		if typeName == "object" {
			opening = "{"
		}
		if text := strings.TrimSpace(value); strings.HasPrefix(text, opening) && json.Valid([]byte(text)) {
			return json.RawMessage(text)
		}
	}
	return value
}

// convertTool converts an MCP tool to a provider tool. The returned map holds
// the JSON Schema type of each parameter, which CallTool needs because
// provider.ToolParameter declares arrays and objects as strings.
func convertTool(tool *mcp.Tool) (provider.Tool, map[string]string) {
	out := provider.Tool{
		Name:        tool.Name,
		Description: tool.Description,
		Parameters:  map[string]provider.ToolParameter{},
	}
	paramTypes := map[string]string{}

	schema, ok := tool.InputSchema.(map[string]any)
	if !ok {
		return out, paramTypes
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
		return out, paramTypes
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
		typeName := schemaType(property, schema)
		switch typeName {
		case "string", "integer", "number", "boolean":
			param.Type = typeName
			param.Description = desc
		default:
			param.Description = prependTypeDescription(typeName, desc)
		}

		paramTypes[name] = typeName
		out.Parameters[name] = param
	}

	return out, paramTypes
}

// schemaType returns the single JSON Schema type a property accepts besides
// null. It covers the forms MCP servers use for optional and structured
// parameters: "type": ["array", "null"], anyOf/oneOf with a null branch, and a
// $ref into the tool schema's own definitions. Anything else, such as a union
// of two types, is "unknown".
func schemaType(property, root map[string]any) string {
	property = resolveRef(property, root)

	var types []any
	switch declared := property["type"].(type) {
	case string:
		return declared
	case []any:
		types = declared
	default:
		branches, ok := property["anyOf"].([]any)
		if !ok {
			branches, _ = property["oneOf"].([]any)
		}
		for _, raw := range branches {
			branch, _ := raw.(map[string]any)
			declared := resolveRef(branch, root)["type"]
			if list, ok := declared.([]any); ok {
				types = append(types, list...)
			} else {
				types = append(types, declared)
			}
		}
	}

	found := ""
	for _, raw := range types {
		typeName, ok := raw.(string)
		if !ok || (found != "" && typeName != "null" && typeName != found) {
			return "unknown"
		}
		if typeName != "null" {
			found = typeName
		}
	}
	if found == "" {
		return "unknown"
	}
	return found
}

// resolveRef follows one local reference ("#/$defs/Name" or
// "#/definitions/Name"). A property that declares its own type next to the
// reference keeps it. It never chases a chain, so a schema that refers to
// itself cannot loop.
func resolveRef(property, root map[string]any) map[string]any {
	if _, ok := property["type"]; ok {
		return property
	}
	ref, _ := property["$ref"].(string)
	for _, section := range []string{"$defs", "definitions"} {
		name, ok := strings.CutPrefix(ref, "#/"+section+"/")
		if !ok {
			continue
		}
		definitions, _ := root[section].(map[string]any)
		if target, ok := definitions[name].(map[string]any); ok {
			return target
		}
	}
	return property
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
	// @anchor:config-trust:redirect-headers Configured MCP headers are never
	// forwarded on a cross-host redirect. configuredHost is the host key (see
	// hostKey) of the configured server URL; configured headers are applied
	// only to requests whose host key matches it and stripped from every
	// other request, because the HTTP client calls RoundTrip once per
	// redirect hop. Default-on for every config, trusted or not.
	configuredHost string
	// limitedBody holds the flag of the most recent response body whose read
	// hit maxMCPBodyBytes. The go-sdk streamable and SSE readers replace a
	// body read error with a generic "request terminated without response",
	// so the cause cannot travel with the error the session returns; the
	// flag lets CallTool surface the actionable cause instead. It is scoped
	// to the specific limited response rather than one client-wide bool, so
	// a concurrent call's error can neither consume nor adopt another
	// response's cause, and each limited response is reported at most once.
	// Best effort by necessity: with two bodies limited in flight, the
	// CAS publish only succeeds while the slot is empty, so the second
	// limited response is under-reported rather than misattributed.
	limitedBody atomic.Pointer[atomic.Bool]
}

// errMCPBodyTooLarge is returned when an MCP HTTP response body exceeds the
// 10 MiB read cap.
var errMCPBodyTooLarge = errors.New("MCP HTTP response body exceeds the 10 MiB limit")

// cappedBody reads at most max bytes from the wrapped body. When the limit is
// reached it peeks one more byte so a body that ends exactly at the cap still
// reports io.EOF, while a larger body fails with errMCPBodyTooLarge instead of
// buffering an arbitrarily large response in memory.
type cappedBody struct {
	rc        io.ReadCloser
	remaining int64
	// limited is this response's own flag; onLimit publishes it on the
	// transport when the cap trips (see headerRoundTripper.limitedBody).
	limited atomic.Bool
	onLimit *atomic.Pointer[atomic.Bool]
}

func (c *cappedBody) Read(p []byte) (int, error) {
	if c.remaining <= 0 {
		var one [1]byte
		n, err := c.rc.Read(one[:])
		if n > 0 || (err == nil) {
			if !c.limited.Swap(true) && c.onLimit != nil {
				c.onLimit.CompareAndSwap(nil, &c.limited)
			}
			return 0, errMCPBodyTooLarge
		}
		if errors.Is(err, io.EOF) {
			return 0, io.EOF
		}
		return 0, err
	}
	if int64(len(p)) > c.remaining {
		p = p[:c.remaining]
	}
	n, err := c.rc.Read(p)
	c.remaining -= int64(n)
	return n, err
}

func (c *cappedBody) Close() error { return c.rc.Close() }

// hostKey returns the host identity of a URL for configured-header policy:
// the lowercased hostname plus the effective port (an explicit port, or the
// scheme's default). Two URLs share a host key only when both the hostname
// and the effective port match, so a redirect to a different host or port is
// treated as cross-host and never receives configured headers. Hostnames
// are compared case-insensitively (RFC 3986 section 6.2.2.1), so a redirect
// that only differs in hostname casing keeps its configured host.
func hostKey(u *url.URL) string {
	port := u.Port()
	if port == "" {
		switch strings.ToLower(u.Scheme) {
		case "https":
			port = "443"
		case "http":
			port = "80"
		}
	}
	return net.JoinHostPort(strings.ToLower(u.Hostname()), port)
}

func (h *headerRoundTripper) RoundTrip(req *http.Request) (*http.Response, error) {
	clone := req.Clone(req.Context())
	if hostKey(req.URL) == h.configuredHost {
		for key, value := range h.headers {
			clone.Header.Set(key, value)
		}
	} else {
		// Cross-host redirect: configured headers (credentials) must never
		// reach the redirect target, including copies the HTTP client may
		// have carried over from the original request.
		for key := range h.headers {
			clone.Header.Del(key)
		}
	}

	base := h.base
	if base == nil {
		base = http.DefaultTransport
	}
	resp, err := base.RoundTrip(clone)
	if err != nil {
		return nil, err
	}
	resp.Body = &cappedBody{rc: resp.Body, remaining: maxMCPBodyBytes, onLimit: &h.limitedBody}
	return resp, nil
}
