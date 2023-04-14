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
			map[string]any{
				"testvalue": []any{
					"{\"inline\": \"json\"}",
					"[\"test\", {\"key\": \"value\"}]",
					"\"test\"",
					"1.9927",
					"true",
					"null",
				},
			},
			"{\"inline\": \"json\"}",
			map[string]any{
				"inline": "json",
			},
			[]any{
				"test",
				map[string]any{
					"key": "value",
				},
			},
			"test",
			1.9927,
			true,
			nil,
			"value_test_3",
		},
	},
}

func setOverrideEnv() {
	_ = os.Setenv("TEST", "value_test")
	_ = os.Setenv("TEST2", "value_test2")
	_ = os.Setenv("key::with::colons:test", "value_test_3")
}

func clearOverrideEnv() {
	_ = os.Unsetenv("TEST")
	_ = os.Unsetenv("TEST2")
	_ = os.Unsetenv("key::with::colons:test")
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
