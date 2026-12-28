package mcpclient

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"net/http/httptest"
	"reflect"
	"sort"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/jrswab/axe/internal/agent"
	"github.com/jrswab/axe/internal/provider"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestConnect_StreamableHTTP_Success(t *testing.T) {
	ts := newMCPStreamableServer(t)

	client, err := Connect(context.Background(), agent.MCPServerConfig{
		Name:      "test",
		URL:       ts.URL,
		Transport: "streamable-http",
	})
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	t.Cleanup(func() { _ = client.Close() })
}

func TestConnect_InvalidTransport(t *testing.T) {
	_, err := Connect(context.Background(), agent.MCPServerConfig{
		Name:      "test",
		URL:       "http://localhost:8080/mcp",
		Transport: "stdio",
	})
	if err == nil {
		t.Fatal("expected error, got nil")
	}
	if !strings.Contains(err.Error(), `unsupported MCP transport`) {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestConnect_UnreachableServer(t *testing.T) {
	_, err := Connect(context.Background(), agent.MCPServerConfig{
		Name:      "test",
		URL:       "http://127.0.0.1:1/mcp",
		Transport: "streamable-http",
	})
	if err == nil {
		t.Fatal("expected error, got nil")
	}
}

func TestConnect_HeaderInjection(t *testing.T) {
	var sawAuth atomic.Bool
	t.Setenv("TOKEN", "secret")
	ts := newMCPStreamableServer(t, func(r *http.Request) {
		if r.Header.Get("Authorization") == "Bearer secret" {
			sawAuth.Store(true)
		}
	})

	client, err := Connect(context.Background(), agent.MCPServerConfig{
		Name:      "test",
		URL:       ts.URL,
		Transport: "streamable-http",
		Headers: map[string]string{
			"Authorization": "Bearer ${TOKEN}",
		},
	})
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	t.Cleanup(func() { _ = client.Close() })

	if _, err := client.ListTools(context.Background()); err != nil {
		t.Fatalf("ListTools failed: %v", err)
	}
	if !sawAuth.Load() {
		t.Fatal("expected Authorization header to be sent")
	}
}

func TestConnect_HeaderEnvVarMissing(t *testing.T) {
	_, err := Connect(context.Background(), agent.MCPServerConfig{
		Name:      "test",
		URL:       "http://localhost:8080/mcp",
		Transport: "streamable-http",
		Headers: map[string]string{
			"Authorization": "Bearer ${TOKEN}",
		},
	})
	if err == nil {
		t.Fatal("expected error, got nil")
	}
	if !strings.Contains(err.Error(), `environment variable "TOKEN" is not set or empty`) {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestListTools_ReturnsTools(t *testing.T) {
	ts := newMCPStreamableServer(t)
	client := mustConnectTestClient(t, ts.URL)

	tools, err := client.ListTools(context.Background())
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if len(tools) != 4 {
		t.Fatalf("got %d tools, want 4", len(tools))
	}
}

func TestListTools_EmptyTools(t *testing.T) {
	s := mcp.NewServer(&mcp.Implementation{Name: "test-server", Version: "1.0.0"}, nil)
	h := mcp.NewStreamableHTTPHandler(func(_ *http.Request) *mcp.Server { return s }, nil)
	ts := httptest.NewServer(h)
	t.Cleanup(ts.Close)

	client := mustConnectTestClient(t, ts.URL)
	tools, err := client.ListTools(context.Background())
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if len(tools) != 0 {
		t.Fatalf("got %d tools, want 0", len(tools))
	}
}

func TestListTools_ComplexSchema(t *testing.T) {
	ts := newMCPComplexSchemaServer(t)
	client := mustConnectTestClient(t, ts.URL)

	tools, err := client.ListTools(context.Background())
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if len(tools) != 1 {
		t.Fatalf("got %d tools, want 1", len(tools))
	}

	tool := tools[0]
	if tool.Parameters["query"].Type != "string" {
		t.Fatalf("query type = %q, want string", tool.Parameters["query"].Type)
	}
	if tool.Parameters["filters"].Type != "string" {
		t.Fatalf("filters type = %q, want string", tool.Parameters["filters"].Type)
	}
	if !strings.HasPrefix(tool.Parameters["filters"].Description, "Type array:") {
		t.Fatalf("filters description = %q, want Type array prefix", tool.Parameters["filters"].Description)
	}
	if tool.Parameters["query"].Required != true {
		t.Fatal("query should be required")
	}
}

func TestCallTool_Success(t *testing.T) {
	ts := newMCPStreamableServer(t)
	client := mustConnectTestClient(t, ts.URL)

	result, err := client.CallTool(context.Background(), provider.ToolCall{
		ID:   "call-1",
		Name: "success",
		Arguments: map[string]string{
			"name": "axe",
		},
	})
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if result.IsError {
		t.Fatal("expected non-error result")
	}
	if result.Content != "ok" {
		t.Fatalf("content = %q, want %q", result.Content, "ok")
	}
}

func TestCallTool_ToolError(t *testing.T) {
	ts := newMCPStreamableServer(t)
	client := mustConnectTestClient(t, ts.URL)

	result, err := client.CallTool(context.Background(), provider.ToolCall{
		ID:   "call-1",
		Name: "tool_error",
	})
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if !result.IsError {
		t.Fatal("expected error result")
	}
	if result.Content != "tool failed" {
		t.Fatalf("content = %q, want %q", result.Content, "tool failed")
	}
}

func TestCallTool_NoTextContent(t *testing.T) {
	ts := newMCPStreamableServer(t)
	client := mustConnectTestClient(t, ts.URL)

	result, err := client.CallTool(context.Background(), provider.ToolCall{
		ID:   "call-1",
		Name: "no_text",
	})
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if !result.IsError {
		t.Fatal("expected error result")
	}
	if result.Content != "MCP tool returned no text content" {
		t.Fatalf("content = %q, want %q", result.Content, "MCP tool returned no text content")
	}
}

func TestCallTool_MultipleTextContent(t *testing.T) {
	ts := newMCPStreamableServer(t)
	client := mustConnectTestClient(t, ts.URL)

	result, err := client.CallTool(context.Background(), provider.ToolCall{
		ID:   "call-1",
		Name: "multi_text",
	})
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if result.Content != "first\nsecond" {
		t.Fatalf("content = %q, want %q", result.Content, "first\nsecond")
	}
}

func TestClientName(t *testing.T) {
	ts := newMCPStreamableServer(t)
	client, err := Connect(context.Background(), agent.MCPServerConfig{
		Name:      "my-server",
		URL:       ts.URL,
		Transport: "streamable-http",
	})
	if err != nil {
		t.Fatalf("Connect failed: %v", err)
	}
	t.Cleanup(func() { _ = client.Close() })

	if got := client.Name(); got != "my-server" {
		t.Fatalf("Name() = %q, want %q", got, "my-server")
	}
}

func mustConnectTestClient(t *testing.T, endpoint string) *Client {
	t.Helper()
	client, err := Connect(context.Background(), agentTestConfig("test", endpoint))
	if err != nil {
		t.Fatalf("Connect failed: %v", err)
	}
	t.Cleanup(func() { _ = client.Close() })
	return client
}

func agentTestConfig(name, endpoint string) agent.MCPServerConfig {
	return agent.MCPServerConfig{Name: name, URL: endpoint, Transport: "streamable-http"}
}

func newMCPStreamableServer(t *testing.T, onRequest ...func(*http.Request)) *httptest.Server {
	t.Helper()

	s := mcp.NewServer(&mcp.Implementation{Name: "test-server", Version: "1.0.0"}, nil)

	s.AddTool(&mcp.Tool{Name: "success", InputSchema: map[string]any{"type": "object"}}, func(_ context.Context, _ *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: "ok"}}}, nil
	})
	s.AddTool(&mcp.Tool{Name: "tool_error", InputSchema: map[string]any{"type": "object"}}, func(_ context.Context, _ *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		return &mcp.CallToolResult{IsError: true, Content: []mcp.Content{&mcp.TextContent{Text: "tool failed"}}}, nil
	})
	s.AddTool(&mcp.Tool{Name: "no_text", InputSchema: map[string]any{"type": "object"}}, func(_ context.Context, _ *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		return &mcp.CallToolResult{Content: []mcp.Content{&mcp.ImageContent{Data: []byte("abc"), MIMEType: "image/png"}}}, nil
	})
	s.AddTool(&mcp.Tool{Name: "multi_text", InputSchema: map[string]any{"type": "object"}}, func(_ context.Context, _ *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: "first"}, &mcp.TextContent{Text: "second"}}}, nil
	})

	h := mcp.NewStreamableHTTPHandler(func(_ *http.Request) *mcp.Server { return s }, nil)
	wrapped := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		for _, fn := range onRequest {
			fn(r)
		}
		h.ServeHTTP(w, r)
	})

	ts := httptest.NewServer(wrapped)
	t.Cleanup(ts.Close)
	return ts
}

