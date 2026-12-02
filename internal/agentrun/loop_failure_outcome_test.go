package agentrun

import (
	"errors"
	"testing"

	"github.com/jrswab/axe/internal/provider"
)

// TestLoopFailureOutcome pins the S4 helper: a failed turn loop carries the
// last response's text as the Outcome text (D4), and an empty loop yields no
// text.
func TestLoopFailureOutcome(t *testing.T) {
	f := &Failure{Cause: CauseCeiling, Msg: "context deadline exceeded", Err: errors.New("context deadline exceeded")}
	withResp := loopFailureOutcome(loopResult{resp: &provider.Response{Content: "first response"}, failure: f})
	if withResp.Cause != CauseCeiling || withResp.Err != f {
		t.Errorf("Outcome = {Cause: %q, Err: %v}, want ceiling with the loop failure", withResp.Cause, withResp.Err)
	}
	if withResp.Text != "first response" {
		t.Errorf("Text = %q, want the last response's text", withResp.Text)
	}
	noResp := loopFailureOutcome(loopResult{failure: f})
	if noResp.Text != "" {
		t.Errorf("Text = %q, want empty", noResp.Text)
	}
}
