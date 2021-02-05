package config

import (
	"errors"
	log "github.com/sirupsen/logrus"
	"github.com/spf13/viper"
)

type GlobalConfig struct {
	Clusters           map[string]*ClusterConfig `yaml:"clusters"`
	Ecr                map[string]*EcrRepoConfig `yaml:"ecr"`
	Infra              *InfraConfig              `yaml:"infra"`
	ECSStates          *ECSStatesConfig          `yaml:"ecsStates"`
	ConfigName         string                    `yaml:"name"`
	Region             string                    `yaml:"region"`
	Mode               string                    `yaml:"mode"`
	HttpRequestTimeout int                       `yaml:"httpRequestTimeout"`
}

type ClusterConfig struct {
	Arn      string                    `yaml:"arn"`
	Services map[string]*ServiceConfig `yaml:"services"`
}

type ServiceConfig struct {
	ImageTag string `yaml:"imageTag"`
}
type EcrRepoConfig struct {
	ImageTag string `yaml:"imageTag"`
	NewTag   string `yaml:"newTag"`
}

type InfraConfig struct {
	Clusters map[string]*InfraClusterConfig `yaml:"clusters"`
	Services map[string]*InfraServiceConfig `yaml:"services"`
}

type InfraClusterConfig struct {
	ServicesPrefix string   `yaml:"servicesPrefix"`
	Subnets        []string `yaml:"subnets"`
	SecurityGroups []string `yaml:"securityGroups"`
}

type InfraServiceConfig struct {
	ContainerName string `yaml:"containerName"`
	Migrations    bool   `yaml:"migrations"`
	Lb            bool   `yaml:"lb"`
	Forever       bool   `yaml:"forever"`
}

type ECSStatesConfig struct {
	Validation    *ECSStatesValidationConfig `yaml:"validation"`
	UpdateTimeout int                        `yaml:"updateTimeout"`
}

type ECSStatesValidationConfig struct {
	InitialDelay   int `yaml:"initialDelay"`
	InitialDelayLb int `yaml:"initialDelayLb"`
	MinDelay       int `yaml:"minDelay"`
}

var globalConf *GlobalConfig

func init() {
	InitConfig("./")
}

func InitConfig(path string) *GlobalConfig {

	if globalConf != nil {
		return globalConf
	}

	viper.SetConfigName("config") // name of config file (without extension)
	viper.SetConfigType("yaml")
	viper.AddConfigPath(path)
	err := viper.ReadInConfig()
	if err != nil {
		log.Fatalln("unable to read global config file", err)
	}
	globalConf = new(GlobalConfig)
	err = viper.Unmarshal(globalConf)
	if err != nil {
		log.Fatalln("unable to decode viper data into global config struct", err)
	}

	err = validateConfig(globalConf)
	if err != nil {
		log.Fatalln("Bad config. Fatal error, terminating")
		return nil
	}

	return globalConf
}

func GetConfig() *GlobalConfig {
	if globalConf == nil {
		log.Fatalln("Config was not initialized")
	}
	return globalConf
}

func validateConfig(config *GlobalConfig) error {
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
