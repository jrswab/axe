package provider

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// connectGateway builds an OpenAI-compatible gateway through its provider
// table row.
func connectGateway(name, apiKey, baseURL string) (StreamProvider, error) {
	p, err := Connect(Settings{Provider: name, APIKey: apiKey, BaseURL: baseURL})
	if err != nil {
		return nil, err
	}
	sp, ok := p.(StreamProvider)
	if !ok {
		return nil, fmt.Errorf("%s provider %T does not support streaming", name, p)
	}
	return sp, nil
}

// TestGatewayRows covers every OpenAI-compatible gateway row: its default
// URL, a base-URL override, its exact missing-key error and streaming.
func TestGatewayRows(t *testing.T) {
	gateways := []struct {
		name       string
		defaultURL string
		missingKey string
	}{
		{name: "atlascloud", defaultURL: "https://api.atlascloud.ai/v1", missingKey: "Atlas Cloud API key is required; set ATLASCLOUD_API_KEY"},
		{name: "cheaperinference", defaultURL: "https://api.cheaperinference.com/v1", missingKey: "Cheaper Inference API key is required; set CHEAPER_INFERENCE_API_KEY"},
		{name: "morse", defaultURL: "https://inference.trymorse.ai/v1", missingKey: "Morse API key is required; set MORSE_API_KEY"},
		{name: "runcrate", defaultURL: "https://api.runcrate.ai/v1", missingKey: "Runcrate API key is required; set RUNCRATE_API_KEY"},
		{name: "standardcompute", defaultURL: "https://api.stdcmpt.com/v1", missingKey: "Standard Compute API key is required; set STANDARDCOMPUTE_API_KEY"},
		{name: "llmtr", defaultURL: "https://llmtr.com/v1", missingKey: "LLMTR API key is required; set LLMTR_API_KEY"},
		{name: "trustedrouter", defaultURL: "https://api.trustedrouter.com/v1", missingKey: "TrustedRouter API key is required; set TRUSTEDROUTER_API_KEY"},
	}

	// Every gateway row in the table must have an entry above.
	listed := map[string]bool{}
	for _, gw := range gateways {
		listed[gw.name] = true
	}
	for _, row := range providerTable {
		if row.gateway != listed[row.name] {
			t.Errorf("provider table gateway row %q: gateway = %t, listed in TestGatewayRows = %t", row.name, row.gateway, listed[row.name])
		}
	}

	for _, gw := range gateways {
		t.Run(gw.name, func(t *testing.T) {
			for _, tt := range []struct {
				name    string
				baseURL string
				want    string
			}{
				{name: "default base URL", want: gw.defaultURL},
				{name: "custom base URL", baseURL: "https://example.com/v1", want: "https://example.com/v1"},
			} {
				t.Run(tt.name, func(t *testing.T) {
					p, err := connectGateway(gw.name, "test-key", tt.baseURL)
					if err != nil {
						t.Fatalf("unexpected error: %v", err)
					}
					openAI, ok := p.(*OpenAI)
					if !ok {
						t.Fatalf("provider type = %T, want *OpenAI", p)
					}
					if openAI.baseURL != tt.want {
						t.Errorf("baseURL = %q, want %q", openAI.baseURL, tt.want)
					}
				})
			}

			t.Run("missing API key", func(t *testing.T) {
				p, err := connectGateway(gw.name, "", "")
				if p != nil {
					t.Errorf("provider = %T, want nil", p)
				}
				var providerErr *ProviderError
				if !errors.As(err, &providerErr) {
					t.Fatalf("expected ProviderError, got %T: %v", err, err)
				}
				if providerErr.Category != ErrCategoryAuth {
					t.Errorf("error category = %q, want %q", providerErr.Category, ErrCategoryAuth)
				}
				if providerErr.Message != gw.missingKey {
					t.Errorf("error message = %q, want %q", providerErr.Message, gw.missingKey)
				}
			})
		})
	}
}

func TestAtlasCloud_ReasoningEffort(t *testing.T) {
	for _, method := range []struct {
		name     string
		isStream bool
	}{
		{name: "Send"},
		{name: "SendStream", isStream: true},
	} {
		t.Run(method.name, func(t *testing.T) {
			for _, tt := range []struct {
				name   string
				effort string
			}{
				{name: "empty"},
				{name: "low", effort: "low"},
			} {
				t.Run(tt.name, func(t *testing.T) {
					var gotBody []byte
					server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
						gotBody, _ = io.ReadAll(r.Body)
						if method.isStream {
							w.Header().Set("Content-Type", "text/event-stream")
							_, _ = w.Write([]byte("data: [DONE]\n\n"))
							return
						}
						_ = json.NewEncoder(w).Encode(map[string]interface{}{
							"model":   "test-model",
							"choices": []map[string]interface{}{{"message": map[string]string{"content": "ok"}, "finish_reason": "stop"}},
							"usage":   map[string]int{"prompt_tokens": 1, "completion_tokens": 1},
						})
					}))
					defer server.Close()

					provider, err := connectGateway("atlascloud", "test-key", server.URL)
					if err != nil {
						t.Fatalf("unexpected error: %v", err)
					}
					req := &Request{
						Model:           "test-model",
						Messages:        []Message{{Role: "user", Content: "Hi"}},
						ReasoningEffort: tt.effort,
					}
					if method.isStream {
						stream, err := provider.SendStream(context.Background(), req)
						if err != nil {
							t.Fatalf("unexpected error: %v", err)
						}
						defer func() { _ = stream.Close() }()
					} else if _, err := provider.Send(context.Background(), req); err != nil {
						t.Fatalf("unexpected error: %v", err)
					}

					var body map[string]interface{}
					if err := json.Unmarshal(gotBody, &body); err != nil {
						t.Fatalf("failed to parse request body: %v", err)
					}
					effort, hasEffort := body["reasoning_effort"]
					if tt.effort == "" {
						if hasEffort {
							t.Error("expected reasoning_effort to be omitted when empty")
						}
					} else {
						if effort != tt.effort {
							t.Errorf("reasoning_effort = %v, want %q", effort, tt.effort)
						}
						if !strings.Contains(string(gotBody), `"reasoning_effort":"low"`) {
							t.Errorf("raw body does not contain reasoning_effort low: %s", gotBody)
						}
					}
					if _, ok := body["reasoning"]; ok {
						t.Error("request body should not contain a nested reasoning object")
					}
				})
			}
		})
	}
}

