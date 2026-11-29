package agentrun

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"github.com/jrswab/axe/internal/provider"
	"github.com/jrswab/axe/internal/testutil"
)

// setupTestEnv creates a temporary XDG config directory with the given
// config.toml content and agent TOML content. It returns the temp directory
// and sets XDG_CONFIG_HOME appropriately.
func setupTestEnv(t *testing.T, configTOML, agentName, agentTOML string) string {
	t.Helper()
	tmpDir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", tmpDir)

	axeDir := filepath.Join(tmpDir, "axe")
	if err := os.MkdirAll(filepath.Join(axeDir, "agents"), 0755); err != nil {
		t.Fatalf("failed to create agents dir: %v", err)
	}
	if configTOML != "" {
		if err := os.WriteFile(filepath.Join(axeDir, "config.toml"), []byte(configTOML), 0644); err != nil {
			t.Fatalf("failed to write config.toml: %v", err)
		}
	}
	if err := os.WriteFile(filepath.Join(axeDir, "agents", agentName+".toml"), []byte(agentTOML), 0644); err != nil {
		t.Fatalf("failed to write agent toml: %v", err)
	}
	return tmpDir
}

func newMockStdoutStderr() (*bytes.Buffer, *bytes.Buffer) {
	return new(bytes.Buffer), new(bytes.Buffer)
}

type capturingProvider struct {
	requests []provider.Request
}

func (p *capturingProvider) Send(_ context.Context, req *provider.Request) (*provider.Response, error) {
	p.requests = append(p.requests, *req)
	return &provider.Response{Content: "Done", Model: req.Model, StopReason: "stop"}, nil
}

func (p *capturingProvider) SendStream(_ context.Context, req *provider.Request) (*provider.EventStream, error) {
	p.requests = append(p.requests, *req)
	return makeStream([]provider.StreamEvent{
		{Type: provider.StreamEventText, Text: "Done"},
		{Type: provider.StreamEventDone, StopReason: "stop"},
	}), nil
}

// nopCloser is a no-op io.Closer for test EventStreams.
type nopCloser struct{}

func (nopCloser) Close() error { return nil }

// makeStream creates an EventStream from a slice of events.
// After all events are consumed, it returns io.EOF.
func makeStream(events []provider.StreamEvent) *provider.EventStream {
	i := 0
	return provider.NewEventStream(nopCloser{}, func() (provider.StreamEvent, error) {
		if i >= len(events) {
			return provider.StreamEvent{}, io.EOF
		}
		ev := events[i]
		i++
		return ev, nil
	})
}

// realAnthropic builds the real Anthropic provider through Spec.Construct,
// for copies whose assertions read the HTTP mock's request bodies (D11).
func realAnthropic(r provider.Resolved) (provider.Provider, error) {
	var opts []provider.AnthropicOption
	if r.BaseURL != "" {
		opts = append(opts, provider.WithBaseURL(r.BaseURL))
	}
	return provider.NewAnthropic(r.APIKey, opts...)
}

// scriptedProvider is a Send-only fake that replays queued replies and
// records every request.
type scriptedProvider struct {
	mu       sync.Mutex
	replies  []any // *provider.Response or error
	requests []provider.Request
	sends    int
}

func newScriptedProvider(replies ...any) *scriptedProvider {
	return &scriptedProvider{replies: replies}
}

func (p *scriptedProvider) next(req *provider.Request) any {
	p.mu.Lock()
	defer p.mu.Unlock()
	cp := *req
	cp.Messages = append([]provider.Message(nil), req.Messages...)
	p.requests = append(p.requests, cp)
	if len(p.replies) == 0 {
		return errors.New("scriptedProvider: no reply queued")
	}
	r := p.replies[0]
	p.replies = p.replies[1:]
	return r
}

func (p *scriptedProvider) Send(_ context.Context, req *provider.Request) (*provider.Response, error) {
	p.mu.Lock()
	p.sends++
	p.mu.Unlock()
	switch r := p.next(req).(type) {
	case *provider.Response:
		cp := *r
		return &cp, nil
	case error:
		return nil, r
	default:
		return nil, fmt.Errorf("scriptedProvider: reply %T is not a Send reply", r)
	}
}

// RequestCount returns the number of recorded requests.
func (p *scriptedProvider) RequestCount() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return len(p.requests)
}

// Requests returns a copy of the recorded requests.
func (p *scriptedProvider) Requests() []provider.Request {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]provider.Request(nil), p.requests...)
}

// Sends returns how many times Send was called.
func (p *scriptedProvider) Sends() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.sends
}

// scriptedStreamProvider adds SendStream from queued event slices.
type scriptedStreamProvider struct {
	scriptedProvider
	streams int
}

func (p *scriptedStreamProvider) SendStream(_ context.Context, req *provider.Request) (*provider.EventStream, error) {
	p.mu.Lock()
	p.streams++
	p.mu.Unlock()
	switch r := p.next(req).(type) {
	case []provider.StreamEvent:
		return makeStream(r), nil
	case error:
		return nil, r
	default:
		return nil, fmt.Errorf("scriptedStreamProvider: reply %T is not a stream reply", r)
	}
}

