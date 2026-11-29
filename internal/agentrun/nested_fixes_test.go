package agentrun

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jrswab/axe/internal/config"
	"github.com/jrswab/axe/internal/provider"
	"github.com/jrswab/axe/internal/testutil"
)

// responseFormatOf returns the compacted response_format value of one request
// body and whether the key is present.
func responseFormatOf(t *testing.T, body string) (string, bool) {
	t.Helper()
	var fields map[string]json.RawMessage
	if err := json.Unmarshal([]byte(body), &fields); err != nil {
		t.Fatalf("decode request body: %v", err)
	}
	raw, ok := fields["response_format"]
	if !ok {
		return "", false
	}
	var buf bytes.Buffer
	if err := json.Compact(&buf, raw); err != nil {
		t.Fatalf("compact response_format: %v", err)
	}
	return buf.String(), true
}

// TestCallAgent_ResponseFormat pins that a Nested Run sends its own
// params.response_format exactly as the same TOML sends it at top level (R3).
func TestCallAgent_ResponseFormat(t *testing.T) {
	readFileCall := []testutil.MockToolCall{{ID: "rf-1", Name: "read_file", Input: map[string]string{"path": "missing.txt"}}}
	tests := []struct {
		name    string
		toml    string
		replies func() []testutil.MockLLMResponse
		wantSet bool
	}{
		{
			name:    "json_object",
			toml:    "[params]\nresponse_format = \"json_object\"\n",
			replies: func() []testutil.MockLLMResponse { return []testutil.MockLLMResponse{testutil.OpenAIResponse("{}")} },
			wantSet: true,
		},
		{
			name: "json_schema table",
			toml: "[params.response_format]\ntype = \"json_schema\"\n[params.response_format.schema]\ntype = \"object\"\n",
			replies: func() []testutil.MockLLMResponse {
				return []testutil.MockLLMResponse{testutil.OpenAIResponse("{}")}
			},
			wantSet: true,
		},
		{
			name:    "omitted",
			replies: func() []testutil.MockLLMResponse { return []testutil.MockLLMResponse{testutil.OpenAIResponse("done")} },
		},
		{
			name: "json_object with tools",
			toml: "tools = [\"read_file\"]\n[params]\nresponse_format = \"json_object\"\n",
			replies: func() []testutil.MockLLMResponse {
				return []testutil.MockLLMResponse{
					testutil.OpenAIToolCallResponse("", readFileCall),
					testutil.OpenAIResponse("{}"),
				}
			},
			wantSet: true,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			agentsDir := setupToolTestAgentsDir(t)
			writeToolTestAgent(t, agentsDir, "h", "name = \"h\"\nmodel = \"openai/gpt-4o\"\nworkdir = \""+t.TempDir()+"\"\n"+tc.toml)
			t.Setenv("OPENAI_API_KEY", "test-key")

			topMock := testutil.NewMockLLMServer(t, tc.replies())
			t.Setenv("AXE_OPENAI_BASE_URL", topMock.URL())
			o := Run(context.Background(), Spec{
				AgentName: "h",
				Prompt:    "hello",
				Stdin:     strings.NewReader(""),
				Stderr:    io.Discard,
			})
			if o.Cause != CauseOK {
				t.Fatalf("top-level Cause = %q, want ok (err %v)", o.Cause, o.Err)
			}
			want, wantOK := responseFormatOf(t, topMock.Requests[0].Body)
			if wantOK != tc.wantSet {
				t.Fatalf("top-level response_format present = %v, want %v", wantOK, tc.wantSet)
			}

			nestedMock := testutil.NewMockLLMServer(t, tc.replies())
			t.Setenv("AXE_OPENAI_BASE_URL", nestedMock.URL())
			result := CallAgent(context.Background(), nestedCall("h"), Parent{
				AllowedAgents: []string{"h"},
				MaxDepth:      3,
				GlobalConfig:  &config.GlobalConfig{},
			})
			if result.IsError {
				t.Fatalf("CallAgent() error = %s", result.Content)
			}
			if got, want := nestedMock.RequestCount(), len(tc.replies()); got != want {
				t.Fatalf("nested requests = %d, want %d", got, want)
			}
			for i, r := range nestedMock.Requests {
				got, gotOK := responseFormatOf(t, r.Body)
				if gotOK != wantOK || got != want {
					t.Errorf("nested request %d response_format = (%q, present %v), want (%q, present %v)", i, got, gotOK, want, wantOK)
				}
			}
		})
	}
}

// constructTestConfig carries keys for both providers the D4 tests use.
const constructTestConfig = "[providers.anthropic]\napi_key = \"fake-key\"\n[providers.openai]\napi_key = \"fake-key\"\n"

// closedServerURL returns the URL of an httptest server that is already
// closed, so any real request to it fails.
func closedServerURL(t *testing.T) string {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	srv.Close()
	return srv.URL
}

// TestRun_ConstructReachesNestedRuns pins that Spec.Construct builds the
// providers of Nested Runs too (D4).
func TestRun_ConstructReachesNestedRuns(t *testing.T) {
	setupConstructRun(t, "name = \"c\"\nmodel = \"openai/gpt-4o\"\nsystem_prompt = \"CHILD\"\n")
	t.Setenv("AXE_OPENAI_BASE_URL", closedServerURL(t))

	parentFake := newScriptedProvider(
		&provider.Response{ToolCalls: []provider.ToolCall{nestedCall("c")}, StopReason: "tool_use"},
		&provider.Response{Content: "parent done", StopReason: "end_turn"},
	)
	childFake := newScriptedProvider(&provider.Response{Content: "child text", StopReason: "end_turn"})

	o := Run(context.Background(), Spec{
		AgentName: "p",
		Prompt:    "hello",
		Stdin:     strings.NewReader(""),
		Stderr:    io.Discard,
		Construct: constructByName(map[string]provider.Provider{"anthropic": parentFake, "openai": childFake}),
	})

	if o.Cause != CauseOK {
		t.Fatalf("Cause = %q, want ok (err %v)", o.Cause, o.Err)
	}
	if got := childFake.RequestCount(); got != 1 {
		t.Errorf("child requests = %d, want 1", got)
	}
	reqs := parentFake.Requests()
	if len(reqs) != 2 {
		t.Fatalf("parent requests = %d, want 2", len(reqs))
	}
	last := reqs[1].Messages[len(reqs[1].Messages)-1]
	if last.Role != "tool" || len(last.ToolResults) != 1 {
		t.Fatalf("parent second request last message = %+v, want one tool result", last)
	}
	if r := last.ToolResults[0]; r.IsError || r.Content != "child text" {
		t.Errorf("tool result = {IsError: %v, Content: %q}, want {IsError: false, Content: %q}", r.IsError, r.Content, "child text")
	}
}

// setupConstructRun writes parent "p" (Anthropic, sub-agent "c") and the
// given child TOML under a config that has keys for both providers.
func setupConstructRun(t *testing.T, childTOML string) {
	t.Helper()
	tmpDir := setupTestEnv(t, constructTestConfig, "p", "name = \"p\"\n"+nestedResultModel+"system_prompt = \"PARENT\"\nsub_agents = [\"c\"]\n")
	writeToolTestAgent(t, filepath.Join(tmpDir, "axe", "agents"), "c", childTOML)
}
