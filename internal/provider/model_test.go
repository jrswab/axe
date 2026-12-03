package provider

import "testing"

func TestParseModel(t *testing.T) {
	tests := []struct {
		name         string
		model        string
		wantProvider string
		wantModel    string
		wantErr      string
	}{
		{name: "empty", model: "", wantErr: `invalid model format "": expected provider/model-name`},
		{name: "slash only", model: "/", wantErr: `invalid model format "/": empty provider`},
		{name: "empty model name", model: "a/", wantErr: `invalid model format "a/": empty model name`},
		{name: "empty provider", model: "/b", wantErr: `invalid model format "/b": empty provider`},
		{name: "extra segment kept in model", model: "anthropic/claude-sonnet-4-20250514/extra", wantProvider: "anthropic", wantModel: "claude-sonnet-4-20250514/extra"},
		{name: "gateway model path", model: "edenai/openai/gpt-4o", wantProvider: "edenai", wantModel: "openai/gpt-4o"},
		{name: "simple", model: "ollama/llama3", wantProvider: "ollama", wantModel: "llama3"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			gotProvider, gotModel, err := ParseModel(tt.model)
			if tt.wantErr != "" {
				if err == nil {
					t.Fatalf("ParseModel(%q) error = nil, want %q", tt.model, tt.wantErr)
				}
				if err.Error() != tt.wantErr {
					t.Fatalf("ParseModel(%q) error = %q, want %q", tt.model, err.Error(), tt.wantErr)
				}
				if gotProvider != "" || gotModel != "" {
					t.Fatalf("ParseModel(%q) = (%q, %q), want empty values on error", tt.model, gotProvider, gotModel)
				}
				return
			}
			if err != nil {
				t.Fatalf("ParseModel(%q) unexpected error: %v", tt.model, err)
			}
			if gotProvider != tt.wantProvider || gotModel != tt.wantModel {
				t.Fatalf("ParseModel(%q) = (%q, %q), want (%q, %q)", tt.model, gotProvider, gotModel, tt.wantProvider, tt.wantModel)
			}
		})
	}
}
