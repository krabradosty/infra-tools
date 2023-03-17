package config

import (
	"context"
	"github.com/stretchr/testify/assert"
	"os"
	"testing"
)

var LoadedConfig = map[string]any{
	"test_map": map[string]any{
		"test_env_sub": "value_test",
		"test_list": []any{
			"cookies",
			"value_test2",
			"some\nvalue\nin\nfile",
		},
	},
}

func setOverrideEnv() {
	_ = os.Setenv("TEST", "value_test")
	_ = os.Setenv("TEST2", "value_test2")
}

func clearOverrideEnv() {
	_ = os.Unsetenv("TEST")
	_ = os.Unsetenv("TEST2")
}

func TestLoadDefault(t *testing.T) {
	ctx := context.Background()

	setOverrideEnv()
	cfg, err := LoadConfig(ctx, "./assets_test/config.yaml")
	assert.Nil(t, err)
	assert.Equal(t, LoadedConfig, cfg.AllSettings())
	cfg, err = LoadConfig(ctx, "./assets_test/config.json")
	assert.Nil(t, err)
	assert.Equal(t, LoadedConfig, cfg.AllSettings())

	clearOverrideEnv()
	_, err = LoadConfig(ctx, "./assets_test/config.yaml")
	assert.NotNil(t, err)
	_, err = LoadConfig(ctx, "./assets_test/config.json")
	assert.NotNil(t, err)
}

func TestLoadFS(t *testing.T) {
	ctx := context.Background()

	setOverrideEnv()
	_ = os.Setenv("CONFIG_FS_PATH", "./assets_test/config.yaml")
	cfg, err := LoadConfig(ctx, "/nonexistent/config.yaml")
	assert.Nil(t, err)
	assert.Equal(t, LoadedConfig, cfg.AllSettings())
	_ = os.Setenv("CONFIG_FS_PATH", "./assets_test/config.json")
	cfg, err = LoadConfig(ctx, "/nonexistent/config.yaml")
	assert.Nil(t, err)
	assert.Equal(t, LoadedConfig, cfg.AllSettings())

	_ = os.Unsetenv("CONFIG_FS_PATH")
	_, err = LoadConfig(ctx, "/nonexistent/config.yaml")
	assert.NotNil(t, err)
	clearOverrideEnv()
}