// Streams returns how many times SendStream was called.
func (p *scriptedStreamProvider) Streams() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.streams
}

// constructing returns a Spec.Construct that hands back prov.
func constructing(prov provider.Provider) func(provider.Resolved) (provider.Provider, error) {
	return func(provider.Resolved) (provider.Provider, error) { return prov, nil }
}

// constructByName is a Spec.Construct that returns the fake registered for
// the resolved provider name.
func constructByName(fakes map[string]provider.Provider) func(provider.Resolved) (provider.Provider, error) {
	return func(r provider.Resolved) (provider.Provider, error) {
		return fakes[r.Name], nil
	}
}

// hookTestToolResult decodes the single tool result the second request
// carries back to the model.
func hookTestToolResult(t *testing.T, mock *testutil.MockLLMServer) provider.ToolResult {
	t.Helper()
	if got := mock.RequestCount(); got != 2 {
		t.Fatalf("RequestCount = %d, want 2", got)
	}
	var req struct {
		Messages []struct {
			Role    string          `json:"role"`
			Content json.RawMessage `json:"content"`
		} `json:"messages"`
	}
	if err := json.Unmarshal([]byte(mock.Requests[1].Body), &req); err != nil {
		t.Fatalf("decode second request: %v", err)
	}
	if len(req.Messages) == 0 {
		t.Fatal("second request has no messages")
	}
	msg := req.Messages[len(req.Messages)-1]
	if msg.Role != "user" {
		t.Fatalf("tool result message role = %q, want user", msg.Role)
	}
	var blocks []struct {
		Type    string `json:"type"`
		CallID  string `json:"tool_use_id"`
		Content string `json:"content"`
		IsError *bool  `json:"is_error"`
	}
	if err := json.Unmarshal(msg.Content, &blocks); err != nil {
		t.Fatalf("decode tool result blocks: %v", err)
	}
	if len(blocks) != 1 || blocks[0].Type != "tool_result" || blocks[0].IsError == nil {
		t.Fatalf("expected one tool_result with is_error, got %+v", blocks)
	}
	return provider.ToolResult{CallID: blocks[0].CallID, Content: blocks[0].Content, IsError: *blocks[0].IsError}
}

// helper: set up a temp XDG config dir with an agents/ subdirectory
func setupToolTestAgentsDir(t *testing.T) string {
	t.Helper()
	tmpDir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", tmpDir)
	agentsDir := filepath.Join(tmpDir, "axe", "agents")
	if err := os.MkdirAll(agentsDir, 0755); err != nil {
		t.Fatalf("failed to create agents dir: %v", err)
	}
	return agentsDir
}

func writeToolTestAgent(t *testing.T, agentsDir, name, content string) {
	t.Helper()
	path := filepath.Join(agentsDir, name+".toml")
	if err := os.WriteFile(path, []byte(content), 0644); err != nil {
		t.Fatalf("failed to write agent file: %v", err)
	}
}

// anthropicToolResults decodes every tool_result block of one Anthropic
// request body, keyed by call ID.
func anthropicToolResults(t *testing.T, body string) map[string]provider.ToolResult {
	t.Helper()
	var req struct {
		Messages []struct {
			Content json.RawMessage `json:"content"`
		} `json:"messages"`
	}
	if err := json.Unmarshal([]byte(body), &req); err != nil {
		t.Fatalf("decode request body: %v", err)
	}
	results := map[string]provider.ToolResult{}
	for _, m := range req.Messages {
		var blocks []struct {
			Type      string `json:"type"`
			ToolUseID string `json:"tool_use_id"`
			Content   string `json:"content"`
			IsError   bool   `json:"is_error"`
		}
		if json.Unmarshal(m.Content, &blocks) != nil {
			continue // plain string content
		}
		for _, b := range blocks {
			if b.Type == "tool_result" {
				results[b.ToolUseID] = provider.ToolResult{CallID: b.ToolUseID, Content: b.Content, IsError: b.IsError}
			}
		}
	}
	return results
}

// funcProvider is a Send-only fake that answers through fn and records every
// request. fn runs outside the lock, so concurrent callers may block in it.
type funcProvider struct {
	fn       func(*provider.Request) (*provider.Response, error)
	mu       sync.Mutex
	requests []provider.Request
}

func (p *funcProvider) Send(_ context.Context, req *provider.Request) (*provider.Response, error) {
	cp := *req
	cp.Messages = append([]provider.Message(nil), req.Messages...)
	p.mu.Lock()
	p.requests = append(p.requests, cp)
	p.mu.Unlock()
	return p.fn(&cp)
}

// Requests returns a copy of the recorded requests.
func (p *funcProvider) Requests() []provider.Request {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]provider.Request(nil), p.requests...)
}
