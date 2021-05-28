package config

import (
	"context"
	awsConfig "github.com/aws/aws-sdk-go-v2/config"
	awsS3SDK "github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/pkg/errors"
	log "github.com/sirupsen/logrus"
	"github.com/spf13/viper"
	"os"
	"strings"
	"time"
)

type GlobalConfig struct {
	Clusters           map[string]*ClusterConfig `yaml:"clusters"`
	Ecr                map[string]*EcrRepoConfig `yaml:"ecr"`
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

type InfraConfig struct {
	Clusters   map[string]*InfraClusterConfig `yaml:"clusters"`
	Services   map[string]*InfraServiceConfig `yaml:"services"`
	Chaincodes map[string]*InfraChainConfig   `yaml:"chaincodes"`
}

type InfraClusterConfig struct {
	ServicesPrefix     string   `yaml:"servicesPrefix"`
	ChainPrefix        string   `yaml:"chainPrefix"`
	ChainConfigName    string   `yaml:"chainConfigName"`
	ChainCodebuildName string   `yaml:"chainCodebuildName"`
	Subnets            []string `yaml:"subnets"`
	SecurityGroups     []string `yaml:"securityGroups"`
	ClusterVersionsKey string   `yaml:"clusterVersionsKey"`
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

func LoadConfig(ctx context.Context, path string) *GlobalConfig {

	if globalConf != nil {
		return globalConf
	}

	var err error
	s3Key := os.Getenv("CONFIG_S3_PATH")

	if len(s3Key) > 0 {
		globalConf, err = loadS3(ctx, s3Key)
	} else {
		globalConf, err = loadFS(path, "config")
	}

	if err != nil {
		log.Fatalln("unable to decode viper data into global config struct", err)
		return nil
	}

	err = validateConfig(globalConf)
	if err != nil {
		log.Fatalln("Bad config. Fatal error, terminating: ", err)
		return nil
	}

	return globalConf
}

func loadS3(ctx context.Context, key string) (*GlobalConfig, error) {
	v := viper.New()
	v.SetConfigType("yaml")

	region := os.Getenv("CONFIG_S3_REGION")
	if len(region) < 1 {
		return nil, errors.New("env variable CONFIG_S3_REGION is not defined")
	}
	split := strings.Split(key, "/")
	if len(split) < 2 {
		return nil, errors.New("env variable CONFIG_S3_PATH has wong format: " + key)
	}
	bucket := split[0]
	obj := strings.TrimPrefix(key, bucket+"/")

	rCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	awsConf, err := awsConfig.LoadDefaultConfig(rCtx)
	if err != nil {
		return nil, errors.Wrap(err, "load s3 config")
	}
	awsS3 := awsS3SDK.NewFromConfig(awsConf, func(options *awsS3SDK.Options) {
		options.Region = region
	})
	rCtx, cancel = context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	output, err := awsS3.GetObject(rCtx, &awsS3SDK.GetObjectInput{
		Bucket: &bucket,
		Key:    &obj,
	})
	if err != nil {
		return nil, errors.Wrap(err, "load s3 config")
	}
	if output.ContentLength == 0 {
		return nil, errors.New("fail to load s3 config: empty body")
	}

	if err := v.ReadConfig(output.Body); err != nil {
		return nil, err
	}
	return parseConfig(v)
}

func loadFS(path, name string) (*GlobalConfig, error) {
	v := viper.New()
	v.SetConfigName(name) // name of config file (without extension)
	v.SetConfigType("yaml")
	v.AddConfigPath(path)
	if err := v.ReadInConfig(); err != nil {
		return nil, err
	}
	return parseConfig(v)
}

func parseConfig(v *viper.Viper) (*GlobalConfig, error) {
	globalConf := new(GlobalConfig)
	if err := v.Unmarshal(globalConf); err != nil {
		return nil, err
	}
	return globalConf, nil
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
