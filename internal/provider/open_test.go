package provider

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// fakeSettings resolves values from a map keyed "<kind>:<provider>", where kind is
// key, url, region, referer, title or categories. Missing entries resolve to "".
type fakeSettings map[string]string

func (f fakeSettings) ResolveAPIKey(name string) string     { return f["key:"+name] }
func (f fakeSettings) ResolveBaseURL(name string) string    { return f["url:"+name] }
func (f fakeSettings) ResolveRegion(name string) string     { return f["region:"+name] }
func (f fakeSettings) ResolveReferer(name string) string    { return f["referer:"+name] }
func (f fakeSettings) ResolveTitle(name string) string      { return f["title:"+name] }
func (f fakeSettings) ResolveCategories(name string) string { return f["categories:"+name] }

// openStubProvider is the provider a recording seam returns.
type openStubProvider struct{}

func (openStubProvider) Send(context.Context, *Request) (*Response, error) {
	return &Response{}, nil
}

// recordingSeam stores every Resolved it receives and returns a stub provider.
type recordingSeam struct {
	calls []Resolved
}

func (s *recordingSeam) construct(r Resolved) (Provider, error) {
	s.calls = append(s.calls, r)
	return openStubProvider{}, nil
}

// openWithSeam calls Open with a recording seam and returns the single Resolved it saw.
func openWithSeam(t *testing.T, s Setup) Resolved {
	t.Helper()
	seam := &recordingSeam{}
	s.Construct = seam.construct
	if _, _, err := Open(s); err != nil {
		t.Fatalf("Open(%q) error = %v, want nil", s.Model, err)
	}
	if len(seam.calls) != 1 {
		t.Fatalf("seam called %d times, want 1", len(seam.calls))
	}
	return seam.calls[0]
}

func TestOpen_APIKeyPrecedence(t *testing.T) {
	tests := []struct {
		name     string
		model    string
		override string
		settings fakeSettings
		want     string
	}{
		{name: "explicit override wins over settings", model: "anthropic/m", override: "opt-key", settings: fakeSettings{"key:anthropic": "env-key"}, want: "opt-key"},
		{name: "empty override falls to settings", model: "anthropic/m", override: "", settings: fakeSettings{"key:anthropic": "env-key"}, want: "env-key"},
		{name: "explicit override with empty settings", model: "anthropic/m", override: "opt-key", settings: fakeSettings{}, want: "opt-key"},
		// ollama needs no key, so an empty key reaches the seam rather than a missing-key error.
		{name: "settings empty resolves empty", model: "ollama/m", override: "", settings: fakeSettings{}, want: ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := openWithSeam(t, Setup{Model: tt.model, Settings: tt.settings, APIKey: tt.override})
			if got.APIKey != tt.want {
				t.Errorf("Resolved.APIKey = %q, want %q", got.APIKey, tt.want)
			}
		})
	}
}

func TestOpen_BaseURLPrecedence(t *testing.T) {
	tests := []struct {
		name     string
		override string
		settings fakeSettings
		want     string
	}{
		{name: "explicit override wins over settings", override: "http://opt", settings: fakeSettings{"key:openai": "k", "url:openai": "http://env"}, want: "http://opt"},
		{name: "empty override falls to settings", override: "", settings: fakeSettings{"key:openai": "k", "url:openai": "http://env"}, want: "http://env"},
		{name: "settings empty resolves empty", override: "", settings: fakeSettings{"key:openai": "k"}, want: ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := openWithSeam(t, Setup{Model: "openai/m", Settings: tt.settings, BaseURL: tt.override})
			if got.BaseURL != tt.want {
				t.Errorf("Resolved.BaseURL = %q, want %q", got.BaseURL, tt.want)
			}
		})
	}
}

func TestOpen_BedrockUsesRegionIgnoresOverrides(t *testing.T) {
	settings := fakeSettings{"region:bedrock": "us-west-2", "key:bedrock": "decoy-key", "url:bedrock": "http://decoy"}
	got := openWithSeam(t, Setup{Model: "bedrock/m", Settings: settings, APIKey: "opt-key", BaseURL: "http://opt"})
	want := Resolved{Name: "bedrock", Region: "us-west-2"}
	if got != want {
		t.Errorf("Resolved = %+v, want %+v", got, want)
	}
}

func TestOpen_OllamaNoKeyRequired(t *testing.T) {
	tests := []struct {
		name     string
		override string
		settings fakeSettings
		wantURL  string
	}{
		{name: "base URL override applies", override: "http://opt", settings: fakeSettings{"url:ollama": "http://env"}, wantURL: "http://opt"},
		{name: "settings base URL applies", settings: fakeSettings{"url:ollama": "http://env"}, wantURL: "http://env"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := openWithSeam(t, Setup{Model: "ollama/llama3", Settings: tt.settings, BaseURL: tt.override})
			if got.APIKey != "" || got.BaseURL != tt.wantURL {
				t.Errorf("Resolved = %+v, want empty key and base URL %q", got, tt.wantURL)
			}
		})
	}
}

