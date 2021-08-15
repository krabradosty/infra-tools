package config

import (
	"context"
	"errors"
	"github.com/Optherium/ecs-deployer/foundation/config"
	awsECSTypes "github.com/aws/aws-sdk-go-v2/service/ecs/types"
	log "github.com/sirupsen/logrus"
)

type GlobalConfig struct {
	Clusters           map[string]*ClusterConfig `yaml:"clusters"`
	Ecr                map[string]*EcrRepoConfig `yaml:"ecr"`
	EC2                EC2Config                 `yaml:"ec2"`
	Infra              *InfraConfig              `yaml:"infra"`
	ECSStates          *StatesConfig             `yaml:"ecsStates"`
	ChainStates        *StatesConfig             `yaml:"chainStates"`
	ConfigName         string                    `yaml:"name"`
	Region             string                    `yaml:"region"`
	Mode               string                    `yaml:"mode"`
	HttpRequestTimeout int                       `yaml:"httpRequestTimeout"`
	ReportInterval     int                       `yaml:"reportInterval"`
}

type ClusterConfig struct {
	Services   map[string]*ServiceConfig `yaml:"services"`
	Chaincodes map[string]*ChainConfig   `yaml:"chaincodes"`
}

type ChainConfig struct {
	Version   string `yaml:"version"`
	DeployTag string `yaml:"deployTag"`
}

type ServiceConfig struct {
	ImageTag string `yaml:"imageTag"`
}
type EcrRepoConfig struct {
	ImageTag string `yaml:"imageTag"`
	NewTag   string `yaml:"newTag"`
}
type EC2Config struct {
	Action      string   `yaml:"action"`
	InstanceIds []string `yaml:"instanceIds"`
}

type InfraConfig struct {
	Clusters   map[string]*InfraClusterConfig `yaml:"clusters"`
	Services   map[string]*InfraServiceConfig `yaml:"services"`
	Chaincodes map[string]*InfraChainConfig   `yaml:"chaincodes"`
}

type InfraClusterConfig struct {
	Mode               awsECSTypes.LaunchType `yaml:"mode"`
	ServicesPrefix     string                 `yaml:"servicesPrefix"`
	ChainPrefix        string                 `yaml:"chainPrefix"`
	ChainConfigName    string                 `yaml:"chainConfigName"`
	ChainCodebuildName string                 `yaml:"chainCodebuildName"`
	Subnets            []string               `yaml:"subnets"`
	SecurityGroups     []string               `yaml:"securityGroups"`
	ClusterVersionsKey string                 `yaml:"clusterVersionsKey"`
}

type InfraServiceConfig struct {
	Name          string `yaml:"name"`
	ContainerName string `yaml:"containerName"`
	ImageName     string `yaml:"imageName"`
	Migrations    bool   `yaml:"migrations"`
	Lb            bool   `yaml:"lb"`
	Forever       bool   `yaml:"forever"`
}

type InfraChainConfig struct {
	RepoName string `yaml:"repoName"`
	Name     string `yaml:"name"`
}

type StatesConfig struct {
	Validation    *StatesValidationConfig `yaml:"validation"`
	UpdateTimeout int                     `yaml:"updateTimeout"`
}

type StatesValidationConfig struct {
	InitialDelay   int `yaml:"initialDelay"`
	InitialDelayLb int `yaml:"initialDelayLb"`
	MinDelay       int `yaml:"minDelay"`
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

	for cName, cluster := range config.Clusters {
		if config.Infra.Clusters[cName] == nil {
			log.Errorf("No infra data for cluster: %s", cName)
			return errors.New("config_missed_cluster_data")
		}
		for sName := range cluster.Services {
			if config.Infra.Services[sName] == nil {
				log.Errorf("No infra data for service: %s", sName)
				return errors.New("config_missed_service_data")
			}
		}
	}
	return nil
}
