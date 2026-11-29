package provider

import (
	"context"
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
			settings := fakeSettings{"key:" + name: "k", "region:" + name: "us-east-1"}
			got := openWithSeam(t, Setup{Model: name + "/m", Settings: settings})
			if got.Name != name {
				t.Errorf("Resolved.Name = %q, want %q", got.Name, name)
			}
		})
	}
}

func TestOpen_ReturnsModelName(t *testing.T) {
	seam := &recordingSeam{}
	_, model, err := Open(Setup{Model: "edenai/openai/gpt-4o", Settings: fakeSettings{"key:edenai": "k"}, Construct: seam.construct})
	if err != nil || model != "openai/gpt-4o" {
		t.Fatalf("Open() model, err = %q, %v; want %q, nil", model, err, "openai/gpt-4o")
	}
}
