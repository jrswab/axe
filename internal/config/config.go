package config

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/BurntSushi/toml"
	"github.com/jrswab/axe/internal/xdg"
)

// ProviderConfig holds per-provider settings from config.toml.
type ProviderConfig struct {
	APIKey     string `toml:"api_key"`
	BaseURL    string `toml:"base_url"`
	Region     string `toml:"region"`
	Referer    string `toml:"referer"`
	Title      string `toml:"title"`
	Categories string `toml:"categories"`
}

// GlobalConfig represents the parsed global config file.
type GlobalConfig struct {
	Providers map[string]ProviderConfig `toml:"providers"`
}

// Load reads and parses the global config file at $XDG_CONFIG_HOME/axe/config.toml.
// If the file does not exist, it returns a valid GlobalConfig with an empty Providers map.
func Load() (*GlobalConfig, error) {
	configDir, err := xdg.GetConfigDir()
	if err != nil {
		return nil, fmt.Errorf("failed to read config file: %w", err)
	}

	path := filepath.Join(configDir, "config.toml")

	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return &GlobalConfig{Providers: map[string]ProviderConfig{}}, nil
		}
		return nil, fmt.Errorf("failed to read config file: %w", err)
	}

	var cfg GlobalConfig
	if err := toml.Unmarshal(data, &cfg); err != nil {
		return nil, fmt.Errorf("failed to parse config file: %w", err)
	}

	if cfg.Providers == nil {
		cfg.Providers = map[string]ProviderConfig{}
	}

	return &cfg, nil
}
