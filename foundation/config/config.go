package config

import (
	"bytes"
	"context"
	"fmt"
	awsConfig "github.com/aws/aws-sdk-go-v2/config"
	awsAppConfSDK "github.com/aws/aws-sdk-go-v2/service/appconfig"
	awsS3SDK "github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/aws-sdk-go/aws"
	"github.com/aws/aws-sdk-go/aws/session"
	"github.com/aws/aws-sdk-go/service/ssm"
	"github.com/pkg/errors"
	"github.com/spf13/viper"
	"os"
	"strings"
	"time"
)

func LoadConfig(ctx context.Context, path string) (*viper.Viper, error) {
	var err error
	s3Key := os.Getenv("CONFIG_S3_PATH")
	appConfKey := os.Getenv("CONFIG_APPCONF_KEY")
	if len(s3Key) > 0 && len(appConfKey) > 0 {
		return nil, errors.New("external config collision: CONFIG_S3_PATH and CONFIG_APPCONF_KEY can't be defined at the same time")
	}

	var v *viper.Viper
	if len(s3Key) > 0 {
		v, err = loadS3(ctx, s3Key)
	} else if len(appConfKey) > 0 {
		v, err = loadAppConf(ctx, appConfKey)
	} else {
		v, err = loadFS(path)
	}

	if err != nil {
		return nil, errors.Wrap(err, "unable to load viper config")
	}
	if err := replacePlaceholders(v); err != nil {
		return nil, errors.Wrap(err, "fail to replace placeholder")
	}
	return v, nil
}

func loadS3(ctx context.Context, key string) (*viper.Viper, error) {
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
		return nil, errors.Wrap(err, "load aws sdk config for s3")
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
		return nil, errors.Wrap(err, "download s3 config")
	}
	if output.ContentLength == 0 {
		return nil, errors.New("s3 config has empty body")
	}

	if err := v.ReadConfig(output.Body); err != nil {
		return nil, errors.Wrap(err, "s3 load")
	}
	return v, nil
}

func loadAppConf(ctx context.Context, key string) (*viper.Viper, error) {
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
	appID := split[0]
	confID := split[1]

	rCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	awsConf, err := awsConfig.LoadDefaultConfig(rCtx)
	if err != nil {
		return nil, errors.Wrap(err, "load sdk config for AppConfig")
	}
	appConfClient := awsAppConfSDK.NewFromConfig(awsConf, func(options *awsAppConfSDK.Options) {
		options.Region = region
	})
	rCtx, cancel = context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	versOut, err := appConfClient.ListHostedConfigurationVersions(rCtx, &awsAppConfSDK.ListHostedConfigurationVersionsInput{
		ApplicationId:          &appID,
		ConfigurationProfileId: &confID,
		MaxResults:             1, // only last one
	})
	if err != nil {
		return nil, errors.Wrap(err, "list AppConfig config versions")
	}
	if len(versOut.Items) != 1 {
		return nil, errors.New("AppConfig: got wrong config versions result")
	}
	confVersion := versOut.Items[0].VersionNumber

	rCtx, cancel = context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	output, err := appConfClient.GetHostedConfigurationVersion(rCtx, &awsAppConfSDK.GetHostedConfigurationVersionInput{
		ApplicationId:          &appID,
		ConfigurationProfileId: &confID,
		VersionNumber:          confVersion,
	})
	if err != nil {
		return nil, errors.Wrap(err, "load AppConfig config")
	}
	if len(output.Content) == 0 {
		return nil, errors.New("got empty config from AppConfig")
	}

	if err := v.ReadConfig(bytes.NewReader(output.Content)); err != nil {
		return nil, err
	}
	return v, nil
}

func loadFS(path string) (*viper.Viper, error) {
	r := strings.Split(path, "/")
	if len(r) < 2 {
		return nil, errors.New(fmt.Sprintf("bad path to config file: %s", path))
	}
	name := r[len(r)-1]
	dir := path[0:strings.Index(path, "/"+name)]
	ext := name[len(name)-4:]
	if ext != "yaml" {
		return nil, errors.New(fmt.Sprintf("wrong config file extension: %s", name))
	}

	v := viper.New()
	v.SetConfigName(name[0 : len(name)-5]) // name of config file (without extension)
	v.SetConfigType("yaml")
	v.AddConfigPath(dir)
	if err := v.ReadInConfig(); err != nil {
		return nil, errors.Wrap(err, "load fs config")
	}
	return v, nil
}

func replacePlaceholders(v *viper.Viper) error {
	for _, k := range v.AllKeys() {
		value := v.GetString(k)
		if strings.HasPrefix(value, "ENV->") {
			param, err := getEnv(strings.TrimPrefix(value, "ENV->"))
			if err != nil {
				return err
			}
			v.Set(k, param)
		} else if strings.HasPrefix(value, "PS->") {
			param, err := getParameter(strings.TrimPrefix(value, "PS->"))
			if err != nil {
				return err
			}
			v.Set(k, param)
		}
	}
	return nil
}

func getEnv(key string) (string, error) {
	val := os.Getenv(key)
	if len(val) < 1 {
		return "", errors.New("mandatory env variable was not found: " + key)
	}
	return val, nil
}

func getParameter(name string) (string, error) {
	errMsg := fmt.Sprintf("could not get value \"%s\" from parameter store", name)
	split := strings.Split(name, ":") // name should be arn
	region := split[3]
	parameterName := strings.TrimPrefix(split[5], "parameter/")

	sess, err := session.NewSession(&aws.Config{
		Region: aws.String(region),
	})
	if err != nil {
		return "", errors.Wrap(err, errMsg)
	}
	svc := ssm.New(sess)
	decryption := true // always true as this will be ignored for unencrypted parameters
	res, err := svc.GetParameter(&ssm.GetParameterInput{
		Name:           &parameterName,
		WithDecryption: &decryption,
	})
	if err != nil {
		return "", errors.Wrap(err, errMsg)
	}
	return *res.Parameter.Value, nil
}
