package mcpclient

import (
	"context"
	"errors"
	"testing"

	"github.com/jrswab/axe/internal/agent"
)

func TestConnect_UnsupportedTransportErrorType(t *testing.T) {
	_, err := Connect(context.Background(), agent.MCPServerConfig{Name: "s", URL: "http://127.0.0.1", Transport: "bogus"})
	if err == nil {
		t.Fatal("Connect() error = nil, want unsupported transport error")
	}
	var transportErr *UnsupportedTransportError
	if !errors.As(err, &transportErr) {
		t.Fatalf("errors.As(%T, *UnsupportedTransportError) = false, want true", err)
	}
	if transportErr.Transport != "bogus" {
		t.Errorf("Transport = %q, want %q", transportErr.Transport, "bogus")
	}
	if got, want := err.Error(), `unsupported MCP transport "bogus"`; got != want {
		t.Errorf("Error() = %q, want %q", got, want)
	}
}