func TestOpen_AttributionFromSettings(t *testing.T) {
	tests := []struct {
		name     string
		settings fakeSettings
		want     Resolved
	}{
		{
			name:     "all set",
			settings: fakeSettings{"key:openrouter": "k", "referer:openrouter": "https://ref", "title:openrouter": "Axe", "categories:openrouter": "cli-agent"},
			want:     Resolved{Name: "openrouter", APIKey: "k", Referer: "https://ref", Title: "Axe", Categories: "cli-agent"},
		},
		{
			name:     "all empty",
			settings: fakeSettings{"key:openrouter": "k"},
			want:     Resolved{Name: "openrouter", APIKey: "k"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := openWithSeam(t, Setup{Model: "openrouter/m", Settings: tt.settings})
			if got != tt.want {
				t.Errorf("Resolved = %+v, want %+v", got, tt.want)
			}
		})
	}
}

func TestOpen_NilSettings(t *testing.T) {
	got := openWithSeam(t, Setup{Model: "ollama/llama3"})
	if got != (Resolved{Name: "ollama"}) {
		t.Errorf("Resolved = %+v, want only the name", got)
	}
}

func TestOpen_NilSettingsWithOverrides(t *testing.T) {
	got := openWithSeam(t, Setup{Model: "anthropic/m", APIKey: "opt-key", BaseURL: "http://opt"})
	want := Resolved{Name: "anthropic", APIKey: "opt-key", BaseURL: "http://opt"}
	if got != want {
		t.Errorf("Resolved = %+v, want %+v", got, want)
	}
}

func TestOpen_SeamReceivesResolvedForEveryProvider(t *testing.T) {
	for _, name := range tableProviderNames {
		t.Run(name, func(t *testing.T) {
			settings := fakeSettings{
				"key:" + name: "k", "url:" + name: "http://u", "region:" + name: "us-east-1",
				"referer:" + name: "https://r", "title:" + name: "T", "categories:" + name: "c",
			}
			got := openWithSeam(t, Setup{Model: name + "/m", Settings: settings})
			want := Resolved{Name: name, APIKey: "k", BaseURL: "http://u", Referer: "https://r", Title: "T", Categories: "c"}
			if name == "bedrock" {
				want = Resolved{Name: name, Region: "us-east-1", Referer: "https://r", Title: "T", Categories: "c"}
			}
			if got != want {
				t.Errorf("Resolved = %+v, want %+v", got, want)
			}
		})
	}
}

func TestOpen_NilProviderFromConstructorIsConstructError(t *testing.T) {
	nilSeam := func(Resolved) (Provider, error) { return nil, nil }
	p, _, err := Open(Setup{Model: "ollama/m", Construct: nilSeam})
	if p != nil {
		t.Fatalf("Open() provider = %v, want nil", p)
	}
	var ce *SetupConstructError
	if !errors.As(err, &ce) {
		t.Fatalf("Open() error = %v, want *SetupConstructError", err)
	}
	if want := `provider "ollama" constructor returned no provider`; err.Error() != want {
		t.Errorf("Error() = %q, want %q", err.Error(), want)
	}
}

func TestOpen_ReturnsModelName(t *testing.T) {
	seam := &recordingSeam{}
	_, model, err := Open(Setup{Model: "edenai/openai/gpt-4o", Settings: fakeSettings{"key:edenai": "k"}, Construct: seam.construct})
	if err != nil || model != "openai/gpt-4o" {
		t.Fatalf("Open() model, err = %q, %v; want %q, nil", model, err, "openai/gpt-4o")
	}
}

const unsupportedSuffix = ": supported providers are anthropic, atlascloud, cheaperinference, litellm, openai, ollama, opencode, google, minimax, bedrock, openrouter, runcrate, edenai, standardcompute"

