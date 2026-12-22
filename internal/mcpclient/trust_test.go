package mcpclient

import (
	"context"
	"errors"
	"net"
	"strings"
	"sync"
	"testing"

	"github.com/jrswab/axe/internal/agent"
)

type sequenceResolver struct {
	mu    sync.Mutex
	calls int
	ips   []net.IP
}

func (r *sequenceResolver) LookupIPAddr(_ context.Context, _ string) ([]net.IPAddr, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	idx := r.calls
	r.calls++
	if idx >= len(r.ips) {
		idx = len(r.ips) - 1
	}
	return []net.IPAddr{{IP: r.ips[idx]}}, nil
}

func TestConnectWithOptions_PublicHostsOnlyRejectsAtConnectTime(t *testing.T) {
	resolver := &sequenceResolver{ips: []net.IP{net.ParseIP("127.0.0.1")}}
	_, err := ConnectWithOptions(context.Background(), agent.MCPServerConfig{
		Name:      "local",
		URL:       "http://private.example/mcp",
		Transport: "streamable-http",
	}, ConnectOptions{PublicHostsOnly: true, Resolver: resolver, Field: "mcp_servers[0].url"})
	if err == nil {
		t.Fatal("expected host rejection, got nil")
	}
	if !errors.Is(err, ErrBlockedHost) {
		t.Errorf("error = %v, want ErrBlockedHost", err)
	}
	for _, want := range []string{"mcp_servers[0].url", "--trust-project-agents", "not public"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error = %q, want %q", err.Error(), want)
		}
	}
	if resolver.calls != 1 {
		t.Errorf("resolver calls = %d, want 1 connect-time lookup", resolver.calls)
	}
}

func TestConnectWithOptions_PublicHostsOnlyRejectsAtDialTime(t *testing.T) {
	// First lookup (connect-time check) is public; every dial-time lookup
	// returns a private address, simulating DNS rebinding.
	resolver := &sequenceResolver{ips: []net.IP{net.ParseIP("8.8.8.8"), net.ParseIP("127.0.0.1")}}
	_, err := ConnectWithOptions(context.Background(), agent.MCPServerConfig{
		Name:      "rebind",
		URL:       "http://rebind.example/mcp",
		Transport: "streamable-http",
	}, ConnectOptions{PublicHostsOnly: true, Resolver: resolver, Field: "mcp_servers[0].url"})
	if err == nil {
		t.Fatal("expected dial-time host rejection, got nil")
	}
	if !strings.Contains(err.Error(), ErrBlockedHost.Error()) {
		t.Errorf("error = %v, want %q", err, ErrBlockedHost.Error())
	}
	for _, want := range []string{"mcp_servers[0].url", "--trust-project-agents", "not public"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error = %q, want %q", err.Error(), want)
		}
	}
	if resolver.calls < 2 {
		t.Errorf("resolver calls = %d, want connect-time plus dial-time lookup", resolver.calls)
	}
}
