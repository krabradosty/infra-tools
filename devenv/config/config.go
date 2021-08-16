package config

import (
	"context"
	"github.com/Optherium/ecs-deployer/foundation/config"
	"github.com/Optherium/ecs-deployer/foundation/database"
	"github.com/pkg/errors"
)

const (
	DefaultConfigPath = "./sampleconfig/devenv.yaml"
)

type GlobalConfig struct {
	Port     int             `yaml:"port"`
	Postgres database.Config `yaml:"postgres"`
}

func Load(ctx context.Context, path string) (*GlobalConfig, error) {
	v, err := config.LoadConfig(ctx, path)
	if err != nil {
		return nil, errors.Wrap(err, "fail to load devenv config file")
	}

	globalConf := new(GlobalConfig)
	if err = v.Unmarshal(globalConf); err != nil {
		return nil, errors.Wrap(err, "fail to parse devenv config file")
	}

	return globalConf, nil
}
