package config

import (
	"context"
	"github.com/pkg/errors"
	"infra-tools/foundation/config"
)

const (
	DefaultConfigPath = "./sampleconfig/assembler.yaml"
)

type AssemblerConfig struct {
	AssemblyParams AssemblyParams            `mapstructure:"assembly"`
	ClustersInfo   map[string]*ClusterConfig `mapstructure:"clusters"`
	Repo           string
	Timeout        int
}

type AssemblyParams struct {
	Services   []string
	Clusters   []string
	OutputType string `mapstructure:"output_type"`
}

type ClusterConfig struct {
	ParamsPaths  []string `mapstructure:"params"`
	Template     string
	ServicesInfo map[string]*ServiceConfig `mapstructure:"services"`
}

type ServiceConfig struct {
	TemplateDir  string `mapstructure:"template_dir"`
	Template     string
	Params       map[string]interface{}
	OutputSuffix string `mapstructure:"output_suffix"`
	OutputDir    string `mapstructure:"output_dir"`
	Merge        []string
}

func Load(ctx context.Context, path string) (*AssemblerConfig, error) {
	v, err := config.LoadConfig(ctx, path)
	if err != nil {
		return nil, errors.Wrap(err, "fail to load assembly config file")
	}

	assemblyConf := new(AssemblerConfig)
	if err = v.Unmarshal(assemblyConf); err != nil {
		return nil, errors.Wrap(err, "fail to parse assembly config file")
	}

	return assemblyConf, nil
}
