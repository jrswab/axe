package provider

import (
	"errors"
	"fmt"
	"testing"
)

// tableProviderNames is the provider list in unsupported-provider message order.
var tableProviderNames = []string{
	"anthropic", "atlascloud", "cheaperinference", "litellm", "openai", "ollama", "opencode",
	"google", "minimax", "bedrock", "openrouter", "runcrate", "edenai", "standardcompute",
}

func TestDescriptors_APIKeyEnvVarCanonical(t *testing.T) {
	tests := []struct {
		provider string
		want     string
	}{
		{"anthropic", "ANTHROPIC_API_KEY"},
		{"atlascloud", "ATLASCLOUD_API_KEY"},
		{"cheaperinference", "CHEAPER_INFERENCE_API_KEY"},
		{"litellm", "LITELLM_API_KEY"},
		{"openai", "OPENAI_API_KEY"},
		{"opencode", "OPENCODE_API_KEY"},
		{"google", "GEMINI_API_KEY"},
		{"minimax", "MINIMAX_API_KEY"},
		{"openrouter", "OPENROUTER_API_KEY"},
		{"edenai", "EDENAI_API_KEY"},
		{"runcrate", "RUNCRATE_API_KEY"},
		{"standardcompute", "STANDARDCOMPUTE_API_KEY"},
		{"ollama", "OLLAMA_API_KEY"},
		{"bedrock", "BEDROCK_API_KEY"},
		{"groq", "GROQ_API_KEY"},
		{"", "_API_KEY"},
	}
	for _, tt := range tests {
		t.Run(tt.provider, func(t *testing.T) {
			if got := APIKeyEnvVar(tt.provider); got != tt.want {
				t.Errorf("APIKeyEnvVar(%q) = %q, want %q", tt.provider, got, tt.want)
			}
		})
	}
}

func TestDescriptors_SupportedExactlyTableNames(t *testing.T) {
	for _, name := range tableProviderNames {
		if !Supported(name) {
			t.Errorf("Supported(%q) = false, want true", name)
		}
		if _, ok := lookup(name); !ok {
			t.Errorf("lookup(%q) missed, want a table row", name)
		}
	}
	if len(descriptors) != len(tableProviderNames) {
		t.Errorf("len(descriptors) = %d, want %d", len(descriptors), len(tableProviderNames))
	}
	for _, name := range []string{"", "Anthropic", "OLLAMA", "groq"} {
		if Supported(name) {
			t.Errorf("Supported(%q) = true, want false", name)
		}
		if _, ok := lookup(name); ok {
			t.Errorf("lookup(%q) hit, want a miss", name)
		}
	}
}

func TestDescriptors_AuthKinds(t *testing.T) {
	for _, name := range tableProviderNames {
		t.Run(name, func(t *testing.T) {
			want := authKey
			switch name {
			case "ollama":
				want = authNone
			case "bedrock":
				want = authRegion
			}
			d, ok := lookup(name)
			if !ok {
				t.Fatalf("lookup(%q) missed", name)
			}
			if d.auth != want {
				t.Errorf("auth for %q = %v, want %v", name, d.auth, want)
			}
		})
	}
}

func TestUnsupportedProviderMessage_Text(t *testing.T) {
	const want = `unsupported provider "groq": supported providers are anthropic, atlascloud, cheaperinference, litellm, openai, ollama, opencode, google, minimax, bedrock, openrouter, runcrate, edenai, standardcompute`
	err := unsupportedProviderError("groq")
	if err == nil {
		t.Fatalf("unsupportedProviderError(%q) = nil, want %q", "groq", want)
	}
	if err.Error() != want {
		t.Errorf("unsupportedProviderError(%q) = %q, want %q", "groq", err.Error(), want)
	}
}

func TestBedrockSetupGuidance(t *testing.T) {
	const guidance = "AWS credentials not found: set AWS_ACCESS_KEY_ID and AWS_SECRET_ACCESS_KEY, or configure a credentials file and AWS_PROFILE; if AWS_SHARED_CREDENTIALS_FILE is set, correct or unset it"
	tests := []struct {
		name string
		err  error
		want string
	}{
		{name: "invalid region", err: fmt.Errorf("wrap: %w", errInvalidBedrockRegion), want: "invalid Bedrock region: use a single lowercase DNS label"},
		{name: "missing profile has no profile suffix", err: fmt.Errorf("load: %w", &awsProfileError{profile: "nonexistent", path: "/tmp/creds"}), want: guidance},
		{name: "other credential error", err: errors.New("open /tmp/creds: no such file"), want: guidance},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := bedrockSetupGuidance(tt.err); got != tt.want {
				t.Errorf("bedrockSetupGuidance() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestDescriptors_BedrockDiagnostics(t *testing.T) {
	d, ok := lookup("bedrock")
	if !ok {
		t.Fatal("lookup(bedrock) missed")
	}
	if d.diagnose == nil || d.prefix == nil {
		t.Fatalf("bedrock row diagnose set = %t, prefix set = %t, want both set", d.diagnose != nil, d.prefix != nil)
	}
	err := &awsProfileError{profile: "nonexistent", path: "/tmp/creds"}
	if got, want := d.diagnose(err), BedrockSetupDiagnostic(err); got != want {
		t.Errorf("bedrock diagnose = %q, want BedrockSetupDiagnostic %q", got, want)
	}
	if got, want := d.prefix(err), bedrockSetupGuidance(err); got != want {
		t.Errorf("bedrock prefix = %q, want bedrockSetupGuidance %q", got, want)
	}
}
