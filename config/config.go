package config

import (
	"bytes"
	"context"
	awsConfig "github.com/aws/aws-sdk-go-v2/config"
	awsAppConfSDK "github.com/aws/aws-sdk-go-v2/service/appconfig"
	awsECSTypes "github.com/aws/aws-sdk-go-v2/service/ecs/types"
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

func LoadConfig(ctx context.Context, path string) *GlobalConfig {

	if globalConf != nil {
		return globalConf
	}

	var err error
	s3Key := os.Getenv("CONFIG_S3_PATH")
	appConfKey := os.Getenv("CONFIG_APPCONF_KEY")
	if len(s3Key) > 0 && len(appConfKey) > 0 {
		log.Fatalln("CONFIG_S3_PATH and CONFIG_APPCONF_KEY can't be defined at the same time")
		return nil
	}

	if len(s3Key) > 0 {
		globalConf, err = loadS3(ctx, s3Key)
	} else if len(appConfKey) > 0 {
		globalConf, err = loadAppConf(ctx, appConfKey)
	} else {
		globalConf, err = loadFS(path, "config")
	}

	if err != nil {
		log.Fatalln("unable to decode viper data into global config struct", err)
		return nil
	}

	if globalConf.Mode == "ecs" {
		if err := validateConfigECSMode(globalConf); err != nil {
			log.Fatalln("Bad config. Fatal error, terminating: ", err)
			return nil
		}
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
		return nil, errors.Wrap(err, "load sdk config")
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

func loadAppConf(ctx context.Context, key string) (*GlobalConfig, error) {
	v := viper.New()
	v.SetConfigType("yaml")

	region := os.Getenv("CONFIG_APPCONF_REGION")
	if len(region) < 1 {
		return nil, errors.New("env variable CONFIG_APPCONF_REGION is not defined")
	}
	split := strings.Split(key, ":")
	if len(split) != 2 {
		return nil, errors.New("env variable CONFIG_APPCONF_KEY has wong format: " + key)
	}
	appId := split[0]
	confId := split[1]

	rCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	awsConf, err := awsConfig.LoadDefaultConfig(rCtx)
	if err != nil {
		return nil, errors.Wrap(err, "load sdk config")
	}
	appConfClient := awsAppConfSDK.NewFromConfig(awsConf, func(options *awsAppConfSDK.Options) {
		options.Region = region
	})
	rCtx, cancel = context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	versOut, err := appConfClient.ListHostedConfigurationVersions(rCtx, &awsAppConfSDK.ListHostedConfigurationVersionsInput{
		ApplicationId:          &appId,
		ConfigurationProfileId: &confId,
		MaxResults:             1, // only last one
	})
	if err != nil {
		return nil, errors.Wrap(err, "load AppConfig config")
	}
	if len(versOut.Items) != 1 {
		return nil, errors.New("Got wrong config versions result")
	}
	confVersion := versOut.Items[0].VersionNumber

	rCtx, cancel = context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	output, err := appConfClient.GetHostedConfigurationVersion(rCtx, &awsAppConfSDK.GetHostedConfigurationVersionInput{
		ApplicationId:          &appId,
		ConfigurationProfileId: &confId,
		VersionNumber:          confVersion,
	})
	if err != nil {
		return nil, errors.Wrap(err, "load AppConfig config")
	}
	if len(output.Content) == 0 {
		return nil, errors.New("Got empty config from AppConfig")
	}

	if err := v.ReadConfig(bytes.NewReader(output.Content)); err != nil {
		return nil, err
	}
	log.Infof("Got config data from AWS AppConfig. ApplicationId: %s, ConfigurationProfileId: %s, Version: %d", appId, confId, confVersion)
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
	replacePlaceholders(v)
	globalConf := new(GlobalConfig)
	if err := v.Unmarshal(globalConf); err != nil {
		return nil, err
	}
	return globalConf, nil
}

func validateConfigECSMode(config *GlobalConfig) error {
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

func replacePlaceholders(v *viper.Viper) {
	for _, k := range v.AllKeys() {
		value := v.GetString(k)
		if strings.HasPrefix(value, "ENV->") {
			v.Set(k, getEnv(strings.TrimPrefix(value, "ENV->")))
		}
	}
}

func getEnv(key string) string {
	val := os.Getenv(key)
	if len(val) < 1 {
		panic("mandatory env variable was not found: " + key)
	}
	return val
}
