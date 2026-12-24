package runner

import (
	"context"
	"encoding/json"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/jrswab/axe/internal/budget"
	"github.com/jrswab/axe/internal/config"
	"github.com/jrswab/axe/internal/provider"
	"github.com/jrswab/axe/internal/tool"
)

// The Nested Outcome carries a closed cause: ok | ceiling | config | runtime |
// cancelled. The call_agent adapter projects the cause onto the tool result so
// the parent model can tell a token-ceiling stop from a config error, a
// runtime failure and a cancellation.

const causeHelperTOML = `name = "helper"
model = "anthropic/claude-sonnet-4-20250514"
max_turns = 5
tools = ["list_directory"]
`

// TestNested_OutcomeCauseProjection pins the projection of every cause in the
// closed set onto the call_agent tool result, including all four ceiling
// paths: a budget spent before the first call, a budget spent during a turn,
// the depth limit and the per-level deadline. It also pins that nestedCause
// unwraps: a deadline or cancellation wrapped in a *provider.ProviderError or
// a *RuntimeError still classifies as its unwrapped cause.
func TestNested_OutcomeCauseProjection(t *testing.T) {
	tests := []struct {
		name      string
		cause     string // the closed cause the case must project; "ok" for success
		arguments map[string]string
		replies   []seamReply
		// arrange configures the provider and the Ceiling before the call.
		arrange func(t *testing.T, prov *seamProvider, ctx context.Context, cancel context.CancelFunc) ceiling
		// wantContent is the exact expected tool-result content when the case
		// fully determines it; wantContains lists substrings otherwise.
		wantContent  string
		wantContains []string
	}{
		{
			name:        "ok returns the final text unwrapped",
			cause:       "ok",
			arguments:   map[string]string{"agent": "helper", "task": "do something"},
			replies:     []seamReply{textReply("final text")},
			wantContent: "final text",
		},
		{
			name:      "ceiling from a budget spent before the first call",
			cause:     "ceiling",
			arguments: map[string]string{"agent": "helper", "task": "do something"},
			arrange: func(_ *testing.T, _ *seamProvider, _ context.Context, _ context.CancelFunc) ceiling {
				tracker := budget.New(10)
				tracker.Add(10, 0)
				return ceiling{budget: tracker, maxDepth: 3}
			},
			wantContent: `Error [ceiling]: sub-agent "helper" failed - budget exceeded before first LLM call. You may retry or proceed without this result.`,
		},
		{
			name:      "ceiling from a budget spent during a turn keeps the partial text",
			cause:     "ceiling",
			arguments: map[string]string{"agent": "helper", "task": "do something"},
			replies: []seamReply{{resp: &provider.Response{
				Content:     "partial text",
				StopReason:  "tool_use",
				ToolCalls:   []provider.ToolCall{{ID: "tool_1", Name: "list_directory", Arguments: map[string]string{"path": "."}}},
				InputTokens: 10,
				// OutputTokens below spend the 20-token budget in one turn.
				OutputTokens: 10,
			}}},
			arrange: func(_ *testing.T, _ *seamProvider, _ context.Context, _ context.CancelFunc) ceiling {
				return ceiling{budget: budget.New(20), maxDepth: 3}
			},
			wantContains: []string{
				"Error [ceiling]:",
				"budget exceeded: used 20 of 20 tokens",
				"Partial result:\npartial text",
			},
		},
		{
			name:      "ceiling from the depth limit",
			cause:     "ceiling",
			arguments: map[string]string{"agent": "helper", "task": "do something"},
			arrange: func(_ *testing.T, _ *seamProvider, _ context.Context, _ context.CancelFunc) ceiling {
				return ceiling{depth: 4, maxDepth: 3}
			},
			wantContent: `Error [ceiling]: sub-agent "helper" failed - maximum sub-agent depth (3) reached. You may retry or proceed without this result.`,
		},
		{
			name:      "ceiling from the per-level deadline",
			cause:     "ceiling",
			arguments: map[string]string{"agent": "helper", "task": "do something"},
			arrange: func(_ *testing.T, prov *seamProvider, _ context.Context, _ context.CancelFunc) ceiling {
				prov.send = func(ctx context.Context, _ *provider.Request) (*provider.Response, error) {
					<-ctx.Done()
					return nil, ctx.Err()
				}
				return ceiling{timeout: 50 * time.Millisecond, maxDepth: 3}
			},
			wantContains: []string{"Error [ceiling]:", context.DeadlineExceeded.Error()},
		},
		{
			name:        "config from invalid call_agent arguments",
			cause:       "config",
			arguments:   map[string]string{"agent": "helper"},
			wantContent: `Error [config]: "task" argument is required`,
		},
		{
			name:         "config from a sub-agent that fails to load",
			cause:        "config",
			arguments:    map[string]string{"agent": "missing", "task": "do something"},
			wantContains: []string{"Error [config]:", "failed to load agent"},
		},
		{
			name:        "runtime from a provider error",
			cause:       "runtime",
			arguments:   map[string]string{"agent": "helper", "task": "do something"},
			replies:     []seamReply{errReply(&provider.ProviderError{Category: provider.ErrCategoryServer, Status: 500, Message: "Internal server error"})},
			wantContent: `Error [runtime]: sub-agent "helper" failed - server: Internal server error. You may retry or proceed without this result.`,
		},
		{
			name:      "cancelled from a cancelled run context",
			cause:     "cancelled",
			arguments: map[string]string{"agent": "helper", "task": "do something"},
			arrange: func(_ *testing.T, prov *seamProvider, _ context.Context, cancel context.CancelFunc) ceiling {
				cancel()
				prov.send = func(ctx context.Context, _ *provider.Request) (*provider.Response, error) {
					return nil, ctx.Err()
				}
				return ceiling{maxDepth: 3}
			},
			wantContent: `Error [cancelled]: sub-agent "helper" failed - context canceled. You may retry or proceed without this result.`,
		},
		{
			// Providers wrap a spent per-level deadline in a timeout-category
			// ProviderError whose Err is the live context error, the shape the
			// retry decorator's ctxCancelErr and the HTTP providers produce. The
			// sub-agent's default max_retries = 0 passes the error through
			// unmodified, so nestedCause must unwrap *provider.ProviderError
			// itself to classify the deadline as a ceiling.
			name:      "ceiling unwraps a deadline-exceeded provider error",
			cause:     "ceiling",
			arguments: map[string]string{"agent": "helper", "task": "do something"},
			arrange: func(_ *testing.T, prov *seamProvider, _ context.Context, _ context.CancelFunc) ceiling {
				prov.send = func(ctx context.Context, _ *provider.Request) (*provider.Response, error) {
					<-ctx.Done()
					return nil, &provider.ProviderError{Category: provider.ErrCategoryTimeout, Message: ctx.Err().Error(), Err: ctx.Err()}
				}
				return ceiling{timeout: 50 * time.Millisecond, maxDepth: 3}
			},
			wantContent: `Error [ceiling]: sub-agent "helper" failed - timeout: context deadline exceeded. You may retry or proceed without this result.`,
		},
		{
			// The same wrapper shape can carry a cancelled context error:
			// nestedCause must unwrap it to a cancelled cause, not a runtime one.
			name:      "cancelled unwraps a cancelled provider error",
			cause:     "cancelled",
			arguments: map[string]string{"agent": "helper", "task": "do something"},
			arrange: func(_ *testing.T, prov *seamProvider, _ context.Context, cancel context.CancelFunc) ceiling {
				cancel()
				prov.send = func(ctx context.Context, _ *provider.Request) (*provider.Response, error) {
					return nil, &provider.ProviderError{Category: provider.ErrCategoryTimeout, Message: ctx.Err().Error(), Err: ctx.Err()}
				}
				return ceiling{maxDepth: 3}
			},
			wantContent: `Error [cancelled]: sub-agent "helper" failed - timeout: context canceled. You may retry or proceed without this result.`,
		},
		{
			// OpenCode-shaped failure: a timeout-category ProviderError with a
			// nil Err. The per-level deadline is spent, so the run context
			// carries the error: wrapRunCtxErr records it on a *runCtxError so
			// the cause classifies as a ceiling instead of a runtime failure.
			// The projected message is the provider error's own text.
			name:      "ceiling wraps a nil-Err timeout provider error on an expired deadline",
			cause:     "ceiling",
			arguments: map[string]string{"agent": "helper", "task": "do something"},
			arrange: func(_ *testing.T, prov *seamProvider, _ context.Context, _ context.CancelFunc) ceiling {
				prov.send = func(ctx context.Context, _ *provider.Request) (*provider.Response, error) {
					<-ctx.Done()
					return nil, &provider.ProviderError{Category: provider.ErrCategoryTimeout, Message: "timeout"}
				}
				return ceiling{timeout: 50 * time.Millisecond, maxDepth: 3}
			},
			wantContent: `Error [ceiling]: sub-agent "helper" failed - timeout: timeout. You may retry or proceed without this result.`,
		},
		{
			// The same nil-Err wrapper shape on a cancelled context: the run
			// context error is recorded on a *runCtxError, projecting a
			// cancelled cause. The projected message is the provider error's
			// own text.
			name:      "cancelled wraps a nil-Err timeout provider error on a cancelled context",
			cause:     "cancelled",
			arguments: map[string]string{"agent": "helper", "task": "do something"},
			arrange: func(_ *testing.T, prov *seamProvider, _ context.Context, cancel context.CancelFunc) ceiling {
				cancel()
				prov.send = func(ctx context.Context, _ *provider.Request) (*provider.Response, error) {
					return nil, &provider.ProviderError{Category: provider.ErrCategoryTimeout, Message: "timeout"}
				}
				return ceiling{maxDepth: 3}
			},
			wantContent: `Error [cancelled]: sub-agent "helper" failed - timeout: timeout. You may retry or proceed without this result.`,
		},
		{
			// A live context keeps the provider timeout a runtime failure:
			// there is no run-context error to wrap onto it.
			name:        "runtime keeps a nil-Err timeout provider error on a live context",
			cause:       "runtime",
			arguments:   map[string]string{"agent": "helper", "task": "do something"},
			replies:     []seamReply{errReply(&provider.ProviderError{Category: provider.ErrCategoryTimeout, Message: "timeout"})},
			wantContent: `Error [runtime]: sub-agent "helper" failed - timeout: timeout. You may retry or proceed without this result.`,
		},
		{
			// A *RuntimeError wrapping the context error must unwrap the same
			// way: the deadline is a ceiling and the cancellation a cancelled
			// cause, regardless of the wrapper type.
			name:        "ceiling unwraps a deadline-exceeded runtime error",
			cause:       "ceiling",
			arguments:   map[string]string{"agent": "helper", "task": "do something"},
			replies:     []seamReply{errReply(&RuntimeError{Msg: "provider call failed", Err: context.DeadlineExceeded})},
			wantContent: `Error [ceiling]: sub-agent "helper" failed - provider call failed: context deadline exceeded. You may retry or proceed without this result.`,
		},
		{
			name:        "cancelled unwraps a cancelled runtime error",
			cause:       "cancelled",
			arguments:   map[string]string{"agent": "helper", "task": "do something"},
			replies:     []seamReply{errReply(&RuntimeError{Msg: "provider call failed", Err: context.Canceled})},
			wantContent: `Error [cancelled]: sub-agent "helper" failed - provider call failed: context canceled. You may retry or proceed without this result.`,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			nestedAgentEnv(t, "helper", causeHelperTOML)
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			prov := &seamProvider{replies: tt.replies}
			ceil := ceiling{ctx: ctx, maxDepth: 3}
			if tt.arrange != nil {
				ceil = tt.arrange(t, prov, ctx, cancel)
				if ceil.ctx == nil {
					ceil.ctx = ctx
				}
			}
			allowedAgents := []string{"helper"}
			if agent := tt.arguments["agent"]; agent != "" {
				allowedAgents = []string{agent}
			}
			got := executeCallAgent(nestedRun{
				call: provider.ToolCall{
					ID:        "nested-call",
					Name:      tool.CallAgentToolName,
					Arguments: tt.arguments,
				},
				allowedAgents: allowedAgents,
				globalConfig:  &config.GlobalConfig{},
				stderr:        io.Discard,
				newProvider:   nestedSeam(t, prov),
				ceiling:       ceil,
			})
			if got.CallID != "nested-call" {
				t.Errorf("CallID = %q, want %q", got.CallID, "nested-call")
			}
			if tt.cause == "ok" {
				if got.IsError {
					t.Fatalf("expected IsError=false for ok, got %+v", got)
				}
				if got.Content != tt.wantContent {
					t.Errorf("Content = %q, want %q", got.Content, tt.wantContent)
				}
				return
			}
			if !got.IsError {
				t.Fatalf("expected IsError=true for cause %q, got %+v", tt.cause, got)
			}
			wantHeader := "Error [" + tt.cause + "]:"
			if !strings.HasPrefix(got.Content, wantHeader) {
				t.Errorf("Content = %q, want it to start with %q", got.Content, wantHeader)
			}
			if tt.wantContent != "" && got.Content != tt.wantContent {
				t.Errorf("Content = %q, want %q", got.Content, tt.wantContent)
			}
			for _, want := range tt.wantContains {
				if !strings.Contains(got.Content, want) {
					t.Errorf("Content = %q, want it to contain %q", got.Content, want)
				}
			}
		})
	}
}

