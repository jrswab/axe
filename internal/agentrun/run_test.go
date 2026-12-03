package agentrun

import (
	"context"
	"os"
	"path/filepath"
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
		{name: "verbose"},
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
						return
					}
					if o := Run(context.Background(), spec); o.Cause != CauseOK {
						t.Fatalf("run() error = %v", o.Err)
					}
					if !strings.Contains(stderr.String(), "Params:   "+tt.want+"\n") {
						t.Errorf("verbose output missing Params line %q:\n%s", tt.want, stderr.String())
					}
				})
			}
		})
	}
}

func TestRun_ReasoningEffort(t *testing.T) {
	tests := []struct {
		name   string
		params string
		want   string
	}{
		{name: "omitted"},
		{name: "empty", params: "[params]\nreasoning_effort = \"\""},
		{name: "low", params: "[params]\nreasoning_effort = \"low\"", want: "low"},
		{name: "none", params: "[params]\nreasoning_effort = \"none\"", want: "none"},
		{name: "high", params: "[params]\nreasoning_effort = \"high\"", want: "high"},
		{name: "max", params: "[params]\nreasoning_effort = \"max\"", want: "max"},
		{name: "custom", params: "[params]\nreasoning_effort = \"provider-specific\"", want: "provider-specific"},
		{name: "whitespace and case", params: "[params]\nreasoning_effort = \" LOW \"", want: " LOW "},
	}
	for _, mode := range []struct {
		name   string
		stream bool
	}{
		{name: "send"},
		{name: "stream", stream: true},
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
					newProvider := func(r provider.Resolved) (provider.Provider, error) {
						if r.Name != "openai" {
							t.Fatalf("provider = %q, want openai", r.Name)
						}
						return prov, nil
					}
					stdout, stderr := newMockStdoutStderr()
					o := Run(context.Background(), Spec{
						AgentName:    "test-agent",
						Prompt:       "Test reasoning effort",
						Stdin:        strings.NewReader(""),
						StreamWriter: stdout,
						Stderr:       stderr,
						Stream:       mode.stream,
						Construct:    newProvider,
					})
					if o.Cause != CauseOK {
						t.Fatalf("run() error = %v", o.Err)
					}
					if len(prov.requests) != 1 {
						t.Fatalf("got %d requests, want 1", len(prov.requests))
					}
					if got := prov.requests[0].ReasoningEffort; got != tt.want {
						t.Errorf("Request.ReasoningEffort = %q, want %q", got, tt.want)
					}
				})
			}
		})
	}
}

func TestRun_TemperaturePresence(t *testing.T) {
	tests := []struct {
		name    string
		params  string
		want    float64
		wantSet bool
	}{
		{name: "explicit zero", params: "[params]\ntemperature = 0.0", wantSet: true},
		{name: "nonzero", params: "[params]\ntemperature = 0.7", want: 0.7, wantSet: true},
		{name: "field omitted", params: "[params]\nmax_tokens = 4096"},
		{name: "params omitted"},
	}
	for _, mode := range []struct {
		name   string
		stream bool
	}{
		{name: "send"},
		{name: "stream", stream: true},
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
						return prov, nil
					}
					stdout, stderr := newMockStdoutStderr()
					o := Run(context.Background(), Spec{
						AgentName:    "test-agent",
						Prompt:       "Test temperature presence",
						Stdin:        strings.NewReader(""),
						StreamWriter: stdout,
						Stderr:       stderr,
						Stream:       mode.stream,
						Construct:    newProvider,
					})
					if o.Cause != CauseOK {
						t.Fatalf("run() error = %v", o.Err)
					}
					if len(prov.requests) != 1 {
						t.Fatalf("got %d requests, want 1", len(prov.requests))
					}
					req := prov.requests[0]
					if req.Temperature != tt.want || req.TemperatureSet != tt.wantSet {
						t.Errorf("Request temperature = %g, set = %t, want %g, %t", req.Temperature, req.TemperatureSet, tt.want, tt.wantSet)
					}
				})
			}
		})
	}
}

func TestRun_SingleShot_CacheTokens(t *testing.T) {
	prov := newScriptedProvider(&provider.Response{Content: "Hello with cache", Model: "claude-sonnet-4-20250514", StopReason: "end_turn", InputTokens: 10, OutputTokens: 5, CacheReadTokens: 8, CacheWriteTokens: 2})

	setupTestEnv(t,
		`[providers.anthropic]
api_key = "fake-key"
`,
		"test-agent",
		`name = "test-agent"
model = "anthropic/claude-sonnet-4-20250514"
`,
	)

	stdout, stderr := newMockStdoutStderr()

	spec := Spec{
		AgentName:    "test-agent",
		StreamWriter: stdout,
		Stderr:       stderr,
		Construct:    constructing(prov),
	}

	o := Run(context.Background(), spec)
	if o.Cause != CauseOK {
		t.Fatalf("Run() error = %v", o.Err)
	}

	if o.CacheReadTokens != 8 {
		t.Errorf("CacheReadTokens = %d, want 8", o.CacheReadTokens)
	}
	if o.CacheWriteTokens != 2 {
		t.Errorf("CacheWriteTokens = %d, want 2", o.CacheWriteTokens)
	}
}

