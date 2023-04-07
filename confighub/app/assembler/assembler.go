package main

import (
	"context"
	"errors"
	"go.uber.org/zap"
	"infra-tools/confighub/assembler"
	"infra-tools/confighub/config"
	"infra-tools/foundation/log"
	"os"
	"strings"
	"time"
)

func main() {
	logger, err := log.Init()
	if err != nil {
		panic(err)
	}

	if err = execute(context.Background(), logger); err != nil {
		logger.Error("Failed to assembly: ", err)
		os.Exit(1)
	}
}

func execute(rootCtx context.Context, logger *zap.SugaredLogger) error {
	ctx, cancel := context.WithTimeout(rootCtx, 3*time.Second)
	defer cancel()
	configPath := os.Getenv("CONFIG_PATH")
	if configPath == "" {
		configPath = config.DefaultConfigPath
	}
	conf, err := config.Load(ctx, configPath)
	if err != nil {
		return err
	}
	logger.Info("Assembly config has been loaded")

	tasks := make(map[string]*config.ClusterConfig)
	for _, c := range conf.AssemblyParams.Clusters {
		c = strings.ToLower(c)
		clusterInfo, ok := conf.ClustersInfo[c]
		if !ok {
			return errors.New("fail to find data for required cluster: " + c)
		}
		task := &config.ClusterConfig{
			ParamsPath:   clusterInfo.ParamsPath,
			Template:     clusterInfo.Template,
			ServicesInfo: make(map[string]*config.ServiceConfig),
		}
		for _, s := range conf.AssemblyParams.Services {
			s = strings.ToLower(s)
			serviceInfo, ok := conf.ClustersInfo[c].ServicesInfo[s]
			if !ok {
				continue
			}
			task.ServicesInfo[s] = serviceInfo
		}
		if len(task.ServicesInfo) > 0 {
			tasks[c] = task
		}
	}
	a := assembler.InitAssembler(conf.Repo, conf.AssemblyParams.OutputType, tasks, logger)

	ctx, cancel = context.WithTimeout(rootCtx, time.Duration(conf.Timeout)*time.Second)
	defer cancel()
	return a.Do(ctx)
}
