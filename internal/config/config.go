package config

import (
	"encoding/json"
	"os"
	"path/filepath"
)

// Config holds application configuration
type Config struct {
	DataDir          string    `json:"data_dir"`
	Port             string    `json:"port"`
	SpeedLimitMBPS   float64   `json:"speed_limit_mbps"`
	MaxRetries       int       `json:"max_retries"`
	RetryBaseDelayMS int       `json:"retry_base_delay_ms"`
	SpeedPresets     []float64 `json:"speed_presets"`
}

// Default returns the default configuration
func Default() *Config {
	return &Config{
		DataDir:          "./data",
		Port:             "8080",
		SpeedLimitMBPS:   10.0,
		MaxRetries:       8,
		RetryBaseDelayMS: 10000,
		SpeedPresets:     []float64{3.0, 5.0, 8.0, 10.0},
	}
}

// Load reads configuration from ENV and JSON file.
// ENV variables override JSON values.
func Load(dataDir string) (*Config, error) {
	cfg := Default()

	// Load from JSON file if exists
	configPath := filepath.Join(dataDir, "config.json")
	if data, err := os.ReadFile(configPath); err == nil {
		if err := json.Unmarshal(data, cfg); err != nil {
			return nil, err
		}
	}

	// ENV overrides
	if v := os.Getenv("DL_DATA_DIR"); v != "" {
		cfg.DataDir = v
	}
	if v := os.Getenv("DL_PORT"); v != "" {
		cfg.Port = v
	}

	return cfg, nil
}

// Save writes configuration to JSON file
func (c *Config) Save(dataDir string) error {
	configPath := filepath.Join(dataDir, "config.json")
	data, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(configPath, data, 0644)
}