func TestRun_PreBuiltMessages_Streaming(t *testing.T) {
	prov := &scriptedStreamProvider{scriptedProvider: *newScriptedProvider([]provider.StreamEvent{
		{Type: provider.StreamEventText, Text: "Hello from stream with history"},
		{Type: provider.StreamEventDone, StopReason: "end_turn", InputTokens: 10, OutputTokens: 5},
	})}

	setupTestEnv(t,
		`[providers.anthropic]
api_key = "fake-key"
`,
		"test-agent",
		`name = "test-agent"
model = "anthropic/claude-sonnet-4-20250514"
stream = true
`,
	)

	stdout, stderr := newMockStdoutStderr()

	spec := Spec{
		AgentName:    "test-agent",
		StreamWriter: stdout,
		Stderr:       stderr,
		Messages: []provider.Message{
			{Role: "user", Content: "Prior context"},
		},
		Construct: constructing(prov),
	}

	o := Run(context.Background(), spec)
	if o.Cause != CauseOK {
		t.Fatalf("Run() error = %v", o.Err)
	}
	if o.Text != "Hello from stream with history" {
		t.Errorf("Content = %q, want %q", o.Text, "Hello from stream with history")
	}
	if o.InputTokens != 10 {
		t.Errorf("InputTokens = %d, want 10", o.InputTokens)
	}
	if o.OutputTokens != 5 {
		t.Errorf("OutputTokens = %d, want 5", o.OutputTokens)
	}
}

func TestRun_PreBuiltMessages_SingleShot(t *testing.T) {
	prov := newScriptedProvider(&provider.Response{Content: "Response to pre-built", Model: "claude-sonnet-4-20250514", StopReason: "end_turn", InputTokens: 10, OutputTokens: 5})

	setupTestEnv(t,
		`[providers.anthropic]
api_key = "fake-key"
`,
		"test-agent",
		`name = "test-agent"
model = "anthropic/claude-sonnet-4-20250514"
`,
	)

	stdout, stderr := newMockStdoutStderr()

	spec := Spec{
		AgentName:    "test-agent",
		StreamWriter: stdout,
		Stderr:       stderr,
		Messages: []provider.Message{
			{Role: "user", Content: "Hello from history"},
		},
		Construct: constructing(prov),
	}

	o := Run(context.Background(), spec)
	if o.Cause != CauseOK {
		t.Fatalf("Run() error = %v", o.Err)
	}
	if o.Text != "Response to pre-built" {
		t.Errorf("Content = %q, want %q", o.Text, "Response to pre-built")
	}
}

func TestRun_PreBuiltMessages_EmptySlice_FallsBackToPrompt(t *testing.T) {
	prov := newScriptedProvider(&provider.Response{Content: "Got prompt", Model: "claude-sonnet-4-20250514", StopReason: "end_turn", InputTokens: 10, OutputTokens: 5})

	setupTestEnv(t,
		`[providers.anthropic]
api_key = "fake-key"
`,
		"test-agent",
		`name = "test-agent"
model = "anthropic/claude-sonnet-4-20250514"
`,
	)

	stdout, stderr := newMockStdoutStderr()

	spec := Spec{
		AgentName:    "test-agent",
		Prompt:       "My prompt",
		StreamWriter: stdout,
		Stderr:       stderr,
		Messages:     []provider.Message{}, // empty but non-nil
		Construct:    constructing(prov),
	}

	o := Run(context.Background(), spec)
	if o.Cause != CauseOK {
		t.Fatalf("Run() error = %v", o.Err)
	}
	if o.Text != "Got prompt" {
		t.Errorf("Content = %q, want %q", o.Text, "Got prompt")
	}
}

func TestRun_NilWritersStillStream(t *testing.T) {
	setupTestEnv(t,
		"[providers.anthropic]\napi_key = \"fake-key\"\n",
		"test-agent",
		"name = \"test-agent\"\nmodel = \"anthropic/claude-sonnet-4-20250514\"\n",
	)
	prov := &scriptedStreamProvider{scriptedProvider: *newScriptedProvider([]provider.StreamEvent{
		{Type: provider.StreamEventText, Text: "streamed"},
		{Type: provider.StreamEventDone, StopReason: "end_turn"},
	})}
	o := Run(context.Background(), Spec{
		AgentName: "test-agent",
		Prompt:    "hello",
		Stdin:     strings.NewReader(""),
		Stream:    true,
		Construct: constructing(prov),
	})
	if o.Cause != CauseOK {
		t.Fatalf("Cause = %q, want ok (err %v)", o.Cause, o.Err)
	}
	if got := prov.Streams(); got != 1 {
		t.Errorf("SendStream calls = %d, want 1", got)
	}
	if got := prov.Sends(); got != 0 {
		t.Errorf("Send calls = %d, want 0", got)
	}
	if o.Streamed {
		t.Error("Streamed = true, want false with a nil StreamWriter")
	}
	if o.Text != "streamed" {
		t.Errorf("Text = %q, want streamed", o.Text)
	}
}

