/*
Package config provides functions to load config files for services
Main feature of the package is variable interpolation:
values can be specified not literally but as keys from some other source using Replacer functions,
then those values can be put through custom Postprocessor functions to get desired config structure

Replacer syntax is always `{source}->`, where `{source}` is replaced with short name of the source

Postprocessors can only be used together with replacers, they do not work on literal strings
Postprocessor syntax is always `someValue::processorName:arguments`,where `::processorName:arguments`
segment can be repeated forever to chain postprocessors in left-to-right order
Postprocessor "arguments" part is a string value that gets passed directly to postprocessor
and, importantly, can be omitted

---- EXAMPLES -----
Example 1 - loading from external sources:
value "S3->bucketname/folder/filename.txt", instead of being a literal string, will be substituted
with value from a file stored in S3 bucket bucketname under folder/filename.txt key

Example 2 - postprocessing:
value "FS->../subconfig.json::json" will not only take text from ../subconfig.json file in the
filesystem, but will also json.Unmarshal that file and the value will be replaced with
actual unmarshalled object
Here, arguments section of postprocessor `json` is omitted

Example 3 - chaining postprocessors:
value "FS->../subconfig.json::json::dsp:key.0.test" will not only be read and unmarshalled, but also
taken from resulting structure by `key.0.test` dot-separated-key, which simply translates to
unmarshalledObject["key"][0]["test"]. And that value will be put as the value instead
Here, arguments section of postprocessor `json` is omitted
*/
package config

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	awsConfig "github.com/aws/aws-sdk-go-v2/config"
	awsAppConfSDK "github.com/aws/aws-sdk-go-v2/service/appconfig"
	awsS3SDK "github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/aws-sdk-go-v2/service/secretsmanager"
	"github.com/aws/aws-sdk-go-v2/service/ssm"
	"github.com/pkg/errors"
	"github.com/spf13/viper"
	"golang.org/x/exp/maps"
	"infra-tools/foundation/dspath"
	"io"
	"os"
	"regexp"
	"strings"
	"time"
)

// Replacer is a function that takes a string key and replaces it with string value of that key from whatever source.
// There is nothing stopping us from changing return type to (any, error) if we ever need that, but currently no
// replacers can return a non-string, so the return type is fixed
type Replacer func(context.Context, string) (string, error)

var Replacers = map[string]Replacer{
	"ENV": getEnv,
	"FS":  getFS,
	"PS":  getParameter,
	"SM":  getSecret,
	"S3":  getS3,
}
var ReplacerRegex = regexp.MustCompile(fmt.Sprintf(`^(%s)->(.+)$`, strings.Join(maps.Keys(Replacers), "|")))

// Postprocessor is a function that does certain postprocessing on a value (type should be handled in the processor)
// and returns another value, not necessarily of the same type
// Second argument to postprocessor function is actual value to process
// Third argument to postprocessor function is any arbitrary string that user passes together with postprocessor
type Postprocessor func(context.Context, any, string) (any, error)

var Postprocessors = map[string]Postprocessor{
	"json": jsonPostproc,
	"dsp":  dspPostproc,
}
var PostprocessorRegex = regexp.MustCompile(fmt.Sprintf(`^(.*)::(%s)(?::([^:]+))?$`, strings.Join(maps.Keys(Postprocessors), "|")))

func LoadConfig(ctx context.Context, defaultPath string) (*viper.Viper, error) {
	var err error
	s3Key := os.Getenv("CONFIG_S3_PATH")
	appConfKey := os.Getenv("CONFIG_APPCONF_KEY")
	fsPath := os.Getenv("CONFIG_FS_PATH")

	var v *viper.Viper
	if len(fsPath) > 0 {
		v, err = loadFS(fsPath)
	} else if len(s3Key) > 0 {
		v, err = loadS3(ctx, s3Key)
	} else if len(appConfKey) > 0 {
		v, err = loadAppConf(ctx, appConfKey)
	} else {
		v, err = loadFS(defaultPath)
	}

	if err != nil {
		return nil, errors.Wrap(err, "unable to load viper config")
	}
	if err := replacePlaceholders(ctx, v); err != nil {
		return nil, errors.Wrap(err, "fail to replace placeholder")
	}
	return v, nil
}

