package assembler

import (
	"context"
	"fmt"
	"go.uber.org/zap"
	"infra-tools/confighub/config"
	"path/filepath"
	"sync"
)

type Assembler struct {
	services map[string]*ServiceAssembler
	repo     *RepoController
	logger   *zap.SugaredLogger
}

func InitAssembler(repoPath string, tasks map[string]*config.ClusterConfig, l *zap.SugaredLogger) *Assembler {
	repo := NewRepoController(repoPath)
	servicesTasks := make(map[string]*ServiceAssembler)
	for cluster, clusterConf := range tasks {
		for service, serviceConf := range clusterConf.ServicesInfo {
			key := fmt.Sprintf("%s:%s", cluster, service)
			templatePath := filepath.Join(service, clusterConf.Template)
			if serviceConf.Template != "" {
				templatePath = serviceConf.Template
			}
			servicesTasks[key] = &ServiceAssembler{
				cluster:      cluster,
				service:      service,
				paramsPath:   clusterConf.Params,
				templatePath: templatePath,
				logger:       l.With("cluster", cluster, "service", service),
				repo:         repo,
			}
		}
	}
	return &Assembler{repo: repo, services: servicesTasks, logger: l}
}

func (a *Assembler) Do(ctx context.Context) error {
	a.logger.Info("Starting assemblies ...")
	var wg sync.WaitGroup
	for _, service := range a.services {
		wg.Add(1)
		go service.Start(ctx, &wg)
	}
	wg.Wait()
	a.logger.Info("Completed!")
	return nil
}
