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
	AWS           AwsConfig
	DevEnvs       DevEnvsConfig       `mapstructure:"dev_envs"`
	GithubRunners GithubRunnersConfig `mapstructure:"github_runners"`
	Port          int
	Postgres      database.Config
	Telemetry     TelemetryConfig
}

type AwsConfig struct {
	Int  AWSAccountConfig
	Prod AWSAccountConfig
}

type AWSAccountConfig struct {
	Region       string
	RoleToAssume string `mapstructure:"role_to_assume"`
}

type DevEnvsConfig struct {
	EC2           EC2Config
	Engineer      EngineerConfig
	Github        GithubConnectionConfig
	Readiness     ReadinessConfig
	Microservices []Microservice
	Chaincodes    []Chaincode
	WebAppBuckets map[string]WebAppBuckets `mapstructure:"web_app_buckets"`
}

type EC2Config struct {
	Type              string
	AMI               string
	Subnets           []string
	SG                []string
	IAM               string
	Tags              map[string]string
	KeyName           string `mapstructure:"key"`
	UserData          string
	SchedulerStopTime []string `mapstructure:"scheduler_stop_time"`
}

type ReadinessConfig struct {
	ReadinessToken   string `mapstructure:"readiness_token"`
	ReadinessTimeout int    `mapstructure:"readiness_timeout"`
}

type EngineerConfig struct {
	InstanceLimit int `mapstructure:"instance_limit"`
}

type GithubConnectionConfig struct {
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

type GithubRunnersConfig struct {
	IAM    map[string]string
	EC2    map[string]EC2Config
	Github GithubConnectionConfig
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