func TestRun_MemoryAppend(t *testing.T) {
	prov := newScriptedProvider(&provider.Response{Content: "Remember this", Model: "claude-sonnet-4-20250514", StopReason: "end_turn", InputTokens: 10, OutputTokens: 5})

	tmpDir := setupTestEnv(t,
		`[providers.anthropic]
api_key = "fake-key"
`,
		"test-agent",
		`name = "test-agent"
model = "anthropic/claude-sonnet-4-20250514"

[memory]
enabled = true
`,
	)

	dataDir := filepath.Join(tmpDir, "data")
	t.Setenv("XDG_DATA_HOME", dataDir)

	stdout, stderr := newMockStdoutStderr()

	spec := Spec{
		AgentName:    "test-agent",
		Prompt:       "Test prompt for memory",
		StreamWriter: stdout,
		Stderr:       stderr,
		Construct:    constructing(prov),
	}

	o := Run(context.Background(), spec)
	if o.Cause != CauseOK {
		t.Fatalf("Run() error = %v", o.Err)
	}

	// Check memory file was created
	memPath := filepath.Join(dataDir, "axe", "memory", "test-agent.md")
	data, err := os.ReadFile(memPath)
	if err != nil {
		t.Fatalf("memory file not created: %v", err)
	}
	content := string(data)
	if !strings.Contains(content, "Test prompt for memory") {
		t.Errorf("memory missing task: %q", content)
	}
	if !strings.Contains(content, "Remember this") {
		t.Errorf("memory missing result: %q", content)
	}
}

func TestRun_PreBuiltMessages_MemoryAppend(t *testing.T) {
	prov := newScriptedProvider(&provider.Response{Content: "Stored history", Model: "claude-sonnet-4-20250514", StopReason: "end_turn", InputTokens: 10, OutputTokens: 5})

	tmpDir := setupTestEnv(t,
		`[providers.anthropic]
api_key = "fake-key"
`,
		"test-agent",
		`name = "test-agent"
model = "anthropic/claude-sonnet-4-20250514"

[memory]
enabled = true
`,
	)

	dataDir := filepath.Join(tmpDir, "data")
	t.Setenv("XDG_DATA_HOME", dataDir)

	stdout, stderr := newMockStdoutStderr()

	spec := Spec{
		AgentName:    "test-agent",
		StreamWriter: stdout,
		Stderr:       stderr,
		Messages: []provider.Message{
			{Role: "assistant", Content: "Say hi"},
			{Role: "user", Content: "User task"},
		},
		Construct: constructing(prov),
	}

	o := Run(context.Background(), spec)
	if o.Cause != CauseOK {
		t.Fatalf("Run() error = %v", o.Err)
	}

	memPath := filepath.Join(dataDir, "axe", "memory", "test-agent.md")
	data, err := os.ReadFile(memPath)
	if err != nil {
		t.Fatalf("memory file not created: %v", err)
	}
	content := string(data)
	if !strings.Contains(content, "User task") {
		t.Errorf("memory missing first user message task: %q", content)
	}
	if !strings.Contains(content, "Stored history") {
		t.Errorf("memory missing result: %q", content)
	}
}

func TestRun_PreBuiltMessages_MemoryAppend_NoUserMessage(t *testing.T) {
	prov := newScriptedProvider(&provider.Response{Content: "Stored fallback", Model: "claude-sonnet-4-20250514", StopReason: "end_turn", InputTokens: 10, OutputTokens: 5})

	tmpDir := setupTestEnv(t,
		`[providers.anthropic]
api_key = "fake-key"
`,
		"test-agent",
		`name = "test-agent"
model = "anthropic/claude-sonnet-4-20250514"

[memory]
enabled = true
`,
	)

	dataDir := filepath.Join(tmpDir, "data")
	t.Setenv("XDG_DATA_HOME", dataDir)

	stdout, stderr := newMockStdoutStderr()

	spec := Spec{
		AgentName:    "test-agent",
		StreamWriter: stdout,
		Stderr:       stderr,
		Messages: []provider.Message{
			{Role: "assistant", Content: "No user here"},
		},
		Construct: constructing(prov),
	}

	o := Run(context.Background(), spec)
	if o.Cause != CauseOK {
		t.Fatalf("Run() error = %v", o.Err)
	}

	memPath := filepath.Join(dataDir, "axe", "memory", "test-agent.md")
	data, err := os.ReadFile(memPath)
	if err != nil {
		t.Fatalf("memory file not created: %v", err)
	}
	content := string(data)
	if !strings.Contains(content, "(pre-built message history with no user message)") {
		t.Errorf("memory missing fallback task: %q", content)
	}
}
