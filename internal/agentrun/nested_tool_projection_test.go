package agentrun

import (
	"bytes"
	"strings"
	"testing"
)

// TestFailureResult_ToolResolveConfigDetail pins R6/T5.1: a config failure
// whose detail is the defensive tool-resolve failure projects through the S1
// projection to exactly the D1 line with the config advice — the same shape
// the tool-resolve path (internal/agentrun/nested.go, Resolve error branch)
// will produce once routed through the projection.
//
// Public inputs never reach the tool-resolve path: TOML validation rejects
// unknown tools before it (internal/agent/agent_test.go:941), and the
// registry is constructed inside runNested with no injection seam, so this is
// the narrowest level that can reach it. The review confirms the resolve
// failure produces such a failure and no bare result.
func TestFailureResult_ToolResolveConfigDetail(t *testing.T) {
	detail := `failed to resolve tools for agent "h": unknown tool "does_not_exist"`
	callID := "resolve-1"

	var stderr bytes.Buffer
	opts := Parent{Verbose: true, Stderr: &stderr}
	result := failureResult(callID, "h", CauseConfig, detail, "", opts)

	wantContent := `Error: sub-agent "h" failed (cause: config) - ` + detail + `. Retrying will not succeed; proceed without this result.`
	if result.IsError != true {
		t.Errorf("IsError = false, want true (content %q)", result.Content)
	}
	if result.Content != wantContent {
		t.Errorf("Content = %q\nwant %q", result.Content, wantContent)
	}
	if result.CallID != callID {
		t.Errorf("CallID = %q, want %q", result.CallID, callID)
	}
	if strings.Contains(result.Content, "Partial result:") {
		t.Errorf("Content = %q, want no Partial result: block", result.Content)
	}

	wantDiagnostic := `[sub-agent] "h" failed (cause: config): ` + detail + "\n"
	if got := stderr.String(); got != wantDiagnostic {
		t.Errorf("stderr = %q, want exactly %q (one diagnostic, no Calling line)", got, wantDiagnostic)
	}
}

// TestResolveConfiguredTools_UnknownTool pins R6/T5.1 at the extracted private
// tool-resolution boundary with a real registry (NewRegistry + RegisterAll):
// an unknown config name resolves to nil tools and a config Failure whose
// message is the exact resolve detail, so the failure routes through the
// common projection instead of a bare result.
func TestResolveConfiguredTools_UnknownTool(t *testing.T) {
	registry, tools, failure := resolveConfiguredTools("h", []string{"does_not_exist"})
	if registry == nil {
		t.Fatal("registry = nil, want a real registry")
	}
	if !registry.Has("read_file") {
		t.Errorf("registry missing read_file, want a real registered registry")
	}
	if tools != nil {
		t.Errorf("tools = %v, want nil on failure", tools)
	}
	if failure == nil {
		t.Fatal("failure = nil, want a config Failure")
	}
	if failure.Cause != CauseConfig {
		t.Errorf("failure.Cause = %s, want config", failure.Cause)
	}
	want := `failed to resolve tools for agent "h": unknown tool "does_not_exist"`
	if failure.Error() != want {
		t.Errorf("failure.Error() = %q, want %q", failure.Error(), want)
	}
}