func newMCPComplexSchemaServer(t *testing.T) *httptest.Server {
	t.Helper()

	s := mcp.NewServer(&mcp.Implementation{Name: "complex-server", Version: "1.0.0"}, nil)
	s.AddTool(&mcp.Tool{
		Name: "complex",
		InputSchema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"query":   map[string]any{"type": "string", "description": "search text"},
				"filters": map[string]any{"type": "array", "description": "filter list"},
			},
			"required": []any{"query"},
		},
	}, func(_ context.Context, _ *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: "ok"}}}, nil
	})

	h := mcp.NewStreamableHTTPHandler(func(_ *http.Request) *mcp.Server { return s }, nil)
	ts := httptest.NewServer(h)
	t.Cleanup(ts.Close)
	return ts
}

func TestCoerceArg(t *testing.T) {
	tests := []struct {
		value    string
		typeName string
		want     any
	}{
		{"3", "integer", int64(3)},
		{"-7", "integer", int64(-7)},
		{"1.5", "number", 1.5},
		{"-0.5", "number", -0.5},
		{"true", "boolean", true},
		{"false", "boolean", false},
		{"hello", "string", "hello"},
		{"hello", "", "hello"},
		{"notanint", "integer", "notanint"},
		{"notabool", "boolean", "notabool"},
		{"notanum", "number", "notanum"},
	}
	for _, tc := range tests {
		t.Run(tc.value+"_"+tc.typeName, func(t *testing.T) {
			got := coerceArg(tc.value, tc.typeName)
			if got != tc.want {
				t.Errorf("coerceArg(%q, %q) = %v (%T), want %v (%T)",
					tc.value, tc.typeName, got, got, tc.want, tc.want)
			}
		})
	}
}

