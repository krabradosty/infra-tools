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
	EC2           EC2Config
	Engineer      EngineerConfig
	Port          int
	Postgres      database.Config
	Microservices []Microservice
	Chaincodes    []Chaincode
}

type EC2Config struct {
	Region   string
	Type     string
	AMI      string
	Subnets  []string
	SG       []string
	IAM      string
	Tags     map[string]string
	KeyName  string `mapstructure:"key"`
	UserData string
}

type EngineerConfig struct {
	InstanceLimit int `mapstructure:"instance_limit"`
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

type Microservice struct {
	Name string
	Repo string
}

type Chaincode struct {
	Name          string
	Repo          string
	MsVersionsKey string
}