func loadS3(ctx context.Context, key string) (*viper.Viper, error) {
	v := viper.New()
	v.SetConfigType("yaml")

	f, err := getS3(ctx, key)
	if err != nil {
		return nil, errors.Wrap(err, "failed to load config from S3")
	}

	if err := v.ReadConfig(bytes.NewReader([]byte(f))); err != nil {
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
	maxResults := int32(1)
	versOut, err := appConfClient.ListHostedConfigurationVersions(rCtx, &awsAppConfSDK.ListHostedConfigurationVersionsInput{
		ApplicationId:          &appID,
		ConfigurationProfileId: &confID,
		MaxResults:             &maxResults, // only last one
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

	var configType string
	if ext == "yaml" || ext == "yml" {
		configType = "yaml"
	} else if ext == "json" {
		configType = "json"
	} else {
		return nil, errors.New(fmt.Sprintf("wrong config file extension: %s", name))
	}

	v := viper.New()
	v.SetConfigName(name[0 : len(name)-len(ext)-1]) // name of config file (without extension)
	v.SetConfigType(configType)
	v.AddConfigPath(dir)
	if err := v.ReadInConfig(); err != nil {
		return nil, errors.Wrap(err, "load fs config")
	}
	return v, nil
}

func jsonPostproc(_ context.Context, i any, _ string) (any, error) {
	var marshalled []byte

	switch v := i.(type) {
	case string:
		marshalled = []byte(v)
	case []byte:
		marshalled = v
	default:
		return nil, errors.New("unknown type passed to json postprocessor")
	}

	var res any
	err := json.Unmarshal(marshalled, &res)
	return res, err
}

func dspPostproc(_ context.Context, i any, path string) (any, error) {
	return dspath.GetAnyValueByDsp(i, path)
}

func getPostProcessors(v string) (string, []Postprocessor, []string) {
	proclist := make([]Postprocessor, 0)
	args := make([]string, 0)
	// important - processors are stripped from end to start, so they are appended in reverse order
	for {
		submatch := PostprocessorRegex.FindStringSubmatch(v)
		if submatch == nil {
			break
		}
		v = submatch[1]
		proclist = append(proclist, Postprocessors[submatch[2]])
		args = append(args, submatch[3])
	}
	return v, proclist, args
}

func postprocessValue(ctx context.Context, v any, proclist []Postprocessor, procargs []string) (any, error) {
	var err error
	// execute postprocessors in right order, because originally they were appended to list in reverse order
	for i := len(proclist) - 1; i >= 0; i-- {
		v, err = proclist[i](ctx, v, procargs[i])
		if err != nil {
			return nil, err
		}
	}
	return v, nil
}

func replacePlaceholder(ctx context.Context, valueAny any) (any, error) {
	if valueString, ok := valueAny.(string); ok {
		submatch := ReplacerRegex.FindStringSubmatch(valueString)
		if submatch == nil {
			return valueString, nil
		}
		replacer := Replacers[submatch[1]]
		valueString = submatch[2]
		v, proclist, procargs := getPostProcessors(valueString)
		valueSourced, err := replacer(ctx, v)
		if err != nil {
			return nil, err
		}
		return postprocessValue(ctx, valueSourced, proclist, procargs)
	} else if valueSlice, ok := valueAny.([]any); ok {
		var err error
		for i, v := range valueSlice {
			valueSlice[i], err = replacePlaceholder(ctx, v)
			if err != nil {
				return nil, err
			}
		}
		return valueSlice, nil
	}

	return valueAny, nil
}

func replacePlaceholders(ctx context.Context, v *viper.Viper) error {
	for _, k := range v.AllKeys() {
		value, err := replacePlaceholder(ctx, v.Get(k))
		if err != nil {
			return err
		}
		v.Set(k, value)
	}
	return nil
}

func getEnv(_ context.Context, key string) (string, error) {
	val := os.Getenv(key)
	if len(val) < 1 {
		return "", errors.New("mandatory env variable was not found: " + key)
	}
	return val, nil
}

func getFS(_ context.Context, path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", errors.Wrap(err, fmt.Sprintf("failed to open file \"%s\"", path))
	}
	defer func(f *os.File) {
		_ = f.Close()
	}(f)
	b, err := io.ReadAll(f)
	if err != nil {
		return "", errors.Wrap(err, fmt.Sprintf("failed to read file \"%s\"", path))
	}
	return string(b), nil
}