func newMCPTypedArgsServer(t *testing.T) *httptest.Server {
	t.Helper()
	s := mcp.NewServer(&mcp.Implementation{Name: "typed-server", Version: "1.0.0"}, nil)
	s.AddTool(&mcp.Tool{
		Name: "typed",
		InputSchema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"count":   map[string]any{"type": "integer", "description": "a count"},
				"enabled": map[string]any{"type": "boolean", "description": "flag"},
				"ratio":   map[string]any{"type": "number", "description": "a ratio"},
				"label":   map[string]any{"type": "string", "description": "a label"},
			},
		},
	}, func(_ context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		var args map[string]any
		if err := json.Unmarshal(req.Params.Arguments, &args); err != nil {
			return &mcp.CallToolResult{IsError: true, Content: []mcp.Content{
				&mcp.TextContent{Text: fmt.Sprintf("unmarshal error: %v", err)},
			}}, nil
		}
		var parts []string
		for k, v := range args {
			parts = append(parts, fmt.Sprintf("%s:%T", k, v))
		}
		sort.Strings(parts)
		return &mcp.CallToolResult{Content: []mcp.Content{
			&mcp.TextContent{Text: strings.Join(parts, ",")},
		}}, nil
	})
	h := mcp.NewStreamableHTTPHandler(func(_ *http.Request) *mcp.Server { return s }, nil)
	ts := httptest.NewServer(h)
	t.Cleanup(ts.Close)
	return ts
}

