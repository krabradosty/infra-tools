package config

import (
	"context"
	"github.com/pkg/errors"
	"infra-tools/foundation/config"
	"infra-tools/foundation/database"
)

const (
	DefaultConfigPath = "./sampleconfig/fleet.yaml"
)

type GlobalConfig struct {
	Version       string
	EC2           EC2Config
	Engineer      EngineerConfig
	Github        GithubConfig
	Port          int
	Postgres      database.Config
	Microservices []Microservice
	Chaincodes    []Chaincode
	WebAppBuckets map[string]WebAppBuckets `mapstructure:"web_app_buckets"`
	Telemetry     TelemetryConfig
}

type EC2Config struct {
	Region           string
	Type             string
	AMI              string
	Subnets          []string
	SG               []string
	IAM              string
	Tags             map[string]string
	KeyName          string `mapstructure:"key"`
	UserData         string
	ReadinessToken   string `mapstructure:"readiness_token"`
	ReadinessTimeout int    `mapstructure:"readiness_timeout"`
}

type EngineerConfig struct {
	InstanceLimit int `mapstructure:"instance_limit"`
}

type GithubConfig struct {
	Token string
}

type TelemetryConfig struct {
	Tracing TracingConfig
}

type TracingConfig struct {
	URL     string
	Enabled bool
	TLS     bool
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

type WebAppBuckets struct {
	Bank  string
	Admin string
}

func Load(ctx context.Context, path string) (*GlobalConfig, error) {
	v, err := config.LoadConfig(ctx, path)
	if err != nil {
		return nil, errors.Wrap(err, "fail to load fleet config file")
	}

	globalConf := new(GlobalConfig)
	if err = v.Unmarshal(globalConf); err != nil {
		return nil, errors.Wrap(err, "fail to parse fleet config file")
	}

	return globalConf, nil
}
