package config

import (
	"encoding/json"
	"fmt"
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
// ENV variables override JSON values. A corrupt config.json is moved aside to
// config.json.corrupt (so recovery data survives) and defaults are returned
// along with the error, letting the server start instead of refusing to.
func Load(dataDir string) (*Config, error) {
	cfg := Default()
	var loadErr error

	// Load from JSON file if exists
	configPath := filepath.Join(dataDir, "config.json")
	if data, err := os.ReadFile(configPath); err == nil {
		if err := json.Unmarshal(data, cfg); err != nil {
			loadErr = quarantine(configPath, err)
			cfg = Default() // a partial unmarshal may have touched fields; reset
		}
	}

	// ENV overrides
	if v := os.Getenv("DL_DATA_DIR"); v != "" {
		cfg.DataDir = v
	}
	if v := os.Getenv("PORT"); v != "" {
		cfg.Port = v
	}

	return cfg, loadErr
}

// Save writes configuration to JSON file atomically (temp file + rename), so a
// crash mid-write cannot corrupt the config.
func (c *Config) Save(dataDir string) error {
	configPath := filepath.Join(dataDir, "config.json")
	data, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dataDir, "config.json.tmp-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer func() { _ = os.Remove(tmpName) }() // no-op once the rename succeeded
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Chmod(0o644); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmpName, configPath)
}

// quarantine moves a corrupt file aside so a later Save cannot overwrite the
// only copy of the user's data, and wraps the original parse error.
func quarantine(path string, err error) error {
	backup := path + ".corrupt"
	if rerr := os.Rename(path, backup); rerr != nil {
		return fmt.Errorf("config file is corrupt and could not be moved to %s: %w", backup, err)
	}
	return fmt.Errorf("config file is corrupt, moved to %s: %w", backup, err)
}