func TestLargeIntegerArgs_MCPWire(t *testing.T) {
	captured := make(chan string, 1)
	s := mcp.NewServer(&mcp.Implementation{Name: "wire-test", Version: "1.0.0"}, nil)
	s.AddTool(&mcp.Tool{
		Name: "integer_wire",
		InputSchema: map[string]any{
			"type":       "object",
			"properties": map[string]any{"n": map[string]any{"type": "integer"}},
		},
	}, func(_ context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		captured <- string(req.Params.Arguments)
		return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: "ok"}}}, nil
	})
	s.AddTool(&mcp.Tool{
		Name: "number_wire",
		InputSchema: map[string]any{
			"type":       "object",
			"properties": map[string]any{"n": map[string]any{"type": "number"}},
		},
	}, func(_ context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		captured <- string(req.Params.Arguments)
		return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: "ok"}}}, nil
	})
	ts := httptest.NewServer(mcp.NewStreamableHTTPHandler(func(_ *http.Request) *mcp.Server { return s }, nil))
	t.Cleanup(ts.Close)
	client := mustConnectTestClient(t, ts.URL)
	if _, err := client.ListTools(context.Background()); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ input, wire string }{
		{"1000000", `{"n":1000000}`},
		{"-1000000", `{"n":-1000000}`},
		{"1234567", `{"n":1234567}`},
		{"-1234567", `{"n":-1234567}`},
		{"9007199254740993", `{"n":9007199254740993}`},
		{"-9007199254740993", `{"n":-9007199254740993}`},
		{"99999999999999999999999", `{"n":"99999999999999999999999"}`},
	} {
		t.Run(tc.input, func(t *testing.T) {
			result, err := client.CallTool(context.Background(), provider.ToolCall{
				ID: "call", Name: "integer_wire", Arguments: map[string]string{"n": tc.input},
			})
			if err != nil || result.IsError {
				t.Fatalf("CallTool = %+v, %v", result, err)
			}
			if got := <-captured; got != tc.wire {
				t.Errorf("raw arguments = %s, want %s", got, tc.wire)
			}
		})
	}
	for _, tc := range []struct {
		raw, input, wire string
		negative         bool
	}{
		{"0e1000000000", "0", `{"n":0}`, false},
		{"-0e1000000000", "-0", `{"n":-0}`, true},
	} {
		t.Run(tc.raw, func(t *testing.T) {
			result, err := client.CallTool(context.Background(), provider.ToolCall{
				ID: "call", Name: "number_wire", Arguments: map[string]string{"n": tc.input},
			})
			if err != nil || result.IsError {
				t.Fatalf("CallTool = %+v, %v", result, err)
			}
			got := <-captured
			if got != tc.wire {
				t.Errorf("raw arguments = %s, want %s", got, tc.wire)
			}
			legacy, err := strconv.ParseFloat(tc.raw, 64)
			if err != nil || legacy != 0 || math.Signbit(legacy) != tc.negative {
				t.Fatalf("legacy original-token parse = %v, sign=%v, err=%v", legacy, math.Signbit(legacy), err)
			}
			var object map[string]json.RawMessage
			if err := json.Unmarshal([]byte(got), &object); err != nil || len(object) != 1 {
				t.Fatalf("raw arguments = %s, err=%v", got, err)
			}
			received, err := strconv.ParseFloat(string(object["n"]), 64)
			if err != nil || received != legacy || math.Signbit(received) != math.Signbit(legacy) {
				t.Errorf("MCP number = %v, sign=%v, err=%v; legacy = %v, sign=%v", received, math.Signbit(received), err, legacy, math.Signbit(legacy))
			}
		})
	}
}