func TestOpen_ErrorKinds(t *testing.T) {
	seamErr := errors.New("seam failed")
	failingSeam := func(Resolved) (Provider, error) { return nil, seamErr }
	tests := []struct {
		name           string
		setup          Setup
		wantConfig     bool
		wantText       string
		wantNoGuidance bool
	}{
		{name: "malformed slash", setup: Setup{Model: "/"}, wantConfig: true, wantText: `invalid model format "/": empty provider`},
		{name: "malformed empty model name", setup: Setup{Model: "a/"}, wantConfig: true, wantText: `invalid model format "a/": empty model name`},
		{name: "malformed empty", setup: Setup{Model: ""}, wantConfig: true, wantText: `invalid model format "": expected provider/model-name`},
		{name: "anthropic no key", setup: Setup{Model: "anthropic/m", Settings: fakeSettings{}}, wantConfig: true, wantText: `API key for provider "anthropic" is not configured (set ANTHROPIC_API_KEY or add to config.toml)`},
		{name: "cheaperinference no key", setup: Setup{Model: "cheaperinference/m"}, wantConfig: true, wantText: `API key for provider "cheaperinference" is not configured (set CHEAPER_INFERENCE_API_KEY or add to config.toml)`},
		{name: "bedrock no region with decoy key", setup: Setup{Model: "bedrock/m", Settings: fakeSettings{"key:bedrock": "decoy"}, APIKey: "decoy"}, wantConfig: true, wantText: `region for provider "bedrock" is not configured (set AWS_REGION or add to config.toml)`},
		{name: "groq no key", setup: Setup{Model: "groq/m"}, wantText: `unsupported provider "groq"` + unsupportedSuffix},
		{name: "mixed case Anthropic", setup: Setup{Model: "Anthropic/m", Settings: fakeSettings{"key:Anthropic": "k"}}, wantText: `unsupported provider "Anthropic"` + unsupportedSuffix},
		{name: "seam error", setup: Setup{Model: "bedrock/m", Settings: fakeSettings{"region:bedrock": "us-east-1"}, Construct: failingSeam}, wantText: "seam failed", wantNoGuidance: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p, _, err := Open(tt.setup)
			if p != nil || err == nil {
				t.Fatalf("Open() = %v, %v; want nil provider and an error", p, err)
			}
			if err.Error() != tt.wantText {
				t.Errorf("Error() = %q, want %q", err.Error(), tt.wantText)
			}
			var cfgErr *SetupConfigError
			var conErr *SetupConstructError
			if tt.wantConfig {
				if !errors.As(err, &cfgErr) || errors.As(err, &conErr) {
					t.Fatalf("error %T is not only a *SetupConfigError", err)
				}
				return
			}
			if !errors.As(err, &conErr) || errors.As(err, &cfgErr) {
				t.Fatalf("error %T is not only a *SetupConstructError", err)
			}
			if tt.wantNoGuidance && (conErr.Guidance != "" || conErr.Prefix != "" || !errors.Is(err, seamErr)) {
				t.Errorf("seam error annotated: %+v", conErr)
			}
		})
	}
}

func TestOpen_SeamNotCalledOnConfigError(t *testing.T) {
	models := []Setup{
		{Model: "/"},
		{Model: "a/"},
		{Model: ""},
		{Model: "anthropic/m"},
		{Model: "bedrock/m", APIKey: "decoy", Settings: fakeSettings{"key:bedrock": "decoy"}},
	}
	for _, s := range models {
		t.Run(s.Model, func(t *testing.T) {
			s.Construct = func(Resolved) (Provider, error) {
				t.Fatalf("seam called for config error on %q", s.Model)
				return nil, nil
			}
			var cfgErr *SetupConfigError
			if _, _, err := Open(s); !errors.As(err, &cfgErr) {
				t.Fatalf("Open(%q) error = %v, want *SetupConfigError", s.Model, err)
			}
		})
	}
}