func TestAtlasCloud_TemperaturePresence(t *testing.T) {
	for _, method := range []struct {
		name     string
		isStream bool
	}{
		{name: "Send"},
		{name: "SendStream", isStream: true},
	} {
		t.Run(method.name, func(t *testing.T) {
			for _, tt := range []struct {
				name    string
				set     bool
				wantRaw string
			}{
				{name: "explicit zero", set: true, wantRaw: "0"},
				{name: "unset"},
			} {
				t.Run(tt.name, func(t *testing.T) {
					var gotBody []byte
					server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
						gotBody, _ = io.ReadAll(r.Body)
						if method.isStream {
							w.Header().Set("Content-Type", "text/event-stream")
							_, _ = w.Write([]byte("data: [DONE]\n\n"))
							return
						}
						_ = json.NewEncoder(w).Encode(map[string]interface{}{
							"model":   "test-model",
							"choices": []map[string]interface{}{{"message": map[string]string{"content": "ok"}, "finish_reason": "stop"}},
							"usage":   map[string]int{"prompt_tokens": 1, "completion_tokens": 1},
						})
					}))
					defer server.Close()

					provider, err := connectGateway("atlascloud", "test-key", server.URL)
					if err != nil {
						t.Fatalf("unexpected error: %v", err)
					}
					req := &Request{
						Model:          "test-model",
						Messages:       []Message{{Role: "user", Content: "Hi"}},
						TemperatureSet: tt.set,
					}
					if method.isStream {
						stream, err := provider.SendStream(context.Background(), req)
						if err != nil {
							t.Fatalf("unexpected error: %v", err)
						}
						defer func() { _ = stream.Close() }()
					} else if _, err := provider.Send(context.Background(), req); err != nil {
						t.Fatalf("unexpected error: %v", err)
					}

					var body map[string]json.RawMessage
					if err := json.Unmarshal(gotBody, &body); err != nil {
						t.Fatalf("failed to parse request body: %v", err)
					}
					if got := string(body["temperature"]); got != tt.wantRaw {
						t.Errorf("temperature = %q, want %q", got, tt.wantRaw)
					}
				})
			}
		})
	}
}

func TestRuncrate_ChatCompletionsRequest(t *testing.T) {
	for _, method := range []struct {
		name     string
		isStream bool
	}{
		{name: "Send"},
		{name: "SendStream", isStream: true},
	} {
		t.Run(method.name, func(t *testing.T) {
			var gotPath, gotAuth string
			var gotBody []byte
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				gotPath = r.URL.Path
				gotAuth = r.Header.Get("Authorization")
				gotBody, _ = io.ReadAll(r.Body)
				if method.isStream {
					w.Header().Set("Content-Type", "text/event-stream")
					_, _ = w.Write([]byte("data: [DONE]\n\n"))
					return
				}
				_ = json.NewEncoder(w).Encode(map[string]interface{}{
					"model":   "deepseek-ai/DeepSeek-V4.1-Flash",
					"choices": []map[string]interface{}{{"message": map[string]string{"content": "ok"}, "finish_reason": "stop"}},
					"usage":   map[string]int{"prompt_tokens": 1, "completion_tokens": 1},
				})
			}))
			defer server.Close()

			provider, err := connectGateway("runcrate", "test-key", server.URL+"/v1")
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			req := &Request{
				Model:    "deepseek-ai/DeepSeek-V4.1-Flash",
				Messages: []Message{{Role: "user", Content: "Hi"}},
			}
			if method.isStream {
				stream, err := provider.SendStream(context.Background(), req)
				if err != nil {
					t.Fatalf("unexpected error: %v", err)
				}
				defer func() { _ = stream.Close() }()
			} else {
				resp, err := provider.Send(context.Background(), req)
				if err != nil {
					t.Fatalf("unexpected error: %v", err)
				}
				if resp.Content != "ok" {
					t.Errorf("content = %q, want ok", resp.Content)
				}
			}

			if gotPath != "/v1/chat/completions" {
				t.Errorf("path = %q, want /v1/chat/completions", gotPath)
			}
			if gotAuth != "Bearer test-key" {
				t.Errorf("Authorization = %q, want Bearer test-key", gotAuth)
			}
			var body map[string]interface{}
			if err := json.Unmarshal(gotBody, &body); err != nil {
				t.Fatalf("failed to parse request body: %v", err)
			}
			if body["model"] != "deepseek-ai/DeepSeek-V4.1-Flash" {
				t.Errorf("model = %v, want deepseek-ai/DeepSeek-V4.1-Flash", body["model"])
			}
			if method.isStream && body["stream"] != true {
				t.Errorf("stream = %v, want true", body["stream"])
			}
			if !method.isStream && body["stream"] == true {
				t.Error("non-streaming request must not set stream to true")
			}
		})
	}
}
