package config

import (
	"context"
	"github.com/stretchr/testify/require"
	"os"
	"strings"
	"testing"
)

func TestOverrideECS(t *testing.T) {
	ctx := context.Background()
	targets := []string{"cluster-2", "cluster-3", "cluster-4"}
	services := map[string]ServiceConfig{
		"service-2": {"v1.1"},
		"service-3": {"v1.2.2"},
	}
	chains := map[string]ChainConfig{
		"chain-2": {Version: "v3", DeployTag: ""},
		"chain-3": {Version: "v3", DeployTag: "v3.1"},
	}

	t.Run("successfully overrides targets and services", func(t *testing.T) {
		gConf, err := loadConfig(ctx, "./assets_test/config.yaml")
		require.Nil(t, err, "fail to load config asset")
		err = os.Setenv("ECS_TARGETS", strings.Join(targets, ";"))
		require.Nil(t, err, "fail to set env")
		err = os.Setenv("ECS_SERVICES", "service-2:v1.1;service-3:v1.2.2")
		require.Nil(t, err, "fail to set env")

		err = overrideECS(gConf)
		require.Nil(t, err, "fail to override")
		for i := range gConf.Ecs.Targets {
			require.Equal(t, targets[i], gConf.Ecs.Targets[i])
		}
		for k, v := range gConf.Ecs.Services {
			require.Equal(t, services[k].ImageTag, v.ImageTag)
		}
		var chainNum int
		for range gConf.Ecs.Chaincodes {
			chainNum++
		}
		require.Equal(t, 0, chainNum)

		cleanOverrideEnv()
	})

	t.Run("successfully overrides targets and chaincodes", func(t *testing.T) {
		gConf, err := loadConfig(ctx, "./assets_test/config.yaml")
		require.Nil(t, err, "fail to load config asset")
		err = os.Setenv("ECS_TARGETS", strings.Join(targets, ";"))
		require.Nil(t, err, "fail to set env")
		err = os.Setenv("ECS_CHAINCODES", "chain-2:v3;chain-3:v3:v3.1")
		require.Nil(t, err, "fail to set env")

		err = overrideECS(gConf)
		require.Nil(t, err, "fail to override")
		for i := range gConf.Ecs.Targets {
			require.Equal(t, targets[i], gConf.Ecs.Targets[i])
		}
		for k, v := range gConf.Ecs.Chaincodes {
			require.Equal(t, chains[k].Version, v.Version)
			require.Equal(t, chains[k].DeployTag, v.DeployTag)
		}
		var srvNum int
		for range gConf.Ecs.Services {
			srvNum++
		}
		require.Equal(t, 0, srvNum)

		cleanOverrideEnv()
	})

	t.Run("fail to override due to wrong format ECS_SERVICES", func(t *testing.T) {
		gConf, err := loadConfig(ctx, "./assets_test/config.yaml")
		require.Nil(t, err, "fail to load config asset")
		err = os.Setenv("ECS_TARGETS", "cluster-2")
		require.Nil(t, err, "fail to set env")
		err = os.Setenv("ECS_SERVICES", "service-2")
		require.Nil(t, err, "fail to set env")

		err = overrideECS(gConf)
		require.NotNil(t, err)

		cleanOverrideEnv()
	})

	t.Run("fail to override due to wrong format ECS_CHAINCODES", func(t *testing.T) {
		gConf, err := loadConfig(ctx, "./assets_test/config.yaml")
		require.Nil(t, err, "fail to load config asset")
		err = os.Setenv("ECS_TARGETS", "cluster-2")
		require.Nil(t, err, "fail to set env")
		err = os.Setenv("ECS_CHAINCODES", "chain-2")
		require.Nil(t, err, "fail to set env")

		err = overrideECS(gConf)
		require.NotNil(t, err)

		cleanOverrideEnv()
	})
}

func TestLoadDeployerConfig(t *testing.T) {
	ctx := context.Background()

	t.Run("successfully loads config", func(t *testing.T) {
		_, err := LoadDeployerConfig(ctx, "./assets_test/config.yaml")
		require.Nil(t, err, "fail to load config")
	})

	t.Run("successfully loads config with overridden target", func(t *testing.T) {
		// work around, need to clean up after test above -> need to get rid of global variable
		globalConf = nil

		err := os.Setenv("ECS_TARGETS", "cluster-2")
		require.Nil(t, err, "fail to set env")
		gConf, err := LoadDeployerConfig(ctx, "./assets_test/config.yaml")
		require.Nil(t, err, "fail to load config")
		require.Equal(t, "cluster-2", gConf.Ecs.Targets[0])
		var srvNum, chainNum int
		for range gConf.Ecs.Services {
			srvNum++
		}
		for range gConf.Ecs.Chaincodes {
			chainNum++
		}
		require.Equal(t, 0, srvNum)
		require.Equal(t, 0, chainNum)
		cleanOverrideEnv()
	})
}

func cleanOverrideEnv() {
	_ = os.Setenv("ECS_TARGETS", "")
	_ = os.Setenv("ECS_SERVICES", "")
	_ = os.Setenv("ECS_CHAINCODES", "")
}