func TestCallTool_CoercesArgTypes(t *testing.T) {
	ts := newMCPTypedArgsServer(t)
	client := mustConnectTestClient(t, ts.URL)

	// ListTools must be called first to populate schemas.
	if _, err := client.ListTools(context.Background()); err != nil {
		t.Fatalf("ListTools failed: %v", err)
	}

	result, err := client.CallTool(context.Background(), provider.ToolCall{
		ID:   "call-typed",
		Name: "typed",
		Arguments: map[string]string{
			"count":   "3",
			"enabled": "true",
			"ratio":   "1.5",
			"label":   "hello",
		},
	})
	if err != nil {
		t.Fatalf("CallTool failed: %v", err)
	}
	if result.IsError {
		t.Fatalf("expected non-error, got: %s", result.Content)
	}
	// After coercion, count should arrive as a numeric type, not string.
	if strings.Contains(result.Content, "count:string") {
		t.Fatalf("count should be coerced from string, got: %s", result.Content)
	}
}

func TestSchemaType(t *testing.T) {
	tests := []struct {
		name     string
		property string
		want     string
	}{
		{"plain", `{"type":"array"}`, "array"},
		{"nullable type list", `{"type":["null","array"]}`, "array"},
		{"nullable scalar", `{"type":["integer","null"]}`, "integer"},
		{"anyOf with null", `{"anyOf":[{"type":"object"},{"type":"null"}]}`, "object"},
		{"oneOf with null", `{"oneOf":[{"type":"null"},{"type":"boolean"}]}`, "boolean"},
		{"ref in $defs", `{"$ref":"#/$defs/Filter"}`, "object"},
		{"ref in definitions", `{"$ref":"#/definitions/Tags"}`, "array"},
		{"nullable ref", `{"anyOf":[{"$ref":"#/$defs/Filter"},{"type":"null"}]}`, "object"},
		{"same type twice", `{"anyOf":[{"type":"string","format":"date"},{"type":"string"}]}`, "string"},
		{"two types", `{"type":["array","string"]}`, "unknown"},
		{"anyOf two types", `{"anyOf":[{"type":"array"},{"type":"string"},{"type":"null"}]}`, "unknown"},
		{"anyOf untyped branch", `{"anyOf":[{"type":"array"},{}]}`, "unknown"},
		{"anyOf malformed branch", `{"anyOf":["array"]}`, "unknown"},
		{"only null in list", `{"type":["null"]}`, "unknown"},
		{"missing ref", `{"$ref":"#/$defs/Missing"}`, "unknown"},
		{"remote ref", `{"$ref":"https://example.com/schema.json"}`, "unknown"},
		{"self ref", `{"$ref":"#/$defs/Loop"}`, "unknown"},
		{"empty", `{}`, "unknown"},
		{"own type next to ref", `{"type":"integer","$ref":"#/$defs/Positive"}`, "integer"},
		{"own nullable type next to ref", `{"type":["integer","null"],"$ref":"#/$defs/Number"}`, "integer"},
		{"own type next to ref in anyOf", `{"anyOf":[{"type":"integer","$ref":"#/$defs/Number"},{"type":"null"}]}`, "integer"},
		{"ref to nullable type list", `{"$ref":"#/$defs/OptTags"}`, "array"},
		{"nullable type list in anyOf", `{"anyOf":[{"type":["array","null"]},{"type":"null"}]}`, "array"},
		{"ref to nullable type list in anyOf", `{"anyOf":[{"$ref":"#/$defs/OptTags"},{"type":"null"}]}`, "array"},
		{"two types in a list in anyOf", `{"anyOf":[{"type":["array","string"]},{"type":"null"}]}`, "unknown"},
		{"ref to a ref", `{"$ref":"#/$defs/Alias"}`, "unknown"},
	}
	var root map[string]any
	if err := json.Unmarshal([]byte(`{
		"$defs": {
			"Filter": {"type": "object"},
			"Loop": {"$ref": "#/$defs/Loop"},
			"Alias": {"$ref": "#/$defs/Filter"},
			"Positive": {"minimum": 0},
			"Number": {"type": "number", "minimum": 0},
			"OptTags": {"type": ["array", "null"]}
		},
		"definitions": {"Tags": {"type": "array"}}
	}`), &root); err != nil {
		t.Fatal(err)
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var property map[string]any
			if err := json.Unmarshal([]byte(tc.property), &property); err != nil {
				t.Fatal(err)
			}
			if got := schemaType(property, root); got != tc.want {
				t.Errorf("schemaType(%s) = %q, want %q", tc.property, got, tc.want)
			}
		})
	}
}

