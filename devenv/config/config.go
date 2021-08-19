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
	EC2      EC2Config       `yaml:"ec2"`
	Port     int             `yaml:"port"`
	Postgres database.Config `yaml:"postgres"`
}

type EC2Config struct {
	Region  string            `yaml:"region"`
	Type    string            `yaml:"type"`
	AMI     string            `yaml:"ami"`
	Subnets []string          `yaml:"subnets"`
	SG      []string          `yaml:"sg"`
	IAM     string            `yaml:"sg"`
	KeyName string            `yaml:"key"`
	Tags    map[string]string `yaml:"tags"`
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
