package runner

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/jrswab/axe/internal/provider"
)

const openRouterAttributionConfig = `[providers.openrouter]
api_key = "or-config-key"
referer = "https://config.example"
title = "Config Title"
categories = "config-cat"
`

// setAttributionEnv sets the three AXE_OPENROUTER_* attribution variables.
func setAttributionEnv(t *testing.T, referer, title, categories string) {
	t.Helper()
	t.Setenv("AXE_OPENROUTER_REFERER", referer)
	t.Setenv("AXE_OPENROUTER_TITLE", title)
	t.Setenv("AXE_OPENROUTER_CATEGORIES", categories)
}

func TestRun_OpenRouterThroughSeam(t *testing.T) {
	setupTestEnv(t, openRouterAttributionConfig, "test-agent", "name = \"test-agent\"\nmodel = \"openrouter/test-model\"\n")
	t.Setenv("OPENROUTER_API_KEY", "")
	t.Setenv("AXE_OPENROUTER_BASE_URL", "http://127.0.0.1:1")
	setAttributionEnv(t, "https://env.example", "", "env-cat")

	var got []provider.Resolved
	seam := func(r provider.Resolved) (provider.Provider, error) {
		got = append(got, r)
		return &capturingProvider{}, nil
	}
	stdout, stderr := newMockStdoutStderr()
	_, err := run(context.Background(), Options{
		AgentName: "test-agent", Stdin: strings.NewReader(""), Stdout: stdout, Stderr: stderr,
	}, seam)
	if err != nil {
		t.Fatalf("run() error = %v", err)
	}
	if len(got) != 1 {
		t.Fatalf("seam called %d times, want 1", len(got))
	}
	want := provider.Resolved{
		Name:       "openrouter",
		APIKey:     "or-config-key",
		BaseURL:    "http://127.0.0.1:1",
		Referer:    "https://env.example",
		Title:      "Config Title",
		Categories: "env-cat",
	}
	if got[0] != want {
		t.Errorf("Resolved = %+v, want %+v", got[0], want)
	}
}

func TestRun_OpenRouterAttributionEnvOverConfig(t *testing.T) {
	tests := []struct {
		name                       string
		envReferer, envTitle, envC string
		wantReferer, wantTitle     string
		wantCategories             string
	}{
		{
			name:       "env set wins",
			envReferer: "https://env.example", envTitle: "Env Title", envC: "env-cat",
			wantReferer: "https://env.example", wantTitle: "Env Title", wantCategories: "env-cat",
		},
		{
			name:        "env empty uses config",
			wantReferer: "https://config.example", wantTitle: "Config Title", wantCategories: "config-cat",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var mu sync.Mutex
			var headers []http.Header
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				_, _ = io.Copy(io.Discard, r.Body)
				mu.Lock()
				headers = append(headers, r.Header.Clone())
				mu.Unlock()
				w.Header().Set("Content-Type", "application/json")
				_, _ = io.WriteString(w, `{"model":"test-model","choices":[{"message":{"content":"ok"},"finish_reason":"stop"}],"usage":{"prompt_tokens":1,"completion_tokens":1}}`)
			}))
			defer server.Close()

			setupTestEnv(t, openRouterAttributionConfig, "test-agent", "name = \"test-agent\"\nmodel = \"openrouter/test-model\"\n")
			t.Setenv("OPENROUTER_API_KEY", "")
			t.Setenv("AXE_OPENROUTER_BASE_URL", server.URL)
			setAttributionEnv(t, tt.envReferer, tt.envTitle, tt.envC)

			stdout, stderr := newMockStdoutStderr()
			if _, err := Run(context.Background(), Options{
				AgentName: "test-agent", Stdin: strings.NewReader(""), Stdout: stdout, Stderr: stderr,
			}); err != nil {
				t.Fatalf("Run() error = %v", err)
			}
			mu.Lock()
			defer mu.Unlock()
			if len(headers) != 1 {
				t.Fatalf("server saw %d requests, want 1", len(headers))
			}
			h := headers[0]
			if got := h.Get("HTTP-Referer"); got != tt.wantReferer {
				t.Errorf("HTTP-Referer = %q, want %q", got, tt.wantReferer)
			}
			if got := h.Get("X-OpenRouter-Title"); got != tt.wantTitle {
				t.Errorf("X-OpenRouter-Title = %q, want %q", got, tt.wantTitle)
			}
			if got := h.Get("X-OpenRouter-Categories"); got != tt.wantCategories {
				t.Errorf("X-OpenRouter-Categories = %q, want %q", got, tt.wantCategories)
			}
		})
	}
}

