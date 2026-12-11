package tool

import (
	"context"
	"strings"
	"testing"

	"github.com/jrswab/axe/internal/agent"
	"github.com/jrswab/axe/internal/emptyreply"
	"github.com/jrswab/axe/internal/provider"
)

// scriptedProvider answers each Send with the next response and records the
// requests it was sent.
type scriptedProvider struct {
	responses []*provider.Response
	sent      []provider.Request
}

func (p *scriptedProvider) Send(_ context.Context, req *provider.Request) (*provider.Response, error) {
	cp := *req
	cp.Messages = append([]provider.Message(nil), req.Messages...)
	p.sent = append(p.sent, cp)
	r := p.responses[0]
	p.responses = p.responses[1:]
	return r, nil
}

func TestSubAgentLoop_EmptyReply(t *testing.T) {
	cut := &provider.Response{StopReason: "length"}
	answer := &provider.Response{Content: "ok", StopReason: "stop"}
	tests := []struct {
		name      string
		retries   int
		responses []*provider.Response
		wantText  string
		wantErr   string
		wantSends int
	}{
		{name: "off keeps the empty reply", retries: 0, responses: []*provider.Response{cut}, wantSends: 1},
		{name: "retry recovers", retries: 1, responses: []*provider.Response{cut, answer}, wantText: "ok", wantSends: 2},
		{name: "spent retries fail", retries: 1, responses: []*provider.Response{cut, cut}, wantErr: "cut off at its token limit", wantSends: 2},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			prov := &scriptedProvider{responses: tt.responses}
			req := &provider.Request{Messages: []provider.Message{{Role: "user", Content: "task"}}}
			cfg := &agent.AgentConfig{Name: "sub", Params: agent.ParamsConfig{EmptyReplyRetries: tt.retries}}
			resp, err := runConversationLoop(context.Background(), prov, req, cfg, nil, 0, ExecuteOptions{}, t.TempDir())
			if len(prov.sent) != tt.wantSends {
				t.Fatalf("sends = %d, want %d", len(prov.sent), tt.wantSends)
			}
			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("err = %v, want %q", err, tt.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("err = %v", err)
			}
			if resp.Content != tt.wantText {
				t.Fatalf("content = %q, want %q", resp.Content, tt.wantText)
			}
			if tt.wantSends == 2 {
				retry := prov.sent[1]
				if last := retry.Messages[len(retry.Messages)-1]; last.Content != emptyreply.Nudge {
					t.Errorf("retry's last message = %+v, want the nudge", last)
				}
				if retry.MaxTokens != emptyreply.DefaultMaxTokens {
					t.Errorf("retry MaxTokens = %d, want %d", retry.MaxTokens, emptyreply.DefaultMaxTokens)
				}
			}
		})
	}
}