func getParameter(ctx context.Context, name string) (string, error) {
	errMsg := fmt.Sprintf("could not get value \"%s\" from parameter store", name)
	split := strings.Split(name, ":") // name should be arn
	region := split[3]
	parameterName := strings.TrimPrefix(split[5], "parameter/")

	cfg, err := awsConfig.LoadDefaultConfig(
		ctx,
		awsConfig.WithRegion(region),
	)
	if err != nil {
		return "", errors.Wrap(err, errMsg)
	}
	svc := ssm.NewFromConfig(cfg)
	withDecryption := true
	res, err := svc.GetParameter(ctx, &ssm.GetParameterInput{
		Name:           &parameterName,
		WithDecryption: &withDecryption,
	})
	if err != nil {
		return "", errors.Wrap(err, errMsg)
	}
	return *res.Parameter.Value, nil
}

func getSecret(ctx context.Context, path string) (string, error) {
	name := path
	if !strings.HasPrefix(name, "/") || strings.Count(name, "/") < 2 {
		return "", errors.New("secretsmanager secret has invalid format")
	}
	split := strings.SplitN(strings.TrimPrefix(name, "/"), "/", 2)
	region := split[0]
	name = split[1]

	errMsg := fmt.Sprintf("could not get value \"%s\" from secrets manager", name)

	cfg, err := awsConfig.LoadDefaultConfig(
		ctx,
		awsConfig.WithRegion(region),
	)
	if err != nil {
		return "", errors.Wrap(err, errMsg)
	}
	svc := secretsmanager.NewFromConfig(cfg)
	res, err := svc.GetSecretValue(ctx, &secretsmanager.GetSecretValueInput{
		SecretId: &name,
	})
	if err != nil {
		return "", errors.Wrap(err, errMsg)
	}
	return *res.SecretString, nil
}

func getS3(ctx context.Context, key string) (string, error) {
	region := os.Getenv("CONFIG_S3_REGION")
	if len(region) < 1 {
		return "", errors.New("env variable CONFIG_S3_REGION is not defined")
	}

	split := strings.SplitN(key, "/", 2)
	if len(split) < 2 {
		return "", errors.New("key has wrong format: " + key)
	}
	bucket := split[0]
	obj := split[1]

	rCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()

	awsConf, err := awsConfig.LoadDefaultConfig(rCtx)
	if err != nil {
		return "", errors.Wrap(err, "load aws sdk config for s3")
	}
	awsS3 := awsS3SDK.NewFromConfig(awsConf, func(options *awsS3SDK.Options) {
		options.Region = region
	})

	output, err := awsS3.GetObject(rCtx, &awsS3SDK.GetObjectInput{
		Bucket: &bucket,
		Key:    &obj,
	})
	if err != nil {
		return "", errors.Wrap(err, "download s3 config")
	}
	defer func(Body io.ReadCloser) {
		_ = Body.Close()
	}(output.Body)

	if output.ContentLength == 0 {
		return "", errors.New("s3 config has empty body")
	}
	b, err := io.ReadAll(output.Body)
	if err != nil {
		return "", errors.Wrap(err, fmt.Sprintf("failed to read s3 file body \"%s\"", key))
	}

	return string(b), nil
}