func TestRun_OpenErrorMapping(t *testing.T) {
	t.Run("unknown provider without key is a runtime error", func(t *testing.T) {
		setupTestEnv(t, "", "test-agent", "name = \"test-agent\"\nmodel = \"groq/m\"\n")
		t.Setenv("GROQ_API_KEY", "")
		stdout, stderr := newMockStdoutStderr()
		_, err := Run(context.Background(), Options{AgentName: "test-agent", Stdin: strings.NewReader(""), Stdout: stdout, Stderr: stderr})
		if !IsRuntimeError(err) {
			t.Fatalf("expected RuntimeError, got %T: %v", err, err)
		}
		if !strings.Contains(err.Error(), `failed to create provider: unsupported provider "groq"`) {
			t.Errorf("error = %q, want unsupported provider text", err)
		}
	})

	t.Run("missing key is a config error with the shared text", func(t *testing.T) {
		setupTestEnv(t, "", "test-agent", "name = \"test-agent\"\nmodel = \"anthropic/m\"\n")
		t.Setenv("ANTHROPIC_API_KEY", "")
		stdout, stderr := newMockStdoutStderr()
		_, err := Run(context.Background(), Options{AgentName: "test-agent", Stdin: strings.NewReader(""), Stdout: stdout, Stderr: stderr})
		if !IsConfigError(err) {
			t.Fatalf("expected ConfigError, got %T: %v", err, err)
		}
		want := `API key for provider "anthropic" is not configured (set ANTHROPIC_API_KEY or add to config.toml)`
		if err.Error() != want {
			t.Errorf("error = %q, want %q", err, want)
		}
	})

	t.Run("missing region is a config error with the shared text", func(t *testing.T) {
		setupTestEnv(t, "", "test-agent", "name = \"test-agent\"\nmodel = \"bedrock/m\"\n")
		for _, k := range []string{"AWS_REGION", "AWS_DEFAULT_REGION", "AXE_BEDROCK_REGION"} {
			t.Setenv(k, "")
		}
		t.Setenv("BEDROCK_API_KEY", "decoy")
		stdout, stderr := newMockStdoutStderr()
		_, err := Run(context.Background(), Options{AgentName: "test-agent", Stdin: strings.NewReader(""), Stdout: stdout, Stderr: stderr})
		if !IsConfigError(err) {
			t.Fatalf("expected ConfigError, got %T: %v", err, err)
		}
		want := `region for provider "bedrock" is not configured (set AWS_REGION or add to config.toml)`
		if err.Error() != want {
			t.Errorf("error = %q, want %q", err, want)
		}
	})

	keyTests := []struct {
		name    string
		option  string
		wantKey string
	}{
		{name: "explicit option wins over env", option: "option-key", wantKey: "option-key"},
		{name: "empty option falls to env", wantKey: "env-key"},
	}
	for _, tt := range keyTests {
		t.Run(tt.name, func(t *testing.T) {
			setupTestEnv(t, "", "test-agent", "name = \"test-agent\"\nmodel = \"anthropic/m\"\n")
			t.Setenv("ANTHROPIC_API_KEY", "env-key")
			var gotKey string
			seam := func(r provider.Resolved) (provider.Provider, error) {
				gotKey = r.APIKey
				return &capturingProvider{}, nil
			}
			stdout, stderr := newMockStdoutStderr()
			if _, err := run(context.Background(), Options{
				AgentName: "test-agent", Stdin: strings.NewReader(""), Stdout: stdout, Stderr: stderr, APIKey: tt.option,
			}, seam); err != nil {
				t.Fatalf("run() error = %v", err)
			}
			if gotKey != tt.wantKey {
				t.Errorf("seam API key = %q, want %q", gotKey, tt.wantKey)
			}
		})
	}

	t.Run("malformed model with dry run is a config error before the seam", func(t *testing.T) {
		setupTestEnv(t, "", "test-agent", "name = \"test-agent\"\nmodel = \"anthropic/m\"\n")
		seam := func(provider.Resolved) (provider.Provider, error) {
			t.Fatal("seam must not be called for a malformed model")
			return nil, nil
		}
		stdout, stderr := newMockStdoutStderr()
		_, err := run(context.Background(), Options{
			AgentName: "test-agent", Model: "/", DryRun: true, Stdin: strings.NewReader(""), Stdout: stdout, Stderr: stderr,
		}, seam)
		if !IsConfigError(err) {
			t.Fatalf("expected ConfigError, got %T: %v", err, err)
		}
		want := `invalid model: invalid model format "/": empty provider`
		if err.Error() != want {
			t.Errorf("error = %q, want %q", err, want)
		}
	})
}

