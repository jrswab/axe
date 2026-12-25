package provider

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestSendStream_ErrorChunk(t *testing.T) {
	providers := []struct {
		name  string
		model string
		build func(baseURL string) (StreamProvider, error)
	}{
		{"openai", "gpt-4o", func(u string) (StreamProvider, error) { return NewOpenAI("key", WithOpenAIBaseURL(u)) }},
		{"openrouter", "openai/gpt-4o", func(u string) (StreamProvider, error) { return NewOpenRouter("key", WithOpenRouterBaseURL(u)) }},
		{"opencode", "kimi-k2", func(u string) (StreamProvider, error) { return NewOpenCode("key", WithOpenCodeBaseURL(u)) }},
	}
	chunks := []struct {
		name     string
		data     string
		category ErrorCategory
		status   int
		message  string
	}{
		{"numeric code", `{"error":{"message":"slow down","code":429}}`, ErrCategoryRateLimit, 429, "slow down"},
		{"numeric code as string", `{"error":{"message":"bad key","code":"401"}}`, ErrCategoryAuth, 401, "bad key"},
		{"numeric code with exponent", `{"error":{"message":"bad request","code":4e2}}`, ErrCategoryBadRequest, 400, "bad request"},
		{"fractional code", `{"error":{"message":"odd","code":429.5}}`, ErrCategoryServer, 0, "odd"},
		{"code out of range", `{"error":{"message":"odd","code":200}}`, ErrCategoryServer, 0, "odd"},
		{"null code", `{"error":{"message":"odd","code":null}}`, ErrCategoryServer, 0, "odd"},
		{"named code", `{"error":{"message":"The server had an error","type":"server_error","code":"server_error"}}`, ErrCategoryServer, 0, "The server had an error"},
		{"with choices", `{"error":{"code":502,"message":"upstream disconnected"},"choices":[{"index":0,"delta":{"content":""},"finish_reason":"error"}]}`, ErrCategoryServer, 502, "upstream disconnected"},
		{"plain string", `{"error":"overloaded"}`, ErrCategoryServer, 0, "overloaded"},
		{"no message", `{"error":{}}`, ErrCategoryServer, 0, "unknown stream error"},
	}

	for _, p := range providers {
		for _, c := range chunks {
			t.Run(p.name+"/"+c.name, func(t *testing.T) {
				stream := openTestStream(t, p.build, p.model,
					`{"choices":[{"index":0,"delta":{"content":"Partial"}}]}`, c.data)

				ev, err := stream.Next()
				if err != nil || ev.Type != StreamEventText || ev.Text != "Partial" {
					t.Fatalf("first event = %+v, %v; want the partial text", ev, err)
				}

				_, err = stream.Next()
				var provErr *ProviderError
				if !errors.As(err, &provErr) {
					t.Fatalf("error = %v, want *ProviderError", err)
				}
				if provErr.Category != c.category || provErr.Status != c.status || provErr.Message != c.message {
					t.Errorf("got (%q, %d, %q), want (%q, %d, %q)",
						provErr.Category, provErr.Status, provErr.Message, c.category, c.status, c.message)
				}
			})
		}

		t.Run(p.name+"/null error is ignored", func(t *testing.T) {
			stream := openTestStream(t, p.build, p.model,
				`{"error":null,"choices":[{"index":0,"delta":{"content":"Hello"}}]}`,
				`{"error":null,"choices":[{"index":0,"delta":{},"finish_reason":"stop"}]}`, `[DONE]`)

			var text string
			for {
				ev, err := stream.Next()
				if err == io.EOF {
					break
				}
				if err != nil {
					t.Fatalf("unexpected error: %v", err)
				}
				text += ev.Text
			}
			if text != "Hello" {
				t.Errorf("text = %q, want %q", text, "Hello")
			}
		})
	}
}

func openTestStream(t *testing.T, build func(string) (StreamProvider, error), model string, data ...string) *EventStream {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		for _, d := range data {
			_, _ = io.WriteString(w, "data: "+d+"\n\n")
		}
	}))
	t.Cleanup(server.Close)

	p, err := build(server.URL)
	if err != nil {
		t.Fatalf("failed to build provider: %v", err)
	}
	stream, err := p.SendStream(context.Background(), &Request{
		Model:    model,
		Messages: []Message{{Role: "user", Content: "hi"}},
	})
	if err != nil {
		t.Fatalf("SendStream: %v", err)
	}
	t.Cleanup(func() { _ = stream.Close() })
	return stream
}
