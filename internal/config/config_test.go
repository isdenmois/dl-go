package config

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestDefault_Values verifies the default configuration literal.
func TestDefault_Values(t *testing.T) {
	// arrange
	cfg := Default()

	// act + assert
	require.NotNil(t, cfg)
	assert.Equal(t, "./data", cfg.DataDir)
	assert.Equal(t, "8080", cfg.Port)
	assert.Equal(t, 10.0, cfg.SpeedLimitMBPS)
	assert.Equal(t, 8, cfg.MaxRetries)
	assert.Equal(t, 10000, cfg.RetryBaseDelayMS)
	assert.Equal(t, []float64{3.0, 5.0, 8.0, 10.0}, cfg.SpeedPresets)
}

// TestLoad_NoFile_UsesDefaults verifies Load falls back to defaults when no config file exists.
func TestLoad_NoFile_UsesDefaults(t *testing.T) {
	// arrange
	dir := t.TempDir()

	// act
	cfg, err := Load(dir)

	// assert
	require.NoError(t, err)
	require.NotNil(t, cfg)
	assert.Equal(t, "./data", cfg.DataDir)
	assert.Equal(t, "8080", cfg.Port)
	assert.Equal(t, 10.0, cfg.SpeedLimitMBPS)
}

// TestLoad_JSONFile_MergesWithDefaults verifies JSON values merge over defaults.
func TestLoad_JSONFile_MergesWithDefaults(t *testing.T) {
	// arrange
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "config.json"), []byte(`{"port":"9090"}`), 0644))

	// act
	cfg, err := Load(dir)

	// assert
	require.NoError(t, err)
	assert.Equal(t, "9090", cfg.Port)
	// Untouched fields keep their defaults.
	assert.Equal(t, "./data", cfg.DataDir)
	assert.Equal(t, 10.0, cfg.SpeedLimitMBPS)
	assert.Equal(t, 8, cfg.MaxRetries)
}

// TestLoad_ENVOverrides_JSON verifies ENV variables win over JSON file values.
func TestLoad_ENVOverrides_JSON(t *testing.T) {
	// arrange
	dir := t.TempDir()
	dataDirOverride := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "config.json"), []byte(`{"port":"9090"}`), 0644))
	t.Setenv("PORT", "1234")
	t.Setenv("DL_DATA_DIR", dataDirOverride)

	// act
	cfg, err := Load(dir)

	// assert
	require.NoError(t, err)
	assert.Equal(t, "1234", cfg.Port)
	assert.Equal(t, dataDirOverride, cfg.DataDir)
}

// TestLoad_InvalidJSON_ReturnsError verifies malformed JSON surfaces an error.
func TestLoad_InvalidJSON_ReturnsError(t *testing.T) {
	// arrange
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "config.json"), []byte("not json{"), 0644))

	// act
	cfg, err := Load(dir)

	// assert
	require.Error(t, err)
	assert.Nil(t, cfg)
}

// TestSaveAndLoad_RoundTrip verifies Save writes parseable JSON and Load reads it back.
func TestSaveAndLoad_RoundTrip(t *testing.T) {
	// arrange
	dir := t.TempDir()
	want := Default()
	want.SpeedLimitMBPS = 42

	// act
	require.NoError(t, want.Save(dir))
	got, err := Load(dir)

	// assert
	require.NoError(t, err)
	assert.Equal(t, 42.0, got.SpeedLimitMBPS)
}
