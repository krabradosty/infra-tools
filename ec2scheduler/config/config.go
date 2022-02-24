package config

import (
	"context"
	"github.com/pkg/errors"
	"infra-tools/foundation/config"
)

type Config struct {
	Action             string            `mapstructure:"action"`
	InstanceIds        []string          `mapstructure:"instanceIds"`
	Tags               map[string]string `mapstructure:"tags"`
	TagsMatchAll       bool              `mapstructure:"tagsMatchAll"`
	HTTPRequestTimeout int               `mapstructure:"httpRequestTimeout"`
	Region             string            `mapstructure:"region"`
}

func LoadConfig(ctx context.Context, path string) (*Config, error) {
	v, err := config.LoadConfig(ctx, path)
	if err != nil {
		return nil, err
	}
	v.SetDefault("tagsMatchAll", true)

	conf := new(Config)
	if err = v.Unmarshal(conf); err != nil {
		return nil, errors.Wrap(err, "fail to parse")
	}
	return conf, nil
}