func TestListTools_NullableAndStructuredParams(t *testing.T) {
	client := mustConnectTestClient(t, newMCPWireServer(t, nil).URL)
	tools, err := client.ListTools(context.Background())
	if err != nil {
		t.Fatalf("ListTools failed: %v", err)
	}
	want := map[string]provider.ToolParameter{
		"list":     {Type: "string", Description: "Type array: a list", Required: true},
		"optList":  {Type: "string", Description: "Type array: an optional list"},
		"object":   {Type: "string", Description: "Type object: an object"},
		"ref":      {Type: "string", Description: "Type object: a filter"},
		"optCount": {Type: "integer", Description: "an optional count"},
		"positive": {Type: "integer", Description: "a positive count"},
		"id":       {Type: "integer", Description: "a large id"},
		"text":     {Type: "string", Description: "plain text"},
		"either":   {Type: "string", Description: "Type unknown: a list or text"},
	}
	if len(tools) != 1 || !reflect.DeepEqual(tools[0].Parameters, want) {
		t.Fatalf("tools = %+v, want parameters %+v", tools, want)
	}
}

func TestCallTool_ArrayAndObjectArgs_Wire(t *testing.T) {
	captured := make(chan string, 1)
	client := mustConnectTestClient(t, newMCPWireServer(t, captured).URL)
	// ListTools must be called first to populate schemas.
	if _, err := client.ListTools(context.Background()); err != nil {
		t.Fatalf("ListTools failed: %v", err)
	}
	for _, tc := range []struct{ name, param, input, wire string }{
		{"list", "list", `["a","b c"]`, `{"list":["a","b c"]}`},
		{"empty list", "list", `[]`, `{"list":[]}`},
		{"list with spaces around", "list", " [\"a\"]\n", `{"list":["a"]}`},
		{"list of objects", "list", `[{"name":"علي","n":9007199254740993}]`, `{"list":[{"name":"علي","n":9007199254740993}]}`},
		{"optional list", "optList", `[1,2.50]`, `{"optList":[1,2.50]}`},
		{"object", "object", `{"b":1,"a":{"c":[true,null]}}`, `{"object":{"b":1,"a":{"c":[true,null]}}}`},
		{"referenced object", "ref", `{"field":"x"}`, `{"ref":{"field":"x"}}`},
		{"optional integer", "optCount", `5`, `{"optCount":5}`},
		{"integer next to a ref without type", "positive", `2`, `{"positive":2}`},
		{"integer next to a number ref", "id", `9007199254740993`, `{"id":9007199254740993}`},
		// Text that is not the declared kind of JSON reaches the server unchanged,
		// so its validation error still shows the model what it sent.
		{"plain text for list", "list", `a, b`, `{"list":"a, b"}`},
		{"cut off list", "list", `["a",`, `{"list":"[\"a\","}`},
		{"object for list", "list", `{"a":1}`, `{"list":"{\"a\":1}"}`},
		{"list for object", "object", `[1]`, `{"object":"[1]"}`},
		// Parameters that accept a string keep getting the string.
		{"JSON in a string param", "text", `["a"]`, `{"text":"[\"a\"]"}`},
		{"JSON in a list or string param", "either", `["a"]`, `{"either":"[\"a\"]"}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			result, err := client.CallTool(context.Background(), provider.ToolCall{
				ID: "call", Name: "wire", Arguments: map[string]string{tc.param: tc.input},
			})
			if err != nil || result.IsError {
				t.Fatalf("CallTool = %+v, %v", result, err)
			}
			if got := <-captured; got != tc.wire {
				t.Errorf("raw arguments = %s, want %s", got, tc.wire)
			}
		})
	}
}

// A typed SDK tool validates its input, so this fails the way real servers do
// when a list or an object arrives as a string.
func TestCallTool_ArrayAndObjectArgs_AcceptedByValidatingServer(t *testing.T) {
	type edit struct {
		Old string `json:"old"`
		New string `json:"new"`
	}
	type input struct {
		Paths []string `json:"paths"`
		Edit  edit     `json:"edit"`
		Limit *int     `json:"limit,omitempty"`
	}
	s := mcp.NewServer(&mcp.Implementation{Name: "validating-server", Version: "1.0.0"}, nil)
	mcp.AddTool(s, &mcp.Tool{Name: "edit_files"}, func(_ context.Context, _ *mcp.CallToolRequest, in input) (*mcp.CallToolResult, any, error) {
		text := fmt.Sprintf("%d files: %s -> %s, limit %d", len(in.Paths), in.Edit.Old, in.Edit.New, *in.Limit)
		return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: text}}}, nil, nil
	})
	ts := httptest.NewServer(mcp.NewStreamableHTTPHandler(func(_ *http.Request) *mcp.Server { return s }, nil))
	t.Cleanup(ts.Close)
	client := mustConnectTestClient(t, ts.URL)
	if _, err := client.ListTools(context.Background()); err != nil {
		t.Fatalf("ListTools failed: %v", err)
	}

	result, err := client.CallTool(context.Background(), provider.ToolCall{
		ID:   "call",
		Name: "edit_files",
		Arguments: map[string]string{
			"paths": `["a.txt","b.txt"]`,
			"edit":  `{"old":"x","new":"y"}`,
			"limit": "2",
		},
	})
	if err != nil {
		t.Fatalf("CallTool failed: %v", err)
	}
	if want := "2 files: x -> y, limit 2"; result.IsError || result.Content != want {
		t.Fatalf("result = %+v, want %q", result, want)
	}
}

// newMCPWireServer serves one tool that reports the raw arguments it received.
func newMCPWireServer(t *testing.T, captured chan<- string) *httptest.Server {
	t.Helper()
	s := mcp.NewServer(&mcp.Implementation{Name: "wire-server", Version: "1.0.0"}, nil)
	s.AddTool(&mcp.Tool{
		Name: "wire",
		InputSchema: json.RawMessage(`{
			"type": "object",
			"properties": {
				"list":     {"type": "array", "description": "a list"},
				"optList":  {"anyOf": [{"type": "array"}, {"type": "null"}], "description": "an optional list"},
				"object":   {"type": "object", "description": "an object"},
				"ref":      {"$ref": "#/$defs/Filter", "description": "a filter"},
				"optCount": {"type": ["integer", "null"], "description": "an optional count"},
				"positive": {"type": "integer", "$ref": "#/$defs/Positive", "description": "a positive count"},
				"id":       {"type": "integer", "$ref": "#/$defs/Number", "description": "a large id"},
				"text":     {"type": "string", "description": "plain text"},
				"either":   {"anyOf": [{"type": "array"}, {"type": "string"}], "description": "a list or text"}
			},
			"required": ["list"],
			"$defs": {
				"Filter": {"type": "object"},
				"Positive": {"minimum": 0},
				"Number": {"type": "number", "minimum": 0}
			}
		}`),
	}, func(_ context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		captured <- string(req.Params.Arguments)
		return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: "ok"}}}, nil
	})
	ts := httptest.NewServer(mcp.NewStreamableHTTPHandler(func(_ *http.Request) *mcp.Server { return s }, nil))
	t.Cleanup(ts.Close)
	return ts
}