// TestNested_CauseProjectionLeavesTopLevelAndJSONUnchanged pins the two
// unchanged clauses of the milestone: a top-level Agent Run whose sub-agent
// fails keeps projecting its own final text to stdout and keeps building the
// same Result, and the --json envelope keeps its field names, types and
// meanings. The closed cause changes only the call_agent tool result the
// parent model sees.
func TestNested_CauseProjectionLeavesTopLevelAndJSONUnchanged(t *testing.T) {
	tmpDir := setupTestEnv(t, "[providers.anthropic]\napi_key = \"fake-key\"\n", "json-parent", `name = "json-parent"
model = "anthropic/claude-sonnet-4-20250514"
sub_agents = ["json-child"]
max_turns = 2
`)
	writeNestedAgent(t, tmpDir, "json-child", `name = "json-child"
model = "anthropic/claude-sonnet-4-20250514"
`)
	t.Setenv("ANTHROPIC_API_KEY", "test-key")

	prov := &seamProvider{replies: []seamReply{
		toolReply("Delegating.", provider.ToolCall{ID: "delegate-1", Name: tool.CallAgentToolName, Arguments: map[string]string{"agent": "json-child", "task": "do it"}}),
		errReply(&provider.ProviderError{Category: provider.ErrCategoryServer, Status: 500, Message: "Internal server error"}),
		textReply("parent final"),
	}}
	stdout, stderr := newMockStdoutStderr()
	result, err := run(context.Background(), Options{
		AgentName: "json-parent",
		Prompt:    "go",
		Stdin:     strings.NewReader(""),
		Stdout:    stdout,
		Stderr:    stderr,
		JSON:      true,
	}, nestedSeam(t, prov))
	if err != nil {
		t.Fatalf("run() error = %v; stderr = %s", err, stderr)
	}
	// The top-level run keeps projecting its own final text into the Result.
	if result.Content != "parent final" {
		t.Errorf("result.Content = %q, want the parent's final text", result.Content)
	}
	if result.ToolCalls != 1 {
		t.Errorf("ToolCalls = %d, want 1", result.ToolCalls)
	}
	if len(result.ToolCallDetails) != 1 {
		t.Fatalf("ToolCallDetails = %+v, want one entry", result.ToolCallDetails)
	}
	detail := result.ToolCallDetails[0]
	if detail.Name != tool.CallAgentToolName || !detail.IsError {
		t.Errorf("ToolCallDetail = %+v, want the failed call_agent entry", detail)
	}
	if !strings.Contains(detail.Output, `Error [runtime]: sub-agent "json-child" failed`) {
		t.Errorf("ToolCallDetail.Output = %q, want the projected runtime cause", detail.Output)
	}

	// The --json envelope keeps its field names, types and meanings: the
	// content, tool_calls and tool_call_details fields carry the same shape
	// as before the projection, with the cause inside the output text.
	var envelope map[string]any
	if err := json.Unmarshal(stdout.Bytes(), &envelope); err != nil {
		t.Fatalf("failed to unmarshal the --json envelope: %v", err)
	}
	if envelope["content"] != "parent final" {
		t.Errorf("JSON content = %v, want the parent's final text", envelope["content"])
	}
	if envelope["tool_calls"] != float64(1) {
		t.Errorf("JSON tool_calls = %v, want 1", envelope["tool_calls"])
	}
	details, ok := envelope["tool_call_details"].([]any)
	if !ok || len(details) != 1 {
		t.Fatalf("JSON tool_call_details = %v, want one entry", envelope["tool_call_details"])
	}
	entry, ok := details[0].(map[string]any)
	if !ok {
		t.Fatalf("JSON tool_call_details[0] = %v, want an object", details[0])
	}
	if entry["name"] != tool.CallAgentToolName || entry["is_error"] != true {
		t.Errorf("JSON tool_call_details[0] = %v, want the failed call_agent entry", entry)
	}
	output, ok := entry["output"].(string)
	if !ok || !strings.Contains(output, `Error [runtime]:`) {
		t.Errorf("JSON output = %v, want the projected runtime cause", entry["output"])
	}

	// The parent model receives the failed call_agent result itself, not only
	// the JSON detail.
	requests := prov.Requests()
	if len(requests) != 3 {
		t.Fatalf("provider requests = %d, want 3", len(requests))
	}
	parentResult, ok := toolResultFor(requests[2], "delegate-1")
	if !ok {
		t.Fatal("parent's final request carries no result for delegate-1")
	}
	if !parentResult.IsError || !strings.Contains(parentResult.Content, `Error [runtime]: sub-agent "json-child" failed`) {
		t.Errorf("parent tool result = %+v, want the failed delegate-1 result with the runtime cause", parentResult)
	}

	// Plain-text projection: stdout is exactly the parent's final text.
	textProv := &seamProvider{replies: []seamReply{
		toolReply("Delegating.", provider.ToolCall{ID: "delegate-1", Name: tool.CallAgentToolName, Arguments: map[string]string{"agent": "json-child", "task": "do it"}}),
		errReply(&provider.ProviderError{Category: provider.ErrCategoryServer, Status: 500, Message: "Internal server error"}),
		textReply("parent final"),
	}}
	textStdout, textStderr := newMockStdoutStderr()
	if _, err := run(context.Background(), Options{
		AgentName: "json-parent",
		Prompt:    "go",
		Stdin:     strings.NewReader(""),
		Stdout:    textStdout,
		Stderr:    textStderr,
	}, nestedSeam(t, textProv)); err != nil {
		t.Fatalf("plain-text run() error = %v; stderr = %s", err, textStderr)
	}
	if got := textStdout.String(); got != "parent final" {
		t.Errorf("plain-text stdout = %q, want exactly %q", got, "parent final")
	}
}
