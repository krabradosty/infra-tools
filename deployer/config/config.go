package config

import (
	"context"
	"errors"
	awsECSTypes "github.com/aws/aws-sdk-go-v2/service/ecs/types"
	log "github.com/sirupsen/logrus"
	"infra-tools/foundation/config"
)

type GlobalConfig struct {
	Ecs                *EcsConfig                `mapstructure:"ecs"`
	Ecr                map[string]*EcrRepoConfig `mapstructure:"ecr"`
	EC2                EC2Config                 `mapstructure:"ec2"`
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
type EC2Config struct {
	Action      string   `mapstructure:"action"`
	InstanceIds []string `mapstructure:"instanceIds"`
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
}

type InfraServiceConfig struct {
	Name          string `mapstructure:"name"`
	ContainerName string `mapstructure:"containerName"`
	ImageName     string `mapstructure:"imageName"`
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
	InitialDelay   int `mapstructure:"initialDelay"`
	InitialDelayLb int `mapstructure:"initialDelayLb"`
	MinDelay       int `mapstructure:"minDelay"`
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

var globalConf *GlobalConfig

func GetConfig() *GlobalConfig {
	if globalConf == nil {
		log.Fatalln("Config was not initialized")
	}
	return globalConf
}

func LoadDeployerConfig(ctx context.Context, path string) (*GlobalConfig, error) {
	if globalConf != nil {
		return globalConf, nil
	}
	v, err := config.LoadConfig(ctx, path)
	if err != nil {
		return nil, err
	}

	globalConf = new(GlobalConfig)
	if err = v.Unmarshal(globalConf); err != nil {
		log.Infoln("fail to parse config: ", err)
		return nil, err
	}

	if globalConf.Mode == "ecs" {
		if err := ValidateConfigECSMode(globalConf); err != nil {
			return nil, err
		}
	}

	return globalConf, nil
}

func ValidateConfigECSMode(config *GlobalConfig) error {
	if config.Infra == nil || config.Infra.Clusters == nil || config.Infra.Services == nil {
		log.Errorf("Infra section is missed")
		return errors.New("config_missed_infra")
	}

	for _, clusterName := range config.Ecs.Targets {
		if config.Infra.Clusters[clusterName] == nil {
			log.Errorf("No infra data for cluster: %s", clusterName)
			return errors.New("config_missed_cluster_data")
		}
	}

	for sName := range config.Ecs.Services {
		if config.Infra.Services[sName] == nil {
			log.Errorf("No infra data for service: %s", sName)
			return errors.New("config_missed_service_data")
		}
	}

	for ccName := range config.Ecs.Chaincodes {
		if config.Infra.Chaincodes[ccName] == nil {
			log.Errorf("No infra data for service: %s", ccName)
			return errors.New("config_missed_service_data")
		}
	}
	return nil
}