func TestRun_BedrockSetupGuidance(t *testing.T) {
	const guidance = "if AWS_SHARED_CREDENTIALS_FILE is set, correct or unset it"
	const profileText = `profile "nonexistent" not found or missing credentials`
	const regionText = "invalid Bedrock region: use a single lowercase DNS label"

	// setup isolates the fixture with no AWS credentials in the environment.
	setup := func(t *testing.T) parityFixture {
		t.Helper()
		f := newParityFixture(t)
		f.agent(t, "main", "Static setup.", "")
		f.config(t, "us-west-2", false)
		paritySetCredentials(t, parityCredentials{})
		return f
	}
	// runMain runs the main agent and requires a provider-creation RuntimeError before inference.
	runMain := func(t *testing.T) error {
		t.Helper()
		exchanges := parityIntercept(t, "", parityCredentials{}, nil)
		result, err := Run(context.Background(), parityMainOptions(io.Discard))
		if result != nil || !IsRuntimeError(err) {
			t.Fatalf("Run() = %+v, %T %v; want RuntimeError and no result", result, err, err)
		}
		parityCount(t, exchanges, 0, err)
		return err
	}
	// inOrder reports whether each part appears in msg after the previous one.
	inOrder := func(msg string, parts ...string) bool {
		rest := msg
		for _, part := range parts {
			i := strings.Index(rest, part)
			if i < 0 {
				return false
			}
			rest = rest[i+len(part):]
		}
		return true
	}

	t.Run("missing credentials file keeps guidance and path", func(t *testing.T) {
		f := setup(t)
		missing := filepath.Join(f.home, "does-not-exist.ini")
		t.Setenv("AWS_SHARED_CREDENTIALS_FILE", missing)
		err := runMain(t)
		if msg := err.Error(); !inOrder(msg, "failed to create provider", guidance, missing) {
			t.Errorf("error = %q; want provider creation, then guidance, then the file path", msg)
		}
		if !errors.Is(err, os.ErrNotExist) {
			t.Errorf("errors.Is(err, os.ErrNotExist) = false for %v", err)
		}
	})

	t.Run("missing profile names the profile once", func(t *testing.T) {
		f := setup(t)
		shared := filepath.Join(f.home, "fixture-credentials.ini")
		parityWrite(t, shared, "[default]\naws_access_key_id = FAKEDEFAULTACCESS\naws_secret_access_key = fixture-default-secret\n")
		t.Setenv("AWS_SHARED_CREDENTIALS_FILE", shared)
		t.Setenv("AWS_PROFILE", "nonexistent")
		msg := runMain(t).Error()
		if !inOrder(msg, "failed to create provider", guidance) {
			t.Errorf("error = %q; want provider creation, then guidance", msg)
		}
		if n := strings.Count(msg, profileText); n != 1 {
			t.Errorf("profile text appears %d times in %q, want 1", n, msg)
		}
	})

	t.Run("invalid region keeps its diagnostic once", func(t *testing.T) {
		setup(t)
		t.Setenv("AWS_REGION", "us_east_1")
		msg := runMain(t).Error()
		if !inOrder(msg, "failed to create provider", regionText) {
			t.Errorf("error = %q; want provider creation, then the invalid-region diagnostic", msg)
		}
		if n := strings.Count(msg, regionText); n != 1 {
			t.Errorf("invalid-region text appears %d times in %q, want 1", n, msg)
		}
	})
}

