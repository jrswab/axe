package agentrun

import (
	"strings"
	"testing"

	"github.com/jrswab/axe/internal/provider"
)

func TestRun_ParamsOutput(t *testing.T) {
	tests := []struct {
		name   string
		params string
		want   string
	}{
		{name: "omitted", want: "temperature=0, max_tokens=0"},
		{name: "empty", params: "[params]\nreasoning_effort = \"\"", want: "temperature=0, max_tokens=0"},
		{name: "low", params: "[params]\nreasoning_effort = \"low\"", want: "temperature=0, max_tokens=0, reasoning_effort=low"},
		{
			name:   "all params",
			params: "[params]\ntemperature = 0.7\nmax_tokens = 4096\nresponse_format = \"json_object\"\nreasoning_effort = \"high\"",
			want:   "temperature=0.7, max_tokens=4096, response_format=json_object, reasoning_effort=high",
		},
	}
	for _, mode := range []struct {
		name   string
		dryRun bool
	}{
		{name: "dry-run", dryRun: true},
	} {
		t.Run(mode.name, func(t *testing.T) {
			for _, tt := range tests {
				t.Run(tt.name, func(t *testing.T) {
					setupTestEnv(t,
						"[providers.openai]\napi_key = \"fake-key\"\n",
						"test-agent",
						"name = \"test-agent\"\nmodel = \"openai/gpt-4o\"\n"+tt.params,
					)
					prov := &capturingProvider{}
					newProvider := func(_ provider.Resolved) (provider.Provider, error) {
						if mode.dryRun {
							t.Fatal("dry-run should not create a provider")
						}
						return prov, nil
					}
					stdout, stderr := newMockStdoutStderr()
					spec := Spec{
						AgentName:    "test-agent",
						Stdin:        strings.NewReader(""),
						StreamWriter: stdout,
						Stderr:       stderr,
						Verbose:      !mode.dryRun,
						Construct:    newProvider,
					}
					if mode.dryRun {
						info, err := Plan(spec)
						if err != nil {
							t.Fatalf("Plan() error = %v", err)
						}
						if got := info.Params; got != tt.want {
							t.Errorf("Params = %q, want %q", got, tt.want)
						}
					}
				})
			}
		})
	}
}
