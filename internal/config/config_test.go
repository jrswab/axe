package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLoad_FileNotFound(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", tmp)

	cfg, err := Load()
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if cfg.Providers == nil {
		t.Fatal("expected non-nil Providers map")
	}
	if len(cfg.Providers) != 0 {
		t.Fatalf("expected empty Providers map, got %d entries", len(cfg.Providers))
	}
}

// writeConfigTOML is a test helper that creates the axe config directory and writes
// a config.toml with the given content. It calls t.Fatal on any filesystem error.
func writeConfigTOML(t *testing.T, tmpDir, content string) {
	t.Helper()
	axeDir := filepath.Join(tmpDir, "axe")
	if err := os.MkdirAll(axeDir, 0755); err != nil {
		t.Fatalf("failed to create config dir: %v", err)
	}
	if err := os.WriteFile(filepath.Join(axeDir, "config.toml"), []byte(content), 0644); err != nil {
		t.Fatalf("failed to write config.toml: %v", err)
	}
}

func TestLoad_EmptyFile(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", tmp)

	writeConfigTOML(t, tmp, "")

	cfg, err := Load()
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if len(cfg.Providers) != 0 {
		t.Fatalf("expected empty Providers map, got %d entries", len(cfg.Providers))
	}
}

func TestLoad_ValidConfig(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", tmp)

	writeConfigTOML(t, tmp, `
[providers.anthropic]
api_key = "sk-ant-test"
base_url = "https://custom.anthropic.com"

[providers.openai]
api_key = "sk-openai-test"

[providers.ollama]
base_url = "http://myhost:11434"
`)

	cfg, err := Load()
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if len(cfg.Providers) != 3 {
		t.Fatalf("expected 3 providers, got %d", len(cfg.Providers))
	}
	if cfg.Providers["anthropic"].APIKey != "sk-ant-test" {
		t.Errorf("expected anthropic api_key 'sk-ant-test', got %q", cfg.Providers["anthropic"].APIKey)
	}
	if cfg.Providers["anthropic"].BaseURL != "https://custom.anthropic.com" {
		t.Errorf("expected anthropic base_url, got %q", cfg.Providers["anthropic"].BaseURL)
	}
	if cfg.Providers["openai"].APIKey != "sk-openai-test" {
		t.Errorf("expected openai api_key, got %q", cfg.Providers["openai"].APIKey)
	}
	if cfg.Providers["ollama"].BaseURL != "http://myhost:11434" {
		t.Errorf("expected ollama base_url, got %q", cfg.Providers["ollama"].BaseURL)
	}
}

func TestLoad_MalformedTOML(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", tmp)

	writeConfigTOML(t, tmp, "[invalid toml\nblah blah")

	_, err := Load()
	if err == nil {
		t.Fatal("expected error for malformed TOML")
	}
	if got := err.Error(); !strings.Contains(got, "failed to parse config file") {
		t.Errorf("expected error to contain 'failed to parse config file', got %q", got)
	}
}

func TestLoad_PartialConfig(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", tmp)

	writeConfigTOML(t, tmp, `
[providers.openai]
api_key = "sk-partial"
`)

	cfg, err := Load()
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if len(cfg.Providers) != 1 {
		t.Fatalf("expected 1 provider, got %d", len(cfg.Providers))
	}
	if _, ok := cfg.Providers["openai"]; !ok {
		t.Error("expected openai provider in map")
	}
	if _, ok := cfg.Providers["anthropic"]; ok {
		t.Error("did not expect anthropic provider in map")
	}
}