// streamCountingProvider is a stream-capable capturingProvider that counts SendStream calls.
type streamCountingProvider struct {
	capturingProvider
	streams int
}

func (p *streamCountingProvider) SendStream(ctx context.Context, req *provider.Request) (*provider.EventStream, error) {
	p.streams++
	return p.capturingProvider.SendStream(ctx, req)
}

// sendOnlyProvider implements provider.Provider without streaming.
type sendOnlyProvider struct {
	sends int
}

func (p *sendOnlyProvider) Send(_ context.Context, req *provider.Request) (*provider.Response, error) {
	p.sends++
	return &provider.Response{Content: "Done", Model: req.Model, StopReason: "stop"}, nil
}

func TestRun_StreamDecisionThroughSupportsStream(t *testing.T) {
	tests := []struct {
		name                 string
		streamCapable        bool
		stream               bool
		wantStreams          int
		wantSends            int
		wantSend, wantRecv   string
		notSend, notReceived string
	}{
		{
			name: "requested and supported streams", streamCapable: true, stream: true, wantStreams: 1,
			wantSend: "Streaming request", wantRecv: "Stream complete", notSend: "Sending request", notReceived: "Received response",
		},
		{
			name: "requested but unsupported falls back to send", stream: true, wantSends: 1,
			wantSend: "Sending request", wantRecv: "Received response", notSend: "Streaming request", notReceived: "Stream complete",
		},
		{
			name: "not requested sends", streamCapable: true, wantSends: 1,
			wantSend: "Sending request", wantRecv: "Received response", notSend: "Streaming request", notReceived: "Stream complete",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			setupTestEnv(t,
				"[providers.openai]\napi_key = \"fake-key\"\n",
				"test-agent",
				"name = \"test-agent\"\nmodel = \"openai/gpt-4o\"\ntools = [\"read_file\"]\n",
			)
			streaming := &streamCountingProvider{}
			sendOnly := &sendOnlyProvider{}
			seam := func(provider.Resolved) (provider.Provider, error) {
				if tt.streamCapable {
					return streaming, nil
				}
				return sendOnly, nil
			}
			stdout, stderr := newMockStdoutStderr()
			if _, err := run(context.Background(), Options{
				AgentName: "test-agent", Prompt: "Stream decision", Stdin: strings.NewReader(""),
				Stdout: stdout, Stderr: stderr, Stream: tt.stream, Verbose: true,
			}, seam); err != nil {
				t.Fatalf("run() error = %v", err)
			}
			sends := sendOnly.sends
			if tt.streamCapable {
				sends = len(streaming.requests) - streaming.streams
			}
			if streaming.streams != tt.wantStreams || sends != tt.wantSends {
				t.Errorf("SendStream/Send calls = %d/%d, want %d/%d", streaming.streams, sends, tt.wantStreams, tt.wantSends)
			}
			out := stderr.String()
			for _, want := range []string{"[turn 1] " + tt.wantSend, "[turn 1] " + tt.wantRecv} {
				if !strings.Contains(out, want) {
					t.Errorf("verbose output missing %q:\n%s", want, out)
				}
			}
			for _, unwanted := range []string{tt.notSend, tt.notReceived} {
				if strings.Contains(out, unwanted) {
					t.Errorf("verbose output contains %q:\n%s", unwanted, out)
				}
			}
		})
	}
}
