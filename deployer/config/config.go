package config

import (
	"context"
	awsECSTypes "github.com/aws/aws-sdk-go-v2/service/ecs/types"
	"github.com/pkg/errors"
	log "github.com/sirupsen/logrus"
	"infra-tools/foundation/config"
	"os"
	"strings"
)

type GlobalConfig struct {
	Ecs                *EcsConfig                `mapstructure:"ecs"`
	Ecr                map[string]*EcrRepoConfig `mapstructure:"ecr"`
	Infra              *InfraConfig              `mapstructure:"infra"`
	ECSStates          *StatesConfig             `mapstructure:"ecsStates"`
	ChainStates        *StatesConfig             `mapstructure:"chainStates"`
	ConfigName         string                    `mapstructure:"name"`
	Region             string                    `mapstructure:"region"`
	Mode               string                    `mapstructure:"mode"`
	HTTPRequestTimeout int                       `mapstructure:"httpRequestTimeout"`
	ReportInterval     int                       `mapstructure:"reportInterval"`
	SlackConfig        *SlackConfig              `mapstructure:"slack"`
	TelegramConfig     *TelegramConfig           `mapstructure:"telegram"`
}

type EcsConfig struct {
	Services   map[string]*ServiceConfig `mapstructure:"services"`
	Chaincodes map[string]*ChainConfig   `mapstructure:"chaincodes"`
	Targets    []string                  ``
}

type ChainConfig struct {
	Version   string `mapstructure:"version"`
	DeployTag string `mapstructure:"deployTag"`
}

type ServiceConfig struct {
	ImageTag string `mapstructure:"imageTag"`
}
type EcrRepoConfig struct {
	ImageTag string `mapstructure:"imageTag"`
	NewTag   string `mapstructure:"newTag"`
}

type InfraConfig struct {
	Clusters   map[string]*InfraClusterConfig `mapstructure:"clusters"`
	Services   map[string]*InfraServiceConfig `mapstructure:"services"`
	Chaincodes map[string]*InfraChainConfig   `mapstructure:"chaincodes"`
}

type InfraClusterConfig struct {
	Mode               awsECSTypes.LaunchType `mapstructure:"mode"`
	ServicesPrefix     string                 `mapstructure:"servicesPrefix"`
	ChainPrefix        string                 `mapstructure:"chainPrefix"`
	ChainConfigName    string                 `mapstructure:"chainConfigName"`
	ChainCodebuildName string                 `mapstructure:"chainCodebuildName"`
	Subnets            []string               `mapstructure:"subnets"`
	SecurityGroups     []string               `mapstructure:"securityGroups"`
	ClusterVersionsKey string                 `mapstructure:"clusterVersionsKey"`
	Region             string                 `mapstructure:"region"`
}

type InfraServiceConfig struct {
	Name          string `mapstructure:"name"`
	ContainerName string `mapstructure:"containerName"`
	ImageName     string `mapstructure:"imageName"`
	MigrateCmd    string `mapstructure:"migrateCmd"`
	Migrations    bool   `mapstructure:"migrations"`
	Lb            bool   `mapstructure:"lb"`
	Forever       bool   `mapstructure:"forever"`
}

type InfraChainConfig struct {
	RepoName string `mapstructure:"repoName"`
	Name     string `mapstructure:"name"`
}

type StatesConfig struct {
	Validation    *StatesValidationConfig `mapstructure:"validation"`
	UpdateTimeout int                     `mapstructure:"updateTimeout"`
}

type StatesValidationConfig struct {
	InitialDelay   int                        `mapstructure:"initialDelay"`
	InitialDelayLb int                        `mapstructure:"initialDelayLb"`
	MinDelay       int                        `mapstructure:"minDelay"`
	Migration      *MigrationValidationConfig `mapstructure:"migrations"`
}

type MigrationValidationConfig struct {
	RetryCount int `mapstructure:"retries"`
	RetryDelay int `mapstructure:"delay"`
}

type TelegramConfig struct {
	Enabled bool   `mapstructure:"enabled"`
	Token   string `mapstructure:"token"`
	ChatID  int    `mapstructure:"chatID"`
}

type SlackConfig struct {
	Enabled    bool   `mapstructure:"enabled"`
	WebhookURL string `mapstructure:"webhook"`
}

// TODO get rid of global variable -> bad practices: already faced a problem in unit test
var globalConf *GlobalConfig

func GetConfig() *GlobalConfig {
	if globalConf == nil {
		log.Fatalln("Config was not initialized")
	}
	return globalConf
}

func LoadDeployerConfig(ctx context.Context, defaultPath string) (*GlobalConfig, error) {
	if globalConf != nil {
		return globalConf, nil
	}
	c, err := loadConfig(ctx, defaultPath)
	if err != nil {
		return nil, err
	}
	globalConf = c

	if globalConf.Mode == "ecs" || globalConf.Mode == "ecs_declarative" {
		// config override
		if len(os.Getenv("ECS_TARGETS")) > 0 {
			if err := overrideECS(globalConf); err != nil {
				return nil, err
			}
		}
		if err := validateECSMode(globalConf); err != nil {
			return nil, err
		}
	}

	return globalConf, nil
}

// Parses environment variables and overrides "ecs" section of `config` var
func overrideECS(config *GlobalConfig) error {
	targets := strings.Split(os.Getenv("ECS_TARGETS"), ";")
	config.Ecs.Targets = targets

	env := os.Getenv("ECS_SERVICES")
	srv := make([]string, 0)
	if len(env) > 0 {
		srv = strings.Split(env, ";")
	}
	srvConf := make(map[string]*ServiceConfig)
	config.Ecs.Services = srvConf
	for _, s := range srv {
		r := strings.Split(s, ":")
		if len(r) != 2 {
			return errors.New("env ECS_SERVICE - wrong format")
		}
		srvConf[r[0]] = &ServiceConfig{ImageTag: r[1]}
	}

	env = os.Getenv("ECS_CHAINCODES")
	chains := make([]string, 0)
	if len(env) > 0 {
		chains = strings.Split(env, ";")
	}
	chainsConf := make(map[string]*ChainConfig)
	config.Ecs.Chaincodes = chainsConf
	for _, c := range chains {
		r := strings.Split(c, ":")
		if len(r) < 2 {
			return errors.New("env ECS_CHAINCODES - wrong format")
		}
		chainsConf[r[0]] = &ChainConfig{Version: r[1]}
		if len(r) == 3 {
			chainsConf[r[0]].DeployTag = r[2]
		}
	}
	return nil
}

// Validates "ecs" sections of config
func validateECSMode(config *GlobalConfig) error {
	if config.Infra == nil || config.Infra.Clusters == nil || config.Infra.Services == nil {
		return errors.New("config_missed_infra")
	}

	for _, clusterName := range config.Ecs.Targets {
		if config.Infra.Clusters[clusterName] == nil {
			return errors.New("config_missed_cluster_data")
		}
	}

	for sName := range config.Ecs.Services {
		if config.Infra.Services[sName] == nil {
			return errors.New("config_missed_service_data")
		}
	}

	for ccName := range config.Ecs.Chaincodes {
		if config.Infra.Chaincodes[ccName] == nil {
			return errors.New("config_missed_chain_data")
		}
	}
	return nil
}

func loadConfig(ctx context.Context, defaultPath string) (*GlobalConfig, error) {
	v, err := config.LoadConfig(ctx, defaultPath)
	if err != nil {
		return nil, err
	}

	conf := new(GlobalConfig)
	if err = v.Unmarshal(conf); err != nil {
		return nil, errors.Wrap(err, "fail to parse")
	}
	return conf, nil
}
