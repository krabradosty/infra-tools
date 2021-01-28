package config

import (
	"github.com/spf13/viper"
	"log"
)

type GlobalConfig struct {
	Clusters   map[string]ClusterConfig `yaml:"clusters"`
	Infra      InfraConfig              `yaml:"infra"`
	ECSStates  ECSStatesConfig          `yaml:"ecsStates"`
	ConfigName string                   `yaml:"name"`
	Region     string                   `yaml:"region"`
}

type ClusterConfig struct {
	Arn      string                   `yaml:"arn"`
	Services map[string]ServiceConfig `yaml:"services"`
}

type ServiceConfig struct {
	ImageTag string `yaml:"imageTag"`
}

type InfraConfig struct {
	Clusters map[string]InfraClusterConfig `yaml:"clusters"`
	Services map[string]InfraServiceConfig `yaml:"services"`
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
}

type ECSStatesConfig struct {
	Validation ECSStatesValidationConfig `yaml:"validation"`
}

type ECSStatesValidationConfig struct {
	InitialDelay   int `yaml:"initialDelay"`
	InitialDelayLb int `yaml:"initialDelayLb"`
	MinDelay       int `yaml:"minDelay"`
}

var globalConf *GlobalConfig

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

	return globalConf
}

func GetConfig() *GlobalConfig {
	if globalConf == nil {
		log.Fatalln("Config was not initialized")
	}
	return globalConf
}
