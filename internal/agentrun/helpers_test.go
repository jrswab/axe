package agentrun

import (
	"bytes"
	"context"
	"io"
	"os"
	"path/filepath"
	"testing"

	"github.com/jrswab/axe/internal/provider"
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
