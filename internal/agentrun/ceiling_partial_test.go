package agentrun

import (
	"bytes"
	"strings"
	"testing"
)

// TestFailureResult_CeilingPartial pins the ceiling projection's partial-text
// contract (R4, D4): nonempty partial text — including whitespace-only text —
// renders verbatim after "Partial result:\n", and an empty partial text omits
// the block. It also pins that an empty agent name renders as "".
func TestFailureResult_CeilingPartial(t *testing.T) {
	tests := []struct {
		name        string
		agentName   string
		partialText string
		wantContent string
	}{
		{
			name:        "nonempty partial text",
			agentName:   "h",
			partialText: "reading",
			wantContent: "Error: sub-agent \"h\" failed (cause: ceiling) - budget exceeded. Retrying will not succeed; proceed without this result.\nPartial result:\nreading",
		},
		{
			name:        "whitespace-only partial text renders verbatim",
			agentName:   "h",
			partialText: " \n\t",
			wantContent: "Error: sub-agent \"h\" failed (cause: ceiling) - budget exceeded. Retrying will not succeed; proceed without this result.\nPartial result:\n \n\t",
		},
		{
			name:        "empty partial text omits the block",
			agentName:   "h",
			partialText: "",
			wantContent: "Error: sub-agent \"h\" failed (cause: ceiling) - budget exceeded. Retrying will not succeed; proceed without this result.",
		},
		{
			name:        "empty agent name renders \"\"",
			agentName:   "",
			partialText: "",
			wantContent: "Error: sub-agent \"\" failed (cause: ceiling) - budget exceeded. Retrying will not succeed; proceed without this result.",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var stderr bytes.Buffer
			opts := Parent{Verbose: true, Stderr: &stderr}
			result := failureResult("call-1", tc.agentName, CauseCeiling, "budget exceeded", tc.partialText, opts)
			if !result.IsError {
				t.Errorf("IsError = false, want true")
			}
			if result.Content != tc.wantContent {
				t.Errorf("Content = %q\nwant %q", result.Content, tc.wantContent)
			}
			if strings.Count(stderr.String(), "failed (cause: ceiling)") != 1 {
				t.Errorf("stderr = %q, want exactly one ceiling failure line", stderr.String())
			}
			if tc.partialText == "" && strings.Contains(result.Content, "Partial result:") {
				t.Errorf("Content = %q, want no Partial result: block", result.Content)
			}
		})
	}
}
