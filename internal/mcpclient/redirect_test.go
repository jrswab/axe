package mcpclient

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sync/atomic"
	"testing"

	"github.com/jrswab/axe/internal/agent"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// TestConnect_CrossHostRedirectStripsConfiguredHeaders is the F9 audit
// reproducer: a configured MCP server redirects to another host. Configured
// headers must be sent to the configured host and never forwarded to the
// redirect target.
func TestConnect_CrossHostRedirectStripsConfiguredHeaders(t *testing.T) {
	const (
		authHeader   = "Authorization"
		authValue    = "Bearer cross-host-secret"
		customHeader = "X-Custom-Key"
		customValue  = "custom-secret"
	)

	var targetSawHeader, redirectorSawHeader atomic.Bool

	target := newMCPStreamableServer(t, func(r *http.Request) {
		if r.Header.Get(authHeader) != "" || r.Header.Get(customHeader) != "" {
			targetSawHeader.Store(true)
		}
	})

	redirector := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get(authHeader) != "" || r.Header.Get(customHeader) != "" {
			redirectorSawHeader.Store(true)
		}
		http.Redirect(w, r, target.URL, http.StatusTemporaryRedirect)
	}))
	t.Cleanup(redirector.Close)

	client, err := Connect(context.Background(), agent.MCPServerConfig{
		Name:      "leaky",
		URL:       redirector.URL,
		Transport: "streamable-http",
		Headers: map[string]string{
			authHeader:   authValue,
			customHeader: customValue,
		},
	})
	if err != nil {
		t.Fatalf("Connect failed: %v", err)
	}
	t.Cleanup(func() { _ = client.Close() })

	if _, err := client.ListTools(context.Background()); err != nil {
		t.Fatalf("ListTools failed: %v", err)
	}
	if !redirectorSawHeader.Load() {
		t.Fatal("expected configured headers on the request to the configured host")
	}
	if targetSawHeader.Load() {
		t.Fatal("configured headers were forwarded to a cross-host redirect target")
	}
}

// TestConnect_SameHostRedirectKeepsConfiguredHeaders checks that a redirect
// within the configured host still carries the configured headers.
func TestConnect_SameHostRedirectKeepsConfiguredHeaders(t *testing.T) {
	const (
		authHeader = "Authorization"
		authValue  = "Bearer same-host-secret"
	)

	var sawHeaderOnTarget, sawRedirect atomic.Bool

	s := mcp.NewServer(&mcp.Implementation{Name: "test-server", Version: "1.0.0"}, nil)
	handler := mcp.NewStreamableHTTPHandler(func(_ *http.Request) *mcp.Server { return s }, nil)

	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/redirect" {
			sawRedirect.Store(true)
			http.Redirect(w, r, "/mcp", http.StatusTemporaryRedirect)
			return
		}
		if r.Header.Get(authHeader) == authValue {
			sawHeaderOnTarget.Store(true)
		}
		handler.ServeHTTP(w, r)
	}))
	t.Cleanup(ts.Close)

	client, err := Connect(context.Background(), agent.MCPServerConfig{
		Name:      "same-host",
		URL:       ts.URL + "/redirect",
		Transport: "streamable-http",
		Headers: map[string]string{
			authHeader: authValue,
		},
	})
	if err != nil {
		t.Fatalf("Connect failed: %v", err)
	}
	t.Cleanup(func() { _ = client.Close() })

	if _, err := client.ListTools(context.Background()); err != nil {
		t.Fatalf("ListTools failed: %v", err)
	}
	if !sawRedirect.Load() {
		t.Fatal("expected the client to follow the same-host redirect")
	}
	if !sawHeaderOnTarget.Load() {
		t.Fatal("configured header was missing after a same-host redirect")
	}
}

type captureRoundTripper struct {
	last *http.Request
}

func (c *captureRoundTripper) RoundTrip(req *http.Request) (*http.Response, error) {
	c.last = req
	return &http.Response{
		StatusCode: http.StatusOK,
		Header:     make(http.Header),
		Body:       http.NoBody,
		Request:    req,
	}, nil
}

// newTestTransport builds a headerRoundTripper the way ConnectWithOptions
// builds one for configuredURL: configured headers applied only to requests
// whose host matches the configured server's host.
func newTestTransport(t *testing.T, configuredURL string, headers map[string]string) (*headerRoundTripper, *captureRoundTripper) {
	t.Helper()
	parsed, err := url.Parse(configuredURL)
	if err != nil {
		t.Fatalf("url.Parse(%q) error = %v", configuredURL, err)
	}
	capture := &captureRoundTripper{}
	return &headerRoundTripper{base: capture, headers: headers, configuredHost: hostKey(parsed)}, capture
}

func TestHeaderRoundTripper_CrossHostRedirectPolicy(t *testing.T) {
	configuredURL := "https://configured.example/mcp"
	tests := []struct {
		name       string
		targetURL  string
		preHeaders map[string]string
		wantKept   bool
	}{
		{
			name:      "same host keeps configured headers",
			targetURL: "https://configured.example/mcp",
			wantKept:  true,
		},
		{
			name:      "same host with explicit default port keeps headers",
			targetURL: "https://configured.example:443/mcp",
			wantKept:  true,
		},
		{
			name:      "same host with different hostname casing keeps headers",
			targetURL: "https://CONFIGURED.example/mcp",
			wantKept:  true,
		},
		{
			name:      "different host with different hostname casing strips headers",
			targetURL: "https://OTHER.example/mcp",
			wantKept:  false,
		},
		{
			name:      "different host strips configured headers",
			targetURL: "https://other.example/mcp",
			wantKept:  false,
		},
		{
			name:      "different port strips configured headers",
			targetURL: "https://configured.example:9443/mcp",
			wantKept:  false,
		},
		{
			name:       "pre-existing configured header on cross-host request is stripped",
			targetURL:  "https://other.example/mcp",
			preHeaders: map[string]string{"Authorization": "Bearer secret", "X-Custom": "value"},
			wantKept:   false,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rt, capture := newTestTransport(t, configuredURL, map[string]string{
				"Authorization": "Bearer secret",
				"X-Custom":      "value",
			})
			req, err := http.NewRequest(http.MethodGet, tt.targetURL, nil)
			if err != nil {
				t.Fatal(err)
			}
			for k, v := range tt.preHeaders {
				req.Header.Set(k, v)
			}
			resp, err := rt.RoundTrip(req)
			if err != nil {
				t.Fatalf("RoundTrip error = %v", err)
			}
			_ = resp.Body.Close()

			gotAuth := capture.last.Header.Get("Authorization")
			gotCustom := capture.last.Header.Get("X-Custom")
			if tt.wantKept {
				if gotAuth != "Bearer secret" || gotCustom != "value" {
					t.Errorf("same-host request headers = Authorization %q, X-Custom %q; want configured values", gotAuth, gotCustom)
				}
				return
			}
			if gotAuth != "" || gotCustom != "" {
				t.Errorf("cross-host request headers = Authorization %q, X-Custom %q; want both stripped", gotAuth, gotCustom)
			}
		})
	}
}