func TestOpen_BedrockGuidance(t *testing.T) {
	const guidance = "if AWS_SHARED_CREDENTIALS_FILE is set, correct or unset it"
	const profileMsg = `profile "nonexistent" not found or missing credentials`
	clearAWS := func(t *testing.T) string {
		t.Helper()
		for _, k := range []string{"AWS_ACCESS_KEY_ID", "AWS_SECRET_ACCESS_KEY", "AWS_SESSION_TOKEN", "AWS_PROFILE"} {
			t.Setenv(k, "")
		}
		home := t.TempDir()
		t.Setenv("HOME", home)
		t.Setenv("AWS_REGION", "us-west-2")
		return home
	}
	openBedrock := func(t *testing.T, region string) *SetupConstructError {
		t.Helper()
		_, _, err := Open(Setup{Model: "bedrock/m", Settings: fakeSettings{"region:bedrock": region}})
		var ce *SetupConstructError
		if !errors.As(err, &ce) {
			t.Fatalf("Open() error = %v, want *SetupConstructError", err)
		}
		return ce
	}

	t.Run("missing credentials file", func(t *testing.T) {
		home := clearAWS(t)
		path := filepath.Join(home, "missing-creds-file")
		t.Setenv("AWS_SHARED_CREDENTIALS_FILE", path)

		ce := openBedrock(t, "us-west-2")

		if msg := ce.Error(); !strings.Contains(msg, guidance) || !strings.Contains(msg, path) {
			t.Errorf("Error() = %q, want guidance and path %q", msg, path)
		}
		if !errors.Is(ce, os.ErrNotExist) {
			t.Errorf("errors.Is(err, os.ErrNotExist) = false, want true")
		}
		if safe := ce.SafeMessage(); strings.Contains(safe, path) || strings.Contains(safe, filepath.Base(path)) || !strings.Contains(safe, guidance) {
			t.Errorf("SafeMessage() = %q, want guidance without the file path or name", safe)
		}
	})

	t.Run("missing profile", func(t *testing.T) {
		home := clearAWS(t)
		path := filepath.Join(home, "creds")
		if err := os.WriteFile(path, []byte("[default]\naws_access_key_id = a\naws_secret_access_key = b\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		t.Setenv("AWS_SHARED_CREDENTIALS_FILE", path)
		t.Setenv("AWS_PROFILE", "nonexistent")

		ce := openBedrock(t, "us-west-2")

		if msg := ce.Error(); !strings.Contains(msg, guidance) || strings.Count(msg, profileMsg) != 1 {
			t.Errorf("Error() = %q, want guidance and %q exactly once", msg, profileMsg)
		}
		if safe := ce.SafeMessage(); strings.Count(safe, profileMsg) != 1 {
			t.Errorf("SafeMessage() = %q, want %q exactly once", safe, profileMsg)
		}
	})

	t.Run("invalid region", func(t *testing.T) {
		clearAWS(t)

		ce := openBedrock(t, "us_east_1")

		if want := "invalid Bedrock region: use a single lowercase DNS label"; ce.Error() != want {
			t.Errorf("Error() = %q, want %q", ce.Error(), want)
		}
	})
}

// openScripted opens anthropic/m through a seam that returns the scripted provider.
func openScripted(t *testing.T, inner *retryMockProvider, retry RetryConfig) Provider {
	t.Helper()
	p, _, err := Open(Setup{
		Model:     "anthropic/m",
		APIKey:    "k",
		Retry:     retry,
		Construct: func(Resolved) (Provider, error) { return inner, nil },
	})
	if err != nil {
		t.Fatalf("Open() error = %v, want nil", err)
	}
	return p
}

func TestOpen_AlwaysRetryWrapped(t *testing.T) {
	p := openScripted(t, &retryMockProvider{}, RetryConfig{})
	if _, ok := p.(*RetryProvider); !ok {
		t.Fatalf("Open() provider type = %T, want *RetryProvider", p)
	}
}

func TestOpen_ZeroRetryPassThrough(t *testing.T) {
	tests := []struct {
		name  string
		retry RetryConfig
	}{
		{name: "zero RetryConfig", retry: RetryConfig{}},
		{name: "MaxRetries 0 with backoff set", retry: RetryConfig{MaxRetries: 0, Backoff: "fixed", InitialDelayMs: 1}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			serverErr := &ProviderError{Category: ErrCategoryServer, Status: 500, Message: "boom"}
			inner := &retryMockProvider{errors: []error{serverErr, nil}, responses: []*Response{nil, {Content: "ok"}}}
			p := openScripted(t, inner, tt.retry)

			_, err := p.Send(context.Background(), &Request{})

			if inner.calls != 1 || err != error(serverErr) {
				t.Fatalf("Send calls = %d, err = %v; want 1 call and the unchanged server error", inner.calls, err)
			}
		})
	}
}

func TestOpen_RetriesWhenConfigured(t *testing.T) {
	serverErr := &ProviderError{Category: ErrCategoryServer, Status: 500, Message: "boom"}
	inner := &retryMockProvider{errors: []error{serverErr, nil}, responses: []*Response{nil, {Content: "ok"}}}
	p := openScripted(t, inner, RetryConfig{MaxRetries: 2, Backoff: "fixed", InitialDelayMs: 1})

	resp, err := p.Send(context.Background(), &Request{})

	if err != nil || inner.calls != 2 || resp.Content != "ok" {
		t.Fatalf("Send = %v, %v after %d calls; want success after 2 calls", resp, err, inner.calls)
	}
}

func TestOpen_VerboseNilStderrNoPanic(t *testing.T) {
	serverErr := &ProviderError{Category: ErrCategoryServer, Status: 500, Message: "boom"}
	inner := &retryMockProvider{errors: []error{serverErr, nil}, responses: []*Response{nil, {Content: "ok"}}}
	p := openScripted(t, inner, RetryConfig{MaxRetries: 1, Backoff: "fixed", InitialDelayMs: 1, Verbose: true, Stderr: nil})

	_, err := p.Send(context.Background(), &Request{})

	if err != nil || inner.calls != 2 {
		t.Fatalf("Send err = %v after %d calls; want success after a forced retry", err, inner.calls)
	}
}
